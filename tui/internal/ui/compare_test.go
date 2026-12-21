package ui

import (
	"strings"
	"testing"

	"github.com/EzeVillo/git-review-workflow/tui/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
)

// A tag sits in the same list as the branches, apart from a branch that shares
// its name, and has no version to ask for.
func TestCompareListsTagsAndPicksThemWithoutAskingForAVersion(t *testing.T) {
	const sources = "compare-sources\t1\ncompare-source\tv1.0\tlocal\t-\trefs/heads/v1.0\r\ncompare-tag\tv1.10\trefs/tags/v1.10\r\ncompare-tag\tv1.0\trefs/tags/v1.0\n"
	target := compareTargetStep(sources, domain.StateToken{}).next
	var labels []string
	for _, item := range target.Items[1:] {
		labels = append(labels, item.Label)
	}
	if got := strings.Join(labels, "|"); got != "v1.0|v1.10 (tag)|v1.0 (tag)" {
		t.Fatalf("revisions = %q", got)
	}
	if versions := target.OnPick(target.Items[1].Value).next; versions.Title != "Which version of v1.0?" {
		t.Fatalf("a branch must still ask for its version, got %q", versions.Title)
	}
	base := target.OnPick(target.Items[3].Value).next
	if base.Title != domain.CompareBaseTitle || base.Notice != "Reviewing v1.0." {
		t.Fatalf("a tag must go straight to the second question: %+v", base)
	}
	if base.OnPick(base.Items[2].Value).probe == nil {
		t.Fatal("a tag must go straight to the comparison")
	}

	onlyTags := compareTargetStep("compare-tag\tv1.0\trefs/tags/v1.0\n", domain.StateToken{})
	if onlyTags.next == nil || len(onlyTags.next.Items) != 2 {
		t.Fatalf("a repository with only tags must list them: %+v", onlyTags)
	}
}

// TestBeginCompareReviewChainsToAConfirmWithTheRightArgv is T089's own
// gate for compareReview: two free-text questions (target, base), a fixed
// layout picker from the exact range offers, and
// the LAST step opens ConfirmMutation with the literal id "compareReview"
// (gate 2, T067/T085) rather than running the mutation directly the way
// startReview's own chain does.
func TestBeginCompareReviewChainsToAConfirmWithTheRightArgv(t *testing.T) {
	m := Model{Panel: domain.PanelModel{Situation: domain.SituationNoReview}}
	_, cmd := m.beginCompareReview()
	if cmd == nil {
		t.Fatal("beginCompareReview must query branch versions")
	}
	const sources = "compare-source\tfeature/x\tlocal\t-\trefs/heads/feature/x\ncompare-source\tfeature/x\tremote\torigin\tfetch:origin:feature/x\ncompare-source\tfeature/x\tcached\torigin\trefs/remotes/origin/feature/x"
	target := compareTargetStep(sources, currentStateToken(m.Panel)).next
	if target.Title != "What do you want to review?" || len(target.Items) != 2 || target.Items[1].Label != "feature/x" {
		t.Fatalf("unexpected first question: %+v", target)
	}
	versions := target.OnPick("feature/x").next
	if len(versions.Items) != 3 || versions.Items[1].Label != "Fetch from origin" {
		t.Fatalf("unexpected version picker: %+v", versions)
	}
	targetResult := versions.OnPick("refs/heads/feature/x")
	if targetResult.next == nil {
		t.Fatal("submitting the target revision must open the second question")
	}
	if targetResult.next.Title != "Compare against what?" {
		t.Fatalf("unexpected second question: %q", targetResult.next.Title)
	}
	if targetResult.next.Notice != "Reviewing feature/x." {
		t.Fatalf("target context lost: %q", targetResult.next.Notice)
	}
	baseResult := targetResult.next.OnPick("").nextPrompt.OnSubmit("develop")
	if baseResult.probe == nil {
		t.Fatal("submitting the base revision must query exact comparison offers")
	}
	cfg := domain.ConfigPorcelainResult{Offers: []domain.ReadingOffer{
		{ID: domain.OfferWalk, Rank: "recommended"},
		{ID: domain.OfferKeys, Rank: "available"},
		{ID: domain.OfferStep, Rank: "available"},
		{ID: domain.OfferWhole, Rank: "available"},
	}}
	offer := compareLayoutStep("develop", "feature/x", currentStateToken(m.Panel), cfg.Offers, "token")

	if offer.Notice != "Review feature/x against develop" {
		t.Fatalf("range summary lost: %q", offer.Notice)
	}
	if offer.Items[2].Detail != domain.CompareStepDetail {
		t.Fatal("step semantics must be visible")
	}
	stepResult := offer.OnPick("step")
	if stepResult.confirmNext == nil {
		t.Fatal("picking a layout must open the SAME confirm gate the body uses, not run directly")
	}
	if stepResult.done != nil {
		t.Fatal("compareReview must never run without going through ConfirmMutation first")
	}
	overlay := stepResult.confirmNext
	if overlay.ID != "compareReview" {
		t.Fatalf("confirm overlay id = %q, want compareReview", overlay.ID)
	}
	if overlay.Pending.action != "compareReview" {
		t.Fatalf("pending action = %q, want compareReview", overlay.Pending.action)
	}
	params := overlay.Pending.params
	if params.CompareLower != "develop" || params.CompareUpper != "feature/x" {
		t.Fatalf("params lower/upper = %q/%q, want develop/feature/x", params.CompareLower, params.CompareUpper)
	}
	if len(params.CompareLayout) != 2 || params.CompareLayout[0] != "--step" || params.CompareLayout[1] != "--prepared=token" {
		t.Fatalf("CompareLayout = %v", params.CompareLayout)
	}

	argv, ok := domain.BuildArgv("compareReview", params)
	if !ok {
		t.Fatal("BuildArgv(compareReview) must succeed")
	}
	wantArgs := []string{"--step", "--prepared=token", "--", "develop", "feature/x"}
	if argv.Verb != "compare" || len(argv.Args) != len(wantArgs) {
		t.Fatalf("argv = %+v, want verb=compare args=%v", argv, wantArgs)
	}
	for i, a := range wantArgs {
		if argv.Args[i] != a {
			t.Fatalf("argv.Args[%d] = %q, want %q (full: %v)", i, argv.Args[i], a, argv.Args)
		}
	}
}

// TestCompareLayoutFlagsMatchIntentToArgsVocabulary: the four layout flags
// compare uses are the exact same vocabulary IntentToArgs uses for start
// (research.md: "flags de layout" is shared), so a layout picked here never
// invents a flag the CLI does not already understand from `start`.
func TestCompareLayoutFlagsMatchIntentToArgsVocabulary(t *testing.T) {
	cases := map[string][]string{
		"walk":  nil,
		"keys":  {"--keys"},
		"step":  {"--step"},
		"whole": {"--no-walk"},
	}
	for layout, want := range cases {
		got := compareLayoutFlags(layout)
		if len(got) != len(want) {
			t.Fatalf("compareLayoutFlags(%q) = %v, want %v", layout, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("compareLayoutFlags(%q) = %v, want %v", layout, got, want)
			}
		}
	}
}

// TestTextPromptCancelClosesWithoutSubmitting mirrors every other overlay's
// own "closing it is the same as cancelling" shape.
func TestTextPromptCancelClosesWithoutSubmitting(t *testing.T) {
	called := false
	p := NewTextPrompt("t", "placeholder", func(string) selectResult {
		called = true
		return selectResult{}
	})
	m := Model{textPrompt: p}
	m2, _ := m.handleTextPromptKey(tea.KeyMsg{Type: tea.KeyEsc})
	got := m2.(Model)
	if got.textPrompt != nil {
		t.Fatal("esc must close the prompt")
	}
	if called {
		t.Fatal("esc must never call OnSubmit")
	}
}

// TestTextPromptEmptyValueDoesNotSubmit: Enter on an empty input is a
// no-op, not a submission with an empty string — compareReview has no
// sensible "" revision to send the CLI.
func TestTextPromptEmptyValueDoesNotSubmit(t *testing.T) {
	called := false
	p := NewTextPrompt("t", "placeholder", func(string) selectResult {
		called = true
		return selectResult{}
	})
	_, submitted, cancelled, _ := p.HandleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if submitted || cancelled || called {
		t.Fatalf("Enter on an empty input must be inert: submitted=%v cancelled=%v called=%v", submitted, cancelled, called)
	}
}

func TestComparisonOffersAndDraftContinuation(t *testing.T) {
	id := "compare/0123456789012345678901234567890123456789"
	row := "draft\t" + id + "\t/repo/.git/order.md\t2\t2\tcompare\tfull\tfresh"
	title := "draft-title\t" + id + "\tmain → release"
	cfg := domain.ParseConfigPorcelain(title + "\n" + row)
	if len(cfg.Drafts) != 1 || cfg.Drafts[0].Title != "main → release" || cfg.Drafts[0].Source != domain.DraftSourceCompare {
		t.Fatalf("draft context lost: %+v", cfg.Drafts)
	}
	panel := domain.PanelModel{Situation: domain.SituationNoReview, NoBaseConfigured: true, FreshDraftRows: domain.FooterField(id, "/draft.md", "compare", "full", "2", "2", "main → release")}
	haveStart, haveCompare := false, false
	for _, control := range ControlsFor(panel) {
		if control.ID == "startFromDraft" && control.Variant == id && control.Enabled {
			haveStart = true
		}
		if control.ID == "compareReview" && control.Enabled {
			haveCompare = true
		}
	}
	if !haveStart || !haveCompare {
		t.Fatalf("setup hides comparison continuation: %+v", ControlsFor(panel))
	}
	req := startFromDraftRequest(draftRowView{src: id, source: "compare", rrange: "full"}, "keys")
	if req.argv == nil || req.argv.Verb != "compare" || len(req.argv.Args) != 4 || req.argv.Args[0] != "--keys" || req.argv.Args[1] != "--draft" || req.argv.Args[3] != id {
		t.Fatalf("draft starts another review: %+v", req.argv)
	}
	offers := []domain.ReadingOffer{{ID: domain.OfferDraft, Rank: "available"}, {ID: domain.OfferWhole, Rank: "available"}}
	overlay := compareLayoutStep("a", "b", domain.StateToken{}, offers, "token")
	if len(overlay.Items) != 2 || overlay.Items[0].Value != "draft" || overlay.Items[1].Value != "whole" {
		t.Fatalf("invented unsupported layouts: %+v", overlay.Items)
	}
	result := overlay.OnPick("draft")
	if result.confirmNext != nil || result.done == nil || result.done.argv == nil || result.done.argv.Verb != "walkthrough" {
		t.Fatalf("draft must prepare reading order without a confirmation: %+v", result)
	}
	args := result.done.argv.Args
	if len(args) != 7 || args[2] != "--compare" || args[3] != "--prepared=token" || args[5] != "a" || args[6] != "b" {
		t.Fatalf("wrong range: %v", args)
	}
}
