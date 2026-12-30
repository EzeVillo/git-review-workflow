//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// shellCmd runs sh with these arguments.
func shellCmd(args ...string) *exec.Cmd {
	return exec.Command(findShell(), args...)
}

// execReplace becomes the program: same terminal, signals and exit code.
func execReplace(path string, args []string) error {
	return syscall.Exec(path, append([]string{path}, args...), os.Environ())
}

// ownGroup keeps the terminal's Ctrl+C away from the child.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// longPath: only Windows has short names.
func longPath(_, path string) string { return path }

// fileBusy: only Windows refuses to move or delete an open file.
func fileBusy(error) bool { return false }
