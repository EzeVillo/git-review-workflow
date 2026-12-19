package main

// wsfinish.go: el cierre en un repositorio de salida (`workspace finish
// --close`), al que llegan `finish --workspace [<dir>]` y el `finish` de un
// checkout administrado, y el `finish --abort` de ese cierre.
//
// El finish captura las ediciones del checkout (review_snapshot_worktree) y,
// si hay, el Shared preparado. Cada una es un commit de corrección sobre la
// punta, empaquetado con pack-objects: la cola. Crea el repositorio de salida
// (git init, fetch de la punta desde el gitdir del checkout, remoto del
// checkout de origen, read-tree de la punta) y repite la cola en él. Después
// registra la salida en la review (reviewworkspacepending y, al final,
// reviewworkspacefinish) y publica los comentarios con la entrega en modo
// workspace. La review queda abierta en su checkout; el undo no la toca.
//
// Fuera de lo cubierto vuelve al shell antes de escribir: --onto-source y
// --update-source (el journal de la rama de origen), un finish pendiente o
// trabado, step con reviewstep numérico, checkouts anidados, conflictos en el
// índice, atributos o conversión de fin de línea que podrían cambiar el
// Shared entregado, un resultado de comentarios anterior y las variables de
// configuración del entorno. Una repetición que choca en la salida termina
// como en el shell: progreso conflict y la salida pendiente.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// localRepoEnv es la lista de `git rev-parse --local-env-vars`: el shell las
// quita antes de entrar al repositorio de salida o a otro checkout.
var localRepoEnv = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	"GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE",
	"GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
	"GIT_SHALLOW_FILE", "GIT_COMMON_DIR",
}

type wsFinish struct {
	arg    string // --workspace <dir> tal como vino
	target string // reviewworkspace.finishtarget: source, update-source o ""
	active bool   // un cierre en un repositorio de salida
	abort  bool   // el abort de ese cierre
	input  bool   // record_finish_input: --workspace en el lugar

	output      string // el destino pedido, absoluto; vacío es allocate_finish_output
	stateRoot   string // $XDG_STATE_HOME/git-review/finishes
	env         []string
	remote      []string // workspace_remote_urls: «fetch <url>» y «push <url>»
	tipTree     string
	tree        string // el snapshot del checkout
	sharedTree  string
	shared      string // finish_shared
	delivery    string // finish_delivery
	finishInput string

	// Escritura.
	queue      string // workspace-edits.XXXXXX en el gitdir
	count      int
	replayFrom int    // 0 es 1: resume reanuda desde el progress
	replaySrc  string // vacío es queue: resume copia la cola del checkout de origen
	dest       string // el repositorio de salida
	retained   bool   // workspace_failed imprime la nota
	completed  string

	// Abort.
	undo   *wsUndo
	source *sourceUndo // el journal de un --onto-source/--update-source
}

type wsUndo struct {
	pointer, result     string
	previous            string // previous_result: absent o la generación a restaurar
	localSrc, sharedSrc string // "" = el documento retenido está ausente
	sharedBlob          []byte // el Shared entregado, del almacén de objetos
	conflict            bool   // el resultado conserva source-conflict
}

// ── Carga del cierre ────────────────────────────────────────────────────────

func (f *finCtx) loadWorkspace() (*finCtx, error) {
	r, w := f.r, f.ws
	cur := r.cur
	switch f.kind {
	case "fixes", "workspace":
	case "onto":
		w.target = "source"
	case "update":
		w.target = "update-source"
	default:
		return nil, unsupported{"workspace finish hacia el origen"}
	}
	for _, v := range []string{"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
		if _, ok := os.LookupEnv(v); ok {
			return nil, unsupported{"variable " + v}
		}
	}
	// load_active llama primero a require_not_finish_conflict y después a
	// require_not_pending_finish. El mensaje corto es el de ese guard.
	if r.key("reviewresume") == "conflict" {
		return nil, dieMsg("git review finish is mid-conflict; resolve the markers and run git review finish --resume first (or git review finish --abort)")
	}
	if r.key("reviewundohead") != "" {
		return nil, dieMsg("a previous finish on " + cur + " has not been resolved; run git review finish --abort (or git review abort) first")
	}
	if strings.ContainsAny(cur+f.src, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}
	mode, ok := r.cfg.lookup("branch." + cur + ".reviewmode")
	if !ok || mode == "" {
		mode = "whole"
	}
	if mode != "step" {
		for _, k := range []string{"reviewstart", "reviewcount", "reviewstep", "reviewreadstep", "reviewstepworkspaces"} {
			if r.key(k) != "" {
				return nil, unsupported{"claves de step con otro modo"}
			}
		}
	}
	switch mode {
	case "whole", "walk":
	case "step":
		if err := rejectNonTip(cur, r.key("reviewstep")); err != nil {
			return nil, err
		}
		r.src, r.tip = f.src, f.tip
		if _, err := r.loadStep(); err != nil {
			return nil, err
		}
	default:
		return nil, unsupported{"modo " + mode}
	}
	f.mode = mode
	if err := r.resolveStore(); err != nil {
		return nil, err
	}
	if err := f.loadPresent(); err != nil {
		return nil, err
	}
	if hist, err := f.historyError(cur); err != nil || hist != "" {
		return nil, unsupported{"historia que un workspace no admite"}
	}
	if w.target != "" {
		if err := f.loadSourceTarget(); err != nil {
			return nil, err
		}
	}
	w.input = r.key("reviewworkspacepath") == ""
	w.env = withoutEnv(localRepoEnv...)
	if err := w.loadDestination(); err != nil {
		return nil, err
	}
	scan, err := scanRepo("", f.top)
	if err != nil {
		return nil, err
	}
	if scan.hasGitlink || len(scan.nested) > 0 {
		return nil, unsupported{"checkout anidado en un workspace finish"}
	}
	f.scan = scan
	unmerged, code, err := git("ls-files", "--unmerged", "-z")
	if err != nil || code != 0 {
		return nil, unsupported{"ls-files --unmerged"}
	}
	if len(bytes.TrimRight(unmerged, "\x00")) > 0 {
		return nil, unsupported{"índice con conflictos"}
	}
	if w.tipTree, code, err = gitOut("rev-parse", "--verify", f.tip+"^{tree}"); err != nil || code != 0 {
		return nil, unsupported{"árbol de la punta"}
	}
	if err := f.captureEdits(); err != nil {
		return nil, err
	}
	f.lockBranch = cur
	if err := f.loadFinishComments(cur); err != nil {
		return nil, err
	}
	if err := f.planWorkspaceDelivery(); err != nil {
		return nil, err
	}
	if w.remote, err = f.workspaceRemote(); err != nil {
		return nil, err
	}
	w.active = true
	return f, nil
}

// loadDestination valida el destino como lo harían create_workspace y
// prepare_workspace_state_directory. Lo que el shell rechazaría vuelve a él.
func (w *wsFinish) loadDestination() error {
	if w.arg != "" {
		p := filepath.ToSlash(w.arg)
		if !filepath.IsAbs(p) && !strings.HasPrefix(p, "/") {
			cwd := os.Getenv("PWD")
			if wd, err := os.Getwd(); err == nil && (cwd == "" || !sameDir(cwd, wd)) {
				cwd = wd
			}
			p = filepath.ToSlash(cwd) + "/" + p
		}
		p = strings.TrimRight(p, "/")
		parent, leaf := filepath.Dir(p), filepath.Base(p)
		if leaf == "" || leaf == "." || leaf == ".." || leaf == "/" {
			return unsupported{"destino inválido"}
		}
		real, err := filepath.EvalSymlinks(parent)
		if err != nil {
			return unsupported{"el padre del destino no existe"}
		}
		if st, err := os.Stat(real); err != nil || !st.IsDir() {
			return unsupported{"el padre del destino no existe"}
		}
		if insideRepo(real, w.env) {
			return unsupported{"destino dentro de un repositorio"}
		}
		dest := strings.TrimRight(filepath.ToSlash(real), "/") + "/" + leaf
		if _, err := os.Lstat(dest); err == nil || !os.IsNotExist(err) {
			return unsupported{"el destino ya existe"}
		}
		w.output = dest
		return nil
	}
	root := os.Getenv("XDG_STATE_HOME")
	if root == "" {
		home := os.Getenv("HOME")
		if home == "" {
			return unsupported{"sin HOME"}
		}
		root = home + "/.local/state"
	}
	root = filepath.ToSlash(root) + "/git-review/finishes"
	ancestor := root
	for {
		if st, err := os.Stat(ancestor); err == nil && st.IsDir() {
			break
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return unsupported{"directorio de estado inaccesible"}
		}
		ancestor = parent
	}
	if insideRepo(ancestor, w.env) {
		return unsupported{"directorio de estado dentro de un repositorio"}
	}
	w.stateRoot = root
	return nil
}

func sameDir(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

// insideRepo: `git rev-parse --git-dir` sin las variables locales, desde dir.
func insideRepo(dir string, env []string) bool {
	cmd := gitCmd("rev-parse", "--git-dir")
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	return cmd.Run() == nil
}

// captureEdits es record_active_checkout del caso común: el snapshot del
// checkout y, en el lugar, el control de que HEAD y el índice no cambiaron.
func (f *finCtx) captureEdits() error {
	w := f.ws
	if f.prefix != "" {
		if err := os.Chdir(f.top); err != nil {
			return unsupported{"no se pudo entrar al toplevel"}
		}
	}
	if w.input {
		idx, code, err := gitOut("write-tree")
		if err != nil || code != 0 {
			return unsupported{"write-tree"}
		}
		w.finishInput = f.r.head + " " + idx
	}
	tree, err := f.snapshot()
	if err != nil {
		return unsupported{"snapshot del checkout"}
	}
	w.tree = tree
	if w.input {
		ref, _, _ := gitOut("symbolic-ref", "--quiet", "--short", "HEAD")
		head, code, err := gitOut("rev-parse", "--verify", "HEAD")
		idx, icode, ierr := gitOut("write-tree")
		if err != nil || code != 0 || ierr != nil || icode != 0 ||
			ref != f.r.cur || head+" "+idx != w.finishInput {
			return unsupported{"el checkout cambió durante la captura"}
		}
		w.finishInput += " " + tree + " " + f.tip
	}
	return nil
}

// planWorkspaceDelivery es record_active_shared_edit y decide la entrega.
func (f *finCtx) planWorkspaceDelivery() error {
	s, w := f.saveCtx, f.ws
	w.shared, w.delivery = "absent", "absent"
	if s.session == "" || s.context == "" {
		return nil
	}
	if f.present["refs/worktree/review-start/comments/"+s.context] {
		return unsupported{"revisiones de comentarios retenidas"}
	}
	// Un resultado anterior queda como previous_result (publish, como en
	// planDelivery).
	prior, err := s.priorResult()
	if err != nil {
		return err
	}
	if existsOrLink(s.ccDir + "/delivery") {
		return unsupported{"ya hay una entrega de comentarios"}
	}
	docs := []string{s.ccDir + "/local.md", s.ccDir + "/shared.md"}
	if prior != "" {
		docs = append(docs, prior+"/local.md", prior+"/shared.md")
	}
	if _, err := commentVersions(docs...); err != nil {
		return err
	}
	f.deliver = "unchanged"
	prepared, err := docRevision(s.r.format, s.ccDir+"/shared.md")
	if err != nil {
		return err
	}
	w.shared = prepared
	if prepared == "absent" {
		return nil
	}
	baseline, err := docRevision(s.r.format, s.ccDir+"/source-baseline.md")
	if err != nil {
		return err
	}
	if prepared == baseline {
		return nil
	}
	if existsOrLink(s.ccDir + "/source-conflict") {
		return unsupported{"conflicto de comentarios"}
	}
	// La entrada de la punta y los .gitattributes que podrían convertir el
	// Shared al escribirlo en la salida, en un solo ls-tree.
	out, code, err := git("--literal-pathspecs", "ls-tree", "--full-tree", f.tip, "--",
		".gitattributes", ".review/.gitattributes", ".review/comments.md")
	if err != nil || code != 0 {
		return unsupported{"ls-tree de la punta"}
	}
	baseBlob, mode := "absent", "100644"
	for _, line := range nonEmptyLines(string(out)) {
		meta, path, _ := strings.Cut(line, "\t")
		fields := strings.Fields(meta)
		if len(fields) != 3 {
			return unsupported{"ls-tree inesperado"}
		}
		switch path {
		case ".review/comments.md":
			if fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
				return unsupported{"destino de Shared que no es un archivo"}
			}
			baseBlob, mode = fields[2], fields[0]
		default:
			return unsupported{"atributos que podrían convertir el Shared"}
		}
	}
	for _, k := range []string{"core.autocrlf", "core.eol", "core.attributesfile"} {
		if v, ok := f.extra[k]; ok && !(k == "core.autocrlf" && v != "\x00novalue" && !boolValue(v) && v != "input") {
			return unsupported{"conversión de fin de línea"}
		}
	}
	if baseBlob != baseline {
		return unsupported{"base de Shared distinta de la punta"}
	}
	f.commentBlob, f.commentMode = prepared, mode
	f.deliver = "delivered"
	w.delivery = prepared
	return nil
}

// workspaceRemote es workspace_remote_urls: el remoto tal como lo resuelve el
// checkout que inició la review, con las rutas relativas a ese checkout.
func (f *finCtx) workspaceRemote() ([]string, error) {
	w := f.ws
	origin := f.r.storeDir()
	dir := ""
	if origin != f.r.gitdir {
		var root string
		if isRegularFile(origin + "/gitdir") {
			raw, err := os.ReadFile(origin + "/gitdir")
			if err != nil {
				return nil, unsupported{"gitdir del checkout de origen"}
			}
			dotgit := strings.TrimRight(string(raw), "\n")
			if !filepath.IsAbs(dotgit) && !strings.HasPrefix(dotgit, "/") {
				dotgit = origin + "/" + dotgit
			}
			root = filepath.ToSlash(filepath.Dir(dotgit))
		} else {
			out, code, err := gitOut("worktree", "list", "--porcelain")
			if err != nil || code != 0 {
				return nil, unsupported{"worktree list"}
			}
			first, _, _ := strings.Cut(out, "\n")
			root = strings.TrimPrefix(first, "worktree ")
			if root == first {
				return nil, unsupported{"worktree list inesperado"}
			}
		}
		got, err := w.gitIn(root, "rev-parse", "--absolute-git-dir")
		if err != nil || got != origin {
			return nil, unsupported{"checkout de origen del remoto"}
		}
		dir = root
	}
	remote := "origin"
	if v, ok := f.extra["reviewworkflow.remote"]; ok {
		if v == "\x00novalue" {
			return nil, unsupported{"reviewworkflow.remote sin valor"}
		}
		remote = v
	}
	fetch, err := w.gitIn(dir, "remote", "get-url", "--all", remote)
	if err != nil {
		remote = "origin"
		if fetch, err = w.gitIn(dir, "remote", "get-url", "--all", remote); err != nil {
			return nil, nil
		}
	}
	push, err := w.gitIn(dir, "remote", "get-url", "--push", "--all", remote)
	if err != nil {
		return nil, unsupported{"push URL del remoto"}
	}
	root, err := w.gitIn(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, unsupported{"toplevel del checkout de origen"}
	}
	var records []string
	for _, route := range []struct{ name, urls string }{{"fetch", fetch}, {"push", push}} {
		for _, url := range strings.Split(route.urls, "\n") {
			if url != "" && !strings.HasPrefix(url, "/") && !strings.HasPrefix(url, "\\") {
				head, _, _ := strings.Cut(url, "/")
				if !strings.Contains(head, ":") {
					url = root + "/" + url
				}
			}
			records = append(records, route.name+" "+url)
		}
	}
	return records, nil
}

// gitIn corre git en dir (vacío: el cwd) sin las variables locales del repo.
// Stderr se descarta: es lo que el shell manda a /dev/null o lo que hace
// volver a él.
func (w *wsFinish) gitIn(dir string, args ...string) (string, error) {
	cmd := gitCmd(args...)
	cmd.Dir, cmd.Env = dir, w.env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// ── Escritura del cierre ────────────────────────────────────────────────────

// wsFail imprime el error del shell y sale 1 (el die y su trap).
func wsFail(msg string) error {
	if msg != "" {
		fmt.Fprintln(os.Stderr, "error: "+msg)
	}
	return saveFailure{code: 1}
}

func (f *finCtx) writeWorkspace() (res finishResult, err error) {
	w := f.ws
	defer func() {
		if w.queue != "" {
			_ = os.RemoveAll(w.queue)
		}
		f.unlock()
	}()
	queue, _, err := scratchTemp(func() (string, error) { return mkdirTemp(f.r.gitdir + "/workspace-edits") })
	if err != nil {
		return finishResult{}, wsFail("")
	}
	w.queue = queue
	if w.output == "" {
		if err := os.MkdirAll(w.stateRoot, 0o777); err != nil {
			return finishResult{}, wsFail("")
		}
		parent, err := mkdirTemp(w.stateRoot + "/finish")
		if err != nil {
			return finishResult{}, wsFail("")
		}
		w.output = parent + "/edits"
	}
	// record_active_review_edits y record_active_shared_edit.
	w.count = 1
	if err := f.recordEdit(1, f.tip, w.tipTree, w.tree); err != nil {
		return finishResult{}, err
	}
	if w.delivery != "absent" {
		blob, err := gitW(nil, "hash-object", "-w", "--no-filters", "--", f.ccDir+"/shared.md")
		if err != nil {
			return finishResult{}, saveFailure{code: 1}
		}
		if blob != w.shared {
			return finishResult{}, wsFail("Shared preparation changed while exporting")
		}
		idx := w.queue + "/shared-index"
		env := []string{"GIT_INDEX_FILE=" + idx}
		if _, err := gitW(env, "read-tree", f.tip); err != nil {
			return finishResult{}, saveFailure{code: 1}
		}
		if _, err := gitW(env, "update-index", "--add", "--cacheinfo", f.commentMode+","+blob+",.review/comments.md"); err != nil {
			return finishResult{}, saveFailure{code: 1}
		}
		if w.sharedTree, err = gitW(env, "write-tree"); err != nil {
			return finishResult{}, saveFailure{code: 1}
		}
		w.count = 2
		if err := f.recordEdit(2, f.tip, w.tipTree, w.sharedTree); err != nil {
			return finishResult{}, err
		}
	}
	armUndo(func() {
		if w.retained {
			fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", shellPath(w.dest))
		}
		f.rememberOutput(w.output)
	})
	completed, err := f.createWorkspace()
	if err != nil {
		if w.retained {
			fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", shellPath(w.dest))
		}
		f.rememberOutput(w.output)
		return finishResult{}, err
	}
	shield()
	f.rememberOutput(completed)
	out, err := f.completeWorkspace(completed)
	if err != nil {
		return finishResult{}, err
	}
	return finishResult{stdout: out}, nil
}

// mkdirTemp es mktemp -d <prefijo>.XXXXXX.
func mkdirTemp(prefix string) (string, error) {
	for i := 0; i < 100; i++ {
		name := tempName(prefix)
		err := os.Mkdir(name, 0o700)
		if err == nil {
			return name, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("mktemp")
}

// commitTreeEnv es workspace_commit_tree: autor y fechas vacías («ahora»).
func (w *wsFinish) commitTreeEnv(base []string) []string {
	var env []string
	for _, e := range base {
		k, _, _ := strings.Cut(e, "=")
		if k != "GIT_AUTHOR_DATE" && k != "GIT_COMMITTER_DATE" {
			env = append(env, e)
		}
	}
	return append(env, "GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE=")
}

var workspaceCommitArgs = []string{"-c", "user.name=git review", "-c", "user.email=workspace@localhost",
	"-c", "commit.gpgSign=false", "commit-tree"}

// recordEdit es record_workspace_edit: un archivo vacío si no hay cambios; si
// no, el commit de corrección y su paquete.
func (f *finCtx) recordEdit(n int, base, baseTree, result string) error {
	w := f.ws
	path := w.queue + "/" + strconv.Itoa(n)
	if err := os.WriteFile(path, nil, 0o666); err != nil {
		return saveFailure{code: 1}
	}
	if baseTree == result {
		return nil
	}
	cmd := gitCmd(append(append([]string{}, workspaceCommitArgs...), result, "-p", base, "-m", "workspace finish correction")...)
	cmd.Env = w.commitTreeEnv(os.Environ())
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return saveFailure{code: 1}
	}
	edit := strings.TrimRight(out.String(), "\n")
	pack, err := os.Create(path + ".pack")
	if err != nil {
		return saveFailure{code: 1}
	}
	cmd = gitCmd("pack-objects", "--revs", "--stdout")
	cmd.Stdin = strings.NewReader(edit + "\n^" + base + "\n")
	cmd.Stdout, cmd.Stderr = pack, os.Stderr
	err = gitResult(cmd)
	if cerr := pack.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return saveFailure{code: 1}
	}
	if err := os.WriteFile(path, []byte(edit+"\n"), 0o666); err != nil {
		return saveFailure{code: 1}
	}
	return nil
}

// outGit corre git en el repositorio de salida, como el subshell de
// create_workspace: sin las variables locales, con GIT_DIR y GIT_WORK_TREE.
func (w *wsFinish) outCmd(extra []string, args ...string) *exec.Cmd {
	cmd := gitCmd(args...)
	cmd.Dir = w.dest
	env := append([]string{}, w.env...)
	// El checkout de origen de un --onto-source es un worktree enlazado: su
	// .git es un archivo y Git lo resuelve desde el directorio, como el cd
	// de review_enter_nested_worktree.
	if st, err := os.Lstat(w.dest + "/.git"); err != nil || st.IsDir() {
		env = append(env, "GIT_DIR="+w.dest+"/.git", "GIT_WORK_TREE="+w.dest)
	}
	cmd.Env = append(env, extra...)
	return cmd
}

func (w *wsFinish) outGit(args ...string) (string, error) {
	cmd := w.outCmd(nil, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", saveFailure{code: 1}
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func (w *wsFinish) outQuiet(args ...string) (string, int) {
	cmd := w.outCmd(nil, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return "", exit.ExitCode()
	}
	if err != nil {
		return "", -1
	}
	return strings.TrimRight(out.String(), "\n"), 0
}

// createWorkspace es create_workspace <salida> <punta> <punta> review-fixes.
func (f *finCtx) createWorkspace() (string, error) {
	w := f.ws
	dest := w.output
	if w.arg == "" {
		// allocate_finish_output: el padre es un mktemp recién creado.
		parent := filepath.ToSlash(filepath.Dir(dest))
		real, err := filepath.EvalSymlinks(parent)
		if err != nil {
			return "", wsFail("workspace parent directory does not exist")
		}
		dest = strings.TrimRight(filepath.ToSlash(real), "/") + "/" + filepath.Base(dest)
		if insideRepo(real, w.env) {
			return "", wsFail("choose a directory outside existing Git repositories")
		}
	}
	if err := os.Mkdir(dest, 0o777); err != nil {
		return "", wsFail("workspace destination must be a new directory")
	}
	w.dest, w.retained = dest, true
	hash := "sha1"
	if len(f.tip) == 64 {
		hash = "sha256"
	}
	cmd := w.outCmd([]string{"GIT_DEFAULT_HASH=" + hash}, "init", "-q", "--template=")
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if gitResult(cmd) != nil {
		return "", saveFailure{code: 1}
	}
	if _, err := w.outGit("-c", "core.hooksPath=/dev/null", "fetch", "-q", "--no-tags", "--update-shallow",
		"--upload-pack=git -c uploadpack.allowAnySHA1InWant=true upload-pack", "--",
		f.r.gitdir, f.tip, f.tip, f.tip, f.tip); err != nil {
		return "", err
	}
	trees, err := w.outGit("rev-parse", "--revs-only", f.tip+"^{tree}", f.tip+"^{tree}", f.tip+"^{tree}", f.tip+"^{tree}", "--")
	if err != nil {
		return "", err
	}
	if trees != strings.Repeat(w.tipTree+"\n", 3)+w.tipTree {
		return "", wsFail("the imported commits differ from the selected workspace trees")
	}
	if err := w.installRemote(); err != nil {
		return "", err
	}
	if _, err := w.outGit("symbolic-ref", "HEAD", "refs/heads/review-fixes"); err != nil {
		return "", err
	}
	if _, err := w.outGit("-c", "core.hooksPath=/dev/null", "update-ref", "HEAD", f.tip); err != nil {
		return "", err
	}
	if _, err := w.outGit("-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "read-tree", "-m", "-u", f.tip); err != nil {
		return "", err
	}
	idx, err := w.outGit("-c", "core.hooksPath=/dev/null", "write-tree")
	if err != nil {
		return "", err
	}
	if idx != w.tipTree {
		return "", wsFail("the workspace index differs from the selected tree")
	}
	if ok, err := w.verifyTree(); err != nil || !ok {
		return "", wsFail("the filesystem could not represent the checkout exactly")
	}
	s := f.saveCtx
	cfg := [][2]string{
		{"reviewworkspace.finishowner", f.r.gitdir},
		{"reviewworkspace.finishsource", f.r.cur},
		{"reviewworkspace.finishsession", s.session},
		{"reviewworkspace.finishshared", w.shared},
		{"reviewworkspace.finishdelivery", w.delivery},
	}
	if w.target != "" {
		cfg = append(cfg, [2]string{"reviewworkspace.finishtarget", w.target})
	}
	if w.finishInput != "" {
		cfg = append(cfg, [2]string{"reviewworkspace.finishinput", w.finishInput})
	}
	for _, kv := range cfg {
		if _, err := w.outGit("config", "--local", kv[0], kv[1]); err != nil {
			return "", err
		}
	}
	if err := f.applyQueue(); err != nil {
		return "", err
	}
	return w.outGit("rev-parse", "--show-toplevel")
}

// installRemote es install_workspace_remote.
func (w *wsFinish) installRemote() error {
	if len(w.remote) == 0 {
		return nil
	}
	for _, route := range []string{"fetch", "push"} {
		key, args := "remote.origin.url", []string{"remote", "get-url", "--all", "origin"}
		if route == "push" {
			key, args = "remote.origin.pushurl", []string{"remote", "get-url", "--push", "--all", "origin"}
		}
		var urls []string
		for _, rec := range w.remote {
			if u, ok := strings.CutPrefix(rec, route+" "); ok {
				urls = append(urls, u)
			}
		}
		want := strings.TrimRight(strings.Join(urls, "\n"), "\n")
		if cur, code := w.outQuiet(args...); code == 0 && cur == want {
			continue
		}
		for _, u := range strings.Split(want, "\n") {
			if _, err := w.outGit("config", "--local", "--add", key, u); err != nil {
				return err
			}
		}
		if cur, code := w.outQuiet(args...); code != 0 || cur != want {
			return wsFail("could not preserve the effective workspace " + route + " URLs")
		}
	}
	return nil
}

// verifyTree es verify_workspace_tree: el índice sin gitlinks ni rutas
// skip-worktree, contra lo que Git lista en el disco con un índice vacío.
func (w *wsFinish) verifyTree() (bool, error) {
	cmd := w.outCmd(nil, "diff-files", "--quiet", "--ignore-submodules=all", "--")
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if cmd.Run() != nil {
		return false, nil
	}
	raw, err := w.outGit("-c", "core.quotePath=true", "ls-files", "-t", "--stage")
	if err != nil {
		return false, err
	}
	var index []string
	for _, line := range nonEmptyLines(raw) {
		meta, path, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(meta, "S ") || (len(meta) > 2 && strings.HasPrefix(meta[2:], "160000 ")) {
			continue
		}
		index = append(index, path)
	}
	gitdir, err := w.outGit("rev-parse", "--absolute-git-dir")
	if err != nil {
		return false, err
	}
	empty := gitdir + "/workspace-verify.empty-index"
	cmd = w.outCmd([]string{"GIT_INDEX_FILE=" + empty}, "-c", "core.quotePath=true", "-c", "core.ignoreCase=false", "ls-files", "--others")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if gitResult(cmd) != nil {
		return false, saveFailure{code: 1}
	}
	disk := nonEmptyLines(out.String())
	sortC(index)
	sortC(disk)
	return strings.Join(index, "\n") == strings.Join(disk, "\n"), nil
}

// sortC ordena por bytes, como LC_ALL=C sort.
func sortC(xs []string) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}

// applyQueue es apply_workspace_queue con la cola de formato tree.
func (f *finCtx) applyQueue() error {
	w := f.ws
	q := w.dest + "/.git/review-workspace-finish"
	if err := os.Mkdir(q, 0o777); err != nil {
		return saveFailure{code: 1}
	}
	if err := os.WriteFile(q+"/format", []byte("tree\n"), 0o666); err != nil {
		return saveFailure{code: 1}
	}
	// resume copia desde queue_first y de la cola que ya está en el checkout
	// de origen. Cero conserva el cierre, que siempre arranca en 1.
	first := 1
	if w.replayFrom > 0 {
		first = w.replayFrom
	}
	src := w.queue
	if w.replaySrc != "" {
		src = w.replaySrc
	}
	for i := first; i <= w.count; i++ {
		name := strconv.Itoa(i)
		if err := injectArgs("cp", src+"/"+name, q+"/"+name); err != nil {
			return saveFailure{code: 1}
		}
		if err := copyFile(src+"/"+name, q+"/"+name); err != nil {
			return saveFailure{code: 1}
		}
		if st, err := os.Stat(q + "/" + name); err == nil && st.Size() > 0 {
			if err := injectArgs("cp", src+"/"+name+".pack", q+"/"+name+".pack"); err != nil {
				return saveFailure{code: 1}
			}
			if err := copyFile(src+"/"+name+".pack", q+"/"+name+".pack"); err != nil {
				return saveFailure{code: 1}
			}
		}
	}
	if _, err := w.outGit("-c", "core.hooksPath=/dev/null", "update-ref", "refs/review-workspace/finish-tip", f.tip); err != nil {
		return err
	}
	progress := func(i int, phase string) error {
		if err := os.WriteFile(q+"/progress.next", []byte(fmt.Sprintf("%d %d %s\n", i, w.count, phase)), 0o666); err != nil {
			return saveFailure{code: 1}
		}
		if err := injectArgs("mv", "-f", q+"/progress.next", q+"/progress"); err != nil {
			return saveFailure{code: 1}
		}
		if err := os.Rename(q+"/progress.next", q+"/progress"); err != nil {
			return saveFailure{code: 1}
		}
		return nil
	}
	i := first
	if err := progress(i, "ready"); err != nil {
		return err
	}
	for ; i <= w.count; i++ {
		name := q + "/" + strconv.Itoa(i)
		if st, err := os.Stat(name); err == nil && st.Size() > 0 {
			starting, err := w.outGit("-c", "core.hooksPath=/dev/null", "write-tree")
			if err != nil {
				return err
			}
			if err := progress(i, "applying"); err != nil {
				return err
			}
			if err := w.replay(name, starting); err != nil {
				return w.replayFailed(i, starting, progress)
			}
		}
		if err := progress(i+1, "ready"); err != nil {
			return err
		}
	}
	if ok, err := w.verifyTree(); err != nil || !ok {
		return wsFail("the filesystem could not represent the finished index exactly")
	}
	finished, err := w.outGit("-c", "core.hooksPath=/dev/null", "write-tree")
	if err != nil {
		return err
	}
	if _, err := w.outGit("-c", "core.hooksPath=/dev/null", "update-ref", "refs/review-workspace/finish-tree", finished); err != nil {
		return err
	}
	return progress(i, "complete")
}

// replayFailed es la salida de apply_workspace_queue cuando una corrección no
// se repite: un conflicto queda para `finish --resume`; si la salida no
// cambió, la entrada vuelve a ready.
func (w *wsFinish) replayFailed(i int, starting string, progress func(int, string) error) error {
	unmerged, err := w.outGit("ls-files", "--unmerged")
	if err != nil {
		return err
	}
	if unmerged != "" {
		if err := progress(i+1, "conflict"); err != nil {
			return err
		}
		return wsFail("resolve and stage the conflict, then run git review finish --resume from the original review")
	}
	tree, err := w.outGit("-c", "core.hooksPath=/dev/null", "write-tree")
	if err != nil {
		return err
	}
	cmd := w.outCmd(nil, "diff-files", "--quiet", "--ignore-submodules=all", "--")
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if tree != starting || cmd.Run() != nil {
		return wsFail("replay failed after changing the output; inspect it and retry finish from the original workspaces")
	}
	if err := progress(i, "ready"); err != nil {
		return err
	}
	return wsFail("could not replay the correction; git review finish --resume can retry it")
}

// replay es replay_workspace_edit del formato tree.
func (w *wsFinish) replay(name, starting string) error {
	pack, err := os.Open(name + ".pack")
	if err != nil {
		return err
	}
	cmd := w.outCmd(nil, "index-pack", "--stdin")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = pack, io.Discard, os.Stderr
	err = gitResult(cmd)
	pack.Close()
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	incoming := strings.TrimRight(string(raw), "\n")
	info, err := w.outGit("show", "-s", "--format=%P %T", incoming)
	if err != nil {
		return err
	}
	parts := strings.Fields(info)
	if len(parts) != 2 {
		return errors.New("corrección inesperada")
	}
	base, incomingTree := parts[0], parts[1]
	baseTree, err := w.outGit("rev-parse", "--verify", base+"^{tree}")
	if err != nil {
		return err
	}
	if starting == baseTree {
		_, err := w.outGit("-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "read-tree", "-m", "-u", starting, incomingTree)
		return err
	}
	cmd = w.outCmd(nil, append(append([]string{}, workspaceCommitArgs...), starting, "-p", base, "-m", "workspace finish current tree")...)
	cmd.Env = w.commitTreeEnv(cmd.Env)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return err
	}
	ours := strings.TrimRight(out.String(), "\n")
	cmd = w.outCmd(nil, "-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "-c", "merge.renames=true",
		"-c", "merge.renormalize=false", "merge-recursive", base, "--", ours, incoming)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return gitResult(cmd)
}

// rememberOutput es remember_active_finish_output: si la salida es de esta
// review, la deja registrada como recuperable.
func (f *finCtx) rememberOutput(path string) {
	w := f.ws
	if st, err := os.Stat(path + "/.git"); err != nil || !st.IsDir() {
		return
	}
	saved := w.dest
	w.dest = path
	top, ok := f.finishOutput()
	w.dest = saved
	if !ok {
		return
	}
	gitQuiet("config", "branch."+f.r.cur+".reviewworkspacepending", top)
}

// finishOutput es enter_active_finish_output: la salida pertenece a esta
// review (dueño, review, sesión y punta) y su progreso se puede leer. Devuelve
// su toplevel.
func (f *finCtx) finishOutput() (string, bool) {
	w := f.ws
	cmd := w.outCmd(nil, "config", "--local", "--get-regexp", `^reviewworkspace\.finish(owner|source|session)$`)
	cmd.Env = withoutGitDir(cmd.Env)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	_ = cmd.Run()
	got := map[string]string{}
	for _, line := range nonEmptyLines(out.String()) {
		k, v, _ := strings.Cut(line, " ")
		got[k] = v
	}
	if got["reviewworkspace.finishowner"] != f.r.gitdir || got["reviewworkspace.finishsource"] != f.r.cur ||
		got["reviewworkspace.finishsession"] != f.session {
		return "", false
	}
	cmd = w.outCmd(nil, "rev-parse", "--verify", "--quiet", "refs/review-workspace/finish-tip")
	cmd.Env = withoutGitDir(cmd.Env)
	out.Reset()
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	if cmd.Run() != nil || strings.TrimRight(out.String(), "\n") != f.tip {
		return "", false
	}
	raw, err := os.ReadFile(w.dest + "/.git/review-workspace-finish/progress")
	if err != nil {
		return "", false
	}
	if fields := strings.Fields(string(raw)); len(fields) < 3 {
		return "", false
	}
	cmd = w.outCmd(nil, "rev-parse", "--show-toplevel")
	cmd.Env = withoutGitDir(cmd.Env)
	out.Reset()
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	if cmd.Run() != nil {
		return "", false
	}
	return strings.TrimRight(out.String(), "\n"), true
}

// withoutGitDir: review_enter_nested_worktree entra a la carpeta sin
// GIT_DIR ni GIT_WORK_TREE; Git descubre el repositorio.
func withoutGitDir(env []string) []string {
	var out []string
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		if k != "GIT_DIR" && k != "GIT_WORK_TREE" {
			out = append(out, e)
		}
	}
	return out
}

// completeWorkspace es complete_active_workspace_review sin destino de origen
// y sin un Shared ya liberado.
func (f *finCtx) completeWorkspace(completed string) ([]byte, error) {
	w, s := f.ws, f.saveCtx
	prepared := "absent"
	if s.ccDir != "" {
		rev, err := docRevision(f.r.format, s.ccDir+"/shared.md")
		if err != nil {
			return nil, saveFailure{code: 1}
		}
		prepared = rev
	}
	if w.shared != prepared {
		return nil, wsFail("prepared Shared comments changed since this workspace was created")
	}
	if w.delivery != "absent" {
		if _, err := f.workspaceSharedEntry(completed); err != nil {
			return nil, err
		}
	}
	if ref, code, err := gitOut("symbolic-ref", "--quiet", "--short", "HEAD"); err != nil || code != 0 || ref != f.r.cur {
		return nil, wsFail("review branch changed during finish")
	}
	deliveryBranch := "review-fixes"
	if w.target != "" {
		// Un cierre nuevo: no hay reviewworkspace.publishedcheckout que
		// reutilizar, así que siempre publica.
		published, err := f.publishSource(completed)
		if err != nil {
			return nil, err
		}
		saved := w.dest
		w.dest = completed
		_, err = w.outGit("config", "--local", "reviewworkspace.publishedcheckout", published)
		w.dest = saved
		if err != nil {
			return nil, err
		}
		completed = published
		deliveryBranch = f.src
	}
	if s.context != "" {
		state, entry := "unchanged", ""
		if w.delivery != "absent" {
			var err error
			if entry, err = f.workspaceSharedEntry(completed); err != nil {
				return nil, err
			}
			state = "delivered"
		}
		if err := f.writeWorkspaceDelivery(state, deliveryBranch, entry, completed); err != nil {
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
		return nil, saveFailure{code: 1}
	}
	if code, err := gitExit("config", "--unset-all", "branch."+f.r.cur+".reviewworkspacepending"); err != nil || (code != 0 && code != 5) {
		return nil, saveFailure{code: 1}
	}
	return []byte(completed + "\n"), nil
}

// workspaceSharedEntry es comments_workspace_shared_entry: la entrada staged
// en la salida es el blob congelado y el archivo tiene esos bytes.
func (f *finCtx) workspaceSharedEntry(root string) (string, error) {
	w := f.ws
	saved := w.dest
	w.dest = root
	defer func() { w.dest = saved }()
	cmd := w.outCmd(nil, "ls-files", "--stage", "--", ".review/comments.md")
	cmd.Env = withoutGitDir(cmd.Env)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if gitResult(cmd) != nil {
		return "", saveFailure{code: 1}
	}
	entry := strings.TrimRight(out.String(), "\n")
	stage := w.delivery + " 0\t.review/comments.md"
	if entry != "100644 "+stage && entry != "100755 "+stage {
		return "", wsFail("the staged Shared comments differ from the prepared delivery")
	}
	rev, err := docRevision(f.r.format, root+"/.review/comments.md")
	if err != nil || rev != w.delivery {
		// Sin atributos ni conversión (planWorkspaceDelivery), los bytes
		// distintos son un cambio después del stage.
		return "", wsFail("Shared changed after staging; the preparation was preserved")
	}
	return entry, nil
}

// writeWorkspaceDelivery es comments_delivery_state … workspace sin un
// registro anterior: index_entry absent.
func (f *finCtx) writeWorkspaceDelivery(state, branch, staged, root string) error {
	body := fmt.Sprintf("state\t%s\nbranch\t%s\nsource_branch\t%s\nroot\t%s\nindex_entry\t%s\nstaged_entry\t%s\nworkspace\t1\n",
		state, branch, f.r.cur, root, "absent", staged)
	path := f.ccDir + "/delivery"
	tmp, err := createTemp(path + ".candidate")
	if err != nil {
		return saveFailure{code: 1}
	}
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		_ = os.Remove(tmp)
		return saveFailure{code: 1}
	}
	if err := os.Rename(tmp, path); err != nil {
		return saveFailure{code: 1}
	}
	return nil
}

// releaseWorkspaceShared es comments_release_shared de una entrega en modo
// workspace: la entrada staged de la salida y después el documento.
func (f *finCtx) releaseWorkspaceShared(completed string) error {
	s := f.saveCtx
	result, err := f.publishedResult()
	if err != nil || result == "" {
		return err
	}
	loc, err := s.manifestField(result+"/manifest", "shared_location")
	if err != nil {
		return saveFailure{code: 1}
	}
	if loc != "repository" {
		return nil
	}
	rev, err := s.manifestField(result+"/manifest", "shared_revision")
	if err != nil {
		return saveFailure{code: 1}
	}
	state, err := s.manifestField(result+"/delivery", "state")
	if err != nil {
		return saveFailure{code: 1}
	}
	if state == "delivered" {
		staged, err := s.manifestField(result+"/delivery", "staged_entry")
		if err != nil {
			return saveFailure{code: 1}
		}
		if blob := deliveryBlob(staged); blob == "" || rev != blob {
			return wsFail("Shared delivery does not match its published revision; the preparation was preserved")
		}
		entry, err := f.workspaceSharedEntry(completed)
		if err != nil {
			return err
		}
		if entry != staged {
			return saveFailure{code: 1}
		}
	}
	shared := s.ccDir + "/shared.md"
	if !isRegularFile(shared) {
		return nil
	}
	if blobID(s.r.format, mustRead(shared)) != rev {
		fmt.Fprintln(os.Stderr, "error: comments document is stale")
		if err := f.writeWorkspacePending(); err != nil {
			return err
		}
		return saveFailure{code: 1}
	}
	if err := os.Remove(shared); err != nil {
		return saveFailure{code: 1}
	}
	return nil
}

// writeWorkspacePending es comments_delivery_state pending sobre el registro
// en modo workspace: conserva branch, root y las entradas; ya no es workspace.
func (f *finCtx) writeWorkspacePending() error {
	s := f.saveCtx
	fields := map[string]string{}
	for _, k := range []string{"branch", "source_branch", "root", "index_entry", "staged_entry"} {
		v, err := s.manifestField(f.ccDir+"/delivery", k)
		if err != nil {
			return saveFailure{code: 1}
		}
		fields[k] = v
	}
	body := fmt.Sprintf("state\tpending\nbranch\t%s\nsource_branch\t%s\nroot\t%s\nindex_entry\t%s\nstaged_entry\t%s\n",
		fields["branch"], fields["source_branch"], fields["root"], fields["index_entry"], fields["staged_entry"])
	path := f.ccDir + "/delivery"
	tmp, err := createTemp(path + ".candidate")
	if err != nil {
		return saveFailure{code: 1}
	}
	if os.WriteFile(tmp, []byte(body), 0o600) != nil || os.Rename(tmp, path) != nil {
		return saveFailure{code: 1}
	}
	return nil
}

// ── Abort del cierre ────────────────────────────────────────────────────────

// loadWorkspaceAbort es el `finish --abort` de una review con
// reviewworkspacefinish o reviewworkspacepending en HEAD. La salida no se
// toca: se reabre la review deshaciendo la publicación de comentarios.
func (f *finCtx) loadWorkspaceAbort() (*finCtx, error) {
	r := f.r
	cur := r.cur
	if strings.ContainsAny(cur, globChars) {
		return nil, unsupported{"nombre de rama con comodines"}
	}
	if err := r.resolveStore(); err != nil {
		return nil, err
	}
	// review_workspace_source_undo_record: el journal de un --onto-source, o
	// una salida que es un checkout enlazado de este repositorio.
	source, err := f.loadSourceUndo()
	if err != nil {
		return nil, err
	}
	f.ws.source = source
	if path := r.key("reviewworkspacefinish"); path != "" && source == nil {
		st, err := os.Lstat(path + "/.git")
		switch {
		case err == nil && !st.IsDir():
			return nil, unsupported{"workspace finish en un checkout enlazado"}
		case err != nil && !os.IsNotExist(err):
			return nil, unsupported{"salida ilegible"}
		case err != nil:
			if _, derr := os.Stat(path); derr == nil {
				return nil, unsupported{"salida sin repositorio"}
			}
		}
	}
	f.lockBranch = cur
	if err := f.loadFinishComments(cur); err != nil {
		return nil, err
	}
	if err := f.planWorkspaceUndo(); err != nil {
		return nil, err
	}
	f.ws.abort = true
	return f, nil
}

// planWorkspaceUndo es comments_plan_finish_undo … workspace. Sólo cubre el
// resultado de un primer finish de esta sesión (previous_result absent).
func (f *finCtx) planWorkspaceUndo() error {
	s := f.saveCtx
	if s.session == "" || s.context == "" {
		return nil
	}
	pointer := s.cmRoot + "/results/" + s.context + "/current"
	if !existsOrLink(pointer) {
		return nil
	}
	if !isRegularFile(pointer) {
		return unsupported{"resultado de comentarios inseguro"}
	}
	raw, err := os.ReadFile(pointer)
	if err != nil {
		return unsupported{"resultado de comentarios ilegible"}
	}
	gen := strings.TrimRight(string(raw), "\n")
	if !validToken(gen) {
		return unsupported{"resultado de comentarios inválido"}
	}
	result := s.cmRoot + "/results/" + s.context + "/" + gen
	if !isRegularFile(result + "/manifest") {
		return unsupported{"resultado de comentarios incompleto"}
	}
	sess, err := s.manifestField(result+"/manifest", "session")
	if err != nil {
		return err
	}
	if sess != s.session {
		f.ws.undo = &wsUndo{}
		return nil
	}
	prev, err := s.manifestField(result+"/manifest", "previous_result")
	if err != nil || prev == "" {
		return unsupported{"límite de comentarios ausente"}
	}
	if err := s.validPrevious(prev); err != nil {
		return err
	}
	u := &wsUndo{pointer: pointer, result: result, previous: prev}
	loc, err := s.manifestField(result+"/manifest", "shared_location")
	if err != nil {
		return err
	}
	sharedSource, sharedBoundary := result+"/shared.md", ""
	if sharedBoundary, err = s.manifestField(result+"/manifest", "shared_revision"); err != nil {
		return err
	}
	if loc == "repository" {
		rev := sharedBoundary
		sharedBoundary = "absent"
		if rev != "absent" {
			if !validToken(rev) {
				return unsupported{"revisión de Shared inválida"}
			}
			blob, bcode, berr := git("cat-file", "blob", rev)
			if berr != nil || bcode != 0 {
				return unsupported{"Shared entregado ausente del almacén"}
			}
			if blobID(f.r.format, blob) != rev {
				return unsupported{"Shared entregado ilegible"}
			}
			u.sharedBlob = blob
			sharedSource = ""
		}
	}
	localBoundary, err := s.manifestField(result+"/manifest", "local_revision")
	if err != nil {
		return err
	}
	if err := revisionBoundary(f.r.format, result+"/local.md", s.ccDir+"/local.md", localBoundary); err != nil {
		return err
	}
	if sharedSource != "" {
		if err := revisionBoundary(f.r.format, sharedSource, s.ccDir+"/shared.md", sharedBoundary); err != nil {
			return err
		}
		if isRegularFile(sharedSource) {
			u.sharedSrc = sharedSource
		}
	} else {
		dst, err := docRevision(f.r.format, s.ccDir+"/shared.md")
		if err != nil {
			return err
		}
		if dst != "absent" && dst != blobID(f.r.format, u.sharedBlob) {
			return unsupported{"la preparación cambió después del finish"}
		}
	}
	if isRegularFile(result + "/local.md") {
		u.localSrc = result + "/local.md"
	}
	u.conflict = existsOrLink(result + "/source-conflict")
	f.ws.undo = u
	return nil
}

// writeWorkspaceAbort sigue el orden del shell: restaura la preparación,
// retira la publicación, borra la entrega, la ref de undo del Shared y las
// claves del cierre.
func (f *finCtx) writeWorkspaceAbort() (finishResult, error) {
	s, u := f.saveCtx, f.ws.undo
	defer f.unlock()
	shield()
	if u != nil && u.pointer != "" {
		restore := func(doc string, data []byte, ok bool) error {
			dest := s.ccDir + "/" + doc + ".md"
			if !ok {
				if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
					return saveFailure{code: 1}
				}
				return nil
			}
			tmp, err := createTemp(dest + ".candidate")
			if err != nil {
				return saveFailure{code: 1}
			}
			if os.WriteFile(tmp, data, 0o600) != nil || os.Rename(tmp, dest) != nil {
				return saveFailure{code: 1}
			}
			return nil
		}
		if err := restore("local", mustRead(u.localSrc), u.localSrc != ""); err != nil {
			return finishResult{}, err
		}
		switch {
		case u.sharedBlob != nil:
			if err := restore("shared", u.sharedBlob, true); err != nil {
				return finishResult{}, err
			}
		default:
			if err := restore("shared", mustRead(u.sharedSrc), u.sharedSrc != ""); err != nil {
				return finishResult{}, err
			}
		}
		if !u.conflict {
			if err := os.Remove(s.ccDir + "/source-conflict"); err != nil && !os.IsNotExist(err) {
				return finishResult{}, saveFailure{code: 1}
			}
		}
	}
	// review_undo_workspace_source apply, entre restaurar la preparación y
	// retirar la publicación.
	if err := f.applySourceUndo(f.ws.source); err != nil {
		return finishResult{}, err
	}
	if u != nil && u.pointer != "" {
		if u.previous == "absent" {
			if err := os.Remove(u.pointer); err != nil {
				return finishResult{}, saveFailure{code: 1}
			}
		} else {
			// comments_retract_finish_result hacia la generación anterior.
			before, err := os.ReadFile(u.pointer)
			if err != nil {
				return finishResult{}, saveFailure{code: 1}
			}
			if err := f.retractTo(&undoPlan{pointer: u.pointer, previous: u.previous}, before); err != nil {
				return finishResult{}, err
			}
		}
	}
	if s.session != "" && s.context != "" {
		if err := os.Remove(s.ccDir + "/delivery"); err != nil && !os.IsNotExist(err) {
			return finishResult{}, saveFailure{code: 1}
		}
	}
	if _, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "update-ref", "-d",
		"refs/review-undo/"+strings.TrimPrefix(f.r.cur, "review/")+"/shared"); err != nil {
		return finishResult{}, saveFailure{code: 1}
	}
	for _, k := range []string{"reviewworkspacesourceundo", "reviewworkspacepending", "reviewworkspacefinish"} {
		if f.r.key(k) == "" {
			continue
		}
		if code, err := gitExit("config", "--unset-all", "branch."+f.r.cur+"."+k); err != nil || (code != 0 && code != 5) {
			return finishResult{}, saveFailure{code: 1}
		}
	}
	return finishResult{stdout: []byte("aborted workspace finish; review reopened on " + f.r.cur + "\n")}, nil
}
