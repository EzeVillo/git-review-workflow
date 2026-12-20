package main

// comments_contour.go: listing the entries of a document, and rewriting it
// without changing any other byte.

import (
	"strconv"
	"strings"
)

// contourLine is a line as it is in the file (raw) and as it is read (line). html
// is the state before it.
type contourLine struct {
	nr                 int
	raw, line          string
	count              int
	entry, fence, html bool
}

// contourEach returns what the document leaves open.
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

func contourScanRaw(raw []byte) (count int, infence, html bool) {
	infence, html = contourEach(raw, func(l contourLine) { count = l.count })
	return count, infence, html
}

// rawJoin writes lines back with the final newline of the document.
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

// contourDelete leaves out one entry. A BOM belongs to the document, even when
// that entry is its first line.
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

// contourRenumber numbers the entries in their physical order.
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

// contourRecontext changes only the context line, in a preamble that contourMarker
// accepted.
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

// contourEntries: not ok when an HTML comment was left open.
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
