package main

// wsfinish.go: closing a review in a repository of its own, the output. That is
// `finish --workspace`, and any finish of an isolated review. The review stays
// open in its checkout, which this never touches.
//
// The corrections travel as a queue of commits on top of the reviewed tip: the
// ones of the files, and the Shared comments. The output replays them, so it
// can stop at a conflict and go on later, from a new output that starts with
// the resolution. Its files are in .git/review-workspace-finish:
//
//	<n>, <n>.pack  the correction (empty when there is none) and its objects
//	format         "tree"
//	progress       "<next> <count> <phase>"
//
// With --onto-source and --update-source the result ends in a linked worktree
// that has the branch of the PR: wsource.go.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type wsFinish struct {
	target   string // source, update-source, or "" when the output is the result
	shared   string // revision of the prepared Shared
	delivery string // the same, if the output delivers it; or "absent"
	input    string // "<head> <index> <files> <tip>" of a review in place, for clean
	queue    string // where this process prepares the corrections
	made     string // the repository it created
}

func (f *finCtx) finishWorkspace(dir string) (outcome, error) {
	w := &wsFinish{shared: "absent", delivery: "absent"}
	f.ws = w
	switch f.kind {
	case "onto":
		w.target = "source"
	case "update":
		w.target = "update-source"
	}
	if msg := f.historyError(); msg != "" {
		return outcome{}, stopMsg(msg)
	}
	if w.target != "" {
		state, err := f.sourceState()
		if err == nil {
			err = checkSource(f.src, state, f.kind == "update")
		}
		if err != nil {
			return outcome{}, err
		}
	}
	var err error
	if dir != "" {
		if dir, err = newDirectory(dir); err != nil {
			return outcome{}, err
		}
	}
	if err := f.enterRoot(); err != nil {
		return outcome{}, err
	}
	if f.scan, err = scanRepo("", f.top); err != nil {
		return outcome{}, err
	}
	if err := f.checkIndex(); err != nil {
		return outcome{}, err
	}
	if err := f.takeSession(f.r.cur); err != nil {
		return outcome{}, err
	}
	trees := make([]string, 1, 2)
	if trees[0], err = f.captureReview(); err != nil {
		return outcome{}, err
	}
	if err := f.lockSession(); err != nil {
		return outcome{}, err
	}
	held, err := f.openQueue()
	if err != nil {
		return outcome{}, err
	}
	defer held.run()
	// Shared goes last: a conflict in the code does not depend on it.
	shared, err := f.planOutputShared()
	if err != nil {
		return outcome{}, err
	}
	if shared != "" {
		trees = append(trees, shared)
	}
	for i, tree := range trees {
		if err := f.recordEdit(i+1, tree); err != nil {
			return outcome{}, err
		}
	}
	top, err := f.createOutput(dir, outputPlan{from: f.r.gitdir, start: f.tip, queue: w.queue, first: 1, count: len(trees)})
	if err != nil {
		return outcome{retained: w.made}, err
	}
	shield()
	return f.completeOutput(top)
}

func (f *finCtx) openQueue() (*undo, error) {
	path, held, err := scratchTemp(func() (string, error) { return mkdirTemp(f.r.gitdir + "/workspace-edits") })
	if err != nil {
		return nil, stopMsg("could not create a directory in " + f.r.gitdir)
	}
	f.ws.queue = path
	return held, nil
}

// captureReview is the tree of the files. In place, it also records what clean
// needs to know that the review did not change since.
func (f *finCtx) captureReview() (string, error) {
	state := func() (string, error) {
		head, err := gitW(nil, "rev-parse", "--verify", "HEAD")
		if err != nil {
			return "", err
		}
		index, err := gitW(nil, "write-tree")
		return head + " " + index, err
	}
	before, err := state()
	if err != nil {
		return "", err
	}
	tree, err := f.snapshot()
	if err != nil {
		return "", stopMsg("could not capture the review working tree")
	}
	if f.r.key("reviewworkspacepath") != "" {
		return tree, nil
	}
	after, err := state()
	if err != nil {
		return "", err
	}
	if after != before || !onBranch(f.r.cur) {
		return "", stopMsg("the checkout changed during the finish; try again")
	}
	f.ws.input = before + " " + tree + " " + f.tip
	return tree, nil
}

// planOutputShared decides whether the output delivers Shared, and returns the
// tree that does it.
func (f *finCtx) planOutputShared() (string, error) {
	s, w := f.saveCtx, f.ws
	if s.session == "" || s.context == "" {
		return "", nil
	}
	shared := s.ccDir + "/shared.md"
	var err error
	if w.shared, err = docRevision(s.r.format, shared); err != nil || w.shared == "absent" {
		return "", err
	}
	baseline, err := docRevision(s.r.format, s.ccDir+"/source-baseline.md")
	if err != nil || w.shared == baseline {
		return "", err
	}
	if existsOrLink(s.ccDir + "/source-conflict") {
		return "", stopMsg("source and retained Shared changed separately; resolve both versions before delivery")
	}
	out, code, err := gitOut("--literal-pathspecs", "ls-tree", "--full-tree", f.tip, "--", sharedPath)
	if err != nil || code != 0 {
		return "", stopMsg("could not read the reviewed tip")
	}
	mode, blob := "100644", "absent"
	if out != "" {
		entry := strings.Fields(out)
		if mode, blob = entry[0], entry[2]; mode != "100644" && mode != "100755" {
			return "", stopMsg("Shared delivery destination is not a regular file")
		}
	}
	if blob != baseline {
		return "", stopMsg("Shared baseline differs from the pinned review tip; prepared comments were preserved")
	}
	stored, err := gitW(nil, "hash-object", "-w", "--no-filters", "--", shared)
	if err != nil {
		return "", err
	}
	if stored != w.shared {
		return "", stopMsg("Shared preparation changed while exporting")
	}
	w.delivery = stored
	env := []string{"GIT_INDEX_FILE=" + w.queue + "/shared-index"}
	if _, err := gitW(env, "read-tree", f.tip); err != nil {
		return "", err
	}
	if _, err := gitW(env, "update-index", "--add", "--cacheinfo", mode+","+stored+","+sharedPath); err != nil {
		return "", err
	}
	return gitW(env, "write-tree")
}

// correctionArgs sign the commits of the queue. They never leave these
// repositories.
func correctionArgs(tree, parent, message string) []string {
	return []string{"-c", "user.name=git review", "-c", "user.email=workspace@localhost", "-c", "commit.gpgSign=false",
		"commit-tree", tree, "-p", parent, "-m", message}
}

// recordEdit writes the n-th correction of the queue: a commit on the tip and
// the objects that the tip does not have.
func (f *finCtx) recordEdit(n int, tree string) error {
	path := f.ws.queue + "/" + strconv.Itoa(n)
	failed := stopMsg("could not write " + path)
	base, err := gitW(nil, "rev-parse", "--verify", f.tip+"^{tree}")
	if err != nil {
		return err
	}
	if tree == base {
		if os.WriteFile(path, nil, 0o666) != nil {
			return failed
		}
		return nil
	}
	commit, err := commitNow(correctionArgs(tree, f.tip, "workspace finish correction")...)
	if err != nil {
		return err
	}
	if err := packInto(path+".pack", repoAt{env: os.Environ()}, commit+"\n^"+f.tip+"\n"); err != nil {
		return err
	}
	if os.WriteFile(path, []byte(commit+"\n"), 0o666) != nil {
		return failed
	}
	return nil
}

// packInto writes to path the objects of repo that revs lists.
func packInto(path string, repo repoAt, revs string) error {
	pack, err := os.Create(path)
	if err != nil {
		return stopMsg("could not write " + path)
	}
	cmd := repo.cmd("pack-objects", "--revs", "--stdout", "-q")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(revs), pack, os.Stderr
	err = gitResult(cmd)
	if pack.Close() != nil && err == nil {
		err = stopMsg("could not write " + path)
	}
	return err
}

func unpack(path string, repo repoAt) error {
	pack, err := os.Open(path)
	if err != nil {
		return stopMsg("could not read " + path)
	}
	defer pack.Close()
	cmd := repo.cmd("index-pack", "--stdin")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = pack, io.Discard, os.Stderr
	return gitResult(cmd)
}

// ── The directory of the output ─────────────────────────────────────────────

// newDirectory resolves a path that the user chose for a new repository.
func newDirectory(requested string) (string, error) {
	switch filepath.Base(requested) {
	case "", ".", "..", "/", `\`:
		return "", stopMsg("choose a new workspace directory")
	}
	path, err := filepath.Abs(nativePath(requested))
	if err != nil {
		return "", stopMsg("could not read the current directory")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", stopMsg("the parent directory of " + requested + " does not exist")
	}
	if insideRepo(parent) {
		return "", stopMsg("choose a directory outside existing Git repositories")
	}
	path = strings.TrimRight(filepath.ToSlash(parent), "/") + "/" + filepath.Base(path)
	if existsOrLink(path) {
		return "", stopMsg("workspace destination must be a new directory")
	}
	return path, nil
}

// stateDirectory is where an output goes when the user does not choose.
func stateDirectory() (string, error) {
	root, err := stateRoot("finishes")
	if err != nil {
		return "", err
	}
	parent, err := mkdirTemp(root + "/finish")
	if err != nil {
		return "", stopMsg("could not create a directory in " + root)
	}
	if real, err := filepath.EvalSymlinks(parent); err == nil {
		parent = real
	}
	return filepath.ToSlash(parent) + "/edits", nil
}

func mkdirTemp(prefix string) (string, error) {
	for i := 0; i < 100; i++ {
		name := tempName(prefix)
		err := os.Mkdir(name, 0o700)
		if err == nil || !errors.Is(err, os.ErrExist) {
			return name, err
		}
	}
	return "", errors.New("no free name for " + prefix)
}

// ── Creating the output ─────────────────────────────────────────────────────

// outputPlan is a queue to replay in a new repository.
type outputPlan struct {
	from         string // the Git directory that has start
	start        string // the commit whose files it starts with, on top of the tip
	queue        string
	first, count int
}

// createOutput makes a repository with HEAD at the reviewed tip and replays the
// queue, which leaves the corrections staged. Once there is something to
// resume, the review remembers the output.
func (f *finCtx) createOutput(dir string, p outputPlan) (string, error) {
	w := f.ws
	remote, err := f.reviewRemote()
	if err != nil {
		return "", err
	}
	if dir == "" {
		if dir, err = stateDirectory(); err != nil {
			return "", err
		}
	}
	if os.Mkdir(dir, 0o777) != nil {
		return "", stopMsg("workspace destination must be a new directory")
	}
	w.made = dir
	armUndo(outcome{retained: dir}.keepNote)
	out := enter(dir)
	cmd := out.cmd("init", "-q", "--template=")
	cmd.Env = append(cmd.Env, "GIT_DEFAULT_HASH="+f.r.format)
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", err
	}
	fetch := []string{"fetch", "-q", "--no-tags", "--update-shallow",
		"--upload-pack=git -c uploadpack.allowAnySHA1InWant=true upload-pack", "--", p.from, f.tip}
	if p.start != f.tip {
		fetch = append(fetch, p.start)
	}
	if _, err := out.plumb(fetch...); err != nil {
		return "", err
	}
	trees := []string{"rev-parse", f.tip + "^{tree}", p.start + "^{tree}"}
	want, err := repoAt{env: os.Environ()}.git(append([]string{"--git-dir=" + p.from}, trees...)...)
	if err != nil {
		return "", err
	}
	if got, err := out.git(trees...); err != nil {
		return "", err
	} else if got != want {
		return "", stopMsg("the imported commits differ from the selected workspace trees")
	}
	if err := installRemote(out, remote); err != nil {
		return "", err
	}
	for _, step := range [][]string{
		{"symbolic-ref", "HEAD", "refs/heads/review-fixes"},
		{"update-ref", "HEAD", f.tip},
		{"read-tree", "-m", "-u", p.start},
	} {
		if _, err := out.plumb(step...); err != nil {
			return "", err
		}
	}
	index, err := out.plumb("write-tree")
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(want, "\n"+index) {
		return "", stopMsg("the workspace index differs from the selected tree")
	}
	if err := verifyCheckout(out); err != nil {
		return "", err
	}
	top, err := out.git("rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	for _, kv := range [][2]string{
		{"finishowner", f.r.gitdir}, {"finishsource", f.r.cur}, {"finishsession", f.session},
		{"finishshared", w.shared}, {"finishdelivery", w.delivery}, {"finishtarget", w.target}, {"finishinput", w.input},
	} {
		if kv[1] == "" && kv[0] != "finishsession" {
			continue
		}
		if _, err := out.git("config", "--local", "reviewworkspace."+kv[0], kv[1]); err != nil {
			return "", err
		}
	}
	return top, f.replayQueue(out, top, p)
}

// reviewRemote is the remote of the checkout that opened the review, as Git
// resolves it there: "fetch <url>" and "push <url>" records. Relative paths
// hang from that checkout.
func (f *finCtx) reviewRemote() (map[string][]string, error) {
	home := repoAt{env: withoutEnv(localRepoEnv...)}
	if origin := f.r.storeDir(); origin != f.r.gitdir {
		list, code := home.try("worktree", "list", "--porcelain")
		if code != 0 {
			return nil, stopMsg("could not list the worktrees")
		}
		for _, line := range strings.Split(list, "\n") {
			root, ok := strings.CutPrefix(line, "worktree ")
			if !ok {
				continue
			}
			if dir, code := enter(root).try("rev-parse", "--absolute-git-dir"); code == 0 && dir == origin {
				home = enter(root)
				break
			}
		}
		if home.dir == "" {
			return nil, stopMsg("the checkout that opened this review is gone; its remote could not be read")
		}
	}
	name := f.extra["reviewworkflow.remote"]
	if name == "" || name == "\x00novalue" {
		name = "origin"
	}
	fetch, code := home.try("remote", "get-url", "--all", name)
	if code != 0 {
		name = "origin"
		if fetch, code = home.try("remote", "get-url", "--all", name); code != 0 {
			return nil, nil
		}
	}
	push, code := home.try("remote", "get-url", "--push", "--all", name)
	if code != 0 {
		return nil, stopMsg("could not read the workspace push URLs")
	}
	root, err := home.git("rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	urls := func(list string) []string {
		all := strings.Split(list, "\n")
		for i, url := range all {
			host, _, _ := strings.Cut(url, "/")
			if url != "" && url[0] != '/' && url[0] != '\\' && !strings.Contains(host, ":") {
				all[i] = root + "/" + url
			}
		}
		return all
	}
	return map[string][]string{"fetch": urls(fetch), "push": urls(push)}, nil
}

// installRemote writes the URLs that Git does not already resolve by itself,
// with the insteadOf of the user.
func installRemote(out repoAt, remote map[string][]string) error {
	if remote == nil {
		return nil
	}
	for _, route := range []string{"fetch", "push"} {
		key, get := "remote.origin.url", []string{"remote", "get-url", "--all", "origin"}
		if route == "push" {
			key, get = "remote.origin.pushurl", []string{"remote", "get-url", "--push", "--all", "origin"}
		}
		want := strings.Join(remote[route], "\n")
		if now, code := out.try(get...); code == 0 && now == want {
			continue
		}
		for _, url := range remote[route] {
			if _, err := out.git("config", "--local", "--add", key, url); err != nil {
				return err
			}
		}
		if now, code := out.try(get...); code != 0 || now != want {
			return stopMsg("could not preserve the effective workspace " + route + " URLs")
		}
	}
	return nil
}

var errExact = stopMsg("the filesystem could not represent the checkout exactly")

// verifyCheckout compares the files on disk with the index: a file system that
// ignores case or lacks links can lose some. Submodules and paths outside a
// sparse checkout do not count.
func verifyCheckout(repo repoAt) error {
	if _, code := repo.try("diff-files", "--quiet", "--ignore-submodules=all", "--"); code != 0 {
		return errExact
	}
	listed, err := repo.git("-c", "core.quotePath=true", "ls-files", "-t", "--stage")
	if err != nil {
		return err
	}
	var index []string
	for _, line := range nonEmptyLines(listed) {
		meta, path, _ := strings.Cut(line, "\t")
		if meta = strings.TrimPrefix(meta, "H "); !strings.HasPrefix(meta, "S ") && !strings.HasPrefix(meta, "160000 ") {
			index = append(index, path)
		}
	}
	gitdir, err := repo.git("rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	// With an index that does not exist, every file is another one.
	repo.env = append(slices.Clone(repo.env), "GIT_INDEX_FILE="+gitdir+"/workspace-verify.empty-index")
	found, err := repo.git("-c", "core.quotePath=true", "-c", "core.ignoreCase=false", "ls-files", "--others")
	if err != nil {
		return err
	}
	disk := nonEmptyLines(found)
	slices.Sort(index)
	slices.Sort(disk)
	if !slices.Equal(index, disk) {
		return errExact
	}
	return nil
}

// ── Replaying the queue ─────────────────────────────────────────────────────

func (f *finCtx) replayQueue(out repoAt, top string, p outputPlan) error {
	q := out.dir + "/.git/review-workspace-finish"
	failed := stopMsg("could not write " + q)
	if os.Mkdir(q, 0o777) != nil || os.WriteFile(q+"/format", []byte("tree\n"), 0o666) != nil {
		return failed
	}
	for i := p.first; i <= p.count; i++ {
		name := strconv.Itoa(i)
		if copyComments(p.queue+"/"+name, q+"/"+name) != nil {
			return failed
		}
		if len(mustRead(q+"/"+name)) > 0 && copyComments(p.queue+"/"+name+".pack", q+"/"+name+".pack") != nil {
			return failed
		}
	}
	if _, err := out.plumb("update-ref", "refs/review-workspace/finish-tip", f.tip); err != nil {
		return err
	}
	progress := func(next int, phase string) error {
		line := fmt.Sprintf("%d %d %s\n", next, p.count, phase)
		if os.WriteFile(q+"/progress.next", []byte(line), 0o666) != nil || moveComments(q+"/progress.next", q+"/progress") != nil {
			return failed
		}
		return nil
	}
	if err := progress(p.first, "ready"); err != nil {
		return err
	}
	if err := gitConfig("branch."+f.r.cur+".reviewworkspacepending", top); err != nil {
		return err
	}
	for i := p.first; i <= p.count; i++ {
		correction := strings.TrimSpace(string(mustRead(q + "/" + strconv.Itoa(i))))
		if correction != "" {
			start, err := out.plumb("write-tree")
			if err != nil {
				return err
			}
			if err := progress(i, "applying"); err != nil {
				return err
			}
			if err := replay(out, q+"/"+strconv.Itoa(i)+".pack", correction, start); err != nil {
				return replayFailed(out, i, start, progress)
			}
		}
		if err := progress(i+1, "ready"); err != nil {
			return err
		}
	}
	if err := verifyCheckout(out); err != nil {
		return stopMsg("the filesystem could not represent the finished index exactly")
	}
	tree, err := out.plumb("write-tree")
	if err != nil {
		return err
	}
	if _, err := out.plumb("update-ref", "refs/review-workspace/finish-tree", tree); err != nil {
		return err
	}
	return progress(p.count+1, "complete")
}

// replay applies a correction to the index and the files. Over anything but
// the tree it was made on, it is a merge.
func replay(out repoAt, pack, correction, start string) error {
	if err := unpack(pack, out); err != nil {
		return err
	}
	info, err := out.git("show", "-s", "--format=%P %T", correction)
	if err != nil {
		return err
	}
	base, theirs, _ := strings.Cut(info, " ")
	tree, err := out.git("rev-parse", "--verify", base+"^{tree}")
	if err != nil {
		return err
	}
	if start == tree {
		_, err := out.plumb("read-tree", "-m", "-u", start, theirs)
		return err
	}
	ours, err := repoAt{dir: out.dir, env: undatedEnv(out.env)}.git(correctionArgs(start, base, "workspace finish current tree")...)
	if err != nil {
		return err
	}
	cmd := out.cmd("-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "-c", "merge.renames=true",
		"-c", "merge.renormalize=false", "merge-recursive", base, "--", ours, correction)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return gitResult(cmd)
}

// replayFailed leaves a conflict for --resume. If the output did not change,
// the same correction can be tried again.
func replayFailed(out repoAt, i int, start string, progress func(int, string) error) error {
	unmerged, err := out.git("ls-files", "--unmerged")
	if err != nil {
		return err
	}
	if unmerged != "" {
		if err := progress(i+1, "conflict"); err != nil {
			return err
		}
		return stopMsg("resolve and stage the conflict, then run git review finish --resume from the original review")
	}
	tree, err := out.plumb("write-tree")
	if err != nil {
		return err
	}
	if _, code := out.try("diff-files", "--quiet", "--ignore-submodules=all", "--"); tree != start || code != 0 {
		return stopMsg("replay failed after changing the output; inspect it and retry finish from the original workspaces")
	}
	if err := progress(i, "ready"); err != nil {
		return err
	}
	return stopMsg("could not replay the correction; git review finish --resume can retry it")
}

// ── Resume ──────────────────────────────────────────────────────────────────

// finishOutput is an output that some finish of this review left.
type finishOutput struct {
	repoAt
	gitdir       string
	first, count int
	phase        string
}

// resumeWorkspace goes on from the pending output or, with resolved, closes the
// review with an output that is complete.
func (f *finCtx) resumeWorkspace(resolved string) (outcome, error) {
	if err := f.readTarget(); err != nil {
		return outcome{}, err
	}
	if err := f.checkOpen(); err != nil {
		return outcome{}, err
	}
	if err := f.readShape(); err != nil {
		return outcome{}, err
	}
	if err := f.loadRefs(); err != nil {
		return outcome{}, err
	}
	if msg := f.historyError(); msg != "" {
		return outcome{}, stopMsg(msg)
	}
	path := f.r.key("reviewworkspacepending")
	if resolved != "" {
		abs, err := filepath.Abs(nativePath(resolved))
		if err != nil {
			return outcome{}, stopMsg("could not read the current directory")
		}
		path = filepath.ToSlash(abs)
	}
	if path == "" {
		return outcome{}, stopMsg("no pending finish workspace")
	}
	if err := f.enterRoot(); err != nil {
		return outcome{}, err
	}
	if err := f.takeSession(f.r.cur); err != nil {
		return outcome{}, err
	}
	if err := f.lockSession(); err != nil {
		return outcome{}, err
	}
	out, err := f.openOutput(path, false)
	if err != nil {
		return outcome{}, err
	}
	f.ws = &wsFinish{target: out.get("reviewworkspace.finishtarget"), shared: out.get("reviewworkspace.finishshared"),
		delivery: out.get("reviewworkspace.finishdelivery"), input: out.get("reviewworkspace.finishinput")}
	if f.ws.delivery == "" || f.ws.target != "" && f.ws.target != "source" && f.ws.target != "update-source" {
		return outcome{}, stopMsg("invalid destination in the finish workspace")
	}
	held, err := f.openQueue()
	if err != nil {
		return outcome{}, err
	}
	defer held.run()
	if out.phase == "complete" {
		if err := f.checkOutput(out); err != nil {
			return outcome{}, err
		}
		top, err := out.git("rev-parse", "--show-toplevel")
		if err != nil {
			return outcome{}, err
		}
		return f.completeOutput(top)
	}
	if resolved != "" {
		return outcome{}, stopMsg("resume the finish workspace before closing the review")
	}
	checkpoint, err := f.checkResolution(out)
	if err != nil {
		return outcome{}, err
	}
	top, err := f.createOutput("", outputPlan{from: out.gitdir, start: checkpoint,
		queue: out.gitdir + "/review-workspace-finish", first: out.first, count: out.count})
	if err != nil {
		return outcome{retained: f.ws.made}, err
	}
	shield()
	return f.completeOutput(top)
}

// openOutput checks that the repository at path is an output of this review.
// anywhere is for a command that can run outside the checkout of the review.
func (f *finCtx) openOutput(path string, anywhere bool) (*finishOutput, error) {
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return nil, stopMsg("the finish output at " + path + " is gone; run git review finish --abort to reopen the review")
	}
	out := &finishOutput{repoAt: enter(path)}
	prefix, err := out.git("rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	if prefix != "" {
		return nil, stopMsg("use the root of the finish workspace")
	}
	tip, _ := out.try("rev-parse", "--verify", "--quiet", "refs/review-workspace/finish-tip")
	if !anywhere && out.get("reviewworkspace.finishowner") != f.r.gitdir || out.get("reviewworkspace.finishsource") != f.r.cur ||
		out.get("reviewworkspace.finishsession") != f.session || tip != f.tip {
		return nil, stopMsg("finish workspace belongs to another review")
	}
	if out.gitdir, err = out.git("rev-parse", "--absolute-git-dir"); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(out.gitdir + "/review-workspace-finish/progress")
	if err != nil {
		return nil, stopMsg("workspace finish progress is missing")
	}
	line := strings.Split(strings.TrimRight(string(raw), "\n"), " ")
	bad := stopMsg("invalid workspace finish progress")
	if len(line) != 3 {
		return nil, bad
	}
	var err1, err2 error
	out.first, err1 = strconv.Atoi(line[0])
	out.count, err2 = strconv.Atoi(line[1])
	if err1 != nil || err2 != nil {
		return nil, bad
	}
	switch out.phase = line[2]; out.phase {
	case "ready", "applying", "conflict", "complete":
		return out, nil
	}
	return nil, bad
}

// checkOutput: the user can have edited a complete output, but it is still on
// the reviewed tip.
func (f *finCtx) checkOutput(out *finishOutput) error {
	if head, _ := out.try("rev-parse", "HEAD"); head != f.tip {
		return stopMsg("finish workspace HEAD changed")
	}
	refs := map[string]bool{}
	list, err := out.git("for-each-ref", "--format=%(refname)", replaceBase())
	if err != nil {
		return err
	}
	for _, ref := range nonEmptyLines(list) {
		refs[ref] = true
	}
	if msg := alteredHistory(replaced(refs), out.gitdir+"/info/grafts"); msg != "" {
		return stopMsg(msg)
	}
	reviewed, err := gitW(nil, "rev-parse", "--verify", f.tip+"^{tree}")
	if err != nil {
		return err
	}
	if tree, _ := out.try("rev-parse", "--verify", f.tip+"^{tree}"); tree != reviewed {
		return stopMsg("the finish workspace was based on a different reviewed tree")
	}
	return nil
}

// checkResolution commits the resolution of a conflict, so that another output
// can start from it.
func (f *finCtx) checkResolution(out *finishOutput) (string, error) {
	format, err := os.ReadFile(out.gitdir + "/review-workspace-finish/format")
	if strings.TrimSpace(string(format)) != "tree" || err != nil {
		return "", stopMsg("this output comes from an older version; run git review finish --abort and finish again")
	}
	if out.phase == "applying" {
		return "", stopMsg("workspace finish was interrupted during replay; inspect this output and retry finish from the original workspaces")
	}
	if head, _ := out.try("rev-parse", "--verify", "HEAD"); head != f.tip {
		return "", stopMsg("workspace output HEAD changed; keep the resolution staged at the original tip")
	}
	unmerged, err := out.git("ls-files", "--unmerged")
	if err != nil {
		return "", err
	}
	if unmerged != "" {
		return "", stopMsg("resolve and stage all conflicts before resuming")
	}
	if _, code := out.try("diff-files", "--quiet", "--ignore-submodules=dirty", "--"); code != 0 {
		return "", stopMsg("stage your resolution before resuming")
	}
	tree, err := out.git("write-tree")
	if err != nil {
		return "", err
	}
	if err := checkMarkers(out.repoAt, f.tip+"^{tree}", tree); err != nil {
		return "", err
	}
	return repoAt{dir: out.dir, env: undatedEnv(out.env)}.git(correctionArgs(tree, f.tip, "workspace finish checkpoint")...)
}

// checkMarkers refuses a tree with conflict markers that from does not have.
func checkMarkers(repo repoAt, from, to string) error {
	repo.env = append(slices.Clone(repo.env), "LC_ALL=C")
	out, code := repo.try("-c", "core.whitespace=-blank-at-eol,-blank-at-eof,-space-before-tab", "-c", "diff.relative=false",
		"diff", "--check", "--no-color", "--no-ext-diff", "--no-textconv", from, to, "--")
	if code == 0 {
		return nil
	}
	if code != 2 {
		return stopMsg("could not check the finish resolution")
	}
	msg := ""
	for _, line := range nonEmptyLines(out) {
		if strings.HasSuffix(strings.TrimRight(line, "\r"), ": leftover conflict marker") {
			msg += "\n" + line
		}
	}
	if msg == "" {
		return nil
	}
	return stopMsg("resolve the remaining conflict markers before continuing the finish:" + msg)
}

// ── Completing the finish ───────────────────────────────────────────────────

// completeOutput closes the review with the output at top: it publishes the
// branch of the PR if the finish goes there, and then the comments. Each step
// is recorded, so a retry takes up where it stopped.
func (f *finCtx) completeOutput(top string) (outcome, error) {
	w, s := f.ws, f.saveCtx
	prepared := "absent"
	var err error
	if s.ccDir != "" {
		if prepared, err = docRevision(s.r.format, s.ccDir+"/shared.md"); err != nil {
			return outcome{}, err
		}
	}
	released := &releasedShared{}
	if prepared == "absent" && s.context != "" {
		if released, err = s.releasedShared(); err != nil {
			return outcome{}, err
		}
	}
	if w.shared != firstNonEmpty(released.revision, prepared) {
		return outcome{}, stopMsg("prepared Shared comments changed since this workspace was created")
	}
	if w.delivery != "absent" {
		if _, err := f.outputShared(top); err != nil {
			return outcome{}, err
		}
	}
	if !onBranch(f.r.cur) {
		return outcome{}, stopMsg("review branch changed during finish")
	}
	if released.revision == "" {
		// --resume can name another complete output: a retry has to find it.
		if err := gitConfig("branch."+f.r.cur+".reviewworkspacepending", top); err != nil {
			return outcome{}, err
		}
	}
	if w.target != "" {
		if top, err = f.publishSource(top); err != nil {
			return outcome{}, err
		}
	}
	if released.revision != "" && released.root != top {
		return outcome{}, stopMsg("the Shared delivery was published in another finish checkout; resume that output")
	}
	if s.context != "" && released.revision == "" {
		if err := f.publishOutput(top, prepared); err != nil {
			return outcome{}, err
		}
	}
	if err := gitConfig("branch."+f.r.cur+".reviewworkspacefinish", top); err != nil {
		return outcome{}, err
	}
	if code, err := gitExit("config", "--unset-all", "branch."+f.r.cur+".reviewworkspacepending"); err != nil || code != 0 && code != 5 {
		return outcome{}, stopMsg("could not update the review metadata")
	}
	return outcome{stdout: []byte(top + "\n")}, nil
}

// releasedShared is the Shared that an earlier try of this finish already
// published, and where. A retry can come after the session let go of it.
type releasedShared struct{ revision, root string }

func (s *saveCtx) releasedShared() (*releasedShared, error) {
	none := &releasedShared{}
	result, err := s.resultDir(s.context)
	if err != nil || result == "" {
		return none, err
	}
	session, err := s.manifestField(result+"/manifest", "session")
	if err != nil {
		return none, err
	}
	workspace, err := s.manifestField(result+"/delivery", "workspace")
	if err != nil || session != s.session || workspace != "1" {
		return none, err
	}
	var r releasedShared
	if r.revision, err = s.manifestField(result+"/manifest", "shared_revision"); err != nil {
		return none, err
	}
	r.root, err = s.manifestField(result+"/delivery", "root")
	return &r, err
}

// publishOutput publishes the comments of a review that top received.
func (f *finCtx) publishOutput(top, prepared string) error {
	s, w := f.saveCtx, f.ws
	branch, err := enter(top).git("symbolic-ref", "HEAD")
	if err != nil {
		return err
	}
	branch = strings.TrimPrefix(branch, "refs/heads/")
	d := delivery{state: "unchanged", branch: branch, source: f.r.cur, root: top, index: "absent", workspace: true}
	if w.delivery != "absent" {
		d.state = "delivered"
		if d.staged, err = f.outputShared(top); err != nil {
			return err
		}
	}
	result, err := s.planReview(f.sessionRef)
	if err != nil {
		return err
	}
	if err := s.writeDelivery(d); err != nil {
		return err
	}
	if prepared != "absent" {
		// The output has its own objects: this keeps the Shared here, too,
		// until the review is gone.
		if _, err := gitW(nil, "hash-object", "-w", "--no-filters", "--", s.ccDir+"/shared.md"); err != nil {
			return err
		}
		if err := gitNoOut("-c", "core.hooksPath=/dev/null", "update-ref", sharedUndoRef(f.r.cur), prepared); err != nil {
			return err
		}
	}
	if err := s.publish(result); err != nil {
		return err
	}
	return s.release("", func(staged string) error {
		now, err := f.outputShared(top)
		if err == nil && now != staged {
			err = stopMsg("the staged Shared comments differ from the prepared delivery")
		}
		return err
	})
}

// outputShared is the index entry of the Shared that the output received. The
// file has to be the same one, as Git writes it there.
func (f *finCtx) outputShared(top string) (string, error) {
	out, blob := enter(top), f.ws.delivery
	entry, err := out.git("ls-files", "--stage", "--", sharedPath)
	if err != nil {
		return "", err
	}
	if entry != "100644 "+blob+" 0\t"+sharedPath && entry != "100755 "+blob+" 0\t"+sharedPath {
		return "", stopMsg("the staged Shared comments differ from the prepared delivery")
	}
	path := top + "/" + sharedPath
	revision, err := docRevision(f.r.format, path)
	if err != nil || revision == blob {
		return entry, err
	}
	cmd := out.cmd("cat-file", "blob", blob)
	cmd.Stderr = os.Stderr
	text, err := cmd.Output()
	if err != nil {
		return "", stopMsg("could not read the delivered Shared comments (" + blob + ")")
	}
	if !eolConversion(top) || !sameButEndings(text, mustRead(path)) {
		return "", stopMsg("Shared changed after staging; the preparation was preserved")
	}
	return entry, nil
}
