package main

// steps.go: what a sequence can contain, and how one is built from its seed. The
// commands that are not `git` are functions of steps.sh.

import (
	"math/rand"
	"strconv"
	"strings"
)

// choice is a step with how often it comes up among its neighbours. A # in it is
// replaced by the position of the step, to tell one push from the next.
type choice struct {
	weight int
	step   string
}

var opens = []choice{
	{6, "git review start feature/x"},
	{3, "git review start --offline feature/x"},
	{4, "git review start --step feature/x"},
	{3, "git review start --no-walk feature/x"},
	{1, "git review start --keys feature/x"},
	{2, "git review start --local feature/x"},
	{3, "git review start --delta feature/x"},
	{1, "git review start --delta --step topic"},
	{2, "git review start --from origin/feature/x~1 feature/x"},
	{2, "git review start --from origin/feature/x~2 --step feature/x"},
	{1, "git review start --from-draft -- feature/x"},
	{2, "git review start topic"},
	{1, "git review start --offline --step topic"},
	{1, "git review start"},
	{1, "git review start missing"},
	{1, "git review start feature/x missing"},
	{2, "git review compare develop origin/feature/x"},
	{1, "git review compare --step develop topic"},
	{1, "git review compare --no-walk origin/develop origin/topic"},
}

var isolated = []choice{
	{3, "git review start --isolated feature/x"},
	{2, "git review start --isolated --step feature/x"},
	{1, "git review start --isolated --no-walk feature/x"},
	{1, "git review start --isolated --offline feature/x"},
	{1, "git review start --isolated --delta feature/x"},
}

// reads go inside a review and leave the code alone.
var reads = []choice{
	{5, "git review next"},
	{3, "git review prev"},
	{3, "git review next --porcelain"},
	{3, "guarded next --porcelain"},
	{2, "guarded prev --porcelain"},
	{2, "git review status"},
	{3, "git review status --porcelain"},
	{1, "git review status --why app.txt"},
	{3, "git review preview"},
	{1, "git review preview --stat"},
	{1, "git review list"},
	{2, "git review list --porcelain"},
	{1, "git review config --porcelain feature/x"},
	{1, "git review walkthrough draft"},
	{3, "git review comments add --document local --text 'local note'"},
	{3, "git review comments add --document shared --text 'shared note'"},
	{2, "git review comments add --document shared --path app.txt --side head --start-line 3 --end-line 3 --start-column 1 --end-column 3 --text 'located note'"},
	{1, "git review comments delete --document shared --entry 1"},
	{1, "git review comments delete --document local"},
	{1, "git review comments renumber --document shared"},
	{2, "git review comments status --porcelain"},
	{1, "git review comments entries --document shared --porcelain"},
	{1, "git review comments diff --document shared --entry 1"},
	{1, "git review comments paths --porcelain"},
}

var edits = []choice{
	{6, "sed -i '5s/.*/my fix/' app.txt"},
	{3, "sed -i '3s/.*/fix over the pr/' app.txt"},
	{3, "echo extra >>src/new.go"},
	{3, "echo new >added.txt"},
	{1, "echo new >'with space é.txt'"},
	{2, "rm -f src/new.go"},
	{1, "chmod +x app.txt"},
	{1, "printf 'a\\0z' >bin.dat"},
	{1, "echo noise >noise.log"},
	{1, "git mv app.txt renamed.txt"},
	{3, "git add -A"},
	{1, "git add app.txt"},
	{1, "git reset -q"},
	{1, "git checkout -q -- ."},
	{1, "git commit -qam 'commit by hand'"},
}

var finishes = []choice{
	{5, "git review finish"},
	{3, "git review finish --onto-source"},
	{3, "git review finish --update-source"},
	{2, "guarded finish"},
	{2, "git review finish --workspace ../output"},
	{1, "git review finish --destinations --porcelain"},
}

var afterFinish = []choice{
	{4, "git review finish --abort"},
	{3, "git review finish --abort --force"},
	{1, "git review finish --resume"},
	{2, "git review clean"},
	{3, "git review clean --keep-fixes feature/x"},
	{1, "git review clean --fixes-only"},
	{2, "git commit -q -m fixes"},
	{2, "sed -i '7s/.*/another/' app.txt"},
	{2, "git switch -q develop"},
	{1, "git switch -q feature/x"},
	{1, "git stash -q"},
	{1, "git review list --porcelain"},
	{1, "git review status --porcelain"},
	{1, "git review comments status --porcelain"},
}

var whileSaved = []choice{
	{8, "git review continue"},
	{2, "git review continue --porcelain feature/x"},
	{2, "git review start feature/x"},
	{1, "git review start topic"},
	{1, "git review forget --saved feature/x"},
	{2, "elsewhere pr_commit #"},
	{1, "elsewhere pr_rewrite #"},
	{1, "git review list"},
	{1, "git review clean"},
	{1, "git switch -q feature/x"},
	{1, "echo dirty >>app.txt"},
	{1, "git review walkthrough draft feature/x"},
}

// anywhere breaks the order that somebody would expect.
var anywhere = []choice{
	{3, "git switch -q develop"},
	{2, "git switch -q feature/x"},
	{3, "git switch -q review/feature/x"},
	{2, "git switch -q review-fixes/feature/x"},
	{1, "git switch -q --detach"},
	{1, "git branch -D review/feature/x"},
	{1, "git branch -D feature/x"},
	{1, "git tag feature/x develop"},
	{1, "git config --unset branch.review/feature/x.reviewtip"},
	{1, "git config reviewworkflow.advice false"},
	{3, "elsewhere pr_commit #"},
	{1, "elsewhere pr_rewrite #"},
	{2, "elsewhere base_commit #"},
	{1, "git review abort"},
	{1, "git review save"},
	{1, "git review continue"},
	{1, "git review config"},
	{1, "git review config --porcelain --delta feature/x"},
	{1, "git review config --porcelain --compare develop origin/feature/x"},
	{1, "git review forget --delta feature/x"},
	{1, "git review forget --delta --all"},
	{1, "git review forget --delta --stale"},
	{1, "git review forget --saved --all --dry-run"},
	{1, "git review forget --draft feature/x"},
	{1, "git review forget --draft --reviewed"},
	{1, "git review walkthrough draft --delta feature/x"},
	{1, "git review walkthrough draft --force feature/x"},
	{1, "git review walkthrough draft --stdout topic"},
	{1, "git review walkthrough init"},
	{1, "git review walkthrough build --check"},
}

type sequence struct {
	*rand.Rand
	steps []string
}

func (s *sequence) add(step string) {
	s.steps = append(s.steps, strings.ReplaceAll(step, "#", strconv.Itoa(len(s.steps))))
}

func (s *sequence) pick(list []choice) string {
	total := 0
	for _, c := range list {
		total += c.weight
	}
	n := s.Intn(total)
	for _, c := range list {
		if n -= c.weight; n < 0 {
			return c.step
		}
	}
	panic("unreachable")
}

// work reads and edits inside the review. where is the prefix that enters it.
func (s *sequence) work(where string) {
	for n := s.Intn(7); n >= 0; n-- {
		if s.Intn(2) == 0 {
			s.add(where + s.pick(reads))
		} else {
			s.add(where + s.pick(edits))
		}
	}
}

func (s *sequence) surprise() {
	if s.Intn(100) < 12 {
		s.add(s.pick(anywhere))
	}
}

// buildSequence chains whole reviews, from start to what comes after finish, with
// a surprise now and then. The same seed always gives the same steps.
func buildSequence(seed int64, length int) []string {
	s := &sequence{Rand: rand.New(rand.NewSource(seed))}
	for len(s.steps) < length {
		if s.Intn(10) == 0 {
			s.add("git review walkthrough draft feature/x && git review walkthrough draft --build feature/x")
		}
		if len(s.steps) > 0 && s.Intn(3) > 0 {
			s.add("fresh && git switch -q develop")
			if s.Intn(4) == 0 {
				s.add("git review clean")
			}
			if s.Intn(5) == 0 {
				s.add("elsewhere pr_commit #")
			}
		}
		where := ""
		if s.Intn(4) == 0 {
			where = "enter_review && "
			s.add(s.pick(isolated))
		} else {
			s.add(s.pick(opens))
		}
		s.surprise()
		s.work(where)
		s.surprise()
		switch n := s.Intn(10); {
		case n < 4:
			s.add(where + "git review save")
			for n := s.Intn(3); n >= 0; n-- {
				s.add(s.pick(whileSaved))
			}
		case n == 9:
			s.add(where + "git review abort")
			continue
		}
		s.add(where + s.pick(finishes))
		s.surprise()
		for n := s.Intn(4); n >= 0; n-- {
			s.add(where + s.pick(afterFinish))
		}
	}
	return s.steps[:length]
}
