#!/usr/bin/env bash
# Compara el shell y Go en el cierre a un repositorio de salida: `finish` en
# un checkout administrado (`start --isolated`), `finish --workspace [<dir>]`
# en el lugar y el `finish --abort` de esos cierres. Compara la salida, el
# código y el estado: el repo de origen (refs, config, comentarios), el
# checkout administrado y la carpeta de salida entera (HEAD, refs, config,
# índice, árbol, la cola de review-workspace-finish y los objetos por tipo).
# Uso: parity-wsfinish.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# El commit de corrección de la cola lleva la fecha de «ahora» (el shell vacía
# GIT_AUTHOR_DATE), así que su id no coincide: la cola se compara por el árbol
# y el padre de ese commit, y el paquete sólo por su presencia. finish.XXXXXX
# (allocate_finish_output) y el id de la generación de comentarios se
# normalizan.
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

norm() { sed -E 's#(finish|source)\.[A-Za-z0-9]{6}#\1.RAND#g; s#(review-comments/results/[0-9a-f]{40,64}/)[0-9a-f]{40,64}#\1GEN#g'; }

# refs_norm: for-each-ref con el lease de comentarios sin su fecha («ahora»).
refs_norm() {
	git for-each-ref --format='%(refname) %(objectname)' "$@" | while IFS= read -r line; do
		ref=${line%% *} oid=${line#* }
		case "$ref" in
		refs/worktree/review-start/comments/*)
			body=$(git cat-file -p "$oid" | sed -E 's/^(author|committer) (.*) [0-9]+ [+-][0-9]+$/\1 \2 DATE/')
			printf '%s %s\n' "$ref" "$(printf '%s\n' "$body" | git hash-object --stdin)"
			;;
		*) printf '%s\n' "$line" ;;
		esac
	done
}

# Los marcadores de conflicto nombran el commit de corrección, que lleva la
# fecha de «ahora».
markers() { sed -E 's/^(<<<<<<<|>>>>>>>|[|]{7}) .*/\1 X/'; }

tree_state() { # tree_state <dir>: HEAD, refs propias, índice, status y archivos de un checkout
	(
		cd "$1" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## worktree refs"; refs_norm refs/worktree/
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

out_state() { # out_state <dir>: la carpeta de salida entera
	(
		cd "$1" || exit 1
		echo "## HEAD"; git symbolic-ref -q HEAD; git rev-parse HEAD
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## config"; norm <.git/config
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -print | LC_ALL=C sort | while IFS= read -r f; do
			if [ -f "$f" ]; then printf '%s %s\n' "$(markers <"$f" | git hash-object --stdin)" "$f"; else printf 'dir %s\n' "$f"; fi
		done
		echo "## gitdir"
		find .git -path .git/objects -prune -o -print | LC_ALL=C sort | while IFS= read -r f; do
			case "$f" in
			.git/index | .git/AUTO_MERGE) echo "$f" ;;
			.git/review-workspace-finish/[0-9]*.pack) echo "$f pack" ;;
			.git/review-workspace-finish/[0-9]*)
				if [ -s "$f" ]; then
					oid=$(cat "$f")
					printf '%s commit %s\n' "$f" "$(git show -s --format='%T %P %an <%ae> %s' "$oid")"
				else
					echo "$f vacío"
				fi
				;;
			*) if [ -f "$f" ]; then printf '%s %s\n' "$(norm <"$f" | git hash-object --stdin)" "$f"; else echo "dir $f"; fi ;;
			esac
		done
		echo "## objetos"; git cat-file --batch-all-objects --batch-check='%(objecttype)' | sort | uniq -c
		git rev-list --objects --all | LC_ALL=C sort
	)
}

state() { # state <archivo>
	(
		echo "### origen"
		tree_state "$R"
		cd "$R" || exit 1
		echo "## refs"; refs_norm
		echo "## config"; norm <.git/config
		echo "## gitdir"
		cd .git && find review-comments review-walkthrough review-saved-walkthrough 2>/dev/null |
			while IFS= read -r f; do
				show=$(printf '%s' "$f" | norm)
				if [ -f "$f" ]; then
					case "$f" in
					*/current) sum=$(sed -E 's/^[0-9a-f]{40,64}$/GEN/' "$f" | git hash-object --stdin) ;;
					*) sum=$(norm <"$f" | git hash-object --stdin) ;;
					esac
					printf '%s %s\n' "$sum" "$show"
				else
					printf 'dir %s\n' "$show"
				fi
			done | LC_ALL=C sort
		echo "## restos"; find . -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' -o -name 'workspace-*' \) -print | LC_ALL=C sort
		if [ -n "$C" ] && [ -d "$C" ]; then
			echo "### checkout"
			tree_state "$C"
		fi
		echo "### worktrees"; git -C "$R" worktree list --porcelain | norm
		# El checkout de origen de un --onto-source/--update-source.
		for d in "$W"/state/git-review/finishes/*/source.*/checkout; do
			[ -e "$d/.git" ] || continue
			echo "### origen publicado $d" | norm
			tree_state "$d" | norm
		done
		echo "### salidas"
		{
			find "$W/state/git-review/finishes" -mindepth 1 -maxdepth 2 2>/dev/null
			find "$W" -maxdepth 1 -name 'out*' 2>/dev/null
		} | norm | LC_ALL=C sort
		for d in "$W"/state/git-review/finishes/*/edits "$W"/out*; do
			[ -d "$d/.git" ] || continue
			echo "### salida $d" | norm
			out_state "$d"
		done
	) >"$1" 2>&1
}

guard() { git review status --porcelain 2>/dev/null | sed -n 's/^guard\t//p'; }

# run <nombre> <esperado: go|fallback|shell> <args de git review...>
# TOKEN se reemplaza por el guard actual; BADTOKEN por uno que no coincide.
# PARITY_ONLY=<ere> corre sólo los casos cuyo nombre coincide (el armado de
# los demás sigue corriendo).
run() {
	local name=$1 want=$2; shift 2
	if [ -n "${PARITY_ONLY:-}" ] && ! printf '%s' "$name" | grep -Eq -- "$PARITY_ONLY"; then return 0; fi
	local tok args=() a here_dir=$PWD
	tok=$(guard)
	for a in "$@"; do
		case "$a" in
		TOKEN) args+=("$tok") ;;
		BADTOKEN) args+=("0123456789012345678901234567890123456789") ;;
		*) args+=("$a") ;;
		esac
	done
	rm -rf "$W/backup"; mkdir "$W/backup"; cp -a "$R" "$W/backup/r"
	if [ -d "$W/state" ]; then cp -a "$W/state" "$W/backup/state"; fi
	for a in "$W"/out*; do if [ -e "$a" ]; then cp -a "$a" "$W/backup/"; fi; done
	GIT_REVIEW_GO_INNER=1 git review "${args[@]}" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" "$W/state" "$W"/out* && cp -a "$W/backup/r" "$R" || exit 1
	if [ -d "$W/backup/state" ]; then cp -a "$W/backup/state" "$W/state"; fi
	for a in "$W"/backup/out*; do if [ -e "$a" ]; then cp -a "$a" "$W/"; fi; done
	cd "$here_dir" || exit 1
	: >"$W/go.log"
	git review "${args[@]}" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	local stream
	for stream in sh.out sh.err go.out go.err; do
		norm <"$W/$stream" >"$W/$stream.n" && mv "$W/$stream.n" "$W/$stream"
	done
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-50s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-50s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -20
		diff "$W/sh.err" "$W/go.err" | head -10
		diff "$W/sh.state" "$W/go.state" | head -40
	fi
}

# edits: una edición, un archivo nuevo staged y uno sin trackear, en el cwd.
edits() {
	printf 'edited\n' >>src/f1.txt
	printf 'new\n' >brand-new.txt
	git add brand-new.txt
	printf 'untracked\n' >loose.txt
}

# open [--bare] [args de start]: review en un checkout administrado. Sin
# --bare, con ediciones. Deja el cwd en el checkout.
open() {
	local bare=0
	if [ "${1:-}" = --bare ]; then bare=1; shift; fi
	cd "$W" || exit 1
	rm -rf "$W/state" "$W"/out*
	repo "$R" 1
	local out
	out=$(GIT_REVIEW_GO_INNER=1 git review start --isolated --offline "$@" feature 2>/dev/null) || { echo "no arrancó: $*"; exit 1; }
	C=$(printf '%s\n' "$out" | sed -n 's/^review-checkout\t//p')
	[ -d "$C" ] || { echo "sin checkout administrado: $*"; exit 1; }
	cd "$C" || exit 1
	if [ "$bare" = 0 ]; then edits; fi
}

# here [--bare] [args de start]: review en el lugar, para finish --workspace.
here_open() {
	local bare=0
	if [ "${1:-}" = --bare ]; then bare=1; shift; fi
	cd "$W" || exit 1
	rm -rf "$W/state" "$W"/out*
	C=''
	repo "$R" 1
	GIT_REVIEW_GO_INNER=1 git review start --offline "$@" feature >/dev/null 2>&1 || { echo "no arrancó: $*"; exit 1; }
	if [ "$bare" = 0 ]; then edits; fi
}

comment() { # comment <local|shared> <texto>
	git review comments add --document "$1" --text "$2" >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
}

shell_finish() {
	GIT_REVIEW_GO_INNER=1 git review finish "$@" >/dev/null 2>&1 || { echo "finish del shell falló: $*"; exit 1; }
}

# finish en un checkout administrado.
open; run "administrado walk" go finish
open --no-walk; run "administrado whole" go finish
open --step; run "administrado step" go finish
open --bare; run "administrado sin ediciones" go finish
open; rm src/f2.txt; run "administrado con un archivo borrado" go finish
open; mkdir -p src/deep; cd src/deep && run "administrado desde un subdirectorio" go finish
open; run "administrado, --expect-state" go --expect-state TOKEN finish
open; run "administrado, token vencido" go --expect-state BADTOKEN finish
open; comment local 'Nota privada.'; run "administrado con comentario local" go finish
open; comment shared 'Para el autor.'; run "administrado con Shared y código" go finish
open --bare; comment shared 'Sólo prosa.'; run "administrado con Shared sin código" go finish
open; comment local 'Privada.'; comment shared 'Pública.'; run "administrado con local y Shared" go finish
open --step; comment shared 'En step.'; run "administrado step con Shared" go finish
open; run "administrado, destinos" go finish --destinations --porcelain
open; git -C "$R" branch -q -f feature feature~1
run "administrado, destinos con el origen detrás" go finish --destinations --porcelain
open; run "administrado, --workspace <dir>" go finish --workspace "$W/out"
open; git -C "$R" remote add origin ../upstream.git
run "administrado con un remoto relativo" go finish
open; git -C "$R" remote add origin https://example.invalid/repo.git
git -C "$R" remote set-url --push origin ssh://example.invalid/push.git
run "administrado con push URL propia" go finish
open; mkdir -p nested && git -C nested init -q && printf 'n\n' >nested/n.txt
run "administrado con un repo anidado (al shell)" fallback finish
# Hacia la rama de origen: la salida, el checkout source.XXXXXX/checkout con
# la rama y el journal reviewworkspacesourceundo.
open; run "administrado --onto-source" go finish --onto-source
open --no-walk; run "administrado --onto-source whole" go finish --onto-source
open --step; run "administrado --onto-source step" go finish --onto-source
open --bare; run "administrado --onto-source sin ediciones" go finish --onto-source
open; run "administrado --onto-source, --expect-state" go --expect-state TOKEN finish --onto-source
open; comment local 'Privada.'; comment shared 'Para el autor.'
run "administrado --onto-source con comentarios" go finish --onto-source
open --bare; comment shared 'Sólo prosa.'; run "administrado --onto-source con Shared sin código" go finish --onto-source
open; git -C "$R" branch -q -D feature
run "administrado --onto-source, rama ausente" go finish --onto-source
open; git -C "$R" branch -q -f feature feature~1
run "administrado --update-source" go finish --update-source
open; git -C "$R" branch -q -f feature feature~1; comment shared 'Al adelantar.'
run "administrado --update-source con Shared" go finish --update-source
open; git -C "$R" branch -q -f feature feature~1
run "administrado --onto-source, origen detrás (al shell)" fallback finish --onto-source
open; run "administrado --update-source, origen en la punta (al shell)" fallback finish --update-source
open; git -C "$R" branch -q -D feature
run "administrado --update-source, rama ausente (al shell)" fallback finish --update-source
open; git -C "$R" switch -q feature
run "administrado --onto-source, origen en otro worktree (al shell)" fallback finish --onto-source
open; mkdir -p .review; printf 'propio\n' >.review/comments.md; git add .review/comments.md
comment shared 'Choca.'; run "código que toca .review con Shared (choca)" go-error finish

# finish --workspace en el lugar.
here_open; run "en el lugar --workspace walk" go finish --workspace
here_open --no-walk; run "en el lugar --workspace whole" go finish --workspace
here_open --step; run "en el lugar --workspace step" go finish --workspace
here_open; run "en el lugar --workspace <dir>" go finish --workspace "$W/out"
here_open; mkdir -p src/deep; cd src/deep && run "en el lugar --workspace desde un subdirectorio" go finish --workspace
here_open; comment shared 'En el lugar.'; comment local 'Mía.'; run "en el lugar --workspace con comentarios" go finish --workspace
here_open; mkdir -p "$W/out"; run "en el lugar --workspace a una carpeta existente" fallback finish --workspace "$W/out"
here_open; run "en el lugar --workspace dentro del repo" fallback finish --workspace inside
here_open; run "en el lugar --workspace con ..  (no entra)" shell finish --workspace ../out

# finish --abort de un cierre a workspace (el finish lo hace el shell).
open; shell_finish; run "abort administrado" go finish --abort
open --no-walk; comment local 'Se reabre.'; comment shared 'Se retira.'; shell_finish
run "abort administrado con comentarios" go finish --abort
open --bare; comment shared 'Sólo prosa.'; shell_finish; run "abort administrado con Shared sin código" go finish --abort
here_open; shell_finish --workspace; run "abort en el lugar" go finish --abort
here_open; comment shared 'En el lugar.'; shell_finish --workspace; run "abort en el lugar con Shared" go finish --abort
open; shell_finish; rm -rf "$W"/state/git-review/finishes/*/edits; run "abort con la salida borrada" go finish --abort
open; shell_finish --onto-source; run "abort de un --onto-source" go finish --abort
open; comment local 'Privada.'; comment shared 'Pública.'; shell_finish --onto-source
run "abort de un --onto-source con comentarios" go finish --abort
open; git -C "$R" branch -q -D feature; shell_finish --onto-source
run "abort de un --onto-source que creó la rama" go finish --abort
open; git -C "$R" branch -q -f feature feature~1; shell_finish --update-source
run "abort de un --update-source" go finish --abort
open; git -C "$R" branch -q -f feature feature~1; comment shared 'Rebobina.'; shell_finish --update-source
run "abort de un --update-source con Shared" go finish --abort
open; git -C "$R" branch -q -f feature feature~1; shell_finish --update-source
git -C "$R" update-ref refs/heads/feature "$(git -C "$R" commit-tree -p feature -m nuevo "feature^{tree}")"
run "abort con la rama de origen movida (al shell)" fallback finish --abort
open; shell_finish --onto-source
git -C "$(git config branch.review/feature.reviewworkspacefinish)" switch -q --detach
run "abort con el checkout de origen suelto" go finish --abort
open; git review finish --onto-source >/dev/null 2>&1 || { echo "finish --onto-source de Go falló"; exit 1; }
run "abort después de un --onto-source de Go" go finish --abort
# Un finish de Go y su abort por el shell, y al revés: los dos dejan lo mismo.
open; comment shared 'Ida y vuelta.'; git review finish >/dev/null 2>&1 || { echo "finish de Go falló"; exit 1; }
run "abort después de un finish de Go" go finish --abort

# Una segunda review del mismo contexto, administrada: el primer finish (del
# shell, en el lugar) deja el resultado que el segundo encadena y que su
# abort vuelve a publicar.
second_ws() {
	here_open; comment local 'Primera.'; comment shared 'Primera compartida.'; shell_finish
	git commit -q -m 'fixes de la primera'; git switch -q main
	git review clean feature >/dev/null 2>&1 || { echo "clean falló"; exit 1; }
	local out
	out=$(GIT_REVIEW_GO_INNER=1 git review start --isolated --offline "$@" feature 2>/dev/null) || { echo "segunda review no arrancó"; exit 1; }
	C=$(printf '%s\n' "$out" | sed -n 's/^review-checkout\t//p')
	[ -d "$C" ] || { echo "sin checkout administrado"; exit 1; }
	cd "$C" || exit 1
	printf 'otra\n' >>src/f1.txt
	comment local 'Segunda.'
}
second_ws; run "segundo finish administrado" go finish
second_ws; comment shared 'Segunda compartida.'; run "segundo finish administrado con Shared" go finish
second_ws; shell_finish; run "abort del segundo finish administrado" go finish --abort
second_ws; comment shared "Segunda compartida."; shell_finish; run "abort del segundo finish administrado con Shared" go finish --abort

# Un cierre que choca queda pendiente: el finish vuelve al shell y el abort no.
pending() {
	open; mkdir -p .review; printf 'propio\n' >.review/comments.md; git add .review/comments.md
	comment shared 'Choca.'
	GIT_REVIEW_GO_INNER=1 git review finish >/dev/null 2>&1 && { echo "el finish no chocó"; exit 1; }
}
pending; run "finish con un cierre pendiente (al shell)" fallback finish
pending; run "abort de un cierre pendiente" go finish --abort

echo "fallas: $fails"
[ "$fails" -eq 0 ]
