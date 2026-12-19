package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// git runs git and returns its stdout and exit code. Its stderr is dropped:
// the caller explains what failed. Use gitW when Git's own message is better.
func git(args ...string) ([]byte, int, error) {
	cmd := gitCmd(args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.Bytes(), exit.ExitCode(), nil
	}
	if err != nil {
		return nil, -1, err
	}
	return out.Bytes(), 0, nil
}

// findShell is the shell that runs the user's editor. Git for Windows ships
// one that is usually not on the PATH.
func findShell() string {
	if p, err := exec.LookPath("sh"); err == nil {
		return p
	}
	if out, err := gitCmd("--exec-path").Output(); err == nil {
		// <git>/mingw64/libexec/git-core -> <git>/usr/bin/sh.exe
		root := filepath.Join(strings.TrimSpace(string(out)), "..", "..", "..")
		if p := filepath.Join(root, "usr", "bin", "sh.exe"); isFile(p) {
			return p
		}
	}
	return "sh"
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}
