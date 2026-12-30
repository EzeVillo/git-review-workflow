package suite

import (
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Windows refuses to rename or delete a file that another process has open, and
// to rename a directory with an open file inside. An antivirus does that to a new
// file, and so does a panel that reads the comments while a command writes them.

// hold opens a file like a reader that does not share its deletion.
func (r *repo) hold(file string) (letGo func()) {
	r.Helper()
	name, err := syscall.UTF16PtrFromString(filepath.FromSlash(r.path(file)))
	if err != nil {
		r.Fatal(err)
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		r.Fatalf("%s: %v", file, err)
	}
	open := true
	letGo = func() {
		if open {
			open = false
			_ = syscall.CloseHandle(handle)
		}
	}
	r.Cleanup(letGo)
	return letGo
}

func TestCommentsHeldFiles(t *testing.T) {
	session := func(r *commented) string {
		r.Helper()
		return r.git("config", "branch.review/feature/comments.reviewcommentssession")
	}
	document := func(r *commented) string {
		r.Helper()
		return ".git/review-comments/sessions/" + session(r) + "/local.md"
	}
	// waits starts an add, stops it before the rename of the pattern, and lets it
	// go on while a file is held for 700 ms.
	waits := func(r *commented, text, pattern string, held func(renamed string) string) string {
		r.Helper()
		r.inject("mv", pattern, "barrier")
		adding := r.begin("comments", "add", "--document", "local", "--text", text)
		r.arrived()
		renamed := r.injected()
		letGo := r.hold(held(renamed))
		r.resume()
		time.Sleep(700 * time.Millisecond)
		letGo()
		adding.wait().clean()
		return renamed
	}
	endsWith := func(r *commented, text string) {
		r.Helper()
		if body := r.read(document(r)); !strings.HasSuffix(body, "\n"+text+"\n") {
			r.Fatalf("unexpected document:\n%s", body)
		}
	}

	commentsIn(t, "the first comment is saved while another process reads the session it replaces", func(r *commented) {
		before := session(r)
		letGo := r.hold(".git/review-comments/sessions/" + before + "/manifest")
		r.add("local", "Saved at the first try.")
		if session(r) == before {
			r.Fatal("expected a new session")
		}
		endsWith(r, "Saved at the first try.")
		// What could not be deleted has no comments and stops nothing later.
		letGo()
		r.comments("status", "--porcelain").ok()
		r.review("abort").ok()
		r.start("whole")
	})

	commentsIn(t, "the first comment waits for a process that has a file of the new session open", func(r *commented) {
		renamed := waits(r, "Saved after the wait.", "*/sessions/.new.*", func(renamed string) string { return renamed + "/manifest" })
		endsWith(r, "Saved after the wait.")
		r.absent(renamed)
	})

	commentsIn(t, "a comment waits for a process that is reading the document", func(r *commented) {
		r.add("local", "First.")
		waits(r, "Second.", "*/local.md.candidate.*", func(string) string { return document(r) })
		endsWith(r, "Second.")
		r.equal(strings.Count(r.read(document(r)), "\n## "), 2)
		r.lacks(r.names(path.Dir(document(r))), ".candidate.")
	})
}
