package main

// notreview.go: el rechazo de abort, save y status --porcelain fuera de una
// rama review/*. Es lo primero que miran los tres verbos en shell:
//
//	cur=$(git symbolic-ref --quiet --short HEAD || true)
//	case "$cur" in review/*) ;; *) echo "...(HEAD is ${cur:-detached})" >&2; exit 2 ;; esac
//
// Go sólo llega acá cuando su propio rev-parse ya dijo que HEAD no es
// review/* (o falló), así que el camino común no paga otro proceso. Corre el
// mismo symbolic-ref, reenvía su stderr (fuera de un repo, el «fatal» de git)
// y arma el mensaje con su salida. Si symbolic-ref sí nombra una review/*
// (una rama sin commits, o un tag que choca), no es este caso: vuelve al shell.

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// notReview marca un rechazo resuelto en Go antes de escribir: stderr y
// código del shell. También lo usa `finish --abort` sin ningún finish que
// deshacer.
type notReview struct {
	stderr []byte
	code   int
}

func (n notReview) Error() string { return "fuera de una review" }

// notOnReview reproduce el rechazo. prefix es "error: " en abort y save, y
// vacío en status. checkRepo agrega el `git rev-parse --git-dir` que status
// hace antes (fuera de un repo sale 1 con su propio mensaje).
func notOnReview(prefix string, checkRepo bool) (notReview, bool) {
	if checkRepo {
		if _, code, err := git("rev-parse", "--git-dir"); err != nil {
			return notReview{}, false
		} else if code != 0 {
			return notReview{stderr: []byte("error: not a git repository\n"), code: 1}, true
		}
	}
	cmd := gitCmd("symbolic-ref", "--quiet", "--short", "HEAD")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return notReview{}, false
		}
	}
	// $(...) recorta todos los LF finales.
	cur := strings.TrimRight(out.String(), "\n")
	if strings.HasPrefix(cur, "review/") {
		return notReview{}, false
	}
	if cur == "" {
		cur = "detached"
	}
	msg := append(errb.Bytes(), []byte(prefix+"not on a review/* branch (HEAD is "+cur+")\n")...)
	return notReview{stderr: msg, code: 2}, true
}

// headRejected: el rev-parse de Go falló o HEAD no es review/*. Son los
// casos en los que el verbo en shell puede estar rechazando por la rama.
func headRejected(err error) bool {
	var u unsupported
	if !errors.As(err, &u) {
		return false
	}
	return u.why == "rev-parse" || u.why == "rev-parse inesperado" || u.why == "no es una rama review/*"
}

// exitNotReview escribe el rechazo y termina. Log `go`: lo resolvió Go.
func exitNotReview(n notReview) {
	logOutcome(nil)
	_, _ = os.Stderr.Write(n.stderr)
	os.Exit(n.code)
}
