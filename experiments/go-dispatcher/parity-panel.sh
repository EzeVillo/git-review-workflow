#!/usr/bin/env bash
# Compara las lecturas del panel: list --porcelain, config --porcelain,
# comments paths --porcelain y comments status --porcelain (con --all y
# --context). Uso: parity-panel.sh <bin-armado-con-make-overlay.sh-stub> <dir>
# El shell se fuerza con GIT_REVIEW_GO_INNER=1. Como son lecturas, el repo
# (status, HEAD y config local) tiene que quedar igual.
set -u
BIN=$1 W=$2
# Ruta POSIX: en Git Bash, un C:/... partiría el PATH (':' separa entradas).
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
root=$(CDPATH='' cd -- "$here/../.." && pwd)
rm -rf "$W"; mkdir -p "$W"
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"

CTX=1111111111111111111111111111111111111111
CTX2=2222222222222222222222222222222222222222
SESS=3333333333333333333333333333333333333333
GEN=4444444444444444444444444444444444444444
BAD=0123456789012345678901234567890123456789
FIX=tests/fixtures/comments

# shreview: el verbo en shell, para armar el estado y para el lado oracle.
shreview() { GIT_REVIEW_GO_INNER=1 git review "$@"; }

snap() { # snap <prefijo>
	git status --porcelain=v1 -uall >"$1.status"
	git rev-parse HEAD >"$1.head"
	git config --local --list >"$1.cfg"
}

same_snap() { # same_snap <a> <b>
	cmp -s "$1.status" "$2.status" && cmp -s "$1.head" "$2.head" && cmp -s "$1.cfg" "$2.cfg"
}

# check <nombre> <esperado: go|fallback|shell> <args...>
# Corre en el cwd. Una lectura no puede cambiar status, HEAD ni la config local.
check() {
	local name=$1 want=$2
	shift 2
	snap "$W/before"
	: >"$W/go.log"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	snap "$W/mid"
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	snap "$W/after"
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	local dirty=""
	same_snap "$W/before" "$W/mid" || dirty="shell"
	same_snap "$W/before" "$W/after" || dirty="${dirty:+$dirty+}go"
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		[ "$got" = "$want" ] && [ -z "$dirty" ]; then
		printf 'ok    %-44s %s (%s líneas)\n' "$name" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s) sucio=%s\n' \
			"$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want" "${dirty:-no}"
		diff -u "$W/sh.out" "$W/go.out" | head -40
		diff -u "$W/sh.err" "$W/go.err" | head -20
	fi
}

# check_mut: el verbo puede escribir (config set/--unset). Copia el repo, corre
# el shell, restaura y corre Go, y compara también el estado que queda.
check_mut() {
	local name=$1 want=$2
	shift 2
	local back=$PWD
	rm -rf "$W/backup"
	cp -a "$R" "$W/backup"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	snap "$W/shsnap"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$back" || exit 1
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	snap "$W/gosnap"
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		same_snap "$W/shsnap" "$W/gosnap" && [ "$got" = "$want" ]; then
		printf 'ok    %-44s %s (%s líneas)\n' "$name" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' \
			"$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff -u "$W/sh.out" "$W/go.out" | head -40
		diff -u "$W/sh.err" "$W/go.err" | head -20
	fi
}

# Las cuatro lecturas del panel, más las formas que no entran a Go.
panel() { # panel <prefijo> <list> <config> <paths> <status>
	local p=$1
	check "$p list" "$2" list --porcelain
	check "$p config" "$3" config --porcelain
	check "$p paths" "$4" comments paths --porcelain
	check "$p status" "$5" comments status --porcelain
}

# plant_context <token> [kind]
plant_context() {
	local token=$1 kind=${2:-review} gitdir base tip
	gitdir=$(git rev-parse --absolute-git-dir)
	base=$(git rev-parse refs/heads/main)
	tip=$(git rev-parse refs/heads/feature)
	mkdir -p "$gitdir/review-comments/contexts/$token"
	printf 'context\t%s\nkind\t%s\nsource\tfeature\ntarget\tmain\nfull_base\t%s\nlast_tip\t%s\nowner_gitdir\t%s\n' \
		"$token" "$kind" "$base" "$tip" "$gitdir" >"$gitdir/review-comments/contexts/$token/manifest"
}

# plant_session: sesión colgada de la rama actual, con el contexto CTX.
plant_session() {
	local gitdir branch
	gitdir=$(git rev-parse --absolute-git-dir)
	branch=$(git symbolic-ref --short HEAD)
	mkdir -p "$gitdir/review-comments/sessions/$SESS"
	printf 'session\t%s\ncontext\t%s\nowner_gitdir\t%s\ncustodian\t%s\n' \
		"$SESS" "$CTX" "$gitdir" "$branch" >"$gitdir/review-comments/sessions/$SESS/manifest"
	git config "branch.$branch.reviewcommentscontext" "$CTX"
	git config "branch.$branch.reviewcommentssession" "$SESS"
	git config "branch.$branch.reviewcommentsowner" "$gitdir"
}

plant_result() { # plant_result <token>
	local token=$1 gitdir gen
	gitdir=$(git rev-parse --absolute-git-dir)
	gen=$GEN
	mkdir -p "$gitdir/review-comments/results/$token/$gen"
	printf '%s\n' "$gen" >"$gitdir/review-comments/results/$token/current"
	printf 'context\t%s\nlocal\tabsent\nshared\tabsent\n' "$token" >"$gitdir/review-comments/results/$token/$gen/manifest"
}

R=$W/r

echo "== sin reviews =="
repo "$R" 0
panel "vacío" go go fallback go
check "vacío status --all" go comments status --porcelain --all
check "vacío list humano" shell list
check "vacío config --local" shell config --porcelain --local
check "vacío config --offline" shell config --porcelain --offline
check "vacío config --delta" shell config --porcelain --delta
check "vacío config --compare" shell config --porcelain --compare
check "vacío config --deltas-only" shell config --porcelain --deltas-only
check "vacío config --from-draft" shell config --porcelain --from-draft
check "vacío config con rama" shell config --porcelain feature
check "vacío comments status humano" shell comments status
check "vacío comments paths humano" shell comments paths
check "vacío --context inválido" shell comments status --porcelain --context nope
check "vacío --context duplicado" shell comments status --porcelain --context "$CTX" --context "$CTX2"
check "vacío --all y --context" shell comments status --porcelain --all --context "$CTX"
check "vacío --porcelain duplicado" shell comments status --porcelain --porcelain
check_mut "vacío config escribe" shell config reviewworkflow.note panel
check_mut "vacío config --unset" shell config --unset reviewworkflow.note

echo "== guías y walkthrough ausentes, luego presentes =="
check "guías ausentes" go config --porcelain
gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$R/.review"
walkthrough >"$R/.review/walkthrough.md"
check "walkthrough del autor" go config --porcelain
rm -f "$R/.review/walkthrough.md"
: >"$R/.review/walkthrough-guide.md"
: >"$gd/review-walkthrough-guide.md"
check "guías vacías" go config --porcelain
printf 'Seguí el recorrido.\n' >"$R/.review/walkthrough-guide.md"
printf 'Guía propia.\n' >"$gd/review-walkthrough-guide.md"
check "guías en vigor" go config --porcelain
printf '\377\200' >"$gd/review-walkthrough-guide.md"
check "guía con bytes no ASCII" fallback config --porcelain
rm -f "$gd/review-walkthrough-guide.md" "$R/.review/walkthrough-guide.md"
rmdir "$R/.review" 2>/dev/null || true

echo "== remotos con ramas =="
git init --quiet --bare "$W/origin"
git remote add origin "$W/origin"
git push --quiet origin main feature
check "con remoto list" go list --porcelain
check "con remoto config" go config --porcelain

echo "== borradores sueltos =="
mkdir -p "$gd/review-walkthrough"
printf '# suelto\n' >"$gd/review-walkthrough/feature.md"
check "borrador suelto list" go list --porcelain
check "borrador suelto config" go config --porcelain
: >"$gd/review-walkthrough/feature.md"
check "borrador vacío" go config --porcelain
ftip=$(git rev-parse feature)
# Un orden completo, con el bloque de rango de un --offline: progreso 2/2.
{
	printf '\357\273\277# Walkthrough\r\n\r\n<!-- git-review-range:\r\n  tip %s\r\n  Generated with: git review walkthrough --offline feature\r\n-->\r\n\r\n' "$ftip"
	printf '## 1. src/f1.txt\r\nPor qué f1.\r\n> key\r\n\r\n## 2. src/f2.txt\r\nPor qué f2.\r\n'
} >"$gd/review-walkthrough/feature.md"
check "borrador completo, fresh" go config --porcelain
git config reviewworkflowlocal.feature.reviewed "$ftip"
check "borrador completo, reviewed" go config --porcelain
git config --unset reviewworkflowlocal.feature.reviewed
git config reviewworkflow.feature.reviewed "$ftip"
check "marca del otro sabor" go config --porcelain
git config --unset reviewworkflow.feature.reviewed
# Entradas sin escribir, un ?., placeholders y un heads-up.
printf '# W\n\n## Heads-up\n<!-- heads-up: algo -->\n\n## 1. a\n<!-- why: -->\n\n## ?. b\nTexto.\n\n## 2. c\n> Key\n> at: x\n\n## 3. d\nListo.\n' >"$gd/review-walkthrough/other.md"
check "borrador a medias y otro" go config --porcelain
printf '# W\n\n## Heads-up\nOjo con esto.\n\n## 1. a\nYa.\n' >"$gd/review-walkthrough/other.md"
check "heads-up escrito" go config --porcelain
rm -f "$gd/review-walkthrough/other.md"
# Un compare: el título con fetch: y los escapes.
printf '<!-- git-review-range:\n  compare-from fetch:origin:main\n  compare-to v1%%2D%%2D%%3E2%%25\n  Generated with: git review walkthrough --compare a b --delta\n-->\n' >"$gd/review-walkthrough/cmp.md"
check "borrador de compare" go config --porcelain
printf '<!-- git-review-range:\n  tip %s\n  compare-from fetch:origin:main\n  compare-to v1%%2D%%2D%%3E2%%25\n  Generated with: git review walkthrough --compare a b\n-->\n\n## 1. a\nYa.\n' "$ftip" >"$gd/review-walkthrough/cmp.md"
check "borrador de compare con tip" go config --porcelain
rm -f "$gd/review-walkthrough/cmp.md"
# El espacio de nombres .names, una rama con / y uno heredado que ya migró.
mkdir -p "$gd/review-walkthrough/.names/topic/sub" "$gd/review-walkthrough/.names/feature" "$gd/review-walkthrough/topic"
printf '## 1. x\nNota.\n' >"$gd/review-walkthrough/.names/topic/sub/.draft.md"
printf '## 1. x\n' >"$gd/review-walkthrough/.names/feature/.draft.md"
printf '## 1. y\n' >"$gd/review-walkthrough/topic/legacy.md"
check "borradores en .names" go config --porcelain
check "borradores en .names, list" go list --porcelain
printf 'bin\000ario\n' >"$gd/review-walkthrough/topic/legacy.md"
check "borrador con NUL" fallback config --porcelain
rm -f "$gd/review-walkthrough/topic/legacy.md"
if ln -s ../feature.md "$gd/review-walkthrough/topic/enlace.md" 2>/dev/null && [ -L "$gd/review-walkthrough/topic/enlace.md" ]; then
	check "borrador enlazado" fallback config --porcelain
fi
rm -rf "$gd/review-walkthrough"

echo "== review activa: whole, walk y step =="
shreview start --offline --no-walk feature >/dev/null 2>&1 || { echo "no arrancó whole"; exit 1; }
panel "whole" go go go go
check "whole status --all" go comments status --porcelain --all
here_dir=$(pwd)
cd src
panel "whole subdir" go go go go
cd "$here_dir"
shreview abort >/dev/null 2>&1 || { echo "abort whole falló"; exit 1; }

repo "$R" 1
shreview start --offline feature >/dev/null 2>&1 || { echo "no arrancó walk"; exit 1; }
panel "walk" go go go go
printf 'edited\n' >>src/f1.txt
check "walk con edición config" go config --porcelain
git checkout --quiet -- src/f1.txt
shreview abort >/dev/null 2>&1 || { echo "abort walk falló"; exit 1; }

shreview start --offline --step feature >/dev/null 2>&1 || { echo "no arrancó step"; exit 1; }
panel "step" go go go go
check "step status --all" go comments status --porcelain --all
git config branch.review/feature.reviewreadstep 000
check "step cursor 000" fallback comments status --porcelain
git config branch.review/feature.reviewreadstep 1
shreview abort >/dev/null 2>&1 || { echo "abort step falló"; exit 1; }

echo "== compare =="
shreview compare --no-walk main feature >/dev/null 2>&1 || { echo "no arrancó compare"; exit 1; }
panel "compare" go go go go
shreview abort >/dev/null 2>&1 || { echo "abort compare falló"; exit 1; }

echo "== sesión de comentarios: legacy, documentos, vacía, contextos =="
shreview start --offline --no-walk feature >/dev/null 2>&1 || { echo "no arrancó comentarios"; exit 1; }
check "arranque paths" go comments paths --porcelain
check "arranque status" go comments status --porcelain
# Sin las tres claves no hay sesión: el informe es el legacy.
gd=$(git rev-parse --absolute-git-dir)
branch=$(git symbolic-ref --short HEAD)
git config --unset "branch.$branch.reviewcommentscontext" || true
git config --unset "branch.$branch.reviewcommentssession" || true
git config --unset "branch.$branch.reviewcommentsowner" || true
rm -rf "$gd/review-comments"
check "legacy sin dir paths" go comments paths --porcelain
check "legacy sin dir status" go comments status --porcelain
# Manifest de esta review, sin contexto y sin documentos: el barrido queda limpio.
mkdir -p "$gd/review-comments/sessions/$SESS"
printf 'session\t%s\ncontext\t\nowner_gitdir\t%s\ncustodian\t%s\n' \
	"$SESS" "$gd" "$branch" >"$gd/review-comments/sessions/$SESS/manifest"
check "legacy manifest vacío paths" go comments paths --porcelain
printf 'huerfano\n' >"$gd/review-comments/sessions/$SESS/local.md"
check "legacy con documento paths" fallback comments paths --porcelain
rm -rf "$gd/review-comments"

plant_context "$CTX"
plant_session
cp "$root/$FIX/freeform.md" "$gd/review-comments/sessions/$SESS/local.md"
printf '## 1. Shared\nUna nota.\n' >"$gd/review-comments/sessions/$SESS/shared.md"
check "sesión local y shared status" go comments status --porcelain
check "sesión paths" go comments paths --porcelain
check "sesión --all" go comments status --porcelain --all
sm=$gd/review-comments/sessions/$SESS/manifest
cp "$sm" "$W/manifest.ok"
printf 'custodian\t%s\n' "$branch" >>"$sm"
check "custodia repetida paths" go comments paths --porcelain
check "custodia repetida status" fallback comments status --porcelain
sed 's#^custodian.*#custodian\treview/otra#' "$W/manifest.ok" >"$sm"
check "custodia ajena paths" go comments paths --porcelain
rm "$sm"
check "manifest ausente paths" go comments paths --porcelain
cp "$W/manifest.ok" "$sm"
check "sesión --context actual" go comments status --porcelain --context "$CTX"
: >"$gd/review-comments/sessions/$SESS/local.md"
check "documento vacío" go comments status --porcelain
cp "$root/$FIX/open-html.md" "$gd/review-comments/sessions/$SESS/local.md"
check "documento mal formado" go comments status --porcelain
cp "$root/$FIX/paths-references.md" "$gd/review-comments/sessions/$SESS/local.md"
check "documento con metadata" go comments status --porcelain
rm -f "$gd/review-comments/sessions/$SESS/local.md" "$gd/review-comments/sessions/$SESS/shared.md"

plant_context "$CTX2"
plant_result "$CTX2"
check "activa con otro contexto --all" go comments status --porcelain --all
check "activa --context distinto" go comments status --porcelain --context "$CTX2"
check "activa --context ausente" fallback comments status --porcelain --context "$BAD"
cd src
check "sesión desde subdir" go comments status --porcelain
check "paths desde subdir" go comments paths --porcelain
cd "$here_dir"
shreview abort >/dev/null 2>&1 || { echo "abort comentarios falló"; exit 1; }

echo "== review activa con contextos guardados (sesión provisional) =="
rm -rf "$gd/review-comments"
shreview start --offline --no-walk feature >/dev/null 2>&1 || { echo "start provisional falló"; exit 1; }
check "provisional sin contextos" go comments status --porcelain
plant_context "$CTX"
check "contexto que continúa" go comments status --porcelain
check "contexto que continúa --all" go comments status --porcelain --all
plant_result "$CTX"
check "contexto con resultado" go comments status --porcelain
plant_context "$CTX2"
check "dos contextos: ambiguo" go comments status --porcelain
check "ambiguo --all" go comments status --porcelain --all
# comments_candidate_description: fecha, conteos del resultado y asunto.
printf 'created\t2026-12-10T10:00:00Z\n' >>"$gd/review-comments/contexts/$CTX2/manifest"
plant_result "$CTX2"
printf '## 1. Una\nTexto.\n\n## 2. Otra\nMás.\n' >"$gd/review-comments/results/$CTX2/$GEN/local.md"
cp "$root/$FIX/open-html.md" "$gd/review-comments/results/$CTX2/$GEN/shared.md"
check "candidato con fecha y conteos" go comments status --porcelain
printf 'last_tip\t%s\n' "$(git commit-tree 'feature^{tree}' -p feature -m 'otro asunto')" >>"$gd/review-comments/results/$CTX2/$GEN/manifest"
: >"$gd/review-comments/results/$CTX2/$GEN/shared.md"
check "candidato con la punta del resultado" go comments status --porcelain
printf 'last_tip\t%s\n' "$BAD" >>"$gd/review-comments/results/$CTX/$GEN/manifest"
check "candidato con historia ausente" go comments status --porcelain
rm -f "$gd/review-comments/results/$CTX2/$GEN/shared.md"
mkdir "$gd/review-comments/results/$CTX2/$GEN/shared.md"
check "candidato con documento que no es archivo" go comments status --porcelain
rm -rf "$gd/review-comments/results/$CTX2/$GEN/shared.md"
printf 'created\totra\n' >>"$gd/review-comments/contexts/$CTX2/manifest"
check "candidato con campo repetido" fallback comments status --porcelain
rm -rf "$gd/review-comments/contexts/$CTX2" "$gd/review-comments/results/$CTX2"
rm -rf "$gd/review-comments/results/$CTX"
plant_result "$CTX"
plant_context "$CTX2"
rm -rf "$gd/review-comments/contexts/$CTX2"
plant_context "$CTX2" compare
check "contexto de otro tipo" go comments status --porcelain
shreview abort >/dev/null 2>&1 || { echo "abort provisional falló"; exit 1; }

echo "== fuera de review: resultados y marcador =="
rm -rf "$gd/review-comments"
plant_context "$CTX"
plant_result "$CTX"
plant_context "$CTX2"
plant_result "$CTX2"
check "dos resultados status" go comments status --porcelain
check "dos resultados --all" go comments status --porcelain --all
check "dos resultados --context" go comments status --porcelain --context "$CTX2"
printf 'x\n' >"$gd/review-comments/results/$CTX/$GEN/local.md"
printf 'y\n' >"$gd/review-comments/results/$CTX/$GEN/shared.md"
check "resultado con documentos" go comments status --porcelain
# El Shared del repositorio: .review/comments.md en el checkout.
mkdir -p "$R/.review"
printf '# Comments\n' >"$R/.review/comments.md"
check "shared sin marcador" go comments status --porcelain
check "shared sin marcador --all" go comments status --porcelain --all
check "shared sin marcador --context" go comments status --porcelain --context "$CTX2"
printf '# Comments\n\n## 1. Una\n\nTexto.\n' >"$R/.review/comments.md"
check "shared con una entrada" go comments status --porcelain
printf '# Comments\n\n<!-- git-review-comments v1\ncontext %s\n-->\n\n## 1. Una\n' "$CTX" >"$R/.review/comments.md"
check "marcador de un contexto guardado" go comments status --porcelain
check "marcador de un contexto --all" go comments status --porcelain --all
printf '# Comments\n\n<!-- git-review-comments v1\ncontext %s\n-->\n' "$BAD" >"$R/.review/comments.md"
check "marcador sin contexto guardado" go comments status --porcelain
printf '# Comments\n\n<!-- git-review-comments v1\ncontext %s\ncontext %s\n-->\n' "$CTX" "$CTX2" >"$R/.review/comments.md"
check "marcador inválido" go comments status --porcelain
# Una entrega de esta rama y este checkout ata el documento a su contexto.
printf 'state\tdelivered\nbranch\tmain\nroot\t%s\n' "$R" >"$gd/review-comments/results/$CTX2/$GEN/delivery"
printf '# Comments\n' >"$R/.review/comments.md"
check "entrega que coincide" go comments status --porcelain
printf '# Comments\n\n<!-- git-review-comments v1\ncontext %s\n-->\n' "$CTX" >"$R/.review/comments.md"
check "entrega y marcador distintos" go comments status --porcelain
printf 'state\tpending\nbranch\tmain\nroot\t%s\n' "$R" >"$gd/review-comments/results/$CTX2/$GEN/delivery"
check "entrega pendiente" go comments status --porcelain
printf 'state\tdelivered\nbranch\totra\nroot\t%s\n' "$R" >"$gd/review-comments/results/$CTX2/$GEN/delivery"
check "entrega de otra rama" go comments status --porcelain
git switch --quiet --detach
check "shared con HEAD separado" go comments status --porcelain
git switch --quiet main
rm -f "$R/.review/comments.md"
if ln -s ../src/f1.txt "$R/.review/comments.md" 2>/dev/null && [ -L "$R/.review/comments.md" ]; then
	check "shared como enlace" fallback comments status --porcelain
fi
rm -rf "$R/.review" "$gd/review-comments"

echo "== reviews guardadas, con y sin borrador =="
shreview start --offline --no-walk feature >/dev/null 2>&1 || exit 1
shreview save >/dev/null 2>&1 || { echo "save sin borrador falló"; exit 1; }
panel "guardada sin borrador" go go fallback go
# Un tag con el mismo nombre obliga a %(refname:short) a anteponer heads/.
git tag review-saved/feature main
check "tag choca con review-saved" go list --porcelain
git tag -d review-saved/feature >/dev/null
shreview continue >/dev/null 2>&1 || { echo "continue falló"; exit 1; }
shreview abort >/dev/null 2>&1 || exit 1

# Una review guardada con Local y el Shared del repositorio del mismo
# contexto: el Local es de la guardada y el Shared, del checkout.
gd=$(git rev-parse --absolute-git-dir)
rm -rf "$gd/review-comments"
shreview start --offline --no-walk feature >/dev/null 2>&1 || exit 1
shreview comments add --document local --text 'Guardada.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
saved_ctx=$(git config branch.review/feature.reviewcommentscontext)
shreview save >/dev/null 2>&1 || { echo "save con comentarios falló"; exit 1; }
mkdir -p "$R/.review"
printf '# Comments\n\n<!-- git-review-comments v1\ncontext %s\n-->\n\n## 1. Del repo\n' "$saved_ctx" >"$R/.review/comments.md"
check "guardada y shared del repositorio" go comments status --porcelain
check "guardada y shared --all" go comments status --porcelain --all
check "guardada y shared --context" go comments status --porcelain --context "$saved_ctx"
rm -rf "$R/.review"
shreview continue >/dev/null 2>&1 || { echo "continue con comentarios falló"; exit 1; }
shreview abort >/dev/null 2>&1 || exit 1
rm -rf "$gd/review-comments"

shreview start --offline feature >/dev/null 2>&1 || exit 1
gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$gd/review-walkthrough"
printf '# Borrador\n\n## 1. src/f1.txt\nNota.\n' >"$gd/review-walkthrough/feature.md"
shreview save >/dev/null 2>&1 || { echo "save con borrador falló"; exit 1; }
panel "guardada con borrador" go go fallback go
check "guardada list sigue go" go list --porcelain

echo "== finish pendiente y review-fixes =="
shreview continue >/dev/null 2>&1 || { echo "continue para finish falló"; exit 1; }
shreview abort >/dev/null 2>&1 || exit 1
# El abort del walk puede reponer el borrador del revisor. El finish se mide sin eso.
gd=$(git rev-parse --absolute-git-dir)
rm -rf "$gd/review-walkthrough"
shreview start --offline --no-walk feature >/dev/null 2>&1 || exit 1
shreview finish >/dev/null 2>&1 || { echo "finish falló"; exit 1; }
panel "finish pendiente" go go fallback go
# Cierre trabado encima de review/*: status no arma la captura.
git switch --quiet review/feature 2>/dev/null || git checkout --quiet review/feature
git config branch.review/feature.reviewworkspacefinish pending
check "finish workspace status" fallback comments status --porcelain
check "finish workspace list" go list --porcelain

# Argumentos que Go pasa al shell sin tocar: en Windows, MSYS expandía llaves
# y comodines y partía un argumento con comillas.
check "args con llaves al shell" shell config --porcelain 'nope@{0}'
check "args con comodín al shell" shell config --porcelain '*'
check "args con comillas al shell" shell config --porcelain 'a"b c'

echo "fallas: $fails"
[ "$fails" -eq 0 ]
