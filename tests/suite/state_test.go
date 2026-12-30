package suite

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// What a panel relies on: the token of the state on screen, the replies that
// carry the new state, and how many times Git is asked for the same thing.

const (
	stateChanged = "error: review state changed"
	unreadable   = "error: could not read review metadata"
	savedBranch  = "review-saved/feature/comments"
	reviewBranch = "review/feature/comments"
)

// hash is whether a text is as long as the hashes of the repository, and looks like one.
func (r *repo) hash(text string) bool {
	r.Helper()
	return regexp.MustCompile(`^[0-9a-f]+$`).MatchString(text) && len(text) == len(r.git("rev-parse", "HEAD"))
}

// token is the one that a panel would send with its next command.
func (r *repo) token() string {
	r.Helper()
	token := r.review("status", "--porcelain").ok().rows("guard", 2)
	if !r.hash(token) {
		r.Fatalf("unexpected guard: %q", token)
	}
	return token
}

func (r *repo) continueToken() string {
	r.Helper()
	token := r.review("list", "--porcelain").clean().rows("continue-guard", 2)
	if !r.hash(token) {
		r.Fatalf("unexpected guard: %q", token)
	}
	return token
}

// reviewBranches fails unless these local branches exist, and no other of a review.
func (r *repo) reviewBranches(want ...string) {
	r.Helper()
	got := r.git("for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/review", "refs/heads/review-saved", "refs/heads/review-fixes")
	r.equal(got, strings.Join(want, "\n"))
}

// trace writes down the arguments of each git that the CLI runs directly, and
// then runs the script. The function counts the calls that match a pattern.
func (r *repo) trace(script string) func(pattern string) int {
	r.Helper()
	calls := r.tmp + "/calls"
	r.write(calls, "")
	r.setenv("CALLS", calls)
	r.wrapGit(`printf '%s\n' "$*" >>"$CALLS"` + "\n" + script + `exec "$REAL_GIT" "$@"` + "\n")
	return func(pattern string) int {
		r.Helper()
		return len(regexp.MustCompile("(?m)^"+pattern).FindAllString(r.read(calls), -1))
	}
}

const (
	snapshotCall    = `config --null`
	walkthroughCall = `show .*:\.review/walkthrough\.md$`
	rangeCall       = `-c \S+ diff `
)

func (r *commented) config(name string) string {
	r.Helper()
	return r.git("config", sessionBranch+name)
}

func TestStateGuard(t *testing.T) {
	walking := func(name string, fn func(*commented)) {
		comments(t, name, func(r *commented) { r.start("walk"); fn(r) })
	}
	// Every command that a panel sends with the token of the state on screen. The
	// clients show the stale notice for 4 and the raw message for any other code.
	refusesAll := func(r *commented, token string) {
		r.Helper()
		before := r.snapshot()
		for _, command := range []string{"next", "next --porcelain", "prev", "prev --porcelain", "save --porcelain", "abort",
			"finish", "finish --onto-source", "finish --abort", "preview", "comments status --porcelain"} {
			r.review(append([]string{"--expect-state", token}, strings.Fields(command)...)...).fails(4, stateChanged)
		}
		r.unchanged(before)
	}

	walking("guarded navigation validates context without requesting a full report", func(r *commented) {
		token := r.token()
		r.equal(len(token), 40)
		r.review("--expect-state", token, "next").clean()
		r.equal(r.config("reviewwalkstep"), "2")
		if r.token() == token {
			r.Fatal("expected another guard")
		}
	})

	walking("stale metadata rejects the action without collateral changes", func(r *commented) {
		token := r.token()
		r.git("config", sessionBranch+"reviewwalkstep", "2")
		before := r.snapshot()
		r.review("--expect-state", token, "next").fails(4, stateChanged)
		r.unchanged(before)
	})

	walking("switching away rejects cancel and keeps the original review", func(r *commented) {
		token := r.token()
		r.git("switch", "--quiet", "main")
		before := r.snapshot()
		r.review("--expect-state", token, "abort").fails(4, stateChanged)
		r.reviewBranches(reviewBranch)
		r.unchanged(before)
	})

	for _, mode := range []string{"walk", "step"} {
		comments(t, "every guarded command refuses a token after switching away from the review: "+mode, func(r *commented) {
			r.start(mode)
			token := r.token()
			r.git("switch", "--quiet", "main")
			refusesAll(r, token)
			r.git("switch", "--quiet", "--detach")
			refusesAll(r, token)
			r.git("switch", "--quiet", "review/feature/comments")
			r.review("--expect-state", token, "abort").ok()
			r.on("main")
		})
	}

	comments(t, "every guarded command refuses a token after the review metadata was deleted", func(r *commented) {
		r.start("step")
		token := r.token()
		r.git("config", "--unset", sessionBranch+"reviewtip")
		refusesAll(r, token)
	})

	walking("code edits do not invalidate a review context", func(r *commented) {
		token := r.token()
		r.appendTo("sample.txt", "private reviewer edit\n")
		r.equal(r.token(), token)
		r.review("--expect-state", token, "next").clean()
		r.endsWith("sample.txt", "\nprivate reviewer edit\n")
	})

	walking("a changed HEAD or comments session rejects the captured context", func(r *commented) {
		token := r.token()
		r.git("commit", "--quiet", "--allow-empty", "--only", "-m", "new HEAD")
		before := r.snapshot()
		r.review("--expect-state", token, "abort").fails(4, stateChanged)
		r.unchanged(before)
		token = r.token()
		r.git("config", sessionBranch+"reviewcommentssession", "changed")
		before = r.snapshot()
		r.review("--expect-state", token, "abort").fails(4, stateChanged)
		r.unchanged(before)
	})

	walking("metadata of another review does not invalidate the active context", func(r *commented) {
		token := r.token()
		r.git("config", "branch.review/other.reviewwalkstep", "3")
		r.equal(r.token(), token)
		r.review("--expect-state", token, "next").clean()
		r.equal(r.config("reviewwalkstep"), "2")
	})

	comments(t, "outside a review the existing report stays unchanged", func(r *commented) {
		r.equal(r.review("status", "--porcelain").exits(2).stdout, "")
		r.on("main")
	})

	walking("guards are bound to their gitdir even with the same HEAD and config", func(r *commented) {
		token := r.token()
		linked := r.at(r.tmp + "/linked")
		r.git("worktree", "add", "--quiet", "--detach", linked.dir, "HEAD")
		linked.git("symbolic-ref", "HEAD", "refs/heads/"+reviewBranch)
		linked.review("--expect-state", token, "next").fails(4, stateChanged)
		r.equal(r.config("reviewwalkstep"), "1")
	})

	walking("malformed or missing guards never execute the command", func(r *commented) {
		token := r.token()
		before := r.snapshot()
		for _, malformed := range []string{"", "bad", "../../../escape"} {
			r.review("--expect-state", malformed, "next").fails(1, "error: invalid expected review state")
		}
		r.review("--expect-state").fails(1, "error: --expect-state requires a token and a command")
		r.review("--expect-state", token, "").fails(1, "error: '' is not a git review command. See 'git review -h'.")
		r.unchanged(before)
	})

	comments(t, "an active SHA256 review uses a 64 character context guard", func(r *commented) {
		dir := r.tmp + "/sha256"
		if r.tryGit("init", "--quiet", "--object-format=sha256", dir).status != 0 {
			r.Skip("this Git has no SHA-256")
		}
		other := r.at(dir)
		other.git("symbolic-ref", "HEAD", "refs/heads/main")
		other.write("file.txt", "a\n")
		other.git("add", "file.txt")
		other.git("commit", "--quiet", "-m", "base")
		other.git("config", "reviewworkflow.base", "main")
		other.git("switch", "--quiet", "-c", "feature")
		other.write("file.txt", "b\n")
		other.git("commit", "--quiet", "-am", "change")
		other.git("switch", "--quiet", "main")
		other.review("start", "--offline", "--no-walk", "feature").ok()
		token := other.token()
		r.equal(len(token), 64)
		r.equal(other.review("--expect-state", token, "status", "--porcelain").ok().rows("guard", 2), token)
	})
}

func TestNavigationState(t *testing.T) {
	// reply: it has the whole new state, exactly as status would print it.
	reply := func(r *commented, res *result) *result {
		r.Helper()
		var state strings.Builder
		for line := range strings.Lines(res.stdout) {
			switch kind, _, _ := strings.Cut(line, "\t"); kind {
			case "navigation", "notice", "why", "why-line":
			default:
				state.WriteString(line)
			}
		}
		r.equal(state.String(), r.review("status", "--porcelain").ok().stdout)
		return res
	}
	essential := func(r *commented, body string) {
		r.Helper()
		r.git("switch", "--quiet", "feature/comments")
		r.write(".review/walkthrough.md", body)
		r.git("add", ".review/walkthrough.md")
		r.git("commit", "--quiet", "-m", "walkthrough")
		r.git("switch", "--quiet", "main")
	}
	const keys = "# Walkthrough\n\n## 1. sample.txt\n\n> key\n\nFirst.\n\n## 2. other file.txt\n\n> key\n\nSecond.\n"

	comments(t, "walk navigation returns the complete updated status without changing code", func(r *commented) {
		r.start("walk")
		token, before := r.token(), r.snapshot()
		res := reply(r, r.review("--expect-state", token, "next", "--porcelain").clean())
		r.equal(r.config("reviewwalkstep"), "2")
		r.equal(res.rows("navigation"), "navigation\tmoved")
		reply(r, r.review("prev", "--porcelain").clean())
		r.equal(r.config("reviewwalkstep"), "1")
		r.unchanged(before, "branch", "head", "refs", "index", "raw-index", "staged", "unstaged", "worktree")
	})

	comments(t, "step reply includes the reading cursor and leaves HEAD and edits intact", func(r *commented) {
		r.start("step")
		r.appendTo("sample.txt", "private edit\n")
		before := r.snapshot()
		reply(r, r.review("next", "--porcelain").clean())
		r.equal(r.config("reviewreadstep"), "2")
		r.equal(r.config("reviewstep"), "tip")
		r.equal(r.git("for-each-ref", "refs/review-edits/feature/comments/"), "")
		reply(r, r.review("prev", "--porcelain").clean())
		r.unchanged(before, "branch", "head", "refs", "index", "staged", "unstaged", "worktree")
	})

	comments(t, "a boundary returns unchanged state and a typed notice", func(r *commented) {
		r.start("walk")
		before := r.snapshot()
		res := reply(r, r.review("prev", "--porcelain").clean())
		if !strings.HasSuffix(res.stdout, "\nnavigation\tunchanged\nnotice\talready at the first entry\n") {
			res.report("expected the notice at the end")
		}
		r.unchanged(before)
	})

	for _, c := range []struct{ mode, cursor, count, noun string }{
		{"walk", "reviewwalkstep", "reviewwalkcount", "entries"}, {"step", "reviewreadstep", "reviewcount", "commits"},
	} {
		comments(t, "the last entry and commit emit state first and an unchanged notice: "+c.mode, func(r *commented) {
			r.start(c.mode)
			total, err := strconv.Atoi(r.config(c.count))
			if err != nil || total < 2 {
				r.Fatalf("unexpected count: %d, %v", total, err)
			}
			for range total - 1 {
				r.review("next").ok()
			}
			res := reply(r, r.review("next", "--porcelain").clean())
			if !strings.HasPrefix(res.stdout, "state\t") || !strings.HasSuffix(res.stdout, "\nnavigation\tunchanged\nnotice\tno more "+c.noun+"\n") {
				res.report("expected the state and the notice at the end")
			}
			r.equal(r.config(c.cursor), strconv.Itoa(total))
			// Nothing of it is left in the way of the next review.
			r.review("abort").ok()
			r.start("step")
		})
	}

	comments(t, "stale navigation refuses before loading or repairing the reading order", func(r *commented) {
		r.start("walk")
		token := r.token()
		r.git("config", sessionBranch+"reviewwalkstep", "100")
		before := r.snapshot()
		r.review("--expect-state", token, "next", "--porcelain").fails(4, stateChanged)
		r.unchanged(before)
	})

	comments(t, "guarded walk reply reads branch config range and walkthrough only once", func(r *commented) {
		r.start("walk")
		token := r.token()
		calls := r.trace("")
		r.direct("--expect-state", token, "next", "--porcelain").clean()
		r.equal(calls(snapshotCall), 1)
		// Either command names the current branch; only one call may do it.
		r.equal(calls(`(symbolic-ref|.* --symbolic-full-name )`), 1)
		r.equal(calls(walkthroughCall), 1)
		r.equal(calls(rangeCall), 1)
	})

	comments(t, "compare navigation preserves endpoints readonly and keys in its reply", func(r *commented) {
		essential(r, keys)
		r.review("compare", "--keys", "main", "feature/comments").ok()
		res := reply(r, r.review("next", "--porcelain").clean())
		r.contains(res.stdout, "\nreadonly\ncomparison\t")
		r.contains(res.stdout, "\nkeys\n")
	})

	comments(t, "a failed cursor write emits no successful reply and leaves code and cursor intact", func(r *commented) {
		r.start("walk")
		r.write(".git/config.lock", "")
		before := r.snapshot()
		r.review("next", "--porcelain").failsWith(1, "could not lock config file")
		r.unchanged(before)
		r.equal(r.config("reviewwalkstep"), "1")
	})

	comments(t, "draft recovery is reflected in the reply metadata guard and draft path", func(r *commented) {
		essential(r, keys)
		r.review("start", "--offline", "--keys", "feature/comments").ok()
		r.review("next").ok()
		token, head := r.token(), r.git("rev-parse", "HEAD")
		// The second entry stops being a key; a file left with no entry at all
		// would stay in a keys reading, at the end.
		draft := r.git("rev-parse", "--absolute-git-dir") + "/review-walkthrough/feature/comments.md"
		r.write(draft, "# Walkthrough\n\n## 1. sample.txt\n> key\n\nOnly this file now.\n\n## 2. other file.txt\n\nNot essential.\n")
		res := reply(r, r.review("--expect-state", token, "next", "--porcelain").ok())
		r.contains(res.stderr, "the cursor was at 2 and moved to 1")
		r.equal(r.config("reviewwalkstep")+" of "+r.config("reviewwalkcount"), "1 of 1")
		r.equal(r.git("rev-parse", "HEAD"), head)
		r.equal(res.rows("draft", 2), draft)
	})

	comments(t, "an unavailable snapshot refuses a reply mutation before writing the cursor", func(r *commented) {
		r.start("walk")
		before := r.snapshot()
		r.trace(`if [ "${1:-}" = config ] && [ "${2:-}" = --null ]; then
	echo 'error: injected config read failure' >&2
	exit 128
fi
`)
		r.direct("next", "--porcelain").failsWith(1, unreadable+"\n")
		r.unchanged(before)
	})

	// ---- the prose of the entry in the reply ----

	prose := func(name string, fn func(*commented)) {
		comments(t, name, func(r *commented) {
			essential(r, "# Walkthrough\n\n## 1. sample.txt\n\n> key\n> at: ignored metadata\n\nFirst paragraph.\n\n## 2. other file.txt\n\n"+
				"> key\n> at: ignored metadata\n\nQuotes \" and ` and $(literal), café.\nBackslashes \\n and \\t stay literal.\n\nA\tB\rC  \n\n")
			r.review("start", "--offline", "feature/comments").ok()
			fn(r)
		})
	}

	prose("navigation includes exact selected prose with escaped framing", func(r *commented) {
		res := r.review("next", "--porcelain").clean()
		r.equal(lines(res.stdout, "why\t", "why-line\t"), "why\tpresent\t4\nwhy-line\t1\tQuotes \" and ` and $(literal), café.\n"+
			"why-line\t2\tBackslashes \\\\n and \\\\t stay literal.\nwhy-line\t3\t\nwhy-line\t4\tA\\tB\\rC  ")
		r.equal(r.config("reviewwalkstep"), "2")
		r.review("status", "--why", "other file.txt").prints("Quotes \" and ` and $(literal), café.\nBackslashes \\n and \\t stay literal.\n\nA\tB\rC  ")
	})

	comments(t, "missing prose is explicit while ordinary status keeps its existing surface", func(r *commented) {
		r.start("walk")
		// The walkthrough itself is a changed unannotated file at the end.
		r.review("next").ok()
		r.equal(lines(r.review("next", "--porcelain").clean().stdout, "why"), "why\tabsent\t0")
		r.equal(lines(r.review("status", "--porcelain").clean().stdout, "why"), "")
	})

	prose("inline prose adds no parser or Git reads to the navigation reply", func(r *commented) {
		calls := r.trace("")
		res := r.direct("next", "--porcelain").clean()
		r.equal(calls(snapshotCall), 1)
		r.equal(calls(walkthroughCall), 1)
		r.equal(res.rows("why", 2), "present")
	})
}

func TestSaveState(t *testing.T) {
	inEveryLayout(t, "save porcelain equals the ordinary final reports in every layout", func(r *commented, mode string) {
		r.start(mode)
		r.add("local", "Private note preserved by Save.")
		if mode != "compare" {
			r.add("shared", "Shared preparation preserved by Save.")
		}
		r.refresh()
		local, shared := r.local, r.shared
		bodies := readIfAny(local) + readIfAny(shared)
		r.appendTo("sample.txt", "private edit\n")
		before := r.snapshot()
		res := r.review("--expect-state", r.token(), "save", "--porcelain").clean()
		if !strings.HasPrefix(res.stdout, "save-state\t1\nstatus\t2\n") || !strings.HasSuffix(res.stdout, "\nsave-state\tcomplete\n") {
			res.report("unexpected frame")
		}
		for _, report := range []string{"list", "config"} {
			var nested strings.Builder
			for line := range strings.Lines(res.stdout) {
				if row, found := strings.CutPrefix(line, report+"\t"); found {
					nested.WriteString(row)
				}
			}
			r.equal(nested.String(), r.review(report, "--porcelain").ok().stdout)
		}
		r.on("main")
		r.equal(r.git("status", "--porcelain"), "")
		r.reviewBranches(savedBranch)
		r.equal(readIfAny(local)+readIfAny(shared), bodies)
		r.review("continue", "feature/comments").ok()
		r.refresh()
		r.equal(r.local+"\n"+r.shared, local+"\n"+shared)
		r.equal(readIfAny(local)+readIfAny(shared), bodies)
		r.unchanged(before, "branch", "head", "index", "staged", "unstaged", "worktree")
	})

	commentsIn(t, "save without porcelain preserves human output and does no reporting", func(r *commented) {
		r.review("save").prints("saved review of feature/comments (whole-PR review) as review-saved/feature/comments; returned to main\nresume it with git review continue")
		r.on("main")
		r.reviewBranches(savedBranch)
	})

	comments(t, "save porcelain refuses invalid arguments and stale identity before effects", func(r *commented) {
		r.start("walk")
		token, before := r.token(), r.snapshot()
		r.review("save", "--porcelain", "unexpected").failsWith(1, "error: unexpected argument unexpected")
		r.unchanged(before)
		r.git("config", sessionBranch+"reviewwalkstep", "2")
		before = r.snapshot()
		r.review("--expect-state", token, "save", "--porcelain").fails(4, stateChanged)
		r.unchanged(before)
	})

	commentsIn(t, "a failed final report cannot turn a completed save into a failed mutation", func(r *commented) {
		r.trace(`if [ "$1" = for-each-ref ] && [ "$("$REAL_GIT" branch --show-current)" = main ]; then
	echo 'error: injected report failure' >&2
	exit 19
fi
`)
		res := r.direct("save", "--porcelain").ok()
		r.contains(res.stderr, "note: review saved; final state could not be read")
		r.lacks(res.stdout, "save-state\tcomplete")
		r.on("main")
		r.equal(r.git("status", "--porcelain"), "")
		r.reviewBranches(savedBranch)
	})
}

func TestContinueState(t *testing.T) {
	saved := func(name string, fn func(*commented)) {
		commentsIn(t, name, func(r *commented) { r.review("save").ok(); fn(r) })
	}
	resumed := func(r *commented, before snapshot) {
		r.Helper()
		r.on(reviewBranch)
		r.reviewBranches(reviewBranch)
		r.unchanged(before, "branch", "head", "index", "staged", "unstaged", "worktree")
	}

	for mode, name := range map[string]string{
		"whole":   "continue porcelain returns authoritative whole state and preserves private work",
		"step":    "continue porcelain returns authoritative step state and preserves private work",
		"walk":    "continue porcelain returns authoritative walk state and preserves private work",
		"compare": "continue porcelain retains compare endpoints and readonly state",
	} {
		comments(t, name, func(r *commented) {
			r.start(mode)
			r.add("local", "Keep private prose.")
			if mode != "compare" {
				r.add("shared", "Keep Shared prose.")
			}
			r.refresh()
			local, shared := readIfAny(r.local), readIfAny(r.shared)
			r.appendTo("sample.txt", "private code edit\n")
			status, before := r.review("status", "--porcelain").ok().stdout, r.snapshot()
			r.review("save").ok()
			res := r.review("--expect-state", r.continueToken(), "continue", "--porcelain", "feature/comments").clean()
			state, framed := strings.CutPrefix(res.stdout, "continue-state\t1\n")
			state, complete := strings.CutSuffix(state, "continue-state\tcomplete\n")
			if !framed || !complete {
				res.report("unexpected frame")
			}
			r.equal(state, r.review("status", "--porcelain").ok().stdout)
			// Only the token is another one, because the branch was created again.
			r.equal(res.rows("comparison"), lines(status, "comparison\t"))
			r.equal(res.count("readonly"), strings.Count(status, "\nreadonly\n"))
			r.file(r.local, local)
			r.equal(readIfAny(r.shared), shared)
			resumed(r, before)
		})
	}

	comments(t, "continue capability and guard are additive list records only with saved reviews", func(r *commented) {
		r.review("list", "--porcelain").prints("")
		r.start("whole")
		r.review("save").ok()
		res := r.review("list", "--porcelain").ok()
		r.equal(strings.Count("\n"+res.stdout, "\ncapability\tcontinue-state\n"), 1)
		r.equal(res.count("continue-guard"), 1)
		r.equal(r.review("status", "--porcelain").exits(2).stdout, "")
		res = r.review("continue", "feature/comments").ok()
		r.startsWithText(res.stdout, "resumed review of feature/comments ")
		r.lacks(res.stdout, "continue-state")
	})

	saved("a tag with the name of the saved review does not hide its metadata", func(r *commented) {
		r.git("tag", savedBranch, "main")
		r.contains("\n"+r.review("list", "--porcelain").ok().rows("branch", 3, 2, 5)+"\n", "\n1\t"+savedBranch+"\t0\n")
		r.review("continue", "feature/comments").ok()
	})

	for name, change := range map[string]func(*commented){
		"a changed checkout":     func(r *commented) { r.git("switch", "--quiet", "-c", "other-main") },
		"a changed current HEAD": func(r *commented) { r.git("commit", "--quiet", "--allow-empty", "-m", "Current branch moved") },
		"a changed saved ref":    func(r *commented) { r.git("update-ref", "refs/heads/"+savedBranch, r.base) },
		"changed saved metadata": func(r *commented) { r.git("config", "branch."+savedBranch+".reviewreadonly", "1") },
	} {
		saved("continue rejects "+name+" before any effect", func(r *commented) {
			token := r.continueToken()
			change(r)
			before := r.snapshot()
			r.review("--expect-state", token, "continue", "--porcelain", "feature/comments").fails(4, stateChanged)
			r.unchanged(before)
		})
	}

	saved("continue inventory guards distinguish gitdirs with the same checkout and saved refs", func(r *commented) {
		r.git("switch", "--quiet", "--detach", "HEAD")
		linked := r.at(r.tmp + "/linked")
		r.git("worktree", "add", "--quiet", "--detach", linked.dir, "HEAD")
		token := r.continueToken()
		if linked.continueToken() == token {
			r.Fatal("both checkouts have the same guard")
		}
		before := r.snapshot()
		linked.review("--expect-state", token, "continue", "--porcelain", "feature/comments").fails(4, stateChanged)
		r.unchanged(before)
	})

	for name, fault := range map[string]string{
		"continue final reporting failure does not turn a completed resume into a retry": "exit 7",
		"continue final report never publishes a review with missing source metadata":    `"$REAL_GIT" config --unset branch.review/feature/comments.reviewsource`,
	} {
		commentsIn(t, name, func(r *commented) {
			r.appendTo("sample.txt", "private code edit\n")
			before := r.snapshot()
			r.review("save").ok()
			token := r.continueToken()
			r.trace(`if [ "${1:-}" = config ] && [ "${2:-}" = --null ] &&
	! "$REAL_GIT" show-ref --verify --quiet refs/heads/review-saved/feature/comments; then
	` + fault + `
fi
`)
			res := r.direct("--expect-state", token, "continue", "--porcelain", "feature/comments").ok()
			r.equal(res.err(), "note: review resumed; final state could not be read")
			r.lacks(res.stdout, "continue-state\tcomplete")
			resumed(r, before)
		})
	}
}

func TestPerformance(t *testing.T) {
	comments(t, "walk status reads branch config walkthrough and range once without changing Git", func(r *commented) {
		r.start("walk")
		before := r.snapshot()
		calls := r.trace("")
		r.equal(r.direct("status", "--porcelain").clean().count("entry"), 3)
		r.equal(calls(`config `), 1)
		r.equal(calls(walkthroughCall), 1)
		r.equal(calls(rangeCall), 1)
		r.unchanged(before)
	})

	commentsIn(t, "comments status batches config while retaining the active capture guard", func(r *commented) {
		calls := r.trace("")
		r.equal(r.direct("comments", "status", "--porcelain").clean().count("comments-capture"), 1)
		r.equal(calls(`config `), 1)
	})

	comments(t, "isolated start skips path transfers and batches comment session reads", func(r *commented) {
		r.setenv("XDG_STATE_HOME", r.tmp+"/state")
		r.appendTo("sample.txt", "developer edit\n")
		calls := r.trace("")
		res := r.direct("start", "--isolated", "--offline", "--step", "feature/comments").clean()
		review := r.at(res.rows("review-checkout", 2))
		r.equal(calls(snapshotCall), 2)
		r.equal(calls(`-c diff\.relative=false diff .*--diff-filter=AD`), 0)
		r.equal(review.git("write-tree"), r.git("rev-parse", r.tip+"^{tree}"))
		review.on(reviewBranch)
		r.equal(r.git("rev-parse", "HEAD"), r.base)
		r.file("sample.txt", "first\nsecond\nthird\ndeveloper edit\n")
		review.add("local", "Still ready at launch.")
	})

	comments(t, "cursor navigation snapshots config once and invalidates it before writing", func(r *commented) {
		r.start("walk")
		before := r.snapshot()
		calls := r.trace("")
		r.direct("next").clean()
		r.equal(calls(snapshotCall), 1)
		r.equal(calls(`config `), 2)
		r.equal(r.config("reviewwalkstep"), "2")
		r.unchanged(before, "branch", "head", "refs", "raw-index", "worktree")
		r.direct("prev").clean()
		r.equal(r.config("reviewwalkstep"), "1")
	})

	comments(t, "walk snapshots are refreshed across commands and keep reviewer draft precedence", func(r *commented) {
		r.start("walk")
		draft := r.git("rev-parse", "--absolute-git-dir") + "/review-walkthrough/feature/comments.md"
		for _, body := range []string{"First draft body.", "Changed draft body."} {
			r.write(draft, "# Reading order\n\n## 1. sample.txt\n\n"+body+"\n\n## 2. other file.txt\n\nOther.\n")
			r.review("status", "--why", "sample.txt").prints(body)
		}
		r.write(draft, " \t\n")
		r.review("status", "--why", "sample.txt").prints("Read the changed line.")
	})

	comments(t, "finish does not create a process per ignored directory", func(r *commented) {
		ignore := func(from, to int) {
			r.Helper()
			for i := from; i <= to; i++ {
				r.write(fmt.Sprintf("ignored/d%d/file", i), "")
			}
		}
		r.write(".git/info/exclude", "ignored/\n")
		r.start("whole")
		r.appendTo("sample.txt", "reviewer edit\n")
		ignore(1, 20)
		calls := r.trace("")
		r.direct("finish").ok()
		few := calls("")
		r.direct("finish", "--abort").ok()
		ignore(21, 420)
		before := calls("")
		r.direct("finish").ok()
		// Windows pays about 15 ms per process: 400 directories must not add
		// hundreds of them to every guarded checkout.
		if many := calls("") - before; few < 5 || many >= few+40 {
			r.Fatalf("git processes: %d with 20 ignored directories, %d with 420", few, many)
		}
	})
}

func TestClosePerformance(t *testing.T) {
	// Every custody check must read the metadata again once its lock is held, but
	// how many snapshots a verb needs is up to the implementation. So the faults
	// are timed by what is on disk when a snapshot is requested, not by its order:
	//   fail     every snapshot fails
	//   locked   the first one under the custody lock fails
	//   owner    the owner changed just before that one
	//   claimed  the destination is claimed under the lock, after the checks made
	//            on taking it and at the latest with the new manifest prepared
	watch := func(r *commented, fault, source string) (calls func(string) int, hit func()) {
		r.Helper()
		r.setenv("FAULT", fault)
		r.setenv("SOURCE", source)
		r.setenv("COMMENTS", r.git("rev-parse", "--absolute-git-dir")+"/review-comments")
		r.setenv("LOCKED", r.tmp+"/locked")
		r.setenv("HIT", r.tmp+"/close.hit")
		r.write(r.tmp+"/locked", "")
		calls = r.trace(`if [ "${1:-}" = config ] && [ "${2:-}" = --null ]; then
	if [ "$FAULT" = fail ]; then exit 7; fi
	for lock in "$COMMENTS"/locks/*.lock; do
		if [ ! -d "$lock" ]; then continue; fi
		printf 'read\n' >>"$LOCKED"
		n=$(($(wc -l <"$LOCKED")))
		if [ "$FAULT" = locked ] && [ "$n" -eq 1 ]; then printf 'hit\n' >"$HIT"; exit 7; fi
		if [ "$FAULT" = owner ] && [ "$n" -eq 1 ]; then
			"$REAL_GIT" config "branch.$SOURCE.reviewcommentsowner" another-gitdir
			printf 'hit\n' >"$HIT"
		fi
		if [ "$FAULT" = claimed ] && [ ! -e "$HIT" ]; then
			prepared=0
			for candidate in "$COMMENTS"/sessions/*/manifest.candidate.*; do
				if [ -e "$candidate" ]; then prepared=1; fi
			done
			if [ "$n" -eq 3 ] || [ "$prepared" -eq 1 ]; then
				"$REAL_GIT" config branch.review-saved/feature/comments.reviewcommentssession bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
				printf 'hit\n' >"$HIT"
			fi
		fi
		break
	done
fi
`)
		return calls, func() { r.Helper(); r.file(r.tmp+"/close.hit", "hit\n") }
	}
	// Metadata is read in whole snapshots: never more than the budget, and at
	// least one of them with the custody lock held. No single keys.
	budget := func(r *commented, calls func(string) int, limit int) {
		r.Helper()
		if total := calls(snapshotCall); total > limit {
			r.Fatalf("%d metadata snapshots, expected at most %d", total, limit)
		}
		if r.read(r.tmp+"/locked") == "" {
			r.Fatal("no metadata snapshot under the custody lock")
		}
	}
	walking := func(name string, fn func(r *commented, token string)) {
		comments(t, name, func(r *commented) {
			r.start("walk")
			r.add("local", "Keep this prose.")
			r.refresh()
			fn(r, r.token())
		})
	}
	// kept: the review is still open, with its prose.
	kept := func(r *commented, before snapshot, branch string) {
		r.Helper()
		r.reviewBranches(branch)
		r.unchanged(before, "branch", "head", "refs", "index", "staged", "unstaged", "worktree")
		r.contains(r.read(r.local), "\nKeep this prose.\n")
	}

	walking("guarded save batches metadata reads and retains the complete review", func(r *commented, token string) {
		body := r.read(r.local)
		calls, _ := watch(r, "", "")
		r.direct("--expect-state", token, "save").clean()
		// The sixth snapshot is the fresh custody check immediately before
		// publishing the transfer manifest.
		budget(r, calls, 6)
		r.equal(calls(`config branch\.review/feature/comments\.`), 0)
		r.equal(calls(`merge-base`), 0)
		r.on("main")
		r.reviewBranches(savedBranch)
		r.file(r.local, body)
		r.review("continue", "feature/comments").ok()
		r.equal(r.config("reviewwalkstep"), "1")
		r.file(r.local, body)
	})

	cancels := func(r *commented, token string) {
		r.Helper()
		calls, _ := watch(r, "", "")
		r.direct("--expect-state", token, "abort").clean()
		budget(r, calls, 4)
		r.equal(calls(`config branch\.review/feature/comments\.`), 0)
		r.on("main")
		r.reviewBranches()
		r.equal(r.git("status", "--porcelain"), "")
	}
	walking("guarded cancel batches metadata without removing custody rechecks: with a note", cancels)
	// Without notes there is no context, and the lock is that of the session.
	comments(t, "guarded cancel batches metadata without removing custody rechecks: without notes", func(r *commented) {
		r.start("walk")
		r.tryGit("config", sessionBranch+"reviewcommentscontext").exits(1)
		cancels(r, r.token())
	})

	for verb, name := range map[string]string{"save": "save", "abort": "cancel"} {
		walking(name+" rereads ownership after acquiring its lock", func(r *commented, token string) {
			before := r.snapshot()
			_, hit := watch(r, "owner", reviewBranch)
			res := r.direct("--expect-state", token, verb)
			hit()
			res.fails(1, foreignGitdir)
			kept(r, before, reviewBranch)
		})
	}

	walking("save refuses a destination claimed after its first custody preflight", func(r *commented, token string) {
		before := r.snapshot()
		_, hit := watch(r, "claimed", "")
		res := r.direct("--expect-state", token, "save")
		hit()
		res.fails(1, "error: another comments session owns the destination")
		kept(r, before, reviewBranch)
		r.equal(lines(r.read(path.Dir(r.local)+"/manifest"), "custodian\t"), "custodian\t"+reviewBranch)
		r.equal(r.git("config", "branch."+savedBranch+".reviewcommentssession"), "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	})

	walking("a failed post-lock snapshot keeps the active review and its prose", func(r *commented, token string) {
		before := r.snapshot()
		_, hit := watch(r, "locked", "")
		res := r.direct("--expect-state", token, "save")
		hit()
		res.fails(1, unreadable)
		kept(r, before, reviewBranch)
	})

	walking("a failed close snapshot rejects the operation without changing Git", func(r *commented, token string) {
		before := r.snapshot()
		watch(r, "fail", "")
		for _, verb := range []string{"save", "abort"} {
			r.direct("--expect-state", token, verb).fails(1, unreadable)
		}
		r.unchanged(before)
	})

	for _, c := range []struct {
		mode, name string
		limit      int
	}{
		{"whole", "whole continue batches metadata and preserves code and both preparations", 5},
		{"step", "step continue batches metadata and preserves code and both preparations", 5},
		{"walk", "walk continue reloads restored cursor metadata before reporting", 6},
	} {
		comments(t, c.name, func(r *commented) {
			r.start(c.mode)
			r.add("local", "Private prose survives resume.")
			r.add("shared", "Shared preparation survives resume.")
			r.refresh()
			local, shared := r.read(r.local), r.read(r.shared)
			r.appendTo("sample.txt", "private code edit\n")
			before := r.snapshot()
			r.review("save").ok()
			calls, _ := watch(r, "", "")
			r.direct("continue", "feature/comments").clean()
			r.reviewBranches(reviewBranch)
			r.equal(calls(`config branch\.review-saved/feature/comments\.\S+$`), 0)
			budget(r, calls, c.limit)
			r.file(r.local, local)
			r.file(r.shared, shared)
			r.unchanged(before, "branch", "head", "index", "staged", "unstaged", "worktree")
		})
	}

	commentsIn(t, "continue rereads saved ownership after acquiring its lock", func(r *commented) {
		r.add("local", "Keep this prose.")
		r.refresh()
		r.review("save").ok()
		before := r.snapshot()
		_, hit := watch(r, "owner", savedBranch)
		res := r.direct("continue", "feature/comments")
		hit()
		res.fails(1, foreignGitdir)
		kept(r, before, savedBranch)
	})

	commentsIn(t, "continue stops on a failed post-lock metadata snapshot", func(r *commented) {
		r.review("save").ok()
		before := r.snapshot()
		_, hit := watch(r, "locked", "")
		res := r.direct("continue", "feature/comments")
		hit()
		res.fails(1, unreadable)
		r.reviewBranches(savedBranch)
		r.unchanged(before, "branch", "head", "refs", "index", "staged", "unstaged", "worktree")
	})
}

const (
	// What a git process does when its turn comes: end well and leave a signal
	// for the command, or fail as it does with a lock or a full disk.
	interruption = `code=0
	"$REAL_GIT" "$@" || code=$?
	kill -TERM "$PPID"
	exit "$code"`
	failure = `echo "fatal: ` + injectedFailure + `" >&2
	exit 128`
)

// atGit runs the binary with this in the place of its nth git, and returns the
// arguments of that one: nothing if there were fewer.
func (r *commented) atGit(n int, event string, args ...string) (*result, string) {
	r.Helper()
	count := r.tmp + "/count"
	r.write(count, "0\n")
	r.remove(count + ".hit")
	wrapped := r.at(r.dir)
	wrapped.setenv("COUNT", count)
	wrapped.setenv("EVENT_AT", strconv.Itoa(n))
	wrapped.wrapGit(`n=$(($(cat "$COUNT") + 1))
echo "$n" >"$COUNT"
if [ "$n" -eq "$EVENT_AT" ]; then
	echo "$*" >"$COUNT.hit"
	` + event + `
fi
exec "$REAL_GIT" "$@"
`)
	res := wrapped.direct(args...)
	if !r.has(count + ".hit") {
		return res, ""
	}
	return res, strings.TrimSpace(r.read(count + ".hit"))
}

// everyGit runs a command once for each of its git processes, with the event in
// that one, always from an identical copy of the repository. Whatever the point,
// nothing may stay locked. check gets what the command answered.
func everyGit(t *testing.T, name, event string, prepare func(*commented), args []string, check func(*commented, *result)) {
	t.Helper()
	comments(t, name, func(r *commented) {
		r.log.off = "how many processes there are depends on the version of Git"
		prepare(r)
		kept, stopped := r.tmp+"/kept", 0
		if err := os.CopyFS(kept, os.DirFS(r.work)); err != nil {
			r.Fatal(err)
		}
		for n := 1; ; n++ {
			// The repository keeps its path: reviews record absolute ones.
			r.remove(r.work)
			if err := os.CopyFS(r.work, os.DirFS(kept)); err != nil {
				r.Fatal(err)
			}
			res, at := r.atGit(n, event, args...)
			if at == "" {
				break
			}
			r.Logf("git process %d: %s\nexit %d\n%s%s", n, at, res.status, res.stdout, res.stderr)
			if res.status != 0 {
				stopped++
			}
			left := regexp.MustCompile(`(?m)^.*(\.lock|index\.review[^/"]*|workspace-edits[^/"]*|\.tmp\.[^/"]*|\.gone\.[^/"]*)".*$`)
			r.equal(strings.Join(left.FindAllString(inventory(r.work+"/.git"), -1), "\n"), "")
			check(r, res)
		}
		if stopped == 0 {
			r.Fatal("no event stopped the command")
		}
	})
}

// What the tests of everyGit prepare, and look for afterwards.

func (r *commented) onReview() bool {
	r.Helper()
	return r.git("symbolic-ref", "--short", "HEAD") == reviewBranch
}

func (r *commented) hasBranch(name string) bool {
	r.Helper()
	return r.tryGit("rev-parse", "-q", "--verify", "refs/heads/"+name).status == 0
}

func (r *commented) notes() string { r.Helper(); r.refresh(); return r.read(r.local) }

// noted opens a review with a note, and edited also has an edit.
func (r *commented) noted() {
	r.Helper()
	r.start("whole")
	r.add("local", "Keep this note.")
	r.write(r.tmp+"/note", r.notes())
	r.contains(r.notes(), "\nKeep this note.\n")
}

func (r *commented) edited() { r.Helper(); r.noted(); r.appendTo("sample.txt", "review edit\n") }

func (r *commented) sameNotes() { r.Helper(); r.equal(r.notes(), r.read(r.tmp+"/note")) }

func (r *commented) sameEdit() {
	r.Helper()
	r.equal(r.read("sample.txt"), r.git("show", "feature/comments:sample.txt")+"\nreview edit\n")
}

func (r *commented) intact() { r.Helper(); r.sameEdit(); r.sameNotes() }

// Ctrl+C and SIGTERM. Every verb that writes is interrupted at each of its git
// processes, right after it, which is when a pending signal has to be handled. The
// review must be usable: either the operation did not happen and can be run again,
// or it is complete.
func TestSignals(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("TerminateProcess cannot be handled")
	}
	saying := func(name string, prepare func(*commented), args []string, check func(*commented, *result)) {
		everyGit(t, name, interruption, prepare, args, func(r *commented, res *result) {
			if res.status != 0 {
				res.exits(143)
			}
			check(r, res)
		})
	}
	sweep := func(name string, prepare func(*commented), args []string, check func(*commented)) {
		saying(name, prepare, args, func(r *commented, _ *result) { check(r) })
	}
	nothing := func(*commented) {}
	onReview := (*commented).onReview
	notes := (*commented).notes
	noted, edited := (*commented).noted, (*commented).edited
	sameNotes, sameEdit, intact := (*commented).sameNotes, (*commented).sameEdit, (*commented).intact

	for _, c := range []struct {
		name string
		args []string
	}{
		{"start", []string{"start", "--offline", "--no-walk", "feature/comments"}},
		{"start --step", []string{"start", "--offline", "--step", "feature/comments"}},
		{"compare", []string{"compare", "--no-walk", "main", "feature/comments"}},
	} {
		sweep(c.name+" interrupted at any git process opens the review or leaves none", nothing, c.args, func(r *commented) {
			if onReview(r) {
				if c.name != "compare" {
					r.equal(r.staged(), "other file.txt\nsample.txt")
				}
				r.review("abort").ok()
				return
			}
			r.on("main")
			r.equal(r.git("status", "--porcelain"), "")
			r.equal(r.git("for-each-ref", "--format=%(refname)", "refs/heads/review", "refs/heads/review-saved"), "")
			r.review(c.args...).ok()
		})
	}

	saying("save interrupted at any git process keeps the edits and the note", edited, []string{"save"}, func(r *commented, res *result) {
		if onReview(r) {
			intact(r)
			// A reserved copy may stay; the open review is the one that counts.
			if r.hasBranch(savedBranch) {
				res.says("error: saving feature/comments stopped after reserving " + savedBranch + "; the original review was kept\n")
				r.review("forget", "--saved", "feature/comments").ok()
				intact(r)
			}
			r.review("save").ok()
		}
		r.on("main")
		r.review("continue", "feature/comments").ok()
		intact(r)
	})

	sweep("continue interrupted at any git process keeps the edits and the note", func(r *commented) {
		edited(r)
		r.review("save").ok()
	}, []string{"continue", "feature/comments"}, func(r *commented) {
		if !onReview(r) {
			r.on("main")
			r.review("continue", "feature/comments").ok()
		}
		intact(r)
	})

	reopen := func(r *commented) {
		r.Helper()
		if !onReview(r) || r.tryGit("config", sessionBranch+"reviewundohead").status == 0 {
			r.review("finish", "--abort").ok()
		}
		r.on(reviewBranch)
		intact(r)
		r.review("finish").ok()
		sameEdit(r)
	}
	saying("finish interrupted at any git process can be undone with the edits intact", edited, []string{"finish"}, func(r *commented, res *result) {
		started := r.tryGit("config", sessionBranch+"reviewundohead").status == 0
		if ended := r.tryGit("config", sessionBranch+"reviewundoouthead").status == 0; started && !ended {
			res.says("note: finish was interrupted; the undo point is recorded — recover with: git review finish --abort\n")
		}
		reopen(r)
	})
	sweep("finish --abort interrupted at any git process returns to the review on retry", func(r *commented) {
		edited(r)
		r.review("finish").ok()
	}, []string{"finish", "--abort"}, reopen)

	sweep("abort interrupted at any git process leaves the review or removes it whole", noted, []string{"abort"}, func(r *commented) {
		if onReview(r) {
			sameNotes(r)
			r.review("abort").ok()
		}
		r.on("main")
		r.start("whole")
	})

	sweep("clean interrupted at any git process leaves the review or removes it whole", func(r *commented) {
		edited(r)
		r.review("finish").ok()
		r.git("commit", "--quiet", "-am", "apply review")
		r.git("switch", "--quiet", "main")
	}, []string{"clean", "feature/comments"}, func(r *commented) {
		review := []string{"rev-parse", "-q", "--verify", "refs/heads/" + reviewBranch}
		if r.tryGit(review...).status == 0 {
			r.review("clean", "feature/comments").ok()
		}
		r.tryGit(review...).exits(1)
	})

	sweep("comments add interrupted at any git process writes the whole note or nothing", edited,
		[]string{"comments", "add", "--document", "local", "--text", "Second note."}, func(r *commented) {
			body, before := notes(r), r.read(r.tmp+"/note")
			if body == before {
				r.add("local", "Second note.")
				body = notes(r)
			}
			r.startsWithText(body, before)
			r.equal(strings.Count(body, "Second note."), 1)
		})

	commentsIn(t, "Ctrl+C ends a command that has nothing to undo", func(r *commented) {
		res, _ := r.atGit(1, interruption, "status", "--porcelain")
		res.exits(143)
	})
}

// startsWithText is startsWith for a text that is not a file.
func (r *repo) startsWithText(text, want string) {
	r.Helper()
	if !strings.HasPrefix(text, want) {
		r.Fatalf("got:\n%s\nand should start with:\n%s", text, want)
	}
}
