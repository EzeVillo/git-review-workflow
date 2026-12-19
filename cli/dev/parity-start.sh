#!/usr/bin/env bash
# Compara `git review start` del shell y de Go: salida, código y el estado
# completo que queda (HEAD, refs, .git/config, índice, árbol de trabajo,
# comentarios y restos temporales).
# Uso: parity-start.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# Por caso: arma el repo, lo copia, corre el shell (GIT_REVIEW_GO_INNER=1) y
# registra; restaura la copia en la misma ruta, corre Go y compara. El id de
# la sesión de comentarios y el token de --prepare no son reproducibles: se
# normalizan antes de comparar. El commit del rango también, porque su fecha
# es "ahora".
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
R=$W/r

state() { # state <archivo>: todo lo que start puede cambiar, con ids normalizados
	(
		cd "$R" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		sid=$(git config --get-regexp 'reviewcommentssession$' 2>/dev/null | awk 'NR==1 { print $2 }' || true)
		cid=$(git config --get-regexp 'reviewcommentscontext$' 2>/dev/null | awk 'NR==1 { print $2 }' || true)
		# El id de contexto y la fecha de created los elige el shell; el commit
		# de un rango explícito lleva la hora actual. Se comparan sin eso.
		filt() {
			local expr=()
			[ -n "$sid" ] && expr+=(-e "s/$sid/SESSION/g")
			[ -n "$cid" ] && expr+=(-e "s/$cid/CONTEXT/g")
			expr+=(-e $'s/^created\t.*/created\tTIME/')
			sed "${expr[@]}" "$1"
		}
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
		echo "## config"
		filt "$gd/config"
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
		done
		echo "## gitdir"
		cd "$gd" && find review-comments review-walkthrough review-saved-walkthrough 2>/dev/null | LC_ALL=C sort |
			while IFS= read -r f; do
				show=$f
				[ -n "$sid" ] && show=${show//$sid/SESSION}
				[ -n "$cid" ] && show=${show//$cid/CONTEXT}
				if [ -f "$f" ]; then
					h=$(filt "$f" | git hash-object --stdin)
					printf '%s %s\n' "$h" "$show"
				else
					printf 'dir %s\n' "$show"
				fi
			done
		echo "## restos"
		find "$gd" -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' -o -name 'start.*' \) -printf '%f\n' | LC_ALL=C sort
		echo "## submódulos"
		if [ -d "$gd/modules" ]; then
			find "$gd/modules" -name HEAD -path '*/modules/*' | LC_ALL=C sort | while IFS= read -r h; do
				m=${h%/HEAD}
				[ -f "$m/config" ] || continue
				printf '# %s\n' "${m#"$gd"/}"
				git --git-dir="$m" rev-parse HEAD
				git --git-dir="$m" for-each-ref --format='%(refname) %(objectname)'
				git --git-dir="$m" reflog show --format='%H %gs' --all 2>/dev/null | git hash-object --stdin
			done
		fi
		git submodule status --recursive 2>&1
		echo "## managed"
		# El checkout de --isolated vive fuera del repo. El directorio
		# review.XXXXXX y el token del pending no son reproducibles.
		mroot="$XDG_STATE_HOME/git-review/reviews"
		if [ ! -d "$mroot" ]; then
			echo absent
		else
			find "$mroot" -mindepth 1 -maxdepth 1 -type d | LC_ALL=C sort | while IFS= read -r parent; do
				echo "### $(basename "$parent")"
				dest="$parent/checkout"
				if [ ! -d "$dest" ]; then echo 'sin checkout'; continue; fi
				(
					cd "$dest" || exit 1
					gd=$(git rev-parse --absolute-git-dir)
					echo "## top"; git rev-parse --show-toplevel
					echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
					echo "## rev"; git rev-parse HEAD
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
					echo "## marker"
					if [ -f "$gd/review-checkout-origin" ]; then cat "$gd/review-checkout-origin"; else echo absent; fi
					echo "## index"; git ls-files --stage
					echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
					echo "## worktree"
					find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
						printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
					done
					echo "## gitdir"
					# El archivo gitdir nombra el checkout (review.XXXXXX no es
					# reproducible). El pending y la session-key guardan el oid
					# con la hora actual: se compara el commit sin author ni
					# committer, igual que en ## refs.
					cd "$gd" && find . -type f ! -path './logs/*' ! -name index -print | LC_ALL=C sort |
						while IFS= read -r f; do
							show=$f
							case "$f" in
							./refs/worktree/review-start/pending/*)
								show=./refs/worktree/review-start/pending/TOKEN
								oid=$(tr -d '[:space:]' <"$f")
								h=$(git cat-file -p "$oid" | grep -v -e '^author ' -e '^committer ' | git hash-object --stdin)
								printf '%s %s\n' "$h" "$show"
								continue
								;;
							./refs/worktree/review-start/session-key/*)
								oid=$(tr -d '[:space:]' <"$f")
								h=$(git cat-file -p "$oid" | grep -v -e '^author ' -e '^committer ' | git hash-object --stdin)
								printf '%s %s\n' "$h" "$show"
								continue
								;;
							esac
							h=$(sed -E 's#review\.[A-Za-z0-9]{6}#review.DIR#g' "$f" | git hash-object --stdin)
							printf '%s %s\n' "$h" "$show"
						done
					echo "## logs"
					if [ -d logs ]; then find logs -type f -print | LC_ALL=C sort; fi
				)
			done
		fi
		# --workspace deja un repo aparte en una ruta fija. No está dentro de $R.
		echo "## ws"
		for dest in "$W/ws-out" "$W/ws out"; do
			printf '### %s\n' "$(basename -- "$dest")"
			if [ ! -e "$dest" ]; then echo absent; continue; fi
			echo exists
			if [ ! -d "$dest/.git" ] && [ ! -f "$dest/.git" ]; then
				find "$dest" -print | LC_ALL=C sort
				continue
			fi
			(
				cd "$dest" || exit 1
				gd=$(git rev-parse --absolute-git-dir)
				echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
				echo "## rev"; git rev-parse HEAD
				echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
				echo "## config"; sed -E 's#review\.[A-Za-z0-9]{6}#review.DIR#g' "$gd/config"
				echo "## index"; git ls-files --stage
				echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
				echo "## worktree"
				find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
					printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
				done
				echo "## gitdir"
				cd "$gd" && find . -type f ! -path './logs/*' ! -name index -print | LC_ALL=C sort |
					while IFS= read -r f; do
						printf '%s %s\n' "$(sed -E 's#review\.[A-Za-z0-9]{6}#review.DIR#g' "$f" | git hash-object --stdin)" "$f"
					done
			)
		done
	) >"$1" 2>&1
}

# La salida de --prepare nombra el token. El directorio review.XXXXXX de un
# checkout aislado tampoco es reproducible.
norm_out() {
	sed -E -e $'s/^(start-prepared\t)[0-9a-f]+/\\1TOKEN/' -e 's#review\.[A-Za-z0-9]{6}#review.DIR#g' \
		-e '/--workspace <dir>/d' -e '/^[[:space:]]*diff and --step$/d' "$1"
}

# run <nombre> <esperado: go|fallback|shell> <args de git review...>
# Corre desde $PWD, que debe estar dentro de $R.
run() {
	local name=$1 want=$2; shift 2
	local here_dir=$PWD got
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	# El checkout aislado y el destino de --workspace quedan fuera de $R.
	rm -rf "$XDG_STATE_HOME/git-review" "$W/ws-out" "$W/ws out"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	rm -rf "$XDG_STATE_HOME/git-review" "$W/ws-out" "$W/ws out"
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	norm_out "$W/sh.out" >"$W/sh.norm"
	norm_out "$W/go.out" >"$W/go.norm"
	# El $0 del verbo workspace cambia entre /tmp (bash) y C:/ (el fallback de Go).
	norm_out "$W/sh.err" | sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#' >"$W/sh.errn"
	norm_out "$W/go.err" | sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#' >"$W/go.errn"
	norm_out "$W/sh.state" >"$W/sh.staten"
	norm_out "$W/go.state" >"$W/go.staten"
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.norm" "$W/go.norm" && cmp -s "$W/sh.errn" "$W/go.errn" &&
		cmp -s "$W/sh.staten" "$W/go.staten" && path_want "$want"; then
		printf 'ok    %-44s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.norm" "$W/go.norm" | head -30
		diff "$W/sh.errn" "$W/go.errn" | head -15
		diff "$W/sh.staten" "$W/go.staten" | head -40
	fi
	# El caso siguiente parte del mismo repo de entrada, no de la review abierta.
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
}

# path_ok: con «go», cada línea del log es go o go:…. Un fallback se compara
# entero, razón incluida.
path_ok() {
	local want=$1 line
	if [ "$want" = go ]; then
		[ -s "$W/go.log" ] || return 1
		while IFS= read -r line; do
			case "$line" in
			go | go:*) ;;
			*) return 1 ;;
			esac
		done <"$W/go.log"
		return 0
	fi
	[ "$(head -1 "$W/go.log")" = "$want" ]
}

# path_want: «go» exige el log entero en Go. «fallback: …» compara la razón.
# «fallback» o «shell» a secas miran sólo el prefijo de la primera línea.
path_want() {
	local want=$1 got
	case "$want" in
	go) path_ok go ;;
	fallback:*) path_ok "$want" ;;
	*)
		got=$(head -1 "$W/go.log" | cut -d: -f1)
		[ -n "$got" ] || got=shell
		[ "$got" = "$want" ]
		;;
	esac
}

runfn() {
	local name=$1 want=$2 fn=$3
	local here_dir=$PWD got
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	rm -rf "$XDG_STATE_HOME/git-review" "$W/ws-out" "$W/ws out"
	GIT_REVIEW_GO_INNER=1 "$fn" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	rm -rf "$XDG_STATE_HOME/git-review" "$W/ws-out" "$W/ws out"
	: >"$W/go.log"
	"$fn" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	norm_out "$W/sh.out" >"$W/sh.norm"
	norm_out "$W/go.out" >"$W/go.norm"
	norm_out "$W/sh.err" | sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#' >"$W/sh.errn"
	norm_out "$W/go.err" | sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#' >"$W/go.errn"
	norm_out "$W/sh.state" >"$W/sh.staten"
	norm_out "$W/go.state" >"$W/go.staten"
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.norm" "$W/go.norm" && cmp -s "$W/sh.errn" "$W/go.errn" &&
		cmp -s "$W/sh.staten" "$W/go.staten" && path_ok "$want"; then
		printf 'ok    %-44s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(head -1 "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.norm" "$W/go.norm" | head -30
		diff "$W/sh.errn" "$W/go.errn" | head -15
		diff "$W/sh.staten" "$W/go.staten" | head -40
	fi
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
}

start_token() { awk -F '\t' '$1=="start-prepared"{print $2; exit}'; }

# --prepare y la apertura. Sin GIT_REVIEW_GO_INNER forzado, cada pasada usa
# su propia implementación. from_shell y from_go cruzan el token.
start_prepare_out() {
	git review start --prepare --offline --base main -- feature
}
prepared_open() {
	local out token
	out=$(start_prepare_out)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --prepared="$token" --offline --base main --no-walk -- feature
}
prepared_from_shell() {
	local out token
	out=$(GIT_REVIEW_GO_INNER=1 git review start --prepare --offline --base main -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --prepared="$token" --offline --base main --no-walk -- feature
}
prepared_from_go() {
	local out token
	out=$(GIT_REVIEW_GO_INNER= git review start --prepare --offline --base main -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --prepared="$token" --offline --base main --no-walk -- feature
}
# --prepare con borrador y la apertura que lo lee. Sin --no-walk: el orden es
# el del revisor. from_shell y from_go cruzan quién escribe el token.
prepare_draft_open() {
	local out token
	draft '# Mi orden\n\n## 1. src/f1.txt\nMio.\n> key\n\n## 2. lib/f1.txt\nDespués.\n'
	out=$(git review start --prepare --offline --base main -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --prepared="$token" --offline --base main -- feature
}
prepare_draft_from_shell() {
	local out token
	draft '# Mi orden\n\n## 1. src/f1.txt\nMio.\n> key\n\n## 2. lib/f1.txt\nDespués.\n'
	out=$(GIT_REVIEW_GO_INNER=1 git review start --prepare --offline --base main -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --prepared="$token" --offline --base main -- feature
}
prepare_draft_from_go() {
	local out token
	draft '# Mi orden\n\n## 1. src/f1.txt\nMio.\n> key\n\n## 2. lib/f1.txt\nDespués.\n'
	out=$(GIT_REVIEW_GO_INNER= git review start --prepare --offline --base main -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --prepared="$token" --offline --base main -- feature
}
prepared_foreign() {
	local out token
	out=$(start_prepare_out)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --prepared="$token" --offline --base main --no-walk -- main
}
prepared_mode() {
	local out token
	out=$(start_prepare_out)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --prepared="$token" --base main --no-walk -- feature
}
prepared_released() {
	local out token
	out=$(start_prepare_out)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git update-ref -d "refs/worktree/review-start/pending/$token"
	git review start --prepared="$token" --offline --base main --no-walk -- feature
}
prepared_stale() {
	local out token oid tree full first rest ancestry subj parents new
	out=$(start_prepare_out)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	oid=$(git rev-parse "refs/worktree/review-start/pending/$token")
	tree=$(git rev-parse "$oid^{tree}")
	full=$(git log -1 --format=%B "$oid")
	first=${full%%$'\n'*}
	rest=${full#*$'\n'}
	ancestry=${first##* }
	subj=${first%" $ancestry"}
	msg=$(printf '%s %s\n%s' "$subj" 0000000000000000000000000000000000000000 "$rest")
	parents=$(git log -1 --format=%P "$oid")
	set --
	for p in $parents; do set -- "$@" -p "$p"; done
	new=$(GIT_AUTHOR_DATE= GIT_COMMITTER_DATE= git -c user.name='Git Review' -c user.email='git-review@localhost' -c commit.gpgSign=false \
		commit-tree "$tree" "$@" -m "$msg")
	git update-ref "refs/worktree/review-start/pending/$token" "$new"
	git review start --prepared="$token" --offline --base main --no-walk -- feature
}
prepared_twice() {
	local out token
	out=$(start_prepare_out)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --prepared="$token" --offline --base main --no-walk -- feature
	git review start --prepared="$token" --offline --base main --no-walk -- feature
}
prepared_iso() {
	local out token
	out=$(start_prepare_out)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --isolated --prepared="$token" --offline --base main --no-walk -- feature
}
prepared_iso_from_shell() {
	local out token
	out=$(GIT_REVIEW_GO_INNER=1 git review start --prepare --offline --base main -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --isolated --prepared="$token" --offline --base main --no-walk -- feature
}
prepared_iso_from_go() {
	local out token
	out=$(GIT_REVIEW_GO_INNER= git review start --prepare --offline --base main -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | start_token)
	git review start --isolated --prepared="$token" --offline --base main --no-walk -- feature
}

# ── Camino cubierto ──────────────────────────────────────────────────────────
# PARITY_ONLY=isolated salta esta parte y arranca en el checkout aislado.

if [ "${PARITY_ONLY:-}" != isolated ]; then
repo "$R" 1
run "prepare --offline, con walkthrough" go start --prepare --offline feature
run "walk" go start --offline feature
run "whole, --no-walk" go start --offline --no-walk feature
run "step" go start --offline --step feature

repo "$R" 0
run "prepare --offline, sin walkthrough" go start --prepare --offline feature
run "whole, sin walkthrough" go start --offline feature
run "step, sin walkthrough" go start --offline --step feature
GIT_REVIEW_ADVICE=0 run "whole, consejo apagado" go start --offline feature
unset GIT_REVIEW_ADVICE

repo "$R" 1
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse main)"
run "prepare con marca previa" go start --prepare --offline feature
run "walk con nota de previo" go start --offline feature
GIT_REVIEW_ADVICE=0 run "walk, nota de previo sin consejo" go start --offline feature
unset GIT_REVIEW_ADVICE

repo "$R" 1
mkdir -p src/deep
cd src/deep && run "walk desde un subdirectorio" go start --offline feature
cd "$R" || exit 1
cd src/deep && run "step desde un subdirectorio" go start --offline --step feature
cd "$R" || exit 1
cd src/deep && run "prepare desde un subdirectorio" go start --prepare --offline feature
cd "$R" || exit 1

repo "$R" 1
run "prepare --base" go start --prepare --offline --base main -- feature

repo "$R" 0
git switch --quiet feature
mkdir -p .review
printf '# Walkthrough\n\n## 1. no/esta.txt\nNada.\n' >.review/walkthrough.md
git add .review/walkthrough.md
git commit --quiet -m 'walkthrough que no aplica'
git switch --quiet main
run "whole, walkthrough que no aplica" go start --offline feature

# El hook corre dentro de git switch. Si deja el árbol sucio, la rama se
# conserva; si no, se vuelve al checkout de origen y se borra.
repo "$R" 1
hook=$(git rev-parse --git-path hooks/post-checkout)
mkdir -p "$(dirname "$hook")"
cat >"$hook" <<'EOF'
#!/bin/sh
printf 'checkout hook refused\n' >&2
if [ "${REVIEW_HOOK_EDIT:-0}" = 1 ]; then printf 'hook work\n' >>src/f1.txt; fi
exit 1
EOF
chmod +x "$hook"
run "hook de checkout, árbol limpio" go-error start --offline feature
REVIEW_HOOK_EDIT=1 run "hook de checkout que escribe" go-error start --offline feature
unset REVIEW_HOOK_EDIT

# --delta: la marca local apunta al primer commit de feature y un segundo
# commit cambia un archivo del walkthrough y agrega otro que no está.
delta_repo() { # delta_repo <con-walkthrough:0|1>
	repo "$R" "$1"
	git switch --quiet feature
	printf 'a\nchanged\nagain\n' >src/f1.txt
	printf 'fuera\n' >lib/extra.txt
	git add -A; git commit --quiet -m second
	git switch --quiet main
	git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature~1)"
}
delta_repo 1
run "delta, walk" go start --offline --delta feature
run "delta, -d" go start --offline -d feature
run "delta, whole --no-walk" go start --offline --delta --no-walk feature
run "delta, step" go start --offline --delta --step feature
run "delta, prepare" go start --prepare --offline --delta -- feature
cd src && run "delta desde un subdirectorio" go start --offline --delta feature
cd "$R" || exit 1
delta_repo 0
run "delta, whole sin walkthrough" go start --offline --delta feature
GIT_REVIEW_ADVICE=0 run "delta, consejo apagado" go start --offline --delta feature
unset GIT_REVIEW_ADVICE
run "delta, step sin walkthrough" go start --offline --step --delta feature

# --from con --offline: el corte se resuelve en local y fija la sesión.
delta_repo 1
git config --unset reviewworkflowlocal.feature.reviewed
run "from, walk" go start --offline --from feature~1 feature
run "from=, step" go start --offline --from=feature~1 --step feature
run "from, --no-walk" go start --offline --no-walk --from feature~1 feature
run "from, prepare" go start --prepare --offline --from feature~1 -- feature
run "from en la base" go start --offline --from main feature
cd src && run "from desde un subdirectorio" go start --offline --from feature~1 feature
cd "$R" || exit 1
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature~1)"
run "from con marca previa" go start --offline --from main feature
run "from con marca previa, prepare" go start --prepare --offline --from main -- feature
delta_repo 0
run "from sin walkthrough" go start --offline --from feature~1 feature
run "from sin walkthrough, step" go start --offline --step --from feature~1 feature

# Borrador del revisor: reemplaza al walkthrough del autor (walk_read).
draft() { # draft <contenido printf>
	local gd; gd=$(git rev-parse --absolute-git-dir)
	mkdir -p "$gd/review-walkthrough"
	# shellcheck disable=SC2059 # el formato es el contenido
	printf "$1" >"$gd/review-walkthrough/feature.md"
}
repo "$R" 1
draft '# Mi orden\n\nPrimero lo de lib.\n\n## 1. lib/f2.txt\nEmpiezo acá.\n> key\n\n## 2. src/f1.txt\nDespués.\n'
run "borrador, walk" go start --offline feature
run "borrador, step" go start --offline --step feature
run "borrador, --no-walk" go start --offline --no-walk feature
cd src && run "borrador desde un subdirectorio" go start --offline feature
cd "$R" || exit 1
repo "$R" 0
draft '# Mi orden\n\n## 1. src/f3.txt\nSolo esto.\n'
run "borrador sin walkthrough del autor" go start --offline feature
draft '# Mi orden\n\n## 1. no/esta.txt\nNada.\n'
run "borrador que no aplica" go start --offline feature
draft ''
run "borrador vacío, sin walkthrough" go start --offline feature
GIT_REVIEW_ADVICE=0 run "borrador vacío, consejo apagado" go start --offline feature
unset GIT_REVIEW_ADVICE
run "borrador vacío, step" go start --offline --step feature
draft ' \n\t\n'
run "borrador sólo espacios" go start --offline feature
repo "$R" 1
draft ''
run "borrador vacío, walkthrough del autor" go start --offline feature
repo "$R" 0
git switch --quiet feature
mkdir -p .review
printf '# Walkthrough\n\n## 1. no/esta.txt\nNada.\n' >.review/walkthrough.md
git add .review/walkthrough.md
git commit --quiet -m 'walkthrough que no aplica'
git switch --quiet main
draft ''
run "borrador vacío, walkthrough que no aplica" go start --offline feature
delta_repo 0
draft ''
run "borrador vacío con --delta" go start --offline --delta feature

# `.review/comments.md` en la punta (comments_begin_session con semilla).
comments_tip() { # comments_tip <con-walkthrough:0|1> <contenido printf>
	repo "$R" "$1"
	git switch --quiet feature
	mkdir -p .review
	# shellcheck disable=SC2059 # el formato es el contenido
	printf "$2" >.review/comments.md
	git add .review/comments.md
	git commit --quiet -m comments
	git switch --quiet main
}
marker='<!-- git-review-comments v1\ncontext 1111111111111111111111111111111111111111\n-->\n'
comments_tip 1 '## 9. Manual question\n'
run "comments.md manual, walk" go start --offline feature
run "comments.md manual, step" go start --offline --step feature
run "comments.md manual, --no-walk" go start --offline --no-walk feature
run "comments.md manual, prepare" go start --prepare --offline feature
comments_tip 0 '## 1. src/f1.txt\nUna pregunta.\n'
run "comments.md manual, sin walkthrough" go start --offline feature
comments_tip 1 "$marker"
run "comments.md con marcador portable" go start --offline feature
run "marcador portable, step" go start --offline --step feature
comments_tip 1 '<!-- git-review-comments v1\ncontext zzz\n-->\n'
run "comments.md con marcador inválido" go start --offline feature
# El mismo documento en la base: no siembra, la sesión queda provisional.
comments_tip 1 "$marker"
git merge --quiet --ff-only feature
git switch --quiet feature
printf 'otra\n' >>src/f2.txt
git commit --quiet -am otra
git switch --quiet main
run "comments.md heredado de la base" go start --offline feature
# Un marcador heredado y prosa nueva: no siembra (no es portable).
git switch --quiet feature
printf '%b' "$marker" '## 2. src/f2.txt\nNueva.\n' >.review/comments.md
git commit --quiet -am mas
git switch --quiet main
run "marcador heredado con prosa nueva" go start --offline feature
delta_repo 1
git switch --quiet feature
mkdir -p .review
printf '## 9. Q\n' >.review/comments.md
git add .review/comments.md
git commit --quiet -m comments
git switch --quiet main
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature~2)"
run "comments.md con --delta" go start --offline --delta feature

# Contextos de comentarios de reviews anteriores (comments_context_resolve).
# El shell los prepara: abrir, comentar y abortar retiene el resultado.
prior_review() { # prior_review <args de start...>
	GIT_REVIEW_GO_INNER=1 git review start --offline "$@" >/dev/null 2>&1 &&
		GIT_REVIEW_GO_INNER=1 git review comments add --document local --text 'Una observación.' >/dev/null 2>&1 &&
		GIT_REVIEW_GO_INNER=1 git review abort >/dev/null 2>&1 || { echo "preparación falló" >&2; exit 2; }
}
repo "$R" 1
prior_review feature
run "contexto que continúa, misma punta" go start --offline feature
run "contexto que continúa, step" go start --offline --step feature
run "contexto que continúa, prepare" go start --prepare --offline feature
git switch --quiet feature
printf 'mas\n' >>src/f2.txt
git commit --quiet -am mas
git switch --quiet main
run "contexto que continúa, punta nueva" go start --offline feature
# Con un resultado retenido (finish y clean --keep-fixes): Local vuelve.
repo "$R" 1
GIT_REVIEW_GO_INNER=1 git review start --offline feature >/dev/null 2>&1 &&
	GIT_REVIEW_GO_INNER=1 git review comments add --document local --text 'Retenida.' >/dev/null 2>&1 &&
	GIT_REVIEW_GO_INNER=1 git review finish >/dev/null 2>&1 &&
	GIT_REVIEW_GO_INNER=1 git review clean --keep-fixes feature >/dev/null 2>&1 &&
	git switch --quiet main || { echo "preparación falló" >&2; exit 2; }
git branch -D --quiet review-fixes/feature 2>/dev/null || true
git switch --quiet feature
printf 'mas\n' >>src/f3.txt
git commit --quiet -am 'despues del finish'
git switch --quiet main
run "contexto con resultado retenido" go start --offline feature
run "resultado retenido, step" go start --offline --step feature
# Dos contextos que continúan: ambiguo, sesión provisional.
gd=$(git rev-parse --absolute-git-dir)
ctx=$(ls "$gd/review-comments/contexts")
cp -R "$gd/review-comments/contexts/$ctx" "$gd/review-comments/contexts/2222222222222222222222222222222222222222"
sed -i "s#^context\t.*#context\t2222222222222222222222222222222222222222#" "$gd/review-comments/contexts/2222222222222222222222222222222222222222/manifest"
run "dos contextos: ambiguo" go start --offline feature
# Un force-push: el contexto no continúa la punta y la deja ambigua.
repo "$R" 1
prior_review feature
git switch --quiet feature
git commit --quiet --amend -m reescrito
git switch --quiet main
run "contexto tras un force-push" go start --offline feature
# El contexto de otra rama no cuenta: queda fresco.
repo "$R" 1
git branch otra feature
prior_review otra
run "contexto de otra rama" go start --offline feature
# Un contexto y un comments.md con semilla en la punta.
comments_tip 1 '## 9. Manual question\n'
prior_review feature
git switch --quiet feature
printf '## 9. Manual question\n## 10. Otra\n' >.review/comments.md
git commit --quiet -am 'mas comentarios'
git switch --quiet main
run "contexto y comments.md nuevo" go start --offline feature

# Checkouts anidados. deps/child es un submódulo poblado; feature avanza su
# gitlink a un commit que el hijo ya tiene (agrega `tracked`). Sin
# submodule.recurse Git no entra al hijo; con él, el guard del hijo exige que
# esté limpio y que sus ignorados no choquen con el commit nuevo.
CHILD=$W/child
subrepo() { # subrepo [<oid del gitlink de feature>]
	rm -rf "$CHILD"
	git config --global protocol.file.allow always
	git init --quiet "$CHILD"
	printf 'old\n' >"$CHILD/version"
	git -C "$CHILD" add version
	git -C "$CHILD" commit --quiet -m initial
	repo "$R" 1
	git submodule add --quiet --name child "$CHILD" deps/child
	git commit --quiet -m 'add child'
	printf 'new\n' >"$CHILD/version"
	printf 'tracked\n' >"$CHILD/tracked"
	git -C "$CHILD" add -A
	git -C "$CHILD" commit --quiet -m update
	git -C deps/child fetch --quiet origin main
	git switch --quiet feature
	git merge --quiet --no-edit main
	if [ -n "${1:-}" ]; then
		git update-index --cacheinfo "160000,$1,deps/child"
	else
		git -C deps/child checkout --quiet "$(git -C "$CHILD" rev-parse HEAD)"
		git add deps/child
	fi
	git commit --quiet -m 'bump child'
	git switch --quiet main
	git submodule update --quiet
	git config --global --unset protocol.file.allow
}
child_exclude() { # child_exclude <patrón>: ignorado sólo dentro del hijo
	printf '%s\n' "$1" >>"$(git -C deps/child rev-parse --absolute-git-dir)/info/exclude"
}
subrepo
run "submódulo poblado, walk" go start --offline feature
run "submódulo poblado, step" go start --offline --step feature
run "submódulo poblado, --no-walk" go start --offline --no-walk feature
run "submódulo poblado, prepare" go start --prepare --offline feature
cd src && run "submódulo poblado, desde src/" go start --offline feature
cd "$R" || exit 1
git config submodule.recurse true
run "submodule.recurse, walk" go start --offline feature
run "submodule.recurse, step" go start --offline --step feature
child_exclude 'cache/'
mkdir -p deps/child/cache
printf 'local\n' >deps/child/cache/data
run "submodule.recurse, ignorado sin choque" go start --offline feature
child_exclude 'tracked'
printf 'mio\n' >deps/child/tracked
run "submodule.recurse, ignorado que choca" fallback start --offline feature
rm deps/child/tracked
git config diff.ignoreSubmodules all
printf 'tocado\n' >deps/child/version
run "submodule.recurse, hijo con cambios" fallback start --offline feature
git -C deps/child checkout --quiet -- version
git config --unset diff.ignoreSubmodules

# El gitlink de feature nombra un commit que el hijo no tiene: offline no lo
# trae y el switch recursivo falla (vuelve a main y borra la rama).
subrepo 1111111111111111111111111111111111111111
git config submodule.recurse true
run "submodule.recurse, commit ausente" go-error start --offline --no-walk feature
git config --unset submodule.recurse
run "commit ausente sin recursión" go start --offline --no-walk feature

# feature quita el submódulo: sin recursión el checkout queda retenido; con
# ella sería --remove (al shell).
subrepo
git switch --quiet feature
git rm --quiet -r --cached deps/child
git commit --quiet -m 'drop child'
git switch --quiet main
git submodule update --quiet
run "submódulo quitado, sin recursión" go start --offline feature
git config submodule.recurse true
run "submódulo quitado, con recursión" fallback start --offline feature
git config --unset submodule.recurse

# Un archivo o una carpeta del padre en lugar del submódulo: al shell.
subrepo
git switch --quiet feature
git rm --quiet -r --cached deps/child
mv deps/child "$W/held-child"
printf 'file\n' >deps/child
git add deps/child
git commit --quiet -m 'file replaces child'
rm deps/child
mv "$W/held-child" deps/child
git switch --quiet main
run "un archivo reemplaza el submódulo" fallback start --offline feature

# Un repositorio dentro de una carpeta ignorada que el destino no toca.
repo "$R" 1
printf 'vendor/\n' >>.git/info/exclude
git init --quiet vendor/lib
printf 'v\n' >vendor/lib/file
run "repo anidado ignorado" go start --offline feature
run "repo anidado ignorado, step" go start --offline --step feature

# ── Entra a Go y vuelve al shell antes de escribir ───────────────────────────

delta_repo 1
git config --unset reviewworkflowlocal.feature.reviewed
run "delta sin revisión previa" go start --offline --delta feature
run "prepare delta sin revisión previa" go start --prepare --offline --delta -- feature
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature)"
run "delta sin commits nuevos" go start --offline --delta feature
git config reviewworkflowlocal.feature.reviewed "$(git commit-tree -m otro "$(git rev-parse 'main^{tree}')")"
run "delta tras un force-push" go start --offline --delta feature
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature~1)"
run "delta con base explícita" go start --offline --delta --base main feature
run "from desconocido" go start --offline --from no-such feature
run "from que no es ancestro" go start --offline --from "$(git commit-tree -m x "$(git rev-parse 'main^{tree}')")" feature
run "from en la punta" go start --offline --from feature feature
run "from con --delta" go start --offline --delta --from main feature
run "from con base explícita" go start --offline --from main --base main feature
run "from con red, sin remoto" fallback start --from main feature

repo "$R" 1
printf 'x\n' >dirty.txt
run "árbol sucio" fallback start --offline feature
run "prepare con árbol sucio" go start --prepare --offline feature

repo "$R" 1
run "rama inexistente" go start --offline no-such
run "rama inválida" go start --offline 'feat..ure'
run "nombre review/" go start --offline review/foo

repo "$R" 1
GIT_REVIEW_GO_INNER=1 git review start --offline feature >/dev/null
run "review ya activa, árbol sucio" fallback start --offline feature
git switch --quiet --force main; git clean -fdq
run "review ya activa" go start --offline feature
run "review ya activa, --from desconocido" fallback start --offline --from no-such feature
run "review ya activa, --from" fallback start --offline --from main feature
run "review ya activa, sin cambiar de rama, --prepare" go start --prepare --offline feature
git config --unset reviewworkflow.base
run "review ya activa y sin base" fallback start --offline feature

repo "$R" 1
GIT_REVIEW_GO_INNER=1 git review start --offline feature >/dev/null
GIT_REVIEW_GO_INNER=1 git review save >/dev/null
run "review guardada" go start --offline feature
run "review guardada, --prepare" go start --prepare --offline feature

# ── Los rechazos de la base ──────────────────────────────────────────────────
repo "$R" 1
git config --unset reviewworkflow.base
run "sin base" go start --offline feature
run "sin base, --prepare" go start --prepare --offline feature
run "sin base, --step" go start --offline --step feature
run "sin base, rama inexistente" go start --offline no-such
repo "$R" 1
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse main)"
git config --unset reviewworkflow.base
run "delta sin base" go start --offline --delta feature
run "from sin base" go start --offline --from main feature
repo "$R" 1
git switch --quiet feature
printf 'f\n' >>src/f1.txt
git add src/f1.txt
git commit --quiet -m 'f1'
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature)"
git switch --quiet main
printf 'm\n' >>docs/f1.txt
git add docs/f1.txt
git commit --quiet -m 'm1'
git switch --quiet feature
git merge --quiet --no-edit main
git switch --quiet main
run "delta que pliega la base" go start --offline --delta feature
# Sin remoto: el fetch falla antes del rechazo «sin base». Sigue en el shell.
run "sin base, con red" fallback start feature
run "base inexistente" go start --offline --base nada feature
git config reviewworkflow.base main
run "nada para revisar" go start --offline main
run "nada para revisar, --prepare" go start --prepare --offline main
run "sin historia común" go start --offline --base "$(git commit-tree -m x "$(git rev-parse 'main^{tree}')")" feature
printf 'x\n' >dirty.txt
run "sin base y árbol sucio" fallback start --offline main

repo "$R" 1
gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$gd/review-walkthrough"
printf '# Walkthrough\n\n## 1. src/f1.txt\nMio.\n' >"$gd/review-walkthrough/feature.md"
run "prepare con borrador del revisor" go start --prepare --offline feature
draft ''
run "prepare con borrador vacío" go start --prepare --offline feature
draft ' \t\n'
run "prepare con borrador en blanco" go start --prepare --offline feature
draft '# Mi orden\n\n## 1. no/esta.txt\nAlgo.\n'
run "prepare con borrador que no aplica" go start --prepare --offline feature
printf 'tip %s\n\n## 1. src/f1.txt\nMio.\n' "$(git rev-parse feature)" >"$gd/review-walkthrough/feature.md"
run "prepare con borrador al día" go start --prepare --offline feature
printf 'tip %s\n\n## 1. src/f1.txt\nMio.\n' "$(git rev-parse main)" >"$gd/review-walkthrough/feature.md"
run "prepare con borrador de otra punta" go start --prepare --offline feature
rm -f "$gd/review-walkthrough/feature.md"
mkdir -p "$gd/review-walkthrough/feature.md"
run "prepare con directorio en el borrador" go start --prepare --offline feature
rmdir "$gd/review-walkthrough/feature.md"
printf 'a\0b\n' >"$gd/review-walkthrough/feature.md"
run "prepare con borrador NUL" "fallback: start: borrador con NUL" start --prepare --offline feature
repo "$R" 1
runfn "prepare con borrador y apertura" go prepare_draft_open
runfn "borrador preparado por el shell" go prepare_draft_from_shell
runfn "borrador preparado por Go" go prepare_draft_from_go

repo "$R" 1
gd=$(git rev-parse --absolute-git-dir)
sh_review() { GIT_REVIEW_GO_INNER=1 git review "$@" >/dev/null 2>&1 || { echo "preparación falló: $*" >&2; exit 2; }; }
sh_review start --offline feature
sh_review comments add --document local --text 'Una observación.'
sh_review abort
mkdir -p "$gd/review-comments/locks/x.lock"
run "lock de comentarios tomado" fallback start --offline feature
rmdir "$gd/review-comments/locks/x.lock"
ctx=$(ls "$gd/review-comments/contexts")
sed -i "s#^owner_gitdir\t.*#owner_gitdir\t/otro/gitdir#" "$gd/review-comments/contexts/$ctx/manifest"
run "contexto de otro gitdir" fallback start --offline feature

# HEAD separado en un commit que no es la punta de main. save, abort y
# continue de esa review están en sus paridades; acá se abre.
detach_at() { # deja HEAD separado en el padre de un commit suelto de main
	git commit --quiet --allow-empty -m suelto
	git switch --quiet --detach HEAD~1
}
repo "$R" 1
detach_at
run "HEAD separado, walk" go start --offline feature
repo "$R" 1
detach_at
run "HEAD separado, whole" go start --offline --no-walk feature
repo "$R" 1
detach_at
run "HEAD separado, step" go start --offline --step feature
repo "$R" 1
detach_at
run "HEAD separado, prepare" go start --prepare --offline feature

# El undo de un hook que no ensucia vuelve a ese commit, con --detach.
repo "$R" 1
detach_at
hook=$(git rev-parse --git-path hooks/post-checkout)
mkdir -p "$(dirname "$hook")"
cat >"$hook" <<'EOF'
#!/bin/sh
printf 'checkout hook refused\n' >&2
if [ "${REVIEW_HOOK_EDIT:-0}" = 1 ]; then printf 'hook work\n' >>src/f1.txt; fi
exit 1
EOF
chmod +x "$hook"
run "HEAD separado, hook limpio" go-error start --offline feature
REVIEW_HOOK_EDIT=1 run "HEAD separado, hook que escribe" go-error start --offline feature
unset REVIEW_HOOK_EDIT

# Checkouts anidados: el camino no cambia por abrir desde un commit.
subrepo
detach_at
run "submódulo, HEAD separado" go start --offline feature
subrepo
detach_at
run "submódulo, HEAD separado, step" go start --offline --step feature

# ── --prepared: el token pincha el rango y no hay fetch ─────────────────────

repo "$R" 0
run "prepared token inválido" go start --prepared=abc --offline --base main -- feature
run "prepared ausente" go start --prepared=0123456789abcdef0123456789abcdef01234567 --offline --base main -- feature
run "prepared y --prepare" go start --prepare --prepared=abc --offline -- feature
printf 'z\n' >>src/f1.txt
run "prepared inválido con árbol sucio" go start --prepared=abc --offline --base main -- feature
repo "$R" 0
runfn "prepared vigente" go prepared_open
runfn "prepared desde el shell" go prepared_from_shell
runfn "prepared desde Go" go prepared_from_go
runfn "prepared ajena" go prepared_foreign
runfn "prepared de otro modo" go prepared_mode
runfn "prepared ya liberada" go prepared_released
runfn "prepared vencida" go prepared_stale
runfn "prepared ya usada" go prepared_twice

# ── Ni entra: el log queda vacío ─────────────────────────────────────────────

repo "$R" 1
run "sin --offline" fallback start feature
# Entra y vuelve: no hay remoto, así que el fetch ni arranca.
run "--local sin --offline" fallback start --local feature
run "prepare sin --offline" fallback start --prepare feature
# La apertura offline con base explícita fija el commit de sesión, como la
# de red y la de un corte.
run "base explícita al abrir" go start --offline --base main feature
run "base explícita al abrir, step" go start --offline --step --base main feature
run "base explícita al abrir, --no-walk" go start --offline --no-walk --base=main feature
run "base posicional al abrir" go start --offline feature main
run "base feature~1 al abrir" go start --offline --base feature~1 feature
run "prepare con --step" fallback start --prepare --offline --step feature
run "llaves" fallback start --offline '@{1}'
run "comodín" fallback start --offline '*'
run "comillas" fallback start --offline 'a "b"'
run "ayuda" go start -h
run "--expect-state" shell --expect-state 0123456789012345678901234567890123456789 start --offline feature
fi

# ── Checkout aislado y workspace ─────────────────────────────────────────────
# --isolated abre un worktree bajo $XDG_STATE_HOME. --workspace abre un repo
# aparte. Los dos saltan el árbol limpio. Una review ya abierta se rechaza
# antes de crear el directorio.

repo "$R" 1
run "isolated, walk" go start --isolated --offline feature
run "isolated, whole" go start --isolated --offline --no-walk feature
run "isolated, step" go start --isolated --offline --step feature
run "isolated, base explícita" go start --isolated --offline --base main feature
runfn "prepared isolated" go prepared_iso
runfn "prepared isolated desde el shell" go prepared_iso_from_shell
runfn "prepared isolated desde Go" go prepared_iso_from_go

repo "$R" 0
run "isolated, sin walkthrough" go start --isolated --offline feature
run "isolated, step sin walkthrough" go start --isolated --offline --step feature

repo "$R" 1
printf 'dirty\n' >src/f1.txt
run "isolated con árbol sucio" go start --isolated --offline feature
git checkout --quiet -- src/f1.txt

repo "$R" 1
git config reviewworkflow.checkout isolated
run "config checkout=isolated" go start --offline feature
run "config isolated, --in-place" go start --in-place --offline feature
git config reviewworkflow.checkout weird
run "config checkout inválida" go start --offline feature
git config --unset reviewworkflow.checkout

repo "$R" 1
GIT_REVIEW_GO_INNER=1 git review start --offline feature >/dev/null
run "isolated, review ya activa" go start --isolated --offline feature
git switch --quiet --force main
git clean -fdq

repo "$R" 1
GIT_REVIEW_GO_INNER=1 git review start --offline feature >/dev/null
GIT_REVIEW_GO_INNER=1 git review save >/dev/null
run "isolated, review guardada" go start --isolated --offline feature

# --workspace se retiró: es una opción desconocida, no abre un directorio.
retired_opt() {
	local name=$1; shift
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err"
	local gorc=$?
	if [ "$gorc" = 1 ] && grep -q 'unknown option --workspace' "$W/go.err" && grep -q '^go' "$W/go.log"; then
		printf 'ok    %-44s %s\n' "$name" "$(cat "$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc=%s log=%s\n' "$name" "$gorc" "$(cat "$W/go.log")"
		cat "$W/go.err"
	fi
}
repo "$R" 1
retired_opt "workspace, whole" start --workspace "$W/ws-out" --offline feature
retired_opt "workspace, step" start --workspace "$W/ws-out" --offline --step feature
retired_opt "workspace, ruta con espacios" start --workspace "$W/ws out" --offline feature
mkdir -p "$R/taken"
printf 'x\n' >"$R/taken/f"
retired_opt "workspace, destino que ya existe" start --workspace "$R/taken" --offline feature
retired_opt "workspace, destino dentro del repo" start --workspace "$R/inside" --offline feature
retired_opt "workspace, padre inexistente" start --workspace "$W/no-such-parent/child" --offline feature
retired_opt "workspace, --prepare" start --workspace "$W/ws-out" --prepare --offline feature
retired_opt "workspace dos veces" start --workspace "$W/ws-out" --workspace "$W/ws-out" --offline feature

repo "$R" 1
hook=$(git rev-parse --git-path hooks/post-checkout)
mkdir -p "$(dirname "$hook")"
cat >"$hook" <<'EOF'
#!/bin/sh
printf 'checkout hook refused\n' >&2
exit 1
EOF
chmod +x "$hook"
run "isolated, hook de checkout" go-error start --isolated --offline feature

printf 'fallas: %s\n' "$fails"
exit "$fails"
