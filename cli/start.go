package main

// start.go: git review start, with its ranges (base, --delta, --from), its
// layouts (whole, walk, --step, --keys), the prepared ranges that clients open
// and the range saved with a walkthrough draft. start_net.go resolves the
// range against the remote and launch.go opens the isolated checkout.
//
// Everything that can refuse runs before the first write.

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type startArgs struct {
	prepare, noWalk, step, keys, offline bool
	release, fromDraft                   bool
	local                                bool // --local, o --offline (que lo implica)
	delta                                bool
	from                                 string // --from tal como se escribió (selector)
	base                                 string
	baseSet                              bool
	branch                               string
	fetched                              bool   // con red, el fetch ya se hizo
	note                                 []byte // y esta nota va antes del rechazo
	checkout                             string // --isolated o --in-place; el último gana
	launch                               bool   // --isolated, la config o GIT_REVIEW_CHECKOUT
	prepared                             string // --prepared=<token>, también vacío
}

// startStop es un rechazo con red: la nota que el shell ya imprimió y su error.
// pre es el stderr de git (un fetch que falló) y va antes de la línea error:.
type startStop struct {
	pre, note []byte
	msg       string
}

func (s startStop) Error() string { return s.msg }

type startPlan struct {
	opening
	args                                         startArgs
	src, baseName, remote                        string
	baseOID, prev                                string
	marker, deltaRef                             string
	bound, pinnedFrom, rangeDesc                 string // the exclusive start of the range, as given; lower leaves out merged base content
	modeFlags, baseLabel, shownBase, draftSuffix string
	localMode, advice                            bool
	saved                                        bool     // the range came from a manifest
	launchRefs                                   []string // manifests copied to the isolated checkout
	restricted                                   bool     // reviewworkspacehistory
	fromDraft, hasDraftFile                      bool
	draftText, content                           string
	paths, order, guided, commits                []string
	key, annotated                               map[string]bool
	stderr                                       []byte
}

// parseStart reads arguments that startUsageScreen already accepted.
func parseStart(rest []string) startArgs {
	var a startArgs
	positional := func(arg string) {
		if a.branch == "" {
			a.branch = arg
		} else if arg != "" {
			a.base, a.baseSet = arg, true
		}
	}
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		name, val, inline := strings.Cut(arg, "=")
		if !inline && (arg == "--base" || arg == "--from") && i+1 < len(rest) {
			i++
			val = rest[i]
		}
		switch name {
		case "--":
			for _, pos := range rest[i+1:] {
				positional(pos)
			}
			return a
		case "--offline":
			a.offline, a.local = true, true
		case "--local":
			a.local = true
		case "--isolated":
			a.checkout = "isolated"
		case "--in-place":
			a.checkout = "current"
		case "--prepare":
			a.prepare = true
		case "--prepared":
			a.prepared = val
		case "--release":
			a.release = true
		case "--from-draft":
			a.fromDraft = true
		case "--no-walk":
			a.noWalk = true
		case "--step":
			a.step = true
		case "--keys":
			a.keys = true
		case "--delta", "-d":
			a.delta = true
		case "--from":
			a.from = val
		case "--base":
			a.base, a.baseSet = val, true
		default:
			positional(arg)
		}
	}
	return a
}

func startVerb(rest []string) (outcome, error) {
	args := parseStart(rest)
	if args.release {
		if _, code, err := git("rev-parse", "--git-dir"); err != nil || code != 0 {
			return outcome{}, stopMsg("not a git repository")
		}
		return outcome{}, args.releaseStart()
	}
	plan, err := planStart(args)
	if err != nil {
		return outcome{}, err
	}
	if plan.managed {
		return plan.launchOpen()
	}
	if plan.args.prepare {
		return plan.writePrepare()
	}
	return plan.writeOpen()
}

// refuse is a refusal before any write. After a fetch, the note that the
// local branch differs goes first.
func (a startArgs) refuse(msg string) error {
	if len(a.note) > 0 {
		return startStop{note: a.note, msg: msg}
	}
	return stopMsg(msg)
}

const noBase = "no base branch set; pass one as an argument or with --base, or run: git config reviewworkflow.base <branch>"

// savedRange is a range that Git already resolved: the manifest of a
// start --prepare, or the one kept with a walkthrough draft. refs travel to
// an isolated checkout.
type savedRange struct {
	tip, base, from, previous, label string
	selector                         string // the base as the developer wrote it
	refs                             []string
}

type rangeMode int

const (
	exactRange         rangeMode = iota // --prepared: the selectors must be the same
	draftRange                          // --from-draft: the base is the one the draft was written against
	draftExplicitRange                  // --from-draft with a base given now
)

func readSavedRange(ref string, ident func(base string) string, format, base string, mode rangeMode) (savedRange, error) {
	var none savedRange
	pack, code, err := gitOut("show-ref", "--hash", "--verify", ref)
	if err != nil || code != 0 || pack == "" {
		return none, stopMsg("prepared review is unavailable")
	}
	body, code, err := gitOut("--no-replace-objects", "log", "-1", "--encoding=none", "--format=%B", pack, "--")
	if err != nil || code != 0 {
		return none, stopMsg("prepared review is unavailable")
	}
	first, _, _ := strings.Cut(body, "\n")
	f := readVars(first, 8)
	received, label, tip, baseOID, previous, cutoff, draftID, ancestry := f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7]
	const marker = "\n\nbase="
	if i := strings.Index(body, marker); mode == draftRange && i >= 0 && strings.HasSuffix(body, ".") {
		base = strings.TrimSuffix(body[i+len(marker):], ".")
	}
	expected := ident(base)
	if received != expected && (mode == exactRange || draftID != expected) {
		return none, stopMsg("prepared review does not match the selected branch and range")
	}
	if strings.HasPrefix(ref, "refs/worktree/review-start/pending/") {
		current, err := ancestryID(format)
		if err != nil {
			return none, err
		}
		if ancestry != current {
			return none, stopMsg("review ancestry has changed; prepare the review again")
		}
	}
	if label != "local" && label != "remote" {
		return none, stopMsg("invalid prepared review base")
	}
	baseOID, previous, cutoff = undash(baseOID), undash(previous), undash(cutoff)
	for _, c := range []string{tip, orElse(baseOID, tip), orElse(cutoff, tip)} {
		if !hexDigits(c) || len(c) != len(pack) {
			return none, stopMsg("invalid prepared review commit")
		}
	}
	listed, code, err := git("for-each-ref", "--format=%(objectname) %(refname)",
		"refs/worktree/review-start/pending/",
		"refs/worktree/review-start/draft/",
		"refs/worktree/review-start/draft-key/")
	if err != nil || code != 0 {
		return none, unsupported{"could not read the prepared ranges"}
	}
	return savedRange{tip: tip, base: baseOID, from: cutoff, previous: previous, label: label, selector: base,
		refs: nonEmptyLines(string(listed))}, nil
}

func pendingStartRef(token string) (string, error) {
	if !hexObject(token, 40) && !hexObject(token, 64) {
		return "", stopMsg("invalid prepared review token")
	}
	return "refs/worktree/review-start/pending/" + token, nil
}

// releaseStart drops a prepared range that nobody will open.
func (a startArgs) releaseStart() error {
	if a.prepare || a.fromDraft || a.delta || a.step || a.noWalk || a.keys || a.local || a.from != "" || a.base != "" || a.prepared != "" {
		return stopMsg("--release takes just a prepared review token")
	}
	ref, err := pendingStartRef(a.branch)
	if err != nil {
		return err
	}
	_, err = gitW(nil, "update-ref", "-d", ref)
	return err
}

func isReviewBranch(name string) bool {
	return strings.HasPrefix(name, "review/") || strings.HasPrefix(name, "review-saved/") || strings.HasPrefix(name, "review-fixes/")
}

const dirtyTree = stopMsg("you have local changes; commit or stash them first")

func planStart(args startArgs) (*startPlan, error) {
	checkout, err := readCheckout()
	if err != nil {
		return nil, err
	}
	format, cur := checkout.format, strings.TrimPrefix(checkout.returnRef, "refs/heads/")
	_, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return nil, err
	}
	if args.launch, err = args.effectiveLaunch(extra); err != nil {
		return nil, err
	}
	if args.fromDraft && args.prepared != "" {
		return nil, stopMsg("choose --from-draft or --prepared")
	}
	if args.prepare && (args.step || args.noWalk || args.keys) {
		return nil, stopMsg("--prepare takes range options only")
	}
	if args.offline {
		os.Setenv("GIT_NO_LAZY_FETCH", "1")
	}
	if args.branch == "" {
		if cur == "" {
			return nil, stopMsg("no branch given and HEAD is detached; name a branch to review")
		}
		if isReviewBranch(cur) {
			return nil, stopMsg("refusing to review a review branch (HEAD is " + cur + "); name a branch to review")
		}
		args.branch = cur
	}
	src := args.branch
	if !args.prepare && !args.launch {
		dirty, err := worktreeDirty()
		if err != nil {
			return nil, err
		}
		if dirty {
			return nil, dirtyTree
		}
	}
	if isReviewBranch(src) {
		return nil, stopMsg("refusing to review a review branch (" + src + ")")
	}
	if _, code, err := git("check-ref-format", "refs/heads/"+src); err != nil || code != 0 {
		return nil, stopMsg("invalid branch: " + src)
	}
	baseName := args.base
	if !args.baseSet {
		baseName = strings.TrimPrefix(extra["reviewworkflow.base"], "\x00novalue")
	}
	remote := strings.TrimPrefix(extra["reviewworkflow.remote"], "\x00novalue")
	if remote == "" {
		remote = "origin"
	}
	modeFlags, marker, srcLabel, draftSuffix := "000", "reviewworkflow."+src+".reviewed", remote+"/"+src, ""
	if args.local {
		// The base is a separate question: it still resolves against the
		// remote, unless --offline.
		modeFlags, marker, srcLabel, draftSuffix = "010", "reviewworkflowlocal."+src+".reviewed", src, " --local"
	}
	if args.offline {
		modeFlags, draftSuffix = "011", " --offline"
	}
	if args.delta {
		modeFlags = "1" + modeFlags[1:]
		draftSuffix += " --delta"
	}

	// Where the review ends, and the commits its selectors name.
	var got remoteRange
	var saved *savedRange
	switch {
	case args.prepared != "" || args.fromDraft:
		if args.prepare {
			return nil, stopMsg("choose --prepare or --prepared")
		}
		ref, mode := "", exactRange
		if args.fromDraft {
			if ref, err = findDraftRef(format, src); err != nil {
				return nil, err
			}
			if ref == "" {
				return nil, stopMsg("prepared draft range is unavailable")
			}
			if mode = draftRange; args.baseSet {
				mode = draftExplicitRange
			}
		} else if ref, err = pendingStartRef(args.prepared); err != nil {
			return nil, err
		}
		ident := func(base string) string { return rangeIdentity(format, remote, src, base, args.from, modeFlags) }
		r, err := readSavedRange(ref, ident, format, baseName, mode)
		if err != nil {
			return nil, err
		}
		saved, baseName = &r, r.selector
		got = remoteRange{tip: r.tip, base: r.base, from: r.from, baseRemote: r.label == "remote"}
	case args.offline:
		if baseName != "" {
			if got.base, err = commitOID("refs/heads/" + baseName); err == nil && got.base == "" {
				got.base, err = commitOID(baseName)
			}
		}
		if err == nil && args.from != "" {
			if got.from, err = commitOID(args.from); err == nil && got.from == "" {
				return nil, stopMsg("unknown commit: " + args.from)
			}
		}
		if err != nil {
			return nil, err
		}
	case !args.local || baseName != "" || args.from != "":
		if got, err = fetchRange(remote, src, baseName, args.from, args.local); err != nil {
			return nil, err
		}
	}
	if args.local && saved == nil {
		got.tip = "refs/heads/" + src
	}
	tip, err := commitOID(got.tip)
	if err != nil {
		return nil, err
	}
	if tip == "" {
		return nil, stopMsg(srcLabel + " not found")
	}
	baseLabel, shown := "local", baseName
	if got.baseRemote {
		baseLabel, shown = "remote", showBase(remote, baseName)
	}

	refs, code, err := git("for-each-ref", "--format=%(refname)", "refs/heads/review/"+src, "refs/heads/review-saved/"+src)
	if err != nil || code != 0 {
		return nil, unsupported{"could not read the branches"}
	}
	for _, ref := range nonEmptyLines(string(refs)) {
		switch ref {
		case "refs/heads/review/" + src:
			return nil, stopMsg("review/" + src + " already exists; run git review clean " + src + " first")
		case "refs/heads/review-saved/" + src:
			return nil, stopMsg("you have a saved review of " + src + "; resume it with git review continue " + src +
				" or discard it with git review forget --saved " + src)
		}
	}
	prev := strings.TrimPrefix(extra[marker], "\x00novalue")
	if saved != nil && args.delta && prev != saved.previous {
		return nil, stopMsg("last review point changed; prepare the review again")
	}
	if !args.local && !args.launch {
		note, err := differsNote(remote, src, tip, adviceOn(extra))
		if err != nil {
			return nil, err
		}
		args.note = []byte(note)
	}

	plan := &startPlan{
		opening: checkout, args: args, src: src, baseName: baseName, remote: remote,
		baseOID: got.base, prev: prev, marker: marker,
		deltaRef:  "refs/review-delta/" + blobID(format, []byte(marker)),
		localMode: args.local, modeFlags: modeFlags, baseLabel: baseLabel, shownBase: shown, draftSuffix: draftSuffix,
		advice: adviceOn(extra),
	}
	plan.kind, plan.name, plan.source, plan.base, plan.tip = "review", src, src, baseName, tip
	plan.icase, plan.managed = gitBool(extra, "core.ignorecase"), args.launch
	if saved != nil {
		plan.saved, plan.launchRefs = true, saved.refs
	}
	if err := plan.resolveRange(srcLabel, got.from); err != nil {
		return nil, err
	}
	// The lower bound without the base content that was merged into the PR.
	lower, foldNote, err := foldBound(plan.bound, plan.baseOID, tip)
	if err != nil {
		return nil, err
	}
	plan.lower = lower
	plan.stderr = append(plan.stderr, args.note...)
	if !args.delta && plan.pinnedFrom == "" && !plan.managed {
		if err := plan.notePrevious(); err != nil {
			return nil, err
		}
	}
	plan.stderr = append(plan.stderr, foldNote...)

	if !args.prepare {
		if err := plan.guard(); err != nil {
			return nil, err
		}
	}
	// The reviewer's own draft, if it says something, is the walkthrough.
	dpath, err := draftFile(plan.gitdir+"/review-walkthrough", src)
	if err != nil {
		return nil, err
	}
	if plan.hasDraftFile = isRegular(dpath); plan.hasDraftFile {
		if plan.fromDraft, plan.draftText, err = draftBody(dpath); err != nil {
			return nil, err
		}
	}
	if err := plan.loadWalk(); err != nil {
		return nil, plan.late(err)
	}
	if args.prepare {
		return plan, nil
	}
	if plan.restricted, err = historyMark(); err != nil {
		return nil, err
	}
	plan.planComments()
	return plan, plan.materializeLower()
}

// late prints the notes before a refusal that comes after them.
func (p *startPlan) late(err error) error {
	var stop stopMsg
	if errors.As(err, &stop) && len(p.stderr) > 0 {
		return startStop{note: p.stderr, msg: string(stop)}
	}
	return err
}

// resolveRange sets the exclusive lower bound and how the ready line names it.
func (p *startPlan) resolveRange(srcLabel, from string) error {
	a := p.args
	ancestor := func(oid string) (bool, error) {
		code, err := gitExit("merge-base", "--is-ancestor", oid, p.tip)
		if err != nil {
			return false, unsupported{"could not compare the review range"}
		}
		return code == 0, nil
	}
	short := func(oid string) (string, error) {
		s, code, err := gitOut("rev-parse", "--short", oid)
		if err != nil || code != 0 {
			return "", unsupported{"could not abbreviate " + oid}
		}
		return s, nil
	}
	if p.baseOID != "" {
		mb, code, err := gitOut("merge-base", p.baseOID, p.tip)
		if err != nil {
			return unsupported{"could not compute the merge-base"}
		}
		if code == 0 {
			p.fullBase, _, _ = strings.Cut(mb, "\n")
		}
	}
	switch {
	case a.delta:
		if p.prev == "" {
			return a.refuse("no previous review of " + p.src + " recorded; run a full review first")
		}
		if p.prev == p.tip {
			return a.refuse("no new commits since your last review of " + p.src)
		}
		if ok, err := ancestor(p.prev); err != nil {
			return err
		} else if !ok {
			return a.refuse(p.src + " was force-pushed since your last review; run a full review instead")
		}
		name, err := short(p.prev)
		p.bound, p.rangeDesc = p.prev, "since last review ("+name+")"
		return err
	case a.from != "" || a.fromDraft && from != "":
		if from == "" {
			return a.refuse("prepared lower bound is unavailable; prepare the review again")
		}
		if ok, err := ancestor(from); err != nil {
			return err
		} else if !ok {
			return a.refuse(orElse(a.from, from) + " is not an ancestor of " + srcLabel)
		}
		if from == p.tip {
			return a.refuse("no commits to review after " + orElse(a.from, from))
		}
		name, err := short(from)
		p.pinnedFrom, p.bound, p.rangeDesc = from, from, "since "+name
		return err
	}
	switch {
	case p.baseName == "":
		return a.refuse(noBase)
	case p.baseOID == "":
		return a.refuse(p.shownBase + " not found")
	case p.fullBase == "":
		return a.refuse("could not compute merge-base with " + p.shownBase)
	case p.fullBase == p.tip:
		return a.refuse("no commits to review; " + srcLabel + " is already at " + p.shownBase)
	}
	p.bound, p.rangeDesc = p.fullBase, "vs "+p.shownBase
	return nil
}

// foldBound es resolve_lower_bound. No crea el commit: con --prepare el
// límite es el árbol, y el commit (fold_lower) lo arma materializeLower
// cuando ya no queda un rechazo que vuelva al shell. Sin baseref, o si
// merge-tree no puede excluir la base, el límite sigue siendo start. La
// nota es la del shell y va a stderr.
func foldBound(start, base, tip string) (lower, note string, err error) {
	if base == "" || start == "" {
		return start, "", nil
	}
	mb, code, err := gitOut("merge-base", base, tip)
	if err != nil || (code != 0 && code != 1) {
		return "", "", unsupported{"merge-base del pliegue"}
	}
	if mb == "" || mb == tip {
		return start, "", nil
	}
	_, code, err = git("merge-base", "--is-ancestor", mb, start)
	if err != nil {
		return "", "", unsupported{"ancestro del pliegue"}
	}
	if code == 0 {
		return start, "", nil
	}
	out, code, err := git("merge-tree", "--write-tree", start, mb)
	line := ""
	if err == nil && code == 0 && len(out) > 0 {
		line = strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	}
	if !hexOID(line) {
		return start, "note: could not exclude merged base content from the review diff\n", nil
	}
	return line, "", nil
}

// materializeLower es el commit-tree de fold_lower. La identidad y las
// fechas son las del entorno, como el git del shell, para que el OID
// coincida. --prepare no lo crea. Si falla, todavía no se imprimió nada.
func (p *startPlan) materializeLower() error {
	if p.args.prepare || p.lower == p.bound {
		return nil
	}
	oid, code, err := gitOut("commit-tree", p.lower, "-p", p.bound, "-m", "review lower bound")
	if err != nil || code != 0 || oid == "" {
		return unsupported{"could not record the lower bound of the review"}
	}
	p.lower = oid
	return nil
}

// notePrevious says that part of the range was already reviewed.
func (p *startPlan) notePrevious() error {
	if p.prev == "" || p.prev == p.tip {
		return nil
	}
	if code, err := gitExit("merge-base", "--is-ancestor", p.prev, p.tip); err != nil || code != 0 {
		return nil // rewritten since, or no longer here
	}
	n, code, err := gitOut("rev-list", "--count", p.prev+".."+p.tip)
	short, code2, err2 := gitOut("rev-parse", "--short", p.prev)
	if err != nil || code != 0 || err2 != nil || code2 != 0 {
		return unsupported{"could not compare the review range"}
	}
	suffix := ""
	if p.advice {
		suffix = " (use --delta to review only those)"
	}
	p.stderr = append(p.stderr, fmt.Sprintf("note: previously reviewed at %s; %s new commit(s) since%s\n", short, n, suffix)...)
	return nil
}

// loadWalk reads the walkthrough in force and the order it gives. A
// walkthrough that does not apply never stops a review; --keys does, because
// it asks for one.
func (p *startPlan) loadWalk() error {
	if p.fromDraft {
		p.content = p.draftText
	} else if out, code, err := git("show", p.tip+":.review/walkthrough.md"); err != nil {
		return unsupported{"could not read the walkthrough"}
	} else if code == 0 {
		p.content = normalize(out)
	}
	p.paths, _ = rangePaths(p.lower, p.tip)
	if p.content != "" {
		p.key, p.annotated = entryFlags(p.content)
		p.guided = walkSequence(p.content, p.paths)
	}
	switch {
	case p.args.prepare:
	case p.args.step:
		listed, code, err := git("rev-list", "--reverse", "--first-parent", "--no-merges", p.bound+".."+p.tip)
		if err != nil || code != 0 {
			return unsupported{"could not list the commits of the range"}
		}
		if p.commits = nonEmptyLines(string(listed)); len(p.commits) == 0 {
			return stopMsg("no commits to review in range")
		}
	case p.args.keys:
		switch {
		case p.content == "" && p.hasDraftFile:
			return stopMsg("--keys needs a walkthrough to read keys from, and your draft for " + p.src +
				" is empty; fill it in (or start it over with '" + p.draftCommand() + " --force'), or start without --keys")
		case p.content == "":
			return stopMsg("--keys requires a walkthrough on the PR; none found (or use without --keys)")
		case len(p.guided) == 0:
			return stopMsg("--keys requires a walkthrough with entries in range; none apply to this review")
		}
		for _, path := range p.guided {
			if p.key[path] {
				p.order = append(p.order, path)
			}
		}
		if len(p.order) == 0 {
			return stopMsg("--keys requires at least one walkthrough entry marked > key in range; mark keys or start without --keys")
		}
	case !p.args.noWalk && len(p.guided) > 0:
		p.order = walkReadingOrder(p.content, p.paths)
	}
	return nil
}

func (p *startPlan) draftCommand() string {
	return "git review walkthrough draft" + p.draftSuffix + " " + p.src
}

func adviceOn(extra map[string]string) bool {
	// advice_enabled: el entorno gana, con esas grafías exactas, y si no está
	// sólo un falso explícito de la config apaga la nota.
	switch os.Getenv("GIT_REVIEW_ADVICE") {
	case "0", "false", "no":
		return false
	case "1", "true", "yes":
		return true
	}
	if v, ok := extra["reviewworkflow.advice"]; ok && v != "\x00novalue" {
		switch strings.ToLower(v) {
		case "false", "no", "off", "0":
			return false
		}
	}
	return true
}

func worktreeDirty() (bool, error) {
	for _, args := range [][]string{{"diff", "--quiet"}, {"diff", "--cached", "--quiet"}} {
		_, code, err := git(args...)
		if err != nil || (code != 0 && code != 1) {
			return false, unsupported{"could not compare the working tree"}
		}
		if code == 1 {
			return true, nil
		}
	}
	out, code, err := git("--no-literal-pathspecs", "ls-files", "--others", "--exclude-standard", "--full-name", "--", ":/")
	if err != nil || code != 0 {
		return false, unsupported{"could not list the untracked files"}
	}
	return len(nonEmptyLines(string(out))) > 0, nil
}

func (p *startPlan) writePrepare() (outcome, error) {
	// Las ofertas se arman antes de la ref: un borrador que no se puede leer
	// vuelve al shell sin dejar pending. El shell las imprime después de
	// escribir; si acá salen bien, el commit es el mismo y el stdout coincide.
	var out porcelain
	if len(p.guided) > 0 {
		out.row("offer", "walk", "recommended")
		if p.keyCount(p.guided) > 0 {
			out.row("offer", "keys", "available")
		}
	}
	dpath, err := draftFile(p.gitdir+"/review-walkthrough", p.src)
	if err != nil {
		return outcome{}, err
	}
	if err := draftOffers(&out, offerRange{tip: p.tip, lower: p.lower, own: dpath, reads: dpath}, len(p.guided) > 0); err != nil {
		return outcome{}, err
	}
	out.row("offer", "step", "available")
	out.row("offer", "whole", "available")
	if p.prev != "" {
		origin := "local"
		if !p.localMode {
			origin = "remote"
		}
		out.row("delta", p.src, p.prev, origin)
	}
	pack, err := p.rangeCommit(true)
	if err != nil {
		return outcome{}, err
	}
	token := newToken(p.format)
	ref := "refs/worktree/review-start/pending/" + token
	if _, err := gitW(nil, "update-ref", ref, pack); err != nil {
		return outcome{wrote: true}, err
	}
	out.row("start-prepared", token)
	return outcome{stderr: p.stderr, stdout: out.Bytes()}, nil
}

// rangeCommit es start_range_commit. withDraft agrega la identidad del
// borrador y el id de ancestros, como --prepare: la identidad del rango lleva
// el selector de --from y la del borrador no. La apertura no los lleva y su
// identidad tampoco lleva el selector. Sin shallow ni reemplazos el ancestro
// es el de un repo normal.
func (p *startPlan) rangeCommit(withDraft bool) (string, error) {
	identity := p.rangeID("")
	if withDraft {
		identity = p.rangeID(p.args.from)
	}
	parts := []string{identity, p.baseLabel, p.tip, dash(p.baseOID), dash(p.prev), dash(p.pinnedFrom)}
	if withDraft {
		ancestry, err := ancestryID(p.format)
		if err != nil {
			return "", err
		}
		parts = append(parts, p.rangeID(""), ancestry)
	}
	message := strings.Join(parts, " ") + "\n\nbase=" + p.baseName + "."
	tree, err := gitIn("", "mktree")
	if err != nil {
		return "", unsupported{"could not record the review range"}
	}
	args := []string{"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost", "-c", "commit.gpgSign=false", "commit-tree", tree}
	for _, parent := range p.parents() {
		args = append(args, "-p", parent)
	}
	args = append(args, "-m", message)
	pack, err := gitW([]string{"GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE="}, args...)
	if err != nil {
		return "", unsupported{"could not record the review range"}
	}
	return pack, nil
}

// rangeID es start_range_identity. from va vacío: la línea en blanco cuenta.
func (p *startPlan) rangeID(from string) string {
	payload := strings.Join([]string{p.remote, p.src, p.baseName, from, p.modeFlags}, "\n") + "\n"
	return blobID(p.format, []byte(payload))
}

func (p *startPlan) parents() []string {
	var out []string
	seen := map[string]bool{}
	for _, parent := range []string{p.tip, p.baseOID, p.prev, p.pinnedFrom} {
		if parent == "" || seen[parent] {
			continue
		}
		if parent == p.prev {
			if ok, err := commitExists(parent); err != nil || !ok {
				continue
			}
		}
		seen[parent] = true
		out = append(out, parent)
	}
	return out
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func oidIs(rev, oid string) bool {
	out, code, err := git("rev-parse", "--verify", "--quiet", rev)
	return err == nil && code == 0 && strings.TrimRight(string(out), "\n") == oid
}

func (p *startPlan) keyCount(paths []string) int {
	n := 0
	for _, path := range paths {
		if p.key[path] {
			n++
		}
	}
	return n
}

func (p *startPlan) writeOpen() (outcome, error) {
	if err := p.pinSession(); err != nil {
		return outcome{}, err
	}
	if wrote, err := p.attach(); err != nil {
		return outcome{wrote: wrote}, err
	}
	kvs := [][2]string{
		{"reviewsource", p.src},
		{"reviewbase", p.baseName},
	}
	// Sin baseref el shell no escribe reviewbasecommit.
	if p.baseOID != "" {
		kvs = append(kvs, [2]string{"reviewbasecommit", p.baseOID})
	}
	if p.pinnedFrom != "" {
		kvs = append(kvs, [2]string{"reviewrangefrom", p.pinnedFrom})
	}
	kvs = append(kvs, [2]string{"reviewtip", p.tip}, [2]string{"reviewdraft", p.src})
	if p.restricted {
		kvs = append(kvs, [2]string{"reviewworkspacehistory", "restricted"})
	}
	if p.prev != "" {
		kvs = append(kvs, [2]string{"reviewprevreviewed", p.prev})
	}
	if p.localMode {
		kvs = append(kvs, [2]string{"reviewlocal", "1"})
	}
	switch {
	case p.args.step:
		kvs = append(kvs,
			[2]string{"reviewstart", p.bound},
			[2]string{"reviewmode", "step"},
			[2]string{"reviewcount", fmt.Sprint(len(p.commits))},
			[2]string{"reviewstep", "tip"},
			[2]string{"reviewreadstep", "1"})
	case len(p.order) > 0:
		kvs = append(kvs,
			[2]string{"reviewmode", "walk"},
			[2]string{"reviewwalkstep", "1"},
			[2]string{"reviewwalkcount", fmt.Sprint(len(p.order))},
			[2]string{"reviewwalkbase", p.lower})
		if p.args.keys {
			kvs = append(kvs, [2]string{"reviewwalkkeys", "1"})
		}
		if p.fromDraft {
			kvs = append(kvs, [2]string{"reviewwalkfromdraft", "1"})
		}
	}
	res := outcome{wrote: true, stderr: append([]byte(nil), p.stderr...)}
	if err := p.configure(kvs); err != nil {
		return res, err
	}
	// Where --delta starts next time.
	if _, err := gitW(nil, "update-ref", p.deltaRef, p.tip); err != nil {
		return res, err
	}
	if _, err := gitW(nil, "config", p.marker, p.tip); err != nil {
		return res, err
	}
	res.stderr = append(res.stderr, p.openComments()...)
	human, stat, tail := p.human()
	if stat == "" {
		res.stdout = human
	} else {
		res.lead, res.statSHA, res.stdout = human, stat, []byte(tail)
	}
	return res, nil
}

// pinSession keeps the commits of a range that came from a remote, or whose
// limits were given, for as long as the review exists.
func (p *startPlan) pinSession() error {
	if !p.managed && !p.saved && p.args.offline && p.pinnedFrom == "" && !p.args.baseSet {
		return nil
	}
	oid, err := p.rangeCommit(false)
	if err != nil {
		return err
	}
	return p.pin("refs/worktree/review-start/session-key/"+blobID(p.format, []byte(p.src)), oid)
}

func (p *startPlan) human() (lead []byte, stat, tail string) {
	rb := "review/" + p.src
	rangeDesc := p.rangeDesc
	wtdesc := p.src + " has a walkthrough"
	if p.fromDraft {
		wtdesc = "you have a walkthrough draft for " + p.src
	}
	var b strings.Builder
	switch {
	case p.args.step:
		if !p.args.noWalk && p.content != "" {
			fmt.Fprintf(&b, "note: %s; --step ignores it and reviews commit by commit\n", wtdesc)
		}
		fmt.Fprintf(&b, "%s ready (%s) — walking %d commit(s) one at a time\n", rb, rangeDesc, len(p.commits))
		return []byte(b.String()), p.commits[0], p.commitHeader(p.commits[0], len(p.commits))
	case p.args.keys:
		plural := "s"
		if len(p.order) == 1 {
			plural = ""
		}
		fmt.Fprintf(&b, "%s ready (%s) — walkthrough keys-only: %d key%s; read, edit, then run git review next\n", rb, rangeDesc, len(p.order), plural)
		p.writeWalk(&b)
		return []byte(b.String()), "", ""
	case len(p.order) > 0:
		guided := len(p.guided)
		if guided < len(p.order) {
			fmt.Fprintf(&b, "note: file(s) in range not in the walkthrough are added to the end of the reading order: %s\n", spaced(p.order[guided:]))
		}
		suffix := ""
		if n := p.keyCount(p.order); n > 0 {
			suffix = fmt.Sprintf(" (%d key)", n)
		}
		noun := "entries"
		if len(p.order) == 1 {
			noun = "entry"
		}
		fmt.Fprintf(&b, "%s ready (%s) — walkthrough: %d %s%s; read, edit, then run git review next\n",
			rb, rangeDesc, len(p.order), noun, suffix)
		p.writeWalk(&b)
		return []byte(b.String()), "", ""
	default:
		// La nota de un walkthrough que no aplica sale antes de abrir la
		// review; la de "no hay walkthrough" sale después de la línea ready.
		if p.content != "" && !p.args.noWalk && len(p.guided) == 0 {
			fmt.Fprintf(&b, "note: %s, but none of its entries apply to this review range; reviewing the whole diff: %s\n", wtdesc, spaced(p.paths))
			if p.advice && !p.hasDraftFile {
				fmt.Fprintf(&b, "note: to read it in an order of your own instead: %s (nothing gets committed)\n", p.draftCommand())
			}
		}
		fmt.Fprintf(&b, "%s ready (%s) — the staged diff is the PR; edit, then run git review finish\n", rb, rangeDesc)
		if p.advice && !p.args.noWalk && p.content == "" {
			if p.hasDraftFile {
				fmt.Fprintf(&b, "note: your walkthrough draft for %s is empty, so it gave this review no reading order. Fill it in, or write it again with '%s --force' (nothing gets committed)\n", p.src, p.draftCommand())
			} else {
				fmt.Fprintf(&b, "note: %s has no walkthrough. To read it in an order of your own: %s (nothing gets committed)\n", p.src, p.draftCommand())
			}
		}
		return []byte(b.String()), "", ""
	}
}

// writeWalk prints the author's heads-up, once, and the first entry.
func (p *startPlan) writeWalk(b *strings.Builder) {
	if head := walkPreamble(p.content); head != "" {
		fmt.Fprintf(b, "----\n%s\n", head)
	}
	w := &walkState{content: p.content, paths: p.order, key: p.key, annotated: p.annotated, step: 1}
	b.WriteString(showWalkEntry(w))
}

func (p *startPlan) commitHeader(sha string, total int) string {
	short, _, err := gitOut("rev-parse", "--short", sha)
	if err != nil {
		short = sha
	}
	author, _, _ := gitOut("show", "-s", "--format=%an <%ae>", sha)
	body, _, _ := gitOut("show", "-s", "--format=%s%n%n%b", sha)
	return fmt.Sprintf("----\n[%d/%d] %s\n%s\n\n%s\n----\nEdit and test the full PR in this checkout. Use git review next to read the next commit.\n",
		1, total, short, author, body)
}

// spaced es `printf | tr '\n' ' '`: un espacio también después del último.
func spaced(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return strings.Join(paths, " ") + " "
}

// walkPreamble es walk_preamble: el texto previo a la primera entrada, sin
// comentarios HTML ni encabezados "# ".
func walkPreamble(content string) string {
	var buf []string
	prose, skip := false, false
	for _, line := range docLines(content) {
		if rest, ok := strings.CutPrefix(line, "## "); ok {
			if numberedHeader.MatchString(rest) || strings.HasPrefix(rest, "?. ") {
				break
			}
		}
		if skip {
			if strings.Contains(line, "-->") {
				skip = false
			}
			continue
		}
		if strings.Contains(line, "<!--") {
			if !strings.Contains(line, "-->") {
				skip = true
			}
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}
		buf = append(buf, line)
		if !strings.HasPrefix(line, "#") && strings.Trim(line, " \t") != "" {
			prose = true
		}
	}
	if !prose {
		return ""
	}
	s, e := 0, len(buf)-1
	for s <= e && strings.Trim(buf[s], " \t") == "" {
		s++
	}
	for e >= s && strings.Trim(buf[e], " \t") == "" {
		e--
	}
	return strings.Join(buf[s:e+1], "\n")
}

func gitOut(args ...string) (string, int, error) {
	out, code, err := git(args...)
	return strings.TrimRight(string(out), "\n"), code, err
}

func gitIn(stdin string, args ...string) (string, error) {
	cmd := gitCmd(args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}
