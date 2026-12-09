#!/usr/bin/env bash
# Cuenta las llamadas a git de walkthrough draft en shell y en Go.
# No compara salida. El armado del repo no entra en la cuenta.
# Uso: trace-draft-count.sh <bin-del-overlay> <dir-de-trabajo>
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
printf '#!/bin/sh\nprintf "%%s\\n" "$*" >>"%s"\nexec "%s" "$@"\n' "$W/calls" "$real" >"$W/shim/git"
chmod +x "$W/shim/git"

prepare() {
	rm -rf "$W/r"
	repo "$W/r" 1
	cd "$W/r"
}

count() { # count <etiqueta> <inner:0|1> <args...>
	local label=$1 inner=$2
	shift 2
	: >"$W/calls"
	: >"$W/go.log"
	if [ "$inner" = 1 ]; then
		PATH="$W/shim:$PATH" GIT_REVIEW_GO_INNER=1 sh "$BIN/git-review" "$@" >/dev/null 2>&1
	else
		PATH="$W/shim:$PATH" sh "$BIN/git-review" "$@" >/dev/null 2>&1
	fi
	log=$(head -1 "$W/go.log" | cut -d: -f1)
	echo "--- $label: $(wc -l <"$W/calls" | tr -d ' ') llamadas  log=${log:-shell}"
	cat -n "$W/calls"
}

prepare
rm -f "$(git rev-parse --git-dir)/review-walkthrough/feature.md"
count "draft --offline shell" 1 walkthrough draft --offline feature

prepare
rm -f "$(git rev-parse --git-dir)/review-walkthrough/feature.md"
count "draft --offline go" 0 walkthrough draft --offline feature

prepare
gd=$(git rev-parse --git-dir)
mkdir -p "$gd/review-walkthrough" "$W/keep"
{
	printf '# Walkthrough\n\n## Heads-up\n\nNada delicado.\n\n'
	git -c core.quotePath=false diff --name-only main feature | grep -v '^\.review/' |
		awk '{ printf "## %d. %s\nwhy %s\n\n", NR, $0, $0 }'
} >"$W/keep/filled.md"
cp "$W/keep/filled.md" "$gd/review-walkthrough/feature.md"
count "draft --build shell" 1 walkthrough draft --build --offline feature

prepare
gd=$(git rev-parse --git-dir)
mkdir -p "$gd/review-walkthrough"
cp "$W/keep/filled.md" "$gd/review-walkthrough/feature.md"
count "draft --build go" 0 walkthrough draft --build --offline feature
