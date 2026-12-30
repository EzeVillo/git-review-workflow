package suite

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// guided is a PR of three files. Its walkthrough, where a test wants one, reads
// src/c.txt, a.txt and b.txt.
var guided = project("origin", func(r *repo) {
	r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
	r.push()
	r.branch("feature/x", "develop")
	r.commit("c1-touch-a", "a.txt", "a1\na2\n")
	r.commit("c2-touch-b-add-c", "b.txt", "b1\nb2\n", "src/c.txt", "hello\n")
	r.push()
})

const (
	unicodeFile = "src/文書.txt"
	bom         = "\ufeff"
)

// guide publishes this walkthrough in feature/x.
func (r *repo) guide(walkthrough string) {
	r.Helper()
	r.advance("feature/x", "rewt", walkthroughFile, walkthrough)
	r.equal(r.git("cat-file", "-p", "origin/feature/x:"+walkthroughFile), strings.TrimRight(walkthrough, "\r\n"))
}

// porcelain is what a program reads of the review in this checkout.
func (r *repo) porcelain() *result { r.Helper(); return r.review("status", "--porcelain").clean() }

// position checks the first record, which is always the state: everything after
// the branch, the PR and its tip.
func (res *result) position(source, want string) *result {
	res.r.Helper()
	first, _, _ := strings.Cut(res.stdout, "\n")
	res.r.equal(first, fmt.Sprintf("state\treview/%s\t%[1]s\t%s\t%s", source, res.r.git("rev-parse", source), want))
	res.r.equal(res.count("state"), 1)
	return res
}

func entries(rows ...string) string { return "entry\t" + strings.Join(rows, "\nentry\t") }

func TestStatusPorcelain(t *testing.T) {
	complete := order("src/c.txt", "a.txt", "b.txt")
	start := func(r *repo, args ...string) {
		r.Helper()
		r.review(append([]string{"start", "feature/x"}, args...)...).ok()
	}
	short := func(r *repo, commit string) string { r.Helper(); return r.git("rev-parse", "--short", commit) }

	guided.run(t, "status --porcelain emits the exact state line for whole mode", func(r *repo) {
		start(r)
		r.equal(r.porcelain().position("feature/x", "whole\tnone").count("readonly"), 0)
	})
	guided.run(t, "status --porcelain emits the exact state line for step mode", func(r *repo) {
		start(r, "--step")
		r.porcelain().position("feature/x", "step\tnone\t1\t2\t2\t"+short(r, "feature/x~1"))
	})
	guided.run(t, "status --porcelain emits the exact state line for walk mode, marking the key entry", func(r *repo) {
		r.guide(order("src/c.txt > key", "a.txt", "b.txt"))
		start(r)
		r.porcelain().position("feature/x", "walk\tapplied\t1\t4\t4\tsrc/c.txt\t1")
	})
	guided.run(t, "status --porcelain total differs from recorded when the base drifts but the cursor stays in range", func(r *repo) {
		r.guide(complete)
		start(r)
		r.git("commit", "--quiet", "-m", "advance a and b", "--", "a.txt", "b.txt")
		status := r.porcelain().position("feature/x", "walk\tapplied\t1\t2\t4\tsrc/c.txt\t0")
		r.equal(status.rows("entry"), entries("1\tsrc/c.txt\t0\t1", "2\t"+walkthroughFile+"\t0\t0"))
	})
	guided.run(t, "status --porcelain entry sequence excludes out-of-range entries and marks essential correctly, non-ASCII paths literal", func(r *repo) {
		r.advance("feature/x", "c3-add-nonascii", unicodeFile, "u\n")
		from := r.git("rev-parse", "feature/x~2")
		r.guide(order("a.txt", "b.txt", "src/c.txt > key", unicodeFile))
		start(r, "--from", from)
		r.equal(r.porcelain().rows("entry"), entries("1\tb.txt\t0\t1", "2\tsrc/c.txt\t1\t1",
			"3\t"+unicodeFile+"\t0\t1", "4\t"+walkthroughFile+"\t0\t0"))
	})
	guided.run(t, "status --porcelain emits an entry record per file touched in whole mode, in git's order", func(r *repo) {
		start(r)
		status := r.porcelain().position("feature/x", "whole\tnone")
		r.equal(status.rows("entry"), entries("1\ta.txt", "2\tb.txt", "3\tsrc/c.txt"))
	})
	guided.run(t, "status --porcelain emits zero entry lines for whole mode when the range touches no files", func(r *repo) {
		r.branch("feature/empty", "develop")
		r.commit("add-temp", "temp.txt", "temp\n")
		r.remove("temp.txt")
		r.commit("remove-temp")
		r.push()
		r.review("start", "feature/empty").ok()
		r.equal(r.porcelain().position("feature/empty", "whole\tnone").count("entry"), 0)
	})

	// odd publishes paths that a program may get wrong.
	odd := func(r *repo) {
		r.Helper()
		if runtime.GOOS == "windows" {
			r.Skip("Windows does not allow a double quote in the name of a file")
		}
		r.advance("feature/x", "add odd paths", "has space.txt", "v\n", `has"quote.txt`, "v\n", unicodeFile, "u\n")
	}
	guided.run(t, "status --porcelain whole-mode entries carry paths byte for byte, spaces/accents/quotes included", func(r *repo) {
		odd(r)
		start(r)
		r.equal(r.porcelain().rows("entry"), entries("1\ta.txt", "2\tb.txt", "3\thas space.txt", `4	"has\"quote.txt"`,
			"5\tsrc/c.txt", "6\t"+unicodeFile))
	})
	guided.run(t, "a path with spaces stays literal and a path with a quote comes out git-quoted, unmodified", func(r *repo) {
		odd(r)
		r.guide(complete)
		start(r)
		r.equal(r.porcelain().rows("entry"), entries("1\tsrc/c.txt\t0\t1", "2\ta.txt\t0\t1", "3\tb.txt\t0\t1",
			"4\t"+walkthroughFile+"\t0\t0", "5\thas space.txt\t0\t0", `6	"has\"quote.txt"	0	0`, "7\t"+unicodeFile+"\t0\t0"))
	})
	guided.run(t, "a BOM or CRLF walkthrough yields the same porcelain entry sequence as a clean one", func(r *repo) {
		for _, walkthrough := range []string{complete, bom + complete, strings.ReplaceAll(complete, "\n", "\r\n")} {
			r.guide(walkthrough)
			start(r)
			r.equal(r.porcelain().rows("entry"), entries("1\tsrc/c.txt\t0\t1", "2\ta.txt\t0\t1", "3\tb.txt\t0\t1",
				"4\t"+walkthroughFile+"\t0\t0"))
			r.review("abort").ok()
		}
	})

	// ---- --why ----

	guided.run(t, "status --why prints only the entry's explanatory text, verbatim, and errors cleanly", func(r *repo) {
		r.guide("# Walkthrough\n\n## 1. src/c.txt\n\n> key\n\nfirst line of why\nsecond line of why\n\n" +
			"## 2. a.txt\n\nsingle line why\n\n## 3. b.txt\n")
		start(r)
		r.review("status", "--why", "src/c.txt").prints("first line of why\nsecond line of why")
		r.review("status", "--why", "a.txt").prints("single line why")
		r.review("status", "--why", "b.txt").prints("")
		r.review("status", "--why", "nosuchpath.txt").refuses("not in the current walkthrough sequence")
	})
	guided.run(t, "status --why fails outside walk mode", func(r *repo) {
		start(r)
		r.review("status", "--why", "a.txt").refuses("--why only applies")
	})
	guided.run(t, "status --porcelain and --why are mutually exclusive", func(r *repo) {
		r.guide(complete)
		start(r)
		r.review("status", "--porcelain", "--why", "a.txt").refuses("mutually exclusive")
	})

	guided.run(t, "status --porcelain appends a file missing from the walkthrough as an unannotated entry, never as its own record type", func(r *repo) {
		r.guide(order("src/c.txt", "a.txt"))
		start(r)
		status := r.porcelain().position("feature/x", "walk\tapplied\t1\t4\t4\tsrc/c.txt\t0")
		r.equal(status.count("uncovered"), 0)
		r.equal(status.rows("entry"), entries("1\tsrc/c.txt\t0\t1", "2\ta.txt\t0\t1", "3\t"+walkthroughFile+"\t0\t0", "4\tb.txt\t0\t0"))
	})
	guided.run(t, "status --porcelain leaves exactly the sidecar unannotated when the walkthrough covers every other file", func(r *repo) {
		r.guide(complete)
		start(r)
		status := r.porcelain()
		r.equal(status.count("uncovered"), 0)
		r.equal(status.rows("entry", 3, 5), "src/c.txt\t1\na.txt\t1\nb.txt\t1\n"+walkthroughFile+"\t0")
	})
	guided.run(t, "status --porcelain emits no finish record without a closure in progress", func(r *repo) {
		start(r)
		r.equal(r.porcelain().position("feature/x", "whole\tnone").count("finish"), 0)
	})

	// ---- the commits of a step review ----

	guided.run(t, "status --porcelain abbreviates entry SHAs exactly like git rev-parse --short", func(r *repo) {
		r.git("config", "core.abbrev", "12")
		start(r, "--step")
		first, second := short(r, "feature/x~1"), short(r, "feature/x")
		r.equal(len(first), 12)
		status := r.porcelain().position("feature/x", "step\tnone\t1\t2\t2\t"+first)
		r.equal(status.rows("entry"), entries("1\t"+first+"\t0", "2\t"+second+"\t0"))
	})
	guided.run(t, "status --porcelain emits one subject and one author line per step position", func(r *repo) {
		start(r, "--step")
		status := r.porcelain()
		r.equal(status.rows("subject"), "subject\t1\tc1-touch-a\nsubject\t2\tc2-touch-b-add-c")
		r.equal(status.rows("author"), "author\t1\ttester <t@example.com>\nauthor\t2\ttester <t@example.com>")
		r.equal(status.count("entry"), 2)
	})
	guided.run(t, "status --porcelain emits no subject or author record in whole mode", func(r *repo) {
		start(r)
		status := r.porcelain().position("feature/x", "whole\tnone")
		r.equal(status.count("subject")+status.count("author"), 0)
	})
	guided.run(t, "status --porcelain emits no subject or author record in walk mode", func(r *repo) {
		r.guide(complete)
		start(r)
		status := r.porcelain().position("feature/x", "walk\tapplied\t1\t4\t4\tsrc/c.txt\t0")
		r.equal(status.count("subject")+status.count("author"), 0)
	})
	guided.run(t, "status --porcelain emits file lines for the current step commit only", func(r *repo) {
		start(r, "--step")
		status := r.porcelain()
		r.equal(status.rows("file"), "file\t1\ta.txt")
		r.equal(status.count("entry"), 2)
		r.review("next").ok()
		status = r.porcelain().position("feature/x", "step\tnone\t2\t2\t2\t"+short(r, "feature/x"))
		r.equal(status.rows("file"), "file\t1\tb.txt\nfile\t2\tsrc/c.txt")
	})
	guided.run(t, "status --porcelain emits zero file lines for a commit that touches nothing", func(r *repo) {
		r.branch("feature/empty", "develop")
		r.git("commit", "--quiet", "--allow-empty", "-m", "empty-step")
		r.commit("touch-z", "z.txt", "z\n")
		r.review("start", "feature/empty", "--offline", "--step").ok()
		status := r.porcelain().position("feature/empty", "step\tnone\t1\t2\t2\t"+short(r, "feature/empty~1"))
		r.equal(status.count("file"), 0)
		r.review("next").ok()
		r.equal(r.porcelain().rows("file"), "file\t1\tz.txt")
	})
	guided.run(t, "status --porcelain emits no file record in whole or walk mode", func(r *repo) {
		start(r)
		r.equal(r.porcelain().position("feature/x", "whole\tnone").count("file"), 0)
		r.review("abort").ok()
		r.guide(order("a.txt"))
		start(r)
		r.equal(r.porcelain().position("feature/x", "walk\tapplied\t1\t4\t4\ta.txt\t0").count("file"), 0)
	})
	guided.run(t, "human status lists the current step commit files", func(r *repo) {
		start(r, "--step")
		r.review("status").clean().says("files   1\n    1  a.txt\n").omits("b.txt", "src/c.txt")
		r.review("next").ok()
		r.review("status").clean().says("files   2\n    1  b.txt\n    2  src/c.txt\n").omits("a.txt")
	})

	// ---- the base ----

	guided.run(t, "status --porcelain emits the base record in whole mode", func(r *repo) {
		start(r)
		r.equal(r.porcelain().position("feature/x", "whole\tnone").rows("base"), "base\tdevelop")
	})
	guided.run(t, "status --porcelain omits the base record when no base is recorded", func(r *repo) {
		start(r)
		r.git("config", "--unset", "branch.review/feature/x.reviewbase")
		r.equal(r.porcelain().position("feature/x", "whole\tnone").count("base"), 0)
	})
	guided.run(t, "status --porcelain emits no base record in step or walk mode", func(r *repo) {
		start(r, "--step")
		r.equal(r.porcelain().position("feature/x", "step\tnone\t1\t2\t2\t"+short(r, "feature/x~1")).count("base"), 0)
		r.review("abort").ok()
		r.guide(order("a.txt", "b.txt", "src/c.txt"))
		start(r)
		r.equal(r.porcelain().position("feature/x", "walk\tapplied\t1\t4\t4\ta.txt\t0").count("base"), 0)
	})

	// ---- reading changes nothing ----

	reads := func(r *repo, more ...string) {
		r.Helper()
		before := r.snapshot()
		r.porcelain()
		r.review("list", "--porcelain").clean()
		if len(more) > 0 {
			r.review(more...).clean()
		}
		r.unchanged(before)
	}
	guided.run(t, "status --porcelain and list --porcelain make zero mutations in whole mode", func(r *repo) {
		start(r)
		reads(r)
	})
	guided.run(t, "status --porcelain and list --porcelain make zero mutations in step mode", func(r *repo) {
		start(r, "--step")
		reads(r)
	})
	guided.run(t, "status --porcelain, --why and list --porcelain make zero mutations in walk mode", func(r *repo) {
		r.guide(complete)
		start(r)
		reads(r, "status", "--why", "src/c.txt")
	})
	guided.run(t, "status --porcelain and --why never put data on stderr, and diagnostics never land on stdout", func(r *repo) {
		r.guide(complete)
		start(r)
		r.equal(r.porcelain().stdout != "", true)
		r.review("status", "--why", "src/c.txt").prints("why src/c.txt")
		r.review("status", "--why", "nosuchpath.txt").refuses("not in the current walkthrough sequence")
	})
	guided.run(t, "porcelain entry records keep stable leading fields for cut -f1-2 consumers (FR-002)", func(r *repo) {
		r.guide(order("src/c.txt", "a.txt"))
		start(r)
		r.equal(r.porcelain().rows("entry", 1, 2), entries("1", "2", "3", "4"))
	})

	// ---- a walkthrough of one's own ----

	const own = draftsDir + "feature/x.md"
	install := func(r *repo) {
		r.Helper()
		r.reviewIn("# Walkthrough\n\n## 1. src/c.txt\n\nmine, not the author's\n\n## 2. a.txt\n\nwhy a\n\n## 3. b.txt\n\nwhy b\n",
			"walkthrough", "draft", "--build", "--from", "-", "feature/x").ok()
	}
	guided.run(t, "the draft record carries the absolute path of the draft in force", func(r *repo) {
		install(r)
		start(r)
		r.equal(r.porcelain().rows("draft"), "draft\t"+r.path(own))
		r.contains(r.read(own), "mine, not the author's")
	})
	guided.run(t, "a review on the author's walkthrough emits no draft record at all", func(r *repo) {
		r.guide(complete)
		start(r)
		r.equal(r.porcelain().position("feature/x", "walk\tapplied\t1\t4\t4\tsrc/c.txt\t0").count("draft"), 0)
	})
	guided.run(t, "whole and step emit no draft record even while holding a draft in custody", func(r *repo) {
		install(r)
		start(r, "--no-walk")
		r.equal(r.porcelain().rows("state", 5), "whole")
		r.equal(r.porcelain().count("draft"), 0)
		r.review("abort").ok()
		r.present(own)
		start(r, "--step")
		r.equal(r.porcelain().rows("state", 5), "step")
		r.equal(r.porcelain().count("draft"), 0)
	})
	guided.run(t, "the human-readable status line is unchanged by the new field", func(r *repo) {
		install(r)
		start(r)
		r.review("status").clean().says("walk (draft)", "[1/3] on src/c.txt").omits("review-walkthrough")
	})
}
