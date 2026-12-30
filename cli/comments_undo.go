package main

// comments_undo.go: taking back the comments that a finish published. The
// documents return to the session of the review with whatever was written in
// the result since, and current points again at the result before the finish.

import (
	"fmt"
	"os"
)

// undoPlan is what undoing a finish will do with its comments.
type undoPlan struct {
	pointer   string // results/<context>/current
	previous  string // the result to go back to, "absent", or "" when the finish published nothing
	docs      []undoDoc
	conflict  bool   // the result kept a conflict between the source and Shared
	delivered string // revision of the Shared that the finish delivered

	// The Shared of the destination branch, which the checkout will remove.
	live, liveRevision string
	liveText           []byte
	// A delivery that is no longer staged: Git would leave it behind.
	carried, carriedRevision string

	before []byte // the pointer, while a failure has to put it back
}

// undoDoc is a document of the result and the one it replaces in the session.
type undoDoc struct {
	path     string
	text     []byte
	revision string // "absent" deletes it: the result no longer has it
	expected string // what the session has now
	from     string // the directory whose assets/ has the images of text
}

// planUndo runs with the session locked and before touching anything.
// independent says that the delivery is in another repository.
func (f *finCtx) planUndo(independent bool) error {
	s := f.saveCtx
	if s.session == "" || s.context == "" {
		return nil
	}
	p := &undoPlan{pointer: s.cmRoot + "/results/" + s.context + "/current"}
	f.undo = p
	var err error
	if p.delivered, err = docRevision(s.r.format, s.ccDir+"/shared.md"); err != nil {
		return err
	}
	result, err := s.resultDir(s.context)
	if err != nil {
		return err
	}
	session := ""
	if result != "" {
		if session, err = s.manifestField(result+"/manifest", "session"); err != nil {
			return err
		}
	}
	if session == s.session {
		if err := f.planUndoDocs(p, result, independent); err != nil {
			return err
		}
	}
	if independent {
		return nil
	}
	return f.planCarried(p)
}

func (f *finCtx) planUndoDocs(p *undoPlan, result string, independent bool) error {
	s := f.saveCtx
	previous, err := s.manifestField(result+"/manifest", "previous_result")
	if err != nil {
		return err
	}
	if previous == "" {
		return addErr(1, "comments finish result baseline is missing; preserve the result before undoing it")
	}
	if err := s.checkPrevious(previous); err != nil {
		return err
	}
	p.previous = previous
	p.conflict = existsOrLink(result + "/source-conflict")

	location, err := s.manifestField(result+"/manifest", "shared_location")
	if err != nil {
		return err
	}
	released := location == "repository"
	for _, name := range []string{"local", "shared"} {
		doc := undoDoc{path: s.ccDir + "/" + name + ".md", from: result}
		boundary, err := s.manifestField(result+"/manifest", name+"_revision")
		if err != nil {
			return err
		}
		if name == "shared" && released {
			p.delivered = boundary
			if doc.text, doc.revision, err = f.deliveredShared(p, result, independent); err != nil {
				return err
			}
			if p.live != "" {
				doc.from = f.top + "/.review"
			}
			boundary = "absent" // the session let go of it
		} else if doc.text, doc.revision, err = readRevision(s.r.format, result+"/"+name+".md"); err != nil {
			return err
		}
		if doc.expected, err = docRevision(s.r.format, doc.path); err != nil {
			return err
		}
		// An editor can still have the document of the session open.
		switch {
		case doc.expected == doc.revision:
		case boundary == "":
			return addErr(1, "comments finish baseline is missing; preserve both versions before undoing it")
		case doc.expected != boundary:
			return addErr(1, "comments preparation changed after finish; preserve both versions before undoing it")
		}
		p.docs = append(p.docs, doc)
	}
	return nil
}

// deliveredShared is the Shared to recover: the file of the destination branch
// with its later edits, or the exact delivery when another branch is checked
// out, because the file there belongs to that branch.
func (f *finCtx) deliveredShared(p *undoPlan, result string, independent bool) ([]byte, string, error) {
	if p.delivered == "absent" {
		return nil, "absent", nil
	}
	if !independent {
		branch, err := f.manifestField(result+"/delivery", "branch")
		if err != nil {
			return nil, "", err
		}
		if branch == f.r.cur {
			p.live = f.top + "/" + sharedPath
			if !reviewTreeSafe(f.top) {
				return nil, "", unsafeComments(p.live)
			}
			p.liveText, p.liveRevision, err = readRevision(f.r.format, p.live)
			return p.liveText, p.liveRevision, err
		}
	}
	if !validToken(p.delivered) {
		return nil, "", errToken
	}
	text, code, err := git("cat-file", "blob", p.delivered)
	if err != nil || code != 0 || blobID(f.r.format, text) != p.delivered {
		return nil, "", addErr(1, "could not read the delivered Shared comments (%s)", p.delivered)
	}
	return text, p.delivered, nil
}

// planCarried finds a delivered Shared that is in the checkout but not in the
// index. Restoring the old index will not remove it.
func (f *finCtx) planCarried(p *undoPlan) error {
	s := f.saveCtx
	record := s.ccDir + "/delivery"
	state, err := s.manifestField(record, "state")
	if err != nil || state != "delivered" || isRegularFile(s.ccDir+"/source-baseline.md") {
		return err
	}
	path := f.top + "/" + sharedPath
	if !reviewTreeSafe(f.top) {
		return addErr(1, "Shared delivery destination is not a safe regular file")
	}
	if entry, err := sharedEntry(); err != nil || entry != "absent" {
		return err
	}
	revision, err := docRevision(s.r.format, path)
	if err != nil || revision == "absent" {
		return err
	}
	branch, err := s.manifestField(record, "branch")
	if err != nil {
		return err
	}
	if branch != f.r.cur && revision != p.delivered {
		return addErr(1, "Shared prose changed on another branch; preserve it before undoing the finish")
	}
	p.carried, p.carriedRevision = path, revision
	return nil
}

// checkPrevious: the result to go back to belongs to this context and is not
// from the session that is being undone.
func (s *saveCtx) checkPrevious(previous string) error {
	if previous == "absent" {
		return nil
	}
	if !validToken(previous) {
		return errToken
	}
	manifest := s.cmRoot + "/results/" + s.context + "/" + previous + "/manifest"
	context, err := s.manifestField(manifest, "context")
	if err != nil {
		return err
	}
	session, err := s.manifestField(manifest, "session")
	if err != nil {
		return err
	}
	if context != s.context || session == s.session {
		return addErr(1, "comments finish result baseline is invalid; preserve the result before undoing it")
	}
	return nil
}

// retract takes the result out of force. It goes first: if it fails, the code
// is still untouched.
func (f *finCtx) retract() error {
	p := f.undo
	if p == nil || p.previous == "" {
		return nil
	}
	before, err := os.ReadFile(p.pointer)
	if err != nil {
		return addErr(1, "could not read %s", p.pointer)
	}
	if p.previous == "absent" {
		if err := removeFile(p.pointer); err != nil {
			return addErr(1, "could not remove %s", p.pointer)
		}
	} else if err := f.putDocument(p.pointer, []byte(p.previous+"\n"), blobID(f.r.format, before)); err != nil {
		return err
	}
	p.before = before
	return nil
}

// restoreDocuments puts the documents of the result back in the session.
func (f *finCtx) restoreDocuments() error {
	p := f.undo
	if p == nil || p.previous == "" {
		return nil
	}
	for _, doc := range p.docs {
		if doc.revision == doc.expected {
			continue
		}
		if doc.revision != "absent" {
			if err := f.putDocument(doc.path, doc.text, doc.expected); err != nil {
				return err
			}
			// The prose is back; an image that cannot follow it only shows
			// as missing.
			_ = carryAssetsOf(doc.text, doc.from, f.ccDir)
			continue
		}
		if now, err := docRevision(f.r.format, doc.path); err != nil || now != doc.expected {
			return errStaleDocument
		}
		if err := removeFile(doc.path); err != nil {
			return addErr(1, "could not remove %s", doc.path)
		}
	}
	if !p.conflict {
		if err := removeFile(f.ccDir + "/source-conflict"); err != nil && !os.IsNotExist(err) {
			return addErr(1, "could not remove %s", f.ccDir+"/source-conflict")
		}
	}
	p.live = "" // the session has it
	return nil
}

// completeUndo forgets the delivery. tree is the working tree that was
// restored, empty when the checkout was not touched.
func (f *finCtx) completeUndo(tree string) error {
	p := f.undo
	if p == nil {
		return nil
	}
	if p.carried != "" {
		out, code, err := git("ls-tree", "--full-tree", tree, "--", sharedPath)
		if err != nil || code != 0 {
			return stopMsg("could not read the restored checkout")
		}
		entry, err := sharedEntry()
		if err != nil {
			return err
		}
		if len(out) == 0 && entry == "absent" && fileRevision(f.r.format, p.carried) == p.carriedRevision {
			if err := removeFile(p.carried); err != nil {
				return addErr(1, "could not remove %s", p.carried)
			}
		}
	}
	if err := removeFile(f.ccDir + "/delivery"); err != nil && !os.IsNotExist(err) {
		return addErr(1, "could not remove %s", f.ccDir+"/delivery")
	}
	p.before = nil
	return nil
}

// rollbackUndo puts the result back in force after a failure. If the checkout
// already lost the edits of the delivered Shared, it leaves them in a file.
func (f *finCtx) rollbackUndo() {
	p := f.undo
	if p == nil {
		return
	}
	if p.before != nil {
		retracted := "absent"
		if p.previous != "absent" {
			retracted = blobID(f.r.format, []byte(p.previous+"\n"))
		}
		if now, err := docRevision(f.r.format, p.pointer); err == nil && now == retracted {
			_ = os.WriteFile(p.pointer, p.before, 0o600)
		}
		p.before = nil
	}
	if p.live != "" && p.liveRevision != "absent" && p.liveRevision != p.delivered &&
		fileRevision(f.r.format, p.live) != p.liveRevision {
		if kept, err := createTemp(f.ccDir + "/shared.md.undo"); err == nil && os.WriteFile(kept, p.liveText, 0o600) == nil {
			fmt.Fprintf(os.Stderr, "note: Shared prose retained at %s\n", kept)
		}
	}
	p.live = ""
}

// putDocument replaces a file through a candidate next to it, if it still has
// the expected revision.
func (s *saveCtx) putDocument(path string, text []byte, expected string) error {
	failed := addErr(1, "could not create comments candidate")
	if err := injectArgs("mktemp", path+".candidate.XXXXXX"); err != nil {
		return failed
	}
	tmp, err := createTemp(path + ".candidate")
	if err != nil {
		return failed
	}
	if err := os.WriteFile(tmp, text, 0o600); err != nil {
		return addErr(1, "could not write comments candidate: %s", tmp)
	}
	if now, err := docRevision(s.r.format, path); err != nil || now != expected {
		return addErr(4, "comments document is stale; candidate preserved at %s", tmp)
	}
	if moveComments(tmp, path) != nil {
		return addErr(1, "could not replace comments document; candidate preserved at %s", tmp)
	}
	return nil
}

// readRevision returns the bytes and the revision of a document.
func readRevision(format, path string) ([]byte, string, error) {
	revision, err := docRevision(format, path)
	if err != nil || revision == "absent" {
		return nil, revision, err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, "", errDocument
	}
	return text, blobID(format, text), nil
}
