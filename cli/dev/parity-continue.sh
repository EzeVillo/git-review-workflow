#!/usr/bin/env bash
# Compara `git review continue` del shell y de Go: salida, código y el estado
# completo que queda (HEAD, refs, .git/config, índice, árbol de trabajo,
# comentarios, borradores y restos temporales).
# Uso: parity-continue.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# Por caso: arma una review guardada, copia el repo, corre el shell
# (GIT_REVIEW_GO_INNER=1) y registra; restaura la copia en la misma ruta, corre
# Go y compara. El save de preparación lo hace el shell, para que los dos
# continue partan del mismo estado. TOKEN sale de `list --porcelain`
# (continue-guard), no del guard de status.
set -u
BIN=$1 W=$2
# Ruta POSIX: en Git Bash, un C:/... partiría el PATH (':' separa entradas).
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
eval "$(sed -n '/^subrepo()/,/^}/p' "$here/parity-start.sh")"
CHILD=$W/child
eval "$(sed -n '/^fresh()/,/^}/p;/^fresh_detached()/,/^}/p;/^fresh_steps()/,/^}/p' "$here/parity-save.sh")"
R=$W/r

state() { # state <archivo>: todo lo que continue puede cambiar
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
		echo "## submódulos"; git submodule status 2>&1
	) >"$1" 2>&1
}

# El token de continue es el continue-guard de list, no el guard de status.
guard() { git review list --porcelain 2>/dev/null | sed -n 's/^continue-guard\t//p'; }

# run <nombre> <esperado: go|fallback|shell|go+reply-shell> <args de git review...>
# TOKEN se reemplaza por el continue-guard actual; BADTOKEN por uno que no coincide.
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
		diff "$W/sh.out" "$W/go.out" | head -20
		diff "$W/sh.err" "$W/go.err" | head -10
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
}

# Una modificación staged, encima del archivo nuevo staged, la edición unstaged
# y el archivo suelto que deja fresh.
stage_more() {
	printf 'staged\n' >>src/f2.txt
	git add src/f2.txt
}

save_review() {
	GIT_REVIEW_GO_INNER=1 git review save >/dev/null 2>&1 || { echo "save falló"; exit 1; }
}

# prep [flags de start...]: review guardada por el shell, con ediciones.
prep() {
	fresh "$@"
	stage_more
	save_review
}

prep_steps() {
	fresh_steps "${1:-}"
	printf 'staged\n' >>src/f3.txt
	git add src/f3.txt
	save_review
}

prep; run "walk, humano" go continue
prep; run "walk, --porcelain" go continue --porcelain
prep; run "walk, --expect-state --porcelain" go --expect-state TOKEN continue --porcelain
prep --no-walk; run "whole, humano" go continue
prep --no-walk; run "whole, --porcelain" go continue --porcelain
prep --no-walk; run "whole, --expect-state --porcelain" go --expect-state TOKEN continue --porcelain
prep --step; run "step, humano" go continue
prep --step; run "step, --porcelain" go continue --porcelain
prep --step; run "step, --expect-state --porcelain" go --expect-state TOKEN continue --porcelain
prep_steps 2; run "step cursor en el medio" go continue

fresh
git review comments add --document local --text 'Nota privada.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
stage_more
save_review
run "con un comentario local" go continue

fresh
gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$gd/review-walkthrough"
printf '# Walkthrough\n\n## 1. src/f3.txt\nMío.\n' >"$gd/review-walkthrough/feature.md"
stage_more
save_review
run "con borrador archivado" go continue

prep; mkdir -p src/deep; cd src/deep && run "desde un subdirectorio" go continue; cd "$R" || exit 1

prep
git branch -q review-saved/other main
run "continue feature con dos guardadas" go continue feature
prep
run "continue feature --porcelain" go continue feature --porcelain

prep; run "token que no coincide" go --expect-state BADTOKEN continue --porcelain

fresh --step
git config branch.review/feature.reviewstep 1
stage_more
save_review
: >"$W/go.log"
git review continue >"$W/go.out" 2>"$W/go.err"; gorc=$?
legacy='error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review forget --saved'
if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ "$(cat "$W/go.err")" = "$legacy" ] && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "step numerico" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s log=%s\n' "step numerico" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi

# Tras un save desde HEAD separado, continue reabre review/<src> (no vuelve
# al commit: eso lo hace un abort posterior). El --detach es sólo el undo.
prep_detached() {
	fresh_detached "$@"
	stage_more
	save_review
}
prep_detached; run "HEAD separado, walk" go continue
prep_detached --no-walk; run "HEAD separado, whole" go continue
prep_detached --step; run "HEAD separado, step" go continue
prep_detached
hook=$(git rev-parse --git-path hooks/post-checkout)
mkdir -p "$(dirname "$hook")"
printf '#!/bin/sh\nprintf "checkout hook refused\\n" >&2\nexit 1\n' >"$hook"
chmod +x "$hook"
rm -f loose.txt
run "HEAD separado, hook al reabrir" go-error continue

# Submódulos (subrepo de parity-start.sh): la review guardada por el shell
# avanza el gitlink; continue vuelve a abrir la punta y repone las ediciones.
subprep() { # subprep [flags de start...]
	cd "$W" || exit 1
	subrepo
	git review start --offline "$@" feature >/dev/null 2>&1 || { echo "no arrancó: $*"; exit 1; }
	printf 'edited\n' >>src/f1.txt
	stage_more
	git -C deps/child checkout --quiet "$(git -C "$CHILD" rev-parse HEAD)"
	save_review
	git submodule update --quiet
}
subprep; run "submódulo, walk" go continue
subprep --no-walk; run "submódulo, whole --porcelain" go continue --porcelain
subprep --step; run "submódulo, step" go continue
cd "$W" && subrepo && git config submodule.recurse true
git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó"; exit 1; }
stage_more
save_review
run "submodule.recurse" go continue
subprep
printf 'tocado\n' >deps/child/version
run "submódulo con cambios en el hijo" fallback continue

fresh; run "ninguna review guardada" fallback continue

prep
git branch -q review/feature main
run "review ya activa" fallback continue

fresh
gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$gd/review-walkthrough"
printf '# Walkthrough\n\n## 1. src/f3.txt\nMío.\n' >"$gd/review-walkthrough/feature.md"
stage_more
save_review
printf 'otro\n' >"$gd/review-walkthrough/feature.md"
run "borrador que chocaría" fallback continue

# Compare: una comparación guardada por el shell se retoma igual.
cmpprep() { # cmpprep [flags de compare...]
	cd "$W" || exit 1
	repo "$R" 1
	git review compare "$@" main feature >/dev/null 2>&1 || { echo "compare no arrancó: $*"; exit 1; }
}
cmpprep; save_review; run "compare walk" go continue
cmpprep; save_review; run "compare walk, --porcelain" go continue --porcelain
cmpprep; save_review; run "compare, --expect-state --porcelain" go --expect-state TOKEN continue --porcelain
cmpprep --no-walk; save_review; run "compare whole" go continue
cmpprep --step; save_review; run "compare --step" go continue
cmpprep --step; git review next >/dev/null 2>&1; save_review; run "compare --step, cursor movido" go continue --porcelain
cmpprep; git review comments add --document local --text 'Nota de compare.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
save_review; run "compare con un comentario local" go continue

echo "fallas: $fails"
[ "$fails" -eq 0 ]
