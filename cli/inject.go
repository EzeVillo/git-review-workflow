//go:build testhooks

package main

// inject.go is a test hook, only in the binary of `cli/build.sh --test`. A test asks
// for a file operation to fail or to wait (COMMENTS_INJECT_*), or to wait after it
// wrote its destination (RACE_DESTINATION). The hook compares the path and fires
// once.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

// errInjected: the caller reports it as a failure of that operation.
var errInjected = fmt.Errorf("injected")

// injectArgs: op is mv, cp or mktemp, with the arguments that the tool would get.
func injectArgs(op string, args ...string) error {
	return injectArgsTo(os.Stderr, op, args...)
}

// injectArgsTo writes the message of the tool to w.
func injectArgsTo(w io.Writer, op string, args ...string) error {
	checkpoint()
	root := os.Getenv("COMMENTS_INJECT_ROOT")
	if root == "" {
		return nil
	}
	if _, err := os.Lstat(root + "/" + op); err != nil {
		return nil
	}
	pattern := os.Getenv("COMMENTS_INJECT_PATTERN")
	for _, arg := range args {
		if !shellGlob(pattern, arg) {
			continue
		}
		// Creating the directory is what makes it fire once.
		if err := os.Mkdir(root+"/hit", 0o777); err != nil {
			return nil
		}
		_ = os.WriteFile(root+"/hit/argument", []byte(arg+"\n"), 0o666)
		switch os.Getenv("COMMENTS_INJECT_ACTION") {
		case "fail":
			fmt.Fprintln(w, "injected operation failure")
			return errInjected
		case "barrier":
			if err := waitBarrier(root); err != nil {
				fmt.Fprintln(w, "injected barrier not released")
				return errInjected
			}
			return nil
		default:
			fmt.Fprintln(w, "invalid injection action")
			return errInjected
		}
	}
	return nil
}

// injectAfterDestination waits on RACE_BARRIER, after the rename.
func injectAfterDestination(dest string) error {
	want := os.Getenv("RACE_DESTINATION")
	if want == "" || dest != want {
		return nil
	}
	dir := os.Getenv("RACE_BARRIER")
	if dir == "" {
		return nil
	}
	if err := waitBarrier(dir); err != nil {
		return errInjected
	}
	return nil
}

// waitBarrier reads the FIFO in a child process, so killing this one does not
// leave the test blocked when it writes the release.
func waitBarrier(dir string) error {
	timeout := 5
	if v := os.Getenv("COMMENTS_BARRIER_TIMEOUT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			timeout = n
		}
	}
	script := `timeout "$1" sh -c 'printf "ready\n" >"$1/ready"; read -r message <"$1/release" && [ "$message" = release ]' sh "$2"`
	cmd := shellCmd("-c", script, "sh", strconv.Itoa(timeout), dir)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return errInjected
	}
	return nil
}

// shellGlob is the pattern of a `case`: * and ? match slashes.
func shellGlob(pattern, value string) bool {
	return globMatch(pattern, filepath.ToSlash(value))
}

func globMatch(pat, s string) bool {
	for pat != "" {
		switch pat[0] {
		case '*':
			pat = pat[1:]
			if pat == "" {
				return true
			}
			for i := 0; i <= len(s); i++ {
				if globMatch(pat, s[i:]) {
					return true
				}
			}
			return false
		case '?':
			if s == "" {
				return false
			}
			pat, s = pat[1:], s[1:]
		case '[':
			class, rest, ok := globClass(pat)
			if !ok {
				if s == "" || s[0] != '[' {
					return false
				}
				pat, s = pat[1:], s[1:]
				continue
			}
			if s == "" || !classMatch(class, s[0]) {
				return false
			}
			pat, s = rest, s[1:]
		case '\\':
			if len(pat) < 2 || s == "" || s[0] != pat[1] {
				return false
			}
			pat, s = pat[2:], s[1:]
		default:
			if s == "" || s[0] != pat[0] {
				return false
			}
			pat, s = pat[1:], s[1:]
		}
	}
	return s == ""
}

// globClass returns what is inside [class] and the rest of the pattern.
func globClass(pat string) (class, rest string, ok bool) {
	i := 1
	if i < len(pat) && (pat[i] == '!' || pat[i] == '^') {
		i++
	}
	if i < len(pat) && pat[i] == ']' {
		i++
	}
	for i < len(pat) && pat[i] != ']' {
		i++
	}
	if i >= len(pat) {
		return "", "", false
	}
	return pat[1:i], pat[i+1:], true
}

func classMatch(class string, c byte) bool {
	neg := false
	if class != "" && (class[0] == '!' || class[0] == '^') {
		neg = true
		class = class[1:]
	}
	found := false
	for i := 0; i < len(class); i++ {
		if i+2 < len(class) && class[i+1] == '-' {
			if c >= class[i] && c <= class[i+2] {
				found = true
				break
			}
			i += 2
			continue
		}
		if class[i] == c {
			found = true
			break
		}
	}
	return found != neg
}

// injectWrappers are the operations that the test fakes and have not fired.
func injectWrappers() []string {
	root := os.Getenv("COMMENTS_INJECT_ROOT")
	if root == "" {
		return nil
	}
	if _, err := os.Lstat(root + "/hit"); err == nil {
		return nil
	}
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var ops []string
	for _, e := range ents {
		if name := e.Name(); name != "ready" && name != "release" && name != "hit" {
			ops = append(ops, name)
		}
	}
	return ops
}

func injectMatches(op string, args ...string) bool {
	for _, w := range injectWrappers() {
		if w != op {
			continue
		}
		for _, arg := range args {
			if shellGlob(os.Getenv("COMMENTS_INJECT_PATTERN"), arg) {
				return true
			}
		}
	}
	return false
}
