package suite

import (
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// A repository with a remote and pull requests, as most people have it: the
// default branch is develop, and each PR is pushed and also a local branch.

// project is a template whose build starts in an empty develop with its remote, or
// without any if it has no name.
func project(remote string, build func(*repo)) *template {
	return &template{build: func(r *repo) {
		r.mkdir(r.work)
		for _, setting := range [][2]string{
			{"user.name", "tester"}, {"user.email", "t@example.com"},
			{"core.autocrlf", "false"}, {"init.defaultBranch", "develop"},
		} {
			r.git("config", "--global", setting[0], setting[1])
		}
		if remote != "" {
			r.git("init", "--quiet", "--bare", r.tmp+"/"+remote+".git")
			r.at(r.tmp+"/"+remote+".git").git("symbolic-ref", "HEAD", "refs/heads/develop")
		}
		r.git("init", "--quiet")
		r.git("symbolic-ref", "HEAD", "refs/heads/develop")
		if remote != "" {
			r.git("remote", "add", remote, r.tmp+"/"+remote+".git")
		}
		r.git("config", "reviewworkflow.base", "develop")
		build(r)
		if r.git("symbolic-ref", "--short", "HEAD") != "develop" {
			r.git("switch", "--quiet", "develop")
		}
	}}
}

// commit writes the files, given as path and body, and records everything.
func (r *repo) commit(message string, files ...string) {
	r.Helper()
	for i := 0; i < len(files); i += 2 {
		r.write(files[i], files[i+1])
	}
	r.git("add", "-A")
	r.git("commit", "--quiet", "-m", message)
}

// branch creates one from another and stands on it.
func (r *repo) branch(name, from string) { r.Helper(); r.git("switch", "--quiet", "-c", name, from) }

// push publishes the current branch, if the repository has where.
func (r *repo) push() {
	r.Helper()
	if remotes := strings.Fields(r.git("remote")); len(remotes) > 0 {
		r.git("push", "--quiet", "-u", remotes[0], "HEAD")
	}
}

// advance adds a commit to a branch that is published, and returns to develop.
func (r *repo) advance(branch, message string, files ...string) {
	r.Helper()
	r.git("switch", "--quiet", branch)
	r.commit(message, files...)
	r.push()
	r.git("switch", "--quiet", "develop")
}

// meta is one setting of the open review of a branch, or "" without it.
func (r *repo) meta(source, name string) string {
	r.Helper()
	return r.tryGit("config", "branch.review/"+source+"."+name).out()
}

// added are the lines that the index adds to HEAD.
func (r *repo) added() string {
	r.Helper()
	var added []string
	for line := range strings.Lines(r.git("diff", "--cached") + "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			added = append(added, strings.TrimSpace(line[1:]))
		}
	}
	return strings.Join(added, "\n")
}

const listSeparator = string(os.PathListSeparator)

// scratch is an empty directory outside any repository.
var scratch = &template{build: func(r *repo) { r.mkdir(r.work) }}

// needsFold skips a test of what an older Git cannot do. "review degrades
// gracefully when merge-tree is unavailable" is what happens there.
func (r *repo) needsFold() {
	r.Helper()
	if !strings.Contains(r.tryGit("merge-tree", "-h").all(), "--write-tree") {
		r.Skip("this Git has no merge-tree --write-tree")
	}
}

func TestRemote(t *testing.T) {
	// The review commands default to "origin" but can be pointed at any remote.
	// Here there is no "origin" at all, so a hardcoded one would fail loudly.
	upstream := project("upstream", func(r *repo) {
		r.git("config", "reviewworkflow.remote", "upstream")
		r.commit("base", "app.txt", "a\nb\nc\n")
		r.push()
		r.branch("feature/x", "develop")
		r.commit("pr1", "app.txt", "a\nB\nc\nd\n")
		r.push()
	})

	upstream.run(t, "review start reviews from the configured remote", func(r *repo) {
		r.git("branch", "-D", "feature/x")
		r.review("start", "feature/x").ok()
		r.on("review/feature/x")
		r.equal(r.added(), "B\nd")
	})
	upstream.run(t, "review start range message names the configured remote", func(r *repo) {
		r.review("start", "feature/x", "develop").ok().says("vs upstream/develop")
	})
	upstream.run(t, "review start error names the configured remote, not origin", func(r *repo) {
		before := r.snapshot()
		r.review("start", "nope/nope").refuses("upstream/nope/nope not found").omits("origin/")
		r.unchanged(before, "branch", "head", "index", "worktree", "config")
	})
	upstream.run(t, "review forget --delta --stale consults the configured remote", func(r *repo) {
		r.review("start", "feature/x").ok()
		r.git("config", "reviewworkflow.feature/x.reviewed")
		// The marker is stale once the remote branch is gone.
		r.git("push", "--quiet", "upstream", "--delete", "feature/x")
		r.review("forget", "--delta", "--stale").ok().says("upstream/feature/x no longer exists")
		r.tryGit("config", "reviewworkflow.feature/x.reviewed").exits(1)
	})
}

func TestUsage(t *testing.T) {
	// What runs before any Git state is touched.
	for _, c := range []struct{ name, command, usage string }{
		{"start --h", "start --h", "start"}, {"start -h", "start -h", "start"},
		{"walkthrough --h", "walkthrough --h", "walkthrough"}, {"walkthrough -h", "walkthrough -h", "walkthrough"},
		{"config --h", "config --h", "config"}, {"config -h", "config -h", "config"},
		{"next --h", "next --h", "next"}, {"prev --h", "prev --h", "prev"}, {"status --h", "status --h", "status"},
		{"preview --h", "preview --h", "preview"}, {"list --h", "list --h", "list"}, {"save --h", "save --h", "save"},
		{"continue --h", "continue --h", "continue"}, {"abort --h", "abort --h", "abort"}, {"finish --h", "finish --h", "finish"},
		{"clean --h", "clean --h", "clean"}, {"forget --delta --h", "forget --delta --h", "forget"}, {"forget --saved --h", "forget --saved --h", "forget"},
	} {
		scratch.run(t, "review "+c.name+" prints usage and exits 0", func(r *repo) {
			r.startsWithText(r.review(strings.Fields(c.command)...).clean().stdout, "usage: git review "+c.usage)
		})
	}

	for _, c := range []struct{ name, command, says, omits string }{
		{"review workspace is not a command", "workspace open ../out", "error: 'workspace' is not a git review command. See 'git review -h'.\n", "usage:"},
		{"review start --workspace is an unknown option and does not consume the directory", "start --workspace ../out", "error: unknown option --workspace\nusage: git review start", "open an isolated review in a new directory"},
		{"review compare --workspace is an unknown option", "compare --workspace ../out", "error: unknown option --workspace\nusage: git review compare", ""},
		{"review walkthrough with no subcommand prints usage and exits 1", "walkthrough", "usage: git review walkthrough", ""},
		{"review walkthrough rejects an unknown subcommand", "walkthrough bogus", "error: unknown subcommand", ""},
		{"review walkthrough rejects an unknown option", "walkthrough --bogus", "error: unknown option --bogus", ""},
		// No branch means the current one, so this gets as far as the repository.
		{"review start with no branch is accepted and proceeds to the git-repo check", "start", "not a git repository", "usage: git review start"},
		{"review status outside a git repository fails with a repo error, not a review error", "status", "not a git repository", "review/"},
		{"review config rejects an unknown option", "config --bogus", "error: unknown option --bogus", ""},
		{"review config rejects a third positional argument", "config base main extra", "error: unexpected argument", ""},
		{"review start rejects an unknown option", "start --bogus", "error: unknown option --bogus", ""},
		{"review start rejects a third positional argument", "start feature/x develop extra", "error: unexpected argument extra", ""},
		{"review start --from without a commit fails", "start feature/x --from", "error: --from requires a commit", ""},
		{"review next rejects an unexpected argument", "next bogus", "error: unexpected argument bogus", ""},
		{"review next rejects a dash-leading argument", "next --foo", "error: unexpected argument --foo", ""},
		{"review prev rejects an unexpected argument", "prev bogus", "error: unexpected argument bogus", ""},
		{"review status rejects an unexpected argument", "status bogus", "error: unexpected argument bogus", ""},
		{"review preview rejects an unexpected argument", "preview bogus", "error: unexpected argument bogus", ""},
		{"review abort rejects an unexpected argument", "abort bogus", "error: unexpected argument bogus", ""},
		{"review save rejects an unexpected argument", "save bogus", "error: unexpected argument bogus", ""},
		{"review continue rejects an unknown option", "continue --bogus", "error: unknown option --bogus", ""},
		{"review finish rejects an unknown option", "finish --bogus", "error: unknown option --bogus", ""},
		{"review clean rejects an unknown option", "clean --bogus", "error: unknown option --bogus", ""},
		{"review clean rejects a second positional argument", "clean feature/x extra", "error: unexpected argument extra", ""},
		{"review forget --delta rejects an unknown option", "forget --delta --bogus", "error: unknown option --bogus", ""},
		{"review forget --delta with no target prints usage and exits 1", "forget --delta", "usage: git review forget", ""},
		{"review forget --saved rejects an unknown option", "forget --saved --bogus", "error: unknown option --bogus", ""},
		{"review forget --saved with no target prints usage and exits 1", "forget --saved", "usage: git review forget", ""},
	} {
		scratch.run(t, c.name, func(r *repo) {
			res := r.review(strings.Fields(c.command)...).refuses(c.says)
			if c.omits != "" {
				res.omits(c.omits)
			}
			r.equal(r.names("."), "")
			r.absent(r.tmp + "/out")
		})
	}
}

func TestDispatcher(t *testing.T) {
	const help = "git review workflow"
	scratch.run(t, "dispatcher: no arguments prints help and exits 0", func(r *repo) {
		r.contains(r.direct().clean().stdout, help)
	})
	scratch.run(t, "dispatcher: -h and --h both print help and exit 0", func(r *repo) {
		want := r.direct().clean().stdout
		r.equal(r.direct("-h").clean().stdout, want)
		r.equal(r.direct("--h").clean().stdout, want)
	})
	for flag, name := range map[string]string{"--version": "--version", "-V": "-V"} {
		scratch.run(t, "dispatcher: "+name+" prints exactly VERSION and exits 0", func(r *repo) {
			r.direct(flag).prints(version)
		})
	}
	scratch.run(t, "dispatcher: -h after the verb is the help of the verb, also through git", func(r *repo) {
		for verb := range strings.FieldsSeq("start compare walkthrough status list preview next prev finish save continue abort clean forget comments config ui doctor") {
			r.contains(r.review(verb, "-h").clean().stdout, "git review "+verb)
		}
	})
	scratch.run(t, "dispatcher: the exit code of a verb reaches git", func(r *repo) {
		r.review("next", "--no-such-option").exits(1)
		r.git("init", "--quiet", "repo")
		// Outside a review, which is another code.
		inside := r.at("repo")
		inside.review("status", "--porcelain").exits(2)
		inside.direct("status", "--porcelain").exits(2)
	})
	for name, verb := range map[string]string{
		"dispatcher: unknown verb errors, names the verb, suggests -h, exits non-zero": "frobnicate",
		"dispatcher: unknown verb writes only to stderr, nothing to stdout":            "status2",
		"dispatcher: no abbreviation - a verb prefix is not resolved":                  "stat",
		"dispatcher: rejects a verb containing a path separator":                       "../bin/status",
		"dispatcher: rejects a dot-path verb":                                          "..",
	} {
		scratch.run(t, name, func(r *repo) {
			r.direct(verb).fails(1, "error: '"+verb+"' is not a git review command. See 'git review -h'.")
		})
	}
}

func TestDoctor(t *testing.T) {
	// git review doctor lists every git-review that git can find, in its order.
	// The other copies are shell stubs that answer --version.
	doctor := func(name string, fn func(r *repo, clean string)) {
		scratch.run(t, "doctor: "+name, func(r *repo) {
			// The PATH of this machine, which may have one of its own.
			var clean []string
			for dir := range strings.SplitSeq(r.getenv("PATH"), listSeparator) {
				if dir != "" && !r.has(dir+"/git-review") && !r.has(dir+"/git-review.exe") {
					clean = append(clean, dir)
				}
			}
			fn(r, strings.Join(clean, listSeparator))
		})
	}
	stub := func(r *repo, dir, version string) string {
		r.Helper()
		r.script(dir+"/git-review", "#!/bin/sh\necho "+version+"\n")
		return dir
	}
	path := func(r *repo, dirs ...string) { r.setenv("PATH", strings.Join(dirs, listSeparator)) }

	doctor("this binary alone on the PATH is fine, also through git", func(r *repo, clean string) {
		path(r, binDir, clean)
		r.direct("doctor").ok().says("git review runs this binary, and it is the only copy on the PATH.").omits("warning:")
		r.review("doctor").ok().says("it is the only copy on the PATH").omits("warning:")
	})
	doctor("another copy before this one runs instead, with its version", func(r *repo, clean string) {
		path(r, stub(r, r.tmp+"/old", "0.9.0"), binDir, clean)
		res := r.direct("doctor").exits(1).says("(0.9.0), not this binary.", "updating one install does not update the others", "remove the others:")
		r.contains(res.all(), "warning: git review runs ")
		r.contains(lines(res.all(), "  delete "), "git-review")
	})
	doctor("a copy after this one is shadowed, and this one runs", func(r *repo, clean string) {
		path(r, binDir, stub(r, r.tmp+"/later", "0.11.0"), clean)
		r.review("doctor").exits(1).says("0.11.0", "warning: only the first copy runs").omits("not this binary")
	})
	doctor("names the installer folder and its uninstaller", func(r *repo, clean string) {
		home := r.getenv("HOME")
		path(r, binDir, stub(r, home+"/.local/bin", "0.9.0"), clean)
		const release = "https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-uninstall"
		uninstall := "curl -fsSL " + release + ".sh | sh"
		if runtime.GOOS == "windows" {
			uninstall = "irm " + release + ".ps1 | iex"
		}
		r.log.own = map[string]string{regexp.QuoteMeta(uninstall): "<uninstall>"}
		res := r.review("doctor").exits(1).says("\n  " + uninstall + "\n")
		r.contains(res.all()[strings.Index(res.all()+"0.9.0", "0.9.0"):], "installer")
	})
	doctor("names an npm install and how to remove it", func(r *repo, clean string) {
		// The layout npm writes on Windows: a shim beside node_modules.
		prefix := stub(r, r.tmp+"/npm", "0.11.0")
		r.write(prefix+"/node_modules/git-review-workflow/npm/git-review", "#!/bin/sh\n")
		path(r, binDir, prefix, clean)
		res := r.review("doctor").exits(1).says("\n  npm uninstall -g git-review-workflow")
		r.contains(res.all()[strings.Index(res.all()+"0.11.0", "0.11.0"):], "npm")
	})
	doctor("no git-review on the PATH says so", func(r *repo, clean string) {
		path(r, clean)
		r.direct("doctor").exits(1).says("git finds no git-review on the PATH")
	})
	doctor("-h prints its usage and an extra argument is refused", func(r *repo, clean string) {
		path(r, binDir, clean)
		r.review("doctor", "-h").clean().says("usage: git review doctor")
		r.review("doctor", "--porcelain").refuses("unexpected argument --porcelain")
	})
}

func TestLegacyReject(t *testing.T) {
	// A review with a numeric reviewstep is from git-review 0.10. The verbs that
	// would operate it refuse without writing; abort, clean and forget --saved
	// discard it.
	const (
		opened    = "error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review "
		legacy    = opened + "abort"
		legacySav = opened + "forget --saved"
	)
	old := project("", func(r *repo) {
		r.commit("base", "a.txt", "a\n")
		r.branch("feature", "develop")
		r.commit("feature", "a.txt", "b\n")
	})
	inside := func(name string, fn func(*repo)) {
		old.run(t, name, func(r *repo) {
			r.review("start", "--offline", "--step", "feature", "develop").ok()
			r.git("config", "branch.review/feature.reviewstep", "1")
			fn(r)
		})
	}
	discarded := func(r *repo, branch string) {
		r.Helper()
		r.tryGit("show-ref", "--verify", "--quiet", "refs/heads/"+branch).exits(1)
		r.tryGit("config", "--get-regexp", `^branch\.`+branch+`\.`).exits(1)
	}

	inside("operating verbs reject a numeric reviewstep and write nothing", func(r *repo) {
		before := r.snapshot()
		for _, verb := range []string{"status", "status --porcelain", "status --why a.txt", "next", "prev", "save", "save --porcelain", "finish", "preview", "comments status"} {
			r.review(strings.Fields(verb)...).fails(1, legacy)
		}
		r.unchanged(before)
	})
	inside("list still names a numeric review", func(r *repo) { r.review("list").ok().says("* review/feature  step [1/1]  tip ") })
	inside("abort discards a numeric review and leaves the rest of the repo", func(r *repo) {
		r.git("config", "branch.review/feature.reviewnote", "keep-me-not")
		develop, feature := r.git("rev-parse", "develop"), r.git("rev-parse", "feature")
		r.review("abort").ok()
		r.on("develop")
		r.equal(r.git("rev-parse", "develop")+r.git("rev-parse", "feature"), develop+feature)
		r.equal(r.git("status", "--porcelain"), "")
		discarded(r, "review/feature")
	})
	inside("clean discards a numeric review", func(r *repo) {
		r.git("switch", "--quiet", "develop")
		r.review("clean", "feature").ok()
		discarded(r, "review/feature")
	})
	inside("a saved numeric review is rejected and forget --saved discards it", func(r *repo) {
		r.git("branch", "review-saved/feature")
		r.git("config", "branch.review-saved/feature.reviewstep", "1")
		r.git("config", "branch.review-saved/feature.reviewsource", "feature")
		r.git("switch", "--quiet", "review-saved/feature")
		r.review("status").fails(1, legacySav)
		r.git("switch", "--quiet", "develop")
		r.review("forget", "--saved", "feature").ok()
		discarded(r, "review-saved/feature")
		r.git("show-ref", "--verify", "--quiet", "refs/heads/review/feature")
	})
}

func TestBinary(t *testing.T) {
	// A patch that goes through a text variable loses NUL bytes and the final line
	// break. Each blob is compared whole.
	bytes := func(salt string) string {
		return "PNG\x00\x01\x02\xff\xfe\x80\x7f" + salt + "\x00\n\rTAIL"
	}
	images := project("origin", func(r *repo) {
		r.commit("base", "a.txt", "a1\n", "logo.bin", bytes("base"))
		r.push()
		r.branch("feature/x", "develop")
		r.commit("c1-touch-a", "a.txt", "a1\na2\n")
		r.commit("c2-touch-note", "note.txt", "n\n")
		r.push()
	})
	// edited opens the review and writes a binary file in it.
	edited := func(name, file string, args []string, fn func(r *repo, extracted func())) {
		images.run(t, name, func(r *repo) {
			r.review(append([]string{"start", "feature/x"}, args...)...).ok()
			r.write(file, bytes("EDITED"))
			fn(r, func() {
				r.Helper()
				r.equal(r.staged(), file)
				r.equal(r.git("rev-parse", ":"+file), blobID(bytes("EDITED")))
				r.file(file, bytes("EDITED"))
			})
		})
	}
	whole, step := []string{"develop"}, []string{"--step"}

	for name, file := range map[string]string{
		"finish (whole) extracts a newly added binary file byte-for-byte":     "img.bin",
		"finish (whole) extracts a *modification* of an existing binary file": "logo.bin",
	} {
		edited(name, file, whole, func(r *repo, extracted func()) {
			r.review("finish").ok()
			r.on("review-fixes/feature/x")
			extracted()
		})
	}
	edited("finish --onto-source (whole) extracts a binary file byte-for-byte", "img.bin", whole, func(r *repo, extracted func()) {
		r.review("finish", "--onto-source").ok()
		r.on("feature/x")
		extracted()
	})
	edited("save -> continue (whole) restores a binary edit, then finish extracts it", "img.bin", whole, func(r *repo, extracted func()) {
		r.review("save").ok()
		r.absent("img.bin")
		r.review("continue", "feature/x").ok()
		r.on("review/feature/x")
		r.file("img.bin", bytes("EDITED"))
		r.review("finish").ok()
		extracted()
	})
	edited("finish (step) replays a binary edit from the original checkout", "img.bin", step, func(r *repo, extracted func()) {
		r.review("next").ok()
		r.review("finish").ok()
		r.on("review-fixes/feature/x")
		extracted()
	})
	edited("step navigation leaves a binary edit unchanged", "img.bin", step, func(r *repo, _ func()) {
		for _, verb := range []string{"next", "prev"} {
			r.review(verb).ok()
			r.file("img.bin", bytes("EDITED"))
		}
	})
	edited("preview (step) shows a binary edit from the original checkout", "img.bin", step, func(r *repo, _ func()) {
		r.review("next").ok()
		r.review("preview", "--stat").ok().says("img.bin", "Bin ", "23 bytes").omits("overlap")
	})
}

// gitAtLeast is for what the Git of the tests may not have.
func (r *repo) gitAtLeast(major, minor int) bool {
	r.Helper()
	var a, b int
	if _, err := fmt.Sscanf(r.git("version"), "git version %d.%d", &a, &b); err != nil {
		r.Fatal(err)
	}
	return a > major || a == major && b >= minor
}
