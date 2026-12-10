package main

// wcompare.go: `git review walkthrough draft --compare`.
//
// El borrador independiente de una comparación de dos revisiones exactas
// (compare_resolve, con o sin --prepared=<token>) o de un borrador de
// comparación ya escrito (compare_load_draft), también el que la review de
// compare activa nombra. No hay fetch: los selectores se resuelven en el
// repo. El esqueleto, la actualización y --build son los de draft, con el
// bloque compare-* en el encabezado y la ref del borrador de compare.

import (
	"bytes"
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
	kind, code, err := gitOut("cat-file", "-t", p.lower)
	if err != nil {
		return unsupported{"tipo del límite"}
	}
	if code != 0 || kind == "" {
		kind = "unknown"
	}
	p.lowerKind = kind
	return nil
}

func (p *draftPlan) compareID() string {
	return "compare/" + blobID(p.format, []byte(p.aSel+"\n"+p.bSel+"\n"))
}

// compareResolve es compare_resolve: los dos selectores exactos o el par
// del manifiesto pendiente de --prepared.
func (p *draftPlan) compareResolve(a, b string) error {
	if strings.ContainsAny(a+b, "\n\r\t") {
		return draftStop("comparison revisions cannot contain tabs or newlines")
	}
	p.aSel, p.bSel = a, b
	id := p.compareID()
	if tok := p.a.comparePrepared; tok != "" {
		if !hexObject(tok, 40) && !hexObject(tok, 64) {
			return draftStop("invalid prepared comparison")
		}
		ref := "refs/worktree/review-compare/pending/" + tok
		pack, code, err := gitOut("show-ref", "--hash", "--verify", ref)
		if err != nil {
			return unsupported{"show-ref de la comparación"}
		}
		if code != 0 || pack == "" {
			return draftStop("prepared comparison is unavailable")
		}
		manifest, code, err := gitOut("--no-replace-objects", "log", "-1", "--format=%s %P%n%b", pack, "--")
		if err != nil {
			return unsupported{"log de la comparación"}
		}
		if code != 0 {
			return draftStop("prepared comparison is unavailable")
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
			return draftStop("prepared comparison has no revision pair")
		}
		if (acommit+bcommit != "" && !hexDigits(acommit+bcommit)) || len(acommit) != len(pack) || len(bcommit) != len(pack) {
			return draftStop("prepared comparison has an invalid revision pair")
		}
		if rng != id+" "+acommit+" "+bcommit {
			return draftStop("prepared comparison does not match the selected revisions")
		}
		if got := strings.Join(ancestry, "\n"); got != "" {
			current, err := ancestryID(p.format)
			if err != nil {
				return err
			}
			if got != current {
				return draftStop("comparison ancestry has changed; prepare the comparison again")
			}
		}
		p.acommit, p.bcommit = acommit, bcommit
		p.compareRef, p.comparePack = ref, pack
	} else {
		for _, sel := range []string{a, b} {
			oid, err := commitOID(sel)
			if err != nil {
				return err
			}
			if oid == "" {
				return draftStop("unknown commit: " + sel)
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
		return draftStop(a + " and " + b + " are the same commit; nothing to compare")
	}
	return nil
}

// commitOID es review_commit_oid: el selector entero y después ^{commit}.
// "" si no resuelve. Un aviso de git en stderr (un nombre ambiguo) vuelve al
// shell, que lo deja pasar a la terminal.
func commitOID(sel string) (string, error) {
	if sel == "" || strings.HasPrefix(sel, "-") {
		return "", nil
	}
	oid, code, stderr, err := gitTrim("rev-parse", "--verify", "--quiet", sel)
	if err != nil {
		return "", unsupported{"rev-parse del selector"}
	}
	if len(stderr) > 0 {
		return "", unsupported{"aviso de git al resolver " + sel}
	}
	if code != 0 || oid == "" {
		return "", nil
	}
	peeled, code, stderr, err := gitTrim("rev-parse", "--verify", "--quiet", oid+"^{commit}")
	if err != nil || len(stderr) > 0 {
		return "", unsupported{"rev-parse del selector"}
	}
	if code != 0 {
		return "", nil
	}
	return peeled, nil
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
		return draftStop("not a comparison draft: " + id)
	}
	_, code, err := git("check-ref-format", "refs/heads/"+id)
	if err != nil {
		return unsupported{"check-ref-format"}
	}
	if code != 0 {
		return draftStop("invalid comparison draft: " + id)
	}
	path, err := draftFile(p.gitdir+"/review-walkthrough", id)
	if err != nil {
		return err
	}
	if !isRegular(path) {
		return draftStop("no comparison draft: " + id)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return unsupported{"borrador de compare ilegible"}
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return unsupported{"borrador de compare con NUL"}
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
		f := blankFields(line)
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
			rest := strings.TrimLeft(line, " \t")
			v, ok := strings.CutPrefix(rest, f[0]+" ")
			if !ok {
				return unsupported{"contexto de compare con otra forma"}
			}
			fields = append(fields, v)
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
		return draftStop("comparison draft has no revision context: " + id)
	}
	expected := blobID(p.format, []byte(p.aSel+"\n"+p.bSel+"\n"))
	if id != "compare/"+expected {
		return draftStop("comparison draft has a mismatched revision context: " + id)
	}
	for _, oid := range []string{p.acommit, p.bcommit} {
		if !hexDigits(oid) || len(oid) != len(expected) {
			return draftStop("invalid comparison draft endpoint: " + id)
		}
		ok, err := commitExists(oid)
		if err != nil {
			return unsupported{"cat-file del extremo"}
		}
		if !ok {
			return draftStop("comparison draft endpoint is unavailable: " + oid)
		}
	}
	if p.acommit == p.bcommit {
		return draftStop("comparison draft endpoints are identical")
	}
	ref := "refs/worktree/review-compare/draft/" + strings.TrimPrefix(id, "compare/")
	pack, err := draftRefOID(ref)
	if err != nil {
		return unsupported{"ref del borrador de compare"}
	}
	if pack != "" {
		p.compareRef, p.comparePack = ref, pack
	}
	return nil
}

// blankFields parte una línea como el FS por defecto de awk: espacios y tabs.
func blankFields(line string) []string {
	return strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' })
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
		full, _, stderr, err := gitTrim("rev-parse", "--symbolic-full-name", p.bSel)
		if err != nil {
			return unsupported{"rev-parse --symbolic-full-name"}
		}
		_ = stderr // el shell lo descarta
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

// keepCompareDraft es compare_keep_draft: la ref del borrador de compare
// queda en el manifiesto preparado o se borra.
func (p *draftPlan) keepCompareDraft() error {
	ref := "refs/worktree/review-compare/draft/" + strings.TrimPrefix(p.branch, "compare/")
	if p.compareRef == "" {
		oid, err := draftRefOID(ref)
		if err != nil {
			return err
		}
		if oid == "" {
			return nil
		}
		_, err = gitW(nil, "update-ref", "-d", ref)
		return err
	}
	_, err := gitW(nil, "update-ref", ref, p.comparePack)
	return err
}

func encodeSelector(s string) string {
	s = strings.ReplaceAll(s, "%", "%25")
	return strings.ReplaceAll(s, "-->", "%2D%2D%3E")
}

func decodeSelector(s string) string {
	s = strings.ReplaceAll(s, "%2D%2D%3E", "-->")
	return strings.ReplaceAll(s, "%25", "%")
}
