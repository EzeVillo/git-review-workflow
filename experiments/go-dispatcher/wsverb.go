package main

// wsverb.go: checkout, finish, resume y launch de `workspace`.
//
// checkout de un workspace aislado crea otro checkout del rango pinado. Fuera
// de un workspace, reviewstep=tip rechaza porque el PR ya está en el checkout;
// un reviewstep numérico vuelve al shell antes de crear nada.
//
// finish exporta las ediciones a un repo review-fixes. Dentro de un workspace
// aislado combina ese checkout y los que se le pasan. En una review activa
// (whole, walk o step en la punta, sin --with-shared ni --close) saca una sola
// corrección de la punta. El cierre de la review y el step numérico vuelven
// al shell antes de escribir. resume rehace la cola tree desde el progress;
// el formato patch vuelve al shell antes del commit de checkpoint.
//
// launch arma el worktree y después corre el verbo en shell ahí dentro: el
// log queda en una sola línea de workspace. Un fallo posterior al mktemp
// imprime la nota de archivos retenidos y no vuelve al shell.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const workspaceUsage = `usage: git review workspace open [--step] [--read-only] <new-directory> -- <base> <target>
       git review workspace (status | next | prev | diff)
       git review workspace finish <new-directory> [<other-workspace>...]
       git review workspace finish --with-shared <new-directory>
       git review workspace resume <new-directory>

Open an independent review workspace. Use --step to read a commit at a time.
Next and Previous move the reading cursor. The checkout contains the entire
selected range for editing and testing. Finish stages edits on the reviewed
tip in a new directory. From an active review, use --with-shared to include
prepared Shared comments. Resume a conflicted finish from its output directory
after staging your resolution. Previous directories remain available.
`

func workspaceCheckout(args []string) error {
	porcelain := false
	if len(args) > 0 && args[0] == "--porcelain" {
		porcelain = true
		args = args[1:]
	}
	if len(args) > 1 {
		return dieMsg("checkout expects at most one new directory")
	}
	// El stderr queda visible: fuera de un repo el shell muestra el fatal de
	// este show-ref y después el de symbolic-ref.
	exists, err := refSeen("refs/review-workspace/base")
	if err != nil {
		return err
	}
	var top string
	if !exists {
		dir := ""
		if len(args) == 1 {
			dir = args[0]
		}
		top, err = checkoutActiveReview(dir)
	} else {
		if len(args) != 1 {
			return dieMsg("checkout expects a new directory in an isolated workspace")
		}
		top, err = checkoutIsolated(args[0])
	}
	if err != nil {
		return err
	}
	if porcelain {
		fmt.Printf("step-checkout\t%s\n", top)
	} else {
		fmt.Printf("%s\n", top)
	}
	return nil
}

// checkoutActiveReview es checkout_review_step cuando reviewstep es tip: el
// PR completo ya está en el checkout y no se crea un directorio. Un step
// numérico, ya validado como tal, vuelve al shell antes del lock.
func checkoutActiveReview(dir string) (string, error) {
	cur, err := headBranch()
	if err != nil {
		return "", err
	}
	if cur == "" {
		fmt.Fprintln(os.Stderr, "error: not on a branch")
		return "", verbExit{code: 1}
	}
	if !strings.HasPrefix(cur, "review/") {
		fmt.Fprintf(os.Stderr, "error: not on a review/* branch (HEAD is %s)\n", cur)
		return "", verbExit{code: 2}
	}
	mode, err := cfgGet("branch." + cur + ".reviewmode")
	if err != nil {
		return "", err
	}
	if mode != "step" {
		fmt.Fprintf(os.Stderr, "error: %s was not started with git review start --step or a walkthrough\n", cur)
		return "", verbExit{code: 1}
	}
	src, err := cfgGet("branch." + cur + ".reviewsource")
	if err != nil {
		return "", err
	}
	tip, err := cfgGet("branch." + cur + ".reviewtip")
	if err != nil {
		return "", err
	}
	start, err := cfgGet("branch." + cur + ".reviewstart")
	if err != nil {
		return "", err
	}
	count, err := cfgGet("branch." + cur + ".reviewcount")
	if err != nil {
		return "", err
	}
	step, err := cfgGet("branch." + cur + ".reviewstep")
	if err != nil {
		return "", err
	}
	if src == "" || tip == "" || start == "" || count == "" {
		if src == "" {
			return "", dieMsg("missing review metadata; was " + cur + " created with git review start? Switch away, then delete it with 'git branch -D " + cur + ".'")
		}
		return "", dieMsg("missing review metadata; was " + cur + " created with git review start? Discard the review with 'git review abort'.")
	}
	listed, err := gitSeen("rev-list", "--reverse", "--first-parent", "--no-merges", start+".."+tip)
	if err != nil {
		return "", err
	}
	total := 0
	if listed != "" {
		total = len(strings.Split(listed, "\n"))
	}
	if !positiveCount(count) {
		if strings.Trim(count, "0123456789") != "" || count == "" || count == "0" {
			return "", dieMsg("corrupt review metadata: reviewcount is '" + count + "', not a positive integer. Discard the review with 'git review abort'.")
		}
		// 08 y compañía: el test del shell los lee en octal. Los resuelve él.
		return "", unsupported{"reviewcount con ceros a la izquierda"}
	}
	if total < 1 {
		return "", dieMsg("corrupt review metadata: no commits in range " + start + ".." + tip + ". Discard the review with 'git review abort'.")
	}
	if step != "tip" {
		return "", unsupported{"reviewstep distinto de tip"}
	}
	read, code, err := gitQuietCode("config", "--get", "branch."+cur+".reviewreadstep")
	if err != nil {
		return "", err
	}
	if code != 0 {
		read = step
	}
	n, ok := decimalInRange(read, total)
	if !ok {
		if strings.Trim(read, "0123456789") != "" || read == "" {
			return "", dieMsg("invalid step reading cursor")
		}
		return "", dieMsg("step reading cursor is outside the review range")
	}
	_ = n
	if err := activeBlocked(cur); err != nil {
		return "", err
	}
	_ = dir
	return "", dieMsg("the full PR is already in this checkout")
}

func checkoutIsolated(requested string) (string, error) {
	base, tip, cursor, err := readWorkspaceRange()
	if err != nil {
		return "", err
	}
	materialized, err := gitSeen("rev-parse", "--verify", "refs/review-workspace/materialized")
	if err != nil {
		return "", err
	}
	if materialized == tip {
		return "", dieMsg("the full range is already in this checkout")
	}
	head, checkoutTip := base, tip
	if cursor != "" {
		head, err = gitSeen("rev-parse", "--verify", cursor+"^")
		if err != nil {
			return "", err
		}
		checkoutTip = cursor
	}
	_, code, err := gitQuietCode("show-ref", "--verify", "--quiet", "refs/review-workspace/readonly")
	if err != nil {
		return "", err
	}
	readOnly := code == 0
	if err := historyOrRestricted(""); err != nil {
		return "", err
	}
	return openLike(requested, head, checkoutTip, base, tip, cursor, checkoutTip, readOnly)
}

// openLike arma un review-workspace con el mismo createOpen del open. El
// texto que vuelve es el toplevel sin los newlines finales: el shell lo
// captura y lo vuelve a imprimir.
func openLike(requested, head, materialized, base, rangeTip, cursor, contents string, readOnly bool) (string, error) {
	parent, dest, remote, local, fetchGitdir, err := prepareDest(requested)
	if err != nil {
		return "", err
	}
	if contents == "" {
		contents = materialized
	}
	trees, err := gitSeen("rev-parse", "--revs-only",
		base+"^{tree}", rangeTip+"^{tree}", head+"^{tree}", contents+"^{tree}", "--")
	if err != nil {
		return "", err
	}
	index, err := gitSeen("rev-parse", "--verify", contents+"^{tree}")
	if err != nil {
		return "", err
	}
	if insideRepo(parent, withoutEnv(local...)) {
		return "", dieMsg("choose a directory outside existing Git repositories")
	}
	raw, err := createOpen(dest, fetchGitdir, remote, local, trees, index, head, materialized, base, rangeTip, cursor, contents, readOnly)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(raw, "\n"), nil
}

// resumeTop, si no es nil, recibe el toplevel del resume en vez de imprimirlo.
var resumeTop *string

func workspaceFinish(args []string) error {
	// --resume-close y --close-resolved reanudan un cierre ya empezado. El
	// shell exige el directorio (puede ser vacío) antes de mirar nada más.
	if len(args) > 0 && (args[0] == "--resume-close" || args[0] == "--close-resolved") {
		if len(args) < 2 {
			return dieMsg("finish expects a new directory")
		}
		// El shell crea el directorio temporal antes de mirar si el repo es un
		// workspace aislado o si sobran argumentos. Eso vive en managedResume.
		kind := "resume-close"
		if args[0] == "--close-resolved" {
			kind = "close-resolved"
		}
		out, err := workspaceManagedResume(kind, args[1], len(args)-2)
		if err != nil {
			return err
		}
		_, _ = os.Stdout.Write(out)
		return nil
	}
	// El shell mira una sola bandera inicial. Una segunda palabra es el destino.
	withShared := false
	if len(args) > 0 {
		switch args[0] {
		case "--with-shared", "--close", "--close-onto-source", "--close-update-source", "--close-resolved", "--resume-close":
			withShared = true
			args = args[1:]
		}
	}
	if len(args) < 1 {
		return dieMsg("finish expects a new directory")
	}
	output, extras := args[0], args[1:]
	_, code, err := gitQuietCode("show-ref", "--verify", "--quiet", "refs/review-workspace/base")
	if err != nil {
		return err
	}
	if code == 0 {
		if withShared {
			return dieMsg("--with-shared requires an active review with comments")
		}
		return finishIsolated(output, extras)
	}
	if len(extras) != 0 {
		return dieMsg("an active review automatically collects its registered checkouts")
	}
	if withShared {
		return unsupported{"cierre de la review"}
	}
	return finishActive(output)
}

func finishIsolated(output string, extras []string) error {
	if err := historyOrRestricted(""); err != nil {
		return err
	}
	base, tip, _, err := readWorkspaceRange()
	if err != nil {
		return err
	}
	_, code, err := gitQuietCode("show-ref", "--verify", "--quiet", "refs/review-workspace/readonly")
	if err != nil {
		return err
	}
	if code == 0 {
		return dieMsg("this workspace is a read-only comparison")
	}
	materialized, err := gitSeen("rev-parse", "--verify", "refs/review-workspace/materialized")
	if err != nil {
		return err
	}
	// El shell anota la corrección antes de mirar el destino. Si el destino
	// no iba a servir, que lo haga él: el commit suelto queda en su objeto.
	if err := destProblem(output); err != nil {
		return err
	}
	for _, extra := range extras {
		if !extraReady(extra, base, tip) {
			return unsupported{"workspace extra"}
		}
	}
	unmerged, err := gitSeen("--no-literal-pathspecs", "ls-files", "--unmerged", "--full-name", "--", ":/")
	if err != nil {
		return err
	}
	if unmerged != "" {
		return dieMsg("resolve and stage conflicts before exporting workspace edits")
	}
	queue, err := editsQueue()
	if err != nil {
		return err
	}
	defer os.RemoveAll(queue)
	w := &wsFinish{queue: queue, count: 1}
	f := &finCtx{ws: w}
	if err := recordOne(f, 1, materialized); err != nil {
		return err
	}
	n := 1
	for _, extra := range extras {
		n++
		number := n
		if err := inCheckout(nativePath(extra), func() error {
			// El shell exige la historia original de cada checkout extra
			// antes de anotar su corrección. La cola del checkout actual ya
			// existe: el rechazo se queda en Go y no vuelve al shell.
			if err := historyOrRestricted(""); err != nil {
				return err
			}
			w.count = number
			mat, err := gitSeen("rev-parse", "--verify", "refs/review-workspace/materialized")
			if err != nil {
				return err
			}
			return recordOne(f, number, mat)
		}); err != nil {
			return err
		}
	}
	w.count = n
	return makeFixes(output, tip, tip, base, tip, tip, queue, 1, n, nil)
}

func finishActive(output string) error {
	// Fuera de un repo el shell muere en este rev-parse, antes del texto de
	// «run finish inside».
	prefix, err := gitSeen("rev-parse", "--show-prefix")
	if err != nil {
		return err
	}
	cur, err := headBranch()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(cur, "review/") {
		return dieMsg("run finish inside a review workspace or active review")
	}
	if err := rejectNumericFinish(cur); err != nil {
		return err
	}
	// Absolutizar antes de entrar a la raíz: el shell congela la ruta con el
	// $PWD del subdirectorio y create_workspace ya no la reinterpreta.
	output = reviewAbs(output)
	if err := destProblem(output); err != nil {
		return err
	}
	// El destino ya está aceptado: entrar a la raíz no cambia la ruta. Un
	// GIT_* puesto en un subdirectorio vuelve al shell, que reescribe esas
	// variables con su propio $PWD.
	if prefix != "" {
		for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_GRAFT_FILE", "GIT_SHALLOW_FILE"} {
			if _, ok := os.LookupEnv(k); ok {
				return unsupported{"variables locales en un subdirectorio"}
			}
		}
		top, err := gitSeen("rev-parse", "--show-toplevel")
		if err != nil {
			return err
		}
		if err := os.Chdir(nativePath(top)); err != nil {
			return saveFailure{code: 1}
		}
	}
	gitdir, err := gitSeen("rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	store, err := persistenceGitdir(gitdir)
	if err != nil {
		return err
	}
	held, err := commentsReady(cur, store)
	if err != nil {
		return err
	}
	if held.session != "" {
		if err := held.lock(); err != nil {
			return err
		}
		defer held.unlock()
		if _, err := commentsReady(cur, store); err != nil {
			return err
		}
	}
	if err := activeBlocked(cur); err != nil {
		return err
	}
	readonly, err := cfgGet("branch." + cur + ".reviewreadonly")
	if err != nil {
		return err
	}
	if readonly == "1" {
		return dieMsg("this review is a read-only comparison")
	}
	source, err := cfgGet("branch." + cur + ".reviewsource")
	if err != nil {
		return err
	}
	if source == "" {
		return dieMsg("missing review metadata")
	}
	tip, code, err := gitQuietCode("config", "--get", "branch."+cur+".reviewtip")
	if err != nil {
		return err
	}
	if code != 0 {
		return dieMsg("missing review tip")
	}
	if err := historyOrRestricted(cur); err != nil {
		return err
	}
	unmerged, err := gitSeen("--no-literal-pathspecs", "ls-files", "--unmerged", "--full-name", "--", ":/")
	if err != nil {
		return err
	}
	if unmerged != "" {
		return dieMsg("resolve and stage conflicts before exporting workspace edits")
	}
	queue, err := editsQueue()
	if err != nil {
		return err
	}
	defer os.RemoveAll(queue)
	w := &wsFinish{queue: queue, count: 1}
	f := &finCtx{ws: w}
	if err := recordOne(f, 1, tip); err != nil {
		return err
	}
	return makeFixes(output, tip, tip, tip, tip, tip, queue, 1, 1, nil)
}

// rejectNumericFinish deja el step numérico y un modo desconocido en el
// shell, o muere si el modo no es step y hay claves de step.
func rejectNumericFinish(cur string) error {
	mode, err := cfgGet("branch." + cur + ".reviewmode")
	if err != nil {
		return err
	}
	if mode == "step" {
		step, err := cfgGet("branch." + cur + ".reviewstep")
		if err != nil {
			return err
		}
		if step != "tip" {
			return unsupported{"reviewstep distinto de tip"}
		}
		return nil
	}
	if mode != "" && mode != "whole" && mode != "walk" {
		return dieMsg("invalid review mode")
	}
	for _, key := range []string{"reviewstart", "reviewcount", "reviewstep", "reviewreadstep", "reviewstepworkspaces"} {
		v, err := cfgGet("branch." + cur + "." + key)
		if err != nil {
			return err
		}
		if v != "" {
			return dieMsg("review metadata contains step keys for a different mode")
		}
	}
	return nil
}

func workspaceResume(args []string) error {
	if len(args) != 1 {
		return dieMsg("resume expects a new directory")
	}
	if err := historyOrRestricted(""); err != nil {
		return err
	}
	finishTip, code, err := gitQuietCode("rev-parse", "--verify", "--quiet", "refs/review-workspace/finish-tip")
	if err != nil {
		return err
	}
	if code != 0 || finishTip == "" {
		return dieMsg("run resume inside an unfinished workspace output")
	}
	gitdir, err := gitSeen("rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	queue := gitdir + "/review-workspace-finish"
	if _, err := os.Stat(nativePath(queue + "/progress")); err != nil {
		return dieMsg("workspace finish progress is missing")
	}
	format := "patch"
	if raw, err := os.ReadFile(nativePath(queue + "/format")); err == nil {
		format = strings.TrimRight(string(raw), "\n")
	} else if !os.IsNotExist(err) {
		return saveFailure{code: 1}
	}
	if format != "tree" && format != "patch" {
		return dieMsg("invalid workspace finish format")
	}
	raw, err := os.ReadFile(nativePath(queue + "/progress"))
	if err != nil {
		return saveFailure{code: 1}
	}
	line := strings.TrimRight(string(raw), "\n")
	first, rest, ok := strings.Cut(line, " ")
	count, phase, ok2 := strings.Cut(rest, " ")
	joined := first + ":" + count
	if !ok || !ok2 || first == "" || count == "" || strings.Trim(joined, "0123456789:") != "" || strings.HasPrefix(joined, ":") || strings.HasSuffix(joined, ":") {
		return dieMsg("invalid workspace finish progress")
	}
	switch phase {
	case "complete":
		return dieMsg("this workspace finish is already complete")
	case "applying":
		return dieMsg("workspace finish was interrupted during replay; inspect this output and retry finish from the original workspaces")
	case "ready", "conflict":
	default:
		return dieMsg("invalid workspace finish progress")
	}
	if format == "patch" {
		return unsupported{"formato patch"}
	}
	head, err := gitSeen("rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	if head != finishTip {
		return dieMsg("workspace output HEAD changed; keep the resolution staged at the original tip")
	}
	unmerged, err := gitSeen("ls-files", "--unmerged")
	if err != nil {
		return err
	}
	if unmerged != "" {
		return dieMsg("resolve and stage all conflicts before resuming")
	}
	quiet := gitCmd("diff-files", "--quiet", "--ignore-submodules=dirty", "--")
	quiet.Stdout, quiet.Stderr = io.Discard, os.Stderr
	if quiet.Run() != nil {
		return dieMsg("stage your resolution before resuming")
	}
	tree, err := gitSeen("write-tree")
	if err != nil {
		return err
	}
	if err := checkFinishResolution(finishTip+"^{tree}", tree); err != nil {
		return err
	}
	meta, err := readFixMeta()
	if err != nil {
		return err
	}
	if err := destProblem(args[0]); err != nil {
		return err
	}
	n, err := strconv.Atoi(first)
	if err != nil {
		return dieMsg("invalid workspace finish progress")
	}
	total, err := strconv.Atoi(count)
	if err != nil {
		return dieMsg("invalid workspace finish progress")
	}
	cmd := gitCmd(append(append([]string{}, workspaceCommitArgs...), tree, "-p", finishTip, "-m", "workspace finish checkpoint")...)
	cmd.Env = (&wsFinish{}).commitTreeEnv(os.Environ())
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err := gitResult(cmd); err != nil {
		return err
	}
	checkpoint := strings.TrimRight(out.String(), "\n")
	return makeFixes(args[0], finishTip, checkpoint, finishTip, finishTip, checkpoint, queue, n, total, meta)
}

// makeFixes es create_workspace review-fixes sin finish_owner, salvo que meta
// lo traiga (resume de un cierre que sí lo escribió). head es checkout_base
// y también el finish-tip; checkoutTip es el cuarto fetch.
func makeFixes(requested, head, checkoutTip, rangeBase, rangeTip, contents, queueSrc string, first, count int, meta *fixMeta) (err error) {
	parent, dest, remote, local, fetchGitdir, err := prepareDest(requested)
	if err != nil {
		return err
	}
	if contents == "" {
		contents = checkoutTip
	}
	trees, err := gitSeen("rev-parse", "--revs-only",
		rangeBase+"^{tree}", rangeTip+"^{tree}", head+"^{tree}", contents+"^{tree}", "--")
	if err != nil {
		return err
	}
	index, err := gitSeen("rev-parse", "--verify", contents+"^{tree}")
	if err != nil {
		return err
	}
	if insideRepo(parent, withoutEnv(local...)) {
		return dieMsg("choose a directory outside existing Git repositories")
	}
	w := &wsFinish{env: withoutEnv(local...), remote: remote, dest: dest, queue: queueSrc, count: count, replayFrom: first, replaySrc: queueSrc}
	retained := false
	defer func() {
		if err != nil && retained {
			fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", shellPath(dest))
		}
	}()
	if err = mkdirWorkspace(dest); err != nil {
		return err
	}
	retained = true
	hash := "sha1"
	if len(checkoutTip) == 64 {
		hash = "sha256"
	}
	cmd := w.outCmd([]string{"GIT_DEFAULT_HASH=" + hash}, "init", "-q", "--template=")
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if err = gitResult(cmd); err != nil {
		return err
	}
	if _, err = w.outGit("-c", "core.hooksPath=/dev/null", "fetch", "-q", "--no-tags", "--update-shallow",
		"--upload-pack=git -c uploadpack.allowAnySHA1InWant=true upload-pack", "--",
		fetchGitdir, rangeBase, rangeTip, head, checkoutTip); err != nil {
		return err
	}
	imported, err := w.outGit("rev-parse", "--revs-only",
		rangeBase+"^{tree}", rangeTip+"^{tree}", head+"^{tree}", contents+"^{tree}", "--")
	if err != nil {
		return err
	}
	if imported != trees {
		return wsFail("the imported commits differ from the selected workspace trees")
	}
	if err = w.installRemote(); err != nil {
		return err
	}
	if _, err = w.outGit("symbolic-ref", "HEAD", "refs/heads/review-fixes"); err != nil {
		return err
	}
	if _, err = w.outGit("-c", "core.hooksPath=/dev/null", "update-ref", "HEAD", head); err != nil {
		return err
	}
	if _, err = w.outGit("-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "read-tree", "-m", "-u", contents); err != nil {
		return err
	}
	got, err := w.outGit("-c", "core.hooksPath=/dev/null", "write-tree")
	if err != nil {
		return err
	}
	if got != index {
		return wsFail("the workspace index differs from the selected tree")
	}
	if err = verifyOpen(w); err != nil {
		return err
	}
	if meta != nil && meta.owner != "" {
		for _, kv := range [][2]string{
			{"reviewworkspace.finishowner", meta.owner},
			{"reviewworkspace.finishsource", meta.source},
			{"reviewworkspace.finishsession", meta.session},
			{"reviewworkspace.finishshared", meta.shared},
			{"reviewworkspace.finishdelivery", meta.delivery},
		} {
			if _, err = w.outGit("config", "--local", kv[0], kv[1]); err != nil {
				return err
			}
		}
		if meta.target != "" {
			if _, err = w.outGit("config", "--local", "reviewworkspace.finishtarget", meta.target); err != nil {
				return err
			}
		}
		if meta.input != "" {
			if _, err = w.outGit("config", "--local", "reviewworkspace.finishinput", meta.input); err != nil {
				return err
			}
		}
	}
	// tip vive en saveCtx; un literal de finCtx no puede nombrarlo (go 1.22).
	f := &finCtx{saveCtx: &saveCtx{tip: head}, ws: w}
	if err = f.applyQueue(); err != nil {
		return err
	}
	top, err := w.outGit("rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	// finish --resume captura el toplevel para completar la review. El verbo
	// workspace resume lo imprime, como el rev-parse final del shell.
	if resumeTop != nil {
		*resumeTop = top
		return nil
	}
	fmt.Println(top)
	return nil
}

type fixMeta struct {
	owner, source, session, shared, delivery, target, input string
}

func readFixMeta() (*fixMeta, error) {
	owner, code, err := gitQuietCode("config", "--local", "--get", "reviewworkspace.finishowner")
	if err != nil {
		return nil, err
	}
	if code != 0 || owner == "" {
		return nil, nil
	}
	meta := &fixMeta{owner: owner}
	for _, item := range []struct {
		key string
		dst *string
		req bool
	}{
		{"reviewworkspace.finishsource", &meta.source, true},
		{"reviewworkspace.finishsession", &meta.session, true},
		{"reviewworkspace.finishshared", &meta.shared, true},
		{"reviewworkspace.finishdelivery", &meta.delivery, true},
		{"reviewworkspace.finishtarget", &meta.target, false},
		{"reviewworkspace.finishinput", &meta.input, false},
	} {
		v, vcode, verr := gitQuietCode("config", "--local", "--get", item.key)
		if verr != nil {
			return nil, verr
		}
		if item.req && vcode != 0 {
			// git config ya no escribió (el stderr se descartó). El shell lo
			// muestra: se reintenta en voz alta.
			if _, err := gitSeen("config", "--local", "--get", item.key); err != nil {
				return nil, err
			}
		}
		*item.dst = v
	}
	return meta, nil
}

func workspaceLaunch(args []string) (err error) {
	if len(args) < 1 {
		return dieMsg("launch expects a review command")
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "start", "compare", "continue":
	default:
		return dieMsg("launch requires start, compare or continue")
	}
	for _, a := range rest {
		if a == "--" {
			break
		}
		switch a {
		case "--workspace", "--prepare", "--release", "--sources", "--offers", "-h", "--h":
			return dieMsg("isolated launch requires a review mutation")
		}
	}
	gitdir, err := gitSeen("rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	storage, err := persistenceGitdir(gitdir)
	if err != nil {
		return err
	}
	source, code, err := gitQuietCode("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return err
	}
	if code != 0 {
		source = ""
	}
	refs, err := gitSeen("for-each-ref", "--format=%(objectname) %(refname)",
		"refs/worktree/review-"+verb+"/pending/",
		"refs/worktree/review-"+verb+"/draft/",
		"refs/worktree/review-"+verb+"/draft-key/")
	if err != nil {
		return err
	}
	root, err := reviewStateRoot()
	if err != nil {
		return err
	}
	if err := ensureStateOutside(root); err != nil {
		return err
	}
	if err := mkdirP(root); err != nil {
		return err
	}
	parent, err := mktempDir(root + "/review.XXXXXX")
	if err != nil {
		return err
	}
	var destPOSIX string
	defer func() {
		if err != nil && destPOSIX != "" {
			fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", destPOSIX)
		}
	}()
	destPOSIX = strings.TrimRight(parent, "/") + "/checkout"
	destNative := nativePath(destPOSIX)
	seed := os.Getenv("GIT_REVIEW_LAUNCH_SEED")
	if seed == "" {
		seed = "HEAD"
	}
	add := gitCmd("-c", "core.hooksPath=/dev/null", "worktree", "add", "-q", "--detach", "--no-checkout", "--", destNative, seed)
	add.Stdout, add.Stderr = os.Stderr, os.Stderr
	if err = gitResult(add); err != nil {
		return err
	}
	if err = dropLocalEnv(); err != nil {
		return err
	}
	if err = os.Chdir(destNative); err != nil {
		return saveFailure{code: 1}
	}
	gd, err := gitSeen("rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	if err = os.WriteFile(nativePath(gd)+"/review-checkout-origin", []byte(storage+"\n"), 0o666); err != nil {
		return saveFailure{code: 1}
	}
	seed, err = gitSeen("rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	if err = gitNoOut("-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "read-tree", "-m", "-u", seed); err != nil {
		return err
	}
	if err = verifyOpen(&wsFinish{dest: destNative, env: os.Environ()}); err != nil {
		return err
	}
	if refs != "" {
		var stdin strings.Builder
		for _, line := range strings.Split(refs, "\n") {
			oid, ref, ok := strings.Cut(line, " ")
			if !ok || oid == "" || ref == "" {
				continue
			}
			fmt.Fprintf(&stdin, "update %s %s\n", ref, oid)
		}
		upd := gitCmd("-c", "core.hooksPath=/dev/null", "update-ref", "--no-deref", "--stdin")
		upd.Stdin = strings.NewReader(stdin.String())
		upd.Stdout, upd.Stderr = io.Discard, os.Stderr
		if err = gitResult(upd); err != nil {
			return err
		}
	}
	libexec := strings.TrimRight(os.Getenv("GIT_REVIEW_LIBEXEC"), "/")
	if libexec == "" {
		return saveFailure{code: 1}
	}
	script := libexec + "/git-review-verbs/" + verb
	cmd := shellCmd(append([]string{script}, rest...)...)
	cmd.Dir = destNative
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = childEnv("GIT_REVIEW_LAUNCH_SOURCE="+source, "GIT_REVIEW_MANAGED_CHECKOUT=1", "GIT_REVIEW_VERIFIED_SEED="+seed)
	runErr := cmd.Run()
	if runErr != nil {
		code := 1
		var exit *exec.ExitError
		if errors.As(runErr, &exit) {
			code = exit.ExitCode()
		}
		err = verbExit{code: code}
		return err
	}
	if verb == "continue" {
		return nil
	}
	branch, code, err := gitQuietCode("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return err
	}
	if code != 0 || !strings.HasPrefix(branch, "review/") {
		return dieMsg("isolated launch did not start a review")
	}
	top, err := gitSeen("rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	if err = gitNoOut("config", "branch."+branch+".reviewworkspacepath", top); err != nil {
		return err
	}
	fmt.Printf("review-checkout\t%s\n", top)
	return nil
}

func recordOne(f *finCtx, n int, materialized string) error {
	unmerged, err := gitSeen("--no-literal-pathspecs", "ls-files", "--unmerged", "--full-name", "--", ":/")
	if err != nil {
		return err
	}
	if unmerged != "" {
		return dieMsg("resolve and stage conflicts before exporting workspace edits")
	}
	index, err := gitIndexPath()
	if err != nil {
		return err
	}
	top, err := gitSeen("rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	tree, err := previewSnapshot(index, top, materialized)
	if err != nil {
		return err
	}
	baseTree, err := gitSeen("rev-parse", "--verify", materialized+"^{tree}")
	if err != nil {
		return err
	}
	return f.recordEdit(n, materialized, baseTree, tree)
}

func editsQueue() (string, error) {
	gitdir, err := gitSeen("rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	return mktempDir(gitdir + "/workspace-edits.XXXXXX")
}

// prepareDest resuelve el directorio y el remoto antes de mkdir. El padre que
// no existe vuelve al shell, igual que el open.
func prepareDest(requested string) (parent, dest string, remote, local []string, fetchGitdir string, err error) {
	parent, dest, err = resolveNewDir(requested)
	if err != nil {
		return "", "", nil, nil, "", err
	}
	fetchGitdir, err = gitSeen("rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", "", nil, nil, "", err
	}
	origin, err := persistenceGitdir(fetchGitdir)
	if err != nil {
		return "", "", nil, nil, "", err
	}
	if origin != fetchGitdir {
		return "", "", nil, nil, "", unsupported{"remoto leído desde otro checkout"}
	}
	remote, err = openRemoteRecords()
	if err != nil {
		return "", "", nil, nil, "", err
	}
	listed, err := gitSeen("rev-parse", "--local-env-vars")
	if err != nil {
		return "", "", nil, nil, "", err
	}
	return parent, dest, remote, strings.Fields(listed), fetchGitdir, nil
}

// destProblem es nil cuando el directorio se puede crear. Si no, el shell ya
// habría anotado la corrección: vuelve a él sin imprimir. Un fallo de git se
// devuelve tal cual, porque su stderr ya salió.
func destProblem(requested string) error {
	native := nativePath(reviewAbs(requested))
	leaf := filepath.Base(native)
	if leaf == "" || leaf == "." || leaf == ".." || leaf == "/" || leaf == `\` {
		return unsupported{"destino de finish"}
	}
	real, err := filepath.EvalSymlinks(filepath.Dir(native))
	if err != nil {
		return unsupported{"destino de finish"}
	}
	st, err := os.Stat(real)
	if err != nil || !st.IsDir() {
		return unsupported{"destino de finish"}
	}
	dest := strings.TrimRight(filepath.ToSlash(real), "/") + "/" + leaf
	if _, err := os.Stat(nativePath(dest)); err == nil {
		return unsupported{"destino de finish"}
	}
	listed, err := gitSeen("rev-parse", "--local-env-vars")
	if err != nil {
		return err
	}
	if insideRepo(real, withoutEnv(strings.Fields(listed)...)) {
		return unsupported{"destino de finish"}
	}
	return nil
}

func extraReady(dir, base, tip string) bool {
	dir = nativePath(dir)
	prefix, code, err := gitC(dir, "rev-parse", "--show-prefix")
	if err != nil || code != 0 || prefix != "" {
		return false
	}
	got, code, err := gitC(dir, "rev-parse", "--verify", "refs/review-workspace/base")
	if err != nil || code != 0 || got != base {
		return false
	}
	got, code, err = gitC(dir, "rev-parse", "--verify", "refs/review-workspace/tip")
	if err != nil || code != 0 || got != tip {
		return false
	}
	_, code, err = gitC(dir, "show-ref", "--verify", "--quiet", "refs/review-workspace/readonly")
	if err != nil || code == 0 {
		return false
	}
	unmerged, code, err := gitC(dir, "--no-literal-pathspecs", "ls-files", "--unmerged", "--full-name", "--", ":/")
	if err != nil || code != 0 || unmerged != "" {
		return false
	}
	return true
}

func checkFinishResolution(from, to string) error {
	cmd := gitCmd("-c", "core.whitespace=-blank-at-eol,-blank-at-eof,-space-before-tab",
		"-c", "diff.relative=false", "diff", "--check", "--no-color", "--no-ext-diff", "--no-textconv", from, to, "--")
	cmd.Env = append(cmd.Env, "LC_ALL=C")
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	err := cmd.Run()
	if err == nil {
		return nil
	}
	code := 1
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else {
		return saveFailure{code: 1}
	}
	if code != 2 {
		return dieMsg("could not check the finish resolution")
	}
	var markers []string
	for _, line := range strings.Split(strings.TrimRight(out.String(), "\n"), "\n") {
		if line == "" {
			continue
		}
		if leftoverMarker(line) {
			markers = append(markers, line)
		}
	}
	if len(markers) > 0 {
		fmt.Fprintln(os.Stderr, "error: resolve the remaining conflict markers before continuing the finish:")
		for _, m := range markers {
			fmt.Fprintln(os.Stderr, m)
		}
		return verbExit{code: 1}
	}
	return nil
}

func leftoverMarker(line string) bool {
	line = strings.TrimRight(line, "\r")
	const suffix = ": leftover conflict marker"
	if !strings.HasSuffix(line, suffix) {
		return false
	}
	head := strings.TrimSuffix(line, suffix)
	i := strings.LastIndex(head, ":")
	if i < 0 || i == len(head)-1 {
		return false
	}
	digits := head[i+1:]
	if digits == "" {
		return false
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func activeBlocked(cur string) error {
	if v, err := cfgGet("branch." + cur + ".reviewworkspacepending"); err != nil {
		return err
	} else if v != "" {
		return dieMsg("resolve and stage the finish output, then run git review finish --resume (or git review finish --abort)")
	}
	if v, err := cfgGet("branch." + cur + ".reviewresume"); err != nil {
		return err
	} else if v == "conflict" {
		return dieMsg("git review finish is mid-conflict; resolve the markers and run git review finish --resume first (or git review finish --abort)")
	}
	if v, err := cfgGet("branch." + cur + ".reviewworkspacefinish"); err != nil {
		return err
	} else if v != "" {
		return dieMsg("the review is closed; run git review finish --abort to reopen it")
	}
	if v, err := cfgGet("branch." + cur + ".reviewundohead"); err != nil {
		return err
	} else if v != "" {
		return dieMsg("a previous finish on " + cur + " has not been resolved; run git review finish --abort (or git review abort) first")
	}
	return nil
}

func historyOrRestricted(branch string) error {
	msg, err := workspaceHistoryMessage()
	if err != nil {
		return err
	}
	if msg != "" {
		return dieMsg(msg)
	}
	if branch == "" {
		return nil
	}
	v, err := cfgGet("branch." + branch + ".reviewworkspacehistory")
	if err != nil {
		return err
	}
	if v == "restricted" {
		return dieMsg("this review was opened with local history overrides; its edits cannot be transferred to a workspace")
	}
	return nil
}

// commentsReady es comments_preflight_branch. Una sesión rara (manifest
// ausente, custodia que no se puede leer) vuelve al shell; el rechazo con
// mensaje conocido lo imprime Go. No toma el lock.
func commentsReady(branch, store string) (*saveCtx, error) {
	s := &saveCtx{r: &review{gitdir: store, store: store}, cmRoot: store + "/review-comments", commentBranch: branch}
	session, err := cfgGet("branch." + branch + ".reviewcommentssession")
	if err != nil {
		return nil, err
	}
	context, err := cfgGet("branch." + branch + ".reviewcommentscontext")
	if err != nil {
		return nil, err
	}
	owner, err := cfgGet("branch." + branch + ".reviewcommentsowner")
	if err != nil {
		return nil, err
	}
	if session == "" && context == "" && owner == "" {
		if err := s.orphanClaim(branch, store); err != nil {
			return nil, err
		}
		return s, nil
	}
	if owner != store {
		return nil, dieMsg("comments session belongs to another gitdir")
	}
	if !validToken(session) || (context != "" && !validToken(context)) {
		return nil, dieMsg("invalid comments context token")
	}
	if context != "" {
		o, ferr := s.manifestField(s.cmRoot+"/contexts/"+context+"/manifest", "owner_gitdir")
		if ferr != nil || o != store {
			if ferr != nil {
				return nil, ferr
			}
			return nil, dieMsg("comments context belongs to another gitdir")
		}
	}
	dir := s.cmRoot + "/sessions/" + session
	fields, ferr := s.manifestFields(dir + "/manifest")
	if ferr != nil {
		return nil, ferr
	}
	if fields["session"] != session || fields["context"] != context || fields["owner_gitdir"] != store || fields["custodian"] != branch {
		return nil, dieMsg("comments session ownership does not match")
	}
	for _, p := range []string{dir + "/local.md", dir + "/shared.md"} {
		if !s.safeCommentsPath(p) {
			return nil, dieMsg("unsafe comments path: " + p)
		}
	}
	s.session, s.context, s.owner = session, context, owner
	return s, nil
}

func headBranch() (string, error) {
	// El stderr queda visible: fuera de un repo el shell muestra el fatal y
	// además, en checkout, «not on a branch».
	cmd := gitCmd("symbolic-ref", "--quiet", "--short", "HEAD")
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err == nil {
		return strings.TrimRight(out.String(), "\r\n"), nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return "", nil
	}
	return "", saveFailure{code: 1}
}

func cfgGet(key string) (string, error) {
	v, code, err := gitQuietCode("config", "--get", key)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", nil
	}
	return v, nil
}

func positiveCount(s string) bool {
	n, ok := decimalInRange(s, 1<<30)
	return ok && n >= 1 && !(len(s) > 1 && s[0] == '0')
}

func decimalInRange(s string, total int) (int, bool) {
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > total {
		return 0, false
	}
	return n, true
}

func reviewAbs(p string) string {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) {
		return p
	}
	if len(p) >= 3 && p[1] == ':' && (p[2] == '/' || p[2] == '\\') {
		return p
	}
	wd, err := os.Getwd()
	if err != nil {
		return p
	}
	return strings.ReplaceAll(wd, `\`, "/") + "/" + strings.ReplaceAll(p, `\`, "/")
}

// refSeen es `git show-ref --verify --quiet` con el stderr visible. Un ref
// ausente no escribe; fuera de un repo sale el fatal.
func refSeen(ref string) (bool, error) {
	cmd := gitCmd("show-ref", "--verify", "--quiet", ref)
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return false, nil
	}
	return false, saveFailure{code: 1}
}

func gitC(dir string, args ...string) (string, int, error) {
	cmd := gitCmd(append([]string{"-C", dir}, args...)...)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	text := strings.TrimRight(out.String(), "\r\n")
	if err == nil {
		return text, 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return text, exit.ExitCode(), nil
	}
	return "", -1, err
}

func inCheckout(dir string, fn func() error) error {
	wd, err := os.Getwd()
	if err != nil {
		return saveFailure{code: 1}
	}
	saved := append([]string{}, os.Environ()...)
	if err := dropLocalEnv(); err != nil {
		return err
	}
	if err := os.Chdir(dir); err != nil {
		restoreEnv(saved)
		return saveFailure{code: 1}
	}
	callErr := fn()
	if chErr := os.Chdir(wd); callErr == nil && chErr != nil {
		callErr = saveFailure{code: 1}
	}
	restoreEnv(saved)
	return callErr
}

func restoreEnv(saved []string) {
	keep := map[string]string{}
	for _, e := range saved {
		k, v, _ := strings.Cut(e, "=")
		keep[k] = v
	}
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if _, ok := keep[k]; !ok {
			os.Unsetenv(k)
		}
	}
	for k, v := range keep {
		os.Setenv(k, v)
	}
}

func childEnv(extra ...string) []string {
	var env []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if k == "GIT_REVIEW_EXPECT_STATE" {
			continue
		}
		env = append(env, e)
	}
	return append(env, extra...)
}
