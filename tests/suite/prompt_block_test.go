package suite

import (
	"strings"
	"testing"
)

// A skeleton tells whoever fills it in which range to read and with which commands.
// That block stays in the file, is resolved again on each build, and the reviewer
// never sees it.
func TestPromptBlock(t *testing.T) {
	const (
		plain, merged, annotated = "feature/plain", "feature/merged", "feature/annotated"
		draft, mergedDraft       = draftsDir + plain + ".md", draftsDir + merged + ".md"
		marker                   = "<!-- git-review-range:"
		retry                    = "the delicate part is the retry cap"
		onPR                     = `     You are standing on the PR branch: your working tree has the PR, plus
     anything you have not committed. This walkthrough covers committed
     history only.
`
		inReview = `     You are inside an active review: your working tree carries PR content
     plus the reviewer's own edits, and how much of the PR depends on the
     review mode.
`
		onBase = `     You are standing on the base branch: the files listed below exist in
     your working tree with their PRE-PR content. Reading them there gives
     you the old code.
`
		// The endpoints go apart, never as a range with dots, and there is no command
		// that walks the history: with a tree as the base both would answer nothing.
		text = `<!-- git-review-range: what this reading order covers, and how to see it.
     This block is for whoever fills the walkthrough in (usually an agent).
     It is kept when the file is rebuilt, it is never shown to the reviewer,
     and it does not render on the PR. Nothing here is run for you.

     Range under review, resolved when this skeleton was written:
       tip   TIP  (LABEL)
       base  BASE  (KIND)

     Generated with: FLAGS

INCREMENTAL
STANDING
     Write the reading order over the range above, not over what your working
     tree happens to contain. Use the commands below to see the real content.

     For any file <path> listed below:
       the change the PR makes to it
         git diff BASE TIP -- <path>
       its content after the PR
         git show TIP:<path>
       its content before the PR
         git show BASE:<path>
       every file in the range, again
         git diff --name-only BASE TIP
     A file the PR deletes has no "after" content: git show will fail on it,
     and that failure is the answer.
-->
`
	)
	// block is what a block has to say, byte for byte.
	type block struct{ tip, label, base, kind, flags, incremental, standing string }
	expected := func(b block) string {
		incremental := ""
		if b.incremental != "" {
			incremental = "     This is an incremental range: it covers only what was added since your\n     previous review of " + b.incremental + ", not the whole PR.\n\n"
		}
		return strings.NewReplacer("TIP", b.tip, "LABEL", b.label, "BASE", b.base, "KIND", b.kind, "FLAGS", b.flags,
			"INCREMENTAL\n", incremental, "STANDING", b.standing).Replace(text)
	}
	published := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		// The ordinary PR changes a file that the base has, so that reading it in the
		// working tree gives the old code.
		r.branch(plain, "develop")
		r.commit("first", "a.txt", "a1\na2\n", "src/c.txt", "hello\n")
		first := r.id("HEAD")
		r.commit("second", "a.txt", "a1\na2\na3\n")
		r.push()
		// This one merged the base after its last review, and what was added since
		// then has a tree as its base.
		r.branch(merged, "develop")
		r.commit("merged-first", "src/m.txt", "m1\n")
		seen := r.id("HEAD")
		r.git("switch", "--quiet", "develop")
		r.commit("base-moves", "b.txt", "b1\nb2\n")
		r.git("push", "--quiet", "origin", "develop")
		r.git("switch", "--quiet", merged)
		r.git("merge", "--quiet", "--no-edit", "develop")
		r.commit("merged-second", "src/m2.txt", "m2\n")
		r.push()
		r.branch(annotated, "develop")
		r.commit("annotated", "z.txt", "z\n")
		r.push()
		r.git("config", "reviewworkflow."+plain+".reviewed", first)
		r.git("config", "reviewworkflowlocal."+plain+".reviewed", first)
		r.git("config", "reviewworkflow."+merged+".reviewed", seen)
	})
	test := func(name string, fn func(*repo)) { published.run(t, name, fn) }
	do := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"walkthrough"}, args...)...).ok()
	}
	// blockOf is the only block of a file, which has to have one.
	blockOf := func(r *repo, path string) string {
		r.Helper()
		body := r.read(path)
		r.equal(strings.Count(body, "git-review-range"), 1)
		start := strings.Index(body, marker)
		end := strings.Index(body[max(start, 0):], "-->\n")
		if start < 0 || end < 0 {
			r.Fatalf("no whole block:\n%s", body)
		}
		return body[start : start+end+len("-->\n")]
	}
	ofPlain := func(r *repo) block {
		r.Helper()
		return block{r.id("origin/" + plain), "origin/" + plain, r.git("merge-base", "origin/develop", "origin/"+plain), "commit", "(defaults)", "", onBase}
	}
	since := func(r *repo) block {
		r.Helper()
		b := ofPlain(r)
		b.base, b.flags, b.incremental = r.git("config", "reviewworkflow."+plain+".reviewed"), "--delta", plain
		return b
	}
	ofAuthor := func(r *repo) block {
		r.Helper()
		return block{r.id("HEAD"), "HEAD", r.git("merge-base", "origin/develop", "HEAD"), "commit", "(defaults)", "", onPR}
	}
	is := func(r *repo, path string, want block) { r.Helper(); r.equal(blockOf(r, path), expected(want)) }
	// fill writes everything that a skeleton asks for.
	fill := func(r *repo, path string) string {
		r.Helper()
		body := r.read(path)
		start := strings.Index(body, "<!-- heads-up")
		end := start + strings.Index(body[max(start, 0):], "-->\n")
		if start < 0 || end < start {
			r.Fatalf("no heads-up to fill:\n%s", body)
		}
		body = body[:start] + retry + body[end+len("-->"):]
		for n := '1'; strings.Contains(body, "\n## ?. "); n++ {
			body = strings.Replace(body, "\n## ?. ", "\n## "+string(n)+". ", 1)
		}
		body = strings.ReplaceAll(body, "<!-- why: -->\n", "why prose\n")
		r.write(path, body)
		return body
	}
	author := func(r *repo) { r.Helper(); r.git("switch", "--quiet", annotated); do(r, "init") }
	drafted := func(r *repo) { r.Helper(); do(r, "draft", plain); fill(r, draft) }
	// hidden checks an output that the reviewer reads.
	hidden := func(res *result) *result {
		res.r.Helper()
		return res.omits("git-review-range", "Range under review", "Generated with", "-->")
	}
	filled := walkthroughText(retry, "a.txt\nwhy prose", "src/c.txt\nwhy prose")

	// ---- the range ----

	for _, name := range []string{"the block names two objects git can resolve, and says which kind the lower one is", "from the base branch the block says so"} {
		test(name, func(r *repo) {
			do(r, "draft", plain)
			want := ofPlain(r)
			is(r, draft, want)
			r.equal(r.git("cat-file", "-t", want.tip), "commit")
			r.equal(r.git("cat-file", "-t", want.base), "commit")
		})
	}
	// folded is the draft of the PR that merged the base.
	folded := func(r *repo) block {
		r.Helper()
		r.needsFold()
		do(r, "draft", "--delta", merged)
		_, rest, _ := strings.Cut(blockOf(r, mergedDraft), "\n       base  ")
		base, _, _ := strings.Cut(rest, " ")
		want := block{r.id("origin/" + merged), "origin/" + merged, base, "tree", "--delta", merged, onBase}
		is(r, mergedDraft, want)
		r.equal(r.git("cat-file", "-t", base), "tree")
		return want
	}
	test("the tree-OID fixture really has a tree lower bound", func(r *repo) { folded(r) })
	for _, name := range []string{
		"no line of the block joins the two endpoints with dots, in any origin", "the block never names a history command, in any origin",
		"Generated with records the origin and range flags in a fixed order",
	} {
		test(name, func(r *repo) {
			local := func(b block) block { b.label = plain; return b }
			for _, c := range []struct {
				flags []string
				want  block
			}{
				{nil, ofPlain(r)},
				{[]string{"--local"}, local(ofPlain(r))},
				{[]string{"--offline"}, local(ofPlain(r))},
				{[]string{"--delta"}, since(r)},
				{[]string{"--local", "--delta"}, local(since(r))},
				{[]string{"--delta", "--local"}, local(since(r))},
			} {
				do(r, append(append([]string{"draft"}, c.flags...), plain)...)
				if len(c.flags) > 0 {
					c.want.flags = strings.Join(c.flags, " ")
				}
				if len(c.flags) == 2 {
					c.want.flags = "--local --delta"
				}
				is(r, draft, c.want)
				r.remove(draft)
			}
		})
	}
	for _, name := range []string{"the author side gets the same two rules", "init gets the author phrase and the same command body"} {
		test(name, func(r *repo) { author(r); is(r, walkthroughFile, ofAuthor(r)) })
	}
	// follow runs the commands of a block, in the order of the text, for one file.
	follow := func(r *repo, path, file string) []string {
		r.Helper()
		var said []string
		for line := range strings.Lines(blockOf(r, path)) {
			if command, is := strings.CutPrefix(line, "         git "); is {
				res := r.tryGit(strings.Fields(strings.ReplaceAll(command, "<path>", file))...)
				if res.status != 0 {
					said = append(said, "fails")
					continue
				}
				said = append(said, res.stdout)
			}
		}
		r.equal(len(said), 4)
		return said
	}
	test("the tree-bound block still generates, and its commands return content", func(r *repo) {
		folded(r)
		said := follow(r, mergedDraft, "src/m2.txt")
		r.contains(said[0], "\n@@ -0,0 +1 @@\n+m2\n")
		r.equal(strings.Join(said[1:], "|"), "m2\n|fails|src/m2.txt\n")
	})
	test("following the block gives the PR content, not the working tree content", func(r *repo) {
		do(r, "draft", plain)
		said := follow(r, draft, "a.txt")
		r.contains(said[0], "\n@@ -1 +1,3 @@\n a1\n+a2\n+a3\n")
		r.equal(strings.Join(said[1:], "|"), "a1\na2\na3\n|a1\n|a.txt\nsrc/c.txt\n")
		r.file("a.txt", "a1\n")
	})
	inside := func(r *repo) block {
		r.Helper()
		r.review("start", plain).ok()
		r.on("review/" + plain)
		do(r, "draft", "--force", plain)
		want := ofPlain(r)
		want.standing = inReview
		return want
	}
	test("inside a review, with the branch named explicitly, the block says so", func(r *repo) { want := inside(r); is(r, draft, want) })
	test("the closing rule is in the block in all three situations", func(r *repo) {
		do(r, "draft", plain)
		is(r, draft, ofPlain(r))
		want := inside(r)
		is(r, draft, want)
		r.review("abort").ok()
		author(r)
		is(r, walkthroughFile, ofAuthor(r))
	})
	test("with --delta the block says the range is incremental and names the marker", func(r *repo) {
		do(r, "draft", "--delta", plain)
		is(r, draft, since(r))
	})
	test("without --delta the block does not claim an incremental range", func(r *repo) {
		do(r, "draft", plain)
		is(r, draft, ofPlain(r))
		r.lacks(r.read(draft), "incremental range")
	})

	// ---- build ----

	test("the block survives a build, exactly once, and a second build changes nothing", func(r *repo) {
		drafted(r)
		do(r, "draft", "--build", plain)
		is(r, draft, ofPlain(r))
		r.equal(r.prose(draft), filled)
		once := r.read(draft)
		do(r, "draft", "--build", plain)
		r.file(draft, once)
	})
	test("the author's build keeps the block exactly once too", func(r *repo) {
		author(r)
		fill(r, walkthroughFile)
		do(r, "build")
		is(r, walkthroughFile, ofAuthor(r))
		once := r.read(walkthroughFile)
		do(r, "build")
		r.file(walkthroughFile, once)
	})
	test("the rewrite regenerates the block instead of carrying it forward", func(r *repo) {
		drafted(r)
		old := r.id("origin/" + plain)
		r.advance(plain, "third", "a.txt", "a1\na2\na3\na4\n")
		do(r, "draft", "--build", plain)
		is(r, draft, ofPlain(r))
		r.lacks(r.read(draft), old)
	})
	test("a hand-written block in the input is neither duplicated nor leaked into the preamble", func(r *repo) {
		const stale = "stale text somebody pasted here"
		want := walkthroughText("mind the encoding", "a.txt\nwhy a", "src/c.txt\nwhy c")
		r.write(draft, strings.Replace(want, "## Heads-up", marker+" "+stale+"\n     base  deadbeef  (commit)\n-->\n\n## Heads-up", 1))
		do(r, "draft", "--build", plain)
		is(r, draft, ofPlain(r))
		r.equal(r.prose(draft), want)
		hidden(r.review("start", plain).ok()).says("mind the encoding").omits(stale)
	})
	test("--check writes nothing, block included", func(r *repo) {
		author(r)
		fill(r, walkthroughFile)
		do(r, "build")
		before := r.snapshot()
		do(r, "build", "--check")
		r.sameState(before)
		do(r, "draft", plain)
		text := r.read(draft)
		r.refused([]string{"walkthrough", "draft", "--build", "--check", plain}, "--check applies only to git review walkthrough build").exits(1)
		r.file(draft, text)
	})

	// ---- what the reviewer sees ----

	test("start prints no line of the block, and prints the heads-up that sits beside it", func(r *repo) {
		drafted(r)
		do(r, "draft", "--build", plain)
		is(r, draft, ofPlain(r))
		hidden(r.review("start", plain).ok()).says(retry, "[1/2] a.txt", "why prose")
	})
	test("status --why shows the why and no line of the block", func(r *repo) {
		r.write(draft, walkthroughText("", "a.txt\nthe reason a.txt matters", "src/c.txt\nwhy c"))
		do(r, "draft", "--build", plain)
		is(r, draft, ofPlain(r))
		r.review("start", plain).ok()
		r.review("status", "--why", "a.txt").prints("the reason a.txt matters")
	})
	test("a preamble holding only the block prints no empty heads-up", func(r *repo) {
		drafted(r)
		text := r.read(draft)
		section := "## Heads-up\n\n" + retry + "\n\n"
		r.equal(strings.Count(text, section), 1)
		r.write(draft, strings.Replace(text, section, "", 1))
		do(r, "draft", "--build", plain)
		is(r, draft, ofPlain(r))
		hidden(r.review("start", plain).ok()).omits("Heads-up", "heads-up")
		r.porcelain().position(plain, "walk\tapplied\t1\t2\t2\ta.txt\t0")
	})
	test("re-annotating after drift needs no new skeleton: the block is still in the file", func(r *repo) {
		printed := r.tmp + "/printed.md"
		r.write(printed, do(r, "draft", "--stdout", plain).stdout)
		fill(r, printed)
		do(r, "draft", "--build", "--from", printed, plain)
		text := r.read(draft)
		r.advance(plain, "adds-a-file", "src/new.txt", "n\n")
		r.refused([]string{"walkthrough", "draft", "--build", plain}, "changed in the PR but missing from the walkthrough: src/new.txt").exits(1)
		r.file(draft, text)
		blockOf(r, draft)
		r.equal(r.prose(draft), filled)
	})

	// ---- the block is not one more rule ----

	test("a draft validates the same with the block and without it", func(r *repo) {
		drafted(r)
		text := r.read(draft)
		do(r, "draft", "--build", plain)
		with := r.read(draft)
		without := strings.Replace(text, blockOf(r, draft), "", 1)
		r.lacks(without, "git-review-range")
		r.write(draft, without)
		do(r, "draft", "--build", plain)
		r.file(draft, with)
		r.review("start", plain).ok()
		r.porcelain().position(plain, "walk\tapplied\t1\t2\t2\ta.txt\t0")
	})
	test("the rejection messages are identical with and without the block", func(r *repo) {
		do(r, "draft", plain)
		own := blockOf(r, draft)
		reject := func(text string, says ...string) string {
			r.Helper()
			r.write(draft, text)
			res := r.refused([]string{"walkthrough", "draft", "--build", plain}, says...).exits(1)
			r.file(draft, text)
			return res.all()
		}
		for _, c := range []struct{ body, says string }{
			{"## ?. a.txt\nwhy a\n\n## 2. src/c.txt\nwhy c\n", "unfilled entries remain"},
			{"## 1. a.txt\n<!-- why: -->\n\n## 2. src/c.txt\nwhy c\n", "unfilled why-comments remain"},
			{"## 1. a.txt\nwhy a\n\n## 2. a.txt\nwhy a again\n", "duplicate paths in walkthrough"},
			{"## 1. a.txt\n> key: because\nwhy a\n\n## 2. src/c.txt\nwhy c\n", "the > key marker takes no value"},
			{"## 1. a.txt\nwhy a\n", "missing from the walkthrough: src/c.txt"},
		} {
			r.equal(reject("# Walkthrough\n\n"+own+"\n"+c.body, c.says), reject("# Walkthrough\n\n"+c.body, c.says))
		}
		// This one gives the line, which the block moves.
		const bad, form = "## 1) a.txt\nwhy a\n\n## 2. src/c.txt\nwhy c\n", "entry heading(s) not in the '## N. <path>' form"
		reject("# Walkthrough\n\n"+own+"\n"+bad, form, "## 1) a.txt")
		reject("# Walkthrough\n\n"+bad, form, "## 1) a.txt")
	})
}
