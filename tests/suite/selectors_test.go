package suite

import (
	"slices"
	"strings"
	"testing"
)

// What a selector of a base or of a lower bound means: the same as after a normal
// fetch, which these commands do apart from the repository.

// selecting is a test about ranges of feature/two.
type selecting struct {
	*repo
	origin *repo
	// tip is the last commit of the PR and first the one before; base is develop.
	tip, first, base string
}

func selection(t *testing.T, name string, fn func(*selecting)) {
	t.Helper()
	published.run(t, name, func(r *repo) {
		// Its own fetch leaves something in FETCH_HEAD to compare with.
		r.git("fetch", "--quiet", "origin", "develop")
		fn(&selecting{r, r.at(r.tmp + "/origin.git"), r.id("feature/two"), r.id("feature/two^"), r.id("develop")})
	})
}

// in is the same test about another checkout or environment.
func (s *selecting) in(r *repo) *selecting {
	other := *s
	other.repo = r
	return &other
}

// clone is one more person with a copy of the remote.
func (s *selecting) clone(name string) *selecting {
	s.Helper()
	return s.in(s.cloned(name, ""))
}

func (r *repo) cloned(path, format string) *repo {
	r.Helper()
	apart := r.at(r.dir)
	if format != "" {
		apart.setenv("GIT_DEFAULT_REF_FORMAT", format)
	}
	apart.git("clone", "--quiet", "--branch", "develop", r.tmp+"/origin.git", r.tmp+"/"+path)
	clone := r.at(r.tmp + "/" + path)
	clone.git("fetch", "--quiet", "origin", "develop")
	return clone
}

// remoteRef moves one of the remote without anybody here noticing.
func (s *selecting) remoteRef(ref, commit string) {
	s.Helper()
	s.origin.git("update-ref", ref, commit)
}

func (r *repo) refspec(spec string) {
	r.Helper()
	r.git("config", "--add", "remote.origin.fetch", spec)
}

// fetched is what the fetches of the person left, which is theirs.
func (r *repo) fetched() string {
	r.Helper()
	return r.refs("refs/remotes", "refs/tags") + "\n" + readIfAny(r.path(r.git("rev-parse", "--git-path", "FETCH_HEAD")))
}

// traces is everything that a review which was discarded could have left.
func (r *repo) traces() string {
	r.Helper()
	return strings.Join([]string{r.tryGit("symbolic-ref", "HEAD").out(), r.refs(), r.fetched(),
		r.git("config", "--local", "--list"), r.git("status", "--porcelain"), r.git("ls-files", "--stage")}, "\n")
}

// prepare pins a range and returns its token.
func (r *repo) prepare(args ...string) string {
	r.Helper()
	token := r.review(append([]string{"start", "--prepare"}, args...)...).ok().rows("start-prepared", 2)
	if token == "" || strings.Contains(token, "\n") {
		r.Fatalf("not one token: %q", token)
	}
	return token
}

func (r *repo) release(token string) { r.Helper(); r.review("start", "--release", "--", token).ok() }

// opened starts the review, checks which range it covers and discards it. With a
// token, from what was prepared.
func (s *selecting) opened(token, source, lower, files string, selection ...string) *result {
	s.Helper()
	args := []string{"start", "--no-walk"}
	if token != "" {
		args = append(args, "--prepared="+token)
	}
	before, theirs := s.traces(), s.fetched()
	res := s.review(append(append(args, selection...), "--", source)...).ok()
	s.on("review/" + source)
	s.equal(s.meta(source, "reviewtip"), s.tip)
	bound := "reviewbasecommit"
	if len(selection) > 0 && strings.HasPrefix(selection[0], "--from") {
		bound = "reviewrangefrom"
	}
	s.equal(s.meta(source, bound), lower)
	s.equal(s.id("HEAD"), lower)
	s.equal(s.staged(), files)
	s.equal(s.fetched(), theirs)
	s.review("abort").ok()
	s.equal(s.traces(), before)
	return res
}

// opens does it both ways.
func (s *selecting) opens(source, lower, files string, selection ...string) []*result {
	s.Helper()
	before := s.traces()
	direct := s.opened("", source, lower, files, selection...)
	theirs := s.fetched()
	token := s.prepare(append(slices.Clone(selection), "--", source)...)
	s.equal(s.fetched(), theirs)
	prepared := s.opened(token, source, lower, files, selection...)
	s.release(token)
	s.equal(s.traces(), before)
	return []*result{direct, prepared}
}

// like opens the range that Git resolves in oracle, a copy that did fetch.
func (s *selecting) like(oracle *repo, option, selector string) {
	s.Helper()
	lower, files := s.gitRange(oracle, option, selector)
	s.opens("feature/two", lower, files, option, selector)
}

func (s *selecting) gitRange(oracle *repo, option, selector string) (lower, files string) {
	s.Helper()
	lower = oracle.id(selector)
	if option == "--base" {
		s.equal(oracle.git("merge-base", lower, s.tip), lower)
	}
	files = oracle.git("diff", "--name-only", lower, s.tip)
	s.equal(files != "", true)
	return lower, files
}

// compared prepares a comparison and checks its two ends.
func (r *repo) compared(from, to, left, right string) {
	r.Helper()
	token := r.review("compare", "--prepare", "--porcelain", "--", from, to).ok().rows("comparison-prepared", 2)
	pair := "refs/worktree/review-compare/pending/" + token
	r.equal(r.id(pair+"^1")+" "+r.id(pair+"^2"), left+" "+right)
	r.review("compare", "--release", "--", token).ok()
	r.noRef(pair)
}

func (r *repo) noReflog(ref string) { r.Helper(); r.tryGit("reflog", "exists", ref).exits(1) }

// refFormats runs a test with each way that Git has to store refs.
func refFormats(t *testing.T, name string, fn func(s *selecting, format string)) {
	t.Helper()
	for _, format := range []string{"files", "reftable"} {
		selection(t, name+": "+format, func(s *selecting) {
			if format == "reftable" && !strings.Contains(s.tryGit("init", "-h").all(), "--ref-format") {
				s.Skip("this Git has no reftable")
			}
			fn(s, format)
		})
	}
}

func TestSelectors(t *testing.T) {
	const two = "feature/two"
	run := func(name string, fn func(*selecting)) { selection(t, name, fn) }

	// ---- branches and tags that only the remote has ----

	run("prepared start resolves mapped remote source and base branches", func(s *selecting) {
		s.remoteRef("refs/heads/integration", s.first)
		s.git("config", "--replace-all", "remote.origin.fetch", "+refs/heads/feature/*:refs/remotes/origin/reviewable/*")
		s.refspec("+refs/heads/integration:refs/remotes/origin/develop")
		s.git("config", "reviewworkflow.base", "origin/develop")
		s.git("fetch", "--quiet", "origin")
		// Without the mapping, this would be the source.
		s.remoteRef("refs/heads/reviewable/two", s.base)
		s.opens("reviewable/two", s.first, "b.txt")
	})
	run("start fetches a newly published base tag without updating public refs", func(s *selecting) {
		reader := s.clone("reader")
		s.git("tag", "-a", "v-next", "-m", "next release", s.first)
		s.git("tag", "unrelated", "develop")
		s.git("push", "--quiet", "origin", "refs/tags/v-next", "refs/tags/unrelated")
		for _, selector := range []string{"v-next", "refs/tags/v-next", "refs/tags/v-next^{}", "tags/v-next^{}"} {
			reader.git("config", "reviewworkflow.base", selector)
			reader.opens(two, s.first, "b.txt")
		}
		reader.equal(reader.git("tag", "--list"), "")
	})
	run("start resolves a base object introduced by the same fetch", func(s *selecting) {
		reader := s.clone("reader")
		s.git("switch", "--quiet", two)
		s.commit("third", "c.txt", "third\n")
		base := s.id("HEAD")
		s.commit("fourth", "d.txt", "fourth\n")
		s.push()
		reader.tip = s.id("HEAD")
		reader.tryGit("cat-file", "-e", base+"^{commit}").exits(128)
		reader.opens(two, base, "d.txt", "--base", base[:10])
	})
	run("start follows a fresh remote HEAD for both range selectors", func(s *selecting) {
		s.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")
		s.remoteRef("refs/heads/develop", s.first)
		s.git("config", "--unset", "reviewworkflow.base")
		s.opens(two, s.first, "b.txt", "--base", "origin")
		s.opens(two, s.first, "b.txt", "--from", "origin")
		s.git("update-ref", "-d", "refs/remotes/origin/develop")
		s.opens(two, s.first, "b.txt", "--from", "origin")
	})
	run("start resolves and pins a new lower bound tag despite a local branch of the same name", func(s *selecting) {
		reader := s.clone("reader")
		s.git("tag", "-a", "checkpoint", "-m", "checkpoint", s.first)
		s.git("push", "--quiet", "origin", "refs/tags/checkpoint")
		reader.git("branch", "checkpoint", "develop")
		reader.opens(two, s.first, "b.txt", "--from", "checkpoint")
		reader.opens(two, s.first, "b.txt", "--from", "refs/tags/checkpoint")
		reader.equal(reader.git("tag", "--list"), "")
	})
	run("base branch names take precedence over abbreviated Git namespaces", func(s *selecting) {
		s.git("tag", "release", "develop")
		for _, name := range []string{"tags/release", "heads/stable", "remotes/stable", "origin/stable"} {
			s.remoteRef("refs/heads/"+name, s.first)
			s.git("fetch", "--quiet", "origin")
			s.git("config", "reviewworkflow.base", name)
			s.equal(strings.Contains(s.review("config", "--porcelain", "--", two).ok().rows("offer"), "offer\twhole\tavailable"), true)
			s.opens(two, s.first, "b.txt")
			token := s.prepare("--", two)
			s.review("walkthrough", "draft", "--force", "--start-prepared="+token, "--", two).ok()
			s.equal(s.pending(draftsDir+two+".md"), "b.txt")
			s.release(token)
		}
	})

	// ---- refspecs ----

	run("start compare and forget honor remote PR refspecs", func(s *selecting) {
		s.remoteRef("refs/pull/42/head", s.tip)
		s.refspec("+refs/pull/*/head:refs/remotes/origin/pr/*")
		s.git("update-ref", "refs/remotes/origin/pr/42", s.first)
		s.git("config", "reviewworkflow.pr/42.reviewed", s.first)
		s.review("forget", "--delta", "--stale").ok()
		s.equal(s.git("config", "reviewworkflow.pr/42.reviewed"), s.first)
		theirs := s.fetched()
		s.compared("refs/remotes/origin/pr/42", "fetch:origin:pr/42", s.first, s.tip)
		s.review("start", "--delta", "--no-walk", "--", "pr/42").ok()
		s.equal(s.meta("pr/42", "reviewtip"), s.tip)
		s.equal(s.id("HEAD"), s.first)
		s.equal(s.staged(), "b.txt")
		s.equal(s.fetched(), theirs)
	})
	run("an abbreviated source in a fetch refspec uses Git ref precedence", func(s *selecting) {
		s.remoteRef("refs/heads/checkpoint", s.base)
		s.remoteRef("refs/tags/checkpoint", s.tip)
		s.refspec("+checkpoint:refs/remotes/origin/batch")
		s.opens("batch", s.base, twoFiles)
		s.noRef("refs/tags/checkpoint")
		s.noRef("refs/remotes/origin/batch")
	})
	run("start resolves ancestry of a fresh remote base without updating tracking refs", func(s *selecting) {
		s.remoteRef("refs/heads/integration", s.first)
		s.refspec("+refs/heads/integration:refs/remotes/origin/baseline")
		s.git("fetch", "--quiet", "origin")
		s.remoteRef("refs/heads/integration", s.tip)
		for _, selector := range []string{"origin/baseline~1", "refs/remotes/origin/baseline^"} {
			s.opens(two, s.first, "b.txt", "--base", selector)
		}
		s.equal(s.id("refs/remotes/origin/baseline"), s.first)
	})
	run("start resolves a fresh remote lower bound and pins it when prepared", func(s *selecting) {
		s.remoteRef("refs/heads/checkpoint", s.first)
		s.refspec("+refs/heads/checkpoint:refs/remotes/origin/boundary")
		s.git("fetch", "--quiet", "origin")
		s.remoteRef("refs/heads/checkpoint", s.base)
		s.git("config", "branch.develop.merge", "refs/heads/checkpoint")
		s.opens(two, s.base, twoFiles, "--from", "origin/boundary")
		s.opens(two, s.base, twoFiles, "--from", "@{upstream}")
		const boundary = "refs/remotes/origin/boundary"
		token := s.prepare("--from", boundary, "--", two)
		s.equal(s.git("for-each-ref", "--format=%(refname)", "refs/worktree/review-start/"), "refs/worktree/review-start/pending/"+token)
		s.remoteRef("refs/heads/checkpoint", s.first)
		s.git("remote", "set-url", "origin", s.tmp+"/unavailable")
		s.opened(token, two, s.base, twoFiles, "--from", boundary)
		s.release(token)
		s.review("start", two, "--offline", "--from", "origin/boundary", "--no-walk").ok()
		s.equal(s.id("HEAD"), s.first)
		s.equal(s.staged(), "b.txt")
	})
	run("start refreshes exact fetch destinations and preserves literal comparisons", func(s *selecting) {
		const destination = "refs/integration/checkpoint"
		s.remoteRef("refs/heads/checkpoint", s.first)
		s.refspec("+refs/heads/checkpoint:" + destination)
		s.refspec("+refs/heads/checkpoint:refs/remotes/origin/boundary")
		s.git("fetch", "--quiet", "origin")
		s.remoteRef("refs/heads/checkpoint", s.base)
		for _, res := range s.opens(two, s.base, twoFiles, "--base", destination) {
			res.says("ready (vs " + destination + ")")
		}
		s.opens(two, s.base, twoFiles, "--from", destination)
		s.opens(two, s.base, twoFiles, "--from", "integration/checkpoint")
		s.compared(destination, "fetch:origin:boundary", s.first, s.base)
		s.git("config", "reviewworkflow.boundary.reviewed", s.first)
		s.review("forget", "--delta", "--stale").ok()
		s.equal(s.git("config", "reviewworkflow.boundary.reviewed"), s.first)

		// A reflog that the fetch would not write does not exist either.
		s.noReflog(destination)
		start := []string{"start", "--from", destination + "@{0}", "--no-walk", "--", two}
		s.refused(start, "unknown commit: "+destination+"@{0}")
		before := s.traces()
		s.tryGit(append([]string{"-c", "core.logAllRefUpdates=always", "review"}, start...)...).ok()
		s.equal(s.id("HEAD"), s.base)
		s.equal(s.staged(), twoFiles)
		s.review("abort").ok()
		s.equal(s.traces(), before)
		s.noReflog(destination)

		s.git("update-ref", "-d", destination)
		s.opens(two, s.base, twoFiles, "--from", destination)
		s.noRef(destination)
	})
	run("start resolves new destinations with the same precedence as Git fetch", func(s *selecting) {
		const destination = "refs/integration/checkpoint"
		s.remoteRef("refs/heads/checkpoint", s.base)
		oracle := s.cloned("oracle", "")
		for _, r := range []*repo{oracle, s.repo} {
			r.refspec("+refs/heads/checkpoint:" + destination)
			r.git("branch", "integration/checkpoint", s.first)
		}
		s.noRef(destination)
		oracle.git("fetch", "--quiet", "origin")
		s.equal(oracle.id("integration/checkpoint"), s.base)
		s.like(oracle, "--base", "integration/checkpoint")
		s.like(oracle, "--from", "integration/checkpoint")
		s.noRef(destination)
	})
	run("an excluded optional base does not block an incremental prepared range or draft", func(s *selecting) {
		if !s.gitAtLeast(2, 29) {
			s.Skip("this Git has no negative refspecs")
		}
		s.git("config", "reviewworkflow."+two+".reviewed", s.first)
		s.refspec("^refs/heads/develop")
		s.git("update-ref", "-d", "refs/remotes/origin/develop")
		s.git("switch", "--quiet", "-c", "reader-work")
		s.git("branch", "--quiet", "-D", "develop")
		// Closing a review makes a marker written by hand hold its commit.
		s.review("start", "--from", s.first, "--no-walk", "--", two).ok()
		s.review("abort").ok()
		s.opens(two, s.first, "b.txt", "--from", s.first)
		token := s.prepare("--delta", "--", two)
		s.review("walkthrough", "draft", "--delta", "--start-prepared="+token, "--", two).ok()
		s.equal(s.pending(draftsDir+two+".md"), "b.txt")
		s.release(token)
		s.review("start", "--from-draft", "--delta", "--no-walk", "--", two).ok()
		s.equal(s.id("HEAD"), s.first)
		s.equal(s.staged(), "b.txt")
		s.noRef("refs/remotes/origin/develop")
	})
	run("a branch that the remote is configured to leave out is not reviewed nor compared", func(s *selecting) {
		if !s.gitAtLeast(2, 29) {
			s.Skip("this Git has no negative refspecs")
		}
		for _, rule := range []string{"^refs/heads/feature/two", "^refs/heads/feature/*"} {
			s.refspec("^refs/heads/unrelated")
			s.refspec(rule)
			s.refused([]string{"start", "--no-walk", "--", two}, "error: origin/"+two+" not found")
			s.refused([]string{"start", "--prepare", "--", two}, "error: origin/"+two+" not found")
			s.refused([]string{"compare", "--prepare", "--porcelain", "--", "develop", "fetch:origin:" + two}, "error: could not resolve remote ref: fetch:origin:"+two)
			s.git("config", "--unset-all", "remote.origin.fetch", `^\^`)
		}
		// Leaving out another one changes nothing.
		s.refspec("^refs/heads/unrelated")
		s.opens(two, s.base, twoFiles)
	})
	run("start refuses configured fetch into a branch checked out in another worktree", func(s *selecting) {
		if !s.gitAtLeast(2, 35) {
			s.Skip("this Git updates a branch that another worktree has checked out")
		}
		s.git("worktree", "add", "--quiet", "-b", "occupied", s.tmp+"/occupied", s.base)
		s.refspec("+refs/heads/feature/two:refs/heads/occupied")
		const refusal = "refusing to fetch into branch 'refs/heads/occupied'"
		s.contains(s.tryGit("fetch", "--quiet", "origin").exits(128).stderr, refusal)
		for _, flag := range []string{"--no-walk", "--prepare"} {
			before := s.traces()
			s.equal(s.refused([]string{"start", flag, "--", two}, refusal).stdout, "")
			s.equal(s.traces(), before)
			s.equal(s.at(s.tmp+"/occupied").id("HEAD"), s.base)
		}
	})
	run("start keeps Git symlink symrefs in the isolated fetch", func(s *selecting) {
		const cutoff = "refs/heads/symlink-cutoff"
		s.remoteRef("refs/heads/cutoff", s.first)
		s.git("clone", "--quiet", "--branch", "develop", s.tmp+"/origin.git", s.tmp+"/oracle")
		oracle := s.at(s.tmp + "/oracle")
		for _, r := range []*repo{s.repo, oracle} {
			r.symlink("refs/remotes/origin/cutoff", ".git/"+cutoff)
			r.equal(r.git("symbolic-ref", cutoff), "refs/remotes/origin/cutoff")
		}
		s.noRef("refs/remotes/origin/cutoff")
		s.like(oracle, "--from", cutoff)
		s.equal(readLink(s.path(".git/"+cutoff)), "refs/remotes/origin/cutoff")
	})

	// ---- expressions of Git ----

	run("start resolves a fetched reflog tip without changing the cached compare or reflog", func(s *selecting) {
		s.remoteRef("refs/heads/checkpoint", s.base)
		s.refspec("+refs/heads/checkpoint:refs/remotes/origin/boundary")
		const tracking, selector = "refs/remotes/origin/boundary", "origin/boundary@{0}"
		s.git("-c", "core.logAllRefUpdates=false", "update-ref", tracking, s.first)
		s.noReflog(tracking)
		before := s.snapshot()
		s.tryGit("-c", "core.logAllRefUpdates=false", "review", "start", "--from", selector, "--no-walk", "--", two).
			refuses("unknown commit: " + selector)
		s.sameState(before)
		s.opens(two, s.base, twoFiles, "--from", selector)
		s.noReflog(tracking)

		s.git("update-ref", "-d", tracking)
		s.git("update-ref", "--create-reflog", tracking, s.first)
		reflog := s.git("reflog", "show", "--format=%H %gs", tracking)
		s.equal(strings.HasPrefix(reflog, s.first+" "), true)
		s.compared(selector, "fetch:origin:boundary", s.first, s.base)
		s.opens(two, s.base, twoFiles, "--base", selector)
		token := s.prepare("--from", selector, "--", two)
		s.remoteRef("refs/heads/checkpoint", s.first)
		s.opened(token, two, s.base, twoFiles, "--from", selector)
		s.equal(s.id(tracking), s.first)
		s.equal(s.git("reflog", "show", "--format=%H %gs", tracking), reflog)
	})
	run("start resolves numbered and dated reflog selectors like a normal fetch", func(s *selecting) {
		const tracking = "refs/remotes/origin/checkpoint"
		s.remoteRef("refs/heads/checkpoint", s.tip)
		s.git("tag", "-a", "checkpoint-tag", "-m", "checkpoint", s.first)
		cached := s.id("refs/tags/checkpoint-tag")
		for _, step := range [][2]string{{"1990", s.base}, {"1995", cached}} {
			dated := s.at(s.dir)
			dated.setenv("GIT_COMMITTER_DATE", step[0]+"-01-01T00:00:00Z")
			dated.git("update-ref", "--create-reflog", tracking, step[1])
		}
		// The isolated fetch adds one more entry, in 2001 as everything in these tests.
		for _, selector := range []string{"@{1}^{tag}", "@{1998-06-01}^{tag}", "@{896659200}^{tag}"} {
			s.opens(two, s.first, "b.txt", "--from", "origin/checkpoint"+selector)
		}
		for _, selector := range []string{"@{2}", "@{1}^", "@{1992-06-01}"} {
			s.opens(two, s.base, twoFiles, "--from", "origin/checkpoint"+selector)
		}
		s.equal(s.git("rev-parse", tracking, tracking+"@{0}", tracking+"@{1}"), cached+"\n"+cached+"\n"+s.base)
	})
	run("start supports previously unfetched upstream push and message selectors", func(s *selecting) {
		s.git("config", "branch.develop.merge", "refs/heads/checkpoint")
		s.git("config", "push.default", "upstream")
		s.remoteRef("refs/heads/checkpoint", s.first)
		s.noRef("refs/remotes/origin/checkpoint")
		for _, selector := range []string{"develop@{upstream}", "develop@{push}", ":/c1-touch-a"} {
			s.opens(two, s.first, "b.txt", "--from", selector)
		}
		s.noRef("refs/remotes/origin/checkpoint")

		const message = ":/cutoff visible through another remote branch"
		other := s.git("commit-tree", s.first+"^{tree}", "-p", s.first, "-m", message[2:])
		s.git("push", "--quiet", "origin", other+":refs/heads/search-target")
		s.git("update-ref", "-d", "refs/remotes/origin/search-target")
		s.tryGit("rev-parse", "--verify", "--quiet", message).exits(1)
		before := s.traces()
		s.review("start", "--base", message, "--no-walk", "--", two).ok()
		s.equal(s.meta(two, "reviewbasecommit"), other)
		s.equal(s.id("HEAD"), s.first)
		s.equal(s.staged(), "b.txt")
		s.review("abort").ok()
		s.equal(s.traces(), before)

		s.git("update-ref", "refs/remotes/origin/checkpoint", s.first)
		s.origin.git("update-ref", "-d", "refs/heads/checkpoint")
		s.tryGit("-c", "fetch.prune=false", "review", "start", "--from", "origin/checkpoint", "--no-walk", "--", two).ok()
		s.equal(s.id("HEAD"), s.first)
		s.equal(s.staged(), "b.txt")
		s.equal(s.id("refs/remotes/origin/checkpoint"), s.first)
	})
	run("start prepares index revisions from the caller directory and alternate index", func(s *selecting) {
		index := s.tmp + "/selection.index"
		s.mkdir("selection")
		here := s.at("selection")
		alternate := here.at(".")
		alternate.setenv("GIT_INDEX_FILE", index)
		alternate.git("read-tree", "HEAD")
		alternate.git("update-index", "--add", "--cacheinfo", "160000,"+s.first+",selection/cutoff")
		const selector = ":./cutoff"
		s.equal(alternate.id(selector), s.first)
		body := s.read(index)
		token := alternate.prepare("--from", selector, "--", two)
		s.equal(s.git("ls-files", "--", "selection/cutoff"), "")
		here.review("start", "--prepared="+token, "--from", selector, "--no-walk", "--", two).ok()
		s.equal(s.meta(two, "reviewrangefrom"), s.first)
		s.equal(s.id("HEAD"), s.first)
		s.equal(s.staged(), "b.txt")
		s.file(index, body)
	})

	// ---- histories that Git reads differently ----

	run("start resolves and pins the same parents as Git with replacement refs", func(s *selecting) {
		replacement := s.git("commit-tree", s.tip+"^{tree}", "-p", s.base, "-p", s.first, "-m", "reordered-parents")
		s.git("replace", s.tip, replacement)
		s.git("update-ref", "refs/other-replacements/"+s.tip, replacement)
		const selector = "origin/feature/two^"
		for _, mode := range []struct{ name, value, lower, files string }{
			{"", "", s.base, twoFiles},
			// Set is enough, also when it is empty.
			{"GIT_NO_REPLACE_OBJECTS", "", s.first, "b.txt"},
			{"GIT_REPLACE_REF_BASE", "refs/other-replacements/", s.base, twoFiles},
		} {
			reader := s.in(s.at(s.dir))
			if mode.name != "" {
				reader.setenv(mode.name, mode.value)
			}
			s.equal(reader.id(selector), mode.lower)
			reader.opens(two, mode.lower, mode.files, "--from", selector)
			if mode.name == "GIT_NO_REPLACE_OBJECTS" {
				s.git("replace", "-d", s.tip)
			}
		}
	})
	run("start resolves ancestry from the graft file used by Git", func(s *selecting) {
		grafts, body := s.tmp+"/review.grafts", s.tip+" "+s.base+" "+s.first+"\n"
		s.write(grafts, body)
		s.setenv("GIT_GRAFT_FILE", grafts)
		s.git("config", "advice.graftFileDeprecated", "false")
		s.equal(s.id("origin/feature/two^"), s.base)
		s.opens(two, s.base, twoFiles, "--from", "origin/feature/two^")
		s.file(grafts, body)
	})
	run("start reads a graft file linked to a relative path starting with refs", func(s *selecting) {
		body := s.tip + " " + s.base + "\n"
		oracle := s.cloned("oracle", "")
		for _, r := range []*repo{s.repo, oracle} {
			r.git("config", "advice.graftFileDeprecated", "false")
			r.write(".git/info/refs/cutoff", body)
			r.symlink("refs/cutoff", ".git/info/grafts")
		}
		oracle.git("fetch", "--quiet", "origin")
		s.equal(oracle.id("origin/feature/two^"), s.base)
		s.like(oracle, "--from", "origin/feature/two^")
		s.equal(readLink(s.path(".git/info/grafts")), "refs/cutoff")
		s.file(".git/info/grafts", body)
	})
	run("start refuses a fetch that would change its replacement refs", func(s *selecting) {
		tip := s.id("feature/x")
		s.branch("replacement", "develop")
		s.commit("alternate", "alternate.txt", "alternate\n")
		s.git("push", "--quiet", "origin", "HEAD:refs/replace/"+tip)
		s.git("switch", "--quiet", "develop")
		s.refspec("+refs/replace/*:refs/replace/*")
		for _, flag := range []string{"--no-walk", "--prepare"} {
			before := s.traces()
			s.review("start", flag, "--", "feature/x").
				fails(1, "error: fetch changed the replacement refs. Fetch manually and prepare the review again.")
			s.equal(s.traces(), before)
		}
		s.tryGit("-c", "core.useReplaceRefs=false", "review", "start", "--no-walk", "--", "feature/x").ok()
		s.equal(s.staged(), "app.txt")
		s.review("abort").ok()
		s.git("fetch", "--quiet", "origin")
		s.equal(s.git("diff", "--name-only", "develop", "origin/feature/x"), "alternate.txt")
		s.review("start", "--no-walk", "--", "feature/x").ok()
		s.equal(s.staged(), "alternate.txt")
	})
	run("prepared start and draft reject replacements that changed after the offers", func(s *selecting) {
		replacement := s.git("commit-tree", s.base+"^{tree}", "-p", s.base, "-m", "replacement without feature files")
		token := s.prepare("--", two)
		s.git("replace", s.tip, replacement)
		s.equal(s.git("diff", "--name-only", s.base, s.tip), "")
		before := s.traces()
		for _, verb := range [][]string{{"start", "--prepared=" + token, "--no-walk"}, {"walkthrough", "draft", "--start-prepared=" + token}} {
			s.review(append(verb, "--", two)...).fails(1, "error: review ancestry has changed; prepare the review again")
			s.equal(s.traces(), before)
			s.absent(draftsDir + two + ".md")
		}
		s.git("replace", "-d", s.tip)
		s.opened(token, two, s.base, twoFiles)
	})
	run("start honors an external shallow boundary when Git searches commit messages", func(s *selecting) {
		const message = ":/c1-touch-a"
		later := s.at(s.dir)
		later.setenv("GIT_COMMITTER_DATE", "2030-01-01T00:00:00Z")
		hidden := later.git("commit-tree", s.base+"^{tree}", "-p", s.base, "-m", message[2:])
		boundary := s.git("commit-tree", s.base+"^{tree}", "-p", hidden, "-m", "shallow boundary")
		s.git("push", "--quiet", "origin", boundary+":refs/heads/shallow-branch")
		s.git("clone", "--quiet", "--branch", "develop", s.tmp+"/origin.git", s.tmp+"/oracle")
		s.git("fetch", "--quiet", "origin")
		s.equal(s.id(message), hidden)
		s.appendTo(".git/info/exclude", "/external-shallow\n")
		oracle := s.at(s.tmp + "/oracle")
		both := []*repo{s.repo, oracle}
		for _, r := range both {
			r.write("external-shallow", boundary+"\n")
			r.setenv("GIT_SHALLOW_FILE", "external-shallow")
		}
		oracle.git("fetch", "--quiet", "origin")
		s.equal(oracle.id(message), s.first)
		s.like(oracle, "--base", message)
		s.file("external-shallow", boundary+"\n")
		s.absent(".git/shallow")

		// Set and empty, there is no boundary at all.
		for _, r := range both {
			r.write(".git/shallow", boundary+"\n")
			r.setenv("GIT_SHALLOW_FILE", "")
		}
		s.equal(oracle.id(message), hidden)
		before := s.traces()
		s.review("start", "--base", message, "--no-walk", "--", two).ok()
		s.equal(s.meta(two, "reviewbasecommit"), hidden)
		s.equal(s.id("HEAD"), s.base)
		s.equal(s.staged(), twoFiles)
		s.review("abort").ok()
		s.equal(s.traces(), before)
		s.file(".git/shallow", boundary+"\n")
	})

	// ---- several worktrees ----

	refFormats(t, "temporary fetch honors worktree config and preserves linked ref stores", func(s *selecting, format string) {
		reader := s.cloned("reader", format)
		reader.git("worktree", "add", "--quiet", "-b", "reading", s.tmp+"/linked", "develop")
		reader.git("config", "extensions.worktreeConfig", "true")
		linked := s.in(s.at(s.tmp + "/linked"))
		linked.git("config", "--worktree", "branch.reading.remote", "origin")
		// Only this worktree reads the file that says what its upstream is.
		include := s.tmp + "/linked.config"
		s.git("config", "--file", include, "branch.reading.merge", "refs/heads/cutoff")
		s.git("config", "--global", "includeIf.gitdir:"+linked.git("rev-parse", "--absolute-git-dir")+".path", include)
		s.equal(linked.git("config", "branch.reading.merge"), "refs/heads/cutoff")
		s.remoteRef("refs/heads/cutoff", s.first)
		linked.opens(two, s.first, "b.txt", "--from", "@{upstream}")
		linked.noRef("refs/remotes/origin/cutoff")
		reader.on("develop")
	})
	// topology is two equal copies with several worktrees, each with its own refs. A
	// fetch in the first says what a review in the second has to open.
	topology := func(s *selecting, format string) map[string]*repo {
		s.Helper()
		copies := map[string]*repo{}
		for _, copy := range []string{"oracle", "reader"} {
			main := s.cloned(copy+"/main", format)
			main.git("config", "reviewworkflow.base", "develop")
			revision, active := s.tmp+"/"+copy+"/revision", s.tmp+"/"+copy+"/active"
			main.git("worktree", "add", "--quiet", "-b", "sibling", revision, s.base)
			main.git("worktree", "add", "--quiet", "-b", "reading", active, s.first)
			main.at(revision).git("update-ref", "refs/bisect/good", s.first)
			main.at(active).git("update-ref", "refs/worktree/review-start/source", s.first)
			if format == "files" {
				main.write(".git/custom/checkpoint", s.first+"\n")
			}
			main.at(active).git("fetch", "--quiet", "origin", "develop")
			copies[copy], copies[copy+"/active"] = main, main.at(active)
		}
		return copies
	}
	refFormats(t, "start resolves across the original worktree topology like Git fetch", func(s *selecting, format string) {
		copies := topology(s, format)
		oracle, theirs := copies["oracle"], copies["oracle/active"]
		oracle.git("fetch", "--quiet", "origin")
		theirs.git("fetch", "--quiet", "origin")
		main, active := s.in(copies["reader"]), s.in(copies["reader/active"])
		main.like(oracle, "--from", "worktrees/revision/HEAD")
		active.like(theirs, "--from", "worktrees/revision/HEAD")
		active.like(theirs, "--base", "main-worktree/HEAD")
		active.like(theirs, "--from", "worktrees/revision/refs/bisect/good")
		active.like(theirs, "--from", "refs/worktree/review-start/source")
		if format == "files" {
			active.like(theirs, "--from", "custom/checkpoint")
		}
		revision := main.at(s.tmp + "/reader/revision")
		s.equal(revision.id("HEAD")+" "+revision.id("refs/bisect/good"), s.base+" "+s.first)
	})
	refFormats(t, "start resolves across the original worktree topology like Git fetch: ORIG_HEAD", func(s *selecting, format string) {
		if !s.gitAtLeast(2, 31) {
			s.Skip("this Git keeps no reflog of ORIG_HEAD")
		}
		copies := topology(s, format)
		theirs, active := copies["oracle/active"], s.in(copies["reader/active"])
		theirs.git("update-ref", "--create-reflog", "ORIG_HEAD", s.base)
		theirs.git("fetch", "--quiet", "origin")
		const previous = "ORIG_HEAD@{0}"
		lower, files := s.gitRange(theirs, "--from", previous)
		s.equal(lower, s.base)
		for _, prepared := range []bool{false, true} {
			// Git itself writes ORIG_HEAD when a review starts and when it ends.
			active.git("update-ref", "--create-reflog", "ORIG_HEAD", s.base)
			token := ""
			if prepared {
				token = active.prepare("--from", previous, "--", two)
			}
			active.opened(token, two, lower, files, "--from", previous)
		}
	})
}

// ---- what a preparation pins, and the draft that keeps it ----

const unorderedHeading = "## ?. "

// pending are the files that a draft has not put in order yet.
func (r *repo) pending(draft string) string { r.Helper(); return unordered(r.read(draft)) }

func unordered(draft string) string {
	var files []string
	for line := range strings.Lines(draft) {
		if file, found := strings.CutPrefix(strings.TrimRight(line, "\n"), unorderedHeading); found {
			files = append(files, file)
		}
	}
	return strings.Join(files, "\n")
}

func TestPrepared(t *testing.T) {
	const two, draft, draftX = "feature/two", draftsDir + "feature/two.md", draftsDir + "feature/x.md"
	const written = "# Walkthrough\n\n## 1. a.txt\nFirst change.\n"
	run := func(name string, fn func(*selecting)) { selection(t, name, fn) }
	// draftFrom writes the draft of a preparation, and releases it.
	draftFrom := func(r *repo, token, source string) {
		r.Helper()
		r.review("walkthrough", "draft", "--start-prepared="+token, "--", source).ok()
		r.release(token)
	}
	// ranged checks that the draft has a range of its own.
	ranged := func(r *repo, source string, args ...string) *result {
		r.Helper()
		res := r.review(append(append([]string{"config", "--porcelain", "--from-draft"}, args...), "--", source)...).ok()
		r.equal(res.rows("start-draft-range"), "start-draft-range\t1")
		return res
	}
	offers := func(res *result, layout, how string) {
		res.r.Helper()
		res.r.contains("\n"+res.rows("offer", 2, 3)+"\n", "\n"+layout+"\t"+how+"\n")
	}

	run("prepared start pins the fetched tip without updating tracking refs", func(s *selecting) {
		const tracking = "refs/remotes/origin/feature/x"
		cached := s.id(tracking)
		s.more()
		fresh := s.id(tracking)
		s.git("update-ref", tracking, cached)
		base := s.git("commit-tree", s.base+"^{tree}", "-p", s.base, "-m", "advance remote base")
		s.git("push", "--quiet", "origin", base+":refs/heads/develop")
		s.git("update-ref", "refs/remotes/origin/develop", s.base)
		s.git("config", "fetch.prune", "true")
		s.git("update-ref", "refs/remotes/origin/previously-deleted", s.base)
		theirs := s.fetched()
		token := s.prepare("--", "feature/x")
		s.equal(s.fetched(), theirs)
		s.on("develop")
		s.git("switch", "--quiet", "feature/x")
		s.git("commit", "--quiet", "--allow-empty", "-m", "advance after preparation")
		s.push()
		s.git("switch", "--quiet", "develop")
		s.git("update-ref", tracking, cached)
		s.review("start", "--prepared="+token, "--no-walk", "--", "feature/x").ok()
		s.equal(s.meta("feature/x", "reviewtip"), fresh)
		s.equal(s.meta("feature/x", "reviewbasecommit"), base)
		s.equal(s.fetched(), theirs)
		s.release(token)
		s.review("finish").ok()
		s.review("clean", "--keep-fixes", "feature/x").ok()
		s.equal(s.refs("refs/worktree/review-start/"), "")
		s.equal(s.git("for-each-ref", "--format=%(objectname)", "refs/review-delta/"), fresh)
		s.review("forget", "--delta", "feature/x").ok()
		s.equal(s.refs("refs/review-delta/"), "")
	})
	run("prepared start pins the explicit lower bound even after its branch moves", func(s *selecting) {
		for _, layout := range []string{"--no-walk", "--step"} {
			s.git("branch", "--force", "boundary", s.base)
			token := s.prepare("--offline", "--from", "boundary", "--", two)
			s.git("branch", "--force", "boundary", s.first)
			s.review("start", "--prepared="+token, "--offline", "--from", "boundary", layout, "--", two).ok()
			s.equal(s.id("HEAD"), s.base)
			s.equal(s.staged(), twoFiles)
			count := ""
			if layout == "--step" {
				count = "2"
			}
			s.equal(s.meta(two, "reviewcount"), count)
			s.review("abort").ok()
			s.release(token)
		}
	})
	run("an explicit cutoff survives draft preparation save and reopen", func(s *selecting) {
		s.git("config", "--unset", "reviewworkflow.base")
		draftFrom(s.repo, s.prepare("--from", s.first, "--", two), two)
		s.equal(s.pending(draft), "b.txt")
		offers(ranged(s.repo, two), "whole", "available")
		s.review("start", "--from-draft", "--no-walk", "--", two).ok()
		s.equal(s.id("HEAD"), s.first)
		s.equal(s.staged(), "b.txt")
		s.review("save").ok()
		s.review("continue", two).ok()
		s.equal(unordered(s.review("walkthrough", "draft", "--stdout").ok().stdout), "b.txt")
	})
	run("review draft created from a prepared start retains its selected range", func(s *selecting) {
		const tracking = "refs/remotes/origin/feature/x"
		cached := s.id(tracking)
		s.more()
		fresh := s.id(tracking)
		s.git("update-ref", tracking, cached)
		draftFrom(s.repo, s.prepare("--", "feature/x"), "feature/x")
		ranged(s.repo, "feature/x")
		s.review("start", "--from-draft", "--no-walk", "--", "feature/x").ok()
		s.equal(s.meta("feature/x", "reviewtip"), fresh)
		s.equal(s.id(tracking), cached)
	})
	run("prepared drafts coexist when a branch becomes a prefix of another", func(s *selecting) {
		draftFrom(s.repo, s.prepare("--", "feature/x"), "feature/x")
		body := s.read(draftX)
		s.git("push", "--quiet", "origin", ":feature/x")
		s.git("branch", "--quiet", "-D", "feature/x")
		s.branch("feature/x/next", "develop")
		s.commit("next", "next.txt", "next\n")
		s.push()
		s.git("switch", "--quiet", "develop")
		draftFrom(s.repo, s.prepare("--", "feature/x/next"), "feature/x/next")
		s.file(draftX, body)
		s.equal(s.pending(draftsDir+"feature/x/next.md"), "next.txt")
		s.review("forget", "--draft", "feature/x").ok()
		s.absent(draftX)
		s.equal(s.pending(draftsDir+"feature/x/next.md"), "next.txt")
		ranged(s.repo, "feature/x/next")
	})
	run("a draft keeps its explicit base when validated and reopened from another branch", func(s *selecting) {
		s.git("branch", "alternate", s.first)
		s.git("push", "--quiet", "origin", "alternate")
		s.review("start", "--base", "alternate", "--no-walk", "--", two).ok()
		s.review("walkthrough", "draft").ok()
		s.equal(s.pending(draft), "b.txt")
		s.write(draft, "# Walkthrough\n\n## 1. b.txt\nRead the second change.\n")
		s.review("abort").ok()
		s.on("develop")
		s.git("push", "--quiet", "origin", ":alternate")
		s.git("branch", "--quiet", "-D", "alternate")
		s.git("config", "--unset", "reviewworkflow.base")
		s.review("walkthrough", "draft", "--build", "--", two).ok().
			says("git review start --from-draft -- feature/two now reads it")
		offers(ranged(s.repo, two), "walk", "recommended")
		before := s.traces()
		s.review("start", "--from-draft", "--base", "develop", "--", two).
			fails(1, "error: prepared review does not match the selected branch and range")
		s.equal(s.traces(), before)
		s.review("start", "--from-draft", "--", two).ok().says("vs origin/alternate")
		s.equal(s.meta(two, "reviewbase"), "alternate")
		s.equal(s.meta(two, "reviewbasecommit"), s.first)
		s.equal(s.meta(two, "reviewmode"), "walk")
		s.equal(s.staged(), "b.txt")
	})
	run("build validates an active draft against the open review and pins that range", func(s *selecting) {
		s.remoteRef("refs/heads/feature/two", s.first)
		s.review("start", "--no-walk", "--", two).ok()
		s.review("walkthrough", "draft").ok()
		s.equal(s.pending(draft), "a.txt")
		s.review("abort").ok()
		s.remoteRef("refs/heads/feature/two", s.tip)
		s.review("start", "--no-walk", "--", two).ok()
		s.equal(s.staged(), twoFiles)
		const ranges = "refs/worktree/review-start/draft-key/"
		saved := s.refs(ranges)
		s.equal(saved != "", true)
		s.write(draft, written)
		s.review("walkthrough", "draft", "--build").fails(1, "error: changed in the PR but missing from the walkthrough: b.txt")
		s.file(draft, written)
		s.equal(s.refs(ranges), saved)
		s.write(draft, written+"\n## 2. b.txt\nSecond change.\n")
		s.review("walkthrough", "draft", "--build").ok().says("git review start --from-draft -- feature/two now reads it")
		s.review("abort").ok()
		s.remoteRef("refs/heads/feature/two", s.first)
		offers(ranged(s.repo, two), "walk", "recommended")
		s.review("start", "--from-draft", "--no-walk", "--", two).ok()
		s.equal(s.meta(two, "reviewtip"), s.tip)
		s.equal(s.staged(), twoFiles)
	})
	run("drafting for an active delta keeps the review's previous point", func(s *selecting) {
		const reviewed = "reviewworkflow.feature/two.reviewed"
		s.git("config", reviewed, s.first)
		s.review("start", "--delta", "--no-walk", "--", two).ok()
		s.equal(s.staged(), "b.txt")
		s.git("config", reviewed, s.base)
		s.review("walkthrough", "draft", "--delta").ok()
		s.equal(s.pending(draft), "b.txt")
		s.equal(s.meta(two, "reviewprevreviewed"), s.first)
	})
	run("a legacy draft range remains usable and is replaced on the next draft update", func(s *selecting) {
		token := s.prepare("--", "feature/x")
		// The name and the shape that older versions gave to the range.
		const legacy = "refs/worktree/review-start/draft/feature/x"
		pinned := "refs/worktree/review-start/pending/" + token
		subject := s.git("log", "-1", "--format=%s", pinned, "--")
		s.git("update-ref", legacy, s.git("commit-tree", pinned+"^{tree}", "-p", pinned+"^1", "-p", pinned+"^2", "-m", subject))
		s.write(draftX, "# Walkthrough\n\n## 1. app.txt\nRead the first change.\n")
		ranged(s.repo, "feature/x")
		draftFrom(s.repo, token, "feature/x")
		s.noRef(legacy)
		s.contains(s.read(draftX), "\nRead the first change.\n")
		s.review("start", "--from-draft", "--", "feature/x").ok()
		s.equal(s.meta("feature/x", "reviewmode"), "walk")
		s.equal(s.staged(), "app.txt")
	})
	run("prepared offline draft preserves its local range through build and start", func(s *selecting) {
		s.git("branch", "--force", two, s.first)
		s.git("remote", "set-url", "origin", s.tmp+"/unavailable")
		token := s.prepare("--offline", "--", two)
		s.git("branch", "--force", two, s.tip)
		s.equal(s.review("walkthrough", "draft", "--porcelain", "--offline", "--start-prepared="+token, "--", two).ok().out(), "merged\t0\t1\t0")
		s.equal(s.pending(draft), "a.txt")
		s.release(token)
		s.write(draft, written)
		s.review("walkthrough", "draft", "--build", "--offline", "--", two).ok()
		ranged(s.repo, two, "--offline")
		s.review("start", "--from-draft", "--offline", "--", two).ok()
		s.equal(s.meta(two, "reviewtip"), s.first)
		s.equal(s.meta(two, "reviewmode"), "walk")
		s.equal(s.staged(), "a.txt")
	})
}
