package main

// La respuesta de `save --porcelain` (review_saved_state) y las lecturas del
// panel `list --porcelain` y `config --porcelain`. Go las arma enteras y sólo
// entonces las escribe; cualquier caso no cubierto o error de lectura vuelve
// al shell, que es de sólo lectura.
//
// `list` y `config` cubren una review activa (whole, walk, step), reviews
// guardadas, review-fixes, finish pendiente, remotos y guías. `config` además
// informa el walkthrough del autor. La respuesta de save no cambia: sigue
// dejando en el shell ese walkthrough y los borradores sueltos.

import (
	"bytes"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

var branchReviewKey = regexp.MustCompile(`^branch\..*\.review`)

// reviewedMark es la clave de walk_reviewed_markers.
var reviewedMark = regexp.MustCompile(`^reviewworkflow(local)?[.].*[.]reviewed$`)

var (
	draftKeyLine = regexp.MustCompile(`^>[ \t]*[Kk][Ee][Yy][ \t]*$`)
)

// savedState is what a client needs after save: the lists and the settings,
// read again.
func savedState() ([]byte, error) {
	pn, err := loadPanel()
	if err != nil {
		return nil, err
	}
	list, err := pn.listBody()
	if err != nil {
		return nil, err
	}
	report, err := pn.configBody()
	if err != nil {
		return nil, err
	}
	var out porcelain
	out.row("save-state", "1")
	out.row("status", "2")
	writePrefixed(&out, "list\t", list)
	writePrefixed(&out, "config\t", report)
	out.row("save-state", "complete")
	return out.Bytes(), nil
}

// panel es la lectura compartida de list, config y la respuesta de save:
// una config, un rev-parse y un for-each-ref.
type panel struct {
	cfg                 *config
	remote, base        string
	remotes             []string
	absGit, top, format string
	store               string // dónde viven los borradores (review_persistence_gitdir)
	head, cur           string
	refs                []refLine
	byRef               map[string]string
}

func loadPanel() (*panel, error) {
	cfg, remote, base, remotes, err := loadReportConfig()
	if err != nil {
		return nil, err
	}
	repo, err := readRepo()
	if err != nil {
		return nil, err
	}
	absGit, top, format, head, cur := repo.gitdir, repo.top, repo.format, repo.head, repo.branch
	store, err := persistenceGitdir(absGit)
	if err != nil {
		return nil, err
	}
	refs, byRef, err := listRefs(remote)
	if err != nil {
		return nil, err
	}
	return &panel{
		cfg: cfg, remote: remote, base: base, remotes: remotes,
		absGit: absGit, store: store, top: top, format: format, head: head, cur: cur,
		refs: refs, byRef: byRef,
	}, nil
}

// listPorcelain es `list --porcelain`, también con una review activa.
func listPorcelain() ([]byte, error) {
	pn, err := loadPanel()
	if err != nil {
		return nil, err
	}
	list, err := pn.listBody()
	if err != nil {
		return nil, err
	}
	return list.Bytes(), nil
}

// listBody has a row for every review, saved review and branch of corrections.
func (pn *panel) listBody() (*porcelain, error) {
	active, saved, fixes := pn.reviewBranches()
	merged, err := pn.mergedFixes(fixes)
	if err != nil {
		return nil, err
	}
	var list porcelain
	if len(saved) > 0 {
		var refs []string
		for _, r := range saved {
			refs = append(refs, r.oid+" "+r.name)
		}
		list.row("capability", "continue-state")
		list.row("continue-guard", continueGuard(pn.format, pn.absGit, pn.cur, pn.head, strings.Join(refs, "\n"), pn.cfg))
	}
	sessions := map[string]bool{}
	for _, r := range active {
		sessions[strings.TrimPrefix(r.name, "review/")] = true
		if err := describeBranch(&list, pn.cfg, pn.store, r.name, pn.cur, false); err != nil {
			return nil, err
		}
	}
	for _, r := range saved {
		if err := describeBranch(&list, pn.cfg, pn.store, r.name, pn.cur, true); err != nil {
			return nil, err
		}
	}
	for _, f := range fixes {
		list.row("fixes", f.name, flag(f.name == pn.cur), flag(sessions[strings.TrimPrefix(f.name, "review-fixes/")]), pn.fixesState(f, merged))
	}
	return &list, nil
}

// reviewBranches are the branches of the reviews, without refs/heads/.
func (pn *panel) reviewBranches() (active, saved, fixes []refLine) {
	for _, r := range pn.refs {
		name, ok := strings.CutPrefix(r.name, "refs/heads/")
		if !ok {
			continue
		}
		r.name = name
		switch kind, _, _ := strings.Cut(name, "/"); kind {
		case "review":
			active = append(active, r)
		case "review-saved":
			saved = append(saved, r)
		case "review-fixes":
			fixes = append(fixes, r)
		}
	}
	return active, saved, fixes
}

func (pn *panel) configBody() (*porcelain, error) {
	var report porcelain
	if pn.base != "" {
		report.row("config", "base", pn.base)
	}
	report.row("config", "remote", pn.remote)
	for _, name := range pn.remotes {
		current := "0"
		if name == pn.remote {
			current = "1"
		}
		report.row("remote-candidate", name, current)
	}
	emitCandidates(&report, pn.refs, pn.remote, pn.cur)
	if err := emitDrafts(&report, pn.store, pn.cfg.marks); err != nil {
		return nil, err
	}
	if err := pn.emitGuidesAndWalk(&report); err != nil {
		return nil, err
	}
	return &report, nil
}

func writePrefixed(dst *porcelain, prefix string, src *porcelain) {
	body := src.String()
	if body == "" {
		return
	}
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		dst.WriteString(prefix)
		dst.WriteString(line)
		dst.WriteByte('\n')
	}
}

// loadReportConfig lee de una vez las claves de la review, reviewworkflow.base,
// reviewworkflow.remote y los remotos. Los registros del guard son sólo los
// de branch.*.review, en el orden de git, como review_config_init.
func loadReportConfig() (cfg *config, remote, base string, remotes []string, err error) {
	out, code, err := git("config", "--null", "--get-regexp",
		`^(branch\..*\.review|reviewworkflow\.remote$|reviewworkflow\.base$|remote\..*|reviewworkflow(local)?[.].*[.]reviewed$)`)
	if err != nil {
		return nil, "", "", nil, err
	}
	if code != 0 && code != 1 {
		return nil, "", "", nil, stopMsg("could not read the configuration")
	}
	cfg = &config{values: map[string]string{}, marks: map[string]bool{}}
	seen := map[string]bool{}
	for _, entry := range bytes.Split(out, []byte{0}) {
		nl := bytes.IndexByte(entry, '\n')
		if nl < 0 {
			continue
		}
		key, val := string(entry[:nl]), entry[nl+1:]
		switch {
		case branchReviewKey.MatchString(key):
			cfg.add(key, val)
		case reviewedMark.MatchString(key):
			cfg.marks[key+" "+string(val)] = true
		case key == "reviewworkflow.remote":
			remote = strings.TrimRight(string(val), "\n")
		case key == "reviewworkflow.base":
			base = strings.TrimRight(string(val), "\n")
		case strings.HasPrefix(key, "remote."):
			name := remoteName(key)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			remotes = append(remotes, name)
		}
	}
	if remote == "" {
		remote = "origin"
	}
	// git remote lista los nombres en orden de bytes, no en el del archivo.
	sort.Strings(remotes)
	return cfg, remote, base, remotes, nil
}

func remoteName(key string) string {
	rest := strings.TrimPrefix(key, "remote.")
	i := strings.LastIndex(rest, ".")
	if i <= 0 {
		return ""
	}
	return rest[:i]
}

// repoHead is the checkout where a command runs. head and branch are empty
// while there are no commits, and branch with a detached HEAD.
type repoHead struct{ gitdir, top, format, head, branch string }

func readRepo() (repoHead, error) {
	ask := []string{"rev-parse", "--absolute-git-dir", "--show-toplevel", "--show-object-format"}
	out, code, err := git(append(ask, "HEAD", "--symbolic-full-name", "HEAD")...)
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if err == nil && code == 0 && len(lines) == 5 {
		branch, ok := strings.CutPrefix(lines[4], "refs/heads/")
		if !ok {
			branch = ""
		}
		return repoHead{lines[0], lines[1], lines[2], lines[3], branch}, nil
	}
	if err := noCheckout(); err != errNoCommit {
		return repoHead{}, err
	}
	out, code, err = git(ask...)
	lines = strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if err != nil || code != 0 || len(lines) != 3 {
		return repoHead{}, stopMsg("could not read the current checkout")
	}
	return repoHead{gitdir: lines[0], top: lines[1], format: lines[2]}, nil
}

type refLine struct{ oid, name string }

func listRefs(remote string) ([]refLine, map[string]string, error) {
	lines, err := forEachRef("%(objectname) %(refname)", "refs/heads/", "refs/remotes/"+remote+"/")
	if err != nil {
		return nil, nil, err
	}
	var refs []refLine
	byRef := map[string]string{}
	for _, line := range lines {
		oid, name, _ := strings.Cut(line, " ")
		refs = append(refs, refLine{oid, name})
		byRef[name] = oid
	}
	return refs, byRef, nil
}

// mergedFixes are the branches of corrections that the base already has. nil if
// there is no base to ask.
func (pn *panel) mergedFixes(fixes []refLine) (map[string]bool, error) {
	if !slices.ContainsFunc(fixes, func(f refLine) bool { return !pn.fixIsEmpty(f) }) {
		return nil, nil
	}
	base, err := pn.baseCommit("refs/heads/", "refs/remotes/"+pn.remote+"/")
	if err != nil || base == "" {
		return nil, err
	}
	branches, err := forEachRef("%(refname:lstrip=2)", "--merged="+base, "refs/heads/review-fixes/")
	merged := map[string]bool{}
	for _, branch := range branches {
		merged[branch] = true
	}
	return merged, err
}

// baseCommit is the base of the project, looked up in these places in order
// and then as any revision. "" if there is none.
func (pn *panel) baseCommit(places ...string) (string, error) {
	if pn.base == "" {
		return "", nil
	}
	for _, place := range places {
		if oid := pn.byRef[place+pn.base]; oid != "" {
			return oid, nil
		}
	}
	return commitOID(pn.base)
}

func (pn *panel) fixIsEmpty(f refLine) bool {
	src := strings.TrimPrefix(f.name, "review-fixes/")
	return f.oid == pn.byRef["refs/heads/"+src] || f.oid == pn.byRef["refs/remotes/"+pn.remote+"/"+src]
}

func (pn *panel) fixesState(f refLine, merged map[string]bool) string {
	switch {
	case pn.fixIsEmpty(f):
		return "empty"
	case merged == nil:
		return "unknown"
	case merged[f.name]:
		return "merged"
	}
	return "unmerged"
}

// continueGuard es review_continue_guard_capture: el id de blob de los campos
// separados por NUL, con los registros de config releídos después del save.
func continueGuard(format, gitdir, cur, head, refs string, cfg *config) string {
	var payload bytes.Buffer
	var records strings.Builder
	for _, rec := range cfg.records {
		records.WriteString(rec)
		records.WriteByte('\n')
	}
	records.WriteString("__review_config_ok__\t")
	for _, s := range []string{"git-review-continue-state-v1", gitdir, cur, head, refs, records.String()} {
		payload.WriteString(s)
		payload.WriteByte(0)
	}
	return (&review{format: format}).hashBlob(payload.Bytes())
}

func describeBranch(p *porcelain, cfg *config, gitdir, branch, cur string, saved bool) error {
	current := "0"
	if branch == cur {
		current = "1"
	}
	savedFlag := "0"
	if saved {
		savedFlag = "1"
	}
	prefix := "branch." + branch + "."
	src, hasSrc := cfg.lookup(prefix + "reviewsource")
	if !hasSrc || src == "" {
		p.row("branch", branch, savedFlag, current, "1")
	} else {
		mode := "whole"
		if v, ok := cfg.lookup(prefix + "reviewmode"); ok {
			mode = v
		}
		pos, total := "", ""
		switch mode {
		case "step":
			if v, ok := cfg.lookup(prefix + "reviewstep"); ok {
				pos = v
			}
			if v, ok := cfg.lookup(prefix + "reviewreadstep"); ok {
				pos = v
			}
			if v, ok := cfg.lookup(prefix + "reviewcount"); ok {
				total = v
			}
		case "walk":
			if v, ok := cfg.lookup(prefix + "reviewwalkstep"); ok {
				pos = v
			}
			if v, ok := cfg.lookup(prefix + "reviewwalkcount"); ok {
				total = v
			}
		}
		if pos != "" && total != "" {
			p.row("branch", branch, savedFlag, current, "0", mode, pos, total)
		} else {
			p.row("branch", branch, savedFlag, current, "0", mode)
		}
	}
	has, err := rowHasDraft(cfg, gitdir, branch)
	if err != nil {
		return err
	}
	if has {
		p.row("branch-draft", branch)
	}
	if !saved {
		if undo, ok := cfg.lookup(prefix + "reviewundohead"); ok && undo != "" {
			state := "pending"
			if cfg.get(prefix+"reviewresume") == "conflict" {
				state = "conflict"
			}
			onto := "0"
			if cfg.get(prefix+"reviewundokind") == "onto-source" {
				onto = "1"
			}
			p.row("finish", branch, state, onto)
		}
	}
	return nil
}

// rowHasDraft es la pregunta de custodia: el archivo existe, vacío o no.
// reviewdraftfiled ausente o vacío cuenta como archivado por esta review.
func rowHasDraft(cfg *config, gitdir, branch string) (bool, error) {
	prefix := "branch." + branch + "."
	src := cfg.get(prefix + "reviewdraft")
	if src == "" {
		src = cfg.get(prefix + "reviewsource")
	}
	if src == "" {
		return false, nil
	}
	base := gitdir + "/review-walkthrough"
	if strings.HasPrefix(branch, "review-saved/") {
		if v, ok := cfg.lookup(prefix + "reviewdraftfiled"); ok && v != "" && v != "1" {
			return false, nil
		}
		base = gitdir + "/review-saved-walkthrough"
	}
	path, err := draftFile(base, src)
	if err != nil {
		return false, err
	}
	return isRegular(path), nil
}

func emitCandidates(p *porcelain, refs []refLine, remote, cur string) {
	prefix := "refs/remotes/" + remote + "/"
	for _, r := range refs {
		var name, origin string
		switch {
		case strings.HasPrefix(r.name, "refs/heads/"):
			name = strings.TrimPrefix(r.name, "refs/heads/")
			origin = "local"
		case strings.HasPrefix(r.name, prefix):
			name = strings.TrimPrefix(r.name, prefix)
			origin = "remote"
		default:
			continue
		}
		if excludedCandidate(name) {
			continue
		}
		current := "0"
		if origin == "local" && name == cur {
			current = "1"
		}
		p.row("candidate", name, origin, current)
		p.row("candidate-ref", name, origin, r.name)
	}
}

func excludedCandidate(name string) bool {
	return name == "HEAD" || strings.HasPrefix(name, "review/") ||
		strings.HasPrefix(name, "review-saved/") || strings.HasPrefix(name, "review-fixes/")
}

func (pn *panel) emitGuidesAndWalk(p *porcelain) error {
	team, own := guidePaths(pn.top, pn.absGit)
	p.row("guide", "team", team, guideState(team))
	p.row("guide", "own", own, guideState(own))
	path := pn.top + "/.review/walkthrough.md"
	state, ann, tot := "absent", "0", "0"
	if isRegular(path) {
		var err error
		if state, ann, tot, err = pn.walkthroughState(path); err != nil {
			return err
		}
	}
	fields := []string{"walkthrough", state, path, ann, tot}
	if pn.cur != "" {
		fields = append(fields, pn.cur)
	}
	p.row(fields...)
	return nil
}

// walkthroughState says if the walkthrough in the tree is about the commits in
// HEAD (in-sync), about older ones (stale), or about a PR that the base already
// has (superseded), and how far along it is.
func (pn *panel) walkthroughState(path string) (state, ann, tot string, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", "", stopMsg("could not read " + path)
	}
	info := readDraftInfo(raw)
	state = "unknown"
	if tip := sidecarBlockTip(raw); tip != "" {
		_, code, err := git("diff", "--quiet", tip, "HEAD", "--", ":/", ":(top,exclude).review")
		if err != nil {
			return "", "", "", err
		}
		switch code {
		case 0:
			state = "in-sync"
		case 1:
			state = "stale"
			base, err := pn.baseCommit("refs/remotes/"+pn.remote+"/", "refs/heads/")
			if err != nil {
				return "", "", "", err
			}
			if base != "" && isAncestor(tip, base) {
				state = "superseded"
			}
		}
	}
	return state, strconv.Itoa(info.ann), strconv.Itoa(info.tot), nil
}

func hexOID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func field2(fields []string) string {
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}

// commonDir imita ${_gpi_gitdir%/worktrees/*}: el sufijo más corto, o sea la
// última aparición de /worktrees/.
func commonDir(absGit string) string {
	const mark = "/worktrees/"
	if i := strings.LastIndex(absGit, mark); i >= 0 {
		return absGit[:i]
	}
	return absGit
}
