package main

// abort.go: `git review abort`, con o sin --expect-state, para una review en
// el lugar (whole, walk o step con reviewstep=tip) que vuelve a una rama.
//
// El shell no transfiere los comentarios: los descarta (rm de la sesión) tras
// el lock. Se reutilizan el lock, la lectura de config y la protección del
// checkout de save. Ante cualquier caso que no cubre, vuelve al shell sin
// haber escrito nada. Después del lock, un fallo de custodia imprime el
// mensaje del shell y no lo vuelve a ejecutar.

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// abortConfigRE incluye el marcador de delta (reviewworkflow*), que no vive
// en la sección de la rama. Las claves ajenas a branch.*.review van a extra
// y no entran en el guard.
const abortConfigRE = reviewConfigRE + `|^reviewworkflow`

type refLeaf struct{ name, oid string }

type abortCtx struct {
	*saveCtx
	prev, marker, deltaRef, deltaOID string
	edits, undos, sessions           []refLeaf
	fixes                            bool
	// compare es reviewreadonly=1: sin marcador de delta, y la sesión que se
	// suelta es la de review-compare. cmp es lo que comments_retain_compare
	// publica, para cualquier sesión de comentarios de compare.
	compare    bool
	cmp        *comparePlan
	cmpSession bool // review_find_session compare <nombre>
}

// abortVerb cancela la review. Con un error unsupported y wrote=false, nada
// cambió (el lock, si se llegó a tomar, ya se soltó).
func abortVerb(expect string) (outcome, error) {
	a, err := loadAbort(expect)
	if err != nil {
		return outcome{}, err
	}
	out, err := a.write()
	if err != nil {
		return outcome{wrote: true, cleanup: a.saveCtx.cleanup}, err
	}
	return outcome{stdout: out, wrote: true}, nil
}

// loadAbort reads only what says where things are: abort also discards a
// review with broken metadata, or one of an older version.
func loadAbort(expect string) (*abortCtx, error) {
	s, err := openActive(abortConfigRE, expect)
	if err != nil {
		return nil, err
	}
	r := s.r
	if n, ok := abortPendingFinish(r); ok {
		return nil, n
	}
	if s.src = r.key("reviewsource"); s.src == "" {
		return nil, missingMetadata(r.cur, "")
	}
	a := &abortCtx{saveCtx: s, compare: r.key("reviewreadonly") == "1"}
	a.marker = "reviewworkflow." + s.src + ".reviewed"
	if r.key("reviewlocal") == "1" {
		a.marker = "reviewworkflowlocal." + s.src + ".reviewed"
	}
	a.prev = r.key("reviewprevreviewed")
	a.deltaRef = "refs/review-delta/" + blobID(r.format, []byte(a.marker))
	if err := a.loadRefs(); err != nil {
		return nil, err
	}
	if s.managed = r.key("reviewworkspacepath"); s.managed == "" {
		if err := s.planReturn("abort", ", then run git review clean "+s.src); err != nil {
			return nil, err
		}
	}
	return a, a.loadComments()
}

// loadRefs junta las ramas de retorno, el marcador de delta, las hojas de
// edits/undo y las sesiones de start. Una sola llamada.
func (a *abortCtx) loadRefs() error {
	s := a.saveCtx
	patterns := []string{
		"refs/heads/review-saved",
		"refs/heads/review-fixes/" + s.src,
		"refs/review-edits/" + s.src + "/",
		"refs/review-undo/" + s.src + "/",
		"refs/worktree/review-start/",
		"refs/worktree/review-compare/",
		"refs/review-delta/",
	}
	patterns = append(patterns, s.returnPatterns()...)
	out, code, err := git(append([]string{"for-each-ref", "--format=%(refname) %(objectname)"}, patterns...)...)
	if err != nil || code != 0 {
		return stopMsg("could not read the branches")
	}
	s.refs = map[string]bool{}
	// review_drop_session start|compare "$src". compare_retain_objects mira la
	// sesión de compare con el nombre de la rama (review_find_session).
	kind := "start"
	if a.compare {
		kind = "compare"
	}
	keyed := "refs/worktree/review-" + kind + "/session-key/" + blobID(s.r.format, []byte(s.src))
	legacy := "refs/worktree/review-" + kind + "/session/" + s.src
	cmpName := strings.TrimPrefix(s.r.cur, "review/")
	cmpKeyed := "refs/worktree/review-compare/session-key/" + blobID(s.r.format, []byte(cmpName))
	cmpLegacy := "refs/worktree/review-compare/session/" + cmpName
	editP, undoP := "refs/review-edits/"+s.src+"/", "refs/review-undo/"+s.src+"/"
	for _, line := range nonEmptyLines(string(out)) {
		ref, oid, _ := strings.Cut(line, " ")
		if ref == cmpKeyed || ref == cmpLegacy {
			a.cmpSession = true
		}
		name := ref
		s.refs[name] = true
		switch {
		case name == "refs/heads/review-fixes/"+s.src:
			a.fixes = true
		case name == a.deltaRef:
			a.deltaOID = oid
		case name == keyed || name == legacy:
			a.sessions = append(a.sessions, refLeaf{name, oid})
		case strings.HasPrefix(name, editP) && !strings.Contains(strings.TrimPrefix(name, editP), "/"):
			a.edits = append(a.edits, refLeaf{name, oid})
		case strings.HasPrefix(name, undoP) && !strings.Contains(strings.TrimPrefix(name, undoP), "/"):
			a.undos = append(a.undos, refLeaf{name, oid})
		}
	}
	return nil
}

// loadComments takes the session that abort deletes. The comments of a
// comparison outlive it: its session is published first.
func (a *abortCtx) loadComments() error {
	s := a.saveCtx
	if err := s.takeCustody(s.r.cur); err != nil || s.session == "" {
		return err
	}
	kind, err := s.manifestField(s.manifest, "kind")
	if err != nil {
		return err
	}
	a.cmp, err = s.planCompare(kind, a.cmpSession, s.refs)
	return err
}

// write sigue el orden del shell: switch, borrar la sesión, borrar la rama,
// restaurar el delta, soltar la sesión de start y las hojas de edits/undo.
func (a *abortCtx) write() ([]byte, error) {
	s := a.saveCtx
	if s.session != "" {
		if err := s.lock(); err != nil {
			return nil, err
		}
		if err := s.recheckCustody(); err != nil {
			return nil, err
		}
		if a.cmp != nil && a.cmp.publish {
			if err := s.publishCompare(a.cmp); err != nil {
				return nil, err
			}
		}
	}
	// Salir de la review y borrar lo suyo no se deja por la mitad.
	shield()
	if s.managed != "" {
		if err := detachCheckout(s.r.head); err != nil {
			return nil, err
		}
	} else if _, err := gitW(nil, s.switchBack()...); err != nil {
		return nil, err
	}
	if s.session != "" {
		if err := os.RemoveAll(s.ccDir); err != nil {
			return nil, saveFailure{msg: err.Error(), code: 1}
		}
	}
	if _, err := gitW(nil, "branch", "-D", s.r.cur); err != nil {
		return nil, err
	}
	if !a.compare {
		if err := a.syncDelta(); err != nil {
			return nil, err
		}
	}
	if err := a.deleteRefs(a.dropSessions(), true); err != nil {
		return nil, err
	}
	if err := a.deleteRefs(a.edits, false); err != nil {
		return nil, err
	}
	if a.fixes {
		if _, err := gitW(nil, "branch", "-D", "review-fixes/"+s.src); err != nil {
			return nil, err
		}
	}
	if err := a.deleteRefs(a.undos, false); err != nil {
		return nil, err
	}
	s.unlock()
	if s.managed != "" {
		return []byte(fmt.Sprintf("aborted review of %s; retained %s\n", s.src, s.managed)), nil
	}
	return []byte(fmt.Sprintf("aborted review of %s; returned to %s\n", s.src, s.target)), nil
}

// dropSessions: review_drop_session no hace nada mientras quede
// review-saved/<src>. La rama review/<src> ya se borró.
func (a *abortCtx) dropSessions() []refLeaf {
	if a.refs["refs/heads/review-saved/"+a.src] {
		return nil
	}
	return a.sessions
}

func sameExtra(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// syncDelta es review_set_delta o review_unset_delta. El --unset del marcador
// ausente no debe verse: el shell lo descarta.
func (a *abortCtx) syncDelta() error {
	if a.prev != "" {
		ok, err := commitExists(a.prev)
		if err != nil {
			return saveFailure{code: 1}
		}
		if ok {
			if _, err := gitW(nil, "update-ref", a.deltaRef, a.prev); err != nil {
				return err
			}
		} else if a.deltaOID != "" {
			if _, err := gitW(nil, "update-ref", "-d", a.deltaRef); err != nil {
				return err
			}
		}
		_, err = gitW(nil, "config", a.marker, a.prev)
		return err
	}
	gitQuiet("config", "--unset", a.marker)
	if a.deltaOID != "" {
		if _, err := gitW(nil, "update-ref", "-d", a.deltaRef); err != nil {
			return err
		}
	}
	return nil
}

func (a *abortCtx) deleteRefs(refs []refLeaf, withOID bool) error {
	if len(refs) == 0 {
		return nil
	}
	var b strings.Builder
	for _, r := range refs {
		if withOID && r.oid != "" {
			fmt.Fprintf(&b, "delete %s %s\n", r.name, r.oid)
		} else {
			fmt.Fprintf(&b, "delete %s\n", r.name)
		}
	}
	if gitStdin(b.String(), "update-ref", "--no-deref", "--stdin") != nil {
		return saveFailure{code: 1}
	}
	return nil
}

// gitQuiet ejecuta git y tira las dos salidas. Para `config --unset` de un
// marcador que puede no existir (el shell hace 2>/dev/null || true).
func gitQuiet(args ...string) {
	cmd := gitCmd(args...)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	_ = cmd.Run()
}
