package main

// config_verb.go: `git review config`, with the ways to read a branch or a
// comparison that the clients offer, and `git review list` for people.

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type configArgs struct {
	porcelain, compare, local, offline, delta, deltasOnly, fromDraft bool
	unset                                                            string
	pos                                                              []string
}

// parseConfig devuelve el primer mensaje que daría el parser del shell.
func parseConfig(rest []string) (configArgs, string, error) {
	var a configArgs
	add := func(v string) string {
		if len(a.pos) == 2 {
			return "unexpected argument " + v
		}
		a.pos = append(a.pos, v)
		return ""
	}
	for i := 0; i < len(rest); i++ {
		v := rest[i]
		switch v {
		case "--compare":
			a.compare = true
		case "--deltas-only":
			a.deltasOnly = true
		case "--from-draft":
			a.fromDraft = true
		case "--porcelain":
			a.porcelain = true
		case "--local":
			a.local = true
		case "--offline":
			a.offline = true
		case "--delta":
			a.delta = true
		case "--unset":
			i++
			if i >= len(rest) || rest[i] == "" {
				return a, "--unset requires a key", nil
			}
			if a.unset != "" {
				return a, "--unset given more than once", nil
			}
			a.unset = rest[i]
		case "--":
			for _, p := range rest[i+1:] {
				if msg := add(p); msg != "" {
					return a, msg, nil
				}
			}
			i = len(rest)
		default:
			if strings.HasPrefix(v, "-") {
				return a, "unknown option " + v, nil
			}
			if msg := add(v); msg != "" {
				return a, msg, nil
			}
		}
	}
	return a, "", nil
}

// check son las combinaciones que el verbo rechaza, en su orden.
func (a *configArgs) check() string {
	n := len(a.pos)
	switch {
	case a.porcelain && a.unset != "":
		return "--porcelain and --unset are mutually exclusive"
	case (a.local || a.offline || a.delta) && !a.porcelain:
		return "--local, --offline and --delta require --porcelain"
	case a.local && a.offline:
		return "--local and --offline are mutually exclusive"
	case a.compare && !a.porcelain:
		return "--compare requires --porcelain"
	case a.compare && (a.local || a.offline || a.delta):
		return "--compare cannot be combined with --local, --offline or --delta"
	case a.deltasOnly && (!a.porcelain || n != 1 || a.compare || a.delta):
		return "--deltas-only requires --porcelain and one branch"
	case a.fromDraft && (!a.porcelain || n != 1 || a.compare || a.deltasOnly):
		return "--from-draft requires --porcelain and one branch"
	case a.unset != "" && n > 0:
		return "unexpected argument " + a.pos[0]
	case a.porcelain && a.compare && n < 1:
		return "--compare requires two revisions or a comparison draft"
	case a.porcelain && !a.compare && n > 1:
		return "unexpected argument " + a.pos[1]
	}
	branch := ""
	if a.porcelain && n > 0 {
		branch = a.pos[0]
	}
	switch {
	case a.delta && branch == "":
		return "--delta requires a branch with --porcelain"
	case (a.local || a.offline) && branch == "":
		return "--local and --offline require a branch with --porcelain"
	}
	return ""
}

func configVerb(rest []string) (outcome, error) {
	a, msg, err := parseConfig(rest)
	if err != nil {
		return outcome{}, err
	}
	if msg == "" {
		msg = a.check()
	}
	if msg != "" {
		return outcome{}, stopMsg(msg)
	}
	_, code, err := git("rev-parse", "--git-dir")
	if err != nil || code != 0 {
		return outcome{}, stopMsg("not a git repository")
	}
	if a.porcelain {
		return configReport(a)
	}
	if a.unset == "" && len(a.pos) == 0 {
		return configAll()
	}
	key := a.unset
	if key == "" {
		key = a.pos[0]
	}
	if key != "base" && key != "remote" {
		return outcome{}, stopMsg("unknown key " + key)
	}
	gkey := "reviewworkflow." + key
	switch {
	case a.unset != "":
		// Idempotente, y sin stderr: el shell descarta las dos cosas.
		if _, _, err := git("config", "--unset", gkey); err != nil {
			return outcome{}, stopMsg("could not change the configuration")
		}
		return outcome{}, nil
	case len(a.pos) == 2:
		cmd := gitCmd("config", gkey, a.pos[1])
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return outcome{}, stopMsg("could not set " + key)
		}
		return outcome{}, nil
	}
	val, set, err := configValue(gkey)
	if err != nil {
		return outcome{}, err
	}
	if !set && key == "remote" {
		val = "origin"
	}
	if val == "" {
		return outcome{}, nil
	}
	return outcome{stdout: []byte(val + "\n")}, nil
}

func configValue(key string) (val string, set bool, err error) {
	val, code, warning, err := gitTrim("config", key)
	_, _ = os.Stderr.Write(warning)
	if err != nil || code != 0 && code != 1 {
		return "", false, stopMsg("could not read the configuration")
	}
	return val, code == 0, nil
}

func configAll() (outcome, error) {
	base, _, err := configValue("reviewworkflow.base")
	if err != nil {
		return outcome{}, err
	}
	remote, set, err := configValue("reviewworkflow.remote")
	if err != nil {
		return outcome{}, err
	}
	if !set {
		remote = "origin"
	}
	out := ""
	if base != "" {
		out = fmt.Sprintf("%-6s  %s\n", "base", base)
	}
	return outcome{stdout: []byte(out + fmt.Sprintf("%-6s  %s\n", "remote", remote))}, nil
}

// configReport es review_config_report. Un rechazo conserva las filas que ya
// había impreso.
func configReport(a configArgs) (outcome, error) {
	branch := ""
	if len(a.pos) > 0 {
		branch = a.pos[0]
	}
	pn, err := loadPanel()
	if err != nil {
		return outcome{}, err
	}
	p := &draftPlan{gitdir: pn.store, absGit: pn.absGit, top: pn.top, format: pn.format, remote: pn.remote, base: pn.base, branch: branch}
	if a.compare {
		if len(a.pos) == 2 {
			err = p.compareResolve(a.pos[0], a.pos[1])
		} else {
			err = p.compareLoadDraft(a.pos[0])
		}
		if err != nil {
			return stopped(nil, err)
		}
	}
	report, err := pn.configBody()
	if err != nil {
		return outcome{}, err
	}
	switch {
	case a.compare:
		err = p.compareOffers(report)
	case branch != "":
		err = p.branchOffers(report, a)
	}
	if err != nil {
		return stopped(report, err)
	}
	return outcome{stdout: report.Bytes()}, nil
}

// stopped: un rechazo con el texto del shell, o el motivo del fallback.
func stopped(report *porcelain, err error) (outcome, error) {
	var res outcome
	var stop stopMsg
	if report != nil && errors.As(err, &stop) {
		res.stdout = report.Bytes()
	}
	return res, err
}

// branchOffers are the last review points of a branch, and the ways to read it.
func (p *draftPlan) branchOffers(out *porcelain, a configArgs) error {
	marks := map[string]string{}
	for _, origin := range []struct{ name, section string }{{"remote", "reviewworkflow"}, {"local", "reviewworkflowlocal"}} {
		tip, _, err := configValue(origin.section + "." + p.branch + ".reviewed")
		if err != nil {
			return err
		}
		marks[origin.name] = tip
		if tip != "" {
			out.row("delta", p.branch, tip, origin.name)
		}
	}
	if a.deltasOnly {
		return nil
	}
	p.a = draftArgs{local: a.local, offline: a.offline, delta: a.delta}
	label := p.remote + "/" + p.branch
	p.srcref, p.previous = "refs/remotes/"+label, marks["remote"]
	if p.local() {
		label = p.branch
		p.srcref, p.previous = "refs/heads/"+label, marks["local"]
	}
	fixed := savedRange{}
	if a.fromDraft {
		ref, err := findDraftRef(p.format, p.branch)
		if err != nil {
			return err
		}
		if ref != "" {
			if err := p.useSaved(ref); err != nil {
				return err
			}
			fixed = *p.fixed
		}
		out.row("start-draft-range", flag(ref != ""))
	}
	var err error
	if p.tip, err = commitOID(p.srcref); err != nil {
		return err
	}
	if p.tip == "" {
		return stopMsg(label + " not found")
	}
	if p.baseref = fixed.base; p.fixed == nil {
		if p.baseref, err = p.cachedBase(a.offline); err != nil {
			return err
		}
	}
	if a.delta && p.fixed != nil && p.previous != fixed.previous {
		return stopMsg("last review point changed; prepare the review again")
	}
	r := branchRange{tip: p.tip, base: p.baseref, cutoff: fixed.from, delta: a.delta, previous: p.previous,
		name: p.branch, baseName: p.base, rewritten: "run a full review instead"}
	why, err := r.resolve()
	if err != nil {
		return err
	}
	if why != "" {
		if a.delta {
			return stopMsg(why)
		}
		return nil // without a base there is nothing to offer yet
	}
	path, err := draftFile(p.gitdir+"/review-walkthrough", p.branch)
	if err != nil {
		return err
	}
	return rangeOffers(out, offerRange{tip: p.tip, lower: r.lower, reads: path, own: path})
}

func (p *draftPlan) compareOffers(out *porcelain) error {
	if err := p.compareUseDraft(); err != nil {
		return err
	}
	own, err := draftFile(p.gitdir+"/review-walkthrough", p.compareID())
	if err != nil {
		return err
	}
	reads := own
	if p.seed != "" {
		reads = p.seed
	}
	return rangeOffers(out, offerRange{tip: p.bcommit, lower: p.acommit, reads: reads, own: own, compare: true})
}

// offerRange: el rango ya resuelto, el borrador que rige como walkthrough
// (reads) y el que las filas draft-* ofrecen continuar (own). En una
// comparación sin borrador propio, reads es el de la rama de b.
type offerRange struct {
	tip, lower, reads, own string
	compare                bool
}

// rangeOffers es emit_range_reading_offers.
func rangeOffers(out *porcelain, o offerRange) error {
	fromDraft, content, err := draftBody(o.reads)
	if err != nil {
		return err
	}
	if !fromDraft {
		blob, code, err := git("show", o.tip+":.review/walkthrough.md")
		if err != nil {
			return err
		}
		if code == 0 {
			content = normalize(blob)
		}
	}
	paths, _ := rangePaths(o.lower, o.tip)
	outside := false
	for _, path := range paths {
		if !strings.HasPrefix(path, ".review/") {
			outside = true
		}
	}
	walk := false
	if strings.TrimRight(content, "\n") != "" {
		guided := walkSequence(content, paths)
		walk = len(guided) > 0
		if walk {
			out.row("offer", "walk", "recommended")
			key, _ := entryFlags(content)
			for _, path := range guided {
				if key[path] {
					out.row("offer", "keys", "available")
					break
				}
			}
		}
	}
	if !o.compare || outside {
		if err := draftOffers(out, o, walk); err != nil {
			return err
		}
	}
	step := !o.compare
	if o.compare {
		first, code, err := gitOut("rev-list", "-1", "--first-parent", "--no-merges", o.lower+".."+o.tip)
		if err != nil || code != 0 {
			return stopMsg("could not list the commits of the comparison")
		}
		step = first != ""
	}
	if step {
		out.row("offer", "step", "available")
	}
	out.row("offer", "whole", "available")
	return nil
}

func draftOffers(out *porcelain, o offerRange, walk bool) error {
	if isRegular(o.own) {
		raw, filled, err := draftFilled(o.own)
		if err != nil {
			return err
		}
		dtip := sidecarBlockTip(raw)
		stale := dtip != "" && dtip != o.tip
		if !stale && o.compare {
			stale = true
			for _, line := range docLines(normalize(raw)) {
				if line == "     compare-base "+o.lower {
					stale = false
					break
				}
			}
		}
		if stale {
			out.row("offer", "draft-update", "available")
		} else if !walk || !filled {
			out.row("offer", "draft-resume", "available")
		}
		return nil
	}
	if !walk {
		out.row("offer", "draft", "available")
		return nil
	}
	// compare_has_unfinished_fallback
	if o.compare && o.reads != o.own && isRegular(o.reads) {
		_, filled, err := draftFilled(o.reads)
		if err != nil {
			return err
		}
		if !filled {
			out.row("offer", "draft", "available")
		}
	}
	return nil
}

func draftFilled(path string) (raw []byte, filled bool, err error) {
	if raw, err = os.ReadFile(path); err != nil {
		return nil, false, stopMsg("could not read the walkthrough draft " + path)
	}
	pr := readDraftInfo(raw)
	return raw, pr.tot > 0 && pr.ann >= pr.tot, nil
}

func listHuman() (outcome, error) {
	pn, err := loadPanel()
	if err != nil {
		return outcome{}, err
	}
	active, saved, fixes := pn.reviewBranches()
	if len(active)+len(saved)+len(fixes) == 0 {
		return outcome{stdout: []byte("no reviews in progress\n")}, nil
	}
	merged, err := pn.mergedFixes(fixes)
	if err != nil {
		return outcome{}, err
	}
	var b strings.Builder
	for _, r := range active {
		if err := pn.describeHuman(&b, r.name, ""); err != nil {
			return outcome{}, err
		}
	}
	for _, r := range saved {
		if err := pn.describeHuman(&b, r.name, "saved  "); err != nil {
			return outcome{}, err
		}
	}
	notes := map[string]string{
		"empty":    "nothing committed on it",
		"merged":   "already in the base",
		"unmerged": "has commits the base does not have",
		"unknown":  "no base set, cannot tell",
	}
	for _, f := range fixes {
		fmt.Fprintf(&b, "%s %s  fixes  (%s)\n", pn.marker(f.name), f.name, notes[pn.fixesState(f, merged)])
	}
	if len(fixes) > 0 {
		b.WriteString("drop one with: git review clean --fixes-only <branch>\n")
	}
	return outcome{stdout: []byte(b.String())}, nil
}

func (pn *panel) marker(branch string) string {
	if branch == pn.cur {
		return "*"
	}
	return " "
}

func (pn *panel) describeHuman(b *strings.Builder, branch, prefix string) error {
	at := "branch." + branch + "."
	if pn.cfg.get(at+"reviewsource") == "" {
		how := "switch away, then: git branch -D " + branch
		if name, ok := strings.CutPrefix(branch, "review-saved/"); ok {
			how = "discard with: git review forget --saved " + name
		}
		fmt.Fprintf(b, "%s %s  %s(no metadata — %s)\n", pn.marker(branch), branch, prefix, how)
		return nil
	}
	tip := pn.cfg.get(at + "reviewtip")
	if hexOID(tip) {
		if short, code, err := gitOut("rev-parse", "--short", tip); err == nil && code == 0 {
			tip = short
		}
	}
	draft := ""
	has, err := rowHasDraft(pn.cfg, pn.store, branch)
	if err != nil {
		return err
	}
	if has {
		draft = " (draft)"
	}
	field := func(names ...string) string {
		for _, name := range names {
			if v, ok := pn.cfg.lookup(at + name); ok {
				return v
			}
		}
		return "?"
	}
	layout := "whole" + draft
	switch pn.cfg.get(at + "reviewmode") {
	case "step":
		layout = "step" + draft + " [" + field("reviewreadstep", "reviewstep") + "/" + field("reviewcount") + "]"
	case "walk":
		layout = "walk" + draft + " [" + field("reviewwalkstep") + "/" + field("reviewwalkcount") + "]"
	}
	fmt.Fprintf(b, "%s %s  %s%s  tip %s\n", pn.marker(branch), branch, prefix, layout, tip)
	return nil
}
