package main

// wsopen.go: directorio nuevo de un checkout aislado y de finish --workspace.
// resolveNewDir, el remoto del origen y verifyOpen los usan el launch y el
// cierre. open, status, next, prev y diff del verbo workspace se retiraron.

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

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
