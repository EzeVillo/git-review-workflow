package suite

import (
	"os"
	"strings"
	"testing"
)

// Delivering Shared with a finish, and undoing it.

// pointer is the file that names the current result of the context.
func (r *commented) pointer() string {
	r.Helper()
	return r.git("rev-parse", "--absolute-git-dir") + "/review-comments/results/" + r.context + "/current"
}

const notPrepared = "code was extracted but Shared comments could not be prepared"

func TestCommentsPrepare(t *testing.T) {
	// The delivery is pending because someone wrote the destination.
	pending := func(name string, fn func(*commented)) {
		commentsIn(t, "comments prepare "+name, func(r *commented) {
			r.add("local", "Private observation.")
			r.add("shared", "Prepared Shared observation.")
			r.write(".review/comments.md", "Concurrent destination prose.\n")
			r.contains(r.review("finish").exits(1).stderr, notPrepared)
			r.refresh()
			fn(r)
		})
	}
	baseline := func(r *commented) string { return strings.TrimSuffix(r.shared, "shared.md") + "source-baseline.md" }

	pending("check returns exact role presence revisions and pending state as a read only query", func(r *commented) {
		before := r.snapshot()
		r.comments("prepare", "--context", r.context, "--check", "--porcelain").prints(
			"comments-delivery\t" + r.context + "\tpending\tShared comments delivery.\n" +
				"comments-delivery-file\t" + baseline(r) + "\tbaseline\tabsent\tabsent\n" +
				"comments-delivery-file\t" + r.shared + "\tprepared\tpresent\t" + r.blob(r.shared) + "\n" +
				"comments-delivery-file\t" + r.work + "/.review/comments.md\tdestination\tpresent\t" + r.blob(".review/comments.md"))
		res := r.comments("prepare", "--context", r.context, "--check").clean()
		r.contains(res.stdout, "Concurrent destination prose.")
		r.contains(res.stdout, "Prepared Shared observation.")
		r.unchanged(before)
	})

	pending("check read failure returns one without a partial usable role stream", func(r *commented) {
		r.inject("cat", r.shared, "fail")
		res := r.comments("prepare", "--context", r.context, "--check", "--porcelain").failsWith(1, "error: could not read "+r.shared)
		if !strings.HasSuffix(res.err(), "error: could not read "+r.shared) {
			res.report("expected the error at the end")
		}
		r.injected()
	})

	pending("check rejects an unsafe private baseline instead of reporting it absent", func(r *commented) {
		r.mkdir(baseline(r))
		before := r.snapshot()
		r.comments("prepare", "--context", r.context, "--check", "--porcelain").fails(1, "error: unsafe comments path: "+baseline(r))
		r.unchanged(before)
	})

	pending("refuses porcelain without check and offers no force overwrite option", func(r *commented) {
		before := r.snapshot()
		r.comments("prepare", "--context", r.context, "--porcelain").fails(1, "error: prepare requires --context; --porcelain requires --check")
		r.comments("prepare", "--context", r.context, "--force").fails(1, "error: unexpected comments argument: --force")
		r.unchanged(before)
	})

	pending("rejects a stale prepared revision before changing destination or closure metadata", func(r *commented) {
		revision := r.blob(r.shared)
		r.appendTo(r.shared, "\nNew prepared prose.\n")
		before := r.snapshot()
		r.comments("prepare", "--context", r.context, "--expect-document", revision).fails(4, "error: comments document is stale")
		r.unchanged(before)
	})

	comments(t, "comments prepare never converts a comparison result into a versioned Shared delivery", func(r *commented) {
		r.start("compare")
		r.add("local", "Local comparison result.")
		r.refresh()
		// A legacy Shared result must remain ineligible for delivery as well.
		r.write(r.shared, "## 1. Legacy Shared\n\nOld comparison result.\n")
		r.comments("save").ok()
		r.refresh()
		before := r.snapshot()
		r.comments("prepare", "--context", r.context).fails(2, "error: there is no pending Shared delivery for this context")
		r.absent(".review/comments.md")
		r.unchanged(before)
	})
}

func TestCommentsFinishDelivery(t *testing.T) {
	staged := func(r *commented) string { r.Helper(); return r.git("diff", "--cached", "--name-only") }
	// delivered is the Shared document that a checkout has in its index.
	delivered := func(r *repo) string { r.Helper(); return r.tryGit("show", ":.review/comments.md").ok().stdout }

	for _, mode := range []string{"whole", "walk", "step"} {
		for _, code := range []bool{false, true} {
			name := " finish delivers Shared with no code correction commit"
			if code {
				name = " finish stages Shared together with code corrections"
			}
			comments(t, "comments "+mode+name, func(r *commented) {
				r.start(mode)
				tip := r.git("config", "branch.review/feature/comments.reviewtip")
				r.add("local", "Private observation stays private.")
				r.add("shared", "Shared question goes to the output.")
				r.refresh()
				local, shared := r.read(r.local), r.read(r.shared)
				if code {
					r.appendTo("sample.txt", "reviewer correction\n")
				}
				r.review("finish").ok()
				r.equal(r.git("symbolic-ref", "--short", "HEAD"), "review-fixes/feature/comments")
				r.equal(r.git("rev-parse", "HEAD"), tip)
				r.file(".review/comments.md", shared)
				r.equal(delivered(r.repo), shared)
				if code {
					r.equal(staged(r), ".review/comments.md\nsample.txt")
					r.file("sample.txt", "first\nchanged\nthird\nreviewer correction\n")
				} else {
					r.equal(staged(r), ".review/comments.md")
				}
				r.refresh()
				r.file(r.local, local)
				r.file(r.shared, shared)
				r.review("clean", "--keep-fixes", "feature/comments").ok()
				r.refresh()
				r.file(r.local, local)
				r.file(r.shared, shared)
			})
		}
	}

	commentsIn(t, "in-place Undo keeps Shared published when a worktree claims the review during checkout", func(r *commented) {
		const review, source = "review/feature/comments", "feature/comments"
		sourceBefore := r.git("rev-parse", r.tip+"^")
		r.git("update-ref", "refs/heads/"+source, sourceBefore, r.tip)
		r.add("local", "Keep the published Local notes.")
		r.add("shared", "Keep the staged Shared notes.")
		r.refresh()
		shared, pointer := r.shared, r.pointer()
		r.appendTo("sample.txt", "correction\n")
		r.review("finish", "--update-source").ok()
		index, status, published := r.git("write-tree"), r.git("status", "--porcelain"), r.read(pointer)
		document := r.read(".review/comments.md")
		r.absent(shared)
		stillFinished := func() {
			r.Helper()
			r.equal(r.git("write-tree"), index)
			r.file(".review/comments.md", document)
			r.file(pointer, published)
		}

		r.git("worktree", "add", "-q", "--detach", r.tmp+"/other", "main")
		path := r.getenv("PATH")
		r.setenv("OTHER", r.tmp+"/other")
		r.wrapGit(`if [ "$*" = 'switch -q --discard-changes --no-overwrite-ignore review/feature/comments' ]; then
	"$REAL_GIT" -C "$OTHER" switch -q review/feature/comments
fi
exec "$REAL_GIT" "$@"
`)
		res := r.direct("finish", "--abort").exits(1)
		if !strings.Contains(res.stderr, "'review/feature/comments' is already used by worktree") &&
			!strings.Contains(res.stderr, "'review/feature/comments' is already checked out") {
			res.report("expected the error of git")
		}
		r.setenv("PATH", path)
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), source)
		r.equal(r.git("rev-parse", "HEAD"), r.tip)
		r.equal(r.git("status", "--porcelain"), status)
		stillFinished()
		r.absent(shared)

		r.contains(r.review("finish", "--abort").exits(1).stderr, "review/feature/comments is checked out in another worktree")
		stillFinished()

		r.at(r.tmp+"/other").git("switch", "-q", "--detach")
		r.script(".git/hooks/post-checkout", "#!/bin/sh\nprintf 'checkout hook refused\\n' >&2\nexit 1\n")
		r.equal(r.review("finish", "--abort").exits(1).err(), "checkout hook refused")
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), review)
		r.file(pointer, published)
		r.absent(shared)
		r.git("show-ref", "--verify", "--quiet", "refs/review-undo/feature/comments/worktree")

		r.remove(".git/hooks/post-checkout")
		r.review("finish", "--abort").ok()
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), review)
		r.equal(r.git("rev-parse", source), sourceBefore)
		r.file("sample.txt", "first\nchanged\nthird\ncorrection\n")
		r.absent(".review/comments.md")
		r.absent(pointer)
		r.file(shared, document)
	})

	comments(t, "isolated finish from a subdirectory delivers changes to existing Shared", func(r *commented) {
		r.git("switch", "-q", "feature/comments")
		r.write(".review/comments.md", "# Review comments\n\nExisting author notes.\n")
		r.write("nested/file.txt", "nested file\n")
		r.git("add", ".review/comments.md", "nested/file.txt")
		r.git("commit", "-qm", "add existing Shared and a nested file")
		r.git("switch", "-q", "main")
		r.start("whole")
		r.add("shared", "New shared observation.")
		r.refresh()
		prepared, expected := r.shared, r.read(r.shared)
		r.appendTo("sample.txt", "code correction\n")
		index := r.git("write-tree")
		nested, finished := r.at("nested"), r.at(r.tmp+"/finished")
		output := nested.review("finish", "--workspace", "../../finished").ok().out()
		r.equal(output, finished.git("rev-parse", "--show-toplevel"))
		r.equal(delivered(finished.repo), expected)
		r.equal(finished.git("show", ":sample.txt"), "first\nchanged\nthird\ncode correction")
		r.equal(staged(finished), ".review/comments.md\nsample.txt")
		r.equal(r.git("write-tree"), index)
		r.absent(prepared)
		nested.review("finish", "--abort").ok()
		r.file(prepared, expected)
		r.equal(delivered(finished.repo), expected)
	})

	commentsIn(t, "managed isolated finish closes and undo reopens without touching either checkout", func(r *commented) {
		r.add("local", "Keep this private.")
		r.add("shared", "Include in the output.")
		r.refresh()
		prepared, shared, local, pointer := r.shared, r.read(r.shared), r.read(r.local), r.pointer()
		r.appendTo("sample.txt", "reviewer correction\n")
		index, head := r.git("write-tree"), r.git("rev-parse", "HEAD")
		output := r.at(r.tmp + "/output")
		const closed = "branch.review/feature/comments.reviewworkspacefinish"
		path := r.review("finish", "--workspace", output.dir).ok().out()
		r.equal(path, output.git("rev-parse", "--show-toplevel"))
		r.equal(r.git("config", closed), path)
		r.equal(r.git("write-tree"), index)
		r.equal(r.git("rev-parse", "HEAD"), head)
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), "review/feature/comments")
		r.equal(delivered(output.repo), shared)
		result := strings.TrimSuffix(pointer, "current") + strings.TrimSpace(r.read(pointer))
		r.file(result+"/local.md", local)
		r.absent(result + "/shared.md")
		r.absent(prepared)
		r.equal(r.git("rev-parse", "refs/review-undo/feature/comments/shared"), output.git("rev-parse", ":.review/comments.md"))

		r.review("clean", "feature/comments").ok()
		r.git("show-ref", "--verify", "--quiet", "refs/review-undo/feature/comments/shared")
		r.absent(output.dir + "/.git/review-comments")
		r.absent(".review/comments.md")
		r.equal(r.review("status", "--porcelain").ok().rows("finish-workspace", 2), path)
		r.equal(r.review("save").exits(1).err(), "error: the review is closed; run git review finish --abort to reopen it")
		if res := r.comments("add", "--document", "shared", "--text", "Cannot add to a closed review."); res.status == 0 {
			res.report("expected a failure")
		}
		r.absent(prepared)

		output.appendTo("sample.txt", "outstanding output edit\n")
		r.appendTo("sample.txt", "independent origin edit\n")
		r.review("finish", "--abort").ok()
		r.equal(r.tryGit("config", closed).out(), "")
		r.tryGit("show-ref", "--verify", "--quiet", "refs/review-undo/feature/comments/shared").exits(1)
		r.absent(pointer)
		r.equal(r.git("write-tree"), index)
		r.equal(r.git("rev-parse", "HEAD"), head)
		r.contains(output.read("sample.txt"), "\noutstanding output edit\n")
		r.contains(r.read("sample.txt"), "\nindependent origin edit\n")
		r.file(prepared, shared)
		r.add("shared", "Review reopened.")
		r.contains(r.read(prepared), "\nReview reopened.\n")
	})

	undoSource := func(r *commented, headLock bool) {
		r.setenv("XDG_STATE_HOME", r.tmp+"/state")
		review := r.at(r.review("start", "--isolated", "--offline", "--no-walk", "feature/comments").ok().rows("review-checkout", 2))
		oldTip := r.git("rev-parse", r.tip+"^")
		r.git("update-ref", "refs/heads/feature/comments", oldTip, r.tip)
		prepared := review.add("shared", "Original delivery.").out()
		expected := r.read(prepared)
		finished := r.at(review.review("finish", "--update-source").ok().out())
		r.absent(prepared)
		index := finished.git("write-tree")
		storage, _, _ := strings.Cut(prepared, "/sessions/")
		contexts := r.names(storage + "/results")
		pointer := storage + "/results/" + contexts + "/current"
		result := r.read(pointer)
		stillFinished := func() {
			r.Helper()
			r.equal(r.git("rev-parse", "feature/comments"), r.tip)
			r.equal(finished.git("symbolic-ref", "--short", "HEAD"), "feature/comments")
			r.file(pointer, result)
		}
		const closed = "branch.review/feature/comments.reviewworkspacefinish"

		r.write(prepared, "Changes from an old editor.\n")
		r.equal(review.review("finish", "--abort").exits(1).err(),
			"error: comments preparation changed after finish; preserve both versions before undoing it")
		stillFinished()
		r.equal(finished.git("write-tree"), index)
		r.equal(r.git("config", closed), finished.dir)
		r.file(prepared, "Changes from an old editor.\n")
		r.remove(prepared)
		if headLock {
			// A competing HEAD lock must leave both refs at the finished state,
			// along with the retained result. Removing it allows a safe retry.
			lock := finished.git("rev-parse", "--absolute-git-dir") + "/HEAD.lock"
			r.write(lock, "")
			res := review.review("finish", "--abort").exits(1)
			_, rest, _ := strings.Cut(res.stderr, "Unable to create")
			r.contains(rest, "/HEAD.lock")
			stillFinished()
			r.file(prepared, expected)
			r.remove(lock)
		}
		review.review("finish", "--abort").ok()
		r.equal(r.git("rev-parse", "feature/comments"), oldTip)
		finished.tryGit("symbolic-ref", "--quiet", "HEAD").exits(1)
		r.equal(finished.git("rev-parse", "HEAD"), r.tip)
		r.equal(finished.git("write-tree"), index)
		r.equal(r.tryGit("config", closed).out(), "")
		r.absent(pointer)
		r.file(prepared, expected)
	}

	comments(t, "managed Undo validates Shared before changing the source checkout and can retry", func(r *commented) {
		undoSource(r, true)
	})

	comments(t, "managed Undo preserves the source checkout on conflicting Shared with reftable", func(r *commented) {
		help := r.tryGit("refs", "migrate", "-h")
		if !strings.Contains(help.stdout+help.stderr, "--ref-format") {
			r.Skip("Git cannot migrate to reftable")
		}
		r.git("refs", "migrate", "--ref-format=reftable")
		undoSource(r, false)
	})

	comments(t, "workspace Finish delivers Shared with the line endings that the repository asks for", func(r *commented) {
		r.git("switch", "--quiet", "feature/comments")
		r.write(".gitattributes", "*.md text eol=crlf\n")
		r.git("add", ".gitattributes")
		r.git("commit", "--quiet", "-m", "attributes")
		r.git("switch", "--quiet", "main")
		r.start("whole")
		r.add("shared", "Delivered with CRLF.")
		r.refresh()
		body := r.read(r.shared)
		output := r.repo.at(r.tmp + "/output")
		r.review("finish", "--workspace", output.dir).ok()
		r.equal(delivered(output), body)
		output.file(".review/comments.md", crlf(body))
		r.equal(output.git("status", "--porcelain"), "A  .review/comments.md")
		r.equal(r.refresh().rows("comments-delivery", 3), "delivered")
	})

	comments(t, "managed Finish delivers Shared outside the source sparse cone", func(r *commented) {
		help := r.tryGit("sparse-checkout", "set", "-h")
		if !strings.Contains(help.stdout+help.stderr, "sparse-index") {
			r.Skip("requires git sparse-checkout with a sparse index")
		}
		r.setenv("XDG_STATE_HOME", r.tmp+"/state")
		r.git("switch", "-q", "feature/comments")
		r.write("src/selected.txt", "selected\n")
		r.write("outside/omitted.txt", "omitted\n")
		r.git("add", "src", "outside")
		r.git("commit", "-qm", "add sparse paths")
		tip := r.git("rev-parse", "HEAD")
		r.git("switch", "-q", "main")
		r.git("sparse-checkout", "set", "--cone", "--sparse-index", "src")
		before := r.git("write-tree")
		review := r.at(r.review("start", "--isolated", "--offline", "--no-walk", "feature/comments").ok().rows("review-checkout", 2))
		review.write("src/selected.txt", "correction\n")
		prepared := review.add("shared", "Deliver outside the sparse cone.").out()
		shared := r.read(prepared)
		r.script(".git/hooks/post-index-change", `#!/bin/sh
case "$PWD" in
	*/finishes/finish.*/source.*/checkout) printf 'ran during materialization\n' >post-index-hook.tmp ;;
esac
`)
		for _, source := range []string{"existing", "missing"} {
			if source == "missing" {
				r.git("branch", "-D", "feature/comments")
			}
			finished := r.at(review.review("finish", "--onto-source").ok().out())
			r.equal(finished.git("symbolic-ref", "--short", "HEAD"), "feature/comments")
			r.equal(finished.git("rev-parse", "HEAD"), tip)
			r.equal(finished.git("show", ":src/selected.txt"), "correction")
			r.equal(delivered(finished.repo), shared)
			finished.file(".review/comments.md", shared)
			r.equal(finished.git("ls-files", "-t", "--", "outside/omitted.txt"), "S outside/omitted.txt")
			finished.absent("outside/omitted.txt")
			finished.absent("post-index-hook.tmp")
			r.absent(prepared)
			review.review("finish", "--abort").ok()
			finished.tryGit("symbolic-ref", "--quiet", "HEAD").exits(1)
			r.file(prepared, shared)
		}
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), "main")
		r.equal(r.git("write-tree"), before)
	})

	commentsIn(t, "isolated Finish can resume after publishing and releasing Shared", func(r *commented) {
		r.add("shared", "Keep the verified delivery.")
		r.refresh()
		prepared, pointer, output := r.shared, r.pointer(), r.at(r.tmp+"/output")
		path := r.getenv("PATH")
		r.wrapGit(`if [ "${1:-}" = config ] && [ "${2:-}" = branch.review/feature/comments.reviewworkspacefinish ]; then
	echo 'test: failed to mark the review closed' >&2
	exit 1
fi
exec "$REAL_GIT" "$@"
`)
		r.contains(r.direct("finish", "--workspace", output.dir).exits(1).stderr, "test: failed to mark the review closed")
		r.setenv("PATH", path)
		r.absent(prepared)
		if r.git("config", "branch.review/feature/comments.reviewworkspacepending") == "" {
			r.Fatal("expected a pending close")
		}
		result := r.read(pointer)
		r.equal(r.review("finish", "--resume").ok().out(), output.git("rev-parse", "--show-toplevel"))
		r.file(pointer, result)
		r.absent(prepared)
		r.contains(delivered(output.repo), "\nKeep the verified delivery.\n")
	})

	commentsIn(t, "managed isolated finish preserves an empty Shared document", func(r *commented) {
		r.comments("init", "--document", "shared").ok()
		r.refresh()
		r.write(r.shared, "")
		output := r.at(r.tmp + "/output")
		r.review("finish", "--workspace", output.dir).ok()
		output.file(".review/comments.md", "")
		r.equal(staged(output), ".review/comments.md")
		r.absent(r.shared)
		r.review("finish", "--abort").ok()
		r.file(r.shared, "")
	})

	commentsIn(t, "comments newly chosen empty Shared is delivered as an existing zero byte file", func(r *commented) {
		r.comments("init", "--document", "shared").ok()
		r.refresh()
		r.write(r.shared, "")
		r.review("finish").ok()
		r.file(".review/comments.md", "")
		r.equal(staged(r), ".review/comments.md")
		r.refresh()
		r.file(r.shared, "")
	})

	commentsIn(t, "comments successive passes continue the portable Shared while preserving old references and Local", func(r *commented) {
		r.add("local", "First private observation.")
		r.add("shared", "First Shared observation.")
		r.refresh()
		context, local, shared := r.context, r.read(r.local), r.read(r.shared)
		r.review("finish").ok()
		r.git("switch", "--quiet", "feature/comments")
		r.git("add", ".review/comments.md")
		r.git("commit", "--quiet", "-m", "author includes portable Shared")
		tip := r.git("rev-parse", "HEAD")
		r.review("clean", "feature/comments").ok()
		r.git("switch", "--quiet", "main")
		r.start("whole")
		r.refresh()
		r.equal(r.context, context)
		r.file(r.shared, shared)
		r.file(r.local, local)
		r.add("shared", "Second Shared observation.")
		r.startsWith(r.shared, shared)
		shared = r.read(r.shared)
		r.review("finish").ok()
		r.equal(r.git("rev-parse", "HEAD"), tip)
		r.equal(staged(r), ".review/comments.md")
		r.file(".review/comments.md", shared)
		r.refresh()
		r.file(r.local, local)
	})

	commentsIn(t, "workspace Finish refuses a Shared document that the review also edited by hand", func(r *commented) {
		r.add("shared", "Prepared question.")
		r.refresh()
		shared := r.read(r.shared)
		r.write(".review/comments.md", "written by hand\n")
		output := r.tmp + "/output"
		r.contains(r.review("finish", "--workspace", output).exits(1).stderr, "changed .review/comments.md by hand")
		r.absent(output)
		r.file(".review/comments.md", "written by hand\n")
		r.file(r.shared, shared)
		if err := os.Remove(r.path(".review/comments.md")); err != nil {
			r.Fatal(err)
		}
		r.review("finish", "--workspace", output).ok()
		r.file(output+"/.review/comments.md", shared)
	})
}
