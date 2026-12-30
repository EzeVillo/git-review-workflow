package suite

import (
	"path"
	"slices"
	"strings"
	"testing"
)

// Someone else writes while a command runs. The test and the command meet at a
// barrier, so nothing here depends on timing.

const contextStale = "error: comments context is stale"

func (r *commented) guardNow() string {
	r.Helper()
	guard := r.comments("status", "--porcelain").ok().rows("comments-guard", 2)
	if guard == "" {
		r.Fatal("expected a guard")
	}
	return guard
}

func TestCommentsConcurrency(t *testing.T) {
	stepping := func(name string, fn func(*commented)) {
		comments(t, "comments "+name, func(r *commented) {
			r.start("step")
			r.writeContext(contextOne)
			r.writeSession()
			r.local, r.shared = r.session+"/local.md", r.session+"/shared.md"
			fn(r)
		})
	}
	late := func(r *commented, guard, revision string) *result {
		r.Helper()
		return r.comments("add", "--document", "local", "--text", "Late.", "--expect-context", guard, "--expect-document", revision)
	}
	lock := func(r *commented, context string) string { return r.storage + "/locks/" + context + ".lock" }
	forgetStorage := func(r *commented) {
		r.Helper()
		for _, key := range []string{"context", "session", "owner"} {
			r.git("config", "--unset", sessionBranch+"reviewcomments"+key)
		}
		r.remove(r.storage)
	}

	stepping("guard changes with step cursor even while tip remains the same", func(r *commented) {
		guard := r.guardNow()
		r.review("next").ok()
		r.equal(r.git("config", sessionBranch+"reviewtip"), r.tip)
		before := r.snapshot()
		late(r, guard, "absent").fails(4, contextStale)
		r.unchanged(before)
	})

	stepping("guard rejects bytes and absence changed after composition", func(r *commented) {
		guard := r.guardNow()
		r.write(r.local, "other\n")
		before := r.snapshot()
		late(r, guard, "absent").fails(4, commentStale)
		late(r, guard, blobID("first\n")).fails(4, commentStale)
		r.unchanged(before)
	})

	stepping("guard rejects changed branch custodian and endpoints", func(r *commented) {
		guard := r.guardNow()
		r.git("config", sessionBranch+"reviewtip", r.base)
		late(r, guard, "absent").fails(4, contextStale)
		r.git("config", sessionBranch+"reviewtip", r.tip)
		r.git("switch", "--quiet", "--detach", "HEAD")
		late(r, guard, "absent").fails(4, contextStale)
	})

	stepping("init keeps a document created meanwhile and a recoverable candidate", func(r *commented) {
		r.inject("cp", "*/local.md.candidate.*", "barrier")
		creating := r.begin("comments", "init", "--document", "local")
		r.arrived()
		candidate := r.injected()
		r.write(r.local, "external\n")
		r.resume()
		creating.wait().fails(4, commentStale+"; candidate preserved at "+candidate)
		r.file(r.local, "external\n")
		if r.read(candidate) == "" {
			r.Fatal("expected the candidate")
		}
		r.absent(lock(r, r.context))
	})

	stepping("cooperating writers serialize by refusing a live context lock", func(r *commented) {
		r.inject("tail", "*/local.md.candidate.*", "barrier")
		first := r.begin("comments", "add", "--document", "local", "--text", "First writer.")
		r.arrived()
		r.present(lock(r, r.context))
		r.comments("add", "--document", "local", "--text", "Second writer.").fails(1, "error: comments context is locked")
		r.absent(r.local)
		r.resume()
		first.wait().clean()
		r.endsWith(r.local, "\nFirst writer.\n")
	})

	stepping("public add rechecks the capture cursor before replacing even without caller guards", func(r *commented) {
		const original = "## 1. Existing\nKeep the original.\n"
		r.write(r.local, original)
		r.inject("tail", "*/local.md.candidate.*", "barrier")
		adding := r.begin("comments", "add", "--document", "local", "--text", "New body from the old cursor.")
		r.arrived()
		candidate := r.injected()
		r.git("config", sessionBranch+"reviewreadstep", "2")
		r.resume()
		adding.wait().fails(4, commentStale+"; candidate preserved at "+candidate)
		r.file(r.local, original)
		r.endsWith(candidate, "\nNew body from the old cursor.\n")
		r.absent(r.shared)
	})

	stepping("first mutation rejects a stale document revision before creating any storage", func(r *commented) {
		forgetStorage(r)
		before := r.snapshot()
		r.comments("add", "--document", "local", "--text", "No changes.", "--expect-document", contextOne).fails(4, commentStale)
		r.unchanged(before)
	})

	stepping("add omits the partial reply when other review metadata changes", func(r *commented) {
		r.inject("tail", "*/local.md.candidate.*", "barrier")
		adding := r.begin("comments", "add", "--document", "local", "--text", "Durable note.", "--porcelain")
		r.arrived()
		r.git("config", sessionBranch+"reviewdraft", "feature/another-draft")
		r.resume()
		adding.wait().prints("")
		r.endsWith(r.local, "\nDurable note.\n")
		r.equal(r.git("config", sessionBranch+"reviewdraft"), "feature/another-draft")
	})

	stepping("add with only a context guard appends to the current Markdown", func(r *commented) {
		guard := r.guardNow()
		const external = "## 7. External entry\nKeep these bytes.\n"
		r.write(r.local, external)
		r.comments("add", "--document", "local", "--expect-context", guard, "--text", "New entry.").prints(r.local)
		// A general note can still carry the capture range for its review.
		r.startsWith(r.local, external+"\n## 8. General\n")
		r.endsWith(r.local, "\nNew entry.\n")
		r.absent(r.shared)
	})

	stepping("add with only a context guard rejects leaving the review", func(r *commented) {
		guard := r.guardNow()
		r.git("switch", "--quiet", "--detach", "HEAD")
		before := r.snapshot()
		r.comments("add", "--document", "local", "--expect-context", guard, "--text", "Stale note.").fails(4, contextStale)
		r.unchanged(before)
	})

	stepping("guarded stdin add refuses a lock for a different context", func(r *commented) {
		guard := r.guardNow()
		const original = "## 1. Existing\nKeep the original.\n"
		r.write(r.local, original)
		r.git("config", sessionBranch+"reviewcommentscontext", contextTwo)
		r.inject("mkdir", "*/locks/"+contextTwo+".lock", "barrier")
		adding := r.beginIn("Stale note.\n", "comments", "add", "--document", "local", "--stdin", "--expect-context", guard, "--porcelain")
		r.arrived()
		// The original guard is valid again under the lock, but the hint isn't.
		r.git("config", sessionBranch+"reviewcommentscontext", r.context)
		r.resume()
		adding.wait().fails(4, contextStale)
		r.file(r.local, original)
		r.absent(r.shared)
		r.absent(lock(r, contextTwo))
		r.absent(lock(r, r.context))
		r.equal(r.guardNow(), guard)
	})

	stepping("first fresh composer rejects a moved step and leaves storage absent", func(r *commented) {
		forgetStorage(r)
		guard := r.guardNow()
		r.review("next").ok()
		before := r.snapshot()
		late(r, guard, "absent").fails(4, contextStale)
		r.unchanged(before)
	})

	stepping("first ambiguous composer retains its original guard while choosing a context", func(r *commented) {
		forgetStorage(r)
		r.writeContext(contextOne)
		r.writeContext(contextTwo)
		guard := r.guardNow()
		r.equal(r.comments("status", "--porcelain").ok().rows("comments-identity", 2), "ambiguous")
		r.review("next").ok()
		before := r.snapshot()
		r.comments("init", "--document", "local", "--use-context", contextOne, "--expect-context", guard, "--expect-document", "absent").fails(4, contextStale)
		r.unchanged(before)
	})
}

func TestCommentsDeliveryRace(t *testing.T) {
	const destination = ".review/comments.md"
	delivery := func(r *commented) string { r.Helper(); return r.refresh().rows("comments-delivery", 3) }

	for _, changed := range []string{"destination", "preparation"} {
		commentsIn(t, "comments delivery rejects "+changed+" changed after its rename before staging", func(r *commented) {
			r.add("shared", "Original prepared observation")
			r.refresh()
			prepared, context := r.shared, r.context
			// The binary stops after the rename of the destination.
			barrier := r.tmp + "/after-delivery"
			r.mkdir(barrier)
			r.limitBarriers()
			r.barrier("make", barrier)
			r.setenv("RACE_BARRIER", barrier)
			r.setenv("RACE_DESTINATION", r.work+"/"+destination)
			finishing := r.begin("finish")
			r.barrier("arrived", barrier)
			if changed == "destination" {
				r.write(destination, "Concurrent destination observation\n")
			} else {
				r.appendTo(prepared, "\nConcurrent preparation observation\n")
			}
			delivered, shared := r.read(destination), r.read(prepared)
			r.barrier("resume", barrier)
			r.contains(finishing.wait().exits(1).stderr, notPrepared)
			r.file(destination, delivered)
			r.file(prepared, shared)
			r.equal(r.staged(), "")
			r.equal(delivery(r), "pending")
			// Reconcile explicitly and retry prose only.
			r.write(destination, shared)
			r.comments("prepare", "--context", context).clean()
			r.equal(r.stagedShared(), shared)
			r.absent(prepared)
			result := path.Dir(r.pointer()) + "/" + strings.TrimSpace(r.read(r.pointer()))
			r.equal(lines(r.read(result+"/manifest"), "shared_revision\t"), "shared_revision\t"+blobID(shared))
		})
	}

	commentsIn(t, "comments publication preserves preparation edited after staging before publication", func(r *commented) {
		r.add("shared", "Delivered observation")
		r.refresh()
		prepared, delivered := r.shared, r.read(r.shared)
		// Stop before publication starts, after delivery has already succeeded.
		r.inject("mktemp", "*/.generation.XXXXXX", "barrier")
		finishing := r.begin("finish")
		r.arrived()
		r.appendTo(prepared, "\nNew preparation from an old editor\n")
		r.resume()
		r.contains(finishing.wait().exits(1).stderr, notRetained)
		r.file(prepared, delivered+"\nNew preparation from an old editor\n")
		r.equal(r.stagedShared(), delivered)
		r.equal(delivery(r), "pending")
		r.equal(r.shared, prepared)
	})

	comments(t, "comments unchanged incoming Shared preserves edits made before publication", func(r *commented) {
		const incoming = "# Comments\n\n## 1. Incoming\n\nOriginal incoming observation\n"
		r.commitShared("feature/comments", incoming)
		r.start("whole")
		r.refresh()
		prepared, context := r.shared, r.context
		r.inject("mktemp", "*/.generation.XXXXXX", "barrier")
		finishing := r.begin("finish")
		r.arrived()
		r.appendTo(prepared, "\nNew observation after the unchanged decision\n")
		r.resume()
		r.contains(finishing.wait().exits(1).stderr, notRetained)
		r.file(prepared, incoming+"\nNew observation after the unchanged decision\n")
		r.file(destination, incoming)
		r.equal(r.git("status", "--porcelain"), "")
		// The document of the branch is listed too, as another context.
		res := r.comments("status", "--porcelain").ok()
		r.contains("\n"+res.rows("comments-document", 3, 4, 2)+"\n", "\n"+context+"\tshared\t"+prepared+"\n")
		r.contains("\n"+res.rows("comments-delivery", 2, 3)+"\n", "\n"+context+"\tpending\n")
	})

	for changed, name := range map[string]string{
		"preparation": "preserves a preparation edited after result publication",
		"destination": "preserves a destination edited after staging",
		"index":       "preserves a concurrent Shared index entry",
	} {
		commentsIn(t, "comments release "+name, func(r *commented) {
			r.add("shared", "Delivered observation")
			r.refresh()
			prepared, context := r.shared, r.context
			r.inject("mv", "*/current", "barrier")
			finishing := r.begin("finish")
			r.arrived()
			message := "error: Shared changed after staging; the preparation was preserved"
			switch changed {
			case "preparation":
				r.appendTo(prepared, "\nNew preparation before release\n")
				message = commentStale
			case "destination":
				r.write(destination, "New destination before release\n")
			case "index":
				delivered := r.read(destination)
				r.write(destination, "New staged observation\n")
				r.git("add", destination)
				r.write(destination, delivered)
			}
			shared, body, index := r.read(prepared), r.read(destination), r.git("ls-files", "--stage")
			r.resume()
			res := finishing.wait().exits(1)
			if first, _, _ := strings.Cut(res.stderr, "\n"); first != message {
				res.report("expected first:\n" + message)
			}
			r.file(prepared, shared)
			r.file(destination, body)
			r.equal(r.git("ls-files", "--stage"), index)
			r.equal(delivery(r), "pending")
			r.equal(r.shared, prepared)
			if changed == "index" {
				r.comments("prepare", "--context", context).fails(1, "error: Shared index entry changed; staged comments and prepared prose were preserved")
				r.equal(r.git("ls-files", "--stage"), index)
				r.git("reset", "--quiet", "--", destination)
			}
			r.write(destination, shared)
			r.comments("prepare", "--context", context).clean()
			r.absent(prepared)
			r.equal(r.stagedShared(), shared)
			r.review("finish", "--abort").ok()
			r.file(prepared, shared)
			r.review("abort").ok()
			r.absent(prepared)
			r.equal(r.git("status", "--porcelain"), "")
		})
	}
}

func TestCommentsTransferRace(t *testing.T) {
	// Saving and continuing hand the documents to another branch. The fault lands
	// on the metadata snapshot that rechecks custody once the candidate manifest is
	// on disk. That order is the contract; which tool writes it is not.
	const (
		active, saved = "review/feature/comments", "review-saved/feature/comments"
		other         = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		draft         = ".git/review-walkthrough/feature/comments.md"
		archived      = ".git/review-saved-walkthrough/feature/comments.md"
	)
	type transfer struct {
		*commented
		manifest, body, searchPath string
	}
	test := func(name string, fn func(*transfer)) {
		comments(t, name, func(r *commented) {
			r.start("walk")
			r.add("local", "Preserve private transfer prose.")
			r.refresh()
			fn(&transfer{r, path.Dir(r.local) + "/manifest", r.read(r.local), r.getenv("PATH")})
		})
	}
	intercept := func(r *transfer, fault, source, target string) {
		r.Helper()
		r.setenv("FAULT", fault)
		r.setenv("SOURCE", source)
		r.setenv("TARGET", target)
		r.setenv("MANIFEST", r.manifest)
		r.setenv("HIT", r.tmp+"/transfer.hit")
		r.wrapGit(`if [ "${1:-}" = config ] && [ "${2:-}" = --null ] && [ ! -e "$HIT" ]; then
	for candidate in "$MANIFEST".candidate.*; do
		# Reserving the file is not enough: it must already name the new custodian.
		if [ ! -f "$candidate" ] || ! grep -Fxq "custodian	$TARGET" "$candidate"; then continue; fi
		printf 'hit\n' >"$HIT"
		case "$FAULT" in
		owner) "$REAL_GIT" config "branch.$SOURCE.reviewcommentsowner" different-gitdir ;;
		destination) "$REAL_GIT" config "branch.$TARGET.reviewcommentssession" ` + other + ` ;;
		session) "$REAL_GIT" config branch.review/feature/comments.reviewcommentssession ` + other + ` ;;
		bytes) printf 'external_change\tpreserved\n' >>"$MANIFEST" ;;
		esac
	done
fi
if [ "$FAULT" = config ] && [ "${1:-}" = config ] && [ "${2:-}" = --local ] &&
	[ "${3:-}" = "branch.$TARGET.reviewcommentsowner" ] && [ "$#" -eq 4 ]; then
	printf 'error: injected destination owner write failure\n' >&2
	exit 71
fi
exec "$REAL_GIT" "$@"
`)
	}
	custodian := func(r *transfer, manifest string) string {
		r.Helper()
		return strings.TrimPrefix(lines(r.read(manifest), "custodian\t"), "custodian\t")
	}
	// preserved: the documents still belong to source, and the only candidate says
	// that they were going to target.
	preserved := func(r *transfer, source, target string) {
		r.Helper()
		r.file(r.tmp+"/transfer.hit", "hit\n")
		r.tryGit("show-ref", "--verify", "--quiet", "refs/heads/"+target).exits(1)
		r.git("show-ref", "--verify", "--quiet", "refs/heads/"+source)
		r.file(r.local, r.body)
		r.equal(custodian(r, r.manifest), source)
		names := strings.Split(r.names(path.Dir(r.manifest)), "\n")
		candidates := slices.DeleteFunc(names, func(name string) bool { return !strings.HasPrefix(name, "manifest.candidate.") })
		if len(candidates) != 1 {
			r.Fatalf("expected one candidate: %q", candidates)
		}
		r.equal(custodian(r, path.Dir(r.manifest)+"/"+candidates[0]), target)
	}

	test("save leaves the review intact when the return branch is in another worktree", func(r *transfer) {
		linked := r.at(r.tmp + "/return worktree")
		body := strings.Replace(r.read(".review/walkthrough.md"), "Read the changed line.", "Keep this draft.", 1)
		r.write(draft, body)
		r.appendTo("sample.txt", "unstaged edit\n")
		r.git("worktree", "add", "-q", linked.dir, "main")
		before := r.snapshot()
		r.review("save", "--porcelain").fails(1, "error: cannot save: return branch 'main' is checked out in another worktree; switch that worktree to a different branch and retry")
		r.unchanged(before)
		r.file(draft, body)
		r.absent(archived)
		linked.on("main")
		linked.git("switch", "-qc", "main-other")
		r.review("save", "--porcelain").clean()
		r.file(archived, body)
		r.review("continue", "feature/comments").clean()
		r.unchanged(before, "branch", "head", "index", "staged", "unstaged", "worktree")
		r.file(draft, body)
		r.file(r.local, r.body)
		r.absent(archived)
	})

	test("save rechecks source custody after preparing its transfer manifest", func(r *transfer) {
		intercept(r, "owner", active, saved)
		r.direct("save").fails(1, foreignGitdir)
		r.on(active)
		preserved(r, active, saved)
	})

	test("save rechecks destination custody after preparing its transfer manifest", func(r *transfer) {
		intercept(r, "destination", active, saved)
		r.direct("save").fails(1, "error: another comments session owns the destination")
		r.on(active)
		preserved(r, active, saved)
		r.equal(r.git("config", "branch."+saved+".reviewcommentssession"), other)
	})

	test("save retains a changed manifest and its candidate before transferring custody", func(r *transfer) {
		intercept(r, "bytes", active, saved)
		r.direct("save").failsWith(1, commentStale+"; candidate preserved at ")
		r.on(active)
		preserved(r, active, saved)
		r.equal(lines(r.read(r.manifest), "external_change\t"), "external_change\tpreserved")
	})

	test("save never adopts another valid session while publishing its custody transfer", func(r *transfer) {
		dir := path.Dir(path.Dir(r.manifest)) + "/" + other
		manifest := r.read(r.manifest)
		r.write(dir+"/manifest", strings.Replace(manifest, lines(manifest, "session\t"), "session\t"+other, 1))
		r.write(dir+"/local.md", r.body)
		intercept(r, "session", active, saved)
		r.direct("save").failsWith(1, "error: comments session changed; candidate preserved at ")
		r.on(active)
		preserved(r, active, saved)
		r.equal(r.git("config", sessionBranch+"reviewcommentssession"), other)
		r.equal(custodian(r, dir+"/manifest"), active)
		r.file(dir+"/local.md", r.body)
	})

	test("save preserves its original manifest and sibling candidate when transfer rename fails", func(r *transfer) {
		r.appendTo("sample.txt", "unstaged edit\n")
		before := r.snapshot()
		intercept(r, "rename", active, saved)
		r.inject("mv", r.manifest, "fail")
		r.direct("save").failsWith(1, "injected operation failure\nerror: could not replace comments document; candidate preserved at ")
		r.equal(r.injected(), r.manifest)
		r.on(active)
		preserved(r, active, saved)
		r.setenv("PATH", r.searchPath)
		r.unchanged(before, "branch", "head", "refs", "config", "index", "raw-index", "staged", "unstaged", "worktree")
		r.review("save").clean()
		r.review("continue", "feature/comments").clean()
		r.unchanged(before, "branch", "head", "refs", "index", "staged", "unstaged", "worktree")
		r.file(r.local, r.body)
	})

	test("continue rechecks saved custody after preparing its transfer manifest", func(r *transfer) {
		r.review("save").ok()
		intercept(r, "owner", saved, active)
		r.direct("continue", "feature/comments").fails(1, foreignGitdir)
		r.on("main")
		preserved(r, saved, active)
	})

	test("save removes only its partial custody keys after a config write fails", func(r *transfer) {
		r.git("config", "branch."+saved+".description", "User metadata to preserve")
		before := r.snapshot()
		intercept(r, "config", active, saved)
		r.direct("save").fails(1, "error: injected destination owner write failure")
		r.on(active)
		preserved(r, active, saved)
		r.setenv("PATH", r.searchPath)
		r.unchanged(before, "branch", "head", "refs", "config", "index", "raw-index", "staged", "unstaged", "worktree")
		r.review("save").clean()
		r.equal(r.git("config", "branch."+saved+".description"), "User metadata to preserve")
	})

	test("continue rolls comments custody back when restoring a draft fails", func(r *transfer) {
		original := r.read(".review/walkthrough.md")
		r.write(draft, original)
		r.review("save").ok()
		const pausing = "New draft while paused.\n"
		r.write(draft, pausing)
		before := r.snapshot()
		r.review("continue", "feature/comments").failsWith(1, "error: a walkthrough draft for feature/comments already exists,")
		r.unchanged(before)
		r.file(draft, pausing)
		r.file(archived, original)
		r.remove(draft)
		r.review("continue", "feature/comments").ok()
		r.file(draft, original)
		r.file(r.local, r.body)
	})
}
