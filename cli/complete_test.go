package main

import (
	"bytes"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func written(usage func(io.Writer)) string {
	var b bytes.Buffer
	usage(&b)
	return b.String()
}

var usages = map[string]string{
	"start": startUsage, "compare": compareUsage, "walkthrough": walkthroughUsage, "comments": commentsUsage,
	"next": nextUsage, "prev": prevUsage, "config": configUsageText, "status": statusUsage, "list": listUsage,
	"preview": written(previewUsage), "finish": finishUsageText, "save": saveUsageText, "continue": continueUsage,
	"abort": abortUsage, "clean": written(cleanUsage), "forget": written(forgetUsage), "ui": uiUsage, "doctor": doctorUsage,
}

// notOffered are in the help, and Tab leaves them out on purpose.
var notOffered = map[string]string{
	// What the panels run between two steps, with the tokens it returns.
	"start":   "--prepare --release",
	"compare": "--sources --prepare --prepared --release --porcelain",
	// The third belongs to git review clean.
	"finish": "--destinations --porcelain --keep-fixes",
	// Named to explain what start does with them.
	"clean":  "--delta",
	"forget": "--local",
}

func (cmd *command) every(visit func(path string, cmd *command)) {
	visit(cmd.name, cmd)
	for i := range cmd.sub {
		cmd.sub[i].every(func(path string, sub *command) { visit(cmd.name+" "+path, sub) })
	}
}

func TestCompletionsNameEveryCommand(t *testing.T) {
	var offered []string
	for _, cmd := range completions {
		offered = append(offered, cmd.name)
	}
	slices.Sort(offered)
	if want := slices.Sorted(maps.Keys(verbs)); !slices.Equal(offered, want) {
		t.Errorf("Tab offers %q, and the commands are %q", offered, want)
	}
	if got, want := slices.Sorted(maps.Keys(usages)), slices.Sorted(maps.Keys(verbs)); !slices.Equal(got, want) {
		t.Errorf("this file has the help of %q, and the commands are %q", got, want)
	}
	var comments []string
	for _, cmd := range commentsCompletions() {
		comments = append(comments, cmd.name)
	}
	slices.Sort(comments)
	if want := slices.Sorted(maps.Keys(commentsOptions)); !slices.Equal(comments, want) {
		t.Errorf("Tab offers comments %q, and the commands are %q", comments, want)
	}
}

func TestCompletionsMatchTheHelp(t *testing.T) {
	written := regexp.MustCompile(`--[a-z][a-z-]*`)
	for i := range completions {
		cmd := &completions[i]
		offered := map[string]bool{}
		cmd.every(func(_ string, cmd *command) {
			for _, o := range cmd.options {
				offered[o.name] = true
			}
		})
		// The help does not explain itself.
		delete(offered, "--h")
		delete(offered, "--help")
		documented := map[string]bool{}
		for _, name := range written.FindAllString(usages[cmd.name], -1) {
			documented[name] = true
		}
		for name := range strings.FieldsSeq(notOffered[cmd.name]) {
			if !documented[name] || offered[name] {
				t.Errorf("%s: %s should not be in notOffered", cmd.name, name)
			}
			delete(documented, name)
		}
		if got, want := slices.Sorted(maps.Keys(offered)), slices.Sorted(maps.Keys(documented)); !slices.Equal(got, want) {
			t.Errorf("%s: Tab offers\n  %q\nand the help has\n  %q", cmd.name, got, want)
		}
	}
}

func TestCompletionsAreWellFormed(t *testing.T) {
	for i := range completions {
		completions[i].every(func(path string, cmd *command) {
			// Zsh separates the word from its description with a colon.
			if cmd.about == "" || strings.ContainsAny(cmd.about, ":\t\n") {
				t.Errorf("%s: description %q", path, cmd.about)
			}
			names := map[string]bool{}
			for _, o := range cmd.options {
				if names[o.name] && o.needs == "" {
					t.Errorf("%s: %s is twice, always", path, o.name)
				}
				names[o.name] = true
				if o.about == "" || strings.ContainsAny(o.about, ":\t\n") {
					t.Errorf("%s: description %q of %s", path, o.about, o.name)
				}
			}
			for _, o := range cmd.options {
				for other := range strings.FieldsSeq(o.needs + " " + o.excludes) {
					if !names[other] && path != "comments "+cmd.name {
						t.Errorf("%s: %s names %s, which is not an option", path, o.name, other)
					}
				}
			}
			if !names["--h"] && !names["--help"] {
				t.Errorf("%s: no help", path)
			}
		})
	}
}

// Every option that Tab offers after a line has to be accepted there by the command.
func TestCompletionsAreAccepted(t *testing.T) {
	parsers := map[string]func(args []string) string{
		"start":       func(args []string) string { hit, _ := startUsageScreen(args); return hit.text },
		"compare":     func(args []string) string { _, fail := parseCompare(args); return fail.msg },
		"walkthrough": func(args []string) string { hit, _ := checkWalkthrough(args, &draftArgs{}); return hit.text },
		"finish":      func(args []string) string { _, hit, _ := parseFinish(args); return hit.text },
		"status":      func(args []string) string { hit, _ := statusUsageScreen(args); return hit.text },
		"config": func(args []string) string {
			a, msg, _ := parseConfig(args)
			if msg == "" {
				msg = a.check()
			}
			return msg
		},
	}
	// What is still to be typed is not a mistake.
	unfinished := regexp.MustCompile(`need two commit-ish|requires (one|a branch|two|--porcelain and one)|require a branch`)
	tried := 0
	var follow func(verb string, args []string, depth int)
	follow = func(verb string, args []string, depth int) {
		for _, c := range complete(append(append([]string{verb}, args...), "-")) {
			if c.word == "--h" {
				continue
			}
			next := append(slices.Clone(args), c.word)
			if values := complete(append(append([]string{verb}, next...), "-")); len(values) == 0 || !strings.HasPrefix(values[0].word, "-") {
				next = append(next, "value")
			}
			tried++
			if said := parsers[verb](next); said != "" && !unfinished.MatchString(said) {
				first, _, _ := strings.Cut(said, "\n")
				t.Errorf("Tab leads to git review %s %s: %s", verb, strings.Join(next, " "), first)
				continue
			}
			if depth > 1 {
				follow(verb, next, depth-1)
			}
		}
	}
	testRepo(t)
	for verb := range parsers {
		if verb != "walkthrough" {
			follow(verb, nil, 2)
			continue
		}
		for _, sub := range []string{"init", "build", "draft", "guide"} {
			follow(verb, []string{sub}, 2)
		}
	}
	if tried < 150 {
		t.Errorf("only %d lines were tried", tried)
	}
}
