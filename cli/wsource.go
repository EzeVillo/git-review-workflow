package main

// wsource.go: the finish of an isolated review on the branch of the PR. The
// corrections end, staged, in a linked worktree of this repository that has
// the branch, next to the output: <output>/../source.XXXXXX/checkout.
//
// Before the branch moves, the review records where it was, as "<commit>
// <worktree>", or "absent <worktree>" for a branch that did not exist. With
// that, --resume can go on and --abort can take the branch back.

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// sourceJournal is that record.
type sourceJournal struct{ before, path string }

var (
	errSourceGone    = stopMsg("the source checkout no longer belongs to this finish")
	errSourceChanged = stopMsg("the PR branch or its checkout changed after finish; the output was preserved")
)

func (f *finCtx) readJournal() (*sourceJournal, error) {
	record := f.r.key("reviewworkspacesourceundo")
	if record == "" {
		return nil, nil
	}
	before, path, _ := strings.Cut(record, " ")
	if path == "" || before != "absent" && !validToken(before) {
		return nil, corruptMetadata(f.r.cur, "reviewworkspacesourceundo is '"+record+"'")
	}
	return &sourceJournal{before: before, path: path}, nil
}

// ownWorktree: path is the root of a worktree of this repository.
func (f *finCtx) ownWorktree(path string) bool {
	repo := enter(path)
	common, code := repo.try("rev-parse", "--git-common-dir")
	if code != 0 {
		return false
	}
	if !filepath.IsAbs(common) {
		common = path + "/" + common
	}
	top, code := repo.try("rev-parse", "--show-toplevel")
	return code == 0 && sameDir(common, f.common) && sameDir(top, path)
}

// claimed: the worktree has the branch, and no other one does.
func sourceClaimed(repo repoAt, ref string) bool {
	if head, _ := repo.try("symbolic-ref", "--quiet", "HEAD"); head != ref {
		return false
	}
	list, code := repo.try("worktree", "list", "--porcelain")
	return code == 0 && strings.Count("\n"+list+"\n", "\nbranch "+ref+"\n") == 1
}

// publishSource takes the corrections of the output to the branch of the PR and
// returns its worktree.
func (f *finCtx) publishSource(output string) (string, error) {
	tree, err := enter(output).git("write-tree")
	if err != nil {
		return "", err
	}
	journal, err := f.readJournal()
	if err != nil {
		return "", err
	}
	if journal != nil {
		if !f.ownWorktree(journal.path) {
			return "", errSourceGone
		}
		return journal.path, f.claimSource(journal, tree)
	}
	ref := "refs/heads/" + f.src
	// The branch can have moved since it was read.
	delete(f.oids, ref)
	if now, code, err := gitOut("show-ref", "--hash", "--verify", ref); err == nil && code == 0 {
		f.oids[ref] = now
	}
	state, err := f.sourceState()
	if err == nil {
		err = checkSource(f.src, state, f.ws.target == "update-source")
	}
	if err != nil {
		return "", err
	}
	before := firstNonEmpty(f.oids[ref], "absent")
	if err := f.importTree(enter(output), tree); err != nil {
		return "", err
	}
	parent, err := mkdirTemp(filepath.ToSlash(filepath.Dir(output)) + "/source")
	if err != nil {
		return "", stopMsg("could not create a directory in " + filepath.Dir(output))
	}
	dir := parent + "/checkout"
	add := []string{"-c", "core.hooksPath=/dev/null", "worktree", "add", "-q", "--no-checkout"}
	if before == "absent" {
		add = append(add, "--detach", "--", dir, f.tip)
	} else {
		add = append(add, "--", dir, f.src)
	}
	if _, err := gitW(nil, add...); err != nil {
		return "", err
	}
	path, err := f.fillSource(enter(dir), before, tree)
	if err != nil {
		if journal, _ := f.recordedJournal(); journal == "" && before != "absent" {
			// Without the record nothing would give the branch back.
			repo := enter(dir)
			if head, _ := repo.try("rev-parse", "HEAD"); head == before && sourceClaimed(repo, ref) {
				_, _ = repo.try("-c", "core.hooksPath=/dev/null", "update-ref", "--no-deref", "HEAD", head, head)
			}
		}
		note("source checkout files retained at %s", dir)
		return "", err
	}
	return path, nil
}

func (f *finCtx) recordedJournal() (string, error) {
	v, _, err := gitOut("config", "--get", "branch."+f.r.cur+".reviewworkspacesourceundo")
	return v, err
}

// importTree brings the corrected files to this repository.
func (f *finCtx) importTree(output repoAt, tree string) error {
	base, err := output.git("rev-parse", f.tip+"^{tree}")
	if err != nil || base == tree {
		return err
	}
	send := output.cmd("pack-objects", "--revs", "--stdout", "-q")
	send.Stdin, send.Stderr = strings.NewReader(tree+"\n^"+base+"\n"), os.Stderr
	take := repoAt{env: os.Environ()}.cmd("index-pack", "--stdin")
	take.Stdout, take.Stderr = io.Discard, os.Stderr
	failed := stopMsg("could not import the corrections into this repository")
	if take.Stdin, err = send.StdoutPipe(); err != nil || send.Start() != nil {
		return failed
	}
	err = take.Run()
	if send.Wait() != nil || err != nil {
		return failed
	}
	return nil
}

// fillSource loads the corrected files in the new worktree, records the undo
// and publishes the branch.
func (f *finCtx) fillSource(repo repoAt, before, tree string) (string, error) {
	ref := "refs/heads/" + f.src
	if before != "absent" {
		head, _ := repo.try("rev-parse", "HEAD")
		if on, _ := repo.try("symbolic-ref", "-q", "HEAD"); on != ref || head != before {
			return "", stopMsg("the local source changed while opening its checkout")
		}
	}
	if _, err := repo.plumb("read-tree", "-m", "-u", tree); err != nil {
		return "", err
	}
	if f.ws.delivery != "absent" {
		// A sparse checkout can leave it out.
		entry, err := repo.git("ls-files", "-t", "--", sharedPath)
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(entry, "S ") {
			for _, step := range [][]string{
				{"checkout-index", "--ignore-skip-worktree-bits", "--", sharedPath},
				{"update-index", "--no-skip-worktree", "--", sharedPath},
				{"update-index", "--ignore-submodules", "--refresh"},
			} {
				if _, err := repo.plumb(step...); err != nil {
					return "", err
				}
			}
		}
	}
	index, err := repo.plumb("write-tree")
	if err != nil {
		return "", err
	}
	if index != tree {
		return "", stopMsg("the source checkout index differs from the finished tree")
	}
	if err := verifyCheckout(repo); err != nil {
		return "", stopMsg("the filesystem could not represent the corrected source checkout exactly")
	}
	path, err := repo.git("rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	if f.ws.delivery != "absent" {
		if _, err := f.outputShared(path); err != nil {
			return "", err
		}
	}
	if err := gitConfig("branch."+f.r.cur+".reviewworkspacesourceundo", before+" "+path); err != nil {
		return "", err
	}
	return path, f.claimSource(&sourceJournal{before: before, path: path}, tree)
}

// claimSource creates the branch, or moves it to the reviewed tip, if its
// worktree is as fillSource left it. Once done, it does nothing.
func (f *finCtx) claimSource(j *sourceJournal, tree string) error {
	repo, ref := enter(j.path), "refs/heads/"+f.src
	current, err := repo.git("rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	_, attached := repo.try("symbolic-ref", "--quiet", "HEAD")
	switch {
	case j.before == "absent" && attached != 0:
		if current != f.tip {
			return stopMsg("the source checkout changed before creating the PR branch")
		}
	case !sourceClaimed(repo, ref):
		return stopMsg("the PR branch no longer belongs exclusively to the finish checkout")
	case current == f.tip && current != j.before:
		return nil
	case current != j.before:
		return stopMsg("the local source changed during finish")
	}
	index, err := repo.plumb("write-tree")
	if err != nil {
		return err
	}
	if _, code := repo.try("diff-files", "--quiet", "--ignore-submodules=all", "--"); index != tree || code != 0 {
		return stopMsg("the staged source checkout changed before publishing the PR branch")
	}
	if j.before == "absent" {
		if _, err = repo.plumb("switch", "-q", "--no-overwrite-ignore", "-c", f.src); err == nil {
			f.trackSource()
		}
	} else if current != f.tip {
		_, err = repo.plumb("update-ref", ref, f.tip, current)
	}
	return err
}

// ── Abort ───────────────────────────────────────────────────────────────────

// sourceUndo takes the branch of the PR back to where it was. The worktree
// keeps its files, detached at the reviewed tip.
type sourceUndo struct {
	repo             repoAt
	ref, tip         string
	current, restore string
	worktree         string // its name in .git/worktrees; empty when it is gone
}

// planSourceUndo checks that nothing happened on the branch since the finish.
// Nil when there is nothing to take back.
func (f *finCtx) planSourceUndo() (*sourceUndo, error) {
	j, err := f.readJournal()
	if err != nil {
		return nil, err
	}
	if j == nil {
		// Older versions did not record it: the output that has the branch
		// tells.
		path := f.r.key("reviewworkspacefinish")
		if path == "" || !isRegularFile(path+"/.git") || !f.ownWorktree(path) {
			return nil, nil
		}
		j = &sourceJournal{before: f.tip, path: path}
	}
	if f.src == "" || f.tip == "" {
		return nil, missingMetadata(f.r.cur, f.src)
	}
	u := &sourceUndo{repo: enter(j.path), ref: "refs/heads/" + f.src, tip: f.tip, restore: j.before}
	u.current, _, _ = gitOut("rev-parse", "--verify", "--quiet", u.ref)
	if !existsOrLink(j.path) {
		return u.withoutWorktree(j.path)
	}
	if !f.ownWorktree(j.path) {
		return nil, errSourceGone
	}
	attached, _ := u.repo.try("symbolic-ref", "--quiet", "HEAD")
	if u.restore == "absent" {
		// The new branch stays at the reviewed tip, if it got to exist.
		if head, _ := u.repo.try("rev-parse", "--verify", "HEAD"); u.current+attached == "" && head == u.tip {
			return nil, nil
		}
		u.restore = u.tip
	}
	if u.current != u.restore && (u.current != u.tip || attached != u.ref) {
		return nil, errSourceChanged
	}
	if attached != u.ref {
		return nil, nil
	}
	if !sourceClaimed(u.repo, u.ref) {
		return nil, stopMsg("the PR branch is also checked out elsewhere; the output was preserved")
	}
	gitdir, code := u.repo.try("rev-parse", "--absolute-git-dir")
	if code != 0 || !isRegularFile(gitdir+"/commondir") {
		return nil, errSourceGone
	}
	u.worktree = filepath.Base(gitdir)
	return u, nil
}

// withoutWorktree is the undo when the user deleted the worktree: only the
// branch is left to take back.
func (u *sourceUndo) withoutWorktree(path string) (*sourceUndo, error) {
	if u.restore == "absent" || u.current == u.restore {
		return nil, nil
	}
	if u.current != u.tip {
		return nil, errSourceChanged
	}
	list, code, err := gitOut("worktree", "list", "--porcelain")
	if err != nil || code != 0 {
		return nil, stopMsg("could not list the worktrees")
	}
	root := ""
	for _, line := range strings.Split(list, "\n") {
		if dir, ok := strings.CutPrefix(line, "worktree "); ok {
			root = dir
		}
		if line == "branch "+u.ref && root != path && existsOrLink(root) {
			return nil, stopMsg("the PR branch is also checked out elsewhere; the output was preserved")
		}
	}
	return u, nil
}

func (u *sourceUndo) apply(gitdir string) error {
	if u.worktree == "" {
		return gitNoOut("-c", "core.hooksPath=/dev/null", "update-ref", u.ref, u.restore, u.current)
	}
	if u.repo.get("extensions.refstorage") == "reftable" {
		// There each worktree writes its own HEAD. The branch goes first, while
		// this one still keeps it from the others.
		if u.current != u.restore {
			if _, err := u.repo.plumb("update-ref", u.ref, u.restore, u.current); err != nil {
				return err
			}
		}
		_, err := u.repo.plumb("update-ref", "--no-deref", "HEAD", u.tip, u.restore)
		return err
	}
	// From the Git directory of the review, one transaction moves the branch
	// and the HEAD of the other worktree.
	script := "update " + u.ref + " " + u.restore + " " + u.current + "\n"
	if u.current == u.restore {
		script = "verify " + u.ref + " " + u.current + "\n"
	}
	script += "option no-deref\nupdate worktrees/" + u.worktree + "/HEAD " + u.tip + " " + u.current + "\n"
	cmd := u.repo.cmd("--git-dir="+gitdir, "-c", "core.hooksPath=/dev/null", "update-ref", "--stdin")
	cmd.Stdin = strings.NewReader(script)
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if gitResult(cmd) != nil {
		return verbExit{code: 1}
	}
	return nil
}
