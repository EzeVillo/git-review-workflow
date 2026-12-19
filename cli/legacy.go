package main

import (
	"fmt"
	"os"
	"strings"
)

// legacyStep es una review por commits materializada (reviewstep numérico),
// el formato de git-review 0.10. No es unsupported: no se opera y no vuelve
// al shell. saved elige el descarte que el mensaje ofrece.
type legacyStep struct{ saved bool }

func (l legacyStep) Error() string { return "reviewstep numérico" }

// numericReviewStep: reviewstep de la 0.10 es un entero decimal. "tip" y
// cualquier otro texto no lo son.
func numericReviewStep(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func legacyMessage(saved bool) string {
	tail := "or discard it with git review abort"
	if saved {
		tail = "or discard it with git review forget --saved"
	}
	return "error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, " + tail
}

// exitLegacy rechaza sin escribir. El log queda en go: lo resolvió Go.
func exitLegacy(l legacyStep) {
	logOutcome(nil)
	fmt.Fprintln(os.Stderr, legacyMessage(l.saved))
	os.Exit(1)
}

// legacyIfNumeric arma el rechazo si step es numérico. cur decide si la
// review está guardada (review-saved/…) o activa.
func legacyIfNumeric(cur, step string) error {
	if !numericReviewStep(step) {
		return nil
	}
	return legacyStep{saved: strings.HasPrefix(cur, "review-saved/")}
}

// rejectNonTip rechaza el paso numérico de la 0.10. Otro valor que no sea
// tip sigue en el shell: su diagnóstico no se reimplementa.
func rejectNonTip(cur, step string) error {
	if leg := legacyIfNumeric(cur, step); leg != nil {
		return leg
	}
	if step != "tip" {
		return unsupported{"reviewstep distinto de tip"}
	}
	return nil
}
