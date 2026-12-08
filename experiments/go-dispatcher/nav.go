package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var stateToken = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// navResult: lo que next/prev escriben en stdout. moved dice si el cursor ya
// cambió en git: desde ahí un error no puede volver al shell, que lo movería
// otra vez.
type navResult struct {
	out   []byte
	moved bool
	// statSHA: commit cuyo diffstat va antes de out (step humano). Lo imprime
	// git con la salida heredada, así detecta la terminal como en el shell.
	statSHA string
}

// navigate es git review next|prev [--porcelain] en modo walk o step. expect
// es el token de --expect-state ("" si no vino). Cualquier caso fuera del
// camino feliz devuelve unsupported antes de escribir, y el verbo en shell
// da su propio diagnóstico.
func navigate(verb string, porcelainOut bool, expect string) (navResult, error) {
	r, err := openReview()
	if err != nil {
		return navResult{}, err
	}
	// review_navigation_init: el guard se compara antes que nada.
	if expect != "" {
		guard, err := r.guardToken()
		if err != nil {
			return navResult{}, err
		}
		if guard != expect {
			return navResult{}, unsupported{"guard distinto"}
		}
	}
	// require_not_finish_conflict y require_not_pending_finish.
	if r.key("reviewworkspacepending") != "" || r.key("reviewresume") == "conflict" ||
		r.key("reviewworkspacefinish") != "" || r.key("reviewundohead") != "" {
		return navResult{}, unsupported{"cierre pendiente"}
	}
	if r.mode == "step" {
		return navigateStep(r, verb, porcelainOut)
	}
	if r.mode != "walk" {
		return navResult{}, unsupported{"modo " + r.mode}
	}
	if r.format != "sha1" && r.format != "sha256" {
		return navResult{}, unsupported{"formato de objetos " + r.format}
	}
	w, err := r.loadWalk()
	if err != nil {
		return navResult{}, err
	}

	target, notice, human := w.step+1, "no more entries", "no more entries — run git review finish"
	canMove := w.step < len(w.paths)
	if verb == "prev" {
		target, notice, human = w.step-1, "already at the first entry", "already at the first entry"
		canMove = w.step > 1
	}

	var res navResult
	if canMove {
		cursorKey := "branch." + r.cur + ".reviewwalkstep"
		value := strconv.Itoa(target)
		if _, code, err := git("config", cursorKey, value); err != nil || code != 0 {
			return navResult{}, unsupported{"no se pudo escribir el cursor"}
		}
		res.moved = true
		if err := r.cfg.setCursor(cursorKey, value); err != nil {
			return res, err
		}
		w.step, w.stepRaw = target, value
	}

	if !porcelainOut {
		if canMove {
			res.out = []byte(showWalkEntry(w))
		} else {
			res.out = []byte(human + "\n")
		}
		return res, nil
	}
	var p porcelain
	if err := r.render(&p, w); err != nil {
		return res, err
	}
	if canMove {
		p.row("navigation", "moved")
	} else {
		p.row("navigation", "unchanged")
		p.row("notice", notice)
	}
	res.out = p.Bytes()
	return res, nil
}

// showWalkEntry es show_walk_entry para la entrada bajo el cursor.
func showWalkEntry(w *walkState) string {
	path := w.paths[w.step-1]
	mark, body := "  (uncovered)", "this file changes in the review and the walkthrough does not annotate it"
	if w.annotated[path] {
		mark = ""
		if w.key[path] {
			mark = "  (key)"
		}
		body = strings.Join(whyLines(w.content, path), "\n")
	}
	return fmt.Sprintf("----\n[%d/%d] %s%s\n%s\n----\nread this file, edit if needed, then run git review next\n",
		w.step, len(w.paths), path, mark, body)
}

// setCursor es review_config_cursor: refleja la escritura en el snapshot con
// la misma codificación y el mismo orden de git, para que el guard de la
// respuesta sea el que daría un status nuevo.
func (c *config) setCursor(key, value string) error {
	var enc strings.Builder
	for i := 0; i < len(value); i++ {
		fmt.Fprintf(&enc, "\\0%03o", value[i])
	}
	found := false
	for i, rec := range c.records {
		if k, _, _ := strings.Cut(rec, "\t"); k == key {
			c.records[i] = key + "\t" + enc.String()
			found = true
		}
	}
	if !found {
		fresh, err := loadConfig()
		if err != nil {
			return err
		}
		*c = *fresh
		return nil
	}
	c.values[key] = value
	return nil
}
