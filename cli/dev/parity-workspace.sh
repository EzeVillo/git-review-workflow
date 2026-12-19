#!/usr/bin/env bash
# El verbo `git review workspace` se retiró. No se compara con el shell de
# v0.11.0 (ese todavía lo ejecuta): Go responde como ante un verbo inexistente.
# Uso: parity-workspace.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
set -u
BIN=$1 W=$2
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
git config --global user.name p; git config --global user.email p@example.invalid
fails=0
msg="error: 'workspace' is not a git review command. See 'git review -h'."

check() { # check <nombre> <args...>
	local name=$1; shift
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ "$(cat "$W/go.err")" = "$msg" ] && grep -q '^go$' "$W/go.log"; then
		printf 'ok    %s\n' "$name"
	else
		fails=$((fails + 1))
		printf 'FALLA %s rc=%s log=%s\n' "$name" "$gorc" "$(cat "$W/go.log")"
		cat "$W/go.err"
	fi
}

check "verbo" workspace
check "open" workspace open "$W/nope" -- main feature
check "status" workspace status
check "ayuda" workspace -h

echo "fallas: $fails"
[ "$fails" -eq 0 ]
