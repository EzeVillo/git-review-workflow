#!/usr/bin/env bash
# Compara el shell y Go dentro de un checkout administrado (`start --isolated`,
# un worktree enlazado bajo $XDG_STATE_HOME/git-review/reviews/): status,
# next/prev, save, abort y las lecturas y escrituras de comments. Compara la
# salida, el código y el estado de los dos checkouts (el de origen guarda los
# comentarios y borradores, review_persistence_gitdir).
# Uso: parity-managed.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# Por caso: abre la review con el shell, copia el repo y el directorio de
# estado, corre el shell (GIT_REVIEW_GO_INNER=1) y registra; restaura las
# copias en las mismas rutas, corre Go y compara.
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
export XDG_STATE_HOME="$W/state"
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
R=$W/r C=''

tree_state() { # tree_state <dir>: HEAD, refs propias, índice, status y archivos de un checkout
	(
		cd "$1" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## worktree refs"; git for-each-ref --format='%(refname) %(objectname)' refs/worktree/
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
		done
		echo "## gitdir"
		cd "$gd" && find . -maxdepth 1 ! -name index ! -name logs ! -name . -print | LC_ALL=C sort
	)
}

state() { # state <archivo>: los dos checkouts, las refs, la config y los comentarios
	(
		echo "### origen"
		tree_state "$R"
		cd "$R" || exit 1
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## config"; cat .git/config
		echo "## gitdir"
		cd .git && find review-comments review-walkthrough review-saved-walkthrough 2>/dev/null | LC_ALL=C sort |
			while IFS= read -r f; do
				if [ -f "$f" ]; then printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"; else printf 'dir %s\n' "$f"; fi
			done
		echo "## restos"; find . -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' \) -printf '%f\n' | LC_ALL=C sort
		echo "### checkout"
		tree_state "$C"
	) >"$1" 2>&1
}

guard() { git review status --porcelain 2>/dev/null | sed -n 's/^guard\t//p'; }

# run <nombre> <esperado: go|go+reply-shell|fallback|shell> <args de git review...>
# TOKEN se reemplaza por el guard actual; BADTOKEN por uno que no coincide.
# Corre desde $PWD (el checkout administrado o una carpeta suya).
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
	rm -rf "$W/backup"; mkdir "$W/backup"; cp -a "$R" "$W/backup/r"; cp -a "$W/state" "$W/backup/state"
	GIT_REVIEW_GO_INNER=1 git review "${args[@]}" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" "$W/state" && cp -a "$W/backup/r" "$R" && cp -a "$W/backup/state" "$W/state" &&
		cd "$here_dir" || exit 1
	: >"$W/go.log"
	git review "${args[@]}" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-48s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-48s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -20
		diff "$W/sh.err" "$W/go.err" | head -10
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
}

# open [args de start]: repo nuevo, review en un checkout administrado y unas
# ediciones en él. Deja el cwd en el checkout.
open() {
	cd "$W" || exit 1
	rm -rf "$W/state"
	repo "$R" 1
	local out
	out=$(GIT_REVIEW_GO_INNER=1 git review start --isolated --offline "$@" feature 2>/dev/null) || { echo "no arrancó: $*"; exit 1; }
	C=$(printf '%s\n' "$out" | sed -n 's/^review-checkout\t//p')
	[ -d "$C" ] || { echo "sin checkout administrado: $*"; exit 1; }
	cd "$C" || exit 1
	printf 'edited\n' >>src/f1.txt
	printf 'new\n' >brand-new.txt
	git add brand-new.txt
	printf 'untracked\n' >loose.txt
}

# Las lecturas.
open; run "walk, status --porcelain" go status --porcelain
open --no-walk; run "whole, status --porcelain" go status --porcelain
open --step; run "step, status --porcelain" go status --porcelain
open; mkdir -p "$R/.git/review-walkthrough"; cp "$R/.review/walkthrough.md" "$R/.git/review-walkthrough/feature.md"
run "walk con borrador del revisor" go status --porcelain
open; run "comments paths" go comments paths --porcelain
open; run "comments status sin comentarios" go comments status --porcelain

# La navegación.
open; run "walk, next" go next
open; run "walk, next --porcelain" go next --porcelain
open; run "walk, --expect-state next --porcelain" go --expect-state TOKEN next --porcelain
open; git review next >/dev/null 2>&1; run "walk, prev" go prev
open --step; run "step, next --porcelain" go next --porcelain

# Los comentarios. El primero lo crea Go (sus ids son aleatorios); el shell y Go
# agregan el segundo sobre esa sesión y leen la misma.
open; git review comments add --document local --text 'Primera.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
run "comments add local (siguiente)" go comments add --document local --text 'Segunda.'
open; git review comments add --document shared --text 'Para el autor.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
run "comments status con shared" go comments status --porcelain

# save.
open; run "walk, save" go save
open --no-walk; run "whole, save" go save
open --step; run "step, save" go save
open; run "walk, save --porcelain" go+reply-shell save --porcelain
open; run "walk, --expect-state save" go --expect-state TOKEN save
open; run "save con token vencido" go --expect-state BADTOKEN save
open; mkdir -p src/deep; cd src/deep && run "save desde un subdirectorio" go save
open; git review comments add --document local --text 'Nota a guardar.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
run "save con un comentario local" go save
open; mkdir -p "$R/.git/review-walkthrough"; printf '# Mío\n\n## 1. src/f1.txt\nPor qué.\n' >"$R/.git/review-walkthrough/feature.md"
run "save con borrador del revisor" go save
# Sin switch no hay destino que proteger. El snapshot excluye el gitlink staged
# y el repo anidado sin trackear, como el shell.
open; git update-index --add --cacheinfo "160000,$(git rev-parse HEAD),vendor"
run "save con un gitlink en el índice" go save
open; mkdir -p nested && git -C nested init -q && printf 'n
' >nested/n.txt
run "save con un repo anidado" go save

# abort.
open; run "walk, abort" go abort
open --no-walk; run "whole, abort" go abort
open --step; run "step, abort" go abort
open; run "walk, --expect-state abort" go --expect-state TOKEN abort
open; run "abort con token vencido" go --expect-state BADTOKEN abort
open; mkdir -p src/deep; cd src/deep && run "abort desde un subdirectorio" go abort
open; git review comments add --document local --text 'Se descarta.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
git review comments add --document shared --text 'También.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
run "abort con comentarios local y shared" go abort

# Un marcador que no es del mismo repositorio, o que no es un archivo: al shell.
open; gd=$(git rev-parse --absolute-git-dir); git init -q "$W/otro"; printf '%s\n' "$W/otro/.git" >"$gd/review-checkout-origin"
run "origen de otro repositorio, status" fallback status --porcelain
open; gd=$(git rev-parse --absolute-git-dir); git init -q "$W/otro2"; printf '%s\n' "$W/otro2/.git" >"$gd/review-checkout-origin"
run "origen de otro repositorio, save" fallback save
open; gd=$(git rev-parse --absolute-git-dir); rm -f "$gd/review-checkout-origin"; mkdir "$gd/review-checkout-origin"
run "marcador que es una carpeta, abort" fallback abort

# continue de una review administrada abre otro checkout. review.XXXXXX no
# es reproducible. La carpeta del primero puede seguir o haberse borrado.
norm_cont() {
	sed -E 's#review\.[A-Za-z0-9]{6}#review.DIR#g' "$1"
}
snap_cont() { # snap_cont <archivo> <stdout>
	local new
	new=$(awk -F '\t' '$1 == "review-checkout" { print $2 }' "$2")
	(
		echo "### origen"
		cd "$R" || exit 1
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## config"; sed -E 's#review\.[A-Za-z0-9]{6}#review.DIR#g' .git/config
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "### nuevo"
		if [ ! -d "$new" ]; then echo absent; exit 0; fi
		cd "$new" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## rev"; git rev-parse HEAD
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## marker"
		if [ -f "$gd/review-checkout-origin" ]; then cat "$gd/review-checkout-origin"; else echo absent; fi
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
		done
	) >"$1" 2>&1
}
# run_cont <nombre> <borrar el checkout viejo: 0|1> [args de start]
run_cont() {
	local name=$1 drop=$2
	shift 2
	open "$@"
	git review save >/dev/null 2>&1 || { echo "save falló"; exit 1; }
	cd "$R" || exit 1
	if [ "$drop" = 1 ]; then rm -rf "$C"; fi
	rm -rf "$W/backup"; mkdir "$W/backup"
	cp -a "$R" "$W/backup/r"; cp -a "$W/state" "$W/backup/state"
	GIT_REVIEW_GO_INNER=1 git review continue >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	snap_cont "$W/sh.state" "$W/sh.out"
	cd "$W" && rm -rf "$R" "$W/state" && cp -a "$W/backup/r" "$R" && cp -a "$W/backup/state" "$W/state" || exit 1
	cd "$R" || exit 1
	: >"$W/go.log"
	git review continue >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	snap_cont "$W/go.state" "$W/go.out"
	local got
	got=$(head -1 "$W/go.log" | cut -d: -f1)
	norm_cont "$W/sh.out" >"$W/sh.norm"; norm_cont "$W/go.out" >"$W/go.norm"
	norm_cont "$W/sh.err" >"$W/sh.errn"; norm_cont "$W/go.err" >"$W/go.errn"
	norm_cont "$W/sh.state" >"$W/sh.staten"; norm_cont "$W/go.state" >"$W/go.staten"
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.norm" "$W/go.norm" && cmp -s "$W/sh.errn" "$W/go.errn" &&
		cmp -s "$W/sh.staten" "$W/go.staten" && [ "$got" = go ]; then
		printf 'ok    %-48s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-48s rc sh=%s go=%s, camino=%s\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")"
		diff "$W/sh.norm" "$W/go.norm" | head -30
		diff "$W/sh.errn" "$W/go.errn" | head -15
		diff "$W/sh.staten" "$W/go.staten" | head -40
	fi
}
run_cont "continue administrado, carpeta presente" 0
run_cont "continue administrado, carpeta borrada" 1
run_cont "continue administrado, whole, presente" 0 --no-walk
run_cont "continue administrado, step, presente" 0 --step

echo "fallas: $fails"
[ "$fails" -eq 0 ]
