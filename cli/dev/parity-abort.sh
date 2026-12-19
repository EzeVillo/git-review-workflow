#!/usr/bin/env bash
# Compara `git review abort` del shell y de Go: salida, código y el estado
# completo que queda (HEAD, refs, .git/config, índice, árbol de trabajo,
# comentarios y restos temporales).
# Uso: parity-abort.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# Por caso: abre la review con el shell, copia el repo, corre el shell
# (GIT_REVIEW_GO_INNER=1) y registra; restaura la copia en la misma ruta, corre
# Go y compara. El token es el guard de status, el mismo que manda la extensión.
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

# El componente de generación (results/<contexto>/<id>) y la fecha del lease
# de revisiones de compare no son reproducibles: se normalizan, como en
# parity-finish.sh.
norm_gen() { sed -E 's#(review-comments/results/[0-9a-f]{40,64}/)[0-9a-f]{40,64}#\1GEN#g'; }

state() { # state <archivo>: todo lo que abort puede cambiar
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
		echo "## restos"; find "$gd" -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' \) -printf '%f\n' | LC_ALL=C sort
		echo "## submódulos"; git submodule status 2>&1
	) >"$1" 2>&1
}

# El token de abort es el guard de status, no el continue-guard.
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
		diff "$W/sh.out" "$W/go.out" | head -20
		diff "$W/sh.err" "$W/go.err" | head -10
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
}

fresh; run "walk, humano" go abort
fresh; run "walk, --expect-state" go --expect-state TOKEN abort
fresh --no-walk; run "whole, humano" go abort
fresh --no-walk; run "whole, --expect-state" go --expect-state TOKEN abort
fresh --step; run "step, humano" go abort
fresh --step; run "step, --expect-state" go --expect-state TOKEN abort
fresh_steps 2; run "step cursor en el medio" go abort

fresh; run "token que no coincide" go --expect-state BADTOKEN abort
fresh --no-walk; run "whole, token que no coincide" go --expect-state BADTOKEN abort
fresh --step; run "step, token que no coincide" go --expect-state BADTOKEN abort

fresh
git review comments add --document local --text 'Nota privada.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
run "con un comentario local" go abort
fresh
git review comments add --document shared --text 'Nota compartida.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
run "con un comentario shared" go abort
fresh
git review comments add --document local --text 'Las dos.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
git review comments add --document shared --text 'También.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
run "con comentarios local y shared" go abort

fresh; mkdir -p src/deep; cd src/deep && run "desde un subdirectorio" go abort; cd "$R" || exit 1
fresh --step; mkdir -p src/deep; cd src/deep && run "step desde un subdirectorio" go abort; cd "$R" || exit 1

fresh; run "árbol sucio" go abort
fresh; git checkout -q -- src/f1.txt; git rm -q --cached brand-new.txt; rm -f brand-new.txt loose.txt
run "árbol limpio" go abort

# Hojas de edits y undo, la rama de fixes, y una hoja anidada que el shell conserva.
fresh --no-walk
git update-ref refs/review-edits/feature/1 HEAD
git update-ref refs/review-edits/feature/nested/1 HEAD
git update-ref refs/review-undo/feature/1 HEAD
git branch -q review-fixes/feature HEAD
run "edits, undo, fixes y hoja anidada" go abort

# Segunda pasada: el marcador vuelve al review anterior, no se borra.
fresh --no-walk
prev=$(git rev-parse main)
git config branch.review/feature.reviewprevreviewed "$prev"
run "restaura el delta anterior" go abort

fresh; printf 'build/\n*.log\n' >.git/info/exclude; mkdir -p build; printf 'x\n' >build/out.txt; printf 'l\n' >debug.log
run "con ignorados que no chocan" go abort
fresh; printf 'docs/f1.txt\n' >.git/info/exclude; git rm -q --cached docs/f1.txt
run "ignorado que choca con el destino" fallback abort

# Submódulos (subrepo de parity-start.sh): el gitlink avanza en la review.
subfresh() { # subfresh [flags de start...]
	cd "$W" || exit 1
	subrepo
	git review start --offline "$@" feature >/dev/null 2>&1 || { echo "no arrancó: $*"; exit 1; }
	printf 'edited\n' >>src/f1.txt
}
subfresh; run "submódulo, walk" go abort
subfresh --step; run "submódulo, step" go abort
subfresh; run "submódulo, --expect-state" go --expect-state TOKEN abort
cd "$W" && subrepo && git config submodule.recurse true
git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó"; exit 1; }
run "submodule.recurse" go abort
cd "$W" && subrepo && git config submodule.recurse true
git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó"; exit 1; }
git config diff.ignoreSubmodules all
printf 'tocado\n' >deps/child/version
run "submodule.recurse, hijo con cambios" fallback abort
subfresh; mkdir -p nested && git -C nested init -q && printf 'n\n' >nested/n.txt
run "repo anidado sin trackear" go abort

fresh; git branch -D main
run "sin rama de retorno" fallback abort
fresh; git switch -q --discard-changes main
run "fuera de una review" go abort
git switch -q --detach main; run "fuera de una review, HEAD separado" go abort
git switch -q --orphan vacia; run "fuera de una review, rama sin commits" go abort
git switch -q -f main; mkdir -p src/deep; cd src/deep && run "fuera de una review, subdirectorio" go abort; cd "$R" || exit 1
run "fuera de una review, token" fallback --expect-state BADTOKEN abort
# Un checkout administrado suelta el HEAD y conserva el árbol (parity-managed.sh
# cubre el caso real, en un worktree enlazado).
fresh; git config branch.review/feature.reviewworkspacepath "$W/no-such-workspace"
run "workspace administrado" go abort
# Sólo el cierre a workspace corta el abort; un finish a medio deshacer lo
# resuelve el verbo en shell.
fresh; git config branch.review/feature.reviewworkspacefinish x
run "cierre a workspace" go abort
fresh; git config branch.review/feature.reviewworkspacepending x
run "cierre a workspace sin resolver" go abort
fresh; git config branch.review/feature.reviewworkspacepending x
git config branch.review/feature.reviewworkspacefinish x
run "cierre a workspace, los dos" go abort
fresh; git config branch.review/feature.reviewresume conflict
run "finish en conflicto" fallback abort
fresh --step; git config branch.review/feature.reviewstep 1
run "step reviewstep numerico" fallback abort
fresh; git config branch.review/feature.reviewreturncommit "$(git rev-parse main)"
run "retorno a un commit" go abort
fresh_detached; run "HEAD separado, walk" go abort
fresh_detached --no-walk; run "HEAD separado, whole" go abort
fresh_detached --step; run "HEAD separado, step" go abort
fresh_detached; printf 'build/\n*.log\n' >.git/info/exclude; mkdir -p build; printf 'x\n' >build/out.txt; printf 'l\n' >debug.log
run "HEAD separado, ignorados sin choque" go abort
fresh_detached; printf 'docs/f1.txt\n' >.git/info/exclude; git rm -q --cached docs/f1.txt
run "HEAD separado, ignorado que choca" fallback abort
fresh_detached
hook=$(git rev-parse --git-path hooks/post-checkout)
mkdir -p "$(dirname "$hook")"
printf '#!/bin/sh\nprintf "checkout hook refused\\n" >&2\nexit 1\n' >"$hook"
chmod +x "$hook"
run "HEAD separado, hook al volver" go-error abort
fresh
git config branch.review/feature.reviewreturncommit 0000000000000000000000000000000000000001
run "commit de retorno ausente" fallback abort
fresh
git config --unset branch.review/feature.reviewreturn
run "sin retorno registrado" fallback abort
fresh
git config --unset branch.review/feature.reviewreturn
git reflog expire --expire=all --all
git branch -D main
run "sin retorno y sin base" fallback abort
fresh
git config branch.review/feature.reviewworkspacepath "$W/no-such-workspace"
git config branch.review/feature.reviewreturncommit "$(git rev-parse main)"
run "administrado con retorno a un commit" go abort
fresh_detached
GIT_REVIEW_GO_INNER=1 git review save >/dev/null 2>&1 || { echo "save detached falló"; exit 1; }
GIT_REVIEW_GO_INNER=1 git review continue >/dev/null 2>&1 || { echo "continue detached falló"; exit 1; }
run "abort tras continue, HEAD separado" go abort
cd "$W" || exit 1
subrepo
git commit --quiet --allow-empty -m suelto
git switch --quiet --detach HEAD~1
GIT_REVIEW_GO_INNER=1 git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó detached sub"; exit 1; }
run "submódulo, HEAD separado" go abort
fresh; git worktree add -q "$W/other-wt" main
run "rama de retorno en otro worktree" fallback abort
git worktree remove --force "$W/other-wt" 2>/dev/null || true
fresh; mkdir -p nested && git -C nested init -q && printf 'n\n' >nested/n.txt
run "repo anidado sin trackear, walk" go abort

fresh; run "abort -h" go abort -h
fresh; run "argumento inesperado" go abort --bogus
# El screen los rechaza en Go con el mismo «unexpected argument» del shell.
fresh; run "argumento @{}" go abort '@{1}'
fresh; run "argumento *" go abort '*'
fresh; run "argumento con comillas" go abort 'a "b"'

# Compare: sin marcador de delta; se suelta la sesión de review-compare y las
# notas con contexto se publican como resultado (comments_retain_compare).
cmpfresh() { # cmpfresh [flags de compare...]
	cd "$W" || exit 1
	repo "$R" 1
	git review compare "$@" main feature >/dev/null 2>&1 || { echo "compare no arrancó: $*"; exit 1; }
}
cmpnote() { # cmpnote <args de comments add...>
	git review comments add --document local "$@" >/dev/null 2>&1 || { echo "comments add compare falló: $*"; exit 1; }
}
cmpfresh; run "compare walk" go abort
cmpfresh; run "compare walk, --expect-state" go --expect-state TOKEN abort
cmpfresh; run "compare, token que no coincide" go --expect-state BADTOKEN abort
cmpfresh --no-walk; run "compare whole" go abort
cmpfresh --step; run "compare --step" go abort
cmpfresh --step; run "compare --step, --expect-state" go --expect-state TOKEN abort
cmpfresh; mkdir -p src/deep; cd src/deep && run "compare desde un subdirectorio" go abort; cd "$R" || exit 1
cmpfresh; printf 'edited\n' >>src/f1.txt; run "compare con el árbol sucio" go abort
cmpfresh; cmpnote --text 'Nota de compare.'
run "compare con un comentario local" go abort
cmpfresh --no-walk; cmpnote --text 'Una.'; cmpnote --path src/f1.txt --text 'Dos.'
run "compare con dos comentarios" go abort
cmpfresh --step; cmpnote --text 'En step.'
run "compare --step con un comentario" go abort
cmpfresh; cmpnote --text 'Primera pasada.'
GIT_REVIEW_GO_INNER=1 git review abort >/dev/null 2>&1 || { echo "abort compare falló"; exit 1; }
git review compare main feature >/dev/null 2>&1 || { echo "compare no arrancó"; exit 1; }
cmpnote --text 'Segunda pasada.'
run "compare con un resultado anterior" go abort
cmpfresh; cmpnote --text 'Primera pasada.'
GIT_REVIEW_GO_INNER=1 git review abort >/dev/null 2>&1 || { echo "abort compare falló"; exit 1; }
git review compare main feature >/dev/null 2>&1 || { echo "compare no arrancó"; exit 1; }
run "compare sin notas, con un resultado anterior" go abort
cmpfresh; cmpnote --text 'Sin ref de sesión.'
for ref in $(git for-each-ref --format='%(refname)' refs/worktree/review-compare/session-key/ refs/worktree/review-compare/session/); do
	git update-ref -d "$ref"
done
run "compare sin ref de sesión" go abort
cmpfresh; git branch -q review-saved/feature main
run "compare con review-saved del mismo nombre" go abort
cmpfresh; cmpnote --text 'Ilegible.'
for f in "$(git rev-parse --absolute-git-dir)"/review-comments/sessions/*/local.md; do
	printf '\n## 9. x\n<!-- git-review-comment v2\n-->\n' >>"$f"
done
run "compare con un bloque que Go no lee" go abort

echo "fallas: $fails"
[ "$fails" -eq 0 ]
