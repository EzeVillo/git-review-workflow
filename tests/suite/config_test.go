package suite

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// `git review config`: the settings, and what a panel asks before a start.

// order is a walkthrough with these entries: "path" or "path > key".
func order(entries ...string) string {
	var b strings.Builder
	b.WriteString("# Walkthrough\n")
	for i, entry := range entries {
		file, key, _ := strings.Cut(entry, " > ")
		fmt.Fprintf(&b, "\n## %d. %s\n\n", i+1, file)
		if key != "" {
			b.WriteString("> key\n\n")
		}
		b.WriteString("why " + file + "\n")
	}
	return b.String()
}

const (
	walkthroughFile = ".review/walkthrough.md"
	draftsDir       = ".git/review-walkthrough/"
)

// fillDraft writes what the placeholders of a draft ask for.
func (r *repo) fillDraft(branch string) {
	r.Helper()
	path := draftsDir + branch + ".md"
	body := regexp.MustCompile(`(?s)<!-- heads-up.*?-->`).ReplaceAllString(r.read(path), "Read the payment state first.")
	body = regexp.MustCompile(`(?s)<!-- why.*?-->`).ReplaceAllString(body, "REVIEWER: this is the why.")
	n := 0
	r.write(path, regexp.MustCompile(`(?m)^## \?\. `).ReplaceAllStringFunc(body, func(string) string {
		n++
		return fmt.Sprintf("## %d. ", n)
	}))
}

// withoutBlock removes the instructions that a draft carries, as somebody who
// edits it by hand may do.
func (r *repo) withoutBlock(branch string) {
	r.Helper()
	path := draftsDir + branch + ".md"
	body := regexp.MustCompile(`(?s)<!-- git-review-range:.*?-->\n`).ReplaceAllString(r.read(path), "")
	r.lacks(body, "git-review-range")
	r.write(path, body)
}

func TestConfig(t *testing.T) {
	// There is no base configured.
	bare := project("origin", func(r *repo) {
		r.git("config", "--unset", "reviewworkflow.base")
		r.commit("base", "base.txt", "base\n")
		r.push()
	})
	setting := func(r *repo, key string) string {
		r.Helper()
		return r.tryGit("config", "--get", "reviewworkflow."+key).out()
	}

	for _, c := range []struct{ name, base, remote, args, prints string }{
		{"config with no arguments and nothing set reports only remote, at the default", "", "", "", "remote  origin"},
		{"config with no arguments reports base and remote when both are set", "develop", "upstream", "", "base    develop\nremote  upstream"},
		{"config base with nothing set prints nothing and exits 0", "", "", "base", ""},
		{"config base prints the effective value", "develop", "", "base", "develop"},
		{"config remote with nothing set prints the default, not empty", "", "", "remote", "origin"},
		{"config remote prints the configured value, overriding the default", "", "upstream", "remote", "upstream"},
	} {
		bare.run(t, c.name, func(r *repo) {
			if c.base != "" {
				r.git("config", "reviewworkflow.base", c.base)
			}
			if c.remote != "" {
				r.git("config", "reviewworkflow.remote", c.remote)
			}
			before := r.snapshot()
			r.review(append([]string{"config"}, strings.Fields(c.args)...)...).prints(c.prints)
			r.unchanged(before)
		})
	}
	bare.run(t, "config with no arguments never lists candidate branches", func(r *repo) {
		r.branch("feature/x", "develop")
		r.review("config").prints("remote  origin")
	})
	for _, c := range []struct{ name, args, key, want string }{
		{"config base <value> sets it, verified by reading git config directly", "base develop", "base", "develop"},
		{"config remote <value> sets it, verified by reading git config directly", "remote upstream", "remote", "upstream"},
		{"config base -- -foo sets the base to a branch literally named -foo", "base -- -foo", "base", "-foo"},
	} {
		bare.run(t, c.name, func(r *repo) {
			r.review(append([]string{"config"}, strings.Fields(c.args)...)...).ok()
			r.equal(setting(r, c.key), c.want)
		})
	}
	bare.run(t, "config --unset base removes it", func(r *repo) {
		r.git("config", "reviewworkflow.base", "develop")
		r.review("config", "--unset", "base").ok()
		r.tryGit("config", "--get", "reviewworkflow.base").exits(1)
	})
	bare.run(t, "config --unset remote removes the override, falling back to the default", func(r *repo) {
		r.git("config", "reviewworkflow.remote", "upstream")
		r.review("config", "--unset", "remote").ok()
		r.tryGit("config", "--get", "reviewworkflow.remote").exits(1)
		r.review("config", "remote").prints("origin")
	})
	for name, args := range map[string]string{
		"config with an unknown key on write exits 1, names the key, and writes nothing": "bese main",
		"config with an unknown key on read exits 1 and names the key":                   "bese",
		"config --unset with an unknown key exits 1 and writes nothing":                  "--unset bese",
	} {
		bare.run(t, name, func(r *repo) {
			r.git("config", "reviewworkflow.base", "develop")
			before := r.snapshot()
			r.review(append([]string{"config"}, strings.Fields(args)...)...).refuses("unknown key bese")
			r.unchanged(before)
		})
	}
	bare.run(t, "config outside a git repository exits 1 with the same diagnostic as other verbs", func(r *repo) {
		r.at(r.tmp + "/home").review("config").refuses("not a git repository")
	})
	bare.run(t, "config keeps working the same with a review active (does not depend on HEAD)", func(r *repo) {
		r.git("config", "reviewworkflow.base", "develop")
		r.branch("feature/x", "develop")
		r.commit("c1", "a.txt", "a\n")
		r.push()
		r.git("switch", "--quiet", "develop")
		r.review("start", "feature/x").ok()
		r.review("config", "base").prints("develop")
		r.review("config", "remote", "upstream").ok()
		r.equal(setting(r, "remote"), "upstream")
	})

	// ---- --porcelain ----

	porcelain := func(r *repo, args ...string) *result {
		r.Helper()
		return r.review(append([]string{"config", "--porcelain"}, args...)...).ok()
	}
	// has checks for one whole record.
	has := func(res *result, records ...string) {
		res.r.Helper()
		for _, record := range records {
			if !slices.Contains(strings.Split(res.stdout, "\n"), record) {
				res.report("expected the record " + record)
			}
		}
	}
	bare.run(t, "porcelain on a freshly cloned, unconfigured repo emits only remote, no base", func(r *repo) {
		r.equal(porcelain(r).rows("config"), "config\tremote\torigin")
	})
	bare.run(t, "porcelain with base configured emits both config lines", func(r *repo) {
		r.git("config", "reviewworkflow.base", "develop")
		r.equal(porcelain(r).rows("config"), "config\tbase\tdevelop\nconfig\tremote\torigin")
	})
	bare.run(t, "porcelain emits a remote-candidate per remote, marking the effective one current", func(r *repo) {
		r.git("remote", "add", "upstream", r.tmp+"/origin.git")
		r.equal(porcelain(r).rows("remote-candidate"), "remote-candidate\torigin\t1\nremote-candidate\tupstream\t0")
	})
	bare.run(t, "porcelain marks remote-candidate current for a configured non-origin remote", func(r *repo) {
		r.git("remote", "add", "upstream", r.tmp+"/origin.git")
		r.git("config", "reviewworkflow.remote", "upstream")
		res := porcelain(r)
		has(res, "config\tremote\tupstream")
		r.equal(res.rows("remote-candidate"), "remote-candidate\torigin\t0\nremote-candidate\tupstream\t1")
	})
	bare.run(t, "porcelain emits a candidate per branch in both namespaces, marking origin and current correctly", func(r *repo) {
		r.branch("feature/checkout", "develop")
		r.commit("c1", "a.txt", "a\n")
		r.push()
		r.git("switch", "--quiet", "develop")
		has(porcelain(r), "candidate\tdevelop\tlocal\t1", "candidate\tdevelop\tremote\t0",
			"candidate\tfeature/checkout\tlocal\t0", "candidate\tfeature/checkout\tremote\t0")
	})
	bare.run(t, "porcelain excludes review, review-saved, review-fixes and <remote>/HEAD from candidates", func(r *repo) {
		for _, kind := range []string{"review", "review-saved", "review-fixes"} {
			r.git("branch", kind+"/ghost", "develop")
		}
		r.git("push", "--quiet", "origin", "develop:refs/heads/review/ghost")
		r.git("fetch", "--quiet", "origin")
		r.git("remote", "set-head", "origin", "develop")
		r.equal(porcelain(r).rows("candidate"), "candidate\tdevelop\tlocal\t1\ncandidate\tdevelop\tremote\t0")
	})
	bare.run(t, "porcelain marks current=1 only on the local branch HEAD is on, and none with HEAD detached", func(r *repo) {
		has(porcelain(r), "candidate\tdevelop\tlocal\t1")
		r.git("switch", "--quiet", "--detach", "develop")
		r.equal(porcelain(r).rows("candidate", 2, 3, 4), "develop\tlocal\t0\ndevelop\tremote\t0")
	})
	bare.run(t, "porcelain -- <branch> treats a branch named like an option as the delta argument, not a flag", func(r *repo) {
		develop := r.git("rev-parse", "develop")
		r.git("config", "reviewworkflow.base", "develop")
		r.git("update-ref", "refs/heads/-weird", "develop")
		r.git("push", "--quiet", "origin", "develop:refs/heads/-weird")
		r.git("fetch", "--quiet", "origin")
		r.git("config", "reviewworkflow.-weird.reviewed", develop)
		has(porcelain(r, "--", "-weird"), "candidate\t-weird\tlocal\t0", "delta\t-weird\t"+develop+"\tremote")
	})
	bare.run(t, "a branch name with accents comes out byte for byte, unquoted, like a path", func(r *repo) {
		r.git("branch", "feature/añadir-café", "develop")
		has(porcelain(r), "candidate\tfeature/añadir-café\tlocal\t0")
	})
	bare.run(t, "porcelain candidate listing uses one for-each-ref path even with many extra branches", func(r *repo) {
		want := []string{"develop\tlocal\t1"}
		for i := range 30 {
			name := fmt.Sprintf("extra/more-%02d", i+1)
			r.git("branch", name, "develop")
			want = append(want, name+"\tlocal\t0")
		}
		calls := r.trace("")
		res := r.direct("config", "--porcelain").ok()
		r.equal(lines(res.rows("candidate", 2, 3, 4), "develop\tlocal", "extra/"), strings.Join(want, "\n"))
		if n := calls("for-each-ref "); n > 2 {
			r.Fatalf("%d calls to for-each-ref", n)
		}
	})

	// marked is a branch with two commits and the marker of a previous review.
	marked := func(name string, fn func(r *repo, remote, local string)) {
		bare.run(t, name, func(r *repo) {
			r.git("config", "reviewworkflow.base", "develop")
			r.branch("feature/both", "develop")
			r.commit("c1", "a.txt", "a\n")
			r.push()
			r.commit("c2", "b.txt", "b\n")
			r.git("switch", "--quiet", "develop")
			fn(r, r.git("rev-parse", "origin/feature/both"), r.git("rev-parse", "feature/both"))
		})
	}
	const remoteKey, localKey = "reviewworkflow.feature/both.reviewed", "reviewworkflowlocal.feature/both.reviewed"
	marked("porcelain without a branch argument never emits delta", func(r *repo, remote, _ string) {
		r.git("config", remoteKey, remote)
		r.equal(porcelain(r).count("delta"), 0)
	})
	marked("porcelain <branch> emits delta only when a previous review tip is recorded", func(r *repo, remote, _ string) {
		r.git("config", remoteKey, remote)
		r.equal(porcelain(r, "feature/both").rows("delta"), "delta\tfeature/both\t"+remote+"\tremote")
	})
	marked("porcelain <branch> emits no delta when that branch was never reviewed", func(r *repo, _, _ string) {
		r.equal(porcelain(r, "feature/both").count("delta"), 0)
	})
	marked("porcelain <branch> also reads the local delta marker (reviewworkflowlocal.<branch>.reviewed)", func(r *repo, _, local string) {
		r.git("config", localKey, local)
		r.equal(porcelain(r, "--local", "--", "feature/both").rows("delta"), "delta\tfeature/both\t"+local+"\tlocal")
	})
	marked("porcelain <branch> emits remote and local delta rows separately when both markers exist", func(r *repo, remote, local string) {
		r.git("config", remoteKey, remote)
		r.git("config", localKey, local)
		r.equal(porcelain(r, "feature/both").rows("delta"), "delta\tfeature/both\t"+remote+"\tremote\ndelta\tfeature/both\t"+local+"\tlocal")
	})
	marked("porcelain default remote probe hard-fails when origin tracking ref is missing", func(r *repo, _, _ string) {
		r.git("update-ref", "-d", "refs/remotes/origin/feature/both")
		before := r.snapshot()
		res := r.review("config", "--porcelain", "--", "feature/both").exits(1).says("origin/feature/both not found")
		r.equal(res.count("offer"), 0)
		r.unchanged(before)
	})
}

func TestConfigOffers(t *testing.T) {
	offered := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "b.txt", "b1\n")
		r.push()
		r.branch("feature/plain", "develop")
		r.commit("plain", "a.txt", "a1\na2\n")
		r.push()
		r.branch("feature/walk", "develop")
		r.commit("walk-files", "a.txt", "a1\na2\n", "b.txt", "b1\nb2\n")
		r.commit("walkthrough", walkthroughFile, order("a.txt", "b.txt"))
		r.push()
		r.branch("feature/keys", "develop")
		r.commit("keys-files", "a.txt", "a1\na2\n", "b.txt", "b1\nb2\n", "src/c.txt", "c\n")
		r.commit("walkthrough-keys", walkthroughFile, order("src/c.txt > key", "a.txt > key", "b.txt"))
		r.push()
	})
	const (
		noOrder = "draft\tavailable\nstep\tavailable\nwhole\tavailable"
		walk    = "walk\trecommended\nstep\tavailable\nwhole\tavailable"
		keys    = "walk\trecommended\nkeys\tavailable\nstep\tavailable\nwhole\tavailable"
	)
	offers := func(r *repo, args ...string) string {
		r.Helper()
		return r.review(append([]string{"config", "--porcelain"}, args...)...).ok().rows("offer", 2, 3)
	}
	refused := func(r *repo, message string, args ...string) {
		r.Helper()
		before := r.snapshot()
		r.equal(r.review(append([]string{"config", "--porcelain"}, args...)...).exits(1).says(message).count("offer"), 0)
		r.unchanged(before)
	}

	for name, c := range map[string][2]string{
		"offers without walkthrough: draft, step and whole available only": {"feature/plain", noOrder},
		"offers with walkthrough no keys: walk recommended, no keys":       {"feature/walk", walk},
		"offers with keys: walk recommended plus keys available":           {"feature/keys", keys},
	} {
		offered.run(t, name, func(r *repo) { r.equal(offers(r, "--", c[0]), c[1]) })
	}
	offered.run(t, "offers --local uses local tip", func(r *repo) {
		r.git("branch", "-f", "feature/walk", "origin/feature/plain")
		r.equal(offers(r, "--local", "--", "feature/walk"), noOrder)
		r.equal(offers(r, "--", "feature/walk"), walk)
	})
	offered.run(t, "offers without fetch: remote URL is unreachable but tracking ref exists", func(r *repo) {
		r.git("remote", "set-url", "origin", r.tmp+"/does-not-exist.git")
		r.equal(offers(r, "--", "feature/keys"), keys)
	})
	offered.run(t, "offers --delta without marker fails", func(r *repo) {
		refused(r, "no previous review of feature/plain recorded for this origin", "--delta", "--", "feature/plain")
	})
	offered.run(t, "offers --local and --offline are mutually exclusive", func(r *repo) {
		refused(r, "--local and --offline are mutually exclusive", "--local", "--offline", "--", "feature/plain")
	})
	offered.run(t, "offers --local missing branch fails hard", func(r *repo) {
		refused(r, "no-such-branch not found", "--local", "--", "no-such-branch")
	})
	offered.run(t, "offers default remote hard-fails when tracking ref is absent (local-only branch)", func(r *repo) {
		r.branch("feature/local-only", "develop")
		r.commit("local-only", "loc.txt", "loc\n")
		refused(r, "origin/feature/local-only not found", "--", "feature/local-only")
	})
	offered.run(t, "offers --delta with marker and no intersecting walk degrades to step+whole", func(r *repo) {
		r.branch("feature/stale", "feature/keys")
		r.commit("only", "only.txt", "x\n")
		marker := r.git("rev-parse", "HEAD")
		r.commit("wt-stale", walkthroughFile, order("missing.txt > key"))
		r.push()
		r.git("config", "reviewworkflow.feature/stale.reviewed", marker)
		r.equal(offers(r, "--delta", "--", "feature/stale"), noOrder)
	})
	offered.run(t, "config --porcelain does not create review lower bound commits when fold would apply", func(r *repo) {
		r.needsFold()
		r.branch("feature/merged", "develop")
		r.commit("c1", "feature.txt", "f1\n")
		r.push()
		merge := func(file, body string) {
			r.Helper()
			r.advance("develop", file, file, "DEV\n")
			r.git("switch", "--quiet", "feature/merged")
			r.git("merge", "--quiet", "--no-edit", "develop")
			r.commit("after "+file, "feature.txt", body)
			r.push()
		}
		merge("dev-only.txt", "f1\nf2\n")
		r.git("config", "reviewworkflow.feature/merged.reviewed", r.git("rev-parse", "HEAD"))
		merge("dev-only2.txt", "f1\nf2\nf4\n")
		r.git("switch", "--quiet", "develop")
		before := r.snapshot()
		for range 3 {
			r.equal(offers(r, "--delta", "--", "feature/merged"), noOrder)
		}
		r.unchanged(before)
		// A start in the same place does create one, so the range needed it.
		r.review("start", "feature/merged", "--delta").ok()
		var bounds int
		for object := range strings.Lines(r.git("cat-file", "--batch-all-objects", "--batch-check=%(objecttype) %(objectname)")) {
			if id, isCommit := strings.CutPrefix(strings.TrimSpace(object), "commit "); isCommit && r.git("log", "-1", "--format=%s", id) == "review lower bound" {
				bounds++
			}
		}
		if bounds == 0 {
			r.Fatal("expected a lower bound commit")
		}
	})

	// ---- with a draft of the reviewer ----

	drafted := func(name string, fn func(*repo)) {
		offered.run(t, name, func(r *repo) { r.review("walkthrough", "draft", "feature/plain").ok(); fn(r) })
	}
	built := func(name string, fn func(*repo)) {
		drafted(name, func(r *repo) {
			r.fillDraft("feature/plain")
			r.review("walkthrough", "draft", "--build", "feature/plain").ok()
			fn(r)
		})
	}
	drafted("a half-written draft is offered as draft-resume, never as an update", func(r *repo) {
		r.equal(offers(r, "--", "feature/plain"), "draft-resume\tavailable\nstep\tavailable\nwhole\tavailable")
	})
	drafted("a draft that only lacks its heads-up is still offered as draft-resume", func(r *repo) {
		path := draftsDir + "feature/plain.md"
		placeholder := regexp.MustCompile(`(?s)<!-- heads-up.*?-->`).FindString(r.read(path))
		r.fillDraft("feature/plain")
		r.write(path, strings.Replace(r.read(path), "Read the payment state first.", placeholder, 1))
		r.equal(offers(r, "--", "feature/plain"), "walk\trecommended\ndraft-resume\tavailable\nstep\tavailable\nwhole\tavailable")
	})
	built("a complete draft on an unmoved range offers neither: walk already reads it", func(r *repo) {
		r.equal(offers(r, "--", "feature/plain"), walk)
	})
	built("a draft whose branch moved is offered as draft-update, alongside walk", func(r *repo) {
		r.advance("feature/plain", "one more file", "c.txt", "new\n")
		r.equal(offers(r, "--", "feature/plain"), "walk\tavailable\ndraft-update\tavailable\nstep\tavailable\nwhole\tavailable")
		r.review("walkthrough", "draft", "feature/plain").ok().says("1 kept, 1 added, 0 dropped")
		// Updated but with an entry to fill in.
		r.equal(offers(r, "--", "feature/plain"), "walk\tavailable\ndraft-resume\tavailable\nstep\tavailable\nwhole\tavailable")
	})
	drafted("a draft with no instruction block never claims to be out of range", func(r *repo) {
		r.fillDraft("feature/plain")
		r.withoutBlock("feature/plain")
		r.advance("feature/plain", "one more file", "c.txt", "new\n")
		r.lacks(offers(r, "--", "feature/plain"), "draft-update")
	})
}

func TestConfigDrafts(t *testing.T) {
	// The `draft` records: branch, path, filled, total, source and range.
	drafts := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n")
		r.push()
		r.branch("feature/checkout", "develop")
		r.commit("checkout", "a.txt", "a1\na2\n", "src/c.txt", "hello\n")
		previous := r.git("rev-parse", "HEAD")
		r.commit("more", "a.txt", "a1\na2\na3\n")
		r.push()
		r.branch("telemetry", "develop")
		r.commit("telemetry", "t.txt", "t\n")
		r.push()
		r.git("config", "reviewworkflow.feature/checkout.reviewed", previous)
		r.git("config", "reviewworkflowlocal.feature/checkout.reviewed", previous)
	})
	const checkout = draftsDir + "feature/checkout.md"
	records := func(r *repo, args ...string) string {
		r.Helper()
		return r.review(append([]string{"config", "--porcelain"}, args...)...).ok().rows("draft")
	}
	path := func(r *repo, branch string) string {
		return r.git("rev-parse", "--absolute-git-dir") + "/review-walkthrough/" + branch + ".md"
	}
	drafted := func(name string, fn func(*repo)) {
		drafts.run(t, name, func(r *repo) { r.review("walkthrough", "draft", "feature/checkout").ok(); fn(r) })
	}
	started := func(name string, fn func(*repo)) {
		drafted(name, func(r *repo) {
			r.write(checkout, order("a.txt", "src/c.txt"))
			r.review("walkthrough", "draft", "--build", "feature/checkout").ok()
			r.review("start", "feature/checkout").ok()
			fn(r)
		})
	}

	drafts.run(t, "with no drafts the output is exactly what it was, and the command returns", func(r *repo) {
		before := r.review("config", "--porcelain").clean().stdout
		r.equal(records(r)+records(r, "feature/checkout"), "")
		r.equal(r.review("config", "--porcelain").clean().stdout, before)
	})
	drafted("a freshly generated draft is reported with an absolute path and zero of N", func(r *repo) {
		r.equal(records(r), "draft\tfeature/checkout\t"+path(r, "feature/checkout")+"\t0\t3\tremote\tfull\tfresh")
		r.present(path(r, "feature/checkout"))
	})
	drafted("the same records come out with and without a branch argument", func(r *repo) {
		want := records(r)
		r.equal(records(r, "feature/checkout"), want)
		r.equal(records(r, "telemetry"), want)
	})
	drafted("a draft of zero bytes is still reported, as zero of zero", func(r *repo) {
		r.write(checkout, "")
		r.equal(records(r), "draft\tfeature/checkout\t"+path(r, "feature/checkout")+"\t0\t0\tunknown\tunknown\tfresh")
	})
	drafted("two drafts are two records, in a stable order, neither hiding the other", func(r *repo) {
		r.review("walkthrough", "draft", "telemetry").ok()
		want := "draft\tfeature/checkout\t" + path(r, "feature/checkout") + "\t0\t3\tremote\tfull\tfresh\n" +
			"draft\ttelemetry\t" + path(r, "telemetry") + "\t0\t2\tremote\tfull\tfresh"
		r.equal(records(r), want)
		r.equal(records(r), want)
	})
	drafts.run(t, "source and range come back out of the instruction block, in all five origins", func(r *repo) {
		for flags, want := range sorted(map[string]string{
			"": "remote\tfull", "--local": "local\tfull", "--offline": "offline\tfull", "--delta": "remote\tdelta", "--local --delta": "local\tdelta",
		}) {
			r.remove(draftsDir)
			r.review(strings.Fields("walkthrough draft " + flags + " feature/checkout")...).ok()
			r.equal(r.review("config", "--porcelain").ok().rows("draft", 6, 7), want)
		}
	})
	drafted("a draft whose block was deleted by hand reports unknown, and nothing else changes", func(r *repo) {
		want := strings.Replace(records(r), "\tremote\tfull", "\tunknown\tunknown", 1)
		r.withoutBlock("feature/checkout")
		r.equal(records(r), want)
	})
	drafted("a why that looks like the instruction block is still a why", func(r *repo) {
		other := r.git("rev-parse", "develop")
		r.write(checkout, strings.NewReplacer("## ?. a.txt\n<!-- why: -->\n",
			"## 1. a.txt\ntip "+other+"\ncompare-from main\ncompare-to topic\nGenerated with: git review walkthrough draft --local --delta feature/checkout\n",
		).Replace(r.read(checkout)))
		r.equal(records(r), "draft\tfeature/checkout\t"+path(r, "feature/checkout")+"\t1\t3\tremote\tfull\tfresh")
		res := r.review("config", "--porcelain", "--", "feature/checkout").ok()
		r.lacks(res.rows("offer", 2), "draft-update")
		r.equal(res.rows("draft-title"), "")
	})
	started("a paused review takes its draft out of the report and continue brings it back", func(r *repo) {
		want := records(r)
		r.contains(want, "draft\tfeature/checkout\t")
		r.review("save").ok()
		r.equal(records(r), "")
		r.absent(checkout)
		r.review("continue", "feature/checkout").ok()
		r.equal(records(r), want)
	})
	started("the draft of an active review is reported like any other", func(r *repo) {
		r.equal(r.review("config", "--porcelain").ok().rows("draft", 2, 4, 5), "feature/checkout\t2\t2")
	})
}

func TestStartConfig(t *testing.T) {
	// A start fetches by itself. It must see the configuration that Git would: here
	// the refspecs come from conditional includes, given in each of the places where
	// Git accepts one, and another clone that runs `git fetch` is the oracle.
	type clients struct {
		*repo
		oracle           *repo
		base, first, tip string
		fragment, when   string
	}
	remote := project("origin", func(r *repo) {
		r.commit("base", "base.txt", "base\n")
		r.push()
		r.branch("topic", "develop")
		r.commit("one", "one.txt", "one\n")
		r.git("branch", "checkpoint")
		r.commit("two", "two.txt", "two\n")
		r.git("push", "--quiet", "origin", "topic", "checkpoint")
	})
	test := func(name string, fn func(*clients)) {
		remote.run(t, name, func(r *repo) {
			c := &clients{repo: r.at(r.tmp + "/clients/reader"), oracle: r.at(r.tmp + "/clients/oracle"), fragment: r.tmp + "/fetch.config",
				base: r.git("rev-parse", "develop"), first: r.git("rev-parse", "checkpoint"), tip: r.git("rev-parse", "topic")}
			for _, client := range []*repo{c.repo, c.oracle} {
				r.git("clone", "--quiet", r.tmp+"/origin.git", client.dir)
				client.git("config", "reviewworkflow.base", "develop")
				client.git("config", "remote.origin.fetch", "+refs/heads/develop:refs/remotes/origin/develop")
			}
			r.git("push", "--quiet", "--force", "origin", c.base+":refs/heads/checkpoint")
			for _, branch := range []string{"topic", "checkpoint"} {
				r.git("config", "--file", c.fragment, "--add", "remote.origin.fetch", "+refs/heads/"+branch+":refs/remotes/origin/"+branch)
			}
			gitdir := c.git("rev-parse", "--absolute-git-dir")
			c.when = "includeIf.gitdir:" + strings.TrimSuffix(gitdir, "/reader/.git") + "/**.path"
			fn(c)
		})
	}
	// each runs a check after a start from the cutoff, in the four ways to give it.
	each := func(c *clients, options []string, selector map[string]string, check func()) {
		c.Helper()
		start := func(args ...string) *result {
			c.Helper()
			return c.exec("", "git", append(append(slices.Clone(options), "review", "start"), args...)...).ok()
		}
		for _, option := range []string{"--from", "--base"} {
			for _, prepared := range []bool{false, true} {
				args, token := []string{option, selector[option], "--no-walk", "--", "topic"}, ""
				if prepared {
					token = start("--prepare", option, selector[option], "--", "topic").rows("start-prepared", 2)
					args = append([]string{"--prepared=" + token}, args...)
				}
				start(args...)
				check()
				c.exec("", "git", append(slices.Clone(options), "review", "abort")...).ok()
				if prepared {
					c.review("start", "--release", "--", token).ok()
				}
			}
		}
	}
	matches := func(c *clients, options ...string) {
		c.Helper()
		c.oracle.git(append(slices.Clone(options), "fetch", "--quiet", "origin")...)
		c.equal(c.oracle.git("rev-parse", "origin/checkpoint"), c.base)
		want := c.oracle.git("diff", "--name-only", "origin/checkpoint", "origin/topic")
		c.equal(want, "one.txt\ntwo.txt")
		// The refs of the reader stay as its clone left them.
		refs := func() string {
			return c.git("for-each-ref", "--format=%(refname) %(objectname)", "refs/remotes/") + "\n" +
				c.git("reflog", "show", "--format=%H %gs", "refs/remotes/origin/checkpoint")
		}
		before := refs()
		c.write(".git/FETCH_HEAD", "preserve FETCH_HEAD\n")
		each(c, options, map[string]string{"--from": "origin/checkpoint", "--base": "checkpoint"}, func() {
			c.Helper()
			c.equal(c.git("rev-parse", "HEAD"), c.base)
			c.equal(c.meta("topic", "reviewtip"), c.tip)
			c.equal(c.staged(), want)
			c.equal(refs(), before)
			c.file(".git/FETCH_HEAD", "preserve FETCH_HEAD\n")
		})
	}

	test("start keeps command gitdir includes for direct and prepared ranges", func(c *clients) {
		matches(c, "-c", c.when+"="+c.fragment)
	})
	test("start accepts an interleaved global conditional identity", func(c *clients) {
		identity := c.tmp + "/identity.config"
		c.git("config", "--file", identity, "user.email", "work@example.com")
		c.git("config", "--global", c.when, identity)
		c.git("config", "--global", "fetch.prune", "false")
		c.equal(c.git("config", "user.email"), "work@example.com")
		matches(c, "-c", "include.path="+c.fragment)
	})
	test("start replays trailing global conditional fetch options", func(c *clients) {
		c.git("config", "--global", c.when, c.fragment)
		matches(c)
	})
	test("start honors global conditional refspecs before other global settings", func(c *clients) {
		c.git("config", "--global", c.when, c.fragment)
		c.git("config", "--global", "--add", "remote.origin.fetch", "+refs/heads/develop:refs/remotes/origin/develop")
		c.git("config", "--global", "color.ui", "auto")
		matches(c)
	})
	test("start keeps home files available during the isolated fetch", func(c *clients) {
		c.git("config", "--global", c.when, c.fragment)
		xdg := c.tmp + "/xdg"
		c.setenv("XDG_CONFIG_HOME", xdg)
		c.oracle.setenv("XDG_CONFIG_HOME", xdg)
		c.write(c.getenv("HOME")+"/.review-input", "home input\n")
		c.write(xdg+"/git/review-input", "XDG input\n")
		pack := c.tmp + "/check-upload-pack"
		c.script(pack, `#!/bin/sh
set -eu
[ "$(cat "$HOME/.review-input")" = 'home input' ]
[ "$(cat "$XDG_CONFIG_HOME/git/review-input")" = 'XDG input' ]
exec git upload-pack "$@"
`)
		c.git("config", "remote.origin.uploadpack", `"`+pack+`"`)
		matches(c)
	})
	test("start keeps nested conditional includes supplied at command scope", func(c *clients) {
		outer := c.tmp + "/outer.config"
		c.git("config", "--file", outer, c.when, "fetch.config")
		matches(c, "-c", "include.path="+outer)
	})
	test("start keeps conditional includes supplied through config count", func(c *clients) {
		for _, client := range []*repo{c.repo, c.oracle} {
			client.setenv("GIT_CONFIG_COUNT", "1")
			client.setenv("GIT_CONFIG_KEY_0", c.when)
			client.setenv("GIT_CONFIG_VALUE_0", c.fragment)
		}
		if c.tryGit("config", "--get", c.when).status != 0 {
			c.Skip("this Git has no GIT_CONFIG_COUNT")
		}
		matches(c)
	})
	test("command conditional ancestry options choose the same revisions as Git", func(c *clients) {
		c.git("config", "--file", c.fragment, "core.useReplaceRefs", "false")
		options := []string{"-c", c.when + "=" + c.fragment}
		for _, client := range []*repo{c.repo, c.oracle} {
			client.git("replace", c.tip, client.git("commit-tree", c.tip+"^{tree}", "-p", c.base, "-m", "replacement"))
			client.equal(client.git("rev-parse", "origin/topic^"), c.base)
		}
		if c.oracle.git("-c", "core.useReplaceRefs=false", "rev-parse", "origin/topic^") != c.first {
			c.Skip("this Git has no core.useReplaceRefs")
		}
		c.oracle.git(append(slices.Clone(options), "fetch", "--quiet", "origin")...)
		cutoff := c.oracle.git(append(slices.Clone(options), "rev-parse", "origin/topic^")...)
		c.equal(cutoff, c.first)
		each(c, options, map[string]string{"--from": "origin/topic^", "--base": "origin/topic^"}, func() {
			c.Helper()
			c.equal(c.git("rev-parse", "HEAD"), cutoff)
			c.equal(c.staged(), "two.txt")
		})
	})
}

func TestUI(t *testing.T) {
	// `git review ui` runs the terminal UI, which is another program.
	const missing = "error: the git review terminal UI (git-review-ui) is not installed."
	ui := func(name string, fn func(r *repo, stub func(path, code string) string)) {
		scratch.run(t, "review ui "+name, func(r *repo) {
			// Whoever runs this may have one, or brew, which changes the hint.
			var clean []string
			for dir := range strings.SplitSeq(r.getenv("PATH"), listSeparator) {
				if dir != "" && !r.has(dir+"/git-review-ui") && !r.has(dir+"/git-review-ui.exe") && !r.has(dir+"/brew") {
					clean = append(clean, dir)
				}
			}
			r.setenv("PATH", strings.Join(clean, listSeparator))
			r.setenv("GIT_REVIEW_UI", "")
			r.setenv("GIT_REVIEW_WITH_UI", "")
			// cli/ui_test.go has the way to install it on each system.
			r.log.own = map[string]string{`(?m)^install it .*`: "(how to install it)"}
			// A stub writes its arguments next to itself.
			fn(r, func(path, code string) string {
				r.Helper()
				path = r.tmp + "/" + path
				r.script(path, "#!/bin/sh\nprintf '%s\\n' \"$@\" >\"$0.ran\"\nexit "+code+"\n")
				return path
			})
		})
	}
	onPath := func(r *repo, program string) {
		r.setenv("PATH", r.getenv("PATH")+listSeparator+filepath.FromSlash(filepath.Dir(program)))
	}

	ui("refuses when the tui is absent and never invokes anything", func(r *repo, stub func(string, string) string) {
		program := stub("offpath/git-review-ui", "0")
		r.review("ui").refuses(missing).omits("npm")
		r.absent(program + ".ran")
	})
	ui("still refuses when GIT_REVIEW_WITH_UI is set without GIT_REVIEW_UI", func(r *repo, _ func(string, string) string) {
		r.setenv("GIT_REVIEW_WITH_UI", "1")
		r.review("ui").refuses(missing).omits("exec")
	})
	ui("prefers GIT_REVIEW_UI over a git-review-ui found on PATH", func(r *repo, stub func(string, string) string) {
		other, direct := stub("pathbin/git-review-ui", "13"), stub("direct/fake-ui", "42")
		onPath(r, other)
		r.setenv("GIT_REVIEW_UI", direct)
		r.review("ui").exits(42)
		r.present(direct + ".ran")
		r.absent(other + ".ran")
	})
	ui("execs a git-review-ui on PATH and its exit code reaches the caller", func(r *repo, stub func(string, string) string) {
		program := stub("pathbin/git-review-ui", "7")
		onPath(r, program)
		r.review("ui", "foo", "bar").exits(7)
		r.file(program+".ran", "foo\nbar\n")
	})
	ui("-h prints usage and exits 0 without resolving the tui", func(r *repo, stub func(string, string) string) {
		other, direct := stub("decoy/git-review-ui", "99"), stub("decoy/direct-ui", "98")
		onPath(r, other)
		r.setenv("GIT_REVIEW_UI", direct)
		r.review("ui", "-h").clean().says("usage: git review ui")
		r.absent(other + ".ran")
		r.absent(direct + ".ran")
	})
	ui("hint on Linux without brew points at web-install.sh with its flag", func(r *repo, _ func(string, string) string) {
		if _, err := os.Stat("/proc/version"); err != nil {
			r.Skip("the other platforms are in cli/ui_test.go")
		}
		r.review("ui").refuses(missing, "curl -fsSL https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.sh | GIT_REVIEW_WITH_UI=1 sh").
			omits("brew install", "npm")
	})
}
