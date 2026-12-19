package main

// walkthrough.go: `walkthrough init`, `walkthrough build` (el
// .review/walkthrough.md del autor, sobre la rama en la que está), `walkthrough
// guide` y las guías de redacción que init, draft y build nombran.
//
// init y build comparten con draft el rango, el esqueleto, la reconciliación,
// la validación y la reescritura (draft.go). Lo propio del autor: la punta es
// HEAD, la base admite --base y se resuelve como en el verbo (la copia del
// remoto, la rama local y después cualquier commit), el destino está en el
// árbol de trabajo, no hay refs de borrador, init reconoce el walkthrough de
// un PR ya integrado (superseded) y las dos avisan de cambios sin commitear
// (warn_dirty).

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"unicode/utf8"
)

type guides struct {
	team, own         string
	teamIn, ownIn     bool
	teamFile, ownFile bool
	// inline es la viñeta de --stdout con el contenido de las guías.
	inline string
}

// guidePaths es guide_paths_init: la del equipo en el árbol y la propia en
// el gitdir común (el sufijo /worktrees/<id> más corto se quita).
func guidePaths(top, absGit string) (team, own string) {
	common := absGit
	if i := strings.LastIndex(common, "/worktrees/"); i >= 0 {
		common = common[:i]
	}
	return top + "/.review/walkthrough-guide.md", common + "/review-walkthrough-guide.md"
}

// loadGuides es guide_in_force de las dos guías. Una guía con bytes que el
// `case *[![:space:]]*` del shell podría leer distinto según el locale vuelve
// al shell.
func (p *draftPlan) loadGuides() error {
	if p.top == "" {
		return unsupported{"sin árbol de trabajo"}
	}
	p.g.team, p.g.own = guidePaths(p.top, p.absGit)
	for _, g := range []struct {
		path       string
		in, isFile *bool
	}{{p.g.team, &p.g.teamIn, &p.g.teamFile}, {p.g.own, &p.g.ownIn, &p.g.ownFile}} {
		if !isRegular(g.path) {
			continue
		}
		*g.isFile = true
		in, ambiguous, err := guideInForce(g.path)
		if err != nil || ambiguous {
			return unsupported{"guía de redacción ilegible o ambigua"}
		}
		*g.in = in
	}
	return nil
}

// guideNote es emit_guide_note: sólo con el consejo prendido.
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

// prepareBullet arma antes de escribir la viñeta de --stdout, que copia el
// contenido de las guías (guide_inline). Un CR, un NUL o UTF-8 inválido
// dependen del awk: vuelven al shell.
func (p *draftPlan) prepareBullet() error {
	if !p.a.toStdout {
		return nil
	}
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
		if err != nil || bytes.IndexByte(raw, 0) >= 0 || bytes.IndexByte(raw, '\r') >= 0 || !utf8.Valid(raw) {
			return unsupported{"guía de redacción con bytes no cubiertos"}
		}
		fmt.Fprintf(&b, "     ----- %s -----\n", g.label)
		text := strings.TrimSuffix(string(raw), "\n")
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			if i == 120 {
				b.WriteString("     [...] truncated at 120 lines; open the file for the rest\n")
				break
			}
			b.WriteString("     ")
			b.WriteString(strings.ReplaceAll(line, "-->", "-- >"))
			b.WriteByte('\n')
		}
		b.WriteString("     ----- end -----\n\n")
	}
	p.g.inline = b.String()
	return nil
}

// guideBullet es emit_guide_bullet: nada si ninguna guía rige.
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
		b.WriteString(p.g.inline)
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

// guideVerb es `walkthrough guide [--team] [--delete]`.
func (p *draftPlan) guideVerb() (draftResult, error) {
	if p.top == "" {
		return draftResult{}, unsupported{"sin árbol de trabajo"}
	}
	team, own := guidePaths(p.top, p.absGit)
	if p.a.del {
		if !isRegular(own) {
			return draftFail("you have no guide to remove (" + own + ")")
		}
		if err := os.Remove(own); err != nil {
			return draftResult{}, unsupported{"no se pudo borrar la guía"}
		}
		return draftResult{stdout: []byte("removed your guide (" + own + ")\n")}, nil
	}
	if p.a.team {
		if p.headInReview {
			return draftFail("you are inside a review, and a file created in the work tree now would be extracted onto review-fixes/ by finish. For a guide of your own, outside the work tree: git review walkthrough guide")
		}
		if exists, err := shellExists(team); err != nil {
			return draftResult{}, err
		} else if exists {
			return draftFail(".review/walkthrough-guide.md already exists; open it and edit it")
		}
		if err := os.MkdirAll(p.top+"/.review", 0o777); err != nil {
			return draftResult{}, unsupported{"mkdir de .review"}
		}
		if err := createEmpty(team); err != nil {
			return draftResult{}, err
		}
		return draftResult{
			stdout: []byte("created .review/walkthrough-guide.md (empty)\n"),
			stderr: []byte("write the conventions this repository annotates its PRs by: which entries deserve '> key', how to write a why, what belongs in the heads-up. Content only -- it cannot change the walkthrough format. Then stage and commit it so the whole team gets it.\n"),
		}, nil
	}
	if exists, err := shellExists(own); err != nil {
		return draftResult{}, err
	} else if exists {
		return draftFail("your guide already exists (" + own + "); open it and edit it")
	}
	if err := createEmpty(own); err != nil {
		return draftResult{}, err
	}
	return draftResult{
		stdout: []byte("created your guide (" + own + ")\n"),
		stderr: []byte("write how YOU annotate a PR: which entries deserve '> key', how you write a why, what you want in the heads-up. It is never staged, never committed and never extracted by finish. Content only -- it cannot change the walkthrough format.\n"),
	}, nil
}

// shellExists es `[ -e ]`. Un enlace roto (el shell escribiría a través de
// él) vuelve al shell.
func shellExists(path string) (bool, error) {
	if _, err := os.Stat(path); err == nil {
		return true, nil
	}
	if _, err := os.Lstat(path); err == nil {
		return false, unsupported{"enlace roto"}
	}
	return false, nil
}

// createEmpty es `: >"$path"`. Si falla no escribió nada: el shell da su
// propio error.
func createEmpty(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	if err != nil {
		return unsupported{"no se pudo crear la guía"}
	}
	if err := f.Close(); err != nil {
		return draftWrote{err}
	}
	return nil
}

// draftWrote es un error de después de escribir: no se reejecuta el verbo.
type draftWrote struct{ err error }

func (d draftWrote) Error() string { return d.err.Error() }

// authorVerb es init y build sobre .review/walkthrough.md de HEAD.
func (p *draftPlan) authorVerb() (draftResult, error) {
	p.author = true
	p.tiplabel = "HEAD"
	p.genflags = "(defaults)"
	tip, code, err := gitOut("rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		return draftResult{}, unsupported{"HEAD"}
	}
	if code != 0 || tip == "" {
		return draftFail("no HEAD to walk through")
	}
	p.tip = tip
	if p.a.baseSet {
		p.base = p.a.base
	}
	if p.base == "" {
		return draftFail("no base set; pass --base <base> or run: git config reviewworkflow.base <branch>")
	}
	if strings.HasPrefix(p.base, "-") {
		return draftResult{}, unsupported{"base con guion"}
	}
	for _, cand := range []string{"refs/remotes/" + p.remote + "/" + p.base, "refs/heads/" + p.base} {
		_, c, e := gitOut("rev-parse", "--verify", "--quiet", cand+"^{commit}")
		if e != nil {
			return draftResult{}, unsupported{"base"}
		}
		if c == 0 {
			p.baseref = cand
			break
		}
	}
	if p.baseref == "" {
		oid, c, e := gitOut("rev-parse", "--verify", "--quiet", p.base+"^{commit}")
		if e != nil {
			return draftResult{}, unsupported{"base"}
		}
		if c == 0 {
			p.baseref = oid
		}
	}
	if p.baseref == "" {
		return draftFail("base " + p.base + " not found")
	}
	mb, res, err := mergeBaseOrDie(p.baseref, p.tip, p.base)
	if err != nil || res.code != 0 {
		return res, err
	}
	if mb == p.tip {
		dirty, err := hasUncommitted()
		if err != nil {
			return draftResult{}, err
		}
		if dirty {
			return draftFail("no committed changes vs " + p.base + ", but you have uncommitted changes; commit the PR first (do not push on the user's behalf). The walkthrough is built from committed history (base..HEAD)")
		}
		return draftFail("no changes vs " + p.base + "; nothing to walk through")
	}
	// fold_lower(mb, …) no pliega: el merge-base es ancestro de sí mismo.
	p.lower = mb
	p.target = p.top + "/.review/walkthrough.md"
	p.targetrel = ".review/walkthrough.md"
	if res, err := drafted(p.paths()); err != nil || res.code != 0 {
		return res, err
	}
	kind, code, err := gitOut("cat-file", "-t", p.lower)
	if err != nil {
		return draftResult{}, unsupported{"tipo del límite"}
	}
	if code != 0 || kind == "" {
		kind = "unknown"
	}
	p.lowerKind = kind
	if p.a.sub == "build" {
		return p.authorBuild()
	}
	return p.authorInit()
}

// mergeBaseOrDie: un merge-base vacío sin mensaje de git es el die del shell;
// con mensaje, lo reproduce el shell.
func mergeBaseOrDie(a, b, base string) (string, draftResult, error) {
	cmd := gitCmd("merge-base", a, b)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var exit *exec.ExitError
	if err == nil {
		return strings.TrimRight(out.String(), "\n"), draftResult{}, nil
	}
	if errors.As(err, &exit) && exit.ExitCode() == 1 && errb.Len() == 0 && out.Len() == 0 {
		res, ferr := draftFail("could not compute merge-base with " + base)
		return "", res, ferr
	}
	return "", draftResult{}, unsupported{"merge-base"}
}

// hasUncommitted es has_uncommitted: alguna línea de `git status
// --porcelain` que no nombra .review/.
func hasUncommitted() (bool, error) {
	cmd := gitCmd("status", "--porcelain")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return false, unsupported{"status"}
		}
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if line != "" && !strings.Contains(line, ".review/") {
			return true, nil
		}
	}
	// grep -v también ve la línea final sin salto como una línea.
	return false, nil
}

const dirtyNote = "note: you have uncommitted changes; init and build cover committed history (base..HEAD), so uncommitted edits are invisible here. Commit the PR first; never push automatically.\n"

// warnDirty es warn_dirty: nunca para un borrador.
func (p *draftPlan) warnDirty() (string, error) {
	if !p.author {
		return "", nil
	}
	dirty, err := hasUncommitted()
	if err != nil || !dirty {
		return "", err
	}
	return dirtyNote, nil
}

func (p *draftPlan) authorInit() (draftResult, error) {
	if !p.a.force && isRegular(p.target) {
		raw, err := os.ReadFile(p.target)
		if err != nil {
			return draftResult{}, unsupported{"walkthrough ilegible"}
		}
		if bytes.IndexByte(raw, 0) >= 0 {
			return draftResult{}, unsupported{"walkthrough con NUL"}
		}
		if tip := sidecarBlockTip(raw); tip != "" {
			sup, err := sidecarSuperseded(tip, p.baseref)
			if err != nil {
				return draftResult{}, err
			}
			p.superseded = sup
		}
	}
	if err := p.loadPrevious(); err != nil {
		return draftResult{}, err
	}
	if err := p.prepareBullet(); err != nil {
		return draftResult{}, err
	}
	body := p.skeleton()
	var side strings.Builder
	if p.superseded {
		fmt.Fprintf(&side, "note: the walkthrough in your tree is %s's, not this PR's -- it came in with the merge of the PR that wrote it, so its entries describe changes that already shipped. Started a new one.\n", p.base)
		side.WriteString("      The old one is in git: git checkout -- .review/walkthrough.md to get it back.\n")
	}
	side.WriteString(p.droppedNote())
	if p.a.toStdout {
		dirty, err := p.warnDirty()
		if err != nil {
			return draftResult{}, err
		}
		side.WriteString(dirty)
		side.WriteString(p.guideNote())
		return draftResult{stdout: body, stderr: []byte(side.String())}, nil
	}
	res, err := p.deliver(body, nil)
	if err != nil || res.code != 0 {
		return res, err
	}
	var out string
	switch {
	case p.a.porcelain && p.update:
		out = fmt.Sprintf("merged\t%d\t%d\t%d\n", p.kept, p.added, len(p.removed))
	case p.a.porcelain:
		out = fmt.Sprintf("merged\t0\t%d\t0\n", len(p.files))
	case p.update:
		out = fmt.Sprintf("updated %s: %d kept, %d added, %d dropped%s\n", p.targetrel, p.kept, p.added, len(p.removed),
			adviceSuffix(p.advice, "; fill in the new entries, then run git review walkthrough build"))
	default:
		out = fmt.Sprintf("wrote %s with %d file(s)%s\n", p.targetrel, len(p.files),
			adviceSuffix(p.advice, "; fill in the order and why, then run git review walkthrough build"))
	}
	dirty, err := p.warnDirty()
	if err != nil {
		return draftResult{wrote: true}, draftWrote{err}
	}
	side.WriteString(dirty)
	side.WriteString(p.guideNote())
	return draftResult{stdout: []byte(out), stderr: []byte(side.String())}, nil
}

func (p *draftPlan) authorBuild() (draftResult, error) {
	if !p.a.fromSet {
		exists, err := targetExists(p.target)
		if err != nil {
			return draftResult{}, err
		}
		if !exists {
			return draftFail(p.targetrel + " not found; run git review walkthrough init first")
		}
		if !isRegular(p.target) {
			return draftResult{}, unsupported{"el walkthrough no es un archivo"}
		}
	}
	content, label, res, err := p.readSource()
	if err != nil || res.code != 0 {
		return res, err
	}
	fail, notes, built, err := p.validate(content, label)
	if err != nil || fail.code != 0 {
		return fail, err
	}
	if p.a.check {
		dirty, err := p.warnDirty()
		if err != nil {
			return draftResult{}, err
		}
		n, keys := entryCounts(content)
		return draftResult{
			stdout: []byte(fmt.Sprintf("walkthrough ok: %d %s%s, in sync with the PR\n", n, entryNoun(n), keySuffix(keys))),
			stderr: append(notes, dirty...),
		}, nil
	}
	if st, lerr := os.Stat(p.target); lerr == nil && st.IsDir() {
		// mv metería el archivo adentro: lo hace el shell.
		return draftResult{}, unsupported{"el destino es una carpeta"}
	}
	res, err = p.deliver(built, notes)
	if err != nil || res.code != 0 {
		return res, err
	}
	n, keys := entryCounts(content)
	out := fmt.Sprintf("built %s: %d %s%s, ordered and renumbered\n", p.targetrel, n, entryNoun(n), keySuffix(keys))
	dirty, err := p.warnDirty()
	if err != nil {
		return draftResult{wrote: true}, draftWrote{err}
	}
	return draftResult{stdout: []byte(out), stderr: []byte(dirty + p.guideNote())}, nil
}

// entryCounts: las entradas de walk_parse y las que llevan "> key" (el awk
// de keys, que cuenta cualquier encabezado de entrada).
func entryCounts(content string) (n, keys int) {
	ents, _ := walkParse(content)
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

// droppedNote nombra lo que la actualización quitó; init suma el camino de
// vuelta, porque su archivo está en git.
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

// sidecarBlockTip es walk_sidecar_block_tip: el lazo `IFS=' ' read -r k v
// rest` sobre las primeras 80 líneas, que corta en un encabezado "##" o en
// el cierre "-->".
func sidecarBlockTip(raw []byte) string {
	text := string(raw)
	lines := strings.Split(text, "\n")
	last := len(lines) - 1 // la parte después del último \n
	for i, line := range lines {
		k, v, rest := readFields(line)
		if i == last && k == "" {
			return ""
		}
		n := i + 1
		if k == "tip" && (len(v) == 40 || len(v) == 64) && strings.Trim(v, "0123456789abcdef") == "" {
			return v
		}
		if k == "##" || strings.Contains(rest+v+k, "-->") || n >= 80 {
			return ""
		}
	}
	return ""
}

// readFields es `IFS=' ' read -r k v rest`: sólo el espacio separa, y rest
// conserva lo que sigue sin los espacios de los bordes.
func readFields(line string) (k, v, rest string) {
	s := strings.TrimLeft(line, " ")
	k, s, _ = strings.Cut(s, " ")
	s = strings.TrimLeft(s, " ")
	v, s, _ = strings.Cut(s, " ")
	rest = strings.Trim(s, " ")
	return k, v, rest
}

// sidecarSuperseded es walk_sidecar_superseded: la punta registrada ya está
// en la base.
func sidecarSuperseded(tip, baseref string) (bool, error) {
	_, code, err := git("rev-parse", "--verify", "--quiet", tip+"^{commit}")
	if err != nil {
		return false, unsupported{"punta registrada"}
	}
	if code != 0 {
		return false, nil
	}
	_, code, err = git("merge-base", "--is-ancestor", tip, baseref)
	if err != nil {
		return false, unsupported{"merge-base --is-ancestor"}
	}
	return code == 0, nil
}

// deltaRange es el --delta de draft: el rango parte de la última revisión
// registrada (la de la review activa si es la misma punta y el mismo
// origen) y el límite pliega la base como resolve_lower_bound. El rango del
// PR entero (prLower) es el merge-base con la base: lo que una entrada puede
// nombrar.
func (p *draftPlan) deltaRange() error {
	var prev string
	tipKey := "branch." + p.rb + ".reviewtip"
	reviewTip, _ := lookupAny(p.cfg, p.extra, tipKey)
	if p.fromReview && p.readonly != "1" && p.activeLocal == p.mode[1:2] && p.rb != "" && p.tip == reviewTip {
		prev, _ = lookupAny(p.cfg, p.extra, "branch."+p.rb+".reviewprevreviewed")
	} else {
		key := "reviewworkflow." + p.branch + ".reviewed"
		if p.a.local || p.a.offline {
			key = "reviewworkflowlocal." + p.branch + ".reviewed"
		}
		prev, _ = lookupAny(p.cfg, p.extra, key)
	}
	if p.anchored && prev != p.rsPrevious {
		return draftStop("last review point changed; prepare the review again")
	}
	if prev == "" {
		return draftStop("no previous review of " + p.branch + " recorded for this origin; run a full review first")
	}
	if prev == p.tip {
		return draftStop("no new commits since your last review of " + p.branch)
	}
	if strings.HasPrefix(prev, "-") {
		return unsupported{"marca de revisión con guion"}
	}
	_, code, err := git("merge-base", "--is-ancestor", prev, p.tip)
	if err != nil {
		return unsupported{"merge-base --is-ancestor"}
	}
	switch code {
	case 0:
	case 1:
		return draftStop(p.branch + " was force-pushed since your last review; draft for the full range instead")
	default:
		// git ya escribió su fatal: lo reproduce el shell.
		return unsupported{"marca de revisión inválida"}
	}
	p.lower = prev
	p.prLower = prev
	if p.baseref == "" {
		return nil
	}
	mb, code, err := gitOut("merge-base", p.baseref, p.tip)
	if err != nil {
		return unsupported{"merge-base"}
	}
	if code != 0 {
		mb = ""
	}
	if mb != "" {
		p.prLower = mb
	}
	if mb == "" || mb == p.tip {
		return nil
	}
	_, code, err = git("merge-base", "--is-ancestor", mb, prev)
	if err != nil {
		return unsupported{"merge-base --is-ancestor"}
	}
	if code == 0 {
		return nil
	}
	tree, code, err := gitOut("merge-tree", "--write-tree", prev, mb)
	if err != nil || code != 0 || !hexObject(tree, len(p.tip)) {
		// El shell avisa en stderr que no pudo plegar: no hay texto de Go.
		return unsupported{"no se pudo plegar la base en el rango delta"}
	}
	p.lower = tree
	return nil
}
