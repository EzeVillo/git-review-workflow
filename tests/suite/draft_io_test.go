package suite

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

// openTerminal gives a terminal to a program, where the suite knows how.
var openTerminal func() (terminal *os.File, hangUp func(), err error)

// The draft of an agent that cannot write in the repository: the skeleton comes out
// on standard output and the order comes back from a file or from standard input.
func TestDraftIO(t *testing.T) {
	const (
		plain, empty = "feature/plain", "feature/empty"
		draft, saved = draftsDir + plain + ".md", savedDraftsDir + plain + ".md"
		odd          = "src/cafe con espacio.js"
		headsUp      = "mind the encoding of that one path"
		order        = "# Walkthrough\n\n## Heads-up\n\n" + headsUp + "\n\n## 2. a.txt\nwhy a\n\n## 1. src/c.txt\nwhy c\n\n## 3. " + odd + "\nwhy the odd name\n"
		// closing is the last instruction of a skeleton: how to hand it in.
		closing = "     Then validate and"
		install = "git review walkthrough draft --build --from <file> " + plain
		bare    = "git review walkthrough draft --build " + plain
	)
	built := walkthroughText(headsUp, "src/c.txt\nwhy c", "a.txt\nwhy a", odd+"\nwhy the odd name")
	ordinary := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch(plain, "develop")
		r.commit("work", "a.txt", "a1\na2\n", "src/c.txt", "hello\n", odd, "x\n")
		r.push()
		r.branch(empty, "develop")
		r.push()
	})
	test := func(name string, fn func(*repo)) { ordinary.run(t, name, fn) }
	drafting := func(args ...string) []string { return append([]string{"walkthrough", "draft"}, args...) }
	do := func(r *repo, args ...string) *result { r.Helper(); return r.review(drafting(args...)...).ok() }
	// private is all that there is in the git directory apart from what a fetch or
	// an index refresh may touch.
	private := func(r *repo) string { r.Helper(); return inventory(r.path(".git"), "objects", "index", "FETCH_HEAD") }
	// refused fails, and leaves the drafts and everything else as they were.
	refused := func(r *repo, args []string, says ...string) *result {
		r.Helper()
		before := private(r)
		res := r.refused(args, says...).exits(1)
		if after := private(r); after != before {
			r.Fatalf("the git directory changed:\n%s", difference(before, after))
		}
		return res
	}
	// outside writes a file next to the repository and returns its path.
	outside := func(r *repo, name, text string) string {
		r.Helper()
		r.write(r.tmp+"/"+name, text)
		return r.tmp + "/" + name
	}
	installed := func(r *repo) string {
		r.Helper()
		filled := outside(r, "filled.md", order)
		do(r, "--build", "--from", filled, plain).says("3 entries")
		r.equal(r.prose(draft), built)
		return filled
	}
	// split separates the instruction on how to hand it in from the rest.
	split := func(r *repo, skeleton string) (rest, last string) {
		r.Helper()
		before, after, found := strings.Cut(skeleton, closing)
		last, after, ended := strings.Cut(after, "-->\n")
		if !found || !ended {
			r.Fatalf("no closing line:\n%s", skeleton)
		}
		return before + after, last
	}

	// ---- --stdout ----

	test("--stdout prints the skeleton and creates nothing at all", func(r *repo) {
		before, files := r.snapshot(), private(r)
		r.equal(unordered(do(r, "--stdout", plain).stdout), "a.txt\n"+"src/c.txt\n"+odd)
		r.sameState(before)
		r.equal(private(r), files)
		r.absent(".git/review-walkthrough")
	})
	test("--stdout emits the same bytes the file would hold, bar the closing line", func(r *repo) {
		printed, forStdout := split(r, do(r, "--stdout", plain).stdout)
		do(r, plain)
		written, forFile := split(r, r.read(draft))
		r.equal(printed, written)
		if forStdout == forFile {
			r.Fatalf("both close with the same line: %s", forFile)
		}
	})
	test("the closing line of --stdout points at --from, and never at a bare --build", func(r *repo) {
		printed := do(r, "--stdout", plain).stdout
		r.contains(printed, install)
		r.contains(printed, "or --from - to read it from standard input")
		r.lacks(printed, bare)
		do(r, plain)
		r.contains(r.read(draft), bare)
		r.lacks(r.read(draft), "--from")
	})
	test("following the printed closing line installs what the agent wrote", func(r *repo) {
		var commands []string
		for line := range strings.Lines(do(r, "--stdout", plain).stdout) {
			if at := strings.Index(line, "git review walkthrough draft --build --from <file>"); at >= 0 {
				commands = append(commands, strings.TrimSpace(line[at:]))
			}
		}
		r.equal(strings.Join(commands, "\n"), install)
		args := strings.Fields(strings.TrimPrefix(commands[0], "git review "))
		for i, arg := range args {
			if arg == "<file>" {
				args[i] = outside(r, "filled.md", order)
			}
		}
		r.review(args...).ok()
		r.equal(r.prose(draft), built)
	})
	test("--stdout over an existing draft prints and leaves it byte for byte alone", func(r *repo) {
		do(r, plain)
		r.write(draft, order)
		before := private(r)
		r.contains(do(r, "--stdout", plain).stdout, "## 2. a.txt\nwhy a\n")
		r.file(draft, order)
		r.equal(private(r), before)
	})
	test("--stdout works where the draft file could not be written at all", func(r *repo) {
		r.write(draftsDir+"feature", "in the way\n")
		refused(r, drafting(plain))
		before := private(r)
		r.equal(unordered(do(r, "--stdout", plain).stdout), "a.txt\n"+"src/c.txt\n"+odd)
		r.equal(private(r), before)
		r.file(draftsDir+"feature", "in the way\n")
	})
	for _, name := range []string{"--stdout keeps stdout empty on every refusal", "--stdout refusals still explain themselves on stderr"} {
		test(name, func(r *repo) {
			fails := func(says string, args ...string) {
				r.Helper()
				res := refused(r, drafting(append([]string{"--stdout"}, args...)...))
				r.equal(res.stdout, "")
				r.contains(res.stderr, says)
			}
			fails("origin/feature/nope not found", "feature/nope")
			fails("no changes vs develop", empty)
			fails("no previous review of feature/plain recorded", "--delta", plain)
			r.git("config", "--unset", "reviewworkflow.base")
			fails("no base set; run: git config reviewworkflow.base <branch>", plain)
		})
	}

	// ---- --build --from ----

	test("--build --from installs a draft from a file and start reads it", func(r *repo) {
		filled := installed(r)
		r.file(filled, order)
		r.review("start", plain).ok()
		r.porcelain().position(plain, "walk\tapplied\t1\t3\t3\tsrc/c.txt\t0")
	})
	test("--build --from - installs the same bytes as --build --from <file>", func(r *repo) {
		installed(r)
		fromFile := r.read(draft)
		r.remove(draft)
		r.reviewIn(order, drafting("--build", "--from", "-", plain)...).ok()
		r.file(draft, fromFile)
	})
	test("a draft installed from outside has exactly the custody of one written in place", func(r *repo) {
		installed(r)
		text := r.read(draft)
		r.review("start", plain).ok()
		r.review("status").ok().says("walk (draft)")
		r.review("list").ok().says("walk (draft) [1/3]")
		r.review("save").ok()
		r.absent(draft)
		r.file(saved, text)
		r.review("continue", plain).ok()
		r.file(draft, text)
		r.absent(saved)
		r.review("abort").ok()
		r.file(draft, text)
		r.review("forget", "--draft", plain).ok()
		r.absent(draft)
	})
	test("--from creates the namespace, subdirectory and all", func(r *repo) {
		r.absent(".git/review-walkthrough")
		installed(r)
		r.equal(r.names(draftsDir+"feature"), "plain.md")
	})
	test("--from normalises CRLF and a BOM instead of drifting on them", func(r *repo) {
		do(r, "--build", "--from", outside(r, "crlf.md", bom+crlf(order)), plain)
		r.equal(r.prose(draft), built)
		text := r.read(draft)
		r.lacks(text, "\r")
		r.equal(text[:len("# Walkthrough\n")], "# Walkthrough\n")
		do(r, "--build", "--force", "--from", outside(r, "plain.md", order), plain)
		r.file(draft, text)
	})
	test("every refusal leaves the previous draft byte for byte as it was", func(r *repo) {
		filled := installed(r)
		refused(r, drafting("--build", "--from", filled, plain), "already exists; pass --force to overwrite")
		changed := func(old, new string) string {
			r.Helper()
			r.equal(strings.Count(order, old), 1)
			return strings.Replace(order, old, new, 1)
		}
		const isEmpty = "is empty; a reading order needs at least one entry"
		for name, c := range sorted(map[string]struct{ text, says string }{
			"empty":     {"", isEmpty},
			"blank":     {"   \n\t\n\n", isEmpty},
			"unplaced":  {changed("## 2. a.txt\n", "## ?. a.txt\n"), "unfilled entries remain"},
			"unwritten": {changed("\nwhy a\n", "\n<!-- why: -->\n"), "unfilled why-comments remain"},
			"duplicate": {changed("## 1. src/c.txt\n", "## 1. a.txt\n"), "duplicate paths in walkthrough"},
			"keyed":     {changed("\nwhy a\n", "\n> key: because\n"), "the > key marker takes no value"},
			"gone":      {changed("## 2. a.txt\n", "## 2. gone.txt\n"), "in the walkthrough but not changed in the PR: gone.txt"},
		}) {
			refused(r, drafting("--build", "--force", "--from", outside(r, name+".md", c.text), plain), c.says)
		}
		missing := r.tmp + "/nothing-here.md"
		refused(r, drafting("--build", "--force", "--from", missing, plain), "could not read "+missing)
		// What is wrong is the source, so neither the draft nor --force come up.
		const prose = "just some prose, no order\n"
		source := outside(r, "prose.md", prose)
		refused(r, drafting("--build", "--force", "--from", source, plain), "no entries found in "+source).
			omits("review-walkthrough", "--force")
		before := private(r)
		r.reviewIn(prose, drafting("--build", "--force", "--from", "-", plain)...).exits(1).refuses("no entries found in standard input")
		r.equal(private(r), before)
	})
	test("a source that cannot be read as a file is refused by name", func(r *repo) {
		installed(r)
		dir := r.tmp + "/adir"
		r.mkdir(dir)
		refused(r, drafting("--build", "--force", "--from", dir, plain), "could not read "+dir)
	})
	test("a source that cannot be read as a file is refused by name: without permission", func(r *repo) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			r.Skip("every file is readable here")
		}
		r.log.off = "the container that writes the transcripts can read every file"
		installed(r)
		locked := outside(r, "locked.md", order)
		if err := os.Chmod(locked, 0); err != nil {
			r.Fatal(err)
		}
		refused(r, drafting("--build", "--force", "--from", locked, plain), "could not read "+locked)
	})
	// There is nobody to write the end of the input, so waiting for it would hang.
	explains := func(r *repo, stdin *os.File) {
		r.Helper()
		before, files := r.snapshot(), private(r)
		cmd, stdout, stderr := r.command("", "git", append([]string{"review"}, drafting("--build", "--from", "-", plain)...)...)
		cmd.Stdin = stdin
		res := r.finished(cmd, cmd.Run(), stdout, stderr).exits(1).refuses("--from - reads the draft from standard input")
		r.contains(res.stderr, "or pass --from <file>")
		r.sameState(before)
		r.equal(private(r), files)
	}
	test("--from - with a terminal on standard input explains instead of hanging", func(r *repo) {
		if openTerminal == nil {
			r.Skip("the next one checks it here with another device")
		}
		terminal, hangUp, err := openTerminal()
		if err != nil {
			r.Fatal(err)
		}
		defer hangUp()
		explains(r, terminal)
	})
	test("--from - with a terminal on standard input explains instead of hanging: nor another device", func(r *repo) {
		null, err := os.Open(os.DevNull)
		if err != nil {
			r.Fatal(err)
		}
		defer null.Close()
		explains(r, null)
	})
	const needsFile = "--from requires a file (or - for standard input)"
	test("every illegal combination of the new flags is refused with its own message", func(r *repo) {
		const onlyBuild = "--from applies only to git review walkthrough draft --build"
		r.git("switch", "--quiet", plain)
		for _, c := range []struct {
			args []string
			says string
		}{
			{drafting("--stdout", "--build", plain), "--stdout writes the skeleton; --build validates one. Use one or the other"},
			{drafting("--stdout", "--force", plain), "--stdout writes no file, so there is nothing to force"},
			{drafting("--stdout", "--from", "../x.md", plain), onlyBuild},
			{drafting("--from", "../x.md", plain), onlyBuild},
			{drafting("--build", "--from", "a.md", "--from", "b.md", plain), "--from given more than once"},
			{drafting("--build", "--from"), needsFile},
			{drafting("--build", "--from=", plain), needsFile},
			{[]string{"walkthrough", "build", "--stdout"}, "init --stdout"},
			{[]string{"walkthrough", "init", "--from", "x.md"}, "build --from"},
			{[]string{"walkthrough", "guide", "--stdout"}, "a guide has no skeleton"},
		} {
			refused(r, c.args, c.says)
		}
		r.absent(".git/review-walkthrough")
		r.equal(r.git("status", "--porcelain"), "")
	})
	test("--build --force keeps its old refusal when no --from is given", func(r *repo) {
		do(r, plain)
		refused(r, drafting("--build", "--force", plain), "--force applies only when creating a draft, not to --build")
	})
	test("--from replaces a stored draft only with --force", func(r *repo) {
		installed(r)
		second := outside(r, "second.md", strings.Replace(order, "\nwhy a\n", "\na different why\n", 1))
		refused(r, drafting("--build", "--from", second, plain), "already exists; pass --force to overwrite")
		do(r, "--build", "--force", "--from", second, plain)
		r.equal(r.prose(draft), strings.Replace(built, "\nwhy a\n", "\na different why\n", 1))
	})
}
