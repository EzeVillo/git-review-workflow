package suite

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Reviews of local branches, and the verbs that remove what reviews leave.

// closed ends the review of a branch without edits, and returns to develop.
func (r *repo) closed(branch string) {
	r.Helper()
	r.review("finish").ok()
	r.git("switch", "--quiet", "--discard-changes", "develop")
	r.review("clean", branch).ok()
	r.reviewBranches()
}

// marker is up to where a branch was reviewed: the remote one, or the local one.
func (r *repo) marker(kind, branch string) string {
	r.Helper()
	return r.tryGit("config", "reviewworkflow"+kind+"."+branch+".reviewed").out()
}

func TestLocal(t *testing.T) {
	// The second commit of feature/x is not pushed.
	local := project("origin", func(r *repo) {
		r.commit("base", "base.txt", "base\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-add-a", "a.txt", "a\n")
		r.push()
		r.commit("c2-add-b", "b.txt", "b\n")
	})
	unreachable := func(r *repo) { r.Helper(); r.git("remote", "set-url", "origin", r.tmp+"/does-not-exist.git") }
	tip := func(r *repo) string { r.Helper(); return r.git("rev-parse", "feature/x") }
	start := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"start", "feature/x"}, args...)...)
	}
	markers := func(r *repo, remote, local string) {
		r.Helper()
		r.equal(r.marker("", "feature/x"), remote)
		r.equal(r.marker("local", "feature/x"), local)
	}
	reviewed := func(r *repo, args ...string) { r.Helper(); start(r, args...).ok(); r.closed("feature/x") }
	third := func(r *repo) {
		r.Helper()
		r.git("switch", "--quiet", "feature/x")
		r.commit("c3-add-c", "c.txt", "c\n")
		r.git("switch", "--quiet", "develop")
	}

	local.run(t, "--local reviews the local tip, including unpushed commits", func(r *repo) {
		start(r, "--local").ok()
		r.on("review/feature/x")
		r.equal(r.staged(), "a.txt\nb.txt")
	})
	local.run(t, "--local still fetches for the base; fails clearly with an unreachable remote", func(r *repo) {
		unreachable(r)
		before := r.snapshot()
		start(r, "--local").refuses("could not update from origin")
		r.unchanged(before, "branch", "head", "index", "worktree", "config")
		r.gone("feature/x")
	})
	local.run(t, "--offline does not fetch; works with an unreachable remote", func(r *repo) {
		unreachable(r)
		start(r, "--offline").ok()
		r.on("review/feature/x")
		r.equal(r.staged(), "a.txt\nb.txt")
	})
	local.run(t, "--local names origin's base, not the local one, in the range message", func(r *repo) {
		start(r, "--local").ok().says("(vs origin/develop)")
	})
	local.run(t, "--offline names the local base, not the remote, in the range message", func(r *repo) {
		start(r, "--offline").ok().says("(vs develop)").omits("origin/")
	})
	local.run(t, "--local still resolves the base from origin even when the local base branch is gone", func(r *repo) {
		r.git("switch", "--quiet", "feature/x")
		r.git("branch", "-D", "develop")
		start(r, "--local").ok().says("(vs origin/develop)")
		r.equal(r.staged(), "a.txt\nb.txt")
	})
	local.run(t, "--offline fails clearly when the local base branch is missing", func(r *repo) {
		r.git("switch", "--quiet", "feature/x")
		r.git("branch", "-D", "develop")
		before := r.snapshot()
		start(r, "--offline").refuses("develop not found")
		r.unchanged(before)
	})
	local.run(t, "--local records a separate marker that does not collide with the remote one", func(r *repo) {
		start(r, "--local").ok()
		markers(r, "", tip(r))
	})
	local.run(t, "a local review does not disturb a prior remote review's marker", func(r *repo) {
		reviewed(r)
		start(r, "--local").ok()
		markers(r, r.git("rev-parse", "origin/feature/x"), tip(r))
	})
	local.run(t, "abort rolls back the local marker, leaving the remote marker intact", func(r *repo) {
		reviewed(r)
		start(r, "--local").ok()
		r.review("abort").ok()
		markers(r, r.git("rev-parse", "origin/feature/x"), "")
	})
	local.run(t, "review finish on a local review extracts edits locally", func(r *repo) {
		start(r, "--local").ok()
		r.write("b.txt", "b\nFIXB\n")
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		r.equal(r.git("rev-parse", "HEAD"), tip(r))
		r.equal(r.added(), "FIXB")
	})
	local.run(t, "review finish --onto-source on a local review stages onto the local branch", func(r *repo) {
		start(r, "--local").ok()
		before := tip(r)
		r.write("b.txt", "b\nFIXB\n")
		r.review("finish", "--onto-source").ok().says("feature/x ready with your edits staged")
		r.on("feature/x")
		r.equal(tip(r), before)
		r.equal(r.added(), "FIXB")
	})
	local.run(t, "review finish on a local --step review replays banked edits locally", func(r *repo) {
		start(r, "--local", "--step").ok()
		r.write("a.txt", "a\nFIXA\n")
		r.review("next").ok()
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		r.equal(r.staged(), "a.txt")
		r.equal(r.added(), "FIXA")
	})
	local.run(t, "--local --step records the local marker and the local flag", func(r *repo) {
		start(r, "--local", "--step").ok()
		r.on("review/feature/x")
		r.equal(r.meta("feature/x", "reviewlocal"), "1")
		markers(r, "", tip(r))
	})
	local.run(t, "abort on a local --step review rolls back the local marker", func(r *repo) {
		start(r, "--local", "--step").ok()
		r.review("abort").ok()
		r.on("develop")
		markers(r, "", "")
	})
	local.run(t, "review forget --delta <branch> clears the local marker", func(r *repo) {
		reviewed(r, "--local")
		r.review("forget", "--delta", "feature/x").prints("forgot delta marker for feature/x (local)")
		markers(r, "", "")
	})
	local.run(t, "review forget --delta --stale clears a local marker when the local branch is gone", func(r *repo) {
		reviewed(r, "--local")
		r.git("branch", "-D", "feature/x")
		r.review("forget", "--delta", "--stale").prints("forgot delta marker for feature/x (local; feature/x no longer exists)")
		markers(r, "", "")
	})
	local.run(t, "review forget --delta --stale keeps a local marker whose local branch still exists", func(r *repo) {
		reviewed(r, "--local")
		r.git("push", "--quiet", "origin", "--delete", "feature/x")
		r.review("forget", "--delta", "--stale").ok()
		markers(r, "", tip(r))
	})
	local.run(t, "--local --delta reviews only the commits added since the last local review", func(r *repo) {
		reviewed(r, "--local")
		third(r)
		start(r, "--local", "--delta").ok().says("since last review")
		r.equal(r.staged(), "c.txt")
	})
	local.run(t, "--local --delta is bounded by the local marker, not the remote one", func(r *repo) {
		// The remote review ended at c1, and the local one at c2.
		reviewed(r)
		reviewed(r, "--local")
		third(r)
		start(r, "--local", "--delta").ok()
		r.equal(r.staged(), "c.txt")
	})

	local.run(t, "a draft has the files of the review that it is for", func(r *repo) {
		// The remote review ended at c1, and the local one at c2. The local base has c1.
		reviewed(r)
		reviewed(r, "--local")
		third(r)
		r.git("switch", "--quiet", "--detach")
		r.git("branch", "--quiet", "--force", "develop", "feature/x~2")
		for _, c := range [][2]string{
			{"--local", "a.txt\nb.txt\nc.txt"}, {"--local --delta", "c.txt"}, {"--offline", "b.txt\nc.txt"}, {"--offline --delta", "c.txt"},
		} {
			options := strings.Fields(c[0])
			r.review(append(append([]string{"walkthrough", "draft", "--force"}, options...), "feature/x")...).ok()
			r.equal(r.pending(draftsDir+"feature/x.md"), c[1])
			r.review(append(append([]string{"start", "--no-walk"}, options...), "feature/x")...).ok()
			r.equal(r.staged(), c[1])
			r.review("abort").ok()
		}
	})

	// A branch may be called as another one with .local at the end.
	dotted := func(r *repo) {
		r.Helper()
		r.branch("feature/x.local", "develop")
		r.commit("d-add-d", "d.txt", "d\n")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.review("start", "feature/x.local").ok()
		r.closed("feature/x.local")
		r.equal(r.marker("", "feature/x.local"), r.git("rev-parse", "feature/x.local"))
	}
	local.run(t, "a remote review of <x>.local and a local review of <x> use disjoint markers", func(r *repo) {
		dotted(r)
		start(r, "--local").ok()
		markers(r, "", tip(r))
		r.equal(r.marker("", "feature/x.local"), r.git("rev-parse", "feature/x.local"))
	})
	local.run(t, "review forget --delta <x> leaves the remote marker of the branch named <x>.local alone", func(r *repo) {
		dotted(r)
		reviewed(r, "--local")
		r.review("forget", "--delta", "feature/x").ok()
		markers(r, "", "")
		r.equal(r.marker("", "feature/x.local"), r.git("rev-parse", "feature/x.local"))
	})
	local.run(t, "review forget --delta --stale keeps a <x>.local remote marker even when local <x> is gone", func(r *repo) {
		dotted(r)
		r.git("branch", "-D", "feature/x")
		r.review("forget", "--delta", "--stale").ok()
		r.equal(r.marker("", "feature/x.local"), r.git("rev-parse", "feature/x.local"))
	})
}

func TestClean(t *testing.T) {
	cleaned := project("origin", func(r *repo) {
		r.commit("base", "f.txt", "orig\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-rewrite", "f.txt", "c1\n")
		r.commit("c2-append", "f.txt", "c1\nextra\n")
		r.push()
	})
	const review, fixes = "review/feature/x", "review-fixes/feature/x"
	// left runs clean with branches made by hand, and checks which ones stay.
	left := func(name, branches, args, want string) {
		cleaned.run(t, name, func(r *repo) {
			for branch := range strings.FieldsSeq(branches) {
				r.git("branch", branch, "develop")
			}
			r.review(append([]string{"clean"}, strings.Fields(args)...)...).ok()
			r.reviewBranches(strings.Fields(want)...)
			r.on("develop")
		})
	}
	marker := func(r *repo) string { r.Helper(); return r.marker("", "feature/x") }
	undo := func(r *repo) string {
		r.Helper()
		return r.tryGit("config", "--get-regexp", `^branch\.review/feature/x\.review(undo|resume)`).out() +
			r.git("for-each-ref", "refs/review-undo/feature/x/")
	}
	edited := func(name string, fn func(*repo)) {
		cleaned.run(t, name, func(r *repo) {
			r.review("start", "feature/x").ok()
			r.write("f.txt", "edited\n")
			fn(r)
		})
	}
	finished := func(name string, fn func(*repo)) {
		edited(name, func(r *repo) {
			r.review("finish").ok()
			r.on(fixes)
			if undo(r) == "" {
				r.Fatal("expected something to undo the finish")
			}
			fn(r)
		})
	}
	away := func(r *repo) { r.Helper(); r.git("switch", "--quiet", "--discard-changes", "develop") }
	bank := func(r *repo) {
		r.Helper()
		r.review("start", "feature/x", "--step").ok()
		r.write("f.txt", "edited\n")
		r.git("add", "f.txt")
		r.git("update-ref", "refs/review-edits/feature/x/1", r.git("commit-tree", r.git("write-tree"), "-p", "feature/x^", "-m", "legacy banked edit"))
	}

	left("review clean <branch> deletes both review/ and review-fixes/ when both exist", review+" "+fixes, "feature/x", "")
	left("review clean <branch> deletes review-fixes/ even when review/ is absent", fixes, "feature/x", "")
	left("review clean --keep-fixes deletes review/ and keeps review-fixes/", review+" "+fixes, "--keep-fixes feature/x", fixes)
	left("review clean --keep-fixes without branch leaves every review-fixes/", review+" "+fixes+" review/feature/y review-fixes/feature/y",
		"--keep-fixes", fixes+" review-fixes/feature/y")
	left("review clean --fixes-only drops the extracted edits and leaves the session", review+" "+fixes, "--fixes-only feature/x", review)
	left("review clean --fixes-only with no branch takes every fixes branch and no review", review+" "+fixes+" review-fixes/feature/y", "--fixes-only", review)

	cleaned.run(t, "review clean drops orphaned edit refs when no review branches remain", func(r *repo) {
		bank(r)
		away(r)
		r.git("branch", "-D", review)
		r.reviewBranches()
		r.review("clean").ok()
		r.equal(r.git("for-each-ref", "refs/review-edits/feature/x/"), "")
	})
	cleaned.run(t, "review clean drops the prepared ranges that nobody opened in a day", func(r *repo) {
		prepared := func(kind, age string) string {
			r.Helper()
			at := r.at(r.dir)
			at.setenv("GIT_COMMITTER_DATE", age)
			id := at.git("commit-tree", "develop^{tree}", "-m", kind)
			ref := "refs/worktree/review-" + kind + "/pending/" + id
			r.git("update-ref", ref, id)
			return ref
		}
		pending := func(want ...string) {
			r.Helper()
			r.equal(r.git("for-each-ref", "--format=%(refname)", "refs/worktree/"), strings.Join(want, "\n"))
		}
		now := time.Now().Unix()
		hours := func(n int64) string { return strconv.FormatInt(now-n*3600, 10) + " +0000" }
		r.log.stateless = "the ranges depend on the time"
		compared, started := prepared("compare", hours(25)), prepared("start", hours(25))
		recent := prepared("start", hours(23))
		all := []string{compared, started, recent}
		slices.Sort(all)
		r.review("clean", "feature/x").ok()
		pending(all...)
		r.review("clean").ok()
		pending(recent)
	})
	cleaned.run(t, "review clean skips edit banks when review branch is still checked out", func(r *repo) {
		bank(r)
		before := r.snapshot()
		r.review("clean", "feature/x").ok().says("skipping review/feature/x (currently checked out)")
		r.unchanged(before, "branch", "head", "index", "worktree", "refs")
	})
	cleaned.run(t, "named clean preserves the edit bank and undo refs of a descendant review", func(r *repo) {
		r.git("branch", "review/topic/next", "develop")
		for _, ref := range [][2]string{
			{"refs/review-edits/topic/1", "develop"}, {"refs/review-edits/topic/next/1", "feature/x"},
			{"refs/review-undo/topic/head", "develop"}, {"refs/review-undo/topic/next/head", "feature/x"},
		} {
			r.git("update-ref", ref[0], "refs/heads/"+ref[1])
		}
		r.review("clean", "topic").ok()
		r.reviewBranches("review/topic/next")
		tip := r.git("rev-parse", "feature/x")
		r.equal(r.git("for-each-ref", "--format=%(refname) %(objectname)", "refs/review-edits", "refs/review-undo"),
			"refs/review-edits/topic/next/1 "+tip+"\nrefs/review-undo/topic/next/head "+tip)
	})
	finished("review clean removes every reviewundo* key, even for the current branch it skips", func(r *repo) {
		r.git("switch", "--quiet", "--discard-changes", review)
		r.review("clean", "feature/x").ok()
		r.reviewBranches(review)
		r.equal(r.tryGit("config", "--get-regexp", `^branch\.review/feature/x\.reviewundo`).exits(1).out(), "")
	})
	edited("review clean points at the saved review when no review/ or review-fixes/ remain", func(r *repo) {
		r.review("save").ok()
		r.reviewBranches("review-saved/feature/x")
		r.review("clean", "feature/x").ok().says("saved review", "git review continue")
		r.reviewBranches("review-saved/feature/x")
	})
	cleaned.run(t, "review clean still says 'no review branches found' when nothing at all exists", func(r *repo) {
		r.review("clean", "feature/x").ok().says("no review branches found")
	})
	for name, args := range map[string][2]string{
		"review clean rejects the removed --forget option":                {"feature/x --forget", "unknown option --forget"},
		"review clean rejects unknown flags but accepts --keep-fixes":     {"--keep-fix feature/x", "unknown option --keep-fix"},
		"review clean --fixes-only and --keep-fixes together are refused": {"--fixes-only --keep-fixes feature/x", "opposites"},
	} {
		cleaned.run(t, name, func(r *repo) {
			r.git("branch", review, "develop")
			r.git("branch", fixes, "develop")
			before := r.snapshot()
			r.review(append([]string{"clean"}, strings.Fields(args[0])...)...).refuses(args[1])
			r.unchanged(before)
		})
	}
	cleaned.run(t, "review clean --fixes-only says so when there is nothing to drop", func(r *repo) {
		r.git("branch", review, "develop")
		r.review("clean", "--fixes-only", "feature/x").ok().says("no review-fixes/feature/x branch to clean")
		r.reviewBranches(review)
	})

	// ---- the marker of what was reviewed ----

	cleaned.run(t, "review clean keeps a hand-set delta marker when the review branch has no session metadata", func(r *repo) {
		tip := r.git("rev-parse", "origin/feature/x")
		r.git("config", "reviewworkflow.feature/x.reviewed", tip)
		r.git("branch", review, "develop")
		r.review("clean", "feature/x").ok()
		r.reviewBranches()
		r.equal(marker(r), tip)
	})
	cleaned.run(t, "review clean --keep-fixes keeps the delta marker", func(r *repo) {
		tip := r.git("rev-parse", "origin/feature/x")
		r.git("config", "reviewworkflow.feature/x.reviewed", tip)
		r.git("branch", review, "develop")
		r.git("branch", fixes, "develop")
		r.review("clean", "--keep-fixes", "feature/x").ok()
		r.reviewBranches(fixes)
		r.equal(marker(r), tip)
	})
	cleaned.run(t, "review clean rolls back delta marker for an abandoned start", func(r *repo) {
		before := r.git("rev-parse", "origin/feature/x~1")
		r.git("config", "reviewworkflow.feature/x.reviewed", before)
		r.review("start", "feature/x").ok()
		r.equal(marker(r), r.git("rev-parse", "origin/feature/x"))
		away(r)
		r.review("clean", "feature/x").ok()
		r.reviewBranches()
		r.equal(marker(r), before)
	})
	finished("review clean keeps delta marker after a completed finish", func(r *repo) {
		away(r)
		r.review("clean", "feature/x").ok()
		r.reviewBranches()
		r.equal(marker(r), r.git("rev-parse", "origin/feature/x"))
	})
	edited("review clean --fixes-only leaves the delta marker of an incomplete review", func(r *repo) {
		r.git("branch", fixes, "develop")
		away(r)
		r.review("clean", "--fixes-only", "feature/x").ok()
		r.reviewBranches(review)
		r.equal(marker(r), r.git("rev-parse", "origin/feature/x"))
	})

	// ---- what undoes a finish ----

	finished("review clean clears reviewresume with the undo keys", func(r *repo) {
		r.git("config", "branch."+review+".reviewresume", "conflict")
		away(r)
		r.review("clean", "feature/x").ok()
		r.reviewBranches()
		r.equal(undo(r), "")
	})
	finished("review clean --keep-fixes after finish clears pending and keeps staged fixes", func(r *repo) {
		away(r)
		r.review("clean", "--keep-fixes", "feature/x").ok()
		r.reviewBranches(fixes)
		r.equal(undo(r), "")
		r.equal(r.review("list", "--porcelain").clean().rows("finish"), "")
		r.review("clean", "feature/x").ok()
		r.reviewBranches()
	})
	finished("review clean without a name keeps the undo of a finish whose review stays", func(r *repo) {
		r.git("worktree", "add", "--quiet", r.tmp+"/reading", review)
		r.review("clean").ok()
		// The branch with the edits is the current one.
		r.reviewBranches(fixes, review)
		if undo(r) == "" {
			r.Fatal("the finish can no longer be undone")
		}
		r.git("worktree", "remove", "--force", r.tmp+"/reading")
		r.review("finish", "--abort").ok()
		r.on(review)
		r.file("f.txt", "edited\n")
	})
}

func TestForgetDelta(t *testing.T) {
	two := project("origin", func(r *repo) {
		r.commit("base", "f.txt", "base\n")
		r.push()
		for _, branch := range []string{"feature/x", "feature/y"} {
			r.branch(branch, "develop")
			r.commit(branch, "f.txt", branch+"\n")
			r.push()
		}
	})
	const x, y = "feature/x", "feature/y"
	mark := func(r *repo, branches ...string) {
		r.Helper()
		for _, branch := range branches {
			r.git("config", "reviewworkflow."+branch+".reviewed", r.git("rev-parse", "origin/"+branch))
		}
	}
	// marks are the markers that there are.
	marks := func(r *repo) string {
		r.Helper()
		return r.tryGit("config", "--name-only", "--get-regexp", `^reviewworkflow(local)?\..*\.reviewed$`).out()
	}
	remote, local := func(branch string) string { return "reviewworkflow." + branch + ".reviewed" },
		func(branch string) string { return "reviewworkflowlocal." + branch + ".reviewed" }
	forget := func(r *repo, args string) *result {
		r.Helper()
		return r.review(append([]string{"forget"}, strings.Fields(args)...)...)
	}
	refused := func(name, args, message string) {
		two.run(t, name, func(r *repo) {
			mark(r, x)
			before := r.snapshot()
			forget(r, args).refuses(message)
			r.unchanged(before)
		})
	}
	const none = "no stale delta markers (every branch still exists)"

	two.run(t, "review forget --delta <branch> forgets only that marker", func(r *repo) {
		mark(r, x, y)
		forget(r, "--delta feature/x").prints("forgot delta marker for feature/x")
		r.equal(marks(r), remote(y))
	})
	two.run(t, "review forget --delta <branch> forgets both the remote and the local marker", func(r *repo) {
		mark(r, x)
		r.git("config", local(x), r.git("rev-parse", x))
		forget(r, "--delta feature/x").prints("forgot delta marker for feature/x\nforgot delta marker for feature/x (local)")
		r.equal(marks(r), "")
	})
	for name, args := range map[string]string{
		"review forget --delta <branch> handles a branch name containing a dot": "--delta release-1.2",
		"review forget --delta --all forgets a dotted-name marker too":          "--delta --all",
	} {
		two.run(t, name, func(r *repo) {
			r.git("config", remote("release-1.2"), "deadbeef")
			forget(r, args).prints("forgot delta marker for release-1.2")
			r.equal(marks(r), "")
		})
	}
	two.run(t, "review forget --delta <branch> with no marker is a no-op note and exits 0", func(r *repo) {
		before := r.snapshot()
		forget(r, "--delta feature/x").ok().says("no delta marker")
		r.unchanged(before)
	})
	two.run(t, "review forget --delta --all forgets every marker", func(r *repo) {
		mark(r, x, y)
		forget(r, "--delta --all").prints("forgot delta marker for feature/x\nforgot delta marker for feature/y")
		r.equal(marks(r), "")
	})
	two.run(t, "review forget --delta --all leaves reviewworkflow.base untouched", func(r *repo) {
		mark(r, x)
		forget(r, "--delta --all").ok()
		r.equal(r.git("config", "--get-regexp", `^reviewworkflow`), "reviewworkflow.base develop")
	})
	two.run(t, "review forget --delta --all with no markers reports nothing to forget", func(r *repo) {
		forget(r, "--delta --all").ok().says("no delta markers")
	})

	// ---- --stale ----

	two.run(t, "review forget --delta --stale forgets markers whose origin branch is gone, keeps live ones", func(r *repo) {
		mark(r, x, y)
		tracking := r.git("for-each-ref", "refs/remotes/")
		r.at(r.tmp+"/origin.git").git("update-ref", "-d", "refs/heads/"+y)
		forget(r, "--delta --stale").prints("forgot delta marker for feature/y (origin/feature/y no longer exists)")
		r.equal(marks(r), remote(x))
		r.equal(r.git("for-each-ref", "refs/remotes/"), tracking)
	})
	two.run(t, "review forget --delta --stale --dry-run lists stale markers but removes nothing", func(r *repo) {
		mark(r, x, y)
		r.git("push", "--quiet", "origin", "--delete", y)
		before := r.snapshot()
		forget(r, "--delta --stale --dry-run").ok().says("would", y).omits(x)
		r.unchanged(before)
	})
	two.run(t, "review forget --delta --stale with no orphans removes nothing", func(r *repo) {
		mark(r, x, y)
		forget(r, "--delta --stale").prints(none)
		r.equal(marks(r), remote(x)+"\n"+remote(y))
	})
	two.run(t, "review forget --delta --stale checks branches outside the tracking refspec", func(r *repo) {
		narrow := r.at(r.tmp + "/narrow")
		r.git("clone", "--quiet", "--single-branch", "--branch", "develop", r.tmp+"/origin.git", narrow.dir)
		narrow.git("config", "reviewworkflow.base", "develop")
		narrow.review("start", "--no-walk", x).ok()
		narrow.review("finish").ok()
		narrow.review("clean", "--keep-fixes", x).ok()
		tip := r.git("rev-parse", x)
		r.equal(narrow.marker("", x), tip)
		before := narrow.git("for-each-ref", "refs/remotes/")
		r.lacks(before, x)
		forget(narrow, "--delta --stale").prints(none)
		r.equal(narrow.marker("", x), tip)
		r.equal(narrow.git("for-each-ref", "--format=%(objectname)", "refs/review-delta/"), tip)
		r.equal(narrow.git("for-each-ref", "refs/remotes/"), before)
	})
	two.run(t, "review forget --delta --stale checks the upstream of a renamed tracking branch", func(r *repo) {
		origin := r.at(r.tmp + "/origin.git")
		r.git("config", "--replace-all", "remote.origin.fetch", "+refs/heads/feature/x:refs/remotes/origin/alias")
		r.git("fetch", "--quiet", "origin")
		r.review("start", "--no-walk", "alias").ok()
		r.review("finish").ok()
		r.review("clean", "--keep-fixes", "alias").ok()
		tip, tracking := r.git("rev-parse", x), r.git("for-each-ref", "refs/remotes/")
		r.equal(r.marker("", "alias"), tip)
		forget(r, "--delta --stale").prints(none)
		r.equal(r.marker("", "alias"), tip)
		// A branch that is called alias there is another one.
		origin.git("update-ref", "refs/heads/alias", tip)
		origin.git("update-ref", "-d", "refs/heads/"+x)
		forget(r, "--delta --stale").prints("forgot delta marker for alias (origin/feature/x no longer exists)")
		r.equal(marks(r), "")
		r.equal(r.git("for-each-ref", "refs/review-delta/"), "")
		r.equal(r.git("for-each-ref", "refs/remotes/"), tracking)
	})
	two.run(t, "review forget --delta --stale aborts on a failed remote query and removes nothing", func(r *repo) {
		mark(r, x)
		r.git("remote", "remove", "origin")
		before := r.snapshot()
		forget(r, "--delta --stale").refuses("error: could not list branches on origin")
		r.unchanged(before)
	})
	two.run(t, "review forget --delta --stale forgets a stale local marker without fetching", func(r *repo) {
		r.git("config", local("gone"), "deadbeef")
		r.git("remote", "remove", "origin")
		forget(r, "--delta --stale").prints("forgot delta marker for gone (local; gone no longer exists)")
		r.equal(marks(r), "")
	})
	two.run(t, "review forget --delta --stale keeps a live local marker, still without fetching", func(r *repo) {
		r.git("config", local(x), r.git("rev-parse", x))
		r.git("remote", "remove", "origin")
		before := r.snapshot()
		forget(r, "--delta --stale").prints(none)
		r.unchanged(before)
	})

	// ---- how it is asked ----

	refused("review forget --delta <branch> --dry-run is rejected", "--delta feature/x --dry-run", "--dry-run only applies to --stale")
	refused("review forget --delta --all --dry-run is rejected", "--delta --all --dry-run", "--dry-run only applies to --stale")
	refused("review forget --delta with no target prints usage and exits 1", "--delta", "usage: git review forget")
	refused("review forget --delta rejects combining a branch with --all", "--delta feature/x --all", "only one of")
	refused("review forget --delta rejects combining --all with --stale", "--delta --all --stale", "only one of")
	refused("review forget --delta rejects combining a branch with --stale", "--delta feature/x --stale", "only one of")
	refused("review forget --delta rejects an unknown option", "--delta --bogus", "unknown option --bogus")
	refused("review forget with no mode prints usage and exits 1", "feature/x", "usage: git review forget")
	refused("review forget rejects combining two modes: delta and saved", "--delta --saved feature/x", "only one of --delta, --saved and --draft")
	refused("review forget rejects combining two modes: draft and delta", "--draft --delta feature/x", "only one of --delta, --saved and --draft")
	refused("review forget still rejects a second positional after --", "--delta -- feature/x feature/y", "unexpected argument feature/y")
	two.run(t, "review forget --delta --h prints usage and exits 0", func(r *repo) {
		forget(r, "--delta --h").clean().says("usage: git review forget")
	})
	for name, args := range map[string]string{
		"review forget takes -- to end option parsing":                "--delta -- feature/x",
		"review forget takes one mode flag twice without complaining": "--delta --delta feature/x",
	} {
		two.run(t, name, func(r *repo) {
			mark(r, x)
			forget(r, args).prints("forgot delta marker for feature/x")
			r.equal(marks(r), "")
		})
	}
	two.run(t, "review forget takes -- in every mode", func(r *repo) {
		mark(r, x)
		before := r.snapshot()
		r.equal(forget(r, "--saved -- feature/x").ok().all(), "no saved review for feature/x\n")
		r.equal(forget(r, "--draft -- feature/x").ok().all(), "no walkthrough draft for feature/x\n")
		r.unchanged(before)
	})
}
