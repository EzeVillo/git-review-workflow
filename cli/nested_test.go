package main

import (
	"slices"
	"testing"
)

// A repository can be below an ignored directory, where Git stops listing, or
// inside one that this repository also tracks.
func TestScanRepoFindsRepositoriesBelowOtherDirectories(t *testing.T) {
	work := testRepo(t)
	writeTestFile(t, ".git/info/exclude", "ignored/\n")
	writeTestFile(t, "ignored/plain/file", "x\n")
	runTestGit(t, "init", "--quiet", "ignored/deep/dir with space")
	writeTestFile(t, "ignored/deep/dir with space/notes", "local work\n")
	writeTestFile(t, "tracked/parent.txt", "parent file\n")
	runTestGit(t, "init", "--quiet", "tracked/kept")
	writeTestFile(t, "tracked/kept/notes", "local work\n")
	runTestGit(t, "add", "tracked/parent.txt")

	scan, err := scanRepo("", work)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, repo := range scan.nested {
		found = append(found, repo.path)
	}
	slices.Sort(found)
	if want := []string{"ignored/deep/dir with space", "tracked/kept"}; !slices.Equal(found, want) {
		t.Errorf("nested = %q; want %q", found, want)
	}
}
