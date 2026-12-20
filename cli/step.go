package main

import (
	"fmt"
	"strconv"
	"strings"
)

// stepCommit is a commit of the range. short is the abbreviation of %h.
type stepCommit struct {
	full, abbrev, author, subject string
}

// stepState is a review commit by commit. The whole PR is checked out and only
// the cursor moves. countRaw is reviewcount as it is in the configuration, and
// total is how many commits the range has.
type stepState struct {
	countRaw, readRaw string
	read, total       int
	commits           []stepCommit
	files             []string
	filesReady        bool
}

// loadStep checks the metadata of a review by commits and reads its range.
func (r *review) loadStep() (*stepState, error) {
	start, countRaw := r.key("reviewstart"), r.key("reviewcount")
	if start == "" || countRaw == "" {
		return nil, missingMetadata(r.cur, r.src)
	}
	if err := rejectNonTip(r.cur, r.key("reviewstep")); err != nil {
		return nil, err
	}
	if _, ok := decimalPositive(countRaw); !ok {
		return nil, corruptMetadata(r.cur, "reviewcount is '"+countRaw+"', not a positive integer")
	}
	commits, err := stepLog(start + ".." + r.tip)
	if err != nil {
		return nil, err
	}
	if len(commits) == 0 {
		return nil, corruptMetadata(r.cur, "no commits in range "+start+".."+r.tip)
	}
	readRaw := r.key("reviewreadstep")
	read, ok := decimalPositive(readRaw)
	if !ok {
		return nil, corruptMetadata(r.cur, "reviewreadstep is '"+readRaw+"', not a positive integer")
	}
	if read > len(commits) {
		return nil, corruptMetadata(r.cur, fmt.Sprintf("reviewreadstep is %d, outside the range (1..%d)", read, len(commits)))
	}
	return &stepState{
		countRaw: countRaw,
		readRaw:  readRaw,
		read:     read,
		total:    len(commits),
		commits:  commits,
	}, nil
}

func decimalPositive(s string) (int, bool) {
	if s == "" || len(s) > 9 || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 1
}

// stepLog is the range in one process: hash, abbreviation, author and subject,
// four lines per commit. %s is always one line.
func stepLog(rev string) ([]stepCommit, error) {
	failed := stopMsg("could not read the commits in range " + rev)
	out, code, err := git("--no-pager", "log", "--reverse", "--first-parent", "--no-merges",
		"--pretty=tformat:%H%n%h%n%an <%ae>%n%s", rev)
	if err != nil || code != 0 {
		return nil, failed
	}
	if len(out) == 0 {
		return nil, nil
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines)%4 != 0 {
		return nil, failed
	}
	commits := make([]stepCommit, 0, len(lines)/4)
	for i := 0; i < len(lines); i += 4 {
		commits = append(commits, stepCommit{lines[i], lines[i+1], lines[i+2], lines[i+3]})
	}
	return commits, nil
}

func commitFiles(sha string) ([]string, error) {
	out, _, err := git("-c", "core.quotePath=false", "diff-tree", "--no-commit-id", "--name-only", "-r", "--root", sha)
	if err != nil {
		return nil, err
	}
	return nonEmptyLines(string(out)), nil
}

// emitStep writes the step rows. banked is always 0: it stays for the clients that
// read it.
func (r *review) emitStep(p *porcelain, s *stepState) {
	cur := s.commits[s.read-1]
	p.row("state", r.cur, r.src, r.tip, "step", "none", s.readRaw, strconv.Itoa(s.total), s.countRaw, cur.abbrev)
	for i, c := range s.commits {
		p.row("entry", strconv.Itoa(i+1), c.abbrev, "0")
	}
	for i, c := range s.commits {
		p.row("subject", strconv.Itoa(i+1), c.subject)
	}
	for i, c := range s.commits {
		p.row("author", strconv.Itoa(i+1), c.author)
	}
	for i, f := range s.files {
		p.row("file", strconv.Itoa(i+1), f)
	}
}

// stepHeader is built before the cursor moves. The diffstat that goes before it is
// printed by git itself (runNav), so it uses the width and colors of the terminal.
func stepHeader(c stepCommit, n, countRaw string) (string, error) {
	msg, code, err := git("show", "-s", "--format=%s%n%n%b", c.full)
	if err != nil || code != 0 {
		return "", stopMsg("could not read the commit message")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "----\n[%s/%s] %s\n%s\n\n%s\n----\nUse git review next to read the next commit.\n",
		n, countRaw, c.abbrev, c.author, strings.TrimRight(string(msg), "\n"))
	return b.String(), nil
}

// navigateStep has the answer ready before it moves the cursor.
func navigateStep(r *review, verb string, porcelainOut bool) (outcome, error) {
	s, err := r.loadStep()
	if err != nil {
		return outcome{}, err
	}
	target := s.read + 1
	notice := "no more commits"
	human := "no more commits — run git review finish"
	canMove := s.read < s.total
	if verb == "prev" {
		target = s.read - 1
		notice = "already at the first commit"
		human = "already at the first commit"
		canMove = s.read > 1
	}

	var humanOut string
	if porcelainOut {
		idx := s.read
		if canMove {
			idx = target
		}
		if s.files, err = commitFiles(s.commits[idx-1].full); err != nil {
			return outcome{}, err
		}
		s.filesReady = true
	} else if canMove {
		if humanOut, err = stepHeader(s.commits[target-1], strconv.Itoa(target), s.countRaw); err != nil {
			return outcome{}, err
		}
	}

	var res outcome
	if canMove {
		key := "branch." + r.cur + ".reviewreadstep"
		value := strconv.Itoa(target)
		if err := writeCursor(key, value); err != nil {
			return outcome{}, err
		}
		res.wrote = true
		if err := r.cfg.setCursor(key, value); err != nil {
			return res, err
		}
		s.read, s.readRaw = target, value
	}
	if !porcelainOut {
		if canMove {
			res.statSHA = s.commits[target-1].full
			res.stdout = []byte(humanOut)
		} else {
			res.stdout = []byte(human + "\n")
		}
		return res, nil
	}
	r.step = s
	var p porcelain
	if err := r.render(&p, nil); err != nil {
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
