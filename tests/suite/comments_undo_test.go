package suite

import (
	"strings"
	"testing"
)

// What a finish leaves of both documents, what undoing it brings back, and what
// happens when someone else touches the destination.

const notRetained = "code was extracted but comments results could not be retained"

// staged is the Shared document of the index.
func (r *commented) stagedShared() string {
	r.Helper()
	return r.tryGit("show", ":.review/comments.md").ok().stdout
}

func TestCommentsFinish(t *testing.T) {
	const fixes = "review-fixes/feature/comments"

	commentsIn(t, "comments finish delivers only Shared without creating a correction commit", func(r *commented) {
		r.add("local", "Private only.")
		r.add("shared", "Shared question.")
		r.refresh()
		shared := r.read(r.shared)
		r.review("finish").ok()
		r.on(fixes)
		r.equal(r.git("rev-parse", "HEAD"), r.tip)
		r.file(".review/comments.md", shared)
		r.equal(r.stagedShared(), shared)
		r.equal(r.git("status", "--porcelain", "--untracked-files=all"), "A  .review/comments.md")
		r.refresh()
		r.endsWith(r.local, "\nPrivate only.\n")
		r.file(r.shared, shared)
	})

	commentsIn(t, "comments finish private only preserves a result without creating a shared file", func(r *commented) {
		r.add("local", "Private only.")
		r.review("finish").ok()
		r.absent(".review/comments.md")
		r.refresh()
		r.endsWith(r.local, "\nPrivate only.\n")
		r.absent(r.shared)
	})

	commentsIn(t, "comments finish undo keeps prose and removes its staged delivery from review code", func(r *commented) {
		r.add("shared", "Shared question.")
		r.refresh()
		shared := r.read(r.shared)
		r.review("finish").ok()
		r.file(".review/comments.md", shared)
		r.review("finish", "--abort").ok()
		r.on("review/feature/comments")
		r.absent(".review/comments.md")
		r.equal(r.refresh().rows("comments-delivery", 3), "prepared")
		r.file(r.shared, shared)
		r.git("diff", "--exit-code")
	})

	commentsIn(t, "comments pending delivery preserves destination and retry never extracts code twice", func(r *commented) {
		r.add("shared", "Prepared question.")
		r.refresh()
		context, shared := r.context, r.read(r.shared)
		r.write(".review/comments.md", "Separate destination change.\n")
		r.contains(r.review("finish").exits(1).stderr, notPrepared)
		r.on(fixes)
		r.file(".review/comments.md", "Separate destination change.\n")
		head := r.git("rev-parse", "HEAD")
		res := r.comments("prepare", "--context", context, "--check", "--porcelain").clean()
		r.equal(res.rows("comments-delivery-file", 3), "baseline\nprepared\ndestination")
		r.equal(res.rows("comments-delivery", 2, 3), context+"\tpending")
		r.write(".review/comments.md", shared)
		r.appendTo("sample.txt", "Later code edit.\n")
		r.review("finish", "--resume").ok()
		r.equal(r.git("rev-parse", "HEAD"), head)
		r.file(".review/comments.md", shared)
		r.contains(r.review("finish", "--abort").exits(1).stderr, "has changes since the finish")
		r.endsWith("sample.txt", "\nLater code edit.\n")
	})

	commentsIn(t, "comments finish undo from another branch keeps prose and respects the existing code undo flow", func(r *commented) {
		r.add("shared", "Keep this Shared question.")
		r.refresh()
		shared := r.read(r.shared)
		r.review("finish").ok()
		r.git("switch", "--quiet", "main")
		r.review("finish", "--abort").ok()
		r.on("review/feature/comments")
		r.absent(".review/comments.md")
		r.refresh()
		r.file(r.shared, shared)
		r.git("diff", "--exit-code")
	})

	commentsIn(t, "comments finish stages only its Shared delivery and undo restores the original index", func(r *commented) {
		index := r.git("ls-files", "--stage")
		r.add("local", "Private sentinel")
		r.add("shared", "Public question")
		r.refresh()
		shared := r.read(r.shared)
		r.review("finish").ok()
		r.equal(r.staged(), ".review/comments.md")
		r.equal(r.stagedShared(), shared)
		r.equal(r.git("rev-parse", "HEAD"), r.tip)
		r.review("finish", "--abort").ok()
		r.absent(".review/comments.md")
		r.equal(r.git("ls-files", "--stage"), index)
	})

	for _, mode := range []string{"whole", "walk", "step"} {
		comments(t, "comments "+mode+" onto-source delivers Shared to the actual source output", func(r *commented) {
			r.start(mode)
			tip := r.git("config", sessionBranch+"reviewtip")
			r.add("local", "Private onto-source observation.")
			r.add("shared", "Shared onto-source observation.")
			r.refresh()
			shared := r.read(r.shared)
			r.appendTo("sample.txt", "reviewer correction\n")
			r.review("finish", "--onto-source").ok()
			r.on("feature/comments")
			r.equal(r.git("rev-parse", "HEAD"), tip)
			r.equal(r.staged(), ".review/comments.md\nsample.txt")
			r.file(".review/comments.md", shared)
			r.equal(r.stagedShared(), shared)
			r.refresh()
			r.endsWith(r.local, "\nPrivate onto-source observation.\n")
		})
	}

	commentsIn(t, "comments onto-source advanced branch guard preserves prepared documents and does not deliver", func(r *commented) {
		r.add("shared", "Keep this prepared observation.")
		r.refresh()
		shared := r.read(r.shared)
		advanced := r.git("commit-tree", r.tree(r.tip), "-p", r.tip, "-m", "Author advances the source")
		r.git("update-ref", "refs/heads/feature/comments", advanced, r.tip)
		r.contains(r.review("finish", "--onto-source").exits(1).stderr, "local feature/comments is not at the reviewed tip")
		r.equal(r.git("rev-parse", "feature/comments"), advanced)
		r.on("review/feature/comments")
		r.absent(".review/comments.md")
		r.file(r.shared, shared)
	})

	commentsIn(t, "comments finish failed result publication exposes the complete preparation and retries without replay", func(r *commented) {
		r.add("local", "Recover this private observation.")
		r.add("shared", "Recover this shared observation.")
		r.refresh()
		preparation, prepared, local, shared := r.local, r.shared, r.read(r.local), r.read(r.shared)
		r.inject("mv", "*/current", "fail")
		r.contains(r.review("finish").exits(1).stderr, notRetained)
		r.injected()
		r.on(fixes)
		r.equal(r.git("rev-parse", "HEAD"), r.tip)
		r.file(".review/comments.md", shared)
		r.refresh()
		r.equal(r.local+"\n"+r.shared, preparation+"\n"+prepared)
		r.file(r.local, local)
		r.file(r.shared, shared)
		r.comments("prepare", "--context", r.context).clean()
		r.equal(r.git("rev-parse", "HEAD"), r.tip)
		r.refresh()
		if r.local == preparation {
			r.Fatal("expected the retained result")
		}
		r.file(r.local, local)
		r.file(r.shared, shared)
	})

	comments(t, "comments unchanged manual Shared source is not rewritten when only Local changes", func(r *commented) {
		const source = "# Existing manual comments\n\nKeep this original prose without metadata.\n"
		r.commitShared("feature/comments", source)
		tip := r.git("rev-parse", "feature/comments")
		r.start("whole")
		r.add("local", "Only private prose changes.")
		r.refresh()
		r.file(r.shared, source)
		r.review("finish").ok()
		r.equal(r.git("rev-parse", "HEAD"), tip)
		r.file(".review/comments.md", source)
		r.equal(r.git("status", "--porcelain", "--untracked-files=all"), "")
		r.equal(r.refresh().rows("comments-delivery", 3), "unchanged")
		r.file(r.shared, source)
	})

	comments(t, "comments inherited Shared is only a destination baseline and is not chosen as this PR seed", func(r *commented) {
		const inherited = "# Comments inherited from the integration base\n\nNot observations about this PR.\n"
		r.commitShared("main", inherited)
		r.git("switch", "--quiet", "feature/comments")
		r.git("merge", "--quiet", "--no-edit", "main")
		tip := r.git("rev-parse", "HEAD")
		r.git("switch", "--quiet", "main")
		r.start("whole")
		r.add("local", "Private observation about this PR.")
		r.refresh()
		r.absent(r.shared)
		r.review("finish").ok()
		r.equal(r.git("rev-parse", "HEAD"), tip)
		r.file(".review/comments.md", inherited)
		r.equal(r.git("status", "--porcelain", "--untracked-files=all"), "")
		r.refresh()
		r.equal(r.shared, r.work+"/.review/comments.md")
		r.file(r.shared, inherited)
		r.review("finish", "--abort").ok()
		r.file(".review/comments.md", inherited)
	})
}

// commitShared puts a Shared document in a branch and returns to main.
func (r *commented) commitShared(branch, body string) {
	r.Helper()
	r.git("switch", "--quiet", branch)
	r.write(".review/comments.md", body)
	r.git("add", ".review/comments.md")
	r.git("commit", "--quiet", "--allow-empty", "-m", "Shared of "+branch)
	if branch == "feature/comments" {
		r.tip = r.git("rev-parse", "HEAD")
	}
	r.git("switch", "--quiet", "main")
}

func TestCommentsFinishUndo(t *testing.T) {
	finished := func(name string, fn func(r *commented, preparation string)) {
		commentsIn(t, "comments "+name, func(r *commented) {
			r.add("local", "Current private prose.")
			r.add("shared", "Current Shared prose.")
			r.refresh()
			preparation := r.local
			r.review("finish").ok()
			r.refresh()
			fn(r, preparation)
		})
	}

	finished("finish undo respects a manually deleted retained Local instead of resurrecting it", func(r *commented, _ string) {
		shared := r.read(r.shared)
		r.remove(r.local)
		r.review("finish", "--abort").ok()
		r.refresh()
		r.absent(r.local)
		r.file(r.shared, shared)
		r.absent(".review/comments.md")
	})

	finished("forced finish undo respects manually deleted repository Shared instead of resurrecting it", func(r *commented, _ string) {
		local := r.read(r.local)
		r.remove(r.shared)
		r.review("finish", "--abort", "--force").ok()
		r.refresh()
		r.absent(r.shared)
		r.file(r.local, local)
		r.absent(".review/comments.md")
	})

	finished("finish undo keeps a deliberately empty retained Local as present", func(r *commented, _ string) {
		r.write(r.local, "")
		r.review("finish", "--abort").ok()
		res := r.refresh()
		r.file(r.local, "")
		r.contains("\n"+res.rows("comments-count", 2, 3)+"\n", "\n"+r.local+"\t0\n")
	})

	finished("finish undo preserves both versions if the original preparation was edited after closure", func(r *commented, preparation string) {
		r.write(preparation, "\nEdited in an older still open editor.\n")
		before := r.snapshot()
		r.review("finish", "--abort").fails(1, "error: comments preparation changed after finish; preserve both versions before undoing it")
		r.unchanged(before)
	})

	finished("forced finish undo discards later code but preserves current retained prose", func(r *commented, _ string) {
		r.appendTo(r.local, "\nRetained private edit after closure.\n")
		r.appendTo(".review/comments.md", "\nWorking tree Shared edit after closure.\n")
		local, shared := r.read(r.local), r.read(".review/comments.md")
		r.appendTo("sample.txt", "later code to discard\n")
		r.review("finish", "--abort", "--force").ok()
		r.on("review/feature/comments")
		r.equal(r.git("diff", "--name-only"), "")
		r.refresh()
		r.file(r.local, local)
		r.file(r.shared, shared)
		r.absent(".review/comments.md")
	})
}

func TestCommentsFinishUndoCancel(t *testing.T) {
	for _, c := range []struct{ name, mode, previous string }{
		{"whole finish undo and cancel discard the new pair", "whole", ""},
		{"walk finish undo and cancel discard the new pair", "walk", ""},
		{"step finish undo and cancel discard the new pair", "step", ""},
		{"onto source finish undo and cancel discard the new pair", "onto", ""},
		{"finish undo and cancel restore the previous nonempty result", "whole", "present"},
		{"finish undo and cancel restore the previous empty result", "whole", "empty"},
		{"finish undo and cancel restore the previous absent documents", "whole", "absent"},
	} {
		comments(t, "comments "+c.name, func(r *commented) {
			previous := func() { r.Helper(); r.absent(r.pointer()) }
			if c.previous != "" {
				previous = r.writeBaseline(c.previous)
			}
			finish, mode := []string{"finish"}, c.mode
			if mode == "onto" {
				finish, mode = []string{"finish", "--onto-source"}, "whole"
			}
			r.start(mode)
			r.add("local", "New private observation.")
			r.add("shared", "New Shared observation.")
			r.refresh()
			preparation, prepared, shared := r.local, r.shared, r.read(r.shared)
			index := r.git("diff", "--cached", "--binary")
			r.review(finish...).ok()
			r.equal(r.staged(), ".review/comments.md")
			r.equal(r.stagedShared(), shared)
			r.refresh()
			// Edits to the retained result also return to the preparation on Undo.
			r.appendTo(r.local, "\nWritten after Finish.\n")
			local := r.read(r.local)
			r.review("finish", "--abort").ok()
			r.on("review/feature/comments")
			r.absent(".review/comments.md")
			r.equal(r.git("ls-files", "--", ".review/comments.md"), "")
			r.equal(r.git("diff", "--cached", "--binary"), index)
			r.refresh()
			r.equal(r.local+"\n"+r.shared, preparation+"\n"+prepared)
			r.file(preparation, local)
			r.file(prepared, shared)
			previous()

			r.review("abort").ok()
			r.on("main")
			r.equal(r.git("status", "--porcelain", "--untracked-files=all"), "")
			r.absent(preparation)
			r.absent(prepared)
			r.equal(r.git("for-each-ref", "refs/heads/review/", "refs/heads/review-fixes/", "refs/review-undo/"), "")
			previous()
		})
	}

	// These start with a result that an earlier review left.
	replacing := func(name string, fn func(r *commented, previous func())) {
		comments(t, "comments "+name, func(r *commented) {
			previous := r.writeBaseline("present")
			r.start("whole")
			r.add("local", "New private observation.")
			r.add("shared", "New Shared observation.")
			r.refresh()
			fn(r, previous)
		})
	}
	undoAndCancel := func(r *commented, previous func()) {
		r.Helper()
		r.review("finish", "--abort").ok()
		r.on("review/feature/comments")
		r.absent(".review/comments.md")
		r.equal(r.git("ls-files", "--", ".review/comments.md"), "")
		previous()
		r.review("abort").ok()
		r.on("main")
		previous()
	}

	replacing("repeated finish and undo keep the original discard boundary", func(r *commented, previous func()) {
		for range 2 {
			r.review("finish").ok()
			r.review("finish", "--abort").ok()
			r.refresh()
			r.endsWith(r.local, "\nNew private observation.\n")
			r.endsWith(r.shared, "\nNew Shared observation.\n")
			previous()
		}
		r.review("abort").ok()
		previous()
	})

	replacing("delivery retry and undo restore the previous result before cancel", func(r *commented, previous func()) {
		r.inject("mktemp", r.work+"/.review/comments.md.candidate.*", "fail")
		r.contains(r.review("finish").exits(1).stderr, notPrepared)
		r.injected()
		r.review("finish", "--resume").ok()
		r.equal(r.staged(), ".review/comments.md")
		undoAndCancel(r, previous)
	})

	replacing("publication retry and undo restore the previous result before cancel", func(r *commented, previous func()) {
		r.inject("mv", "*/current", "fail")
		r.contains(r.review("finish").exits(1).stderr, notRetained)
		r.injected()
		r.comments("prepare", "--context", r.context).ok()
		undoAndCancel(r, previous)
	})

	replacing("undo pointer failure preserves the staged delivery and can be retried", func(r *commented, previous func()) {
		r.review("finish").ok()
		generation, index, shared := r.read(r.pointer()), r.git("ls-files", "--stage"), r.read(".review/comments.md")
		r.inject("mv", "*/current", "fail")
		r.review("finish", "--abort").failsWith(1, "injected operation failure")
		r.injected()
		r.on("review-fixes/feature/comments")
		r.equal(r.git("ls-files", "--stage"), index)
		r.file(r.pointer(), generation)
		r.file(".review/comments.md", shared)
		undoAndCancel(r, previous)
	})

	replacing("undo refuses a missing previous generation before changing code or prose", func(r *commented, _ func()) {
		r.review("finish").ok()
		r.remove(r.result + "/manifest")
		before := r.snapshot()
		r.review("finish", "--abort").fails(1, "error: comments finish result baseline is invalid; preserve the result before undoing it")
		r.unchanged(before)
	})
}

func TestCommentsDelivery(t *testing.T) {
	const concurrent = "Concurrent destination prose.\n"

	for state, name := range map[string]string{
		"changed":   "preserves a concurrently changed destination",
		"created":   "preserves a concurrently created destination",
		"deleted":   "preserves a concurrently deleted destination",
		"empty":     "distinguishes a concurrently emptied destination from absence",
		"directory": "rejects a directory destination without touching its child",
		"symlink":   "rejects a symlink destination without touching its target",
		"equal":     "recognizes destination already equal to prepared as successful",
	} {
		comments(t, "comments delivery "+name, func(r *commented) {
			const destination = ".review/comments.md"
			if state != "created" && state != "symlink" {
				r.commitShared("feature/comments", "Original Shared source.\n")
			}
			r.start("whole")
			r.add("local", "Private observation.")
			r.add("shared", "Prepared Shared observation.")
			r.refresh()
			local, shared := r.read(r.local), r.read(r.shared)
			// Meet after code extraction and before the output branch switch. The
			// .review path is unchanged between both trees, so Git carries the
			// concurrent prose rather than incorporating it into extracted code.
			r.stopGit("review-fixes/feature/comments")
			finishing := r.beginDirect("finish")
			r.arrived()
			switch state {
			case "changed", "created":
				r.write(destination, concurrent)
			case "deleted":
				r.remove(destination)
			case "empty":
				r.write(destination, "")
			case "directory":
				r.remove(destination)
				r.write(destination+"/sentinel", "child sentinel\n")
			case "symlink":
				r.write(r.tmp+"/outside", "outside sentinel\n")
				r.mkdir(".review")
				r.symlink(r.tmp+"/outside", destination)
			case "equal":
				r.write(destination, shared)
			}
			r.resume()
			res := finishing.wait()
			staged, delivery := "", "pending"
			if state == "equal" {
				res.ok()
				staged, delivery = destination, "delivered"
			} else {
				r.contains(res.exits(1).stderr, notPrepared)
			}
			r.on("review-fixes/feature/comments")
			r.equal(r.git("rev-parse", "HEAD"), r.tip)
			r.equal(r.staged(), staged)
			switch state {
			case "changed", "created":
				r.file(destination, concurrent)
			case "deleted":
				r.absent(destination)
			case "empty":
				r.file(destination, "")
			case "directory":
				r.file(destination+"/sentinel", "child sentinel\n")
			case "symlink":
				r.contains(inventory(r.work+"/.review"), "outside")
				r.file(r.tmp+"/outside", "outside sentinel\n")
			case "equal":
				r.file(destination, shared)
			}
			r.equal(r.refresh().rows("comments-delivery", 3), delivery)
			r.file(r.local, local)
			r.file(r.shared, shared)
		})
	}

	for operation, name := range map[string]string{
		"mktemp": "temporary creation failure records a recoverable pending finish and retries",
		"cp":     "copy failure keeps both prose documents and retries only Shared",
		"mv":     "rename failure preserves the complete candidate and retries only Shared",
	} {
		commentsIn(t, "comments delivery "+name, func(r *commented) {
			r.add("local", "Recover private prose.")
			r.add("shared", "Recover Shared prose.")
			r.refresh()
			local, shared := r.read(r.local), r.read(r.shared)
			r.appendTo("sample.txt", "code correction\n")
			target := r.work + "/.review/comments.md"
			if operation != "mv" {
				target += ".candidate.*"
			}
			r.inject(operation, target, "fail")
			res := r.review("finish").exits(1)
			r.contains(res.stderr, "injected operation failure")
			r.contains(res.stderr, notPrepared)
			r.injected()
			r.on("review-fixes/feature/comments")
			r.equal(r.git("rev-parse", "HEAD"), r.tip)
			r.equal(r.git("config", sessionBranch+"reviewundoouthead"), r.tip)
			r.equal(r.staged(), "sample.txt")
			r.absent(".review/comments.md")
			r.equal(r.refresh().rows("comments-delivery", 3), "pending")
			r.file(r.local, local)
			r.file(r.shared, shared)
			candidate := ""
			if r.has(".review") {
				candidate = r.names(".review")
			}
			switch operation {
			case "mktemp":
				r.equal(candidate, "")
			case "cp":
				r.contains(candidate, "comments.md.candidate.")
			case "mv":
				r.file(".review/"+candidate, shared)
			}
			code := r.git("ls-files", "--stage", "--", "sample.txt", "other file.txt")
			r.comments("prepare", "--context", r.context).clean()
			r.equal(r.git("rev-parse", "HEAD"), r.tip)
			r.equal(r.git("ls-files", "--stage", "--", "sample.txt", "other file.txt"), code)
			r.equal(r.staged(), ".review/comments.md\nsample.txt")
			r.file(".review/comments.md", shared)
			r.equal(r.refresh().rows("comments-delivery", 3), "delivered")
			r.file(r.local, local)
		})
	}

	conflicted := func(name string, fn func(*commented)) {
		commentsIn(t, "comments pending prepare "+name, func(r *commented) {
			r.add("shared", "Pending Shared observation.")
			r.refresh()
			r.write(".review/comments.md", concurrent)
			r.contains(r.review("finish").exits(1).stderr, notPrepared)
			fn(r)
		})
	}
	conflicted("refuses another branch before touching either prose", func(r *commented) {
		r.git("switch", "--quiet", "--discard-changes", "main")
		before := r.snapshot()
		r.comments("prepare", "--context", r.context).fails(1, "error: Shared delivery belongs to another branch or destination")
		r.unchanged(before)
	})
	conflicted("revalidates source custody even when a retained generation exists", func(r *commented) {
		r.git("config", sessionBranch+"reviewcommentsowner", r.tmp+"/foreign")
		before := r.snapshot()
		r.comments("prepare", "--context", r.context, "--check", "--porcelain").fails(1, foreignGitdir)
		r.unchanged(before)
	})

	// The delivery is pending because writing the destination failed.
	pending := func(name string, fn func(*commented)) {
		commentsIn(t, "comments prepare "+name, func(r *commented) {
			r.add("shared", "Pending public question")
			r.inject("mv", r.work+"/.review/comments.md", "fail")
			r.contains(r.review("finish").exits(1).stderr, "injected operation failure")
			r.refresh()
			fn(r)
		})
	}
	pending("stages Shared while preserving unrelated staged and unstaged edits", func(r *commented) {
		r.appendTo("sample.txt", "later code\n")
		r.git("add", "sample.txt")
		index := r.git("ls-files", "--stage", "--", "sample.txt")
		r.appendTo("other file.txt", "later unstaged code\n")
		r.comments("prepare", "--context", r.context).clean()
		r.equal(r.staged(), ".review/comments.md\nsample.txt")
		r.equal(r.git("ls-files", "--stage", "--", "sample.txt"), index)
		r.file("other file.txt", "another file\nlater unstaged code\n")
	})
	pending("preserves a concurrently staged Shared document and remains retryable", func(r *commented) {
		r.write(".review/comments.md", "Concurrent index edit after Finish\n")
		r.git("add", ".review/comments.md")
		index := r.git("ls-files", "--stage")
		r.remove(".review/comments.md")
		r.contains(r.comments("prepare", "--context", r.context).exits(1).stderr, "Shared index entry changed")
		r.equal(r.git("ls-files", "--stage"), index)
		r.git("reset", "--quiet", "--", ".review/comments.md")
		r.comments("prepare", "--context", r.context).ok()
		r.equal(r.staged(), ".review/comments.md")
	})

	commentsIn(t, "comments Shared index lock failure keeps prose pending and retries only its staging", func(r *commented) {
		r.add("shared", "Recoverable staged delivery")
		r.refresh()
		shared := r.read(r.shared)
		r.inject("mv", r.work+"/.review/comments.md", "barrier")
		finishing := r.begin("finish")
		r.arrived()
		lock := r.git("rev-parse", "--git-path", "index.lock")
		r.write(lock, "Another Git writer\n")
		r.resume()
		r.contains(finishing.wait().exits(1).stderr, "could not stage Shared comments; the Git index is locked")
		r.file(lock, "Another Git writer\n")
		r.file(".review/comments.md", shared)
		r.equal(r.staged(), "")
		r.remove(lock)
		r.comments("prepare", "--context", r.context).clean()
		r.equal(r.staged(), ".review/comments.md")
		r.equal(r.stagedShared(), shared)
	})

	commentsIn(t, "comments delivered Shared uses repository prose and prepare does not restage manual edits", func(r *commented) {
		r.add("shared", "First delivery")
		r.review("finish").ok()
		r.refresh()
		r.equal(r.shared, r.work+"/.review/comments.md")
		staged := r.stagedShared()
		r.appendTo(r.shared, "\nExplicitly reconciled prose.\n")
		r.comments("prepare", "--context", r.context).clean()
		r.equal(r.stagedShared(), staged)
		r.file(r.shared, staged+"\nExplicitly reconciled prose.\n")
		before := r.snapshot()
		r.comments("prepare", "--context", r.context).ok()
		r.unchanged(before)
	})
}

func TestCommentsSaveContinue(t *testing.T) {
	for _, mode := range []string{"whole", "walk", "step"} {
		for state, article := range sorted(map[string]string{"absent": "an", "empty": "an", "present": "a"}) {
			comments(t, "comments "+mode+" save continue abort respects "+article+" "+state+" baseline pair", func(r *commented) {
				intact := r.writeBaseline(state)
				r.start(mode)
				r.add("local", "New private preparation.")
				r.add("shared", "New shared preparation.")
				r.refresh()
				preparation, prepared, local, shared := r.local, r.shared, r.read(r.local), r.read(r.shared)
				r.appendTo("sample.txt", "reviewer code change\n")
				before := r.snapshot()
				r.review("save").ok()
				r.on("main")
				r.absent(".review/comments.md")
				r.file(preparation, local)
				r.file(prepared, shared)
				intact()
				r.review("continue", "feature/comments").ok()
				r.refresh()
				r.equal(r.local+"\n"+r.shared, preparation+"\n"+prepared)
				r.file(r.local, local)
				r.file(r.shared, shared)
				r.absent(".review/comments.md")
				r.unchanged(before, "index", "staged", "unstaged", "worktree")
				r.review("abort").ok()
				r.absent(preparation)
				r.absent(prepared)
				intact()
				r.absent(".review/comments.md")
			})
		}
	}
}

func TestCommentsSourceReconcile(t *testing.T) {
	// An earlier pass started from this source and left a retained Shared; then
	// the author pushed another one.
	const original, updated, retained = "Original source.\n", "New source questions.\n", "Retained questions.\n"
	continuing := func(name, retained, source string, fn func(*commented)) {
		comments(t, "comments "+name, func(r *commented) {
			r.commitShared("feature/comments", original)
			r.writeContext(contextOne)
			r.writeResult()
			r.writeDocuments(map[string]string{"shared": retained})
			r.write(r.result+"/source-baseline.md", original)
			r.commitShared("feature/comments", source)
			r.start("whole")
			r.comments("init", "--document", "local").ok()
			r.refresh()
			r.file(r.shared, source)
			fn(r)
		})
	}
	nothing := func(*commented) {}
	continuing("source unchanged takes branch Shared instead of a private retained copy", retained, original, nothing)
	continuing("source equal to retained Shared continues that exact content", "Both versions.\n", "Both versions.\n", nothing)
	continuing("unchanged retained Shared adopts an updated source", original, updated, nothing)

	continuing("separately changed source remains authoritative over retained Shared", retained, updated, func(r *commented) {
		r.equal(r.refresh().rows("comments-diagnostic", 3), "")
		r.file(".review/comments.md", updated)
		r.review("finish").ok()
		r.file(".review/comments.md", updated)
	})

	continuing("branch Shared stays authoritative through finish undo and another finish", retained, updated, func(r *commented) {
		r.review("finish").ok()
		r.review("finish", "--abort").ok()
		r.refresh()
		r.file(r.shared, updated)
		const resolved = "Deliberate resolution of both versions.\n"
		r.write(r.shared, resolved)
		res := r.refresh()
		r.lacks(res.rows("comments-diagnostic", 3), "source-conflict")
		r.equal(res.rows("comments-delivery", 3), "prepared")
		r.file(r.shared, resolved)
		r.review("finish").ok()
		r.file(".review/comments.md", resolved)
	})

	comments(t, "comments absent source keeps Local without resurrecting retained Shared", func(r *commented) {
		r.writeBaseline("present")
		r.start("whole")
		r.equal(r.refresh().rows("comments-diagnostic"), "")
		r.file(r.local, "Previous local prose.\n")
		r.absent(r.shared)
	})

	comments(t, "comments unchanged empty retained Shared adopts the authors deletion as absence", func(r *commented) {
		r.commitShared("feature/comments", "")
		r.writeContext(contextOne)
		r.writeResult()
		r.writeDocuments(map[string]string{"local": "Local sentinel.\n", "shared": ""})
		r.write(r.result+"/source-baseline.md", "")
		r.git("switch", "--quiet", "feature/comments")
		r.git("rm", "--quiet", ".review/comments.md")
		r.git("commit", "--quiet", "-m", "author deletes source")
		r.git("switch", "--quiet", "main")
		r.start("whole")
		r.equal(r.refresh().rows("comments-diagnostic"), "")
		r.absent(r.shared)
		r.file(r.local, "Local sentinel.\n")
	})

	comments(t, "comments new branch Shared takes precedence over empty retained Shared", func(r *commented) {
		r.writeContext(contextOne)
		r.writeResult()
		r.writeDocuments(map[string]string{"local": "Local sentinel.\n", "shared": ""})
		r.commitShared("feature/comments", "New author source.\n")
		r.start("whole")
		res := r.refresh()
		r.file(r.shared, "New author source.\n")
		r.file(r.local, "Local sentinel.\n")
		r.file(".review/comments.md", "New author source.\n")
		r.equal(res.rows("comments-diagnostic"), "")
		r.contains("\n"+res.rows("comments-count", 2, 3)+"\n", "\n"+r.shared+"\t0\n")
	})
}

func TestCommentsAuditRegressions(t *testing.T) {
	// The checkout of the review has CRLF, and Git sees no change in it.
	withCRLF := func(name string, fn func(*commented)) {
		comments(t, "comments "+name, func(r *commented) {
			r.git("config", "core.autocrlf", "true")
			r.start("whole")
			r.git("diff", "--quiet")
			r.file("sample.txt", "first\r\nchanged\r\nthird\r\n")
			fn(r)
		})
	}
	at := func(line string) []string {
		return []string{"--path", "sample.txt", "--side", "head", "--start-line", line, "--end-line", line}
	}

	withCRLF("clean CRLF checkout keeps reproducible locations and validates ranges", func(r *commented) {
		r.add("local", "Clean selection", at("2")...)
		r.refresh()
		r.equal(lines(r.read(r.local), "unversioned "), "")
		before := r.snapshot()
		r.comments(append([]string{"add", "--document", "local", "--text", "Invalid selection"}, at("99")...)...).
			fails(1, "error: comment line range exceeds the captured blob")
		r.unchanged(before)
	})

	withCRLF("CRLF conversion does not conceal real edits or execute custom filters", func(r *commented) {
		r.appendTo("sample.txt", "extra\r\n")
		r.add("local", "Actual edit", at("4")...)
		r.refresh()
		r.equal(lines(r.read(r.local), "unversioned "), "unversioned 1")
		r.write(".gitattributes", "sample.txt filter=audit\n")
		r.git("config", "filter.audit.clean", "touch filter-was-run; cat")
		r.comments(append([]string{"add", "--document", "shared", "--text", "Filtered file"}, at("4")...)...).ok()
		r.absent("filter-was-run")
		r.refresh()
		r.equal(lines(r.read(r.shared), "unversioned "), "unversioned 1")
	})

	commentsIn(t, "comments text attributes recognize CRLF independently of autocrlf", func(r *commented) {
		r.write(".gitattributes", "sample.txt text eol=crlf\n")
		r.write("sample.txt", "first\r\nchanged\r\nthird\r\n")
		r.add("local", "Attribute conversion", at("2")...)
		r.refresh()
		r.equal(lines(r.read(r.local), "unversioned "), "")
	})

	comments(t, "comments ambiguous candidates expose distinct readable review descriptions without bodies", func(r *commented) {
		r.log.stateless = "the two contexts are of the same second, and then their order is random"
		for _, pass := range []string{"1", "2"} {
			r.start("whole")
			r.add("shared", "Private body "+pass, "--new-context")
			r.review("finish").ok()
			r.git("add", ".review/comments.md")
			r.git("commit", "--quiet", "-m", "Feedback "+pass, "--", ".review/comments.md")
			r.git("switch", "--quiet", "main")
			r.review("clean", "feature/comments").ok()
		}
		r.start("whole")
		before := r.snapshot()
		res := r.comments("status", "--porcelain").clean()
		r.equal(res.rows("comments-candidate", 3), "feature/comments\nfeature/comments")
		descriptions := strings.Split(res.rows("comments-candidate", 4), "\n")
		if descriptions[0] == "" || descriptions[1] == "" || descriptions[0] == descriptions[1] {
			res.report("expected two different descriptions")
		}
		r.lacks(res.stdout, "Private body")
		r.unchanged(before)
	})
}
