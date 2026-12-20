package main

// comments_verb.go: the arguments of `git review comments` and which function
// answers each command.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
)

type commentsArgs struct {
	addArgs
	command                   string
	all, check                bool
	entry                     string
	expectLocal, expectShared string
}

type addArgs struct {
	porcelain, stdin, newContext, unversioned, hasText                               bool
	context, document, useContext, text, path, side, startLine, endLine              string
	startColumn, endColumn, base, head, basePath, headPath, expectContext, expectDoc string
	attach                                                                           []string // images, in order
}

// commentsOptions are the options of each command.
var commentsOptions = map[string][]string{
	"status": {"--porcelain", "--context", "--all"},
	"paths":  {"--porcelain"},
	"init":   {"--document", "--context", "--new-context", "--use-context", "--expect-context", "--expect-document"},
	"add": {"--document", "--context", "--new-context", "--use-context", "--path", "--side", "--start-line", "--end-line",
		"--start-column", "--end-column", "--base", "--head", "--base-path", "--head-path", "--unversioned", "--text", "--stdin",
		"--expect-context", "--expect-document", "--porcelain", "--attach"},
	"delete":   {"--document", "--context", "--entry", "--expect-context", "--expect-document"},
	"renumber": {"--document", "--context", "--expect-context", "--expect-document"},
	"entries":  {"--document", "--context", "--porcelain"},
	"diff":     {"--document", "--context", "--entry", "--porcelain", "--expect-context", "--expect-document"},
	"save":     {"--expect-context", "--expect-local", "--expect-shared"},
	"prepare":  {"--context", "--check", "--porcelain", "--expect-context", "--expect-document"},
}

func parseComments(command string, rest []string) (c commentsArgs, hit usageHit, stop bool) {
	c.command = command
	bad := func(msg string) (commentsArgs, usageHit, bool) {
		hit, _ := dieHit(msg)
		return c, hit, true
	}
	flags := map[string]*bool{
		"--porcelain": &c.porcelain, "--stdin": &c.stdin, "--new-context": &c.newContext, "--all": &c.all,
		"--unversioned": &c.unversioned, "--check": &c.check,
	}
	values := map[string]*string{
		"--context": &c.context, "--use-context": &c.useContext, "--document": &c.document, "--text": &c.text,
		"--path": &c.path, "--side": &c.side, "--start-line": &c.startLine, "--end-line": &c.endLine,
		"--start-column": &c.startColumn, "--end-column": &c.endColumn, "--base": &c.base, "--head": &c.head,
		"--base-path": &c.basePath, "--head-path": &c.headPath, "--entry": &c.entry,
		"--expect-context": &c.expectContext, "--expect-document": &c.expectDoc,
		"--expect-local": &c.expectLocal, "--expect-shared": &c.expectShared,
	}
	seen := map[string]bool{}
	for i := 0; i < len(rest); i++ {
		opt := rest[i]
		if opt == "-h" || opt == "--help" {
			hit, _ := helpHit(commentsUsage)
			return c, hit, true
		}
		if opt == "--" {
			if i+1 < len(rest) {
				return bad("unexpected comments argument: " + rest[i+1])
			}
			break
		}
		if !slices.Contains(commentsOptions[command], opt) {
			return bad("unexpected comments argument: " + opt)
		}
		// Each --attach adds one image: it is the only option that repeats.
		if opt == "--attach" {
			if i++; i >= len(rest) || rest[i] == "" {
				return bad("--attach requires a nonempty value")
			}
			c.attach = append(c.attach, rest[i])
			continue
		}
		if seen[opt] {
			return bad("repeated " + opt)
		}
		seen[opt] = true
		if flag := flags[opt]; flag != nil {
			*flag = true
			continue
		}
		if i++; i >= len(rest) {
			return bad(opt + " requires a value")
		}
		if rest[i] == "" && opt != "--text" {
			return bad(opt + " requires a nonempty value")
		}
		if (opt == "--context" || opt == "--use-context") && !validToken(rest[i]) {
			return bad("invalid comments context token")
		}
		*values[opt] = rest[i]
	}
	c.hasText = seen["--text"]
	if c.all && c.context != "" {
		return bad("--all and --context are mutually exclusive")
	}
	if c.context != "" && (c.newContext || c.useContext != "") || c.newContext && c.useContext != "" {
		return bad("context options are mutually exclusive")
	}
	if slices.Contains(commentsOptions[command], "--document") && c.document != "local" && c.document != "shared" {
		return bad("--document requires local or shared")
	}
	if c.stdin && c.hasText {
		return bad("--text and --stdin are mutually exclusive")
	}
	if (command == "paths" || command == "entries") && !c.porcelain {
		return bad(command + " requires --porcelain")
	}
	if command == "prepare" && (c.context == "" || c.porcelain && !c.check) {
		return bad("prepare requires --context; --porcelain requires --check")
	}
	return c, hit, false
}

func commentsVerb(rest []string) (outcome, error) {
	if len(rest) == 0 || rest[0] == "-h" || rest[0] == "--help" {
		hit, _ := helpHit(commentsUsage)
		return outcome{}, hit
	}
	if commentsOptions[rest[0]] == nil {
		return outcome{}, stopMsg("unknown comments command: " + rest[0])
	}
	c, hit, stop := parseComments(rest[0], rest[1:])
	if stop {
		return outcome{}, hit
	}
	// In a partial clone, a missing object is reported instead of fetched.
	os.Setenv("GIT_NO_LAZY_FETCH", "1")
	switch {
	case c.command == "paths":
		out, err := commentsPaths()
		return outcome{stdout: out}, err
	case c.command == "status" && c.porcelain:
		out, err := commentsStatus(c.context, c.all)
		return outcome{stdout: out}, err
	}
	ad := newAdder(c.addArgs)
	var err error
	if c.command == "add" {
		err = ad.run()
	} else {
		err = ad.command(&c)
	}
	ad.unlock()
	return outcome{stdout: ad.stdout, wrote: ad.wrote}, err
}

// composeComment reads the text of the comment: the argument, standard input,
// or what the user writes in the editor that Git is configured with.
func (ad *adder) composeComment() error {
	if ad.a.hasText {
		ad.input = []byte(ad.a.text)
		return nil
	}
	if ad.a.stdin {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return addErr(1, "could not read the comment from standard input")
		}
		ad.input = data
		return nil
	}
	editor, code, err := gitOut("var", "GIT_EDITOR")
	if err != nil || code != 0 || editor == "" {
		return addErr(1, "no editor is configured; set one with git config core.editor, or use --text or --stdin")
	}
	file, err := os.CreateTemp("", "git-review-comment.")
	if err != nil {
		return addErr(1, "could not create a temporary file for the comment")
	}
	path := file.Name()
	_ = file.Close()
	defer os.Remove(path)
	guard := armUndo(func() { _ = os.Remove(path) })
	defer guard.disarm()
	// Only the configured editor is read as a command; the file is an argument.
	cmd := shellCmd("-c", editor+` "$@"`, "sh", filepath.ToSlash(path))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return addErr(1, "comment could not be composed with the configured editor")
	}
	if ad.input, err = os.ReadFile(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return addErr(1, "could not read the comment back from the editor")
	}
	return nil
}
