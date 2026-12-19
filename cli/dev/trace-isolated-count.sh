#!/usr/bin/env bash
# Cuenta las llamadas a git de `start --isolated --offline` (walk), en shell
# y en Go. No compara salida.
# Uso: trace-isolated-count.sh <bin-del-overlay> <dir-de-trabajo>
set -eu
BIN=$1 W=$2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"
mkdir -p "$W/shim"
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config" GIT_TERMINAL_PROMPT=0 LC_ALL=C
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
export XDG_STATE_HOME="$W/state"
git config --global user.name t
git config --global user.email t@example.invalid
git config --global core.autocrlf false
git config --global init.defaultBranch main
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
real=$(command -v git)
printf '#!/bin/sh\nprintf "%%s\\n" "$*" >>"%s"\nexec "%s" "$@"\n' "$W/calls" "$real" >"$W/shim/git"
chmod +x "$W/shim/git"

count() { # count <etiqueta> <inner:0|1>
	cd "$W"
	rm -rf "$W/r" "$W/state"
	repo "$W/r" 1
	cd "$W/r"
	: >"$W/calls"
	# sh del gancho, no `git review`: git antepone su exec-path y el shim no
	# vería las llamadas de adentro.
	if [ "$2" = 1 ]; then
		PATH="$W/shim:$PATH" GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" start --isolated --offline feature >/dev/null
	else
		PATH="$W/shim:$PATH" sh "$BIN/git-review" start --isolated --offline feature >/dev/null
	fi
	echo "--- $1: $(wc -l <"$W/calls" | tr -d ' ') llamadas"
	cat -n "$W/calls"
}

count shell 1
count go 0
