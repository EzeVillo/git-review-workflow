#!/usr/bin/env bash
# Compara `git review start` del shell y de Go con worktrees enlazados: desde
# uno enlazado (offline y con red) y desde el principal cuando hay otros.
# Uso: parity-worktree.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# El worktree enlazado vive en $R/wt (ignorado en el principal), así que la
# copia de seguridad de $R lleva los dos y sus rutas absolutas siguen valiendo
# al restaurarla en el mismo lugar. El estado suma los dos checkouts: HEAD,
# índice, status y archivos de cada uno, las refs de cada uno (las
# compartidas y las por worktree), la config común y los comentarios y
# borradores de los dos gitdirs. Normaliza como parity-start.sh.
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
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
R=$W/r
ORIGIN=$W/origin.git

state() { # state <archivo>
	(
		cd "$R" || exit 1
		sid=$(git config --get-regexp 'reviewcommentssession$' 2>/dev/null | awk 'NR==1 { print $2 }' || true)
		cid=$(git config --get-regexp 'reviewcommentscontext$' 2>/dev/null | awk 'NR==1 { print $2 }' || true)
		filt() {
			local expr=()
			[ -n "$sid" ] && expr+=(-e "s/$sid/SESSION/g")
			[ -n "$cid" ] && expr+=(-e "s/$cid/CONTEXT/g")
			expr+=(-e $'s/^created\t.*/created\tTIME/')
			sed "${expr[@]}" "$1"
		}
		echo "## config"
		filt "$(git rev-parse --git-common-dir)/config"
		for d in "$R" "$R/wt"; do
			[ -e "$d/.git" ] || continue
			(
				cd "$d" || exit 1
				gd=$(git rev-parse --absolute-git-dir)
				echo "### checkout ${d#"$W"/}"
				echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
				echo "## refs"
				git for-each-ref --format='%(refname) %(objectname)' | while read -r ref oid; do
					case "$ref" in
					refs/worktree/review-start/*)
						canon=$(git cat-file -p "$oid" | grep -v -e '^author ' -e '^committer ' | git hash-object --stdin)
						case "$ref" in
						refs/worktree/review-start/pending/*) ref=refs/worktree/review-start/pending/TOKEN ;;
						esac
						printf '%s %s\n' "$ref" "$canon"
						;;
					*) printf '%s %s\n' "$ref" "$oid" ;;
					esac
				done
				echo "## index"; git ls-files --stage
				echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
				echo "## worktree"
				find . \( -path ./.git -o -path ./wt \) -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
					printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
				done
				echo "## gitdir"
				(cd "$gd" && find review-comments review-walkthrough review-saved-walkthrough 2>/dev/null | LC_ALL=C sort) |
					while IFS= read -r f; do
						show=$f
						[ -n "$sid" ] && show=${show//$sid/SESSION}
						[ -n "$cid" ] && show=${show//$cid/CONTEXT}
						if [ -f "$gd/$f" ]; then
							printf '%s %s\n' "$(filt "$gd/$f" | git hash-object --stdin)" "$show"
						else
							printf 'dir %s\n' "$show"
						fi
					done
				echo "## restos"
				find "$gd" -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' -o -name 'start.*' \) -printf '%f\n' | LC_ALL=C sort
			)
		done
	) >"$1" 2>&1
}

norm_out() { sed -E $'s/^(start-prepared\t)[0-9a-f]+/\\1TOKEN/' "$1"; }

# run <nombre> <esperado: go|fallback|shell> <args de git review...>
# Corre desde $PWD, que debe estar dentro de $R.
run() {
	local name=$1 want=$2; shift 2
	local here_dir=$PWD got
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	norm_out "$W/sh.out" >"$W/sh.norm"
	norm_out "$W/go.out" >"$W/go.norm"
	# La vista temporal del shell aparece en los errores de fetch con su nombre al azar.
	sed -E 's#tmp\.[A-Za-z0-9]{6,}#tmp.XXXXXX#g' "$W/sh.err" >"$W/sh.errn"
	sed -E 's#tmp\.[A-Za-z0-9]{6,}#tmp.XXXXXX#g' "$W/go.err" >"$W/go.errn"
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.norm" "$W/go.norm" && cmp -s "$W/sh.errn" "$W/go.errn" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-48s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-48s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.norm" "$W/go.norm" | head -30
		diff "$W/sh.errn" "$W/go.errn" | head -15
		diff "$W/sh.state" "$W/go.state" | head -40
	fi
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
}

# wtrepo <con-walkthrough:0|1> [red:0|1]: el repo de parity-status.sh con un
# worktree enlazado en $R/wt sobre la rama other (en main). Queda en $R/wt.
wtrepo() {
	rm -rf "$ORIGIN"
	repo "$R" "$1"
	printf '/wt/\n' >>"$(git rev-parse --git-path info/exclude)"
	if [ "${2:-0}" = 1 ]; then
		git init --quiet --bare "$ORIGIN"
		git remote add origin "$ORIGIN"
		git push --quiet origin main feature
	fi
	git worktree add --quiet -b other wt main
	cd "$R/wt" || exit 1
}

draft() { # draft <contenido printf>: en el gitdir del checkout actual
	local gd; gd=$(git rev-parse --absolute-git-dir)
	mkdir -p "$gd/review-walkthrough"
	# shellcheck disable=SC2059 # el formato es el contenido
	printf "$1" >"$gd/review-walkthrough/feature.md"
}

# ── Desde un worktree enlazado, offline ──────────────────────────────────────

wtrepo 1
run "enlazado, walk" go start --offline feature
run "enlazado, --no-walk" go start --offline --no-walk feature
run "enlazado, step" go start --offline --step feature
run "enlazado, prepare" go start --prepare --offline feature
run "enlazado, base explícita" go start --offline --base main feature
run "enlazado, --from" go start --offline --from feature~1 feature
cd src && run "enlazado, desde un subdirectorio" go start --offline feature
cd "$R/wt" || exit 1
wtrepo 0
run "enlazado, sin walkthrough" go start --offline feature
draft '# Mi orden\n\n## 1. lib/f2.txt\nEmpiezo acá.\n> key\n\n## 2. src/f1.txt\nDespués.\n'
run "enlazado, borrador del revisor" go start --offline feature
wtrepo 1
(cd "$R" && draft '# Del principal\n\n## 1. src/f3.txt\nNo es de este checkout.\n')
run "enlazado, borrador sólo en el principal" go start --offline feature
wtrepo 1
git -C "$R" switch --quiet feature
run "enlazado, la fuente abierta en el principal" go start --offline feature
wtrepo 1
git -C "$R" config reviewworkflowlocal.feature.reviewed "$(git rev-parse main)"
run "enlazado, marca previa" go start --offline feature
run "enlazado, --delta" go start --offline --delta feature
# Un comments.md en la punta y un contexto de una review anterior del mismo
# worktree.
wtrepo 1
git switch --quiet feature
mkdir -p .review
printf '## 9. Manual question\n' >.review/comments.md
git add .review/comments.md
git commit --quiet -m comments
git switch --quiet other
run "enlazado, comments.md en la punta" go start --offline feature
GIT_REVIEW_GO_INNER=1 git review start --offline feature >/dev/null 2>&1
GIT_REVIEW_GO_INNER=1 git review comments add --document local --text 'Primera.' >/dev/null 2>&1
GIT_REVIEW_GO_INNER=1 git review abort >/dev/null 2>&1
run "enlazado, contexto anterior" go start --offline feature

# ── Desde un worktree enlazado, con red ──────────────────────────────────────

wtrepo 1 1
run "enlazado con red, walk" go start feature
run "enlazado con red, step" go start --step feature
run "enlazado con red, prepare" go start --prepare feature
run "enlazado con red, --from" go start --from main feature
git update-ref refs/worktree/marca "$(git rev-parse main)"
run "enlazado con red, base por worktree" go start --base refs/worktree/marca feature
git update-ref -d refs/worktree/marca
git -C "$R" update-ref refs/worktree/marca "$(git rev-parse main)"
# La ref es del principal: este checkout no la ve, y el rechazo
# «not found» sale en Go después del fetch (la review es completa).
run "enlazado con red, ref por worktree del principal" go start --base refs/worktree/marca feature
git -C "$R" update-ref -d refs/worktree/marca
run "enlazado con red, base HEAD" fallback start --base HEAD feature
run "enlazado con red, base main-worktree/" fallback start --base main-worktree/HEAD feature
run "enlazado con red, from worktrees/" fallback start --from worktrees/wt/HEAD feature
# Archivo suelto del gitdir común: la vista de Go no lo copia.
common=$(cd "$(git rev-parse --git-common-dir)" && pwd)
mkdir -p "$common/custom"
git rev-parse feature~1 >"$common/custom/checkpoint"
run "enlazado con red, pseudo-ref del gitdir" fallback start --from custom/checkpoint feature
rm -rf "$common/custom"
wtrepo 1 1
git -C "$R" pack-refs --all
run "enlazado con red, refs empaquetadas" go start feature
wtrepo 1 1
git config --add remote.origin.fetch '+refs/heads/main:refs/heads/main'
run "enlazado con red, refspec a una rama local" fallback start feature
wtrepo 1 1
git -C "$R" switch --quiet feature
printf 'otra\n' >>"$R/src/f1.txt"
git -C "$R" commit --quiet -am 'local adelantada'
run "enlazado con red, local distinta" go start feature

# ── Desde el principal, con otros worktrees ──────────────────────────────────

wtrepo 1
cd "$R" || exit 1
run "principal con un enlazado, walk" go start --offline feature
run "principal con un enlazado, step" go start --offline --step feature
git -C "$R/wt" switch --quiet feature
run "principal, la fuente abierta en el enlazado" go start --offline feature
wtrepo 1 1
cd "$R" || exit 1
run "principal con un enlazado, con red" go start feature
run "principal con un enlazado, prepare con red" go start --prepare feature

# ── Vuelve al shell o ni entra ───────────────────────────────────────────────

wtrepo 1
GIT_REVIEW_GO_INNER=1 git -C "$R" review start --offline feature >/dev/null 2>&1
run "enlazado, la review abierta en el principal" go start --offline feature
wtrepo 1
printf 'sucio\n' >>src/f1.txt
run "enlazado, árbol sucio" fallback start --offline feature
wtrepo 1
git switch --quiet --detach
run "enlazado, HEAD separado" go start --offline feature
wtrepo 1
run "enlazado, llaves" fallback start 'feature@{0}'

printf 'fallas: %s\n' "$fails"
exit "$fails"
