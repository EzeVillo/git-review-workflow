package suite

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// What an open review answers: status, list, keys-only and the ways to leave it.

// gone checks that a review left nothing: no branch, no settings.
func (r *repo) gone(source string) {
	r.Helper()
	r.tryGit("rev-parse", "--verify", "--quiet", "refs/heads/review/"+source).exits(1)
	r.equal(r.tryGit("config", "--get-regexp", `^branch\.review/`+source+`\.`).out(), "")
}

func TestKeys(t *testing.T) {
	keyed := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-touch-a", "a.txt", "a1\na2\n")
		r.commit("c2-touch-b-add-c", "b.txt", "b1\nb2\n", "src/c.txt", "hello\n")
		r.commit("walkthrough", walkthroughFile, strings.Replace(order("src/c.txt > key", "a.txt > key", "b.txt"),
			"# Walkthrough\n", "# Walkthrough\n\n## Heads-up\n\nsomething delicate\n", 1))
		r.push()
	})
	// opened is inside a keys-only review, on its first entry.
	opened := func(name string, fn func(*repo)) {
		keyed.run(t, name, func(r *repo) { r.review("start", "feature/x", "--keys").ok(); fn(r) })
	}
	// refused: there is no review, and nothing else changed. A start fetches first.
	refused := func(r *repo, message string, args ...string) {
		r.Helper()
		before := r.snapshot()
		r.review(append([]string{"start"}, args...)...).refuses(message)
		r.unchanged(before, "branch", "head", "index", "worktree", "config")
		r.gone("feature/x")
	}
	// state is the state record without what is before the mode.
	state := func(res *result) string { return res.rows("state", 5, 6, 7, 8, 9, 10, 11) }
	where := func(r *repo) string {
		r.Helper()
		return r.meta("feature/x", "reviewmode") + " " + r.meta("feature/x", "reviewwalkkeys") + " " +
			r.meta("feature/x", "reviewwalkstep") + "/" + r.meta("feature/x", "reviewwalkcount")
	}

	keyed.run(t, "start --keys enters walk with only key entries", func(r *repo) {
		r.review("start", "feature/x", "--keys").ok().says("keys-only", "[1/2] src/c.txt  (key)")
		r.on("review/feature/x")
		r.equal(where(r), "walk 1 1/2")
		r.equal(r.staged(), ".review/walkthrough.md\na.txt\nb.txt\nsrc/c.txt")
	})
	opened("next and prev stay on keys only", func(r *repo) {
		r.review("next").ok().says("[2/2] a.txt  (key)")
		r.review("next").ok().says("no more entries")
		r.review("status").ok().says("[2/2] on a.txt", "keys-only").omits("b.txt")
		r.review("prev").ok().says("[1/2] src/c.txt  (key)")
	})
	opened("status --porcelain emits keys record and only essential entries", func(r *repo) {
		res := r.review("status", "--porcelain").clean()
		r.equal(res.count("keys"), 1)
		r.equal(res.rows("state"), "state\treview/feature/x\tfeature/x\t"+r.git("rev-parse", "origin/feature/x")+"\twalk\tapplied\t1\t2\t2\tsrc/c.txt\t1")
		r.equal(res.rows("entry"), "entry\t1\tsrc/c.txt\t1\t1\nentry\t2\ta.txt\t1\t1")
		res.omits("b.txt", "walkthrough.md")
	})
	keyed.run(t, "start --keys with --step is rejected without creating a review branch", func(r *repo) {
		refused(r, "--keys cannot be combined with --step", "feature/x", "--keys", "--step")
	})
	keyed.run(t, "start --keys with --no-walk is rejected without creating a review branch", func(r *repo) {
		refused(r, "--keys cannot be combined with --no-walk", "feature/x", "--keys", "--no-walk")
	})
	keyed.run(t, "start --keys with zero keys fails without creating a review branch", func(r *repo) {
		r.advance("feature/x", "no-keys", walkthroughFile, order("src/c.txt", "a.txt", "b.txt"))
		refused(r, "--keys requires at least one walkthrough entry marked > key", "feature/x", "--keys")
	})
	keyed.run(t, "start --keys without a walkthrough fails without creating a review branch", func(r *repo) {
		r.git("switch", "--quiet", "feature/x")
		r.remove(".review")
		r.commit("drop-wt")
		r.push()
		r.git("switch", "--quiet", "develop")
		refused(r, "--keys requires a walkthrough", "feature/x", "--keys")
	})
	keyed.run(t, "compare --keys sets keys and readonly", func(r *repo) {
		r.review("compare", "develop", "feature/x", "--keys").ok()
		r.equal(where(r), "walk 1 1/2")
		r.equal(r.meta("feature/x", "reviewreadonly"), "1")
		res := r.review("status", "--porcelain").clean()
		r.equal(res.count("keys"), 1)
		r.equal(res.count("readonly"), 1)
		r.equal(res.rows("entry", 2, 3), "1\tsrc/c.txt\n2\ta.txt")
	})
	opened("save then continue restores keys-only cursor", func(r *repo) {
		r.review("next").ok()
		r.appendTo("a.txt", "edit\n")
		r.review("save").ok()
		r.on("develop")
		r.file("a.txt", "a1\n")
		r.review("continue").ok()
		r.equal(where(r), "walk 1 2/2")
		res := r.review("status", "--porcelain").clean()
		r.equal(res.count("keys"), 1)
		r.equal(state(res), "walk\tapplied\t2\t2\t2\ta.txt\t1")
		r.file("a.txt", "a1\na2\nedit\n")
	})
	opened("finish after keys-only extracts edits without requiring non-keys", func(r *repo) {
		r.appendTo("src/c.txt", "fix-line\n")
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		r.equal(r.staged(), "src/c.txt")
		r.equal(r.added(), "fix-line")
	})
	opened("abort discards a keys-only review", func(r *repo) {
		r.appendTo("a.txt", "x\n")
		r.review("abort").ok()
		r.on("develop")
		r.gone("feature/x")
		r.equal(r.git("status", "--porcelain"), "")
	})
	opened("preview on keys-only does not change step or keys flag", func(r *repo) {
		r.review("next").ok()
		r.appendTo("a.txt", "p\n")
		before := r.snapshot()
		r.review("preview", "--stat").ok().says("a.txt", "1 insertion(+)")
		r.sameState(before)
		r.equal(where(r), "walk 1 2/2")
	})
	opened("start --keys --delta reviews only keys among the new commits", func(r *repo) {
		r.review("finish").ok()
		r.review("clean", "feature/x").ok()
		r.advance("feature/x", "delta-key-and-noise", "src/d.txt", "newkey\n", "noise.txt", "noise\n",
			walkthroughFile, order("src/c.txt > key", "a.txt > key", "b.txt", "src/d.txt > key"))
		r.review("start", "feature/x", "--keys", "--delta").ok()
		// The new file that the walkthrough does not name goes last, not as a key.
		r.equal(where(r), "walk 1 1/2")
		res := r.review("status", "--porcelain").clean()
		r.equal(res.count("keys"), 1)
		r.equal(res.rows("entry"), "entry\t1\tsrc/d.txt\t1\t1\nentry\t2\tnoise.txt\t0\t0")
		r.equal(r.staged(), ".review/walkthrough.md\nnoise.txt\nsrc/d.txt")
	})
	keyed.run(t, "start --keys handles a key path with spaces", func(r *repo) {
		const spaced = "docs with spaces/style guide.md"
		r.advance("feature/x", "spaced-key", spaced, "guide\n",
			walkthroughFile, order("src/c.txt > key", spaced+" > key", "a.txt", "b.txt"))
		r.review("start", "feature/x", "--keys").ok()
		r.equal(where(r), "walk 1 1/2")
		r.equal(r.review("status", "--porcelain").clean().rows("entry"), "entry\t1\tsrc/c.txt\t1\t1\nentry\t2\t"+spaced+"\t1\t1")
		r.review("next").ok().says("[2/2] " + spaced + "  (key)")
		r.equal(state(r.review("status", "--porcelain").clean()), "walk\tapplied\t2\t2\t2\t"+spaced+"\t1")
	})
}

func TestPorcelainBytes(t *testing.T) {
	// A subject and an author are free text. Whatever they have goes in the last
	// field, as it is, and the next record starts where it should.
	base := project("", func(r *repo) {
		r.commit("base", "base.txt", "base\n")
		r.branch("feature", "develop")
	})
	type commit struct{ subject, author string }
	test := func(name string, commits [2]commit, check func(*repo, *result)) {
		base.run(t, name, func(r *repo) {
			var subjects, authors, positions []string
			r.git("switch", "--quiet", "feature")
			for i, c := range commits {
				if c.author == "" {
					c.author = "tester"
				}
				n := strconv.Itoa(i + 1)
				r.write(n+".txt", "x\n")
				r.git("add", n+".txt")
				r.git("-c", "user.name="+c.author, "commit", "--quiet", "--allow-empty-message", "-m", c.subject)
				subjects = append(subjects, "subject\t"+n+"\t"+c.subject)
				authors = append(authors, "author\t"+n+"\t"+c.author+" <t@example.com>")
				positions = append(positions, n)
			}
			r.git("switch", "--quiet", "develop")
			r.review("start", "feature", "--offline", "--step").ok()
			res := r.review("status", "--porcelain").clean()
			r.equal(lines(res.stdout, "subject\t"), strings.Join(subjects, "\n"))
			r.equal(lines(res.stdout, "author\t"), strings.Join(authors, "\n"))
			r.equal(res.rows("entry", 2), strings.Join(positions, "\n"))
			if check != nil {
				check(r, res)
			}
		})
	}
	plain := commit{subject: "plain-second"}
	test("a tab in the subject stays literal and shifts nothing after it", [2]commit{{subject: "con\ttab"}, plain}, nil)
	test("a tab in the author name stays literal and shifts nothing after it", [2]commit{{"first-subject", "no\tmbre"}, plain}, nil)
	test("a non-ASCII subject and author come out byte for byte",
		[2]commit{{"añadir café", "Eze Villalón"}, {subject: "ship it 🚀"}}, nil)
	test("an empty subject is an empty field, never a missing record", [2]commit{{}, {subject: "after-the-empty-one"}}, nil)
	test("an empty subject on the LAST commit still emits its record", [2]commit{{subject: "first-subject"}, {}}, nil)
	test("hostile bytes in one commit do not disturb the state or entry records", [2]commit{{"con\ttab", "no\tmbre"}, plain},
		func(r *repo, res *result) {
			first, tip := r.git("rev-parse", "--short", "feature^"), r.git("rev-parse", "feature")
			r.startsWithText(res.stdout, "state\treview/feature\tfeature\t"+tip+"\tstep\tnone\t1\t2\t2\t"+first+"\n")
			r.equal(res.rows("entry"), "entry\t1\t"+first+"\t0\nentry\t2\t"+r.git("rev-parse", "--short", "feature")+"\t0")
		})
}

func TestExtras(t *testing.T) {
	extras := project("origin", func(r *repo) {
		r.commit("base", "f.txt", "orig\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-rewrite", "f.txt", "c1\n")
		r.commit("c2-append", "f.txt", "c1\nextra\n")
		r.push()
	})
	whole := func(name string, fn func(*repo)) {
		extras.run(t, name, func(r *repo) { r.review("start", "feature/x").ok(); fn(r) })
	}
	step := func(name string, fn func(*repo)) {
		extras.run(t, name, func(r *repo) { r.review("start", "feature/x", "--step").ok(); fn(r) })
	}
	set := func(r *repo, name, value string) {
		r.Helper()
		r.git("config", "branch.review/feature/x."+name, value)
	}
	const old = "error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review abort"

	whole("review status reports a whole review", func(r *repo) {
		r.review("status").ok().says("review of feature/x", "mode    whole", "1  f.txt")
	})
	extras.run(t, "review status on a whole review with an empty range says so explicitly", func(r *repo) {
		r.branch("feature/empty", "develop")
		r.commit("add-temp", "temp.txt", "temp\n")
		r.remove("temp.txt")
		r.commit("remove-temp")
		r.push()
		r.review("start", "feature/empty").ok()
		r.review("status").ok().says("mode    whole", "no files")
	})
	step("review status reports step progress", func(r *repo) {
		r.review("next").ok()
		r.review("status").ok().says("[2/2]", "c2-append")
	})
	step("review status rejects a step past the last commit instead of printing garbage", func(r *repo) {
		set(r, "reviewstep", "99")
		r.review("status").fails(1, old)
	})
	step("review status rejects step 0 and a non-numeric step", func(r *repo) {
		set(r, "reviewstep", "0")
		r.review("status").fails(1, old)
		set(r, "reviewstep", "abc")
		r.review("status").refuses("not a positive integer")
	})
	step("review status accepts the last valid step (no off-by-one false positive)", func(r *repo) {
		set(r, "reviewreadstep", "2")
		r.review("status").clean().says("[2/2]")
	})
	extras.run(t, "a corrupt reading cursor is refused by name and only abort goes through", func(r *repo) {
		for _, cursor := range []string{"0", "3", "abc", ""} {
			r.review("start", "feature/x", "--step").ok()
			set(r, "reviewreadstep", cursor)
			reason := "reviewreadstep is '" + cursor + "', not a positive integer"
			if cursor == "3" {
				reason = "reviewreadstep is 3, outside the range (1..2)"
			}
			before := r.snapshot()
			for _, verb := range []string{"next", "prev", "status", "status --porcelain", "save", "finish"} {
				r.review(strings.Fields(verb)...).fails(1, "error: corrupt review metadata: "+reason+". Discard the review with 'git review abort'.")
				r.unchanged(before)
			}
			r.review("abort").ok()
			r.on("develop")
			r.gone("feature/x")
		}
	})
	step("review next and review prev refuse a corrupt step instead of crashing", func(r *repo) {
		set(r, "reviewstep", "99")
		before := r.snapshot()
		r.review("next").fails(1, old)
		r.review("prev").fails(1, old)
		r.unchanged(before)
	})
	for _, c := range []struct {
		name, setting, message string
		verbs                  []string
	}{
		{"review next and review prev report a deleted metadata key instead of dying silently", "reviewstart", "missing review metadata", []string{"next", "prev"}},
		{"review status/preview/save report a deleted step key instead of dying silently", "reviewcount", "missing review metadata", []string{"status", "preview", "save"}},
		{"review status reports a deleted reviewstep key with a precise message", "reviewstep", "corrupt review metadata", []string{"status"}},
	} {
		step(c.name, func(r *repo) {
			r.git("config", "--unset", "branch.review/feature/x."+c.setting)
			before := r.snapshot()
			for _, verb := range c.verbs {
				r.review(verb).refuses(c.message)
				r.unchanged(before)
			}
		})
	}
	step("review next and prev keep edits in the full checkout", func(r *repo) {
		r.write("f.txt", "edited1\n")
		for _, move := range [][2]string{{"next", "2"}, {"prev", "1"}} {
			r.review(move[0]).ok()
			r.file("f.txt", "edited1\n")
			r.equal(r.git("for-each-ref", "refs/review-edits/feature/x/"), "")
			r.equal(r.meta("feature/x", "reviewstep"), "tip")
			r.equal(r.meta("feature/x", "reviewreadstep"), move[1])
		}
	})
	extras.run(t, "review prev stages the previous commit's diff", func(r *repo) {
		// In a reading by commits every position has the whole PR staged.
		r.review("start", "feature/x", "--step").ok()
		for _, move := range []string{"next", "prev"} {
			r.review(move).ok()
			r.equal(r.git("write-tree"), r.git("rev-parse", "origin/feature/x^{tree}"))
			r.equal(r.staged(), "f.txt")
			r.equal(r.git("diff", "--name-only"), "")
		}
	})
	step("review prev at the first commit reports already at the start and keeps staging", func(r *repo) {
		before := r.snapshot()
		r.review("prev").ok().says("already at the first commit")
		r.unchanged(before)
		r.equal(r.review("prev", "--porcelain").clean().rows("notice"), "notice\talready at the first commit")
		r.unchanged(before)
		r.equal(r.meta("feature/x", "reviewstep"), "tip")
		r.equal(r.staged(), "f.txt")
	})
	step("review finish --resume without a pending conflict fails", func(r *repo) {
		before := r.snapshot()
		r.review("finish", "--resume").refuses("nothing to resume")
		r.unchanged(before)
	})

	whole("review abort returns to the starting branch and removes the review", func(r *repo) {
		r.review("abort").ok()
		r.on("develop")
		r.gone("feature/x")
	})
	whole("review abort clears the delta marker when there was no prior review", func(r *repo) {
		r.git("config", "reviewworkflow.feature/x.reviewed")
		r.review("abort").ok()
		r.tryGit("config", "reviewworkflow.feature/x.reviewed").exits(1)
		r.review("start", "feature/x", "--delta").refuses("no previous review")
	})
	extras.run(t, "review abort restores the delta marker from a prior review", func(r *repo) {
		prior := r.git("rev-parse", "develop")
		r.git("config", "reviewworkflow.feature/x.reviewed", prior)
		r.review("start", "feature/x").ok()
		r.equal(r.git("config", "reviewworkflow.feature/x.reviewed"), r.git("rev-parse", "origin/feature/x"))
		r.review("abort").ok()
		r.equal(r.git("config", "reviewworkflow.feature/x.reviewed"), prior)
	})
	step("review abort drops banked edit refs", func(r *repo) {
		// Earlier versions kept the edits of each commit in one.
		r.write("f.txt", "edited1\n")
		r.git("add", "f.txt")
		r.git("update-ref", "refs/review-edits/feature/x/1", r.git("commit-tree", r.git("write-tree"), "-p", "feature/x^", "-m", "legacy edit"))
		r.review("abort").ok()
		r.equal(r.git("for-each-ref", "refs/review-edits/feature/x/"), "")
	})
	whole("review abort tears down a review already passed through review finish", func(r *repo) {
		r.write("f.txt", "c1\nextra\nfix\n")
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		if r.git("for-each-ref", "refs/review-undo/feature/x/") == "" {
			r.Fatal("expected something to undo the finish")
		}
		r.git("switch", "--quiet", "--discard-changes", "review/feature/x")
		r.review("abort").ok()
		r.on("develop")
		r.gone("feature/x")
		r.reviewBranches()
		r.equal(r.git("for-each-ref", "refs/review-undo/feature/x/"), "")
	})
	extras.run(t, "review abort falls back to the base when the return branch is gone", func(r *repo) {
		r.branch("throwaway", "develop")
		r.review("start", "feature/x").ok()
		r.equal(r.meta("feature/x", "reviewreturn"), "throwaway")
		r.equal(r.meta("feature/x", "reviewbase"), "develop")
		r.git("branch", "-D", "throwaway")
		r.review("abort").ok().says("returned to develop")
		r.on("develop")
		r.gone("feature/x")
	})
	whole("review abort errors when neither the return branch nor the base exists", func(r *repo) {
		r.git("branch", "-D", "develop")
		before := r.snapshot()
		r.review("abort").refuses("could not determine a branch to return to")
		r.unchanged(before)
		r.on("review/feature/x")
	})
}

func TestList(t *testing.T) {
	two := project("origin", func(r *repo) {
		r.commit("base", "app.txt", "a\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("pr1", "app.txt", "a\nb\n")
		r.push()
		r.branch("feature/y", "develop")
		r.commit("pr1y", "app.txt", "a\nc\n")
		r.push()
	})
	leave := func(r *repo) { r.Helper(); r.git("reset", "--quiet", "--hard"); r.git("switch", "--quiet", "develop") }
	started := func(r *repo, args ...string) {
		r.Helper()
		r.review(append([]string{"start"}, args...)...).ok()
		leave(r)
	}
	listed := func(r *repo) *result { r.Helper(); return r.review("list", "--porcelain").clean() }

	two.run(t, "review list reports no reviews when none exist", func(r *repo) {
		r.review("list").prints("no reviews in progress")
	})
	two.run(t, "review list lists every review branch", func(r *repo) {
		started(r, "feature/x")
		started(r, "feature/y", "--step")
		r.review("list").clean().says("  review/feature/x  whole", "  review/feature/y  step [1/1]").omits("* ")
	})
	two.run(t, "review list marks the current branch with an asterisk", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.review("list").clean().says("* review/feature/x")
	})
	two.run(t, "review list shows saved branches that lack metadata", func(r *repo) {
		r.git("branch", "review-saved/orphan", "develop")
		r.review("list").clean().says("review-saved/orphan", "(no metadata", "git review forget --saved orphan").omits("no reviews in progress")
	})
	two.run(t, "review list still shows valid reviews alongside an orphan branch", func(r *repo) {
		started(r, "feature/x")
		r.git("branch", "review/orphan", "develop")
		r.review("list").clean().says("  review/feature/x  whole", "review/orphan", "(no metadata", "git branch -D review/orphan")
	})
	two.run(t, "review list rejects unexpected arguments", func(r *repo) {
		r.review("list", "bogus").refuses("unexpected argument")
	})
	two.run(t, "list --porcelain reports every branch with exact fields, including orphans and missing position", func(r *repo) {
		started(r, "feature/x", "--step")
		started(r, "feature/y")
		for _, orphan := range []string{"review/orphan", "review-saved/gone", "review/partial"} {
			r.git("branch", orphan, "develop")
		}
		r.git("config", "branch.review/partial.reviewsource", "feature/x")
		r.git("config", "branch.review/partial.reviewmode", "step")
		got := strings.Split(listed(r).rows("branch"), "\n")
		slices.Sort(got)
		r.equal(strings.Join(got, "\n"), strings.Join([]string{
			"branch\treview-saved/gone\t1\t0\t1",
			"branch\treview/feature/x\t0\t0\t0\tstep\t1\t1",
			"branch\treview/feature/y\t0\t0\t0\twhole",
			"branch\treview/orphan\t0\t0\t1",
			"branch\treview/partial\t0\t0\t0\tstep",
		}, "\n"))
	})
	two.run(t, "list --porcelain reports zero lines and exit 0 with no reviews in the repository", func(r *repo) {
		r.equal(listed(r).stdout, "")
	})

	// ---- who carries a reading order of their own ----

	draft := func(r *repo, branch string) {
		r.Helper()
		r.reviewIn(strings.Replace(order("app.txt"), "why app.txt", "mine, not the author's", 1),
			"walkthrough", "draft", "--build", "--from", "-", branch).ok()
	}
	carriers := func(r *repo) string { r.Helper(); return listed(r).rows("branch-draft", 2) }
	two.run(t, "list --porcelain marks a review that carries a draft, right after its branch row", func(r *repo) {
		draft(r, "feature/x")
		started(r, "feature/y")
		started(r, "feature/x")
		r.contains(listed(r).stdout, "branch\treview/feature/x\t0\t0\t0\twalk\t1\t1\nbranch-draft\treview/feature/x\n")
		r.equal(carriers(r), "review/feature/x")
	})
	two.run(t, "list --porcelain emits no branch-draft when nothing carries one", func(r *repo) {
		before := listed(r).stdout
		r.review("start", "feature/x").ok()
		r.equal(carriers(r), "")
		r.review("abort").ok()
		r.equal(listed(r).stdout, before)
	})
	two.run(t, "list --porcelain marks a draft in whole and in step, not only in walk", func(r *repo) {
		draft(r, "feature/x")
		for _, mode := range []string{"--no-walk", "--step"} {
			r.review("start", "feature/x", mode).ok()
			r.equal(carriers(r), "review/feature/x")
			r.review("abort").ok()
		}
	})
	two.run(t, "a paused review that filed its draft keeps the mark, and one that filed none does not", func(r *repo) {
		draft(r, "feature/x")
		r.review("start", "feature/x").ok()
		r.review("save").ok()
		r.equal(carriers(r), "review-saved/feature/x")
		// A comparison knows of the draft, which the other one has filed.
		r.review("compare", "develop", "origin/feature/x").ok()
		r.equal(r.meta("origin/feature/x", "reviewdraft"), "feature/x")
		r.review("save").ok()
		r.equal(listed(r).rows("branch", 2), "review-saved/feature/x\nreview-saved/origin/feature/x")
		r.equal(carriers(r), "review-saved/feature/x")
	})
	two.run(t, "every (draft) row in the readable listing has its branch-draft record, and the reverse", func(r *repo) {
		readable := func() string {
			r.Helper()
			var names []string
			for line := range strings.Lines(r.review("list").clean().stdout) {
				if strings.Contains(line, "(draft)") {
					names = append(names, strings.Fields(strings.TrimPrefix(line, "*"))[0])
				}
			}
			return strings.Join(names, "\n")
		}
		draft(r, "feature/x")
		r.review("start", "feature/x").ok()
		r.review("save").ok()
		draft(r, "feature/y")
		started(r, "feature/y")
		r.equal(carriers(r), "review/feature/y\nreview-saved/feature/x")
		r.equal(readable(), carriers(r))
		r.review("forget", "--draft", "feature/y").ok()
		r.equal(carriers(r), "review-saved/feature/x")
		r.equal(readable(), carriers(r))
	})

	// ---- what a finish leaves ----

	fixes := func(r *repo) string { r.Helper(); return listed(r).rows("fixes") }
	finished := func(name string, fn func(*repo)) {
		two.run(t, name, func(r *repo) {
			r.review("start", "feature/x").ok()
			r.review("finish").ok()
			r.on("review-fixes/feature/x")
			fn(r)
		})
	}
	fixed := func(r *repo) {
		r.Helper()
		r.commit("my fix", "app.txt", "a\nb\nmy fix\n")
		r.git("switch", "--quiet", "develop")
	}
	finished("review list names the review-fixes branch a finish left behind", func(r *repo) {
		r.review("list").clean().says("review-fixes/feature/x  fixes  (nothing committed on it)", "git review clean --fixes-only <branch>")
		r.equal(fixes(r), "fixes\treview-fixes/feature/x\t1\t1\tempty")
	})
	finished("a fixes branch you committed on reports unmerged, and merged once the base has it", func(r *repo) {
		fixed(r)
		r.equal(fixes(r), "fixes\treview-fixes/feature/x\t0\t1\tunmerged")
		r.git("merge", "--quiet", "--no-ff", "-m", "merge", "review-fixes/feature/x")
		r.equal(fixes(r), "fixes\treview-fixes/feature/x\t0\t1\tmerged")
	})
	finished("an untouched fixes branch reports empty even when the base does not have the PR", func(r *repo) {
		r.tryGit("merge-base", "--is-ancestor", "review-fixes/feature/x", "develop").exits(1)
		r.git("switch", "--quiet", "develop")
		r.equal(fixes(r), "fixes\treview-fixes/feature/x\t0\t1\tempty")
	})
	finished("without a base configured the fixes state is unknown, not a guess", func(r *repo) {
		fixed(r)
		r.git("config", "--unset", "reviewworkflow.base")
		r.equal(fixes(r), "fixes\treview-fixes/feature/x\t0\t1\tunknown")
		r.review("list").clean().says("(no base set, cannot tell)")
	})
	finished("fixes branches are listed when no review is left to list", func(r *repo) {
		r.review("clean", "--keep-fixes", "feature/x").ok()
		r.reviewBranches("review-fixes/feature/x")
		r.review("list").clean().says("review-fixes/feature/x").omits("no reviews in progress")
		r.equal(listed(r).rows("branch"), "")
		r.equal(fixes(r), "fixes\treview-fixes/feature/x\t1\t0\tempty")
	})
	finished("the fixes record marks the branch you are standing on", func(r *repo) {
		r.equal(listed(r).rows("fixes", 2, 3), "review-fixes/feature/x\t1")
		r.git("switch", "--quiet", "--discard-changes", "develop")
		r.equal(listed(r).rows("fixes", 2, 3), "review-fixes/feature/x\t0")
	})
}
