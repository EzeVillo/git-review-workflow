#!/usr/bin/env bash
# Compara `git review workspace` del shell y de Go: open (whole, --step,
# --read-only), checkout, finish, resume y launch, los rechazos y la ayuda.
# Compara salida, código y el estado del repo de origen y de los checkouts.
# Los commits con fecha de «ahora», el id de sesión y review.XXXXXX se normalizan.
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

# hash_file <archivo>: contenido crudo. Un id de sesión, un review.XXXXXX o un
# marcador que nombra el commit de «ahora» se normalizan. Sin esas marcas no
# se pasa por sed: GNU sed agrega un newline y cambiaría el hash.
hash_file() {
	local f=$1 scrub=0
	if [ -n "${sid:-}" ] && grep -q "$sid" "$f" 2>/dev/null; then scrub=1; fi
	if [ "$scrub" -eq 0 ] && grep -Eq 'review\.[A-Za-z0-9]{6}|^<<<<<<< |^>>>>>>> |^\|{7} ' "$f" 2>/dev/null; then scrub=1; fi
	if [ "$scrub" -eq 1 ]; then
		local expr=(-e 's/review\.[A-Za-z0-9]{6}/review.DIR/g' -e 's/^(<<<<<<<|>>>>>>>|\|{7}) .*/\1 X/')
		[ -n "${sid:-}" ] && expr+=(-e "s/$sid/SESSION/g")
		sed -E "${expr[@]}" "$f" | git hash-object --stdin
	else
		git hash-object --no-filters -- "$f"
	fi
}

show_path() {
	local p=$1
	[ -n "${sid:-}" ] && p=${p//$sid/SESSION}
	printf '%s\n' "$p" | sed -E 's/review\.[A-Za-z0-9]{6}/review.DIR/g'
}

snap_git() { # snap_git <dir>
	(
		cd "$1" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		sid=$(git config --get-regexp 'reviewcommentssession$' 2>/dev/null | awk 'NR==1 { print $2 }' || true)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## rev"; git rev-parse HEAD
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## config"
		if [ -n "$sid" ]; then
			sed -E -e "s/$sid/SESSION/g" -e 's/review\.[A-Za-z0-9]{6}/review.DIR/g' -e 's/(finish|source)\.[A-Za-z0-9]{6}/\1.RAND/g' "$gd/config"
		else
			sed -E -e 's/review\.[A-Za-z0-9]{6}/review.DIR/g' -e 's/(finish|source)\.[A-Za-z0-9]{6}/\1.RAND/g' "$gd/config"
		fi
		echo "## index"
		# Un archivo ya resuelto puede conservar marcadores cuyo rótulo nombra
		# el commit de «ahora». El oid del índice no coincidiría.
		git ls-files --stage | while IFS= read -r line; do
			path=${line#*$'\t'}
			meta=${line%%$'\t'*}
			stage=${meta##* }
			if [ "$stage" = 0 ] && [ -f "$path" ] && grep -Eq '^<<<<<<< |^>>>>>>> |^\|{7} ' "$path" 2>/dev/null; then
				mode=${meta%% *}
				printf '%s %s %s\t%s\n' "$mode" "$(hash_file "$path")" "$stage" "$path"
			else
				printf '%s\n' "$line"
			fi
		done
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(hash_file "$f")" "$(show_path "$f")"
		done
		echo "## gitdir"
		# El index guarda mtime e inodo. Los objetos de una corrección llevan
		# la fecha de «ahora»: se cuentan por tipo y por lo alcanzable, y la
		# cola tree se compara por el commit, no por su id.
		cd "$gd" && find . -type f ! -path './logs/*' ! -path './objects/*' ! -name index -print | LC_ALL=C sort |
			while IFS= read -r f; do
				case "$f" in
				./AUTO_MERGE | ./FETCH_HEAD)
					# Estos archivos citan el commit de corrección, con fecha de «ahora».
					sed -E 's/[0-9a-f]{40,64}/OID/g' "$f" | git hash-object --stdin | awk -v p="$f" '{ print $0, p }'
					;;
				./review-workspace-finish/[0-9]*.pack) echo "$f pack" ;;
				./review-workspace-finish/[0-9]*)
					if [ -s "$f" ]; then
						oid=$(tr -d '\r\n' <"$f")
						printf '%s commit %s\n' "$f" "$(git --git-dir="$gd" show -s --format='%T %P %an <%ae> %s' "$oid")"
					else
						echo "$f empty"
					fi
					;;
				*) printf '%s %s\n' "$(hash_file "$f")" "$(show_path "$f")" ;;
				esac
			done
		echo "## logs"
		if [ -d logs ]; then find logs -type f -print | LC_ALL=C sort; fi
		echo "## objetos"
		git --git-dir="$gd" cat-file --batch-all-objects --batch-check='%(objecttype)' | sort | uniq -c
		git --git-dir="$gd" rev-list --objects --all | LC_ALL=C sort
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
		if [ -e "$W/ws-fixes" ]; then
			echo exists
			if [ -d "$W/ws-fixes/.git" ] || [ -f "$W/ws-fixes/.git" ]; then snap_git "$W/ws-fixes"; fi
		else
			echo absent
		fi
		echo "### co"
		if [ -d "$W/co/.git" ] || [ -f "$W/co/.git" ]; then snap_git "$W/co"; else echo absent; fi
		echo "### ws2"
		if [ -d "$W/ws2/.git" ] || [ -f "$W/ws2/.git" ]; then snap_git "$W/ws2"; else echo absent; fi
		echo "### state"
		if [ -d "$W/state" ]; then
			find "$W/state" -print | LC_ALL=C sort | sed -E 's/review\.[A-Za-z0-9]{6}/review.DIR/g; s/(finish|source)\.[A-Za-z0-9]{6}/\1.RAND/g'
			while IFS= read -r d; do
				echo "### state-repo" "$(printf '%s\n' "$d" | sed -E 's/review\.[A-Za-z0-9]{6}/review.DIR/g')"
				snap_git "$d"
			done < <(find "$W/state" -name .git -printf '%h\n')
		else
			echo absent
		fi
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
# Un motivo (`fallback=texto`) tiene que aparecer en el log.
# review.XXXXXX se normaliza en salida y estado. El cd de la función no se queda.
runf() {
	local name=$1 want=$2 dest=$3 fn=$4
	local shrc gorc reason=
	case "$want" in
	*=*) reason=${want#*=}; want=${want%%=*} ;;
	esac
	rm -rf "$W/backup" "$dest" "$W/ws-fixes" "$W/co" "$W/ws2" "$W/state"
	mkdir -p "$W/backup"
	cp -a "$R" "$W/backup/r"
	cd "$R" || exit 1
	( cd "$R" && GIT_REVIEW_GO_INNER=1 "$fn" "$dest" ) >"$W/sh.out" 2>"$W/sh.err"; shrc=$?
	state "$W/sh.state" "$dest"
	rm -rf "$R" "$dest" "$W/ws-fixes" "$W/co" "$W/ws2" "$W/state"
	cp -a "$W/backup/r" "$R"
	cd "$R" || exit 1
	# La copia cambia el inodo. diff-files vería sucio un árbol que el original no.
	git -C "$R" update-index -q --refresh >/dev/null 2>&1 || true
	if [ -d "$W/state" ]; then
		local d
		while IFS= read -r d; do
			git -C "$d" update-index -q --refresh >/dev/null 2>&1 || true
		done < <(find "$W/state" -name .git -printf '%h\n')
	fi
	: >"$W/go.log"
	( cd "$R" && "$fn" "$dest" ) >"$W/go.out" 2>"$W/go.err"; gorc=$?
	state "$W/go.state" "$dest"
	# En Windows, Go relanza sh con la ruta nativa del verbo: el diagnóstico de
	# un builtin (cd) nombra ese script. El camino que no existe es el mismo.
	norm_err() { sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#; s/review\.[A-Za-z0-9]{6}/review.DIR/g' "$1"; }
	norm_out() { sed -E 's/review\.[A-Za-z0-9]{6}/review.DIR/g' "$1"; }
	norm_err "$W/sh.err" >"$W/sh.errn"
	norm_err "$W/go.err" >"$W/go.errn"
	norm_out "$W/sh.out" >"$W/sh.outn"
	norm_out "$W/go.out" >"$W/go.outn"
	norm_out "$W/sh.state" >"$W/sh.staten"
	norm_out "$W/go.state" >"$W/go.staten"
	local reason_ok=1
	if [ -n "$reason" ] && ! grep -F -- "$reason" "$W/go.log" >/dev/null; then reason_ok=0; fi
	if [ "$shrc" = "$gorc" ] && [ "$reason_ok" -eq 1 ] && cmp -s "$W/sh.outn" "$W/go.outn" && cmp -s "$W/sh.errn" "$W/go.errn" &&
		cmp -s "$W/sh.staten" "$W/go.staten" && log_ok "$want"; then
		printf 'ok    %-44s rc=%s %s\n' "$name" "$gorc" "$(tr '\n' ' ' <"$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(tr '\n' ' ' <"$W/go.log")" "$want"
		diff "$W/sh.outn" "$W/go.outn" | head -30
		diff "$W/sh.errn" "$W/go.errn" | head -15
		diff "$W/sh.staten" "$W/go.staten" | head -40
	fi
	rm -rf "$R" "$dest" "$W/ws-fixes" "$W/co" "$W/ws2" "$W/state"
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
runf "ayuda" go "$W/nowhere4" ws_help
runf "subcomando desconocido" go "$W/nowhere5" ws_unknown
runf "finish de un workspace sólo lectura" "go,go" "$W/ro-finish" open_ro_then_finish

# Remoto relativo: el checkout nuevo tiene que quedar con la misma URL.
fresh
git init --bare -q "$W/upstream.git"
git remote add origin ../upstream.git
runf "open conserva el remoto relativo" go "$W/with-remote" open_whole

ws_dash_help() { git review workspace --help; }
launch_bad() { git review workspace launch status; }
launch_none() { git review workspace launch; }
launch_flag() { git review workspace launch start --prepare; }
launch_ok() {
	# start --isolated exporta la punta antes de entrar. Sin esa semilla el
	# checkout queda en main y el verbo rechaza el rango.
	tip=$(git rev-parse feature)
	XDG_STATE_HOME="$W/state" GIT_REVIEW_LAUNCH_SEED=$tip git review workspace launch start --offline feature
}
co_main() { git review workspace checkout "$W/co"; }
co_outside() { ( cd "$W" && git review workspace checkout "$W/co" ); }
fin_outside() { ( cd "$W" && git review workspace finish "$W/ws-fixes" ); }
resume_outside() { ( cd "$W" && git review workspace resume "$W/co" ); }
co_full() {
	git review workspace open --step "$1" -- main feature || return $?
	git -C "$1" review workspace checkout "$W/co"
}
co_full_shell() {
	GIT_REVIEW_GO_INNER=1 git review workspace open --step "$1" -- main feature || return $?
	git -C "$1" review workspace checkout "$W/co"
}
co_partial() {
	git review workspace open --step "$1" -- main feature || return $?
	cur=$(git -C "$1" rev-parse refs/review-workspace/cursor)
	git -C "$1" update-ref refs/review-workspace/materialized "$cur"
	git -C "$1" review workspace checkout "$W/co"
}
co_partial_shell() {
	GIT_REVIEW_GO_INNER=1 git review workspace open --step "$1" -- main feature || return $?
	cur=$(git -C "$1" rev-parse refs/review-workspace/cursor)
	git -C "$1" update-ref refs/review-workspace/materialized "$cur"
	git -C "$1" review workspace checkout --porcelain "$W/co"
}
co_no_dir() {
	git review workspace open --step "$1" -- main feature || return $?
	git -C "$1" review workspace checkout
}
co_two() {
	git review workspace open --step "$1" -- main feature || return $?
	git -C "$1" review workspace checkout one two
}
fin_clean() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace finish "$W/ws-fixes"
}
fin_edit() {
	git review workspace open "$1" -- main feature || return $?
	printf 'edited\n' >>"$1/src/f1.txt"
	git -C "$1" add src/f1.txt
	git -C "$1" review workspace finish "$W/ws-fixes"
}
fin_edit_shell() {
	GIT_REVIEW_GO_INNER=1 git review workspace open "$1" -- main feature || return $?
	printf 'edited\n' >>"$1/src/f1.txt"
	git -C "$1" add src/f1.txt
	git -C "$1" review workspace finish "$W/ws-fixes"
}
fin_shared_iso() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace finish --with-shared "$W/ws-fixes"
}
fin_no_dir() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace finish
}
fin_conflict() {
	git review workspace open "$1" -- main feature || return $?
	git review workspace open "$W/ws2" -- main feature || return $?
	printf 'left\n' >>"$1/src/f1.txt"
	printf 'right\n' >>"$W/ws2/src/f1.txt"
	git -C "$1" add src/f1.txt
	git -C "$W/ws2" add src/f1.txt
	git -C "$1" review workspace finish "$W/ws-fixes" "$W/ws2"
}
# Un checkout extra con refs de reemplazo se rechaza después de anotar la
# corrección del checkout que lanza el finish. El objeto suelto queda.
fin_replace() {
	git review workspace open "$1" -- main feature || return $?
	git review workspace open "$W/ws2" -- main feature || return $?
	tip=$(git rev-parse feature)
	base=$(git rev-parse main)
	git -C "$W/ws2" replace "$tip" "$base" || return $?
	printf 'keep this edit\n' >>"$W/ws2/src/f1.txt"
	git -C "$1" review workspace finish "$W/ws-fixes" "$W/ws2"
}
fin_replace_edit() {
	git review workspace open "$1" -- main feature || return $?
	git review workspace open "$W/ws2" -- main feature || return $?
	tip=$(git rev-parse feature)
	base=$(git rev-parse main)
	git -C "$W/ws2" replace "$tip" "$base" || return $?
	printf 'edited\n' >>"$1/src/f1.txt"
	git -C "$1" add src/f1.txt
	printf 'keep this edit\n' >>"$W/ws2/src/f1.txt"
	git -C "$1" review workspace finish "$W/ws-fixes" "$W/ws2"
}
resume_unmerged() {
	fin_conflict "$1"
	git -C "$W/ws-fixes" review workspace resume "$W/co"
}
resume_markers() {
	fin_conflict "$1"
	git -C "$W/ws-fixes" add -A
	git -C "$W/ws-fixes" review workspace resume "$W/co"
}
resume_ok() {
	fin_conflict "$1"
	printf 'a\nresolved\n' >"$W/ws-fixes/src/f1.txt"
	git -C "$W/ws-fixes" add src/f1.txt
	git -C "$W/ws-fixes" review workspace resume "$W/co"
}
resume_complete() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace finish "$W/ws-fixes" || return $?
	git -C "$W/ws-fixes" review workspace resume "$W/co"
}
resume_applying() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace finish "$W/ws-fixes" || return $?
	printf '1 1 applying\n' >"$W/ws-fixes/.git/review-workspace-finish/progress"
	git -C "$W/ws-fixes" review workspace resume "$W/co"
}
resume_bad_format() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace finish "$W/ws-fixes" || return $?
	printf 'nope\n' >"$W/ws-fixes/.git/review-workspace-finish/format"
	git -C "$W/ws-fixes" review workspace resume "$W/co"
}
resume_patch() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace finish "$W/ws-fixes" || return $?
	printf 'patch\n' >"$W/ws-fixes/.git/review-workspace-finish/format"
	printf '1 1 ready\n' >"$W/ws-fixes/.git/review-workspace-finish/progress"
	git -C "$W/ws-fixes" review workspace resume "$W/co"
}
resume_missing() {
	git review workspace open "$1" -- main feature || return $?
	git -C "$1" review workspace resume "$W/co"
}

runf "--help no es ayuda" go "$W/nowhere6" ws_dash_help
runf "launch sin verbo" go "$W/nowhere7" launch_none
runf "launch con verbo ajeno" go "$W/nowhere8" launch_bad
runf "launch con bandera prohibida" go "$W/nowhere9" launch_flag
runf "checkout fuera de un repo" go "$W/out-co" co_outside
runf "finish fuera de un repo" go-error "$W/out-fin" fin_outside
runf "checkout en main" go "$W/main-co" co_main
runf "checkout del rango completo" "go,go" "$W/full-co" co_full
runf "checkout del rango completo, abierto por el shell" go "$W/full-sh" co_full_shell
runf "checkout parcial" "go,go" "$W/part" co_partial
runf "checkout parcial porcelain, abierto por el shell" go "$W/part-sh" co_partial_shell
runf "checkout aislado sin directorio" "go,go" "$W/co-nodir" co_no_dir
runf "checkout con dos directorios" "go,go" "$W/co-two" co_two
runf "finish limpio" "go,go" "$W/fin-clean" fin_clean
runf "finish con una edición" "go,go" "$W/fin-edit" fin_edit
runf "finish con una edición, abierto por el shell" go "$W/fin-sh" fin_edit_shell
runf "--with-shared en un workspace" "go,go" "$W/fin-shd" fin_shared_iso
runf "finish sin directorio" "go,go" "$W/fin-nodir" fin_no_dir
runf "finish que combina dos ediciones" "go,go,go-error" "$W/fin-cfl" fin_conflict
runf "finish con reemplazo en el extra" "go,go,go" "$W/fin-rep" fin_replace
runf "finish con edición y reemplazo en el extra" "go,go,go" "$W/fin-re2" fin_replace_edit
runf "resume con conflictos sin resolver" "go,go,go-error,go" "$W/re-un" resume_unmerged
runf "resume con marcadores" "go,go,go-error,go" "$W/re-mk" resume_markers
runf "resume de un conflicto resuelto" "go,go,go-error,go" "$W/re-ok" resume_ok
runf "resume de un finish completo" "go,go,go" "$W/re-done" resume_complete
runf "resume interrumpido" "go,go,go" "$W/re-app" resume_applying
runf "resume con formato inválido" "go,go,go" "$W/re-fmt" resume_bad_format
runf "resume en formato patch" "go,go,fallback=formato patch" "$W/re-patch" resume_patch
runf "resume fuera de una salida" "go,go" "$W/re-miss" resume_missing

# Reviews activas: el árbol tiene que estar limpio. El id de sesión no coincide.
repo "$R" 0
active_edit() {
	git review start --offline --no-walk feature || return $?
	printf 'edited\n' >>src/f1.txt
	git add src/f1.txt
	git review workspace finish "$W/ws-fixes"
}
active_rel() {
	git review start --offline --no-walk feature || return $?
	mkdir -p src/deep
	( cd src/deep && git review workspace finish ../../../ws-fixes )
}
active_step() {
	git review start --offline --step feature || return $?
	git review workspace checkout "$W/co"
}
active_read() {
	git review start --offline --step feature || return $?
	git config --unset branch.review/feature.reviewreadstep
	git review workspace checkout
}
active_numeric() {
	git review start --offline --step feature || return $?
	git config branch.review/feature.reviewstep 1
	git review workspace checkout
}
active_num_finish() {
	git review start --offline --step feature || return $?
	git config branch.review/feature.reviewstep 9
	git review workspace finish "$W/ws-fixes"
}
active_main() { git review workspace finish "$W/ws-fixes"; }
close_main() { git review workspace finish --with-shared "$W/ws-fixes"; }

runf "finish de una review whole con edición" "go,go" "$W/act" active_edit
runf "finish relativo desde un subdirectorio" "go,go" "$W/act-rel" active_rel
runf "checkout de un step en la punta" "go,go" "$W/act-step" active_step
runf "checkout con cursor de lectura ausente" "go,go" "$W/act-read" active_read
runf "checkout de un step numérico" "go,fallback=reviewstep distinto de tip" "$W/act-num" active_numeric
runf "finish de un step numérico" "go,fallback=reviewstep distinto de tip" "$W/act-nfin" active_num_finish
runf "finish fuera de una review" go "$W/act-main" active_main
runf "finish --with-shared fuera de una review" "fallback=cierre de la review" "$W/act-close" close_main
runf "launch de start --offline" go "$W/act-launch" launch_ok

# finish --resume-close / --close-resolved de una review en el lugar. El primer
# finish de la función lo escribe el mismo lado que después lo reanuda.
# `workspace finish <dir>` no graba finishowner (sólo lo hace un cierre). Los
# dos lados mueren «belongs to another review» antes de leer el progreso, así
# que borrar ese archivo se queda en Go. El fallback del archivo ausente está
# en parity-wsfinish.sh, sobre un cierre de verdad.
active_pending() {
	export XDG_STATE_HOME="$W/state"
	git review start --offline --no-walk feature || return $?
	printf 'edited\n' >>src/f1.txt
	git add src/f1.txt
	git review workspace finish "$W/ws-fixes" || return $?
	git config --unset-all branch.review/feature.reviewworkspacefinish || true
	git config branch.review/feature.reviewworkspacepending "$W/ws-fixes"
}
active_resume_close() { active_pending && git review workspace finish --resume-close ''; }
active_close_resolved() { active_pending && git review workspace finish --close-resolved "$W/ws-fixes"; }
active_resume_none() {
	git review start --offline --no-walk feature || return $?
	git review workspace finish --resume-close ''
}
active_resume_dirty() {
	active_pending || return $?
	gd=$(git -C "$W/ws-fixes" rev-parse --absolute-git-dir)
	count=$(awk 'NR==1 { print $2 }' "$gd/review-workspace-finish/progress")
	printf '%s %s ready\n' "$((count + 1))" "$count" >"$gd/review-workspace-finish/progress"
	printf 'dirty\n' >>"$W/ws-fixes/src/f1.txt"
	git review workspace finish --resume-close ''
}
active_resume_applying() {
	active_pending || return $?
	gd=$(git -C "$W/ws-fixes" rev-parse --absolute-git-dir)
	count=$(awk 'NR==1 { print $2 }' "$gd/review-workspace-finish/progress")
	printf '1 %s applying\n' "$count" >"$gd/review-workspace-finish/progress"
	git review workspace finish --resume-close ''
}
active_resume_missing() {
	active_pending || return $?
	gd=$(git -C "$W/ws-fixes" rev-parse --absolute-git-dir)
	rm -f "$gd/review-workspace-finish/progress"
	git review workspace finish --resume-close ''
}
active_closed_resume() {
	git review start --offline --no-walk feature || return $?
	printf 'edited\n' >>src/f1.txt
	git add src/f1.txt
	git review workspace finish "$W/ws-fixes" || return $?
	git review finish --resume
}

runf "resume-close sin pending" go "$W/re-none" active_resume_none
runf "resume-close de un cierre completo" go "$W/re-close" active_resume_close
runf "close-resolved de un cierre completo" go "$W/re-cres" active_close_resolved
runf "resume-close con el árbol sucio" go "$W/re-dirty" active_resume_dirty
runf "resume-close interrumpido en applying" go "$W/re-app2" active_resume_applying
runf "resume-close sin progreso" go "$W/re-miss2" active_resume_missing
runf "finish --resume con la review cerrada" go "$W/re-shut" active_closed_resume

echo "fallas: $fails"
[ "$fails" -eq 0 ]
