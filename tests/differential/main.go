// Command differential runs random sequences of commands with two versions of the
// CLI and reports where they disagree. run-docker.sh starts it.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	here        = "/repo/tests/differential"
	stepTimeout = time.Minute
)

// clis are the directories of both versions: the released one goes first.
var clis = [2]string{"/old", "/new"}

// result is what a step did, with the state of the repository after it.
type result struct {
	code                  int
	stdout, stderr, state string
}

// difference is one step where both versions disagree.
type difference struct {
	seed, index int
	step        string
	kinds       []string
	detail      string
}

func main() {
	count := flag.Int("count", 300, "how many sequences to run")
	from := flag.Int("from", 0, "the seed of the first one")
	length := flag.Int("length", 24, "the steps of each one")
	jobs := flag.Int("jobs", 8, "how many run at the same time")
	replay := flag.Int("seed", -1, "replay only this seed and print every step")
	flag.Parse()
	if flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "error: unexpected argument:", flag.Arg(0))
		os.Exit(2)
	}

	if *replay >= 0 {
		found, _, err := compare(*replay, *length, filepath.Join("/w", "replay"), os.Stdout)
		finish(found, err)
	}

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		seeds    = make(chan int)
		all      []difference
		commands int
		failure  error
	)
	for job := range *jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for seed := range seeds {
				found, ran, err := compare(seed, *length, fmt.Sprintf("/w/%d", job), nil)
				mu.Lock()
				all = append(all, found...)
				commands += ran
				failure = errors.Join(failure, err)
				mu.Unlock()
			}
		}()
	}
	for seed := *from; seed < *from+*count; seed++ {
		seeds <- seed
	}
	close(seeds)
	wg.Wait()

	report(all)
	fmt.Printf("%d sequences, %d commands compared, %d differences\n", *count, commands, len(all))
	finish(all, failure)
}

func finish(found []difference, err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	if len(found) > 0 {
		os.Exit(1)
	}
	os.Exit(0)
}

// compare runs the sequence of a seed with both versions, one after the other at
// the same path, so that the paths they print are equal. It returns the
// differences and how many commands of git review it compared. It stops at the
// first step that leaves a different state, because everything after it would
// differ too. With trace it also tells every step.
func compare(seed, length int, root string, trace *os.File) ([]difference, int, error) {
	steps := buildSequence(int64(seed), length)
	var runs [2][]result
	for i, cli := range clis {
		if err := os.RemoveAll(root); err != nil {
			return nil, 0, err
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			return nil, 0, err
		}
		if r := run(root, root, cli, fmt.Sprintf("sh %s/setup.sh %d", here, seed%8)); r.code != 0 {
			return nil, 0, fmt.Errorf("seed %d: setup failed: %s", seed, r.stderr)
		}
		work := filepath.Join(root, "work")
		for _, step := range steps {
			r := run(root, work, cli, ". "+here+"/steps.sh\n"+step)
			r.state = run(root, work, cli, "sh "+here+"/state.sh").stdout
			runs[i] = append(runs[i], r)
		}
	}

	var found []difference
	commands := 0
	for i, step := range steps {
		a, b := hideRandom(runs[0][i], runs[1][i])
		if strings.Contains(step, "git review") || strings.Contains(step, "guarded") {
			commands++
		}
		if trace != nil {
			fmt.Fprintf(trace, "%2d  exit %d  %s\n", i, b.code, step)
		}
		if a == b {
			continue
		}
		d := difference{seed: seed, index: i, step: step}
		if a.state != b.state {
			d.kinds = append(d.kinds, "state")
		}
		if a.code != b.code {
			d.kinds = append(d.kinds, fmt.Sprintf("exit %d -> %d", a.code, b.code))
		}
		if a.stdout != b.stdout {
			d.kinds = append(d.kinds, "stdout")
		}
		if a.stderr != b.stderr {
			d.kinds = append(d.kinds, "stderr")
		}
		d.detail = changed(a.stdout, b.stdout) + changed(a.stderr, b.stderr) + changed(a.state, b.state)
		found = append(found, d)
		if trace != nil {
			fmt.Fprintf(trace, "    DIFFERENT: %s\n%s", strings.Join(d.kinds, ", "), indent(d.detail))
		}
		if a.state != b.state {
			break
		}
	}
	return found, commands, nil
}

// run executes a step in dir. Everything that could differ between two runs of
// the same version is fixed: the dates of the commits, the home and the editor.
func run(root, dir, cli, script string) result {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=" + cli + ":" + os.Getenv("PATH"),
		"HOME=" + root,
		"XDG_STATE_HOME=" + root + "/state",
		"GIT_AUTHOR_DATE=2026-01-02T03:04:05Z",
		"GIT_COMMITTER_DATE=2026-01-02T03:04:05Z",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_EDITOR=true",
		"LC_ALL=C.UTF-8",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	r := result{}
	if err := cmd.Run(); err != nil {
		r.code = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			r.code = exit.ExitCode()
		}
	}
	r.stdout, r.stderr = stdout.String(), stderr.String()
	return r
}

var (
	identifier = regexp.MustCompile(`[0-9a-f]{32,64}`)
	random     = []struct {
		pattern *regexp.Regexp
		to      string
	}{
		{regexp.MustCompile(`\b(review|finish|source)\.[A-Za-z0-9]{6,}/`), "$1.RANDOM/"},
		{regexp.MustCompile(`\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} UTC`), "NOW"},
		{regexp.MustCompile(`pid\t\d+`), "pid\tPID"},
	}
)

// hideRandom removes what is random by design. An identifier that both versions
// printed in the same step is a commit or a file, and stays: one that only
// one of them printed is a token of a session, or the name of something that
// contains one.
func hideRandom(a, b result) (result, result) {
	text := func(r result) string { return r.stdout + "\n" + r.stderr + "\n" + r.state }
	seen := func(r result) map[string]bool {
		set := map[string]bool{}
		for _, id := range identifier.FindAllString(text(r), -1) {
			set[id] = true
		}
		return set
	}
	inA, inB := seen(a), seen(b)
	clean := func(s string) string {
		lines := strings.Split(s, "\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "exact ") {
				continue
			}
			line = identifier.ReplaceAllStringFunc(line, func(id string) string {
				if inA[id] && inB[id] {
					return id
				}
				return "ID"
			})
			for _, r := range random {
				line = r.pattern.ReplaceAllString(line, r.to)
			}
			lines[i] = line
		}
		return strings.Join(lines, "\n")
	}
	for _, r := range []*result{&a, &b} {
		r.stdout, r.stderr = clean(r.stdout), clean(r.stderr)
		lines := strings.Split(clean(r.state), "\n")
		sort.Strings(lines)
		r.state = strings.Join(lines, "\n")
	}
	return a, b
}

// changed lists the lines that only one side has.
func changed(a, b string) string {
	if a == b {
		return ""
	}
	count := map[string]int{}
	for _, line := range strings.Split(a, "\n") {
		count[line]++
	}
	var added strings.Builder
	for _, line := range strings.Split(b, "\n") {
		if count[line] > 0 {
			count[line]--
		} else {
			added.WriteString("+ " + line + "\n")
		}
	}
	var out strings.Builder
	for _, line := range strings.Split(a, "\n") {
		if count[line] > 0 {
			count[line]--
			out.WriteString("- " + line + "\n")
		}
	}
	if out.Len()+added.Len() == 0 {
		return "  the same lines in another order\n"
	}
	return out.String() + added.String()
}

var (
	hash   = regexp.MustCompile(`\b[0-9a-f]{7,64}\b`)
	number = regexp.MustCompile(`\d+`)
	branch = regexp.MustCompile(`\b(review-fixes/|review/|origin/)?(feature/x|topic|develop)\b`)
)

// report groups the differences that say the same and shows one of each, with
// the seed that reproduces it. Those that change the state go first.
func report(all []difference) {
	type group struct {
		difference
		times int
	}
	groups := map[string]*group{}
	for _, d := range all {
		step := strings.TrimPrefix(d.step, "enter_review && ")
		key := strings.Join(d.kinds, ",") + "\n" + step + "\n" + d.detail
		key = branch.ReplaceAllString(number.ReplaceAllString(hash.ReplaceAllString(key, "H"), "N"), "B")
		if g := groups[key]; g == nil {
			groups[key] = &group{d, 1}
		} else {
			g.times++
			if d.seed < g.seed {
				g.difference = d
			}
		}
	}
	var sorted []*group
	for _, g := range groups {
		sorted = append(sorted, g)
	}
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if s, t := slices.Contains(a.kinds, "state"), slices.Contains(b.kinds, "state"); s != t {
			return s
		}
		if a.times != b.times {
			return a.times > b.times
		}
		return a.seed < b.seed
	})
	for _, g := range sorted {
		fmt.Printf("%d x  %s\n    %s\n    --seed %d, step %d\n%s\n", g.times, strings.Join(g.kinds, ", "), g.step, g.seed, g.index, indent(shorten(g.detail)))
	}
}

func shorten(s string) string {
	const limit = 16
	lines := strings.SplitAfter(s, "\n")
	if len(lines) <= limit+1 {
		return s
	}
	return strings.Join(lines[:limit], "") + fmt.Sprintf("  ... %d more lines\n", len(lines)-limit-1)
}

func indent(s string) string {
	if s == "" {
		return ""
	}
	return "    " + strings.ReplaceAll(strings.TrimSuffix(s, "\n"), "\n", "\n    ") + "\n"
}
