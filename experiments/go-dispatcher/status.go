package main

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"hash"
	"os"
	"strconv"
	"strings"
)

// config es el snapshot de review_config_init: registros "clave<TAB>valor
// codificado" en el orden de git, con cada byte del valor como \0ooo.
type config struct {
	records []string
	values  map[string]string // último valor de cada clave, ya decodificado
	// marks son las líneas «<clave> <valor>» de las marcas
	// reviewworkflow(local).<src>.reviewed (walk_reviewed_markers).
	marks map[string]bool
}

func loadConfig() (*config, error) {
	out, code, err := git("config", "--null", "--get-regexp", `^branch\..*\.review`)
	if err != nil {
		return nil, err
	}
	if code != 0 && code != 1 {
		return nil, unsupported{"config falló"}
	}
	c := &config{values: map[string]string{}}
	for _, entry := range bytes.Split(out, []byte{0}) {
		nl := bytes.IndexByte(entry, '\n')
		if nl < 0 {
			continue // clave sin valor: el awk no la registra
		}
		c.add(string(entry[:nl]), entry[nl+1:])
	}
	return c, nil
}

// add registra una entrada de `git config --null`: el registro octal que
// hashea el guard, y el valor decodificado con los LF finales recortados
// (`printf '%b'` dentro de una sustitución de comandos).
func (c *config) add(key string, val []byte) {
	var enc strings.Builder
	for _, b := range val {
		fmt.Fprintf(&enc, "\\0%03o", b)
	}
	c.records = append(c.records, key+"\t"+enc.String())
	c.values[key] = strings.TrimRight(string(val), "\n")
}

func (c *config) get(key string) string { return c.values[key] }

func (c *config) lookup(key string) (string, bool) {
	v, ok := c.values[key]
	return v, ok
}

type porcelain struct{ bytes.Buffer }

func (p *porcelain) row(fields ...string) {
	p.WriteString(strings.Join(fields, "\t"))
	p.WriteByte('\n')
}

// review reúne lo que el verbo en shell carga antes de emitir.
type review struct {
	gitdir, format, head, cur string
	// store es review_persistence_gitdir: comentarios y borradores. Vacío
	// hasta que el verbo lo resuelve (resolveStore); storeDir cae en gitdir.
	store          string
	cfg            *config
	src, tip, mode string
	walkDraft      *draft
	step           *stepState // lo carga la navegación; status lo arma
}

func (r *review) key(name string) string { return r.cfg.get("branch." + r.cur + "." + name) }

func statusPorcelain() ([]byte, error) {
	r, err := openReview()
	if err != nil {
		return nil, err
	}
	var p porcelain
	if err := r.render(&p, nil); err != nil {
		return nil, err
	}
	return p.Bytes(), nil
}

// openReview carga lo que todo verbo necesita: repo, HEAD, rama y config.
func openReview() (*review, error) {
	// Una sola llamada para el repo, el formato de objetos, HEAD y su rama.
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format", "HEAD", "--symbolic-full-name", "HEAD")
	if err != nil || code != 0 {
		return nil, unsupported{"rev-parse"}
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != 4 {
		return nil, unsupported{"rev-parse inesperado"}
	}
	r := &review{gitdir: lines[0], format: lines[1], head: lines[2]}
	cur, ok := strings.CutPrefix(lines[3], "refs/heads/")
	if !ok || !strings.HasPrefix(cur, "review/") {
		return nil, unsupported{"no es una rama review/*"}
	}
	r.cur = cur
	if r.cfg, err = loadConfig(); err != nil {
		return nil, err
	}
	r.src, r.tip = r.key("reviewsource"), r.key("reviewtip")
	if r.src == "" || r.tip == "" {
		return nil, unsupported{"faltan metadatos"}
	}
	mode, ok := r.cfg.lookup("branch." + cur + ".reviewmode")
	if !ok {
		mode = "whole"
	}
	r.mode = mode
	return r, nil
}

// render es review_status_porcelain. Con w != nil reutiliza el walk ya
// cargado por la navegación y agrega la explicación de la entrada actual.
// r.step, si está, es el step que la navegación ya validó y cuyo cursor
// nuevo ya reflejó.
func (r *review) render(p *porcelain, w *walkState) error {
	var err error
	switch r.mode {
	case "whole":
		err = r.whole(p)
	case "walk":
		why := w != nil
		if w == nil {
			if w, err = r.loadWalk(); err != nil {
				return err
			}
		}
		err = r.emitWalk(p, w, why)
	case "step":
		s := r.step
		if s == nil {
			if s, err = r.loadStep(); err != nil {
				return err
			}
		}
		if !s.filesReady {
			if s.files, err = commitFiles(s.commits[s.read-1].full); err != nil {
				return err
			}
			s.filesReady = true
		}
		r.emitStep(p, s)
	default:
		return unsupported{"modo " + r.mode}
	}
	if err != nil {
		return err
	}
	r.closing(p)
	if r.mode == "walk" {
		if d := r.walkDraft; d != nil && d.inForce {
			p.row("draft", d.reportPath)
		}
	}
	if r.mode == "walk" || r.mode == "step" {
		p.row("capability", "navigation-state")
	}
	guard, err := r.guardToken()
	if err != nil {
		return err
	}
	p.row("capability", "save-state")
	p.row("capability", "comments-paths")
	p.row("guard", guard)
	return nil
}

// rangePaths es changed_paths <lower> <tip>; ok=false si git no pudo diffear.
func rangePaths(lower, tip string) ([]string, bool) {
	out, code, err := git("-c", "core.quotePath=false", "diff", "--name-only", lower, tip)
	if err != nil || code != 0 {
		return nil, false
	}
	return nonEmptyLines(string(out)), true
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func (r *review) whole(p *porcelain) error {
	// walk_read sin borrador (status whole no fija uno): el sidecar en la punta.
	walkthrough := "none"
	out, code, err := git("show", r.tip+":.review/walkthrough.md")
	if err != nil {
		return err
	}
	paths, _ := rangePaths(r.head, r.tip) // range_files: 2>/dev/null || true
	if code == 0 {
		walkthrough = "degraded"
		if content := normalize(out); content != "" {
			seq, err := walkSequence(content, paths)
			if err != nil {
				return err
			}
			if len(seq) > 0 {
				walkthrough = "applied"
			}
		}
	}
	p.row("state", r.cur, r.src, r.tip, r.mode, walkthrough)
	for i, f := range paths {
		p.row("entry", strconv.Itoa(i+1), f)
	}
	if base := r.key("reviewbase"); base != "" {
		p.row("base", base)
	}
	return nil
}

// closing: los registros comunes posteriores al bloque de cada modo.
func (r *review) closing(p *porcelain) {
	if r.key("reviewundohead") != "" && r.key("reviewresume") == "conflict" {
		onto := "0"
		if r.key("reviewundokind") == "onto-source" {
			onto = "1"
		}
		p.row("finish", "conflict", onto)
	}
	if ws := r.key("reviewworkspacefinish"); ws != "" {
		p.row("finish-workspace", ws)
	} else if ws := r.key("reviewworkspacepending"); ws != "" {
		p.row("finish-workspace-conflict", ws)
		p.row("finish", "conflict", "0")
	}
	if r.key("reviewreadonly") == "1" {
		p.row("readonly")
		cmpbase, cmpfrom, cmpto := r.key("reviewcomparebase"), r.key("reviewbase"), r.key("reviewcomparetarget")
		if cmpbase != "" && cmpfrom != "" && cmpto != "" {
			p.row("comparison", cmpbase, r.tip)
			p.row("comparison-base", cmpfrom)
			p.row("comparison-target", cmpto)
		}
	}
	if r.key("reviewwalkkeys") == "1" {
		p.row("keys")
	}
}

// guardToken es review_guard_capture: el id del blob que git hash-object
// --stdin daría para el mismo contenido, calculado sin lanzar git.
func (r *review) guardToken() (string, error) {
	var payload bytes.Buffer
	for _, s := range []string{"git-review-state-v1", r.gitdir, r.cur, r.head} {
		payload.WriteString(s)
		payload.WriteByte(0)
	}
	prefix := "branch." + r.cur + ".review"
	for _, rec := range r.cfg.records {
		key, _, _ := strings.Cut(rec, "\t")
		if strings.HasPrefix(key, prefix) {
			payload.WriteString(rec)
			payload.WriteByte(0)
		}
	}
	if r.format != "sha1" && r.format != "sha256" {
		return "", unsupported{"formato de objetos " + r.format}
	}
	return r.hashBlob(payload.Bytes()), nil
}

// hashBlob es `git hash-object --no-filters` de estos bytes: el id de blob en
// el formato de objetos del repo (sha1 o sha256, ya validado).
func (r *review) hashBlob(data []byte) string {
	var h hash.Hash = sha1.New()
	if r.format == "sha256" {
		h = sha256.New()
	}
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func isRegular(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}
