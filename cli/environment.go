package main

// environment.go: the GIT_* variables the command inherits. Git sets them for
// hooks and for aliases run from a linked worktree, and a developer can export
// them. They name this repository, so they must keep doing so after a verb
// moves to the worktree root.

import (
	"os"
	"path/filepath"
	"strings"
)

func anchorGitEnv() {
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	anchor := func(root string, keys ...string) {
		for _, k := range keys {
			if p := os.Getenv(k); p != "" && !gitPathAbs(p) {
				os.Setenv(k, filepath.ToSlash(filepath.Join(root, p)))
			}
		}
	}
	// Git reads these from the current directory…
	anchor(cwd, "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY")
	// …and these from the worktree root, where it moves first.
	root := ""
	for _, k := range []string{"GIT_INDEX_FILE", "GIT_SHALLOW_FILE", "GIT_GRAFT_FILE"} {
		if p := os.Getenv(k); p == "" || gitPathAbs(p) {
			continue
		}
		if root == "" {
			root = cwd
			if top, code, err := gitQuietCode("rev-parse", "--show-toplevel"); err == nil && code == 0 && top != "" {
				root = top
			}
		}
		anchor(root, k)
	}
}

// parseFormat reads the answer to rev-parse --show-object-format. A Git
// older than 2.28 does not know the option, echoes it, and only has SHA-1.
func parseFormat(answer string) string {
	if strings.HasPrefix(answer, "--") {
		return "sha1"
	}
	return answer
}
