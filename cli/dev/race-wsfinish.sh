#!/usr/bin/env bash
# Carreras de custodia del cierre a un repositorio de salida: un git falso
# hace fallar o cambia algo en un punto del finish (la cola, la repetición en
# la salida, el Shared preparado) o del abort. Cada caso corre con el shell y
# con Go desde la misma copia y compara el código, el stderr y lo que queda:
# las claves del cierre, la cola en el gitdir, los locks, la entrega y el
# resultado de comentarios, y la salida retenida.
# Se llama a bin/git-review con sh: `git review` antepondría su exec-path al
# PATH y saltearía el git falso.
# Uso: race-wsfinish.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
set -u
case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*)
	# Go lanza git con CreateProcess, que no ejecuta un git falso escrito en sh.
	echo "race-wsfinish.sh corre sólo en Linux (en Windows Go no ve el git falso)" >&2; exit 2 ;;
esac
BIN=$1 W=$2
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
export XDG_STATE_HOME="$W/state"
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
R=$W/r fails=0 real_git=$(command -v git)

mkdir "$W/shim"
cat >"$W/shim/git" <<'EOF'
#!/bin/sh
# RACE_FAULT elige el punto: la primera vez que pasa, deja la marca.
hit() { [ -f "$RACE_HIT" ] && return 1; echo hit >"$RACE_HIT"; }
case "$RACE_FAULT:$*" in
pack:*pack-objects*) hit && exit 7 ;;
replay:*index-pack*) hit && exit 7 ;;
shared:*' fetch '*) hit && printf 'Cambio tardío.\n' >>"$(cat "$RACE_SHARED")" ;;
unset:*'--unset-all '*reviewworkspacefinish) hit && exit 7 ;;
undoref:*'update-ref -d refs/review-undo/'*) hit && exit 7 ;;
esac
exec "$RACE_GIT" "$@"
EOF
chmod +x "$W/shim/git"

# El oráculo v0.11.0 todavía nombra `workspace resume`. Go sugiere finish --resume.
norm() { sed -E 's#(finish|source|workspace-edits|finish-undo)\.[A-Za-z0-9]{6}#\1.RAND#g; s#(review-comments/results/[0-9a-f]{40,64}/)[0-9a-f]{40,64}#\1GEN#g; s#git review workspace resume <new-directory> from this output#git review finish --resume from the original review#g; s#git review workspace resume <new-directory> can retry from this output#git review finish --resume can retry it#g'; }

state() { # state <archivo>
	(
		cd "$R" || exit 1
		echo "## config"; git config --get-regexp '^branch\.review/feature\.reviewworkspace' | norm
		echo "## refs"; git for-each-ref --format='%(refname)' refs/review-undo/
		echo "## gitdir"
		cd .git && find . \( -name 'workspace-edits.*' -o -name '*.lock' -o -name delivery -o -name current \
			-o -name 'finish-undo.*' -o -name 'shared.md' -o -name 'local.md' \) -print | norm | LC_ALL=C sort
		echo "## salidas"
		find "$W/state/git-review/finishes" -mindepth 1 -maxdepth 2 2>/dev/null | norm | LC_ALL=C sort
		for d in "$W"/state/git-review/finishes/*/edits; do
			[ -d "$d/.git" ] || continue
			cat "$d/.git/review-workspace-finish/progress" 2>/dev/null
			git -C "$d" status --porcelain=v1 --untracked-files=all
		done
	) >"$1" 2>&1
}

# open: review en un checkout administrado con una edición y comentarios.
open() {
	cd "$W" || exit 1
	rm -rf "$W/state"
	repo "$R" 1
	local out
	out=$(GIT_REVIEW_GO_INNER=1 git review start --isolated --offline feature 2>/dev/null) || { echo "no arrancó"; exit 1; }
	C=$(printf '%s\n' "$out" | sed -n 's/^review-checkout\t//p')
	cd "$C" || exit 1
	printf 'edited\n' >>src/f1.txt
	git review comments add --document local --text 'Privada.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
	git review comments add --document shared --text 'Pública.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
	local ctx
	ctx=$(git -C "$R" config branch.review/feature.reviewcommentssession)
	printf '%s\n' "$R/.git/review-comments/sessions/$ctx/shared.md" >"$W/shared-path"
}

# case_ <falla> <args de finish...>: shell y Go desde la misma copia.
case_() {
	local fault=$1; shift
	local name="$fault $*"
	rm -rf "$W/backup"; mkdir "$W/backup"; cp -a "$R" "$W/backup/r"; cp -a "$W/state" "$W/backup/state"
	local side
	for side in sh go; do
		if [ "$side" = go ]; then
			cd "$W" && rm -rf "$R" "$W/state" && cp -a "$W/backup/r" "$R" && cp -a "$W/backup/state" "$W/state" || exit 1
		fi
		cd "$C" || exit 1
		rm -f "$W/hit"; : >"$W/go.log"
		local inner=''
		[ "$side" = sh ] && inner=1
		env ${inner:+GIT_REVIEW_GO_INNER=1} PATH="$W/shim:$PATH" RACE_GIT=$real_git RACE_HIT=$W/hit RACE_FAULT=$fault \
			RACE_SHARED=$W/shared-path sh "$BIN/git-review" finish "$@" >"$W/$side.out" 2>"$W/$side.err"
		echo $? >"$W/$side.rc"
		[ -f "$W/hit" ] && echo hit >>"$W/$side.rc"
		norm <"$W/$side.out" >"$W/$side.o"; norm <"$W/$side.err" >"$W/$side.e"
		state "$W/$side.state"
	done
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	if cmp -s "$W/sh.rc" "$W/go.rc" && cmp -s "$W/sh.o" "$W/go.o" && cmp -s "$W/sh.e" "$W/go.e" &&
		cmp -s "$W/sh.state" "$W/go.state" && grep -q hit "$W/go.rc" && [ "$got" != fallback ]; then
		printf 'ok    %-28s rc=%s %s | %s\n' "$name" "$(head -1 "$W/go.rc")" "$(cat "$W/go.log")" "$(tail -1 "$W/go.e")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-28s rc sh=%s go=%s log=%s\n' "$name" "$(tr '\n' ' ' <"$W/sh.rc")" "$(tr '\n' ' ' <"$W/go.rc")" "$(cat "$W/go.log")"
		diff "$W/sh.o" "$W/go.o" | head -10
		diff "$W/sh.e" "$W/go.e" | head -10
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
}

open; case_ pack
open; case_ replay
open; case_ shared
open; GIT_REVIEW_GO_INNER=1 git review finish >/dev/null 2>&1 || { echo "finish falló"; exit 1; }
case_ unset --abort
open; GIT_REVIEW_GO_INNER=1 git review finish >/dev/null 2>&1 || { echo "finish falló"; exit 1; }
case_ undoref --abort
echo "fallas: $fails"
[ "$fails" -eq 0 ]
