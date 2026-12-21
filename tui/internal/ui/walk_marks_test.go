package ui

import (
	"strings"
	"testing"

	"github.com/EzeVillo/git-review-workflow/tui/internal/domain"
)

func walkFrame(t *testing.T, edit func(*domain.PanelModel)) string {
	t.Helper()
	m := fixtureFor(domain.LayoutReviewWalk)
	edit(&m)
	frame, _ := View(m, Viewport{Cols: 120, Rows: 40, Color: false})
	return frame
}

// A file the walkthrough leaves out is marked beside its path and says why
// it has no why, instead of the silence an ordinary entry without one gets.
func TestWalkMarksUncoveredEntry(t *testing.T) {
	frame := walkFrame(t, func(m *domain.PanelModel) {
		m.CurrentMark = domain.NotCoveredMark
		m.WhyState = domain.WhyAbsent
		m.Why = ""
	})
	for _, want := range []string{
		"Entry 3/7: src/core.ts  (not covered)",
		domain.UncoveredWhyNote,
	} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame does not show %q:\n%s", want, frame)
		}
	}
}

// An entry marked key carries the walkthrough's own word, and an ordinary
// one carries no mark at all.
func TestWalkMarksKeyEntryOnly(t *testing.T) {
	key := walkFrame(t, func(m *domain.PanelModel) { m.CurrentMark = domain.KeyMark })
	if !strings.Contains(key, "Entry 3/7: src/core.ts  (key)") {
		t.Fatalf("key entry is not marked:\n%s", key)
	}
	plain := walkFrame(t, func(*domain.PanelModel) {})
	if strings.Contains(plain, "(key)") || strings.Contains(plain, "(not covered)") || strings.Contains(plain, domain.UncoveredWhyNote) {
		t.Fatalf("an ordinary entry must carry no mark:\n%s", plain)
	}
}

// A keys-only walk says which order it is walking.
func TestWalkKeysOnlyNote(t *testing.T) {
	if frame := walkFrame(t, func(m *domain.PanelModel) { m.KeysOnly = true }); !strings.Contains(frame, domain.KeysOnlyNote) {
		t.Fatalf("keys-only walk does not say so:\n%s", frame)
	}
	if frame := walkFrame(t, func(*domain.PanelModel) {}); strings.Contains(frame, domain.KeysOnlyNote) {
		t.Fatalf("an ordinary walk must not claim keys-only:\n%s", frame)
	}
}

// The entry picker shows each entry's mark beside its path.
func TestEntryPickerShowsWalkMarks(t *testing.T) {
	panel := fixtureFor(domain.LayoutReviewWalk)
	panel.EntryPickerRows = strings.Join([]string{
		domain.FooterField("1", "src/a.ts", "src/a.ts", domain.KeyMark),
		domain.FooterField("2", "src/b.ts", "src/b.ts", ""),
		domain.FooterField("3", "src/c.ts", "src/c.ts", domain.NotCoveredMark),
	}, "\n")
	got := Model{Panel: panel}.openEntryPicker()
	if got.selectOverlay == nil {
		t.Fatal("picker did not open")
	}
	var labels []string
	for _, it := range got.selectOverlay.Items {
		labels = append(labels, it.Label)
	}
	want := []string{"src/a.ts  (key)", "src/b.ts", "src/c.ts  (not covered)"}
	if strings.Join(labels, "|") != strings.Join(want, "|") {
		t.Fatalf("picker labels = %q, want %q", labels, want)
	}
}
