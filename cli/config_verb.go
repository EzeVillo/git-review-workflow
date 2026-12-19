package main

// config_verb.go: `git review config` completo (menos la ayuda y una opción
// desconocida, que imprimen el uso) y `git review list` para una persona.
//
// Leer o escribir una clave es el mismo `git config` del shell. La lectura
// porcelain con una rama agrega las filas delta y las ofertas de lectura
// (emit_reading_offers) y, con --compare, las de una comparación exacta
// (emit_compare_offers). Nada de eso escribe en el repo: lo que Go no
// reproduce vuelve al shell antes de imprimir.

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

// verbOut es lo que el verbo imprime y su salida.
type verbOut struct {
	out  []byte
	err  string // sin "error: "; vacío si no hay
	code int
}

func dieWith(msg string) verbOut { return verbOut{err: msg, code: 1} }

// runConfig no vuelve.
func runConfig(target string, rest []string) {
	res, err := configVerb(rest)
	endVerb(res, err, target, rest)
}

// runListHuman: `list` sin argumentos. No vuelve.
func runListHuman(target string, rest []string) {
	res, err := listHuman()
	endVerb(res, err, target, rest)
}

func endVerb(res verbOut, err error, target string, rest []string) {
	var v verbExit
	if errors.As(err, &v) {
		logOutcome(nil)
		os.Exit(v.code)
	}
	if err != nil {
		shellFallback(err, target, rest, nil)
	}
	logOutcome(nil)
	_, _ = os.Stdout.Write(res.out)
	if res.err != "" {
		fmt.Fprintln(os.Stderr, "error: "+res.err)
	}
	os.Exit(res.code)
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
				return a, "", unsupported{"opción de config"}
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

func configVerb(rest []string) (verbOut, error) {
	a, msg, err := parseConfig(rest)
	if err != nil {
		return verbOut{}, err
	}
	if msg == "" {
		msg = a.check()
	}
	if msg != "" {
		return dieWith(msg), nil
	}
	for _, v := range append(a.pos, a.unset) {
		if strings.ContainsAny(v, "\n\r\x00") {
			return verbOut{}, unsupported{"argumento con saltos de línea"}
		}
	}
	_, code, err := git("rev-parse", "--git-dir")
	if err != nil {
		return verbOut{}, unsupported{"rev-parse"}
	}
	if code != 0 {
		return dieWith("not a git repository"), nil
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
		return dieWith("unknown key " + key), nil
	}
	gkey := "reviewworkflow." + key
	switch {
	case a.unset != "":
		// Idempotente, y sin stderr: el shell descarta las dos cosas.
		if _, _, err := git("config", "--unset", gkey); err != nil {
			return verbOut{}, unsupported{"git config"}
		}
		return verbOut{}, nil
	case len(a.pos) == 2:
		cmd := gitCmd("config", gkey, a.pos[1])
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return dieWith("could not set " + key), nil
		}
		return verbOut{}, nil
	}
	val, set, err := configValue(gkey)
	if err != nil {
		return verbOut{}, err
	}
	if !set && key == "remote" {
		val = "origin"
	}
	if val == "" {
		return verbOut{}, nil
	}
	return verbOut{out: []byte(val + "\n")}, nil
}

// configValue es $(git config <clave>). Un aviso de git vuelve al shell.
func configValue(key string) (val string, set bool, err error) {
	val, code, stderr, err := gitTrim("config", key)
	if err != nil || len(stderr) > 0 || (code != 0 && code != 1) {
		return "", false, unsupported{"git config"}
	}
	return val, code == 0, nil
}

func configAll() (verbOut, error) {
	base, _, err := configValue("reviewworkflow.base")
	if err != nil {
		return verbOut{}, err
	}
	remote, set, err := configValue("reviewworkflow.remote")
	if err != nil {
		return verbOut{}, err
	}
	if !set {
		remote = "origin"
	}
	out := ""
	if base != "" {
		out = fmt.Sprintf("%-6s  %s\n", "base", base)
	}
	return verbOut{out: []byte(out + fmt.Sprintf("%-6s  %s\n", "remote", remote))}, nil
}

// configReport es review_config_report. Un rechazo conserva las filas que ya
// había impreso.
func configReport(a configArgs) (verbOut, error) {
	branch := ""
	if len(a.pos) > 0 {
		branch = a.pos[0]
	}
	if a.compare || branch != "" {
		for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE"} {
			if _, set := os.LookupEnv(v); set {
				return verbOut{}, unsupported{"variable " + v}
			}
		}
	}
	pn, err := loadPanel()
	if err != nil {
		return verbOut{}, err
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
	report, err := pn.configBody(true)
	if err != nil {
		return verbOut{}, err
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
	return verbOut{out: report.Bytes()}, nil
}

// stopped: un rechazo con el texto del shell, o el motivo del fallback.
func stopped(report *porcelain, err error) (verbOut, error) {
	var stop stopMsg
	if !errors.As(err, &stop) {
		return verbOut{}, err
	}
	res := dieWith(string(stop))
	if report != nil {
		res.out = report.Bytes()
	}
	return res, nil
}

// branchOffers son las filas delta y emit_reading_offers.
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
	local := a.local || a.offline
	srcref, label, prev := "refs/remotes/"+p.remote+"/"+p.branch, p.remote+"/"+p.branch, marks["remote"]
	if local {
		srcref, label, prev = "refs/heads/"+p.branch, p.branch, marks["local"]
	}
	if a.fromDraft {
		ref, err := findDraftRef(p.format, p.branch)
		if err != nil {
			return err
		}
		if ref != "" {
			p.mode = draftMode(a.delta, local, a.offline)
			if err := p.readRange(ref, false); err != nil {
				return err
			}
			srcref = p.srcref
		}
		out.row("start-draft-range", flag(p.anchored))
	}
	tip, err := commitOID(srcref)
	if err != nil {
		return err
	}
	if tip == "" {
		return draftStop(label + " not found")
	}
	baseref := p.baseref
	if !p.anchored {
		ns := "refs/remotes/" + p.remote
		if a.offline {
			ns = "refs/heads"
		}
		if baseref, err = cachedBase(p.base, ns); err != nil {
			return err
		}
	}
	start := ""
	switch {
	case a.delta:
		if p.anchored && prev != p.rsPrevious {
			return draftStop("last review point changed; prepare the review again")
		}
		if prev == "" {
			return draftStop("no previous review of " + p.branch + " recorded for this origin; run a full review first")
		}
		if prev == tip {
			return draftStop("no new commits since your last review of " + p.branch)
		}
		_, code, stderr, err := gitTrim("merge-base", "--is-ancestor", prev, tip)
		if err != nil || len(stderr) > 0 || (code != 0 && code != 1) {
			return unsupported{"ancestro del delta"}
		}
		if code != 0 {
			return draftStop(p.branch + " was force-pushed since your last review; run a full review instead")
		}
		start = prev
	case p.anchored && p.cutoff != "":
		start = p.cutoff
	default:
		if p.base == "" || baseref == "" {
			return nil
		}
		mb, code, stderr, err := gitTrim("merge-base", baseref, srcref)
		if err != nil || len(stderr) > 0 || (code != 0 && code != 1) {
			return unsupported{"merge-base"}
		}
		if code != 0 || mb == tip {
			return nil
		}
		start = mb
	}
	lower, err := resolveLowerBound(start, baseref, tip)
	if err != nil {
		return err
	}
	path, err := draftFile(p.gitdir+"/review-walkthrough", p.branch)
	if err != nil {
		return err
	}
	return rangeOffers(out, offerRange{tip: tip, lower: lower, reads: path, own: path})
}

// cachedBase es review_cached_base; "" si no resuelve.
func cachedBase(base, ns string) (string, error) {
	if base == "" {
		return "", nil
	}
	oid, err := commitOID(ns + "/" + base)
	if err != nil || oid != "" {
		return oid, err
	}
	return commitOID(base)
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
			return unsupported{"walkthrough de la punta"}
		}
		if code == 0 {
			if strings.Contains(string(blob), "\x00") {
				return unsupported{"walkthrough con NUL"}
			}
			content = normalize(blob)
		}
	}
	paths, ok := rangePaths(o.lower, o.tip)
	if !ok {
		return unsupported{"rango ilegible"}
	}
	outside := false
	for _, path := range paths {
		if needsQuote(path) || strings.HasPrefix(path, `"`) {
			return unsupported{"ruta citada en el rango"}
		}
		if !strings.HasPrefix(path, ".review/") {
			outside = true
		}
	}
	walk := false
	if strings.TrimRight(content, "\n") != "" {
		guided, err := walkSequence(content, paths)
		if err != nil {
			return err
		}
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
		first, code, stderr, err := gitTrim("rev-list", "-1", "--first-parent", "--no-merges", o.lower+".."+o.tip)
		if err != nil || code != 0 || len(stderr) > 0 {
			return unsupported{"rev-list de la comparación"}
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

// draftFilled es walk_draft_filled, con los bytes del borrador.
func draftFilled(path string) ([]byte, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false, unsupported{"borrador ilegible"}
	}
	if strings.Contains(string(raw), "\x00") {
		return nil, false, unsupported{"borrador con NUL"}
	}
	pr := readDraftInfo(raw)
	return raw, pr.tot > 0 && pr.ann >= pr.tot, nil
}

// listHuman es review_list_report 0.
func listHuman() (verbOut, error) {
	_, code, err := git("rev-parse", "--git-dir")
	if err != nil {
		return verbOut{}, unsupported{"rev-parse"}
	}
	if code != 0 {
		return dieWith("not a git repository"), nil
	}
	pn, err := loadPanel()
	if err != nil {
		return verbOut{}, err
	}
	var active, saved []string
	var fixes []refLine
	for _, r := range pn.refs {
		name := strings.TrimPrefix(r.name, "refs/heads/")
		kind, _, _ := strings.Cut(name, "/")
		if name == r.name || (kind != "review" && kind != "review-saved" && kind != "review-fixes") {
			continue
		}
		if r.short != name {
			// Un tag del mismo nombre: el shell busca la config con heads/.
			return verbOut{}, unsupported{"nombre de rama ambiguo"}
		}
		switch kind {
		case "review":
			active = append(active, name)
		case "review-saved":
			saved = append(saved, name)
		default:
			fixes = append(fixes, refLine{oid: r.oid, name: name, short: name})
		}
	}
	if len(active)+len(saved)+len(fixes) == 0 {
		return verbOut{out: []byte("no reviews in progress\n")}, nil
	}
	merged, err := mergedFixes(pn.base, pn.byRef, fixes, pn.remote)
	if err != nil {
		return verbOut{}, err
	}
	var b strings.Builder
	for _, name := range active {
		if err := pn.describeHuman(&b, name, ""); err != nil {
			return verbOut{}, err
		}
	}
	for _, name := range saved {
		if err := pn.describeHuman(&b, name, "saved  "); err != nil {
			return verbOut{}, err
		}
	}
	for _, f := range fixes {
		note := "no base set, cannot tell"
		switch fixesState(f, pn.remote, pn.byRef, merged) {
		case "empty":
			note = "nothing committed on it"
		case "merged":
			note = "already in the base"
		case "unmerged":
			note = "has commits the base does not have"
		}
		fmt.Fprintf(&b, "%s %s  fixes  (%s)\n", pn.marker(f.name), f.name, note)
	}
	if len(fixes) > 0 {
		b.WriteString("drop one with: git review clean --fixes-only <branch>\n")
	}
	return verbOut{out: []byte(b.String())}, nil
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
	if tip != "" {
		if strings.HasPrefix(tip, "-") {
			return unsupported{"reviewtip con forma inesperada"}
		}
		short, code, err := gitOut("rev-parse", "--short", tip)
		if err != nil {
			return unsupported{"abreviatura de la punta"}
		}
		if code == 0 {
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
