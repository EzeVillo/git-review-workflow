package main

// draft.go: `git review walkthrough draft`, the reading order that a reviewer
// writes for a PR, and the skeleton, the update and the validation that it
// shares with the walkthrough of the author (walkthrough.go). Nothing here
// fetches.

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

var (
	draftKeyValue  = regexp.MustCompile(`^>[[:space:]]*[Kk][Ee][Yy][[:space:]]*:|^>[[:space:]]*[Kk][Ee][Yy][[:space:]]+[^[:space:]]`)
	draftMalformed = regexp.MustCompile(`^##[ \t]+([0-9]+|\?)[ \t]*[.)]`)
	draftExactHead = regexp.MustCompile(`^## ([0-9]+|\?)\. .`)
	draftEntryRest = regexp.MustCompile(`^([0-9]+|\?)\. `)
)

type draftArgs struct {
	offline, local, force, toStdout, porcelain, build bool
	from                                              string
	fromSet                                           bool
	branch                                            string
	sub, base                                         string
	baseSet, check, team, del, delta                  bool
	startPrepared                                     string // token of a start --prepare
	compare                                           bool   // branch is a comparison draft, or a revision if there is a target
	target, comparePrepared                           string
}

type draftPlan struct {
	a                           draftArgs
	gitdir, absGit, top, format string // gitdir has the drafts, also from an isolated checkout
	head                        string // the branch in HEAD, if any
	remote, base, branch        string
	cfg                         *config
	extra                       map[string]string
	advice                      bool
	g                           guides

	// The range. The review in HEAD or a saved range can fix its ends.
	srcref, srclabel, tiplabel string
	fixed                      *savedRange
	compareReview              bool // the review in HEAD is a comparison
	fromReview                 bool // the range is the one of the review in HEAD
	baseref, previous          string
	tip, lower, prLower        string // prLower: where the whole PR starts, with --delta
	draftflags, genflags       string

	// A comparison: its ends, the selectors that named them and the range that
	// its draft keeps alive. seed is the draft of a branch that it starts from.
	compare                      bool
	acommit, bcommit, aSel, bSel string
	comparePack, seed            string

	// The file.
	target, targetrel string
	author            bool // init and build: the file that travels with the PR
	superseded        bool // it came with another PR, already in the base
	files, prFiles    []string
	update            bool
	merged            []draftEntry
	removed           []string
	preamble          string
	kept, added       int
}

type draftEntry struct {
	ord, path string // ord is "" while it has no number
	had       bool
	body      []string
}

func walkthroughVerb(a draftArgs) (outcome, error) {
	repo, err := readRepo()
	if err != nil {
		return outcome{}, err
	}
	p := &draftPlan{a: a, absGit: repo.gitdir, top: repo.top, format: parseFormat(repo.format), head: repo.branch, branch: a.branch}
	if a.sub == "guide" {
		return p.guideVerb()
	}
	if p.gitdir, err = persistenceGitdir(repo.gitdir); err != nil {
		return outcome{}, err
	}
	if p.cfg, p.extra, err = loadConfigWith(abortConfigRE); err != nil {
		return outcome{}, err
	}
	p.advice = adviceOn(p.extra)
	p.base, p.remote = p.conf("reviewworkflow.base"), orElse(p.conf("reviewworkflow.remote"), "origin")
	p.loadGuides()
	if a.sub != "draft" {
		return p.authorVerb()
	}
	if p.inReview() && !a.compare {
		if err := p.activeReview(); err != nil {
			return outcome{}, err
		}
	}
	if p.compare || a.compare {
		err = p.compareRange()
	} else {
		err = p.branchRange()
	}
	if err != nil {
		return outcome{}, err
	}
	if err := p.paths(); err != nil {
		return outcome{}, err
	}
	if err := p.locate(); err != nil {
		return outcome{}, err
	}
	if a.build {
		return p.build()
	}
	if err := p.loadPrevious(); err != nil {
		return outcome{}, err
	}
	side, err := p.skeletonSide()
	if err != nil {
		return outcome{}, err
	}
	if a.toStdout {
		return outcome{stdout: p.skeleton(), stderr: side}, nil
	}
	if err := p.deliver(p.skeleton(), ""); err != nil {
		return outcome{}, err
	}
	return outcome{stdout: p.skeletonSummary(), stderr: side}, nil
}

func (p *draftPlan) conf(key string) string {
	v, _ := lookupAny(p.cfg, p.extra, key)
	return v
}

func (p *draftPlan) inReview() bool { return strings.HasPrefix(p.head, "review/") }

func (p *draftPlan) local() bool { return p.a.local || p.a.offline }

// activeReview takes the branch from the review in HEAD. Its own draft covers
// the commits it was opened with, named or not; any other one is resolved now.
func (p *draftPlan) activeReview() error {
	at := "branch." + p.head + "."
	draft := orElse(p.conf(at+"reviewdraft"), p.conf(at+"reviewsource"))
	if p.branch == "" && strings.HasPrefix(draft, "compare/") {
		path, err := draftFile(p.gitdir+"/review-walkthrough", draft)
		if err != nil {
			return err
		}
		if isRegular(path) {
			if p.local() || p.a.delta {
				return stopMsg("--compare cannot be combined with --local, --offline, --delta or --base")
			}
			p.compare, p.branch = true, draft
			return nil
		}
	}
	p.compareReview = p.conf(at+"reviewreadonly") == "1"
	switch {
	case draft == "":
		return nil
	case p.branch == "":
		p.branch = draft
	case p.branch != draft || p.compareReview || (p.conf(at+"reviewlocal") == "1") != p.local():
		return nil
	}
	p.fromReview = true
	if !p.compareReview {
		if base, ok := lookupAny(p.cfg, p.extra, at+"reviewbase"); ok && p.a.startPrepared == "" {
			p.base = base
		}
		return nil
	}
	for _, ref := range []string{"refs/heads/" + draft, "refs/remotes/" + p.remote + "/" + draft} {
		if ok, err := refExists(ref); err != nil || ok {
			return err
		}
	}
	return stopMsg("this review compares " + draft + ", which is not a branch; a walkthrough draft belongs to one, so name it: git review walkthrough draft <branch>")
}

// branchRange resolves the commits that a review of the branch covers.
func (p *draftPlan) branchRange() error {
	if p.branch = orElse(p.branch, p.head); p.branch == "" {
		return stopMsg("no branch given and HEAD is detached; name the branch to draft for")
	}
	marker := "reviewworkflow." + p.branch + ".reviewed"
	p.srcref, p.srclabel = "refs/remotes/"+p.remote+"/"+p.branch, p.remote+"/"+p.branch
	if p.local() {
		marker = "reviewworkflowlocal." + p.branch + ".reviewed"
		p.srcref, p.srclabel = "refs/heads/"+p.branch, p.branch
	}
	if p.a.offline {
		p.draftflags = " --offline"
	} else if p.a.local {
		p.draftflags = " --local"
	}
	if p.a.delta {
		p.draftflags += " --delta"
	}
	p.tiplabel, p.genflags = p.srclabel, orElse(strings.TrimPrefix(p.draftflags, " "), "(defaults)")
	if err := p.fixRange(); err != nil {
		return err
	}
	fixed := p.fixed
	if fixed == nil {
		fixed = &savedRange{}
	}
	if p.base == "" && fixed.from == "" && !p.a.delta {
		return stopMsg("no base set; run: git config reviewworkflow.base <branch>")
	}
	var err error
	if p.tip, err = commitOID(p.srcref); err != nil {
		return err
	}
	if p.tip == "" {
		return stopMsg(p.srclabel + " not found")
	}
	p.baseref = fixed.base
	if p.fixed == nil {
		if p.baseref, err = p.cachedBase(p.a.offline); err != nil {
			return err
		}
	}
	if p.a.delta {
		// The review owns its delta even if the mark of the branch moves.
		if at := "branch." + p.head + "."; p.fromReview && !p.compareReview && p.tip == p.conf(at+"reviewtip") {
			marker = at + "reviewprevreviewed"
		}
		p.previous = p.conf(marker)
		if p.fixed != nil && p.fixed.pack != "" && !p.fromReview && p.previous != p.fixed.previous {
			return stopMsg("last review point changed; prepare the review again")
		}
	}
	return p.bound(fixed.from, "draft for the full range instead")
}

func (p *draftPlan) bound(cutoff, rewritten string) error {
	r := branchRange{tip: p.tip, base: p.baseref, cutoff: cutoff, delta: p.a.delta, previous: p.previous,
		name: p.branch, baseName: p.base, rewritten: rewritten}
	why, err := r.resolve()
	if err != nil {
		return err
	}
	if why != "" {
		return stopMsg(why)
	}
	p.lower, p.prLower = r.lower, r.full
	return nil
}

// fixRange looks for a range that was already resolved: the one that start
// --prepare recorded, the one that the draft was written against, or the one
// of the review in HEAD.
func (p *draftPlan) fixRange() error {
	ref, err := "", error(nil)
	if p.a.startPrepared != "" {
		ref, err = pendingStartRef(p.a.startPrepared)
	} else if p.a.build && (!p.fromReview || p.compareReview) {
		ref, err = findDraftRef(p.format, p.branch)
	}
	if err != nil {
		return err
	}
	if ref != "" {
		// It replaces the review in HEAD, if there is one.
		p.fromReview = false
		return p.useSaved(ref)
	}
	if !p.fromReview {
		return nil
	}
	at := "branch." + p.head + "."
	p.srcref = orElse(p.conf(at+"reviewtip"), p.srcref)
	fixed := savedRange{from: p.conf(at + "reviewrangefrom")}
	base, ok := lookupAny(p.cfg, p.extra, at+"reviewbasecommit")
	if fixed.base = base; !ok {
		if fixed.base, err = p.cachedBase(p.a.offline); err != nil {
			return err
		}
	}
	p.fixed = &fixed
	src := strings.TrimPrefix(p.head, "review/")
	for _, ref := range []string{
		"refs/worktree/review-start/session-key/" + blobID(p.format, []byte(src)),
		"refs/worktree/review-start/session/" + src,
	} {
		if ok, err := refExists(ref); err != nil {
			return err
		} else if !ok {
			continue
		}
		saved, err := readSavedRange(ref, p.identity, p.format, p.base, exactRange)
		if err == errOtherRange || err == nil && saved.tip != p.srcref {
			return nil // it was opened with other flags
		}
		p.fixed = &saved
		return err
	}
	return nil
}

func (p *draftPlan) identity(base string) string {
	return rangeIdentity(p.format, p.remote, p.branch, base, "", draftMode(p.a.delta, p.a.local, p.a.offline))
}

func (p *draftPlan) useSaved(ref string) error {
	saved, err := readSavedRange(ref, p.identity, p.format, p.base, draftRange)
	if err != nil {
		return err
	}
	p.fixed, p.srcref, p.base = &saved, saved.tip, saved.selector
	return nil
}

// cachedBase is the base in the clone: the copy of the remote, or the local
// branch when offline, and then anything that names a commit.
func (p *draftPlan) cachedBase(offline bool) (string, error) {
	if p.base == "" {
		return "", nil
	}
	ns := "refs/remotes/" + p.remote + "/"
	if offline {
		ns = "refs/heads/"
	}
	if oid, err := commitOID(ns + p.base); err != nil || oid != "" {
		return oid, err
	}
	return commitOID(p.base)
}

// paths lists what there is to annotate.
func (p *draftPlan) paths() (err error) {
	if p.files, err = annotatable(p.lower, p.tip); err != nil {
		return err
	}
	// build still has to say which entries are not from this PR.
	if len(p.files) == 0 && !p.a.build && p.a.sub != "build" {
		return stopMsg("no changed files vs " + p.base + " to list")
	}
	if p.prFiles = p.files; p.prLower != p.lower {
		p.prFiles, err = annotatable(p.prLower, p.tip)
	}
	return err
}

func annotatable(lower, tip string) ([]string, error) {
	paths, ok := rangePaths(lower, tip)
	if !ok {
		return nil, stopMsg("could not list the changes between " + lower + " and " + tip)
	}
	return slices.DeleteFunc(paths, func(path string) bool { return strings.HasPrefix(path, ".review/") }), nil
}

func (p *draftPlan) locate() (err error) {
	p.target, err = draftFile(p.gitdir+"/review-walkthrough", p.branch)
	p.targetrel = "$GIT_DIR" + strings.TrimPrefix(p.target, p.gitdir)
	return err
}

// loadPrevious keeps what was already written for the files still in the PR.
func (p *draftPlan) loadPrevious() error {
	previous := orElse(p.seed, p.target)
	if p.a.force || p.superseded || !isRegular(previous) {
		p.added = len(p.files)
		return nil
	}
	raw, err := os.ReadFile(previous)
	if err != nil {
		return stopMsg("could not read " + previous)
	}
	p.update = true
	p.reconcile(normalize(raw))
	return nil
}

// skeletonSide are the notes about the other walkthroughs of the branch.
func (p *draftPlan) skeletonSide() ([]byte, error) {
	var b strings.Builder
	b.WriteString(p.droppedNote())
	if p.advice {
		if _, code, err := git("cat-file", "-e", p.tip+":.review/walkthrough.md"); err != nil {
			return nil, err
		} else if code == 0 {
			fmt.Fprintf(&b, "note: %s already carries a walkthrough from its author; your draft takes precedence over it while it exists. Delete it to go back to theirs.\n", p.branch)
		}
		saved, err := draftFile(p.gitdir+"/review-saved-walkthrough", p.branch)
		if err != nil {
			return nil, err
		}
		if isRegular(saved) {
			claims, err := savedDraftClaims(p.conf)
			if err != nil {
				return nil, err
			}
			if claims[p.branch] {
				b.WriteString("note: a paused review of " + p.branch + " carries a walkthrough draft of its own; git review continue will not resume over this one until one of the two is gone.\n")
			} else {
				b.WriteString("note: an archived walkthrough draft for " + p.branch + " is left over from a review that no longer exists; discard it with git review forget --draft --all, or the next git review save will replace it with this one.\n")
			}
		}
	}
	b.WriteString(p.guideNote())
	return []byte(b.String()), nil
}

func (p *draftPlan) build() (outcome, error) {
	if !p.a.fromSet {
		if _, err := os.Lstat(p.target); os.IsNotExist(err) {
			return outcome{}, stopMsg("no draft for " + p.branch + "; run git review walkthrough draft" + p.draftflags + " " + p.branch + " first")
		}
	} else if _, err := os.Lstat(p.target); err == nil && !p.a.force {
		return outcome{}, stopMsg(p.targetrel + " already exists; pass --force to overwrite")
	}
	content, label, err := p.readSource()
	if err != nil {
		return outcome{}, err
	}
	notes, built, err := p.validate(content, label)
	if err != nil {
		return outcome{}, err
	}
	if p.fromReview && !p.compareReview && p.fixed.pack == "" {
		// Reviews from before the sessions have only the metadata of their branch.
		p.fixed = &savedRange{label: "local", selector: p.base, tip: p.tip, base: p.baseref, previous: p.previous, from: p.fixed.from}
		if p.fixed.pack, err = pinRange(p.identity(p.base), *p.fixed); err != nil {
			return outcome{}, err
		}
	}
	if err := p.deliver(built, notes); err != nil {
		return outcome{}, err
	}
	return outcome{stdout: []byte(p.builtLine(content)), stderr: []byte(p.guideNote())}, nil
}

// readSource is the walkthrough to validate, and how to name it.
func (p *draftPlan) readSource() (content, label string, err error) {
	if !p.a.fromSet {
		raw, err := os.ReadFile(p.target)
		if err != nil {
			return "", "", stopMsg("could not read " + p.targetrel)
		}
		return normalize(raw), p.targetrel, nil
	}
	var raw []byte
	if label = p.a.from; label == "-" {
		if label = "standard input"; stdinTTY() {
			return "", "", stopMsg("--from - reads the draft from standard input; redirect a file into it (git review walkthrough draft --build --from - " + p.branch + " < order.md) or pass --from <file>")
		}
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(label)
	}
	if err != nil {
		return "", "", stopMsg("could not read " + label)
	}
	if content = normalize(raw); strings.TrimSpace(content) == "" {
		return "", "", stopMsg(label + " is empty; a reading order needs at least one entry")
	}
	return content, label, nil
}

func stdinTTY() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// deliver writes the walkthrough. The range that a draft was written against
// is in refs, and changes with it or not at all.
func (p *draftPlan) deliver(body []byte, notes string) error {
	if st, err := os.Lstat(p.target); err == nil && !st.Mode().IsRegular() {
		return stopMsg(p.targetrel + " exists and is not a file; move it out of the way first")
	}
	refs := map[string]string{}
	switch {
	case p.author:
	case p.compare:
		if !p.a.build {
			refs["refs/worktree/review-compare/draft/"+strings.TrimPrefix(p.branch, "compare/")] = p.comparePack
		}
	default:
		key, legacy := draftRefNames(p.format, p.branch)
		pack := ""
		if p.fixed != nil {
			pack = p.fixed.pack
		}
		if pack != "" || !p.a.build {
			refs[key], refs[legacy] = pack, ""
		}
	}
	failed := stopMsg("could not write " + p.targetrel + "; the branch name may not be usable as a file name on this system")
	if err := os.MkdirAll(filepath.Dir(p.target), 0o777); err != nil {
		return failed
	}
	tmp := p.target + ".tmp." + strconv.Itoa(os.Getpid())
	held := scratch(tmp)
	defer held.run()
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return failed
	}
	_, _ = os.Stderr.WriteString(notes)
	defer shield()()
	var undo []func()
	restore := func(err error) error {
		for _, f := range undo {
			f()
		}
		return err
	}
	for ref, want := range refs {
		was, err := draftRefOID(ref)
		if err != nil {
			return restore(err)
		}
		if err := moveRef(ref, want, was); err != nil {
			return restore(stopMsg("could not record the range of the walkthrough draft"))
		}
		undo = append(undo, func() { _ = moveRef(ref, was, want) })
	}
	err := injectArgs("mv", tmp, p.target)
	if err == nil {
		err = os.Rename(tmp, p.target)
	}
	if err != nil {
		return restore(stopMsg("could not write " + p.targetrel))
	}
	held.disarm()
	return nil
}

// moveRef sets a ref that still has the old value, or removes it.
func moveRef(ref, want, was string) error {
	switch {
	case want == was:
		return nil
	case want == "":
		_, err := gitW(nil, "update-ref", "-d", ref, was)
		return err
	}
	_, err := gitW(nil, "update-ref", ref, want, was)
	return err
}

func draftRefNames(format, branch string) (key, legacy string) {
	return "refs/worktree/review-start/draft-key/" + blobID(format, []byte(branch)), "refs/worktree/review-start/draft/" + branch
}

func draftRefOID(ref string) (string, error) {
	oid, code, err := gitOut("show-ref", "--hash", "--verify", ref)
	if err != nil || code != 0 {
		return "", err
	}
	return oid, nil
}

// reconcile keeps the number and the text of every entry whose file is still
// in the range, adds the new files at the end, and names the ones that the PR
// no longer changes. With --delta, an entry for a file that only the rest of
// the PR changes stays too.
func (p *draftPlan) reconcile(content string) {
	in := map[string]bool{}
	for _, path := range append(slices.Clone(p.files), p.prFiles...) {
		in[path] = true
	}
	at := map[string]int{}
	cur := -1
	for _, line := range docLines(content) {
		if strings.HasPrefix(line, "## ") {
			ord, path := headingOf(line)
			if cur = -1; path == "" {
				continue
			}
			// The text of a repeated heading goes to the first one.
			if i, seen := at[path]; seen {
				cur = i
				continue
			}
			if at[path] = -1; !in[path] {
				p.removed = append(p.removed, path)
				continue
			}
			cur = len(p.merged)
			at[path] = cur
			p.merged = append(p.merged, draftEntry{ord: ord, path: path, had: true})
			continue
		}
		if cur >= 0 {
			p.merged[cur].body = append(p.merged[cur].body, line)
		}
	}
	p.kept = len(p.merged)
	slices.SortStableFunc(p.merged, func(a, b draftEntry) int { return a.order() - b.order() })
	for _, path := range p.files {
		if _, seen := at[path]; !seen {
			p.merged = append(p.merged, draftEntry{path: path})
			p.added++
		}
	}
	p.preamble = updatePreamble(stripPrompt(content))
}

// order is the position that the reader gave it, with the unfilled ones last.
func (e draftEntry) order() int {
	if n, err := strconv.Atoi(e.ord); err == nil && n < math.MaxInt32 {
		return n
	}
	return math.MaxInt32
}

// headingOf reads a "## N. <path>" heading. path is "" if it is not one.
func headingOf(line string) (ord, path string) {
	rest := strings.TrimPrefix(line, "## ")
	if m := draftEntryRest.FindStringSubmatch(rest); m != nil {
		return strings.TrimPrefix(m[1], "?"), trimTrailingBlank(rest[len(m[0]):])
	}
	return "", ""
}

// lookupAny reads a key that either of the two can have.
func lookupAny(c *config, extra map[string]string, key string) (string, bool) {
	if v, ok := c.lookup(key); ok {
		return v, true
	}
	if v, ok := extra[key]; ok && v != "\x00novalue" {
		return v, true
	}
	return "", false
}

// draftMode is how a recorded range spells its flags.
func draftMode(delta, local, offline bool) string {
	d, dl, off := "0", "0", "0"
	if delta {
		d = "1"
	}
	if local || offline {
		dl = "1"
	}
	if offline {
		off = "1"
	}
	return d + dl + off
}

func orElse(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

func hexObject(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// stopMsg is a refusal: "error: …" and status 1.
type stopMsg string

func (s stopMsg) Error() string { return string(s) }

func (p *draftPlan) skeletonSummary() []byte {
	if p.update {
		if p.a.porcelain {
			return []byte(fmt.Sprintf("merged\t%d\t%d\t%d\n", p.kept, p.added, len(p.removed)))
		}
		next := "no new entries to fill in; run git review walkthrough draft --build" + p.draftflags + " " + p.branch + " when you are ready"
		if p.added > 0 {
			next = "fill in the new entries, then run git review walkthrough draft --build" + p.draftflags + " " + p.branch
		}
		line := fmt.Sprintf("updated %s: %d kept, %d added, %d dropped%s\n",
			p.targetrel, p.kept, p.added, len(p.removed), adviceSuffix(p.advice, "; "+next))
		return []byte(line)
	}
	if p.a.porcelain {
		return []byte(fmt.Sprintf("merged\t0\t%d\t0\n", len(p.files)))
	}
	suffix := adviceSuffix(p.advice, "; fill in the order and why, then run git review walkthrough draft --build"+p.draftflags+" "+p.branch)
	return []byte(fmt.Sprintf("wrote %s with %d file(s) from %s%s\n", p.targetrel, len(p.files), p.srclabel, suffix))
}

func adviceSuffix(on bool, s string) string {
	if on {
		return s
	}
	return ""
}

const noGuideNote = "note: no authoring guide. Create one with:\n" +
	"        git review walkthrough guide         (yours, outside the work tree)\n" +
	"        git review walkthrough guide --team  (this repository, committed)\n"

func (p *draftPlan) skeleton() []byte {
	var b strings.Builder
	b.WriteString("# Walkthrough\n\n")
	b.WriteString(p.promptBlock())
	b.WriteByte('\n')
	if p.update {
		b.WriteString("<!-- Update the reading order for this PR. Entries that already carry\n")
		b.WriteString("     a number and a why are FINISHED: leave them exactly as they are,\n")
		b.WriteString("     prose included. Only the \"## ?.\" entries below are yours to fill\n")
		b.WriteString("     in -- they are files the PR did not touch when this was last\n")
		b.WriteString("     written. Do not add, remove, or reorder entries, and do not move\n")
		b.WriteString("     any line.\n\n")
		b.WriteString("     If an existing why no longer describes what its file now does,\n")
		b.WriteString("     rewrite that one why. Nothing else.\n\n")
	} else {
		b.WriteString("<!-- Author the reading order for this PR. The entries below are\n")
		b.WriteString("     PLACEHOLDERS. Edit them in place: do not add, remove, or reorder\n")
		b.WriteString("     entries, and do not move any line -- keep every file exactly where\n")
		b.WriteString("     it is, and keep all of them.\n\n")
	}
	b.WriteString("       * \"## ?. <file>\": replace only the \"?\" with a reading position\n")
	b.WriteString("         (1, 2, 3, ...). build orders the files by these numbers and\n")
	b.WriteString("         renumbers them 1..N, so you never reorder the lines yourself.\n")
	b.WriteString("       * The why placeholder beneath each file is an HTML comment line.\n")
	b.WriteString("         DELETE that whole comment (opening and closing markers\n")
	b.WriteString("         included) and write a plain-text note on what to look at and\n")
	b.WriteString("         why in its place. Leaving the comment there, even with text\n")
	b.WriteString("         inside it, counts as unfilled and build will reject it.\n")
	b.WriteString("       * Mark the essential entries: on the few files that carry the\n")
	b.WriteString("         change -- the ones a reviewer must not skim -- add a line\n")
	b.WriteString("         reading exactly \"> key\" as the FIRST line of the why. It takes\n")
	b.WriteString("         no value; the why says the rest. Leave every other entry\n")
	b.WriteString("         unmarked: the marker is only useful while it stays selective,\n")
	b.WriteString("         so mark a handful, not half the PR. Generated files, lockfiles,\n")
	b.WriteString("         mechanical renames and the like are exactly what stays unmarked.\n")
	if p.update {
		b.WriteString("       * The \"## Heads-up\" section below is carried over as it was.\n")
		b.WriteString("         Change it only if what is delicate about this PR changed.\n")
	} else {
		b.WriteString("       * Fill in the \"## Heads-up\" section below with what a reviewer\n")
		b.WriteString("         should keep in mind before opening a single file.\n")
	}
	b.WriteString(p.guideBullet())
	if p.author {
		b.WriteString("     Note: this walkthrough is built from committed history, over the range\n")
		b.WriteString("     named at the top of this file. Commit the PR before authoring it --\n")
		b.WriteString("     with uncommitted changes you may be annotating incomplete work, and\n")
		b.WriteString("     build will not see those files. Commit them first; never push\n")
		b.WriteString("     automatically.\n\n")
		if p.a.toStdout {
			b.WriteString("     Then validate and install what you wrote with:\n")
			b.WriteString("       git review walkthrough build --from <file>\n")
			b.WriteString("     (or --from - to read it from standard input) -->\n\n")
		} else {
			b.WriteString("     Then validate and write with:  git review walkthrough build -->\n\n")
		}
		p.skeletonTail(&b)
		return []byte(b.String())
	}
	fmt.Fprintf(&b, "     Note: this walkthrough is built from the committed history of\n")
	fmt.Fprintf(&b, "     %s, over the range named at the top of this file and\n", p.srclabel)
	b.WriteString("     never from your working tree -- the edits you make while reviewing\n")
	b.WriteString("     are invisible here, and nothing you write in this file is\n")
	b.WriteString("     ever staged or committed.\n\n")
	if p.a.toStdout {
		fmt.Fprintf(&b, "     Then validate and install what you wrote with:\n")
		fmt.Fprintf(&b, "       git review walkthrough draft --build --from <file>%s %s\n", p.draftflags, p.branch)
		b.WriteString("     (or --from - to read it from standard input) -->\n\n")
	} else {
		fmt.Fprintf(&b, "     Then validate and write with:  git review walkthrough draft --build%s %s -->\n\n", p.draftflags, p.branch)
	}
	p.skeletonTail(&b)
	return []byte(b.String())
}

// skeletonTail writes the preamble and the entries, kept or blank.
func (p *draftPlan) skeletonTail(b *strings.Builder) {
	if p.update {
		if p.preamble != "" {
			b.WriteString(p.preamble)
			b.WriteString("\n\n")
		}
		for _, e := range p.merged {
			fmt.Fprintf(b, "## %s. %s\n", orElse(e.ord, "?"), e.path)
			if e.had {
				for _, line := range trimBlank(e.body) {
					b.WriteString(line)
					b.WriteByte('\n')
				}
			} else {
				b.WriteString("<!-- why: -->\n")
			}
			b.WriteByte('\n')
		}
	} else {
		b.WriteString("## Heads-up\n\n")
		b.WriteString("<!-- heads-up: the delicate parts of this PR, in a few lines -- the\n")
		b.WriteString("     invariants it can break, the subtle or risky bits, anything that\n")
		b.WriteString("     looks fine in isolation but is not, and what to be suspicious of.\n")
		b.WriteString("     This is read once, before the first file. DELETE this whole comment\n")
		b.WriteString("     (opening and closing markers included) and write it as plain text.\n")
		b.WriteString("     If nothing here is delicate, delete the \"## Heads-up\" heading too --\n")
		b.WriteString("     an empty section is worse than none. Leaving the comment, even with\n")
		b.WriteString("     text inside it, counts as unfilled and build will reject it. -->\n\n")
		for _, f := range p.files {
			fmt.Fprintf(b, "## ?. %s\n<!-- why: -->\n\n", f)
		}
	}
}

// promptBlock says which range to read and how, for whoever fills the file in.
func (p *draftPlan) promptBlock() string {
	var b strings.Builder
	kind := "commit"
	if p.lowerIsTree() {
		kind = "tree"
	}
	b.WriteString("<!-- git-review-range: what this reading order covers, and how to see it.\n")
	b.WriteString("     This block is for whoever fills the walkthrough in (usually an agent).\n")
	b.WriteString("     It is kept when the file is rebuilt, it is never shown to the reviewer,\n")
	b.WriteString("     and it does not render on the PR. Nothing here is run for you.\n\n")
	b.WriteString("     Range under review, resolved when this skeleton was written:\n")
	fmt.Fprintf(&b, "       tip   %s  (%s)\n", p.tip, p.tiplabel)
	fmt.Fprintf(&b, "       base  %s  (%s)\n\n", p.lower, kind)
	fmt.Fprintf(&b, "     Generated with: %s\n\n", p.genflags)
	if p.compare {
		// compare_emit_draft_context
		fmt.Fprintf(&b, "     compare-base %s\n     compare-target %s\n", p.acommit, p.bcommit)
		fmt.Fprintf(&b, "     compare-from %s\n", encodeSelector(p.aSel))
		fmt.Fprintf(&b, "     compare-to %s\n\n", encodeSelector(p.bSel))
	}
	if p.a.delta {
		b.WriteString("     This is an incremental range: it covers only what was added since your\n")
		fmt.Fprintf(&b, "     previous review of %s, not the whole PR.\n\n", p.branch)
	}
	switch {
	case p.author:
		b.WriteString("     You are standing on the PR branch: your working tree has the PR, plus\n")
		b.WriteString("     anything you have not committed. This walkthrough covers committed\n")
		b.WriteString("     history only.\n\n")
	case p.inReview():
		b.WriteString("     You are inside an active review: your working tree carries PR content\n")
		b.WriteString("     plus the reviewer's own edits, and how much of the PR depends on the\n")
		b.WriteString("     review mode.\n\n")
	default:
		b.WriteString("     You are standing on the base branch: the files listed below exist in\n")
		b.WriteString("     your working tree with their PRE-PR content. Reading them there gives\n")
		b.WriteString("     you the old code.\n\n")
	}
	b.WriteString("     Write the reading order over the range above, not over what your working\n")
	b.WriteString("     tree happens to contain. Use the commands below to see the real content.\n\n")
	b.WriteString("     For any file <path> listed below:\n")
	b.WriteString("       the change the PR makes to it\n")
	fmt.Fprintf(&b, "         git diff %s %s -- <path>\n", p.lower, p.tip)
	b.WriteString("       its content after the PR\n")
	fmt.Fprintf(&b, "         git show %s:<path>\n", p.tip)
	b.WriteString("       its content before the PR\n")
	fmt.Fprintf(&b, "         git show %s:<path>\n", p.lower)
	b.WriteString("       every file in the range, again\n")
	fmt.Fprintf(&b, "         git diff --name-only %s %s\n", p.lower, p.tip)
	b.WriteString("     A file the PR deletes has no \"after\" content: git show will fail on it,\n")
	b.WriteString("     and that failure is the answer.\n")
	b.WriteString("-->\n")
	return b.String()
}

func trimBlank(lines []string) []string {
	s, e := 0, len(lines)-1
	for s <= e && strings.Trim(lines[s], " \t") == "" {
		s++
	}
	for e >= s && strings.Trim(lines[e], " \t") == "" {
		e--
	}
	if s > e {
		return nil
	}
	return lines[s : e+1]
}

// stripPrompt leaves out the block of instructions before the first entry.
func stripPrompt(content string) string {
	var out []string
	done, skip, seen := false, false, false
	for _, line := range docLines(content) {
		if !done && strings.HasPrefix(line, "## ") {
			rest := line[3:]
			if draftEntryRest.MatchString(rest) {
				done = true
			}
		}
		if skip {
			if strings.Contains(line, "-->") {
				skip = false
			}
			continue
		}
		if !done && !seen && strings.HasPrefix(line, "<!-- git-review-range:") {
			seen = true
			if !strings.Contains(line, "-->") {
				skip = true
			}
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// updatePreamble is what there is between the title and the first entry.
func updatePreamble(content string) string {
	lines := docLines(content)
	var buf []string
	for i, line := range lines {
		if i == 0 && line == "# Walkthrough" {
			continue
		}
		if strings.HasPrefix(line, "## ") && draftEntryRest.MatchString(line[3:]) {
			break
		}
		buf = append(buf, line)
	}
	buf = trimBlank(buf)
	if len(buf) == 0 {
		return ""
	}
	return strings.Join(buf, "\n")
}

// validate checks a filled walkthrough against the range, and rewrites it.
func (p *draftPlan) validate(content, label string) (notes string, built []byte, err error) {
	lines := docLines(content)
	for _, line := range lines {
		if strings.HasPrefix(line, "## ?. ") {
			return "", nil, stopMsg("unfilled entries remain (## ?. ...); give each a number, then rebuild")
		}
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "<!-- why") {
			return "", nil, stopMsg("unfilled why-comments remain (<!-- why ...); replace each with prose, then rebuild")
		}
	}
	for _, line := range preambleLines(lines) {
		if strings.HasPrefix(line, "<!-- heads-up") {
			return "", nil, stopMsg("the heads-up placeholder is still there; replace it with prose, or delete the whole ## Heads-up section if nothing in this PR is delicate, then rebuild")
		}
	}
	for _, line := range lines {
		if draftKeyValue.MatchString(line) {
			return "", nil, stopMsg("the > key marker takes no value; write it on a line of its own and put the reason in the why")
		}
	}
	var bad []string
	for i, line := range lines {
		if draftMalformed.MatchString(line) && !draftExactHead.MatchString(line) {
			bad = append(bad, fmt.Sprintf("%d: %s", i+1, line))
		}
	}
	if len(bad) > 0 {
		return "", nil, stopMsg("entry heading(s) not in the '## N. <path>' form: " + strings.Join(bad, ";") + "; fix the heading(s), then rebuild")
	}
	ents := walkParse(content)
	if len(ents) == 0 {
		if p.a.fromSet {
			return "", nil, stopMsg("no entries found in " + label + "; a reading order needs at least one '## N. <path>' entry")
		}
		if p.author {
			return "", nil, stopMsg("no entries found; run git review walkthrough init and fill it in")
		}
		return "", nil, stopMsg("no entries found in " + p.targetrel + "; write the skeleton again with git review walkthrough draft --force" + p.draftflags + " " + p.branch + ", then fill it in")
	}
	paths := make([]string, len(ents))
	for i, e := range ents {
		paths[i] = e.path
	}
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	var dups []string
	for i := 1; i < len(sorted); i++ {
		if sorted[i] == sorted[i-1] && (len(dups) == 0 || dups[len(dups)-1] != sorted[i]) {
			dups = append(dups, sorted[i])
		}
	}
	if len(dups) > 0 {
		return "", nil, stopMsg("duplicate paths in walkthrough: " + strings.Join(dups, " "))
	}
	have := map[string]bool{}
	for _, path := range paths {
		have[path] = true
	}
	var missing, extra []string
	for _, path := range p.files {
		if !have[path] {
			missing = append(missing, path)
		}
	}
	// With --delta, an entry can be about the rest of the PR.
	in := map[string]bool{}
	for _, path := range p.prFiles {
		in[path] = true
	}
	for _, path := range paths {
		if !in[path] {
			extra = append(extra, path)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		if len(missing) > 0 {
			fmt.Fprintf(os.Stderr, "error: changed in the PR but missing from the walkthrough: %s\n", strings.Join(missing, " "))
		}
		if len(extra) > 0 {
			fmt.Fprintf(os.Stderr, "error: in the walkthrough but not changed in the PR: %s\n", strings.Join(extra, " "))
		}
		_, _ = os.Stderr.WriteString(p.dirtyNote())
		return "", nil, verbExit{code: 1}
	}
	anchors := p.anchors(paths)
	return staleAndKeys(content, anchors, len(ents)), p.rewrite(content, ents, anchors), nil
}

func preambleLines(lines []string) []string {
	for i, line := range lines {
		if strings.HasPrefix(line, "## ") && draftEntryRest.MatchString(line[3:]) {
			return lines[:i]
		}
	}
	return lines
}

// anchors are the blobs that each entry describes. Without them build still works.
func (p *draftPlan) anchors(paths []string) map[string]string {
	var q strings.Builder
	for _, path := range paths {
		q.WriteString(p.tip + ":" + path + "\n")
	}
	out, err := gitIn(q.String(), "cat-file", "--batch-check")
	answers := strings.Split(out, "\n")
	if err != nil || len(answers) != len(paths) {
		return nil
	}
	m := map[string]string{}
	for i, line := range answers {
		if oid, _, _ := strings.Cut(line, " "); hexOID(oid) && !strings.HasSuffix(line, " missing") {
			m[paths[i]] = oid
		} else {
			m[paths[i]] = "-" // the PR deletes it
		}
	}
	return m
}

// staleAndKeys are the notes about texts older than their file, and about marks that do not select.
func staleAndKeys(content string, anchors map[string]string, count int) string {
	var stale []string
	cur := ""
	keys := 0
	counted := false
	entry := false
	for _, line := range docLines(content) {
		if strings.HasPrefix(line, "## ") {
			_, cur = headingOf(line)
			entry, counted = cur != "", false
			continue
		}
		if entry && !counted && draftKeyLine.MatchString(line) {
			keys++
			counted = true
		}
		if cur != "" && strings.HasPrefix(line, "> at: ") {
			a := strings.Trim(line[len("> at: "):], " \t")
			if a != "" && anchors != nil {
				if now, ok := anchors[cur]; ok && now != a {
					stale = append(stale, cur)
				}
			}
		}
	}
	var b strings.Builder
	if len(stale) > 0 {
		fmt.Fprintf(&b, "note: %d why/whys were written against an older version of their file:\n", len(stale))
		for _, path := range stale {
			b.WriteString("        ")
			b.WriteString(path)
			b.WriteByte('\n')
		}
		b.WriteString("      Reread those and rewrite the ones that no longer describe the file.\n")
	}
	if keys == count && count > 1 {
		b.WriteString("note: every entry is marked > key; the marker only helps a reviewer while it stays selective\n")
	} else if keys == 0 && count >= 6 {
		b.WriteString("note: no entry is marked > key; consider marking the few files that carry the change\n")
	}
	return b.String()
}

// rewrite orders and renumbers the entries, with the marks before the text.
func (p *draftPlan) rewrite(content string, ents []parsedEntry, anchors map[string]string) []byte {
	ordered := append([]parsedEntry(nil), ents...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].ord < ordered[j].ord })
	bodies := map[string][]string{}
	keys := map[string]bool{}
	cur := ""
	for _, line := range docLines(content) {
		if strings.HasPrefix(line, "## ") {
			_, cur = headingOf(line)
			continue
		}
		if cur == "" {
			continue
		}
		if draftKeyLine.MatchString(line) || strings.HasPrefix(line, "> at: ") {
			if draftKeyLine.MatchString(line) {
				keys[cur] = true
			}
			continue
		}
		bodies[cur] = append(bodies[cur], line)
	}
	pre := walkPreamble(stripPrompt(content))
	var b strings.Builder
	b.WriteString("# Walkthrough\n\n")
	b.WriteString(p.promptBlock())
	b.WriteByte('\n')
	if pre != "" {
		b.WriteString(pre)
		b.WriteString("\n\n")
	}
	for i, e := range ordered {
		fmt.Fprintf(&b, "## %d. %s\n", i+1, e.path)
		body := trimBlank(bodies[e.path])
		if keys[e.path] {
			b.WriteString("> key\n")
		}
		if anchors != nil {
			if oid := anchors[e.path]; oid != "" && oid != "-" {
				b.WriteString("> at: ")
				b.WriteString(oid)
				b.WriteByte('\n')
			}
		}
		for _, line := range body {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func (p *draftPlan) builtLine(content string) string {
	n, keys := entryCounts(content)
	noun, suffix := entryNoun(n), keySuffix(keys)
	if p.compare {
		return fmt.Sprintf("built %s: %d %s%s, ordered and renumbered; git review compare --draft %s now reads it\n",
			p.targetrel, n, noun, suffix, p.branch)
	}
	reopen := p.draftflags
	if p.fixed != nil && p.fixed.pack != "" {
		reopen = " --from-draft" + p.draftflags + " --"
	}
	return fmt.Sprintf("built %s: %d %s%s, ordered and renumbered; git review start%s %s now reads it\n",
		p.targetrel, n, noun, suffix, reopen, p.branch)
}

// lowerIsTree: the range starts at a tree without the base content.
func (p *draftPlan) lowerIsTree() bool {
	kind, _, _ := gitOut("cat-file", "-t", p.lower)
	return kind == "tree"
}
