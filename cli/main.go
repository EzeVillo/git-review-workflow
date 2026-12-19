// Prototipo: dispatcher de `git review`, `status --porcelain`, next/prev, save,
// continue, abort, finish, start / start --prepare (con red o --offline),
// `walkthrough draft`, `comments`, `config`, `list`, `clean`, `forget`,
// `preview`, `ui`, y `workspace open` con status, next, prev y diff, en Go.
// Ver EXPERIMENTO.md.
//
// El dispatcher resuelve el verbo y lo ejecuta directo, sin pasar por el
// dispatcher en shell. Lo que no cubre (ayuda, versión, otros usos de
// --expect-state, verbos inválidos) lo delega en el dispatcher en shell, que
// conserva sus mensajes.
//
// `status --porcelain` se resuelve en Go para los modos whole, walk y step
// (con reviewstep=tip), y next/prev para walk y ese mismo step. save, continue,
// abort y finish cubren esos mismos modos en el lugar. start y
// start --prepare también, con red en el fetch común o --offline en una rama
// local. compare abre el caso común en el checkout actual (whole, --step,
// --no-walk, --keys) y lanza --isolated y --workspace. `walkthrough draft`
// cubre el esqueleto y el --build del caso común (sin fetch: lee las refs que
// ya están). list, config y los subcomandos de comments también, salvo la
// ayuda y el editor. clean (también el cierre a un workspace) y forget cubren
// el caso común. Lo que no entra (reviewstep numérico, consultas de compare,
// --prepared) no escribe nada y ejecuta el verbo en shell.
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
	// --expect-state <token> next|prev|save|continue|abort|finish: lo que manda
	// la extensión. Otra forma de --expect-state la valida el dispatcher en shell.
	// finish no exporta el token al verbo: el dispatcher en shell lo comprueba
	// antes del exec, así que un fallo vuelve a ese dispatcher.
	if len(args) >= 3 && args[0] == "--expect-state" && stateToken.MatchString(args[1]) &&
		(isNav(args[2], args[3:]) || isSave(args[2], args[3:]) || isContinueVerb(args[2], args[3:]) || isAbort(args[2], args[3:]) || isFinish(args[2], args[3:])) {
		target := filepath.Join(libexec, "git-review-verbs", args[2])
		if isFile(target) {
			os.Unsetenv("GIT_REVIEW_EXPECT_STATE")
			os.Setenv("GIT_REVIEW_LIBEXEC", filepath.ToSlash(libexec))
			if isSave(args[2], args[3:]) {
				runSave(target, args[3:], args[1])
			}
			if isContinueVerb(args[2], args[3:]) {
				runContinue(target, args[3:], args[1])
			}
			if isAbort(args[2], args[3:]) {
				runAbort(target, args[1])
			}
			if isFinish(args[2], args[3:]) {
				runFinish(target, args[3:], args[1], libexec)
			}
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
				if headRejected(err) {
					if n, ok := notOnReview("", true); ok {
						exitNotReview(n)
					}
				}
				logOutcome(err)
				if err == nil {
					os.Stdout.Write(out)
					os.Exit(0)
				}
			}
			if isNav(args[0], args[1:]) {
				runNav(target, args[0], args[1:], "")
			}
			if isSave(args[0], args[1:]) {
				runSave(target, args[1:], "")
			}
			if isContinueVerb(args[0], args[1:]) {
				runContinue(target, args[1:], "")
			}
			if isAbort(args[0], args[1:]) {
				runAbort(target, "")
			}
			if isStart(args[0], args[1:]) {
				runStart(target, args[1:])
			}
			if isFinish(args[0], args[1:]) {
				runFinish(target, args[1:], "", libexec)
			}
			if isWalkDraft(args[0], args[1:]) {
				runDraft(target, args[1:])
			}
			if args[0] == "list" && len(args) == 2 && args[1] == "--porcelain" {
				out, err := listPorcelain()
				finishRead(out, err, target, args[1:])
			}
			if args[0] == "list" && len(args) == 1 {
				logTag = "list"
				runListHuman(target, args[1:])
			}
			if args[0] == "config" {
				logTag = "config"
				runConfig(target, args[1:])
			}
			if isCommentsAdd(args) {
				runCommentsAdd(target, args[1:])
			}
			if args[0] == "comments" {
				if kind, ctx, all, ok := commentsQuery(args[1:]); ok {
					// El verbo en shell lo exporta antes de leer: un clone parcial
					// no debe salir a buscar objetos prometidos.
					os.Setenv("GIT_NO_LAZY_FETCH", "1")
					var out []byte
					var err error
					if kind == "paths" {
						out, err = commentsPaths()
					} else {
						out, err = commentsStatus(ctx, all)
					}
					finishRead(out, err, target, args[1:])
				}
			}
			if isCommentsCommand(args) {
				runCommentsCommand(target, args[1:])
			}
			if args[0] == "clean" {
				logTag = "clean"
				runVerb(target, args[1:], cleanVerb(args[1:]))
			}
			if args[0] == "forget" {
				logTag = "forget"
				runVerb(target, args[1:], forgetVerb(args[1:]))
			}
			if args[0] == "preview" {
				logTag = "preview"
				runVerb(target, args[1:], previewVerb(args[1:]))
			}
			if args[0] == "compare" {
				runCompare(target, args[1:])
			}
			if args[0] == "workspace" {
				runWorkspace(target, args[1:])
			}
			if args[0] == "ui" {
				runUI(target, args[1:])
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
	var n notReview
	if errors.As(err, &n) {
		exitNotReview(n)
	}
	logOutcome(err)
	if err == nil {
		if res.statSHA != "" {
			cmd := gitCmd("--no-pager", "-c", "core.quotePath=false", "show", "--stat", "--format=", res.statSHA)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if serr := cmd.Run(); serr != nil {
				fmt.Fprintln(os.Stderr, "error: git-review-go: the cursor moved but the reply failed:", serr)
				os.Exit(1)
			}
		}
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

// resolveLibexec: el directorio del binario o, si lo lanzó el gancho de
// make-overlay.sh con una ruta fija, el del dispatcher en shell por el que
// responde (un symlink o un nombre del PATH, como $0).
func resolveLibexec() (string, error) {
	exe, err := os.Executable()
	if self := os.Getenv("GIT_REVIEW_GO_DISPATCHER"); self != "" {
		os.Unsetenv("GIT_REVIEW_GO_DISPATCHER")
		// En Windows el gancho deja C:\… (sin «/»). Igual es una ruta.
		if !strings.ContainsAny(self, `/\`) {
			if self, err = exec.LookPath(self); err != nil {
				return "", err
			}
		}
		noteShellDispatcher(self)
		exe, err = filepath.Abs(self)
	}
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	dir := filepath.Dir(exe)
	rememberLibexec(dir)
	return dir, nil
}

func shellDispatcher(libexec string) string {
	if p := filepath.Join(libexec, "git-review.sh"); isFile(p) {
		return p
	}
	return filepath.Join(libexec, "git-review")
}

// wroteError marca en el log un error de un verbo que ya había escrito.
type wroteError struct{ err error }

func (w wroteError) Error() string { return w.err.Error() }

// finishRead escribe la lectura o, sin haber escrito nada, ejecuta el verbo
// en shell. No vuelve.
func finishRead(out []byte, err error, target string, rest []string) {
	var n notReview
	if errors.As(err, &n) {
		exitNotReview(n)
	}
	logOutcome(err)
	if err == nil {
		_, _ = os.Stdout.Write(out)
		os.Exit(0)
	}
	runScript(target, rest, nil)
}

// logTag, si está, nombra el verbo en el log (`go: start`). El prefijo antes
// de los dos puntos no cambia: la paridad corta por ahí.
var logTag string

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
	var w wroteError
	var fb replyFallback
	tag := ""
	if logTag != "" {
		tag = logTag + ": "
	}
	if errors.As(err, &fb) {
		fmt.Fprintln(f, "go+reply-shell:", tag+fb.why) // save en Go, respuesta del shell
	} else if errors.As(err, &w) {
		fmt.Fprintln(f, "go-error:", tag+w.err.Error()) // Go ya había escrito: el error es suyo, sin shell
	} else if err != nil {
		fmt.Fprintln(f, "fallback:", tag+err.Error())
	} else if logTag != "" {
		fmt.Fprintln(f, "go:", logTag)
	} else {
		fmt.Fprintln(f, "go")
	}
}

// runVerb termina el proceso. err nil sale 0 con log `go`. verbExit ya imprimió
// el mensaje del shell (ayuda, uso, die) y también es `go`. notReview es el
// rechazo de preview fuera de review/*. saveFailure ya escribió (o git ya
// mostró su stderr) y no se vuelve a ejecutar el verbo. unsupported no escribió
// y cae al shell.
func runVerb(target string, args []string, err error) {
	var v verbExit
	if errors.As(err, &v) {
		logOutcome(nil)
		os.Exit(v.code)
	}
	var n notReview
	if errors.As(err, &n) {
		exitNotReview(n)
	}
	var f saveFailure
	if errors.As(err, &f) {
		logOutcome(wroteError{err})
		if f.msg != "" {
			fmt.Fprintln(os.Stderr, "error: "+f.msg)
		}
		if f.code <= 0 {
			f.code = 1
		}
		os.Exit(f.code)
	}
	if err != nil {
		logOutcome(err)
		runScript(target, args, nil)
	}
	logOutcome(nil)
	os.Exit(0)
}

// findShell: el sh de Git for Windows cuando no está en el PATH.
func findShell() string {
	if p, err := exec.LookPath("sh"); err == nil {
		return p
	}
	if out, err := gitCmd("--exec-path").Output(); err == nil {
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
	cmd := gitCmd(args...)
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

// runSave resuelve save en Go o, sin haber escrito nada, ejecuta el verbo en
// shell con el mismo token. No vuelve. Si el save ya se escribió y sólo la
// respuesta porcelain volvió al shell, el repo queda como está.
func runSave(target string, rest []string, expect string) {
	res, err := saveVerb(len(rest) == 1, expect)
	var n notReview
	if errors.As(err, &n) {
		exitNotReview(n)
	}
	var fb replyFallback
	if errors.As(err, &fb) {
		logOutcome(fb)
		os.Exit(0)
	}
	if err != nil && res.wrote {
		logOutcome(wroteError{err})
	} else {
		logOutcome(err)
	}
	if err == nil {
		os.Stdout.Write(res.stdout)
		os.Exit(0)
	}
	if res.wrote {
		var f saveFailure
		if errors.As(err, &f) {
			if f.msg != "" {
				fmt.Fprintln(os.Stderr, "error: "+f.msg)
			}
		} else {
			fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
			f.code = 1
		}
		if res.ctx != nil {
			res.ctx.cleanup()
		}
		os.Exit(f.code)
	}
	var env []string
	if expect != "" {
		env = []string{"GIT_REVIEW_EXPECT_STATE=" + expect}
	}
	runScript(target, rest, env)
}

// runDraft resuelve walkthrough draft en Go o, sin haber escrito nada, ejecuta
// el verbo en shell. No vuelve. Un rechazo de validación ya trae el texto y
// el código del shell (log go, salida 1). Si la escritura falló después de
// publicar la ref, no reejecuta.
func runDraft(target string, rest []string) {
	logTag = "walkthrough"
	res, err := draftVerb(rest)
	var dw draftWrote
	if errors.As(err, &dw) {
		res.wrote = true
	}
	if err != nil && res.wrote {
		logOutcome(wroteError{err})
	} else {
		logOutcome(err)
	}
	if err == nil {
		if len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
		}
		if len(res.stdout) > 0 {
			_, _ = os.Stdout.Write(res.stdout)
		}
		os.Exit(res.code)
	}
	if res.wrote {
		if len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
		}
		var f saveFailure
		if errors.As(err, &f) {
			if f.msg != "" {
				fmt.Fprintln(os.Stderr, "error: "+f.msg)
			}
		} else {
			fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
			f.code = 1
		}
		if f.code <= 0 {
			f.code = 1
		}
		os.Exit(f.code)
	}
	if draftStdin != nil {
		runScriptStdin(target, rest, nil, draftStdin)
	}
	runScript(target, rest, nil)
}

// runCompare resuelve compare en Go o, sin haber escrito nada, ejecuta el
// verbo en shell. No vuelve. El diffstat de --step va entre la línea ready
// y la cabecera, directo a la terminal, como en start.
func runCompare(target string, rest []string) {
	logTag = "compare"
	res, err := compareVerb(rest)
	var v verbExit
	if errors.As(err, &v) {
		logOutcome(nil)
		if len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
		}
		res.keepNote()
		os.Exit(v.code)
	}
	if err != nil && (res.wrote || res.retained != "") {
		logOutcome(wroteError{err})
	} else {
		logOutcome(err)
	}
	if err == nil {
		if len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
		}
		if len(res.lead) > 0 {
			_, _ = os.Stdout.Write(res.lead)
		}
		if res.statSHA != "" {
			cmd := gitCmd("--no-pager", "-c", "core.quotePath=false", "show", "--stat", "--format=", res.statSHA)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if serr := cmd.Run(); serr != nil {
				var exit *exec.ExitError
				code := 1
				if errors.As(serr, &exit) && exit.ExitCode() > 0 {
					code = exit.ExitCode()
				}
				os.Exit(code)
			}
		}
		_, _ = os.Stdout.Write(res.stdout)
		res.keepNote()
		os.Exit(res.code)
	}
	if res.wrote || res.retained != "" {
		var f saveFailure
		if errors.As(err, &f) {
			if f.msg != "" {
				fmt.Fprintln(os.Stderr, "error: "+f.msg)
			}
		} else {
			fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
			f.code = 1
		}
		if f.code <= 0 {
			f.code = 1
		}
		res.keepNote()
		os.Exit(f.code)
	}
	runScript(target, rest, nil)
}

// runStart resuelve start en Go o, sin haber escrito nada, ejecuta el verbo
// en shell. No vuelve. El diffstat de --step va entre la línea ready
// y la cabecera, directo a la terminal.
func runStart(target string, rest []string) {
	logTag = "start"
	res, err := startVerb(rest)
	var v verbExit
	if errors.As(err, &v) {
		logOutcome(nil)
		if len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
		}
		res.keepNote()
		os.Exit(v.code)
	}
	if err != nil && (res.wrote || res.retained != "") {
		logOutcome(wroteError{err})
	} else {
		logOutcome(err)
	}
	if err == nil {
		if len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
		}
		if len(res.lead) > 0 {
			_, _ = os.Stdout.Write(res.lead)
		}
		if res.statSHA != "" {
			cmd := gitCmd("--no-pager", "-c", "core.quotePath=false", "show", "--stat", "--format=", res.statSHA)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if serr := cmd.Run(); serr != nil {
				var exit *exec.ExitError
				code := 1
				if errors.As(serr, &exit) && exit.ExitCode() > 0 {
					code = exit.ExitCode()
				}
				os.Exit(code)
			}
		}
		_, _ = os.Stdout.Write(res.stdout)
		os.Exit(res.code)
	}
	if res.wrote || res.retained != "" {
		var f saveFailure
		if errors.As(err, &f) {
			if f.msg != "" {
				fmt.Fprintln(os.Stderr, "error: "+f.msg)
			}
		} else {
			fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
			f.code = 1
		}
		if f.code <= 0 {
			f.code = 1
		}
		res.keepNote()
		os.Exit(f.code)
	}
	runScript(target, rest, nil)
}

// runFinish resuelve finish en Go o, sin haber escrito nada, ejecuta el shell.
// No vuelve. Sin --expect-state el fallo corre el verbo. Con --expect-state
// corre el dispatcher en shell: el verbo finish no mira el token, y un guard
// vencido tiene que morir antes de escribir. Si ya escribió, imprime la nota
// que alcanzó a armar, el mensaje del shell y no lo reejecuta.
func runFinish(target string, rest []string, expect, libexec string) {
	res, err := finishVerb(rest, expect)
	// Un die del shell (nada que reanudar, --force suelto, journal ajeno) ya
	// imprimió su mensaje. No se reejecuta el verbo: el log queda en `go`.
	var v verbExit
	if errors.As(err, &v) {
		logOutcome(nil)
		os.Exit(v.code)
	}
	var n notReview
	if errors.As(err, &n) {
		exitNotReview(n)
	}
	if err != nil && res.wrote {
		logOutcome(wroteError{err})
	} else {
		logOutcome(err)
	}
	if err == nil {
		if len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
		}
		if len(res.stdout) > 0 {
			_, _ = os.Stdout.Write(res.stdout)
		}
		os.Exit(0)
	}
	if res.wrote {
		if len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
		}
		var f saveFailure
		if errors.As(err, &f) {
			if f.msg != "" {
				fmt.Fprintln(os.Stderr, "error: "+f.msg)
			}
		} else {
			fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
			f.code = 1
		}
		if res.ctx != nil {
			res.ctx.cleanup()
		}
		if f.code <= 0 {
			f.code = 1
		}
		os.Exit(f.code)
	}
	if expect != "" {
		args := append([]string{"--expect-state", expect, "finish"}, rest...)
		runScript(shellDispatcher(libexec), args, []string{"GIT_REVIEW_GO_INNER=1"})
	}
	runScript(target, rest, nil)
}

// runAbort resuelve abort en Go o, sin haber escrito nada, ejecuta el verbo
// en shell con el mismo token. No vuelve. Si ya tomó el lock y falla, imprime
// el mensaje del shell, suelta lo que alcanzó a escribir y no lo reejecuta.
func runAbort(target, expect string) {
	res, err := abortVerb(expect)
	var n notReview
	if errors.As(err, &n) {
		exitNotReview(n)
	}
	if err != nil && res.wrote {
		logOutcome(wroteError{err})
	} else {
		logOutcome(err)
	}
	if err == nil {
		_, _ = os.Stdout.Write(res.stdout)
		os.Exit(0)
	}
	if res.wrote {
		var f saveFailure
		if errors.As(err, &f) {
			if f.msg != "" {
				fmt.Fprintln(os.Stderr, "error: "+f.msg)
			}
		} else {
			fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
			f.code = 1
		}
		if res.ctx != nil {
			res.ctx.cleanup()
		}
		if f.code <= 0 {
			f.code = 1
		}
		os.Exit(f.code)
	}
	env := []string(nil)
	if expect != "" {
		env = []string{"GIT_REVIEW_EXPECT_STATE=" + expect}
	}
	runScript(target, nil, env)
}

// runContinue resuelve continue en Go o, sin haber escrito nada, ejecuta el
// verbo en shell con el mismo token. No vuelve. El diffstat de un step va
// entre la línea "resumed review" y la cabecera, directo a la terminal.
func runContinue(target string, rest []string, expect string) {
	branch, porcelain, _ := isContinue("continue", rest)
	res, err := continueVerb(porcelain, expect, branch)
	var n notReview
	if errors.As(err, &n) {
		exitNotReview(n)
	}
	var v verbExit
	if errors.As(err, &v) {
		logOutcome(nil)
		if len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
		}
		res.keepNote()
		os.Exit(v.code)
	}
	var fb replyFallback
	if errors.As(err, &fb) {
		logOutcome(fb)
		os.Exit(0)
	}
	if err != nil && (res.wrote || res.retained != "") {
		logOutcome(wroteError{err})
	} else {
		logOutcome(err)
	}
	if err == nil {
		if len(res.lead) > 0 {
			_, _ = os.Stdout.Write(res.lead)
		}
		if res.statSHA != "" {
			cmd := gitCmd("--no-pager", "-c", "core.quotePath=false", "show", "--stat", "--format=", res.statSHA)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if serr := cmd.Run(); serr != nil {
				var exit *exec.ExitError
				code := 1
				if errors.As(serr, &exit) && exit.ExitCode() > 0 {
					code = exit.ExitCode()
				}
				os.Exit(code)
			}
		}
		_, _ = os.Stdout.Write(res.stdout)
		res.keepNote()
		os.Exit(0)
	}
	if res.wrote || res.retained != "" {
		var f saveFailure
		if errors.As(err, &f) {
			if f.msg != "" {
				fmt.Fprintln(os.Stderr, "error: "+f.msg)
			}
		} else {
			fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
			f.code = 1
		}
		if res.ctx != nil {
			res.ctx.cleanup()
		}
		res.keepNote()
		if f.code <= 0 {
			f.code = 1
		}
		os.Exit(f.code)
	}
	env := []string(nil)
	if expect != "" {
		env = []string{"GIT_REVIEW_EXPECT_STATE=" + expect}
	}
	runScript(target, rest, env)
}
