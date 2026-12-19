package main

// session.go: opening the review that HEAD is on, and the refusals that the
// commands share.

import (
	"os"
	"path/filepath"
	"strings"
)

// reviewConfigRE matches the configuration of the reviews and what decides how
// files are compared.
const reviewConfigRE = `^branch\..*\.review|^core\.ignorecase$`

// openCheckoutState reads the checkout a command runs in, its branch and the
// Git configuration that matches re. HEAD can be anywhere.
func openCheckoutState(re string) (*saveCtx, error) {
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format", "--show-toplevel", "--show-prefix",
		"--git-path", "index", "--git-path", "info/grafts", "--git-common-dir", "HEAD", "--symbolic-full-name", "HEAD")
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if err != nil || code != 0 || len(lines) != 9 {
		return nil, noCheckout()
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, stopMsg("could not read the current directory")
	}
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(cwd, p)
	}
	s := &saveCtx{r: &review{gitdir: lines[0], format: parseFormat(lines[1]), head: lines[7]},
		top: lines[2], prefix: lines[3], index: abs(lines[4]), grafts: abs(lines[5]), common: abs(lines[6])}
	s.r.cur, _ = strings.CutPrefix(lines[8], "refs/heads/")
	if s.r.cur == lines[8] {
		s.r.cur = ""
	}
	if s.r.cfg, s.extra, err = loadConfigWith(re); err != nil {
		return nil, err
	}
	s.icase, s.configRE = gitBool(s.extra, "core.ignorecase"), re
	return s, s.r.resolveStore()
}

// openActive is openCheckoutState for a command that needs to be on a review.
// expect is the token of --expect-state.
func openActive(re, expect string) (*saveCtx, error) {
	s, err := openCheckoutState(re)
	if err == errNoCommit || err == nil && !strings.HasPrefix(s.r.cur, "review/") {
		if expect != "" {
			return nil, stateChanged()
		}
		return nil, noReview()
	}
	if err != nil {
		return nil, err
	}
	return s, s.expect(expect)
}

func (s *saveCtx) expect(token string) error {
	if token == "" {
		return nil
	}
	now, err := s.r.guardToken()
	if err == nil && now != token {
		err = stateChanged()
	}
	return err
}

// enterRoot moves to the top of the checkout: from there every path of Git is
// relative to it.
func (s *saveCtx) enterRoot() error {
	if s.prefix == "" {
		return nil
	}
	if err := os.Chdir(s.top); err != nil {
		return stopMsg("could not enter " + s.top)
	}
	return nil
}

var errNoCommit error = stopMsg("the current branch has no commits yet")

// noCheckout explains why the checkout could not be read.
func noCheckout() error {
	out, code, err := gitOut("rev-parse", "--is-inside-work-tree")
	switch {
	case err != nil || code != 0:
		return stopMsg("not a git repository")
	case out != "true":
		return stopMsg("this command needs a working tree")
	}
	return errNoCommit
}

// noReview explains why there is no review to work on.
func noReview() error {
	if err := noCheckout(); err != errNoCommit {
		return err
	}
	cur, _, err := gitOut("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || strings.HasPrefix(cur, "review/") {
		return stopMsg("could not read the current checkout")
	}
	if cur == "" {
		cur = "detached"
	}
	return addErr(2, "not on a review/* branch (HEAD is %s)", cur)
}

// missingMetadata: the configuration of a review lost a key, usually by hand.
func missingMetadata(branch, source string) error {
	switch {
	case strings.HasPrefix(branch, "review-saved/"):
		return addErr(1, "missing review metadata for %s; was it created with git review start? Discard it with 'git review forget --saved %s'.",
			branch, strings.TrimPrefix(branch, "review-saved/"))
	case source == "": // git review abort would not know what to clean either
		return addErr(1, "missing review metadata; was %s created with git review start? Switch away, then delete it with 'git branch -D %s'.",
			branch, branch)
	}
	return addErr(1, "missing review metadata; was %s created with git review start? Discard the review with 'git review abort'.", branch)
}

func corruptMetadata(branch, detail string) error {
	discard := "git review abort"
	if name, ok := strings.CutPrefix(branch, "review-saved/"); ok {
		discard = "git review forget --saved " + name
	}
	return addErr(1, "corrupt review metadata: %s. Discard the review with '%s'.", detail, discard)
}

// readMode is how a review is read. A review without the key is a whole one.
func readMode(cfg *config, branch string) (string, error) {
	mode := cfg.get("branch." + branch + ".reviewmode")
	switch mode {
	case "":
		return "whole", nil
	case "whole", "walk", "step":
		return mode, nil
	}
	return "", corruptMetadata(branch, "reviewmode is '"+mode+"'")
}

// returnBranch is where save and abort go back to: the starting branch, or the
// base when it no longer exists.
func (s *saveCtx) returnBranch(hint string) error {
	for _, name := range []string{s.r.key("reviewreturn"), s.r.key("reviewbase")} {
		if name != "" && s.refs["refs/heads/"+name] {
			s.target = name
			return nil
		}
	}
	return addErr(1, "could not determine a branch to return to; switch away manually%s", hint)
}

// returnPatterns are the branches returnBranch asks for. The base of a review
// can be any revision, and a pattern with wildcards would list other branches.
func (s *saveCtx) returnPatterns() []string {
	var out []string
	for _, name := range []string{s.r.key("reviewreturn"), s.r.key("reviewbase")} {
		if name != "" && !strings.ContainsAny(name, "*?[\\") {
			out = append(out, "refs/heads/"+name)
		}
	}
	return out
}

// ── Custody of comments ─────────────────────────────────────────────────────

// custody is the comments session that a branch owns. Empty for a review
// without comments.
type custody struct{ session, context, owner, dir string }

var (
	errCustody        = addErr(1, "comments session ownership does not match")
	errSessionChanged = stopMsg("comments session changed")
	errOtherOwner     = addErr(1, "another comments session owns the destination")
)

// readCustody checks that the session in the configuration of a branch is
// really its own: the files say who they belong to.
func (s *saveCtx) readCustody(cfg *config, branch string) (custody, error) {
	store := s.r.storeDir()
	s.cmRoot = store + "/review-comments"
	key := func(name string) string { return cfg.get("branch." + branch + ".reviewcomments" + name) }
	c := custody{session: key("session"), context: key("context"), owner: key("owner")}
	if c == (custody{}) {
		return c, s.orphanClaim(branch, store)
	}
	if c.owner != "" && c.owner != store {
		return custody{}, addErr(1, "comments session belongs to another gitdir")
	}
	if c.session == "" || c.owner == "" {
		return custody{}, addErr(1, "comments session ownership metadata is incomplete")
	}
	if !validToken(c.session) || c.context != "" && !validToken(c.context) {
		return custody{}, addErr(1, "invalid comments context token")
	}
	if c.context != "" {
		owner, err := s.manifestField(s.cmRoot+"/contexts/"+c.context+"/manifest", "owner_gitdir")
		if err != nil {
			return custody{}, err
		}
		if owner != store {
			return custody{}, addErr(1, "comments context belongs to another gitdir")
		}
	}
	c.dir = s.cmRoot + "/sessions/" + c.session
	fields, err := s.manifestFields(c.dir + "/manifest")
	if err != nil {
		return custody{}, err
	}
	if fields["session"] != c.session || fields["context"] != c.context ||
		fields["owner_gitdir"] != store || fields["custodian"] != branch {
		return custody{}, errCustody
	}
	for _, name := range []string{"/local.md", "/shared.md"} {
		if err := s.safeCommentsPath(c.dir + name); err != nil {
			return custody{}, err
		}
	}
	return c, nil
}

// takeCustody binds the operation to the session of branch, which lock will
// then hold.
func (s *saveCtx) takeCustody(branch string) error {
	c, err := s.readCustody(s.r.cfg, branch)
	if err != nil {
		return err
	}
	s.commentBranch = branch
	s.session, s.context, s.owner, s.ccDir = c.session, c.context, c.owner, c.dir
	if c.session == "" {
		return nil
	}
	s.manifest = c.dir + "/manifest"
	return s.safeCommentsPath(s.cmRoot + "/locks/" + s.lockName() + ".lock/owner")
}

// recheckCustody runs with the lock held: what was read before it can be stale.
func (s *saveCtx) recheckCustody() error {
	cfg, extra, err := loadConfigWith(s.configRE)
	if err != nil {
		return stopMsg("could not read review metadata")
	}
	c, err := s.readCustody(cfg, s.commentBranch)
	if err != nil {
		return err
	}
	if c.session != s.session || c.context != s.context || c.owner != s.owner {
		return errSessionChanged
	}
	if s.commentTarget != "" {
		claimed, err := s.claimed(cfg)
		if err != nil {
			return err
		}
		if claimed != s.targetClaimed {
			return errSessionChanged
		}
	}
	if strings.Join(cfg.records, "\n") != strings.Join(s.r.cfg.records, "\n") || !sameExtra(extra, s.extra) {
		return stateChanged()
	}
	return nil
}

// alteredHistory explains why the commits seen here are not the ones that an
// independent repository would see. Empty when they are the same.
func alteredHistory(replaced bool, grafts string) string {
	if replaced && usesReplacements() {
		return "workspaces require the original commit objects; effective replacement refs are active"
	}
	if st, err := os.Stat(nativePath(grafts)); err == nil && st.Size() > 0 {
		return "workspaces do not support grafted history"
	}
	if _, ok := os.LookupEnv("GIT_SHALLOW_FILE"); ok {
		return "workspaces require the repository shallow boundary; a custom shallow boundary is active"
	}
	return ""
}

// replaced: a list of refs has some replacement.
func replaced(refs map[string]bool) bool {
	for ref := range refs {
		if strings.HasPrefix(ref, replaceBase()) {
			return true
		}
	}
	return false
}
