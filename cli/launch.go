package main

// launch.go: el checkout aislado de `start --isolated` (y de
// reviewworkflow.checkout=isolated) y el repo aparte de `start --workspace`.
//
// --workspace reutiliza `workspace open`. --isolated crea un worktree bajo
// $XDG_STATE_HOME/git-review/reviews, igual que launch_review_checkout, y abre
// la review ahí. El pending del rango queda en ese worktree: el shell lo crea
// en el origen, lo copia y al salir borra el del origen. Una vez creado el
// directorio, un fallo no vuelve al shell: sale con la nota de archivos
// retenidos.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// effectiveLaunch es review_should_launch. --prepare y --workspace no lanzan.
// Un valor que no es isolated ni current es el die del shell, no un respaldo.
func (a startArgs) effectiveLaunch(extra map[string]string) (bool, error) {
	if a.prepare || a.workspace != "" || a.workspaceBad != "" {
		return false, nil
	}
	mode := a.checkout
	if mode == "" {
		if v, ok := os.LookupEnv("GIT_REVIEW_CHECKOUT"); ok && v != "" {
			mode = v
		} else if v := extra["reviewworkflow.checkout"]; v != "" && v != "\x00novalue" {
			mode = v
		}
	}
	switch mode {
	case "", "current":
		return false, nil
	case "isolated":
		return true, nil
	default:
		return false, stopMsg("reviewworkflow.checkout must be isolated or current")
	}
}

// refuseRecurse: con submodule.recurse=true el hijo no engancha la rama en
// silencio y corre review_checkout_tree. Eso queda en el shell.
func refuseRecurse() error {
	out, code, err := git("config", "--bool", "--get", "submodule.recurse")
	if err != nil || (code != 0 && code != 1) {
		return unsupported{"submodule.recurse"}
	}
	if code == 0 && strings.TrimRight(string(out), "\n") == "true" {
		return unsupported{"submodule.recurse"}
	}
	return nil
}

// matchesSeed es el control de review_open_branch con un checkout ya
// verificado: HEAD separado en la punta y el índice intacto. Si no, el shell
// muere antes de crear la rama.
func (p *startPlan) matchesSeed() error {
	if !p.managed {
		return nil
	}
	return matchSeed(p.tip)
}

// matchSeed es el control de review_open_branch en un checkout administrado:
// HEAD separado en la punta y el índice intacto.
func matchSeed(tip string) error {
	_, code, err := git("symbolic-ref", "--quiet", "HEAD")
	head, hcode, herr := gitOut("rev-parse", "--verify", "--quiet", "HEAD")
	_, dcode, derr := git("diff", "--cached", "--quiet", "--no-ext-diff", "--ignore-submodules=none", tip, "--")
	if err != nil || herr != nil || derr != nil || code == 0 || hcode != 0 || head != tip || dcode != 0 {
		return saveFailure{msg: "the isolated checkout no longer matches the selected review commit; reopen the review", code: 1}
	}
	return nil
}

func (r startResult) keepNote() {
	if r.retained != "" {
		fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", r.retained)
	}
}

// openWorkspace es el final de start con --workspace: la nota de lo ya
// revisado y workspace open. El padre que no existe vuelve al shell, que
// imprime el diagnóstico de su cd; para entonces no se imprimió nada.
func (p *startPlan) openWorkspace() (startResult, error) {
	native := nativePath(p.args.workspace)
	leaf := filepath.Base(native)
	if leaf == "" || leaf == "." || leaf == ".." || leaf == "/" || leaf == `\` {
		if len(p.stderr) > 0 {
			_, _ = os.Stderr.Write(p.stderr)
		}
		return startResult{}, dieMsg("choose a new workspace directory")
	}
	if _, _, err := resolveNewDir(p.args.workspace); err != nil {
		return startResult{}, err
	}
	if len(p.stderr) > 0 {
		_, _ = os.Stderr.Write(p.stderr)
	}
	// El rango del step usa el start sin plegar. El checkout y el diff, el
	// límite ya plegado. Sin pliegue los dos OID coinciden.
	args := []string{p.args.workspace, "--", p.lower, p.tip}
	if p.args.step {
		args = []string{"--step", "--checkout-base=" + p.lower, p.args.workspace, "--", p.bound, p.tip}
	}
	err := openReviewWorkspace(args)
	if err == nil {
		return startResult{}, nil
	}
	var f saveFailure
	if errors.As(err, &f) {
		return startResult{wrote: true}, err
	}
	return startResult{}, err
}

// launchOpen es launch_review_checkout para start, sin el segundo proceso:
// los OID ya están resueltos en el checkout de origen (includeIf incluido) y
// writeOpen corre después del chdir.
func (p *startPlan) launchOpen() (startResult, error) {
	root, err := reviewStateRoot()
	if err != nil {
		return startResult{}, err
	}
	if err := ensureStateOutside(root); err != nil {
		return startResult{}, err
	}
	if err := mkdirP(root); err != nil {
		return startResult{}, err
	}
	parent, err := mktempDir(root + "/review.XXXXXX")
	if err != nil {
		return startResult{}, err
	}
	destPOSIX := strings.TrimRight(parent, "/") + "/checkout"
	res := startResult{retained: destPOSIX}
	destNative := nativePath(destPOSIX)
	if _, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "worktree", "add", "-q", "--detach", "--no-checkout", "--", destNative, p.tip); err != nil {
		return res, err
	}
	if err := dropLocalEnv(); err != nil {
		return res, err
	}
	if err := os.Chdir(destNative); err != nil {
		return res, saveFailure{code: 1}
	}
	gd, code, err := gitOut("rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 || gd == "" {
		return res, saveFailure{code: 1}
	}
	if err := os.WriteFile(nativePath(gd)+"/review-checkout-origin", []byte(p.gitdir+"\n"), 0o666); err != nil {
		return res, saveFailure{code: 1}
	}
	if _, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "read-tree", "-m", "-u", p.tip); err != nil {
		return res, err
	}
	w := &wsFinish{dest: destNative, env: os.Environ()}
	if err := verifyOpen(w); err != nil {
		return res, err
	}
	if err := p.writePending(); err != nil {
		return res, err
	}
	// El worktree nace separado en la punta. review_record_open_return no
	// guarda retorno, y el índice que engancha la rama es ese.
	p.ret = ""
	p.returnOID = p.tip
	opened, err := p.writeOpen()
	opened.retained = destPOSIX
	if err != nil {
		return opened, err
	}
	branch, code, err := git("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || code != 0 {
		return opened, saveFailure{code: 1}
	}
	if !strings.HasPrefix(strings.TrimRight(string(branch), "\n"), "review/") {
		return opened, saveFailure{msg: "isolated launch did not start a review", code: 1}
	}
	top, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 || top == "" {
		return opened, saveFailure{code: 1}
	}
	if _, err := gitW(nil, "config", "branch.review/"+p.src+".reviewworkspacepath", top); err != nil {
		return opened, err
	}
	opened.stdout = append(opened.stdout, []byte("review-checkout\t"+top+"\n")...)
	opened.retained = ""
	return opened, nil
}

// writePending es el commit de write_start_prepared_range, escrito en el
// worktree nuevo. Con --prepared no se acuña otro: se copian las refs que
// el shell leyó en el origen (pending, draft y draft-key). El token no es
// reproducible; la paridad lo normaliza.
func (p *startPlan) writePending() error {
	if p.args.prepared != "" {
		if len(p.launchRefs) == 0 {
			return saveFailure{code: 1}
		}
		var script strings.Builder
		for _, line := range p.launchRefs {
			oid, ref, ok := strings.Cut(line, " ")
			if !ok || oid == "" || ref == "" {
				return saveFailure{code: 1}
			}
			fmt.Fprintf(&script, "update %s %s\n", ref, oid)
		}
		if gitStdin(script.String(), "-c", "core.hooksPath=/dev/null", "update-ref", "--no-deref", "--stdin") != nil {
			return saveFailure{code: 1}
		}
		return nil
	}
	pack, err := p.rangeCommit(true)
	if err != nil {
		return saveFailure{code: 1}
	}
	nonce, err := createTemp(p.gitdir + "/start")
	if err != nil {
		return saveFailure{code: 1}
	}
	os.Remove(nonce)
	token := blobID(p.format, []byte(fmt.Sprintf("%s\n%d\n", nonce, os.Getpid())))
	if _, err := gitW(nil, "update-ref", "refs/worktree/review-start/pending/"+token, pack); err != nil {
		return err
	}
	return nil
}

func reviewStateRoot() (string, error) {
	root := os.Getenv("XDG_STATE_HOME")
	if root == "" {
		home := os.Getenv("HOME")
		if home == "" {
			return "", unsupported{"sin HOME"}
		}
		root = strings.TrimRight(home, "/") + "/.local/state"
	}
	return strings.TrimRight(root, "/") + "/git-review/reviews", nil
}

// ensureStateOutside es prepare_workspace_state_directory hasta el die, sin
// el mkdir: un directorio de estado dentro de un repo no llega a crearse.
func ensureStateOutside(posixRoot string) error {
	ancestor := nativePath(posixRoot)
	for {
		if st, err := os.Stat(ancestor); err == nil && st.IsDir() {
			break
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return unsupported{"directorio de estado inaccesible"}
		}
		ancestor = parent
	}
	env, err := nestedEnv()
	if err != nil {
		return err
	}
	if insideRepo(ancestor, env) {
		return stopMsg("the workspace state directory must be outside existing Git repositories")
	}
	return nil
}

// nestedEnv es el entorno de review_enter_nested_worktree: sin las variables
// locales, salvo GIT_CONFIG_PARAMETERS y GIT_CONFIG_COUNT.
func nestedEnv() ([]string, error) {
	out, code, err := git("rev-parse", "--local-env-vars")
	if err != nil || code != 0 {
		return nil, unsupported{"local-env-vars"}
	}
	drop := map[string]bool{}
	for _, k := range strings.Fields(string(out)) {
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
	return env, nil
}

func dropLocalEnv() error {
	env, err := nestedEnv()
	if err != nil {
		return saveFailure{code: 1}
	}
	// os.Unsetenv de lo que nestedEnv ya sacó. Se reconstruye el proceso
	// para que el git de writeOpen, que hereda el entorno, no arrastre
	// GIT_DIR del origen.
	keep := map[string]bool{}
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		keep[k] = true
	}
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if !keep[k] {
			os.Unsetenv(k)
		}
	}
	return nil
}

func mkdirP(posix string) error {
	cmd := shellCmd("-c", `mkdir -p -- "$1"`, "sh", posix)
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if cmd.Run() != nil {
		return verbExit{code: 1}
	}
	return nil
}

func mktempDir(pattern string) (string, error) {
	cmd := shellCmd("-c", `mktemp -d -- "$1"`, "sh", pattern)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if cmd.Run() != nil {
		return "", verbExit{code: 1}
	}
	parent := strings.TrimRight(out.String(), "\r\n")
	if parent == "" {
		return "", verbExit{code: 1}
	}
	return parent, nil
}
