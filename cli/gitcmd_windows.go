//go:build windows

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

// gitCmd lanza git como lo encontraría el sh de Git for Windows. LookPath de
// Go sólo ve nombres con extensión de PATHEXT, así que saltea un `git` sin
// extensión (un envoltorio en sh, como el que ponen las pruebas para inyectar
// fallas) y llama directo al git.exe que sigue en el PATH. El shell, en
// cambio, ejecuta ese envoltorio. Si el primer `git` del PATH es un archivo
// sin extensión, la llamada pasa por sh y es sh quien lo busca.
func gitCmd(args ...string) *exec.Cmd {
	gitWrapOnce.Do(func() { gitWrapped = firstGitIsScript() })
	if !gitWrapped {
		return exec.Command("git", args...)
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
