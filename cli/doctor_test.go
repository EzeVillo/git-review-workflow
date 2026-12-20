package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorReportOneCopyThatIsThisBinary(t *testing.T) {
	text, ok := doctorReport("/x/git-review", []foundCopy{{path: "/x/git-review", version: cliVersion, self: true}}, "linux")
	if !ok {
		t.Fatalf("one copy that is this binary must be ok:\n%s", text)
	}
	if !strings.Contains(text, "it is the only copy on the PATH") || strings.Contains(text, "warning:") {
		t.Errorf("unexpected report:\n%s", text)
	}
}

func TestDoctorReportAnotherCopyRunsFirst(t *testing.T) {
	copies := []foundCopy{
		{path: "/old/git-review", version: "0.9.0", channel: "installer"},
		{path: "/npm/git-review", version: cliVersion, channel: "npm", self: true},
	}
	text, ok := doctorReport("/npm/pkg/binaries/linux-amd64", copies, "linux")
	if ok {
		t.Fatal("another copy first must not be ok")
	}
	for _, want := range []string{
		"warning: git review runs /old/git-review (0.9.0, installer), not this binary.",
		"updating one install does not update the others",
		"To keep only /npm/git-review, remove the others:",
		"  " + uninstallSh,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("report misses %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "npm uninstall") {
		t.Errorf("the copy to keep must not be removed:\n%s", text)
	}
}

func TestDoctorReportShadowedCopy(t *testing.T) {
	copies := []foundCopy{
		{path: `C:\u\.local\bin\git-review.exe`, version: cliVersion, channel: "installer", self: true},
		{path: `C:\u\AppData\Roaming\npm\git-review`, version: "0.11.0", channel: "npm"},
	}
	text, ok := doctorReport(`C:\u\.local\bin\git-review.exe`, copies, "windows")
	if ok {
		t.Fatal("a shadowed copy must not be ok")
	}
	if strings.Contains(text, "not this binary") {
		t.Errorf("this binary runs:\n%s", text)
	}
	if !strings.Contains(text, "  npm uninstall -g git-review-workflow\n") {
		t.Errorf("report must say how to remove the npm copy:\n%s", text)
	}
}

func TestDoctorReportNoCopyOnPath(t *testing.T) {
	text, ok := doctorReport("/x/git-review", nil, "linux")
	if ok || !strings.Contains(text, "git finds no git-review on the PATH") {
		t.Errorf("unexpected report (ok %v):\n%s", ok, text)
	}
}

func TestDoctorReportOnlyAnotherCopy(t *testing.T) {
	copies := []foundCopy{{path: "/other/git-review", channel: ""}}
	text, ok := doctorReport("/tmp/git-review", copies, "linux")
	if ok {
		t.Fatal("another copy must not be ok")
	}
	if !strings.Contains(text, "(version unknown), not this binary.") ||
		!strings.Contains(text, "Put the folder of this binary before it on your PATH.") {
		t.Errorf("unexpected report:\n%s", text)
	}
}

func TestRemoveHintPerChannel(t *testing.T) {
	for _, c := range []struct {
		channel, goos, want string
	}{
		{"npm", "linux", "npm uninstall -g git-review-workflow"},
		{"Homebrew", "darwin", "brew uninstall git-review-workflow"},
		{"installer", "windows", uninstallPS1},
		{"installer", "linux", uninstallSh},
		{"", "linux", "delete /opt/x/git-review"},
	} {
		if got := removeHint(foundCopy{path: "/opt/x/git-review", channel: c.channel}, c.goos); got != c.want {
			t.Errorf("removeHint(%q, %s) = %q; want %q", c.channel, c.goos, got, c.want)
		}
	}
}

// The Windows npm layout: a shim beside node_modules. It is plain files, so it
// is built the same on every system.
func TestNpmShimRunsTheBinaryOfItsPackage(t *testing.T) {
	prefix := t.TempDir()
	shim := filepath.Join(prefix, "git-review")
	write(t, shim, "#!/bin/sh\n")
	pkg := filepath.Join(prefix, "node_modules", "git-review-workflow", "npm")
	write(t, filepath.Join(pkg, "git-review"), "#!/usr/bin/env sh\n")
	self := filepath.Join(pkg, "binaries", "linux-amd64")
	write(t, self, "")
	if ch := copyChannel(shim, ""); ch != "npm" {
		t.Errorf("channel = %q; want npm", ch)
	}
	if !runsSelf(shim, self) {
		t.Error("the shim of the package must count as this binary")
	}
	other := filepath.Join(t.TempDir(), "git-review")
	write(t, other, "")
	if runsSelf(shim, other) {
		t.Error("the shim must not count as a binary of another package")
	}
}

func TestInstallerChannelIsTheLocalBinOfHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	p := filepath.Join(home, ".local", "bin", "git-review")
	write(t, p, "")
	if ch := copyChannel(p, ""); ch != "installer" {
		t.Errorf("channel = %q; want installer", ch)
	}
	elsewhere := filepath.Join(t.TempDir(), "git-review")
	write(t, elsewhere, "")
	if ch := copyChannel(elsewhere, ""); ch != "" {
		t.Errorf("channel = %q; want none", ch)
	}
}

func TestSearchDirsKeepsGitOrderOnce(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	sep := string(os.PathListSeparator)
	got := searchDirs(b, a+sep+""+sep+b+sep+filepath.Join(a, "missing")+sep+a)
	if len(got) != 2 || got[0] != b || got[1] != a {
		t.Errorf("searchDirs = %q; want [%s %s]", got, b, a)
	}
}
