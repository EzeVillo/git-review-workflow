#!/bin/sh
# Builds cli/build/linux/git-review for the containers that run a client against
# this checkout. They have no Go, and the binary in bin/ is for this machine.
set -eu
# shellcheck disable=SC1007 # CDPATH= empties CDPATH for this cd
repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
if command -v cygpath >/dev/null 2>&1; then
	repo_root=$(cygpath -m "$repo_root")
fi
export MSYS_NO_PATHCONV=1
version=$(sed -nE 's/^go (.*)$/\1/p' "$repo_root/cli/go.mod" | tr -d '\r')
docker run --rm -v "$repo_root:/src" -v grw-go-build:/root/.cache/go-build -w /src/cli \
	-e CGO_ENABLED=0 -e GOTOOLCHAIN=local "golang:$version-alpine" \
	go build -buildvcs=false -trimpath -o build/linux/git-review .
