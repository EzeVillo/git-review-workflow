package suite

import (
	"strings"
	"testing"
)

// The basic path: open a review of a PR, correct something and hand it over.
func TestReview(t *testing.T) {
	const (
		review, fixes = "review/feature/x", "review-fixes/feature/x"
		pr            = "a\nB\nc\nd\n"
		differs       = "differs from your local"
		nothing       = "no review changes"
	)
	base := project("origin", func(r *repo) {
		r.commit("base", "app.txt", "a\nb\nc\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("pr1", "app.txt", pr)
		r.push()
	})
	start := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"start"}, args...)...).ok()
	}
	// opened: there is a review of this source that shows exactly these lines.
	opened := func(r *repo, source, added string) {
		r.Helper()
		r.on("review/" + source)
		r.equal(r.meta(source, "reviewsource"), source)
		r.equal(r.added(), added)
		r.equal(r.git("diff", "--name-only"), "")
	}
	// refused: the command fails with this and nothing changes.
	refused := func(r *repo, args []string, parts ...string) *result {
		r.Helper()
		before := r.snapshot()
		res := r.review(args...).refuses(parts...)
		r.sameState(before)
		return res
	}
	on := func(name, branch string, fn func(*repo)) {
		base.run(t, name, func(r *repo) { r.git("switch", "--quiet", branch); fn(r) })
	}
	// ahead adds to feature/x a commit that is only here.
	ahead := func(r *repo) {
		r.Helper()
		r.git("switch", "--quiet", "feature/x")
		r.commit("local-only", "app.txt", pr+"local\n")
	}

	// ---- start ----

	base.run(t, "review start stages the whole PR as a diff", func(r *repo) {
		start(r, "feature/x")
		opened(r, "feature/x", "B\nd")
	})
	base.run(t, "review start accepts -- as the end-of-options separator", func(r *repo) {
		start(r, "--", "feature/x", "develop")
		opened(r, "feature/x", "B\nd")
	})
	base.run(t, "review start -- takes a dash-leading name as a branch, not an option", func(r *repo) {
		refused(r, []string{"start", "--", "-nope", "develop"}, "-nope").omits("unknown option")
	})
	base.run(t, "review start refuses a dirty working tree", func(r *repo) {
		r.appendTo("app.txt", "dirty\n")
		refused(r, []string{"start", "feature/x"}, "local changes")
	})
	base.run(t, "review start fails for an unknown branch", func(r *repo) {
		refused(r, []string{"start", "nope/nope"}, "origin/nope/nope not found")
	})
	base.run(t, "review start honours reviewworkflow.base config", func(r *repo) {
		start(r, "feature/x")
		r.equal(r.meta("feature/x", "reviewbase"), "develop")
	})
	base.run(t, "a full review with no base configured fails asking to set one", func(r *repo) {
		r.git("config", "--unset", "reviewworkflow.base")
		refused(r, []string{"start", "feature/x"}, "no base branch set")
	})
	base.run(t, "review start accepts a tag as the base", func(r *repo) {
		r.git("tag", "v1.0", "develop")
		start(r, "feature/x", "v1.0")
		r.equal(r.meta("feature/x", "reviewbase"), "v1.0")
		opened(r, "feature/x", "B\nd")
	})
	base.run(t, "review start accepts a commit SHA as the base", func(r *repo) {
		sha := r.git("rev-parse", "develop")
		start(r, "feature/x", sha)
		r.equal(r.meta("feature/x", "reviewbase"), sha)
		opened(r, "feature/x", "B\nd")
	})
	base.run(t, "review start fails clearly when the base resolves to nothing", func(r *repo) {
		refused(r, []string{"start", "feature/x", "no-such-base"}, "no-such-base", "not found")
	})
	base.run(t, "review start rejects a base given both positionally and with --base", func(r *repo) {
		refused(r, []string{"start", "feature/x", "develop", "--base", "main"}, "base given more than once")
	})
	base.run(t, "review start rejects --base given twice in the = form", func(r *repo) {
		refused(r, []string{"start", "feature/x", "--base=develop", "--base=main"}, "base given more than once")
	})
	base.run(t, "review start --base= rejects an empty value, not silently ignored", func(r *repo) {
		refused(r, []string{"start", "feature/x", "--base="}, "--base requires a base")
	})
	base.run(t, "review start --base with no value at the end of the args is rejected", func(r *repo) {
		refused(r, []string{"start", "feature/x", "--base"}, "--base requires a base")
	})
	base.run(t, "review start reports nothing to review for a source already at the base", func(r *repo) {
		refused(r, []string{"start", "develop", "develop"}, "no commits to review")
	})

	// ---- start without a branch ----

	on("review start with no branch reviews the current branch", "feature/x", func(r *repo) {
		start(r, "--local")
		opened(r, "feature/x", "B\nd")
	})
	on("review start --base reviews the current branch against an explicit base", "feature/x", func(r *repo) {
		r.git("config", "--unset", "reviewworkflow.base")
		start(r, "--base", "develop", "--local")
		r.equal(r.meta("feature/x", "reviewbase"), "develop")
		opened(r, "feature/x", "B\nd")
	})
	on("review start with no branch fails on a detached HEAD", "feature/x", func(r *repo) {
		r.git("switch", "--quiet", "--detach")
		refused(r, []string{"start", "--local"}, "detached")
	})
	base.run(t, "review start with no branch refuses to review a review/* branch", func(r *repo) {
		start(r, "feature/x")
		refused(r, []string{"start"}, "refusing to review a review branch")
	})
	for _, prefix := range []string{"review-saved/", "review-fixes/"} {
		base.run(t, "review start with no branch refuses to review a "+prefix+"* branch", func(r *repo) {
			r.branch(prefix+"feature/x", "feature/x")
			refused(r, []string{"start", "--local"}, "refusing to review a review branch")
		})
	}
	base.run(t, "review start with no branch accepts a branch named review-* without a slash", func(r *repo) {
		r.branch("review-dashboard", "feature/x")
		r.commit("review-dashboard-work", "app.txt", pr+"rev\n")
		start(r, "--local")
		opened(r, "review-dashboard", "B\nd\nrev")
	})
	base.run(t, "review start with no branch resolves the actual current branch, not another", func(r *repo) {
		r.branch("feature/z", "feature/x")
		r.commit("pr-z", "app.txt", pr+"z\n")
		start(r, "--local")
		opened(r, "feature/z", "B\nd\nz")
	})
	base.run(t, "review start with no branch on the base branch reports nothing to review", func(r *repo) {
		refused(r, []string{"start", "--local"}, "no commits to review")
	})
	base.run(t, "review start with no branch resolves HEAD from a linked worktree", func(r *repo) {
		r.git("worktree", "add", "--quiet", "-b", "feature/w", r.tmp+"/wt", "feature/x")
		linked := r.at(r.tmp + "/wt")
		start(linked, "--local")
		opened(linked, "feature/w", "B\nd")
		r.on("develop")
	})
	on("review start with no branch --from <commit> reviews the remote from that commit", "feature/x", func(r *repo) {
		r.commit("pr2", "app.txt", pr+"e\n")
		r.push()
		start(r, "--from", r.git("rev-parse", "origin/feature/x^"))
		opened(r, "feature/x", "e")
	})
	base.run(t, "review start with no branch --from on the base branch reports nothing to review", func(r *repo) {
		refused(r, []string{"start", "--from", r.git("rev-parse", "develop")}, "no commits to review after")
	})

	// ---- the local branch and the remote ----

	base.run(t, "review start notes when the local branch differs from the remote", func(r *repo) {
		ahead(r)
		start(r, "feature/x").says(differs + " feature/x")
		opened(r, "feature/x", "B\nd")
	})
	base.run(t, "review start --step warns when the local branch differs from the remote", func(r *repo) {
		ahead(r)
		start(r, "feature/x", "--step").says(differs + " feature/x")
		opened(r, "feature/x", "B\nd")
	})
	base.run(t, "review start does not warn when the local branch matches the remote", func(r *repo) {
		start(r, "feature/x").omits(differs)
		opened(r, "feature/x", "B\nd")
	})
	base.run(t, "review start does not warn when there is no local branch of that name", func(r *repo) {
		r.branch("feature/y", "feature/x")
		r.commit("pr-y", "app.txt", pr+"y\n")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.git("branch", "--quiet", "-D", "feature/y")
		start(r, "feature/y").omits(differs)
		opened(r, "feature/y", "B\nd\ny")
	})
	base.run(t, "review start with no branch reviews the remote, not unpushed local commits", func(r *repo) {
		ahead(r)
		start(r).says(differs + " feature/x")
		opened(r, "feature/x", "B\nd")
	})
	base.run(t, "review start with no branch --local reviews unpushed local commits without warning", func(r *repo) {
		ahead(r)
		start(r, "--local").omits(differs)
		opened(r, "feature/x", "B\nd\nlocal")
	})
	// once: stderr has this line, and only one time.
	once := func(res *result, line string) {
		res.r.Helper()
		res.r.equal(strings.Count("\n"+res.stderr, "\n"+line+"\n"), 1)
	}
	base.run(t, "review start --isolated notes when the local branch differs from the remote", func(r *repo) {
		r.setenv("XDG_STATE_HOME", r.tmp+"/state")
		ahead(r)
		note := "note: reviewing origin/feature/x (" + r.git("rev-parse", "--short", "origin/feature/x") +
			"), which differs from your local feature/x (" + r.git("rev-parse", "--short", "feature/x") +
			"); use --local to review what you have checked out"
		for _, layout := range [][]string{nil, {"--no-walk"}, {"--step"}} {
			once(start(r, append(layout, "--isolated", "feature/x")...), note)
			r.at(r.meta("feature/x", "reviewworkspacepath")).review("abort").ok()
			r.reviewBranches("")
		}
		start(r, "--isolated", "--local", "feature/x").omits(differs)
	})
	base.run(t, "review start --isolated notes the commits that arrived since the last review", func(r *repo) {
		r.setenv("XDG_STATE_HOME", r.tmp+"/state")
		start(r, "feature/x")
		r.review("finish").ok()
		r.git("switch", "--quiet", "feature/x")
		r.review("clean", "feature/x").ok()
		old := r.git("rev-parse", "--short", "HEAD")
		r.git("commit", "--quiet", "--allow-empty", "-m", "newer")
		r.push()
		once(start(r, "--isolated", "feature/x"),
			"note: previously reviewed at "+old+"; 1 new commit(s) since (use --delta to review only those)")
	})

	// ---- finish ----

	const fixed = pr + "fix\n"
	base.run(t, "review finish extracts only the reviewer edits", func(r *repo) {
		start(r, "feature/x")
		r.write("app.txt", fixed)
		r.review("finish").ok()
		r.on(fixes)
		r.equal(r.git("rev-parse", "HEAD"), r.git("rev-parse", "feature/x"))
		r.equal(r.added(), "fix")
	})
	base.run(t, "review finish --onto-source stages edits on the PR branch", func(r *repo) {
		start(r, "feature/x")
		r.write("app.txt", fixed)
		r.review("finish", "--onto-source").ok().says("feature/x ready with your edits staged")
		r.on("feature/x")
		r.equal(r.git("rev-parse", "HEAD"), r.git("rev-parse", "origin/feature/x"))
		r.equal(r.added(), "fix")
	})
	for name, onto := range sorted(map[string]bool{
		"review finish reports when there are no edits":                          false,
		"review finish --onto-source with no edits still lands on the PR branch": true,
	}) {
		base.run(t, name, func(r *repo) {
			start(r, "feature/x")
			head := r.git("rev-parse", "HEAD")
			args, branch := []string{"finish"}, fixes
			if onto {
				args, branch = append(args, "--onto-source"), "feature/x"
			}
			r.review(args...).ok().says(nothing)
			r.on(branch)
			r.equal(r.git("rev-parse", "HEAD"), r.git("rev-parse", "origin/feature/x"))
			r.equal(r.git("status", "--porcelain"), "")
			r.equal(r.meta("feature/x", "reviewundohead"), head)
		})
	}
	base.run(t, "review finish --abort after a no-edit finish restores the review for a later finish", func(r *repo) {
		start(r, "feature/x")
		r.review("finish").ok().says(nothing)
		r.on(fixes)
		r.review("finish", "--abort").ok()
		opened(r, "feature/x", "B\nd")
		r.write("app.txt", fixed)
		r.review("finish").ok().says("ready with your edits staged")
		r.on(fixes)
		r.equal(r.added(), "fix")
	})

	// ---- what is new since the last review ----

	// again leaves feature/x reviewed, with one more commit, and stands on it.
	again := func(r *repo, args ...string) {
		r.Helper()
		start(r, args...)
		r.review("finish").ok()
		r.git("switch", "--quiet", "feature/x")
		r.review("clean", "feature/x").ok()
		r.reviewBranches("")
		r.commit("pr2", "app.txt", pr+"e\n")
	}
	base.run(t, "review start --delta stages only new commits", func(r *repo) {
		again(r, "feature/x")
		r.push()
		start(r, "feature/x", "--delta")
		opened(r, "feature/x", "e")
	})
	on("review start with no branch --local --delta stages only new local commits", "feature/x", func(r *repo) {
		again(r, "--local")
		start(r, "--local", "--delta")
		opened(r, "feature/x", "e")
	})
	on("review start with no branch --local --delta --step reviews only new local commits in step mode", "feature/x", func(r *repo) {
		again(r, "--local")
		start(r, "--local", "--delta", "--step").says("[1/1]", "pr2")
		opened(r, "feature/x", "e")
		r.equal(r.meta("feature/x", "reviewmode"), "step")
	})
	base.run(t, "review start --delta without a prior review fails", func(r *repo) {
		refused(r, []string{"start", "feature/x", "--delta"}, "no previous review")
	})
	on("review start with no branch --delta without a prior review fails", "feature/x", func(r *repo) {
		refused(r, []string{"start", "--local", "--delta"}, "no previous review")
	})

	// ---- clean ----

	base.run(t, "review clean deletes the review branches", func(r *repo) {
		start(r, "feature/x")
		r.git("switch", "--quiet", "--discard-changes", "develop")
		r.review("clean", "feature/x").ok()
		r.gone("feature/x")
	})
	base.run(t, "review clean skips the currently checked out branch", func(r *repo) {
		start(r, "feature/x")
		before := r.snapshot()
		r.review("clean", "feature/x").ok().says("skipping " + review)
		r.sameState(before)
		opened(r, "feature/x", "B\nd")
	})
}
