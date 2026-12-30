package suite

import (
	"strings"
	"testing"
)

// Reviews that are put aside, and the reading orders whose review is over.

func TestSave(t *testing.T) {
	saving := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-touch-a", "a.txt", "a1\na2\n")
		r.commit("c2-touch-b", "b.txt", "b1\nb2\n")
		r.commit("c3-touch-c", "c.txt", "c\n")
		r.commit("c4-touch-d", "d.txt", "d\n")
		r.push()
	})
	const review, aside, all = "review/feature/x", "review-saved/feature/x", "a.txt\nb.txt\nc.txt\nd.txt"
	// opened is inside a review of the whole PR, with one line of the reviewer.
	opened := func(name string, fn func(*repo)) {
		saving.run(t, name, func(r *repo) {
			r.review("start", "feature/x", "develop").ok()
			r.appendTo("a.txt", "WHOLEFIX\n")
			fn(r)
		})
	}
	// stepped is one by commits that was saved in the first of them.
	stepped := func(name string, fn func(*repo)) {
		saving.run(t, name, func(r *repo) {
			r.review("start", "feature/x", "--step").ok()
			r.appendTo("a.txt", "FIXA\n")
			r.review("save").ok()
			r.reviewBranches(aside)
			fn(r)
		})
	}
	// edits is what the work tree has over the index.
	edits := func(r *repo) string {
		r.Helper()
		return r.git("diff", "--unified=0", "--no-prefix")
	}
	onlyLine := func(r *repo, line string) {
		r.Helper()
		r.equal(r.git("diff", "--numstat"), "1\t0\ta.txt")
		if !strings.HasSuffix(edits(r), "\n+"+line) {
			r.Fatalf("expected only the line %s:\n%s", line, edits(r))
		}
	}
	refused := func(r *repo, args []string, parts ...string) {
		r.Helper()
		before := r.snapshot()
		r.review(args...).refuses(parts...)
		r.unchanged(before)
	}
	resume := []string{"continue", "feature/x"}
	other := func(r *repo) {
		r.Helper()
		r.branch("feature/y", "develop")
		r.commit("c-y", "y.txt", "y\n")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.review("start", "feature/y", "develop").ok()
		r.review("save").ok()
	}

	opened("save (whole) returns to the start branch and swaps review/ for review-saved/", func(r *repo) {
		r.review("save").ok()
		r.on("develop")
		r.reviewBranches(aside)
		r.equal(r.git("status", "--porcelain"), "")
	})
	opened("save refuses when a finish undo is still live on the review branch", func(r *repo) {
		r.review("finish").ok()
		r.git("switch", "--quiet", "--discard-changes", review)
		if r.meta("feature/x", "reviewundohead") == "" {
			r.Fatal("expected something to undo the finish")
		}
		refused(r, []string{"save"}, "finish", "--abort")
	})
	saving.run(t, "save off a review branch fails", func(r *repo) {
		before := r.snapshot()
		r.review("save").fails(2, "error: not on a review/* branch (HEAD is develop)")
		r.unchanged(before)
	})
	saving.run(t, "save (step) reports a deleted reviewcount key instead of dying silently", func(r *repo) {
		r.review("start", "feature/x", "--step").ok()
		r.git("config", "--unset", "branch."+review+".reviewcount")
		refused(r, []string{"save"}, "missing review metadata")
	})
	opened("continue (whole) restores the staged PR diff and the edits, then finish extracts them", func(r *repo) {
		r.review("save").ok()
		r.review(resume...).ok()
		r.on(review)
		r.reviewBranches(review)
		r.equal(r.staged(), all)
		onlyLine(r, "WHOLEFIX")
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		r.equal(r.staged(), "a.txt")
		r.equal(r.added(), "WHOLEFIX")
	})
	saving.run(t, "continue (whole) survives a gc when the base was merged into the PR", func(r *repo) {
		// The lower bound without the base content is a commit that no branch has.
		r.needsFold()
		first := r.git("rev-parse", "feature/x~3")
		r.advance("develop", "base2", "base2.txt", "base-moved\n")
		r.git("switch", "--quiet", "feature/x")
		r.git("merge", "--quiet", "--no-edit", "develop")
		r.git("switch", "--quiet", "develop")
		r.advance("feature/x", "c5-touch-a-again", "a.txt", "a1\na2\na3\n")
		r.review("start", "feature/x", "--from", first).ok()
		r.equal(r.staged(), all)
		r.appendTo("a.txt", "GCFIX\n")
		r.review("save").ok()
		r.git("reflog", "expire", "--expire-unreachable=now", "--all")
		r.git("gc", "--prune=now", "--quiet")
		r.review(resume...).ok()
		r.equal(r.staged(), all)
		onlyLine(r, "GCFIX")
	})
	saving.run(t, "continue (whole) with no edits round-trips a clean review", func(r *repo) {
		r.review("start", "feature/x", "develop").ok()
		r.review("save").ok()
		r.review(resume...).ok()
		r.equal(r.staged(), all)
		r.equal(edits(r), "")
	})
	stepped("continue reports a deleted metadata key instead of dying silently", func(r *repo) {
		r.git("config", "--unset", "branch."+aside+".reviewstart")
		refused(r, resume, "missing review metadata")
	})
	opened("continue (whole) reports a deleted reviewsavedlower instead of dying silently", func(r *repo) {
		r.review("save").ok()
		r.git("config", "--unset", "branch."+aside+".reviewsavedlower")
		refused(r, resume, "missing review metadata")
	})
	stepped("continue with no argument resumes the only saved review", func(r *repo) {
		r.review("continue").ok()
		r.on(review)
		r.reviewBranches(review)
		onlyLine(r, "FIXA")
	})
	stepped("continue with no argument lists choices when several reviews are saved", func(r *repo) {
		other(r)
		refused(r, []string{"continue"}, "more than one saved review", "feature/x", "feature/y")
	})
	saving.run(t, "continue names an unknown saved review clearly", func(r *repo) {
		refused(r, []string{"continue", "nope"}, "no saved review for nope")
	})
	stepped("continue with a dirty working tree fails", func(r *repo) {
		r.appendTo("a.txt", "dirty\n")
		refused(r, resume, "local changes")
	})
	stepped("continue fails when the review is already active", func(r *repo) {
		r.review(resume...).ok()
		refused(r, resume, "no saved review for feature/x")
	})
	stepped("review list shows a saved review under \"saved\"", func(r *repo) {
		r.review("list").clean().says("saved", aside)
	})
	stepped("review start refuses to start when a saved review of the branch exists", func(r *repo) {
		refused(r, []string{"start", "feature/x", "develop"}, "saved review of feature/x", "git review continue")
	})
	stepped("review clean does not touch a saved review", func(r *repo) {
		before := r.snapshot()
		r.review("clean").ok()
		r.unchanged(before)
		r.review(resume...).ok()
		r.equal(r.meta("feature/x", "reviewreadstep"), "1")
		onlyLine(r, "FIXA")
	})

	// ---- forget --saved ----

	marker := func(r *repo) string { r.Helper(); return r.marker("", "feature/x") }
	saving.run(t, "forget-saved discards the branch, its banked edits and rolls back the delta marker", func(r *repo) {
		r.review("start", "feature/x", "--step").ok()
		r.appendTo("a.txt", "FIXA\n")
		r.review("next").ok()
		r.review("save").ok()
		r.equal(marker(r), r.git("rev-parse", "origin/feature/x"))
		// Earlier versions kept the edits of each commit in one.
		r.git("update-ref", "refs/review-saved-edits/feature/x/1", "develop")
		r.review("forget", "--saved", "feature/x").ok()
		r.reviewBranches()
		r.equal(r.git("for-each-ref", "refs/review-saved-edits/feature/x/"), "")
		r.equal(marker(r), "")
	})
	stepped("forget-saved --all discards every saved review", func(r *repo) {
		other(r)
		r.reviewBranches(aside, "review-saved/feature/y")
		r.review("forget", "--saved", "--all").ok()
		r.reviewBranches()
	})
	stepped("forget-saved --dry-run previews without discarding", func(r *repo) {
		before := r.snapshot()
		r.review("forget", "--saved", "feature/x", "--dry-run").ok().says("would discard saved review of feature/x")
		r.unchanged(before)
	})
	stepped("forget-saved rejects combining a branch with --all", func(r *repo) {
		refused(r, []string{"forget", "--saved", "feature/x", "--all"}, "use either <branch> or --all, not both")
	})
	stepped("forget-saved rejects --stale (it only applies to --delta)", func(r *repo) {
		refused(r, []string{"forget", "--saved", "--stale"}, "--stale only applies to --delta")
	})
	saving.run(t, "forget-saved on a branch with no saved review is a no-op note", func(r *repo) {
		r.review("forget", "--saved", "feature/x").ok().says("no saved review for feature/x")
	})
	saving.run(t, "forget-saved rolls the delta marker back to the prior review, not clearing it", func(r *repo) {
		first := r.git("rev-parse", "origin/feature/x")
		r.review("start", "feature/x", "develop").ok()
		r.closed("feature/x")
		r.equal(marker(r), first)
		r.advance("feature/x", "c5-touch-e", "e.txt", "e\n")
		r.review("start", "feature/x", "develop").ok()
		r.review("save").ok()
		r.equal(marker(r), r.git("rev-parse", "origin/feature/x"))
		r.review("forget", "--saved", "feature/x").ok()
		r.equal(marker(r), first)
	})
	saving.run(t, "forget-saved on a local saved review rolls back the local marker section, not the remote", func(r *repo) {
		remote := r.git("rev-parse", "develop")
		r.git("config", "reviewworkflow.feature/x.reviewed", remote)
		r.review("start", "feature/x", "--local", "--step").ok()
		r.equal(r.marker("local", "feature/x"), r.git("rev-parse", "feature/x"))
		r.review("save").ok()
		r.review("forget", "--saved", "feature/x").ok()
		r.equal(r.marker("local", "feature/x"), "")
		r.equal(marker(r), remote)
	})
	stepped("forget-saved skips the saved branch when it is currently checked out", func(r *repo) {
		r.git("switch", "--quiet", aside)
		before := r.snapshot()
		r.review("forget", "--saved", "feature/x").ok().says("currently checked out")
		r.unchanged(before)
	})
}

func TestForgetDraftReviewed(t *testing.T) {
	drafts := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n")
		r.push()
		r.branch("feature/checkout", "develop")
		r.commit("checkout", "a.txt", "a1\na2\n")
		r.push()
		r.branch("telemetry", "develop")
		r.commit("telemetry", "t.txt", "t\n")
		r.push()
	})
	const branch, order = "feature/checkout", draftsDir + "feature/checkout.md"
	// states are the drafts that there are, and whether their review is over.
	states := func(r *repo, want string) {
		r.Helper()
		r.equal(r.review("config", "--porcelain").clean().rows("draft", 2, 8), want)
	}
	fresh, over := func(r *repo) { r.Helper(); states(r, branch+"\tfresh") }, func(r *repo) { r.Helper(); states(r, branch+"\treviewed") }
	fill := func(r *repo, branch string, flags ...string) {
		r.Helper()
		r.fillDraft(branch)
		r.review(append(append([]string{"walkthrough", "draft", "--build"}, flags...), branch)...).ok()
	}
	drafted := func(name string, fn func(*repo)) {
		drafts.run(t, name, func(r *repo) { r.review("walkthrough", "draft", branch).ok(); fresh(r); fn(r) })
	}
	reviewed := func(name string, fn func(*repo)) {
		drafted(name, func(r *repo) {
			fill(r, branch)
			r.review("start", branch).ok()
			r.appendTo("a.txt", "edited by the reviewer\n")
			r.review("finish").ok()
			r.git("commit", "--quiet", "-m", "fixes")
			r.git("switch", "--quiet", "develop")
			r.review("clean", "--keep-fixes").ok()
			over(r)
			fn(r)
		})
	}
	forget := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"forget", "--draft", "--reviewed"}, args...)...)
	}
	const none = "no walkthrough drafts whose review is over"

	drafted("a draft for a branch nobody has reviewed reports fresh", func(*repo) {})
	reviewed("after a completed review and a clean the draft reports reviewed", func(r *repo) { r.present(order) })
	reviewed("a draft regenerated after the review reports fresh again", func(r *repo) {
		r.advance(branch, "more", "a.txt", "a1\na2\na3\n")
		r.review("walkthrough", "draft", "--force", branch).ok()
		fresh(r)
	})
	reviewed("a reading order that is not written through is never reviewed", func(r *repo) {
		r.review("walkthrough", "draft", "--force", branch).ok()
		fresh(r)
		fill(r, branch)
		over(r)
	})
	reviewed("an empty draft is fresh, not complete", func(r *repo) {
		r.write(order, "")
		fresh(r)
	})
	drafted("a marker of the other flavour does not mark a draft as reviewed", func(r *repo) {
		// Complete, so that only the marker is missing.
		fill(r, branch)
		fresh(r)
		r.git("config", "reviewworkflowlocal."+branch+".reviewed", r.git("rev-parse", "origin/"+branch))
		fresh(r)
	})
	drafts.run(t, "a local draft is answered by the local marker", func(r *repo) {
		r.review("walkthrough", "draft", "--local", branch).ok()
		fill(r, branch, "--local")
		fresh(r)
		r.git("config", "reviewworkflowlocal."+branch+".reviewed", r.git("rev-parse", branch))
		over(r)
	})
	drafted("a draft whose instruction block was deleted by hand reports fresh", func(r *repo) {
		fill(r, branch)
		r.git("config", "reviewworkflow."+branch+".reviewed", r.git("rev-parse", "origin/"+branch))
		over(r)
		r.withoutBlock(branch)
		fresh(r)
	})
	drafted("an aborted review leaves the draft fresh", func(r *repo) {
		fill(r, branch)
		r.review("start", branch).ok()
		r.review("abort").ok()
		fresh(r)
	})

	reviewed("forget --draft --reviewed deletes the spent drafts and keeps the rest", func(r *repo) {
		r.review("walkthrough", "draft", "telemetry").ok()
		forget(r).prints("forgot the walkthrough draft for " + branch)
		r.absent(order)
		states(r, "telemetry\tfresh")
	})
	reviewed("forget --draft --reviewed --dry-run deletes nothing", func(r *repo) {
		before := r.snapshot()
		forget(r, "--dry-run").prints("would forget the walkthrough draft for " + branch)
		r.unchanged(before)
		over(r)
	})
	drafts.run(t, "forget --draft --reviewed says so when nothing is spent", func(r *repo) {
		r.review("walkthrough", "draft", "telemetry").ok()
		forget(r).prints(none)
		states(r, "telemetry\tfresh")
	})
	drafts.run(t, "forget --draft --reviewed on a repository with no drafts at all is a no-op", func(r *repo) {
		forget(r).prints(none)
	})
	drafted("forget --draft --reviewed skips a draft a live review is reading", func(r *repo) {
		fill(r, branch)
		r.review("start", branch).ok()
		r.equal(r.meta(branch, "reviewmode"), "walk")
		over(r)
		forget(r).ok().says("skipping "+branch).omits("forgot the walkthrough draft", none)
		over(r)
	})
	drafts.run(t, "forget --draft --reviewed still deletes a draft a whole review is holding", func(r *repo) {
		r.review("walkthrough", "draft", "telemetry").ok()
		fill(r, "telemetry")
		r.review("start", "--no-walk", "telemetry").ok()
		states(r, "telemetry\treviewed")
		forget(r).ok().says("forgot the walkthrough draft for telemetry")
		states(r, "")
	})
	for name, args := range map[string][3]string{
		"forget --draft --reviewed refuses to be combined with a branch or --all": {"--draft --reviewed feature/checkout", "--draft --reviewed --all", "use only one of <branch>, --all and --reviewed"},
		"forget --reviewed is refused in the other two modes":                     {"--delta --reviewed --all", "--saved --reviewed --all", "--reviewed only applies to --draft"},
	} {
		drafted(name, func(r *repo) {
			before := r.snapshot()
			for _, flags := range args[:2] {
				r.review(append([]string{"forget"}, strings.Fields(flags)...)...).refuses(args[2])
			}
			r.unchanged(before)
		})
	}
	drafts.run(t, "forget --draft --reviewed appears in the usage", func(r *repo) {
		r.review("forget", "-h").clean().says("--reviewed", "delete only the drafts whose review is over")
	})
}
