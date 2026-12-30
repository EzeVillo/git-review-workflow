package suite

import (
	"strings"
	"testing"
)

// A review that follows the walkthrough of the PR: where it starts, how it
// moves, and what the rest of the commands do with it.
func TestWalk(t *testing.T) {
	const (
		review     = "review/feature/x"
		annotated  = "# Walkthrough\n\n## 1. src/c.txt\n\nread the new helper first\n\n## 2. a.txt\n\nthen the a change\n\n## 3. b.txt\n\nfinally b\n"
		uncovered  = "  (uncovered)"
		missing    = "this file changes in the review and the walkthrough does not annotate it"
		added      = "not in the walkthrough are added to the end of the reading order: "
		unrelated  = "none of its entries apply"
		headsUp    = "session tokens now expire; anything caching them is suspect"
		everything = ".review/walkthrough.md\na.txt\nb.txt\nsrc/c.txt"
	)
	key := func(path string) string { return strings.Replace(annotated, path+"\n", path+"\n\n> key\n", 1) }
	withHeadsUp := strings.Replace(key("src/c.txt"), "# Walkthrough\n", "# Walkthrough\n\n## Heads-up\n\n"+headsUp+"\n", 1)

	base := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-touch-a", "a.txt", "a1\na2\n")
		r.commit("c2-touch-b-add-c", "b.txt", "b1\nb2\n", "src/c.txt", "hello\n")
		r.commit("walkthrough", walkthroughFile, annotated)
		r.push()
	})
	start := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"start", "feature/x"}, args...)...).ok()
	}
	// walking: the open review follows the walkthrough, on this entry of these.
	walking := func(r *repo, step, count string) {
		r.Helper()
		r.on(review)
		r.equal(r.meta("feature/x", "reviewmode"), "walk")
		r.equal(r.meta("feature/x", "reviewwalkstep"), step)
		r.equal(r.meta("feature/x", "reviewwalkcount"), count)
	}
	// notWalking: it is a review of another kind, without a trace of this one.
	notWalking := func(r *repo, mode string) {
		r.Helper()
		r.on(review)
		r.equal(r.meta("feature/x", "reviewmode"), mode)
		r.equal(r.meta("feature/x", "reviewwalkstep"), "")
		r.equal(r.meta("feature/x", "reviewwalkcount"), "")
	}
	// next moves forward and checks the heading of the entry it shows.
	next := func(r *repo, heading string) *result {
		r.Helper()
		res := r.review("next").clean()
		if !strings.HasPrefix(res.stdout, "----\n"+heading+"\n") {
			res.report("expected the entry:\n" + heading)
		}
		return res
	}
	skip := func(r *repo, times int) {
		r.Helper()
		for range times {
			r.review("next").clean()
		}
	}
	extra := func(r *repo) { r.Helper(); r.advance("feature/x", "c3-add-e-no-wt", "e.txt", "extra\n") }

	// ---- the start ----

	base.run(t, "start auto-detects the walkthrough and enters walk mode on entry 1", func(r *repo) {
		start(r)
		walking(r, "1", "4")
		r.equal(r.meta("feature/x", "reviewstep"), "")
		r.review("status").clean().says("[1/4] on src/c.txt")
		r.equal(r.staged(), everything)
	})
	base.run(t, "the committed walkthrough itself is the last entry, uncovered, in --porcelain", func(r *repo) {
		start(r)
		r.equal(r.porcelain().rows("entry"), entries("1\tsrc/c.txt\t0\t1", "2\ta.txt\t0\t1", "3\tb.txt\t0\t1", "4\t"+walkthroughFile+"\t0\t0"))
	})
	base.run(t, "next walks all the way through the sidecar before reporting the end", func(r *repo) {
		start(r)
		skip(r, 2)
		next(r, "[4/4] "+walkthroughFile+uncovered).says(missing)
		r.review("next").clean().says("no more entries")
		walking(r, "4", "4")
	})
	base.run(t, "a walk review opened before this feature (walkcount predates the sidecar entry) reaches it without error", func(r *repo) {
		start(r)
		r.git("config", "branch."+review+".reviewwalkcount", "3")
		r.review("status").clean().says("[1/4]").omits("moved", "corrupt")
		skip(r, 2)
		next(r, "[4/4] "+walkthroughFile+uncovered).omits("moved", "corrupt")
	})
	base.run(t, "a PR that only touches the sidecar degrades to whole but is never invisible there (FR-024)", func(r *repo) {
		r.branch("feature/only-wt", "develop")
		r.commit("add walkthrough only", walkthroughFile, "# Walkthrough\n\nnothing to annotate yet\n")
		r.push()
		r.review("start", "feature/only-wt").ok().says(unrelated + " to this review range; reviewing the whole diff: " + walkthroughFile)
		r.equal(r.meta("feature/only-wt", "reviewmode"), "")
		r.review("status").clean().says("mode    whole", "1  "+walkthroughFile)
	})
	base.run(t, "start prints the first entry with its path and why", func(r *repo) {
		start(r).says("[1/4] src/c.txt\n", "read the new helper first").omits("src/c.txt:")
	})
	base.run(t, "--no-walk ignores the walkthrough and does a plain whole review", func(r *repo) {
		start(r, "--no-walk")
		notWalking(r, "")
		r.equal(r.staged(), everything)
	})
	base.run(t, "--step takes precedence over the walkthrough", func(r *repo) {
		start(r, "--step")
		notWalking(r, "step")
	})
	base.run(t, "--step notes that it is ignoring a present walkthrough", func(r *repo) {
		start(r, "--step").says("has a walkthrough; --step ignores it")
	})
	base.run(t, "--step --no-walk does not note the walkthrough", func(r *repo) {
		start(r, "--step", "--no-walk").omits("walkthrough")
		notWalking(r, "step")
	})

	// ---- moving ----

	base.run(t, "next advances the reading cursor without touching tree or index", func(r *repo) {
		start(r)
		before := r.snapshot()
		next(r, "[2/4] a.txt").says("then the a change")
		walking(r, "2", "4")
		r.unchanged(before, "branch", "head", "refs", "index", "worktree")
	})
	base.run(t, "prev moves the cursor back", func(r *repo) {
		start(r)
		skip(r, 1)
		walking(r, "2", "4")
		r.review("prev").clean().says("[1/4] src/c.txt\n")
		walking(r, "1", "4")
	})
	base.run(t, "next at the last entry reports the end and does not move", func(r *repo) {
		start(r)
		skip(r, 3)
		walking(r, "4", "4")
		before := r.snapshot()
		r.review("next").clean().says("no more entries")
		r.unchanged(before)
	})
	base.run(t, "prev at the first entry reports it and does not move", func(r *repo) {
		start(r)
		before := r.snapshot()
		r.review("prev").clean().says("already at the first entry")
		r.unchanged(before)
	})
	base.run(t, "edits survive moving the cursor back and forth", func(r *repo) {
		start(r)
		r.write("a.txt", "a1\na2\nFIX\n")
		skip(r, 1)
		r.review("prev").clean()
		walking(r, "1", "4")
		r.file("a.txt", "a1\na2\nFIX\n")
	})
	base.run(t, "next after committing the staged diff reports HEAD moved off the base, not corrupt metadata", func(r *repo) {
		start(r)
		r.git("commit", "--quiet", "-m", "reviewer commits the staged diff")
		before := r.snapshot()
		r.review("next").failsWith(3, "HEAD has moved off this review's base").says("git reset --soft").omits("corrupt metadata")
		r.review("status").failsWith(3, "HEAD has moved off this review's base")
		r.unchanged(before)
		r.git("reset", "--soft", "HEAD^")
		r.review("status").clean().says("[1/4] on src/c.txt")
		next(r, "[2/4] a.txt")
	})
	base.run(t, "a walkstep past the end with HEAD at the base still reports corrupt metadata", func(r *repo) {
		start(r)
		r.git("config", "branch."+review+".reviewwalkstep", "99")
		before := r.snapshot()
		r.review("next").refuses("out of range (1..4)", "corrupt metadata", "git review abort").omits("HEAD has moved")
		r.unchanged(before)
	})
	base.run(t, "--from filters the walkthrough to the reviewed subrange", func(r *repo) {
		start(r, "--from", r.git("rev-parse", "feature/x~2")).says("[1/3] src/c.txt\n")
		walking(r, "1", "3")
		skip(r, 1)
		r.review("status").clean().says("[2/3] on b.txt\n")
		skip(r, 1)
		r.review("status").clean().says("[3/3] on " + walkthroughFile + uncovered)
	})

	// ---- the heads-up and the key entries ----

	base.run(t, "start prints the author heads-up before the first entry", func(r *repo) {
		r.guide(withHeadsUp)
		started := start(r)
		before, _, found := strings.Cut(started.stdout, "\n[1/4] src/c.txt")
		r.equal(found, true)
		r.contains(before, headsUp)
	})
	base.run(t, "start prints no preamble block when the walkthrough has no heads-up", func(r *repo) {
		start(r).says("[1/4] src/c.txt\n").omits("Heads-up")
	})
	base.run(t, "start labels the key entries and counts them in the summary", func(r *repo) {
		r.guide(strings.Replace(key("src/c.txt"), "b.txt\n", "b.txt\n\n> key\n", 1))
		start(r).says("4 entries (2 key)", "[1/4] src/c.txt  (key)\n", "read the new helper first").omits("> key")
	})
	base.run(t, "status labels the current entry when it is marked key", func(r *repo) {
		r.guide(key("src/c.txt"))
		start(r)
		r.review("status").clean().says("[1/4] on src/c.txt  (key)")
		skip(r, 1)
		r.review("status").clean().says("[2/4] on a.txt\n").omits("(key)")
	})
	base.run(t, "next labels a key entry and leaves an unmarked one plain", func(r *repo) {
		r.guide(key("a.txt"))
		start(r).says("[1/4] src/c.txt\n").omits("  (key)")
		next(r, "[2/4] a.txt  (key)").says("then the a change").omits("> key")
		walking(r, "2", "4")
		next(r, "[3/4] b.txt").omits("(key)")
	})

	// ---- how the file was saved ----

	base.run(t, "a walkthrough committed with CRLF still drives walk mode", func(r *repo) {
		r.guide(strings.ReplaceAll(withHeadsUp, "\n", "\r\n"))
		start(r).says("4 entries (1 key)", "[1/4] src/c.txt  (key)\n", "read the new helper first", headsUp).omits(unrelated, "> key", "\r")
		walking(r, "1", "4")
		next(r, "[2/4] a.txt").says("then the a change").omits("(key)", "\r")
		walking(r, "2", "4")
		r.review("status").clean().says("[2/4] on a.txt\n").omits("\r")
	})
	base.run(t, "a CRLF walkthrough that really drifts still degrades to a whole review", func(r *repo) {
		r.guide(strings.ReplaceAll(order("nope/one.txt", "nope/two.txt"), "\n", "\r\n"))
		start(r).says(unrelated)
		r.equal(r.porcelain().rows("state", 6), "degraded")
		notWalking(r, "")
	})
	base.run(t, "a walkthrough committed with a UTF-8 BOM still drives walk mode", func(r *repo) {
		r.guide(bom + withHeadsUp)
		start(r).says("4 entries (1 key)", "[1/4] src/c.txt  (key)\n", headsUp).omits("# Walkthrough", bom)
		walking(r, "1", "4")
	})
	base.run(t, "a BOM on a walkthrough that opens with an entry does not hide that entry", func(r *repo) {
		r.guide(bom + strings.TrimPrefix(annotated, "# Walkthrough\n\n"))
		start(r).says("[1/4] src/c.txt\n", added+walkthroughFile+" \n")
		walking(r, "1", "4")
	})
	base.run(t, "trailing whitespace on an entry heading does not drop it from the walk", func(r *repo) {
		r.guide(strings.NewReplacer("c.txt\n", "c.txt \n", "a.txt\n", "a.txt\t\n").Replace(key("src/c.txt")))
		start(r).says("4 entries (1 key)", "[1/4] src/c.txt  (key)\n", "read the new helper first", added+walkthroughFile+" \n")
		walking(r, "1", "4")
		next(r, "[2/4] a.txt").says("then the a change").omits("(key)")
	})
	base.run(t, "a walkthrough whose only entries carry stray whitespace still degrades on real drift", func(r *repo) {
		r.guide(strings.NewReplacer("one.txt\n", "one.txt \n", "two.txt\n", "two.txt\t\n").Replace(order("nope/one.txt", "nope/two.txt")))
		start(r).says(unrelated + " to this review range")
		notWalking(r, "")
	})

	// ---- a walkthrough that does not cover the range ----

	base.run(t, "a walkthrough whose entries do not intersect the range falls back to whole with a note", func(r *repo) {
		start(r)
		r.review("finish").ok()
		r.git("switch", "--quiet", "develop")
		r.review("clean", "feature/x").ok()
		extra(r)
		start(r, "--delta").says(unrelated)
		r.equal(r.porcelain().rows("state", 6), "degraded")
		notWalking(r, "")
		r.equal(r.staged(), "e.txt")
	})
	base.run(t, "a malformed walkthrough falls back to a whole review with exit 0", func(r *repo) {
		r.guide("# Walkthrough\n\nno entries at all here\n")
		start(r).says(unrelated)
		r.equal(r.porcelain().rows("state", 6), "degraded")
		notWalking(r, "")
		r.equal(r.staged(), everything)
	})
	base.run(t, "start notes range files not covered by the walkthrough, appends them to the reading order", func(r *repo) {
		extra(r)
		start(r).says(added+walkthroughFile+" e.txt \n", "walkthrough: 5 entries")
		walking(r, "1", "5")
	})
	base.run(t, "an unannotated entry sits at the end of the reading order, marked uncovered, with no why", func(r *repo) {
		extra(r)
		start(r)
		skip(r, 2)
		next(r, "[4/5] "+walkthroughFile+uncovered).says(missing)
		walking(r, "4", "5")
		next(r, "[5/5] e.txt"+uncovered).says(missing).omits("(key)")
		walking(r, "5", "5")
		r.review("next").clean().says("no more entries")
		walking(r, "5", "5")
	})
	base.run(t, "status marks an unannotated entry as uncovered and counts it in the total", func(r *repo) {
		extra(r)
		start(r)
		skip(r, 4)
		r.review("status").clean().says("walk  [5/5] on e.txt" + uncovered)
	})
	base.run(t, "a key entry stays marked key even when the review also has unannotated entries", func(r *repo) {
		r.guide(key("src/c.txt"))
		extra(r)
		start(r).says("5 entries (1 key)", "[1/5] src/c.txt  (key)\n")
	})
	base.run(t, "a walk review whose recorded walkcount predates unannotated entries still reaches all of them", func(r *repo) {
		extra(r)
		start(r)
		r.git("config", "branch."+review+".reviewwalkcount", "3")
		skip(r, 2)
		next(r, "[4/5] "+walkthroughFile+uncovered)
		next(r, "[5/5] e.txt"+uncovered)
		r.review("next").clean().says("no more entries")
		r.review("status").clean().says("walk  [5/5] on e.txt" + uncovered)
	})
	base.run(t, "a walkthrough entry for a non-ASCII path stays on the reading path", func(r *repo) {
		r.advance("feature/x", "c3-add-nonascii", unicodeFile, "u\n")
		r.guide(order(unicodeFile+" > key", "src/c.txt", "a.txt", "b.txt"))
		start(r).says("5 entries (1 key)", "[1/5] "+unicodeFile+"  (key)\n", "why "+unicodeFile, added+walkthroughFile+" \n").omits(`\`)
		walking(r, "1", "5")
		next(r, "[2/5] src/c.txt").omits("(key)")
		walking(r, "2", "5")
		r.review("prev").clean().says("[1/5] " + unicodeFile + "  (key)\n")
		walking(r, "1", "5")
		r.review("status").clean().says("[1/5] on " + unicodeFile)
	})
	base.run(t, "a non-ASCII file left out of the walkthrough is named readably and walked as uncovered", func(r *repo) {
		r.advance("feature/x", "c3-add-nonascii", unicodeFile, "u\n")
		start(r).says(added + walkthroughFile + " " + unicodeFile + " \n").omits(`\`)
		walking(r, "1", "5")
		skip(r, 2)
		next(r, "[4/5] "+walkthroughFile+uncovered)
		next(r, "[5/5] "+unicodeFile+uncovered).omits(`\`)
	})

	// ---- the other commands ----

	base.run(t, "status shows the walk cursor as [k/N] on <path>", func(r *repo) {
		start(r)
		skip(r, 1)
		r.review("status").clean().says("walk  [2/4] on a.txt\n")
	})
	base.run(t, "list shows the walk review with its [k/N] position", func(r *repo) {
		start(r)
		skip(r, 1)
		r.contains(lines(r.review("list").clean().stdout, "* "+review, "  "+review), "walk [2/4]")
	})
	base.run(t, "save then continue restores walk mode on the exact same entry, with edits", func(r *repo) {
		start(r)
		skip(r, 1)
		r.write("a.txt", "a1\na2\nWALKFIX\n")
		r.review("save").ok()
		r.on("develop")
		r.gone("feature/x")
		saved := func(key string) string { r.Helper(); return r.git("config", "branch.review-saved/feature/x."+key) }
		r.equal(saved("reviewmode"), "walk")
		r.equal(saved("reviewwalkstep"), "2")
		r.review("continue").ok().says("[2/4] a.txt\n")
		walking(r, "2", "4")
		r.file("a.txt", "a1\na2\nWALKFIX\n")
		r.tryGit("rev-parse", "--verify", "--quiet", "refs/heads/review-saved/feature/x").exits(1)
	})
	base.run(t, "continue reprints [k/N] against the derived total, including an unannotated entry", func(r *repo) {
		extra(r)
		start(r)
		skip(r, 4)
		walking(r, "5", "5")
		r.review("save").ok()
		r.review("continue").ok().says("[5/5] e.txt")
		walking(r, "5", "5")
	})
	base.run(t, "abort deletes the walk branch and its cursor keys and rolls back the delta marker", func(r *repo) {
		start(r)
		r.equal(r.git("config", "reviewworkflow.feature/x.reviewed"), r.git("rev-parse", "feature/x"))
		r.review("abort").ok()
		r.on("develop")
		r.gone("feature/x")
		r.tryGit("config", "--get-regexp", `^branch\.review/feature/x\.`).exits(1)
		r.tryGit("config", "reviewworkflow.feature/x.reviewed").exits(1)
	})
	base.run(t, "finish extracts walk edits exactly like a whole review", func(r *repo) {
		start(r)
		r.write("a.txt", "a1\na2\nFIXA\n")
		r.write("src/c.txt", "hello\nFIXC\n")
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		r.equal(r.staged(), "a.txt\nsrc/c.txt")
		r.equal(r.added(), "FIXA\nFIXC")
	})
	base.run(t, "finish with no edits lands on empty review-fixes and abort restores walk", func(r *repo) {
		start(r)
		skip(r, 1)
		head := r.git("rev-parse", "HEAD")
		walking(r, "2", "4")
		r.review("finish").ok().says("no review changes")
		r.on("review-fixes/feature/x")
		r.equal(r.git("rev-parse", "HEAD"), r.git("rev-parse", "feature/x"))
		r.equal(r.git("status", "--porcelain"), "")
		r.review("status", "--porcelain").exits(2)
		r.review("finish", "--abort").ok()
		r.equal(r.git("rev-parse", "HEAD"), head)
		walking(r, "2", "4")
		r.porcelain().position("feature/x", "walk\tapplied\t2\t4\t4\ta.txt\t0")
		next(r, "[3/4] b.txt")
		walking(r, "3", "4")
	})
	base.run(t, "finish rejects corrupt metadata: walk keys without reviewmode=walk", func(r *repo) {
		start(r, "--no-walk")
		r.git("config", "branch."+review+".reviewwalkstep", "1")
		before := r.snapshot()
		r.review("finish").refuses("walkthrough keys but reviewmode is not 'walk'")
		r.unchanged(before)
	})
	base.run(t, "compare enters walk mode from <b>'s tree and stays read-only", func(r *repo) {
		r.review("compare", "develop", "feature/x").ok().says("[1/4] src/c.txt\n")
		walking(r, "1", "4")
		r.equal(r.meta("feature/x", "reviewreadonly"), "1")
		before := r.snapshot()
		r.review("finish").refuses("read-only compare review")
		r.unchanged(before)
		next(r, "[2/4] a.txt")
		r.review("abort").ok()
		r.on("develop")
		r.gone("feature/x")
	})
	base.run(t, "compare degrades with a note naming the sidecar when only it changed in range (T015)", func(r *repo) {
		from := r.git("rev-parse", "feature/x~1")
		r.review("compare", from, "feature/x").ok().
			says(unrelated + " to " + from + "..feature/x; reading the whole diff: " + walkthroughFile)
		notWalking(r, "")
		r.review("status").clean().says("1  " + walkthroughFile)
		r.review("abort").ok()
	})
	base.run(t, "compare --no-walk reads the whole diff without a cursor", func(r *repo) {
		r.review("compare", "develop", "feature/x", "--no-walk").ok()
		notWalking(r, "")
		r.equal(r.meta("feature/x", "reviewreadonly"), "1")
	})
}
