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

// gitCmd, en el binario de prueba, respeta un `git` sin extensión que esté
// primero en el PATH: es el envoltorio en sh con el que las pruebas hacen
// fallar un paso. Windows no lo ejecutaría solo, y LookPath lo saltea, así que
// la llamada pasa por sh.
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
