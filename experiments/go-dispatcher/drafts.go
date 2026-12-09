package main

import (
	"bytes"
	"errors"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Borradores sueltos del revisor: emit_draft_records, el registro «draft»
// (y «draft-title») de cada orden de lectura de review-walkthrough/ que no
// está guardada. Lo usan config --porcelain y la respuesta de save. Un
// enlace en el árbol, un camino que no es un archivo regular o bytes que el
// awk del shell podría leer distinto (NUL, UTF-8 inválido) vuelven al shell.

// draftSources es walk_draft_list: primero los .md heredados (salvo los que
// ya tienen su .names/<src>/.draft.md) y después los de .names, cada pasada
// en el orden del glob del shell.
func draftSources(root string) ([]string, error) {
	st, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, unsupported{"borradores ilegibles"}
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return nil, unsupported{"borradores sueltos enlazados"}
	}
	if !st.IsDir() {
		return nil, nil
	}
	var out []string
	if err := draftWalk(root, "", root, false, &out); err != nil {
		return nil, err
	}
	if st, err := os.Lstat(root + "/.names"); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return nil, unsupported{"borradores sueltos enlazados"}
		}
		if st.IsDir() {
			if err := draftWalk(root+"/.names", "", root, true, &out); err != nil {
				return nil, err
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, unsupported{"borradores ilegibles"}
	}
	return out, nil
}

// draftWalk es _walk_draft_list_dir. names elige la pasada.
func draftWalk(dir, prefix, root string, names bool, out *[]string) error {
	if names {
		if ok, err := draftRegular(dir + "/.draft.md"); err != nil {
			return err
		} else if ok && prefix != "" {
			*out = append(*out, strings.TrimSuffix(prefix, "/"))
		}
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return unsupported{"borradores ilegibles"}
	}
	// El glob del shell salta los nombres con punto y ordena por bytes (C).
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := dir + "/" + name
		if e.Type()&os.ModeSymlink != 0 {
			return unsupported{"borradores sueltos enlazados"}
		}
		if e.IsDir() {
			if err := draftWalk(path, prefix+name+"/", root, names, out); err != nil {
				return err
			}
			continue
		}
		if names || !e.Type().IsRegular() || !strings.HasSuffix(name, ".md") {
			continue
		}
		src := prefix + strings.TrimSuffix(name, ".md")
		if ok, err := draftRegular(root + "/.names/" + src + "/.draft.md"); err != nil {
			return err
		} else if !ok {
			*out = append(*out, src)
		}
	}
	return nil
}

func draftRegular(path string) (bool, error) {
	st, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) || isNotDir(err) {
			return false, nil
		}
		return false, unsupported{"borradores ilegibles"}
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return false, unsupported{"borradores sueltos enlazados"}
	}
	return st.Mode().IsRegular(), nil
}

func isNotDir(err error) bool { return errors.Is(err, syscall.ENOTDIR) }

// awkFields es la separación por defecto de awk: espacios y tabs.
func awkFields(line string) []string {
	return strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' })
}

// draftInfo es lo que walk_draft_progress emite de un archivo.
type draftInfo struct {
	ann, tot       int
	source, rng    string
	tip, title     string
	cmpFrom, cmpTo string
}

var (
	draftNumbered = regexp.MustCompile(`^[0-9]+\. `)
	draftQuestion = regexp.MustCompile(`^\?\. `)
	draftKey      = regexp.MustCompile(`^>[ \t]*[Kk][Ee][Yy][ \t]*$`)
	draftHex      = regexp.MustCompile(`^[0-9a-f]+$`)
	draftBlank    = regexp.MustCompile(`[^ \t]`)
)

// readDraftInfo es una pasada del awk de walk_draft_progress. El awk
// compara "heads-up" con tolower, que en el locale C sólo baja ASCII.
func readDraftInfo(data []byte) draftInfo {
	pr := draftInfo{source: "unknown", rng: "unknown"}
	if len(data) == 0 {
		return pr
	}
	text := strings.TrimSuffix(string(data), "\n")
	lines := strings.Split(text, "\n")
	var inentry, numbered, prose, whyc, inblock, huopen, huseen, huph bool
	preamble := true
	closeEntry := func() {
		if inentry && numbered && prose && !whyc {
			pr.ann++
		}
		inentry = false
	}
	for i, line := range lines {
		if i == 0 {
			line = strings.TrimPrefix(line, "\xef\xbb\xbf")
		}
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "<!-- git-review-range:") {
			inblock = true
		}
		if inblock && strings.Contains(line, "-->") {
			inblock = false
		}
		fields := awkFields(line)
		f1, f2 := "", ""
		if len(fields) > 0 {
			f1 = fields[0]
		}
		if len(fields) > 1 {
			f2 = fields[1]
		}
		if inblock && f1 == "tip" && draftHex.MatchString(f2) && (len(f2) == 40 || len(f2) == 64) {
			pr.tip = f2
			continue
		}
		if inblock && f1 == "compare-from" {
			pr.cmpFrom = stripLead(line, "compare-from ")
			continue
		}
		if inblock && f1 == "compare-to" {
			pr.cmpTo = stripLead(line, "compare-to ")
			continue
		}
		if inblock {
			if flags, ok := afterLead(line, "Generated with: "); ok {
				switch {
				case strings.Contains(flags, "--compare"):
					pr.source = "compare"
				case strings.Contains(flags, "--offline"):
					pr.source = "offline"
				case strings.Contains(flags, "--local"):
					pr.source = "local"
				default:
					pr.source = "remote"
				}
				pr.rng = "full"
				if strings.Contains(flags, "--delta") {
					pr.rng = "delta"
				}
				continue
			}
		}
		if strings.HasPrefix(line, "## ") {
			closeEntry()
			head := strings.TrimRight(line[3:], " \t")
			switch {
			case draftNumbered.MatchString(head):
				pr.tot++
				inentry, numbered, prose, whyc, preamble, huopen = true, true, false, false, false, false
			case draftQuestion.MatchString(head):
				pr.tot++
				inentry, numbered, prose, whyc, preamble, huopen = true, false, false, false, false, false
			default:
				huopen = preamble && asciiLower(head) == "heads-up"
			}
			continue
		}
		if preamble && strings.HasPrefix(line, "<!-- heads-up") {
			huph = true
		}
		if huopen && draftBlank.MatchString(line) {
			huseen = true
		}
		if inentry {
			if strings.HasPrefix(line, "<!-- why") {
				whyc = true
				continue
			}
			if draftKey.MatchString(line) || strings.HasPrefix(line, "> at: ") {
				continue
			}
			if draftBlank.MatchString(line) {
				prose = true
			}
		}
	}
	closeEntry()
	if huseen || huph {
		pr.tot++
		if !huph {
			pr.ann++
		}
	}
	if pr.source == "compare" && pr.cmpFrom != "" && pr.cmpTo != "" {
		title := compareLabel(pr.cmpFrom) + " → " + compareLabel(pr.cmpTo)
		title = strings.ReplaceAll(title, "%2D%2D%3E", "-->")
		pr.title = strings.ReplaceAll(title, "%25", "%")
	}
	return pr
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// stripLead es sub(/^[ \t]*<lead>/, "", line): sin coincidencia, la línea
// queda entera.
func stripLead(line, lead string) string {
	if rest, ok := afterLead(line, lead); ok {
		return rest
	}
	return line
}

func afterLead(line, lead string) (string, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(trimmed, lead) {
		return trimmed[len(lead):], true
	}
	return "", false
}

func compareLabel(sel string) string {
	if rest, ok := strings.CutPrefix(sel, "fetch:"); ok {
		return strings.Replace(rest, ":", "/", 1) + " (fetched)"
	}
	return sel
}

// draftState es walk_draft_state: reviewed sólo si el orden está completo y
// una review terminada del mismo sabor cubrió la punta para la que se generó.
func draftState(src string, pr draftInfo, marks map[string]bool) string {
	if pr.tip == "" || pr.tot <= 0 || pr.ann < pr.tot {
		return "fresh"
	}
	key := ""
	switch pr.source {
	case "remote":
		key = "reviewworkflow." + src + ".reviewed"
	case "local", "offline":
		key = "reviewworkflowlocal." + src + ".reviewed"
	default:
		return "fresh"
	}
	if marks[key+" "+pr.tip] {
		return "reviewed"
	}
	return "fresh"
}

// emitDrafts escribe los registros de emit_draft_records.
func emitDrafts(p *porcelain, absGit string, marks map[string]bool) error {
	root := absGit + "/review-walkthrough"
	srcs, err := draftSources(root)
	if err != nil {
		return err
	}
	for _, src := range srcs {
		path, err := draftFile(root, src)
		if err != nil {
			return err
		}
		if ok, err := draftRegular(path); err != nil {
			return err
		} else if !ok {
			return unsupported{"borrador sin archivo regular"}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return unsupported{"borrador ilegible"}
		}
		// Bytes que el awk podría leer distinto según el locale: al shell.
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return unsupported{"borrador con bytes no cubiertos"}
		}
		pr := readDraftInfo(data)
		// walk_each_draft lee la línea del awk con IFS=<tab>: el tab es espacio
		// para read, así que un tip vacío colapsa y el título cae en la
		// variable del tip. Sólo pasa en un compare, cuyo estado es fresh
		// igual; la fila draft-title no sale.
		if strings.Contains(pr.title, "\t") {
			return unsupported{"título de borrador con tabs"}
		}
		if pr.tip == "" {
			pr.title = ""
		}
		p.row("draft", src, path, strconv.Itoa(pr.ann), strconv.Itoa(pr.tot), pr.source, pr.rng, draftState(src, pr, marks))
		if pr.title != "" {
			p.row("draft-title", src, pr.title)
		}
	}
	return nil
}
