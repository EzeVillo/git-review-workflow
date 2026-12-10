package main

// Lecturas del panel: `comments paths --porcelain` y
// `comments status --porcelain` (con --all o --context). De sólo lectura.
// Cualquier caso no cubierto vuelve al verbo en shell sin haber escrito.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// commentsQuery reconoce sólo las lecturas porcelain. Una forma que no
// reconoce no entra a Go, para que el log quede vacío y el shell dé su error.
func commentsQuery(args []string) (kind, context string, all, ok bool) {
	if len(args) == 0 {
		return "", "", false, false
	}
	switch args[0] {
	case "paths":
		if len(args) == 2 && args[1] == "--porcelain" {
			return "paths", "", false, true
		}
		return "", "", false, false
	case "status":
		return parseCommentsStatus(args[1:])
	default:
		return "", "", false, false
	}
}

func parseCommentsStatus(rest []string) (string, string, bool, bool) {
	porcelain, all := false, false
	context := ""
	seen := map[string]bool{}
	for i := 0; i < len(rest); i++ {
		opt := rest[i]
		if seen[opt] {
			return "", "", false, false
		}
		seen[opt] = true
		switch opt {
		case "--porcelain":
			porcelain = true
		case "--all":
			all = true
		case "--context":
			if i+1 >= len(rest) || !validToken(rest[i+1]) {
				return "", "", false, false
			}
			i++
			context = rest[i]
		default:
			return "", "", false, false
		}
	}
	if !porcelain || (all && context != "") {
		return "", "", false, false
	}
	return "status", context, all, true
}

func commentsPaths() ([]byte, error) {
	cm, err := loadComments(false)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(cm.branch, "review/") {
		return nil, unsupported{"comments paths sin review activa"}
	}
	session, _, dir, err := cm.preflight(cm.branch)
	if err != nil {
		return nil, err
	}
	guard, err := cm.reviewGuard()
	if err != nil {
		return nil, err
	}
	var p porcelain
	if session == "" {
		p.row("comments-paths", "1", guard, "legacy")
		p.row("comments-paths", "complete")
		return p.Bytes(), nil
	}
	for _, kind := range []string{"local", "shared"} {
		if existsNotFile(dir + "/" + kind + ".md") {
			return nil, unsupported{"ruta de comentarios insegura"}
		}
	}
	enc := encodeCommentsPath(dir)
	p.row("comments-paths", "1", guard, session)
	p.row("comments-path", "local", enc+"/local.md")
	p.row("comments-path", "shared", enc+"/shared.md")
	p.row("comments-paths", "complete")
	return p.Bytes(), nil
}

func commentsStatus(requested string, all bool) ([]byte, error) {
	cm, err := loadComments(true)
	if err != nil {
		return nil, err
	}
	if requested != "" {
		if err := cm.prepareRequested(requested); err != nil {
			return nil, err
		}
	}
	var p porcelain
	if err := cm.emitStatus(&p, requested, all); err != nil {
		return nil, err
	}
	return p.Bytes(), nil
}

// cmState es el estado que comments_state deja armado para el informe.
type cmState struct {
	// gitdir es cm_gitdir (review_persistence_gitdir): el que guarda los
	// comentarios y firma su dueño. actual es el gitdir del checkout, el del
	// guard de la review; difieren en un checkout aislado.
	gitdir, top, format, head, branch, remote string
	actual                                    string
	cfg                                       *config
	active                                    bool
	candidates                                []string
	source, target, tip, fullBase             string
	mode, kind, cursor, phase                 string
	captureBase, captureHead                  string
	checkoutBase, checkoutHead                string
	context, session, owner, dir, label       string
	guard, captureGuard                       string
	identity, scope                           string
	recovery, repoShared                      bool
	suppressSavedShared                       bool // _cs_suppress_saved_shared
	provisional, seed                         bool // comments add: sesión sin contexto y semilla del tip
}

// actualGitdir: el gitdir del guard de la review.
func (cm *cmState) actualGitdir() string {
	if cm.actual != "" {
		return cm.actual
	}
	return cm.gitdir
}

func (cm *cmState) root() string { return cm.gitdir + "/review-comments" }

func (cm *cmState) store() *saveCtx { return &saveCtx{cmRoot: cm.root()} }

func (cm *cmState) field(path, key string) (string, error) {
	return cm.store().manifestField(path, key)
}

func loadComments(status bool) (*cmState, error) {
	cfg, remote, _, _, err := loadReportConfig()
	if err != nil {
		return nil, err
	}
	absGit, top, format, head, cur, err := readRepo()
	if err != nil {
		return nil, err
	}
	store, err := persistenceGitdir(absGit)
	if err != nil {
		return nil, err
	}
	cm := &cmState{
		gitdir: store, actual: absGit, top: top, format: format, head: head, branch: cur, remote: remote,
		cfg: cfg, identity: "fresh", scope: "result", mode: "whole", kind: "review",
	}
	if strings.HasPrefix(cur, "review/") {
		prefix := "branch." + cur + "."
		cm.source = cfg.get(prefix + "reviewsource")
		cm.tip = cfg.get(prefix + "reviewtip")
		if cm.source != "" && cm.tip != "" && cfg.get(prefix+"reviewworkspacefinish") == "" {
			cm.active = true
		} else if status {
			// Parada a medias sobre review/*: el estado de repositorio es otra máquina.
			return nil, unsupported{"review sin captura de comentarios"}
		}
	}
	if !cm.active {
		if !status {
			return cm, nil
		}
		if err := cm.repositoryState(); err != nil {
			return nil, err
		}
		return cm, nil
	}
	// paths sólo valida la custodia; el estado de captura es de status.
	if !status {
		return cm, nil
	}
	if err := cm.loadActive(); err != nil {
		return nil, err
	}
	return cm, nil
}

func (cm *cmState) loadActive() error {
	if !validToken(cm.tip) {
		return unsupported{"tip de comentarios"}
	}
	prefix := "branch." + cm.branch + "."
	cm.scope = "active"
	cm.label = cm.source
	if mode := cm.cfg.get(prefix + "reviewmode"); mode != "" {
		cm.mode = mode
	}
	cm.target = cm.cfg.get(prefix + "reviewbase")
	lower := cm.head
	if cm.cfg.get(prefix+"reviewreadonly") == "1" {
		cm.kind = "compare"
		if start := cm.cfg.get(prefix + "reviewstart"); start != "" {
			cm.fullBase = start
		} else {
			cm.fullBase = lower
		}
	} else if cm.target != "" {
		baseRef := cm.cfg.get(prefix + "reviewbasecommit")
		if baseRef == "" {
			baseRef = cm.target
		}
		ok, err := commitExists(baseRef)
		if err != nil {
			return err
		}
		if !ok {
			baseRef = cm.remote + "/" + cm.target
		}
		out, code, err := git("merge-base", baseRef, cm.tip)
		if err != nil {
			return err
		}
		if code == 0 {
			cm.fullBase = firstLine(out)
		}
	}
	cm.checkoutBase, cm.checkoutHead = lower, cm.tip
	cm.captureBase, cm.captureHead = lower, cm.tip
	switch cm.mode {
	case "step":
		if err := cm.loadStep(prefix); err != nil {
			return err
		}
	case "walk":
		cm.cursor = cm.cfg.get(prefix + "reviewwalkstep")
	}
	cm.phase = cm.cfg.get(prefix + "reviewresume")
	if cm.phase == "conflict" {
		cm.captureBase, cm.captureHead = "", ""
		cm.checkoutBase, cm.checkoutHead = "", ""
	}
	cm.session = cm.cfg.get(prefix + "reviewcommentssession")
	cm.context = cm.cfg.get(prefix + "reviewcommentscontext")
	cm.owner = cm.cfg.get(prefix + "reviewcommentsowner")
	if cm.owner != "" && cm.owner != cm.gitdir {
		return unsupported{"sesión de comentarios ajena"}
	}
	if cm.session == "" && (cm.context != "" || cm.owner != "") {
		return unsupported{"sesión de comentarios ajena o inválida"}
	}
	if cm.session != "" {
		if !validToken(cm.session) || (cm.context != "" && !validToken(cm.context)) {
			return unsupported{"sesión de comentarios ajena o inválida"}
		}
		cm.dir = cm.root() + "/sessions/" + cm.session
		fields, err := cm.store().manifestFields(cm.dir + "/manifest")
		if err != nil {
			return err
		}
		if fields["session"] != cm.session || fields["context"] != cm.context ||
			fields["owner_gitdir"] != cm.gitdir || fields["custodian"] != cm.branch {
			return unsupported{"la sesión de comentarios no coincide"}
		}
		if cm.fullBase != "" {
			fb, err := cm.field(cm.dir+"/manifest", "full_base")
			if err != nil {
				return err
			}
			cm.fullBase = fb
		}
		if cm.context != "" {
			cm.identity = "resolved"
		} else if err := cm.resolve(); err != nil {
			return err
		}
	} else if err := cm.resolve(); err != nil {
		return err
	}
	cm.captureGuard = cm.signature()
	cm.guard = nulHash(cm.format, cm.captureGuard, cm.context, cm.session, cm.owner)
	if cm.session == "" && cm.identity == "resolved" {
		cm.dir = cm.root() + "/sessions/" + cm.guard
	}
	return nil
}

func (cm *cmState) loadStep(prefix string) error {
	checkout := ""
	if v, ok := cm.cfg.lookup(prefix + "reviewstep"); ok {
		checkout = v
	}
	cm.cursor = checkout
	if v, ok := cm.cfg.lookup(prefix + "reviewreadstep"); ok {
		cm.cursor = v
	}
	start := cm.cfg.get(prefix + "reviewstart")
	var commits []string
	_, code, err := git("cat-file", "-e", start+"^{commit}")
	if err != nil {
		return err
	}
	if code == 0 {
		out, code, err := git("rev-list", "--reverse", "--first-parent", "--no-merges", start+".."+cm.tip)
		if err != nil || code != 0 {
			return unsupported{"rev-list de step"}
		}
		commits = nonEmptyLines(string(out))
	}
	cm.captureBase, cm.captureHead = "", ""
	n, err := stepLine(cm.cursor)
	if err != nil {
		return err
	}
	if n > 0 && n <= len(commits) {
		cm.captureHead = commits[n-1]
		out, code, err := git("rev-parse", "--verify", cm.captureHead+"^")
		if err != nil {
			return err
		}
		if code == 0 {
			cm.captureBase = firstLine(out)
		}
	}
	if checkout == "tip" {
		return nil
	}
	m, err := stepLine(checkout)
	if err != nil {
		return err
	}
	if m > 0 && m <= len(commits) {
		cm.checkoutHead = commits[m-1]
	} else {
		cm.checkoutHead = ""
	}
	return nil
}

// stepLine es la dirección de sed: vacío, 0 o no-dígitos no eligen línea.
// Un número con ceros que no cabe en int vuelve al shell.
func stepLine(s string) (int, error) {
	if s == "" || s == "0" || !allDigits(s) {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, unsupported{"cursor de step no cubierto"}
	}
	return n, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (cm *cmState) signature() string {
	return nulHash(cm.format, cm.gitdir, cm.branch, cm.source, cm.target, cm.tip, cm.fullBase,
		cm.kind, cm.mode, cm.cursor, cm.captureBase, cm.captureHead, cm.checkoutBase, cm.checkoutHead, cm.phase)
}

func nulHash(format string, parts ...string) string {
	var b bytes.Buffer
	for _, s := range parts {
		b.WriteString(s)
		b.WriteByte(0)
	}
	return (&review{format: format}).hashBlob(b.Bytes())
}

func (cm *cmState) reviewGuard() (string, error) {
	r := &review{gitdir: cm.actualGitdir(), format: cm.format, head: cm.head, cur: cm.branch, cfg: cm.cfg}
	return r.guardToken()
}

// resolve es comments_context_resolve: el mismo de comments add y start,
// con los contextos guardados incluidos.
func (cm *cmState) resolve() error {
	ad := &adder{pid: strconv.Itoa(os.Getpid()), mergeBases: map[string]string{}, commits: map[string]bool{},
		ranges: map[string][]string{}, parents: map[string]string{}, ancestors: map[string]bool{}, tipDocs: map[string]*catBlob{}}
	return ad.resolve(cm)
}

// repositoryFresh es el retorno temprano de comments_repository_state: sin
// marcador en el trabajo y sin una entrega que ate un contexto. Si el
// marcador existe, o una sola entrega coincide, lo resuelve el shell.
func (cm *cmState) repositoryFresh() error {
	marker := ""
	if cm.top != "" {
		marker = cm.top + "/.review/comments.md"
	}
	if marker != "" && existsOrLink(marker) {
		return unsupported{"marcador portable de comentarios"}
	}
	if !cm.store().safeCommentsPath(cm.root() + "/results") {
		return unsupported{"ruta de comentarios insegura"}
	}
	n, _, err := cm.deliveryMatches("", false)
	if err != nil {
		return err
	}
	if n == 1 {
		return unsupported{"shared del repositorio"}
	}
	cm.identity = "fresh"
	cm.context = ""
	cm.scope = "result"
	return nil
}

// deliveryMatches cuenta las entregas de esta rama y este checkout, como el
// primer bucle de comments_repository_state. marker es el del Shared del
// repositorio y present dice si ese archivo existe; devuelve la última
// entrega que coincide.
func (cm *cmState) deliveryMatches(marker string, present bool) (int, string, error) {
	results := cm.root() + "/results"
	ents, err := os.ReadDir(results)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, "", nil
		}
		return 0, "", unsupported{"resultados de comentarios"}
	}
	n, match := 0, ""
	for _, e := range ents {
		token := e.Name()
		cur := results + "/" + token + "/current"
		if !existsOrLink(cur) {
			continue
		}
		if !validToken(token) {
			return 0, "", unsupported{"token de comentarios inválido"}
		}
		dir, err := cm.resultDir(token)
		if err != nil {
			return 0, "", err
		}
		if dir == "" {
			return 0, "", unsupported{"resultado de comentarios incompleto"}
		}
		state, err := cm.field(dir+"/delivery", "state")
		if err != nil {
			return 0, "", err
		}
		sharedRev, err := cm.field(dir+"/manifest", "shared_revision")
		if err != nil {
			return 0, "", err
		}
		if state == "unchanged" && sharedRev == "absent" && !present {
			continue
		}
		branch, err := cm.field(dir+"/delivery", "branch")
		if err != nil {
			return 0, "", err
		}
		root, err := cm.field(dir+"/delivery", "root")
		if err != nil {
			return 0, "", err
		}
		if branch == cm.branch && root == cm.top {
			if validToken(marker) && token != marker && state != "pending" {
				continue
			}
			match = token
			n++
		}
	}
	return n, match, nil
}

// repositoryState es comments_repository_state, el estado de comments status
// fuera de una review activa: el Shared del repositorio (.review/comments.md
// del checkout) y las entregas que lo atan a un contexto. Un documento que
// el shell no consideraría seguro, o en conflicto, vuelve al shell.
func (cm *cmState) repositoryState() error {
	path := ""
	if cm.top != "" {
		path = cm.top + "/.review/comments.md"
	}
	present := path != "" && existsOrLink(path)
	marker := ""
	if present {
		if err := cm.repositoryDocSafe(path); err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return unsupported{"comments.md ilegible"}
		}
		if !plainText(raw) {
			return unsupported{"comments.md con bytes no cubiertos"}
		}
		marker = contourMarker(commentLines(raw))
	}
	if !cm.store().safeCommentsPath(cm.root() + "/results") {
		return unsupported{"ruta de comentarios insegura"}
	}
	n, match, err := cm.deliveryMatches(marker, present)
	if err != nil {
		return err
	}
	context := marker
	if n == 1 {
		context = match
	}
	if context == "" && !present {
		cm.identity, cm.context, cm.scope = "fresh", "", "result"
		return nil
	}
	if !validToken(context) {
		context = nulHash(cm.format, cm.gitdir, cm.branch, "repository")
	}
	cm.context, cm.scope, cm.label = context, "repository", cm.branch
	if cm.label == "" {
		cm.label = "HEAD"
	}
	dir, err := cm.resultDir(context)
	if err != nil {
		return err
	}
	if dir == "" {
		dir = cm.root() + "/contexts/" + context
	}
	cm.dir = dir
	branches, err := localBranches()
	if err != nil {
		return err
	}
	// Una review interrumpida por undo que prepara este mismo contexto.
	for _, b := range branches {
		if !strings.HasPrefix(b, "review/") || cm.cfg.get("branch."+b+".reviewcommentscontext") != context ||
			cm.cfg.get("branch."+b+".reviewundoouthead") == "" {
			continue
		}
		session, _, pdir, err := cm.preflight(b)
		if err != nil {
			return err
		}
		retained, err := cm.field(cm.dir+"/manifest", "session")
		if err != nil {
			return err
		}
		adopt := session != retained
		if !adopt && isRegular(pdir+"/shared.md") {
			pstate, err := cm.field(pdir+"/delivery", "state")
			if err != nil {
				return err
			}
			rstate, err := cm.field(cm.dir+"/delivery", "state")
			if err != nil {
				return err
			}
			adopt = pstate == "pending" && rstate != "pending"
		}
		if adopt {
			if err := cm.loadStored(branches); err != nil {
				return err
			}
			cm.identity = "resolved"
			return nil
		}
	}
	state, err := cm.field(cm.dir+"/delivery", "state")
	if err != nil {
		return err
	}
	if state == "pending" {
		cm.scope = "result"
	}
	if cm.scope == "repository" {
		// Una review guardada del mismo contexto aporta su Local; el Shared
		// sigue siendo el del repositorio.
		for _, b := range branches {
			if !strings.HasPrefix(b, "review-saved/") || cm.cfg.get("branch."+b+".reviewcommentscontext") != context {
				continue
			}
			if err := cm.loadStored(branches); err != nil {
				return err
			}
			cm.repoShared = true
			cm.guard = nulHash(cm.format, cm.guard, cm.branch, "repository-shared")
			cm.identity = "resolved"
			return nil
		}
	}
	cm.guard = nulHash(cm.format, cm.gitdir, cm.branch, cm.context, "repository")
	cm.identity = "resolved"
	return nil
}

// repositoryDocSafe es comments_document_safe_path para el Shared del
// repositorio: ni .review ni el documento pueden ser enlaces, .review tiene
// que ser una carpeta y el documento un archivo regular sin conflicto.
func (cm *cmState) repositoryDocSafe(path string) error {
	dir := cm.top + "/.review"
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return unsupported{"shared del repositorio inseguro"}
	}
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return unsupported{"shared del repositorio inseguro"}
	}
	out, code, err := git("-C", cm.top, "ls-files", "--unmerged", "--", ".review/comments.md")
	if err != nil || code != 0 {
		return unsupported{"ls-files del shared del repositorio"}
	}
	if strings.TrimSpace(string(out)) != "" {
		return unsupported{"shared del repositorio en conflicto"}
	}
	return nil
}

func (cm *cmState) prepareRequested(requested string) error {
	if _, err := cm.revision(cm.root() + "/contexts/" + requested + "/manifest"); err != nil {
		return err
	}
	if requested == cm.context {
		return nil
	}
	cm.context = requested
	branches, err := localBranches()
	if err != nil {
		return err
	}
	if err := cm.loadStored(branches); err != nil {
		return err
	}
	cm.identity = "resolved"
	return nil
}

func (cm *cmState) emitStatus(p *porcelain, requested string, all bool) error {
	if cm.active {
		p.row("comments-guard", cm.guard)
	}
	cm.emitCapabilities(p)
	switch cm.identity {
	case "resolved":
		p.row("comments-identity", "resolved", "Comments context selected.")
	case "ambiguous":
		p.row("comments-identity", "ambiguous", "Choose a comments context before writing.")
	default:
		p.row("comments-identity", "fresh", "No comments context yet.")
	}
	activeContext := cm.context
	hasRepoShared := cm.scope == "repository" || cm.repoShared
	if cm.context != "" {
		if err := cm.emitContext(p); err != nil {
			return err
		}
	}
	// Fuera de esa sesión manda el Shared del repositorio: el panel principal
	// no muestra el de una review guardada (--all sí).
	cm.suppressSavedShared = hasRepoShared && !all && requested == ""
	if !cm.active && requested == "" {
		if err := cm.emitStored(p, activeContext, false, all); err != nil {
			return err
		}
	}
	// El shell arma las filas con el cm_label que dejó el último contexto
	// guardado del bucle de arriba (el mismo subshell): cm.label también.
	if cm.identity == "ambiguous" {
		for i, tok := range cm.candidates {
			desc, err := cm.candidateDescription(tok, i+1)
			if err != nil {
				return err
			}
			p.row("comments-candidate", tok, cm.label, desc)
		}
	}
	if cm.active && cm.scope == "active" && cm.captureBase != "" && cm.captureHead != "" {
		p.row("comments-capture", cm.guard, cm.captureBase, cm.captureHead)
	}
	if all && cm.active {
		if err := cm.emitStored(p, activeContext, true, true); err != nil {
			return err
		}
	}
	return nil
}

// candidateDescription es comments_candidate_description: número, fecha de
// creación, el conteo de Local y Shared del resultado retenido y el asunto de
// la última punta. Un campo duplicado, un resultado ilegible o bytes que awk
// leería distinto vuelven al shell, que sale con su error.
func (cm *cmState) candidateDescription(token string, number int) (string, error) {
	manifest := cm.root() + "/contexts/" + token + "/manifest"
	created, err := cm.field(manifest, "created")
	if err != nil {
		return "", err
	}
	tip, err := cm.field(manifest, "last_tip")
	if err != nil {
		return "", err
	}
	result, err := cm.resultDir(token)
	if err != nil {
		return "", err
	}
	if result != "" {
		last, err := cm.field(result+"/manifest", "last_tip")
		if err != nil {
			return "", err
		}
		if last != "" {
			tip = last
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Review %d", number)
	if created != "" {
		b.WriteString(" · " + created)
	}
	for _, doc := range []string{"local", "shared"} {
		count := "unavailable"
		if result != "" {
			path := result + "/" + doc + ".md"
			if rev, err := cm.revision(path); err == nil {
				if rev == "absent" {
					count = "absent"
				} else {
					raw, rerr := os.ReadFile(path)
					if rerr != nil {
						return "", unsupported{"candidato ilegible"}
					}
					if !plainText(raw) {
						return "", unsupported{"candidato con bytes no cubiertos"}
					}
					if n, cerr := contour(commentLines(raw), "count", ""); cerr == nil {
						count = n
					}
				}
			}
		}
		b.WriteString(" · " + doc + ": " + count)
	}
	subject := "History unavailable"
	if validToken(tip) {
		if _, code, err := git("cat-file", "-e", tip+"^{commit}"); err != nil {
			return "", err
		} else if code == 0 {
			out, code, err := git("--no-pager", "show", "--no-patch", "--no-show-signature", "--format=%s", tip, "--")
			if err != nil {
				return "", err
			}
			// $(...) quita los saltos finales; un show que falla sin salida
			// imprime el reemplazo.
			raw := string(out)
			if code != 0 {
				raw += "History unavailable"
			}
			subject = strings.TrimRight(raw, "\n")
		}
	}
	b.WriteString(" · " + subject)
	return b.String(), nil
}

// emitStored lista los contextos guardados. skipCurrent omite el de la review
// activa (--all); sin ese flag omite el contexto del repositorio, salvo con
// --all, que lo vuelve a listar como contexto guardado.
func (cm *cmState) emitStored(p *porcelain, current string, skipCurrent, all bool) error {
	branches, err := localBranches()
	if err != nil {
		return err
	}
	toks, err := cm.storedTokens(branches)
	if err != nil {
		return err
	}
	for _, tok := range toks {
		// --all omite el contexto activo. Sin review, current está vacío y no omite nada.
		if skipCurrent && tok == current {
			continue
		}
		if !skipCurrent && !all && current != "" && tok == current {
			continue
		}
		cm.context = tok
		if err := cm.loadStored(branches); err != nil {
			return err
		}
		if err := cm.emitContext(p); err != nil {
			return err
		}
	}
	return nil
}

func (cm *cmState) emitCapabilities(p *porcelain) {
	if cm.allow("local") {
		p.row("comments-add-reply", "1")
	}
	for _, op := range []string{"init", "add"} {
		for _, doc := range []string{"local", "shared"} {
			if cm.allow(doc) {
				p.row("comments-capability", op, doc)
			}
		}
	}
}

func (cm *cmState) allow(kind string) bool {
	if !cm.active || cm.scope != "active" {
		return false
	}
	switch cm.kind + ":" + kind {
	case "review:local", "review:shared", "compare:local":
		return true
	default:
		return false
	}
}

func (cm *cmState) emitContext(p *porcelain) error {
	if !validToken(cm.context) {
		return unsupported{"token de comentarios inválido"}
	}
	if !cm.store().safeCommentsPath(cm.root() + "/contexts/" + cm.context + "/manifest") {
		return unsupported{"ruta de comentarios insegura"}
	}
	if cm.dir == "" {
		dir, err := cm.resultDir(cm.context)
		if err != nil {
			return err
		}
		if dir == "" {
			cm.dir = cm.root() + "/contexts/" + cm.context
		} else {
			cm.dir = dir
		}
	}
	if cm.guard == "" {
		cm.guard = nulHash(cm.format, cm.gitdir, cm.context, cm.dir)
	}
	p.row("comments-context", cm.context, cm.kind, cm.scope, cm.guard, cm.label)
	owner, err := cm.field(cm.root()+"/contexts/"+cm.context+"/manifest", "source")
	if err != nil {
		return err
	}
	branch := ""
	for _, prefix := range []string{"review/", "review-saved/"} {
		claim := prefix + owner
		if cm.cfg.get("branch."+claim+".reviewcommentscontext") == cm.context {
			branch = claim
		}
	}
	p.row("comments-owner", cm.context, owner, branch)
	if err := cm.emitDocument(p, "local"); err != nil {
		return err
	}
	if err := cm.emitDocument(p, "shared"); err != nil {
		return err
	}
	if cm.recovery {
		p.row("comments-diagnostic", cm.dir+"/shared.md", "result-write",
			"The comments result could not be retained; its complete preparation remains available.")
	}
	state, err := cm.field(cm.dir+"/delivery", "state")
	if err != nil {
		return err
	}
	shared := cm.dir + "/shared.md"
	if state == "pending" && !pathExists(shared) {
		state = "discarded"
	}
	if state == "" && cm.scope == "active" && cm.kind == "review" && isRegular(shared) {
		base := cm.dir + "/source-baseline.md"
		if !cm.store().safeCommentsPath(base) {
			return unsupported{"ruta de comentarios insegura"}
		}
		if !commentsSameFile(shared, base) {
			state = "prepared"
		}
	}
	if state != "" {
		p.row("comments-delivery", cm.context, state, "Shared comments delivery.")
	}
	return nil
}

const (
	formatDiag = "The document could not be read without ambiguous entry boundaries."
	metaDiag   = "Comment location metadata is incomplete or invalid."
)

func (cm *cmState) emitDocument(p *porcelain, kind string) error {
	if kind == "shared" && cm.scope == "saved" && cm.suppressSavedShared {
		return nil
	}
	path, err := cm.documentPath(kind)
	if err != nil {
		return err
	}
	if kind == "shared" && cm.kind == "review" && cm.scope == "result" && !cm.recovery {
		state, err := cm.field(cm.dir+"/delivery", "state")
		if err != nil {
			return err
		}
		if state != "pending" {
			path = cm.root() + "/contexts/" + cm.context + "/shared.md"
		}
	}
	rev, err := cm.revision(path)
	if err != nil {
		p.row("comments-document", path, cm.context, kind, "present", "unreadable")
		p.row("comments-diagnostic", path, "read", "The comments document could not be read safely.")
		return nil
	}
	presence := "present"
	if rev == "absent" {
		presence = "absent"
	}
	p.row("comments-document", path, cm.context, kind, presence, rev)
	if presence == "present" {
		raw, rerr := os.ReadFile(path)
		extra, serr := "", error(nil)
		if rerr != nil {
			serr = rerr
		} else {
			extra, serr = scanStatus(path, commentLines(raw))
		}
		if serr != nil {
			p.row("comments-diagnostic", path, "format", formatDiag)
		} else {
			p.WriteString(extra)
		}
	}
	if kind == "shared" && cm.scope != "repository" && !cm.repoShared && isRegular(cm.dir+"/source-conflict") {
		p.row("comments-diagnostic", path, "source-conflict",
			"The source and retained Shared comments changed separately; both versions were preserved.")
	}
	return nil
}

func (cm *cmState) documentPath(kind string) (string, error) {
	if kind == "shared" && (cm.scope == "repository" || cm.repoShared) {
		if cm.top == "" {
			return "", unsupported{"sin toplevel"}
		}
		return cm.top + "/.review/comments.md", nil
	}
	return cm.dir + "/" + kind + ".md", nil
}

func (cm *cmState) revision(path string) (string, error) {
	if !cm.safeDoc(path) {
		return "", unsupported{"ruta de comentarios insegura"}
	}
	st, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "absent", nil
		}
		return "", err
	}
	info := st
	if st.Mode()&os.ModeSymlink != 0 {
		info, err = os.Stat(path)
		if err != nil {
			return "absent", nil // enlace colgante: ni -f ni -e
		}
	}
	if !info.Mode().IsRegular() {
		return "", unsupported{"ruta de comentarios insegura"}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return (&review{format: cm.format}).hashBlob(raw), nil
}

func (cm *cmState) safeDoc(path string) bool {
	if cm.store().safeCommentsPath(path) {
		return true
	}
	return cm.top != "" && path == cm.top+"/.review/comments.md"
}

func (cm *cmState) resultDir(token string) (string, error) {
	if !validToken(token) {
		return "", unsupported{"token de comentarios inválido"}
	}
	s := cm.store()
	current := cm.root() + "/results/" + token + "/current"
	if !s.safeCommentsPath(current) {
		return "", unsupported{"ruta de comentarios insegura"}
	}
	st, err := os.Stat(current)
	if err != nil || !st.Mode().IsRegular() {
		return "", nil
	}
	raw, err := os.ReadFile(current)
	if err != nil {
		return "", unsupported{"resultado de comentarios ilegible"}
	}
	gen := strings.TrimRight(string(raw), "\n")
	if !validToken(gen) {
		return "", unsupported{"token de comentarios inválido"}
	}
	man := cm.root() + "/results/" + token + "/" + gen + "/manifest"
	if !s.safeCommentsPath(man) || !isRegular(man) {
		return "", unsupported{"resultado de comentarios incompleto"}
	}
	return cm.root() + "/results/" + token + "/" + gen, nil
}

func (cm *cmState) storedTokens(branches []string) ([]string, error) {
	var toks []string
	seen := map[string]bool{}
	add := func(t string) error {
		if t == "" || seen[t] {
			return nil
		}
		if !validToken(t) {
			return unsupported{"token de comentarios inválido"}
		}
		seen[t] = true
		toks = append(toks, t)
		return nil
	}
	results := cm.root() + "/results"
	if !cm.store().safeCommentsPath(results) {
		return nil, unsupported{"ruta de comentarios insegura"}
	}
	ents, err := os.ReadDir(results)
	if err != nil && !os.IsNotExist(err) {
		return nil, unsupported{"resultados de comentarios"}
	}
	for _, e := range ents {
		token := e.Name()
		if !existsOrLink(results + "/" + token + "/current") {
			continue
		}
		if err := add(token); err != nil {
			return nil, err
		}
	}
	for _, b := range branches {
		if !strings.HasPrefix(b, "review-saved/") {
			continue
		}
		if err := add(cm.cfg.get("branch." + b + ".reviewcommentscontext")); err != nil {
			return nil, err
		}
	}
	for _, b := range branches {
		if !strings.HasPrefix(b, "review/") {
			continue
		}
		if cm.cfg.get("branch."+b+".reviewundoouthead") == "" {
			continue
		}
		if err := add(cm.cfg.get("branch." + b + ".reviewcommentscontext")); err != nil {
			return nil, err
		}
	}
	sort.Strings(toks)
	return toks, nil
}

func (cm *cmState) loadStored(branches []string) error {
	cm.dir = ""
	cm.scope = "result"
	cm.recovery = false
	cm.repoShared = false
	label, err := cm.field(cm.root()+"/contexts/"+cm.context+"/manifest", "source")
	if err != nil {
		return err
	}
	cm.label = label
	result, err := cm.resultDir(cm.context)
	if err != nil {
		return err
	}
	retained := ""
	if result != "" {
		retained, err = cm.field(result+"/manifest", "session")
		if err != nil {
			return err
		}
	}
	count := 0
	for _, b := range branches {
		if !strings.HasPrefix(b, "review-saved/") {
			continue
		}
		if cm.cfg.get("branch."+b+".reviewcommentscontext") != cm.context {
			continue
		}
		_, _, dir, err := cm.preflight(b)
		if err != nil {
			return err
		}
		cm.dir = dir
		cm.scope = "saved"
		cm.label = strings.TrimPrefix(b, "review-saved/")
		count++
	}
	if count == 0 {
		for _, b := range branches {
			if !strings.HasPrefix(b, "review/") {
				continue
			}
			if cm.cfg.get("branch."+b+".reviewcommentscontext") != cm.context {
				continue
			}
			if cm.cfg.get("branch."+b+".reviewundoouthead") == "" {
				continue
			}
			session, _, dir, err := cm.preflight(b)
			if err != nil {
				return err
			}
			if session == retained {
				dstate, err := cm.field(dir+"/delivery", "state")
				if err != nil {
					return err
				}
				rstate := ""
				if result != "" {
					rstate, err = cm.field(result+"/delivery", "state")
					if err != nil {
						return err
					}
				}
				if !isRegular(dir+"/shared.md") || dstate != "pending" || rstate == "pending" {
					continue
				}
			}
			cm.dir = dir
			cm.label = strings.TrimPrefix(b, "review/")
			cm.recovery = true
			count++
		}
	}
	if count > 1 {
		return unsupported{"varias preparaciones de comentarios"}
	}
	if cm.dir == "" {
		cm.dir = result
	}
	if cm.dir == "" {
		return unsupported{"contexto de comentarios sin documentos"}
	}
	kind, err := cm.field(cm.root()+"/contexts/"+cm.context+"/manifest", "kind")
	if err != nil {
		return err
	}
	cm.kind = kind
	owner, err := cm.field(cm.root()+"/contexts/"+cm.context+"/manifest", "owner_gitdir")
	if err != nil {
		return err
	}
	if owner != cm.gitdir {
		return unsupported{"contexto de comentarios ajeno"}
	}
	cm.guard = nulHash(cm.format, cm.gitdir, cm.context, cm.dir, cm.scope, cm.label)
	return nil
}

func (cm *cmState) preflight(branch string) (session, context, dir string, err error) {
	s := cm.store()
	pfx := "branch." + branch + "."
	session = cm.cfg.get(pfx + "reviewcommentssession")
	context = cm.cfg.get(pfx + "reviewcommentscontext")
	owner := cm.cfg.get(pfx + "reviewcommentsowner")
	if session == "" && context == "" && owner == "" {
		return "", "", "", s.orphanClaim(branch, cm.gitdir)
	}
	if owner != cm.gitdir {
		return "", "", "", unsupported{"sesión de comentarios ajena"}
	}
	if !validToken(session) || (context != "" && !validToken(context)) {
		return "", "", "", unsupported{"sesión de comentarios ajena o inválida"}
	}
	if context != "" {
		o, ferr := s.manifestField(cm.root()+"/contexts/"+context+"/manifest", "owner_gitdir")
		if ferr != nil || o != cm.gitdir {
			return "", "", "", unsupported{"contexto de comentarios ajeno"}
		}
	}
	dir = cm.root() + "/sessions/" + session
	fields, ferr := s.manifestFields(dir + "/manifest")
	if ferr != nil {
		return "", "", "", ferr
	}
	if fields["session"] != session || fields["context"] != context ||
		fields["owner_gitdir"] != cm.gitdir || fields["custodian"] != branch {
		return "", "", "", unsupported{"la sesión de comentarios no coincide"}
	}
	if !s.safeCommentsPath(dir+"/local.md") || !s.safeCommentsPath(dir+"/shared.md") {
		return "", "", "", unsupported{"ruta de comentarios insegura"}
	}
	return session, context, dir, nil
}

func (s *saveCtx) orphanClaim(branch, gitdir string) error {
	sessions := s.cmRoot + "/sessions"
	if !s.safeCommentsPath(sessions) {
		return unsupported{"ruta de comentarios insegura"}
	}
	ents, err := os.ReadDir(sessions)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return unsupported{"sesión de comentarios ilegible"}
	}
	for _, e := range ents {
		token := e.Name()
		if !validToken(token) {
			continue
		}
		dir := sessions + "/" + token
		manifest := dir + "/manifest"
		if !existsOrLink(manifest) {
			continue
		}
		owner, err := s.manifestField(manifest, "owner_gitdir")
		if err != nil {
			return err
		}
		cust, err := s.manifestField(manifest, "custodian")
		if err != nil {
			return err
		}
		if owner != gitdir || cust != branch {
			continue
		}
		ctx, err := s.manifestField(manifest, "context")
		if err != nil {
			return err
		}
		if ctx != "" || existsOrLink(dir+"/local.md") || existsOrLink(dir+"/shared.md") {
			return unsupported{"sesión de comentarios ajena o inválida"}
		}
	}
	return nil
}

func localBranches() ([]string, error) {
	out, code, err := git("for-each-ref", "--format=%(refname:short)", "refs/heads/")
	if err != nil || code != 0 {
		return nil, unsupported{"for-each-ref"}
	}
	return nonEmptyLines(string(out)), nil
}

func commitExists(ref string) (bool, error) {
	_, code, err := git("rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return false, err
	}
	return code == 0, nil
}

func firstLine(b []byte) string {
	s := strings.TrimRight(string(b), "\n")
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func encodeCommentsPath(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '%':
			b.WriteString("%25")
		case '\t':
			b.WriteString("%09")
		case '\r':
			b.WriteString("%0D")
		case '\n':
			b.WriteString("%0A")
		case '>':
			b.WriteString("%3E")
		default:
			b.WriteByte(p[i])
		}
	}
	return b.String()
}

func commentsSameFile(a, b string) bool {
	if isRegular(a) && isRegular(b) {
		ba, ea := os.ReadFile(a)
		bb, eb := os.ReadFile(b)
		return ea == nil && eb == nil && bytes.Equal(ba, bb)
	}
	return !pathExists(a) && !pathExists(b)
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func existsOrLink(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func existsNotFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.Mode().IsRegular()
}

// commentLines es walk_normalize: sin BOM en la primera línea, sin CR final,
// y sin la línea vacía que un \n final no crea.
func commentLines(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	s := string(raw)
	if strings.HasSuffix(s, "\n") {
		s = s[:len(s)-1]
	}
	lines := strings.Split(s, "\n")
	lines[0] = strings.TrimPrefix(lines[0], bom)
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

// scanStatus es comments_contours status. Un HTML sin cerrar es el diagnóstico
// de formato; el conteo y los de metadata salen en el texto.
func scanStatus(path string, lines []string) (string, error) {
	return contour(lines, "status", path)
}

func contourMarker(lines []string) string {
	out, _ := contour(lines, "marker", "")
	return out
}

func contour(lines []string, op, path string) (string, error) {
	var (
		infence, html, metadata, metadataAllowed, badmeta bool
		openChar                                          byte
		openLen, count, diagnostics, markers              int
		heading                                           int
		markerOpen, badmarker                             bool
		token                                             string
	)
	values := map[string]string{}
	keys := map[string]bool{}
	scanmeta := op == "status"
	flush := func() {
		if !metadata {
			return
		}
		if badmeta || flushMeta(values, keys) {
			if op == "status" {
				diagnostics++
			}
		}
		values = map[string]string{}
		keys = map[string]bool{}
		metadata, badmeta = false, false
	}
	for nr, line := range lines {
		nr++ // awk es 1-based
		s := line
		for sp := 0; sp < 3 && strings.HasPrefix(s, " "); sp++ {
			s = s[1:]
		}
		if infence {
			if f := fenceOf(s); f.ok && f.char == openChar && f.length >= openLen && onlySpace(f.rest) {
				infence = false
			}
			continue
		}
		if !html {
			if f := fenceOf(s); f.ok && (f.char != '`' || !strings.Contains(f.rest, "`")) {
				infence = true
				openChar, openLen = f.char, f.length
				continue
			}
		}
		if op == "marker" && count == 0 {
			switch {
			case !html && line == "<!-- git-review-comments v1":
				markerOpen = true
			case !html && strings.HasPrefix(line, "<!-- git-review-comments "):
				badmarker = true
			case markerOpen && strings.HasPrefix(line, "context "):
				markers++
				token = line[len("context "):]
			}
			if markerOpen && line == "-->" {
				markerOpen = false
			}
		}
		if !html && statusHeading.MatchString(line) {
			count++
			heading = nr
			metadataAllowed = true
		}
		if scanmeta {
			switch {
			case !html && metadataAllowed && (nr == heading+1 || nr == heading+2) && strings.HasPrefix(line, "<!-- git-review-comment "):
				metadata = true
				if line != "<!-- git-review-comment v1" {
					badmeta = true
				}
			case metadata && line == "-->":
				flush()
			case metadata:
				p := strings.IndexByte(line, ' ')
				if p < 1 {
					badmeta = true
				} else {
					key := line[:p]
					if keys[key] {
						badmeta = true
					}
					keys[key] = true
					values[key] = line[p+1:]
				}
			case nr == heading+1 && !onlySpace(line):
				metadataAllowed = false
			}
		}
		for len(s) > 0 {
			if html {
				p := strings.Index(s, "-->")
				if p < 0 {
					break
				}
				s = s[p+3:]
				html = false
			} else {
				p := strings.Index(s, "<!--")
				if p < 0 {
					break
				}
				s = s[p+4:]
				html = true
			}
		}
	}
	if op == "marker" {
		if badmarker || markers > 1 || markerOpen {
			return "invalid", nil
		}
		if markers == 1 && !html {
			return token, nil
		}
		return "", nil
	}
	if html {
		return "", errors.New("html")
	}
	if op == "count" { // comments_scan: el número solo
		return strconv.Itoa(count), nil
	}
	var b strings.Builder
	b.WriteString("comments-count\t")
	b.WriteString(path)
	b.WriteByte('\t')
	b.WriteString(strconv.Itoa(count))
	b.WriteByte('\n')
	for i := 0; i < diagnostics; i++ {
		b.WriteString("comments-diagnostic\t")
		b.WriteString(path)
		b.WriteString("\tmetadata\t")
		b.WriteString(metaDiag)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

var statusHeading = regexp.MustCompile(`^## [0-9]+\.[ \t]*`)

type fenceInfo struct {
	ok     bool
	char   byte
	length int
	rest   string
}

func fenceOf(s string) fenceInfo {
	if s == "" {
		return fenceInfo{}
	}
	c := s[0]
	if c != '`' && c != '~' {
		return fenceInfo{}
	}
	i := 0
	for i < len(s) && s[i] == c {
		i++
	}
	if i < 3 {
		return fenceInfo{}
	}
	return fenceInfo{ok: true, char: c, length: i, rest: s[i:]}
}

func onlySpace(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' && s[i] != '\t' {
			return false
		}
	}
	return true
}

func flushMeta(values map[string]string, keys map[string]bool) bool {
	bad := false
	if values["base"] != "" || values["head"] != "" {
		if !hexOID(values["base"]) || !hexOID(values["head"]) {
			bad = true
		}
	}
	side := values["side"]
	if side != "" && side != "base" && side != "head" {
		bad = true
	}
	if side == "base" && values["base-path"] == "" {
		bad = true
	}
	if side == "head" && values["head-path"] == "" {
		bad = true
	}
	if keys["start"] || keys["end"] {
		if !positiveDec(values["start"]) || !positiveDec(values["end"]) || !orderedDec(values["start"], values["end"]) || side == "" {
			bad = true
		}
	}
	if keys["start-column"] || keys["end-column"] {
		if !keys["start"] || !keys["end"] || !positiveDec(values["start-column"]) || !positiveDec(values["end-column"]) {
			bad = true
		}
		if orderedDec(values["end"], values["start"]) && orderedDec(values["end-column"], values["start-column"]) {
			bad = true
		}
	}
	if keys["unversioned"] && values["unversioned"] != "1" {
		bad = true
	}
	if !encodedPathOK(values["base-path"]) || !encodedPathOK(values["head-path"]) {
		bad = true
	}
	return bad
}

func positiveDec(s string) bool {
	if s == "" {
		return false
	}
	zero := true
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		if s[i] != '0' {
			zero = false
		}
	}
	return !zero
}

func orderedDec(a, b string) bool {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return "x"+a <= "x"+b
}

func encodedPathOK(s string) bool {
	if strings.ContainsAny(s, "\t\r\n>") || strings.HasPrefix(s, "/") || strings.Contains(s, "//") {
		return false
	}
	for _, p := range strings.Split(s, "/") {
		if p == "." || p == ".." {
			return false
		}
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		if i+3 > len(s) {
			return false
		}
		switch s[i : i+3] {
		case "%25", "%09", "%0D", "%0A", "%3E":
			i += 2
		default:
			return false
		}
	}
	return true
}
