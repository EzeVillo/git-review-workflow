package main

// ui.go: `git review ui`. Resuelve $GIT_REVIEW_UI o git-review-ui en el PATH
// y lo ejecuta, como el verbo en shell. uname y brew se buscan en el PATH:
// las pruebas los falsean ahí. En Windows no hay exec: se lanza y se propaga
// el código.

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const uiUsage = `usage: git review ui [<args>]

Hand off to the git-review-ui terminal UI. Resolved from $GIT_REVIEW_UI (a
direct path to the executable) or, failing that, git-review-ui on your PATH;
every other argument is passed through unchanged. Refuses with an install
hint on stderr if neither is found.
`

func runUI(target string, args []string) {
	logTag = "ui"
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--h") {
		logOutcome(nil)
		fmt.Print(uiUsage)
		os.Exit(0)
	}
	ui := os.Getenv("GIT_REVIEW_UI")
	if ui == "" {
		ui = lookCommand("git-review-ui")
	} else {
		// Git Bash deja la variable en POSIX (/c/…, /tmp/…). CreateProcess y
		// os.Stat quieren la forma nativa; el shell del verbo no.
		ui = nativePath(ui)
	}
	if ui != "" && canLaunch(ui) {
		logOutcome(nil)
		execReplace(ui, args)
	}
	if ui != "" {
		// Hay un candidato pero Go no lo puede lanzar (no existe, no es
		// ejecutable, o en Windows no es binario ni script). El exec del
		// verbo en shell imprime su propio error: volver antes de escribir.
		logOutcome(unsupported{"no se pudo ejecutar"})
		runScript(target, args, nil)
	}
	logOutcome(nil)
	fmt.Fprintln(os.Stderr, "error: the git review terminal UI (git-review-ui) is not installed.")
	fmt.Fprintln(os.Stderr, uiHint())
	os.Exit(1)
}

// canLaunch: en Unix, archivo regular con bit de ejecución. En Windows,
// binario o script con shebang (CreateProcess no honra el shebang; esos los
// lanza execReplace por sh). El resto lo ejecuta el verbo en shell.
func canLaunch(p string) bool {
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS != "windows" {
		return st.Mode()&0o111 != 0
	}
	if hasShebang(p) {
		return true
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".exe", ".cmd", ".bat", ".com":
		return true
	default:
		return false
	}
}

func uiHint() string {
	const (
		brew = "install it with: brew install EzeVillo/git-review-workflow/git-review-ui"
		win  = "install it on Windows: irm https://raw.githubusercontent.com/EzeVillo/git-review-workflow/main/web-install.ps1 -OutFile web-install.ps1; ./web-install.ps1 -WithUi"
		curl = "install it with: curl -fsSL https://raw.githubusercontent.com/EzeVillo/git-review-workflow/main/web-install.sh | GIT_REVIEW_WITH_UI=1 sh"
		rel  = "download it from https://github.com/EzeVillo/git-review-workflow/releases"
	)
	switch u := commandStdout("uname"); {
	case u == "Darwin":
		return brew
	case strings.HasPrefix(u, "MINGW"), strings.HasPrefix(u, "MSYS"), strings.HasPrefix(u, "CYGWIN"):
		return win
	case u == "Linux":
		if lookCommand("brew") != "" {
			return brew
		}
		return curl
	default:
		return rel
	}
}

// lookCommand es `command -v`: el primer archivo de ese nombre en el PATH.
// En Windows Go no ve el bit de ejecución de un script de Git Bash, así que
// alcanza con que exista y no sea un directorio.
func lookCommand(name string) string {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return ""
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		if isCommand(candidate) {
			return candidate
		}
		if runtime.GOOS == "windows" {
			for _, ext := range []string{".exe", ".cmd", ".bat"} {
				if isCommand(candidate + ext) {
					return candidate + ext
				}
			}
		}
	}
	return ""
}

func isCommand(p string) bool {
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return st.Mode()&0o111 != 0
}

func commandStdout(name string) string {
	p := lookCommand(name)
	if p == "" {
		return ""
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" && hasShebang(p) {
		cmd = shellCmd(p)
	} else {
		cmd = exec.Command(p)
	}
	cmd.Stderr = io.Discard
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\n")
}

func hasShebang(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 2)
	n, _ := f.Read(buf)
	return n == 2 && buf[0] == '#' && buf[1] == '!'
}
