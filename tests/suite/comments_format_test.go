package suite

import (
	"runtime"
	"strings"
	"testing"
)

// What renumbering, deleting and adding do to the bytes of a document.

// renumbers checks that renumbering turns one document into the other.
func renumbers(r *commented, document, from, to string) {
	r.Helper()
	path := r.document(document)
	r.write(path, from)
	r.comments("renumber", "--document", document).clean()
	r.file(path, to)
}

// renumbersFixture also checks that nothing else changes, and that doing it again
// changes nothing.
func renumbersFixture(r *commented, name string) {
	r.Helper()
	from, to := fixture(r.T, name+".md"), fixture(r.T, name+".expected.md")
	for _, document := range []string{"local", "shared"} {
		r.write(r.document(document), from)
		before := r.snapshot()
		renumbers(r, document, from, to)
		r.unchanged(before, "head", "branch", "refs", "config", "index", "raw-index", "staged", "unstaged", "worktree", "objects")
		renumbers(r, document, to, to)
	}
}

func TestCommentsBytes(t *testing.T) {
	for fixture, what := range map[string]string{
		"bom-crlf":    "UTF-8 BOM and CRLF",
		"mixed-eol":   "mixed EOL and literal CR",
		"no-final-lf": "missing final LF",
		"empty":       "an existing empty file",
	} {
		commentsWithLocal(t, "comments renumber preserves "+what, func(r *commented) { renumbersFixture(r, fixture) })
	}

	comments(t, "comments mutations preserve raw bytes in a gitdir containing a literal backslash", func(r *commented) {
		if runtime.GOOS == "windows" {
			r.Skip("Windows cannot name a directory with a literal backslash")
		}
		literal := r.tmp + `/work\tree`
		r.git("clone", "--quiet", "--no-local", "--branch", "main", r.work, literal)
		r.dir = literal
		r.git("branch", "feature/comments", "origin/feature/comments")
		r.git("config", "reviewworkflow.base", "main")
		r.start("whole")
		r.comments("init", "--document", "local").ok()
		r.refresh()
		renumbers(r, "local", "Preface\r\n\r\n## 8. First\r\nFirst body.\r\n## 9. Second\nKeep this.",
			"Preface\r\n\r\n## 1. First\r\nFirst body.\r\n## 2. Second\nKeep this.")
		r.comments("delete", "--document", "local", "--entry", "1").clean()
		r.file(r.local, "Preface\r\n\r\n## 2. Second\nKeep this.")
	})

	commentsWithLocal(t, "comments prose only document remains byte identical and counts zero", func(r *commented) {
		const prose = "# Prose\n\nA [link](https://example.invalid/).\n\n- A list.\n> A quote.\n### A heading.\nNo final LF"
		r.write(r.local, prose)
		before := r.snapshot()
		r.comments("renumber", "--document", "local").clean()
		r.file(r.local, prose)
		r.unchanged(before)
		r.equal(r.comments("status", "--porcelain").clean().rows("comments-count", 3), "0")
	})
}

func TestCommentsRenumber(t *testing.T) {
	for fixture, what := range map[string]string{
		"freeform":         "preserves freeform prose and repeated headings",
		"hundred":          "preserves all one hundred independent bodies",
		"fences-html":      "ignores fenced quoted indented and HTML headings",
		"paths-references": "preserves paths references and future keys",
		"open-fence":       "keeps an unclosed fence as code to EOF",
	} {
		commentsWithLocal(t, "comments renumber "+what, func(r *commented) { renumbersFixture(r, fixture) })
	}

	commentsWithLocal(t, "comments renumber rejects ambiguous HTML without rewriting any bytes", func(r *commented) {
		r.write(r.local, fixture(r.T, "open-html.md"))
		before := r.snapshot()
		r.comments("renumber", "--document", "local").
			fails(1, "error: comment boundaries could not be preserved; document unchanged")
		r.unchanged(before)
	})

	commentsWithLocal(t, "comments renumber does not create an absent document", func(r *commented) {
		before := r.snapshot()
		r.comments("renumber", "--document", "shared").fails(1, "error: comments document is absent")
		r.unchanged(before)
	})

	commentsWithLocal(t, "comments entries uses physical ordinal and heading line despite repeated numbers", func(r *commented) {
		r.write(r.local, "Preface\n\n## 9. First\nBody\n## 9. Second\n")
		before := r.snapshot()
		r.comments("entries", "--document", "local", "--porcelain").prints(
			"comments-document\t" + r.local + "\t" + r.context + "\tlocal\tpresent\t" + r.blob(r.local) +
				"\ncomment-entry\t1\t9\t3\tFirst\ncomment-body\t1\tBody\ncomment-entry\t2\t9\t5\tSecond")
		r.unchanged(before)
	})
}

func TestCommentsFences(t *testing.T) {
	// Only one heading of each document is a comment, for whoever reads it.
	check := func(name string, cases ...[2]string) {
		commentsWithLocal(t, "comments "+name, func(r *commented) {
			for _, c := range cases {
				renumbers(r, "local", c[0], c[1])
				listed := r.comments("entries", "--document", "local", "--porcelain").clean()
				r.equal(listed.rows("comment-entry", 2, 3, 5), "1\t1\tReal")
				r.equal(r.comments("status", "--porcelain").clean().rows("comments-count", 2, 3), r.local+"\t1")
				r.comments("add", "--document", "local", "--text", "Next.").ok()
				listed = r.comments("entries", "--document", "local", "--porcelain").clean()
				r.equal(listed.rows("comment-entry", 2, 3), "1\t1\n2\t2")
			}
		})
	}

	check("fence only closes with the same character and sufficient length", [2]string{
		"```` language\n## 9. Hidden\n```\n## 8. Still hidden\n~~~~\n## 7. Still hidden\n`````\n## 9. Real\n",
		"```` language\n## 9. Hidden\n```\n## 8. Still hidden\n~~~~\n## 7. Still hidden\n`````\n## 1. Real\n"})
	check("fence with trailing close text does not close the container", [2]string{
		"~~~\n## 9. Hidden\n~~~ trailing\n## 8. Still hidden\n~~~\n## 7. Real\n",
		"~~~\n## 9. Hidden\n~~~ trailing\n## 8. Still hidden\n~~~\n## 1. Real\n"})
	indented := [][2]string{{"    ~~~\n## 9. Real\n", "    ~~~\n## 1. Real\n"}}
	for _, indent := range []string{"", " ", "  ", "   "} {
		hidden := indent + "~~~\n## 9. Hidden\n" + indent + "~~~\n"
		indented = append(indented, [2]string{hidden + "## 9. Real\n", hidden + "## 1. Real\n"})
	}
	check("fence accepts zero through three leading spaces but not four", indented...)
	check("backtick in a backtick info string is not an opening fence", [2]string{
		"``` invalid`info\n## 9. Real\n", "``` invalid`info\n## 1. Real\n"})
	check("a tilde info string may have backticks", [2]string{
		"~~~ a`b\n## 9. Hidden\n~~~\n## 9. Real\n", "~~~ a`b\n## 9. Hidden\n~~~\n## 1. Real\n"})
	check("quoted fences and quoted headings do not hide the next real heading", [2]string{
		"> ```\n> ## 9. Quoted\n> ```\n## 9. Real\n", "> ```\n> ## 9. Quoted\n> ```\n## 1. Real\n"})
	check("closed HTML containers preserve headings inside as prose", [2]string{
		"<!--\n## 9. Hidden\n-->\n## 9. Real\n", "<!--\n## 9. Hidden\n-->\n## 1. Real\n"},
		[2]string{"<!--\n```\n-->\n## 9. Real\n", "<!--\n```\n-->\n## 1. Real\n"})
}

func TestCommentsRenumberErrors(t *testing.T) {
	const original, renumbered = "## 9. Question\nBody unchanged.\n", "## 1. Question\nBody unchanged.\n"
	test := func(name string, fn func(*commented)) {
		commentsWithLocal(t, "comments renumber "+name, func(r *commented) {
			r.write(r.local, original)
			fn(r)
		})
	}

	test("failed candidate copy retains original and recoverable candidate", func(r *commented) {
		r.inject("cp", r.local+".candidate.*", "fail")
		r.comments("renumber", "--document", "local").failsWith(1, "could not write comments candidate:")
		r.file(r.local, original)
		r.present(r.injected())
		r.absent(r.shared)
	})

	test("failed replacement retains original and complete candidate", func(r *commented) {
		r.inject("mv", r.local, "fail")
		res := r.comments("renumber", "--document", "local").
			failsWith(1, "could not replace comments document; candidate preserved at ")
		r.injected()
		r.file(r.local, original)
		r.file(after(res.err(), "candidate preserved at "), renumbered)
		r.absent(r.shared)
	})

	test("unreadable bytes fail before any replacement and keep the other destination absent", func(r *commented) {
		r.inject("cat", r.local, "fail")
		res := r.comments("renumber", "--document", "local").failsWith(1, "error: could not read "+r.local)
		if !strings.HasSuffix(res.err(), "error: could not read "+r.local) {
			res.report("expected the error at the end")
		}
		r.injected()
		r.file(r.local, original)
		r.absent(r.shared)
	})

	test("preserves duplicate incomplete and missing historical metadata as raw bytes", func(r *commented) {
		for _, metadata := range []string{"base " + r.base, "head-path sample.txt\nside head\nstart 2", "head-path future%2Ffile.txt"} {
			body := ". Question\n<!-- git-review-comment v1\nbase 1111111111111111111111111111111111111111\nhead " +
				r.tip + "\n" + metadata + "\n-->\nBody unchanged.\n"
			renumbers(r, "local", "## 9"+body, "## 1"+body)
			r.equal(r.comments("entries", "--document", "local", "--porcelain").clean().rows("comment-diagnostic", 3), "metadata")
		}
	})

	test("detects an external edit before replacement and preserves its complete candidate", func(r *commented) {
		r.inject("cp", r.local+".candidate.*", "barrier")
		writer := r.begin("comments", "renumber", "--document", "local")
		r.arrived()
		r.write(r.local, "External editor owns these bytes now.\n")
		r.resume()
		staleCandidate(r, writer.wait())
		r.file(r.local, "External editor owns these bytes now.\n")
		r.file(r.injected(), renumbered)
		r.absent(r.shared)
	})
}

// after is the text that follows the last occurrence of mark.
func after(text, mark string) string {
	if i := strings.LastIndex(text, mark); i >= 0 {
		return text[i+len(mark):]
	}
	return ""
}

// staleCandidate: the command noticed that someone else wrote the document.
func staleCandidate(r *commented, res *result) {
	r.Helper()
	const message = "error: comments document is stale; candidate preserved at "
	res.failsWith(4, message)
	if !strings.HasPrefix(res.stderr, message) {
		res.report("expected only the stale error")
	}
}

func TestCommentsDeleteEntry(t *testing.T) {
	test := func(name string, fn func(*commented)) {
		commentsIn(t, "comments "+name, func(r *commented) {
			r.add("local", "First")
			r.add("shared", "Keep shared")
			r.refresh()
			fn(r)
		})
	}
	drop := func(r *commented, document, entry string, args ...string) *result {
		r.Helper()
		return r.comments(append([]string{"delete", "--document", document, "--entry", entry}, args...)...)
	}

	test("delete entry preserves duplicate numbers metadata fences and bytes of other entries", func(r *commented) {
		const first = "\ufeffPreface\r\n\r\n## 9. First\r\n<!-- git-review-comment v1\r\n-->\r\nKeep first\r\n\r\n"
		const last = "## 42. Last\r\nKeep last"
		r.write(r.local, first+"## 9. Remove\nBody\n```md\n## 8. Fenced heading\n```\n<!-- hidden\n## 6. Hidden heading\n-->\n\n"+last)
		shared, status := r.read(r.shared), r.git("status", "--porcelain")
		drop(r, "local", "2", "--expect-document", r.blob(r.local)).prints("Deleted local comment entry 2.")
		r.file(r.local, first+last)
		r.file(r.shared, shared)
		r.equal(r.git("status", "--porcelain"), status)
		r.equal(r.comments("entries", "--document", "local", "--porcelain").clean().rows("comment-entry", 2, 3), "1\t9\n2\t42")
	})

	test("delete first and last entries keeps document BOM and does not remove document", func(r *commented) {
		r.write(r.local, "\ufeff## 8. First\r\nGone\r\n## 17. Last\nKeep")
		drop(r, "local", "1").clean()
		r.file(r.local, "\ufeff## 17. Last\nKeep")
		drop(r, "local", "1").clean()
		r.file(r.local, "\ufeff")
	})

	test("delete entry rejects invalid missing and out of range ordinals without changes", func(r *commented) {
		before := r.snapshot()
		for _, ordinal := range []string{"0", "-1", "bogus"} {
			drop(r, "local", ordinal).fails(1, "error: --entry requires a positive physical ordinal")
			r.unchanged(before)
		}
		for _, ordinal := range []string{"2", "999999999999999999999999"} {
			drop(r, "local", ordinal).fails(1, "error: comment entry not found")
			r.unchanged(before)
		}
	})

	test("delete entry rejects stale documents and contexts without changes", func(r *commented) {
		revision := r.blob(r.local)
		r.appendTo(r.local, "\nExternal change\n")
		before := r.snapshot()
		drop(r, "local", "1", "--expect-document", revision).fails(4, "error: comments document is stale")
		r.unchanged(before)
		drop(r, "local", "1", "--expect-context", contextOne).fails(4, "error: comments context is stale")
		r.unchanged(before)
	})

	test("delete entry refuses ambiguous containers without changing documents", func(r *commented) {
		r.write(r.local, "## 1. First\nText\n## 2. Second\n```md\nUnclosed\n")
		before := r.snapshot()
		drop(r, "local", "1").fails(1, "error: comment boundaries could not be preserved; document unchanged")
		r.unchanged(before)
	})

	test("delivered Shared is readable and deletion requires a review", func(r *commented) {
		r.review("finish").ok()
		delivered := r.read(".review/comments.md")
		drop(r, "shared", "1", "--context", r.context).fails(2, "error: repository Shared can only be changed inside a review")
		r.file(".review/comments.md", delivered)
		r.equal(r.comments("entries", "--document", "shared", "--context", r.context, "--porcelain").clean().count("comment-entry"), 1)
	})

	test("delete entry retains complete candidate on failed publication", func(r *commented) {
		const original = "## 7. First\nRemove\n## 42. Last\r\nKeep"
		r.write(r.local, original)
		r.inject("mv", r.local, "fail")
		res := drop(r, "local", "1").failsWith(1, "could not replace comments document; candidate preserved at ")
		r.file(r.local, original)
		r.file(after(res.err(), "candidate preserved at "), "## 42. Last\r\nKeep")
	})

	test("delete entry refuses a concurrent editor and keeps recoverable deletion", func(r *commented) {
		r.write(r.local, "## 7. First\nRemove\n## 42. Last\nKeep\n")
		r.inject("cp", "*/local.md.candidate.*", "barrier")
		writer := r.begin("comments", "delete", "--document", "local", "--entry", "1")
		r.arrived()
		r.write(r.local, "External edit\n")
		r.resume()
		staleCandidate(r, writer.wait())
		r.file(r.local, "External edit\n")
		r.file(r.injected(), "## 42. Last\nKeep\n")
		r.absent(r.git("rev-parse", "--absolute-git-dir") + "/review-comments/locks/" + r.context + ".lock")
	})

	test("delete entry keeps pending Shared delivery and prepares only remaining entries", func(r *commented) {
		r.add("shared", "Keep this second entry")
		r.inject("mv", "*/.review/comments.md", "fail")
		res := r.review("finish").exits(1)
		r.contains(res.stderr, "code was extracted but Shared comments could not be prepared")
		r.absent(".review/comments.md")
		drop(r, "shared", "1", "--context", r.context).prints("Deleted shared comment entry 1.")
		r.equal(r.comments("status", "--porcelain", "--context", r.context).clean().rows("comments-delivery", 3), "pending")
		r.comments("prepare", "--context", r.context).clean()
		delivered := r.read(".review/comments.md")
		r.equal(lines(delivered, "## "), "## 2. General")
		r.contains(delivered, "\nKeep this second entry\n")
		r.lacks(delivered, "Keep shared")
	})
}

func TestCommentsDelete(t *testing.T) {
	test := func(name string, fn func(*commented)) {
		commentsIn(t, "comments delete "+name, func(r *commented) {
			r.add("local", "Private note.")
			r.add("shared", "Shared note.")
			r.refresh()
			fn(r)
		})
	}

	test("removes only the chosen active document and permits adding it again", func(r *commented) {
		shared, status := r.read(r.shared), r.git("status", "--porcelain")
		r.comments("delete", "--document", "local").prints("Deleted local comments.")
		r.absent(r.local)
		r.file(r.shared, shared)
		r.equal(r.git("status", "--porcelain"), status)
		r.add("local", "New private note.")
		r.present(r.local)
		r.equal(r.comments("entries", "--document", "local", "--porcelain").ok().count("comment-entry"), 1)
	})

	test("stale revision preserves both documents", func(r *commented) {
		revision, shared := r.blob(r.local), r.read(r.shared)
		r.appendTo(r.local, "\nChanged after confirmation.\n")
		local := r.read(r.local)
		r.comments("delete", "--document", "local", "--expect-document", revision).fails(4, "error: comments document is stale")
		r.file(r.local, local)
		r.file(r.shared, shared)
	})

	test("rejects a stale session guard without deleting prose", func(r *commented) {
		local := r.read(r.local)
		r.comments("delete", "--document", "local", "--expect-context", contextOne).fails(4, "error: comments context is stale")
		r.file(r.local, local)
		r.present(r.shared)
	})

	test("removes retained results after finish without changing delivery", func(r *commented) {
		r.review("finish").ok()
		retained := documentPath(r.comments("status", "--porcelain", "--context", r.context).ok(), "local")
		r.present(retained)
		r.comments("delete", "--document", "local", "--context", r.context).prints("Deleted local comments.")
		r.absent(retained)
		r.present(".review/comments.md")
	})
}

func TestCommentsAddBoundaries(t *testing.T) {
	commentsWithLocal(t, "comments add rejects open fence or HTML without changing original or another document", func(r *commented) {
		for _, name := range []string{"open-fence", "open-html"} {
			r.write(r.local, fixture(r.T, name+".md"))
			before := r.snapshot()
			r.comments("add", "--document", "local", "--text", "Visible question.").
				fails(1, "error: close the open code fence or HTML comment before adding a comment")
			r.unchanged(before)
		}
	})

	commentsWithLocal(t, "comments add numbers after the highest, in whatever order they are", func(r *commented) {
		r.write(r.local, "# Comments\n\n## 10. First\n\nOne.\n\n## 9. Second\n\nTwo.\n")
		r.add("local", "Third.")
		r.equal(r.comments("entries", "--document", "local", "--porcelain").clean().rows("comment-entry", 2, 3), "1\t10\n2\t9\n3\t11")
	})

	commentsWithLocal(t, "comments input reserved heading must be fenced and exactly one block is added", func(r *commented) {
		before := r.snapshot()
		r.comments("add", "--document", "local", "--text", "Question\n## 88. example").
			fails(1, "error: fence or quote reserved headings and close code or HTML containers in the comment text")
		r.unchanged(before)
		r.add("local", "Question\n~~~md\n## 88. example\n~~~")
		r.equal(r.refresh().rows("comments-count", 3), "1")
	})
}

func TestCommentsInput(t *testing.T) {
	commentsIn(t, "comments explicit empty or whitespace input cancels without creating storage", func(r *commented) {
		before := r.snapshot()
		for _, text := range []string{"", "   ", "\n\t\r\n"} {
			r.add("shared", text).prints("")
			r.unchanged(before)
		}
	})

	commentsIn(t, "comments stdin is UTF-8 multiline data and never shell code", func(r *commented) {
		const body = "¿Por qué?\n$(touch EXECUTED) `touch EXECUTED` \"quotes\"\n"
		r.reviewIn(body, "comments", "add", "--document", "local", "--stdin").clean()
		status := r.refresh()
		if !strings.HasSuffix(r.read(r.local), "\n"+body) {
			r.Fatalf("the body is not what was typed: %q", r.read(r.local))
		}
		r.absent("EXECUTED")
		r.lacks(status.stdout, "touch EXECUTED")
	})

	commentsIn(t, "comments configured Git editor accepts command arguments and spaced paths", func(r *commented) {
		r.script(r.tmp+"/editor dir/compose", "#!/bin/sh\nset -eu\n[ \"$1\" = '--compose' ]\nprintf 'Editor text.\\n' >\"$2\"\n")
		r.setenv("GIT_EDITOR", "'"+r.tmp+"/editor dir/compose' --compose")
		r.comments("add", "--document", "shared").clean()
		r.refresh()
		if !strings.HasSuffix(r.read(r.shared), "\nEditor text.\n") {
			r.Fatalf("unexpected comment: %q", r.read(r.shared))
		}
	})

	commentsIn(t, "comments editor cancellation or failure preserves the session without a document", func(r *commented) {
		before := r.snapshot()
		r.setenv("GIT_EDITOR", "true")
		r.comments("add", "--document", "shared").prints("")
		r.unchanged(before)
		r.setenv("GIT_EDITOR", "false")
		r.comments("add", "--document", "shared").fails(1, "error: comment could not be composed with the configured editor")
		r.unchanged(before)
	})
}

func TestCommentsZeroEntries(t *testing.T) {
	commentsIn(t, "comments chosen Shared with only a preamble is delivered without inventing an entry or a code commit", func(r *commented) {
		r.comments("init", "--document", "shared").ok()
		status := r.refresh()
		preamble := "# Comments\n\n<!-- git-review-comments v1\ncontext " + r.context + "\n-->\n"
		r.file(r.shared, preamble)
		r.equal(status.rows("comments-count", 3), "0")
		r.review("finish").ok()
		r.equal(r.git("rev-parse", "HEAD"), r.tip)
		r.equal(r.git("diff", "--cached", "--name-only"), ".review/comments.md")
		r.file(".review/comments.md", preamble)
	})
}
