package suite

import (
	"bytes"
	"crypto/sha1"
	"errors"
	"fmt"
	"iter"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// repo is the repository of one test and the place where its commands run.
type repo struct {
	*testing.T
	// tmp belongs to the test; the repository is in work, inside it.
	tmp, work string
	// dir is where commands run and what relative paths start from.
	dir string
	env []string
	log *transcript
}

// template is a repository that is built once per run and copied for each test.
type template struct {
	build func(*repo)
	// configs are the other files, besides the one of the repository, where the
	// URL of a remote has to follow the copy.
	configs []string
	once    sync.Once
	dir     string
}

// run gives fn, as a parallel subtest, a copy of the template.
func (tpl *template) run(t *testing.T, name string, fn func(*repo)) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		if !inShard(t.Name()) {
			leaveOut(t, name)
			t.Skip("another shard runs it")
		}
		t.Parallel()
		tpl.once.Do(func() {
			r := newRepo(t, false)
			r.mkdir(r.tmp + "/home")
			tpl.build(r)
			tpl.dir = r.tmp
		})
		if tpl.dir == "" {
			t.Fatal("the template of this test could not be built")
		}
		r := newRepo(t, true)
		if err := os.CopyFS(r.tmp, os.DirFS(tpl.dir)); err != nil {
			t.Fatal(err)
		}
		// The URL of a remote is absolute, as a person would have it.
		for _, config := range append([]string{".git/config"}, tpl.configs...) {
			if r.has(config) && strings.Contains(r.read(config), tpl.dir) {
				r.write(config, strings.ReplaceAll(r.read(config), tpl.dir, r.tmp))
			}
		}
		follow(t, r, name)
		fn(r)
	})
}

func newRepo(t *testing.T, discard bool) *repo {
	t.Helper()
	tmp, err := os.MkdirTemp(root, "t")
	if err != nil {
		t.Fatal(err)
	}
	tmp = filepath.ToSlash(tmp)
	if discard {
		t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	}
	r := &repo{T: t, tmp: tmp, work: tmp + "/work", dir: tmp + "/work"}
	r.env = append(slices.Clone(baseEnv), "HOME="+tmp+"/home")
	// Go names a file there after the time only, so two tests can collide in it.
	if counters := os.Getenv("GOCOVERDIR"); counters != "" {
		own := filepath.Join(counters, filepath.Base(tmp))
		if err := os.Mkdir(own, 0o777); err != nil {
			t.Fatal(err)
		}
		r.setenv("GOCOVERDIR", own)
	}
	return r
}

// setenv is for the commands of this test only.
func (r *repo) setenv(name, value string) { r.env = append(r.env, name+"="+value) }

func (r *repo) getenv(name string) string {
	for _, kv := range slices.Backward(r.env) {
		if k, v, _ := strings.Cut(kv, "="); k == name {
			return v
		}
	}
	return ""
}

// path resolves one that is relative to the current directory of the test.
func (r *repo) path(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return r.dir + "/" + p
}

func (r *repo) cd(dir string) { r.dir = filepath.ToSlash(filepath.Clean(r.path(dir))) }

// at is the same test standing in another directory.
func (r *repo) at(dir string) *repo {
	other := *r
	other.env = slices.Clone(r.env)
	other.cd(dir)
	return &other
}

// sorted goes over a map by key: the order of what a test does has to be always the
// same.
func sorted[V any](m map[string]V) iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		for _, key := range slices.Sorted(maps.Keys(m)) {
			if !yield(key, m[key]) {
				return
			}
		}
	}
}

// ---- commands ----

type result struct {
	r      *repo
	cmd    string
	status int
	stdout string
	stderr string
}

func (r *repo) command(stdin, name string, args ...string) (*exec.Cmd, *bytes.Buffer, *bytes.Buffer) {
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = r.dir, slices.Clone(r.env)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	return cmd, &stdout, &stderr
}

// exec runs any program and reports how it ended.
func (r *repo) exec(stdin, name string, args ...string) *result {
	r.Helper()
	cmd, stdout, stderr := r.command(stdin, name, args...)
	return r.finished(cmd, cmd.Run(), stdout, stderr)
}

func (r *repo) finished(cmd *exec.Cmd, err error, stdout, stderr *bytes.Buffer) *result {
	r.Helper()
	res := &result{r: r, cmd: strings.Join(cmd.Args, " "), stdout: stdout.String(), stderr: stderr.String()}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		res.status = exit.ExitCode()
	} else if err != nil {
		r.Fatalf("%s: %v", res.cmd, err)
	}
	if r.log != nil {
		if program := strings.TrimSuffix(filepath.Base(cmd.Args[0]), ".exe"); program == "git-review" {
			r.log.command(cmd.Dir, cmd.Args[1:], res)
		} else if program == "git" && len(cmd.Args) > 1 {
			if at := slices.Index(cmd.Args, "review"); at > 0 && (at == 1 || strings.HasPrefix(cmd.Args[1], "-")) {
				r.log.command(cmd.Dir, cmd.Args[at+1:], res)
			}
		}
	}
	return res
}

// tryGit is for a git command whose failure the test expects or examines.
func (r *repo) tryGit(args ...string) *result {
	r.Helper()
	return r.exec("", "git", args...)
}

// git must succeed. It returns what $(git ...) would.
func (r *repo) git(args ...string) string {
	r.Helper()
	return r.gitIn("", args...)
}

func (r *repo) gitIn(stdin string, args ...string) string {
	r.Helper()
	return r.exec(stdin, "git", args...).ok().out()
}

// review runs `git review` with these arguments.
func (r *repo) review(args ...string) *result {
	r.Helper()
	return r.reviewIn("", args...)
}

func (r *repo) reviewIn(stdin string, args ...string) *result {
	r.Helper()
	return r.exec(stdin, "git", append([]string{"review"}, args...)...)
}

// wrapGit puts an sh script in the place of the git that the CLI runs. The script
// finds the real one in $REAL_GIT. It only takes effect with direct.
func (r *repo) wrapGit(script string) {
	r.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		r.Fatal(err)
	}
	r.script(r.tmp+"/wrappers/git", "#!/bin/sh\nset -eu\n"+script)
	r.setenv("REAL_GIT", filepath.ToSlash(real))
	r.setenv("PATH", r.tmp+"/wrappers"+string(os.PathListSeparator)+r.getenv("PATH"))
}

// direct runs the binary without going through git, which would put its own
// directory before a wrapper.
func (r *repo) direct(args ...string) *result {
	r.Helper()
	return r.exec("", filepath.Join(binDir, "git-review"), args...)
}

// running is a command that the test has not waited for.
type running struct {
	r      *repo
	cmd    *exec.Cmd
	stdout *bytes.Buffer
	stderr *bytes.Buffer
	done   chan struct{}
	err    error
	killed bool
}

// begin starts `git review` and returns while it runs.
func (r *repo) begin(args ...string) *running {
	r.Helper()
	return r.beginIn("", args...)
}

func (r *repo) beginIn(stdin string, args ...string) *running {
	r.Helper()
	return r.launch(stdin, "git", append([]string{"review"}, args...)...)
}

// beginDirect is begin for a command that has to see a wrapper of git.
func (r *repo) beginDirect(args ...string) *running {
	r.Helper()
	return r.launch("", filepath.Join(binDir, "git-review"), args...)
}

func (r *repo) launch(stdin, name string, args ...string) *running {
	r.Helper()
	cmd, stdout, stderr := r.command(stdin, name, args...)
	if err := cmd.Start(); err != nil {
		r.Fatal(err)
	}
	p := &running{r: r, cmd: cmd, stdout: stdout, stderr: stderr, done: make(chan struct{})}
	go func() { p.err = cmd.Wait(); close(p.done) }()
	r.Cleanup(func() { _ = cmd.Process.Kill(); <-p.done })
	return p
}

// kill ends it as a power failure would.
func (p *running) kill() {
	p.r.Helper()
	if err := p.cmd.Process.Kill(); err != nil {
		p.r.Fatal(err)
	}
	p.killed = true
}

func (p *running) wait() *result {
	p.r.Helper()
	<-p.done
	if p.killed && p.r.log != nil {
		p.r.log.killed = true
	}
	return p.r.finished(p.cmd, p.err, p.stdout, p.stderr)
}

// out is stdout without its final line breaks, like $(...).
func (res *result) out() string { return strings.TrimRight(res.stdout, "\r\n") }

func (res *result) err() string { return strings.TrimRight(res.stderr, "\r\n") }

func (res *result) report(problem string) {
	res.r.Helper()
	res.r.Fatalf("%s: %s\nexit %d\nstdout:\n%s\nstderr:\n%s", res.cmd, problem, res.status, res.stdout, res.stderr)
}

// exits checks the exit code alone.
func (res *result) exits(status int) *result {
	res.r.Helper()
	if res.status != status {
		res.report(fmt.Sprintf("expected exit %d", status))
	}
	return res
}

// ok: it succeeded. What it wrote to stderr is up to the test.
func (res *result) ok() *result {
	res.r.Helper()
	return res.exits(0)
}

// clean: it succeeded and wrote nothing to stderr.
func (res *result) clean() *result {
	res.r.Helper()
	res.ok()
	if res.stderr != "" {
		res.report("expected nothing in stderr")
	}
	return res
}

// prints: it succeeded, with exactly this output and nothing in stderr.
func (res *result) prints(want string) *result {
	res.r.Helper()
	res.clean()
	if res.out() != want {
		res.report("expected the output:\n" + want)
	}
	return res
}

// all is what a terminal would show.
func (res *result) all() string { return res.stdout + res.stderr }

// says checks for each of these in what the command printed, anywhere.
func (res *result) says(parts ...string) *result {
	res.r.Helper()
	for _, part := range parts {
		if !strings.Contains(res.all(), part) {
			res.report("expected to read:\n" + part)
		}
	}
	return res
}

// omits is the opposite of says.
func (res *result) omits(parts ...string) *result {
	res.r.Helper()
	for _, part := range parts {
		if strings.Contains(res.all(), part) {
			res.report("did not expect to read:\n" + part)
		}
	}
	return res
}

// refuses: exit 1, nothing in stdout and an error that says all of this.
func (res *result) refuses(parts ...string) *result {
	res.r.Helper()
	res.exits(1)
	if res.stdout != "" {
		res.report("expected nothing in stdout")
	}
	return res.says(parts...)
}

// fails with this exit code and exactly this error, and nothing in stdout.
func (res *result) fails(status int, message string) *result {
	res.r.Helper()
	res.exits(status)
	if res.stdout != "" || res.err() != message {
		res.report("expected only the error:\n" + message)
	}
	return res
}

// failsWith is fails for a message that carries something variable.
func (res *result) failsWith(status int, part string) *result {
	res.r.Helper()
	res.exits(status)
	if res.stdout != "" || !strings.Contains(res.stderr, part) {
		res.report("expected only an error with:\n" + part)
	}
	return res
}

// rows are the porcelain records of one kind, one per line. With columns, only
// those, numbered as awk does: the kind itself is 1.
func (res *result) rows(kind string, columns ...int) string {
	var rows []string
	for line := range strings.Lines(res.stdout) {
		fields := strings.Split(strings.TrimRight(line, "\n"), "\t")
		if fields[0] != kind {
			continue
		}
		if len(columns) > 0 {
			picked := make([]string, len(columns))
			for i, column := range columns {
				if column <= len(fields) {
					picked[i] = fields[column-1]
				}
			}
			fields = picked
		}
		rows = append(rows, strings.Join(fields, "\t"))
	}
	return strings.Join(rows, "\n")
}

// count is how many porcelain records of one kind there are.
func (res *result) count(kind string) int {
	n := 0
	for line := range strings.Lines(res.stdout) {
		if first, _, _ := strings.Cut(strings.TrimRight(line, "\n"), "\t"); first == kind {
			n++
		}
	}
	return n
}

// ---- files ----

func (r *repo) write(path, body string) {
	r.Helper()
	path = r.path(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		r.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o666); err != nil {
		r.Fatal(err)
	}
}

func (r *repo) appendTo(path, body string) {
	r.Helper()
	r.write(path, r.read(path)+body)
}

// script writes an executable one.
func (r *repo) script(path, body string) {
	r.Helper()
	r.write(path, body)
	if err := os.Chmod(r.path(path), 0o777); err != nil {
		r.Fatal(err)
	}
}

func (r *repo) read(path string) string {
	r.Helper()
	body, err := os.ReadFile(r.path(path))
	if err != nil {
		r.Fatal(err)
	}
	return string(body)
}

func (r *repo) remove(path string) {
	r.Helper()
	if err := os.RemoveAll(r.path(path)); err != nil {
		r.Fatal(err)
	}
}

func (r *repo) rename(from, to string) {
	r.Helper()
	if err := os.Rename(r.path(from), r.path(to)); err != nil {
		r.Fatal(err)
	}
}

func (r *repo) mkdir(path string) {
	r.Helper()
	if err := os.MkdirAll(r.path(path), 0o777); err != nil {
		r.Fatal(err)
	}
}

// symlink needs a permission that Windows does not give to everyone.
func (r *repo) symlink(target, link string) {
	r.Helper()
	if err := os.Symlink(filepath.FromSlash(target), r.path(link)); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			r.Skip(err)
		}
		r.Fatal(err)
	}
}

// names lists a directory, one per line.
func (r *repo) names(dir string) string {
	r.Helper()
	entries, err := os.ReadDir(r.path(dir))
	if err != nil {
		r.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return strings.Join(names, "\n")
}

func (r *repo) has(path string) bool {
	_, err := os.Lstat(r.path(path))
	return err == nil
}

// blob is what `git hash-object --no-filters` prints for a file.
func (r *repo) blob(path string) string {
	r.Helper()
	return blobID(r.read(path))
}

func blobID(body string) string {
	return fmt.Sprintf("%x", sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(body), body)))
}

// ---- checks ----

func (r *repo) equal(got, want any) {
	r.Helper()
	if got != want {
		r.Fatalf("got:\n%v\nwant:\n%v", got, want)
	}
}

// on checks the current branch.
func (r *repo) on(branch string) {
	r.Helper()
	r.equal(r.git("symbolic-ref", "--short", "HEAD"), branch)
}

// staged is what differs between HEAD and the index, by name.
func (r *repo) staged() string { r.Helper(); return r.git("diff", "--cached", "--name-only") }

// endsWith checks the last bytes of a file.
func (r *repo) endsWith(path, want string) {
	r.Helper()
	if got := r.read(path); !strings.HasSuffix(got, want) {
		r.Fatalf("%s has:\n%q\nand should end with:\n%q", path, got, want)
	}
}

func (r *repo) contains(text, part string) {
	r.Helper()
	if !strings.Contains(text, part) {
		r.Fatalf("expected %q in:\n%s", part, text)
	}
}

func (r *repo) lacks(text, part string) {
	r.Helper()
	if strings.Contains(text, part) {
		r.Fatalf("did not expect %q in:\n%s", part, text)
	}
}

// file checks the exact bytes of one.
func (r *repo) file(path, want string) {
	r.Helper()
	if got := r.read(path); got != want {
		r.Fatalf("%s has:\n%q\nwant:\n%q", path, got, want)
	}
}

// startsWith checks the first bytes of a file.
func (r *repo) startsWith(path, want string) {
	r.Helper()
	if got := r.read(path); !strings.HasPrefix(got, want) {
		r.Fatalf("%s has:\n%q\nand should start with:\n%q", path, got, want)
	}
}

func (r *repo) present(path string) {
	r.Helper()
	if !r.has(path) {
		r.Fatalf("%s does not exist", path)
	}
}

func (r *repo) absent(path string) {
	r.Helper()
	if r.has(path) {
		r.Fatalf("%s exists", path)
	}
}

// lines are the ones of text that start with any of these prefixes.
func lines(text string, prefixes ...string) string {
	var found []string
	for line := range strings.Lines(text) {
		line = strings.TrimSuffix(line, "\n")
		if slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(line, p) }) {
			found = append(found, line)
		}
	}
	return strings.Join(found, "\n")
}
