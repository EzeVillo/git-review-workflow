package suite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Reviews and finishes that live in a checkout of their own. What they promise is
// that no other checkout notices.

// desk is where somebody was working when the reviews of these tests started: main,
// with a local edit and an ignored file that topic happens to track.
type desk struct {
	*repo
	base, first, tip string
}

const (
	baseText, topicText, buildText = "a base\n", "a topic\n", "tracked by the next step\n"
	localEdit, localBuild          = "existing local edit\n", "existing ignored file\n"
	corrected                      = topicText + "correction\n"
)

var workspaces = &template{build: func(r *repo) {
	r.mkdir(r.work)
	for _, setting := range [][2]string{
		{"user.name", "tester"}, {"user.email", "tester@example.com"}, {"core.autocrlf", "false"},
	} {
		r.git("config", "--global", setting[0], setting[1])
	}
	r.git("init", "--quiet")
	r.git("symbolic-ref", "HEAD", "refs/heads/main")
	r.commit("base", ".gitignore", "*.tmp\n", "a.txt", baseText)
	r.git("switch", "--quiet", "-c", "topic")
	r.commit("first step", "a.txt", topicText)
	r.write("build.tmp", buildText)
	r.git("add", "--force", "build.tmp")
	r.git("commit", "--quiet", "-m", "second step")
	r.git("switch", "--quiet", "main")
	r.write("a.txt", localEdit)
	r.write("build.tmp", localBuild)
}}

// intact: the checkout where the test started is still as somebody left it.
func (d *desk) intact() {
	d.Helper()
	d.on("main")
	d.equal(d.git("rev-parse", "HEAD"), d.base)
	d.equal(d.git("write-tree"), d.git("rev-parse", d.base+"^{tree}"))
	d.file("a.txt", localEdit)
	d.file("build.tmp", localBuild)
	d.equal(d.git("status", "--porcelain"), " M a.txt")
}

// tidy puts away what the desk had.
func (d *desk) tidy() {
	d.Helper()
	d.git("checkout", "--", "a.txt")
	d.remove("build.tmp")
}

// checkout is the one that a command says it opened.
func (res *result) checkout() *repo {
	res.r.Helper()
	res.ok()
	res.r.equal(res.count("review-checkout"), 1)
	return res.r.at(res.rows("review-checkout", 2))
}

// tree is what the index of a checkout holds.
func (r *repo) tree() string { r.Helper(); return r.git("write-tree") }

func (r *repo) detached() { r.Helper(); r.tryGit("symbolic-ref", "--quiet", "HEAD").exits(1) }

func (r *repo) noBranch(name string) {
	r.Helper()
	r.tryGit("rev-parse", "--verify", "--quiet", "refs/heads/"+name).exits(1)
}

func workspace(t *testing.T, name string, fn func(*desk)) {
	t.Helper()
	workspaces.run(t, name, func(r *repo) {
		r.setenv("XDG_STATE_HOME", r.tmp+"/state")
		fn(&desk{r, r.git("rev-parse", "main"), r.git("rev-parse", "topic~1"), r.git("rev-parse", "topic")})
	})
}

// isolated opens the review of topic in a checkout of its own.
func (d *desk) isolated(args ...string) *repo {
	d.Helper()
	review := d.review(append(append([]string{"start", "--isolated", "--offline"}, args...), "topic", "main")...).checkout()
	review.on("review/topic")
	review.equal(review.tree(), d.git("rev-parse", d.tip+"^{tree}"))
	review.equal(review.git("rev-parse", "HEAD"), d.base)
	return review
}

func TestWorkspace(t *testing.T) {
	workspace(t, "step start stages the full PR in the current checkout", func(d *desk) {
		d.git("checkout", "--", "a.txt")
		start := []string{"start", "--offline", "--step", "topic", "main"}
		before := d.snapshot()
		d.review(start...).refuses("would overwrite an ignored working tree path: build.tmp")
		d.sameState(before)
		d.remove("build.tmp")
		d.review(start...).ok()
		d.on("review/topic")
		d.equal(d.tree(), d.git("rev-parse", "topic^{tree}"))
		d.file("build.tmp", buildText)
		d.absent(d.tmp + "/state")
	})
	workspace(t, "compare defaults to staging the selection in the current checkout", func(d *desk) {
		d.git("checkout", "--", "a.txt")
		d.git("branch", "first", d.first)
		d.review("compare", "--no-walk", "main", "first").ok()
		d.on("review/first")
		d.equal(d.tree(), d.git("rev-parse", "first^{tree}"))
		d.equal(d.porcelain().rows("readonly"), "readonly")
		d.file("build.tmp", localBuild)
		d.absent(d.tmp + "/state")
	})

	// ---- from a subdirectory ----

	const notes = "review notes"
	annotated := func(d *desk) *repo {
		d.Helper()
		d.tidy()
		d.review("start", "--offline", "--no-walk", "topic", "main").ok()
		d.write(notes+"/note", "inner correction\n")
		d.write("a.txt", topicText+"outer correction\n")
		return d.at(notes)
	}
	delivered := func(r *repo) {
		r.Helper()
		r.equal(r.staged(), "a.txt\n"+notes+"/note")
		r.equal(r.added(), "outer correction\ninner correction")
	}
	workspace(t, "preview save and finish from a subdirectory capture edits across the checkout", func(d *desk) {
		inside := annotated(d)
		index := d.tree()
		r := inside.review("preview").clean()
		d.equal(lines(r.stdout, "+outer", "+inner"), "+outer correction\n+inner correction")
		d.equal(d.tree(), index)

		d.write("cache.tmp", "indexed ignored file\n")
		d.write(".git/alternate-index", d.read(".git/index"))
		alternate := d.at(d.dir)
		alternate.setenv("GIT_INDEX_FILE", d.path(".git/alternate-index"))
		alternate.git("add", "--force", "cache.tmp")
		tree := alternate.tree()
		relative := d.at(d.dir)
		relative.setenv("GIT_INDEX_FILE", ".git/alternate-index")
		relative.exec("", "git", "-C", notes, "review", "preview").clean().says("\n+indexed ignored file\n")
		d.equal(alternate.tree(), tree)
		d.equal(d.tree(), index)

		inside.review("save").ok()
		d.on("main")
		d.review("continue", "topic").ok()
		d.file("a.txt", topicText+"outer correction\n")
		d.file(notes+"/note", "inner correction\n")
		inside.review("finish").ok()
		d.on("review-fixes/topic")
		delivered(d.repo)
	})
	workspace(t, "a review from a subdirectory follows the relative paths that a hook inherits", func(d *desk) {
		inside := annotated(d)
		index := d.tree()
		hook := d.at(inside.dir)
		hook.setenv("GIT_DIR", "../.git")
		hook.setenv("GIT_WORK_TREE", "..")
		d.equal(lines(hook.review("preview").clean().stdout, "+outer", "+inner"), "+outer correction\n+inner correction")
		d.equal(hook.review("status", "--porcelain").clean().stdout, inside.review("status", "--porcelain").clean().stdout)
		d.equal(d.tree(), index)
		hook.review("finish").ok()
		d.on("review-fixes/topic")
		delivered(d.repo)
	})
	workspace(t, "finish workspace from a subdirectory resolves its destination there and captures all edits", func(d *desk) {
		inside := annotated(d)
		index := d.tree()
		out := d.at(d.tmp + "/finished")
		d.equal(inside.review("finish", "--workspace", "../../finished").ok().out(), out.dir)
		delivered(out)
		d.equal(out.git("rev-parse", "HEAD"), d.tip)
		d.equal(d.tree(), index)
	})

	// ---- open ----

	workspace(t, "managed start keeps the base configured on the initiating branch", func(d *desk) {
		d.write(".git/review-main.config", "[reviewworkflow]\n\tbase = main\n")
		d.git("config", "includeIf.onbranch:main.path", "review-main.config")
		d.equal(d.git("config", "reviewworkflow.base"), "main")
		review := d.review("start", "--isolated", "--offline", "--no-walk", "--", "topic").checkout()
		review.on("review/topic")
		d.equal(review.git("rev-parse", "HEAD"), d.base)
		d.equal(review.tree(), d.git("rev-parse", "topic^{tree}"))
		d.equal(d.meta("topic", "reviewbasecommit"), d.base)
		d.intact()
	})
	workspace(t, "managed prepared start keeps the initiating base and remote even when checkout config differs", func(d *desk) {
		d.git("clone", "--quiet", "--bare", ".", d.tmp+"/upstream.git")
		d.git("remote", "add", "upstream", d.tmp+"/upstream.git")
		d.git("config", "reviewworkflow.base", "topic")
		d.write(".git/review-main.config", "[reviewworkflow]\n\tbase = main\n\tremote = upstream\n")
		d.git("config", "includeIf.onbranch:main.path", "review-main.config")
		token := d.review("start", "--prepare", "--", "topic").ok().rows("start-prepared", 2)
		opened := d.review("start", "--isolated", "--no-walk", "--prepared="+token, "--", "topic").ok().says("ready (vs upstream/main)")
		review := opened.checkout()
		d.equal(review.git("config", "reviewworkflow.base"), "topic")
		d.equal(review.git("rev-parse", "HEAD"), d.base)
		d.equal(review.tree(), d.git("rev-parse", "topic^{tree}"))
		d.equal(d.meta("topic", "reviewbasecommit"), d.base)
		d.tryGit("show-ref", "--verify", "--quiet", "refs/remotes/upstream/main").exits(1)
		d.intact()
	})
	workspace(t, "managed start save continue and abort preserve all previous checkouts", func(d *desk) {
		d.git("config", "reviewworkflow.checkout", "current")
		d.setenv("XDG_STATE_HOME", d.tmp+"/state with spaces")
		token := d.review("start", "--prepare", "--offline", "--base", "main", "--", "topic").ok().rows("start-prepared", 2)
		review := d.review("start", "--isolated", "--no-walk", "--offline", "--base", "main", "--prepared="+token, "--", "topic").checkout()
		review.on("review/topic")
		d.equal(review.tree(), d.git("rev-parse", "topic^{tree}"))
		note := review.review("comments", "add", "--document", "local", "--text", "Notes to retain.").ok().out()
		d.contains(d.read(note), "\nNotes to retain.\n")
		d.review("clean", "topic").ok().says("skipping review/topic (checked out at ")
		d.reviewBranches("review/topic")
		d.contains(d.read(note), "\nNotes to retain.\n")

		review.write("a.txt", corrected)
		review.write("generated.tmp", "generated privately\n")
		review.write("new-file", "new correction\n")
		review.review("save", "--porcelain").ok()
		d.reviewBranches("review-saved/topic")
		review.detached()
		d.equal(review.tree(), d.git("rev-parse", "topic^{tree}"))
		review.file("a.txt", corrected)

		reply := d.review("continue", "--porcelain", "topic").ok()
		resumed := reply.checkout()
		d.equal(resumed.dir != review.dir, true)
		d.equal(reply.out(), "continue-state\t1\nreview-checkout\t"+resumed.dir+"\n"+resumed.porcelain().out()+"\ncontinue-state\tcomplete")
		resumed.on("review/topic")
		resumed.file("a.txt", corrected)
		resumed.file("new-file", "new correction\n")
		resumed.absent("generated.tmp")
		review.file("generated.tmp", "generated privately\n")
		d.reviewBranches("review/topic")

		resumed.review("abort").ok()
		resumed.detached()
		d.reviewBranches("")
		resumed.file("a.txt", corrected)
		resumed.file("new-file", "new correction\n")
		d.intact()
	})
	for name, args := range sorted(map[string][]string{
		"start":   {"start", "--offline", "--no-walk", "topic", "main"},
		"compare": {"compare", "--no-walk", "main", "topic"},
	}) {
		workspace(t, name+" opens where the option says, then the environment, then the configuration", func(d *desk) {
			d.tidy()
			// opens runs it with one more option, and says if it was in a new checkout.
			opens := func(d *repo, want bool, option ...string) {
				d.Helper()
				made := strings.Count(d.git("worktree", "list", "--porcelain"), "worktree ")
				res := d.review(append(args, option...)...).ok()
				isolated := strings.Count(d.git("worktree", "list", "--porcelain"), "worktree ") > made
				d.equal(isolated, want)
				if isolated {
					d.on("main")
					d.at(res.checkout().dir).review("abort").ok()
				} else {
					d.on("review/topic")
					d.review("abort").ok()
				}
			}
			d.git("config", "reviewworkflow.checkout", "isolated")
			opens(d.repo, true)
			opens(d.repo, false, "--in-place")
			current := d.at(d.dir)
			current.setenv("GIT_REVIEW_CHECKOUT", "current")
			opens(current, false)
			opens(current, true, "--isolated")
			d.setenv("GIT_REVIEW_CHECKOUT", "elsewhere")
			d.review(args...).refuses("reviewworkflow.checkout must be isolated or current")
			d.on("main")
			d.noBranch("review/topic")
		})
	}
	workspace(t, "managed comparison preserves a dirty checkout and keeps Local when closed", func(d *desk) {
		d.git("config", "reviewworkflow.checkout", "isolated")
		review := d.review("compare", "--no-walk", "main", "topic").checkout()
		d.equal(review.porcelain().rows("readonly"), "readonly")
		review.review("comments", "add", "--document", "local", "--text", "private comparison notes").ok()
		review.write("generated.tmp", "generated privately\n")
		review.review("abort").ok()
		review.detached()
		results := ".git/review-comments/results/"
		context := d.names(results)
		d.equal(strings.Contains(context, "\n"), false)
		results += context + "/"
		d.contains(d.read(results+strings.TrimSpace(d.read(results+"current"))+"/local.md"), "\nprivate comparison notes\n")
		review.file("generated.tmp", "generated privately\n")
		d.intact()
	})
	workspace(t, "managed start retains work from a failing post checkout hook", func(d *desk) {
		d.script(".git/hooks/post-checkout", "#!/bin/sh\nprintf 'hook edit\\n' >>a.txt\nprintf 'checkout hook refused\\n' >&2\nexit 1\n")
		res := d.review("start", "--isolated", "--offline", "--step", "--base", "main", "--", "topic").
			refuses("checkout hook refused", "review/topic was kept")
		retained := d.at(res.retained())
		retained.on("review/topic")
		d.equal(retained.git("rev-parse", "HEAD"), d.tip)
		retained.file("a.txt", topicText+"hook edit\n")
		d.intact()
	})
	workspace(t, "managed Start and Compare keep successful checkout hook edits and report the checkout", func(d *desk) {
		d.script(".git/hooks/post-checkout", "#!/bin/sh\nset -eu\nprintf 'generated\\n' >hook.tmp\nprintf 'hook edit\\n' >>a.txt\nrm build.tmp\n")
		for _, args := range [][]string{{"start", "--offline", "--no-walk", "topic", "main"}, {"compare", "--no-walk", "main", "topic"}} {
			review := d.review(append(args, "--isolated")...).checkout()
			review.on("review/topic")
			d.equal(review.tree(), d.git("rev-parse", "topic^{tree}"))
			review.file("hook.tmp", "generated\n")
			review.file("a.txt", topicText+"hook edit\n")
			review.absent("build.tmp")
			d.equal(review.git("diff", "--name-status"), "M\ta.txt\nD\tbuild.tmp")
			d.absent("hook.tmp")
			d.intact()
			review.review("abort").ok()
			d.reviewBranches("")
		}
	})
	workspace(t, "managed Start Compare and Continue keep sparse paths in the index", func(d *desk) {
		if !strings.Contains(d.tryGit("sparse-checkout", "set", "-h").all(), "sparse-index") {
			d.Skip("this Git has no sparse index")
		}
		d.git("worktree", "add", "--quiet", d.tmp+"/sparse topic", "topic")
		d.at(d.tmp+"/sparse topic").commit("add paths on both sides of the sparse boundary",
			"src/in-scope.txt", "selected\n", "outside/omitted.txt", "omitted\n", "outside/edited.txt", "original\n")
		tip := d.git("rev-parse", "topic^{tree}")
		// Which advice there is, and its text, depends on the version of Git.
		d.git("config", "advice.sparseIndexExpanded", "false")
		d.git("sparse-checkout", "set", "--cone", "--sparse-index", "src")
		sparse := func(review *repo, inScope string) {
			d.Helper()
			review.on("review/topic")
			d.equal(review.tree(), tip)
			d.equal(review.git("ls-files", "-t", "--", "outside/omitted.txt"), "S outside/omitted.txt")
			review.absent("outside/omitted.txt")
			review.file("src/in-scope.txt", inScope)
		}
		review := d.review("compare", "--isolated", "--no-walk", "main", "topic").checkout()
		sparse(review, "selected\n")
		review.review("abort").ok()
		review = d.review("start", "--isolated", "--offline", "--no-walk", "topic", "main").checkout()
		sparse(review, "selected\n")
		review.write("src/in-scope.txt", "corrected\n")
		review.git("sparse-checkout", "add", "outside")
		review.write("outside/edited.txt", "saved outside the caller cone\n")
		review.review("save").ok()
		resumed := d.review("continue", "--porcelain", "topic").checkout()
		d.equal(resumed.dir != review.dir, true)
		sparse(resumed, "corrected\n")
		resumed.file("outside/edited.txt", "saved outside the caller cone\n")
		d.reviewBranches("review/topic")
		d.intact()
	})
	workspace(t, "managed comparison resolves previous checkout references before opening", func(d *desk) {
		review := d.review("compare", "--isolated", "--no-walk", "HEAD", "@{-1}").checkout()
		d.equal(review.tree(), d.git("rev-parse", "topic^{tree}"))
		d.equal(review.git("rev-parse", "HEAD"), d.base)
		d.intact()
	})
	workspace(t, "isolated step reviews reject a merge-only range before opening a checkout", func(d *desk) {
		d.tidy()
		d.git("merge", "--quiet", "--no-ff", "-m", "merge topic", "topic")
		before := d.snapshot()
		d.review("compare", "--isolated", "--step", d.base, "main").fails(1, "error: no commits to compare in range "+d.base+"..main")
		d.review("start", "--isolated", "--offline", "--step", "main", d.base).fails(1, "error: no commits to review in range")
		d.absent(d.tmp + "/state")
		d.sameState(before)
	})
	workspace(t, "managed start refuses a workspace state directory inside the development checkout", func(d *desk) {
		d.setenv("XDG_STATE_HOME", d.path("artifacts"))
		before := d.snapshot()
		d.review("start", "--isolated", "--offline", "topic", "main").refuses("workspace state directory must be outside existing Git repositories")
		d.absent("artifacts")
		d.sameState(before)
		d.intact()
	})
	workspace(t, "managed step navigation preserves ignored case aliases in both existing checkouts", func(d *desk) {
		const mine, theirs = "é.tmp", "É.tmp"
		d.git("worktree", "add", "--quiet", "-b", "alias-topic", d.tmp+"/author", d.first)
		author := d.at(d.tmp + "/author")
		author.write(theirs, "PR content\n")
		author.git("add", "--force", "--", theirs)
		author.git("commit", "--quiet", "-m", "track uppercase name")
		d.write(mine, "developer private bytes\n")
		review := d.review("start", "--isolated", "--offline", "--step", "alias-topic", "main").checkout()
		review.write(mine, "reviewer private bytes\n")
		index := review.tree()
		review.review("next").ok()
		d.equal(d.meta("alias-topic", "reviewreadstep"), "2")
		d.equal(review.tree(), index)
		d.file(mine, "developer private bytes\n")
		review.file(mine, "reviewer private bytes\n")
		if review.has(theirs) && review.read(theirs) == "reviewer private bytes\n" {
			d.log.off = "here the two names are the same file"
		}
		d.intact()
	})
	workspace(t, "isolated start verifies that every indexed path exists with its exact spelling", func(d *desk) {
		d.script(".git/hooks/post-checkout", "#!/bin/sh\nprintf 'ran after materialization\\n' >hook.tmp\n")
		d.write(d.tmp+"/case-probe", "filesystem probe\n")
		aliases := d.has(d.tmp + "/CASE-PROBE")
		upper, lower := d.gitIn("uppercase\n", "hash-object", "-w", "--stdin"), d.gitIn("lowercase\n", "hash-object", "-w", "--stdin")
		collision := d.at(d.dir)
		collision.setenv("GIT_INDEX_FILE", d.tmp+"/collision-index")
		collision.git("read-tree", d.base)
		for _, blob := range []string{lower, upper} {
			collision.gitIn("100644 "+upper+"\tREADME.txt\n100644 "+blob+"\treadme.txt\n", "update-index", "--index-info")
			tree := collision.tree()
			d.git("branch", "--force", "case-variants", d.git("commit-tree", tree, "-p", d.base, "-m", "case variants"))
			res := d.review("start", "--isolated", "--offline", "--no-walk", "case-variants", "main")
			if aliases {
				d.log.off = "it depends on the filesystem"
				res.refuses("the filesystem could not represent the checkout exactly")
				d.reviewBranches("")
				d.absent(res.retained() + "/hook.tmp")
				continue
			}
			review := res.checkout()
			d.equal(review.tree(), tree)
			review.file("hook.tmp", "ran after materialization\n")
			review.review("abort").ok()
		}
		d.intact()
	})
}

// retained is where a command says that it left the files of a failed start.
func (res *result) retained() string {
	res.r.Helper()
	const label = "note: workspace files retained at "
	path := strings.TrimPrefix(lines(res.stderr, label), label)
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		res.report("expected the directory it retained")
	}
	return path
}

func TestWorkspaceFinish(t *testing.T) {
	const undoKey, pendingKey, finishKey = "reviewworkspacesourceundo", "reviewworkspacepending", "reviewworkspacefinish"
	// opened starts an isolated review and makes a correction in it.
	opened := func(d *desk) *repo {
		d.Helper()
		review := d.isolated()
		review.write("a.txt", corrected)
		return review
	}
	finish := func(review *repo, args ...string) *repo {
		review.Helper()
		out := review.at(review.review(append([]string{"finish"}, args...)...).ok().out())
		return out
	}
	// received: this checkout holds the correction, staged over the tip of the PR.
	received := func(d *desk, out *repo) {
		d.Helper()
		d.equal(out.git("rev-parse", "HEAD"), d.tip)
		d.equal(out.staged(), "a.txt")
		d.equal(out.git("show", ":a.txt"), strings.TrimSpace(corrected))
	}
	// behind takes the PR branch one commit back.
	behind := func(d *desk) { d.Helper(); d.git("update-ref", "refs/heads/topic", d.first, d.tip) }

	workspace(t, "managed default finish preserves both the review and development checkouts", func(d *desk) {
		review := opened(d)
		review.review("comments", "add", "--document", "shared", "--text", "Ready for the author.").ok()
		index := review.tree()
		out := finish(review)
		d.equal(out.git("rev-parse", "HEAD"), d.tip)
		d.equal(out.staged(), ".review/comments.md\na.txt")
		d.equal(out.git("show", ":a.txt"), strings.TrimSpace(corrected))
		d.contains(out.git("show", ":.review/comments.md"), "\nReady for the author.")
		d.equal(review.tree(), index)
		review.file("a.txt", corrected)
		d.equal(review.porcelain().rows("finish-workspace", 2), out.dir)
		d.intact()
		review.review("clean", "--keep-fixes", "topic").ok()
		review.detached()
		d.reviewBranches("")
		d.equal(review.tree(), index)
		review.file("a.txt", corrected)
		d.equal(out.git("show", ":a.txt"), strings.TrimSpace(corrected))
		d.intact()
	})
	const unverified = "could not verify the finish checkout"
	workspace(t, "managed finish keeps the review and Shared undo when the output is missing", func(d *desk) {
		review := d.isolated()
		draft := review.review("comments", "add", "--document", "shared", "--text", "Keep this observation.").ok().out()
		out := finish(review)
		shared := out.git("rev-parse", ":.review/comments.md")
		d.rename(out.dir, d.tmp+"/moved-finish")
		before := review.snapshot()
		review.review("clean", "--keep-fixes", "topic").refuses(unverified)
		review.sameState(before)
		d.equal(d.meta("topic", finishKey), out.dir)
		d.equal(d.git("rev-parse", "refs/review-undo/topic/shared"), shared)
		review.review("finish", "--abort").ok()
		d.equal(d.blob(draft), shared)
		d.intact()
	})
	workspace(t, "managed Finish rejects locally replaced history also after Save and Continue", func(d *desk) {
		blob := d.gitIn("replacement content\n", "hash-object", "-w", "--stdin")
		var tree strings.Builder
		for row := range strings.Lines(d.git("ls-tree", d.tip) + "\n") {
			if strings.HasSuffix(row, "\ta.txt\n") {
				row = "100644 blob " + blob + "\ta.txt\n"
			}
			tree.WriteString(row)
		}
		d.git("replace", d.tip, d.git("commit-tree", d.gitIn(tree.String(), "mktree"), "-p", d.first, "-m", "replacement"))
		review := d.review("start", "--isolated", "--offline", "--no-walk", "topic", "main").checkout()
		d.equal(review.git("show", ":a.txt"), "replacement content")
		index := review.tree()
		before, worktrees := review.snapshot(), d.git("worktree", "list", "--porcelain")
		for _, args := range [][]string{{"--destinations", "--porcelain"}, {"--onto-source"}} {
			review.review(append([]string{"finish"}, args...)...).
				fails(1, "error: workspaces require the original commit objects; effective replacement refs are active")
		}
		review.sameState(before)
		d.equal(d.git("worktree", "list", "--porcelain"), worktrees)
		d.equal(d.git("rev-parse", "topic"), d.tip)
		d.absent(d.tmp + "/state/git-review/finishes")

		const edited = "replacement content\npreserved reviewer change\n"
		review.write("a.txt", edited)
		review.review("comments", "add", "--document", "shared", "--text", "Keep this preparation.").ok()
		review.review("save").ok()
		review = d.review("continue", "topic").checkout()
		var shared string
		for row := range strings.Lines(review.review("comments", "status", "--porcelain").ok().rows("comments-document", 4, 2)) {
			if path, ok := strings.CutPrefix(strings.TrimSpace(row), "shared\t"); ok {
				shared = path
			}
		}
		kept := func() {
			d.Helper()
			review.on("review/topic")
			d.equal(review.tree(), index)
			review.file("a.txt", edited)
			d.contains(d.read(shared), "\nKeep this preparation.\n")
		}
		kept()
		d.git("replace", "-d", d.tip)
		review.review("finish", "--workspace", d.tmp+"/unsafe output").
			fails(1, "error: this review was opened with local history overrides; its edits cannot be transferred to a workspace")
		d.absent(d.tmp + "/unsafe output")
		kept()
		d.equal(d.meta("topic", pendingKey), "")
	})
	workspace(t, "managed Finish remembers that history was replaced only while saving or continuing", func(d *desk) {
		replaced := func(during func()) {
			d.Helper()
			d.git("replace", d.first, d.git("commit-tree", d.first+"^{tree}", "-p", d.base, "-m", "replacement"))
			during()
			d.git("replace", "-d", d.first)
		}
		for _, step := range []string{"save", "continue"} {
			review := opened(d)
			save := func() { d.Helper(); review.review("save").ok() }
			resume := func() { d.Helper(); review = d.review("continue", "topic").checkout() }
			if step == "save" {
				replaced(save)
				resume()
			} else {
				save()
				replaced(resume)
			}
			review.review("finish", "--workspace", d.tmp+"/unsafe output").
				fails(1, "error: this review was opened with local history overrides; its edits cannot be transferred to a workspace")
			d.absent(d.tmp + "/unsafe output")
			review.file("a.txt", corrected)
			review.review("abort").ok()
		}
	})
	workspace(t, "independent outputs resolve relative remotes in the initiating worktree", func(d *desk) {
		d.mkdir(d.tmp + "/development")
		d.git("worktree", "add", "--quiet", "-b", "developer", d.tmp+"/development/linked checkout", "main")
		linked := d.at(d.tmp + "/development/linked checkout")
		d.git("clone", "--quiet", "--bare", ".", d.tmp+"/development/upstream repo.git")
		d.git("remote", "add", "review-remote", "../upstream repo.git")
		d.git("config", "reviewworkflow.remote", "review-remote")
		d.git("remote", "set-url", "--push", "review-remote", "../writable fork.git")
		d.git("remote", "set-url", "--add", "--push", "review-remote", "../backup fork.git")
		published := d.tip + "\trefs/heads/topic"
		d.equal(linked.git("ls-remote", "review-remote", "refs/heads/topic"), published)
		review := linked.review("start", "--isolated", "--offline", "--step", "topic", "main").checkout()
		d.git("worktree", "move", linked.dir, d.tmp+"/development/moved checkout")
		linked.cd(d.tmp + "/development/moved checkout")
		out := finish(review)
		d.equal(out.git("ls-remote", "origin", "refs/heads/topic"), published)
		d.equal(out.git("remote", "get-url", "origin"), linked.dir+"/../upstream repo.git")
		d.equal(out.git("remote", "get-url", "--push", "--all", "origin"), linked.dir+"/../writable fork.git\n"+linked.dir+"/../backup fork.git")
		d.equal(linked.git("remote", "get-url", "review-remote"), "../upstream repo.git")
		linked.on("developer")
	})

	// ---- onto the branch of the PR ----

	workspace(t, "managed finish onto the source stages corrections in a new linked checkout", func(d *desk) {
		review := opened(d)
		review.write("cache.tmp", "reviewer cache\n")
		index := review.tree()
		out := finish(review, "--onto-source")
		out.on("topic")
		received(d, out)
		review.on("review/topic")
		d.equal(review.tree(), index)
		review.file("cache.tmp", "reviewer cache\n")
		d.intact()
	})
	undo := func(d *desk) {
		d.Helper()
		review := opened(d)
		var last *repo
		for _, source := range []string{"existing", "missing", "legacy"} {
			if source == "missing" {
				d.git("branch", "--quiet", "-D", "topic")
			}
			out := finish(review, "--onto-source")
			out.on("topic")
			received(d, out)
			index := out.tree()
			out.write("a.txt", corrected+"later unstaged edit\n")
			out.write("note", "untracked note\n")
			if source == "legacy" {
				d.git("config", "--unset", "branch.review/topic."+undoKey)
			}
			review.review("finish", "--abort").ok()
			out.detached()
			d.equal(out.git("rev-parse", "HEAD"), d.tip)
			d.equal(d.git("rev-parse", "refs/heads/topic"), d.tip)
			d.equal(out.tree(), index)
			out.file("a.txt", corrected+"later unstaged edit\n")
			out.file("note", "untracked note\n")
			review.review("finish", "--destinations", "--porcelain").prints("finish-destination\tworkspace\nfinish-destination\tsource\tequal")
			last = out
		}
		out := finish(review, "--onto-source")
		d.equal(out.dir != last.dir, true)
		received(d, out)
	}
	workspace(t, "managed Undo releases unchanged and newly created source checkouts", undo)
	workspace(t, "managed Undo releases unchanged and newly created source checkouts with reftable", func(d *desk) {
		if !strings.Contains(d.tryGit("refs", "migrate", "-h").all(), "--ref-format") {
			d.Skip("this Git cannot migrate to reftable")
		}
		d.git("refs", "migrate", "--ref-format=reftable")
		undo(d)
	})
	workspace(t, "managed finish updates the source only after staging in the new checkout", func(d *desk) {
		review := opened(d)
		behind(d)
		review.review("finish", "--onto-source").refuses("use --update-source to fast-forward it")
		d.equal(d.git("rev-parse", "topic"), d.first)
		out := finish(review, "--update-source")
		d.equal(d.git("rev-parse", "topic"), d.tip)
		out.on("topic")
		received(d, out)
		d.intact()
		index := out.tree()
		out.write("a.txt", corrected+"later unstaged edit\n")
		review.review("finish", "--abort").ok()
		d.equal(d.git("rev-parse", "topic"), d.first)
		out.detached()
		d.equal(out.git("rev-parse", "HEAD"), d.tip)
		d.equal(out.tree(), index)
		out.file("a.txt", corrected+"later unstaged edit\n")
		review.on("review/topic")
		received(d, finish(review, "--update-source"))
		d.equal(d.git("rev-parse", "topic"), d.tip)
	})
	workspace(t, "managed Finish onto source transfers the exact staged tree", func(d *desk) {
		d.git("config", "--local", "apply.whitespace", "fix")
		review := d.isolated()
		review.write("a.txt", "correction  \n")
		review.write("new file", "\x00\x07binary data\n")
		review.remove("build.tmp")
		review.git("add", "-A")
		want := review.tree()
		out := finish(review, "--onto-source")
		out.on("topic")
		d.equal(out.tree(), want)
		out.file("a.txt", "correction  \n")
		out.file("new file", "\x00\x07binary data\n")
		out.absent("build.tmp")
		d.intact()
	})
	workspace(t, "managed finish onto source keeps undo until its published checkout is available", func(d *desk) {
		review := opened(d)
		out := finish(review, "--onto-source")
		d.rename(out.dir, d.tmp+"/moved-source")
		before := review.snapshot()
		review.review("clean", "--keep-fixes", "topic").refuses(unverified)
		review.sameState(before)
		d.equal(d.meta("topic", undoKey) != "", true)
		d.rename(d.tmp+"/moved-source", out.dir)
		out.git("commit", "--quiet", "-m", "correction")
		review.review("clean", "--keep-fixes", "topic").ok()
		d.reviewBranches("")
		out.on("topic")
		d.equal(out.git("show", "HEAD:a.txt"), strings.TrimSpace(corrected))
	})
	workspace(t, "managed Undo refuses to rewind a source branch with a new commit", func(d *desk) {
		review := opened(d)
		behind(d)
		out := finish(review, "--update-source")
		out.git("commit", "--quiet", "-m", "correction")
		before := review.snapshot()
		review.review("finish", "--abort").fails(1, "error: the PR branch or its checkout changed after finish; the output was preserved")
		review.sameState(before)
		out.on("topic")
		d.equal(d.meta("topic", finishKey), out.dir)
	})
	workspace(t, "managed Undo takes the PR branch back after its checkout was deleted", func(d *desk) {
		review := opened(d)
		behind(d)
		out := finish(review, "--update-source")
		d.equal(d.git("rev-parse", "topic"), d.tip)
		d.remove(out.dir)
		review.review("finish", "--abort").ok()
		d.equal(d.git("rev-parse", "topic"), d.first)
		d.equal(d.meta("topic", finishKey), "")
		review.file("a.txt", corrected)
	})

	// failing is the review with a git that refuses the calls that match.
	failing := func(review *repo, pattern, message string) *repo {
		review.Helper()
		broken := review.at(review.dir)
		broken.wrapGit("case \" $* \" in\n" + pattern + ")\n\techo '" + message + "' >&2\n\texit 1\n\t;;\nesac\nexec \"$REAL_GIT\" \"$@\"\n")
		return broken
	}
	workspace(t, "managed Finish retries a failed source ref update in the same checkout", func(d *desk) {
		review := opened(d)
		behind(d)
		const failure = "test: failed to publish the source ref"
		failing(review, "*' update-ref refs/heads/topic '*", failure).direct("finish", "--update-source").refuses(failure)
		journal, pending := d.meta("topic", undoKey), d.meta("topic", pendingKey)
		from, dir, _ := strings.Cut(journal, " ")
		out := d.at(dir)
		same := func() {
			d.Helper()
			d.equal(from, d.first)
			d.equal(d.git("rev-parse", "topic"), d.first)
			d.equal(d.meta("topic", pendingKey), pending)
			d.equal(d.meta("topic", undoKey), journal)
			d.equal(out.git("show", ":a.txt"), strings.TrimSpace(corrected))
		}
		same()
		d.at(pending).git("replace", d.tip, d.first)
		review.review("finish", "--resume").
			fails(1, "error: workspaces require the original commit objects; effective replacement refs are active")
		same()
		d.at(pending).git("replace", "-d", d.tip)
		d.equal(finish(review, "--resume").dir, out.dir)
		d.equal(d.git("rev-parse", "topic"), d.tip)
		review.review("finish", "--abort").ok()
		d.equal(d.git("rev-parse", "topic"), d.first)
		d.equal(out.git("rev-parse", "HEAD"), d.tip)
	})
	workspace(t, "managed Finish retries failed branch creation in the same checkout", func(d *desk) {
		review := opened(d)
		d.git("branch", "--quiet", "-D", "topic")
		const failure = "test: failed to create the source branch"
		failing(review, "*' switch '*' -c topic '*", failure).direct("finish", "--onto-source").refuses(failure)
		d.noBranch("topic")
		from, dir, _ := strings.Cut(d.meta("topic", undoKey), " ")
		out := d.at(dir)
		d.equal(from, "absent")
		out.detached()
		received(d, out)
		d.equal(finish(review, "--resume").dir, out.dir)
		out.on("topic")
		received(d, out)
	})
	workspace(t, "a workspace finish that cannot complete its output leaves nothing behind", func(d *desk) {
		d.tidy()
		d.review("start", "--offline", "--no-walk", "topic", "main").ok()
		d.write("a.txt", corrected)
		const failure = "test: failed to record the output"
		before := d.snapshot()
		failing(d.repo, "*' refs/review-workspace/finish-tree '*", failure).direct("finish", "--workspace", d.tmp+"/fixes").refuses(failure)
		d.sameState(before)
		d.absent(d.tmp + "/fixes")
		received(d, finish(d.repo, "--workspace", d.tmp+"/fixes"))
	})
	workspace(t, "workspace finish leaves a walkthrough review at its reading position", func(d *desk) {
		d.tidy()
		d.git("switch", "--quiet", "topic")
		d.commit("walkthrough", walkthroughFile, order("a.txt", "build.tmp"))
		tip := d.git("rev-parse", "HEAD")
		d.git("switch", "--quiet", "main")
		d.review("start", "--offline", "topic", "main").ok()
		d.review("next").ok()
		d.write("a.txt", topicText+"review correction\n")
		before := d.porcelain()
		before.position("topic", "walk\tapplied\t2\t3\t3\tbuild.tmp\t0")
		index := d.tree()
		out := finish(d.repo, "--workspace", d.tmp+"/fixes")
		d.equal(out.git("rev-parse", "HEAD"), tip)
		d.equal(out.staged(), "a.txt")
		d.equal(d.meta("topic", "reviewwalkstep"), "2")
		d.equal(d.tree(), index)
		d.review("finish", "--abort").ok()
		d.equal(d.porcelain().stdout, before.stdout)
	})
	workspace(t, "workspace finish refuses a read-only comparison and creates nothing", func(d *desk) {
		d.tidy()
		d.review("compare", "main", "topic", "--no-walk").ok()
		before := d.snapshot()
		d.review("finish", "--workspace", d.tmp+"/fixes").refuses("review/topic is a read-only compare review; there is nothing to write back")
		d.sameState(before)
		d.absent(d.tmp + "/fixes")
	})

	// ---- accept the finish of a review that is in the usual checkout ----

	const extra = "exported correction\nexported new file\nexported file in a subdirectory"
	// exported leaves such a finish, that started in development.
	exported := func(d *desk) *repo {
		d.Helper()
		d.tidy()
		d.git("switch", "--quiet", "-c", "development")
		d.review("start", "--offline", "--no-walk", "topic", "main").ok()
		d.write("a.txt", topicText+"exported correction\n")
		d.write("correction.txt", "exported new file\n")
		d.write("exported/file.txt", "exported file in a subdirectory\n")
		d.write("local.tmp", "keep ignored files\n")
		out := finish(d.repo, "--workspace", d.tmp+"/fixes")
		d.equal(out.added(), extra)
		return out
	}
	accept := []string{"clean", "--keep-fixes", "topic"}
	// accepted: the checkout is back in development, with nothing of the review.
	accepted := func(d *desk) {
		d.Helper()
		d.on("development")
		d.equal(d.git("status", "--porcelain"), "")
		d.equal(d.tree(), d.git("rev-parse", "development^{tree}"))
		d.file("a.txt", baseText)
		d.file("local.tmp", "keep ignored files\n")
		for _, path := range []string{"correction.txt", "exported/file.txt", "build.tmp"} {
			d.absent(path)
		}
		d.reviewBranches("")
		d.equal(d.git("config", "reviewworkflowlocal.topic.reviewed"), d.tip)
	}
	// kept: the command refuses and neither the review nor its output change.
	kept := func(d *desk, out *repo, run func() *result, parts ...string) {
		d.Helper()
		before, outside := d.snapshot(), out.snapshot()
		run().refuses(parts...)
		d.sameState(before)
		d.on("review/topic")
		out.sameState(outside)
	}
	clean := func(d *desk) func() *result { return func() *result { d.Helper(); return d.review(accept...) } }

	workspace(t, "clean keeps the reviewed tip and isolated output after a workspace finish", func(d *desk) {
		d.tidy()
		d.review("start", "--offline", "--no-walk", "topic", "main").ok()
		out := finish(d.repo, "--workspace", d.tmp+"/fixes")
		d.equal(d.git("config", "reviewworkflowlocal.topic.reviewed"), d.tip)
		d.git("switch", "--quiet", "topic")
		index := d.tree()
		d.review(accept...).ok()
		d.on("topic")
		d.equal(d.git("config", "reviewworkflowlocal.topic.reviewed"), d.tip)
		d.equal(d.tree(), index)
		d.equal(out.git("rev-parse", "HEAD"), d.tip)
		d.reviewBranches("")
	})
	workspace(t, "accepting an in place workspace finish restores the starting branch with a clean index", func(d *desk) {
		out := exported(d)
		d.equal(out.tree(), out.git("rev-parse", "refs/review-workspace/finish-tree"))
		out.git("commit", "--quiet", "-m", "keep the exported corrections")
		d.at("exported").review(accept...).ok()
		accepted(d)
		d.equal(out.git("show", "HEAD:correction.txt"), "exported new file")
	})
	workspace(t, "accepting a workspace finish retains the exported tree after the live index changes", func(d *desk) {
		out := exported(d)
		tree := out.tree()
		out.git("reset", "--quiet", "--hard", "HEAD")
		out.absent("correction.txt")
		d.review(accept...).ok()
		accepted(d)
		d.equal(out.git("rev-parse", "refs/review-workspace/finish-tree"), tree)
		d.equal(out.git("show", tree+":correction.txt"), "exported new file")
	})
	workspace(t, "accepting an in place workspace finish refuses new work and an occupied return branch", func(d *desk) {
		out := exported(d)
		d.appendTo("a.txt", "work after finish\n")
		kept(d, out, clean(d), "checkout changed after finish")
		d.equal(d.meta("topic", finishKey), out.dir)
		d.write("a.txt", topicText+"exported correction\n")
		d.git("worktree", "add", "--quiet", d.tmp+"/occupied", "development")
		kept(d, out, clean(d), "return branch 'development' is checked out in another worktree")
		d.git("worktree", "remove", d.tmp+"/occupied")
		d.review(accept...).ok()
		accepted(d)
	})
	workspace(t, "accepting an in place workspace finish requires the recorded output and snapshot", func(d *desk) {
		out := exported(d)
		d.rename(out.dir, d.tmp+"/moved-fixes")
		kept(d, d.at(d.tmp+"/moved-fixes"), clean(d), unverified)
		d.rename(d.tmp+"/moved-fixes", out.dir)
		const recorded = "refs/review-workspace/finish-tree"
		checkpoint := out.git("rev-parse", recorded)
		out.git("update-ref", "-d", recorded)
		kept(d, out, clean(d), "this finish did not complete; run git review finish --abort")
		out.git("update-ref", recorded, checkpoint)
		input := out.git("config", "reviewworkspace.finishinput")
		out.git("config", "--unset", "reviewworkspace.finishinput")
		kept(d, out, clean(d), "undo this finish and run it again")
		out.git("config", "reviewworkspace.finishinput", input)
		d.review(accept...).ok()
		accepted(d)
	})
	workspace(t, "accepting an in place workspace finish protects edits made during checkout", func(d *desk) {
		out := exported(d)
		late := d.at(d.dir)
		late.wrapGit("case \"$*\" in\n'-c core.hooksPath=/dev/null read-tree -m -u '*) printf 'late edit\\n' >>a.txt ;;\nesac\nexec \"$REAL_GIT\" \"$@\"\n")
		index := d.tree()
		late.direct(accept...).refuses("Entry 'a.txt' not uptodate")
		d.on("review/topic")
		d.equal(d.tree(), index)
		d.file("a.txt", topicText+"exported correction\nlate edit\n")
		d.file("correction.txt", "exported new file\n")
		d.equal(out.added(), extra)
	})
	workspace(t, "accepting an in place workspace finish rolls back if the return branch is claimed during checkout", func(d *desk) {
		out := exported(d)
		d.git("worktree", "add", "--quiet", "--detach", d.tmp+"/other", "development")
		claimed := d.at(d.dir)
		claimed.setenv("OTHER", d.tmp+"/other")
		claimed.wrapGit(`if [ "$*" = '-c core.hooksPath=/dev/null switch -q --no-guess --no-overwrite-ignore -- development' ]; then
	(unset GIT_INDEX_FILE; "$REAL_GIT" -C "$OTHER" switch -q development)
fi
exec "$REAL_GIT" "$@"
`)
		// Each version of Git words it differently.
		const taken = "'development' is already "
		d.log.own = map[string]string{`(?m)^fatal: ` + taken + `.*$`: "(development is taken)"}
		kept(d, out, func() *result { return claimed.direct(accept...) }, taken)
		d.at(d.tmp + "/other").on("development")
		d.at(d.tmp+"/other").git("switch", "--quiet", "--detach")
		d.review(accept...).ok()
		accepted(d)
	})
	workspace(t, "accepting an in place workspace finish restores the review if the index cannot be published", func(d *desk) {
		out := exported(d)
		broken := d.at(d.dir)
		broken.inject("mv", "*/index.lock", "fail")
		kept(d, out, func() *result { return broken.review(accept...) }, "could not publish the return checkout index")
		d.contains(filepath.ToSlash(d.injected()), "/work/.git/index.lock")
		d.absent(".git/index.lock")
	})
	workspace(t, "accepting a workspace finish with a locked comments session leaves the review checked out", func(d *desk) {
		d.tidy()
		d.review("start", "--offline", "--no-walk", "topic", "main").ok()
		d.write("a.txt", corrected)
		out := finish(d.repo, "--workspace", d.tmp+"/fixes")
		context := d.meta("topic", "reviewcommentscontext")
		if context == "" {
			context = d.meta("topic", "reviewcommentssession")
		}
		d.mkdir(".git/review-comments/locks/" + context + ".lock")
		kept(d, out, clean(d), "comments context is locked")
		d.equal(d.meta("topic", finishKey), out.dir)
		received(d, out)
	})

	// ---- from a detached HEAD ----

	workspace(t, "accepting a workspace finish returns to the original detached commit", func(d *desk) {
		back := fromDetached(d, "--no-walk")
		d.write("correction.txt", "correction from detached start\n")
		out := finish(d.repo, "--workspace", d.tmp+"/fixes")
		d.review(accept...).ok()
		back()
		d.equal(out.git("show", ":correction.txt"), "correction from detached start")
	})
	workspace(t, "save and continue preserve the detached starting commit of a step review", func(d *desk) {
		back := fromDetached(d, "--step")
		d.write("a.txt", topicText+"saved correction\n")
		d.review("save").ok()
		back()
		d.review("continue", "topic").ok()
		d.on("review/topic")
		d.file("a.txt", topicText+"saved correction\n")
		d.review("abort").ok()
		back()
	})
}

// fromDetached opens a review from a commit without a branch. The function checks
// that the checkout is there again.
func fromDetached(d *desk, mode string) (back func()) {
	d.Helper()
	d.tidy()
	d.git("switch", "--quiet", "--detach", d.base)
	d.commit("detached start", "starting.txt", "starting checkout\n")
	start := d.git("rev-parse", "HEAD")
	d.review("start", "--offline", mode, "topic", "main").ok()
	d.absent("starting.txt")
	return func() {
		d.Helper()
		d.detached()
		d.equal(d.git("rev-parse", "HEAD"), start)
		d.equal(d.git("status", "--porcelain"), "")
		d.file("starting.txt", "starting checkout\n")
		d.noBranch("review/topic")
	}
}

func TestWorkspaceSubmodules(t *testing.T) {
	// children is a repository with two commits.
	children := func(d *desk) (before, after string) {
		d.Helper()
		child := newMain(d.repo, "child")
		child.git("commit", "--quiet", "--allow-empty", "-m", "child")
		before = child.git("rev-parse", "HEAD")
		child.git("commit", "--quiet", "--allow-empty", "-m", "update")
		return before, child.git("rev-parse", "HEAD")
	}
	workspace(t, "isolated finish keeps the staged gitlink with submodule log display", func(d *desk) {
		_, child := children(d)
		d.tidy()
		d.review("start", "--offline", "--no-walk", "topic", "main").ok()
		d.git("-c", "protocol.file.allow=always", "submodule", "--quiet", "add", d.tmp+"/child", "nested")
		d.write("a.txt", corrected)
		d.git("add", "--", "a.txt")
		want := d.tree()
		d.git("config", "diff.submodule", "log")
		out := d.at(d.tmp + "/finished")
		d.equal(d.review("finish", "--workspace", out.dir).ok().out(), out.dir)
		d.equal(out.git("ls-files", "--stage", "--", "nested"), "160000 "+child+" 0\tnested")
		d.equal(out.tree(), want)
		d.equal(d.tree(), want)
		d.equal(d.meta("topic", "reviewworkspacefinish"), out.dir)
	})
	resumed := func(d *desk, isolated bool, mode string) {
		d.Helper()
		const nested = "nested [library] é"
		before, after := children(d)
		d.git("checkout", "--", "a.txt")
		d.git("-c", "protocol.file.allow=always", "submodule", "--quiet", "add", "--", d.tmp+"/child", nested)
		d.at(nested).git("switch", "--quiet", "--detach", before)
		d.git("add", "--", nested)
		d.git("commit", "--quiet", "-m", "pin child")
		d.git("switch", "--quiet", "-c", "nesting")
		d.appendTo("a.txt", "author edit\n")
		d.git("commit", "--quiet", "-am", "edit the source")
		d.git("switch", "--quiet", "main")

		original, childHead := d.repo, before
		if isolated {
			original = d.review("start", "--isolated", "--offline", mode, "nesting", "main").checkout()
			original.git("-c", "protocol.file.allow=always", "submodule", "--quiet", "update", "--init")
			original.at(nested).git("switch", "--quiet", "--detach", after)
			childHead = after
		} else {
			d.review("start", "--in-place", "--offline", mode, "nesting", "main").ok()
		}
		original.git("update-index", "--cacheinfo", "160000,"+after+","+nested)
		const edited = baseText + "author edit\ncorrection with trailing spaces  \n"
		original.write("a.txt", edited)
		d.git("config", "diff.ignoreSubmodules", "all")
		staged := original.git("rev-parse", ":a.txt")
		original.review("save").ok()
		d.equal(d.git("rev-parse", "refs/heads/review-saved/nesting:"+nested), after)
		want := d.git("rev-parse", "refs/heads/review-saved/nesting^{tree}")

		continued := d.review("continue", "nesting").ok()
		again := d.repo
		if isolated {
			again = continued.checkout()
			d.equal(again.dir != original.dir, true)
			d.equal(original.git("rev-parse", ":"+nested), after)
		}
		d.equal(again.git("rev-parse", ":"+nested), after)
		d.equal(again.git("rev-parse", ":a.txt"), staged)
		again.file("a.txt", edited)
		d.equal(original.at(nested).git("rev-parse", "HEAD"), childHead)
		d.reviewBranches("review/nesting")
		finished := again
		if isolated {
			finished = d.at(again.review("finish", "--workspace", d.tmp+"/finished").ok().out())
		} else {
			again.review("finish").ok()
		}
		d.equal(finished.tree(), want)
	}
	workspace(t, "in-place continue and finish keep a staged gitlink ahead of its child checkout", func(d *desk) { resumed(d, false, "--no-walk") })
	workspace(t, "isolated continue restores a saved step gitlink without moving the old child checkout", func(d *desk) { resumed(d, true, "--step") })
	workspace(t, "isolated continue preserves transitions between gitlinks and ordinary paths", func(d *desk) {
		_, child := children(d)
		d.git("checkout", "--", "a.txt")
		d.git("switch", "--quiet", "-c", "kind-changes")
		d.write("vendor/file", "old ordinary file\n")
		d.git("add", "vendor/file")
		d.git("update-index", "--add", "--cacheinfo", "160000,"+child+",nested")
		d.git("commit", "--quiet", "-m", "add a gitlink and an ordinary directory")
		d.git("switch", "--quiet", "main")
		review := d.review("start", "--isolated", "--offline", "--no-walk", "kind-changes", "main").checkout()
		review.git("update-index", "--force-remove", "--", "nested")
		review.write("nested/doc", "ordinary replacement\n")
		review.git("add", "nested/doc")
		review.git("rm", "--quiet", "-r", "--force", "vendor")
		review.git("update-index", "--add", "--cacheinfo", "160000,"+child+",vendor")
		review.write("a.txt", baseText+"other ordinary correction\n")
		review.review("save").ok()
		want := d.git("rev-parse", "review-saved/kind-changes^{tree}")
		again := d.review("continue", "kind-changes").checkout()
		d.equal(again.git("rev-parse", ":vendor"), child)
		d.equal(again.git("show", ":nested/doc"), "ordinary replacement")
		d.equal(again.git("diff", "--name-only"), "a.txt")
		out := d.at(again.review("finish").ok().out())
		d.equal(out.tree(), want)
	})
}
