# Homebrew formula for the terminal git review client. release-tui.yml pins
# the version, URLs and checksums after publishing the release assets.
class GitReviewUi < Formula
  desc "Terminal interface for the git review workflow"
  homepage "https://git-review.ezevillo.com/"
  version "0.3.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.3.0/git-review-ui_0.3.0_darwin_arm64.tar.gz"
      sha256 "93d21770ac966cac376f4979f7797076429e8efef45cd4418ec4c0183214b568"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.3.0/git-review-ui_0.3.0_darwin_amd64.tar.gz"
      sha256 "2c3e66408105ed4719c8357d2e7a7d4e7d63cf545ea2f0e4dd33af4388fd369a"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.3.0/git-review-ui_0.3.0_linux_arm64.tar.gz"
      sha256 "97a1493a4b1e8e0779d7149dd197c13ef0ee60a72ee3fcfb720ccf047830a3ee"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/tui-v0.3.0/git-review-ui_0.3.0_linux_amd64.tar.gz"
      sha256 "0046b6f748f39b311ba2deec0cd9c8d9e243322da8b021c3a3092b30e9424626"
    end
  end

  depends_on "git"

  def install
    bin.install "git-review-ui"
  end
end
