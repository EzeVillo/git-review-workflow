package main

// finish_abort.go: `git review finish --abort`. It goes back to the review as it
// was before the finish, with its index and its working tree, and removes what
// the finish created. Work done since then stops it, unless --force.

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

// undoPoint is what a finish recorded before it started, and where it ended.
type undoPoint struct {
	review, src             string // review/<src> and <src>
	head, index, work       string // the review: HEAD and the trees of the index and the files
	onto, created           bool   // it went to the branch of the PR; it created its destination
	outHead, outTree        string // the destination as it left it; empty if it did not get there
	now                     string // the destination now
	before, sourceNow, pull string // --update-source: the branch before, now and the reviewed tip
	rewind                  bool   // the branch of the PR goes back to before
}

func (u *undoPoint) dest() string {
	if u.onto {
		return u.src
	}
	return "review-fixes/" + u.src
}

func (f *finCtx) abort() (outcome, error) {
	if f.r.cur == "" {
		return outcome{}, stopMsg("not on a branch")
	}
	for _, key := range []string{"reviewworkspacefinish", "reviewworkspacepending", "reviewworkspacesourceundo"} {
		if f.r.key(key) != "" {
			return f.abortWorkspace()
		}
	}
	review, err := f.abortTarget()
	if err != nil {
		return outcome{}, err
	}
	if err := f.enterRoot(); err != nil {
		return outcome{}, err
	}
	if err := f.loadPoint(review); err != nil {
		return outcome{}, err
	}
	if err := f.takeSession(review); err != nil {
		return outcome{}, err
	}
	f.abandon = f.rollbackUndo
	if err := f.lockSession(); err != nil {
		return outcome{}, err
	}
	if err := f.planUndo(false); err != nil {
		return outcome{}, err
	}
	if err := f.writeAbort(); err != nil {
		return outcome{}, err
	}
	return outcome{stdout: []byte("aborted finish; back on " + review + " — keep editing, then run git review finish\n")}, nil
}

// abortTarget is the review whose finish is undone: the one of the branch in
// HEAD or, from anywhere else, the only one with something to undo.
func (f *finCtx) abortTarget() (string, error) {
	cur, cfg := f.r.cur, f.r.cfg
	pending := func(review string) bool { return cfg.get("branch."+review+".reviewundohead") != "" }
	named := "review/" + cur // --onto-source leaves HEAD on the branch of the PR
	if src, ok := strings.CutPrefix(cur, "review-fixes/"); ok {
		named = "review/" + src
	} else if strings.HasPrefix(cur, "review/") {
		named = cur
	}
	if pending(named) {
		return named, nil
	}
	branches, err := localBranches()
	if err != nil {
		return "", err
	}
	var all, done []string
	for _, b := range branches {
		if !strings.HasPrefix(b, "review/") || !pending(b) {
			continue
		}
		all = append(all, b)
		if cfg.get("branch."+b+".reviewundoouthead") != "" {
			done = append(done, b)
		}
	}
	switch {
	case len(all) == 0:
		return "", stopMsg("no finish to abort")
	case len(all) == 1:
		return all[0], nil
	case len(done) == 1: // the others were interrupted, and need their own branch
		return done[0], nil
	}
	msg := "multiple finishes to abort; switch to the branch of the one you want and retry:"
	for _, b := range all {
		dest := "review-fixes/" + strings.TrimPrefix(b, "review/")
		if cfg.get("branch."+b+".reviewundokind") == "onto-source" {
			dest = strings.TrimPrefix(b, "review/")
		}
		msg += "\n  " + b + "  (finish pending — switch to " + dest + ")"
	}
	return "", stopMsg(msg)
}

// loadPoint reads the undo point of a review and refuses whatever would lose
// work or files.
func (f *finCtx) loadPoint(review string) error {
	key := func(name string) string { return f.r.cfg.get("branch." + review + "." + name) }
	if err := rejectNonTip(review, key("reviewstep")); key("reviewmode") == "step" && err != nil {
		return err
	}
	cur := f.r.cur
	u := &undoPoint{review: review, src: strings.TrimPrefix(review, "review/"), head: key("reviewundohead"),
		onto: key("reviewundokind") == "onto-source", created: key("reviewundosrccreated") == "1",
		outHead: key("reviewundoouthead"), outTree: key("reviewundoouttree"), pull: key("reviewtip")}
	f.point, f.src = u, u.src
	heads, err := u.load()
	if err != nil {
		return err
	}
	if heads[review] == "" {
		return stopMsg(review + " is gone; cannot restore the review")
	}
	if cur != review {
		busy, err := f.busy(review)
		if err != nil {
			return err
		}
		if busy {
			return stopMsg(review + " is checked out in another worktree; release it before undoing the finish")
		}
	}
	if u.index == "" || u.work == "" {
		return stopMsg("the undo snapshot for " + review + " is gone (refs/review-undo/" + u.src + " deleted); cannot restore the review.\n" +
			"the leftover undo record is stale — run git review clean " + u.src + " to clear it.")
	}
	u.now, u.sourceNow = heads[u.dest()], heads[u.src]
	// Without the mark, --update-source stopped before it moved the branch.
	if key("reviewundosourcemove") == "1" {
		u.before = key("reviewundosourcebefore")
	}
	if u.before != "" {
		moved := u.sourceNow != u.before && u.sourceNow != u.pull
		if moved && !f.force && cur == u.src {
			return diverged(u.src)
		}
		if u.sourceNow == "" && u.outHead != "" {
			return stopMsg("the PR branch " + u.src + " was deleted after finish")
		}
		u.rewind = u.sourceNow == u.pull || f.force && u.outHead != ""
		if cur != u.src && (u.rewind || u.outHead != "") {
			busy, err := f.busy(u.src)
			if err != nil {
				return err
			}
			if busy {
				return stopMsg(u.src + " is checked out in another worktree; release it before undoing the finish")
			}
		}
	}
	if !f.force && u.outHead != "" {
		if err := f.checkWork(); err != nil {
			return err
		}
	}
	if cur != u.dest() {
		if err := f.checkUntracked(); err != nil {
			return err
		}
	}
	trees := []string{u.head, u.work}
	if cur != review || u.rewind {
		trees = append(trees, "refs/heads/"+review)
	}
	if u.rewind && cur != u.src {
		trees = append(trees, u.sourceNow)
	}
	return f.guardTrees(trees...)
}

// load reads the saved trees and, in the same call, the branches involved.
func (u *undoPoint) load() (map[string]string, error) {
	prefix := "refs/review-undo/" + u.src + "/"
	out, code, err := git("for-each-ref", "--format=%(refname) %(tree) %(objectname)", prefix,
		"refs/heads/"+u.review, "refs/heads/"+u.src, "refs/heads/review-fixes/"+u.src)
	if err != nil || code != 0 {
		return nil, stopMsg("could not read the branches")
	}
	heads := map[string]string{}
	for _, line := range nonEmptyLines(string(out)) {
		f := strings.Split(line, " ")
		if branch, ok := strings.CutPrefix(f[0], "refs/heads/"); ok {
			heads[branch] = f[2]
		}
		switch strings.TrimPrefix(f[0], prefix) {
		case "index":
			u.index = f[1]
		case "worktree":
			u.work = f[1]
		}
	}
	return heads, nil
}

func diverged(branch string) error {
	return stopMsg(branch + " has changes since the finish; aborting would discard them.\n" +
		"your work stays on " + branch + " — switch there to keep it, or rerun with --force to discard.")
}

// checkWork refuses to discard what was done after the finish: commits on its
// destination, and edits in this checkout.
func (f *finCtx) checkWork() error {
	u := f.point
	dest, cur := u.dest(), f.r.cur
	if u.now != "" && u.now != u.outHead {
		// An abort that stopped halfway can have moved the branch back already.
		if !(cur == u.review && u.before != "" && u.now == u.before) {
			return diverged(dest)
		}
	}
	if cur != dest {
		return f.checkCarried()
	}
	if u.outTree == "" {
		return nil
	}
	var err error
	if f.scan, err = scanRepo("", f.top); err != nil {
		return err
	}
	now, err := f.snapshotOver("")
	if err != nil {
		return err
	}
	if now != u.outTree {
		return diverged(dest)
	}
	return nil
}

// checkCarried looks at the edits of a checkout on another branch, which the
// switch to the review would discard. They can be the ones of the finish, if
// the user changed branches with them.
func (f *finCtx) checkCarried() error {
	u := f.point
	changed := func(tree string) (map[string]bool, error) {
		out, code, err := git("-c", "diff.relative=false", "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff",
			"--ignore-submodules=dirty", tree, "--")
		if err != nil || code != 0 {
			return nil, stopMsg("could not compare the checkout with " + tree)
		}
		paths := map[string]bool{}
		for _, path := range zRecords(out) {
			paths[path] = true
		}
		return paths, nil
	}
	lost, err := changed("HEAD")
	if err != nil {
		return err
	}
	for _, tree := range []string{u.outTree, u.work} {
		if len(lost) == 0 || tree == "" {
			continue
		}
		differs, err := changed(tree)
		if err != nil {
			return err
		}
		for path := range lost {
			if !differs[path] {
				delete(lost, path)
			}
		}
	}
	if len(lost) == 0 {
		return nil
	}
	return stopMsg(firstNonEmpty(f.r.cur, "the checkout") + " has changes that aborting the finish would discard:" + pathList(lost) +
		"\ncommit or stash them first, or rerun with --force to discard.")
}

// checkUntracked looks for files of another branch where the review has its own.
// Git never overwrites them, not even with --force.
func (f *finCtx) checkUntracked() error {
	out, code, err := git("ls-files", "--others", "--exclude-standard", "-z")
	if err != nil || code != 0 {
		return stopMsg("could not list the files of " + f.top)
	}
	untracked, blocked := map[string]bool{}, map[string]bool{}
	for _, path := range zRecords(out) {
		untracked[path] = true
	}
	for _, tree := range []string{f.point.work, "refs/heads/" + f.point.review} {
		if len(untracked) == 0 {
			return nil
		}
		entries, err := treeEntries("", tree)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if untracked[entry.path] {
				blocked[entry.path] = true
			}
		}
	}
	if len(blocked) == 0 {
		return nil
	}
	return stopMsg("the review has its own version of these untracked files:" + pathList(blocked) +
		"\nmove them out of the way before aborting the finish.")
}

func pathList(paths map[string]bool) string {
	list := ""
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		list += "\n  " + path
	}
	return list
}

// writeAbort returns to the review and restores HEAD, the files and the index,
// in that order.
func (f *finCtx) writeAbort() error {
	u, cur := f.point, f.r.cur
	if err := f.retract(); err != nil {
		return err
	}
	if u.rewind {
		// The checkout keeps the branch of the PR until it is back: if it let
		// go of it before, another worktree could take the tip.
		if cur != u.src {
			if err := gitLive("switch", "-q", "--no-overwrite-ignore", u.src); err != nil {
				return err
			}
			if err := f.guardTrees("refs/heads/"+u.review, u.head, u.work); err != nil {
				return err
			}
		}
		if !onBranch(u.src) {
			return stopMsg("could not take over the PR branch " + u.src + " to undo finish")
		}
		// From here the review is the only way out.
		shield()
		if err := gitLive("update-ref", "refs/heads/"+u.src, u.before, u.sourceNow); err != nil {
			return err
		}
		cur = u.src
	}
	if cur != u.review {
		if err := gitLive("switch", "-q", "--discard-changes", "--no-overwrite-ignore", u.review); err != nil {
			if u.rewind && onBranch(u.src) {
				_ = gitLive("update-ref", "refs/heads/"+u.src, u.sourceNow, u.before)
			}
			return verbExit{code: 1}
		}
		if err := f.guardTrees(u.head, u.work); err != nil { // the hook of the switch can write files
			return err
		}
	}
	shield()
	for _, step := range [][]string{
		{"reset", "-q", "--hard", u.head},
		{"read-tree", "-m", "-u", u.work},
		{"read-tree", u.index},
	} {
		if err := gitLive(step...); err != nil {
			return err
		}
	}
	if err := f.dropDestination(); err != nil {
		return err
	}
	if err := f.restoreDocuments(); err != nil {
		return err
	}
	if err := f.completeUndo(u.work); err != nil {
		return err
	}
	for _, key := range undoKeys {
		if key = "branch." + u.review + "." + key; f.r.cfg.get(key) == "" {
			continue
		}
		gitQuiet("config", "--unset", key)
		// While it is there, the next finish refuses. Its refs stay for the retry.
		if key == "branch."+u.review+".reviewundohead" {
			if _, code, err := git("config", key); err != nil || code != 1 {
				return stopMsg("the review is back, but the record of its finish could not be deleted; run git review finish --abort again")
			}
		}
	}
	return dropRefs("refs/review-undo/" + u.src + "/")
}

// undoKeys starts with the one that says that there is something to undo.
var undoKeys = []string{"reviewundohead", "reviewresume", "reviewundokind", "reviewundosrccreated", "reviewundoouthead",
	"reviewundoouttree", "reviewundosourcebefore", "reviewundosourcemove", "reviewundoeditstep", "reviewundoeditold"}

// dropDestination deletes the branch that the finish created. One that already
// existed goes back to the reviewed tip.
func (f *finCtx) dropDestination() error {
	u := f.point
	switch {
	case u.now == "":
		return nil
	case u.created:
		return gitNoOut("branch", "-D", u.dest())
	case u.onto && u.before == "" && u.outHead != "":
		return gitNoOut("update-ref", "refs/heads/"+u.src, u.outHead)
	}
	return nil
}

// dropRefs deletes the refs right below prefix. Deeper ones belong to a branch
// whose name continues this one.
func dropRefs(prefix string) error {
	out, code, err := git("for-each-ref", "--format=%(refname)", prefix)
	if err != nil || code != 0 {
		return stopMsg("could not read " + prefix)
	}
	script := ""
	for _, ref := range nonEmptyLines(string(out)) {
		if !strings.Contains(strings.TrimPrefix(ref, prefix), "/") {
			script += "delete " + ref + "\n"
		}
	}
	if script == "" {
		return nil
	}
	if err := gitStdin(script, "update-ref", "--stdin"); err != nil {
		return stopMsg("could not delete " + prefix)
	}
	return nil
}

// ── A finish in another checkout ────────────────────────────────────────────

// abortWorkspace reopens a review that was closed in another checkout. That
// checkout stays as it is, except that it lets go of the branch of the PR.
func (f *finCtx) abortWorkspace() (outcome, error) {
	cur := f.r.cur
	f.src, f.tip = f.r.key("reviewsource"), f.r.key("reviewtip")
	source, err := f.planSourceUndo()
	if err != nil {
		return outcome{}, err
	}
	if err := f.takeSession(cur); err != nil {
		return outcome{}, err
	}
	f.abandon = f.rollbackUndo
	if err := f.lockSession(); err != nil {
		return outcome{}, err
	}
	if err := f.planUndo(true); err != nil {
		return outcome{}, err
	}
	shield()
	if err := f.restoreDocuments(); err != nil {
		return outcome{}, err
	}
	if source != nil {
		if err := source.apply(f.r.gitdir); err != nil {
			return outcome{}, err
		}
	}
	if err := f.retract(); err != nil {
		return outcome{}, err
	}
	if err := f.completeUndo(""); err != nil {
		return outcome{}, err
	}
	if err := gitNoOut("-c", "core.hooksPath=/dev/null", "update-ref", "-d", sharedUndoRef(cur)); err != nil {
		return outcome{}, err
	}
	for _, key := range []string{"reviewworkspacesourceundo", "reviewworkspacepending", "reviewworkspacefinish"} {
		if err := f.unset(key); err != nil {
			return outcome{}, err
		}
	}
	return outcome{stdout: []byte("aborted workspace finish; review reopened on " + cur + "\n")}, nil
}

// unset deletes a key of the review in HEAD.
func (f *finCtx) unset(key string) error {
	if f.r.key(key) == "" {
		return nil
	}
	key = "branch." + f.r.cur + "." + key
	if code, err := gitExit("config", "--unset-all", key); err != nil || code != 0 && code != 5 {
		return stopMsg("could not update " + key)
	}
	return nil
}

// sharedUndoRef keeps the Shared that a finish delivered to another repository.
func sharedUndoRef(review string) string {
	return "refs/review-undo/" + strings.TrimPrefix(review, "review/") + "/shared"
}

// note is printed when the operation stops, by an error or by a signal.
func note(format string, args ...any) { fmt.Fprintf(os.Stderr, "note: "+format+"\n", args...) }
