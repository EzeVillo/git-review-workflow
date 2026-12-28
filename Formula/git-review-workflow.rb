# Homebrew formula for the git review CLI binary. release.yml rewrites
# Formula/git-review-workflow.rb from this template after the assets exist.
# The checked-in formula stays on the last source release until that rewrite:
# v0.11.0 has no binaries and must remain installable.
class GitReviewWorkflow < Formula
  desc "Git commands to review a pull request branch locally as one staged diff"
  homepage "https://git-review.ezevillo.com/"
  version "0.14.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.0/git-review_0.14.0_darwin_arm64.tar.gz"
      sha256 "05b136a912fa742690946b8dad42118401f9aacde1e516d6e40e761eff17b8d4"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.0/git-review_0.14.0_darwin_amd64.tar.gz"
      sha256 "a15ab5ef3c25b73418ea87c31d9e7f46604c7bec5c661c5b7df8da1ecfdd0be8"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.0/git-review_0.14.0_linux_arm64.tar.gz"
      sha256 "994d0f9ba2590457d0fd3393217621a42bdf76d509d87373d31ceb052ce25e66"
    end
    on_intel do
      url "https://github.com/EzeVillo/git-review-workflow/releases/download/v0.14.0/git-review_0.14.0_linux_amd64.tar.gz"
      sha256 "117d05e85b9248d9a332c04316725959a2fd31e01ef3cc3501dadcb98de7784c"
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
