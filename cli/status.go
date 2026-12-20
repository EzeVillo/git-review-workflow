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

// config is the metadata of the review as it was read once: records of "key<TAB>
// value", in the order of git, with each byte of the value as \0ooo.
type config struct {
	records []string
	values  map[string]string // the last value of each key, decoded
	// marks are the lines "<key> <value>" of reviewworkflow(local).<src>.reviewed.
	marks map[string]bool
}

func loadConfig() (*config, error) {
	out, code, err := git("config", "--null", "--get-regexp", `^branch\..*\.review`)
	if err != nil {
		return nil, err
	}
	if code != 0 && code != 1 {
		return nil, stopMsg("could not read review metadata")
	}
	c := &config{values: map[string]string{}}
	for _, entry := range bytes.Split(out, []byte{0}) {
		nl := bytes.IndexByte(entry, '\n')
		if nl < 0 {
			continue // a key without a value
		}
		c.add(string(entry[:nl]), entry[nl+1:])
	}
	return c, nil
}

// add keeps the record in octal, which the token hashes, and the value without its
// final LFs.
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

// review is what the open review says about itself.
type review struct {
	gitdir, format, head, cur string
	// store is the gitdir with the comments and the drafts, once resolveStore has
	// found it; until then storeDir is gitdir.
	store          string
	cfg            *config
	src, tip, mode string
	walkDraft      *draft
	step           *stepState // loaded by next and prev; status builds it
}

func (r *review) key(name string) string { return r.cfg.get("branch." + r.cur + "." + name) }

// openReview reads what status and the navigation need, in two processes: the
// clients repeat it on every refresh.
func openReview() (*review, error) {
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format", "HEAD", "--symbolic-full-name", "HEAD")
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if err != nil || code != 0 || len(lines) != 4 {
		return nil, noReview()
	}
	r := &review{gitdir: lines[0], format: parseFormat(lines[1]), head: lines[2]}
	cur, ok := strings.CutPrefix(lines[3], "refs/heads/")
	if !ok || !strings.HasPrefix(cur, "review/") {
		return nil, noReview()
	}
	r.cur = cur
	if r.cfg, err = loadConfig(); err != nil {
		return nil, err
	}
	r.src, r.tip = r.key("reviewsource"), r.key("reviewtip")
	if r.src == "" || r.tip == "" {
		return nil, missingMetadata(cur, r.src)
	}
	r.mode, err = readMode(r.cfg, cur)
	return r, err
}

// render writes the report. next and prev pass the walk they loaded, and then the
// explanation of the current entry is included.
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
	walkthrough := "none"
	out, code, err := git("show", r.tip+":.review/walkthrough.md")
	if err != nil {
		return err
	}
	paths, _ := rangePaths(r.head, r.tip) // range_files: 2>/dev/null || true
	if code == 0 {
		walkthrough = "degraded"
		if content := normalize(out); content != "" {
			seq := walkSequence(content, paths)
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

// closing writes the rows that every mode has at the end.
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

// guardToken is the token of --expect-state: the hash of everything that the
// screen of a client depends on.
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
	return r.hashBlob(payload.Bytes()), nil
}

// hashBlob is `git hash-object --no-filters`, without a process.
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
