package main

// clean.go: `git review clean [--keep-fixes | --fixes-only] [branch]`.
// Borra las ramas review/ y review-fixes/ que el shell borraría, revierte el
// marcador de delta de una review incompleta y suelta la custodia de
// comentarios. El cierre a workspace de una salida independiente y el de un
// checkout administrado están en clean_ws.go. Una sesión step con reviewstep
// numérico, un journal, un checkout enlazado al origen y una vuelta por
// reflog vuelven al shell antes de escribir, igual que un compare ya
// terminado o una custodia que habría que republicar.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

func cleanUsage(w io.Writer) {
	fmt.Fprint(w, `usage: git review clean [--keep-fixes | --fixes-only] [branch]

Delete leftover review branches.
With no <branch>, clean every matching leftover.

  (default)        delete review/<branch> and review-fixes/<branch>
  --keep-fixes     delete review/<branch> only; leave review-fixes/<branch>
  --fixes-only     delete review-fixes/<branch> only; leave the review session

Skips the current branch unless accepting a named, completed workspace finish.
For a review opened in the current checkout, accepting restores the starting checkout.
Incomplete reviews roll back their --delta marker (like abort); finished ones keep it.
`)
}

type cleanOpts struct {
	arg        string
	keep, only bool
}

func parseClean(args []string) (cleanOpts, error) {
	var o cleanOpts
	for _, a := range args {
		switch {
		case a == "-h" || a == "--h":
			cleanUsage(os.Stdout)
			return o, verbExit{code: 0}
		case a == "--keep-fixes":
			o.keep = true
		case a == "--fixes-only":
			o.only = true
		case strings.HasPrefix(a, "-"):
			return o, usageDie("error: unknown option "+a, cleanUsage)
		default:
			if o.arg != "" {
				return o, dieMsg("unexpected argument " + a)
			}
			o.arg = a
		}
	}
	if o.keep && o.only {
		return o, dieMsg("--keep-fixes and --fixes-only are opposites; pass at most one")
	}
	return o, nil
}

// badShellWord: el shell parte la lista por espacios y la expande como glob.
// Esos nombres vuelven al verbo en shell, que es quien los interpreta.
func badShellWord(s string) bool {
	return strings.ContainsAny(s, " \t\n\r*?[]{}'\"\\")
}

type cleanJob struct {
	branch              string
	skip                string
	failMsg             string // el shell muere aquí; no sigue con otras ramas
	roll                bool
	deltaKey, deltaPrev string
	custody             *custodyPlan
	ws                  *wsClose
}

type custodyPlan struct {
	s        *saveCtx
	publish  *comparePlan
	keepRef  string
	keepDocs []string
}

type cleaner struct {
	format       string
	store        string
	opts         cleanOpts
	wrote, spoke bool
	cleaned      bool
}

func cleanVerb(args []string) error {
	o, err := parseClean(args)
	if err != nil {
		return err
	}
	if o.arg != "" && badShellWord(o.arg) {
		return unsupported{"nombre con caracteres que el shell parte"}
	}
	if err := enterWorktreeRoot(); err != nil {
		return err
	}
	c := &cleaner{opts: o}
	if c.format, err = objectFormat(); err != nil {
		return err
	}
	gd, code, err := runGit(false, "rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 {
		return saveFailure{code: 1}
	}
	c.store, err = persistenceGitdir(strings.TrimRight(gd, "\n"))
	if err != nil {
		return err
	}
	jobs, err := c.plan()
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if err := c.run(j); err != nil {
			return c.after(err)
		}
	}
	if o.only {
		return c.fixesEmpty()
	}
	if err := c.janitor(); err != nil {
		return c.after(err)
	}
	return c.empty()
}

func (c *cleaner) after(err error) error {
	if err == nil || (!c.wrote && !c.spoke) {
		return err
	}
	var f saveFailure
	if errors.As(err, &f) {
		return f
	}
	var v verbExit
	if errors.As(err, &v) {
		return v
	}
	var u unsupported
	if errors.As(err, &u) {
		switch u.why {
		case "contexto de comentarios bloqueado":
			return saveFailure{msg: "comments context is locked", code: 1}
		case "no se pudo crear el directorio de locks":
			return saveFailure{msg: "could not create comments lock directory", code: 1}
		case "no se pudo registrar el dueño del lock":
			return saveFailure{msg: "could not record comments lock owner", code: 1}
		}
	}
	return saveFailure{code: 1}
}

func (c *cleaner) plan() ([]cleanJob, error) {
	cfg, _, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return nil, err
	}
	curOut, _, err := runGit(false, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return nil, err
	}
	cur := strings.TrimRight(curOut, "\n")
	wt, code, err := runGit(false, "worktree", "list", "--porcelain")
	if err != nil || code != 0 {
		return nil, saveFailure{code: 1}
	}
	occupied := map[string]bool{}
	for _, line := range strings.Split(wt, "\n") {
		if rest, ok := strings.CutPrefix(line, "branch "); ok {
			occupied[rest] = true
		}
	}
	list, err := c.branchList()
	if err != nil {
		return nil, err
	}
	var jobs []cleanJob
	for _, b := range list {
		if badShellWord(b) {
			return nil, unsupported{"nombre con caracteres que el shell parte"}
		}
		ok, err := refExists("refs/heads/" + b)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		finish := ""
		isReview := strings.HasPrefix(b, "review/")
		if isReview {
			finish = cfg.get("branch." + b + ".reviewworkspacefinish")
		}
		if b == cur {
			if !(c.opts.keep && c.opts.arg != "" && finish != "") {
				jobs = append(jobs, cleanJob{skip: "skipping " + b + " (currently checked out)"})
				continue
			}
		} else if occupied["refs/heads/"+b] {
			msg := "skipping " + b + " (checked out in another worktree)"
			if checkout := cfg.get("branch." + b + ".reviewworkspacepath"); checkout != "" {
				msg = "skipping " + b + " (checked out at " + checkout + ")"
			}
			jobs = append(jobs, cleanJob{skip: msg})
			continue
		}
		if finish != "" {
			ws, die, err := c.planWorkspace(b, cur, finish, cfg, occupied)
			if err != nil {
				return nil, err
			}
			job := cleanJob{branch: b, failMsg: die, ws: ws}
			// La verificación falla antes de preparar la custodia. Un rechazo
			// de la preparación (republicar, compare con undo) no se alcanza;
			// un rechazo del preflight sí, y ese vuelve al shell.
			plan, cerr := c.planCustody(b, strings.TrimPrefix(b, "review/"), true, cfg)
			if cerr != nil && (die == "" || custodyBeforeVerify(cerr)) {
				return nil, cerr
			}
			if plan != nil {
				job.custody = plan
			}
			jobs = append(jobs, job)
			if die != "" || (ws != nil && ws.earlyDie != "") {
				return jobs, nil
			}
			continue
		}
		if isReview {
			step := cfg.get("branch." + b + ".reviewstep")
			if cfg.get("branch."+b+".reviewmode") == "step" && step != "" && step != "tip" {
				return nil, unsupported{"reviewstep distinto de tip"}
			}
		}
		job := cleanJob{branch: b}
		if isReview {
			if err := c.planReview(&job, cfg); err != nil {
				return nil, err
			}
		}
		jobs = append(jobs, job)
	}
	if !c.opts.only {
		if err := c.precheckJanitor(); err != nil {
			return nil, err
		}
	}
	return jobs, nil
}

func (c *cleaner) branchList() ([]string, error) {
	o := c.opts
	if o.arg != "" {
		switch {
		case o.keep:
			return []string{"review/" + o.arg}, nil
		case o.only:
			return []string{"review-fixes/" + o.arg}, nil
		default:
			return []string{"review/" + o.arg, "review-fixes/" + o.arg}, nil
		}
	}
	patterns := []string{"refs/heads/review/", "refs/heads/review-fixes/"}
	switch {
	case o.keep:
		patterns = []string{"refs/heads/review/"}
	case o.only:
		patterns = []string{"refs/heads/review-fixes/"}
	}
	return forEachRef("%(refname:short)", patterns...)
}

func (c *cleaner) planReview(job *cleanJob, cfg *config) error {
	b := job.branch
	pfx := "branch." + b + "."
	src := strings.TrimPrefix(b, "review/")
	completed := cfg.get(pfx+"reviewundoouthead") != ""
	// restore_delta_if_incomplete: sólo lectura, cierre a workspace, undo ya
	// escrito o sin punta dejan el marcador como está.
	if cfg.get(pfx+"reviewreadonly") != "1" && !completed && cfg.get(pfx+"reviewtip") != "" && cfg.get(pfx+"reviewworkspacefinish") == "" {
		job.roll = true
		if cfg.get(pfx+"reviewlocal") == "1" {
			job.deltaKey = "reviewworkflowlocal." + src + ".reviewed"
		} else {
			job.deltaKey = "reviewworkflow." + src + ".reviewed"
		}
		job.deltaPrev = cfg.get(pfx + "reviewprevreviewed")
	}
	plan, err := c.planCustody(b, src, completed, cfg)
	if err != nil {
		return err
	}
	job.custody = plan
	return nil
}

func (c *cleaner) planCustody(branch, src string, completed bool, cfg *config) (*custodyPlan, error) {
	pfx := "branch." + branch + "."
	session := cfg.get(pfx + "reviewcommentssession")
	context := cfg.get(pfx + "reviewcommentscontext")
	owner := cfg.get(pfx + "reviewcommentsowner")
	s := &saveCtx{
		r:       &review{format: c.format, store: c.store, gitdir: c.store},
		cmRoot:  c.store + "/review-comments",
		session: session, context: context, owner: owner,
		commentBranch: branch,
	}
	if session == "" && context == "" && owner == "" {
		if err := s.orphanClaim(branch, c.store); err != nil {
			return nil, err
		}
		return nil, nil
	}
	if owner != c.store || !validToken(session) || (context != "" && !validToken(context)) {
		return nil, unsupported{"sesión de comentarios ajena o inválida"}
	}
	if context != "" {
		got, err := s.manifestField(s.cmRoot+"/contexts/"+context+"/manifest", "owner_gitdir")
		if err != nil || got != c.store {
			return nil, unsupported{"contexto de comentarios ajeno"}
		}
	}
	s.ccDir = s.cmRoot + "/sessions/" + session
	s.manifest = s.ccDir + "/manifest"
	fields, err := s.manifestFields(s.manifest)
	if err != nil {
		return nil, err
	}
	if fields["session"] != session || fields["context"] != context ||
		fields["owner_gitdir"] != c.store || fields["custodian"] != branch {
		return nil, errCustody
	}
	for _, f := range []string{s.ccDir + "/local.md", s.ccDir + "/shared.md", s.cmRoot + "/locks/" + s.lockName() + ".lock/owner"} {
		if !s.safeCommentsPath(f) {
			return nil, unsupported{"ruta de comentarios insegura"}
		}
	}
	kind, err := s.manifestField(s.manifest, "kind")
	if err != nil {
		return nil, err
	}
	plan := &custodyPlan{s: s}
	if kind == "compare" {
		if completed {
			return nil, unsupported{"compare con undo"}
		}
		sessionRef, err := c.compareSession(src)
		if err != nil {
			return nil, err
		}
		retain := "refs/worktree/review-compare/comments/" + context
		ok, err := refExists(retain)
		if err != nil {
			return nil, err
		}
		cmp, err := s.planCompare(kind, sessionRef, map[string]bool{retain: ok})
		if err != nil {
			return nil, err
		}
		plan.publish = cmp
		return plan, nil
	}
	if completed && context != "" {
		dir, err := s.resultDir(context)
		if err != nil {
			return nil, err
		}
		got := ""
		if dir != "" {
			if got, err = s.manifestField(dir+"/manifest", "session"); err != nil {
				return nil, err
			}
		}
		if dir == "" || got != session {
			return nil, unsupported{"hay que republicar comentarios"}
		}
		ref := "refs/worktree/review-start/comments/" + context
		ok, err := refExists(ref)
		if err != nil {
			return nil, err
		}
		if ok {
			docs := []string{dir + "/local.md", dir + "/shared.md"}
			if _, err := commentVersions(docs...); err != nil {
				return nil, err
			}
			plan.keepRef = ref
			plan.keepDocs = docs
		}
	}
	return plan, nil
}

func (c *cleaner) compareSession(src string) (bool, error) {
	hash := blobID(c.format, []byte(src))
	for _, ref := range []string{
		"refs/worktree/review-compare/session-key/" + hash,
		"refs/worktree/review-compare/session/" + src,
	} {
		ok, err := refExists(ref)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func (c *cleaner) run(j cleanJob) error {
	if j.skip != "" {
		fmt.Fprintln(os.Stderr, j.skip)
		c.spoke = true
		return nil
	}
	if j.failMsg != "" {
		s, err := c.holdCustody(j.custody, false)
		if err != nil {
			return err
		}
		if s != nil {
			s.unlock()
		}
		return dieMsg(j.failMsg)
	}
	// Una review se borra entera o no se toca; la señal corta entre dos.
	release := shield()
	defer release()
	if j.ws != nil {
		return c.acceptWorkspace(j)
	}
	if err := c.discardCustody(j.custody); err != nil {
		return err
	}
	if j.roll {
		c.wrote = true
		var err error
		if j.deltaPrev != "" {
			err = setDelta(c.format, j.deltaKey, j.deltaPrev)
		} else {
			err = unsetDelta(c.format, j.deltaKey)
		}
		if err != nil {
			return err
		}
	}
	c.wrote = true
	// git branch -D escribe «Deleted branch …» en stdout; no se descarta.
	if err := gitLive("branch", "-D", j.branch); err != nil {
		return err
	}
	c.cleaned = true
	return nil
}

// discardCustody es comments_remove_custody una vez planeado: lock, republicar
// lo que el plan pidió y borrar la sesión. Sin sesión no hace nada. El lock
// que no se consigue vuelve tal cual (todavía no se escribió); lo de después
// deja wrote en true.
func (c *cleaner) discardCustody(plan *custodyPlan) error {
	if plan == nil || plan.s == nil || plan.s.session == "" {
		return nil
	}
	s := plan.s
	if err := s.lock(); err != nil {
		return err
	}
	c.wrote = true
	if err := c.recheck(s); err != nil {
		s.unlock()
		return err
	}
	if plan.publish != nil && plan.publish.publish {
		if err := s.publishCompare(plan.publish); err != nil {
			s.unlock()
			return err
		}
	}
	if plan.keepRef != "" {
		if err := keepRevisions(plan.keepRef, plan.keepDocs...); err != nil {
			s.unlock()
			return err
		}
	}
	if !s.safeCommentsPath(s.ccDir) {
		s.unlock()
		return saveFailure{msg: "unsafe comments path: " + s.ccDir, code: 1}
	}
	if err := os.RemoveAll(s.ccDir); err != nil {
		s.unlock()
		return saveFailure{code: 1}
	}
	s.unlock()
	return nil
}

func (c *cleaner) recheck(s *saveCtx) error {
	cfg, _, err := loadConfigWith(`^branch\..*\.review`)
	if err != nil {
		return saveFailure{msg: "could not read review metadata", code: 1}
	}
	pfx := "branch." + s.commentBranch + "."
	if cfg.get(pfx+"reviewcommentssession") != s.session ||
		cfg.get(pfx+"reviewcommentscontext") != s.context ||
		cfg.get(pfx+"reviewcommentsowner") != s.owner {
		return saveFailure{msg: "comments session ownership does not match", code: 1}
	}
	return nil
}

func (c *cleaner) fixesEmpty() error {
	if c.cleaned {
		return nil
	}
	if c.opts.arg != "" {
		fmt.Fprintf(os.Stderr, "no review-fixes/%s branch to clean\n", c.opts.arg)
	} else {
		fmt.Fprintln(os.Stderr, "no review-fixes/ branches to clean")
	}
	return nil
}

func (c *cleaner) empty() error {
	if c.cleaned {
		return nil
	}
	var saved []string
	var err error
	if c.opts.arg != "" {
		saved, err = forEachRef("%(refname:short)", "refs/heads/review-saved/"+c.opts.arg)
	} else {
		saved, err = forEachRef("%(refname:short)", "refs/heads/review-saved/")
	}
	if err != nil {
		return err
	}
	switch {
	case len(saved) > 0:
		fmt.Fprintln(os.Stderr, "no review/ or review-fixes/ branches to clean; you have a saved review — resume it with git review continue or discard it with git review forget --saved")
	case c.opts.keep:
		fmt.Fprintln(os.Stderr, "no review/ branches to clean")
	default:
		fmt.Fprintln(os.Stderr, "no review branches found")
	}
	return nil
}

func (c *cleaner) precheckJanitor() error {
	edits, undos, err := c.janitorRefs()
	if err != nil {
		return err
	}
	for _, ref := range append(edits, undos...) {
		if badShellWord(ref) {
			return unsupported{"ref con caracteres que el shell parte"}
		}
	}
	return nil
}

func (c *cleaner) janitorRefs() (edits, undos []string, err error) {
	if c.opts.arg != "" {
		edits, err = branchRefs("edits", c.opts.arg)
		if err != nil {
			return nil, nil, err
		}
		undos, err = branchRefs("undo", c.opts.arg)
		return edits, undos, err
	}
	edits, err = forEachRef("%(refname)", "refs/review-edits/")
	if err != nil {
		return nil, nil, err
	}
	undos, err = forEachRef("%(refname)", "refs/review-undo/")
	return edits, undos, err
}

func (c *cleaner) janitor() error {
	edits, undos, err := c.janitorRefs()
	if err != nil {
		return err
	}
	for _, ref := range edits {
		rest := strings.TrimPrefix(ref, "refs/review-edits/")
		owner := rest
		if i := strings.LastIndex(rest, "/"); i >= 0 {
			owner = rest[:i]
		}
		ok, err := refExists("refs/heads/review/" + owner)
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		c.wrote = true
		if err := gitNoOut("update-ref", "-d", ref); err != nil {
			return err
		}
		c.cleaned = true
	}
	if c.opts.arg != "" {
		if dropped, err := c.dropSession("compare", c.opts.arg); err != nil {
			return err
		} else if dropped {
			c.cleaned = true
		}
		if dropped, err := c.dropSession("start", c.opts.arg); err != nil {
			return err
		} else if dropped {
			c.cleaned = true
		}
	} else {
		if dropped, err := c.pruneSessions(); err != nil {
			return err
		} else if dropped {
			c.cleaned = true
		}
		if dropped, err := c.expirePreparations(); err != nil {
			return err
		} else if dropped {
			c.cleaned = true
		}
	}
	for _, ref := range undos {
		owner := strings.TrimPrefix(ref, "refs/review-undo/")
		leaf := owner
		parent := owner
		if i := strings.LastIndex(owner, "/"); i >= 0 {
			leaf = owner[i+1:]
			parent = owner[:i]
		}
		if leaf == "shared" {
			ok, err := refExists("refs/heads/review/" + parent)
			if err != nil {
				return err
			}
			if ok {
				continue
			}
		}
		c.wrote = true
		if err := gitNoOut("update-ref", "-d", ref); err != nil {
			return err
		}
		c.cleaned = true
	}
	owners, err := c.undoOwners(undos)
	if err != nil {
		return err
	}
	for _, b := range owners {
		for _, k := range []string{
			"reviewundohead", "reviewundokind", "reviewundosrccreated",
			"reviewundoeditstep", "reviewundoeditold", "reviewundoouthead", "reviewundoouttree",
			"reviewundosourcebefore", "reviewundosourcemove", "reviewresume",
		} {
			gitQuiet("config", "--unset", "branch.review/"+b+"."+k)
		}
	}
	return nil
}

func (c *cleaner) undoOwners(undos []string) ([]string, error) {
	if c.opts.arg != "" {
		return []string{c.opts.arg}, nil
	}
	seen := map[string]bool{}
	var owners []string
	for _, ref := range undos {
		rest := strings.TrimPrefix(ref, "refs/review-undo/")
		i := strings.LastIndex(rest, "/")
		if i < 0 {
			continue
		}
		owner := rest[:i]
		if owner == "" || seen[owner] {
			continue
		}
		seen[owner] = true
		owners = append(owners, owner)
	}
	sort.Strings(owners)
	return owners, nil
}

func (c *cleaner) dropSession(kind, src string) (bool, error) {
	ok, err := refExists("refs/heads/review/" + src)
	if err != nil {
		return false, err
	}
	if ok {
		return false, nil
	}
	ok, err = refExists("refs/heads/review-saved/" + src)
	if err != nil {
		return false, err
	}
	if ok {
		return false, nil
	}
	hash := blobID(c.format, []byte(src))
	dropped := false
	for _, ref := range []string{
		"refs/worktree/review-" + kind + "/session-key/" + hash,
		"refs/worktree/review-" + kind + "/session/" + src,
	} {
		oid, ok, err := refOID(ref)
		if err != nil {
			return dropped, err
		}
		if !ok {
			continue
		}
		c.wrote = true
		if err := gitNoOut("update-ref", "--no-deref", "-d", ref, oid); err != nil {
			return dropped, err
		}
		dropped = true
	}
	return dropped, nil
}

func (c *cleaner) pruneSessions() (bool, error) {
	lines, err := forEachRef("%(objectname) %(refname)",
		"refs/worktree/review-start/session-key/",
		"refs/worktree/review-compare/session-key/",
		"refs/worktree/review-start/session/",
		"refs/worktree/review-compare/session/")
	if err != nil || len(lines) == 0 {
		return false, err
	}
	names, err := forEachRef("%(refname:lstrip=3)", "refs/heads/review/", "refs/heads/review-saved/")
	if err != nil {
		return false, err
	}
	keys := map[string]bool{}
	for _, name := range names {
		if badShellWord(name) {
			return false, unsupported{"nombre con caracteres que el shell parte"}
		}
		keys[blobID(c.format, []byte(name))] = true
	}
	live := map[string]bool{}
	for _, name := range names {
		live[name] = true
	}
	dropped := false
	for _, line := range lines {
		oid, ref, ok := strings.Cut(line, " ")
		if !ok || badShellWord(ref) {
			return dropped, unsupported{"ref con caracteres que el shell parte"}
		}
		keep := false
		switch {
		case strings.HasPrefix(ref, "refs/worktree/review-start/session-key/"),
			strings.HasPrefix(ref, "refs/worktree/review-compare/session-key/"):
			keep = keys[ref[strings.LastIndex(ref, "/")+1:]]
		default:
			name := ref
			for _, p := range []string{
				"refs/worktree/review-start/session/",
				"refs/worktree/review-compare/session/",
			} {
				if rest, ok := strings.CutPrefix(ref, p); ok {
					name = rest
					break
				}
			}
			keep = live[name]
		}
		if keep {
			continue
		}
		c.wrote = true
		if err := gitNoOut("update-ref", "--no-deref", "-d", ref, oid); err != nil {
			return dropped, err
		}
		dropped = true
	}
	return dropped, nil
}

// expirePreparations es review_expired_preparations. Sin preparaciones
// pendientes no llama a git. Las que tienen menos de un día se quedan.
func (c *cleaner) expirePreparations() (bool, error) {
	lines, err := forEachRef("%(objectname) %(refname) %(committerdate:unix)",
		"refs/worktree/review-compare/pending/",
		"refs/worktree/review-start/pending/")
	if err != nil || len(lines) == 0 {
		return false, err
	}
	out, code, err := runGit(false, "rev-parse", "--since=1 day ago")
	if err != nil || code != 0 {
		return false, saveFailure{code: 1}
	}
	cutoff := strings.TrimPrefix(strings.TrimRight(out, "\n"), "--max-age=")
	dropped := false
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		oid, ref, date := f[0], f[1], f[2]
		switch {
		case strings.HasSuffix(ref, "-base"), strings.HasSuffix(ref, "-target"),
			strings.HasSuffix(ref, "-tip"), strings.HasSuffix(ref, "-from"):
			continue
		}
		if date == "" || strings.ContainsAny(date, "0123456789") && strings.Trim(date, "0123456789") != "" {
			continue
		}
		if date >= cutoff && len(date) == len(cutoff) || len(date) > len(cutoff) {
			// Comparación decimal de strings sólo si el largo coincide; si no,
			// el más largo es el mayor (timestamps positivos).
		}
		if !olderThan(date, cutoff) {
			continue
		}
		if strings.HasSuffix(ref, "-lease") {
			base := strings.TrimSuffix(ref, "-lease")
			for _, side := range []string{"-base", "-target", "-tip", "-from"} {
				c.wrote = true
				if err := gitNoOut("update-ref", "-d", base+side); err != nil {
					return dropped, err
				}
			}
		}
		c.wrote = true
		if err := gitNoOut("update-ref", "-d", ref, oid); err != nil {
			return dropped, err
		}
		dropped = true
	}
	return dropped, nil
}

func olderThan(date, cutoff string) bool {
	if date == "" || strings.Trim(date, "0123456789") != "" {
		return false
	}
	if len(date) != len(cutoff) {
		return len(date) < len(cutoff)
	}
	return date < cutoff
}

func branchRefs(kind, src string) ([]string, error) {
	prefix := "refs/review-" + kind + "/" + src + "/"
	all, err := forEachRef("%(refname)", prefix)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, ref := range all {
		leaf := strings.TrimPrefix(ref, prefix)
		if leaf == "" || strings.Contains(leaf, "/") {
			continue
		}
		out = append(out, ref)
	}
	return out, nil
}

func forEachRef(format string, patterns ...string) ([]string, error) {
	args := append([]string{"for-each-ref", "--format=" + format}, patterns...)
	out, code, err := runGit(false, args...)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, saveFailure{code: 1}
	}
	return nonEmptyLines(out), nil
}

func refOID(ref string) (string, bool, error) {
	out, code, err := runGit(true, "show-ref", "--hash", "--verify", ref)
	if err != nil {
		return "", false, err
	}
	if code != 0 {
		return "", false, nil
	}
	return strings.TrimRight(out, "\n"), true, nil
}
