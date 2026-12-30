package suite

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// Every test is compared whole with what testdata has of it: what each `git review`
// printed, byte by byte, and how the repositories ended. So a check in a test can
// say what matters there without leaving the rest unwatched.
//
// To accept a change on purpose: tests/run-docker.sh --update, and read the diff.

var update = flag.Bool("update", false, "rewrite testdata with what the tests did")

type transcript struct {
	r     *repo
	start time.Time
	text  strings.Builder
	// dirs are the places where a review ran, in order.
	dirs []string
	// ids numbers the hashes by order of appearance.
	ids map[string]int
	// off is why this test cannot be compared, and stateless why how it ended cannot.
	off, stateless string
	// killed is about the next command.
	killed bool
	// own is what depends on the system, with the text to put in its place.
	own map[string]string
}

var (
	moment = regexp.MustCompile(`\b\d{4}-\d\d-\d\d \d\d:\d\d:\d\d UTC\b`)
	suffix = regexp.MustCompile(`(\b(?:candidate|finish|source)\.)[0-9a-f]{6}\b`)
)

// progress is what git apply and git add say, and the hints of Git, which depend on
// its version. The CLI has no hints of its own.
var progress = regexp.MustCompile(`(?m)^(?:warning: .*\b(?:LF|CRLF) will be replaced .*|The file will have its original line endings .*|Falling back to .*\.\.\.|Performing three-way merge\.\.\.|Applied patch .*cleanly\.|hint: .*)\n`)

var place = regexp.MustCompile("<(?:tmp|bin)>[\\w./\\\\-]*")

// lockAdvice is how Git goes on about a lock, after a blank line: Git 2.52 with five
// lines, and Git 2.56 with one.
const lockAdvice = `\n\nAnother git process seems to be running in this repository, (?:or the lock file may be stale|e\.g\.\nan editor opened by 'git commit'\. Please make sure all processes\nare terminated then try again\. If it still fails, a git process\nmay have crashed in this repository earlier:\nremove the file manually to continue\.)$`

// refused is what Git says by itself, which depends on its version too. How many
// times it says that a file is locked does as well, and old ones repeat that they
// did not delete the branch.
var (
	refused = regexp.MustCompile(`(?m)^fatal: .*(?:` + lockAdvice + `)?`)
	locked  = regexp.MustCompile(`(?m)(?:^error: .*Unable to create '.*\.lock': File exists\.` + lockAdvice + `\n)+(?:^error: Error deleting branch '.*'\n)?`)
)

// ownErrors leaves what the CLI says in stderr, and that Git refused something.
func ownErrors(stderr string) string {
	stderr = refused.ReplaceAllString(progress.ReplaceAllString(stderr, ""), "fatal: (from Git)")
	stderr = strings.ReplaceAll(stderr, "warning: Update of config-file failed\n", "warning: update of config-file failed\n")
	return locked.ReplaceAllString(stderr, "error: (a lock, from Git)\n")
}

// stat is a file of git diff --stat. How wide the column of the names is depends on
// the version of Git when one of them has accents.
var stat = regexp.MustCompile(`(?m)^( \S.*?) +\| +(\d+(?: [+-]+)?|Bin.*)$`)

var padding = regexp.MustCompile(`(<(?:tmp|bin)>[^ \n]*) {2,}`)

var identifier = regexp.MustCompile(`\b[0-9a-f]{7,64}\b`)

// stable replaces what is different in each run: the directory of the test, the
// hashes, the version, and a time as long as it is one of this test. The same hash
// always has the same number.
func (tr *transcript) stable(text string) string {
	for _, dir := range [][2]string{{tr.r.tmp, "<tmp>"}, {filepath.ToSlash(binDir), "<bin>"}} {
		text = strings.ReplaceAll(text, dir[0], dir[1])
		if native := filepath.FromSlash(dir[0]); native != dir[0] {
			text = strings.ReplaceAll(text, native, dir[1])
		}
	}
	for pattern, replacement := range sorted(tr.own) {
		text = regexp.MustCompile(pattern).ReplaceAllString(text, replacement)
	}
	// How Git and Windows spell a path of theirs.
	text = strings.NewReplacer("file:///<tmp>", "file://<tmp>", " a/<tmp>", " a<tmp>", " b/<tmp>", " b<tmp>").Replace(text)
	text = place.ReplaceAllStringFunc(text, func(path string) string {
		return strings.TrimSuffix(strings.ReplaceAll(path, `\`, "/"), ".exe")
	})
	text = regexp.MustCompile(`\b`+regexp.QuoteMeta(version)+`\b`).ReplaceAllString(text, "<version>")
	text = moment.ReplaceAllStringFunc(text, func(at string) string {
		when, err := time.Parse("2006-01-02 15:04:05 UTC", at)
		if err != nil || when.Before(tr.start) || when.After(time.Now()) {
			return at
		}
		return "<now>"
	})
	text = suffix.ReplaceAllString(text, "${1}<random>")
	// Columns are as wide as the directories of this run.
	text = padding.ReplaceAllString(text, "$1  ")
	return identifier.ReplaceAllStringFunc(text, func(id string) string {
		n, known := tr.ids[id[:7]]
		if !known {
			n = len(tr.ids) + 1
			tr.ids[id[:7]] = n
		}
		switch {
		case len(id) == 40:
			return fmt.Sprintf("<%d>", n)
		case len(id) <= 16:
			// How many digits are enough is up to Git.
			return fmt.Sprintf("<%d short>", n)
		}
		return fmt.Sprintf("<%d with %d digits>", n, len(id))
	})
}

// block writes a text with a mark before each line, and shows what an editor hides.
func (tr *transcript) block(mark, text string) {
	if text == "" {
		return
	}
	text = tr.stable(text)
	body, ended := strings.CutSuffix(text, "\n")
	for line := range strings.SplitSeq(body, "\n") {
		quoted := fmt.Sprintf("%+q", line)
		if plain := quoted[1 : len(quoted)-1]; strings.TrimRight(plain, " ") != plain || strings.ContainsAny(line, "\r\x00\x1b") || !utf8.ValidString(line) {
			line = quoted
		}
		tr.text.WriteString(strings.TrimRight(mark+line, " ") + "\n")
	}
	if !ended {
		tr.text.WriteString(mark + "(no final line break)\n")
	}
}

func (tr *transcript) command(dir string, args []string, res *result) {
	if tr.off != "" {
		return
	}
	if !slices.Contains(tr.dirs, dir) {
		tr.dirs = append(tr.dirs, dir)
	}
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = arg
		if arg == "" || strings.ContainsAny(arg, " \t\r\n\"'\\") {
			quoted[i] = fmt.Sprintf("%q", arg)
		}
	}
	place := ""
	if where := tr.stable(dir); where != "<tmp>/work" {
		place = where + " "
	}
	fmt.Fprintf(&tr.text, "%s$ git review %s\n", place, tr.stable(strings.Join(quoted, " ")))
	tr.block("  ", stat.ReplaceAllString(res.stdout, "$1 | $2"))
	tr.block("! ", ownErrors(res.stderr))
	if tr.killed {
		// Each system gives its own exit code.
		tr.killed = false
		tr.text.WriteString("killed\n")
	} else if res.status != 0 {
		fmt.Fprintf(&tr.text, "exit %d\n", res.status)
	}
}

// state writes how the repositories of the test ended.
func (tr *transcript) state() {
	seen := map[string]bool{}
	for _, dir := range tr.dirs {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		at := tr.r.at(dir)
		top := at.tryGit("rev-parse", "--show-toplevel")
		if top.status != 0 || seen[top.out()] {
			continue
		}
		seen[top.out()] = true
		at = at.at(top.out())
		where := strings.Split(at.git("rev-parse", "--show-toplevel", "--absolute-git-dir", "--git-common-dir"), "\n")
		fmt.Fprintf(&tr.text, "--- %s\n", tr.stable(where[0]))
		tr.block("HEAD ", readIfAny(where[1]+"/HEAD"))
		tr.block("ref ", tr.refs(at))
		common := at.path(where[2])
		var settings []string
		for setting := range strings.Lines(at.tryGit("config", "--file", common+"/config", "--list").stdout) {
			// Git writes core.* by itself, according to the system.
			if !strings.HasPrefix(setting, "core.") {
				settings = append(settings, setting)
			}
		}
		// By key: what concurrent commands wrote has no order. The values of one keep it.
		slices.SortStableFunc(settings, func(a, b string) int {
			a, _, _ = strings.Cut(a, "=")
			b, _, _ = strings.Cut(b, "=")
			return strings.Compare(a, b)
		})
		tr.block("config ", strings.Join(settings, ""))
		tr.block("index ", at.tryGit("ls-files", "--stage").stdout)
		tr.files("file ", where[0], ".git")
		for _, private := range []string{"review-comments", "review-walkthrough", "review-saved-walkthrough"} {
			tr.files("private "+private+"/", where[1]+"/"+private, "")
		}
	}
}

// refs lists every reference. A commit that the CLI dates by the clock has the same
// hash as an equal one only if both are of the same second, so it goes by its content.
func (tr *transcript) refs(at *repo) string {
	var b strings.Builder
	for line := range strings.Lines(at.tryGit("for-each-ref", "--format=%(refname) %(objectname) %(committerdate:unix) %(tree) %(parent)").stdout) {
		field := strings.Split(strings.TrimSuffix(line, "\n"), " ")
		if strings.HasPrefix(field[0], "refs/remotes/") && strings.HasSuffix(field[0], "/HEAD") {
			// A fetch creates it, but only in the newer versions of Git.
			continue
		}
		if when, err := strconv.ParseInt(field[2], 10, 64); err == nil && when >= tr.start.Unix() {
			b.WriteString(strings.TrimRight(field[0]+" new commit, tree "+strings.Join(field[3:], " "), " ") + "\n")
		} else {
			b.WriteString(field[0] + " " + field[1] + "\n")
		}
	}
	return b.String()
}

// files lists a directory with what each file has: a digest, or the text of a
// private one that is short.
func (tr *transcript) files(mark, dir, skip string) { tr.list(mark, dir, "", skip) }

func (tr *transcript) list(mark, dir, under, skip string) {
	entries, _ := os.ReadDir(dir)
	// The order of random names says nothing. They go last, the ones that already have
	// a number by it and the others by what they contain or by their age. Each one that
	// is shown may give a number to what the next ones have.
	random := func(entry fs.DirEntry) bool { return identifier.FindString(entry.Name()) == entry.Name() }
	order := func(entry fs.DirEntry) string {
		age := ""
		if info, err := entry.Info(); err == nil {
			age = info.ModTime().UTC().Format("20060102150405.000000000")
		}
		if named := suffix.ReplaceAllString(entry.Name(), "$1"); !random(entry) {
			return named + age
		}
		return "~" + tr.known(contents(filepath.Join(dir, entry.Name()), entry.Name())) + age
	}
	for len(entries) > 0 {
		next := 0
		for i := range entries {
			if order(entries[i]) < order(entries[next]) {
				next = i
			}
		}
		entry := entries[next]
		entries = slices.Delete(entries, next, next+1)
		path, name := filepath.Join(dir, entry.Name()), under+entry.Name()
		switch {
		case entry.Name() == skip:
		case entry.IsDir():
			tr.list(mark, path, name+"/", skip)
		default:
			body := "link to " + readLink(path)
			if entry.Type().IsRegular() {
				body = readIfAny(path)
			}
			if body = tr.stable(body); len(body) <= 600 && mark != "file " {
				tr.block(mark, name+"\n")
				tr.block("    ", body)
				continue
			}
			digest := sha256.Sum256([]byte(body))
			// Not hexadecimal: it is not an identifier to number.
			tr.block(mark, fmt.Sprintf("%s %s\n", name, letters(digest[:6])))
		}
	}
}

// contents is the text of everything in a path, names included.
func contents(path, name string) string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return name + "\n" + readIfAny(path)
	}
	parts := make([]string, len(entries))
	for i, entry := range entries {
		parts[i] = contents(filepath.Join(path, entry.Name()), entry.Name())
	}
	return name + "\n" + strings.Join(parts, "")
}

// known is stable for a text that is not going to be shown: it numbers nothing.
func (tr *transcript) known(text string) string {
	return identifier.ReplaceAllStringFunc(text, func(id string) string {
		if n, known := tr.ids[id[:7]]; known {
			return fmt.Sprintf("<%06d>", n)
		}
		return "<unknown>"
	})
}

func readLink(path string) string { target, _ := os.Readlink(path); return filepath.ToSlash(target) }

func letters(digest []byte) string {
	var b strings.Builder
	for _, c := range digest {
		b.WriteByte('g' + c>>4)
		b.WriteByte('g' + c&15)
	}
	return b.String()
}

// ---- testdata: one file per Test function, one section per subtest ----

type sections struct {
	want, got map[string]string
	// from is the full name of the test that produced each section.
	from    map[string]string
	skipped map[string]bool
}

var (
	recorded   = map[string]*sections{}
	recordLock sync.Mutex
)

func recordFile(test string) string { return "testdata/" + test + ".txt" }

// recordOf reads the file of a Test function once.
func recordOf(test string) *sections {
	recordLock.Lock()
	defer recordLock.Unlock()
	if recorded[test] == nil {
		s := &sections{want: map[string]string{}, got: map[string]string{}, from: map[string]string{}, skipped: map[string]bool{}}
		body, _ := os.ReadFile(recordFile(test))
		for section := range strings.SplitSeq(strings.TrimPrefix(string(body), "=== "), "\n=== ") {
			if name, text, found := strings.Cut(section, "\n"); found {
				s.want[name] = strings.TrimSuffix(text, "\n") + "\n"
			}
		}
		recorded[test] = s
	}
	return recorded[test]
}

// follow makes the test end with the comparison. It has to be the last cleanup to
// be registered that needs the directory of the test.
func follow(t *testing.T, r *repo, name string) {
	r.log = &transcript{r: r, start: time.Now().UTC().Truncate(time.Second), ids: map[string]int{}}
	test, _, _ := strings.Cut(t.Name(), "/")
	record := recordOf(test)
	t.Cleanup(func() {
		if t.Skipped() || r.log.off != "" {
			leaveOut(t, name)
			return
		}
		if t.Failed() {
			return
		}
		if r.log.stateless == "" {
			r.log.state()
		}
		got := r.log.text.String()
		recordLock.Lock()
		// go test numbers a repeated name, but not the second time of -count.
		first, repeated := record.from[name]
		repeated = repeated && first != t.Name()
		record.got[name], record.from[name] = got, t.Name()
		want, known := record.want[name]
		recordLock.Unlock()
		switch {
		case repeated:
			t.Errorf("two subtests have this name")
		case *update:
		case !known:
			t.Errorf("%s has nothing about this test; run tests/run-docker.sh --update and read what it adds:\n%s", recordFile(test), got)
		case strings.TrimSpace(got) != strings.TrimSpace(want):
			t.Errorf("not what %s says:\n%s", recordFile(test), firstDifference(want, got))
		}
	})
}

// leaveOut says that a test does not compare its section in this run.
func leaveOut(t *testing.T, name string) {
	test, _, _ := strings.Cut(t.Name(), "/")
	record := recordOf(test)
	recordLock.Lock()
	defer recordLock.Unlock()
	record.skipped[name] = true
}

func firstDifference(want, got string) string {
	a, b := strings.Split(strings.TrimSpace(want), "\n"), strings.Split(strings.TrimSpace(got), "\n")
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	command := i
	for command = min(command, len(a)-1); command > 0 && !strings.Contains(a[command], "$ git review"); {
		command--
	}
	show := func(mark string, lines []string) string {
		var out strings.Builder
		for _, line := range lines[min(i, len(lines)):min(i+12, len(lines))] {
			out.WriteString(mark + line + "\n")
		}
		return out.String()
	}
	return fmt.Sprintf("line %d, after %s\n%s%s", i+1, a[command], show("- ", a), show("+ ", b))
}

// filtered is whether this run leaves out tests because someone asked for some.
func filtered() bool {
	run := flag.Lookup("test.run").Value.String()
	return run != "" && run != "." && run != "Test" || flag.Lookup("test.skip").Value.String() != ""
}

// closeRecords runs after the tests. A section without a test is an error too: the
// test was renamed or removed, and what it said is no longer checked.
func closeRecords(recorded map[string]*sections, filtered, update bool) error {
	for test, s := range recorded {
		var stale []string
		for name := range s.want {
			if _, ran := s.got[name]; !ran && !s.skipped[name] {
				stale = append(stale, name)
			}
		}
		if update {
			merged := maps.Clone(s.want)
			if !filtered {
				for _, name := range stale {
					delete(merged, name)
				}
			}
			maps.Copy(merged, s.got)
			if len(merged) == 0 {
				continue
			}
			var b strings.Builder
			for _, name := range slices.Sorted(maps.Keys(merged)) {
				fmt.Fprintf(&b, "=== %s\n%s\n", name, strings.TrimSuffix(merged[name], "\n")+"\n")
			}
			if err := os.MkdirAll("testdata", 0o777); err != nil {
				return err
			}
			if err := os.WriteFile(recordFile(test), []byte(strings.TrimSuffix(b.String(), "\n")), 0o666); err != nil {
				return err
			}
		} else if len(stale) > 0 && !filtered {
			slices.Sort(stale)
			return fmt.Errorf("%s has sections that no test produces:\n  %s", recordFile(test), strings.Join(stale, "\n  "))
		}
	}
	return nil
}
