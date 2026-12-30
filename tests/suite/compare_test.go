package suite

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// `git review compare`: a review of the difference between two commits, that
// nobody can finish because there is no branch to write to.
func TestCompare(t *testing.T) {
	const (
		both    = "app.txt\nmore.txt"
		pending = "refs/worktree/review-compare/pending/"
		drafts  = draftsDir + "compare/"
	)
	// v1.0 is the base; a commit changes app.txt and v2.0 adds more.txt.
	history := func(r *repo) {
		r.commit("base", "app.txt", "a\nb\nc\n")
		r.git("tag", "v1.0")
		r.commit("c1-touch-app", "app.txt", "a\nB\nc\nd\n")
		r.commit("c2-add-more", "more.txt", "more\n")
		r.git("tag", "v2.0")
	}
	base := &template{build: func(r *repo) {
		r.mkdir(r.work)
		for _, setting := range [][2]string{{"user.name", "tester"}, {"user.email", "t@example.com"}, {"core.autocrlf", "false"}} {
			r.git("config", "--global", setting[0], setting[1])
		}
		r.git("init", "--quiet")
		r.git("symbolic-ref", "HEAD", "refs/heads/develop")
		history(r)
	}}
	id := func(r *repo, commit string) string { r.Helper(); return r.git("rev-parse", commit+"^{commit}") }
	compare := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"compare"}, args...)...)
	}
	refused := func(r *repo, args []string, parts ...string) *result {
		r.Helper()
		before := r.snapshot()
		res := r.review(args...).refuses(parts...)
		r.sameState(before)
		return res
	}
	// reading: the open review is this comparison, and nothing can be written back.
	reading := func(r *repo, name, from, to, files string) {
		r.Helper()
		r.on("review/" + name)
		r.equal(r.git("rev-parse", "HEAD"), from)
		r.equal(r.meta(name, "reviewtip"), to)
		r.equal(r.meta(name, "reviewreadonly"), "1")
		r.equal(r.git("write-tree"), r.git("rev-parse", to+"^{tree}"))
		r.equal(r.staged(), files)
		r.equal(r.git("diff", "--name-only"), "")
	}
	hasRef := func(r *repo, ref string, yes bool) {
		r.Helper()
		status := 0
		if !yes {
			status = 1
		}
		r.tryGit("show-ref", "--verify", "--quiet", ref).exits(status)
	}
	// session keeps the commits of an open comparison.
	session := func(r *repo, name string) string {
		r.Helper()
		return "refs/worktree/review-compare/session-key/" + r.gitIn(name, "hash-object", "--stdin")
	}
	prepare := func(r *repo, from, to string) string {
		r.Helper()
		token := compare(r, "--prepare", "--porcelain", "--", from, to).clean().rows("comparison-prepared", 2)
		r.equal(r.git("for-each-ref", "--format=%(refname)", pending), pending+token)
		return token
	}
	release := func(r *repo, token string) {
		r.Helper()
		compare(r, "--release", "--", token).ok()
		hasRef(r, pending+token, false)
	}

	// ---- open ----

	base.run(t, "compare stages the diff between two tags, read-only, clean working tree", func(r *repo) {
		compare(r, "v1.0", "v2.0").ok().says("read-only")
		reading(r, "v2.0", id(r, "v1.0"), id(r, "v2.0"), both)
	})
	base.run(t, "compare resolves arbitrary commit-ish and falls back to a short-hash branch name", func(r *repo) {
		to := id(r, "v2.0~1")
		compare(r, "v1.0", "HEAD~1").ok()
		reading(r, r.git("rev-parse", "--short", to), id(r, "v1.0"), to, "app.txt")
	})
	base.run(t, "compare accepts -- as the end-of-options separator", func(r *repo) {
		compare(r, "--", "v1.0", "v2.0").ok()
		reading(r, "v2.0", id(r, "v1.0"), id(r, "v2.0"), both)
	})
	base.run(t, "compare abort and save restore the detached checkout that opened them", func(r *repo) {
		r.git("branch", "release-base", "v1.0")
		r.git("switch", "--quiet", "--detach", "v2.0")
		r.commit("detached start", "starting.txt", "detached checkout\n")
		start := id(r, "HEAD")
		back := func() {
			r.Helper()
			r.tryGit("symbolic-ref", "--quiet", "HEAD").exits(1)
			r.equal(id(r, "HEAD"), start)
			r.file("starting.txt", "detached checkout\n")
			r.equal(r.git("status", "--porcelain"), "")
			r.gone("v2.0")
		}
		compare(r, "--no-walk", "release-base", "v2.0").ok()
		r.review("abort").ok()
		back()
		compare(r, "--step", "release-base", "v2.0").ok()
		r.review("save").ok()
		back()
		r.equal(r.git("config", "branch.review-saved/v2.0.reviewreturncommit"), start)
	})
	base.run(t, "compare needs two commit-ish", func(r *repo) {
		refused(r, []string{"compare", "v1.0"}, "two commit-ish")
		refused(r, []string{"compare"}, "two commit-ish")
	})
	base.run(t, "compare rejects an unknown commit-ish", func(r *repo) {
		refused(r, []string{"compare", "v1.0", "nope-no-such"}, "unknown commit: nope-no-such")
	})
	base.run(t, "compare refuses identical commit-ish", func(r *repo) {
		refused(r, []string{"compare", "v2.0", "v2.0"}, "same commit")
	})
	base.run(t, "compare refuses when a review branch already exists", func(r *repo) {
		compare(r, "v1.0", "v2.0").ok()
		r.git("switch", "--quiet", "--discard-changes", "develop")
		refused(r, []string{"compare", "v1.0", "v2.0"}, "already exists")
	})
	base.run(t, "compare -h prints usage and exits 0", func(r *repo) {
		compare(r, "-h").clean().says("usage: git review compare")
	})

	// ---- read only ----

	for name, args := range sorted(map[string][]string{
		"git review finish refuses on a read-only compare":  {"v1.0", "v2.0"},
		"git review finish refuses on a --step compare too": {"v1.0", "v2.0", "--step"},
	}) {
		base.run(t, name, func(r *repo) {
			compare(r, args...).ok()
			refused(r, []string{"finish"}, "read-only", "nothing to write back")
		})
	}
	base.run(t, "status --porcelain emits a readonly record on a compare review", func(r *repo) {
		compare(r, "v1.0", "v2.0").ok()
		r.equal(r.porcelain().rows("readonly"), "readonly")
	})
	base.run(t, "save and continue keep the readonly marker of a compare", func(r *repo) {
		compare(r, "v1.0", "v2.0").ok()
		r.review("save").ok()
		r.equal(r.git("config", "branch.review-saved/v2.0.reviewreadonly"), "1")
		r.review("continue", "v2.0").ok()
		reading(r, "v2.0", id(r, "v1.0"), id(r, "v2.0"), both)
		r.equal(r.porcelain().rows("readonly"), "readonly")
	})

	base.run(t, "compare refuses to open over edits, staged or not, and over a new file", func(r *repo) {
		open := []string{"compare", "v1.0", "v2.0"}
		const why = "error: you have local changes; commit or stash them first"
		original := r.read("app.txt")
		r.write("app.txt", "mine\n")
		refused(r, open, why)
		r.git("add", "app.txt")
		refused(r, open, why)
		r.git("reset", "--quiet")
		r.write("app.txt", original)
		r.write("mine.txt", "mine\n")
		refused(r, open, why)
		r.file("mine.txt", "mine\n")
		r.remove("mine.txt")
		r.review(open...).ok()
	})

	// ---- by commits and by a walkthrough ----

	base.run(t, "compare --step reads the first commit and stages the full range", func(r *repo) {
		compare(r, "v1.0", "v2.0", "--step").ok().says("[1/2]", "c1-touch-app")
		reading(r, "v2.0", id(r, "v1.0"), id(r, "v2.0"), both)
	})
	base.run(t, "compare --step walks forward with git review next to the end", func(r *repo) {
		compare(r, "v1.0", "v2.0", "--step").ok()
		r.review("next").ok().says("[2/2]", "c2-add-more")
		before := r.snapshot()
		r.review("next").ok().says("no more commits")
		r.sameState(before)
		reading(r, "v2.0", id(r, "v1.0"), id(r, "v2.0"), both)
	})
	base.run(t, "compare --step walks back with git review prev", func(r *repo) {
		compare(r, "v1.0", "v2.0", "--step").ok()
		r.review("next").ok()
		r.review("prev").ok().says("[1/2]", "c1-touch-app")
		reading(r, "v2.0", id(r, "v1.0"), id(r, "v2.0"), both)
	})
	base.run(t, "compare enters walk mode and its total includes files the walkthrough does not annotate", func(r *repo) {
		r.branch("wt-fixture", "v2.0")
		r.commit("walkthrough", walkthroughFile, order("app.txt"))
		compare(r, "v1.0", "wt-fixture").ok().says("[1/3] app.txt\n",
			"not in the walkthrough are added to the end of the reading order: .review/walkthrough.md more.txt")
		r.equal(r.meta("wt-fixture", "reviewmode"), "walk")
		r.equal(r.meta("wt-fixture", "reviewwalkcount"), "3")
		r.review("next").ok().says("[2/3] .review/walkthrough.md  (uncovered)\n")
		r.review("next").ok().says("[3/3] more.txt  (uncovered)\n")
	})

	// ---- names that mean more than one thing ----

	base.run(t, "compare uses exact candidate refs when local remote and tag tips differ", func(r *repo) {
		r.branch("feature", "v1.0")
		r.commit("local", "local.txt", "local\n")
		r.git("tag", "feature", "v2.0")
		r.git("update-ref", "refs/remotes/upstream/feature", id(r, "v2.0"))
		r.git("remote", "add", "upstream", r.tmp+"/unused.git")
		r.git("config", "reviewworkflow.remote", "upstream")
		r.equal(lines(r.review("config", "--porcelain").clean().stdout, "candidate-ref\tfeature\t"),
			"candidate-ref\tfeature\tlocal\trefs/heads/feature\ncandidate-ref\tfeature\tremote\trefs/remotes/upstream/feature")
		compare(r, "--no-walk", "--", "v1.0", "refs/remotes/upstream/feature").ok()
		reading(r, "upstream/feature", id(r, "v1.0"), id(r, "v2.0"), both)
		r.equal(r.meta("upstream/feature", "reviewdraft"), "feature")
		r.review("abort").ok()
		compare(r, "--no-walk", "--", "v1.0", "refs/heads/feature").ok()
		reading(r, "feature", id(r, "v1.0"), id(r, "refs/heads/feature"), "local.txt")
	})
	base.run(t, "compare accepts the exact ref of a remote-only candidate", func(r *repo) {
		r.git("update-ref", "refs/remotes/origin/remote-only", id(r, "v2.0"))
		r.equal(lines(r.review("config", "--porcelain").clean().stdout, "candidate-ref\tremote-only\t"),
			"candidate-ref\tremote-only\tremote\trefs/remotes/origin/remote-only")
		compare(r, "--step", "--", "v1.0", "refs/remotes/origin/remote-only").ok()
		reading(r, "origin/remote-only", id(r, "v1.0"), id(r, "v2.0"), both)
		r.equal(r.meta("origin/remote-only", "reviewdraft"), "remote-only")
	})
	base.run(t, "compare sources list tags after the branches, newest version first", func(r *repo) {
		r.git("tag", "v1.9", "v1.0")
		r.git("tag", "-a", "-m", "annotated", "v1.10", "v1.0")
		r.git("branch", "v1.9", "v2.0")
		sources := compare(r, "--sources", "--porcelain").clean()
		_, tags, _ := strings.Cut(sources.out(), "compare-tag\t")
		var want []string
		for _, tag := range []string{"v2.0", "v1.10", "v1.9", "v1.0"} {
			want = append(want, tag+"\trefs/tags/"+tag)
		}
		r.equal(tags, strings.Join(want, "\ncompare-tag\t"))
		r.equal(sources.rows("compare-source"), "compare-source\tdevelop\tlocal\t-\trefs/heads/develop\ncompare-source\tv1.9\tlocal\t-\trefs/heads/v1.9")
		compare(r, "--no-walk", "--", "refs/tags/v1.10", "refs/tags/v2.0").ok()
		reading(r, "v2.0", id(r, "v1.0"), id(r, "v2.0"), both)
		r.review("abort").ok()
		compare(r, "--no-walk", "--", "refs/tags/v1.9", "refs/heads/v1.9").ok()
		reading(r, "v1.9", id(r, "v1.0"), id(r, "v2.0"), both)
	})

	// ---- the ends stay where they were ----

	context := func(r *repo, target string, args ...string) (still func()) {
		r.Helper()
		r.git("branch", "chosen-base", "v1.0")
		lower, upper := id(r, "v1.0"), id(r, target)
		compare(r, append(args, "--", "chosen-base", target)...).ok()
		r.git("update-ref", "refs/heads/chosen-base", upper)
		still = func() {
			r.Helper()
			r.on("review/" + target)
			r.equal(lines(r.porcelain().stdout, "comparison"),
				"comparison\t"+lower+"\t"+upper+"\ncomparison-base\tchosen-base\ncomparison-target\t"+target)
			r.equal(lines(r.review("status").clean().stdout, "  from ", "  to "),
				"  from    chosen-base ("+lower+")\n  to      "+target+" ("+upper+")")
			r.equal(r.meta(target, "reviewcomparebase"), lower)
		}
		still()
		r.review("save").ok()
		r.equal(r.git("config", "branch.review-saved/"+target+".reviewcomparebase"), lower)
		r.review("continue", target).ok()
		still()
		return still
	}
	base.run(t, "compare whole retains its original endpoints after refs move and save continue", func(r *repo) {
		context(r, "v2.0", "--no-walk")
		r.equal(r.meta("v2.0", "reviewmode"), "")
	})
	base.run(t, "compare step retains its original endpoints after refs move and save continue", func(r *repo) {
		still := context(r, "v2.0", "--step")
		r.review("next").ok()
		r.equal(r.meta("v2.0", "reviewreadstep"), "2")
		r.equal(r.meta("v2.0", "reviewstep"), "tip")
		still()
	})
	base.run(t, "compare walk retains its original endpoints after refs move and save continue", func(r *repo) {
		r.branch("walk-context", "v2.0")
		r.commit("walkthrough", walkthroughFile, order("app.txt"))
		context(r, "walk-context")
		r.equal(r.meta("walk-context", "reviewmode"), "walk")
	})

	// ---- a comparison prepared before it opens ----

	remote := func(r *repo, branches ...string) *repo {
		r.Helper()
		r.at(r.tmp).git("init", "--quiet", "--bare", r.tmp+"/remote.git")
		r.git("remote", "add", "isolated", r.tmp+"/remote.git")
		r.git(append([]string{"push", "--quiet", "isolated"}, branches...)...)
		return r.at(r.tmp + "/remote.git")
	}
	base.run(t, "prepared compare fetches exactly the selected history and pins it for the session", func(r *repo) {
		remote(r, "v1.0^{commit}:refs/heads/topic", "v1.0^{commit}:refs/heads/other")
		r.git("fetch", "--quiet", "isolated")
		// The server advances like with another contributor.
		r.at(r.tmp).git("clone", "--quiet", "--branch", "topic", r.tmp+"/remote.git", "author")
		author := r.at(r.tmp + "/author")
		author.commit("server update", "app.txt", "a\nB from server\nc\n")
		author.git("push", "--quiet", "origin", "HEAD:refs/heads/topic", "HEAD:refs/heads/other")
		tip, before := id(author, "HEAD"), id(r, "refs/remotes/isolated/topic")
		stored := func(yes bool) {
			r.Helper()
			status := 0
			if !yes {
				status = 1
			}
			r.tryGit("cat-file", "-e", tip).exits(status)
		}
		tracking := func() {
			r.Helper()
			r.equal(r.git("for-each-ref", "--format=%(refname) %(objectname)", "refs/remotes/isolated/"),
				"refs/remotes/isolated/other "+before+"\nrefs/remotes/isolated/topic "+before)
		}
		stored(false)
		fetched := r.read(".git/FETCH_HEAD")
		r.equal(lines(compare(r, "--sources", "--porcelain").clean().stdout, "compare-source\ttopic\t"),
			"compare-source\ttopic\tremote\tisolated\tfetch:isolated:topic\ncompare-source\ttopic\tcached\tisolated\trefs/remotes/isolated/topic")
		ends := []string{"refs/remotes/isolated/topic", "fetch:isolated:topic"}
		state := r.snapshot()
		token := prepare(r, ends[0], ends[1])
		r.unchanged(state, "branch", "head", "index", "worktree", "config")
		tracking()
		stored(true)
		r.file(".git/FETCH_HEAD", fetched)
		refused(r, []string{"compare", "--prepared=" + token, "--no-walk", "--", ends[0], "fetch:isolated:other"}, "prepared comparison does not match")
		compare(r, "--prepared="+token, "--no-walk", "--", ends[0], ends[1]).ok()
		reading(r, "isolated/topic", before, tip, "app.txt")
		release(r, token)
		pin := session(r, "isolated/topic")
		hasRef(r, pin, true)
		r.review("save").ok()
		hasRef(r, pin, true)
		r.review("continue", "isolated/topic").ok()
		r.review("comments", "add", "--document", "local", "--path", "app.txt", "--side", "head",
			"--start-line", "2", "--end-line", "2", "--text", "Keep this range.").ok()
		r.review("abort").ok()
		hasRef(r, pin, false)
		tracking()

		// The comment keeps the commits alive; without it, nothing does.
		r.git("reflog", "expire", "--expire=now", "--expire-unreachable=now", "--all")
		r.git("gc", "--quiet", "--prune=now")
		stored(true)
		retained := r.git("for-each-ref", "--format=%(refname)", "refs/worktree/review-compare/comments/")
		local := []string{"--document", "local", "--context", retained[strings.LastIndex(retained, "/")+1:], "--entry", "1"}
		r.contains(r.review(append([]string{"comments", "diff", "--porcelain"}, local...)...).clean().rows("comment-blob"),
			"comment-blob\tapp.txt\thead\tpresent\t")
		r.review(append([]string{"comments", "delete"}, local...)...).ok()
		hasRef(r, retained, false)
		r.git("gc", "--quiet", "--prune=now")
		stored(false)
	})
	base.run(t, "prepared remote compare leaves a missing FETCH_HEAD absent", func(r *repo) {
		remote(r, "develop:refs/heads/develop", "v2.0^{commit}:refs/heads/topic")
		r.git("update-ref", "-d", "refs/remotes/isolated/topic")
		r.git("config", "--file", r.tmp+"/compare-global", "fetch.prune", "true")
		r.git("config", "--global", "includeIf.gitdir:"+r.git("rev-parse", "--absolute-git-dir")+".path", r.tmp+"/compare-global")
		r.absent(".git/FETCH_HEAD")
		token := prepare(r, "v1.0", "fetch:isolated:topic")
		r.equal(id(r, pending+token+"^2"), id(r, "v2.0"))
		r.on("develop")
		r.equal(r.git("status", "--porcelain"), "")
		r.absent(".git/FETCH_HEAD")
		hasRef(r, "refs/remotes/isolated/topic", false)
	})
	base.run(t, "compare refreshes the upstream of a renamed tracking branch", func(r *repo) {
		server := remote(r, "v1.0^{commit}:refs/heads/actual", "v2.0^{commit}:refs/heads/alias")
		r.git("config", "--replace-all", "remote.isolated.fetch", "+actual:refs/remotes/isolated/alias")
		r.git("fetch", "--quiet", "isolated")
		cached, tip := id(r, "v1.0"), id(r, "v2.0^")
		r.equal(id(r, "refs/remotes/isolated/alias"), cached)
		server.git("update-ref", "refs/heads/actual", tip)
		r.equal(lines(compare(r, "--sources", "--porcelain").clean().stdout, "compare-source\talias\t"),
			"compare-source\talias\tremote\tisolated\tfetch:isolated:alias\ncompare-source\talias\tcached\tisolated\trefs/remotes/isolated/alias")
		ends := []string{"--", "refs/remotes/isolated/alias", "fetch:isolated:alias"}
		token := prepare(r, ends[1], ends[2])
		compare(r, append([]string{"--prepared=" + token, "--no-walk"}, ends...)...).ok()
		reading(r, "isolated/alias", cached, tip, "app.txt")
		r.equal(id(r, "refs/remotes/isolated/alias"), cached)
		release(r, token)

		r.git("config", "--add", "remote.isolated.fetch", "+refs/heads/*:refs/remotes/isolated/*")
		compare(r, append([]string{"--prepare", "--porcelain"}, ends...)...).fails(1, "error: ambiguous fetch refspecs for isolated/alias")
		r.equal(r.git("for-each-ref", pending), "")
		r.equal(r.staged(), "app.txt")
		server.git("update-ref", "-d", "refs/heads/alias")
		token = prepare(r, ends[1], ends[2])
		r.equal(id(r, pending+token+"^2"), tip)
		r.equal(id(r, "refs/remotes/isolated/alias"), cached)
	})
	base.run(t, "prepared compare rejects a changed replacement before opening or drafting", func(r *repo) {
		token := prepare(r, "v1.0", "v2.0")
		lower := id(r, "v1.0")
		r.git("replace", lower, r.git("commit-tree", "v2.0^{tree}", "-m", "replacement"))
		before := r.snapshot()
		for _, args := range [][]string{{"compare", "--prepared=" + token, "--no-walk", "--", "v1.0", "v2.0"},
			{"walkthrough", "draft", "--compare", "--prepared=" + token, "--", "v1.0", "v2.0"}} {
			r.review(args...).fails(1, "error: comparison ancestry has changed; prepare the comparison again")
			r.sameState(before)
			r.absent(".git/review-walkthrough")
			hasRef(r, pending+token, true)
		}
		r.git("replace", "-d", lower)
		compare(r, "--prepared="+token, "--no-walk", "--", "v1.0", "v2.0").ok()
		reading(r, "v2.0", lower, id(r, "v2.0"), both)
	})
	base.run(t, "compare clean only drops the refs owned by the removed session", func(r *repo) {
		r.git("tag", "c1", "v2.0^")
		for _, target := range []string{"c1", "v2.0"} {
			token := prepare(r, "v1.0", target)
			compare(r, "--prepared="+token, "--no-walk", "--", "v1.0", target).ok()
			release(r, token)
			if target == "c1" {
				r.git("switch", "--quiet", "--discard-changes", "develop")
			}
		}
		r.git("branch", "--quiet", "-D", "review/c1")
		hasRef(r, session(r, "c1"), true)
		r.review("clean", "--keep-fixes").ok()
		hasRef(r, session(r, "c1"), false)
		hasRef(r, session(r, "v2.0"), true)
		r.on("review/v2.0")
	})
	base.run(t, "prepared compare keeps a saved parent name and an active descendant read only", func(r *repo) {
		r.git("branch", "topic", "v2.0")
		token := prepare(r, "v1.0", "topic")
		compare(r, "--prepared="+token, "--", "v1.0", "topic").ok()
		release(r, token)
		r.review("save").ok()
		r.git("branch", "-m", "topic", "topic/next")
		token = prepare(r, "v1.0", "topic/next")
		compare(r, "--prepared="+token, "--step", "--", "v1.0", "topic/next").ok()
		release(r, token)
		reading(r, "topic/next", id(r, "v1.0"), id(r, "v2.0"), both)
		refused(r, []string{"finish", "--destinations", "--porcelain"}, "error: review/topic/next is a read-only compare review;")
		r.review("clean", "--keep-fixes").ok()
		hasRef(r, session(r, "topic"), true)
		hasRef(r, session(r, "topic/next"), true)
		r.review("abort").ok()
		hasRef(r, session(r, "topic/next"), false)
		hasRef(r, session(r, "topic"), true)
		r.review("continue", "topic").ok()
		reading(r, "topic", id(r, "v1.0"), id(r, "v2.0"), both)
	})
	base.run(t, "prepared compare pin failure leaves checkout and preparation intact", func(r *repo) {
		r.git("branch", "topic", "v2.0")
		token := prepare(r, "v1.0", "topic")
		pin := session(r, "topic")
		r.git("update-ref", pin+"/occupied", "v1.0")
		open := []string{"compare", "--prepared=" + token, "--", "v1.0", "topic"}
		refused(r, open, "'"+pin+"/occupied' exists; cannot create '"+pin+"'", "error: could not create review/topic")
		r.equal(r.git("status", "--porcelain"), "")
		hasRef(r, pending+token, true)
		r.git("update-ref", "-d", pin+"/occupied")
		r.review(open...).ok()
		reading(r, "topic", id(r, "v1.0"), id(r, "v2.0"), both)
	})

	// ---- a walkthrough of one's own for a comparison ----

	probe := func(r *repo, ends ...string) *result {
		r.Helper()
		return r.review(append([]string{"config", "--porcelain", "--compare", "--"}, ends...)...).clean()
	}
	// offers checks everything that can be done with a comparison.
	offers := func(res *result, want ...string) {
		res.r.Helper()
		got := strings.ReplaceAll(res.rows("offer", 2, 3), "\t", " ")
		res.r.equal(got, strings.Join(want, "\n"))
	}
	draft := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"walkthrough", "draft"}, args...)...)
	}
	only := func(r *repo) string {
		r.Helper()
		found, err := filepath.Glob(filepath.Join(r.path(drafts), "*.md"))
		if err != nil || len(found) != 1 {
			r.Fatalf("expected one draft: %v %v", found, err)
		}
		return drafts + filepath.Base(found[0])
	}
	// fill completes the only draft and returns its name.
	fill := func(r *repo) (path, name string) {
		r.Helper()
		path = only(r)
		head, _, found := strings.Cut(r.read(path), "## Heads-up")
		r.equal(found, true)
		r.write(path, head+"## Heads-up\n\nRead the app first.\n\n## 1. app.txt\n> key\nApplication change.\n\n## 2. more.txt\nSupporting file.\n")
		return path, strings.TrimSuffix(strings.TrimPrefix(path, draftsDir), ".md")
	}
	base.run(t, "compare offers are resolved for exact endpoints without configured base or writes", func(r *repo) {
		before := r.snapshot()
		offers(probe(r, "v1.0", "v2.0"), "draft available", "step available", "whole available")
		r.unchanged(before)
		r.absent(".git/review-walkthrough")
	})
	base.run(t, "compare draft creates resumes builds and starts the pinned comparison", func(r *repo) {
		before := r.snapshot()
		draft(r, "--compare", "--", "v1.0", "v2.0").ok()
		r.sameState(before)
		resumed := probe(r, "v1.0", "v2.0")
		offers(resumed, "draft-resume available", "step available", "whole available")
		r.contains(resumed.stdout, "\tcompare\tfull\tfresh")
		_, name := fill(r)
		draft(r, "--build", "--compare", "--", name).ok()
		offers(probe(r, name), "walk recommended", "keys available", "step available", "whole available")
		from, to := id(r, "v1.0"), id(r, "v2.0")
		r.git("tag", "-f", "v2.0", "v1.0")
		compare(r, "--draft", "--", name).ok()
		reading(r, "v2.0", from, to, both)
		r.equal(r.meta("v2.0", "reviewcomparebase"), from)
		r.equal(r.meta("v2.0", "reviewdraft"), name)
		r.equal(r.meta("v2.0", "reviewmode"), "walk")
	})
	base.run(t, "compare draft round trips pinned SHA256 endpoints and the exact staged diff", func(r *repo) {
		r.mkdir(r.tmp + "/sha256")
		r = r.at(r.tmp + "/sha256")
		if r.tryGit("init", "--quiet", "--object-format=sha256").status != 0 {
			r.Skip("this Git has no SHA-256 repositories")
		}
		r.git("symbolic-ref", "HEAD", "refs/heads/develop")
		history(r)
		from, to := id(r, "v1.0"), id(r, "v2.0")
		r.equal(len(from), 64)
		want := r.git("diff", "--binary", from, to)
		draft(r, "--compare", "--", "v1.0", "v2.0").ok()
		_, name := fill(r)
		draft(r, "--build", "--compare", "--", name).ok()
		offers(probe(r, "v1.0", "v2.0"), "walk recommended", "keys available", "step available", "whole available")
		r.git("tag", "-f", "v2.0", "v1.0")
		compare(r, "--draft", "--", name).ok()
		reading(r, "v2.0", from, to, both)
		r.equal(r.git("diff", "--cached", "--binary"), want)
	})
	base.run(t, "compare draft keeps selectors that would close or change its instruction block", func(r *repo) {
		r.commit("a --> b, 100%25", "app.txt", "A\nB\nC\n")
		r.commit("last", "more.txt", "more\nlast\n")
		const selector = "develop^{/a --> b, 100%25}"
		from, to := id(r, "v1.0"), id(r, "develop~1")
		r.equal(id(r, selector), to)
		draft(r, "--compare", "--", "v1.0", selector).ok()
		_, name := fill(r)
		draft(r, "--build", "--compare", "--", name).ok()
		again := probe(r, name)
		r.equal(again.rows("draft-title", 3), "v1.0 → "+selector)
		offers(again, "walk recommended", "keys available", "step available", "whole available")
		r.equal(probe(r, "v1.0", selector).rows("offer"), again.rows("offer"))
		compare(r, "--draft", "--", name).ok()
		r.equal(r.git("rev-parse", "HEAD"), from)
		r.equal(r.git("write-tree"), r.git("rev-parse", to+"^{tree}"))
	})
	base.run(t, "compare draft updates when either endpoint moves without touching branch drafts", func(r *repo) {
		r.git("branch", "target", "v2.0")
		r.git("branch", "from", "v1.0")
		const mine = draftsDir + "target.md"
		r.write(mine, "private branch order\n")
		draft(r, "--compare", "--", "from", "target").ok()
		path, _ := fill(r)
		r.git("branch", "-f", "from", "v2.0~1")
		offers(probe(r, "from", "target"), "walk recommended", "draft-update available", "step available", "whole available")
		draft(r, "--compare", "--", "from", "target").ok()
		r.file(mine, "private branch order\n")
		r.equal(only(r), path)
		r.equal(lines(r.read(path), "## ", "Supporting", "Application"), "## 2. more.txt\nSupporting file.")
		r.lacks(probe(r, "target", "from").rows("offer", 2)+"\n", "step\n")
		r.on("develop")
	})
	base.run(t, "invalid compare probes and draft contexts fail without changing git state", func(r *repo) {
		refused(r, []string{"config", "--porcelain", "--compare", "--", "v1.0", "missing"}, "error: unknown commit: missing")
		refused(r, []string{"walkthrough", "draft", "--compare", "--local", "--", "v1.0", "v2.0"}, "--compare cannot be combined")
		refused(r, []string{"compare", "--draft", "--", "../outside"}, "not a comparison draft")
		r.absent(".git/review-walkthrough")
	})
	base.run(t, "compare draft survives save continue and CRLF without false update offers", func(r *repo) {
		draft(r, "--compare", "--", "v1.0", "v2.0").ok()
		path, name := fill(r)
		draft(r, "--build", "--compare", "--", name).ok()
		body := strings.ReplaceAll(r.read(path), "\n", "\r\n")
		r.write(path, body)
		again := probe(r, "v1.0", "v2.0")
		r.equal(again.rows("draft-title"), fmt.Sprintf("draft-title\t%s\tv1.0 → v2.0", name))
		offers(again, "walk recommended", "keys available", "step available", "whole available")
		compare(r, "--draft", "--", name).ok()
		refused(r, []string{"walkthrough", "draft", "--local"}, "--compare cannot be combined")
		draft(r, "--build").ok()
		r.review("save").ok()
		r.absent(path)
		saved := r.read(".git/review-saved-walkthrough/" + name + ".md")
		r.review("continue", "v2.0").ok()
		r.file(path, saved)
		reading(r, "v2.0", id(r, "v1.0"), id(r, "v2.0"), both)
		r.equal(r.meta("v2.0", "reviewdraft"), name)
		r.equal(r.meta("v2.0", "reviewmode"), "walk")
	})
	base.run(t, "compare offers use exact base file set and author keys in that range only", func(r *repo) {
		r.commit("walkthrough", walkthroughFile, order("app.txt > key"))
		r.git("tag", "guided")
		before := r.snapshot()
		complete := probe(r, "v1.0", "guided")
		offers(complete, "walk available", "keys available", "draft available", "step available", "whole available")
		r.equal(lines(complete.rows("offer"), "offer\twalk\t"), "offer\twalk\tavailable\t1\t2")
		offers(probe(r, "v2.0~1", "guided"), "draft available", "step available", "whole available")
		r.unchanged(before)
		r.absent(".git/review-walkthrough")
	})
	base.run(t, "compare prepares an independent copy of an unfinished branch reading order", func(r *repo) {
		r.git("branch", "target", "v2.0")
		const mine, body = draftsDir + "target.md", "# Walkthrough\n\n## 1. app.txt\nMy existing why.\n\n## ?. more.txt\n<!-- why -->\n"
		r.write(mine, body)
		before := r.snapshot()
		first := probe(r, "v1.0", "target")
		offers(first, "walk available", "draft available", "step available", "whole available")
		r.equal(lines(first.rows("offer"), "offer\twalk\t"), "offer\twalk\tavailable\t1\t2")
		draft(r, "--compare", "--", "v1.0", "target").ok()
		r.file(mine, body)
		r.contains(r.read(only(r)), "## 1. app.txt\nMy existing why.\n")
		r.contains(r.read(only(r)), "\n## ?. more.txt\n")
		offers(probe(r, "v1.0", "target"), "walk available", "draft-resume available", "step available", "whole available")
		r.sameState(before)
	})
	base.run(t, "compare starts from the reading order of the branch, however it is named", func(r *repo) {
		r.git("branch", "feature/target", "v2.0")
		remote(r, "feature/target")
		r.git("fetch", "--quiet", "isolated")
		const mine = draftsDir + "feature/target.md"
		r.write(mine, "# Walkthrough\n\n## 1. app.txt\nMy existing why.\n\n## 2. more.txt\nAnother why.\n")
		for _, target := range []string{"feature/target", "refs/heads/feature/target", "isolated/feature/target", "refs/remotes/isolated/feature/target", "fetch:isolated:feature/target"} {
			token := compare(r, "--prepare", "--porcelain", "--", "v1.0", target).clean()
			// It is complete: there is nothing to draft.
			offers(token, "walk recommended", "step available", "whole available")
			compare(r, "--release", "--", token.rows("comparison-prepared", 2)).ok()
		}
		// A commit has no reading order, and a finished one of another range is not it.
		offers(probe(r, "v1.0", "v2.0"), "draft available", "step available", "whole available")
	})
	base.run(t, "compare does not offer a draft for an empty content difference", func(r *repo) {
		r.git("commit", "--quiet", "--allow-empty", "-m", "same-content")
		before := r.snapshot()
		offers(probe(r, "v2.0", "develop"), "step available", "whole available")
		r.unchanged(before)
		r.absent(".git/review-walkthrough")
	})
}
