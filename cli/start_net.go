package main

// start_net.go: where a review starts from on the remote. The branch comes
// from the remote's own refspecs, and the base and --from are resolved as Git
// would see them right after that fetch (view.go). Nothing of the repository
// changes: no refs/remotes, no tags, no FETCH_HEAD.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// remoteRange is what the fetch resolved. baseRemote: the base is the
// remote's copy and not a local selector.
type remoteRange struct {
	tip, base, from string
	baseRemote      bool
}

// fetchRange resolves a review range against the remote. With local, the
// branch is the developer's own and only the base and from are looked up. An
// unknown base is left empty: it is refused later, after an existing review.
func fetchRange(remote, src, base, from string, local bool) (remoteRange, error) {
	var r remoteRange
	advertised, diagnostic, err := lsRemoteMap(remote)
	if err != nil {
		return r, startStop{pre: diagnostic, msg: "could not update from " + remote}
	}
	specs, failed, err := fetchSpecs(remote)
	if err != nil || failed {
		return r, stopMsg("could not read the fetch refspecs of " + remote)
	}
	// Include the selected branch in the same fetch. This covers a
	// single-branch clone and refuses a branch removed since ls-remote.
	const tracking = "refs/worktree/review-start/fetched"
	var extra []string
	if !local {
		ref, status := fetchSource(specs, advertised, "refs/remotes/"+remote+"/"+src, "refs/heads/"+src)
		switch status {
		case 0:
			extra = append(extra, ref+":"+tracking)
		case 4:
			return r, stopMsg("ambiguous fetch refspecs for " + remote + "/" + src)
		default:
			return r, startStop{msg: remote + "/" + src + " not found"}
		}
	}
	baseTracking := "refs/remotes/" + remote + "/" + base
	if base != "" {
		if _, code, err := git("check-ref-format", baseTracking); err == nil && code == 0 {
			if _, status := fetchSource(specs, advertised, baseTracking, ""); status == 5 {
				if ref, status := fetchSource(specs, advertised, baseTracking, "refs/heads/"+base); status == 0 {
					extra = append(extra, ref+":"+baseTracking)
				}
			}
		}
	}
	view, held, err := openView()
	if err != nil {
		return r, err
	}
	defer held.run()
	for _, spec := range extra {
		if err := view.track(remote, spec); err != nil {
			return r, err
		}
	}
	if diagnostic, err := view.fetch("--quiet", "--", remote); err != nil {
		var stop stopMsg
		if errors.As(err, &stop) {
			return r, stop
		}
		return r, startStop{pre: diagnostic, msg: "could not update from " + remote}
	}
	if !local {
		if r.tip = view.commit(tracking); r.tip == "" {
			return r, startStop{msg: remote + "/" + src + " not found"}
		}
	}
	if base != "" {
		if r.base = view.commit(baseTracking); r.base != "" {
			r.baseRemote = true
		} else {
			r.base = view.commit(base)
		}
	}
	if from != "" {
		if r.from = view.commit(from); r.from == "" {
			return r, startStop{msg: "unknown commit: " + from}
		}
	}
	return r, nil
}

// lsRemoteMap lists what the remote advertises. On failure the diagnostic is
// git's own.
func lsRemoteMap(remote string) (map[string]string, []byte, error) {
	cmd := gitCmd("ls-remote", "--", remote)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, stderr.Bytes(), stopMsg("could not list refs on " + remote)
	}
	m := map[string]string{}
	for _, line := range nonEmptyLines(stdout.String()) {
		if oid, ref, ok := strings.Cut(line, "\t"); ok {
			m[ref] = oid
		}
	}
	return m, stderr.Bytes(), nil
}

func differsNote(remote, src, tip string, advice bool) (string, error) {
	local, code, err := gitOut("rev-parse", "--verify", "--quiet", "refs/heads/"+src)
	if err != nil {
		return "", stopMsg("could not read the local branch")
	}
	if code != 0 || local == "" || local == tip {
		return "", nil
	}
	shortTip, _, err := gitOut("rev-parse", "--short", tip)
	if err != nil || shortTip == "" {
		return "", stopMsg("could not abbreviate the remote tip")
	}
	shortLocal, _, err := gitOut("rev-parse", "--short", local)
	if err != nil || shortLocal == "" {
		return "", stopMsg("could not abbreviate the local tip")
	}
	suffix := ""
	if advice {
		suffix = "; use --local to review what you have checked out"
	}
	return fmtNote(remote, src, shortTip, shortLocal, suffix), nil
}

func fmtNote(remote, src, shortTip, shortLocal, suffix string) string {
	return "note: reviewing " + remote + "/" + src + " (" + shortTip + "), which differs from your local " + src + " (" + shortLocal + ")" + suffix + "\n"
}

func showBase(remote, base string) string {
	switch {
	case strings.HasPrefix(base, "refs/remotes/"+remote+"/") || strings.HasPrefix(base, "remotes/"+remote+"/"):
		if i := strings.Index(base, "remotes/"); i >= 0 {
			return base[i+len("remotes/"):]
		}
	case base == remote || strings.HasPrefix(base, remote+"/") || strings.Contains(base, "@{u}") || strings.Contains(base, "@{upstream}") || strings.Contains(base, "@{push}"):
		return base
	}
	return remote + "/" + base
}

func gitSilent(env []string, args ...string) error {
	cmd := gitCmd(args...)
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	return cmd.Run()
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func removeTree(path string) {
	if os.RemoveAll(path) == nil {
		return
	}
	_ = filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(path)
}
