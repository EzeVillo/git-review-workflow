package suite

import (
	"path"
	"regexp"
	"strings"
	"testing"
)

// The documents of a review from its start to its end, and who owns them.

func TestCommentsAbort(t *testing.T) {
	for mode, state := range map[string]string{"whole": "absent", "walk": "empty", "step": "present"} {
		article := map[string]string{"absent": "an ", "empty": "an ", "present": "a "}[state]
		comments(t, "comments forgetting "+mode+" saved preparation preserves "+article+state+" previous result", func(r *commented) {
			intact := r.writeBaseline(state)
			r.start(mode)
			r.add("local", "Discard private preparation.")
			r.add("shared", "Discard shared preparation.")
			r.refresh()
			r.review("save").ok()
			// Writing while paused must neither disappear on continue nor become a
			// new durable checkpoint merely because the review itself was saved.
			r.appendTo(r.local, "\nWritten while paused.\n")
			r.review("forget", "--saved", "feature/comments").ok()
			r.absent(r.local)
			r.absent(r.shared)
			r.equal(r.git("for-each-ref", "refs/heads/review-saved/", "refs/review-saved-edits/"), "")
			intact()
			r.absent(".review/comments.md")
		})
	}
}

func TestCommentsLifecycle(t *testing.T) {
	comments(t, "comments save and continue keep both documents outside the step bank", func(r *commented) {
		r.start("step")
		r.add("local", "Private step one.")
		r.add("shared", "Shared step one.")
		r.refresh()
		local, shared := r.local, r.shared
		localBody, sharedBody := r.read(local), r.read(shared)
		intact := func() {
			r.Helper()
			r.file(local, localBody)
			r.file(shared, sharedBody)
		}
		r.review("next").ok()
		intact()
		r.review("save").ok()
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), "main")
		intact()
		r.review("continue", "feature/comments").ok()
		r.refresh()
		r.equal(r.local+"\n"+r.shared, local+"\n"+shared)
		intact()
		r.absent(".review/comments.md")
		r.equal(r.git("for-each-ref", "refs/review-edits/"), "")
	})

	comments(t, "comments compare save advances durable checkpoint without code changes or closing", func(r *commented) {
		r.start("compare")
		r.add("local", "Saved private.")
		r.refresh()
		// Existing Shared compare documents remain preservable after the policy change.
		shared := "## 1. Legacy Shared\n\nSaved shared.\n"
		r.write(r.shared, shared)
		r.refresh()
		context := r.context
		r.appendTo("sample.txt", "dirty code\n")
		before := r.snapshot()
		r.comments("save").clean()
		r.unchanged(before, "head", "branch", "refs", "index", "raw-index", "staged", "unstaged", "worktree", "objects")
		r.add("local", "Retain this automatically.")
		local := r.read(r.local)
		r.review("abort").ok()
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), "main")
		r.comments("status", "--context", context, "--porcelain").ok()
		r.refresh()
		r.file(r.local, local)
		r.file(r.shared, shared)
		r.absent(".review/comments.md")
		r.equal(r.git("for-each-ref", "refs/heads/review-saved/"), "")
	})

	// The previous result of these two has a Local and no Shared.
	previous := func(r *commented) string {
		r.Helper()
		r.writeContext(contextOne)
		r.writeResult()
		r.write(r.result+"/local.md", "Previous private.\n")
		r.write(r.result+"/manifest", "context\t"+r.context+"\nlocal\tpresent\nshared\tabsent\n")
		return r.result + "/local.md"
	}

	comments(t, "comments review abort discards only its new preparation and keeps previous result", func(r *commented) {
		result := previous(r)
		r.start("whole")
		r.add("local", "New private.")
		r.refresh()
		r.review("abort").ok()
		r.absent(r.local)
		r.file(result, "Previous private.\n")
	})

	comments(t, "comments start isolates existing results before a reviewer edits a reported path", func(r *commented) {
		result := previous(r)
		r.start("whole")
		r.refresh()
		if r.local == result {
			r.Fatal("the session writes over the retained result")
		}
		r.write(r.local, "New unsaved private.\n")
		r.review("abort").ok()
		r.absent(r.local)
		r.file(result, "Previous private.\n")
	})

	commentsIn(t, "comments custody mismatch stops save before any git mutation", func(r *commented) {
		r.add("local", "Keep.")
		r.git("config", "branch.review/feature/comments.reviewcommentsowner", r.tmp+"/another-worktree")
		before := r.snapshot()
		r.review("save").fails(1, "error: comments session belongs to another gitdir")
		r.unchanged(before)
	})

	commentsIn(t, "comments malformed Shared with unavailable references still finishes and delivers exact prose bytes", func(r *commented) {
		r.add("local", "Private unaffected prose.")
		r.refresh()
		body := "## 9. Manual observation\n<!-- git-review-comment v7\nbase unavailable\nhead " + contextOne + "\n-->\nFree prose.\n<!-- unfinished manual HTML"
		r.write(r.shared, body)
		r.review("status", "--porcelain").clean()
		r.review("finish").ok()
		r.file(".review/comments.md", body)
		r.equal(r.git("diff", "--cached", "--name-only"), ".review/comments.md")
		before := r.snapshot()
		res := r.refresh()
		r.lacks(res.rows("comments-count", 2), r.shared)
		r.equal(res.rows("comments-diagnostic", 3), "format")
		r.unchanged(before)
		r.file(r.shared, body)
	})

	commentsIn(t, "comments capture stays offline with dirty tracked and untracked code", func(r *commented) {
		r.appendTo("sample.txt", "dirty code\n")
		r.write("new.txt", "untracked code\n")
		before := r.snapshot()
		r.setenv("FETCHED", r.tmp+"/fetched")
		r.wrapGit(`[ "$1" != fetch ] || { : >"$FETCHED"; exit 73; }
exec "$REAL_GIT" "$@"
`)
		r.direct("comments", "add", "--document", "local", "--text", "Offline question.").clean()
		r.absent(r.tmp + "/fetched")
		r.refresh()
		if !strings.HasSuffix(r.read(r.local), "\nOffline question.\n") {
			r.Fatalf("unexpected comment: %q", r.read(r.local))
		}
		r.unchanged(before, "branch", "head", "refs", "index", "raw-index", "staged", "unstaged", "objects", "worktree")
	})
}

func TestCommentsLegacy(t *testing.T) {
	// A review that an older version left open has no custody of its documents.
	const branch = "branch.review/feature/comments."
	forgetCustody := func(r *commented) {
		r.Helper()
		r.git("config", "--unset", branch+"reviewcommentssession")
		r.git("config", "--unset", branch+"reviewcommentsowner")
		r.tryGit("config", "--unset", branch+"reviewcommentscontext")
	}

	for mode, what := range map[string]string{"whole": "query does", "walk": "query and navigation do", "step": "query and navigation do"} {
		comments(t, "comments legacy "+mode+" "+what+" not initialize custody", func(r *commented) {
			r.start(mode)
			forgetCustody(r)
			before := r.snapshot()
			res := r.comments("status", "--porcelain").clean()
			r.equal(res.rows("comments-identity", 2), "fresh")
			r.equal(res.rows("comments-document"), "")
			r.unchanged(before)
			if mode != "whole" {
				r.review("next").ok()
				r.review("prev").ok()
			}
			r.tryGit("config", branch+"reviewcommentssession").exits(1)
			r.add("local", "Initialize explicitly.")
			r.refresh()
			r.present(r.local)
			r.absent(r.shared)
		})
	}

	comments(t, "comments legacy query never exposes the retained discard baseline as its editable preparation", func(r *commented) {
		intact := r.writeBaseline("present")
		r.start("whole")
		forgetCustody(r)
		before := r.snapshot()
		path := documentPath(r.comments("status", "--porcelain").clean(), "local")
		if path == "" || path == r.result+"/local.md" {
			r.Fatalf("unexpected path of Local: %q", path)
		}
		r.absent(path)
		r.unchanged(before)
		r.comments("init", "--document", "local").clean()
		r.refresh()
		r.file(r.local, "Previous local prose.\n")
		r.appendTo(r.local, "\nNew local edits.\n")
		r.review("abort").ok()
		intact()
	})
}

func TestCommentsLocation(t *testing.T) {
	code := []string{"branch", "head", "refs", "index", "raw-index", "staged", "unstaged", "worktree", "objects"}

	commentsIn(t, "comments captures a file range using actual base and head without writing code", func(r *commented) {
		before := r.snapshot()
		r.add("local", "Why?", "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "3")
		r.refresh()
		r.contains(r.read(r.local), "\n<!-- git-review-comment v1\nbase "+r.base+"\nhead "+r.tip+
			"\nbase-path sample.txt\nhead-path sample.txt\nside head\nstart 2\nend 3\n-->\n")
		r.unchanged(before, code...)
	})

	commentsIn(t, "comments rejects incomplete refs lines and out of blob coordinates before materialization", func(r *commented) {
		before := r.snapshot()
		const outOfOrder = "comment range must be positive, ordered and have a side"
		for _, c := range []struct {
			args []string
			says string
		}{
			{[]string{"--base", r.base}, "--base and --head must be provided together"},
			{[]string{"--path", "sample.txt", "--side", "head", "--start-line", "1"}, "start and end lines must be provided together"},
			{[]string{"--path", "sample.txt", "--side", "head", "--start-line", "0", "--end-line", "1"}, outOfOrder},
			{[]string{"--path", "sample.txt", "--side", "head", "--start-line", "3", "--end-line", "2"}, outOfOrder},
			{[]string{"--path", "sample.txt", "--side", "head", "--start-line", "1", "--end-line", "99"}, "comment line range exceeds the captured blob"},
			{[]string{"--side", "head", "--start-line", "1", "--end-line", "1"}, "comment side requires a path on the selected side"},
		} {
			r.comments(append([]string{"add", "--document", "local", "--text", "Why?"}, c.args...)...).fails(1, "error: "+c.says)
			r.unchanged(before)
		}
	})

	commentsIn(t, "comments marks a dirty working file unversioned and never saves its contents", func(r *commented) {
		r.appendTo("sample.txt", "dirty fourth line\n")
		before := r.snapshot()
		r.add("shared", "Dirty line.", "--path", "sample.txt", "--side", "head", "--start-line", "4", "--end-line", "4")
		r.refresh()
		r.equal(lines(r.read(r.shared), "unversioned "), "unversioned 1")
		r.lacks(r.read(r.shared), "dirty fourth line")
		r.unchanged(before, "head", "refs", "index", "raw-index", "staged", "unstaged", "worktree", "objects")
	})

	commentsIn(t, "comments explicit tree objects remain tree references and do not become HEAD", func(r *commented) {
		base, head := r.tree(r.base), r.tree(r.tip)
		r.add("local", "Tree range.", "--base", base, "--head", head)
		r.refresh()
		r.equal(lines(r.read(r.local), "base ", "head "), "base "+base+"\nhead "+head)
	})

	for name, c := range map[string]struct {
		message string
		args    []string
	}{
		"huge line coordinates without shell integer overflow": {"error: comment line range exceeds the captured blob",
			[]string{"--path", "sample.txt", "--side", "head", "--start-line", "1", "--end-line", strings.Repeat("9", 44)}},
		"a selected side without a path even without line coordinates": {"error: comment side requires a path on the selected side",
			[]string{"--side", "head"}},
	} {
		commentsIn(t, "comments rejects "+name, func(r *commented) {
			before := r.snapshot()
			r.comments(append([]string{"add", "--document", "local", "--text", "Why?"}, c.args...)...).fails(1, c.message)
			r.unchanged(before)
		})
	}

	commentsIn(t, "comments missing requested file never silently becomes a general comment", func(r *commented) {
		before := r.snapshot()
		r.comments("add", "--document", "local", "--path", "absent.txt", "--text", "Why?").
			fails(1, "error: comment path is absent from the captured range; use --unversioned for a working file")
		r.unchanged(before)
	})

	comments(t, "comments SHA256 repository captures full commit and tree IDs and resolves immutable recipes", func(r *commented) {
		if r.tryGit("init", "--quiet", "--object-format=sha256", r.tmp+"/sha256").status != 0 {
			r.Skip("this Git has no SHA-256 repositories")
		}
		r.cd(r.tmp + "/sha256")
		r.git("symbolic-ref", "HEAD", "refs/heads/main")
		r.git("config", "reviewworkflow.base", "main")
		r.write("sample.txt", "base line\n")
		r.git("add", "sample.txt")
		r.git("commit", "--quiet", "-m", "base")
		r.base = r.git("rev-parse", "HEAD")
		r.git("switch", "--quiet", "-c", "feature/comments")
		r.write("sample.txt", "head line\nsecond line\n")
		r.git("commit", "--quiet", "-am", "head")
		r.tip = r.git("rev-parse", "HEAD")
		r.git("switch", "--quiet", "main")
		r.start("whole")
		r.add("local", "Commit capture.", "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "2")
		r.refresh()
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(r.context) {
			r.Fatalf("unexpected context %q", r.context)
		}
		r.equal(lines(r.read(r.local), "base ", "head "), "base "+r.base+"\nhead "+r.tip)
		base, head := r.tree(r.base), r.tree(r.tip)
		r.add("shared", "Tree capture.", "--base", base, "--head", head, "--path", "sample.txt")
		r.equal(lines(r.read(r.shared), "base ", "head "), "base "+base+"\nhead "+head)
		for _, document := range []string{"local", "shared"} {
			r.equal(r.diff(document, "1").clean().rows("comment-diff"), "comment-diff\t1\t"+base+"\t"+head)
		}
	})
}

// inEveryLayout runs a test in each layout with a new repository, and then in all of
// them one after another in the same one, where each review finds what the previous
// ones left. The test leaves its review open.
func inEveryLayout(t *testing.T, name string, fn func(r *commented, layout string)) {
	t.Helper()
	layouts := []string{"whole", "step", "walk", "compare"}
	for _, layout := range layouts {
		comments(t, name+": "+layout, func(r *commented) { fn(r, layout) })
	}
	comments(t, name+": in a row", func(r *commented) {
		for _, layout := range layouts {
			fn(r, layout)
			r.review("abort").ok()
			r.on("main")
		}
	})
}

func TestCommentsPaths(t *testing.T) {
	const branch = "branch.review/feature/comments."
	session := func(r *commented) string { r.Helper(); return r.git("config", branch+"reviewcommentssession") }
	guard := func(r *commented) string {
		r.Helper()
		return r.review("status", "--porcelain").ok().rows("guard", 2)
	}
	const complete = "\ncomments-paths\tcomplete"

	inEveryLayout(t, "comments paths returns the owned session paths and displayed guard in every layout", func(r *commented, layout string) {
		r.start(layout)
		r.add("local", "Private preparation.")
		r.refresh()
		want := "comments-paths\t1\t" + guard(r) + "\t" + session(r) +
			"\ncomments-path\tlocal\t" + r.local + "\ncomments-path\tshared\t" + r.shared + complete
		before := r.snapshot()
		r.comments("paths", "--porcelain").prints(want)
		r.unchanged(before)
	})

	commentsIn(t, "comments paths does not select a context or create documents for a provisional session", func(r *commented) {
		dir := ".git/review-comments/sessions/" + session(r)
		before := r.snapshot()
		r.equal(strings.Count(r.comments("paths", "--porcelain").clean().stdout, "\n"), 4)
		r.absent(dir + "/local.md")
		r.absent(dir + "/shared.md")
		r.tryGit("config", branch+"reviewcommentscontext").exits(1)
		r.unchanged(before)
	})

	commentsIn(t, "comments paths reports legacy custody explicitly instead of an empty document list", func(r *commented) {
		r.git("config", "--unset", branch+"reviewcommentssession")
		r.git("config", "--unset", branch+"reviewcommentsowner")
		guard := guard(r)
		before := r.snapshot()
		r.comments("paths", "--porcelain").prints("comments-paths\t1\t" + guard + "\tlegacy" + complete)
		r.unchanged(before)
	})

	comments(t, "comments paths refuses missing format unsupported options and use outside a review", func(r *commented) {
		r.comments("paths", "--porcelain").fails(2, "error: comments paths requires an active review")
		r.start("whole")
		r.comments("paths").fails(1, "error: paths requires --porcelain")
		for _, option := range []string{"--all", "--context"} {
			r.comments("paths", "--porcelain", option).fails(1, "error: unexpected comments argument: "+option)
		}
		r.equal(r.git("branch", "--show-current"), "review/feature/comments")
	})

	comments(t, "comments paths never scans prose hashes documents or resolves capture history", func(r *commented) {
		r.start("step")
		r.add("local", "Private preparation.")
		r.refresh()
		r.write(r.local, "# Broken Markdown\n<!--\n")
		before := r.snapshot()
		r.wrapGit(`case "$1" in
show|diff|merge-base|rev-list|cat-file) echo 'error: history query is forbidden' >&2; exit 29 ;;
hash-object) if [ "$2" != --stdin ]; then echo 'error: document hash is forbidden' >&2; exit 29; fi ;;
esac
exec "$REAL_GIT" "$@"
`)
		res := r.direct("comments", "paths", "--porcelain").clean()
		r.equal(strings.Count(res.stdout, "\n"), 4)
		if !strings.HasSuffix(res.out(), complete) {
			res.report("expected the complete answer")
		}
		r.unchanged(before)
	})

	commentsIn(t, "comments paths rejects duplicate custody fields and keeps preparation unchanged", func(r *commented) {
		manifest := ".git/review-comments/sessions/" + session(r) + "/manifest"
		original := r.read(manifest)
		for _, key := range []string{"session", "context", "owner_gitdir", "custodian"} {
			field := lines(original, key+"\t")
			if field == "" {
				r.Fatalf("the manifest has no %s:\n%s", key, original)
			}
			r.write(manifest, original+field+"\n")
			before := r.snapshot()
			r.comments("paths", "--porcelain").fails(1, "error: comments session ownership does not match")
			r.equal(r.review("save").exits(1).err(), "error: comments session ownership does not match")
			r.tryGit("show-ref", "--verify", "--quiet", "refs/heads/review-saved/feature/comments").exits(1)
			r.unchanged(before)
		}
	})

	for _, fault := range []string{"missing", "foreign", "directory"} {
		commentsIn(t, "comments paths rejects missing foreign or nonregular custody before reporting any paths: "+fault, func(r *commented) {
			r.add("local", "Keep this preparation.")
			r.refresh()
			want := "error: comments session ownership does not match"
			switch fault {
			case "missing":
				r.remove(path.Dir(r.local) + "/manifest")
			case "foreign":
				r.git("config", branch+"reviewcommentsowner", "/foreign/gitdir")
				want = "error: comments session belongs to another gitdir"
			case "directory":
				r.mkdir(r.shared)
				want = "error: unsafe comments path: " + r.shared
			}
			before := r.snapshot()
			r.comments("paths", "--porcelain").fails(1, want)
			r.unchanged(before)
		})
	}

	comments(t, "comments paths encodes percent literally while preserving Unicode spaces and plus", func(r *commented) {
		r.git("clone", "--quiet", r.work, r.tmp+"/repo % + café")
		r.cd(r.tmp + "/repo % + café")
		r.git("branch", "feature/comments", "origin/feature/comments")
		r.git("config", "reviewworkflow.base", "main")
		r.start("whole")
		dir := strings.ReplaceAll(r.git("rev-parse", "--absolute-git-dir"), "%", "%25") + "/review-comments/sessions/" + session(r)
		r.equal(r.comments("paths", "--porcelain").clean().rows("comments-path", 2, 3), "local\t"+dir+"/local.md\nshared\t"+dir+"/shared.md")
		r.equal(r.git("branch", "--show-current"), "review/feature/comments")
	})
}

func TestCommentsPortable(t *testing.T) {
	commentsIn(t, "comments portable Shared is readable in another clone before invoking the product and keeps its context", func(r *commented) {
		r.add("local", "Unshared private sentinel.")
		r.add("shared", "Plain Markdown with $(touch EXECUTED) and `touch EXECUTED` as text.")
		r.refresh()
		context, shared := r.context, r.read(r.shared)
		r.review("finish").ok()
		r.git("switch", "--quiet", "feature/comments")
		r.git("add", ".review/comments.md")
		r.git("commit", "--quiet", "-m", "author includes Shared document")
		r.git("clone", "--quiet", "--no-hardlinks", "--branch", "feature/comments", r.work, r.tmp+"/reader")
		r.cd(r.tmp + "/reader")
		// This reader uses only Git and ordinary files, without the product.
		r.equal(r.tryGit("show", "HEAD:.review/comments.md").ok().stdout, shared)
		r.tryGit("grep", "-F", "Unshared private sentinel.", "HEAD", "--").fails(1, "")
		r.absent("EXECUTED")
		r.git("branch", "main", "origin/main")
		r.git("config", "reviewworkflow.base", "main")
		r.start("whole")
		r.refresh()
		r.equal(r.context, context)
		r.absent(r.local)
		r.file(r.shared, shared)
		r.absent("EXECUTED")
	})

	commentsIn(t, "comments manual copying between documents preserves references without an entry transfer operation", func(r *commented) {
		r.add("local", "Keep this private.")
		r.add("local", "Choose this observation for Shared.", "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "2")
		r.add("shared", "Original Shared observation.")
		r.refresh()
		local, shared := r.read(r.local), r.read(r.shared)
		r.write(r.shared, shared+"\n"+local[strings.Index(local, "\n## 2.")+1:])
		r.write(r.local, local+"\n"+shared[strings.Index(shared, "\n## 1.")+1:])
		r.equal(r.refresh().rows("comments-count", 3), "3\n2")
		res := r.diff("shared", "2").clean()
		r.equal(res.rows("comment-diff", 3, 4), r.tree(r.base)+"\t"+r.tree(r.tip))
		r.equal(res.rows("comment-location"), "comment-location\t2\thead\t2\t2")
		r.lacks(r.read(r.shared), "Keep this private.")
	})
}
