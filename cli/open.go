package main

// open.go: what start and compare do the same way. Create review/<name> at the
// tip, switch to it, stage the range, and prepare its comments; or undo all of
// it when the switch fails.

import (
	"fmt"
	"os"
	"strings"
)

// opening is a review about to exist. Nothing is written until attach.
type opening struct {
	kind                   string // review or compare
	name, tip, lower       string
	top, gitdir, format    string // gitdir keeps the comments and drafts
	icase, managed         bool   // managed: the new checkout of --isolated
	nested                 bool   // there are nested checkouts
	returnRef, returnOID   string // where HEAD is now; the ref is empty when detached
	source, base, fullBase string // how the comments find their context
	rangeRef, rangeOID     string // the commit that keeps the range alive
	rangeOld               string

	comments      *cmState
	commentsAdder *adder
	commentsPlan  *matPlan
	commentsErr   error
}

func (o *opening) branch() string { return "review/" + o.name }

// readCheckout fills what an opening takes from the checkout it runs in.
func readCheckout() (o opening, err error) {
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format")
	if err != nil || code != 0 {
		return o, stopMsg("not a git repository")
	}
	gitdir, format, _ := strings.Cut(strings.TrimSuffix(string(out), "\n"), "\n")
	o.format = parseFormat(format)
	top, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 || top == "" {
		return o, stopMsg("this repository has no working tree")
	}
	o.top = top
	if o.returnRef, o.returnOID, err = readHead(); err != nil {
		return o, err
	}
	// An isolated checkout keeps its comments and drafts where it was opened.
	o.gitdir, err = persistenceGitdir(gitdir)
	return o, err
}

// readHead returns the branch that HEAD names, empty when it is detached, and
// its commit, empty on a branch with no commits.
func readHead() (ref, oid string, err error) {
	ref, code, err := gitOut("symbolic-ref", "--quiet", "HEAD")
	// Both answer no with 1: any other code is that they could not tell.
	if err != nil || code > 1 {
		return "", "", stopMsg("could not read the current checkout")
	}
	if code != 0 {
		ref = ""
	}
	if oid, code, err = gitOut("rev-parse", "--verify", "--quiet", "HEAD"); err != nil || code > 1 {
		return "", "", stopMsg("could not read the current checkout")
	}
	if code != 0 {
		oid = ""
	}
	if ref == "" && oid == "" {
		return "", "", stopMsg("could not read the current checkout")
	}
	if ref != "" && !strings.HasPrefix(ref, "refs/heads/") {
		return "", "", stopMsg("HEAD points to " + ref + ", which is not a branch; switch to a branch first")
	}
	return ref, oid, nil
}

// guard refuses a checkout that would lose files, before writing anything. A
// managed checkout was already verified when it was created.
func (o *opening) guard() error {
	if o.managed {
		return nil
	}
	guard := &saveCtx{top: o.top, checkoutTree: o.tip, icase: o.icase}
	return guard.guardCheckout()
}

// pin keeps the commits of the range reachable while the review exists.
func (o *opening) pin(ref, oid string) error {
	o.rangeRef, o.rangeOID = ref, oid
	old, code, err := gitOut("rev-parse", "--verify", "--quiet", ref)
	if err != nil {
		return stopMsg("could not read the previous range")
	}
	if code == 0 {
		o.rangeOld = old
	}
	return nil
}

// attach creates the branch and stages the range. When it fails, the checkout
// is back where it was, or the branch stays and the message says so.
func (o *opening) attach() (wrote bool, err error) {
	ref := "refs/heads/" + o.branch()
	if o.managed {
		if err := matchSeed(o.tip); err != nil {
			return false, err
		}
	}
	undo := armUndo(func() {
		if oidIs(ref, o.tip) {
			o.cancel()
		}
	})
	script := fmt.Sprintf("create %s %s\n", ref, o.tip)
	switch {
	case o.rangeRef == "":
	case o.rangeOld != "":
		script += fmt.Sprintf("update %s %s %s\n", o.rangeRef, o.rangeOID, o.rangeOld)
	default:
		script += fmt.Sprintf("create %s %s\n", o.rangeRef, o.rangeOID)
	}
	if gitStdin(script, "update-ref", "--no-deref", "-m", "branch: Created from "+o.tip, "--stdin") != nil {
		undo.disarm()
		return false, stopMsg("could not create " + o.branch())
	}
	if _, err := gitW(nil, "switch", "--no-guess", "--no-overwrite-ignore", "-q", o.branch()); err != nil {
		undo.run()
		return true, stopMsg("could not switch to " + o.branch())
	}
	// The files already changed: what is left is completed even on Ctrl+C.
	shield()
	if _, err := gitW(nil, "reset", "-q", "--soft", o.lower); err != nil {
		undo.run()
		return true, stopMsg("could not stage " + o.branch())
	}
	return true, nil
}

func (o *opening) configure(settings [][2]string) error {
	if !o.managed {
		back := [2]string{"reviewreturncommit", o.returnOID}
		if o.returnRef != "" {
			back = [2]string{"reviewreturn", strings.TrimPrefix(o.returnRef, "refs/heads/")}
		}
		settings = append(settings, back)
	}
	for _, kv := range settings {
		if _, err := gitW(nil, "config", "branch."+o.branch()+"."+kv[0], kv[1]); err != nil {
			o.close()
			return stopMsg("could not write the settings of " + o.branch())
		}
	}
	return nil
}

// close undoes an attach that ended well. A review with only part of its
// settings cannot be finished, and abort would not take it for one.
func (o *opening) close() {
	if _, err := gitW(nil, "reset", "-q", "--soft", o.tip); err != nil {
		return
	}
	o.cancel()
	if exists, err := refExists("refs/heads/" + o.branch()); err == nil && !exists {
		gitQuiet("config", "--remove-section", "branch."+o.branch())
	}
}

// cancel goes back to where the checkout was and deletes the new branch. If a
// hook left changes, the branch is kept: it is the only way back to them.
func (o *opening) cancel() {
	branch := "refs/heads/" + o.branch()
	cur, _, err := gitOut("symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		cur = ""
	}
	if cur == branch {
		if !o.restore() {
			fmt.Fprintf(os.Stderr, "error: %s was kept because the original checkout could not be safely restored\n", o.branch())
			return
		}
	} else if cur != o.returnRef || o.returnOID != "" && !oidIs("HEAD", o.returnOID) {
		fmt.Fprintf(os.Stderr, "error: %s was kept because the checkout changed during the review operation\n", o.branch())
		return
	}
	script := fmt.Sprintf("delete %s %s\n", branch, o.tip)
	switch {
	case o.rangeRef == "":
	case o.rangeOld != "":
		script += fmt.Sprintf("update %s %s %s\n", o.rangeRef, o.rangeOld, o.rangeOID)
	default:
		script += fmt.Sprintf("delete %s %s\n", o.rangeRef, o.rangeOID)
	}
	if gitStdin(script, "update-ref", "--no-deref", "--stdin") != nil {
		fmt.Fprintf(os.Stderr, "error: could not undo creation of %s\n", o.branch())
	}
}

// restore switches back with hooks disabled, only while the tree is still the
// one of the tip and the original branch did not move.
func (o *opening) restore() bool {
	if !oidIs("HEAD", o.tip) {
		return false
	}
	if _, code, err := git("diff", "--quiet", "--ignore-submodules=none"); err != nil || code != 0 {
		return false
	}
	if _, code, err := git("diff", "--cached", "--quiet", "--ignore-submodules=none", o.tip); err != nil || code != 0 {
		return false
	}
	untracked, code, err := git("ls-files", "--others", "--exclude-standard")
	if err != nil || code != 0 || len(untracked) != 0 {
		return false
	}
	back := []string{"-c", "core.hooksPath=/dev/null", "switch", "--no-guess", "--no-overwrite-ignore", "-q"}
	name := strings.TrimPrefix(o.returnRef, "refs/heads/")
	switch {
	case o.returnRef == "":
		back = append(back, "--detach", o.returnOID)
	case o.returnOID == "":
		back = append(back, "--orphan", name)
	case !oidIs(o.returnRef, o.returnOID):
		return false
	default:
		back = append(back, name)
	}
	// The hook may have left ignored files in the way of the original tree.
	if o.returnOID != "" && !restoreGuard(o.top, o.returnOID, o.icase) {
		return false
	}
	_, err = gitW(nil, back...)
	return err == nil
}

// planComments resolves which comments the review opens with and runs every
// refusal, before the review exists. With a stored context or a document on the
// tip it materializes them; otherwise the session starts empty. A failure is
// kept for openComments: a review opens without comments rather than not at
// all.
func (o *opening) planComments() { o.commentsErr = o.resolveComments() }

func (o *opening) resolveComments() error {
	_, code, err := git("cat-file", "-e", o.tip+":.review/comments.md")
	if err != nil {
		return stopMsg("could not read the comments of the branch")
	}
	hasDoc := code == 0
	cm := &cmState{
		gitdir: o.gitdir, format: o.format, branch: o.branch(), kind: o.kind, mode: "whole",
		source: o.source, target: o.base, tip: o.tip, fullBase: o.fullBase, identity: "fresh", scope: "active",
	}
	if err := cm.store().safeCommentsPath(cm.root() + "/sessions"); err != nil {
		return err
	}
	ents, err := os.ReadDir(cm.root() + "/contexts")
	if err != nil && !os.IsNotExist(err) {
		return stopMsg("could not read the stored comments")
	}
	if !hasDoc && len(ents) == 0 {
		return nil
	}
	if locks, err := os.ReadDir(cm.root() + "/locks"); err == nil && len(locks) > 0 {
		return errCommentsLocked
	}
	ad := newAdder(addArgs{})
	if err := ad.resolve(cm); err != nil {
		return err
	}
	if cm.identity == "resolved" || (cm.identity == "fresh" && cm.seed) {
		var mp matPlan
		if err := ad.planMaterialize(cm, &mp); err != nil {
			return err
		}
		o.comments, o.commentsAdder, o.commentsPlan = cm, ad, &mp
	}
	return nil
}

// openComments runs once the review exists, and returns what to say when it
// could not.
func (o *opening) openComments() []byte {
	err := o.commentsErr
	if err == nil {
		err = o.writeComments()
	}
	if err == nil {
		return nil
	}
	return []byte("error: " + strings.TrimPrefix(err.Error(), "error: ") +
		"\nnote: comments could not be prepared; their original documents were preserved\n")
}

func (o *opening) writeComments() error {
	// A hook of the switch could have changed what was just written.
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	prefix := "branch." + o.branch() + "."
	if cfg.get(prefix+"reviewsource") == "" || cfg.get(prefix+"reviewtip") == "" || cfg.get(prefix+"reviewworkspacefinish") != "" {
		return stopMsg("could not read review metadata")
	}
	if o.comments != nil {
		return o.commentsAdder.writeMaterialize(o.comments, o.commentsPlan)
	}
	// An empty session is a manifest without documents.
	root := o.gitdir + "/review-comments/sessions"
	if err := os.MkdirAll(root, 0o777); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, ".new.")
	if err != nil {
		return err
	}
	id := newToken(o.format)
	body := fmt.Sprintf("session\t%s\ncontext\t\nowner_gitdir\t%s\ncustodian\t%s\nkind\t%s\nfull_base\t%s\nlast_tip\t%s\n",
		id, o.gitdir, o.branch(), o.kind, o.fullBase, o.tip)
	if err := os.WriteFile(dir+"/manifest", []byte(body), 0o666); err != nil {
		os.RemoveAll(dir)
		return err
	}
	if err := renameFile(dir, root+"/"+id); err != nil {
		os.RemoveAll(dir)
		return err
	}
	for _, kv := range [][2]string{{"session", id}, {"owner", o.gitdir}} {
		if _, err := gitW(nil, "config", prefix+"reviewcomments"+kv[0], kv[1]); err != nil {
			// With only one of the two, abort would refuse to go on.
			gitQuiet("config", "--unset", prefix+"reviewcommentssession")
			os.RemoveAll(root + "/" + id)
			return stopMsg("could not record the comments session")
		}
	}
	return nil
}
