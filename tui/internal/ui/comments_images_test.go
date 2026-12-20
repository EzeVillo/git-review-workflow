package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/EzeVillo/git-review-workflow/tui/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
)

func TestCommentsFormAttachesImagesByPath(t *testing.T) {
	dir := t.TempDir()
	image := filepath.Join(dir, "capture one.png")
	if err := os.WriteFile(image, []byte("\x89PNG\r\n\x1a\npixels"), 0o600); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(dir, "notes.png")
	if err := os.WriteFile(notes, []byte("plain text"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newCommentsForm("g", "", []string{"local"})
	if f.fields() != 9 {
		t.Fatalf("without the capability the form keeps its nine stops, got %d", f.fields())
	}
	f.Attach = true
	if f.fields() != 10 || f.valid() {
		t.Fatalf("an empty form with the capability: stops %d, valid %v", f.fields(), f.valid())
	}
	f.Image.SetValue(notes)
	f.attachTyped()
	if len(f.Images) != 0 || f.Error != domain.CommentsImageUnsupported {
		t.Fatalf("a file that is not an image is refused: %v %q", f.Images, f.Error)
	}
	// A terminal that receives a dropped file types its path quoted.
	f.Image.SetValue("'" + image + "'")
	f.attachTyped()
	if len(f.Images) != 1 || f.Images[0] != image || f.Error != "" || f.Image.Value() != "" {
		t.Fatalf("the quoted path is attached: %v %q %q", f.Images, f.Error, f.Image.Value())
	}
	if !f.valid() {
		t.Fatal("an image alone is enough to save")
	}
}

func TestCommentsFormBackspaceOnAnEmptyPathRemovesTheLastImage(t *testing.T) {
	m := Model{}
	m.commentsForm = newCommentsForm("g", "", []string{"local"})
	m.commentsForm.Attach = true
	m.commentsForm.Images = []string{"a.png", "b.png"}
	m.commentsForm.Focus = 9
	m, _ = m.handleCommentsKey(tea.KeyMsg{Type: tea.KeyBackspace})
	if got := m.commentsForm.Images; len(got) != 1 || got[0] != "a.png" {
		t.Fatalf("backspace removes the last image, got %v", got)
	}
}
