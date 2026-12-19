package main

// continue.go: `git review continue [--porcelain] [<rama>]` para una review
// guardada en el lugar, en modo whole, walk o step con reviewstep=tip, y
// para una review administrada (reviewworkspacepath). Esa abre otro checkout
// con launch_review_checkout y recién ahí engancha la rama. Un reviewstep
// numérico vuelve al shell antes de crear el directorio.
//
// Lee todo lo que el verbo en shell validaría y, ante cualquier caso que no
// cubre, vuelve al shell sin haber escrito. Después del lock de comentarios
// un error imprime el mensaje del shell, deshace la custodia y el checkout
// abierto, suelta el lock y sale con el mismo código. La custodia es la de
// save, en el sentido inverso: la sesión sale de review-saved/<src> y entra
// en review/<src>.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type contResult struct {
	lead, stdout, stderr []byte
	statSHA              string
	wrote                bool
	retained             string // nota de launch: la ruta tal como la imprimió mktemp
	ctx                  *contCtx
}

func (r contResult) keepNote() {
	if r.retained != "" {
		fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", r.retained)
	}
}

// contCtx es el continue. La custodia vive en el saveCtx embebido.
type contCtx struct {
	saveCtx
	opening           bool // la rama existe y la review todavía no está abierta
	rb, lower, tipOID string
	returnRef         string
	returnOID         string
	savedTree         string
	readRaw, countRaw string
	unstage           []byte
	haveEdits         bool
	liveDraft         string
	archivedDraft     string
	checkoutPath      string // toplevel del checkout nuevo; vacío si no se lanzó
	opened, done      bool
	launch            bool // reviewworkspacepath: abrir otro checkout antes de write
	porcelain         bool
	lead, header      []byte
	statSHA           string
}

// isContinue acepta continue, con o sin --porcelain y con o sin una rama, en
// cualquier orden. -h, --, opciones desconocidas y más de una rama quedan
// para el verbo en shell.
func isContinue(verb string, rest []string) (branch string, porcelain, ok bool) {
	if verb != "continue" {
		return "", false, false
	}
	for _, a := range rest {
		switch {
		case a == "--porcelain":
			if porcelain {
				return "", false, false
			}
			porcelain = true
		case a == "" || strings.HasPrefix(a, "-"):
			return "", false, false
		default:
			if branch != "" {
				return "", false, false
			}
			branch = a
		}
	}
	return branch, porcelain, true
}

func isContinueVerb(verb string, rest []string) bool {
	_, _, ok := isContinue(verb, rest)
	return ok
}

func continueVerb(porcelain bool, expect, branch string) (contResult, error) {
	c, err := loadContinue(expect, branch, porcelain)
	if err != nil {
		return contResult{}, err
	}
	if c.launch {
		return c.launchCheckout()
	}
	if err = c.write(); err != nil {
		var fb replyFallback
		if errors.As(err, &fb) {
			return contResult{wrote: true}, err
		}
		var u unsupported
		if errors.As(err, &u) {
			return contResult{}, err
		}
		return contResult{wrote: true, ctx: c}, err
	}
	if porcelain {
		return contResult{wrote: true, ctx: c}, c.reply()
	}
	return contResult{lead: c.lead, stdout: c.header, statSHA: c.statSHA, wrote: true, ctx: c}, nil
}

// ── Lecturas ────────────────────────────────────────────────────────────────

func loadContinue(expect, branch string, porcelain bool) (*contCtx, error) {
	if os.Getenv("GIT_REVIEW_MANAGED_CHECKOUT") == "1" {
		return nil, unsupported{"checkout administrado"}
	}
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
		"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE"} {
		if _, ok := os.LookupEnv(v); ok {
			return nil, unsupported{"variable " + v}
		}
	}
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format", "--show-toplevel", "--show-prefix",
		"--git-path", "index", "--git-path", "info/grafts", "--git-common-dir", "HEAD", "--symbolic-full-name", "HEAD")
	if err != nil || code != 0 {
		return nil, unsupported{"rev-parse"}
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 9 {
		return nil, unsupported{"rev-parse inesperado"}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, unsupported{"cwd"}
	}
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(cwd, p)
	}
	// returnRef vacío: HEAD separado, como _rob_return_ref en el shell.
	cur, onBranch := strings.CutPrefix(lines[8], "refs/heads/")
	if lines[8] == "HEAD" {
		cur, lines[8] = "", ""
	} else if !onBranch || cur == "" {
		return nil, unsupported{"HEAD fuera de una rama"}
	}
	c := &contCtx{porcelain: porcelain, returnRef: lines[8], returnOID: lines[7]}
	c.r = &review{gitdir: lines[0], format: lines[1], head: lines[7], cur: cur}
	c.top, c.prefix, c.index = lines[2], lines[3], abs(lines[4])
	if graft, err := os.Stat(abs(lines[5])); err == nil && graft.Size() > 0 {
		return nil, unsupported{"historia injertada"}
	}
	if c.r.format != "sha1" && c.r.format != "sha256" {
		return nil, unsupported{"formato de objetos " + c.r.format}
	}
	if c.r.cfg, c.extra, err = loadConfigWith(`^branch\..*\.review|^core\.(ignorecase|usereplacerefs)$`); err != nil {
		return nil, err
	}
	c.icase = gitBool(c.extra, "core.ignorecase")
	if v, ok := c.extra["core.usereplacerefs"]; ok && !boolValue(v) {
		return nil, unsupported{"core.useReplaceRefs=false"}
	}
	savedRefs, slots, replaced, err := c.scanRefs()
	if err != nil {
		return nil, err
	}
	if replaced {
		return nil, unsupported{"refs de reemplazo"}
	}
	if expect != "" {
		guard := continueGuard(c.r.format, c.r.gitdir, cur, c.r.head, savedRefs, c.r.cfg)
		if guard != expect {
			return nil, stateChanged()
		}
	}
	saved, err := pickSaved(branch, savedRefs)
	if err != nil {
		return nil, err
	}
	c.saved = saved
	c.src = strings.TrimPrefix(saved, "review-saved/")
	if c.src == saved || c.src == "" || strings.ContainsAny(c.src, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}
	c.rb = "review/" + c.src
	if c.refs["refs/heads/"+c.rb] {
		return nil, unsupported{"la review ya está activa"}
	}
	if b := slotTaken(c.rb, slots); b != "" {
		return nil, pendingMsg("cannot create " + c.rb + ": branch " + b + " already exists")
	}
	prefix := "branch." + saved + "."
	mode := c.r.cfg.get(prefix + "reviewmode")
	if _, ok := c.r.cfg.lookup(prefix + "reviewmode"); !ok {
		mode = "whole"
	}
	switch mode {
	case "", "whole", "walk", "step":
	default:
		return nil, unsupported{"modo " + mode}
	}
	c.mode = mode
	c.tip = c.r.cfg.get(prefix + "reviewtip")
	if c.tip == "" {
		return nil, unsupported{"falta reviewtip"}
	}
	if mode == "step" {
		c.r.cur, c.r.tip, c.r.src = saved, c.tip, c.src
		st, err := c.r.loadStep()
		c.r.cur = cur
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
	c.lower = c.r.cfg.get(prefix + "reviewsavedlower")
	if c.lower == "" {
		return nil, unsupported{"falta reviewsavedlower"}
	}
	// Sin flags: --verify exige un solo argumento, y una opción que rev-parse
	// no conoce la imprime en stdout. Un nombre que no resuelve sale con
	// código distinto de cero.
	verified, code, err := git("rev-parse", saved+"^{tree}", c.tip+"^{commit}", c.lower+"^{commit}")
	if err != nil || code != 0 {
		return nil, unsupported{"metadata que no resuelve"}
	}
	parts := strings.Split(strings.TrimSuffix(string(verified), "\n"), "\n")
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return nil, unsupported{"metadata que no resuelve"}
	}
	c.savedTree, c.tipOID = parts[0], parts[1]
	// Una review administrada no mira el árbol del origen: el shell lanza el
	// checkout antes de require_clean_work_tree. Un step numérico (o vacío)
	// sigue en el shell, que es quien lo restaura.
	if c.r.cfg.get(prefix+"reviewworkspacepath") != "" {
		if mode == "step" {
			if err := rejectNonTip(saved, c.r.cfg.get(prefix+"reviewstep")); err != nil {
				return nil, err
			}
		}
		c.launch = true
	}
	if !c.launch {
		if err := c.clean(); err != nil {
			return nil, err
		}
		c.checkoutTree = c.tip
		c.allowNested = true
		if err := softenGuard(c.guardCheckout()); err != nil {
			return nil, err
		}
		if len(c.scan.nested) > 0 {
			if err := noHandover(c.top, c.tip); err != nil {
				return nil, err
			}
		}
	}
	if err := c.parseEdits(); err != nil {
		return nil, err
	}
	if err := c.planDraft(); err != nil {
		return nil, err
	}
	c.commentBranch, c.commentTarget = saved, c.rb
	if err := c.loadComments(); err != nil {
		return nil, err
	}
	if mode == "whole" || mode == "" {
		c.lead = []byte(fmt.Sprintf("resumed review of %s — the staged diff is the PR; edit, then run git review finish\n", c.src))
	}
	return c, nil
}

// scanRefs lista ramas y reemplazos en un for-each-ref. savedRefs es la carga
// del continue-guard: "<oid> <review-saved/nombre>", sin salto final.
func (c *contCtx) scanRefs() (savedRefs string, slots []string, replaced bool, err error) {
	out, code, gerr := git("for-each-ref", "--format=%(objectname) %(refname)", "refs/heads", "refs/replace")
	if gerr != nil || code != 0 {
		return "", nil, false, unsupported{"for-each-ref"}
	}
	c.refs = map[string]bool{}
	var refs strings.Builder
	nSaved := 0
	for _, line := range nonEmptyLines(string(out)) {
		oid, name, ok := strings.Cut(line, " ")
		if !ok {
			return "", nil, false, unsupported{"for-each-ref inesperado"}
		}
		if c.refs[name] {
			continue
		}
		c.refs[name] = true
		if strings.HasPrefix(name, "refs/replace/") {
			replaced = true
			continue
		}
		short := strings.TrimPrefix(name, "refs/heads/")
		if strings.HasPrefix(name, "refs/heads/review-saved/") {
			if nSaved > 0 {
				refs.WriteByte('\n')
			}
			nSaved++
			refs.WriteString(oid)
			refs.WriteByte(' ')
			refs.WriteString(short)
			continue
		}
		if short == "review" || strings.HasPrefix(short, "review/") {
			slots = append(slots, short)
		}
	}
	return refs.String(), slots, replaced, nil
}

// pickSaved elige la rama. Sin argumento tiene que haber exactamente una; el
// shell, si hay cero o varias, imprime el diagnóstico.
func pickSaved(branch, savedRefs string) (string, error) {
	var names []string
	if savedRefs != "" {
		for _, line := range strings.Split(savedRefs, "\n") {
			_, name, _ := strings.Cut(line, " ")
			names = append(names, name)
		}
	}
	if branch != "" {
		want := "review-saved/" + branch
		for _, name := range names {
			if name == want {
				return want, nil
			}
		}
		return "", unsupported{"no hay review guardada con ese nombre"}
	}
	if len(names) != 1 {
		return "", unsupported{"cero o varias reviews guardadas"}
	}
	return names[0], nil
}

func (c *contCtx) clean() error {
	if _, code, err := git("diff", "--quiet"); err != nil || code != 0 {
		return unsupported{"árbol de trabajo sucio"}
	}
	if _, code, err := git("diff", "--cached", "--quiet"); err != nil || code != 0 {
		return unsupported{"árbol de trabajo sucio"}
	}
	out, code, err := git("--no-literal-pathspecs", "ls-files", "--others", "--exclude-standard", "--full-name", "--", ":/")
	if err != nil || code != 0 || len(out) != 0 {
		return unsupported{"árbol de trabajo sucio"}
	}
	return nil
}

// parseEdits arma el update-index de review_restore_edits. Un gitlink, una
// ruta citada o un diff que no podemos leer vuelven al shell antes de escribir.
func (c *contCtx) parseEdits() error {
	raw, code, err := git("-c", "core.quotePath=true", "-c", "diff.relative=false", "diff-tree",
		"--no-commit-id", "-r", "--raw", "--no-abbrev", "--no-renames", "--ignore-submodules=none", c.tip, c.saved, "--")
	if err != nil || code != 0 {
		return unsupported{"diff de las ediciones"}
	}
	text := strings.TrimSuffix(string(raw), "\n")
	if text == "" {
		return nil
	}
	n, ok := c.r.hashLen()
	if !ok {
		return unsupported{"formato de objetos " + c.r.format}
	}
	type row struct{ mode, oid, path string }
	var rows []row
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			continue
		}
		meta, path, found := strings.Cut(line, "\t")
		if !found || path == "" || strings.Contains(path, "\t") || path[0] == '"' {
			return unsupported{"ruta citada en las ediciones"}
		}
		if err := c.oddPath(path); err != nil {
			return err
		}
		f := strings.Fields(meta)
		if len(f) < 3 || !strings.HasPrefix(f[0], ":") {
			return unsupported{"diff de las ediciones con forma inesperada"}
		}
		oldMode, newMode, oid := f[0][1:], f[1], f[2]
		if oldMode == "160000" || newMode == "160000" {
			return unsupported{"submódulo en las ediciones"}
		}
		if !hexOf(oid, n) {
			return unsupported{"oid de las ediciones"}
		}
		rows = append(rows, row{oldMode, oid, path})
	}
	if len(rows) == 0 {
		return nil
	}
	zero := strings.Repeat("0", len(rows[0].oid))
	var b strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&b, "0 %s\t%s\n", zero, r.path)
	}
	for _, r := range rows {
		if r.mode != "000000" {
			fmt.Fprintf(&b, "%s %s\t%s\n", r.mode, r.oid, r.path)
		}
	}
	c.unstage = []byte(b.String())
	c.haveEdits = true
	return nil
}

// oddPath descarta lo que overlap no compararía igual que el shell.
func (c *contCtx) oddPath(p string) error {
	if runtime.GOOS == "windows" && shortName.MatchString(p) {
		return unsupported{"nombre corto de DOS"}
	}
	if !c.icase {
		return nil
	}
	for i := 0; i < len(p); i++ {
		if p[i] >= 0x80 {
			return unsupported{"ruta no ASCII sin distinguir mayúsculas"}
		}
	}
	return nil
}

// planDraft es prepare_draft_restore. Un borrador que chocaría, o uno legacy
// en carpeta, lo rechaza el shell con su diagnóstico.
func (c *contCtx) planDraft() error {
	prefix := "branch." + c.saved + "."
	if v, ok := c.r.cfg.lookup(prefix + "reviewdraftfiled"); ok && v != "" && v != "1" {
		return nil
	}
	name := c.r.cfg.get(prefix + "reviewdraft")
	if name == "" {
		name = c.src
	}
	live, err := draftFile(c.r.gitdir+"/review-walkthrough", name)
	if err != nil {
		return err
	}
	archived, err := draftFile(c.r.gitdir+"/review-saved-walkthrough", name)
	if err != nil {
		return err
	}
	if !isRegular(archived) {
		return nil
	}
	if isRegular(live) {
		return unsupported{"el borrador archivado chocaría con el vivo"}
	}
	c.liveDraft, c.archivedDraft = live, archived
	return nil
}

// ── Checkout administrado ───────────────────────────────────────────────────

// launchCheckout es el exec de workspace launch continue. El plan ya está
// leído en el origen. El directorio nuevo no vuelve al shell: un fallo sale
// con la nota.
func (c *contCtx) launchCheckout() (contResult, error) {
	if err := refuseRecurse(); err != nil {
		return contResult{}, err
	}
	scan, err := scanRepo(".", c.top)
	if err != nil {
		return contResult{}, err
	}
	if len(scan.nested) > 0 {
		return contResult{}, unsupported{"checkouts anidados"}
	}
	retained, err := continueCheckout(c.r.gitdir, c.tip)
	if err != nil {
		if retained == "" {
			return contResult{}, err
		}
		return contResult{wrote: true, retained: retained, ctx: c}, err
	}
	if err := c.rebindCheckout(c.tip); err != nil {
		return contResult{wrote: true, retained: retained, ctx: c}, err
	}
	if err := matchSeed(c.tip); err != nil {
		return contResult{wrote: true, retained: retained, ctx: c}, err
	}
	if err := c.write(); err != nil {
		return contResult{wrote: true, retained: retained, ctx: c}, err
	}
	wt, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 || wt == "" {
		return contResult{wrote: true, retained: retained, ctx: c}, saveFailure{code: 1}
	}
	if _, err := gitW(nil, "config", "branch."+c.rb+".reviewworkspacepath", wt); err != nil {
		return contResult{wrote: true, retained: retained, ctx: c}, err
	}
	c.checkoutPath = wt
	row := []byte("review-checkout\t" + wt + "\n")
	if c.porcelain {
		if err := c.reply(); err != nil {
			return contResult{wrote: true, ctx: c}, err
		}
		return contResult{wrote: true, ctx: c}, nil
	}
	c.header = append(c.header, row...)
	return contResult{lead: c.lead, stdout: c.header, statSHA: c.statSHA, wrote: true, ctx: c}, nil
}

// rebindCheckout apunta el plan al worktree nuevo. Los comentarios y los
// borradores siguen en el gitdir del origen, que es el que loadContinue leyó.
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

// continueCheckout crea el worktree de launch_review_checkout para continue
// y copia las refs de trabajo del verbo, si las hay. No escribe pending.
func continueCheckout(originGitdir, seed string) (string, error) {
	listed, code, err := git("for-each-ref", "--format=%(objectname) %(refname)",
		"refs/worktree/review-continue/pending/",
		"refs/worktree/review-continue/draft/",
		"refs/worktree/review-continue/draft-key/")
	if err != nil || code != 0 {
		return "", unsupported{"for-each-ref"}
	}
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
	armUndo(contResult{retained: destPOSIX}.keepNote)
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
	var script strings.Builder
	for _, line := range nonEmptyLines(string(listed)) {
		oid, ref, ok := strings.Cut(line, " ")
		if !ok || oid == "" || ref == "" {
			return destPOSIX, saveFailure{code: 1}
		}
		fmt.Fprintf(&script, "update %s %s\n", ref, oid)
	}
	if script.Len() > 0 {
		if gitStdin(script.String(), "-c", "core.hooksPath=/dev/null", "update-ref", "--no-deref", "--stdin") != nil {
			return destPOSIX, saveFailure{code: 1}
		}
	}
	return destPOSIX, nil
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
		if _, err := gitW(nil, "config", "branch."+c.rb+".reviewmode", "walk"); err != nil {
			return err
		}
		if err := c.restoreMeta("reviewwalkstep", "reviewwalkcount", "reviewwalkkeys", "reviewwalkfromdraft", "reviewwalkbase"); err != nil {
			return err
		}
	}
	if c.mode == "step" {
		if _, err := gitW(nil, "config", "branch."+c.rb+".reviewmode", "step"); err != nil {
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
	if err := c.restoreDraft(); err != nil {
		return err
	}
	if _, err := gitW(nil, "branch", "-D", c.saved); err != nil {
		return err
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
	if err := c.walkHuman(); err != nil {
		if sh := c.shellWalk(); sh != nil {
			return sh
		}
		return replyFallback{"salida walk"}
	}
	return nil
}

func (c *contCtx) restoreMeta(keys ...string) error {
	from := "branch." + c.saved + "."
	for _, k := range keys {
		v := c.r.cfg.get(from + k)
		if v == "" {
			continue
		}
		if _, err := gitW(nil, "config", "branch."+c.rb+"."+k, v); err != nil {
			return err
		}
	}
	return nil
}

// checkout es review_open_branch, review_restore_edits y review_stage_open
// para legacy_step=0. Un fallo deshace el checkout antes de morir, como el
// shell; el trap todavía no considera la review abierta.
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
		c.abortOpen()
		return saveFailure{msg: "could not restore your edits", code: 1}
	}
	// Las ediciones ya están: falta el índice y la metadata, que se completan.
	shield()
	if _, err := gitW(nil, "reset", "-q", "--soft", c.lower); err != nil {
		c.abortOpen()
		return saveFailure{msg: "could not stage " + c.rb, code: 1}
	}
	c.opening, c.opened = false, true
	return nil
}

// restoreEdits aplica el parche de tip..saved sobre una copia del índice,
// comprueba que el árbol es el de la review guardada y devuelve esas entradas
// a su versión de tip. El árbol de trabajo se queda con las ediciones.
func (c *contCtx) restoreEdits() error {
	if !c.haveEdits {
		return nil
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
	if _, err := gitEnv(env, c.unstage, "update-index", "--index-info"); err != nil {
		return err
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
		return saveFailure{msg: "could not restore the draft at " + c.liveDraft, code: 1}
	}
	return nil
}

// abortOpen es cancelOpen por un error: una sola vez y sin que la corte una
// señal.
func (c *contCtx) abortOpen() {
	c.opening = false
	release := shield()
	c.cancelOpen()
	release()
}

// cancelOpen es review_cancel_open. Si el árbol ya no es el de tip, la rama
// nueva se conserva y el mensaje es el del shell.
func (c *contCtx) cancelOpen() {
	cur, code, err := git("symbolic-ref", "--quiet", "HEAD")
	curRef := strings.TrimRight(string(cur), "\n")
	if err != nil || code != 0 {
		curRef = ""
	}
	branch := "refs/heads/" + c.rb
	if curRef == branch {
		if !c.restoreCheckout() {
			fmt.Fprintf(os.Stderr, "error: %s was kept because the original checkout could not be safely restored\n", c.rb)
			return
		}
	} else if curRef != c.returnRef || !c.headIs(c.returnOID) {
		fmt.Fprintf(os.Stderr, "error: %s was kept because the checkout changed during the review operation\n", c.rb)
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
	_, err = gitW(nil, back...)
	return err == nil
}

func (c *contCtx) refIs(ref, oid string) bool {
	out, code, err := git("rev-parse", "--verify", "--quiet", ref)
	return err == nil && code == 0 && strings.TrimRight(string(out), "\n") == oid
}

// cleanup es continue_cleanup. No deshace el checkout: el shell sólo avisa
// si la review ya se había abierto, y review_cancel_open corre antes, en el
// propio fallo.
func (c *contCtx) cleanup() { c.guard.run() }

func (c *contCtx) undoContinue() {
	if c.done {
		return
	}
	if c.opening && c.refIs("refs/heads/"+c.rb, c.tip) {
		c.cancelOpen()
	}
	_ = c.rollbackComments()
	c.unlock()
	if c.opened {
		fmt.Fprintf(os.Stderr, "error: resuming %s stopped after checkout; the saved review and its original edits are still available\n", c.src)
	}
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

// shellWalk es sólo el tramo de salida humana. Puede recuperar el cursor; la
// review ya está retomada y no se deshace.
func (c *contCtx) shellWalk() error {
	script := `set -eu
. "${GIT_REVIEW_LIBEXEC:?}/git-review-lib.sh"
cur=$1
src=$2
review_config_init
[ "${_review_config_ready:-0}" -eq 1 ] || { echo 'error: could not read review metadata' >&2; exit 1; }
load_walk_review_meta "$cur"
printf '%s\n' "resumed review of $src — walkthrough entry $walkstep/$total"
show_walk_entry "$walkstep"
`
	cmd := shellCmd("-c", script, "sh", c.rb, c.src)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return saveFailure{code: exit.ExitCode()}
		}
		return saveFailure{code: 1}
	}
	return nil
}

// reply es review_continued_state. Si Go no puede armar el estado, lo pide
// al shell; un fallo de esa lectura no deshace la review.
func (c *contCtx) reply() error {
	out, err := continuedState(c.checkoutPath)
	if err != nil {
		if sh := shellContinuedState(); sh != nil {
			return sh
		}
		return replyFallback{err.Error()}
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

func shellContinuedState() error {
	script := `set -eu
. "${GIT_REVIEW_LIBEXEC:?}/git-review-lib.sh"
set +e
(review_continued_state "")
_reply_status=$?
set -e
if [ "$_reply_status" -ne 0 ]; then
	echo 'note: review resumed; final state could not be read' >&2
fi`
	cmd := shellCmd("-c", script)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return saveFailure{code: exit.ExitCode()}
		}
		return saveFailure{code: 1}
	}
	return nil
}

// gitEnv es gitW con stdin binario. El parche de apply lleva NUL y no puede
// pasar por una cadena.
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
