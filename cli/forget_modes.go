package main

// forget_modes.go: el cuerpo de `git review forget --saved` y `--draft`.
// El orden es el del verbo en shell: primero se decide todo lo que podría
// rechazarse (custodia, borradores que no son archivos), y sólo después se
// borra. Un rechazo de esa lectura vuelve al shell sin haber escrito. Una vez
// que se borró algo, el error es de Go.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// forgetter reúne el gitdir donde viven borradores y comentarios. Lo arma
// runForgetSaved / runForgetDraft después de requireRepo.
type forgetter struct {
	c     *cleaner
	cfg   *config
	marks map[string]bool
	cur   string
	dry   bool
}

func newForgetter(dry bool) (*forgetter, error) {
	f := &forgetter{c: &cleaner{}, dry: dry}
	var err error
	if f.c.format, err = objectFormat(); err != nil {
		return nil, err
	}
	gd, code, err := runGit(false, "rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 {
		return nil, saveFailure{code: 1}
	}
	f.c.store, err = persistenceGitdir(strings.TrimRight(gd, "\n"))
	if err != nil {
		return nil, err
	}
	f.cfg, f.marks, err = loadForgetConfig()
	if err != nil {
		return nil, err
	}
	return f, nil
}

// loadForgetConfig lee la config de la review y las marcas de --reviewed.
// Las marcas quedan como «clave valor», el texto con el que walk_draft_state
// las compara.
func loadForgetConfig() (*config, map[string]bool, error) {
	cfg, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return nil, nil, err
	}
	marks := map[string]bool{}
	for key, val := range extra {
		if reviewedMark.MatchString(key) {
			marks[key+" "+strings.TrimRight(val, "\n")] = true
		}
	}
	return cfg, marks, nil
}

func (f *forgetter) head() error {
	out, _, err := runGit(true, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return err
	}
	f.cur = strings.TrimRight(out, "\n")
	return nil
}

func (f *forgetter) finish(err error) error {
	if err == nil || (!f.c.wrote && !f.c.spoke) {
		return err
	}
	return f.c.after(err)
}

func (f *forgetter) say(w io.Writer, format string, args ...any) {
	fmt.Fprintf(w, format, args...)
	f.c.spoke = true
}

func runForgetSaved(o forgetOpts) error {
	f, err := newForgetter(o.dry)
	if err != nil {
		return err
	}
	if err := f.head(); err != nil {
		return err
	}
	var srcs []string
	if o.all {
		branches, err := forEachRef("%(refname:short)", "refs/heads/review-saved/")
		if err != nil {
			return err
		}
		if len(branches) == 0 {
			fmt.Println("no saved reviews")
			return nil
		}
		for _, b := range branches {
			srcs = append(srcs, strings.TrimPrefix(b, "review-saved/"))
		}
	} else {
		srcs = []string{o.arg}
	}
	jobs, err := f.planSaved(srcs)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if err := f.execSaved(job); err != nil {
			return f.finish(err)
		}
	}
	return nil
}

type savedJob struct {
	src, branch         string
	missing, dry, skip  bool
	custody             *custodyPlan
	roll                bool
	deltaKey, deltaPrev string
	edits               []string
	draftSrc            string
	filed               bool
	compare             bool
}

func (f *forgetter) planSaved(srcs []string) ([]savedJob, error) {
	var jobs []savedJob
	for _, src := range srcs {
		job := savedJob{src: src, branch: "review-saved/" + src}
		ok, err := refExists("refs/heads/" + job.branch)
		if err != nil {
			return nil, err
		}
		if !ok {
			job.missing = true
			jobs = append(jobs, job)
			continue
		}
		if f.dry {
			job.dry = true
			jobs = append(jobs, job)
			continue
		}
		if job.branch == f.cur {
			job.skip = true
			jobs = append(jobs, job)
			continue
		}
		pfx := "branch." + job.branch + "."
		job.compare = f.cfg.get(pfx+"reviewreadonly") == "1"
		if !job.compare {
			if f.cfg.get(pfx+"reviewlocal") == "1" {
				job.deltaKey = "reviewworkflowlocal." + src + ".reviewed"
			} else {
				job.deltaKey = "reviewworkflow." + src + ".reviewed"
			}
			job.deltaPrev = f.cfg.get(pfx + "reviewprevreviewed")
			job.roll = true
		}
		plan, err := f.c.planCustody(job.branch, src, false, f.cfg)
		if err != nil {
			return nil, err
		}
		job.custody = plan
		job.edits, err = branchRefs("saved-edits", src)
		if err != nil {
			return nil, err
		}
		job.draftSrc = f.cfg.get(pfx + "reviewdraft")
		if job.draftSrc == "" {
			job.draftSrc = f.cfg.get(pfx + "reviewsource")
		}
		// Ausente cuenta como presentado: las reviews pausadas antes de la
		// clave asumían que el archivo bajo su nombre era suyo.
		filed := f.cfg.get(pfx + "reviewdraftfiled")
		job.filed = filed == "" || filed == "1"
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func (f *forgetter) execSaved(job savedJob) error {
	if job.missing {
		f.say(os.Stderr, "no saved review for %s\n", job.src)
		return nil
	}
	if job.dry {
		f.say(os.Stdout, "would discard saved review of %s\n", job.src)
		return nil
	}
	if job.skip {
		f.say(os.Stderr, "skipping %s (its branch is currently checked out)\n", job.src)
		return nil
	}
	if err := f.c.discardCustody(job.custody); err != nil {
		return err
	}
	if job.roll {
		f.c.wrote = true
		var err error
		if job.deltaPrev != "" {
			err = setDelta(f.c.format, job.deltaKey, job.deltaPrev)
		} else {
			err = unsetDelta(f.c.format, job.deltaKey)
		}
		if err != nil {
			return err
		}
	}
	for _, ref := range job.edits {
		f.c.wrote = true
		if err := gitNoOut("update-ref", "-d", ref); err != nil {
			return err
		}
	}
	removed := false
	if job.filed {
		path, ok, err := removableDraft(f.c.store+"/review-saved-walkthrough", job.draftSrc)
		if err != nil {
			return err
		}
		if ok {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
			f.c.wrote = true
			removed = true
			if err := dropCompareDraft(job.draftSrc); err != nil {
				return err
			}
			if err := dropStartDraft(f.c.format, job.draftSrc); err != nil {
				return err
			}
		}
	}
	f.c.wrote = true
	if err := gitNoOut("branch", "-D", job.branch); err != nil {
		return err
	}
	kind := "start"
	if job.compare {
		kind = "compare"
	}
	if _, err := f.c.dropSession(kind, job.src); err != nil {
		return err
	}
	f.say(os.Stdout, "discarded saved review of %s\n", job.src)
	if removed {
		f.say(os.Stderr, "note: its walkthrough draft for %s went with it\n", job.draftSrc)
	}
	return nil
}

func runForgetDraft(o forgetOpts) error {
	f, err := newForgetter(o.dry)
	if err != nil {
		return err
	}
	switch {
	case o.reviewed:
		return f.forgetReviewed()
	case o.all:
		return f.forgetAllDrafts()
	default:
		return f.finish(f.forgetOneDraft(o.arg))
	}
}

func (f *forgetter) forgetReviewed() error {
	srcs, err := f.reviewedDrafts()
	if err != nil {
		return err
	}
	swept, skipped := 0, 0
	for _, src := range srcs {
		reader, err := f.liveReader(src)
		if err != nil {
			return f.finish(err)
		}
		if reader != "" {
			f.say(os.Stderr, "skipping %s (%s is reading it)\n", src, reader)
			skipped++
			continue
		}
		if err := f.forgetOneDraft(src); err != nil {
			return f.finish(err)
		}
		swept++
	}
	if swept == 0 && skipped == 0 {
		fmt.Println("no walkthrough drafts whose review is over")
	}
	return nil
}

func (f *forgetter) forgetAllDrafts() error {
	root := f.c.store + "/review-walkthrough"
	active, err := draftSources(root)
	if err != nil {
		return err
	}
	claims, err := f.draftClaims()
	if err != nil {
		return err
	}
	saved, err := draftSources(f.c.store + "/review-saved-walkthrough")
	if err != nil {
		return err
	}
	var orphans []string
	for _, src := range saved {
		if !claims[src] {
			orphans = append(orphans, src)
		}
	}
	if len(active) == 0 && len(orphans) == 0 {
		fmt.Println("no walkthrough drafts")
		return nil
	}
	for _, src := range active {
		if err := f.forgetOneDraft(src); err != nil {
			return f.finish(err)
		}
	}
	for _, src := range orphans {
		if err := f.forgetOrphan(src); err != nil {
			return f.finish(err)
		}
	}
	return nil
}

// reviewedDrafts es walk_reviewed_draft_list: los borradores activos cuyo
// estado es reviewed. Un archivo que el awk leería distinto vuelve al shell
// antes de borrar ninguno.
func (f *forgetter) reviewedDrafts() ([]string, error) {
	root := f.c.store + "/review-walkthrough"
	srcs, err := draftSources(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, src := range srcs {
		path, ok, err := removableDraft(root, src)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, unsupported{"borrador sin archivo regular"}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, unsupported{"borrador ilegible"}
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return nil, unsupported{"borrador con bytes no cubiertos"}
		}
		pr := readDraftInfo(data)
		if strings.Contains(pr.title, "\t") {
			return nil, unsupported{"título de borrador con tabs"}
		}
		if draftState(src, pr, f.marks) == "reviewed" {
			out = append(out, src)
		}
	}
	return out, nil
}

// liveReader es live_walk_reader: la primera review en modo walk que declara
// este borrador. Una review whole o step no lo lee y no lo protege.
func (f *forgetter) liveReader(src string) (string, error) {
	refs, err := forEachRef("%(refname:short)", "refs/heads/review/")
	if err != nil {
		return "", err
	}
	for _, rb := range refs {
		if f.cfg.get("branch."+rb+".reviewmode") != "walk" {
			continue
		}
		name := f.cfg.get("branch." + rb + ".reviewdraft")
		if name == "" {
			name = f.cfg.get("branch." + rb + ".reviewsource")
		}
		if name == src {
			return rb, nil
		}
	}
	return "", nil
}

// draftClaims es la primera columna de walk_saved_draft_claims.
func (f *forgetter) draftClaims() (map[string]bool, error) {
	branches, err := forEachRef("%(refname:short)", "refs/heads/review-saved/")
	if err != nil {
		return nil, err
	}
	claims := map[string]bool{}
	for _, b := range branches {
		pfx := "branch." + b + "."
		filed := f.cfg.get(pfx + "reviewdraftfiled")
		if filed != "" && filed != "1" {
			continue
		}
		name := f.cfg.get(pfx + "reviewdraft")
		if name == "" {
			name = f.cfg.get(pfx + "reviewsource")
		}
		if name != "" {
			claims[name] = true
		}
	}
	return claims, nil
}

func (f *forgetter) forgetOneDraft(src string) error {
	path, ok, err := removableDraft(f.c.store+"/review-walkthrough", src)
	if err != nil {
		return err
	}
	if !ok {
		f.say(os.Stderr, "no walkthrough draft for %s\n", src)
		return nil
	}
	if f.dry {
		f.say(os.Stdout, "would forget the walkthrough draft for %s\n", src)
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	f.c.wrote = true
	if err := dropCompareDraft(src); err != nil {
		return err
	}
	if err := dropStartDraft(f.c.format, src); err != nil {
		return err
	}
	f.say(os.Stdout, "forgot the walkthrough draft for %s\n", src)
	reader, err := f.liveReader(src)
	if err != nil {
		return err
	}
	if reader != "" {
		f.say(os.Stderr, "note: %s was reading it; that review falls back to the PR's own walkthrough, or to the whole diff if it has none\n", reader)
	}
	return nil
}

func (f *forgetter) forgetOrphan(src string) error {
	if f.dry {
		f.say(os.Stdout, "would forget the archived walkthrough draft for %s (no paused review left to restore it)\n", src)
		return nil
	}
	path, ok, err := removableDraft(f.c.store+"/review-saved-walkthrough", src)
	if err != nil {
		return err
	}
	if ok {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		f.c.wrote = true
	}
	active, err := draftIsFile(f.c.store+"/review-walkthrough", src)
	if err != nil {
		return err
	}
	if !active {
		if err := dropCompareDraft(src); err != nil {
			return err
		}
		if err := dropStartDraft(f.c.format, src); err != nil {
			return err
		}
	}
	f.say(os.Stdout, "forgot the archived walkthrough draft for %s (no paused review left to restore it)\n", src)
	return nil
}

// removableDraft es la ruta de walk_draft_file cuando -f daría verdadero.
// Un legado que es carpeta no se borra: el shell tampoco lo toma por archivo.
func removableDraft(base, src string) (string, bool, error) {
	path, err := draftFile(base, src)
	if err != nil {
		var u unsupported
		if errors.As(err, &u) && u.why == "borrador legacy en carpeta" {
			return "", false, nil
		}
		return "", false, err
	}
	return path, isRegular(path), nil
}

func draftIsFile(base, src string) (bool, error) {
	_, ok, err := removableDraft(base, src)
	return ok, err
}

func dropCompareDraft(src string) error {
	rest, ok := strings.CutPrefix(src, "compare/")
	if !ok {
		return nil
	}
	return dropRef("refs/worktree/review-compare/draft/" + rest)
}

func dropStartDraft(format, src string) error {
	key, legacy := draftRefNames(format, src)
	if err := dropRef(key); err != nil {
		return err
	}
	return dropRef(legacy)
}

func dropRef(ref string) error {
	ok, err := refExists(ref)
	if err != nil || !ok {
		return err
	}
	return gitNoOut("update-ref", "-d", ref)
}
