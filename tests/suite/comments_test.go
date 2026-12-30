package suite

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// comments_test.go is what the tests of `git review comments` share.

// commented is a repository with main and feature/comments, which has two commits:
// one changes sample.txt and the other adds "other file.txt".
type commented struct {
	*repo
	base, tip string
	// What refresh read last.
	local, shared, guard, context string
	// The storage that the fixtures below write by hand.
	storage, session, result string
}

var (
	commentedBase, commentedTip string

	commentedTemplate = &template{build: func(r *repo) { commentedBase, commentedTip = buildCommented(r) }}
)

func buildCommented(r *repo) (base, tip string) {
	r.Helper()
	r.mkdir(r.work)
	for _, setting := range [][2]string{
		{"user.name", "Comments tester"}, {"user.email", "comments@example.invalid"},
		{"core.autocrlf", "false"}, {"init.defaultBranch", "main"},
		{"protocol.allow", "never"}, {"protocol.file.allow", "always"},
	} {
		r.git("config", "--global", setting[0], setting[1])
	}
	r.git("init", "--quiet")
	// init.defaultBranch is newer than the oldest Git we support.
	r.git("symbolic-ref", "HEAD", "refs/heads/main")
	r.git("config", "reviewworkflow.base", "main")
	r.write("sample.txt", "first\nsecond\nthird\n")
	r.git("add", "sample.txt")
	r.git("commit", "--quiet", "-m", "base")
	base = r.git("rev-parse", "HEAD")
	r.git("switch", "--quiet", "-c", "feature/comments")
	r.write("sample.txt", "first\nchanged\nthird\n")
	r.git("commit", "--quiet", "-am", "first")
	r.write("other file.txt", "another file\n")
	r.git("add", "other file.txt")
	r.git("commit", "--quiet", "-m", "second")
	tip = r.git("rev-parse", "HEAD")
	r.git("switch", "--quiet", "main")
	return base, tip
}

// comments runs fn with no review open.
func comments(t *testing.T, name string, fn func(*commented)) {
	t.Helper()
	commentedTemplate.run(t, name, func(r *repo) {
		fn(&commented{repo: r, base: commentedBase, tip: commentedTip})
	})
}

// commentsIn runs fn inside a review of the whole pull request.
func commentsIn(t *testing.T, name string, fn func(*commented)) {
	t.Helper()
	comments(t, name, func(r *commented) {
		r.start("whole")
		fn(r)
	})
}

// commentsWithLocal also has an empty Local document.
func commentsWithLocal(t *testing.T, name string, fn func(*commented)) {
	t.Helper()
	commentsIn(t, name, func(r *commented) {
		r.comments("init", "--document", "local").ok()
		r.refresh()
		fn(r)
	})
}

func (r *commented) start(mode string) *result {
	r.Helper()
	switch mode {
	case "whole":
		return r.review("start", "--offline", "--no-walk", "feature/comments").ok()
	case "step":
		return r.review("start", "--offline", "--step", "feature/comments").ok()
	case "walk":
		r.git("switch", "--quiet", "feature/comments")
		r.write(".review/walkthrough.md", "# Walkthrough\n\n## 1. sample.txt\n\nRead the changed line.\n\n## 2. other file.txt\n\nRead the second commit.\n")
		r.git("add", ".review/walkthrough.md")
		r.git("commit", "--quiet", "-m", "walkthrough")
		r.git("switch", "--quiet", "main")
		return r.review("start", "--offline", "feature/comments").ok()
	case "compare":
		return r.review("compare", "--no-walk", "main", "feature/comments").ok()
	}
	r.Fatalf("unknown mode %q", mode)
	return nil
}

func (r *commented) at(dir string) *commented {
	other := *r
	other.repo = r.repo.at(dir)
	return &other
}

func (r *commented) comments(args ...string) *result {
	r.Helper()
	return r.review(append([]string{"comments"}, args...)...)
}

// add must succeed.
func (r *commented) add(document, text string, args ...string) *result {
	r.Helper()
	return r.comments(append([]string{"add", "--document", document, "--text", text}, args...)...).clean()
}

// refresh asks where the documents are and for the guard that a panel would send
// with its next write.
func (r *commented) refresh() *result {
	r.Helper()
	res := r.comments("status", "--porcelain").ok()
	r.local, r.shared = documentPath(res, "local"), documentPath(res, "shared")
	r.guard, r.context = res.rows("comments-guard", 2), res.rows("comments-context", 2)
	if r.local == "" || r.shared == "" {
		res.report("expected the paths of both documents")
	}
	return res
}

func documentPath(res *result, document string) string {
	for row := range strings.Lines(res.rows("comments-document", 4, 2)) {
		if name, path, _ := strings.Cut(strings.TrimSuffix(row, "\n"), "\t"); name == document {
			return path
		}
	}
	return ""
}

// document is the path of one of the two.
func (r *commented) document(name string) string {
	if name == "local" {
		return r.local
	}
	return r.shared
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile("../fixtures/comments/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// ---- storage written by hand, never by the code under test ----

const (
	contextOne = "1111111111111111111111111111111111111111"
	contextTwo = "2222222222222222222222222222222222222222"
)

func (r *commented) writeContext(id string) { r.Helper(); r.writeContextOf(id, "review") }

func (r *commented) writeContextOf(id, kind string) {
	r.Helper()
	gitdir := r.git("rev-parse", "--absolute-git-dir")
	r.context, r.storage = id, gitdir+"/review-comments"
	r.write(r.storage+"/contexts/"+id+"/manifest", fmt.Sprintf(
		"context\t%s\nkind\t%s\nsource\tfeature/comments\ntarget\tmain\nfull_base\t%s\nlast_tip\t%s\nowner_gitdir\t%s\n",
		id, kind, r.base, r.tip, gitdir))
}

// writeSession attaches the context to the review that is open.
func (r *commented) writeSession() {
	r.Helper()
	const id = "3333333333333333333333333333333333333333"
	gitdir := strings.TrimSuffix(r.storage, "/review-comments")
	branch := r.git("symbolic-ref", "--short", "HEAD")
	r.session = r.storage + "/sessions/" + id
	r.mkdir(r.session + "/baseline")
	r.write(r.session+"/manifest", fmt.Sprintf("session\t%s\ncontext\t%s\nowner_gitdir\t%s\ncustodian\t%s\n", id, r.context, gitdir, branch))
	r.git("config", "branch."+branch+".reviewcommentscontext", r.context)
	r.git("config", "branch."+branch+".reviewcommentssession", id)
	r.git("config", "branch."+branch+".reviewcommentsowner", gitdir)
}

// writeDocuments leaves this in the result. A document that is not named is absent.
func (r *commented) writeDocuments(bodies map[string]string) {
	r.Helper()
	manifest := "context\t" + r.context + "\n"
	for _, document := range []string{"local", "shared"} {
		if body, present := bodies[document]; present {
			r.write(r.result+"/"+document+".md", body)
			manifest += document + "\tpresent\n"
		} else {
			manifest += document + "\tabsent\n"
		}
	}
	r.write(r.result+"/manifest", manifest)
}

func (r *commented) writeResult() {
	r.Helper()
	const generation = "4444444444444444444444444444444444444444"
	r.result = r.storage + "/results/" + r.context + "/" + generation
	r.write(r.storage+"/results/"+r.context+"/current", generation+"\n")
	r.write(r.result+"/manifest", "context\t"+r.context+"\nlocal\tabsent\nshared\tabsent\n")
}

// writeBaseline leaves the result of an earlier review, with both documents
// "absent", "empty" or "present". The check it returns is that it is intact.
func (r *commented) writeBaseline(state string) (intact func()) {
	r.Helper()
	r.writeContext(contextOne)
	r.writeResult()
	if state != "absent" {
		for _, document := range []string{"local", "shared"} {
			body := ""
			if state == "present" {
				body = "Previous " + document + " prose.\n"
			}
			r.write(r.result+"/"+document+".md", body)
		}
		r.write(r.result+"/manifest", "context\t"+r.context+"\nlocal\tpresent\nshared\tpresent\n")
	}
	dir, pointer := r.result, r.storage+"/results/"+r.context+"/current"
	before := inventory(dir)
	return func() {
		r.Helper()
		r.equal(inventory(dir), before)
		r.file(pointer, "4444444444444444444444444444444444444444\n")
	}
}
