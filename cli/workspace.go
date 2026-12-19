package main

// workspace.go: la parte de los checkouts administrados (`start --isolated`,
// `compare --isolated`, `reviewworkflow.checkout=isolated`) que comparten los
// verbos portados. Esos checkouts son worktrees enlazados bajo
// $XDG_STATE_HOME/git-review/reviews/. Su gitdir lleva `review-checkout-origin`
// con el gitdir que guarda comentarios y borradores (review_persistence_gitdir),
// y la rama review/<src> lleva `reviewworkspacepath` con la raíz del checkout.
// save y abort no vuelven a una rama: sueltan el HEAD (review_detach_checkout)
// y el checkout queda como está.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// persistenceGitdir es review_persistence_gitdir para un gitdir absoluto: el
// mismo gitdir si no hay marcador; si lo hay, el origen que nombra, siempre
// que sea un directorio del mismo repositorio (mismo common dir). Lo que el
// shell rechazaría (un marcador que no es un archivo, un origen ausente o de
// otro repo) no está cubierto: vuelve al shell, que da su error.
func persistenceGitdir(gitdir string) (string, error) {
	marker := gitdir + "/review-checkout-origin"
	st, err := os.Lstat(marker)
	if errors.Is(err, fs.ErrNotExist) {
		return gitdir, nil
	}
	if err != nil || !st.Mode().IsRegular() {
		return "", unsupported{"checkout aislado: marcador inválido"}
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		return "", unsupported{"checkout aislado: marcador ilegible"}
	}
	// $(cat) recorta los LF finales.
	origin := strings.TrimRight(string(data), "\n")
	if origin == "" || strings.ContainsAny(origin, "\x00\r\n") {
		return "", unsupported{"checkout aislado: origen con forma inesperada"}
	}
	if fi, err := os.Stat(origin); err != nil || !fi.IsDir() {
		return "", unsupported{"checkout aislado: origen ausente"}
	}
	common, err := canonicalCommon()
	if err != nil {
		return "", err
	}
	originCommon, err := canonicalCommon("--git-dir=" + origin)
	if err != nil {
		return "", err
	}
	if common != originCommon {
		return "", unsupported{"checkout aislado: origen de otro repositorio"}
	}
	return origin, nil
}

// canonicalCommon es `cd -P -- "$(git [pre] rev-parse --git-common-dir)" &&
// pwd -P`.
func canonicalCommon(pre ...string) (string, error) {
	out, code, err := git(append(pre, "rev-parse", "--git-common-dir")...)
	if err != nil || code != 0 {
		return "", unsupported{"checkout aislado: common dir"}
	}
	dir := strings.TrimRight(string(out), "\n")
	if !filepath.IsAbs(dir) {
		wd, err := os.Getwd()
		if err != nil {
			return "", unsupported{"cwd"}
		}
		dir = filepath.Join(wd, dir)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", unsupported{"checkout aislado: common dir"}
	}
	return filepath.Clean(real), nil
}

// storeDir: dónde viven comentarios y borradores de esta review.
func (r *review) storeDir() string {
	if r.store != "" {
		return r.store
	}
	return r.gitdir
}

// resolveStore fija r.store. Sin marcador no lanza ningún proceso.
func (r *review) resolveStore() error {
	if r.store != "" {
		return nil
	}
	store, err := persistenceGitdir(r.gitdir)
	if err != nil {
		return err
	}
	r.store = store
	return nil
}

// detachCheckout es review_detach_checkout: deja la rama sin tocar el índice
// ni el árbol. El shell lee HEAD otra vez; es el mismo commit que ya leyó Go.
func detachCheckout(head string) error {
	_, err := gitW(nil, "-c", "core.hooksPath=/dev/null", "update-ref", "--no-deref", "HEAD", head, head)
	return err
}
