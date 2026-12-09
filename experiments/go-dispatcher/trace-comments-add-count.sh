#!/usr/bin/env bash
# Cuenta las llamadas a git de comments add en shell y en Go.
# No compara salida. El armado del repo no entra en la cuenta.
# Uso: trace-comments-add-count.sh <bin-del-overlay> <dir-de-trabajo>
set -eu
BIN=$1 W=$2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"
mkdir -p "$W/shim"
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config" GIT_TERMINAL_PROMPT=0 LC_ALL=C
export GIT_REVIEW_GO_LOG="$W/go.log"
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
git config --global user.name t
git config --global user.email t@example.invalid
git config --global core.autocrlf false
git config --global init.defaultBranch main
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
real=$(command -v git)
printf '#!/bin/sh\nprintf "%%s\n" "$*" >>"%s"\nexec "%s" "$@"\n' "$W/calls" "$real" >"$W/shim/git"
chmod +x "$W/shim/git"

# prepare <0|1>: review offline de feature; con 1, ya con un comentario local
# (la sesión y el contexto existen).
prepare() {
	rm -rf "$W/r"
	repo "$W/r" 0
	cd "$W/r"
	GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" start --offline feature >/dev/null 2>&1
	if [ "$1" = 1 ]; then
		GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" comments add --document local --text primero >/dev/null
	fi
}

count() { # count <etiqueta> <inner:0|1> <args...>
	local label=$1 inner=$2
	shift 2
	: >"$W/calls"
	: >"$W/go.log"
	if [ "$inner" = 1 ]; then
		PATH="$W/shim:$PATH" GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" "$@" >/dev/null 2>&1 </dev/null
	else
		PATH="$W/shim:$PATH" sh "$BIN/git-review" "$@" >/dev/null 2>&1 </dev/null
	fi
	log=$(head -1 "$W/go.log" | cut -d: -f1)
	echo "--- $label: $(wc -l <"$W/calls" | tr -d ' ') llamadas  log=${log:-shell}"
	cat -n "$W/calls"
}

for impl in shell go; do
	inner=0; [ "$impl" = shell ] && inner=1
	prepare 0
	count "primer comentario (materializa) $impl" $inner comments add --document local --text hola
	prepare 1
	count "local --text $impl" $inner comments add --document local --text hola
	prepare 1
	count "local --porcelain $impl" $inner comments add --document local --porcelain --text hola
	prepare 1
	count "shared --text $impl" $inner comments add --document shared --text hola
	prepare 1
	count "rango con columnas $impl" $inner comments add --document local --path src/f1.txt --side head \
		--start-line 1 --end-line 2 --start-column 1 --end-column 3 --text hola
done
