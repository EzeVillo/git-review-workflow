package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Checkouts anidados: submódulos poblados y repositorios dentro del árbol.
//
// El guard del shell (review_guard_checkout_paths) recorre cada checkout
// anidado (review_nested_worktrees checkout) y decide qué le hace el árbol
// destino (review_guard_nested_worktrees). Go cubre el caso de un solo árbol
// destino en el que cada checkout queda donde está: el destino tiene un
// gitlink en la misma ruta (con submodule.recurse, Git entra al hijo y el
// guard del hijo corre review_guard_child_checkout con ese commit), un
// gitlink en un ancestro, o nada en esa ruta (un repo anidado que el destino
// no toca). Lo que transfiere archivos entre el padre y un checkout retenido
// (--paths, --replace, --remove y el traspaso de review_checkout_tree) vuelve
// al shell antes de escribir.

// nestedEntry es una línea de review_nested_worktrees checkout que sigue en
// disco: no es un enlace y tiene .git.
type nestedEntry struct {
	gitlink bool
	path    string
}

// guardRefusal es un rechazo del guard con el texto que imprime el shell.
// Antes de escribir vuelve al shell, que lo imprime; después (la vuelta de
// un checkout fallido) lo imprime Go.
type guardRefusal struct{ msg string }

func (e guardRefusal) Error() string { return e.msg }

// guardStop is the refusal of a checkout that would lose files, as printed.
func guardStop(err error) error {
	var refusal guardRefusal
	var collision ignoredCollision
	switch {
	case errors.As(err, &refusal):
		return stopMsg(strings.TrimPrefix(refusal.msg, "error: "))
	case errors.As(err, &collision):
		return stopMsg("would overwrite an ignored working tree path: " + collision.path)
	}
	return err
}

// repoScan son las listas de ls-files que usan el snapshot y el guard.
type repoScan struct {
	paths      []string // las rutas del índice
	ignored    []string
	nested     []nestedEntry
	hasGitlink bool
}

// scanRepo lista los ignorados y los checkouts anidados de un repositorio,
// como review_nested_worktrees checkout: los gitlinks del índice, los
// directorios de las rutas del índice y de las no ignoradas, y los repos que
// Git informa dentro de un directorio ignorado (una entrada con barra final).
func scanRepo(dir, top string) (repoScan, error) {
	var s repoScan
	stage, code, err := gitAt(dir, "--no-literal-pathspecs", "ls-files", "--stage", "--full-name", "-z", "--", ":/")
	if err != nil || code != 0 {
		return s, unsupported{"ls-files --stage"}
	}
	others, code, err := gitAt(dir, "--no-literal-pathspecs", "ls-files", "--others", "--exclude-standard", "--full-name", "-z", "--", ":/")
	if err != nil || code != 0 {
		return s, unsupported{"ls-files --others"}
	}
	ignoredRaw, code, err := gitAt(dir, "--no-literal-pathspecs", "ls-files", "--others", "--ignored", "--exclude-standard", "--full-name", "-z", "--", ":/")
	if err != nil || code != 0 {
		return s, unsupported{"ls-files --ignored"}
	}
	seen := map[string]bool{}
	var candidates []nestedEntry
	add := func(e nestedEntry) {
		if !seen[e.path] {
			seen[e.path] = true
			candidates = append(candidates, e)
		}
	}
	addAncestors := func(p string) {
		for i := 0; i < len(p); i++ {
			if p[i] == '/' {
				add(nestedEntry{path: p[:i]})
			}
		}
	}
	records := zRecords(stage)
	for _, rec := range records {
		meta, path, _ := strings.Cut(rec, "\t")
		if strings.HasPrefix(meta, "160000 ") {
			s.hasGitlink = true
			add(nestedEntry{gitlink: true, path: path})
		}
	}
	for _, rec := range records {
		_, path, _ := strings.Cut(rec, "\t")
		s.paths = append(s.paths, path)
		addAncestors(path)
	}
	for _, path := range zRecords(others) {
		addAncestors(path)
	}
	s.ignored = zRecords(ignoredRaw)
	for _, path := range s.ignored {
		if strings.HasSuffix(path, "/") {
			add(nestedEntry{path: strings.TrimSuffix(path, "/")})
		}
	}
	for _, e := range candidates {
		full := filepath.Join(top, filepath.FromSlash(e.path))
		if st, err := os.Lstat(full); err == nil && st.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if _, err := os.Stat(filepath.Join(full, ".git")); err == nil {
			s.nested = append(s.nested, e)
		}
	}
	return s, nil
}

// nestedGuard es review_guard_nested_worktrees con un solo árbol destino.
type nestedGuard struct {
	dir    string // donde corre git; "" es el directorio actual
	root   string // toplevel de ese repositorio
	prefix string // _review_guard_prefix: la ruta del hijo en los mensajes
	icase  bool   // _rgs_case
	child  bool   // dentro de un hijo: _review_guard_recurse=true
}

func (g *nestedGuard) run(entries []nestedEntry, tree string) error {
	recurse := g.child
	if !recurse {
		out, code, err := gitAt(g.dir, "config", "--bool", "submodule.recurse")
		if err != nil || (code != 0 && code != 1) {
			return unsupported{"config submodule.recurse"}
		}
		recurse = strings.TrimRight(string(out), "\n") == "true"
	}
	for _, e := range entries {
		dest, err := g.destination(e, tree, recurse)
		if err != nil {
			return err
		}
		if dest == "" {
			continue
		}
		if err := g.enter(e.path, dest); err != nil {
			return err
		}
	}
	return nil
}

// destination es la rama `*)` del guard: el oid del gitlink del destino si
// Git va a entrar al hijo, "" si el destino no lo toca, y unsupported para
// lo que transfiere archivos (--paths, --replace, --remove).
func (g *nestedGuard) destination(e nestedEntry, tree string, recurse bool) (string, error) {
	prefix, entry, dest := e.path, "", ""
	for {
		out, code, err := gitAt(g.dir, "--literal-pathspecs", "ls-tree", "--full-tree", tree, "--", prefix)
		if err != nil || code != 0 {
			return "", unsupported{"ls-tree de un checkout anidado"}
		}
		entry, _, _ = strings.Cut(strings.TrimRight(string(out), "\n"), "\n")
		if entry != "" {
			f := strings.Fields(entry)
			if len(f) < 3 {
				return "", unsupported{"ls-tree de un checkout anidado"}
			}
			switch {
			case f[0] == "160000" && prefix == e.path:
				if recurse {
					dest = f[2]
				}
			case f[0] == "160000":
				// El guard del ancestro se ocupa de sus descendientes.
				return "", nil
			case f[0] == "040000" && prefix == e.path:
				return "", unsupported{"un checkout anidado pasa a ser una carpeta del padre"}
			case f[0] == "040000":
			default:
				return "", unsupported{"un archivo reemplaza un checkout anidado"}
			}
			break
		}
		i := strings.LastIndex(prefix, "/")
		if i < 0 {
			break
		}
		prefix = prefix[:i]
	}
	if g.icase && dest == "" && (entry == "" || prefix != e.path) {
		kind, oid, err := g.foldedEntry(e.path, tree)
		if err != nil {
			return "", err
		}
		switch kind {
		case "ancestor-gitlink":
			return "", nil
		case "gitlink":
			if recurse {
				dest = oid
			}
		case "":
		default:
			return "", unsupported{"un checkout anidado cambia de dueño sin distinguir mayúsculas"}
		}
	}
	if dest == "" && recurse && e.gitlink {
		return "", unsupported{"el destino quita un submódulo poblado"}
	}
	return dest, nil
}

// foldedEntry es review_submodule_tree_paths sobre `ls-tree -r` con
// core.ignorecase: "gitlink" (con el oid) o "ancestor-gitlink" si un gitlink
// del destino coincide con la ruta o un ancestro, "" si el destino no tiene
// nada ahí, y "other" para un archivo o una carpeta (al shell). toupper de
// awk depende del awk en bytes no ASCII: si los dos plegados no coinciden, el
// caso no está cubierto.
func (g *nestedGuard) foldedEntry(path, tree string) (string, string, error) {
	if needsQuote(path) || runtime.GOOS == "windows" && shortName.MatchString(path) {
		return "", "", unsupported{"ruta de un checkout anidado que git citaría"}
	}
	out, code, err := gitAt(g.dir, "-c", "core.quotePath=false", "ls-tree", "-r", "--full-tree", tree)
	if err != nil || code != 0 {
		return "", "", unsupported{"ls-tree -r del destino"}
	}
	lines := nonEmptyLines(string(out))
	for _, line := range lines {
		_, p, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(p, `"`) || runtime.GOOS == "windows" && shortName.MatchString(p) {
			return "", "", unsupported{"ruta citada en el destino"}
		}
	}
	scan := func(fold func(string) string) (string, string) {
		prefix := fold(path) + "/"
		kind, oid := "", ""
		for _, line := range lines {
			meta, p, _ := strings.Cut(line, "\t")
			match := fold(p) + "/"
			if strings.HasPrefix(prefix, match) {
				// Un descendiente ya impreso hace que el shell vea --paths.
				if kind != "" {
					return kind, ""
				}
				if strings.HasPrefix(meta, "160000 ") {
					if match == prefix {
						f := strings.Fields(meta)
						return "gitlink", f[2]
					}
					return "ancestor-gitlink", ""
				}
				return "other", ""
			}
			if strings.HasPrefix(match, prefix) {
				kind = "other"
			}
		}
		return kind, oid
	}
	kind, oid := scan(asciiUpper)
	if hasNonASCII([]string{path}) || hasNonASCII(lines) {
		if k2, o2 := scan(strings.ToUpper); k2 != kind || o2 != oid {
			return "", "", unsupported{"ruta no ASCII sin distinguir mayúsculas"}
		}
	}
	return kind, oid, nil
}

// enter es la subshell del guard para un hijo al que Git va a entrar:
// review_enter_nested_worktree y review_guard_child_checkout <oid>.
func (g *nestedGuard) enter(path, oid string) error {
	root := g.root + "/" + path
	out, code, err := gitAt(root, "rev-parse", "--show-prefix")
	if err != nil || code != 0 {
		return unsupported{"rev-parse en un checkout anidado"}
	}
	if strings.TrimRight(string(out), "\n") != "" {
		return nil
	}
	prefix := g.prefix + path + "/"
	cfg, code, err := gitAt(root, "config", "--bool", "core.ignoreCase")
	if err != nil || (code != 0 && code != 1) {
		return unsupported{"config core.ignoreCase de un checkout anidado"}
	}
	icase := g.icase || strings.TrimRight(string(cfg), "\n") == "true"
	for _, args := range [][]string{
		{"-c", "core.quotePath=false", "diff", "--cached", "--name-only", "--no-renames", "--ignore-submodules=dirty", "--no-ext-diff", "--"},
		{"-c", "core.quotePath=false", "diff", "--name-only", "--no-renames", "--ignore-submodules=dirty", "--no-ext-diff", "--"},
	} {
		changed, code, err := gitAt(root, args...)
		if err != nil || code != 0 {
			return unsupported{"diff de un checkout anidado"}
		}
		if len(bytes.TrimSpace(changed)) > 0 {
			return guardRefusal{"error: would discard local changes in a nested Git working tree: " + strings.TrimSuffix(prefix, "/")}
		}
	}
	// review_guard_checkout_paths <oid> dentro del hijo, sin rutas del padre.
	scan, err := scanRepo(root, root)
	if err != nil {
		return err
	}
	if len(scan.nested) > 0 {
		sub := &nestedGuard{dir: root, root: root, prefix: prefix, icase: icase, child: true}
		if err := sub.run(scan.nested, oid); err != nil {
			return err
		}
	}
	if len(scan.ignored) == 0 {
		return nil
	}
	for _, p := range scan.ignored {
		if needsQuote(p) {
			return unsupported{"ruta ignorada que git citaría"}
		}
	}
	tree, code, err := gitAt(root, "-c", "core.quotePath=false", "ls-tree", "-r", "--full-tree", oid)
	if err != nil || code != 0 {
		return unsupported{"ls-tree del destino de un checkout anidado"}
	}
	var dest []string
	for _, line := range nonEmptyLines(string(tree)) {
		_, p, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(p, `"`) {
			return unsupported{"ruta citada en el destino"}
		}
		dest = append(dest, line)
	}
	collision, err := (&saveCtx{icase: icase}).overlap(scan.ignored, dest)
	if err != nil {
		return err
	}
	if collision != "" {
		return guardRefusal{"error: would overwrite an ignored working tree path: " + prefix + collision}
	}
	return nil
}

// noHandover confirma que review_checkout_tree <tree> sólo correría el
// comando: ninguna ruta regular que el destino agrega o quita respecto del
// índice queda dentro de un checkout retenido, así que no hay archivos que
// apartar ni devolver.
func noHandover(top, tree string) error {
	out, code, err := git("-c", "diff.relative=false", "diff", "--cached", "--raw", "-z", "--no-renames", "--no-ext-diff",
		"--ignore-submodules=none", "--diff-filter=AD", tree, "--")
	if err != nil || code != 0 {
		return unsupported{"could not compare the checkout with the review"}
	}
	recs := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(recs); i += 2 {
		header, path := recs[i], recs[i+1]
		f := strings.Fields(strings.TrimPrefix(header, ":"))
		if len(f) < 5 {
			return unsupported{"could not compare the checkout with the review"}
		}
		regular := func(m string) bool { return m == "100644" || m == "100755" || m == "120000" }
		if !(f[4] == "A" && f[0] == "000000" && regular(f[1])) && !(f[4] == "D" && regular(f[0]) && f[1] == "000000") {
			continue
		}
		for j := 0; j < len(path); j++ {
			if path[j] != '/' {
				continue
			}
			dir := path[:j]
			if _, err := os.Stat(filepath.Join(top, filepath.FromSlash(dir), ".git")); err == nil && realCheckoutDir(top, dir) {
				return stopMsg("the checkout would move files into or out of the nested repository " + dir +
					"; remove it first, or use an isolated checkout")
			}
		}
	}
	return nil
}

// realCheckoutDir es review_real_checkout_directory: cada ancestro existe, es
// una carpeta y no es un enlace.
func realCheckoutDir(top, path string) bool {
	for path != "" {
		st, err := os.Lstat(filepath.Join(top, filepath.FromSlash(path)))
		if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			return false
		}
		i := strings.LastIndex(path, "/")
		if i < 0 {
			break
		}
		path = path[:i]
	}
	return true
}

// gitAt es git con otro directorio de trabajo.
func gitAt(dir string, args ...string) ([]byte, int, error) {
	if dir == "" {
		return git(args...)
	}
	cmd := gitCmd(args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.Bytes(), exit.ExitCode(), nil
	}
	if err != nil {
		return nil, -1, err
	}
	return out.Bytes(), 0, nil
}

// noHandoverInto es el mismo control para un índice que todavía no existe
// (save hace read-tree del snapshot después del lock): ninguna ruta del
// índice actual ni del destino queda debajo de un checkout anidado. Es más
// estricto que noHandover; lo que no pasa vuelve al shell antes de escribir.
func noHandoverInto(scan repoScan, tree string, icase bool) error {
	fold := func(p string) string { return p }
	if icase {
		fold = strings.ToUpper
	}
	for _, e := range scan.nested {
		under := fold(e.path + "/")
		for _, p := range scan.paths {
			if strings.HasPrefix(fold(p), under) {
				return unsupported{"rutas del padre dentro de un checkout anidado"}
			}
		}
		out, code, err := git("--literal-pathspecs", "ls-tree", "-r", "--full-tree", "--name-only", tree, "--", e.path)
		if err != nil || code != 0 {
			return unsupported{"ls-tree del traspaso"}
		}
		for _, p := range nonEmptyLines(string(out)) {
			if p != e.path {
				return unsupported{"el destino tiene rutas dentro de un checkout anidado"}
			}
		}
	}
	return nil
}

// restoreGuard es el review_guard_checkout_paths <oid> de la vuelta de un
// checkout fallido (review_restore_open_checkout), ya con algo escrito: un
// rechazo imprime el texto del shell y la vuelta no se hace.
func restoreGuard(top, oid string, icase bool) bool {
	guard := &saveCtx{top: top, checkoutTree: oid, icase: icase, allowNested: true}
	if err := guard.guardCheckout(); err != nil {
		var refusal guardRefusal
		var collision ignoredCollision
		switch {
		case errors.As(err, &refusal):
			fmt.Fprintln(os.Stderr, refusal.msg)
		case errors.As(err, &collision):
			fmt.Fprintln(os.Stderr, "error: would overwrite an ignored working tree path: "+collision.path)
		}
		return false
	}
	return len(guard.scan.nested) == 0 || noHandover(top, oid) == nil
}

// snapshotExcludes son las exclusiones de review_worktree_files snapshot
// <base>: los gitlinks que el índice ya cambió respecto de base (add -A los
// reemplazaría por el HEAD del hijo) y los repos anidados dentro de rutas sin
// trackear (add -A los agregaría como gitlinks nuevos).
func snapshotExcludes(env []string, top, base string) (excludes, nested []string, err error) {
	others, err := gitW(env, "--no-literal-pathspecs", "ls-files", "--others", "--exclude-standard", "--full-name", "-z", "--", ":/")
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for _, p := range zRecords([]byte(others)) {
		for i := 0; i < len(p); i++ {
			if p[i] != '/' || seen[p[:i]] {
				continue
			}
			dir := p[:i]
			seen[dir] = true
			full := filepath.Join(top, filepath.FromSlash(dir))
			if st, err := os.Lstat(full); err == nil && st.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if _, err := os.Stat(filepath.Join(full, ".git")); err == nil {
				nested = append(nested, ":(top,literal,exclude)"+dir)
			}
		}
	}
	diff, err := gitW(env, "-c", "diff.relative=false", "diff", "--cached", "--raw", "-z", "--no-renames", "--no-ext-diff",
		"--ignore-submodules=none", base, "--")
	if err != nil {
		return nil, nil, err
	}
	recs := strings.Split(diff, "\x00")
	for i := 0; i+1 < len(recs); i += 2 {
		f := strings.Fields(strings.TrimPrefix(recs[i], ":"))
		if len(f) >= 2 && f[1] == "160000" && !seen["\x00"+recs[i+1]] {
			seen["\x00"+recs[i+1]] = true
			excludes = append(excludes, ":(top,literal,exclude)"+recs[i+1])
		}
	}
	return excludes, nested, nil
}
