package main

// workspace.go: la parte de los checkouts administrados (`start --isolated`,
// `compare --isolated`, `reviewworkflow.checkout=isolated`) que comparten los
// verbos portados. Esos checkouts son worktrees enlazados bajo
// $XDG_STATE_HOME/git-review/reviews/. Su gitdir lleva `review-checkout-origin`
// con el gitdir que guarda comentarios y borradores (review_persistence_gitdir),
// y la rama review/<src> lleva `reviewworkspacepath` con la raíz del checkout.
// save y abort no vuelven a una rama: sueltan el HEAD (review_detach_checkout)
// y el checkout queda como está.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// persistenceGitdir is the Git directory that keeps the comments and drafts of
// a checkout: its own, or the one that review-checkout-origin names in an
// isolated checkout.
func persistenceGitdir(gitdir string) (string, error) {
	marker := gitdir + "/review-checkout-origin"
	st, err := os.Lstat(marker)
	if errors.Is(err, fs.ErrNotExist) {
		return gitdir, nil
	}
	failed := stopMsg("could not resolve the review storage: " + marker + " does not name a Git directory of this repository")
	if err != nil || !st.Mode().IsRegular() {
		return "", failed
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		return "", failed
	}
	origin := strings.TrimRight(string(data), "\r\n")
	if fi, err := os.Stat(origin); err != nil || !fi.IsDir() {
		return "", failed
	}
	common, err := canonicalCommon()
	if err != nil {
		return "", failed
	}
	if of, err := canonicalCommon("--git-dir=" + origin); err != nil || of != common {
		return "", failed
	}
	return origin, nil
}

func canonicalCommon(pre ...string) (string, error) {
	out, code, err := git(append(pre, "rev-parse", "--git-common-dir")...)
	if err != nil || code != 0 {
		return "", stopMsg("could not read the repository")
	}
	dir, err := filepath.Abs(strings.TrimRight(string(out), "\n"))
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}

// storeDir: dónde viven comentarios y borradores de esta review.
func (r *review) storeDir() string {
	if r.store != "" {
		return r.store
	}
	return r.gitdir
}

// resolveStore fija r.store. Sin marcador no lanza ningún proceso.
func (r *review) resolveStore() error {
	if r.store != "" {
		return nil
	}
	store, err := persistenceGitdir(r.gitdir)
	if err != nil {
		return err
	}
	r.store = store
	return nil
}

// detachCheckout es review_detach_checkout: deja la rama sin tocar el índice
// ni el árbol. El shell lee HEAD otra vez; es el mismo commit que ya leyó Go.
func detachCheckout(head string) error {
	_, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "update-ref", "--no-deref", "HEAD", head, head)
	return err
}
