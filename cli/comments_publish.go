package main

// comments_publish.go: keeping the result of a comments session. Each
// publication is a generation, a directory that nothing rewrites, and
// results/<context>/current names the one in force. The commits that the
// comments talk about stay alive through a ref.

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// publication is what publish is about to do, read before the lock.
type publication struct {
	publish   bool
	retain    bool   // keep the commits of the comments in retainRef
	retainRef string // refs/worktree/review-{start,compare}/comments/<context>
	release   bool   // and let go of the ones only the previous result used
	prior     string // the generation in force, or ""
	// comments save keeps its session open: the pointer changes only if check
	// still agrees, and a document that changed is reported as stale.
	check     func() error
	staleCode int
}

// planCompare reads what closing a comparison will publish. Other reviews have
// nothing to publish there.
func (s *saveCtx) planCompare(kind string, sessionRef bool, refs map[string]bool) (*publication, error) {
	p := &publication{}
	if s.session == "" || s.context == "" || kind != "compare" {
		return p, nil
	}
	p.publish, p.release = true, true
	p.retainRef = "refs/worktree/review-compare/comments/" + s.context
	p.retain = sessionRef || refs[p.retainRef]
	for _, path := range []string{"/current", "/.generation.XXXXXX"} {
		if err := s.safeCommentsPath(s.cmRoot + "/results/" + s.context + path); err != nil {
			return nil, err
		}
	}
	var err error
	if p.prior, err = s.resultDir(s.context); err != nil {
		return nil, err
	}
	for _, name := range append([]string{"local.md", "shared.md"}, sessionFiles...) {
		if path := s.ccDir + "/" + name; existsOrLink(path) && !isRegularFile(path) {
			return nil, unsafeComments(path)
		}
	}
	for _, key := range []string{"session", "kind", "full_base", "last_tip"} {
		if _, err := s.manifestField(s.manifest, key); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// planReview is planCompare for a review. Its result does not let go of the
// commits of the previous one: undoing the finish goes back to it.
func (s *saveCtx) planReview(sessionRef bool) (*publication, error) {
	p := &publication{publish: true, retain: sessionRef, retainRef: "refs/worktree/review-start/comments/" + s.context}
	for _, name := range sessionFiles {
		if path := s.ccDir + "/" + name; existsOrLink(path) && !isRegularFile(path) {
			return nil, unsafeComments(path)
		}
	}
	var err error
	if !p.retain {
		if p.retain, err = refExists(p.retainRef); err != nil {
			return nil, err
		}
	}
	p.prior, err = s.resultDir(s.context)
	return p, err
}

// sessionFiles is what a session has besides its documents.
var sessionFiles = []string{"source-baseline.md", "source-current.md", "source-previous.md", "source-conflict", "delivery"}

// resultDir is the generation in force of a context, or "".
func (s *saveCtx) resultDir(context string) (string, error) {
	if !validToken(context) {
		return "", errToken
	}
	cur := s.cmRoot + "/results/" + context + "/current"
	if err := s.safeCommentsPath(cur); err != nil {
		return "", err
	}
	st, err := os.Stat(cur)
	if err != nil {
		return "", nil
	}
	if !st.Mode().IsRegular() {
		return "", unsafeComments(cur)
	}
	raw, err := os.ReadFile(cur)
	if err != nil {
		return "", addErr(1, "could not read %s", cur)
	}
	gen := strings.TrimSuffix(string(raw), "\n")
	if !validToken(gen) || strings.Contains(gen, "\n") {
		return "", errToken
	}
	dir := s.cmRoot + "/results/" + context + "/" + gen
	if err := s.safeCommentsPath(dir + "/manifest"); err != nil {
		return "", err
	}
	if !isRegularFile(dir + "/manifest") {
		return "", errIncomplete
	}
	return dir, nil
}

// fileRevision is the blob id of a file, or "absent".
func fileRevision(format, path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "absent"
	}
	return blobID(format, raw)
}

// publish keeps the session as a new generation and points current at it. It
// prints its own errors, because some callers go on and explain the outcome.
func (s *saveCtx) publish(p *publication) error {
	fail := func(msg string) error {
		if msg != "" {
			fmt.Fprintln(os.Stderr, "error: "+msg)
		}
		return saveFailure{code: 1}
	}
	explain := func(err error) error {
		return saveFailure{code: report(err)}
	}
	stale := func(msg string) error {
		fmt.Fprintln(os.Stderr, "error: "+msg)
		return saveFailure{code: max(p.staleCode, 1)}
	}
	parent := s.cmRoot + "/results/" + s.context
	cur := parent + "/current"
	previous, err := docRevision(s.r.format, cur)
	if err != nil {
		return fail("unsafe comments path: " + cur)
	}
	if err := os.MkdirAll(parent, 0o777); err != nil {
		return fail("could not create comments result directory")
	}
	if err := injectArgs("mktemp", "-d", parent+"/.generation.XXXXXX"); err != nil {
		return fail("could not create comments generation")
	}
	tmp, err := os.MkdirTemp(parent, ".generation.")
	if err != nil {
		return fail("could not create comments generation")
	}
	gen := blobID(s.r.format, []byte(tmp+"\x00"+strconv.Itoa(os.Getpid())+"\x00"))
	dest := parent + "/" + gen
	if existsOrLink(dest) {
		return fail("comments generation already exists")
	}

	kind, err := s.manifestField(s.manifest, "kind")
	if err != nil {
		return explain(err)
	}
	// A Shared that a review delivered lives in the repository from then on:
	// the generation records its revision, not another copy.
	state, repository := "", false
	if kind == "review" {
		if state, err = s.manifestField(s.ccDir+"/delivery", "state"); err != nil {
			return explain(err)
		}
		repository = state == "delivered" || state == "unchanged"
	}
	present := map[string]string{"local": "absent", "shared": "absent"}
	for _, doc := range []string{"local", "shared"} {
		src := s.ccDir + "/" + doc + ".md"
		if !existsOrLink(src) {
			continue
		}
		if !isRegularFile(src) {
			return fail("unsafe comments generation source")
		}
		if doc != "shared" || !repository {
			if err := copyComments(src, tmp+"/"+doc+".md"); err != nil {
				return fail("could not copy comments document: " + doc)
			}
			if err := carryAssets(src, tmp+"/"+doc+".md"); err != nil {
				return fail("could not copy the images of the comments document: " + doc)
			}
		}
		present[doc] = "present"
	}
	for _, name := range sessionFiles {
		if src := s.ccDir + "/" + name; isRegularFile(src) {
			if err := copyComments(src, tmp+"/"+name); err != nil {
				return fail("could not copy the comments session: " + name)
			}
		}
	}
	revision := map[string]string{}
	for doc := range present {
		revision[doc] = fileRevision(s.r.format, tmp+"/"+doc+".md")
	}
	if repository {
		if revision["shared"], err = s.deliveredRevision(state); err != nil {
			return explain(err)
		}
	}

	var man strings.Builder
	fmt.Fprintf(&man, "context\t%s\nlocal\t%s\nshared\t%s\n", s.context, present["local"], present["shared"])
	fmt.Fprintf(&man, "local_revision\t%s\nshared_revision\t%s\n", revision["local"], revision["shared"])
	if repository {
		man.WriteString("shared_location\trepository\n")
	}
	session, err := s.manifestField(s.manifest, "session")
	if err != nil {
		return explain(err)
	}
	if session != "" {
		fmt.Fprintf(&man, "session\t%s\n", session)
		if kind == "review" {
			before, err := s.beforeFinish(p.prior)
			if err != nil {
				return explain(err)
			}
			fmt.Fprintf(&man, "previous_result\t%s\n", before)
		}
	}
	for _, key := range []string{"kind", "full_base", "last_tip"} {
		v, err := s.manifestField(s.manifest, key)
		if err != nil {
			return explain(err)
		}
		if v != "" {
			fmt.Fprintf(&man, "%s\t%s\n", key, v)
		}
	}
	cand := tmp + "/manifest.candidate"
	if err := os.WriteFile(cand, []byte(man.String()), 0o644); err != nil {
		return fail("could not write comments generation manifest")
	}
	if moveComments(cand, tmp+"/manifest") != nil {
		return fail("could not publish comments generation manifest")
	}

	// An edit made while copying must not publish a mixed pair.
	for doc := range present {
		src, copied := s.ccDir+"/"+doc+".md", tmp+"/"+doc+".md"
		changed := false
		switch {
		case doc == "shared" && repository:
			changed = fileRevision(s.r.format, src) != revision[doc]
		case isRegularFile(copied):
			changed = !bytes.Equal(mustRead(src), mustRead(copied))
		default:
			changed = existsOrLink(src)
		}
		if changed {
			return stale("comments document is stale")
		}
	}
	if moveComments(tmp, dest) != nil {
		return fail("could not publish comments generation")
	}
	if p.retain {
		docs := []string{dest + "/local.md", dest + "/shared.md"}
		if p.prior != "" {
			docs = []string{docs[0], p.prior + "/local.md", docs[1], p.prior + "/shared.md"}
		}
		if err := keepRevisions(p.retainRef, docs...); err != nil {
			return explain(err)
		}
	}

	if err := injectArgs("mktemp", parent+"/current.candidate.XXXXXX"); err != nil {
		return fail("could not create comments generation pointer")
	}
	ptr, err := createTemp(parent + "/current.candidate")
	if err != nil {
		return fail("could not create comments generation pointer")
	}
	if err := os.WriteFile(ptr, []byte(gen+"\n"), 0o600); err != nil {
		return fail("could not write comments generation pointer")
	}
	if p.check != nil {
		if err := p.check(); err != nil {
			return err
		}
	}
	now, err := docRevision(s.r.format, cur)
	if err != nil {
		return fail("unsafe comments path: " + cur)
	}
	if now != previous {
		return stale("comments result is stale; candidate preserved at " + ptr)
	}
	if moveComments(ptr, cur) != nil {
		return fail("could not publish comments generation pointer")
	}
	if p.retain && p.release && p.prior != "" {
		if ok, _ := refExists(p.retainRef); ok && keepRevisions(p.retainRef, dest+"/local.md", dest+"/shared.md") != nil {
			return fail("could not release superseded review revisions")
		}
	}
	return nil
}

// deliveredRevision is the Shared that went to the repository. Text written
// after that has not been delivered: the session goes back to pending.
func (s *saveCtx) deliveredRevision(state string) (string, error) {
	live, err := docRevision(s.r.format, s.ccDir+"/shared.md")
	if err != nil {
		return "", err
	}
	delivered := live
	if state == "delivered" {
		entry, err := s.manifestField(s.ccDir+"/delivery", "staged_entry")
		if err != nil {
			return "", err
		}
		delivered = deliveryBlob(entry)
	} else if live != "absent" {
		if delivered, err = docRevision(s.r.format, s.ccDir+"/source-baseline.md"); err != nil {
			return "", err
		}
	}
	if live != delivered {
		if err := s.deliveryPending(); err != nil {
			return "", err
		}
		return "", stopMsg("Shared preparation changed during finish; prepared comments were preserved")
	}
	return live, nil
}

// beforeFinish is the result that a review found: the one that undoing its
// finish goes back to. A retry of the same finish is not its own past.
func (s *saveCtx) beforeFinish(prior string) (string, error) {
	if prior == "" {
		return "absent", nil
	}
	before := prior[strings.LastIndexByte(prior, '/')+1:]
	session, err := s.manifestField(prior+"/manifest", "session")
	if err != nil {
		return "", err
	}
	if session == s.session {
		if before, err = s.manifestField(prior+"/manifest", "previous_result"); err != nil {
			return "", err
		}
	}
	if before != "absent" && !validToken(before) {
		return "", errToken
	}
	return before, nil
}

// ── Delivery record ─────────────────────────────────────────────────────────

// delivery says where the Shared of a session goes, and how far it got.
type delivery struct {
	state, branch, source, root string
	index, staged               string // the index entry before and after
	workspace                   bool   // root is another repository
}

func (s *saveCtx) writeDelivery(d delivery) error {
	body := fmt.Sprintf("state\t%s\nbranch\t%s\nsource_branch\t%s\nroot\t%s\nindex_entry\t%s\nstaged_entry\t%s\n",
		d.state, d.branch, d.source, d.root, d.index, d.staged)
	if d.workspace {
		body += "workspace\t1\n"
	}
	path := s.ccDir + "/delivery"
	failed := stopMsg("could not record the Shared delivery")
	if err := injectArgs("mktemp", path+".candidate.XXXXXX"); err != nil {
		return failed
	}
	tmp, err := createTemp(path + ".candidate")
	if err != nil {
		return failed
	}
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		_ = os.Remove(tmp)
		return failed
	}
	if moveComments(tmp, path) != nil {
		return failed
	}
	return nil
}

// deliveryPending lets the delivery be retried.
func (s *saveCtx) deliveryPending() error {
	f := map[string]string{}
	for _, key := range []string{"branch", "source_branch", "root", "index_entry", "staged_entry"} {
		v, err := s.manifestField(s.ccDir+"/delivery", key)
		if err != nil {
			return err
		}
		f[key] = v
	}
	return s.writeDelivery(delivery{state: "pending", branch: f["branch"], source: f["source_branch"],
		root: f["root"], index: f["index_entry"], staged: f["staged_entry"]})
}

// deliveryBlob is the blob of an index entry of Shared, or "".
func deliveryBlob(entry string) string {
	fields := strings.Fields(entry)
	if len(fields) != 4 || (fields[0] != "100644" && fields[0] != "100755") || fields[2] != "0" || fields[3] != sharedPath {
		return ""
	}
	return fields[1]
}

// ── Files and refs ──────────────────────────────────────────────────────────

func copyComments(src, dst string) error {
	if err := injectArgs("cp", src, dst); err != nil {
		return err
	}
	return copyFile(src, dst)
}

func copyFile(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, raw, 0o644)
}

func moveComments(from, to string) error {
	if err := injectArgs("mv", from, to); err != nil {
		return err
	}
	return renameFile(from, to)
}

func mustRead(path string) []byte {
	b, _ := os.ReadFile(path)
	return b
}

var commentVersion = regexp.MustCompile(`(?m)^(?:base|head) ([0-9a-f]{40}|[0-9a-f]{64})\r?$`)

// commentVersions are the commits that the comments of these documents talk
// about. A malformed document contributes what can be recognized: one commit
// too many costs nothing, and one too few could be garbage collected.
func commentVersions(paths ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, path := range paths {
		if !isRegularFile(path) {
			continue
		}
		for _, m := range commentVersion.FindAllSubmatch(mustRead(path), -1) {
			if oid := string(m[1]); !seen[oid] {
				seen[oid] = true
				out = append(out, oid)
			}
		}
	}
	return out
}

// keepRevisions leaves in ref a commit that keeps the revisions of these
// documents alive, or deletes it when none of them exists.
func keepRevisions(ref string, paths ...string) error {
	var parents, trees []string
	for _, oid := range commentVersions(paths...) {
		switch objectType(oid) {
		case "commit":
			parents = append(parents, oid)
		case "tree":
			trees = append(trees, oid)
		}
	}
	if len(parents) == 0 && len(trees) == 0 {
		return gitNoOut("update-ref", "-d", ref)
	}
	var listing strings.Builder
	for _, t := range trees {
		fmt.Fprintf(&listing, "040000 tree %s\t%s\n", t, t)
	}
	tree, err := gitStdinOut(listing.String(), "mktree")
	if err != nil {
		return err
	}
	args := []string{"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost",
		"-c", "commit.gpgSign=false", "commit-tree", tree}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	args = append(args, "-m", "Compare comment revisions")
	lease, err := commitNow(args...)
	if err != nil {
		return err
	}
	return gitNoOut("update-ref", ref, lease)
}
