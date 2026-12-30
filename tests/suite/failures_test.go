package suite

import (
	"os"
	"strings"
	"testing"
)

// failures_test.go: what is left when Git fails in the middle of a command. The
// person has to be able to go on, and with everything they wrote.

// TestLocks is about files that another process has locked: an editor that writes
// the configuration, or a gc that packs the refs.
func TestLocks(t *testing.T) {
	const config, packed = ".git/config.lock", ".git/packed-refs.lock"
	// locked runs a command that has to fail because of the lock, and releases it.
	locked := func(r *commented, lock string, args ...string) *result {
		r.Helper()
		r.write(lock, "")
		res := r.review(args...).exits(1)
		r.contains(res.stderr, lock[len(".git/"):len(lock)-len(".lock")])
		r.remove(lock)
		return res
	}

	for name, args := range sorted(map[string][]string{
		"start":        {"start", "--offline", "--no-walk", "feature/comments"},
		"start --step": {"start", "--offline", "--step", "feature/comments"},
		"start --base": {"start", "--offline", "--no-walk", "--base", "main", "feature/comments"},
		"compare":      {"compare", "--no-walk", "main", "feature/comments"},
	}) {
		comments(t, name+" opens nothing while the configuration is locked", func(r *commented) {
			before := r.snapshot()
			res := locked(r, config, args...)
			r.contains(res.stderr, "error: could not write the settings of "+reviewBranch)
			r.equal(res.stdout, "")
			r.sameState(before)
			r.review(args...).ok()
			r.on(reviewBranch)
			r.review("abort").ok()
			r.on("main")
		})
	}

	for _, mode := range []string{"whole", "step", "walk"} {
		comments(t, "continue goes back if the configuration is locked after the checkout, "+mode, func(r *commented) {
			r.start(mode)
			r.add("local", "Keep this note.")
			r.write(r.tmp+"/note", r.notes())
			r.appendTo("sample.txt", "review edit\n")
			r.write("new file.txt", "of the reviewer\n")
			r.review("save").ok()
			before := r.snapshot()
			// The comments are already moved when the hook runs.
			r.script(postCheckout, "#!/bin/sh\n: >"+config+"\n")
			res := r.review("continue", "feature/comments").exits(1)
			r.contains(res.stderr, "error: could not write the settings of "+reviewBranch)
			r.lacks(res.stderr, "stopped after checkout")
			r.equal(res.stdout, "")
			r.unchanged(before, "branch", "head", "refs", "index", "worktree")
			r.remove(config)
			r.remove(postCheckout)
			r.review("continue", "feature/comments").ok()
			r.on(reviewBranch)
			r.reviewBranches(reviewBranch)
			r.intact()
			r.file("new file.txt", "of the reviewer\n")
			r.review("finish").ok()
			r.sameEdit()
		})
	}

	comments(t, "finish --abort asks to be repeated while the configuration is locked", func(r *commented) {
		r.edited()
		r.review("finish").ok()
		res := locked(r, config, "finish", "--abort")
		r.contains(res.stderr, "run git review finish --abort again")
		r.equal(res.stdout, "")
		r.on(reviewBranch)
		r.intact()
		r.review("finish", "--abort").ok()
		r.intact()
		r.unset(sessionBranch + "reviewundohead")
		r.review("finish").ok()
		r.sameEdit()
	})

	comments(t, "a review whose branch could not be deleted by abort is left to clean", func(r *commented) {
		r.noted()
		r.git("config", "core.packedRefsTimeout", "0")
		res := locked(r, packed, "abort")
		r.contains(res.stderr, "run git review clean feature/comments")
		r.equal(res.stdout, "")
		r.on("main")
		r.reviewBranches(reviewBranch)
		r.review("clean", "feature/comments").ok()
		r.reviewBranches()
		r.start("whole")
		r.lacks(r.review("comments", "status", "--porcelain").ok().stdout, "\tlocal\tpresent\t")
	})

	comments(t, "clean can be repeated after a branch that could not be deleted", func(r *commented) {
		r.edited()
		r.review("finish").ok()
		r.git("commit", "--quiet", "-am", "apply review")
		r.git("switch", "--quiet", "main")
		r.git("config", "core.packedRefsTimeout", "0")
		locked(r, packed, "clean", "feature/comments")
		r.reviewBranches("review-fixes/feature/comments", reviewBranch)
		r.review("clean", "feature/comments").ok()
		r.reviewBranches()
	})

	comments(t, "save keeps the note with the edits when the review could not be deleted", func(r *commented) {
		r.edited()
		r.git("config", "core.packedRefsTimeout", "0")
		res := locked(r, packed, "save")
		r.contains(res.stderr, "error: feature/comments was saved as "+savedBranch+", but "+reviewBranch+
			" could not be deleted; run git review clean feature/comments before resuming it\n")
		r.lacks(res.stderr, "the original review was kept")
		r.equal(res.stdout, "")
		r.on("main")
		r.reviewBranches(savedBranch, reviewBranch)
		r.review("clean", "feature/comments").ok()
		r.review("continue", "feature/comments").ok()
		r.intact()
		r.reviewBranches(reviewBranch)
	})

	comments(t, "a saved review that could not be deleted is still whole", func(r *commented) {
		r.edited()
		r.review("save").ok()
		r.git("config", "core.packedRefsTimeout", "0")
		locked(r, packed, "forget", "--saved", "feature/comments")
		r.reviewBranches(savedBranch)
		r.review("continue", "feature/comments").ok()
		r.intact()
	})
}

// Every verb that writes, with a failure in each of its git processes in turn.
// Where it ends is up to the command, but the way out that it names has to work.
func TestFailures(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("the locks are tested there, and these are too many processes")
	}
	sweep := func(name string, prepare func(*commented), args []string, check func(*commented)) {
		everyGit(t, name, failure, prepare, args, func(r *commented, res *result) {
			if res.status != 0 && !strings.Contains(res.stderr, "error: ") && !strings.Contains(res.stderr, "fatal: ") {
				res.report("expected to read what failed")
			}
			res.omits("error: \n")
			check(r)
		})
	}
	nothing := func(*commented) {}
	noted, edited := (*commented).noted, (*commented).edited

	for name, args := range sorted(map[string][]string{
		"start":        {"start", "--offline", "--no-walk", "feature/comments"},
		"start --step": {"start", "--offline", "--step", "feature/comments"},
		"compare":      {"compare", "--no-walk", "main", "feature/comments"},
	}) {
		sweep(name+" opens a review that can be aborted, or none", nothing, args, func(r *commented) {
			if strings.HasPrefix(r.git("symbolic-ref", "--short", "HEAD"), "review/") {
				r.review("abort").ok()
			}
			r.on("main")
			r.equal(r.git("status", "--porcelain"), "")
			r.reviewBranches()
			r.review(args...).ok()
		})
	}

	sweep("save keeps the edits and the note in one of the two", edited, []string{"save"}, func(r *commented) {
		if r.onReview() {
			r.intact()
			if r.hasBranch(savedBranch) {
				r.review("forget", "--saved", "feature/comments").ok()
			}
			r.review("save").ok()
		}
		r.on("main")
		if r.hasBranch(reviewBranch) {
			r.review("clean", "feature/comments").ok()
		}
		r.review("continue", "feature/comments").ok()
		r.intact()
	})

	sweep("continue keeps the saved review until the other is open", func(r *commented) {
		edited(r)
		r.review("save").ok()
	}, []string{"continue", "feature/comments"}, func(r *commented) {
		if r.hasBranch(savedBranch) {
			r.on("main")
			r.equal(r.git("status", "--porcelain"), "")
			r.reviewBranches(savedBranch)
			r.review("continue", "feature/comments").ok()
		}
		r.on(reviewBranch)
		r.intact()
	})

	reopen := func(r *commented) {
		r.Helper()
		if !r.onReview() || r.tryGit("config", sessionBranch+"reviewundohead").status == 0 {
			r.review("finish", "--abort").ok()
		}
		r.on(reviewBranch)
		r.intact()
		r.review("finish").ok()
		r.sameEdit()
	}
	sweep("finish can be undone with the edits intact", edited, []string{"finish"}, reopen)
	sweep("finish --abort returns to the review on retry", func(r *commented) {
		edited(r)
		r.review("finish").ok()
	}, []string{"finish", "--abort"}, reopen)

	sweep("abort leaves the review, or one that can be cleaned", noted, []string{"abort"}, func(r *commented) {
		if r.onReview() {
			r.sameNotes()
			r.review("abort").ok()
		}
		r.on("main")
		if r.hasBranch(reviewBranch) {
			r.review("clean", "feature/comments").ok()
		}
		r.reviewBranches()
		r.start("whole")
	})

	sweep("clean can be repeated", func(r *commented) {
		edited(r)
		r.review("finish").ok()
		r.git("commit", "--quiet", "-am", "apply review")
		r.git("switch", "--quiet", "main")
	}, []string{"clean", "feature/comments"}, func(r *commented) {
		r.review("clean", "feature/comments").ok()
		r.reviewBranches()
	})

	sweep("forget --saved can be repeated", func(r *commented) {
		edited(r)
		r.review("save").ok()
	}, []string{"forget", "--saved", "feature/comments"}, func(r *commented) {
		if r.hasBranch(savedBranch) {
			r.review("forget", "--saved", "feature/comments").ok()
		}
		r.reviewBranches()
		r.start("whole")
	})

	sweep("comments add writes the whole note or nothing", edited,
		[]string{"comments", "add", "--document", "local", "--text", "Second note."}, func(r *commented) {
			before := r.read(r.tmp + "/note")
			if r.notes() == before {
				r.add("local", "Second note.")
			}
			r.startsWithText(r.notes(), before)
			r.equal(strings.Count(r.notes(), "Second note."), 1)
			r.sameEdit()
		})
}
