package main

// doctor.go: `git review doctor` lists every git-review that git can find, in
// the order git looks for them: its exec-path, then each PATH directory. On
// Windows git tries git-review.exe and then git-review in each directory, and
// never a .cmd. It says which copy runs, its version and how it was installed.
// Two installs through different channels do not know about each other, and
// only the first one on the PATH runs.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const doctorUsage = `usage: git review doctor

List every git-review that git can find, in the order it looks for them, with
the version and the install method of each, and say which one git review runs.
Exits 0 when git review runs this binary and no other copy is on the PATH.
Otherwise it says what to remove and exits 1.
`

const (
	uninstallPS1 = "irm https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-uninstall.ps1 | iex"
	uninstallSh  = "curl -fsSL https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-uninstall.sh | sh"
)

type foundCopy struct {
	path    string
	channel string // npm, Homebrew, installer, git exec-path, or empty
	version string
	self    bool // it runs this binary
}

func doctorScreen(rest []string) (usageHit, bool) {
	if len(rest) == 0 {
		return usageHit{}, false
	}
	switch rest[0] {
	case "-h", "--h":
		return helpHit(doctorUsage)
	default:
		return usageErr("unexpected argument "+rest[0], doctorUsage)
	}
}

func doctorVerb() (outcome, error) {
	self := ""
	if exe, err := os.Executable(); err == nil {
		self = exe
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			self = real
		}
	}
	execPath := ""
	if out, code, err := gitQuietCode("--exec-path"); err == nil && code == 0 {
		execPath = filepath.FromSlash(out)
	}
	var copies []foundCopy
	for _, dir := range searchDirs(execPath, os.Getenv("PATH")) {
		p := gitPick(dir)
		if p == "" {
			continue
		}
		c := foundCopy{path: p, channel: copyChannel(p, execPath), self: runsSelf(p, self)}
		if c.self {
			c.version = cliVersion
		} else {
			c.version = copyVersion(p)
		}
		copies = append(copies, c)
	}
	text, ok := doctorReport(self, copies, runtime.GOOS)
	o := outcome{stdout: []byte(text)}
	if !ok {
		o.code = 1
	}
	return o, nil
}

// searchDirs are the directories git looks in, in its order and once each.
func searchDirs(execPath, path string) []string {
	var dirs []string
	var seen []os.FileInfo
	for _, d := range append([]string{execPath}, filepath.SplitList(path)...) {
		if d == "" {
			continue
		}
		st, err := os.Stat(d)
		if err != nil || !st.IsDir() {
			continue
		}
		dup := false
		for _, s := range seen {
			if os.SameFile(s, st) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		seen = append(seen, st)
		dirs = append(dirs, d)
	}
	return dirs
}

// gitPick is the file git would run for `git review` in dir, or "".
func gitPick(dir string) string {
	if runtime.GOOS == "windows" {
		for _, name := range []string{"git-review.exe", "git-review"} {
			if p := filepath.Join(dir, name); isFile(p) {
				return p
			}
		}
		return ""
	}
	if p := filepath.Join(dir, "git-review"); isCommand(p) {
		return p
	}
	return ""
}

// npmPackage is the npm/ folder of the git-review-workflow package that p
// launches, or "". npm links the launcher on Unix and writes a shim beside
// node_modules on Windows.
func npmPackage(p string) string {
	const tail = "/node_modules/git-review-workflow/npm/git-review"
	if target, err := os.Readlink(p); err == nil && strings.HasSuffix(filepath.ToSlash(target), tail) {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Dir(real)
		}
	}
	if real, err := filepath.EvalSymlinks(p); err == nil && strings.HasSuffix(filepath.ToSlash(real), tail) {
		return filepath.Dir(real)
	}
	dir := filepath.Join(filepath.Dir(p), "node_modules", "git-review-workflow", "npm")
	if isFile(filepath.Join(dir, "git-review")) {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return real
		}
		return dir
	}
	return ""
}

func copyChannel(p, execPath string) string {
	if npmPackage(p) != "" {
		return "npm"
	}
	real := p
	if r, err := filepath.EvalSymlinks(p); err == nil {
		real = r
	}
	if strings.Contains(filepath.ToSlash(real), "/Cellar/") {
		return "Homebrew"
	}
	dir := filepath.Dir(p)
	for _, home := range homeDirs() {
		if sameDir(dir, filepath.Join(home, ".local", "bin")) {
			return "installer"
		}
	}
	if execPath != "" && sameDir(dir, execPath) {
		return "git exec-path"
	}
	return ""
}

// homeDirs: the PowerShell installer uses the profile folder and the sh one
// $HOME, which Git Bash can point elsewhere.
func homeDirs() []string {
	var homes []string
	if h, err := os.UserHomeDir(); err == nil {
		homes = append(homes, h)
	}
	if h := os.Getenv("HOME"); h != "" {
		homes = append(homes, nativePath(h))
	}
	return homes
}

// runsSelf: p is this binary, or the npm launcher of the package it is in.
func runsSelf(p, self string) bool {
	if self == "" {
		return false
	}
	a, err1 := os.Stat(p)
	b, err2 := os.Stat(self)
	if err1 == nil && err2 == nil && os.SameFile(a, b) {
		return true
	}
	pkg := npmPackage(p)
	return pkg != "" && sameDir(filepath.Join(pkg, "binaries"), filepath.Dir(self))
}

// copyVersion asks another copy for its version, or answers "".
func copyVersion(p string) string {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(p), ".exe") {
		if !hasShebang(p) {
			return ""
		}
		cmd = shellCmd(filepath.ToSlash(p), "--version")
		// The npm shim calls sed and dirname. Git puts the folder of its sh on
		// the PATH of what it runs; from PowerShell or cmd it is not there.
		if sh := findShell(); filepath.IsAbs(sh) {
			cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(sh)+string(os.PathListSeparator)+os.Getenv("PATH"))
		}
	} else {
		cmd = exec.Command(p, "--version")
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	// A child that keeps the pipe open must not hold the report.
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return ""
	}
	timer := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
	err := cmd.Wait()
	timer.Stop()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out.String()), "\n")
	return strings.TrimSpace(line)
}

func removeHint(c foundCopy, goos string) string {
	switch c.channel {
	case "npm":
		return "npm uninstall -g git-review-workflow"
	case "Homebrew":
		return "brew uninstall git-review-workflow"
	case "installer":
		if goos == "windows" {
			return uninstallPS1
		}
		return uninstallSh
	}
	return "delete " + c.path
}

// doctorReport writes the answer. ok means git review runs this binary and
// nothing else is on the PATH.
func doctorReport(self string, copies []foundCopy, goos string) (string, bool) {
	var b strings.Builder
	where := self
	if where == "" {
		where = "an unknown path"
	}
	fmt.Fprintf(&b, "git review %s at %s\n", cliVersion, where)
	if len(copies) == 0 {
		b.WriteString("\ngit finds no git-review on the PATH, so git review does not run.\n")
		b.WriteString("Add the folder of this binary to your PATH.\n")
		return b.String(), false
	}
	b.WriteString("\nCopies of git-review, in the order git looks for them:\n")
	width := 0
	for _, c := range copies {
		width = max(width, len(c.path))
	}
	vwidth := 0
	for _, c := range copies {
		vwidth = max(vwidth, len(shownVersion(c.version)))
	}
	for i, c := range copies {
		mark := " "
		if i == 0 {
			mark = "*"
		}
		line := fmt.Sprintf("  %s %-*s  %-*s  %s", mark, width, c.path, vwidth, shownVersion(c.version), c.channel)
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	b.WriteString("  (* runs for git review)\n")
	runs := copies[0]
	if runs.self && len(copies) == 1 {
		b.WriteString("\ngit review runs this binary, and it is the only copy on the PATH.\n")
		return b.String(), true
	}
	b.WriteString("\n")
	if !runs.self {
		fmt.Fprintf(&b, "warning: git review runs %s (%s), not this binary.\n", runs.path, describe(runs))
	}
	if len(copies) > 1 {
		b.WriteString("warning: only the first copy runs, and updating one install does not update the others.\n")
	}
	// Keep the copy that runs this binary; if none does, the one that runs.
	keep := 0
	for i, c := range copies {
		if c.self {
			keep = i
			break
		}
	}
	var hints []string
	for i, c := range copies {
		if i == keep {
			continue
		}
		h := removeHint(c, goos)
		dup := false
		for _, seen := range hints {
			if seen == h {
				dup = true
			}
		}
		if !dup {
			hints = append(hints, h)
		}
	}
	if len(hints) > 0 {
		fmt.Fprintf(&b, "To keep only %s, remove the others:\n", copies[keep].path)
		for _, h := range hints {
			b.WriteString("  " + h + "\n")
		}
	} else if !runs.self {
		b.WriteString("Put the folder of this binary before it on your PATH.\n")
	}
	return b.String(), false
}

func shownVersion(v string) string {
	if v == "" {
		return "?"
	}
	return v
}

func describe(c foundCopy) string {
	v := "version unknown"
	if c.version != "" {
		v = c.version
	}
	if c.channel == "" {
		return v
	}
	return v + ", " + c.channel
}
