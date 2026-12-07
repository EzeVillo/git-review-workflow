// Prototipo: dispatcher de `git review`, `status --porcelain` y next/prev en
// Go. Ver EXPERIMENTO.md.
//
// El dispatcher resuelve el verbo y lo ejecuta directo, sin pasar por el
// dispatcher en shell. Lo que no cubre (ayuda, versión, otros usos de
// --expect-state, verbos inválidos) lo delega en el dispatcher en shell, que
// conserva sus mensajes.
//
// `status --porcelain` se resuelve en Go para los modos whole y walk, y
// next/prev para walk. Ante cualquier caso que no cubre no escribe nada y
// ejecuta el verbo en shell.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type unsupported struct{ why string }

func (u unsupported) Error() string { return u.why }

func main() {
	args := os.Args[1:]
	libexec, err := resolveLibexec()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: git-review-go: cannot resolve its own directory:", err)
		os.Exit(1)
	}
	// --expect-state <token> next|prev [--porcelain]: lo que manda la extensión.
	// Otra forma de --expect-state la valida el dispatcher en shell.
	if len(args) >= 3 && args[0] == "--expect-state" && stateToken.MatchString(args[1]) && isNav(args[2], args[3:]) {
		target := filepath.Join(libexec, "git-review-verbs", args[2])
		if isFile(target) {
			os.Unsetenv("GIT_REVIEW_EXPECT_STATE")
			os.Setenv("GIT_REVIEW_LIBEXEC", filepath.ToSlash(libexec))
			runNav(target, args[2], args[3:], args[1])
		}
	}
	if len(args) >= 1 && plainVerb(args[0]) {
		target := filepath.Join(libexec, "git-review-verbs", args[0])
		if isFile(target) {
			os.Unsetenv("GIT_REVIEW_EXPECT_STATE") // nunca heredado, como en el shell
			os.Setenv("GIT_REVIEW_LIBEXEC", filepath.ToSlash(libexec))
			if args[0] == "status" && len(args) == 2 && args[1] == "--porcelain" {
				out, err := statusPorcelain()
				logOutcome(err)
				if err == nil {
					os.Stdout.Write(out)
					os.Exit(0)
				}
			}
			if isNav(args[0], args[1:]) {
				runNav(target, args[0], args[1:], "")
			}
			runScript(target, args[1:], nil)
		}
	}
	runScript(shellDispatcher(libexec), args, []string{"GIT_REVIEW_GO_INNER=1"})
}

// isNav: next o prev sin argumentos o con --porcelain; -h y lo inválido
// quedan para el verbo en shell.
func isNav(verb string, rest []string) bool {
	return (verb == "next" || verb == "prev") &&
		(len(rest) == 0 || (len(rest) == 1 && rest[0] == "--porcelain"))
}

// runNav resuelve next/prev en Go o, sin haber escrito nada, ejecuta el verbo
// en shell con el mismo token. No vuelve.
func runNav(target, verb string, rest []string, expect string) {
	res, err := navigate(verb, len(rest) == 1, expect)
	logOutcome(err)
	if err == nil {
		os.Stdout.Write(res.out)
		os.Exit(0)
	}
	if res.moved {
		fmt.Fprintln(os.Stderr, "error: git-review-go: the cursor moved but the reply failed:", err)
		os.Exit(1)
	}
	var env []string
	if expect != "" {
		env = []string{"GIT_REVIEW_EXPECT_STATE=" + expect}
	}
	runScript(target, rest, env)
}

// plainVerb: lo que el dispatcher en shell aceptaría como nombre de verbo, sin
// opciones globales delante.
func plainVerb(v string) bool {
	return v != "" && !strings.HasPrefix(v, "-") && !strings.HasPrefix(v, ".") && !strings.Contains(v, "/")
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func resolveLibexec() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Dir(exe), nil
}

func shellDispatcher(libexec string) string {
	if p := filepath.Join(libexec, "git-review.sh"); isFile(p) {
		return p
	}
	return filepath.Join(libexec, "git-review")
}

func logOutcome(err error) {
	log := os.Getenv("GIT_REVIEW_GO_LOG")
	if log == "" {
		return
	}
	f, ferr := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if ferr != nil {
		return
	}
	defer f.Close()
	if err != nil {
		fmt.Fprintln(f, "fallback:", err)
	} else {
		fmt.Fprintln(f, "go")
	}
}

// findShell: el sh de Git for Windows cuando no está en el PATH.
func findShell() string {
	if p, err := exec.LookPath("sh"); err == nil {
		return p
	}
	if out, err := exec.Command("git", "--exec-path").Output(); err == nil {
		// <git>/mingw64/libexec/git-core -> <git>/usr/bin/sh.exe
		root := filepath.Join(strings.TrimSpace(string(out)), "..", "..", "..")
		if p := filepath.Join(root, "usr", "bin", "sh.exe"); isFile(p) {
			return p
		}
	}
	return "sh"
}

// git ejecuta git y devuelve stdout y el código de salida. Stderr se descarta:
// en el camino feliz el verbo en shell no escribe nada ahí, y cualquier error
// termina en el respaldo, que lo reproduce.
func git(args ...string) ([]byte, int, error) {
	cmd := exec.Command("git", args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.Bytes(), exit.ExitCode(), nil
	}
	if err != nil {
		return nil, -1, err
	}
	return out.Bytes(), 0, nil
}
