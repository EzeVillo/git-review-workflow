package main

// forget.go: `git review forget`. El modo --delta queda en Go, con los mismos
// mensajes y el mismo orden que el verbo en shell (una rama, --all, --stale y
// --dry-run). --saved y --draft se validan acá —los rechazos salen en Go— y
// el cuerpo vuelve al shell antes de borrar nada.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// verbExit: el verbo ya escribió su mensaje y termina con este código.
// El log queda en `go`: no es un respaldo.
type verbExit struct{ code int }

func (v verbExit) Error() string { return "salida del verbo" }

func dieMsg(msg string) error {
	fmt.Fprintln(os.Stderr, "error: "+msg)
	return verbExit{code: 1}
}

func usageDie(line string, usage func(io.Writer)) error {
	if line != "" {
		fmt.Fprintln(os.Stderr, line)
	}
	usage(os.Stderr)
	return verbExit{code: 1}
}

func forgetUsage(w io.Writer) {
	fmt.Fprint(w, `usage: git review forget --delta ([--] <branch> | --all | --stale [--dry-run])
       git review forget --saved ([--] <branch> | --all) [--dry-run]
       git review forget --draft ([--] <branch> | --all | --reviewed) [--dry-run]

Discard the persistent state a review leaves behind. Choose one mode:

  --delta   forget the recorded last-reviewed tip used by git review start --delta
  --saved   discard a review paused with git review save: delete
            review-saved/<branch>, its banked edits and metadata, and roll back
            the --delta marker it left
  --draft   delete a walkthrough you drafted with git review walkthrough draft

--delta targets:
  <branch>     forget the marker(s) for one source branch (remote and --local)
  --all        forget every recorded marker
  --stale      forget markers whose branch no longer exists. Checks remote
               markers against the remote's branches and local markers
               against local branches
  --dry-run    with --stale, list what would be forgotten without forgetting it

--saved targets:
  <branch>     discard the saved review for one source branch
  --all        discard every saved review
  --dry-run    list what would be discarded without discarding it

--draft targets:
  <branch>     delete the draft written for one branch
  --all        delete every draft
  --reviewed   delete only the drafts whose review is over: the ones written
               against a tip your last completed review of that branch covered
  --dry-run    list what would be deleted without deleting it
`)
}

type forgetOpts struct {
	mode, arg            string
	all, stale, reviewed bool
	dry                  bool
}

func (o *forgetOpts) take(a string) error {
	if o.arg != "" {
		return usageDie("error: unexpected argument "+a, forgetUsage)
	}
	o.arg = a
	return nil
}

func (o *forgetOpts) setMode(mode string) error {
	if o.mode != "" && o.mode != mode {
		return dieMsg("use only one of --delta, --saved and --draft")
	}
	o.mode = mode
	return nil
}

func parseForget(args []string) (forgetOpts, error) {
	var o forgetOpts
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--h":
			forgetUsage(os.Stdout)
			return o, verbExit{code: 0}
		case a == "--delta" || a == "--saved" || a == "--draft":
			if err := o.setMode(strings.TrimPrefix(a, "--")); err != nil {
				return o, err
			}
		case a == "--all":
			o.all = true
		case a == "--stale":
			o.stale = true
		case a == "--reviewed":
			o.reviewed = true
		case a == "--dry-run":
			o.dry = true
		case a == "--":
			for _, p := range args[i+1:] {
				if err := o.take(p); err != nil {
					return o, err
				}
			}
			return o, nil
		case strings.HasPrefix(a, "-"):
			return o, usageDie("error: unknown option "+a, forgetUsage)
		default:
			if err := o.take(a); err != nil {
				return o, err
			}
		}
	}
	return o, nil
}

func forgetVerb(args []string) error {
	o, err := parseForget(args)
	if err != nil {
		return err
	}
	if o.mode == "" {
		forgetUsage(os.Stderr)
		return verbExit{code: 1}
	}
	switch o.mode {
	case "saved":
		return forgetSaved(o)
	case "draft":
		return forgetDraft(o)
	default:
		return forgetDelta(o)
	}
}

func forgetSaved(o forgetOpts) error {
	if o.stale {
		return dieMsg("--stale only applies to --delta")
	}
	if o.reviewed {
		return dieMsg("--reviewed only applies to --draft")
	}
	if o.arg != "" && o.all {
		return dieMsg("use either <branch> or --all, not both")
	}
	if o.arg == "" && !o.all {
		forgetUsage(os.Stderr)
		return verbExit{code: 1}
	}
	if err := requireRepo(); err != nil {
		return err
	}
	return unsupported{"modo saved"}
}

func forgetDraft(o forgetOpts) error {
	if o.stale {
		return dieMsg("--stale only applies to --delta")
	}
	n := 0
	if o.arg != "" {
		n++
	}
	if o.all {
		n++
	}
	if o.reviewed {
		n++
	}
	if n == 0 {
		forgetUsage(os.Stderr)
		return verbExit{code: 1}
	}
	if n != 1 {
		return dieMsg("use only one of <branch>, --all and --reviewed")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	if o.arg != "" {
		// El shell tira el stderr: el die de abajo es el único mensaje.
		_, code, err := runGit(true, "check-ref-format", "refs/heads/"+o.arg)
		if err != nil {
			return err
		}
		if code != 0 {
			return dieMsg("not a valid branch name: " + o.arg)
		}
	}
	return unsupported{"modo draft"}
}

func forgetDelta(o forgetOpts) error {
	if o.reviewed {
		return dieMsg("--reviewed only applies to --draft")
	}
	n := 0
	if o.arg != "" {
		n++
	}
	if o.all {
		n++
	}
	if o.stale {
		n++
	}
	if n == 0 {
		forgetUsage(os.Stderr)
		return verbExit{code: 1}
	}
	if n != 1 {
		return dieMsg("use only one of <branch>, --all and --stale")
	}
	if o.dry && !o.stale {
		return dieMsg("--dry-run only applies to --stale")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	format, err := objectFormat()
	if err != nil {
		return err
	}
	remote, err := configOr("reviewworkflow.remote", "origin")
	if err != nil {
		return err
	}
	if o.arg != "" {
		return forgetOne(format, o.arg)
	}
	keys, remoteAny, err := deltaMarkers()
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		fmt.Println("no delta markers recorded")
		return nil
	}
	if o.stale {
		return forgetStale(format, remote, keys, remoteAny, o.dry)
	}
	for _, key := range keys {
		src, label, _ := parseMarker(key)
		if err := forgetMarker(format, key, src, label, false); err != nil {
			return err
		}
	}
	return nil
}

// requireRepo es `git rev-parse --git-dir >/dev/null 2>&1 || die`.
func requireRepo() error {
	cmd := gitCmd("rev-parse", "--git-dir")
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		return dieMsg("not a git repository")
	}
	return nil
}

func objectFormat() (string, error) {
	out, code, err := runGit(false, "rev-parse", "--show-object-format")
	if err != nil || code != 0 {
		return "", saveFailure{code: 1}
	}
	return strings.TrimRight(out, "\n"), nil
}

// configOr es `git config key || echo fallback`. Un valor vacío cuenta.
func configOr(key, fallback string) (string, error) {
	out, code, err := git("config", key)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return fallback, nil
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func configNonEmpty(key string) (bool, error) {
	out, code, err := runGit(true, "config", key)
	if err != nil {
		return false, err
	}
	if code != 0 {
		return false, nil
	}
	return strings.TrimRight(out, "\n") != "", nil
}

// runGit ejecuta git. discardErr tira stderr (el shell redirige 2>/dev/null
// en los config que pueden no existir). Un código de salida no es error.
func runGit(discardErr bool, args ...string) (string, int, error) {
	cmd := gitCmd(args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if discardErr {
		cmd.Stderr = io.Discard
	} else {
		cmd.Stderr = os.Stderr
	}
	err := cmd.Run()
	if err == nil {
		return out.String(), 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), exit.ExitCode(), nil
	}
	return "", -1, err
}

func forgetOne(format, arg string) error {
	any := false
	ok, err := configNonEmpty("reviewworkflow." + arg + ".reviewed")
	if err != nil {
		return err
	}
	if ok {
		if err := forgetMarker(format, "reviewworkflow."+arg+".reviewed", arg, "", false); err != nil {
			return err
		}
		any = true
	}
	ok, err = configNonEmpty("reviewworkflowlocal." + arg + ".reviewed")
	if err != nil {
		return err
	}
	if ok {
		if err := forgetMarker(format, "reviewworkflowlocal."+arg+".reviewed", arg, " (local)", false); err != nil {
			return err
		}
		any = true
	}
	if !any {
		fmt.Printf("no delta marker recorded for %s\n", arg)
	}
	return nil
}

// deltaMarkers junta las dos secciones en el orden del shell: primero
// reviewworkflow.* y después reviewworkflowlocal.*.
func deltaMarkers() (keys []string, remoteAny bool, err error) {
	remote, err := configRegexp(`^reviewworkflow\..*\.reviewed$`)
	if err != nil {
		return nil, false, err
	}
	local, err := configRegexp(`^reviewworkflowlocal\..*\.reviewed$`)
	if err != nil {
		return nil, false, err
	}
	for _, line := range remote {
		key, _, _ := strings.Cut(line, " ")
		if key == "" {
			continue
		}
		keys = append(keys, key)
		remoteAny = true
	}
	for _, line := range local {
		key, _, _ := strings.Cut(line, " ")
		if key != "" {
			keys = append(keys, key)
		}
	}
	return keys, remoteAny, nil
}

func configRegexp(pattern string) ([]string, error) {
	out, code, err := runGit(true, "config", "--get-regexp", pattern)
	if err != nil {
		return nil, err
	}
	if code == 1 {
		return nil, nil
	}
	if code != 0 {
		return nil, saveFailure{code: code}
	}
	return nonEmptyLines(out), nil
}

func parseMarker(key string) (src, label string, local bool) {
	if rest, ok := strings.CutPrefix(key, "reviewworkflowlocal."); ok {
		return strings.TrimSuffix(rest, ".reviewed"), " (local)", true
	}
	rest, _ := strings.CutPrefix(key, "reviewworkflow.")
	return strings.TrimSuffix(rest, ".reviewed"), "", false
}

func forgetMarker(format, key, src, label string, dry bool) error {
	if dry {
		fmt.Printf("would forget delta marker for %s%s\n", src, label)
		return nil
	}
	if err := unsetDelta(format, key); err != nil {
		return err
	}
	fmt.Printf("forgot delta marker for %s%s\n", src, label)
	return nil
}

// unsetDelta es review_unset_delta: el --unset que no existe no se ve, y la
// ref refs/review-delta/<blob> se borra sólo si está.
func unsetDelta(format, key string) error {
	ref := "refs/review-delta/" + blobID(format, []byte(key))
	gitQuiet("config", "--unset", key)
	ok, err := refExists(ref)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	return gitNoOut("update-ref", "-d", ref)
}

// setDelta es review_set_delta. Lo usa clean al deshacer un marcador.
func setDelta(format, key, value string) error {
	ref := "refs/review-delta/" + blobID(format, []byte(key))
	ok, err := commitExists(value)
	if err != nil {
		return err
	}
	if ok {
		if _, err := gitW(nil, "update-ref", ref, value); err != nil {
			return err
		}
	} else {
		exists, err := refExists(ref)
		if err != nil {
			return err
		}
		if exists {
			if _, err := gitW(nil, "update-ref", "-d", ref); err != nil {
				return err
			}
		}
	}
	_, err = gitW(nil, "config", key, value)
	return err
}

func forgetStale(format, remote string, keys []string, remoteAny, dry bool) error {
	var advertised map[string]string
	var specs []string
	specsFailed := false
	if remoteAny {
		names, err := lsRemoteNames(remote)
		if err != nil {
			return err
		}
		advertised = map[string]string{}
		for _, n := range names {
			advertised[n] = "1"
		}
		specs, specsFailed, err = fetchSpecs(remote)
		if err != nil {
			return err
		}
	}
	any, unresolved := false, false
	for _, key := range keys {
		src, _, local := parseMarker(key)
		if local {
			ok, err := refExists("refs/heads/" + src)
			if err != nil {
				return err
			}
			if ok {
				continue
			}
			if err := forgetMarker(format, key, src, " (local; "+src+" no longer exists)", dry); err != nil {
				return err
			}
			any = true
			continue
		}
		if specsFailed {
			unresolved = true
			continue
		}
		ref, status := fetchSource(specs, advertised, "refs/remotes/"+remote+"/"+src, "refs/heads/"+src)
		switch status {
		case 0, 3:
			continue
		case 2:
			shown := ref
			if rest, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
				shown = rest
			}
			if err := forgetMarker(format, key, src, " ("+remote+"/"+shown+" no longer exists)", dry); err != nil {
				return err
			}
			any = true
		case 4:
			// review_fetch_source muere en el momento, aunque ya haya olvidado
			// marcadores anteriores. No se vuelve a correr el verbo.
			return dieMsg("ambiguous fetch refspecs for " + remote + "/" + src)
		default:
			unresolved = true
		}
	}
	if unresolved {
		return verbExit{code: 1}
	}
	if !any {
		fmt.Println("no stale delta markers (every branch still exists)")
	}
	return nil
}

func lsRemoteNames(remote string) ([]string, error) {
	cmd := gitCmd("ls-remote", "--", remote)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, dieMsg("could not list branches on " + remote)
	}
	var names []string
	for _, line := range nonEmptyLines(out.String()) {
		if _, name, ok := strings.Cut(line, "\t"); ok && name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// fetchSpecs lee remote.<r>.fetch. El código 1 es «no hay spec» (lista vacía).
// Otro código deja specs en nil y failed en true: cada marcador remoto queda
// sin resolver, como el return 1 de review_fetch_source, y el stderr de git
// ya se mostró.
func fetchSpecs(remote string) (specs []string, failed bool, err error) {
	out, code, err := runGit(false, "config", "--get-all", "remote."+remote+".fetch")
	if err != nil {
		return nil, false, err
	}
	if code == 1 {
		return nil, false, nil
	}
	if code != 0 {
		return nil, true, nil
	}
	return nonEmptyLines(out), false, nil
}
