package main

// gitrun.go: the ways of running Git. They differ in where its output and its
// errors go, and in which repository it works on.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

// gitLive lets Git talk to the terminal.
func gitLive(args ...string) error {
	cmd := gitCmd(args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return gitResult(cmd)
}

// gitNoOut lets only its errors through.
func gitNoOut(args ...string) error {
	cmd := gitCmd(args...)
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	return gitResult(cmd)
}

// gitResult turns the exit code into an error that does not print anything:
// Git already said what happened.
func gitResult(cmd *exec.Cmd) error {
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return saveFailure{code: exit.ExitCode()}
	}
	if err != nil {
		return saveFailure{msg: err.Error(), code: 1}
	}
	return nil
}

// gitExit is for commands that answer with their exit code.
func gitExit(args ...string) (int, error) {
	cmd := gitCmd(args...)
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return -1, err
}

func gitBytes(args ...string) ([]byte, error) {
	cmd := gitCmd(args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func gitConfig(key, value string) error {
	_, err := gitW(nil, "config", key, value)
	return err
}

// gitSeen returns the output and lets the errors through.
func gitSeen(args ...string) (string, error) {
	cmd := gitCmd(args...)
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", err
	}
	return strings.TrimRight(out.String(), "\r\n"), nil
}

// gitQuietCode returns the output and the exit code, without the errors.
func gitQuietCode(args ...string) (string, int, error) {
	cmd := gitCmd(args...)
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	err := cmd.Run()
	text := strings.TrimRight(out.String(), "\r\n")
	if err == nil {
		return text, 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return text, exit.ExitCode(), nil
	}
	return "", -1, err
}

func gitStdinOut(stdin string, args ...string) (string, error) {
	cmd := gitCmd(args...)
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", err
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func objectType(oid string) string {
	cmd := gitCmd("cat-file", "-t", oid)
	cmd.Env = append(withoutEnv("GIT_NO_LAZY_FETCH"), "GIT_NO_LAZY_FETCH=1")
	cmd.Stderr = io.Discard
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\n")
}

func refExists(ref string) (bool, error) {
	_, code, err := git("show-ref", "--verify", "--quiet", ref)
	if err != nil {
		return false, err
	}
	return code == 0, nil
}

// ── Environment ─────────────────────────────────────────────────────────────

func withoutEnv(keys ...string) []string {
	drop := map[string]bool{}
	for _, k := range keys {
		drop[k] = true
	}
	var out []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if !drop[k] {
			out = append(out, e)
		}
	}
	return out
}

// undatedEnv makes Git date a commit now, also when the caller fixed the dates
// of its own commits.
func undatedEnv(env []string) []string {
	var out []string
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		if k != "GIT_AUTHOR_DATE" && k != "GIT_COMMITTER_DATE" {
			out = append(out, e)
		}
	}
	return append(out, "GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE=")
}

// commitNow is a commit-tree that does not inherit the dates of the caller.
func commitNow(args ...string) (string, error) {
	return repoAt{env: undatedEnv(os.Environ())}.git(args...)
}

// localRepoEnv is what `git rev-parse --local-env-vars` lists: the variables
// that tie a process to one repository.
var localRepoEnv = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	"GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE",
	"GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
	"GIT_SHALLOW_FILE", "GIT_COMMON_DIR",
}

// ── Another repository ──────────────────────────────────────────────────────

// repoAt runs Git in another repository or worktree.
type repoAt struct {
	dir string
	env []string
}

// enter is the checkout at dir, without the variables that name this one.
func enter(dir string) repoAt { return repoAt{dir: dir, env: withoutEnv(localRepoEnv...)} }

func (r repoAt) cmd(args ...string) *exec.Cmd {
	cmd := gitCmd(args...)
	cmd.Dir, cmd.Env = r.dir, append([]string{}, r.env...)
	return cmd
}

// git returns the output and lets the errors through.
func (r repoAt) git(args ...string) (string, error) {
	cmd := r.cmd(args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", saveFailure{code: 1}
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// plumb is git without the hooks of the repository.
func (r repoAt) plumb(args ...string) (string, error) {
	return r.git(append([]string{"-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false"}, args...)...)
}

// try returns the output and the exit code, without the errors.
func (r repoAt) try(args ...string) (string, int) {
	cmd := r.cmd(args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return strings.TrimRight(out.String(), "\n"), exit.ExitCode()
	}
	if err != nil {
		return "", -1
	}
	return strings.TrimRight(out.String(), "\n"), 0
}

// get is a value of its own configuration.
func (r repoAt) get(key string) string {
	v, _ := r.try("config", "--local", "--get", key)
	return v
}

// insideRepo: dir belongs to some repository.
func insideRepo(dir string) bool {
	_, code := enter(dir).try("rev-parse", "--git-dir")
	return code == 0
}

func sameDir(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

func gitPathAbs(p string) bool {
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return true
	}
	return len(p) >= 3 && p[1] == ':' && (p[2] == '/' || p[2] == '\\')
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

// nativePath opens a path that Git wrote. Under Git Bash it can be /c/..., which
// only cygpath knows how to translate.
func nativePath(p string) string {
	if runtime.GOOS != "windows" || !strings.HasPrefix(p, "/") {
		return p
	}
	out, err := exec.Command("cygpath", "-w", "--", p).Output()
	if w := strings.TrimRight(string(out), "\r\n"); err == nil && w != "" {
		return w
	}
	return p
}
