package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The view of an isolated fetch has to answer like the repository: the same
// values, in the same order and, for Git, with the same scopes.
func TestFetchViewKeepsTheEffectiveConfig(t *testing.T) {
	work := testRepo(t)
	outside := filepath.ToSlash(t.TempDir())
	gitdir := filepath.ToSlash(realPath(filepath.Join(work, ".git")))
	fragment, after := outside+"/fragment", outside+"/after"
	runTestGit(t, "config", "--file", fragment, "--add", "audit.order", "included")
	runTestGit(t, "config", "--file", fragment, "--add", "audit.order", "")
	runTestGit(t, "config", "--file", fragment, "audit.bytes", "line one\nline two\t\"quoted\" \\end ; # ñ ")
	runTestGit(t, "config", "--file", after, "audit.order", "after")
	runTestGit(t, "config", "--global", "audit.order", "before")
	runTestGit(t, "config", "--global", "includeIf.gitdir:"+gitdir+".path", fragment)
	runTestGit(t, "config", "--global", "--add", "include.path", after)
	runTestGit(t, "config", "--add", "audit.order", "local")
	runTestGit(t, "config", "extensions.worktreeConfig", "true")
	runTestGit(t, "config", "--worktree", "audit.order", "worktree")
	for key, value := range map[string]string{
		"GIT_CONFIG_COUNT": "2",
		"GIT_CONFIG_KEY_0": "audit.order", "GIT_CONFIG_VALUE_0": "environment",
		"GIT_CONFIG_KEY_1": "includeIf.gitdir:" + gitdir + ".path", "GIT_CONFIG_VALUE_1": fragment,
	} {
		t.Setenv(key, value)
	}
	if !supportsGlobalFile(t.TempDir()) {
		t.Skip("this Git has no GIT_CONFIG_GLOBAL")
	}

	query := []string{"config", "--show-scope", "--null", "--get-regexp", `^audit\.`}
	want := runTestGit(t, query...)
	v, held, err := openView()
	if err != nil {
		t.Fatal(err)
	}
	defer held.run()
	got, err := v.git(query...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	if string(got) != want {
		t.Errorf("view:\n%q\nrepository:\n%q", got, want)
	}
}

// A Git older than 2.32 reads the global files itself, at the view.
func TestConfigAroundTheGlobalFiles(t *testing.T) {
	work := testRepo(t)
	gitdir := filepath.ToSlash(realPath(filepath.Join(work, ".git")))
	dir := filepath.ToSlash(t.TempDir())
	fragment, options, after := dir+"/fragment", dir+"/options", dir+"/after"
	view := dir + "/view.git"
	runTestGit(t, "init", "--quiet", "--bare", view)
	condition := "includeIf.gitdir:" + gitdir + ".path"
	runTestGit(t, "config", "--global", "audit.order", "global")
	runTestGit(t, "config", "--global", "user.name", "always")
	runTestGit(t, "config", "--global", condition, fragment)
	runTestGit(t, "config", "--file", fragment, "audit.order", "conditional")
	runTestGit(t, "config", "--file", fragment, "user.name", "at work")
	runTestGit(t, "config", "audit.order", "local")
	runTestGit(t, "config", "--file", options, "audit.order", "conditional option")
	for key, value := range map[string]string{
		"GIT_CONFIG_COUNT": "2",
		"GIT_CONFIG_KEY_0": "audit.order", "GIT_CONFIG_VALUE_0": "option",
		"GIT_CONFIG_KEY_1": condition, "GIT_CONFIG_VALUE_1": options,
	} {
		t.Setenv(key, value)
	}
	around := func() bool {
		t.Helper()
		vc, err := readViewConfig(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		local, command, ok := vc.aroundGlobals(view)
		if !ok {
			return false
		}
		if err := os.WriteFile(view+"/config", []byte(local), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+"/command", []byte(command), 0o666); err != nil {
			t.Fatal(err)
		}
		return true
	}
	if !around() {
		t.Skip("this Git has no GIT_CONFIG_COUNT")
	}
	for _, key := range []string{"audit.order", "user.name"} {
		want := runTestGit(t, "config", "--get-all", key)
		got := runTestGit(t, "--git-dir="+view, "-c", "include.path="+dir+"/command", "config", "--get-all", key)
		if key == "user.name" {
			want, got = runTestGit(t, "config", key), runTestGit(t, "--git-dir="+view, "config", key)
		}
		if got != want {
			t.Errorf("%s in the view: %q, in the repository: %q", key, got, want)
		}
	}
	// Nothing can go between two values of the global files.
	runTestGit(t, "config", "--file", after, "audit.order", "later")
	runTestGit(t, "config", "--global", "include.path", after)
	if around() {
		t.Error("a value between two global ones was accepted")
	}
}
