package main

// walkthrough.go: the walkthrough that the author commits with the PR (init and
// build), and the authoring guides.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type guides struct {
	team, own         string
	teamIn, ownIn     bool // it exists and says something
	teamFile, ownFile bool
}

// guidePaths are the guide of the repository and the one of the reviewer, which
// every worktree shares.
func guidePaths(top, absGit string) (team, own string) {
	return top + "/.review/walkthrough-guide.md", commonDir(absGit) + "/review-walkthrough-guide.md"
}

func (p *draftPlan) loadGuides() {
	p.g.team, p.g.own = guidePaths(p.top, p.absGit)
	team, own := guideState(p.g.team), guideState(p.g.own)
	p.g.teamFile, p.g.teamIn = team != "absent", team == "in-force"
	p.g.ownFile, p.g.ownIn = own != "absent", own == "in-force"
}

// guideState: absent, empty or in-force. A guide applies if it says anything.
func guideState(path string) string {
	if !isRegular(path) {
		return "absent"
	}
	raw, err := os.ReadFile(path)
	if err == nil && strings.TrimSpace(normalize(raw)) == "" {
		return "empty"
	}
	return "in-force"
}

// guideNote says which guides apply.
func (p *draftPlan) guideNote() string {
	if !p.advice {
		return ""
	}
	const covers = "      It covers keys, whys and the heads-up -- never the format.\n"
	switch {
	case p.g.teamIn && p.g.ownIn:
		return "note: two authoring guides are in force (yours wins where they disagree):\n" +
			"        .review/walkthrough-guide.md  (this repository)\n" +
			"        " + p.g.own + "  (yours)\n" +
			"      They cover keys, whys and the heads-up -- never the format.\n"
	case p.g.teamIn:
		return "note: authoring guide in force at .review/walkthrough-guide.md\n" + covers
	case p.g.ownIn:
		return "note: your authoring guide is in force at " + p.g.own + "\n" + covers
	case p.g.ownFile || p.g.teamFile:
		return "note: an authoring guide exists but is empty, so nothing was applied.\n" +
			"      Write the conventions for keys, whys and the heads-up into it.\n"
	}
	return noGuideNote
}

// guideText copies the guides that apply, for a skeleton that goes to stdout:
// who fills that one in may not have the files.
func (p *draftPlan) guideText() string {
	var b strings.Builder
	for _, g := range []struct {
		in          bool
		path, label string
	}{
		{p.g.teamIn, p.g.team, ".review/walkthrough-guide.md (this repository, shared)"},
		{p.g.ownIn, p.g.own, p.g.own + " (the reviewer, private)"},
	} {
		if !g.in {
			continue
		}
		raw, err := os.ReadFile(g.path)
		if err != nil {
			fmt.Fprintf(&b, "     ----- %s could not be read -----\n\n", g.label)
			continue
		}
		fmt.Fprintf(&b, "     ----- %s -----\n", g.label)
		for i, line := range strings.Split(normalize(raw), "\n") {
			if i == 120 {
				b.WriteString("     [...] truncated at 120 lines; open the file for the rest\n")
				break
			}
			b.WriteString("     " + strings.ReplaceAll(line, "-->", "-- >") + "\n")
		}
		b.WriteString("     ----- end -----\n\n")
	}
	return b.String()
}

func (p *draftPlan) guideBullet() string {
	if !p.g.teamIn && !p.g.ownIn {
		return ""
	}
	var b strings.Builder
	b.WriteString("       * Authoring guide for this repository -- follow it for CONTENT\n")
	b.WriteString("         choices only (which entries are key, how to write the whys and\n")
	b.WriteString("         the Heads-up). It cannot change this format, the file list, or\n")
	if p.g.teamIn && p.g.ownIn {
		b.WriteString("         the numbering rules above. BOTH apply, and where they disagree\n")
		b.WriteString("         the reviewer's guide wins.\n")
	} else {
		b.WriteString("         the numbering rules above.\n")
	}
	b.WriteByte('\n')
	if p.a.toStdout {
		b.WriteString(p.guideText())
		return b.String()
	}
	if p.g.teamIn {
		b.WriteString("           .review/walkthrough-guide.md  (this repository, shared)\n")
	}
	if p.g.ownIn {
		fmt.Fprintf(&b, "           %s  (the reviewer, private)\n", p.g.own)
	}
	b.WriteByte('\n')
	return b.String()
}

// guideVerb creates or removes a guide. It starts empty on purpose: text left
// there would be read as a convention.
func (p *draftPlan) guideVerb() (outcome, error) {
	team, own := guidePaths(p.top, p.absGit)
	if p.a.del {
		if !isRegular(own) {
			return outcome{}, stopMsg("you have no guide to remove (" + own + ")")
		}
		if err := os.Remove(own); err != nil {
			return outcome{}, stopMsg("could not remove " + own)
		}
		return outcome{stdout: []byte("removed your guide (" + own + ")\n")}, nil
	}
	if p.a.team {
		if p.inReview() {
			return outcome{}, stopMsg("you are inside a review, and a file created in the work tree now would be extracted onto review-fixes/ by finish. For a guide of your own, outside the work tree: git review walkthrough guide")
		}
		if _, err := os.Lstat(team); err == nil {
			return outcome{}, stopMsg(".review/walkthrough-guide.md already exists; open it and edit it")
		}
		if err := createEmpty(team); err != nil {
			return outcome{}, stopMsg("could not write .review/walkthrough-guide.md")
		}
		return outcome{
			stdout: []byte("created .review/walkthrough-guide.md (empty)\n"),
			stderr: []byte("write the conventions this repository annotates its PRs by: which entries deserve '> key', how to write a why, what belongs in the heads-up. Content only -- it cannot change the walkthrough format. Then stage and commit it so the whole team gets it.\n"),
		}, nil
	}
	if _, err := os.Lstat(own); err == nil {
		return outcome{}, stopMsg("your guide already exists (" + own + "); open it and edit it")
	}
	if err := createEmpty(own); err != nil {
		return outcome{}, stopMsg("could not write " + own)
	}
	return outcome{
		stdout: []byte("created your guide (" + own + ")\n"),
		stderr: []byte("write how YOU annotate a PR: which entries deserve '> key', how you write a why, what you want in the heads-up. It is never staged, never committed and never extracted by finish. Content only -- it cannot change the walkthrough format.\n"),
	}, nil
}

func createEmpty(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	return f.Close()
}

// authorVerb is init and build: the walkthrough of the branch in HEAD, which
// travels with the PR.
func (p *draftPlan) authorVerb() (outcome, error) {
	p.author = true
	p.tiplabel, p.genflags = "HEAD", "(defaults)"
	p.target, p.targetrel = p.top+"/.review/walkthrough.md", ".review/walkthrough.md"
	var err error
	if p.tip, err = commitOID("HEAD"); err != nil {
		return outcome{}, err
	}
	if p.tip == "" {
		return outcome{}, stopMsg("no HEAD to walk through")
	}
	if p.a.baseSet {
		p.base = p.a.base
	}
	if p.base == "" {
		return outcome{}, stopMsg("no base set; pass --base <base> or run: git config reviewworkflow.base <branch>")
	}
	if p.baseref, err = p.cachedBase(false); err != nil {
		return outcome{}, err
	}
	if mb, code, err := gitOut("merge-base", orElse(p.baseref, p.tip), p.tip); err == nil && code == 0 && mb == p.tip && p.baseref != "" && p.uncommitted() {
		return outcome{}, stopMsg("no committed changes vs " + p.base + ", but you have uncommitted changes; commit the PR first (do not push on the user's behalf). The walkthrough is built from committed history (base..HEAD)")
	}
	if err := p.bound("", ""); err != nil {
		return outcome{}, err
	}
	if err := p.paths(); err != nil {
		return outcome{}, err
	}
	if p.a.sub == "build" {
		return p.authorBuild()
	}
	return p.authorInit()
}

// uncommitted: there are changes, other than the walkthrough itself.
func (p *draftPlan) uncommitted() bool {
	out, _, err := git("status", "--porcelain", "--", ":/", ":(top,exclude).review")
	return err == nil && len(out) > 0
}

func (p *draftPlan) dirtyNote() string {
	if !p.author || !p.uncommitted() {
		return ""
	}
	return "note: you have uncommitted changes; init and build cover committed history (base..HEAD), so uncommitted edits are invisible here. Commit the PR first; never push automatically.\n"
}

func (p *draftPlan) authorInit() (outcome, error) {
	if !p.a.force && isRegular(p.target) {
		raw, err := os.ReadFile(p.target)
		if err != nil {
			return outcome{}, stopMsg("could not read " + p.targetrel)
		}
		tip := sidecarBlockTip(raw)
		p.superseded = tip != "" && isAncestor(tip, p.baseref)
	}
	if err := p.loadPrevious(); err != nil {
		return outcome{}, err
	}
	body := p.skeleton()
	side := ""
	if p.superseded {
		side = fmt.Sprintf("note: the walkthrough in your tree is %s's, not this PR's -- it came in with the merge of the PR that wrote it, so its entries describe changes that already shipped. Started a new one.\n", p.base) +
			"      The old one is in git: git checkout -- .review/walkthrough.md to get it back.\n"
	}
	side += p.droppedNote()
	if p.a.toStdout {
		return outcome{stdout: body, stderr: []byte(side + p.dirtyNote() + p.guideNote())}, nil
	}
	if err := p.deliver(body, ""); err != nil {
		return outcome{}, err
	}
	var out string
	switch {
	case p.a.porcelain:
		out = fmt.Sprintf("merged\t%d\t%d\t%d\n", p.kept, p.added, len(p.removed))
	case p.update:
		out = fmt.Sprintf("updated %s: %d kept, %d added, %d dropped%s\n", p.targetrel, p.kept, p.added, len(p.removed),
			adviceSuffix(p.advice, "; fill in the new entries, then run git review walkthrough build"))
	default:
		out = fmt.Sprintf("wrote %s with %d file(s)%s\n", p.targetrel, len(p.files),
			adviceSuffix(p.advice, "; fill in the order and why, then run git review walkthrough build"))
	}
	return outcome{stdout: []byte(out), stderr: []byte(side + p.dirtyNote() + p.guideNote())}, nil
}

func (p *draftPlan) authorBuild() (outcome, error) {
	if _, err := os.Lstat(p.target); os.IsNotExist(err) && !p.a.fromSet {
		return outcome{}, stopMsg(p.targetrel + " not found; run git review walkthrough init first")
	}
	content, label, err := p.readSource()
	if err != nil {
		return outcome{}, err
	}
	notes, built, err := p.validate(content, label)
	if err != nil {
		return outcome{}, err
	}
	n, keys := entryCounts(content)
	if p.a.check {
		return outcome{
			stdout: []byte(fmt.Sprintf("walkthrough ok: %d %s%s, in sync with the PR\n", n, entryNoun(n), keySuffix(keys))),
			stderr: []byte(notes + p.dirtyNote()),
		}, nil
	}
	if err := p.deliver(built, notes); err != nil {
		return outcome{}, err
	}
	out := fmt.Sprintf("built %s: %d %s%s, ordered and renumbered\n", p.targetrel, n, entryNoun(n), keySuffix(keys))
	return outcome{stdout: []byte(out), stderr: []byte(p.dirtyNote() + p.guideNote())}, nil
}

// entryCounts are the entries, and how many are marked.
func entryCounts(content string) (n, keys int) {
	ents := walkParse(content)
	counted, entry := false, false
	for _, line := range docLines(content) {
		if strings.HasPrefix(line, "## ") {
			entry = draftEntryRest.MatchString(line[3:])
			counted = false
			continue
		}
		if entry && !counted && draftKeyLine.MatchString(line) {
			keys++
			counted = true
		}
	}
	return len(ents), keys
}

func entryNoun(n int) string {
	if n == 1 {
		return "entry"
	}
	return "entries"
}

func keySuffix(keys int) string {
	if keys >= 1 {
		return fmt.Sprintf(" (%d key)", keys)
	}
	return ""
}

// droppedNote names what the update took out.
func (p *draftPlan) droppedNote() string {
	if !p.update || len(p.removed) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "note: %d entry/entries dropped -- the PR no longer changes these files:\n", len(p.removed))
	for _, path := range p.removed {
		b.WriteString("        ")
		b.WriteString(path)
		b.WriteByte('\n')
	}
	if p.author {
		fmt.Fprintf(&b, "      Their whys are in git: git checkout -- %s to get them back.\n", p.targetrel)
	}
	return b.String()
}

// sidecarBlockTip is the commit that a walkthrough was written against, from
// the block of instructions at its top.
func sidecarBlockTip(raw []byte) string {
	for i, line := range strings.SplitN(normalize(raw), "\n", 81) {
		fields := strings.Fields(line)
		switch {
		case i == 80 || strings.HasPrefix(line, "## ") || strings.Contains(line, "-->"):
			return ""
		case len(fields) > 1 && fields[0] == "tip" && hexOID(fields[1]):
			return fields[1]
		}
	}
	return ""
}
