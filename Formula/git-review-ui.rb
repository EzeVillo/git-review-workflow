# Homebrew formula for the terminal git review client. release-tui.yml pins
# the version, URLs and checksums after publishing the release assets.
class GitReviewUi < Formula
  desc "Terminal interface for the git review workflow"
  homepage "https://git-review.ezevillo.com/"
  version "0.4.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.4.0/git-review-ui_0.4.0_darwin_arm64.tar.gz"
      sha256 "0190a9e487b033bdac7eedb6d7d0cd72e5b90a30e21f4fa986e4a9b34c75bfde"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.4.0/git-review-ui_0.4.0_darwin_amd64.tar.gz"
      sha256 "063a4cd130025c71edc7672640ac00e8113c918515212e90716a2cd403845cd5"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.4.0/git-review-ui_0.4.0_linux_arm64.tar.gz"
      sha256 "fd630c1a414f6d67e5e296b23f45404c7a7b864e3ea9a521736521b7ece07dea"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.4.0/git-review-ui_0.4.0_linux_amd64.tar.gz"
      sha256 "e35fefdd8d893c7edfe532ecac8a4ae2b76ae7e0d1878e802d199d9859f542e3"
    end
  end

  depends_on "git"

  def install
    bin.install "git-review-ui"
  end
end
