//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// runScript reemplaza el proceso por `sh <script> args...`, como el exec del
// dispatcher en shell: mismos descriptores, señales y código de salida.
func runScript(script string, args []string, extraEnv []string) {
	sh := findShell()
	argv := append([]string{"sh", script}, args...)
	if err := syscall.Exec(sh, argv, append(os.Environ(), extraEnv...)); err != nil {
		fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
		os.Exit(1)
	}
}

// runScriptStdin es runScript con una stdin ya leída: la deja en un archivo
// temporal ya borrado, la pone como descriptor 0 y reemplaza el proceso.
func runScriptStdin(script string, args []string, extraEnv []string, data []byte) {
	f, err := os.CreateTemp("", "git-review-go-stdin.")
	if err == nil {
		_ = os.Remove(f.Name())
		if _, err = f.Write(data); err == nil {
			_, err = f.Seek(0, 0)
		}
		if err == nil {
			err = syscall.Dup2(int(f.Fd()), 0)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
		os.Exit(1)
	}
	runScript(script, args, extraEnv)
}

// shellCmd lanza sh con estos argumentos.
func shellCmd(args ...string) *exec.Cmd {
	return exec.Command(findShell(), args...)
}

// execReplace sustituye el proceso, como el exec del verbo ui.
func execReplace(path string, args []string) {
	argv := append([]string{path}, args...)
	if err := syscall.Exec(path, argv, os.Environ()); err != nil {
		fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
		os.Exit(1)
	}
}

// shellPath es la ruta como la escribe el shell (`cd -P; pwd -P`).
func shellPath(p string) string { return p }

func noteShellDispatcher(string) {}

func rememberLibexec(string) {}
