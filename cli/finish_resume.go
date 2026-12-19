package main

// finish_resume.go: `finish --resume`, `finish --force` y el cierre
// administrado que esos caminos reanudan (`workspace finish --resume-close`
// y `--close-resolved`).
//
// --force suelto muere antes de mirar la review. --resume sin una salida
// pendiente dice «nothing to resume», salvo un conflicto de step numérico o
// una entrega de comentarios pendiente: esos vuelven al shell antes de
// escribir. Con reviewworkspacepending, el shell ejecuta workspace finish
// --resume-close; acá es la misma función. Un step materializado
// (reviewstep numérico) también vuelve, antes del directorio temporal:
// su cola y la entrega de comentarios las cierra el shell.
//
// La reanudación entra a la salida, lee la fase del progreso y, si no está
// complete, crea otro checkout (workspace resume) y recién entonces publica.
// Un journal de origen con una forma que no reconocemos vuelve al shell antes
// de esa publicación. Si ya creamos el directorio o escribimos pending, el
// fallo sale con el error del shell y no se reejecuta el verbo.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// finishLines escribe cada línea tal cual (la segunda de un finish no lleva
// el prefijo «error:») y sale 1. El log queda en go.
func finishLines(lines ...string) error {
	for _, l := range lines {
		fmt.Fprintln(os.Stderr, l)
	}
	return verbExit{code: 1}
}

// finishDiverged es el rechazo de do_abort cuando la rama del finish tiene
// trabajo que --abort tiraría. El guion largo es el del shell.
func finishDiverged(branch string) error {
	fmt.Fprintf(os.Stderr, "error: %s has changes since the finish; aborting would discard them.\n", branch)
	fmt.Fprintf(os.Stderr, "your work stays on %s — switch there to keep it, or rerun with --force to discard.\n", branch)
	return verbExit{code: 1}
}

// resumeFinish es finish --resume, finish --workspace --resume y el --force
// que no acompaña a --abort (ese muere en finishVerb).
func resumeFinish(flags finishFlags, expect string) (finishResult, error) {
	f, err := loadIdentity(expect, true)
	if err != nil {
		return finishResult{}, err
	}
	kind := flags.kind
	if kind == "resume" {
		// require_not_pending_finish corre antes de reanudar, y sólo si el
		// cierre ya quedó registrado. Un pending sin ese marcador se reanuda.
		if f.r.key("reviewworkspacefinish") != "" {
			return finishResult{}, dieMsg("the review is closed; run git review finish --abort to reopen it")
		}
		if f.r.key("reviewworkspacepending") == "" {
			return f.inPlaceResume()
		}
		kind = "resume-close"
	}
	out, err := f.managedResume(kind, flags.wsDir, 0)
	if err != nil {
		err = f.resumeExit(err)
		res := finishResult{}
		// verbExit ya cortó el mensaje y el dispatcher lo registra como go,
		// aunque el directorio de la reanudación haya quedado creado.
		var v verbExit
		var n notReview
		if f.mutated && !errors.As(err, &v) && !errors.As(err, &n) {
			res.wrote = true
			res.ctx = f.saveCtx
		}
		return res, err
	}
	return finishResult{stdout: out}, nil
}

// workspaceManagedResume es el verbo workspace finish --resume-close /
// --close-resolved. extras es lo que sobra después del directorio.
func workspaceManagedResume(kind, dir string, extras int) ([]byte, error) {
	f, err := loadIdentity("", true)
	if err != nil {
		return nil, err
	}
	out, err := f.managedResume(kind, dir, extras)
	if err != nil {
		return nil, f.resumeExit(err)
	}
	return out, nil
}

// resumeExit convierte un fallo anterior a cualquier escritura en el die del
// shell (o en un unsupported, que reejecuta). Después de escribir, un
// saveFailure se queda: el dispatcher no vuelve al shell.
func (f *finCtx) resumeExit(err error) error {
	if err == nil {
		return nil
	}
	var v verbExit
	var n notReview
	if errors.As(err, &v) || errors.As(err, &n) {
		return err
	}
	var u unsupported
	if errors.As(err, &u) && !f.mutated {
		return err
	}
	if !f.mutated {
		return preWrite(err)
	}
	if f.wroteResult(err) {
		return err
	}
	return saveFailure{code: 1}
}

// wroteResult: el caller de finish tiene que marcar wrote para no reejecutar.
func (f *finCtx) wroteResult(err error) bool {
	var s saveFailure
	return f.mutated && errors.As(err, &s)
}

func preWrite(err error) error {
	if err == nil {
		return nil
	}
	var u unsupported
	var v verbExit
	var n notReview
	if errors.As(err, &u) || errors.As(err, &v) || errors.As(err, &n) {
		return err
	}
	var s saveFailure
	if errors.As(err, &s) {
		if s.msg != "" {
			fmt.Fprintln(os.Stderr, "error: "+s.msg)
		}
		if s.code <= 0 {
			s.code = 1
		}
		return verbExit{code: s.code}
	}
	fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
	return verbExit{code: 1}
}

// inPlaceResume es finish --resume sin salida de workspace pendiente. No
// escribe. El conflicto de un step numérico y una entrega pendiente los
// termina el shell.
func (f *finCtx) inPlaceResume() (finishResult, error) {
	if err := f.pendingDelivery(); err != nil {
		return finishResult{}, err
	}
	cur := f.r.cur
	if !strings.HasPrefix(cur, "review/") {
		n, ok := notOnReview("error: ", false)
		if !ok {
			return finishResult{}, unsupported{"no es una rama review/*"}
		}
		return finishResult{}, n
	}
	r := f.r
	f.src = r.key("reviewsource")
	f.tip = r.key("reviewtip")
	switch {
	case f.src == "":
		return finishResult{}, notReview{stderr: []byte("error: missing review metadata; was " + cur +
			" created with git review start? Switch away, then delete it with 'git branch -D " + cur + "'.\n"), code: 1}
	case f.tip == "":
		return finishResult{}, notReview{stderr: []byte("error: missing review metadata; was " + cur +
			" created with git review start? Discard the review with 'git review abort'.\n"), code: 1}
	case r.key("reviewreadonly") == "1":
		return finishResult{}, notReview{stderr: []byte("error: " + cur + " is a read-only compare review; there is nothing to write back\n" +
			"compare just stages a diff to read — run git review clean " + strings.TrimPrefix(cur, "review/") + " when done.\n"), code: 1}
	}
	if strings.ContainsAny(cur+f.src, globChars) {
		return finishResult{}, unsupported{"nombre de rama con comodines"}
	}
	mode, ok := r.cfg.lookup("branch." + cur + ".reviewmode")
	if !ok || mode == "" {
		mode = "whole"
	}
	if mode != "whole" && mode != "walk" && mode != "step" {
		return finishResult{}, unsupported{"modo " + mode}
	}
	if mode != "step" {
		for _, k := range []string{"reviewstart", "reviewcount", "reviewstep", "reviewreadstep", "reviewstepworkspaces"} {
			if r.key(k) != "" {
				return finishResult{}, unsupported{"claves de step con otro modo"}
			}
		}
	} else if err := rejectNonTip(cur, r.key("reviewstep")); err != nil {
		return finishResult{}, err
	}
	if mode != "walk" {
		for _, k := range []string{"reviewwalkstep", "reviewwalkcount", "reviewwalkkeys", "reviewwalkfromdraft", "reviewwalkbase"} {
			if r.key(k) != "" {
				return finishResult{}, unsupported{"claves de walk con otro modo"}
			}
		}
	}
	if r.key("reviewresume") != "conflict" {
		return finishResult{}, dieMsg("nothing to resume")
	}
	return finishResult{}, unsupported{"resume de un conflicto"}
}

// pendingDelivery recorre las review/* como el shell antes de «nothing to
// resume». Una entrega pending de esta rama la prepara el shell: volvemos
// antes de escribir. No llama a orphanClaim.
func (f *finCtx) pendingDelivery() error {
	if err := f.r.resolveStore(); err != nil {
		return err
	}
	out, code, err := git("for-each-ref", "--format=%(refname:short)", "refs/heads/review/")
	if err != nil || code != 0 {
		return unsupported{"for-each-ref"}
	}
	found := ""
	store := f.r.storeDir()
	// safeCommentsPath exige el prefijo de la raíz. Sin esto, en Windows la
	// ruta C:/… no empieza por «/» y la entrega pendiente vuelve al shell
	// antes de mirar el manifiesto.
	f.cmRoot = store + "/review-comments"
	for _, branch := range nonEmptyLines(string(out)) {
		pfx := "branch." + branch + "."
		session := f.r.cfg.get(pfx + "reviewcommentssession")
		context := f.r.cfg.get(pfx + "reviewcommentscontext")
		owner := f.r.cfg.get(pfx + "reviewcommentsowner")
		if session == "" && context == "" && owner == "" {
			continue
		}
		if owner != store || !validToken(session) || (context != "" && !validToken(context)) {
			return unsupported{"sesión de comentarios ajena o inválida"}
		}
		dir := store + "/review-comments/sessions/" + session
		fields, ferr := f.manifestFields(dir + "/manifest")
		if ferr != nil {
			return ferr
		}
		if fields["session"] != session || fields["context"] != context || fields["owner_gitdir"] != store || fields["custodian"] != branch {
			return unsupported{"la sesión de comentarios no coincide"}
		}
		state, serr := f.manifestField(dir+"/delivery", "state")
		if serr != nil {
			return serr
		}
		br, berr := f.manifestField(dir+"/delivery", "branch")
		if berr != nil {
			return berr
		}
		if state == "pending" && br == f.r.cur {
			if found != "" {
				return dieMsg("more than one comments delivery is pending")
			}
			found = branch
		}
	}
	if found != "" {
		return unsupported{"entrega de comentarios pendiente"}
	}
	return nil
}

// managedResume es load_active_workspace_review resume y, según el tipo, la
// reanudación o el cierre de una salida ya elegida.
func (f *finCtx) managedResume(kind, dir string, extras int) ([]byte, error) {
	defer f.unlock()
	// Antes del mktemp. El shell crea ese directorio y lo borra; si Go lo
	// creara y después volviera, una inyección de mktemp se consumiría dos
	// veces. El step numérico no entra a este cierre.
	mode, ok := f.r.cfg.lookup("branch." + f.r.cur + ".reviewmode")
	if !ok || mode == "" {
		mode = "whole"
	}
	if mode == "step" {
		if err := rejectNonTip(f.r.cur, f.r.key("reviewstep")); err != nil {
			return nil, err
		}
	}
	f.ws = &wsFinish{env: withoutEnv(localRepoEnv...)}
	if err := f.scratchQueue(); err != nil {
		return nil, err
	}
	defer os.RemoveAll(f.ws.queue)
	_, code, err := gitQuietCode("show-ref", "--verify", "--quiet", "refs/review-workspace/base")
	if err != nil {
		return nil, err
	}
	if code == 0 {
		return nil, dieMsg("--with-shared requires an active review with comments")
	}
	if extras > 0 {
		return nil, dieMsg("an active review automatically collects its registered checkouts")
	}
	if f.prefix != "" {
		if err := os.Chdir(f.top); err != nil {
			return nil, unsupported{"no se pudo entrar al toplevel"}
		}
		f.prefix = ""
	}
	cur := f.r.cur
	if !strings.HasPrefix(cur, "review/") {
		return nil, dieMsg("run finish inside a review workspace or active review")
	}
	if err := f.r.resolveStore(); err != nil {
		return nil, err
	}
	f.src = f.r.key("reviewsource")
	f.tip = f.r.key("reviewtip")
	if err := f.loadFinishComments(cur); err != nil {
		return nil, err
	}
	if f.session != "" {
		if err := f.lock(); err != nil {
			return nil, err
		}
	}
	if f.r.key("reviewworkspacefinish") != "" {
		return nil, dieMsg("the review is closed; run git review finish --abort to reopen it")
	}
	if f.r.key("reviewundohead") != "" {
		return nil, dieMsg("a previous finish on " + cur + " has not been resolved; run git review finish --abort (or git review abort) first")
	}
	if f.r.key("reviewreadonly") == "1" {
		return nil, dieMsg("this review is a read-only comparison")
	}
	if f.src == "" {
		return nil, dieMsg("missing review metadata")
	}
	if f.tip == "" {
		return nil, dieMsg("missing review tip")
	}
	if err := f.loadPresent(); err != nil {
		return nil, err
	}
	hist, err := f.historyError(cur)
	if err != nil {
		return nil, err
	}
	if hist != "" {
		return nil, dieMsg(hist)
	}
	if kind == "close-resolved" {
		return f.resumeComplete(absReviewPath(dir))
	}
	pending := f.r.key("reviewworkspacepending")
	if pending == "" {
		return nil, dieMsg("no pending finish workspace")
	}
	return f.resumePending(pending)
}

// scratchQueue es el mktemp del shell (`workspace-edits.XXXXXX`), que se borra
// al salir. La inyección de mktemp corre antes de crearlo.
func (f *finCtx) scratchQueue() error {
	pattern := f.r.gitdir + "/workspace-edits.XXXXXX"
	if err := injectArgs("mktemp", "-d", pattern); err != nil {
		return verbExit{code: 1}
	}
	dir, _, err := scratchTemp(func() (string, error) { return mkdirTemp(f.r.gitdir + "/workspace-edits") })
	if err != nil {
		return verbExit{code: 1}
	}
	f.ws.queue = dir
	return nil
}

// resumePending es resume_active_workspace_finish.
func (f *finCtx) resumePending(pending string) ([]byte, error) {
	phase, err := f.enterFinish(pending)
	if err != nil {
		return nil, err
	}
	if phase == "complete" {
		return f.resumeComplete(pending)
	}
	format, err := f.finishFormat(pending)
	if err != nil {
		return nil, err
	}
	// El formato patch lo repite el shell. Todavía no hay directorio nuevo.
	if format == "patch" {
		return nil, unsupported{"formato patch"}
	}
	return f.resumeReplay(pending)
}

// resumeReplay reserva la salida (allocate_finish_output) y ejecuta workspace
// resume ahí. El directorio padre queda aunque el resume muera antes del .git:
// el shell también lo deja.
func (f *finCtx) resumeReplay(pending string) ([]byte, error) {
	if err := f.ws.loadDestination(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(f.ws.stateRoot, 0o777); err != nil {
		return nil, verbExit{code: 1}
	}
	parent, err := mkdirTemp(f.ws.stateRoot + "/finish")
	if err != nil {
		return nil, verbExit{code: 1}
	}
	f.mutated = true
	output := parent + "/edits"
	here, err := os.Getwd()
	if err != nil {
		return nil, verbExit{code: 1}
	}
	if err := os.Chdir(pending); err != nil {
		return nil, verbExit{code: 1}
	}
	top := ""
	resumeTop = &top
	rerr := workspaceResume([]string{output})
	resumeTop = nil
	if cerr := os.Chdir(here); cerr != nil && rerr == nil {
		return nil, verbExit{code: 1}
	}
	if rerr != nil {
		f.rememberOutput(output)
		return nil, rerr
	}
	f.rememberOutput(top)
	return f.resumeComplete(top)
}

// resumeComplete es complete_active_workspace_review. Las comprobaciones son
// anteriores a pending; el journal ilegible vuelve al shell ahí. A partir de
// pending el error es el del shell.
func (f *finCtx) resumeComplete(staged string) ([]byte, error) {
	hist, err := f.historyError(f.r.cur)
	if err != nil {
		return nil, err
	}
	if hist != "" {
		return nil, dieMsg(hist)
	}
	prepared := "absent"
	if f.ccDir != "" {
		prepared, err = docRevision(f.r.format, f.ccDir+"/shared.md")
		if err != nil {
			return nil, err
		}
	}
	released, releasedRoot := "", ""
	if prepared == "absent" && f.context != "" {
		result, rerr := f.resultDir(f.context)
		if rerr != nil {
			return nil, rerr
		}
		if result != "" {
			sess, serr := f.manifestField(result+"/manifest", "session")
			if serr != nil {
				return nil, serr
			}
			ws, werr := f.manifestField(result+"/delivery", "workspace")
			if werr != nil {
				return nil, werr
			}
			if sess == f.session && ws == "1" {
				released, err = f.manifestField(result+"/manifest", "shared_revision")
				if err != nil {
					return nil, err
				}
				releasedRoot, err = f.manifestField(result+"/delivery", "root")
				if err != nil {
					return nil, err
				}
			}
		}
	}
	expect := prepared
	if released != "" {
		expect = released
	}
	phase, err := f.enterFinish(staged)
	if err != nil {
		return nil, err
	}
	w := f.ws
	shared, _ := w.localGet(staged, "reviewworkspace.finishshared")
	if shared != expect {
		return nil, dieMsg("prepared Shared comments changed since this workspace was created")
	}
	if phase != "complete" {
		return nil, dieMsg("resume the finish workspace before closing the review")
	}
	head, hcode := w.srcQuiet(staged, "rev-parse", "HEAD")
	if hcode != 0 || head != f.tip {
		return nil, dieMsg("finish workspace HEAD changed")
	}
	if msg, herr := f.outputHistory(staged); herr != nil || msg != "" {
		if herr != nil {
			return nil, herr
		}
		return nil, dieMsg(msg)
	}
	reviewed, err := gitW(nil, "rev-parse", "--verify", f.tip+"^{tree}")
	if err != nil {
		return nil, err
	}
	got, gcode := w.srcQuiet(staged, "rev-parse", "--verify", f.tip+"^{tree}")
	if gcode != 0 || got != reviewed {
		return nil, dieMsg("the finish workspace was based on a different reviewed tree")
	}
	top, tcode := w.srcQuiet(staged, "rev-parse", "--show-toplevel")
	if tcode != 0 || top == "" {
		return nil, verbExit{code: 1}
	}
	delivery, ok := w.localGet(staged, "reviewworkspace.finishdelivery")
	if !ok {
		_, gerr := w.srcGit(staged, "config", "--local", "--get", "reviewworkspace.finishdelivery")
		return nil, gerr
	}
	if delivery != "absent" && delivery != "" {
		rev, rerr := docRevision(f.r.format, top+"/.review/comments.md")
		if rerr != nil {
			return nil, rerr
		}
		if rev != delivery {
			return nil, unsupported{"Shared de la salida distinto del blob"}
		}
		w.delivery = delivery
		if _, eerr := f.workspaceSharedEntry(top); eerr != nil {
			return nil, eerr
		}
	}
	ref, rcode, rerr := gitOut("symbolic-ref", "--quiet", "--short", "HEAD")
	if rerr != nil || rcode != 0 || ref != f.r.cur {
		return nil, dieMsg("review branch changed during finish")
	}
	target, _ := w.localGet(staged, "reviewworkspace.finishtarget")
	if target == "source" || target == "update-source" {
		if err := f.journalShape(); err != nil {
			return nil, err
		}
	}
	// De acá en adelante hay escrituras. No se vuelve al shell.
	f.mutated = true
	if released == "" {
		if err := gitConfig("branch."+f.r.cur+".reviewworkspacepending", top); err != nil {
			return nil, err
		}
	}
	completed := top
	if target != "" {
		switch target {
		case "source", "update-source":
			published := ""
			if target == "source" {
				published, _ = w.localGet(staged, "reviewworkspace.publishedcheckout")
			}
			if published == "" || target == "update-source" {
				var perr error
				published, perr = f.resumePublish(staged, target == "update-source")
				if perr != nil {
					return nil, perr
				}
				saved := w.dest
				w.dest = staged
				_, perr = w.outGit("config", "--local", "reviewworkspace.publishedcheckout", published)
				w.dest = saved
				if perr != nil {
					return nil, perr
				}
			}
			completed = published
		default:
			return nil, dieMsg("invalid destination in the finish workspace")
		}
	}
	if released != "" && releasedRoot != completed {
		return nil, dieMsg("the Shared delivery was published in another finish checkout; resume that output")
	}
	if f.context != "" && released == "" {
		state, entry := "unchanged", ""
		if delivery != "absent" && delivery != "" {
			w.delivery = delivery
			var eerr error
			if entry, eerr = f.workspaceSharedEntry(completed); eerr != nil {
				return nil, eerr
			}
			state = "delivered"
		}
		if err := f.writeWorkspaceDelivery(state, branchOf(completed, f.src, target), entry, completed); err != nil {
			return nil, err
		}
		if prepared != "absent" {
			if _, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "update-ref",
				"refs/review-undo/"+strings.TrimPrefix(f.r.cur, "review/")+"/shared", prepared); err != nil {
				return nil, saveFailure{code: 1}
			}
		}
		f.deliver = state
		if f.publish() != nil {
			return nil, saveFailure{code: 1}
		}
		if err := f.releaseWorkspaceShared(completed); err != nil {
			return nil, err
		}
	}
	if err := gitConfig("branch."+f.r.cur+".reviewworkspacefinish", completed); err != nil {
		return nil, err
	}
	if code, err := gitExit("config", "--unset-all", "branch."+f.r.cur+".reviewworkspacepending"); err != nil || (code != 0 && code != 5) {
		return nil, saveFailure{code: 1}
	}
	return []byte(completed + "\n"), nil
}

// branchOf es la rama que el shell lee con symbolic-ref en la salida ya
// publicada: la de origen si el destino era esa rama, si no review-fixes.
func branchOf(completed, src, target string) string {
	if target == "source" || target == "update-source" {
		if completed != "" {
			return src
		}
	}
	return "review-fixes"
}

// enterFinish es review_enter_finish_output más la fase del progreso. Un
// directorio que no está no se toca: el shell hace el cd y vuelve a correr.
func (f *finCtx) enterFinish(path string) (string, error) {
	if path == "" {
		return "", verbExit{code: 1}
	}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return "", unsupported{"salida pendiente ausente"}
	}
	w := f.ws
	if _, err := w.srcGit(path, "rev-parse", "--show-prefix"); err != nil {
		return "", preWrite(err)
	}
	prefix, _ := w.srcQuiet(path, "rev-parse", "--show-prefix")
	if prefix != "" {
		return "", dieMsg("use the root of the finish workspace")
	}
	owner, _ := w.srcQuiet(path, "config", "--local", "--get", "reviewworkspace.finishowner")
	source, _ := w.srcQuiet(path, "config", "--local", "--get", "reviewworkspace.finishsource")
	session, _ := w.srcQuiet(path, "config", "--local", "--get", "reviewworkspace.finishsession")
	tip, tcode := w.srcQuiet(path, "rev-parse", "--verify", "--quiet", "refs/review-workspace/finish-tip")
	if owner != f.r.gitdir || source != f.r.cur || session != f.session || tcode != 0 || tip != f.tip {
		return "", dieMsg("finish workspace belongs to another review")
	}
	gitdir, gcode := w.srcQuiet(path, "rev-parse", "--absolute-git-dir")
	if gcode != 0 || gitdir == "" {
		return "", verbExit{code: 1}
	}
	raw, err := os.ReadFile(gitdir + "/review-workspace-finish/progress")
	if err != nil {
		// El read del shell nombra el archivo con el texto de sh (ash y bash
		// no coinciden). Antes de escribir, ese caso lo resuelve el shell.
		if os.IsNotExist(err) && !f.mutated {
			return "", unsupported{"progreso de la salida ausente"}
		}
		return "", verbExit{code: 1}
	}
	if len(raw) == 0 {
		return "", verbExit{code: 1}
	}
	line := strings.SplitN(strings.TrimRight(string(raw), "\n"), "\n", 2)[0]
	_, rest, ok1 := strings.Cut(line, " ")
	_, phase, ok2 := strings.Cut(rest, " ")
	if !ok1 || !ok2 {
		phase = ""
	}
	return phase, nil
}

func (f *finCtx) finishFormat(path string) (string, error) {
	gitdir, code := f.ws.srcQuiet(path, "rev-parse", "--absolute-git-dir")
	if code != 0 || gitdir == "" {
		return "", verbExit{code: 1}
	}
	raw, err := os.ReadFile(gitdir + "/review-workspace-finish/format")
	if err != nil {
		if os.IsNotExist(err) {
			return "patch", nil
		}
		return "", verbExit{code: 1}
	}
	return strings.TrimRight(string(raw), "\n"), nil
}

func (f *finCtx) outputHistory(path string) (string, error) {
	here, err := os.Getwd()
	if err != nil {
		return "", verbExit{code: 1}
	}
	if err := os.Chdir(path); err != nil {
		return "", verbExit{code: 1}
	}
	msg, herr := workspaceHistoryMessage()
	if cerr := os.Chdir(here); cerr != nil && herr == nil {
		return "", verbExit{code: 1}
	}
	return msg, herr
}

// journalShape acepta vacío o «<antes|absent> <ruta>». Otra forma vuelve al
// shell antes de escribir pending.
func (f *finCtx) journalShape() error {
	record := f.r.key("reviewworkspacesourceundo")
	if record == "" {
		return nil
	}
	before, path, ok := strings.Cut(record, " ")
	if !ok || before == "" || path == "" || strings.Contains(path, "\n") {
		return unsupported{"journal de origen ilegible"}
	}
	if before != "absent" && !validToken(before) {
		return unsupported{"journal de origen inválido"}
	}
	return nil
}

// resumePublish reutiliza el checkout del journal o publica uno nuevo.
func (f *finCtx) resumePublish(staged string, update bool) (string, error) {
	w := f.ws
	record := f.r.key("reviewworkspacesourceundo")
	if record == "" {
		saved := w.target
		if update {
			w.target = "update-source"
		} else {
			w.target = "source"
		}
		path, err := f.publishSource(staged)
		w.target = saved
		return path, err
	}
	before, path, ok := strings.Cut(record, " ")
	if !ok || before == "" || path == "" {
		return "", unsupported{"journal de origen ilegible"}
	}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return "", verbExit{code: 1}
	}
	common, ccode := w.srcQuiet(path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	top, tcode := w.srcQuiet(path, "rev-parse", "--show-toplevel")
	// sameDir: el shell guarda la ruta de git y la vuelve a leer con git. En
	// Windows las dos cadenas pueden no ser idénticas y ser el mismo directorio.
	if ccode != 0 || tcode != 0 || !sameDir(common, f.common) || !sameDir(top, path) {
		return "", dieMsg("the source checkout no longer belongs to this finish")
	}
	expected, err := w.srcGit(staged, "write-tree")
	if err != nil {
		return "", err
	}
	if err := f.claimSource(path, before, "refs/heads/"+f.src, expected); err != nil {
		return "", err
	}
	return path, nil
}

func (w *wsFinish) localGet(dir, key string) (string, bool) {
	v, code := w.srcQuiet(dir, "config", "--local", "--get", key)
	return v, code == 0
}

// absReviewPath es review_absolute_path: una ruta relativa cuelga de $PWD.
func absReviewPath(p string) string {
	if p == "" {
		return ""
	}
	slash := filepath.ToSlash(p)
	if strings.HasPrefix(slash, "/") || (len(slash) >= 2 && slash[1] == ':') {
		return strings.TrimRight(slash, "/")
	}
	cwd := os.Getenv("PWD")
	if wd, err := os.Getwd(); err == nil && (cwd == "" || !sameDir(cwd, wd)) {
		cwd = wd
	}
	if cwd == "" {
		cwd = "."
	}
	return strings.TrimRight(filepath.ToSlash(cwd)+"/"+slash, "/")
}
