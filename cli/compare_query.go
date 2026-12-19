package main

// compare_query.go: las consultas de `git review compare` que no abren una
// review. --sources lista ramas. --prepare pincha el rango y publica las
// ofertas; un selector fetch: trae la rama a una ref privada, sin mover el
// seguimiento ni FETCH_HEAD. --release borra el pending.
//
// El token y la fecha del commit de preparación no son reproducibles. La
// paridad los normaliza. Después de update-ref no se vuelve al shell: el
// error de git sale con el código que dejaría el verbo.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
)

func compareQuery(args cmpArgs) (compareResult, error) {
	switch args.query {
	case "sources":
		if args.porcelain != "1" || args.haveA != 0 || args.haveB != 0 {
			return cmpDie("--sources requires --porcelain and no revisions")
		}
		return compareSources()
	case "prepare":
		if args.porcelain != "1" || args.haveA != 1 || args.haveB != 1 {
			return cmpDie("--prepare requires --porcelain and two revisions")
		}
		return comparePrepare(args)
	case "release":
		if args.porcelain != "" || args.haveA != 1 || args.haveB != 0 {
			return cmpDie("--release requires a prepared comparison token")
		}
		return compareRelease(args.a)
	default:
		return compareResult{}, unsupported{"consulta"}
	}
}

// compareSources es compare_sources. El orden es el de for-each-ref. Una ref
// con symref (NF distinto de 1) no se lista. El remoto configurado más largo
// que prefija la ruta gana; si ninguno calza, cuenta el primer componente y
// sólo se imprime la fila cached.
func compareSources() (compareResult, error) {
	remoteOut, remoteErr, code, err := gitErr("remote")
	if err != nil {
		return compareResult{}, unsupported{"git remote"}
	}
	if code != 0 {
		return compareResult{stderr: remoteErr, code: code}, nil
	}
	refOut, refErr, code, err := gitErr("for-each-ref", "--format=%(refname) %(symref)", "refs/heads/", "refs/remotes/")
	if err != nil {
		return compareResult{}, unsupported{"for-each-ref"}
	}
	var p porcelain
	p.row("compare-sources", "1")
	if code != 0 {
		return compareResult{stdout: p.Bytes(), stderr: refErr, code: code}, nil
	}
	remotes := splitLines(string(remoteOut))
	for _, line := range splitLines(string(refOut)) {
		fields := strings.Fields(line)
		if len(fields) != 1 {
			continue
		}
		ref := fields[0]
		switch {
		case strings.HasPrefix(ref, "refs/heads/"):
			name := strings.TrimPrefix(ref, "refs/heads/")
			if reviewNamespace(name) {
				continue
			}
			p.row("compare-source", name, "local", "-", ref)
		case strings.HasPrefix(ref, "refs/remotes/"):
			path := strings.TrimPrefix(ref, "refs/remotes/")
			remote := ""
			for _, candidate := range remotes {
				if len(candidate) > len(remote) && strings.HasPrefix(path, candidate+"/") {
					remote = candidate
				}
			}
			configured := remote != ""
			if !configured {
				slash := strings.IndexByte(path, '/')
				if slash < 0 {
					continue
				}
				remote = path[:slash]
			}
			name := path[len(remote)+1:]
			if name == "HEAD" || reviewNamespace(name) {
				continue
			}
			if configured {
				p.row("compare-source", name, "remote", remote, "fetch:"+remote+":"+name)
			}
			p.row("compare-source", name, "cached", remote, ref)
		}
	}
	return compareResult{stdout: p.Bytes()}, nil
}

func reviewNamespace(name string) bool {
	return strings.HasPrefix(name, "review/") ||
		strings.HasPrefix(name, "review-fixes/") ||
		strings.HasPrefix(name, "review-saved/")
}

func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// comparePrepare es compare_prepare sin fetch. Los commits se resuelven antes
// del mktemp; el mismo commit muere después, cuando el nonce ya se borró. Las
// ofertas se calculan antes de update-ref: si Go no puede emitirlas, el shell
// todavía no tiene una ref que deshacer.
func comparePrepare(args cmpArgs) (compareResult, error) {
	if strings.ContainsAny(args.a+args.b, "\n\r\t") {
		return cmpDie("comparison revisions cannot contain tabs or newlines")
	}
	if strings.HasPrefix(args.a, "fetch:") || strings.HasPrefix(args.b, "fetch:") {
		return comparePrepareFetch(args)
	}
	// El shell exporta GIT_NO_LAZY_FETCH antes de resolver los literales.
	os.Setenv("GIT_NO_LAZY_FETCH", "1")
	aCommit, err := commitOID(args.a)
	if err != nil {
		return compareResult{}, err
	}
	if aCommit == "" {
		return cmpDie("unknown commit: " + args.a)
	}
	bCommit, err := commitOID(args.b)
	if err != nil {
		return compareResult{}, err
	}
	if bCommit == "" {
		return cmpDie("unknown commit: " + args.b)
	}
	format, code, err := gitOut("rev-parse", "--show-object-format")
	if err != nil || code != 0 || format == "" {
		return compareResult{}, unsupported{"object format"}
	}
	// Con shallow, grafts o reemplazos el id de ancestros no es el del repo
	// vacío. El shell lo calcula; volver antes del pack.
	if _, err := ancestryID(format); err != nil {
		return compareResult{}, err
	}
	offers, err := comparePrepareOffers(format, args.a, args.b, aCommit, bCommit)
	if err != nil {
		return compareResult{}, err
	}
	gitdir, err := compareWalkGitdir()
	if err != nil {
		return compareResult{}, err
	}
	token, err := compareNonce(gitdir, format)
	if err != nil {
		return compareResult{}, err
	}
	if aCommit == bCommit {
		return cmpDie(args.a + " and " + args.b + " are the same commit; nothing to compare")
	}
	if !hexObject(token, 40) && !hexObject(token, 64) {
		return cmpDie("invalid prepared comparison")
	}
	pack, err := comparePack(format, args.a, args.b, aCommit, bCommit)
	if err != nil {
		// commit-tree ya escribió el objeto, o git ya dijo el error. No se
		// vuelve al shell: el verbo también habría dejado ese objeto.
		return compareResult{wrote: true}, err
	}
	ref := "refs/worktree/review-compare/pending/" + token
	upOut, errOut, code, err := gitErr("update-ref", ref, pack)
	if err != nil {
		return compareResult{wrote: true}, err
	}
	if code != 0 {
		// La ref no quedó. El fatal es el de git y el código, el suyo.
		return compareResult{stdout: upOut, stderr: errOut, code: code}, nil
	}
	var p porcelain
	p.Write(upOut)
	p.Write(offers)
	p.row("comparison-prepared", token)
	return compareResult{stdout: p.Bytes(), stderr: errOut}, nil
}

// comparePrepareOffers es emit_compare_offers: el borrador de la comparación
// o, si no existe, el de la rama de b, y las filas de emit_range_reading_offers.
func comparePrepareOffers(format, a, b, aCommit, bCommit string) ([]byte, error) {
	abs, code, err := gitOut("rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 || abs == "" {
		return nil, unsupported{"gitdir"}
	}
	store, err := persistenceGitdir(abs)
	if err != nil {
		return nil, err
	}
	plan := &draftPlan{format: format, gitdir: store, aSel: a, bSel: b, acommit: aCommit, bcommit: bCommit}
	if err := plan.compareUseDraft(); err != nil {
		return nil, err
	}
	own, err := draftFile(store+"/review-walkthrough", plan.compareID())
	if err != nil {
		return nil, err
	}
	reads := own
	if plan.seed != "" {
		reads = plan.seed
	}
	var out porcelain
	if err := rangeOffers(&out, offerRange{tip: bCommit, lower: aCommit, reads: reads, own: own, compare: true}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// compareWalkGitdir es walk_gitdir_init: el gitdir relativo, o el origen que
// nombra el marcador de un checkout aislado.
func compareWalkGitdir() (string, error) {
	rel, code, err := gitOut("rev-parse", "--git-dir")
	if err != nil || code != 0 || rel == "" {
		return "", unsupported{"gitdir"}
	}
	abs, code, err := gitOut("rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 || abs == "" {
		return "", unsupported{"gitdir"}
	}
	store, err := persistenceGitdir(abs)
	if err != nil {
		return "", err
	}
	if store == abs {
		return rel, nil
	}
	return store, nil
}

// preparedCompareCommits es compare_resolve con --prepared. No escribe: un
// token ajeno, vencido o inexistente muere antes de crear la rama. El tercer
// valor es el oid del pack pendiente, que la apertura deja como session-key.
func preparedCompareCommits(args cmpArgs) (string, string, string, error) {
	if strings.ContainsAny(args.a+args.b, "\n\r\t") {
		return "", "", "", stopMsg("comparison revisions cannot contain tabs or newlines")
	}
	format, code, err := gitOut("rev-parse", "--show-object-format")
	if err != nil || code != 0 || (format != "sha1" && format != "sha256") {
		return "", "", "", unsupported{"object format"}
	}
	plan := &draftPlan{format: format}
	plan.a.comparePrepared = args.prepared
	if err := plan.compareResolve(args.a, args.b); err != nil {
		return "", "", "", err
	}
	return plan.acommit, plan.bcommit, plan.comparePack, nil
}

// compareRelease es compare_release. Un token que no es 40 o 64 hex en
// minúscula muere antes de git. Si la ref no existe, el error es el de
// update-ref y no se vuelve a ejecutar el verbo.
func compareRelease(token string) (compareResult, error) {
	if !hexObject(token, 40) && !hexObject(token, 64) {
		return cmpDie("invalid prepared comparison")
	}
	ref := "refs/worktree/review-compare/pending/" + token
	out, errOut, code, err := gitErr("update-ref", "-d", ref)
	if err != nil {
		return compareResult{}, unsupported{"update-ref"}
	}
	if code != 0 {
		// No se borró nada: igual no se reintenta. El shell ya habría
		// mostrado este fatal y salido con el código de git.
		return compareResult{stdout: out, stderr: errOut, code: code}, nil
	}
	return compareResult{stdout: out, stderr: errOut}, nil
}

// prepSide es un extremo de --prepare: un commit ya resuelto, o un fetch:
// cuyo origen todavía hay que traer a la ref privada.
type prepSide struct {
	commit, remote, src string
	res                 compareResult
	err                 error
	done                bool
}

// refCache recuerda el ls-remote del último remoto, como _compare_listed_remote.
type refCache struct {
	remote string
	refs   map[string]string
}

// comparePrepareFetch es compare_prepare cuando algún selector es fetch:.
// El ls-remote y el rechazo del remoto ocurren antes del mktemp. A partir del
// nonce hay refs: un fallo se limpia y sale con el error del shell, sin
// volver a ejecutar el verbo.
func comparePrepareFetch(args cmpArgs) (compareResult, error) {
	if !fetchWritesHeadSomewhere() {
		return compareResult{}, unsupported{"git sin --no-write-fetch-head"}
	}
	os.Setenv("GIT_NO_LAZY_FETCH", "1")
	var cache refCache
	a := resolvePrepareSide(args.a, &cache)
	if a.done {
		return a.res, a.err
	}
	b := resolvePrepareSide(args.b, &cache)
	if b.done {
		return b.res, b.err
	}
	format, code, err := gitOut("rev-parse", "--show-object-format")
	if err != nil || code != 0 || format == "" {
		return compareResult{}, unsupported{"object format"}
	}
	// Con shallow, grafts o reemplazos el id de ancestros no es el del repo
	// vacío. El shell lo calcula; volver antes del nonce.
	if _, err := ancestryID(format); err != nil {
		return compareResult{}, err
	}
	gitdir, err := compareWalkGitdir()
	if err != nil {
		return compareResult{}, err
	}
	token, err := compareNonce(gitdir, format)
	if err != nil {
		return compareResult{}, err
	}
	if !hexObject(token, 40) && !hexObject(token, 64) {
		return cmpDie("invalid prepared comparison")
	}
	pending := "refs/worktree/review-compare/pending/" + token
	ready := false
	closed := false
	cleanup := func() {
		if closed {
			return
		}
		closed = true
		compareFetchCleanup(pending, a.remote != "", b.remote != "", ready)
	}
	defer cleanup()
	// fail imprime el diagnóstico antes de borrar las refs: el trap del shell
	// corre después del die, y update-ref -d de una ref que no está escribe
	// en stderr.
	fail := func(res compareResult, ferr error) (compareResult, error) {
		if ferr == nil && len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
			res.stderr = nil
		}
		cleanup()
		return res, ferr
	}
	if a.remote != "" || b.remote != "" {
		lease, lerr := compareLease("Prepare comparison")
		if lerr != nil {
			cleanup()
			return compareResult{wrote: true}, lerr
		}
		_, errOut, lcode, lerr := gitErr("update-ref", pending+"-lease", lease)
		if lerr != nil {
			cleanup()
			return compareResult{wrote: true}, lerr
		}
		if lcode != 0 {
			return fail(compareResult{stderr: errOut, code: lcode}, nil)
		}
	}
	if a.remote != "" && a.remote == b.remote && a.src == b.src {
		return fail(cmpDie(args.a + " and " + args.b + " select the same remote branch; nothing to compare"))
	}
	fetchInto := func(remote string, specs ...string) (compareResult, error, bool) {
		res, ferr := fetchIsolated(remote, specs...)
		if ferr != nil || res.code != 0 {
			res, ferr = fail(res, ferr)
			return res, ferr, true
		}
		return compareResult{}, nil, false
	}
	if a.remote != "" && a.remote == b.remote {
		if res, ferr, stop := fetchInto(a.remote, a.src+":"+pending+"-base", b.src+":"+pending+"-target"); stop {
			return res, ferr
		}
	} else {
		if a.remote != "" {
			if res, ferr, stop := fetchInto(a.remote, a.src+":"+pending+"-base"); stop {
				return res, ferr
			}
		}
		if b.remote != "" {
			if res, ferr, stop := fetchInto(b.remote, b.src+":"+pending+"-target"); stop {
				return res, ferr
			}
		}
	}
	if a.remote != "" {
		oid, oerr := commitOID(pending + "-base")
		if oerr != nil {
			cleanup()
			return compareResult{wrote: true}, oerr
		}
		if oid == "" {
			return fail(cmpDie("unknown commit: " + pending + "-base"))
		}
		a.commit = oid
	}
	if b.remote != "" {
		oid, oerr := commitOID(pending + "-target")
		if oerr != nil {
			cleanup()
			return compareResult{wrote: true}, oerr
		}
		if oid == "" {
			return fail(cmpDie("unknown commit: " + pending + "-target"))
		}
		b.commit = oid
	}
	if a.commit == b.commit {
		return fail(cmpDie(args.a + " and " + args.b + " are the same commit; nothing to compare"))
	}
	offers, oerr := comparePrepareOffers(format, args.a, args.b, a.commit, b.commit)
	if oerr != nil {
		cleanup()
		return compareResult{wrote: true}, oerr
	}
	pack, perr := comparePack(format, args.a, args.b, a.commit, b.commit)
	if perr != nil {
		cleanup()
		return compareResult{wrote: true}, perr
	}
	upOut, errOut, pcode, perr := gitErr("update-ref", pending, pack)
	if perr != nil {
		cleanup()
		return compareResult{wrote: true}, perr
	}
	if pcode != 0 {
		return fail(compareResult{stdout: upOut, stderr: errOut, code: pcode}, nil)
	}
	var p porcelain
	p.Write(upOut)
	p.Write(offers)
	p.row("comparison-prepared", token)
	ready = true
	cleanup()
	return compareResult{stdout: p.Bytes(), stderr: errOut}, nil
}

// resolvePrepareSide resuelve un literal o valida un fetch: contra el
// ls-remote. El fetch de los objetos ocurre después, con el token ya armado.
func resolvePrepareSide(sel string, cache *refCache) prepSide {
	if !strings.HasPrefix(sel, "fetch:") {
		oid, err := commitOID(sel)
		if err != nil {
			return prepSide{err: err, done: true}
		}
		if oid == "" {
			return prepSide{res: mustDie("unknown commit: " + sel), done: true}
		}
		return prepSide{commit: oid}
	}
	rest := strings.TrimPrefix(sel, "fetch:")
	remote, branch, found := strings.Cut(rest, ":")
	if !found || branch == "" || remote == "" {
		return prepSide{res: mustDie("unknown remote branch: " + sel), done: true}
	}
	_, code, err := git("check-ref-format", "refs/heads/"+branch)
	if err != nil {
		return prepSide{err: unsupported{"check-ref-format"}, done: true}
	}
	if code != 0 {
		return prepSide{res: mustDie("unknown remote branch: " + sel), done: true}
	}
	names, code, err := git("remote")
	if err != nil || code != 0 {
		return prepSide{err: unsupported{"git remote"}, done: true}
	}
	known := false
	for _, name := range splitLines(string(names)) {
		if name == remote {
			known = true
			break
		}
	}
	if !known {
		return prepSide{res: mustDie("unknown remote branch: " + sel), done: true}
	}
	if cache.remote != remote {
		advertised, lsErr, lerr := lsRemoteMap(remote)
		if lerr != nil {
			var u unsupported
			if errors.As(lerr, &u) && u.why == "ls-remote" {
				msg := append(append([]byte{}, lsErr...), []byte("error: could not list refs on "+remote+"\n")...)
				return prepSide{res: compareResult{stderr: msg, code: 1}, done: true}
			}
			return prepSide{err: lerr, done: true}
		}
		cache.remote, cache.refs = remote, advertised
	}
	specs, failed, serr := fetchSpecs(remote)
	if serr != nil {
		return prepSide{err: serr, done: true}
	}
	if failed {
		return prepSide{res: compareResult{code: 1}, done: true}
	}
	src, status := fetchSource(specs, cache.refs, "refs/remotes/"+remote+"/"+branch, "refs/heads/"+branch)
	switch status {
	case 0:
		return prepSide{remote: remote, src: src}
	case 2, 3:
		return prepSide{res: mustDie("could not resolve remote ref: " + sel), done: true}
	case 4:
		return prepSide{res: mustDie("ambiguous fetch refspecs for " + remote + "/" + branch), done: true}
	default:
		return prepSide{res: compareResult{code: 1}, done: true}
	}
}

func mustDie(msg string) compareResult {
	res, _ := cmpDie(msg)
	return res
}

// compareLease es compare_lease_commit sin padres: el árbol vacío y el
// mensaje, con la identidad y las fechas que el shell vacía.
func compareLease(message string) (string, error) {
	tree, err := gitIn("", "mktree")
	if err != nil {
		return "", err
	}
	return gitW([]string{"GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE="},
		"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost", "-c", "commit.gpgSign=false",
		"commit-tree", tree, "-m", message)
}

// fetchIsolated es review_fetch_isolated: un fetch con refmap vacío, sin
// tags y sin escribir FETCH_HEAD. El destino es la ref privada del pending.
func fetchIsolated(remote string, refspecs ...string) (compareResult, error) {
	args := []string{"fetch", "-q", "--no-prune", "--no-prune-tags", "--refmap=", "--no-tags", "--no-write-fetch-head", "--", remote}
	args = append(args, refspecs...)
	cmd := gitCmd(args...)
	var errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.Discard, &errb
	err := cmd.Run()
	if err == nil {
		return compareResult{}, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return compareResult{stderr: errb.Bytes(), code: exit.ExitCode()}, nil
	}
	return compareResult{}, err
}

// compareFetchCleanup es compare_prepare_cleanup. update-ref -d de una ref
// ausente escribe en stderr; el shell no lo esconde.
func compareFetchCleanup(pending string, base, target, ready bool) {
	del := func(ref string) {
		cmd := gitCmd("update-ref", "-d", ref)
		cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
		_ = cmd.Run()
	}
	if base {
		del(pending + "-base")
	}
	if target {
		del(pending + "-target")
	}
	if !ready {
		del(pending)
	}
	if base || target {
		del(pending + "-lease")
	}
}
