package main

// workspace.go: isolated checkouts. They are linked worktrees under
// $XDG_STATE_HOME/git-review/reviews/. Their gitdir has `review-checkout-origin`,
// with the gitdir that keeps the comments and the drafts, and review/<src> has
// `reviewworkspacepath`, with the root of the checkout.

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

// storeDir is where the comments and the drafts of this review live.
func (r *review) storeDir() string {
	if r.store != "" {
		return r.store
	}
	return r.gitdir
}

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

// detachCheckout leaves the branch without touching the index nor the files.
func detachCheckout(head string) error {
	_, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "update-ref", "--no-deref", "HEAD", head, head)
	return err
}
