package main

// comments_prepare.go: `git review comments prepare`, que termina una entrega
// de Shared que un finish dejó pendiente (comments_prepare). La entrega, la
// publicación y la liberación del Shared son las de finish.go; acá están la
// validación de la entrega guardada, --check y el árbol del undo.

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

var errNoDelivery = addExit{msg: "error: there is no pending Shared delivery for this context", code: 2}

// deliveryOf es comments_delivery_load: la entrega de dir, con su rama de
// origen y el destino validados. Devuelve el contexto que usa finish.
func (ad *adder) deliveryOf(cm *cmState, dir string) (*finCtx, error) {
	s := cm.store()
	path := dir + "/delivery"
	if err := s.safeCommentsPath(path); err != nil {
		return nil, err
	}
	if !isRegular(path) {
		return nil, errNoDelivery
	}
	fields := map[string]string{}
	for _, key := range []string{"branch", "source_branch", "root", "state", "index_entry", "staged_entry", "workspace"} {
		v, err := cm.field(path, key)
		if err != nil {
			return nil, err
		}
		fields[key] = v
	}
	if fields["root"] != cm.top || fields["branch"] != cm.branch {
		return nil, addErr(1, "Shared delivery belongs to another branch or destination")
	}
	source := fields["source_branch"]
	if source == "" {
		return nil, unsupported{"entrega sin rama de origen"}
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
		return nil, addErr(1, "Shared delivery destination is not a safe regular file")
	}
	if fields["workspace"] == "1" {
		return nil, unsupported{"entrega de un checkout administrado"}
	}
	s.r = &review{gitdir: cm.actualGitdir(), format: cm.format, head: cm.head, cur: source, cfg: cm.cfg}
	s.top, s.context, s.session, s.ccDir, s.manifest = cm.top, cm.context, session, dir, dir+"/manifest"
	return &finCtx{saveCtx: s, deliver: fields["state"], deliveryBranch: fields["branch"],
		indexEntry: fields["index_entry"], stagedEntry: fields["staged_entry"], rewritePending: true}, nil
}

func (ad *adder) prepare(c *commentsArgs) error {
	cm, err := ad.selectContext(c.context)
	if err != nil {
		return err
	}
	f, err := ad.deliveryOf(cm, cm.dir)
	if err != nil {
		return err
	}
	if f.deliver != "pending" && f.deliver != "delivered" {
		return errNoDelivery
	}
	shared, baseline, dest := cm.dir+"/shared.md", cm.dir+"/source-baseline.md", cm.top+"/.review/comments.md"
	location, err := cm.field(cm.dir+"/manifest", "shared_location")
	if err != nil {
		return err
	}
	if f.deliver == "delivered" && location == "repository" && !isRegular(shared) {
		// Ya entregada: el documento vive en el repositorio.
		if err := cm.checkGuards(c.expectContext, c.expectDoc, dest); err != nil {
			return err
		}
		if c.check && c.porcelain {
			return ad.checkDelivery(cm, c, f.deliver, cm.docRevision)
		}
		ad.stdout = []byte("Shared comments prepared.\n")
		return nil
	}
	for _, doc := range []string{baseline, shared} {
		if err := f.safeCommentsPath(doc); err != nil {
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
		return ad.checkDelivery(cm, c, f.deliver, func(path string) (string, error) {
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
	if f, err = ad.deliveryOf(cm, cm.dir); err != nil {
		return err
	}
	if err := f.planPrepare(cm); err != nil {
		return err
	}
	ad.wrote = true
	shield()
	if f.applyDelivery() != nil {
		return addExit{code: 1}
	}
	if err := f.publish(); err != nil {
		return err
	}
	if f.undoTree(cm) != nil || f.releaseShared("") != nil {
		return addExit{code: 1}
	}
	session, _, dir, err := cm.preflight(f.r.cur)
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
		origin.commentBlob, origin.commentMode = f.commentBlob, f.commentMode
		if origin.releaseShared(original) != nil {
			return addExit{code: 1}
		}
	}
	ad.stdout = []byte("Shared comments prepared.\n")
	return nil
}

// checkDelivery es prepare --check: los tres documentos y, para una persona,
// el diff entre lo preparado y el destino.
func (ad *adder) checkDelivery(cm *cmState, c *commentsArgs, state string, revision func(string) (string, error)) error {
	var p porcelain
	if c.porcelain {
		p.row("comments-delivery", cm.context, state, "Shared comments delivery.")
	}
	shared, dest := cm.dir+"/shared.md", cm.top+"/.review/comments.md"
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

// planPrepare deja en el shell, antes de escribir, lo que el cierre en Go
// tampoco cubre, y completa lo que usan applyDelivery y publish.
func (f *finCtx) planPrepare(cm *cmState) error {
	shared, base, dest := f.ccDir+"/shared.md", f.ccDir+"/source-baseline.md", cm.top+"/.review/comments.md"
	if _, err := cm.docRevision(dest); err != nil {
		return err
	}
	if !isRegular(shared) {
		return addErr(1, "prepared Shared comments are absent")
	}
	if f.indexEntry == "" {
		return unsupported{"entrega sin la entrada del índice"}
	}
	if kind, err := cm.field(f.manifest, "kind"); err != nil || kind != "review" {
		return unsupported{"entrega que no es de una review"}
	}
	for _, doc := range []string{"local.md", "shared.md", "source-baseline.md", "source-current.md", "source-previous.md", "source-conflict", "delivery"} {
		if path := f.ccDir + "/" + doc; existsOrLink(path) && !isRegularFile(path) {
			return unsupported{"archivo de comentarios especial"}
		}
	}
	match, err := sameRegular(base, dest)
	if err != nil {
		return err
	}
	equal, err := sameRegular(shared, dest)
	if err != nil {
		return err
	}
	// La comparación línea a línea es el awk del shell, que las pruebas
	// interceptan.
	if !match && !equal && isRegular(base) && isRegular(dest) && eolConversion(cm.top) {
		return unsupported{"destino de comentarios con conversión de fin de línea"}
	}
	if _, err := f.priorResult(); err != nil {
		return err
	}
	out, code, err := git("rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil || code != 0 {
		return unsupported{"rev-parse --git-path index"}
	}
	f.index = strings.TrimRight(string(out), "\n")
	raw, err := os.ReadFile(shared)
	if err != nil {
		return unsupported{"shared ilegible"}
	}
	f.commentBlob, f.commentMode = blobID(cm.format, raw), "100644"
	if strings.HasPrefix(f.indexEntry, "100755 ") {
		f.commentMode = "100755"
	}
	return nil
}

// undoTree actualiza sólo el Shared entregado en el árbol que el undo del
// finish va a comparar; leer el worktree entero absorbería ediciones
// posteriores.
func (f *finCtx) undoTree(cm *cmState) error {
	key := "branch." + f.r.cur + ".reviewundoouttree"
	old := cm.cfg.get(key)
	if old == "" {
		return nil
	}
	index, err := createTemp(cm.gitdir + "/comments-undo-index")
	if err != nil {
		return err
	}
	_ = os.Remove(index)
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := gitW(env, "read-tree", old); err != nil {
		return err
	}
	if _, err := gitW(env, "update-index", "--add", "--cacheinfo", "100644,"+f.commentBlob+",.review/comments.md"); err != nil {
		return err
	}
	tree, err := gitW(env, "write-tree")
	if err != nil {
		return err
	}
	_ = os.Remove(index)
	return gitConfig(key, tree)
}
