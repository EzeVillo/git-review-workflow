package suite

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The walkthrough that the author of a PR writes, and the guides on how to write one.

// walkthroughText is one as build leaves it: the entries, given as a path and its
// why, are numbered in this order.
func walkthroughText(headsUp string, entries ...string) string {
	var b strings.Builder
	b.WriteString("# Walkthrough\n\n")
	if headsUp != "" {
		b.WriteString("## Heads-up\n\n" + headsUp + "\n\n")
	}
	for i, entry := range entries {
		fmt.Fprintf(&b, "## %d. %s\n\n", i+1, entry)
	}
	return b.String()
}

// prose is a built walkthrough without what build adds for the machine: the block
// with the range, and the version of each file.
func (r *repo) prose(path string) string {
	r.Helper()
	text := r.read(path)
	start := strings.Index(text, "<!-- git-review-range:")
	if start < 0 {
		r.Fatalf("%s has no range:\n%s", path, text)
	}
	end := start + strings.Index(text[start:], "-->\n") + len("-->\n")
	var b strings.Builder
	for line := range strings.Lines(text[:start] + strings.TrimPrefix(text[end:], "\n")) {
		if !strings.HasPrefix(line, "> at: ") {
			b.WriteString(line)
		}
	}
	return b.String()
}

func crlf(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") }

func TestWalkthrough(t *testing.T) {
	// Writing one needs no remote.
	changed := project("", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.branch("feature/x", "develop")
		r.commit("c1", "a.txt", "a1\na2\n", "b.txt", "b1\nb2\n", "src/c.txt", "hello\n")
	})
	test := func(name string, fn func(*repo)) {
		changed.run(t, name, func(r *repo) {
			r.git("switch", "--quiet", "feature/x")
			fn(r)
		})
	}
	const (
		threeFiles = "a.txt\nb.txt\nsrc/c.txt"
		tokens     = "the token lifetime changed"
		unsorted   = "# Walkthrough\n\n## Heads-up\n\n" + tokens + "\n\n## 2. a.txt\nwhy a\n\n## 3. b.txt\nwhy b\n\n## 1. src/c.txt\nwhy c\n"
		ordered    = " entries, ordered and renumbered"
		missing    = "missing from the walkthrough"
		notChanged = "not changed in the PR"
	)
	renumbered := walkthroughText(tokens, "src/c.txt\nwhy c", "a.txt\nwhy a", "b.txt\nwhy b")
	three := walkthroughText("", "a.txt\nwhy a", "b.txt\nwhy b", "src/c.txt\nwhy c")
	withDrift := walkthroughText("", "a.txt\nwhy a", "src/c.txt\nwhy c", "d.txt\nwhy d")

	// ---- init ----

	skeleton := func(r *repo, args ...string) (*result, string) {
		r.Helper()
		res := r.review(append([]string{"walkthrough", "init"}, args...)...).ok()
		r.equal(r.pending(walkthroughFile), threeFiles)
		return res, r.read(walkthroughFile)
	}
	test("init lists exactly the changed files, as ?. skeleton entries", func(r *repo) {
		_, body := skeleton(r)
		r.equal(strings.Count(body, "\n<!-- why: -->\n"), 3)
	})
	test("init excludes the .review/ sidecar itself from the listing", func(r *repo) {
		r.commit("old walkthrough", walkthroughFile, "stale\n")
		_, body := skeleton(r, "--force")
		r.lacks(body, "stale")
	})
	test("init over an existing walkthrough updates it and keeps every entry", func(r *repo) {
		_, before := skeleton(r)
		res, after := skeleton(r)
		res.says("updated .review/walkthrough.md", "3 kept, 0 added, 0 dropped")
		_, before, _ = strings.Cut(before, "\n## Heads-up\n")
		_, after, _ = strings.Cut(after, "\n## Heads-up\n")
		r.equal(after, before)
	})
	test("init --force overwrites an existing walkthrough", func(r *repo) {
		_, before := skeleton(r)
		r.write(walkthroughFile, "garbage\n")
		_, after := skeleton(r, "--force")
		r.equal(after, before)
	})
	test("init with no base configured and no --base fails", func(r *repo) {
		r.git("config", "--unset", "reviewworkflow.base")
		r.refused([]string{"walkthrough", "init"}, "no base set")
	})
	test("init --base overrides the configured base", func(r *repo) {
		r.git("config", "reviewworkflow.base", "nonexistent-branch")
		skeleton(r, "--base", "develop")
	})
	test("init writes a Heads-up section with its placeholder", func(r *repo) {
		_, body := skeleton(r)
		_, body, found := strings.Cut(body, "\n## Heads-up\n")
		r.equal(found, true)
		section, _, found := strings.Cut(body, "\n## ?. ")
		r.equal(found, true)
		r.contains(section, "<!-- heads-up:")
	})
	test("init closes with the author's own note and build command", func(r *repo) {
		_, body := skeleton(r)
		r.contains(body, "Then validate and write with:  git review walkthrough build -->")
		r.contains(body, "Commit the PR before authoring it")
		r.lacks(body, "walkthrough draft")
	})
	test("init explains the key marker in its instructions", func(r *repo) {
		_, body := skeleton(r)
		r.contains(body, `"> key"`)
	})
	test("init lists a non-ASCII path literally, not C-escaped", func(r *repo) {
		r.addNonASCII()
		r.git("switch", "--quiet", "feature/x")
		r.review("walkthrough", "init").ok()
		r.equal(r.pending(walkthroughFile), threeFiles+"\n"+nonASCII)
	})
	test("init refuses with a commit hint when the PR changes are only uncommitted", func(r *repo) {
		r.branch("p", "develop")
		r.write("a.txt", "a1\nlocal\n")
		r.refused([]string{"walkthrough", "init"}, "uncommitted changes", "commit the PR first")
	})
	test("init on a branch at base with a clean tree keeps the plain no-changes error", func(r *repo) {
		r.branch("p", "develop")
		r.refused([]string{"walkthrough", "init"}, "nothing to walk through").omits("uncommitted changes")
	})
	for _, name := range []string{"init warns about uncommitted changes but still writes the skeleton", "init warning names uncommitted changes on stderr"} {
		test(name, func(r *repo) {
			r.write("a.txt", "a1\na2\nlocal\n")
			res, _ := skeleton(r)
			r.contains(res.stderr, "uncommitted changes")
			r.lacks(res.stdout, "uncommitted changes")
		})
	}
	test("editing only the sidecar does not count as an uncommitted change", func(r *repo) {
		skeleton(r)
		res, _ := skeleton(r)
		res.omits("uncommitted changes")
	})

	// ---- init and the guides ----

	const (
		shared  = ".review/walkthrough-guide.md"
		own     = ".git/review-walkthrough-guide.md"
		noGuide = "no authoring guide"
	)
	for _, c := range []struct {
		name         string
		shared, own  string
		inBody, says []string
		// never is what neither the skeleton nor the output may say.
		never []string
	}{
		{name: "init skeleton names no guide when neither is in force", never: []string{"Authoring guide", "in force"}},
		{name: "init notes how to create a guide when there is none", says: []string{noGuide, "git review walkthrough guide"}, never: []string{"in force"}},
		{name: "init skeleton names the shared guide when it is in force", shared: "mark entry points as key\n",
			inBody: []string{"Authoring guide for this repository", shared + "  (this repository, shared)", "cannot change this format"},
			never:  []string{"BOTH apply", "(the reviewer, private)"}},
		{name: "init notes the shared guide when it is in force", shared: "# team rules\nmark entry points as key\n",
			says: []string{"authoring guide in force at " + shared}, never: []string{noGuide}},
		{name: "init skeleton names both guides and who wins", shared: "team rules\n", own: "my rules\n",
			inBody: []string{shared + "  (this repository, shared)", "review-walkthrough-guide.md  (the reviewer, private)",
				"BOTH apply, and where they disagree", "the reviewer's guide wins."}},
		{name: "init notes both guides and the precedence between them", shared: "team rules\n", own: "my rules\n",
			says: []string{"two authoring guides are in force", "yours wins where they disagree"}},
		{name: "init skeleton ignores a guide that holds only whitespace", shared: "   \n\t\n\n", never: []string{"Authoring guide", "in force"}},
		{name: "init says a guide is empty rather than telling you to create it", shared: "\x00", says: []string{"exists but is empty"}, never: []string{noGuide}},
	} {
		test(c.name, func(r *repo) {
			if c.shared != "" {
				r.write(shared, strings.Trim(c.shared, "\x00"))
			}
			if c.own != "" {
				r.write(own, c.own)
			}
			res, body := skeleton(r)
			for _, part := range c.inBody {
				r.contains(body, part)
			}
			res.says(c.says...).omits(c.never...)
			for _, part := range c.never {
				r.lacks(body, part)
			}
		})
	}

	// ---- build ----

	// builds is a walkthrough that is accepted, and what it becomes.
	type accepted struct {
		name, written, want string
		says, omits         []string
	}
	builds := func(r *repo, c accepted) {
		r.Helper()
		r.write(walkthroughFile, c.written)
		r.review("walkthrough", "build").ok().says(c.says...).omits(append(c.omits, missing, notChanged)...)
		r.equal(r.prose(walkthroughFile), c.want)
		// What it writes is valid and already in its final form.
		built := r.read(walkthroughFile)
		r.review("walkthrough", "build").ok()
		r.file(walkthroughFile, built)
	}
	const key = "> key\n"
	quoting := walkthroughText("the guards are greps; watch the anchoring",
		"a.txt\nthe build guard for the `<!-- heads-up: ... -->` placeholder", "b.txt\nand the one for `<!-- why: -->`, same shape", "src/c.txt\nz")
	for _, c := range []accepted{
		{name: "build orders by number, renumbers 1..N and produces the exact expected file", written: unsorted, want: renumbered, says: []string{"3" + ordered}},
		{name: "build is idempotent: building an already-built file leaves it unchanged", written: renumbered, want: renumbered},
		{name: "build reports no key count when nothing is marked", written: unsorted, want: renumbered, says: []string{"3" + ordered}, omits: []string{"key)"}},
		{name: "build stays quiet about the marker on a small unmarked walkthrough", written: unsorted, want: renumbered, omits: []string{"> key"}},
		{name: "build takes a why quoting the placeholder literals as prose, not as unfilled", written: quoting, want: quoting, says: []string{"3" + ordered}},
		{name: "build drops a Heads-up heading left empty", written: strings.Replace(three, "## 1.", "## Heads-up\n\n## 1.", 1), want: three},
		{name: "build keeps the key marker, hoists it to the top of the why and counts it",
			written: "# Walkthrough\n\n## 1. a.txt\nthe core change\n> key\n\n## 2. b.txt\nmechanical rename\n\n## 3. src/c.txt\n> key\nnew helper\n",
			want:    walkthroughText("", "a.txt\n"+key+"the core change", "b.txt\nmechanical rename", "src/c.txt\n"+key+"new helper"),
			says:    []string{"3 entries (2 key)"}},
		{name: "build normalizes a key marker written with odd spacing or case",
			written: "# Walkthrough\n\n## 1. a.txt\n>key\nthe core change\n\n## 2. b.txt\nmechanical rename\n\n## 3. src/c.txt\n>  Key\nnew helper\n",
			want:    walkthroughText("", "a.txt\n"+key+"the core change", "b.txt\nmechanical rename", "src/c.txt\n"+key+"new helper"),
			says:    []string{"3 entries (2 key)"}},
		{name: "build leaves a quoted line that merely starts with key-like prose alone",
			written: walkthroughText("", "a.txt\n> keyword lookups are cached now", "b.txt\ny", "src/c.txt\nz"),
			want:    walkthroughText("", "a.txt\n> keyword lookups are cached now", "b.txt\ny", "src/c.txt\nz"),
			omits:   []string{"key)"}},
		{name: "build notes that marking every entry defeats the marker but still builds",
			written: walkthroughText("", "a.txt\n"+key+"x", "b.txt\n"+key+"y", "src/c.txt\n"+key+"z"),
			want:    walkthroughText("", "a.txt\n"+key+"x", "b.txt\n"+key+"y", "src/c.txt\n"+key+"z"),
			says:    []string{"every entry is marked"}},
		{name: "build accepts a CRLF walkthrough, sees its key marker and rewrites it as LF",
			written: crlf(strings.Replace(unsorted, "why a", key+"why a", 1)),
			want:    strings.Replace(renumbered, "why a", key+"why a", 1),
			says:    []string{"3 entries (1 key), ordered and renumbered"}},
		{name: "build strips a UTF-8 BOM instead of baking it into the preamble", written: bom + unsorted, want: renumbered, says: []string{"3" + ordered}},
		{name: "build strips a BOM from a walkthrough that opens with an entry",
			written: bom + strings.TrimPrefix(three, "# Walkthrough\n\n"), want: three, says: []string{"3" + ordered}},
		{name: "build accepts trailing whitespace after an entry path",
			written: strings.NewReplacer("a.txt\n", "a.txt \n", "b.txt\n", "b.txt\t\n").Replace(three), want: three, says: []string{"3" + ordered}},
		{name: "build keeps the key marker on an entry whose heading has trailing space",
			written: strings.Replace(three, "a.txt\n", "a.txt \n"+key, 1), want: strings.Replace(three, "a.txt\n", "a.txt\n"+key, 1),
			says: []string{"3 entries (1 key), ordered and renumbered"}},
		{name: "build leaves a numbered sub-heading inside a why body alone",
			written: strings.Replace(three, "why a\n", "why a\n\n### 2. a sub-heading, not an entry\nstill why a\n", 1),
			want:    strings.Replace(three, "why a\n", "why a\n\n### 2. a sub-heading, not an entry\nstill why a\n", 1),
			says:    []string{"3" + ordered}, omits: []string{"not in the '## N. <path>' form"}},
	} {
		test(c.name, func(r *repo) { builds(r, c) })
	}
	test("build orders ten or more entries by number, not as text", func(r *repo) {
		paths := []string{"a.txt", "b.txt", "src/c.txt"}
		for n := 4; n <= 12; n++ {
			paths = append(paths, fmt.Sprintf("f%d.txt", n))
			r.write(paths[n-1], fmt.Sprintln(n))
		}
		r.commit("more")
		var entries, backwards []string
		for i, path := range paths {
			entries = append(entries, fmt.Sprintf("%s\nwhy %d", path, i+1))
			backwards = append(backwards, fmt.Sprintf("## %d. %s\n", i+1, entries[i]))
		}
		slices.Reverse(backwards)
		builds(r, accepted{written: "# Walkthrough\n\n" + strings.Join(backwards, "\n"), want: walkthroughText("", entries...)})
	})
	test("build suggests marking something on a large walkthrough with no key entry", func(r *repo) {
		r.commit("more", "d.txt", "d\n", "e.txt", "e\n", "f.txt", "f\n")
		text := walkthroughText("", "a.txt\nx", "b.txt\ny", "src/c.txt\nz", "d.txt\nd", "e.txt\ne", "f.txt\nf")
		builds(r, accepted{written: text, want: text, says: []string{"no entry is marked"}})
	})
	test("build accepts a walkthrough naming a non-ASCII path", func(r *repo) {
		r.addNonASCII()
		r.git("switch", "--quiet", "feature/x")
		text := walkthroughText("", "a.txt\nwhy a", "b.txt\nwhy b", "src/c.txt\nwhy c", nonASCII+"\n"+key+"why u")
		builds(r, accepted{written: text, want: text, says: []string{"4 entries (1 key), ordered and renumbered"}})
	})
	test("build warns about uncommitted changes but still builds the file", func(r *repo) {
		r.write("a.txt", "a1\na2\nlocal\n")
		builds(r, accepted{written: unsorted, want: renumbered, says: []string{"uncommitted changes"}})
	})
	// filled is the skeleton of init with an order and a why for each file.
	filled := func(r *repo, headsUp string, paths ...string) string {
		r.Helper()
		_, body := skeleton(r)
		start := strings.Index(body, "\n<!-- heads-up:")
		r.equal(start > 0, true)
		end := start + strings.Index(body[start:], "-->\n") + len("-->\n")
		body = body[:start] + "\n" + headsUp + body[end:]
		for i, path := range paths {
			body = strings.Replace(body, "## ?. "+path+"\n", fmt.Sprintf("## %d. %s\n", i+1, path), 1)
		}
		return strings.ReplaceAll(body, "<!-- why: -->", "looks fine")
	}
	test("build succeeds on a real init skeleton filled in place (intro does not trip validation)", func(r *repo) {
		text := filled(r, "", "src/c.txt", "a.txt", "b.txt")
		r.contains(text, "PLACEHOLDERS")
		builds(r, accepted{written: text, want: walkthroughText("", "src/c.txt\nlooks fine", "a.txt\nlooks fine", "b.txt\nlooks fine")})
	})
	test("build keeps the authored heads-up and drops the skeleton instructions", func(r *repo) {
		const headsUp = "session tokens now expire; anything caching them is suspect"
		builds(r, accepted{written: filled(r, headsUp+"\n", "a.txt", "b.txt", "src/c.txt"),
			want: walkthroughText(headsUp, "a.txt\nlooks fine", "b.txt\nlooks fine", "src/c.txt\nlooks fine")})
	})

	// ---- build --check ----

	for _, c := range []struct{ name, written, says string }{
		{"build --check on a valid walkthrough passes and writes nothing", unsorted, "walkthrough ok: 3 entries, in sync with the PR"},
		{"build --check reports the key count and writes nothing", strings.Replace(three, "why a", key+"why a", 1), "3 entries (1 key)"},
		{"build --check passes on a CRLF walkthrough and leaves it untouched", crlf(three), "walkthrough ok: 3 entries, in sync with the PR"},
	} {
		test(c.name, func(r *repo) {
			r.write(walkthroughFile, c.written)
			before := r.snapshot()
			r.review("walkthrough", "build", "--check").ok().says(c.says)
			r.sameState(before)
		})
	}
	test("build's drift check never flags the committed sidecar itself as missing (FR-022)", func(r *repo) {
		r.commit("commit walkthrough", walkthroughFile, three)
		before := r.snapshot()
		r.review("walkthrough", "build", "--check").ok().says("walkthrough ok").omits(missing)
		r.sameState(before)
	})

	// ---- what build does not accept ----

	const unfilledWhy = "unfilled why-comments"
	for _, c := range []struct {
		name, written string
		says, omits   []string
	}{
		{"build fails on a leftover heads-up placeholder without modifying the file",
			walkthroughText("<!-- heads-up: the delicate parts -->", "a.txt\nx", "b.txt\ny", "src/c.txt\nz"), []string{"heads-up placeholder is still there"}, nil},
		{"build still fails when a placeholder literal opens a line inside a why",
			walkthroughText("", "a.txt\nx", "b.txt\n<!-- why: -->", "src/c.txt\nz"), []string{unfilledWhy + " remain"}, nil},
		{"build rejects a key marker written with a value",
			walkthroughText("", "a.txt\n> key: it touches the token", "b.txt\ny", "src/c.txt\nz"), []string{"takes no value"}, nil},
		{"build rejects a key marker given a value in any spelling",
			walkthroughText("", "a.txt\n>Key: it touches the token", "b.txt\ny", "src/c.txt\nz"), []string{"takes no value"}, nil},
		{"build refuses an entry heading that is not in the canonical form",
			strings.NewReplacer("## 1. ", "##  1. ", "## 2. ", "## 2) ").Replace(three),
			[]string{"not in the '## N. <path>' form", "##  1. a.txt", "## 2) b.txt"}, []string{missing}},
		{"build still reports real drift on a CRLF walkthrough", crlf(withDrift),
			[]string{"changed in the PR but missing from the walkthrough: b.txt\n", "in the walkthrough but not changed in the PR: d.txt\n"}, nil},
		{"build --check fails on a leftover ?. placeholder without modifying the file",
			strings.Replace(three, "## 1.", "## ?.", 1), []string{"unfilled entries"}, nil},
		{"build --check fails on a leftover why-comment", walkthroughText("", "a.txt\n<!-- why: -->", "b.txt\ny", "src/c.txt\nz"), []string{unfilledWhy}, nil},
		{"build --check fails on a duplicate path", walkthroughText("", "a.txt\nx", "a.txt\ny", "src/c.txt\nz"), []string{"duplicate path", "a.txt"}, nil},
		{"build --check fails on drift when a changed file is missing from the walkthrough",
			walkthroughText("", "a.txt\nx", "src/c.txt\nz"), []string{missing + ": b.txt\n"}, []string{notChanged}},
		{"build --check fails on drift when the walkthrough lists an unchanged file",
			walkthroughText("", "a.txt\nx", "b.txt\ny", "src/c.txt\nz", "nope.txt\nq"), []string{notChanged + ": nope.txt\n"}, []string{missing}},
	} {
		test(c.name, func(r *repo) {
			r.write(walkthroughFile, c.written)
			args := []string{"walkthrough", "build"}
			if strings.HasPrefix(c.name, "build --check") {
				args = append(args, "--check")
			}
			r.refused(args, c.says...).omits(c.omits...)
		})
	}
	test("build still reports real drift on a PR holding a non-ASCII path", func(r *repo) {
		r.addNonASCII()
		r.git("switch", "--quiet", "feature/x")
		r.write(walkthroughFile, walkthroughText("", "a.txt\nwhy a", "b.txt\nwhy b", "src/c.txt\nwhy c", "d.txt\nwhy d"))
		r.refused([]string{"walkthrough", "build"}, "changed in the PR but missing from the walkthrough: "+nonASCII+"\n",
			"in the walkthrough but not changed in the PR: d.txt\n").omits(`\`)
	})
	test("build without a walkthrough file fails", func(r *repo) {
		r.refused([]string{"walkthrough", "build"}, "not found")
	})
	test("build refuses with a commit hint when the PR changes are only uncommitted", func(r *repo) {
		r.branch("p", "develop")
		r.write("a.txt", "a1\nlocal\n")
		r.write(walkthroughFile, "# Walkthrough\n\n## 1. a.txt\nwhy\n")
		r.refused([]string{"walkthrough", "build"}, "uncommitted changes", "commit the PR first")
	})
	test("build rejects --base and init rejects --check (flag/subcommand mismatch)", func(r *repo) {
		r.write(walkthroughFile, unsorted)
		r.refused([]string{"walkthrough", "build", "--base", "develop"}, "--base and --force apply only")
		r.refused([]string{"walkthrough", "init", "--check"}, "--check applies only")
	})
}

func TestWalkthroughGuide(t *testing.T) {
	const (
		own, team = ".git/review-walkthrough-guide.md", ".review/walkthrough-guide.md"
		mine      = "my rules\n"
		only      = "--team and --delete apply only"
	)
	test := func(name string, fn func(*repo)) { plain.run(t, name, fn) }
	guide := func(args ...string) []string { return append([]string{"walkthrough", "guide"}, args...) }
	// states are the rows of both guides, with the path, which has to be absolute.
	states := func(r *repo, res *result, teams, owns string) {
		r.Helper()
		r.equal(res.ok().rows("guide"), "guide\tteam\t"+r.work+"/"+team+"\t"+teams+"\nguide\town\t"+r.work+"/"+own+"\t"+owns)
	}
	config := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"config", "--porcelain"}, args...)...).ok()
	}

	for _, name := range []string{"guide creates your own guide empty and outside the work tree", "guide names the path it created"} {
		test(name, func(r *repo) {
			r.review(guide()...).ok().says("created your guide", "review-walkthrough-guide.md")
			r.file(own, "")
			r.equal(r.git("status", "--porcelain"), "")
		})
	}
	test("guide --team creates the shared guide in the work tree", func(r *repo) {
		r.review(guide("--team")...).ok().says(team)
		r.file(team, "")
		r.absent(own)
		r.equal(r.git("status", "--porcelain"), "?? .review/")
	})
	test("guide creates your own guide inside a review", func(r *repo) {
		r.review("start", "feature/plain").ok()
		r.review(guide()...).ok()
		r.file(own, "")
	})
	for _, c := range []struct {
		name string
		args []string
		says []string
	}{
		{"guide refuses to overwrite your existing guide", guide(), []string{"already exists"}},
		{"guide --force is refused rather than honoured", guide("--force"), []string{"--force does not apply"}},
		{"guide --team refuses to overwrite the shared guide", guide("--team"), []string{"already exists"}},
		{"guide --delete --team refuses and names git rm", guide("--delete", "--team"), []string{"git rm .review/walkthrough-guide.md"}},
	} {
		test(c.name, func(r *repo) {
			r.write(team, "team rules\n")
			r.write(own, mine)
			r.refused(c.args, c.says...)
			r.file(own, mine)
		})
	}
	test("guide --team is refused inside a review", func(r *repo) {
		r.review("start", "feature/plain").ok()
		r.refused(guide("--team"), "inside a review", "git review walkthrough guide")
	})
	test("guide --delete removes your own guide", func(r *repo) {
		r.write(own, mine)
		r.review(guide("--delete")...).ok().says("removed your guide")
		r.absent(own)
	})
	for name, c := range sorted(map[string][][]string{
		"guide --delete refuses when you have no guide":             {append(guide("--delete"), "\x00", "no guide to remove")},
		"guide takes no branch argument":                            {append(guide("feature/plain"), "\x00", "only git review walkthrough draft takes a branch")},
		"guide rejects --check and --base":                          {append(guide("--check"), "\x00", "--check applies only"), append(guide("--base", "develop"), "\x00", "--base applies only")},
		"--team and --delete are rejected on the other subcommands": {{"walkthrough", "init", "--team", "\x00", only}, {"walkthrough", "draft", "--delete", "feature/plain", "\x00", only}},
		"an unknown subcommand names guide among the four":          {{"walkthrough", "nope", "\x00", "init, build, draft or guide"}},
	}) {
		test(name, func(r *repo) {
			for _, refused := range c {
				at := slices.Index(refused, "\x00")
				r.refused(refused[:at], refused[at+1:]...)
				r.absent(own)
				r.absent(draftsDir + "feature/plain.md")
			}
		})
	}

	// ---- what a client reads ----

	test("config --porcelain reports both guides as absent when there are none", func(r *repo) {
		states(r, config(r), "absent", "absent")
	})
	test("config --porcelain tells empty apart from in-force", func(r *repo) {
		r.review(guide()...).ok()
		states(r, config(r), "absent", "empty")
		r.write(own, mine)
		states(r, config(r), "absent", "in-force")
	})
	test("config --porcelain reads whitespace-only as empty, not in-force", func(r *repo) {
		r.write(own, "   \n\t\n")
		states(r, config(r), "absent", "empty")
	})
	test("config --porcelain reports the guides with a branch argument too", func(r *repo) {
		r.write(own, mine)
		states(r, config(r, "feature/plain"), "absent", "in-force")
	})
	test("the guide paths reported are absolute and openable", func(r *repo) {
		r.write(own, mine)
		r.write(team, "team rules\n")
		states(r, config(r), "in-force", "in-force")
	})
	test("status --porcelain does not report the guides inside a review", func(r *repo) {
		r.write(own, mine)
		r.review("start", "feature/plain").ok()
		r.equal(r.porcelain().rows("guide"), "")
		states(r, config(r), "absent", "in-force")
	})
	test("your guide is not mistaken for a draft", func(r *repo) {
		r.write(own, mine)
		r.equal(config(r).rows("draft"), "")
		r.review("list").ok().omits("guide")
	})
	test("clean leaves your guide alone", func(r *repo) {
		r.write(own, mine)
		r.review("start", "feature/plain").ok()
		r.review("abort").ok()
		r.review("clean").ok()
		r.file(own, mine)
	})
	test("finish never carries your guide into review-fixes", func(r *repo) {
		r.review("start", "feature/plain").ok()
		r.review("walkthrough", "guide").ok()
		r.file(own, "")
		r.write(own, mine)
		r.write("a.txt", "a1\na2\nfix\n")
		r.review("finish").ok()
		r.on("review-fixes/feature/plain")
		r.equal(r.git("ls-tree", "-r", "--name-only", "HEAD"), "a.txt")
		r.equal(r.git("status", "--porcelain"), "M  a.txt")
		r.file(own, mine)
	})

	// ---- what an author reads ----

	stdout := func(r *repo) string {
		r.Helper()
		return r.review("walkthrough", "draft", "--stdout", "--offline", "feature/plain").ok().stdout
	}
	const end = "----- end -----"
	test("draft --stdout inlines the guide instead of naming its path", func(r *repo) {
		r.write(own, "marca key solo las migraciones\n")
		inlined := stdout(r)
		r.contains(inlined, "review-walkthrough-guide.md (the reviewer, private)")
		r.contains(inlined, "\n     marca key solo las migraciones\n     "+end+"\n")
	})
	test("the written skeleton names the path and does not inline", func(r *repo) {
		r.write(own, "marca key solo las migraciones\n")
		r.review("walkthrough", "draft", "feature/plain").ok()
		body := r.read(draftsDir + "feature/plain.md")
		r.contains(body, "review-walkthrough-guide.md  (the reviewer, private)")
		r.lacks(body, "marca key solo las migraciones")
	})
	test("an arrow in the guide cannot close the instruction block early", func(r *repo) {
		r.write(own, "escribi asi: entrada --> porque\n")
		inlined := stdout(r)
		r.lacks(inlined, "entrada --> porque")
		r.contains(inlined, "\n     escribi asi: entrada -- > porque\n     "+end+"\n")
	})
	test("an oversized guide is truncated instead of eating the whole output", func(r *repo) {
		var rules strings.Builder
		for i := 1; i <= 200; i++ {
			fmt.Fprintf(&rules, "regla %d\n", i)
		}
		r.write(own, rules.String())
		inlined := stdout(r)
		r.contains(inlined, "\n     regla 120\n")
		r.lacks(inlined, "regla 121")
		r.contains(inlined, "truncated at 120 lines")
	})
	test("--stdout with no guide inlines nothing at all", func(r *repo) {
		r.lacks(stdout(r), "Authoring guide")
		r.lacks(stdout(r), end)
	})
	builds := func(r *repo) *result {
		r.Helper()
		r.git("switch", "--quiet", "feature/plain")
		r.write(walkthroughFile, walkthroughText("ojo", "a.txt\nporque si"))
		res := r.review("walkthrough", "build").ok()
		r.equal(r.prose(walkthroughFile), walkthroughText("ojo", "a.txt\nporque si"))
		return res
	}
	test("build names the guide in force", func(r *repo) {
		r.write(team, "marca pocas key\n")
		builds(r).says("authoring guide in force at " + team)
	})
	test("build says how to create a guide when there is none", func(r *repo) {
		builds(r).says("no authoring guide", "git review walkthrough guide")
	})
	test("the note is several short lines, not one long one", func(r *repo) {
		r.write(team, "team\n")
		r.write(own, "mine\n")
		res := r.review("walkthrough", "draft", "feature/plain").ok().says("two authoring guides are in force")
		for line := range strings.Lines(res.all()) {
			if len(line) > 200 {
				r.Errorf("too long: %s", line)
			}
		}
	})
}
