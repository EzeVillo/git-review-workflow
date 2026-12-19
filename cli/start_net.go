package main

// start_net.go: el fetch de `review_view_start` para el caso común.
//
// Con --local no se trae la rama fuente: la punta es refs/heads/<src> y el
// fetch sólo resuelve la base o --from. Si ese ls-remote o ese fetch fallan,
// el error es el del shell (el stderr de git y «could not update from»), no
// un respaldo. El start remoto sigue volviendo al shell en ese fallo.
//
// El shell abre un gitdir temporal, copia las refs y hace el fetch ahí, con
// los objetos en el almacén real. Acá se hace lo mismo sólo cuando el remoto
// tiene una sola url y el refspec estándar de un clone
// (+refs/heads/*:refs/remotes/<remoto>/*). Todo lo demás —Git viejo, shallow,
// reemplazos, worktree enlazado, refspecs raros— vuelve al shell antes de
// tocar una ref del repo. Los submódulos se traen como en review_view_open: la
// vista lleva el árbol de trabajo, una copia del índice y, en modules/,
// gitfiles a los gitdirs reales, y sus overrides sólo aplican a su gitdir. El directorio temporal vive fuera del
// árbol de trabajo y se borra siempre: no queda FETCH_HEAD ni refs/remotes.
// remote.<nombre>.uploadpack se conserva: ls-remote lo lee en el repo y el
// fetch en la vista, con el config copiado o aplanado.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func differsNote(remote, src, tip string, advice bool) (string, error) {
	local, code, err := gitOut("rev-parse", "--verify", "--quiet", "refs/heads/"+src)
	if err != nil {
		return "", unsupported{"punta local"}
	}
	if code != 0 || local == "" || local == tip {
		return "", nil
	}
	shortTip, _, err := gitOut("rev-parse", "--short", tip)
	if err != nil || shortTip == "" {
		return "", unsupported{"abreviatura remota"}
	}
	shortLocal, _, err := gitOut("rev-parse", "--short", local)
	if err != nil || shortLocal == "" {
		return "", unsupported{"abreviatura local"}
	}
	suffix := ""
	if advice {
		suffix = "; use --local to review what you have checked out"
	}
	return fmtNote(remote, src, shortTip, shortLocal, suffix), nil
}

func fmtNote(remote, src, shortTip, shortLocal, suffix string) string {
	return "note: reviewing " + remote + "/" + src + " (" + shortTip + "), which differs from your local " + src + " (" + shortLocal + ")" + suffix + "\n"
}

// showBase es la etiqueta humana cuando la base se resolvió en el remoto.
func showBase(remote, base string) string {
	switch {
	case strings.HasPrefix(base, "refs/remotes/"+remote+"/") || strings.HasPrefix(base, "remotes/"+remote+"/"):
		if i := strings.Index(base, "remotes/"); i >= 0 {
			return base[i+len("remotes/"):]
		}
	case base == remote || strings.HasPrefix(base, remote+"/") || strings.Contains(base, "@{u}") || strings.Contains(base, "@{upstream}") || strings.Contains(base, "@{push}"):
		return base
	}
	return remote + "/" + base
}

// fetchRemoteTip resuelve la punta y la base como review_view_start, sin
// escribir refs en el repo. La fuente sale de los refspecs del remoto
// (review_fetch_source) y la vista los usa todos, más el que trae esa
// fuente y, si ningún refspec llena refs/remotes/<remoto>/<base>, el de la
// base. baseRemote es _rs_base_label=remote: la base resolvió en ese
// tracking de la vista; si no, es el selector resuelto en la vista.
//
// En un worktree enlazado la vista del shell copia el gitdir común y el del
// worktree (worktrees/<id>), y resuelve desde este. Acá la vista es un solo
// gitdir: las refs compartidas y la config salen del común, y las refs por
// worktree (refs/worktree, refs/bisect, refs/rewritten) del propio. Lo que
// sólo se resuelve con la topología completa (main-worktree/, worktrees/,
// HEAD y las pseudo-refs del gitdir) o un fetch que escribiría una rama
// local (que Git rechaza si está abierta en algún worktree) vuelve al shell.
func fetchRemoteTip(remote, src, base, from, gitdir, common, objects, format string, local bool) (tip, baseOID, fromOID string, baseRemote bool, err error) {
	// GIT_CONFIG_PARAMETERS y GIT_CONFIG_COUNT sí: ver viewconfig.go.
	if _, set := os.LookupEnv("GIT_CONFIG"); set {
		return "", "", "", false, unsupported{"variable GIT_CONFIG"}
	}
	if format != "sha1" && format != "sha256" {
		return "", "", "", false, unsupported{"formato de objetos"}
	}
	if !fetchWritesHeadSomewhere() {
		return "", "", "", false, unsupported{"git sin --no-write-fetch-head"}
	}
	_, specs, vc, err := remoteEligible(remote)
	if err != nil {
		return "", "", "", false, err
	}
	if vc.flatten {
		// El shell aplana también la config de cada submódulo con su gitdir.
		if !vc.scoped {
			return "", "", "", false, unsupported{"config include sin --show-scope"}
		}
		if st, err := os.Stat(filepath.Join(gitdir, "modules")); err == nil && st.IsDir() {
			return "", "", "", false, unsupported{"config include con submódulos"}
		}
		if linked, err := indexHasGitlink(); err != nil {
			return "", "", "", false, err
		} else if linked {
			return "", "", "", false, unsupported{"config include con submódulos"}
		}
	}
	for _, spec := range specs {
		if _, dst, ok := strings.Cut(strings.TrimPrefix(spec, "+"), ":"); ok && !strings.HasPrefix(spec, "^") &&
			(strings.HasPrefix(dst, "refs/heads/") || dst == "HEAD") {
			return "", "", "", false, unsupported{"refspec hacia una rama local"}
		}
	}
	for _, sel := range []string{base, from} {
		if sel == "" {
			continue
		}
		// La vista de Go no copia los archivos sueltos del gitdir (HEAD,
		// ORIG_HEAD, custom/checkpoint). El shell sí, con la topología
		// completa, así que ese selector vuelve antes del fetch.
		if checkoutRelative(sel) {
			return "", "", "", false, unsupported{"selector relativo al checkout"}
		}
		if gitdirPseudo(sel, gitdir, common) {
			return "", "", "", false, unsupported{"pseudo-ref del gitdir"}
		}
	}
	advertised, lsErr, err := lsRemoteMap(remote)
	if err != nil {
		// --local muere como el shell, con el stderr de git delante. El
		// start remoto sigue en el respaldo: sus pruebas lo esperan así.
		var u unsupported
		if local && (!errors.As(err, &u) || u.why == "ls-remote") {
			return "", "", "", false, startStop{pre: lsErr, msg: "could not update from " + remote}
		}
		return "", "", "", false, err
	}
	const tracking = "refs/worktree/review-start/fetched-go"
	var extra []string
	// --local no suma el refspec de la fuente ni exige que exista en el remoto.
	if !local {
		srcRef, status := fetchSource(specs, advertised, "refs/remotes/"+remote+"/"+src, "refs/heads/"+src)
		switch status {
		case 0:
		case 2, 3:
			return "", "", "", false, startStop{msg: remote + "/" + src + " not found"}
		default:
			return "", "", "", false, unsupported{"refspecs ambiguos para la rama"}
		}
		extra = append(extra, srcRef+":"+tracking)
	}
	// El shell sólo busca la base si el nombre no está vacío. Sin eso,
	// refs/remotes/<remoto>/ no es un tracking y check-ref-format no aplica.
	baseTracking := ""
	if base != "" {
		baseTracking = "refs/remotes/" + remote + "/" + base
		if _, code, err := git("check-ref-format", baseTracking); err != nil {
			return "", "", "", false, unsupported{"check-ref-format"}
		} else if code == 0 {
			switch _, st := fetchSource(specs, advertised, baseTracking, ""); st {
			case 5:
				if baseSrc, st := fetchSource(specs, advertised, baseTracking, "refs/heads/"+base); st == 0 {
					extra = append(extra, baseSrc+":"+baseTracking)
				} else if st == 4 {
					return "", "", "", false, unsupported{"refspecs ambiguos para la base"}
				}
			case 4:
				return "", "", "", false, unsupported{"refspecs ambiguos para la base"}
			}
		}
	}

	tmp, held, err := scratchTemp(func() (string, error) { return os.MkdirTemp("", "review-fetch-") })
	if err != nil {
		return "", "", "", false, unsupported{"directorio temporal"}
	}
	defer held.run()
	if err := gitSilent(nil, "--git-dir="+filepath.ToSlash(tmp), "init", "--bare", "-q", "--object-format="+format); err != nil {
		return "", "", "", false, unsupported{"init de la vista"}
	}
	if err := copyViewRefs(gitdir, common, tmp); err != nil {
		return "", "", "", false, unsupported{"copia de refs"}
	}
	// La vista del shell conserva la config efectiva del repo: credenciales,
	// core.sshCommand, http.* (el extraheader de actions/checkout), proxies.
	// Sin includes el config local es autocontenido y alcanza con copiarlo tal
	// cual; con includes se aplana como review_view_config. Trae también el
	// remoto con su url y sus refspecs, a los que se suman los de la fuente y
	// la base, como hace el shell en el config de su vista.
	viewGitdir, _, err := gitOut("--git-dir="+filepath.ToSlash(tmp), "rev-parse", "--absolute-git-dir")
	if err != nil || viewGitdir == "" {
		return "", "", "", false, unsupported{"gitdir de la vista"}
	}
	if vc.flatten {
		if !supportsGlobalFile(tmp) {
			return "", "", "", false, unsupported{"git sin GIT_CONFIG_GLOBAL"}
		}
		if err := vc.writeFlat(tmp, viewGitdir); err != nil {
			return "", "", "", false, err
		}
	} else if err := copyFile(filepath.Join(common, "config"), filepath.Join(tmp, "config")); err != nil {
		return "", "", "", false, unsupported{"config de la vista"}
	}
	for _, spec := range extra {
		if err := gitSilent(nil, "config", "--file", filepath.ToSlash(filepath.Join(tmp, "config")), "--add", "remote."+remote+".fetch", spec); err != nil {
			return "", "", "", false, unsupported{"config de la vista"}
		}
	}
	objects = filepath.ToSlash(filepath.Clean(objects))
	top, err := viewSubmodules(gitdir, tmp)
	if err != nil {
		return "", "", "", false, err
	}
	include, err := viewOverrides(tmp, viewGitdir, vc.command)
	if err != nil {
		return "", "", "", false, err
	}
	args := []string{"--git-dir=" + filepath.ToSlash(tmp)}
	if top != "" {
		args = append(args, "--work-tree="+top)
	}
	args = append(args, "-c", "include.path="+include, "fetch", "--quiet", "--", remote)
	fetch := gitCmd(args...)
	fetch.Env = vc.env("GIT_OBJECT_DIRECTORY=" + objects)
	var fetchErr bytes.Buffer
	fetch.Stdout, fetch.Stderr = io.Discard, &fetchErr
	if err := fetch.Run(); err != nil {
		if local {
			return "", "", "", false, startStop{pre: fetchErr.Bytes(), msg: "could not update from " + remote}
		}
		return "", "", "", false, unsupported{"fetch"}
	}
	if st, err := os.Lstat(filepath.Join(tmp, "shallow")); err == nil && st.Mode().IsRegular() {
		return "", "", "", false, unsupported{"fetch shallow"}
	}
	if dirNonEmpty(filepath.Join(tmp, "refs", "replace")) {
		return "", "", "", false, unsupported{"fetch replace"}
	}
	// review_commit_oid: el selector entero y después ^{commit}.
	commitIn := func(sel string) (string, bool) {
		if sel == "" || strings.HasPrefix(sel, "-") {
			return "", false
		}
		oid, err := revIn(vc, tmp, objects, sel)
		if err != nil || oid == "" {
			return "", false
		}
		oid, err = revIn(vc, tmp, objects, oid+"^{commit}")
		return oid, err == nil && oid != ""
	}
	if !local {
		if tip, _ = commitIn(tracking); tip == "" {
			return "", "", "", false, unsupported{"la punta no está en la vista"}
		}
	}
	// Sin base, o con una que no resuelve, baseOID queda vacío: el shell lo
	// rechaza más tarde, después de mirar si la review ya existe.
	if base != "" {
		if baseOID, baseRemote = commitIn(baseTracking); !baseRemote {
			baseOID, _ = commitIn(base)
		}
	}
	// _rs_fresh_from: el corte de --from también se resuelve en la vista.
	if from != "" {
		if fromOID, _ = commitIn(from); fromOID == "" {
			return "", "", "", false, startStop{msg: "unknown commit: " + from}
		}
	}
	return tip, baseOID, fromOID, baseRemote, nil
}

// fetchWritesHeadSomewhere: el flag existe desde Git 2.29. start no lo usa
// (FETCH_HEAD queda en la vista), pero un Git anterior también cambia el
// camino de compare y queda para el shell.
func fetchWritesHeadSomewhere() bool {
	cmd := gitCmd("fetch", "-h")
	out, _ := cmd.CombinedOutput()
	return bytes.Contains(out, []byte("write-fetch-head"))
}

// viewSubmodules prepara lo que el fetch recursivo necesita para encontrar
// los submódulos desde la vista, como review_view_open: el árbol de trabajo
// (los poblados se abren por su .git), el índice (los gitlinks del índice) y
// modules/ con un gitfile por cada gitdir real (los que no tienen checkout).
// Devuelve el toplevel, o "" en un repo sin árbol de trabajo.
func viewSubmodules(gitdir, tmp string) (string, error) {
	top, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 {
		top = ""
	}
	index := filepath.Join(gitdir, "index")
	if st, err := os.Lstat(index); err == nil {
		if !st.Mode().IsRegular() {
			return "", unsupported{"índice no regular"}
		}
		if err := copyFile(index, filepath.Join(tmp, "index")); err != nil {
			return "", unsupported{"índice de la vista"}
		}
	}
	// --git-path modules es del worktree, como el índice.
	modules := filepath.Join(gitdir, "modules")
	if st, err := os.Stat(modules); err == nil && st.IsDir() {
		if err := viewModules(modules, filepath.Join(tmp, "modules")); err != nil {
			return "", unsupported{"modules de la vista"}
		}
	}
	return top, nil
}

// viewModules es review_view_modules: un nombre puede tener carpetas, así que
// baja hasta un repositorio (HEAD y config) y no entra en su almacén.
func viewModules(src, dst string) error {
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return err
	}
	ents, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range ents {
		path := filepath.Join(src, e.Name())
		st, err := os.Stat(path)
		if err != nil || !st.IsDir() {
			continue
		}
		target := filepath.Join(dst, e.Name())
		if isRegular(filepath.Join(path, "HEAD")) && isRegular(filepath.Join(path, "config")) {
			real, err := filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			real, err = filepath.Abs(real)
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, []byte("gitdir: "+filepath.ToSlash(real)+"\n"), 0o666); err != nil {
				return err
			}
			continue
		}
		if err := viewModules(path, target); err != nil {
			return err
		}
	}
	return nil
}

// viewOverrides escribe los overrides de la vista y un archivo para
// include.path que sólo los aplica cuando el gitdir es el de la vista. Un -c
// llega a cada fetch de submódulo: así sus hooks, su gc y sus reflogs quedan
// como en el shell (review_view_open y review_view_config_include).
func viewOverrides(tmp, viewGitdir, command string) (string, error) {
	// Vacío a propósito: git init deja ejemplos en hooks/ y el shell apunta a
	// un directorio sin scripts.
	hooksDir := filepath.Join(tmp, "empty-hooks")
	if err := os.MkdirAll(hooksDir, 0o777); err != nil {
		return "", unsupported{"hooks de la vista"}
	}
	overrides := filepath.ToSlash(filepath.Join(tmp, "view-overrides"))
	body := "[core]\n\thooksPath = " + configQuote(filepath.ToSlash(hooksDir)) +
		"\n\tlogAllRefUpdates = false\n[gc]\n\tauto = 0\n[maintenance]\n\tauto = false\n[fetch]\n\twriteCommitGraph = false\n"
	if err := os.WriteFile(overrides, []byte(body), 0o666); err != nil {
		return "", unsupported{"overrides de la vista"}
	}
	// La config de comando aplanada va antes que los overrides, como en
	// review_view_open: los overrides ganan.
	include := filepath.ToSlash(filepath.Join(tmp, "view-command"))
	body = ""
	if command != "" {
		body = viewInclude(viewGitdir, command)
	}
	body += viewInclude(viewGitdir, overrides)
	if err := os.WriteFile(include, []byte(body), 0o666); err != nil {
		return "", unsupported{"include de la vista"}
	}
	return include, nil
}

// globEscape: Git trata la condición gitdir: como un glob, aun para una ruta
// exacta.
func globEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '[', ']', '?', '*', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func configQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString("\\n")
		case '\t':
			b.WriteString("\\t")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// remoteEligible exige la url cruda (sin insteadOf) y sólo el refspec de un
// clone. Cualquier otra clave del remoto, o una que cambie el fetch, vuelve
// al shell: la vista temporal no hereda esa config. Lee la config efectiva
// una vez (readViewConfig), con sus ámbitos, para armar después la vista.
func remoteEligible(remote string) (string, []string, *viewConfig, error) {
	if !remoteNameOK(remote) {
		return "", nil, nil, unsupported{"nombre de remoto"}
	}
	vc, err := readViewConfig()
	if err != nil {
		return "", nil, nil, err
	}
	url := ""
	urls := 0
	var specs []string
	for _, r := range vc.records {
		if !r.hasValue {
			return "", nil, nil, unsupported{"config del remoto"}
		}
		sec, sub, name, ok := splitConfigKey(r.name)
		if !ok {
			continue
		}
		lsec, lname := strings.ToLower(sec), strings.ToLower(name)
		// protocol.*, submodule.* y fetch.recurseSubmodules se leen igual en
		// la vista: el config local se copia (o se aplana) y el global y el de
		// sistema son los mismos archivos para los dos gitdirs. include e
		// includeIf se aplanan (viewconfig.go).
		switch lsec {
		case "url", "extensions", "transfer":
			return "", nil, nil, unsupported{"config " + lsec}
		}
		if lsec != "remote" || sub != remote {
			continue
		}
		switch lname {
		case "url":
			urls++
			url = r.value
		case "fetch":
			specs = append(specs, r.value)
		case "uploadpack":
			// git fetch y ls-remote leen remote.<nombre>.uploadpack del
			// config efectivo. La vista lo conserva: sin includes copia el
			// archivo local, y con includes writeFlat lo aplana en el mismo
			// ámbito. No hace falta reescribir el comando.
		default:
			return "", nil, nil, unsupported{"remote." + lname}
		}
	}
	if urls != 1 || url == "" || len(specs) == 0 {
		return "", nil, nil, unsupported{"remoto sin url o sin refspec"}
	}
	return url, specs, vc, nil
}

func remoteNameOK(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for i, r := range name {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9' && i > 0:
		case (r == '.' || r == '_' || r == '-') && i > 0:
		default:
			return false
		}
	}
	return true
}

func splitConfigKey(key string) (section, subsection, name string, ok bool) {
	i := strings.IndexByte(key, '.')
	j := strings.LastIndexByte(key, '.')
	if i <= 0 || j < i || j == len(key)-1 {
		return "", "", "", false
	}
	section = key[:i]
	if i == j {
		return section, "", key[i+1:], true
	}
	return section, key[i+1 : j], key[j+1:], true
}

func lsRemoteMap(remote string) (map[string]string, []byte, error) {
	cmd := gitCmd("ls-remote", "--", remote)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return nil, stderr.Bytes(), err
		}
		return nil, stderr.Bytes(), unsupported{"ls-remote"}
	}
	m := map[string]string{}
	text := strings.TrimSuffix(stdout.String(), "\n")
	if text == "" {
		return m, stderr.Bytes(), nil
	}
	for _, line := range strings.Split(text, "\n") {
		oid, ref, ok := strings.Cut(line, "\t")
		if !ok || (len(oid) != 40 && len(oid) != 64) {
			return nil, stderr.Bytes(), unsupported{"ls-remote inesperado"}
		}
		if prev, exists := m[ref]; exists && prev != oid {
			return nil, stderr.Bytes(), unsupported{"ls-remote duplicado"}
		}
		m[ref] = oid
	}
	return m, stderr.Bytes(), nil
}

func revIn(vc *viewConfig, tmp, objects, rev string) (string, error) {
	cmd := gitCmd("--git-dir="+filepath.ToSlash(tmp), "rev-parse", "--verify", "--quiet", rev)
	cmd.Env = vc.env("GIT_OBJECT_DIRECTORY=" + objects)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func gitSilent(env []string, args ...string) error {
	cmd := gitCmd(args...)
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	return cmd.Run()
}

// gitdirPseudo: el selector nombra un archivo del gitdir fuera de refs/.
// Git lo lee como pseudo-ref (custom/checkpoint, ORIG_HEAD@{0}). La vista
// no lo copia, así que resolverlo acá daría «unknown commit» y el shell no.
func gitdirPseudo(sel, gitdir, common string) bool {
	name := sel
	if i := strings.IndexAny(sel, "~^:@"); i >= 0 {
		name = sel[:i]
	}
	if name == "" || strings.HasPrefix(name, "refs/") || strings.Contains(name, "..") {
		return false
	}
	rel := filepath.FromSlash(name)
	if filepath.IsAbs(rel) {
		return false
	}
	for _, dir := range []string{gitdir, common} {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, rel)
		st, err := os.Lstat(p)
		if err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// checkoutRelative: un selector que la vista del shell resuelve con la
// topología de worktrees o con el HEAD y las pseudo-refs del gitdir copiado.
func checkoutRelative(sel string) bool {
	if strings.HasPrefix(sel, "main-worktree/") || strings.HasPrefix(sel, "worktrees/") {
		return true
	}
	name := sel
	if i := strings.IndexAny(sel, "~^:"); i >= 0 {
		name = sel[:i]
	}
	if name == "" || name == "@" {
		return true
	}
	for _, r := range name {
		if !(r >= 'A' && r <= 'Z' || r == '_') {
			return false
		}
	}
	return true
}

// perWorktreeRef: los espacios de refs que Git guarda en el gitdir de cada
// worktree y no en el común.
func perWorktreeRef(rel string) bool {
	rel = filepath.ToSlash(rel)
	for _, ns := range []string{"worktree", "bisect", "rewritten"} {
		if rel == ns || strings.HasPrefix(rel, ns+"/") {
			return true
		}
	}
	return false
}

// copyViewRefs arma las refs de la vista. En el worktree principal es el
// almacén entero; en uno enlazado, las compartidas del común (sin las por
// worktree del principal) y encima las propias.
func copyViewRefs(gitdir, common, tmp string) error {
	if samePath(gitdir, common) {
		return copyRefStore(common, tmp, nil)
	}
	if err := copyRefStore(common, tmp, perWorktreeRef); err != nil {
		return err
	}
	own := filepath.Join(gitdir, "refs")
	if _, err := os.Lstat(own); os.IsNotExist(err) {
		return nil
	}
	return copyRefTree(own, filepath.Join(tmp, "refs"), func(rel string) bool { return rel != "." && !perWorktreeRef(rel) })
}

func copyRefStore(srcGit, dstGit string, skip func(string) bool) error {
	if err := copyRefTree(filepath.Join(srcGit, "refs"), filepath.Join(dstGit, "refs"), skip); err != nil {
		return err
	}
	return copyPackedRefs(srcGit, dstGit)
}

// copyRefTree copia las refs sueltas. skip recibe la ruta relativa a refs/ y
// saltea ese archivo o directorio entero.
func copyRefTree(srcRefs, dstRefs string, skip func(string) bool) error {
	return filepath.Walk(srcRefs, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("symlink")
		}
		rel, err := filepath.Rel(srcRefs, path)
		if err != nil {
			return err
		}
		if skip != nil && rel != "." && skip(rel) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dstRefs, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o777)
		}
		if !info.Mode().IsRegular() {
			return errors.New("ref no regular")
		}
		return copyFile(path, target)
	})
}

func copyPackedRefs(srcGit, dstGit string) error {
	packed := filepath.Join(srcGit, "packed-refs")
	st, err := os.Lstat(packed)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return errors.New("packed-refs")
	}
	return copyFile(packed, filepath.Join(dstGit, "packed-refs"))
}

func dirNonEmpty(path string) bool {
	ents, err := os.ReadDir(path)
	return err == nil && len(ents) > 0
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// removeTree borra el gitdir temporal. En Windows los packs quedan sólo
// lectura y el primer RemoveAll puede fallar.
func removeTree(path string) {
	if os.RemoveAll(path) == nil {
		return
	}
	_ = filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(path)
}
