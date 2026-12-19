//go:build !windows || !testhooks

package main

import "os/exec"

// gitCmd lanza el git del PATH. Todo proceso de git pasa por acá, así que
// también es el punto seguro donde se atiende una señal (signals.go).
func gitCmd(args ...string) *exec.Cmd {
	checkpoint()
	cmd := exec.Command("git", args...)
	if shielded() {
		ownGroup(cmd)
	}
	return cmd
}
