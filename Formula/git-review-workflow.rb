# Homebrew formula for the git review CLI binary. release.yml rewrites
# Formula/git-review-workflow.rb from this template after the assets exist.
# The checked-in formula stays on the last source release until that rewrite:
# v0.11.0 has no binaries and must remain installable.
class GitReviewWorkflow < Formula
  desc "Git commands to review a pull request branch locally as one staged diff"
  homepage "https://git-review.ezevillo.com/"
  version "0.14.3"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.3/git-review_0.14.3_darwin_arm64.tar.gz"
      sha256 "2656187053a2d68410a49912b6444b15746bce8f24fc43ff3fe655a7ccbdc772"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.3/git-review_0.14.3_darwin_amd64.tar.gz"
      sha256 "6700a67b32e44f2b1d9ca9ce69763c5e08bac16cb9216114a24a72f191ea8870"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.3/git-review_0.14.3_linux_arm64.tar.gz"
      sha256 "cf893d78572c22fe1bc741d0ed6f9e8b9eb5cab9b29b6a88f267db0212e2c7de"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.3/git-review_0.14.3_linux_amd64.tar.gz"
      sha256 "9256d7ea8da29c620656888d7572a861ce96ddfca7f431f88fa0ad39527afd55"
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
    # zsh and fish find a completion by the name of its command.
    bash_completion.install "completions/git-review-workflow.bash"
    zsh_completion.install "completions/git-review-workflow.zsh" => "_git-review"
    fish_completion.install "completions/git-review-workflow.fish" => "git-review.fish"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/git-review --version")
  end
end
