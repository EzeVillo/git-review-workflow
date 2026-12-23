#!/usr/bin/env sh
#
# bump-version.sh — stamp the version shipped in the CLI package.
#
# The version lives in several files on purpose: VERSION, cli/version.go and
# package.json are what the tag, the binary and the npm package publish, so
# they must carry the right number in the tagged commit. The Homebrew formula
# stays pinned to the last published release until release.yml rewrites it
# from Formula/git-review-workflow.rb.in.
#
# usage: ./bump-version.sh X.Y.Z
set -eu

V="${1:-}"
case "$V" in
	[0-9]*.[0-9]*.[0-9]*) ;;
	*)
		echo "usage: $0 X.Y.Z" >&2
		exit 1
		;;
esac

# shellcheck disable=SC1007  # CDPATH= empties CDPATH for this cd, not an assignment
repo="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"

# Portable in-place sed. GNU and BSD/macOS sed disagree on `-i` (BSD requires a
# backup-suffix argument right after it), so route through a temp file, which
# behaves identically on both.
sed_i() {
	# usage: sed_i EXPR FILE
	_t="$(mktemp)"
	sed -E "$1" "$2" >"$_t" && mv "$_t" "$2"
}

# VERSION is the repo stamp, cli/version.go is compiled into the binary, and
# package.json is what npm publishes. All three move together.
printf '%s\n' "$V" >"$repo/VERSION"
sed_i "s#^(const cliVersion = \")[^\"]*(\")#\1${V}\2#" "$repo/cli/version.go"
sed_i "s#^(  \"version\": \")[^\"]*(\")#\1${V}\2#" "$repo/package.json"

cat <<EOF
bumped to $V. Next:

  git diff                       # review the stamped files
  git commit -am "Release $V"
  git push origin HEAD           # and wait for a green CI on main
  git tag "v$V"
  git push origin "v$V"          # triggers the release workflow
EOF
