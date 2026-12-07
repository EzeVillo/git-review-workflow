//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// runScript: Windows no tiene exec, así que lanza `sh <script> args...` con la
// misma entrada y salida y termina con su código.
func runScript(script string, args []string, extraEnv []string) {
	cmd := exec.Command(findShell(), append([]string{script}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), extraEnv...)
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.ExitCode())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
		os.Exit(1)
	}
	os.Exit(0)
}
