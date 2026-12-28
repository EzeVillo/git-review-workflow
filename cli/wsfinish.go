package main

// wsfinish.go: closing a review in a repository of its own, the output. That is
// `finish --workspace`, and any finish of an isolated review. The review stays
// open in its checkout, which this never touches.
//
// An output is on the reviewed tip, with the corrections and the Shared
// comments staged. refs/review-workspace/finish-tree is what it was given: an
// output without it is not complete.
//
// With --onto-source and --update-source the result ends in a linked worktree
// that has the branch of the PR: wsource.go.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type wsFinish struct {
	made     *undo  // deletes the output that this process created
	target   string // source, update-source, or "" when the output is the result
	shared   string // revision of the prepared Shared
	delivery string // the same, if the output delivers it; or "absent"
	input    string // "<head> <index> <files> <tip>" of a review in place, for clean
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
	tree, err := f.captureReview()
	if err != nil {
		return outcome{}, err
	}
	if err := f.lockSession(); err != nil {
		return outcome{}, err
	}
	if tree, err = f.addShared(tree); err != nil {
		return outcome{}, err
	}
	// Its identity and date do not matter: it only takes the files to the output.
	edit, err := commitNow("-c", "user.name=git review", "-c", "user.email=workspace@localhost", "-c", "commit.gpgSign=false",
		"commit-tree", tree, "-p", f.tip, "-m", "workspace finish correction")
	if err != nil {
		return outcome{}, err
	}
	top, held, err := f.createOutput(dir, edit)
	if err != nil {
		return outcome{}, err
	}
	// Until the review knows about the output, nothing can go on from it.
	defer held.run()
	w.made = held
	shield()
	return f.completeOutput(top)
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

// addShared adds to the tree the Shared comments that the output delivers, if
// there are any.
func (f *finCtx) addShared(tree string) (string, error) {
	s, w := f.saveCtx, f.ws
	if s.session == "" || s.context == "" {
		return tree, nil
	}
	shared := s.ccDir + "/shared.md"
	var err error
	if w.shared, err = docRevision(s.r.format, shared); err != nil || w.shared == "absent" {
		return tree, err
	}
	baseline, err := docRevision(s.r.format, s.ccDir+"/source-baseline.md")
	if err != nil || w.shared == baseline {
		return tree, err
	}
	if existsOrLink(s.ccDir + "/source-conflict") {
		return "", stopMsg("source and retained Shared changed separately; resolve both versions before delivery")
	}
	mode, blob, err := regularIn(f.tip, sharedPath)
	if err != nil {
		return "", err
	}
	if blob != baseline {
		return "", stopMsg("Shared baseline differs from the pinned review tip; prepared comments were preserved")
	}
	if _, now, err := regularIn(tree, sharedPath); err != nil {
		return "", err
	} else if now != blob {
		return "", stopMsg("this review changed " + sharedPath + " by hand and also has Shared comments to deliver; restore that file, and finish again")
	}
	stored, err := gitW(nil, "hash-object", "-w", "--no-filters", "--", shared)
	if err != nil {
		return "", err
	}
	if stored != w.shared {
		return "", stopMsg("Shared preparation changed while exporting")
	}
	w.delivery = stored
	index, held, err := scratchIndex(s.index)
	if err != nil {
		return "", stopMsg("could not create a temporary index")
	}
	defer held.run()
	_ = os.Remove(index) // read-tree does not take an empty one
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := gitW(env, "read-tree", tree); err != nil {
		return "", err
	}
	if _, err := gitW(env, "update-index", "--add", "--cacheinfo", mode+","+stored+","+sharedPath); err != nil {
		return "", err
	}
	assets, err := sharedAssets(s.ccDir, mustRead(shared))
	if err != nil {
		return "", err
	}
	if err := indexAssets(env, assets); err != nil {
		return "", err
	}
	return gitW(env, "write-tree")
}

// regularIn is the mode and the blob of a file in a tree, or "absent".
func regularIn(tree, path string) (mode, blob string, err error) {
	out, code, err := gitOut("--literal-pathspecs", "ls-tree", "--full-tree", tree, "--", path)
	if err != nil || code != 0 {
		return "", "", stopMsg("could not read " + path + " in " + tree)
	}
	if out == "" {
		return "100644", "absent", nil
	}
	entry := strings.Fields(out)
	if entry[0] != "100644" && entry[0] != "100755" {
		return "", "", stopMsg("Shared delivery destination is not a regular file")
	}
	return entry[0], entry[2], nil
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

// createOutput makes a repository with HEAD at the reviewed tip and the files
// of edit staged. The caller disarms the removal of what it made.
func (f *finCtx) createOutput(dir, edit string) (top string, held *undo, err error) {
	remote, err := f.reviewRemote()
	if err != nil {
		return "", nil, err
	}
	made := dir
	if dir == "" {
		if dir, err = stateDirectory(); err != nil {
			return "", nil, err
		}
		made = filepath.Dir(dir)
	}
	if os.Mkdir(dir, 0o777) != nil {
		return "", nil, stopMsg("workspace destination must be a new directory")
	}
	created := scratch(made)
	defer func() {
		if err != nil {
			created.run()
		}
	}()
	out := enter(dir)
	cmd := out.cmd("init", "-q", "--template=")
	cmd.Env = append(cmd.Env, "GIT_DEFAULT_HASH="+f.r.format)
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", nil, err
	}
	want, err := gitW(nil, "rev-parse", f.tip+"^{tree}", edit+"^{tree}")
	if err != nil {
		return "", nil, err
	}
	if _, err := out.plumb("fetch", "-q", "--no-tags", "--update-shallow",
		"--upload-pack=git -c uploadpack.allowAnySHA1InWant=true upload-pack", "--", f.r.gitdir, f.tip, edit); err != nil {
		return "", nil, err
	}
	if err := installRemote(out, remote); err != nil {
		return "", nil, err
	}
	for _, step := range [][]string{
		{"symbolic-ref", "HEAD", "refs/heads/review-fixes"},
		{"update-ref", "HEAD", f.tip},
		{"read-tree", "-m", "-u", edit},
	} {
		if _, err := out.plumb(step...); err != nil {
			return "", nil, err
		}
	}
	tree, err := out.plumb("write-tree")
	if err != nil {
		return "", nil, err
	}
	if got, err := out.git("rev-parse", f.tip+"^{tree}"); err != nil {
		return "", nil, err
	} else if got+"\n"+tree != want {
		return "", nil, stopMsg("the finished checkout differs from the review")
	}
	if err := verifyCheckout(out); err != nil {
		return "", nil, err
	}
	if top, err = out.git("rev-parse", "--show-toplevel"); err != nil {
		return "", nil, err
	}
	w := f.ws
	for _, kv := range [][2]string{
		{"finishowner", f.r.gitdir}, {"finishsource", f.r.cur}, {"finishsession", f.session},
		{"finishshared", w.shared}, {"finishdelivery", w.delivery}, {"finishtarget", w.target}, {"finishinput", w.input},
	} {
		if kv[1] == "" && kv[0] != "finishsession" {
			continue
		}
		if _, err := out.git("config", "--local", "reviewworkspace."+kv[0], kv[1]); err != nil {
			return "", nil, err
		}
	}
	for ref, oid := range map[string]string{"finish-tip": f.tip, "finish-tree": tree} {
		if _, err := out.plumb("update-ref", "refs/review-workspace/"+ref, oid); err != nil {
			return "", nil, err
		}
	}
	return top, created, nil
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

// ── Resume ──────────────────────────────────────────────────────────────────

// finishOutput is an output that some finish of this review left.
type finishOutput struct {
	repoAt
	gitdir string
}

// resumeWorkspace closes the review with an output that could not be published:
// the pending one, or the one at the given path.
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
	if err := f.checkOutput(out); err != nil {
		return outcome{}, err
	}
	top, err := out.git("rev-parse", "--show-toplevel")
	if err != nil {
		return outcome{}, err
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
	if _, code := out.try("cat-file", "-e", "refs/review-workspace/finish-tree^{tree}"); code != 0 {
		return nil, errUnfinished
	}
	return out, nil
}

// errUnfinished: an earlier version could stop in the middle of an output.
var errUnfinished = stopMsg("this finish did not complete; run git review finish --abort and finish again")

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
		w.made.disarm()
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
	var note []byte
	if f.advice {
		note = []byte("note: this checkout is still on " + f.r.cur + ", with the whole PR as uncommitted changes; do not switch branches here, " +
			"close it with git review clean --keep-fixes " + f.src + "\n")
	}
	return outcome{stdout: []byte(top + "\n"), stderr: note}, nil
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
