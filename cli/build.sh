#!/usr/bin/env sh
# Compila el prototipo en build/ para Linux (Docker, Bats) y Windows (amd64).
set -eu
# shellcheck disable=SC1007 # CDPATH= empties CDPATH for this cd
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$here"
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "error: gofmt would change: $unformatted" >&2
	exit 1
fi
go vet ./...
mkdir -p build
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o build/git-review-go-linux-amd64 .
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o build/git-review-go.exe .
echo "built: $here/build"
