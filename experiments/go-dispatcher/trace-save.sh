#!/usr/bin/env bash
# Lista, en orden, las llamadas a git que hace `git review save` en shell sobre
# el repo de parity-status.sh: review walk, una edición, un archivo nuevo y un
# archivo sin trackear. Sirve para ver qué tiene que reproducir Go.
# Uso: trace-save.sh <bin-de-la-cli> <dir-de-trabajo> [whole|walk]
set -eu
BIN=$1 W=$2 MODE=${3:-walk}
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"; mkdir -p "$W/shim"
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config" GIT_TERMINAL_PROMPT=0 LC_ALL=C
git config --global user.name t; git config --global user.email t@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
real=$(command -v git)
printf '#!/bin/sh\nprintf "%%s\\n" "$*" >>"%s"\nexec "%s" "$@"\n' "$W/calls" "$real" >"$W/shim/git"
chmod +x "$W/shim/git"
repo "$W/r" 1
flags=--offline; [ "$MODE" = whole ] && flags="--offline --no-walk"
# shellcheck disable=SC2086
PATH="$BIN:$PATH" git review start $flags feature >/dev/null
printf 'edited\n' >>src/f1.txt; printf 'new\n' >brand-new.txt
PATH="$W/shim:$PATH" GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" save "${@:4}"
echo "--- $(wc -l <"$W/calls") llamadas a git:"
cat -n "$W/calls"
