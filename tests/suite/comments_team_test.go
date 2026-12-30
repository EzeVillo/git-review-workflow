package suite

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Several people with a repository each. Only commits that go through a real bare
// remote cross from one to another: nobody sees another's private Git directory.

// team is a remote whose feature/comments has a walkthrough and a Shared document
// with two comments, plus what each member wrote since.
type team struct {
	*commented
	remote string
	// capture is the commit that the first comment is about; seed has the document.
	capture, seed string
	// What a member's comment looks like in the document and in its recipe.
	block, recipe map[string]string
	body          string
}

var (
	seeded       team
	teamTemplate = &template{build: func(r *repo) {
		base, tip := buildCommented(r)
		seeded = team{commented: &commented{repo: r, base: base, tip: tip}, remote: "/team/remote.git"}
		seeded.sow()
		seeded.repo = nil
	}}
)

const (
	firstQuestion = "Initial team question"
	secondNote    = "Unchanged team note"
	fixesBranch   = "review-fixes/feature/comments"
	mustChoose    = "error: choose --new-context or --use-context before writing comments"
	sharedClash   = "Merge conflict in .review/comments.md"
	shared        = ".review/comments.md"
)

func (tm *team) sow() {
	tm.Helper()
	tm.git("switch", "--quiet", "feature/comments")
	tm.write(".review/walkthrough.md", "# Walkthrough\n\n## 1. sample.txt\nRead the change.\n\n## 2. other file.txt\nRead the addition.\n")
	tm.git("add", ".review/walkthrough.md")
	tm.git("commit", "--quiet", "-m", "Author reading order")
	tm.capture = tm.git("rev-parse", "HEAD")
	tm.git("switch", "--quiet", "main")
	tm.start("whole")
	tm.add("shared", firstQuestion, "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "2")
	tm.add("shared", secondNote)
	tm.refresh()
	tm.review("finish").ok()
	tm.body = tm.read(shared)
	tm.git("commit", "--quiet", "-m", "Initial shared discussion")
	tm.git("switch", "--quiet", "feature/comments")
	tm.git("merge", "--quiet", "--ff-only", fixesBranch)
	tm.seed = tm.git("rev-parse", "HEAD")
	tm.git("switch", "--quiet", "main")
	tm.git("clone", "--quiet", "--bare", "--no-hardlinks", tm.work, tm.tmp+tm.remote)
}

func teams(t *testing.T, name string, fn func(*team)) {
	t.Helper()
	teamTemplate.run(t, name, func(r *repo) {
		tm := seeded
		c := *seeded.commented
		c.repo = r
		tm.commented, tm.remote = &c, r.tmp+seeded.remote
		tm.block, tm.recipe = map[string]string{}, map[string]string{}
		fn(&tm)
	})
}

// clone is a new member, with the branches that `git clone` creates.
func (tm *team) clone(name string) *commented {
	tm.Helper()
	tm.git("clone", "--quiet", "--no-hardlinks", tm.remote, tm.tmp+"/team/"+name)
	return tm.member(name)
}

func (tm *team) member(name string) *commented {
	tm.Helper()
	member := tm.at(tm.tmp + "/team/" + name)
	member.work = member.git("rev-parse", "--show-toplevel")
	member.git("config", "reviewworkflow.base", "main")
	member.git("config", "user.name", name)
	member.git("config", "user.email", name+"@example.invalid")
	return member
}

// join is clone with a local feature/comments.
func (tm *team) join(name string) *commented {
	tm.Helper()
	member := tm.clone(name)
	member.git("branch", "feature/comments", "origin/feature/comments")
	return member
}

// begins opens a review of a branch that already has a walkthrough.
func (r *commented) begins(mode string, args ...string) {
	r.Helper()
	flags := map[string][]string{"whole": {"--no-walk"}, "step": {"--step"}, "walk": nil}[mode]
	r.review(append(append([]string{"start"}, flags...), args...)...).ok()
}

func recipe(res *result) string {
	res.r.Helper()
	return res.clean().rows("comment-diff", 3, 4) + "\n" + res.rows("comment-blob")
}

func (r *commented) bodies() string {
	r.Helper()
	res := r.comments("entries", "--document", "shared", "--porcelain").clean()
	var bodies []string
	for body := range strings.SplitSeq(res.rows("comment-body", 3), "\n") {
		if body != "" {
			bodies = append(bodies, body)
		}
	}
	return strings.Join(bodies, "\n")
}

// writes adds a private note, a question for everybody and a correction.
func (tm *team) writes(member *commented, name string) {
	tm.Helper()
	member.add("local", "TEAM_PRIVATE_"+name)
	member.add("shared", name+" question", "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "2")
	member.refresh()
	tm.equal(member.context, tm.context)
	member.write(name+"-fix.txt", name+" correction\n")
	body := member.read(member.shared)
	tm.block[name] = body[strings.Index(body, "\n## 3.")+1:]
	tm.recipe[name] = recipe(member.diff("shared", "3"))
}

// publishes finishes the review and pushes it as feedback-<name>.
func (tm *team) publishes(member *commented, name string) {
	tm.Helper()
	member.review("finish").ok()
	tm.equal(member.git("rev-parse", "HEAD"), tm.seed)
	tm.equal(member.staged(), shared+"\n"+name+"-fix.txt")
	member.git("commit", "--quiet", "-m", name+" feedback")
	member.git("push", "--quiet", "origin", "HEAD:refs/heads/feedback-"+name)
}

func (r *repo) conflicts(revision string) {
	r.Helper()
	res := r.tryGit("merge", "--no-edit", revision).exits(1)
	r.contains(res.stdout, "CONFLICT (content): "+sharedClash)
	r.equal(r.git("diff", "--name-only", "--diff-filter=U"), shared)
}

// resolves is what an author does by hand: the original discussion followed by
// the block of each member, byte for byte.
func (tm *team) resolves(member *commented, message string, names ...string) {
	tm.Helper()
	body := tm.body
	for _, name := range names {
		body += "\n" + tm.block[name]
	}
	member.write(shared, body)
	member.git("add", shared)
	member.git("commit", "--quiet", "-m", message)
}

// private: what was written in Local never entered a commit of the remote.
func (tm *team) private() {
	tm.Helper()
	tm.at(tm.remote).tryGit("log", "--all", "--format=", "-p", "-G", "TEAM_PRIVATE_").prints("")
}

// reads checks that someone new gets everybody's comments, with their history.
func (tm *team) reads(names ...string) {
	tm.Helper()
	reader := tm.join("reader")
	reader.begins("whole", "feature/comments")
	reader.refresh()
	tm.equal(reader.context, tm.context)
	tm.absent(reader.local)
	want, numbers := firstQuestion+"\n"+secondNote, "1\n2"
	for i, name := range names {
		want += "\n" + name + " question"
		numbers += "\n" + strconv.Itoa(i+3)
		reader.file(name+"-fix.txt", name+" correction\n")
		tm.equal(recipe(reader.diff("shared", strconv.Itoa(i+3))), tm.recipe[name])
	}
	tm.equal(reader.bodies(), want)
	reader.comments("renumber", "--document", "shared").ok()
	tm.equal(reader.comments("entries", "--document", "shared", "--porcelain").clean().rows("comment-entry", 3), numbers)
	tm.private()
}

func TestCommentsTeamCollaboration(t *testing.T) {
	for _, c := range []struct{ name, mode, order string }{
		{"three stale reviewers preserve existing discussion in ABC order", "whole", "alice bob carol"},
		{"three stale reviewers preserve existing discussion in CBA order", "whole", "carol bob alice"},
		{"three stale reviewers preserve existing discussion in BAC order", "whole", "bob alice carol"},
		{"three step reviewers retain repeated numbers and original recipes", "step", "alice bob carol"},
		{"three walk reviewers retain repeated numbers and original recipes", "walk", "carol bob alice"},
	} {
		teams(t, "comments team "+c.name, func(tm *team) {
			author := tm.join("author")
			for _, name := range []string{"alice", "bob", "carol"} {
				member := tm.join(name)
				member.begins(c.mode, "--offline", "feature/comments")
				tm.equal(member.git("config", sessionBranch+"reviewtip"), tm.seed)
				tm.writes(member, name)
				tm.publishes(member, name)
			}
			author.git("switch", "--quiet", "feature/comments")
			author.git("fetch", "--quiet", "origin")
			order := strings.Fields(c.order)
			author.git("merge", "--quiet", "--ff-only", "origin/feedback-"+order[0])
			for i := 1; i < len(order); i++ {
				author.conflicts("origin/feedback-" + order[i])
				tm.resolves(author, "Author resolves shared feedback", order[:i+1]...)
			}
			author.git("push", "--quiet", "origin", "feature/comments")
			tm.reads(order...)
		})
	}

	teams(t, "comments team rejected stale push preserves feedback for explicit merge and retry", func(tm *team) {
		alice, bob := tm.join("alice"), tm.join("bob")
		alice.begins("whole", "--offline", "feature/comments")
		tm.writes(alice, "alice")
		tm.publishes(alice, "alice")
		alice.git("push", "--quiet", "origin", "HEAD:refs/heads/feature/comments")
		tm.equal(bob.git("rev-parse", "feature/comments"), tm.seed)
		bob.begins("whole", "--offline", "feature/comments")
		tm.writes(bob, "bob")
		tm.publishes(bob, "bob")
		bob.refresh()
		local, index, tip := bob.read(bob.local), bob.git("ls-files", "--stage"), bob.git("rev-parse", "HEAD")
		bob.contains(bob.tryGit("push", "origin", "HEAD:refs/heads/feature/comments").exits(1).stderr, "[rejected]")
		tm.equal(bob.git("rev-parse", "HEAD"), tip)
		tm.equal(bob.git("ls-files", "--stage"), index)
		bob.file(bob.local, local)
		bob.git("fetch", "--quiet", "origin")
		bob.conflicts("origin/feature/comments")
		tm.resolves(bob, "Resolve feedback after rejected push", "alice", "bob")
		bob.git("push", "--quiet", "origin", "HEAD:refs/heads/feature/comments")
		tm.reads("alice", "bob")
	})

	for _, mode := range []string{"whole", "step", "walk"} {
		teams(t, "comments team saved "+mode+" review keeps its baseline while another reviewer publishes", func(tm *team) {
			alice, bob := tm.join("alice"), tm.join("bob")
			bob.begins(mode, "--offline", "feature/comments")
			tm.writes(bob, "bob")
			bob.refresh()
			prepared, guard, sharedBody, local, localBody := bob.shared, bob.guard, bob.read(bob.shared), bob.local, bob.read(bob.local)
			intact := func() {
				tm.Helper()
				bob.refresh()
				tm.equal(bob.shared+"\n"+bob.local+"\n"+bob.guard, prepared+"\n"+local+"\n"+guard)
				bob.file(prepared, sharedBody)
				bob.file(local, localBody)
			}
			bob.review("save").ok()
			alice.begins("whole", "--offline", "feature/comments")
			tm.writes(alice, "alice")
			tm.publishes(alice, "alice")
			alice.git("push", "--quiet", "origin", "HEAD:refs/heads/feature/comments")
			bob.git("fetch", "--quiet", "origin")
			bob.git("branch", "--force", "feature/comments", "origin/feature/comments")
			bob.review("continue", "feature/comments").ok()
			tm.equal(bob.git("config", sessionBranch+"reviewtip"), tm.seed)
			intact()
			before := bob.snapshot()
			bob.contains(bob.review("finish", "--onto-source").exits(1).stderr, "local feature/comments is not at the reviewed tip")
			tm.equal(bob.git("rev-parse", "feature/comments"), bob.git("rev-parse", "origin/feature/comments"))
			bob.tryGit("config", sessionBranch+"reviewundohead").exits(1)
			tm.equal(bob.git("for-each-ref", "refs/review-undo/feature/comments/"), "")
			bob.unchanged(before, "branch", "head", "index", "staged", "unstaged", "worktree")
			intact()
			tm.publishes(bob, "bob")
			alice.git("switch", "--quiet", "feature/comments")
			alice.git("merge", "--quiet", "--ff-only", fixesBranch)
			alice.git("fetch", "--quiet", "origin")
			alice.conflicts("origin/feedback-bob")
			tm.resolves(alice, "Resolve saved stale review", "alice", "bob")
			alice.git("push", "--quiet", "origin", "feature/comments")
			tm.reads("alice", "bob")
		})
	}

	for resolution, name := range map[string]string{
		"alice": "explicit deletion resolution does not revive a stale reply",
		"bob":   "explicit reply resolution survives a competing deletion",
	} {
		teams(t, "comments team "+name, func(tm *team) {
			const reply = "Bob answers the initial question"
			author, alice, bob := tm.join("author"), tm.join("alice"), tm.join("bob")
			alice.begins("whole", "--offline", "feature/comments")
			alice.comments("delete", "--document", "shared", "--entry", "1").ok()
			alice.review("finish").ok()
			alice.git("commit", "--quiet", "-m", "Alice deletes initial question")
			alice.git("push", "--quiet", "origin", "HEAD:refs/heads/feedback-alice")
			bob.begins("whole", "--offline", "feature/comments")
			bob.refresh()
			bob.write(bob.shared, strings.Replace(bob.read(bob.shared), firstQuestion, reply, 1))
			bob.review("finish").ok()
			bob.git("commit", "--quiet", "-m", "Bob replies to stale initial question")
			bob.git("push", "--quiet", "origin", "HEAD:refs/heads/feedback-bob")
			author.git("switch", "--quiet", "feature/comments")
			author.git("fetch", "--quiet", "origin")
			author.git("merge", "--quiet", "--ff-only", "origin/feedback-alice")
			author.conflicts("origin/feedback-bob")
			author.write(shared, author.tryGit("show", "origin/feedback-"+resolution+":"+shared).ok().stdout)
			author.git("add", shared)
			author.git("commit", "--quiet", "-m", "Author explicitly resolves deletion versus reply")
			author.git("push", "--quiet", "origin", "feature/comments")
			reader := tm.join("reader")
			reader.begins("whole", "--offline", "feature/comments")
			want := secondNote
			if resolution == "bob" {
				want = reply + "\n" + secondNote
			}
			tm.equal(reader.bodies(), want)
			reader.review("finish").ok()
			tm.equal(reader.git("status", "--porcelain"), "")
			reader.lacks(reader.read(shared), firstQuestion)
			tm.private()
		})
	}

	teams(t, "comments team unresolved shared merge is unreadable until the author resolves it", func(tm *team) {
		author := tm.join("author")
		for _, name := range []string{"alice", "bob"} {
			member := tm.join(name)
			member.begins("whole", "--offline", "feature/comments")
			tm.writes(member, name)
			tm.publishes(member, name)
		}
		author.git("switch", "--quiet", "feature/comments")
		author.git("fetch", "--quiet", "origin")
		author.git("merge", "--quiet", "--ff-only", "origin/feedback-alice")
		author.conflicts("origin/feedback-bob")
		before := author.snapshot()
		res := author.comments("status", "--porcelain").ok()
		author.contains("\n"+res.rows("comments-document", 4, 5, 6)+"\n", "\nshared\tpresent\tunreadable\n")
		author.equal(res.rows("comments-count"), "")
		author.equal(res.rows("comments-diagnostic", 3), "read")
		const unresolved = "error: repository Shared has unresolved merge conflicts"
		author.comments("entries", "--document", "shared", "--porcelain").fails(1, unresolved)
		author.diff("shared", "1").fails(1, unresolved)
		author.unchanged(before)
		tm.resolves(author, "Resolve unreadable shared merge", "alice", "bob")
		author.git("push", "--quiet", "origin", "feature/comments")
		tm.reads("alice", "bob")
	})
}

func TestCommentsTeamHistoryTransfer(t *testing.T) {
	for choice, name := range map[string]string{
		"comments": "cherry-pick of comments alone transfers prose and original references",
		"code":     "cherry-pick of code alone does not transfer private or new shared prose",
		"both":     "cherry-pick of code and comments transfers each exactly once",
	} {
		teams(t, "comments team "+name, func(tm *team) {
			alice := tm.join("alice")
			alice.begins("whole", "--offline", "feature/comments")
			tm.writes(alice, "alice")
			alice.review("finish").ok()
			alice.git("commit", "--quiet", "-m", "Publish comments separately", "--", shared)
			commits := map[string]string{"comments": alice.git("rev-parse", "HEAD")}
			alice.git("commit", "--quiet", "-m", "Publish code separately")
			commits["code"] = alice.git("rev-parse", "HEAD")
			alice.git("push", "--quiet", "origin", "HEAD:refs/heads/feedback-alice")
			author := tm.join("author")
			author.git("switch", "--quiet", "feature/comments")
			author.write("author.txt", "Author advances independently\n")
			author.git("add", "author.txt")
			author.git("commit", "--quiet", "-m", "Advance before cherry-pick")
			if choice == "both" {
				author.git("cherry-pick", commits["comments"], commits["code"])
			} else {
				author.git("cherry-pick", commits[choice])
			}
			author.git("push", "--quiet", "origin", "feature/comments")
			reader := tm.join("reader")
			reader.begins("whole", "--offline", "feature/comments")
			reader.refresh()
			tm.equal(reader.context, tm.context)
			tm.absent(reader.local)
			want := firstQuestion + "\n" + secondNote
			if choice != "code" {
				want += "\nalice question"
				tm.equal(recipe(reader.diff("shared", "3")), tm.recipe["alice"])
			}
			tm.equal(reader.bodies(), want)
			if choice == "comments" {
				reader.absent("alice-fix.txt")
			} else {
				reader.file("alice-fix.txt", "alice correction\n")
			}
			tm.private()
		})
	}

	for change, name := range map[string]string{"rename": "renamed", "delete": "deleted", "rewrite": "rewritten"} {
		teams(t, "comments team "+name+" file keeps the original observation diff", func(tm *team) {
			author := tm.join("author")
			author.git("switch", "--quiet", "feature/comments")
			blob := author.git("rev-parse", tm.capture+":sample.txt")
			switch change {
			case "rename":
				author.rename("sample.txt", "renamed.txt")
			case "delete":
				author.remove("sample.txt")
			case "rewrite":
				author.write("sample.txt", "Completely rewritten\n")
			}
			author.git("add", "-A")
			author.git("commit", "--quiet", "-m", "Author changes the file after the observation")
			author.git("push", "--quiet", "origin", "feature/comments")
			reader := tm.join("reader")
			reader.begins("whole", "--offline", "feature/comments")
			reader.refresh()
			before := reader.snapshot()
			reader.contains(reader.diff("shared", "1").clean().stdout, "comment-blob\tsample.txt\thead\tpresent\t"+blob+"\n")
			diff := reader.comments("diff", "--document", "shared", "--entry", "1").clean()
			reader.contains(diff.stdout, "\n+changed\n")
			reader.lacks(diff.stdout, "Completely rewritten")
			reader.unchanged(before)
		})
	}

	teams(t, "comments team shallow checkout reads public prose without fetching missing history", func(tm *team) {
		source := "file://" + tm.remote
		if !strings.HasPrefix(tm.remote, "/") {
			source = "file:///" + tm.remote
		}
		tm.git("clone", "--quiet", "--depth", "1", "--branch", "feature/comments", source, tm.tmp+"/team/reader")
		reader := tm.member("reader")
		tm.equal(reader.git("rev-parse", "--is-shallow-repository"), "true")
		before := reader.snapshot()
		tm.equal(reader.bodies(), firstQuestion+"\n"+secondNote)
		reader.diff("shared", "1").fails(5, historyMissing)
		reader.unchanged(before)
		reader.absent(".git/review-comments")
	})

	for eol, name := range map[string]string{"true": "CRLF", "input": "input"} {
		teams(t, "comments team imported Shared delivers under "+name+" checkout conversion", func(tm *team) {
			alice := tm.join("alice")
			alice.git("config", "core.autocrlf", eol)
			// Both content filters are deliberately hostile. Capture and delivery
			// must not run them or use the working copy as the staged blob source.
			alice.git("config", "filter.hostile.clean", "echo clean-filter-invoked >&2; exit 1")
			alice.git("config", "filter.hostile.smudge", "echo smudge-filter-invoked >&2; exit 1")
			alice.write(".git/info/attributes", shared+" filter=hostile\n")
			alice.begins("whole", "--offline", "feature/comments")
			alice.comments("add", "--document", "shared", "--text", "Cross-platform reply").ok()
			alice.refresh()
			prepared, body := alice.shared, alice.read(alice.shared)
			// Avoid invoking filters in the independent code-extraction phase. The
			// original imported Shared still has the EOL conversion of this clone.
			alice.write(".git/info/attributes", shared+" -filter\n")
			alice.review("finish").ok()
			tm.equal(alice.comments("status", "--porcelain").ok().rows("comments-delivery", 3), "delivered")
			tm.equal(alice.stagedShared(), body)
			alice.absent(prepared)
			alice.review("finish", "--abort").ok()
			alice.file(prepared, body)
			alice.review("abort").ok()
			tm.equal(alice.git("status", "--porcelain"), "")
		})
	}

	teams(t, "comments team two real linked worktrees keep separate session custody", func(tm *team) {
		left := tm.join("alice")
		left.git("branch", "feature/parallel", "feature/comments")
		left.git("worktree", "add", "--quiet", "-b", "linked-home", tm.tmp+"/team/linked", "main")
		right := left.at(tm.tmp + "/team/linked")
		left.begins("whole", "--offline", "feature/comments")
		left.add("local", "Left private observation")
		left.add("shared", "Left shared observation")
		left.refresh()
		right.begins("whole", "--offline", "feature/parallel")
		right.add("local", "Right private observation")
		right.add("shared", "Right shared observation")
		right.refresh()
		if left.local == right.local {
			tm.Fatal("both worktrees share a document")
		}
		local, sharedPath, localBody, sharedBody := right.local, right.shared, right.read(right.local), right.read(right.shared)
		right.review("save").ok()
		left.review("abort").ok()
		left.absent(left.local)
		left.absent(left.shared)
		right.file(local, localBody)
		right.file(sharedPath, sharedBody)
		right.review("continue", "feature/parallel").ok()
		right.refresh()
		tm.equal(right.local+"\n"+right.shared, local+"\n"+sharedPath)
		right.review("finish").ok()
		right.contains(right.read(shared), "\nRight shared observation\n")
		right.lacks(right.read(shared), "Left shared observation")
		right.review("finish", "--abort").ok()
		right.review("abort").ok()
		right.absent(local)
		right.absent(sharedPath)
	})

	for _, mode := range []string{"whole", "step", "walk"} {
		teams(t, "comments team active "+mode+" review remains pinned while the author rebases", func(tm *team) {
			author, bob := tm.join("author"), tm.join("bob")
			bob.begins(mode, "--offline", "feature/comments")
			tm.writes(bob, "bob")
			bob.refresh()
			guard, body, tip := bob.guard, bob.read(bob.shared), bob.git("config", sessionBranch+"reviewtip")
			author.git("switch", "--quiet", "main")
			author.write("advance.txt", "Advanced main\n")
			author.git("add", "advance.txt")
			author.git("commit", "--quiet", "-m", "Advance integration base")
			author.git("push", "--quiet", "origin", "main")
			author.git("switch", "--quiet", "feature/comments")
			author.git("rebase", "--quiet", "main")
			author.git("push", "--quiet", "--force-with-lease", "origin", "feature/comments")
			bob.git("fetch", "--quiet", "origin")
			bob.git("branch", "--force", "feature/comments", "origin/feature/comments")
			bob.refresh()
			tm.equal(bob.guard, guard)
			tm.equal(bob.git("config", sessionBranch+"reviewtip"), tip)
			if bob.git("rev-parse", "origin/feature/comments") == tip {
				tm.Fatal("expected a rebased branch")
			}
			bob.file(bob.shared, body)
			tm.publishes(bob, "bob")
			tm.equal(bob.git("rev-parse", "HEAD^"), tip)
			tm.equal(bob.git("rev-parse", "feature/comments"), bob.git("rev-parse", "origin/feature/comments"))
			tm.equal(recipe(bob.diff("shared", "3")), tm.recipe["bob"])
			tm.private()
		})
	}
}

func TestCommentsTeamBranchReuse(t *testing.T) {
	for integration, name := range map[string]string{
		"ff": "is fresh after fast-forward", "merge": "is fresh after merge", "squash": "needs explicit choice after squash",
	} {
		teams(t, "comments team deleted branch name "+name+" integration", func(tm *team) {
			const sentinel = "TEAM_PRIVATE_previous"
			author, alice := tm.join("author"), tm.join("alice")
			alice.begins("whole", "--offline", "feature/comments")
			alice.add("local", sentinel)
			alice.refresh()
			context := alice.context
			alice.review("finish").ok()
			alice.review("clean").ok()
			alice.refresh()
			previous, body := alice.local, alice.read(alice.local)
			alice.git("switch", "--quiet", "main")
			author.git("switch", "--quiet", "main")
			author.integrate("feature/comments", integration)
			author.git("push", "--quiet", "origin", "main")
			author.git("push", "--quiet", "origin", "--delete", "feature/comments")
			author.git("branch", "-D", "feature/comments")
			author.git("switch", "--quiet", "-c", "feature/comments")
			author.write("next-pr.txt", "A different PR under the same name\n")
			author.git("add", "next-pr.txt")
			author.git("commit", "--quiet", "-m", "Recreate source branch for new PR")
			author.git("push", "--quiet", "origin", "feature/comments")
			alice.begins("whole", "feature/comments")
			identity := alice.comments("status", "--porcelain").ok().rows("comments-identity", 2)
			if integration == "squash" {
				alice.equal(identity, "ambiguous")
				before := alice.snapshot()
				alice.comments("add", "--document", "local", "--text", "Must require a choice").fails(1, mustChoose)
				alice.unchanged(before)
				alice.add("local", "New PR observation", "--new-context")
			} else {
				alice.equal(identity, "fresh")
				alice.add("local", "New PR observation")
			}
			alice.refresh()
			if alice.context == context {
				tm.Fatal("expected another context")
			}
			alice.lacks(alice.read(alice.local), sentinel)
			alice.absent(alice.shared)
			alice.file(previous, body)
			alice.review("abort").ok()
			alice.file(previous, body)
			tm.private()
		})
	}
}

// integrate brings a branch into the current one in one of the three usual ways.
func (r *repo) integrate(branch, strategy string) {
	r.Helper()
	switch strategy {
	case "ff":
		r.git("merge", "--quiet", "--ff-only", branch)
	case "merge":
		r.git("merge", "--quiet", "--no-ff", branch, "-m", "Integrate")
	case "squash":
		r.git("merge", "--quiet", "--squash", branch)
		r.git("commit", "--quiet", "-m", "Squash")
	}
}

func TestCommentsTeamContextChoice(t *testing.T) {
	// Alice already reviewed the pull request, and a different one copies its
	// portable document.
	const private = "TEAM_PRIVATE_original"
	const copied = "feature/copied"
	copyDocument := func(tm *team, member *commented, body string) {
		tm.Helper()
		member.git("switch", "--quiet", "-c", copied, "main")
		member.write(shared, body)
		member.write("different.txt", "A different PR\n")
		member.git("add", ".")
		member.git("commit", "--quiet", "-m", "Unrelated PR copies the portable document")
		member.git("switch", "--quiet", "main")
	}
	known := func(name string, fn func(tm *team, alice *commented, retained string)) {
		teams(t, "comments "+name, func(tm *team) {
			alice := tm.join("alice")
			alice.begins("whole", "--offline", "feature/comments")
			alice.add("local", private)
			alice.review("finish").ok()
			alice.review("clean", "--keep-fixes", "feature/comments").ok()
			alice.refresh()
			retained, body := alice.local, alice.read(alice.local)
			alice.git("switch", "--quiet", "main")
			fn(tm, alice, body)
			alice.file(retained, body)
		})
	}

	known("copied known context with incompatible history requires a choice", func(tm *team, alice *commented, _ string) {
		copyDocument(tm, alice, tm.body)
		alice.begins("whole", "--offline", copied)
		before := alice.snapshot()
		res := alice.comments("status", "--porcelain").ok()
		alice.equal(res.rows("comments-identity", 2), "ambiguous")
		alice.equal(res.rows("comments-candidate", 2), tm.context)
		alice.comments("add", "--document", "local", "--text", "Do not mix implicitly").fails(1, mustChoose)
		alice.unchanged(before)
	})

	known("explicit new context preserves incoming Shared and separates old Local through undo", func(tm *team, alice *commented, _ string) {
		copyDocument(tm, alice, tm.body)
		alice.begins("whole", "--offline", copied)
		alice.add("local", "Independent PR observation", "--new-context")
		alice.refresh()
		if alice.context == tm.context {
			tm.Fatal("expected another context")
		}
		prepared := alice.shared
		alice.lacks(alice.read(alice.local), private)
		alice.equal(alice.bodies(), firstQuestion+"\n"+secondNote)
		// All bytes except the portable identity remain unchanged.
		rebound := strings.ReplaceAll(tm.body, tm.context, alice.context)
		alice.file(prepared, rebound)
		alice.review("finish").ok()
		alice.equal(alice.stagedShared(), rebound)
		alice.review("finish", "--abort").ok()
		alice.file(prepared, rebound)
		alice.review("abort").ok()
		alice.equal(alice.tryGit("show", copied+":"+shared).ok().stdout, tm.body)
	})

	known("explicit continuation of copied context restores Local but uses incoming Shared", func(tm *team, alice *commented, _ string) {
		incoming := strings.Replace(tm.body, firstQuestion, "Author answer in copied PR", 1)
		copyDocument(tm, alice, incoming)
		alice.begins("whole", "--offline", copied)
		alice.add("local", "Explicitly continue", "--use-context", tm.context)
		alice.refresh()
		alice.equal(alice.context, tm.context)
		alice.contains(alice.read(alice.local), private)
		alice.file(alice.shared, incoming)
		alice.review("abort").ok()
	})

	known("renamed branch with compatible history continues without a choice", func(tm *team, alice *commented, retained string) {
		alice.git("branch", "feature/renamed", "feature/comments")
		alice.begins("whole", "--offline", "feature/renamed")
		alice.refresh()
		alice.equal(alice.context, tm.context)
		alice.file(alice.local, retained)
		alice.add("local", "Compatible renamed branch")
		alice.equal(strings.Count(alice.read(alice.local), private), 1)
	})

	known("new context rebinds only the real preamble preserving BOM CRLF examples and EOF", func(tm *team, alice *commented, _ string) {
		document := func(context string) string {
			return strings.ReplaceAll("\ufeff# Comments\n\n<!-- git-review-comments v1\ncontext "+context+
				"\n-->\n\n## 7. Keep prose\n\nLiteral context "+tm.context+
				"\n```md\n<!-- git-review-comments v1\ncontext "+tm.context+"\n-->\n```\nNo final newline", "\n", "\r\n")
		}
		copyDocument(tm, alice, document(tm.context))
		alice.begins("whole", "--offline", copied)
		alice.comments("init", "--document", "local", "--new-context").ok()
		alice.refresh()
		if alice.context == tm.context {
			tm.Fatal("expected another context")
		}
		alice.file(alice.shared, document(alice.context))
	})

	teams(t, "comments fresh clone accepts copied Shared without private provenance or Local adoption", func(tm *team) {
		author := tm.join("author")
		copyDocument(tm, author, tm.body)
		author.git("push", "--quiet", "origin", copied)
		reader := tm.join("reader")
		reader.begins("whole", copied)
		reader.refresh()
		reader.equal(reader.context, tm.context)
		reader.absent(reader.local)
		reader.file(reader.shared, tm.body)
	})
}

func TestCommentsTeamRestart(t *testing.T) {
	teams(t, "comments team killed publisher keeps prose and code for explicit lock recovery and undo", func(tm *team) {
		alice := tm.join("alice")
		alice.begins("whole", "--offline", "feature/comments")
		tm.writes(alice, "alice")
		alice.refresh()
		prepared, local, context := alice.shared, alice.local, alice.context
		sharedBody, localBody := alice.read(prepared), alice.read(local)
		alice.inject("mv", "*/current", "barrier")
		finishing := alice.beginDirect("finish")
		alice.arrived()
		lock := alice.git("rev-parse", "--absolute-git-dir") + "/review-comments/locks/" + context + ".lock"
		alice.equal(lines(alice.read(lock+"/owner"), "pid\t"), "pid\t"+strconv.Itoa(finishing.cmd.Process.Pid))
		finishing.kill()
		alice.resume()
		if res := finishing.wait(); res.status == 0 {
			res.report("expected a killed process")
		}
		finished := func() {
			alice.Helper()
			alice.on(fixesBranch)
			alice.equal(alice.git("rev-parse", "HEAD"), tm.seed)
			alice.equal(alice.staged(), shared+"\nalice-fix.txt")
			alice.equal(alice.stagedShared(), sharedBody)
		}
		finished()
		alice.file(prepared, sharedBody)
		alice.file(local, localBody)
		// Unknown locks are never stolen merely because a PID looks dead. This is
		// the explicit recovery of a publisher that the test knows is dead.
		alice.review("finish", "--abort").fails(1, "error: comments context is locked")
		alice.present(lock + "/owner")
		alice.remove(lock)
		alice.review("finish", "--abort").ok()
		alice.refresh()
		alice.file(alice.shared, sharedBody)
		alice.file(alice.local, localBody)
		alice.review("finish").ok()
		finished()
		alice.git("commit", "--quiet", "-m", "Recovered publisher feedback")
		alice.equal(alice.git("rev-list", "--count", tm.seed+"..HEAD"), "1")
		alice.git("push", "--quiet", "origin", "HEAD:refs/heads/feature/comments")
		tm.reads("alice")
	})
}

// history runs the fixture that the tests of the other clients also use.
func (r *commented) history(root string, args ...string) {
	r.Helper()
	script, err := filepath.Abs("../helpers/comments-team-history.sh")
	if err != nil {
		r.Fatal(err)
	}
	r.exec("", shell, append([]string{filepath.ToSlash(script), args[0], root}, args[1:]...)...).ok()
}

func TestCommentsTeamFlow(t *testing.T) {
	branch := func(author *commented, name string) {
		author.Helper()
		author.git("switch", "--quiet", "-c", name, "main")
		author.write(name+".txt", name+"\n")
		author.git("add", name+".txt")
		author.git("commit", "--quiet", "-m", name)
		author.git("push", "--quiet", "origin", name)
		author.git("switch", "--quiet", "main")
	}
	bare := func(r *commented) *team {
		r.Helper()
		tm := &team{commented: r, remote: r.tmp + "/team/remote.git"}
		r.mkdir(r.tmp + "/team")
		r.git("clone", "--quiet", "--bare", r.work, tm.remote)
		return tm
	}

	for _, mode := range []string{"whole", "step", "walk"} {
		for strategy, name := range sorted(map[string]string{"ff": "fast forward", "merge": "merge commit", "squash": "squash"}) {
			comments(t, "comments team "+mode+" flow survives "+name+" and branches before and after merge", func(r *commented) {
				r.git("switch", "--quiet", "feature/comments")
				r.write(".review/walkthrough.md", "# Walkthrough\n\n## 1. sample.txt\n\nRead the change.\n\n## 2. other file.txt\n\nRead the addition.\n")
				r.git("add", ".review/walkthrough.md")
				r.git("commit", "--quiet", "-m", "walkthrough")
				r.git("switch", "--quiet", "main")
				tm := bare(r)
				author := tm.clone("author")
				branch(author, "before-merge")

				alice := tm.clone("alice")
				alice.begins(mode, "feature/comments")
				alice.add("local", "TEAM_PRIVATE_alice")
				alice.add("shared", "Alice asks", "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "2")
				alice.refresh()
				context, prepared := alice.context, alice.shared
				observed := alice.diff("shared", "1").clean().rows("comment-diff", 4)
				alice.equal(alice.git("diff", "--name-only"), "")
				alice.review("save").ok()
				alice.on("main")
				alice.review("continue", "feature/comments").ok()
				alice.refresh()
				alice.equal(alice.context+"\n"+alice.shared, context+"\n"+prepared)
				if mode == "step" {
					alice.review("next").ok()
				}
				alice.appendTo("sample.txt", "Alice correction\n")
				alice.review("finish").ok()
				alice.on(fixesBranch)
				alice.equal(alice.staged(), shared+"\nsample.txt")
				alice.present(shared)
				alice.git("commit", "--quiet", "-m", "Alice correction and shared question")
				alice.git("push", "--quiet", "origin", "HEAD:refs/heads/alice-feedback")

				author.git("fetch", "--quiet", "origin")
				author.git("switch", "--quiet", "-c", "feature/comments", "origin/feature/comments")
				author.git("merge", "--quiet", "--ff-only", "origin/alice-feedback")
				author.write(shared, strings.Replace(author.read(shared), "Alice asks", "Author answers", 1))
				author.git("add", shared)
				author.git("commit", "--quiet", "-m", "Author answers in a separate commit")
				author.git("push", "--quiet", "origin", "feature/comments")

				bob := tm.clone("bob")
				bob.begins(mode, "feature/comments")
				bob.comments("init", "--document", "shared").ok()
				bob.refresh()
				bob.equal(bob.context, context)
				bob.absent(bob.local)
				bob.equal(bob.bodies(), "Author answers")
				bob.equal(bob.diff("shared", "1").clean().rows("comment-diff", 4), observed)
				bob.add("shared", "Bob follow-up")
				bob.review("finish").ok()
				bob.git("add", shared)
				bob.git("commit", "--quiet", "-m", "Bob follow-up")
				bob.git("push", "--quiet", "origin", "HEAD:refs/heads/bob-feedback")

				author.git("fetch", "--quiet", "origin")
				author.git("merge", "--quiet", "--ff-only", "origin/bob-feedback")
				author.git("push", "--quiet", "origin", "feature/comments")
				author.git("switch", "--quiet", "main")
				author.integrate("feature/comments", strategy)
				author.git("push", "--quiet", "origin", "main")
				branch(author, "after-merge")

				carol := tm.clone("carol")
				for _, name := range []string{"before-merge", "after-merge"} {
					carol.begins("whole", name)
					carol.equal(carol.comments("status", "--porcelain").ok().rows("comments-identity", 2), "fresh")
					carol.add("shared", "Carol on "+name)
					carol.refresh()
					if carol.context == context {
						carol.Fatal("expected another context")
					}
					carol.equal(carol.bodies(), "Carol on "+name)
					carol.review("abort").ok()
				}
				tm.private()
			})
		}
	}

	// reviewed: a reviewer asked, and the author answered in the branch.
	reviewed := func(name string, fn func(r, author *commented, root string)) {
		comments(t, "comments "+name, func(r *commented) {
			root := r.tmp + "/history"
			r.mkdir(root)
			r.history(root, "init")
			author, reviewer := r.at(root+"/author"), r.at(root+"/reviewer")
			reviewer.begins("whole", "feature/team")
			reviewer.add("shared", "Reviewer question")
			reviewer.refresh()
			reviewer.review("finish").ok()
			r.history(root, "publish")
			reviewer.review("clean", "feature/team").ok()
			fn(reviewer, author, root)
		})
	}

	reviewed("author reply is the prepared Shared without reviving the old question", func(r, _ *commented, _ string) {
		r.begins("whole", "feature/team")
		r.comments("init", "--document", "shared").ok()
		r.equal(r.refresh().rows("comments-diagnostic", 3), "")
		r.equal(r.bodies(), "Author response")
		reply := r.read(shared)
		r.contains(reply, "\nAuthor response\n")
		r.file(r.shared, reply)
		r.review("finish").ok()
		r.equal(r.refresh().rows("comments-diagnostic", 3), "")
		r.file(r.shared, reply)
		r.file(shared, reply)
	})

	reviewed("remote review does not inherit a merged context from a stale local base", func(r, _ *commented, root string) {
		previous := r.context
		r.history(root, "merge", "ff")
		if r.git("rev-parse", "main") == r.git("rev-parse", "origin/main") {
			r.Fatal("expected a stale local base")
		}
		r.begins("whole", "after-merge")
		r.equal(r.comments("status", "--porcelain").ok().rows("comments-identity", 2), "fresh")
		r.add("shared", "Independent question")
		r.refresh()
		if r.context == previous {
			r.Fatal("expected another context")
		}
		r.equal(r.bodies(), "Independent question")
		r.review("abort").ok()
	})

	reviewed("rebased author replies require explicit context without losing either version", func(r, author *commented, _ string) {
		previous := r.context
		author.git("switch", "--quiet", "main")
		author.write("base-advance.txt", "New base\n")
		author.git("add", "base-advance.txt")
		author.git("commit", "--quiet", "-m", "Base advances before integration")
		author.git("push", "--quiet", "origin", "main")
		author.git("switch", "--quiet", "feature/team")
		author.git("rebase", "--quiet", "main")
		author.git("push", "--quiet", "--force-with-lease", "origin", "feature/team")
		r.begins("whole", "feature/team")
		res := r.comments("status", "--porcelain").ok()
		r.equal(res.rows("comments-identity", 2), "ambiguous")
		r.equal(res.rows("comments-candidate", 2), previous)
		before := r.snapshot()
		r.comments("add", "--document", "shared", "--text", "Must not be appended").fails(1, mustChoose)
		r.unchanged(before)
		r.add("shared", "Explicit continuation", "--use-context", previous)
		r.refresh()
		r.equal(r.context, previous)
		r.equal(r.bodies(), "Author response\nExplicit continuation")
		r.contains(r.read(shared), "\nAuthor response\n")
	})

	comments(t, "comments concurrent reviewers preserve both deliveries through a real Git merge conflict", func(r *commented) {
		tm := bare(r)
		contexts, deliveries := map[string]string{}, map[string]string{}
		for _, name := range []string{"alice", "bob"} {
			member := tm.clone(name)
			member.begins("whole", "feature/comments")
			member.add("local", "TEAM_PRIVATE_"+name)
			member.add("shared", name+" public question")
			member.refresh()
			contexts[name] = member.context
			member.review("finish").ok()
			deliveries[name] = member.read(shared)
			member.git("commit", "--quiet", "-m", name+" feedback")
			member.git("push", "--quiet", "origin", "HEAD:refs/heads/"+name+"-feedback")
		}
		if contexts["alice"] == contexts["bob"] {
			r.Fatal("expected two contexts")
		}
		author := tm.clone("author")
		author.git("switch", "--quiet", "-c", "feature/comments", "origin/feature/comments")
		author.git("merge", "--quiet", "--ff-only", "origin/alice-feedback")
		author.contains(author.tryGit("merge", "--no-edit", "origin/bob-feedback").exits(1).stdout, "CONFLICT (add/add): "+sharedClash)
		author.equal(author.git("diff", "--name-only", "--diff-filter=U"), shared)
		for _, name := range []string{"alice", "bob"} {
			author.equal(strings.Count(author.read(shared), name+" public question"), 1)
			author.equal(author.tryGit("show", "origin/"+name+"-feedback:"+shared).ok().stdout, deliveries[name])
		}
		// Resolve the identity of the document and keep both blocks. Visible
		// numbers can repeat; physical ordinals remain unique.
		bob := deliveries["bob"]
		author.write(shared, deliveries["alice"]+"\n"+bob[strings.Index(bob, "\n## 1.")+1:])
		author.git("add", shared)
		author.git("commit", "--quiet", "-m", "Resolve both reviewer deliveries")
		author.git("push", "--quiet", "origin", "feature/comments")
		carol := tm.clone("carol")
		carol.begins("whole", "feature/comments")
		carol.comments("init", "--document", "shared").ok()
		carol.refresh()
		carol.equal(carol.context, contexts["alice"])
		carol.absent(carol.local)
		carol.equal(carol.bodies(), "alice public question\nbob public question")
		carol.comments("renumber", "--document", "shared").ok()
		carol.equal(carol.comments("entries", "--document", "shared", "--porcelain").ok().rows("comment-entry", 3), "1\n2")
		tm.private()
	})

	commentsIn(t, "comments materialized session keeps its full base when the target advances", func(r *commented) {
		r.add("local", "Before base integration")
		r.refresh()
		guard, context := r.guard, r.context
		r.git("update-ref", "refs/heads/main", r.tip, r.base)
		r.refresh()
		r.equal(r.context+"\n"+r.guard, context+"\n"+guard)
		r.add("local", "After base integration", "--expect-context", guard)
		r.equal(r.comments("entries", "--document", "local", "--porcelain").ok().count("comment-entry"), 2)
		r.equal(lines(r.read(r.local), "Before base", "After base"), "Before base integration\nAfter base integration")
		r.equal(r.git("rev-parse", "main"), r.tip)
		r.on("review/feature/comments")
	})

	comments(t, "team history fixture uses LF at clone time even with global autocrlf", func(r *commented) {
		r.git("config", "--global", "core.autocrlf", "true")
		root := r.tmp + "/history"
		r.mkdir(root)
		r.history(root, "init")
		for _, name := range []string{"author", "reviewer"} {
			member := r.at(root + "/" + name)
			member.equal(member.git("config", "core.autocrlf"), "false")
			member.equal(member.git("status", "--porcelain"), "")
			member.file("sample.txt", "base\n")
		}
		reviewer := r.at(root + "/reviewer")
		reviewer.begins("whole", "feature/team")
		reviewer.on("review/feature/team")
		reviewer.equal(reviewer.staged(), "sample.txt")
	})
}

func TestCommentsSandboxTeam(t *testing.T) {
	comments(t, "comments sandbox builds real context choices compatible rename and stale reviewers", func(r *commented) {
		// Clone must apply the fixture config during checkout, before configuring it.
		r.git("config", "--global", "core.autocrlf", "true")
		script, err := filepath.Abs("../helpers/sandbox-comments.sh")
		if err != nil {
			r.Fatal(err)
		}
		root, product := r.tmp+"/team-sandbox", filepath.ToSlash(filepath.Dir(binDir))
		r.exec("", shell, filepath.ToSlash(script), root, product).ok()
		r.present(root + "/LEEME.md")
		room := func(name string) *commented { return r.at(root + "/" + name) }
		const local, question = "Local: private notes", "Shared: original team question"

		candidates := map[string]string{}
		for _, name := range []string{"choice-new", "choice-continue"} {
			res := room(name).comments("status", "--porcelain").ok()
			r.equal(res.rows("comments-identity", 2), "ambiguous")
			r.equal(strconv.Itoa(res.count("comments-candidate")), "1")
			candidates[name] = res.rows("comments-candidate", 2)
		}
		fresh := room("choice-new")
		fresh.add("local", "Independent comment", "--new-context")
		fresh.refresh()
		fresh.equal(strings.Count(fresh.read(fresh.shared), question), 1)
		fresh.lacks(fresh.read(fresh.local), local)
		continued := room("choice-continue")
		continued.add("local", "Continue comment", "--use-context", candidates["choice-continue"])
		continued.refresh()
		continued.equal(strings.Count(continued.read(continued.local), local), 1)
		renamed := room("renamed")
		renamed.equal(renamed.refresh().rows("comments-identity", 2), "resolved")
		renamed.equal(strings.Count(renamed.read(renamed.local), local), 1)

		stale := room("stale")
		if stale.git("config", "branch.review/feature/discussion.reviewtip") == r.at(root+"/origin.git").git("rev-parse", "feature/discussion") {
			r.Fatal("expected a stale review")
		}
		stale.file("bob-fix.txt", "Bob code correction\n")
		stale.review("finish").ok()
		stale.git("commit", "--quiet", "-m", "Bob feedback")
		stale.git("fetch", "--quiet", "origin")
		stale.conflicts("origin/feature/discussion")
		stale.present("alice-fix.txt")
		stale.present("bob-fix.txt")
	})
}
