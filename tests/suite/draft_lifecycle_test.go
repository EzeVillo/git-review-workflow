package suite

import (
	"strings"
	"testing"
)

// A draft goes with its review: it is filed when the review is saved, it comes back
// with it, and it outlives everything that is not about the draft.
func TestDraftLifecycle(t *testing.T) {
	const (
		x, compared  = "feature/x", "origin/feature/x"
		draft, saved = draftsDir + x + ".md", savedDraftsDir + x + ".md"
		order        = "# Walkthrough\n\n## 1. src/c.txt\n> key\nstart here\n\n## 2. a.txt\nthen a\n"
		second       = "# Walkthrough\n\n## 1. a.txt\nthe second draft\n"
		comparesOwn  = "# Walkthrough\n\n## 1. a.txt\nthe compares own order\n"
		opensOnC     = "[1/2] src/c.txt"
		walking      = "walk (draft)"
	)
	drafted := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n")
		r.push()
		r.branch(x, "develop")
		r.commit("work", "a.txt", "a1\na2\n", "src/c.txt", "hello\n")
		r.push()
		r.branch("feature/y", "develop")
		r.commit("other", "y.txt", "y1\n")
		r.push()
		r.write(draft, order)
	})
	test := func(name string, fn func(*repo)) { drafted.run(t, name, fn) }
	start := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"start"}, append(args, x)...)...).ok()
	}
	compare := func(r *repo) {
		r.Helper()
		r.review("compare", "develop", compared).ok()
		r.equal(r.meta(compared, "reviewdraft"), x)
	}
	save := func(r *repo) *result { r.Helper(); return r.review("save").ok() }
	forget := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"forget"}, args...)...).ok()
	}
	// live and filed: the draft is in one of the two places, whole, and not in the other.
	live := func(r *repo) { r.Helper(); r.file(draft, order); r.absent(saved) }
	filed := func(r *repo) { r.Helper(); r.file(saved, order); r.absent(draft) }
	reading := func(r *repo, position string) { r.Helper(); r.review("status").ok().says(walking, position) }
	// refused adds that both drafts are as they were.
	refused := func(r *repo, args []string, says ...string) *result {
		r.Helper()
		before := readIfAny(r.path(draft)) + "\x00" + readIfAny(r.path(saved))
		res := r.refused(args, says...)
		r.equal(readIfAny(r.path(draft))+"\x00"+readIfAny(r.path(saved)), before)
		return res
	}

	// ---- start and finish ----

	test("start records where the draft lives and that it opened on it", func(r *repo) {
		start(r)
		r.equal(r.meta(x, "reviewdraft"), x)
		r.equal(r.meta(x, "reviewwalkfromdraft"), "1")
		r.review("abort").ok()
		r.remove(draft)
		start(r)
		r.equal(r.meta(x, "reviewdraft"), x)
		r.unset("branch.review/feature/x.reviewwalkfromdraft")
	})
	test("a whole review carrying the draft name still finishes", func(r *repo) {
		r.remove(draft)
		start(r, "--no-walk")
		r.equal(r.meta(x, "reviewdraft"), x)
		r.appendTo("a.txt", "edited\n")
		r.review("finish").ok()
		r.on("review-fixes/" + x)
		r.equal(r.added(), "edited")
	})
	test("finish refuses when the draft flag outlives its mode", func(r *repo) {
		start(r)
		for _, key := range []string{"reviewmode", "reviewwalkstep", "reviewwalkcount", "reviewwalkbase"} {
			r.git("config", "--unset", "branch.review/feature/x."+key)
		}
		r.equal(r.meta(x, "reviewwalkfromdraft"), "1")
		refused(r, []string{"finish"}, "walkthrough keys but reviewmode is not 'walk'")
	})
	for _, name := range []string{"the draft never appears among the extracted edits", "finish leaves the draft in place for a later re-review"} {
		test(name, func(r *repo) {
			start(r)
			r.write("src/c.txt", "hello\nreviewer edit\n")
			r.review("finish").ok()
			r.on("review-fixes/" + x)
			r.equal(r.staged(), "src/c.txt")
			r.equal(r.added(), "reviewer edit")
			r.equal(r.git("ls-tree", "-r", "--name-only", "HEAD"), "a.txt\nsrc/c.txt")
			live(r)
		})
	}

	// ---- save ----

	test("save files the draft with the paused review", func(r *repo) {
		start(r)
		save(r)
		filed(r)
	})
	test("a save that cannot return anywhere leaves the draft alone", func(r *repo) {
		start(r)
		r.git("config", "--unset", "branch.review/feature/x.reviewreturn")
		r.git("config", "--unset", "branch.review/feature/x.reviewbase")
		refused(r, []string{"save"}, "could not determine a branch to return to")
		live(r)
		reading(r, "on src/c.txt")
	})
	test("save refuses to file a draft over one a paused review still claims", func(r *repo) {
		compare(r)
		save(r)
		filed(r)
		r.write(draft, second)
		start(r)
		refused(r, []string{"save"}, "review-saved/origin/feature/x is paused on a walkthrough draft for feature/x",
			"git review forget --saved origin/feature/x")
	})
	test("save of a review with no draft is not blocked by someone elses archive", func(r *repo) {
		compare(r)
		save(r)
		start(r)
		r.absent(draft)
		save(r).omits("replaced an archived walkthrough draft")
		r.hasRef("refs/heads/review-saved/feature/x")
		filed(r)
		r.review("continue", compared).ok()
		live(r)
	})
	test("save can replace an archived draft the only paused review never filed", func(r *repo) {
		r.remove(draft)
		start(r)
		save(r)
		r.write(saved, "# Walkthrough\n\n## 1. a.txt\nleft over\n")
		r.write(draft, comparesOwn)
		compare(r)
		save(r).says("replaced an archived walkthrough draft for feature/x")
		r.file(saved, comparesOwn)
		r.absent(draft)
	})
	test("save replaces an archived draft nobody claims and says so", func(r *repo) {
		compare(r)
		save(r)
		r.git("branch", "--quiet", "-D", "review-saved/"+compared)
		filed(r)
		r.write(draft, second)
		start(r)
		save(r).says("replaced an archived walkthrough draft for feature/x")
		r.file(saved, second)
		r.absent(draft)
	})

	// ---- continue ----

	test("continue brings the draft back and resumes in the same order", func(r *repo) {
		start(r)
		r.review("next").ok()
		reading(r, "[2/2] on a.txt")
		save(r)
		r.review("continue", x).ok()
		live(r)
		r.equal(r.meta(x, "reviewdraft"), x)
		r.equal(r.meta(x, "reviewwalkfromdraft"), "1")
		reading(r, "[2/2] on a.txt")
	})
	test("save then clean then continue still resumes on the draft", func(r *repo) {
		start(r)
		save(r)
		r.review("clean").ok()
		filed(r)
		r.review("continue", x).ok()
		live(r)
		reading(r, "on src/c.txt")
	})
	test("a continue that cannot restore leaves the draft with the saved review", func(r *repo) {
		start(r)
		save(r)
		r.git("config", "--unset", "branch.review-saved/feature/x.reviewtip")
		refused(r, []string{"continue", x}, "missing review metadata")
		filed(r)
		forget(r, "--saved", x)
		r.absent(saved)
	})
	test("continue refuses rather than overwrite a draft written while paused", func(r *repo) {
		start(r)
		save(r)
		r.write(draft, "# Walkthrough\n\n## 1. a.txt\nwritten while the review was paused\n")
		refused(r, []string{"continue", x}, "already exists", "git review forget --draft feature/x")
		r.hasRef("refs/heads/review-saved/feature/x")
	})
	test("dropping the new draft lets continue resume on the archived one", func(r *repo) {
		start(r)
		r.review("next").ok()
		save(r)
		r.write(draft, "# Walkthrough\n\n## 1. a.txt\nmine\n")
		forget(r, "--draft", x)
		filed(r)
		r.review("continue", x).ok()
		live(r)
		reading(r, "[2/2] on a.txt")
	})
	test("an archived draft goes back only to the review that filed it", func(r *repo) {
		r.remove(draft)
		start(r)
		save(r)
		r.equal(r.git("config", "branch.review-saved/feature/x.reviewdraftfiled"), "0")
		r.absent(saved)
		r.write(draft, comparesOwn)
		compare(r)
		save(r)
		r.equal(r.git("config", "branch.review-saved/origin/feature/x.reviewdraftfiled"), "1")
		r.file(saved, comparesOwn)
		r.review("list").ok().says("review-saved/origin/feature/x  saved  walk (draft) [1/2]", "review-saved/feature/x  saved  whole  tip")
		r.review("continue", x).ok()
		r.absent(draft)
		r.file(saved, comparesOwn)
		r.review("abort").ok()
		r.review("continue", compared).ok()
		r.file(draft, comparesOwn)
		r.absent(saved)
	})

	// ---- clean and abort ----

	test("clean does not delete a draft written before the review exists", func(r *repo) {
		r.review("clean").ok()
		live(r)
		start(r).says(opensOnC)
	})
	test("clean run from inside a review leaves that review's draft alone", func(r *repo) {
		start(r)
		r.review("clean").ok()
		live(r)
		reading(r, "on src/c.txt")
	})
	test("clean takes the review branch and leaves the draft", func(r *repo) {
		start(r)
		r.git("reset", "--quiet", "--hard")
		r.git("switch", "--quiet", "develop")
		r.review("clean").ok()
		r.reviewBranches("")
		live(r)
	})
	test("a draft outlives abort and clean, and the next start reads it again", func(r *repo) {
		start(r)
		r.review("next").ok()
		r.review("abort").ok()
		r.review("clean").ok()
		live(r)
		start(r).says(opensOnC)
		reading(r, "[1/2] on src/c.txt")
	})
	test("clean never touches a paused review's draft either", func(r *repo) {
		start(r)
		save(r)
		r.review("clean").ok()
		filed(r)
	})

	// ---- forget --draft ----

	const forgot, noDrafts = "forgot the walkthrough draft for feature/x", "no walkthrough drafts"
	test("forget --draft deletes the draft it names", func(r *repo) {
		forget(r, "--draft", x).says(forgot)
		r.absent(draft)
		start(r).says("the staged diff is the PR")
		r.equal(r.meta(x, "reviewmode"), "")
	})
	test("forget --draft on a branch with no draft says so and deletes nothing", func(r *repo) {
		forget(r, "--draft", "feature/nope").says("no walkthrough draft for feature/nope")
		live(r)
	})
	test("forget --draft --dry-run reports without deleting", func(r *repo) {
		forget(r, "--draft", "--dry-run", x).says("would forget the walkthrough draft for feature/x")
		live(r)
	})
	test("forget --draft --all takes every draft, namespaced ones included", func(r *repo) {
		other := draftsDir + "team/a/b.md"
		r.write(other, "# Walkthrough\n\n## 1. a.txt\nx\n")
		forget(r, "--draft", "--all").says(forgot, "forgot the walkthrough draft for team/a/b")
		r.absent(draft)
		r.absent(other)
	})
	test("forget --draft --all with no drafts says so", func(r *repo) {
		r.remove(draft)
		r.equal(forget(r, "--draft", "--all").all(), noDrafts+"\n")
	})
	test("forget --draft says nothing about a step review of the same branch", func(r *repo) {
		start(r, "--step")
		forget(r, "--draft", x).says(forgot).omits("was reading it")
		r.absent(draft)
		r.equal(r.meta(x, "reviewmode"), "step")
		r.review("status").ok().says("mode    step")
	})
	test("forget --draft under a live review says what it changed", func(r *repo) {
		start(r)
		forget(r, "--draft", x).says(forgot, "review/feature/x was reading it")
		r.absent(draft)
	})
	test("forget --draft names the compare review that was reading it", func(r *repo) {
		compare(r)
		forget(r, "--draft", x).says(forgot, "review/origin/feature/x was reading it")
		r.absent(draft)
	})
	test("forget --draft leaves a paused review's draft to forget --saved", func(r *repo) {
		start(r)
		save(r)
		forget(r, "--draft", x).says("no walkthrough draft for feature/x")
		filed(r)
		r.review("continue", x).ok()
		reading(r, "on src/c.txt")
	})
	for name, open := range sorted(map[string]func(*repo){
		"forget --draft --all leaves the archived draft of a paused compare":          compare,
		"forget --draft --all leaves an archived draft its paused review can restore": func(r *repo) { r.Helper(); start(r) },
	}) {
		test(name, func(r *repo) {
			open(r)
			source := strings.TrimPrefix(r.git("symbolic-ref", "--short", "HEAD"), "review/")
			save(r)
			for _, args := range [][]string{{"--draft", "--all", "--dry-run"}, {"--draft", "--all"}} {
				r.equal(forget(r, args...).all(), noDrafts+"\n")
				filed(r)
			}
			r.review("continue", source).ok()
			live(r)
			reading(r, "on src/c.txt")
		})
	}
	const archived = "the archived walkthrough draft for feature/x"
	test("forget --draft --all still takes a compares archived draft once its review is gone", func(r *repo) {
		compare(r)
		save(r)
		r.git("branch", "--quiet", "-D", "review-saved/"+compared)
		forget(r, "--draft", "--all").says("forgot " + archived)
		r.absent(saved)
	})
	test("forget --draft --all takes an archived draft whose paused review is gone", func(r *repo) {
		start(r)
		save(r)
		r.git("branch", "--quiet", "-D", "review-saved/"+x)
		forget(r, "--saved", x).says("no saved review for feature/x")
		filed(r)
		forget(r, "--draft", "--all", "--dry-run").says("would forget " + archived)
		filed(r)
		forget(r, "--draft", "--all").says("forgot " + archived)
		r.absent(saved)
	})
	for name, c := range sorted(map[string]struct {
		args []string
		says string
	}{
		"forget --draft rejects a name that is not a branch, and deletes nothing": {[]string{"--draft", "../../victim"}, "not a valid branch name: ../../victim"},
		"forget --draft without a target prints usage and deletes nothing":        {[]string{"--draft"}, "usage: git review forget"},
		"forget --draft rejects a branch together with --all":                     {[]string{"--draft", "--all", x}, "use only one of <branch>, --all and --reviewed"},
		"forget --draft rejects --stale":                                          {[]string{"--draft", "--stale"}, "--stale only applies to --delta"},
	}) {
		test(name, func(r *repo) {
			// Where the first name would lead.
			for _, victim := range []string{"victim.md", ".git/victim.md"} {
				r.write(victim, "not a draft\n")
			}
			refused(r, append([]string{"forget"}, c.args...), c.says).omits("forgot the")
			r.file(".git/victim.md", "not a draft\n")
			live(r)
		})
	}

	// ---- forget --saved ----

	test("forget --saved discards the paused draft with the review", func(r *repo) {
		start(r)
		save(r)
		forget(r, "--saved", x).says("its walkthrough draft for feature/x went with it")
		r.absent(saved)
		r.absent(draft)
		r.noRef("refs/heads/review-saved/feature/x")
	})
	test("forget --saved says nothing about a draft when the review carried none", func(r *repo) {
		r.remove(draft)
		start(r)
		save(r)
		forget(r, "--saved", x).says("discarded saved review of feature/x").omits("went with it")
	})
	test("forget --saved leaves an archived draft it did not file", func(r *repo) {
		r.remove(draft)
		start(r)
		save(r)
		r.write(draft, comparesOwn)
		compare(r)
		save(r)
		forget(r, "--saved", x).says("discarded saved review of feature/x").omits("walkthrough draft")
		r.file(saved, comparesOwn)
		forget(r, "--saved", compared).says("its walkthrough draft for feature/x went with it")
		r.absent(saved)
	})

	// ---- drafting next to a review ----

	const orphaned, paused = "left over from a review that no longer exists", "a paused review of feature/x carries a walkthrough draft of its own"
	test("drafting for a branch with a paused review says one is already filed", func(r *repo) {
		start(r)
		save(r)
		r.review("walkthrough", "draft", x).ok().says(paused).omits(orphaned)
		r.equal(r.pending(draft), "a.txt\nsrc/c.txt")
		r.file(saved, order)
	})
	test("drafting over a leftover archive says nobody can bring it back", func(r *repo) {
		start(r)
		save(r)
		r.git("branch", "--quiet", "-D", "review-saved/"+x)
		r.review("walkthrough", "draft", x).ok().says(orphaned).omits(paused)
		r.equal(r.pending(draft), "a.txt\nsrc/c.txt")
		r.file(saved, order)
	})
	test("a command that fails to draft leaves an active review alone", func(r *repo) {
		start(r)
		refused(r, []string{"walkthrough", "draft", "--offline", "develop"}, "no changes vs develop")
		r.equal(r.names(draftsDir), "feature")
	})
	test("drafting for another branch does not disturb an active review", func(r *repo) {
		start(r)
		r.review("next").ok()
		before := r.snapshot()
		r.review("walkthrough", "draft", "feature/y").ok()
		r.unchanged(before, "branch", "head", "config", "index", "worktree")
		r.equal(r.pending(draftsDir+"feature/y.md"), "y.txt")
		reading(r, "[2/2] on a.txt")
	})
	test("rebuilding the draft mid-review does not move the cursor", func(r *repo) {
		r.write(draft, "# Walkthrough\n\n## 2. a.txt\nsecond\n\n## 1. src/c.txt\nfirst\n")
		start(r)
		r.review("next").ok()
		reading(r, "[2/2] on a.txt")
		r.review("walkthrough", "draft", "--build", x).ok()
		r.equal(r.prose(draft), walkthroughText("", "src/c.txt\nfirst", "a.txt\nsecond"))
		r.equal(r.meta(x, "reviewmode"), "walk")
		r.equal(r.meta(x, "reviewwalkstep"), "2")
		reading(r, "[2/2] on a.txt")
	})
	test("deleting the draft mid-review names the real cause, not HEAD", func(r *repo) {
		start(r)
		r.remove(draft)
		refused(r, []string{"status"}, "the walkthrough this review was reading is gone", "git review walkthrough draft feature/x").omits("git reset --soft")
	})

	// ---- what the lists say ----

	test("list marks a paused step review's row as carrying a draft", func(r *repo) {
		start(r, "--step")
		save(r)
		filed(r)
		r.review("list").ok().says("review-saved/feature/x", "step (draft) [")
		r.remove(saved)
		r.review("list").ok().says("review-saved/feature/x", "step [").omits("(draft)")
	})
	test("list marks a paused review's row as reading a draft", func(r *repo) {
		start(r)
		r.review("next").ok()
		save(r)
		filed(r)
		r.review("list").ok().says("review-saved/feature/x", "walk (draft) [2/2]")
		r.remove(saved)
		r.review("list").ok().says("walk [2/2]").omits("(draft)")
	})
	test("status --porcelain emits a draft record while the draft is in force", func(r *repo) {
		start(r)
		r.equal(r.porcelain().rows("draft", 1, 2), "draft\t"+r.work+"/"+draft)
	})
	test("a review on the author's walkthrough emits no draft record", func(r *repo) {
		r.remove(draft)
		r.advance(x, "walkthrough", walkthroughFile, "# Walkthrough\n\n## 1. a.txt\nauthor prose\n\n## 2. src/c.txt\nmore\n")
		start(r)
		r.equal(r.meta(x, "reviewmode"), "walk")
		r.equal(r.porcelain().rows("draft"), "")
	})
}
