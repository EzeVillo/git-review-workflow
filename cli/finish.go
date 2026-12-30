package main

// finish.go: `git review finish`, which takes the corrections of a review to a
// branch where they can be committed. By default it is review-fixes/<branch>;
// --onto-source and --update-source use the branch of the PR. The review stays
// as it was, with what `finish --abort` needs to come back to it.
//
// finish_abort.go undoes it, finish_shared.go hands over the comments, and
// wsfinish.go closes a review in a checkout of its own.

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

const finishConfigRE = reviewConfigRE + `|^reviewworkflow`

type finCtx struct {
	*saveCtx
	kind          string // fixes, onto, update, workspace
	force, advice bool
	oids          map[string]string // the commits of refs
	sessionRef    bool              // the review retains the commits of its range
	sourceHead    string            // --update-source: where the branch of the PR was
	shared        *sharedDelivery
	point         *undoPoint // abort: the finish it undoes
	undo          *undoPlan  // abort: what happens to its comments
	ws            *wsFinish
}

func finishVerb(flags finishFlags, expect string) (outcome, error) {
	f, err := openFinish(flags, expect)
	if err != nil {
		return outcome{}, err
	}
	var res outcome
	switch flags.kind {
	case "destinations":
		return f.destinations()
	case "abort":
		res, err = f.abort()
	case "resume":
		res, err = f.resume()
	case "resume-close", "close-resolved":
		res, err = f.resumeWorkspace(flags.wsDir)
	default:
		res, err = f.finish(flags.wsDir)
	}
	if err != nil {
		res.cleanup = f.cleanup
		return res, err
	}
	f.unlock()
	return res, nil
}

// openFinish reads the checkout. An abort and a resume can start from the
// branch that the finish left.
func openFinish(flags finishFlags, expect string) (*finCtx, error) {
	s, err := openCheckoutState(finishConfigRE)
	if err == errNoCommit || err == nil && !strings.HasPrefix(s.r.cur, "review/") {
		if expect != "" {
			return nil, stateChanged()
		}
		if flags.kind != "abort" && flags.kind != "resume" {
			return nil, noReview()
		}
	}
	if err != nil {
		return nil, err
	}
	return &finCtx{saveCtx: s, kind: flags.kind, force: flags.force, advice: adviceOn(s.extra)}, s.expect(expect)
}

// readTarget reads what the review is about.
func (f *finCtx) readTarget() error {
	r := f.r
	if !strings.HasPrefix(r.cur, "review/") {
		return noReview()
	}
	f.src, f.tip = r.key("reviewsource"), r.key("reviewtip")
	r.src, r.tip = f.src, f.tip
	if f.src == "" || f.tip == "" {
		return missingMetadata(r.cur, f.src)
	}
	if r.key("reviewreadonly") == "1" {
		return stopMsg(r.cur + " is a read-only compare review; there is nothing to write back\n" +
			"compare just stages a diff to read — run git review clean " + strings.TrimPrefix(r.cur, "review/") + " when done.")
	}
	return nil
}

// checkOpen: an earlier finish of this review has to be resolved first.
func (f *finCtx) checkOpen() error {
	if f.r.key("reviewworkspacefinish") != "" {
		return stopMsg("the review is closed; run git review finish --abort to reopen it")
	}
	if f.r.key("reviewundohead") != "" {
		return stopMsg("a previous finish on " + f.r.cur + " has not been resolved.\n" +
			"run git review finish --abort to undo it (or git review abort to drop the whole review) before finishing again.")
	}
	return nil
}

// readShape checks that the metadata describes one kind of review.
func (f *finCtx) readShape() error {
	r := f.r
	var err error
	if f.mode, err = readMode(r.cfg, r.cur); err != nil {
		return err
	}
	for _, stray := range []struct {
		mode, kind string
		keys       []string
	}{
		{"step", "step-review", []string{"reviewstart", "reviewcount", "reviewstep", "reviewreadstep", "reviewstepworkspaces"}},
		{"walk", "walkthrough", []string{"reviewwalkstep", "reviewwalkcount", "reviewwalkkeys", "reviewwalkfromdraft", "reviewwalkbase"}},
	} {
		for _, k := range stray.keys {
			if f.mode != stray.mode && r.key(k) != "" {
				return corruptMetadata(r.cur, r.cur+" has "+stray.kind+" keys but reviewmode is not '"+stray.mode+"'")
			}
		}
	}
	if f.mode != "step" {
		return nil
	}
	if err := rejectNonTip(r.cur, r.key("reviewstep")); err != nil {
		return err
	}
	_, err = r.loadStep()
	return err
}

func (f *finCtx) loadRefs() error {
	out, code, err := git("for-each-ref", "--format=%(refname) %(objectname)", replaceBase(),
		"refs/heads/review-fixes/"+f.src, "refs/heads/"+f.src, f.tracking(), "refs/worktree/review-start/")
	if err != nil || code != 0 {
		return stopMsg("could not read the branches")
	}
	f.refs, f.oids = map[string]bool{}, map[string]string{}
	for _, line := range nonEmptyLines(string(out)) {
		name, oid, _ := strings.Cut(line, " ")
		f.refs[name], f.oids[name] = true, oid
	}
	f.sessionRef = f.refs["refs/worktree/review-start/session-key/"+blobID(f.r.format, []byte(f.src))] ||
		f.refs["refs/worktree/review-start/session/"+f.src]
	return nil
}

// tracking is the remote-tracking ref of the branch of the PR.
func (f *finCtx) tracking() string {
	remote := strings.TrimPrefix(f.extra["reviewworkflow.remote"], "\x00novalue")
	return "refs/remotes/" + firstNonEmpty(remote, "origin") + "/" + f.src
}

// trackSource gives the branch of the PR that a finish created the upstream it
// would have if the user had checked it out. Without it, Git cannot say that
// the remote moved on. The corrections do not depend on it, so it can fail.
func (f *finCtx) trackSource() {
	if f.oids[f.tracking()] != "" && f.r.key("reviewlocal") != "1" {
		gitQuiet("branch", "--set-upstream-to="+f.tracking(), f.src)
	}
}

// unreviewedNote tells that the remote has commits that this review did not
// cover. It goes by the last fetch: a finish does not use the network.
func (f *finCtx) unreviewedNote() string {
	head := f.oids[f.tracking()]
	if head == "" || head == f.tip {
		return ""
	}
	count, code, err := gitOut("rev-list", "--count", f.tip+".."+head)
	if err != nil || code != 0 || count == "0" {
		return ""
	}
	noun := " commits"
	if count == "1" {
		noun = " commit"
	}
	return "note: " + strings.TrimPrefix(f.tracking(), "refs/remotes/") + " has " + count + noun + " that this review did not cover\n"
}

// historyError explains why the corrections cannot leave this repository.
// Empty when they can.
func (f *finCtx) historyError() string {
	if msg := alteredHistory(replaced(f.refs), f.grafts); msg != "" {
		return msg
	}
	if f.r.key("reviewworkspacehistory") == "restricted" {
		return "this review was opened with local history overrides; its edits cannot be transferred to a workspace"
	}
	return ""
}

// sourceState compares the branch of the PR with the reviewed tip.
func (f *finCtx) sourceState() (string, error) {
	head, state := f.oids["refs/heads/"+f.src], "diverged"
	switch head {
	case "":
		return "missing", nil
	case f.tip:
		state = "equal"
	default:
		behind, err := gitExit("merge-base", "--is-ancestor", head, f.tip)
		if err != nil || behind > 1 {
			return "", stopMsg("could not compare " + f.src + " with the reviewed tip")
		}
		if behind == 0 {
			state = "behind"
		}
	}
	busy, err := f.busy(f.src)
	if busy {
		state = "occupied"
	}
	return state, err
}

// busy: a worktree has the branch.
func (s *saveCtx) busy(branch string) (bool, error) {
	target := s.target
	defer func() { s.target = target }()
	s.target = branch
	return s.checkedOutElsewhere()
}

// checkSource refuses a branch of the PR that cannot receive the corrections.
func checkSource(src, state string, update bool) error {
	switch {
	case state == "behind" && update, (state == "equal" || state == "missing") && !update:
		return nil
	case state == "behind":
		return stopMsg("local " + src + " is not at the reviewed tip; use --update-source to fast-forward it, or finish on a separate branch")
	case state == "occupied":
		return stopMsg("local " + src + " is checked out in another worktree; finish on a separate branch")
	}
	return stopMsg("local " + src + " is not at the reviewed tip; finish on a separate branch")
}

func (f *finCtx) checkIndex() error {
	unmerged, code, err := git("ls-files", "--unmerged", "-z")
	if err != nil || code != 0 {
		return stopMsg("could not read the Git index")
	}
	if len(unmerged) > 0 {
		return stopMsg("resolve and stage the conflicts before finishing")
	}
	return nil
}

// takeSession takes the comments of the review on branch.
func (f *finCtx) takeSession(branch string) error {
	if err := f.takeCustody(branch); err != nil || f.session == "" {
		return err
	}
	kind, err := f.manifestField(f.manifest, "kind")
	if err == nil && kind != "" && kind != "review" {
		err = stopMsg("comments session is not a review")
	}
	return err
}

// lockSession starts the changes: what was read before it is read again.
func (f *finCtx) lockSession() error {
	if err := f.lock(); err != nil || f.session == "" {
		return err
	}
	return f.recheckCustody()
}

// ── Destinations ────────────────────────────────────────────────────────────

// destinations lists where this review can be finished.
func (f *finCtx) destinations() (outcome, error) {
	if err := f.readTarget(); err != nil {
		return outcome{}, err
	}
	if err := f.loadRefs(); err != nil {
		return outcome{}, err
	}
	managed, history := f.r.key("reviewworkspacepath") != "", f.historyError()
	if managed && history != "" {
		return outcome{}, stopMsg(history) // it has no other way out
	}
	state, err := f.sourceState()
	if err != nil {
		return outcome{}, err
	}
	var p porcelain
	if history == "" {
		p.row("finish-destination", "workspace")
	}
	if !managed {
		p.row("finish-destination", "separate")
	}
	switch state {
	case "equal", "missing":
		p.row("finish-destination", "source", state)
	case "behind":
		p.row("finish-destination", "update-source")
	}
	return outcome{stdout: p.Bytes()}, nil
}

// ── Finish ──────────────────────────────────────────────────────────────────

func (f *finCtx) finish(dir string) (outcome, error) {
	if err := f.readTarget(); err != nil {
		return outcome{}, err
	}
	if f.r.key("reviewworkspacepending") != "" {
		return outcome{}, stopMsg("the finish is not complete; run git review finish --resume (or git review finish --abort)")
	}
	if err := f.readShape(); err != nil {
		return outcome{}, err
	}
	if err := f.checkOpen(); err != nil {
		return outcome{}, err
	}
	if err := f.loadRefs(); err != nil {
		return outcome{}, err
	}
	if f.kind == "workspace" || f.r.key("reviewworkspacepath") != "" {
		return f.finishWorkspace(dir)
	}
	dest, trees := "review-fixes/"+f.src, []string{f.tip}
	if f.kind == "fixes" {
		if f.refs["refs/heads/"+dest] {
			return outcome{}, stopMsg(dest + " already exists; remove it first")
		}
	} else {
		dest = f.src
		state, err := f.sourceState()
		if err == nil {
			err = checkSource(f.src, state, f.kind == "update")
		}
		if err != nil {
			return outcome{}, err
		}
		if f.kind == "update" {
			f.sourceHead = f.oids["refs/heads/"+f.src]
			trees = []string{f.sourceHead, f.tip}
		}
	}
	if err := f.enterRoot(); err != nil {
		return outcome{}, err
	}
	if err := f.guardTrees(trees...); err != nil {
		return outcome{}, err
	}
	if err := f.checkIndex(); err != nil {
		return outcome{}, err
	}
	if err := f.takeSession(f.r.cur); err != nil {
		return outcome{}, err
	}
	var err error
	if f.shared, err = f.planShared(); err != nil {
		return outcome{}, err
	}
	if err := f.lockSession(); err != nil {
		return outcome{}, err
	}
	return f.writeFinish(dest, trees[0])
}

const undoHint = "\nthe undo point is still recorded — recover with: git review finish --abort"

// writeFinish commits the corrections on the review, goes to dest and applies
// them there. first is the tree that the checkout goes to.
func (f *finCtx) writeFinish(dest, first string) (outcome, error) {
	if err := f.recordUndo(); err != nil {
		return outcome{}, err
	}
	if err := f.addAll(nil, f.tip); err != nil {
		return outcome{}, err
	}
	edits, err := gitExit("diff", "--cached", "--quiet", "--ignore-submodules=none", f.tip)
	if err != nil || edits > 1 {
		return outcome{}, stopMsg("could not compare the review with its tip")
	}
	if edits == 1 {
		if err := gitLive("commit", "-q", "-m", "review session ("+f.src+")"); err != nil {
			return outcome{}, err
		}
		if err := f.guardTrees(first); err != nil { // its hooks can write files
			return outcome{}, err
		}
	}
	switch f.kind {
	case "fixes":
		if taken, err := refExists("refs/heads/" + dest); err != nil || taken {
			return outcome{}, stopMsg(dest + " already exists; remove it first" + undoHint)
		}
		err = gitLive("switch", "-q", "--no-overwrite-ignore", "-c", dest, f.tip)
	case "update":
		err = f.updateSource(edits == 1)
	default:
		err = f.switchToSource()
	}
	if err != nil {
		return outcome{}, err
	}
	if edits == 1 {
		if err := applyPatch(f.tip, f.r.cur); err != nil {
			return outcome{}, stopMsg("could not apply review changes onto " + dest + undoHint)
		}
	}
	note, err := f.recordExit(dest, edits == 1)
	if err != nil {
		return outcome{stderr: note}, err
	}
	if edits == 1 {
		return outcome{stderr: note, stdout: []byte(dest + " ready with your edits staged — review and commit\n")}, nil
	}
	return outcome{stderr: append(note, "no review changes to apply; on "+dest+" at the reviewed tip\n"...)}, nil
}

// recordUndo saves the index, the working tree and HEAD of the review.
func (f *finCtx) recordUndo() error {
	work, err := f.snapshotOver("")
	if err != nil {
		return stopMsg("could not capture the review working tree for undo")
	}
	index, err := gitW(nil, "write-tree")
	if err != nil {
		return err
	}
	ref := "refs/review-undo/" + f.src + "/"
	script := "update " + ref + "head " + f.r.head + "\n"
	for _, saved := range [][2]string{{"index", index}, {"worktree", work}} {
		commit, err := gitW(nil, "commit-tree", saved[1], "-m", "git review finish undo ("+saved[0]+")")
		if err != nil {
			return err
		}
		script += "update " + ref + saved[0] + " " + commit + "\n"
	}
	if f.kind == "update" {
		script += "update " + ref + "source-before " + f.sourceHead + "\n"
	}
	if err := gitStdin(script, "update-ref", "--stdin"); err != nil {
		return stopMsg("could not record the undo point")
	}
	kind, created := "fixes", "1"
	if f.kind != "fixes" {
		kind = "onto-source"
		if f.refs["refs/heads/"+f.src] {
			created = "0"
		}
	}
	record := [][2]string{{"reviewundokind", kind}, {"reviewundosrccreated", created}}
	if f.kind == "update" {
		record = append(record, [2]string{"reviewundosourcebefore", f.sourceHead})
	}
	// Last, the one that says that there is something to undo.
	for _, kv := range append(record, [2]string{"reviewundohead", f.r.head}) {
		if kv[0] == "reviewundohead" {
			armUndo(func() {
				fmt.Fprintln(os.Stderr, "note: finish was interrupted; the undo point is recorded — recover with: git review finish --abort")
			})
		}
		if err := gitConfig("branch."+f.r.cur+"."+kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

// switchToSource takes the branch of the PR, which a hook may have moved.
func (f *finCtx) switchToSource() error {
	now, code, err := gitOut("rev-parse", "--verify", "--quiet", "refs/heads/"+f.src)
	if err != nil {
		return err
	}
	if code != 0 {
		if err := gitLive("switch", "-q", "--no-overwrite-ignore", "-c", f.src, f.tip); err != nil {
			return err
		}
		f.trackSource()
		return nil
	}
	if now != f.tip {
		return stopMsg("local " + f.src + " is not at the reviewed tip; move or delete it first" + undoHint)
	}
	return gitLive("switch", "-q", "--no-overwrite-ignore", f.src)
}

// updateSource takes the branch of the PR where it is, which keeps the other
// worktrees away from it, and fast-forwards it to the reviewed tip.
func (f *finCtx) updateSource(edits bool) error {
	if !edits {
		// The index already is the tip: with HEAD there too, the switch does
		// not carry a staged diff.
		if err := gitLive("reset", "-q", "--soft", f.tip); err != nil {
			return err
		}
	}
	const back = "; recover with git review finish --abort"
	if gitLive("switch", "-q", "--no-overwrite-ignore", f.src) != nil {
		return stopMsg("could not switch to " + f.src + back)
	}
	if !headIs(f.src, f.sourceHead) {
		return stopMsg("local " + f.src + " changed during finish" + back)
	}
	if err := gitConfig("branch."+f.r.cur+".reviewundosourcemove", "1"); err != nil {
		return err
	}
	if len(f.scan.nested) > 0 {
		if err := f.guardTrees(f.tip); err != nil {
			return err
		}
	}
	if gitLive("-c", "merge.autostash=false", "merge", "--ff-only", "--no-squash", "--no-overwrite-ignore", "--quiet", f.tip) != nil ||
		!headIs(f.src, f.tip) {
		return stopMsg("could not fast-forward " + f.src + back)
	}
	return nil
}

// headIs: HEAD is on branch, at oid.
func headIs(branch, oid string) bool { return onBranch(branch) && oidIs("HEAD", oid) }

func onBranch(branch string) bool {
	ref, code, err := gitOut("symbolic-ref", "--quiet", "HEAD")
	return err == nil && code == 0 && ref == "refs/heads/"+branch
}

// applyPatch applies and stages the difference between two commits.
func applyPatch(from, to string) error {
	patch, err := gitBytes("-c", "diff.relative=false", "diff-tree", "--no-commit-id", "-r", "--patch", "--binary",
		"--full-index", "--find-renames", "--no-color", "--no-ext-diff", "--no-textconv", "--submodule=short",
		"--ignore-submodules=dirty", "--src-prefix=a/", "--dst-prefix=b/", from, to, "--")
	if err != nil || len(patch) == 0 {
		return err
	}
	cmd := gitCmd("apply", "--binary", "--whitespace=nowarn", "--index", "--3way")
	cmd.Stdin = bytes.NewReader(patch)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return gitResult(cmd)
}

// recordExit hands over the comments and records how the finish left the
// checkout: what differs from that is work that an abort must not discard.
func (f *finCtx) recordExit(dest string, edits bool) ([]byte, error) {
	// The corrections are in place. A signal no longer stops the rest.
	shield()
	var comments error
	if f.shared != nil {
		comments = f.shared.hand(dest)
	}
	tree, err := f.snapshotOver("")
	if err != nil {
		return nil, stopMsg("could not capture the finish destination for undo")
	}
	head, err := gitW(nil, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	for _, kv := range [][2]string{{"reviewundoouthead", head}, {"reviewundoouttree", tree}} {
		if err := gitConfig("branch."+f.r.cur+"."+kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	note := "note: commits you make on " + dest + " are kept, and uncommitted edits too while you stay on " + dest
	if f.advice {
		note += " — git review finish --abort refuses to discard them without --force"
	}
	note += ".\n"
	if edits && f.advice {
		note += "note: commit your edits before you switch branches; Git takes uncommitted ones along\n"
	}
	return []byte(note + f.unreviewedNote()), comments
}

// ── Resume ──────────────────────────────────────────────────────────────────

// resume continues what a finish left pending: its output in another checkout,
// or the comments that it could not deliver here.
func (f *finCtx) resume() (outcome, error) {
	if f.r.key("reviewworkspacepending") != "" || f.r.key("reviewworkspacefinish") != "" {
		return f.resumeWorkspace("")
	}
	context, err := f.pendingDelivery()
	if err != nil {
		return outcome{}, err
	}
	if context != "" {
		args := commentsArgs{command: "prepare"}
		args.context = context
		ad := newAdder(args.addArgs)
		err := ad.prepare(&args)
		ad.unlock()
		return outcome{stdout: ad.stdout}, err
	}
	if err := f.readTarget(); err != nil {
		return outcome{}, err
	}
	if err := f.readShape(); err != nil {
		return outcome{}, err
	}
	return outcome{}, stopMsg("nothing to resume")
}

// pendingDelivery is the context whose comments still have to reach the branch
// in HEAD.
func (f *finCtx) pendingDelivery() (string, error) {
	out, code, err := git("for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/review/")
	if err != nil || code != 0 {
		return "", stopMsg("could not read the branches")
	}
	found := ""
	for _, branch := range nonEmptyLines(string(out)) {
		if f.r.cfg.get("branch."+branch+".reviewcommentscontext") == "" {
			continue
		}
		own, err := f.readCustody(f.r.cfg, branch)
		if err != nil {
			return "", err
		}
		state, err := f.manifestField(own.dir+"/delivery", "state")
		if err != nil {
			return "", err
		}
		target, err := f.manifestField(own.dir+"/delivery", "branch")
		if err != nil {
			return "", err
		}
		if state != "pending" || target != f.r.cur {
			continue
		}
		if found != "" {
			return "", stopMsg("more than one comments delivery is pending")
		}
		found = own.context
	}
	return found, nil
}
