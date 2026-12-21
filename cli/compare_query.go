package main

// compare_query.go: the queries of `git review compare` that open nothing.
// --sources lists branches and tags. --prepare pins the two sides and prints what can be
// opened; a fetch: selector brings its branch into a private ref, without moving
// the tracking one nor FETCH_HEAD. --release lets go of the pin.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

func compareQuery(args cmpArgs) (outcome, error) {
	switch args.query {
	case "sources":
		if args.porcelain != "1" || args.haveA != 0 || args.haveB != 0 {
			return cmpDie("--sources requires --porcelain and no revisions")
		}
		return compareSources()
	case "prepare":
		if args.porcelain != "1" || args.haveA != 1 || args.haveB != 1 {
			return cmpDie("--prepare requires --porcelain and two revisions")
		}
		return comparePrepare(args)
	case "release":
		if args.porcelain != "" || args.haveA != 1 || args.haveB != 0 {
			return cmpDie("--release requires a prepared comparison token")
		}
		return compareRelease(args.a)
	default:
		return outcome{}, stopMsg("could not read the prepared comparisons")
	}
}

// compareSources skips symbolic refs. The longest configured remote that prefixes
// the path names the remote; when none does, only the cached row is printed.
// Tags get a record of their own: a client that predates them reads every
// compare-source as a branch version. They come last, newest version first, and
// without reading the objects, so one broken tag does not hide the rest.
func compareSources() (outcome, error) {
	remoteOut, remoteErr, code, err := gitErr("remote")
	if err != nil {
		return outcome{}, stopMsg("could not read the remotes")
	}
	if code != 0 {
		return outcome{stderr: remoteErr, code: code}, nil
	}
	refOut, refErr, code, err := gitErr("for-each-ref", "--format=%(refname) %(symref)", "refs/heads/", "refs/remotes/")
	if err != nil {
		return outcome{}, stopMsg("could not read the branches")
	}
	var p porcelain
	p.row("compare-sources", "1")
	if code != 0 {
		return outcome{stdout: p.Bytes(), stderr: refErr, code: code}, nil
	}
	remotes := splitLines(string(remoteOut))
	for _, line := range splitLines(string(refOut)) {
		fields := strings.Fields(line)
		if len(fields) != 1 {
			continue
		}
		ref := fields[0]
		switch {
		case strings.HasPrefix(ref, "refs/heads/"):
			name := strings.TrimPrefix(ref, "refs/heads/")
			if reviewNamespace(name) {
				continue
			}
			p.row("compare-source", name, "local", "-", ref)
		case strings.HasPrefix(ref, "refs/remotes/"):
			path := strings.TrimPrefix(ref, "refs/remotes/")
			remote := ""
			for _, candidate := range remotes {
				if len(candidate) > len(remote) && strings.HasPrefix(path, candidate+"/") {
					remote = candidate
				}
			}
			configured := remote != ""
			if !configured {
				slash := strings.IndexByte(path, '/')
				if slash < 0 {
					continue
				}
				remote = path[:slash]
			}
			name := path[len(remote)+1:]
			if name == "HEAD" || reviewNamespace(name) {
				continue
			}
			if configured {
				p.row("compare-source", name, "remote", remote, "fetch:"+remote+":"+name)
			}
			p.row("compare-source", name, "cached", remote, ref)
		}
	}
	tagOut, tagErr, code, err := gitErr("for-each-ref", "--sort=-version:refname", "--format=%(refname)", "refs/tags/")
	if err != nil {
		return outcome{}, stopMsg("could not read the tags")
	}
	if code != 0 {
		return outcome{stdout: p.Bytes(), stderr: tagErr, code: code}, nil
	}
	for _, ref := range splitLines(string(tagOut)) {
		p.row("compare-tag", strings.TrimPrefix(ref, "refs/tags/"), ref)
	}
	return outcome{stdout: p.Bytes()}, nil
}

func reviewNamespace(name string) bool {
	return strings.HasPrefix(name, "review/") ||
		strings.HasPrefix(name, "review-fixes/") ||
		strings.HasPrefix(name, "review-saved/")
}

func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// comparePrepare handles two commits that are already here. The offers are read
// before the ref is written, so an error leaves nothing to undo.
func comparePrepare(args cmpArgs) (outcome, error) {
	if strings.ContainsAny(args.a+args.b, "\n\r\t") {
		return cmpDie("comparison revisions cannot contain tabs or newlines")
	}
	if strings.HasPrefix(args.a, "fetch:") || strings.HasPrefix(args.b, "fetch:") {
		return comparePrepareFetch(args)
	}
	os.Setenv("GIT_NO_LAZY_FETCH", "1")
	aCommit, err := commitOID(args.a)
	if err != nil {
		return outcome{}, err
	}
	if aCommit == "" {
		return cmpDie("unknown commit: " + args.a)
	}
	bCommit, err := commitOID(args.b)
	if err != nil {
		return outcome{}, err
	}
	if bCommit == "" {
		return cmpDie("unknown commit: " + args.b)
	}
	format, err := objectFormat()
	if err != nil {
		return outcome{}, err
	}
	offers, err := comparePrepareOffers(format, args.a, args.b, aCommit, bCommit)
	if err != nil {
		return outcome{}, err
	}
	token := newToken(format)
	if aCommit == bCommit {
		return cmpDie(args.a + " and " + args.b + " are the same commit; nothing to compare")
	}
	if !hexObject(token, 40) && !hexObject(token, 64) {
		return cmpDie("invalid prepared comparison")
	}
	pack, err := comparePack(format, args.a, args.b, aCommit, bCommit)
	if err != nil {
		return outcome{wrote: true}, err
	}
	ref := "refs/worktree/review-compare/pending/" + token
	upOut, errOut, code, err := gitErr("update-ref", ref, pack)
	if err != nil {
		return outcome{wrote: true}, err
	}
	if code != 0 {
		return outcome{stdout: upOut, stderr: errOut, code: code}, nil
	}
	var p porcelain
	p.Write(upOut)
	p.Write(offers)
	p.row("comparison-prepared", token)
	return outcome{stdout: p.Bytes(), stderr: errOut}, nil
}

// comparePrepareOffers: the draft of the comparison or, without one, the draft of
// the branch of b.
func comparePrepareOffers(format, a, b, aCommit, bCommit string) ([]byte, error) {
	abs, code, err := gitOut("rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 || abs == "" {
		return nil, stopMsg("could not read the current checkout")
	}
	store, err := persistenceGitdir(abs)
	if err != nil {
		return nil, err
	}
	plan := &draftPlan{format: format, gitdir: store, aSel: a, bSel: b, acommit: aCommit, bcommit: bCommit}
	if err := plan.compareUseDraft(); err != nil {
		return nil, err
	}
	own, err := draftFile(store+"/review-walkthrough", plan.compareID())
	if err != nil {
		return nil, err
	}
	reads := own
	if plan.seed != "" {
		reads = plan.seed
	}
	var out porcelain
	if err := rangeOffers(&out, offerRange{tip: bCommit, lower: aCommit, origin: aCommit, reads: reads, own: own, compare: true}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func compareWalkGitdir() (string, error) {
	rel, code, err := gitOut("rev-parse", "--git-dir")
	if err != nil || code != 0 || rel == "" {
		return "", stopMsg("could not read the current checkout")
	}
	abs, code, err := gitOut("rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 || abs == "" {
		return "", stopMsg("could not read the current checkout")
	}
	store, err := persistenceGitdir(abs)
	if err != nil {
		return "", err
	}
	if store == abs {
		return rel, nil
	}
	return store, nil
}

// preparedCompareCommits refuses a token that is foreign, expired or missing. The
// third value is the pending pack.
func preparedCompareCommits(args cmpArgs) (string, string, string, error) {
	if strings.ContainsAny(args.a+args.b, "\n\r\t") {
		return "", "", "", stopMsg("comparison revisions cannot contain tabs or newlines")
	}
	format, err := objectFormat()
	if err != nil {
		return "", "", "", err
	}
	plan := &draftPlan{format: format}
	plan.a.comparePrepared = args.prepared
	if err := plan.compareResolve(args.a, args.b); err != nil {
		return "", "", "", err
	}
	return plan.acommit, plan.bcommit, plan.comparePack, nil
}

func compareRelease(token string) (outcome, error) {
	if !hexObject(token, 40) && !hexObject(token, 64) {
		return cmpDie("invalid prepared comparison")
	}
	ref := "refs/worktree/review-compare/pending/" + token
	out, errOut, code, err := gitErr("update-ref", "-d", ref)
	if err != nil {
		return outcome{}, stopMsg("could not release the prepared comparison")
	}
	if code != 0 {
		return outcome{stdout: out, stderr: errOut, code: code}, nil
	}
	return outcome{stdout: out, stderr: errOut}, nil
}

// prepSide is one side of --prepare: a commit, or a fetch: that has still to be
// brought into its private ref.
type prepSide struct {
	commit, remote, src string
	res                 outcome
	err                 error
	done                bool
}

// refCache remembers what the last remote advertised.
type refCache struct {
	remote string
	refs   map[string]string
}

// comparePrepareFetch handles the fetch: selectors. The remote is asked before
// anything is written; from then on, a failure removes the refs.
func comparePrepareFetch(args cmpArgs) (outcome, error) {
	os.Setenv("GIT_NO_LAZY_FETCH", "1")
	var cache refCache
	a := resolvePrepareSide(args.a, &cache)
	if a.done {
		return a.res, a.err
	}
	b := resolvePrepareSide(args.b, &cache)
	if b.done {
		return b.res, b.err
	}
	format, err := objectFormat()
	if err != nil {
		return outcome{}, err
	}
	token := newToken(format)
	pending := "refs/worktree/review-compare/pending/" + token
	ready := false
	cleanup := armUndo(func() {
		compareFetchCleanup(pending, a.remote != "", b.remote != "", ready)
	}).run
	defer cleanup()
	// fail reports the error before the cleanup, which can print its own.
	fail := func(res outcome, ferr error) (outcome, error) {
		if ferr == nil && len(res.stderr) > 0 {
			_, _ = os.Stderr.Write(res.stderr)
			res.stderr = nil
		}
		cleanup()
		return res, ferr
	}
	if a.remote != "" || b.remote != "" {
		lease, lerr := compareLease("Prepare comparison")
		if lerr != nil {
			cleanup()
			return outcome{wrote: true}, lerr
		}
		_, errOut, lcode, lerr := gitErr("update-ref", pending+"-lease", lease)
		if lerr != nil {
			cleanup()
			return outcome{wrote: true}, lerr
		}
		if lcode != 0 {
			return fail(outcome{stderr: errOut, code: lcode}, nil)
		}
	}
	if a.remote != "" && a.remote == b.remote && a.src == b.src {
		return fail(cmpDie(args.a + " and " + args.b + " select the same remote branch; nothing to compare"))
	}
	fetchInto := func(remote string, specs ...string) (outcome, error, bool) {
		res, ferr := fetchIsolated(remote, specs...)
		if ferr != nil || res.code != 0 {
			res, ferr = fail(res, ferr)
			return res, ferr, true
		}
		return outcome{}, nil, false
	}
	if a.remote != "" && a.remote == b.remote {
		if res, ferr, stop := fetchInto(a.remote, a.src+":"+pending+"-base", b.src+":"+pending+"-target"); stop {
			return res, ferr
		}
	} else {
		if a.remote != "" {
			if res, ferr, stop := fetchInto(a.remote, a.src+":"+pending+"-base"); stop {
				return res, ferr
			}
		}
		if b.remote != "" {
			if res, ferr, stop := fetchInto(b.remote, b.src+":"+pending+"-target"); stop {
				return res, ferr
			}
		}
	}
	if a.remote != "" {
		oid, oerr := commitOID(pending + "-base")
		if oerr != nil {
			cleanup()
			return outcome{wrote: true}, oerr
		}
		if oid == "" {
			return fail(cmpDie("unknown commit: " + pending + "-base"))
		}
		a.commit = oid
	}
	if b.remote != "" {
		oid, oerr := commitOID(pending + "-target")
		if oerr != nil {
			cleanup()
			return outcome{wrote: true}, oerr
		}
		if oid == "" {
			return fail(cmpDie("unknown commit: " + pending + "-target"))
		}
		b.commit = oid
	}
	if a.commit == b.commit {
		return fail(cmpDie(args.a + " and " + args.b + " are the same commit; nothing to compare"))
	}
	offers, oerr := comparePrepareOffers(format, args.a, args.b, a.commit, b.commit)
	if oerr != nil {
		cleanup()
		return outcome{wrote: true}, oerr
	}
	pack, perr := comparePack(format, args.a, args.b, a.commit, b.commit)
	if perr != nil {
		cleanup()
		return outcome{wrote: true}, perr
	}
	upOut, errOut, pcode, perr := gitErr("update-ref", pending, pack)
	if perr != nil {
		cleanup()
		return outcome{wrote: true}, perr
	}
	if pcode != 0 {
		return fail(outcome{stdout: upOut, stderr: errOut, code: pcode}, nil)
	}
	var p porcelain
	p.Write(upOut)
	p.Write(offers)
	p.row("comparison-prepared", token)
	ready = true
	cleanup()
	return outcome{stdout: p.Bytes(), stderr: errOut}, nil
}

// resolvePrepareSide checks a fetch: against what the remote advertises. Its
// objects come later, when the token exists.
func resolvePrepareSide(sel string, cache *refCache) prepSide {
	if !strings.HasPrefix(sel, "fetch:") {
		oid, err := commitOID(sel)
		if err != nil {
			return prepSide{err: err, done: true}
		}
		if oid == "" {
			return prepSide{res: mustDie("unknown commit: " + sel), done: true}
		}
		return prepSide{commit: oid}
	}
	rest := strings.TrimPrefix(sel, "fetch:")
	remote, branch, found := strings.Cut(rest, ":")
	if !found || branch == "" || remote == "" {
		return prepSide{res: mustDie("unknown remote branch: " + sel), done: true}
	}
	_, code, err := git("check-ref-format", "refs/heads/"+branch)
	if err != nil {
		return prepSide{err: stopMsg("could not check the branch name"), done: true}
	}
	if code != 0 {
		return prepSide{res: mustDie("unknown remote branch: " + sel), done: true}
	}
	names, code, err := git("remote")
	if err != nil || code != 0 {
		return prepSide{err: stopMsg("could not read the remotes"), done: true}
	}
	known := false
	for _, name := range splitLines(string(names)) {
		if name == remote {
			known = true
			break
		}
	}
	if !known {
		return prepSide{res: mustDie("unknown remote branch: " + sel), done: true}
	}
	if cache.remote != remote {
		advertised, lsErr, lerr := lsRemoteMap(remote)
		if lerr != nil {
			msg := append(append([]byte{}, lsErr...), []byte("error: could not list refs on "+remote+"\n")...)
			return prepSide{res: outcome{stderr: msg, code: 1}, done: true}
		}
		cache.remote, cache.refs = remote, advertised
	}
	specs, failed, serr := fetchSpecs(remote)
	if serr != nil {
		return prepSide{err: serr, done: true}
	}
	if failed {
		return prepSide{res: outcome{code: 1}, done: true}
	}
	src, status := fetchSource(specs, cache.refs, "refs/remotes/"+remote+"/"+branch, "refs/heads/"+branch)
	switch status {
	case 0:
		return prepSide{remote: remote, src: src}
	case 2, 3:
		return prepSide{res: mustDie("could not resolve remote ref: " + sel), done: true}
	case 4:
		return prepSide{res: mustDie("ambiguous fetch refspecs for " + remote + "/" + branch), done: true}
	default:
		return prepSide{res: outcome{code: 1}, done: true}
	}
}

func mustDie(msg string) outcome {
	res, _ := cmpDie(msg)
	return res
}

// compareLease has no identity nor dates, so it depends only on its message.
func compareLease(message string) (string, error) {
	tree, err := gitIn("", "mktree")
	if err != nil {
		return "", err
	}
	return gitW([]string{"GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE="},
		"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost", "-c", "commit.gpgSign=false",
		"commit-tree", tree, "-m", message)
}

// fetchIsolated brings just these refs: no tags, no refs/remotes and no
// FETCH_HEAD. A Git older than 2.29 always writes FETCH_HEAD, so there the
// fetch runs in the private view and only the refs come back.
func fetchIsolated(remote string, refspecs ...string) (outcome, error) {
	args := []string{"-q", "--no-prune", "--no-prune-tags", "--refmap=", "--no-tags"}
	help, _ := gitCmd("fetch", "-h").CombinedOutput()
	if bytes.Contains(help, []byte("write-fetch-head")) {
		args = append([]string{"fetch"}, append(append(args, "--no-write-fetch-head", "--", remote), refspecs...)...)
		cmd := gitCmd(args...)
		var errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = io.Discard, &errb
		err := cmd.Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return outcome{stderr: errb.Bytes(), code: exit.ExitCode()}, nil
		}
		return outcome{}, err
	}
	view, held, err := openView()
	if err != nil {
		return outcome{}, err
	}
	defer held.run()
	if diagnostic, err := view.fetch(append(append(args, "--", remote), refspecs...)...); err != nil {
		var stop stopMsg
		if errors.As(err, &stop) {
			return cmpDie(string(stop))
		}
		return outcome{stderr: diagnostic, code: 1}, nil
	}
	var script strings.Builder
	for _, spec := range refspecs {
		_, ref, _ := strings.Cut(spec, ":")
		oid := view.commit(ref)
		if oid == "" {
			return outcome{code: 1}, nil
		}
		fmt.Fprintf(&script, "create %s %s\n", ref, oid)
	}
	return outcome{}, gitStdin(script.String(), "update-ref", "--stdin")
}

func compareFetchCleanup(pending string, base, target, ready bool) {
	del := func(ref string) {
		cmd := gitCmd("update-ref", "-d", ref)
		cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
		_ = cmd.Run()
	}
	if base {
		del(pending + "-base")
	}
	if target {
		del(pending + "-target")
	}
	if !ready {
		del(pending)
	}
	if base || target {
		del(pending + "-lease")
	}
}
