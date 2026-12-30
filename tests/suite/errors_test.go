package suite

import (
	"strings"
	"testing"
)

// published is a repository with two PRs, both pushed: feature/x has one commit,
// and feature/two has one for a.txt and another for b.txt.
var published = project("origin", func(r *repo) {
	r.commit("base", "app.txt", "a\nb\nc\n")
	r.push()
	r.branch("feature/x", "develop")
	r.commit("pr1", "app.txt", prText)
	r.push()
	r.branch("feature/two", "develop")
	r.commit("c1-touch-a", "a.txt", "a2\n")
	r.commit("c2-touch-b", "b.txt", "b2\n")
	r.push()
})

const (
	prText   = "a\nB\nc\nd\n"
	pr2Text  = prText + "e\n"
	edited   = prText + "reviewer edit\n"
	twoFiles = "a.txt\nb.txt"
)

func (r *repo) id(commit string) string { r.Helper(); return r.git("rev-parse", "--verify", commit) }

// refs are the ones that match, with what each one says.
func (r *repo) refs(patterns ...string) string {
	r.Helper()
	return r.git(append([]string{"for-each-ref", "--format=%(refname) %(objectname)"}, patterns...)...)
}

func (r *repo) hasRef(ref string) { r.Helper(); r.git("show-ref", "--verify", "--quiet", ref) }

func (r *repo) noRef(ref string) {
	r.Helper()
	r.tryGit("show-ref", "--verify", "--quiet", ref).exits(1)
}

// unset checks that a setting does not exist.
func (r *repo) unset(key string) { r.Helper(); r.tryGit("config", "--get", key).exits(1) }

// startPin keeps the commits of an open review.
func (r *repo) startPin(source string) string {
	r.Helper()
	return "refs/worktree/review-start/session-key/" + r.gitIn(source, "hash-object", "--stdin")
}

// refused runs a command that has to fail with this and change nothing.
func (r *repo) refused(args []string, parts ...string) *result {
	r.Helper()
	before := r.snapshot()
	res := r.review(args...).refuses(parts...)
	r.sameState(before)
	return res
}

const injectedFailure = "injected Git failure"

// failing is the same repository with a git that fails in this call.
func (r *repo) failing(call string) *repo {
	r.Helper()
	broken := r.at(r.dir)
	broken.setenv("FAIL_GIT_CALL", call)
	broken.wrapGit("if [ \"$*\" = \"$FAIL_GIT_CALL\" ]; then\n\tprintf '" + injectedFailure + "\\n' >&2\n\texit 1\nfi\nexec \"$REAL_GIT\" \"$@\"\n")
	return broken
}

const postCheckout = ".git/hooks/post-checkout"

// rejectCheckout makes every checkout end with a complaint of a hook.
func (r *repo) rejectCheckout() {
	r.Helper()
	r.script(postCheckout, "#!/bin/sh\nprintf 'checkout hook refused\\n' >&2\n"+
		"if [ \"${REVIEW_HOOK_EDIT:-0}\" = 1 ]; then printf 'hook work\\n' >>app.txt; fi\nexit 1\n")
}

// more publishes a second commit in feature/x.
func (r *repo) more() { r.Helper(); r.advance("feature/x", "pr2", "app.txt", pr2Text) }

// rewrite replaces what feature/x had published.
func (r *repo) rewrite() {
	r.Helper()
	r.git("switch", "--quiet", "feature/x")
	r.git("reset", "--quiet", "--hard", "develop")
	r.commit("rewritten", "alt.txt", "alt\n")
	r.git("push", "--quiet", "--force", "origin", "feature/x")
	r.git("switch", "--quiet", "develop")
}

func TestErrors(t *testing.T) {
	run := func(name string, fn func(*repo)) { published.run(t, name, fn) }

	// ---- where a command cannot run ----

	for name, verb := range sorted(map[string]string{
		"review next off a review branch errors":      "next",
		"review prev off a review branch errors":      "prev",
		"review status off a review branch errors":    "status",
		"review abort off a review branch errors":     "abort",
		"review finish off a review branch errors":    "finish",
		"status off a review branch exits exactly 2":  "status",
		"abort off a review branch exits exactly 2":   "abort",
		"finish off a review branch exits exactly 2":  "finish",
		"preview off a review branch exits exactly 2": "preview",
		"save off a review branch exits exactly 2":    "save",
	}) {
		run(name, func(r *repo) {
			before := r.snapshot()
			r.review(verb).failsWith(2, "not on a review/* branch")
			r.unchanged(before)
		})
	}
	run("status outside a git repository exits exactly 1", func(r *repo) {
		r.mkdir(r.tmp + "/outside")
		outside := r.at(r.tmp + "/outside")
		outside.setenv("GIT_CEILING_DIRECTORIES", r.tmp)
		outside.review("status").refuses("not a git repository")
	})
	run("status on a hand-made review branch without metadata exits exactly 1", func(r *repo) {
		r.branch("review/orphan", "develop")
		r.refused([]string{"status"}, "missing review metadata")
	})
	for _, verb := range []string{"status", "abort", "finish"} {
		run("review "+verb+" reports missing metadata", func(r *repo) {
			r.branch("review/orphan", "develop")
			r.refused([]string{verb}, "missing review metadata", "git branch -D review/orphan")
		})
	}
	run("review prev requires step mode on a whole review", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.refused([]string{"prev"}, "not started with git review start --step")
	})
	run("review next requires step mode on a whole review, even after listing its files", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.porcelain()
		r.refused([]string{"next"}, "not started with git review start --step")
	})
	run("a second review finish is blocked once you are off the review branch", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.write("app.txt", edited)
		r.review("finish").ok()
		before := r.snapshot()
		r.review("finish").failsWith(2, "not on a review/* branch")
		r.unchanged(before)
	})

	// ---- metadata that somebody broke ----

	const missing, corrupt = "missing review metadata", "corrupt review metadata"
	const legacy = "error: this commit-by-commit review was opened with git-review 0.10 or earlier; " +
		"finish it with git-review 0.11, or discard it with git review abort"
	for name, broken := range sorted(map[string]struct{ verb, key, value, message string }{
		"review status reports a deleted reviewcount key instead of dying silently":           {"status", "reviewcount", "", missing},
		"review status reports a deleted reviewstep key instead of dying silently":            {"status", "reviewstep", "", corrupt},
		"review next reports a deleted reviewstart key instead of dying silently":             {"next", "reviewstart", "", missing},
		"review finish reports a deleted reviewcount instead of saying 'no changes'":          {"finish", "reviewcount", "", missing},
		"review finish reports reviewcount=0 instead of silently losing edits":                {"finish", "reviewcount", "0", corrupt},
		"review finish reports a non-numeric reviewcount instead of a shell error":            {"finish", "reviewcount", "abc", corrupt},
		"review finish reports a deleted reviewstart instead of dying silently":               {"finish", "reviewstart", "", missing},
		"review finish reports reviewstep=0 instead of an opaque sed error":                   {"finish", "reviewstep", "0", legacy},
		"review finish reports a reviewstep past the last commit instead of a git error":      {"finish", "reviewstep", "99", legacy},
		"review finish on a step review with deleted reviewmode does not leak author commits": {"finish", "reviewmode", "", corrupt},
	}) {
		run(name, func(r *repo) {
			r.review("start", "feature/two", "--step").ok()
			r.write("a.txt", "a2\nFIXA\n")
			key := "branch.review/feature/two." + broken.key
			if broken.value == "" {
				r.git("config", "--unset", key)
			} else {
				r.git("config", key, broken.value)
			}
			res := r.refused([]string{broken.verb}, broken.message)
			if broken.message == legacy {
				r.equal(res.err(), legacy)
			}
		})
	}

	// ---- start ----

	run("review start refuses when the review branch already exists", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.git("reset", "--quiet", "--hard")
		r.refused([]string{"start", "feature/x"}, "already exists")
	})
	run("review start rejects an unknown explicit base", func(r *repo) {
		r.refused([]string{"start", "feature/x", "nosuchbase"}, "nosuchbase not found").omits("origin/nosuchbase")
	})
	run("review start refuses untracked files as local changes", func(r *repo) {
		r.write("orphan.txt", "orphan\n")
		r.refused([]string{"start", "feature/x"}, "local changes")
	})
	run("review start --from= equals form stages the same range as --from", func(r *repo) {
		r.more()
		r.review("start", "feature/x", "--from="+r.id("origin/feature/x~1")).ok()
		r.on("review/feature/x")
		r.equal(r.added(), "e")
	})
	const reviewed = "reviewworkflow.feature/x.reviewed"
	run("review start notes new commits since the last full review", func(r *repo) {
		r.git("config", reviewed, r.id("origin/feature/x~1"))
		r.review("start", "feature/x").ok().says("previously reviewed", "--delta")
	})
	run("review start --delta with no new commits fails", func(r *repo) {
		r.git("config", reviewed, r.id("origin/feature/x"))
		r.refused([]string{"start", "feature/x", "--delta"}, "no new commits")
	})
	run("review start --delta after a force-push fails", func(r *repo) {
		r.git("config", reviewed, r.id("origin/feature/x"))
		r.rewrite()
		r.refused([]string{"start", "feature/x", "--delta"}, "force-pushed")
	})
	run("review start --delta --step after a force-push fails", func(r *repo) {
		r.git("config", reviewed, r.id("origin/feature/x"))
		r.rewrite()
		r.refused([]string{"start", "feature/x", "--delta", "--step"}, "force-pushed")
	})
	run("review start --delta after a genuine rebase fails", func(r *repo) {
		old := r.id("origin/feature/x")
		r.git("config", reviewed, old)
		r.commit("develop advance", "newdev.txt", "newdev\n")
		r.push()
		r.git("switch", "--quiet", "feature/x")
		r.git("rebase", "--quiet", "develop")
		r.git("push", "--quiet", "--force", "origin", "feature/x")
		r.git("switch", "--quiet", "develop")
		r.tryGit("merge-base", "--is-ancestor", old, "origin/feature/x").exits(1)
		r.refused([]string{"start", "feature/x", "--delta"}, "force-pushed")
	})
	run("review start --from after a force-push rejects the now-orphaned commit", func(r *repo) {
		r.more()
		from := r.id("origin/feature/x~1")
		r.rewrite()
		r.git("cat-file", "-e", from+"^{commit}")
		r.refused([]string{"start", "feature/x", "--from", from}, "not an ancestor").omits("unknown commit")
	})
	run("start keeps a saved descendant and an active parent independently", func(r *repo) {
		r.git("branch", "topic/next", "feature/x")
		r.review("start", "--offline", "--base", "develop", "topic/next").ok()
		// The name that older versions gave to the ref.
		const older = "refs/worktree/review-start/session/topic/next"
		pin := r.startPin("topic/next")
		r.git("update-ref", older, r.id(pin))
		r.git("update-ref", "-d", pin)
		r.review("save").ok()
		r.git("branch", "-m", "topic/next", "topic")
		r.review("start", "--offline", "--base", "develop", "--step", "topic").ok()
		r.on("review/topic")
		r.equal(r.staged(), "app.txt")
		r.equal(r.meta("topic", "reviewcommentssession") != "", true)
		r.review("clean", "--keep-fixes").ok()
		r.hasRef(older)
		r.hasRef(r.startPin("topic"))
		r.review("abort").ok()
		r.noRef(r.startPin("topic"))
		r.hasRef(older)
		r.review("continue", "topic/next").ok()
		r.on("review/topic/next")
		r.review("walkthrough", "draft", "--offline").ok()
		r.present(draftsDir + "topic/next.md")
		r.review("abort").ok()
		r.noRef(older)
	})

	// ---- a start that fails half way ----

	run("start pin and checkout failures leave the original tree and a retryable range", func(r *repo) {
		pin := r.startPin("feature/x")
		r.git("update-ref", pin+"/occupied", "HEAD")
		start := []string{"start", "--offline", "--base", "develop", "feature/x"}
		const failure = "error: could not create review/feature/x"
		r.refused(start, "'"+pin+"/occupied' exists; cannot create '"+pin+"'", failure)
		r.git("update-ref", "-d", pin+"/occupied")
		r.git("branch", "review/feature/x/occupied", "HEAD")
		r.refused(append(start, "--step"), failure)
		r.noRef(pin)
		r.git("branch", "--quiet", "-D", "review/feature/x/occupied")
		r.review(start...).ok()
		r.on("review/feature/x")
		r.hasRef(pin)
	})
	const notSwitched = "error: could not switch to review/feature/x"
	run("start restores the original checkout when the post-checkout hook fails", func(r *repo) {
		r.git("update-ref", r.startPin("feature/x"), "HEAD")
		for _, position := range []string{"branch", "detached"} {
			if position == "detached" {
				r.git("switch", "--quiet", "--detach", "develop")
			}
			r.rejectCheckout()
			r.refused([]string{"start", "--offline", "--base", "develop", "--no-walk", "feature/x"}, "checkout hook refused", notSwitched)
			r.equal(r.git("status", "--porcelain"), "")
			r.remove(postCheckout)
		}
		r.detached()
	})
	run("start leaves work written by a failing checkout hook intact", func(r *repo) {
		r.rejectCheckout()
		writes := r.at(r.dir)
		writes.setenv("REVIEW_HOOK_EDIT", "1")
		writes.review("start", "--offline", "feature/x").refuses("checkout hook refused", "review/feature/x was kept")
		r.on("review/feature/x")
		r.file("app.txt", prText+"hook work\n")
		r.unset("reviewworkflowlocal.feature/x.reviewed")
	})
	run("start restores an unborn branch if its checkout hook fails", func(r *repo) {
		r.git("switch", "--quiet", "--orphan", "empty")
		r.rejectCheckout()
		refs, config := r.refs(), r.read(".git/config")
		r.review("start", "--offline", "--base", "develop", "--no-walk", "feature/x").refuses("checkout hook refused", notSwitched)
		r.equal(r.git("symbolic-ref", "HEAD"), "refs/heads/empty")
		r.tryGit("rev-parse", "--verify", "--quiet", "HEAD").exits(1)
		r.equal(r.git("status", "--porcelain"), "")
		r.equal(r.names("."), ".git")
		r.equal(r.refs(), refs)
		r.file(".git/config", config)
	})
	run("start restores the checkout if staging the review fails", func(r *repo) {
		before := r.snapshot()
		r.failing("reset -q --soft "+r.id("develop")).direct("start", "--offline", "--base", "develop", "--no-walk", "feature/x").
			fails(1, injectedFailure+"\nerror: could not stage review/feature/x")
		r.sameState(before)
	})

	// ---- save and continue ----

	// drafted is a review with an edit and a walkthrough of one's own.
	const draft, savedDraft = draftsDir + "feature/x.md", ".git/review-saved-walkthrough/feature/x.md"
	drafted := func(r *repo) {
		r.Helper()
		r.review("start", "--offline", "--step", "feature/x").ok()
		r.review("walkthrough", "draft", "--offline").ok()
		r.write("app.txt", edited)
	}
	restored := func(r *repo) {
		r.Helper()
		r.review("continue", "feature/x").ok()
		r.on("review/feature/x")
		r.file("app.txt", edited)
		r.reviewBranches("review/feature/x")
	}
	run("save leaves the live review intact if reserving the destination fails", func(r *repo) {
		drafted(r)
		body, before := r.read(draft), r.snapshot()
		r.failing("update-ref --no-deref --stdin").direct("save").
			fails(1, injectedFailure+"\nerror: could not create review-saved/feature/x")
		r.sameState(before)
		r.file(draft, body)
		r.absent(savedDraft)
	})
	run("save and continue reject branch prefix conflicts before moving review state", func(r *repo) {
		r.git("branch", "topic", "feature/x")
		r.review("start", "--offline", "--base", "develop", "--step", "topic").ok()
		r.review("walkthrough", "draft", "--offline").ok()
		live, saved := draftsDir+"topic.md", ".git/review-saved-walkthrough/topic.md"
		body := r.read(live)
		r.write("app.txt", edited)
		for _, blocking := range []string{"review-saved", "review-saved/topic/next"} {
			r.git("branch", blocking, "develop")
			before := r.snapshot()
			r.review("save").fails(1, "error: cannot create review-saved/topic: branch "+blocking+" already exists")
			r.sameState(before)
			r.file(live, body)
			r.git("branch", "--quiet", "-D", blocking)
		}
		r.review("save").ok()
		for _, blocking := range []string{"review", "review/topic/next"} {
			r.git("branch", blocking, "develop")
			before := r.snapshot()
			r.review("continue", "topic").fails(1, "error: cannot create review/topic: branch "+blocking+" already exists")
			r.sameState(before)
			r.file(saved, body)
			r.absent(live)
			r.git("branch", "--quiet", "-D", blocking)
		}
		r.review("clean").ok()
		r.review("continue", "topic").ok()
		r.on("review/topic")
		r.file("app.txt", edited)
		r.file(live, body)
	})
	run("continue preserves a saved review when the post-checkout hook fails", func(r *repo) {
		drafted(r)
		body := r.read(draft)
		r.review("save").ok()
		r.rejectCheckout()
		r.refused([]string{"continue", "feature/x"}, "checkout hook refused", notSwitched)
		r.equal(r.git("status", "--porcelain"), "")
		r.file(savedDraft, body)
		r.absent(draft)
		r.remove(postCheckout)
		r.review("clean").ok()
		restored(r)
		r.file(draft, body)
	})
	run("continue keeps the saved bank when applying the reviewer patch fails", func(r *repo) {
		drafted(r)
		r.review("save").ok()
		before := r.snapshot()
		r.failing("apply --binary --whitespace=nowarn --index").direct("continue", "feature/x").
			fails(1, injectedFailure+"\nerror: could not restore your edits")
		r.sameState(before)
		restored(r)
	})
	run("continue keeps saved edits when restoring the original staging fails", func(r *repo) {
		drafted(r)
		r.review("save").ok()
		before := r.snapshot()
		r.failing("update-index -z --index-info").direct("continue", "feature/x").
			fails(1, injectedFailure+"\nerror: could not restore your edits")
		r.sameState(before)
		r.absent(".git/index.lock")
		restored(r)
	})
	run("continue preserves both drafts if a live copy appears during checkout", func(r *repo) {
		drafted(r)
		r.review("save").ok()
		body, saved := r.read(savedDraft), r.id("refs/heads/review-saved/feature/x")
		r.script(postCheckout, "#!/bin/sh\nmkdir -p .git/review-walkthrough/feature\nprintf 'new reviewer draft\\n' >.git/review-walkthrough/feature/x.md\n")
		r.review("continue", "feature/x").fails(1, "error: could not restore the draft at "+r.path(draft))
		r.on("develop")
		r.equal(r.git("status", "--porcelain"), "")
		r.reviewBranches("review-saved/feature/x")
		r.file(draft, "new reviewer draft\n")
		r.file(savedDraft, body)
		r.equal(r.id("refs/heads/review-saved/feature/x"), saved)
	})
	for call, failure := range sorted(map[string]string{
		"config branch.review/feature/x.reviewmode step":        "could not write the settings of review/feature/x",
		"config branch.review/feature/x.reviewsource feature/x": "could not write the settings of review/feature/x",
		"config branch.review/feature/x.reviewdraft feature/x":  "could not write the settings of review/feature/x",
		"branch -D review-saved/feature/x":                      "could not delete review-saved/feature/x",
	}) {
		run("continue goes back when git fails after the checkout: "+call, func(r *repo) {
			drafted(r)
			r.git("add", "app.txt")
			r.write("notes.txt", "of the reviewer\n")
			body := r.read(draft)
			r.review("save").ok()
			before := r.snapshot()
			r.failing(call).direct("continue", "feature/x").fails(1, injectedFailure+"\nerror: "+failure)
			r.sameState(before)
			r.file(savedDraft, body)
			r.absent(draft)
			restored(r)
			r.file("notes.txt", "of the reviewer\n")
			r.file(draft, body)
		})
	}
	run("continue keeps the open branch if the files are no longer the saved ones", func(r *repo) {
		drafted(r)
		r.review("save").ok()
		saved := r.id("refs/heads/review-saved/feature/x")
		r.script(postCheckout, "#!/bin/sh\nprintf 'hook work\\n' >hook.txt\n")
		r.failing("config branch.review/feature/x.reviewmode step").direct("continue", "feature/x").
			fails(1, injectedFailure+"\nerror: could not write the settings of review/feature/x\n"+
				"error: resuming feature/x stopped after checkout; the saved review and its original edits are still available\n"+
				"note: switch away from review/feature/x, then run git review clean feature/x before resuming the saved review")
		r.on("review/feature/x")
		r.file("hook.txt", "hook work\n")
		r.file("app.txt", edited)
		r.equal(r.id("refs/heads/review-saved/feature/x"), saved)
		r.remove(postCheckout)
		r.remove("hook.txt")
		r.git("switch", "--quiet", "--discard-changes", "develop")
		r.review("clean", "feature/x").ok()
		restored(r)
	})

	// ---- clean ----

	run("review clean with no branch deletes every review branch", func(r *repo) {
		for _, source := range []string{"feature/x", "feature/two"} {
			r.review("start", source).ok()
			r.git("reset", "--quiet", "--hard")
			r.git("switch", "--quiet", "develop")
		}
		r.reviewBranches("review/feature/two", "review/feature/x")
		r.review("clean").ok()
		r.reviewBranches("")
	})
	run("review clean reports when there are no review branches", func(r *repo) {
		before := r.snapshot()
		r.review("clean").ok().says("no review branches found")
		r.sameState(before)
	})
	run("review clean does not claim 'no review branches' when it drops orphaned refs", func(r *repo) {
		r.git("update-ref", "refs/review-undo/feature/x/0", "HEAD")
		r.review("clean").ok().omits("no review branches found")
		r.equal(r.refs("refs/review-undo/"), "")
	})
	run("review clean rolls back the reviewed tip of an abandoned start (like abort)", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.git("reset", "--quiet", "--hard")
		r.git("switch", "--quiet", "develop")
		r.equal(r.git("config", reviewed), r.id("feature/x"))
		r.review("clean", "feature/x").ok()
		r.unset(reviewed)
	})
}

// Where a finish may leave the corrections, and what it refuses to move for that.
func TestFinishDestinations(t *testing.T) {
	const fixed = pr2Text + "fix\n"
	run := func(name string, fn func(*repo)) { published.run(t, name, fn) }
	// behind is a review of a PR whose local branch lacks the last commit.
	behind := func(name string, fn func(r *repo, before, tip string)) {
		run(name, func(r *repo) {
			r.more()
			r.git("branch", "--force", "feature/x", "origin/feature/x~1")
			fn(r, r.id("refs/heads/feature/x"), r.id("origin/feature/x"))
		})
	}
	offers := func(r *repo, names ...string) {
		r.Helper()
		r.review("finish", "--destinations", "--porcelain").prints("finish-destination\t" + strings.Join(names, "\nfinish-destination\t"))
	}
	run("review finish refuses when review-fixes already exists", func(r *repo) {
		r.git("branch", "review-fixes/feature/x", "develop")
		r.review("start", "feature/x").ok()
		r.write("app.txt", edited)
		r.refused([]string{"finish"}, "already exists")
	})
	behind("review finish --onto-source refuses a local branch behind the tip", func(r *repo, _, _ string) {
		r.review("start", "feature/x").ok()
		r.write("app.txt", fixed)
		r.refused([]string{"finish", "--onto-source"}, "not at the reviewed tip")
	})
	behind("finish offers an explicit fast-forward and undo restores the old local PR tip", func(r *repo, before, tip string) {
		r.review("start", "feature/x").ok()
		r.write("app.txt", fixed)
		offers(r, "workspace", "separate", "update-source")
		r.review("finish", "--update-source").ok()
		r.on("feature/x")
		r.equal(r.id("HEAD"), tip)
		r.equal(r.added(), "fix")
		r.review("finish", "--abort").ok()
		r.on("review/feature/x")
		r.equal(r.id("refs/heads/feature/x"), before)
		r.file("app.txt", fixed)
	})
	run("finish offers only a separate branch when the local PR branch has other commits", func(r *repo) {
		r.review("start", "feature/x").ok()
		tip := r.meta("feature/x", "reviewtip")
		r.git("update-ref", "refs/heads/feature/x", r.git("commit-tree", tip+"^{tree}", "-p", tip, "-m", "local work"))
		offers(r, "workspace", "separate")
		r.refused([]string{"finish", "--update-source"}, "not at the reviewed tip")
	})
	behind("finish update refuses undo after committing the correction", func(r *repo, before, _ string) {
		r.review("start", "feature/x").ok()
		r.write("app.txt", fixed)
		r.review("finish", "--update-source").ok()
		r.git("commit", "--quiet", "-m", "publishable correction")
		r.refused([]string{"finish", "--abort"}, "has changes since the finish")
		r.on("feature/x")
		r.equal(r.id("refs/review-undo/feature/x/source-before"), before)
	})
	behind("undo from another branch restores the old PR tip and drops later commits only with --force", func(r *repo, before, tip string) {
		r.review("start", "feature/x").ok()
		r.write("app.txt", fixed)
		r.review("finish", "--update-source").ok()
		r.git("commit", "--quiet", "-m", "correction")
		corrected := r.id("HEAD")
		r.git("switch", "--quiet", "develop")
		r.refused([]string{"finish", "--abort"}, "has changes since the finish")
		r.equal(r.id("refs/heads/feature/x"), corrected)
		r.git("worktree", "add", "--quiet", r.tmp+"/other", "feature/x")
		r.refused([]string{"finish", "--abort", "--force"}, "feature/x is checked out in another worktree; release it before undoing the finish")
		r.git("worktree", "remove", r.tmp+"/other")
		r.review("finish", "--abort", "--force").ok()
		r.on("review/feature/x")
		r.equal(r.id("refs/heads/feature/x"), before)
		r.equal(r.meta("feature/x", "reviewtip"), tip)
		r.file("app.txt", fixed)
	})
	behind("finish leaves a PR branch checked out in another worktree alone", func(r *repo, before, _ string) {
		r.git("worktree", "add", "--quiet", r.tmp+"/other", "feature/x")
		other := r.at(r.tmp + "/other")
		r.review("start", "feature/x").ok()
		offers(r, "workspace", "separate")
		r.refused([]string{"finish", "--update-source"}, "checked out in another worktree")
		r.equal(other.id("HEAD"), before)
		r.equal(other.git("status", "--porcelain"), "")
	})
	behind("finish leaves the PR tip intact when another worktree takes the branch during finish", func(r *repo, before, _ string) {
		r.git("worktree", "add", "--quiet", "--detach", r.tmp+"/other", "develop")
		other := r.at(r.tmp + "/other")
		r.review("start", "feature/x").ok()
		r.write("app.txt", fixed)
		index, head := r.git("write-tree"), r.id("HEAD")
		taken := r.at(r.dir)
		taken.setenv("OTHER", other.dir)
		taken.wrapGit(`case "$*" in
"switch -q --no-overwrite-ignore feature/x"|"update-ref -m git review finish: fast-forward PR branch refs/heads/feature/x "*)
	"$REAL_GIT" -C "$OTHER" switch -q feature/x
	;;
esac
exec "$REAL_GIT" "$@"
`)
		// Each version of Git words it differently.
		r.log.own = map[string]string{`(?m)^fatal: 'feature/x' is already .*$`: "(feature/x is taken)"}
		taken.direct("finish", "--update-source").refuses("could not switch to feature/x")
		r.on("review/feature/x")
		other.on("feature/x")
		r.equal(other.id("HEAD"), before)
		r.equal(other.git("status", "--porcelain"), "")
		r.review("finish", "--abort").ok()
		r.equal(r.id("HEAD"), head)
		r.equal(r.git("write-tree"), index)
		r.file("app.txt", fixed)
	})
	behind("finish can update a behind PR branch without review edits", func(r *repo, before, tip string) {
		r.review("start", "feature/x").ok()
		index, head := r.git("write-tree"), r.id("HEAD")
		r.review("finish", "--update-source").ok().says("no review changes to apply")
		r.on("feature/x")
		r.equal(r.id("HEAD"), tip)
		r.equal(r.git("status", "--porcelain"), "")
		r.git("switch", "--quiet", "develop")
		r.review("finish", "--abort").ok()
		r.on("review/feature/x")
		r.equal(r.id("refs/heads/feature/x"), before)
		r.equal(r.id("HEAD"), head)
		r.equal(r.git("write-tree"), index)
	})
	behind("finish fast-forwards a PR branch configured to squash merges", func(r *repo, before, tip string) {
		r.git("config", "branch.feature/x.mergeOptions", "--squash")
		r.review("start", "feature/x").ok()
		r.review("finish", "--update-source").ok()
		r.on("feature/x")
		r.equal(r.id("HEAD"), tip)
		r.equal(r.git("status", "--porcelain"), "")
		r.equal(r.git("config", "branch.feature/x.mergeOptions"), "--squash")
		r.review("finish", "--abort").ok()
		r.on("review/feature/x")
		r.equal(r.id("refs/heads/feature/x"), before)
	})

	// ---- ignored files in the way ----

	const (
		artifact  = "build-output"
		private   = "private build output\n"
		overwrite = "would overwrite an ignored working tree path: "
	)
	// untracked: the PR stops tracking a file and ignores it. feature/x and
	// before-ignore still have it.
	untracked := func(r *repo) {
		r.Helper()
		r.git("switch", "--quiet", "feature/x")
		r.commit("track build output", artifact, "tracked artifact\n")
		r.git("branch", "--quiet", "before-ignore")
		r.git("switch", "--quiet", "-c", "publish-output-removal")
		r.remove(artifact)
		r.commit("ignore build output", ".gitignore", artifact+"\n")
		r.git("push", "--quiet", "origin", "HEAD:feature/x")
		r.git("switch", "--quiet", "develop")
	}
	run("finish update protects ignored files before recording undo", func(r *repo) {
		untracked(r)
		r.review("start", "--no-walk", "feature/x").ok()
		r.write(artifact, private)
		r.write("app.txt", edited)
		r.refused([]string{"finish", "--update-source"}, overwrite+artifact)
		r.rename(artifact, r.tmp+"/"+artifact)
		r.review("finish", "--update-source").ok()
		r.on("feature/x")
		r.equal(r.added(), "reviewer edit")
	})
	run("save and cancel protect ignored files before releasing the review", func(r *repo) {
		untracked(r)
		r.git("switch", "--quiet", "before-ignore")
		r.review("start", "--no-walk", "feature/x").ok()
		r.write(artifact, private)
		r.write("app.txt", edited)
		r.refused([]string{"save"}, overwrite+artifact)
		r.refused([]string{"abort"}, overwrite+artifact)
		r.file(artifact, private)
		r.rename(artifact, r.tmp+"/"+artifact)
		r.review("save").ok()
		r.on("before-ignore")
		r.file(artifact, "tracked artifact\n")
	})
	run("cancel protects an ignored directory when returning to a file at its path", func(r *repo) {
		untracked(r)
		r.git("switch", "--quiet", "before-ignore")
		r.review("start", "--no-walk", "feature/x").ok()
		const cached = artifact + "/cache with spaces/output"
		r.write(cached, "private cached data\n")
		r.mkdir("subdir")
		before := r.snapshot()
		r.at("subdir").review("abort").fails(1, "error: "+overwrite+cached)
		r.sameState(before)
		r.file(cached, "private cached data\n")
	})
	run("finish fast-forward protects an ignored file created by the checkout hook", func(r *repo) {
		r.git("switch", "--quiet", "feature/x")
		r.commit("ignore build output", ".gitignore", artifact+"\n")
		before := r.id("HEAD")
		r.git("switch", "--quiet", "-c", "publish-output")
		r.write(artifact, "tracked build output\n")
		r.git("add", "--force", artifact)
		r.git("commit", "--quiet", "-m", "track build output")
		r.git("push", "--quiet", "origin", "HEAD:feature/x")
		r.git("switch", "--quiet", "develop")
		r.review("start", "--no-walk", "feature/x").ok()
		r.script(postCheckout, "#!/bin/sh\nif [ \"$(git symbolic-ref --short HEAD)\" = feature/x ]; then\n\tprintf 'private hook output\\n' >"+artifact+"\nfi\n")
		r.review("finish", "--update-source").refuses(artifact, "could not fast-forward feature/x")
		r.on("feature/x")
		r.equal(r.id("HEAD"), before)
		r.file(artifact, "private hook output\n")
		r.hasRef("refs/review-undo/feature/x/worktree")
		r.rename(artifact, r.tmp+"/"+artifact)
		r.review("finish", "--abort").ok()
		r.on("review/feature/x")
		r.file(artifact, "tracked build output\n")
	})
	run("start protects an ignored file that only differs in the case of a non-ASCII letter", func(r *repo) {
		const lower, upper = "é.tmp", "É.tmp"
		r.write(lower, "filesystem probe\n")
		if !r.has(upper) {
			r.Skip("this filesystem tells these two names apart")
		}
		r.remove(lower)
		r.git("switch", "--quiet", "feature/x")
		r.write(upper, "PR output\n")
		r.git("add", "--force", "--", upper)
		r.git("commit", "--quiet", "-m", "track the output")
		r.git("switch", "--quiet", "develop")
		r.appendTo(".git/info/exclude", "*.tmp\n")
		r.write(lower, "private output\n")
		r.refused([]string{"start", "--offline", "feature/x"}, "would overwrite an ignored working tree path: "+lower)
		r.file(lower, "private output\n")
	})
}
