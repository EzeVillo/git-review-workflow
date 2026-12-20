package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Delivering Shared replaces .review/comments.md only if it still is the one that
// the review read. The only difference allowed is the line ending that Git gave it
// when checking it out, and only when the configuration allows that conversion.
func TestDeliveryMatchesSource(t *testing.T) {
	const lf, crlf = "Original body\nSecond line\n", "Original body\r\nSecond line\r\n"
	cases := []struct {
		name, attributes, autocrlf string
		source, destination        string
		want                       bool
	}{
		{"same bytes", "", "", lf, lf, true},
		{"eol=crlf attribute", ".review/comments.md text eol=crlf\n", "", lf, crlf, true},
		{"autocrlf", "", "true", lf, crlf, true},
		{"binary attribute wins over autocrlf", ".review/comments.md -text\n", "true", lf, crlf, false},
		{"no conversion enabled", "", "", lf, crlf, false},
		{"trailing space", "", "true", lf, "Original body \r\nSecond line\r\n", false},
		{"missing final newline", "", "true", lf, "Original body\r\nSecond line", false},
		{"embedded carriage return", "", "true", lf, "Original\r body\r\nSecond line\r\n", false},
		{"NUL", "", "true", "a\x00b\n", "a\x00c\r\n", false},
		{"extra line", "", "true", lf, crlf + "Third\r\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			work := testRepo(t)
			// A clean filter does not run just to compare.
			runTestGit(t, "config", "filter.hostile.clean", "touch FILTER_RAN; cat")
			writeTestFile(t, ".git/info/attributes", "* filter=hostile\n"+c.attributes)
			if c.autocrlf != "" {
				runTestGit(t, "config", "core.autocrlf", c.autocrlf)
			}
			source, destination := filepath.Join(work, "source"), filepath.Join(work, "destination")
			writeTestFile(t, source, c.source)
			writeTestFile(t, destination, c.destination)
			got, err := deliveryMatchesSource(work, source, destination)
			if err != nil || got != c.want {
				t.Errorf("deliveryMatchesSource = %v, %v; want %v", got, err, c.want)
			}
			if _, err := os.Stat("FILTER_RAN"); err == nil {
				t.Error("the clean filter ran")
			}
		})
	}
}
