package main

// preview.go: `git review preview [--stat]`, the diff that finish would take
// away, from a copy of the index.

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func previewUsage(w io.Writer) {
	fmt.Fprint(w, `usage: git review preview [--stat]

Show the review edits you have made so far on the current review/* branch — the
same diff git review finish would extract — without committing, switching branch
or changing your working tree, so you can keep editing where you left off.

  --stat   show a diffstat summary instead of the full diff
`)
}

func previewVerb(args []string) error {
	stat := false
	for _, a := range args {
		switch a {
		case "-h", "--h":
			previewUsage(os.Stdout)
			return verbExit{code: 0}
		case "--stat":
			stat = true
		default:
			fmt.Fprintf(os.Stderr, "error: unexpected argument %s\n", a)
			previewUsage(os.Stderr)
			return verbExit{code: 1}
		}
	}
	s, err := openActive(reviewConfigRE, "")
	if err != nil {
		return err
	}
	if err := s.enterRoot(); err != nil {
		return err
	}
	r := s.r
	if r.src, r.tip = r.key("reviewsource"), r.key("reviewtip"); r.src == "" || r.tip == "" {
		return missingMetadata(r.cur, r.src)
	}
	s.src, s.tip = r.src, r.tip
	if s.mode, err = readMode(r.cfg, r.cur); err != nil {
		return err
	}
	if s.mode == "step" {
		if _, err := r.loadStep(); err != nil {
			return err
		}
	}
	unmerged, code, err := git("ls-files", "--unmerged", "-z")
	if err != nil || code != 0 {
		return stopMsg("could not read the Git index")
	}
	if len(unmerged) > 0 {
		return stopMsg("you have unresolved merge conflicts; resolve them first")
	}
	if s.scan, err = scanRepo("", s.top); err != nil {
		return err
	}
	tree, err := s.snapshot()
	if err != nil {
		return err
	}
	code, err = gitExit("diff", "--quiet", "--ignore-submodules=none", s.tip, tree)
	if err != nil {
		return saveFailure{code: 1}
	}
	if code == 0 {
		fmt.Println("no review changes yet — edit some files, then run git review preview again")
		return nil
	}
	diffArgs := []string{"-c", "core.quotePath=false", "diff", "--ignore-submodules=none"}
	if stat {
		diffArgs = append(diffArgs, "--stat")
	}
	diffArgs = append(diffArgs, s.tip, tree, "--")
	return gitLive(diffArgs...)
}

// enterWorktreeRoot is enterRoot for a command that does not need a commit in
// HEAD.
func enterWorktreeRoot() error {
	out, code, err := runGit(false, "rev-parse", "--show-prefix")
	if err != nil || code != 0 {
		return saveFailure{code: 1}
	}
	if strings.TrimRight(out, "\n") == "" {
		return nil
	}
	top, code, err := runGit(false, "rev-parse", "--show-toplevel")
	if err != nil || code != 0 {
		return saveFailure{code: 1}
	}
	if err := os.Chdir(strings.TrimRight(top, "\n")); err != nil {
		return stopMsg("could not enter the root of the checkout")
	}
	return nil
}
