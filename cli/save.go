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
	"strings"
)

const globChars = "*?[\\"

type saveCtx struct {
	r                          *review
	top, prefix, index, common string
	grafts                     string
	extra                      map[string]string // core.* leídas junto con la review
	icase                      bool

	src, tip, saved, mode, target string
	// managed es reviewworkspacepath: un checkout administrado. save y abort
	// no vuelven a una rama, sueltan el HEAD (review_detach_checkout).
	managed       string
	altered       bool            // the history seen here is not the one of the objects
	checkoutTree  string          // árbol del checkout; vacío es refs/heads/<target> (save)
	detach        bool            // target es un commit (reviewreturncommit), no una rama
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
	configRE                     string // what was read, to read it again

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

// saveVerb hace el save. Con un error unsupported y wrote=false, nada cambió.
func saveVerb(porcelainOut bool, expect string) (outcome, error) {
	s, err := loadSave(expect)
	if err != nil {
		return outcome{}, err
	}
	out, err := s.write()
	if err != nil {
		return outcome{wrote: true, cleanup: s.cleanup}, err
	}
	if porcelainOut {
		return outcome{wrote: true}, s.reply(expect)
	}
	return outcome{stdout: out, wrote: true}, nil
}

// ── Lecturas ────────────────────────────────────────────────────────────────

func loadSave(expect string) (*saveCtx, error) {
	s, err := openActive(reviewConfigRE, expect)
	if err != nil {
		return nil, err
	}
	if err := s.enterRoot(); err != nil {
		return nil, err
	}
	r := s.r
	if n, ok := pendingFinish(r); ok {
		return nil, n
	}
	s.src, s.tip = r.key("reviewsource"), r.key("reviewtip")
	if s.src == "" || s.tip == "" {
		return nil, missingMetadata(r.cur, s.src)
	}
	s.saved = "review-saved/" + s.src
	if s.mode, err = readMode(r.cfg, r.cur); err != nil {
		return nil, err
	}
	if s.mode == "step" {
		r.src, r.tip = s.src, s.tip
		if s.step, err = r.loadStep(); err != nil {
			return nil, err
		}
	}
	if err := s.loadRefs(); err != nil {
		return nil, err
	}
	if s.refs["refs/heads/"+s.saved] {
		return nil, stopMsg(s.saved + " already exists; resume it with git review continue or discard it with git review forget --saved " + s.src)
	}
	// The branch review-saved alone also takes the directory.
	slots := s.savedBranches
	if s.refs["refs/heads/review-saved"] {
		slots = append([]string{"review-saved"}, slots...)
	}
	if b := slotTaken(s.saved, slots); b != "" {
		return nil, pendingMsg("cannot create " + s.saved + ": branch " + b + " already exists")
	}
	s.altered = alteredHistory(replaced(s.refs), s.grafts) != ""
	if err := s.takeCustody(r.cur); err != nil {
		return nil, err
	}
	s.commentTarget = s.saved
	if err := s.checkTarget(); err != nil {
		return nil, err
	}
	// An isolated checkout stays where it is: there is no branch to go back to.
	if s.managed = r.key("reviewworkspacepath"); s.managed != "" {
		s.scan, err = scanRepo("", s.top)
	} else {
		err = s.planReturn("save", " first")
	}
	if err != nil {
		return nil, err
	}
	return s, s.loadDraft()
}

// planReturn decides where verb leaves the checkout, and refuses when it cannot
// get there without losing files.
func (s *saveCtx) planReturn(verb, hint string) error {
	detached, err := s.returnCommit()
	if err != nil {
		return err
	}
	if !detached {
		if err := s.returnBranch(hint); err != nil {
			return err
		}
		busy, err := s.checkedOutElsewhere()
		if err != nil {
			return stopMsg("could not check worktrees for the return branch '" + s.target + "'")
		}
		if busy {
			return stopMsg("cannot " + verb + ": return branch '" + s.target +
				"' is checked out in another worktree; switch that worktree to a different branch and retry")
		}
	}
	return s.guardCheckout()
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
		return nil, nil, stopMsg("could not read review metadata")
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

// loadRefs reads the saved reviews, the replacement refs and the branches to
// return to.
func (s *saveCtx) loadRefs() error {
	patterns := append([]string{"refs/heads/review-saved", replaceBase()}, s.returnPatterns()...)
	out, code, err := git(append([]string{"for-each-ref", "--format=%(refname)"}, patterns...)...)
	if err != nil || code != 0 {
		return stopMsg("could not read the branches")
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

// returnCommit sets the target of a review that was opened from a detached
// HEAD.
func (s *saveCtx) returnCommit() (bool, error) {
	want := s.r.key("reviewreturncommit")
	if want == "" {
		return false, nil
	}
	oid, code, err := gitOut("rev-parse", "--verify", "--quiet", want+"^{commit}")
	if err != nil || code != 0 || oid != want {
		return false, stopMsg("starting commit '" + want + "' is unavailable")
	}
	s.returnTo(oid)
	return true, nil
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

// checkedOutElsewhere: the target is the branch of some worktree.
func (s *saveCtx) checkedOutElsewhere() (bool, error) {
	heads := []string{filepath.Join(s.common, "HEAD")}
	linked, _ := filepath.Glob(filepath.Join(s.common, "worktrees", "*", "HEAD"))
	for _, h := range append(heads, linked...) {
		raw, err := os.ReadFile(h)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		switch strings.TrimRight(string(raw), "\r\n") {
		case "ref: refs/heads/" + s.target:
			return true, nil
		case "ref: refs/heads/.invalid":
			// With reftable the files do not say it. Git does, slower.
			out, code, err := git("worktree", "list", "--porcelain")
			if err != nil || code != 0 {
				return false, stopMsg("could not list the worktrees")
			}
			for _, line := range nonEmptyLines(string(out)) {
				if line == "branch refs/heads/"+s.target {
					return true, nil
				}
			}
			return false, nil
		}
	}
	return false, nil
}

// ── Custodia de comentarios ─────────────────────────────────────────────────

func validToken(t string) bool { return stateToken.MatchString(t) }

// safeCommentsPath refuses a path outside the comments directory, or one where
// something that exists is a link or a special file: writing there would touch
// files that are not ours. Only the last component can be a file.
func (s *saveCtx) safeCommentsPath(p string) error {
	if p != s.cmRoot && !strings.HasPrefix(p, s.cmRoot+"/") {
		return unsafeComments(p)
	}
	if strings.Contains(p+"/", "/../") || strings.Contains(p+"/", "/./") || strings.Contains(p+"/", "//") {
		return unsafeComments(p)
	}
	at, rest := s.cmRoot, strings.TrimPrefix(strings.TrimPrefix(p, s.cmRoot), "/")
	for {
		st, err := os.Lstat(at)
		exists := err == nil
		if exists && (st.Mode()&os.ModeSymlink != 0 || (!st.Mode().IsRegular() && !st.IsDir())) {
			return unsafeComments(at)
		}
		if rest == "" {
			return nil
		}
		if exists && !st.IsDir() {
			return unsafeComments(at)
		}
		part, after, _ := strings.Cut(rest, "/")
		at, rest = at+"/"+part, after
	}
}

func unsafeComments(path string) error { return addErr(1, "unsafe comments path: %s", path) }

// checkTarget: the branch that receives the session has none, or this one.
func (s *saveCtx) checkTarget() (err error) {
	if s.session != "" {
		s.targetClaimed, err = s.claimed(s.r.cfg)
	}
	return err
}

func (s *saveCtx) claimed(cfg *config) (bool, error) {
	key := func(name string) string { return cfg.get("branch." + s.commentTarget + ".reviewcomments" + name) }
	session, context, owner := key("session"), key("context"), key("owner")
	if session+context+owner == "" {
		return false, nil
	}
	if session != s.session || context != s.context || owner != s.owner {
		return false, errOtherOwner
	}
	return true, nil
}

// lockName: comments_lock "${cc_context:-$cc_session}".
func (s *saveCtx) lockName() string {
	if s.context != "" {
		return s.context
	}
	return s.session
}

// manifestField es comments_field: un campo que aparece a lo sumo una vez; ""
// si el archivo no existe.
func (s *saveCtx) manifestField(path, key string) (string, error) {
	if err := s.safeCommentsPath(path); err != nil {
		return "", err
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", nil
	}
	if !st.Mode().IsRegular() {
		return "", unsafeComments(path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", addErr(1, "could not read %s", path)
	}
	value, n := "", 0
	for _, line := range awkRecords(raw) {
		if k, v, _ := strings.Cut(line, "\t"); k == key {
			value, n = v, n+1
		}
	}
	if n > 1 {
		return "", errCustody
	}
	return value, nil
}

// manifestFields es comments_session_manifest: campos únicos de un manifest.
func (s *saveCtx) manifestFields(path string) (map[string]string, error) {
	if err := s.safeCommentsPath(path); err != nil {
		return nil, err
	}
	st, err := os.Stat(path)
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil || !st.Mode().IsRegular() {
		return nil, unsafeComments(path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, addErr(1, "could not read %s", path)
	}
	fields := map[string]string{}
	for _, line := range awkRecords(raw) {
		k, v, _ := strings.Cut(line, "\t")
		switch k {
		case "session", "context", "owner_gitdir", "custodian":
			if _, dup := fields[k]; dup {
				return nil, errCustody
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
			return stopMsg(b + " is paused on a walkthrough draft for " + s.draftSrc +
				", and this review would file its own under the same name; resume that review with 'git review continue' and finish or discard it, or discard it with 'git review forget --saved " +
				strings.TrimPrefix(b, "review-saved/") + "', then save this one.")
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
	if s.altered {
		if err = set("reviewworkspacehistory", "restricted"); err != nil {
			return nil, err
		}
	}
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
	if s.session == "" {
		return nil
	}
	locks := s.cmRoot + "/locks"
	if _, err := os.Lstat(s.cmRoot); err != nil {
		s.lockRootCreated = s.cmRoot
	}
	if _, err := os.Lstat(locks); err != nil {
		s.lockParentCreated = locks
	}
	if err := os.MkdirAll(locks, 0o777); err != nil {
		s.guard.disarm()
		return stopMsg("could not create comments lock directory")
	}
	s.lockDir = locks + "/" + s.lockName() + ".lock"
	if err := os.Mkdir(s.lockDir, 0o777); err != nil {
		s.lockOwned = true // para limpiar los padres creados
		s.lockDir = ""
		s.unlock()
		return stopMsg("comments context is locked")
	}
	s.lockOwned = true
	owner := fmt.Sprintf("pid\t%d\nowner_gitdir\t%s\n", os.Getpid(), s.r.storeDir())
	if err := os.WriteFile(s.lockDir+"/owner", []byte(owner), 0o666); err != nil {
		_ = os.Remove(s.lockDir)
		s.lockDir = ""
		s.unlock()
		return stopMsg("could not record comments lock owner")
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
	if s.session == "" {
		return nil
	}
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
	if err := s.recheckTransfer(); err != nil {
		return err
	}
	stale := func() bool {
		now, err := os.ReadFile(s.manifest)
		return err != nil || blobID(s.r.format, now) != originalRevision
	}
	if stale() {
		return addErr(1, "comments document is stale; candidate preserved at %s", s.candidate)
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
		return addErr(1, "comments document is stale; candidate preserved at %s", s.candidate)
	}
	if injectArgs("mv", s.candidate, s.manifest) != nil || os.Rename(s.candidate, s.manifest) != nil {
		return saveFailure{msg: "could not replace comments document; candidate preserved at " + s.candidate, code: 1}
	}
	s.moved = true
	return nil
}

// recheckTransfer reads the custody again at the edge of the publication, with
// the candidate already written. On a conflict the candidate stays for
// recovery.
func (s *saveCtx) recheckTransfer() error {
	err := s.recheckCustody()
	var other notReview
	if errors.As(err, &other) {
		// Only the rest of the review changed: there is nothing to recover.
		_ = os.Remove(s.candidate)
		_ = os.Remove(s.backup)
		s.candidate, s.backup = "", ""
		return err
	}
	if err == error(errSessionChanged) {
		return addErr(1, "comments session changed; candidate preserved at %s", s.candidate)
	}
	return err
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

// snapshot is the tree of the working files. The submodules that the index
// moved away from the tip keep their staged commit.
func (s *saveCtx) snapshot() (string, error) { return s.snapshotOver(s.tip) }

func (s *saveCtx) snapshotOver(base string) (string, error) {
	candidate, held, err := scratchIndex(s.index)
	if err != nil {
		return "", err
	}
	defer held.run()
	if err := copyPreserving(s.index, candidate); err != nil {
		return "", err
	}
	env := []string{"GIT_INDEX_FILE=" + candidate}
	if err := s.addAll(env, base); err != nil {
		return "", err
	}
	return gitW(env, "write-tree")
}

// addAll is git add -A that respects nested repositories. env can name another
// index.
func (s *saveCtx) addAll(env []string, base string) error {
	add := []string{"add", "-A"}
	if s.scan.hasGitlink || len(s.scan.nested) > 0 {
		excludes, nested, err := snapshotExcludes(env, s.top, base)
		if err != nil {
			return err
		}
		if len(nested) > 0 {
			args := append([]string{"-c", "core.splitIndex=false", "--no-literal-pathspecs", "add", "-u", "--", ":/"}, excludes...)
			if _, err := gitW(env, args...); err != nil {
				return err
			}
			excludes = append(excludes, nested...)
		}
		if len(excludes) > 0 {
			add = append([]string{"--no-literal-pathspecs", "add", "-A", "--", ":/"}, excludes...)
		}
	}
	_, err := gitW(env, append([]string{"-c", "core.splitIndex=false"}, add...)...)
	return err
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
		// The review is saved: a failed read cannot turn it into an error.
		fmt.Fprintln(os.Stderr, "note: review saved; final state could not be read")
		return nil
	}
	if _, werr := os.Stdout.Write(out); werr != nil {
		return saveFailure{msg: werr.Error(), code: 1}
	}
	return nil
}
