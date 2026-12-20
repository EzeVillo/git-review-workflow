package main

// forget_modes.go: `git review forget --saved` and `--draft`.

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// forgetter knows where the drafts and the comments are.
type forgetter struct {
	format, store string
	cfg           *config
	marks         map[string]bool // "<key> <value>" of the reviewed drafts
	dry           bool
}

func newForgetter(dry bool) (*forgetter, error) {
	f := &forgetter{dry: dry}
	var err error
	if f.format, err = objectFormat(); err != nil {
		return nil, err
	}
	gitdir, err := gitW(nil, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	if f.store, err = persistenceGitdir(gitdir); err != nil {
		return nil, err
	}
	f.cfg, f.marks, err = loadForgetConfig()
	return f, err
}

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

func runForgetSaved(o forgetOpts) error {
	f, err := newForgetter(o.dry)
	if err != nil {
		return err
	}
	branches, err := forEachRef("%(refname:lstrip=2)", "refs/heads/review-saved/")
	if err != nil {
		return err
	}
	if !o.all {
		if !slices.Contains(branches, "review-saved/"+o.arg) {
			fmt.Fprintf(os.Stderr, "no saved review for %s\n", o.arg)
			return nil
		}
		branches = []string{"review-saved/" + o.arg}
	}
	if len(branches) == 0 {
		fmt.Println("no saved reviews")
	}
	cur, _, _ := gitOut("symbolic-ref", "--quiet", "--short", "HEAD")
	for _, branch := range branches {
		src := strings.TrimPrefix(branch, "review-saved/")
		switch {
		case o.dry:
			fmt.Printf("would discard saved review of %s\n", src)
		case branch == cur:
			fmt.Fprintf(os.Stderr, "skipping %s (its branch is currently checked out)\n", src)
		default:
			if err := f.forgetSaved(branch, src); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f *forgetter) forgetSaved(branch, src string) error {
	defer shield()()
	cfg, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return err
	}
	key := func(name string) string { return cfg.get("branch." + branch + "." + name) }
	s := &saveCtx{r: &review{format: f.format, store: f.store, gitdir: f.store, cfg: cfg}, configRE: abortConfigRE, extra: extra}
	c := &cleaner{format: f.format}
	if err := c.discardSession(s, branch, false, nil); err != nil {
		return err
	}
	kind := "compare"
	if key("reviewreadonly") != "1" {
		kind = "start"
		if err := rollBackDelta(f.format, src, key); err != nil {
			return err
		}
	}
	if err := dropRefs("refs/review-saved-edits/" + src + "/"); err != nil {
		return err
	}
	// The draft that it was paused with goes too, if it was: another saved
	// review can have the one with the same name.
	draft, removed := firstNonEmpty(key("reviewdraft"), key("reviewsource")), false
	if filed := key("reviewdraftfiled"); filed == "" || filed == "1" {
		path, ok, err := removableDraft(f.store+"/review-saved-walkthrough", draft)
		if err != nil {
			return err
		}
		if removed = ok; ok {
			if err := os.Remove(path); err != nil {
				return stopMsg("could not delete " + path)
			}
			if err := dropCompareDraft(draft); err != nil {
				return err
			}
			if err := dropStartDraft(f.format, draft); err != nil {
				return err
			}
		}
	}
	if err := gitNoOut("branch", "-D", branch); err != nil {
		return err
	}
	if active, err := refExists("refs/heads/review/" + src); err != nil {
		return err
	} else if !active {
		for _, name := range []string{"session-key/" + blobID(f.format, []byte(src)), "session/" + src} {
			if err := dropRef("refs/worktree/review-" + kind + "/" + name); err != nil {
				return err
			}
		}
	}
	fmt.Printf("discarded saved review of %s\n", src)
	if removed {
		fmt.Fprintf(os.Stderr, "note: its walkthrough draft for %s went with it\n", draft)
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
		return f.forgetOneDraft(o.arg)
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
			return err
		}
		if reader != "" {
			fmt.Fprintf(os.Stderr, "skipping %s (%s is reading it)\n", src, reader)
			skipped++
			continue
		}
		if err := f.forgetOneDraft(src); err != nil {
			return err
		}
		swept++
	}
	if swept == 0 && skipped == 0 {
		fmt.Println("no walkthrough drafts whose review is over")
	}
	return nil
}

func (f *forgetter) forgetAllDrafts() error {
	root := f.store + "/review-walkthrough"
	active, err := draftSources(root)
	if err != nil {
		return err
	}
	claims, err := f.draftClaims()
	if err != nil {
		return err
	}
	saved, err := draftSources(f.store + "/review-saved-walkthrough")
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
			return err
		}
	}
	for _, src := range orphans {
		if err := f.forgetOrphan(src); err != nil {
			return err
		}
	}
	return nil
}

// reviewedDrafts are the drafts whose review is over.
func (f *forgetter) reviewedDrafts() ([]string, error) {
	root := f.store + "/review-walkthrough"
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
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, stopMsg("could not read " + path)
		}
		if draftState(src, readDraftInfo(data), f.marks) == "reviewed" {
			out = append(out, src)
		}
	}
	return out, nil
}

// liveReader is the review that is reading this draft, or "". Every review
// records a draft, but only a walkthrough reads it.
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

// draftClaims are the archived drafts that belong to a saved review.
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
	path, ok, err := removableDraft(f.store+"/review-walkthrough", src)
	if err != nil {
		return err
	}
	if !ok {
		fmt.Fprintf(os.Stderr, "no walkthrough draft for %s\n", src)
		return nil
	}
	if f.dry {
		fmt.Fprintf(os.Stdout, "would forget the walkthrough draft for %s\n", src)
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := dropCompareDraft(src); err != nil {
		return err
	}
	if err := dropStartDraft(f.format, src); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "forgot the walkthrough draft for %s\n", src)
	reader, err := f.liveReader(src)
	if err != nil {
		return err
	}
	if reader != "" {
		fmt.Fprintf(os.Stderr, "note: %s was reading it; that review falls back to the PR's own walkthrough, or to the whole diff if it has none\n", reader)
	}
	return nil
}

func (f *forgetter) forgetOrphan(src string) error {
	if f.dry {
		fmt.Fprintf(os.Stdout, "would forget the archived walkthrough draft for %s (no paused review left to restore it)\n", src)
		return nil
	}
	path, ok, err := removableDraft(f.store+"/review-saved-walkthrough", src)
	if err != nil {
		return err
	}
	if ok {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	active, err := draftIsFile(f.store+"/review-walkthrough", src)
	if err != nil {
		return err
	}
	if !active {
		if err := dropCompareDraft(src); err != nil {
			return err
		}
		if err := dropStartDraft(f.format, src); err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stdout, "forgot the archived walkthrough draft for %s (no paused review left to restore it)\n", src)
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
