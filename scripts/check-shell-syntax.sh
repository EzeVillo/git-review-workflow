#!/bin/sh
# Parses every POSIX script of the project with the sh of this machine. macOS
# still ships Bash 3.2 as /bin/sh, and ShellCheck on another host does not catch
# the limitations of its parser.
set -eu

# shellcheck disable=SC1007 # CDPATH= empties CDPATH for this cd
cd "$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)/.."

for script in \
	install.sh uninstall.sh web-install.sh web-uninstall.sh bump-version.sh \
	tui/bump-version.sh vscode-extension/bump-version.sh \
	jetbrains-plugin/bump-version.sh visualstudio-extension/bump-version.sh \
	jetbrains-plugin/verification-report.sh \
	tests/sandbox.sh tests/sandbox-min.sh tests/helpers/sandbox-comments.sh \
	scripts/ci-bats.sh scripts/check-shell-syntax.sh scripts/stage-npm.sh \
	scripts/check-release-assets.sh scripts/check-main-ci.sh \
	scripts/render-homebrew-formula.sh scripts/smoke-review.sh scripts/ci-smoke.sh \
	cli/build.sh scripts/build-linux.sh npm/git-review
do
	sh -n "$script"
done
