package main

// clean_ws.go: accept_workspace_finish para una salida independiente y para
// un checkout administrado. El journal (reviewworkspacesourceundo), un
// checkout de salida enlazado al origen y la vuelta por reflog de un start
// detached antiguo vuelven al shell antes de escribir. Después del lock del
// índice la vuelta no vuelve al shell: sale con el mismo error.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// wsClose es el plan de aceptación de un reviewworkspacefinish ya verificado,
// o la muerte temprana (earlyDie) después de preparar la custodia.
type wsClose struct {
	managed, doReturn            bool
	earlyDie                     string
	retBranch, retHead           string
	detach                       bool
	inHead, inIndex, inTree, mat string
	top                          string
	icase                        bool
}

// custodyBeforeVerify: el shell lo rechaza en el preflight, antes de mirar la
// salida. Republicar y un compare con undo ocurren después, en la preparación.
func custodyBeforeVerify(err error) bool {
	var u unsupported
	if errors.As(err, &u) {
		switch u.why {
		case "hay que republicar comentarios", "compare con undo":
			return false
		}
	}
	return true
}

func custodyLockError(err error) error {
	var u unsupported
	if !errors.As(err, &u) {
		return err
	}
	switch u.why {
	case "contexto de comentarios bloqueado":
		return saveFailure{msg: "comments context is locked", code: 1}
	case "no se pudo crear el directorio de locks":
		return saveFailure{msg: "could not create comments lock directory", code: 1}
	case "no se pudo registrar el dueño del lock":
		return saveFailure{msg: "could not record comments lock owner", code: 1}
	default:
		return err
	}
}

// holdCustody toma el lock y, si prepare, publica lo que el plan dejó listo.
// El llamador suelta el lock. Sin sesión no hace nada.
func (c *cleaner) holdCustody(plan *custodyPlan, prepare bool) (*saveCtx, error) {
	if plan == nil || plan.s == nil || plan.s.session == "" {
		return nil, nil
	}
	s := plan.s
	if err := s.lock(); err != nil {
		return nil, custodyLockError(err)
	}
	c.wrote = true
	if err := c.recheck(s); err != nil {
		s.unlock()
		return nil, err
	}
	if !prepare {
		return s, nil
	}
	if plan.publish != nil && plan.publish.publish {
		if err := s.publishCompare(plan.publish); err != nil {
			s.unlock()
			return nil, err
		}
	}
	if plan.keepRef != "" {
		if err := keepRevisions(plan.keepRef, plan.keepDocs...); err != nil {
			s.unlock()
			return nil, err
		}
	}
	return s, nil
}

func dropHeldSession(s *saveCtx) error {
	if s == nil {
		return nil
	}
	if s.safeCommentsPath(s.ccDir) != nil {
		s.unlock()
		return saveFailure{msg: "unsafe comments path: " + s.ccDir, code: 1}
	}
	if err := os.RemoveAll(s.ccDir); err != nil {
		s.unlock()
		return saveFailure{code: 1}
	}
	s.unlock()
	return nil
}

// planWorkspace decide el cierre. die es un rechazo de la verificación, antes
// de la custodia: el llamador no sigue con otras ramas. err vuelve al shell
// sin haber escrito.
func (c *cleaner) planWorkspace(branch, cur, path string, cfg *config, occupied map[string]bool) (*wsClose, string, error) {
	pfx := "branch." + branch + "."
	if cfg.get(pfx+"reviewworkspacesourceundo") != "" {
		return nil, "", unsupported{"cierre con journal"}
	}
	// La config guarda la ruta tal como la escribió git (en Windows puede ser
	// POSIX). El proceso la abre en forma nativa; la comparación del toplevel
	// sigue siendo el texto exacto.
	native := nativePath(path)
	st, err := os.Lstat(native)
	if err != nil || !st.IsDir() {
		if err == nil && st.Mode()&os.ModeSymlink != 0 {
			return nil, "", unsupported{"salida por enlace"}
		}
		return nil, "could not verify the finish checkout at " + path, nil
	}
	gst, err := os.Lstat(filepath.Join(native, ".git"))
	if err != nil || !gst.IsDir() {
		if err != nil {
			return nil, "could not verify the finish checkout at " + path, nil
		}
		return nil, "", unsupported{"cierre hacia el origen"}
	}
	if _, err := os.Lstat(filepath.Join(native, ".git", "commondir")); err == nil {
		return nil, "", unsupported{"cierre hacia el origen"}
	}
	tip := cfg.get(pfx + "reviewtip")
	if tip == "" {
		return nil, "", unsupported{"sin reviewtip"}
	}
	session := cfg.get(pfx + "reviewcommentssession")
	input, die, err := verifyFinishOutput(branch, path, native, session, tip)
	if err != nil || die != "" {
		return nil, die, err
	}
	ws := &wsClose{}
	if branch != cur {
		return ws, "", nil
	}
	if cfg.get(pfx+"reviewworkspacepath") != "" {
		ws.managed = true
		return ws, "", nil
	}
	ws.doReturn = true
	if err := c.planReturn(ws, branch, input, cfg, occupied); err != nil {
		return nil, "", err
	}
	return ws, "", nil
}

// nativePath abre una ruta de git en este proceso. En Windows un /c/... de
// Git Bash no es un directorio para os; cygpath -w lo deja en C:\...
func nativePath(p string) string {
	if runtime.GOOS != "windows" || p == "" || (len(p) >= 2 && p[1] == ':') {
		return p
	}
	out, err := exec.Command("cygpath", "-w", "--", p).Output()
	if err != nil {
		return p
	}
	if w := strings.TrimRight(string(out), "\r\n"); w != "" {
		return w
	}
	return p
}

// verifyFinishOutput es la rama independiente de verify_finish_output. El
// mensaje de identidad ajena queda tragado, como el 2>/dev/null del shell.
// dir es la ruta nativa; checkout es el texto de la config, que tiene que
// coincidir con show-toplevel sin reescribirlo.
func verifyFinishOutput(branch, checkout, dir, session, tip string) (string, string, error) {
	owner, code, err := runGit(true, "rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 {
		return "", "", unsupported{"no se pudo leer el gitdir"}
	}
	owner = strings.TrimRight(owner, "\n")
	prefix, code, err := finishGit(dir, "rev-parse", "--show-prefix")
	if err != nil || code != 0 || strings.TrimRight(prefix, "\n") != "" {
		return "", "could not verify the finish checkout at " + checkout, nil
	}
	if finishLocal(dir, "reviewworkspace.finishowner") != owner ||
		finishLocal(dir, "reviewworkspace.finishsource") != branch ||
		finishLocal(dir, "reviewworkspace.finishsession") != session {
		return "", "could not verify the finish checkout at " + checkout, nil
	}
	got, code, err := finishGit(dir, "rev-parse", "--verify", "--quiet", "refs/review-workspace/finish-tip")
	if err != nil || code != 0 || strings.TrimRight(got, "\n") != tip {
		return "", "could not verify the finish checkout at " + checkout, nil
	}
	top, code, err := finishGit(dir, "rev-parse", "--show-toplevel")
	if err != nil || code != 0 || strings.TrimRight(top, "\n") != checkout {
		return "", "could not verify the finish checkout at " + checkout, nil
	}
	if _, code, err = finishGit(dir, "cat-file", "-e", "refs/review-workspace/finish-tree^{tree}"); err != nil || code != 0 {
		return "", "cannot verify the finish snapshots; undo this finish and run it again", nil
	}
	in, code, err := finishGit(dir, "config", "--local", "reviewworkspace.finishinput")
	if err != nil || code != 0 {
		return "", "", nil
	}
	return strings.TrimRight(in, "\n"), "", nil
}

func finishLocal(dir, key string) string {
	v, code, err := finishGit(dir, "config", "--local", "--get", key)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimRight(v, "\n")
}

func (c *cleaner) planReturn(ws *wsClose, branch, input string, cfg *config, occupied map[string]bool) error {
	pfx := "branch." + branch + "."
	head, index, tree, mat, ok := parseFinishInput(input)
	if !ok {
		ws.earlyDie = "cannot verify the finish snapshots; undo this finish and run it again"
		if input != "" {
			ws.earlyDie = "invalid finish checkout snapshot"
		}
		return nil
	}
	ws.inHead, ws.inIndex, ws.inTree, ws.mat = head, index, tree, mat
	ret := cfg.get(pfx + "reviewreturn")
	if ret != "" {
		if ret == branch {
			ws.earlyDie = "invalid starting branch for this review"
			return nil
		}
		got, code, err := runGit(true, "show-ref", "--hash", "--verify", "refs/heads/"+ret)
		if err != nil {
			return err
		}
		if code != 0 {
			ws.earlyDie = "return branch '" + ret + "' is missing"
			return nil
		}
		if occupied["refs/heads/"+ret] {
			ws.earlyDie = "return branch '" + ret + "' is checked out in another worktree"
			return nil
		}
		ws.retBranch = ret
		ws.retHead = strings.TrimRight(got, "\n")
	} else {
		commit := cfg.get(pfx + "reviewreturncommit")
		if commit == "" {
			return unsupported{"vuelta por reflog"}
		}
		oid, code, err := runGit(true, "rev-parse", "--verify", "--quiet", commit+"^{commit}")
		if err != nil {
			return err
		}
		oid = strings.TrimRight(oid, "\n")
		if code != 0 || oid != commit {
			ws.earlyDie = "starting commit '" + commit + "' is unavailable"
			return nil
		}
		ws.retHead = oid
		ws.detach = true
	}
	top, code, err := runGit(true, "rev-parse", "--show-toplevel")
	if err != nil || code != 0 {
		return unsupported{"no se pudo leer el toplevel"}
	}
	ws.top = strings.TrimRight(top, "\n")
	icase, code, _ := runGit(true, "config", "--bool", "core.ignorecase")
	ws.icase = code == 0 && strings.TrimRight(icase, "\n") == "true"
	guard := &saveCtx{top: ws.top, checkoutTree: ws.retHead, icase: ws.icase}
	if err := guard.guardCheckout(); err != nil {
		return guardStop(err)
	}
	if err := noHandover(ws.top, ws.retHead); err != nil {
		return err
	}
	ref, _, _ := runGit(true, "symbolic-ref", "--quiet", "--short", "HEAD")
	curHead, c1, e1 := runGit(true, "rev-parse", "--verify", "HEAD")
	idx, c2, e2 := runGit(true, "-c", "core.hooksPath=/dev/null", "write-tree")
	if e1 != nil || e2 != nil {
		return unsupported{"no se pudo leer el checkout"}
	}
	if c1 != 0 || c2 != 0 || strings.TrimRight(ref, "\n") != branch ||
		strings.TrimRight(curHead, "\n") != ws.inHead || strings.TrimRight(idx, "\n") != ws.inIndex {
		ws.earlyDie = "review checkout changed after finish; undo and finish again to include the new work"
	}
	return nil
}

func parseFinishInput(input string) (head, index, tree, mat string, ok bool) {
	f := strings.Fields(input)
	if len(f) != 4 || !lowerHex(f[3]) || len(f[3]) != len(f[0]) {
		return "", "", "", "", false
	}
	return f[0], f[1], f[2], f[3], true
}

func lowerHex(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (c *cleaner) acceptWorkspace(j cleanJob) error {
	s, err := c.holdCustody(j.custody, true)
	if err != nil {
		return err
	}
	if j.ws.earlyDie != "" {
		if s != nil {
			s.unlock()
		}
		return dieMsg(j.ws.earlyDie)
	}
	if j.ws.doReturn {
		if err := c.returnCheckout(j); err != nil {
			if s != nil {
				s.unlock()
			}
			return err
		}
	} else if j.ws.managed {
		head, code, err := runGit(false, "rev-parse", "--verify", "HEAD")
		if err != nil || code != 0 || detachCheckout(strings.TrimRight(head, "\n")) != nil {
			if s != nil {
				s.unlock()
			}
			return saveFailure{code: 1}
		}
	}
	if err := dropHeldSession(s); err != nil {
		return err
	}
	c.wrote = true
	if err := gitLive("branch", "-D", j.branch); err != nil {
		return err
	}
	c.cleaned = true
	return nil
}

// returnCheckout es return_from_workspace_finish en el caso sin anidados. El
// índice vivo no se toca hasta el mv final; el candidato es index.lock.
func (c *cleaner) returnCheckout(j cleanJob) error {
	ws := j.ws
	index, code, err := runGit(true, "rev-parse", "--git-path", "index")
	if err != nil || code != 0 {
		return saveFailure{code: 1}
	}
	index = strings.TrimRight(index, "\n")
	lock := index + ".lock"
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return dieMsg("the Git index is locked")
		}
		return saveFailure{code: 1}
	}
	_ = f.Close()
	c.wrote = true
	removeLock := func() {
		_ = os.Remove(lock)
		_ = os.Remove(lock + ".lock")
	}
	if err := injectArgs("cp", "-p", index, lock); err != nil {
		removeLock()
		return saveFailure{code: 1}
	}
	if err := copyPreserving(index, lock); err != nil {
		removeLock()
		return saveFailure{code: 1}
	}
	ref, _, _ := runGit(true, "symbolic-ref", "--quiet", "--short", "HEAD")
	head, herr := gitIndex("", "rev-parse", "--verify", "HEAD")
	idx, ierr := gitIndex(lock, "-c", "core.hooksPath=/dev/null", "write-tree")
	if herr != nil || ierr != nil || strings.TrimRight(ref, "\n") != j.branch || head != ws.inHead || idx != ws.inIndex {
		removeLock()
		if herr != nil || ierr != nil {
			return saveFailure{code: 1}
		}
		return dieMsg("review checkout changed after finish; undo and finish again to include the new work")
	}
	if _, err := gitIndex(lock, "-c", "core.splitIndex=false", "add", "-A"); err != nil {
		removeLock()
		return err
	}
	tree, err := gitIndex(lock, "-c", "core.hooksPath=/dev/null", "write-tree")
	if err != nil || tree != ws.inTree {
		removeLock()
		if err != nil {
			return err
		}
		return dieMsg("review checkout changed after finish; undo and finish again to include the new work")
	}
	if _, err := gitIndex(lock, "-c", "core.hooksPath=/dev/null", "read-tree", "-m", "-u", ws.inTree, ws.retHead); err != nil {
		c.abortReturn(lock, j.branch, ws.retHead, ws.inTree)
		return err
	}
	args := []string{"-c", "core.hooksPath=/dev/null", "switch", "-q", "--no-guess", "--no-overwrite-ignore"}
	if ws.detach {
		args = append(args, "--detach", ws.retHead)
	} else {
		args = append(args, "--", ws.retBranch)
	}
	if _, err := gitIndex(lock, args...); err != nil {
		c.abortReturn(lock, j.branch, ws.retHead, ws.inTree)
		return err
	}
	back := ws.retBranch
	if back == "" {
		back = ws.retHead
	}
	cur, _, _ := runGit(true, "symbolic-ref", "--quiet", "--short", "HEAD")
	cur = strings.TrimRight(cur, "\n")
	if ws.retBranch != "" {
		if cur != ws.retBranch {
			removeLock()
			return dieMsg("could not return to " + back)
		}
	} else if headNow, _ := gitIndex("", "rev-parse", "--verify", "HEAD"); headNow != ws.retHead {
		removeLock()
		return dieMsg("could not return to " + back)
	}
	actual, err := gitIndex("", "rev-parse", "--verify", "HEAD")
	if err != nil {
		removeLock()
		return err
	}
	if actual != ws.retHead {
		candidate, err := gitIndex(lock, "-c", "core.hooksPath=/dev/null", "write-tree")
		if err != nil || !restoreGuard(ws.top, actual, ws.icase) {
			c.abortReturn(lock, j.branch, ws.retHead, ws.inTree)
			if err != nil {
				return err
			}
			return saveFailure{code: 1}
		}
		if _, err := gitIndex(lock, "-c", "core.hooksPath=/dev/null", "read-tree", "-m", "-u", candidate, actual); err != nil {
			c.abortReturn(lock, j.branch, ws.retHead, ws.inTree)
			return err
		}
	}
	// El shell publica con `mv -f`. Un mv del PATH (la prueba que rechaza
	// `.git/index.lock`) tiene que ver esos argumentos; el rename en proceso
	// no lo dispara. Sin mv en el PATH queda el rename.
	if err := injectArgs("mv", "-f", lock, index); err != nil {
		return c.publishFailed(lock, index, j.branch, ws.inHead, ws.inTree)
	}
	if err := moveIndex(lock, index); err != nil {
		return c.publishFailed(lock, index, j.branch, ws.inHead, ws.inTree)
	}
	return nil
}

// moveIndex es `mv -f src dst`. LookPath respeta el mv falso del PATH.
func moveIndex(src, dst string) error {
	mv, err := exec.LookPath("mv")
	if err != nil {
		return os.Rename(src, dst)
	}
	cmd := exec.Command(mv, "-f", src, dst)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// abortReturn es recover_return_checkout con return_started=1: si seguimos en
// la review y el candidato ya es el árbol de vuelta, restaura los archivos.
func (c *cleaner) abortReturn(lock, reviewBranch, retHead, inputTree string) {
	ref, _, _ := runGit(true, "symbolic-ref", "--quiet", "--short", "HEAD")
	if strings.TrimRight(ref, "\n") != reviewBranch {
		_ = os.Remove(lock)
		_ = os.Remove(lock + ".lock")
		return
	}
	tree, err := gitIndex(lock, "-c", "core.hooksPath=/dev/null", "write-tree")
	retTree, code, _ := runGit(true, "rev-parse", "--verify", retHead+"^{tree}")
	if err == nil && code == 0 && tree == strings.TrimRight(retTree, "\n") {
		if _, rerr := gitIndex(lock, "-c", "core.hooksPath=/dev/null", "read-tree", "-m", "-u", retHead, inputTree); rerr != nil {
			fmt.Fprintln(os.Stderr, "error: could not restore the review checkout after the failed switch")
		}
	}
	_ = os.Remove(lock)
	_ = os.Remove(lock + ".lock")
}

func (c *cleaner) publishFailed(lock, index, reviewBranch, inputHead, inputTree string) error {
	args := []string{"-c", "core.hooksPath=/dev/null", "switch", "-q", "--no-guess", "--no-overwrite-ignore", "--", reviewBranch}
	switched := false
	if _, err := gitIndex(lock, args...); err == nil {
		head, herr := gitIndex("", "rev-parse", "--verify", "HEAD")
		if herr == nil && head == inputHead {
			switched = true
			if _, rerr := gitIndex(lock, "-c", "core.hooksPath=/dev/null", "read-tree", "-m", "-u", inputHead, inputTree); rerr != nil {
				fmt.Fprintln(os.Stderr, "error: could not restore the original review files")
			}
			_ = os.Remove(lock)
			_ = os.Remove(lock + ".lock")
		}
	}
	if !switched {
		fmt.Fprintf(os.Stderr, "note: return checkout index retained at %s; the review and finish output were kept\n", lock)
	}
	return dieMsg("could not publish the return checkout index")
}

// gitIndex corre git con GIT_INDEX_FILE. index vacío lo quita: HEAD no debe
// leer el candidato.
func gitIndex(index string, args ...string) (string, error) {
	cmd := gitCmd(args...)
	cmd.Env = withoutEnv("GIT_INDEX_FILE")
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	err := cmd.Run()
	if err == nil {
		return strings.TrimRight(out.String(), "\n"), nil
	}
	// El shell hace `git … || exit 1`: el fatal de git queda en stderr y el
	// verbo sale 1, no con el 128 de git.
	return strings.TrimRight(out.String(), "\n"), saveFailure{code: 1}
}

// finishGit es git en la salida, sin las variables locales de este repo. El
// shell hace lo mismo en review_enter_nested_worktree y traga el stderr.
func finishGit(dir string, args ...string) (string, int, error) {
	cmd := gitCmd(args...)
	cmd.Dir = dir
	cmd.Env = nestedRepoEnv()
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if err == nil {
		return out.String(), 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), exit.ExitCode(), nil
	}
	return "", -1, err
}

func nestedRepoEnv() []string {
	drop := map[string]bool{}
	for _, k := range localRepoEnv {
		if k == "GIT_CONFIG_PARAMETERS" || k == "GIT_CONFIG_COUNT" {
			continue
		}
		drop[k] = true
	}
	var env []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if !drop[k] {
			env = append(env, e)
		}
	}
	return env
}
