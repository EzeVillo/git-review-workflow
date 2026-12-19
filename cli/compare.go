package main

// compare.go: lo que una review de compare (`git review compare`) agrega al
// abort: comments_retain_compare publica las notas de la sesión como una
// generación de resultados del contexto (comments_publish con kind compare)
// y, si la comparación tenía su rango fijado o ya retenía revisiones,
// conserva los commits base/head de los comentarios en
// refs/worktree/review-compare/comments/<contexto>
// (compare_keep_comment_revisions). Después del borrado de la rama,
// review_drop_session compare suelta la ref de sesión. No hay marcador de
// delta que restaurar.

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// comparePlan es lo que comments_retain_compare va a hacer, leído antes del
// lock. publish es falso si la sesión no tiene contexto o no es de compare.
type comparePlan struct {
	publish   bool
	retain    bool   // compare_retain_objects
	retainRef string // refs/worktree/review-compare/comments/<contexto>
	prior     string // la generación vigente, o ""
	// comments save: la preparación sigue abierta, así que el puntero sólo se
	// publica si check confirma el guard, y un documento cambiado sale 4.
	check     func() error
	staleCode int
}

// planCompare valida, antes de escribir, lo que la publicación va a leer. Un
// caso que el shell rechaza o no está cubierto vuelve al shell.
func (s *saveCtx) planCompare(kind string, sessionRef bool, refs map[string]bool) (*comparePlan, error) {
	p := &comparePlan{}
	if s.session == "" || s.context == "" || kind != "compare" {
		return p, nil
	}
	p.publish = true
	p.retainRef = "refs/worktree/review-compare/comments/" + s.context
	p.retain = sessionRef || refs[p.retainRef]
	parent := s.cmRoot + "/results/" + s.context
	if !s.safeCommentsPath(parent+"/current") || !s.safeCommentsPath(parent+"/.generation.XXXXXX") {
		return nil, unsupported{"ruta de comentarios insegura"}
	}
	prior, err := s.resultDir(s.context)
	if err != nil {
		return nil, err
	}
	p.prior = prior
	for _, doc := range []string{"local.md", "shared.md"} {
		path := s.ccDir + "/" + doc
		if existsOrLink(path) && !isRegularFile(path) {
			return nil, unsupported{"documento de comentarios especial"}
		}
	}
	for _, name := range []string{"source-baseline.md", "source-current.md", "source-previous.md", "source-conflict", "delivery"} {
		path := s.ccDir + "/" + name
		if existsOrLink(path) && !isRegularFile(path) {
			return nil, unsupported{"archivo de comentarios especial"}
		}
	}
	// Los mismos documentos que leerá compare_keep: un bloque que Go no
	// entiende vuelve al shell antes del lock.
	docs := []string{s.ccDir + "/local.md", s.ccDir + "/shared.md"}
	if prior != "" {
		docs = append(docs, prior+"/local.md", prior+"/shared.md")
	}
	if p.retain {
		if _, err := commentVersions(docs...); err != nil {
			return nil, err
		}
	}
	for _, key := range []string{"session", "kind", "full_base", "last_tip"} {
		if _, err := s.manifestField(s.manifest, key); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// resultDir es comments_result_dir: la generación que nombra current, o "".
// Lo que el shell rechazaría con un error vuelve al shell.
func (s *saveCtx) resultDir(context string) (string, error) {
	cur := s.cmRoot + "/results/" + context + "/current"
	if !s.safeCommentsPath(cur) {
		return "", unsupported{"ruta de comentarios insegura"}
	}
	st, err := os.Stat(cur)
	if err != nil {
		return "", nil
	}
	if !st.Mode().IsRegular() {
		return "", unsupported{"resultado de comentarios ilegible"}
	}
	raw, err := os.ReadFile(cur)
	if err != nil {
		return "", unsupported{"resultado de comentarios ilegible"}
	}
	gen := strings.TrimSuffix(string(raw), "\n")
	if !validToken(gen) || strings.Contains(gen, "\n") {
		return "", unsupported{"token de comentarios inválido"}
	}
	dir := s.cmRoot + "/results/" + context + "/" + gen
	if !s.safeCommentsPath(dir + "/manifest") {
		return "", unsupported{"ruta de comentarios insegura"}
	}
	if !isRegularFile(dir + "/manifest") {
		return "", unsupported{"resultado de comentarios incompleto"}
	}
	return dir, nil
}

// fileRevision es comments_revision de un archivo común: su id de blob o
// "absent".
func fileRevision(format, path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "absent"
	}
	return blobID(format, raw)
}

// publishCompare es comments_publish "$cc_context" "$cc_dir" de una sesión de
// compare, sin guard. Escribe con el lock tomado; cualquier error es un
// saveFailure con el mensaje del shell (abort sale 1).
func (s *saveCtx) publishCompare(p *comparePlan) error {
	fail := func(msg string) error {
		if msg != "" {
			fmt.Fprintln(os.Stderr, "error: "+msg)
		}
		return saveFailure{code: 1}
	}
	stale := func(msg string) error {
		fmt.Fprintln(os.Stderr, "error: "+msg)
		return saveFailure{code: max(p.staleCode, 1)}
	}
	parent := s.cmRoot + "/results/" + s.context
	cur := parent + "/current"
	previous := "absent"
	if existsOrLink(cur) {
		if !isRegularFile(cur) {
			return fail("unsafe comments path: " + cur)
		}
		previous = fileRevision(s.r.format, cur)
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
	var id bytes.Buffer
	id.WriteString(tmp)
	id.WriteByte(0)
	id.WriteString(strconv.Itoa(os.Getpid()))
	id.WriteByte(0)
	gen := blobID(s.r.format, id.Bytes())
	dest := parent + "/" + gen
	if existsOrLink(dest) {
		return fail("comments generation already exists")
	}
	present := map[string]string{"local": "absent", "shared": "absent"}
	for _, doc := range []string{"local", "shared"} {
		src := s.ccDir + "/" + doc + ".md"
		if existsOrLink(src) && !isRegularFile(src) {
			return fail("unsafe comments generation source")
		}
		if isRegularFile(src) {
			if err := copyComments(src, tmp+"/"+doc+".md"); err != nil {
				return fail("could not copy comments document: " + doc)
			}
			present[doc] = "present"
		}
	}
	for _, name := range []string{"source-baseline.md", "source-current.md", "source-previous.md", "source-conflict", "delivery"} {
		src := s.ccDir + "/" + name
		if isRegularFile(src) {
			if err := copyComments(src, tmp+"/"+name); err != nil {
				return fail("")
			}
		}
	}
	var man strings.Builder
	fmt.Fprintf(&man, "context\t%s\nlocal\t%s\nshared\t%s\n", s.context, present["local"], present["shared"])
	for _, doc := range []string{"local", "shared"} {
		fmt.Fprintf(&man, "%s_revision\t%s\n", doc, fileRevision(s.r.format, tmp+"/"+doc+".md"))
	}
	if isRegularFile(s.manifest) {
		if session, _ := s.manifestField(s.manifest, "session"); session != "" {
			fmt.Fprintf(&man, "session\t%s\n", session)
		}
		for _, key := range []string{"kind", "full_base", "last_tip"} {
			if v, _ := s.manifestField(s.manifest, key); v != "" {
				fmt.Fprintf(&man, "%s\t%s\n", key, v)
			}
		}
	}
	cand := tmp + "/manifest.candidate"
	if err := os.WriteFile(cand, []byte(man.String()), 0o644); err != nil {
		return fail("could not write comments generation manifest")
	}
	if err := injectArgs("mv", cand, tmp+"/manifest"); err != nil {
		return fail("could not publish comments generation manifest")
	}
	if err := os.Rename(cand, tmp+"/manifest"); err != nil {
		return fail("could not publish comments generation manifest")
	}
	for _, doc := range []string{"local", "shared"} {
		src, copied := s.ccDir+"/"+doc+".md", tmp+"/"+doc+".md"
		if isRegularFile(copied) {
			if !bytes.Equal(mustRead(src), mustRead(copied)) {
				return stale("comments document is stale")
			}
		} else if existsOrLink(src) {
			return stale("comments document is stale")
		}
	}
	if err := injectArgs("mv", tmp, dest); err != nil {
		return fail("could not publish comments generation")
	}
	if err := os.Rename(tmp, dest); err != nil {
		return fail("could not publish comments generation")
	}
	if p.retain {
		docs := []string{dest + "/local.md"}
		if p.prior != "" {
			docs = append(docs, p.prior+"/local.md")
		}
		docs = append(docs, dest+"/shared.md")
		if p.prior != "" {
			docs = append(docs, p.prior+"/shared.md")
		}
		if err := keepRevisions(p.retainRef, docs...); err != nil {
			return fail("")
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
	if existsOrLink(cur) && !isRegularFile(cur) {
		return fail("unsafe comments path: " + cur)
	}
	if now := fileRevision(s.r.format, cur); now != previous {
		return stale("comments result is stale; candidate preserved at " + ptr)
	}
	if err := injectArgs("mv", ptr, cur); err != nil {
		return fail("could not publish comments generation pointer")
	}
	if err := os.Rename(ptr, cur); err != nil {
		return fail("could not publish comments generation pointer")
	}
	if p.retain && p.prior != "" {
		if ok, _ := refExists(p.retainRef); ok {
			if err := keepRevisions(p.retainRef, dest+"/local.md", dest+"/shared.md"); err != nil {
				return fail("could not release superseded review revisions")
			}
		}
	}
	return nil
}

// refExists es git show-ref --verify --quiet <ref>.
func refExists(ref string) (bool, error) {
	_, code, err := git("show-ref", "--verify", "--quiet", ref)
	if err != nil {
		return false, err
	}
	return code == 0, nil
}
