package main

// save.go: `git review save [--porcelain]` para una review en el lugar (sin
// workspace administrado), en modo whole, walk o step con reviewstep=tip,
// que vuelve a una rama.
//
// Primero lee todo lo que el verbo en shell valida y, ante cualquier caso que
// no cubre, vuelve al shell sin haber escrito nada. Después escribe con los
// mismos comandos git y en el mismo orden que el shell, para que refs, config,
// índice, archivos y comentarios queden idénticos. Las lecturas sí se juntan:
// un rev-parse, una lectura de config y un for-each-ref; los hashes de los
// manifests y la lista de worktrees se calculan sin lanzar git.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

var (
	shortName = regexp.MustCompile(`~[0-9]`)
	globChars = "*?[\\"
)

type saveCtx struct {
	r                          *review
	top, prefix, index, common string
	extra                      map[string]string // core.* leídas junto con la review
	icase                      bool

	src, tip, saved, mode, target string
	// managed es reviewworkspacepath: un checkout administrado. save y abort
	// no vuelven a una rama, sueltan el HEAD (review_detach_checkout).
	managed       string
	checkoutTree  string          // árbol del checkout; vacío es refs/heads/<target> (save)
	detach        bool            // target es un commit (reviewreturncommit), no una rama
	allowNested   bool            // el guard cubre los checkouts anidados (start)
	scan          repoScan        // lo que listó snapshotCovered
	step          *stepState      // reviewstep=tip ya validado; la nota usa readRaw y countRaw
	refs          map[string]bool // refs/heads/... y refs/replace/... presentes
	savedBranches []string        // review-saved/<x>, en orden de for-each-ref

	cmRoot, ccDir, session, owner string
	targetClaimed                 bool // el destino ya tiene la misma sesión
	// commentBranch es la rama dueña de la sesión y commentTarget la que la
	// recibe. save las deja vacías y loadComments usa la review activa y la
	// rama guardada; continue las fija al revés y reutiliza el mismo camino.
	commentBranch, commentTarget string

	draftSrc, draft, savedDraft string
	draftExists, replaces       bool

	// guard deshace la operación si falla o llega una señal: abandon es lo
	// propio de cada verbo y después se suelta el lock.
	guard   *undo
	abandon func()
	// Estado de las escrituras, para el rollback como save_cleanup.
	lockDir, lockParentCreated, lockRootCreated string
	lockOwned                                   bool
	backup, candidate, manifest                 string
	moved                                       bool
	context                                     string
	addedContext, addedSession, addedOwner      string
	publishedRevision                           string
	reserved                                    bool
}

// slotTaken devuelve la rama que impide crear name: Git no puede guardar dos
// nombres cuando uno es el directorio del otro.
func slotTaken(name string, branches []string) string {
	for _, b := range branches {
		if strings.HasPrefix(b, name+"/") || strings.HasPrefix(name, b+"/") {
			return b
		}
	}
	return ""
}

// saveFailure: un error después de escribir. El shell muere con este mensaje y
// este código, y su trap deshace la custodia de comentarios.
type saveFailure struct {
	msg  string // sin el "error: ", vacío si git ya lo dijo
	code int
}

func (f saveFailure) Error() string { return f.msg }

// ignoredCollision es el camino que el shell rechaza con la ruta. Antes de
// escribir se vuelve a unsupported para que el shell dé el mensaje; después
// del commit de sesión el mensaje lo imprime Go, ya con la ruta.
type ignoredCollision struct{ path string }

func (e ignoredCollision) Error() string { return "el destino pisaría un archivo ignorado" }

func softenIgnored(err error) error {
	var c ignoredCollision
	if errors.As(err, &c) {
		return unsupported{"el destino pisaría un archivo ignorado"}
	}
	return err
}

type saveResult struct {
	stdout []byte
	wrote  bool
	ctx    *saveCtx // para limpiar después de imprimir el error, como el trap
}

func isSave(verb string, rest []string) bool {
	return verb == "save" && (len(rest) == 0 || (len(rest) == 1 && rest[0] == "--porcelain"))
}

// saveVerb hace el save. Con un error unsupported y wrote=false, nada cambió.
func saveVerb(porcelainOut bool, expect string) (saveResult, error) {
	s, err := loadSave(expect)
	if err != nil {
		if expect == "" && headRejected(err) {
			if n, ok := notOnReview("error: ", false); ok {
				return saveResult{}, n
			}
		}
		return saveResult{}, err
	}
	out, err := s.write()
	var u unsupported
	if errors.As(err, &u) {
		return saveResult{}, err // el lock ya se soltó: nada cambió
	}
	if err != nil {
		return saveResult{wrote: true, ctx: s}, err
	}
	if porcelainOut {
		return saveResult{wrote: true}, s.reply(expect)
	}
	return saveResult{stdout: out, wrote: true}, nil
}

// ── Lecturas ────────────────────────────────────────────────────────────────

func loadSave(expect string) (*saveCtx, error) {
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
	s := &saveCtx{r: &review{gitdir: lines[0], format: lines[1], head: lines[7]},
		top: lines[2], prefix: lines[3], index: abs(lines[4]), common: abs(lines[6])}
	if graft, err := os.Stat(abs(lines[5])); err == nil && graft.Size() > 0 {
		return nil, unsupported{"historia injertada"}
	}
	cur, ok := strings.CutPrefix(lines[8], "refs/heads/")
	if !ok || !strings.HasPrefix(cur, "review/") {
		return nil, unsupported{"no es una rama review/*"}
	}
	r := s.r
	r.cur = cur
	if r.format != "sha1" && r.format != "sha256" {
		return nil, unsupported{"formato de objetos " + r.format}
	}
	if r.cfg, s.extra, err = loadConfigWith(`^branch\..*\.review|^core\.(ignorecase|usereplacerefs)$`); err != nil {
		return nil, err
	}
	// review_close_init: el guard antes que nada.
	if expect != "" {
		guard, err := r.guardToken()
		if err != nil {
			return nil, err
		}
		if guard != expect {
			return nil, stateChanged()
		}
	}
	if s.prefix != "" {
		// review_enter_worktree_root
		if err := os.Chdir(s.top); err != nil {
			return nil, unsupported{"raíz del worktree"}
		}
	}
	if n, ok := pendingFinish(r); ok {
		return nil, n
	}
	s.src, s.tip = r.key("reviewsource"), r.key("reviewtip")
	if s.src == "" || s.tip == "" {
		return nil, unsupported{"faltan metadatos"}
	}
	s.saved = "review-saved/" + s.src
	s.icase = gitBool(s.extra, "core.ignorecase")
	if v, ok := s.extra["core.usereplacerefs"]; ok && !boolValue(v) {
		return nil, unsupported{"core.useReplaceRefs=false"}
	}

	mode, ok := r.cfg.lookup("branch." + cur + ".reviewmode")
	if !ok || mode == "" {
		mode = "whole"
	}
	if mode != "whole" && mode != "walk" && mode != "step" {
		return nil, unsupported{"modo " + mode}
	}
	// El checkout materializado (reviewstep numérico) es de la 0.10: se
	// rechaza sin escribir. Otro valor que no sea tip sigue en el shell.
	if mode == "step" {
		if err := rejectNonTip(cur, r.key("reviewstep")); err != nil {
			return nil, err
		}
	}
	s.mode = mode
	s.managed = r.key("reviewworkspacepath")
	ret, base := r.key("reviewreturn"), r.key("reviewbase")
	if s.managed != "" {
		// El shell no busca destino: suelta el HEAD y el checkout queda.
		ret, base = "", ""
	} else if oid, rerr := r.detachedReturn(ret); rerr != nil {
		return nil, rerr
	} else if oid != "" {
		// El commit gana: la rama de retorno y la base ni se miran.
		s.returnTo(oid)
		ret, base = "", ""
	}
	if strings.ContainsAny(ret+base+s.src, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}

	if err := s.loadRefs(ret, base); err != nil {
		return nil, err
	}
	if s.refs["refs/heads/"+s.saved] {
		return nil, unsupported{"la rama guardada ya existe"}
	}
	// review_require_branch_slot. La rama review-saved, sin nada más, también
	// ocupa el directorio y no está en savedBranches.
	slots := s.savedBranches
	if s.refs["refs/heads/review-saved"] {
		slots = append([]string{"review-saved"}, slots...)
	}
	if b := slotTaken(s.saved, slots); b != "" {
		return nil, pendingMsg("cannot create " + s.saved + ": branch " + b + " already exists")
	}
	for ref := range s.refs {
		if strings.HasPrefix(ref, "refs/replace/") {
			return nil, unsupported{"refs de reemplazo"}
		}
	}
	if s.managed == "" && s.target == "" {
		switch {
		case s.refs["refs/heads/"+ret]:
			s.target = ret
		case base != "" && s.refs["refs/heads/"+base]:
			s.target = base
		default:
			return nil, unsupported{"sin rama de retorno"}
		}
	}
	if err := r.resolveStore(); err != nil {
		return nil, err
	}
	// Lo anterior en el shell (la rama guardada y su lugar) ya pasó; el
	// destino y los ignorados los mira después.
	if err := s.loadComments(); err != nil {
		return nil, custodyRefusal(err)
	}
	if s.managed == "" {
		if !s.detach {
			if busy, err := s.checkedOutElsewhere(); err != nil || busy {
				return nil, unsupported{"rama de retorno en otro worktree"}
			}
		}
		s.allowNested = true
		if err := softenGuard(s.guardCheckout()); err != nil {
			return nil, err
		}
		// review_checkout_tree corre con el índice del snapshot, que todavía
		// no existe: con checkouts anidados se exige que no haya qué traspasar.
		if len(s.scan.nested) > 0 {
			if err := noHandoverInto(s.scan, s.targetTree(), s.icase); err != nil {
				return nil, err
			}
		}
	} else {
		// Sin switch no hay destino que proteger; el snapshot excluye los
		// checkouts anidados y los gitlinks staged como el shell.
		s.allowNested = true
		if _, err := s.snapshotCovered(); err != nil {
			return nil, err
		}
	}
	if err := s.loadDraft(); err != nil {
		return nil, err
	}
	if s.mode == "step" {
		// load_step_review_meta, antes del lock: un cursor o un rango que no
		// cubrimos vuelve al shell, que da su diagnóstico, sin haber escrito.
		r.src, r.tip = s.src, s.tip
		st, err := r.loadStep()
		if err != nil {
			return nil, err
		}
		s.step = st
	}
	return s, nil
}

func boolValue(v string) bool {
	switch strings.ToLower(v) {
	case "true", "yes", "on", "1":
		return true
	}
	return false
}

// gitBool: una clave booleana como la lee `git config --bool`; sin valor es true.
func gitBool(extra map[string]string, key string) bool {
	v, ok := extra[key]
	if !ok {
		return false
	}
	return v == "\x00novalue" || boolValue(v)
}

// loadConfigWith lee con una expresión más amplia que la de la review y separa
// los registros de la review (el snapshot del guard) del resto.
func loadConfigWith(re string) (*config, map[string]string, error) {
	out, code, err := git("config", "--null", "--get-regexp", re)
	if err != nil {
		return nil, nil, err
	}
	if code != 0 && code != 1 {
		return nil, nil, unsupported{"config falló"}
	}
	c := &config{values: map[string]string{}}
	extra := map[string]string{}
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		nl := bytes.IndexByte(entry, '\n')
		key := string(entry)
		if nl >= 0 {
			key = string(entry[:nl])
		}
		if !strings.HasPrefix(key, "branch.") || !strings.Contains(key[len("branch."):], ".review") {
			if nl < 0 {
				extra[key] = "\x00novalue"
			} else {
				extra[key] = string(entry[nl+1:])
			}
			continue
		}
		if nl < 0 {
			continue // clave sin valor: el awk no la registra
		}
		val := entry[nl+1:]
		var enc strings.Builder
		for _, b := range val {
			fmt.Fprintf(&enc, "\\0%03o", b)
		}
		c.records = append(c.records, key+"\t"+enc.String())
		c.values[key] = strings.TrimRight(string(val), "\n")
	}
	return c, extra, nil
}

// loadRefs: un for-each-ref para la rama guardada, el espacio review-saved,
// las refs de reemplazo y las ramas de retorno. Sin rama (el destino es un
// commit) no se pide refs/heads/: ese patrón lista todas las ramas.
func (s *saveCtx) loadRefs(ret, base string) error {
	patterns := []string{"refs/heads/review-saved", "refs/replace/"}
	if ret != "" {
		patterns = append(patterns, "refs/heads/"+ret)
	}
	if base != "" {
		patterns = append(patterns, "refs/heads/"+base)
	}
	out, code, err := git(append([]string{"for-each-ref", "--format=%(refname)"}, patterns...)...)
	if err != nil || code != 0 {
		return unsupported{"for-each-ref"}
	}
	s.refs = map[string]bool{}
	for _, ref := range nonEmptyLines(string(out)) {
		if s.refs[ref] {
			continue
		}
		s.refs[ref] = true
		if name, ok := strings.CutPrefix(ref, "refs/heads/"); ok && strings.HasPrefix(name, "review-saved/") {
			s.savedBranches = append(s.savedBranches, name)
		}
	}
	return nil
}

// detachedReturn es review_detached_return_commit: el commit en el que estaba
// HEAD si la review se abrió sin rama. Sin commit ni rama registrados el shell
// prueba con el historial de una versión anterior, y un commit que ya no está
// es un error suyo: los dos vuelven.
func (r *review) detachedReturn(ret string) (string, error) {
	want := r.key("reviewreturncommit")
	if want == "" {
		if ret == "" {
			return "", unsupported{"sin retorno registrado"}
		}
		return "", nil
	}
	oid, code, err := gitOut("rev-parse", "--verify", "--quiet", want+"^{commit}")
	if err != nil || code != 0 || oid != want {
		return "", unsupported{"commit de retorno ausente"}
	}
	return oid, nil
}

// returnTo fija un commit como destino del switch.
func (s *saveCtx) returnTo(oid string) {
	s.target, s.checkoutTree, s.detach = oid, oid, true
}

// targetTree es target_tree: el árbol que va a quedar en el checkout.
func (s *saveCtx) targetTree() string {
	if s.checkoutTree != "" {
		return s.checkoutTree
	}
	return "refs/heads/" + s.target
}

// switchBack son los argumentos del switch que vuelve a donde estaba HEAD.
func (s *saveCtx) switchBack() []string {
	args := []string{"switch", "-q", "--discard-changes", "--no-overwrite-ignore"}
	if s.detach {
		args = append(args, "--detach")
	}
	return append(args, s.target)
}

// checkedOutElsewhere: `git worktree list --porcelain | grep "branch <target>"`
// leído de los HEAD del worktree principal y de los vinculados.
func (s *saveCtx) checkedOutElsewhere() (bool, error) {
	heads := []string{filepath.Join(s.common, "HEAD")}
	linked, _ := filepath.Glob(filepath.Join(s.common, "worktrees", "*", "HEAD"))
	heads = append(heads, linked...)
	want := "ref: refs/heads/" + s.target
	for _, h := range heads {
		raw, err := os.ReadFile(h)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return false, err
		}
		if strings.TrimRight(string(raw), "\r\n") == want {
			return true, nil
		}
	}
	return false, nil
}

// ── Custodia de comentarios ─────────────────────────────────────────────────

func validToken(t string) bool { return stateToken.MatchString(t) }

// safeCommentsPath es comments_safe_path: ningún componente existente es un
// symlink ni un archivo especial, y sólo el último puede ser un archivo.
func (s *saveCtx) safeCommentsPath(p string) bool {
	if p != s.cmRoot && !strings.HasPrefix(p, s.cmRoot+"/") {
		return false
	}
	if strings.Contains(p+"/", "/../") || strings.Contains(p+"/", "/./") || strings.Contains(p+"/", "//") {
		return false
	}
	at, rest := s.cmRoot, strings.TrimPrefix(strings.TrimPrefix(p, s.cmRoot), "/")
	for {
		st, err := os.Lstat(at)
		exists := err == nil
		if exists && (st.Mode()&os.ModeSymlink != 0 || (!st.Mode().IsRegular() && !st.IsDir())) {
			return false
		}
		if rest == "" {
			return true
		}
		if exists && !st.IsDir() {
			return false
		}
		part, after, found := strings.Cut(rest, "/")
		at += "/" + part
		if found {
			rest = after
		} else {
			rest = ""
		}
	}
}

// bindComments fija el sentido de la custodia. save no lo declara y usa la
// review activa como origen y la rama guardada como destino; continue lo
// declara al revés antes de llamar.
func (s *saveCtx) bindComments() {
	if s.commentBranch == "" {
		s.commentBranch = s.r.cur
	}
	if s.commentTarget == "" {
		s.commentTarget = s.saved
	}
}

func (s *saveCtx) loadComments() error {
	// Un verbo que no resolvió el almacén (continue, finish) no cubre un
	// checkout aislado.
	if _, err := os.Lstat(s.r.gitdir + "/review-checkout-origin"); err == nil && s.r.store == "" {
		return unsupported{"checkout aislado"}
	}
	s.bindComments()
	r := s.r
	store := r.storeDir()
	s.cmRoot = store + "/review-comments"
	srcKey := "branch." + s.commentBranch + "."
	s.session = r.cfg.get(srcKey + "reviewcommentssession")
	s.owner = r.cfg.get(srcKey + "reviewcommentsowner")
	s.context = r.cfg.get(srcKey + "reviewcommentscontext")
	context := s.context
	if s.session == "" && context == "" && s.owner == "" {
		return unsupported{"review sin sesión de comentarios"}
	}
	if s.owner != store || !validToken(s.session) || (context != "" && !validToken(context)) {
		return unsupported{"sesión de comentarios ajena o inválida"}
	}
	if context != "" {
		owner, err := s.manifestField(s.cmRoot+"/contexts/"+context+"/manifest", "owner_gitdir")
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
	if fields["session"] != s.session || fields["context"] != context || fields["owner_gitdir"] != store || fields["custodian"] != s.commentBranch {
		return errCustody
	}
	for _, f := range []string{s.ccDir + "/local.md", s.ccDir + "/shared.md", s.cmRoot + "/locks/" + s.lockName() + ".lock/owner"} {
		if !s.safeCommentsPath(f) {
			return unsupported{"ruta de comentarios insegura"}
		}
	}
	// comments_transfer_preflight: el destino libre o ya con esta misma sesión.
	dstKey := "branch." + s.commentTarget + "."
	ts, to, tc := r.cfg.get(dstKey+"reviewcommentssession"), r.cfg.get(dstKey+"reviewcommentsowner"),
		r.cfg.get(dstKey+"reviewcommentscontext")
	if ts+to+tc != "" {
		if ts != s.session || to != s.owner || tc != context {
			return unsupported{"otra sesión de comentarios ocupa el destino"}
		}
		s.targetClaimed = true
	}
	return nil
}

// lockName: comments_lock "${cc_context:-$cc_session}".
func (s *saveCtx) lockName() string {
	if s.context != "" {
		return s.context
	}
	return s.session
}

// Los tres casos en los que comments_session_manifest, o la comparación que
// sigue, dice que la sesión no es de esta review. Por defecto vuelven al
// shell; quien no tiene ningún chequeo del shell entre medio los emite con
// custodyRefusal.
var (
	errDupManifest = unsupported{"manifest con campos repetidos"}
	errNoManifest  = unsupported{"manifest de comentarios ausente"}
	errCustody     = unsupported{"la sesión de comentarios no coincide"}
)

const custodyMsg = "comments session ownership does not match"

func isCustody(err error) bool {
	return err == error(errDupManifest) || err == error(errNoManifest) || err == error(errCustody)
}

func custodyRefusal(err error) error {
	if isCustody(err) {
		return pendingMsg(custodyMsg)
	}
	return err
}

// manifestField es comments_field: un campo que aparece a lo sumo una vez; ""
// si el archivo no existe.
func (s *saveCtx) manifestField(path, key string) (string, error) {
	if !s.safeCommentsPath(path) {
		return "", unsupported{"ruta de comentarios insegura"}
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", nil
	}
	if !st.Mode().IsRegular() {
		return "", unsupported{"ruta de comentarios insegura"}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", unsupported{"manifest ilegible"}
	}
	value, n := "", 0
	for _, line := range awkRecords(raw) {
		if k, v, _ := strings.Cut(line, "\t"); k == key {
			value, n = v, n+1
		}
	}
	if n > 1 {
		return "", errDupManifest
	}
	return value, nil
}

// manifestFields es comments_session_manifest: campos únicos de un manifest.
func (s *saveCtx) manifestFields(path string) (map[string]string, error) {
	if !s.safeCommentsPath(path) {
		return nil, unsupported{"ruta de comentarios insegura"}
	}
	st, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil, errNoManifest
	}
	if err != nil || !st.Mode().IsRegular() {
		return nil, unsupported{"ruta de comentarios insegura"}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, unsupported{"manifest ilegible"}
	}
	fields := map[string]string{}
	for _, line := range awkRecords(raw) {
		k, v, _ := strings.Cut(line, "\t")
		switch k {
		case "session", "context", "owner_gitdir", "custodian":
			if _, dup := fields[k]; dup {
				return nil, errDupManifest
			}
			fields[k] = v
		}
	}
	return fields, nil
}

// awkRecords: las líneas que ve awk (RS="\n"); sin registro vacío final.
func awkRecords(raw []byte) []string {
	s := string(raw)
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// ── Protección del checkout ─────────────────────────────────────────────────

// guardCheckout es review_guard_checkout_paths refs/heads/<target> sin
// worktrees anidados: los ignorados no pueden quedar bajo una ruta del árbol
// destino ni al revés. También descarta lo que el snapshot no cubre.
func (s *saveCtx) guardCheckout() error {
	ignored, err := s.snapshotCovered()
	if err != nil {
		return err
	}
	treeish := s.targetTree()
	if len(s.scan.nested) > 0 {
		g := &nestedGuard{root: s.top, icase: s.icase}
		if err := g.run(s.scan.nested, treeish); err != nil {
			return err
		}
	}
	if len(ignored) == 0 {
		return nil
	}
	tree, code, err := git("-c", "core.quotePath=false", "ls-tree", "-r", "--full-tree", treeish)
	if err != nil || code != 0 {
		return unsupported{"ls-tree del destino"}
	}
	var dest []string
	for _, line := range nonEmptyLines(string(tree)) {
		meta, path, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(path, `"`) {
			return unsupported{"ruta citada en el destino"}
		}
		dest = append(dest, meta+"\t"+path)
	}
	for _, p := range ignored {
		if needsQuote(p) {
			return unsupported{"ruta ignorada que git citaría"}
		}
	}
	collision, err := s.overlap(ignored, dest)
	if err != nil {
		return err
	}
	if collision != "" {
		return ignoredCollision{path: collision}
	}
	return nil
}

// snapshotCovered descarta lo que el snapshot no cubre (submódulos en el
// índice, repos anidados) y devuelve los ignorados, que guardCheckout
// compara con el destino.
// Con allowNested los checkouts anidados quedan en s.scan para el
// guard en lugar de volver al shell.
func (s *saveCtx) snapshotCovered() ([]string, error) {
	scan, err := scanRepo("", s.top)
	if err != nil {
		return nil, err
	}
	if !s.allowNested {
		if scan.hasGitlink {
			return nil, unsupported{"submódulo en el índice"}
		}
		if len(scan.nested) > 0 {
			return nil, unsupported{"repositorio anidado"}
		}
	}
	s.scan = scan
	return scan.ignored, nil
}

func zRecords(b []byte) []string {
	var out []string
	for _, r := range strings.Split(string(b), "\x00") {
		if r != "" {
			out = append(out, r)
		}
	}
	return out
}

// needsQuote: lo que core.quotePath=false todavía cita.
func needsQuote(p string) bool {
	for i := 0; i < len(p); i++ {
		if c := p[i]; c < 0x20 || c == 0x7f || c == '"' || c == '\\' {
			return true
		}
	}
	return false
}

// asciiUpper pliega sólo a-z. Con core.ignorecase el shell corre toupper de awk
// con LC_ALL=C.UTF-8, y el resultado sobre bytes no ASCII depende del awk: gawk
// (el de Git for Windows) pliega é en É, mawk y busybox no. Ver overlap.
func asciiUpper(p string) string {
	b := []byte(p)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - ('a' - 'A')
		}
	}
	return string(b)
}

func hasNonASCII(paths []string) bool {
	for _, p := range paths {
		for i := 0; i < len(p); i++ {
			if p[i] >= 0x80 {
				return true
			}
		}
	}
	return false
}

// overlap es review_check_worktree_overlap con records=true. Devuelve la ruta
// ignorada original que choca, o "" si no hay choque. Con core.ignorecase y
// rutas no ASCII prueba los dos plegados que puede usar el awk del shell; si
// no coinciden, el resultado depende del awk y el caso no está cubierto.
func (s *saveCtx) overlap(protectedPaths, destRecords []string) (string, error) {
	if !s.icase {
		return s.overlapWith(nil, protectedPaths, destRecords)
	}
	got, err := s.overlapWith(asciiUpper, protectedPaths, destRecords)
	if err != nil || !hasNonASCII(protectedPaths) && !hasNonASCII(destRecords) {
		return got, err
	}
	wide, err := s.overlapWith(strings.ToUpper, protectedPaths, destRecords)
	if err != nil {
		return "", err
	}
	if wide != got {
		return "", unsupported{"ruta no ASCII sin distinguir mayúsculas"}
	}
	return got, nil
}

// overlapWith compara con fold como clave (nil: sin plegar). El awk guarda $0,
// no la clave plegada, y un ancestro repetido se queda con la última.
func (s *saveCtx) overlapWith(fold func(string) string, protectedPaths, destRecords []string) (string, error) {
	key := func(p string) (string, error) {
		if runtime.GOOS == "windows" && shortName.MatchString(p) {
			return "", unsupported{"nombre corto de DOS"}
		}
		if fold != nil {
			p = fold(p)
		}
		return p, nil
	}
	protected, below := map[string]string{}, map[string]string{}
	for _, p := range protectedPaths {
		k, err := key(p)
		if err != nil {
			return "", err
		}
		if strings.HasSuffix(k, "/") {
			continue
		}
		protected[k] = p
		orig := p
		for i := strings.LastIndex(k, "/"); i >= 0; i = strings.LastIndex(k, "/") {
			k = k[:i]
			below[k] = orig
		}
	}
	for _, rec := range destRecords {
		meta, path, _ := strings.Cut(rec, "\t")
		k, err := key(path)
		if err != nil {
			return "", err
		}
		if !strings.HasPrefix(meta, "160000 ") {
			if orig := below[k]; orig != "" {
				return orig, nil
			}
		}
		for {
			if orig := protected[k]; orig != "" {
				return orig, nil
			}
			i := strings.LastIndex(k, "/")
			if i < 0 {
				break
			}
			k = k[:i]
		}
	}
	return "", nil
}

// ── Borrador del revisor ────────────────────────────────────────────────────

func (s *saveCtx) loadDraft() error {
	r := s.r
	s.draftSrc = r.key("reviewdraft")
	if s.draftSrc == "" {
		s.draftSrc = s.src
	}
	var err error
	if s.draft, err = draftFile(r.storeDir()+"/review-walkthrough", s.draftSrc); err != nil {
		return err
	}
	if s.savedDraft, err = draftFile(r.storeDir()+"/review-saved-walkthrough", s.draftSrc); err != nil {
		return err
	}
	s.draftExists = isRegular(s.draft)
	if !s.draftExists || !isRegular(s.savedDraft) {
		return nil
	}
	// walk_saved_draft_claims: ¿alguna review pausada lo reclama?
	for _, b := range s.savedBranches {
		filed := r.cfg.get("branch." + b + ".reviewdraftfiled")
		if filed != "1" && filed != "" {
			continue
		}
		name := r.cfg.get("branch." + b + ".reviewdraft")
		if name == "" {
			name = r.cfg.get("branch." + b + ".reviewsource")
		}
		if name == s.draftSrc {
			return unsupported{"otra review pausada reclama el borrador"}
		}
	}
	s.replaces = true
	return nil
}

// ── Escrituras ──────────────────────────────────────────────────────────────

// gitW ejecuta una escritura: stderr de git pasa tal cual, como en el shell.
func gitW(env []string, args ...string) (string, error) {
	cmd := gitCmd(args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), saveFailure{code: exit.ExitCode()}
	}
	if err != nil {
		return out.String(), saveFailure{msg: err.Error(), code: 1}
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func gitStdin(stdin string, args ...string) error {
	cmd := gitCmd(args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), io.Discard, os.Stderr
	return cmd.Run()
}

func blobID(format string, data []byte) string {
	p := &review{format: format}
	return p.hashBlob(data)
}

func tempName(base string) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return base + "." + hex.EncodeToString(b)
}

// createTemp es mktemp: un archivo nuevo y vacío, modo 0600.
func createTemp(pattern string) (string, error) {
	for i := 0; i < 100; i++ {
		name := tempName(pattern)
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			return name, f.Close()
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("mktemp")
}

// write hace las escrituras. Ante un error, quien llama imprime el mensaje y
// después llama a cleanup, en el orden del die y el trap del shell.
func (s *saveCtx) write() (out []byte, err error) {
	s.abandon = s.undoSave
	if err = s.lock(); err != nil {
		return nil, err
	}
	// La custodia se relee con el lock tomado y el candidato ya preparado
	// (comments_lock_branch y la segunda pasada de comments_transfer).
	if err = s.transferComments(); err != nil {
		return nil, err
	}

	tree, err := s.snapshot()
	if err != nil {
		return nil, saveFailure{msg: "could not capture the review working tree", code: 1}
	}
	commit, err := gitW(nil, "commit-tree", tree, "-p", s.tip, "-p", s.r.head, "-m", "git review save: "+s.src)
	if err != nil {
		return nil, err
	}
	if gitStdin(fmt.Sprintf("create refs/heads/%s %s\n", s.saved, commit), "update-ref", "--no-deref", "--stdin") != nil {
		return nil, saveFailure{msg: "could not create " + s.saved, code: 1}
	}
	s.reserved = true

	set := func(key, value string) error {
		_, err := gitW(nil, "config", "branch."+s.saved+"."+key, value)
		return err
	}
	cfgGet := func(key string) string { return s.r.key(key) }
	copyMeta := func(keys ...string) error {
		for _, k := range keys {
			if v := cfgGet(k); v != "" {
				if err := set(k, v); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err = set("reviewsavedlower", s.r.head); err != nil {
		return nil, err
	}
	var note string
	if err = set("reviewmode", s.mode); err != nil {
		return nil, err
	}
	switch s.mode {
	case "walk":
		if err = copyMeta("reviewwalkstep", "reviewwalkcount", "reviewwalkkeys", "reviewwalkfromdraft", "reviewwalkbase"); err != nil {
			return nil, err
		}
		step, count := cfgGet("reviewwalkstep"), cfgGet("reviewwalkcount")
		if step == "" {
			step = "?"
		}
		if count == "" {
			count = "?"
		}
		note = "walkthrough review on entry " + step + "/" + count
	case "step":
		// case step del shell con legacy_step=0: estas cuatro claves, en este
		// orden, y no reviewstepworkspaces. El snapshot, el commit y
		// reviewsavedlower ya quedaron como en whole.
		if err = copyMeta("reviewstart", "reviewcount", "reviewstep", "reviewreadstep"); err != nil {
			return nil, err
		}
		note = "on step " + s.step.readRaw + "/" + s.step.countRaw
	default:
		note = "whole-PR review"
	}
	if err = copyMeta("reviewsource", "reviewbase", "reviewbasecommit", "reviewrangefrom", "reviewtip", "reviewprevreviewed",
		"reviewlocal", "reviewdraft", "reviewreadonly", "reviewcomparebase", "reviewcomparetarget", "reviewworkspacepath",
		"reviewworkspacehistory"); err != nil {
		return nil, err
	}
	// La copia está completa: soltar el checkout y mudar la metadata no se
	// deja por la mitad.
	shield()
	if s.managed != "" {
		if detachCheckout(s.r.head) != nil {
			return nil, saveFailure{msg: "could not detach the review checkout; the saved code snapshot was kept", code: 1}
		}
	} else {
		key := "reviewreturn"
		if s.detach {
			key = "reviewreturncommit"
		}
		if err = set(key, s.target); err != nil {
			return nil, err
		}
		if _, err = gitW(nil, "read-tree", tree); err != nil {
			return nil, err
		}
		// review_checkout_tree: sin repos anidados (guardCheckout los descartó)
		// no hay rutas que transferir, y queda sólo el switch.
		if _, err = gitW(nil, s.switchBack()...); err != nil {
			return nil, saveFailure{msg: "could not return to " + s.target + "; the review and its saved code snapshot were kept", code: 1}
		}
	}

	filed := "0"
	if s.draftExists {
		if err = s.archiveDraft(); err != nil {
			return nil, err
		}
		filed = "1"
	}
	if err = set("reviewdraftfiled", filed); err != nil {
		return nil, err
	}
	if _, err = gitW(nil, "branch", "-D", s.r.cur); err != nil {
		return nil, err
	}
	s.reserved = false
	if s.commitComments() != nil {
		fmt.Fprintln(os.Stderr, "note: could not remove the comments rollback manifest")
	}
	if filed == "1" && sameFile(s.draft, s.savedDraft) {
		if os.Remove(s.draft) != nil {
			fmt.Fprintln(os.Stderr, "note: the original live draft was kept")
		}
	}
	s.unlock()
	if s.managed != "" {
		return []byte(fmt.Sprintf("saved review of %s (%s) as %s; retained %s\nresume it with git review continue\n",
			s.src, note, s.saved, s.managed)), nil
	}
	return []byte(fmt.Sprintf("saved review of %s (%s) as %s; returned to %s\nresume it with git review continue\n",
		s.src, note, s.saved, s.target)), nil
}

func sameFile(a, b string) bool {
	x, err1 := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// lock es comments_lock: un directorio por sesión con su dueño adentro.
func (s *saveCtx) lock() error {
	s.guard = armUndo(func() {
		if s.abandon != nil {
			s.abandon()
		}
		s.unlock()
	})
	locks := s.cmRoot + "/locks"
	if _, err := os.Lstat(s.cmRoot); err != nil {
		s.lockRootCreated = s.cmRoot
	}
	if _, err := os.Lstat(locks); err != nil {
		s.lockParentCreated = locks
	}
	if err := os.MkdirAll(locks, 0o777); err != nil {
		s.guard.disarm()
		return unsupported{"no se pudo crear el directorio de locks"}
	}
	s.lockDir = locks + "/" + s.lockName() + ".lock"
	if err := os.Mkdir(s.lockDir, 0o777); err != nil {
		s.lockOwned = true // para limpiar los padres creados
		s.lockDir = ""
		s.unlock()
		return unsupported{"contexto de comentarios bloqueado"}
	}
	s.lockOwned = true
	owner := fmt.Sprintf("pid\t%d\nowner_gitdir\t%s\n", os.Getpid(), s.r.storeDir())
	if err := os.WriteFile(s.lockDir+"/owner", []byte(owner), 0o666); err != nil {
		_ = os.Remove(s.lockDir)
		s.lockDir = ""
		s.unlock()
		return unsupported{"no se pudo registrar el dueño del lock"}
	}
	return nil
}

func (s *saveCtx) unlock() {
	s.guard.disarm()
	if !s.lockOwned {
		return
	}
	if s.lockDir != "" {
		raw, err := os.ReadFile(s.lockDir + "/owner")
		if err == nil && strings.Contains(string(raw), fmt.Sprintf("pid\t%d\n", os.Getpid())) {
			_ = os.Remove(s.lockDir + "/owner")
			_ = os.Remove(s.lockDir)
		}
	}
	s.lockOwned = false
	if s.lockParentCreated != "" {
		_ = os.Remove(s.lockParentCreated)
	}
	if s.lockRootCreated != "" {
		_ = os.Remove(s.lockRootCreated)
	}
}

// transferComments es comments_transfer: el manifest pasa a nombrar al destino
// como custodio, con copia para deshacer, y el destino reserva la sesión.
func (s *saveCtx) transferComments() error {
	s.bindComments()
	var err error
	if s.candidate, err = createTemp(s.ccDir + "/manifest.candidate"); err != nil {
		return saveFailure{code: 1}
	}
	if s.backup, err = createTemp(s.ccDir + "/manifest.rollback"); err != nil {
		return saveFailure{code: 1}
	}
	original, err := os.ReadFile(s.manifest)
	if err != nil || os.WriteFile(s.backup, original, 0o600) != nil {
		return saveFailure{code: 1}
	}
	originalRevision := blobID(s.r.format, original)
	var cand strings.Builder
	for _, line := range awkRecords(original) {
		if k, _, _ := strings.Cut(line, "\t"); k == "custodian" {
			line = "custodian\t" + s.commentTarget
		}
		cand.WriteString(line + "\n")
	}
	if os.WriteFile(s.candidate, []byte(cand.String()), 0o600) != nil {
		return saveFailure{code: 1}
	}
	if err := s.recheckCustody(); err != nil {
		return err
	}
	stale := func() bool {
		now, err := os.ReadFile(s.manifest)
		return err != nil || blobID(s.r.format, now) != originalRevision
	}
	if stale() {
		return saveFailure{msg: "comments document is stale; candidate preserved at " + s.candidate, code: 1}
	}
	if !s.targetClaimed {
		if s.context != "" {
			if _, err := gitW(nil, "config", "--local", "branch."+s.commentTarget+".reviewcommentscontext", s.context); err != nil {
				return saveFailure{code: 1} // comments_transfer || exit 1: git ya lo dijo
			}
			s.addedContext = s.context
		}
		if _, err := gitW(nil, "config", "--local", "branch."+s.commentTarget+".reviewcommentssession", s.session); err != nil {
			return saveFailure{code: 1}
		}
		s.addedSession = s.session
		if _, err := gitW(nil, "config", "--local", "branch."+s.commentTarget+".reviewcommentsowner", s.owner); err != nil {
			return saveFailure{code: 1}
		}
		s.addedOwner = s.owner
	}
	s.publishedRevision = blobID(s.r.format, []byte(cand.String()))
	if stale() {
		return saveFailure{msg: "comments document is stale; candidate preserved at " + s.candidate, code: 1}
	}
	if injectArgs("mv", s.candidate, s.manifest) != nil || os.Rename(s.candidate, s.manifest) != nil {
		return saveFailure{msg: "could not replace comments document; candidate preserved at " + s.candidate, code: 1}
	}
	s.moved = true
	return nil
}

// recheckCustody es comments_transfer_preflight releído en el borde de la
// publicación, con el candidato ya escrito: un cambio de custodia corta con el
// mismo mensaje que el shell y deja el candidato para recuperarlo. Cualquier otro
// cambio en la metadata de la review deshace lo hecho (candidato, copia y lock)
// y le pasa el verbo al shell, que todavía no escribió nada.
func (s *saveCtx) recheckCustody() error {
	s.bindComments()
	cfg, _, err := loadConfigWith(`^branch\..*\.review`)
	if err != nil {
		return saveFailure{msg: "could not read review metadata", code: 1}
	}
	src := func(k string) string { return cfg.get("branch." + s.commentBranch + ".reviewcomments" + k) }
	session, context, owner := src("session"), src("context"), src("owner")
	changed := saveFailure{msg: "comments session changed; candidate preserved at " + s.candidate, code: 1}
	if session+context+owner == "" {
		return changed
	}
	store := s.r.storeDir()
	if owner != store {
		return saveFailure{msg: "comments session belongs to another gitdir", code: 1}
	}
	if !validToken(session) || (context != "" && !validToken(context)) {
		return saveFailure{msg: "invalid comments context token", code: 1}
	}
	if context != "" {
		if o, err := s.manifestField(s.cmRoot+"/contexts/"+context+"/manifest", "owner_gitdir"); err != nil || o != store {
			return saveFailure{msg: "comments context belongs to another gitdir", code: 1}
		}
	}
	dir := s.cmRoot + "/sessions/" + session
	fields, err := s.manifestFields(dir + "/manifest")
	if err != nil || fields["session"] != session || fields["context"] != context ||
		fields["owner_gitdir"] != store || fields["custodian"] != s.commentBranch {
		return saveFailure{msg: "comments session ownership does not match", code: 1}
	}
	for _, f := range []string{dir + "/local.md", dir + "/shared.md"} {
		if !s.safeCommentsPath(f) {
			return saveFailure{msg: "unsafe comments path: " + f, code: 1}
		}
	}
	dst := func(k string) string { return cfg.get("branch." + s.commentTarget + ".reviewcomments" + k) }
	ts, to, tc := dst("session"), dst("owner"), dst("context")
	if ts+to+tc != "" && (ts != session || to != owner || tc != context) {
		return saveFailure{msg: "another comments session owns the destination", code: 1}
	}
	if session != s.session || context != s.context || owner != s.owner || (ts+to+tc != "") != s.targetClaimed {
		return changed
	}
	if strings.Join(cfg.records, "\n") != strings.Join(s.r.cfg.records, "\n") {
		_ = os.Remove(s.candidate)
		_ = os.Remove(s.backup)
		s.candidate, s.backup = "", ""
		s.unlock()
		return unsupported{"la review cambió al tomar el lock"}
	}
	return nil
}

func (s *saveCtx) commitComments() error {
	s.moved, s.addedContext, s.addedSession, s.addedOwner = false, "", "", ""
	if s.backup != "" {
		if err := os.Remove(s.backup); err != nil {
			return err
		}
		s.backup = ""
	}
	return nil
}

// rollbackComments es comments_transfer_rollback.
func (s *saveCtx) rollbackComments() error {
	if s.backup == "" {
		return nil
	}
	s.bindComments()
	if s.moved {
		now, err := os.ReadFile(s.manifest)
		if err != nil || blobID(s.r.format, now) != s.publishedRevision || os.Rename(s.backup, s.manifest) != nil {
			fmt.Fprintf(os.Stderr, "error: could not restore comments custody; original manifest preserved at %s\n", s.backup)
			return errors.New("rollback")
		}
	}
	failed := false
	for _, kv := range [][2]string{{"context", s.addedContext}, {"session", s.addedSession}, {"owner", s.addedOwner}} {
		if kv[1] == "" {
			continue
		}
		key := "branch." + s.commentTarget + ".reviewcomments" + kv[0]
		if gitStdin("", "config", "--local", "--unset", key, "^"+regexp.QuoteMeta(kv[1])+"$") != nil {
			if v, _, _ := git("config", "--local", key); strings.TrimRight(string(v), "\n") == kv[1] {
				failed = true
			}
		}
	}
	if failed {
		fmt.Fprintln(os.Stderr, "error: could not release destination comments metadata")
		return errors.New("rollback")
	}
	return s.commitComments()
}

// cleanup es save_cleanup con un código distinto de cero.
func (s *saveCtx) cleanup() { s.guard.run() }

func (s *saveCtx) undoSave() {
	_ = s.rollbackComments()
	s.unlock()
	if s.reserved {
		fmt.Fprintf(os.Stderr, "error: saving %s stopped after reserving %s; the original review was kept\n", s.src, s.saved)
	}
}

// snapshot es review_snapshot_worktree sin repos anidados ni submódulos:
// add -A sobre una copia del índice y write-tree.
func (s *saveCtx) snapshot() (string, error) {
	candidate, held, err := scratchIndex(s.index)
	if err != nil {
		return "", err
	}
	defer held.run()
	if err := copyPreserving(s.index, candidate); err != nil {
		return "", err
	}
	env := []string{"GIT_INDEX_FILE=" + candidate}
	add := []string{"-c", "core.splitIndex=false", "add", "-A"}
	if s.scan.hasGitlink || len(s.scan.nested) > 0 {
		excludes, nested, err := snapshotExcludes(env, s.top, s.tip)
		if err != nil {
			return "", err
		}
		if len(nested) > 0 {
			args := append([]string{"-c", "core.splitIndex=false", "--no-literal-pathspecs", "add", "-u", "--", ":/"}, excludes...)
			if _, err := gitW(env, args...); err != nil {
				return "", err
			}
			excludes = append(excludes, nested...)
		}
		if len(excludes) > 0 {
			add = append([]string{"-c", "core.splitIndex=false", "--no-literal-pathspecs", "add", "-A", "--", ":/"}, excludes...)
		}
	}
	if _, err := gitW(env, add...); err != nil {
		return "", err
	}
	return gitW(env, "write-tree")
}

// copyPreserving es cp -p: contenido, permisos y fecha de modificación.
func copyPreserving(src, dst string) error {
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, raw, st.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Chmod(dst, st.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(dst, st.ModTime(), st.ModTime())
}

// archiveDraft mueve el borrador al archivo de reviews pausadas.
func (s *saveCtx) archiveDraft() error {
	if err := os.MkdirAll(filepath.Dir(s.savedDraft), 0o777); err != nil {
		return saveFailure{code: 1}
	}
	raw, err := os.ReadFile(s.draft)
	if err != nil {
		return saveFailure{code: 1}
	}
	if s.replaces {
		tmp, err := createTemp(s.savedDraft + ".save")
		if err != nil || os.WriteFile(tmp, raw, 0o600) != nil || os.Rename(tmp, s.savedDraft) != nil {
			return saveFailure{code: 1}
		}
		fmt.Fprintf(os.Stderr, "note: replaced an archived walkthrough draft for %s that no paused review could restore\n", s.draftSrc)
		return nil
	}
	f, err := os.OpenFile(s.savedDraft, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return saveFailure{msg: "could not archive the draft at " + s.savedDraft, code: 1}
	}
	_, werr := f.Write(raw)
	if cerr := f.Close(); werr != nil || cerr != nil {
		return saveFailure{msg: "could not archive the draft at " + s.savedDraft, code: 1}
	}
	return nil
}

// reply es `(review_saved_state)` del verbo, sobre el estado que Go ya dejó.
// La arma Go; si el caso no está cubierto, la arma el shell y no se escribe
// nada de lo que Go hubiera acumulado.
func (s *saveCtx) reply(expect string) error {
	out, err := savedState()
	if err != nil {
		if sh := shellSavedState(expect); sh != nil {
			return sh
		}
		return replyFallback{err.Error()}
	}
	if _, werr := os.Stdout.Write(out); werr != nil {
		return saveFailure{msg: werr.Error(), code: 1}
	}
	return nil
}

// shellSavedState es el reply original: el shell carga la librería y corre
// review_saved_state. También es el respaldo cuando Go no cubre el caso.
func shellSavedState(expect string) error {
	script := `set -eu
prog="git review save"
porcelain=1
. "${GIT_REVIEW_LIBEXEC:?}/git-review-lib.sh"
set +e
(review_saved_state)
_reply_status=$?
set -e
if [ "$_reply_status" -ne 0 ]; then
	echo "note: review saved; final state could not be read" >&2
fi`
	cmd := shellCmd("-c", script)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if expect != "" {
		cmd.Env = append(os.Environ(), "GIT_REVIEW_EXPECT_STATE="+expect)
	}
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return saveFailure{code: exit.ExitCode()}
		}
		return saveFailure{msg: err.Error(), code: 1}
	}
	return nil
}
