package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// shellFallback es el único camino a un script de shell. err ya es
// unsupported (o legacyStep, que se rechaza aquí sin shell) y queda en el
// log antes de ejecutar.
func shellFallback(err error, script string, args []string, extraEnv []string) {
	var leg legacyStep
	if errorsAsLegacy(err, &leg) {
		exitLegacy(leg)
	}
	var u unsupported
	if !errors.As(err, &u) {
		fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
		os.Exit(1)
	}
	requireScript(u, script)
	logOutcome(err)
	runScript(script, args, extraEnv)
}

func shellFallbackStdin(err error, script string, args []string, extraEnv []string, data []byte) {
	var leg legacyStep
	if errorsAsLegacy(err, &leg) {
		exitLegacy(leg)
	}
	var u unsupported
	if !errors.As(err, &u) {
		fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
		os.Exit(1)
	}
	requireScript(u, script)
	logOutcome(err)
	runScriptStdin(script, args, extraEnv, data)
}

func errorsAsLegacy(err error, leg *legacyStep) bool {
	return errors.As(err, leg)
}

// dispatch resuelve la invocación en Go. El shell sólo corre desde
// shellFallback, con el unsupported ya anotado en el log.
func dispatch(args []string) {
	libexec, err := resolveLibexec()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: git-review-go: cannot resolve its own directory:", err)
		os.Exit(1)
	}
	os.Unsetenv("GIT_REVIEW_EXPECT_STATE")
	os.Setenv("GIT_REVIEW_LIBEXEC", filepath.ToSlash(libexec))

	expect := ""
	if len(args) > 0 && args[0] == "--expect-state" {
		if len(args) < 3 {
			logOutcome(nil)
			fmt.Fprintln(os.Stderr, "error: --expect-state requires a token and a command")
			os.Exit(1)
		}
		if !validToken(args[1]) {
			logOutcome(nil)
			fmt.Fprintln(os.Stderr, "error: invalid expected review state")
			os.Exit(1)
		}
		expect = args[1]
		args = args[2:]
	}
	if expect == "" {
		first := ""
		if len(args) > 0 {
			first = args[0]
		}
		switch first {
		case "-h", "--h", "":
			logOutcome(nil)
			fmt.Fprint(os.Stdout, dispatcherUsage)
			os.Exit(0)
		case "-V", "--version":
			logOutcome(nil)
			fmt.Println(cliVersion)
			os.Exit(0)
		}
	}
	if len(args) == 0 {
		notCommand("")
	}
	verb := args[0]
	if strings.Contains(verb, "/") || strings.HasPrefix(verb, ".") || verb == "" {
		notCommand(verb)
	}
	rest := args[1:]
	// workspace se retiró aunque el verbo siga en el oráculo. Cualquier otro
	// archivo ejecutable sigue siendo un comando (dispatcher.bats arma echoer).
	target := filepath.Join(libexec, "git-review-verbs", verb)
	if verb == "workspace" || !goVerb(verb) && !isExecutable(target) {
		notCommand(verb)
	}
	special := tokenToVerb(verb, rest)
	if expect != "" && !special {
		checkDispatchGuard(expect)
	}
	if expect != "" && special {
		os.Setenv("GIT_REVIEW_EXPECT_STATE", expect)
	} else {
		os.Unsetenv("GIT_REVIEW_EXPECT_STATE")
	}
	route(verb, rest, expect, special, target, libexec)
}

// goVerb: los verbos que route implementa. Existen aunque el binario esté solo,
// sin git-review-verbs/ al lado, que es como se distribuye.
func goVerb(verb string) bool {
	switch verb {
	case "start", "compare", "walkthrough", "comments", "next", "prev", "save", "continue",
		"abort", "finish", "status", "list", "config", "clean", "forget", "preview", "ui":
		return true
	}
	return false
}

// requireScript corta un fallback sin script al que volver: con el binario solo,
// sh diría que no puede abrir un archivo que el usuario no conoce.
func requireScript(u unsupported, script string) {
	if _, err := os.Stat(script); err != nil {
		logOutcome(nil)
		fmt.Fprintf(os.Stderr, "error: git review cannot handle this state yet: %s\n", u.why)
		os.Exit(1)
	}
}

func notCommand(verb string) {
	logOutcome(nil)
	fmt.Fprintf(os.Stderr, "error: '%s' is not a git review command. See 'git review -h'.\n", verb)
	os.Exit(1)
}

func isExecutable(p string) bool {
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return st.Mode()&0o111 != 0
}

// tokenToVerb: los verbos que el dispatcher en shell ejecuta sin comprobar el
// guard él mismo. save:1 sólo si el argumento es --porcelain; -h cae al guard.
func tokenToVerb(verb string, rest []string) bool {
	switch verb {
	case "next", "prev", "continue":
		return true
	case "abort":
		return len(rest) == 0
	case "save":
		if len(rest) == 0 {
			return true
		}
		return len(rest) == 1 && rest[0] == "--porcelain"
	default:
		return false
	}
}

func expectEnv(expect string, special bool) []string {
	if expect != "" && special {
		return []string{"GIT_REVIEW_EXPECT_STATE=" + expect}
	}
	return nil
}

// checkDispatchGuard es review_guard_capture del dispatcher. Un rev-parse que
// falla deja el fatal de git y sale 1; fuera de review/* sale 4.
func checkDispatchGuard(expect string) {
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
		os.Exit(1)
	}
	if code != 0 {
		os.Exit(code)
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != 2 || lines[0] == "" {
		os.Exit(1)
	}
	cur, _, _ := gitQuietCode("symbolic-ref", "--quiet", "--short", "HEAD")
	if !strings.HasPrefix(cur, "review/") {
		fmt.Fprintln(os.Stderr, "error: review state changed")
		os.Exit(4)
	}
	head := "unborn"
	if h, hcode, herr := gitQuietCode("rev-parse", "--verify", "HEAD"); herr == nil && hcode == 0 && h != "" {
		head = h
	}
	cfg, cerr := loadConfig()
	if cerr != nil {
		os.Exit(1)
	}
	r := &review{gitdir: lines[0], format: lines[1], head: head, cur: cur, cfg: cfg}
	token, terr := r.guardToken()
	if terr != nil {
		os.Exit(1)
	}
	if token != expect {
		fmt.Fprintln(os.Stderr, "error: review state changed")
		os.Exit(4)
	}
}

func route(verb string, rest []string, expect string, special bool, target, libexec string) {
	env := expectEnv(expect, special)
	switch verb {
	case "start":
		logTag = "start"
		if hit, ok := startUsageScreen(rest); ok {
			emitUsage(hit)
		}
		runStart(target, rest)
	case "compare":
		runCompare(target, rest)
	case "walkthrough":
		logTag = "walkthrough"
		if hit, ok := walkUsageScreen(rest); ok {
			emitUsage(hit)
		}
		runDraft(target, rest)
	case "comments":
		logTag = "comments"
		if hit, ok := commentsTop(rest); ok {
			emitUsage(hit)
		}
		routeComments(target, rest)
	case "next", "prev":
		logTag = verb
		if hit, ok := navUsageScreen(verb, rest); ok {
			emitUsage(hit)
		}
		nav := []string(nil)
		for _, a := range rest {
			if a == "--porcelain" {
				nav = []string{"--porcelain"}
				break
			}
		}
		runNav(target, verb, nav, expect)
	case "save":
		logTag = "save"
		if hit, ok := saveUsageScreen(rest); ok {
			emitUsage(hit)
		}
		saveRest := []string(nil)
		for _, a := range rest {
			if a == "--porcelain" {
				saveRest = []string{"--porcelain"}
				break
			}
		}
		runSave(target, saveRest, expect)
	case "continue":
		logTag = "continue"
		if hit, ok := continueUsageScreen(rest); ok {
			emitUsage(hit)
		}
		if isContinueVerb(verb, rest) {
			runContinue(target, rest, expect)
		}
		shellFallback(unsupported{"argumentos de continue"}, target, rest, env)
	case "abort":
		logTag = "abort"
		if hit, ok := abortUsageScreen(rest); ok {
			emitUsage(hit)
		}
		runAbort(target, expect)
	case "finish":
		logTag = "finish"
		if hit, ok := finishUsageScreen(rest); ok {
			emitUsage(hit)
		}
		if _, ok := parseFinish(rest); ok {
			runFinish(target, rest, expect, libexec)
		}
		shellFallback(unsupported{"argumentos de finish"}, target, rest, nil)
	case "status":
		runStatus(target, rest)
	case "list":
		logTag = "list"
		if hit, ok := listUsageScreen(rest); ok {
			emitUsage(hit)
		}
		if len(rest) > 0 && rest[0] == "--porcelain" {
			out, err := listPorcelain()
			finishRead(out, err, target, rest)
		}
		runListHuman(target, nil)
	case "config":
		logTag = "config"
		if hit, ok := configUsageScreen(rest); ok {
			emitUsage(hit)
		}
		runConfig(target, rest)
	case "clean":
		logTag = "clean"
		runVerb(target, rest, cleanVerb(rest))
	case "forget":
		logTag = "forget"
		runVerb(target, rest, forgetVerb(rest))
	case "preview":
		logTag = "preview"
		runVerb(target, rest, previewVerb(rest))
	case "ui":
		runUI(target, rest)
	default:
		shellFallback(unsupported{"verbo " + verb}, target, rest, env)
	}
}

// routeComments conserva el orden del dispatcher anterior: add, las lecturas
// porcelain y el resto de subcomandos. Lo que no entra vuelve al shell.
func routeComments(target string, rest []string) {
	args := append([]string{"comments"}, rest...)
	if isCommentsAdd(args) {
		runCommentsAdd(target, rest)
	}
	if kind, ctx, all, ok := commentsQuery(rest); ok {
		os.Setenv("GIT_NO_LAZY_FETCH", "1")
		var out []byte
		var err error
		if kind == "paths" {
			out, err = commentsPaths()
		} else {
			out, err = commentsStatus(ctx, all)
		}
		finishRead(out, err, target, rest)
	}
	if isCommentsCommand(args) {
		runCommentsCommand(target, rest)
	}
	shellFallback(unsupported{"argumentos de comments"}, target, rest, nil)
}
