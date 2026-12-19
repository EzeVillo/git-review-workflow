package main

// view.go: the private view where start fetches.
//
// A review must not move anything of the developer's: not refs/remotes, not
// FETCH_HEAD, not tags, not reflogs. But a selector such as origin/main~2 or
// origin/main@{1} has to name what Git would see right after a fetch. So the
// fetch runs in a throwaway gitdir that holds a copy of the repository's refs
// and reflogs, with the same worktree topology, and writes its objects to the
// real object store.
//
// The view keeps the repository's effective configuration. Without includes
// that is a copy of the config file. With includes it is flattened: an
// includeIf "gitdir:…" would otherwise be evaluated against the temporary
// path and drop, for example, the credentials that actions/checkout sets up.

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type fetchView struct {
	dir     string // everything below is inside
	common  string // the copy of the common gitdir
	gitdir  string // the copy of this worktree's gitdir
	top     string // the real worktree, "" in a bare repository
	objects string // the real object store
	shallow string // the real shallow boundary, whether it exists or not
	env     []string
	include string // include.path given to every git in the view
	seen    map[string]bool
}

const legacyIncludes = "this version of Git cannot carry conditional includes into an isolated fetch; upgrade to Git 2.32 or newer, or fetch yourself and use --offline"

// openView builds the view. The caller removes it with held.run.
func openView() (v *fetchView, held *undo, err error) {
	dir, held, err := scratchTemp(func() (string, error) { return os.MkdirTemp("", "review-fetch-") })
	if err != nil {
		return nil, nil, unsupported{"could not create a temporary directory for the fetch"}
	}
	if v, err = buildView(dir); err != nil {
		held.run()
		return nil, nil, err
	}
	return v, held, nil
}

func buildView(dir string) (*fetchView, error) {
	failed := unsupported{"could not prepare the temporary fetch view"}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	out, code, err := gitOut("rev-parse", "--git-common-dir", "--absolute-git-dir", "--git-path", "objects", "--git-path", "index", "--git-path", "modules")
	lines := strings.Split(out, "\n")
	if err != nil || code != 0 || len(lines) != 5 {
		return nil, failed
	}
	for i, p := range lines {
		if lines[i], err = filepath.Abs(p); err != nil {
			return nil, failed
		}
	}
	common, gitdir, index, modules := realPath(lines[0]), realPath(lines[1]), lines[3], lines[4]
	v := &fetchView{dir: dir, common: filepath.Join(dir, ".git"), objects: realPath(lines[2]), seen: map[string]bool{}}
	if top, code, err := gitOut("rev-parse", "--show-toplevel"); err == nil && code == 0 {
		v.top = top
	}
	if v.shallow, err = shallowPath(); err != nil {
		return nil, failed
	}
	for _, sub := range []string{"objects", "refs"} {
		if os.MkdirAll(filepath.Join(v.common, sub), 0o777) != nil {
			return nil, failed
		}
	}
	if copyGitdir(common, v.common) != nil {
		return nil, failed
	}
	// Git resolves main-worktree/ and worktrees/<id>/ against this topology.
	linked, _ := os.ReadDir(filepath.Join(common, "worktrees"))
	for _, e := range linked {
		src, dst := filepath.Join(common, "worktrees", e.Name()), filepath.Join(v.common, "worktrees", e.Name())
		if st, err := os.Stat(src); err != nil || !st.IsDir() {
			continue
		}
		if copyGitdir(src, dst) != nil || os.WriteFile(filepath.Join(dst, "commondir"), []byte("../..\n"), 0o666) != nil {
			return nil, failed
		}
	}
	switch rel, err := filepath.Rel(filepath.Join(common, "worktrees"), gitdir); {
	case samePath(gitdir, common):
		v.gitdir = v.common
	case err == nil && rel != "." && !strings.HasPrefix(rel, ".."):
		v.gitdir = filepath.Join(v.common, "worktrees", rel)
	default:
		// GIT_COMMON_DIR can be paired with a gitdir outside worktrees/.
		v.gitdir = filepath.Join(dir, "active")
		if copyGitdir(gitdir, v.gitdir) != nil || os.WriteFile(filepath.Join(v.gitdir, "commondir"), []byte("../.git\n"), 0o666) != nil {
			return nil, failed
		}
	}
	if isRegular(v.shallow) && copyFile(v.shallow, filepath.Join(v.common, "shallow")) != nil {
		return nil, failed
	}
	if isRegular(index) && copyFile(index, filepath.Join(v.gitdir, "index")) != nil {
		return nil, failed
	}
	// A submodule without a checkout is fetched through modules/<name>.
	if st, err := os.Stat(modules); err == nil && st.IsDir() {
		if viewModules(modules, filepath.Join(v.gitdir, "modules")) != nil {
			return nil, failed
		}
	}
	if err := v.configure(common, gitdir, modules); err != nil {
		return nil, err
	}
	return v, nil
}

// configure writes the view's configuration and the environment of its git
// processes.
func (v *fetchView) configure(common, gitdir, modules string) error {
	failed := unsupported{"could not prepare the temporary fetch view"}
	vc, err := readViewConfig(nil, nil)
	if err != nil {
		return err
	}
	native := filepath.ToSlash(v.gitdir)
	if out, code, err := gitOut("--git-dir="+native, "rev-parse", "--absolute-git-dir"); err == nil && code == 0 && out != "" {
		// includeIf matches Git's own spelling of the path.
		native = out
	} else if os.WriteFile(filepath.Join(v.common, "config"), nil, 0o666) != nil {
		return failed
	}
	global, command := filepath.Join(v.dir, "global-config"), filepath.Join(v.dir, "command-config")
	drop := []string{"GIT_CONFIG", "GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE",
		"GIT_INDEX_FILE", "GIT_PREFIX", "GIT_SHALLOW_FILE", "GIT_COMMON_DIR"}
	var commands string
	flatten := vc.flatten && vc.scoped && supportsGlobalFile(v.dir)
	if flatten {
		flat := vc.flat()
		own := filepath.Join(v.dir, "parent-config")
		values := filepath.Join(v.dir, "parent-command")
		for path, body := range map[string]string{
			filepath.Join(v.common, "config"): flat["local"],
			own:                               flat["global"],
			values:                            flat["command"],
		} {
			if os.WriteFile(path, []byte(body), 0o666) != nil {
				return failed
			}
		}
		if body := flat["worktree"]; body != "" && os.WriteFile(filepath.Join(v.gitdir, "config.worktree"), []byte(body), 0o666) != nil {
			return failed
		}
		globals := viewInclude(native, filepath.ToSlash(own))
		commands = viewInclude(native, filepath.ToSlash(values))
		// A recursive fetch inherits the routed configuration: each submodule
		// gets its own, read at its own gitdir.
		subs, err := v.submoduleGitdirs(modules)
		if err != nil {
			return failed
		}
		for _, sub := range subs {
			g, c, err := v.submoduleConfig(sub)
			if err != nil {
				return failed
			}
			globals += g
			commands += c
		}
		if os.WriteFile(global, []byte(globals), 0o666) != nil {
			return failed
		}
		drop = append(drop, "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_GLOBAL")
	} else {
		if copyFile(filepath.Join(common, "config"), filepath.Join(v.common, "config")) != nil {
			return failed
		}
		if own := filepath.Join(gitdir, "config.worktree"); isRegular(own) && copyFile(own, filepath.Join(v.gitdir, "config.worktree")) != nil {
			return failed
		}
		if vc.flatten && !sameConfig(native) {
			return unsupported{legacyIncludes}
		}
	}
	v.env = withoutEnv(drop...)
	if flatten {
		v.env = append(v.env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.ToSlash(global))
	}
	v.env = append(v.env, "GIT_OBJECT_DIRECTORY="+filepath.ToSlash(v.objects))

	// Last, and only for this gitdir: a -c reaches every submodule fetch.
	logs := "true"
	for _, r := range vc.records {
		if r.name == "core.logallrefupdates" && r.value != "" {
			logs = r.value
		}
	}
	hooks, overrides := filepath.Join(v.dir, "hooks"), filepath.Join(v.dir, "view-overrides")
	body := "[core]\n\thooksPath = " + configQuote(filepath.ToSlash(hooks)) + "\n\tlogAllRefUpdates = " + configQuote(logs) +
		"\n[gc]\n\tauto = 0\n[maintenance]\n\tauto = false\n[fetch]\n\twriteCommitGraph = false\n"
	if os.MkdirAll(hooks, 0o777) != nil || os.WriteFile(overrides, []byte(body), 0o666) != nil {
		return failed
	}
	commands += viewInclude(native, filepath.ToSlash(overrides))
	if os.WriteFile(command, []byte(commands), 0o666) != nil {
		return failed
	}
	v.include = filepath.ToSlash(command)
	return nil
}

// sameConfig: an include that resolves the same at both gitdirs needs no
// flattening.
func sameConfig(viewGitdir string) bool {
	real, code, err := git("config", "--includes", "--null", "--list")
	if err != nil || code != 0 {
		return false
	}
	seen, code, err := git("--git-dir="+viewGitdir, "config", "--includes", "--null", "--list")
	return err == nil && code == 0 && bytes.Equal(real, seen)
}

func (v *fetchView) git(args ...string) *exec.Cmd {
	lead := []string{"--git-dir=" + filepath.ToSlash(v.gitdir)}
	if v.top != "" {
		lead = append(lead, "--work-tree="+v.top)
	}
	cmd := gitCmd(append(append(lead, "-c", "include.path="+v.include), args...)...)
	cmd.Env = v.env
	return cmd
}

// track adds a refspec to the view's configuration. On the command line Git
// would pass it to each submodule, where these branches do not exist.
func (v *fetchView) track(remote, spec string) error {
	if gitSilent(nil, "config", "--file", filepath.ToSlash(filepath.Join(v.common, "config")), "--add", "remote."+remote+".fetch", spec) != nil {
		return unsupported{"could not prepare the temporary fetch view"}
	}
	return nil
}

// fetch returns git's own diagnostics when it fails. The history that the
// repository sees has to be the one the view resolved: a new shallow boundary
// or a new replacement ref would not travel back.
func (v *fetchView) fetch(args ...string) (diagnostic []byte, err error) {
	cmd := v.git(append([]string{"fetch"}, args...)...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.Discard, &out
	if err := cmd.Run(); err != nil {
		return out.Bytes(), err
	}
	before, _ := os.ReadFile(v.shallow)
	after, _ := os.ReadFile(filepath.Join(v.common, "shallow"))
	if !bytes.Equal(before, after) {
		return nil, stopMsg("fetch changed the shallow boundary. Fetch manually and prepare the review again.")
	}
	if usesReplacements() {
		mine, code, err := git("replace", "--format=medium", "--list")
		theirs, err2 := v.git("replace", "--format=medium", "--list").Output()
		if err != nil || code != 0 || err2 != nil {
			return nil, stopMsg("could not read the replacement refs")
		}
		if !bytes.Equal(mine, theirs) {
			return nil, stopMsg("fetch changed the replacement refs. Fetch manually and prepare the review again.")
		}
	}
	return nil, nil
}

// commit peels after resolving the whole expression: appending ^{commit} to
// :/subject would change the search pattern.
func (v *fetchView) commit(selector string) string {
	if selector == "" || strings.HasPrefix(selector, "-") {
		return ""
	}
	oid, err := v.git("rev-parse", "--verify", "--quiet", selector).Output()
	if err != nil {
		return ""
	}
	oid, err = v.git("rev-parse", "--verify", "--quiet", strings.TrimRight(string(oid), "\n")+"^{commit}").Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(oid), "\n")
}

// ── Copying the gitdir ──────────────────────────────────────────────────────

// viewSkips are the entries of a gitdir that take no part in resolving a
// revision. Anything else is copied: a revision can name an arbitrary file at
// the root of a gitdir (ORIG_HEAD, custom/checkpoint), and each ref backend
// keeps its own tables.
func viewSkips(name string) bool {
	switch name {
	case "objects", "hooks", "lfs", "annex", "modules", "worktrees", "config", "config.worktree", "commondir",
		"shallow", "index", "review-comments", "review-walkthrough":
		return true
	}
	return strings.HasSuffix(name, ".lock")
}

func copyGitdir(src, dst string) error {
	ents, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return err
	}
	for _, e := range ents {
		if viewSkips(e.Name()) {
			continue
		}
		if err := copyState(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), 0); err != nil {
			return err
		}
	}
	return nil
}

// copyState copies files and directories. An old-style symbolic ref stays a
// link; any other link is materialized, so neither the fetch nor a ref update
// can write through it. Sockets and pipes (fsmonitor) are not state.
func copyState(src, dst string, depth int) error {
	st, err := os.Lstat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // another git process finished with it
		}
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		slash := "/" + filepath.ToSlash(target) + "/"
		if strings.HasPrefix(slash, "/refs/") && !strings.Contains(slash, "/../") && os.Symlink(target, dst) == nil {
			return nil
		}
		if st, err = os.Stat(src); err != nil || depth > 20 {
			return nil // dangling, or a loop
		}
	}
	switch {
	case st.IsDir():
		if err := os.MkdirAll(dst, 0o777); err != nil {
			return err
		}
		ents, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range ents {
			if strings.HasSuffix(e.Name(), ".lock") {
				continue
			}
			if err := copyState(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), depth+1); err != nil {
				return err
			}
		}
	case st.Mode().IsRegular():
		if err := copyFile(src, dst); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// viewModules points modules/<name> at the existing repositories with
// gitfiles, so Git can fetch there. A name may contain directories: it goes
// down to a repository and does not enter it.
func viewModules(src, dst string) error {
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return err
	}
	ents, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range ents {
		path := filepath.Join(src, e.Name())
		if st, err := os.Stat(path); err != nil || !st.IsDir() {
			continue
		}
		target := filepath.Join(dst, e.Name())
		if isGitdir(path) {
			if err := os.WriteFile(target, []byte("gitdir: "+filepath.ToSlash(realPath(path))+"\n"), 0o666); err != nil {
				return err
			}
		} else if err := viewModules(path, target); err != nil {
			return err
		}
	}
	return nil
}

func isGitdir(path string) bool {
	return isRegular(filepath.Join(path, "HEAD")) && isRegular(filepath.Join(path, "config"))
}

func realPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// ── Submodules under a flattened configuration ──────────────────────────────

// submoduleGitdirs lists every repository a recursive fetch can enter: the
// ones in modules/, at any depth, and the populated gitlinks, which may keep
// their gitdir elsewhere.
func (v *fetchView) submoduleGitdirs(modules string) ([]string, error) {
	var found []string
	var walk func(dir string)
	walk = func(dir string) {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			path := filepath.Join(dir, e.Name())
			if st, err := os.Stat(path); err != nil || !st.IsDir() {
				continue
			}
			if isGitdir(path) {
				found = append(found, path)
				walk(filepath.Join(path, "modules"))
			} else {
				walk(path)
			}
		}
	}
	walk(modules)
	if v.top == "" {
		return found, nil
	}
	env := withoutEnv(nestedEnvKeys()...)
	var populated func(top string, env []string) error
	populated = func(top string, env []string) error {
		list := gitCmd("ls-files", "--stage", "--full-name", "-z", "--", ":/")
		list.Dir, list.Env = nativePath(top), env
		out, err := list.Output()
		if err != nil {
			return err
		}
		for _, rec := range bytes.Split(out, []byte{0}) {
			meta, path, ok := strings.Cut(string(rec), "\t")
			if !ok || !strings.HasPrefix(meta, "160000 ") {
				continue
			}
			child := filepath.Join(nativePath(top), filepath.FromSlash(path))
			if !existsOrLink(filepath.Join(child, ".git")) {
				continue
			}
			gd := gitCmd("rev-parse", "--absolute-git-dir")
			gd.Dir, gd.Env = child, withoutEnv(nestedEnvKeys()...)
			dir, err := gd.Output()
			if err != nil {
				return err
			}
			found = append(found, strings.TrimRight(string(dir), "\n"))
			if err := populated(child, gd.Env); err != nil {
				return err
			}
		}
		return nil
	}
	if err := populated(v.top, append(env, keptEnv("GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE")...)); err != nil {
		return nil, err
	}
	return found, nil
}

// submoduleConfig reads a submodule's effective global and command options at
// its own gitdir, and returns the conditional includes that route them back.
func (v *fetchView) submoduleConfig(gitdir string) (global, command string, err error) {
	env := withoutEnv(nestedEnvKeys()...)
	cmd := gitCmd("--git-dir="+filepath.ToSlash(gitdir), "rev-parse", "--absolute-git-dir")
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return "", "", err
	}
	native := strings.TrimRight(string(out), "\n")
	if v.seen[native] {
		return "", "", nil
	}
	v.seen[native] = true
	vc, err := readViewConfig([]string{"--git-dir=" + native}, env)
	if err != nil {
		return "", "", err
	}
	base := filepath.Join(v.dir, "submodule-"+strconv.Itoa(len(v.seen)))
	flat := vc.flat()
	for kind, body := range map[string]string{"-global": flat["global"], "-command": flat["command"]} {
		if err := os.WriteFile(base+kind, []byte(body), 0o666); err != nil {
			return "", "", err
		}
	}
	return viewInclude(native, filepath.ToSlash(base+"-global")), viewInclude(native, filepath.ToSlash(base+"-command")), nil
}

// nestedEnvKeys are the variables that name this repository. The command-line
// options stay: they apply to every repository the command enters.
func nestedEnvKeys() []string {
	var keys []string
	for _, k := range localRepoEnv {
		if k != "GIT_CONFIG_PARAMETERS" && k != "GIT_CONFIG_COUNT" {
			keys = append(keys, k)
		}
	}
	return keys
}

func keptEnv(keys ...string) []string {
	var env []string
	for _, k := range keys {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}
