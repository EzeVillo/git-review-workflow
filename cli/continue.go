package main

// continue.go: `git review continue`. It opens a saved review again, with its
// edits, its position and its comments, here or in a checkout of its own if that
// is where it was.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// contCtx embeds the custody of the comments, which is the one of save backwards.
type contCtx struct {
	saveCtx
	opening           bool // the branch exists and the review is not open yet
	rb, lower, tipOID string
	returnRef         string
	returnOID         string
	savedTree         string
	readRaw, countRaw string
	unstage           []byte
	haveEdits         bool
	editsGitlink      bool
	liveDraft         string
	archivedDraft     string
	draftBack         bool   // liveDraft is the copy made here
	savedOID          string // the commit of the saved review
	checkoutPath      string // root of the new checkout, or empty without one
	opened, done      bool
	launch            bool // reviewworkspacepath: abrir otro checkout antes de write
	porcelain         bool
	lead, header      []byte
	statSHA           string
}

func continueVerb(porcelain bool, expect, branch string) (outcome, error) {
	c, err := loadContinue(expect, branch, porcelain)
	if err != nil {
		return outcome{}, err
	}
	if c.launch {
		return c.launchCheckout()
	}
	if err = c.write(); err != nil {
		return outcome{wrote: true, cleanup: c.cleanup}, err
	}
	if porcelain {
		return outcome{wrote: true, cleanup: c.cleanup}, c.reply()
	}
	return outcome{lead: c.lead, stdout: c.header, statSHA: c.statSHA, wrote: true, cleanup: c.cleanup}, nil
}

// ── Lecturas ────────────────────────────────────────────────────────────────

func loadContinue(expect, branch string, porcelain bool) (*contCtx, error) {
	opened, err := openCheckoutState(reviewConfigRE)
	if err != nil {
		return nil, err
	}
	c := &contCtx{saveCtx: *opened, porcelain: porcelain, returnOID: opened.r.head}
	r := c.r
	cur := r.cur
	if cur != "" {
		c.returnRef = "refs/heads/" + cur
	}
	savedRefs, slots, err := c.scanRefs()
	if err != nil {
		return nil, err
	}
	if expect != "" && continueGuard(r.format, r.gitdir, cur, r.head, savedRefs, r.cfg) != expect {
		return nil, stateChanged()
	}
	if c.saved, err = pickSaved(branch, savedRefs); err != nil {
		return nil, err
	}
	c.src = strings.TrimPrefix(c.saved, "review-saved/")
	c.rb = "review/" + c.src
	if c.refs["refs/heads/"+c.rb] {
		return nil, stopMsg(c.rb + " is already active; finish or abort it before resuming the saved one")
	}
	if b := slotTaken(c.rb, slots); b != "" {
		return nil, pendingMsg("cannot create " + c.rb + ": branch " + b + " already exists")
	}
	prefix := "branch." + c.saved + "."
	if c.mode, err = readMode(r.cfg, c.saved); err != nil {
		return nil, err
	}
	c.tip, c.lower = r.cfg.get(prefix+"reviewtip"), r.cfg.get(prefix+"reviewsavedlower")
	if c.tip == "" || c.lower == "" {
		return nil, missingMetadata(c.saved, c.src)
	}
	if c.mode == "step" {
		r.cur, r.tip, r.src = c.saved, c.tip, c.src
		st, err := r.loadStep()
		r.cur = cur
		if err != nil {
			return nil, err
		}
		c.step = st
		c.readRaw, c.countRaw = st.readRaw, st.countRaw
		if !porcelain {
			c.statSHA = st.commits[st.read-1].full
			c.lead = []byte(fmt.Sprintf("resumed review of %s — step %s/%s\n", c.src, st.readRaw, st.countRaw))
			header, err := stepHeader(st.commits[st.read-1], st.readRaw, st.countRaw)
			if err != nil {
				return nil, err
			}
			c.header = []byte(header)
		}
	}
	// Without flags: --verify takes a single argument.
	verified, code, err := git("rev-parse", c.saved+"^{tree}", c.tip+"^{commit}", c.lower+"^{commit}", "refs/heads/"+c.saved)
	parts := strings.Split(strings.TrimSuffix(string(verified), "\n"), "\n")
	if err != nil || code != 0 || len(parts) != 4 {
		return nil, stopMsg("the commits of " + c.saved + " are unavailable")
	}
	c.savedTree, c.tipOID, c.savedOID = parts[0], parts[1], parts[3]
	c.altered = alteredHistory(replaced(c.refs), c.grafts) != ""
	// An isolated review opens in a checkout of its own: the state of this one
	// does not matter.
	if c.launch = r.cfg.get(prefix+"reviewworkspacepath") != ""; !c.launch {
		if err := c.clean(); err != nil {
			return nil, err
		}
		c.checkoutTree = c.tip
		if err := c.guardCheckout(); err != nil {
			return nil, err
		}
	}
	if err := c.parseEdits(); err != nil {
		return nil, err
	}
	if err := c.planDraft(); err != nil {
		return nil, err
	}
	if err := c.takeCustody(c.saved); err != nil {
		return nil, err
	}
	c.commentTarget = c.rb
	if err := c.checkTarget(); err != nil {
		return nil, err
	}
	if c.mode == "whole" {
		c.lead = []byte(fmt.Sprintf("resumed review of %s — the staged diff is the PR; edit, then run git review finish\n", c.src))
	}
	return c, nil
}

// scanRefs reads the branches and the replacement refs. savedRefs is what the
// state token of continue covers: "<oid> <review-saved/name>" lines.
func (c *contCtx) scanRefs() (savedRefs string, slots []string, err error) {
	out, code, gerr := git("for-each-ref", "--format=%(objectname) %(refname)", "refs/heads", replaceBase())
	if gerr != nil || code != 0 {
		return "", nil, stopMsg("could not read the branches")
	}
	c.refs = map[string]bool{}
	var saved []string
	for _, line := range nonEmptyLines(string(out)) {
		oid, name, _ := strings.Cut(line, " ")
		if c.refs[name] {
			continue
		}
		c.refs[name] = true
		short, branch := strings.CutPrefix(name, "refs/heads/")
		switch {
		case !branch:
		case strings.HasPrefix(short, "review-saved/"):
			saved = append(saved, oid+" "+short)
		case short == "review" || strings.HasPrefix(short, "review/"):
			slots = append(slots, short)
		}
	}
	return strings.Join(saved, "\n"), slots, nil
}

// pickSaved is the review to resume: the one of branch, or the only one.
func pickSaved(branch, savedRefs string) (string, error) {
	var names []string
	for _, line := range nonEmptyLines(savedRefs) {
		_, name, _ := strings.Cut(line, " ")
		names = append(names, name)
	}
	if branch != "" {
		want := "review-saved/" + branch
		for _, name := range names {
			if name == want {
				return want, nil
			}
		}
		return "", addErr(1, "no saved review for %s (looked for %s)", branch, want)
	}
	switch len(names) {
	case 0:
		return "", addErr(1, "no saved reviews; save one with git review save")
	case 1:
		return names[0], nil
	}
	msg := "more than one saved review — name the one to resume:"
	for _, name := range names {
		msg += "\n  git review continue " + strings.TrimPrefix(name, "review-saved/")
	}
	return "", stopMsg(msg)
}

// clean: resuming puts the saved edits on the checkout, so it has to have none.
// A nested repository that Git does not track is not an edit.
func (c *contCtx) clean() error {
	dirty := stopMsg("you have local changes; commit or stash them first")
	for _, args := range [][]string{{"diff", "--quiet"}, {"diff", "--cached", "--quiet"}} {
		if _, code, err := git(args...); err != nil || code != 0 {
			return dirty
		}
	}
	out, code, err := git("--no-literal-pathspecs", "ls-files", "--others", "--exclude-standard", "--full-name", "-z", "--", ":/")
	if err != nil || code != 0 {
		return dirty
	}
	for _, path := range zRecords(out) {
		if !strings.HasSuffix(path, "/") {
			return dirty
		}
	}
	return nil
}

// parseEdits lists the saved edits that go back to the checkout without being
// staged. A submodule stays staged, and so does every path that shares its
// place: the index cannot hold both.
func (c *contCtx) parseEdits() error {
	raw, code, err := git("-c", "diff.relative=false", "diff-tree", "--no-commit-id", "-r", "--raw", "-z",
		"--no-abbrev", "--no-renames", "--ignore-submodules=none", c.tip, c.saved, "--")
	if err != nil || code != 0 {
		return stopMsg("could not read the saved edits")
	}
	recs := zRecords(raw)
	c.haveEdits = len(recs) > 0
	type row struct{ mode, oid, path string }
	var rows []row
	links, above := map[string]bool{}, map[string]bool{}
	for i := 0; i+1 < len(recs); i += 2 {
		f, path := strings.Fields(strings.TrimPrefix(recs[i], ":")), recs[i+1]
		if len(f) < 4 {
			return stopMsg("could not read the saved edits")
		}
		rows = append(rows, row{f[0], f[2], path})
		if f[0] == "160000" || f[1] == "160000" {
			links[path] = true
			for _, dir := range parentDirs(path) {
				above[dir] = true
			}
		}
	}
	c.editsGitlink = len(links) > 0
	var remove, restore bytes.Buffer
	for _, r := range rows {
		skip := links[r.path] || above[r.path]
		for _, dir := range parentDirs(r.path) {
			skip = skip || links[dir]
		}
		if skip {
			continue
		}
		fmt.Fprintf(&remove, "0 %s\t%s\x00", strings.Repeat("0", len(r.oid)), r.path)
		if r.mode != "000000" {
			fmt.Fprintf(&restore, "%s %s\t%s\x00", r.mode, r.oid, r.path)
		}
	}
	c.unstage = append(remove.Bytes(), restore.Bytes()...)
	return nil
}

// parentDirs are the directories above a path, the nearest first.
func parentDirs(path string) []string {
	var out []string
	for i := strings.LastIndexByte(path, '/'); i > 0; i = strings.LastIndexByte(path, '/') {
		path = path[:i]
		out = append(out, path)
	}
	return out
}

// planDraft refuses a draft that would overwrite another one.
func (c *contCtx) planDraft() error {
	prefix := "branch." + c.saved + "."
	if v, ok := c.r.cfg.lookup(prefix + "reviewdraftfiled"); ok && v != "" && v != "1" {
		return nil
	}
	name := c.r.cfg.get(prefix + "reviewdraft")
	if name == "" {
		name = c.src
	}
	live, err := draftFile(c.r.storeDir()+"/review-walkthrough", name)
	if err != nil {
		return err
	}
	archived, err := draftFile(c.r.storeDir()+"/review-saved-walkthrough", name)
	if err != nil {
		return err
	}
	if !isRegular(archived) {
		return nil
	}
	if isRegular(live) {
		return stopMsg("a walkthrough draft for " + name + " already exists, and the paused review carries one of its own; resuming would overwrite yours. Keep yours by discarding the archived one with 'git review forget --saved " +
			c.src + "' (that discards the paused review too), or drop yours with 'git review forget --draft " + name + "' and resume.")
	}
	c.liveDraft, c.archivedDraft = live, archived
	return nil
}

// ── Checkout administrado ───────────────────────────────────────────────────

// launchCheckout creates the worktree for a plan that is already made. If the
// opening fails, the worktree stays and the message says where.
func (c *contCtx) launchCheckout() (outcome, error) {
	listed, code, err := git("for-each-ref", "--format=%(objectname) %(refname)",
		"refs/worktree/review-continue/pending/",
		"refs/worktree/review-continue/draft/",
		"refs/worktree/review-continue/draft-key/")
	if err != nil || code != 0 {
		return outcome{}, stopMsg("could not read the prepared ranges")
	}
	retained, err := openCheckout(c.r.storeDir(), c.tip, nonEmptyLines(string(listed)),
		func(dest string) { armUndo(outcome{retained: dest}.keepNote) })
	if err != nil {
		if retained == "" {
			return outcome{}, err
		}
		return outcome{wrote: true, retained: retained, cleanup: c.cleanup}, err
	}
	if err := c.rebindCheckout(c.tip); err != nil {
		return outcome{wrote: true, retained: retained, cleanup: c.cleanup}, err
	}
	if err := matchSeed(c.tip); err != nil {
		return outcome{wrote: true, retained: retained, cleanup: c.cleanup}, err
	}
	if err := c.write(); err != nil {
		return outcome{wrote: true, retained: retained, cleanup: c.cleanup}, err
	}
	row, err := recordCheckout(c.rb)
	if err != nil {
		return outcome{wrote: true, retained: retained, cleanup: c.cleanup}, err
	}
	c.checkoutPath = strings.TrimSuffix(strings.TrimPrefix(string(row), "review-checkout\t"), "\n")
	if c.porcelain {
		if err := c.reply(); err != nil {
			return outcome{wrote: true, cleanup: c.cleanup}, err
		}
		return outcome{wrote: true, cleanup: c.cleanup}, nil
	}
	c.header = append(c.header, row...)
	return outcome{lead: c.lead, stdout: c.header, statSHA: c.statSHA, wrote: true, cleanup: c.cleanup}, nil
}

// rebindCheckout points the plan at the new worktree. Comments and drafts stay in
// the gitdir they came from.
func (c *contCtx) rebindCheckout(seed string) error {
	top, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 || top == "" {
		return saveFailure{code: 1}
	}
	idx, code, err := gitOut("rev-parse", "--git-path", "index")
	if err != nil || code != 0 || idx == "" {
		return saveFailure{code: 1}
	}
	if !filepath.IsAbs(idx) {
		cwd, cerr := os.Getwd()
		if cerr != nil {
			return saveFailure{code: 1}
		}
		idx = filepath.Join(cwd, idx)
	}
	c.top = top
	c.index = idx
	c.prefix = ""
	c.returnRef = ""
	c.returnOID = seed
	c.r.head = seed
	return nil
}

// ── Escrituras ──────────────────────────────────────────────────────────────

func (c *contCtx) write() error {
	c.abandon = c.undoContinue
	if err := c.lock(); err != nil {
		return err
	}
	if err := c.transferComments(); err != nil {
		return err
	}
	if c.prefix != "" {
		if err := os.Chdir(c.top); err != nil {
			return saveFailure{code: 1}
		}
	}
	if err := c.checkout(); err != nil {
		return err
	}
	if c.mode == "walk" {
		if err := c.set("reviewmode", "walk"); err != nil {
			return err
		}
		if err := c.restoreMeta("reviewwalkstep", "reviewwalkcount", "reviewwalkkeys", "reviewwalkfromdraft", "reviewwalkbase"); err != nil {
			return err
		}
	}
	if c.mode == "step" {
		if err := c.set("reviewmode", "step"); err != nil {
			return err
		}
		if err := c.restoreMeta("reviewstart", "reviewcount", "reviewstep", "reviewreadstep"); err != nil {
			return err
		}
	}
	if err := c.restoreMeta("reviewsource", "reviewbase", "reviewbasecommit", "reviewrangefrom", "reviewtip",
		"reviewworkspacehistory", "reviewprevreviewed", "reviewlocal", "reviewreadonly", "reviewcomparebase",
		"reviewcomparetarget", "reviewreturn", "reviewreturncommit", "reviewdraft"); err != nil {
		return err
	}
	if c.altered {
		if err := c.set("reviewworkspacehistory", "restricted"); err != nil {
			return err
		}
	}
	if err := c.restoreDraft(); err != nil {
		return err
	}
	// Once the saved branch is gone the open review is the only copy.
	if _, err := gitW(nil, "branch", "-D", c.saved); err != nil && c.refIs("refs/heads/"+c.saved, c.savedOID) {
		return stopMsg("could not delete " + c.saved)
	}
	c.opened = false
	if c.commitComments() != nil {
		fmt.Fprintln(os.Stderr, "note: could not remove the comments rollback manifest")
	}
	if c.liveDraft != "" && sameFile(c.archivedDraft, c.liveDraft) {
		if os.Remove(c.archivedDraft) != nil {
			fmt.Fprintln(os.Stderr, "note: the original archived draft was kept")
		}
	}
	c.unlock()
	c.done = true
	if c.porcelain || c.mode != "walk" {
		return nil
	}
	return c.walkHuman()
}

func (c *contCtx) restoreMeta(keys ...string) error {
	from := "branch." + c.saved + "."
	for _, k := range keys {
		v := c.r.cfg.get(from + k)
		if v == "" {
			continue
		}
		if err := c.set(k, v); err != nil {
			return err
		}
	}
	return nil
}

func (c *contCtx) set(key, value string) error {
	if _, err := gitW(nil, "config", "branch."+c.rb+"."+key, value); err != nil {
		return stopMsg("could not write the settings of " + c.rb)
	}
	return nil
}

// checkout opens the branch and puts the edits back. A failure undoes it.
func (c *contCtx) checkout() error {
	script := fmt.Sprintf("create refs/heads/%s %s\n", c.rb, c.tip)
	c.opening = true
	if gitStdin(script, "update-ref", "--no-deref", "-m", "branch: Created from "+c.tip, "--stdin") != nil {
		c.opening = false
		return saveFailure{msg: "could not create " + c.rb, code: 1}
	}
	if _, err := gitW(nil, "switch", "--no-guess", "--no-overwrite-ignore", "-q", c.rb); err != nil {
		c.abortOpen()
		return saveFailure{msg: "could not switch to " + c.rb, code: 1}
	}
	if err := c.restoreEdits(); err != nil {
		report(err)
		c.abortOpen()
		return saveFailure{msg: "could not restore your edits", code: 1}
	}
	// The edits are back: the index and the metadata are completed.
	shield()
	if _, err := gitW(nil, "reset", "-q", "--soft", c.lower); err != nil {
		c.abortOpen()
		return saveFailure{msg: "could not stage " + c.rb, code: 1}
	}
	c.opening, c.opened = false, true
	return nil
}

// restoreEdits applies the patch from the tip to the saved commit on a copy of the
// index, checks that the tree is the saved one, and takes those entries back to
// the tip. The edits stay in the working tree.
func (c *contCtx) restoreEdits() error {
	if !c.haveEdits {
		return nil
	}
	if c.editsGitlink {
		recurse := false
		if err := c.guardTree(c.saved, &recurse); err != nil {
			return err
		}
	}
	lock := c.index + ".lock"
	release := shield()
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		release()
		fmt.Fprintln(os.Stderr, "error: could not restore the saved edits; the Git index is locked")
		return saveFailure{code: 1}
	}
	_ = f.Close()
	held := scratch(lock, lock+".lock")
	release()
	defer held.run()
	if err := copyPreserving(c.index, lock); err != nil {
		return saveFailure{code: 1}
	}
	env := []string{"GIT_INDEX_FILE=" + lock}
	patch, code, err := git("-c", "diff.relative=false", "diff-tree", "--no-commit-id", "-r", "--patch", "--binary",
		"--full-index", "--find-renames", "--no-color", "--no-ext-diff", "--no-textconv", "--submodule=short",
		"--ignore-submodules=dirty", "--src-prefix=a/", "--dst-prefix=b/", c.tip, c.saved, "--")
	if err != nil || code != 0 {
		return saveFailure{code: 1}
	}
	if len(patch) > 0 {
		if _, err := gitEnv(env, patch, "apply", "--binary", "--whitespace=nowarn", "--index"); err != nil {
			return err
		}
	}
	tree, err := gitEnv(env, nil, "write-tree")
	if err != nil {
		return err
	}
	if tree != c.savedTree {
		fmt.Fprintln(os.Stderr, "error: the restored index differs from the saved review tree")
		return saveFailure{code: 1}
	}
	if len(c.unstage) > 0 {
		if _, err := gitEnv(env, c.unstage, "update-index", "-z", "--index-info"); err != nil {
			return err
		}
	}
	if err := os.Rename(lock, c.index); err != nil {
		return saveFailure{code: 1}
	}
	held.disarm()
	return nil
}

func (c *contCtx) restoreDraft() error {
	if c.liveDraft == "" {
		return nil
	}
	raw, err := os.ReadFile(c.archivedDraft)
	if err != nil {
		return saveFailure{msg: "could not restore the draft at " + c.liveDraft, code: 1}
	}
	if err := os.MkdirAll(filepath.Dir(c.liveDraft), 0o777); err != nil {
		return saveFailure{msg: "could not restore the draft at " + c.liveDraft, code: 1}
	}
	f, err := os.OpenFile(c.liveDraft, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return saveFailure{msg: "could not restore the draft at " + c.liveDraft, code: 1}
	}
	_, werr := f.Write(raw)
	if cerr := f.Close(); werr != nil || cerr != nil {
		_ = os.Remove(c.liveDraft)
		return saveFailure{msg: "could not restore the draft at " + c.liveDraft, code: 1}
	}
	c.draftBack = true
	return nil
}

// abortOpen runs once, and a signal does not cut it short.
func (c *contCtx) abortOpen() {
	c.opening = false
	release := shield()
	c.cancelOpen()
	release()
}

// cancelOpen keeps the new branch if the tree is no longer the one of the tip.
func (c *contCtx) cancelOpen() {
	cur, code, err := git("symbolic-ref", "--quiet", "HEAD")
	curRef := strings.TrimRight(string(cur), "\n")
	if err != nil || code != 0 {
		curRef = ""
	}
	branch := "refs/heads/" + c.rb
	if curRef == branch {
		// The edits may be back already.
		if c.haveEdits && c.closeOpen() {
			return
		}
		if !c.restoreCheckout() {
			fmt.Fprintf(os.Stderr, "error: %s was kept because the original checkout could not be safely restored\n", c.rb)
			c.wayOut()
			return
		}
	} else if curRef != c.returnRef || !c.headIs(c.returnOID) {
		fmt.Fprintf(os.Stderr, "error: %s was kept because the checkout changed during the review operation\n", c.rb)
		c.wayOut()
		return
	}
	script := fmt.Sprintf("delete %s %s\n", branch, c.tip)
	if gitStdin(script, "update-ref", "--no-deref", "--stdin") != nil {
		fmt.Fprintf(os.Stderr, "error: could not undo creation of %s\n", c.rb)
	}
}

func (c *contCtx) headIs(oid string) bool {
	out, code, err := git("rev-parse", "--verify", "--quiet", "HEAD")
	return err == nil && code == 0 && strings.TrimRight(string(out), "\n") == oid
}

func (c *contCtx) restoreCheckout() bool {
	if !c.headIs(c.tipOID) {
		return false
	}
	if _, code, err := git("diff", "--quiet", "--ignore-submodules=none"); err != nil || code != 0 {
		return false
	}
	if _, code, err := git("diff", "--cached", "--quiet", "--ignore-submodules=none", c.tip); err != nil || code != 0 {
		return false
	}
	untracked, code, err := git("ls-files", "--others", "--exclude-standard")
	if err != nil || code != 0 || len(untracked) != 0 {
		return false
	}
	return c.switchToReturn()
}

// switchToReturn goes back to where continue started, with hooks disabled.
func (c *contCtx) switchToReturn() bool {
	back := []string{"-c", "core.hooksPath=/dev/null", "switch", "--no-guess", "--no-overwrite-ignore", "-q"}
	if c.returnRef == "" {
		back = append(back, "--detach", c.returnOID)
	} else if !c.refIs(c.returnRef, c.returnOID) {
		return false
	} else {
		back = append(back, strings.TrimPrefix(c.returnRef, "refs/heads/"))
	}
	if !restoreGuard(c.top, c.returnOID, c.icase) {
		return false
	}
	_, err := gitW(nil, back...)
	return err == nil
}

func (c *contCtx) refIs(ref, oid string) bool {
	out, code, err := git("rev-parse", "--verify", "--quiet", ref)
	return err == nil && code == 0 && strings.TrimRight(string(out), "\n") == oid
}

func (c *contCtx) cleanup() { c.guard.run() }

func (c *contCtx) undoContinue() {
	if c.done {
		return
	}
	if c.opening && c.refIs("refs/heads/"+c.rb, c.tip) {
		c.cancelOpen()
	}
	closed := c.opened && c.closeOpen()
	_ = c.rollbackComments()
	if closed {
		gitQuiet("config", "--remove-section", "branch."+c.rb)
	}
	c.unlock()
	if c.opened && !closed {
		fmt.Fprintf(os.Stderr, "error: resuming %s stopped after checkout; the saved review and its original edits are still available\n", c.src)
		c.wayOut()
	}
}

// wayOut is for a branch that could not be taken back.
func (c *contCtx) wayOut() {
	fmt.Fprintf(os.Stderr, "note: switch away from %s, then run git review clean %s before resuming the saved review\n", c.rb, c.src)
}

// closeOpen undoes a checkout with the edits already back: a review with only part
// of its settings cannot be finished or aborted, and it is in the way of resuming
// the saved one. The files have to be the saved ones still. The branch is put on
// the saved commit, where they are no change, and Git switches back as from any
// other.
func (c *contCtx) closeOpen() bool {
	if c.draftBack && sameFile(c.archivedDraft, c.liveDraft) {
		_ = os.Remove(c.liveDraft)
	}
	branch := "refs/heads/" + c.rb
	cur, code, err := git("symbolic-ref", "--quiet", "HEAD")
	if err != nil || code != 0 || strings.TrimRight(string(cur), "\n") != branch || !c.refIs("refs/heads/"+c.saved, c.savedOID) {
		return false
	}
	// The checkout may have brought submodules or nested repositories.
	if c.scan, err = scanRepo("", c.top); err != nil {
		return false
	}
	if tree, err := c.snapshot(); err != nil || tree != c.savedTree {
		return false
	}
	if _, err := gitW(nil, "reset", "-q", "--soft", c.savedOID); err != nil {
		return false
	}
	if _, err := gitW(nil, "read-tree", c.savedOID); err != nil {
		return false
	}
	if !c.switchToReturn() {
		return false
	}
	return gitStdin(fmt.Sprintf("delete %s %s\n", branch, c.savedOID), "update-ref", "--no-deref", "--stdin") == nil
}

// ── Respuesta ───────────────────────────────────────────────────────────────

func (c *contCtx) walkHuman() error {
	r := c.r
	r.cur, r.head, r.tip, r.src, r.mode = c.saved, c.lower, c.tip, c.src, "walk"
	w, err := r.loadWalk()
	if err != nil {
		return err
	}
	c.header = []byte(fmt.Sprintf("resumed review of %s — walkthrough entry %s/%d\n%s", c.src, w.stepRaw, len(w.paths), showWalkEntry(w)))
	return nil
}

// reply describes the open review. Failing to read it does not close it.
func (c *contCtx) reply() error {
	out, err := continuedState(c.checkoutPath)
	if err != nil {
		// The review is open: a failed read cannot turn it into an error.
		fmt.Fprintln(os.Stderr, "note: review resumed; final state could not be read")
		return nil
	}
	if _, werr := os.Stdout.Write(out); werr != nil {
		return saveFailure{msg: werr.Error(), code: 1}
	}
	return nil
}

func continuedState(checkout string) ([]byte, error) {
	r, err := openReview()
	if err != nil {
		return nil, err
	}
	var p porcelain
	p.row("continue-state", "1")
	if checkout != "" {
		p.row("review-checkout", checkout)
	}
	if err := r.render(&p, nil); err != nil {
		return nil, err
	}
	p.row("continue-state", "complete")
	return p.Bytes(), nil
}

// gitEnv takes its input as bytes: a patch has NULs.
func gitEnv(env []string, stdin []byte, args ...string) (string, error) {
	cmd := gitCmd(args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return "", saveFailure{code: exit.ExitCode()}
	}
	if err != nil {
		return "", saveFailure{msg: err.Error(), code: 1}
	}
	return strings.TrimRight(out.String(), "\n"), nil
}
