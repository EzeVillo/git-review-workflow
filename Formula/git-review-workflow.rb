# Homebrew formula for the git review CLI binary. release.yml rewrites
# Formula/git-review-workflow.rb from this template after the assets exist.
# The checked-in formula stays on the last source release until that rewrite:
# v0.11.0 has no binaries and must remain installable.
class GitReviewWorkflow < Formula
  desc "Git commands to review a pull request branch locally as one staged diff"
  homepage "https://git-review.ezevillo.com/"
  version "0.12.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.12.0/git-review_0.12.0_darwin_arm64.tar.gz"
      sha256 "2c1a6cb1d5c2f2cd7cff4c990b7bd07f9c8a2471900df6d3517414dc9781fa31"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.12.0/git-review_0.12.0_darwin_amd64.tar.gz"
      sha256 "ef40b4a783babd168986f0bfd222e8a36be6db2c18a777e1ee4bede28bb5883b"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.12.0/git-review_0.12.0_linux_arm64.tar.gz"
      sha256 "19137ad41d3420b2d94e4c09eb79209e186300f73cbd659215c5d7f69f146337"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.12.0/git-review_0.12.0_linux_amd64.tar.gz"
      sha256 "6d116f8922fb889780b793847f8d8450cdc8ca6fbd4f7b82de4583deebd2098d"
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
