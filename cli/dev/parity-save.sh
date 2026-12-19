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
		echo "## submódulos"; git submodule status 2>&1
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

# fresh_detached [flags de start...]: la review se abrió en un commit que no es
# la punta de main. El start lo hace el shell, para que el retorno quede como
# lo registra el shell (reviewreturncommit, sin reviewreturn).
fresh_detached() {
	cd "$W" || exit 1
	repo "$R" 1
	git commit --quiet --allow-empty -m suelto
	git switch --quiet --detach HEAD~1
	GIT_REVIEW_GO_INNER=1 git review start --offline "$@" feature >/dev/null 2>&1 || { echo "no arrancó detached: $*"; exit 1; }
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
run "repo anidado sin trackear" go save

# Submódulos (subrepo de parity-start.sh): deps/child poblado y la review
# avanza su gitlink. Sin submodule.recurse el hijo queda en el commit viejo y
# el snapshot lo registra (add -A); un gitlink ya staged distinto de la punta
# se excluye, y con recursión el switch de vuelta mueve también al hijo.
subfresh() { # subfresh [flags de start...]
	cd "$W" || exit 1
	subrepo
	git review start --offline "$@" feature >/dev/null 2>&1 || { echo "no arrancó: $*"; exit 1; }
	printf 'edited\n' >>src/f1.txt
}
subfresh; run "submódulo, walk" go save
subfresh; run "submódulo, --porcelain" go save --porcelain
subfresh --no-walk; run "submódulo, whole" go save
subfresh --step; run "submódulo, step" go save
subfresh; mkdir -p src/deep; cd src/deep && run "submódulo, desde un subdirectorio" go save; cd "$R" || exit 1
subfresh; old=$(git -C deps/child rev-parse HEAD); git -C deps/child checkout --quiet "$(git -C "$CHILD" rev-parse HEAD)"
git add deps/child; git -C deps/child checkout --quiet "$old"
run "submódulo, gitlink staged" go save
subfresh; git -C deps/child checkout --quiet "$(git -C "$CHILD" rev-parse HEAD)"
run "submódulo, hijo en la punta" go save
cd "$W" && subrepo && git config submodule.recurse true
git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó"; exit 1; }
run "submodule.recurse" go save
cd "$W" && subrepo && git config submodule.recurse true
git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó"; exit 1; }
git config diff.ignoreSubmodules all
printf 'tocado\n' >deps/child/version
run "submodule.recurse, hijo con cambios" fallback save
subfresh; mkdir -p nested && git -C nested init -q && printf 'n\n' >nested/n.txt
run "submódulo y repo anidado sin trackear" go save

# fresh_steps [readstep]: review --step de tres commits, con el cursor pedido.
fresh_steps() {
	cd "$W" || exit 1
	repo "$R" 1
	git switch --quiet feature
	printf 'm\n' >>src/f1.txt
	git add src/f1.txt
	git commit --quiet -m 'step two'
	printf 'n\n' >>src/f2.txt
	git add src/f2.txt
	git commit --quiet -m 'step three'
	git switch --quiet main
	git review start --offline --step feature >/dev/null 2>&1 || { echo "no arrancó step"; exit 1; }
	printf 'edited\n' >>src/f1.txt
	printf 'new\n' >brand-new.txt
	git add brand-new.txt
	printf 'untracked\n' >loose.txt
	if [ -n "${1:-}" ]; then
		git config branch.review/feature.reviewreadstep "$1"
	fi
}

fresh --step; run "step" go save
fresh --step; run "step, --porcelain" go save --porcelain
fresh --step; run "step, --expect-state --porcelain" go --expect-state TOKEN save --porcelain
fresh_steps 1; run "step cursor al principio" go save
fresh_steps 2; run "step cursor en el medio" go save
fresh_steps 2; mkdir -p src/deep; cd src/deep && run "step desde un subdirectorio" go save; cd "$R" || exit 1
fresh --step
git review comments add --document local --text 'Nota en el paso.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
run "step con un comentario local" go save
fresh --step; git config branch.review/feature.reviewstep 1
: >"$W/go.log"
git review save >"$W/go.out" 2>"$W/go.err"; gorc=$?
legacy='error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review abort'
if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ "$(cat "$W/go.err")" = "$legacy" ] && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "step reviewstep numerico" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s log=%s\n' "step reviewstep numerico" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi

fresh; run "token que no coincide" go --expect-state BADTOKEN save --porcelain
# Custodia: el manifest con un campo repetido, ausente o de otra sesión.
custody() { # custody <nombre> <comando sobre $m>
	fresh
	m=$(git rev-parse --absolute-git-dir)/review-comments/sessions/$(git config branch.review/feature.reviewcommentssession)/manifest
	[ -f "$m" ] || { echo "sin manifest"; exit 1; }
	eval "$2"; run "custodia, $1" go save
}
for k in session context owner_gitdir custodian; do
	custody "$k repetido" "grep \"^$k\" \"\$m\" >\"\$m.x\"; cat \"\$m.x\" >>\"\$m\"; rm \"\$m.x\""
done
custody "manifest ausente" 'rm "$m"'
custody "otra sesión" 'sed -i "s/^session.*/session\t2222222222222222222222222222222222222222/" "$m"'
# Un cierre pendiente: los cuatro estados, en el orden en que los mira el shell.
fresh; git config branch.review/feature.reviewundohead deadbeef
run "finish pendiente" go save
fresh; git config branch.review/feature.reviewundohead deadbeef
run "finish pendiente, --porcelain" go save --porcelain
fresh; git config branch.review/feature.reviewworkspacefinish x
run "cierre a workspace" go save
fresh; git config branch.review/feature.reviewresume conflict
run "finish en conflicto" go save
fresh; git config branch.review/feature.reviewresume conflict
git config branch.review/feature.reviewworkspacepending x
run "cierre a workspace sin resolver" go save --porcelain
fresh; run "save -h" go save -h
fresh; run "save con argumento inválido" go save --bogus

cmpsave() { # cmpsave [flags de compare...]
	cd "$W" || exit 1
	repo "$R" 1
	git review compare "$@" main feature >/dev/null 2>&1 || { echo "compare no arrancó: $*"; exit 1; }
}
cmpsave; run "compare walk, --porcelain" go save --porcelain
cmpsave; run "compare, --expect-state --porcelain" go --expect-state TOKEN save --porcelain
cmpsave --no-walk; run "compare whole" go save
cmpsave --step; git review next >/dev/null 2>&1; run "compare --step" go save
cmpsave; git review comments add --document local --text 'Nota.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
run "compare con un comentario local" go save

cd "$W" || exit 1
repo "$R" 1
git review compare main feature >/dev/null 2>&1 || { echo "compare no arrancó"; exit 1; }
printf 'note\n' >>src/f2.txt
run "compare" go save
git switch -q main 2>/dev/null
run "fuera de una review" go save
git switch -q --detach main 2>/dev/null
run "fuera de una review, HEAD separado" go save
git switch -q main 2>/dev/null
mkdir -p src/deep; cd src/deep && run "fuera de una review, subdirectorio" go save; cd "$R" || exit 1
run "fuera de una review, --porcelain" go save --porcelain
run "fuera de una review, token" fallback --expect-state BADTOKEN save

# Retorno al commit de origen. save y abort vuelven con --detach; continue
# reabre la review (su paridad). finish --abort vuelve a review/<src>.
fresh_detached; run "HEAD separado, walk" go save
fresh_detached --no-walk; run "HEAD separado, whole" go save
fresh_detached --step; run "HEAD separado, step" go save
fresh_detached; printf 'build/\n*.log\n' >.git/info/exclude; mkdir -p build; printf 'x\n' >build/out.txt; printf 'l\n' >debug.log
run "HEAD separado, ignorados sin choque" go save
fresh_detached; printf 'docs/f1.txt\n' >.git/info/exclude; git rm -q --cached docs/f1.txt
run "HEAD separado, ignorado que choca" fallback save
fresh_detached
hook=$(git rev-parse --git-path hooks/post-checkout)
mkdir -p "$(dirname "$hook")"
printf '#!/bin/sh\nprintf "checkout hook refused\\n" >&2\nexit 1\n' >"$hook"
chmod +x "$hook"
run "HEAD separado, hook al volver" go-error save
fresh
git config branch.review/feature.reviewreturncommit 0000000000000000000000000000000000000001
run "commit de retorno ausente" fallback save
fresh
git config --unset branch.review/feature.reviewreturn
run "sin retorno registrado" fallback save
fresh
git config --unset branch.review/feature.reviewreturn
git reflog expire --expire=all --all
git branch -D main
run "sin retorno y sin base" fallback save
fresh
git config branch.review/feature.reviewworkspacepath "$W/no-such-workspace"
git config branch.review/feature.reviewreturncommit "$(git rev-parse main)"
run "administrado con retorno a un commit" go save
cd "$W" || exit 1
subrepo
git commit --quiet --allow-empty -m suelto
git switch --quiet --detach HEAD~1
GIT_REVIEW_GO_INNER=1 git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó detached sub"; exit 1; }
printf 'edited\n' >>src/f1.txt
run "submódulo, HEAD separado" go save

# Respuesta porcelain. run deja el repo ya guardado, así que cada caso se rearma.
pair() { # pair <setup> <nombre> <go|go+reply-shell>
	local setup=$1 name=$2 want=$3
	"$setup"
	run "$name" "$want" save --porcelain
	"$setup"
	run "$name, expect" "$want" --expect-state TOKEN save --porcelain
}

setup_saved_prev() {
	fresh
	git branch -q review-saved/older main
	git config branch.review-saved/older.reviewsource older
	git config branch.review-saved/older.reviewtip "$(git rev-parse main)"
	git config branch.review-saved/older.reviewmode whole
}
setup_fixes() {
	fresh
	git branch -q review-fixes/feature main
}
setup_no_base() {
	fresh
	git config --unset reviewworkflow.base
	git branch -q review-fixes/feature main
}
setup_archived() {
	fresh
	gd=$(git rev-parse --absolute-git-dir)
	mkdir -p "$gd/review-walkthrough"
	printf '# Walkthrough\n\n## 1. src/f3.txt\nMio.\n' >"$gd/review-walkthrough/feature.md"
}
setup_remote() {
	fresh
	rm -rf "$W/bare-up" "$W/bare-or"
	git init -q --bare "$W/bare-up"
	git init -q --bare "$W/bare-or"
	# upstream antes que origin: git remote los ordena por nombre, no por el archivo.
	git remote add upstream "$W/bare-up"
	git remote add origin "$W/bare-or"
	git update-ref refs/remotes/origin/main "$(git rev-parse main)"
	git update-ref refs/remotes/origin/feature "$(git rev-parse feature)"
	git update-ref refs/remotes/upstream/main "$(git rev-parse main)"
	git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main
}
setup_subdir() {
	fresh
	mkdir -p src/deep
	cd src/deep
}
setup_walkthrough() {
	cd "$W" || exit 1
	repo "$R" 0
	mkdir -p .review
	printf '# Walkthrough\n\n## 1. src/f1.txt\nEn main.\n' >.review/walkthrough.md
	git add .review/walkthrough.md
	git commit --quiet -m 'walkthrough en main'
	git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó walkthrough"; exit 1; }
	printf 'edited\n' >>src/f1.txt
}
setup_loose() {
	fresh
	gd=$(git rev-parse --absolute-git-dir)
	mkdir -p "$gd/review-walkthrough"
	printf '# otro\n' >"$gd/review-walkthrough/other.md"
}

pair setup_saved_prev "porcelain, review guardada previa" go
pair setup_fixes "porcelain, review-fixes" go
pair setup_no_base "porcelain, sin base" go
pair setup_archived "porcelain, borrador archivado" go
pair setup_remote "porcelain, remoto con ramas" go
pair setup_subdir "porcelain desde un subdirectorio" go
pair setup_walkthrough "porcelain, walkthrough del autor" go
pair setup_loose "porcelain, borrador suelto" go

echo "fallas: $fails"
[ "$fails" -eq 0 ]
