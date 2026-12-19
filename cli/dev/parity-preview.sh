#!/usr/bin/env bash
# Compara `git review preview` del shell y de Go: salida, código y que el
# repo no cambie (índice, árbol, temporales review-preview-* y *.review.*).
# El step numérico vuelve al shell. reviewstep=tip se resuelve en Go.
# Uso: parity-preview.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
set -u
BIN=$1 W=$2
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config" XDG_STATE_HOME="$W/state"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
fails=0
C=
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
eval "$(sed -n '/^fresh()/,/^}/p' "$here/parity-save.sh")"
eval "$(sed -n '/^open()/,/^}/p' "$here/parity-managed.sh")"
R=$W/r

state() {
	(
		cd "$R" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## config"; cat "$gd/config"
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
		done
		echo "## restos"
		find "$gd" \( -name '*.review.*' -o -name 'review-preview-*' \) -printf '%f\n' | LC_ALL=C sort
		if [ -n "${C:-}" ] && [ -d "$C" ]; then
			echo "## checkout"
			cgd=$(git -C "$C" rev-parse --absolute-git-dir)
			echo "co $(git -C "$C" symbolic-ref -q HEAD || git -C "$C" rev-parse HEAD)"
			git -C "$C" ls-files --stage
			git -C "$C" status --porcelain=v1 --untracked-files=all --ignored
			find "$cgd" \( -name '*.review.*' -o -name 'review-preview-*' \) -printf '%f\n' | LC_ALL=C sort
		fi
	) >"$1" 2>&1
}

run() {
	local name=$1 want=$2; shift 2
	local here_dir=$PWD
	rm -rf "$W/backup" "$W/backup-c"
	cp -a "$R" "$W/backup"
	if [ -n "${C:-}" ] && [ -d "$C" ]; then
		case "$C/" in
		"$R/"*) ;;
		*) cp -a "$C" "$W/backup-c" ;;
		esac
	fi
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" || exit 1
	rm -rf "$R" && cp -a "$W/backup" "$R" || exit 1
	if [ -d "$W/backup-c" ]; then rm -rf "$C" && cp -a "$W/backup-c" "$C"; fi
	cd "$here_dir" || exit 1
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-52s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-52s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -40
		diff "$W/sh.err" "$W/go.err" | head -15
		diff "$W/sh.state" "$W/go.state" | head -20
	fi
}

begin() { C=; fresh "$@"; }
quiet() { # quiet: saca las ediciones de fresh para que el snapshot coincida con la punta
	git checkout -q -- src/f1.txt
	git rm -q --cached brand-new.txt
	rm -f brand-new.txt loose.txt
}

begin; run "walk, con correcciones" go preview
begin; run "walk, --stat" go preview --stat
begin --no-walk; run "whole, con correcciones" go preview
begin --no-walk; run "whole, --stat" go preview --stat
begin --no-walk; run "whole, --stat repetido" go preview --stat --stat
begin --step; run "step tip, con correcciones" go preview
begin --step; run "step tip, --stat" go preview --stat
begin --no-walk; quiet; run "whole, sin cambios" go preview
begin --no-walk; quiet; run "whole, sin cambios, --stat" go preview --stat
begin --step; quiet; run "step tip, sin cambios" go preview
begin; mkdir -p src/deep; cd src/deep && run "desde un subdirectorio" go preview; cd "$R" || exit 1
begin --no-walk; mkdir -p nested && git -C nested init -q && printf 'n\n' >nested/n.txt
run "repo anidado sin trackear" go preview --stat

begin; git reset -q --hard && git switch -q main || { echo "no pude salir de la review"; exit 1; }
run "fuera de una review" go preview
begin; git switch -q --detach || { echo "detach falló"; exit 1; }
run "HEAD separado" go preview
begin; git config branch.review/feature.reviewresume conflict
run "finish a medio conflicto" go preview
begin; git config --unset branch.review/feature.reviewsource
run "sin metadatos" go preview
begin --step; git config branch.review/feature.reviewstep 2
: >"$W/go.log"
git review preview >"$W/go.out" 2>"$W/go.err"; gorc=$?
legacy='error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review abort'
if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ "$(cat "$W/go.err")" = "$legacy" ] && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "step numérico" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s log=%s\n' "step numérico" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi
begin --step; git config branch.review/feature.reviewstep 2
: >"$W/go.log"
git review preview --stat >"$W/go.out" 2>"$W/go.err"; gorc=$?
if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ "$(cat "$W/go.err")" = "$legacy" ] && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "step numérico, --stat" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s log=%s\n' "step numérico, --stat" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi

open; run "administrado, walk" go preview
open --no-walk; run "administrado, whole, --stat" go preview --stat
open --step; run "administrado, step tip" go preview
open; git switch -q --detach; run "administrado, fuera de la review" go preview

begin; run "ayuda" go preview -h
begin; run "argumento de más" go preview --bogus
begin; run "stat y otra cosa" go preview --stat bogus
mkdir -p "$W/empty"; cd "$W/empty" && run "fuera de un repo" go preview
cd "$W/empty" && run "ayuda fuera de un repo" go preview -h

echo "fallas: $fails"
[ "$fails" -eq 0 ]
