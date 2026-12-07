#!/usr/bin/env bash
# Compara `git review save` del shell y de Go: salida, código y el estado
# completo que queda (HEAD, refs, .git/config, índice, árbol de trabajo,
# comentarios, borradores y restos temporales).
# Uso: parity-save.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# Por caso: arma el estado, copia el repo, corre el shell (GIT_REVIEW_GO_INNER=1)
# y registra; restaura la copia en la misma ruta, corre Go y compara. Las fechas
# de git quedan fijas para que los dos commits del save tengan el mismo id.
set -u
BIN=$1 W=$2
# Ruta POSIX: en Git Bash, un C:/... partiría el PATH (':' separa entradas).
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
R=$W/r

state() { # state <archivo>: todo lo que save puede cambiar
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
		echo "## gitdir"
		cd "$gd" && find review-comments review-walkthrough review-saved-walkthrough 2>/dev/null | LC_ALL=C sort |
			while IFS= read -r f; do
				if [ -f "$f" ]; then printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"; else printf 'dir %s\n' "$f"; fi
			done
		echo "## restos"; find "$gd" -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' \) -printf '%f\n' | LC_ALL=C sort
	) >"$1" 2>&1
}

guard() { git review status --porcelain 2>/dev/null | sed -n 's/^guard\t//p'; }

# run <nombre> <esperado: go|fallback|shell> <args de git review...>
# TOKEN se reemplaza por el guard actual; BADTOKEN por uno que no coincide.
# Corre desde $PWD, que debe estar dentro de $R.
run() {
	local name=$1 want=$2; shift 2
	local tok args=() a here_dir=$PWD
	tok=$(guard)
	for a in "$@"; do
		case "$a" in
		TOKEN) args+=("$tok") ;;
		BADTOKEN) args+=("0123456789012345678901234567890123456789") ;;
		*) args+=("$a") ;;
		esac
	done
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	GIT_REVIEW_GO_INNER=1 git review "${args[@]}" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	: >"$W/go.log"
	git review "${args[@]}" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-44s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -10
		diff "$W/sh.err" "$W/go.err" | head -10
		diff "$W/sh.state" "$W/go.state" | head -20
	fi
}

# fresh [flags de start...]: repo nuevo con la review abierta y ediciones típicas.
fresh() {
	cd "$W" || exit 1
	repo "$R" 1
	git review start --offline "$@" feature >/dev/null 2>&1 || { echo "no arrancó: $*"; exit 1; }
	printf 'edited\n' >>src/f1.txt
	printf 'new\n' >brand-new.txt
	git add brand-new.txt
	printf 'untracked\n' >loose.txt
}

fresh; run "walk, humano" go save
fresh; run "walk, --porcelain" go save --porcelain
fresh; run "walk, --expect-state --porcelain" go --expect-state TOKEN save --porcelain
fresh; run "walk, --expect-state humano" go --expect-state TOKEN save
fresh --no-walk; run "whole" go save
fresh --keys; run "walk --keys" go save
fresh; mkdir -p src/deep; cd src/deep && run "desde un subdirectorio" go save; cd "$R" || exit 1
fresh; git checkout -q -- src/f1.txt; git rm -q --cached brand-new.txt; rm -f brand-new.txt loose.txt
run "sin ediciones" go save
fresh; printf 'build/\n*.log\n' >.git/info/exclude; mkdir -p build; printf 'x\n' >build/out.txt; printf 'l\n' >debug.log
run "con ignorados que no chocan" go save

# Un ignorado donde main tiene un archivo trackeado: el switch lo pisaría.
fresh; printf 'docs/f1.txt\n' >.git/info/exclude; git rm -q --cached docs/f1.txt
run "ignorado que choca con el destino" fallback save

fresh; git review comments add --document local --text 'Nota privada.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
run "con un comentario local (contexto)" go save
fresh; git review comments add --document local --text 'Otra nota.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
run "comentario local, --expect-state --porcelain" go --expect-state TOKEN save --porcelain

fresh; gd=$(git rev-parse --absolute-git-dir); mkdir -p "$gd/review-walkthrough"
printf '# Walkthrough\n\n## 1. src/f3.txt\nMío.\n' >"$gd/review-walkthrough/feature.md"
run "con borrador del revisor" go save
fresh; gd=$(git rev-parse --absolute-git-dir); mkdir -p "$gd/review-walkthrough" "$gd/review-saved-walkthrough"
printf '# Walkthrough\n\n## 1. src/f3.txt\nMío.\n' >"$gd/review-walkthrough/feature.md"
printf 'viejo\n' >"$gd/review-saved-walkthrough/feature.md"
run "borrador que reemplaza uno huérfano" go save
fresh; gd=$(git rev-parse --absolute-git-dir); mkdir -p "$gd/review-walkthrough" "$gd/review-saved-walkthrough"
printf '# Walkthrough\n\n## 1. src/f3.txt\nMío.\n' >"$gd/review-walkthrough/feature.md"
printf 'reclamado\n' >"$gd/review-saved-walkthrough/feature.md"
git branch -q review-saved/other main
git config branch.review-saved/other.reviewdraft feature; git config branch.review-saved/other.reviewdraftfiled 1
run "borrador reclamado por otra pausada" fallback save

fresh; git branch -q review-saved/feature main
run "la rama guardada ya existe" fallback save
fresh; git worktree add -q "$W/other-wt" main
run "rama de retorno en otro worktree" fallback save
git worktree remove --force "$W/other-wt"
fresh; mkdir -p nested && git -C nested init -q && printf 'n\n' >nested/n.txt
run "repo anidado sin trackear" fallback save
fresh --step; run "step" fallback save
fresh; run "token que no coincide" fallback --expect-state BADTOKEN save --porcelain
fresh; run "save -h" shell save -h
fresh; run "save con argumento inválido" shell save --bogus

cd "$W" || exit 1
repo "$R" 1
git review compare main feature >/dev/null 2>&1 || { echo "compare no arrancó"; exit 1; }
printf 'note\n' >>src/f2.txt
run "compare" go save
git switch -q main 2>/dev/null
run "fuera de una review" fallback save

echo "fallas: $fails"
[ "$fails" -eq 0 ]
