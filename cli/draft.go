package main

// draft.go: `git review walkthrough draft` en el caso común.
//
// Cubre el esqueleto (nuevo o actualización) y `draft --build`, con
// --offline, --local, --delta o las refs remotas que ya están en el clon, con
// el rango anclado por --start-prepared o por la ref del borrador
// (prepared.go) y el borrador de una comparación, --compare (wcompare.go). El
// verbo en shell no fetchea: un draft con red lee refs/remotes y, dentro de
// una review abierta con red, la sesión que start ya dejó. init, build y
// guide están en walkthrough.go. Cualquier caso que cambiaría el texto o el
// rango vuelve al shell antes de escribir.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

var (
	draftKeyValue  = regexp.MustCompile(`^>[[:space:]]*[Kk][Ee][Yy][[:space:]]*:|^>[[:space:]]*[Kk][Ee][Yy][[:space:]]+[^[:space:]]`)
	draftMalformed = regexp.MustCompile(`^##[ \t]+([0-9]+|\?)[ \t]*[.)]`)
	draftExactHead = regexp.MustCompile(`^## ([0-9]+|\?)\. .`)
	draftEntryRest = regexp.MustCompile(`^([0-9]+|\?)\. `)
)

type draftArgs struct {
	offline, local, force, toStdout, porcelain, build bool
	from                                              string
	fromSet                                           bool
	branch                                            string
	sub, base                                         string
	baseSet, check, team, del, delta                  bool
	// startPrepared es el token de --start-prepared=<token>: el rango sale de
	// la ref pendiente de un start --prepare (start_read_range en modo draft).
	startPrepared string
	// --compare: dos revisiones (branch y target) o un borrador de
	// comparación (branch). prepared es el token de --prepared=<token>.
	compare                 bool
	target, comparePrepared string
}

type draftResult struct {
	stdout, stderr []byte
	code           int
	wrote          bool
}

// draftStdin es lo que ya se leyó de --from -: si el caso vuelve al shell,
// se lo pasa entero.
var draftStdin []byte

type draftPlan struct {
	a                                                        draftArgs
	gitdir, absGit, top, format, remote, base, branch        string
	srcref, srclabel, tip, baseref, lower, lowerKind, target string
	targetrel, draftflags, genflags, mode, pack, situation   string
	headInReview, fromReview, advice, authorNote, update     bool
	basePinned                                               bool
	files                                                    []string
	kept, added                                              int
	removed                                                  []string
	preamble                                                 string
	merged                                                   []draftEntry
	readonly                                                 string
	// author: init y build, sobre .review/walkthrough.md de la rama actual.
	author, superseded bool
	archivedNote       string
	deltabranch        string
	// --delta: el rango del PR entero (lo que una entrada puede nombrar) y la
	// review activa, si la hay.
	prLower, rb, activeLocal string
	prFiles                  []string
	cfg                      *config
	extra                    map[string]string
	tiplabel                 string
	g                        guides
	// anchored: el rango salió de un manifiesto (--start-prepared o la ref
	// pinada del borrador en --build): cutoff es su --from y rsPrevious la
	// última revisión con la que se preparó.
	anchored           bool
	cutoff, rsPrevious string
	// compare: el borrador de una comparación (compare_mode). acommit y
	// bcommit son los extremos, aSel y bSel los selectores y seed el
	// borrador de rama que se copia si el de la comparación no existe.
	compare                      bool
	acommit, bcommit, aSel, bSel string
	compareRef, comparePack      string
	seed                         string
}

type draftEntry struct {
	key       int
	ord, path string
	had       bool
	body      []string
}

func isWalkDraft(verb string, rest []string) bool {
	if verb != "walkthrough" {
		return false
	}
	_, ok := parseDraft(rest)
	return ok
}

// parseDraft acepta init, build, draft y guide en las formas que el shell
// también acepta. Lo que el shell rechaza con una frase propia (flags
// cruzados, la ayuda) no entra: shellCmd tiene que ver el
// argumento tal cual, llaves y comodines incluidos.
func parseDraft(rest []string) (draftArgs, bool) {
	var a draftArgs
	take := func(pos string) bool {
		if pos == "" || strings.ContainsAny(pos, globChars+`{"'`) {
			return false
		}
		if a.sub == "" {
			a.sub = pos
			return true
		}
		if a.branch == "" {
			a.branch = pos
			return true
		}
		if a.target != "" {
			return false
		}
		a.target = pos
		return true
	}
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if strings.ContainsAny(arg, globChars+`{"'`) {
			return a, false
		}
		if arg == "--" {
			for _, pos := range rest[i+1:] {
				if !take(pos) {
					return a, false
				}
			}
			break
		}
		if strings.HasPrefix(arg, "-") {
			switch {
			case arg == "--offline":
				a.offline = true
			case arg == "--local":
				a.local = true
			case arg == "--force":
				a.force = true
			case arg == "--stdout":
				a.toStdout = true
			case arg == "--porcelain":
				a.porcelain = true
			case arg == "--build":
				a.build = true
			case arg == "--from" || strings.HasPrefix(arg, "--from="):
				if a.fromSet {
					return a, false
				}
				val := strings.TrimPrefix(arg, "--from=")
				if arg == "--from" {
					if i+1 >= len(rest) {
						return a, false
					}
					i++
					val = rest[i]
					if strings.ContainsAny(val, globChars+`{"'`) {
						return a, false
					}
				}
				if val == "" {
					return a, false
				}
				a.from, a.fromSet = val, true
			case arg == "--base" || strings.HasPrefix(arg, "--base="):
				val := strings.TrimPrefix(arg, "--base=")
				if arg == "--base" {
					if i+1 >= len(rest) {
						return a, false
					}
					i++
					val = rest[i]
					if strings.ContainsAny(val, globChars+`{"'`) {
						return a, false
					}
				}
				if val == "" {
					return a, false
				}
				a.base, a.baseSet = val, true
			case arg == "--check":
				a.check = true
			case arg == "--team":
				a.team = true
			case arg == "--delete":
				a.del = true
			case arg == "--delta":
				a.delta = true
			case arg == "--compare":
				a.compare = true
			case strings.HasPrefix(arg, "--prepared="):
				a.comparePrepared = strings.TrimPrefix(arg, "--prepared=")
				if a.comparePrepared == "" {
					return a, false
				}
			case strings.HasPrefix(arg, "--start-prepared="):
				// El shell toma el último. Vacío equivale a no darlo: no entra.
				a.startPrepared = strings.TrimPrefix(arg, "--start-prepared=")
				if a.startPrepared == "" {
					return a, false
				}
			default:
				return a, false
			}
			continue
		}
		if !take(arg) {
			return a, false
		}
	}
	return a, walkArgsOK(a)
}

// walkArgsOK repite las compatibilidades de flags del verbo: lo que el shell
// rechaza no entra a Go, así el shell da su frase.
func walkArgsOK(a draftArgs) bool {
	draft := a.sub == "draft"
	switch a.sub {
	case "init", "build", "draft", "guide":
	default:
		return false
	}
	if a.startPrepared != "" && (!draft || a.compare) {
		return false
	}
	// Las compatibilidades de --compare (compare_mode en el verbo): lo que el
	// shell rechaza no entra.
	if a.compare && (!draft || a.local || a.offline || a.delta || a.baseSet || a.branch == "") {
		return false
	}
	if a.comparePrepared != "" && (!a.compare || a.build || a.target == "") {
		return false
	}
	if !a.compare && a.target != "" {
		return false
	}
	if a.sub == "build" && (a.baseSet || a.force) ||
		a.sub == "init" && (a.check || a.fromSet || a.toStdout && a.force) ||
		!draft && (a.build || a.local || a.offline || a.delta || a.branch != "") ||
		a.sub == "build" && a.toStdout ||
		a.sub == "guide" && (a.toStdout || a.fromSet || a.force || a.check || a.baseSet || a.team && a.del) ||
		a.sub != "guide" && (a.team || a.del) {
		return false
	}
	if draft && (a.check || a.toStdout && (a.build || a.force) || a.fromSet && !a.build ||
		a.baseSet || a.local && a.offline || a.build && a.force && !a.fromSet) {
		return false
	}
	return true
}

func draftVerb(rest []string) (draftResult, error) {
	a, ok := parseDraft(rest)
	if !ok {
		return draftResult{}, unsupported{"argumentos"}
	}
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
		"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE",
		"GIT_REVIEW_MANAGED_CHECKOUT", "GIT_REVIEW_LAUNCH_SOURCE", "GIT_REVIEW_LAUNCH_BASE"} {
		if _, set := os.LookupEnv(v); set {
			return draftResult{}, unsupported{"variable " + v}
		}
	}
	out, code, err := git("rev-parse", "--git-dir", "--absolute-git-dir", "--show-toplevel",
		"--show-object-format", "--symbolic-full-name", "HEAD")
	if err != nil {
		return draftResult{}, err
	}
	if code != 0 {
		if _, c2, e2 := git("rev-parse", "--git-dir"); e2 != nil || c2 != 0 {
			return draftFail("not a git repository")
		}
		return draftResult{}, unsupported{"rev-parse"}
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 5 || lines[0] == "" {
		return draftResult{}, unsupported{"rev-parse inesperado"}
	}
	p := &draftPlan{a: a, gitdir: lines[0], absGit: lines[1], top: lines[2], format: lines[3]}
	if p.format != "sha1" && p.format != "sha256" {
		return draftResult{}, unsupported{"formato de objetos " + p.format}
	}
	if _, err := os.Lstat(p.gitdir + "/review-checkout-origin"); err == nil {
		return draftResult{}, unsupported{"checkout aislado"}
	}
	head := lines[4]
	short := ""
	if name, ok := strings.CutPrefix(head, "refs/heads/"); ok {
		short = name
		p.headInReview = strings.HasPrefix(name, "review/")
	}
	cfg, extra, err := loadConfigWith(abortConfigRE)
	if err != nil {
		return draftResult{}, err
	}
	p.advice = adviceOn(extra)
	p.base, _ = lookupAny(cfg, extra, "reviewworkflow.base")
	p.remote, _ = lookupAny(cfg, extra, "reviewworkflow.remote")
	if p.remote == "" {
		p.remote = "origin"
	}
	if a.sub == "guide" {
		return p.guideVerb()
	}
	if err := p.loadGuides(); err != nil {
		return draftResult{}, err
	}
	if a.sub != "draft" {
		return p.authorVerb()
	}
	p.branch = a.branch
	p.mode = draftMode(a.delta, a.local, a.offline)
	p.cfg, p.extra = cfg, extra
	if a.startPrepared != "" && p.headInReview {
		// Dentro de una review la base y el rango dependen de la sesión.
		return draftResult{}, unsupported{"--start-prepared dentro de una review"}
	}
	if !a.compare {
		if res, err := drafted(p.insideReview(cfg, extra, short)); err != nil || res.code != 0 {
			return res, err
		}
	}
	if p.compare || a.compare {
		if res, err := drafted(p.compareRange()); err != nil || res.code != 0 {
			return res, err
		}
	} else {
		if p.branch == "" {
			p.branch = short
		}
		if p.branch == "" {
			return draftFail("no branch given and HEAD is detached; name the branch to draft for")
		}
		if res, err := drafted(p.refs()); err != nil || res.code != 0 {
			return res, err
		}
		if res, err := drafted(p.rangeOf()); err != nil || res.code != 0 {
			return res, err
		}
	}
	if res, err := drafted(p.paths()); err != nil || res.code != 0 {
		return res, err
	}
	if err := p.locate(); err != nil {
		return draftResult{}, err
	}
	if p.a.build {
		return p.build()
	}
	if p.advice {
		_, c, e := git("cat-file", "-e", p.tip+":.review/walkthrough.md")
		if e != nil {
			return draftResult{}, e
		}
		p.authorNote = c == 0
	}
	if err := p.sideFiles(cfg, extra); err != nil {
		return draftResult{}, err
	}
	if err := p.loadPrevious(); err != nil {
		return draftResult{}, err
	}
	if err := p.prepareBullet(); err != nil {
		return draftResult{}, err
	}
	body := p.skeleton()
	side := p.skeletonSide()
	if p.a.toStdout {
		return draftResult{stdout: body, stderr: side}, nil
	}
	res, err := p.deliver(body, nil)
	if err != nil || res.code != 0 {
		return res, err
	}
	res.stdout = p.skeletonSummary()
	res.stderr = side
	return res, nil
}

func lookupAny(c *config, extra map[string]string, key string) (string, bool) {
	if v, ok := c.lookup(key); ok {
		return v, true
	}
	if v, ok := extra[key]; ok && v != "\x00novalue" {
		return v, true
	}
	return "", false
}

func draftMode(delta, local, offline bool) string {
	d, dl, off := "0", "0", "0"
	if delta {
		d = "1"
	}
	if local || offline {
		dl = "1"
	}
	if offline {
		off = "1"
	}
	return d + dl + off
}

func draftFail(msg string) (draftResult, error) {
	return draftResult{stderr: []byte("error: " + msg + "\n"), code: 1}, nil
}

// drafted convierte un die ya cubierto en salida de Go. Cualquier otro error
// sigue siendo un respaldo: el shell no se reejecuta si ya imprimimos el texto.
func drafted(err error) (draftResult, error) {
	if err == nil {
		return draftResult{}, nil
	}
	var s stopMsg
	if errors.As(err, &s) {
		return draftFail(string(s))
	}
	if errors.Is(err, errStop) {
		return draftFail("no base set; run: git config reviewworkflow.base <branch>")
	}
	return draftResult{}, err
}

func (p *draftPlan) insideReview(cfg *config, extra map[string]string, short string) error {
	if !p.headInReview {
		return nil
	}
	rb := short
	active, _ := lookupAny(cfg, extra, "branch."+rb+".reviewdraft")
	if active == "" {
		active, _ = lookupAny(cfg, extra, "branch."+rb+".reviewsource")
	}
	p.readonly, _ = lookupAny(cfg, extra, "branch."+rb+".reviewreadonly")
	local := "0"
	if v, ok := lookupAny(cfg, extra, "branch."+rb+".reviewlocal"); ok {
		local = v
	}
	p.rb, p.activeLocal = rb, local
	draftLocal := "0"
	if p.a.local || p.a.offline {
		draftLocal = "1"
	}
	if p.branch == "" && strings.HasPrefix(active, "compare/") {
		path, err := draftFile(p.gitdir+"/review-walkthrough", active)
		if err != nil {
			return unsupported{"borrador de compare"}
		}
		if isRegular(path) {
			// El verbo pasa a --compare con el borrador de la review activa.
			if p.a.local || p.a.offline || p.a.delta {
				return draftStop("--compare cannot be combined with --local, --offline, --delta or --base")
			}
			p.compare = true
			p.branch = active
			return nil
		}
	}
	if p.branch == "" {
		p.branch = active
		if p.branch != "" {
			p.fromReview = true
		}
	} else if p.branch == active && p.readonly != "1" && local == draftLocal {
		p.fromReview = true
	}
	if !p.fromReview {
		return nil
	}
	if v, ok := lookupAny(cfg, extra, "branch."+rb+".reviewrangefrom"); ok && v != "" {
		p.pack = "cutoff" // se resuelve en matchSession; marca el corte hasta que la sesión lo borre
	}
	if p.readonly == "1" {
		_, c1, e1 := git("rev-parse", "--verify", "--quiet", "refs/heads/"+p.branch)
		_, c2, e2 := git("rev-parse", "--verify", "--quiet", "refs/remotes/"+p.remote+"/"+p.branch)
		if e1 != nil || e2 != nil {
			return unsupported{"refs de la review"}
		}
		if c1 != 0 && c2 != 0 {
			return draftStop("this review compares " + p.branch + ", which is not a branch; a walkthrough draft belongs to one, so name it: git review walkthrough draft <branch>")
		}
	}
	if p.readonly != "1" {
		if v, ok := lookupAny(cfg, extra, "branch."+rb+".reviewbase"); ok {
			p.base = v
		}
	}
	if err := p.matchSession(cfg, extra, rb); err != nil {
		return err
	}
	// Sin sesión, reviewbasecommit pisa el lookup del nombre. Con sesión, la
	// base es el oid del manifiesto y este valor no entra.
	if p.fromReview && !p.basePinned {
		if v, ok := lookupAny(cfg, extra, "branch."+rb+".reviewbasecommit"); ok {
			p.baseref = v
			p.basePinned = true
		}
	}
	return nil
}

// matchSession es el tramo de start_read_range que draft usa dentro de una
// review: si la identidad y la punta coinciden, el borrador publica el oid
// de la sesión y, si el manifiesto trae un from, ese corte. Si el manifiesto
// moriría, al shell.
func (p *draftPlan) matchSession(cfg *config, extra map[string]string, rb string) error {
	cutoff := ""
	if p.pack == "cutoff" {
		cutoff, _ = lookupAny(cfg, extra, "branch."+rb+".reviewrangefrom")
		p.pack = ""
	}
	if v, ok := lookupAny(cfg, extra, "branch."+rb+".reviewtip"); ok && v != "" {
		p.srcref = v
	}
	src := strings.TrimPrefix(rb, "review/")
	ref := "refs/worktree/review-start/session-key/" + blobID(p.format, []byte(src))
	oid, code, err := gitOut("rev-parse", "--verify", "--quiet", ref)
	if err != nil {
		return unsupported{"sesión"}
	}
	if code != 0 {
		ref = "refs/worktree/review-start/session/" + src
		oid, code, err = gitOut("rev-parse", "--verify", "--quiet", ref)
		if err != nil {
			return unsupported{"sesión"}
		}
		if code != 0 {
			return p.keepCutoff(cutoff)
		}
	}
	body, code, err := gitOut("--no-replace-objects", "log", "-1", "--encoding=none", "--format=%B", oid, "--")
	if err != nil || code != 0 {
		return unsupported{"log de sesión"}
	}
	subject, _, _ := strings.Cut(body, "\n")
	fields := strings.Fields(subject)
	ident := rangeIdentity(p.format, p.remote, p.branch, p.base, "", p.mode)
	if len(fields) < 6 || fields[0] != ident {
		return p.keepCutoff(cutoff)
	}
	if fields[1] != "local" && fields[1] != "remote" {
		return unsupported{"etiqueta de sesión"}
	}
	tip, from := fields[2], undash(fields[5])
	for _, c := range []string{tip, orElse(undash(fields[3]), tip), orElse(from, tip)} {
		if !hexObject(c, len(oid)) {
			return unsupported{"commit de sesión"}
		}
	}
	// Como el shell: si la punta no es la de la review, el corte de la
	// config se queda y el de la sesión no entra. Si coincide, el from del
	// manifiesto (start --from) reemplaza a reviewrangefrom, aunque esté vacío.
	if tip != p.srcref {
		return p.keepCutoff(cutoff)
	}
	p.pack = oid
	p.baseref = undash(fields[3])
	p.basePinned = true
	p.cutoff = from
	return nil
}

func (p *draftPlan) keepCutoff(cutoff string) error {
	if cutoff != "" {
		return unsupported{"el rango tiene un corte"}
	}
	return nil
}

func undash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

func orElse(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

func hexObject(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func rangeIdentity(format, remote, branch, base, from, mode string) string {
	return blobID(format, []byte(remote+"\n"+branch+"\n"+base+"\n"+from+"\n"+mode+"\n"))
}

func (p *draftPlan) refs() error {
	if p.a.offline {
		p.draftflags, p.genflags = " --offline", "--offline"
	} else if p.a.local {
		p.draftflags, p.genflags = " --local", "--local"
	}
	if p.a.delta {
		p.draftflags += " --delta"
		p.genflags = strings.TrimPrefix(p.genflags+" --delta", " ")
		p.deltabranch = p.branch
	}
	if p.genflags == "" {
		p.genflags = "(defaults)"
	}
	if p.srcref == "" {
		if p.a.local || p.a.offline {
			p.srcref = "refs/heads/" + p.branch
			p.srclabel = p.branch
		} else {
			p.srcref = "refs/remotes/" + p.remote + "/" + p.branch
			p.srclabel = p.remote + "/" + p.branch
		}
	} else if p.a.local || p.a.offline {
		p.srclabel = p.branch
	} else {
		p.srclabel = p.remote + "/" + p.branch
	}
	p.tiplabel = p.srclabel
	// El rango anclado: el de un start --prepare, o, en --build fuera de la
	// review, el que el borrador ya pinó (start_find_draft_ref).
	if p.a.startPrepared != "" {
		if !hexObject(p.a.startPrepared, 40) && !hexObject(p.a.startPrepared, 64) {
			return draftStop("invalid prepared review token")
		}
		if err := p.readRange("refs/worktree/review-start/pending/"+p.a.startPrepared, true); err != nil {
			return err
		}
	} else if p.a.build && !p.fromReview {
		ref, err := findDraftRef(p.format, p.branch)
		if err != nil {
			return err
		}
		if ref != "" {
			if err := p.readRange(ref, false); err != nil {
				return err
			}
		}
	}
	if p.anchored {
		if p.base == "" && p.cutoff == "" && !p.a.delta {
			return draftStop("no base set; run: git config reviewworkflow.base <branch>")
		}
		return nil
	}
	if p.base == "" && p.pack == "" && !p.a.delta {
		return errStop
	}
	return nil
}

// errStop marca el die de "no base", que tiene que salir después de saber
// que la sesión no aportó un corte. Se distingue de unsupported.
var errStop = errors.New("stop")

func (p *draftPlan) rangeOf() error {
	if p.base == "" && p.cutoff == "" && !p.a.delta {
		return draftStop("no base set; run: git config reviewworkflow.base <branch>")
	}
	tip, code, err := gitOut("rev-parse", "--verify", "--quiet", p.srcref+"^{commit}")
	if err != nil {
		return unsupported{"punta"}
	}
	if code != 0 || tip == "" {
		return draftStop(p.srclabel + " not found")
	}
	p.tip = tip
	if !p.basePinned && p.base != "" {
		ns := "refs/remotes/" + p.remote
		if p.a.offline {
			ns = "refs/heads"
		}
		base, c, e := gitOut("rev-parse", "--verify", "--quiet", ns+"/"+p.base+"^{commit}")
		if e != nil {
			return unsupported{"base"}
		}
		if c != 0 {
			base, c, e = gitOut("rev-parse", "--verify", "--quiet", p.base+"^{commit}")
			if e != nil {
				return unsupported{"base"}
			}
			if c != 0 {
				base = ""
			}
		}
		p.baseref = base
	}
	if p.a.delta {
		if err := p.deltaRange(); err != nil {
			return err
		}
	} else if p.cutoff != "" {
		// El corte del manifiesto: el límite pliega la base como
		// resolve_lower_bound y el PR entero es el merge-base.
		lower, err := resolveLowerBound(p.cutoff, p.baseref, p.tip)
		if err != nil {
			return err
		}
		p.lower, p.prLower = lower, lower
		if p.baseref != "" {
			mb, code, err := gitOut("merge-base", p.baseref, p.tip)
			if err != nil {
				return unsupported{"merge-base"}
			}
			if code == 0 && mb != "" {
				p.prLower = mb
			}
		}
	} else {
		if p.baseref == "" {
			return draftStop("base " + p.base + " not found")
		}
		start, code, err := gitOut("merge-base", p.baseref, p.tip)
		if err != nil || code != 0 {
			// git escribe fatal en stderr: lo reproduce el shell.
			return unsupported{"merge-base"}
		}
		if start == p.tip {
			return draftStop("no changes vs " + p.base + "; nothing to walk through")
		}
		// start es el merge-base, así que resolve_lower_bound no pliega.
		p.lower = start
		p.prLower = start
	}
	kind, code, err := gitOut("cat-file", "-t", p.lower)
	if err != nil {
		return unsupported{"tipo del límite"}
	}
	if code != 0 || kind == "" {
		kind = "unknown"
	}
	p.lowerKind = kind
	return nil
}

func draftStop(msg string) error { return stopMsg(msg) }

type stopMsg string

func (s stopMsg) Error() string { return string(s) }

func (p *draftPlan) paths() error {
	list, err := annotatable(p.lower, p.tip)
	if err != nil {
		return err
	}
	// Sólo el esqueleto muere sin archivos: --build sigue y el chequeo de
	// deriva nombra cada entrada como ajena al PR.
	if len(list) == 0 && !p.a.build && p.a.sub != "build" {
		return draftStop("no changed files vs " + p.base + " to list")
	}
	p.files = list
	p.prFiles = list
	if p.prLower != "" && p.prLower != p.lower {
		if p.prFiles, err = annotatable(p.prLower, p.tip); err != nil {
			return err
		}
	}
	p.situation = "base"
	if p.author {
		p.situation = "init"
	} else if p.headInReview {
		p.situation = "review"
	}
	return nil
}

func annotatable(lower, tip string) ([]string, error) {
	paths, ok := rangePaths(lower, tip)
	if !ok {
		return nil, unsupported{"diff"}
	}
	var out []string
	for _, path := range paths {
		if strings.HasPrefix(path, ".review/") {
			continue
		}
		if needsQuote(path) || strings.HasPrefix(path, `"`) {
			return nil, unsupported{"ruta citada"}
		}
		out = append(out, path)
	}
	return out, nil
}

func (p *draftPlan) locate() error {
	path, err := draftFile(p.gitdir+"/review-walkthrough", p.branch)
	if err != nil {
		return err
	}
	p.target = path
	rel := path
	prefix := p.gitdir + "/"
	if strings.HasPrefix(path, prefix) {
		rel = path[len(prefix):]
	}
	p.targetrel = "$GIT_DIR/" + rel
	return nil
}

// sideFiles prepara la nota del borrador archivado (walk_saved_draft_path):
// con el consejo prendido, si una review pausada todavía lo reclama o si
// quedó de una que ya no existe.
func (p *draftPlan) sideFiles(cfg *config, extra map[string]string) error {
	if !p.advice {
		return nil
	}
	saved, err := draftFile(p.gitdir+"/review-saved-walkthrough", p.branch)
	if err != nil {
		return err
	}
	if !isRegular(saved) {
		return nil
	}
	claimed, err := savedDraftClaimed(cfg, extra, p.branch)
	if err != nil {
		return err
	}
	if claimed {
		p.archivedNote = "note: a paused review of " + p.branch + " carries a walkthrough draft of its own; git review continue will not resume over this one until one of the two is gone.\n"
	} else {
		p.archivedNote = "note: an archived walkthrough draft for " + p.branch + " is left over from a review that no longer exists; discard it with git review forget --draft --all, or the next git review save will replace it with this one.\n"
	}
	return nil
}

// savedDraftClaimed es walk_saved_draft_claims | cut -f1 | grep -Fxq: alguna
// review-saved/* con el borrador archivado (reviewdraftfiled vacío o 1) cuyo
// nombre de borrador es branch.
func savedDraftClaimed(cfg *config, extra map[string]string, branch string) (bool, error) {
	out, code, err := gitOut("for-each-ref", "--format=%(refname:short)", "refs/heads/review-saved/")
	if err != nil || code != 0 {
		return false, unsupported{"for-each-ref de review-saved"}
	}
	for _, rb := range strings.Split(out, "\n") {
		if rb == "" {
			continue
		}
		if v, _ := lookupAny(cfg, extra, "branch."+rb+".reviewdraftfiled"); v != "" && v != "1" {
			continue
		}
		name, _ := lookupAny(cfg, extra, "branch."+rb+".reviewdraft")
		if name == "" {
			name, _ = lookupAny(cfg, extra, "branch."+rb+".reviewsource")
		}
		if name == branch {
			return true, nil
		}
	}
	return false, nil
}

func (p *draftPlan) loadPrevious() error {
	previous := p.target
	if p.seed != "" {
		previous = p.seed
	}
	if p.a.force || p.superseded || !isRegular(previous) {
		p.kept, p.added = 0, len(p.files)
		return nil
	}
	raw, err := os.ReadFile(previous)
	if err != nil {
		return unsupported{"borrador ilegible"}
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return unsupported{"borrador con NUL"}
	}
	content := normalize(raw)
	merged, removed, pre, kept, added, err := reconcile(content, p.files, p.prFiles)
	if err != nil {
		return err
	}
	p.update = true
	p.merged, p.removed, p.preamble = merged, removed, pre
	p.kept, p.added = kept, added
	return nil
}

func (p *draftPlan) skeletonSummary() []byte {
	if p.update {
		if p.a.porcelain {
			return []byte(fmt.Sprintf("merged\t%d\t%d\t%d\n", p.kept, p.added, len(p.removed)))
		}
		next := "no new entries to fill in; run git review walkthrough draft --build" + p.draftflags + " " + p.branch + " when you are ready"
		if p.added > 0 {
			next = "fill in the new entries, then run git review walkthrough draft --build" + p.draftflags + " " + p.branch
		}
		line := fmt.Sprintf("updated %s: %d kept, %d added, %d dropped%s\n",
			p.targetrel, p.kept, p.added, len(p.removed), adviceSuffix(p.advice, "; "+next))
		return []byte(line)
	}
	if p.a.porcelain {
		return []byte(fmt.Sprintf("merged\t0\t%d\t0\n", len(p.files)))
	}
	suffix := adviceSuffix(p.advice, "; fill in the order and why, then run git review walkthrough draft --build"+p.draftflags+" "+p.branch)
	return []byte(fmt.Sprintf("wrote %s with %d file(s) from %s%s\n", p.targetrel, len(p.files), p.srclabel, suffix))
}

func adviceSuffix(on bool, s string) string {
	if on {
		return s
	}
	return ""
}

// skeletonSide son las notas del esqueleto de draft, en el orden del shell.
func (p *draftPlan) skeletonSide() []byte {
	var b strings.Builder
	b.WriteString(p.droppedNote())
	if p.authorNote {
		fmt.Fprintf(&b, "note: %s already carries a walkthrough from its author; your draft takes precedence over it while it exists. Delete it to go back to theirs.\n", p.branch)
	}
	b.WriteString(p.archivedNote)
	b.WriteString(p.guideNote())
	return []byte(b.String())
}

const noGuideNote = "note: no authoring guide. Create one with:\n" +
	"        git review walkthrough guide         (yours, outside the work tree)\n" +
	"        git review walkthrough guide --team  (this repository, committed)\n"

func (p *draftPlan) skeleton() []byte {
	var b strings.Builder
	b.WriteString("# Walkthrough\n\n")
	b.WriteString(p.promptBlock())
	b.WriteByte('\n')
	if p.update {
		b.WriteString("<!-- Update the reading order for this PR. Entries that already carry\n")
		b.WriteString("     a number and a why are FINISHED: leave them exactly as they are,\n")
		b.WriteString("     prose included. Only the \"## ?.\" entries below are yours to fill\n")
		b.WriteString("     in -- they are files the PR did not touch when this was last\n")
		b.WriteString("     written. Do not add, remove, or reorder entries, and do not move\n")
		b.WriteString("     any line.\n\n")
		b.WriteString("     If an existing why no longer describes what its file now does,\n")
		b.WriteString("     rewrite that one why. Nothing else.\n\n")
	} else {
		b.WriteString("<!-- Author the reading order for this PR. The entries below are\n")
		b.WriteString("     PLACEHOLDERS. Edit them in place: do not add, remove, or reorder\n")
		b.WriteString("     entries, and do not move any line -- keep every file exactly where\n")
		b.WriteString("     it is, and keep all of them.\n\n")
	}
	b.WriteString("       * \"## ?. <file>\": replace only the \"?\" with a reading position\n")
	b.WriteString("         (1, 2, 3, ...). build orders the files by these numbers and\n")
	b.WriteString("         renumbers them 1..N, so you never reorder the lines yourself.\n")
	b.WriteString("       * The why placeholder beneath each file is an HTML comment line.\n")
	b.WriteString("         DELETE that whole comment (opening and closing markers\n")
	b.WriteString("         included) and write a plain-text note on what to look at and\n")
	b.WriteString("         why in its place. Leaving the comment there, even with text\n")
	b.WriteString("         inside it, counts as unfilled and build will reject it.\n")
	b.WriteString("       * Mark the essential entries: on the few files that carry the\n")
	b.WriteString("         change -- the ones a reviewer must not skim -- add a line\n")
	b.WriteString("         reading exactly \"> key\" as the FIRST line of the why. It takes\n")
	b.WriteString("         no value; the why says the rest. Leave every other entry\n")
	b.WriteString("         unmarked: the marker is only useful while it stays selective,\n")
	b.WriteString("         so mark a handful, not half the PR. Generated files, lockfiles,\n")
	b.WriteString("         mechanical renames and the like are exactly what stays unmarked.\n")
	if p.update {
		b.WriteString("       * The \"## Heads-up\" section below is carried over as it was.\n")
		b.WriteString("         Change it only if what is delicate about this PR changed.\n")
	} else {
		b.WriteString("       * Fill in the \"## Heads-up\" section below with what a reviewer\n")
		b.WriteString("         should keep in mind before opening a single file.\n")
	}
	b.WriteString(p.guideBullet())
	if p.author {
		b.WriteString("     Note: this walkthrough is built from committed history, over the range\n")
		b.WriteString("     named at the top of this file. Commit the PR before authoring it --\n")
		b.WriteString("     with uncommitted changes you may be annotating incomplete work, and\n")
		b.WriteString("     build will not see those files. Commit them first; never push\n")
		b.WriteString("     automatically.\n\n")
		if p.a.toStdout {
			b.WriteString("     Then validate and install what you wrote with:\n")
			b.WriteString("       git review walkthrough build --from <file>\n")
			b.WriteString("     (or --from - to read it from standard input) -->\n\n")
		} else {
			b.WriteString("     Then validate and write with:  git review walkthrough build -->\n\n")
		}
		p.skeletonTail(&b)
		return []byte(b.String())
	}
	fmt.Fprintf(&b, "     Note: this walkthrough is built from the committed history of\n")
	fmt.Fprintf(&b, "     %s, over the range named at the top of this file and\n", p.srclabel)
	b.WriteString("     never from your working tree -- the edits you make while reviewing\n")
	b.WriteString("     are invisible here, and nothing you write in this file is\n")
	b.WriteString("     ever staged or committed.\n\n")
	if p.a.toStdout {
		fmt.Fprintf(&b, "     Then validate and install what you wrote with:\n")
		fmt.Fprintf(&b, "       git review walkthrough draft --build --from <file>%s %s\n", p.draftflags, p.branch)
		b.WriteString("     (or --from - to read it from standard input) -->\n\n")
	} else {
		fmt.Fprintf(&b, "     Then validate and write with:  git review walkthrough draft --build%s %s -->\n\n", p.draftflags, p.branch)
	}
	p.skeletonTail(&b)
	return []byte(b.String())
}

// skeletonTail: el preámbulo y las entradas, reconciliados o en blanco.
func (p *draftPlan) skeletonTail(b *strings.Builder) {
	if p.update {
		if p.preamble != "" {
			b.WriteString(p.preamble)
			b.WriteString("\n\n")
		}
		for _, e := range p.merged {
			fmt.Fprintf(b, "## %s. %s\n", e.ord, e.path)
			if e.had {
				for _, line := range trimBlank(e.body) {
					b.WriteString(line)
					b.WriteByte('\n')
				}
			} else {
				b.WriteString("<!-- why: -->\n")
			}
			b.WriteByte('\n')
		}
	} else {
		b.WriteString("## Heads-up\n\n")
		b.WriteString("<!-- heads-up: the delicate parts of this PR, in a few lines -- the\n")
		b.WriteString("     invariants it can break, the subtle or risky bits, anything that\n")
		b.WriteString("     looks fine in isolation but is not, and what to be suspicious of.\n")
		b.WriteString("     This is read once, before the first file. DELETE this whole comment\n")
		b.WriteString("     (opening and closing markers included) and write it as plain text.\n")
		b.WriteString("     If nothing here is delicate, delete the \"## Heads-up\" heading too --\n")
		b.WriteString("     an empty section is worse than none. Leaving the comment, even with\n")
		b.WriteString("     text inside it, counts as unfilled and build will reject it. -->\n\n")
		for _, f := range p.files {
			fmt.Fprintf(b, "## ?. %s\n<!-- why: -->\n\n", f)
		}
	}
}

func (p *draftPlan) promptBlock() string {
	var b strings.Builder
	b.WriteString("<!-- git-review-range: what this reading order covers, and how to see it.\n")
	b.WriteString("     This block is for whoever fills the walkthrough in (usually an agent).\n")
	b.WriteString("     It is kept when the file is rebuilt, it is never shown to the reviewer,\n")
	b.WriteString("     and it does not render on the PR. Nothing here is run for you.\n\n")
	b.WriteString("     Range under review, resolved when this skeleton was written:\n")
	fmt.Fprintf(&b, "       tip   %s  (%s)\n", p.tip, p.tiplabel)
	fmt.Fprintf(&b, "       base  %s  (%s)\n\n", p.lower, p.lowerKind)
	fmt.Fprintf(&b, "     Generated with: %s\n\n", p.genflags)
	if p.compare {
		// compare_emit_draft_context
		fmt.Fprintf(&b, "     compare-base %s\n     compare-target %s\n", p.acommit, p.bcommit)
		fmt.Fprintf(&b, "     compare-from %s\n", encodeSelector(p.aSel))
		fmt.Fprintf(&b, "     compare-to %s\n\n", encodeSelector(p.bSel))
	}
	if p.deltabranch != "" {
		b.WriteString("     This is an incremental range: it covers only what was added since your\n")
		fmt.Fprintf(&b, "     previous review of %s, not the whole PR.\n\n", p.deltabranch)
	}
	switch p.situation {
	case "init":
		b.WriteString("     You are standing on the PR branch: your working tree has the PR, plus\n")
		b.WriteString("     anything you have not committed. This walkthrough covers committed\n")
		b.WriteString("     history only.\n\n")
	case "review":
		b.WriteString("     You are inside an active review: your working tree carries PR content\n")
		b.WriteString("     plus the reviewer's own edits, and how much of the PR depends on the\n")
		b.WriteString("     review mode.\n\n")
	default:
		b.WriteString("     You are standing on the base branch: the files listed below exist in\n")
		b.WriteString("     your working tree with their PRE-PR content. Reading them there gives\n")
		b.WriteString("     you the old code.\n\n")
	}
	b.WriteString("     Write the reading order over the range above, not over what your working\n")
	b.WriteString("     tree happens to contain. Use the commands below to see the real content.\n\n")
	b.WriteString("     For any file <path> listed below:\n")
	b.WriteString("       the change the PR makes to it\n")
	fmt.Fprintf(&b, "         git diff %s %s -- <path>\n", p.lower, p.tip)
	b.WriteString("       its content after the PR\n")
	fmt.Fprintf(&b, "         git show %s:<path>\n", p.tip)
	b.WriteString("       its content before the PR\n")
	fmt.Fprintf(&b, "         git show %s:<path>\n", p.lower)
	b.WriteString("       every file in the range, again\n")
	fmt.Fprintf(&b, "         git diff --name-only %s %s\n", p.lower, p.tip)
	b.WriteString("     A file the PR deletes has no \"after\" content: git show will fail on it,\n")
	b.WriteString("     and that failure is the answer.\n")
	b.WriteString("-->\n")
	return b.String()
}

func trimBlank(lines []string) []string {
	s, e := 0, len(lines)-1
	for s <= e && strings.Trim(lines[s], " \t") == "" {
		s++
	}
	for e >= s && strings.Trim(lines[e], " \t") == "" {
		e--
	}
	if s > e {
		return nil
	}
	return lines[s : e+1]
}

// reconcile es la pasada única del awk de actualización: lo que sigue en el
// rango conserva número y cuerpo, lo nuevo entra como "## ?." y lo que el PR
// ya no toca se nombra. El orden es el de `LC_ALL=C sort -k2,2n`, estable.
func reconcile(content string, files, prFiles []string) (merged []draftEntry, removed []string, preamble string, kept, added int, err error) {
	in := map[string]bool{}
	for _, f := range files {
		in[f] = true
	}
	inPR := map[string]bool{}
	for _, f := range prFiles {
		inPR[f] = true
	}
	var items []draftEntry
	bodies := map[string][]string{}
	seen := map[string]bool{}
	covered := map[string]bool{}
	cur := ""
	for _, line := range docLines(content) {
		if strings.HasPrefix(line, "## ") {
			ord, path, ok, huge := headingOf(line)
			if huge {
				return nil, nil, "", 0, 0, unsupported{"número de entrada enorme"}
			}
			if !ok || path == "" {
				cur = ""
				continue
			}
			// Un encabezado repetido no entra al plan, pero su cuerpo se suma
			// al de la primera copia: es lo que hace el awk que emite.
			cur = path
			if seen[path] {
				continue
			}
			seen[path] = true
			// Con --delta, una entrada del PR fuera del rango se conserva sin
			// cubrir nada: no es de esta corrida tirarla.
			if in[path] || inPR[path] {
				key := 1000000
				if ord != "?" {
					n, _ := strconv.Atoi(ord)
					key = n
				}
				items = append(items, draftEntry{key: key, ord: ord, path: path, had: true})
				if in[path] {
					covered[path] = true
				}
			} else {
				removed = append(removed, path)
			}
			continue
		}
		if cur != "" {
			bodies[cur] = append(bodies[cur], line)
		}
	}
	for i, f := range files {
		if covered[f] {
			continue
		}
		items = append(items, draftEntry{key: 2000000 + i + 1, ord: "?", path: f})
	}
	for i := range items {
		if items[i].had {
			items[i].body = bodies[items[i].path]
			kept++
		} else {
			added++
		}
	}
	// `sort -k2,2n` no es estable: dos claves iguales se ordenan por la línea
	// entera del plan («K<tab>clave<tab>número<tab>ruta», o «A…»).
	line := func(e draftEntry) string {
		class, key := "A", strconv.Itoa(e.key)
		if e.had {
			class, key = "K", e.ord
			if e.ord == "?" {
				key = "1000000"
			}
		}
		return class + "\t" + key + "\t" + e.ord + "\t" + e.path
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].key != items[j].key {
			return items[i].key < items[j].key
		}
		return line(items[i]) < line(items[j])
	})
	return items, removed, updatePreamble(stripPrompt(content)), kept, added, nil
}

func headingOf(line string) (ord, path string, ok, huge bool) {
	rest, found := strings.CutPrefix(line, "## ")
	if !found {
		return
	}
	if strings.HasPrefix(rest, "?. ") {
		return "?", trimTrailingBlank(rest[len("?. "):]), true, false
	}
	m := numberedHeader.FindString(rest)
	if m == "" {
		return
	}
	digits := m[:len(m)-2]
	if len(digits) > 15 {
		return "", "", false, true
	}
	return digits, trimTrailingBlank(rest[len(m):]), true, false
}

func stripPrompt(content string) string {
	var out []string
	done, skip, seen := false, false, false
	for _, line := range docLines(content) {
		if !done && strings.HasPrefix(line, "## ") {
			rest := line[3:]
			if draftEntryRest.MatchString(rest) {
				done = true
			}
		}
		if skip {
			if strings.Contains(line, "-->") {
				skip = false
			}
			continue
		}
		if !done && !seen && strings.HasPrefix(line, "<!-- git-review-range:") {
			seen = true
			if !strings.Contains(line, "-->") {
				skip = true
			}
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func updatePreamble(content string) string {
	lines := docLines(content)
	var buf []string
	for i, line := range lines {
		if i == 0 && line == "# Walkthrough" {
			continue
		}
		if strings.HasPrefix(line, "## ") && draftEntryRest.MatchString(line[3:]) {
			break
		}
		buf = append(buf, line)
	}
	buf = trimBlank(buf)
	if len(buf) == 0 {
		return ""
	}
	return strings.Join(buf, "\n")
}

func (p *draftPlan) build() (draftResult, error) {
	// --build dentro de una review sin sesión crea un commit con la fecha de
	// ahora. No es reproducible: lo escribe el shell.
	if p.fromReview && p.readonly != "1" && p.pack == "" {
		return draftResult{}, unsupported{"--build crearía un commit fechado"}
	}
	if exists, err := targetExists(p.target); err != nil {
		return draftResult{}, err
	} else if p.a.fromSet {
		if exists && !p.a.force {
			return draftFail(p.targetrel + " already exists; pass --force to overwrite")
		}
	} else if !exists {
		return draftFail("no draft for " + p.branch + "; run git review walkthrough draft" + p.draftflags + " " + p.branch + " first")
	} else if !isRegular(p.target) {
		return draftResult{}, unsupported{"el borrador no es un archivo"}
	}
	content, label, res, err := p.readSource()
	if err != nil || res.code != 0 {
		return res, err
	}
	fail, notes, built, err := p.validate(content, label)
	if err != nil || fail.code != 0 {
		return fail, err
	}
	if p.a.toStdout {
		return draftResult{}, unsupported{"stdout"}
	}
	res, err = p.deliver(built, notes)
	if err != nil || res.code != 0 {
		return res, err
	}
	res.stdout = []byte(p.builtLine(content))
	res.stderr = []byte(p.guideNote())
	return res, nil
}

func targetExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, unsupported{"stat del borrador"}
}

func (p *draftPlan) readSource() (string, string, draftResult, error) {
	if !p.a.fromSet {
		raw, err := os.ReadFile(p.target)
		if err != nil {
			return "", "", draftResult{}, unsupported{"borrador ilegible"}
		}
		if bytes.IndexByte(raw, 0) >= 0 {
			return "", "", draftResult{}, unsupported{"borrador con NUL"}
		}
		return normalize(raw), "", draftResult{}, nil
	}
	if p.a.from == "-" {
		if stdinTTY() {
			res, err := draftFail("--from - reads the draft from standard input; redirect a file into it (git review walkthrough draft --build --from - " + p.branch + " < order.md) or pass --from <file>")
			return "", "", res, err
		}
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", "", draftResult{}, unsupported{"stdin"}
		}
		// Si después vuelve al shell, se la pasa entera.
		draftStdin = raw
		if bytes.IndexByte(raw, 0) >= 0 {
			return "", "", draftResult{}, unsupported{"NUL en --from -"}
		}
		if strings.Trim(normalize(raw), " \t\n\v\f\r") == "" {
			res, err := draftFail("standard input is empty; a reading order needs at least one entry")
			return "", "", res, err
		}
		return normalize(raw), "standard input", draftResult{}, nil
	}
	st, err := os.Stat(p.a.from)
	if err != nil || st.IsDir() {
		res, ferr := draftFail("could not read " + p.a.from)
		return "", "", res, ferr
	}
	raw, err := os.ReadFile(p.a.from)
	if err != nil {
		res, ferr := draftFail("could not read " + p.a.from)
		return "", "", res, ferr
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return "", "", draftResult{}, unsupported{"NUL en --from"}
	}
	content := normalize(raw)
	if strings.Trim(content, " \t\n\v\f\r") == "" {
		res, ferr := draftFail(p.a.from + " is empty; a reading order needs at least one entry")
		return "", "", res, ferr
	}
	return content, p.a.from, draftResult{}, nil
}

func stdinTTY() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func (p *draftPlan) validate(content, label string) (draftResult, []byte, []byte, error) {
	lines := docLines(content)
	for _, line := range lines {
		if strings.HasPrefix(line, "## ?. ") {
			return must(draftFail("unfilled entries remain (## ?. ...); give each a number, then rebuild"))
		}
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "<!-- why") {
			return must(draftFail("unfilled why-comments remain (<!-- why ...); replace each with prose, then rebuild"))
		}
	}
	for _, line := range preambleLines(lines) {
		if strings.HasPrefix(line, "<!-- heads-up") {
			return must(draftFail("the heads-up placeholder is still there; replace it with prose, or delete the whole ## Heads-up section if nothing in this PR is delicate, then rebuild"))
		}
	}
	for _, line := range lines {
		if draftKeyValue.MatchString(line) {
			return must(draftFail("the > key marker takes no value; write it on a line of its own and put the reason in the why"))
		}
	}
	var bad []string
	for i, line := range lines {
		if draftMalformed.MatchString(line) && !draftExactHead.MatchString(line) {
			bad = append(bad, fmt.Sprintf("%d: %s", i+1, line))
		}
	}
	if len(bad) > 0 {
		return must(draftFail("entry heading(s) not in the '## N. <path>' form: " + strings.Join(bad, ";") + "; fix the heading(s), then rebuild"))
	}
	ents, err := walkParse(content)
	if err != nil {
		return draftResult{}, nil, nil, err
	}
	if len(ents) == 0 {
		if p.a.fromSet {
			return must(draftFail("no entries found in " + label + "; a reading order needs at least one '## N. <path>' entry"))
		}
		if p.author {
			return must(draftFail("no entries found; run git review walkthrough init and fill it in"))
		}
		return must(draftFail("no entries found in " + p.targetrel + "; write the skeleton again with git review walkthrough draft --force" + p.draftflags + " " + p.branch + ", then fill it in"))
	}
	paths := make([]string, len(ents))
	for i, e := range ents {
		paths[i] = e.path
		if needsQuote(e.path) || strings.HasPrefix(e.path, `"`) {
			return draftResult{}, nil, nil, unsupported{"ruta citada en el borrador"}
		}
	}
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	var dups []string
	for i := 1; i < len(sorted); i++ {
		if sorted[i] == sorted[i-1] && (len(dups) == 0 || dups[len(dups)-1] != sorted[i]) {
			dups = append(dups, sorted[i])
		}
	}
	if len(dups) > 0 {
		return must(draftFail("duplicate paths in walkthrough: " + strings.Join(dups, " ")))
	}
	have := map[string]bool{}
	for _, path := range paths {
		have[path] = true
	}
	var missing, extra []string
	for _, path := range p.files {
		if !have[path] {
			missing = append(missing, path)
		}
	}
	// Lo que sobra se mide contra el PR entero (más ancho sólo con --delta).
	in := map[string]bool{}
	for _, path := range p.prFiles {
		in[path] = true
	}
	for _, path := range paths {
		if !in[path] {
			extra = append(extra, path)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		var b strings.Builder
		if len(missing) > 0 {
			fmt.Fprintf(&b, "error: changed in the PR but missing from the walkthrough: %s\n", strings.Join(missing, " "))
		}
		if len(extra) > 0 {
			fmt.Fprintf(&b, "error: in the walkthrough but not changed in the PR: %s\n", strings.Join(extra, " "))
		}
		dirty, err := p.warnDirty()
		if err != nil {
			return draftResult{}, nil, nil, err
		}
		b.WriteString(dirty)
		return draftResult{stderr: []byte(b.String()), code: 1}, nil, nil, nil
	}
	anchors, err := p.anchors(paths)
	if err != nil {
		return draftResult{}, nil, nil, err
	}
	notes := staleAndKeys(content, anchors, len(ents))
	rewritten := p.rewrite(content, ents, anchors)
	return draftResult{}, notes, rewritten, nil
}

func must(res draftResult, err error) (draftResult, []byte, []byte, error) {
	return res, nil, nil, err
}

func preambleLines(lines []string) []string {
	for i, line := range lines {
		if strings.HasPrefix(line, "## ") && draftEntryRest.MatchString(line[3:]) {
			return lines[:i]
		}
	}
	return lines
}

func (p *draftPlan) anchors(paths []string) (map[string]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	var q strings.Builder
	for _, path := range paths {
		q.WriteString(p.tip)
		q.WriteByte(':')
		q.WriteString(path)
		q.WriteByte('\n')
	}
	out, err := gitBatch(q.String(), "cat-file", "--batch-check")
	if err != nil {
		return nil, nil // el shell degrada: ningún ancla, el build sigue
	}
	answers := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(answers) != len(paths) {
		return nil, nil
	}
	m := map[string]string{}
	for i, line := range answers {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[len(fields)-1] == "missing" {
			m[paths[i]] = "-"
			continue
		}
		m[paths[i]] = fields[0]
	}
	return m, nil
}

func gitBatch(stdin string, args ...string) (string, error) {
	cmd := gitCmd(args...)
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}

func staleAndKeys(content string, anchors map[string]string, count int) []byte {
	var stale []string
	cur := ""
	keys := 0
	counted := false
	entry := false
	for _, line := range docLines(content) {
		if strings.HasPrefix(line, "## ") {
			rest := line[3:]
			entry = draftEntryRest.MatchString(rest)
			counted = false
			cur = ""
			if entry {
				if strings.HasPrefix(rest, "?. ") {
					cur = trimTrailingBlank(rest[len("?. "):])
				} else if m := numberedHeader.FindString(rest); m != "" {
					cur = trimTrailingBlank(rest[len(m):])
				}
			}
			continue
		}
		if entry && !counted && draftKeyLine.MatchString(line) {
			keys++
			counted = true
		}
		if cur != "" && strings.HasPrefix(line, "> at: ") {
			a := strings.Trim(line[len("> at: "):], " \t")
			if a != "" && anchors != nil {
				if now, ok := anchors[cur]; ok && now != a {
					stale = append(stale, cur)
				}
			}
		}
	}
	var b strings.Builder
	if len(stale) > 0 {
		fmt.Fprintf(&b, "note: %d why/whys were written against an older version of their file:\n", len(stale))
		for _, path := range stale {
			b.WriteString("        ")
			b.WriteString(path)
			b.WriteByte('\n')
		}
		b.WriteString("      Reread those and rewrite the ones that no longer describe the file.\n")
	}
	if keys == count && count > 1 {
		b.WriteString("note: every entry is marked > key; the marker only helps a reviewer while it stays selective\n")
	} else if keys == 0 && count >= 6 {
		b.WriteString("note: no entry is marked > key; consider marking the few files that carry the change\n")
	}
	return []byte(b.String())
}

func (p *draftPlan) rewrite(content string, ents []parsedEntry, anchors map[string]string) []byte {
	ordered := append([]parsedEntry(nil), ents...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].ord < ordered[j].ord })
	bodies := map[string][]string{}
	keys := map[string]bool{}
	cur := ""
	for _, line := range docLines(content) {
		if strings.HasPrefix(line, "## ") {
			rest := line[3:]
			cur = ""
			if strings.HasPrefix(rest, "?. ") {
				cur = trimTrailingBlank(rest[len("?. "):])
			} else if m := numberedHeader.FindString(rest); m != "" {
				cur = trimTrailingBlank(rest[len(m):])
			}
			continue
		}
		if cur == "" {
			continue
		}
		if draftKeyLine.MatchString(line) || strings.HasPrefix(line, "> at: ") {
			if draftKeyLine.MatchString(line) {
				keys[cur] = true
			}
			continue
		}
		bodies[cur] = append(bodies[cur], line)
	}
	pre := walkPreamble(stripPrompt(content))
	var b strings.Builder
	b.WriteString("# Walkthrough\n\n")
	b.WriteString(p.promptBlock())
	b.WriteByte('\n')
	if pre != "" {
		b.WriteString(pre)
		b.WriteString("\n\n")
	}
	for i, e := range ordered {
		fmt.Fprintf(&b, "## %d. %s\n", i+1, e.path)
		body := trimBlank(bodies[e.path])
		if keys[e.path] {
			b.WriteString("> key\n")
		}
		if anchors != nil {
			if oid := anchors[e.path]; oid != "" && oid != "-" {
				b.WriteString("> at: ")
				b.WriteString(oid)
				b.WriteByte('\n')
			}
		}
		for _, line := range body {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func (p *draftPlan) builtLine(content string) string {
	n, keys := entryCounts(content)
	noun, suffix := entryNoun(n), keySuffix(keys)
	if p.compare {
		return fmt.Sprintf("built %s: %d %s%s, ordered and renumbered; git review compare --draft %s now reads it\n",
			p.targetrel, n, noun, suffix, p.branch)
	}
	reopen := p.draftflags
	if p.pack != "" {
		reopen = " --from-draft" + p.draftflags + " --"
	}
	return fmt.Sprintf("built %s: %d %s%s, ordered and renumbered; git review start%s %s now reads it\n",
		p.targetrel, n, noun, suffix, reopen, p.branch)
}

func (p *draftPlan) deliver(body, notes []byte) (draftResult, error) {
	parent := p.target
	if i := strings.LastIndex(p.target, "/"); i >= 0 {
		parent = p.target[:i]
	}
	if err := os.MkdirAll(parent, 0o777); err != nil {
		return draftResult{}, unsupported{"mkdir"}
	}
	tmp := p.target + ".tmp." + strconv.Itoa(os.Getpid())
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		os.Remove(tmp)
		return noteFail(notes, "could not write "+p.targetrel+"; the branch name may not be usable as a file name on this system")
	}
	f.Close()
	scratch(tmp) // después del rename ya no existe y no hay nada que borrar
	if st, lerr := os.Lstat(p.target); lerr == nil && !st.Mode().IsRegular() {
		os.Remove(tmp)
		if p.a.build || p.a.sub == "build" {
			// El shell, en --build, o mete el archivo adentro de un directorio
			// o muere con otra frase. No inventar el die del esqueleto.
			return draftResult{}, unsupported{"el destino no es un archivo"}
		}
		return noteFail(notes, p.targetrel+" exists and is not a file; move it out of the way first")
	}
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		os.Remove(tmp)
		return noteFail(notes, "could not write "+p.targetrel+"; the branch name may not be usable as a file name on this system")
	}
	if p.pack != "" {
		return p.publish(tmp, notes)
	}
	if p.compare && !p.a.build {
		if err := p.keepCompareDraft(); err != nil {
			os.Remove(tmp)
			return draftResult{wrote: true}, err
		}
	} else if !p.a.build && !p.author {
		deleted, err := p.dropDraft()
		if err != nil {
			os.Remove(tmp)
			if deleted {
				return draftResult{wrote: true}, err
			}
			return draftResult{}, err
		}
	}
	writeNotes(notes)
	return p.renameOnto(tmp, false)
}

func writeNotes(notes []byte) {
	if len(notes) > 0 {
		_, _ = os.Stderr.Write(notes)
	}
}

func noteFail(notes []byte, msg string) (draftResult, error) {
	var b bytes.Buffer
	b.Write(notes)
	fmt.Fprintf(&b, "error: %s\n", msg)
	return draftResult{stderr: b.Bytes(), code: 1}, nil
}

func (p *draftPlan) publish(tmp string, notes []byte) (draftResult, error) {
	key, _ := draftRefNames(p.format, p.branch)
	prev, err := draftRefOID(key)
	if err != nil {
		os.Remove(tmp)
		return draftResult{}, err
	}
	writeNotes(notes)
	// La ref del rango y el archivo del borrador cambian juntos.
	shield()
	if _, err := gitW(nil, "update-ref", key, p.pack, prev); err != nil {
		os.Remove(tmp)
		return draftResult{wrote: true}, err
	}
	res, err := p.renameOnto(tmp, true)
	if err != nil || res.code != 0 {
		if prev != "" {
			_, _ = gitW(nil, "update-ref", key, prev, p.pack)
		} else {
			_, _ = gitW(nil, "update-ref", "-d", key, p.pack)
		}
		return res, err
	}
	legacy := "refs/worktree/review-start/draft/" + p.branch
	oid, lerr := draftRefOID(legacy)
	if lerr != nil {
		return draftResult{wrote: true}, lerr
	}
	if oid != "" {
		if _, err := gitW(nil, "update-ref", "-d", legacy); err != nil {
			return draftResult{wrote: true}, err
		}
	}
	return res, nil
}

func (p *draftPlan) dropDraft() (bool, error) {
	key, legacy := draftRefNames(p.format, p.branch)
	deleted := false
	for _, ref := range []string{key, legacy} {
		oid, err := draftRefOID(ref)
		if err != nil {
			return deleted, err
		}
		if oid == "" {
			continue
		}
		deleted = true
		if _, err := gitW(nil, "update-ref", "-d", ref); err != nil {
			return true, err
		}
	}
	return deleted, nil
}

func (p *draftPlan) renameOnto(tmp string, published bool) (draftResult, error) {
	if err := injectArgs("mv", tmp, p.target); err != nil {
		os.Remove(tmp)
		return draftResult{code: 1, wrote: published}, nil
	}
	err := os.Rename(tmp, p.target)
	if err != nil && runtime.GOOS == "windows" {
		if rmErr := os.Remove(p.target); rmErr == nil {
			err = os.Rename(tmp, p.target)
		}
	}
	if err != nil {
		os.Remove(tmp)
		return draftResult{wrote: true}, saveFailure{code: 1}
	}
	return draftResult{}, nil
}

func draftRefNames(format, branch string) (key, legacy string) {
	key = "refs/worktree/review-start/draft-key/" + blobID(format, []byte(branch))
	legacy = "refs/worktree/review-start/draft/" + branch
	return key, legacy
}

func draftRefOID(ref string) (string, error) {
	oid, code, err := gitOut("show-ref", "--hash", "--verify", ref)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", nil
	}
	return oid, nil
}
