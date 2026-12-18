#!/usr/bin/env bash
# Compara `git review clean` del shell y de Go: salida, código y el estado
# que queda (HEAD, refs, config, índice, árbol, comentarios y restos).
# Uso: parity-clean.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# Por caso: arma la review con el mismo binario, copia el repo, corre el
# shell (GIT_REVIEW_GO_INNER=1) y registra; restaura la copia, corre Go y
# compara. Un step numérico que se borraría, un journal y un checkout de
# salida enlazado al origen vuelven al shell: el log tiene que decir fallback.
# La salida independiente y el checkout administrado se aceptan en Go.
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
eval "$(sed -n '/^fresh()/,/^}/p;/^fresh_steps()/,/^}/p' "$here/parity-save.sh")"
eval "$(sed -n '/^open()/,/^}/p' "$here/parity-managed.sh")"
R=$W/r

norm_gen() { sed -E 's#(review-comments/results/[0-9a-f]{40,64}/)[0-9a-f]{40,64}#\1GEN#g'; }

state() {
	(
		cd "$R" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## refs"
		git for-each-ref --format='%(refname) %(objectname)' | while IFS= read -r line; do
			ref=${line%% *}
			oid=${line#* }
			case "$ref" in
			refs/worktree/review-*/comments/*)
				body=$(git cat-file -p "$oid" | sed -E 's/^(author|committer) (.*) [0-9]+ [+-][0-9]+$/\1 \2 DATE/')
				printf '%s %s\n' "$ref" "$(printf '%s\n' "$body" | git hash-object --stdin)"
				;;
			*) printf '%s\n' "$line" ;;
			esac
		done
		echo "## config"; cat "$gd/config"
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
		done
		echo "## gitdir"
		cd "$gd" && find review-comments review-walkthrough review-saved-walkthrough 2>/dev/null |
			while IFS= read -r f; do
				show=$(printf '%s' "$f" | norm_gen)
				if [ -f "$f" ]; then
					if printf '%s' "$f" | grep -Eq 'review-comments/results/[0-9a-f]{40,64}/current$'; then
						sum=$(sed -E 's/^[0-9a-f]{40,64}$/GEN/' "$f" | git hash-object --stdin)
					else
						sum=$(git hash-object --no-filters -- "$f")
					fi
					printf '%s %s\n' "$sum" "$show"
				else
					printf 'dir %s\n' "$show"
				fi
			done | LC_ALL=C sort
		echo "## restos"; find "$gd" -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' -o -name 'review-preview-*' \) -printf '%f\n' | LC_ALL=C sort
		echo "## extra"
		if [ -n "${C:-}" ] && [ -d "$C" ]; then
			echo "co $(git -C "$C" symbolic-ref -q HEAD || git -C "$C" rev-parse HEAD)"
			git -C "$C" status --porcelain=v1 --untracked-files=all --ignored
		fi
		if [ -d "$W/wt" ]; then
			echo "wt $(git -C "$W/wt" symbolic-ref -q HEAD || git -C "$W/wt" rev-parse HEAD)"
			git -C "$W/wt" status --porcelain=v1 --untracked-files=all --ignored
			wgd=$(git -C "$W/wt" rev-parse --absolute-git-dir)
			find "$wgd/review-comments" -printf '%P\n' 2>/dev/null | LC_ALL=C sort
		fi
		if [ -d "$W/delivery" ]; then
			echo "## delivery"
			git -C "$W/delivery" rev-parse --show-toplevel
			git -C "$W/delivery" rev-parse HEAD
			git -C "$W/delivery" rev-parse refs/review-workspace/finish-tip
			git -C "$W/delivery" rev-parse 'refs/review-workspace/finish-tree^{tree}'
			git -C "$W/delivery" write-tree
			git -C "$W/delivery" config --local --get-regexp '^reviewworkspace\.' || true
		fi
	) >"$1" 2>&1
}

# run <nombre> <esperado: go|fallback|go-error|shell> <args de git review...>
run() {
	local name=$1 want=$2; shift 2
	local here_dir=$PWD
	rm -rf "$W/backup" "$W/backup-wt" "$W/backup-c"
	cp -a "$R" "$W/backup"
	if [ -d "$W/wt" ]; then cp -a "$W/wt" "$W/backup-wt"; fi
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
	if [ -d "$W/backup-wt" ]; then rm -rf "$W/wt" && cp -a "$W/backup-wt" "$W/wt"; fi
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
		diff "$W/sh.out" "$W/go.out" | head -20
		diff "$W/sh.err" "$W/go.err" | head -10
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
}

# begin [flags de start...]: review nueva. Suelta el checkout administrado y
# el worktree del caso anterior.
begin() { C=; rm -rf "$W/wt" "$W/delivery"; fresh "$@"; }

# isolated_out: salida independiente que verifica para review/feature. Hay que
# llamarla desde el repo de la review. No graba finishinput: desde otra rama
# no hace falta, y en la rama actual el shell lo exige.
isolated_out() {
	local out=$W/delivery gd tip sess tree top
	rm -rf "$out"
	git init -q "$out"
	gd=$(git rev-parse --absolute-git-dir)
	tip=$(git config branch.review/feature.reviewtip)
	sess=$(git config --get branch.review/feature.reviewcommentssession || true)
	git -C "$out" fetch -q "$PWD" "$tip:refs/review-workspace/finish-tip"
	tree=$(git rev-parse "$tip^{tree}")
	git -C "$out" update-ref refs/review-workspace/finish-tree "$tree"
	git -C "$out" config reviewworkspace.finishowner "$gd"
	git -C "$out" config reviewworkspace.finishsource review/feature
	if [ -n "$sess" ]; then git -C "$out" config reviewworkspace.finishsession "$sess"; fi
	top=$(git -C "$out" rev-parse --show-toplevel)
	git config branch.review/feature.reviewworkspacefinish "$top"
}

off() { git reset -q --hard && git switch -q main || { echo "no pude salir de la review"; exit 1; }; }

begin; run "abierta, rama actual" go clean
begin; off; run "abierta, desde main" go clean
begin --no-walk; off; run "whole, desde main" go clean
begin --step; off; run "step tip, desde main" go clean

begin; git branch -q review-fixes/feature HEAD; off; run "review y review-fixes" go clean
begin; git branch -q review-fixes/feature HEAD; off; run "keep-fixes" go clean --keep-fixes
begin; git branch -q review-fixes/feature HEAD; off; run "fixes-only" go clean --fixes-only
begin; git branch -q review-fixes/feature HEAD; run "fixes-only, sobre la review" go clean --fixes-only feature
begin; run "fixes-only, no hay" go clean --fixes-only
begin; off; run "keep-fixes, nombrada" go clean --keep-fixes feature
begin; off; run "nombrada" go clean feature
begin; run "rama que no existe" go clean no-such
begin; run "keep-fixes, rama que no existe" go clean --keep-fixes no-such
begin --no-walk; off; run "whole, nombrada" go clean feature

begin
git review comments add --document local --text 'Nota privada.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
git review comments add --document shared --text 'Nota compartida.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
off; run "comentarios local y shared" go clean

begin
tip=$(git rev-parse feature); prev=$(git rev-parse main)
git config reviewworkflow.feature.reviewed "$tip"
git config branch.review/feature.reviewprevreviewed "$prev"
off; run "devuelve el delta anterior" go clean
begin
git config reviewworkflow.feature.reviewed "$(git rev-parse feature)"
off; run "borra el delta sin anterior" go clean
begin
git config branch.review/feature.reviewlocal 1
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature)"
git config branch.review/feature.reviewprevreviewed "$(git rev-parse main)"
off; run "devuelve el delta local" go clean
begin
git config reviewworkflow.feature.reviewed "$(git rev-parse feature)"
git config branch.review/feature.reviewundoouthead "$(git rev-parse HEAD)"
off; run "terminada, conserva el delta" go clean

begin
git update-ref refs/review-undo/feature/1 HEAD
git update-ref refs/review-undo/feature/shared HEAD
git config branch.review/feature.reviewundohead "$(git rev-parse HEAD)"
git config branch.review/feature.reviewresume conflict
run "undo de la rama actual" go clean
begin
git update-ref refs/review-edits/feature/1 HEAD
git update-ref refs/review-edits/feature/next/1 HEAD
off; run "nombrada, conserva el banco anidado" go clean feature

begin; git review save >/dev/null 2>&1 || { echo "save falló"; exit 1; }
run "review guardada" go clean

begin; git branch -q review/other HEAD; off; run "dos reviews" go clean
begin; mkdir -p src/deep; cd src/deep && run "desde un subdirectorio" go clean; cd "$R" || exit 1
begin; off; mkdir -p src/deep; cd src/deep && run "desde main, subdirectorio" go clean; cd "$R" || exit 1

begin; git worktree add --quiet "$W/wt" main || { echo "worktree falló"; exit 1; }
run "worktree enlazado, review en el otro" go clean
# La review se abre en el worktree: la custodia vive en su gitdir, no en el
# del origen. Limpiar desde ahí tiene que borrarla.
cd "$W" || exit 1
C=
rm -rf "$W/wt"
repo "$R" 1
git switch -q --detach
git worktree add --quiet "$W/wt" main || { echo "worktree falló"; exit 1; }
cd "$W/wt" || exit 1
git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó en el worktree"; exit 1; }
git switch -q main || { echo "no pude volver a main en el worktree"; exit 1; }
run "worktree enlazado, borra" go clean

open; cd "$R" && run "administrado, desde el origen" go clean
open; run "administrado, sobre la review" go clean
open
git review comments add --document local --text 'En el checkout.' >/dev/null 2>&1 || { echo "comments add administrado falló"; exit 1; }
git switch -q --detach
cd "$R" && run "administrado, suelta, con comentario" go clean

begin --step; git config branch.review/feature.reviewstep 2
run "step numérico, sólo se saltea" go clean
begin --step; git config branch.review/feature.reviewstep 2; off
run "step numérico, se borraría" fallback clean

begin; git config branch.review/feature.reviewworkspacefinish "$W/nowhere"; off
run "carpeta borrada" go clean
begin; git config branch.review/feature.reviewworkspacefinish "$W/nowhere"
run "carpeta borrada, rama actual" go clean --keep-fixes feature

begin; off; isolated_out
run "salida cerrada, desde main" go clean
begin; isolated_out
git -C "$W/delivery" update-ref -d refs/review-workspace/finish-tree
run "salida sin snapshot" go clean --keep-fixes feature
begin
git config branch.review/feature.reviewworkspacepending "$W/pending"
run "conflicto pendiente, se saltea" go clean --keep-fixes feature

begin; off
git config branch.review/feature.reviewworkspacesourceundo "absent $W/nowhere"
git config branch.review/feature.reviewworkspacefinish "$W/nowhere"
run "cierre con journal" fallback clean
begin; off
mkdir -p "$W/delivery"
printf 'gitdir: /nowhere\n' >"$W/delivery/.git"
top=$(git -C "$W/delivery" rev-parse --show-toplevel 2>/dev/null || printf '%s' "$W/delivery")
git config branch.review/feature.reviewworkspacefinish "$top"
run "cierre hacia el origen" fallback clean

begin --no-walk
git review finish --workspace "$W/delivery" >/dev/null 2>&1 || { echo "finish en el lugar falló"; exit 1; }
run "vuelve al inicio" go clean --keep-fixes feature
begin --no-walk
git review finish --workspace "$W/delivery" >/dev/null 2>&1 || { echo "finish en el lugar falló"; exit 1; }
printf 'later\n' >>src/f1.txt
run "checkout cambiado" go clean --keep-fixes feature

open
rm -rf "$W/delivery"
git review finish --workspace "$W/delivery" >/dev/null 2>&1 || { echo "finish administrado falló"; exit 1; }
run "administrado, acepta el cierre" go clean --keep-fixes feature

begin; run "nombre con glob" fallback clean 'foo*'
begin; run "nombre con espacio" fallback clean 'a b'

begin; run "ayuda" go clean -h
begin; run "opción desconocida" go clean --bogus
begin; run "flags opuestas" go clean --keep-fixes --fixes-only
begin; run "argumento de más" go clean feature other
mkdir -p "$W/empty"; cd "$W/empty" && run "fuera de un repo" go-error clean
cd "$W/empty" && run "ayuda fuera de un repo" go clean -h

echo "fallas: $fails"
[ "$fails" -eq 0 ]
