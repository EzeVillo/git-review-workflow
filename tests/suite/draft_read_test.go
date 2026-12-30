package suite

import (
	"strings"
	"testing"
)

// A review reads the draft of the reviewer before the walkthrough of the author, in
// every command, and says which of the two it is when one of them changes.
func TestDraftRead(t *testing.T) {
	const (
		x, compared = "feature/x", "origin/feature/x"
		draft       = draftsDir + x + ".md"
		sidecar     = walkthroughFile
		whole       = "whole\tnone"
		noneApply   = "but none of its entries apply"
		moved       = "HEAD has moved off"
		corrupt     = "corrupt metadata"
		gone        = "the walkthrough this review was reading is gone"
		redraft     = "git review walkthrough draft "
	)
	author := walkthroughText("", "a.txt\nAUTHOR says read a first", "b.txt\nAUTHOR on b", "src/c.txt\nAUTHOR on c")
	order := walkthroughText("", "src/c.txt\nREVIEWER says start at c", "b.txt\nREVIEWER on b", "a.txt\nREVIEWER on a", sidecar+"\nREVIEWER on the author's own file")
	keyed := strings.NewReplacer("src/c.txt\n", "src/c.txt\n> key\n", "b.txt\n", "b.txt\n> key\n").Replace(order)
	// inFour are the four files in the order of the PR, with the keys given.
	inFour := func(keys ...string) string {
		var entries []string
		for i, file := range []string{"a.txt", "b.txt", "src/c.txt", sidecar} {
			entries = append(entries, file+"\n"+keys[i]+"why "+file)
		}
		return walkthroughText("", entries...)
	}
	const key = "> key\n"
	guided := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch(x, "develop")
		r.commit("work", "a.txt", "a1\na2\n", "b.txt", "b1\nb2\n", "src/c.txt", "hello\n", sidecar, author)
		r.push()
	})
	test := func(name string, fn func(*repo)) { guided.run(t, name, fn) }
	start := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"start"}, append(args, x)...)...).ok()
	}
	// reads checks where the review of this source is, and on whose order.
	reads := func(r *repo, source, position string, fromDraft bool) *result {
		r.Helper()
		if position != whole {
			position = "walk\tapplied\t" + position
		}
		res := r.review("status", "--porcelain").ok().position(source, position)
		want := ""
		if fromDraft {
			want = "draft\t" + r.work + "/" + draft
		}
		r.equal(res.rows("draft", 1, 2), want)
		return res
	}
	// recorded is the cursor that the review keeps, and how many entries it counts.
	recorded := func(r *repo, step, count string) {
		r.Helper()
		r.equal(r.meta(x, "reviewwalkstep")+" of "+r.meta(x, "reviewwalkcount"), step+" of "+count)
	}
	why := func(r *repo, file, want string) { r.Helper(); r.review("status", "--why", file).prints(want) }
	unguided := func(r *repo) {
		r.Helper()
		r.git("switch", "--quiet", x)
		r.git("rm", "--quiet", sidecar)
		r.commit("drop the walkthrough")
		r.push()
		r.git("switch", "--quiet", "develop")
	}

	const onC, onA = "1\t4\t4\tsrc/c.txt\t0", "1\t4\t4\ta.txt\t0"
	test("with no draft the review reads the author's walkthrough", func(r *repo) {
		start(r)
		reads(r, x, onA, false)
		r.review("status").ok().says("on a.txt").omits("(draft)")
	})
	test("a draft takes precedence over the author's walkthrough", func(r *repo) {
		r.write(draft, order)
		start(r)
		reads(r, x, onC, true)
		r.review("status").ok().says("walk (draft)", "on src/c.txt")
	})
	test("a draft is readable without ever running --build", func(r *repo) {
		r.write(draft, order)
		start(r)
		r.equal(reads(r, x, onC, true).rows("entry", 3), "src/c.txt\nb.txt\na.txt\n"+sidecar)
		r.review("next").ok().says("[2/4] b.txt")
		r.file(draft, order)
	})
	test("every surface of one review reads the same walkthrough", func(r *repo) {
		r.write(draft, order)
		start(r).says("[1/4] src/c.txt", "REVIEWER says start at c").omits("AUTHOR")
		why(r, "src/c.txt", "REVIEWER says start at c")
		r.review("next").ok().says("[2/4] b.txt", "REVIEWER on b").omits("AUTHOR")
		why(r, "b.txt", "REVIEWER on b")
		r.review("prev").ok().says("[1/4] src/c.txt", "REVIEWER says start at c").omits("AUTHOR")
		r.review("list").ok().says("walk (draft) [1/4]")
	})
	test("deleting the draft hands the review back to the author's order", func(r *repo) {
		r.write(draft, order)
		start(r)
		reads(r, x, onC, true)
		r.remove(draft)
		reads(r, x, onA, false)
		r.review("status").ok().says("on a.txt").omits("(draft)")
		why(r, "a.txt", "AUTHOR says read a first")
	})
	test("the draft is normalised like any walkthrough: CRLF and a BOM", func(r *repo) {
		r.write(draft, bom+crlf(order))
		start(r).says("4 entries", "[1/4] src/c.txt")
		reads(r, x, onC, true)
		why(r, "src/c.txt", "REVIEWER says start at c")
	})

	// ---- a draft that orders nothing ----

	test("a draft whose entries are all out of range degrades to whole with a note", func(r *repo) {
		r.write(draft, walkthroughText("", "nothing/here.txt\nstale entry for a file this PR does not touch"))
		start(r).says("reviewing the whole diff", "you have a walkthrough draft for feature/x, "+noneApply).
			omits("feature/x has a walkthrough, but")
		r.equal(r.meta(x, "reviewmode"), "")
	})
	test("an author walkthrough that no longer applies offers the draft the assistant offers", func(r *repo) {
		r.advance(x, "stale", sidecar, "# Walkthrough\n\n## 1. gone.txt\nstale\n")
		start(r).says("feature/x has a walkthrough, "+noneApply, "to read it in an order of your own instead: git review walkthrough draft feature/x")
		r.equal(r.meta(x, "reviewmode"), "")
	})
	for name, blank := range sorted(map[string]string{
		"an empty draft falls back to the author's walkthrough instead of hiding it": "",
		"a whitespace-only draft falls back the same way":                            "\n\n   \n\t\n",
	}) {
		test(name, func(r *repo) {
			r.write(draft, blank)
			start(r).says("[1/4] a.txt", "AUTHOR says read a first")
			reads(r, x, onA, false)
			r.review("status").ok().says("mode    walk ").omits("walk (draft)")
		})
	}
	test("an empty draft on a PR with no walkthrough says so instead of nothing", func(r *repo) {
		unguided(r)
		r.write(draft, "")
		start(r).says("your walkthrough draft for feature/x is empty", redraft+"feature/x --force")
		reads(r, x, whole, false)
	})
	test("--keys over an empty draft blames the draft, not the PR", func(r *repo) {
		unguided(r)
		r.write(draft, "")
		r.refused([]string{"start", "--keys", x}, "your draft for feature/x is empty")
		r.reviewBranches("")
	})
	test("--keys over an empty draft still finds the author's keys", func(r *repo) {
		r.advance(x, "keys", sidecar, inFour(key, "", "", ""))
		r.write(draft, "")
		start(r, "--keys").says("keys-only: 1 key", "[1/1] a.txt")
		reads(r, x, "1\t1\t1\ta.txt\t1", false)
	})
	test("a draft naming a path with an accent and a space reads it", func(r *repo) {
		const accented = "src/métricas de sesión.js"
		r.advance(x, "accents", accented, "x\n")
		text := walkthroughText("", accented+"\n> key\nREVIEWER starts on the accented one", "a.txt\nREVIEWER on a", "b.txt\nREVIEWER on b", "src/c.txt\nREVIEWER on c")
		r.write(draft, text)
		r.review("walkthrough", "draft", "--build", x).ok().omits("not changed in the PR", "missing from the walkthrough")
		r.equal(r.prose(draft), text)
		started := start(r).says("[1/5] "+accented+"  (key)", "REVIEWER starts on the accented one")
		var uncovered []string
		for line := range strings.Lines(started.all()) {
			if _, files, found := strings.Cut(line, "not in the walkthrough are added"); found {
				uncovered = append(uncovered, strings.TrimSpace(files[strings.LastIndex(files, ": ")+2:]))
			}
		}
		r.equal(strings.Join(uncovered, "\n"), sidecar)
		reads(r, x, "1\t5\t5\t"+accented+"\t1", true)
	})
	test("a corrupt draft never aborts the review", func(r *repo) {
		r.write(draft, "not a walkthrough at all\n\x01\x02\n")
		start(r).says("reviewing the whole diff")
		// The last field is about the walkthrough of the PR, which is there and applies.
		status := r.porcelain().position(x, "whole\tapplied")
		r.equal(status.rows("draft"), "")
		r.review("status").ok().says("mode    whole").omits("(draft)")
		r.refused([]string{"next"}).omits("(draft)")
	})

	// ---- a draft that changes under the review ----

	test("deleting the draft names the real cause even when the PR has a walkthrough", func(r *repo) {
		r.write(draft, keyed)
		start(r, "--keys").says("2 keys")
		r.remove(draft)
		r.refused([]string{"status"}, gone, redraft+"feature/x").omits(moved, "git reset --soft")
	})
	test("emptying the draft mid-review says empty, and names a command that works", func(r *repo) {
		r.write(draft, keyed)
		start(r, "--keys")
		r.review("next").ok()
		r.write(draft, "")
		r.refused([]string{"status"}, gone, "the file is now empty", redraft+"--force feature/x").exits(1).omits("no longer exists")
		r.review("walkthrough", "draft", "--force", x).ok()
		r.equal(r.pending(draft), "a.txt\nb.txt\nsrc/c.txt")
	})
	test("following the redraft the CLI suggests never answers corrupt metadata", func(r *repo) {
		r.write(draft, keyed)
		start(r, "--keys")
		r.review("next").ok()
		recorded(r, "2", "2")
		r.remove(draft)
		r.refused([]string{"status"}, redraft+"feature/x").exits(1)
		r.review("walkthrough", "draft", x).ok()
		r.refused([]string{"status"}, "has no entries in this review's range", redraft+"--build feature/x").exits(1).omits(corrupt, moved)
		r.write(draft, keyed[:strings.Index(keyed, "## 4.")])
		r.review("walkthrough", "draft", "--build", x).ok()
		reads(r, x, "2\t2\t2\tb.txt\t1", true)
		r.review("status").ok().says("walk (draft)", "[2/2] on b.txt")
	})
	test("editing your own draft shorter re-seats the cursor instead of blaming HEAD", func(r *repo) {
		r.write(draft, inFour(key, key, key, key))
		start(r, "--keys")
		r.review("next").ok()
		r.review("next").ok()
		recorded(r, "3", "4")
		before := r.snapshot()
		r.write(draft, inFour(key, "", "", key))
		r.review("status").ok().says("your walkthrough draft for feature/x now has 2 entries in this review's range", "the cursor was at 3 and moved to 2").
			omits(moved, "git reset --soft")
		r.unchanged(before, "branch", "head", "index", "worktree")
		recorded(r, "2", "2")
		r.review("status").ok().says("[2/2] on " + sidecar).omits("moved to 2")
		r.review("prev").ok().says("[1/2] a.txt")
	})
	test("re-seating the cursor survives a config write it cannot make", func(r *repo) {
		r.write(draft, inFour(key, key, key, key))
		start(r, "--keys")
		r.review("next").ok()
		r.review("next").ok()
		recorded(r, "3", "4")
		r.write(draft, inFour(key, key, "", ""))
		const locked = ".git/config.lock"
		r.write(locked, "")
		reads(r, x, "2\t2\t2\tb.txt\t1", true)
		recorded(r, "3", "4")
		r.review("status").ok().says("[2/2] on b.txt")
		recorded(r, "3", "4")
		r.file(locked, "")
		r.remove(locked)
		reads(r, x, "2\t2\t2\tb.txt\t1", true)
		recorded(r, "2", "2")
	})
	// onAuthorKeys opens the review on three keys of the author, before any draft.
	onAuthorKeys := func(r *repo) {
		r.Helper()
		r.advance(x, "author marks three keys", sidecar, walkthroughText("", "a.txt\n> key\nAUTHOR on a", "b.txt\n> key\nAUTHOR on b", "src/c.txt\n> key\nAUTHOR on c"))
		start(r, "--keys")
		r.unset("branch.review/feature/x.reviewwalkfromdraft")
		r.equal(r.meta(x, "reviewdraft"), x)
	}
	test("a draft written mid-review re-seats the cursor instead of blaming the metadata", func(r *repo) {
		onAuthorKeys(r)
		r.review("next").ok()
		r.review("next").ok()
		recorded(r, "3", "3")
		before := r.snapshot()
		r.write(draft, walkthroughText("", "src/c.txt\n> key\nREVIEWER says start at c", "b.txt\nREVIEWER on b", "a.txt\nREVIEWER on a"))
		r.review("status").ok().says("your walkthrough draft for feature/x now has 1 entry in this review's range", "the cursor was at 3 and moved to 1").
			omits(corrupt, moved)
		r.unchanged(before, "branch", "head", "index", "worktree")
		recorded(r, "1", "1")
		why(r, "src/c.txt", "REVIEWER says start at c")
	})
	test("a draft written mid-review with no entry in range names the draft, not corrupt metadata", func(r *repo) {
		onAuthorKeys(r)
		r.review("next").ok()
		r.write(draft, walkthroughText("", "src/c.txt\nREVIEWER says start at c", "b.txt\nREVIEWER on b"))
		r.refused([]string{"status"}, "your walkthrough draft for feature/x has no entries in this review's range", redraft+"--build feature/x").
			exits(1).omits(corrupt, moved)
		recorded(r, "2", "3")
	})
	test("a stray commit under a draft review still gets the HEAD diagnostic", func(r *repo) {
		r.write(draft, order)
		start(r)
		r.review("next").ok()
		r.review("next").ok()
		r.git("commit", "--quiet", "-m", "the stray commit")
		before := r.snapshot()
		r.review("status").exits(3).says("HEAD has moved off this review's base", "did you run git commit?").omits("moved to")
		r.sameState(before)
		recorded(r, "3", "4")
	})

	// ---- compare ----

	test("compare on a branch with a draft reads the draft", func(r *repo) {
		r.write(draft, order)
		r.review("compare", "develop", x).ok().says("[1/4] src/c.txt")
		reads(r, x, onC, true)
	})
	test("compare on a remote-tracking branch keeps reading the draft afterwards", func(r *repo) {
		r.write(draft, order)
		r.review("compare", "develop", compared).ok().says("[1/4] src/c.txt")
		r.equal(r.meta(compared, "reviewdraft"), x)
		r.equal(r.meta(compared, "reviewwalkfromdraft"), "1")
		reads(r, compared, onC, true)
		r.review("status").ok().says("walk (draft)", "on src/c.txt")
		why(r, "src/c.txt", "REVIEWER says start at c")
		r.review("next").ok().says("[2/4] b.txt")
		reads(r, compared, "2\t4\t4\tb.txt\t0", true)
		r.review("list").ok().says("walk (draft) [2/4]")
	})
	test("compare between loose revisions reads the author's walkthrough", func(r *repo) {
		r.write(draft, order)
		r.review("compare", r.id("origin/develop"), r.id(compared)).ok().says("[1/4] a.txt", "AUTHOR says read a first").omits("REVIEWER")
		status := r.porcelain()
		r.equal(status.rows("state", 5, 7, 8, 9, 10, 11), "walk\t"+onA)
		r.equal(status.rows("draft"), "")
		r.review("status").ok().says("on a.txt").omits("(draft)")
	})
}

// What a client shows of a draft that is still being written: how many of its parts
// are ready, out of how many.
func TestDraftProgress(t *testing.T) {
	const (
		x, draft    = "feature/x", draftsDir + "feature/x.md"
		blank       = "<!-- why: -->"
		placeholder = "<!-- heads-up: the delicate parts of this PR, in a few lines. DELETE this whole\n     comment and write it as plain text. -->"
		unwritten   = "the heads-up placeholder is still there"
	)
	pair := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n")
		r.push()
		r.branch(x, "develop")
		r.commit("work", "a.txt", "a1\na2\n", "src/c.txt", "hello\n")
		r.push()
	})
	both := func(a, c string) string { return walkthroughText("", "a.txt\n"+a, "src/c.txt\n"+c) }
	progress := func(r *repo, want string) {
		r.Helper()
		r.equal(r.review("config", "--porcelain").clean().rows("draft", 2, 4, 5), x+"\t"+want)
	}
	build := []string{"walkthrough", "draft", "--build", x}

	for name, stages := range sorted(map[string][][2]string{
		"an entry needs both a number and a why to count": {
			{strings.Replace(both("this one has a why but no position", blank), "## 1.", "## ?.", 1), "0\t2"},
			{both("now it has both", blank), "1\t2"},
			{both("now it has both", "and so does this one"), "2\t2"},
		},
		"the key marker on its own is not a why":                       {{both("> key", "a real why"), "1\t2"}},
		"the key marker spelled any other way is not a why either":     {{both("> Key", ">KEY"), "0\t2"}},
		"reserved markers other than key do not count as a why either": {{both("> key\n> at: 12", "a real why"), "1\t2"}},
	}) {
		pair.run(t, name, func(r *repo) {
			for _, stage := range stages {
				r.write(draft, stage[0])
				progress(r, stage[1])
			}
		})
	}
	pair.run(t, "a freshly generated skeleton reports zero of N", func(r *repo) {
		r.review("walkthrough", "draft", x).ok()
		r.equal(r.pending(draft), "a.txt\nsrc/c.txt")
		progress(r, "0\t3")
	})
	pair.run(t, "annotated never reaches total while one mark is missing", func(r *repo) {
		r.review("walkthrough", "draft", x).ok()
		text := r.read(draft)
		r.equal(strings.Count(text, blank), 2)
		r.write(draft, strings.NewReplacer("## ?. a.txt", "## 1. a.txt", blank, "why prose").Replace(text))
		progress(r, "1\t3")
	})
	for name, c := range sorted(map[string]struct {
		draft, progress string
		// refused is why build rejects it, if it does.
		refused string
	}{
		"the heads-up placeholder counts against the pair":           {walkthroughText(placeholder, "a.txt\nwhy a"), "1\t2", unwritten},
		"prose in the heads-up completes it":                         {walkthroughText("the lock ordering in a.txt is the subtle part.", "a.txt\nwhy a", "src/c.txt\nwhy c"), "3\t3", ""},
		"a deleted heads-up section is not a missing unit":           {both("why a", "why c"), "2\t2", ""},
		"a heads-up heading with nothing under it counts as deleted": {strings.Replace(both("why a", "why c"), "## 1.", "## Heads-up\n\n## 1.", 1), "2\t2", ""},
		"a heads-up placeholder left without its heading still counts": {
			"# Walkthrough\n\n<!-- heads-up: deleted the heading and left the comment behind -->\n\n## 1. a.txt\nwhy a\n", "1\t2", unwritten,
		},
		"a why that quotes the placeholder is not an unfilled heads-up": {
			both("documenting the format here: the skeleton writes\n<!-- heads-up: ... -->\nand the author replaces it.", "why c"), "2\t2", "",
		},
		"progress is counted over the file, never crossed with the range": {
			walkthroughText("", "a.txt\nwhy a", "src/c.txt\nwhy c", "gone.txt\na file the PR does not touch"), "3\t3",
			"in the walkthrough but not changed in the PR: gone.txt",
		},
		"annotated equal to total promises nothing about --build": {
			walkthroughText("", "a.txt\nwhy a", "a.txt\nthe same path twice"), "2\t2", "duplicate paths in walkthrough",
		},
	}) {
		pair.run(t, name, func(r *repo) {
			r.write(draft, c.draft)
			progress(r, c.progress)
			if c.refused != "" {
				r.refused(build, c.refused).exits(1)
				r.file(draft, c.draft)
				return
			}
			r.review(build...).ok()
			r.equal(r.prose(draft), strings.Replace(c.draft, "## Heads-up\n\n## 1.", "## 1.", 1))
			progress(r, c.progress)
		})
	}
	// It was awk that ran once per draft. What can grow now is git.
	pair.run(t, "the number of awk invocations does not grow with the number of drafts: nor of git", func(r *repo) {
		branches := []string{"feature/one", "feature/three", "feature/two"}
		for _, branch := range branches {
			r.branch(branch, "develop")
			r.commit(branch, branch+".txt", branch+"\n")
			r.push()
		}
		calls := r.trace("")
		reading := func(drafts ...string) int {
			r.Helper()
			before := calls("")
			r.equal(r.direct("config", "--porcelain").clean().rows("draft", 2), strings.Join(drafts, "\n"))
			return calls("") - before
		}
		r.review("walkthrough", "draft", branches[0]).ok()
		one := reading(branches[0])
		if one == 0 {
			r.Fatalf("no git was counted")
		}
		for _, branch := range branches[1:] {
			r.review("walkthrough", "draft", branch).ok()
		}
		r.equal(reading(branches...), one)
	})
}
