package main

// clean_accept.go: deleting a review that was finished in another checkout. If
// it is the current branch, the checkout goes back to where the review started,
// or stays detached when it was opened only for the review.

import (
	"fmt"
	"os"
	"strings"
)

func (c *cleaner) accept(branch, output string) error {
	s, err := openCheckoutState(abortConfigRE)
	if err != nil {
		return err
	}
	s.r.cur = branch
	f := &finCtx{saveCtx: s}
	f.src, f.tip = s.r.key("reviewsource"), s.r.key("reviewtip")
	if f.src == "" || f.tip == "" {
		return missingMetadata(branch, f.src)
	}
	return c.discardSession(s, branch, true, func() error {
		input, err := f.verifyOutput(output, branch == c.cur)
		if err != nil || branch != c.cur {
			return err
		}
		if s.r.key("reviewworkspacepath") != "" {
			return detachCheckout(s.r.head)
		}
		return s.leaveReview(input)
	})
}

// verifyOutput checks that the corrections are where the review says, since it
// is about to forget them. It returns the state in which a review in place was
// when it finished.
func (f *finCtx) verifyOutput(path string, here bool) (string, error) {
	lost := stopMsg("could not verify the finish checkout at " + path)
	journal, err := f.readJournal()
	if err != nil {
		return "", err
	}
	if journal != nil || isRegularFile(path+"/.git") {
		// On the branch of the PR, which can have new commits already.
		head, _ := enter(path).try("symbolic-ref", "--quiet", "HEAD")
		if journal != nil && journal.path != path || !isRegularFile(path+"/.git") || !f.ownWorktree(path) ||
			head != "refs/heads/"+f.src {
			return "", lost
		}
		return "", nil
	}
	out, err := f.openOutput(path, !here)
	if err != nil {
		return "", lost
	}
	if top, _ := out.try("rev-parse", "--show-toplevel"); top != path {
		return "", lost
	}
	if _, code := out.try("cat-file", "-e", "refs/review-workspace/finish-tree^{tree}"); code != 0 {
		return "", errNoSnapshot
	}
	return out.get("reviewworkspace.finishinput"), nil
}

var (
	errNoSnapshot    = stopMsg("cannot verify the finish snapshots; undo this finish and run it again")
	errReviewChanged = stopMsg("review checkout changed after finish; undo and finish again to include the new work")
)

// leaveReview goes back to where the review started, if its checkout is still
// the one that the finish read: "<head> <index> <files> <tip>". It works on a
// copy of the index, which is also its lock, so that Git refuses to overwrite
// whatever changes meanwhile.
func (s *saveCtx) leaveReview(input string) error {
	recorded := strings.Fields(input)
	if len(recorded) != 4 {
		return errNoSnapshot
	}
	head, index, files, review := recorded[0], recorded[1], recorded[2], s.r.cur
	if err := s.loadRefs(); err != nil {
		return err
	}
	if err := s.planReturn("clean", ""); err != nil {
		return err
	}
	target, err := gitW(nil, "rev-parse", "--verify", s.targetTree()+"^{commit}")
	if err != nil {
		return err
	}

	lock := s.index + ".lock"
	if held, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666); err != nil {
		return stopMsg("the Git index is locked")
	} else if held.Close() != nil || copyPreserving(s.index, lock) != nil {
		_ = os.Remove(lock)
		return stopMsg("could not copy the index")
	}
	defer os.Remove(lock)
	defer os.Remove(lock + ".lock")
	env := []string{"GIT_INDEX_FILE=" + lock}
	run := func(args ...string) (string, error) {
		return gitW(env, append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
	}
	changed := func(want string) error {
		if tree, err := run("write-tree"); err != nil {
			return err
		} else if tree != want {
			return errReviewChanged
		}
		return nil
	}
	if !headIs(review, head) {
		return errReviewChanged
	}
	if err := changed(index); err != nil {
		return err
	}
	if err := s.addAll(env, recorded[3]); err != nil {
		return err
	}
	if err := changed(files); err != nil {
		return err
	}
	if _, err := run("read-tree", "-m", "-u", files, target); err != nil {
		return verbExit{code: 1}
	}
	back := func(from string) {
		if _, err := run("read-tree", "-m", "-u", from, files); err != nil {
			fmt.Fprintln(os.Stderr, "error: could not restore the review checkout after the failed switch")
		}
	}
	change := []string{"switch", "-q", "--no-guess", "--no-overwrite-ignore", "--", s.target}
	if s.detach {
		change = []string{"switch", "-q", "--no-overwrite-ignore", "--detach", s.target}
	}
	if _, err := run(change...); err != nil {
		if headIs(review, head) {
			back(target)
		}
		return verbExit{code: 1}
	}
	err = injectArgs("mv", lock, s.index)
	if err == nil {
		err = os.Rename(lock, s.index)
	}
	if err == nil {
		return nil
	}
	// The live index still is the one of the review: its branch has to match.
	if _, err := run("switch", "-q", "--no-guess", "--no-overwrite-ignore", "--", review); err != nil {
		return stopMsg("could not publish the return checkout index; run git reset to rebuild it")
	}
	back(head)
	return stopMsg("could not publish the return checkout index")
}
