// Command mutants checks that a Bats file and the Go tests that replace it notice
// the same mistakes. It breaks the CLI in one place at a time, among the lines that
// the Bats files run, and compares which tests of each suite fail. It exists for
// the migration and goes away with the last Bats file.
//
// Run it with tests/mutants/run-docker.sh.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type site struct {
	file       string
	line       int
	start, end int
	text, what string
}

var (
	count = flag.Int("count", 40, "how many mutants")
	seed  = flag.Int64("seed", 1, "which ones")
	run   = flag.String("run", ".", "the Go tests, as in go test -run")
	jobs  = flag.Int("jobs", 4, "mutants at the same time")
)

func main() {
	flag.Parse()
	files := flag.Args()
	must(os.MkdirAll("/m", 0o777))
	sh(".", "cp -R /repo/cli /repo/tests /m/ && mkdir -p /m/base/bin && cp -R /m/tests /m/base/")
	sh("/m/cli", "CGO_ENABLED=0 go build -buildvcs=false -cover -covermode=set -tags testhooks -o /m/base/bin/git-review .")
	sh("/m/tests/suite", "CGO_ENABLED=0 go test -c -o /m/suite.test .")

	must(os.MkdirAll("/m/cover", 0o777))
	bats, slow := runBats("/m/base", files, runtime.NumCPU(), 20*time.Minute, "GOCOVERDIR=/m/cover")
	goes, slowGo := runGo("/m/base", runtime.NumCPU(), 20*time.Minute, "GOCOVERDIR=/m/cover-go")
	fmt.Printf("without mutants: %d Bats tests in %s, %d Go tests in %s\n", len(bats), slow.Round(time.Second), len(goes), slowGo.Round(time.Second))
	for name, failed := range bats {
		if _, known := find(goes, name); !known {
			fmt.Printf("MISSING in Go: %s\n", name)
		}
		if failed {
			fmt.Printf("FAILS in Bats: %s\n", name)
		}
	}
	for name, failed := range goes {
		if failed {
			fmt.Printf("FAILS in Go: %s\n", name)
		}
	}
	sh("/m/cli", "go tool covdata textfmt -i=/m/cover -o /m/profile")
	sites := covered("/m/profile", collect("/m/cli"))
	rand.New(rand.NewSource(*seed)).Shuffle(len(sites), func(i, j int) { sites[i], sites[j] = sites[j], sites[i] })
	fmt.Printf("%d places to break\n", len(sites))
	sites = sites[:min(*count, len(sites))]

	var mu sync.Mutex
	var wg sync.WaitGroup
	caught, lost, silent := 0, 0, 0
	queue := make(chan int)
	perMutant := max(2, runtime.NumCPU()*3/2 / *jobs)
	for range *jobs {
		wg.Go(func() {
			for i := range queue {
				s := sites[i]
				dir := fmt.Sprintf("/m/%d", i)
				if err := build(dir, s); err != nil {
					continue
				}
				limit := 30*time.Second + 4*max(slow, slowGo)
				b, _ := runBats(dir, files, perMutant, limit)
				g, _ := runGo(dir, perMutant, limit)
				_ = os.RemoveAll(dir)
				var onlyBats, both []string
				for name := range bats {
					// A test that did not get to report failed.
					failedBats, okBats := b[name]
					failedGo, okGo := find(g, name)
					if !failedBats && okBats {
						continue
					}
					if failedGo || !okGo {
						both = append(both, name)
					} else {
						onlyBats = append(onlyBats, name)
					}
				}
				mu.Lock()
				switch {
				case len(onlyBats) > 0:
					lost++
					fmt.Printf("LOST  %s:%d %s: %s\n", s.file, s.line, s.what, s.text)
					slices.Sort(onlyBats)
					for _, name := range onlyBats {
						fmt.Printf("        only Bats fails: %s\n", name)
					}
				case len(both) > 0:
					caught++
				default:
					silent++
				}
				mu.Unlock()
			}
		})
	}
	for i := range sites {
		queue <- i
	}
	close(queue)
	wg.Wait()
	fmt.Printf("%d mutants noticed by both suites, %d by neither, %d with a test that only fails in Bats\n", caught, silent, lost)
	if lost > 0 {
		os.Exit(1)
	}
}

func build(dir string, s site) error {
	src := dir + "/cli"
	sh(".", "mkdir -p "+dir+"/bin && cp -R /m/cli "+src+" && cp -R /m/tests "+dir+"/")
	path := filepath.Join(src, s.file)
	body, err := os.ReadFile(path)
	must(err)
	must(os.WriteFile(path, []byte(string(body[:s.start])+s.text+string(body[s.end:])), 0o666))
	cmd := exec.Command("go", "build", "-buildvcs=false", "-tags", "testhooks", "-o", "../bin/git-review", ".")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	return cmd.Run()
}

// collect lists the changes that keep the code compiling, most of the time.
func collect(dir string) []site {
	var sites []site
	names, _ := filepath.Glob(dir + "/*.go")
	for _, name := range names {
		base := filepath.Base(name)
		if strings.HasSuffix(base, "_test.go") || strings.Contains(base, "_windows") || strings.HasPrefix(base, "inject") {
			continue
		}
		body, err := os.ReadFile(name)
		must(err)
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, body, 0)
		must(err)
		at := func(p token.Pos) int { return fset.Position(p).Offset }
		add := func(n ast.Node, from, to token.Pos, text, what string) {
			sites = append(sites, site{base, fset.Position(n.Pos()).Line, at(from), at(to), text, what})
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.IfStmt:
				add(n, n.Cond.Pos(), n.Cond.End(), "!("+string(body[at(n.Cond.Pos()):at(n.Cond.End())])+")", "negated condition")
			case *ast.BinaryExpr:
				if to, ok := map[token.Token]string{token.LAND: "||", token.LOR: "&&", token.EQL: "!=", token.NEQ: "==",
					token.LSS: "<=", token.LEQ: "<", token.GTR: ">=", token.GEQ: ">"}[n.Op]; ok {
					add(n, n.OpPos, n.OpPos+token.Pos(len(n.Op.String())), to, "instead of "+n.Op.String())
				}
			case *ast.ExprStmt:
				if _, ok := n.X.(*ast.CallExpr); ok {
					add(n, n.Pos(), n.End(), "_ = 0", "removed "+string(body[at(n.Pos()):at(n.End())]))
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && len(n.Value) > 12 && n.Value[0] == '"' {
					add(n, n.Pos()+1, n.Pos()+2, "Z", "changed the text "+n.Value)
				}
			}
			return true
		})
	}
	return sites
}

// covered keeps the sites inside the blocks that the profile says ran.
func covered(profile string, sites []site) []site {
	type span struct{ from, to int }
	ran := map[string][]span{}
	body, err := os.ReadFile(profile)
	must(err)
	row := regexp.MustCompile(`([^/]+\.go):(\d+)\.\d+,(\d+)\.\d+ \d+ (\d+)`)
	for _, m := range row.FindAllStringSubmatch(string(body), -1) {
		if m[4] != "0" {
			from, _ := strconv.Atoi(m[2])
			to, _ := strconv.Atoi(m[3])
			ran[m[1]] = append(ran[m[1]], span{from, to})
		}
	}
	return slices.DeleteFunc(sites, func(s site) bool {
		return !slices.ContainsFunc(ran[s.file], func(b span) bool { return b.from <= s.line && s.line <= b.to })
	})
}

// find looks for the Go tests of a Bats one. When it was split, theirs start with
// its name, and one that fails is enough.
func find(results map[string]bool, name string) (failed, known bool) {
	if failed, known = results[name]; known {
		return failed, known
	}
	for other, result := range results {
		if strings.HasPrefix(other, name) {
			failed, known = failed || result, true
		}
	}
	return failed, known
}

var notWord = regexp.MustCompile(`[^A-Za-z0-9]+`)

func key(name string) string { return notWord.ReplaceAllString(name, "_") }

// runBats returns whether each test failed.
func runBats(dir string, files []string, parallel int, limit time.Duration, env ...string) (map[string]bool, time.Duration) {
	start := time.Now()
	script := `cd "$0/tests" && printf '%s\n' "$@" | xargs -P ` + strconv.Itoa(parallel) +
		` -I{} sh -c 'bats --formatter tap "$1" >"$0/$1.tap" 2>&1 </dev/null' "$0" {}`
	cmd := exec.Command("timeout", append([]string{"-k", "5", fmt.Sprint(int(limit.Seconds())), "sh", "-c", script, dir}, files...)...)
	cmd.Env = append(os.Environ(), env...)
	_ = cmd.Run()
	results := map[string]bool{}
	row := regexp.MustCompile(`(?m)^(not )?ok \d+ (.*?)( # skip.*)?$`)
	for _, file := range files {
		body, _ := os.ReadFile(dir + "/" + file + ".tap")
		for _, m := range row.FindAllStringSubmatch(string(body), -1) {
			results[key(m[2])] = m[1] != ""
		}
	}
	return results, time.Since(start)
}

func runGo(dir string, parallel int, limit time.Duration, env ...string) (map[string]bool, time.Duration) {
	start := time.Now()
	must(os.MkdirAll("/m/cover-go", 0o777))
	cmd := exec.Command("timeout", "-k", "5", fmt.Sprint(int(limit.Seconds())), "/m/suite.test", "-test.v",
		"-test.parallel", strconv.Itoa(parallel), "-test.run", *run)
	cmd.Dir = dir + "/tests/suite"
	cmd.Env = append(append(os.Environ(), "GIT_REVIEW_BIN="+dir+"/bin"), env...)
	out, _ := cmd.CombinedOutput()
	results := map[string]bool{}
	row := regexp.MustCompile(`(?m)^ +--- (PASS|FAIL|SKIP): [^/ ]+/(\S+)`)
	for _, m := range row.FindAllStringSubmatch(string(out), -1) {
		results[key(m[2])] = m[1] == "FAIL"
	}
	return results, time.Since(start)
}

func sh(dir, script string) {
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n%s", script, out)
		os.Exit(1)
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
