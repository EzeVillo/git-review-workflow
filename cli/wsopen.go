package main

// wsopen.go: `workspace open` y la lectura de ese checkout (`status`, `next`,
// `prev`, `diff`). El open arma un repositorio independiente (init, fetch de
// los objetos pinados, remoto del checkout de origen, read-tree de la punta)
// y deja HEAD en la base. --step sólo agrega el cursor; no cambia el árbol.
//
// checkout, finish, resume, launch y la ayuda están en wsverb.go. Una sesión
// de step numérica y el cierre de una review activa vuelven al shell antes de
// escribir. Una vez creado el directorio, un fallo sale con el error del
// shell y la nota de archivos retenidos: no hay respaldo.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func runWorkspace(target string, args []string) {
	logTag = "workspace"
	err := workspaceVerb(args)
	var v verbExit
	if errors.As(err, &v) {
		logOutcome(nil)
		os.Exit(v.code)
	}
	var f saveFailure
	if errors.As(err, &f) {
		logOutcome(wroteError{err})
		if f.msg != "" {
			fmt.Fprintln(os.Stderr, "error: "+f.msg)
		}
		if f.code <= 0 {
			f.code = 1
		}
		os.Exit(f.code)
	}
	if err != nil {
		logOutcome(err)
		runScript(target, args, nil)
	}
	logOutcome(nil)
	os.Exit(0)
}

func workspaceVerb(args []string) error {
	// El shell usa ${1:--h}. launch se resuelve antes del shift; -h y --h son
	// la ayuda. --help no lo es: cae en el rechazo de subcomando desconocido.
	command, rest := "-h", []string(nil)
	if len(args) > 0 {
		command, rest = args[0], args[1:]
	}
	if command == "launch" {
		return workspaceLaunch(rest)
	}
	if command == "-h" || command == "--h" {
		fmt.Print(workspaceUsage)
		return nil
	}
	switch command {
	case "open":
		return openReviewWorkspace(rest)
	case "status", "next", "prev", "diff":
		return workspaceRead(command, rest)
	case "checkout":
		return workspaceCheckout(rest)
	case "finish":
		return workspaceFinish(rest)
	case "resume":
		return workspaceResume(rest)
	default:
		return dieMsg("unknown workspace command: " + command)
	}
}

func openReviewWorkspace(args []string) error {
	step, readOnly, rawCheckout, rest, err := parseOpenFlags(args)
	if err != nil {
		return err
	}
	if len(rest) != 4 || rest[1] != "--" {
		return dieMsg("open expects a new directory, --, and two revisions")
	}
	base, err := requireOID(rest[2], "unknown base revision: "+rest[2])
	if err != nil {
		return err
	}
	tip, err := requireOID(rest[3], "unknown target revision: "+rest[3])
	if err != nil {
		return err
	}
	checkout := base
	if rawCheckout != "" {
		if !step {
			return dieMsg("a separate workspace checkout base requires --step")
		}
		checkout, err = requireOID(rawCheckout, "unknown workspace checkout base")
		if err != nil {
			return err
		}
	}
	var cursor string
	if step {
		steps, err := workspaceSteps(base, tip)
		if err != nil {
			return err
		}
		cursor = steps[0]
	}
	if msg, err := workspaceHistoryMessage(); err != nil || msg != "" {
		if err != nil {
			return err
		}
		return dieMsg(msg)
	}
	parent, dest, err := resolveNewDir(rest[0])
	if err != nil {
		return err
	}
	fetchGitdir, err := gitSeen("rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	origin, err := persistenceGitdir(fetchGitdir)
	if err != nil {
		return err
	}
	if origin != fetchGitdir {
		return unsupported{"remoto leído desde otro checkout"}
	}
	remote, err := openRemoteRecords()
	if err != nil {
		return err
	}
	// El quinto argumento de create_workspace no se pasa: el árbol materializado
	// es el de la punta, aunque el cursor apunte al primer commit.
	trees, err := gitSeen("rev-parse", "--revs-only",
		base+"^{tree}", tip+"^{tree}", checkout+"^{tree}", tip+"^{tree}", "--")
	if err != nil {
		return err
	}
	index, err := gitSeen("rev-parse", "--verify", tip+"^{tree}")
	if err != nil {
		return err
	}
	local, err := gitSeen("rev-parse", "--local-env-vars")
	if err != nil {
		return err
	}
	if insideRepo(parent, withoutEnv(strings.Fields(local)...)) {
		return dieMsg("choose a directory outside existing Git repositories")
	}
	top, err := createOpen(dest, fetchGitdir, remote, strings.Fields(local), trees, index, checkout, tip, base, tip, cursor, "", readOnly)
	if err != nil {
		return err
	}
	if _, werr := os.Stdout.WriteString(top); werr != nil {
		return saveFailure{code: 1}
	}
	return nil
}

func parseOpenFlags(args []string) (step, readOnly bool, checkout string, rest []string, err error) {
	i := 0
	for i < len(args) {
		switch {
		case args[i] == "--step":
			step = true
		case args[i] == "--read-only":
			readOnly = true
		case strings.HasPrefix(args[i], "--checkout-base="):
			checkout = strings.TrimPrefix(args[i], "--checkout-base=")
			if checkout == "" {
				return false, false, "", nil, dieMsg("missing workspace checkout base")
			}
		default:
			return step, readOnly, checkout, args[i:], nil
		}
		i++
	}
	return step, readOnly, checkout, nil, nil
}

func requireOID(sel, missing string) (string, error) {
	oid, err := commitOID(sel)
	if err != nil {
		return "", err
	}
	if oid == "" {
		return "", dieMsg(missing)
	}
	return oid, nil
}

// workspaceHistoryMessage es el texto de review_workspace_history_error, o ""
// si la historia sirve. open no recibe una rama: no mira reviewworkspacehistory.
func workspaceHistoryMessage() (string, error) {
	if _, off := os.LookupEnv("GIT_NO_REPLACE_OBJECTS"); !off {
		use := true
		got, code, err := gitQuietCode("config", "--bool", "--get", "core.useReplaceRefs")
		if err != nil {
			return "", err
		}
		if code == 0 && got == "false" {
			use = false
		}
		if use {
			list, err := gitSeen("replace", "--list")
			if err != nil {
				return "", err
			}
			if list != "" {
				return "workspaces require the original commit objects; effective replacement refs are active", nil
			}
		}
	}
	grafts, err := graftsPath()
	if err != nil {
		return "", err
	}
	if st, e := os.Stat(nativePath(grafts)); e == nil && st.Size() > 0 {
		return "workspaces do not support grafted history", nil
	}
	if _, ok := os.LookupEnv("GIT_SHALLOW_FILE"); ok {
		return "workspaces require the repository shallow boundary; a custom shallow boundary is active", nil
	}
	return "", nil
}

func graftsPath() (string, error) {
	if g, ok := os.LookupEnv("GIT_GRAFT_FILE"); ok {
		if g == "" || gitPathAbs(g) {
			return g, nil
		}
		root, code, err := gitQuietCode("rev-parse", "--show-toplevel")
		if err != nil {
			return "", err
		}
		if code != 0 {
			wd, e := os.Getwd()
			if e != nil {
				return "", saveFailure{code: 1}
			}
			root = shellPath(wd)
		}
		return root + "/" + g, nil
	}
	return gitSeen("rev-parse", "--git-path", "info/grafts")
}

func gitPathAbs(p string) bool {
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return true
	}
	return len(p) >= 3 && p[1] == ':' && (p[2] == '/' || p[2] == '\\')
}

// openRemoteRecords es workspace_remote_urls cuando el gitdir de persistencia
// es el de este checkout. Las rutas relativas se anclan a su toplevel.
func openRemoteRecords() ([]string, error) {
	remote, code, err := gitQuietCode("config", "--get", "reviewworkflow.remote")
	if err != nil {
		return nil, err
	}
	if code != 0 || remote == "" {
		remote = "origin"
	}
	fetch, code, err := gitQuietCode("remote", "get-url", "--all", remote)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		remote = "origin"
		fetch, code, err = gitQuietCode("remote", "get-url", "--all", remote)
		if err != nil {
			return nil, err
		}
		if code != 0 {
			return nil, nil
		}
	}
	push, code, err := gitQuietCode("remote", "get-url", "--push", "--all", remote)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, dieMsg("could not read the workspace push URLs")
	}
	root, code, err := gitQuietCode("rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	if code != 0 {
		bare, bcode, berr := gitQuietCode("rev-parse", "--is-bare-repository")
		if berr != nil {
			return nil, berr
		}
		if bcode != 0 || bare != "true" {
			return nil, saveFailure{code: 1}
		}
		wd, e := os.Getwd()
		if e != nil {
			return nil, saveFailure{code: 1}
		}
		if r, e := filepath.EvalSymlinks(wd); e == nil {
			wd = r
		}
		root = shellPath(wd)
	}
	var records []string
	for _, route := range []struct{ name, urls string }{{"fetch", fetch}, {"push", push}} {
		if route.urls == "" {
			continue
		}
		for _, url := range strings.Split(route.urls, "\n") {
			records = append(records, workspaceRemoteLine(route.name, root, url))
		}
	}
	return records, nil
}

func workspaceRemoteLine(route, root, url string) string {
	if url != "" && !strings.HasPrefix(url, "/") && !strings.HasPrefix(url, `\`) {
		head, _, _ := strings.Cut(url, "/")
		if !strings.Contains(head, ":") {
			url = root + "/" + url
		}
	}
	return route + " " + url
}

// resolveNewDir es el padre físico y el destino `padre/hoja`, antes de mkdir.
func resolveNewDir(requested string) (parent, dest string, err error) {
	native := nativePath(requested)
	leaf := filepath.Base(native)
	if leaf == "" || leaf == "." || leaf == ".." || leaf == "/" || leaf == `\` {
		return "", "", dieMsg("choose a new workspace directory")
	}
	dir := filepath.Dir(native)
	real, e := filepath.EvalSymlinks(dir)
	if e != nil {
		// El cd del shell imprime su propio diagnóstico, con el número de línea
		// del verbo. Reproducirlo sería fingir ese script: vuelve al shell.
		return "", "", unsupported{"el padre del destino no existe"}
	}
	st, e := os.Stat(real)
	if e != nil || !st.IsDir() {
		return "", "", unsupported{"el padre del destino no existe"}
	}
	dest = strings.TrimRight(filepath.ToSlash(real), "/") + "/" + leaf
	return real, dest, nil
}

// createOpen es create_workspace de kind review-workspace. head es el commit
// de HEAD, materialized el del ref (y el cuarto fetch), rangeTip el de la
// punta pinada. contents vacío materializa ese mismo commit: el open pasa la
// punta y el checkout de un rango parcial pasa el commit del cursor. Devuelve
// los bytes de show-toplevel, newline incluido, para que open los reenvíe
// igual que el stdout de git.
func createOpen(dest, fetchGitdir string, remote, local []string, trees, index, head, materialized, base, rangeTip, cursor, contents string, readOnly bool) (top string, err error) {
	if contents == "" {
		contents = materialized
	}
	w := &wsFinish{env: withoutEnv(local...), remote: remote, dest: dest}
	retained := false
	defer func() {
		if err != nil && retained {
			fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", shellPath(dest))
		}
	}()
	if err = mkdirWorkspace(dest); err != nil {
		return "", err
	}
	retained = true
	hash := "sha1"
	if len(materialized) == 64 {
		hash = "sha256"
	}
	cmd := w.outCmd([]string{"GIT_DEFAULT_HASH=" + hash}, "init", "-q", "--template=")
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if err = gitResult(cmd); err != nil {
		return "", err
	}
	if _, err = w.outGit("-c", "core.hooksPath=/dev/null", "fetch", "-q", "--no-tags", "--update-shallow",
		"--upload-pack=git -c uploadpack.allowAnySHA1InWant=true upload-pack", "--",
		fetchGitdir, base, rangeTip, head, materialized); err != nil {
		return "", err
	}
	imported, err := w.outGit("rev-parse", "--revs-only",
		base+"^{tree}", rangeTip+"^{tree}", head+"^{tree}", contents+"^{tree}", "--")
	if err != nil {
		return "", err
	}
	if imported != trees {
		return "", wsFail("the imported commits differ from the selected workspace trees")
	}
	if err = w.installRemote(); err != nil {
		return "", err
	}
	if _, err = w.outGit("symbolic-ref", "HEAD", "refs/heads/review-workspace"); err != nil {
		return "", err
	}
	if _, err = w.outGit("-c", "core.hooksPath=/dev/null", "update-ref", "HEAD", head); err != nil {
		return "", err
	}
	if _, err = w.outGit("-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false", "read-tree", "-m", "-u", contents); err != nil {
		return "", err
	}
	got, err := w.outGit("-c", "core.hooksPath=/dev/null", "write-tree")
	if err != nil {
		return "", err
	}
	if got != index {
		return "", wsFail("the workspace index differs from the selected tree")
	}
	if err = verifyOpen(w); err != nil {
		return "", err
	}
	var stdin strings.Builder
	fmt.Fprintf(&stdin, "create refs/review-workspace/base %s\n", base)
	fmt.Fprintf(&stdin, "create refs/review-workspace/tip %s\n", rangeTip)
	fmt.Fprintf(&stdin, "create refs/review-workspace/materialized %s\n", materialized)
	if cursor != "" {
		fmt.Fprintf(&stdin, "create refs/review-workspace/cursor %s\n", cursor)
	}
	if readOnly {
		fmt.Fprintf(&stdin, "create refs/review-workspace/readonly %s\n", rangeTip)
	}
	cmd = w.outCmd(nil, "-c", "core.hooksPath=/dev/null", "update-ref", "--stdin")
	cmd.Stdin = strings.NewReader(stdin.String())
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if err = gitResult(cmd); err != nil {
		return "", err
	}
	if id := os.Getenv("_review_step_workspace_id"); id != "" {
		if _, err = w.outGit("config", "--local", "reviewworkspace.session", id); err != nil {
			return "", err
		}
	}
	cmd = w.outCmd(nil, "rev-parse", "--show-toplevel")
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	if err = gitResult(cmd); err != nil {
		return "", err
	}
	return out.String(), nil
}

// verifyOpen es verify_workspace_tree. mktemp y awk se honran si una prueba
// los inyecta; la comparación corre en proceso, como el finish, y el índice
// vacío no se deja en el gitdir.
// mkdirWorkspace es el `mkdir -- "$destination"` del shell. El mensaje de
// mkdir (destino que ya existe) tiene que salir igual; un envoltorio en el
// PATH también.
func mkdirWorkspace(dest string) error {
	cmd := shellCmd("-c", `mkdir -- "$1"`, "sh", shellPath(dest))
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if cmd.Run() != nil {
		return dieMsg("workspace destination must be a new directory")
	}
	return nil
}

func verifyOpen(w *wsFinish) error {
	gd, err := w.outGit("rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	if err := injectArgs("mktemp", "-d", gd+"/workspace-verify.XXXXXX"); err != nil {
		return wsFail("the filesystem could not represent the checkout exactly")
	}
	if err := injectArgs("awk", "-F", "\t", `$1 !~ /^S / && $1 !~ /^. 160000 / {print $2}`, gd+"/workspace-verify.XXXXXX/raw"); err != nil {
		return wsFail("the filesystem could not represent the checkout exactly")
	}
	ok, err := w.verifyTree()
	_ = os.Remove(gd + "/workspace-verify.empty-index")
	if err != nil {
		return err
	}
	if !ok {
		return wsFail("the filesystem could not represent the checkout exactly")
	}
	return nil
}

func workspaceRead(command string, args []string) error {
	if len(args) != 0 {
		return dieMsg(command + " takes no arguments")
	}
	base, tip, cursor, err := readWorkspaceRange()
	if err != nil {
		return err
	}
	switch command {
	case "status":
		return showPosition(base, tip, cursor)
	case "diff":
		if cursor != "" {
			return gitLive("--no-pager", "show", "--format=", "--no-decorate", "--no-notes", "--no-show-signature",
				"--root", "--patch", "--no-ext-diff", "--no-textconv", cursor, "--")
		}
		return gitLive("--no-pager", "diff", "--no-ext-diff", "--no-textconv", base, tip, "--")
	default:
		if cursor == "" {
			return dieMsg("commit navigation requires a workspace opened with --step")
		}
		return moveCursor(command, base, tip, cursor)
	}
}

func readWorkspaceRange() (base, tip, cursor string, err error) {
	base, code, err := gitQuietCode("rev-parse", "--verify", "--quiet", "refs/review-workspace/base")
	if err != nil {
		return "", "", "", err
	}
	if code != 0 || base == "" {
		return "", "", "", dieMsg("run this command inside a review workspace")
	}
	if tip, err = gitSeen("rev-parse", "--verify", "refs/review-workspace/tip"); err != nil {
		return "", "", "", err
	}
	if _, err = gitSeen("rev-parse", "--verify", "refs/review-workspace/materialized"); err != nil {
		return "", "", "", err
	}
	cursor, code, err = gitQuietCode("rev-parse", "--verify", "--quiet", "refs/review-workspace/cursor")
	if err != nil {
		return "", "", "", err
	}
	if code != 0 {
		cursor = ""
	}
	return base, tip, cursor, nil
}

func showPosition(base, tip, cursor string) error {
	if cursor == "" {
		return gitLive("--no-pager", "diff", "--stat", "--no-ext-diff", base, tip, "--")
	}
	steps, pos, err := cursorPosition(base, tip, cursor)
	if err != nil {
		return err
	}
	return showWorkspaceCommit(cursor, pos, len(steps))
}

func moveCursor(command, base, tip, cursor string) error {
	steps, pos, err := cursorPosition(base, tip, cursor)
	if err != nil {
		return err
	}
	dest := pos + 1
	if command == "prev" {
		dest = pos - 1
	}
	if dest < 1 || dest > len(steps) {
		return showWorkspaceCommit(cursor, pos, len(steps))
	}
	selected := steps[dest-1]
	if err := gitNoOut("update-ref", "refs/review-workspace/cursor", selected, cursor); err != nil {
		return err
	}
	return showWorkspaceCommit(selected, dest, len(steps))
}

func cursorPosition(base, tip, cursor string) ([]string, int, error) {
	steps, err := workspaceSteps(base, tip)
	if err != nil {
		return nil, 0, err
	}
	for i, oid := range steps {
		if oid == cursor {
			return steps, i + 1, nil
		}
	}
	return nil, 0, dieMsg("workspace cursor is outside the pinned range")
}

func workspaceSteps(base, tip string) ([]string, error) {
	out, err := gitSeen("rev-list", "--reverse", "--first-parent", "--no-merges", base+".."+tip)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, dieMsg("there are no commits to read in the selected range")
	}
	return strings.Split(out, "\n"), nil
}

func showWorkspaceCommit(oid string, pos, total int) error {
	if err := gitLive("--no-pager", "-c", "core.quotePath=false", "show", "--stat", "--format=", oid); err != nil {
		return err
	}
	short, err := gitSeen("rev-parse", "--short", oid)
	if err != nil {
		return err
	}
	author, err := gitSeen("show", "-s", "--format=%an <%ae>", oid)
	if err != nil {
		return err
	}
	body, err := gitSeen("show", "-s", "--format=%s%n%n%b", oid)
	if err != nil {
		return err
	}
	fmt.Printf("----\n[%d/%d] %s\n%s\n\n%s\n----\n%s\n",
		pos, total, short, author, body,
		"Use git review workspace next or prev to read another commit.")
	return nil
}

func gitSeen(args ...string) (string, error) {
	cmd := gitCmd(args...)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if err := gitResult(cmd); err != nil {
		return "", err
	}
	return strings.TrimRight(out.String(), "\r\n"), nil
}

func gitQuietCode(args ...string) (string, int, error) {
	cmd := gitCmd(args...)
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
