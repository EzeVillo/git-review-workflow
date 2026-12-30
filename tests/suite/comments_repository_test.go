package suite

import (
	"path"
	"slices"
	"strings"
	"testing"
)

// The Shared document of the branch next to the ones that a review keeps.

func TestCommentsRepositoryShared(t *testing.T) {
	const (
		plain    = "# Comments\n\n## 1. First\n\nKeep or delete A.\n\n## 2. Second\n\nKeep B.\n"
		portable = "# Comments\n\n<!-- git-review-comments v1\ncontext " + contextOne + "\n-->\n\n## 1. First\n\nKeep or delete A.\n\n## 2. Second\n\nKeep B.\n"
	)

	comments(t, "comments checkout reads repository Shared without creating private state", func(r *commented) {
		r.commitShared("feature/comments", plain)
		r.git("switch", "--quiet", "feature/comments")
		res := r.comments("status", "--porcelain").clean()
		r.equal(documentPath(res, "shared"), r.work+"/.review/comments.md")
		r.equal(res.rows("comments-count", 3), "2")
		r.absent(".git/review-comments")
		entries := r.comments("entries", "--document", "shared", "--context", res.rows("comments-context", 2), "--porcelain").ok()
		r.contains(entries.stdout, "comment-body\t1\tKeep or delete A.\n")
		r.comments("add", "--document", "shared", "--text", "Cannot add here.").fails(2, "error: comments capture requires an active review or compare")
		r.file(".review/comments.md", plain)
		r.absent(".git/review-comments")
	})

	for name, body := range map[string]string{
		"comments repository Shared wins over saved preparation until continue":                   plain,
		"comments portable repository Shared wins over a saved preparation with the same context": portable,
	} {
		comments(t, name, func(r *commented) {
			r.commitShared("feature/comments", body)
			r.start("whole")
			r.refresh()
			prepared := r.shared
			r.comments("delete", "--document", "shared", "--entry", "1").ok()
			shared := r.read(prepared)
			r.review("save").ok()
			r.equal(documentPath(r.comments("status", "--porcelain").clean(), "shared"), prepared)
			r.git("switch", "--quiet", "feature/comments")
			r.equal(documentPath(r.comments("status", "--porcelain").clean(), "shared"), r.work+"/.review/comments.md")
			r.file(".review/comments.md", body)
			r.file(prepared, shared)
			r.review("continue", "feature/comments").ok()
			r.refresh()
			r.equal(r.shared, prepared)
			r.file(prepared, shared)
		})
	}

	commentsIn(t, "comments delivered Shared check reports released preparation without private writes", func(r *commented) {
		r.add("shared", "Delivered observation.")
		r.refresh()
		r.review("finish").ok()
		before := r.snapshot()
		files := r.comments("prepare", "--context", r.context, "--check", "--porcelain").clean().rows("comments-delivery-file", 3, 2, 4, 5) + "\n"
		r.contains(lines(files, "prepared\t"), "\tabsent\tabsent")
		r.contains(lines(files, "destination\t"), "destination\t"+r.work+"/.review/comments.md\tpresent\t")
		r.unchanged(before)
	})

	for _, c := range []struct {
		name, mode string
		deletions  int
		cancel     bool
	}{
		{"comments whole deleted entry survives saves finish undo and finish", "whole", 1, false},
		{"comments step deleted entry survives saves finish undo and cancel", "step", 1, true},
		{"comments walk last entry deletion survives saves finish undo and finish", "walk", 2, false},
	} {
		comments(t, c.name, func(r *commented) {
			r.commitShared("feature/comments", plain)
			r.start(c.mode)
			r.refresh()
			prepared := r.shared
			r.file(prepared, plain)
			for range c.deletions {
				r.comments("delete", "--document", "shared", "--entry", "1").ok()
			}
			shared := r.read(prepared)
			saveAndContinue := func() {
				r.Helper()
				r.review("save").ok()
				r.review("continue", "feature/comments").ok()
				r.file(prepared, shared)
			}
			finish := func() {
				r.Helper()
				r.review("finish").ok()
				r.file(".review/comments.md", shared)
				r.absent(prepared)
			}
			saveAndContinue()
			finish()
			r.equal(r.stagedShared(), shared)
			r.lacks(inventory(path.Dir(r.pointer())), "shared.md")
			r.review("finish", "--abort").ok()
			r.file(prepared, shared)
			saveAndContinue()
			if c.cancel {
				r.review("abort").ok()
				r.absent(prepared)
				r.equal(r.tryGit("show", "feature/comments:.review/comments.md").ok().stdout, plain)
			} else {
				finish()
			}
		})
	}
}

func TestCommentsSavedRepository(t *testing.T) {
	const incoming = "# Comments\n\n<!-- git-review-comments v1\ncontext " + contextOne + "\n-->\n\n## 1. Received\n\nOriginal Shared.\n"
	// A review is saved with both documents, and the checkout is on its branch.
	saved := func(name string, retained bool, fn func(r *commented, local, shared string)) {
		comments(t, "comments "+name, func(r *commented) {
			r.commitShared("feature/comments", incoming)
			if retained {
				r.writeBaseline("present")
			}
			r.start("whole")
			r.add("local", "Saved Local sentinel", "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "2")
			r.add("shared", "Saved Shared sentinel")
			r.refresh()
			r.review("save").ok()
			r.git("switch", "--quiet", "feature/comments")
			fn(r, r.local, r.shared)
		})
	}

	for retained, name := range map[bool]string{
		false: "repository Shared leaves saved Local visible and queryable with the same context",
		true:  "repository Shared uses saved Local instead of an older retained result",
	} {
		saved(name, retained, func(r *commented, local, shared string) {
			localBody, sharedBody, context := r.read(local), r.read(shared), r.context
			repository := r.work + "/.review/comments.md"
			before := r.snapshot()
			res := r.refresh()
			r.equal(r.local+"\n"+r.shared, local+"\n"+repository)
			r.file(local, localBody)
			r.file(repository, incoming)
			r.equal(res.rows("comments-context", 4), "saved")
			r.contains(r.comments("entries", "--context", context, "--document", "local", "--porcelain").clean().stdout, "comment-body\t1\tSaved Local sentinel\n")
			r.contains(r.diff("local", "1", "--context", context).clean().stdout, "comment-location\t1\thead\t2\t2\n")
			entries := r.comments("entries", "--context", context, "--document", "shared", "--porcelain").clean().stdout
			r.contains(entries, "comment-body\t1\tOriginal Shared.\n")
			r.lacks(entries, "Saved Shared sentinel")
			r.unchanged(before)

			var both []string
			for row := range strings.SplitSeq(r.comments("status", "--all", "--porcelain").clean().rows("comments-document", 4, 2), "\n") {
				if file, isShared := strings.CutPrefix(row, "shared\t"); isShared {
					both = append(both, file)
				}
			}
			want := []string{shared, repository}
			slices.Sort(both)
			slices.Sort(want)
			r.equal(strings.Join(slices.Compact(both), "\n"), strings.Join(want, "\n"))

			r.review("continue", "feature/comments").ok()
			r.refresh()
			r.equal(r.local+"\n"+r.shared, local+"\n"+shared)
			r.file(local, localBody)
			r.file(shared, sharedBody)
		})
	}

	saved("saved empty or absent Local does not resurrect the older retained result", true, func(r *commented, local, _ string) {
		for _, presence := range []string{"present", "absent"} {
			if presence == "present" {
				r.write(local, "")
			} else {
				r.remove(local)
			}
			res := r.refresh()
			r.equal(r.local, local)
			r.contains("\n"+res.rows("comments-document", 4, 5)+"\n", "\nlocal\t"+presence+"\n")
			r.equal(r.shared, r.work+"/.review/comments.md")
			r.file(r.shared, incoming)
		}
	})

	saved("saved incoming Shared survives onto source finish undo and cancel", false, func(r *commented, local, shared string) {
		body := r.read(shared)
		r.review("continue", "feature/comments").ok()
		r.review("finish", "--onto-source").ok()
		r.file(".review/comments.md", body)
		r.absent(shared)
		r.review("finish", "--abort").ok()
		r.file(shared, body)
		r.review("abort").ok()
		r.absent(local)
		r.absent(shared)
		r.equal(r.tryGit("show", "feature/comments:.review/comments.md").ok().stdout, incoming)
		r.equal(r.git("status", "--porcelain"), "")
	})

	saved("repository projection refuses saved Local deletion and repository Shared writes", false, func(r *commented, local, _ string) {
		before := r.snapshot()
		r.comments("delete", "--document", "local", "--context", r.context).fails(2, "error: deleting comments requires an active preparation or retained result")
		r.comments("delete", "--document", "shared", "--context", r.context).fails(2, "error: repository Shared can only be changed inside a review")
		r.unchanged(before)
		// Renumber remains a supported explicit CLI operation on saved prose.
		r.write(local, "## 9. Saved manual entry\nKeep this text.\n")
		r.comments("renumber", "--document", "local", "--context", r.context).clean()
		r.file(local, "## 1. Saved manual entry\nKeep this text.\n")
		r.file(".review/comments.md", incoming)
	})
}
