package main

import (
	"fmt"
	"strconv"
	"strings"
)

// stepCommit es una línea del rango, en el orden de
// rev-list --reverse --first-parent --no-merges. La abreviatura es la de
// %h, la misma que rev-list --abbrev-commit y rev-parse --short.
type stepCommit struct {
	full, abbrev, author, subject string
}

// stepState es lo que load_step_review_meta deja cargado cuando reviewstep
// es tip: el PR completo está en el checkout y sólo se mueve el cursor.
// countRaw es reviewcount tal cual está en la config (el shell lo imprime
// sin normalizar); total es la cantidad real de commits del rango.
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

func hexOf(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// commitFiles es commit_files: la salida de diff-tree, aunque git devuelva
// distinto de cero (el shell traga el error con || true).
func commitFiles(sha string) ([]string, error) {
	out, _, err := git("-c", "core.quotePath=false", "diff-tree", "--no-commit-id", "--name-only", "-r", "--root", sha)
	if err != nil {
		return nil, err
	}
	return nonEmptyLines(string(out)), nil
}

// emitStep es el bloque step de review_status_porcelain. Con reviewstep=tip
// el shell no consulta el banco de ediciones: banked es siempre 0.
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

// stepHeader es la cabecera de show_commit para la salida humana. Se arma
// antes de escribir el cursor. La abreviatura y el autor salen del log del
// rango; el cuerpo pierde los LF finales como $(...). El diffstat que va
// antes no se captura: lo imprime git directo a la salida (runNav), como en
// el shell, para que en una terminal use su ancho y sus colores.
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

// navigateStep es next|prev en modo step. Antes de mover el cursor tiene
// armada la respuesta; si algo de eso falla, no escribió y el verbo en shell
// da su diagnóstico. Después de escribir, un error ya no vuelve al shell.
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
