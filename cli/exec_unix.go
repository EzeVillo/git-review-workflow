//go:build !windows

package main

import (
	"bytes"
	"errors"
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

// runScriptStdin es runScript con una stdin ya leída. Lanza un hijo en vez de
// reemplazar el proceso: syscall no tiene dup2 en linux/arm64.
func runScriptStdin(script string, args []string, extraEnv []string, data []byte) {
	cmd := shellCmd(append([]string{script}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(data), os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), extraEnv...)
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		os.Exit(exit.ExitCode())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
		os.Exit(1)
	}
	os.Exit(0)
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

// ownGroup aparta al hijo del Ctrl+C de la terminal.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// shellPath es la ruta como la escribe el shell (`cd -P; pwd -P`).
func shellPath(p string) string { return p }

func noteShellDispatcher(string) {}

func rememberLibexec(string) {}
