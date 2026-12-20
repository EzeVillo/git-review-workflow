//go:build !windows || !testhooks

package main

import "os/exec"

// gitCmd is how every git process starts, so it is also the safe point where a
// signal is attended (signals.go).
func gitCmd(args ...string) *exec.Cmd {
	checkpoint()
	cmd := exec.Command("git", args...)
	if shielded() {
		ownGroup(cmd)
	}
	return cmd
}
