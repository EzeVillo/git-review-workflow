package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The entry's path counts from the repository root. Handed to $EDITOR as is
// from a subfolder, it names a file that does not exist, and most editors
// open that as a new empty one.
func TestOpenEntryFindsTheFileFromASubfolder(t *testing.T) {
	editor := "true"
	if runtime.GOOS == "windows" {
		editor = "cmd"
	}
	t.Setenv("EDITOR", editor)
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	for _, name := range []string{"src", "docs"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	entry := filepath.Join(root, "src", "a.go")
	if err := os.WriteFile(entry, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(entry)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(root, "docs"))

	panel := reviewPanel()
	panel.CurrentPath.Display = "src/a.go"
	_, cmd := Model{Panel: panel}.beginOpenEntry()
	if cmd == nil {
		t.Fatal("openEntry must resolve the entry outside Update")
	}
	msg, ok := cmd().(entryOpenMsg)
	if !ok || !msg.ok {
		t.Fatalf("openEntry did not build an editor command: %+v", msg)
	}
	opened := msg.cmd.Args[len(msg.cmd.Args)-1]
	got, err := os.Stat(opened)
	if err != nil || !os.SameFile(got, want) {
		t.Fatalf("the editor gets %q from docs/, which is not the entry (%v)", opened, err)
	}
}

func TestOpenEntryWithoutEditorSaysSo(t *testing.T) {
	t.Setenv("EDITOR", "")
	panel := reviewPanel()
	panel.CurrentPath.Display = "src/a.go"
	m := Model{Viewport: Viewport{Cols: 80, Rows: 24}, Panel: panel}
	m, cmd := m.beginOpenEntry()
	updated, child := m.Update(cmd())
	if child != nil {
		t.Fatal("missing editor must not dispatch a child")
	}
	if view := updated.(Model).View(); !strings.Contains(view, "No editor is configured") {
		t.Fatalf("missing-editor feedback is not visible:\n%s", view)
	}
}
