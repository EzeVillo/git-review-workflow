#!/usr/bin/env bash
#
# Compare this checkout with a released CLI over random sequences of commands.
#
# Each sequence mixes commands, edits, branch switches and pushes from somebody
# else. It runs twice from the same repository, once per CLI, and after every
# step the exit code, the output and the whole state of the repository have to
# match. It looks for what nobody thought of testing, so it is not part of CI:
# a difference can be a regression or a change made on purpose, and a person has
# to tell them apart.
#
# Usage:
#   tests/differential/run-docker.sh                      # 300 sequences against v0.11.0
#   tests/differential/run-docker.sh --against v0.12.0    # another release, shell or Go
#   tests/differential/run-docker.sh --count 1000 --from 5000
#   tests/differential/run-docker.sh --seed 5029          # replay one sequence, step by step
#
# Exit: 0 no differences; 1 there are some; 2 it could not run.
set -eu

script_dir="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$script_dir/../.." && pwd)"

against=v0.11.0
if [ "${1:-}" = --against ]; then
	against="${2:?--against needs a tag or a commit}"
	shift 2
fi
if ! git -C "$repo_root" rev-parse --verify --quiet "$against^{commit}" >/dev/null; then
	echo "error: unknown revision: $against (git fetch --tags?)" >&2
	exit 2
fi

# The reference, as it was committed: a Go module, or the shell scripts.
reference="$(mktemp -d)"
trap 'rm -rf "$reference"' EXIT
if git -C "$repo_root" cat-file -e "$against:cli/go.mod" 2>/dev/null; then
	git -C "$repo_root" archive "$against" cli | tar -x -C "$reference"
else
	git -C "$repo_root" archive "$against" bin VERSION | tar -x -C "$reference"
fi

# After the calls to git: from here on MSYS leaves /c/... paths alone.
# shellcheck source=tests/helpers/docker-image.sh
. "$script_dir/../helpers/docker-image.sh"
build_test_image

mount="$reference"
if command -v cygpath >/dev/null 2>&1; then mount="$(cygpath -m "$reference")"; fi

echo "comparing this checkout with $against" >&2
# shellcheck disable=SC2016 # $@ belongs to the shell of the container
docker run --rm \
	-v "$repo_root:/repo:ro" \
	-v "$mount:/reference:ro" \
	-v grw-go-build:/root/.cache/go-build \
	--tmpfs /w:exec \
	--entrypoint bash \
	"$image" -c '
		set -eu
		export CGO_ENABLED=0
		mkdir -p /old /new
		if [ -d /reference/cli ]; then
			(cd /reference/cli && go build -buildvcs=false -o /old/git-review .) || exit 2
		else
			cp -R /reference/bin/. /old/
		fi
		(cd /repo/cli && go build -buildvcs=false -o /new/git-review .) || exit 2
		(cd /repo/tests/differential && go build -buildvcs=false -o /tmp/differential .) || exit 2
		exec /tmp/differential "$@"' differential "$@"
