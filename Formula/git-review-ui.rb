# Homebrew formula for the terminal git review client. release-tui.yml pins
# the version, URLs and checksums after publishing the release assets.
class GitReviewUi < Formula
  desc "Terminal interface for the git review workflow"
  homepage "https://git-review.ezevillo.com/"
  version "0.3.1"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.3.1/git-review-ui_0.3.1_darwin_arm64.tar.gz"
      sha256 "ff9be80c024934408f021fb255ad022a0838a03c69a95bb569800ceec1308b45"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.3.1/git-review-ui_0.3.1_darwin_amd64.tar.gz"
      sha256 "c92e62e11e2c2c60d35d865f45ce2d84d66323df7929634a9f2eb0388e80ddf6"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.3.1/git-review-ui_0.3.1_linux_arm64.tar.gz"
      sha256 "88c38ae7369fa7629903df91b5a294c132cad0325a6d2d4c2efbbc1517e4d3fb"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.3.1/git-review-ui_0.3.1_linux_amd64.tar.gz"
      sha256 "9c10ffd1e31740b6d94beea0ab253b9fa266ce07e6a834b991c9d559dd8695cd"
    end
  end

  depends_on "git"

  def install
    bin.install "git-review-ui"
  end
end
