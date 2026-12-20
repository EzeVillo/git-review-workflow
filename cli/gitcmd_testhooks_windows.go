//go:build windows && testhooks

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

var (
	gitWrapOnce sync.Once
	gitWrapped  bool
)

// gitCmd, in the test binary, honors a `git` without extension that is first in
// PATH: the sh wrapper that the tests use to make a step fail. Windows would not
// run it, and LookPath skips it.
func gitCmd(args ...string) *exec.Cmd {
	checkpoint()
	gitWrapOnce.Do(func() { gitWrapped = firstGitIsScript() })
	if !gitWrapped {
		cmd := exec.Command("git", args...)
		if shielded() {
			ownGroup(cmd)
		}
		return cmd
	}
	return shellCmd(append([]string{"-c", `exec git "$@"`, "git"}, args...)...)
}

func firstGitIsScript() bool {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		if st, err := os.Stat(filepath.Join(dir, "git")); err == nil && st.Mode().IsRegular() {
			return true
		}
		if st, err := os.Stat(filepath.Join(dir, "git.exe")); err == nil && st.Mode().IsRegular() {
			return false
		}
	}
	return false
}
