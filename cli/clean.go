package main

// clean.go: `git review clean [--keep-fixes | --fixes-only] [branch]`, which
// deletes the branches that reviews left, and what Git Review keeps about them.
// clean_accept.go is for a review that was finished in another checkout.

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

func cleanUsage(w io.Writer) {
	fmt.Fprint(w, `usage: git review clean [--keep-fixes | --fixes-only] [branch]

Delete leftover review branches.
With no <branch>, clean every matching leftover.

  (default)        delete review/<branch> and review-fixes/<branch>
  --keep-fixes     delete review/<branch> only; leave review-fixes/<branch>
  --fixes-only     delete review-fixes/<branch> only; leave the review session

Skips the current branch unless accepting a named, completed workspace finish.
For a review opened in the current checkout, accepting restores the starting checkout.
Incomplete reviews roll back their --delta marker (like abort); finished ones keep it.
`)
}

type cleanOpts struct {
	arg        string
	keep, only bool
}

func parseClean(args []string) (cleanOpts, error) {
	var o cleanOpts
	for _, a := range args {
		switch {
		case a == "-h" || a == "--h":
			cleanUsage(os.Stdout)
			return o, verbExit{code: 0}
		case a == "--keep-fixes":
			o.keep = true
		case a == "--fixes-only":
			o.only = true
		case strings.HasPrefix(a, "-"):
			return o, usageDie("error: unknown option "+a, cleanUsage)
		default:
			if o.arg != "" {
				return o, dieMsg("unexpected argument " + a)
			}
			o.arg = a
		}
	}
	if o.keep && o.only {
		return o, dieMsg("--keep-fixes and --fixes-only are opposites; pass at most one")
	}
	return o, nil
}

type cleaner struct {
	cleanOpts
	format, store, cur string
	occupied           map[string]bool // branches that some worktree has
	cleaned            bool
	settle             func(deleted bool) // of the session that discardSession set aside
}

func cleanVerb(args []string) error {
	o, err := parseClean(args)
	if err != nil {
		return err
	}
	if err := enterWorktreeRoot(); err != nil {
		return err
	}
	c := &cleaner{cleanOpts: o, occupied: map[string]bool{}}
	if c.format, err = objectFormat(); err != nil {
		return err
	}
	gitdir, err := gitW(nil, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	if c.store, err = persistenceGitdir(gitdir); err != nil {
		return err
	}
	c.cur = headBranch()
	worktrees, code, err := gitOut("worktree", "list", "--porcelain")
	if err != nil || code != 0 {
		return stopMsg("could not list the worktrees")
	}
	for _, line := range nonEmptyLines(worktrees) {
		if branch, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			c.occupied[branch] = true
		}
	}
	branches, err := c.branches()
	if err != nil {
		return err
	}
	for _, branch := range branches {
		if err := c.clean(branch); err != nil {
			return err
		}
	}
	// The rest is about the session, which --fixes-only leaves alone.
	if !o.only {
		if err := c.leftovers(); err != nil {
			return err
		}
	}
	return c.nothing()
}

func (c *cleaner) branches() ([]string, error) {
	prefixes := []string{"review/", "review-fixes/"}
	switch {
	case c.keep:
		prefixes = prefixes[:1]
	case c.only:
		prefixes = prefixes[1:]
	}
	var named, patterns []string
	for _, prefix := range prefixes {
		named = append(named, prefix+c.arg)
		patterns = append(patterns, "refs/heads/"+prefix)
	}
	found, err := forEachRef("%(refname:lstrip=2)", patterns...)
	if err != nil || c.arg == "" {
		return found, err
	}
	return slices.DeleteFunc(named, func(branch string) bool { return !slices.Contains(found, branch) }), nil
}

// clean deletes one branch. The configuration is read for each one, because Git
// rewrites it with every branch that goes.
func (c *cleaner) clean(branch string) error {
	cfg, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return err
	}
	isReview := strings.HasPrefix(branch, "review/")
	key := func(name string) string {
		if !isReview {
			return ""
		}
		return cfg.get("branch." + branch + "." + name)
	}
	finished := key("reviewworkspacefinish")
	if branch == c.cur {
		if !c.keep || c.arg == "" || finished == "" {
			fmt.Fprintln(os.Stderr, "skipping "+branch+" (currently checked out)")
			return nil
		}
	} else if c.occupied[branch] {
		where := "in another worktree"
		if checkout := key("reviewworkspacepath"); checkout != "" {
			where = "at " + checkout
		}
		fmt.Fprintln(os.Stderr, "skipping "+branch+" (checked out "+where+")")
		return nil
	}
	// A review goes whole or stays: a signal stops between two of them.
	defer shield()()
	deleted := false
	defer func() { c.settleSession(deleted) }()
	if finished != "" {
		if err := c.accept(branch, finished); err != nil {
			return err
		}
	} else if isReview {
		s := &saveCtx{r: &review{format: c.format, store: c.store, gitdir: c.store, cfg: cfg}, configRE: abortConfigRE, extra: extra}
		completed := key("reviewundoouthead") != ""
		if err := c.discardSession(s, branch, completed, nil); err != nil {
			return err
		}
		// Without a tip it is not a review, and its marker is not ours.
		if !completed && key("reviewreadonly") != "1" && key("reviewtip") != "" {
			if err := rollBackDelta(c.format, strings.TrimPrefix(branch, "review/"), key); err != nil {
				return err
			}
		}
	}
	if err := gitLive("branch", "-D", branch); err != nil {
		return err
	}
	deleted, c.cleaned = true, true
	return nil
}

func (c *cleaner) settleSession(deleted bool) {
	if c.settle != nil {
		c.settle(deleted)
		c.settle = nil
	}
}

// rollBackDelta: the next review of the branch starts again where this one,
// which nobody finished, did.
func rollBackDelta(format, src string, key func(string) string) error {
	marker := "reviewworkflow." + src + ".reviewed"
	if key("reviewlocal") == "1" {
		marker = "reviewworkflowlocal." + src + ".reviewed"
	}
	if previous := key("reviewprevreviewed"); previous != "" {
		return setDelta(format, marker, previous)
	}
	return unsetDelta(format, marker)
}

// discardSession sets aside the comments session of a branch, until
// settleSession knows if the branch was deleted. What a finished review or a
// comparison wrote is published first, if it is not yet. leave runs in between,
// with the session locked.
func (c *cleaner) discardSession(s *saveCtx, branch string, completed bool, leave func() error) error {
	if err := s.takeCustody(branch); err != nil {
		return err
	}
	plan, err := c.planResult(s, branch, completed)
	if err != nil {
		return err
	}
	if err := s.lock(); err != nil {
		return err
	}
	defer s.unlock()
	if s.session != "" {
		if err := s.recheckCustody(); err != nil {
			return err
		}
	}
	if plan != nil {
		if plan.publish {
			if err := s.publish(plan); err != nil {
				return err
			}
		}
		if err := s.keepOnlyResult(plan.retainRef); err != nil {
			return err
		}
	}
	if leave != nil {
		if err := leave(); err != nil {
			return err
		}
	}
	if s.session == "" {
		return nil
	}
	if err := s.safeCommentsPath(s.ccDir); err != nil {
		return err
	}
	c.settle, err = setAside(s.ccDir)
	return err
}

func (c *cleaner) planResult(s *saveCtx, branch string, completed bool) (*publication, error) {
	if s.session == "" || s.context == "" {
		return nil, nil
	}
	kind, err := s.manifestField(s.manifest, "kind")
	if err != nil {
		return nil, err
	}
	use := "start"
	if kind == "compare" {
		use = "compare"
	} else if !completed {
		return nil, nil
	}
	src, base := strings.TrimPrefix(branch, "review/"), "refs/worktree/review-"+use
	refs := map[string]bool{}
	for _, ref := range []string{base + "/session-key/" + blobID(c.format, []byte(src)), base + "/session/" + src, base + "/comments/" + s.context} {
		if refs[ref], err = refExists(ref); err != nil {
			return nil, err
		}
	}
	session := refs[base+"/session-key/"+blobID(c.format, []byte(src))] || refs[base+"/session/"+src]
	if use == "compare" {
		return s.planCompare(kind, session, refs)
	}
	plan, err := s.planReview(session)
	if err != nil || plan.prior == "" {
		return plan, err
	}
	published, err := s.manifestField(plan.prior+"/manifest", "session")
	plan.publish = published != s.session
	return plan, err
}

// keepOnlyResult releases the commits that only the previous result needed:
// nobody can go back to it any more.
func (s *saveCtx) keepOnlyResult(ref string) error {
	if kept, err := refExists(ref); err != nil || !kept {
		return err
	}
	result, err := s.resultDir(s.context)
	if err != nil || result == "" {
		return err
	}
	return keepRevisions(ref, result+"/local.md", result+"/shared.md")
}

// ── What is left of reviews that are gone ───────────────────────────────────

// leftovers deletes the refs of reviews that no longer exist. Drafts stay: they
// are prose, and can be older than their review. A named review that is still
// there only loses its undo point.
func (c *cleaner) leftovers() error {
	const start, compare = "refs/worktree/review-start/", "refs/worktree/review-compare/"
	lines, err := forEachRef("%(refname) %(objectname) %(committerdate:unix)",
		"refs/heads/review/", "refs/heads/review-saved/", "refs/review-edits/", "refs/review-undo/", start, compare)
	if err != nil {
		return err
	}
	reviews, names := map[string]bool{}, map[string]bool{} // names has the saved ones too, and their keys
	for _, line := range lines {
		ref, _, _ := strings.Cut(line, " ")
		name, active := strings.CutPrefix(ref, "refs/heads/review/")
		if active {
			reviews[name] = true
		} else if saved, ok := strings.CutPrefix(ref, "refs/heads/review-saved/"); ok {
			name = saved
		} else {
			continue
		}
		names[name], names[blobID(c.format, []byte(name))] = true, true
	}
	mine := func(name string) bool { return c.arg == "" || name == c.arg }
	yesterday := time.Now().Add(-24 * time.Hour).Unix()
	var undone []string
	script := ""
	for _, line := range lines {
		f := strings.Split(line, " ")
		ref := f[0]
		gone := false
		if rest, ok := strings.CutPrefix(ref, "refs/review-edits/"); ok {
			name := parentPath(rest)
			gone = mine(name) && !reviews[name]
		} else if rest, ok := strings.CutPrefix(ref, "refs/review-undo/"); ok {
			name := parentPath(rest)
			// A finish in another checkout needs its Shared until it is accepted.
			gone = mine(name) && (!reviews[name] || c.arg != "" && !strings.HasSuffix(rest, "/shared"))
			if gone && !slices.Contains(undone, name) {
				undone = append(undone, name)
			}
		} else {
			use := start
			if strings.HasPrefix(ref, compare) {
				use = compare
			}
			kind, name, _ := strings.Cut(strings.TrimPrefix(ref, use), "/")
			switch kind {
			case "session", "session-key":
				gone = !names[name] && (c.arg == "" || name == c.arg || name == blobID(c.format, []byte(c.arg)))
			case "pending": // a range that a client prepared and never opened
				made, err := strconv.ParseInt(f[2], 10, 64)
				gone = c.arg == "" && err == nil && made < yesterday
			}
		}
		if gone {
			script += "delete " + ref + " " + f[1] + "\n"
		}
	}
	if script != "" {
		if err := gitStdin(script, "update-ref", "--no-deref", "--stdin"); err != nil {
			return stopMsg("could not delete the refs of the reviews")
		}
		c.cleaned = true
	}
	if c.arg != "" && !slices.Contains(undone, c.arg) {
		undone = append(undone, c.arg)
	}
	return c.forgetUndo(undone)
}

func parentPath(path string) string { return path[:max(strings.LastIndexByte(path, '/'), 0)] }

// forgetUndo deletes the record of the undo points of reviews that stay.
func (c *cleaner) forgetUndo(names []string) error {
	cfg, _, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return err
	}
	for _, name := range names {
		for _, key := range undoKeys {
			if key = "branch.review/" + name + "." + key; cfg.get(key) != "" {
				gitQuiet("config", "--unset", key)
			}
		}
	}
	return nil
}

// nothing tells that there was nothing to delete.
func (c *cleaner) nothing() error {
	if c.cleaned {
		return nil
	}
	msg := "no review branches found"
	switch {
	case c.only && c.arg != "":
		msg = "no review-fixes/" + c.arg + " branch to clean"
	case c.only:
		msg = "no review-fixes/ branches to clean"
	default:
		saved, _, err := gitOut("for-each-ref", "--count=1", "--format=%(refname)", "refs/heads/review-saved/"+c.arg)
		if err != nil {
			return err
		}
		if saved != "" {
			msg = "no review/ or review-fixes/ branches to clean; you have a saved review — resume it with git review continue or discard it with git review forget --saved"
		} else if c.keep {
			msg = "no review/ branches to clean"
		}
	}
	fmt.Fprintln(os.Stderr, msg)
	return nil
}

func forEachRef(format string, patterns ...string) ([]string, error) {
	out, code, err := gitOut(append([]string{"for-each-ref", "--format=" + format}, patterns...)...)
	if err != nil || code != 0 {
		return nil, stopMsg("could not read the refs")
	}
	return nonEmptyLines(out), nil
}
