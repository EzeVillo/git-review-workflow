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

// loadStep valida el modo step que cubrimos y carga el rango en un solo
// git log. reviewstep distinto de tip, metadatos corruptos y un cursor que
// el shell compararía en decimal pero movería en octal vuelven sin escribir.
func (r *review) loadStep() (*stepState, error) {
	if r.key("reviewstep") != "tip" {
		return nil, unsupported{"reviewstep distinto de tip"}
	}
	start := r.key("reviewstart")
	countRaw := r.key("reviewcount")
	if start == "" || countRaw == "" {
		return nil, unsupported{"faltan metadatos de step"}
	}
	if _, ok := decimalPositive(countRaw); !ok {
		return nil, unsupported{"reviewcount inválido"}
	}
	readRaw, ok := r.cfg.lookup("branch." + r.cur + ".reviewreadstep")
	if !ok {
		return nil, unsupported{"sin cursor de step"}
	}
	read, ok := cursorNumber(readRaw)
	if !ok {
		return nil, unsupported{"cursor de step inválido"}
	}
	n, ok := r.hashLen()
	if !ok {
		return nil, unsupported{"formato de objetos " + r.format}
	}
	commits, err := stepLog(start+".."+r.tip, n)
	if err != nil {
		return nil, err
	}
	if read > len(commits) {
		return nil, unsupported{"cursor de step fuera de rango"}
	}
	return &stepState{
		countRaw: countRaw,
		readRaw:  readRaw,
		read:     read,
		total:    len(commits),
		commits:  commits,
	}, nil
}

// hashLen es el largo del id de commit en el formato de objetos del repo.
func (r *review) hashLen() (int, bool) {
	switch r.format {
	case "sha1":
		return 40, true
	case "sha256":
		return 64, true
	default:
		return 0, false
	}
}

// decimalPositive es el entero de test(1): decimal, aunque empiece con cero.
func decimalPositive(s string) (int, bool) {
	if s == "" || len(s) > 9 || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, false
	}
	return n, true
}

// cursorNumber es el valor con el que el shell compara y mueve el cursor.
// test(1) lo lee en decimal y $(( )) en octal si empieza con cero. Cuando
// esas lecturas no coinciden (010, 08) no lo cubrimos: el shell lo resuelve.
func cursorNumber(s string) (int, bool) {
	dec, ok := decimalPositive(s)
	if !ok {
		return 0, false
	}
	if len(s) > 1 && s[0] == '0' {
		for i := 0; i < len(s); i++ {
			if s[i] > '7' {
				return 0, false
			}
		}
		oct, err := strconv.ParseInt(s, 8, 64)
		if err != nil || int(oct) != dec {
			return 0, false
		}
	}
	return dec, true
}

// stepLog es el rango en un proceso: hash, abreviatura, autor y asunto,
// cuatro líneas por commit (tformat termina cada uno con newline). El asunto
// es %s, una sola línea; un asunto vacío ocupa la suya.
func stepLog(rev string, hashLen int) ([]stepCommit, error) {
	out, code, err := git("--no-pager", "log", "--reverse", "--first-parent", "--no-merges",
		"--pretty=tformat:%H%n%h%n%an <%ae>%n%s", rev)
	if err != nil || code != 0 {
		return nil, unsupported{"rango de step ilegible"}
	}
	if len(out) == 0 || out[len(out)-1] != '\n' {
		return nil, unsupported{"rango de step vacío"}
	}
	lines := strings.Split(string(out[:len(out)-1]), "\n")
	if len(lines) == 0 || len(lines)%4 != 0 {
		return nil, unsupported{"rango de step con forma inesperada"}
	}
	commits := make([]stepCommit, 0, len(lines)/4)
	for i := 0; i < len(lines); i += 4 {
		full, abbrev := lines[i], lines[i+1]
		if !hexOf(full, hashLen) || len(abbrev) < 4 || !strings.HasPrefix(full, abbrev) {
			return nil, unsupported{"rango de step con forma inesperada"}
		}
		commits = append(commits, stepCommit{full, abbrev, lines[i+2], lines[i+3]})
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
		return "", unsupported{"show del mensaje"}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "----\n[%s/%s] %s\n%s\n\n%s\n----\nUse git review next to read the next commit.\n",
		n, countRaw, c.abbrev, c.author, strings.TrimRight(string(msg), "\n"))
	return b.String(), nil
}

// navigateStep es next|prev en modo step. Antes de mover el cursor tiene
// armada la respuesta; si algo de eso falla, no escribió y el verbo en shell
// da su diagnóstico. Después de escribir, un error ya no vuelve al shell.
func navigateStep(r *review, verb string, porcelainOut bool) (navResult, error) {
	s, err := r.loadStep()
	if err != nil {
		return navResult{}, err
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
			return navResult{}, err
		}
		s.filesReady = true
	} else if canMove {
		if humanOut, err = stepHeader(s.commits[target-1], strconv.Itoa(target), s.countRaw); err != nil {
			return navResult{}, err
		}
	}

	var res navResult
	if canMove {
		key := "branch." + r.cur + ".reviewreadstep"
		value := strconv.Itoa(target)
		if _, code, err := git("config", key, value); err != nil || code != 0 {
			return navResult{}, unsupported{"no se pudo escribir el cursor"}
		}
		res.moved = true
		if err := r.cfg.setCursor(key, value); err != nil {
			return res, err
		}
		s.read, s.readRaw = target, value
	}
	if !porcelainOut {
		if canMove {
			res.statSHA = s.commits[target-1].full
			res.out = []byte(humanOut)
		} else {
			res.out = []byte(human + "\n")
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
	res.out = p.Bytes()
	return res, nil
}
