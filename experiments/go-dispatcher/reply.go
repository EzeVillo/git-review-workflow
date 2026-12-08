package main

// La respuesta de `save --porcelain` (review_saved_state). Go la arma entera
// y sólo entonces la escribe; cualquier caso no cubierto o error de lectura
// vuelve al reply del shell, que es de sólo lectura.
//
// Cubre el panel sin review activa: reviews guardadas con o sin borrador
// archivado, reviews activas que hayan quedado, review-fixes, la config
// (base, remoto, candidatos, guías) y el walkthrough ausente. Deja en el
// shell el walkthrough del autor (sidecar, diff y progreso) y los borradores
// sueltos (walk_each_draft).

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// replyFallback: el save ya se escribió y la respuesta la emitió el shell.
type replyFallback struct{ why string }

func (e replyFallback) Error() string { return e.why }

var branchReviewKey = regexp.MustCompile(`^branch\..*\.review`)

// savedState reproduce review_saved_state. La config se lee de nuevo: el
// snapshot de antes del save no sirve para el continue-guard.
func savedState() ([]byte, error) {
	cfg, remote, base, remotes, err := loadReportConfig()
	if err != nil {
		return nil, err
	}
	absGit, top, format, head, cur, err := readRepo()
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(cur, "review/") {
		return nil, unsupported{"HEAD sigue en review/*"}
	}
	if _, err := os.Lstat(absGit + "/review-checkout-origin"); err == nil {
		return nil, unsupported{"checkout aislado"}
	}
	if err := ensureNoLooseDrafts(absGit); err != nil {
		return nil, err
	}
	walkPath := ""
	if top != "" && absGit != "" {
		walkPath = top + "/.review/walkthrough.md"
		regular, rerr := regularFile(walkPath)
		if rerr != nil {
			return nil, unsupported{"walkthrough ilegible"}
		}
		if regular {
			return nil, unsupported{"walkthrough del autor"}
		}
	}

	refs, byRef, err := listRefs(remote)
	if err != nil {
		return nil, err
	}
	var active, saved []string
	var savedRefs strings.Builder
	var fixes []refLine
	for _, r := range refs {
		switch {
		case strings.HasPrefix(r.name, "refs/heads/review/"):
			active = append(active, strings.TrimPrefix(r.name, "refs/heads/"))
		case strings.HasPrefix(r.name, "refs/heads/review-saved/"):
			short := strings.TrimPrefix(r.name, "refs/heads/")
			if len(saved) > 0 {
				savedRefs.WriteByte('\n')
			}
			savedRefs.WriteString(r.oid)
			savedRefs.WriteByte(' ')
			savedRefs.WriteString(short)
			saved = append(saved, short)
		case strings.HasPrefix(r.name, "refs/heads/review-fixes/"):
			fixes = append(fixes, refLine{oid: r.oid, name: strings.TrimPrefix(r.name, "refs/heads/")})
		}
	}

	merged, err := mergedFixes(base, byRef, fixes, remote)
	if err != nil {
		return nil, err
	}

	var list porcelain
	if len(saved) > 0 {
		list.row("capability", "continue-state")
		list.row("continue-guard", continueGuard(format, absGit, cur, head, savedRefs.String(), cfg))
	}
	for _, name := range active {
		if err := describeBranch(&list, cfg, absGit, name, cur, false); err != nil {
			return nil, err
		}
	}
	for _, name := range saved {
		if err := describeBranch(&list, cfg, absGit, name, cur, true); err != nil {
			return nil, err
		}
	}
	activeSet := map[string]bool{}
	for _, name := range active {
		activeSet[name] = true
	}
	for _, f := range fixes {
		current := "0"
		if f.name == cur {
			current = "1"
		}
		session := "0"
		if activeSet["review/"+strings.TrimPrefix(f.name, "review-fixes/")] {
			session = "1"
		}
		list.row("fixes", f.name, current, session, fixesState(f, remote, byRef, merged))
	}

	var report porcelain
	if base != "" {
		report.row("config", "base", base)
	}
	report.row("config", "remote", remote)
	for _, name := range remotes {
		current := "0"
		if name == remote {
			current = "1"
		}
		report.row("remote-candidate", name, current)
	}
	emitCandidates(&report, refs, remote, cur)
	if err := emitGuidesAndWalk(&report, top, absGit, walkPath, cur); err != nil {
		return nil, err
	}

	var out porcelain
	out.row("save-state", "1")
	out.row("status", "2")
	writePrefixed(&out, "list\t", &list)
	writePrefixed(&out, "config\t", &report)
	out.row("save-state", "complete")
	return out.Bytes(), nil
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
		`^(branch\..*\.review|reviewworkflow\.remote$|reviewworkflow\.base$|remote\..*)`)
	if err != nil {
		return nil, "", "", nil, err
	}
	if code != 0 && code != 1 {
		return nil, "", "", nil, unsupported{"config falló"}
	}
	cfg = &config{values: map[string]string{}}
	remoteSet := false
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
		case key == "reviewworkflow.remote":
			remote = strings.TrimRight(string(val), "\n")
			remoteSet = true
		case key == "reviewworkflow.base":
			base = strings.TrimRight(string(val), "\n")
		case strings.HasPrefix(key, "remote."):
			name := remoteName(key)
			if name == "" || seen[name] {
				continue
			}
			if strings.ContainsAny(name, " \t\n\r") || strings.IndexFunc(name, nonASCII) >= 0 {
				return nil, "", "", nil, unsupported{"remoto no cubierto"}
			}
			seen[name] = true
			remotes = append(remotes, name)
		}
	}
	if !remoteSet {
		remote = "origin" // git config ausente: el shell hace `|| echo origin`
	}
	if remote == "" || strings.ContainsAny(remote, " \t\n\r*?[\\") || strings.IndexFunc(remote, nonASCII) >= 0 {
		return nil, "", "", nil, unsupported{"remoto no cubierto"}
	}
	// git remote lista los nombres en orden de bytes, no en el del archivo.
	sort.Strings(remotes)
	return cfg, remote, base, remotes, nil
}

func nonASCII(r rune) bool { return r > 127 }

func remoteName(key string) string {
	rest := strings.TrimPrefix(key, "remote.")
	i := strings.LastIndex(rest, ".")
	if i <= 0 {
		return ""
	}
	return rest[:i]
}

func readRepo() (absGit, top, format, head, cur string, err error) {
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-toplevel", "--show-object-format", "HEAD", "--symbolic-full-name", "HEAD")
	if err != nil || code != 0 {
		return "", "", "", "", "", unsupported{"rev-parse"}
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 5 {
		return "", "", "", "", "", unsupported{"rev-parse inesperado"}
	}
	absGit, top, format, head = lines[0], lines[1], lines[2], lines[3]
	if format != "sha1" && format != "sha256" {
		return "", "", "", "", "", unsupported{"formato de objetos " + format}
	}
	if name, ok := strings.CutPrefix(lines[4], "refs/heads/"); ok {
		cur = name
	} else if lines[4] != "HEAD" {
		return "", "", "", "", "", unsupported{"HEAD no es una rama"}
	}
	return absGit, top, format, head, cur, nil
}

type refLine struct{ oid, name string }

func listRefs(remote string) ([]refLine, map[string]string, error) {
	out, code, err := git("for-each-ref", "--format=%(objectname) %(refname)", "refs/heads/", "refs/remotes/"+remote+"/")
	if err != nil || code != 0 {
		return nil, nil, unsupported{"for-each-ref"}
	}
	var refs []refLine
	byRef := map[string]string{}
	for _, line := range nonEmptyLines(string(out)) {
		oid, name, ok := strings.Cut(line, " ")
		if !ok || oid == "" || name == "" || strings.ContainsAny(name, " \t") {
			return nil, nil, unsupported{"for-each-ref inesperado"}
		}
		refs = append(refs, refLine{oid, name})
		byRef[name] = oid
	}
	return refs, byRef, nil
}

// mergedFixes es el `for-each-ref --merged` de fixes_scan. nil y nil si no
// hace falta (no hay fixes, no hay base, o todas están vacías).
func mergedFixes(base string, byRef map[string]string, fixes []refLine, remote string) (map[string]bool, error) {
	if base == "" || len(fixes) == 0 {
		return nil, nil
	}
	if strings.ContainsAny(base, " \t\n\r^~:?*[\\") || strings.Contains(base, "..") || strings.Contains(base, "@{") {
		return nil, unsupported{"base de fixes no cubierta"}
	}
	if _, ok := byRef["refs/heads/"+base]; !ok {
		// El shell también acepta un SHA, un tag o la copia remota. Eso queda
		// para el reply del shell.
		return nil, unsupported{"base de fixes no cubierta"}
	}
	need := false
	for _, f := range fixes {
		if !fixIsEmpty(f, remote, byRef) {
			need = true
			break
		}
	}
	if !need {
		return map[string]bool{}, nil
	}
	out, code, err := git("for-each-ref", "--merged", base, "--format=%(refname:short)", "refs/heads/review-fixes/")
	if err != nil || code != 0 {
		return nil, unsupported{"for-each-ref --merged"}
	}
	merged := map[string]bool{}
	for _, line := range nonEmptyLines(string(out)) {
		merged[line] = true
	}
	return merged, nil
}

func fixIsEmpty(f refLine, remote string, byRef map[string]string) bool {
	src := strings.TrimPrefix(f.name, "review-fixes/")
	if oid := byRef["refs/heads/"+src]; oid != "" && oid == f.oid {
		return true
	}
	if oid := byRef["refs/remotes/"+remote+"/"+src]; oid != "" && oid == f.oid {
		return true
	}
	return false
}

func fixesState(f refLine, remote string, byRef map[string]string, merged map[string]bool) string {
	if fixIsEmpty(f, remote, byRef) {
		return "empty"
	}
	if merged == nil {
		return "unknown"
	}
	if merged[f.name] {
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

func emitGuidesAndWalk(p *porcelain, top, absGit, walkPath, cur string) error {
	if top == "" || absGit == "" {
		return nil
	}
	team := top + "/.review/walkthrough-guide.md"
	own := commonDir(absGit) + "/review-walkthrough-guide.md"
	for _, row := range []struct{ kind, path string }{{"team", team}, {"own", own}} {
		state, err := guideState(row.path)
		if err != nil {
			return err
		}
		p.row("guide", row.kind, row.path, state)
	}
	fields := []string{"walkthrough", "absent", walkPath, "0", "0"}
	if cur != "" {
		fields = append(fields, cur)
	}
	p.row(fields...)
	return nil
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

func guideState(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "absent", nil
		}
		return "", unsupported{"guía ilegible"}
	}
	if !st.Mode().IsRegular() {
		return "absent", nil
	}
	if st.Size() == 0 {
		return "empty", nil
	}
	inForce, ambiguous, err := guideInForce(path)
	if err != nil {
		return "", unsupported{"guía ilegible"}
	}
	if ambiguous {
		return "", unsupported{"guía con bytes no ASCII"}
	}
	if inForce {
		return "in-force", nil
	}
	return "empty", nil
}

// guideInForce es guide_in_force bajo LC_ALL=C: un byte ASCII que no es
// espacio. Si sólo hay bytes altos, el resultado depende del locale del shell
// y se delega.
func guideInForce(path string) (inForce, ambiguous bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return false, false, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	sawHigh := false
	for {
		line, rerr := r.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			line = line[:len(line)-1]
		}
		for _, b := range line {
			if b >= 128 {
				sawHigh = true
				continue
			}
			if !isPOSIXSpace(b) {
				return true, false, nil
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			return false, false, rerr
		}
	}
	return false, sawHigh, nil
}

func isPOSIXSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\v' || b == '\f' || b == '\r'
}

func regularFile(path string) (bool, error) {
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return st.Mode().IsRegular(), nil
}

var (
	errDraftFound = errors.New("borrador suelto")
	errDraftLink  = errors.New("enlace")
)

// ensureNoLooseDrafts delega si walk_draft_list emitiría algo. Un directorio
// vacío —lo que queda después de archivar el borrador de la review— no.
func ensureNoLooseDrafts(absGit string) error {
	root := absGit + "/review-walkthrough"
	st, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return unsupported{"borradores ilegibles"}
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return unsupported{"borradores sueltos"}
	}
	if !st.IsDir() {
		return nil
	}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return errDraftLink
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, ".names/") && name == ".draft.md" {
			return errDraftFound
		}
		if !strings.HasPrefix(rel, ".names/") && strings.HasSuffix(name, ".md") {
			return errDraftFound
		}
		return nil
	})
	if errors.Is(err, errDraftFound) || errors.Is(err, errDraftLink) {
		return unsupported{"borradores sueltos"}
	}
	if err != nil {
		return unsupported{"borradores ilegibles"}
	}
	return nil
}
