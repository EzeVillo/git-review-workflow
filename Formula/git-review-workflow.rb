# Homebrew formula for the git review CLI binary. release.yml rewrites
# Formula/git-review-workflow.rb from this template after the assets exist.
# The checked-in formula stays on the last source release until that rewrite:
# v0.11.0 has no binaries and must remain installable.
class GitReviewWorkflow < Formula
  desc "Git commands to review a pull request branch locally as one staged diff"
  homepage "https://git-review.ezevillo.com/"
  version "0.13.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.13.0/git-review_0.13.0_darwin_arm64.tar.gz"
      sha256 "28d073b81e7da1e2913b179aeac3448a7d7eed0952e91fdee749938a1161ea84"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.13.0/git-review_0.13.0_darwin_amd64.tar.gz"
      sha256 "038b0723149bbba6e9afa8434b98325ec664212057f347412958d1315c24a890"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.13.0/git-review_0.13.0_linux_arm64.tar.gz"
      sha256 "f9f29d0ba23a537039584f5fd3e7894e1fb293ad4df7c9617855c403b8502de8"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.13.0/git-review_0.13.0_linux_amd64.tar.gz"
      sha256 "bbdc9135530a089ef039095ff985bc5b862105702550ad1550c20b93f39de20d"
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
