#!/usr/bin/env bats
#
# Structural tests for the Homebrew formula.
# These catch stale metadata (wrong version, missing files, broken field names)
# without requiring Homebrew to be installed.

setup() {
	REPO="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
	FORMULA="$REPO/Formula/git-review-workflow.rb"
	VERSION="$(cat "$REPO/VERSION")"
}

# ── Homebrew formula ──────────────────────────────────────────────────────────

@test "homebrew: the published formula is still the v0.11.0 source install" {
	# v0.11.0 has no binaries. release.yml replaces this file from the template
	# once a binary release exists; until that commit, brew install has to keep
	# working from the source tarball.
	version="$(sed -nE 's#^  version "([^"]*)".*#\1#p' "$FORMULA")"
	url="$(sed -nE 's#^  url "([^"]*)".*#\1#p' "$FORMULA")"
	checksum="$(sed -nE 's#^  sha256 "([^"]*)".*#\1#p' "$FORMULA")"
	[ "$version" = "0.11.0" ]
	[ "$url" = "https://github.com/EzeVillo/git-review-workflow/archive/refs/tags/v0.11.0.tar.gz" ]
	[ "$checksum" = "41799ab838c091c335356f9d059fc6ac32f2e65840d421e8221035abbeadeda8" ]
	grep -q 'libexec.install "bin/git-review"' "$FORMULA"
	grep -q 'assert_match "git review workflow"' "$FORMULA"
	grep -q 'assert_match version.to_s, shell_output("#{bin}/git-review --version")' "$FORMULA"
	grep -q 'assert_match "usage: git review start"' "$FORMULA"
	grep -q 'assert_match "usage: git review finish"' "$FORMULA"
}

@test "homebrew: all bin files referenced in the formula exist and are executable" {
	# Top-level files the formula installs (the dispatcher and the sourced lib).
	for f in git-review git-review-lib.sh; do
		[ -f "$REPO/bin/$f" ]
		[ -x "$REPO/bin/$f" ]
	done
	# Private verbs the formula installs as libexec (git-review-verbs/).
	for v in start compare walkthrough config status list preview next prev finish save continue abort clean forget; do
		[ -f "$REPO/bin/git-review-verbs/$v" ]
		[ -x "$REPO/bin/git-review-verbs/$v" ]
	done
}

@test "homebrew: completion files referenced in the formula exist" {
	[ -f "$REPO/completions/git-review-workflow.bash" ]
	[ -f "$REPO/completions/git-review-workflow.zsh" ]
	[ -f "$REPO/completions/git-review-workflow.fish" ]
}

@test "homebrew: the release template renders a per-platform binary formula" {
	sums="$BATS_TEST_TMPDIR/SHA256SUMS"
	out="$BATS_TEST_TMPDIR/git-review-workflow.rb"
	# 64 hex digits, not a real archive. The renderer only checks the shape.
	hash=abababababababababababababababababababababababababababababababab
	{
		printf '%s  %s\n' "$hash" "git-review_9.9.9_darwin_arm64.tar.gz"
		printf '%s  %s\n' "$hash" "git-review_9.9.9_darwin_amd64.tar.gz"
		printf '%s  %s\n' "$hash" "git-review_9.9.9_linux_arm64.tar.gz"
		printf '%s  %s\n' "$hash" "git-review_9.9.9_linux_amd64.tar.gz"
		printf '%s  %s\n' "$hash" "git-review_9.9.9_linux_armv6.tar.gz"
		printf '%s  %s\n' "$hash" "git-review_9.9.9_windows_amd64.zip"
		printf '%s  %s\n' "$hash" "git-review_9.9.9_windows_arm64.zip"
	} >"$sums"
	run sh "$REPO/scripts/render-homebrew-formula.sh" 9.9.9 "$sums" "$out"
	[ "$status" -eq 0 ]
	grep -q 'class GitReviewWorkflow < Formula' "$out"
	grep -q 'version "9.9.9"' "$out"
	grep -q 'git-review_9.9.9_darwin_arm64.tar.gz' "$out"
	grep -q 'git-review_9.9.9_linux_amd64.tar.gz' "$out"
	grep -q "sha256 \"$hash\"" "$out"
	grep -q 'depends_on "go" => :build if build.head?' "$out"
	grep -q 'bin.install "git-review"' "$out"
	grep -q 'bash_completion.install "completions/git-review-workflow.bash"' "$out"
	grep -q 'zsh_completion.install "completions/git-review-workflow.zsh"' "$out"
	grep -q 'fish_completion.install "completions/git-review-workflow.fish"' "$out"
	grep -q 'assert_match version.to_s, shell_output("#{bin}/git-review --version")' "$out"
	! grep -q 'def write_completions' "$out"
	! grep -q '@@' "$out"
	cmp "$FORMULA" "$REPO/Formula/git-review-workflow.rb"
}

# ── npm package ───────────────────────────────────────────────────────────────
#
# Structural checks on package.json so the published npm package can never point
# at a missing dispatcher or forget to ship the libexec/completions. Parsed with
# sed/grep (no node or jq in the test container).

@test "npm: package name is git-review-workflow" {
	name="$(sed -nE 's#^  "name": "([^"]*)".*#\1#p' "$REPO/package.json")"
	[ "$name" = "git-review-workflow" ]
}

@test "npm: bin maps git-review at the launcher, which exists and ships 100755" {
	target="$(sed -nE 's#^    "git-review": "([^"]*)".*#\1#p' "$REPO/package.json")"
	[ "$target" = "npm/git-review" ]
	[ -f "$REPO/$target" ]
	# Assert the committed mode. npm links this file and execs it; a 100644
	# launcher fails on a POSIX install. git_mode is deterministic where test -x
	# is not (core.fileMode=false).
	require_git_index
	[ "$(git_mode "$target")" = "100755" ]
}

@test "npm: files whitelist ships the launcher tree, completions and the docs" {
	for entry in '"npm/"' '"completions/"' '"LICENSE"' '"README.md"' '"CLI.md"'; do
		grep -qE "^[[:space:]]+${entry},?[[:space:]]*\$" "$REPO/package.json" ||
			{
				echo "files array is missing $entry"
				return 1
			}
	done
	# The shell tree and VERSION are not the package. A launcher with no Node
	# postinstall is the whole install.
	! grep -qE '^[[:space:]]+"bin/",?[[:space:]]*$' "$REPO/package.json"
	! grep -qE '^[[:space:]]+"VERSION",?[[:space:]]*$' "$REPO/package.json"
	! grep -q '"postinstall"' "$REPO/package.json"
}

# The launcher name for this machine. On Windows, OS is set even under Git Bash,
# and that is the branch the launcher takes.
_launcher_binary() {
	if [ "${OS:-}" = "Windows_NT" ]; then
		case "${PROCESSOR_ARCHITECTURE:-}" in
		AMD64 | amd64 | x86_64) printf '%s\n' windows-amd64.exe ;;
		ARM64 | arm64 | aarch64) printf '%s\n' windows-arm64.exe ;;
		*) printf '%s\n' "" ;;
		esac
		return 0
	fi
	case "$(uname -s):$(uname -m)" in
	Darwin:arm64 | Darwin:aarch64) printf '%s\n' darwin-arm64 ;;
	Darwin:x86_64 | Darwin:amd64) printf '%s\n' darwin-amd64 ;;
	Linux:x86_64 | Linux:amd64) printf '%s\n' linux-amd64 ;;
	Linux:aarch64 | Linux:arm64) printf '%s\n' linux-arm64 ;;
	Linux:armv7l | Linux:armv6l | Linux:armv7 | Linux:armv6 | Linux:arm) printf '%s\n' linux-armv6 ;;
	*) printf '%s\n' "" ;;
	esac
}

_goos_goarch() {
	case "$1" in
	darwin-arm64) printf '%s\n' "darwin arm64" ;;
	darwin-amd64) printf '%s\n' "darwin amd64" ;;
	linux-amd64) printf '%s\n' "linux amd64" ;;
	linux-arm64) printf '%s\n' "linux arm64" ;;
	linux-armv6) printf '%s\n' "linux arm" ;;
	windows-amd64.exe) printf '%s\n' "windows amd64" ;;
	windows-arm64.exe) printf '%s\n' "windows arm64" ;;
	esac
}

@test "npm: pack without binaries exits 1" {
	command -v npm >/dev/null 2>&1 || skip "npm not available"
	# A checkout that already staged binaries would hide this failure.
	if [ -d "$REPO/npm/binaries" ]; then
		skip "npm/binaries is present; this test needs the unstaged tree"
	fi
	TMP="$(mktemp -d)"
	PACKDIR="$TMP/pack"
	PREFIX="$TMP/prefix"
	mkdir -p "$PACKDIR" "$PREFIX"
	(cd "$PACKDIR" && npm pack "$REPO" --ignore-scripts --silent)
	tgz=$(echo "$PACKDIR"/git-review-workflow-*.tgz)
	npm install -g --prefix "$PREFIX" --ignore-scripts "$tgz" --silent
	if [ -x "$PREFIX/bin/git-review" ]; then
		run "$PREFIX/bin/git-review" --version
	else
		run env PATH="$PREFIX/bin:$PREFIX:$PATH" git-review --version
	fi
	rm -rf "$TMP"
	[ "$status" -eq 1 ]
	[[ "$output" == *"no binary"* ]]
}

@test "npm: pack + install + git-review --version smoke" {
	command -v npm >/dev/null 2>&1 || skip "npm not available"
	command -v go >/dev/null 2>&1 || skip "go is required to build the host binary"
	name=$(_launcher_binary)
	[ -n "$name" ] || skip "no published binary for this host"
	# shellcheck disable=SC2086
	set -- $(_goos_goarch "$name")
	goos=$1
	goarch=$2
	mkdir -p "$REPO/npm/binaries"
	(
		cd "$REPO/cli"
		CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" GOARM=6 \
			go build -trimpath -ldflags "-s -w" -o "$REPO/npm/binaries/$name" .
	)
	TMP="$(mktemp -d)"
	PACKDIR="$TMP/pack"
	PREFIX="$TMP/prefix"
	mkdir -p "$PACKDIR" "$PREFIX"
	(cd "$PACKDIR" && npm pack "$REPO" --ignore-scripts --silent)
	tgz=$(echo "$PACKDIR"/git-review-workflow-*.tgz)
	npm install -g --prefix "$PREFIX" --ignore-scripts "$tgz" --silent
	if [ -x "$PREFIX/bin/git-review" ]; then
		run "$PREFIX/bin/git-review" --version
	elif [ -x "$PREFIX/git-review" ]; then
		run "$PREFIX/git-review" --version
	else
		run env PATH="$PREFIX/bin:$PREFIX:$PATH" git-review --version
	fi
	status_saved=$status
	output_saved=$output
	rm -rf "$TMP" "$REPO/npm/binaries"
	[ "$status_saved" -eq 0 ]
	[ "$output_saved" = "$VERSION" ]
}

# ── Executable bits ─────────────────────────────────────────────────────────────
#
# These assert the *git index* mode (100755), not the filesystem permission.
# Checking `git ls-files -s` is what the CI lint job does, and unlike `test -x`
# it is deterministic across platforms: on Windows (and any core.fileMode=false
# checkout) the working-tree bit is meaningless, so a `test -x` check there can
# pass even when the committed mode is 100644. This is the gap that let
# bin/git-review-lib.sh ship as 100644.

# Returns the git index mode for the given tracked path.
git_mode() {
	git -C "$REPO" ls-files -s -- "$1" | awk '{print $1}'
}

# This worktree's .git is a gitdir pointer at a Windows path. A Linux mount
# cannot open it, so `git ls-files` comes back empty and a count of zero would
# skip as if the shell tree were already gone. CI has a normal gitdir and
# still enforces the modes.
require_git_index() {
	git -C "$REPO" rev-parse --is-inside-work-tree >/dev/null 2>&1 ||
		skip "gitdir is not usable from this mount"
}

@test "exec bits: every tracked file under bin/ is committed as 100755" {
	require_git_index
	# Iterates the index instead of a hardcoded list, so any file added to
	# bin/ in the future is covered automatically. Mirrors the CI lint check.
	bad=""
	while IFS= read -r line; do
		mode=$(printf '%s' "$line" | awk '{print $1}')
		path=$(printf '%s' "$line" | cut -f2)
		# A .gitkeep marker, if present, is not a script, so it is not expected to
		# be executable.
		case "$path" in */.gitkeep) continue ;; esac
		[ "$mode" = "100755" ] || bad="$bad $path($mode)"
	done < <(git -C "$REPO" ls-files -s -- bin/)
	[ -z "$bad" ] || { echo "non-executable bin/ files:$bad"; false; }
}

@test "exec bits: bin/ is non-empty while the shell tree is tracked" {
	require_git_index
	count=$(git -C "$REPO" ls-files -- bin/ | wc -l)
	[ "$count" -gt 0 ] || skip "shell tree is no longer tracked"
}

@test "exec bits: root installer/uninstaller scripts are committed as 100755" {
	require_git_index
	for f in install.sh uninstall.sh web-install.sh web-uninstall.sh bump-version.sh; do
		[ -f "$REPO/$f" ]
		mode=$(git_mode "$f")
		[ "$mode" = "100755" ] || { echo "$f is $mode, expected 100755"; false; }
	done
}

@test "release pack names the arm asset linux_armv6 and builds it with GOARM=6" {
	grep -q 'pack_tar linux arm 6 linux_armv6' "$REPO/cli/build.sh"
	grep -q 'host_arm=6' "$REPO/cli/build.sh"
	! grep -q 'linux_armv7' "$REPO/cli/build.sh"
}

@test "check-release-assets accepts completions in the five tar.gz only" {
	command -v python3 >/dev/null 2>&1 || skip "python3 is required to build the zip fixture"
	dist="$BATS_TEST_TMPDIR/assets"
	stage="$dist/stage"
	mkdir -p "$stage/completions"
	printf 'bin\n' >"$stage/git-review"
	printf 'exe\n' >"$stage/git-review.exe"
	printf 'lic\n' >"$stage/LICENSE"
	printf 'b\n' >"$stage/completions/git-review-workflow.bash"
	printf 'z\n' >"$stage/completions/git-review-workflow.zsh"
	printf 'f\n' >"$stage/completions/git-review-workflow.fish"
	ver=9.9.9
	for suffix in darwin_arm64 darwin_amd64 linux_amd64 linux_arm64 linux_armv6; do
		tar -czf "$dist/git-review_${ver}_${suffix}.tar.gz" -C "$stage" \
			LICENSE git-review \
			completions/git-review-workflow.bash \
			completions/git-review-workflow.fish \
			completions/git-review-workflow.zsh
	done
	python3 - "$dist" "$stage" <<'PY'
import sys, zipfile
dist, stage = sys.argv[1], sys.argv[2]
for name in ("git-review_9.9.9_windows_amd64.zip", "git-review_9.9.9_windows_arm64.zip"):
    with zipfile.ZipFile(dist + "/" + name, "w") as z:
        z.write(stage + "/LICENSE", "LICENSE")
        z.write(stage + "/git-review.exe", "git-review.exe")
PY
	(
		cd "$dist"
		if command -v sha256sum >/dev/null 2>&1; then
			sha256sum git-review_9.9.9_* >SHA256SUMS
		else
			shasum -a 256 git-review_9.9.9_* >SHA256SUMS
		fi
	)
	run sh "$REPO/scripts/check-release-assets.sh" "$dist"
	[ "$status" -eq 0 ]

	tar -czf "$dist/git-review_${ver}_linux_amd64.tar.gz" -C "$stage" LICENSE git-review
	(
		cd "$dist"
		if command -v sha256sum >/dev/null 2>&1; then
			sha256sum git-review_9.9.9_* >SHA256SUMS
		else
			shasum -a 256 git-review_9.9.9_* >SHA256SUMS
		fi
	)
	run sh "$REPO/scripts/check-release-assets.sh" "$dist"
	[ "$status" -eq 1 ]
}

@test "exec bits: client bump-version scripts are committed as 100755" {
	require_git_index
	for f in vscode-extension/bump-version.sh jetbrains-plugin/bump-version.sh; do
		[ -f "$REPO/$f" ]
		mode=$(git_mode "$f")
		[ "$mode" = "100755" ] || { echo "$f is $mode, expected 100755"; false; }
	done
}
