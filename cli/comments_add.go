package main

// comments_add.go: `git review comments add --document <local|shared>` con
// --text o --stdin, con o sin --porcelain, dentro de una review o
// comparación abierta en el lugar (bin/git-review-verbs/comments y las
// funciones comments_* de git-review-lib.sh que usa add).
//
// Sigue el orden del shell: estado, texto, lock, estado con el lock, guards,
// ubicación, materialización de la sesión, candidato y relectura del estado
// justo antes del rename. Las lecturas se juntan (un rev-parse y una lectura
// de config por cada comments_state; el merge-base de dos OID se reutiliza)
// y los hashes, el contorno de los documentos y el armado de la entrada son
// en proceso. Ante un caso no cubierto vuelve al shell sin haber escrito: si
// ya leyó la stdin, se la pasa al shell; si ya tomó el lock, lo suelta antes.
// Una vez escrito, un error imprime el mensaje del shell y queda en
// `go-error:`.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const addAllowedList = " --document --context --new-context --use-context --path --side --start-line --end-line --start-column --end-column --base --head --base-path --head-path --unversioned --text --stdin --expect-context --expect-document --porcelain "

type addArgs struct {
	porcelain, stdin, newContext, unversioned, hasText                               bool
	context, document, useContext, text, path, side, startLine, endLine              string
	startColumn, endColumn, base, head, basePath, headPath, expectContext, expectDoc string
}

func isCommentsAdd(args []string) bool {
	return len(args) >= 2 && args[0] == "comments" && args[1] == "add"
}

// parseAdd es el bucle de opciones del verbo. ok=false: la forma no entra a Go
// (ayuda, `--`, el editor, una opción que el shell aceptaría por su búsqueda
// de subcadenas). msg es un error de validación con el texto del shell.
func parseAdd(rest []string) (a addArgs, msg string, ok bool) {
	seen := map[string]bool{}
	for i := 0; i < len(rest); i++ {
		opt := rest[i]
		if opt == "-h" || opt == "--help" || opt == "--" {
			return a, "", false
		}
		if !strings.Contains(addAllowedList, " "+opt+" ") {
			return a, "unexpected comments argument: " + opt, true
		}
		if strings.ContainsAny(opt, " \t\n") || !strings.HasPrefix(opt, "--") {
			return a, "", false // aceptada por la subcadena del shell, sin efecto
		}
		if seen[opt] {
			return a, "repeated " + opt, true
		}
		seen[opt] = true
		val := ""
		switch opt {
		case "--porcelain", "--stdin", "--new-context", "--unversioned":
		default:
			i++
			if i >= len(rest) {
				return a, opt + " requires a value", true
			}
			val = rest[i]
			if opt != "--text" && val == "" {
				return a, opt + " requires a nonempty value", true
			}
		}
		switch opt {
		case "--porcelain":
			a.porcelain = true
		case "--stdin":
			a.stdin = true
		case "--new-context":
			a.newContext = true
		case "--unversioned":
			a.unversioned = true
		case "--context":
			if !validToken(val) {
				return a, "invalid comments context token", true
			}
			a.context = val
		case "--use-context":
			if !validToken(val) {
				return a, "invalid comments context token", true
			}
			a.useContext = val
		case "--document":
			a.document = val
		case "--text":
			a.text, a.hasText = val, true
		case "--path":
			a.path = val
		case "--side":
			a.side = val
		case "--start-line":
			a.startLine = val
		case "--end-line":
			a.endLine = val
		case "--start-column":
			a.startColumn = val
		case "--end-column":
			a.endColumn = val
		case "--base":
			a.base = val
		case "--head":
			a.head = val
		case "--base-path":
			a.basePath = val
		case "--head-path":
			a.headPath = val
		case "--expect-context":
			a.expectContext = val
		case "--expect-document":
			a.expectDoc = val
		}
	}
	if a.context != "" && (a.newContext || a.useContext != "") {
		return a, "context options are mutually exclusive", true
	}
	if a.newContext && a.useContext != "" {
		return a, "context options are mutually exclusive", true
	}
	if a.document != "local" && a.document != "shared" {
		return a, "--document requires local or shared", true
	}
	if a.stdin && a.hasText {
		return a, "--text and --stdin are mutually exclusive", true
	}
	if !a.stdin && !a.hasText {
		return a, "", false // el editor de Git queda en el shell
	}
	return a, "", argsPortable(rest)
}

// addExit es un final con el texto y el código del shell.
type addExit struct {
	msg  string // línea completa de stderr, sin el salto final; vacía si no hay
	code int
}

func (e addExit) Error() string { return strings.TrimPrefix(e.msg, "error: ") }

func addErr(code int, format string, args ...any) addExit {
	return addExit{msg: "error: " + fmt.Sprintf(format, args...), code: code}
}

var (
	errStaleContext  = addExit{msg: "error: comments context is stale", code: 4}
	errStaleDocument = addExit{msg: "error: comments document is stale", code: 4}
)

type adder struct {
	a          addArgs
	input      []byte
	stdinRead  bool
	pid        string
	mergeBases map[string]string
	commits    map[string]bool
	ranges     map[string][]string
	parents    map[string]string
	ancestors  map[string]bool
	tipDocs    map[string]*catBlob
	lock       *addLock
	hintRoot   string
	stores     map[string]string // persistenceGitdir por gitdir, para las relecturas
	wrote      bool
	stdout     []byte
	// Estado de la ubicación (cm_loc_* del shell).
	locBase, locHead, locBasePath, locHeadPath, locSide string
	locStart, locEnd, locStartCol, locEndCol            string
	locUnversioned                                      bool
}

func newAdder(a addArgs) *adder {
	return &adder{a: a, pid: strconv.Itoa(os.Getpid()),
		mergeBases: map[string]string{}, commits: map[string]bool{}, ranges: map[string][]string{},
		parents: map[string]string{}, ancestors: map[string]bool{}, tipDocs: map[string]*catBlob{}}
}

func runCommentsAdd(target string, rest []string) {
	a, msg, ok := parseAdd(rest[1:])
	if !ok {
		for _, arg := range rest[1:] {
			if arg == "-h" || arg == "--help" {
				logOutcome(nil)
				fmt.Fprint(os.Stdout, commentsUsage)
				os.Exit(0)
			}
		}
		shellFallback(unsupported{"argumentos de comments add"}, target, rest, nil)
	}
	logTag = "comments add"
	if msg != "" {
		logOutcome(nil)
		fmt.Fprintln(os.Stderr, "error: "+msg)
		os.Exit(1)
	}
	os.Setenv("GIT_NO_LAZY_FETCH", "1")
	ad := newAdder(a)
	err := ad.run()
	ad.unlock()
	var u unsupported
	if errors.As(err, &u) && !ad.wrote {
		if ad.stdinRead {
			shellFallbackStdin(err, target, rest, nil, ad.input)
		}
		shellFallback(err, target, rest, nil)
	}
	code := 0
	if err != nil {
		var e addExit
		if !errors.As(err, &e) {
			e = addExit{msg: "error: git-review-go: " + err.Error(), code: 1}
		}
		code = e.code
		if ad.wrote {
			logOutcome(wroteError{err})
		} else {
			logOutcome(nil)
		}
		if e.msg != "" {
			fmt.Fprintln(os.Stderr, e.msg)
		}
	} else {
		logOutcome(nil)
	}
	if len(ad.stdout) > 0 {
		_, _ = os.Stdout.Write(ad.stdout)
	}
	os.Exit(code)
}

// envGate deja al shell los entornos que cambian el repo, los objetos o la
// carpeta temporal.
func envGate() error {
	if runtime.GOOS != "windows" {
		if t := os.Getenv("TMPDIR"); t != "" {
			if st, err := os.Stat(t); err != nil || !st.IsDir() {
				return unsupported{"TMPDIR no es un directorio"}
			}
		}
	}
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
		"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE",
		"GIT_REVIEW_MANAGED_CHECKOUT", "GIT_REVIEW_LAUNCH_SOURCE", "GIT_REVIEW_LAUNCH_BASE"} {
		if _, set := os.LookupEnv(v); set {
			return unsupported{"variable " + v}
		}
	}
	return nil
}

// run es el case init|add del verbo para add.
func (ad *adder) run() error {
	a := &ad.a
	if err := envGate(); err != nil {
		return err
	}
	if err := injectGate(); err != nil {
		return err
	}
	hint := ""
	if a.stdin && a.porcelain && a.expectDoc == "" && a.context == "" && a.useContext == "" && !a.newContext &&
		validToken(a.expectContext) {
		h, err := ad.lockHint()
		if err != nil {
			return err
		}
		hint = h
	}
	var cm *cmState
	if hint == "" {
		st, err := ad.requireCapture()
		if err != nil {
			return err
		}
		cm = st
	}
	if a.hasText {
		ad.input = []byte(a.text)
	} else {
		data, err := io.ReadAll(os.Stdin)
		ad.input, ad.stdinRead = data, true
		if err != nil {
			return unsupported{"stdin ilegible"}
		}
	}
	if !hasNonSpace(ad.input) {
		if hint != "" {
			if _, err := ad.requireCapture(); err != nil {
				return err
			}
		}
		return nil
	}
	if !plainText(ad.input) {
		return unsupported{"texto del comentario con bytes no cubiertos"}
	}
	if count, _, infence, html := contourScan(commentLines(ad.input)); infence || html || count > 0 {
		if hint != "" {
			if _, err := ad.requireCapture(); err != nil {
				return err
			}
		}
		return addErr(1, "fence or quote reserved headings and close code or HTML containers in the comment text")
	}
	if a.expectDoc != "" {
		if err := ad.expectDocument(cm); err != nil {
			return err
		}
	}
	initialPreparation := false
	var initialGuard, lockContext, lockRoot string
	if hint != "" {
		initialGuard, lockContext = a.expectContext, hint
		lockRoot = ad.hintRoot
	} else {
		initialGuard = cm.guard
		if cm.session != "" && !ad.provisional(cm) {
			initialPreparation = true
		}
		lockContext = firstNonEmpty(a.useContext, a.context, cm.context, cm.guard)
		lockRoot = cm.root()
	}
	if err := ad.takeLock(lockRoot, lockContext); err != nil {
		return err
	}
	st, err := ad.load()
	if err != nil {
		return err
	}
	cm = st
	if hint != "" && (cm.session == "" || ad.provisional(cm) || ad.lock.path != cm.root()+"/locks/"+cm.context+".lock") {
		return errStaleContext
	}
	if initialGuard != "" && initialGuard != cm.guard {
		return errStaleContext
	}
	if hint == "" && a.expectContext != "" && a.expectContext != cm.guard {
		return errStaleContext
	}
	if !cm.allow(a.document) {
		return addErr(2, "%s comments cannot be created in this session", a.document)
	}
	initialCapture := cm.captureGuard
	var beforeGuard string
	var beforeConfig []string
	if a.porcelain {
		g, err := ad.reviewGuard(cm)
		if err != nil {
			return unsupported{"guard de la review: " + err.Error()}
		}
		beforeGuard, beforeConfig = g, append([]string(nil), cm.cfg.records...)
		// La respuesta se arma después de escribir: lo que no cubre tiene que
		// verse antes, con el estado de ahora.
		var dry porcelain
		probe := *cm
		if probe.context != "" {
			if err := probe.emitStatus(&dry, "", false); err != nil {
				return unsupported{"comments status: " + err.Error()}
			}
		}
	}
	if err := ad.captureLocation(cm); err != nil {
		return err
	}
	for _, doc := range []string{"local", "shared"} {
		if err := plainDocument(cm.dir + "/" + doc + ".md"); err != nil {
			return err
		}
	}
	sessionBefore := cm.session
	if ad.provisional(cm) {
		sessionBefore = ""
	}
	if err := ad.materialize(cm); err != nil {
		return err
	}
	target := cm.dir + "/" + a.document + ".md"
	revision, err := cm.revision(target)
	if err != nil {
		return ad.afterWrite(err)
	}
	materialized := cm.session
	if ad.lock.path != cm.root()+"/locks/"+cm.context+".lock" {
		ad.unlock()
		if err := ad.takeLock(cm.root(), cm.context); err != nil {
			return ad.afterWrite(err)
		}
		sessionBefore = ""
	}
	if sessionBefore == "" || sessionBefore != materialized {
		st, err := ad.load()
		if err != nil {
			return ad.afterWrite(err)
		}
		if st.session != materialized || st.captureGuard != initialCapture {
			return ad.afterWrite(errStaleContext)
		}
		rev, err := st.revision(target)
		if err != nil {
			return ad.afterWrite(err)
		}
		if rev != revision {
			return ad.afterWrite(errStaleDocument)
		}
		cm = st
	}
	if initialPreparation && a.expectDoc != "" && a.expectDoc != revision {
		return ad.afterWrite(errStaleDocument)
	}
	final, err := ad.appendEntry(cm, target, revision)
	if err != nil {
		return ad.afterWrite(err)
	}
	if a.porcelain {
		if beforeGuard != "" {
			if reply, ok := ad.reply(final, beforeGuard, beforeConfig); ok {
				ad.stdout = reply
			}
		}
	} else {
		ad.stdout = []byte(target + "\n")
	}
	return nil
}

// expectDocument compara --expect-document antes del lock: sin sesión el único
// documento posible es el ausente.
func (ad *adder) expectDocument(cm *cmState) error {
	want := ad.a.expectDoc
	if want == "" || (cm.dir == "" && want == "absent") {
		return nil
	}
	if cm.dir == "" {
		return errStaleDocument
	}
	rev, err := cm.revision(cm.dir + "/" + ad.a.document + ".md")
	if err != nil {
		return err
	}
	if rev != want {
		return errStaleDocument
	}
	return nil
}

// injectGate: Go imita los envoltorios de prueba sólo en el lock, el
// candidato y el rename. Uno que cortaría otra operación del shell (el archivo
// temporal del texto, rm, cp, git...) deja el caso al shell.
func injectGate() error {
	for _, op := range injectWrappers() {
		switch op {
		case "mkdir", "mktemp", "cat", "tail", "mv":
		default:
			return unsupported{"operación falseada: " + op}
		}
	}
	tmp := os.Getenv("TMPDIR")
	if tmp == "" {
		tmp = "/tmp"
	}
	for _, op := range []string{"mktemp", "cat", "tail"} {
		if injectMatches(op, tmp+"/git-review-comment.XXXXXX", tmp+"/git-review-comment.a1B2c3") {
			return unsupported{"operación falseada sobre el texto: " + op}
		}
	}
	return nil
}

// afterWrite: con algo ya escrito, un caso no cubierto no puede volver al
// shell. El mensaje es el de Go; los errores conocidos ya traen el del shell.
func (ad *adder) afterWrite(err error) error {
	var u unsupported
	if ad.wrote && errors.As(err, &u) {
		return addExit{msg: "error: git-review-go: " + u.why, code: 1}
	}
	return err
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// provisional: la sesión de un start que todavía no eligió contexto.
func (ad *adder) provisional(cm *cmState) bool {
	return cm.session != "" && cm.provisional
}

// requireCapture es require_capture_state: estado, sesión activa y destino.
func (ad *adder) requireCapture() (*cmState, error) {
	cm, err := ad.load()
	if err != nil {
		return nil, err
	}
	if !cm.active {
		if ad.a.expectContext != "" && ad.a.expectContext != cm.guard {
			return nil, errStaleContext
		}
		return nil, addErr(2, "comments capture requires an active review or compare")
	}
	if !cm.allow(ad.a.document) {
		return nil, addErr(2, "%s comments cannot be created in this session", ad.a.document)
	}
	return cm, nil
}

// lockHint es comments_add_lock_hint: el contexto de la config sólo para
// encontrar su lock. "" si no hay pista.
func (ad *adder) lockHint() (string, error) {
	out, code, err := git("rev-parse", "--absolute-git-dir", "--symbolic-full-name", "HEAD")
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", nil
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	ref := lines[len(lines)-1]
	if !strings.HasPrefix(ref, "refs/heads/review/") || len(lines) < 2 {
		return "", nil
	}
	gitdir := strings.Join(lines[:len(lines)-1], "\n")
	root := gitdir + "/review-comments"
	for _, d := range []string{root + "/contexts", root + "/sessions"} {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			return "", nil
		}
	}
	val, code, err := git("config", "--get", "branch."+strings.TrimPrefix(ref, "refs/heads/")+".reviewcommentscontext")
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", nil
	}
	ctx := strings.TrimRight(string(val), "\n")
	if !validToken(ctx) {
		return "", nil
	}
	ad.hintRoot = root
	return ctx, nil
}

// ── comments_state ──────────────────────────────────────────────────────────

type catBlob struct {
	oid, kind string
	data      []byte
}

// load es comments_state con un snapshot nuevo de config: un rev-parse y
// una lectura de config, más lo que el modo pide.
func (ad *adder) load() (*cmState, error) {
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-toplevel", "--show-object-format",
		"--git-common-dir", "HEAD", "--symbolic-full-name", "HEAD", "--abbrev-ref", "HEAD")
	if err != nil || code != 0 {
		return nil, unsupported{"rev-parse"}
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 7 {
		return nil, unsupported{"rev-parse inesperado"}
	}
	absGit, top, format, common, head, full, abbrev := lines[0], lines[1], lines[2], lines[3], lines[4], lines[5], lines[6]
	if format != "sha1" && format != "sha256" {
		return nil, unsupported{"formato de objetos " + format}
	}
	cur := ""
	if name, ok := strings.CutPrefix(full, "refs/heads/"); ok {
		cur = name
		if abbrev != name {
			return nil, unsupported{"nombre de rama ambiguo"}
		}
	} else if full != "HEAD" {
		return nil, unsupported{"HEAD no es una rama"}
	}
	if !filepath.IsAbs(common) {
		if wd, err := os.Getwd(); err == nil {
			common = filepath.Join(wd, common)
		}
	}
	if err := replaceRefsFree(common); err != nil {
		return nil, err
	}
	if ad.stores == nil {
		ad.stores = map[string]string{}
	}
	store, ok := ad.stores[absGit]
	if !ok {
		var err error
		if store, err = persistenceGitdir(absGit); err != nil {
			return nil, err
		}
		ad.stores[absGit] = store
	}
	cm := &cmState{gitdir: store, actual: absGit, top: top, format: format, head: head, branch: cur,
		identity: "fresh", scope: "result", mode: "whole", kind: "review"}
	if !cm.store().safeCommentsPath(cm.root()) {
		return nil, unsupported{"ruta de comentarios insegura"}
	}
	cfgOut, code, err := git("config", "--null", "--get-regexp", `^(branch\..*\.review|reviewworkflow\.remote$)`)
	if err != nil {
		return nil, err
	}
	if code != 0 && code != 1 {
		return nil, unsupported{"config falló"}
	}
	cfg := &config{values: map[string]string{}}
	remote, remoteSet := "", false
	for _, entry := range bytes.Split(cfgOut, []byte{0}) {
		nl := bytes.IndexByte(entry, '\n')
		if nl < 0 {
			continue
		}
		key, val := string(entry[:nl]), entry[nl+1:]
		if key == "reviewworkflow.remote" {
			remote, remoteSet = strings.TrimRight(string(val), "\n"), true
			continue
		}
		if branchReviewKey.MatchString(key) {
			cfg.add(key, val)
		}
	}
	if !remoteSet || remote == "" {
		remote = "origin"
	}
	cm.cfg, cm.remote = cfg, remote
	if !strings.HasPrefix(cur, "review/") {
		if err := cm.repositoryState(); err != nil {
			return nil, err
		}
		return cm, nil
	}
	prefix := "branch." + cur + "."
	cm.source, cm.tip = cfg.get(prefix+"reviewsource"), cfg.get(prefix+"reviewtip")
	if cm.source == "" || cm.tip == "" || cfg.get(prefix+"reviewworkspacefinish") != "" {
		return nil, unsupported{"review sin captura de comentarios"}
	}
	cm.active = true
	if err := ad.loadActive(cm); err != nil {
		return nil, err
	}
	return cm, nil
}

// replaceRefsFree: cat-file --batch-check y cat-file -t podrían no resolver
// igual un objeto reemplazado. Con refs de reemplazo, al shell.
func replaceRefsFree(common string) error {
	if _, err := os.Stat(common + "/reftable"); err == nil {
		return unsupported{"reftable"}
	}
	if ents, err := os.ReadDir(common + "/refs/replace"); err == nil && len(ents) > 0 {
		return unsupported{"refs de reemplazo"}
	}
	if raw, err := os.ReadFile(common + "/packed-refs"); err == nil && bytes.Contains(raw, []byte(" refs/replace/")) {
		return unsupported{"refs de reemplazo"}
	}
	return nil
}

func (ad *adder) loadActive(cm *cmState) error {
	if !validToken(cm.tip) {
		return addErr(1, "comments capture tip is not a full object ID")
	}
	prefix := "branch." + cm.branch + "."
	cfg := cm.cfg
	cm.scope, cm.label = "active", cm.source
	if mode := cfg.get(prefix + "reviewmode"); mode != "" {
		cm.mode = mode
	}
	cm.target = cfg.get(prefix + "reviewbase")
	lower := cm.head
	if cfg.get(prefix+"reviewreadonly") == "1" {
		cm.kind = "compare"
		cm.fullBase = firstNonEmpty(cfg.get(prefix+"reviewstart"), lower)
	} else if cm.target != "" {
		baseRef := firstNonEmpty(cfg.get(prefix+"reviewbasecommit"), cm.target)
		ok, err := ad.isCommit(baseRef)
		if err != nil {
			return err
		}
		if !ok {
			baseRef = cm.remote + "/" + cm.target
		}
		mb, err := ad.mergeBase(baseRef, cm.tip)
		if err != nil {
			return err
		}
		cm.fullBase = mb
	}
	cm.checkoutBase, cm.checkoutHead = lower, cm.tip
	cm.captureBase, cm.captureHead = lower, cm.tip
	switch cm.mode {
	case "step":
		if err := ad.loadStep(cm, prefix); err != nil {
			return err
		}
	case "walk":
		cm.cursor = cfg.get(prefix + "reviewwalkstep")
	}
	cm.phase = cfg.get(prefix + "reviewresume")
	if cm.phase == "conflict" {
		cm.captureBase, cm.captureHead, cm.checkoutBase, cm.checkoutHead = "", "", "", ""
	}
	cm.session = cfg.get(prefix + "reviewcommentssession")
	cm.context = cfg.get(prefix + "reviewcommentscontext")
	cm.owner = cfg.get(prefix + "reviewcommentsowner")
	if cm.owner != "" && cm.owner != cm.gitdir {
		return addErr(1, "comments session belongs to another gitdir")
	}
	if cm.session == "" && (cm.context != "" || cm.owner != "") {
		return addErr(1, "comments session ownership metadata is incomplete")
	}
	if cm.session != "" {
		if !validToken(cm.session) || (cm.context != "" && !validToken(cm.context)) {
			return addErr(1, "invalid comments context token")
		}
		cm.dir = cm.root() + "/sessions/" + cm.session
		fields, err := cm.store().manifestFields(cm.dir + "/manifest")
		if err != nil {
			if isCustody(err) {
				return addErr(1, custodyMsg)
			}
			return err
		}
		if fields["session"] != cm.session || fields["context"] != cm.context ||
			fields["owner_gitdir"] != cm.gitdir || fields["custodian"] != cm.branch {
			return addErr(1, custodyMsg)
		}
		if cm.fullBase != "" {
			fb, err := cm.field(cm.dir+"/manifest", "full_base")
			if err != nil {
				if isCustody(err) {
					return addErr(1, custodyMsg)
				}
				return err
			}
			cm.fullBase = fb
		}
		if cm.context != "" {
			cm.identity = "resolved"
		} else {
			cm.provisional = true
			if err := ad.resolve(cm); err != nil {
				return err
			}
		}
	} else if err := ad.resolve(cm); err != nil {
		return err
	}
	cm.captureGuard = cm.signature()
	cm.guard = nulHash(cm.format, cm.captureGuard, cm.context, cm.session, cm.owner)
	if cm.session == "" && cm.identity == "resolved" {
		cm.dir = cm.root() + "/sessions/" + cm.guard
	}
	return nil
}

func (ad *adder) loadStep(cm *cmState, prefix string) error {
	checkout, _ := cm.cfg.lookup(prefix + "reviewstep")
	cm.cursor = checkout
	if v, ok := cm.cfg.lookup(prefix + "reviewreadstep"); ok {
		cm.cursor = v
	}
	start := cm.cfg.get(prefix + "reviewstart")
	commits, err := ad.stepRange(start, cm.tip)
	if err != nil {
		return err
	}
	cm.captureBase, cm.captureHead = "", ""
	n, err := stepLine(cm.cursor)
	if err != nil {
		return err
	}
	if n > 0 && n <= len(commits) {
		cm.captureHead = commits[n-1]
		p, err := ad.parent(cm.captureHead)
		if err != nil {
			return err
		}
		cm.captureBase = p
	}
	if checkout == "tip" {
		return nil
	}
	m, err := stepLine(checkout)
	if err != nil {
		return err
	}
	cm.checkoutHead = ""
	if m > 0 && m <= len(commits) {
		cm.checkoutHead = commits[m-1]
	}
	return nil
}

// Lecturas que no cambian mientras los argumentos sean OID completos.

func (ad *adder) isCommit(ref string) (bool, error) {
	if v, ok := ad.commits[ref]; ok {
		return v, nil
	}
	ok, err := commitExists(ref)
	if err != nil {
		return false, err
	}
	if validToken(ref) {
		ad.commits[ref] = ok
	}
	return ok, nil
}

func (ad *adder) mergeBase(a, b string) (string, error) {
	key := a + "\x00" + b
	if v, ok := ad.mergeBases[key]; ok {
		return v, nil
	}
	out, code, err := git("merge-base", a, b)
	if err != nil {
		return "", err
	}
	v := ""
	if code == 0 {
		v = strings.TrimRight(string(out), "\n")
	}
	if validToken(a) && validToken(b) {
		ad.mergeBases[key] = v
	}
	return v, nil
}

func (ad *adder) isAncestor(a, b string) (bool, error) {
	key := a + "\x00" + b
	if v, ok := ad.ancestors[key]; ok {
		return v, nil
	}
	_, code, err := git("merge-base", "--is-ancestor", a, b)
	if err != nil {
		return false, err
	}
	if validToken(a) && validToken(b) {
		ad.ancestors[key] = code == 0
	}
	return code == 0, nil
}

func (ad *adder) stepRange(start, tip string) ([]string, error) {
	key := start + "\x00" + tip
	if v, ok := ad.ranges[key]; ok {
		return v, nil
	}
	ok, err := ad.isCommit(start)
	if err != nil {
		return nil, err
	}
	var commits []string
	if ok {
		out, code, err := git("rev-list", "--reverse", "--first-parent", "--no-merges", start+".."+tip)
		if err != nil || code != 0 {
			return nil, unsupported{"rev-list de step"}
		}
		commits = nonEmptyLines(string(out))
	}
	if validToken(start) && validToken(tip) {
		ad.ranges[key] = commits
	}
	return commits, nil
}

func (ad *adder) parent(commit string) (string, error) {
	if v, ok := ad.parents[commit]; ok {
		return v, nil
	}
	out, code, err := git("rev-parse", "--verify", commit+"^")
	if err != nil {
		return "", err
	}
	v := ""
	if code == 0 {
		v = firstLine(out)
	}
	ad.parents[commit] = v
	return v, nil
}

// commentsDocs lee .review/comments.md de cada revisión con un cat-file
// --batch: id, tipo y bytes, como git rev-parse --verify y git show.
func (ad *adder) commentsDocs(revs ...string) (map[string]*catBlob, error) {
	res := map[string]*catBlob{}
	var ask []string
	for _, rev := range revs {
		if rev == "" {
			continue
		}
		if !validToken(rev) {
			return nil, unsupported{"revisión de comentarios no cubierta"}
		}
		if b, ok := ad.tipDocs[rev]; ok {
			res[rev] = b
		} else if !contains(ask, rev) {
			ask = append(ask, rev)
		}
	}
	if len(ask) == 0 {
		return res, nil
	}
	var in strings.Builder
	for _, rev := range ask {
		in.WriteString(rev + ":.review/comments.md\n")
	}
	cmd := gitCmd("cat-file", "--batch")
	cmd.Stdin = strings.NewReader(in.String())
	out, err := cmd.Output()
	if err != nil {
		return nil, unsupported{"cat-file --batch"}
	}
	for _, rev := range ask {
		nl := bytes.IndexByte(out, '\n')
		if nl < 0 {
			return nil, unsupported{"cat-file --batch inesperado"}
		}
		header := string(out[:nl])
		out = out[nl+1:]
		if strings.HasSuffix(header, " missing") {
			ad.tipDocs[rev] = nil
			res[rev] = nil
			continue
		}
		f := strings.Fields(header)
		if len(f) != 3 || !validToken(f[0]) {
			return nil, unsupported{"cat-file --batch inesperado"}
		}
		size, err := strconv.Atoi(f[2])
		if err != nil || size+1 > len(out) || out[size] != '\n' {
			return nil, unsupported{"cat-file --batch inesperado"}
		}
		if f[1] != "blob" {
			return nil, unsupported{".review/comments.md no es un blob"}
		}
		b := &catBlob{oid: f[0], kind: f[1], data: append([]byte(nil), out[:size]...)}
		out = out[size+1:]
		ad.tipDocs[rev] = b
		res[rev] = b
	}
	return res, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// resolve es comments_context_resolve, incluida la continuidad por
// merge-base contra los contextos guardados.
func (ad *adder) resolve(cm *cmState) error {
	cm.context, cm.identity, cm.seed, cm.candidates = "", "fresh", false, nil
	if cm.fullBase == "" {
		cm.identity = "ambiguous"
		return nil
	}
	portable := ""
	if cm.kind == "review" {
		docs, err := ad.commentsDocs(cm.tip, cm.fullBase)
		if err != nil {
			return err
		}
		tipM, baseM, tipBlob, baseBlob := "", "", "", ""
		if b := docs[cm.tip]; b != nil {
			if !plainText(b.data) {
				return unsupported{"comments.md con bytes no cubiertos"}
			}
			tipM, tipBlob = contourMarker(commentLines(b.data)), b.oid
		}
		if b := docs[cm.fullBase]; b != nil {
			if !plainText(b.data) {
				return unsupported{"comments.md con bytes no cubiertos"}
			}
			baseM, baseBlob = contourMarker(commentLines(b.data)), b.oid
		}
		if tipM != "" && !validToken(tipM) {
			cm.identity = "ambiguous"
			return nil
		}
		if tipM != "" && tipM != baseM {
			portable = tipM
		}
		if tipBlob != "" && tipBlob != baseBlob && (tipM == "" || portable != "") {
			cm.seed = true
		}
	}
	dir := cm.root() + "/contexts"
	if !cm.store().safeCommentsPath(dir) {
		return unsupported{"ruta de comentarios insegura"}
	}
	ents, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return unsupported{"contextos de comentarios ilegibles"}
	}
	continuation, count, incompatible := "", 0, false
	for _, e := range ents {
		token := e.Name()
		if strings.HasPrefix(token, ".") || !existsOrLink(dir+"/"+token+"/manifest") {
			continue
		}
		if !validToken(token) {
			return unsupported{"token de comentarios inválido"}
		}
		man := dir + "/" + token + "/manifest"
		kind, err := cm.field(man, "kind")
		if err != nil {
			return err
		}
		source, err := cm.field(man, "source")
		if err != nil {
			return err
		}
		target, err := cm.field(man, "target")
		if err != nil {
			return err
		}
		if token != portable && (kind != cm.kind || source != cm.source || target != cm.target) {
			continue
		}
		last, err := cm.field(man, "last_tip")
		if err != nil {
			return err
		}
		full, err := cm.field(man, "full_base")
		if err != nil {
			return err
		}
		retained, err := cm.resultDir(token)
		if err != nil {
			return err
		}
		if retained != "" {
			rt, err := cm.field(retained+"/manifest", "last_tip")
			if err != nil {
				return err
			}
			rb, err := cm.field(retained+"/manifest", "full_base")
			if err != nil {
				return err
			}
			if rt != "" {
				last = rt
			}
			if rb != "" {
				full = rb
			}
		}
		if kind != cm.kind {
			cm.candidates = append(cm.candidates, token)
			incompatible = true
			continue
		} else if cm.kind == "compare" {
			if last != cm.tip || full != cm.fullBase {
				continue
			}
		} else {
			anc, err := ad.isAncestor(last, cm.fullBase)
			if err != nil {
				return err
			}
			if anc {
				continue
			}
		}
		cm.candidates = append(cm.candidates, token)
		cont := cm.kind == "compare"
		if !cont {
			anc, err := ad.isAncestor(last, cm.tip)
			if err != nil {
				return err
			}
			cont = anc
		}
		if cont {
			continuation = token
			count++
		} else {
			incompatible = true
		}
	}
	switch {
	case portable != "":
		cm.context, cm.identity = portable, "resolved"
		if incompatible || count > 1 || (count == 1 && continuation != portable) {
			cm.context, cm.identity = "", "ambiguous"
		}
	case count == 1 && !incompatible:
		cm.context, cm.identity = continuation, "resolved"
	case count > 0 || incompatible:
		cm.identity = "ambiguous"
	}
	return nil
}

func (ad *adder) reviewGuard(cm *cmState) (string, error) {
	r := &review{gitdir: cm.actualGitdir(), format: cm.format, head: cm.head, cur: cm.branch, cfg: cm.cfg}
	return r.guardToken()
}

// ── Lock ────────────────────────────────────────────────────────────────────

type addLock struct {
	path, root, parent         string
	rootCreated, parentCreated bool
	guard                      *undo
}

// takeLock es comments_lock. Un lock ocupado no limpia los padres: el trap
// del shell sólo los quita si el lock llegó a ser suyo.
func (ad *adder) takeLock(root, name string) error {
	if !validToken(name) {
		return addErr(1, "invalid comments context token")
	}
	l := &addLock{path: root + "/locks/" + name + ".lock", root: root, parent: root + "/locks"}
	if _, err := os.Stat(root); err != nil {
		l.rootCreated = true
	}
	if _, err := os.Stat(l.parent); err != nil {
		l.parentCreated = true
	}
	l.guard = armUndo(ad.unlock)
	defer func() {
		if ad.lock == nil {
			l.guard.disarm()
		}
	}()
	s := &saveCtx{cmRoot: root}
	if !s.safeCommentsPath(l.path + "/owner") {
		if !ad.wrote {
			return unsupported{"ruta de comentarios insegura"}
		}
		return addErr(1, "unsafe comments path: %s", l.path+"/owner")
	}
	if injectArgs("mkdir", "-p", l.parent) != nil {
		return addErr(1, "could not create comments lock directory")
	}
	if err := os.MkdirAll(l.parent, 0o777); err != nil {
		return addErr(1, "could not create comments lock directory")
	}
	if injectArgsTo(io.Discard, "mkdir", l.path) != nil {
		return addErr(1, "comments context is locked")
	}
	if err := os.Mkdir(l.path, 0o777); err != nil {
		return addErr(1, "comments context is locked")
	}
	owner := "pid\t" + ad.pid + "\nowner_gitdir\t" + strings.TrimSuffix(root, "/review-comments") + "\n"
	if err := os.WriteFile(l.path+"/owner", []byte(owner), 0o666); err != nil {
		_ = os.Remove(l.path)
		return addErr(1, "could not record comments lock owner")
	}
	ad.lock = l
	return nil
}

// unlock es comments_unlock: sólo un lock con este pid; después, los padres
// que creó.
func (ad *adder) unlock() {
	l := ad.lock
	if l == nil {
		return
	}
	ad.lock = nil
	l.guard.disarm()
	lst, err1 := os.Lstat(l.path)
	ost, err2 := os.Lstat(l.path + "/owner")
	link := (err1 == nil && lst.Mode()&os.ModeSymlink != 0) || (err2 == nil && ost.Mode()&os.ModeSymlink != 0)
	if !link {
		s := &saveCtx{cmRoot: l.root}
		if pid, err := s.manifestField(l.path+"/owner", "pid"); err == nil && pid == ad.pid {
			_ = os.Remove(l.path + "/owner")
			_ = os.Remove(l.path)
		}
	}
	if l.parentCreated {
		_ = os.Remove(l.parent)
	}
	if l.rootCreated {
		_ = os.Remove(l.root)
	}
}

// ── Ubicación ───────────────────────────────────────────────────────────────

// captureLocation es comments_capture_location: validación de argumentos,
// rangos, nombres con renombre y la marca unversioned.
func (ad *adder) captureLocation(cm *cmState) error {
	a := &ad.a
	if cm.phase == "conflict" && a.path+a.basePath+a.headPath+a.side+a.startLine+a.endLine+a.startColumn+a.endColumn != "" {
		return addErr(1, "only general comments can be captured during a finish conflict")
	}
	ad.locBase, ad.locHead = a.base, a.head
	ad.locBasePath, ad.locHeadPath = a.basePath, a.headPath
	ad.locSide, ad.locStart, ad.locEnd = a.side, a.startLine, a.endLine
	ad.locStartCol, ad.locEndCol = a.startColumn, a.endColumn
	ad.locUnversioned = a.unversioned
	for _, v := range []string{a.startLine, a.endLine, a.startColumn, a.endColumn, a.side} {
		for i := 0; i < len(v); i++ {
			// Los dos puntos pasan el case del shell y caen en una comparación
			// de cadenas de awk que depende de la locale.
			if v[i] >= 0x80 || v[i] == ':' {
				return unsupported{"coordenada no cubierta"}
			}
		}
	}
	if (a.base != "") != (a.head != "") {
		return addErr(1, "--base and --head must be provided together")
	}
	if (a.startLine != "") != (a.endLine != "") {
		return addErr(1, "start and end lines must be provided together")
	}
	if ad.locSide != "" && ad.locSide != "base" && ad.locSide != "head" {
		return addErr(1, "comment side must be base or head")
	}
	if a.startLine != "" {
		if !digitsPair(a.startLine, a.endLine) {
			return addErr(1, "comment lines must be positive integers")
		}
		if !positiveLE(a.startLine, a.endLine) || ad.locSide == "" {
			return addErr(1, "comment range must be positive, ordered and have a side")
		}
	}
	if a.startColumn+a.endColumn != "" {
		if !digitsPair(a.startColumn, a.endColumn) {
			return addErr(1, "start and end columns must be positive integers provided together")
		}
		if a.startLine == "" || !positiveLE("1", a.startColumn) || !positiveLE("1", a.endColumn) {
			return addErr(1, "comment columns require a line range and positive coordinates")
		}
		if positiveLE(a.endLine, a.startLine) && positiveLE(a.endColumn, a.startColumn) {
			return addErr(1, "comment selection must be nonempty and ordered")
		}
	}
	if a.base == "" {
		if a.path+a.headPath != "" && ad.locSide != "base" {
			ad.locBase, ad.locHead = cm.checkoutBase, cm.checkoutHead
		} else {
			ad.locBase, ad.locHead = cm.captureBase, cm.captureHead
		}
	}
	// Una sola consulta para los tipos de las referencias y los nombres.
	var ask []string
	if ad.locBase != "" && ad.locHead != "" {
		for _, obj := range []string{ad.locBase, ad.locHead} {
			if validToken(obj) {
				ask = append(ask, obj)
			}
		}
	}
	pathsKnown := a.path != "" && ad.locBase != "" && ad.locHead != ""
	if pathsKnown && validToken(ad.locBase) && validToken(ad.locHead) && plainPath(a.path) && !strings.ContainsAny(a.path, "\t\r\n") {
		ask = append(ask, ad.locBase+":"+a.path, ad.locHead+":"+a.path)
	}
	info, err := batchCheck(ask)
	if err != nil {
		return err
	}
	if ad.locBase != "" && ad.locHead != "" {
		for _, obj := range []string{ad.locBase, ad.locHead} {
			if !validToken(obj) {
				return addErr(1, "comment references must be full object IDs")
			}
			if t := info[obj].kind; t != "commit" && t != "tree" {
				return addErr(1, "comment reference is not an available commit or tree")
			}
		}
	}
	for _, p := range []string{a.path, a.basePath, a.headPath} {
		if p == "" {
			continue
		}
		q := p + "/"
		if strings.HasPrefix(q, "/") || strings.Contains(q, "/../") || strings.HasPrefix(q, "../") ||
			strings.Contains(q, "/./") || strings.HasPrefix(q, "./") || strings.Contains(q, "//") {
			return addErr(1, "comment path must be relative to the repository root")
		}
		if strings.ContainsAny(p, "\t\r\n") {
			return addErr(1, "comment path cannot be represented in porcelain")
		}
		if !plainPath(p) {
			return unsupported{"ruta con bytes no cubiertos"}
		}
	}
	if a.path != "" {
		if ad.locBase == "" || ad.locHead == "" {
			return addErr(1, "code location has no resolved capture range")
		}
		name := strings.TrimPrefix(a.path, bom)
		out, errOut, code, err := gitErr("-c", "core.quotePath=false", "diff", "--name-status", ad.locBase, ad.locHead)
		if err != nil || code != 0 || len(errOut) > 0 {
			return unsupported{"diff --name-status con avisos"}
		}
		if bytes.IndexByte(out, '"') >= 0 || bytes.IndexByte(out, 0) >= 0 || !utf8.Valid(out) {
			return unsupported{"diff con rutas citadas"}
		}
		if looksNumeric(name) {
			return unsupported{"ruta que awk compararía como número"}
		}
		var renamed []string
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Split(line, "\t")
			if len(f) < 3 || !strings.HasPrefix(f[0], "R") {
				continue
			}
			if looksNumeric(f[1]) || looksNumeric(f[2]) {
				return unsupported{"ruta que awk compararía como número"}
			}
			if f[1] == name || f[2] == name {
				renamed = append(renamed, f[1], f[2])
			}
		}
		if len(renamed) > 0 {
			ad.locBasePath, ad.locHeadPath = renamed[0], renamed[1]
		} else {
			if info[ad.locBase+":"+a.path].kind != "" {
				ad.locBasePath = a.path
			}
			if info[ad.locHead+":"+a.path].kind != "" {
				ad.locHeadPath = a.path
			}
			if ad.locUnversioned && ad.locHeadPath == "" {
				ad.locHeadPath = a.path
			}
		}
		if ad.locBasePath+ad.locHeadPath == "" {
			return addErr(1, "comment path is absent from the captured range; use --unversioned for a working file")
		}
	}
	if ad.locSide != "" {
		sel := ad.locHeadPath
		if ad.locSide == "base" {
			sel = ad.locBasePath
		}
		if sel == "" {
			return addErr(1, "comment side requires a path on the selected side")
		}
	}
	if a.base == "" && ad.locHeadPath != "" && ad.locSide != "base" {
		if err := ad.markUnversioned(cm, info); err != nil {
			return err
		}
	}
	if ad.locStart != "" {
		sel, ref := ad.locHeadPath, ad.locHead
		if ad.locSide == "base" {
			sel, ref = ad.locBasePath, ad.locBase
		}
		if sel == "" {
			return addErr(1, "comment lines require a path on the selected side")
		}
		if !ad.locUnversioned {
			blob, err := catBlobOf(ref + ":" + sel)
			if err != nil {
				return err
			}
			if ad.locStartCol != "" {
				if !validSelection(blob, ad.locStart, ad.locStartCol, ad.locEnd, ad.locEndCol) {
					return addErr(1, "comment selection exceeds the captured blob")
				}
			} else if !positiveLE(ad.locEnd, strconv.Itoa(awkLines(blob))) {
				return addErr(1, "comment line range exceeds the captured blob")
			}
		}
	}
	return nil
}

// markUnversioned: un archivo del trabajo que difiere del blob (salvo la
// conversión EOL de Git) nunca se atribuye al blob histórico.
func (ad *adder) markUnversioned(cm *cmState, known map[string]objInfo) error {
	hp := ad.locHeadPath
	if !plainPath(hp) || strings.ContainsAny(hp, "\t\r\n") || cm.top == "" || !validToken(ad.locHead) {
		return unsupported{"ruta con bytes no cubiertos"}
	}
	name := ad.locHead + ":" + hp
	info, asked := known[name]
	if !asked {
		more, err := batchCheck([]string{name})
		if err != nil {
			return err
		}
		info = more[name]
	}
	blob := info.oid
	file := cm.top + "/" + hp
	work := ""
	if st, err := os.Lstat(file); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return unsupported{"archivo del trabajo es un enlace"}
		}
		if st.Mode().IsRegular() {
			raw, err := os.ReadFile(file)
			if err != nil {
				return unsupported{"archivo del trabajo ilegible"}
			}
			work = blobID(cm.format, raw)
		} else if !st.IsDir() {
			return unsupported{"archivo del trabajo especial"}
		}
	}
	if blob != work {
		out, errOut, code, err := gitErr("check-attr", "-z", "filter", "ident", "working-tree-encoding", "--", hp)
		if err != nil || code != 0 || len(errOut) > 0 {
			return unsupported{"check-attr"}
		}
		f := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		if len(f) != 9 {
			return unsupported{"check-attr inesperado"}
		}
		eolOnly := true
		for i := 2; i < len(f); i += 3 {
			if f[i] != "unspecified" && f[i] != "unset" {
				eolOnly = false
			}
		}
		if eolOnly {
			out, code, err := git("-c", "core.safecrlf=false", "hash-object", "--path="+hp, "--", file)
			if err != nil {
				return err
			}
			work = ""
			if code == 0 {
				work = strings.TrimRight(string(out), "\n")
			}
		}
	}
	if blob != work {
		ad.locUnversioned = true
	}
	return nil
}

type objInfo struct{ oid, kind string }

// gitErr es git() con el stderr aparte: el shell no lo silencia en esas
// llamadas, así que un aviso de git cambiaría su salida.
func gitErr(args ...string) (out, errOut []byte, code int, err error) {
	cmd := gitCmd(args...)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return o.Bytes(), e.Bytes(), exit.ExitCode(), nil
	}
	if err != nil {
		return nil, nil, -1, err
	}
	return o.Bytes(), e.Bytes(), 0, nil
}

// looksNumeric: awk compara como números dos campos que lo parecen ("1" y
// "01" son iguales).
func looksNumeric(s string) bool {
	_, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil
}

// batchCheck: `git cat-file --batch-check` de varios nombres. Cada nombre
// pedido queda en el mapa; tipo e id vacíos si falta.
func batchCheck(names []string) (map[string]objInfo, error) {
	res := map[string]objInfo{}
	if len(names) == 0 {
		return res, nil
	}
	cmd := gitCmd("cat-file", "--batch-check")
	cmd.Stdin = strings.NewReader(strings.Join(names, "\n") + "\n")
	out, err := cmd.Output()
	if err != nil {
		return nil, unsupported{"cat-file --batch-check"}
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(names) {
		return nil, unsupported{"cat-file --batch-check inesperado"}
	}
	for i, line := range lines {
		f := strings.Fields(line)
		if len(f) == 3 && validToken(f[0]) {
			res[names[i]] = objInfo{oid: f[0], kind: f[1]}
		} else if line == names[i]+" missing" {
			res[names[i]] = objInfo{}
		} else {
			return nil, unsupported{"cat-file --batch-check inesperado"}
		}
	}
	return res, nil
}

// catBlobOf es `git cat-file blob <rev>:<ruta>`; lo que no es un blob vuelve
// al shell (cat-file imprimiría su propio error).
func catBlobOf(name string) ([]byte, error) {
	out, code, err := git("cat-file", "blob", name)
	if err != nil || code != 0 {
		return nil, unsupported{"cat-file blob"}
	}
	if bytes.IndexByte(out, 0) >= 0 || bytes.Contains(out, []byte("\r\r\n")) {
		return nil, unsupported{"blob con bytes no cubiertos"}
	}
	return out, nil
}

// awkLines es `awk 'END {print NR}'`.
func awkLines(b []byte) int {
	n := bytes.Count(b, []byte{'\n'})
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n
}

// validSelection es comments_validate_selection (awk en LC_ALL=C con un
// centinela): columnas UTF-16 de 1 en adelante; el fin de una línea final sin
// LF y la línea vacía después del último LF existen.
func validSelection(blob []byte, first, sc, last, ec string) bool {
	segs := strings.Split(string(blob), "\n")
	nr := len(segs)
	fi, okF := smallDec(first)
	li, okL := smallDec(last)
	if !okF || !okL || fi < 1 || li < 1 || fi > nr || li > nr {
		return false
	}
	return columnValid(segs[fi-1], sc) && columnValid(segs[li-1], ec)
}

func columnValid(s, column string) bool {
	col, ok := smallDec(column)
	if !ok {
		return false
	}
	s = strings.TrimSuffix(s, "\r")
	n := 1
	if col == n {
		return true
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 && c <= 0xBF {
			continue
		}
		n++
		if c >= 0xF0 && c <= 0xF4 {
			n++
		}
		if col == n {
			return true
		}
	}
	return false
}

// smallDec: el número de una coordenada sin ceros a la izquierda. Más de 15
// cifras nunca coincide con una posición real.
func smallDec(s string) (int, bool) {
	s = strings.TrimLeft(s, "0")
	if s == "" {
		return 0, true
	}
	if len(s) > 15 || !allDigits(s) {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// digitsPair: el case `*[!0-9:]*|:*|*:` sobre "$a:$b".
func digitsPair(a, b string) bool {
	return a != "" && b != "" && allDigits(a) && allDigits(b)
}

// positiveLE es comments_positive_le: los dos positivos y a <= b, como
// cadenas decimales.
func positiveLE(a, b string) bool {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if a == "" || b == "" {
		return false
	}
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a <= b
}

// ── Materialización ─────────────────────────────────────────────────────────

// materialize es comments_materialize. Valida todo antes de la primera
// escritura; un caso no cubierto vuelve al shell sin haber escrito.
// matPlan es lo que comments_materialize decide antes de su primera escritura.
type matPlan struct {
	done                                 bool // la sesión ya existe: nada que hacer
	ctx, result, session, provisionalDir string
	tipDoc                               *catBlob
}

func (ad *adder) materialize(cm *cmState) error {
	var mp matPlan
	if err := ad.planMaterialize(cm, &mp); err != nil || mp.done {
		return err
	}
	return ad.writeMaterialize(cm, &mp)
}

// planMaterialize hace todos los rechazos de comments_materialize sin escribir.
// start la llama antes de crear la rama y escribe después.
func (ad *adder) planMaterialize(cm *cmState, mp *matPlan) error {
	a := &ad.a
	root := cm.root()
	s := cm.store()
	previous := cm.context
	provisionalDir := ""
	session := cm.session
	if ad.provisional(cm) {
		provisionalDir, session = cm.dir, ""
	}
	ctx := cm.context
	if a.context != "" {
		if ctx != "" && a.context != ctx {
			return addErr(1, "comments context does not match the current session")
		}
		if ctx == "" && !isRegular(root+"/contexts/"+a.context+"/manifest") {
			return addErr(1, "comments context not found")
		}
		ctx = a.context
	}
	if a.useContext != "" {
		if !isRegular(root + "/contexts/" + a.useContext + "/manifest") {
			return addErr(1, "comments context not found")
		}
		ctx = a.useContext
	}
	if a.newContext {
		ctx = ""
	}
	if session != "" && (a.newContext || ctx != previous) {
		for _, doc := range []string{"local", "shared"} {
			if !s.safeCommentsPath(cm.dir + "/" + doc + ".md") {
				return unsupported{"ruta de comentarios insegura"}
			}
			if !commentsSameFile(cm.dir+"/"+doc+".md", cm.dir+"/baseline/"+doc+".md") {
				return addErr(1, "preserve or discard the current comments preparation before changing context")
			}
		}
		session = ""
	}
	if session != "" {
		mp.done = true
		return nil
	}
	if cm.identity == "ambiguous" && !a.newContext && a.useContext == "" && a.context == "" {
		return addErr(1, "choose --new-context or --use-context before writing comments")
	}
	// Todo lo que el shell podría rechazar o hacer distinto, antes de escribir.
	for _, p := range []string{root + "/contexts", root + "/sessions"} {
		if !s.safeCommentsPath(p) {
			return unsupported{"ruta de comentarios insegura"}
		}
	}
	result := ""
	if ctx != "" {
		man := root + "/contexts/" + ctx + "/manifest"
		if !s.safeCommentsPath(man) {
			return unsupported{"ruta de comentarios insegura"}
		}
		if existsOrLink(man) {
			if !isRegular(man) {
				return unsupported{"manifest de contexto especial"}
			}
			owner, err := cm.field(man, "owner_gitdir")
			if err != nil {
				return err
			}
			if owner != cm.gitdir {
				return addErr(1, "comments context belongs to another gitdir")
			}
		} else if existsOrLink(root + "/contexts/" + ctx) {
			if st, err := os.Lstat(root + "/contexts/" + ctx); err != nil || !st.IsDir() {
				return unsupported{"contexto de comentarios especial"}
			}
		}
		r, err := cm.resultDir(ctx)
		if err != nil {
			return err
		}
		result = r
	}
	if result != "" {
		names := []string{"local.md"}
		if cm.kind != "review" {
			names = append(names, "shared.md", "source-baseline.md")
		}
		for _, name := range names {
			path := result + "/" + name
			if !s.safeCommentsPath(path) {
				return unsupported{"ruta de comentarios insegura"}
			}
			if existsOrLink(path) && !isRegular(path) {
				return unsupported{"documento retenido especial"}
			}
			if err := plainDocument(path); err != nil {
				return err
			}
		}
	}
	docs, err := ad.commentsDocs(cm.tip)
	if err != nil {
		return err
	}
	tipDoc := docs[cm.tip]
	if tipDoc != nil && !plainText(tipDoc.data) {
		return unsupported{"comments.md con bytes no cubiertos"}
	}
	if provisionalDir != "" {
		if !s.safeCommentsPath(provisionalDir + "/manifest") {
			return unsupported{"ruta de comentarios insegura"}
		}
		ents, err := os.ReadDir(provisionalDir)
		if err != nil {
			return unsupported{"sesión provisional ilegible"}
		}
		for _, e := range ents {
			if e.Name() != "manifest" {
				return unsupported{"sesión provisional con archivos"}
			}
		}
	}

	// El shell hace estas escrituras con mkdir, mktemp, mv, cp y date: un
	// envoltorio de prueba podría cortarlas en cualquier punto.
	if len(injectWrappers()) > 0 {
		return unsupported{"operación falseada al crear la sesión"}
	}
	*mp = matPlan{ctx: ctx, result: result, session: session, provisionalDir: provisionalDir, tipDoc: tipDoc}
	return nil
}

// writeMaterialize son las escrituras de comments_materialize, en el orden
// del shell.
func (ad *adder) writeMaterialize(cm *cmState, mp *matPlan) error {
	root := cm.root()
	ctx, result, session, provisionalDir, tipDoc := mp.ctx, mp.result, mp.session, mp.provisionalDir, mp.tipDoc
	ad.wrote = true
	fail := func(msg string) error {
		if msg == "" {
			return addExit{msg: "error: git-review-go: could not materialize comments", code: 1}
		}
		return addErr(1, "%s", msg)
	}
	if err := os.MkdirAll(root+"/contexts", 0o777); err != nil {
		return fail("could not create comments storage")
	}
	if err := os.MkdirAll(root+"/sessions", 0o777); err != nil {
		return fail("could not create comments storage")
	}
	if ctx == "" {
		alloc, err := os.MkdirTemp(root+"/contexts", ".new.")
		if err != nil {
			return fail("")
		}
		alloc = filepath.ToSlash(alloc)
		ctx = nulHash(cm.format, alloc, ad.pid)
		if err := os.Rename(alloc, root+"/contexts/"+ctx); err != nil {
			return fail("could not allocate comments context")
		}
	}
	cm.context = ctx
	man := root + "/contexts/" + ctx + "/manifest"
	if !isRegular(man) {
		if err := os.MkdirAll(root+"/contexts/"+ctx, 0o777); err != nil {
			return fail("")
		}
		body := fmt.Sprintf("context\t%s\nkind\t%s\nsource\t%s\ntarget\t%s\nfull_base\t%s\nlast_tip\t%s\nowner_gitdir\t%s\ncreated\t%s\n",
			ctx, cm.kind, cm.source, cm.target, cm.fullBase, cm.tip, cm.gitdir, time.Now().UTC().Format("2006-01-02 15:04:05")+" UTC")
		if err := os.WriteFile(man+".candidate", []byte(body), 0o666); err != nil {
			return fail("")
		}
		if err := os.Rename(man+".candidate", man); err != nil {
			return fail("")
		}
	}
	alloc, err := os.MkdirTemp(root+"/sessions", ".new.")
	if err != nil {
		return fail("")
	}
	alloc = filepath.ToSlash(alloc)
	session = nulHash(cm.format, alloc, ad.pid)
	dir := root + "/sessions/" + session
	if existsOrLink(dir) {
		return fail("comments session already exists")
	}
	if err := os.Mkdir(alloc+"/baseline", 0o777); err != nil {
		return fail("")
	}
	if tipDoc != nil {
		if err := os.WriteFile(alloc+"/source-baseline.md", tipDoc.data, 0o666); err != nil {
			return fail("")
		}
	}
	presence := map[string]string{"local": "absent", "shared": "absent"}
	for _, doc := range []string{"local", "shared"} {
		dst := alloc + "/" + doc + ".md"
		switch {
		case doc == "shared" && cm.kind == "review":
			if cm.seed && tipDoc != nil {
				data := tipDoc.data
				if ad.a.newContext && validToken(contourMarker(commentLines(data))) {
					data = contourRecontext(data, ctx)
				}
				if err := os.WriteFile(dst, data, 0o666); err != nil {
					return fail("")
				}
			}
		case result != "":
			src := result + "/" + doc + ".md"
			if doc == "shared" {
				var err error
				if src, err = retainedShared(alloc, result); err != nil {
					return fail("")
				}
			}
			if isRegular(src) {
				if err := copyFileBytes(src, dst); err != nil {
					return fail("")
				}
			}
		case doc == "shared" && cm.seed && tipDoc != nil:
			if err := os.WriteFile(dst, tipDoc.data, 0o666); err != nil {
				return fail("")
			}
		}
		if isRegular(dst) {
			if err := copyFileBytes(dst, alloc+"/baseline/"+doc+".md"); err != nil {
				return fail("")
			}
			presence[doc] = "present"
		}
	}
	body := fmt.Sprintf("session\t%s\ncontext\t%s\nowner_gitdir\t%s\ncustodian\t%s\nkind\t%s\nfull_base\t%s\nlast_tip\t%s\n",
		session, ctx, cm.gitdir, cm.branch, cm.kind, cm.fullBase, cm.tip)
	if err := os.WriteFile(alloc+"/manifest", []byte(body), 0o666); err != nil {
		return fail("")
	}
	if err := os.WriteFile(alloc+"/baseline/manifest", []byte("local\t"+presence["local"]+"\nshared\t"+presence["shared"]+"\n"), 0o666); err != nil {
		return fail("")
	}
	if err := os.Rename(alloc, dir); err != nil {
		return fail("")
	}
	prefix := "branch." + cm.branch + "."
	for _, kv := range [][2]string{{"reviewcommentscontext", ctx}, {"reviewcommentssession", session}, {"reviewcommentsowner", cm.gitdir}} {
		if _, err := gitW(nil, "config", prefix+kv[0], kv[1]); err != nil {
			return addExit{code: 1}
		}
	}
	if provisionalDir != "" {
		_ = os.Remove(provisionalDir + "/manifest")
		if err := os.Remove(provisionalDir); err != nil {
			return fail("")
		}
	}
	cm.session, cm.dir, cm.provisional = session, dir, false
	return nil
}

// retainedShared elige el Shared de una comparación que continúa un resultado
// retenido: el retenido, o el de la punta si sólo cambió la fuente. Si los dos
// cambiaron por separado, guarda las versiones y marca el conflicto.
func retainedShared(alloc, result string) (string, error) {
	base, kept, keptBase := alloc+"/source-baseline.md", result+"/shared.md", result+"/source-baseline.md"
	if commentsSameFile(base, keptBase) || commentsSameFile(base, kept) {
		return kept, nil
	}
	if commentsSameFile(kept, keptBase) {
		return base, nil
	}
	if err := os.WriteFile(alloc+"/source-conflict", []byte("Source and retained Shared changed separately.\n"), 0o666); err != nil {
		return "", err
	}
	for _, c := range [][2]string{{base, "source-current.md"}, {keptBase, "source-previous.md"}} {
		if isRegular(c[0]) {
			if err := copyFileBytes(c[0], alloc+"/"+c[1]); err != nil {
				return "", err
			}
		}
	}
	return kept, nil
}

func copyFileBytes(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, raw, 0o666)
}

// ── Entrada ─────────────────────────────────────────────────────────────────

// appendEntry es comments_append y comments_replace en modo append: el
// candidato hermano, la relectura del estado justo antes del rename y el
// rename. Devuelve el estado de esa relectura, que es el de la respuesta.
func (ad *adder) appendEntry(cm *cmState, path, revision string) (*cmState, error) {
	count, number := 0, "1"
	var orig []byte
	exists := isRegular(path)
	if exists {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, unsupported{"documento ilegible"}
		}
		if !plainText(raw) {
			return nil, unsupported{"documento con bytes no cubiertos"}
		}
		c, max, infence, html := contourScan(commentLines(raw))
		if infence || html {
			return nil, addErr(1, "close the open code fence or HTML comment before adding a comment")
		}
		count, number, orig = c, decimalSuccessor(max), raw
	}
	if injectArgs("mktemp", path+".candidate.XXXXXX") != nil {
		return nil, addExit{code: 1}
	}
	cand, err := createTemp(path + ".candidate")
	if err != nil {
		// Sin sesión nueva todavía no hay nada escrito: el mktemp del shell
		// dará su propio error.
		if !ad.wrote {
			return nil, unsupported{"no se pudo crear el candidato"}
		}
		return nil, addExit{msg: "error: git-review-go: could not create comments candidate", code: 1}
	}
	ad.wrote = true
	if exists {
		if injectArgs("cat", path) != nil {
			return nil, addExit{code: 1}
		}
	} else {
		orig = []byte("# Comments\n\n<!-- git-review-comments v1\ncontext " + cm.context + "\n-->\n")
	}
	if err := os.WriteFile(cand, orig, 0o600); err != nil {
		return nil, addExit{msg: "error: git-review-go: could not write comments candidate", code: 1}
	}
	sep := "\n"
	tailFailed := injectArgs("tail", "-c", "1", cand) != nil
	if !tailFailed && len(orig) > 0 && orig[len(orig)-1] != '\n' {
		sep = "\n\n"
	}
	title := "General"
	if ad.locHeadPath != "" {
		title = ad.locHeadPath
	} else if ad.locBasePath != "" {
		title = ad.locBasePath
	}
	var e bytes.Buffer
	e.WriteString(sep)
	e.WriteString("## " + number + ". " + title + "\n")
	if ad.locBase != "" || ad.locHeadPath != "" || ad.locBasePath != "" {
		e.WriteString("\n<!-- git-review-comment v1\n")
		if ad.locBase != "" && ad.locHead != "" {
			e.WriteString("base " + ad.locBase + "\nhead " + ad.locHead + "\n")
		}
		if ad.locBasePath != "" {
			e.WriteString("base-path " + encodeCommentsPath(ad.locBasePath) + "\n")
		}
		if ad.locHeadPath != "" {
			e.WriteString("head-path " + encodeCommentsPath(ad.locHeadPath) + "\n")
		}
		if ad.locSide != "" {
			e.WriteString("side " + ad.locSide + "\n")
		}
		if ad.locStart != "" {
			e.WriteString("start " + ad.locStart + "\nend " + ad.locEnd + "\n")
		}
		if ad.locStartCol != "" {
			e.WriteString("start-column " + ad.locStartCol + "\nend-column " + ad.locEndCol + "\n")
		}
		if ad.locUnversioned {
			e.WriteString("unversioned 1\n")
		}
		e.WriteString("-->\n")
	}
	e.WriteString("\n")
	e.Write(ad.input)
	if ad.input[len(ad.input)-1] != '\n' {
		e.WriteString("\n")
	}
	full := append(append([]byte(nil), orig...), e.Bytes()...)
	f, err := os.OpenFile(cand, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return nil, addExit{msg: "error: git-review-go: could not write comments candidate", code: 1}
	}
	_, werr := f.Write(e.Bytes())
	if cerr := f.Close(); werr != nil || cerr != nil {
		return nil, addExit{msg: "error: git-review-go: could not write comments candidate", code: 1}
	}
	newCount, _, _, html := contourScan(commentLines(full))
	if html {
		return nil, addExit{code: 1}
	}
	if newCount != count+1 {
		return nil, addErr(1, "comment would create ambiguous entry boundaries")
	}
	// comments_replace: el estado se relee con el candidato ya listo.
	guard := cm.guard
	st, err := ad.load()
	if err != nil {
		var e addExit
		if errors.As(err, &e) {
			return nil, e
		}
		return nil, addExit{msg: "error: git-review-go: " + err.Error(), code: 1}
	}
	if !st.store().safeCommentsPath(path) {
		return nil, addErr(1, "unsafe comments path: %s", path)
	}
	stale := st.guard != guard
	if !stale {
		if rev, err := st.revision(path); err != nil || rev != revision {
			stale = true
		}
	}
	if stale {
		return nil, addErr(4, "comments document is stale; candidate preserved at %s", cand)
	}
	if injectArgs("mv", cand, path) != nil {
		return nil, addErr(1, "could not replace comments document; candidate preserved at %s", cand)
	}
	if err := os.Rename(cand, path); err != nil {
		return nil, addErr(1, "could not replace comments document; candidate preserved at %s", cand)
	}
	return st, nil
}

// reply es comments_add_reply: los dos guards de la review y el informe de
// comments status. ok=false si el shell la omitiría.
func (ad *adder) reply(cm *cmState, before string, beforeConfig []string) ([]byte, bool) {
	if cm.scope != "active" || cm.identity != "resolved" {
		return nil, false
	}
	after := before
	if !sameStrings(beforeConfig, cm.cfg.records) {
		if !sameStrings(panelConfig(cm.branch, beforeConfig), panelConfig(cm.branch, cm.cfg.records)) {
			return nil, false
		}
		g, err := ad.reviewGuard(cm)
		if err != nil {
			return nil, false
		}
		after = g
	}
	var p porcelain
	p.row("comments-add-result", "1", before, after)
	if err := cm.emitStatus(&p, "", false); err != nil {
		return nil, false
	}
	p.row("comments-add-result-end", "1")
	return p.Bytes(), true
}

// panelConfig es comments_add_panel_config: las claves de la review salvo
// las tres de comentarios, en el orden de git.
func panelConfig(branch string, records []string) []string {
	prefix := "branch." + branch + ".review"
	var out []string
	for _, rec := range records {
		key, _, _ := strings.Cut(rec, "\t")
		switch key {
		case prefix + "commentscontext", prefix + "commentssession", prefix + "commentsowner":
			continue
		}
		if strings.HasPrefix(key, prefix) {
			out = append(out, rec)
		}
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ── Texto ───────────────────────────────────────────────────────────────────

// hasNonSpace es `LC_ALL=C grep -q '[^[:space:]]'`.
func hasNonSpace(b []byte) bool {
	for _, c := range b {
		switch c {
		case ' ', '\t', '\n', '\v', '\f', '\r':
		default:
			return true
		}
	}
	return false
}

// plainText: lo que awk lee igual en Linux y en Git for Windows. NUL, UTF-8
// inválido (gawk avisa en una locale UTF-8) y CR CR LF (el modo texto de
// Windows se come un CR más) quedan para el shell.
func plainText(b []byte) bool {
	return bytes.IndexByte(b, 0) < 0 && utf8.Valid(b) && !bytes.Contains(b, []byte("\r\r\n"))
}

func plainPath(p string) bool {
	return utf8.ValidString(p) && !strings.ContainsRune(p, 0)
}

// plainDocument: un documento que existe tiene que poder leerse como el
// shell lo lee.
func plainDocument(path string) error {
	if !isRegular(path) {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return unsupported{"documento ilegible"}
	}
	if !plainText(raw) {
		return unsupported{"documento con bytes no cubiertos"}
	}
	return nil
}

// contourScan es el bucle común de comments_contours para input, append y
// count: entradas fuera de fences y HTML, el número más alto y si algo quedó
// abierto.
func contourScan(lines []string) (count int, max string, infence, html bool) {
	var openChar byte
	openLen := 0
	for _, line := range lines {
		s := line
		for sp := 0; sp < 3 && strings.HasPrefix(s, " "); sp++ {
			s = s[1:]
		}
		if infence {
			if f := fenceOf(s); f.ok && f.char == openChar && f.length >= openLen && onlySpace(f.rest) {
				infence = false
			}
			continue
		}
		if !html {
			if f := fenceOf(s); f.ok && (f.char != '`' || !strings.Contains(f.rest, "`")) {
				infence, openChar, openLen = true, f.char, f.length
				continue
			}
		}
		if !html && statusHeading.MatchString(line) {
			count++
			number := strings.TrimPrefix(line, "## ")
			if i := strings.IndexByte(number, '.'); i >= 0 {
				number = number[:i]
			}
			if orderedDec(max, number) {
				max = number
			}
		}
		for len(s) > 0 {
			if html {
				p := strings.Index(s, "-->")
				if p < 0 {
					break
				}
				s, html = s[p+3:], false
			} else {
				p := strings.Index(s, "<!--")
				if p < 0 {
					break
				}
				s, html = s[p+4:], true
			}
		}
	}
	return count, max, infence, html
}

// decimalSuccessor es successor() del awk: el siguiente número decimal, sin
// límite de tamaño.
func decimalSuccessor(s string) string {
	s = strings.TrimLeft(s, "0")
	b := []byte(s)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < '9' {
			b[i]++
			return string(b)
		}
		b[i] = '0'
	}
	return "1" + string(b)
}
