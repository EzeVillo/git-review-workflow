package suite

import (
	"path"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Who owns the documents, what a comparison keeps, and what an unsafe or foreign
// storage must not lead to.

const (
	sessionBranch   = "branch.review/feature/comments."
	foreignGitdir   = "error: comments session belongs to another gitdir"
	ownerMismatch   = "error: comments session ownership does not match"
	legacyShared    = "## 1. Legacy Shared\n\nShared of an older version.\n"
	savingNeedsMore = "error: saving comments requires an active compare"
)

func TestCommentsCustody(t *testing.T) {
	kept := func(name string, fn func(*commented)) {
		commentsIn(t, "comments "+name, func(r *commented) {
			r.add("local", "Keep this preparation.")
			r.refresh()
			fn(r)
		})
	}
	const taken = "error: another comments session owns the destination"
	const incomplete = "error: comments session ownership metadata is incomplete"
	loseCustody := func(r *commented, branch string) {
		r.Helper()
		for _, key := range []string{"context", "session", "owner"} {
			r.git("config", "--unset", "branch."+branch+".reviewcomments"+key)
		}
	}

	kept("save rejects a destination custody collision before banking code or creating branches", func(r *commented) {
		r.git("config", "branch.review-saved/feature/comments.reviewcommentssession", contextTwo)
		r.appendTo("sample.txt", "unsaved code edit\n")
		before := r.snapshot()
		r.review("save").fails(1, taken)
		r.unchanged(before)
	})

	kept("continue rejects a destination custody collision before changing HEAD or refs", func(r *commented) {
		r.review("save").ok()
		r.git("config", sessionBranch+"reviewcommentssession", contextTwo)
		before := r.snapshot()
		r.review("continue", "feature/comments").fails(1, taken)
		r.unchanged(before)
	})

	kept("linked worktree never adopts the original gitdir session through shared config", func(r *commented) {
		gitdir, session := r.git("rev-parse", "--absolute-git-dir"), r.git("config", sessionBranch+"reviewcommentssession")
		body := r.read(r.local)
		r.git("worktree", "add", "--quiet", "-b", "review/other", r.tmp+"/linked", "main")
		for key, value := range sorted(map[string]string{
			"reviewsource": "feature/comments", "reviewtip": r.tip, "reviewbase": "main", "reviewreturn": "main",
			"reviewcommentscontext": r.context, "reviewcommentssession": session, "reviewcommentsowner": gitdir,
		}) {
			r.git("config", "branch.review/other."+key, value)
		}
		linked := r.at(r.tmp + "/linked")
		before := linked.snapshot()
		linked.comments("status", "--porcelain").fails(1, foreignGitdir)
		linked.review("save").fails(1, foreignGitdir)
		linked.unchanged(before)
		r.file(r.local, body)
	})

	kept("session manifest must identify the same exclusive session as branch metadata", func(r *commented) {
		manifest := path.Dir(r.local) + "/manifest"
		body := r.read(manifest)
		r.write(manifest, strings.Replace(body, lines(body, "session\t"), "session\t"+contextTwo, 1))
		before := r.snapshot()
		r.review("save").fails(1, ownerMismatch)
		r.unchanged(before)
	})

	kept("corrupted tip cannot become an unresolved or malformed capture record", func(r *commented) {
		r.git("config", sessionBranch+"reviewtip", "invalid\tOID")
		before := r.snapshot()
		r.comments("status", "--porcelain").fails(1, "error: comments capture tip is not a full object ID")
		r.unchanged(before)
	})

	kept("save refuses lost custody keys when its owned manifest still claims the review", func(r *commented) {
		loseCustody(r, "review/feature/comments")
		before := r.snapshot()
		r.review("save").fails(1, incomplete)
		r.unchanged(before)
	})

	kept("forget saved refuses lost custody keys before deleting the paused branch", func(r *commented) {
		r.review("save").ok()
		loseCustody(r, "review-saved/feature/comments")
		before := r.snapshot()
		r.review("forget", "--saved", "feature/comments").fails(1, incomplete)
		r.unchanged(before)
	})

	kept("status exposes machine owner for selective client saves", func(r *commented) {
		before := r.snapshot()
		r.equal(r.comments("status", "--porcelain").clean().rows("comments-owner", 2, 3, 4), r.context+"\tfeature/comments\treview/feature/comments")
		r.unchanged(before)
	})

	kept("status all includes saved documents while another review is active", func(r *commented) {
		saved := r.context
		r.review("save").ok()
		r.git("branch", "feature/other", "feature/comments")
		r.review("start", "--offline", "--no-walk", "feature/other").ok()
		r.add("shared", "Other observation.")
		r.refresh()
		if r.context == saved {
			r.Fatal("expected another context")
		}
		before := r.snapshot()
		res := r.comments("status", "--all", "--porcelain").clean()
		contexts, want := strings.Split(res.rows("comments-context", 2), "\n"), []string{r.context, saved}
		slices.Sort(contexts)
		slices.Sort(want)
		r.equal(strings.Join(contexts, "\n"), strings.Join(want, "\n"))
		r.contains("\n"+res.rows("comments-owner", 2, 3, 4)+"\n", "\n"+saved+"\tfeature/comments\treview-saved/feature/comments\n")
		r.equal(strings.Count(res.rows("comments-owner", 3)+"\n", "feature/comments\n"), 1)
		r.equal(res.count("comments-document"), 4)
		r.unchanged(before)
	})
}

func TestCommentsCompare(t *testing.T) {
	comparing := func(name string, fn func(*commented)) {
		comments(t, "comments "+name, func(r *commented) {
			r.start("compare")
			fn(r)
		})
	}
	code := []string{"branch", "head", "refs", "index", "raw-index", "staged", "unstaged", "worktree", "objects"}

	comparing("compare failed publication keeps previous checkpoint and retry preserves both documents", func(r *commented) {
		r.add("local", "First local.")
		r.refresh()
		r.write(r.shared, legacyShared)
		r.refresh()
		pointer := r.pointer()
		r.comments("save").ok()
		previous := r.read(pointer)
		checkpoint := path.Dir(pointer) + "/" + strings.TrimSpace(previous)
		firstLocal, firstShared := r.read(r.local), r.read(r.shared)
		r.appendTo(r.local, "\nSecond local.\n")
		r.appendTo(r.shared, "\nSecond shared.\n")
		local, shared := r.read(r.local), r.read(r.shared)
		r.inject("mv", "*/current", "fail")
		r.comments("save").failsWith(1, "could not publish comments generation pointer")
		r.injected()
		r.file(pointer, previous)
		r.file(checkpoint+"/local.md", firstLocal)
		r.file(checkpoint+"/shared.md", firstShared)
		r.file(r.local, local)
		r.file(r.shared, shared)
		r.comments("save").clean()
		if r.read(pointer) == previous {
			r.Fatal("expected a new checkpoint")
		}
		r.appendTo(r.local, "Retain after checkpoint.\n")
		r.review("abort").ok()
		r.refresh()
		r.file(r.local, local+"Retain after checkpoint.\n")
		r.file(r.shared, shared)
		r.absent(".review/comments.md")
	})

	comparing("compare without save retains preparation automatically", func(r *commented) {
		r.add("local", "Not saved.")
		r.refresh()
		r.review("abort").ok()
		r.absent(r.local)
		r.present(r.pointer())
		r.equal(r.comments("status", "--porcelain").clean().rows("comments-context", 2, 4), r.context+"\tresult")
	})

	comparing("compare save rechecks the original context before publishing a generation", func(r *commented) {
		r.add("local", "First checkpoint.")
		r.refresh()
		pointer, first := r.pointer(), r.read(r.local)
		r.comments("save").ok()
		previous := r.read(pointer)
		r.appendTo(r.local, "\nNew preparation.\n")
		r.inject("cp", "*/local.md", "barrier")
		saving := r.begin("comments", "save")
		r.arrived()
		r.git("config", sessionBranch+"reviewtip", r.base)
		r.resume()
		saving.wait().fails(4, "error: comments context is stale")
		r.file(pointer, previous)
		r.file(path.Dir(pointer)+"/"+strings.TrimSpace(previous)+"/local.md", first)
		r.file(r.local, first+"\nNew preparation.\n")
	})

	for _, stale := range []string{"Local", "Shared"} {
		comparing("compare stale "+stale+" revision never advances either half of the checkpoint", func(r *commented) {
			r.add("local", "Private checkpoint.")
			r.refresh()
			r.write(r.shared, legacyShared)
			r.refresh()
			local, shared := r.blob(r.local), r.blob(r.shared)
			r.comments("save").ok()
			r.appendTo(r.document(strings.ToLower(stale)), "\nNew edit.\n")
			before := r.snapshot()
			r.comments("save", "--expect-local", local, "--expect-shared", shared).fails(4, commentStale)
			r.unchanged(before)
		})
	}

	comments(t, "comments save outside compare returns two without changing review state", func(r *commented) {
		before := r.snapshot()
		r.comments("save").fails(2, savingNeedsMore)
		r.unchanged(before)
		r.start("whole")
		before = r.snapshot()
		r.comments("save").fails(2, savingNeedsMore)
		r.unchanged(before)
	})

	for saves, name := range []string{
		"comparison without checkpoint retains latest notes on abort",
		"comparison after a checkpoint retains later legacy Shared notes",
		"comparison after two checkpoints retains the latest pair on abort",
	} {
		comparing(name, func(r *commented) {
			save := func() {
				r.Helper()
				before := r.snapshot()
				r.comments("save").prints("Comments saved.")
				r.unchanged(before, code...)
			}
			r.appendTo("sample.txt", "dirty comparison code\n")
			r.add("local", "First private checkpoint.")
			r.refresh()
			preparation := r.local
			if saves > 0 {
				save()
			}
			r.refresh()
			r.write(r.shared, legacyShared)
			r.add("local", "Second private checkpoint.")
			if saves == 2 {
				save()
			}
			r.add("local", "Written after the last checkpoint.")
			local := r.read(r.local)
			r.review("abort").ok()
			r.on("main")
			r.absent(preparation)
			r.absent(".review/comments.md")
			r.equal(r.git("for-each-ref", "refs/heads/review-saved/"), "")
			r.present(r.pointer())
			r.refresh()
			r.file(r.local, local)
			r.file(r.shared, legacyShared)
		})
	}
}

func TestCommentsResults(t *testing.T) {
	commentsIn(t, "comments saved preparation is discoverable read only and editable before continue", func(r *commented) {
		r.add("local", "Keep the saved observation.")
		r.refresh()
		context, local := r.context, r.local
		r.review("save").ok()
		before := r.snapshot()
		res := r.comments("status", "--porcelain").clean()
		r.equal(res.rows("comments-context", 2, 4), context+"\tsaved")
		r.equal(documentPath(res, "local"), local)
		r.unchanged(before)
		r.write(local, "## 9. Saved manual entry\nKeep this text.\n")
		r.comments("renumber", "--context", context, "--document", "local").clean()
		r.file(local, "## 1. Saved manual entry\nKeep this text.\n")
		r.review("continue", "feature/comments").ok()
		r.refresh()
		r.equal(r.local, local)
		r.file(r.local, "## 1. Saved manual entry\nKeep this text.\n")
	})

	comments(t, "comments result contexts have distinct guards and no implicit most recent selection", func(r *commented) {
		for _, context := range []string{contextOne, contextTwo} {
			r.writeContext(context)
			r.writeResult()
			r.write(r.result+"/local.md", "## 9. Retained\n"+context+"\n")
		}
		before := r.snapshot()
		guards := strings.Split(r.comments("status", "--porcelain").clean().rows("comments-context", 5), "\n")
		if len(guards) != 2 || guards[0] == guards[1] {
			r.Fatalf("expected two different guards: %q", guards)
		}
		r.comments("renumber", "--document", "local").fails(1, "error: select a comments context with --context")
		r.unchanged(before)
	})

	commentsIn(t, "comments guarded retained renumber works while another review is active without adopting its session", func(r *commented) {
		r.add("local", "Active observation.")
		r.refresh()
		active, body := r.local, r.read(r.local)
		session := r.git("config", sessionBranch+"reviewcommentssession")
		r.writeContextOf(contextTwo, "compare")
		r.writeResult()
		retained := r.result + "/local.md"
		r.write(retained, "## 9. Retained\nKeep this retained prose.\n")
		guard := r.comments("status", "--context", r.context, "--porcelain").clean().rows("comments-context", 5)
		before := r.snapshot()
		r.comments("renumber", "--context", r.context, "--document", "local", "--expect-context", guard, "--expect-document", r.blob(retained)).clean()
		r.file(retained, "## 1. Retained\nKeep this retained prose.\n")
		r.file(active, body)
		r.equal(r.git("config", sessionBranch+"reviewcommentssession"), session)
		r.unchanged(before, "branch", "head", "refs", "config", "index", "raw-index", "staged", "unstaged", "worktree", "objects")
	})
}

func TestCommentsSafety(t *testing.T) {
	stored := func(name string, fn func(*commented)) {
		comments(t, "comments "+name, func(r *commented) {
			r.writeContext(contextOne)
			fn(r)
		})
	}
	attached := func(name string, fn func(*commented)) {
		stored(name, func(r *commented) {
			r.start("whole")
			r.writeSession()
			fn(r)
		})
	}
	lock := func(r *commented) string { return r.storage + "/locks/" + r.context + ".lock" }
	const unsafe = "error: unsafe comments path: "

	stored("storage rejects unsafe context tokens before constructing paths", func(r *commented) {
		r.write(r.tmp+"/sentinel", "sentinel\n")
		before := r.snapshot()
		for _, token := range []string{"../sentinel", "/tmp/escape", "a/b", "..", "1;touch sentinel", "ABCDEF", "1234"} {
			r.comments("status", "--porcelain", "--context", token).fails(1, "error: invalid comments context token")
		}
		r.comments("status", "--porcelain", "--context", "").fails(1, "error: --context requires a nonempty value")
		r.unchanged(before)
		r.file(r.tmp+"/sentinel", "sentinel\n")
	})

	stored("storage rejects a symlink at every storage ancestor", func(r *commented) {
		for _, component := range []string{r.storage, r.storage + "/contexts", r.storage + "/contexts/" + r.context} {
			r.rename(component, r.tmp+"/saved")
			r.symlink(r.tmp+"/saved", component)
			r.comments("status", "--porcelain", "--context", r.context).failsWith(1, unsafe)
			r.remove(component)
			r.rename(r.tmp+"/saved", component)
		}
		r.comments("status", "--porcelain", "--context", r.context).fails(1, "error: comments context has no retained documents")
	})

	attached("storage refuses another gitdir owner without adopting files", func(r *commented) {
		r.git("config", sessionBranch+"reviewcommentsowner", r.tmp+"/another-gitdir")
		before := r.snapshot()
		r.comments("status", "--porcelain").fails(1, foreignGitdir)
		r.unchanged(before)
	})

	attached("add rejects duplicate pinned bases without changing the session", func(r *commented) {
		r.appendTo(r.session+"/manifest", "full_base\t"+r.base+"\nfull_base\t"+r.tip+"\n")
		before := r.snapshot()
		r.comments("add", "--document", "local", "--text", "Do not append.").fails(1, ownerMismatch)
		r.unchanged(before)
	})

	attached("lock refuses an existing unknown owner and preserves it", func(r *commented) {
		r.write(lock(r)+"/owner", "unknown owner\n")
		r.comments("add", "--document", "local", "--text", "Blocked.").fails(1, "error: comments context is locked")
		r.file(lock(r)+"/owner", "unknown owner\n")
		r.absent(r.session + "/local.md")
	})

	attached("lock releases its own directory on normal return and operation error", func(r *commented) {
		r.add("local", "Saved.")
		r.absent(lock(r))
		body := r.read(r.session + "/local.md")
		r.inject("mv", "*/local.md", "fail")
		r.comments("add", "--document", "local", "--text", "Not saved.").
			failsWith(1, "error: could not replace comments document; candidate preserved at ")
		r.absent(lock(r))
		r.file(r.session+"/local.md", body)
	})

	attached("lock releases on termination after a synchronized acquisition", func(r *commented) {
		if runtime.GOOS == "windows" {
			r.Skip("Windows ends a process without telling it, so nothing can be released")
		}
		r.inject("tail", "*/local.md.candidate.*", "barrier")
		adding := r.begin("comments", "add", "--document", "local", "--text", "Interrupted.")
		r.arrived()
		owner, _ := strings.CutPrefix(lines(r.read(lock(r)+"/owner"), "pid\t"), "pid\t")
		r.exec("", "kill", "-TERM", owner).ok()
		// The step in progress finishes first; the signal is handled after it.
		r.resume()
		r.equal(adding.wait().exits(143).stdout, "")
		r.absent(lock(r))
		r.absent(r.session + "/local.md")
	})

	attached("writer rejects symlink targets without touching outside sentinel", func(r *commented) {
		r.write(r.tmp+"/sentinel", "sentinel\n")
		r.symlink(r.tmp+"/sentinel", r.session+"/local.md")
		r.comments("add", "--document", "local", "--text", "Outside.").failsWith(1, unsafe)
		r.file(r.tmp+"/sentinel", "sentinel\n")
		r.contains(inventory(r.session), "local.md")
	})

	stored("manifest directories are rejected instead of receiving a moved candidate", func(r *commented) {
		manifest := r.storage + "/contexts/" + r.context + "/manifest"
		r.remove(manifest)
		r.mkdir(manifest)
		r.comments("status", "--context", r.context, "--porcelain").failsWith(1, unsafe)
		r.equal(r.names(manifest), "")
	})

	stored("retained result refuses a context manifest owned by another gitdir", func(r *commented) {
		r.writeResult()
		r.write(r.result+"/local.md", "Retained private prose.\n")
		r.write(r.storage+"/contexts/"+r.context+"/manifest", "context\t"+r.context+"\nkind\treview\nowner_gitdir\t"+r.tmp+"/foreign\n")
		before := r.snapshot()
		r.comments("status", "--context", r.context, "--porcelain").fails(1, "error: comments context belongs to another gitdir")
		r.unchanged(before)
	})
}

func TestCommentsScale(t *testing.T) {
	// calls is how many processes of Git the command makes.
	calls := func(r *commented, args ...string) (int, *result) {
		r.Helper()
		r.write(r.tmp+"/calls", "")
		res := r.direct(args...).clean()
		n := strings.Count(r.read(r.tmp+"/calls"), "\n")
		if n == 0 {
			res.report("expected calls to Git")
		}
		return n, res
	}
	counting := func(name string, fn func(*commented)) {
		commentsWithLocal(t, "comments "+name, func(r *commented) {
			r.setenv("CALLS", r.tmp+"/calls")
			r.wrapGit(`printf 'git\n' >>"$CALLS"
case "$1" in fetch|push) printf 'unexpected network call\n' >&2; exit 83 ;; esac
exec "$REAL_GIT" "$@"
`)
			fn(r)
		})
	}
	const single = "## 9. Single\nBody.\n"

	counting("counting one hundred entries does not add a Git process per entry", func(r *commented) {
		r.write(r.local, single)
		one, res := calls(r, "comments", "status", "--porcelain")
		r.equal(res.rows("comments-count", 3), "1")
		hundred := fixture(r.T, "hundred.md")
		r.write(r.local, hundred)
		many, res := calls(r, "comments", "status", "--porcelain")
		r.equal(res.rows("comments-count", 3), "100")
		r.equal(many, one)
		r.file(r.local, hundred)
	})

	counting("renumber one hundred full bodies in either document has constant Git overhead", func(r *commented) {
		for _, document := range []string{"local", "shared"} {
			r.write(r.document(document), single)
			one, _ := calls(r, "comments", "renumber", "--document", document)
			r.write(r.document(document), fixture(r.T, "hundred.md"))
			many, _ := calls(r, "comments", "renumber", "--document", document)
			r.equal(many, one)
			r.file(r.document(document), fixture(r.T, "hundred.expected.md"))
		}
	})
}
