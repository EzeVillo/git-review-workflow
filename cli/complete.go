package main

// complete.go: `git review __complete <shell> <word>...` answers what can follow on
// the command line. The words come after `git review`, and the last one is the one
// being typed, maybe empty. The scripts of completions/ run it on every Tab; they
// are installed apart from the binary, so an older script has to understand what
// this prints: one candidate per line, or a request for file names.
//
// The help does not name it. complete_test.go compares what is here with the help
// of each command.

import (
	"slices"
	"strings"
)

// candidate is a word to offer, with what it does if it is not a name.
type candidate struct{ word, about string }

// The shell completes these by itself.
const (
	anyFile      = ":files"
	anyDirectory = ":dirs"
)

// source finds the candidates of one place of the line.
type source func(l *line) []candidate

type option struct {
	name, about string
	value       source // of the word after it; nil if it takes none
	needs       string // offered after one of these
	excludes    string // not offered together with these, nor these with it
	repeats     bool
}

type command struct {
	name, about string
	options     []option
	args        source // of the arguments that are not options
	sub         []command
}

// line is what is already typed after the command.
type line struct {
	cur, prev string
	options   []string
	args      []string
}

func (l *line) has(names string) bool {
	for name := range strings.FieldsSeq(names) {
		if slices.Contains(l.options, name) {
			return true
		}
	}
	return false
}

func completeVerb(rest []string) (outcome, error) {
	if len(rest) < 2 || !slices.Contains([]string{"bash", "zsh", "fish"}, rest[0]) {
		return outcome{}, stopMsg("__complete requires bash, zsh or fish, and the words of the command line")
	}
	var b strings.Builder
	seen := map[string]bool{}
	for _, c := range complete(rest[1:]) {
		if seen[c.word] {
			continue
		}
		seen[c.word] = true
		switch {
		case c.about == "" || rest[0] == "bash":
			b.WriteString(c.word)
		case rest[0] == "zsh":
			b.WriteString(c.word + ":" + c.about)
		default:
			b.WriteString(c.word + "\t" + c.about)
		}
		b.WriteByte('\n')
	}
	return outcome{stdout: []byte(b.String())}, nil
}

func complete(words []string) []candidate {
	typed, cur := words[:len(words)-1], words[len(words)-1]
	cmd := &command{sub: completions, options: []option{
		{name: "--h", about: "list all available commands"},
		{name: "--version", about: "print the installed version"},
	}}
	for cmd.sub != nil && len(typed) > 0 {
		i := slices.IndexFunc(cmd.sub, func(c command) bool { return c.name == typed[0] })
		if i < 0 {
			return nil
		}
		cmd, typed = &cmd.sub[i], typed[1:]
	}

	l := &line{cur: cur}
	onlyArgs := false
	for i := 0; i < len(typed); i++ {
		word := typed[i]
		l.prev = word
		if onlyArgs || !strings.HasPrefix(word, "-") {
			l.args = append(l.args, word)
			continue
		}
		if word == "--" {
			onlyArgs = true
			continue
		}
		name, _, inline := strings.Cut(word, "=")
		l.options = append(l.options, name)
		at := slices.IndexFunc(cmd.options, func(o option) bool { return o.name == name })
		if at < 0 || inline || cmd.options[at].value == nil {
			continue
		}
		if i++; i == len(typed) {
			return cmd.options[at].value(l)
		}
	}

	if !onlyArgs && strings.HasPrefix(cur, "-") {
		return cmd.offer(l)
	}
	var found []candidate
	for _, sub := range cmd.sub {
		found = append(found, candidate{sub.name, sub.about})
	}
	if cmd.args != nil {
		found = cmd.args(l)
	}
	if len(found) == 0 && !onlyArgs && cur == "" {
		return cmd.offer(l)
	}
	return found
}

// offer lists the options that still make sense.
func (cmd *command) offer(l *line) []candidate {
	var found []candidate
	for _, o := range cmd.options {
		if l.has(o.name) && !o.repeats || o.needs != "" && !l.has(o.needs) || l.has(o.excludes) {
			continue
		}
		if slices.ContainsFunc(cmd.options, func(other option) bool {
			return l.has(other.name) && slices.Contains(strings.Fields(other.excludes), o.name)
		}) {
			continue
		}
		found = append(found, candidate{o.name, o.about})
	}
	return found
}

// ---- what a value can be ----

func words(list string) source {
	return func(*line) []candidate {
		var found []candidate
		for word := range strings.FieldsSeq(list) {
			found = append(found, candidate{word: word})
		}
		return found
	}
}

// free is a value that only the user knows.
func free(*line) []candidate { return nil }

func named(names []string) []candidate {
	found := make([]candidate, len(names))
	for i, name := range names {
		found[i].word = name
	}
	return found
}

// refNames never fails: outside a repository there is nothing to offer.
func refNames(patterns ...string) []candidate {
	names, _ := forEachRef("%(refname)", patterns...)
	for i, name := range names {
		for _, prefix := range patterns {
			if short, ok := strings.CutPrefix(name, prefix); ok {
				names[i] = short
				break
			}
		}
	}
	return named(names)
}

// revisions are the names that Git resolves to a commit.
func revisions(*line) []candidate {
	found := refNames("refs/heads/", "refs/remotes/", "refs/tags/")
	found = slices.DeleteFunc(found, func(c candidate) bool { return strings.HasSuffix(c.word, "/HEAD") })
	return append(found, candidate{word: "HEAD"})
}

// branches are the ones that can have a review, here or in the remote, by the name
// that start takes.
func branches(l *line) []candidate {
	remote, _ := configOr("reviewworkflow.remote", "origin")
	tracking := "refs/remotes/" + remote + "/"
	found := refNames("refs/heads/", tracking)
	found = slices.DeleteFunc(found, func(c candidate) bool { return excludedCandidate(c.word) })
	if strings.HasPrefix(l.cur, remote+"/") {
		for _, c := range refNames(tracking) {
			if c.word != "HEAD" {
				found = append(found, candidate{word: remote + "/" + c.word})
			}
		}
	}
	return found
}

func drafts(*line) []candidate {
	gitdir, code, err := gitQuietCode("rev-parse", "--absolute-git-dir")
	if err != nil || code != 0 {
		return nil
	}
	names, _ := draftSources(gitdir + "/review-walkthrough")
	return named(names)
}

func comparisonDrafts(l *line) []candidate {
	return slices.DeleteFunc(drafts(l), func(c candidate) bool { return !strings.HasPrefix(c.word, "compare/") })
}

func branchDrafts(l *line) []candidate {
	return slices.DeleteFunc(drafts(l), func(c candidate) bool { return strings.HasPrefix(c.word, "compare/") })
}

func savedReviews(*line) []candidate { return refNames("refs/heads/review-saved/") }

// markedBranches outlive their review: they are not the local branches.
func markedBranches(*line) []candidate {
	keys, _, _ := deltaMarkers()
	for i, key := range keys {
		keys[i], _, _ = parseMarker(key)
	}
	return named(keys)
}

func remotes(*line) []candidate {
	out, _, _ := gitOut("remote")
	return named(nonEmptyLines(out))
}

// upTo gives the arguments one after another, and nothing after the last one.
func upTo(places ...source) source {
	return func(l *line) []candidate {
		if len(l.args) >= len(places) {
			return nil
		}
		return places[len(l.args)](l)
	}
}

// ---- the commands ----

var (
	helpOption      = option{name: "--h", about: "show help"}
	porcelainOption = option{name: "--porcelain", about: "machine-readable output"}
	stepOption      = option{name: "--step", about: "read one commit at a time", excludes: "--no-walk --keys"}
	noWalkOption    = option{name: "--no-walk", about: "ignore any walkthrough and read the whole diff", excludes: "--keys"}
	keysOption      = option{name: "--keys", about: "read only the entries marked > key"}
	inPlaceOption   = option{name: "--in-place", about: "use the current checkout", excludes: "--isolated"}
	isolatedOption  = option{name: "--isolated", about: "open it in a new linked checkout"}
)

// completions are in the order of the help. A command that the panels run, not a
// person, is left out here and named in complete_test.go.
var completions = []command{
	{
		name: "start", about: "stage a PR diff on a new review/<branch> branch",
		options: []option{
			{name: "--base", about: "commit-ish to diff against", value: revisions, excludes: "--delta --from --from-draft"},
			{name: "--delta", about: "review only the commits added since your last review", excludes: "--from"},
			{name: "--from", about: "review only the commits after this one", value: revisions, excludes: "--from-draft"},
			{name: "--from-draft", about: "use the saved range of the walkthrough draft"},
			stepOption, noWalkOption, keysOption,
			{name: "--local", about: "review your local branch, not the remote's copy", excludes: "--offline"},
			{name: "--offline", about: "like --local, and resolve the base locally too"},
			inPlaceOption, isolatedOption, helpOption,
		},
		args: func(l *line) []candidate {
			switch {
			case len(l.args) == 0 && l.has("--from-draft"):
				return branchDrafts(l)
			case len(l.args) == 0:
				return branches(l)
			case len(l.args) == 1 && !l.has("--base --delta --from --from-draft"):
				return revisions(l)
			}
			return nil
		},
	},
	{
		name: "compare", about: "stage the diff between two commit-ish, read-only",
		options: []option{
			{name: "--draft", about: "use the endpoints pinned in a comparison draft"},
			stepOption, noWalkOption, keysOption, inPlaceOption, isolatedOption, helpOption,
		},
		args: func(l *line) []candidate {
			if l.has("--draft") {
				return upTo(comparisonDrafts)(l)
			}
			return upTo(revisions, revisions)(l)
		},
	},
	{
		name: "walkthrough", about: "author a reading walkthrough for the current PR", options: []option{helpOption},
		sub: []command{
			{name: "init", about: "write a skeleton listing every changed file, or update it", options: []option{
				{name: "--base", about: "diff against this base instead of reviewworkflow.base", value: revisions},
				{name: "--force", about: "discard what is there and write a blank skeleton", excludes: "--stdout"},
				{name: "--stdout", about: "print it instead of writing"},
				porcelainOption, helpOption,
			}},
			{name: "build", about: "validate, order and renumber the entries", options: []option{
				{name: "--check", about: "validate only; write nothing"},
				{name: "--from", about: "install the walkthrough of this file", value: words(anyFile)},
				helpOption,
			}},
			{name: "draft", about: "write your own reading order for a branch, without committing", options: []option{
				{name: "--build", about: "validate and renumber the draft", excludes: "--stdout"},
				{name: "--from", about: "install the draft of this file", value: words(anyFile), needs: "--build"},
				{name: "--compare", about: "draft for two exact revisions", excludes: "--local --offline --delta"},
				{name: "--local", about: "draft against your local branch, not the remote's copy", excludes: "--offline"},
				{name: "--offline", about: "like --local, and resolve the base locally too"},
				{name: "--delta", about: "cover only the commits added since your last review"},
				{name: "--force", about: "discard what is there and write a blank skeleton", excludes: "--stdout --build"},
				{name: "--force", about: "overwrite the draft that is there", needs: "--from"},
				{name: "--stdout", about: "print the skeleton instead of writing it"},
				porcelainOption, helpOption,
			}, args: func(l *line) []candidate {
				if !l.has("--compare") {
					return upTo(branches)(l)
				}
				if len(l.args) == 0 {
					return append(comparisonDrafts(l), revisions(l)...)
				}
				return upTo(revisions, revisions)(l)
			}},
			{name: "guide", about: "keep the conventions your reading orders follow", options: []option{
				{name: "--team", about: "create the guide of the repository instead of your own", excludes: "--delete"},
				{name: "--delete", about: "remove your own guide"},
				helpOption,
			}},
		},
	},
	{
		name: "comments", about: "write and revisit Local or Shared review comments",
		options: []option{commentsHelp}, sub: commentsCompletions(),
	},
	{name: "next", about: "advance a commit-by-commit or walkthrough review one entry", options: []option{porcelainOption, helpOption}},
	{name: "prev", about: "step a commit-by-commit or walkthrough review back one entry", options: []option{porcelainOption, helpOption}},
	{
		name: "config", about: "read or write the base branch and remote",
		options: []option{
			{name: "--unset", about: "remove a key", value: words("base remote"), excludes: "--porcelain"},
			{name: "--porcelain", about: "machine-readable config and candidate branches"},
			{name: "--compare", about: "offers for an exact comparison", needs: "--porcelain", excludes: "--local --offline --delta --deltas-only --from-draft"},
			{name: "--local", about: "offers for the local tip", needs: "--porcelain", excludes: "--offline"},
			{name: "--offline", about: "offers for the local tip and base", needs: "--porcelain"},
			{name: "--delta", about: "offers for the commits since the last review", needs: "--porcelain", excludes: "--deltas-only"},
			{name: "--deltas-only", about: "only whether there is a prior review", needs: "--porcelain", excludes: "--from-draft"},
			{name: "--from-draft", about: "offers for the range of the draft", needs: "--porcelain"},
			helpOption,
		},
		args: func(l *line) []candidate {
			switch {
			case l.has("--unset"):
				return nil
			case l.has("--compare"):
				return upTo(func(l *line) []candidate { return append(comparisonDrafts(l), revisions(l)...) }, revisions)(l)
			case l.has("--porcelain"):
				return upTo(branches)(l)
			case len(l.args) == 1 && l.args[0] == "base":
				return branches(l)
			case len(l.args) == 1 && l.args[0] == "remote":
				return remotes(l)
			}
			return upTo(words("base remote"))(l)
		},
	},
	{name: "status", about: "show the state of the review on the current branch", options: []option{
		{name: "--porcelain", about: "machine-readable output", excludes: "--why"},
		{name: "--why", about: "print what the walkthrough says of this file", value: words(anyFile)},
		helpOption,
	}},
	{name: "list", about: "list every review/* branch in progress", options: []option{porcelainOption, helpOption}},
	{name: "preview", about: "show your edits so far without committing or switching", options: []option{
		{name: "--stat", about: "show a diffstat summary instead of the full diff"}, helpOption,
	}},
	{
		name: "finish", about: "extract your edits onto review-fixes/<branch>",
		options: []option{
			{name: "--onto-source", about: "stage your edits on the PR branch itself", excludes: "--update-source --workspace --abort"},
			{name: "--update-source", about: "fast-forward the local PR branch first, then stage", excludes: "--workspace --abort --resume"},
			{name: "--workspace", about: "stage your edits in a new directory", excludes: "--abort"},
			{name: "--resume", about: "complete a finish that stopped before closing the review", excludes: "--abort"},
			{name: "--abort", about: "undo the last finish and return to editing the review"},
			{name: "--force", about: "discard changes made to the finish branch since", needs: "--abort"},
			helpOption,
		},
		args: func(l *line) []candidate {
			if l.prev == "--workspace" {
				return []candidate{{word: anyDirectory}}
			}
			return nil
		},
	},
	{name: "save", about: "pause the current review and return to where you started", options: []option{porcelainOption, helpOption}},
	{name: "continue", about: "resume a review paused with git review save", options: []option{porcelainOption, helpOption}, args: upTo(savedReviews)},
	{name: "abort", about: "cancel the current review and return to where you started", options: []option{helpOption}},
	{
		name: "clean", about: "delete review/* and review-fixes/* branches",
		options: []option{
			{name: "--keep-fixes", about: "leave review-fixes/<branch>", excludes: "--fixes-only"},
			{name: "--fixes-only", about: "delete only review-fixes/<branch>"},
			helpOption,
		},
		args: upTo(func(l *line) []candidate {
			switch {
			case l.has("--keep-fixes"):
				return refNames("refs/heads/review/")
			case l.has("--fixes-only"):
				return refNames("refs/heads/review-fixes/")
			}
			return refNames("refs/heads/review/", "refs/heads/review-fixes/")
		}),
	},
	{
		name: "forget", about: "discard a review's persistent state",
		options: []option{
			{name: "--delta", about: "forget the last reviewed tip", excludes: "--saved --draft"},
			{name: "--saved", about: "discard a review paused with git review save", excludes: "--draft"},
			{name: "--draft", about: "delete a walkthrough draft"},
			{name: "--all", about: "every one of them", needs: "--delta --saved --draft", excludes: "--stale --reviewed"},
			{name: "--stale", about: "only markers whose branch no longer exists", needs: "--delta"},
			{name: "--reviewed", about: "only drafts whose review is over", needs: "--draft"},
			{name: "--dry-run", about: "list them without discarding any", needs: "--stale --saved --draft"},
			helpOption,
		},
		args: upTo(func(l *line) []candidate {
			switch {
			case l.has("--all --stale --reviewed"):
				return nil
			case l.has("--delta"):
				return markedBranches(l)
			case l.has("--saved"):
				return savedReviews(l)
			case l.has("--draft"):
				return drafts(l)
			}
			return nil
		}),
	},
	{name: "ui", about: "hand off to the git-review-ui terminal UI, if installed", options: []option{helpOption}},
	{name: "doctor", about: "list every git-review on the PATH and say which one runs", options: []option{helpOption}},
}

// ---- comments ----

var commentsHelp = option{name: "--help", about: "show help"}

// commentsAbout has the commands in the order of the help.
var commentsAbout = [][2]string{
	{"paths", "report active session editor paths"},
	{"status", "inspect comments without writing"},
	{"init", "create the chosen document"},
	{"add", "compose a comment"},
	{"delete", "delete one entry or the whole document"},
	{"renumber", "number entries in physical order"},
	{"entries", "list physical entries"},
	{"diff", "show the captured historical code"},
	{"save", "preserve compare comments locally"},
	{"prepare", "prepare a pending shared result"},
}

var commentsValues = map[string]option{
	"--porcelain":       {about: "machine-readable output"},
	"--all":             {about: "include every retained context", excludes: "--context"},
	"--document":        {about: "choose the document", value: words("local shared")},
	"--context":         {about: "select an existing context", value: free, excludes: "--new-context --use-context"},
	"--new-context":     {about: "declare a different context", excludes: "--use-context"},
	"--use-context":     {about: "choose a known context", value: free},
	"--entry":           {about: "ordinal of the entry", value: free},
	"--check":           {about: "inspect the delivery without writing"},
	"--text":            {about: "text of the comment", value: free, excludes: "--stdin"},
	"--stdin":           {about: "read the text from standard input"},
	"--attach":          {about: "image to show after the text", value: words(anyFile), repeats: true},
	"--path":            {about: "commented file", value: words(anyFile)},
	"--side":            {about: "side of the diff", value: words("base head")},
	"--start-line":      {about: "first line", value: free},
	"--end-line":        {about: "last line", value: free},
	"--start-column":    {about: "first UTF-16 column, from 1", value: free},
	"--end-column":      {about: "UTF-16 column where it ends, exclusive", value: free},
	"--base":            {about: "full object ID of the base", value: free},
	"--head":            {about: "full object ID of the head", value: free},
	"--base-path":       {about: "path at the base", value: words(anyFile)},
	"--head-path":       {about: "path at the head", value: words(anyFile)},
	"--unversioned":     {about: "the location comes from an unsaved buffer"},
	"--expect-context":  {about: "refuse if the session is another", value: free},
	"--expect-document": {about: "refuse if the document changed", value: free},
	"--expect-local":    {about: "refuse if Local changed", value: free},
	"--expect-shared":   {about: "refuse if Shared changed", value: free},
}

func commentsCompletions() []command {
	var found []command
	for _, about := range commentsAbout {
		cmd := command{name: about[0], about: about[1]}
		for _, name := range commentsOptions[cmd.name] {
			o := commentsValues[name]
			o.name = name
			cmd.options = append(cmd.options, o)
		}
		cmd.options = append(cmd.options, commentsHelp)
		found = append(found, cmd)
	}
	return found
}
