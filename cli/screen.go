package main

import "strings"

// usageHit ends the command while reading its arguments: the help, or what is
// wrong with them.
type usageHit struct {
	stdout bool
	text   string
	code   int
}

func (u usageHit) Error() string { return "uso" }

func helpHit(usage string) (usageHit, bool) {
	return usageHit{stdout: true, text: usage, code: 0}, true
}

func usageErr(msg, usage string) (usageHit, bool) {
	return usageHit{text: "error: " + msg + "\n" + usage, code: 1}, true
}

func dieHit(msg string) (usageHit, bool) {
	return usageHit{text: "error: " + msg + "\n", code: 1}, true
}

// startUsageScreen cubre lo que el verbo start rechaza antes de mirar el
// repo. --workspace se retiró: es una opción desconocida y no consume el
// directorio. Una invocación que el shell aceptaría devuelve false.
func startUsageScreen(rest []string) (usageHit, bool) {
	var src, from string
	var baseSet, delta, step, noWalk, keys bool
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "-h" || a == "--h":
			return helpHit(startUsage)
		case a == "-d" || a == "--delta":
			delta = true
		case a == "--step":
			step = true
		case a == "--no-walk":
			noWalk = true
		case a == "--keys":
			keys = true
		case a == "--local" || a == "--prepare" || a == "--release" || a == "--from-draft" || a == "--in-place" || a == "--isolated":
		case a == "--offline":
		case strings.HasPrefix(a, "--prepared="):
		case a == "--base" || strings.HasPrefix(a, "--base="):
			val := strings.TrimPrefix(a, "--base=")
			if a == "--base" {
				if i+1 >= len(rest) || rest[i+1] == "" {
					return dieHit("--base requires a base")
				}
				i++
				val = rest[i]
			}
			if val == "" {
				return dieHit("--base requires a base")
			}
			if baseSet {
				return dieHit("base given more than once")
			}
			baseSet = true
		case a == "--from" || strings.HasPrefix(a, "--from="):
			val := strings.TrimPrefix(a, "--from=")
			if a == "--from" {
				if i+1 >= len(rest) {
					return dieHit("--from requires a commit")
				}
				i++
				val = rest[i]
			}
			if val == "" {
				return dieHit("--from requires a commit")
			}
			from = val
		case a == "--":
			for _, p := range rest[i+1:] {
				if src == "" {
					src = p
				} else if !baseSet {
					baseSet = true
				} else {
					return dieHit("unexpected argument " + p)
				}
			}
			i = len(rest)
		case strings.HasPrefix(a, "-"):
			return usageErr("unknown option "+a, startUsage)
		default:
			if src == "" {
				src = a
			} else if !baseSet {
				baseSet = true
			} else {
				return dieHit("unexpected argument " + a)
			}
		}
	}
	if delta && from != "" {
		return dieHit("use only one of --delta and --from")
	}
	if baseSet && (delta || from != "") {
		return dieHit("base is ignored with --delta/--from; pass only one")
	}
	if keys && step {
		return dieHit("--keys cannot be combined with --step")
	}
	if keys && noWalk {
		return dieHit("--keys cannot be combined with --no-walk")
	}
	return usageHit{}, false
}

// finishFlags is what finish was asked to do.
type finishFlags struct {
	kind  string // fixes, onto, update, workspace, resume, resume-close, close-resolved, destinations, abort
	wsDir string
	force bool
}

func parseFinish(rest []string) (finishFlags, usageHit, bool) {
	var f finishFlags
	var onto, update, dest, porc, resume, abort, workspace bool
	stop := func(msg string) (finishFlags, usageHit, bool) {
		hit, _ := dieHit(msg)
		return f, hit, true
	}
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "-h", "--h":
			hit, _ := helpHit(finishUsageText)
			return f, hit, true
		case "--onto-source":
			onto = true
		case "--update-source":
			onto, update = true, true
		case "--destinations":
			dest = true
		case "--porcelain":
			porc = true
		case "--resume":
			resume = true
		case "--abort":
			abort = true
		case "--force":
			f.force = true
		case "--workspace":
			if workspace {
				return stop("--workspace given more than once")
			}
			workspace = true
			if i+1 < len(rest) && rest[i+1] != "" && !strings.HasPrefix(rest[i+1], "-") {
				i++
				f.wsDir = rest[i]
			}
		default:
			hit, _ := usageErr("unknown option "+rest[i], finishUsageText)
			return f, hit, true
		}
	}
	switch {
	case workspace && (onto || dest || porc || abort || f.force):
		return stop("combine --workspace only with --resume")
	case dest && (onto || resume || abort || f.force || !porc):
		return stop("use --destinations with --porcelain alone")
	case porc && !dest || resume && update:
		return stop("invalid finish options")
	case abort && (resume || onto):
		return stop("--abort takes no other options")
	case f.force && !abort:
		return stop("--force only applies to --abort")
	}
	switch {
	case dest:
		f.kind = "destinations"
	case abort:
		f.kind = "abort"
	case workspace && resume && f.wsDir != "":
		f.kind = "close-resolved"
	case workspace && resume:
		f.kind = "resume-close"
	case workspace:
		f.kind = "workspace"
	case resume: // the destination is remembered from the finish it resumes
		f.kind = "resume"
	case update:
		f.kind = "update"
	case onto:
		f.kind = "onto"
	default:
		f.kind = "fixes"
	}
	return f, usageHit{}, false
}

func navUsageScreen(verb string, rest []string) (usageHit, bool) {
	usage := nextUsage
	if verb == "prev" {
		usage = prevUsage
	}
	for _, a := range rest {
		switch a {
		case "-h", "--h":
			return helpHit(usage)
		case "--porcelain":
		default:
			return usageErr("unexpected argument "+a, usage)
		}
	}
	return usageHit{}, false
}

func saveUsageScreen(rest []string) (usageHit, bool) {
	for _, a := range rest {
		switch a {
		case "-h", "--h":
			return helpHit(saveUsageText)
		case "--porcelain":
		default:
			return usageErr("unexpected argument "+a, saveUsageText)
		}
	}
	return usageHit{}, false
}

// abortUsageScreen mira sólo el primer argumento, como el case del shell.
func abortUsageScreen(rest []string) (usageHit, bool) {
	if len(rest) == 0 {
		return usageHit{}, false
	}
	switch rest[0] {
	case "-h", "--h":
		return helpHit(abortUsage)
	default:
		return usageErr("unexpected argument "+rest[0], abortUsage)
	}
}

func parseContinue(rest []string) (branch string, porcelain bool, hit usageHit, stop bool) {
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "-h" || a == "--h":
			hit, stop = helpHit(continueUsage)
		case a == "--porcelain":
			porcelain = true
		case a == "--":
			if tail := rest[i+1:]; len(tail) == 1 && branch == "" {
				return tail[0], porcelain, hit, false
			}
			hit, stop = dieHit("expected a single saved review name")
		case strings.HasPrefix(a, "-"):
			hit, stop = usageErr("unknown option "+a, continueUsage)
		case branch != "":
			hit, stop = dieHit("unexpected argument " + a)
		default:
			branch = a
		}
		if stop {
			break
		}
	}
	return branch, porcelain, hit, stop
}

func listUsageScreen(rest []string) (usageHit, bool) {
	if len(rest) == 0 {
		return usageHit{}, false
	}
	switch rest[0] {
	case "-h", "--h":
		return helpHit(listUsage)
	case "--porcelain":
		return usageHit{}, false
	default:
		return usageErr("unexpected argument "+rest[0], listUsage)
	}
}

func statusUsageScreen(rest []string) (usageHit, bool) {
	porcelain := false
	why := false
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "-h", "--h":
			return helpHit(statusUsage)
		case "--porcelain":
			if why {
				return usageErr("--porcelain and --why are mutually exclusive", statusUsage)
			}
			porcelain = true
		case "--why":
			if porcelain {
				return usageErr("--porcelain and --why are mutually exclusive", statusUsage)
			}
			i++
			if i >= len(rest) || rest[i] == "" {
				return usageErr("--why requires a path", statusUsage)
			}
			why = true
		default:
			return usageErr("unexpected argument "+rest[i], statusUsage)
		}
	}
	return usageHit{}, false
}

func parseWalkthrough(rest []string) (draftArgs, usageHit, bool) {
	var args draftArgs
	hit, stop := checkWalkthrough(rest, &args)
	return args, hit, stop
}

func checkWalkthrough(rest []string, args *draftArgs) (usageHit, bool) {
	var sub, branch, target, base, from string
	var baseSet, compare, force, check, build, local, offline, delta bool
	var stdout, porcelain, team, del, fromSet bool
	var prepared, startPrepared string
	take := func(p string) (usageHit, bool) {
		switch {
		case sub == "":
			sub = p
		case branch == "":
			branch = p
		case target == "":
			target = p
		default:
			return dieHit("unexpected argument " + p)
		}
		return usageHit{}, false
	}
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "-h" || a == "--h":
			return helpHit(walkthroughUsage)
		case a == "--base" || strings.HasPrefix(a, "--base="):
			val := strings.TrimPrefix(a, "--base=")
			if a == "--base" {
				if i+1 >= len(rest) || rest[i+1] == "" {
					return dieHit("--base requires a base")
				}
				i++
				val = rest[i]
			}
			if val == "" {
				return dieHit("--base requires a base")
			}
			base, baseSet = val, true
		case a == "--compare":
			compare = true
		case strings.HasPrefix(a, "--prepared="):
			prepared = strings.TrimPrefix(a, "--prepared=")
		case strings.HasPrefix(a, "--start-prepared="):
			startPrepared = strings.TrimPrefix(a, "--start-prepared=")
		case a == "--force":
			force = true
		case a == "--check":
			check = true
		case a == "--build":
			build = true
		case a == "--local":
			local = true
		case a == "--offline":
			offline = true
		case a == "--delta":
			delta = true
		case a == "--stdout":
			stdout = true
		case a == "--porcelain":
			porcelain = true
		case a == "--team":
			team = true
		case a == "--delete":
			del = true
		case a == "--from" || strings.HasPrefix(a, "--from="):
			if fromSet {
				return dieHit("--from given more than once")
			}
			val := strings.TrimPrefix(a, "--from=")
			if a == "--from" {
				if i+1 >= len(rest) || rest[i+1] == "" {
					return dieHit("--from requires a file (or - for standard input)")
				}
				i++
				val = rest[i]
			}
			if val == "" {
				return dieHit("--from requires a file (or - for standard input)")
			}
			from, fromSet = val, true
		case a == "--":
			for _, p := range rest[i+1:] {
				if hit, ok := take(p); ok {
					return hit, true
				}
			}
			i = len(rest)
		case strings.HasPrefix(a, "-"):
			return usageErr("unknown option "+a, walkthroughUsage)
		default:
			if hit, ok := take(a); ok {
				return hit, true
			}
		}
	}
	*args = draftArgs{sub: sub, branch: branch, target: target, base: base, baseSet: baseSet, from: from, fromSet: fromSet,
		compare: compare, force: force, check: check, build: build, local: local, offline: offline, delta: delta,
		toStdout: stdout, porcelain: porcelain, team: team, del: del, comparePrepared: prepared, startPrepared: startPrepared}
	if sub == "" {
		return usageHit{text: walkthroughUsage, code: 1}, true
	}
	switch sub {
	case "init", "build", "draft", "guide":
	default:
		return dieHit("unknown subcommand '" + sub + "'; use init, build, draft or guide")
	}
	if compare {
		if sub != "draft" {
			return dieHit("--compare applies only to walkthrough draft")
		}
		if local || offline || delta || baseSet {
			return dieHit("--compare cannot be combined with --local, --offline, --delta or --base")
		}
		if branch == "" {
			return dieHit("--compare requires two revisions or a comparison draft")
		}
	}
	if prepared != "" && !(compare && !build && target != "") {
		return dieHit("--prepared requires a comparison draft with two revisions")
	}
	if startPrepared != "" && (sub != "draft" || compare) {
		return dieHit("--start-prepared requires a review draft")
	}
	if !compare && target != "" {
		return dieHit("unexpected argument " + target)
	}
	if sub == "build" && (baseSet || force) {
		return dieHit("--base and --force apply only to git review walkthrough init")
	}
	if sub == "init" && check {
		return dieHit("--check applies only to git review walkthrough build")
	}
	if sub != "draft" && (build || local || offline || delta) {
		return dieHit("--build, --local, --offline and --delta apply only to git review walkthrough draft")
	}
	if sub == "build" && stdout {
		return dieHit("--stdout writes the skeleton; build validates one. Use git review walkthrough init --stdout")
	}
	if sub == "guide" && (stdout || fromSet) {
		return dieHit("--stdout and --from apply only to init, build and draft; a guide has no skeleton")
	}
	if sub == "init" && fromSet {
		return dieHit("--from installs a filled-in walkthrough; init writes the skeleton. Use git review walkthrough build --from")
	}
	if sub == "init" && stdout && force {
		return dieHit("--stdout writes no file, so there is nothing to force")
	}
	if sub != "draft" && branch != "" {
		return dieHit("only git review walkthrough draft takes a branch; init, build and guide work on the repository you are in")
	}
	if sub != "guide" && (team || del) {
		return dieHit("--team and --delete apply only to git review walkthrough guide")
	}
	if sub == "guide" {
		if team && del {
			return dieHit("--delete removes your own guide; the repository's guide is a tracked file, so remove it with git rm .review/walkthrough-guide.md and commit that")
		}
		if force {
			return dieHit("--force does not apply to git review walkthrough guide; open the file and edit it, or remove it with --delete")
		}
		if check {
			return dieHit("--check applies only to git review walkthrough build; a guide has no format to validate")
		}
		if baseSet {
			return dieHit("--base applies only to git review walkthrough init; a guide covers no range")
		}
	}
	if sub == "draft" {
		switch {
		case check:
			return dieHit("--check applies only to git review walkthrough build; draft --build validates the draft")
		case stdout && build:
			return dieHit("--stdout writes the skeleton; --build validates one. Use one or the other")
		case stdout && force:
			return dieHit("--stdout writes no file, so there is nothing to force")
		case fromSet && !build:
			return dieHit("--from applies only to git review walkthrough draft --build")
		case baseSet:
			return dieHit("--base applies only to git review walkthrough init; draft uses reviewworkflow.base, like git review start")
		case local && offline:
			return dieHit("use only one of --local and --offline")
		case build && force && !fromSet:
			return dieHit("--force applies only when creating a draft, not to --build")
		}
	}
	return usageHit{}, false
}

// configUsageScreen: -h y una opción desconocida, con el uso. --unset consume
// su clave aunque empiece por «-». El resto lo resuelve parseConfig.
func configUsageScreen(rest []string) (usageHit, bool) {
	for i := 0; i < len(rest); i++ {
		v := rest[i]
		switch v {
		case "-h", "--h":
			return helpHit(configUsageText)
		case "--unset":
			i++
		case "--compare", "--deltas-only", "--from-draft", "--porcelain", "--local", "--offline", "--delta":
		case "--":
			return usageHit{}, false
		default:
			if strings.HasPrefix(v, "-") {
				return usageErr("unknown option "+v, configUsageText)
			}
		}
	}
	return usageHit{}, false
}
