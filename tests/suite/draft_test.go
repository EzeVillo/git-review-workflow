package suite

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// The walkthrough that a reviewer drafts, private and for one branch.

const (
	savedDraftsDir = ".git/review-saved-walkthrough/"
	cafe           = "src/café con espacio.js"
	// draftOrder orders the files of feature/plain.
	draftOrder = `# Walkthrough

## Heads-up

mind the encoding of that one path

## 3. a.txt
last

## 1. src/c.txt
> key
start here

## 2. src/café con espacio.js
then this
`
)

// headings are those of the entries of a walkthrough, in the order of the file.
func headings(walkthrough string) string {
	var found []string
	for line := range strings.Lines(walkthrough) {
		if heading, is := strings.CutPrefix(strings.TrimRight(line, "\n"), "## "); is && heading != "Heads-up" {
			found = append(found, heading)
		}
	}
	return strings.Join(found, "\n")
}

// reviewed are the files of the open review, without the escapes of Git.
func (r *repo) reviewed() string {
	r.Helper()
	return r.git("-c", "core.quotePath=false", "diff", "--cached", "--name-only")
}

func TestDraft(t *testing.T) {
	authored := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch("feature/plain", "develop")
		r.commit("work", "a.txt", "a1\na2\n", "src/c.txt", "hello\n", cafe, "x\n")
		r.push()
		r.branch("feature/annotated", "develop")
		r.commit("work-with-walkthrough", "b.txt", "b1\nb2\n", walkthroughFile, "# Walkthrough\n\n## 1. b.txt\nthe author's own reading order\n")
		r.push()
	})
	const (
		plain, compared = "feature/plain", "origin/feature/plain"
		draft, saved    = draftsDir + plain + ".md", savedDraftsDir + plain + ".md"
		reviewedKey     = "reviewworkflow." + plain + ".reviewed"
		files           = "a.txt\nsrc/c.txt\n" + cafe
		inOrder         = "1. src/c.txt\n2. " + cafe + "\n3. a.txt"
	)
	test := func(name string, fn func(*repo)) { authored.run(t, name, fn) }
	drafting := func(args ...string) []string { return append([]string{"walkthrough", "draft"}, args...) }
	write := func(r *repo, args ...string) *result { r.Helper(); return r.review(drafting(args...)...).ok() }
	// builds the order over the skeleton that a command left.
	builds := func(r *repo, args ...string) *result {
		r.Helper()
		r.write(draft, draftOrder)
		res := write(r, append([]string{"--build"}, args...)...).says("3 entries (1 key)")
		r.equal(r.prose(draft), walkthroughText("mind the encoding of that one path", "src/c.txt\n> key\nstart here", cafe+"\nthen this", "a.txt\nlast"))
		return res
	}
	// onward adds commits to the PR after a review of what it had.
	onward := func(r *repo, files ...string) {
		r.Helper()
		r.git("config", reviewedKey, r.id(compared))
		r.advance(plain, "more", files...)
	}

	// ---- where a draft is ----

	test("draft writes a skeleton for the named branch listing every changed file", func(r *repo) {
		write(r, plain).says("3 file(s)")
		r.equal(r.pending(draft), files)
	})
	test("draft leaves the working tree and the index untouched", func(r *repo) {
		before := r.snapshot()
		write(r, plain)
		r.present(draft)
		r.unchanged(before, "branch", "head", "config", "index", "worktree")
		r.equal(r.git("status", "--porcelain", "--ignored"), "")
	})
	test("writing a draft leaves no temporary file behind", func(r *repo) {
		write(r, plain)
		r.equal(r.names(draftsDir), "feature")
		r.equal(r.names(draftsDir+"feature"), "plain.md")
	})
	test("draft defaults to the branch you are on", func(r *repo) {
		r.git("switch", "--quiet", plain)
		write(r)
		r.equal(r.pending(draft), files)
	})
	test("draft takes the branch after -- like the clients send it", func(r *repo) {
		write(r, "--local", "--", plain)
		r.equal(r.pending(draft), files)
		builds(r, "--local", "--", plain)
	})
	test("a draft is shared by the local and the remote reading of one branch", func(r *repo) {
		write(r, "--offline", plain)
		r.write(draft, draftOrder)
		write(r, plain).says("updated")
		r.contains(r.read(draft), "\nstart here\n")
		r.equal(r.names(draftsDir+"feature"), "plain.md")
	})
	test("each git worktree keeps its own draft", func(r *repo) {
		write(r, plain)
		body := r.read(draft)
		r.git("worktree", "add", "--quiet", "--detach", r.tmp+"/wt", "develop")
		linked := r.at(r.tmp + "/wt")
		theirs := linked.git("rev-parse", "--absolute-git-dir") + "/review-walkthrough/feature/plain.md"
		linked.review("forget", "--draft", "--all").ok().says("no walkthrough drafts")
		write(linked, plain)
		r.equal(linked.pending(theirs), files)
		linked.review("forget", "--draft", plain).ok()
		r.absent(theirs)
		r.file(draft, body)
	})
	const names = ".names/"
	test("drafts with file and directory names coexist across save continue and forget", func(r *repo) {
		const child = names + "topic.md/next/.draft.md"
		const parentText, childText = "# Order\n\n## 1. b.txt\nParent draft.\n", "# Order\n\n## 1. b.txt\nDescendant draft.\n"
		for _, branch := range []string{"topic", "topic.md/next"} {
			r.git("branch", branch, "feature/annotated")
			write(r, "--offline", branch)
		}
		r.write(draftsDir+"topic.md", parentText)
		r.write(draftsDir+child, childText)
		r.equal(r.review("config", "--porcelain").ok().rows("draft", 1, 2, 3),
			"draft\ttopic\t"+r.work+"/"+draftsDir+"topic.md\ndraft\ttopic.md/next\t"+r.work+"/"+draftsDir+child)
		r.review("start", "--offline", "topic.md/next").ok()
		r.equal(r.porcelain().rows("draft", 1, 2), "draft\t"+r.work+"/"+draftsDir+child)
		r.review("save").ok()
		r.absent(draftsDir + child)
		r.file(savedDraftsDir+child, childText)
		r.review("continue", "topic.md/next").ok()
		r.file(draftsDir+child, childText)
		r.review("forget", "--draft", "topic.md/next").ok()
		r.absent(draftsDir + child)
		r.file(draftsDir+"topic.md", parentText)
	})
	test("creating a parent draft preserves a descendant at its legacy path", func(r *repo) {
		const older, body = draftsDir + "topic.md/next.md", "# Order\n\n## 1. b.txt\nLegacy draft.\n"
		r.git("branch", "topic", "feature/annotated")
		r.git("branch", "topic.md/next", "feature/annotated")
		r.write(older, body)
		write(r, "--offline", "topic")
		r.present(draftsDir + names + "topic/.draft.md")
		r.equal(r.review("config", "--porcelain").ok().rows("draft", 1, 2, 3),
			"draft\ttopic.md/next\t"+r.work+"/"+older+"\ndraft\ttopic\t"+r.work+"/"+draftsDir+names+"topic/.draft.md")
		r.file(older, body)
	})

	// ---- the skeleton ----

	test("the draft skeleton closes with the draft's own build command", func(r *repo) {
		write(r, plain)
		body := r.read(draft)
		for _, part := range []string{"Then validate and write with:  git review walkthrough draft --build feature/plain -->",
			"never from your working tree", "ever staged or committed", `"> key"`, `Fill in the "## Heads-up" section below`} {
			r.contains(body, part)
		}
		for _, part := range []string{"git review walkthrough build", "Commit the PR before authoring it", "never push automatically"} {
			r.lacks(body, part)
		}
	})
	test("the draft skeleton repeats the flags the draft was written with", func(r *repo) {
		write(r, "--offline", plain)
		r.contains(r.read(draft), "git review walkthrough draft --build --offline feature/plain -->")
	})
	const shared, own = ".review/walkthrough-guide.md", ".git/review-walkthrough-guide.md"
	test("draft skeleton names no guide when neither is in force", func(r *repo) {
		write(r, plain)
		r.lacks(r.read(draft), "Authoring guide")
	})
	test("draft skeleton names the guides in force", func(r *repo) {
		r.write(shared, "team rules\n")
		r.write(own, "my rules\n")
		write(r, plain)
		body := r.read(draft)
		for _, part := range []string{"Authoring guide for this repository", shared + "  (this repository, shared)",
			"review-walkthrough-guide.md  (the reviewer, private)", "cannot change this format"} {
			r.contains(body, part)
		}
	})
	test("draft notes how to create a guide when there is none", func(r *repo) {
		write(r, plain).says("no authoring guide", "git review walkthrough guide").omits("in force")
	})
	test("draft notes the guide in force in the work tree", func(r *repo) {
		r.write(shared, "# team rules\n")
		write(r, plain).says("authoring guide in force at " + shared).omits("no authoring guide")
	})
	test("draft on a PR that has a walkthrough warns that the draft wins", func(r *repo) {
		write(r, "feature/annotated").says("already carries a walkthrough from its author", "takes precedence")
		r.contains(r.git("show", "origin/feature/annotated:"+walkthroughFile), "the author's own reading order")
	})

	// ---- a draft that exists ----

	test("draft updates an existing draft instead of refusing", func(r *repo) {
		write(r, plain)
		r.write(draft, draftOrder)
		write(r, plain).says("updated", "3 kept, 0 added, 0 dropped")
		body := r.read(draft)
		r.equal(r.pending(draft), "")
		for _, line := range []string{"start here", "> key", "mind the encoding of that one path", "last", "then this"} {
			r.contains(body, "\n"+line+"\n")
		}
	})
	test("draft --force overwrites an existing draft", func(r *repo) {
		write(r, plain)
		body := r.read(draft)
		r.write(draft, draftOrder)
		write(r, plain, "--force")
		r.file(draft, body)
	})
	test("draft refuses when the name is taken by something that is not a file", func(r *repo) {
		r.mkdir(draft)
		for _, args := range [][]string{{plain}, {"--force", plain}} {
			r.refused(drafting(args...), "exists and is not a file")
			r.equal(r.names(draft), "")
		}
	})
	test("draft never replaces a link at the place of the draft", func(r *repo) {
		notes := r.tmp + "/notes.md"
		r.write(notes, "notes\n")
		r.mkdir(draftsDir + "feature")
		r.symlink(notes, draft)
		r.refused(drafting("--force", plain), "exists and is not a file; move it out of the way first")
		r.file(notes, "notes\n")
		r.equal(readLink(r.path(draft)), notes)
	})
	test("a draft survives between invocations with its content intact", func(r *repo) {
		write(r, plain)
		r.write(draft, draftOrder)
		r.review("config", "--porcelain", "--", plain).ok()
		r.file(draft, draftOrder)
	})
	test("a draft that cannot be written leaves its recorded range as it was", func(r *repo) {
		write(r, plain)
		body := r.read(draft)
		key := "refs/worktree/review-start/draft-key/" + r.gitIn(plain, "hash-object", "--stdin")
		r.git("update-ref", key, "HEAD")
		healthy := r.at(r.dir)
		r.inject("mv", "*/plain.md", "fail")
		r.review(drafting("--force", plain)...).exits(1)
		r.equal(r.id(key), r.id("HEAD"))
		r.file(draft, body)
		r.equal(r.names(draftsDir+"feature"), "plain.md")
		// One that is written does replace it.
		write(healthy, "--force", plain)
		r.noRef(key)
	})

	// ---- inside a review ----

	test("draft with no argument inside a review drafts for the review's source", func(r *repo) {
		r.review("start", plain).ok()
		r.on("review/" + plain)
		write(r).says("3 file(s)", "git review walkthrough draft --build feature/plain")
		r.equal(r.pending(draft), files)
		builds(r)
	})
	test("draft inside a review keeps its cutoff without a recorded session", func(r *repo) {
		r.review("start", "--from", compared+"~1", plain).ok()
		for ref := range strings.Lines(r.git("for-each-ref", "--format=%(refname)", "refs/worktree/review-start/")) {
			r.git("update-ref", "-d", strings.TrimSpace(ref))
		}
		r.equal(r.refs("refs/worktree/review-start/"), "")
		write(r)
		r.equal(r.pending(draft), r.reviewed())
	})
	test("draft of the named active branch uses the fetched review range", func(r *repo) {
		cached := r.id(compared)
		r.git("clone", "--quiet", "--branch", plain, r.tmp+"/origin.git", r.tmp+"/author")
		author := r.at(r.tmp + "/author")
		author.commit("add a file after the reviewer fetched", "new.txt", "added upstream\n")
		author.push()
		r.review("start", plain).ok().says("git review walkthrough draft feature/plain")
		r.equal(r.reviewed(), "a.txt\nnew.txt\nsrc/c.txt\n"+cafe)
		r.equal(r.id(compared), cached)
		write(r, plain)
		r.equal(r.pending(draft), r.reviewed())
		r.write(draft, draftOrder+"\n## 4. new.txt\nReview the newly fetched file.\n")
		write(r, "--build", plain).says("4 entries (1 key)")
		r.equal(headings(r.read(draft)), inOrder+"\n4. new.txt")
		r.equal(r.reviewed(), "a.txt\nnew.txt\nsrc/c.txt\n"+cafe)
		r.equal(r.id(compared), cached)
		r.review("abort").ok()
		r.git("config", reviewedKey, cached)
		r.review("start", "--delta", plain).ok()
		r.equal(r.reviewed(), "new.txt")
		write(r, "--delta", "--force", plain)
		r.equal(r.pending(draft), "new.txt")
	})
	// comparing opens a comparison whose draft is the one of the branch.
	comparing := func(r *repo, args ...string) {
		r.Helper()
		r.review(append([]string{"compare", "develop", compared}, args...)...).ok()
		r.equal(r.meta(compared, "reviewsource"), compared)
		r.equal(r.meta(compared, "reviewdraft"), plain)
	}
	for name, args := range sorted(map[string][]string{
		"draft with no argument inside a compare of a remote-tracking branch writes the branch's draft": nil,
		"a compare --step of a remote-tracking branch records where its draft goes":                     {"--step"},
	}) {
		test(name, func(r *repo) {
			comparing(r, args...)
			write(r).says("3 file(s) from origin/feature/plain", "git review walkthrough draft --build feature/plain")
			r.equal(r.pending(draft), files)
			r.absent(draftsDir + compared + ".md")
		})
	}
	test("the build command a compare review suggests is one that runs", func(r *repo) {
		comparing(r)
		write(r).says("git review walkthrough draft --build feature/plain")
		builds(r, plain)
	})
	test("a draft written inside a compare is the one a later start reads", func(r *repo) {
		comparing(r)
		write(r)
		r.write(draft, draftOrder)
		r.review("abort").ok()
		r.review("start", plain).ok().says("[1/3] src/c.txt", "start here")
		r.review("status").ok().says("walk (draft)")
		r.review("forget", "--draft", plain).ok().
			says("forgot the walkthrough draft for feature/plain", "review/feature/plain was reading it")
		r.absent(draft)
	})
	test("a compare in whole mode records where its draft goes", func(r *repo) {
		comparing(r)
		r.equal(r.meta(compared, "reviewmode"), "")
		write(r)
		r.write(draft, draftOrder)
		r.review("list").ok().says("whole (draft)")
	})
	test("drafting inside a compare of a loose revision says there is no branch", func(r *repo) {
		sha := r.git("rev-parse", "--short", compared)
		r.review("compare", "develop", sha).ok()
		r.refused(drafting(), "this review compares "+sha+", which is not a branch", "git review walkthrough draft <branch>").omits("origin/" + sha)
		r.absent(draftsDir + sha + ".md")
		write(r, plain)
		r.equal(r.pending(draft), files)
	})
	test("a step review carries the draft into the saved namespace", func(r *repo) {
		write(r, plain)
		r.write(draft, draftOrder)
		comparing(r, "--step")
		r.review("save").ok()
		r.absent(draft)
		r.file(saved, draftOrder)
		r.review("list").ok().says("review-saved/origin/feature/plain", "step (draft) [")
		r.review("continue", compared).ok()
		r.file(draft, draftOrder)
		r.absent(saved)
	})
	test("start --step records the draft name and says the order is being bypassed", func(r *repo) {
		write(r, plain)
		r.write(draft, draftOrder)
		r.review("start", "--step", plain).ok().
			says("you have a walkthrough draft for feature/plain; --step ignores it").omits("feature/plain has a walkthrough;")
		r.equal(r.meta(plain, "reviewmode"), "step")
		r.equal(r.meta(plain, "reviewdraft"), plain)
		r.review("status").ok().says("mode    step")
	})
	test("start --step on an author walkthrough still names the author", func(r *repo) {
		r.review("start", "--step", "feature/annotated").ok().
			says("feature/annotated has a walkthrough; --step ignores it").omits("you have a walkthrough draft")
	})

	// ---- which commits it covers ----

	onlyLocal := func(r *repo) {
		r.Helper()
		r.branch("feature/onlylocal", "develop")
		r.commit("z", "z.txt", "z\n")
	}
	const localDraft = draftsDir + "feature/onlylocal.md"
	test("draft --offline resolves both ends locally", func(r *repo) {
		onlyLocal(r)
		write(r, "--offline", "feature/onlylocal").says("1 file(s) from feature/onlylocal")
		r.equal(r.pending(localDraft), "z.txt")
	})
	test("the command a draft suggests carries the flags it was made with", func(r *repo) {
		onlyLocal(r)
		write(r, "--offline", "feature/onlylocal").says("git review walkthrough draft --build --offline feature/onlylocal")
		r.write(localDraft, "# Walkthrough\n\n## 1. z.txt\nwhy\n")
		write(r, "--build", "--offline", "feature/onlylocal").says("git review start --offline feature/onlylocal now reads it")
		r.review("start", "--offline", "feature/onlylocal").ok().says("[1/1] z.txt")
		r.equal(r.meta("feature/onlylocal", "reviewmode"), "walk")
	})
	test("draft --delta covers only the commits since the last review", func(r *repo) {
		onward(r, "new.txt", "new\n")
		write(r, "--delta", plain).says("1 file(s)", "git review walkthrough draft --build --delta feature/plain")
		r.equal(r.pending(draft), "new.txt")
		r.write(draft, "# Walkthrough\n\n## 1. new.txt\nwhy\n")
		write(r, "--build", "--delta", plain).says("1 entry")
		r.equal(r.prose(draft), walkthroughText("", "new.txt\nwhy"))
	})
	test("draft --delta keeps the entries for files the PR still changes", func(r *repo) {
		builds(r, plain)
		onward(r, "a.txt", "a1\na2\na3\n", "new.txt", "new\n")
		write(r, "--delta", plain).says("3 kept, 1 added, 0 dropped").omits("dropped --")
		body := r.read(draft)
		r.equal(headings(body), inOrder+"\n?. new.txt")
		for path, why := range sorted(map[string]string{"src/c.txt\n> key": "start here", cafe: "then this", "a.txt": "last"}) {
			file, _, _ := strings.Cut(path, "\n")
			r.contains(body, ". "+path+"\n> at: "+r.id(plain+"~1:"+file)+"\n"+why+"\n")
		}
	})
	test("draft --delta still drops an entry the PR does not change", func(r *repo) {
		write(r, plain)
		r.write(draft, draftOrder+"\n## 4. ghost.txt\nnames a file no commit touches\n")
		onward(r, "new.txt", "new\n")
		write(r, "--delta", plain).says("1 entry/entries dropped", "ghost.txt", "3 kept, 1 added, 1 dropped")
		r.lacks(r.read(draft), "ghost.txt")
	})
	test("draft --build --delta accepts an order covering the whole PR", func(r *repo) {
		builds(r, plain)
		onward(r, "new.txt", "new\n")
		write(r, "--delta", plain)
		r.write(draft, strings.NewReplacer("## ?. new.txt", "## 4. new.txt", "<!-- why: -->", "the new one").Replace(r.read(draft)))
		write(r, "--build", "--delta", plain).says("4 entries")
		r.equal(headings(r.read(draft)), inOrder+"\n4. new.txt")
		// The delta has one of the four.
		r.review("start", "--delta", plain).ok().says("[1/1] new.txt", "the new one")
	})

	// ---- build ----

	test("draft --build orders by the numbers and renumbers 1..N", func(r *repo) {
		write(r, plain)
		builds(r, plain)
	})
	test("draft --build is idempotent on an already built draft", func(r *repo) {
		builds(r, plain)
		body := r.read(draft)
		write(r, "--build", plain)
		r.file(draft, body)
	})
	test("draft --build orders ten or more entries by number, not as text", func(r *repo) {
		r.branch("feature/many", "develop")
		var files, backwards, want []string
		for n := 1; n <= 12; n++ {
			files = append(files, fmt.Sprintf("f%d.txt", n), fmt.Sprintln(n))
			backwards = append(backwards, fmt.Sprintf("## %d. f%d.txt\nwhy %d\n", n, n, n))
			want = append(want, fmt.Sprintf("%d. f%d.txt", n, n))
		}
		r.commit("many", files...)
		r.push()
		slices.Reverse(backwards)
		order := r.tmp + "/order.md"
		r.write(order, "# Walkthrough\n\n"+strings.Join(backwards, "\n"))
		write(r, "--build", "--from", order, "feature/many")
		r.equal(headings(r.read(draftsDir+"feature/many.md")), strings.Join(want, "\n"))
	})
	test("build --from reads the UTF-16 that a Windows PowerShell redirection writes", func(r *repo) {
		text := walkthroughText("", "src/c.txt\nPrimero la función.", "a.txt\nwhy", cafe+"\nwhy")
		encoded := []byte{0xff, 0xfe}
		for _, unit := range utf16.Encode([]rune(text)) {
			encoded = append(encoded, byte(unit), byte(unit>>8))
		}
		order := r.tmp + "/order16.md"
		r.write(order, string(encoded))
		write(r, "--build", "--from", order, plain)
		r.equal(r.prose(draft), text)
	})
	for _, c := range []struct {
		name, written string
		says, omits   []string
	}{
		{"build on a draft with no entries points back at the draft, never at init", "# Walkthrough\n\nnotes to myself, no order yet\n",
			[]string{"no entries found in", "review-walkthrough/feature/plain.md", "git review walkthrough draft --force feature/plain"}, []string{"walkthrough init"}},
		{"draft --build rejects an unfilled draft and changes nothing", "", []string{"unfilled entries remain"}, nil},
		{"draft --build reports drift in both directions and changes nothing", walkthroughText("", "a.txt\nkept", "gone.txt\nthis file is not in the PR"),
			[]string{"missing from the walkthrough", "src/c.txt", "not changed in the PR: gone.txt"}, nil},
		{"draft --build rejects a > key marker carrying a value", strings.Replace(draftOrder, "> key\n", "> key: because it matters\n", 1), []string{"takes no value"}, nil},
	} {
		test(c.name, func(r *repo) {
			write(r, plain)
			if c.written != "" {
				r.write(draft, c.written)
			}
			body := r.read(draft)
			r.refused(drafting("--build", plain), c.says...).omits(c.omits...)
			r.file(draft, body)
		})
	}

	// ---- what it refuses ----

	for name, refusals := range sorted(map[string][]struct {
		args []string
		says []string
	}{
		"draft for an unknown branch fails and writes nothing":             {{drafting("no/such/branch"), []string{"not found"}}},
		"draft --delta without a previous review fails and writes nothing": {{drafting("--delta", plain), []string{"no previous review"}}},
		"draft rejects --local together with --offline":                    {{drafting("--local", "--offline", plain), []string{"only one of --local and --offline"}}},
		"draft rejects --force with --build":                               {{drafting("--build", "--force", plain), []string{"--force applies only when creating a draft"}}},
		"draft --build without a draft says so":                            {{drafting("--build", plain), []string{"no draft for feature/plain"}}},
		"draft flags are refused on init and build": {
			{[]string{"walkthrough", "init", "--delta"}, []string{"apply only to git review walkthrough draft"}},
			{[]string{"walkthrough", "build", plain}, []string{"only git review walkthrough draft takes a branch"}},
		},
	}) {
		test(name, func(r *repo) {
			for _, c := range refusals {
				r.refused(c.args, c.says...)
				r.absent(draftsDir)
			}
		})
	}
	test("draft without reviewworkflow.base fails with an actionable message", func(r *repo) {
		r.git("config", "--unset", "reviewworkflow.base")
		r.refused(drafting(plain), "no base set", "reviewworkflow.base")
		r.absent(draftsDir)
	})
}
