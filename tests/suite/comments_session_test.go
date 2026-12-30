package suite

import (
	"regexp"
	"strings"
	"testing"
)

// Which context a review continues, what it lets you write and what it keeps when
// it closes.

func TestCommentsContext(t *testing.T) {
	const marker = "<!-- git-review-comments v1\ncontext " + contextOne + "\n-->"
	identity := func(r *commented, want string) *result {
		r.Helper()
		before := r.snapshot()
		res := r.comments("status", "--porcelain").clean()
		r.equal(res.rows("comments-identity", 2), want)
		r.unchanged(before)
		return res
	}
	// onSource commits on feature/comments, which then has another tip.
	onSource := func(r *commented, change func()) {
		r.Helper()
		r.git("switch", "--quiet", "feature/comments")
		change()
		r.git("add", "--all")
		r.git("commit", "--quiet", "-m", "update")
		r.tip = r.git("rev-parse", "HEAD")
		r.git("switch", "--quiet", "main")
	}
	sourceDocument := func(r *commented, body string) {
		r.Helper()
		onSource(r, func() { r.write(".review/comments.md", body+"\n") })
	}
	third := func(r *commented) func() { return func() { r.appendTo("sample.txt", "third change\n") } }

	comments(t, "comments identity accepts a portable marker owned by the full range", func(r *commented) {
		sourceDocument(r, marker)
		r.start("whole")
		r.equal(identity(r, "resolved").rows("comments-candidate"), "")
	})

	comments(t, "comments identity manual changed document seeds a fresh context without losing source", func(r *commented) {
		sourceDocument(r, "## 9. Manual question")
		r.start("whole")
		identity(r, "resolved")
		r.equal(r.git("show", r.tip+":.review/comments.md"), "## 9. Manual question")
	})

	comments(t, "comments identity inherited marker does not continue a completed context", func(r *commented) {
		sourceDocument(r, marker)
		r.writeContext(contextOne)
		r.git("merge", "--quiet", "--ff-only", "feature/comments")
		onSource(r, third(r))
		r.start("whole")
		identity(r, "fresh")
	})

	comments(t, "comments identity continues a unique ancestor from the same source and target", func(r *commented) {
		r.writeContext(contextOne)
		onSource(r, third(r))
		r.start("whole")
		r.equal(identity(r, "resolved").rows("comments-context", 2), contextOne)
	})

	comments(t, "comments identity incompatible lineage requires explicit selection with candidates", func(r *commented) {
		r.writeContext(contextOne)
		onSource(r, func() {
			r.git("reset", "--hard", "--quiet", r.base)
			r.write("sample.txt", "rewritten\n")
		})
		r.start("whole")
		r.equal(identity(r, "ambiguous").rows("comments-candidate", 2), contextOne)
	})

	commentsIn(t, "comments identity missing full base is ambiguous even with a valid delta lower", func(r *commented) {
		r.git("config", "branch.review/feature/comments.reviewbase", "missing-base")
		identity(r, "fresh")
		r.git("config", "--unset", "branch.review/feature/comments.reviewbasecommit")
		identity(r, "ambiguous")
	})

	comments(t, "comments identity uses full range rather than from or delta lower", func(r *commented) {
		sourceDocument(r, marker)
		lower := r.tip
		onSource(r, third(r))
		r.review("start", "--offline", "--no-walk", "--from", lower, "feature/comments").ok()
		identity(r, "resolved")
	})

	comments(t, "comments identity uses the full range when document predates the delta lower", func(r *commented) {
		sourceDocument(r, marker)
		r.git("config", "reviewworkflowlocal.feature/comments.reviewed", r.tip)
		onSource(r, third(r))
		r.review("start", "--offline", "--no-walk", "--delta", "feature/comments").ok()
		identity(r, "resolved")
	})

	comments(t, "comments identity portable marker conflicting with local continuity is ambiguous", func(r *commented) {
		r.writeContext(contextTwo)
		sourceDocument(r, marker)
		r.start("whole")
		identity(r, "ambiguous")
	})

	comments(t, "comments identity compare matches exact resolved endpoints only", func(r *commented) {
		r.writeContextOf(contextOne, "compare")
		r.writeResult()
		r.start("compare")
		identity(r, "resolved")
	})

	comments(t, "comments identity compare never joins a different pair by source name", func(r *commented) {
		r.writeContextOf(contextOne, "compare")
		r.writeResult()
		onSource(r, third(r))
		r.start("compare")
		identity(r, "fresh")
	})

	comments(t, "comments identity multiple compatible contexts require a choice", func(r *commented) {
		r.writeContext(contextOne)
		r.writeContext(contextTwo)
		r.start("whole")
		r.equal(identity(r, "ambiguous").rows("comments-candidate", 2), contextOne+"\n"+contextTwo)
	})

	comments(t, "comments identity ignores example document markers inside fenced preamble", func(r *commented) {
		sourceDocument(r, "~~~md\n"+marker+"\n~~~\n## 1. Manual")
		r.start("whole")
		res := identity(r, "resolved")
		if res.rows("comments-context", 2) == contextOne {
			res.report("expected a context of its own")
		}
	})

	comments(t, "comments identity does not interpret an unknown portable document version", func(r *commented) {
		sourceDocument(r, strings.Replace(marker, "v1", "v2", 1))
		r.start("whole")
		identity(r, "ambiguous")
	})

	comments(t, "comments identity uses the last retained tip when base integrates only an earlier pass", func(r *commented) {
		earlier := r.tip
		r.writeContext(contextOne)
		onSource(r, third(r))
		r.start("whole")
		r.add("local", "Review the newer tip.")
		r.review("finish").ok()
		r.review("clean", "--keep-fixes", "feature/comments").ok()
		r.git("switch", "--quiet", "main")
		r.git("merge", "--quiet", "--ff-only", earlier)
		r.start("whole")
		r.equal(identity(r, "resolved").rows("comments-context", 2), contextOne)
	})
}

func TestCommentsAtomic(t *testing.T) {
	// Closing a comparison publishes its two documents as one generation. Whatever
	// step fails, the result people already had stays whole, the review stays open
	// and the next attempt publishes the complete pair.
	type closing struct {
		*commented
		results, previous string
		kept              string
		// want is what each document should be in the next generation.
		want map[string]string
	}
	const absent = "\x00absent"
	test := func(name string, fn func(*closing)) {
		comments(t, "comments "+name, func(r *commented) {
			r.start("compare")
			r.add("local", "Old local.")
			r.refresh()
			r.write(r.shared, "## 1. Legacy Shared\n\nOld shared.\n")
			r.review("abort").ok()
			r.refresh()
			c := &closing{commented: r}
			c.results = r.git("rev-parse", "--absolute-git-dir") + "/review-comments/results/" + r.context
			c.previous = strings.TrimSpace(r.read(c.results + "/current"))
			c.kept = inventory(c.results + "/" + c.previous)
			r.start("compare")
			// The first note of this comparison gives it documents of its own.
			r.add("local", "New local.", "--context", r.context)
			r.refresh()
			fn(c)
		})
	}
	prepare := func(c *closing, state string) {
		c.Helper()
		bodies := map[string]string{"empty": "", "present": "new\n"}
		c.want = map[string]string{}
		for _, document := range []string{"local", "shared"} {
			if state == "absent" {
				c.remove(c.document(document))
				c.want[document] = absent
				continue
			}
			c.want[document] = bodies[state]
			if state == "present" {
				c.want[document] = document + " " + bodies[state]
			}
			c.write(c.document(document), c.want[document])
		}
	}
	keepsPrevious := func(c *closing) {
		c.Helper()
		c.file(c.results+"/current", c.previous+"\n")
		c.equal(inventory(c.results+"/"+c.previous), c.kept)
		c.equal(c.git("symbolic-ref", "--short", "HEAD"), "review/feature/comments")
	}
	publishes := func(c *closing) {
		c.Helper()
		c.review("abort").clean()
		generation := strings.TrimSpace(c.read(c.results + "/current"))
		if !regexp.MustCompile(`^[0-9a-f]{40,64}$`).MatchString(generation) || generation == c.previous {
			c.Fatalf("expected a new generation, got %q", generation)
		}
		manifest := "\n" + c.read(c.results+"/"+generation+"/manifest")
		c.contains(manifest, "\ncontext\t"+c.context+"\n")
		for document, want := range c.want {
			path := c.results + "/" + generation + "/" + document + ".md"
			if want == absent {
				c.absent(path)
				c.contains(manifest, "\n"+document+"\tabsent\n")
			} else {
				c.file(path, want)
				c.contains(manifest, "\n"+document+"\tpresent\n")
			}
		}
	}

	for state, name := range map[string]string{
		"absent":  "generations publish absent documents as absent",
		"empty":   "generations publish empty documents as empty",
		"present": "generations publish both documents",
	} {
		test(name, func(c *closing) {
			prepare(c, state)
			publishes(c)
		})
	}

	for _, fault := range []struct{ name, state, operation, pattern, message string }{
		{"generation creation failure preserves the previous pair and retries", "present", "mktemp", "*/.generation.*", "could not create comments generation"},
		{"generations fail the Local copy and retain the previous generation", "present", "cp", "*/local.md", "could not copy comments document: local"},
		{"generations fail the Shared copy and retain the previous generation", "present", "cp", "*/shared.md", "could not copy comments document: shared"},
		{"generations reject a failed manifest publish and retry the complete pair", "present", "mv", "*/manifest", "could not publish comments generation manifest"},
		{"pointer creation failure preserves the previous pair and retries", "present", "mktemp", "*/current.candidate.*", "could not create comments generation pointer"},
		{"generations failed current rename never exposes a mixed pair and retry succeeds", "present", "mv", "*/current", "could not publish comments generation pointer"},
		{"generation failure preserves the previous pair when documents were removed", "absent", "mv", "*/current", "could not publish comments generation pointer"},
		{"generation failure preserves the previous pair when documents were emptied", "empty", "mv", "*/current", "could not publish comments generation pointer"},
	} {
		test(fault.name, func(c *closing) {
			prepare(c, fault.state)
			c.inject(fault.operation, fault.pattern, "fail")
			c.review("abort").failsWith(1, "error: "+fault.message)
			c.injected()
			keepsPrevious(c)
			publishes(c)
		})
	}

	test("generations detect an edit made while copying without changing current", func(c *closing) {
		prepare(c, "present")
		c.inject("mv", "*/manifest", "barrier")
		closing := c.begin("abort")
		c.arrived()
		c.appendTo(c.local, "typed while closing\n")
		c.resume()
		res := closing.wait()
		if res.status == 0 {
			res.report("expected a failure")
		}
		res.fails(res.status, "error: comments document is stale")
		keepsPrevious(c)
		c.want["local"] += "typed while closing\n"
		c.file(c.local, c.want["local"])
		publishes(c)
	})

	test("generations do not let the rename follow a directory named current", func(c *closing) {
		c.remove(c.results + "/current")
		c.mkdir(c.results + "/current")
		res := c.review("abort").failsWith(1, "error: unsafe comments path: ")
		if !strings.HasPrefix(res.stderr, "error: ") || !strings.HasSuffix(res.err(), "current") {
			res.report("expected the error first")
		}
		c.equal(c.names(c.results+"/current"), "")
		c.equal(c.git("symbolic-ref", "--short", "HEAD"), "review/feature/comments")
	})
}

func TestCommentsClean(t *testing.T) {
	for mode, state := range map[string]string{"whole": "absent", "walk": "empty", "step": "present"} {
		article := map[string]string{"absent": "an ", "empty": "an ", "present": "a "}[state]
		comments(t, "comments incomplete "+mode+" clean preserves "+article+state+" retained baseline", func(r *commented) {
			intact := r.writeBaseline(state)
			r.start(mode)
			r.add("local", "New private preparation.")
			r.add("shared", "New shared preparation.")
			r.refresh()
			r.git("switch", "--quiet", "--discard-changes", "main")
			r.review("clean", "feature/comments").ok()
			r.absent(r.local)
			r.absent(r.shared)
			r.equal(r.git("for-each-ref", "refs/heads/review/"), "")
			intact()
			r.absent(".review/comments.md")
		})
	}

	commentsIn(t, "comments completed clean preserves later retained edits instead of republishing the old session", func(r *commented) {
		r.add("local", "First observation.")
		r.review("finish").ok()
		r.refresh()
		r.appendTo(r.local, "\nEdited retained result after finish.\n")
		edited := r.read(r.local)
		r.git("switch", "--quiet", "main")
		r.review("clean", "feature/comments").ok()
		r.refresh()
		r.file(r.local, edited)
		r.absent(r.shared)
	})

	commentsIn(t, "comments fixes only cleanup and forgetting delta leave all prose untouched", func(r *commented) {
		r.add("local", "Retained private observation.")
		r.review("finish").ok()
		r.refresh()
		storage := r.git("rev-parse", "--absolute-git-dir") + "/review-comments"
		before := inventory(storage)
		r.git("switch", "--quiet", "main")
		r.review("clean", "--fixes-only", "feature/comments").ok()
		r.review("forget", "--delta", "feature/comments").ok()
		r.equal(inventory(storage), before)
		r.git("rev-parse", "--verify", "refs/heads/review/feature/comments")
		r.equal(r.git("for-each-ref", "refs/heads/review-fixes/"), "")
	})

	commentsIn(t, "comments clean publishes the result that a finish could not", func(r *commented) {
		r.add("local", "Unpublished observation.")
		r.refresh()
		local := r.read(r.local)
		r.inject("mktemp", "*/current.candidate.*", "fail")
		r.contains(r.review("finish").exits(1).stderr, "comments results could not be retained")
		r.git("switch", "--quiet", "main")
		r.review("clean", "feature/comments").ok()
		r.refresh()
		r.file(r.local, local)
	})
}

func TestCommentsCapabilities(t *testing.T) {
	capabilities := func(r *commented) string {
		r.Helper()
		return r.comments("status", "--porcelain").clean().rows("comments-capability", 2, 3)
	}
	const localOnly = "init\tlocal\nadd\tlocal"
	const both = "init\tlocal\ninit\tshared\nadd\tlocal\nadd\tshared"
	const refused = "error: shared comments cannot be created in this session"

	comments(t, "comments capture capabilities exist before context creation and queries have no effects", func(r *commented) {
		for _, mode := range []string{"whole", "step", "walk", "compare"} {
			r.start(mode)
			before := r.snapshot()
			want := both
			if mode == "compare" {
				want = localOnly
			}
			r.equal(capabilities(r), want)
			r.unchanged(before)
			r.review("abort").ok()
		}
	})

	comments(t, "comments compare rejects Shared init and add before composing or materializing", func(r *commented) {
		r.start("compare")
		r.setenv("GIT_EDITOR", "false")
		before := r.snapshot()
		for _, operation := range []string{"init", "add"} {
			r.comments(operation, "--document", "shared").fails(2, refused)
			r.unchanged(before)
		}
		r.contains(r.read(r.add("local", "Comparison note.").out()), "\nComparison note.\n")
		r.refresh()
		r.absent(r.shared)
		before = r.snapshot()
		r.comments("add", "--document", "shared", "--text", "Rejected.").fails(2, refused)
		r.unchanged(before)
	})

	comments(t, "comments status says to a person what it says to a client", func(r *commented) {
		r.comments("status").clean().prints("No comments context yet.")
		r.start("whole")
		r.add("local", "First note.")
		r.add("local", "Second note.")
		r.refresh()
		r.write(r.shared, "## 1. Question\n<!-- git-review-comment v9\n-->\nWhy?\n")
		r.comments("status").clean().prints("Comments context selected.\n" +
			"Context: " + r.context + " (review, active)\n" +
			"local: present — " + r.local + "\nEntries: 2\n" +
			"shared: present — " + r.shared + "\nEntries: 1\nComment location metadata is incomplete or invalid.")
	})

	comments(t, "comments outside a session offers no capture destination", func(r *commented) {
		before := r.snapshot()
		r.equal(capabilities(r), "")
		r.unchanged(before)
	})

	comments(t, "comments compare automatically retains latest Local bytes on abort without saving code", func(r *commented) {
		r.start("compare")
		r.add("local", "First note.")
		r.refresh()
		context, path := r.context, r.local
		r.appendTo(path, "\nEdited directly in the Markdown editor.\n")
		local := r.read(path)
		r.appendTo("sample.txt", "\nDisposable code edit.\n")
		r.review("abort").clean()
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), "main")
		r.equal(r.git("status", "--porcelain"), "")
		r.absent(path)
		r.refresh()
		r.equal(r.context, context)
		r.file(r.local, local)
		r.absent(r.shared)
		r.equal(capabilities(r), "")
		r.contains(r.comments("entries", "--document", "local", "--context", context, "--porcelain").ok().stdout,
			"Edited directly in the Markdown editor.")
	})

	comments(t, "comments compare failed automatic retention leaves the session and code recoverable", func(r *commented) {
		r.start("compare")
		r.add("local", "Keep this note.")
		r.refresh()
		branch, local := r.git("symbolic-ref", "--short", "HEAD"), r.read(r.local)
		r.inject("mv", "*/current", "fail")
		r.contains(r.review("abort").exits(1).stderr, "could not publish comments generation pointer")
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), branch)
		r.file(r.local, local)
	})

	comments(t, "comments clean retains inactive compare notes automatically", func(r *commented) {
		r.start("compare")
		r.add("local", "Keep after cleaning.")
		r.refresh()
		context, path, local := r.context, r.local, r.read(r.local)
		r.git("switch", "--quiet", "--discard-changes", "main")
		r.review("clean", "feature/comments").ok()
		r.absent(path)
		r.equal(r.git("for-each-ref", "refs/heads/review/"), "")
		r.refresh()
		r.equal(r.context, context)
		r.file(r.local, local)
		r.equal(r.git("status", "--porcelain"), "")
	})
}

func TestCommentsCli(t *testing.T) {
	subcommands := []string{"status", "init", "add", "delete", "renumber", "entries", "diff", "save", "prepare"}

	comments(t, "comments all nine subcommands have help and reject unknown repeated or surplus arguments", func(r *commented) {
		for _, command := range subcommands {
			help := r.comments(command, "-h").clean()
			if !strings.HasPrefix(help.stdout, "usage: git review comments ") {
				help.report("expected the usage")
			}
			r.comments(command, "--unknown").fails(1, "error: unexpected comments argument: --unknown")
			r.comments(command, "--", "extra").fails(1, "error: unexpected comments argument: extra")
		}
	})

	commentsIn(t, "comments capture requires destination on every invocation and rejects incompatible options", func(r *commented) {
		before := r.snapshot()
		r.comments("add", "--text", "test").fails(1, "error: --document requires local or shared")
		r.comments("add", "--document", "local", "--text", "test", "--stdin").fails(1, "error: --text and --stdin are mutually exclusive")
		r.comments("init", "--document", "local", "--document", "shared").fails(1, "error: repeated --document")
		r.comments("init", "--document").fails(1, "error: --document requires a value")
		r.comments("init", "--document", "local", "--new-context", "--use-context", contextOne).fails(1, "error: context options are mutually exclusive")
		r.unchanged(before)
	})

	commentsIn(t, "comments option values may start with a dash and terminator rejects later options", func(r *commented) {
		r.comments("add", "--document", "local", "--text", "--literal", "--").clean()
		r.refresh()
		if !strings.HasSuffix(r.read(r.local), "\n--literal\n") {
			r.Fatalf("unexpected comment: %q", r.read(r.local))
		}
		before := r.snapshot()
		r.comments("status", "--", "--porcelain").fails(1, "error: unexpected comments argument: --porcelain")
		r.unchanged(before)
	})

	commentsIn(t, "comments empty option values are rejected except deliberate empty text cancellation", func(r *commented) {
		before := r.snapshot()
		for _, option := range []string{"--path", "--side", "--base", "--head", "--start-line", "--start-column", "--end-column", "--expect-context", "--expect-document"} {
			r.comments("add", "--document", "local", "--text", "Why?", option, "").fails(1, "error: "+option+" requires a nonempty value")
		}
		r.add("local", "").prints("")
		r.unchanged(before)
	})

	comments(t, "comments every handler rejects a repeated flag and a missing value before testing session scope", func(r *commented) {
		before := r.snapshot()
		for _, command := range subcommands {
			repeated, value, missing := "--document", "local", "--document"
			switch command {
			case "status", "prepare":
				repeated, value, missing = "--porcelain", "", "--context"
			case "entries":
				repeated, value = "--porcelain", ""
			case "diff":
				repeated, value, missing = "--porcelain", "", "--entry"
			case "save":
				repeated, value, missing = "--expect-local", "absent", "--expect-local"
			}
			args := []string{command, repeated, value, repeated, value}
			if value == "" {
				args = []string{command, repeated, repeated}
			}
			r.comments(args...).fails(1, "error: repeated "+repeated)
			r.comments(command, missing).fails(1, "error: "+missing+" requires a value")
		}
		r.unchanged(before)
	})

	comments(t, "comments ambiguous init and add require explicit context selection without changing preparation", func(r *commented) {
		r.writeContext(contextOne)
		r.writeContext(contextTwo)
		r.start("whole")
		before := r.snapshot()
		const choose = "error: choose --new-context or --use-context before writing comments"
		r.comments("init", "--document", "local").fails(1, choose)
		r.comments("add", "--document", "shared", "--text", "Keep the selection explicit.").fails(1, choose)
		r.unchanged(before)
	})
}

func TestCommentsAdd(t *testing.T) {
	commentsIn(t, "comments add porcelain returns both review guards and the current Comments report", func(r *commented) {
		reviewGuard := func() string {
			r.Helper()
			guard := r.review("status", "--porcelain").ok().rows("guard", 2)
			if guard == "" {
				r.Fatal("expected a guard")
			}
			return guard
		}
		for i, text := range []string{"First Local note.", "Second Local note."} {
			before := reviewGuard()
			guard := r.comments("status", "--porcelain").ok().rows("comments-guard", 2)
			reply := r.reviewIn(text+"\n", "comments", "add", "--document", "local", "--stdin", "--expect-context", guard, "--porcelain").clean()
			after := reviewGuard()
			body, ok := strings.CutPrefix(reply.stdout, "comments-add-result\t1\t"+before+"\t"+after+"\n")
			if ok {
				body, ok = strings.CutSuffix(body, "comments-add-result-end\t1\n")
			}
			if !ok {
				reply.report("expected the reply between both guards and its end")
			}
			if i == 0 && before == after || i == 1 && before != after {
				r.Fatalf("the first comment changes the guard and the second does not: %s, %s", before, after)
			}
			r.equal(r.comments("status", "--porcelain").ok().stdout, body)
			r.contains(body, "comments-add-reply\t1")
			r.refresh()
			if !strings.HasSuffix(r.read(r.local), "\n"+text+"\n") {
				r.Fatalf("unexpected comment: %q", r.read(r.local))
			}
		}
	})

	for _, mode := range []string{"whole", "walk", "step"} {
		comments(t, "comments capture Local Shared Local stays independent in whole walk and step: "+mode, func(r *commented) {
			r.start(mode)
			before := r.snapshot()
			r.add("local", "Private first.")
			r.refresh()
			r.absent(r.shared)
			local := r.read(r.local)
			r.add("shared", "Shared second.")
			r.file(r.local, local)
			shared := r.read(r.shared)
			r.add("local", "Private third.")
			r.file(r.shared, shared)
			r.equal(r.refresh().rows("comments-count", 3), "2\n1")
			r.equal(lines(r.read(r.local), "Private "), "Private first.\nPrivate third.")
			r.equal(lines(r.read(r.shared), "Shared "), "Shared second.")
			r.unchanged(before, "head", "branch", "refs", "index", "raw-index", "staged", "unstaged", "worktree", "objects")
		})
	}

	commentsIn(t, "comments captured general entry has exact marker refs heading and body", func(r *commented) {
		r.add("local", "Why retry?")
		r.refresh()
		r.file(r.local, "# Comments\n\n<!-- git-review-comments v1\ncontext "+r.context+"\n-->\n\n## 1. General\n\n<!-- git-review-comment v1\nbase "+
			r.base+"\nhead "+r.tip+"\n-->\n\nWhy retry?\n")
	})

	commentsWithLocal(t, "comments capture follows highest number and preserves manually edited original bytes", func(r *commented) {
		original := fixture(r.T, "no-final-lf.md")
		r.write(r.local, original)
		r.add("local", "Another question.")
		r.startsWith(r.local, original)
		r.equal(lines(r.read(r.local), "## "), "## 7. File\n## 8. General")
	})

	commentsIn(t, "comments add after deleting first entry follows highest number in each document", func(r *commented) {
		for _, document := range []string{"local", "shared"} {
			r.add(document, "First")
			r.add(document, "Second")
			r.comments("delete", "--document", document, "--entry", "1").ok()
			r.add(document, "Third")
			res := r.comments("entries", "--document", document, "--porcelain").clean()
			r.equal(res.rows("comment-entry", 3), "2\n3")
			r.equal(strings.Join(strings.Fields(res.rows("comment-body", 3)), "\n"), "Second\nThird")
		}
	})

	commentsWithLocal(t, "comments add uses maximum real heading across gaps duplicates and unordered numbers", func(r *commented) {
		const original = "\ufeff## 00042. Highest first\r\nKeep\r\n## 9. Lower\n~~~md\n## 999. Fenced\n~~~\n<!-- hidden\n## 9999. Hidden\n-->\n" +
			"> ## 99999. Quoted\n    ## 999999. Indented\n## 42. Duplicate last\nKeep last"
		r.write(r.local, original)
		r.add("local", "Next")
		r.startsWith(r.local, original)
		r.equal(r.comments("entries", "--document", "local", "--porcelain").clean().rows("comment-entry", 3), "00042\n9\n42\n43")
	})

	commentsWithLocal(t, "comments add increments decimal headings exactly without numeric overflow", func(r *commented) {
		for _, c := range [][2]string{
			{"0000", "1"}, {"0009", "10"}, {"9007199254740992", "9007199254740993"}, {"999999999999999999999999", "1000000000000000000000000"},
		} {
			r.write(r.local, "## "+c[0]+". Existing\nKeep\n")
			r.add("local", "Next")
			r.equal(lines(r.read(r.local), "## "), "## "+c[0]+". Existing\n## "+c[1]+". General")
		}
	})

	for _, mode := range []string{"whole", "walk", "step"} {
		comments(t, "comments "+mode+" keeps repeated locations and rereads manual editing and deletion", func(r *commented) {
			r.start(mode)
			head := r.git("config", "branch.review/feature/comments.reviewtip")
			if mode == "step" {
				head = r.git("rev-parse", "feature/comments~1")
			}
			before := r.snapshot()
			for _, text := range []string{"First repeated location.", "Second repeated location."} {
				r.add("local", text, "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "2")
			}
			r.add("shared", "Separate shared general comment.")
			r.equal(r.refresh().rows("comments-count", 3), "2\n1")
			r.equal(lines(r.read(r.local), "First repeated", "Second repeated"), "First repeated location.\nSecond repeated location.")
			shared := r.read(r.shared)
			// A manual deletion leaves display number 2 intact and edits its body.
			// The writer does not reconstruct, deduplicate or renumber the rest.
			edited := "# Comments\n\n<!-- git-review-comments v1\ncontext " + r.context + "\n-->\n\n## 2. sample.txt\n\n<!-- git-review-comment v1\nbase " +
				r.base + "\nhead " + head + "\nbase-path sample.txt\nhead-path sample.txt\nside head\nstart 2\nend 2\n-->\n\nSecond repeated location (edited).\n"
			r.write(r.local, edited)
			r.equal(r.refresh().rows("comments-count", 3), "1\n1")
			r.file(r.local, edited)
			r.file(r.shared, shared)
			r.unchanged(before, "branch", "head", "refs", "index", "raw-index", "staged", "unstaged", "worktree", "objects")
		})
	}
}
