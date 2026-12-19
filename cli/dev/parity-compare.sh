#!/usr/bin/env bash
# Compara `git review compare` del shell y de Go: salida, código y el estado
# del repo. El id de la sesión de comentarios no es reproducible: se normaliza.
# El token de --prepare y la fecha del commit que pincha tampoco: la ref
# pending se compara sin author ni committer, y el token sale como TOKEN.
# Uso: parity-compare.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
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

state() {
	(
		cd "$R" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		sid=$(git config --get-regexp 'reviewcommentssession$' 2>/dev/null | awk 'NR==1 { print $2 }' || true)
		cid=$(git config --get-regexp 'reviewcommentscontext$' 2>/dev/null | awk 'NR==1 { print $2 }' || true)
		filt() {
			local expr=()
			[ -n "$sid" ] && expr+=(-e "s/$sid/SESSION/g")
			[ -n "$cid" ] && expr+=(-e "s/$cid/CONTEXT/g")
			expr+=(-e $'s/^created\t.*/created\tTIME/')
			expr+=(-e 's|git-review/reviews/review\.[^/ ]*|STATE|g')
			sed "${expr[@]}" "$1"
		}
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## refs"
		# El pending de --prepare lleva un token y un commit con fecha «ahora».
		git for-each-ref --format='%(refname) %(objectname)' | while read -r ref oid; do
			case "$ref" in
			refs/worktree/review-compare/pending/*)
				canon=$(git cat-file -p "$oid" | grep -v -e '^author ' -e '^committer ' | git hash-object --stdin)
				printf '%s %s\n' "refs/worktree/review-compare/pending/TOKEN" "$canon"
				;;
			refs/worktree/review-compare/session-key/*)
				# Apunta al mismo pack que el pending. La fecha no es reproducible.
				canon=$(git cat-file -p "$oid" | grep -v -e '^author ' -e '^committer ' | git hash-object --stdin)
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
		find "$gd" -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' -o -name 'compare.*' \) -printf '%f\n' | LC_ALL=C sort
		echo "## fetch_head"
		fh=$(git rev-parse --git-path FETCH_HEAD)
		if [ -f "$fh" ]; then git hash-object -- "$fh"; else echo absent; fi
		echo "## managed"
		# El checkout de --isolated vive fuera del repo. review.XXXXXX y el
		# token del pending no son reproducibles: el commit se compara sin
		# author ni committer, y el directorio se normaliza después.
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
						refs/worktree/review-compare/*)
							canon=$(git cat-file -p "$oid" | grep -v -e '^author ' -e '^committer ' | git hash-object --stdin)
							case "$ref" in
							refs/worktree/review-compare/pending/*) ref=refs/worktree/review-compare/pending/TOKEN ;;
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
					cd "$gd" && find . -type f ! -path './logs/*' ! -name index -print | LC_ALL=C sort |
						while IFS= read -r f; do
							show=$f
							case "$f" in
							./refs/worktree/review-compare/pending/*)
								show=./refs/worktree/review-compare/pending/TOKEN
								oid=$(tr -d '[:space:]' <"$f")
								h=$(git cat-file -p "$oid" | grep -v -e '^author ' -e '^committer ' | git hash-object --stdin)
								printf '%s %s\n' "$h" "$show"
								continue
								;;
							./refs/worktree/review-compare/session-key/*)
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
		echo "## ws"
		for dest in "$W/ws" "$W/ws out"; do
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

norm_out() {
	sed -E \
		-e 's|git-review/reviews/review\.[^/[:space:]]+|STATE|g' \
		-e 's#review\.[A-Za-z0-9]{6}#review.DIR#g' \
		-e 's/^(comparison-prepared)[	][0-9a-f]{40,64}$/\1	TOKEN/' \
		-e '/--workspace <dir>/d' \
		"$1"
}

# El log de un caso que queda en Go es `go` o `go: …`. Un respaldo tiene que
# coincidir con la línea entera (motivo incluido).
path_ok() {
	local want=$1 line
	[ -s "$W/go.log" ] || return 1
	if [ "$want" = go-error ]; then
		while IFS= read -r line; do
			case "$line" in
			go-error:*) ;;
			*) return 1 ;;
			esac
		done <"$W/go.log"
		return 0
	fi
	if [ "$want" = go ]; then
		while IFS= read -r line; do
			case "$line" in
			go|go:*) ;;
			*) return 1 ;;
			esac
		done <"$W/go.log"
		return 0
	fi
	[ "$(head -1 "$W/go.log")" = "$want" ]
}

# run <nombre> <esperado: go | fallback: compare: motivo> <args...>
run() {
	local name=$1 want=$2; shift 2
	local here_dir=$PWD
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	rm -rf "$XDG_STATE_HOME/git-review" "$W/ws" "$W/ws out"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	rm -rf "$XDG_STATE_HOME/git-review" "$W/ws" "$W/ws out"
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	norm_out "$W/sh.out" >"$W/sh.norm"; norm_out "$W/go.out" >"$W/go.norm"
	norm_out "$W/sh.err" | sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#' >"$W/sh.errn"
	norm_out "$W/go.err" | sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#' >"$W/go.errn"
	norm_out "$W/sh.state" >"$W/sh.staten"; norm_out "$W/go.state" >"$W/go.staten"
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

# runfn <nombre> <esperado> <función>: la función llama a git review.
runfn() {
	local name=$1 want=$2 fn=$3
	local here_dir=$PWD
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	rm -rf "$XDG_STATE_HOME/git-review" "$W/ws" "$W/ws out"
	GIT_REVIEW_GO_INNER=1 "$fn" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	rm -rf "$XDG_STATE_HOME/git-review" "$W/ws" "$W/ws out"
	: >"$W/go.log"
	"$fn" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	norm_out "$W/sh.out" >"$W/sh.norm"; norm_out "$W/go.out" >"$W/go.norm"
	norm_out "$W/sh.err" | sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#' >"$W/sh.errn"
	norm_out "$W/go.err" | sed -E 's#^(.*)git-review-verbs[/\\]workspace:#SCRIPT:#' >"$W/go.errn"
	norm_out "$W/sh.state" >"$W/sh.staten"; norm_out "$W/go.state" >"$W/go.staten"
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

open_abort() {
	git review compare main feature
	git review abort
}
ws_open() {
	rm -rf "$W/ws"
	git review compare --workspace "$W/ws" main feature
}
ws_dirty() {
	rm -rf "$W/ws"
	git review compare --workspace "$W/ws" main feature
}
iso_open() {
	rm -rf "$W/state/git-review"
	git review compare --isolated main feature
}
iso_abort() {
	rm -rf "$W/state/git-review"
	git review compare --isolated main feature >"$W/cmp.out"
	cat "$W/cmp.out"
	path=$(awk -F '\t' '$1 == "review-checkout" { print $2 }' "$W/cmp.out")
	git -C "$path" review abort
}
prepared_open() {
	local out token
	out=$(git review compare --prepare --porcelain -- main feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | awk -F '\t' '$1=="comparison-prepared"{print $2}')
	git review compare --prepared="$token" --no-walk -- main feature
}
prepared_twice() {
	local out token
	out=$(git review compare --prepare --porcelain -- main feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | awk -F '\t' '$1=="comparison-prepared"{print $2}')
	git review compare --prepared="$token" --no-walk -- main feature
	git review compare --prepared="$token" --no-walk -- main feature
}
prepared_foreign() {
	local out token
	out=$(git review compare --prepare --porcelain -- main feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | awk -F '\t' '$1=="comparison-prepared"{print $2}')
	git review compare --prepared="$token" --no-walk -- feature main
}
prepared_released() {
	local out token
	out=$(git review compare --prepare --porcelain -- main feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | awk -F '\t' '$1=="comparison-prepared"{print $2}')
	git review compare --release -- "$token"
	git review compare --prepared="$token" --no-walk -- main feature
}
prepared_stale() {
	local out token oid tree subj parents new
	out=$(git review compare --prepare --porcelain -- main feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | awk -F '\t' '$1=="comparison-prepared"{print $2}')
	oid=$(git rev-parse "refs/worktree/review-compare/pending/$token")
	tree=$(git rev-parse "$oid^{tree}")
	subj=$(git log -1 --format=%s "$oid")
	p1=$(git rev-parse "$oid^1")
	p2=$(git rev-parse "$oid^2")
	msg=$(printf '%s\n\nreview-ancestry %s\n' "$subj" 0000000000000000000000000000000000000000)
	new=$(GIT_AUTHOR_DATE= GIT_COMMITTER_DATE= git -c user.name='Git Review' -c user.email='git-review@localhost' -c commit.gpgSign=false \
		commit-tree "$tree" -p "$p1" -p "$p2" -m "$msg")
	git update-ref "refs/worktree/review-compare/pending/$token" "$new"
	git review compare --prepared="$token" --no-walk -- main feature
}
prepared_dirty() {
	local out token
	out=$(git review compare --prepare --porcelain -- main feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | awk -F '\t' '$1=="comparison-prepared"{print $2}')
	printf 'z\n' >>src/f1.txt
	git review compare --prepared="$token" --no-walk -- main feature
}
prepared_iso() {
	local out token
	out=$(git review compare --prepare --porcelain -- main feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | awk -F '\t' '$1=="comparison-prepared"{print $2}')
	git review compare --isolated --prepared="$token" --no-walk -- main feature
}
prep_release() {
	local out token
	out=$(git review compare --prepare --porcelain -- main feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | awk -F '\t' '$1=="comparison-prepared"{print $2}')
	git review compare --release -- "$token"
}
release_twice() {
	local out token
	out=$(git review compare --prepare --porcelain -- main feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | awk -F '\t' '$1=="comparison-prepared"{print $2}')
	git review compare --release -- "$token"
	git review compare --release -- "$token"
}

# ── Rechazos de uso, en Go ───────────────────────────────────────────────────

repo "$R" 0
run "ayuda" go compare -h
run "faltan revisiones" go compare
run "opción desconocida" go compare --no-such main feature
run "keys con step" go compare --keys --step main feature
run "revisión desconocida" go compare main nope-no-such
run "el mismo commit" go compare main main
cd "$W" && run "fuera de un repo" go compare main feature
cd "$R" || exit 1

# ── Apertura en el checkout actual ───────────────────────────────────────────

cd "$W" || exit 1
repo "$R" 0
run "whole" go compare main feature
run "step sin walkthrough" go compare --step main feature
run "step, rango vacío" go compare --step feature main
run "--in-place" go compare --in-place main feature
run "refs/heads" go compare main refs/heads/feature
git tag v2 feature
run "tag" go compare main v2
git update-ref refs/remotes/origin/feature feature
run "remoto de seguimiento" go compare main origin/feature
git switch --quiet feature
run "HEAD y HEAD~1" go compare 'HEAD~1' HEAD
git switch --quiet main
run "keys sin walkthrough" go compare --keys main feature

repo "$R" 1
run "walk" go compare main feature
run "--no-walk" go compare --no-walk main feature
run "step con walkthrough" go compare --step main feature
run "--keys" go compare --keys main feature
mkdir -p src/deep
cd src/deep && run "walk desde un subdirectorio" go compare main feature
cd "$R" || exit 1

gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$gd/review-walkthrough"
printf '## 1. src/f1.txt\nDel revisor.\n> key\n' >"$gd/review-walkthrough/feature.md"
run "borrador del revisor" go compare main feature
rm -f "$gd/review-walkthrough/feature.md"

git switch --quiet -c nokey feature
git show feature:.review/walkthrough.md | grep -v '> key' >.review/walkthrough.md
git add .review/walkthrough.md
git commit --quiet -m nokey
git switch --quiet main
run "keys sin marca" go compare --keys main nokey

git switch --quiet -c side main
printf 'z\n' >other.txt
mkdir -p .review
printf '## 1. src/missing.txt\nNo aplica.\n' >.review/walkthrough.md
git add -A
git commit --quiet -m side
git switch --quiet main
run "walkthrough que no aplica" go compare main side

git switch --quiet --orphan other
git read-tree --empty
git clean -fdq
printf 'x\n' >only.txt
git add only.txt
git commit --quiet -m other
git switch --quiet main
run "sin historia común" go compare main other

repo "$R" 0
printf 'z\n' >>src/f1.txt
run "árbol sucio" go compare main feature

repo "$R" 0
git switch --detach --quiet main
run "HEAD separado" go compare main feature

repo "$R" 0
git review start --offline feature >/dev/null
run "review ya abierta" go compare main feature

repo "$R" 0
git review compare main feature >/dev/null
run "compare ya abierta" go compare main feature

repo "$R" 0
runfn "compare y abort" go open_abort

repo "$R" 0
git branch review-saved/feature feature
run "review guardada" go compare main feature

# ── Vuelve al shell antes de escribir ────────────────────────────────────────

repo "$R" 0
run "--draft" go compare --draft -- no-such-draft
run "prepared token inválido" go compare --prepared=abc -- main feature
run "selector fetch" "fallback: compare: selector fetch" compare main fetch:origin:feature

# ── Consultas: listar, preparar en local y soltar ───────────────────────────
# --sources no abre nada. --prepare escribe el pending; fetch: trae la rama
# a una ref privada. --release borra esa ref o deja el error de git.

repo "$R" 0
run "sources" go compare --sources --porcelain
run "sources sin porcelain" go compare --sources
run "sources con revisión" go compare --sources --porcelain -- main
run "sources y step" go compare --sources --step --porcelain
cd src
run "sources desde subdir" go compare --sources --porcelain
cd "$R" || exit 1
run "prepare local" go compare --prepare --porcelain -- main feature
run "prepare sin porcelain" go compare --prepare -- main feature
run "prepare una revisión" go compare --prepare --porcelain -- main
run "prepare mismo commit" go compare --prepare --porcelain -- main main
run "prepare desconocida" go compare --prepare --porcelain -- main nope-no-such
run "prepare fetch sin remoto" go compare --prepare --porcelain -- main fetch:origin:feature
run "release inválido" go compare --release -- no-es-token
run "release ausente" go compare --release -- 0123456789abcdef0123456789abcdef01234567
run "release sin token" go compare --release
run "release con porcelain" go compare --release --porcelain -- 0123456789abcdef0123456789abcdef01234567
cd "$W" && run "sources fuera de un repo" go compare --sources --porcelain
cd "$R" || exit 1
runfn "prepare y release" go prep_release
runfn "release repetido" go release_twice

git remote add o "$W/nowhere-o"
git remote add origin "$W/nowhere-origin"
git update-ref refs/remotes/o/feature feature
git update-ref refs/remotes/origin/feature feature
git update-ref refs/remotes/extra/feature feature
git branch review-fixes/feature feature
run "sources con remotos" go compare --sources --porcelain

repo "$R" 1
run "prepare con walkthrough" go compare --prepare --porcelain -- main feature
mkdir -p src/deep
cd src/deep
run "prepare desde subdir" go compare --prepare --porcelain -- main feature
cd "$R" || exit 1

repo "$R" 0
git review compare main feature >/dev/null
run "sources dentro de compare" go compare --sources --porcelain
run "sources dentro, sin porcelain" go compare --sources
run "prepare dentro de compare" go compare --prepare --porcelain -- main feature
runfn "release dentro de compare" go prep_release
git review abort >/dev/null

repo "$R" 0
run "prepared ausente" go compare --prepared=0123456789abcdef0123456789abcdef01234567 -- main feature
run "prepared sin revisiones" go compare --prepared=abc
printf 'z\n' >>src/f1.txt
run "prepared inválido con árbol sucio" go compare --prepared=abc -- main feature
repo "$R" 0
runfn "prepared vigente" go prepared_open
runfn "prepared ajena" go prepared_foreign
runfn "prepared ya liberada" go prepared_released
runfn "prepared vencida" go prepared_stale
runfn "prepared con árbol sucio" go prepared_dirty
runfn "prepared ya usada" go prepared_twice
runfn "prepared isolated" go prepared_iso
runfn "--isolated" go iso_open

# ── Checkout aislado y workspace ─────────────────────────────────────────────
# --isolated abre un worktree bajo $XDG_STATE_HOME. --workspace abre un repo
# aparte, de sólo lectura. Los dos saltan el árbol limpio. El rango vacío de
# --step muere antes de crear el directorio; una compare ya abierta, después.

repo "$R" 1
run "isolated, walk" go compare --isolated main feature
run "isolated, step" go compare --isolated --step main feature

repo "$R" 0
run "isolated, sin walkthrough" go compare --isolated main feature
run "isolated, step sin walkthrough" go compare --isolated --step main feature
run "isolated, step rango vacío" go compare --isolated --step feature main

repo "$R" 1
printf 'z\n' >>src/f1.txt
run "isolated con árbol sucio" go compare --isolated main feature

repo "$R" 0
printf 'z\n' >>src/f1.txt
: >"$W/go.log"
git review compare --workspace "$W/ws" main feature >"$W/go.out" 2>"$W/go.err"; gorc=$?
if [ "$gorc" = 1 ] && grep -q 'unknown option --workspace' "$W/go.err" && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "workspace desde árbol sucio" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s\n' "workspace desde árbol sucio" "$gorc"
	cat "$W/go.err"
fi

repo "$R" 1
git config reviewworkflow.checkout isolated
run "config checkout=isolated" go compare main feature
run "config isolated, --in-place" go compare --in-place main feature
git config reviewworkflow.checkout weird
run "config checkout inválida" go compare main feature
git config --unset reviewworkflow.checkout

repo "$R" 0
git review compare main feature >/dev/null
run "isolated, compare ya abierta" go compare --isolated main feature

repo "$R" 0
git branch review-saved/feature feature
run "isolated, review guardada" go compare --isolated main feature

repo "$R" 1
for label in "workspace, step" "workspace, ruta con espacios" "workspace, destino que ya existe" "workspace, destino dentro del repo" "workspace, padre inexistente"; do
	: >"$W/go.log"
	git review compare --workspace "$W/ws" main feature >"$W/go.out" 2>"$W/go.err"; gorc=$?
	if [ "$gorc" = 1 ] && grep -q 'unknown option --workspace' "$W/go.err" && grep -q '^go' "$W/go.log"; then
		printf 'ok    %-44s %s\n' "$label" "$(cat "$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc=%s\n' "$label" "$gorc"
		cat "$W/go.err"
	fi
done

repo "$R" 0
runfn "isolated y abort" go iso_abort

repo "$R" 1
hook=$(git rev-parse --git-path hooks/post-checkout)
mkdir -p "$(dirname "$hook")"
cat >"$hook" <<'EOF'
#!/bin/sh
printf 'checkout hook refused\n' >&2
exit 1
EOF
chmod +x "$hook"
run "isolated, hook de checkout" go-error compare --isolated main feature

# --prepare fetch: y compare --draft. El bare vive fuera de $R: cada función
# lo rearma, porque el respaldo sólo restaura el repo de trabajo.
draft_file() { # draft_file <desde> <hacia>: escribe el borrador y deja el id en stdout
	local from=$1 to=$2 base tip id gd
	base=$(git rev-parse "$from")
	tip=$(git rev-parse "$to")
	id=$(printf '%s\n%s\n' "$from" "$to" | git hash-object --stdin)
	gd=$(git rev-parse --absolute-git-dir)
	mkdir -p "$gd/review-walkthrough/compare"
	cat >"$gd/review-walkthrough/compare/$id.md" <<EOF
<!-- git-review-range:
     compare-base $base
     compare-target $tip
     compare-from $from
     compare-to $to
-->
EOF
	printf 'compare/%s\n' "$id"
}
bare_at() { # bare_at: origin apunta a un bare con main y feature, ya fetcheados
	rm -rf "$W/bare"
	git init -q --bare "$W/bare" || exit 1
	git -C "$W/bare" symbolic-ref HEAD refs/heads/main || exit 1
	git remote remove origin >/dev/null 2>&1 || true
	git remote add origin "$W/bare" || exit 1
	git push -q origin main feature || exit 1
	git fetch -q origin || exit 1
}
prep_fetch_same() {
	bare_at
	git review compare --prepare --porcelain -- main fetch:origin:feature
}
prep_fetch_moved() {
	bare_at
	rm -rf "$W/author"
	git clone -q "$W/bare" "$W/author" || exit 1
	git -C "$W/author" switch -q feature || exit 1
	printf 'server\n' >>"$W/author/src/f1.txt"
	git -C "$W/author" commit -qam 'from server' || exit 1
	git -C "$W/author" push -q origin HEAD:feature || exit 1
	git review compare --prepare --porcelain -- main fetch:origin:feature
}
prep_fetch_fail() {
	git remote remove broken >/dev/null 2>&1 || true
	git remote add broken "$W/missing-remote.git"
	git review compare --prepare --porcelain -- main fetch:broken:feature
}
prep_fetch_plain() {
	bare_at
	git review compare --prepare -- main fetch:origin:feature
}
prep_fetch_inside() {
	bare_at
	git review compare --no-walk main feature >/dev/null
	git review compare --prepare --porcelain -- main fetch:origin:feature
}
prep_fetch_both() {
	bare_at
	git review compare --prepare --porcelain -- fetch:origin:main fetch:origin:feature
}
prep_fetch_same_branch() {
	bare_at
	git review compare --prepare --porcelain -- fetch:origin:feature fetch:origin:feature
}
draft_open() {
	id=$(draft_file main feature)
	git review compare --draft -- "$id"
}
draft_nowalk() {
	id=$(draft_file main feature)
	git review compare --draft --no-walk -- "$id"
}
draft_porcelain() {
	id=$(draft_file main feature)
	git review compare --draft --porcelain --no-walk -- "$id"
}
draft_missing() {
	git review compare --draft -- compare/0123456789abcdef0123456789abcdef01234567
}
draft_inside() {
	id=$(draft_file main feature)
	git review compare --no-walk main feature >/dev/null
	git review compare --draft -- "$id"
}
draft_bad() {
	git review compare --draft -- ../outside
}

repo "$R" 0
runfn "prepare fetch, remoto sin cambios" go prep_fetch_same
runfn "prepare fetch, remoto con cambios" go prep_fetch_moved
runfn "prepare fetch que falla" go prep_fetch_fail
runfn "prepare fetch sin porcelain" go prep_fetch_plain
runfn "prepare fetch dentro de una comparación" go prep_fetch_inside
runfn "prepare fetch de los dos extremos" go prep_fetch_both
runfn "prepare fetch de la misma rama" go prep_fetch_same_branch
runfn "compare --draft" go draft_open
runfn "compare --draft sin walk" go draft_nowalk
runfn "compare --draft con porcelain" go draft_porcelain
runfn "compare --draft ausente" go draft_missing
runfn "compare --draft dentro de una comparación" go draft_inside
run "compare --draft inválido" go compare --draft -- ../outside

echo "fallas: $fails"
exit "$fails"
