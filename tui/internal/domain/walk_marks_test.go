package domain

import "testing"

func walkStatus(t *testing.T, porcelain string) PanelModel {
	t.Helper()
	status, ok := ParsePorcelain(porcelain)
	if !ok {
		t.Fatalf("porcelain must parse:\n%s", porcelain)
	}
	return Project(ProjectInput{Situation: SituationReview, Status: status, HasStatus: true})
}

// The entry under the cursor carries the badge the other clients draw beside
// it: not covered for a file the walkthrough leaves out, key for an entry
// marked key, nothing for an ordinary annotated one.
func TestProjectWalkCurrentMark(t *testing.T) {
	const entries = "entry\t1\tsrc/a.ts\t1\t1\n" +
		"entry\t2\tsrc/b.ts\t0\t1\n" +
		"entry\t3\tsrc/c.ts\t0\t0\n"
	for _, tc := range []struct {
		name, state, want string
	}{
		{"key", "state\treview/x\tx\tabc\twalk\tapplied\t1\t3\t3\tsrc/a.ts\t1\n", KeyMark},
		{"annotated", "state\treview/x\tx\tabc\twalk\tapplied\t2\t3\t3\tsrc/b.ts\t0\n", ""},
		{"not covered", "state\treview/x\tx\tabc\twalk\tapplied\t3\t3\t3\tsrc/c.ts\t0\n", NotCoveredMark},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := walkStatus(t, tc.state+entries).CurrentMark; got != tc.want {
				t.Fatalf("CurrentMark = %q, want %q", got, tc.want)
			}
		})
	}
}

// Only an explicit "0" marks a file as not covered: an entry record without
// the annotated field must not turn every entry of the review into one.
func TestProjectWalkMarkNeedsExplicitUncovered(t *testing.T) {
	m := walkStatus(t, "state\treview/x\tx\tabc\twalk\tapplied\t1\t1\t1\tsrc/a.ts\t0\n"+
		"entry\t1\tsrc/a.ts\t0\n")
	if m.CurrentMark != "" {
		t.Fatalf("CurrentMark = %q, want none for a record with no annotated field", m.CurrentMark)
	}
	if row := FooterRows(m.EntryPickerRows)[0]; row[3] != "" {
		t.Fatalf("picker mark = %q, want none", row[3])
	}
}

// Keys-only travels from the `keys` record to the panel.
func TestProjectWalkKeysOnly(t *testing.T) {
	m := walkStatus(t, "state\treview/x\tx\tabc\twalk\tapplied\t1\t1\t1\tsrc/a.ts\t1\n"+
		"keys\n"+
		"entry\t1\tsrc/a.ts\t1\t1\n")
	if !m.KeysOnly {
		t.Fatal("a `keys` record must set KeysOnly")
	}
}

// The picker marks each entry the same way, so the files the walkthrough
// leaves out can be told apart before picking one.
func TestProjectEntryPickerRowsCarryWalkMarks(t *testing.T) {
	m := walkStatus(t, readFixture("walk-basic.txt"))
	var marks []string
	for _, row := range FooterRows(m.EntryPickerRows) {
		marks = append(marks, row[3])
	}
	want := []string{"", KeyMark, NotCoveredMark}
	if len(marks) != len(want) {
		t.Fatalf("marks = %q, want %q", marks, want)
	}
	for i := range want {
		if marks[i] != want[i] {
			t.Fatalf("marks = %q, want %q", marks, want)
		}
	}
}

// Step mode has no walkthrough, so its picker rows never carry a mark.
func TestProjectEntryPickerRowsStepHasNoMarks(t *testing.T) {
	m := walkStatus(t, readFixture("step-non-ascii.txt"))
	for _, row := range FooterRows(m.EntryPickerRows) {
		if row[3] != "" {
			t.Fatalf("step picker row %q carries a mark", row)
		}
	}
}
