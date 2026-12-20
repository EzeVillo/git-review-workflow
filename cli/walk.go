package main

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

var (
	numberedHeader = regexp.MustCompile(`^[0-9]+\. `)
	keyMarker      = regexp.MustCompile(`^> key[ \t\n\v\f\r]*$`)
	mdComponent    = regexp.MustCompile(`(?s)\.[Mm][Dd]/`)
	bom            = "\xef\xbb\xbf"
)

// normalize is the text of a walkthrough without its byte order mark, its CRs
// and the blank lines at the end. A redirection in Windows PowerShell writes
// UTF-16.
func normalize(raw []byte) string {
	text := string(raw)
	if len(raw) > 1 && (raw[0] == 0xFF && raw[1] == 0xFE || raw[0] == 0xFE && raw[1] == 0xFF) {
		units := make([]uint16, 0, len(raw)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			low, high := raw[i], raw[i+1]
			if raw[0] == 0xFE {
				low, high = high, low
			}
			units = append(units, uint16(high)<<8|uint16(low))
		}
		text = string(utf16.Decode(units))
	}
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\x00", ""), bom)
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// docLines: las líneas que ve un awk alimentado con printf '%s\n' "$content".
func docLines(content string) []string { return strings.Split(content, "\n") }

func trimTrailingBlank(s string) string { return strings.TrimRight(s, " \t") }

type parsedEntry struct {
	ord  string // without leading zeros: a number can be longer than an integer
	path string
}

func ordLess(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

// walkParse es walk_parse: una entrada por cada "## N. ruta" con ruta no vacía.
func walkParse(content string) []parsedEntry {
	var out []parsedEntry
	for _, l := range docLines(content) {
		line, ok := strings.CutPrefix(l, "## ")
		if !ok {
			continue
		}
		m := numberedHeader.FindString(line)
		if m == "" {
			continue
		}
		ord := strings.TrimLeft(m[:len(m)-2], "0")
		if path := trimTrailingBlank(line[len(m):]); path != "" {
			out = append(out, parsedEntry{ord, path})
		}
	}
	return out
}

// walkSequence es walk_sequence: entradas del walkthrough dentro del rango,
// ordenadas como `sort -k1,1n` en LC_ALL=C (empates por la línea completa).
func walkSequence(content string, rng []string) []string {
	if content == "" {
		return nil
	}
	in := map[string]bool{}
	for _, p := range rng {
		in[p] = true
	}
	entries := walkParse(content)
	var kept []parsedEntry
	for _, e := range entries {
		if in[e.path] {
			kept = append(kept, e)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].ord != kept[j].ord {
			return ordLess(kept[i].ord, kept[j].ord)
		}
		return kept[i].path < kept[j].path
	})
	seq := make([]string, len(kept))
	for i, e := range kept {
		seq[i] = e.path
	}
	return seq
}

// walkReadingOrder es walk_reading_order: la secuencia guiada y después los
// archivos del rango sin entrada, en el orden de git.
func walkReadingOrder(content string, rng []string) []string {
	seq := walkSequence(content, rng)
	if len(seq) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, p := range seq {
		seen[p] = true
	}
	order := append([]string(nil), seq...)
	for _, p := range rng {
		if !seen[p] {
			order = append(order, p)
		}
	}
	return order
}

// entryFlags es la pasada del escáner en modo fields: qué rutas tienen una
// entrada numerada y cuáles llevan la marca "> key".
func entryFlags(content string) (key, annotated map[string]bool) {
	key, annotated = map[string]bool{}, map[string]bool{}
	cur := ""
	for _, l := range docLines(content) {
		if strings.HasPrefix(l, "## ") {
			line := l[3:]
			numbered := false
			if m := numberedHeader.FindString(line); m != "" {
				line, numbered = line[len(m):], true
			} else if rest, ok := strings.CutPrefix(line, "?. "); ok {
				line = rest
			} else {
				cur = ""
				continue
			}
			line = trimTrailingBlank(line)
			cur = line
			if numbered && line != "" {
				annotated[line] = true
			}
			continue
		}
		if cur != "" && keyMarker.MatchString(l) {
			key[cur] = true
		}
	}
	return key, annotated
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// draft: el borrador del revisor según walk_draft_file y walk_draft_body.
type draft struct {
	inForce    bool
	body       string
	reportPath string // la ruta absoluta que imprime el registro draft
}

func draftFile(base, src string) (string, error) {
	alt := base + "/.names/" + src + "/.draft.md"
	if isRegular(alt) {
		return alt, nil
	}
	f := base + "/" + src + ".md"
	st, err := os.Stat(f)
	switch {
	case err == nil && st.Mode().IsRegular():
		return f, nil
	case err == nil && st.IsDir():
		// walk_draft_file: si un descendiente legacy ocupa el directorio
		// (<src>.md/otro.md), el borrador de <src> va a .names. Un directorio
		// inesperado se deja en su ruta y lo rechaza el guard de escritura.
		if legacyDraftOwned(f) {
			return alt, nil
		}
		return f, nil
	case err != nil && mdComponent.MatchString(src):
		return alt, nil
	}
	return f, nil
}

// legacyDraftOwned es _walk_draft_list_dir en modo legacy con alguna
// línea: un *.md bajo ese directorio que .names de esa misma raíz no tapó.
// El glob del shell no ve nombres que empiezan con punto.
func legacyDraftOwned(dir string) bool {
	return legacyDraftHit(dir, "", dir)
}

func legacyDraftHit(dir, prefix, root string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		name := e.Name()
		if name == "" || name[0] == '.' {
			continue
		}
		path := dir + "/" + name
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		if st.IsDir() {
			if legacyDraftHit(path, prefix+name+"/", root) {
				return true
			}
			continue
		}
		if !st.Mode().IsRegular() || !strings.HasSuffix(name, ".md") {
			continue
		}
		src := prefix + strings.TrimSuffix(name, ".md")
		if !isRegular(root + "/.names/" + src + "/.draft.md") {
			return true
		}
	}
	return false
}

func (r *review) loadDraft(src string) (*draft, error) {
	// En un checkout aislado el borrador vive en el gitdir de origen.
	if err := r.resolveStore(); err != nil {
		return nil, err
	}
	path, err := draftFile(r.storeDir()+"/review-walkthrough", src)
	if err != nil {
		return nil, err
	}
	d := &draft{reportPath: path}
	if d.inForce, d.body, err = draftBody(path); err != nil {
		return nil, err
	}
	return d, nil
}

// draftBody es walk_draft_body: el borrador rige si es un archivo regular con
// algo más que espacios. Uno vacío o sólo con espacios no da orden de lectura.
func draftBody(path string) (bool, string, error) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return false, "", nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, "", stopMsg("could not read the walkthrough draft " + path)
	}
	body := normalize(raw)
	if strings.TrimLeft(body, " \t\n\v\f\r") == "" {
		return false, "", nil
	}
	return true, body, nil
}

func positiveDigits(s string) (int, bool) {
	if s == "" || len(s) > 9 || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, _ := strconv.Atoi(s)
	return n, true
}

// walkState es lo que load_walk_review_meta deja cargado.
type walkState struct {
	d                 *draft
	draftSrc, content string
	paths             []string
	key, annotated    map[string]bool
	stepRaw, countRaw string
	step              int
}

func (r *review) loadWalk() (*walkState, error) {
	w := &walkState{draftSrc: r.key("reviewdraft")}
	if w.draftSrc == "" {
		w.draftSrc = r.src
	}
	d, err := r.loadDraft(w.draftSrc)
	if err != nil {
		return nil, err
	}
	w.d = d
	// walk_read: el borrador en vigor primero, el sidecar de la punta después.
	w.content = d.body
	if !d.inForce {
		out, code, err := git("show", r.tip+":.review/walkthrough.md")
		if err != nil {
			return nil, stopMsg("could not read the walkthrough")
		}
		if code == 0 {
			w.content = normalize(out)
		}
	}
	rng, _ := rangePaths(r.head, r.tip)
	w.key, w.annotated = entryFlags(w.content)
	if r.key("reviewwalkkeys") == "1" {
		for _, s := range walkSequence(w.content, rng) {
			if w.key[s] {
				w.paths = append(w.paths, s)
			}
		}
	} else {
		w.paths = walkReadingOrder(w.content, rng)
	}
	w.stepRaw, w.countRaw = r.key("reviewwalkstep"), r.key("reviewwalkcount")
	corrupt := func(key, value string) error {
		return addErr(1, "corrupt review metadata: %s is '%s', not a positive integer. Discard the review with 'git review abort'.", key, value)
	}
	count, ok := positiveDigits(w.countRaw)
	if !ok || count < 1 {
		return nil, corrupt("reviewwalkcount", w.countRaw)
	}
	step, ok := positiveDigits(w.stepRaw)
	if !ok {
		return nil, corrupt("reviewwalkstep", w.stepRaw)
	}
	if total := len(w.paths); step > total && total > 0 && d.inForce && r.atWalkBase() {
		// The reviewer shortened their own draft. Only the reading position went
		// stale, and it is not worth losing the review over.
		fmt.Fprintf(os.Stderr, "note: your walkthrough draft for %s now has %d %s in this review's range; the cursor was at %d and moved to %d.\n",
			w.draftSrc, total, entryNoun(total), step, total)
		w.stepRaw = strconv.Itoa(total)
		w.countRaw = w.stepRaw
		for _, key := range []string{"reviewwalkstep", "reviewwalkcount"} {
			// Best effort: the next command tries again.
			_, _, _ = git("config", "branch."+r.cur+"."+key, w.stepRaw)
		}
		if cfg, err := loadConfig(); err == nil {
			r.cfg = cfg
		}
		step = total
	}
	if step < 1 || step > len(w.paths) {
		return nil, r.walkRangeError(w, step, count)
	}
	w.step = step
	return w, nil
}

// atWalkBase: a walk review keeps HEAD at the lower bound all its life, so a
// shorter sequence with HEAD still there was not caused by a commit.
func (r *review) atWalkBase() bool {
	base := r.key("reviewwalkbase")
	return base != "" && base == r.head
}

// walkRangeError explains a cursor outside the reading order: the draft is
// gone, HEAD moved, or the draft has no entries here.
func (r *review) walkRangeError(w *walkState, step, count int) error {
	total, drafted := len(w.paths), w.d.inForce || r.key("reviewwalkfromdraft") == "1"
	if !w.d.inForce && (drafted || total == 0 && w.content == "") {
		what, flags := "the file no longer exists", ""
		if isRegular(w.d.reportPath) {
			what, flags = "the file is now empty", "--force "
		}
		return addErr(1, "the walkthrough this review was reading is gone — it was %s's draft, and %s. Write it again with 'git review walkthrough draft %s%s', or discard the review with 'git review abort'.",
			w.draftSrc, what, flags, w.draftSrc)
	}
	if step >= 1 && total < count && !r.atWalkBase() {
		return addErr(3, "HEAD has moved off this review's base — the walkthrough cursor is at entry %d but only %d of %d %s remain in range. Walk mode keeps the whole-PR diff staged with HEAD at the base; you now have commit(s) on top (did you run git commit?). Undo them with 'git reset --soft' to restage the diff, or 'git review abort' to discard the review, then retry.",
			step, total, count, entryNoun(count))
	}
	if drafted && total == 0 {
		return addErr(1, "your walkthrough draft for %s has no entries in this review's range; the cursor is at entry %d. Number the entries and run 'git review walkthrough draft --build %s', or discard the review with 'git review abort'.",
			w.draftSrc, step, w.draftSrc)
	}
	return addErr(1, "review entry %d out of range (1..%d) — corrupt metadata? Discard the review with 'git review abort'.", step, total)
}

// emitWalk es el bloque walk de review_status_porcelain. Con why=true (la
// respuesta de next/prev) agrega la explicación de la entrada actual.
func (r *review) emitWalk(p *porcelain, w *walkState, why bool) error {
	r.walkDraft = w.d
	current := w.paths[w.step-1]
	p.row("state", r.cur, r.src, r.tip, "walk", "applied", w.stepRaw, strconv.Itoa(len(w.paths)), w.countRaw, current, flag(w.key[current]))
	for i, path := range w.paths {
		p.row("entry", strconv.Itoa(i+1), path, flag(w.key[path]), flag(w.annotated[path]))
	}
	if why {
		lines := whyLines(w.content, current)
		if len(lines) == 0 {
			p.row("why", "absent", "0")
		} else {
			p.row("why", "present", strconv.Itoa(len(lines)))
			for i, l := range lines {
				p.row("why-line", strconv.Itoa(i+1), escapeWhy(l))
			}
		}
	}
	// El registro draft lleva la ruta absoluta (walk_gitdir_abs_init).
	if w.d.inForce {
		var err error
		if w.d.reportPath, err = draftFile(r.storeDir()+"/review-walkthrough", w.draftSrc); err != nil {
			return err
		}
	}
	return nil
}

// whyLines es el modo why del escáner: el cuerpo de cada entrada (numerada o
// "?.") cuya ruta es want, sin las líneas "> key" ni "> at: ", y sin líneas
// en blanco (sólo espacios o tabs) al principio ni al final.
func whyLines(content, want string) []string {
	var why []string
	body := false
	for _, l := range docLines(content) {
		if strings.HasPrefix(l, "## ") {
			line := l[3:]
			if m := numberedHeader.FindString(line); m != "" {
				line = line[len(m):]
			} else if rest, ok := strings.CutPrefix(line, "?. "); ok {
				line = rest
			} else {
				body = false
				continue
			}
			body = trimTrailingBlank(line) == want
			continue
		}
		if body && !strings.HasPrefix(l, "> at: ") && !keyMarker.MatchString(l) {
			why = append(why, l)
		}
	}
	blank := func(s string) bool { return strings.Trim(s, " \t") == "" }
	start, end := 0, len(why)
	for start < end && blank(why[start]) {
		start++
	}
	for end > start && blank(why[end-1]) {
		end--
	}
	return why[start:end]
}

func escapeWhy(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\r", `\r`).Replace(s)
}
