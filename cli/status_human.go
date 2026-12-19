package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// runStatus resuelve status, con o sin --porcelain o --why. El paso numérico
// se rechaza antes de imprimir. Lo que no se reproduce vuelve al shell sin
// haber escrito en el repo ni en stdout.
func runStatus(target string, rest []string) {
	logTag = "status"
	if hit, ok := statusUsageScreen(rest); ok {
		emitUsage(hit)
	}
	porc, why := false, ""
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--porcelain":
			porc = true
		case "--why":
			i++
			why = rest[i]
		}
	}
	out, err := statusCommand(porc, why)
	var leg legacyStep
	if errorsAsLegacy(err, &leg) {
		exitLegacy(leg)
	}
	var n notReview
	if errors.As(err, &n) {
		exitNotReview(n)
	}
	if err != nil {
		shellFallback(err, target, rest, nil)
	}
	logOutcome(nil)
	_, _ = os.Stdout.Write(out)
	os.Exit(0)
}

// statusCommand abre la review con las lecturas justas: es lo que los clientes
// repiten en cada refresco. Sólo si no se puede abrir averigua por qué.
func statusCommand(porc bool, why string) ([]byte, error) {
	r, err := openReview()
	if err != nil {
		return nil, statusFailure(err)
	}
	if leg := legacyIfNumeric(r.cur, r.key("reviewstep")); leg != nil {
		return nil, leg
	}
	if why != "" {
		return statusWhy(r, why)
	}
	if porc {
		var p porcelain
		if err := r.render(&p, nil); err != nil {
			return nil, err
		}
		return p.Bytes(), nil
	}
	return statusHuman(r)
}

// statusFailure es el diagnóstico de openReview, en el orden del shell: fuera de
// un repo, sesión 0.10, fuera de review/* y metadatos ausentes.
func statusFailure(cause error) error {
	if _, code, err := gitQuietCode("rev-parse", "--git-dir"); err != nil {
		return err
	} else if code != 0 {
		return notReview{stderr: []byte("error: not a git repository\n"), code: 1}
	}
	cur, _, _ := gitQuietCode("symbolic-ref", "--quiet", "--short", "HEAD")
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if strings.HasPrefix(cur, "review/") || strings.HasPrefix(cur, "review-saved/") {
		if leg := legacyIfNumeric(cur, cfg.get("branch."+cur+".reviewstep")); leg != nil {
			return leg
		}
	}
	if !strings.HasPrefix(cur, "review/") {
		if n, ok := notOnReview("", false); ok {
			return n
		}
		return unsupported{"rama review inesperada"}
	}
	if n, ok := missingMeta(cur, cfg); ok {
		return n
	}
	return cause
}

func missingMeta(cur string, cfg *config) (notReview, bool) {
	src := cfg.get("branch." + cur + ".reviewsource")
	tip := cfg.get("branch." + cur + ".reviewtip")
	if src != "" && tip != "" {
		return notReview{}, false
	}
	msg := "error: missing review metadata; was " + cur + " created with git review start? "
	if src == "" {
		msg += "Switch away, then delete it with 'git branch -D " + cur + "'.\n"
	} else {
		msg += "Discard the review with 'git review abort'.\n"
	}
	return notReview{stderr: []byte(msg), code: 1}, true
}

func statusWhy(r *review, why string) ([]byte, error) {
	if r.mode != "walk" {
		return nil, notReview{stderr: []byte("error: --why only applies to a review with a walkthrough (mode is " + r.mode + ")\n"), code: 1}
	}
	w, err := r.loadWalk()
	if err != nil {
		return nil, err
	}
	found := false
	for _, p := range w.paths {
		if p == why {
			found = true
			break
		}
	}
	if !found {
		return nil, notReview{stderr: []byte("error: " + why + " is not in the current walkthrough sequence\n"), code: 1}
	}
	var b bytes.Buffer
	for _, l := range whyLines(w.content, why) {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}

func statusHuman(r *review) ([]byte, error) {
	short, code, err := gitOut("rev-parse", "--short", r.tip)
	if err != nil || code != 0 || short == "" {
		return nil, unsupported{"rev-parse --short"}
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "review of %s (tip %s)\n", r.src, short)
	fmt.Fprintf(&b, "  branch  %s\n", r.cur)
	if ws := r.key("reviewworkspacefinish"); ws != "" {
		fmt.Fprintf(&b, "  closed  %s\n", ws)
		fmt.Fprintf(&b, "          git review finish --abort reopens the review\n")
		return b.Bytes(), nil
	}
	if ws := r.key("reviewworkspacepending"); ws != "" {
		fmt.Fprintf(&b, "  pending %s\n", ws)
		fmt.Fprintf(&b, "          resolve and stage the output, then run git review finish --resume\n")
		return b.Bytes(), nil
	}
	readonly := r.key("reviewreadonly") == "1"
	if readonly {
		cmpbase, cmpfrom, cmpto := r.key("reviewcomparebase"), r.key("reviewbase"), r.key("reviewcomparetarget")
		if cmpbase != "" && cmpfrom != "" && cmpto != "" {
			fmt.Fprintf(&b, "  from    %s (%s)\n  to      %s (%s)\n", cmpfrom, cmpbase, cmpto, r.tip)
		}
		fmt.Fprintf(&b, "  note    read-only compare — git review finish will refuse; abort or clean when done\n")
	}
	if r.key("reviewresume") == "conflict" && r.mode != "step" {
		fmt.Fprintf(&b, "  note    finish mid-conflict — resolve markers, then git review finish --resume\n")
		fmt.Fprintf(&b, "          (or git review finish --abort to back out)\n")
	}
	switch r.mode {
	case "step":
		if err := writeStepStatus(&b, r, readonly); err != nil {
			return nil, err
		}
	case "walk":
		if err := writeWalkStatus(&b, r, readonly); err != nil {
			return nil, err
		}
	default:
		if err := writeWholeStatus(&b, r, readonly); err != nil {
			return nil, err
		}
	}
	return b.Bytes(), nil
}

func writeStepStatus(b *bytes.Buffer, r *review, readonly bool) error {
	s, err := r.loadStep()
	if err != nil {
		return err
	}
	cur := s.commits[s.read-1]
	fmt.Fprintf(b, "  mode    step  [%s/%s] on %s %s\n", s.readRaw, s.countRaw, cur.abbrev, cur.subject)
	files, err := commitFiles(cur.full)
	if err != nil {
		return err
	}
	writeFileList(b, files, "no files in this commit")
	if r.key("reviewresume") == "conflict" {
		fmt.Fprintf(b, "  note    finish mid-conflict — resolve markers, then git review finish --resume\n")
		fmt.Fprintf(b, "          (or git review finish --abort to back out; next/prev/save are blocked)\n")
		return nil
	}
	hint := "git review next"
	if s.read > 1 {
		hint += " / git review prev"
	}
	if readonly {
		fmt.Fprintf(b, "  next    read, then %s  (read-only compare; finish refuses)\n", hint)
	} else {
		fmt.Fprintf(b, "  next    read, then %s  (edit and test the full PR here)\n", hint)
	}
	return nil
}

func writeWalkStatus(b *bytes.Buffer, r *review, readonly bool) error {
	w, err := r.loadWalk()
	if err != nil {
		return err
	}
	draft := ""
	if w.d != nil && w.d.inForce {
		draft = " (draft)"
	}
	keys := ""
	if r.key("reviewwalkkeys") == "1" {
		keys = "  (keys-only)"
	}
	pnow := w.paths[w.step-1]
	mark := ""
	if w.annotated[pnow] {
		if w.key[pnow] {
			mark = "  (key)"
		}
	} else {
		mark = "  (uncovered)"
	}
	fmt.Fprintf(b, "  mode    walk%s  [%s/%s] on %s%s%s\n", draft, w.stepRaw, strconv.Itoa(len(w.paths)), pnow, mark, keys)
	hint := "git review next"
	if w.step > 1 {
		hint += " / git review prev"
	}
	if readonly {
		fmt.Fprintf(b, "  next    read, then %s  (read-only compare; finish refuses)\n", hint)
	} else {
		fmt.Fprintf(b, "  next    read, then %s  (git review finish when done)\n", hint)
	}
	return nil
}

func writeWholeStatus(b *bytes.Buffer, r *review, readonly bool) error {
	base := r.key("reviewbase")
	suffix := ""
	if base != "" {
		suffix = "  (base " + base + ")"
	}
	fmt.Fprintf(b, "  mode    whole%s\n", suffix)
	paths, _ := rangePaths(r.head, r.tip)
	writeFileList(b, paths, "no files in this range")
	if readonly {
		fmt.Fprintf(b, "  next    read (read-only compare; finish refuses)\n")
	} else {
		fmt.Fprintf(b, "  next    edit, then git review finish\n")
	}
	return nil
}

func writeFileList(b *bytes.Buffer, files []string, empty string) {
	if len(files) == 0 {
		fmt.Fprintf(b, "  files   %s\n", empty)
		return
	}
	fmt.Fprintf(b, "  files   %d\n", len(files))
	for i, f := range files {
		fmt.Fprintf(b, "    %d  %s\n", i+1, f)
	}
}
