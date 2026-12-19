package main

// ui.go: `git review ui`. Resuelve $GIT_REVIEW_UI o git-review-ui en el PATH
// y lo ejecuta, como el verbo en shell. uname y brew se buscan en el PATH:
// las pruebas los falsean ahí. En Windows no hay exec: se lanza y se propaga
// el código.

import (
	"os"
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

func uiVerb(args []string) (outcome, error) {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--h") {
		return outcome{stdout: []byte(uiUsage)}, nil
	}
	ui := os.Getenv("GIT_REVIEW_UI")
	if ui == "" {
		ui = lookCommand("git-review-ui")
	} else {
		// Git Bash leaves a POSIX path (/c/..., /tmp/...).
		ui = nativePath(ui)
	}
	if ui == "" {
		return outcome{}, stopMsg("the git review terminal UI (git-review-ui) is not installed.\n" + uiHint())
	}
	return outcome{}, stopMsg("could not run " + ui + ": " + execReplace(ui, args).Error())
}

func uiHint() string {
	const (
		brew = "install it with: brew install EzeVillo/git-review-workflow/git-review-ui"
		win  = "install it on Windows: irm https://raw.githubusercontent.com/EzeVillo/git-review-workflow/main/web-install.ps1 -OutFile web-install.ps1; ./web-install.ps1 -WithUi"
		curl = "install it with: curl -fsSL https://raw.githubusercontent.com/EzeVillo/git-review-workflow/main/web-install.sh | GIT_REVIEW_WITH_UI=1 sh"
		rel  = "download it from https://github.com/EzeVillo/git-review-workflow/releases"
	)
	switch runtime.GOOS {
	case "darwin":
		return brew
	case "windows":
		return win
	case "linux":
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
