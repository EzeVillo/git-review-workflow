package suite

import (
	"strings"
	"testing"
)

// A walkthrough that exists is brought up to date with the PR: what someone wrote
// stays, and only what changed is asked for.
func TestWalkthroughUpdate(t *testing.T) {
	const (
		x, draft = "feature/x", draftsDir + "feature/x.md"
		counter  = "the delicate bit is the counter"
		built    = "built " + walkthroughFile
		older    = "written against an older version of their file"
		empty    = "<!-- why: -->\n"
	)
	authored := walkthroughText(counter, "a.txt\n> key\nwhy a", "b.txt\nwhy b")
	plainText := walkthroughText("", "a.txt\nwhy a", "b.txt\nwhy b")
	pair := project("", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.branch(x, "develop")
		r.commit("c1", "a.txt", "a1\na2\n", "b.txt", "b1\nb2\n")
	})
	test := func(name string, fn func(*repo)) {
		pair.run(t, name, func(r *repo) {
			r.git("switch", "--quiet", x)
			fn(r)
		})
	}
	walkthrough := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"walkthrough"}, args...)...)
	}
	// finished has the walkthrough of the author, written and built.
	finished := func(name string, fn func(*repo)) {
		test(name, func(r *repo) {
			r.write(walkthroughFile, authored)
			walkthrough(r, "build").ok()
			fn(r)
		})
	}
	// at is an entry as build leaves it at the current commit.
	at := func(r *repo, entry string) string {
		r.Helper()
		path, why, _ := strings.Cut(entry, "\n")
		_, path, _ = strings.Cut(path, ". ")
		anchor := "> at: " + r.id("HEAD:"+path) + "\n"
		if key, rest, marked := strings.Cut(why, "> key\n"); marked && key == "" {
			return "## " + strings.SplitN(entry, "\n", 2)[0] + "\n> key\n" + anchor + rest
		}
		return "## " + strings.SplitN(entry, "\n", 2)[0] + "\n" + anchor + why
	}
	// entries are the text from the first entry on.
	entries := func(r *repo, path string) string {
		r.Helper()
		text := r.read(path)
		for _, first := range []string{"\n## 1. ", "\n## ?. "} {
			if before, _, found := strings.Cut(text, first); found {
				return text[len(before)+1:]
			}
		}
		r.Fatalf("no entries:\n%s", text)
		return ""
	}
	grow := func(r *repo) { r.Helper(); r.commit("c2", "c.txt", "new\n") }
	change := func(r *repo) { r.Helper(); r.commit("c2", "a.txt", "a1\na2\na3\n") }

	// ---- init ----

	finished("init updates an existing walkthrough instead of refusing", func(r *repo) {
		kept := entries(r, walkthroughFile)
		r.equal(kept, at(r, "1. a.txt\n> key\nwhy a\n\n")+at(r, "2. b.txt\nwhy b\n\n"))
		grow(r)
		walkthrough(r, "init").ok().says("updated "+walkthroughFile, "2 kept, 1 added, 0 dropped")
		r.equal(strings.TrimRight(entries(r, walkthroughFile), "\n"), kept+"## ?. c.txt\n<!-- why: -->")
		r.contains(r.read(walkthroughFile), "\n## Heads-up\n\n"+counter+"\n\n")
	})
	finished("init drops entries whose file left the range and names them on stderr", func(r *repo) {
		r.commit("revert-b", "b.txt", "b1\n")
		res := walkthrough(r, "init").ok().says("1 dropped")
		for _, part := range []string{"the PR no longer changes these files", "b.txt", "git checkout -- " + walkthroughFile} {
			r.contains(res.stderr, part)
		}
		r.equal(strings.TrimRight(entries(r, walkthroughFile), "\n"), strings.TrimRight(at(r, "1. a.txt\n> key\nwhy a\n"), "\n"))
	})
	test("init update keeps an unnumbered entry that already has prose", func(r *repo) {
		r.write(walkthroughFile, "# Walkthrough\n\n## Heads-up\n\ncareful here\n\n## ?. a.txt\nhalf-written why\n\n## ?. b.txt\n"+empty)
		grow(r)
		walkthrough(r, "init").ok().says("2 kept, 1 added")
		r.equal(strings.TrimRight(entries(r, walkthroughFile), "\n"),
			"## ?. a.txt\nhalf-written why\n\n## ?. b.txt\n"+empty+"\n## ?. c.txt\n<!-- why: -->")
		r.contains(r.read(walkthroughFile), "\ncareful here\n")
	})
	test("init update carries an unfilled heads-up placeholder through", func(r *repo) {
		const placeholder = "<!-- heads-up: the delicate parts of this PR, in a few lines. -->"
		r.write(walkthroughFile, walkthroughText(placeholder, "a.txt\nwhy a", "b.txt\nwhy b"))
		grow(r)
		walkthrough(r, "init").ok()
		text := r.read(walkthroughFile)
		r.contains(text, "\n"+placeholder+"\n")
		r.write(walkthroughFile, strings.NewReplacer("## ?. c.txt", "## 3. c.txt", "\n"+empty, "\nwhy c\n").Replace(text))
		r.refused([]string{"walkthrough", "build"}, "heads-up placeholder is still there")
	})
	finished("init update tells whoever fills it in to leave finished entries alone", func(r *repo) {
		grow(r)
		walkthrough(r, "init").ok()
		text := r.read(walkthroughFile)
		r.contains(text, "Update the reading order for this PR")
		r.contains(text, "are FINISHED: leave them exactly as they are")
		r.lacks(text, "The entries below are")
	})
	finished("init --force still discards everything and writes a blank skeleton", func(r *repo) {
		walkthrough(r, "init", "--force").ok().says("wrote " + walkthroughFile)
		r.equal(strings.TrimRight(entries(r, walkthroughFile), "\n"), "## ?. a.txt\n"+empty+"\n## ?. b.txt\n<!-- why: -->")
		r.lacks(r.read(walkthroughFile), counter)
	})
	finished("init update over a current walkthrough changes not one entry", func(r *repo) {
		before := entries(r, walkthroughFile)
		walkthrough(r, "init").ok().says("2 kept, 0 added, 0 dropped")
		r.equal(strings.TrimRight(entries(r, walkthroughFile), "\n"), strings.TrimRight(before, "\n"))
		r.contains(r.read(walkthroughFile), "\n"+counter+"\n")
	})
	test("init --stdout writes nothing and names build --from as the way back", func(r *repo) {
		before := r.snapshot()
		walkthrough(r, "init", "--stdout").ok().says("# Walkthrough", "## ?. a.txt", "git review walkthrough build --from <file>").
			omits("validate and write with:  git review walkthrough build")
		r.sameState(before)
	})
	finished("init --stdout over an existing walkthrough prints the update, file untouched", func(r *repo) {
		grow(r)
		before := r.snapshot()
		r.contains(walkthrough(r, "init", "--stdout").ok().stdout, entries(r, walkthroughFile)+"## ?. c.txt\n"+empty)
		r.sameState(before)
	})
	test("init --stdout --force is refused", func(r *repo) {
		r.refused([]string{"walkthrough", "init", "--stdout", "--force"}, "nothing to force")
	})

	// ---- the same for a draft ----

	const reviewers = "# Walkthrough\n\n## Heads-up\n\nread the counter first\n\n## 1. a.txt\nreviewer why a\n\n## 2. b.txt\nreviewer why b\n"
	drafted := func(name string, fn func(*repo)) {
		test(name, func(r *repo) {
			r.write(draft, reviewers)
			fn(r)
		})
	}
	drafted("draft updates an existing draft instead of refusing", func(r *repo) {
		grow(r)
		walkthrough(r, "draft", "--offline", x).ok().says("updated ", "2 kept, 1 added")
		r.equal(strings.TrimRight(entries(r, draft), "\n"),
			"## 1. a.txt\nreviewer why a\n\n## 2. b.txt\nreviewer why b\n\n## ?. c.txt\n<!-- why: -->")
		r.contains(r.read(draft), "\nread the counter first\n")
	})
	drafted("draft update names the dropped entries and offers no way back", func(r *repo) {
		r.commit("revert-b", "b.txt", "b1\n")
		walkthrough(r, "draft", "--offline", x).ok().says("1 entry/entries dropped", "b.txt").omits("git checkout --")
		r.equal(strings.TrimRight(entries(r, draft), "\n"), "## 1. a.txt\nreviewer why a")
	})
	drafted("draft --force still discards everything and writes a blank skeleton", func(r *repo) {
		walkthrough(r, "draft", "--offline", "--force", x).ok().says("wrote ").omits("kept")
		r.equal(strings.TrimRight(entries(r, draft), "\n"), "## ?. a.txt\n"+empty+"\n## ?. b.txt\n<!-- why: -->")
	})
	drafted("draft update over a current draft changes not one entry", func(r *repo) {
		before := entries(r, draft)
		walkthrough(r, "draft", "--offline", x).ok().says("2 kept, 0 added, 0 dropped")
		r.equal(strings.TrimRight(entries(r, draft), "\n"), strings.TrimRight(before, "\n"))
	})

	// ---- build --from ----

	const order = "../order.md"
	test("build --from installs a walkthrough written outside the work tree", func(r *repo) {
		r.write(order, "# Walkthrough\n\n## Heads-up\n\nwatch the counter\n\n## 2. a.txt\nwhy a\n\n## 1. b.txt\nwhy b\n")
		walkthrough(r, "build", "--from", order).ok().says(built)
		r.equal(r.prose(walkthroughFile), walkthroughText("watch the counter", "b.txt\nwhy b", "a.txt\nwhy a"))
	})
	test("build --from - reads standard input", func(r *repo) {
		r.reviewIn(plainText, "walkthrough", "build", "--from", "-").ok().says(built)
		r.equal(r.prose(walkthroughFile), plainText)
	})
	finished("build --from validates by the same rules and leaves the old file intact", func(r *repo) {
		r.write("../short.md", walkthroughText("", "a.txt\nwhy a"))
		r.write("../unfilled.md", strings.Replace(plainText, "## 1.", "## ?.", 1))
		for file, says := range sorted(map[string]string{"short": "missing from the walkthrough: b.txt", "unfilled": "unfilled entries remain", "nope": "could not read"}) {
			r.refused([]string{"walkthrough", "build", "--from", "../" + file + ".md"}, says)
		}
	})
	finished("build --from does not demand --force over an existing walkthrough", func(r *repo) {
		text := walkthroughText("", "b.txt\nnew why b", "a.txt\nnew why a")
		r.write(order, text)
		walkthrough(r, "build", "--from", order).ok()
		r.equal(r.prose(walkthroughFile), text)
	})
	test("build rejects --stdout and init rejects --from", func(r *repo) {
		r.refused([]string{"walkthrough", "build", "--stdout"}, "init --stdout")
		r.refused([]string{"walkthrough", "init", "--from", "../x.md"}, "build --from")
	})

	// ---- which version of the file each why is about ----

	finished("build stamps an at anchor under every entry", func(r *repo) {
		r.equal(entries(r, walkthroughFile), at(r, "1. a.txt\n> key\nwhy a\n\n")+at(r, "2. b.txt\nwhy b\n\n"))
	})
	finished("anchors are not duplicated across rebuilds", func(r *repo) {
		before := r.read(walkthroughFile)
		walkthrough(r, "build").ok()
		walkthrough(r, "build").ok()
		r.file(walkthroughFile, before)
		r.equal(strings.Count(before, "\n> at: "), 2)
	})
	finished("build notes the whys whose file changed since they were written", func(r *repo) {
		change(r)
		walkthrough(r, "build").ok().says(older, "a.txt", built).omits("b.txt")
		r.equal(entries(r, walkthroughFile), at(r, "1. a.txt\n> key\nwhy a\n\n")+at(r, "2. b.txt\nwhy b\n\n"))
		walkthrough(r, "build").ok().omits(older)
	})
	finished("build --check reports stale whys without writing", func(r *repo) {
		change(r)
		before := r.snapshot()
		walkthrough(r, "build", "--check").ok().says(older, "walkthrough ok")
		r.sameState(before)
	})
	test("an unanchored walkthrough is never reported as stale", func(r *repo) {
		r.write(walkthroughFile, plainText)
		change(r)
		walkthrough(r, "build").ok().says(built).omits(older)
	})
	finished("the anchor never reaches the reviewer", func(r *repo) {
		r.commit("walkthrough")
		r.git("switch", "--quiet", "develop")
		r.review("start", "--offline", x).ok()
		r.review("status", "--why", "a.txt").prints("why a")
	})

	// ---- what a client reads about it ----

	// state is the row of the walkthrough. Without a branch it ends before.
	state := func(r *repo, state, progress, branch string, args ...string) {
		r.Helper()
		want := "walkthrough\t" + state + "\t" + r.work + "/" + walkthroughFile + "\t" + progress
		if branch != "" {
			want += "\t" + branch
		}
		r.equal(r.review(append([]string{"config", "--porcelain"}, args...)...).ok().rows("walkthrough"), want)
	}
	const all = "3\t3"
	test("config --porcelain reports the walkthrough as absent when there is none", func(r *repo) {
		state(r, "absent", "0\t0", x)
	})
	for _, name := range []string{"config --porcelain reports in-sync right after a build", "the walkthrough row names the branch it annotates", "the reported walkthrough path is absolute and openable"} {
		finished(name, func(r *repo) { state(r, "in-sync", all, x) })
	}
	finished("config --porcelain reports the walkthrough with a branch argument too", func(r *repo) {
		state(r, "in-sync", all, x, "--offline", x)
	})
	finished("a detached HEAD omits the branch field and still reports the row", func(r *repo) {
		r.git("switch", "--quiet", "--detach")
		state(r, "in-sync", all, "")
	})
	finished("committing the walkthrough itself does not make it stale", func(r *repo) {
		r.commit("walkthrough")
		state(r, "in-sync", all, x)
	})
	finished("config --porcelain reports stale once the PR moves on", func(r *repo) {
		r.commit("walkthrough")
		grow(r)
		state(r, "stale", all, x)
	})
	finished("a file the walkthrough already covers changing is stale too", func(r *repo) {
		r.commit("walkthrough")
		change(r)
		state(r, "stale", all, x)
	})
	test("a walkthrough with no instruction block reports unknown, not stale", func(r *repo) {
		r.write(walkthroughFile, plainText)
		state(r, "unknown", "2\t2", x)
	})
	test("the walkthrough progress pair counts the heads-up like the drafts do", func(r *repo) {
		walkthrough(r, "init").ok()
		state(r, "in-sync", "0\t3", x)
	})
	finished("with the tip gone from the clone it is unknown, never superseded", func(r *repo) {
		tip := "       tip   " + r.id("HEAD")
		text := r.read(walkthroughFile)
		r.contains(text, tip)
		r.write(walkthroughFile, strings.Replace(text, tip, "       tip   "+strings.Repeat("0", 40), 1))
		state(r, "unknown", all, x)
	})

	// ---- the walkthrough of another PR ----

	const login, foreign = "el flujo de login entra por aca", "not this PR's"
	// merged leaves in the base the walkthrough of a PR that was merged, and stands
	// on a new branch that touches one of its files.
	merged := func(name string, fn func(*repo)) {
		test(name, func(r *repo) {
			r.branch("feature/login", x)
			r.commit("feat: login", "a.txt", "a1\na2\nlogin\n")
			r.write(walkthroughFile, walkthroughText("el login toca la sesion", "a.txt\n"+login, "b.txt\nla query de usuario"))
			walkthrough(r, "build").ok()
			r.commit("docs: walkthrough")
			r.git("switch", "--quiet", "develop")
			r.git("merge", "--quiet", "--no-ff", "-m", "merge login", "feature/login")
			r.branch("feature/mfa", "develop")
			r.commit("feat: mfa", "a.txt", "a1\na2\nlogin\nmfa\n")
			fn(r)
		})
	}
	merged("init starts over on a walkthrough that came in with a merge", func(r *repo) {
		walkthrough(r, "init").ok().says(foreign, "came in with the merge", "git checkout -- "+walkthroughFile)
		text := r.read(walkthroughFile)
		r.equal(headings(text), "?. a.txt")
		r.lacks(text, login)
		r.lacks(text, "el login toca la sesion")
	})
	merged("starting over needs no --force, and the old one is still in git", func(r *repo) {
		before := r.read(walkthroughFile)
		walkthrough(r, "init").ok()
		r.git("checkout", "--", walkthroughFile)
		r.file(walkthroughFile, before)
		r.contains(before, login)
	})
	merged("config --porcelain calls it superseded, not stale", func(r *repo) {
		state(r, "superseded", all, "feature/mfa")
	})
	finished("a walkthrough of this PR is never called superseded", func(r *repo) {
		grow(r)
		state(r, "stale", all, x)
		walkthrough(r, "init").ok().says("2 kept").omits(foreign)
	})
}
