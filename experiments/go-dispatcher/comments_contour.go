package main

// comments_contour.go: las operaciones de comments_contours que devuelven
// filas o reescriben el documento conservando sus bytes (entries, delete,
// renumber y recontext). Las demás (status, marker, count y el escaneo de
// add) están en comments.go y comments_add.go.

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// contourLine es una línea del documento vista por comments_contours: raw es
// la original, line la de walk_normalize. html es el estado antes de leerla.
type contourLine struct {
	nr                 int
	raw, line          string
	count              int
	entry, fence, html bool
}

// contourEach es el recorrido común de comments_contours. Devuelve lo que el
// documento deja abierto.
func contourEach(raw []byte, visit func(contourLine)) (infence, html bool) {
	lines := commentLines(raw)
	raws := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	var openChar byte
	openLen, count := 0, 0
	for i, line := range lines {
		l := contourLine{nr: i + 1, raw: raws[i], line: line, count: count, html: html}
		s := line
		for sp := 0; sp < 3 && strings.HasPrefix(s, " "); sp++ {
			s = s[1:]
		}
		f := fenceOf(s)
		if infence {
			if f.ok && f.char == openChar && f.length >= openLen && onlySpace(f.rest) {
				infence = false
			}
			l.fence = true
			visit(l)
			continue
		}
		if !html && f.ok && (f.char != '`' || !strings.Contains(f.rest, "`")) {
			infence, openChar, openLen = true, f.char, f.length
			l.fence = true
			visit(l)
			continue
		}
		if !html && statusHeading.MatchString(line) {
			count++
			l.entry, l.count = true, count
		}
		for len(s) > 0 {
			mark := "<!--"
			if html {
				mark = "-->"
			}
			p := strings.Index(s, mark)
			if p < 0 {
				break
			}
			s, html = s[p+len(mark):], !html
		}
		visit(l)
	}
	return infence, html
}

// contourScanRaw: cuántas entradas tiene y qué deja abierto.
func contourScanRaw(raw []byte) (count int, infence, html bool) {
	infence, html = contourEach(raw, func(l contourLine) { count = l.count })
	return count, infence, html
}

// rawJoin escribe líneas originales con el salto final del documento.
type rawJoin struct {
	b       strings.Builder
	total   int
	finalLF bool
}

func newRawJoin(raw []byte) *rawJoin {
	return &rawJoin{total: awkLines(raw), finalLF: len(raw) > 0 && raw[len(raw)-1] == '\n'}
}

func (j *rawJoin) line(nr int, s string) {
	j.b.WriteString(s)
	if nr < j.total || j.finalLF {
		j.b.WriteByte('\n')
	}
}

// contourDelete es la operación delete: sin la entrada ordinal. Un BOM es del
// documento aunque su primera línea sea esa entrada.
func contourDelete(raw []byte, ordinal int) []byte {
	j := newRawJoin(raw)
	contourEach(raw, func(l contourLine) {
		if l.count != ordinal {
			j.line(l.nr, l.raw)
		} else if l.nr == 1 && l.entry {
			j.b.WriteString(l.raw[:strings.Index(l.raw, "## ")])
		}
	})
	return []byte(j.b.String())
}

// contourRenumber es la operación renumber: cada entrada con su orden físico.
// ok=false si queda un HTML abierto.
func contourRenumber(raw []byte) (data []byte, ok bool) {
	j := newRawJoin(raw)
	_, html := contourEach(raw, func(l contourLine) {
		s := l.raw
		if l.entry {
			start := strings.Index(s, "## ") + 3
			end := start
			for end < len(s) && s[end] >= '0' && s[end] <= '9' {
				end++
			}
			s = s[:start] + strconv.Itoa(l.count) + s[end:]
		}
		j.line(l.nr, s)
	})
	return []byte(j.b.String()), !html
}

// contourRecontext es la operación recontext: cambia sólo la línea context
// del preámbulo. Quien llama ya validó el marcador con contourMarker.
func contourRecontext(raw []byte, context string) []byte {
	open, at := false, 0
	contourEach(raw, func(l contourLine) {
		if l.fence || l.count > 0 {
			return
		}
		if !l.html && l.line == "<!-- git-review-comments v1" {
			open = true
		} else if open && strings.HasPrefix(l.line, "context ") {
			at = l.nr
		}
		if l.line == "-->" {
			open = false
		}
	})
	j := newRawJoin(raw)
	contourEach(raw, func(l contourLine) {
		s := l.raw
		if l.nr == at {
			s = "context " + context
			if strings.HasSuffix(l.raw, "\r") {
				s += "\r"
			}
		}
		j.line(l.nr, s)
	})
	return []byte(j.b.String())
}

// contourEntries es la operación entries. ok=false si queda un HTML abierto.
func contourEntries(raw []byte) (rows string, ok bool) {
	var p porcelain
	metadata, allowed, bad := false, false, false
	heading := 0
	values, keys := map[string]string{}, map[string]bool{}
	body := strings.NewReplacer("%", "%25", "\t", "%09", "\r", "%0D")
	_, html := contourEach(raw, func(l contourLine) {
		n := strconv.Itoa(l.count)
		suppress := false
		if l.entry {
			heading, allowed = l.nr, true
			number, _, _ := strings.Cut(strings.TrimPrefix(l.line, "## "), ".")
			title := l.line[len(statusHeading.FindString(l.line)):]
			p.row("comment-entry", n, number, strconv.Itoa(l.nr), title)
		}
		switch {
		case l.fence:
		case !l.html && allowed && (l.nr == heading+1 || l.nr == heading+2) && strings.HasPrefix(l.line, "<!-- git-review-comment "):
			suppress, metadata = true, true
			bad = bad || l.line != "<!-- git-review-comment v1"
		case metadata && l.line == "-->":
			suppress = true
			entryMeta(&p, n, values, keys, bad)
			values, keys = map[string]string{}, map[string]bool{}
			metadata, bad = false, false
		case metadata:
			suppress = true
			if i := strings.IndexByte(l.line, ' '); i < 1 {
				bad = true
			} else {
				key := l.line[:i]
				bad = bad || keys[key]
				keys[key], values[key] = true, l.line[i+1:]
			}
		case l.nr == heading+1 && !onlySpace(l.line):
			allowed = false
		}
		if l.count > 0 && !l.entry && !suppress {
			p.row("comment-body", n, body.Replace(l.line))
		}
	})
	return p.String(), !html
}

// entryMeta es flushmeta del awk para entries.
func entryMeta(p *porcelain, n string, v map[string]string, keys map[string]bool, bad bool) {
	if flushMeta(v, keys) || bad {
		p.row("comment-diagnostic", n, "metadata", metaDiag)
		return
	}
	if v["side"] != "" {
		kind := "file"
		if v["start"] != "" {
			kind = "selection"
		}
		p.row("comment-scope", n, kind, v["side"])
	} else {
		p.row("comment-scope", n, "general", "")
	}
	if v["base"] != "" {
		p.row("comment-version", n, v["base"], v["head"])
	}
	for _, side := range []string{"base", "head"} {
		if path := v[side+"-path"]; path != "" {
			p.row("comment-path", n, side, path)
		}
	}
	if v["start"] != "" && v["end"] != "" {
		p.row("comment-location", n, v["side"], v["start"], v["end"])
	}
	if keys["start-column"] {
		p.row("comment-columns", n, v["side"], v["start-column"], v["end-column"])
	}
	if v["unversioned"] == "1" {
		p.row("comment-unversioned", n)
	}
}

// entryVersions son los base y head de las entradas de esos documentos, sin
// repetir, como los junta compare_keep_comment_revisions.
func entryVersions(paths []string) ([]string, error) {
	seen := map[string]bool{}
	var oids []string
	for _, path := range paths {
		if !isRegular(path) {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		rows, ok := contourEntries(raw)
		if !ok {
			return nil, errors.New(unbounded)
		}
		for _, row := range strings.Split(rows, "\n") {
			f := strings.Split(row, "\t")
			if f[0] != "comment-version" {
				continue
			}
			for _, oid := range f[2:] {
				if !seen[oid] {
					seen[oid] = true
					oids = append(oids, oid)
				}
			}
		}
	}
	return oids, nil
}
