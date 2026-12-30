package suite

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// snapshot is everything a command could change: the refs, the index, the
// configuration, the objects, the comments and the files. It reads the files of
// the repository instead of asking git, which could write while answering.
type snapshot map[string]string

func (r *repo) snapshot() snapshot {
	r.Helper()
	ids := strings.Split(r.git("rev-parse", "--absolute-git-dir", "--git-common-dir", "HEAD", "HEAD^{tree}"), "\n")
	if len(ids) != 4 {
		r.Fatalf("unexpected rev-parse: %q", ids)
	}
	gitdir, common, head, tree := ids[0], r.path(ids[1]), ids[2], ids[3]
	index := r.git("ls-files", "--stage", "-z")
	worktree := inventory(r.dir, ".git")
	s := snapshot{
		"branch": readIfAny(gitdir + "/HEAD"),
		"head":   head,
		// An empty directory of refs is nothing: some versions of Git leave them.
		"refs":      lines(inventory(common+"/refs"), "file ", "link ") + "\n" + readIfAny(common+"/packed-refs"),
		"config":    readIfAny(common+"/config") + readIfAny(gitdir+"/config.worktree") + readIfAny(r.getenv("HOME")+"/.gitconfig"),
		"index":     index,
		"raw-index": readIfAny(gitdir + "/index"),
		"comments":  inventory(gitdir + "/review-comments"),
		"objects":   inventory(common + "/objects"),
		"worktree":  worktree,
		// Both diffs follow from what they compare.
		"staged":   tree + "\n" + index,
		"unstaged": index + "\n" + worktree,
	}
	return s
}

// unchanged compares with a snapshot taken before: everything, or only the parts
// that the operation promises to keep.
func (r *repo) unchanged(before snapshot, parts ...string) {
	r.Helper()
	after := r.snapshot()
	if len(parts) == 0 {
		for part := range before {
			parts = append(parts, part)
		}
		slices.Sort(parts)
	}
	for _, part := range parts {
		want, known := before[part]
		if !known {
			r.Fatalf("unknown snapshot part %q", part)
		}
		if after[part] != want {
			r.Fatalf("%s changed:\n%s", part, difference(want, after[part]))
		}
	}
}

// sameState is unchanged for a command that may write objects: until something
// refers to them, they are nothing.
func (r *repo) sameState(before snapshot) {
	r.Helper()
	r.unchanged(before, "branch", "head", "refs", "config", "index", "worktree", "comments")
}

func difference(before, after string) string {
	was, is := strings.Split(before, "\n"), strings.Split(after, "\n")
	var out []string
	for _, line := range was {
		if !slices.Contains(is, line) {
			out = append(out, fmt.Sprintf("- %q", line))
		}
	}
	for _, line := range is {
		if !slices.Contains(was, line) {
			out = append(out, fmt.Sprintf("+ %q", line))
		}
	}
	return strings.Join(out, "\n")
}

func readIfAny(path string) string {
	body, err := os.ReadFile(path)
	if err != nil {
		return "absent\n"
	}
	return string(body)
}

// inventory lists what there is under a directory, with the hash of each file.
// It tells apart directories, links, executables, empty files and absent ones.
func inventory(dir string, skip ...string) string {
	var b strings.Builder
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(dir, path)
		if slices.Contains(skip, d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(path)
			fmt.Fprintf(&b, "link %q %q\n", name, target)
		case d.Type().IsRegular():
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			mode := ""
			if info, err := d.Info(); err != nil {
				return err
			} else if runtime.GOOS != "windows" && info.Mode()&0o111 != 0 {
				mode = " executable"
			}
			fmt.Fprintf(&b, "file %q %x%s\n", name, sha256.Sum256(body), mode)
		default:
			fmt.Fprintf(&b, "%s %q\n", d.Type(), name)
		}
		return nil
	})
	if err != nil {
		return fmt.Sprintf("%s%v\n", b.String(), err)
	}
	return b.String()
}
