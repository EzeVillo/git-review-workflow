package ui

import (
	"testing"

	"github.com/EzeVillo/git-review-workflow/tui/internal/domain"
)

func TestActivityBusyStateBlocksStalePanelInteractions(t *testing.T) {
	panel := fixtureFor(domain.LayoutNoReview)
	m := Model{
		Panel:    panel,
		activity: activityState{active: true, blocksControls: true},
	}
	for _, key := range []string{"enter", "j", "n", "g"} {
		if got := ResolveKey(key, m); got.Kind != IntentNone {
			t.Errorf("busy activity resolved %q to %+v", key, got)
		}
	}
	if got := ResolveKey("r", m); got.Kind != IntentBoundAction || got.Action != "refresh" {
		t.Fatalf("refresh must remain available while busy, got %+v", got)
	}
	if got := ResolveKey(":", m); got.Kind != IntentOverlay || got.Overlay != "action_list" {
		t.Fatalf("action palette must remain available while busy, got %+v", got)
	}
	if got := ResolveKey("m", m); got.Kind != IntentToggle || got.Toggle != "mouse_reporting" {
		t.Fatalf("mouse toggle must remain available while busy, got %+v", got)
	}
	for _, item := range KeyBarFor(m.presentationPanel()) {
		if item.Key == "j" || item.Key == "k" || item.Key == "enter" {
			t.Errorf("busy key bar advertised disabled control key %q", item.Key)
		}
		if item.Key == "g" {
			t.Error("busy key bar advertised the disabled entry picker")
		}
	}
	review := fixtureFor(domain.LayoutReviewWalk)
	review.EntryPickerRows = domain.FooterField("1", "a.go", "a.go")
	busyReview := Model{Panel: review, activity: activityState{active: true, blocksControls: true}}
	if got := ResolveKey("g", busyReview); got.Kind != IntentNone {
		t.Fatalf("busy review resolved entry picker: %+v", got)
	}
	for _, item := range KeyBarFor(busyReview.presentationPanel()) {
		if item.Key == "g" {
			t.Error("busy review key bar advertised the disabled entry picker")
		}
	}
}

// T048's named gate: in finish-conflict, the cursor keys (n/p) are neither
// available nor shown — the bar reflects the situation, not a fixed set.
func TestFinishConflictHidesAndDisablesCursorKeys(t *testing.T) {
	m := domain.PanelModel{Situation: domain.SituationFinishConflict, Mode: domain.ModeWalk, FinishConflict: true}

	for _, key := range []string{"n", "p"} {
		intent := ResolveKey(key, Model{Panel: m})
		if intent.Kind == IntentCursorAction {
			t.Errorf("key %q must not resolve to a cursor action in finish-conflict, got %+v", key, intent)
		}
	}

	bar := KeyBarFor(m)
	for _, item := range bar {
		if item.Key == "n" || item.Key == "p" {
			t.Errorf("finish-conflict's key bar must not offer n/p, got %+v", bar)
		}
	}
}

// The mirror positive case: review-walk and review-step DO have a live
// cursor, so n/p both resolve and appear in the bar.
func TestReviewWalkAndStepExposeCursorKeys(t *testing.T) {
	for _, mode := range []domain.ReviewMode{domain.ModeWalk, domain.ModeStep} {
		m := domain.PanelModel{Situation: domain.SituationReview, Mode: mode}
		nextIntent := ResolveKey("n", Model{Panel: m})
		if nextIntent.Kind != IntentCursorAction || nextIntent.Action != "next" {
			t.Errorf("%s: key n = %+v, want IntentCursorAction/next", mode, nextIntent)
		}
		prevIntent := ResolveKey("p", Model{Panel: m})
		if prevIntent.Kind != IntentCursorAction || prevIntent.Action != "prev" {
			t.Errorf("%s: key p = %+v, want IntentCursorAction/prev", mode, prevIntent)
		}
		bar := KeyBarFor(m)
		sawN, sawP := false, false
		for _, item := range bar {
			if item.Key == "n" {
				sawN = true
			}
			if item.Key == "p" {
				sawP = true
			}
		}
		if !sawN || !sawP {
			t.Errorf("%s: key bar = %+v, want both n and p", mode, bar)
		}
	}
}

// review-whole has no cursor at all (no next/prev control, Layout[] is
// empty for it) — n/p must not resolve there either.
func TestReviewWholeHasNoCursorKeys(t *testing.T) {
	m := domain.PanelModel{Situation: domain.SituationReview, Mode: domain.ModeWhole}
	if intent := ResolveKey("n", Model{Panel: m}); intent.Kind == IntentCursorAction {
		t.Errorf("review-whole must not expose the cursor key, got %+v", intent)
	}
}

// FR-038: 'r' resolves to the bound refresh action in all eight situations.
func TestRefreshKeyResolvesInAllEightSituations(t *testing.T) {
	models := []domain.PanelModel{
		{Situation: domain.SituationCliMissing},
		{Situation: domain.SituationCliOutdated},
		{Situation: domain.SituationNoReview},
		{Situation: domain.SituationFinishPending},
		{Situation: domain.SituationReview, Mode: domain.ModeWhole},
		{Situation: domain.SituationFinishConflict},
		{Situation: domain.SituationOutOfRange},
		{Situation: domain.SituationError},
	}
	for _, m := range models {
		intent := ResolveKey("r", Model{Panel: m})
		if intent.Kind != IntentBoundAction || intent.Action != "refresh" {
			t.Errorf("%s: key r = %+v, want refresh", m.Situation, intent)
		}
		found := false
		for _, item := range KeyBarFor(m) {
			if item.Key == "r" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: key bar missing r/refresh", m.Situation)
		}
	}
}

func TestQuitKeysResolve(t *testing.T) {
	for _, key := range []string{"q", "ctrl+c"} {
		intent := ResolveKey(key, Model{})
		if intent.Kind != IntentQuit {
			t.Errorf("key %q = %+v, want IntentQuit", key, intent)
		}
	}
}

func TestMovementResolvesToFocusIntents(t *testing.T) {
	m := domain.PanelModel{Situation: domain.SituationNoReview, NoBaseConfigured: true}
	next := ResolveKey("j", Model{Panel: m})
	if next.Kind != IntentFocusMove || next.Movement != "focus_next_row" {
		t.Fatalf("j = %+v", next)
	}
	prev := ResolveKey("k", Model{Panel: m})
	if prev.Kind != IntentFocusMove || prev.Movement != "focus_prev_row" {
		t.Fatalf("k = %+v", prev)
	}
}

func TestMouseToggleResolves(t *testing.T) {
	intent := ResolveKey("m", Model{})
	if intent.Kind != IntentToggle || intent.Toggle != "mouse_reporting" {
		t.Fatalf("m = %+v, want IntentToggle/mouse_reporting", intent)
	}
}

func TestBusyPanelDisablesBodyControlsAndCursorKeys(t *testing.T) {
	panel := domain.PanelModel{
		Situation: domain.SituationReview,
		Mode:      domain.ModeWalk,
		WhyState:  domain.WhyPresent,
		Busy:      true,
	}
	for _, c := range ControlsFor(panel) {
		if c.Enabled {
			t.Fatalf("%s stayed enabled while busy", c.ID)
		}
	}
	if got := ResolveKey("n", Model{Panel: panel}); got.Kind != IntentNone {
		t.Fatalf("n resolved while busy: %+v", got)
	}
	if got := ResolveKey("r", Model{Panel: panel}); got.Kind != IntentBoundAction || got.Action != "refresh" {
		t.Fatalf("refresh must remain available while busy: %+v", got)
	}
}

// The movement labels say where the key actually goes: the bar once read
// "j:up k:down" while j moved the focus to the next row.
func TestKeyBarMovementLabelsMatchTheirMovement(t *testing.T) {
	want := map[string]string{"focus_next_row": "down", "focus_prev_row": "up"}
	seen := 0
	for _, item := range KeyBarFor(domain.PanelModel{Situation: domain.SituationReview, Mode: domain.ModeWalk}) {
		movement, ok := domain.MovementFor(item.Key)
		if !ok {
			continue
		}
		seen++
		if item.Label != want[movement] {
			t.Errorf("key %q runs %s but the bar labels it %q", item.Key, movement, item.Label)
		}
	}
	if seen != 2 {
		t.Errorf("key bar shows %d movement keys, want 2", seen)
	}
}
