# Homebrew formula for the git review CLI binary. release.yml rewrites
# Formula/git-review-workflow.rb from this template after the assets exist.
# The checked-in formula stays on the last source release until that rewrite:
# v0.11.0 has no binaries and must remain installable.
class GitReviewWorkflow < Formula
  desc "Git commands to review a pull request branch locally as one staged diff"
  homepage "https://git-review.ezevillo.com/"
  version "0.14.1"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.1/git-review_0.14.1_darwin_arm64.tar.gz"
      sha256 "ba33aa9f5891cdceb053f863b448beda064a2d456c8f04ded9f8698c0b50bf6b"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.1/git-review_0.14.1_darwin_amd64.tar.gz"
      sha256 "e8fa4e523f37ffc27d5c20cc4b7fbecf70941449e8c8501f0dd1da17fd248ef8"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.1/git-review_0.14.1_linux_arm64.tar.gz"
      sha256 "d24fa1822197b94bec83db078a6483308385223220a18fed5a77366a5df6d06d"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.1/git-review_0.14.1_linux_amd64.tar.gz"
      sha256 "dce821dfd1f3577e29c854b21cfe23f931df6a9555c16b829c71f30eb95d6c05"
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
