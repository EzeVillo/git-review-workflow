package main

// nested.go: what a checkout can lose without Git noticing. Git discards the
// edits on request, but nobody protects the ignored files in the way of the
// destination, nor the work inside a nested repository: a populated submodule,
// or a repository cloned inside this one.

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// nestedEntry is a nested repository that exists on disk.
type nestedEntry struct {
	gitlink bool // the index records it as a submodule
	path    string
}

// repoScan is what a checkout has besides its tracked files.
type repoScan struct {
	ignored    []string
	nested     []nestedEntry
	hasGitlink bool
}

// scanRepo lists the ignored files and the nested repositories of the checkout
// at top. dir is where Git runs; empty for the current directory.
func scanRepo(dir, top string) (repoScan, error) {
	var s repoScan
	list := func(args ...string) ([]string, error) {
		args = append([]string{"--no-literal-pathspecs", "ls-files"}, append(args, "--full-name", "-z", "--", ":/")...)
		out, code, err := gitAt(dir, args...)
		if err != nil || code != 0 {
			return nil, stopMsg("could not list the files of " + top)
		}
		return zRecords(out), nil
	}
	index, err := list("--stage")
	if err != nil {
		return s, err
	}
	others, err := list("--others", "--exclude-standard")
	if err != nil {
		return s, err
	}
	if s.ignored, err = list("--others", "--ignored", "--exclude-standard"); err != nil {
		return s, err
	}
	seen := map[string]bool{}
	add := func(e nestedEntry) {
		if seen[e.path] {
			return
		}
		seen[e.path] = true
		full := filepath.Join(top, filepath.FromSlash(e.path))
		if st, err := os.Lstat(full); err == nil && st.Mode()&os.ModeSymlink != 0 {
			return
		}
		if _, err := os.Stat(filepath.Join(full, ".git")); err == nil {
			s.nested = append(s.nested, e)
		}
	}
	addParents := func(path string) {
		for i := 0; i < len(path); i++ {
			if path[i] == '/' {
				add(nestedEntry{path: path[:i]})
			}
		}
	}
	for _, rec := range index {
		if meta, path, _ := strings.Cut(rec, "\t"); strings.HasPrefix(meta, "160000 ") {
			s.hasGitlink = true
			add(nestedEntry{gitlink: true, path: path})
		}
	}
	for _, rec := range index {
		_, path, _ := strings.Cut(rec, "\t")
		addParents(path)
	}
	for _, path := range others {
		addParents(path)
	}
	// Git reports a repository inside an ignored directory with a final slash.
	for _, path := range s.ignored {
		if repo, ok := strings.CutSuffix(path, "/"); ok {
			add(nestedEntry{path: repo})
		}
	}
	return s, nil
}

// treeEntry is a file or submodule of the destination.
type treeEntry struct {
	gitlink   bool
	oid, path string
}

func treeEntries(dir, tree string) ([]treeEntry, error) {
	failed := stopMsg("could not read the files of " + tree)
	out, code, err := gitAt(dir, "ls-tree", "-r", "-z", "--full-tree", tree)
	if err != nil || code != 0 {
		return nil, failed
	}
	var entries []treeEntry
	for _, rec := range zRecords(out) {
		meta, path, _ := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if len(f) != 3 {
			return nil, failed
		}
		entries = append(entries, treeEntry{gitlink: f[0] == "160000", oid: f[2], path: path})
	}
	return entries, nil
}

// checkoutGuard compares a destination with the checkout at root.
type checkoutGuard struct {
	dir, root string
	prefix    string // how the messages name a nested checkout
	icase     bool
	recurse   bool // Git will also update the submodules
}

// key spells a path the way the filesystem identifies it.
func (g *checkoutGuard) key(path string) string {
	if runtime.GOOS == "windows" {
		path = longPath(g.root, path)
	}
	if g.icase {
		path = strings.ToUpper(path)
	}
	return path
}

func (g *checkoutGuard) run(scan repoScan, tree string) error {
	if len(scan.nested) == 0 && len(scan.ignored) == 0 {
		return nil
	}
	entries, err := treeEntries(g.dir, tree)
	if err != nil {
		return err
	}
	keys := make([]string, len(entries))
	for i, e := range entries {
		keys[i] = g.key(e.path)
	}
	for _, repo := range scan.nested {
		if err := g.checkNested(repo, entries, keys); err != nil {
			return err
		}
	}
	return g.checkIgnored(scan.ignored, entries, keys)
}

// checkNested: a nested repository can stay where it is, or move to the commit
// that the destination records for it. It is never replaced: its history may
// exist nowhere else.
func (g *checkoutGuard) checkNested(repo nestedEntry, entries []treeEntry, keys []string) error {
	path := g.key(repo.path) + "/"
	for i, e := range entries {
		at := keys[i] + "/"
		switch {
		case e.gitlink && at == path:
			if g.recurse {
				return g.enter(repo.path, e.oid)
			}
			return nil
		case e.gitlink && strings.HasPrefix(path, at):
			return nil // it belongs to that submodule
		case strings.HasPrefix(path, at), repo.gitlink && strings.HasPrefix(at, path):
			return g.replaces(repo.path)
		}
	}
	if g.recurse && repo.gitlink {
		return g.replaces(repo.path)
	}
	return nil
}

func (g *checkoutGuard) replaces(path string) error {
	return stopMsg("the checkout would replace the nested repository " + g.prefix + path +
		"; move it out of the way first, or use an isolated checkout")
}

// enter checks a submodule that Git is going to update.
func (g *checkoutGuard) enter(path, oid string) error {
	child := &checkoutGuard{root: g.root + "/" + path, prefix: g.prefix + path + "/", recurse: true}
	child.dir = child.root
	ask := func(args ...string) (string, error) {
		out, code, err := gitAt(child.root, args...)
		if err != nil || code != 0 && code != 1 {
			return "", stopMsg("could not read the nested repository " + g.prefix + path)
		}
		return strings.TrimRight(string(out), "\n"), nil
	}
	inside, err := ask("rev-parse", "--show-prefix")
	if err != nil || inside != "" {
		return err // not a repository of its own
	}
	icase, err := ask("config", "--bool", "core.ignoreCase")
	if err != nil {
		return err
	}
	child.icase = g.icase || icase == "true"
	for _, what := range [][]string{{"diff", "--cached"}, {"diff"}} {
		changed, err := ask(append(what, "--name-only", "--no-renames", "--ignore-submodules=dirty", "--no-ext-diff", "--")...)
		if err != nil {
			return err
		}
		if changed != "" {
			return stopMsg("would discard local changes in a nested Git working tree: " + g.prefix + path)
		}
	}
	scan, err := scanRepo(child.root, child.root)
	if err != nil {
		return err
	}
	return child.run(scan, oid)
}

// checkIgnored: an ignored file cannot sit where the destination has a file,
// nor below one, nor be a file where the destination needs a directory.
func (g *checkoutGuard) checkIgnored(ignored []string, entries []treeEntry, keys []string) error {
	files, below := map[string]string{}, map[string]string{}
	for _, path := range ignored {
		if strings.HasSuffix(path, "/") {
			continue // a nested repository
		}
		at := g.key(path)
		files[at] = path
		for i := strings.LastIndex(at, "/"); i >= 0; i = strings.LastIndex(at, "/") {
			at = at[:i]
			below[at] = path
		}
	}
	if len(files) == 0 {
		return nil
	}
	for i, e := range entries {
		lost := ""
		if !e.gitlink {
			lost = below[keys[i]]
		}
		for at := keys[i]; lost == ""; {
			lost = files[at]
			cut := strings.LastIndex(at, "/")
			if cut < 0 {
				break
			}
			at = at[:cut]
		}
		if lost != "" {
			return stopMsg("would overwrite an ignored working tree path: " + g.prefix + lost)
		}
	}
	return nil
}

// guardCheckout refuses a switch to targetTree that would lose files. The scan
// stays in s for the snapshot.
func (s *saveCtx) guardCheckout() error { return s.guardTree(s.targetTree(), nil) }

// guardTree is guardCheckout for any tree. recurse replaces submodule.recurse.
func (s *saveCtx) guardTree(tree string, recurse *bool) error { return s.guardAll(recurse, tree) }

// guardTrees is guardTree for a command that goes through several trees.
func (s *saveCtx) guardTrees(trees ...string) error { return s.guardAll(nil, trees...) }

func (s *saveCtx) guardAll(recurse *bool, trees ...string) error {
	var err error
	if s.scan, err = scanRepo("", s.top); err != nil {
		return err
	}
	g := &checkoutGuard{root: s.top, icase: s.icase}
	if len(s.scan.nested) > 0 {
		if recurse != nil {
			g.recurse = *recurse
		} else if out, code, err := git("config", "--bool", "submodule.recurse"); err == nil && code == 0 {
			g.recurse = strings.TrimSpace(string(out)) == "true"
		}
	}
	for _, tree := range trees {
		if err := g.run(s.scan, tree); err != nil {
			return err
		}
		if len(s.scan.nested) > 0 {
			if err := noHandover(s.top, tree); err != nil {
				return err
			}
		}
	}
	return nil
}

// noHandover refuses a switch that would create or delete files of this
// repository inside a nested one. Only a repository created on top of tracked
// files gets here.
func noHandover(top, tree string) error {
	out, code, err := git("-c", "diff.relative=false", "diff", "--cached", "--raw", "-z", "--no-renames", "--no-ext-diff",
		"--ignore-submodules=none", "--diff-filter=AD", tree, "--")
	if err != nil || code != 0 {
		return stopMsg("could not compare the checkout with " + tree)
	}
	recs := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(recs); i += 2 {
		header, path := recs[i], recs[i+1]
		if strings.Contains(header, "160000") {
			continue
		}
		for j := 0; j < len(path); j++ {
			if path[j] != '/' {
				continue
			}
			dir := path[:j]
			if _, err := os.Stat(filepath.Join(top, filepath.FromSlash(dir), ".git")); err == nil && realCheckoutDir(top, dir) {
				return (&checkoutGuard{}).replaces(dir)
			}
		}
	}
	return nil
}

// realCheckoutDir: the path and its parents are directories, not links.
func realCheckoutDir(top, path string) bool {
	for path != "" {
		st, err := os.Lstat(filepath.Join(top, filepath.FromSlash(path)))
		if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			return false
		}
		i := strings.LastIndex(path, "/")
		if i < 0 {
			break
		}
		path = path[:i]
	}
	return true
}

// restoreGuard is the guard on the way back from a checkout that failed. It
// reports the refusal itself: the failure is already being handled.
func restoreGuard(top, oid string, icase bool) bool {
	guard := &saveCtx{top: top, checkoutTree: oid, icase: icase}
	if err := guard.guardCheckout(); err != nil {
		report(err)
		return false
	}
	return true
}

// gitAt is git in another directory. Empty is the current one.
func gitAt(dir string, args ...string) ([]byte, int, error) {
	if dir == "" {
		return git(args...)
	}
	cmd := gitCmd(args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.Bytes(), exit.ExitCode(), nil
	}
	if err != nil {
		return nil, -1, err
	}
	return out.Bytes(), 0, nil
}

func zRecords(b []byte) []string {
	var out []string
	for _, r := range strings.Split(string(b), "\x00") {
		if r != "" {
			out = append(out, r)
		}
	}
	return out
}

// shortName: a DOS name (PROGRA~1) is another spelling of a file that Git
// lists by its long one.
var shortName = regexp.MustCompile(`~[0-9]`)

// snapshotExcludes are the paths that add -A must not touch: the submodules
// whose commit the index already moved away from base, which it would replace
// with the HEAD of the child, and the repositories inside untracked folders,
// which it would add as new submodules. Without a base, only the second ones.
func snapshotExcludes(env []string, top, base string) (excludes, nested []string, err error) {
	others, err := gitW(env, "--no-literal-pathspecs", "ls-files", "--others", "--exclude-standard", "--full-name", "-z", "--", ":/")
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for _, p := range zRecords([]byte(others)) {
		for i := 0; i < len(p); i++ {
			if p[i] != '/' || seen[p[:i]] {
				continue
			}
			dir := p[:i]
			seen[dir] = true
			full := filepath.Join(top, filepath.FromSlash(dir))
			if st, err := os.Lstat(full); err == nil && st.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if _, err := os.Stat(filepath.Join(full, ".git")); err == nil {
				nested = append(nested, ":(top,literal,exclude)"+dir)
			}
		}
	}
	if base == "" {
		return nil, nested, nil
	}
	diff, err := gitW(env, "-c", "diff.relative=false", "diff", "--cached", "--raw", "-z", "--no-renames", "--no-ext-diff",
		"--ignore-submodules=none", base, "--")
	if err != nil {
		return nil, nil, err
	}
	recs := strings.Split(diff, "\x00")
	for i := 0; i+1 < len(recs); i += 2 {
		f := strings.Fields(strings.TrimPrefix(recs[i], ":"))
		if len(f) >= 2 && f[1] == "160000" && !seen["\x00"+recs[i+1]] {
			seen["\x00"+recs[i+1]] = true
			excludes = append(excludes, ":(top,literal,exclude)"+recs[i+1])
		}
	}
	return excludes, nested, nil
}
