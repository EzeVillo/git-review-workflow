package main

// drafts.go: the walkthrough drafts in the clone, and how far along they are.

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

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

// readDraftInfo reads how far along a walkthrough is, and the range it covers.
func readDraftInfo(data []byte) draftInfo {
	pr := draftInfo{source: "unknown", rng: "unknown"}
	if len(data) == 0 {
		return pr
	}
	var inentry, numbered, prose, whyc, inblock, huopen, huseen, huph bool
	preamble := true
	closeEntry := func() {
		if inentry && numbered && prose && !whyc {
			pr.ann++
		}
		inentry = false
	}
	for _, line := range docLines(normalize(data)) {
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

// draftSources are the names that have a draft under root: first the ones kept
// as <name>.md, and then the ones whose name needed a folder in .names.
func draftSources(root string) ([]string, error) {
	var out []string
	walk := func(dir string, take func(name string)) error {
		err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
			if err != nil || path == dir {
				return err
			}
			if strings.HasPrefix(e.Name(), ".") && e.Name() != ".draft.md" {
				if e.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !e.IsDir() && isRegular(path) {
				take(filepath.ToSlash(strings.TrimPrefix(path[len(dir):], string(filepath.Separator))))
			}
			return nil
		})
		if err != nil && !os.IsNotExist(err) {
			return stopMsg("could not read the walkthrough drafts in " + dir)
		}
		return nil
	}
	names := filepath.FromSlash(root + "/.names")
	err := walk(filepath.FromSlash(root), func(name string) {
		src, ok := strings.CutSuffix(name, ".md")
		if ok && filepath.Base(name) != ".draft.md" && !isRegular(filepath.Join(names, src, ".draft.md")) {
			out = append(out, src)
		}
	})
	if err != nil {
		return nil, err
	}
	err = walk(names, func(name string) {
		if src, ok := strings.CutSuffix(name, "/.draft.md"); ok {
			out = append(out, src)
		}
	})
	return out, err
}

// emitDrafts writes the draft rows: every reading order of the reviewer.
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
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return stopMsg("could not read the walkthrough draft " + path)
		}
		pr := readDraftInfo(data)
		p.row("draft", src, path, strconv.Itoa(pr.ann), strconv.Itoa(pr.tot), pr.source, pr.rng, draftState(src, pr, marks))
		if pr.title != "" && pr.tip != "" {
			p.row("draft-title", src, pr.title)
		}
	}
	return nil
}
