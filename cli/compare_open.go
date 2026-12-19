package main

// compare_open.go: `git review compare <a> <b>` en el checkout actual, en
// whole, walk, --keys o --step, y el lanzamiento aislado (--isolated,
// reviewworkflow.checkout=isolated) o el repo aparte (--workspace). El abort
// de una comparación ya estaba en compare.go.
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
	"path/filepath"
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
  --workspace <dir> open the comparison in a new, isolated directory
  --keys     walk mode restricted to entries marked > key (requires a
             walkthrough with at least one key in range; not with --step
             or --no-walk)
`

type cmpArgs struct {
	a, b                                            string
	haveA, haveB                                    int
	step, noWalk, keys, draft                       bool
	query, prepared, workspace, checkout, porcelain string
	launching                                       bool // --isolated: el plan corre en el origen, el alta en el worktree
}

type cmpFail struct {
	help, usage bool
	msg         string
}

type compareResult struct {
	stderr, lead, stdout []byte
	statSHA              string
	wrote                bool
	code                 int
	retained             string // nota de launch: la ruta tal como la imprimió mktemp
}

func (r compareResult) keepNote() {
	if r.retained != "" {
		fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", r.retained)
	}
}

// cmpOpen es la apertura ya validada. No es comparePlan: ese tipo publica el
// abort de una comparación.
type cmpOpen struct {
	a, b, name, tip, lower string
	gitdir, format, top    string
	ret, returnOID         string
	reviewDraft, walkSrc   string
	draftText, content     string
	degraded               string
	icase                  bool
	step, keysFilter       bool
	draftInForce           bool
	managed                bool   // el checkout nuevo de --isolated
	sessionOID             string // el pack de la comparación, también la session-key
	sessionOld             string // la session-key anterior, para restaurarla
	paths, guided, order   []string
	commits                []string
	key, annotated         map[string]bool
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
		case arg == "--workspace":
			if i+1 >= len(rest) || rest[i+1] == "" {
				return a, cmpFail{msg: "--workspace requires a new directory"}
			}
			i++
			if a.workspace != "" {
				return a, cmpFail{msg: "--workspace given more than once"}
			}
			a.workspace = rest[i]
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
	if a.workspace != "" && (a.query != "" || a.keys) {
		return a, cmpFail{msg: "--workspace opens a whole or step comparison and cannot be combined with queries or --keys"}
	}
	return a, cmpFail{}
}

func cmpDie(msg string) (compareResult, error) {
	return compareResult{stderr: []byte("error: " + msg + "\n"), code: 1}, nil
}

func compareVerb(rest []string) (compareResult, error) {
	args, fail := parseCompare(rest)
	if fail.help {
		return compareResult{stdout: []byte(compareUsage)}, nil
	}
	if fail.msg != "" {
		text := "error: " + fail.msg + "\n"
		if fail.usage {
			text += compareUsage
		}
		return compareResult{stderr: []byte(text), code: 1}, nil
	}
	// La consulta no mira las variables de entorno: el shell la resuelve en
	// cuanto hay un repo, y un fallo de git es el suyo. La apertura sí vuelve
	// al shell si alguna está puesta, antes de leer el gitdir.
	if args.query == "" {
		for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
			"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE",
			"GIT_REVIEW_LAUNCH_SOURCE", "GIT_REVIEW_LAUNCH_BASE"} {
			if _, set := os.LookupEnv(v); set {
				return compareResult{}, unsupported{"variable " + v}
			}
		}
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
			return compareResult{}, err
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
			return compareResult{}, err
		}
	} else {
		if strings.ContainsAny(args.a+args.b, "\n\r\t") {
			return cmpDie("comparison revisions cannot contain tabs or newlines")
		}
		if strings.HasPrefix(args.a, "fetch:") || strings.HasPrefix(args.b, "fetch:") {
			return compareResult{}, unsupported{"selector fetch"}
		}
		aCommit, err = commitOID(args.a)
		if err != nil {
			return compareResult{}, err
		}
		if aCommit == "" {
			return cmpDie("unknown commit: " + args.a)
		}
		bCommit, err = commitOID(args.b)
		if err != nil {
			return compareResult{}, err
		}
		if bCommit == "" {
			return cmpDie("unknown commit: " + args.b)
		}
		if aCommit == bCommit {
			return cmpDie(args.a + " and " + args.b + " are the same commit; nothing to compare")
		}
	}
	if os.Getenv("GIT_REVIEW_MANAGED_CHECKOUT") == "1" {
		return compareResult{}, unsupported{"checkout administrado"}
	}
	if args.workspace != "" {
		return openCompareWorkspace(args, aCommit, bCommit)
	}
	launch, err := compareShouldLaunch(args)
	if err != nil {
		var stop cmpStop
		if errors.As(err, &stop) {
			return cmpDie(string(stop))
		}
		return compareResult{}, err
	}
	if launch {
		// El shell no arma el pending: relanza compare --draft en el worktree
		// nuevo. Eso lo hace él, antes de que acá se cree el directorio.
		if args.draft {
			return compareResult{}, unsupported{"--draft aislado"}
		}
		return launchCompare(args, aCommit, bCommit)
	}
	plan, err := planCompareOpen(args, aCommit, bCommit)
	var stop cmpStop
	if errors.As(err, &stop) {
		return cmpDie(string(stop))
	}
	if err != nil {
		return compareResult{}, err
	}
	// En el checkout actual el cuarto argumento de review_open_branch es el
	// pack ya existente. --isolated arma el suyo dentro del worktree nuevo.
	plan.sessionOID = packOID
	return plan.write()
}

// loadCompareDraft es compare_load_draft. Deja en args los selectores que el
// archivo pinó, y devuelve los dos commits y, si existe, el pack del borrador
// (la session-key de la apertura). No escribe.
func loadCompareDraft(args *cmpArgs) (string, string, string, error) {
	format, code, err := gitOut("rev-parse", "--show-object-format")
	if err != nil || code != 0 || (format != "sha1" && format != "sha256") {
		return "", "", "", unsupported{"object format"}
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
	mode := args.checkout
	_, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return nil, err
	}
	if mode == "" {
		if v, ok := os.LookupEnv("GIT_REVIEW_CHECKOUT"); ok && v != "" {
			mode = v
		} else if v := extra["reviewworkflow.checkout"]; v != "" && v != "\x00novalue" {
			mode = v
		}
	}
	switch mode {
	case "", "current":
	case "isolated":
		// compareVerb ya lanzó. Si se llega acá, el modo no se tomó.
		if !args.launching {
			return nil, unsupported{"--isolated"}
		}
	default:
		return nil, unsupported{"checkout " + mode}
	}
	if v, ok := extra["core.usereplacerefs"]; ok && !boolValue(v) {
		return nil, unsupported{"core.useReplaceRefs=false"}
	}
	gitdir, code, err := gitOut("rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 || gitdir == "" {
		return nil, unsupported{"gitdir"}
	}
	format, code, err := gitOut("rev-parse", "--show-object-format")
	if err != nil || code != 0 || format == "" {
		return nil, unsupported{"object format"}
	}
	top, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 || top == "" {
		return nil, unsupported{"sin árbol de trabajo"}
	}
	if _, err := os.Lstat(gitdir + "/review-checkout-origin"); err == nil {
		return nil, unsupported{"checkout aislado"}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, unsupported{"cwd"}
	}
	abs := func(p string) string {
		if p == "" {
			return ""
		}
		if strings.HasPrefix(p, "/") || (len(p) >= 3 && p[1] == ':') {
			return p
		}
		return cwd + "/" + p
	}
	grafts, _, _ := gitOut("rev-parse", "--git-path", "info/grafts")
	shallow, _, _ := gitOut("rev-parse", "--git-path", "shallow")
	for _, p := range []string{abs(grafts), abs(shallow)} {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return nil, unsupported{"shallow o grafts"}
		}
	}
	repl, code, err := git("for-each-ref", "--format=%(refname)", "refs/replace/")
	if err != nil || code != 0 {
		return nil, unsupported{"for-each-ref"}
	}
	if len(nonEmptyLines(string(repl))) > 0 {
		return nil, unsupported{"refs de reemplazo"}
	}
	// El árbol sucio se rechaza antes que el nombre y que --keys: el shell
	// sale en require_clean_work_tree, todavía sin mirar la rama.
	// --isolated y --workspace no llegan acá: no exigen árbol limpio.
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
	_, code, err = git("check-ref-format", "review/"+bname)
	if err != nil {
		return nil, unsupported{"check-ref-format"}
	}
	if code == 0 && bname != "" {
		name = bname
	} else {
		name, code, err = gitOut("rev-parse", "--short", bCommit)
		if err != nil || code != 0 || name == "" {
			return nil, unsupported{"abreviatura"}
		}
	}
	if _, code, err = git("rev-parse", "--verify", "--quiet", "refs/heads/review/"+name); err != nil {
		return nil, unsupported{"rev-parse de la review"}
	} else if code == 0 {
		return nil, cmpStop("review/" + name + " already exists; run git review clean " + name + " first")
	}
	if _, code, err = git("rev-parse", "--verify", "--quiet", "refs/heads/review-saved/"+name); err != nil {
		return nil, unsupported{"rev-parse de la review guardada"}
	} else if code == 0 {
		return nil, cmpStop("you have a saved review of " + name + "; resume it with git review continue " + name + " or discard it with git review forget --saved " + name)
	}
	p := &cmpOpen{
		a: args.a, b: args.b, name: name, tip: bCommit, lower: aCommit,
		gitdir: gitdir, format: format, top: top, step: args.step, icase: gitBool(extra, "core.ignorecase"),
	}
	if err := p.chooseDraft(); err != nil {
		return nil, err
	}
	if args.step {
		listed, code, err := git("rev-list", "--reverse", "--first-parent", "--no-merges", aCommit+".."+bCommit)
		if err != nil || code != 0 {
			return nil, unsupported{"rev-list"}
		}
		p.commits = nonEmptyLines(string(listed))
		if len(p.commits) == 0 {
			return nil, cmpStop("no commits to compare in range " + args.a + ".." + args.b)
		}
	} else if err := p.loadWalk(args.noWalk, args.keys); err != nil {
		return nil, err
	}
	raw, code, err := git("symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return nil, unsupported{"symbolic-ref"}
	}
	ref := ""
	if code == 0 {
		ref = strings.TrimRight(string(raw), "\n")
	}
	oid, code, err := gitOut("rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		return nil, unsupported{"HEAD"}
	}
	if code != 0 {
		oid = ""
	}
	if ref == "" && oid == "" {
		return nil, cmpStop("could not read the current checkout")
	}
	if ref != "" {
		if !strings.HasPrefix(ref, "refs/heads/") {
			return nil, unsupported{"HEAD fuera de una rama"}
		}
		p.ret = strings.TrimPrefix(ref, "refs/heads/")
	}
	p.returnOID = oid
	if _, code, err = git("cat-file", "-e", bCommit+":.review/comments.md"); err != nil {
		return nil, unsupported{"cat-file de comments.md"}
	} else if code == 0 {
		return nil, unsupported{"comentarios previos"}
	}
	ents, err := os.ReadDir(gitdir + "/review-comments/contexts")
	if err != nil && !os.IsNotExist(err) {
		return nil, unsupported{"contextos de comentarios ilegibles"}
	}
	if len(ents) > 0 {
		return nil, unsupported{"comentarios previos"}
	}
	if locks, err := os.ReadDir(gitdir + "/review-comments/locks"); err == nil && len(locks) > 0 {
		return nil, unsupported{"lock de comentarios tomado"}
	} else if err != nil && !os.IsNotExist(err) {
		return nil, unsupported{"locks de comentarios ilegibles"}
	}
	if len(injectWrappers()) > 0 {
		return nil, unsupported{"operación falseada en los comentarios"}
	}
	// En el checkout administrado el árbol ya es el de la punta y el shell
	// sólo engancha la rama: no corre el guard del origen.
	if !args.launching {
		guard := &saveCtx{top: top, checkoutTree: bCommit, icase: p.icase, allowNested: true}
		if err := softenGuard(guard.guardCheckout()); err != nil {
			return nil, err
		}
		if len(guard.scan.nested) > 0 {
			if err := noHandover(top, bCommit); err != nil {
				return nil, err
			}
		}
	}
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
		return unsupported{"symbolic-full-name"}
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
			if strings.Contains(string(out), "\x00") {
				return unsupported{"walkthrough con NUL"}
			}
			p.content = normalize(out)
		}
	}
	paths, ok := rangePaths(p.lower, p.tip)
	if !ok {
		return unsupported{"rango ilegible"}
	}
	for _, path := range paths {
		if needsQuote(path) || strings.HasPrefix(path, `"`) {
			return unsupported{"ruta citada en el rango"}
		}
	}
	p.paths = paths
	if p.content == "" {
		if keys {
			return cmpStop("--keys requires a walkthrough on " + p.b + "; none found (or compare without --keys)")
		}
		return nil
	}
	var err error
	p.key, p.annotated = entryFlags(p.content)
	p.guided, err = walkSequence(p.content, paths)
	if err != nil {
		return err
	}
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
	p.order, err = walkReadingOrder(p.content, paths)
	return err
}

func (p *cmpOpen) write() (compareResult, error) {
	ref := "refs/heads/review/" + p.name
	rb := "review/" + p.name
	if p.managed {
		if err := matchSeed(p.tip); err != nil {
			return compareResult{}, err
		}
		if err := p.createManaged(ref); err != nil {
			return compareResult{}, err
		}
	} else if err := p.createInPlace(ref); err != nil {
		return compareResult{}, err
	}
	res := compareResult{wrote: true}
	if _, err := gitW(nil, "switch", "--no-guess", "--no-overwrite-ignore", "-q", rb); err != nil {
		p.cancel()
		return res, saveFailure{msg: "could not switch to " + rb, code: 1}
	}
	if _, err := gitW(nil, "reset", "-q", "--soft", p.lower); err != nil {
		p.cancel()
		return res, saveFailure{msg: "could not stage " + rb, code: 1}
	}
	set := func(key, value string) error {
		_, err := gitW(nil, "config", "branch."+rb+"."+key, value)
		return err
	}
	kvs := [][2]string{
		{"reviewreadonly", "1"},
		{"reviewsource", p.name},
		{"reviewbase", p.a},
		{"reviewtip", p.tip},
		{"reviewcomparebase", p.lower},
		{"reviewcomparetarget", p.b},
		{"reviewdraft", p.reviewDraft},
	}
	// review_record_open_return: un checkout administrado no vuelve a una rama.
	if !p.managed {
		back := [2]string{"reviewreturn", p.ret}
		if p.ret == "" {
			back = [2]string{"reviewreturncommit", p.returnOID}
		}
		kvs = append(kvs, back)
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
	for _, kv := range kvs {
		if err := set(kv[0], kv[1]); err != nil {
			return res, err
		}
	}
	if _, err := p.beginSession(); err != nil {
		res.stderr = append(res.stderr, "note: comments could not be prepared; their original documents were preserved\n"...)
	}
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

// beginSession es la sesión provisional de una comparación nueva: kind
// compare y full_base en el límite inferior. El id no es reproducible.
func (p *cmpOpen) beginSession() (string, error) {
	root := p.gitdir + "/review-comments/sessions"
	if err := os.MkdirAll(root, 0o777); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, ".new.")
	if err != nil {
		return "", err
	}
	id := blobID(p.format, []byte(dir+"\x00"+fmt.Sprint(os.Getpid())))
	body := fmt.Sprintf("session\t%s\ncontext\t\nowner_gitdir\t%s\ncustodian\t%s\nkind\tcompare\nfull_base\t%s\nlast_tip\t%s\n",
		id, p.gitdir, "review/"+p.name, p.lower, p.tip)
	if err := os.WriteFile(dir+"/manifest", []byte(body), 0o666); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	dest := root + "/" + id
	if err := os.Rename(dir, dest); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	rb := "review/" + p.name
	if _, err := gitW(nil, "config", "branch."+rb+".reviewcommentssession", id); err != nil {
		return "", err
	}
	if _, err := gitW(nil, "config", "branch."+rb+".reviewcommentsowner", p.gitdir); err != nil {
		return "", err
	}
	return "", nil
}

func (p *cmpOpen) cancel() {
	rb := "review/" + p.name
	cur, code, err := git("symbolic-ref", "--quiet", "HEAD")
	curRef := strings.TrimRight(string(cur), "\n")
	if err != nil || code != 0 {
		curRef = ""
	}
	branch := "refs/heads/" + rb
	retRef := ""
	if p.ret != "" {
		retRef = "refs/heads/" + p.ret
	}
	if curRef == branch {
		if !p.restoreCheckout() {
			fmt.Fprintf(os.Stderr, "error: %s was kept because the original checkout could not be safely restored\n", rb)
			return
		}
	} else if curRef != retRef || !oidIs("HEAD", p.returnOID) {
		fmt.Fprintf(os.Stderr, "error: %s was kept because the checkout changed during the review operation\n", rb)
		return
	}
	script := fmt.Sprintf("delete %s %s\n", branch, p.tip)
	if p.sessionOID != "" {
		if p.sessionOld != "" {
			script += fmt.Sprintf("update %s %s %s\n", p.sessionRef(), p.sessionOld, p.sessionOID)
		} else {
			script += fmt.Sprintf("delete %s %s\n", p.sessionRef(), p.sessionOID)
		}
	}
	if gitStdin(script, "update-ref", "--no-deref", "--stdin") != nil {
		fmt.Fprintf(os.Stderr, "error: could not undo creation of %s\n", rb)
	}
}

func (p *cmpOpen) sessionRef() string {
	return "refs/worktree/review-compare/session-key/" + blobID(p.format, []byte(p.name))
}

// createInPlace es el update-ref del checkout actual. Sin --prepared sólo
// crea la rama. Con --prepared también deja la session-key en el pack
// pendiente: si ya había una, la actualiza exigiendo el oid anterior. Un
// fallo no escribe nada, así que se puede volver al shell.
func (p *cmpOpen) createInPlace(ref string) error {
	if p.sessionOID == "" {
		if _, code, err := git("update-ref", "--no-deref", "-m", "branch: Created from "+p.tip, ref, p.tip); err != nil || code != 0 {
			return unsupported{"update-ref"}
		}
		return nil
	}
	old, code, err := gitOut("rev-parse", "--verify", "--quiet", p.sessionRef())
	if err != nil {
		return unsupported{"sesión previa"}
	}
	if code == 0 {
		p.sessionOld = old
	}
	script := fmt.Sprintf("create %s %s\n", ref, p.tip)
	if p.sessionOld != "" {
		script += fmt.Sprintf("update %s %s %s\n", p.sessionRef(), p.sessionOID, p.sessionOld)
	} else {
		script += fmt.Sprintf("create %s %s\n", p.sessionRef(), p.sessionOID)
	}
	if gitStdin(script, "update-ref", "--no-deref", "-m", "branch: Created from "+p.tip, "--stdin") != nil {
		return unsupported{"update-ref"}
	}
	return nil
}

// createManaged crea la rama y la session-key en una sola transacción. La
// session-key apunta al pack de la comparación, que es el cuarto argumento
// de review_open_branch cuando el hijo corre con --prepared.
func (p *cmpOpen) createManaged(ref string) error {
	script := fmt.Sprintf("create %s %s\ncreate %s %s\n", ref, p.tip, p.sessionRef(), p.sessionOID)
	if gitStdin(script, "update-ref", "--no-deref", "-m", "branch: Created from "+p.tip, "--stdin") != nil {
		return saveFailure{msg: "could not create review/" + p.name, code: 1}
	}
	return nil
}

func (p *cmpOpen) restoreCheckout() bool {
	if !oidIs("HEAD", p.tip) {
		return false
	}
	if _, code, err := git("diff", "--quiet", "--ignore-submodules=none"); err != nil || code != 0 {
		return false
	}
	if _, code, err := git("diff", "--cached", "--quiet", "--ignore-submodules=none", p.tip); err != nil || code != 0 {
		return false
	}
	untracked, code, err := git("ls-files", "--others", "--exclude-standard")
	if err != nil || code != 0 || len(untracked) != 0 {
		return false
	}
	back := []string{"-c", "core.hooksPath=/dev/null", "switch", "--no-guess", "--no-overwrite-ignore", "-q"}
	if p.ret == "" {
		back = append(back, "--detach", p.returnOID)
	} else if !oidIs("refs/heads/"+p.ret, p.returnOID) {
		return false
	} else {
		back = append(back, p.ret)
	}
	if !restoreGuard(p.top, p.returnOID, p.icase) {
		return false
	}
	_, err = gitW(nil, back...)
	return err == nil
}

// compareShouldLaunch es review_should_launch. --workspace no llega acá.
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

// openCompareWorkspace es el exec de workspace open --read-only. El padre que
// no existe vuelve al shell, que imprime el diagnóstico de su cd.
func openCompareWorkspace(args cmpArgs, aCommit, bCommit string) (compareResult, error) {
	native := nativePath(args.workspace)
	leaf := filepath.Base(native)
	if leaf == "" || leaf == "." || leaf == ".." || leaf == "/" || leaf == `\` {
		return compareResult{}, dieMsg("choose a new workspace directory")
	}
	if _, _, err := resolveNewDir(args.workspace); err != nil {
		return compareResult{}, err
	}
	openArgs := []string{"--read-only"}
	if args.step {
		openArgs = append(openArgs, "--step")
	}
	openArgs = append(openArgs, args.workspace, "--", aCommit, bCommit)
	err := openReviewWorkspace(openArgs)
	if err == nil {
		return compareResult{}, nil
	}
	var f saveFailure
	if errors.As(err, &f) {
		return compareResult{wrote: true}, err
	}
	return compareResult{}, err
}

// launchCompare abre el worktree de --isolated y corre la comparación ahí.
// El rango vacío de --step muere antes de crear el directorio. El resto de
// los die del plan (review ya abierta, --keys) mueren después, con la nota.
func launchCompare(args cmpArgs, aCommit, bCommit string) (compareResult, error) {
	// El shell mira el rango vacío antes de crear el worktree, y antes de
	// enterarse de que la review ya existe.
	if args.step {
		listed, code, err := git("rev-list", "--max-count=1", "--first-parent", "--no-merges", aCommit+".."+bCommit)
		if err != nil || code != 0 {
			return compareResult{}, unsupported{"rev-list"}
		}
		if len(nonEmptyLines(string(listed))) == 0 {
			return cmpDie("no commits to compare in range " + args.a + ".." + args.b)
		}
	}
	args.launching = true
	plan, err := planCompareOpen(args, aCommit, bCommit)
	var stop cmpStop
	late := errors.As(err, &stop)
	if err != nil && !late {
		return compareResult{}, err
	}
	if late && strings.HasPrefix(string(stop), "no commits to compare in range ") {
		return cmpDie(string(stop))
	}
	if err := refuseRecurse(); err != nil {
		return compareResult{}, err
	}
	top, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 || top == "" {
		return compareResult{}, unsupported{"sin árbol de trabajo"}
	}
	scan, err := scanRepo(".", top)
	if err != nil {
		return compareResult{}, err
	}
	if len(scan.nested) > 0 {
		return compareResult{}, unsupported{"checkouts anidados"}
	}
	gitdir, format := "", ""
	if plan != nil {
		gitdir, format = plan.gitdir, plan.format
	} else {
		gitdir, code, err = gitOut("rev-parse", "--absolute-git-dir")
		if err != nil || code != 0 || gitdir == "" {
			return compareResult{}, unsupported{"gitdir"}
		}
		format, code, err = gitOut("rev-parse", "--show-object-format")
		if err != nil || code != 0 || format == "" {
			return compareResult{}, unsupported{"object format"}
		}
	}
	// El shell pide el token antes del pack y antes del worktree. mktemp va
	// por el PATH: un envoltorio de la prueba tiene que fallar igual.
	token, err := compareNonce(gitdir, format)
	if err != nil {
		return compareResult{}, err
	}
	pack, err := comparePack(format, args.a, args.b, aCommit, bCommit)
	if err != nil {
		return cmpDie("could not pin comparison revisions")
	}
	retained, err := compareCheckout(gitdir, bCommit, pack, token)
	res := compareResult{retained: retained}
	if err != nil {
		return res, err
	}
	if late {
		return compareResult{retained: retained, stderr: []byte("error: " + string(stop) + "\n"), code: 1}, nil
	}
	plan.managed = true
	plan.ret = ""
	plan.returnOID = plan.tip
	plan.sessionOID = pack
	opened, err := plan.write()
	opened.retained = retained
	if err != nil {
		return opened, err
	}
	branch, code, err := git("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || code != 0 || !strings.HasPrefix(strings.TrimRight(string(branch), "\n"), "review/") {
		return opened, saveFailure{msg: "isolated launch did not start a review", code: 1}
	}
	wt, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 || wt == "" {
		return opened, saveFailure{code: 1}
	}
	if _, err := gitW(nil, "config", "branch.review/"+plan.name+".reviewworkspacepath", wt); err != nil {
		return opened, err
	}
	opened.stdout = append(opened.stdout, []byte("review-checkout\t"+wt+"\n")...)
	opened.retained = ""
	return opened, nil
}

// comparePack es compare_pack_range: árbol vacío, padres <a> y <b>, y el id
// de ancestros de un repo sin grafts ni reemplazos.
func comparePack(format, a, b, aCommit, bCommit string) (string, error) {
	id := "compare/" + blobID(format, []byte(a+"\n"+b+"\n"))
	ancestry := blobID(format, []byte(" - -\n\n"))
	message := id + "\n\nreview-ancestry " + ancestry + "\n"
	tree, err := gitIn("", "mktree")
	if err != nil {
		return "", err
	}
	return gitW([]string{"GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE="},
		"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost", "-c", "commit.gpgSign=false",
		"commit-tree", tree, "-p", aCommit, "-p", bCommit, "-m", message)
}

// compareNonce es el hash de la ruta que imprimió mktemp y del pid. El
// archivo se borra en el mismo shell: si se deja, el nombre al azar aparece
// en el gitdir. Un fallo sale antes de crear el checkout.
func compareNonce(gitdir, format string) (string, error) {
	cmd := shellCmd("-c", `nonce=$(mktemp "$1") || exit 1; printf '%s\n' "$nonce"; rm -f -- "$nonce" || true`, "sh", gitdir+"/compare.XXXXXX")
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if cmd.Run() != nil {
		return "", dieMsg("could not allocate a comparison")
	}
	nonce := strings.TrimRight(out.String(), "\r\n")
	if nonce == "" {
		return "", dieMsg("could not allocate a comparison")
	}
	return blobID(format, []byte(fmt.Sprintf("%s\n%d\n", nonce, os.Getpid()))), nil
}

// compareCheckout es la mitad de launch_review_checkout: el worktree, el
// marcador, el árbol y el pending. Devuelve la ruta de la nota.
func compareCheckout(originGitdir, seed, pack, token string) (string, error) {
	root, err := reviewStateRoot()
	if err != nil {
		return "", err
	}
	if err := ensureStateOutside(root); err != nil {
		var stop stopMsg
		if errors.As(err, &stop) {
			return "", dieMsg(string(stop))
		}
		return "", err
	}
	if err := mkdirP(root); err != nil {
		return "", err
	}
	parent, err := mktempDir(root + "/review.XXXXXX")
	if err != nil {
		return "", err
	}
	destPOSIX := strings.TrimRight(parent, "/") + "/checkout"
	destNative := nativePath(destPOSIX)
	if _, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "worktree", "add", "-q", "--detach", "--no-checkout", "--", destNative, seed); err != nil {
		return destPOSIX, err
	}
	if err := dropLocalEnv(); err != nil {
		return destPOSIX, err
	}
	if err := os.Chdir(destNative); err != nil {
		return destPOSIX, saveFailure{code: 1}
	}
	gd, code, err := gitOut("rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 || gd == "" {
		return destPOSIX, saveFailure{code: 1}
	}
	if err := os.WriteFile(nativePath(gd)+"/review-checkout-origin", []byte(originGitdir+"\n"), 0o666); err != nil {
		return destPOSIX, saveFailure{code: 1}
	}
	if _, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "read-tree", "-m", "-u", seed); err != nil {
		return destPOSIX, err
	}
	w := &wsFinish{dest: destNative, env: os.Environ()}
	if err := verifyOpen(w); err != nil {
		return destPOSIX, err
	}
	if _, err := gitW(nil, "update-ref", "refs/worktree/review-compare/pending/"+token, pack); err != nil {
		return destPOSIX, err
	}
	return destPOSIX, nil
}
