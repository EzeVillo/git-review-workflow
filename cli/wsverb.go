package main

// wsverb.go: resume de un finish --workspace en conflicto y el repo
// review-fixes que arma. checkout, finish, launch y la ayuda del verbo
// workspace se retiraron; el checkout aislado vive en launch.go.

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

// resumeTop lo llena finish --resume para quedarse el toplevel sin imprimirlo.
var resumeTop *string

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
			fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", filepath.ToSlash(dest))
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
