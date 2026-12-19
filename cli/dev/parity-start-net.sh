#!/usr/bin/env bash
# Compara `git review start` con red (remoto local) del shell y de Go.
# Uso: parity-start-net.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# El remoto es un bare en el directorio de trabajo, fuera del repo. start no
# debe mover sus refs: la copia de seguridad es sólo el clon. El id de sesión,
# el token de --prepare y el commit del rango se normalizan como en
# parity-start.sh.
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
GITC=() # opciones de git antes de review (-c)
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
R=$W/r
ORIGIN=$W/origin.git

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
		find . \( -path ./.git -o -path ./wt \) -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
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
		echo "## tracking"
		git for-each-ref --format='%(refname) %(objectname)' refs/remotes
		if [ -f "$gd/FETCH_HEAD" ]; then echo FETCH_HEAD; else echo 'sin FETCH_HEAD'; fi
		echo "## submódulos"
		if [ -d "$gd/modules" ]; then
			find "$gd/modules" -name HEAD -path '*/modules/*' | LC_ALL=C sort | while IFS= read -r h; do
				m=${h%/HEAD}
				[ -f "$m/config" ] || continue
				printf '# %s\n' "${m#"$gd"/}"
				git --git-dir="$m" rev-parse HEAD
				git --git-dir="$m" for-each-ref --format='%(refname) %(objectname)'
				git --git-dir="$m" cat-file --batch-check='%(objectname) %(objecttype)' --batch-all-objects | LC_ALL=C sort | git hash-object --stdin
				if [ -f "$m/FETCH_HEAD" ]; then echo FETCH_HEAD; fi
				git --git-dir="$m" reflog show --format='%H %gs' --all 2>/dev/null | git hash-object --stdin
			done
		fi
		# El worktree enlazado sólo entra en la foto cuando el caso lo creó.
		# Sin él, la salida es la de antes.
		if [ -e "$R/wt/.git" ]; then
			echo "## worktree enlazado"
			(
				cd "$R/wt" || exit 1
				wgd=$(git rev-parse --absolute-git-dir)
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
				echo "## index"; git ls-files --stage
				echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
				echo "## files"
				find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
					printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
				done
				echo "## gitdir"
				(cd "$wgd" && find review-comments review-walkthrough review-saved-walkthrough 2>/dev/null | LC_ALL=C sort) |
					while IFS= read -r f; do
						show=$f
						[ -n "$sid" ] && show=${show//$sid/SESSION}
						[ -n "$cid" ] && show=${show//$cid/CONTEXT}
						if [ -f "$wgd/$f" ]; then
							printf '%s %s\n' "$(filt "$wgd/$f" | git hash-object --stdin)" "$show"
						else
							printf 'dir %s\n' "$show"
						fi
					done
			)
		fi
	) >"$1" 2>&1
}

norm_out() {
	sed -E -e $'s/^(start-prepared\t)[0-9a-f]+/\\1TOKEN/' \
		-e '/--workspace <dir>/d' -e '/^[[:space:]]*diff and --step$/d' "$1"
}

run() {
	local name=$1 want=$2; shift 2
	local here_dir=$PWD got
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	GIT_REVIEW_GO_INNER=1 git ${GITC[@]+"${GITC[@]}"} review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	: >"$W/go.log"
	git ${GITC[@]+"${GITC[@]}"} review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	norm_out "$W/sh.out" >"$W/sh.norm"
	norm_out "$W/go.out" >"$W/go.norm"
	# La vista temporal del fetch mete su ruta en el stderr cuando falla.
	sed -E 's#/tmp/tmp\.[A-Za-z0-9]+#/tmp/tmp.XXXXXX#g; s#/tmp/review-fetch-[A-Za-z0-9]+#/tmp/review-fetch-XXXXXX#g' "$W/sh.err" >"$W/sh.errn"
	sed -E 's#/tmp/tmp\.[A-Za-z0-9]+#/tmp/tmp.XXXXXX#g; s#/tmp/review-fetch-[A-Za-z0-9]+#/tmp/review-fetch-XXXXXX#g' "$W/go.err" >"$W/go.errn"
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.norm" "$W/go.norm" && cmp -s "$W/sh.errn" "$W/go.errn" &&
		cmp -s "$W/sh.state" "$W/go.state" && path_want "$want"; then
		printf 'ok    %-44s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.norm" "$W/go.norm" | head -30
		diff "$W/sh.errn" "$W/go.errn" | head -15
		diff "$W/sh.state" "$W/go.state" | head -40
	fi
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
	GIT_REVIEW_GO_INNER=1 "$fn" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	: >"$W/go.log"
	"$fn" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	norm_out "$W/sh.out" >"$W/sh.norm"
	norm_out "$W/go.out" >"$W/go.norm"
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.norm" "$W/go.norm" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/sh.state" "$W/go.state" && path_ok "$want"; then
		printf 'ok    %-44s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(head -1 "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.norm" "$W/go.norm" | head -30
		diff "$W/sh.err" "$W/go.err" | head -15
		diff "$W/sh.state" "$W/go.state" | head -40
	fi
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
}

net_token() { awk -F '\t' '$1=="start-prepared"{print $2; exit}'; }
net_prepare() { git review start --prepare -- feature; }
net_prepared_open() {
	local out token
	out=$(net_prepare)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
	git review start --prepared="$token" --no-walk -- feature
}
net_prepared_from_shell() {
	local out token
	out=$(GIT_REVIEW_GO_INNER=1 git review start --prepare -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
	git review start --prepared="$token" --no-walk -- feature
}
net_prepared_from_go() {
	local out token
	out=$(GIT_REVIEW_GO_INNER= git review start --prepare -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
	git review start --prepared="$token" --no-walk -- feature
}
net_prepared_foreign() {
	local out token
	out=$(net_prepare)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
	git review start --prepared="$token" --no-walk -- main
}
net_prepared_released() {
	local out token
	out=$(net_prepare)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
	git update-ref -d "refs/worktree/review-start/pending/$token"
	git review start --prepared="$token" --no-walk -- feature
}
net_prepared_stale() {
	local out token oid tree full first rest ancestry subj parents msg new
	out=$(net_prepare)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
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
	git review start --prepared="$token" --no-walk -- feature
}
net_prepared_twice() {
	local out token
	out=$(net_prepare)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
	git review start --prepared="$token" --no-walk -- feature
	git review start --prepared="$token" --no-walk -- feature
}

# Borrador del revisor. El contenido pasa por printf, como draft() de parity-start.sh.
net_draft() { # net_draft <contenido printf>
	local gd
	gd=$(git rev-parse --absolute-git-dir)
	mkdir -p "$gd/review-walkthrough"
	# shellcheck disable=SC2059
	printf "$1" >"$gd/review-walkthrough/feature.md"
}
# --prepare con borrador y la apertura que lo lee. Sin --no-walk: el orden es
# el del revisor. from_shell y from_go cruzan quién escribe el token.
net_prepare_draft_open() {
	local out token
	net_draft '# Mi orden\n\n## 1. src/f1.txt\nMio.\n> key\n\n## 2. lib/f1.txt\nDespués.\n'
	out=$(git review start --prepare -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
	git review start --prepared="$token" -- feature
}
net_prepare_draft_from_shell() {
	local out token
	net_draft '# Mi orden\n\n## 1. src/f1.txt\nMio.\n> key\n\n## 2. lib/f1.txt\nDespués.\n'
	out=$(GIT_REVIEW_GO_INNER=1 git review start --prepare -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
	git review start --prepared="$token" -- feature
}
net_prepare_draft_from_go() {
	local out token
	net_draft '# Mi orden\n\n## 1. src/f1.txt\nMio.\n> key\n\n## 2. lib/f1.txt\nDespués.\n'
	out=$(GIT_REVIEW_GO_INNER= git review start --prepare -- feature)
	printf '%s\n' "$out"
	token=$(printf '%s\n' "$out" | net_token)
	git review start --prepared="$token" -- feature
}

# Wrapper de remote.uploadpack. La ruta va entre comillas en el config, como
# el test de Bats, para que un espacio sobreviva al shell de git. En Windows
# se guarda con cygpath -am: el shell imprime POSIX y git ejecuta la forma mixta.
upload_pack_path() {
	local dir="$W/pack dir" pack
	mkdir -p "$dir"
	pack=$dir/ok-upload-pack
	cat >"$pack" <<'EOF'
#!/bin/sh
exec git upload-pack "$@"
EOF
	chmod +x "$pack"
	if command -v cygpath >/dev/null 2>&1; then
		cygpath -am "$pack"
	else
		printf '%s\n' "$pack"
	fi
}

# Repo con origin bare y feature ya pusheada. Queda en main, al día con el remoto.
netrepo() { # netrepo <con-walkthrough:0|1>
	rm -rf "$ORIGIN"
	repo "$R" "$1"
	git init --quiet --bare "$ORIGIN"
	git remote add origin "$ORIGIN"
	git push --quiet origin main feature
}

# ── Camino cubierto ──────────────────────────────────────────────────────────

netrepo 1
run "walk" go start feature
run "whole, --no-walk" go start --no-walk feature
run "step" go start --step feature
run "prepare" go start --prepare feature
run "walk, --base" go start --base main feature
run "walk, base posicional" go start feature main
run "prepare --base" go start --prepare --base main -- feature

netrepo 0
run "whole, sin walkthrough" go start feature
run "step, sin walkthrough" go start --step feature
GIT_REVIEW_ADVICE=0 run "whole, consejo apagado" go start feature
unset GIT_REVIEW_ADVICE

netrepo 1
git branch -D feature
run "rama sólo en el remoto" go start feature
run "prepare, rama sólo en el remoto" go start --prepare feature

netrepo 1
old=$(git rev-parse feature)
git switch --quiet feature
printf 'mas\n' >>src/f1.txt
git add src/f1.txt
git commit --quiet -m 'adelante en el remoto'
git push --quiet origin feature
git switch --quiet main
git branch -f feature "$old"
run "local atrasada" go start feature
GIT_REVIEW_ADVICE=0 run "local atrasada, sin consejo" go start feature
unset GIT_REVIEW_ADVICE

netrepo 1
git switch --quiet feature
printf 'local\n' >>src/f1.txt
git add src/f1.txt
git commit --quiet -m 'adelante en local'
git switch --quiet main
run "local adelantada" go start --no-walk feature

netrepo 1
git branch stable main
git push --quiet origin stable
run "walk, --base stable" go start --base stable -- feature
run "step, --base stable" go start --step --base stable feature

netrepo 1
git remote rename origin upstream
git config reviewworkflow.remote upstream
run "remoto upstream" go start feature
run "prepare, remoto upstream" go start --prepare -- feature

netrepo 1
mkdir -p src/deep
cd src/deep && run "walk desde un subdirectorio" go start feature
cd "$R" || exit 1
cd src/deep && run "step desde un subdirectorio" go start --step feature
cd "$R" || exit 1
cd src/deep && run "prepare desde un subdirectorio" go start --prepare feature
cd "$R" || exit 1

netrepo 1
git config reviewworkflow.feature.reviewed "$(git rev-parse main)"
run "walk con nota de previo" go start feature
run "prepare con marca previa" go start --prepare feature

# --delta con red: un segundo commit en el remoto y la marca en el primero.
netrepo 1
git switch --quiet feature
printf 'a\nchanged\nagain\n' >src/f1.txt
printf 'fuera\n' >lib/extra.txt
git add -A; git commit --quiet -m second
git push --quiet origin feature
git switch --quiet main
git config reviewworkflow.feature.reviewed "$(git rev-parse feature~1)"
run "delta, walk" go start --delta feature
run "delta, step" go start --delta --step feature
run "delta, whole --no-walk" go start --delta --no-walk feature
run "delta, prepare" go start --prepare --delta -- feature
git config reviewworkflow.feature.reviewed "$(git rev-parse feature)"
run "delta sin commits nuevos" go start --delta feature
git config --unset reviewworkflow.feature.reviewed
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature~1)"
run "delta con marca sólo local" go start --delta feature

# protocol.* en el global (como el helper de comments) y en el local.
netrepo 1
git config --global protocol.allow never
git config --global protocol.file.allow always
run "protocol en el global" go start feature
run "prepare, protocol en el global" go start --prepare feature
git config protocol.file.allow user
GIT_PROTOCOL_FROM_USER=0 run "protocol local que niega file" fallback start feature
unset GIT_PROTOCOL_FROM_USER
git config --global --unset protocol.allow
git config --global --unset protocol.file.allow

# Submódulos: el PR avanza el gitlink a un commit que el clon todavía no
# tiene; el fetch recursivo de la vista lo trae al gitdir real del submódulo.
CHILD=$W/child
subrepo() { # subrepo: R con deps/child poblado; feature en el remoto lo avanza
	rm -rf "$ORIGIN" "$CHILD" "$W/author"
	git config --global protocol.file.allow always
	git init --quiet "$CHILD"
	printf 'old\n' >"$CHILD/version"
	git -C "$CHILD" add version
	git -C "$CHILD" commit --quiet -m initial
	repo "$R" 1
	git submodule add --quiet --name child "$CHILD" deps/child
	git commit --quiet -m 'add child'
	git switch --quiet feature
	git merge --quiet --no-edit main
	git switch --quiet main
	git init --quiet --bare "$ORIGIN"
	git remote add origin "$ORIGIN"
	git push --quiet origin main feature
	printf 'new\n' >"$CHILD/version"
	git -C "$CHILD" commit --quiet -am update
	git clone --quiet --recurse-submodules --branch feature "$ORIGIN" "$W/author"
	git -C "$W/author/deps/child" checkout --quiet "$(git -C "$CHILD" rev-parse HEAD)"
	git -C "$W/author" commit --quiet -am 'bump child'
	git -C "$W/author" push --quiet origin feature
	git branch -D --quiet feature
}
subrepo
# Abrir con un gitlink en el índice: el guard de checkouts anidados cubre el
# hijo que queda donde está (sin recursión, o con ella y el hijo limpio).
run "submódulo poblado" go start feature
run "submódulo poblado, step" go start --step feature
cd src && run "submódulo poblado, desde src/" go start feature
cd "$R" || exit 1
run "submódulo poblado, prepare" go start --prepare feature
subrepo
git config fetch.recurseSubmodules false
run "submódulo con recursión apagada, prepare" go start --prepare feature
run "submódulo con recursión apagada" go start --no-walk feature
git config submodule.recurse true
run "fetch sin recursión, submodule.recurse" go start --no-walk feature
subrepo
git config submodule.recurse true
run "submódulo con submodule.recurse, prepare" go start --prepare feature
run "submódulo con submodule.recurse" go start feature
run "submodule.recurse, step" go start --step feature
printf 'cache\n' >>"$(git -C deps/child rev-parse --absolute-git-dir)/info/exclude"
printf 'mio\n' >deps/child/cache
run "submodule.recurse, ignorado sin choque" go start feature
subrepo
git submodule deinit --quiet -- deps/child
git config submodule.active deps/child
git config fetch.recurseSubmodules on-demand
run "submódulo desinicializado, prepare" go start --prepare feature
subrepo
mkdir -p "$W/subhooks"
printf '#!/bin/sh\n[ "$1" = prepared ] && { echo rechazado >&2; exit 1; }\nexit 0\n' >"$W/subhooks/reference-transaction"
chmod +x "$W/subhooks/reference-transaction"
git -C deps/child config core.hooksPath "$W/subhooks"
run "hook del submódulo rechaza el fetch" fallback start --prepare feature
# Con includes, el shell aplana también la config de cada submódulo.
subrepo
SUBCOND="includeIf.gitdir:$(git rev-parse --absolute-git-dir).path"
printf '[audit]\n\tparent = yes\n' >"$W/parent.config"
git config --global "$SUBCOND" "$W/parent.config"
run "includeIf con submódulo" fallback start --prepare feature
git config --global --unset "$SUBCOND"
GITC=(-c fetch.prune=false)
run "-c con submódulo" go start --prepare feature
GITC=()
git config --global --unset protocol.file.allow

# `.review/comments.md` en la punta del remoto: siembra Shared.
netrepo 1
git switch --quiet feature
mkdir -p .review
printf '## 9. Manual question\n' >.review/comments.md
git add .review/comments.md
git commit --quiet -m comments
git push --quiet origin feature
git switch --quiet main
run "comments.md manual" go start feature
run "comments.md manual, step" go start --step feature

netrepo 1
hook=$(git rev-parse --git-path hooks/post-checkout)
mkdir -p "$(dirname "$hook")"
cat >"$hook" <<'EOF'
#!/bin/sh
printf 'checkout hook refused\n' >&2
exit 1
EOF
chmod +x "$hook"
run "hook de checkout, árbol limpio" go-error start feature

# Config de comando sin includes: llega a la vista por el entorno, como el
# command-values del shell. Con includes (en cualquier ámbito) la vista aplana
# la config efectiva (review_view_config): una condición gitdir: se evalúa en
# el repo, no en el gitdir temporal.
netrepo 1
git branch stable main
git push --quiet origin stable
git config --replace-all remote.origin.fetch '+refs/heads/main:refs/remotes/origin/main'
FEAT='+refs/heads/feature:refs/remotes/origin/feature'
GITC=(-c fetch.prune=false -c "remote.origin.fetch=$FEAT")
run "-c con el refspec de la fuente" go start feature
run "-c, prepare" go start --prepare feature
GITC=()
GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=remote.origin.fetch GIT_CONFIG_VALUE_0="$FEAT" run "GIT_CONFIG_COUNT con el refspec" go start --no-walk feature
unset GIT_CONFIG_COUNT GIT_CONFIG_KEY_0 GIT_CONFIG_VALUE_0
FRAG=$W/fetch.config
rm -f "$FRAG"
git config --file "$FRAG" --add remote.origin.fetch "$FEAT"
git config --file "$FRAG" --add remote.origin.fetch '+refs/heads/stable:refs/remotes/origin/stable'
COND="includeIf.gitdir:$(git rev-parse --absolute-git-dir).path"
git config --global "$COND" "$FRAG"
git config --global color.ui auto
run "includeIf gitdir: en el global" go start feature
run "includeIf global, --base stable" go start --base stable feature
run "includeIf global, step" go start --step feature
run "includeIf global, prepare" go start --prepare --base stable -- feature
run "includeIf global, --from" go start --from origin/stable --no-walk feature
git config --global --unset "$COND"
git config --global --unset color.ui
git config --global includeIf.onbranch:main.path "$FRAG"
run "includeIf onbranch: en el global" go start feature
git config --global --unset includeIf.onbranch:main.path
GITC=(-c "$COND=$FRAG")
run "includeIf por -c" go start feature
run "includeIf por -c, prepare" go start --prepare feature
GITC=()
GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="$COND" GIT_CONFIG_VALUE_0="$FRAG" run "includeIf por GIT_CONFIG_COUNT" go start feature
unset GIT_CONFIG_COUNT GIT_CONFIG_KEY_0 GIT_CONFIG_VALUE_0
cp "$FRAG" "$(git rev-parse --absolute-git-dir)/fetch-local.config"
git config include.path fetch-local.config
run "include relativo en el local" go start feature
git config --unset include.path
git config includeIf.onbranch:main.path fetch-local.config
GITC=(-c fetch.prune=false)
run "includeIf onbranch: local y -c" go start --no-walk feature
GITC=()
git config --unset includeIf.onbranch:main.path
rm -f "$(git rev-parse --absolute-git-dir)/fetch-local.config"

# ── Entra y vuelve al shell antes de escribir ────────────────────────────────

netrepo 1
printf 'x\n' >dirty.txt
run "árbol sucio" fallback start feature
run "prepare con árbol sucio" go start --prepare feature

netrepo 1
run "rama ausente en el remoto" go start no-such
git remote remove origin
run "remoto inexistente" fallback start feature

# Refspecs (review_fetch_source): la fuente y la base salen de los refspecs
# del remoto; si ninguno llena refs/remotes/<remoto>/<base>, la vista suma
# el de la base. Una base que no resuelve en ese tracking es el selector
# resuelto en la vista (etiqueta local).
netrepo 1
git config --replace-all remote.origin.fetch '+refs/heads/feature:refs/remotes/origin/feature'
run "refspec de una sola rama" go start feature
run "una sola rama, prepare" go start --prepare feature
netrepo 1
git config --replace-all remote.origin.fetch '+refs/heads/feature:refs/remotes/origin/alias'
git config --add remote.origin.fetch '+refs/heads/main:refs/remotes/origin/main'
run "refspec con alias" go start alias
run "alias, step" go start --step alias
netrepo 1
git config --replace-all remote.origin.fetch '+refs/heads/*:refs/remotes/origin/r/*'
run "refspec con prefijo" go start r/feature
netrepo 1
git config --add remote.origin.fetch '^refs/heads/main'
run "refspec que excluye la base" go start feature
netrepo 1
git --git-dir="$ORIGIN" update-ref refs/pull/42/head "$(git rev-parse feature)"
git config --add remote.origin.fetch '+refs/pull/*/head:refs/remotes/origin/pr/*'
run "refspec de PRs" go start pr/42
run "refspec de PRs, prepare" go start --prepare pr/42
netrepo 1
git --git-dir="$ORIGIN" update-ref refs/heads/other "$(git rev-parse main)"
git config --add remote.origin.fetch '+refs/heads/other:refs/remotes/origin/feature'
run "refspecs ambiguos" fallback start feature
netrepo 1
git tag -a v1 -m v1 main
git push --quiet origin v1
git tag -d v1 >/dev/null
run "base que es un tag del remoto" go start --base v1 feature
run "base origin/main (etiqueta local)" go start --base origin/main feature
run "base origin/main, prepare" go start --prepare --base origin/main -- feature
run "base feature~1 (tracking con ancestro)" go start --base feature~1 feature
git config --replace-all remote.origin.fetch '+refs/heads/feature:refs/remotes/origin/feature'
run "una sola rama, base sin mapeo" go start --base main feature

# --from con red: el corte se resuelve en la vista del fetch.
netrepo 1
run "from con red" go start --from main feature
run "from origin/main" go start --from origin/main feature
run "from con red, step" go start --step --from main feature
run "from con red, prepare" go start --prepare --from main -- feature
run "from desconocido con red" go start --from no-such feature

netrepo 1
mkdir -p "$(git rev-parse --git-path modules)/x"
run "directorio modules vacío" go start feature

netrepo 1
printf '0123456789abcdef0123456789abcdef01234567\n' >"$(git rev-parse --git-path shallow)"
run "shallow" fallback start feature

netrepo 1
pack=$(upload_pack_path)
git config remote.origin.uploadpack "\"$pack\""
run "uploadpack en el config local" go start feature
run "uploadpack local, prepare" go start --prepare feature
netrepo 1
pack=$(upload_pack_path)
git config --file "$W/upload.config" remote.origin.uploadpack "\"$pack\""
git config include.path "$W/upload.config"
run "uploadpack por include" go start feature
run "uploadpack por include, prepare" go start --prepare feature
netrepo 1
git config remote.origin.uploadpack false
run "uploadpack que falla" "fallback: start: ls-remote" start feature
netrepo 1
git config remote.origin.pushurl "$ORIGIN"
run "pushurl del remoto" "fallback: start: remote.pushurl" start feature

netrepo 1
gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$gd/review-walkthrough"
printf '# Mi orden\n\n## 1. src/f1.txt\nMio.\n> key\n\n## 2. lib/f1.txt\nDespués.\n' >"$gd/review-walkthrough/feature.md"
run "prepare con borrador del revisor" go start --prepare feature
: >"$gd/review-walkthrough/feature.md"
run "prepare con borrador vacío" go start --prepare feature
printf 'a\0b\n' >"$gd/review-walkthrough/feature.md"
run "prepare con borrador NUL" "fallback: start: borrador con NUL" start --prepare feature
netrepo 1
runfn "prepare con borrador y apertura" go net_prepare_draft_open
runfn "borrador preparado por el shell" go net_prepare_draft_from_shell
runfn "borrador preparado por Go" go net_prepare_draft_from_go

# ── --prepared con red: no fetchea, abre con el manifiesto ──────────────────

netrepo 0
run "prepared token inválido" go start --prepared=abc -- feature
run "prepared ausente" go start --prepared=0123456789abcdef0123456789abcdef01234567 -- feature
printf 'z\n' >>src/f1.txt
run "prepared inválido con árbol sucio" go start --prepared=abc -- feature
netrepo 0
runfn "prepared vigente" go net_prepared_open
runfn "prepared desde el shell" go net_prepared_from_shell
runfn "prepared desde Go" go net_prepared_from_go
runfn "prepared ajena" go net_prepared_foreign
runfn "prepared ya liberada" go net_prepared_released
runfn "prepared vencida" go net_prepared_stale
runfn "prepared ya usada" go net_prepared_twice

# ── Ni entra: el log queda vacío ─────────────────────────────────────────────

netrepo 1
run "llaves" fallback start 'feature@{0}'
run "comodín" fallback start '*'
run "comillas" fallback start 'a "b"'
run "--delta con base" go start --delta --base main feature
: >"$W/go.log"
git review start --workspace >"$W/go.out" 2>"$W/go.err"; gorc=$?
if [ "$gorc" = 1 ] && grep -q 'unknown option --workspace' "$W/go.err" && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "--workspace" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s\n' "--workspace" "$gorc"
	cat "$W/go.err"
fi
run "ayuda" go start -h

# ── --local: la punta es la rama local; el fetch sólo resuelve base y --from ─

netrepo 1
run "local, remoto igual" go start --local feature
run "local, --no-walk" go start --local --no-walk feature
run "local, step" go start --local --step feature
run "local, prepare" go start --prepare --local feature
run "local, --from" go start --local --from main feature
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse main)"
run "local, delta" go start --local --delta feature
git config --unset reviewworkflowlocal.feature.reviewed

netrepo 1
old=$(git rev-parse feature)
git switch --quiet feature
printf 'solo-remoto\n' >>src/f1.txt
git add src/f1.txt
git commit --quiet -m 'solo en el remoto'
git push --quiet origin feature
git switch --quiet main
git branch -f feature "$old"
run "local, el remoto se movió" go start --local feature
run "local, el remoto se movió, prepare" go start --prepare --local feature

netrepo 1
# diverge() se define más abajo. El mismo arreglo: feature local un commit adelante.
git switch --quiet feature
printf 'mas\n' >>src/f1.txt
git add src/f1.txt
git commit --quiet -m 'local distinta'
git switch --quiet main
run "local, adelante del remoto" go start --local feature
run "local, adelante, step" go start --local --step feature

netrepo 1
run "local, base ausente" go start --local --base nada feature
run "local, nada para revisar" go start --local main
git branch -D feature
run "local, rama ausente" go start --local feature

netrepo 1
printf 'x\n' >dirty.txt
run "local, árbol sucio" go start --local feature
run "local, prepare con árbol sucio" go start --prepare --local feature

netrepo 1
git remote set-url origin "$W/no-such.git"
run "local, fetch que falla" go start --local feature
git remote set-url origin "$ORIGIN"
run "local, ya con el remoto de vuelta" go start --local feature

netrepo 1
GIT_REVIEW_GO_INNER=1 git review start --local feature >/dev/null
git switch --quiet --force main
git clean -fdq
run "local, ya existe" go start --local feature
netrepo 1
GIT_REVIEW_GO_INNER=1 git review start --local feature >/dev/null
GIT_REVIEW_GO_INNER=1 git review save >/dev/null
run "local, guardada" go start --local feature

# --delta y --from no necesitan base. El pliegue entra cuando la base ya
# está mezclada después del punto de la última revisión.
netrepo 1
git config --unset reviewworkflow.base
git config reviewworkflow.feature.reviewed "$(git rev-parse main)"
run "delta sin base, con red" go start --delta feature
run "from sin base, con red" go start --from main feature

netrepo 1
git switch --quiet feature
printf 'f\n' >>src/f1.txt
git add src/f1.txt
git commit --quiet -m 'f1'
git config reviewworkflow.feature.reviewed "$(git rev-parse feature)"
git switch --quiet main
printf 'm\n' >>docs/f1.txt
git add docs/f1.txt
git commit --quiet -m 'm1'
git switch --quiet feature
git merge --quiet --no-edit main
git push --quiet origin feature main
git switch --quiet main
run "delta que pliega la base" go start --delta feature
git config reviewworkflowlocal.feature.reviewed "$(git config reviewworkflow.feature.reviewed)"
run "local, delta que pliega" go start --local --delta feature

# El merge-tree no puede excluir la base: la nota y el límite sin plegar.
netrepo 1
git switch --quiet feature
printf 'feature-line\n' >src/f1.txt
git add src/f1.txt
git commit --quiet -m 'f1'
git config reviewworkflow.feature.reviewed "$(git rev-parse feature)"
git switch --quiet main
printf 'main-line\n' >src/f1.txt
git add src/f1.txt
git commit --quiet -m 'm1'
git switch --quiet feature
git merge --no-edit --no-commit main || true
git checkout --ours -- src/f1.txt
git add src/f1.txt
git commit --quiet --no-edit -m 'merge main'
git push --quiet origin feature main
git switch --quiet main
run "delta, pliegue imposible" go start --delta feature

# Worktree enlazado, no aislado. Vive dentro de $R para que el backup lo lleve.
netrepo 1
printf '/wt/\n' >>"$(git rev-parse --git-path info/exclude)"
git worktree add --quiet -b other wt main
cd wt
run "local desde worktree" go start --local feature
run "local desde worktree, step" go start --local --step feature
printf 'x\n' >dirty.txt
run "local desde worktree, árbol sucio" go start --local feature
rm -f dirty.txt
cd "$R"
run "local en el principal, con worktree" go start --local feature
old=$(git rev-parse feature)
git switch --quiet feature
printf 'solo-remoto\n' >>src/f1.txt
git add src/f1.txt
git commit --quiet -m 'solo en el remoto'
git push --quiet origin feature
git switch --quiet main
git branch -f feature "$old"
cd wt
run "local desde worktree, el remoto se movió" go start --local feature
git -C "$R" remote set-url origin "$W/no-such.git"
run "local desde worktree, fetch que falla" go start --local feature
cd "$R"

# ── HEAD separado y rechazos posteriores al fetch ────────────────────────────
# La nota «la rama local difiere» sale antes del rechazo, salvo cuando el
# shell muere antes (rama ausente, commit desconocido, review ya abierta o
# guardada). Nada de esto escribe refs.

diverge() { # feature local un commit adelante del remoto; queda en main
	git switch --quiet feature
	printf 'mas\n' >>src/f1.txt
	git add src/f1.txt
	git commit --quiet -m 'local distinta'
	git switch --quiet main
}

netrepo 1
git commit --quiet --allow-empty -m suelto
git switch --quiet --detach HEAD~1
run "HEAD separado, walk" go start feature
netrepo 1
git commit --quiet --allow-empty -m suelto
git switch --quiet --detach HEAD~1
run "HEAD separado, whole" go start --no-walk feature
netrepo 1
git commit --quiet --allow-empty -m suelto
git switch --quiet --detach HEAD~1
run "HEAD separado, step" go start --step feature
netrepo 1
git commit --quiet --allow-empty -m suelto
git switch --quiet --detach HEAD~1
run "HEAD separado, prepare" go start --prepare feature

netrepo 1
git config --unset reviewworkflow.base
run "sin base, con red" go start feature
run "sin base, con red, prepare" go start --prepare feature
netrepo 1
diverge
git config --unset reviewworkflow.base
run "sin base, local distinta" go start feature
GIT_REVIEW_ADVICE=0 run "sin base, sin consejo" go start feature
unset GIT_REVIEW_ADVICE
git config reviewworkflow.advice false
run "sin base, advice en config" go start feature

netrepo 1
run "base ausente, con red" go start --base nada feature
netrepo 1
diverge
run "base ausente, local distinta" go start --base nada feature

netrepo 1
diverge
GIT_REVIEW_GO_INNER=1 git review start feature >/dev/null
# El start deja el walkthrough como cambios locales. Igual que en offline:
# hay que volver a main y limpiar para que el rechazo sea «ya existe» y no
# el árbol sucio (ese sigue en el shell, antes de escribir).
git switch --quiet --force main
git clean -fdq
run "ya existe, local distinta" go start feature
netrepo 1
diverge
GIT_REVIEW_GO_INNER=1 git review start feature >/dev/null
GIT_REVIEW_GO_INNER=1 git review save >/dev/null
run "guardada, local distinta" go start feature

netrepo 1
git commit --quiet --allow-empty -m 'main local'
run "nada para revisar, con nota" go start main
GIT_REVIEW_ADVICE=0 run "nada para revisar, sin consejo" go start main
unset GIT_REVIEW_ADVICE
run "nada para revisar, prepare" go start --prepare main

netrepo 1
diverge
other=$(git commit-tree -m x "$(git rev-parse 'main^{tree}')")
run "from no es ancestro, con nota" go start --from "$other" feature
run "from en la punta, con nota" go start --from origin/feature feature

netrepo 1
diverge
git config reviewworkflow.feature.reviewed "$(git rev-parse origin/feature)"
run "delta sin nuevos, con nota" go start --delta feature
git config --unset reviewworkflow.feature.reviewed
run "delta sin previa, con nota" go start --delta feature
git config reviewworkflow.feature.reviewed "$(git commit-tree -m otro "$(git rev-parse 'main^{tree}')")"
run "delta force-push, con nota" go start --delta feature

# Un submódulo poblado, abierto desde un commit: el guard anidado no cambia.
subrepo
git commit --quiet --allow-empty -m suelto
git switch --quiet --detach HEAD~1
run "submódulo, HEAD separado" go start feature

printf 'fallas: %s\n' "$fails"
exit "$fails"
