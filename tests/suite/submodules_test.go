package suite

import (
	"strings"
	"testing"
)

// What a review does with the submodules of the project: it fetches what the PR
// needs, and never writes over what somebody has inside one.

// module is a path that a shell would run if something forgot to quote it.
const module = "deps/shared library's $(touch grv-unquoted)"

// superproject is a clone of a server whose main pins a submodule.
var superproject = &template{
	configs: []string{".git/modules/library/config", "../server/.git/config", "../server/.git/modules/library/config"},
	build: func(r *repo) {
		r.mkdir(r.work)
		for _, setting := range [][2]string{
			{"user.name", "tester"}, {"user.email", "t@example.com"},
			{"core.autocrlf", "false"}, {"protocol.file.allow", "always"},
		} {
			r.git("config", "--global", setting[0], setting[1])
		}
		child, server := newMain(r, "child"), newMain(r, "server")
		child.commit("initial", "version", "old\n")
		server.git("submodule", "--quiet", "add", "--name", "library", "../child", module)
		server.commit("base")
		r.remove(r.work)
		r.at(r.tmp).git("clone", "--quiet", "--recurse-submodules", r.tmp+"/server", r.work)
		r.git("config", "reviewworkflow.base", "main")
		r.git("config", "submodule.recurse", "true")
		r.write(".git/FETCH_HEAD", fetchHead)
	},
}

const fetchHead = "keep this FETCH_HEAD\n"

func newMain(r *repo, name string) *repo {
	r.Helper()
	r.mkdir(r.tmp + "/" + name)
	other := r.at(r.tmp + "/" + name)
	other.git("init", "--quiet")
	other.git("symbolic-ref", "HEAD", "refs/heads/main")
	return other
}

// modular is a clone of the superproject, and what the tests remember of it.
type modular struct {
	*repo
	child, server, module *repo
	// The commits that the clone has, and the ones of the PR.
	base, index, before, after, target string
	fetched                            string
	branch, fetchHead                  string
}

func (m *modular) pins() {
	m.Helper()
	m.branch = m.git("symbolic-ref", "--short", "HEAD")
	m.base, m.index, m.before = m.git("rev-parse", "HEAD"), m.git("write-tree"), m.module.git("rev-parse", "HEAD")
	m.fetchHead = m.path(m.git("rev-parse", "--git-path", "FETCH_HEAD"))
	m.write(m.fetchHead, fetchHead)
}

// update publishes, in topic, a commit of the submodule that the clone lacks.
func (m *modular) update() {
	m.Helper()
	m.server.git("switch", "--quiet", "-c", "topic")
	m.child.commit("update", "version", "new\n")
	m.after = m.child.git("rev-parse", "HEAD")
	m.server.at(module).git("pull", "--quiet", "--ff-only", "origin", "main")
	m.server.commit("update submodule")
	m.target = m.server.git("rev-parse", "HEAD")
	m.lacks(m.after)
	m.fetched = m.tracking()
}

func (m *modular) tracking() string {
	m.Helper()
	return m.git("for-each-ref", "--format=%(refname) %(objectname)", "refs/remotes/origin/") + "\n" +
		m.git("reflog", "show", "--format=%H %gs", "refs/remotes/origin/main")
}

// owns: the submodule has this commit; lacks: it does not.
func (m *modular) owns(commit string) { m.Helper(); m.module.git("cat-file", "-e", commit+"^{commit}") }

func (m *modular) lacks(commit string) {
	m.Helper()
	m.module.tryGit("cat-file", "-e", commit).exits(1)
}

// parentKept: nothing was fetched into the refs of the project itself, and no shell
// ran the path of the submodule.
func (m *modular) parentKept() {
	m.Helper()
	m.absent("grv-unquoted")
	m.file(m.fetchHead, fetchHead)
	m.equal(m.tracking(), m.fetched)
}

// still: the checkout did not move, and no review was opened.
func (m *modular) still() {
	m.Helper()
	m.on(m.branch)
	m.equal(m.git("rev-parse", "HEAD"), m.base)
	m.equal(m.git("write-tree"), m.index)
	m.equal(m.module.git("rev-parse", "HEAD"), m.before)
	m.equal(m.git("status", "--porcelain"), "")
	m.reviewBranches("")
}

// reviewed: the open review shows the change of the submodule, checked out.
func (m *modular) reviewed(branch string) {
	m.Helper()
	m.on(branch)
	m.equal(m.git("config", "branch."+branch+".reviewtip"), m.target)
	m.equal(m.git("rev-parse", "HEAD"), m.base)
	m.equal(m.git("diff", "--cached", "--name-only"), module)
	m.equal(m.git("rev-parse", ":"+module), m.after)
	m.equal(m.module.git("rev-parse", "HEAD"), m.after)
	m.module.file("version", "new\n")
	m.parentKept()
}

const (
	private = "private child data\n"
	output  = module + "/build-output"
)

// hide puts in the submodule a file that it ignores.
func (m *modular) hide() {
	m.Helper()
	exclude := m.module.git("rev-parse", "--absolute-git-dir") + "/info/exclude"
	m.write(exclude, readIfAny(exclude)+"build-output\n")
	m.write(output, private)
	m.equal(m.module.git("status", "--porcelain"), "")
}

func TestSubmodules(t *testing.T) {
	run := func(name string, fn func(*modular)) {
		superproject.run(t, name, func(r *repo) {
			m := &modular{repo: r, child: r.at(r.tmp + "/child"), server: r.at(r.tmp + "/server"), module: r.at(module)}
			m.pins()
			fn(m)
		})
	}
	prepare := []string{"start", "--prepare", "--", "topic"}
	prepared := func(m *modular, args ...string) string {
		m.Helper()
		res := m.review(args...).ok()
		kind := map[string]string{"start": "start-prepared", "compare": "comparison-prepared"}[args[0]]
		token := res.rows(kind, 2)
		m.equal(token != "" && !strings.Contains(token, "\n"), true)
		m.owns(m.after)
		m.still()
		m.parentKept()
		return token
	}

	run("start fetches a submodule commit before opening the review", func(m *modular) {
		m.update()
		m.review("start", "topic", "--no-walk").ok()
		m.reviewed("review/topic")
	})
	run("start preparation fetches submodule commits without checking them out", func(m *modular) {
		m.git("config", "fetch.recurseSubmodules", "on-demand")
		m.update()
		token := prepared(m, prepare...)
		m.review("start", "--prepared="+token, "--no-walk", "--", "topic").ok()
		m.reviewed("review/topic")
	})
	run("remote compare fetches submodule commits without updating tracking refs", func(m *modular) {
		m.git("config", "fetch.recurseSubmodules", "on-demand")
		m.update()
		token := prepared(m, "compare", "--prepare", "--porcelain", "--", "main", "fetch:origin:topic")
		m.review("compare", "--prepared="+token, "--no-walk", "--", "main", "fetch:origin:topic").ok()
		m.equal(m.meta("origin/topic", "reviewreadonly"), "1")
		m.reviewed("review/origin/topic")
	})
	const unavailable = "error: could not switch to review/topic"
	run("offline start never fetches a missing submodule commit", func(m *modular) {
		m.update()
		m.git("fetch", "--quiet", "--no-recurse-submodules", "origin", "refs/heads/topic:refs/heads/topic")
		m.review("start", "--offline", "--base", "main", "--no-walk", "topic").refuses(unavailable)
		m.still()
		m.lacks(m.after)
	})
	run("start honors fetch recursion disabled in Git config", func(m *modular) {
		m.git("config", "fetch.recurseSubmodules", "false")
		m.update()
		m.review("start", "topic", "--no-walk").refuses(unavailable)
		m.still()
		m.parentKept()
		m.lacks(m.after)
	})
	run("start fetches descendants of a nested initialized submodule", func(m *modular) {
		grandchild := newMain(m.repo, "grandchild")
		grandchild.commit("initial", "version", "old\n")
		m.child.git("submodule", "--quiet", "add", "../grandchild", "nested")
		m.child.commit("add nested submodule")
		m.server.at(module).git("pull", "--quiet", "--ff-only", "origin", "main")
		m.server.commit("pin nested submodule")
		m.git("pull", "--quiet", "--ff-only", "origin", "main")
		m.git("submodule", "--quiet", "update", "--init", "--recursive")
		m.pins()
		nested := m.at(module + "/nested")
		nested.file("version", "old\n")
		grandchild.commit("advance", "version", "new\n")
		m.child.at("nested").git("pull", "--quiet", "--ff-only", "origin", "main")
		m.update()
		m.review("start", "topic", "--no-walk").ok()
		m.reviewed("review/topic")
		m.equal(nested.git("rev-parse", "HEAD"), grandchild.git("rev-parse", "HEAD"))
		nested.file("version", "new\n")
	})
	run("start fetches a submodule kept in Git after deinitialization", func(m *modular) {
		// Git itself is the oracle: it fetches the commit too.
		m.at(m.tmp).git("clone", "--quiet", "--recurse-submodules", m.tmp+"/server", m.tmp+"/oracle")
		oracle := m.at(m.tmp + "/oracle")
		m.update()
		for _, clone := range []*repo{oracle, m.repo} {
			clone.git("submodule", "--quiet", "deinit", "--", module)
			clone.git("config", "submodule.active", module)
			clone.git("config", "fetch.recurseSubmodules", "on-demand")
		}
		stored := []string{"--git-dir=.git/modules/library", "cat-file", "-e", m.after + "^{commit}"}
		oracle.tryGit(stored...).exits(128)
		oracle.git("fetch", "--quiet", "origin")
		oracle.git(stored...)
		m.tryGit(stored...).exits(128)
		m.review(prepare...).ok()
		m.git(stored...)
		m.absent(module + "/.git")
		m.parentKept()
		m.on("main")
	})

	// ---- the configuration of each repository ----

	// moved leaves the submodule with an address that only the configuration in
	// fragment can turn into a real one, and checks that Git does it.
	moved := func(m *modular) (fragment string) {
		m.Helper()
		m.at(m.tmp).git("clone", "--quiet", "--bare", m.tmp+"/child", m.tmp+"/mirror")
		fragment = m.tmp + "/submodule-global"
		m.git("config", "--file", fragment, "url."+m.tmp+"/mirror.insteadOf", m.tmp+"/unavailable")
		m.update()
		m.child.git("push", "--quiet", m.tmp+"/mirror", "main")
		m.module.git("config", "remote.origin.url", m.tmp+"/unavailable")
		return fragment
	}
	reachable := func(m *modular, yes bool) {
		m.Helper()
		seen := m.module.tryGit("ls-remote", "origin", "refs/heads/main")
		if yes {
			m.equal(seen.ok().out(), m.after+"\trefs/heads/main")
		} else {
			seen.exits(128)
		}
	}
	run("start preserves global configuration scoped to each submodule", func(m *modular) {
		fragment := moved(m)
		reachable(m, false)
		m.git("config", "--global", "includeIf.gitdir:"+m.module.git("rev-parse", "--absolute-git-dir")+".path", fragment)
		m.git("config", "--file", m.tmp+"/parent-global", "fetch.prune", "true")
		m.git("config", "--global", "includeIf.gitdir:"+m.git("rev-parse", "--absolute-git-dir")+".path", m.tmp+"/parent-global")
		m.git("config", "--global", "color.ui", "auto")
		reachable(m, true)
		prepared(m, prepare...)
	})
	run("start preserves conditional config for an external submodule gitdir with glob characters", func(m *modular) {
		external := m.tmp + "/external [child] repository"
		m.rename(".git/modules/library", external)
		m.git("config", "--file", external+"/config", "core.worktree", m.path(module))
		m.write(module+"/.git", "gitdir: "+external+"\n")
		m.module.git("switch", "--quiet", "-c", "child-scope")
		fragment := moved(m)
		reachable(m, false)
		m.git("config", "--global", "includeIf.onbranch:child-scope.path", fragment)
		reachable(m, true)
		prepared(m, prepare...)
	})
	run("submodule fetch failure leaves no usable Start or Compare preparation", func(m *modular) {
		// Each version of Git explains it in its own way.
		m.log.own = map[string]string{`(?s)fatal: .*?(\nerror: .*|\n?$)`: "(from Git)$1"}
		m.update()
		m.module.git("config", "remote.origin.url", m.tmp+"/unavailable")
		for _, args := range [][]string{prepare, {"compare", "--prepare", "--porcelain", "--", "main", "fetch:origin:topic"}} {
			m.review(args...).refuses("/unavailable' does not appear to be a git repository")
			m.still()
			m.parentKept()
			m.equal(m.git("for-each-ref", "refs/worktree/review-"+args[0]+"/pending/"), "")
		}
	})
	run("start prepares submodules from a linked worktree", func(m *modular) {
		if !m.gitAtLeast(2, 24) {
			m.Skip("Git 2.23 does not move the submodules of a linked worktree")
		}
		m.git("-c", "submodule.recurse=false", "worktree", "add", "--quiet", "-b", "linked", m.tmp+"/linked", "main")
		linked := &modular{repo: m.at(m.tmp + "/linked"), child: m.child, server: m.server, module: m.at(m.tmp + "/linked/" + module)}
		linked.git("submodule", "--quiet", "update", "--init")
		linked.pins()
		linked.update()
		token := prepared(linked, prepare...)
		linked.review("start", "--prepared="+token, "--step", "--", "topic").ok()
		linked.reviewed("review/topic")
		m.on("main")
		m.equal(m.module.git("rev-parse", "HEAD"), m.before)
	})
	run("start prepares submodules alongside an index revision gitlink", func(m *modular) {
		if !m.gitAtLeast(2, 24) {
			m.Skip("Git 2.23 fetches no submodules with this index")
		}
		m.update()
		alternate := m.tmp + "/alternate-index"
		m.write(alternate, m.read(m.git("rev-parse", "--git-path", "index")))
		m.mkdir("nested")
		nested := m.at("nested")
		nested.setenv("GIT_INDEX_FILE", "../../alternate-index")
		nested.git("update-index", "--add", "--cacheinfo", "160000,"+m.base+",cutoff")
		nested.review(prepare...).ok()
		nested.equal(nested.git("rev-parse", ":cutoff"), m.base)
		m.owns(m.after)
		m.still()
		m.parentKept()
	})
	run("start isolates its own hooks while honoring a submodule fetch guard", func(m *modular) {
		if !m.gitAtLeast(2, 28) {
			m.Skip("this Git has no reference-transaction hook")
		}
		hooks, parent := m.tmp+"/submodule-hooks", m.tmp+"/parent-hooks"
		m.script(hooks+"/reference-transaction", "#!/bin/sh\nif [ \"$1\" = prepared ]; then\n\tprintf 'submodule fetch rejected\\n' >&2\n\texit 1\nfi\n")
		m.script(parent+"/reference-transaction", `#!/bin/sh
while read -r before after ref; do
	case "$ref" in
	refs/remotes/*|refs/worktree/review-start/fetched-*)
		printf 'parent hook must stay isolated\n' >&2
		exit 1
		;;
	esac
done
exit 0
`)
		m.at(m.tmp).git("clone", "--quiet", m.tmp+"/child", m.tmp+"/oracle")
		oracle := m.at(m.tmp + "/oracle")
		oracle.git("config", "core.hooksPath", hooks)
		m.module.git("config", "core.hooksPath", hooks)
		m.git("config", "core.hooksPath", parent)
		m.update()
		oracle.tryGit("fetch", "--quiet", "origin").exits(128).says("submodule fetch rejected")
		m.tryGit("update-ref", "refs/remotes/origin/probe", m.base).exits(128).says("parent hook must stay isolated")
		m.review(prepare...).refuses("submodule fetch rejected").omits("parent hook must stay isolated")
		m.still()
		m.parentKept()
		m.equal(m.git("for-each-ref", "refs/worktree/review-start/"), "")
	})
	run("start preserves its own and its submodules command options during recursive fetch", func(m *modular) {
		if !m.gitAtLeast(2, 31) {
			m.Skip("this Git has no GIT_CONFIG_COUNT")
		}
		child := moved(m)
		parent, hooks := m.tmp+"/parent-command.config", m.tmp+"/command-hooks"
		m.git("config", "--file", parent, "audit.order", "parent")
		m.git("config", "--file", child, "audit.order", "child")
		m.git("config", "--file", child, "core.hooksPath", hooks)
		m.script(hooks+"/reference-transaction", "#!/bin/sh\nif [ \"$1\" = prepared ]; then\n"+
			"\tgit config --show-scope --null --get-all audit.order >\"$REVIEW_CONFIG_ACTUAL\"\nfi\n")
		m.setenv("GIT_CONFIG_COUNT", "1")
		m.setenv("GIT_CONFIG_KEY_0", "audit.order")
		m.setenv("GIT_CONFIG_VALUE_0", "environment")
		m.setenv("REVIEW_CONFIG_ACTUAL", m.tmp+"/actual-command")
		configured := func(args ...string) []string {
			return append([]string{"-c", "audit.order=before",
				"-c", "includeIf.gitdir:" + m.git("rev-parse", "--absolute-git-dir") + ".path=" + parent,
				"-c", "includeIf.gitdir:" + m.module.git("rev-parse", "--absolute-git-dir") + ".path=" + child,
				"-c", "audit.order=after"}, args...)
		}
		audit := m.git(configured("-C", module, "config", "--show-scope", "--null", "--get-all", "audit.order")...)
		var values []string
		for i, field := range strings.Split(strings.TrimSuffix(audit, "\x00"), "\x00") {
			if i%2 == 1 {
				values = append(values, field)
			}
		}
		m.equal(strings.Join(values, " "), "environment before child after")
		m.absent(m.tmp + "/actual-command")
		m.exec("", "git", configured(append([]string{"review"}, prepare...)...)...).ok()
		m.file(m.tmp+"/actual-command", audit)
		m.owns(m.after)
		m.still()
		m.parentKept()
	})

	// ---- what somebody has inside a submodule ----

	refused := func(m *modular, args []string, message string) {
		m.Helper()
		m.review(args...).refuses(message)
		m.still()
		m.file(output, private)
		m.absent("grv-unquoted")
	}
	start := []string{"start", "topic", "--no-walk"}
	run("start and compare protect ignored files in recursive submodule checkouts", func(m *modular) {
		m.server.git("switch", "--quiet", "-c", "topic")
		m.child.commit("track build output", "build-output", "tracked by the PR\n")
		m.server.at(module).git("pull", "--quiet", "--ff-only", "origin", "main")
		m.server.commit("update submodule")
		m.hide()
		const message = "would overwrite an ignored working tree path: " + output
		refused(m, start, message)
		m.git("fetch", "--quiet", "--no-recurse-submodules", "origin")
		refused(m, []string{"compare", "--no-walk", "main", "origin/topic"}, message)
		m.rename(output, m.tmp+"/build-output")
		m.review(start...).ok()
		m.file(output, "tracked by the PR\n")
	})
	const replaces = "the checkout would replace the nested repository " + module
	// drop takes the submodule away in topic, and puts these files instead.
	drop := func(m *modular, files ...string) {
		m.Helper()
		m.server.git("switch", "--quiet", "-c", "topic")
		m.server.git("rm", "--quiet", "--force", "--", module)
		m.server.commit("replace submodule", files...)
	}
	run("start protects ignored contents when a file replaces a populated submodule", func(m *modular) {
		m.git("config", "submodule.recurse", "false")
		drop(m, module, "ordinary file\n")
		m.hide()
		refused(m, start, replaces)
	})
	run("start keeps a populated submodule that becomes a directory", func(m *modular) {
		drop(m, output, "tracked by the PR\n")
		m.hide()
		refused(m, start, replaces)
		m.rename(module, m.tmp+"/moved-module")
		m.mkdir(module)
		m.review(start...).ok()
		m.file(m.tmp+"/moved-module/build-output", private)
		m.file(output, "tracked by the PR\n")
	})

	// The PR drops the submodule: its checkout stays on disk, which is what Git does
	// on its own, as a nested repository that the review does not track.
	retained := func(m *modular) {
		m.Helper()
		m.git("config", "submodule.recurse", "false")
		drop(m, "other", "unrelated file\n")
		m.review("start", "--no-walk", "topic").ok()
		m.hide()
		m.write("correction", "reviewer correction\n")
	}
	untouched := func(m *modular, tracked string) {
		m.Helper()
		m.file(output, private)
		m.module.file("version", "old\n")
		m.equal(m.module.git("rev-parse", "HEAD"), m.before)
		m.equal(m.module.git("status", "--porcelain"), "")
		m.equal(m.git("ls-files", "--", module), tracked)
	}
	run("preview leaves the retained checkout outside the review snapshot", func(m *modular) {
		retained(m)
		index := m.git("write-tree")
		m.review("preview", "--stat").clean().says("correction").omits("shared library")
		m.equal(m.git("write-tree"), index)
		untouched(m, "")
	})
	run("save continue finish and abort never touch a retained checkout", func(m *modular) {
		retained(m)
		m.review("save").ok()
		m.on("main")
		untouched(m, module)
		m.review("continue", "topic").ok()
		m.on("review/topic")
		untouched(m, "")
		m.file("correction", "reviewer correction\n")
		m.review("finish", "--workspace", m.tmp+"/fixes").ok()
		untouched(m, "")
		m.equal(m.at(m.tmp+"/fixes").staged(), "correction")
		m.review("finish", "--abort").ok()
		m.review("finish").ok()
		m.on("review-fixes/topic")
		m.equal(m.staged(), "correction")
		untouched(m, "")
		m.review("finish", "--abort").ok()
		m.on("review/topic")
		untouched(m, "")
		m.remove("correction")
		m.review("abort").ok()
		m.on("main")
		untouched(m, module)
	})
	run("start refuses to put files of the PR inside a retained checkout", func(m *modular) {
		m.git("config", "submodule.recurse", "false")
		m.server.git("rm", "--quiet", "--force", "--", module)
		m.server.commit("remove submodule")
		m.git("pull", "--quiet", "--ff-only", "origin", "main")
		m.present(module + "/.git")
		m.appendTo(".git/info/exclude", "/deps/\n")
		m.pins()
		m.server.git("switch", "--quiet", "-c", "topic")
		m.server.commit("vendor the library", module+"/version", "vendored version\n")
		m.review(start...).refuses(module)
		m.still()
		m.module.file("version", "old\n")
	})
	run("continue refuses to put files of the PR inside a repository cloned meanwhile", func(m *modular) {
		m.server.git("switch", "--quiet", "-c", "topic")
		m.server.commit("vendor the library", "vendor/version", "vendored version\n")
		m.review(start...).ok()
		m.write("vendor/version", "reviewer correction\n")
		m.review("save").ok()
		m.git("clone", "--quiet", m.tmp+"/child", "vendor")
		before := m.snapshot()
		m.review("continue", "topic").refuses("the checkout would replace the nested repository vendor;")
		m.sameState(before)
		m.file("vendor/version", "old\n")
		m.on("main")
		m.remove("vendor")
		m.review("continue", "topic").ok()
		m.file("vendor/version", "reviewer correction\n")
	})
	run("start keeps staged work in a submodule that the PR removes", func(m *modular) {
		drop(m)
		m.module.write("version", "private tracked edit\n")
		m.module.git("add", "version")
		m.review(start...).fails(1, "error: you have local changes; commit or stash them first")
		m.module.file("version", "private tracked edit\n")
		m.equal(m.module.git("show", ":version"), "private tracked edit")
		m.on("main")
		m.reviewBranches("")
	})
}
