package main

// finish.go: `git review finish` para el cierre de todos los días.
//
// Cubre la lectura `finish --destinations --porcelain`, el finish en el lugar
// (whole, walk o step con reviewstep=tip) que deja la rama review-fixes/<src>
// con las ediciones staged, el mismo cierre con --onto-source cuando la rama
// de origen está en la punta o no existe, y `finish --abort` justo después de
// uno de esos cierres. Ante cualquier otro caso vuelve al shell sin haber
// escrito. Después del lock, un fallo imprime el mensaje del shell, suelta el
// lock y no reejecuta el verbo: el undo ya quedó y un segundo finish lo
// rechazaría.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// finishConfigRE es la de abort más el consejo, que se lee con la config y no
// con un git config aparte. Las claves ajenas a branch.*.review van a extra.
const finishConfigRE = `^branch\..*\.review|^core\.(ignorecase|usereplacerefs|autocrlf|eol|attributesfile)$|^reviewworkflow`

// finishResult es la respuesta ya armada. wrote distingue un error de custodia
// (el shell ya no puede retomar) de un caso que todavía puede ejecutar.
type finishResult struct {
	stdout, stderr []byte
	wrote          bool
	ctx            *saveCtx
}

// isFinish reconoce las formas que este archivo sabe rechazar o cubrir.
// Lo demás (ayuda, --porcelain suelto, --workspace combinado con otra opción,
// un argumento) no entra: el log queda vacío y el verbo en shell da su error.
func isFinish(verb string, rest []string) bool {
	if verb != "finish" {
		return false
	}
	_, ok := parseFinish(rest)
	return ok
}

// finishFlags es el cierre que parseFinish acepta. Una combinación que el
// shell rechazaría con otro texto, o un directorio que MSYS expandiría, no
// entra.
type finishFlags struct {
	kind  string
	wsDir string
	force bool
}

func parseFinish(rest []string) (finishFlags, bool) {
	var onto, update, dest, porc, resume, abort, force, wsReq bool
	var ws string
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--onto-source":
			onto = true
		case "--update-source":
			onto, update = true, true
		case "--destinations":
			dest = true
		case "--porcelain":
			porc = true
		case "--resume":
			resume = true
		case "--abort":
			abort = true
		case "--force":
			force = true
		case "--workspace":
			if wsReq {
				return finishFlags{}, false
			}
			wsReq = true
			if i+1 < len(rest) {
				nxt := rest[i+1]
				if nxt != "" && !strings.HasPrefix(nxt, "-") {
					i++
					if _, ok := workspaceArg([]string{"--workspace", nxt}); !ok {
						return finishFlags{}, false
					}
					ws = nxt
				}
			}
		default:
			return finishFlags{}, false
		}
	}
	// El shell rechaza estas mezclas con un texto propio. No entran.
	if wsReq && (onto || dest || porc || abort || force) {
		return finishFlags{}, false
	}
	if dest && (onto || resume || abort || force || wsReq || !porc) {
		return finishFlags{}, false
	}
	if porc && !dest {
		return finishFlags{}, false
	}
	if resume && update {
		return finishFlags{}, false
	}
	switch {
	case force && abort && !resume && !onto && !dest && !wsReq:
		return finishFlags{kind: "abort", force: true}, true
	case force && !abort && !resume && !onto && !dest && !wsReq:
		return finishFlags{kind: "force"}, true
	case abort && !resume && !onto && !dest && !wsReq && !force:
		return finishFlags{kind: "abort"}, true
	case resume && wsReq && !onto && !dest && !abort && !force:
		kind := "resume-close"
		if ws != "" {
			kind = "close-resolved"
		}
		return finishFlags{kind: kind, wsDir: ws}, true
	case resume && !onto && !dest && !abort && !force && !wsReq:
		return finishFlags{kind: "resume"}, true
	case dest && porc:
		return finishFlags{kind: "destinations"}, true
	case update && !resume && !abort && !force && !wsReq && !dest:
		return finishFlags{kind: "update"}, true
	case onto && !resume && !abort && !force && !wsReq && !dest:
		return finishFlags{kind: "onto"}, true
	case wsReq && !resume:
		return finishFlags{kind: "workspace", wsDir: ws}, true
	case !onto && !update && !dest && !porc && !resume && !abort && !force && !wsReq:
		return finishFlags{kind: "fixes"}, true
	default:
		return finishFlags{}, false
	}
}

// workspaceArg reconoce `--workspace <dir>`: el shell toma el siguiente
// argumento si no está vacío ni empieza con '-'. Un directorio con llaves,
// comodines o comillas no entra (MSYS los expandiría al volver al shell), y
// tampoco uno con componentes . o .. (cd -P los resuelve en el disco).
func workspaceArg(rest []string) (string, bool) {
	if len(rest) != 2 || rest[0] != "--workspace" {
		return "", false
	}
	dir := rest[1]
	if dir == "" || strings.HasPrefix(dir, "-") || strings.ContainsAny(dir, globChars+"{}\"'\\\x00\n") {
		return "", false
	}
	for _, part := range strings.Split(dir, "/") {
		if part == "." || part == ".." {
			return "", false
		}
	}
	return dir, true
}

func finishKind(rest []string) string {
	flags, _ := parseFinish(rest)
	return flags.kind
}

// finishVerb hace el finish. Con un error unsupported y wrote=false, nada
// cambió (el lock, si se llegó a tomar, ya se soltó).
func finishVerb(rest []string, expect string) (finishResult, error) {
	flags, _ := parseFinish(rest)
	kind := flags.kind
	if kind == "force" {
		if _, err := loadIdentity(expect, false); err != nil {
			return finishResult{}, err
		}
		return finishResult{}, dieMsg("--force only applies to --abort")
	}
	if kind == "resume" || kind == "resume-close" || kind == "close-resolved" {
		return resumeFinish(flags, expect)
	}
	if kind == "destinations" {
		out, err := finishDestinations(expect)
		return finishResult{stdout: out}, err
	}
	wsDir := flags.wsDir
	f, err := loadFinish(kind, expect, wsDir, flags.force)
	if err != nil {
		return finishResult{}, err
	}
	res, err := f.write()
	var u unsupported
	if errors.As(err, &u) {
		return finishResult{}, err
	}
	if err != nil {
		res.wrote = true
		res.ctx = f.saveCtx
		return res, err
	}
	res.wrote = true
	return res, nil
}

// ── Lectura de destinos ─────────────────────────────────────────────────────

// finishDestinations es finish --destinations --porcelain. No cambia de
// directorio ni toma el lock: el shell la resuelve antes de las dos cosas.
func finishDestinations(expect string) ([]byte, error) {
	f, err := loadIdentity(expect, false)
	if err != nil {
		return nil, err
	}
	cur := f.r.cur
	if !strings.HasPrefix(cur, "review/") {
		return nil, unsupported{"no es una rama review/*"}
	}
	src, tip := f.r.key("reviewsource"), f.r.key("reviewtip")
	switch {
	case src == "" || tip == "":
		return nil, pendingMsg("missing review metadata")
	case f.r.key("reviewreadonly") == "1":
		return nil, pendingMsg("comparison is read-only")
	}
	managed := f.r.key("reviewworkspacepath") != ""
	if strings.ContainsAny(src, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}
	f.src = src
	if err := f.loadPresent(); err != nil {
		return nil, err
	}
	hist, err := f.historyError(cur)
	if err != nil {
		return nil, err
	}
	state, err := f.sourceState(src, tip)
	if err != nil {
		return nil, err
	}
	var p porcelain
	// Un checkout administrado sólo cierra hacia un workspace o hacia su rama
	// de origen: si la historia no sirve, el shell corta ahí con el motivo.
	if managed && hist != "" {
		return nil, pendingMsg(hist)
	}
	if hist == "" {
		p.row("finish-destination", "workspace")
	}
	if !managed {
		p.row("finish-destination", "separate")
	}
	switch state {
	case "equal", "missing":
		p.row("finish-destination", "source", state)
	case "behind":
		p.row("finish-destination", "update-source")
	}
	return p.Bytes(), nil
}

// historyError es el texto de review_workspace_history_error, o "" si la
// historia sirve para un workspace. Un error de git vuelve al shell.
func (f *finCtx) historyError(branch string) (string, error) {
	if f.replacementsActive() {
		for ref := range f.present {
			if strings.HasPrefix(ref, "refs/replace/") {
				return "workspaces require the original commit objects; effective replacement refs are active", nil
			}
		}
	}
	if graft, err := os.Stat(f.grafts); err == nil && graft.Size() > 0 {
		return "workspaces do not support grafted history", nil
	}
	if _, ok := os.LookupEnv("GIT_SHALLOW_FILE"); ok {
		return "workspaces require the repository shallow boundary; a custom shallow boundary is active", nil
	}
	if f.r.key("reviewworkspacehistory") == "restricted" || f.r.cfg.get("branch."+branch+".reviewworkspacehistory") == "restricted" {
		return "this review was opened with local history overrides; its edits cannot be transferred to a workspace", nil
	}
	return "", nil
}

func (f *finCtx) replacementsActive() bool {
	if _, ok := os.LookupEnv("GIT_NO_REPLACE_OBJECTS"); ok {
		return false
	}
	if v, ok := f.extra["core.usereplacerefs"]; ok && !gitBool(map[string]string{"core.usereplacerefs": v}, "core.usereplacerefs") {
		return false
	}
	return true
}

// sourceState es finish_source_state: equal, missing, behind, diverged u occupied.
func (f *finCtx) sourceState(src, tip string) (string, error) {
	head := f.oids["refs/heads/"+src]
	state := "diverged"
	switch {
	case head == "":
		state = "missing"
	case head == tip:
		state = "equal"
	default:
		anc, err := gitExit("merge-base", "--is-ancestor", head, tip)
		if err != nil {
			return "", unsupported{"merge-base"}
		}
		if anc == 0 {
			state = "behind"
		} else if anc != 1 {
			return "", unsupported{"merge-base"}
		}
	}
	if state != "missing" {
		f.saveCtx.target = src
		busy, err := f.checkedOutElsewhere()
		if err != nil || busy {
			state = "occupied"
		}
	}
	return state, nil
}

// ── Identidad ───────────────────────────────────────────────────────────────

type finCtx struct {
	*saveCtx
	kind, grafts, shallow string
	sourceHead            string // --update-source: la rama de origen antes del finish
	present               map[string]bool
	oids                  map[string]string
	lockBranch            string
	advice                bool
	force                 bool // finish --abort --force
	// mutated: la reanudación ya escribió (directorio de salida, pending o
	// journal). A partir de ahí un fallo no vuelve al shell.
	mutated bool
	// Abort.
	rb, asrc, undoHead, idxTree, wtTree, outHead, outTree, undoKind string
	srcCreated                                                      string
	// Abort de un --update-source: la rama de origen antes del finish, la
	// de ahora y si hay que rebobinarla.
	sourceBefore, sourceNow string
	rewind                  bool
	// Comentarios que el finish va a publicar, o a deshacer.
	deliver        string // unchanged, delivered, pending o "" si no hay contexto
	commentBlob    string
	commentMode    string
	indexEntry     string
	stagedEntry    string // vacío hasta que el stage publica la línea
	deliveryBranch string
	retain         bool
	undoPlan       *undoPlan
	// comments prepare: la entrega guardada puede estar delivered y un rechazo
	// la vuelve a pending en el disco.
	rewritePending bool
	// finish --workspace y el de un checkout administrado (wsfinish.go).
	ws *wsFinish
}

type undoPlan struct {
	// previous es el previous_result del resultado (absent o un token);
	// saved, los bytes del puntero antes de retirarlo.
	pointer, result, previous string
	saved                     []byte
	snapshot                  string
	localSrc, sharedSrc       string // vacíos si no hay que restaurar el documento
	dropShared                bool
}

// loadIdentity lee el repo y la config. mutate rechaza lo que el cierre no
// puede tocar; la lectura de destinos pasa mutate=false y decide después.
func loadIdentity(expect string, mutate bool) (*finCtx, error) {
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
		"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_REVIEW_MANAGED_CHECKOUT"} {
		if _, ok := os.LookupEnv(v); ok {
			return nil, unsupported{"variable " + v}
		}
	}
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format", "--show-toplevel", "--show-prefix",
		"--git-path", "index", "--git-path", "info/grafts", "--git-path", "shallow", "--git-common-dir",
		"HEAD", "--symbolic-full-name", "HEAD")
	if err != nil || code != 0 {
		return nil, unsupported{"rev-parse"}
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 10 {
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
	cur, onBranch := strings.CutPrefix(lines[9], "refs/heads/")
	if !onBranch {
		return nil, unsupported{"no es una rama"}
	}
	// Con --expect-state el dispatcher exige review/* antes del verbo. Fuera
	// de eso (el abort, con HEAD en review-fixes) rechaza sin llegar al verbo.
	if expect != "" && !strings.HasPrefix(cur, "review/") {
		return nil, stateChanged()
	}
	s := &saveCtx{r: &review{gitdir: lines[0], format: lines[1], head: lines[8], cur: cur},
		top: lines[2], prefix: lines[3], index: abs(lines[4]), common: abs(lines[7])}
	if s.r.format != "sha1" && s.r.format != "sha256" {
		return nil, unsupported{"formato de objetos " + s.r.format}
	}
	f := &finCtx{saveCtx: s, grafts: abs(lines[5]), shallow: abs(lines[6])}
	if f.r.cfg, f.extra, err = loadConfigWith(finishConfigRE); err != nil {
		return nil, err
	}
	f.advice = adviceOn(f.extra)
	f.icase = gitBool(f.extra, "core.ignorecase")
	if expect != "" {
		guard, gerr := f.r.guardToken()
		if gerr != nil {
			return nil, gerr
		}
		if guard != expect {
			return nil, stateChanged()
		}
	}
	if mutate {
		if graft, gerr := os.Stat(f.grafts); gerr == nil && graft.Size() > 0 {
			return nil, unsupported{"historia injertada"}
		}
		if sh, serr := os.Stat(f.shallow); serr == nil && sh.Size() > 0 {
			return nil, unsupported{"repositorio shallow"}
		}
		if v, ok := f.extra["core.usereplacerefs"]; ok && !gitBool(map[string]string{"core.usereplacerefs": v}, "core.usereplacerefs") {
			return nil, unsupported{"core.useReplaceRefs=false"}
		}
	}
	return f, nil
}

func loadFinish(kind, expect, wsDir string, force bool) (*finCtx, error) {
	f, err := loadIdentity(expect, true)
	if err != nil {
		return nil, err
	}
	f.kind = kind
	f.force = force
	f.ws = &wsFinish{arg: wsDir}
	if kind == "abort" {
		return f.loadAbort()
	}
	return f.loadForward()
}

// loadForward valida el finish nuevo. Todo rechazo es anterior a cualquier
// escritura: el shell, desde el mismo directorio, da su diagnóstico.
func (f *finCtx) loadForward() (*finCtx, error) {
	cur := f.r.cur
	if !strings.HasPrefix(cur, "review/") {
		return nil, unsupported{"no es una rama review/*"}
	}
	r := f.r
	f.src = r.key("reviewsource")
	f.tip = r.key("reviewtip")
	// Los rechazos del shell de metadatos faltantes y de una review de compare.
	// Antes, el shell manda un checkout administrado al verbo workspace y
	// atiende los cierres a workspace pendientes: esos siguen en el shell.
	plain := r.key("reviewworkspacepath") == "" && r.key("reviewworkspacefinish") == "" &&
		r.key("reviewworkspacepending") == "" && f.kind != "workspace"
	switch {
	case plain && f.src == "":
		return nil, notReview{stderr: []byte("error: missing review metadata; was " + cur +
			" created with git review start? Switch away, then delete it with 'git branch -D " + cur + "'.\n"), code: 1}
	case plain && f.tip == "":
		return nil, notReview{stderr: []byte("error: missing review metadata; was " + cur +
			" created with git review start? Discard the review with 'git review abort'.\n"), code: 1}
	case plain && r.key("reviewreadonly") == "1":
		return nil, notReview{stderr: []byte("error: " + cur + " is a read-only compare review; there is nothing to write back\n" +
			"compare just stages a diff to read — run git review clean " + strings.TrimPrefix(cur, "review/") + " when done.\n"), code: 1}
	}
	if f.src == "" || f.tip == "" || r.key("reviewreadonly") == "1" {
		return nil, unsupported{"metadatos o compare"}
	}
	// El shell los rechaza antes de mirar el modo. Un finish ya cerrado, o uno
	// cuya salida sigue pendiente, no se rehace: hay que reanudar o abortar.
	if r.key("reviewworkspacefinish") != "" {
		return nil, dieMsg("the review is closed; run git review finish --abort to reopen it")
	}
	if r.key("reviewworkspacepending") != "" {
		return nil, dieMsg("resolve and stage the finish output, then run git review finish --resume (or git review finish --abort)")
	}
	// finish --workspace, y el finish de un checkout administrado, cierran la
	// review en un repositorio de salida nuevo (workspace finish --close).
	if f.kind == "workspace" || r.key("reviewworkspacepath") != "" {
		return f.loadWorkspace()
	}
	if strings.ContainsAny(cur+f.src, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}
	mode, ok := r.cfg.lookup("branch." + cur + ".reviewmode")
	if !ok || mode == "" {
		mode = "whole"
	}
	if mode != "whole" && mode != "walk" && mode != "step" {
		return nil, unsupported{"modo " + mode}
	}
	if mode != "step" {
		for _, k := range []string{"reviewstart", "reviewcount", "reviewstep", "reviewreadstep", "reviewstepworkspaces"} {
			if r.key(k) != "" {
				return nil, unsupported{"claves de step con otro modo"}
			}
		}
	} else if err := rejectNonTip(cur, r.key("reviewstep")); err != nil {
		return nil, err
	}
	if mode != "walk" {
		for _, k := range []string{"reviewwalkstep", "reviewwalkcount", "reviewwalkkeys", "reviewwalkfromdraft", "reviewwalkbase"} {
			if r.key(k) != "" {
				return nil, unsupported{"claves de walk con otro modo"}
			}
		}
	}
	// Un finish anterior todavía tiene el undo. El shell lo dice después de
	// validar el modo; un step numérico sigue en el shell.
	if r.key("reviewundohead") != "" {
		if r.key("reviewresume") == "conflict" {
			return nil, finishLines(
				"error: a finish on "+cur+" stopped at a conflict and is still pending.",
				"resolve the markers and run git review finish --resume, or git review finish --abort to back out.",
			)
		}
		return nil, finishLines(
			"error: a previous finish on "+cur+" has not been resolved.",
			"run git review finish --abort to undo it (or git review abort to drop the whole review) before finishing again.",
		)
	}
	if r.key("reviewresume") == "conflict" {
		return nil, unsupported{"finish pendiente"}
	}
	f.mode = mode
	if mode == "step" {
		r.src, r.tip = f.src, f.tip
		if _, err := r.loadStep(); err != nil {
			return nil, err
		}
	}
	if err := f.loadPresent(); err != nil {
		return nil, err
	}
	for ref := range f.present {
		if strings.HasPrefix(ref, "refs/replace/") {
			return nil, unsupported{"refs de reemplazo"}
		}
	}
	if f.kind == "fixes" && f.present["refs/heads/review-fixes/"+f.src] {
		return nil, unsupported{"review-fixes ya existe"}
	}
	// finish_check_source: --onto-source pide la rama en la punta o ausente;
	// --update-source, atrasada (un ancestro de la punta). Los rechazos los
	// imprime el shell. Con --update-source el guard mira antes el árbol de
	// la rama de origen.
	if f.kind == "onto" || f.kind == "update" {
		state, err := f.sourceState(f.src, f.tip)
		if err != nil {
			return nil, err
		}
		if f.kind == "onto" && state != "equal" && state != "missing" {
			return nil, unsupported{"origen " + state}
		}
		if f.kind == "update" {
			if state != "behind" {
				return nil, unsupported{"origen " + state + " con update-source"}
			}
			f.sourceHead = f.oids["refs/heads/"+f.src]
			f.checkoutTree = f.sourceHead
			if err := softenIgnored(f.guardCheckout()); err != nil {
				return nil, err
			}
		}
	}
	if _, err := os.Lstat(r.gitdir + "/review-checkout-origin"); err == nil {
		return nil, unsupported{"checkout aislado"}
	}
	f.checkoutTree = f.tip
	if err := softenIgnored(f.guardCheckout()); err != nil {
		return nil, err
	}
	if err := f.rejectUnusual(); err != nil {
		return nil, err
	}
	f.lockBranch = cur
	if err := f.loadFinishComments(cur); err != nil {
		return nil, err
	}
	if err := f.planDelivery(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *finCtx) loadPresent() error {
	patterns := []string{
		"refs/replace/",
		"refs/heads/review-fixes/" + f.src,
		"refs/heads/" + f.src,
		"refs/worktree/review-start/",
	}
	out, code, err := git(append([]string{"for-each-ref", "--format=%(refname) %(objectname)"}, patterns...)...)
	if err != nil || code != 0 {
		return unsupported{"for-each-ref"}
	}
	f.present = map[string]bool{}
	f.oids = map[string]string{}
	for _, line := range nonEmptyLines(string(out)) {
		name, oid, _ := strings.Cut(line, " ")
		f.present[name] = true
		f.oids[name] = oid
	}
	keyed := "refs/worktree/review-start/session-key/" + blobID(f.r.format, []byte(f.src))
	legacy := "refs/worktree/review-start/session/" + f.src
	f.retain = f.present[keyed] || f.present[legacy]
	return nil
}

// rejectUnusual descarta el índice con conflictos o gitlinks y un diff contra
// la punta que el stage del shell trataría aparte. Un solo diff.
func (f *finCtx) rejectUnusual() error {
	unmerged, code, err := git("ls-files", "--unmerged", "-z")
	if err != nil || code != 0 {
		return unsupported{"ls-files --unmerged"}
	}
	if len(bytes.TrimRight(unmerged, "\x00")) > 0 {
		return unsupported{"índice con conflictos"}
	}
	diff, code, err := git("-c", "diff.relative=false", "diff", "--cached", "--raw", "-z", "--no-renames",
		"--no-ext-diff", "--ignore-submodules=none", f.tip, "--")
	if err != nil || code != 0 {
		return unsupported{"diff del índice"}
	}
	if bytes.Contains(diff, []byte("160000")) {
		return unsupported{"gitlink en el índice"}
	}
	return nil
}

// loadFinishComments es el preflight de la rama que custodia la sesión. Sin
// claves sólo queda el control de huérfanos y no se toma el lock.
func (f *finCtx) loadFinishComments(branch string) error {
	s := f.saveCtx
	s.commentBranch = branch
	store := s.r.storeDir()
	s.cmRoot = store + "/review-comments"
	pfx := "branch." + branch + "."
	s.session = s.r.cfg.get(pfx + "reviewcommentssession")
	s.owner = s.r.cfg.get(pfx + "reviewcommentsowner")
	s.context = s.r.cfg.get(pfx + "reviewcommentscontext")
	if s.session == "" && s.context == "" && s.owner == "" {
		return s.orphanClaim(branch, store)
	}
	if s.owner != store || !validToken(s.session) || (s.context != "" && !validToken(s.context)) {
		return unsupported{"sesión de comentarios ajena o inválida"}
	}
	if s.context != "" {
		owner, err := s.manifestField(s.cmRoot+"/contexts/"+s.context+"/manifest", "owner_gitdir")
		if err != nil || owner != store {
			return unsupported{"contexto de comentarios ajeno"}
		}
	}
	s.ccDir = s.cmRoot + "/sessions/" + s.session
	s.manifest = s.ccDir + "/manifest"
	fields, err := s.manifestFields(s.manifest)
	if err != nil {
		return err
	}
	if fields["session"] != s.session || fields["context"] != s.context ||
		fields["owner_gitdir"] != store || fields["custodian"] != branch {
		return unsupported{"la sesión de comentarios no coincide"}
	}
	for _, p := range []string{s.ccDir + "/local.md", s.ccDir + "/shared.md"} {
		if !s.safeCommentsPath(p) {
			return unsupported{"ruta de comentarios insegura"}
		}
	}
	kind, err := s.manifestField(s.manifest, "kind")
	if err != nil {
		return err
	}
	if kind != "" && kind != "review" {
		return unsupported{"comentarios que no son de review"}
	}
	return nil
}

// planDelivery decide la entrega de Shared antes de escribir. Cualquier caso
// que no sea «igual a la base» o «archivo nuevo sobre un destino ausente o
// idéntico a la base» lo hace el shell, que publica con sus propias reglas.
func (f *finCtx) planDelivery() error {
	s := f.saveCtx
	if s.session == "" || s.context == "" {
		return nil
	}
	if f.present["refs/worktree/review-start/comments/"+s.context] {
		return unsupported{"revisiones de comentarios retenidas"}
	}
	if existsOrLink(s.ccDir + "/source-conflict") {
		return unsupported{"conflicto de comentarios"}
	}
	// Un resultado anterior del mismo contexto (un finish previo) queda como
	// previous_result de la generación nueva. publish lo vuelve a leer con el
	// lock tomado, como comments_publish; acá sólo se descarta lo que el
	// shell rechazaría (un puntero o un manifest ilegibles, un límite que no
	// es un token).
	prior, err := s.priorResult()
	if err != nil {
		return err
	}
	// Un comentario general trae base y head del rango. compare_keep los
	// retiene al publicar (también los del resultado anterior); si el bloque
	// no se puede leer, lo hace el shell.
	docs := []string{s.ccDir + "/local.md", s.ccDir + "/shared.md"}
	if prior != "" {
		docs = append(docs, prior+"/local.md", prior+"/shared.md")
	}
	if _, err := commentVersions(docs...); err != nil {
		return err
	}
	shared, base := s.ccDir+"/shared.md", s.ccDir+"/source-baseline.md"
	dest := f.top + "/.review/comments.md"
	sameBase, err := sameRegular(shared, base)
	if err != nil {
		return err
	}
	sharedOK := isRegularFile(shared)
	if !sharedOK || sameBase {
		f.deliver = "unchanged"
		return nil
	}
	if !reviewTreeSafe(f.top) {
		return unsupported{"destino de comentarios inseguro"}
	}
	// Un destino que no es la base (ni el Shared preparado) no se rechaza
	// acá: applyDelivery lo compara como comments_delivery_matches_source y,
	// si no coincide, deja la entrega pendiente como el shell. Si el checkout
	// puede convertir fines de línea, la comparación línea a línea (el awk del
	// shell, que las pruebas interceptan) queda en el shell.
	match, err := sameRegular(base, dest)
	if err != nil {
		return err
	}
	equalDest, err := sameRegular(shared, dest)
	if err != nil {
		return err
	}
	if !match && !equalDest && isRegularFile(base) && isRegularFile(dest) && eolConversion(f.top) {
		return unsupported{"destino de comentarios con conversión de fin de línea"}
	}
	raw, err := os.ReadFile(shared)
	if err != nil {
		return unsupported{"shared ilegible"}
	}
	f.commentBlob = blobID(f.r.format, raw)
	f.commentMode = "100644"
	f.deliver = "delivered"
	return nil
}

// validPrevious es la validación de comments_plan_finish_undo: el undo de un
// segundo finish vuelve el puntero a la generación anterior, y el shell
// rechaza una que no es de este contexto o que es de esta misma sesión.
func (s *saveCtx) validPrevious(prev string) error {
	if prev == "absent" {
		return nil
	}
	if !validToken(prev) {
		return unsupported{"límite de comentarios inválido"}
	}
	prevManifest := s.cmRoot + "/results/" + s.context + "/" + prev + "/manifest"
	pctx, err := s.manifestField(prevManifest, "context")
	if err != nil {
		return err
	}
	psess, err := s.manifestField(prevManifest, "session")
	if err != nil {
		return err
	}
	if pctx != s.context || psess == s.session {
		return unsupported{"límite de comentarios inválido"}
	}
	return nil
}

// priorResult es comments_result_dir del contexto de la sesión, validado como
// lo usa comments_publish: si es de esta misma sesión (un reintento), su
// previous_result tiene que ser absent o un token.
func (s *saveCtx) priorResult() (string, error) {
	prior, err := s.resultDir(s.context)
	if err != nil || prior == "" {
		return prior, err
	}
	if _, err := s.beforeFinish(prior); err != nil {
		return "", err
	}
	return prior, nil
}

// beforeFinish es el previous_result que comments_publish escribe en la
// generación de un finish: el resultado anterior o, si ese resultado es de
// esta misma sesión, el límite que él ya guardaba.
func (s *saveCtx) beforeFinish(prior string) (string, error) {
	if prior == "" {
		return "absent", nil
	}
	before := prior[strings.LastIndexByte(prior, '/')+1:]
	session, err := s.manifestField(prior+"/manifest", "session")
	if err != nil {
		return "", err
	}
	if session == s.session {
		if before, err = s.manifestField(prior+"/manifest", "previous_result"); err != nil {
			return "", err
		}
	}
	if before != "absent" && !validToken(before) {
		return "", unsupported{"límite de comentarios inválido"}
	}
	return before, nil
}

// commentVersions lee los base/head de cada bloque <!-- git-review-comment v1 -->,
// en el orden en que compare_keep arma los padres. Un bloque mal formado vuelve
// al shell. shared.md no entra en la generación (modo repositorio), pero un
// bloque ilegible ahí también lo publica el shell, así que se rechaza igual.
func commentVersions(paths ...string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(oid string) {
		if oid == "" || seen[oid] {
			return
		}
		seen[oid] = true
		out = append(out, oid)
	}
	for _, path := range paths {
		if !isRegularFile(path) {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, unsupported{"comentario ilegible"}
		}
		lines := awkRecords(raw)
		meta := false
		allowed := false
		heading := -2
		vals := map[string]string{}
		flush := func() error {
			base, head := vals["base"], vals["head"]
			vals = map[string]string{}
			meta = false
			if base == "" && head == "" {
				return nil
			}
			if !(hexOf(base, 40) || hexOf(base, 64)) || !(hexOf(head, 40) || hexOf(head, 64)) {
				return unsupported{"versión de comentario"}
			}
			add(base)
			add(head)
			return nil
		}
		for i, line := range lines {
			if strings.HasPrefix(line, "## ") && !meta {
				heading = i
				allowed = true
				continue
			}
			if !meta && allowed && (i == heading+1 || i == heading+2) && strings.HasPrefix(line, "<!-- git-review-comment ") {
				if line != "<!-- git-review-comment v1" {
					return nil, unsupported{"versión de comentario"}
				}
				meta = true
				vals = map[string]string{}
				continue
			}
			if meta && line == "-->" {
				if err := flush(); err != nil {
					return nil, err
				}
				continue
			}
			if meta {
				key, val, ok := strings.Cut(line, " ")
				if !ok || key == "" {
					return nil, unsupported{"versión de comentario"}
				}
				if _, dup := vals[key]; dup {
					return nil, unsupported{"versión de comentario"}
				}
				vals[key] = val
				continue
			}
			if allowed && i == heading+1 && strings.TrimSpace(line) != "" {
				allowed = false
			}
		}
		if meta {
			return nil, unsupported{"comentario sin cerrar"}
		}
	}
	return out, nil
}

func isRegularFile(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode().IsRegular()
}

func reviewTreeSafe(top string) bool {
	dir := top + "/.review"
	st, err := os.Lstat(dir)
	if err != nil {
		return os.IsNotExist(err)
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return false
	}
	doc := dir + "/comments.md"
	st, err = os.Lstat(doc)
	if err != nil {
		return os.IsNotExist(err)
	}
	return st.Mode().IsRegular()
}

// sameRegular es comments_same_file para dos rutas que tienen que ser
// archivos comunes. Las dos ausentes comparan igual.
func sameRegular(a, b string) (bool, error) {
	as, aerr := os.Lstat(a)
	bs, berr := os.Lstat(b)
	aGone := aerr != nil && os.IsNotExist(aerr)
	bGone := berr != nil && os.IsNotExist(berr)
	if aGone && bGone {
		return true, nil
	}
	if aerr != nil && !aGone {
		return false, unsupported{"archivo de comentarios ilegible"}
	}
	if berr != nil && !bGone {
		return false, unsupported{"archivo de comentarios ilegible"}
	}
	if aGone || bGone {
		return false, nil
	}
	if !as.Mode().IsRegular() || !bs.Mode().IsRegular() {
		return false, unsupported{"archivo de comentarios inseguro"}
	}
	ab, err := os.ReadFile(a)
	if err != nil {
		return false, unsupported{"archivo de comentarios ilegible"}
	}
	bb, err := os.ReadFile(b)
	if err != nil {
		return false, unsupported{"archivo de comentarios ilegible"}
	}
	return bytes.Equal(ab, bb), nil
}

// ── Abort ───────────────────────────────────────────────────────────────────

// abortTarget es resolve_abort_target: primero la rama de HEAD
// (review-fixes/<src>, review/<src> o la rama de origen de un --onto-source)
// si su review tiene undo; si no, las review/* con undo. Ninguna es el error
// del shell («no finish to abort»), resuelto en Go. Varias que no se
// desempatan por la salida registrada vuelven al shell, que las lista.
func (f *finCtx) abortTarget() (rb string, err error) {
	cur, cfg := f.r.cur, f.r.cfg
	switch {
	case strings.HasPrefix(cur, "review-fixes/"):
		rb = "review/" + strings.TrimPrefix(cur, "review-fixes/")
	case strings.HasPrefix(cur, "review/"):
		rb = cur
	case cfg.get("branch.review/"+cur+".reviewundohead") != "":
		rb = "review/" + cur
	}
	if rb != "" && cfg.get("branch."+rb+".reviewundohead") != "" {
		return rb, nil
	}
	out, code, gerr := git("for-each-ref", "--format=%(refname:short)", "refs/heads")
	if gerr != nil || code != 0 {
		return "", unsupported{"for-each-ref"}
	}
	var undos, completed []string
	for _, ref := range nonEmptyLines(string(out)) {
		if !strings.HasPrefix(ref, "review/") || cfg.get("branch."+ref+".reviewundohead") == "" {
			continue
		}
		undos = append(undos, ref)
		if cfg.get("branch."+ref+".reviewundoouthead") != "" {
			completed = append(completed, ref)
		}
	}
	switch {
	case len(undos) == 0:
		return "", notReview{stderr: []byte("error: no finish to abort\n"), code: 1}
	case len(undos) == 1:
		return undos[0], nil
	case len(completed) == 1:
		return completed[0], nil
	}
	return "", unsupported{"varios finish que deshacer"}
}

func (f *finCtx) loadAbort() (*finCtx, error) {
	cur := f.r.cur
	// Un cierre de workspace en HEAD tiene su propio camino (wsfinish.go).
	if f.r.cfg.get("branch."+cur+".reviewworkspacefinish") != "" || f.r.cfg.get("branch."+cur+".reviewworkspacepending") != "" {
		return f.loadWorkspaceAbort()
	}
	rb, err := f.abortTarget()
	if err != nil {
		return nil, err
	}
	asrc := strings.TrimPrefix(rb, "review/")
	if strings.ContainsAny(asrc, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}
	pfx := "branch." + rb + "."
	if f.r.cfg.get(pfx+"reviewundohead") == "" {
		return nil, unsupported{"sin undo en " + rb}
	}
	if f.r.cfg.get(pfx+"reviewresume") == "conflict" || f.r.cfg.get(pfx+"reviewworkspacefinish") != "" ||
		f.r.cfg.get(pfx+"reviewworkspacepending") != "" || f.r.cfg.get(pfx+"reviewworkspacepath") != "" {
		return nil, unsupported{"abort de un caso raro"}
	}
	f.rb, f.asrc = rb, asrc
	f.undoHead = f.r.cfg.get(pfx + "reviewundohead")
	f.undoKind = f.r.cfg.get(pfx + "reviewundokind")
	if f.undoKind == "" {
		f.undoKind = "fixes"
	}
	f.srcCreated = f.r.cfg.get(pfx + "reviewundosrccreated")
	if f.srcCreated == "" {
		f.srcCreated = "0"
	}
	// reviewundoeditstep es de un step materializado (reviewstep numérico).
	if f.r.cfg.get(pfx+"reviewundoeditstep") != "" {
		return nil, unsupported{"undo con paso"}
	}
	f.sourceBefore = f.r.cfg.get(pfx + "reviewundosourcebefore")
	if move := f.r.cfg.get(pfx + "reviewundosourcemove"); (f.sourceBefore != "") != (move == "1") {
		// Un --update-source que no llegó a mover la rama, o una marca suelta.
		return nil, unsupported{"update-source sin mover la rama"}
	}
	f.outHead = f.r.cfg.get(pfx + "reviewundoouthead")
	f.outTree = f.r.cfg.get(pfx + "reviewundoouttree")
	if f.outHead == "" || f.outTree == "" {
		return nil, unsupported{"finish sin salida registrada"}
	}
	if f.undoKind != "fixes" && f.undoKind != "onto-source" {
		return nil, unsupported{"reviewundokind " + f.undoKind}
	}
	outBranch := "review-fixes/" + asrc
	if f.undoKind == "onto-source" {
		outBranch = asrc
	}
	f.src = asrc
	heads, err := f.loadUndoTrees(rb, outBranch)
	if err != nil {
		return nil, err
	}
	if heads[rb] == "" {
		return nil, unsupported{"la rama de la review ya no existe"}
	}
	if f.sourceBefore != "" {
		// do_abort con source_move=1. Sin --force, y parado en la rama de
		// origen, un commit nuevo es el rechazo del shell. Con --force se
		// rebobina igual. Si ya no está en la punta y no hay fuerza, el shell
		// decide si sólo restaura la review.
		f.sourceNow = heads[asrc]
		target := f.r.cfg.get(pfx + "reviewtip")
		atTip := f.undoKind == "onto-source" && target != "" && f.sourceNow == target
		if !atTip {
			if f.sourceNow != "" && f.sourceNow != f.sourceBefore && f.sourceNow != target && !f.force && cur == f.asrc {
				return nil, dieMsg(f.asrc + " has changes since the finish; aborting would discard them. Use --force to discard.")
			}
			if f.sourceNow == "" && f.outHead != "" {
				return nil, dieMsg("the PR branch " + f.asrc + " was deleted after finish")
			}
			if !(f.force && f.outHead != "" && f.sourceNow != "") {
				return nil, unsupported{"la rama de origen no está en la punta"}
			}
		}
		f.rewind = atTip || (f.force && f.outHead != "" && f.sourceNow != "")
		if f.rewind && cur != asrc {
			// finish_require_source_worktree
			f.target = asrc
			busy, berr := f.checkedOutElsewhere()
			f.target = ""
			if berr != nil || busy {
				return nil, unsupported{"rama de origen en otro worktree"}
			}
		}
	}
	if cur != rb {
		// review_branch_checkout_available
		f.target = rb
		busy, berr := f.checkedOutElsewhere()
		f.target = ""
		if berr != nil || busy {
			return nil, unsupported{"rama de la review en otro worktree"}
		}
	}
	// Sin --force, el shell se niega si la rama del finish cambió. Sólo mira
	// el árbol de trabajo si HEAD está en ella; si no, sólo los commits.
	// --force descarta esos cambios. La rama ausente sigue en el shell.
	if now := heads[outBranch]; now == "" {
		return nil, unsupported{"la rama del finish ya no existe"}
	} else if !f.force && now != f.outHead {
		// Un undo a medias dejó la rama en la punta anterior: el shell no lo
		// trata como divergencia. Ese caso sigue en el shell.
		if cur == f.rb && f.sourceBefore != "" && now == f.sourceBefore {
			return nil, unsupported{"la rama del finish avanzó"}
		}
		return nil, finishDiverged(outBranch)
	}
	if !f.force && cur == outBranch {
		tree, err := f.snapshot()
		if err != nil {
			return nil, unsupported{"el árbol del finish cambió"}
		}
		if tree != f.outTree {
			return nil, finishDiverged(outBranch)
		}
	}
	f.checkoutTree = f.undoHead
	if err := softenIgnored(f.guardCheckout()); err != nil {
		return nil, err
	}
	f.checkoutTree = f.wtTree
	if err := softenIgnored(f.guardCheckout()); err != nil {
		return nil, err
	}
	if cur != rb || f.rewind {
		f.checkoutTree = "refs/heads/" + rb
		if err := softenIgnored(f.guardCheckout()); err != nil {
			return nil, err
		}
	}
	if f.rewind && cur != asrc {
		f.checkoutTree = f.sourceNow
		if err := softenIgnored(f.guardCheckout()); err != nil {
			return nil, err
		}
	}
	f.lockBranch = rb
	if err := f.loadFinishComments(rb); err != nil {
		return nil, err
	}
	if err := f.planUndo(); err != nil {
		return nil, err
	}
	return f, nil
}

// loadUndoTrees lee los árboles del undo y, en la misma llamada, el commit de
// cada rama pedida (refs/heads/<rama>; vacío si no existe).
func (f *finCtx) loadUndoTrees(branches ...string) (map[string]string, error) {
	// %(tree) evita el ^{tree}: en Windows git.exe se traga el ^.
	prefix := "refs/review-undo/" + f.asrc + "/"
	args := []string{"for-each-ref", "--format=%(refname) %(tree) %(objectname)", prefix}
	for _, b := range branches {
		args = append(args, "refs/heads/"+b)
	}
	out, code, err := git(args...)
	if err != nil || code != 0 {
		return nil, unsupported{"snapshot de undo ausente"}
	}
	heads := map[string]string{}
	var idx, wt string
	for _, line := range nonEmptyLines(string(out)) {
		fields := strings.Split(line, " ")
		if len(fields) != 3 {
			continue
		}
		name, tree, oid := fields[0], fields[1], fields[2]
		if b, ok := strings.CutPrefix(name, "refs/heads/"); ok {
			heads[b] = oid
			continue
		}
		if tree == "" {
			continue
		}
		switch strings.TrimPrefix(name, prefix) {
		case "index":
			idx = tree
		case "worktree":
			wt = tree
		}
	}
	if idx == "" || wt == "" {
		return nil, unsupported{"snapshot de undo ausente"}
	}
	f.idxTree, f.wtTree = idx, wt
	return heads, nil
}

// planUndo prepara la vuelta atrás de la publicación. Si el resultado no es el
// de un primer finish cubierto, no toca nada y vuelve al shell.
func (f *finCtx) planUndo() error {
	s := f.saveCtx
	if s.session == "" || s.context == "" {
		return nil
	}
	pointer := s.cmRoot + "/results/" + s.context + "/current"
	if !isRegularFile(pointer) {
		return unsupported{"resultado de comentarios ausente"}
	}
	raw, err := os.ReadFile(pointer)
	if err != nil {
		return unsupported{"resultado de comentarios ilegible"}
	}
	gen := strings.TrimRight(string(raw), "\n")
	if !validToken(gen) {
		return unsupported{"resultado de comentarios inválido"}
	}
	result := s.cmRoot + "/results/" + s.context + "/" + gen
	prev, err := s.manifestField(result+"/manifest", "previous_result")
	if err != nil || prev == "" {
		return unsupported{"límite de comentarios ausente"}
	}
	if err := s.validPrevious(prev); err != nil {
		return err
	}
	sess, err := s.manifestField(result+"/manifest", "session")
	if err != nil || sess != s.session {
		return unsupported{"el resultado no es de esta sesión"}
	}
	plan := &undoPlan{pointer: pointer, result: result, previous: prev}
	loc, err := s.manifestField(result+"/manifest", "shared_location")
	if err != nil {
		return err
	}
	if loc == "repository" {
		rev, err := s.manifestField(result+"/manifest", "shared_revision")
		if err != nil {
			return err
		}
		if rev != "" && rev != "absent" {
			branch, err := s.manifestField(result+"/delivery", "branch")
			if err != nil || branch != f.r.cur {
				return unsupported{"entrega de comentarios en otra rama"}
			}
			live := f.top + "/.review/comments.md"
			st, lerr := os.Lstat(live)
			switch {
			case lerr == nil && st.Mode().IsRegular():
				plan.sharedSrc = live
			case lerr == nil:
				return unsupported{"entrega de comentarios insegura"}
			case !os.IsNotExist(lerr):
				return unsupported{"entrega de comentarios ilegible"}
			}
		}
		plan.dropShared = !isRegularFile(s.ccDir + "/shared.md")
	} else if isRegularFile(result + "/shared.md") {
		plan.sharedSrc = result + "/shared.md"
	}
	if isRegularFile(result + "/local.md") {
		plan.localSrc = result + "/local.md"
	}
	// El shell compara cada documento con su revisión de frontera antes de
	// tocar el checkout. Si se negaría, o si el retenido desapareció y habría
	// que borrar el de la sesión, lo hace él: acá no borramos documentos.
	if err := f.undoBoundary(result, plan); err != nil {
		return err
	}
	f.undoPlan = plan
	return nil
}

// undoBoundary es el bucle de comments_plan_finish_undo. "absent" es una
// frontera presente: no es lo mismo que un campo vacío. En modo repositorio
// el shell fuerza la frontera de Shared a absent y toma el archivo vivo.
func (f *finCtx) undoBoundary(result string, plan *undoPlan) error {
	s := f.saveCtx
	localBoundary, err := s.manifestField(result+"/manifest", "local_revision")
	if err != nil {
		return err
	}
	if err := revisionBoundary(f.r.format, result+"/local.md", s.ccDir+"/local.md", localBoundary); err != nil {
		return err
	}
	sharedBoundary, err := s.manifestField(result+"/manifest", "shared_revision")
	if err != nil {
		return err
	}
	sharedSource := result + "/shared.md"
	loc, err := s.manifestField(result+"/manifest", "shared_location")
	if err != nil {
		return err
	}
	if loc == "repository" {
		sharedBoundary = "absent"
		if plan.sharedSrc != "" {
			sharedSource = plan.sharedSrc
		}
	}
	return revisionBoundary(f.r.format, sharedSource, s.ccDir+"/shared.md", sharedBoundary)
}

// revisionBoundary niega el abort cuando el shell lo negaría, y también
// cuando el origen está ausente y el destino no: el shell borra ese documento
// y este camino no lo borra.
func revisionBoundary(format, source, dest, boundary string) error {
	srcRev, err := docRevision(format, source)
	if err != nil {
		return err
	}
	dstRev, err := docRevision(format, dest)
	if err != nil {
		return err
	}
	if boundary == "" && srcRev != dstRev {
		return unsupported{"baseline de comentarios ausente"}
	}
	if boundary != "" && dstRev != boundary && dstRev != srcRev {
		return unsupported{"la preparación cambió después del finish"}
	}
	if srcRev == "absent" && dstRev != "absent" {
		return unsupported{"documento retenido ausente"}
	}
	return nil
}

// docRevision es comments_revision: el hash del blob, o absent si no hay archivo.
func docRevision(format, path string) (string, error) {
	st, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "absent", nil
		}
		return "", unsupported{"archivo de comentarios ilegible"}
	}
	if !st.Mode().IsRegular() {
		return "", unsupported{"archivo de comentarios inseguro"}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", unsupported{"archivo de comentarios ilegible"}
	}
	return blobID(format, raw), nil
}

// ── Escritura ───────────────────────────────────────────────────────────────

func (f *finCtx) write() (finishResult, error) {
	if f.prefix != "" {
		if err := os.Chdir(f.top); err != nil {
			return finishResult{}, unsupported{"no se pudo entrar al toplevel"}
		}
	}
	s := f.saveCtx
	if s.session != "" {
		if err := s.lock(); err != nil {
			return finishResult{}, err
		}
		if err := f.recheck(); err != nil {
			return finishResult{}, err
		}
	}
	if f.kind == "abort" {
		if f.ws.abort {
			return f.writeWorkspaceAbort()
		}
		return f.writeAbort()
	}
	if f.ws.active {
		return f.writeWorkspace()
	}
	return f.writeForward()
}

func (f *finCtx) recheck() error {
	s := f.saveCtx
	cfg, extra, err := loadConfigWith(finishConfigRE)
	if err != nil {
		return saveFailure{msg: "could not read review metadata", code: 1}
	}
	msg, session, context, owner := f.preflight(cfg)
	if msg != "" {
		return saveFailure{msg: msg, code: 1}
	}
	if session != s.session || context != s.context || owner != s.owner ||
		strings.Join(cfg.records, "\n") != strings.Join(s.r.cfg.records, "\n") || !sameExtra(extra, f.extra) {
		s.unlock()
		return unsupported{"la review cambió al tomar el lock"}
	}
	return nil
}

func (f *finCtx) preflight(cfg *config) (msg, session, context, owner string) {
	s := f.saveCtx
	store := s.r.storeDir()
	pfx := "branch." + f.lockBranch + "."
	session = cfg.get(pfx + "reviewcommentssession")
	context = cfg.get(pfx + "reviewcommentscontext")
	owner = cfg.get(pfx + "reviewcommentsowner")
	if session == "" && context == "" && owner == "" {
		if err := s.orphanClaim(f.lockBranch, store); err != nil {
			return "comments session ownership metadata is incomplete", "", "", ""
		}
		return "", "", "", ""
	}
	if owner != store {
		return "comments session belongs to another gitdir", session, context, owner
	}
	if !validToken(session) || (context != "" && !validToken(context)) {
		return "invalid comments context token", session, context, owner
	}
	if context != "" {
		o, err := s.manifestField(s.cmRoot+"/contexts/"+context+"/manifest", "owner_gitdir")
		if err != nil || o != store {
			return "comments context belongs to another gitdir", session, context, owner
		}
	}
	dir := s.cmRoot + "/sessions/" + session
	fields, err := s.manifestFields(dir + "/manifest")
	if err != nil || fields["session"] != session || fields["context"] != context ||
		fields["owner_gitdir"] != store || fields["custodian"] != f.lockBranch {
		return "comments session ownership does not match", session, context, owner
	}
	for _, p := range []string{dir + "/local.md", dir + "/shared.md"} {
		if !s.safeCommentsPath(p) {
			return "unsafe comments path: " + p, session, context, owner
		}
	}
	return "", session, context, owner
}

func (f *finCtx) writeForward() (finishResult, error) {
	if err := f.recordUndo(); err != nil {
		return finishResult{}, err
	}
	armUndo(func() {
		fmt.Fprintln(os.Stderr, "note: finish was interrupted; the undo point is recorded — recover with: git review finish --abort")
	})
	if err := gitLive("add", "-A"); err != nil {
		return finishResult{}, err
	}
	diff, err := gitExit("diff", "--cached", "--quiet", "--ignore-submodules=none", f.tip)
	if err != nil {
		return finishResult{}, saveFailure{msg: err.Error(), code: 1}
	}
	hasEdits := diff == 1
	if diff != 0 && diff != 1 {
		return finishResult{}, saveFailure{code: diff}
	}
	if hasEdits {
		if err := gitLive("commit", "-q", "-m", "review session ("+f.src+")"); err != nil {
			return finishResult{}, err
		}
		f.checkoutTree = f.tip
		if f.kind == "update" {
			f.checkoutTree = f.sourceHead
		}
		if err := f.checkoutGuardFailure(); err != nil {
			return finishResult{}, err
		}
	}
	dest := "review-fixes/" + f.src
	if f.kind == "onto" || f.kind == "update" {
		dest = f.src
	}
	if f.kind == "fixes" {
		code, gerr := gitExit("rev-parse", "--verify", "--quiet", "refs/heads/"+dest)
		if gerr != nil {
			return finishResult{}, saveFailure{code: 1}
		}
		if code == 0 {
			return finishResult{}, saveFailure{msg: dest + " already exists; remove it first\n" +
				"the undo point is still recorded — recover with: git review finish --abort", code: 1}
		}
		if err := gitLive("switch", "-q", "--no-overwrite-ignore", "-c", dest, f.tip); err != nil {
			return finishResult{}, err
		}
	} else if f.kind == "update" {
		if err := f.updateSource(hasEdits); err != nil {
			return finishResult{}, err
		}
	} else if err := f.switchOntoSource(); err != nil {
		return finishResult{}, err
	}
	if hasEdits {
		if err := f.applyPatch(f.tip, f.r.cur); err != nil {
			return finishResult{}, saveFailure{msg: "could not apply review changes onto " + dest + "\n" +
				"the undo point is still recorded — recover with: git review finish --abort", code: 1}
		}
	}
	note, cerr := f.recordExit(dest)
	if cerr != nil {
		// El shell imprime la nota y sale sin la línea humana.
		return finishResult{stderr: note}, cerr
	}
	if hasEdits {
		return finishResult{stdout: []byte(dest + " ready with your edits staged — review and commit\n"), stderr: note}, nil
	}
	return finishResult{stderr: append(note, []byte("no review changes to apply; on "+dest+" at the reviewed tip\n")...)}, nil
}

// switchOntoSource vuelve a leer la rama de origen después del commit de
// sesión. Un hook puede haberla movido; el oid guardado en el preflight ya no
// alcanza.
func (f *finCtx) switchOntoSource() error {
	code, gerr := gitExit("rev-parse", "--verify", "--quiet", "refs/heads/"+f.src)
	if gerr != nil {
		return saveFailure{code: 1}
	}
	if code == 0 {
		now, err := gitW(nil, "rev-parse", "--verify", "refs/heads/"+f.src)
		if err != nil {
			return err
		}
		if now != f.tip {
			return saveFailure{msg: "local " + f.src + " is not at the reviewed tip; move or delete it first\n" +
				"the undo point is still recorded — recover with: git review finish --abort", code: 1}
		}
		return gitLive("switch", "-q", "--no-overwrite-ignore", f.src)
	}
	return gitLive("switch", "-q", "--no-overwrite-ignore", "-c", f.src, f.tip)
}

// updateSource es la rama --update-source del shell: toma la rama de origen
// con un checkout (protege a los otros worktrees), anota que la movió y la
// adelanta a la punta con un merge --ff-only.
func (f *finCtx) updateSource(hasEdits bool) error {
	// Sin correcciones el índice ya es el árbol de la punta: alinear HEAD
	// para que el switch a la rama atrasada no arrastre un diff staged.
	if !hasEdits {
		if err := gitLive("reset", "-q", "--soft", f.tip); err != nil {
			return err
		}
	}
	if err := gitLive("switch", "-q", "--no-overwrite-ignore", f.src); err != nil {
		return saveFailure{msg: "could not switch to " + f.src + "; recover with git review finish --abort", code: 1}
	}
	if !f.headIs(f.src, f.sourceHead) {
		return saveFailure{msg: "local " + f.src + " changed during finish; recover with git review finish --abort", code: 1}
	}
	if err := gitConfig("branch."+f.r.cur+".reviewundosourcemove", "1"); err != nil {
		return err
	}
	// review_guard_nested_worktrees <punta>: el finish en Go no tiene
	// checkouts anidados (rejectUnusual y el guard los mandan al shell).
	if err := gitLive("-c", "merge.autostash=false", "merge", "--ff-only", "--no-squash", "--no-overwrite-ignore",
		"--quiet", f.tip); err != nil || !f.headIs(f.src, f.tip) {
		return saveFailure{msg: "could not fast-forward " + f.src + "; recover with git review finish --abort", code: 1}
	}
	return nil
}

// headIs: HEAD es la rama branch y apunta a oid.
func (f *finCtx) headIs(branch, oid string) bool {
	ref, code, err := gitOut("symbolic-ref", "--quiet", "HEAD")
	if err != nil || code != 0 || ref != "refs/heads/"+branch {
		return false
	}
	return oidIs("HEAD", oid)
}

// checkoutGuardFailure es el guard de después de escribir. Si el choque es un
// ignorado, el mensaje lleva la ruta, igual que el awk del shell.
func (f *finCtx) checkoutGuardFailure() error {
	err := f.guardCheckout()
	if err == nil {
		return nil
	}
	var c ignoredCollision
	if errors.As(err, &c) {
		return saveFailure{msg: "would overwrite an ignored working tree path: " + c.path, code: 1}
	}
	return saveFailure{msg: "would overwrite an ignored working tree path", code: 1}
}

func (f *finCtx) recordUndo() error {
	wt, err := f.snapshot()
	if err != nil {
		return saveFailure{msg: "could not capture the review working tree for undo", code: 1}
	}
	idx, err := gitW(nil, "write-tree")
	if err != nil {
		return err
	}
	idxCommit, err := gitW(nil, "commit-tree", idx, "-m", "git review finish undo (index)")
	if err != nil {
		return err
	}
	wtCommit, err := gitW(nil, "commit-tree", wt, "-m", "git review finish undo (worktree)")
	if err != nil {
		return err
	}
	ref := "refs/review-undo/" + f.src + "/"
	script := fmt.Sprintf("update %shead %s\nupdate %sindex %s\nupdate %sworktree %s\n",
		ref, f.r.head, ref, idxCommit, ref, wtCommit)
	if gitStdin(script, "update-ref", "--stdin") != nil {
		return saveFailure{code: 1}
	}
	pfx := "branch." + f.r.cur + "."
	if err := gitConfig(pfx+"reviewundohead", f.r.head); err != nil {
		return err
	}
	kind, created := "fixes", "1"
	if f.kind == "onto" || f.kind == "update" {
		kind = "onto-source"
		if f.oids["refs/heads/"+f.src] != "" {
			created = "0"
		}
	}
	if err := gitConfig(pfx+"reviewundokind", kind); err != nil {
		return err
	}
	if f.kind == "update" {
		if err := gitConfig(pfx+"reviewundosourcebefore", f.sourceHead); err != nil {
			return err
		}
		if _, err := gitW(nil, "update-ref", ref+"source-before", f.sourceHead); err != nil {
			return err
		}
	}
	if err := gitConfig(pfx+"reviewundosrccreated", created); err != nil {
		return err
	}
	if f.r.key("reviewundoeditstep") != "" {
		gitQuiet("config", "--unset", pfx+"reviewundoeditstep")
	}
	if f.r.key("reviewundoeditold") != "" {
		gitQuiet("config", "--unset", pfx+"reviewundoeditold")
	}
	return nil
}

func (f *finCtx) applyPatch(from, to string) error {
	patch, err := gitBytes("-c", "diff.relative=false", "diff-tree", "--no-commit-id", "-r", "--patch", "--binary",
		"--full-index", "--find-renames", "--no-color", "--no-ext-diff", "--no-textconv", "--submodule=short",
		"--ignore-submodules=dirty", "--src-prefix=a/", "--dst-prefix=b/", from, to, "--")
	if err != nil {
		return err
	}
	if len(patch) == 0 {
		return nil
	}
	cmd := gitCmd("apply", "--binary", "--whitespace=nowarn", "--index", "--3way")
	cmd.Stdin = bytes.NewReader(patch)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	return nil
}

// recordExit publica los comentarios, anota la salida y arma la nota. La nota
// sale aunque la publicación falle; el error de comentarios ya se imprimió.
func (f *finCtx) recordExit(dest string) ([]byte, error) {
	// Las ediciones ya están en el destino: falta sólo publicar y anotar.
	shield()
	cmt := f.finishComments(dest)
	tree, err := f.snapshot()
	if err != nil {
		return nil, saveFailure{msg: "could not capture the finish destination for undo", code: 1}
	}
	head, err := gitW(nil, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	pfx := "branch." + f.r.cur + "."
	if err := gitConfig(pfx+"reviewundoouthead", head); err != nil {
		return nil, err
	}
	if err := gitConfig(pfx+"reviewundoouttree", tree); err != nil {
		return nil, err
	}
	note := "note: commits you make on " + dest + " are kept, and uncommitted edits too while you stay on " + dest
	if f.advice {
		note += " — git review finish --abort refuses to discard them without --force"
	}
	note += ".\n"
	f.unlock()
	if cmt != nil {
		return []byte(note), cmt
	}
	return []byte(note), nil
}

func (f *finCtx) writeAbort() (finishResult, error) {
	f.abandon = f.rollbackUndo
	if err := f.beginUndo(); err != nil {
		return finishResult{}, err
	}
	cur, rewound := f.r.cur, false
	if f.rewind {
		// Retiene el checkout de la rama de origen hasta rebobinarla: soltarlo
		// antes dejaría que otro worktree abra la punta.
		if cur != f.asrc {
			if err := gitLive("switch", "-q", "--no-overwrite-ignore", f.asrc); err != nil {
				f.rollbackUndo()
				return finishResult{}, err
			}
			for _, tree := range []string{"refs/heads/" + f.rb, f.undoHead, f.wtTree} {
				f.checkoutTree = tree
				if err := f.checkoutGuardFailure(); err != nil {
					f.rollbackUndo()
					return finishResult{}, err
				}
			}
		}
		if ref, code, err := gitOut("symbolic-ref", "--quiet", "HEAD"); err != nil || code != 0 || ref != "refs/heads/"+f.asrc {
			f.rollbackUndo()
			return finishResult{}, saveFailure{msg: "could not take over the PR branch " + f.asrc + " to undo finish", code: 1}
		}
		// Con la rama del PR ya rebobinada hay que llegar a la review.
		shield()
		if err := gitLive("update-ref", "refs/heads/"+f.asrc, f.sourceBefore, f.sourceNow); err != nil {
			f.rollbackUndo()
			return finishResult{}, err
		}
		cur, rewound = f.asrc, true
	}
	// Ya en review/<src> (volvió a mano) no hay switch ni segunda guarda.
	if cur != f.rb {
		if err := gitLive("switch", "-q", "--discard-changes", "--no-overwrite-ignore", f.rb); err != nil {
			if rewound {
				if ref, code, gerr := gitOut("symbolic-ref", "--quiet", "HEAD"); gerr == nil && code == 0 && ref == "refs/heads/"+f.asrc {
					_ = gitLive("update-ref", "refs/heads/"+f.asrc, f.sourceNow, f.sourceBefore)
				}
			}
			f.rollbackUndo()
			// El shell sale con `exit 1`, no con el código del switch.
			return finishResult{}, saveFailure{code: 1}
		}
		f.checkoutTree = f.undoHead
		if err := f.checkoutGuardFailure(); err != nil {
			f.rollbackUndo()
			return finishResult{}, err
		}
		f.checkoutTree = f.wtTree
		if err := f.checkoutGuardFailure(); err != nil {
			f.rollbackUndo()
			return finishResult{}, err
		}
	}
	// De vuelta en la review: restaurar sus ediciones no se deja por la mitad.
	shield()
	if err := gitLive("reset", "-q", "--hard", f.undoHead); err != nil {
		f.rollbackUndo()
		return finishResult{}, err
	}
	if err := gitLive("read-tree", "-m", "-u", f.wtTree); err != nil {
		f.rollbackUndo()
		return finishResult{}, err
	}
	if err := gitLive("read-tree", f.idxTree); err != nil {
		f.rollbackUndo()
		return finishResult{}, err
	}
	if err := f.dropDestination(); err != nil {
		f.rollbackUndo()
		return finishResult{}, err
	}
	if err := f.restoreUndo(); err != nil {
		return finishResult{}, err
	}
	pfx := "branch." + f.rb + "."
	for _, k := range []string{"reviewresume", "reviewundohead", "reviewundokind", "reviewundosrccreated",
		"reviewundoeditstep", "reviewundoeditold", "reviewundoouthead", "reviewundoouttree",
		"reviewundosourcebefore", "reviewundosourcemove"} {
		if f.r.cfg.get(pfx+k) != "" {
			gitQuiet("config", "--unset", pfx+k)
		}
	}
	if err := f.deleteUndoRefs(); err != nil {
		return finishResult{}, err
	}
	f.unlock()
	return finishResult{stdout: []byte("aborted finish; back on " + f.rb + " — keep editing, then run git review finish\n")}, nil
}

func (f *finCtx) dropDestination() error {
	if f.undoKind == "onto-source" {
		if f.srcCreated == "1" {
			return gitNoOut("branch", "-D", f.asrc)
		}
		if f.outHead != "" && f.sourceBefore == "" {
			if gitStdin("", "update-ref", "refs/heads/"+f.asrc, f.outHead) != nil {
				return saveFailure{code: 1}
			}
		}
		return nil
	}
	if f.srcCreated == "1" {
		return gitNoOut("branch", "-D", "review-fixes/"+f.asrc)
	}
	return nil
}

func (f *finCtx) deleteUndoRefs() error {
	prefix := "refs/review-undo/" + f.asrc + "/"
	out, code, err := git("for-each-ref", "--format=%(refname)", prefix)
	if err != nil || code != 0 {
		return saveFailure{code: 1}
	}
	var b strings.Builder
	for _, ref := range nonEmptyLines(string(out)) {
		if strings.Contains(strings.TrimPrefix(ref, prefix), "/") {
			continue
		}
		fmt.Fprintf(&b, "delete %s\n", ref)
	}
	if b.Len() == 0 {
		return nil
	}
	if gitStdin(b.String(), "update-ref", "--stdin") != nil {
		return saveFailure{code: 1}
	}
	return nil
}

// ── Comentarios ─────────────────────────────────────────────────────────────

// finishComments es comments_finish_complete del caso común. Un fallo se
// imprime en el momento, como el shell, y la nota de salida se escribe igual.
// El orden es el del shell: pending, aplicar, publicar siempre, y recién
// después el mensaje exterior. Soltar el shared es sólo si las dos salieron.
func (f *finCtx) finishComments(dest string) error {
	s := f.saveCtx
	if s.session == "" || s.context == "" || f.deliver == "" {
		return nil
	}
	f.deliveryBranch = dest
	entry, err := f.commentsIndexEntry()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: code was extracted but Shared comments could not be prepared; the comments remain recoverable")
		return saveFailure{code: 1}
	}
	f.indexEntry = entry
	f.stagedEntry = ""
	applyFailed := false
	if f.deliver == "unchanged" {
		if isRegularFile(s.ccDir + "/shared.md") {
			if err := os.Remove(s.ccDir + "/source-conflict"); err != nil && !os.IsNotExist(err) {
				return saveFailure{code: 1}
			}
		}
		if err := f.writeDeliveryRecord(); err != nil {
			return err
		}
	} else {
		f.deliver = "pending"
		if err := f.writeDeliveryRecord(); err != nil {
			return err
		}
		if err := f.applyDelivery(); err != nil {
			applyFailed = true
			f.deliver = "pending"
		}
	}
	publishFailed := f.publish() != nil
	if applyFailed {
		fmt.Fprintln(os.Stderr, "error: code was extracted but Shared comments could not be prepared; the comments remain recoverable")
		return saveFailure{code: 1}
	}
	if publishFailed {
		fmt.Fprintln(os.Stderr, "error: code was extracted but comments results could not be retained; the preparation remains recoverable")
		return saveFailure{code: 1}
	}
	if err := f.releaseShared(""); err != nil {
		return saveFailure{code: 1}
	}
	return nil
}

func (f *finCtx) commentsIndexEntry() (string, error) {
	out, code, err := git("ls-files", "--stage", "--", ".review/comments.md")
	if err != nil || code != 0 {
		return "", err
	}
	line := strings.TrimRight(string(out), "\n")
	if line == "" {
		return "absent", nil
	}
	if strings.Contains(line, "\n") {
		return "", errors.New("unmerged")
	}
	if strings.HasPrefix(line, "100755 ") {
		f.commentMode = "100755"
	}
	return line, nil
}

// applyDelivery es comments_delivery_apply. No pisa un destino que ya no es la
// base. mktemp, cp y mv pasan por el gancho con la ruta que vería el shell.
func (f *finCtx) applyDelivery() error {
	s := f.saveCtx
	shared := s.ccDir + "/shared.md"
	dest := f.top + "/.review/comments.md"
	if !reviewTreeSafe(f.top) {
		fmt.Fprintln(os.Stderr, "error: Shared delivery destination is not a safe regular file")
		return saveFailure{code: 1}
	}
	if !isRegularFile(shared) {
		fmt.Fprintln(os.Stderr, "error: prepared Shared comments are absent")
		return saveFailure{code: 1}
	}
	oid, err := gitW(nil, "hash-object", "-w", "--no-filters", "--", shared)
	if err != nil {
		return err
	}
	if oid != f.commentBlob {
		fmt.Fprintln(os.Stderr, "error: Shared preparation changed during delivery")
		return saveFailure{code: 1}
	}
	same, err := sameRegular(shared, dest)
	if err != nil {
		return saveFailure{code: 1}
	}
	if same && isRegularFile(dest) {
		return f.stageAndDeliver()
	}
	if existsOrLink(s.ccDir + "/source-conflict") {
		if err := f.storePending(); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "error: source and retained Shared changed separately; compare and resolve both versions before delivery")
		return saveFailure{code: 1}
	}
	// El shell fija la revisión del destino antes de compararlo.
	pinned := "absent"
	if isRegularFile(dest) {
		pinned = blobID(f.r.format, mustRead(dest))
	}
	match, err := deliveryMatchesSource(f.top, s.ccDir+"/source-baseline.md", dest)
	if err != nil {
		return saveFailure{code: 1}
	}
	if !match {
		if err := f.storePending(); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "error: Shared destination changed; prepared comments and destination were preserved")
		return saveFailure{code: 1}
	}
	if err := os.MkdirAll(f.top+"/.review", 0o777); err != nil {
		return saveFailure{code: 1}
	}
	if err := injectArgs("mktemp", dest+".candidate.XXXXXX"); err != nil {
		return saveFailure{code: 1}
	}
	tmp, err := createTemp(dest + ".candidate")
	if err != nil {
		return saveFailure{code: 1}
	}
	if err := injectArgs("cp", shared, tmp); err != nil {
		fmt.Fprintf(os.Stderr, "error: could not write Shared candidate: %s\n", tmp)
		return saveFailure{code: 1}
	}
	raw, rerr := os.ReadFile(shared)
	if rerr != nil || os.WriteFile(tmp, raw, 0o600) != nil {
		fmt.Fprintf(os.Stderr, "error: could not write Shared candidate: %s\n", tmp)
		return saveFailure{code: 1}
	}
	if blobID(f.r.format, mustRead(tmp)) != f.commentBlob {
		fmt.Fprintf(os.Stderr, "error: Shared preparation changed; candidate preserved at %s\n", tmp)
		return saveFailure{code: 1}
	}
	if !reviewTreeSafe(f.top) {
		fmt.Fprintln(os.Stderr, "error: Shared delivery destination is not a safe regular file")
		return saveFailure{code: 1}
	}
	now := "absent"
	if isRegularFile(dest) {
		now = blobID(f.r.format, mustRead(dest))
	}
	if now != pinned {
		fmt.Fprintf(os.Stderr, "error: Shared destination changed; candidate preserved at %s\n", tmp)
		return saveFailure{code: 1}
	}
	if err := injectArgs("mv", tmp, dest); err != nil {
		fmt.Fprintf(os.Stderr, "error: could not prepare Shared comments; candidate preserved at %s\n", tmp)
		return saveFailure{code: 1}
	}
	if err := os.Rename(tmp, dest); err != nil {
		fmt.Fprintf(os.Stderr, "error: could not prepare Shared comments; candidate preserved at %s\n", tmp)
		return saveFailure{code: 1}
	}
	if err := injectAfterDestination(dest); err != nil {
		fmt.Fprintf(os.Stderr, "error: could not prepare Shared comments; candidate preserved at %s\n", tmp)
		return saveFailure{code: 1}
	}
	return f.stageAndDeliver()
}

// storePending deja la entrega en pending. En un finish ya lo está.
func (f *finCtx) storePending() error {
	if !f.rewritePending {
		return nil
	}
	f.deliver = "pending"
	return f.writeDeliveryRecord()
}

func (f *finCtx) stageAndDeliver() error {
	if err := f.stageShared(); err != nil {
		return err
	}
	mode := f.commentMode
	if mode == "" {
		mode = "100644"
	}
	f.stagedEntry = mode + " " + f.commentBlob + " 0\t.review/comments.md"
	f.deliver = "delivered"
	if err := f.writeDeliveryRecord(); err != nil {
		f.deliver = "pending"
		return err
	}
	if err := os.Remove(f.ccDir + "/source-conflict"); err != nil && !os.IsNotExist(err) {
		return saveFailure{code: 1}
	}
	return nil
}

// stageShared toma el lock del índice antes de mirar los bytes. Un lock ajeno
// se deja como está: no es de este proceso.
func (f *finCtx) stageShared() error {
	if _, err := os.Lstat(f.index + ".lock"); err == nil {
		fmt.Fprintln(os.Stderr, "error: could not stage Shared comments; the Git index is locked")
		return saveFailure{code: 1}
	}
	shared := f.ccDir + "/shared.md"
	dest := f.top + "/.review/comments.md"
	if err := f.deliveryBytesMatch(shared, dest); err != nil {
		return err
	}
	mode := f.commentMode
	if mode == "" {
		mode = "100644"
	}
	if strings.HasPrefix(f.indexEntry, "100755 ") {
		mode = "100755"
	}
	f.commentMode = mode
	expected := mode + " " + f.commentBlob + " 0\t.review/comments.md"
	current, err := f.indexStageLine()
	if err != nil {
		return err
	}
	if current != expected && current != f.indexEntry && current != f.stagedEntry {
		fmt.Fprintln(os.Stderr, "error: Shared index entry changed; staged comments and prepared prose were preserved")
		return saveFailure{code: 1}
	}
	if current != expected {
		if err := gitLive("update-index", "--add", "--cacheinfo", mode+","+f.commentBlob+",.review/comments.md"); err != nil {
			return err
		}
	}
	return f.deliveryBytesMatch(shared, dest)
}

func (f *finCtx) deliveryBytesMatch(paths ...string) error {
	for _, p := range paths {
		rev := "absent"
		if isRegularFile(p) {
			rev = blobID(f.r.format, mustRead(p))
		}
		if rev != f.commentBlob {
			fmt.Fprintln(os.Stderr, "error: Shared changed during delivery; prepared comments and destination were preserved")
			return saveFailure{code: 1}
		}
	}
	return nil
}

func (f *finCtx) indexStageLine() (string, error) {
	out, code, err := git("ls-files", "--stage", "--", ".review/comments.md")
	if err != nil || code != 0 {
		return "", saveFailure{code: 1}
	}
	line := strings.TrimRight(string(out), "\n")
	if line == "" {
		return "absent", nil
	}
	return line, nil
}

// writeDeliveryRecord es comments_delivery_state. Relee el índice sólo cuando
// el archivo todavía no existe; un pending posterior conserva staged_entry.
func (f *finCtx) writeDeliveryRecord() error {
	body := fmt.Sprintf("state\t%s\nbranch\t%s\nsource_branch\t%s\nroot\t%s\nindex_entry\t%s\nstaged_entry\t%s\n",
		f.deliver, f.deliveryBranch, f.r.cur, f.top, f.indexEntry, f.stagedEntry)
	path := f.ccDir + "/delivery"
	if err := injectArgs("mktemp", path+".candidate.XXXXXX"); err != nil {
		return saveFailure{code: 1}
	}
	tmp, err := createTemp(path + ".candidate")
	if err != nil {
		return saveFailure{code: 1}
	}
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		_ = os.Remove(tmp)
		return saveFailure{code: 1}
	}
	if err := injectArgs("mv", tmp, path); err != nil {
		return saveFailure{code: 1}
	}
	if err := os.Rename(tmp, path); err != nil {
		return saveFailure{code: 1}
	}
	return nil
}

func mustRead(path string) []byte {
	b, _ := os.ReadFile(path)
	return b
}

// publish es comments_publish del primer resultado de una review: el id de la
// generación depende del directorio temporal y del pid, así que dos corridas
// no quedan byte a byte y la paridad normaliza ese id.
func (f *finCtx) publish() error {
	s := f.saveCtx
	parent := s.cmRoot + "/results/" + s.context
	// El puntero tal como estaba: si otro lo cambia antes del rename, la
	// generación nueva no se publica (comments_publish, _cp_previous).
	pointerBefore, err := docRevision(s.r.format, parent+"/current")
	if err != nil {
		return saveFailure{code: 1}
	}
	if err := os.MkdirAll(parent, 0o777); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not create comments result directory")
		return saveFailure{code: 1}
	}
	// La plantilla, no el nombre creado: el patrón de la prueba es *.XXXXXX.
	if err := injectArgs("mktemp", "-d", parent+"/.generation.XXXXXX"); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not create comments generation")
		return saveFailure{code: 1}
	}
	tmp, err := os.MkdirTemp(parent, ".generation.")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: could not create comments generation")
		return saveFailure{code: 1}
	}
	// printf '%s\000' reutiliza el formato: ruta, NUL, pid, NUL.
	var id bytes.Buffer
	id.WriteString(tmp)
	id.WriteByte(0)
	id.WriteString(strconv.Itoa(os.Getpid()))
	id.WriteByte(0)
	gen := blobID(s.r.format, id.Bytes())
	dest := parent + "/" + gen
	if _, err := os.Lstat(dest); err == nil {
		fmt.Fprintln(os.Stderr, "error: comments generation already exists")
		return saveFailure{code: 1}
	}
	local, shared := "absent", "absent"
	if isRegularFile(s.ccDir + "/local.md") {
		if err := copyComments(s.ccDir+"/local.md", tmp+"/local.md"); err != nil {
			fmt.Fprintln(os.Stderr, "error: could not copy comments document: local")
			return saveFailure{code: 1}
		}
		local = "present"
	}
	// delivered y unchanged no copian shared.md (modo repositorio) pero el
	// manifiesto igual dice present. pending sí lo copia: todavía no hay blob.
	// El modo se decide con el delivery ya escrito, antes de esta función.
	repoMode := f.deliver == "delivered" || f.deliver == "unchanged"
	if isRegularFile(s.ccDir + "/shared.md") {
		shared = "present"
		if !repoMode {
			if err := copyComments(s.ccDir+"/shared.md", tmp+"/shared.md"); err != nil {
				fmt.Fprintln(os.Stderr, "error: could not copy comments document: shared")
				return saveFailure{code: 1}
			}
		}
	}
	for _, name := range []string{"source-baseline.md", "source-current.md", "source-previous.md", "source-conflict", "delivery"} {
		src := s.ccDir + "/" + name
		if isRegularFile(src) {
			if err := copyComments(src, tmp+"/"+name); err != nil {
				return saveFailure{code: 1}
			}
		}
	}
	localRev := "absent"
	if local == "present" {
		localRev = blobID(s.r.format, mustRead(tmp+"/local.md"))
	}
	sharedRev := "absent"
	if repoMode && shared == "present" {
		var err error
		sharedRev, err = f.publicationBoundary()
		if err != nil {
			return err
		}
	} else if shared == "present" {
		sharedRev = blobID(s.r.format, mustRead(tmp+"/shared.md"))
	}
	var man strings.Builder
	fmt.Fprintf(&man, "context\t%s\nlocal\t%s\nshared\t%s\n", s.context, local, shared)
	fmt.Fprintf(&man, "local_revision\t%s\nshared_revision\t%s\n", localRev, sharedRev)
	if repoMode {
		man.WriteString("shared_location\trepository\n")
	}
	session, _ := s.manifestField(s.manifest, "session")
	if session != "" {
		fmt.Fprintf(&man, "session\t%s\n", session)
		kind, _ := s.manifestField(s.manifest, "kind")
		if kind == "review" {
			prior, err := s.resultDir(s.context)
			if err != nil {
				return saveFailure{code: 1}
			}
			before, err := s.beforeFinish(prior)
			if err != nil {
				return saveFailure{code: 1}
			}
			fmt.Fprintf(&man, "previous_result\t%s\n", before)
		}
	}
	for _, key := range []string{"kind", "full_base", "last_tip"} {
		v, err := s.manifestField(s.manifest, key)
		if err != nil {
			return err
		}
		if v != "" {
			fmt.Fprintf(&man, "%s\t%s\n", key, v)
		}
	}
	cand := tmp + "/manifest.candidate"
	if err := os.WriteFile(cand, []byte(man.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not write comments generation manifest")
		return saveFailure{code: 1}
	}
	if err := injectArgs("mv", cand, tmp+"/manifest"); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not publish comments generation manifest")
		return saveFailure{code: 1}
	}
	if err := os.Rename(cand, tmp+"/manifest"); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not publish comments generation manifest")
		return saveFailure{code: 1}
	}
	if err := f.publicationStale(tmp, repoMode, sharedRev); err != nil {
		return err
	}
	if err := injectArgs("mv", tmp, dest); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not publish comments generation")
		return saveFailure{code: 1}
	}
	if err := os.Rename(tmp, dest); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not publish comments generation")
		return saveFailure{code: 1}
	}
	// compare_keep corre sobre lo copiado a la generación. Sin contornos borra
	// la ref (aunque no exista). Con base/head de commits, deja un lease.
	if f.retain {
		prior, err := s.resultDir(s.context)
		if err != nil {
			return saveFailure{code: 1}
		}
		if err := f.retainRevisions(dest, prior); err != nil {
			return err
		}
	}
	if err := injectArgs("mktemp", parent+"/current.candidate.XXXXXX"); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not create comments generation pointer")
		return saveFailure{code: 1}
	}
	ptr, err := createTemp(parent + "/current.candidate")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: could not create comments generation pointer")
		return saveFailure{code: 1}
	}
	if err := os.WriteFile(ptr, []byte(gen+"\n"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not write comments generation pointer")
		return saveFailure{code: 1}
	}
	cur := parent + "/current"
	if now, err := docRevision(s.r.format, cur); err != nil || now != pointerBefore {
		fmt.Fprintf(os.Stderr, "error: comments result is stale; candidate preserved at %s\n", ptr)
		return saveFailure{code: 4}
	}
	if err := injectArgs("mv", ptr, cur); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not publish comments generation pointer")
		return saveFailure{code: 1}
	}
	if err := os.Rename(ptr, cur); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not publish comments generation pointer")
		return saveFailure{code: 1}
	}
	return nil
}

// publicationBoundary es el límite del shared en modo repositorio. Si la prosa
// cambió desde la entrega, la generación no se publica y el delivery vuelve a
// pending conservando lo ya staged.
func (f *finCtx) publicationBoundary() (string, error) {
	s := f.saveCtx
	live := "absent"
	if isRegularFile(s.ccDir + "/shared.md") {
		live = blobID(s.r.format, mustRead(s.ccDir+"/shared.md"))
	}
	boundary := live
	if f.deliver == "delivered" {
		boundary = f.commentBlob
	} else if live != "absent" {
		boundary = "absent"
		if isRegularFile(s.ccDir + "/source-baseline.md") {
			boundary = blobID(s.r.format, mustRead(s.ccDir+"/source-baseline.md"))
		}
	}
	if live != boundary {
		f.deliver = "pending"
		if err := f.writeDeliveryRecord(); err != nil {
			return "", err
		}
		fmt.Fprintln(os.Stderr, "error: Shared preparation changed during finish; prepared comments were preserved")
		return "", saveFailure{code: 1}
	}
	return boundary, nil
}

// publicationStale repite la lectura del par después de copiar. Una edición
// concurrente no publica una generación mezclada.
func (f *finCtx) publicationStale(tmp string, repoMode bool, sharedRev string) error {
	s := f.saveCtx
	for _, doc := range []string{"local", "shared"} {
		src := s.ccDir + "/" + doc + ".md"
		copied := tmp + "/" + doc + ".md"
		if doc == "shared" && repoMode {
			actual := "absent"
			if isRegularFile(src) {
				actual = blobID(s.r.format, mustRead(src))
			}
			if actual != sharedRev {
				fmt.Fprintln(os.Stderr, "error: comments document is stale")
				return saveFailure{code: 4}
			}
			continue
		}
		if isRegularFile(copied) {
			if !bytes.Equal(mustRead(src), mustRead(copied)) {
				fmt.Fprintln(os.Stderr, "error: comments document is stale")
				return saveFailure{code: 4}
			}
		} else if isRegularFile(src) || existsOrLink(src) {
			fmt.Fprintln(os.Stderr, "error: comments document is stale")
			return saveFailure{code: 4}
		}
	}
	return nil
}

func copyComments(src, dst string) error {
	if err := injectArgs("cp", src, dst); err != nil {
		return err
	}
	return copyFile(src, dst)
}

// retainRevisions es compare_keep_comment_revisions sobre la generación ya
// publicada. La fecha del lease es «ahora» (el shell vacía GIT_AUTHOR_DATE),
// así que el id no se compara byte a byte: la paridad le quita la fecha.
func (f *finCtx) retainRevisions(dir, prior string) error {
	if prior == "" {
		return keepRevisions("refs/worktree/review-start/comments/"+f.context, dir+"/local.md", dir+"/shared.md")
	}
	return keepRevisions("refs/worktree/review-start/comments/"+f.context,
		dir+"/local.md", prior+"/local.md", dir+"/shared.md", prior+"/shared.md")
}

// keepRevisions es compare_keep_comment_revisions <documentos> en ese orden:
// los padres son los commits base/head sin repetir y los árboles van al
// árbol del lease. Una ruta vacía o ausente no aporta nada.
func keepRevisions(ref string, paths ...string) error {
	oids, err := commentVersions(paths...)
	if err != nil {
		return err
	}
	return keepOids(ref, oids)
}

// keepOids deja en ref un lease con esas revisiones, o la borra si ninguna
// existe.
func keepOids(ref string, oids []string) error {
	var parents, trees []string
	for _, oid := range oids {
		kind := objectType(oid)
		switch kind {
		case "commit":
			parents = append(parents, oid)
		case "tree":
			trees = append(trees, oid)
		}
	}
	if len(parents) == 0 && len(trees) == 0 {
		return gitNoOut("update-ref", "-d", ref)
	}
	var listing strings.Builder
	for _, t := range trees {
		fmt.Fprintf(&listing, "040000 tree %s\t%s\n", t, t)
	}
	tree, err := gitStdinOut(listing.String(), "mktree")
	if err != nil {
		return err
	}
	args := []string{"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost",
		"-c", "commit.gpgSign=false", "commit-tree", tree}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	args = append(args, "-m", "Compare comment revisions")
	// Fechas vacías, como el shell: pisan las que fija la paridad. En Windows la
	// primera copia de una variable gana, así que hay que sacarlas del entorno.
	lease, err := gitCleanEnv([]string{"GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE="}, args...)
	if err != nil {
		return err
	}
	return gitNoOut("update-ref", ref, lease)
}

func objectType(oid string) string {
	cmd := gitCmd("cat-file", "-t", oid)
	cmd.Env = append(withoutEnv("GIT_NO_LAZY_FETCH"), "GIT_NO_LAZY_FETCH=1")
	cmd.Stderr = io.Discard
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\n")
}

func withoutEnv(keys ...string) []string {
	drop := map[string]bool{}
	for _, k := range keys {
		drop[k] = true
	}
	var out []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if !drop[k] {
			out = append(out, e)
		}
	}
	return out
}

func gitCleanEnv(env []string, args ...string) (string, error) {
	cmd := gitCmd(args...)
	drop := map[string]bool{}
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		drop[k] = true
	}
	var filtered []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if !drop[k] {
			filtered = append(filtered, e)
		}
	}
	cmd.Env = append(filtered, env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", err
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func gitStdinOut(stdin string, args ...string) (string, error) {
	cmd := gitCmd(args...)
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", err
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// releaseShared corre después de publicar current. Un cambio del índice, del
// destino o de la prosa deja la entrega pending y no borra el documento.
// expected es la revisión que tiene que tener el Shared de la sesión; vacía,
// la publicada.
func (f *finCtx) releaseShared(expected string) error {
	s := f.saveCtx
	result, err := f.publishedResult()
	if err != nil || result == "" {
		return err
	}
	loc, err := s.manifestField(result+"/manifest", "shared_location")
	if err != nil {
		return saveFailure{code: 1}
	}
	if loc != "repository" {
		return nil
	}
	rev, err := s.manifestField(result+"/manifest", "shared_revision")
	if err != nil {
		return saveFailure{code: 1}
	}
	state, err := s.manifestField(result+"/delivery", "state")
	if err != nil {
		return saveFailure{code: 1}
	}
	if state == "delivered" {
		staged, err := s.manifestField(result+"/delivery", "staged_entry")
		if err != nil {
			return saveFailure{code: 1}
		}
		blob := deliveryBlob(staged)
		if blob == "" || rev != blob {
			fmt.Fprintln(os.Stderr, "error: Shared delivery does not match its published revision; the preparation was preserved")
			return saveFailure{code: 1}
		}
		index, err := f.indexStageLine()
		if err != nil {
			return err
		}
		destRev := "absent"
		if isRegularFile(f.top + "/.review/comments.md") {
			destRev = blobID(f.r.format, mustRead(f.top+"/.review/comments.md"))
		}
		if index != staged || destRev != blob {
			f.deliver = "pending"
			if err := f.writeDeliveryRecord(); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "error: Shared changed after staging; the preparation was preserved")
			return saveFailure{code: 1}
		}
	}
	shared := s.ccDir + "/shared.md"
	if !isRegularFile(shared) {
		return nil
	}
	if blobID(s.r.format, mustRead(shared)) != firstNonEmpty(expected, rev) {
		fmt.Fprintln(os.Stderr, "error: comments document is stale")
		f.deliver = "pending"
		if err := f.writeDeliveryRecord(); err != nil {
			return err
		}
		return saveFailure{code: 1}
	}
	if err := os.Remove(shared); err != nil {
		return saveFailure{code: 1}
	}
	return nil
}

func (f *finCtx) publishedResult() (string, error) {
	s := f.saveCtx
	cur := s.cmRoot + "/results/" + s.context + "/current"
	raw, err := os.ReadFile(cur)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", saveFailure{code: 1}
	}
	id := strings.TrimRight(string(raw), "\n")
	if id == "" {
		return "", nil
	}
	if !validToken(id) {
		return "", saveFailure{code: 1}
	}
	result := s.cmRoot + "/results/" + s.context + "/" + id
	if !isRegularFile(result + "/manifest") {
		fmt.Fprintln(os.Stderr, "error: incomplete comments generation")
		return "", saveFailure{code: 1}
	}
	return result, nil
}

// deliveryBlob es el blob de una línea staged_entry válida.
func deliveryBlob(entry string) string {
	fields := strings.Fields(entry)
	if len(fields) != 4 || (fields[0] != "100644" && fields[0] != "100755") || fields[2] != "0" || fields[3] != ".review/comments.md" {
		return ""
	}
	return fields[1]
}

func copyFile(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, raw, 0o644)
}

// beginUndo copia el Shared vivo antes del switch (el checkout lo borra) y
// retira el puntero current. Si git falla, rollbackUndo repone el puntero.
func (f *finCtx) beginUndo() error {
	p := f.undoPlan
	if p == nil {
		return nil
	}
	if p.sharedSrc != "" {
		raw, err := os.ReadFile(p.sharedSrc)
		if err != nil {
			return saveFailure{code: 1}
		}
		tmp, err := createTemp(f.ccDir + "/shared.md.undo")
		if err != nil {
			return saveFailure{code: 1}
		}
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			_ = os.Remove(tmp)
			return saveFailure{code: 1}
		}
		p.sharedSrc = tmp
		p.snapshot = tmp
	}
	raw, err := os.ReadFile(p.pointer)
	if err != nil {
		return saveFailure{code: 1}
	}
	p.saved = raw
	if p.previous == "absent" {
		if err := os.Remove(p.pointer); err != nil {
			p.saved = nil
			return saveFailure{code: 1}
		}
		return nil
	}
	if err := f.retractTo(p, raw); err != nil {
		if p.snapshot != "" {
			_ = os.Remove(p.snapshot)
			p.snapshot = ""
		}
		return err
	}
	return nil
}

// retractTo es comments_retract_finish_result con un resultado anterior: un
// candidato con el token, y comments_replace (otro candidato hermano, la
// relectura del puntero y el mv). Un fallo deja los candidatos, como el
// shell, y el puntero como estaba.
func (f *finCtx) retractTo(p *undoPlan, before []byte) error {
	fail := func(code int) error {
		p.saved = nil // el puntero no cambió: no hay nada que deshacer
		return saveFailure{code: code}
	}
	if err := injectArgs("mktemp", p.pointer+".candidate.XXXXXX"); err != nil {
		return fail(1)
	}
	tmp, err := createTemp(p.pointer + ".candidate")
	if err != nil {
		return fail(1)
	}
	if err := os.WriteFile(tmp, []byte(p.previous+"\n"), 0o600); err != nil {
		return fail(1)
	}
	if err := injectArgs("mktemp", p.pointer+".candidate.XXXXXX"); err != nil {
		fmt.Fprintln(os.Stderr, "error: could not create comments candidate")
		return fail(1)
	}
	cand, err := createTemp(p.pointer + ".candidate")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: could not create comments candidate")
		return fail(1)
	}
	if err := injectArgs("cp", tmp, cand); err != nil {
		fmt.Fprintf(os.Stderr, "error: could not write comments candidate: %s\n", cand)
		return fail(1)
	}
	if err := copyFile(tmp, cand); err != nil {
		fmt.Fprintf(os.Stderr, "error: could not write comments candidate: %s\n", cand)
		return fail(1)
	}
	if now, err := os.ReadFile(p.pointer); err != nil || !bytes.Equal(now, before) {
		fmt.Fprintf(os.Stderr, "error: comments document is stale; candidate preserved at %s\n", cand)
		return fail(4)
	}
	if err := injectArgs("mv", cand, p.pointer); err != nil {
		fmt.Fprintf(os.Stderr, "error: could not replace comments document; candidate preserved at %s\n", cand)
		return fail(1)
	}
	if err := os.Rename(cand, p.pointer); err != nil {
		fmt.Fprintf(os.Stderr, "error: could not replace comments document; candidate preserved at %s\n", cand)
		return fail(1)
	}
	_ = os.Remove(tmp)
	return nil
}

func (f *finCtx) rollbackUndo() {
	p := f.undoPlan
	if p == nil {
		return
	}
	if p.snapshot != "" {
		_ = os.Remove(p.snapshot)
		p.snapshot = ""
	}
	if p.saved == nil {
		return
	}
	// Sólo sobre el puntero que escribió el undo (comments_cleanup_finish_undo).
	if p.previous == "absent" {
		if !isRegularFile(p.pointer) {
			_ = os.WriteFile(p.pointer, p.saved, 0o600)
		}
		return
	}
	if now, err := os.ReadFile(p.pointer); err == nil && string(now) == p.previous+"\n" {
		_ = os.WriteFile(p.pointer, p.saved, 0o600)
	}
}

func (f *finCtx) restoreUndo() error {
	p := f.undoPlan
	if p == nil {
		return nil
	}
	s := f.saveCtx
	if p.localSrc != "" {
		if err := copyFile(p.localSrc, s.ccDir+"/local.md"); err != nil {
			return saveFailure{code: 1}
		}
	}
	if p.sharedSrc != "" && p.dropShared {
		if err := copyFile(p.sharedSrc, s.ccDir+"/shared.md"); err != nil {
			return saveFailure{code: 1}
		}
	}
	if p.snapshot != "" {
		_ = os.Remove(p.snapshot)
		p.snapshot = ""
	}
	_ = os.Remove(s.ccDir + "/delivery")
	return nil
}

// ── git ─────────────────────────────────────────────────────────────────────

func gitLive(args ...string) error {
	cmd := gitCmd(args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return gitResult(cmd)
}

func gitNoOut(args ...string) error {
	cmd := gitCmd(args...)
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	return gitResult(cmd)
}

func gitResult(cmd *exec.Cmd) error {
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return saveFailure{code: exit.ExitCode()}
	}
	if err != nil {
		return saveFailure{msg: err.Error(), code: 1}
	}
	return nil
}

func gitExit(args ...string) (int, error) {
	cmd := gitCmd(args...)
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return -1, err
}

func gitBytes(args ...string) ([]byte, error) {
	cmd := gitCmd(args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func gitConfig(key, value string) error {
	_, err := gitW(nil, "config", key, value)
	return err
}

// deliveryMatchesSource es comments_delivery_matches_source: el destino es la
// base de Shared, byte a byte o con la conversión de fin de línea que git le
// aplicó al sacarla (CRLF por LF en cada línea completa). Corre desde el
// toplevel, como el shell: check-attr y config corren con -C <top>.
func deliveryMatchesSource(top, src, dest string) (bool, error) {
	if same, err := sameRegular(src, dest); err != nil || same {
		return same, err
	}
	if !isRegularFile(src) || !isRegularFile(dest) || !eolConversion(top) {
		return false, nil
	}
	a, err := os.ReadFile(src)
	if err != nil {
		return false, unsupported{"archivo de comentarios ilegible"}
	}
	b, err := os.ReadFile(dest)
	if err != nil {
		return false, unsupported{"archivo de comentarios ilegible"}
	}
	if bytes.IndexByte(a, 0) >= 0 || bytes.IndexByte(b, 0) >= 0 {
		return false, nil
	}
	// tail -c 1 vacío: termina en LF o está vacío.
	finalLF := func(d []byte) bool { return len(d) == 0 || d[len(d)-1] == '\n' }
	if finalLF(a) != finalLF(b) {
		return false, nil
	}
	records := func(d []byte) []string {
		if len(d) == 0 {
			return nil
		}
		r := strings.Split(string(d), "\n")
		if d[len(d)-1] == '\n' {
			r = r[:len(r)-1]
		}
		return r
	}
	ra, rb := records(a), records(b)
	if len(ra) != len(rb) {
		return false, nil
	}
	for i := range ra {
		s, d := ra[i], rb[i]
		if s == d {
			continue
		}
		complete := i < len(ra)-1 || finalLF(a)
		if !complete || strings.HasSuffix(s, "\r") || s+"\r" != d {
			return false, nil
		}
	}
	return true, nil
}

// eolConversion es la parte de comments_delivery_matches_source que decide si
// el checkout puede convertir los fines de línea de .review/comments.md
// (atributos text/eol o core.autocrlf): sólo entonces compara línea a línea.
func eolConversion(top string) bool {
	out, code, err := git("-C", top, "check-attr", "text", "eol", "--", ".review/comments.md")
	if err != nil || code != 0 {
		return false
	}
	var text, eol string
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, ": ")
		if len(f) < 3 {
			continue
		}
		switch f[1] {
		case "text":
			text = f[2]
		case "eol":
			eol = f[2]
		}
	}
	switch text {
	case "unset":
		return false
	case "set", "auto":
		return true
	}
	if eol == "lf" || eol == "crlf" {
		return true
	}
	v, _, _ := gitOut("-C", top, "config", "--get", "core.autocrlf")
	if v != "input" {
		v, _, _ = gitOut("-C", top, "config", "--bool", "--get", "core.autocrlf")
	}
	return v == "true" || v == "input"
}
