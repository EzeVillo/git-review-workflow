package main

import (
	"strings"
	"testing"
)

// La metadata de una review son datos: lo que git config devuelve es lo que se
// lee, sin interpretar nada, y vacío no es lo mismo que ausente.
func TestLoadConfigKeepsValuesAsGitReturnsThem(t *testing.T) {
	testRepo(t)
	values := map[string]string{
		"ordinary":    "feature/spaces % $() `literal` \"quoted\"",
		"unicode":     "  último 漢字  ",
		"control":     "line\n\tcarriage\rback\\slash\x01\x7f\n\nEND",
		"shellsyntax": "$(touch injected); `touch injected`; __review_config_end__",
		"trailing":    "two newlines\n\n",
		"empty":       "",
	}
	for name, value := range values {
		runTestGit(t, "config", "branch.review/feature/x.review"+name, value)
	}
	runTestGit(t, "config", "branch.other.remote", "origin")
	narrow, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	wide, extra, err := loadConfigWith(`^branch\..*`)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range values {
		key := "branch.review/feature/x.review" + name
		// Como una sustitución de comandos: sin los saltos de línea finales.
		want := strings.TrimRight(value, "\n")
		for kind, cfg := range map[string]*config{"loadConfig": narrow, "loadConfigWith": wide} {
			got, ok := cfg.lookup(key)
			if !ok || got != want {
				t.Errorf("%s(%s) = %q, %v; want %q", kind, name, got, ok, want)
			}
		}
	}
	if _, ok := narrow.lookup("branch.review/feature/x.reviewmissing"); ok {
		t.Error("a missing key was found")
	}
	if extra["branch.other.remote"] != "origin" {
		t.Errorf("extra = %q", extra)
	}
	// El guard de los comentarios se calcula sobre estos registros.
	if strings.Join(narrow.records, "\n") != strings.Join(wide.records, "\n") {
		t.Error("both readers must hash the same records")
	}
}

func TestLoadConfigTakesTheLastValueAcrossFiles(t *testing.T) {
	work := testRepo(t)
	key := "branch.review/feature.reviewsource"
	runTestGit(t, "config", "--global", key, "global")
	runTestGit(t, "config", "--file", work+"/included", key, "included")
	runTestGit(t, "config", "--global", "include.path", work+"/included")
	for _, want := range []string{"included", "local", "second"} {
		if want != "included" {
			runTestGit(t, "config", "--add", key, want)
		}
		cfg, err := loadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.get(key); got != want {
			t.Errorf("get = %q; want %q", got, want)
		}
	}
}

// El registro que hashea el guard: cada byte del valor en octal.
func TestConfigRecordsEscapeEveryByte(t *testing.T) {
	c := &config{values: map[string]string{}}
	c.add("branch.x.reviewsource", []byte("ñ\t\\"))
	if want := "branch.x.reviewsource\t\\0303\\0261\\0011\\0134"; c.records[0] != want {
		t.Errorf("record = %q; want %q", c.records[0], want)
	}
}
