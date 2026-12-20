package main

// launch.go: el checkout aislado de `start --isolated` y de
// reviewworkflow.checkout=isolated.
//
// Crea un worktree bajo $XDG_STATE_HOME/git-review/reviews, igual que
// launch_review_checkout, y abre la review ahí. El pending del rango queda
// en ese worktree. Una vez creado el directorio, un fallo no vuelve al
// shell: sale con la nota de archivos retenidos.

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// effectiveLaunch es review_should_launch. --prepare no lanza.
// Un valor que no es isolated ni current es el die del shell, no un respaldo.
func (a startArgs) effectiveLaunch(extra map[string]string) (bool, error) {
	if a.prepare {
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

// launchOpen opens the review in a checkout of its own. Every commit was
// resolved in the checkout of origin, includeIf configuration included.
func (p *startPlan) launchOpen() (outcome, error) {
	refs, err := p.checkoutRefs()
	if err != nil {
		return outcome{}, err
	}
	dest, err := openCheckout(p.gitdir, p.tip, refs, func(dest string) { armUndo(outcome{retained: dest}.keepNote) })
	if err != nil {
		return outcome{retained: dest}, err
	}
	// The worktree is born detached at the tip: there is nowhere to return to.
	p.returnRef, p.returnOID = "", p.tip
	opened, err := p.writeOpen()
	opened.retained = dest
	if err != nil {
		return opened, err
	}
	row, err := recordCheckout("review/" + p.src)
	if err != nil {
		return opened, err
	}
	opened.stdout = append(opened.stdout, row...)
	opened.retained = ""
	return opened, nil
}

// openCheckout creates a linked worktree for a review, detached at seed, and
// moves this process into it. origin is the Git directory that keeps the
// comments and drafts; refs are "<oid> <ref>" lines to write in the new
// worktree. Once the directory exists it is returned even on an error, and
// created runs with it.
func openCheckout(origin, seed string, refs []string, created func(dest string)) (string, error) {
	root, err := stateRoot("reviews")
	if err != nil {
		return "", err
	}
	parent, err := os.MkdirTemp(root, "review.")
	if err != nil {
		return "", stopMsg("could not create a directory in " + root)
	}
	dest := filepath.ToSlash(parent) + "/checkout"
	created(dest)
	if _, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "worktree", "add", "-q", "--detach", "--no-checkout", "--", dest, seed); err != nil {
		return dest, err
	}
	dropLocalEnv()
	if err := os.Chdir(dest); err != nil {
		return dest, stopMsg("could not enter " + dest)
	}
	gitdir, code, err := gitOut("rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 || gitdir == "" {
		return dest, stopMsg("could not read the new checkout")
	}
	if err := os.WriteFile(gitdir+"/review-checkout-origin", []byte(origin+"\n"), 0o666); err != nil {
		return dest, stopMsg("could not write in the Git directory of the new checkout")
	}
	if _, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "read-tree", "-m", "-u", seed); err != nil {
		return dest, err
	}
	if err := verifyCheckout(repoAt{dir: dest, env: os.Environ()}); err != nil {
		return dest, err
	}
	if len(refs) == 0 {
		return dest, nil
	}
	var script strings.Builder
	for _, line := range refs {
		oid, ref, _ := strings.Cut(line, " ")
		fmt.Fprintf(&script, "update %s %s\n", ref, oid)
	}
	return dest, gitStdin(script.String(), "-c", "core.hooksPath=/dev/null", "update-ref", "--no-deref", "--stdin")
}

// recordCheckout writes where the review lives, once it is open, and returns
// the line that tells the caller.
func recordCheckout(branch string) ([]byte, error) {
	head, code, err := gitOut("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || code != 0 || head != branch {
		return nil, stopMsg("isolated launch did not start a review")
	}
	top, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 || top == "" {
		return nil, stopMsg("could not read the new checkout")
	}
	_, err = gitW(nil, "config", "branch."+branch+".reviewworkspacepath", top)
	return []byte("review-checkout\t" + top + "\n"), err
}

// checkoutRefs are the refs that pin the range in the new worktree: the ones
// of the saved range, or a fresh one.
func (p *startPlan) checkoutRefs() ([]string, error) {
	if p.saved {
		return p.launchRefs, nil
	}
	pack, err := p.rangeCommit(true)
	if err != nil {
		return nil, err
	}
	return []string{pack + " refs/worktree/review-start/pending/" + newToken(p.format)}, nil
}

// newToken names a prepared range. It only has to be unique and shaped like
// an object id.
func newToken(format string) string {
	var seed [32]byte
	_, _ = rand.Read(seed[:])
	return blobID(format, seed[:])
}

// stateRoot is the directory of the checkouts that Git Review creates, outside
// any repository: they would show up there as untracked files.
func stateRoot(kind string) (string, error) {
	root := os.Getenv("XDG_STATE_HOME")
	if root == "" {
		home := os.Getenv("HOME")
		if home == "" {
			var err error
			if home, err = os.UserHomeDir(); err != nil {
				return "", stopMsg("set HOME or XDG_STATE_HOME to open an isolated checkout")
			}
		}
		root = nativePath(home) + "/.local/state"
	}
	root, err := filepath.Abs(nativePath(root))
	if err != nil {
		return "", stopMsg("could not read the current directory")
	}
	root = filepath.ToSlash(root) + "/git-review/" + kind
	existing := root
	for st, err := os.Stat(existing); err != nil || !st.IsDir(); st, err = os.Stat(existing) {
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", stopMsg("could not read " + root)
		}
		existing = parent
	}
	if insideRepo(existing) {
		return "", stopMsg("the workspace state directory must be outside existing Git repositories")
	}
	if err := os.MkdirAll(root, 0o777); err != nil {
		return "", stopMsg("could not create " + root)
	}
	return root, nil
}

// dropLocalEnv makes this process work on the new checkout: the variables that
// name the original one would win over the current directory.
func dropLocalEnv() {
	for _, key := range nestedEnvKeys() {
		os.Unsetenv(key)
	}
}
