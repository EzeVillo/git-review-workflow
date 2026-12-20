package main

// wcompare.go: the walkthrough draft of a comparison between two revisions. It
// is named after both of them, and keeps their commits in its header.

import (
	"os"
	"strings"
)

// compareRange arma el rango de la comparación y deja el plan como el verbo
// en shell: branch es el id del borrador, tip y lower los extremos.
func (p *draftPlan) compareRange() error {
	p.compare = true
	if p.a.compare {
		p.branch = p.a.branch
	}
	if p.a.target != "" {
		if err := p.compareResolve(p.branch, p.a.target); err != nil {
			return err
		}
	} else if err := p.compareLoadDraft(p.branch); err != nil {
		return err
	}
	if err := p.compareUseDraft(); err != nil {
		return err
	}
	p.branch = p.compareID()
	p.tip, p.lower, p.prLower = p.bcommit, p.acommit, p.acommit
	p.base = p.aSel
	p.srclabel, p.tiplabel = p.bcommit, p.bcommit
	p.draftflags, p.genflags = " --compare", "--compare"
	return nil
}

func (p *draftPlan) compareID() string {
	return "compare/" + blobID(p.format, []byte(p.aSel+"\n"+p.bSel+"\n"))
}

// compareResolve es compare_resolve: los dos selectores exactos o el par
// del manifiesto pendiente de --prepared.
func (p *draftPlan) compareResolve(a, b string) error {
	if strings.ContainsAny(a+b, "\n\r\t") {
		return stopMsg("comparison revisions cannot contain tabs or newlines")
	}
	p.aSel, p.bSel = a, b
	id := p.compareID()
	if tok := p.a.comparePrepared; tok != "" {
		if !hexObject(tok, 40) && !hexObject(tok, 64) {
			return stopMsg("invalid prepared comparison")
		}
		ref := "refs/worktree/review-compare/pending/" + tok
		pack, code, err := gitOut("show-ref", "--hash", "--verify", ref)
		if err != nil {
			return err
		}
		if code != 0 || pack == "" {
			return stopMsg("prepared comparison is unavailable")
		}
		manifest, code, err := gitOut("--no-replace-objects", "log", "-1", "--format=%s %P%n%b", pack, "--")
		if err != nil {
			return err
		}
		if code != 0 {
			return stopMsg("prepared comparison is unavailable")
		}
		lines := strings.Split(manifest, "\n")
		rng := lines[0]
		var ancestry []string
		for _, line := range lines {
			if v, ok := strings.CutPrefix(line, "review-ancestry "); ok {
				ancestry = append(ancestry, v)
			}
		}
		parents := rng
		if i := strings.IndexByte(rng, ' '); i >= 0 {
			parents = rng[i+1:]
		}
		acommit, bcommit := parents, parents
		if i := strings.IndexByte(parents, ' '); i >= 0 {
			acommit, bcommit = parents[:i], parents[i+1:]
		}
		if acommit == parents {
			return stopMsg("prepared comparison has no revision pair")
		}
		if (acommit+bcommit != "" && !hexDigits(acommit+bcommit)) || len(acommit) != len(pack) || len(bcommit) != len(pack) {
			return stopMsg("prepared comparison has an invalid revision pair")
		}
		if rng != id+" "+acommit+" "+bcommit {
			return stopMsg("prepared comparison does not match the selected revisions")
		}
		if got := strings.Join(ancestry, "\n"); got != "" {
			current, err := ancestryID(p.format)
			if err != nil {
				return err
			}
			if got != current {
				return stopMsg("comparison ancestry has changed; prepare the comparison again")
			}
		}
		p.acommit, p.bcommit = acommit, bcommit
		p.comparePack = pack
	} else {
		for _, sel := range []string{a, b} {
			oid, err := commitOID(sel)
			if err != nil {
				return err
			}
			if oid == "" {
				return stopMsg("unknown commit: " + sel)
			}
			if sel == a {
				p.acommit = oid
			} else {
				p.bcommit = oid
			}
		}
		// a y b iguales: el segundo pisa; el par sigue siendo el mismo commit.
		if a == b {
			p.bcommit = p.acommit
		}
	}
	if p.acommit == p.bcommit {
		return stopMsg(a + " and " + b + " are the same commit; nothing to compare")
	}
	return nil
}

// commitOID is the commit that a revision names, or "".
func commitOID(sel string) (string, error) {
	if sel == "" || strings.HasPrefix(sel, "-") {
		return "", nil
	}
	oid, code, warning, err := gitTrim("rev-parse", "--verify", "--quiet", sel)
	if err != nil {
		return "", stopMsg("could not resolve " + sel)
	}
	// For example, a name that is both a branch and a tag.
	_, _ = os.Stderr.Write(warning)
	if code != 0 || oid == "" {
		return "", nil
	}
	// In two steps: "a:b" is a path in a commit, and "a:b^{commit}" another path.
	commit, code, err := gitOut("rev-parse", "--verify", "--quiet", oid+"^{commit}")
	if err != nil {
		return "", stopMsg("could not resolve " + sel)
	}
	if code != 0 {
		return "", nil
	}
	return commit, nil
}

// gitTrim es gitErr con stdout sin los saltos finales, como $(...).
func gitTrim(args ...string) (string, int, []byte, error) {
	out, errOut, code, err := gitErr(args...)
	return strings.TrimRight(string(out), "\n"), code, errOut, err
}

// compareLoadDraft es compare_load_draft: el contexto compare-* del bloque
// del borrador ya escrito.
func (p *draftPlan) compareLoadDraft(id string) error {
	if !strings.HasPrefix(id, "compare/") {
		return stopMsg("not a comparison draft: " + id)
	}
	if _, code, err := git("check-ref-format", "refs/heads/"+id); err != nil || code != 0 {
		return stopMsg("invalid comparison draft: " + id)
	}
	path, err := draftFile(p.gitdir+"/review-walkthrough", id)
	if err != nil {
		return err
	}
	if !isRegular(path) {
		return stopMsg("no comparison draft: " + id)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return stopMsg("could not read the comparison draft " + id)
	}
	var fields []string
	block := false
	for _, line := range docLines(normalize(raw)) {
		if strings.HasPrefix(line, "<!-- git-review-range:") {
			block = true
			continue
		}
		if !block {
			continue
		}
		if strings.Contains(line, "-->") {
			break
		}
		f := awkFields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "compare-base", "compare-target":
			v := ""
			if len(f) > 1 {
				v = f[1]
			}
			fields = append(fields, v)
		case "compare-from", "compare-to":
			fields = append(fields, stripLead(line, f[0]+" "))
		}
	}
	for len(fields) > 0 && fields[len(fields)-1] == "" {
		fields = fields[:len(fields)-1]
	}
	at := func(i int) string {
		if i < len(fields) {
			return fields[i]
		}
		return ""
	}
	p.acommit, p.bcommit = at(0), at(1)
	p.aSel, p.bSel = decodeSelector(at(2)), decodeSelector(at(3))
	if p.aSel == "" || p.bSel == "" {
		return stopMsg("comparison draft has no revision context: " + id)
	}
	expected := blobID(p.format, []byte(p.aSel+"\n"+p.bSel+"\n"))
	if id != "compare/"+expected {
		return stopMsg("comparison draft has a mismatched revision context: " + id)
	}
	for _, oid := range []string{p.acommit, p.bcommit} {
		if !hexDigits(oid) || len(oid) != len(expected) {
			return stopMsg("invalid comparison draft endpoint: " + id)
		}
		ok, err := commitExists(oid)
		if err != nil {
			return err
		}
		if !ok {
			return stopMsg("comparison draft endpoint is unavailable: " + oid)
		}
	}
	if p.acommit == p.bcommit {
		return stopMsg("comparison draft endpoints are identical")
	}
	ref := "refs/worktree/review-compare/draft/" + strings.TrimPrefix(id, "compare/")
	pack, err := draftRefOID(ref)
	if err != nil {
		return err
	}
	if pack != "" {
		p.comparePack = pack
	}
	return nil
}

// compareUseDraft es compare_use_draft más la semilla del verbo: si el
// borrador de la comparación no existe, el de la rama de b se copia.
func (p *draftPlan) compareUseDraft() error {
	id := p.compareID()
	base := p.gitdir + "/review-walkthrough"
	path, err := draftFile(base, id)
	if err != nil {
		return err
	}
	if isRegular(path) {
		return nil
	}
	src := ""
	if rest, ok := strings.CutPrefix(p.bSel, "fetch:"); ok {
		src = rest
		if i := strings.IndexByte(rest, ':'); i >= 0 {
			src = rest[i+1:]
		}
	} else {
		full, _, err := gitOut("rev-parse", "--symbolic-full-name", p.bSel)
		if err != nil {
			return err
		}
		if name, ok := strings.CutPrefix(full, "refs/heads/"); ok {
			src = name
		} else if name, ok := strings.CutPrefix(full, "refs/remotes/"); ok {
			if i := strings.IndexByte(name, '/'); i >= 0 {
				name = name[i+1:]
			}
			src = name
		}
	}
	if p.a.force || src == "" || src == id {
		return nil
	}
	seed, err := draftFile(base, src)
	if err != nil {
		return err
	}
	if isRegular(seed) {
		p.seed = seed
	}
	return nil
}

func encodeSelector(s string) string {
	s = strings.ReplaceAll(s, "%", "%25")
	return strings.ReplaceAll(s, "-->", "%2D%2D%3E")
}

func decodeSelector(s string) string {
	s = strings.ReplaceAll(s, "%2D%2D%3E", "-->")
	return strings.ReplaceAll(s, "%25", "%")
}
