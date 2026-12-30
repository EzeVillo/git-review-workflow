package suite

import (
	"strings"
	"testing"
)

// Advice is what a caller with its own interface does not need: an offer of a
// command or a flag (it has the button) and state that already travels as a
// porcelain record (it has the row). Everything else a verb says prints either way,
// and those tests are here too, because the line between the two is the point.

// plain has a PR, feature/plain, whose author wrote no walkthrough.
var plain = project("origin", func(r *repo) {
	r.commit("base", "a.txt", "a1\n")
	r.push()
	r.branch("feature/plain", "develop")
	r.commit("work", "a.txt", "a1\na2\n")
	r.push()
})

func TestAdvice(t *testing.T) {
	const (
		draft = ".git/review-walkthrough/feature/plain.md"
		offer = "then run git review walkthrough draft --build"
	)
	drafting := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"walkthrough", "draft"}, append(args, "feature/plain")...)...).ok()
	}

	for _, c := range []struct {
		name, environment, config string
		quiet                     bool
	}{
		{"advice is on by default: the draft names the command that follows", "", "", false},
		{"GIT_REVIEW_ADVICE=0 drops the offer and keeps the result", "0", "", true},
		{"reviewworkflow.advice=false drops the offer too", "", "false", true},
		{"the environment wins over the config, as in git", "1", "false", false},
		{"reviewworkflow.advice=true is the default, spelled out", "", "true", false},
		// Neither on nor off means that nobody asked for quiet.
		{"a junk value in the environment falls through to the default", "maybe", "", false},
	} {
		plain.run(t, c.name, func(r *repo) {
			if c.environment != "" {
				r.setenv("GIT_REVIEW_ADVICE", c.environment)
			}
			if c.config != "" {
				r.git("config", "reviewworkflow.advice", c.config)
			}
			// What the verb did is said in any case, and is done.
			res := drafting(r).says("with 1 file(s) from origin/feature/plain")
			if c.quiet {
				res.omits("git review walkthrough draft --build")
			} else {
				res.says(offer)
			}
			r.present(draft)
		})
	}

	// advised: the note prints, and does not with the advice off.
	advised := func(r *repo, note, never string) {
		r.Helper()
		drafting(r).says(note)
		body := r.read(draft)
		r.remove(draft)
		r.setenv("GIT_REVIEW_ADVICE", "0")
		drafting(r).omits(never)
		r.file(draft, body)
	}
	plain.run(t, "the authoring guide note is advice from end to end", func(r *repo) {
		advised(r, "no authoring guide", "authoring guide")
	})
	plain.run(t, "a guide in force is advice too: the guide record already carries it", func(r *repo) {
		r.commit("guide", ".review/walkthrough-guide.md", "mark the entry that carries the change\n")
		advised(r, "authoring guide in force", "in force")
	})
	plain.run(t, "the draft shadowing the author's walkthrough is advice", func(r *repo) {
		r.advance("feature/plain", "walkthrough", ".review/walkthrough.md", "## 1. a.txt\n\nwhy it matters\n")
		advised(r, "already carries a walkthrough from its author", "from its author")
	})
	plain.run(t, "start keeps the state half of a mixed note and drops the flag half", func(r *repo) {
		r.git("switch", "--quiet", "feature/plain")
		r.commit("local only", "a.txt", "a1\na2\na3\n")
		r.git("switch", "--quiet", "develop")
		r.review("start", "feature/plain").ok().says("differs from your local", "use --local")
		r.review("abort").ok()
		r.setenv("GIT_REVIEW_ADVICE", "0")
		r.review("start", "feature/plain").ok().says("differs from your local").omits("--local")
	})
	plain.run(t, "an entry the PR no longer changes is named even with advice off", func(r *repo) {
		// No record carries it, so no panel can answer it: it would lose prose that
		// somebody typed.
		r.advance("feature/plain", "add b", "b.txt", "b1\n")
		drafting(r)
		r.git("switch", "--quiet", "feature/plain")
		r.remove("b.txt")
		r.commit("drop b")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.setenv("GIT_REVIEW_ADVICE", "0")
		drafting(r).says("dropped", "b.txt")
	})

	plain.run(t, "draft --porcelain emits merged and nothing else on stdout", func(r *repo) {
		// Kept, added and dropped.
		r.equal(drafting(r, "--porcelain").stdout, "merged\t0\t1\t0\n")
		r.present(draft)
	})
	plain.run(t, "draft --porcelain counts an update instead of describing it", func(r *repo) {
		drafting(r)
		r.advance("feature/plain", "add b", "b.txt", "b1\n")
		r.equal(drafting(r, "--porcelain").stdout, "merged\t1\t1\t0\n")
	})
	plain.run(t, "init --porcelain has the same shape from the author's side", func(r *repo) {
		r.git("switch", "--quiet", "feature/plain")
		r.equal(r.review("walkthrough", "init", "--porcelain").ok().stdout, "merged\t0\t1\t0\n")
		r.present(".review/walkthrough.md")
	})
	plain.run(t, "draft --porcelain --stdout still writes nothing and prints the skeleton", func(r *repo) {
		// The record would corrupt the file that a redirection makes.
		r.contains(drafting(r, "--porcelain", "--stdout").omits("merged\t").stdout, "\n## ?. a.txt\n")
		r.absent(draft)
	})
}

func TestWalkTrust(t *testing.T) {
	// When a walkthrough leads a review: one that came with the base is not of this
	// PR, one that annotates few files is not recommended, and --keys never hides
	// the files that nobody annotated.
	const path = ".review/walkthrough.md"
	trust := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n", "c.txt", "c1\n", "d.txt", "d1\n", "e.txt", "e1\n")
		// An earlier PR came with its walkthrough, which now lives in develop.
		r.commit("shipped", "a.txt", "a1\na2\n", path, "# Walkthrough\n\n## 1. a.txt\n\n> key\n\nwhy a, for the PR that already shipped\n")
		r.push()
		r.branch("feature/next", "develop")
		r.commit("next", "a.txt", "a1\na2\na3\n", "b.txt", "b1\nb2\n")
		r.push()
		// This one writes its own, but it annotates one of five files.
		r.branch("feature/thin", "develop")
		r.commit("thin", "a.txt", "a1\nthin\n", "b.txt", "b1\nthin\n", "c.txt", "c1\nthin\n", "d.txt", "d1\nthin\n", "e.txt", "e1\nthin\n",
			path, "# Walkthrough\n\n## 1. c.txt\n\n> key\n\nwhy c\n")
		r.push()
		// And this one annotates every file it changes.
		r.branch("feature/full", "develop")
		r.commit("full", "b.txt", "b1\nfull\n", "c.txt", "c1\nfull\n", path, "# Walkthrough\n\n## 1. b.txt\n\nwhy b\n\n## 2. c.txt\n\nwhy c\n")
		r.push()
	})
	const (
		stranger = "came with the PR that wrote it"
		thinSays = "note: feature/thin has a walkthrough, but it annotates only 1 of the 5 files in this range"
		thinRows = "offer\twalk\tavailable\t1\t5\noffer\tkeys\tavailable\noffer\tdraft\tavailable\noffer\tstep\tavailable\noffer\twhole\tavailable"
	)
	current := func(r *repo, name string) string {
		r.Helper()
		return r.tryGit("config", "branch."+r.git("symbolic-ref", "--short", "HEAD")+"."+name).out()
	}

	trust.run(t, "start ignores a walkthrough that came with the base and says so", func(r *repo) {
		r.review("start", "feature/next").ok().says(
			"note: the walkthrough in feature/next is the same where this range starts: it "+stranger,
			"the staged diff is the PR",
			"note: to read feature/next in an order of your own: git review walkthrough draft feature/next (nothing gets committed)",
			// It has one, from another PR: "it has none" would contradict the first note.
		).omits("has no walkthrough", "why a, for the PR that already shipped")
		r.on("review/feature/next")
		r.equal(current(r, "reviewmode")+current(r, "reviewwalkcount"), "")
	})
	for _, c := range []struct{ name, branch, rows string }{
		{"config offers a draft and no walk for a walkthrough that came with the base", "feature/next", "offer\tdraft\tavailable\noffer\tstep\tavailable\noffer\twhole\tavailable"},
		{"a walkthrough that annotates every file is recommended with its coverage", "feature/full", "offer\twalk\trecommended\t2\t2\noffer\tstep\tavailable\noffer\twhole\tavailable"},
		{"a walkthrough that annotates few files is available next to a draft", "feature/thin", thinRows},
	} {
		trust.run(t, c.name, func(r *repo) {
			r.equal(r.review("config", "--porcelain", "--", c.branch).ok().rows("offer"), c.rows)
		})
	}
	trust.run(t, "start --prepare offers the same for a thin walkthrough", func(r *repo) {
		r.equal(r.review("start", "--prepare", "--", "feature/thin").ok().rows("offer"), thinRows)
	})
	trust.run(t, "start --keys refuses a walkthrough that came with the base", func(r *repo) {
		// The refusal gives the reason; the note would only say it twice.
		r.review("start", "feature/next", "--keys").
			refuses("--keys requires a walkthrough written for this PR; the one in feature/next " + stranger).
			omits("note: the walkthrough in feature/next")
		r.on("develop")
		r.tryGit("rev-parse", "--verify", "--quiet", "refs/heads/review/feature/next").exits(1)
	})
	trust.run(t, "a walkthrough the PR edits after the merge is the PR's again", func(r *repo) {
		r.advance("feature/next", "own-walkthrough", path, "# Walkthrough\n\n## 1. a.txt\n\nwhy a, now\n\n## 2. b.txt\n\nwhy b\n")
		r.review("start", "feature/next").ok().omits(stranger)
		r.equal(current(r, "reviewmode")+" "+current(r, "reviewwalkcount"), "walk 3")
	})
	trust.run(t, "a walkthrough written before --from is still the PR's", func(r *repo) {
		first := r.git("rev-parse", "origin/feature/full")
		r.advance("feature/full", "later", "b.txt", "b1\nfull\nlater\n", "d.txt", "d1\nlater\n")
		r.review("start", "feature/full", "--from", first).ok().omits(stranger)
		r.equal(current(r, "reviewmode"), "walk")
	})
	trust.run(t, "compare ignores a walkthrough that is the same at both ends", func(r *repo) {
		r.git("tag", "v1", "origin/develop")
		r.git("tag", "v2", "origin/feature/next")
		r.review("compare", "v1", "v2").ok().says("note: the walkthrough in v2 is the same where this range starts")
		if current(r, "reviewmode") == "walk" {
			r.Fatal("did not expect a walk")
		}
	})
	trust.run(t, "start walks a thin walkthrough and says how little it annotates", func(r *repo) {
		r.review("start", "feature/thin").ok().says(thinSays + "; to read them in an order of your own: git review walkthrough draft feature/thin (nothing gets committed)")
		r.equal(current(r, "reviewmode")+" "+current(r, "reviewwalkcount"), "walk 6")
	})
	trust.run(t, "the coverage note keeps its state and drops its command without advice", func(r *repo) {
		r.setenv("GIT_REVIEW_ADVICE", "0")
		r.review("start", "feature/thin").ok().says(thinSays + "\n").omits("walkthrough draft feature/thin")
	})
	trust.run(t, "a walkthrough that annotates every file says nothing about coverage", func(r *repo) {
		r.review("start", "feature/full").ok().omits("annotates only")
	})

	const uncovered = "walkthrough keys-only: 1 key, then 4 file(s) it does not cover"
	trust.run(t, "start --keys reads the keys and then every file the walkthrough does not cover", func(r *repo) {
		r.review("start", "feature/thin", "--keys").ok().says(uncovered)
		r.equal(current(r, "reviewwalkkeys")+" "+current(r, "reviewwalkcount"), "1 5")
		r.equal(r.review("status", "--porcelain").ok().rows("entry"), strings.Join([]string{
			"entry\t1\tc.txt\t1\t1", "entry\t2\ta.txt\t0\t0", "entry\t3\tb.txt\t0\t0", "entry\t4\td.txt\t0\t0", "entry\t5\te.txt\t0\t0"}, "\n"))
		r.review("status").ok().says("[1/5] on c.txt  (key)  (keys-only)")
	})
	trust.run(t, "next under --keys reaches a file the walkthrough does not cover", func(r *repo) {
		r.review("start", "feature/thin", "--keys").ok()
		r.review("next").ok()
		r.review("status").ok().says("[2/5] on a.txt  (uncovered)  (keys-only)")
	})
	trust.run(t, "compare --keys reads the uncovered files after the keys too", func(r *repo) {
		r.git("tag", "base", "origin/develop")
		r.git("tag", "thin", "origin/feature/thin")
		r.review("compare", "base", "thin", "--keys").ok().says("read-only " + uncovered)
		r.equal(current(r, "reviewwalkcount"), "5")
	})
}
