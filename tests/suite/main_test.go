// Package suite drives the real `git review` binary, as a user does, and checks
// what it prints and what it leaves in Git.
//
// Every test runs in parallel, in a repository of its own that is copied from a
// template instead of built with a dozen git processes.
package suite

import (
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

var (
	// root holds every repository of this run, spelled as Git spells it.
	root string
	// binDir has the git-review under test, built with -tags testhooks.
	binDir string
	// shell is the POSIX sh of this machine.
	shell string
	// baseEnv is the environment of the tests, without what belongs to whoever
	// runs them.
	baseEnv []string
)

func TestMain(m *testing.M) {
	code := 1
	err := prepare()
	if err == nil {
		code = m.Run()
		if err := closeRecords(recorded, filtered(), *update); err != nil {
			fmt.Fprintln(os.Stderr, "suite:", err)
			code = 1
		}
	} else {
		fmt.Fprintln(os.Stderr, "suite:", err)
	}
	if root != "" {
		_ = os.RemoveAll(root)
	}
	os.Exit(code)
}

// shard is the part of the tests that this run has, from 1, out of shards. The CI
// splits them where processes are slow.
var shard, shards uint32 = 1, 1

func inShard(name string) bool {
	h := fnv.New32a()
	h.Write([]byte(name))
	return h.Sum32()%shards == shard-1
}

func readShard() error {
	for name, value := range map[string]*uint32{"TEST_SHARD": &shard, "TEST_SHARDS": &shards} {
		if text := os.Getenv(name); text != "" {
			n, err := strconv.ParseUint(text, 10, 32)
			if err != nil {
				return fmt.Errorf("%s: %v", name, err)
			}
			*value = uint32(n)
		}
	}
	if shard < 1 || shard > shards {
		return fmt.Errorf("there is no shard %d of %d", shard, shards)
	}
	return nil
}

// version is what git review --version has to print.
var version string

func prepare() error {
	if err := readShard(); err != nil {
		return err
	}
	body, err := os.ReadFile("../../VERSION")
	if err != nil {
		return err
	}
	if version = strings.TrimSpace(string(body)); version == "" {
		return errors.New("VERSION is empty")
	}
	dir, err := os.MkdirTemp("", "grw")
	if err != nil {
		return err
	}
	// Git resolves links and Windows short names; paths are compared with its.
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	root = filepath.ToSlash(dir)

	// GIT_REVIEW_BIN is a directory with a binary that is already built.
	if binDir = os.Getenv("GIT_REVIEW_BIN"); binDir != "" {
		if binDir, err = filepath.Abs(binDir); err != nil {
			return err
		}
	} else {
		binDir = filepath.Join(dir, "bin")
		name := "git-review"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		build := exec.Command("go", "build", "-buildvcs=false", "-tags", "testhooks", "-o", filepath.Join(binDir, name), ".")
		build.Dir = filepath.Join("..", "..", "cli")
		if out, err := build.CombinedOutput(); err != nil {
			return fmt.Errorf("building the CLI: %v\n%s", err, out)
		}
	}

	path := binDir + string(os.PathListSeparator) + os.Getenv("PATH")
	if shell, err = exec.LookPath("sh"); err != nil {
		// Git for Windows brings one even when it is not in PATH.
		out, gitErr := exec.Command("git", "--exec-path").Output()
		if gitErr != nil {
			return gitErr
		}
		tools := filepath.Join(strings.TrimSpace(string(out)), "..", "..", "..", "usr", "bin")
		if shell, err = exec.LookPath(filepath.Join(tools, "sh")); err != nil {
			return err
		}
		// Before System32, whose timeout is another program.
		path = binDir + string(os.PathListSeparator) + tools + string(os.PathListSeparator) + os.Getenv("PATH")
	}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(strings.ToUpper(kv), "=")
		if name == "PATH" || name == "HOME" || name == "XDG_CONFIG_HOME" || name == "EDITOR" || name == "VISUAL" ||
			strings.HasPrefix(name, "GIT_") || strings.HasPrefix(name, "COMMENTS_") || strings.HasPrefix(name, "RACE_") {
			continue
		}
		baseEnv = append(baseEnv, kv)
	}
	baseEnv = append(baseEnv, "PATH="+path, "LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_DATE=2001-02-03T04:05:06Z", "GIT_COMMITTER_DATE=2001-02-03T04:05:06Z", "GIT_OPTIONAL_LOCKS=0", "GIT_ALLOW_PROTOCOL=file")
	return nil
}
