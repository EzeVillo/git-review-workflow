#!/usr/bin/env sh
# Corre la suite Bats en Docker, como tests/run-docker.sh, pero con bin/
# reemplazado por la variante stub (make-overlay.sh): todos los verbos entran
# por el dispatcher en Go. El checkout se monta en sólo lectura y no cambia.
# Al final cuenta qué resolvió Go y por qué volvió al shell (GIT_REVIEW_GO_LOG).
#
# Requiere build/git-review-go-linux-amd64 (build.sh).
# Uso: experiments/go-dispatcher/run-bats.sh [args de bats]   (por defecto: --jobs 8 tests/)
set -eu
# shellcheck disable=SC1007 # CDPATH= empties CDPATH for this cd
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# shellcheck disable=SC1007
root=$(CDPATH= cd -- "$here/../.." && pwd)
binary="$here/build/git-review-go-linux-amd64"
image=git-review-tests
export MSYS_NO_PATHCONV=1

host_path() {
	if command -v cygpath >/dev/null 2>&1; then cygpath -w "$1"; else printf '%s\n' "$1"; fi
}

if ! docker image inspect "$image" >/dev/null 2>&1; then
	docker build -t "$image" -f "$root/tests/Dockerfile" "$root/tests" >&2
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
sh "$here/make-overlay.sh" stub "$binary" "$work/bin"
mkdir "$work/log"
if [ "$#" -eq 0 ]; then set -- --jobs 8 tests/; fi

rc=0
docker run --rm \
	-v "$(host_path "$root"):/repo:ro" \
	-v "$(host_path "$work/bin"):/repo/bin:ro" \
	-v "$(host_path "$work/log"):/log" \
	-e GIT_REVIEW_GO_LOG=/log/go.log \
	-w /repo \
	"$image" "$@" || rc=$?

echo '--- caminos del dispatcher en Go (go = resuelto en Go):'
if [ -f "$work/log/go.log" ]; then sort "$work/log/go.log" | uniq -c | sort -rn; fi
exit "$rc"
