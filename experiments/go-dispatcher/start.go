package main

// start.go: `git review start --offline` y `start --prepare --offline` para
// una rama local, en whole, walk o --step, sin base explícita en la apertura.
//
// --prepare arma las ofertas y el commit del rango en memoria y sólo escribe
// la ref pending cuando no hay dudas. La apertura crea la rama, el índice y
// una sesión de comentarios nueva (sin documento previo). El id de esa sesión
// y el token de --prepare salen de un archivo temporal: no son reproducibles
// y la paridad los normaliza. Cualquier otra forma (red, --delta, --from,
// borrador, pliegue de la base, comentarios ya existentes) vuelve al shell
// antes de escribir.

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

type startArgs struct {
	prepare, noWalk, step bool
	base                  string
	baseSet               bool
	branch                string
}

type startPlan struct {
	args                                                        startArgs
	gitdir, format, top, src, baseName, remote                  string
	tip, baseOID, lower, prev, ret, returnOID, marker, deltaRef string
	advice                                                      bool
	icase                                                       bool
	paths                                                       []string
	content                                                     string
	order, guided                                               []string
	key, annotated                                              map[string]bool
	commits                                                     []string
	stderr                                                      []byte
}

type startResult struct {
	stderr, lead, stdout []byte
	statSHA              string
	wrote                bool
}

func isStart(verb string, rest []string) bool {
	if verb != "start" {
		return false
	}
	_, ok := parseStart(rest)
	return ok
}

// parseStart acepta sólo el offline común. Un argumento con llaves, comodines
// o comillas no entra: lo ejecuta shellCmd, que no deja que MSYS lo expanda.
// `{` no es un comodín de git, pero MSYS sí lo expande (`@{0}` llega como `@0`).
func parseStart(rest []string) (startArgs, bool) {
	var a startArgs
	offline := false
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if arg == "--" {
			for _, pos := range rest[i+1:] {
				if strings.ContainsAny(pos, globChars+`{"'`) || a.branch != "" {
					return a, false
				}
				a.branch = pos
			}
			break
		}
		if strings.ContainsAny(arg, globChars+`{"'`) {
			return a, false
		}
		if strings.HasPrefix(arg, "-") {
			switch arg {
			case "--offline":
				offline = true
			case "--prepare":
				a.prepare = true
			case "--no-walk":
				a.noWalk = true
			case "--step":
				a.step = true
			case "--base":
				if a.baseSet || i+1 >= len(rest) {
					return a, false
				}
				i++
				a.base = rest[i]
				a.baseSet = true
				if a.base == "" || strings.ContainsAny(a.base, globChars+`{"'`) {
					return a, false
				}
			default:
				return a, false
			}
			continue
		}
		if a.branch != "" {
			return a, false
		}
		a.branch = arg
	}
	if !offline || a.branch == "" || (a.prepare && (a.noWalk || a.step)) || (!a.prepare && a.baseSet) || (a.noWalk && a.step) {
		return a, false
	}
	return a, true
}

func startVerb(rest []string) (startResult, error) {
	os.Setenv("GIT_NO_LAZY_FETCH", "1")
	plan, err := planStart(rest)
	if err != nil {
		return startResult{}, err
	}
	if plan.args.prepare {
		return plan.writePrepare()
	}
	return plan.writeOpen()
}

func planStart(rest []string) (*startPlan, error) {
	args, ok := parseStart(rest)
	if !ok {
		return nil, unsupported{"argumentos"}
	}
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
		"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE",
		"GIT_REVIEW_MANAGED_CHECKOUT", "GIT_REVIEW_LAUNCH_SOURCE", "GIT_REVIEW_LAUNCH_BASE"} {
		if _, set := os.LookupEnv(v); set {
			return nil, unsupported{"variable " + v}
		}
	}
	if mode, set := os.LookupEnv("GIT_REVIEW_CHECKOUT"); set && mode != "" && mode != "current" {
		return nil, unsupported{"checkout " + mode}
	}
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format", "--show-toplevel",
		"--git-path", "info/grafts", "--git-path", "shallow", "HEAD", "--symbolic-full-name", "HEAD")
	if err != nil || code != 0 {
		return nil, unsupported{"rev-parse"}
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 7 {
		return nil, unsupported{"rev-parse inesperado"}
	}
	if _, err := os.Lstat(lines[0] + "/review-checkout-origin"); err == nil {
		return nil, unsupported{"checkout aislado"}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, unsupported{"cwd"}
	}
	abs := func(p string) string {
		if strings.HasPrefix(p, "/") || (len(p) >= 3 && p[1] == ':') {
			return p
		}
		return cwd + "/" + p
	}
	for _, p := range []string{abs(lines[3]), abs(lines[4])} {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return nil, unsupported{"shallow o grafts"}
		}
	}
	cur, ok := strings.CutPrefix(lines[6], "refs/heads/")
	if !ok || cur == "" {
		return nil, unsupported{"HEAD detached"}
	}
	cfg, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return nil, err
	}
	if v := extra["reviewworkflow.checkout"]; v != "" && v != "current" && v != "\x00novalue" {
		return nil, unsupported{"reviewworkflow.checkout"}
	}
	if v, ok := extra["core.usereplacerefs"]; ok && !boolValue(v) {
		return nil, unsupported{"core.useReplaceRefs=false"}
	}
	src := args.branch
	if strings.HasPrefix(src, "review/") || strings.HasPrefix(src, "review-saved/") || strings.HasPrefix(src, "review-fixes/") {
		return nil, unsupported{"rama de review"}
	}
	if strings.ContainsAny(src, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}
	if _, code, err = git("check-ref-format", "refs/heads/"+src); err != nil || code != 0 {
		return nil, unsupported{"rama inválida"}
	}
	baseName := args.base
	if !args.baseSet {
		baseName = extra["reviewworkflow.base"]
	}
	if baseName == "" {
		return nil, unsupported{"sin base"}
	}
	remote := extra["reviewworkflow.remote"]
	if remote == "" {
		remote = "origin"
	}
	tip, code, err := gitOut("rev-parse", "--verify", "--quiet", "refs/heads/"+src+"^{commit}")
	if err != nil || code != 0 || tip == "" {
		return nil, unsupported{"punta ausente"}
	}
	baseOID, code, err := gitOut("rev-parse", "--verify", "--quiet", "refs/heads/"+baseName+"^{commit}")
	if err != nil || code != 0 || baseOID == "" {
		baseOID, code, err = gitOut("rev-parse", "--verify", "--quiet", baseName+"^{commit}")
		if err != nil || code != 0 || baseOID == "" {
			return nil, unsupported{"base ausente"}
		}
	}
	refs, code, err := git("for-each-ref", "--format=%(refname)", "refs/heads/review/"+src, "refs/heads/review-saved/"+src, "refs/replace/")
	if err != nil || code != 0 {
		return nil, unsupported{"for-each-ref"}
	}
	for _, ref := range nonEmptyLines(string(refs)) {
		switch ref {
		case "refs/heads/review/" + src:
			return nil, unsupported{"la review ya existe"}
		case "refs/heads/review-saved/" + src:
			return nil, unsupported{"hay una review guardada"}
		default:
			if strings.HasPrefix(ref, "refs/replace/") {
				return nil, unsupported{"refs de reemplazo"}
			}
		}
	}
	marker := "reviewworkflowlocal." + src + ".reviewed"
	prev := extra[marker]
	lower, code, err := gitOut("merge-base", baseOID, tip)
	if err != nil || code != 0 || lower == "" {
		return nil, unsupported{"merge-base"}
	}
	if lower == tip {
		return nil, unsupported{"nada para revisar"}
	}
	if err := foldWould(lower, baseOID, tip); err != nil {
		return nil, err
	}
	plan := &startPlan{
		args: args, gitdir: lines[0], format: lines[1], top: lines[2], src: src, baseName: baseName,
		remote: remote, tip: tip, baseOID: baseOID, lower: lower, prev: prev, ret: cur, returnOID: lines[5], marker: marker,
		deltaRef: "refs/review-delta/" + blobID(lines[1], []byte(marker)),
		advice:   adviceOn(extra), icase: gitBool(extra, "core.ignorecase"),
	}
	if !args.prepare {
		dirty, err := worktreeDirty()
		if err != nil {
			return nil, err
		}
		if dirty {
			return nil, unsupported{"árbol sucio"}
		}
		guard := &saveCtx{top: plan.top, checkoutTree: tip, icase: plan.icase}
		if err := softenIgnored(guard.guardCheckout()); err != nil {
			return nil, err
		}
	}
	if path, err := draftFile(plan.gitdir+"/review-walkthrough", src); err != nil || isRegular(path) {
		return nil, unsupported{"borrador del revisor"}
	}
	if _, code, err = git("cat-file", "-e", tip+":.review/comments.md"); err != nil {
		return nil, err
	}
	if code == 0 {
		return nil, unsupported{"comments.md en la punta"}
	}
	if ents, err := os.ReadDir(plan.gitdir + "/review-comments/contexts"); err == nil && len(ents) > 0 {
		return nil, unsupported{"contextos de comentarios"}
	}
	if note, err := plan.previousNote(); err != nil {
		return nil, err
	} else if note != "" {
		plan.stderr = append(plan.stderr, note...)
	}
	_ = cfg
	if err := plan.loadWalk(); err != nil {
		return nil, err
	}
	return plan, nil
}

// foldWould es el predicado de resolve_lower_bound. Si la base ya está
// mezclada en la PR, el shell crea un commit; eso queda para el shell.
func foldWould(start, base, tip string) error {
	mb, code, err := gitOut("merge-base", base, tip)
	if err != nil || (code != 0 && code != 1) {
		return unsupported{"merge-base del pliegue"}
	}
	if mb == "" || mb == tip {
		return nil
	}
	_, code, err = git("merge-base", "--is-ancestor", mb, start)
	if err != nil {
		return unsupported{"ancestro del pliegue"}
	}
	if code != 0 {
		return unsupported{"habría que plegar la base"}
	}
	return nil
}

func (p *startPlan) previousNote() (string, error) {
	if p.prev == "" || p.prev == p.tip {
		return "", nil
	}
	_, code, err := git("merge-base", "--is-ancestor", p.prev, p.tip)
	if err != nil {
		return "", unsupported{"ancestro del delta"}
	}
	if code != 0 {
		return "", nil
	}
	n, _, err := gitOut("rev-list", "--count", p.prev+".."+p.tip)
	if err != nil || n == "" {
		return "", unsupported{"conteo del delta"}
	}
	short, _, err := gitOut("rev-parse", "--short", p.prev)
	if err != nil || short == "" {
		return "", unsupported{"abreviatura del delta"}
	}
	suffix := ""
	if p.advice {
		suffix = " (use --delta to review only those)"
	}
	return fmt.Sprintf("note: previously reviewed at %s; %s new commit(s) since%s\n", short, n, suffix), nil
}

func (p *startPlan) loadWalk() error {
	out, code, err := git("show", p.tip+":.review/walkthrough.md")
	if err != nil {
		return err
	}
	if code == 0 {
		if strings.Contains(string(out), "\x00") {
			return unsupported{"walkthrough con NUL"}
		}
		p.content = normalize(out)
	}
	paths, ok := rangePaths(p.lower, p.tip)
	if !ok {
		return unsupported{"rango ilegible"}
	}
	for _, path := range paths {
		if needsQuote(path) || strings.HasPrefix(path, `"`) {
			return unsupported{"ruta citada en el rango"}
		}
	}
	p.paths = paths
	if p.content != "" {
		p.key, p.annotated = entryFlags(p.content)
		p.guided, err = walkSequence(p.content, paths)
		if err != nil {
			return err
		}
		if len(p.guided) > 0 && !p.args.step && !p.args.noWalk {
			p.order, err = walkReadingOrder(p.content, paths)
			if err != nil {
				return err
			}
		}
	}
	if p.args.step {
		listed, code, err := git("rev-list", "--reverse", "--first-parent", "--no-merges", p.lower+".."+p.tip)
		if err != nil || code != 0 {
			return unsupported{"rev-list"}
		}
		p.commits = nonEmptyLines(string(listed))
		if len(p.commits) == 0 {
			return unsupported{"sin commits en el rango"}
		}
	}
	return nil
}

func adviceOn(extra map[string]string) bool {
	// advice_enabled: el entorno gana, con esas grafías exactas, y si no está
	// sólo un falso explícito de la config apaga la nota.
	switch os.Getenv("GIT_REVIEW_ADVICE") {
	case "0", "false", "no":
		return false
	case "1", "true", "yes":
		return true
	}
	if v, ok := extra["reviewworkflow.advice"]; ok && v != "\x00novalue" {
		switch strings.ToLower(v) {
		case "false", "no", "off", "0":
			return false
		}
	}
	return true
}

func worktreeDirty() (bool, error) {
	for _, args := range [][]string{{"diff", "--quiet"}, {"diff", "--cached", "--quiet"}} {
		_, code, err := git(args...)
		if err != nil || (code != 0 && code != 1) {
			return false, unsupported{"diff"}
		}
		if code == 1 {
			return true, nil
		}
	}
	out, code, err := git("--no-literal-pathspecs", "ls-files", "--others", "--exclude-standard", "--full-name", "--", ":/")
	if err != nil || code != 0 {
		return false, unsupported{"untracked"}
	}
	return len(nonEmptyLines(string(out))) > 0, nil
}

func (p *startPlan) writePrepare() (startResult, error) {
	// from va vacío: --from no entra a Go. La identidad del borrador coincide.
	identity := p.rangeID("")
	ancestry := blobID(p.format, []byte(" - -\n\n"))
	subject := strings.Join([]string{identity, "local", p.tip, dash(p.baseOID), dash(p.prev), dash(""), identity, ancestry}, " ")
	message := subject + "\n\nbase=" + p.baseName + "."
	tree, err := gitIn("", "mktree")
	if err != nil {
		return startResult{}, unsupported{"mktree"}
	}
	args := []string{"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost", "-c", "commit.gpgSign=false", "commit-tree", tree}
	for _, parent := range p.parents() {
		args = append(args, "-p", parent)
	}
	args = append(args, "-m", message)
	pack, err := gitW([]string{"GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE="}, args...)
	if err != nil {
		return startResult{}, unsupported{"commit-tree"}
	}
	nonce, err := createTemp(p.gitdir + "/start")
	if err != nil {
		return startResult{}, unsupported{"nonce"}
	}
	os.Remove(nonce)
	token := blobID(p.format, []byte(fmt.Sprintf("%s\n%d\n", nonce, os.Getpid())))
	ref := "refs/worktree/review-start/pending/" + token
	if _, err := gitW(nil, "update-ref", ref, pack); err != nil {
		return startResult{wrote: true}, err
	}
	var out porcelain
	if len(p.guided) > 0 {
		out.row("offer", "walk", "recommended")
		if p.keyCount(p.guided) > 0 {
			out.row("offer", "keys", "available")
		}
	} else {
		out.row("offer", "draft", "available")
	}
	out.row("offer", "step", "available")
	out.row("offer", "whole", "available")
	if p.prev != "" {
		out.row("delta", p.src, p.prev, "local")
	}
	out.row("start-prepared", token)
	return startResult{stderr: p.stderr, stdout: out.Bytes()}, nil
}

// rangeID es start_range_identity. from va vacío: la línea en blanco cuenta.
func (p *startPlan) rangeID(from string) string {
	payload := strings.Join([]string{p.remote, p.src, p.baseName, from, "011"}, "\n") + "\n"
	return blobID(p.format, []byte(payload))
}

func (p *startPlan) parents() []string {
	var out []string
	seen := map[string]bool{}
	for _, parent := range []string{p.tip, p.baseOID, p.prev} {
		if parent == "" || seen[parent] {
			continue
		}
		if parent == p.prev {
			if ok, err := commitExists(parent); err != nil || !ok {
				continue
			}
		}
		seen[parent] = true
		out = append(out, parent)
	}
	return out
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// cancelOpen es review_cancel_open, el mismo camino que continue tras un
// switch fallido. Si el hook dejó el árbol sucio, la rama nueva se conserva.
func (p *startPlan) cancelOpen() {
	rb := "review/" + p.src
	cur, code, err := git("symbolic-ref", "--quiet", "HEAD")
	curRef := strings.TrimRight(string(cur), "\n")
	if err != nil || code != 0 {
		curRef = ""
	}
	branch := "refs/heads/" + rb
	if curRef == branch {
		if !p.restoreCheckout() {
			fmt.Fprintf(os.Stderr, "error: %s was kept because the original checkout could not be safely restored\n", rb)
			return
		}
	} else if curRef != "refs/heads/"+p.ret || !oidIs("HEAD", p.returnOID) {
		fmt.Fprintf(os.Stderr, "error: %s was kept because the checkout changed during the review operation\n", rb)
		return
	}
	script := fmt.Sprintf("delete %s %s\n", branch, p.tip)
	if gitStdin(script, "update-ref", "--no-deref", "--stdin") != nil {
		fmt.Fprintf(os.Stderr, "error: could not undo creation of %s\n", rb)
	}
}

// restoreCheckout vuelve a la rama de origen con los hooks apagados, sólo si
// el árbol sigue siendo el de la punta y esa rama no se movió.
func (p *startPlan) restoreCheckout() bool {
	if !oidIs("HEAD", p.tip) {
		return false
	}
	if _, code, err := git("diff", "--quiet", "--ignore-submodules=none"); err != nil || code != 0 {
		return false
	}
	if _, code, err := git("diff", "--cached", "--quiet", "--ignore-submodules=none", p.tip); err != nil || code != 0 {
		return false
	}
	untracked, code, err := git("ls-files", "--others", "--exclude-standard")
	if err != nil || code != 0 || len(untracked) != 0 {
		return false
	}
	if !oidIs("refs/heads/"+p.ret, p.returnOID) {
		return false
	}
	_, err = gitW(nil, "-c", "core.hooksPath=/dev/null", "switch", "--no-guess", "--no-overwrite-ignore", "-q", p.ret)
	return err == nil
}

func oidIs(rev, oid string) bool {
	out, code, err := git("rev-parse", "--verify", "--quiet", rev)
	return err == nil && code == 0 && strings.TrimRight(string(out), "\n") == oid
}

func (p *startPlan) keyCount(paths []string) int {
	n := 0
	for _, path := range paths {
		if p.key[path] {
			n++
		}
	}
	return n
}

func (p *startPlan) writeOpen() (startResult, error) {
	ref := "refs/heads/review/" + p.src
	rb := "review/" + p.src
	if _, err := gitW(nil, "update-ref", "--no-deref", "-m", "branch: Created from "+p.tip, ref, p.tip); err != nil {
		// La ref no llegó a crearse, o git no llegó a correr: el shell puede reintentar.
		return startResult{}, err
	}
	if _, err := gitW(nil, "switch", "--no-guess", "--no-overwrite-ignore", "-q", rb); err != nil {
		// El hook ya escribió en stderr. review_cancel_open deshace o conserva.
		p.cancelOpen()
		return startResult{wrote: true}, saveFailure{msg: "could not switch to " + rb, code: 1}
	}
	if _, err := gitW(nil, "reset", "-q", "--soft", p.lower); err != nil {
		p.cancelOpen()
		return startResult{wrote: true}, saveFailure{msg: "could not stage " + rb, code: 1}
	}
	set := func(key, value string) error {
		_, err := gitW(nil, "config", "branch.review/"+p.src+"."+key, value)
		return err
	}
	for _, kv := range [][2]string{
		{"reviewsource", p.src},
		{"reviewbase", p.baseName},
		{"reviewbasecommit", p.baseOID},
		{"reviewtip", p.tip},
		{"reviewdraft", p.src},
	} {
		if err := set(kv[0], kv[1]); err != nil {
			return startResult{wrote: true}, err
		}
	}
	if p.prev != "" {
		if err := set("reviewprevreviewed", p.prev); err != nil {
			return startResult{wrote: true}, err
		}
	}
	if err := set("reviewlocal", "1"); err != nil {
		return startResult{wrote: true}, err
	}
	if _, err := gitW(nil, "update-ref", p.deltaRef, p.tip); err != nil {
		return startResult{wrote: true}, err
	}
	if _, err := gitW(nil, "config", p.marker, p.tip); err != nil {
		return startResult{wrote: true}, err
	}
	if err := set("reviewreturn", p.ret); err != nil {
		return startResult{wrote: true}, err
	}
	res := startResult{wrote: true, stderr: append([]byte(nil), p.stderr...)}
	switch {
	case p.args.step:
		if err := set("reviewstart", p.lower); err != nil {
			return res, err
		}
		if err := set("reviewmode", "step"); err != nil {
			return res, err
		}
		if err := set("reviewcount", fmt.Sprint(len(p.commits))); err != nil {
			return res, err
		}
		if err := set("reviewstep", "tip"); err != nil {
			return res, err
		}
		if err := set("reviewreadstep", "1"); err != nil {
			return res, err
		}
	case len(p.order) > 0:
		if err := set("reviewmode", "walk"); err != nil {
			return res, err
		}
		if err := set("reviewwalkstep", "1"); err != nil {
			return res, err
		}
		if err := set("reviewwalkcount", fmt.Sprint(len(p.order))); err != nil {
			return res, err
		}
		if err := set("reviewwalkbase", p.lower); err != nil {
			return res, err
		}
	}
	if note, err := p.beginSession(); err != nil {
		res.stderr = append(res.stderr, "note: comments could not be prepared; their original documents were preserved\n"...)
	} else if note != "" {
		res.stderr = append(res.stderr, note...)
	}
	human, stat, tail := p.human()
	if stat == "" {
		res.stdout = human
	} else {
		res.lead, res.statSHA, res.stdout = human, stat, []byte(tail)
	}
	return res, nil
}

// beginSession es la rama nueva de comments_begin_session: un manifest y las
// dos claves, sin local.md ni shared.md. El id no es reproducible.
func (p *startPlan) beginSession() (string, error) {
	root := p.gitdir + "/review-comments/sessions"
	if err := os.MkdirAll(root, 0o777); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, ".new.")
	if err != nil {
		return "", err
	}
	id := blobID(p.format, []byte(dir+"\x00"+fmt.Sprint(os.Getpid())))
	body := fmt.Sprintf("session\t%s\ncontext\t\nowner_gitdir\t%s\ncustodian\t%s\nkind\treview\nfull_base\t%s\nlast_tip\t%s\n",
		id, p.gitdir, "review/"+p.src, p.lower, p.tip)
	if err := os.WriteFile(dir+"/manifest", []byte(body), 0o666); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	dest := root + "/" + id
	if err := os.Rename(dir, dest); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	if _, err := gitW(nil, "config", "branch.review/"+p.src+".reviewcommentssession", id); err != nil {
		return "", err
	}
	if _, err := gitW(nil, "config", "branch.review/"+p.src+".reviewcommentsowner", p.gitdir); err != nil {
		return "", err
	}
	return "", nil
}

func (p *startPlan) human() (lead []byte, stat, tail string) {
	rb := "review/" + p.src
	rangeDesc := "vs " + p.baseName
	var b strings.Builder
	switch {
	case p.args.step:
		if !p.args.noWalk && p.content != "" {
			fmt.Fprintf(&b, "note: %s has a walkthrough; --step ignores it and reviews commit by commit\n", p.src)
		}
		fmt.Fprintf(&b, "%s ready (%s) — walking %d commit(s) one at a time\n", rb, rangeDesc, len(p.commits))
		return []byte(b.String()), p.commits[0], p.commitHeader(p.commits[0], len(p.commits))
	case len(p.order) > 0:
		guided := len(p.guided)
		if guided < len(p.order) {
			fmt.Fprintf(&b, "note: file(s) in range not in the walkthrough are added to the end of the reading order: %s\n", spaced(p.order[guided:]))
		}
		suffix := ""
		if n := p.keyCount(p.order); n > 0 {
			suffix = fmt.Sprintf(" (%d key)", n)
		}
		noun := "entries"
		if len(p.order) == 1 {
			noun = "entry"
		}
		fmt.Fprintf(&b, "%s ready (%s) — walkthrough: %d %s%s; read, edit, then run git review next\n",
			rb, rangeDesc, len(p.order), noun, suffix)
		if head := walkPreamble(p.content); head != "" {
			fmt.Fprintf(&b, "----\n%s\n", head)
		}
		w := &walkState{content: p.content, paths: p.order, key: p.key, annotated: p.annotated, step: 1}
		b.WriteString(showWalkEntry(w))
		return []byte(b.String()), "", ""
	default:
		// La nota de un walkthrough que no aplica sale antes de abrir la
		// review; la de "no hay walkthrough" sale después de la línea ready.
		if p.content != "" && !p.args.noWalk && len(p.guided) == 0 {
			fmt.Fprintf(&b, "note: %s has a walkthrough, but none of its entries apply to this review range; reviewing the whole diff: %s\n", p.src, spaced(p.paths))
			if p.advice {
				fmt.Fprintf(&b, "note: to read it in an order of your own instead: git review walkthrough draft --offline %s (nothing gets committed)\n", p.src)
			}
		}
		fmt.Fprintf(&b, "%s ready (%s) — the staged diff is the PR; edit, then run git review finish\n", rb, rangeDesc)
		if p.advice && !p.args.noWalk && p.content == "" {
			fmt.Fprintf(&b, "note: %s has no walkthrough. To read it in an order of your own: git review walkthrough draft --offline %s (nothing gets committed)\n", p.src, p.src)
		}
		return []byte(b.String()), "", ""
	}
}

func (p *startPlan) commitHeader(sha string, total int) string {
	short, _, err := gitOut("rev-parse", "--short", sha)
	if err != nil {
		short = sha
	}
	author, _, _ := gitOut("show", "-s", "--format=%an <%ae>", sha)
	body, _, _ := gitOut("show", "-s", "--format=%s%n%n%b", sha)
	return fmt.Sprintf("----\n[%d/%d] %s\n%s\n\n%s\n----\nEdit and test the full PR in this checkout. Use git review next to read the next commit.\n",
		1, total, short, author, body)
}

// spaced es `printf | tr '\n' ' '`: un espacio también después del último.
func spaced(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return strings.Join(paths, " ") + " "
}

// walkPreamble es walk_preamble: el texto previo a la primera entrada, sin
// comentarios HTML ni encabezados "# ".
func walkPreamble(content string) string {
	var buf []string
	prose, skip := false, false
	for _, line := range docLines(content) {
		if rest, ok := strings.CutPrefix(line, "## "); ok {
			if numberedHeader.MatchString(rest) || strings.HasPrefix(rest, "?. ") {
				break
			}
		}
		if skip {
			if strings.Contains(line, "-->") {
				skip = false
			}
			continue
		}
		if strings.Contains(line, "<!--") {
			if !strings.Contains(line, "-->") {
				skip = true
			}
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}
		buf = append(buf, line)
		if !strings.HasPrefix(line, "#") && strings.Trim(line, " \t") != "" {
			prose = true
		}
	}
	if !prose {
		return ""
	}
	s, e := 0, len(buf)-1
	for s <= e && strings.Trim(buf[s], " \t") == "" {
		s++
	}
	for e >= s && strings.Trim(buf[e], " \t") == "" {
		e--
	}
	return strings.Join(buf[s:e+1], "\n")
}

func gitOut(args ...string) (string, int, error) {
	out, code, err := git(args...)
	return strings.TrimRight(string(out), "\n"), code, err
}

func gitIn(stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}
