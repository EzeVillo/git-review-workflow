package main

// compare_open.go: `git review compare <a> <b>` en el checkout actual, en
// whole, walk, --keys o --step, y el lanzamiento aislado (--isolated,
// reviewworkflow.checkout=isolated). El abort de una comparación ya estaba
// en compare.go.
//
// Los rechazos del verbo (faltan revisiones, el mismo commit, árbol sucio,
// la rama ya existe, --keys sin entradas) salen de Go. --draft lee el
// contexto pinado y abre con esos commits; si el checkout es aislado, el
// shell relanza el verbo y se vuelve antes de crear el worktree. fetch: sin
// token, en la apertura, vuelve al shell antes de crear la rama. --prepared
// lee el pending y abre con esos commits; en el checkout actual la
// session-key queda en ese pack, junto con la rama. Las consultas
// (--sources, --prepare y --release) están en compare_query.go. Una sesión
// de comentarios que no sea la provisional nueva también. Con reviewstep
// numérico no se abre nada: compare siempre deja reviewstep en tip o no lo
// escribe.
//
// --isolated no reejecuta el verbo. El pending de la comparación se escribe
// sólo en el worktree nuevo (el shell lo crea en el origen, lo copia y al
// salir borra el del origen). Una review ya abierta se rechaza después de
// crear ese directorio, con la nota de archivos retenidos.

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

const compareUsage = `usage: git review compare <a> <b> [--step | --no-walk | --keys]
       git review compare --draft <comparison-draft> [--step | --no-walk | --keys]
       git review compare --sources --porcelain
       git review compare --prepare --porcelain -- <a> <b>
       git review compare --prepared=<token> [--step | --no-walk | --keys] -- <a> <b>
       git review compare --release -- <token>

Stage the diff between two commit-ish on a review/<b> branch.
This is a read-only review: there is no branch to write back to, so git review
finish refuses on it.

  <a>        the lower bound (a branch, tag or commit) — what to diff from
  <b>        the upper bound — what to diff to; names the review branch
  --draft    use the endpoints pinned in a comparison reading draft
  --sources  list available branch versions for interactive selection
  --prepare  pin a range and return its reading options; fetch:<remote>:<branch>
             brings the current remote branch without moving tracking branches
  --step     read one commit at a time; advance with git review next
  --no-walk  ignore any walkthrough on <b>; read the whole diff
  --in-place use the current checkout (default)
  --isolated open the comparison in a new linked checkout
  --keys     walk mode restricted to entries marked > key (requires a
             walkthrough with at least one key in range; not with --step
             or --no-walk)
`

type cmpArgs struct {
	a, b                                 string
	haveA, haveB                         int
	step, noWalk, keys, draft            bool
	query, prepared, checkout, porcelain string
	launching                            bool // --isolated: el plan corre en el origen, el alta en el worktree
}

type cmpFail struct {
	help, usage bool
	msg         string
}

// cmpOpen es la apertura ya validada. No es comparePlan: ese tipo publica el
// abort de una comparación.
type cmpOpen struct {
	opening
	a, b                 string
	reviewDraft, walkSrc string
	draftText, content   string
	degraded             string
	step, keysFilter     bool
	draftInForce         bool
	paths, guided, order []string
	commits              []string
	key, annotated       map[string]bool
}

func (a *cmpArgs) add(s string) string {
	if a.haveA == 0 {
		a.a = s
		a.haveA = 1
		return ""
	}
	if a.haveB == 0 {
		a.b = s
		a.haveB = 1
		return ""
	}
	return "unexpected argument " + s
}

func parseCompare(rest []string) (cmpArgs, cmpFail) {
	var a cmpArgs
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch {
		case arg == "-h" || arg == "--h":
			return a, cmpFail{help: true}
		case arg == "--draft":
			a.draft = true
		case arg == "--in-place":
			a.checkout = "current"
		case arg == "--isolated":
			a.checkout = "isolated"
		case arg == "--sources" || arg == "--prepare" || arg == "--release":
			if a.query != "" {
				return a, cmpFail{msg: "choose one comparison operation"}
			}
			a.query = strings.TrimPrefix(arg, "--")
		case strings.HasPrefix(arg, "--prepared="):
			a.prepared = strings.TrimPrefix(arg, "--prepared=")
		case arg == "--porcelain":
			a.porcelain = "1"
		case arg == "--step":
			a.step = true
		case arg == "--no-walk":
			a.noWalk = true
		case arg == "--keys":
			a.keys = true
		case arg == "--":
			for _, pos := range rest[i+1:] {
				if msg := a.add(pos); msg != "" {
					return a, cmpFail{msg: msg}
				}
			}
			i = len(rest)
		case strings.HasPrefix(arg, "-"):
			return a, cmpFail{msg: "unknown option " + arg, usage: true}
		default:
			if msg := a.add(arg); msg != "" {
				return a, cmpFail{msg: msg}
			}
		}
	}
	switch {
	case a.query != "":
		if a.draft || a.step || a.noWalk || a.keys || a.prepared != "" {
			return a, cmpFail{msg: "comparison query cannot be combined with reading options"}
		}
	case a.draft:
		if a.prepared != "" {
			return a, cmpFail{msg: "--draft cannot be combined with --prepared"}
		}
		if a.haveA != 1 || a.haveB != 0 {
			return a, cmpFail{msg: "--draft requires one comparison draft"}
		}
	case a.haveA != 1 || a.haveB != 1:
		return a, cmpFail{msg: "need two commit-ish to compare: git review compare <a> <b>"}
	}
	if a.keys && a.step {
		return a, cmpFail{msg: "--keys cannot be combined with --step"}
	}
	if a.keys && a.noWalk {
		return a, cmpFail{msg: "--keys cannot be combined with --no-walk"}
	}
	return a, cmpFail{}
}

func cmpDie(msg string) (outcome, error) {
	return outcome{stderr: []byte("error: " + msg + "\n"), code: 1}, nil
}

func compareVerb(rest []string) (outcome, error) {
	args, fail := parseCompare(rest)
	if fail.help {
		return outcome{stdout: []byte(compareUsage)}, nil
	}
	if fail.msg != "" {
		text := "error: " + fail.msg + "\n"
		if fail.usage {
			text += compareUsage
		}
		return outcome{stderr: []byte(text), code: 1}, nil
	}
	if _, code, err := git("rev-parse", "--git-dir"); err != nil || code != 0 {
		return cmpDie("not a git repository")
	}
	// El rechazo de combinación ya salió arriba, antes de tocar el repo.
	if args.query != "" {
		return compareQuery(args)
	}
	var aCommit, bCommit, packOID string
	var err error
	if args.draft {
		// El borrador se valida antes del árbol sucio y antes de lanzar: un
		// id mal formado muere aunque después el checkout vaya a ser aislado.
		aCommit, bCommit, packOID, err = loadCompareDraft(&args)
		var stop stopMsg
		if errors.As(err, &stop) {
			return cmpDie(string(stop))
		}
		if err != nil {
			return outcome{}, err
		}
	} else if args.prepared != "" {
		// El pending se valida antes del árbol sucio: un token mal formado
		// muere aunque el checkout tenga cambios.
		aCommit, bCommit, packOID, err = preparedCompareCommits(args)
		var stop stopMsg
		if errors.As(err, &stop) {
			return cmpDie(string(stop))
		}
		if err != nil {
			return outcome{}, err
		}
	} else {
		if strings.ContainsAny(args.a+args.b, "\n\r\t") {
			return cmpDie("comparison revisions cannot contain tabs or newlines")
		}
		aCommit, err = commitOID(args.a)
		if err != nil {
			return outcome{}, err
		}
		if aCommit == "" {
			return cmpDie("unknown commit: " + args.a)
		}
		bCommit, err = commitOID(args.b)
		if err != nil {
			return outcome{}, err
		}
		if bCommit == "" {
			return cmpDie("unknown commit: " + args.b)
		}
		if aCommit == bCommit {
			return cmpDie(args.a + " and " + args.b + " are the same commit; nothing to compare")
		}
	}
	launch, err := compareShouldLaunch(args)
	if err != nil {
		var stop cmpStop
		if errors.As(err, &stop) {
			return cmpDie(string(stop))
		}
		return outcome{}, err
	}
	if launch {
		return launchCompare(args, aCommit, bCommit)
	}
	plan, err := planCompareOpen(args, aCommit, bCommit)
	var stop cmpStop
	if errors.As(err, &stop) {
		return cmpDie(string(stop))
	}
	if err != nil {
		return outcome{}, err
	}
	if packOID != "" {
		if err := plan.pinPack(packOID); err != nil {
			return outcome{}, err
		}
	}
	return plan.write()
}

// loadCompareDraft es compare_load_draft. Deja en args los selectores que el
// archivo pinó, y devuelve los dos commits y, si existe, el pack del borrador
// (la session-key de la apertura). No escribe.
func loadCompareDraft(args *cmpArgs) (string, string, string, error) {
	format, err := objectFormat()
	if err != nil {
		return "", "", "", err
	}
	gitdir, err := compareWalkGitdir()
	if err != nil {
		return "", "", "", err
	}
	p := &draftPlan{format: format, gitdir: gitdir}
	if err := p.compareLoadDraft(args.a); err != nil {
		return "", "", "", err
	}
	args.a, args.b = p.aSel, p.bSel
	return p.acommit, p.bcommit, p.comparePack, nil
}

func planCompareOpen(args cmpArgs, aCommit, bCommit string) (*cmpOpen, error) {
	_, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return nil, err
	}
	checkout, err := readCheckout()
	if err != nil {
		return nil, err
	}
	// El árbol sucio se rechaza antes que el nombre y que --keys: el shell
	// sale en require_clean_work_tree, todavía sin mirar la rama.
	// --isolated no llega acá: no exige árbol limpio.
	if !args.launching {
		dirty, err := worktreeDirty()
		if err != nil {
			return nil, err
		}
		if dirty {
			return nil, cmpStop("you have local changes; commit or stash them first")
		}
	}
	bname := args.b
	switch {
	case strings.HasPrefix(bname, "fetch:"):
		rest := strings.TrimPrefix(bname, "fetch:")
		remote, branch, ok := strings.Cut(rest, ":")
		if !ok {
			bname = rest + "/" + rest
		} else {
			bname = remote + "/" + branch
		}
	case strings.HasPrefix(bname, "refs/heads/"):
		bname = strings.TrimPrefix(bname, "refs/heads/")
	case strings.HasPrefix(bname, "refs/remotes/"):
		bname = strings.TrimPrefix(bname, "refs/remotes/")
	case strings.HasPrefix(bname, "refs/tags/"):
		bname = strings.TrimPrefix(bname, "refs/tags/")
	}
	name := ""
	_, code, err := git("check-ref-format", "review/"+bname)
	if err != nil {
		return nil, stopMsg("could not check the branch name")
	}
	if code == 0 && bname != "" {
		name = bname
	} else {
		name, code, err = gitOut("rev-parse", "--short", bCommit)
		if err != nil || code != 0 || name == "" {
			return nil, stopMsg("could not abbreviate the reviewed commits")
		}
	}
	if _, code, err = git("rev-parse", "--verify", "--quiet", "refs/heads/review/"+name); err != nil {
		return nil, stopMsg("could not read the reviewed commits")
	} else if code == 0 {
		return nil, cmpStop("review/" + name + " already exists; run git review clean " + name + " first")
	}
	if _, code, err = git("rev-parse", "--verify", "--quiet", "refs/heads/review-saved/"+name); err != nil {
		return nil, stopMsg("could not read the reviewed commits")
	} else if code == 0 {
		return nil, cmpStop("you have a saved review of " + name + "; resume it with git review continue " + name + " or discard it with git review forget --saved " + name)
	}
	p := &cmpOpen{opening: checkout, a: args.a, b: args.b, step: args.step}
	p.kind, p.name, p.source, p.base = "compare", name, name, args.a
	p.tip, p.lower, p.fullBase = bCommit, aCommit, aCommit
	p.icase, p.managed = gitBool(extra, "core.ignorecase"), args.launching
	if err := p.chooseDraft(); err != nil {
		return nil, err
	}
	if args.step {
		listed, code, err := git("rev-list", "--reverse", "--first-parent", "--no-merges", aCommit+".."+bCommit)
		if err != nil || code != 0 {
			return nil, stopMsg("could not list the commits of the range")
		}
		p.commits = nonEmptyLines(string(listed))
		if len(p.commits) == 0 {
			return nil, cmpStop("no commits to compare in range " + args.a + ".." + args.b)
		}
	} else if err := p.loadWalk(args.noWalk, args.keys); err != nil {
		return nil, err
	}
	if err := p.guard(); err != nil {
		return nil, err
	}
	p.planComments()
	return p, nil
}

// cmpStop es un die del verbo: Go lo imprime y no vuelve al shell.
type cmpStop string

func (s cmpStop) Error() string { return string(s) }

// chooseDraft es compare_use_draft. El id compare/<hash> gana si su archivo
// existe; si no, el borrador de la rama que nombra <b>.
func (p *cmpOpen) chooseDraft() error {
	id := "compare/" + blobID(p.format, []byte(p.a+"\n"+p.b+"\n"))
	path, err := draftFile(p.gitdir+"/review-walkthrough", id)
	if err != nil {
		return err
	}
	if isRegular(path) {
		p.reviewDraft = id
		p.walkSrc = id
		p.draftInForce, p.draftText, err = draftBody(path)
		return err
	}
	sym, code, err := git("rev-parse", "--symbolic-full-name", p.b)
	if err != nil {
		return stopMsg("could not read the current checkout")
	}
	ref := ""
	if code == 0 {
		ref = strings.TrimRight(string(sym), "\n")
	}
	src := ""
	switch {
	case strings.HasPrefix(ref, "refs/heads/"):
		src = strings.TrimPrefix(ref, "refs/heads/")
	case strings.HasPrefix(ref, "refs/remotes/"):
		src = strings.TrimPrefix(ref, "refs/remotes/")
		if i := strings.IndexByte(src, '/'); i >= 0 {
			src = src[i+1:]
		}
	default:
		p.reviewDraft = p.name
		return nil
	}
	p.reviewDraft = src
	p.walkSrc = src
	path, err = draftFile(p.gitdir+"/review-walkthrough", src)
	if err != nil {
		return err
	}
	p.draftInForce, p.draftText, err = draftBody(path)
	return err
}

func (p *cmpOpen) loadWalk(noWalk, keys bool) error {
	if noWalk {
		return nil
	}
	if p.draftInForce {
		p.content = p.draftText
	} else {
		out, code, err := git("show", p.tip+":.review/walkthrough.md")
		if err != nil {
			return err
		}
		if code == 0 {
			p.content = normalize(out)
		}
	}
	paths, _ := rangePaths(p.lower, p.tip)
	p.paths = paths
	if p.content == "" {
		if keys {
			return cmpStop("--keys requires a walkthrough on " + p.b + "; none found (or compare without --keys)")
		}
		return nil
	}
	p.key, p.annotated = entryFlags(p.content)
	p.guided = walkSequence(p.content, paths)
	if len(p.guided) == 0 {
		if keys {
			return cmpStop("--keys requires a walkthrough with entries in range; none apply to " + p.a + ".." + p.b)
		}
		who := p.b + " has a walkthrough"
		if p.draftInForce {
			who = "you have a walkthrough draft for " + p.walkSrc
		}
		p.degraded = fmt.Sprintf("note: %s, but none of its entries apply to %s..%s; reading the whole diff: %s\n",
			who, p.a, p.b, spaced(p.paths))
		return nil
	}
	if keys {
		for _, path := range p.guided {
			if p.key[path] {
				p.order = append(p.order, path)
			}
		}
		if len(p.order) == 0 {
			return cmpStop("--keys requires at least one walkthrough entry marked > key in range; mark keys or compare without --keys")
		}
		p.keysFilter = true
		return nil
	}
	p.order = walkReadingOrder(p.content, paths)
	return nil
}

func (p *cmpOpen) write() (outcome, error) {
	if wrote, err := p.attach(); err != nil {
		return outcome{wrote: wrote}, err
	}
	res := outcome{wrote: true}
	kvs := [][2]string{
		{"reviewreadonly", "1"},
		{"reviewsource", p.name},
		{"reviewbase", p.a},
		{"reviewtip", p.tip},
		{"reviewcomparebase", p.lower},
		{"reviewcomparetarget", p.b},
		{"reviewdraft", p.reviewDraft},
	}
	if p.step {
		kvs = append(kvs,
			[2]string{"reviewstart", p.lower},
			[2]string{"reviewmode", "step"},
			[2]string{"reviewcount", fmt.Sprint(len(p.commits))},
			[2]string{"reviewstep", "tip"},
			[2]string{"reviewreadstep", "1"},
		)
	} else if len(p.order) > 0 {
		kvs = append(kvs,
			[2]string{"reviewmode", "walk"},
			[2]string{"reviewwalkstep", "1"},
			[2]string{"reviewwalkcount", fmt.Sprint(len(p.order))},
			[2]string{"reviewwalkbase", p.lower},
		)
		if p.keysFilter {
			kvs = append(kvs, [2]string{"reviewwalkkeys", "1"})
		}
		if p.draftInForce {
			kvs = append(kvs, [2]string{"reviewwalkfromdraft", "1"})
		}
	}
	if err := p.configure(kvs); err != nil {
		return res, err
	}
	res.stderr = append(res.stderr, p.openComments()...)
	lead, stat, tail := p.human()
	if stat == "" {
		res.stdout = lead
	} else {
		res.lead, res.statSHA, res.stdout = lead, stat, []byte(tail)
	}
	return res, nil
}

func (p *cmpOpen) human() (lead []byte, stat, tail string) {
	rb := "review/" + p.name
	label := p.a + ".." + p.b
	var b strings.Builder
	if p.degraded != "" {
		b.WriteString(p.degraded)
	}
	switch {
	case p.step:
		fmt.Fprintf(&b, "%s ready (compare %s, read-only) — walking %d commit(s) one at a time\n", rb, label, len(p.commits))
		return []byte(b.String()), p.commits[0], p.stepHeader(p.commits[0], len(p.commits))
	case len(p.order) > 0:
		if !p.keysFilter {
			guided := len(p.guided)
			if guided < len(p.order) {
				fmt.Fprintf(&b, "note: file(s) in range not in the walkthrough are added to the end of the reading order: %s\n", spaced(p.order[guided:]))
			}
			suffix := ""
			if n := p.keyCount(p.order); n > 0 {
				suffix = fmt.Sprintf(" (%d key)", n)
			}
			fmt.Fprintf(&b, "%s ready (compare %s, read-only walkthrough%s) — read, then git review next (git review finish will refuse)\n", rb, label, suffix)
		} else {
			plural := "s"
			if len(p.order) == 1 {
				plural = ""
			}
			fmt.Fprintf(&b, "%s ready (compare %s, read-only walkthrough keys-only: %d key%s) — read, then git review next (git review finish will refuse)\n",
				rb, label, len(p.order), plural)
		}
		if head := walkPreamble(p.content); head != "" {
			fmt.Fprintf(&b, "----\n%s\n", head)
		}
		w := &walkState{content: p.content, paths: p.order, key: p.key, annotated: p.annotated, step: 1}
		b.WriteString(showWalkEntry(w))
		return []byte(b.String()), "", ""
	default:
		fmt.Fprintf(&b, "%s ready (compare %s, read-only) — the staged diff is for reading; git review finish will refuse\n", rb, label)
		return []byte(b.String()), "", ""
	}
}

func (p *cmpOpen) keyCount(paths []string) int {
	n := 0
	for _, path := range paths {
		if p.key[path] {
			n++
		}
	}
	return n
}

func (p *cmpOpen) stepHeader(sha string, total int) string {
	short, _, err := gitOut("rev-parse", "--short", sha)
	if err != nil {
		short = sha
	}
	author, _, _ := gitOut("show", "-s", "--format=%an <%ae>", sha)
	body, _, _ := gitOut("show", "-s", "--format=%s%n%n%b", sha)
	return fmt.Sprintf("----\n[%d/%d] %s\n%s\n\n%s\n----\nUse git review next to read the next commit.\n",
		1, total, short, author, body)
}

// pinPack keeps the commits of the comparison while it is open.
func (p *cmpOpen) pinPack(pack string) error {
	return p.pin("refs/worktree/review-compare/session-key/"+blobID(p.format, []byte(p.name)), pack)
}

// compareShouldLaunch es review_should_launch.
func compareShouldLaunch(args cmpArgs) (bool, error) {
	mode := args.checkout
	if mode == "" {
		if v, ok := os.LookupEnv("GIT_REVIEW_CHECKOUT"); ok && v != "" {
			mode = v
		} else {
			_, extra, err := loadConfigWith(abortConfigRE)
			if err != nil {
				return false, err
			}
			if v := extra["reviewworkflow.checkout"]; v != "" && v != "\x00novalue" {
				mode = v
			}
		}
	}
	switch mode {
	case "", "current":
		return false, nil
	case "isolated":
		return true, nil
	default:
		return false, cmpStop("reviewworkflow.checkout must be isolated or current")
	}
}

// launchCompare opens the comparison in a checkout of its own. Everything
// that can refuse it does so before the directory exists.
func launchCompare(args cmpArgs, aCommit, bCommit string) (outcome, error) {
	args.launching = true
	plan, err := planCompareOpen(args, aCommit, bCommit)
	if err != nil {
		return outcome{}, err
	}
	pack, err := comparePack(plan.format, args.a, args.b, aCommit, bCommit)
	if err != nil {
		return cmpDie("could not pin comparison revisions")
	}
	ref := pack + " refs/worktree/review-compare/pending/" + newToken(plan.format)
	retained, err := openCheckout(plan.gitdir, bCommit, []string{ref},
		func(dest string) { armUndo(outcome{retained: dest}.keepNote) })
	if err != nil {
		return outcome{retained: retained}, err
	}
	plan.returnRef, plan.returnOID = "", plan.tip
	if err := plan.pinPack(pack); err != nil {
		return outcome{retained: retained}, err
	}
	opened, err := plan.write()
	opened.retained = retained
	if err != nil {
		return opened, err
	}
	row, err := recordCheckout("review/" + plan.name)
	if err != nil {
		return opened, err
	}
	opened.stdout = append(opened.stdout, row...)
	opened.retained = ""
	return opened, nil
}

// comparePack es compare_pack_range: árbol vacío, padres <a> y <b>, y el id
// de ancestros de un repo sin grafts ni reemplazos.
func comparePack(format, a, b, aCommit, bCommit string) (string, error) {
	id := "compare/" + blobID(format, []byte(a+"\n"+b+"\n"))
	ancestry, err := ancestryID(format)
	if err != nil {
		return "", err
	}
	message := id + "\n\nreview-ancestry " + ancestry + "\n"
	tree, err := gitIn("", "mktree")
	if err != nil {
		return "", err
	}
	return gitW([]string{"GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE="},
		"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost", "-c", "commit.gpgSign=false",
		"commit-tree", tree, "-p", aCommit, "-p", bCommit, "-m", message)
}
