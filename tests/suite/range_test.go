package suite

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Which commits a review covers, and what comes out of it.

const nonASCII = "src/文書.txt"

// addNonASCII publishes one more commit, with a path that Git prints escaped by
// default.
func (r *repo) addNonASCII() {
	r.Helper()
	r.advance("feature/x", "touch-nonascii", nonASCII, "u\n")
	r.contains(r.git("-c", "core.quotePath=true", "diff", "--name-only", "develop", "feature/x"), `"src/\346`)
}

func TestRange(t *testing.T) {
	ranged := project("origin", func(r *repo) {
		r.commit("base", "base.txt", "base\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-add-a", "a.txt", "a\n")
		r.commit("c2-add-b", "b.txt", "b\n")
		r.push()
	})
	// Someone reviewed the pull request, and two more commits arrived since.
	reviewed := project("origin", func(r *repo) {
		r.commit("base", "base.txt", "base\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-add-a", "a.txt", "a\n")
		r.commit("c2-add-b", "b.txt", "b\n")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.review("start", "feature/x").ok()
		r.review("finish").ok()
		r.git("switch", "--quiet", "develop")
		r.review("clean", "feature/x").ok()
		r.git("switch", "--quiet", "feature/x")
		r.commit("c3-add-c", "c.txt", "c\n")
		r.commit("c4-add-d", "d.txt", "d\n")
		r.push()
	})
	first := func(r *repo) string { r.Helper(); return r.git("rev-parse", "feature/x~1") }
	// extracts: only the line that the reviewer added, and not the author's work.
	extracts := func(r *repo, file, line string) {
		r.Helper()
		r.equal(r.staged(), file)
		r.equal(r.added(), line)
	}

	ranged.run(t, "--from stages only the commits after the given commit", func(r *repo) {
		r.review("start", "feature/x", "--from", first(r)).ok()
		r.equal(r.staged(), "b.txt")
	})
	ranged.run(t, "--from --step walks only the commits after the given commit", func(r *repo) {
		r.review("start", "feature/x", "--from", first(r), "--step").ok().says("[1/1]", "c2-add-b")
	})
	ranged.run(t, "--from accepts an abbreviated commit hash", func(r *repo) {
		r.review("start", "feature/x", "--from", first(r)[:7]).ok()
		r.equal(r.staged(), "b.txt")
	})

	for _, c := range []struct {
		name string
		args []string
		says string
	}{
		{"--from rejects an unknown commit", []string{"--from", "deadbeef"}, "unknown commit"},
		{"--from= with an empty value is rejected, not silently ignored", []string{"--from="}, "--from requires a commit"},
		{"--from with an empty argument is rejected, not silently ignored", []string{"--from", ""}, "--from requires a commit"},
		{"--from rejects a commit that is not an ancestor of the PR", []string{"--from", "off-branch"}, "not an ancestor"},
		{"--delta and --from cannot be combined", []string{"--delta", "--from", "feature/x~1"}, "only one of --delta and --from"},
		{"an explicit base cannot be combined with --delta", []string{"develop", "--delta"}, "base is ignored with --delta/--from"},
		{"an explicit base cannot be combined with --from", []string{"develop", "--from", "feature/x~1"}, "base is ignored with --delta/--from"},
	} {
		ranged.run(t, c.name, func(r *repo) {
			r.branch("off-branch", "develop")
			r.commit("off-branch", "x.txt", "x\n")
			r.git("switch", "--quiet", "develop")
			before := r.snapshot()
			r.review(append([]string{"start", "feature/x"}, c.args...)...).refuses(c.says)
			r.unchanged(before, "branch", "head", "refs", "config", "index", "worktree")
		})
	}

	reviewed.run(t, "--delta --step walks only the new commits after a prior review", func(r *repo) {
		r.review("start", "feature/x", "--delta", "--step").ok().says("[1/2]", "c3-add-c")
	})
	reviewed.run(t, "--delta --delta is harmless (a duplicated flag)", func(r *repo) {
		r.review("start", "feature/x", "--delta", "--delta").ok()
		r.equal(r.staged(), "c.txt\nd.txt")
	})
	reviewed.run(t, "--delta --step then finish replays edits onto the new tip", func(r *repo) {
		r.review("start", "feature/x", "--delta", "--step").ok()
		r.write("c.txt", "c\nFIXC\n")
		r.review("next").ok()
		r.review("next").ok()
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		extracts(r, "c.txt", "FIXC")
	})
	reviewed.run(t, "--delta then finish extracts only the reviewer edits", func(r *repo) {
		r.review("start", "feature/x", "--delta").ok()
		r.write("c.txt", "c\nFIXC\n")
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		extracts(r, "c.txt", "FIXC")
	})
	for name, flags := range map[string][]string{
		"--from then finish extracts only the reviewer edits":        nil,
		"--from --step then finish extracts only the reviewer edits": {"--step"},
	} {
		ranged.run(t, name, func(r *repo) {
			r.review(append([]string{"start", "feature/x", "--from", first(r)}, flags...)...).ok()
			r.write("b.txt", "b\nFIXB\n")
			r.review("finish").ok()
			r.on("review-fixes/feature/x")
			extracts(r, "b.txt", "FIXB")
		})
	}
	ranged.run(t, "--from --onto-source stages only the reviewer edits on the PR branch", func(r *repo) {
		tip := r.git("rev-parse", "feature/x")
		r.review("start", "feature/x", "--from", first(r)).ok()
		r.write("b.txt", "b\nFIXB\n")
		r.review("finish", "--onto-source").ok().says("feature/x ready with your edits staged")
		r.on("feature/x")
		r.equal(r.git("rev-parse", "feature/x"), tip)
		extracts(r, "b.txt", "FIXB")
	})

	ranged.run(t, "--from on the base branch itself does not collapse the diff to nothing", func(r *repo) {
		// Base and source are the same ref: their merge-base is the tip, which is
		// not base content merged after the start.
		start := r.git("rev-parse", "develop")
		r.commit("c0-add-extra", "extra.txt", "extra\n")
		r.push()
		r.review("start", "develop", "--from", start).ok()
		r.equal(r.staged(), "extra.txt")
	})
	ranged.run(t, "--from does not collapse the diff when the base already contains the whole source branch", func(r *repo) {
		// The same case with two branches: develop is ahead of the merged one.
		start := r.git("rev-parse", "develop")
		r.branch("feature/old", "develop")
		r.commit("old-c1-add-e", "e.txt", "e\n")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.git("merge", "--quiet", "--no-edit", "--no-ff", "feature/old")
		r.push()
		r.review("start", "feature/old", "--from", start).ok()
		r.equal(r.staged(), "e.txt")
	})
}

func TestMerge(t *testing.T) {
	// The PR merged develop into itself. A review shows the author's own changes,
	// not the base content that the merge brought in.
	merged := project("origin", func(r *repo) {
		r.commit("base", "base.txt", "base\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1", "feature.txt", "f1\n")
		r.push()
		r.advance("develop", "develop D2", "dev-only.txt", "DEV\n")
		r.git("switch", "--quiet", "feature/x")
		r.git("merge", "--quiet", "--no-edit", "develop")
		r.commit("c3", "feature.txt", "f1\nf2\n")
		r.push()
	})
	// again merges develop once more, and one commit follows. It returns the tip
	// that there was.
	again := func(r *repo) string {
		r.Helper()
		r.needsFold()
		before := r.git("rev-parse", "origin/feature/x")
		r.advance("develop", "develop D3", "dev-only2.txt", "DEV2\n")
		r.git("switch", "--quiet", "feature/x")
		r.git("merge", "--quiet", "--no-edit", "develop")
		r.git("switch", "--quiet", "develop")
		r.advance("feature/x", "c5", "feature.txt", "f1\nf2\nf4\n")
		return before
	}

	merged.run(t, "whole review excludes base content merged into the PR", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.equal(r.staged(), "feature.txt")
	})
	merged.run(t, "--step skips the base merge and never shows base content", func(r *repo) {
		r.review("start", "feature/x", "--step").ok()
		r.equal(r.meta("feature/x", "reviewcount"), "2")
		r.review("next").ok().says("\nc3\n").omits("dev-only.txt")
	})
	merged.run(t, "--delta excludes base content merged since the last review", func(r *repo) {
		r.git("config", "reviewworkflow.feature/x.reviewed", again(r))
		r.review("start", "feature/x", "--delta").ok()
		r.equal(r.staged(), "feature.txt")
	})
	merged.run(t, "--from excludes base content merged after the given commit", func(r *repo) {
		r.review("start", "feature/x", "--from", again(r)).ok()
		r.equal(r.staged(), "feature.txt")
	})
	merged.run(t, "--delta --step walks only the author's new commit, not the base merge", func(r *repo) {
		r.git("config", "reviewworkflow.feature/x.reviewed", again(r))
		r.review("start", "feature/x", "--delta", "--step").ok()
		r.equal(r.meta("feature/x", "reviewcount"), "1")
		r.review("status").ok().says("step  [1/1] on " + r.git("rev-parse", "--short", "origin/feature/x") + " c5\n")
	})
	merged.run(t, "--step review finish with a merge in the PR extracts only reviewer edits", func(r *repo) {
		r.review("start", "feature/x", "--step").ok()
		r.review("next").ok()
		r.equal(r.git("write-tree"), r.git("rev-parse", "feature/x^{tree}"))
		r.appendTo("feature.txt", "FIX\n")
		r.review("finish").ok()
		r.equal(r.added(), "FIX")
	})
	merged.run(t, "review finish on a merged branch extracts only the reviewer edits", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.appendTo("feature.txt", "FIX\n")
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		r.equal(r.added(), "FIX")
	})
	merged.run(t, "review degrades gracefully when merge-tree is unavailable", func(r *repo) {
		from := r.git("rev-parse", "origin/feature/x")
		r.advance("develop", "develop D3", "dev-only2.txt", "DEV2\n")
		r.git("switch", "--quiet", "feature/x")
		r.git("merge", "--quiet", "--no-edit", "develop")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.wrapGit(`[ "$1" != merge-tree ] || exit 1
exec "$REAL_GIT" "$@"
`)
		r.direct("start", "feature/x", "--from", from).ok().says("could not exclude merged base content")
		// The content is there, so what the note says is true.
		r.equal(r.staged(), "dev-only2.txt")
	})
	for name, flag := range map[string]string{
		"--from --step stages only the author's changes since the cutoff":       "--from",
		"--delta --step stages only the author's changes since the last review": "--delta",
	} {
		merged.run(t, name, func(r *repo) {
			cutoff := again(r)
			r.advance("feature/x", "c6", "later.txt", "later PR change\n")
			args := []string{"start", "feature/x", "--step", flag}
			if flag == "--from" {
				args = append(args, cutoff)
			} else {
				r.git("config", "reviewworkflow.feature/x.reviewed", cutoff)
			}
			r.review(args...).ok()
			r.equal(r.staged(), "feature.txt\nlater.txt")
			r.equal(r.git("show", "HEAD:dev-only2.txt"), "DEV2")
			r.equal(r.git("show", "HEAD:feature.txt"), r.git("show", cutoff+":feature.txt"))
			r.equal(r.git("write-tree"), r.git("rev-parse", "origin/feature/x^{tree}"))
			r.review("status").ok().says("[1/2]", "c5")
			r.review("next").ok().says("[2/2]", "c6")
			r.review("next").ok().omits("develop D3")
			r.appendTo("feature.txt", "reviewer fix\n")
			r.review("finish").ok()
			r.equal(r.git("rev-parse", "HEAD"), r.git("rev-parse", "origin/feature/x"))
			r.equal(r.staged(), "feature.txt")
			r.equal(r.added(), "reviewer fix")
		})
	}
	merged.run(t, "review finish --onto-source on a merged branch stages only reviewer edits", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.appendTo("feature.txt", "FIX\n")
		r.review("finish", "--onto-source").ok()
		r.on("feature/x")
		r.equal(r.staged(), "feature.txt")
		r.equal(r.added(), "FIX")
	})
}

func TestStep(t *testing.T) {
	stepped := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-touch-a", "a.txt", "a1\na2\n")
		r.commit("c2-touch-b", "b.txt", "b1\nb2\n")
		r.push()
	})
	// stepping is inside the review, on the first commit.
	stepping := func(name string, fn func(*repo)) {
		stepped.run(t, name, func(r *repo) { r.review("start", "feature/x", "--step").ok(); fn(r) })
	}
	// complete: the index is the whole PR, and nothing is edited.
	complete := func(r *repo) {
		r.Helper()
		r.equal(r.staged(), "a.txt\nb.txt")
		r.equal(r.git("diff", "--name-only"), "")
	}
	// A long diffstat scrolls away; the header stays next to the prompt.
	statFirst := func(res *result, header, subject string) {
		res.r.Helper()
		out := res.ok().says(subject).all()
		stat, at := regexp.MustCompile(`[0-9]+ files? changed`).FindStringIndex(out), strings.Index(out, header)
		if stat == nil || at < stat[0] {
			res.report("expected the diffstat before " + header)
		}
	}

	stepped.run(t, "--step reads the first commit with the complete PR staged", func(r *repo) {
		r.review("start", "feature/x", "--step").ok().says("[1/2]", "c1-touch-a")
		r.on("review/feature/x")
		complete(r)
	})
	stepped.run(t, "--step prints the diffstat before the header so the header stays near the prompt", func(r *repo) {
		statFirst(r.review("start", "feature/x", "--step"), "[1/2]", "c1-touch-a")
	})
	stepped.run(t, "--step --step is harmless (a duplicated flag)", func(r *repo) {
		r.review("start", "feature/x", "--step", "--step").ok().says("[1/2]")
		r.on("review/feature/x")
	})
	stepping("review next prints the diffstat before the header too", func(r *repo) {
		statFirst(r.review("next"), "[2/2]", "c2-touch-b")
	})
	stepping("review next at the last commit reports the end", func(r *repo) {
		r.review("next").ok()
		r.review("next").ok().says("no more commits")
		r.equal(r.meta("feature/x", "reviewreadstep"), "2")
	})
	stepping("review finish extracts edits in one checkout while reading different commits", func(r *repo) {
		r.write("a.txt", "a1\na2\nFIXA\n")
		r.review("next").ok()
		r.write("b.txt", "b1\nb2\nFIXB\n")
		r.review("prev").ok()
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		// The author's lines belong to the tip, not to the extracted fixes.
		r.equal(r.added(), "FIXA\nFIXB")
		r.equal(r.git("show", ":b.txt"), "b1\nb2\nFIXB")
		r.equal(r.git("for-each-ref", "refs/review-edits/feature/x/"), "")
	})
	stepping("save and continue preserve the full step checkout and its reading position", func(r *repo) {
		r.appendTo("b.txt", "FIXB\n")
		r.review("next").ok()
		r.review("preview").ok().says("\n+FIXB\n")
		r.review("save").ok()
		r.on("develop")
		r.equal(r.git("for-each-ref", "refs/review-saved-edits/feature/x/"), "")
		r.review("continue", "feature/x").ok().says("[2/2]")
		r.equal(r.git("write-tree"), r.git("rev-parse", "feature/x^{tree}"))
		r.file("b.txt", "b1\nb2\nFIXB\n")
		r.review("finish").ok()
		r.equal(r.staged(), "b.txt")
		r.equal(r.added(), "FIXB")
	})
	stepping("review finish works even without advancing to the end", func(r *repo) {
		r.write("a.txt", "a1\na2\nFIXA\n")
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		r.equal(r.added(), "FIXA")
		r.git("rev-parse", "--verify", "--quiet", "refs/heads/review/feature/x")
	})
	stepped.run(t, "review next requires step mode", func(r *repo) {
		r.review("start", "feature/x").ok()
		before := r.snapshot()
		r.review("next").refuses("not started with git review start --step")
		r.unchanged(before)
	})
	stepping("review next with no edits keeps the full PR staged and creates no bank", func(r *repo) {
		r.review("next").ok()
		r.equal(r.git("for-each-ref", "refs/review-edits/"), "")
		r.equal(r.meta("feature/x", "reviewreadstep"), "2")
		complete(r)
	})
	stepping("review finish with no edits lands on empty review-fixes", func(r *repo) {
		r.review("finish").ok().says("no review changes")
		r.on("review-fixes/feature/x")
		r.equal(r.git("rev-parse", "HEAD"), r.git("rev-parse", "feature/x"))
		r.equal(r.staged(), "")
		if r.meta("feature/x", "reviewundohead") == "" {
			r.Fatal("expected an undo point")
		}
	})
	stepped.run(t, "--step on a single-commit PR stages its diff then ends", func(r *repo) {
		r.branch("feature/solo", "develop")
		r.commit("solo-commit", "solo.txt", "solo\n")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.review("start", "feature/solo", "--step").ok()
		r.equal(r.staged(), "solo.txt")
		r.equal(r.git("diff", "--name-only"), "")
		r.review("next").ok().says("no more commits")
	})
	stepping("reverting a banked edit to clean does not resurrect it at finish", func(r *repo) {
		r.write("a.txt", "a1\na2\nEDIT\n")
		r.review("next").ok()
		r.review("prev").ok()
		r.git("checkout", "--", "a.txt")
		r.review("next").ok()
		r.review("finish").ok()
		r.equal(r.staged(), "")
	})
	stepped.run(t, "--step prints a non-ASCII path literally in the diffstat", func(r *repo) {
		r.addNonASCII()
		r.review("start", "feature/x", "--step").ok()
		r.review("next").ok()
		r.review("next").ok().says("[3/3]", nonASCII).omits(`\346`)
		r.contains(r.review("status", "--porcelain").ok().stdout, "\nfile\t1\t"+nonASCII+"\n")
		r.equal(r.git("show", ":"+nonASCII), "u")
	})
}

func TestStepReplay(t *testing.T) {
	// The edits of a review are applied in one go. Replaying them commit by commit,
	// as an ordinary cherry-pick does, conflicts on neighbouring lines: this is what
	// Git does by itself, and why the review does not bank them by commit.
	numbered := project("origin", func(r *repo) {
		var big strings.Builder
		for i := range 20 {
			big.WriteString("L" + strconv.Itoa(i+1) + "\n")
		}
		r.commit("base", "big.txt", big.String(), "a.txt", "a\n")
		r.push()
		r.branch("feature/x", "develop")
		for _, n := range []string{"1", "2", "3"} {
			r.commit("c"+n, "f"+n+".txt", n+"\n")
		}
		r.push()
	})
	numbered.run(t, "a plain git cherry-pick of the same two edits conflicts identically", func(r *repo) {
		big := r.read("big.txt")
		for i, line := range []string{"L10", "L11"} {
			r.branch("edit-"+strconv.Itoa(i), "develop")
			r.commit(line, "big.txt", strings.Replace(big, line+"\n", line+"-EDIT\n", 1))
		}
		r.git("switch", "--quiet", "--detach", "feature/x")
		r.git("cherry-pick", "edit-0")
		r.tryGit("cherry-pick", "edit-1").exits(1)
		r.contains(r.read("big.txt"), "<<<<<<<")
	})
}

func TestPreview(t *testing.T) {
	long := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-touch-a", "a.txt", "a1\na2\n")
		r.commit("c2-touch-b", "b.txt", "b1\nb2\n")
		r.commit("c3-touch-c", "c.txt", "c\n")
		r.commit("c4-touch-d", "d.txt", "d\n")
		r.push()
	})
	const numeric = "error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review abort"
	whole := func(name string, fn func(*repo)) {
		long.run(t, "preview "+name, func(r *repo) { r.review("start", "feature/x", "develop").ok(); fn(r) })
	}
	stepping := func(name string, fn func(*repo)) {
		long.run(t, "preview (step) "+name, func(r *repo) { r.review("start", "feature/x", "--step").ok(); fn(r) })
	}

	whole("(whole) shows your edits and leaves the review untouched", func(r *repo) {
		r.write("a.txt", "a1\na2\nWHOLEFIX\n")
		before := r.snapshot()
		r.review("preview").ok().says("\n+WHOLEFIX\n")
		r.unchanged(before, "branch", "head", "refs", "config", "index", "worktree")
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		r.equal(r.added(), "WHOLEFIX")
	})
	whole("(whole) includes brand-new untracked files", func(r *repo) {
		r.write("newfile.txt", "brand new\n")
		r.review("preview").ok().says("newfile.txt", "\n+brand new\n")
	})
	whole("(whole) with no edits says so and exits 0", func(r *repo) {
		r.review("preview").ok().says("no review changes yet")
	})
	whole("--stat shows a summary", func(r *repo) {
		r.write("a.txt", "a1\na2\nWHOLEFIX\n")
		r.review("preview", "--stat").ok().says("a.txt", "1 file changed").omits("WHOLEFIX")
	})
	whole("(whole) shows file deletions", func(r *repo) {
		r.remove("a.txt")
		r.review("preview").ok().says("diff --git a/a.txt b/a.txt\ndeleted file")
	})
	long.run(t, "preview (whole, --from) shows edits against the tip regardless of range", func(r *repo) {
		r.review("start", "feature/x", "--from", r.git("rev-parse", "feature/x~3")).ok()
		r.write("d.txt", "d\nFROMFIX\n")
		r.review("preview").ok().says("\n+FROMFIX\n").omits("\n+d\n")
	})
	whole("leaves no temporary index files behind and is repeatable", func(r *repo) {
		r.write("a.txt", "a1\na2\nWHOLEFIX\n")
		files := r.names(".git")
		first := r.review("preview").ok().stdout
		r.equal(r.review("preview").ok().stdout, first)
		r.equal(r.names(".git"), files)
	})
	stepping("rejects a step past the last commit instead of exit 128", func(r *repo) {
		r.git("config", "branch.review/feature/x.reviewstep", "99")
		r.review("preview").fails(1, numeric)
	})
	stepping("rejects step 0 and a non-numeric step", func(r *repo) {
		r.git("config", "branch.review/feature/x.reviewstep", "0")
		r.review("preview").fails(1, numeric)
		r.git("config", "branch.review/feature/x.reviewstep", "abc")
		r.review("preview").refuses("not a positive integer")
	})
	long.run(t, "preview off a review branch fails", func(r *repo) {
		r.review("preview").fails(2, "error: not on a review/* branch (HEAD is develop)")
	})
	stepping("reports a deleted reviewcount key instead of dying silently", func(r *repo) {
		r.write("a.txt", "a1\na2\nX\n")
		r.git("config", "--unset", "branch.review/feature/x.reviewcount")
		r.review("preview").refuses("missing review metadata")
	})
	for name, c := range map[string]struct{ flags, says []string }{
		"preview --stat prints a non-ASCII path literally":             {[]string{"--stat"}, []string{nonASCII}},
		"preview prints a non-ASCII path literally in the diff header": {nil, []string{"a/" + nonASCII, "b/" + nonASCII, "\n+EDIT\n"}},
	} {
		long.run(t, name, func(r *repo) {
			r.addNonASCII()
			r.review("start", "feature/x", "develop").ok()
			r.write(nonASCII, "u\nEDIT\n")
			r.review(append([]string{"preview"}, c.flags...)...).ok().says(c.says...).omits(`\346`)
		})
	}
}

func TestFinishState(t *testing.T) {
	// What `list --porcelain` says of a closure that can still be undone. The
	// conflict seen from inside the review is with the rest of status --porcelain.
	small := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-touch-a", "a.txt", "a1\na2\n")
		r.push()
	})
	edited := func(name string, fn func(*repo)) {
		small.run(t, name, func(r *repo) {
			r.review("start", "feature/x").ok()
			r.write("a.txt", "a1\na2\nFIX\n")
			fn(r)
		})
	}
	for _, c := range []struct{ name, flag, branch, onto string }{
		{"list --porcelain reports a completed closure as pending with onto 0", "", "review-fixes/feature/x", "0"},
		{"list --porcelain reports a completed --onto-source closure as pending with onto 1, branch still review/<src>", "--onto-source", "feature/x", "1"},
	} {
		edited(c.name, func(r *repo) {
			r.review(strings.Fields("finish " + c.flag)...).ok()
			r.on(c.branch)
			res := r.review("list", "--porcelain").ok()
			r.equal(res.rows("finish"), "finish\treview/feature/x\tpending\t"+c.onto)
			r.equal(res.rows("branch", 1, 2), "branch\treview/feature/x")
		})
	}
	edited("list --porcelain emits no finish record without any closure pending", func(r *repo) {
		r.equal(r.review("list", "--porcelain").ok().count("finish"), 0)
	})
	edited("the finish pending record leaves list --porcelain once --abort undoes the closure", func(r *repo) {
		r.review("finish").ok()
		r.review("finish", "--abort").ok()
		r.equal(r.review("list", "--porcelain").ok().count("finish"), 0)
		r.equal(r.meta("feature/x", "reviewundohead"), "")
	})
	small.run(t, "next refuses after finish on a walk review and leaves walkstep alone", func(r *repo) {
		r.branch("feature/walkfin", "develop")
		r.commit("walk-files", "a.txt", "a1\na2\n", "b.txt", "b1\nb2\n",
			".review/walkthrough.md", "# Walkthrough\n\n## 1. a.txt\n\nwhy a\n\n## 2. b.txt\n\nwhy b\n")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.review("start", "feature/walkfin").ok()
		r.equal(r.meta("feature/walkfin", "reviewmode"), "walk")
		r.appendTo("a.txt", "FIX\n")
		r.review("finish").ok()
		r.git("switch", "--quiet", "review/feature/walkfin")
		before := r.snapshot()
		r.review("next").refuses("a previous finish on review/feature/walkfin has not been resolved", "git review finish --abort")
		r.unchanged(before)
		r.equal(r.meta("feature/walkfin", "reviewwalkstep"), "1")
	})
	small.run(t, "status --porcelain and list --porcelain are unchanged when no closure is in progress", func(r *repo) {
		r.review("start", "feature/x").ok()
		token := r.token()
		want := "state\treview/feature/x\tfeature/x\t" + r.git("rev-parse", "origin/feature/x") +
			"\twhole\tnone\nentry\t1\ta.txt\nbase\tdevelop\ncapability\tsave-state\ncapability\tcomments-paths\nguard\t" + token
		r.review("status", "--porcelain").prints(want)
		r.review("--expect-state", token, "status", "--porcelain").prints(want)
		r.git("switch", "--quiet", "--discard-changes", "develop")
		r.review("list", "--porcelain").prints("branch\treview/feature/x\t0\t0\t0\twhole")
	})
}
