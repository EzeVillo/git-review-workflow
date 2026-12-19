package main

// wsource.go: el `finish --onto-source` y `--update-source` de un checkout
// administrado (workspace finish --close-onto-source/--close-update-source)
// y el `finish --abort` de ese cierre.
//
// El cierre es el de wsfinish.go con la salida marcada con
// reviewworkspace.finishtarget. Al completarlo, publish_active_source_checkout
// importa el árbol corregido al repositorio, abre la rama de origen en un
// worktree nuevo (`<salida>/../source.XXXXXX/checkout`), carga ahí ese árbol,
// anota el journal branch.<review>.reviewworkspacesourceundo
// («<punta anterior|absent> <checkout>») y recién entonces crea la rama o la
// adelanta a la punta revisada (claim_active_source_checkout). La entrega de
// comentarios y reviewworkspacefinish apuntan a ese checkout.
//
// El abort (review_undo_workspace_source) rebobina la rama de origen a la
// punta anterior y suelta el HEAD de ese checkout en la punta, con un solo
// update-ref guardado por los dos oids desde el gitdir de la review. Antes de
// escribir comprueba lo mismo que la fase check del shell; un caso que el
// shell rechazaría, o reftable, vuelve al shell.

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// sourceCheckMessage es el die de finish_check_source, o "" si el estado vale
// para el destino.
func sourceCheckMessage(src, state string, update bool) string {
	switch {
	case state == "equal" && !update, state == "missing" && !update, state == "behind" && update:
		return ""
	case state == "behind":
		return "local " + src + " is not at the reviewed tip; use --update-source to fast-forward it, or finish on a separate branch"
	case state == "occupied":
		return "local " + src + " is checked out in another worktree; finish on a separate branch"
	}
	return "local " + src + " is not at the reviewed tip; finish on a separate branch"
}

// loadSourceTarget valida el destino de origen antes de escribir. Lo que
// finish_check_source rechaza lo dice el shell.
func (f *finCtx) loadSourceTarget() error {
	w := f.ws
	if f.r.key("reviewworkspacesourceundo") != "" {
		return unsupported{"journal de origen sin cierre"}
	}
	if strings.ContainsAny(f.src, globChars) {
		return unsupported{"nombre de rama con comodines"}
	}
	state, err := f.sourceState(f.src, f.tip)
	if err != nil {
		return err
	}
	if sourceCheckMessage(f.src, state, w.target == "update-source") != "" {
		return unsupported{"origen " + state + " en un workspace finish"}
	}
	return nil
}

// srcCmd corre git en el checkout de origen, sin las variables locales del
// repositorio (review_enter_nested_worktree).
func (w *wsFinish) srcCmd(dir string, args ...string) *exec.Cmd {
	cmd := gitCmd(args...)
	cmd.Dir = dir
	cmd.Env = append([]string{}, w.env...)
	return cmd
}

func (w *wsFinish) srcGit(dir string, args ...string) (string, error) {
	cmd := w.srcCmd(dir, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", saveFailure{code: 1}
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// srcQuiet corre git en el checkout de origen y devuelve la salida y el
// código, sin stderr (los `|| true` del shell).
func (w *wsFinish) srcQuiet(dir string, args ...string) (string, int) {
	cmd := w.srcCmd(dir, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return strings.TrimRight(out.String(), "\n"), exit.ExitCode()
		}
		return "", -1
	}
	return strings.TrimRight(out.String(), "\n"), 0
}

// sourceClaimed es review_workspace_source_claimed: el checkout tiene la rama
// y ningún otro worktree la tiene.
func (w *wsFinish) sourceClaimed(dir, ref string) bool {
	if head, _ := w.srcQuiet(dir, "symbolic-ref", "--quiet", "HEAD"); head != ref {
		return false
	}
	list, code := w.srcQuiet(dir, "worktree", "list", "--porcelain")
	if code != 0 {
		return false
	}
	n := 0
	for _, line := range strings.Split(list, "\n") {
		if line == "branch "+ref {
			n++
		}
	}
	return n == 1
}

// publishSource es publish_active_source_checkout <salida> <update> <entrega>
// sin journal: devuelve el checkout de origen ya publicado.
func (f *finCtx) publishSource(staged string) (string, error) {
	w := f.ws
	update := w.target == "update-source"
	ref := "refs/heads/" + f.src
	saved := w.dest
	w.dest = staged
	expected, err := w.outGit("write-tree")
	w.dest = saved
	if err != nil {
		return "", err
	}
	// finish_check_source otra vez: la rama pudo moverse desde la carga.
	f.oids["refs/heads/"+f.src] = ""
	if head, code, _ := gitOut("show-ref", "--hash", "--verify", ref); code == 0 {
		f.oids["refs/heads/"+f.src] = head
	}
	state, err := f.sourceState(f.src, f.tip)
	if err != nil {
		return "", saveFailure{code: 1}
	}
	if msg := sourceCheckMessage(f.src, state, update); msg != "" {
		return "", wsFail(msg)
	}
	old := f.oids["refs/heads/"+f.src]
	// Sólo los objetos nuevos desde la punta, del repositorio de salida al
	// del checkout.
	pack := w.queue + "/source.pack"
	if err := os.WriteFile(pack, nil, 0o666); err != nil {
		return "", saveFailure{code: 1}
	}
	w.dest = staged
	baseTree, err := w.outGit("rev-parse", f.tip+"^{tree}")
	if err == nil && expected != baseTree {
		cmd := w.outCmd(nil, "pack-objects", "--revs", "--stdout")
		cmd.Stdin = strings.NewReader(expected + "\n^" + baseTree + "\n")
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, os.Stderr
		if gitResult(cmd) != nil {
			err = saveFailure{code: 1}
		} else if werr := os.WriteFile(pack, buf.Bytes(), 0o666); werr != nil {
			err = saveFailure{code: 1}
		}
	}
	w.dest = saved
	if err != nil {
		return "", err
	}
	if st, serr := os.Stat(pack); serr == nil && st.Size() > 0 {
		cmd := gitCmd("index-pack", "--stdin")
		cmd.Stdin = bytes.NewReader(mustRead(pack))
		cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
		if gitResult(cmd) != nil {
			return "", saveFailure{code: 1}
		}
	}
	parent, err := mkdirTemp(filepath.ToSlash(filepath.Dir(staged)) + "/source")
	if err != nil {
		return "", saveFailure{code: 1}
	}
	dest := parent + "/checkout"
	add := []string{"-c", "core.hooksPath=/dev/null", "worktree", "add", "-q", "--detach", "--no-checkout", "--", dest, f.tip}
	if old != "" {
		add = []string{"-c", "core.hooksPath=/dev/null", "worktree", "add", "-q", "--no-checkout", "--", dest, f.src}
	}
	if _, err := gitW(nil, add...); err != nil {
		return "", saveFailure{code: 1}
	}
	recorded := false
	path, err := f.fillSource(dest, expected, old, ref, &recorded)
	if err != nil {
		// El trap del shell: suelta la rama que el worktree tomó si todavía no
		// hay journal, y avisa dónde quedó el checkout.
		if !recorded && old != "" {
			if head, _ := w.srcQuiet(dest, "symbolic-ref", "-q", "HEAD"); head == ref {
				if oid, _ := w.srcQuiet(dest, "rev-parse", "HEAD"); oid == old {
					_, _ = w.srcQuiet(dest, "-c", "core.hooksPath=/dev/null", "update-ref", "--no-deref", "HEAD", oid, oid)
				}
			}
		}
		fmt.Fprintf(os.Stderr, "note: source checkout files retained at %s\n", filepath.ToSlash(dest))
		return "", err
	}
	return path, nil
}

// fillSource carga el árbol corregido en el worktree nuevo, anota el journal
// y publica la rama (claim_active_source_checkout).
func (f *finCtx) fillSource(dest, expected, old, ref string, recorded *bool) (string, error) {
	w := f.ws
	if old != "" {
		head, _ := w.srcQuiet(dest, "symbolic-ref", "-q", "HEAD")
		oid, _ := w.srcQuiet(dest, "rev-parse", "HEAD")
		if head != ref || oid != old {
			return "", wsFail("the local source changed while opening its checkout")
		}
	}
	if _, err := w.srcGit(dest, "-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "read-tree", "-m", "-u", expected); err != nil {
		return "", err
	}
	if w.delivery != "absent" {
		const shared = ".review/comments.md"
		entry, err := w.srcGit(dest, "ls-files", "-t", "--", shared)
		if err != nil {
			return "", err
		}
		if entry == "S "+shared {
			for _, args := range [][]string{
				{"-c", "core.hooksPath=/dev/null", "checkout-index", "--ignore-skip-worktree-bits", "--", shared},
				{"-c", "core.hooksPath=/dev/null", "update-index", "--no-skip-worktree", "--", shared},
				{"-c", "core.hooksPath=/dev/null", "update-index", "--ignore-submodules", "--refresh"},
			} {
				if _, err := w.srcGit(dest, args...); err != nil {
					return "", err
				}
			}
		}
	}
	tree, err := w.srcGit(dest, "-c", "core.hooksPath=/dev/null", "write-tree")
	if err != nil {
		return "", err
	}
	if tree != expected {
		return "", wsFail("the source checkout index differs from the finished tree")
	}
	saved := w.dest
	w.dest = dest
	ok, verr := w.verifyTree()
	w.dest = saved
	if verr != nil || !ok {
		return "", wsFail("the filesystem could not represent the corrected source checkout exactly")
	}
	path, err := w.srcGit(dest, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	if w.delivery != "absent" {
		if _, err := f.workspaceSharedEntry(path); err != nil {
			return "", err
		}
	}
	before := old
	if before == "" {
		before = "absent"
	}
	if err := gitConfig("branch."+f.r.cur+".reviewworkspacesourceundo", before+" "+path); err != nil {
		return "", saveFailure{code: 1}
	}
	*recorded = true
	if err := f.claimSource(dest, before, ref, expected); err != nil {
		return "", err
	}
	return path, nil
}

// claimSource es claim_active_source_checkout <antes> <ref>.
func (f *finCtx) claimSource(dest, before, ref, expected string) error {
	w := f.ws
	if hist, err := f.historyError(f.r.cur); err != nil || hist != "" {
		if hist != "" {
			fmt.Fprintln(os.Stderr, "error: "+hist)
		}
		return saveFailure{code: 1}
	}
	current, err := w.srcGit(dest, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	_, symCode := w.srcQuiet(dest, "symbolic-ref", "--quiet", "HEAD")
	switch {
	case before == "absent" && symCode != 0:
		if current != f.tip {
			return wsFail("the source checkout changed before creating the PR branch")
		}
	case w.sourceClaimed(dest, ref):
		if current == f.tip && current != before {
			return nil
		}
		if current != before {
			return wsFail("the local source changed during finish")
		}
	default:
		return wsFail("the PR branch no longer belongs exclusively to the finish checkout")
	}
	tree, err := w.srcGit(dest, "-c", "core.hooksPath=/dev/null", "write-tree")
	if err != nil {
		return err
	}
	if _, code := w.srcQuiet(dest, "diff-files", "--quiet", "--ignore-submodules=all", "--"); tree != expected || code != 0 {
		return wsFail("the staged source checkout changed before publishing the PR branch")
	}
	if before == "absent" {
		_, err = w.srcGit(dest, "-c", "core.hooksPath=/dev/null", "switch", "-q", "--no-overwrite-ignore", "-c", f.src)
	} else if current != f.tip {
		_, err = w.srcGit(dest, "-c", "core.hooksPath=/dev/null", "update-ref", ref, f.tip, current)
	}
	return err
}

// ── Abort ───────────────────────────────────────────────────────────────────

// sourceUndo es el journal y lo que la fase check de
// review_undo_workspace_source ya miró.
type sourceUndo struct {
	before, path, tip, ref string
	current, restore       string
	outputID               string // worktrees/<id>: el gitdir del checkout de origen
	act                    bool   // hay que escribir (el checkout tiene la rama)
}

// loadSourceUndo es review_workspace_source_undo_record y la fase check. Un
// rechazo del shell, o un caso no cubierto, vuelve al shell.
func (f *finCtx) loadSourceUndo() (*sourceUndo, error) {
	r := f.r
	record := r.key("reviewworkspacesourceundo")
	if record == "" {
		// Un cierre anterior al journal: la salida es un checkout enlazado
		// de este repositorio que tiene la rama.
		path := r.key("reviewworkspacefinish")
		if path == "" {
			return nil, nil
		}
		st, err := os.Lstat(path + "/.git")
		if err != nil || st.IsDir() {
			return nil, nil
		}
		return nil, unsupported{"workspace finish en un checkout enlazado"}
	}
	before, path, ok := strings.Cut(record, " ")
	if !ok || before == "" || path == "" {
		return nil, unsupported{"journal de origen ilegible"}
	}
	if before != "absent" && !validToken(before) {
		return nil, unsupported{"journal de origen inválido"}
	}
	src, tip := r.key("reviewsource"), r.key("reviewtip")
	if src == "" || tip == "" || strings.ContainsAny(src, globChars) {
		return nil, unsupported{"metadatos del journal de origen"}
	}
	u := &sourceUndo{before: before, path: path, tip: tip, ref: "refs/heads/" + src}
	w := f.ws
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return nil, unsupported{"checkout de origen ausente"}
	}
	common, code := w.srcQuiet(path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	top, tcode := w.srcQuiet(path, "rev-parse", "--show-toplevel")
	if code != 0 || tcode != 0 || !sameDir(common, f.common) || top != path {
		return nil, unsupported{"el checkout de origen no es de este finish"}
	}
	if v, _ := w.srcQuiet(path, "config", "--local", "--get", "extensions.refstorage"); v == "reftable" {
		return nil, unsupported{"reftable"}
	}
	u.current, _ = w.srcQuiet(path, "rev-parse", "--verify", "--quiet", u.ref)
	attached, _ := w.srcQuiet(path, "symbolic-ref", "--quiet", "HEAD")
	u.restore = before
	if before == "absent" {
		if head, _ := w.srcQuiet(path, "rev-parse", "--verify", "HEAD"); u.current == "" && attached == "" && head == tip {
			return u, nil
		}
		u.restore = tip
	}
	if u.current != u.restore && (u.current != tip || attached != u.ref) {
		return nil, unsupported{"la rama de origen cambió después del finish"}
	}
	if attached != u.ref {
		return u, nil
	}
	if !w.sourceClaimed(path, u.ref) {
		return nil, unsupported{"la rama de origen está en otro worktree"}
	}
	gitdir, code := w.srcQuiet(path, "rev-parse", "--absolute-git-dir")
	if code != 0 || !isRegularFile(gitdir+"/commondir") {
		return nil, unsupported{"el checkout de origen no es de este finish"}
	}
	u.outputID = filepath.Base(gitdir)
	u.act = true
	return u, nil
}

// applySourceUndo es la fase apply: un solo update-ref --stdin desde el
// gitdir de la review, guardado por la rama y por el HEAD del checkout.
func (f *finCtx) applySourceUndo(u *sourceUndo) error {
	if u == nil || !u.act {
		return nil
	}
	var b strings.Builder
	if u.current == u.restore {
		fmt.Fprintf(&b, "verify %s %s\n", u.ref, u.current)
	} else {
		fmt.Fprintf(&b, "update %s %s %s\n", u.ref, u.restore, u.current)
	}
	fmt.Fprintf(&b, "option no-deref\nupdate worktrees/%s/HEAD %s %s\n", u.outputID, u.tip, u.current)
	cmd := f.ws.srcCmd(u.path, "--git-dir="+f.r.gitdir, "-c", "core.hooksPath=/dev/null", "update-ref", "--stdin")
	cmd.Stdin = strings.NewReader(b.String())
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if gitResult(cmd) != nil {
		return saveFailure{code: 1}
	}
	return nil
}
