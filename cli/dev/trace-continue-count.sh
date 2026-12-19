#!/usr/bin/env bash
# Cuenta las llamadas a git de un continue típico (walk, edición, archivo
# nuevo y uno sin trackear), en shell y en Go. No compara salida.
# Uso: trace-continue-count.sh <bin-del-overlay> <dir-de-trabajo>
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

count() { # count <etiqueta> <inner:0|1>
	rm -rf "$W/r"
	repo "$W/r" 1
	PATH="$BIN:$PATH" git review start --offline feature >/dev/null
	printf 'edited\n' >>src/f1.txt
	printf 'new\n' >brand-new.txt
	git add brand-new.txt
	printf 'loose\n' >loose.txt
	GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" save >/dev/null
	: >"$W/calls"
	if [ "$2" = 1 ]; then
		PATH="$W/shim:$PATH" GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" continue >/dev/null
	else
		PATH="$W/shim:$PATH" sh "$BIN/git-review" continue >/dev/null
	fi
	echo "--- $1: $(wc -l <"$W/calls" | tr -d ' ') llamadas"
	cat -n "$W/calls"
}

count shell 1
count go 0
