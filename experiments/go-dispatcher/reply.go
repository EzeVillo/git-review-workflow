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
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// replyFallback: el save ya se escribió y la respuesta la emitió el shell.
type replyFallback struct{ why string }

func (e replyFallback) Error() string { return e.why }

var branchReviewKey = regexp.MustCompile(`^branch\..*\.review`)

var (
	generatedLine = regexp.MustCompile(`^[ \t]*Generated with: `)
	draftKeyLine  = regexp.MustCompile(`^>[ \t]*[Kk][Ee][Yy][ \t]*$`)
)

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
	pn := &panel{
		cfg: cfg, remote: remote, base: base, remotes: remotes,
		absGit: absGit, top: top, format: format, head: head, cur: cur,
		refs: refs, byRef: byRef,
	}
	list, err := pn.listBody()
	if err != nil {
		return nil, err
	}
	// El walkthrough ya se rechazó arriba: renderWalk queda en falso y, si el
	// archivo apareciera igual, el motivo del log no cambia.
	report, err := pn.configBody(false)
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
	head, cur           string
	refs                []refLine
	byRef               map[string]string
}

func loadPanel() (*panel, error) {
	cfg, remote, base, remotes, err := loadReportConfig()
	if err != nil {
		return nil, err
	}
	absGit, top, format, head, cur, err := readRepo()
	if err != nil {
		return nil, err
	}
	refs, byRef, err := listRefs(remote)
	if err != nil {
		return nil, err
	}
	return &panel{
		cfg: cfg, remote: remote, base: base, remotes: remotes,
		absGit: absGit, top: top, format: format, head: head, cur: cur,
		refs: refs, byRef: byRef,
	}, nil
}

// listPorcelain es `list --porcelain`, también con una review activa. El
// informe humano sigue en el shell.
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

// configPorcelain es `config --porcelain` sin rama ni opciones. Un borrador
// suelto vuelve al shell; el walkthrough del autor se informa acá.
func configPorcelain() ([]byte, error) {
	pn, err := loadPanel()
	if err != nil {
		return nil, err
	}
	if err := ensureNoLooseDrafts(pn.absGit); err != nil {
		return nil, err
	}
	report, err := pn.configBody(true)
	if err != nil {
		return nil, err
	}
	return report.Bytes(), nil
}

// listBody es review_list_report 1. Vacío (y exit 0) si no hay reviews.
func (pn *panel) listBody() (*porcelain, error) {
	var active, saved []string
	var savedRefs strings.Builder
	var fixes []refLine
	for _, r := range pn.refs {
		// %(refname:short) antepone heads/ si un tag tiene el mismo nombre.
		// El shell usa esa forma en la fila y en el continue-guard.
		canon := strings.TrimPrefix(r.name, "refs/heads/")
		disp := r.short
		if disp == "" {
			disp = canon
		}
		switch {
		case strings.HasPrefix(r.name, "refs/heads/review/"):
			active = append(active, disp)
		case strings.HasPrefix(r.name, "refs/heads/review-saved/"):
			if len(saved) > 0 {
				savedRefs.WriteByte('\n')
			}
			savedRefs.WriteString(r.oid)
			savedRefs.WriteByte(' ')
			savedRefs.WriteString(disp)
			saved = append(saved, disp)
		case strings.HasPrefix(r.name, "refs/heads/review-fixes/"):
			fixes = append(fixes, refLine{oid: r.oid, name: canon, short: disp})
		}
	}
	merged, err := mergedFixes(pn.base, pn.byRef, fixes, pn.remote)
	if err != nil {
		return nil, err
	}
	var list porcelain
	if len(saved) > 0 {
		list.row("capability", "continue-state")
		list.row("continue-guard", continueGuard(pn.format, pn.absGit, pn.cur, pn.head, savedRefs.String(), pn.cfg))
	}
	for _, name := range active {
		if err := describeBranch(&list, pn.cfg, pn.absGit, name, pn.cur, false); err != nil {
			return nil, err
		}
	}
	for _, name := range saved {
		if err := describeBranch(&list, pn.cfg, pn.absGit, name, pn.cur, true); err != nil {
			return nil, err
		}
	}
	activeSet := map[string]bool{}
	for _, name := range active {
		activeSet[name] = true
	}
	for _, f := range fixes {
		current := "0"
		if f.name == pn.cur {
			current = "1"
		}
		session := "0"
		if activeSet["review/"+strings.TrimPrefix(f.name, "review-fixes/")] {
			session = "1"
		}
		shown := f.short
		if shown == "" {
			shown = f.name
		}
		list.row("fixes", shown, current, session, fixesState(f, pn.remote, pn.byRef, merged))
	}
	return &list, nil
}

// configBody es review_config_report con compare_mode=0 y branch vacío.
// renderWalk informa el sidecar; en falso, un archivo regular es el caso que
// la respuesta de save deja en el shell.
func (pn *panel) configBody(renderWalk bool) (*porcelain, error) {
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
	if err := pn.emitGuidesAndWalk(&report, renderWalk); err != nil {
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

type refLine struct{ oid, name, short string }

func listRefs(remote string) ([]refLine, map[string]string, error) {
	out, code, err := git("for-each-ref", "--format=%(objectname) %(refname) %(refname:short)", "refs/heads/", "refs/remotes/"+remote+"/")
	if err != nil || code != 0 {
		return nil, nil, unsupported{"for-each-ref"}
	}
	var refs []refLine
	byRef := map[string]string{}
	for _, line := range nonEmptyLines(string(out)) {
		oid, rest, ok := strings.Cut(line, " ")
		name, short, ok2 := strings.Cut(rest, " ")
		if !ok || !ok2 || oid == "" || name == "" || short == "" || strings.ContainsAny(name, " \t") {
			return nil, nil, unsupported{"for-each-ref inesperado"}
		}
		refs = append(refs, refLine{oid, name, short})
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
	key := f.short
	if key == "" {
		key = f.name
	}
	if merged[key] {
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

func (pn *panel) emitGuidesAndWalk(p *porcelain, renderWalk bool) error {
	if pn.top == "" || pn.absGit == "" {
		return nil
	}
	team := pn.top + "/.review/walkthrough-guide.md"
	own := commonDir(pn.absGit) + "/review-walkthrough-guide.md"
	for _, row := range []struct{ kind, path string }{{"team", team}, {"own", own}} {
		state, err := guideState(row.path)
		if err != nil {
			return err
		}
		p.row("guide", row.kind, row.path, state)
	}
	walkPath := pn.top + "/.review/walkthrough.md"
	regular, err := regularFile(walkPath)
	if err != nil {
		return unsupported{"walkthrough ilegible"}
	}
	state, ann, tot := "absent", "0", "0"
	if regular {
		if !renderWalk {
			return unsupported{"walkthrough del autor"}
		}
		state, ann, tot, err = pn.walkthroughState(walkPath)
		if err != nil {
			return err
		}
	}
	fields := []string{"walkthrough", state, walkPath, ann, tot}
	if pn.cur != "" {
		fields = append(fields, pn.cur)
	}
	p.row(fields...)
	return nil
}

// walkthroughState es emit_walkthrough_record cuando el archivo existe:
// in-sync, stale, superseded o unknown, y el par anotadas/total.
func (pn *panel) walkthroughState(path string) (state, ann, tot string, err error) {
	state = "unknown"
	tip, err := sidecarTip(path)
	if err != nil {
		return "", "", "", unsupported{"walkthrough no cubierto"}
	}
	if tip != "" {
		_, code, gerr := git("diff", "--quiet", tip, "HEAD", "--", ".", ":(exclude).review")
		if gerr != nil {
			return "", "", "", gerr
		}
		switch code {
		case 0:
			state = "in-sync"
		case 1:
			state = "stale"
		}
		if state == "stale" && pn.base != "" {
			baseref, ok := pn.walkBaseRef()
			if !ok {
				return "", "", "", unsupported{"base del walkthrough no cubierta"}
			}
			if baseref != "" {
				_, c, gerr := git("merge-base", "--is-ancestor", tip, baseref)
				if gerr != nil {
					return "", "", "", gerr
				}
				if c == 0 {
					state = "superseded"
				}
			}
		}
	}
	ann, tot, err = draftProgress(path)
	if err != nil {
		return "", "", "", unsupported{"walkthrough no cubierto"}
	}
	return state, ann, tot, nil
}

// walkBaseRef prefiere la copia remota, como emit_walkthrough_record. ok es
// falso cuando el nombre no se puede resolver con las refs ya leídas.
func (pn *panel) walkBaseRef() (string, bool) {
	base := pn.base
	if strings.ContainsAny(base, " \t\n\r^~:?*[\\") || strings.Contains(base, "..") || strings.Contains(base, "@{") {
		return "", false
	}
	if _, ok := pn.byRef["refs/remotes/"+pn.remote+"/"+base]; ok {
		return "refs/remotes/" + pn.remote + "/" + base, true
	}
	if _, ok := pn.byRef["refs/heads/"+base]; ok {
		return "refs/heads/" + base, true
	}
	return "", true
}

// sidecarTip es walk_sidecar_block_tip: IFS es sólo espacio, a lo sumo 80
// líneas, y para en ## o en -->. El CR final no es espacio.
func sidecarTip(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for n := 1; n <= 80; n++ {
		line, rerr := r.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			line = line[:len(line)-1]
		}
		k, v, rest := splitSpaces(string(line))
		if k == "tip" && hexOID(v) {
			return v, nil
		}
		if k == "##" || strings.Contains(rest+v+k, "-->") {
			return "", nil
		}
		if rerr != nil {
			if rerr == io.EOF {
				return "", nil
			}
			return "", rerr
		}
	}
	return "", nil
}

// splitSpaces parte como `read` con IFS=' ': recorta espacios de los bordes
// y junta los delimitadores consecutivos.
func splitSpaces(line string) (k, v, rest string) {
	for len(line) > 0 && line[0] == ' ' {
		line = line[1:]
	}
	for len(line) > 0 && line[len(line)-1] == ' ' {
		line = line[:len(line)-1]
	}
	var fields []string
	for _, p := range strings.Split(line, " ") {
		if p != "" {
			fields = append(fields, p)
		}
	}
	if len(fields) > 0 {
		k = fields[0]
	}
	if len(fields) > 1 {
		v = fields[1]
	}
	if len(fields) > 2 {
		rest = strings.Join(fields[2:], " ")
	}
	return k, v, rest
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

// draftProgress es el par anotadas/total de walk_draft_progress para un archivo.
func draftProgress(path string) (string, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	if len(raw) == 0 {
		return "0", "0", nil
	}
	text := string(raw)
	if strings.HasSuffix(text, "\n") {
		text = text[:len(text)-1]
	}
	lines := strings.Split(text, "\n")
	var (
		inentry, numbered, prose, whyc bool
		huseen, huph, huopen, preamble bool
		inblock                        bool
		ann, tot                       int
	)
	closeEntry := func() {
		if inentry && numbered && prose && !whyc {
			ann++
		}
		inentry = false
	}
	closeFile := func() {
		closeEntry()
		if huseen || huph {
			tot++
			if !huph {
				ann++
			}
		}
		huopen, huseen, huph = false, false, false
	}
	for i, line := range lines {
		if i == 0 {
			closeFile()
			ann, tot = 0, 0
			inblock = false
			preamble = true
			line = strings.TrimPrefix(line, bom)
		}
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "<!-- git-review-range:") {
			inblock = true
		}
		if inblock && strings.Contains(line, "-->") {
			inblock = false
		}
		fields := strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' })
		f1 := ""
		if len(fields) > 0 {
			f1 = fields[0]
		}
		if inblock && f1 == "tip" && hexOID(field2(fields)) {
			continue
		}
		if inblock && (f1 == "compare-from" || f1 == "compare-to") {
			continue
		}
		if inblock && generatedLine.MatchString(line) {
			continue
		}
		if strings.HasPrefix(line, "## ") {
			closeEntry()
			title := strings.TrimRight(line[3:], " \t")
			switch {
			case numberedHeader.MatchString(title):
				tot++
				inentry, numbered, prose, whyc = true, true, false, false
				preamble, huopen = false, false
			case strings.HasPrefix(title, "?. "):
				tot++
				inentry, numbered, prose, whyc = true, false, false, false
				preamble, huopen = false, false
			default:
				huopen = preamble && strings.EqualFold(title, "heads-up")
			}
			continue
		}
		if preamble && strings.HasPrefix(line, "<!-- heads-up") {
			huph = true
		}
		if huopen && strings.ContainsFunc(line, func(r rune) bool { return r != ' ' && r != '\t' }) {
			huseen = true
		}
		if inentry {
			if strings.HasPrefix(line, "<!-- why") {
				whyc = true
				continue
			}
			if draftKeyLine.MatchString(line) || strings.HasPrefix(line, "> at: ") {
				continue
			}
			if strings.ContainsFunc(line, func(r rune) bool { return r != ' ' && r != '\t' }) {
				prose = true
			}
		}
	}
	closeFile()
	return strconv.Itoa(ann), strconv.Itoa(tot), nil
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
