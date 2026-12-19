package main

// prepared.go: el rango anclado de `walkthrough draft`.
//
// Dos caminos del shell leen un manifiesto de rango con start_read_range en
// modo draft: `--start-prepared=<token>` (la ref pendiente de un
// `start --prepare`) y `draft --build` fuera de la review cuando el borrador
// ya pinó su rango (start_find_draft_ref). Los rechazos salen con el texto
// del shell; un manifiesto con historia que Go no recalcula (shallow, grafts,
// reemplazos) vuelve al shell antes de escribir.

import (
	"strings"
)

// findDraftRef es start_find_draft_ref: la clave plana y, si no está, la ref
// heredada con el nombre de la rama. "" si no hay ninguna.
func findDraftRef(format, branch string) (string, error) {
	key, legacy := draftRefNames(format, branch)
	for _, ref := range []string{key, legacy} {
		_, code, err := git("show-ref", "--verify", "--quiet", ref)
		if err != nil {
			return "", stopMsg("could not read the prepared draft")
		}
		if code == 0 {
			return ref, nil
		}
	}
	return "", nil
}

// readRange es start_read_range "$ref" remote branch base ” mode draft.
func (p *draftPlan) readRange(ref string, pending bool) error {
	pack, code, err := gitOut("show-ref", "--hash", "--verify", ref)
	if err != nil {
		return stopMsg("could not read the prepared ranges")
	}
	if code != 0 || pack == "" {
		return draftStop("prepared review is unavailable")
	}
	body, code, err := gitOut("--no-replace-objects", "log", "-1", "--encoding=none", "--format=%B", pack, "--")
	if err != nil || code != 0 {
		// El shell no lo silencia: git escribe su error en stderr.
		return stopMsg("could not list the commits of the range")
	}
	first := body
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	f := readVars(first, 8)
	received, label, tip, base, previous, from, draftID, ancestry := f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7]
	selector := p.base
	const marker = "\n\nbase="
	if i := strings.Index(body, marker); i >= 0 && strings.HasSuffix(body, ".") && len(body) > i+len(marker) {
		selector = strings.TrimSuffix(body[i+len(marker):], ".")
	}
	expected := rangeIdentity(p.format, p.remote, p.branch, selector, "", p.mode)
	if received != expected && draftID != expected {
		return draftStop("prepared review does not match the selected branch and range")
	}
	if pending {
		current, err := ancestryID(p.format)
		if err != nil {
			return err
		}
		if ancestry != current {
			return draftStop("review ancestry has changed; prepare the review again")
		}
	}
	if label != "local" && label != "remote" {
		return draftStop("invalid prepared review base")
	}
	base, previous, from = undash(base), undash(previous), undash(from)
	for _, c := range []string{tip, orElse(base, tip), orElse(from, tip)} {
		if !hexDigits(c) || len(c) != len(pack) {
			return draftStop("invalid prepared review commit")
		}
	}
	p.anchored = true
	p.pack = pack
	p.srcref = tip
	p.base = selector
	p.cutoff = from
	p.baseref = base
	p.basePinned = true
	p.rsPrevious = previous
	return nil
}

func hexDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// readVars es `read -r v1 … vn` con el IFS por defecto: un campo por
// variable y el resto de la línea, sin los blancos de los bordes, en la
// última.
func readVars(line string, n int) []string {
	out := make([]string, n)
	isBlank := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }
	i := 0
	for k := 0; k < n; k++ {
		for i < len(line) && isBlank(line[i]) {
			i++
		}
		if k == n-1 {
			out[k] = strings.TrimRight(line[i:], " \t\n")
			break
		}
		j := i
		for j < len(line) && !isBlank(line[j]) {
			j++
		}
		out[k] = line[i:j]
		i = j
	}
	return out
}

// resolveLowerBound es resolve_lower_bound: si la base entró al PR por un
// merge que el inicio no contiene, el límite es el árbol de merge-tree. Si
// no se puede plegar, el shell avisa en stderr: vuelve al shell.
func resolveLowerBound(start, baseref, tip string) (string, error) {
	if baseref == "" {
		return start, nil
	}
	mb, code, err := gitOut("merge-base", baseref, tip)
	if err != nil {
		return "", stopMsg("could not compute the merge-base")
	}
	if code != 0 || mb == "" || mb == tip {
		return start, nil
	}
	_, code, err = git("merge-base", "--is-ancestor", mb, start)
	if err != nil {
		return "", stopMsg("could not compare the review range")
	}
	if code == 0 {
		return start, nil
	}
	tree, code, err := gitOut("merge-tree", "--write-tree", start, mb)
	if err != nil || code != 0 || !hexObject(tree, len(tip)) {
		return "", stopMsg("could not resolve the base of the prepared review")
	}
	return tree, nil
}
