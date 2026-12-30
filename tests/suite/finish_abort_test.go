package suite

import (
	"strings"
	"testing"
)

func TestFinishAbort(t *testing.T) {
	base := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-touch-a", "a.txt", "a1\na2\n")
		r.commit("c2-touch-b", "b.txt", "b1\nb2\n")
		r.commit("c3-touch-c", "c.txt", "c\n")
		r.commit("c4-touch-d", "d.txt", "d\n")
		r.push()
	})
	const (
		review, fixes, all = "review/feature/x", "review-fixes/feature/x", "a.txt\nb.txt\nc.txt\nd.txt"
		fixed              = "a1\na2\nWHOLEFIX\n"
		changed            = "has changes since the finish"
		none               = "no finish to abort"
	)
	// pending: there is a finish that can be undone.
	pending := func(r *repo) bool {
		r.Helper()
		recorded := r.meta("feature/x", "reviewundohead") != ""
		r.equal(r.git("for-each-ref", "refs/review-undo/feature/x/") != "", recorded)
		return recorded
	}
	// reopened: the review is as it was before the finish, with the edit.
	reopened := func(r *repo) {
		r.Helper()
		r.on(review)
		r.equal(r.staged(), all)
		r.equal(r.git("diff", "--name-only"), "a.txt")
		r.file("a.txt", fixed)
		r.tryGit("rev-parse", "--verify", "--quiet", "refs/heads/"+fixes).exits(1)
		r.equal(pending(r), false)
	}
	finish := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"finish"}, args...)...)
	}
	refused := func(r *repo, args []string, parts ...string) {
		r.Helper()
		before := r.snapshot()
		finish(r, args...).refuses(parts...)
		r.sameState(before)
	}
	abort, force := []string{"--abort"}, []string{"--abort", "--force"}
	opened := func(name string, fn func(*repo)) {
		base.run(t, name, func(r *repo) {
			r.review("start", "feature/x", "develop").ok()
			r.write("a.txt", fixed)
			fn(r)
		})
	}
	finished := func(name string, fn func(*repo)) {
		opened(name, func(r *repo) {
			finish(r).ok()
			r.on(fixes)
			r.equal(r.added(), "WHOLEFIX")
			r.equal(pending(r), true)
			fn(r)
		})
	}
	onto := func(name string, fn func(*repo)) {
		opened(name, func(r *repo) { finish(r, "--onto-source").ok(); r.on("feature/x"); fn(r) })
	}
	away := func(r *repo) { r.Helper(); r.git("switch", "--quiet", "--discard-changes", "develop") }

	finished("abort (whole) returns to the review with edits live and the PR still staged", func(r *repo) {
		finish(r, abort...).ok().says("back on " + review)
		reopened(r)
	})
	finished("abort (whole) lets you keep editing and finish again", func(r *repo) {
		finish(r, abort...).ok()
		r.write("a.txt", "a1\na2\nWHOLEFIX2\n")
		finish(r).ok()
		r.on(fixes)
		r.equal(r.staged(), "a.txt")
		r.equal(r.added(), "WHOLEFIX2")
	})
	base.run(t, "abort (whole) restores a brand-new untracked file edit", func(r *repo) {
		r.review("start", "feature/x", "develop").ok()
		r.write("newfile.txt", "brand new\n")
		finish(r).ok()
		finish(r, abort...).ok()
		r.on(review)
		r.file("newfile.txt", "brand new\n")
		r.equal(r.git("status", "--porcelain", "newfile.txt"), "?? newfile.txt")
	})
	opened("finish refuses pre-existing review-fixes without recording undo", func(r *repo) {
		r.git("branch", fixes, r.git("commit-tree", "develop^{tree}", "-m", "preexisting fixes"))
		refused(r, nil, "already exists")
		r.equal(pending(r), false)
		refused(r, abort, none)
	})
	finished("abort after a successful finish deletes the review-fixes it created", func(r *repo) {
		finish(r, abort...).ok()
		r.reviewBranches(review)
	})
	onto("abort (--onto-source) returns to the review branch", func(r *repo) {
		tip := r.git("rev-parse", "feature/x")
		finish(r, abort...).ok()
		reopened(r)
		r.equal(r.git("rev-parse", "feature/x"), tip)
	})
	finished("abort (whole) refuses when review-fixes was edited, --force discards it", func(r *repo) {
		r.appendTo("a.txt", "REFINED\n")
		refused(r, abort, changed, "--force")
		finish(r, force...).ok()
		reopened(r)
		r.equal(r.meta("feature/x", "reviewundoouthead"), "")
	})
	finished("abort (whole) refuses when review-fixes has a new commit, --force discards it", func(r *repo) {
		r.git("commit", "--quiet", "-m", "my review commit")
		refused(r, abort, changed)
		finish(r, force...).ok()
		reopened(r)
	})
	finished("abort (whole) does not false-positive: an untouched finish aborts cleanly", func(r *repo) {
		finish(r, abort...).ok().omits(changed)
		reopened(r)
	})
	finished("abort --force on an untouched finish still works (force is harmless)", func(r *repo) {
		finish(r, force...).ok()
		reopened(r)
	})
	onto("abort (--onto-source) refuses when the PR branch was edited, --force discards it", func(r *repo) {
		r.appendTo("a.txt", "ONTO-REFINED\n")
		refused(r, abort, changed)
		finish(r, force...).ok()
		reopened(r)
	})
	onto("abort --force (--onto-source) discards a new commit on the PR branch, resetting it to the tip", func(r *repo) {
		tip := r.git("rev-parse", "origin/feature/x")
		r.equal(r.git("rev-parse", "feature/x"), tip)
		r.git("commit", "--quiet", "-am", "my onto-source commit")
		refused(r, abort, changed)
		finish(r, force...).ok()
		reopened(r)
		r.equal(r.git("rev-parse", "feature/x"), tip)
	})
	finished("abort from the review branch still catches a new commit on review-fixes", func(r *repo) {
		r.git("commit", "--quiet", "-m", "my review commit")
		r.git("switch", "--quiet", review)
		refused(r, abort, changed)
		finish(r, force...).ok()
		reopened(r)
	})
	const warning = "git review finish --abort refuses to discard them without --force"
	opened("finish warns that --abort will not discard edits without --force", func(r *repo) {
		finish(r).ok().says(warning)
	})
	base.run(t, "step finish warns the same way", func(r *repo) {
		r.review("start", "feature/x", "--step").ok()
		r.appendTo("a.txt", "FIXA\n")
		finish(r).ok().says(warning)
	})
	opened("--force without --abort is rejected", func(r *repo) { refused(r, []string{"--force"}, "only applies to --abort") })
	opened("abort with no prior finish fails", func(r *repo) { refused(r, abort, none) })
	finished("a second abort fails: there is no longer a finish to undo", func(r *repo) {
		finish(r, abort...).ok()
		refused(r, abort, none)
	})
	finished("abort rejects being combined with other options", func(r *repo) {
		refused(r, []string{"--abort", "--resume"}, "takes no other options")
		refused(r, []string{"--abort", "--onto-source"}, "takes no other options")
	})
	base.run(t, "--onto-source --resume with nothing in progress reports nothing to resume", func(r *repo) {
		r.review("start", "feature/x", "--step").ok()
		refused(r, []string{"--onto-source", "--resume"}, "nothing to resume")
	})
	finished("review clean removes a finish undo point left unaborted", func(r *repo) {
		away(r)
		r.review("clean", "feature/x").ok()
		r.equal(pending(r), false)
	})
	finished("abort fails clearly when the undo snapshot refs were deleted by hand", func(r *repo) {
		for ref := range strings.FieldsSeq(r.git("for-each-ref", "--format=%(refname)", "refs/review-undo/feature/x/")) {
			r.git("update-ref", "-d", ref)
		}
		before := r.snapshot()
		finish(r, abort...).refuses("undo snapshot for review/feature/x is gone", "git review clean feature/x").omits("Needed a single revision")
		r.unchanged(before)
		away(r)
		r.review("clean", "feature/x").ok()
		r.equal(pending(r), false)
	})

	// ---- from another branch ----

	finished("abort from another branch undoes the only pending finish", func(r *repo) {
		away(r)
		finish(r, abort...).ok()
		reopened(r)
	})
	finished("abort from another branch prefers the completed finish when a conflict undo also exists", func(r *repo) {
		away(r)
		develop := r.git("rev-parse", "develop")
		r.git("branch", "review/feature/z", "develop")
		for _, setting := range [][2]string{{"source", "feature/z"}, {"mode", "whole"}, {"undohead", develop}, {"resume", "conflict"}} {
			r.git("config", "branch.review/feature/z.review"+setting[0], setting[1])
		}
		for _, part := range []string{"index", "worktree"} {
			r.git("update-ref", "refs/review-undo/feature/z/"+part, r.git("commit-tree", "develop^{tree}", "-m", part))
		}
		finish(r, abort...).ok()
		reopened(r)
		r.equal(r.meta("feature/z", "reviewundohead"), develop)
	})
	finished("abort undoes the finish of the review it is run from, and asks which one elsewhere", func(r *repo) {
		away(r)
		r.git("branch", "feature/y", "feature/x~1")
		r.review("start", "--local", "feature/y", "develop").ok()
		r.write("a.txt", fixed)
		finish(r).ok()
		away(r)
		refused(r, abort, "multiple finishes to abort", "review/feature/x", "review/feature/y")
		r.git("switch", "--quiet", review)
		finish(r, abort...).ok()
		reopened(r)
		r.reviewBranches("review-fixes/feature/y", review, "review/feature/y")
		if r.meta("feature/y", "reviewundohead") == "" {
			r.Fatal("the other finish can no longer be undone")
		}
	})
	finished("abort from another branch refuses to discard the changes made there", func(r *repo) {
		away(r)
		r.write("b.txt", "work in progress\n")
		r.write("c.txt", "mine\n")
		refused(r, abort, "error: develop has changes that aborting the finish would discard:\n", "\n  b.txt\n")
		r.git("stash", "push", "--quiet", "--include-untracked")
		finish(r, abort...).ok()
		reopened(r)
		r.equal(r.git("show", "stash@{0}:b.txt"), "work in progress")
	})
	base.run(t, "abort from another branch accepts the corrections of the finish carried there", func(r *repo) {
		r.review("start", "feature/x", "develop").ok()
		r.write("extra.txt", "new file\n")
		finish(r).ok()
		r.git("switch", "--quiet", "develop")
		r.equal(r.staged(), "extra.txt")
		finish(r, abort...).ok()
		r.on(review)
		r.file("extra.txt", "new file\n")
	})
	finished("abort --force from another branch discards its changes but not its untracked files", func(r *repo) {
		r.git("commit", "--quiet", "-m", "fixes")
		r.git("switch", "--quiet", "develop")
		r.write("b.txt", "work in progress\n")
		r.write("c.txt", "mine\n")
		refused(r, force, "the review has its own version of these untracked files:\n", "\n  c.txt\n")
		r.remove("c.txt")
		finish(r, force...).ok()
		reopened(r)
		r.file("b.txt", "b1\nb2\n")
		r.file("c.txt", "c\n")
	})
	finished("abort from another branch keeps an ignored file that the review would overwrite", func(r *repo) {
		away(r)
		r.appendTo(".git/info/exclude", "c.txt\n")
		r.write("c.txt", "private build output\n")
		refused(r, abort, "c.txt")
		refused(r, force, "c.txt")
		r.rename("c.txt", r.tmp+"/c.txt")
		finish(r, force...).ok()
		reopened(r)
	})

	// ---- the upstream of the branch that a finish creates ----

	const uncovered = "note: origin/feature/x has 1 commit that this review did not cover"
	// meanwhile publishes a commit that the open review does not have.
	meanwhile := func(r *repo) (tip string) {
		r.Helper()
		tip = r.meta("feature/x", "reviewtip")
		pushed := r.git("commit-tree", tip+"^{tree}", "-p", tip, "-m", "meanwhile")
		r.git("push", "--quiet", "origin", pushed+":refs/heads/feature/x")
		r.equal(r.git("rev-parse", "refs/remotes/origin/feature/x"), pushed)
		return tip
	}
	base.run(t, "finish gives the PR branch it creates its upstream and tells what was not reviewed", func(r *repo) {
		r.git("branch", "--quiet", "-D", "feature/x")
		r.review("start", "feature/x").ok()
		tip := meanwhile(r)
		r.write("a.txt", fixed)
		finish(r, "--onto-source").ok().says(uncovered, "note: commit your edits before you switch branches")
		r.on("feature/x")
		r.equal(r.git("rev-parse", "HEAD"), tip)
		r.equal(r.staged(), "a.txt")
		r.equal(r.git("rev-parse", "--symbolic-full-name", "@{upstream}"), "refs/remotes/origin/feature/x")
		r.equal(r.git("rev-list", "--count", "HEAD..@{upstream}"), "1")
		finish(r, abort...).ok()
		reopened(r)
		r.tryGit("rev-parse", "--verify", "--quiet", "refs/heads/feature/x").exits(1)
		r.tryGit("config", "--get-regexp", `^branch\.feature/x\.`).exits(1)
	})
	base.run(t, "finish onto a separate branch tells what was not reviewed and sets no upstream", func(r *repo) {
		r.review("start", "feature/x").ok()
		meanwhile(r)
		finish(r).ok().says(uncovered).omits("before you switch branches")
		r.on(fixes)
		r.tryGit("config", "branch."+fixes+".merge").exits(1)
	})
	base.run(t, "finish creates the PR branch without upstream when nothing tracks it", func(r *repo) {
		r.git("branch", "--quiet", "-D", "feature/x")
		r.git("update-ref", "-d", "refs/remotes/origin/feature/x")
		r.review("start", "feature/x").ok()
		r.write("a.txt", fixed)
		finish(r, "--onto-source").ok().omits("did not cover")
		r.on("feature/x")
		r.equal(r.staged(), "a.txt")
		r.tryGit("config", "branch.feature/x.merge").exits(1)
	})
	base.run(t, "finish keeps the upstream of a PR branch that already existed", func(r *repo) {
		r.git("branch", "--quiet", "--set-upstream-to=origin/develop", "feature/x")
		r.review("start", "feature/x").ok()
		finish(r, "--onto-source").ok().omits("did not cover")
		r.equal(r.git("config", "branch.feature/x.merge"), "refs/heads/develop")
	})
	base.run(t, "an isolated finish gives the PR branch it creates its upstream", func(r *repo) {
		r.git("branch", "--quiet", "-D", "feature/x")
		r.review("start", "--isolated", "feature/x").ok()
		isolated := r.at(r.meta("feature/x", "reviewworkspacepath"))
		isolated.write("a.txt", fixed)
		isolated.review("finish", "--onto-source").ok()
		r.equal(r.git("rev-parse", "--symbolic-full-name", "feature/x@{upstream}"), "refs/remotes/origin/feature/x")
	})
	base.run(t, "finish in a new checkout warns that this one stays on the review", func(r *repo) {
		r.review("start", "feature/x").ok()
		out := r.at(r.tmp + "/out")
		r.equal(finish(r, "--workspace", out.dir).ok().says("note: this checkout is still on "+review).out(), out.dir)
		// It is a repository of its own, with only this branch.
		out.on("review-fixes")
		r.on(review)
		r.review("clean", "--keep-fixes", "feature/x").ok()
		r.on("develop")
		r.equal(r.git("status", "--porcelain"), "")
	})
}
