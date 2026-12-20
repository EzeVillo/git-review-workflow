package main

// range.go: the commits that a review covers, and the ranges that were already
// resolved and recorded.

import (
	"os"
	"strings"
)

// savedRange is a range that Git already resolved: the manifest of a
// start --prepare, or the one kept with a walkthrough draft. refs travel to
// an isolated checkout.
type savedRange struct {
	pack                             string // the commit that records it
	tip, base, from, previous, label string
	selector                         string // the base as the developer wrote it
	refs                             []string
}

type rangeMode int

const (
	exactRange         rangeMode = iota // --prepared: the selectors must be the same
	draftRange                          // --from-draft: the base is the one the draft was written against
	draftExplicitRange                  // --from-draft with a base given now
)

func readSavedRange(ref string, ident func(base string) string, format, base string, mode rangeMode) (savedRange, error) {
	var none savedRange
	pack, code, err := gitOut("show-ref", "--hash", "--verify", ref)
	if err != nil || code != 0 || pack == "" {
		return none, stopMsg("prepared review is unavailable")
	}
	body, code, err := gitOut("--no-replace-objects", "log", "-1", "--encoding=none", "--format=%B", pack, "--")
	if err != nil || code != 0 {
		return none, stopMsg("prepared review is unavailable")
	}
	first, _, _ := strings.Cut(body, "\n")
	f := readVars(first, 8)
	received, label, tip, baseOID, previous, cutoff, draftID, ancestry := f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7]
	const marker = "\n\nbase="
	if i := strings.Index(body, marker); mode == draftRange && i >= 0 && strings.HasSuffix(body, ".") {
		base = strings.TrimSuffix(body[i+len(marker):], ".")
	}
	expected := ident(base)
	if received != expected && (mode == exactRange || draftID != expected) {
		return none, errOtherRange
	}
	if strings.HasPrefix(ref, "refs/worktree/review-start/pending/") {
		current, err := ancestryID(format)
		if err != nil {
			return none, err
		}
		if ancestry != current {
			return none, stopMsg("review ancestry has changed; prepare the review again")
		}
	}
	if label != "local" && label != "remote" {
		return none, stopMsg("invalid prepared review base")
	}
	baseOID, previous, cutoff = undash(baseOID), undash(previous), undash(cutoff)
	for _, c := range []string{tip, orElse(baseOID, tip), orElse(cutoff, tip)} {
		if !hexDigits(c) || len(c) != len(pack) {
			return none, stopMsg("invalid prepared review commit")
		}
	}
	listed, code, err := git("for-each-ref", "--format=%(objectname) %(refname)",
		"refs/worktree/review-start/pending/",
		"refs/worktree/review-start/draft/",
		"refs/worktree/review-start/draft-key/")
	if err != nil || code != 0 {
		return none, stopMsg("could not read the prepared ranges")
	}
	return savedRange{pack: pack, tip: tip, base: baseOID, from: cutoff, previous: previous, label: label, selector: base,
		refs: nonEmptyLines(string(listed))}, nil
}

func pendingStartRef(token string) (string, error) {
	if !hexObject(token, 40) && !hexObject(token, 64) {
		return "", stopMsg("invalid prepared review token")
	}
	return "refs/worktree/review-start/pending/" + token, nil
}

// errOtherRange: the recorded range belongs to another selection.
const errOtherRange = stopMsg("prepared review does not match the selected branch and range")

// findDraftRef is the range kept with a walkthrough draft, or "".
func findDraftRef(format, branch string) (string, error) {
	key, legacy := draftRefNames(format, branch)
	for _, ref := range []string{key, legacy} {
		if exists, err := refExists(ref); err != nil || exists {
			return ref, err
		}
	}
	return "", nil
}

// rangeIdentity tells the selections that a recorded range answers for.
func rangeIdentity(format, remote, branch, base, from, mode string) string {
	return blobID(format, []byte(remote+"\n"+branch+"\n"+base+"\n"+from+"\n"+mode+"\n"))
}

// pinRange records a range in a commit whose parents keep its ends.
func pinRange(identity string, r savedRange, extra ...string) (string, error) {
	failed := stopMsg("could not record the review range")
	fields := append([]string{identity, r.label, r.tip, dash(r.base), dash(r.previous), dash(r.from)}, extra...)
	tree, err := gitIn("", "mktree")
	if err != nil {
		return "", failed
	}
	args := []string{"-c", "user.name=Git Review", "-c", "user.email=git-review@localhost", "-c", "commit.gpgSign=false", "commit-tree", tree}
	seen := map[string]bool{"": true}
	for _, parent := range []string{r.tip, r.base, r.previous, r.from} {
		if seen[parent] {
			continue
		}
		seen[parent] = true
		// The last review point of a full review can be gone.
		if parent == r.previous {
			if ok, err := commitExists(parent); err != nil || !ok {
				continue
			}
		}
		args = append(args, "-p", parent)
	}
	args = append(args, "-m", strings.Join(fields, " ")+"\n\nbase="+r.selector+".")
	pack, err := gitW([]string{"GIT_AUTHOR_DATE=", "GIT_COMMITTER_DATE="}, args...)
	if err != nil {
		return "", failed
	}
	return pack, nil
}

// foldBound leaves out of the range the base content that was merged into the
// PR: the lower bound is then a tree. mb is the merge-base of the PR, if any.
func foldBound(start, mb, tip string) (lower, note string, err error) {
	if mb == "" || mb == tip || mb == start {
		return start, "", nil
	}
	if isAncestor(mb, start) {
		return start, "", nil
	}
	tree, code, err := gitOut("merge-tree", "--write-tree", start, mb)
	if err != nil || code != 0 || !hexOID(tree) {
		// A conflict, or a Git before 2.38.
		return start, "note: could not exclude merged base content from the review diff\n", nil
	}
	return tree, "", nil
}

// branchRange is what the walkthrough verbs and the offers of config ask.
type branchRange struct {
	tip, base string // commits; base can be empty
	cutoff    string // the range starts here instead of at the base
	delta     bool
	previous  string // the last review point, for delta

	name, baseName string // as the developer wrote them
	rewritten      string // what to do when previous is not in the branch

	lower string // where the range starts: a commit, or a tree without the base
	full  string // where the PR starts
}

// resolve finds where the range starts. why says that there is none.
func (r *branchRange) resolve() (why string, err error) {
	mb := ""
	if r.base != "" {
		out, code, err := gitOut("merge-base", r.base, r.tip)
		if err != nil {
			return "", stopMsg("could not compute merge-base with " + r.baseName)
		}
		if code == 0 {
			mb = out
		}
	}
	start := mb
	switch {
	case r.delta:
		switch previous, err := commitOID(r.previous); {
		case err != nil:
			return "", err
		case r.previous == "":
			return "no previous review of " + r.name + " recorded for this origin; run a full review first", nil
		case r.previous == r.tip:
			return "no new commits since your last review of " + r.name, nil
		case previous == "" || !isAncestor(previous, r.tip):
			return r.name + " was force-pushed since your last review; " + r.rewritten, nil
		default:
			start = previous
		}
	case r.cutoff != "":
		start = r.cutoff
	case r.base == "":
		return "base " + r.baseName + " not found", nil
	case mb == "":
		return "could not compute merge-base with " + r.baseName, nil
	case mb == r.tip:
		return "no changes vs " + r.baseName + "; nothing to walk through", nil
	}
	lower, note, err := foldBound(start, mb, r.tip)
	if err != nil {
		return "", err
	}
	_, _ = os.Stderr.WriteString(note)
	// A branch that is already in its base has no other start than this one.
	if r.lower, r.full = lower, mb; mb == "" || mb == r.tip {
		r.full = lower
	}
	return "", nil
}

func isAncestor(old, tip string) bool {
	_, code, err := git("merge-base", "--is-ancestor", old, tip)
	return err == nil && code == 0
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func undash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

func hexDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// readVars splits a line in n fields. The last one takes the rest of it.
func readVars(line string, n int) []string {
	out := make([]string, n)
	isBlank := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }
	i := 0
	for k := 0; k < n; k++ {
		for i < len(line) && isBlank(line[i]) {
			i++
		}
		if k == n-1 {
			out[k] = strings.TrimRight(line[i:], " \t\n")
			break
		}
		j := i
		for j < len(line) && !isBlank(line[j]) {
			j++
		}
		out[k] = line[i:j]
		i = j
	}
	return out
}
