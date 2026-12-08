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

// shellCmd lanza sh con estos argumentos.
func shellCmd(args ...string) *exec.Cmd {
	return exec.Command(findShell(), args...)
}
