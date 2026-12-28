# Homebrew formula for the terminal git review client. release-tui.yml pins
# the version, URLs and checksums after publishing the release assets.
class GitReviewUi < Formula
  desc "Terminal interface for the git review workflow"
  homepage "https://git-review.ezevillo.com/"
  version "0.5.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.5.0/git-review-ui_0.5.0_darwin_arm64.tar.gz"
      sha256 "3d4703ebcc6b9ace0f6f59916db22ff26a43d1833beb52b9f87e2b49e10f06d1"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.5.0/git-review-ui_0.5.0_darwin_amd64.tar.gz"
      sha256 "8ab7e0875a9bb6b99845a8340c5923d5c100c382903f93318573e9af449fa13b"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.5.0/git-review-ui_0.5.0_linux_arm64.tar.gz"
      sha256 "657c780157e3e8484ef96dbded7bc6214e2f0e204a65fc58b10ab14135932e25"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.5.0/git-review-ui_0.5.0_linux_amd64.tar.gz"
      sha256 "90de85fc6d17d79af260414b05828be458fa9602190b4aeffefaaafc7266ebaf"
    end
  end

  depends_on "git"

  def install
    bin.install "git-review-ui"
  end
end
