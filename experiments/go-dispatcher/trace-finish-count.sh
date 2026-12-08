#!/usr/bin/env bash
# Cuenta las llamadas a git de finish en shell y en Go. No compara salida.
# Cubre el finish con ediciones, la lectura --destinations --porcelain y el
# --abort que deshace ese finish. El armado (start, comments, el finish previo
# al abort) no entra en la cuenta.
# Uso: trace-finish-count.sh <bin-del-overlay> <dir-de-trabajo>
set -eu
BIN=$1 W=$2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"
mkdir -p "$W/shim"
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config" GIT_TERMINAL_PROMPT=0 LC_ALL=C
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
git config --global user.name t
git config --global user.email t@example.invalid
git config --global core.autocrlf false
git config --global init.defaultBranch main
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
real=$(command -v git)
printf '#!/bin/sh\nprintf "%%s\\n" "$*" >>"%s"\nexec "%s" "$@"\n' "$W/calls" "$real" >"$W/shim/git"
chmod +x "$W/shim/git"

prepare() { # prepare <con-comentario:0|1>
	rm -rf "$W/r"
	repo "$W/r" 1
	PATH="$BIN:$PATH" git review start --offline feature >/dev/null
	printf 'edited\n' >>src/f1.txt
	printf 'new\n' >brand-new.txt
	git add brand-new.txt
	printf 'loose\n' >loose.txt
	if [ "$1" = 1 ]; then
		PATH="$BIN:$PATH" git review comments add --document local --text 'Nota.' >/dev/null
	fi
}

count() { # count <etiqueta> <inner:0|1> <args...>
	local label=$1 inner=$2
	shift 2
	: >"$W/calls"
	if [ "$inner" = 1 ]; then
		PATH="$W/shim:$PATH" GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" "$@" >/dev/null 2>&1
	else
		PATH="$W/shim:$PATH" sh "$BIN/git-review" "$@" >/dev/null 2>&1
	fi
	echo "--- $label: $(wc -l <"$W/calls" | tr -d ' ') llamadas"
	cat -n "$W/calls"
}

prepare 0
count "finish shell" 1 finish
prepare 0
count "finish go" 0 finish

prepare 0
count "destinations shell" 1 finish --destinations --porcelain
prepare 0
count "destinations go" 0 finish --destinations --porcelain

prepare 0
GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" finish >/dev/null
count "abort shell" 1 finish --abort
prepare 0
GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" finish >/dev/null
count "abort go" 0 finish --abort

prepare 1
count "finish+comentario shell" 1 finish
prepare 1
count "finish+comentario go" 0 finish
