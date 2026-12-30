package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// dispatch resolves one invocation. It does not return.
func dispatch(args []string) {
	expect := ""
	if len(args) > 0 && args[0] == "--expect-state" {
		if len(args) < 3 {
			outcome{}.exit(stopMsg("--expect-state requires a token and a command"))
		}
		if !validToken(args[1]) {
			outcome{}.exit(stopMsg("invalid expected review state"))
		}
		expect, args = args[1], args[2:]
	}
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	if expect == "" {
		switch first {
		case "-h", "--h", "":
			outcome{stdout: []byte(dispatcherUsage)}.exit(nil)
		case "-V", "--version":
			outcome{stdout: []byte(cliVersion + "\n")}.exit(nil)
		case "__complete":
			res, err := completeVerb(args[1:])
			res.exit(err)
		}
	}
	run, ok := verbs[first]
	if !ok {
		outcome{}.exit(stopMsg("'" + first + "' is not a git review command. See 'git review -h'."))
	}
	rest := args[1:]
	if expect != "" && !checksStateItself(first, rest) {
		if err := checkState(expect); err != nil {
			outcome{}.exit(err)
		}
	}
	res, err := run(rest, expect)
	var usage usageHit
	if errors.As(err, &usage) {
		if usage.stdout {
			fmt.Print(usage.text)
		} else {
			fmt.Fprint(os.Stderr, usage.text)
		}
		os.Exit(usage.code)
	}
	res.exit(err)
}

// verbs are the commands. expect is the token of --expect-state, empty when it
// was not given.
var verbs = map[string]func(rest []string, expect string) (outcome, error){
	"start": func(rest []string, _ string) (outcome, error) {
		if hit, ok := startUsageScreen(rest); ok {
			return outcome{}, hit
		}
		return startVerb(rest)
	},
	"compare": func(rest []string, _ string) (outcome, error) { return compareVerb(rest) },
	"walkthrough": func(rest []string, _ string) (outcome, error) {
		args, hit, ok := parseWalkthrough(rest)
		if ok {
			return outcome{}, hit
		}
		return walkthroughVerb(args)
	},
	"comments": func(rest []string, _ string) (outcome, error) { return commentsVerb(rest) },
	"next":     func(rest []string, expect string) (outcome, error) { return navVerb("next", rest, expect) },
	"prev":     func(rest []string, expect string) (outcome, error) { return navVerb("prev", rest, expect) },
	"save": func(rest []string, expect string) (outcome, error) {
		if hit, ok := saveUsageScreen(rest); ok {
			return outcome{}, hit
		}
		return saveVerb(len(rest) > 0, expect)
	},
	"continue": func(rest []string, expect string) (outcome, error) {
		branch, porcelain, hit, ok := parseContinue(rest)
		if ok {
			return outcome{}, hit
		}
		return continueVerb(porcelain, expect, branch)
	},
	"abort": func(rest []string, expect string) (outcome, error) {
		if hit, ok := abortUsageScreen(rest); ok {
			return outcome{}, hit
		}
		return abortVerb(expect)
	},
	"finish": func(rest []string, expect string) (outcome, error) {
		flags, hit, ok := parseFinish(rest)
		if ok {
			return outcome{}, hit
		}
		return finishVerb(flags, expect)
	},
	"status": func(rest []string, _ string) (outcome, error) {
		if hit, ok := statusUsageScreen(rest); ok {
			return outcome{}, hit
		}
		why := ""
		if len(rest) > 1 && rest[0] == "--why" {
			why = rest[len(rest)-1]
		}
		out, err := statusCommand(len(rest) > 0 && why == "", why)
		return outcome{stdout: out}, err
	},
	"list": func(rest []string, _ string) (outcome, error) {
		if hit, ok := listUsageScreen(rest); ok {
			return outcome{}, hit
		}
		if len(rest) > 0 {
			out, err := listPorcelain()
			return outcome{stdout: out}, err
		}
		return listHuman()
	},
	"config": func(rest []string, _ string) (outcome, error) {
		if hit, ok := configUsageScreen(rest); ok {
			return outcome{}, hit
		}
		return configVerb(rest)
	},
	"clean":   func(rest []string, _ string) (outcome, error) { return outcome{}, cleanVerb(rest) },
	"forget":  func(rest []string, _ string) (outcome, error) { return outcome{}, forgetVerb(rest) },
	"preview": func(rest []string, _ string) (outcome, error) { return outcome{}, previewVerb(rest) },
	"ui":      func(rest []string, _ string) (outcome, error) { return uiVerb(rest) },
	"doctor": func(rest []string, _ string) (outcome, error) {
		if hit, ok := doctorScreen(rest); ok {
			return outcome{}, hit
		}
		return doctorVerb()
	},
}

// checksStateItself: these verbs compare the token with the state they read,
// under their own lock. For the rest, checkState runs first.
func checksStateItself(verb string, rest []string) bool {
	switch verb {
	case "next", "prev", "continue":
		return true
	case "abort":
		return len(rest) == 0
	case "save":
		return len(rest) == 0 || len(rest) == 1 && rest[0] == "--porcelain"
	}
	return false
}

// checkState refuses the command when the review is not the one whose token
// the caller has on screen.
func checkState(expect string) error {
	if _, code, err := git("rev-parse", "--git-dir"); err != nil || code != 0 {
		return stopMsg("not a git repository")
	}
	cur := headBranch()
	if !strings.HasPrefix(cur, "review/") {
		return stateChanged()
	}
	out, code, err := git("rev-parse", "--absolute-git-dir", "--show-object-format")
	if err != nil || code != 0 {
		return stopMsg("could not read the repository")
	}
	gitdir, format, _ := strings.Cut(strings.TrimRight(string(out), "\n"), "\n")
	head := "unborn"
	if h, code, err := gitQuietCode("rev-parse", "--verify", "HEAD"); err == nil && code == 0 && h != "" {
		head = h
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	r := &review{gitdir: gitdir, format: parseFormat(format), head: head, cur: cur, cfg: cfg}
	token, err := r.guardToken()
	if err != nil {
		return err
	}
	if token != expect {
		return stateChanged()
	}
	return nil
}

func navVerb(verb string, rest []string, expect string) (outcome, error) {
	if hit, ok := navUsageScreen(verb, rest); ok {
		return outcome{}, hit
	}
	res, err := navigate(verb, len(rest) > 0, expect)
	if err != nil && res.wrote {
		return res, stopMsg("the cursor moved but the reply failed: " + err.Error())
	}
	return res, err
}
