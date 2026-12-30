package suite

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// A check that never fails makes every test that uses it pass. So here each one is
// given something wrong, in a process apart, and has to say so.

// asked is what a test of this file asks to the process that it starts.
var asked = os.Getenv("SUITE_HARNESS")

// mistake is a wrong expectation and what the harness has to answer to it.
type mistake struct {
	name, answer string
	make         func(*commented)
}

func mistakes() []mistake {
	sh := func(r *commented, script string) *result { r.Helper(); return r.exec("", shell, "-c", script) }
	list := []mistake{
		{"exits with another code", "expected exit 1", func(r *commented) { sh(r, "exit 2").exits(1) }},
		{"ok with a failure", "expected exit 0", func(r *commented) { sh(r, "exit 1").ok() }},
		{"git with a failure", "expected exit 0", func(r *commented) { r.git("rev-parse", "--verify", "nothing") }},
		{"clean with a failure", "expected exit 0", func(r *commented) { sh(r, "exit 1").clean() }},
		{"clean with a warning", "expected nothing in stderr", func(r *commented) { sh(r, "echo warning >&2").clean() }},
		{"prints with more output", "expected the output", func(r *commented) { sh(r, "echo one; echo two").prints("one") }},
		{"prints with a warning", "expected nothing in stderr", func(r *commented) { sh(r, "echo one; echo two >&2").prints("one") }},
		{"prints with a failure", "expected exit 0", func(r *commented) { sh(r, "echo one; exit 1").prints("one") }},
		{"says without the second part", "expected to read", func(r *commented) { sh(r, "echo one").says("one", "two") }},
		{"omits what is in stdout", "did not expect to read", func(r *commented) { sh(r, "echo two").omits("one", "two") }},
		{"omits what is in stderr", "did not expect to read", func(r *commented) { sh(r, "echo two >&2").omits("one", "two") }},
		{"refuses with a success", "expected exit 1", func(r *commented) { sh(r, "echo no >&2").refuses("no") }},
		{"refuses with another code", "expected exit 1", func(r *commented) { sh(r, "echo no >&2; exit 2").refuses("no") }},
		{"refuses with an output", "expected nothing in stdout", func(r *commented) { sh(r, "echo no; exit 1").refuses("no") }},
		{"refuses with another reason", "expected to read", func(r *commented) { sh(r, "echo no >&2; exit 1").refuses("yes") }},
		{"fails with a longer error", "expected only the error", func(r *commented) { sh(r, "echo no; echo more >&2; exit 3").fails(3, "no") }},
		{"fails with an output", "expected only the error", func(r *commented) { sh(r, "echo no >&2; echo more; exit 3").fails(3, "no") }},
		{"fails with another code", "expected exit 3", func(r *commented) { sh(r, "echo no >&2; exit 1").fails(3, "no") }},
		{"failsWith an output", "expected only an error with", func(r *commented) { sh(r, "echo no >&2; echo more; exit 3").failsWith(3, "no") }},
		{"failsWith another reason", "expected only an error with", func(r *commented) { sh(r, "echo no >&2; exit 3").failsWith(3, "yes") }},
		{"failsWith another code", "expected exit 3", func(r *commented) { sh(r, "echo no >&2; exit 1").failsWith(3, "no") }},
		{"equal with other text", "want:", func(r *commented) { r.equal("one", "One") }},
		{"on another branch", "want:", func(r *commented) { r.on("feature/comments") }},
		{"contains what is not there", "expected \"One\"", func(r *commented) { r.contains("one", "One") }},
		{"lacks what is there", "did not expect \"n\"", func(r *commented) { r.lacks("one", "n") }},
		{"file with one letter changed", "sample.txt has", func(r *commented) { r.file("sample.txt", "first\nsecond\nThird\n") }},
		{"file without its final line break", "sample.txt has", func(r *commented) { r.file("sample.txt", "first\nsecond\nthird") }},
		{"startsWith something else", "should start with", func(r *commented) { r.startsWith("sample.txt", "second") }},
		{"endsWith something else", "should end with", func(r *commented) { r.endsWith("sample.txt", "third") }},
		{"present without the file", "does not exist", func(r *commented) { r.present("other") }},
		{"absent with the file", "sample.txt exists", func(r *commented) { r.absent("sample.txt") }},
		{"read without the file", "other", func(r *commented) { r.read("other") }},
		{"unchanged with an unknown part", "unknown snapshot part", func(r *commented) { r.unchanged(r.snapshot(), "ref") }},
		{"a barrier that nothing reaches", "barrier not reached", func(r *commented) {
			r.inject("mv", "*/nothing", "barrier")
			r.setenv("COMMENTS_BARRIER_TIMEOUT", "1")
			r.arrived()
		}},
		{"a barrier that nothing waits at", "barrier not reached or not released", func(r *commented) {
			r.inject("mv", "*/nothing", "barrier")
			r.setenv("COMMENTS_BARRIER_TIMEOUT", "1")
			r.resume()
		}},
	}
	// Everything that a snapshot watches, one part at a time.
	for _, c := range []struct {
		part   string
		change func(*commented)
	}{
		{"branch", func(r *commented) { r.git("symbolic-ref", "HEAD", "refs/heads/feature/comments") }},
		{"head", func(r *commented) { r.git("commit", "--quiet", "--allow-empty", "-m", "another") }},
		{"refs", func(r *commented) { r.git("update-ref", "refs/test/one", "HEAD") }},
		{"config", func(r *commented) { r.git("config", "reviewworkflow.other", "x") }},
		{"config", func(r *commented) { r.git("config", "--global", "reviewworkflow.other", "x") }},
		{"index", func(r *commented) { r.git("update-index", "--chmod=+x", "sample.txt") }},
		{"raw-index", func(r *commented) { r.git("update-index", "--assume-unchanged", "sample.txt") }},
		{"worktree", func(r *commented) { r.write("sample.txt", "first\nsecond\nThird\n") }},
		{"worktree", func(r *commented) { r.write("empty", "") }},
		{"worktree", func(r *commented) { r.mkdir("folder") }},
		{"worktree", func(r *commented) { r.remove("sample.txt") }},
		{"comments", func(r *commented) { r.write(".git/review-comments/sessions/test/local.md", "Alpha\n") }},
		{"objects", func(r *commented) { r.gitIn("text", "hash-object", "-w", "--stdin") }},
		{"staged", func(r *commented) { r.git("rm", "--quiet", "--cached", "sample.txt") }},
		{"unstaged", func(r *commented) { r.appendTo("sample.txt", "fourth\n") }},
	} {
		altered := func(check func(*commented, snapshot)) func(*commented) {
			return func(r *commented) {
				r.write(".git/review-comments/sessions/test/local.md", "alpha\n")
				before := r.snapshot()
				r.unchanged(before)
				c.change(r)
				check(r, before)
			}
		}
		n := string(rune('a' + len(list)%26))
		list = append(list, mistake{"unchanged " + c.part + " " + n, c.part + " changed", altered(func(r *commented, before snapshot) { r.unchanged(before, c.part) })})
		if c.part != "raw-index" && c.part != "objects" {
			list = append(list, mistake{"sameState " + c.part + " " + n, " changed", altered(func(r *commented, before snapshot) { r.sameState(before) })})
		}
		list = append(list, mistake{"unchanged after " + c.part + " " + n, " changed", altered(func(r *commented, before snapshot) { r.unchanged(before) })})
	}
	return list
}

// differences are ways in which a test can do something else than what testdata has.
func differences() []mistake {
	return []mistake{
		{"another output", "+ $ git review list", func(r *commented) { r.review("list") }},
		{"another exit code", "+ exit 2", func(r *commented) { r.review("finish") }},
		{"another commit", "+ ref refs/heads/other", func(r *commented) { r.review("list"); r.git("branch", "other", "main") }},
		{"another setting", "+ config reviewworkflow.other=x", func(r *commented) { r.review("list"); r.git("config", "reviewworkflow.other", "x") }},
		{"another index", "+ index 100755", func(r *commented) { r.review("list"); r.git("update-index", "--chmod=+x", "sample.txt") }},
		{"another file", "+ file sample.txt", func(r *commented) { r.review("list"); r.write("sample.txt", "first\nsecond\nThird\n") }},
		{"another branch", "+ HEAD ref: refs/heads/feature/comments", func(r *commented) {
			r.review("list")
			r.git("symbolic-ref", "HEAD", "refs/heads/feature/comments")
		}},
		{"another note", "+     Other prose.", func(r *commented) {
			r.start("whole")
			local := r.add("local", "Prose.").out()
			r.write(local, strings.Replace(r.read(local), "\nProse.", "\nOther prose.", 1))
		}},
	}
}

// TestHarnessChild is what the other process runs.
func TestHarnessChild(t *testing.T) {
	switch asked {
	case "":
		t.Skip("only for TestHarness")
	case "mistakes":
		for _, m := range mistakes() {
			comments(t, m.name, m.make)
		}
	case "record", "compare":
		comments(t, "the same", func(r *commented) { r.start("whole"); r.add("local", "Prose.") })
		for _, d := range differences() {
			comments(t, d.name, func(r *commented) {
				switch {
				case asked == "compare":
					d.make(r)
				case d.name == "another note":
					r.start("whole")
					r.add("local", "Prose.")
				case d.name == "another output":
					r.git("config", "reviewworkflow.other", "x")
					r.review("status")
				case d.name == "another exit code":
					// The same words, with another code.
					r.review("finish")
				default:
					r.review("list")
				}
			})
		}
		if asked == "compare" {
			comments(t, "a new one", func(r *commented) { r.review("list") })
			comments(t, "the same name", func(r *commented) { r.review("list") })
			comments(t, "the same name", func(r *commented) { r.review("list") })
		}
	}
}

// child runs TestHarnessChild in a directory of its own, where its testdata is. It
// returns what each subtest said, and which ones failed.
func child(t *testing.T, dir, request string, args ...string) (said map[string]string, failed []string) {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(program, append([]string{"-test.run=^TestHarnessChild$", "-test.v", "-test.count=1"}, args...)...)
	cmd.Dir = filepath.Join(dir, "tests", "suite")
	if err := os.MkdirAll(cmd.Dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "VERSION"), []byte(version+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), "SUITE_HARNESS="+request, "GIT_REVIEW_BIN="+binDir, "TEST_SHARD=", "TEST_SHARDS=", "GOCOVERDIR="+dir)
	out, err := cmd.CombinedOutput()
	if _, ended := err.(*exec.ExitError); err != nil && !ended {
		t.Fatal(err)
	}
	said = map[string]string{}
	at := ""
	turn := regexp.MustCompile(`^=== (?:RUN|PAUSE|CONT|NAME) +(\S+)$`)
	verdict := regexp.MustCompile(`^\s*--- (PASS|FAIL|SKIP): TestHarnessChild/(\S+) \(`)
	ran := 0
	for line := range strings.Lines(string(out)) {
		line = strings.TrimRight(line, "\r\n")
		if m := turn.FindStringSubmatch(line); m != nil {
			at = strings.TrimPrefix(m[1], "TestHarnessChild/")
		} else if m := verdict.FindStringSubmatch(line); m != nil {
			ran++
			if m[1] == "FAIL" {
				failed = append(failed, m[2])
			}
		} else {
			said[at] += line + "\n"
		}
	}
	if ran == 0 {
		t.Fatalf("the other process ran nothing:\n%s", out)
	}
	slices.Sort(failed)
	return said, failed
}

func TestHarness(t *testing.T) {
	if !inShard(t.Name()) {
		t.Skip("another shard runs it")
	}
	slug := func(name string) string { return strings.ReplaceAll(name, " ", "_") }
	expect := func(t *testing.T, list []mistake, said map[string]string, failed []string) {
		t.Helper()
		var want []string
		for _, m := range list {
			want = append(want, slug(m.name))
			if !strings.Contains(said[slug(m.name)], m.answer) {
				t.Errorf("%s: expected %q in:\n%s", m.name, m.answer, said[slug(m.name)])
			}
		}
		slices.Sort(want)
		if !slices.Equal(failed, want) {
			t.Errorf("failed:\n%s\nand should have been:\n%s", strings.Join(failed, "\n"), strings.Join(want, "\n"))
		}
	}

	t.Run("every check notices what is wrong", func(t *testing.T) {
		t.Parallel()
		said, failed := child(t, t.TempDir(), "mistakes")
		expect(t, mistakes(), said, failed)
	})

	t.Run("every difference with testdata is an error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if said, failed := child(t, dir, "record", "-update"); len(failed) != 0 {
			t.Fatalf("recording failed: %q %q", failed, said)
		}
		file := filepath.Join(dir, "tests", "suite", "testdata", "TestHarnessChild.txt")
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		changed := regexp.MustCompile(`(=== another exit code\n(?:[^=].*\n)*?)exit 2\n`).ReplaceAllString(string(body), "${1}exit 1\n")
		if changed == string(body) {
			t.Fatalf("no exit code to change:\n%s", body)
		}
		if err := os.WriteFile(file, []byte(changed), 0o666); err != nil {
			t.Fatal(err)
		}
		said, failed := child(t, dir, "compare")
		expect(t, append(differences(),
			mistake{name: "a new one", answer: "has nothing about this test"},
			mistake{name: "the same name", answer: "transcript_test.go"},
			mistake{name: "the same name#01", answer: "transcript_test.go"},
		), said, failed)
		// Whichever ends last.
		if both := said["the_same_name"] + said["the_same_name#01"]; strings.Count(both, "two subtests have this name") != 1 {
			t.Errorf("a repeated name was not noticed:\n%s", both)
		}
	})

	t.Run("only what Git says by itself is left out", func(t *testing.T) {
		const lock = "fatal: Unable to create '/x/HEAD.lock': File exists.\n"
		const old = "\nAnother git process seems to be running in this repository, e.g.\nan editor opened by 'git commit'. Please make sure all processes\nare terminated then try again. If it still fails, a git process\nmay have crashed in this repository earlier:\nremove the file manually to continue.\n"
		const short = "\nAnother git process seems to be running in this repository, or the lock file may be stale\n"
		for said, want := range map[string]string{
			lock:                           "fatal: (from Git)\n",
			lock + old:                     "fatal: (from Git)\n",
			lock + short:                   "fatal: (from Git)\n",
			lock + old + "error: ours\n":   "fatal: (from Git)\nerror: ours\n",
			lock + short + "error: ours\n": "fatal: (from Git)\nerror: ours\n",
			lock + "\nsomething else\n":    "fatal: (from Git)\n\nsomething else\n",
			"error: ours\n" + short:        "error: ours\n" + short,
			"error: x: " + lock[7:] + old + "error: " + lock[7:] + short + "error: ours\n":    "error: (a lock, from Git)\nerror: ours\n",
			"error: " + lock[7:] + "error: ours\n":                                            "error: " + lock[7:] + "error: ours\n",
			"error: x: " + lock[7:] + old + "error: Error deleting branch 'a'\nerror: ours\n": "error: (a lock, from Git)\nerror: ours\n",
			"error: Error deleting branch 'a'\n":                                              "error: Error deleting branch 'a'\n",
			"note: a\nhint: of Git\nnote: b\n":                                                "note: a\nnote: b\n",
			"note: this hint: is ours\n":                                                      "note: this hint: is ours\n",
			"error: fatal: this is not Git's\n":                                               "error: fatal: this is not Git's\n",
		} {
			if got := ownErrors(said); got != want {
				t.Errorf("from %q:\ngot  %q\nwant %q", said, got, want)
			}
		}
	})

	t.Run("a section that no test produces is an error", func(t *testing.T) {
		records := func(got, skipped string) map[string]*sections {
			return map[string]*sections{"TestX": {
				want: map[string]string{"one": "1\n", "two": "2\n"}, got: map[string]string{"one": "1\n", got: "2\n"},
				skipped: map[string]bool{skipped: true},
			}}
		}
		if err := closeRecords(records("two", ""), false, false); err != nil {
			t.Errorf("complete: %v", err)
		}
		if err := closeRecords(records("one", "two"), false, false); err != nil {
			t.Errorf("skipped: %v", err)
		}
		if err := closeRecords(records("one", ""), true, false); err != nil {
			t.Errorf("filtered: %v", err)
		}
		err := closeRecords(records("one", ""), false, false)
		if want := "testdata/TestX.txt has sections that no test produces:\n  two"; err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	})
}

func TestHarnessRepository(t *testing.T) {
	comments(t, "a snapshot writes nothing", func(r *commented) {
		r.write("untracked file.txt", "untracked\n")
		// Git would refresh the index if it were asked about this.
		r.write("sample.txt", "first\nsecond\nthird\n")
		before, files := inventory(r.path(".git")), inventory(r.work, ".git")
		first := r.snapshot()
		r.equal(inventory(r.path(".git")), before)
		r.equal(inventory(r.work, ".git"), files)
		r.unchanged(first)
	})

	comments(t, "an inventory tells apart absent, empty, folder and link", func(r *commented) {
		dir := r.tmp + "/things"
		seen := map[string]string{"absent": inventory(dir)}
		r.mkdir(dir)
		seen["nothing"] = inventory(dir)
		r.write(dir+"/x", "")
		seen["empty"] = inventory(dir)
		r.write(dir+"/x", "\n")
		seen["a line"] = inventory(dir)
		if runtime.GOOS != "windows" {
			if err := os.Chmod(dir+"/x", 0o755); err != nil {
				r.Fatal(err)
			}
			seen["executable"] = inventory(dir)
		}
		r.remove(dir + "/x")
		r.mkdir(dir + "/x")
		seen["folder"] = inventory(dir)
		r.remove(dir + "/x")
		if os.Symlink("y", dir+"/x") == nil {
			seen["link"] = inventory(dir)
			r.remove(dir + "/x")
			if err := os.Symlink("z", dir+"/x"); err != nil {
				r.Fatal(err)
			}
			seen["another link"] = inventory(dir)
		}
		for one, a := range sorted(seen) {
			for other, b := range sorted(seen) {
				if one < other && a == b {
					r.Errorf("%s and %s look the same:\n%s", one, other, a)
				}
			}
		}
	})

	for _, mode := range []string{"whole", "walk", "step", "compare"} {
		comments(t, "the repositories cover "+mode, func(r *commented) {
			r.start(mode)
			want := mode
			if mode == "compare" {
				want = "whole"
			}
			r.equal(r.review("status", "--porcelain").clean().rows("state", 5), want)
		})
	}

	commentsWithLocal(t, "an injected failure happens once and says where", func(r *commented) {
		before := r.read(r.local)
		r.inject("mv", "*/local.md", "fail")
		res := r.comments("add", "--document", "local", "--text", "Prose.")
		if res.status == 0 {
			res.report("expected a failure")
		}
		r.contains(r.injected(), "/local.md")
		r.file(r.local, before)
		r.add("local", "Prose.")
		r.equal(strings.Count(r.read(r.local), "\nProse.\n"), 1)
	})
}
