package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var stateToken = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// navigate is `git review next|prev` in walk or step mode. expect is the token of
// --expect-state, or empty.
func navigate(verb string, porcelainOut bool, expect string) (outcome, error) {
	r, err := openReview()
	if err != nil {
		// A review that cannot be opened is not the one on the caller's screen
		// either, and that answer goes first.
		if expect != "" {
			if stale := checkState(expect); stale != nil {
				return outcome{}, stale
			}
		}
		return outcome{}, err
	}
	if expect != "" {
		guard, err := r.guardToken()
		if err != nil {
			return outcome{}, err
		}
		if guard != expect {
			return outcome{}, stateChanged()
		}
	}
	if n, ok := pendingFinish(r); ok {
		return outcome{}, n
	}
	if r.mode == "step" {
		return navigateStep(r, verb, porcelainOut)
	}
	if r.mode != "walk" {
		return outcome{}, stopMsg(r.cur + " was not started with git review start --step or a walkthrough")
	}
	w, err := r.loadWalk()
	if err != nil {
		return outcome{}, err
	}

	target, notice, human := w.step+1, "no more entries", "no more entries — run git review finish"
	canMove := w.step < len(w.paths)
	if verb == "prev" {
		target, notice, human = w.step-1, "already at the first entry", "already at the first entry"
		canMove = w.step > 1
	}

	var res outcome
	if canMove {
		cursorKey := "branch." + r.cur + ".reviewwalkstep"
		value := strconv.Itoa(target)
		if err := writeCursor(cursorKey, value); err != nil {
			return outcome{}, err
		}
		res.wrote = true
		if err := r.cfg.setCursor(cursorKey, value); err != nil {
			return res, err
		}
		w.step, w.stepRaw = target, value
	}

	if !porcelainOut {
		if canMove {
			res.stdout = []byte(showWalkEntry(w))
		} else {
			res.stdout = []byte(human + "\n")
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
	res.stdout = p.Bytes()
	return res, nil
}

// showWalkEntry prints the entry under the cursor.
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

// setCursor also updates the snapshot, so that the token of the answer is the one
// that a new status would give.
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

// writeCursor moves the reading position. Git explains why it could not.
func writeCursor(key, value string) error {
	if _, err := gitW(nil, "config", key, value); err != nil {
		return verbExit{code: 1}
	}
	return nil
}
