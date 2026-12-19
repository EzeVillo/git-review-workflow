package main

// abort.go: `git review abort`, con o sin --expect-state, para una review en
// el lugar (whole, walk o step con reviewstep=tip) que vuelve a una rama.
//
// El shell no transfiere los comentarios: los descarta (rm de la sesión) tras
// el lock. Se reutilizan el lock, la lectura de config y la protección del
// checkout de save. Ante cualquier caso que no cubre, vuelve al shell sin
// haber escrito nada. Después del lock, un fallo de custodia imprime el
// mensaje del shell y no lo vuelve a ejecutar.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// abortConfigRE incluye el marcador de delta (reviewworkflow*), que no vive
// en la sección de la rama. Las claves ajenas a branch.*.review van a extra
// y no entran en el guard.
const abortConfigRE = `^branch\..*\.review|^core\.(ignorecase|usereplacerefs)$|^reviewworkflow`

type refLeaf struct{ name, oid string }

type abortCtx struct {
	*saveCtx
	prev, marker, deltaRef, deltaOID string
	edits, undos, sessions           []refLeaf
	fixes                            bool
	// compare es reviewreadonly=1: sin marcador de delta, y la sesión que se
	// suelta es la de review-compare. cmp es lo que comments_retain_compare
	// publica, para cualquier sesión de comentarios de compare.
	compare    bool
	cmp        *comparePlan
	cmpSession bool // review_find_session compare <nombre>
}

func isAbort(verb string, rest []string) bool {
	return verb == "abort" && len(rest) == 0
}

// abortVerb cancela la review. Con un error unsupported y wrote=false, nada
// cambió (el lock, si se llegó a tomar, ya se soltó).
func abortVerb(expect string) (saveResult, error) {
	a, err := loadAbort(expect)
	if err != nil {
		if expect == "" && headRejected(err) {
			if n, ok := notOnReview("error: ", false); ok {
				return saveResult{}, n
			}
		}
		return saveResult{}, err
	}
	out, err := a.write()
	var u unsupported
	if errors.As(err, &u) {
		return saveResult{}, err
	}
	if err != nil {
		return saveResult{wrote: true, ctx: a.saveCtx}, err
	}
	return saveResult{stdout: out, wrote: true}, nil
}

// loadAbort lee todo lo que el verbo valida. No cambia de directorio: un
// rechazo tiene que ejecutar el shell desde el mismo lugar.
func loadAbort(expect string) (*abortCtx, error) {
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
	if graft, gerr := os.Stat(abs(lines[5])); gerr == nil && graft.Size() > 0 {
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
	if r.cfg, s.extra, err = loadConfigWith(abortConfigRE); err != nil {
		return nil, err
	}
	if expect != "" {
		guard, gerr := r.guardToken()
		if gerr != nil {
			return nil, gerr
		}
		if guard != expect {
			return nil, stateChanged()
		}
	}
	// Un cierre a workspace tiene su propio diagnóstico, como en el verbo.
	if n, ok := abortPendingFinish(r); ok {
		return nil, n
	}
	// Un undo o un conflicto de finish los resuelve el abort del shell.
	if r.key("reviewresume") == "conflict" || r.key("reviewundohead") != "" {
		return nil, unsupported{"cierre pendiente"}
	}
	s.managed = r.key("reviewworkspacepath")
	s.src = r.key("reviewsource")
	if s.src == "" {
		return nil, unsupported{"faltan metadatos"}
	}
	mode, ok := r.cfg.lookup("branch." + cur + ".reviewmode")
	if !ok || mode == "" {
		mode = "whole"
	}
	if mode != "whole" && mode != "walk" && mode != "step" {
		return nil, unsupported{"modo " + mode}
	}
	if mode == "step" && r.key("reviewstep") != "tip" {
		return nil, unsupported{"reviewstep distinto de tip"}
	}
	s.mode = mode
	ret, base := r.key("reviewreturn"), r.key("reviewbase")
	if s.managed != "" {
		// El shell no mira el retorno: no vuelve a ninguna rama.
		ret, base = "", ""
	} else if oid, rerr := r.detachedReturn(ret); rerr != nil {
		return nil, rerr
	} else if oid != "" {
		s.returnTo(oid)
		ret, base = "", ""
	}
	if strings.ContainsAny(ret+base+s.src, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}
	a := &abortCtx{saveCtx: s, compare: r.key("reviewreadonly") == "1"}
	if r.key("reviewlocal") == "1" {
		a.marker = "reviewworkflowlocal." + s.src + ".reviewed"
	} else {
		a.marker = "reviewworkflow." + s.src + ".reviewed"
	}
	a.prev = r.key("reviewprevreviewed")
	a.deltaRef = "refs/review-delta/" + blobID(r.format, []byte(a.marker))
	if err := a.loadRefs(ret, base); err != nil {
		return nil, err
	}
	for ref := range s.refs {
		if strings.HasPrefix(ref, "refs/replace/") {
			return nil, unsupported{"refs de reemplazo"}
		}
	}
	s.icase = gitBool(s.extra, "core.ignorecase")
	if v, ok := s.extra["core.usereplacerefs"]; ok && !boolValue(v) {
		return nil, unsupported{"core.useReplaceRefs=false"}
	}
	if err := r.resolveStore(); err != nil {
		return nil, err
	}
	if s.managed == "" {
		switch {
		case s.detach:
		case s.refs["refs/heads/"+ret]:
			s.target = ret
		case base != "" && s.refs["refs/heads/"+base]:
			s.target = base
		default:
			return nil, unsupported{"sin rama de retorno"}
		}
		if !s.detach {
			if busy, berr := s.checkedOutElsewhere(); berr != nil || busy {
				return nil, unsupported{"rama de retorno en otro worktree"}
			}
		}
		s.allowNested = true
		if err := softenGuard(s.guardCheckout()); err != nil {
			return nil, err
		}
		// review_checkout_tree con el índice vivo: nada que traspasar.
		if len(s.scan.nested) > 0 {
			if err := noHandover(s.top, s.targetTree()); err != nil {
				return nil, err
			}
		}
	}
	if err := a.loadComments(); err != nil {
		return nil, err
	}
	return a, nil
}

// loadRefs junta las ramas de retorno, el marcador de delta, las hojas de
// edits/undo y las sesiones de start. Una sola llamada.
func (a *abortCtx) loadRefs(ret, base string) error {
	s := a.saveCtx
	patterns := []string{
		"refs/heads/review-saved",
		"refs/replace/",
		"refs/heads/review-fixes/" + s.src,
		"refs/review-edits/" + s.src + "/",
		"refs/review-undo/" + s.src + "/",
		"refs/worktree/review-start/",
		"refs/worktree/review-compare/",
		"refs/review-delta/",
	}
	if ret != "" {
		patterns = append(patterns, "refs/heads/"+ret)
	}
	if base != "" && base != ret {
		patterns = append(patterns, "refs/heads/"+base)
	}
	out, code, err := git(append([]string{"for-each-ref", "--format=%(refname) %(objectname)"}, patterns...)...)
	if err != nil || code != 0 {
		return unsupported{"for-each-ref"}
	}
	s.refs = map[string]bool{}
	// review_drop_session start|compare "$src". compare_retain_objects mira la
	// sesión de compare con el nombre de la rama (review_find_session).
	kind := "start"
	if a.compare {
		kind = "compare"
	}
	keyed := "refs/worktree/review-" + kind + "/session-key/" + blobID(s.r.format, []byte(s.src))
	legacy := "refs/worktree/review-" + kind + "/session/" + s.src
	cmpName := strings.TrimPrefix(s.r.cur, "review/")
	cmpKeyed := "refs/worktree/review-compare/session-key/" + blobID(s.r.format, []byte(cmpName))
	cmpLegacy := "refs/worktree/review-compare/session/" + cmpName
	editP, undoP := "refs/review-edits/"+s.src+"/", "refs/review-undo/"+s.src+"/"
	for _, line := range nonEmptyLines(string(out)) {
		ref, oid, _ := strings.Cut(line, " ")
		if ref == cmpKeyed || ref == cmpLegacy {
			a.cmpSession = true
		}
		name := ref
		switch {
		case name == "refs/heads/"+ret || name == "refs/heads/"+base ||
			strings.HasPrefix(name, "refs/heads/review-saved/") || strings.HasPrefix(name, "refs/replace/") ||
			strings.HasPrefix(name, "refs/worktree/review-compare/comments/"):
			s.refs[name] = true
		case name == "refs/heads/review-fixes/"+s.src:
			a.fixes = true
		case name == a.deltaRef:
			a.deltaOID = oid
		case name == keyed || name == legacy:
			a.sessions = append(a.sessions, refLeaf{name, oid})
		case strings.HasPrefix(name, editP) && !strings.Contains(strings.TrimPrefix(name, editP), "/"):
			a.edits = append(a.edits, refLeaf{name, oid})
		case strings.HasPrefix(name, undoP) && !strings.Contains(strings.TrimPrefix(name, undoP), "/"):
			a.undos = append(a.undos, refLeaf{name, oid})
		}
	}
	return nil
}

// loadComments valida la sesión que abort va a borrar. Sin claves de
// comentarios sólo queda el control de huérfanos, que no toma el lock.
// Una sesión de compare con contexto se publica antes de borrarla
// (comments_retain_compare, compare.go).
func (a *abortCtx) loadComments() error {
	s := a.saveCtx
	store := s.r.storeDir()
	s.commentBranch = s.r.cur
	s.cmRoot = store + "/review-comments"
	pfx := "branch." + s.commentBranch + "."
	s.session = s.r.cfg.get(pfx + "reviewcommentssession")
	s.owner = s.r.cfg.get(pfx + "reviewcommentsowner")
	s.context = s.r.cfg.get(pfx + "reviewcommentscontext")
	if s.session == "" && s.context == "" && s.owner == "" {
		return s.orphanClaim(s.commentBranch, store)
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
		fields["owner_gitdir"] != store || fields["custodian"] != s.commentBranch {
		return unsupported{"la sesión de comentarios no coincide"}
	}
	for _, f := range []string{s.ccDir + "/local.md", s.ccDir + "/shared.md", s.cmRoot + "/locks/" + s.lockName() + ".lock/owner"} {
		if !s.safeCommentsPath(f) {
			return unsupported{"ruta de comentarios insegura"}
		}
	}
	kind, err := s.manifestField(s.manifest, "kind")
	if err != nil {
		return err
	}
	a.cmp, err = s.planCompare(kind, a.cmpSession, s.refs)
	return err
}

// write sigue el orden del shell: switch, borrar la sesión, borrar la rama,
// restaurar el delta, soltar la sesión de start y las hojas de edits/undo.
func (a *abortCtx) write() ([]byte, error) {
	s := a.saveCtx
	if s.session != "" {
		if err := s.lock(); err != nil {
			return nil, err
		}
		if err := a.recheck(); err != nil {
			return nil, err
		}
		if a.cmp != nil && a.cmp.publish {
			if err := s.publishCompare(a.cmp); err != nil {
				return nil, err
			}
		}
	}
	// Salir de la review y borrar lo suyo no se deja por la mitad.
	shield()
	if s.managed != "" {
		if err := detachCheckout(s.r.head); err != nil {
			return nil, err
		}
	} else if _, err := gitW(nil, s.switchBack()...); err != nil {
		return nil, err
	}
	if s.session != "" {
		if err := os.RemoveAll(s.ccDir); err != nil {
			return nil, saveFailure{msg: err.Error(), code: 1}
		}
	}
	if _, err := gitW(nil, "branch", "-D", s.r.cur); err != nil {
		return nil, err
	}
	if !a.compare {
		if err := a.syncDelta(); err != nil {
			return nil, err
		}
	}
	if err := a.deleteRefs(a.dropSessions(), true); err != nil {
		return nil, err
	}
	if err := a.deleteRefs(a.edits, false); err != nil {
		return nil, err
	}
	if a.fixes {
		if _, err := gitW(nil, "branch", "-D", "review-fixes/"+s.src); err != nil {
			return nil, err
		}
	}
	if err := a.deleteRefs(a.undos, false); err != nil {
		return nil, err
	}
	s.unlock()
	if s.managed != "" {
		return []byte(fmt.Sprintf("aborted review of %s; retained %s\n", s.src, s.managed)), nil
	}
	return []byte(fmt.Sprintf("aborted review of %s; returned to %s\n", s.src, s.target)), nil
}

// dropSessions: review_drop_session no hace nada mientras quede
// review-saved/<src>. La rama review/<src> ya se borró.
func (a *abortCtx) dropSessions() []refLeaf {
	if a.refs["refs/heads/review-saved/"+a.src] {
		return nil
	}
	return a.sessions
}

// recheck es el segundo comments_preflight_branch, ya con el lock. Un fallo
// de custodia es del shell (saveFailure: no se vuelve a ejecutar). Otro cambio
// de metadata suelta el lock y deja que el shell termine el abort.
func (a *abortCtx) recheck() error {
	s := a.saveCtx
	cfg, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return saveFailure{msg: "could not read review metadata", code: 1}
	}
	msg, session, context, owner := a.preflight(cfg)
	if msg != "" {
		return saveFailure{msg: msg, code: 1}
	}
	if session != s.session || context != s.context || owner != s.owner ||
		strings.Join(cfg.records, "\n") != strings.Join(s.r.cfg.records, "\n") || !sameExtra(extra, s.extra) {
		s.unlock()
		return unsupported{"la review cambió al tomar el lock"}
	}
	return nil
}

// preflight devuelve el mensaje del shell, sin el prefijo "error: ".
func (a *abortCtx) preflight(cfg *config) (msg, session, context, owner string) {
	s := a.saveCtx
	pfx := "branch." + s.r.cur + "."
	session = cfg.get(pfx + "reviewcommentssession")
	context = cfg.get(pfx + "reviewcommentscontext")
	owner = cfg.get(pfx + "reviewcommentsowner")
	store := s.r.storeDir()
	if session == "" && context == "" && owner == "" {
		if err := s.orphanClaim(s.r.cur, store); err != nil {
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
		fields["owner_gitdir"] != store || fields["custodian"] != s.r.cur {
		return "comments session ownership does not match", session, context, owner
	}
	for _, f := range []string{dir + "/local.md", dir + "/shared.md"} {
		if !s.safeCommentsPath(f) {
			return "unsafe comments path: " + f, session, context, owner
		}
	}
	return "", session, context, owner
}

func sameExtra(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// syncDelta es review_set_delta o review_unset_delta. El --unset del marcador
// ausente no debe verse: el shell lo descarta.
func (a *abortCtx) syncDelta() error {
	if a.prev != "" {
		ok, err := commitExists(a.prev)
		if err != nil {
			return saveFailure{code: 1}
		}
		if ok {
			if _, err := gitW(nil, "update-ref", a.deltaRef, a.prev); err != nil {
				return err
			}
		} else if a.deltaOID != "" {
			if _, err := gitW(nil, "update-ref", "-d", a.deltaRef); err != nil {
				return err
			}
		}
		_, err = gitW(nil, "config", a.marker, a.prev)
		return err
	}
	gitQuiet("config", "--unset", a.marker)
	if a.deltaOID != "" {
		if _, err := gitW(nil, "update-ref", "-d", a.deltaRef); err != nil {
			return err
		}
	}
	return nil
}

func (a *abortCtx) deleteRefs(refs []refLeaf, withOID bool) error {
	if len(refs) == 0 {
		return nil
	}
	var b strings.Builder
	for _, r := range refs {
		if withOID && r.oid != "" {
			fmt.Fprintf(&b, "delete %s %s\n", r.name, r.oid)
		} else {
			fmt.Fprintf(&b, "delete %s\n", r.name)
		}
	}
	if gitStdin(b.String(), "update-ref", "--no-deref", "--stdin") != nil {
		return saveFailure{code: 1}
	}
	return nil
}

// gitQuiet ejecuta git y tira las dos salidas. Para `config --unset` de un
// marcador que puede no existir (el shell hace 2>/dev/null || true).
func gitQuiet(args ...string) {
	cmd := gitCmd(args...)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	_ = cmd.Run()
}
