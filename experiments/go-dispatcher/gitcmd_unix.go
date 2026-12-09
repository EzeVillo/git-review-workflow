//go:build !windows

package main

import "os/exec"

// gitCmd lanza el git del PATH, envoltorios en sh incluidos.
func gitCmd(args ...string) *exec.Cmd {
	return exec.Command("git", args...)
}
