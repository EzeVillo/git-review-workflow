#!/usr/bin/env sh
# Corre la suite Bats en Docker, como tests/run-docker.sh, pero con el
# dispatcher en Go: bin/git-review lleva el gancho de make-overlay.sh y el
# binario queda fuera del checkout, en /go. Al final cuenta qué resolvió Go y
# por qué volvió al shell (GIT_REVIEW_GO_LOG).
#
# El contenedor no ve este checkout sino una copia del árbol de trabajo tal como
# la tendría un clone en Linux: archivos versionados y nuevos sin ignorar, con
# los fines de línea del repositorio y un .git propio con su índice. Un worktree
# enlazado tiene un .git que el contenedor no puede abrir, y uno de Windows puede
# tener CRLF en archivos que la suite lee línea por línea (los workflows).
# La copia se monta en sólo lectura, igual que en tests/run-docker.sh.
#
# Requiere build/git-review-go-linux-amd64 (build.sh), salvo con --shell.
# Uso: cli/dev/run-bats.sh [--shell] [args de bats]   (por defecto: --jobs 8 tests/)
#   --shell   la misma copia con el bin/ de v0.11.0, para comparar
set -eu
# shellcheck disable=SC1007 # CDPATH= empties CDPATH for this cd
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# shellcheck disable=SC1007
root=$(CDPATH= cd -- "$here/../.." && pwd)
binary="$here/../build/git-review-go-linux-amd64"
image=git-review-tests
implementation=go
if [ "${1:-}" = --shell ]; then implementation=shell; shift; fi
if [ "$implementation" = go ] && [ ! -f "$binary" ]; then
	echo "error: no binary at $binary (run build.sh)" >&2
	exit 1
fi

# Every path handed to git or docker is already native.
export MSYS_NO_PATHCONV=1
host_path() {
	if command -v cygpath >/dev/null 2>&1; then cygpath -w "$1"; else printf '%s\n' "$1"; fi
}

if ! docker image inspect "$image" >/dev/null 2>&1; then
	docker build -t "$image" -f "$(host_path "$root/tests/Dockerfile")" "$(host_path "$root/tests")" >&2
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
repo="$work/repo"
mkdir "$work/log" "$work/objects"

# The copy. New blobs go to a scratch object store, never to this repository.
git init -q "$(host_path "$repo")"
objects=$(git -C "$(host_path "$root")" rev-parse --path-format=absolute --git-path objects)
cp "$(git -C "$(host_path "$root")" rev-parse --path-format=absolute --git-path index)" "$repo/.git/index"
(
	GIT_INDEX_FILE=$(host_path "$repo/.git/index")
	GIT_OBJECT_DIRECTORY=$(host_path "$work/objects")
	GIT_ALTERNATE_OBJECT_DIRECTORIES=$objects
	export GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES
	cd "$root"
	git -c core.safecrlf=false add -A
	git -c core.autocrlf=false -c core.eol=lf checkout-index -a -f --prefix="$(host_path "$repo")/"
)

# Misma referencia que make-overlay.sh: el tag, no el bin/ de este checkout.
# Con MSYS_NO_PATHCONV el git de Windows no abre un -C en forma /c/.
oracle=$(mktemp -d)
archive_root=$root
archive_out=$oracle/src.tar
if command -v cygpath >/dev/null 2>&1; then
	archive_root=$(cygpath -w "$root")
	archive_out=$(cygpath -w "$oracle/src.tar")
fi
git -C "$archive_root" archive -o "$archive_out" v0.11.0 bin
tar -xf "$oracle/src.tar" -C "$oracle"
rm -rf "${repo:?}/bin"
mv "$oracle/bin" "$repo/bin"
rm -rf "$oracle"

if [ "$#" -eq 0 ]; then set -- --jobs 8 tests/; fi
set -- -w /repo "$image" "$@"
if [ "$implementation" = go ]; then
	rm -rf "${repo:?}/bin"
	sh "$here/make-overlay.sh" stub "$binary" "$repo/bin" /go/git-review-go
	mkdir "$work/go"
	cp "$binary" "$work/go/git-review-go"
	chmod +x "$work/go/git-review-go"
	set -- -v "$(host_path "$work/go"):/go:ro" -v "$(host_path "$work/log"):/log" \
		-e GIT_REVIEW_GO_LOG=/log/go.log "$@"
	# Nothing below would say so if the hook quietly left every call to the shell.
	docker run --rm -v "$(host_path "$repo"):/repo:ro" -v "$(host_path "$work/go"):/go:ro" \
		-w /repo "$image" cli/dev/harness.bats
fi

rc=0
docker run --rm -v "$(host_path "$repo"):/repo:ro" "$@" || rc=$?

if [ "$implementation" = go ]; then
	echo '--- caminos del dispatcher en Go (go = resuelto en Go):'
	if [ -f "$work/log/go.log" ]; then sort "$work/log/go.log" | uniq -c | sort -rn; fi
fi
exit "$rc"
