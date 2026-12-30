package suite

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// What the documents tell, and that reading them changes nothing.

func TestCommentsStatus(t *testing.T) {
	commentsIn(t, "comments status reports prepared Shared before finish without writing delivery metadata", func(r *commented) {
		r.add("shared", "Prepared Shared observation.")
		r.refresh()
		before := r.snapshot()
		r.equal(r.comments("status", "--porcelain").clean().rows("comments-delivery", 2, 3), r.context+"\tprepared")
		r.unchanged(before)
	})

	const capabilities = "comments-add-reply\t1\ncomments-add-attach\t1\n" +
		"comments-capability\tinit\tlocal\ncomments-capability\tinit\tshared\n" +
		"comments-capability\tadd\tlocal\ncomments-capability\tadd\tshared\n"

	commentsIn(t, "comments status fresh legacy session emits guard capabilities identity and capture", func(r *commented) {
		before := r.snapshot()
		res := r.comments("status", "--porcelain")
		guard := res.rows("comments-guard", 2)
		if !regexp.MustCompile(`^[0-9a-f]{40,64}$`).MatchString(guard) {
			res.report("expected a guard")
		}
		res.prints("comments-guard\t" + guard + "\n" + capabilities +
			"comments-identity\tfresh\tNo comments context yet.\n" +
			"comments-capture\t" + guard + "\t" + r.base + "\t" + r.tip)
		r.unchanged(before)
	})

	commentsIn(t, "comments status confirmed context reports both documents and exact counts", func(r *commented) {
		r.writeContext(contextOne)
		r.writeSession()
		local, shared := r.session+"/local.md", r.session+"/shared.md"
		r.write(local, fixture(r.T, "freeform.md"))
		before := r.snapshot()
		res := r.comments("status", "--porcelain")
		guard := res.rows("comments-guard", 2)
		res.prints("comments-guard\t" + guard + "\n" + capabilities +
			"comments-identity\tresolved\tComments context selected.\n" +
			"comments-context\t" + r.context + "\treview\tactive\t" + guard + "\tfeature/comments\n" +
			"comments-owner\t" + r.context + "\tfeature/comments\treview/feature/comments\n" +
			"comments-document\t" + local + "\t" + r.context + "\tlocal\tpresent\t" + r.blob(local) + "\n" +
			"comments-count\t" + local + "\t3\n" +
			"comments-document\t" + shared + "\t" + r.context + "\tshared\tabsent\tabsent\n" +
			"comments-capture\t" + guard + "\t" + r.base + "\t" + r.tip)
		r.unchanged(before)
	})

	commentsIn(t, "comments status empty has count zero but absent has no invented count", func(r *commented) {
		r.writeContext(contextOne)
		r.writeSession()
		r.write(r.session+"/local.md", "")
		r.equal(r.comments("status", "--porcelain").clean().rows("comments-count", 2, 3), r.session+"/local.md\t0")
	})

	commentsIn(t, "comments status isolates malformed document and never emits bodies or a fake count", func(r *commented) {
		r.writeContext(contextOne)
		r.writeSession()
		r.write(r.session+"/local.md", fixture(r.T, "open-html.md"))
		r.write(r.session+"/shared.md", "## 8. Shared\nSECRET BODY\n")
		before := r.snapshot()
		res := r.comments("status", "--porcelain").clean()
		r.equal(res.rows("comments-count", 2, 3), r.session+"/shared.md\t1")
		r.equal(res.rows("comments-diagnostic", 2, 3), r.session+"/local.md\tformat")
		r.lacks(res.stdout, "SECRET BODY")
		r.unchanged(before)
	})

	comments(t, "comments status enumerates all results without selecting by recency", func(r *commented) {
		for _, context := range []string{contextOne, contextTwo} {
			r.writeContext(context)
			r.writeResult()
		}
		before := r.snapshot()
		res := r.comments("status", "--porcelain").clean()
		r.equal(res.rows("comments-context", 2, 4), contextOne+"\tresult\n"+contextTwo+"\tresult")
		r.equal(res.count("comments-document"), 4)
		r.unchanged(before)
	})

	commentsIn(t, "comments status does not resolve historical objects per entry", func(r *commented) {
		r.writeContext(contextOne)
		r.writeSession()
		r.write(r.session+"/local.md", fixture(r.T, "paths-references.md"))
		res := r.comments("status", "--porcelain").clean()
		r.equal(res.rows("comments-count", 3), "2")
		r.lacks(res.stdout, "\tmissing-object\t")
	})

	commentsIn(t, "comments status diagnoses an unreadable document without hiding the other row", func(r *commented) {
		r.writeContext(contextOne)
		r.writeSession()
		r.write(r.session+"/local.md", "Local\n")
		r.write(r.session+"/shared.md", "## 7. Shared\nBody\n")
		r.inject("cat", r.session+"/local.md", "fail")
		res := r.comments("status", "--porcelain").ok()
		r.equal(res.err(), "injected operation failure")
		r.injected()
		r.equal(res.count("comments-document"), 2)
		r.equal(res.rows("comments-count", 2, 3), r.session+"/shared.md\t1")
		r.equal(res.rows("comments-diagnostic", 3), "read")
	})
}

func TestCommentsLabels(t *testing.T) {
	retained := func(r *commented, args ...string) {
		r.Helper()
		before := r.snapshot()
		res := r.comments(append([]string{"status", "--porcelain"}, args...)...).clean()
		r.equal(res.rows("comments-context", 2, 4, 6), r.context+"\tresult\tfeature/comments")
		r.contains(res.rows("comments-document", 4, 5), "local\tpresent")
		r.unchanged(before)
	}

	commentsIn(t, "comments finished result keeps source label after clean removes review branch", func(r *commented) {
		r.add("local", "Retained observation.")
		r.refresh()
		r.review("finish").ok()
		retained(r)
		r.review("clean", "--keep-fixes").ok()
		r.tryGit("show-ref", "--verify", "--quiet", "refs/heads/review/feature/comments").exits(1)
		retained(r, "--context", r.context)
	})

	comments(t, "comments saved comparison result keeps source label after abort", func(r *commented) {
		r.start("compare")
		r.add("local", "Retained comparison.")
		r.refresh()
		r.comments("save").ok()
		r.review("abort").ok()
		retained(r)
	})

	comments(t, "comments existing result uses manifest source even when source branch is gone", func(r *commented) {
		r.writeContext(contextOne)
		r.writeResult()
		r.write(r.result+"/local.md", "Existing retained prose.\n")
		r.git("branch", "-D", "feature/comments")
		retained(r, "--context", r.context)
	})
}

func TestCommentsColumns(t *testing.T) {
	const incomplete = "error: start and end columns must be positive integers provided together"
	const withoutLines = "error: comment columns require a line range and positive coordinates"
	const unordered = "error: comment selection must be nonempty and ordered"
	const outside = "error: comment selection exceeds the captured blob"

	commentsIn(t, "comments preserves exact columns in entries history and retained results", func(r *commented) {
		before := r.snapshot()
		r.add("shared", "Only han.", "--path", "sample.txt", "--side", "head",
			"--start-line", "2", "--end-line", "2", "--start-column", "2", "--end-column", "5")
		r.refresh()
		const columns = "start-column 2\nend-column 5"
		r.equal(lines(r.read(r.shared), "start-column ", "end-column "), columns)
		r.unchanged(before, "branch", "head", "refs", "index", "raw-index", "staged", "unstaged", "worktree", "objects")
		for _, operation := range [][]string{{"entries"}, {"diff", "--entry", "1"}} {
			res := r.comments(append(operation, "--document", "shared", "--porcelain")...).clean()
			r.equal(res.rows("comment-columns"), "comment-columns\t1\thead\t2\t5")
		}
		r.comments("renumber", "--document", "shared").clean()
		r.review("finish").ok()
		r.equal(lines(r.read(".review/comments.md"), "start-column ", "end-column "), columns)
	})

	commentsIn(t, "comments rejects incomplete empty reversed and huge columns without mutation", func(r *commented) {
		before := r.snapshot()
		line := "--start-line 2 --end-line 2 "
		for _, c := range []struct{ selection, message string }{
			{line + "--start-column 1", incomplete},
			{"--start-column 1 --end-column 2", withoutLines},
			{line + "--start-column 0 --end-column 2", withoutLines},
			{line + "--start-column 5 --end-column 2", unordered},
			{line + "--start-column 2 --end-column 2", unordered},
			{line + "--start-column 2 --end-column 9", outside},
			{line + "--start-column 2 --end-column 999999999999999999999999999999999999", outside},
		} {
			args := append([]string{"add", "--document", "local", "--text", "Why?", "--path", "sample.txt", "--side", "head"},
				strings.Fields(c.selection)...)
			r.comments(args...).fails(1, c.message)
			r.unchanged(before)
		}
	})

	commentsIn(t, "comments selection can end at next line column one including final newline", func(r *commented) {
		r.add("local", "Through newline.", "--path", "sample.txt", "--side", "head",
			"--start-line", "3", "--end-line", "4", "--start-column", "2", "--end-column", "1")
		res := r.comments("entries", "--document", "local", "--porcelain").clean()
		r.equal(res.rows("comment-location"), "comment-location\t1\thead\t3\t4")
		r.equal(res.rows("comment-columns"), "comment-columns\t1\thead\t2\t1")
	})

	commentsIn(t, "comments validates UTF16 columns for emoji tabs CRLF and unterminated EOF", func(r *commented) {
		r.write("unicode.txt", "a😀\tZ\r\nend")
		r.git("add", "unicode.txt")
		tree := r.git("write-tree")
		add := func(text, startLine, endLine, startColumn, endColumn string) *result {
			r.Helper()
			return r.comments("add", "--document", "local", "--base", tree, "--head", tree, "--path", "unicode.txt", "--side", "head",
				"--start-line", startLine, "--end-line", endLine, "--start-column", startColumn, "--end-column", endColumn, "--text", text)
		}
		add("Emoji tab Z.", "1", "1", "2", "6").clean()
		before := r.snapshot()
		add("Half an emoji.", "1", "1", "3", "4").fails(1, outside)
		add("Too far.", "1", "1", "2", "7").fails(1, outside)
		add("No final newline.", "2", "3", "1", "1").fails(1, outside)
		r.unchanged(before)
	})
}

func TestCommentsLocationSpaces(t *testing.T) {
	comments(t, "comments rename capture keeps leading and trailing spaces in literal argv paths", func(r *commented) {
		// A trailing space is legal in a Git tree but cannot be checked out by
		// Win32. Exercise the same real rename through objects on every platform.
		commit := func(path, message, parent string) string {
			blob := r.gitIn("same rename bytes\n", "hash-object", "-w", "--stdin")
			tree := r.gitIn("100644 blob "+blob+"\t"+path+"\x00", "mktree", "-z")
			return r.gitIn(message, "commit-tree", tree, "-p", parent)
		}
		base := commit(" old path.txt ", "spaced base\n", r.tip)
		head := commit(" new path.txt ", "spaced head\n", base)
		r.start("whole")
		r.add("local", "Literal path.", "--base", base, "--head", head, "--path", " new path.txt ")
		r.refresh()
		r.equal(lines(r.read(r.local), "base-path ", "head-path "), "base-path  old path.txt \nhead-path  new path.txt ")
		r.equal(r.comments("diff", "--document", "local", "--entry", "1", "--porcelain").clean().rows("comment-blob", 2, 3, 4),
			" old path.txt \tbase\tpresent\n new path.txt \thead\tpresent")
	})
}

// A comment on what the change removed goes to the old side, with its old name and
// its old lines. What is in the working tree does not matter there.
func TestCommentsOldSide(t *testing.T) {
	const old, now = "old name.txt", "new name.txt"
	removed := func(name string, fn func(r *commented, base, tip string)) {
		comments(t, "comments on the old side "+name, func(r *commented) {
			long := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10 é𝄞\n11\n12\n"
			r.write(old, long)
			r.write("deleted.txt", "a\nb\n")
			r.git("add", "-A")
			r.git("commit", "--quiet", "-m", "files")
			base := r.id("HEAD")
			r.git("switch", "--quiet", "-c", "feature/two")
			r.git("mv", old, now)
			r.write(now, strings.TrimSuffix(long, "10 é𝄞\n11\n12\n"))
			r.git("rm", "--quiet", "deleted.txt")
			r.write("added.txt", "something else\n")
			r.git("add", "-A")
			r.git("commit", "--quiet", "-m", "change")
			tip := r.id("HEAD")
			r.git("switch", "--quiet", "main")
			r.review("start", "--offline", "--no-walk", "feature/two").ok()
			fn(r, base, tip)
		})
	}
	lines := func(path, side, from, to string, more ...string) []string {
		return append([]string{"--path", path, "--side", side, "--start-line", from, "--end-line", to}, more...)
	}

	removed("name the lines and the file that were there", func(r *commented, base, tip string) {
		// Not even an edit of the file makes them unversioned.
		r.appendTo(now, "edited\n")
		for i, name := range []string{now, old} {
			ordinal := strconv.Itoa(i + 1)
			r.add("local", "Why was this removed?", lines(name, "base", "10", "12", "--start-column", "4", "--end-column", "3")...)
			res := r.diff("local", ordinal)
			r.equal(res.clean().rows("comment-diff"), "comment-diff\t"+ordinal+"\t"+r.tree(base)+"\t"+r.tree(tip))
			r.equal(res.rows("comment-blob", 2, 3, 4), old+"\tbase\tpresent\n"+now+"\thead\tpresent")
			r.equal(res.rows("comment-location"), "comment-location\t"+ordinal+"\tbase\t10\t12")
		}
		r.refresh()
		r.lacks(r.read(r.local), "unversioned")
		r.contains(r.comments("diff", "--document", "local", "--entry", "1").clean().stdout, "\n-10 é𝄞\n-11\n-12\n")
	})
	removed("reach a deleted file, and only what each side has", func(r *commented, _, _ string) {
		r.add("local", "Still needed.", lines("deleted.txt", "base", "2", "2")...)
		r.equal(r.diff("local", "1").clean().rows("comment-location"), "comment-location\t1\tbase\t2\t2")
		before := r.snapshot()
		for _, c := range []struct {
			message string
			args    []string
		}{
			{"comment side requires a path on the selected side", lines("deleted.txt", "head", "1", "1")},
			{"comment side requires a path on the selected side", lines("added.txt", "base", "1", "1")},
			{"comment line range exceeds the captured blob", lines(now, "base", "12", "13")},
			{"comment line range exceeds the captured blob", lines(now, "head", "9", "10")},
			{"comment selection exceeds the captured blob", lines(now, "base", "9", "10", "--start-column", "1", "--end-column", "8")},
			{"comment selection exceeds the captured blob", lines(now, "base", "13", "14", "--start-column", "1", "--end-column", "1")},
		} {
			r.comments(append([]string{"add", "--document", "local", "--text", "No."}, c.args...)...).fails(1, "error: "+c.message)
			r.unchanged(before)
		}
	})
}

func TestCommentsReading(t *testing.T) {
	commentsIn(t, "comments entries expose full prose and scope without leaking metadata or changing files", func(r *commented) {
		r.reviewIn("First paragraph with 100% and\ta tab.\n\n```md\n## 9. Not an entry\n```\nLast paragraph.\n",
			"comments", "add", "--document", "local", "--path", "sample.txt", "--side", "base", "--start-line", "1", "--end-line", "1", "--stdin").ok()
		before := r.snapshot()
		res := r.comments("entries", "--document", "local", "--porcelain").clean()
		r.equal(res.rows("comment-scope", 2, 3, 4), "1\tselection\tbase")
		var body []string
		for _, line := range strings.Split(res.rows("comment-body", 3), "\n") {
			if line != "" {
				body = append(body, line)
			}
		}
		r.equal(strings.Join(body, "\n"), "First paragraph with 100%25 and%09a tab.\n```md\n## 9. Not an entry\n```\nLast paragraph.")
		r.equal(res.count("comment-entry"), 1)
		r.unchanged(before)
	})

	commentsIn(t, "comments entries distinguish file sides and general comments with repeated visible numbers", func(r *commented) {
		r.add("local", "On the new file.", "--path", "sample.txt", "--side", "head")
		r.add("local", "About the whole review.")
		r.equal(r.comments("entries", "--document", "local", "--porcelain").clean().rows("comment-scope", 2, 3, 4), "1\tfile\thead\n2\tgeneral\t")
	})

	commentsIn(t, "comments entries and diff reject prose changed during the snapshot read", func(r *commented) {
		r.add("local", "Original prose.")
		r.refresh()
		marker := r.tmp + "/raced"
		index := r.git("ls-files", "--stage")
		r.setenv("RACED_DOCUMENT", r.local)
		r.setenv("RACED_MARKER", marker)
		r.wrapGit(`if [ "${1:-}" = hash-object ] && [ "${2:-}" = --no-filters ] && [ "${3:-}" = -- ] && [ "${4:-}" = "$RACED_DOCUMENT" ] && [ ! -e "$RACED_MARKER" ]; then
	"$REAL_GIT" "$@"
	printf '\nConcurrent prose.\n' >>"$RACED_DOCUMENT"
	: >"$RACED_MARKER"
	exit 0
fi
exec "$REAL_GIT" "$@"
`)
		for _, operation := range [][]string{{"entries"}, {"diff", "--entry", "1"}} {
			prose := r.read(r.local)
			r.remove(marker)
			r.direct(append(append([]string{"comments"}, operation...), "--document", "local", "--porcelain")...).
				fails(4, "error: comments document is stale")
			r.file(r.local, prose+"\nConcurrent prose.\n")
			r.equal(r.git("ls-files", "--stage"), index)
		}
	})

	commentsIn(t, "comments deletion after finish removes only the retained document and rejects stale bytes", func(r *commented) {
		r.add("local", "Keep private.")
		r.add("shared", "Deliver this.")
		r.refresh()
		context := r.context
		r.review("finish").ok()
		guard, _, _ := strings.Cut(r.refresh().rows("comments-context", 5), "\n")
		retained := r.local
		drop := func(revision string) *result {
			r.Helper()
			return r.comments("delete", "--context", context, "--document", "local", "--expect-context", guard, "--expect-document", revision)
		}
		revision, delivered, shared := r.blob(retained), r.read(".review/comments.md"), r.read(r.shared)
		r.appendTo(retained, "\nEditor change.\n")
		drop(revision).fails(4, "error: comments document is stale")
		r.present(retained)
		drop(r.blob(retained)).prints("Deleted local comments.")
		r.absent(retained)
		r.file(".review/comments.md", delivered)
		r.file(r.shared, shared)
	})

	commentsIn(t, "comments deleting retained Shared dismisses pending delivery without changing its destination", func(r *commented) {
		r.add("shared", "Pending prose.")
		r.write(".review/comments.md", "Concurrent destination.\n")
		r.contains(r.review("finish").exits(1).stderr, "code was extracted but Shared comments could not be prepared")
		r.refresh()
		r.comments("delete", "--context", r.context, "--document", "shared").clean()
		r.absent(r.shared)
		r.equal(r.comments("status", "--context", r.context, "--porcelain").clean().rows("comments-delivery", 3), "discarded")
		r.comments("prepare", "--context", r.context).fails(2, "error: the prepared Shared document was deleted")
		r.file(".review/comments.md", "Concurrent destination.\n")
	})
}

func TestCommentsNavigation(t *testing.T) {
	comments(t, "comments step navigation keeps both documents and their original per-step capture pairs", func(r *commented) {
		r.start("step")
		first := r.git("rev-parse", "feature/comments~1")
		r.add("local", "Private first step.", "--path", "sample.txt", "--side", "head", "--base", r.base, "--head", first)
		r.refresh()
		local := r.read(r.local)
		r.appendTo("sample.txt", "reviewer code edit\n")
		r.review("next").ok()
		r.add("shared", "Shared second step.", "--path", "other file.txt", "--side", "head", "--base", first, "--head", r.tip)
		r.refresh()
		shared := r.read(r.shared)
		r.equal(lines(r.read(r.local), "base ", "head "), "base "+r.base+"\nhead "+first)
		r.equal(lines(shared, "base ", "head "), "base "+first+"\nhead "+r.tip)
		r.review("prev").ok()
		r.equal(r.git("hash-object", "other file.txt"), r.git("rev-parse", r.tip+":other file.txt"))
		r.file(r.local, local)
		r.file(r.shared, shared)
		r.equal(r.comments("diff", "--document", "shared", "--entry", "1", "--porcelain").clean().rows("comment-blob", 3, 4),
			"base\tabsent\nhead\tpresent")
		preview := r.review("preview").ok()
		r.contains(preview.stdout, "+reviewer code edit")
		r.lacks(preview.stdout, "Private first step.")
		r.tryGit("grep", "-F", "Private first step.", "--").fails(1, "")
	})

	fullRange := func(name, kind string, start ...string) {
		comments(t, name, func(r *commented) {
			first := r.git("rev-parse", "feature/comments^")
			r.git("switch", "-q", "feature/comments")
			r.write("sample.txt", "first\nfinal version\nthird\n")
			r.git("commit", "-qam", "change the file after the first step")
			tip := r.git("rev-parse", "HEAD")
			r.git("switch", "-q", "main")
			r.review(start...).ok()
			document := r.add(kind, "Comment on the editable file.", "--path", "sample.txt", "--side", "head").out()
			r.add(kind, "Comment on a later file.", "--path", "other file.txt", "--side", "head", "--start-line", "1", "--end-line", "1")
			r.add(kind, "Comment on the first diff.", "--path", "sample.txt", "--side", "head", "--base", r.base, "--head", first)
			r.appendTo("sample.txt", "saved correction\n")
			r.add(kind, "Comment on the saved edit.", "--path", "sample.txt", "--side", "head")
			r.equal(lines(r.read(document), "head "), fmt.Sprintf("head %s\nhead %s\nhead %s\nhead %s", tip, tip, first, tip))
			r.equal(lines(r.read(document), "unversioned "), "unversioned 1")
			r.contains(r.comments("diff", "--document", kind, "--entry", "1").ok().stdout, "+final version")
			r.contains(r.comments("diff", "--document", kind, "--entry", "3").ok().stdout, "+changed")
		})
	}
	fullRange("comments on a step review checkout use the full PR with or without a selection", "shared",
		"start", "--offline", "--step", "feature/comments")
	fullRange("comments on a step comparison checkout use the full comparison", "local",
		"compare", "--step", "main", "feature/comments")

	comments(t, "comments walk cursor changes guard but keeps the same full-range references and prose", func(r *commented) {
		r.start("walk")
		r.add("local", "Private walk.", "--path", "sample.txt")
		r.add("shared", "Shared walk.")
		r.refresh()
		guard, local, shared := r.guard, r.read(r.local), r.read(r.shared)
		tip := r.git("config", "branch.review/feature/comments.reviewtip")
		r.review("next").ok()
		status := r.refresh()
		if r.guard == guard {
			status.report("expected another guard")
		}
		r.equal(status.rows("comments-capture", 3, 4), r.base+"\t"+tip)
		r.file(r.local, local)
		r.file(r.shared, shared)
		r.review("prev").ok()
		r.file(r.local, local)
		r.file(r.shared, shared)
	})

	for _, mode := range []string{"whole", "walk", "step"} {
		comments(t, "comments "+mode+" renumber supports both documents and arbitrarily long visible numbers", func(r *commented) {
			r.start(mode)
			r.comments("init", "--document", "local").ok()
			r.refresh()
			for _, document := range []string{"local", "shared"} {
				renumbers(r, document,
					"## 9999999999999999999999999999999999999999. Same path\nFirst body.\n## 0.\nSecond body.\n## 0. Same path\nThird body.\n",
					"## 1. Same path\nFirst body.\n## 2.\nSecond body.\n## 3. Same path\nThird body.\n")
			}
		})
	}
}

func TestCommentsCreate(t *testing.T) {
	commentsIn(t, "comments init creates only chosen document and does not truncate on repeat", func(r *commented) {
		before := r.snapshot()
		r.comments("init", "--document", "local").clean()
		r.refresh()
		r.present(r.local)
		r.absent(r.shared)
		r.appendTo(r.local, "manual body without final LF")
		body := r.read(r.local)
		r.comments("init", "--document", "local").clean()
		r.file(r.local, body)
		r.unchanged(before, "branch", "head", "refs", "index", "raw-index", "staged", "unstaged", "worktree", "objects")
	})

	commentsIn(t, "comments init preserves an existing empty document", func(r *commented) {
		r.comments("init", "--document", "shared").ok()
		r.refresh()
		r.write(r.shared, "")
		r.comments("init", "--document", "shared").ok()
		r.file(r.shared, "")
	})

	commentsIn(t, "comments new context before editing keeps the previous baseline accessible", func(r *commented) {
		r.writeContext(contextOne)
		r.writeSession()
		r.write(r.session+"/shared.md", "")
		r.write(r.session+"/baseline/shared.md", "")
		r.comments("init", "--document", "local", "--new-context").ok()
		r.refresh()
		if r.context == contextOne {
			r.Fatal("expected another context")
		}
		r.file(r.session+"/shared.md", "")
	})

	commentsIn(t, "comments context cannot be reassigned after new unsaved preparation", func(r *commented) {
		r.add("local", "Keep this.")
		before := r.snapshot()
		r.comments("init", "--document", "shared", "--new-context").
			fails(1, "error: preserve or discard the current comments preparation before changing context")
		r.unchanged(before)
	})

	comments(t, "comments init and add require an active compatible session", func(r *commented) {
		before := r.snapshot()
		// --text is only valid for add; init rejects it as usage before scope.
		for command, status := range sorted(map[string]int{"init": 1, "add": 2}) {
			res := r.comments(command, "--document", "local", "--text", "Example").failsWith(status, "error: ")
			if !strings.HasPrefix(res.stderr, "error: ") {
				res.report("expected the error first")
			}
			r.unchanged(before)
		}
	})

	commentsIn(t, "comments fresh sessions have distinct guards even when branch and range are identical", func(r *commented) {
		guard := func() string {
			r.Helper()
			return r.comments("status", "--porcelain").ok().rows("comments-guard", 2)
		}
		first := guard()
		r.review("abort").ok()
		r.start("whole")
		if second := guard(); first == "" || first == second {
			r.Fatalf("expected two guards, got %q and %q", first, second)
		}
		before := r.snapshot()
		r.comments("add", "--document", "local", "--text", "Old form.", "--expect-context", first, "--expect-document", "absent").
			fails(4, "error: comments context is stale")
		r.unchanged(before)
	})

	commentsIn(t, "comments cancelling the second destination keeps the first and leaves the second absent", func(r *commented) {
		r.add("local", "Keep the first destination.")
		r.refresh()
		before := r.snapshot()
		r.add("shared", "   ").prints("")
		r.absent(r.shared)
		r.unchanged(before)
	})
}
