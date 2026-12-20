package main

// viewconfig.go: the configuration that the fetch view carries (view.go).
//
// Git is asked once for the effective configuration with its scopes. When it
// uses includes, their conditions are already resolved at the real gitdir, and
// the values go back to files of the same scope.

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type configRecord struct {
	scope, name, value string
	hasValue           bool
}

// viewConfig is the configuration of the repository, read once. flatten tells if
// the view has to resolve its includes.
type viewConfig struct {
	records []configRecord
	scoped  bool // this Git knows --show-scope (2.26)
	flatten bool // some scope uses include or includeIf
}

// readViewConfig lists the effective configuration. lead selects another
// repository, with its own environment.
func readViewConfig(lead, env []string) (*viewConfig, error) {
	run := func(args ...string) ([]byte, int, error) {
		cmd := gitCmd(append(append([]string{}, lead...), args...)...)
		if env != nil {
			cmd.Env = env
		}
		out, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				return out, exit.ExitCode(), nil
			}
			return nil, -1, err
		}
		return out, 0, nil
	}
	failed := stopMsg("could not read the Git configuration")
	vc := &viewConfig{scoped: true}
	out, code, err := run("config", "--includes", "--show-scope", "--null", "--list")
	if err != nil {
		return nil, failed
	}
	if code != 0 {
		vc.scoped = false
		if out, code, err = run("config", "--includes", "--null", "--list"); err != nil || code != 0 {
			return nil, failed
		}
	}
	fields := bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0})
	step := 1
	if vc.scoped {
		step = 2
	}
	for i := 0; i+step <= len(fields); i += step {
		rec := configRecord{}
		entry := fields[i+step-1]
		if vc.scoped {
			rec.scope = string(fields[i])
		}
		if nl := bytes.IndexByte(entry, '\n'); nl >= 0 {
			rec.name, rec.value, rec.hasValue = string(entry[:nl]), string(entry[nl+1:]), true
		} else {
			rec.name = string(entry)
		}
		vc.records = append(vc.records, rec)
		if rec.isInclude() {
			vc.flatten = true
		}
	}
	return vc, nil
}

func (r configRecord) isInclude() bool {
	sec, _, _ := strings.Cut(r.name, ".")
	return sec == "include" || sec == "includeif"
}

// configQuote writes a value for a configuration file, byte by byte.
func configQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\n':
			b.WriteString("\\n")
		case '\t':
			b.WriteString("\\t")
		case '\b':
			b.WriteString("\\b")
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// globEscape: Git reads the condition gitdir: as a glob, even for an exact
// path.
func globEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '[', ']', '?', '*', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// configEntry splits the key at its first and last dots; the middle is the
// subsection.
func configEntry(b *strings.Builder, r configRecord) {
	end := strings.IndexByte(r.name, '.')
	section := r.name[:max(end, 0)]
	key := r.name[strings.LastIndexByte(r.name, '.')+1:]
	sub := ""
	if end >= 0 && end+1 <= len(r.name)-len(key)-1 {
		sub = r.name[end+1 : len(r.name)-len(key)-1]
	}
	b.WriteString("[" + section)
	if sub != "" {
		b.WriteString(" " + configQuote(sub))
	}
	b.WriteString("]\n\t" + key)
	if r.hasValue {
		b.WriteString(" = " + configQuote(r.value))
	}
	b.WriteByte('\n')
}

// flat is the configuration file of each scope: local, worktree, global
// (with system) and command. The includes are already expanded. The worktree
// of the view is given on the command line.
func (vc *viewConfig) flat() map[string]string {
	files := map[string]*strings.Builder{}
	for _, r := range vc.records {
		if r.isInclude() || r.name == "core.worktree" && r.scope != "command" {
			continue
		}
		scope := r.scope
		if scope == "system" {
			scope = "global"
		}
		if files[scope] == nil {
			files[scope] = &strings.Builder{}
		}
		configEntry(files[scope], r)
	}
	out := map[string]string{}
	for scope, b := range files {
		out[scope] = b.String()
	}
	return out
}

// aroundGlobals is for a Git that cannot be given another global file. That Git
// reads the developer's own files at the view, where a gitdir: condition does
// not hold, and then the options of the command line. The values that it misses
// go between the two, as the local configuration, or after them. It is not ok
// when that cannot give a key the same values in the same order.
func (vc *viewConfig) aroundGlobals(viewGitdir string) (local, command string, ok bool) {
	lead := []string{"--git-dir=" + viewGitdir}
	ambient, err := readViewConfig(lead, withoutEnv("GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT"))
	if err != nil {
		return "", "", false
	}
	inherited, err := readViewConfig(lead, nil)
	if err != nil {
		return "", "", false
	}
	globals, all := ambient.byKey(), inherited.byKey()
	real := vc.byKey()
	for key := range all {
		if _, there := real[key]; !there {
			return "", "", false
		}
	}
	var before, after strings.Builder
	done := map[string]bool{"core.worktree": true}
	for _, r := range vc.records {
		if r.isInclude() || done[r.name] {
			continue
		}
		done[r.name] = true
		want, options := real[r.name], all[r.name][len(globals[r.name]):]
		rest, exact := cutValues(want, globals[r.name])
		switch {
		case identityKey(r.name):
			// A fetch does not read it, and it is what usually changes by
			// directory.
			rest, options = want, nil
		case !exact && len(options) == 0 && strings.HasPrefix(r.name, "remote.") && strings.HasSuffix(r.name, ".fetch"):
			// Git applies every refspec, in any order.
			for _, v := range globals[r.name] {
				i := slices.Index(want, v)
				if i < 0 {
					return "", "", false
				}
				want = slices.Delete(slices.Clone(want), i, i+1)
			}
			rest = want
		case !exact:
			return "", "", false
		}
		at := len(rest)
		for at >= 0 {
			if _, here := cutValues(rest[at:], options); here {
				break
			}
			at--
		}
		if at < 0 {
			return "", "", false
		}
		for i, v := range rest {
			switch {
			case i < at:
				configEntry(&before, v)
			case i >= at+len(options):
				configEntry(&after, v)
			}
		}
	}
	return before.String(), after.String(), true
}

// byKey groups the values of each key, without their scope.
func (vc *viewConfig) byKey() map[string][]configRecord {
	keys := map[string][]configRecord{}
	for _, r := range vc.records {
		if !r.isInclude() && r.name != "core.worktree" {
			r.scope = ""
			keys[r.name] = append(keys[r.name], r)
		}
	}
	return keys
}

func cutValues(values, prefix []configRecord) ([]configRecord, bool) {
	if len(values) < len(prefix) || !slices.Equal(values[:len(prefix)], prefix) {
		return values, false
	}
	return values[len(prefix):], true
}

func identityKey(name string) bool {
	switch sec, _, _ := strings.Cut(name, "."); sec {
	case "user", "author", "committer", "commit", "gpg", "tag", "alias":
		return true
	}
	return false
}

// viewInclude: Git takes the gitdir: condition as a glob, even for an exact path.
func viewInclude(gitdir, path string) string {
	return "[includeIf " + configQuote("gitdir:"+globEscape(gitdir)) + "]\n\tpath = " + configQuote(path) + "\n"
}

// supportsGlobalFile: GIT_CONFIG_GLOBAL exists since Git 2.32.
func supportsGlobalFile(tmp string) bool {
	probe := filepath.Join(tmp, "config.probe")
	if err := os.WriteFile(probe, []byte("[reviewview]\n\tprobe = temporary\n"), 0o666); err != nil {
		return false
	}
	defer os.Remove(probe)
	cmd := gitCmd("config", "--global", "--get", "reviewview.probe")
	cmd.Env = append(withoutEnv("GIT_CONFIG_GLOBAL"), "GIT_CONFIG_GLOBAL="+filepath.ToSlash(probe))
	out, _ := cmd.Output()
	return strings.TrimRight(string(out), "\n") == "temporary"
}
