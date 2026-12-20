package main

import (
	"strings"
	"testing"
)

func TestUIHintNamesTheInstallerOfEachPlatform(t *testing.T) {
	for _, c := range []struct {
		goos string
		brew bool
		want string
	}{
		{"darwin", false, "brew install EzeVillo/git-review-workflow/git-review-ui"},
		{"linux", true, "brew install EzeVillo/git-review-workflow/git-review-ui"},
		{"linux", false, "web-install.sh | GIT_REVIEW_WITH_UI=1 sh"},
		{"windows", false, "./web-install.ps1 -WithUi"},
		{"freebsd", false, "https://github.com/EzeVillo/git-review-workflow/releases"},
	} {
		if got := uiHint(c.goos, func() bool { return c.brew }); !strings.HasSuffix(got, c.want) {
			t.Errorf("uiHint(%s, brew %v) = %q; want %q", c.goos, c.brew, got, c.want)
		}
	}
}
