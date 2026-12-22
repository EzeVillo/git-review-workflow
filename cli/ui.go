package main

// ui.go: `git review ui` runs $GIT_REVIEW_UI, or git-review-ui from the PATH.
// Windows has no exec: there it waits for it and returns its exit code.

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
		return outcome{}, stopMsg("the git review terminal UI (git-review-ui) is not installed.\n" + uiHint(runtime.GOOS, func() bool { return lookCommand("brew") != "" }))
	}
	return outcome{}, stopMsg("could not run " + ui + ": " + execReplace(ui, args).Error())
}

func uiHint(goos string, brewFound func() bool) string {
	const (
		brew = "install it with: brew install EzeVillo/git-review-workflow/git-review-ui"
		win  = "install it on Windows: irm https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.ps1 -OutFile web-install.ps1; ./web-install.ps1 -WithUi"
		curl = "install it with: curl -fsSL https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.sh | GIT_REVIEW_WITH_UI=1 sh"
		rel  = "download it from https://github.com/EzeVillo/git-review-workflow/releases"
	)
	switch goos {
	case "darwin":
		return brew
	case "windows":
		return win
	case "linux":
		if brewFound() {
			return brew
		}
		return curl
	default:
		return rel
	}
}

// lookCommand finds the first file with that name in PATH. On Windows, Go does not
// see the execution bit of a Git Bash script, so any file will do.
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
