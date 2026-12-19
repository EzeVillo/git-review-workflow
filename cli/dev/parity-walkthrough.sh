#!/usr/bin/env bash
# Compara `git review walkthrough init`, `build`, `guide` y las guías de
# redacción de `draft` del shell y de Go: salida, código y el estado del repo
# (árbol, índice, config, refs, borradores y guías) byte por byte.
# Uso: parity-walkthrough.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# En Docker: apk add bash findutils, y correrlo con bash. El shell se fuerza
# con GIT_REVIEW_GO_INNER=1. PARITY_ONLY=<texto> corre sólo los casos cuyo
# nombre lo contiene (los arreglos de cada bloque corren igual).
set -u
BIN=$1 W=$2
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log" XDG_STATE_HOME="$W/state"
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
unset GIT_REVIEW_ADVICE
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
R=$W/r
ORIGIN=$W/origin.git

state() {
	(
		cd "$R" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## config"; cat "$gd/config"
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o \( -type f -o -type l \) -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f" 2>/dev/null || echo enlace)" "$f"
		done
		echo "## gitdir"
		cd "$gd" && find review-comments review-walkthrough review-saved-walkthrough review-walkthrough-guide.md 2>/dev/null | LC_ALL=C sort |
			while IFS= read -r f; do
				if [ -f "$f" ]; then printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"; else printf 'dir %s\n' "$f"; fi
			done
		echo "## restos"; find "$gd" "$R/.review" -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' -o -name '*.tmp.*' -o -name 'walkthrough-*' \) -printf '%f\n' 2>/dev/null | LC_ALL=C sort
	) >"$1" 2>&1
}

# run <nombre> <esperado: go|fallback|shell> [-in <archivo>] <args...>
run() {
	local name=$1 want=$2; shift 2
	local input=""
	if [ "${1:-}" = -in ]; then input=$2; shift 2; fi
	case "$name" in *"${PARITY_ONLY:-}"*) ;; *) return 0 ;; esac
	local here_dir=$PWD
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	if [ -n "$input" ]; then
		GIT_REVIEW_GO_INNER=1 git review "$@" <"$input" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	else
		GIT_REVIEW_GO_INNER=1 git review "$@" </dev/null >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	fi
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	: >"$W/go.log"
	if [ -n "$input" ]; then
		git review "$@" <"$input" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	else
		git review "$@" </dev/null >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	fi
	state "$W/go.state"
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-48s rc=%s %s\n' "$name" "$gorc" "$(cat "$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-48s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -30
		diff "$W/sh.err" "$W/go.err" | head -20
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
}

# fresh <con-walkthrough> [rama]: el repo de parity-status.sh, parado en la rama.
fresh() {
	repo "$R" "${1:-0}"
	cd "$R" || exit 1
	git switch --quiet "${2:-feature}"
}

# Walkthrough del autor lleno sobre main..HEAD, en el árbol.
fill_author() {
	mkdir -p .review
	{
		printf '# Walkthrough\n\n## Heads-up\n\nNada delicado.\n\n'
		git -c core.quotePath=false diff --name-only "$(git merge-base main HEAD)" HEAD | grep -v '^\.review/' |
			awk -v k="${1:-}" '{ printf "## %d. %s\n%swhy %s\n\n", NR, $0, (k != "" && NR <= k ? "> key\n" : ""), $0 }'
	} >.review/walkthrough.md
}

# Borrador del revisor lleno sobre main..feature.
fill_draft() {
	local gd
	gd=$(git rev-parse --git-dir)
	mkdir -p "$gd/review-walkthrough"
	{
		printf '# Walkthrough\n\n## Heads-up\n\nNada delicado.\n\n'
		git -c core.quotePath=false diff --name-only main feature | grep -v '^\.review/' |
			awk '{ printf "## %d. %s\nwhy %s\n\n", NR, $0, $0 }'
	} >"$gd/review-walkthrough/feature.md"
}

own_guide() { printf '%s\n' "$(git rev-parse --git-common-dir)/review-walkthrough-guide.md"; }

# ── init ─────────────────────────────────────────────────────────────────────
fresh 0
run "init nuevo" go walkthrough init
run "init --porcelain" go walkthrough init --porcelain
run "init --stdout" go walkthrough init --stdout
run "init --stdout --porcelain" go walkthrough init --stdout --porcelain
run "init --base main" go walkthrough init --base main
run "init --base=main" go walkthrough init --base=main
git tag v0 main
run "init --base tag" go walkthrough init --base v0
run "init --base sha" go walkthrough init --base "$(git rev-parse main)"
run "init base desconocida" go walkthrough init --base nada
git config --unset reviewworkflow.base
run "init sin base" go walkthrough init
git config reviewworkflow.base main
mkdir -p src/deep
cd src/deep && run "init desde subdirectorio" go walkthrough init
cd "$R" || exit 1

export GIT_REVIEW_ADVICE=0
run "init advice apagado" go walkthrough init
unset GIT_REVIEW_ADVICE

git review walkthrough init >/dev/null 2>&1
run "init sobre uno existente" go walkthrough init
run "init --force" go walkthrough init --force
run "init --stdout con existente" go walkthrough init --stdout
fill_author
run "init sobre uno lleno" go walkthrough init
run "init sobre uno lleno --porcelain" go walkthrough init --porcelain

# Actualización que deja una entrada fuera y suma otra.
fresh 0
fill_author
printf '## 9. viejo/archivo.txt\nya no.\n\n' >>.review/walkthrough.md
git checkout --quiet main -- src/f3.txt
git commit --quiet -am 'src/f3 vuelve'
run "init actualiza, entra y sale" go walkthrough init
run "init actualiza --stdout" go walkthrough init --stdout

fresh 1
run "init sobre el walkthrough del fixture" go walkthrough init

fresh 0
printf 'sucio\n' >>src/f1.txt
run "init con árbol sucio" go walkthrough init
run "init --stdout con árbol sucio" go walkthrough init --stdout
git checkout --quiet -- src/f1.txt
mkdir -p .review && printf 'x\n' >.review/otra.md
run "init con sólo .review sucio" go walkthrough init

fresh 0 main
run "init sin cambios" go walkthrough init
printf 'sucio\n' >>src/f1.txt
run "init sin cambios, árbol sucio" go walkthrough init

fresh 0
git checkout --quiet --detach
run "init HEAD separado" go walkthrough init

fresh 0
git switch --quiet --orphan huerfana
printf 'otra\n' >solo.txt && git add solo.txt && git commit --quiet -m otra
run "init sin ancestro común" go walkthrough init

# Remoto: la base resuelve en refs/remotes.
fresh 0
git init --quiet --bare "$ORIGIN"
git remote add origin "$ORIGIN"
git push --quiet origin main feature
run "init base en el remoto" go walkthrough init

# Superseded: el walkthrough vino con el merge de un PR ya integrado.
fresh 0
GIT_REVIEW_GO_INNER=1 git review walkthrough init >/dev/null 2>&1
awk '/^## \?\. / { n++; sub(/^## \?/, "## " n) } /^<!-- why: -->$/ { print "why"; next } { print }' .review/walkthrough.md |
	awk '/^<!-- heads-up:/ { skip=1 } skip { if (/-->/) skip=0; next } { print }' >"$W/filled.md"
cp "$W/filled.md" .review/walkthrough.md
git add .review && git commit --quiet -m walkthrough
git switch --quiet main && git merge --quiet --ff-only feature
git switch --quiet -c feature2
printf 'otro\n' >>lib/f1.txt && git commit --quiet -am otro
run "init superseded" go walkthrough init
run "init superseded --stdout" go walkthrough init --stdout

# ── build ────────────────────────────────────────────────────────────────────
fresh 0
fill_author
run "build" go walkthrough build
run "build --check" go walkthrough build --check
run "build --porcelain se ignora" go walkthrough build --porcelain
fill_author 2
run "build con dos key" go walkthrough build
run "build --check con dos key" go walkthrough build --check
fill_author 99
run "build todo key" go walkthrough build
fill_author
cp .review/walkthrough.md "$W/order.md"
rm -f .review/walkthrough.md
run "build --from archivo" go walkthrough build --from "$W/order.md"
run "build --from -" go -in "$W/order.md" walkthrough build --from -
run "build --check --from" go walkthrough build --check --from "$W/order.md"
rm -f .review/walkthrough.md
run "build sin walkthrough" go walkthrough build
run "build --from ilegible" go walkthrough build --from "$W/no-such.md"
awk '{ sub(/$/, "\r"); print }' "$W/order.md" >"$W/crlf.md"
run "build --from CRLF" go walkthrough build --from "$W/crlf.md"

fresh 0
fill_author
printf 'sucio\n' >>src/f1.txt
run "build con árbol sucio" go walkthrough build
run "build --check con árbol sucio" go walkthrough build --check
awk '!/lib\/f2.txt/' .review/walkthrough.md >"$W/miss.md" && cp "$W/miss.md" .review/walkthrough.md
run "build falta un archivo, árbol sucio" go walkthrough build
git checkout --quiet -- src/f1.txt
printf '## 30. no/esta.txt\nfuera\n\n' >>.review/walkthrough.md
run "build sobra y falta" go walkthrough build

fresh 0
fill_author
printf '# Walkthrough\n\nSólo prosa.\n' >.review/walkthrough.md
run "build sin entradas" go walkthrough build
printf '# Walkthrough\n\n## ?. src/f1.txt\nwhy\n' >.review/walkthrough.md
run "build entrada sin número" go walkthrough build
printf '# Walkthrough\n\n## 1. src/f1.txt\n<!-- why: -->\n' >.review/walkthrough.md
run "build why sin llenar" go walkthrough build
printf '# Walkthrough\n\n<!-- heads-up: x -->\n\n## 1. src/f1.txt\nwhy\n' >.review/walkthrough.md
run "build heads-up sin llenar" go walkthrough build

# Anclas: un archivo que cambió después del último build.
fresh 0
fill_author 1
GIT_REVIEW_GO_INNER=1 git review walkthrough build >/dev/null 2>&1
git add .review && git commit --quiet -m walkthrough
printf 'otra vez\n' >>src/f1.txt && git commit --quiet -am 'f1 de nuevo'
run "build con anclas viejas" go walkthrough build
run "build --check con anclas viejas" go walkthrough build --check
run "init con anclas" go walkthrough init

# Seis o más entradas sin key.
fresh 0
fill_author
run "build sin key, muchas entradas" go walkthrough build

# ── guías de redacción ───────────────────────────────────────────────────────
fresh 0
mkdir -p .review
printf 'marca pocas entradas\n--> ojo\n' >.review/walkthrough-guide.md
run "init guía del equipo" go walkthrough init --force
run "init --stdout guía del equipo" go walkthrough init --stdout
fill_author
run "build guía del equipo" go walkthrough build
run "draft guía del equipo" go walkthrough draft --offline feature
run "draft --stdout guía del equipo" go walkthrough draft --offline --stdout feature
printf 'la mía\n' >"$(own_guide)"
run "init las dos guías" go walkthrough init --force
run "init --stdout las dos guías" go walkthrough init --stdout
run "draft las dos guías" go walkthrough draft --offline --force feature
run "draft --stdout las dos guías" go walkthrough draft --offline --stdout feature
rm -f .review/walkthrough-guide.md
run "init sólo la propia" go walkthrough init --force
run "draft --stdout sólo la propia" go walkthrough draft --offline --stdout feature
: >"$(own_guide)"
run "init guía vacía" go walkthrough init --force
export GIT_REVIEW_ADVICE=0
run "init guía vacía, advice off" go walkthrough init --force
unset GIT_REVIEW_ADVICE
awk 'BEGIN { for (i = 1; i <= 130; i++) print "línea " i " -->" }' >"$(own_guide)"
run "init --stdout guía larga" go walkthrough init --stdout
printf 'con CR\r\n' >"$(own_guide)"
run "init guía con CR, sin stdout" go walkthrough init --force
run "init --stdout guía con CR" fallback walkthrough init --stdout
printf '\302\240\n' >"$(own_guide)"
run "init guía con sólo NBSP" fallback walkthrough init --force
rm -f "$(own_guide)"

# Borrador archivado: reclamado por una review pausada o huérfano.
fresh 0
git switch --quiet main
gd=$(git rev-parse --git-dir)
mkdir -p "$gd/review-saved-walkthrough"
printf 'viejo\n' >"$gd/review-saved-walkthrough/feature.md"
run "draft con archivado huérfano" go walkthrough draft --offline feature
run "draft --stdout con archivado huérfano" go walkthrough draft --offline --stdout feature
git branch review-saved/feature main
git config branch.review-saved/feature.reviewsource feature
run "draft con archivado reclamado" go walkthrough draft --offline --force feature
git config branch.review-saved/feature.reviewdraftfiled 0
run "draft con archivado no reclamado" go walkthrough draft --offline --force feature

# ── guide ────────────────────────────────────────────────────────────────────
fresh 0
run "guide" go walkthrough guide
run "guide --porcelain" go walkthrough guide --porcelain
run "guide --team" go walkthrough guide --team
git review walkthrough guide >/dev/null 2>&1
run "guide ya existe" go walkthrough guide
run "guide --delete" go walkthrough guide --delete
mkdir -p .review && : >.review/walkthrough-guide.md
run "guide --team ya existe" go walkthrough guide --team
rm -rf .review
run "guide --delete sin guía" go walkthrough guide --delete
printf 'x\n' >.review
run "guide --team con .review archivo" fallback walkthrough guide --team
rm -f .review
mkdir -p src/deep
cd src/deep && run "guide desde subdirectorio" go walkthrough guide
cd "$R" || exit 1
git switch --quiet main
git review start --offline feature >/dev/null 2>&1 || { echo "start --offline falló"; exit 1; }
run "guide --team dentro de una review" go walkthrough guide --team
run "guide dentro de una review" go walkthrough guide
run "init dentro de una review" go walkthrough init
run "draft --build dentro de review offline" fallback walkthrough draft --build --offline

cd "$W" && run "init fuera de un repo" go walkthrough init
cd "$R" || exit 1

# ── no entran ────────────────────────────────────────────────────────────────
fresh 0
run "init --check" shell walkthrough init --check
run "build --base" shell walkthrough build --base main
run "build --stdout" shell walkthrough build --stdout
run "init --from" shell walkthrough init --from x
run "guide --force" shell walkthrough guide --force
run "guide --team --delete" shell walkthrough guide --team --delete
run "init con rama" shell walkthrough init feature
run "init --base vacío" shell walkthrough init --base=
run "subcomando desconocido" shell walkthrough nope
run "ayuda" shell walkthrough -h
GIT_DIR="$R/.git" run "init con GIT_DIR" fallback walkthrough init

printf 'fallas: %s\n' "$fails"
exit "$fails"
