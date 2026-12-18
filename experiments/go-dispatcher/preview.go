package main

// preview.go: `git review preview [--stat]`. El diff del árbol de trabajo
// contra la punta, en un índice desechable, para whole, walk y step con
// reviewstep=tip. El step numérico (el replay con --3way) vuelve al shell
// antes del snapshot. Un mktemp o cp inyectado no se esconde: el mensaje ya
// salió y se termina, sin volver a correr el verbo.

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func previewUsage(w io.Writer) {
	fmt.Fprint(w, `usage: git review preview [--stat]

Show the review edits you have made so far on the current review/* branch — the
same diff git review finish would extract — without committing, switching branch
or changing your working tree, so you can keep editing where you left off.

  --stat   show a diffstat summary instead of the full diff
`)
}

func previewVerb(args []string) error {
	stat := false
	for _, a := range args {
		switch a {
		case "-h", "--h":
			previewUsage(os.Stdout)
			return verbExit{code: 0}
		case "--stat":
			stat = true
		default:
			fmt.Fprintf(os.Stderr, "error: unexpected argument %s\n", a)
			previewUsage(os.Stderr)
			return verbExit{code: 1}
		}
	}
	// Una sola lectura, como el shell. Fuera de un repo el fatal de git ya
	// salió; el rechazo no lleva el prefijo «error:».
	cur, err := symbolicHead()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(cur, "review/") {
		if cur == "" {
			cur = "detached"
		}
		fmt.Fprintf(os.Stderr, "not on a review/* branch (HEAD is %s)\n", cur)
		return verbExit{code: 2}
	}
	if err := enterWorktreeRoot(); err != nil {
		return err
	}
	cfg, _, err := loadConfigWith(`^branch\..*\.review`)
	if err != nil {
		return err
	}
	pfx := "branch." + cur + "."
	src := cfg.get(pfx + "reviewsource")
	tip := cfg.get(pfx + "reviewtip")
	if src == "" || tip == "" {
		if src == "" {
			return dieMsg("missing review metadata; was " + cur + " created with git review start? Switch away, then delete it with 'git branch -D " + cur + "'.")
		}
		return dieMsg("missing review metadata; was " + cur + " created with git review start? Discard the review with 'git review abort'.")
	}
	mode, ok := cfg.lookup(pfx + "reviewmode")
	if !ok {
		mode = "whole"
	}
	if cfg.get(pfx+"reviewresume") == "conflict" {
		return dieMsg("git review finish is mid-conflict; resolve the markers and run git review finish --resume first")
	}
	unmerged, code, err := runGit(false, "ls-files", "--unmerged")
	if err != nil || code != 0 {
		return saveFailure{code: 1}
	}
	if strings.TrimRight(unmerged, "\n") != "" {
		return dieMsg("you have unresolved merge conflicts; resolve them first")
	}
	if mode == "step" {
		format, ferr := objectFormat()
		if ferr != nil {
			return ferr
		}
		r := &review{cur: cur, cfg: cfg, src: src, tip: tip, mode: mode, format: format}
		if _, err := r.loadStep(); err != nil {
			// Numérico, cursor ausente o metadatos corruptos: el shell imprime
			// el diagnóstico exacto. Todavía no hay snapshot.
			return err
		}
	}
	top, err := os.Getwd()
	if err != nil {
		return unsupported{"cwd"}
	}
	index, err := gitIndexPath()
	if err != nil {
		return err
	}
	tree, err := previewSnapshot(index, top, tip)
	if err != nil {
		return err
	}
	code, err = gitExit("diff", "--quiet", tip, tree)
	if err != nil {
		return saveFailure{code: 1}
	}
	if code == 0 {
		fmt.Println("no review changes yet — edit some files, then run git review preview again")
		return nil
	}
	diffArgs := []string{"-c", "core.quotePath=false", "diff"}
	if stat {
		diffArgs = append(diffArgs, "--stat")
	}
	diffArgs = append(diffArgs, tip, tree)
	return gitLive(diffArgs...)
}

// symbolicHead es `git symbolic-ref --quiet --short HEAD`. Fuera de un repo
// el fatal de git ya salió (no se descarta, igual que el shell).
func symbolicHead() (string, error) {
	// runGit deja el stderr a la vista. git() lo traga en el buffer de
	// stdout, y acá no hay respaldo que lo vuelva a imprimir.
	out, code, err := runGit(false, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", err
	}
	if code != 0 && out == "" {
		return "", nil
	}
	return strings.TrimRight(out, "\n"), nil
}

// enterWorktreeRoot es review_enter_worktree_root. Con prefijo y alguna
// variable GIT_* de las que el shell absolutiza, vuelve al shell antes de
// cambiar de directorio: el verbo se reejecuta desde el cwd original.
func enterWorktreeRoot() error {
	out, code, err := runGit(false, "rev-parse", "--show-prefix")
	if err != nil || code != 0 {
		return saveFailure{code: 1}
	}
	if strings.TrimRight(out, "\n") == "" {
		return nil
	}
	for _, k := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY", "GIT_GRAFT_FILE", "GIT_SHALLOW_FILE",
	} {
		if os.Getenv(k) != "" {
			return unsupported{"variables GIT_* al entrar a la raíz"}
		}
	}
	top, code, err := runGit(false, "rev-parse", "--show-toplevel")
	if err != nil || code != 0 {
		return saveFailure{code: 1}
	}
	if err := os.Chdir(strings.TrimRight(top, "\n")); err != nil {
		return unsupported{"no se pudo entrar a la raíz"}
	}
	return nil
}

func gitIndexPath() (string, error) {
	out, code, err := runGit(false, "rev-parse", "--git-path", "index")
	if err != nil || code != 0 {
		return "", saveFailure{code: 1}
	}
	return absGitPath(strings.TrimRight(out, "\n")), nil
}

// absGitPath es review_absolute_path: una ruta relativa se cuelga del cwd
// con barras, que es lo que git y el patrón de inyección ven.
func absGitPath(p string) string {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) {
		return p
	}
	if len(p) >= 3 && p[1] == ':' {
		return p
	}
	wd, err := os.Getwd()
	if err != nil {
		return p
	}
	return strings.ReplaceAll(wd, `\`, "/") + "/" + strings.ReplaceAll(p, `\`, "/")
}

// previewSnapshot es review_snapshot_worktree. El mktemp y el cp -p pasan
// por injectArgs con los argumentos del shell; el índice vivo no se toca.
func previewSnapshot(index, top, tip string) (string, error) {
	if err := injectArgs("mktemp", index+".review.XXXXXX"); err != nil {
		return "", saveFailure{code: 1}
	}
	candidate, err := createTemp(index + ".review")
	if err != nil {
		return "", saveFailure{code: 1}
	}
	defer os.Remove(candidate)
	defer os.Remove(candidate + ".lock")
	if err := injectArgs("cp", "-p", index, candidate); err != nil {
		return "", saveFailure{code: 1}
	}
	if err := copyPreserving(index, candidate); err != nil {
		// Nada escrito en el repo y el mensaje de cp no salió: el shell lo imprime.
		return "", unsupported{"cp del snapshot"}
	}
	env := []string{"GIT_INDEX_FILE=" + candidate}
	excludes, nested, err := snapshotExcludes(env, top, tip)
	if err != nil {
		return "", err
	}
	add := []string{"-c", "core.splitIndex=false", "add", "-A"}
	if len(nested) > 0 {
		args := append([]string{"-c", "core.splitIndex=false", "--no-literal-pathspecs", "add", "-u", "--", ":/"}, excludes...)
		if _, err := gitW(env, args...); err != nil {
			return "", err
		}
		excludes = append(excludes, nested...)
	}
	if len(excludes) > 0 {
		add = append([]string{"-c", "core.splitIndex=false", "--no-literal-pathspecs", "add", "-A", "--", ":/"}, excludes...)
	}
	if _, err := gitW(env, add...); err != nil {
		return "", err
	}
	return gitW(env, "write-tree")
}
