#!/usr/bin/env bash
# Compara `git review workspace` del shell y de Go: open (whole, --step,
# --read-only), los rechazos antes de crear el directorio, y status, next,
# prev y diff sobre el checkout que cada uno acaba de abrir. Compara salida,
# código y el estado del repo de origen y del checkout (refs, config, índice,
# árbol y gitdir).
# Uso: parity-workspace.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
set -u
BIN=$1 W=$2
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

fresh() { # fresh: dos commits en feature, árbol de main sucio
	repo "$R" 0
	git switch --quiet feature
	printf 'second\n' >>src/f1.txt
	git add src/f1.txt
	git commit --quiet -m 'second step'
	git switch --quiet main
	printf 'dirty\n' >>src/f1.txt
	printf 'loose\n' >loose.txt
}

snap_git() { # snap_git <dir>
	(
		cd "$1" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## rev"; git rev-parse HEAD
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## config"; cat "$gd/config"
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
		done
		echo "## gitdir"
		# El index guarda mtime e inodo: el contenido lógico está en ls-files.
		cd "$gd" && find . -type f ! -path './logs/*' ! -name index -print | LC_ALL=C sort |
			while IFS= read -r f; do
				printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
			done
		echo "## logs"
		if [ -d logs ]; then find logs -type f -print | LC_ALL=C sort; fi
	)
}

state() { # state <archivo> <destino>
	local dest=$2
	{
		echo "### origen"
		snap_git "$R"
		echo "### destino"
		if [ -e "$dest" ]; then
			echo exists
			if [ -d "$dest/.git" ] || [ -f "$dest/.git" ]; then snap_git "$dest"; else
				find "$dest" -print | LC_ALL=C sort | while IFS= read -r f; do
					if [ -f "$f" ]; then printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "${f#"$dest"/}"; else printf 'dir %s\n' "${f#"$dest"/}"; fi
				done
			fi
		else
			echo absent
		fi
		echo "### fixes"
		if [ -e "$W/ws-fixes" ]; then echo exists; else echo absent; fi
	} >"$1" 2>&1
}

# log_ok <spec>: cada línea del log, en orden. Los pasos se separan con coma y
# las alternativas de un paso con |. Un solo paso vale para todas las líneas.
log_ok() {
	local spec=$1 line pref step alt ok=0 i=0
	local -a steps alts
	IFS=',' read -ra steps <<< "$spec"
	[ -s "$W/go.log" ] || return 1
	while IFS= read -r line || [ -n "$line" ]; do
		pref=${line%%:*}
		if [ "$i" -lt ${#steps[@]} ]; then step=${steps[$i]}; else step=${steps[$((${#steps[@]} - 1))]}; fi
		ok=0
		IFS='|' read -ra alts <<< "$step"
		for alt in "${alts[@]}"; do
			[ "$pref" = "$alt" ] && ok=1
		done
		[ "$ok" -eq 1 ] || return 1
		i=$((i + 1))
	done <"$W/go.log"
	[ "$i" -ge 1 ]
}

# runf <nombre> <go|go-error|fallback> <destino> <función>
# La función recibe el destino y corre desde $R. Puede encadenar comandos.
runf() {
	local name=$1 want=$2 dest=$3 fn=$4
	local shrc gorc
	rm -rf "$W/backup" "$dest" "$W/ws-fixes"
	mkdir -p "$W/backup"
	cp -a "$R" "$W/backup/r"
	cd "$R" || exit 1
	GIT_REVIEW_GO_INNER=1 "$fn" "$dest" >"$W/sh.out" 2>"$W/sh.err"; shrc=$?
	state "$W/sh.state" "$dest"
	rm -rf "$R" "$dest" "$W/ws-fixes"
	cp -a "$W/backup/r" "$R"
	cd "$R" || exit 1
	: >"$W/go.log"
	"$fn" "$dest" >"$W/go.out" 2>"$W/go.err"; gorc=$?
	state "$W/go.state" "$dest"
	# En Windows, Go relanza sh con la ruta nativa del verbo: el diagnóstico de
	# un builtin (cd) nombra ese script. El camino que no existe es el mismo.
	norm_err() { sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#' "$1"; }
	norm_err "$W/sh.err" >"$W/sh.errn"
	norm_err "$W/go.err" >"$W/go.errn"
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.errn" "$W/go.errn" &&
		cmp -s "$W/sh.state" "$W/go.state" && log_ok "$want"; then
		printf 'ok    %-44s rc=%s %s\n' "$name" "$gorc" "$(head -1 "$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -30
		diff "$W/sh.errn" "$W/go.errn" | head -15
		diff "$W/sh.state" "$W/go.state" | head -40
	fi
	rm -rf "$R" "$dest"
	cp -a "$W/backup/r" "$R"
}

open_whole() { git review workspace open "$1" -- main feature; }
open_step() { git review workspace open --step "$1" -- main feature; }
open_ro() { git review workspace open --read-only "$1" -- main feature; }
open_step_ro() { git review workspace open --step --read-only "$1" -- main feature; }
open_bad_base() { git review workspace open "$1" -- no-such feature; }
open_bad_tip() { git review workspace open "$1" -- main no-such; }
open_empty() { git review workspace open --step "$1" -- main main; }
open_parent() { git review workspace open "$1" -- main feature; }
open_inside() { git review workspace open inside -- main feature; }
open_usage() { git review workspace open "$1"; }
open_status_out() { git review workspace status; }
open_next_out() { git review workspace next; }
ws_help() { git review workspace -h; }
ws_unknown() { git review workspace frobnicate; }
ws_status_args() { git review workspace status extra; }

open_then_status() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace status
}
open_step_then_status() {
	git review workspace open --step "$1" -- main feature || return $?
	git -C "$1" review workspace status
}
open_step_then_next() {
	git review workspace open --step "$1" -- main feature || return $?
	git -C "$1" review workspace next || return $?
	git -C "$1" review workspace next || return $?
	git -C "$1" review workspace prev || return $?
	git -C "$1" review workspace prev
}
open_step_then_diff() {
	git review workspace open --step "$1" -- main feature || return $?
	git -C "$1" review workspace diff
}
open_then_diff() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace diff
}
open_step_then_nav_die() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace next
}
open_ro_then_finish() {
	git review workspace open --read-only "$1" -- main feature || return $?
	git -C "$1" review workspace finish "$W/ws-fixes"
}
open_unrelated() {
	local tree blob other
	blob=$(printf 'z\n' | git hash-object -w --stdin)
	tree=$(printf '100644 blob %s\tz.txt\n' "$blob" | git mktree)
	other=$(git commit-tree "$tree" -m unrelated)
	git review workspace open --step "$1" -- main "$other"
}
open_case() {
	local upper lower tree commit
	upper=$(printf 'U\n' | git hash-object -w --stdin)
	lower=$(printf 'L\n' | git hash-object -w --stdin)
	GIT_INDEX_FILE="$W/case.idx" git read-tree HEAD
	printf '100644 %s\tREADME.txt\n100644 %s\treadme.txt\n' "$upper" "$lower" |
		GIT_INDEX_FILE="$W/case.idx" git update-index --index-info
	tree=$(GIT_INDEX_FILE="$W/case.idx" git write-tree)
	commit=$(git commit-tree "$tree" -p HEAD -m 'case variants')
	rm -f "$W/case.idx"
	git review workspace open "$1" -- HEAD "$commit"
}

fresh
D=$W/review\ folder
runf "open whole, ruta con espacios" go "$D" open_whole
runf "open --step" go "$W/step" open_step
runf "open --read-only" go "$W/ro" open_ro
runf "open --step --read-only" go "$W/step-ro" open_step_ro
runf "open y status" go "$W/st" open_then_status
runf "open --step y status" go "$W/st-step" open_step_then_status
runf "open --step, next y prev" go "$W/nav" open_step_then_next
runf "open y diff" go "$W/df" open_then_diff
runf "open --step y diff" go "$W/df-step" open_step_then_diff
runf "next sin --step" go "$W/no-step" open_step_then_nav_die
runf "historias sin ancestro común" go "$W/unrelated" open_unrelated
runf "variantes de mayúsculas" "go|go-error" "$W/casews" open_case

mkdir -p "$W/existing/nested"
printf 'private\n' >"$W/existing/nested/keep.txt"
# El directorio ya existe: la función abre encima. Se rearma antes de cada lado.
exist_prep() {
	rm -rf "$1"; mkdir -p "$1/nested"; printf 'private\n' >"$1/nested/keep.txt"
	git review workspace open "$1" -- main feature
}
runf "destino que ya existe y no está vacío" go "$W/existing" exist_prep

mkdir -p "$W/empty-dest"
empty_prep() { rm -rf "$1"; mkdir "$1"; git review workspace open "$1" -- main feature; }
runf "destino que ya existe y está vacío" go "$W/empty-dest" empty_prep

runf "base inexistente" go "$W/bad-base" open_bad_base
runf "target inexistente" go "$W/bad-tip" open_bad_tip
runf "rango vacío con --step" go "$W/empty-range" open_empty
runf "padre inexistente" fallback "$W/no-such-parent/child" open_parent
runf "destino dentro del repo" go "$R/inside" open_inside
runf "open con argumentos de menos" go "$W/usage" open_usage
runf "status fuera de un workspace" go "$W/nowhere" open_status_out
runf "next fuera de un workspace" go "$W/nowhere2" open_next_out
runf "status con argumentos" go "$W/nowhere3" ws_status_args
runf "ayuda" fallback "$W/nowhere4" ws_help
runf "subcomando desconocido" fallback "$W/nowhere5" ws_unknown
runf "finish de un workspace sólo lectura" "go,fallback" "$W/ro-finish" open_ro_then_finish

# Remoto relativo: el checkout nuevo tiene que quedar con la misma URL.
fresh
git init --bare -q "$W/upstream.git"
git remote add origin ../upstream.git
runf "open conserva el remoto relativo" go "$W/with-remote" open_whole

echo "fallas: $fails"
[ "$fails" -eq 0 ]
