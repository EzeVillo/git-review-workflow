package suite

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// completing has a branch only here, one only in the remote and one in both, and
// what each command leaves behind.
var completing = project("origin", func(r *repo) {
	r.commit("base", "app.txt", "a\n", "docs/guide.md", "g\n")
	r.push()
	r.git("tag", "v1.0")
	r.git("branch", "feature/here", "develop")
	for _, name := range []string{"feature/both", "feature/there", "feature/saved"} {
		r.branch(name, "develop")
		r.commit(name, "app.txt", name+"\n")
		r.push()
	}
	r.git("switch", "--quiet", "develop")
	r.git("branch", "--quiet", "-D", "feature/there")
	r.git("remote", "set-head", "origin", "develop")
})

// left leaves a saved review, one that is open, its corrections, and two drafts.
func (r *repo) left() {
	r.Helper()
	r.review("start", "feature/saved").ok()
	r.review("save").ok()
	r.review("start", "feature/both").ok()
	r.git("branch", "review-fixes/feature/fixed", "develop")
	r.review("walkthrough", "draft", "feature/there").ok()
	r.review("walkthrough", "draft", "--compare", "v1.0", "feature/both").ok()
}

func TestCompletion(t *testing.T) {
	tab := func(r *repo, words ...string) *result {
		r.Helper()
		return r.review(append([]string{"__complete", "bash"}, words...)...)
	}
	// comparison is the name of the draft of the comparison.
	comparison := func(r *repo) string {
		r.Helper()
		return lines(r.review("config", "--porcelain").ok().stdout, "draft\tcompare/")[len("draft\t"):][:len("compare/")+40]
	}

	completing.run(t, "completion: the branches of start are the ones to review, by the name that it takes", func(r *repo) {
		r.left()
		tab(r, "start", "").prints("develop\nfeature/both\nfeature/here\nfeature/saved\nfeature/there")
		// The name with the remote is for whoever is already typing it.
		tab(r, "start", "origin/").clean().says("feature/there\norigin/develop\norigin/feature/both\norigin/feature/saved\norigin/feature/there\n").omits("HEAD")
	})
	completing.run(t, "completion: the branches come from the configured remote", func(r *repo) {
		r.git("remote", "rename", "origin", "upstream")
		tab(r, "start", "").clean().omits("feature/there")
		r.git("config", "reviewworkflow.remote", "upstream")
		tab(r, "start", "").clean().says("feature/there\n")
	})
	completing.run(t, "completion: the base of start and both sides of compare take any revision", func(r *repo) {
		want := "develop\nfeature/both\nfeature/here\nfeature/saved\norigin/develop\norigin/feature/both\norigin/feature/saved\norigin/feature/there\nv1.0\nHEAD"
		tab(r, "start", "feature/both", "").prints(want)
		tab(r, "start", "--base", "").prints(want)
		tab(r, "start", "--from", "").prints(want)
		tab(r, "compare", "").prints(want)
		tab(r, "compare", "v1.0", "").prints(want)
		// With the range chosen there is no base to give, so what is left is options.
		tab(r, "start", "--delta", "feature/both", "").clean().says("--step\n").omits("develop", "--from\n", "--base")
		tab(r, "compare", "v1.0", "develop", "").clean().says("--step\n").omits("HEAD")
	})
	completing.run(t, "completion: each command offers what it can act on", func(r *repo) {
		r.left()
		id := comparison(r)
		for _, c := range []struct{ line, want string }{
			{"continue", "feature/saved"},
			{"clean", "feature/fixed\nfeature/both"},
			{"clean --keep-fixes", "feature/both"},
			{"clean --fixes-only", "feature/fixed"},
			{"forget --saved", "feature/saved"},
			{"forget --delta", "feature/saved\nfeature/both"},
			{"forget --draft", id + "\nfeature/there"},
			{"start --from-draft", "feature/there"},
			{"compare --draft", id},
			{"config", "base\nremote"},
			{"config --unset", "base\nremote"},
			{"config base", "develop\nfeature/both\nfeature/here\nfeature/saved\nfeature/there"},
			{"config remote", "origin"},
			{"config --porcelain", "develop\nfeature/both\nfeature/here\nfeature/saved\nfeature/there"},
			{"walkthrough", "init\nbuild\ndraft\nguide"},
			{"walkthrough draft", "develop\nfeature/both\nfeature/here\nfeature/saved\nfeature/there"},
			{"comments add --document", "local\nshared"},
			{"comments add --side", "base\nhead"},
			{"comments add --attach", ":files"},
			{"finish --workspace", ":dirs"},
		} {
			tab(r, append(strings.Fields(c.line), "")...).prints(c.want)
		}
	})
	completing.run(t, "completion: an option is not offered where the command would refuse it", func(r *repo) {
		for _, c := range []struct{ line, want string }{
			{"forget", "--delta\n--saved\n--draft\n--h"},
			{"forget --delta", "--all\n--stale\n--h"},
			{"forget --delta --stale", "--dry-run\n--h"},
			{"forget --draft", "--all\n--reviewed\n--dry-run\n--h"},
			{"finish --abort", "--force\n--h"},
			{"finish --resume", "--onto-source\n--workspace\n--h"},
			{"clean --fixes-only", "--h"},
			{"config", "--unset\n--porcelain\n--h"},
			{"start --step --offline --isolated --delta", "--from-draft\n--h"},
			{"comments delete --document local", "--context\n--entry\n--expect-context\n--expect-document\n--help"},
		} {
			tab(r, append(strings.Fields(c.line), "-")...).prints(c.want)
		}
		// This one repeats.
		tab(r, "comments", "add", "--attach", "a.png", "--").clean().says("--attach\n")
		// After -- everything is a name.
		tab(r, "continue", "--", "-").prints("")
	})
	completing.run(t, "completion: every shell gets the same words, and two of them what each one does", func(r *repo) {
		r.review("__complete", "bash", "clean", "--k").prints("--keep-fixes\n--fixes-only\n--h")
		r.review("__complete", "zsh", "clean", "--k").prints("--keep-fixes:leave review-fixes/<branch>\n--fixes-only:delete only review-fixes/<branch>\n--h:show help")
		r.review("__complete", "fish", "clean", "--k").prints("--keep-fixes\tleave review-fixes/<branch>\n--fixes-only\tdelete only review-fixes/<branch>\n--h\tshow help")
		r.review("__complete", "fish", "").clean().says("start\tstage a PR diff on a new review/<branch> branch\n")
	})
	completing.run(t, "completion: it changes nothing", func(r *repo) {
		r.left()
		before := r.snapshot()
		for _, line := range []string{"start", "clean", "forget --draft", "forget --delta", "config base"} {
			tab(r, append(strings.Fields(line), "")...).clean()
		}
		r.unchanged(before)
	})
	scratch.run(t, "completion: without a repository there are no names, and no errors", func(r *repo) {
		tab(r, "continue", "").prints("--porcelain\n--h")
		tab(r, "clean", "x").prints("")
		tab(r, "forget", "--draft", "x").prints("")
		tab(r, "compare", "").prints("HEAD")
		tab(r, "sta").clean().says("start\n", "status\n")
	})
	scratch.run(t, "completion: an unknown command or shell offers nothing", func(r *repo) {
		tab(r, "frobnicate", "").prints("")
		const usage = "error: __complete requires bash, zsh or fish, and the words of the command line"
		r.review("__complete", "tcsh", "").fails(1, usage)
		r.review("__complete", "bash").fails(1, usage)
		r.review("__complete").fails(1, usage)
	})
}

// ---- the scripts, in their shells ----

// needsShell finds a shell. A machine that has to have all of them says so, and there
// a missing one is a failure.
func needsShell(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		missing(t, name+" is not installed")
	}
	return path
}

func missing(t *testing.T, what string) {
	t.Helper()
	if os.Getenv("REQUIRE_SHELLS") != "" {
		t.Fatal(what)
	}
	t.Skip(what)
}

func completionScript(t *testing.T, shell string) string {
	t.Helper()
	path, err := filepath.Abs("../../completions/git-review-workflow." + shell)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(path)
}

// gitCompletion is the bash completion that comes with Git.
func gitCompletion(t *testing.T) string {
	t.Helper()
	places := []string{
		"/usr/share/bash-completion/completions/git",
		"/opt/homebrew/etc/bash_completion.d/git-completion.bash", "/usr/local/etc/bash_completion.d/git-completion.bash",
	}
	if out, err := exec.Command("git", "--exec-path").Output(); err == nil {
		share := filepath.Join(strings.TrimSpace(string(out)), "..", "..", "share")
		places = append(places, share+"/git/completion/git-completion.bash", share+"/git-core/git-completion.bash")
	}
	for _, place := range places {
		if info, err := os.Stat(place); err == nil && info.Mode().IsRegular() {
			return filepath.ToSlash(place)
		}
	}
	missing(t, "the bash completion of Git is not installed")
	return ""
}

func TestCompletionScripts(t *testing.T) {
	// The line, and how Tab leaves it when there is only one answer.
	lines := [][2]string{
		{"git review fini", "git review finish "},
		{"git review start --off", "git review start --offline "},
		{"git review start feature/th", "git review start feature/there "},
		{"git review start --base v", "git review start --base v1.0 "},
		{"git review config --unset re", "git review config --unset remote "},
		{"git -C . review walkthrough gu", "git -C . review walkthrough guide "},
		{"git review comments add --document sh", "git review comments add --document shared "},
		{"git review comments add --attach app", "git review comments add --attach app.txt "},
	}

	completing.run(t, "completion script: bash", func(r *repo) {
		bash, git := needsShell(r.T, "bash"), gitCompletion(r.T)
		// What readline does: it splits the line, calls the function, and offers the
		// names of files when it has no answer.
		r.write(r.tmp+"/tab.bash", `. "$1"
. "$2"
COMP_LINE=$3 COMP_POINT=${#3}
read -ra COMP_WORDS <<<"$3"
case "$3" in *" ") COMP_WORDS+=("") ;; esac
COMP_CWORD=$((${#COMP_WORDS[@]} - 1))
__git_wrap__git_main
last=${COMP_WORDS[COMP_CWORD]}
if [ "${#COMPREPLY[@]}" -eq 0 ]; then
	while IFS= read -r file; do COMPREPLY+=("$file "); done < <(compgen -f -- "$last")
fi
for word in "${COMPREPLY[@]}"; do printf '%s%s|\n' "${3%"$last"}" "$word"; done
`)
		// Git before 2.31 does not say where the command is in the line.
		older := r.tmp + "/older-completion.bash"
		r.write(older, strings.ReplaceAll(r.read(git), "__git_cmd_idx", "__git_unsaid"))
		for _, line := range lines {
			for _, git := range []string{git, older} {
				r.exec("", bash, r.tmp+"/tab.bash", git, completionScript(r.T, "bash"), line[0]).prints(line[1] + "|")
			}
		}
		r.exec("", bash, r.tmp+"/tab.bash", git, completionScript(r.T, "bash"), "git review clean --").
			prints("git review clean --keep-fixes |\ngit review clean --fixes-only |\ngit review clean --h |")
	})

	for name, install := range map[string]string{
		"sourced":              "autoload -Uz compinit; compinit -u -D; source $1",
		"in fpath as Homebrew": "fpath=($2 $fpath); autoload -Uz compinit; compinit -u -D",
	} {
		completing.run(t, "completion script: zsh "+name, func(r *repo) {
			if runtime.GOOS == "windows" {
				r.Skip("zsh has no zpty here")
			}
			zsh := needsShell(r.T, "zsh")
			script := completionScript(r.T, "zsh")
			r.write(r.tmp+"/fpath/_git-review", r.read(script))
			// Only its line editor completes, so it runs in a terminal. A key after Tab
			// writes how the line is; the file is what says that it is there.
			r.write(r.tmp+"/tab.zsh", `zmodload zsh/zpty zsh/datetime
dir=$3
print -r -- "`+install+`
done-line() { print -r -- \"\$BUFFER|\" > $dir/line.new; mv $dir/line.new $dir/line; BUFFER=; }
zle -N done-line; bindkey '^X' done-line; bindkey '^I' complete-word; mv $dir/setup.zsh $dir/ready" > $dir/setup.zsh
shown=
await() {
	local end=$((EPOCHREALTIME + 30)) out
	until [[ -e $1 ]]; do
		while zpty -r -t tty out; do shown+=$out; done
		if ((EPOCHREALTIME > end)); then print -ru2 -- "no $1 after:"; print -ru2 -- $shown; exit 1; fi
		sleep 0.02
	done
}
zpty -b tty ${(q)4} -f -i
zpty -w tty "source ${(q)dir}/setup.zsh"
await $dir/ready
shift 4
for line; do
	zpty -n -w tty "$line"$'\t\x18'
	await $dir/line
	cat $dir/line
	rm $dir/line
done
zpty -d tty
`)
			args := []string{"-f", r.tmp + "/tab.zsh", script, r.tmp + "/fpath", r.tmp, zsh}
			var want []string
			for _, line := range lines {
				args = append(args, line[0])
				want = append(want, line[1]+"|")
			}
			r.exec("", zsh, args...).prints(strings.Join(want, "\n"))
		})
	}

	completing.run(t, "completion script: fish", func(r *repo) {
		fish := needsShell(r.T, "fish")
		// Where the README says, and with the name that fish looks for.
		r.write(r.getenv("HOME")+"/.config/fish/completions/git-review.fish", r.read(completionScript(r.T, "fish")))
		for _, line := range lines {
			at := strings.LastIndex(line[0], " ") + 1
			res := r.exec("", fish, "-c", "complete -C "+"'"+line[0]+"'").clean()
			// The description goes after a tab.
			word, _, _ := strings.Cut(res.out(), "\t")
			r.equal(line[0][:at]+word+" ", line[1])
		}
		r.exec("", fish, "-c", "complete -C 'git review clean --k'").prints("--keep-fixes\tleave review-fixes/<branch>")
	})
}
