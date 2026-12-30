# Homebrew formula for the git review CLI binary. release.yml rewrites
# Formula/git-review-workflow.rb from this template after the assets exist.
# The checked-in formula stays on the last source release until that rewrite:
# v0.11.0 has no binaries and must remain installable.
class GitReviewWorkflow < Formula
  desc "Git commands to review a pull request branch locally as one staged diff"
  homepage "https://git-review.ezevillo.com/"
  version "0.14.2"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.2/git-review_0.14.2_darwin_arm64.tar.gz"
      sha256 "38dfa5a12311c08a58736bc82187a1080536a59e16db60a839dceab37255353c"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.2/git-review_0.14.2_darwin_amd64.tar.gz"
      sha256 "bf1a0a31c87bf8f04402768952f3b1e3d697d0c832509aee45e3d3e50f7b36d7"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.2/git-review_0.14.2_linux_arm64.tar.gz"
      sha256 "3275ce259d9e56e61167e920aa130029105a5dcb6d2a2b0c9e8c25acff03ad55"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.2/git-review_0.14.2_linux_amd64.tar.gz"
      sha256 "21faa29ad374dcef59a38134b00bc96a7c301d0c98c2d3a4062d6ab51f215b8e"
    end
  end

  head "https://github.com/EzeVillo/git-review-workflow.git"

  depends_on "git"
  depends_on "go" => :build if build.head?

  def install
    if build.head?
      # head compiles the CLI from this checkout. Stable installs the published
      # binary. Completions ship in the source tree and in each tar.gz.
      ENV["CGO_ENABLED"] = "0"
      system "go", "build", "-C", "cli", "-trimpath", "-ldflags=-s -w", "-o", bin/"git-review", "."
    else
      bin.install "git-review"
    end
    bash_completion.install "completions/git-review-workflow.bash"
    zsh_completion.install "completions/git-review-workflow.zsh" => "_git-review-workflow"
    fish_completion.install "completions/git-review-workflow.fish"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/git-review --version")
  end
end
