package main

// comments_prepare.go: `git review comments prepare`, which completes the
// delivery of Shared that a finish left pending. What it does with the file is
// in finish_shared.go.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var errNoDelivery = addExit{msg: "error: there is no pending Shared delivery for this context", code: 2}

// deliveryOf reads the delivery recorded in dir, which has to be for this
// checkout and from a review that still has the same session.
func (ad *adder) deliveryOf(cm *cmState, dir string) (*sharedDelivery, error) {
	s := cm.store()
	path := dir + "/delivery"
	if err := s.safeCommentsPath(path); err != nil {
		return nil, err
	}
	if !isRegular(path) {
		return nil, errNoDelivery
	}
	d := &sharedDelivery{saveCtx: s}
	for key, value := range map[string]*string{"branch": &d.record.branch, "source_branch": &d.record.source, "root": &d.record.root,
		"state": &d.record.state, "index_entry": &d.record.index, "staged_entry": &d.record.staged} {
		var err error
		if *value, err = cm.field(path, key); err != nil {
			return nil, err
		}
	}
	if d.record.root != cm.top || d.record.branch != cm.branch {
		return nil, addErr(1, "Shared delivery belongs to another branch or destination")
	}
	source := d.record.source
	if source == "" {
		return nil, addErr(1, "Shared delivery has no source branch")
	}
	session, err := cm.field(dir+"/manifest", "session")
	if err != nil {
		return nil, err
	}
	if ok, err := refExists("refs/heads/" + source); err != nil {
		return nil, err
	} else if ok {
		sourceSession, sourceContext, _, err := cm.preflight(source)
		if err != nil {
			return nil, err
		}
		context, err := cm.field(dir+"/manifest", "context")
		if err != nil {
			return nil, err
		}
		if sourceSession != session || sourceContext != context {
			return nil, addErr(1, "Shared delivery source custody changed")
		}
	}
	if !reviewTreeSafe(cm.top) {
		return nil, errDestination
	}
	s.r = &review{gitdir: cm.actualGitdir(), format: cm.format, head: cm.head, cur: source, cfg: cm.cfg}
	s.top, s.context, s.session, s.ccDir, s.manifest = cm.top, cm.context, session, dir, dir+"/manifest"
	return d, nil
}

func (ad *adder) prepare(c *commentsArgs) error {
	cm, err := ad.selectContext(c.context)
	if err != nil {
		return err
	}
	d, err := ad.deliveryOf(cm, cm.dir)
	if err != nil {
		return err
	}
	if d.record.state != "pending" && d.record.state != "delivered" {
		return errNoDelivery
	}
	shared, baseline, dest := cm.dir+"/shared.md", cm.dir+"/source-baseline.md", cm.top+"/"+sharedPath
	location, err := cm.field(cm.dir+"/manifest", "shared_location")
	if err != nil {
		return err
	}
	if d.record.state == "delivered" && location == "repository" && !isRegular(shared) {
		// Done already: the document lives in the repository.
		if err := cm.checkGuards(c.expectContext, c.expectDoc, dest); err != nil {
			return err
		}
		if c.check && c.porcelain {
			return ad.checkDelivery(cm, c, d.record.state, cm.revision)
		}
		ad.stdout = []byte("Shared comments prepared.\n")
		return nil
	}
	for _, doc := range []string{baseline, shared} {
		if err := d.safeCommentsPath(doc); err != nil {
			return err
		}
	}
	if err := cm.checkGuards(c.expectContext, c.expectDoc, shared); err != nil {
		return err
	}
	if !isRegular(shared) {
		return addErr(2, "the prepared Shared document was deleted")
	}
	if c.check {
		return ad.checkDelivery(cm, c, d.record.state, func(path string) (string, error) {
			if path == dest {
				return fileRevision(cm.format, path), nil
			}
			return cm.revision(path)
		})
	}
	if err := ad.takeLock(cm.root(), cm.context); err != nil {
		return err
	}
	if cm, err = ad.selectContext(c.context); err != nil {
		return err
	}
	if err := cm.checkGuards(c.expectContext, c.expectDoc, cm.dir+"/shared.md"); err != nil {
		return err
	}
	original, err := cm.field(cm.dir+"/manifest", "shared_revision")
	if err != nil {
		return err
	}
	if d, err = ad.deliveryOf(cm, cm.dir); err != nil {
		return err
	}
	if err := d.planPrepare(cm); err != nil {
		return err
	}
	ad.wrote = true
	shield()
	if err := d.apply(); err != nil {
		return err
	}
	if err := d.publish(d.result); err != nil {
		return err
	}
	if err := d.undoTree(cm); err != nil {
		return err
	}
	if err := d.release("", d.delivered); err != nil {
		return err
	}
	session, _, dir, err := cm.preflight(d.r.cur)
	if err != nil {
		return err
	}
	if session != "" {
		origin, err := ad.deliveryOf(cm, dir)
		var e addExit
		if errors.As(err, &e) {
			return addExit{msg: e.msg, code: 1}
		}
		if err != nil {
			return err
		}
		if err := origin.release(original, origin.delivered); err != nil {
			return err
		}
	}
	ad.stdout = []byte("Shared comments prepared.\n")
	return nil
}

// checkDelivery is prepare --check: the three documents and, for a person, what
// the delivery would change.
func (ad *adder) checkDelivery(cm *cmState, c *commentsArgs, state string, revision func(string) (string, error)) error {
	var p porcelain
	if c.porcelain {
		p.row("comments-delivery", cm.context, state, "Shared comments delivery.")
	}
	shared, dest := cm.dir+"/shared.md", cm.top+"/"+sharedPath
	for _, role := range [][2]string{{"baseline", cm.dir + "/source-baseline.md"}, {"prepared", shared}, {"destination", dest}} {
		rev, err := revision(role[1])
		if err != nil {
			return err
		}
		presence := "present"
		if rev == "absent" {
			presence = "absent"
		}
		if c.porcelain {
			p.row("comments-delivery-file", role[1], role[0], presence, rev)
		} else {
			fmt.Fprintf(&p, "%s: %s (%s)\n", role[0], role[1], presence)
		}
	}
	ad.stdout = p.Bytes()
	if c.porcelain {
		return nil
	}
	// The diff goes after the summary, straight to the terminal.
	_, _ = os.Stdout.Write(ad.stdout)
	ad.stdout = nil
	if !isRegular(dest) {
		dest = "/dev/null"
	}
	cmd := gitCmd("--no-pager", "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--", shared, dest)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	var f saveFailure
	if err := gitResult(cmd); errors.As(err, &f) && f.code > 1 {
		return addExit{code: 1}
	}
	return nil
}

// planPrepare completes what apply and publish need, before writing.
func (d *sharedDelivery) planPrepare(cm *cmState) error {
	shared := d.ccDir + "/shared.md"
	if _, err := cm.revision(cm.top + "/" + sharedPath); err != nil {
		return err
	}
	if !isRegular(shared) {
		return addErr(1, "prepared Shared comments are absent")
	}
	if d.record.index == "" {
		return addErr(1, "Shared index baseline is missing; preserve the staged document before retrying")
	}
	if kind, err := cm.field(d.manifest, "kind"); err != nil || kind != "review" {
		return errNoDelivery
	}
	out, code, err := gitOut("rev-parse", "--git-path", "index")
	if err != nil || code != 0 {
		return stopMsg("could not read the current checkout")
	}
	if d.index, err = filepath.Abs(out); err != nil {
		return stopMsg("could not read the current directory")
	}
	if d.blob, err = docRevision(cm.format, shared); err != nil {
		return err
	}
	d.result, err = d.planReview(false)
	return err
}

// undoTree adds the delivered Shared to the tree that finish --abort compares
// the checkout with. Only that: the other files can have new edits.
func (d *sharedDelivery) undoTree(cm *cmState) error {
	key := "branch." + d.r.cur + ".reviewundoouttree"
	old := cm.cfg.get(key)
	if old == "" {
		return nil
	}
	index, held, err := scratchIndex(d.saveCtx.index)
	if err != nil {
		return err
	}
	defer held.run()
	_ = os.Remove(index) // Git does not read an empty one
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := gitW(env, "read-tree", old); err != nil {
		return err
	}
	if _, err := gitW(env, "update-index", "--add", "--cacheinfo", d.record.staged[:6]+","+d.blob+","+sharedPath); err != nil {
		return err
	}
	assets, err := sharedAssets(d.ccDir, mustRead(d.ccDir+"/shared.md"))
	if err != nil {
		return err
	}
	if err := indexAssets(env, assets); err != nil {
		return err
	}
	tree, err := gitW(env, "write-tree")
	if err != nil {
		return err
	}
	return gitConfig(key, tree)
}
