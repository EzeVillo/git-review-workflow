package main

// comments_write.go: los subcomandos de `git review comments` que no son add,
// paths ni status --porcelain: init, delete, renumber, save, prepare, las
// lecturas entries y diff, y status para una persona
// (bin/git-review-verbs/comments y las funciones comments_* de
// git-review-lib.sh). Los contornos están en comments_contour.go y prepare en
// comments_prepare.go.
//
// Cada uno sigue el orden del shell: contexto, guards, lock, contexto otra
// vez, candidato hermano, relectura del estado y rename. Un caso no cubierto
// vuelve al shell sin haber escrito (si ya tomó el lock, lo suelta antes);
// con algo escrito, el error es de Go y queda en `go-error:`.

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func (ad *adder) command(c *commentsArgs) error {
	switch c.command {
	case "status":
		return ad.statusText(c)
	case "entries":
		return ad.entries(c)
	case "diff":
		return ad.diff(c)
	case "init":
		return ad.initDocument()
	case "delete":
		return ad.deleteComments(c)
	case "renumber":
		return ad.renumber(c)
	case "save":
		return ad.saveCompare(c)
	case "prepare":
		return ad.prepare(c)
	}
	panic("comments " + c.command)
}

// ── Contexto y guards ───────────────────────────────────────────────────────

// selectContext es comments_select_context. Un contexto guardado que el shell
// no podría cargar vuelve al shell, que da su error.
func (ad *adder) selectContext(requested string) (*cmState, error) {
	cm, err := ad.load()
	if err != nil {
		return nil, err
	}
	if requested != "" {
		if cm.context != requested {
			cm.context = requested
			branches, err := localBranches()
			if err != nil {
				return nil, err
			}
			if err := cm.loadStored(branches); err != nil {
				return nil, err
			}
		}
	} else if cm.context == "" && !cm.active {
		branches, err := localBranches()
		if err != nil {
			return nil, err
		}
		toks, err := cm.storedTokens(branches)
		if err != nil {
			return nil, err
		}
		if len(toks) > 1 {
			return nil, addErr(1, "select a comments context with --context")
		}
		if len(toks) == 1 {
			cm.context = toks[0]
			if err := cm.loadStored(branches); err != nil {
				return nil, err
			}
		}
	}
	if cm.context == "" {
		return nil, addErr(1, "comments context not found")
	}
	if cm.dir == "" {
		if cm.dir, err = cm.resultDir(cm.context); err != nil {
			return nil, err
		}
	}
	if cm.dir == "" {
		return nil, addErr(1, "comments context has no retained documents")
	}
	return cm, nil
}

// docRevision es comments_revision, con el Shared del repositorio validado
// como comments_document_safe_path.
func (cm *cmState) docRevision(path string) (string, error) {
	if cm.top != "" && path == cm.top+"/.review/comments.md" {
		if existsOrLink(path) {
			if err := cm.repositoryDocSafe(path); err != nil {
				return "", err
			}
		} else if st, err := os.Lstat(cm.top + "/.review"); err == nil && !st.IsDir() {
			return "", unsupported{"shared del repositorio inseguro"}
		} else if out, code, err := git("-C", cm.top, "ls-files", "--unmerged", "--", ".review/comments.md"); err != nil || code != 0 || len(out) > 0 {
			return "", unsupported{"shared del repositorio en conflicto"}
		}
	}
	return cm.revision(path)
}

// checkGuards es comments_check_guards.
func (cm *cmState) checkGuards(context, document, path string) error {
	if context != "" && context != cm.guard {
		return errStaleContext
	}
	if document != "" {
		rev, err := cm.docRevision(path)
		if err != nil {
			return err
		}
		if rev != document {
			return errStaleDocument
		}
	}
	return nil
}

func (cm *cmState) repositoryShared(document string) bool {
	return document == "shared" && (cm.scope == "repository" || cm.repoShared)
}

var errRepositoryShared = addExit{msg: "error: repository Shared can only be changed inside a review", code: 2}

// ── Reemplazo de un documento ───────────────────────────────────────────────

// replace es comments_replace sin append: otra lectura del estado, un
// candidato hermano copiado de source, otra lectura más y el rename.
func (ad *adder) replace(cm *cmState, path, source string, data []byte, expected, guard string) error {
	reload := func() (*cmState, error) {
		if cm.scope != "active" && cm.context != "" && guard != "" {
			return ad.selectContext(cm.context)
		}
		return ad.load()
	}
	st, err := reload()
	if err != nil {
		return err
	}
	if err := st.checkGuards(guard, expected, path); err != nil {
		return err
	}
	if injectArgs("mktemp", path+".candidate.XXXXXX") != nil {
		return addErr(1, "could not create comments candidate")
	}
	cand, err := createTemp(path + ".candidate")
	if err != nil {
		if !ad.wrote {
			return unsupported{"no se pudo crear el candidato"}
		}
		return addErr(1, "could not create comments candidate")
	}
	ad.wrote = true
	if injectArgs("cp", source, cand) != nil || os.WriteFile(cand, data, 0o600) != nil {
		return addErr(1, "could not write comments candidate: %s", cand)
	}
	if st, err = reload(); err != nil {
		return err
	}
	if err := st.store().safeCommentsPath(path); err != nil {
		return err
	}
	if st.checkGuards(guard, expected, path) != nil {
		return addErr(4, "comments document is stale; candidate preserved at %s", cand)
	}
	if injectArgs("mv", cand, path) != nil || os.Rename(cand, path) != nil {
		return addErr(1, "could not replace comments document; candidate preserved at %s", cand)
	}
	return nil
}

// readDocument lee un documento que awk vería igual que Go.
func readDocument(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, unsupported{"documento ilegible"}
	}
	return raw, nil
}

const unbounded = "comment boundaries could not be preserved; document unchanged"

// ── init ────────────────────────────────────────────────────────────────────

// initDocument es el case init|add del verbo para init.
func (ad *adder) initDocument() error {
	a := &ad.a
	cm, err := ad.load()
	if err != nil {
		return err
	}
	if !cm.active {
		return addErr(2, "comments capture requires an active review or compare")
	}
	denied := addErr(2, "%s comments cannot be created in this session", a.document)
	if !cm.allow(a.document) {
		return denied
	}
	if err := ad.expectDocument(cm); err != nil {
		return err
	}
	initialGuard := cm.guard
	initialPreparation := cm.session != "" && !cm.provisional
	if err := ad.takeLock(cm.root(), firstNonEmpty(a.useContext, a.context, cm.context, cm.guard)); err != nil {
		return err
	}
	if cm, err = ad.load(); err != nil {
		return err
	}
	if cm.guard != initialGuard || (a.expectContext != "" && a.expectContext != cm.guard) {
		return errStaleContext
	}
	if !cm.allow(a.document) {
		return denied
	}
	capture := cm.captureGuard
	if err := ad.materialize(cm); err != nil {
		return err
	}
	target := cm.dir + "/" + a.document + ".md"
	revision, err := cm.revision(target)
	if err != nil {
		return err
	}
	session := cm.session
	if ad.lock.path != cm.root()+"/locks/"+cm.context+".lock" {
		ad.unlock()
		if err := ad.takeLock(cm.root(), cm.context); err != nil {
			return err
		}
	}
	if cm, err = ad.load(); err != nil {
		return err
	}
	if cm.session != session || cm.captureGuard != capture {
		return errStaleContext
	}
	if err := cm.checkGuards("", revision, target); err != nil {
		return err
	}
	if initialPreparation && a.expectDoc != "" && a.expectDoc != revision {
		return errStaleDocument
	}
	if revision == "absent" {
		tmp := firstNonEmpty(os.Getenv("TMPDIR"), "/tmp")
		if err := ad.replace(cm, target, tmp+"/git-review-comment.a1B2c3", commentsHeader(cm.context), "absent", cm.guard); err != nil {
			return err
		}
	}
	ad.stdout = []byte(target + "\n")
	return nil
}

// commentsHeader es comments_header.
func commentsHeader(context string) []byte {
	return []byte("# Comments\n\n<!-- git-review-comments v1\ncontext " + context + "\n-->\n")
}

// ── delete y renumber ───────────────────────────────────────────────────────

func (ad *adder) deleteComments(c *commentsArgs) error {
	cm, err := ad.selectContext(c.context)
	if err != nil {
		return err
	}
	if cm.repositoryShared(c.document) {
		return errRepositoryShared
	}
	context, guard := cm.context, cm.guard
	path := cm.dir + "/" + c.document + ".md"
	revision, err := cm.revision(path)
	if err != nil {
		return err
	}
	if err := cm.checkGuards(c.expectContext, c.expectDoc, path); err != nil {
		return err
	}
	if err := ad.takeLock(cm.root(), context); err != nil {
		return err
	}
	if cm, err = ad.selectContext(context); err != nil {
		return err
	}
	if cm.scope != "active" && cm.scope != "result" && cm.scope != "repository" {
		return addErr(2, "deleting comments requires an active preparation or retained result")
	}
	path = cm.dir + "/" + c.document + ".md"
	if err := cm.checkGuards(guard, revision, path); err != nil {
		return err
	}
	ref, docs, err := cm.retainedDocuments(c.document)
	if err != nil {
		return err
	}
	if c.entry != "" {
		if err := ad.deleteEntry(cm, path, c.entry, guard, revision); err != nil {
			return err
		}
		ad.stdout = fmt.Appendf(nil, "Deleted %s comment entry %s.\n", c.document, c.entry)
	} else {
		ad.wrote = true
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		ad.stdout = fmt.Appendf(nil, "Deleted %s comments.\n", c.document)
	}
	if ref != "" {
		// Con el mensaje ya impreso, el shell sale 1 si no puede retener.
		oids, err := entryVersions(docs)
		if err == nil {
			err = keepOids(ref, oids)
		}
		if err != nil {
			return addExit{code: 1}
		}
	}
	return nil
}

// retainedDocuments: la ref que conserva las revisiones de un resultado y los
// documentos que la arman después del borrado. "" si no hay que tocarla.
func (cm *cmState) retainedDocuments(document string) (string, []string, error) {
	if cm.scope != "result" {
		return "", nil, nil
	}
	docs := []string{cm.dir + "/local.md"}
	ref := ""
	switch {
	case cm.kind == "compare" && document == "local":
		ref = "refs/worktree/review-compare/comments/" + cm.context
	case cm.kind == "review":
		ref = "refs/worktree/review-start/comments/" + cm.context
	default:
		return "", nil, nil
	}
	if ok, err := refExists(ref); err != nil || !ok {
		return "", nil, err
	}
	if cm.kind == "review" {
		docs = append(docs, cm.dir+"/shared.md")
		prior, err := cm.field(cm.dir+"/manifest", "previous_result")
		if err != nil {
			return "", nil, err
		}
		session, err := cm.field(cm.dir+"/manifest", "session")
		if err != nil {
			return "", nil, err
		}
		if session != "" && !validToken(session) {
			return "", nil, unsupported{"token de comentarios inválido"}
		}
		if session != "" && prior != "" && prior != "absent" {
			if st, err := os.Stat(cm.root() + "/sessions/" + session); err == nil && st.IsDir() {
				if !validToken(prior) {
					return "", nil, unsupported{"token de comentarios inválido"}
				}
				dir := cm.root() + "/results/" + cm.context + "/" + prior
				docs = append(docs, dir+"/local.md", dir+"/shared.md")
			}
		}
	}
	for _, doc := range docs {
		if isRegular(doc) {
			if _, err := readDocument(doc); err != nil {
				return "", nil, err
			}
		}
	}
	return ref, docs, nil
}

// deleteEntry es comments_delete_entry.
func (ad *adder) deleteEntry(cm *cmState, path, ordinal, guard, revision string) error {
	if !positiveDec(ordinal) {
		return addErr(1, "--entry requires a positive physical ordinal")
	}
	if revision == "absent" {
		return addErr(1, "comments document is absent")
	}
	if _, err := readDocument(path); err != nil {
		return err
	}
	if injectArgs("mktemp", path+".snapshot.XXXXXX") != nil {
		return addExit{code: 1}
	}
	snapshot, err := createTemp(path + ".snapshot")
	if err != nil {
		return unsupported{"no se pudo crear la copia del documento"}
	}
	defer scratch(snapshot).run()
	if injectArgs("cp", path, snapshot) != nil {
		return addErr(1, "could not read comments document")
	}
	raw, err := os.ReadFile(path)
	if err != nil || os.WriteFile(snapshot, raw, 0o600) != nil {
		return addErr(1, "could not read comments document")
	}
	if blobID(cm.format, raw) != revision {
		return errStaleDocument
	}
	count, infence, html := contourScanRaw(raw)
	if html {
		return addErr(1, unbounded)
	}
	n, ok := smallDec(ordinal)
	if !ok || n > count {
		return addErr(1, "comment entry not found")
	}
	if injectArgs("mktemp", path+".candidate.XXXXXX") != nil {
		return addExit{code: 1}
	}
	candidate, err := createTemp(path + ".candidate")
	if err != nil {
		return unsupported{"no se pudo crear el candidato"}
	}
	data := contourDelete(raw, n)
	if infence || os.WriteFile(candidate, data, 0o600) != nil {
		_ = os.Remove(candidate)
		return addErr(1, unbounded)
	}
	ad.wrote = true
	_ = os.Remove(snapshot)
	if err := ad.replace(cm, path, candidate, data, revision, guard); err != nil {
		return err
	}
	_ = os.Remove(candidate)
	return nil
}

func (ad *adder) renumber(c *commentsArgs) error {
	cm, err := ad.selectContext(c.context)
	if err != nil {
		return err
	}
	if cm.repositoryShared(c.document) {
		return errRepositoryShared
	}
	path := cm.dir + "/" + c.document + ".md"
	if err := cm.checkGuards(c.expectContext, c.expectDoc, path); err != nil {
		return err
	}
	if !isRegular(path) {
		return addErr(1, "comments document is absent")
	}
	context := cm.context
	if err := ad.takeLock(cm.root(), context); err != nil {
		return err
	}
	if cm, err = ad.selectContext(context); err != nil {
		return err
	}
	path = cm.dir + "/" + c.document + ".md"
	guard := cm.guard
	revision, err := cm.revision(path)
	if err != nil {
		return err
	}
	if revision == "absent" {
		return addErr(1, "comments document is absent")
	}
	if err := cm.checkGuards(c.expectContext, c.expectDoc, path); err != nil {
		return err
	}
	if _, err := readDocument(path); err != nil {
		return err
	}
	if injectArgs("mktemp", path+".candidate.XXXXXX") != nil {
		return addExit{code: 1}
	}
	candidate, err := createTemp(path + ".candidate")
	if err != nil {
		return unsupported{"no se pudo crear el candidato"}
	}
	var data []byte
	raw, err := os.ReadFile(path)
	ok := err == nil
	if ok {
		data, ok = contourRenumber(raw)
	}
	if !ok || os.WriteFile(candidate, data, 0o600) != nil {
		_ = os.Remove(candidate)
		return addErr(1, unbounded)
	}
	if string(data) == string(raw) {
		_ = os.Remove(candidate)
		return nil
	}
	ad.wrote = true
	if err := ad.replace(cm, path, candidate, data, revision, guard); err != nil {
		return err
	}
	_ = os.Remove(candidate)
	return nil
}

// ── save ────────────────────────────────────────────────────────────────────

// saveCompare es comments_save_compare: publica la preparación de una
// comparación como resultado retenido, sin cerrarla.
func (ad *adder) saveCompare(c *commentsArgs) error {
	cm, err := ad.load()
	if err != nil {
		return err
	}
	if !cm.active || cm.kind != "compare" {
		return addErr(2, "saving comments requires an active compare")
	}
	if cm.session == "" || cm.provisional {
		return addErr(1, "there are no comments to save")
	}
	guards := func() error {
		if err := cm.checkGuards(c.expectContext, c.expectLocal, cm.dir+"/local.md"); err != nil {
			return err
		}
		return cm.checkGuards(c.expectContext, c.expectShared, cm.dir+"/shared.md")
	}
	if err := guards(); err != nil {
		return err
	}
	context := cm.context
	if err := ad.takeLock(cm.root(), context); err != nil {
		return err
	}
	if cm, err = ad.load(); err != nil {
		return err
	}
	if err := guards(); err != nil {
		return err
	}
	s := cm.store()
	s.r = &review{gitdir: cm.gitdir, format: cm.format, head: cm.head, cur: cm.branch, cfg: cm.cfg}
	s.context, s.session, s.ccDir, s.manifest = context, cm.session, cm.dir, cm.dir+"/manifest"
	plan, err := s.planCompare("compare", false, nil)
	if err != nil {
		return err
	}
	guard := cm.guard
	plan.staleCode = 4
	plan.check = func() error {
		now, err := ad.load()
		if err != nil {
			return err
		}
		return now.checkGuards(guard, "", "")
	}
	ad.wrote = true
	if err := s.publishCompare(plan); err != nil {
		return err
	}
	ad.stdout = []byte("Comments saved.\n")
	return nil
}

// ── Lecturas ────────────────────────────────────────────────────────────────

// entryRows es comments_entries: el documento leído una vez, con su revisión
// releída al final.
func (ad *adder) entryRows(cm *cmState, document, expect string) (path, revision, rows string, err error) {
	fail := func(err error) (string, string, string, error) { return "", "", "", err }
	if path, err = cm.documentPath(document); err != nil {
		return fail(err)
	}
	if revision, err = cm.docRevision(path); err != nil {
		return fail(err)
	}
	if revision != "absent" {
		// La primera revisión la da git, como en el shell: las pruebas cambian
		// el archivo justo después de esa lectura.
		out, code, err := git("hash-object", "--no-filters", "--", path)
		if err != nil || code != 0 {
			return fail(unsupported{"hash-object"})
		}
		revision = strings.TrimRight(string(out), "\n")
	}
	if expect != "" && expect != revision {
		return fail(errStaleDocument)
	}
	if revision == "absent" {
		return fail(addErr(1, "comments document is absent"))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fail(unsupported{"documento ilegible"})
	}
	if blobID(cm.format, raw) != revision {
		return fail(errStaleDocument)
	}
	rows, ok := contourEntries(raw)
	if !ok {
		return fail(addErr(1, unbounded))
	}
	if fileRevision(cm.format, path) != revision {
		return fail(errStaleDocument)
	}
	return path, revision, rows, nil
}

func (ad *adder) entries(c *commentsArgs) error {
	cm, err := ad.selectContext(c.context)
	if err != nil {
		return err
	}
	path, revision, rows, err := ad.entryRows(cm, c.document, "")
	if err != nil {
		return err
	}
	var p porcelain
	p.row("comments-document", path, cm.context, c.document, "present", revision)
	p.WriteString(rows)
	ad.stdout = p.Bytes()
	return nil
}

var (
	errNoRange   = addExit{msg: "error: comment has no reproducible historical range", code: 5}
	errNoHistory = addExit{msg: "error: historical revision or content not found", code: 5}
)

// diff es comments_diff: el rango histórico que guarda una entrada.
func (ad *adder) diff(c *commentsArgs) error {
	cm, err := ad.selectContext(c.context)
	if err != nil {
		return err
	}
	if !positiveDec(c.entry) {
		return addErr(1, "--entry requires a positive physical ordinal")
	}
	if err := cm.checkGuards(c.expectContext, "", ""); err != nil {
		return err
	}
	_, _, rows, err := ad.entryRows(cm, c.document, c.expectDoc)
	if err != nil {
		return err
	}
	ordinal, ok := smallDec(c.entry)
	found, unversioned := false, false
	var version, located []string
	encoded := map[string]string{}
	for _, row := range strings.Split(rows, "\n") {
		f := strings.Split(row, "\t")
		if !ok || len(f) < 2 || f[1] != strconv.Itoa(ordinal) {
			continue
		}
		switch f[0] {
		case "comment-entry":
			found = true
		case "comment-version":
			version = f[2:]
		case "comment-path":
			encoded[f[2]] = f[3]
		case "comment-unversioned":
			unversioned = true
		case "comment-location", "comment-columns":
			located = append(located, row)
		}
	}
	if !found {
		return addErr(1, "comment entry not found")
	}
	if len(version) != 2 {
		return errNoRange
	}
	trees, paths, blobs := map[string]string{}, map[string]string{}, map[string]string{}
	sides := []string{"base", "head"}
	for i, side := range sides {
		if trees[side], err = revParse(version[i] + "^{tree}"); err != nil {
			return err
		}
	}
	if trees["base"] == "" || trees["head"] == "" {
		return errNoHistory
	}
	for _, side := range sides {
		if encoded[side] == "" {
			continue
		}
		path := decodeCommentsPath(encoded[side])
		if strings.ContainsAny(path, "\t\r\n") {
			return addErr(1, "comment path cannot be represented in porcelain")
		}
		blob, err := revParse(trees[side] + ":" + path)
		if err != nil {
			return err
		}
		if blob == "" || objectType(blob) != "blob" {
			return errNoHistory
		}
		paths[side], blobs[side] = path, blob
	}
	args := []string{"--no-pager", "diff", "--no-ext-diff", "--no-textconv", trees["base"], trees["head"], "--"}
	if paths["base"] != "" {
		args = append(args, ":(top,literal)"+paths["base"])
	}
	if paths["head"] != "" && paths["head"] != paths["base"] {
		args = append(args, ":(top,literal)"+paths["head"])
	}
	var rendered []byte
	failed := false
	// Una entrada general también necesita los blobs cambiados, no sólo los
	// dos árboles.
	if !c.porcelain || len(paths) == 0 {
		out, code, err := git(args...)
		if err != nil {
			return err
		}
		if strings.IndexByte(string(out), 0) >= 0 {
			return unsupported{"diff con NUL"}
		}
		rendered, failed = out, code != 0
	}
	if unversioned {
		fmt.Fprintln(os.Stderr, "note: the captured location was unversioned; this range shows only the recorded Git objects")
	}
	if failed {
		return errNoHistory
	}
	if !c.porcelain {
		if text := strings.TrimRight(string(rendered), "\n"); text != "" {
			ad.stdout = []byte(text + "\n")
		}
		return nil
	}
	var p porcelain
	p.row("comment-diff", c.entry, trees["base"], trees["head"])
	if len(paths) > 0 {
		for _, side := range sides {
			if paths[side] != "" {
				p.row("comment-blob", encodeCommentsPath(paths[side]), side, "present", blobs[side])
			} else {
				p.row("comment-blob", encodeCommentsPath(paths["base"]+paths["head"]), side, "absent")
			}
		}
	}
	for _, row := range located {
		p.WriteString(row + "\n")
	}
	ad.stdout = p.Bytes()
	return nil
}

// revParse es `git rev-parse --verify <rev> 2>/dev/null || true`.
func revParse(rev string) (string, error) {
	out, _, err := git("rev-parse", "--verify", rev)
	return strings.TrimRight(string(out), "\n"), err
}

// decodeCommentsPath es comments_decode_path de una ruta que encodedPathOK ya
// validó.
func decodeCommentsPath(s string) string {
	return strings.NewReplacer("%25", "%", "%09", "\t", "%0D", "\r", "%0A", "\n", "%3E", ">").Replace(s)
}

// statusText es `comments status` para una persona: las mismas filas que
// --porcelain, con el awk del shell.
func (ad *adder) statusText(c *commentsArgs) error {
	out, err := commentsStatus(c.context, c.all)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, row := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		f := append(strings.Split(row, "\t"), "", "", "", "", "")
		switch f[0] {
		case "comments-identity":
			b.WriteString(f[2] + "\n")
		case "comments-context":
			b.WriteString("Context: " + f[1] + " (" + f[2] + ", " + f[3] + ")\n")
		case "comments-document":
			b.WriteString(f[3] + ": " + f[4] + " — " + f[1] + "\n")
		case "comments-count":
			b.WriteString("Entries: " + f[2] + "\n")
		case "comments-diagnostic":
			b.WriteString(f[3] + "\n")
		}
	}
	ad.stdout = []byte(b.String())
	return nil
}
