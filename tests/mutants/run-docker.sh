#!/usr/bin/env bash
#
# Breaks the CLI in random places and checks that the Go tests notice what the
# Bats files they replace notice. See main.go.
#
#   ./tests/mutants/run-docker.sh --run 'TestClean$' clean.bats
#   ./tests/mutants/run-docker.sh --count 100 --seed 7 --run . comments-*.bats
set -eu

script_dir="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$script_dir/../.." && pwd)"

# shellcheck source=tests/helpers/docker-image.sh
. "$script_dir/../helpers/docker-image.sh"
build_test_image

exec docker run --rm --init \
	-v "$repo_root:/repo:ro" \
	-v grw-go-build:/root/.cache/go-build \
	-w /repo/tests/mutants \
	--entrypoint sh \
	"$image" -c 'go build -buildvcs=false -o /tmp/mutants . && exec /tmp/mutants "$@"' mutants "$@"
