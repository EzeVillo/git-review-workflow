package main

// start.go: `git review start`, `start --prepare` y `start --prepared`, con
// red o --offline, en whole, walk o --step. La apertura con --offline no
// acepta base explícita. --prepared no fetchea: el manifiesto ya fijó los
// commits. En el lugar, el árbol sucio se rechaza antes de mirar el token.
//
// --prepare arma las ofertas y el commit del rango en memoria y sólo escribe
// la ref pending cuando no hay dudas. La apertura crea la rama, el índice y
// una sesión de comentarios nueva (sin documento previo). Con red, el mismo
// update-ref deja además el commit de sesión. El id de esa sesión y el token
// de --prepare salen de un archivo temporal: no son reproducibles y la
// paridad los normaliza. --delta parte de la última revisión registrada; sus
// rechazos (sin revisión previa, sin commits nuevos, force-push) los da el
// shell. El borrador del revisor reemplaza al walkthrough del autor como en
// walk_read. Con --prepare las ofertas salen de emit_range_reading_offers
// (draftOffers): walk y keys si el orden aplica, y una sola de draft,
// draft-update o draft-resume. Un borrador con NUL o ilegible vuelve al
// shell antes de escribir la ref. Uno que no es un archivo regular no es un
// borrador, igual que `[ -f ]`. --local sin
// --offline revisa la rama local y, si hay base o --from,
// igual trae el remoto para resolverlos. Un pliegue de la base crea el commit
// que el shell deja como límite. --local con --isolated o --workspace, y los
// comentarios ya existentes que no se pueden sembrar, vuelven al shell antes
// de escribir. El fetch del caso común está en start_net.go.

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type startArgs struct {
	prepare, noWalk, step, offline bool
	local                          bool // --local, o --offline (que lo implica)
	delta                          bool
	from                           string // --from tal como se escribió (selector)
	base                           string
	baseSet                        bool
	branch                         string
	fetched                        bool   // con red, el fetch ya se hizo
	note                           []byte // y esta nota va antes del rechazo
	checkout                       string // --isolated o --in-place; el último gana
	workspace                      string // --workspace <dir>, un repo independiente
	workspaceBad                   string // --workspace vacío o repetido
	launch                         bool   // --isolated, la config o GIT_REVIEW_CHECKOUT
	prepared                       string // --prepared=<token>, también vacío
}

// startStop es un rechazo con red: la nota que el shell ya imprimió y su error.
// pre es el stderr de git (un fetch que falló) y va antes de la línea error:.
type startStop struct {
	pre, note []byte
	msg       string
}

func (s startStop) Error() string { return s.msg }

type startPlan struct {
	args                                                        startArgs
	gitdir, format, top, src, baseName, remote                  string
	tip, baseOID, lower, prev, ret, returnOID, marker, deltaRef string
	fullBase, rangeDesc, pinnedFrom                             string
	bound                                                       string // el start sin plegar: reviewstart y el rev-list
	localMode                                                   bool
	modeFlags, baseLabel, shownBase, draftSuffix                string
	sessionRef, sessionOID, sessionOld                          string
	launchRefs                                                  []string // pending/draft copiados al checkout aislado
	advice                                                      bool
	fromDraft, hasDraftFile                                     bool
	cm                                                          *cmState
	cmAdder                                                     *adder
	cmPlan                                                      *matPlan
	draftText                                                   string
	icase                                                       bool
	nested                                                      bool // hay checkouts anidados (submódulos poblados, repos)
	managed                                                     bool // el checkout nuevo de --isolated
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
	code                 int    // un rechazo con el texto del shell
	retained             string // nota de launch: la ruta tal como la imprimió mktemp
}

func isStart(verb string, rest []string) bool {
	if verb != "start" {
		return false
	}
	_, ok := parseStart(rest)
	return ok
}

// parseStart acepta el start común, con red o --offline. Un argumento con
// llaves, comodines o comillas no entra: lo ejecuta shellCmd, que no deja
// que MSYS lo expanda. `{` no es un comodín de git, pero MSYS sí lo expande
// (`@{0}` llega como `@0`). --delta o --from con una base explícita no entra:
// el shell los rechaza. --offline implica --local.
func parseStart(rest []string) (startArgs, bool) {
	var a startArgs
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if strings.ContainsAny(arg, globChars+`{"'`) {
			return a, false
		}
		if arg == "--" {
			for _, pos := range rest[i+1:] {
				if strings.ContainsAny(pos, globChars+`{"'`) || !takePositional(&a, pos) {
					return a, false
				}
			}
			break
		}
		if strings.HasPrefix(arg, "-") {
			switch {
			case arg == "--offline":
				a.offline = true
				a.local = true
			case arg == "--local":
				a.local = true
			case arg == "--isolated":
				a.checkout = "isolated"
			case arg == "--in-place":
				a.checkout = "current"
			case arg == "--workspace":
				if a.workspace != "" || a.workspaceBad != "" {
					a.workspaceBad = "--workspace given more than once"
					continue
				}
				if i+1 >= len(rest) || rest[i+1] == "" {
					a.workspaceBad = "--workspace requires a new directory"
					continue
				}
				i++
				if strings.ContainsAny(rest[i], globChars+`{"'`) {
					return a, false
				}
				a.workspace = rest[i]
			case arg == "--prepare":
				a.prepare = true
			case strings.HasPrefix(arg, "--prepared="):
				// El shell pisa el valor si se repite. Vacío muere más adelante.
				a.prepared = strings.TrimPrefix(arg, "--prepared=")
			case arg == "--no-walk":
				a.noWalk = true
			case arg == "--step":
				a.step = true
			case arg == "--delta" || arg == "-d":
				a.delta = true
			case arg == "--from" || strings.HasPrefix(arg, "--from="):
				if a.from != "" {
					return a, false
				}
				val := strings.TrimPrefix(arg, "--from=")
				if arg == "--from" {
					if i+1 >= len(rest) {
						return a, false
					}
					i++
					val = rest[i]
				}
				if val == "" || strings.HasPrefix(val, "-") || strings.ContainsAny(val, globChars+`{"'`) {
					return a, false
				}
				a.from = val
			case arg == "--base" || strings.HasPrefix(arg, "--base="):
				if a.baseSet {
					return a, false
				}
				val := strings.TrimPrefix(arg, "--base=")
				if arg == "--base" {
					if i+1 >= len(rest) {
						return a, false
					}
					i++
					val = rest[i]
				}
				if val == "" || strings.HasPrefix(val, "-") || strings.ContainsAny(val, globChars+`{"'`) {
					return a, false
				}
				a.base, a.baseSet = val, true
			default:
				return a, false
			}
			continue
		}
		if !takePositional(&a, arg) {
			return a, false
		}
	}
	if a.branch == "" || (a.prepare && (a.noWalk || a.step)) || (a.noWalk && a.step) {
		return a, false
	}
	if a.delta && a.baseSet {
		return a, false
	}
	// --from con red se resuelve en la vista del fetch. Con --delta o una
	// base explícita el shell lo rechaza.
	if a.from != "" && (a.delta || a.baseSet) {
		return a, false
	}
	return a, true
}

func takePositional(a *startArgs, pos string) bool {
	if a.branch == "" {
		a.branch = pos
		return true
	}
	if a.baseSet || pos == "" || strings.HasPrefix(pos, "-") {
		return false
	}
	a.base, a.baseSet = pos, true
	return true
}

func startVerb(rest []string) (startResult, error) {
	plan, err := planStart(rest)
	var stop stopMsg
	if errors.As(err, &stop) {
		return startResult{stderr: []byte("error: " + string(stop) + "\n"), code: 1}, nil
	}
	var late startStop
	if errors.As(err, &late) {
		buf := append([]byte{}, late.pre...)
		if len(buf) > 0 && buf[len(buf)-1] != '\n' {
			buf = append(buf, '\n')
		}
		buf = append(buf, late.note...)
		buf = append(buf, "error: "+late.msg+"\n"...)
		return startResult{stderr: buf, code: 1}, nil
	}
	if err != nil {
		return startResult{}, err
	}
	if plan.args.workspace != "" {
		return finishStart(plan.openWorkspace())
	}
	if plan.managed {
		return finishStart(plan.launchOpen())
	}
	if plan.args.prepare {
		return plan.writePrepare()
	}
	return plan.writeOpen()
}

// finishStart convierte un die anterior a escribir en el resultado que imprime
// runStart. Un saveFailure o un verbExit siguen suyo: el primero ya escribió
// y el segundo ya imprimió.
func finishStart(res startResult, err error) (startResult, error) {
	var stop stopMsg
	if errors.As(err, &stop) {
		res.stderr = append(res.stderr, []byte("error: "+string(stop)+"\n")...)
		res.code = 1
		return res, nil
	}
	return res, err
}

// refuse es un rechazo de `start` con el texto del shell. En el lugar, el
// árbol sucio se rechaza antes que todo lo demás. --isolated y --workspace no
// lo miran: el shell muere con el rechazo de verdad (la review ya existe, la
// base, la rama). Con taken, el shell ya habría rechazado una review del
// mismo nombre. Con red, los rechazos posteriores al fetch (fetched) llegan
// con el árbol y esa review ya mirados, y después de la nota de que la rama
// local difiere.
func (a startArgs) refuse(why, msg string, taken bool) error {
	if a.branch == "" {
		return unsupported{why}
	}
	if a.fetched {
		return startStop{note: a.note, msg: msg}
	}
	if !a.prepare && a.workspace == "" && !a.launch {
		dirty, err := worktreeDirty()
		if err != nil {
			return err
		}
		if dirty {
			return unsupported{"árbol sucio"}
		}
	}
	if taken {
		for _, ref := range []string{"refs/heads/review/" + a.branch, "refs/heads/review-saved/" + a.branch} {
			if _, code, err := git("rev-parse", "--verify", "--quiet", ref); err != nil || code == 0 {
				return unsupported{why}
			}
		}
	}
	return stopMsg(msg)
}

const noBase = "no base branch set; pass one as an argument or with --base, or run: git config reviewworkflow.base <branch>"

// preparedStart es el manifiesto de start_read_range en modo exacto. refs
// son las refs de trabajo que un --isolated copia al checkout nuevo.
type preparedStart struct {
	tip, base, from, previous, label string
	refs                             []string
}

// resolvePreparedStart es start_prepared_ref más start_read_range. No
// escribe. El modo exacto compara la identidad con los selectores de esta
// invocación: no acepta la identidad de borrador ni la base del cuerpo.
func resolvePreparedStart(format, remote, branch, base, from, mode, token string) (preparedStart, error) {
	if !hexObject(token, 40) && !hexObject(token, 64) {
		return preparedStart{}, stopMsg("invalid prepared review token")
	}
	ref := "refs/worktree/review-start/pending/" + token
	pack, code, err := gitOut("show-ref", "--hash", "--verify", ref)
	if err != nil {
		return preparedStart{}, unsupported{"show-ref del rango"}
	}
	if code != 0 || pack == "" {
		return preparedStart{}, stopMsg("prepared review is unavailable")
	}
	body, code, err := gitOut("--no-replace-objects", "log", "-1", "--encoding=none", "--format=%B", pack, "--")
	if err != nil || code != 0 {
		return preparedStart{}, unsupported{"log del rango"}
	}
	first := body
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	f := readVars(first, 8)
	received, label, tip, baseOID, previous, cutoff, _, ancestry := f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7]
	if received != rangeIdentity(format, remote, branch, base, from, mode) {
		return preparedStart{}, stopMsg("prepared review does not match the selected branch and range")
	}
	current, err := ancestryID(format)
	if err != nil {
		return preparedStart{}, err
	}
	if ancestry != current {
		return preparedStart{}, stopMsg("review ancestry has changed; prepare the review again")
	}
	if label != "local" && label != "remote" {
		return preparedStart{}, stopMsg("invalid prepared review base")
	}
	baseOID, previous, cutoff = undash(baseOID), undash(previous), undash(cutoff)
	for _, c := range []string{tip, orElse(baseOID, tip), orElse(cutoff, tip)} {
		if !hexDigits(c) || len(c) != len(pack) {
			return preparedStart{}, stopMsg("invalid prepared review commit")
		}
	}
	listed, code, err := git("for-each-ref", "--format=%(objectname) %(refname)",
		"refs/worktree/review-start/pending/",
		"refs/worktree/review-start/draft/",
		"refs/worktree/review-start/draft-key/")
	if err != nil || code != 0 {
		return preparedStart{}, unsupported{"refs de lanzamiento"}
	}
	return preparedStart{
		tip: tip, base: baseOID, from: cutoff, previous: previous, label: label,
		refs: nonEmptyLines(string(listed)),
	}, nil
}

func planStart(rest []string) (*startPlan, error) {
	args, ok := parseStart(rest)
	if !ok {
		return nil, unsupported{"argumentos"}
	}
	// El shell sólo exporta GIT_NO_LAZY_FETCH en --offline. Con red, un
	// clon parcial tiene que volver al shell, no fetchear en silencio.
	if args.offline {
		os.Setenv("GIT_NO_LAZY_FETCH", "1")
	}
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
		"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE",
		"GIT_REVIEW_MANAGED_CHECKOUT", "GIT_REVIEW_LAUNCH_SOURCE", "GIT_REVIEW_LAUNCH_BASE"} {
		if _, set := os.LookupEnv(v); set {
			return nil, unsupported{"variable " + v}
		}
	}
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format", "--show-toplevel",
		"--git-path", "info/grafts", "--git-path", "shallow", "HEAD", "--symbolic-full-name", "HEAD",
		"--git-common-dir", "--git-path", "objects")
	if err != nil || code != 0 {
		return nil, unsupported{"rev-parse"}
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 9 {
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
	// En un worktree enlazado el gitdir propio guarda HEAD, el índice, las
	// refs por worktree, los comentarios y el borrador; el común, las ramas,
	// la config y los objetos. Sin --path-format, que pide Git 2.31.
	gitdir := abs(lines[0])
	common := abs(lines[7])
	// cur vacío: HEAD separado. La review vuelve a ese commit.
	cur, ok := strings.CutPrefix(lines[6], "refs/heads/")
	if !ok && lines[6] == "HEAD" {
		cur = ""
	} else if !ok || cur == "" {
		return nil, unsupported{"HEAD fuera de una rama"}
	}
	cfg, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return nil, err
	}
	// --isolated, la config o GIT_REVIEW_CHECKOUT. --workspace y --prepare no
	// lanzan: el primero abre un repo aparte y el segundo queda en el lugar.
	launch, err := args.effectiveLaunch(extra)
	if err != nil {
		return nil, err
	}
	args.launch = launch
	if args.workspaceBad != "" {
		return nil, stopMsg(args.workspaceBad)
	}
	if args.workspace != "" && args.prepare {
		return nil, stopMsg("--workspace opens a whole or step review and cannot be combined with --prepare, --release or --keys")
	}
	if v, ok := extra["core.usereplacerefs"]; ok && !boolValue(v) {
		return nil, unsupported{"core.useReplaceRefs=false"}
	}
	src := args.branch
	if strings.HasPrefix(src, "review/") || strings.HasPrefix(src, "review-saved/") || strings.HasPrefix(src, "review-fixes/") {
		return nil, args.refuse("rama de review", "refusing to review a review branch ("+src+")", false)
	}
	if strings.ContainsAny(src, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}
	if _, code, err = git("check-ref-format", "refs/heads/"+src); err != nil || code != 0 {
		if err != nil {
			return nil, unsupported{"check-ref-format"}
		}
		return nil, args.refuse("rama inválida", "invalid branch: "+src, false)
	}
	baseName := args.base
	if !args.baseSet {
		baseName = extra["reviewworkflow.base"]
	}
	// full: el rango entero, que necesita una base. --from se resuelve antes
	// que la punta y que una review del mismo nombre.
	full := !args.delta && args.from == ""
	remote := extra["reviewworkflow.remote"]
	if remote == "" {
		remote = "origin"
	}
	var tip, baseOID, fromOID string
	var prep preparedStart
	baseRemote := false
	if args.prepared != "" {
		// require_clean corre antes de start_read_range, salvo con --prepare,
		// --isolated o --workspace. --prepare junto con --prepared muere
		// después, sin mirar el árbol.
		if !args.prepare && !launch && args.workspace == "" {
			dirty, err := worktreeDirty()
			if err != nil {
				return nil, err
			}
			if dirty {
				return nil, stopMsg("you have local changes; commit or stash them first")
			}
		}
		if args.prepare {
			return nil, stopMsg("choose --prepare or --prepared")
		}
		mode := "000"
		if args.offline {
			mode = "011"
		} else if args.local {
			mode = "010"
		}
		if args.delta {
			mode = "1" + mode[1:]
		}
		prep, err = resolvePreparedStart(lines[1], remote, src, baseName, args.from, mode, args.prepared)
		if err != nil {
			return nil, err
		}
		tip, baseOID, fromOID = prep.tip, prep.base, prep.from
		baseRemote = prep.label == "remote"
		ok, err := commitExists(tip)
		if err != nil {
			return nil, err
		}
		if !ok {
			label := src
			if !args.local {
				label = remote + "/" + src
			}
			return nil, args.refuse("punta preparada ausente", label+" not found", false)
		}
		if full && baseOID == "" {
			shown := baseName
			if prep.label == "remote" {
				shown = showBase(remote, baseName)
			}
			return nil, args.refuse("base preparada ausente", shown+" not found", true)
		}
	} else if args.offline {
		tip, code, err = gitOut("rev-parse", "--verify", "--quiet", "refs/heads/"+src+"^{commit}")
		if err != nil || args.from != "" && code != 0 {
			return nil, unsupported{"punta ausente"}
		}
		if code != 0 || tip == "" {
			return nil, args.refuse("punta ausente", src+" not found", false)
		}
		if baseName == "" {
			// --delta y --from no necesitan base. Un review completo, sí.
			if full {
				return nil, args.refuse("sin base", noBase, true)
			}
		} else {
			baseOID, code, err = gitOut("rev-parse", "--verify", "--quiet", "refs/heads/"+baseName+"^{commit}")
			if err != nil || code != 0 || baseOID == "" {
				baseOID, code, err = gitOut("rev-parse", "--verify", "--quiet", baseName+"^{commit}")
				if err != nil || !full && code != 0 {
					return nil, unsupported{"base ausente"}
				}
				if code != 0 || baseOID == "" {
					return nil, args.refuse("base ausente", baseName+" not found", true)
				}
			}
		}
	} else {
		// --local con un checkout nuevo sigue en el shell: el hijo reabre
		// el verbo y la base se resuelve otra vez.
		if args.local && (launch || args.workspace != "") {
			return nil, unsupported{"--local con checkout aislado"}
		}
		// El shell rechaza el árbol sucio antes del fetch. Así un fallback
		// no deja objetos que el verbo ni siquiera habría bajado.
		// --isolated y --workspace no exigen árbol limpio.
		if !args.prepare && !launch && args.workspace == "" {
			dirty, err := worktreeDirty()
			if err != nil {
				return nil, err
			}
			if dirty {
				// --local lo dice acá. El start remoto sigue cayendo al
				// shell: sus pruebas lo esperan así.
				if args.local {
					return nil, stopMsg("you have local changes; commit or stash them first")
				}
				return nil, unsupported{"árbol sucio"}
			}
		}
		// --local sin base ni --from no fetchea: la punta es la rama local.
		// Con base o --from el fetch sólo resuelve esos selectores.
		if !args.local || baseName != "" || args.from != "" {
			tip, baseOID, fromOID, baseRemote, err = fetchRemoteTip(remote, src, baseName, args.from, gitdir, common, abs(lines[8]), lines[1], args.local)
			var stop startStop
			if errors.As(err, &stop) {
				if len(stop.pre) > 0 {
					return nil, stop
				}
				args.fetched = true
				return nil, args.refuse("rechazo de la vista", stop.msg, false)
			}
			if err != nil {
				return nil, err
			}
			args.fetched = true
		}
		if args.local {
			local, lcode, lerr := gitOut("rev-parse", "--verify", "--quiet", "refs/heads/"+src+"^{commit}")
			if lerr != nil {
				return nil, unsupported{"punta local"}
			}
			if lcode != 0 || local == "" {
				return nil, args.refuse("punta ausente", src+" not found", false)
			}
			tip = local
		}
		if baseOID == "" && !full && baseName != "" {
			return nil, unsupported{"base ausente en el remoto"}
		}
	}
	refs, code, err := git("for-each-ref", "--format=%(refname)", "refs/heads/review/"+src, "refs/heads/review-saved/"+src, "refs/replace/")
	if err != nil || code != 0 {
		return nil, unsupported{"for-each-ref"}
	}
	for _, ref := range nonEmptyLines(string(refs)) {
		switch ref {
		case "refs/heads/review/" + src:
			// --workspace no abre la rama review/: no le importa que ya exista.
			if args.workspace != "" {
				continue
			}
			if args.from != "" && args.offline {
				return nil, unsupported{"la review ya existe"}
			}
			return nil, args.refuse("la review ya existe", "review/"+src+" already exists; run git review clean "+src+" first", false)
		case "refs/heads/review-saved/" + src:
			if args.workspace != "" {
				continue
			}
			if args.from != "" && args.offline {
				return nil, unsupported{"hay una review guardada"}
			}
			return nil, args.refuse("hay una review guardada", "you have a saved review of "+src+"; resume it with git review continue "+src+
				" or discard it with git review forget --saved "+src, false)
		default:
			if strings.HasPrefix(ref, "refs/replace/") {
				return nil, unsupported{"refs de reemplazo"}
			}
		}
	}
	srcLabel := src
	// --local y --offline revisan la rama local: no hay nota de que difiere.
	if !args.local {
		srcLabel = remote + "/" + src
		// Con launch el shell no avisa que la rama local difiere: el checkout
		// nuevo no es esa rama.
		if !launch {
			note, err := differsNote(remote, src, tip, adviceOn(extra))
			if err != nil {
				return nil, err
			}
			args.note = []byte(note)
		}
	}
	// Sólo el rango entero exige base. --delta y --from siguen sin ella.
	if full {
		if baseName == "" {
			return nil, args.refuse("sin base", noBase, false)
		}
		if baseOID == "" {
			return nil, args.refuse("base ausente", baseName+" not found", false)
		}
	}
	marker := "reviewworkflowlocal." + src + ".reviewed"
	modeFlags, baseLabel, shown, draftSuffix := "011", "local", baseName, " --offline"
	switch {
	case args.offline:
	case args.local:
		// Misma marca local que --offline, otros flags y otro sufijo del borrador.
		modeFlags, draftSuffix = "010", " --local"
		if baseRemote {
			baseLabel, shown = "remote", showBase(remote, baseName)
		}
	default:
		marker = "reviewworkflow." + src + ".reviewed"
		modeFlags, baseLabel, shown, draftSuffix = "000", "remote", showBase(remote, baseName), ""
		if !baseRemote {
			baseLabel, shown = "local", baseName
		}
	}
	if args.delta {
		modeFlags = "1" + modeFlags[1:]
		draftSuffix += " --delta"
	}
	// La etiqueta del manifiesto manda, no la de esta invocación: un token
	// offline dice local aunque el resto del plan haya partido de la red.
	if args.prepared != "" {
		baseLabel = prep.label
		if prep.label == "remote" {
			shown = showBase(remote, baseName)
		} else {
			shown = baseName
		}
	}
	prev := extra[marker]
	if args.prepared != "" && args.delta && prev != prep.previous {
		return nil, args.refuse("punto de revisión distinto", "last review point changed; prepare the review again", false)
	}
	// fullBase es el merge-base con la base: el full_base de la sesión de
	// comentarios, también bajo --delta. lower es el límite del rango.
	// Sin base (--delta o --from) no hay merge-base y full_base queda vacío.
	fullBase := ""
	if baseOID != "" {
		var mbCode int
		fullBase, mbCode, err = gitOut("merge-base", baseOID, tip)
		if err == nil && mbCode == 1 && full {
			return nil, args.refuse("sin historia común", "could not compute merge-base with "+shown, false)
		}
		if err != nil || (mbCode != 0 && mbCode != 1) {
			return nil, unsupported{"merge-base"}
		}
		if mbCode != 0 {
			fullBase = ""
		}
	}
	if full && fullBase == "" {
		return nil, unsupported{"merge-base"}
	}
	if fullBase == tip {
		if !full {
			return nil, unsupported{"nada para revisar"}
		}
		return nil, args.refuse("nada para revisar", "no commits to review; "+srcLabel+" is already at "+shown, false)
	}
	lower, rangeDesc := fullBase, "vs "+shown
	if args.delta {
		if prev == "" {
			return nil, args.refuse("delta sin revisión previa", "no previous review of "+src+" recorded; run a full review first", false)
		}
		if prev == tip {
			return nil, args.refuse("delta sin commits nuevos", "no new commits since your last review of "+src, false)
		}
		_, code, err := git("merge-base", "--is-ancestor", prev, tip)
		if err != nil || (code != 0 && code != 1) {
			return nil, unsupported{"ancestro del delta"}
		}
		if code != 0 {
			return nil, args.refuse("delta tras un force-push", src+" was force-pushed since your last review; run a full review instead", false)
		}
		short, code, err := gitOut("rev-parse", "--short", prev)
		if err != nil || code != 0 || short == "" {
			return nil, unsupported{"abreviatura del delta"}
		}
		lower, rangeDesc = prev, "since last review ("+short+")"
	}
	pinnedFrom := ""
	if args.from != "" {
		// review_commit_oid: el selector entero y después ^{commit}. Con red
		// ya lo resolvió la vista del fetch. --prepared no lo vuelve a
		// resolver: el oid es el que quedó en el manifiesto.
		pinnedFrom = fromOID
		if args.prepared != "" {
			if fromOID == "" {
				return nil, args.refuse("corte preparado ausente", "prepared lower bound is unavailable; prepare the review again", false)
			}
		} else if args.offline {
			if pinnedFrom, err = commitOID(args.from); err != nil {
				return nil, err
			}
			if pinnedFrom == "" {
				return nil, args.refuse("--from desconocido", "unknown commit: "+args.from, false)
			}
		}
		_, code, err := git("merge-base", "--is-ancestor", pinnedFrom, tip)
		if err != nil || (code != 0 && code != 1) {
			return nil, unsupported{"ancestro de --from"}
		}
		if code != 0 {
			return nil, args.refuse("--from no es ancestro", args.from+" is not an ancestor of "+srcLabel, false)
		}
		if pinnedFrom == tip {
			return nil, args.refuse("nada después de --from", "no commits to review after "+args.from, false)
		}
		short, code, err := gitOut("rev-parse", "--short", pinnedFrom)
		if err != nil || code != 0 || short == "" {
			return nil, unsupported{"abreviatura de --from"}
		}
		lower, rangeDesc = pinnedFrom, "since "+short
	}
	// bound es el start sin plegar (reviewstart, el rev-list). lower pasa a
	// ser el árbol del pliegue, o el mismo start si no hay nada que plegar.
	bound := lower
	var foldNote string
	lower, foldNote, err = foldBound(bound, baseOID, tip)
	if err != nil {
		return nil, err
	}
	plan := &startPlan{
		args: args, gitdir: lines[0], format: lines[1], top: lines[2], src: src, baseName: baseName,
		remote: remote, tip: tip, baseOID: baseOID, lower: lower, bound: bound, fullBase: fullBase, rangeDesc: rangeDesc, pinnedFrom: pinnedFrom, prev: prev, ret: cur, returnOID: lines[5], marker: marker,
		deltaRef:  "refs/review-delta/" + blobID(lines[1], []byte(marker)),
		localMode: args.local, modeFlags: modeFlags, baseLabel: baseLabel, shownBase: shown, draftSuffix: draftSuffix,
		launchRefs: prep.refs,
		advice:     adviceOn(extra), icase: gitBool(extra, "core.ignorecase"),
	}
	plan.stderr = append(plan.stderr, args.note...)
	// --workspace sale antes del borrador y de los comentarios: el shell abre
	// el repo aparte y no toca la rama review/.
	if args.workspace != "" {
		if err := plan.finishNotes(foldNote, !args.delta && args.from == ""); err != nil {
			return nil, err
		}
		if err := plan.materializeLower(); err != nil {
			return nil, err
		}
		return plan, nil
	}
	if launch {
		// El hijo sólo engancha la rama si submodule.recurse no es true. Con
		// un checkout anidado el read-tree del worktree nuevo no es el caso
		// que esta apertura cubre: vuelve al shell antes de crear nada.
		if err := refuseRecurse(); err != nil {
			return nil, err
		}
		scan, err := scanRepo(".", plan.top)
		if err != nil {
			return nil, err
		}
		if len(scan.nested) > 0 {
			return nil, unsupported{"checkouts anidados"}
		}
		plan.managed = true
	} else if !args.prepare {
		if args.offline {
			dirty, err := worktreeDirty()
			if err != nil {
				return nil, err
			}
			if dirty {
				return nil, unsupported{"árbol sucio"}
			}
		}
		guard := &saveCtx{top: plan.top, checkoutTree: tip, icase: plan.icase, allowNested: true}
		if err := softenGuard(guard.guardCheckout()); err != nil {
			return nil, err
		}
		// review_checkout_tree: con checkouts anidados, el switch no puede
		// traspasar archivos entre el padre y uno retenido.
		if plan.nested = len(guard.scan.nested) > 0; plan.nested {
			if err := noHandover(plan.top, tip); err != nil {
				return nil, err
			}
		}
	}
	// walk_use_draft: el borrador del revisor, si rige, es el walkthrough.
	// hasDraftFile es walk_has_draft_file (custodia, aunque esté vacío).
	dpath, err := draftFile(plan.gitdir+"/review-walkthrough", src)
	if err != nil {
		return nil, err
	}
	// --prepare también lo lee: las ofertas describen el orden que start
	// abriría. NUL o ilegible vuelven antes de la ref pending.
	if plan.hasDraftFile = isRegular(dpath); plan.hasDraftFile {
		if plan.fromDraft, plan.draftText, err = draftBody(dpath); err != nil {
			return nil, err
		}
	}
	if !args.prepare {
		if err := plan.planComments(); err != nil {
			return nil, err
		}
	}
	// Con launch el shell imprime la nota de lo ya revisado sólo en el hijo,
	// que esta apertura no reejecuta. La del pliegue sí: writeOpen usa este
	// plan y el hijo del shell la imprime una sola vez.
	if err := plan.finishNotes(foldNote, !args.delta && args.from == "" && !plan.managed); err != nil {
		return nil, err
	}
	// --prepare se queda con el árbol. El commit del pliegue, si hace falta,
	// se crea acá: después, un rechazo ya no puede volver al shell.
	if err := plan.materializeLower(); err != nil {
		return nil, err
	}
	_ = cfg
	if err := plan.loadWalk(); err != nil {
		return nil, err
	}
	return plan, nil
}

// foldBound es resolve_lower_bound. No crea el commit: con --prepare el
// límite es el árbol, y el commit (fold_lower) lo arma materializeLower
// cuando ya no queda un rechazo que vuelva al shell. Sin baseref, o si
// merge-tree no puede excluir la base, el límite sigue siendo start. La
// nota es la del shell y va a stderr.
func foldBound(start, base, tip string) (lower, note string, err error) {
	if base == "" || start == "" {
		return start, "", nil
	}
	mb, code, err := gitOut("merge-base", base, tip)
	if err != nil || (code != 0 && code != 1) {
		return "", "", unsupported{"merge-base del pliegue"}
	}
	if mb == "" || mb == tip {
		return start, "", nil
	}
	_, code, err = git("merge-base", "--is-ancestor", mb, start)
	if err != nil {
		return "", "", unsupported{"ancestro del pliegue"}
	}
	if code == 0 {
		return start, "", nil
	}
	out, code, err := git("merge-tree", "--write-tree", start, mb)
	line := ""
	if err == nil && code == 0 && len(out) > 0 {
		line = strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	}
	if !hexOID(line) {
		return start, "note: could not exclude merged base content from the review diff\n", nil
	}
	return line, "", nil
}

// finishNotes agrega la nota de lo ya revisado y, después, la del pliegue.
// El shell las imprime en ese orden.
func (p *startPlan) finishNotes(foldNote string, includePrev bool) error {
	if includePrev {
		note, err := p.previousNote()
		if err != nil {
			return err
		}
		p.stderr = append(p.stderr, note...)
	}
	if foldNote != "" {
		p.stderr = append(p.stderr, foldNote...)
	}
	return nil
}

// materializeLower es el commit-tree de fold_lower. La identidad y las
// fechas son las del entorno, como el git del shell, para que el OID
// coincida. --prepare no lo crea. Si falla, todavía no se imprimió nada.
func (p *startPlan) materializeLower() error {
	if p.args.prepare || p.lower == p.bound {
		return nil
	}
	oid, code, err := gitOut("commit-tree", p.lower, "-p", p.bound, "-m", "review lower bound")
	if err != nil || code != 0 || oid == "" {
		return unsupported{"commit del pliegue"}
	}
	p.lower = oid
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
	if p.fromDraft {
		p.content = p.draftText
	} else {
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
		var err error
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
		listed, code, err := git("rev-list", "--reverse", "--first-parent", "--no-merges", p.bound+".."+p.tip)
		if err != nil || code != 0 {
			return unsupported{"rev-list"}
		}
		p.commits = nonEmptyLines(string(listed))
		if len(p.commits) == 0 {
			if p.managed {
				return stopMsg("no commits to review in range")
			}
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
	// Las ofertas se arman antes de la ref: un borrador que no se puede leer
	// vuelve al shell sin dejar pending. El shell las imprime después de
	// escribir; si acá salen bien, el commit es el mismo y el stdout coincide.
	var out porcelain
	if len(p.guided) > 0 {
		out.row("offer", "walk", "recommended")
		if p.keyCount(p.guided) > 0 {
			out.row("offer", "keys", "available")
		}
	}
	dpath, err := draftFile(p.gitdir+"/review-walkthrough", p.src)
	if err != nil {
		return startResult{}, err
	}
	if err := draftOffers(&out, offerRange{tip: p.tip, lower: p.lower, own: dpath, reads: dpath}, len(p.guided) > 0); err != nil {
		return startResult{}, err
	}
	out.row("offer", "step", "available")
	out.row("offer", "whole", "available")
	if p.prev != "" {
		origin := "local"
		if !p.localMode {
			origin = "remote"
		}
		out.row("delta", p.src, p.prev, origin)
	}
	pack, err := p.rangeCommit(true)
	if err != nil {
		return startResult{}, err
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
	out.row("start-prepared", token)
	return startResult{stderr: p.stderr, stdout: out.Bytes()}, nil
}

// rangeCommit es start_range_commit. withDraft agrega la identidad del
// borrador y el id de ancestros, como --prepare: la identidad del rango lleva
// el selector de --from y la del borrador no. La apertura no los lleva y su
// identidad tampoco lleva el selector. Sin shallow ni reemplazos el ancestro
// es el de un repo normal.
func (p *startPlan) rangeCommit(withDraft bool) (string, error) {
	identity := p.rangeID("")
	if withDraft {
		identity = p.rangeID(p.args.from)
	}
	parts := []string{identity, p.baseLabel, p.tip, dash(p.baseOID), dash(p.prev), dash(p.pinnedFrom)}
	if withDraft {
		parts = append(parts, p.rangeID(""), blobID(p.format, []byte(" - -\n\n")))
	}
	message := strings.Join(parts, " ") + "\n\nbase=" + p.baseName + "."
	tree, err := gitIn("", "mktree")
	if err != nil {
		return "", unsupported{"mktree"}
	}
	args := []string{"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost", "-c", "commit.gpgSign=false", "commit-tree", tree}
	for _, parent := range p.parents() {
		args = append(args, "-p", parent)
	}
	args = append(args, "-m", message)
	pack, err := gitW([]string{"GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE="}, args...)
	if err != nil {
		return "", unsupported{"commit-tree"}
	}
	return pack, nil
}

// rangeID es start_range_identity. from va vacío: la línea en blanco cuenta.
func (p *startPlan) rangeID(from string) string {
	payload := strings.Join([]string{p.remote, p.src, p.baseName, from, p.modeFlags}, "\n") + "\n"
	return blobID(p.format, []byte(payload))
}

func (p *startPlan) parents() []string {
	var out []string
	seen := map[string]bool{}
	for _, parent := range []string{p.tip, p.baseOID, p.prev, p.pinnedFrom} {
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
	} else if curRef != p.returnRef() || !oidIs("HEAD", p.returnOID) {
		fmt.Fprintf(os.Stderr, "error: %s was kept because the checkout changed during the review operation\n", rb)
		return
	}
	script := fmt.Sprintf("delete %s %s\n", branch, p.tip)
	if p.sessionRef != "" {
		if p.sessionOld != "" {
			script += fmt.Sprintf("update %s %s %s\n", p.sessionRef, p.sessionOld, p.sessionOID)
		} else {
			script += fmt.Sprintf("delete %s %s\n", p.sessionRef, p.sessionOID)
		}
	}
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
	back := []string{"-c", "core.hooksPath=/dev/null", "switch", "--no-guess", "--no-overwrite-ignore", "-q"}
	if p.ret == "" {
		back = append(back, "--detach", p.returnOID)
	} else if !oidIs("refs/heads/"+p.ret, p.returnOID) {
		return false
	} else {
		back = append(back, p.ret)
	}
	// review_guard_checkout_paths <retorno>: el hook pudo dejar ignorados o
	// tocar un checkout anidado. El rechazo lleva el texto del shell.
	if !restoreGuard(p.top, p.returnOID, p.icase) {
		return false
	}
	_, err = gitW(nil, back...)
	return err == nil
}

// returnRef es _rob_return_ref: vacío con HEAD separado.
func (p *startPlan) returnRef() string {
	if p.ret == "" {
		return ""
	}
	return "refs/heads/" + p.ret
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
	if err := p.matchesSeed(); err != nil {
		return startResult{}, err
	}
	if err := p.pinSession(); err != nil {
		return startResult{}, err
	}
	if err := p.createBranch(ref); err != nil {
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
	kvs := [][2]string{
		{"reviewsource", p.src},
		{"reviewbase", p.baseName},
	}
	// Sin baseref el shell no escribe reviewbasecommit.
	if p.baseOID != "" {
		kvs = append(kvs, [2]string{"reviewbasecommit", p.baseOID})
	}
	if p.pinnedFrom != "" {
		kvs = append(kvs, [2]string{"reviewrangefrom", p.pinnedFrom})
	}
	kvs = append(kvs, [2]string{"reviewtip", p.tip}, [2]string{"reviewdraft", p.src})
	for _, kv := range kvs {
		if err := set(kv[0], kv[1]); err != nil {
			return startResult{wrote: true}, err
		}
	}
	if p.prev != "" {
		if err := set("reviewprevreviewed", p.prev); err != nil {
			return startResult{wrote: true}, err
		}
	}
	if p.localMode {
		if err := set("reviewlocal", "1"); err != nil {
			return startResult{wrote: true}, err
		}
	}
	if _, err := gitW(nil, "update-ref", p.deltaRef, p.tip); err != nil {
		return startResult{wrote: true}, err
	}
	if _, err := gitW(nil, "config", p.marker, p.tip); err != nil {
		return startResult{wrote: true}, err
	}
	// review_record_open_return: un checkout administrado no vuelve a una rama.
	if !p.managed {
		back := [2]string{"reviewreturn", p.ret}
		if p.ret == "" {
			back = [2]string{"reviewreturncommit", p.returnOID}
		}
		if err := set(back[0], back[1]); err != nil {
			return startResult{wrote: true}, err
		}
	}
	res := startResult{wrote: true, stderr: append([]byte(nil), p.stderr...)}
	switch {
	case p.args.step:
		if err := set("reviewstart", p.bound); err != nil {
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
		if p.fromDraft {
			if err := set("reviewwalkfromdraft", "1"); err != nil {
				return res, err
			}
		}
	}
	if note, err := p.openComments(); err != nil {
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

// planComments decide, antes de escribir, qué hará comments_begin_session:
// resuelve la identidad como comments_context_resolve (la punta, el
// full_base y los contextos que ya hay) y, si va a materializar, hace todos
// los rechazos de comments_materialize. Resuelto o con semilla materializa;
// fresco sin semilla o ambiguo deja la sesión provisional de beginSession.
func (p *startPlan) planComments() error {
	_, code, err := git("cat-file", "-e", p.tip+":.review/comments.md")
	if err != nil {
		return unsupported{"cat-file de comments.md"}
	}
	hasDoc := code == 0
	root := p.gitdir + "/review-comments"
	ents, err := os.ReadDir(root + "/contexts")
	if err != nil && !os.IsNotExist(err) {
		return unsupported{"contextos de comentarios ilegibles"}
	}
	if !hasDoc && len(ents) == 0 {
		return nil
	}
	// Un lock tomado haría fallar al shell con «comments context is locked».
	if locks, err := os.ReadDir(root + "/locks"); err == nil && len(locks) > 0 {
		return unsupported{"lock de comentarios tomado"}
	} else if err != nil && !os.IsNotExist(err) {
		return unsupported{"locks de comentarios ilegibles"}
	}
	if len(injectWrappers()) > 0 {
		return unsupported{"operación falseada en los comentarios"}
	}
	cm := &cmState{
		gitdir: p.gitdir, format: p.format, branch: "review/" + p.src, kind: "review", mode: "whole",
		source: p.src, target: p.baseName, tip: p.tip, fullBase: p.fullBase, identity: "fresh", scope: "active",
	}
	ad := &adder{pid: fmt.Sprint(os.Getpid()), mergeBases: map[string]string{}, commits: map[string]bool{},
		ranges: map[string][]string{}, parents: map[string]string{}, ancestors: map[string]bool{}, tipDocs: map[string]*catBlob{}}
	if err := ad.resolve(cm); err != nil {
		return err
	}
	if hasDoc {
		if docs, err := ad.commentsDocs(p.tip); err != nil {
			return err
		} else if d := docs[p.tip]; d == nil || !plainText(d.data) {
			return unsupported{"comments.md con bytes no cubiertos"}
		}
	}
	if cm.identity == "resolved" || (cm.identity == "fresh" && cm.seed) {
		var mp matPlan
		if err := ad.planMaterialize(cm, &mp); err != nil {
			// Un rechazo del shell (addErr) también: que lo imprima él.
			return unsupported{"materialize: " + err.Error()}
		}
		if mp.done {
			return unsupported{"sesión de comentarios ya abierta"}
		}
		p.cm, p.cmAdder, p.cmPlan = cm, ad, &mp
	}
	return nil
}

// openComments es comments_begin_session de una review recién abierta.
func (p *startPlan) openComments() (string, error) {
	if p.managed {
		// El plan leyó la config antes de crear la rama. comments_begin_session
		// fuerza otro snapshot (comments_state) y exige source y tip ya escritos.
		cfg, err := loadConfig()
		if err != nil {
			return "", err
		}
		prefix := "branch.review/" + p.src + "."
		if cfg.get(prefix+"reviewsource") == "" || cfg.get(prefix+"reviewtip") == "" || cfg.get(prefix+"reviewworkspacefinish") != "" {
			return "", fmt.Errorf("could not read review metadata")
		}
	}
	if p.cm == nil {
		return p.beginSession()
	}
	return "", p.cmAdder.writeMaterialize(p.cm, p.cmPlan)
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
		id, p.gitdir, "review/"+p.src, p.fullBase, p.tip)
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

// pinSession arma el commit de rango de la apertura con red y recuerda la
// ref anterior, si la había, para poder restaurarla.
func (p *startPlan) pinSession() error {
	// --offline sólo un corte o una base explícitos fijan el rango de la
	// sesión (start_open_review). --local sí lo fija: offline_mode es 0.
	// Un checkout aislado se reabre con --prepared y también lo fija.
	if !p.managed && p.args.offline && p.pinnedFrom == "" && !p.args.baseSet {
		return nil
	}
	oid, err := p.rangeCommit(false)
	if err != nil {
		return err
	}
	p.sessionOID = oid
	p.sessionRef = "refs/worktree/review-start/session-key/" + blobID(p.format, []byte(p.src))
	old, code, err := gitOut("rev-parse", "--verify", "--quiet", p.sessionRef)
	if err != nil {
		return unsupported{"sesión previa"}
	}
	if code == 0 {
		p.sessionOld = old
	}
	return nil
}

func (p *startPlan) createBranch(ref string) error {
	if p.sessionRef == "" {
		_, err := gitW(nil, "update-ref", "--no-deref", "-m", "branch: Created from "+p.tip, ref, p.tip)
		return err
	}
	script := fmt.Sprintf("create %s %s\n", ref, p.tip)
	if p.sessionOld != "" {
		script += fmt.Sprintf("update %s %s %s\n", p.sessionRef, p.sessionOID, p.sessionOld)
	} else {
		script += fmt.Sprintf("create %s %s\n", p.sessionRef, p.sessionOID)
	}
	if gitStdin(script, "update-ref", "--no-deref", "-m", "branch: Created from "+p.tip, "--stdin") != nil {
		return unsupported{"update-ref"}
	}
	return nil
}

func (p *startPlan) human() (lead []byte, stat, tail string) {
	rb := "review/" + p.src
	rangeDesc := p.rangeDesc
	wtdesc := p.src + " has a walkthrough"
	if p.fromDraft {
		wtdesc = "you have a walkthrough draft for " + p.src
	}
	var b strings.Builder
	switch {
	case p.args.step:
		if !p.args.noWalk && p.content != "" {
			fmt.Fprintf(&b, "note: %s; --step ignores it and reviews commit by commit\n", wtdesc)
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
			fmt.Fprintf(&b, "note: %s, but none of its entries apply to this review range; reviewing the whole diff: %s\n", wtdesc, spaced(p.paths))
			if p.advice && !p.hasDraftFile {
				fmt.Fprintf(&b, "note: to read it in an order of your own instead: git review walkthrough draft%s %s (nothing gets committed)\n", p.draftSuffix, p.src)
			}
		}
		fmt.Fprintf(&b, "%s ready (%s) — the staged diff is the PR; edit, then run git review finish\n", rb, rangeDesc)
		if p.advice && !p.args.noWalk && p.content == "" {
			if p.hasDraftFile {
				fmt.Fprintf(&b, "note: your walkthrough draft for %s is empty, so it gave this review no reading order. Fill it in, or write it again with 'git review walkthrough draft%s %s --force' (nothing gets committed)\n", p.src, p.draftSuffix, p.src)
			} else {
				fmt.Fprintf(&b, "note: %s has no walkthrough. To read it in an order of your own: git review walkthrough draft%s %s (nothing gets committed)\n", p.src, p.draftSuffix, p.src)
			}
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
	cmd := gitCmd(args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}
