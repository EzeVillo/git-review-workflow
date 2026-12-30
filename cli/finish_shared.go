package main

// finish_shared.go: the Shared comments that a finish hands over. They go,
// staged, to .review/comments.md of the branch that receives the corrections.
// The record in the session says how far that got, so that a retry knows what
// it may replace.

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

const sharedPath = ".review/comments.md"

// sharedDelivery is the handover of one session.
type sharedDelivery struct {
	*saveCtx
	record delivery
	blob   string // the prepared Shared; empty when there is nothing to hand over
	result *publication
}

var errDestination = addErr(1, "Shared delivery destination is not a safe regular file")

// planShared decides what finish does with the comments of the session. It is
// nil for a session without them.
func (f *finCtx) planShared() (*sharedDelivery, error) {
	s := f.saveCtx
	if s.session == "" || s.context == "" {
		return nil, nil
	}
	d := &sharedDelivery{saveCtx: s, record: delivery{state: "unchanged", source: f.r.cur}}
	var err error
	if d.result, err = s.planReview(f.sessionRef); err != nil {
		return nil, err
	}
	shared := s.ccDir + "/shared.md"
	same, err := sameRegular(shared, s.ccDir+"/source-baseline.md")
	if err != nil {
		return nil, err
	}
	if isRegularFile(shared) && !same {
		d.record.state, d.blob = "pending", fileRevision(s.r.format, shared)
	}
	return d, nil
}

// hand delivers the Shared to the branch in HEAD and publishes the result. The
// corrections are already there: a failure leaves the comments recoverable.
func (d *sharedDelivery) hand(branch string) error {
	fail := func(err error, outcome string) error {
		report(err)
		if outcome != "" {
			fmt.Fprintln(os.Stderr, "error: code was extracted but "+outcome)
		}
		return verbExit{code: 1}
	}
	const notPrepared = "Shared comments could not be prepared; the comments remain recoverable"
	d.record.branch, d.record.root = branch, d.top
	var err error
	if d.record.index, err = sharedEntry(); err != nil {
		return fail(err, notPrepared)
	}
	if err := d.writeDelivery(d.record); err != nil {
		return fail(err, "")
	}
	if d.blob != "" {
		err = d.apply()
	} else if isRegularFile(d.ccDir + "/shared.md") {
		err = d.resolved()
	}
	published := d.publish(d.result)
	if err != nil {
		return fail(err, notPrepared)
	}
	if published != nil {
		return fail(published, "comments results could not be retained; the preparation remains recoverable")
	}
	if err := d.release("", d.delivered); err != nil {
		return fail(err, "")
	}
	return nil
}

// resolved forgets the conflict between the source and the prepared Shared.
func (s *saveCtx) resolved() error {
	path := s.ccDir + "/source-conflict"
	if err := removeFile(path); err != nil && !os.IsNotExist(err) {
		return addErr(1, "could not remove %s", path)
	}
	return nil
}

// apply puts the Shared in the checkout and stages it. It replaces only the
// document that the review read.
func (d *sharedDelivery) apply() error {
	shared, dest := d.ccDir+"/shared.md", d.top+"/"+sharedPath
	if !reviewTreeSafe(d.top) {
		return errDestination
	}
	if !isRegularFile(shared) {
		return stopMsg("prepared Shared comments are absent")
	}
	stored, err := gitW(nil, "hash-object", "-w", "--no-filters", "--", shared)
	if err != nil {
		return err
	}
	if stored != d.blob {
		return stopMsg("Shared preparation changed during delivery")
	}
	before, err := docRevision(d.r.format, dest)
	if err != nil {
		return err
	}
	if before == d.blob {
		return d.stage()
	}
	refuse := func(msg string) error {
		if d.record.state != "pending" {
			d.record.state = "pending"
			if err := d.writeDelivery(d.record); err != nil {
				return err
			}
		}
		return stopMsg(msg)
	}
	if existsOrLink(d.ccDir + "/source-conflict") {
		return refuse("source and retained Shared changed separately; compare and resolve both versions before delivery")
	}
	match, err := deliveryMatchesSource(d.top, d.ccDir+"/source-baseline.md", dest)
	if err != nil {
		return err
	}
	if !match {
		return refuse("Shared destination changed; prepared comments and destination were preserved")
	}
	if err := os.MkdirAll(d.top+"/.review", 0o777); err != nil {
		return stopMsg("could not create " + d.top + "/.review")
	}
	if err := injectArgs("mktemp", dest+".candidate.XXXXXX"); err != nil {
		return stopMsg("could not create a Shared candidate")
	}
	tmp, err := createTemp(dest + ".candidate")
	if err != nil {
		return stopMsg("could not create a Shared candidate")
	}
	if copyComments(shared, tmp) != nil {
		return stopMsg("could not write Shared candidate: " + tmp)
	}
	if fileRevision(d.r.format, tmp) != d.blob {
		return stopMsg("Shared preparation changed; candidate preserved at " + tmp)
	}
	if !reviewTreeSafe(d.top) {
		return errDestination
	}
	if fileRevision(d.r.format, dest) != before {
		return stopMsg("Shared destination changed; candidate preserved at " + tmp)
	}
	if moveComments(tmp, dest) != nil || injectAfterDestination(dest) != nil {
		return stopMsg("could not prepare Shared comments; candidate preserved at " + tmp)
	}
	return d.stage()
}

// stage writes the index entry. The bytes are checked on both sides of it.
func (d *sharedDelivery) stage() error {
	if existsOrLink(d.index + ".lock") {
		return stopMsg("could not stage Shared comments; the Git index is locked")
	}
	untouched := func() error {
		for _, path := range []string{d.ccDir + "/shared.md", d.top + "/" + sharedPath} {
			if fileRevision(d.r.format, path) != d.blob {
				return stopMsg("Shared changed during delivery; prepared comments and destination were preserved")
			}
		}
		return nil
	}
	if err := untouched(); err != nil {
		return err
	}
	mode := "100644"
	if strings.HasPrefix(d.record.index, "100755 ") {
		mode = "100755"
	}
	entry := mode + " " + d.blob + " 0\t" + sharedPath
	now, err := sharedEntry()
	if err != nil {
		return err
	}
	if now != entry && now != d.record.index && now != d.record.staged {
		return stopMsg("Shared index entry changed; staged comments and prepared prose were preserved")
	}
	if now != entry {
		if err := gitLive("update-index", "--add", "--cacheinfo", mode+","+d.blob+","+sharedPath); err != nil {
			return err
		}
	}
	if err := untouched(); err != nil {
		return err
	}
	// The images go with the prose that shows them. Their names are their
	// hashes, so placing them again is harmless.
	assets, err := sharedAssets(d.ccDir, mustRead(d.ccDir+"/shared.md"))
	if err != nil {
		return err
	}
	if err := placeAssets(d.top, assets); err != nil {
		return err
	}
	if err := indexAssets(nil, assets); err != nil {
		return err
	}
	done := d.record
	done.state, done.staged = "delivered", entry
	if err := d.writeDelivery(done); err != nil {
		return err
	}
	d.record = done
	return d.resolved()
}

// delivered checks that the delivery is still the one that was staged.
func (d *sharedDelivery) delivered(staged string) error {
	now, err := sharedEntry()
	if err != nil {
		return err
	}
	if now == staged && fileRevision(d.r.format, d.top+"/"+sharedPath) == deliveryBlob(staged) {
		return nil
	}
	if err := d.deliveryPending(); err != nil {
		return err
	}
	return stopMsg("Shared changed after staging; the preparation was preserved")
}

// release deletes the Shared of the session once its result says that the
// repository has it. expected is its revision, when it is not the published
// one; check looks at the delivery.
func (s *saveCtx) release(expected string, check func(staged string) error) error {
	result, err := s.resultDir(s.context)
	if err != nil || result == "" {
		return err
	}
	location, err := s.manifestField(result+"/manifest", "shared_location")
	if err != nil || location != "repository" {
		return err
	}
	revision, err := s.manifestField(result+"/manifest", "shared_revision")
	if err != nil {
		return err
	}
	state, err := s.manifestField(result+"/delivery", "state")
	if err != nil {
		return err
	}
	if state == "delivered" {
		staged, err := s.manifestField(result+"/delivery", "staged_entry")
		if err != nil {
			return err
		}
		if blob := deliveryBlob(staged); blob == "" || blob != revision {
			return stopMsg("Shared delivery does not match its published revision; the preparation was preserved")
		}
		if err := check(staged); err != nil {
			return err
		}
	}
	shared := s.ccDir + "/shared.md"
	now, err := docRevision(s.r.format, shared)
	if err != nil || now == "absent" {
		return err
	}
	if now != firstNonEmpty(expected, revision) {
		if err := s.deliveryPending(); err != nil {
			return err
		}
		return stopMsg("comments document is stale")
	}
	if err := removeFile(shared); err != nil {
		return addErr(1, "could not remove %s", shared)
	}
	return nil
}

// sharedEntry is the line of Shared in the index, or "absent".
func sharedEntry() (string, error) {
	out, code, err := git("ls-files", "--stage", "--", sharedPath)
	if err != nil || code != 0 {
		return "", stopMsg("could not read the Git index")
	}
	line := strings.TrimRight(string(out), "\n")
	if line == "" {
		return "absent", nil
	}
	if strings.Contains(line, "\n") {
		return "", stopMsg("repository Shared has unresolved merge conflicts")
	}
	return line, nil
}

// ── Reading the documents ───────────────────────────────────────────────────

func isRegularFile(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode().IsRegular()
}

// reviewTreeSafe: .review is a folder, and its comments a file or nothing.
func reviewTreeSafe(top string) bool {
	st, err := os.Lstat(top + "/.review")
	if err != nil {
		return os.IsNotExist(err)
	}
	if !st.IsDir() {
		return false
	}
	st, err = os.Lstat(top + "/" + sharedPath)
	if err != nil {
		return os.IsNotExist(err)
	}
	return st.Mode().IsRegular()
}

var errDocument = addErr(1, "a comments document could not be read safely")

// docRevision is the blob id of a document, "absent" without one.
func docRevision(format, path string) (string, error) {
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "absent", nil
	}
	if err != nil || !st.Mode().IsRegular() {
		return "", errDocument
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", errDocument
	}
	return blobID(format, raw), nil
}

// sameRegular compares two documents. Two absent ones are the same.
func sameRegular(a, b string) (bool, error) {
	var text [2][]byte
	var gone [2]bool
	for i, path := range []string{a, b} {
		st, err := os.Lstat(path)
		if os.IsNotExist(err) {
			gone[i] = true
			continue
		}
		if err != nil || !st.Mode().IsRegular() {
			return false, errDocument
		}
		if text[i], err = os.ReadFile(path); err != nil {
			return false, errDocument
		}
	}
	return gone[0] == gone[1] && bytes.Equal(text[0], text[1]), nil
}

// deliveryMatchesSource: dest is the Shared that the review read, byte by byte
// or with the line endings that Git gave it on checkout.
func deliveryMatchesSource(top, src, dest string) (bool, error) {
	if same, err := sameRegular(src, dest); err != nil || same {
		return same, err
	}
	if !isRegularFile(src) || !isRegularFile(dest) || !eolConversion(top) {
		return false, nil
	}
	a, aerr := os.ReadFile(src)
	b, berr := os.ReadFile(dest)
	if aerr != nil || berr != nil {
		return false, errDocument
	}
	return sameButEndings(a, b), nil
}

// sameButEndings: some complete lines of b end in CRLF where a has LF, and
// nothing else differs.
func sameButEndings(a, b []byte) bool {
	if bytes.IndexByte(a, 0) >= 0 || bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	from, to := bytes.SplitAfter(a, []byte("\n")), bytes.SplitAfter(b, []byte("\n"))
	if len(from) != len(to) {
		return false
	}
	for i := range from {
		if bytes.Equal(from[i], to[i]) {
			continue
		}
		line, complete := bytes.CutSuffix(from[i], []byte("\n"))
		if !complete || bytes.HasSuffix(line, []byte("\r")) || string(to[i]) != string(line)+"\r\n" {
			return false
		}
	}
	return true
}

// eolConversion: Git can convert the line endings of Shared in this checkout.
func eolConversion(top string) bool {
	repo := repoAt{dir: top, env: os.Environ()}
	out, code := repo.try("check-attr", "text", "eol", "--", sharedPath)
	if code != 0 {
		return false
	}
	attr := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Split(line, ": "); len(f) >= 3 {
			attr[f[1]] = f[2]
		}
	}
	switch attr["text"] {
	case "unset":
		return false
	case "set", "auto":
		return true
	}
	if attr["eol"] == "lf" || attr["eol"] == "crlf" {
		return true
	}
	v, _ := repo.try("config", "--get", "core.autocrlf")
	if v != "input" {
		v, _ = repo.try("config", "--bool", "--get", "core.autocrlf")
	}
	return v == "true" || v == "input"
}
