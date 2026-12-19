#!/usr/bin/env bash
# Compara `git review config` en todas sus formas (leer, escribir, --unset, los
# rechazos, --porcelain con una rama, --delta, --from-draft y --compare) y el
# `git review list` para una persona con reviews, guardadas, huérfanas y
# review-fixes. Uso: parity-config.sh <bin-armado-con-make-overlay.sh-stub> <dir>
# El shell se fuerza con GIT_REVIEW_GO_INNER=1. Salvo las escrituras de config,
# son lecturas: el repo tiene que quedar igual.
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
git config --global advice.detachedHead false
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
eval "$(sed -n '/^shreview()/p;/^snap()/,/^}/p;/^same_snap()/,/^}/p;/^check()/,/^}/p;/^check_mut()/,/^}/p' "$here/parity-panel.sh")"
R=$W/r

ranges() { # ranges <prefijo> <rama>: las lecturas porcelain de una rama
	check "$1 remoto" go config --porcelain "$2"
	check "$1 --local" go config --porcelain --local "$2"
	check "$1 --offline" go config --porcelain --offline "$2"
	check "$1 --delta" go config --porcelain --delta "$2"
	check "$1 --local --delta" go config --porcelain --local --delta "$2"
	check "$1 --deltas-only" go config --porcelain --deltas-only "$2"
	check "$1 --from-draft" go config --porcelain --from-draft "$2"
	check "$1 --from-draft --offline" go config --porcelain --from-draft --offline "$2"
}

echo "== leer y escribir una clave =="
repo "$R" 0
git config --unset reviewworkflow.base
check "todo, sin base" go config
check "base ausente" go config base
check "remote ausente" go config remote
check_mut "escribe base" go config base main
check_mut "escribe remote" go config remote upstream
check_mut "escribe con --" go config base -- -rara
check_mut "escribe un valor vacío" go config base ''
check_mut "escribe un valor con espacios" go config base 'a  b\c "d"'
check_mut "unset de una clave ausente" go config --unset base
git config reviewworkflow.base main
git config reviewworkflow.remote up
check "todo" go config
check "base" go config base
check "remote" go config remote
check_mut "unset base" go config --unset base
check_mut "unset remote" go config --unset remote
git config --add reviewworkflow.base otra
check "base repetida" go config base
check_mut "escribe sobre una repetida" go config base main
check_mut "unset de una repetida" go config --unset base
git config --unset-all reviewworkflow.base; git config reviewworkflow.base main
git config reviewworkflow.remote ''
check "remote vacío" go config remote
check "todo con remote vacío" go config
git config --unset reviewworkflow.remote
: >.git/config.lock
check "escribe con la config tomada" go config base x
rm -f .git/config.lock

echo "== rechazos =="
check "clave desconocida" go config otra
check "escribe una clave desconocida" go config otra x
check "unset de una clave desconocida" go config --unset otra
check "tres posicionales" go config a b c
check "--unset sin clave" go config --unset
check "--unset vacío" go config --unset ''
check "--unset repetido" go config --unset base --unset remote
check "--unset y un posicional" go config --unset base x
check "--porcelain y --unset" go config --porcelain --unset base
check "--local sin --porcelain" go config --local
check "--local y --offline" go config --porcelain --local --offline feature
check "--delta sin rama" go config --porcelain --delta
check "--offline sin rama" go config --porcelain --offline
check "--compare sin --porcelain" go config --compare a b
check "--compare y --delta" go config --porcelain --compare --delta a b
check "--compare sin nada" go config --porcelain --compare
check "--deltas-only sin rama" go config --porcelain --deltas-only
check "--deltas-only y --delta" go config --porcelain --deltas-only --delta feature
check "--from-draft sin rama" go config --porcelain --from-draft
check "--from-draft y --deltas-only" go config --porcelain --from-draft --deltas-only feature
check "dos ramas" go config --porcelain a b
check "rama vacía" go config --porcelain ''
# El screen la rechaza en Go con el mismo uso del shell.
check "opción desconocida" go config --otra
check "ayuda" go config -h

echo "== --porcelain con una rama =="
ranges "sin remoto" feature
ranges "rama inexistente" nada
check "rama con comodín" go config --porcelain '*'
check "rama con comillas" go config --porcelain 'a"b c'
check "rama con guion" go config --porcelain -- -rara
git init --quiet --bare "$W/origin"
git remote add origin "$W/origin"
git push --quiet origin main feature
ranges "con remoto" feature
check "la base misma" go config --porcelain --offline main
git config reviewworkflow.feature.reviewed "$(git rev-parse main)"
ranges "delta remoto" feature
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature~1 2>/dev/null || git rev-parse main)"
ranges "los dos deltas" feature
git config reviewworkflow.feature.reviewed "$(git rev-parse feature)"
ranges "delta sin commits nuevos" feature
git switch --quiet --orphan ajena; git commit --quiet --allow-empty -m ajena; git switch --quiet main
git config reviewworkflow.feature.reviewed "$(git rev-parse ajena)"
ranges "delta con force-push" feature
check "sin historia común" go config --porcelain --offline ajena
git config reviewworkflow.feature.reviewed 0123456789012345678901234567890123456789
check "delta a un commit ausente" fallback config --porcelain --delta feature
git config --remove-section reviewworkflow.feature
git config --remove-section reviewworkflowlocal.feature
git config reviewworkflow.base nada
ranges "base que no existe" feature
git config reviewworkflow.base "$(git rev-parse main)"
ranges "base por SHA" feature
git config --unset reviewworkflow.base
ranges "sin base" feature
git config reviewworkflow.base main

# La base entró al PR por un merge: el límite es un árbol plegado.
git switch --quiet -c delotro feature
git config reviewworkflowlocal.delotro.reviewed "$(git rev-parse delotro)"
git switch --quiet main; printf 'm\n' >solo-main.txt; git add -A; git commit --quiet -m base2
git switch --quiet delotro; git merge --quiet --no-edit main >/dev/null
printf 'x\n' >mas.txt; git add -A; git commit --quiet -m mas; git switch --quiet main
check "delta con la base plegada" go config --porcelain --offline --delta delotro
check "entero con la base mezclada" go config --porcelain --offline delotro

echo "== los borradores del revisor =="
gd=$(git rev-parse --absolute-git-dir)
d=$gd/review-walkthrough/feature.md
shreview walkthrough draft --offline feature >/dev/null 2>&1 || { echo "draft falló"; exit 1; }
ranges "esqueleto" feature
[ -f "$d" ] || { echo "sin borrador en $d"; exit 1; }
sed -n '/^<!-- git-review-range:/,/-->/p' "$d" >"$W/block"
{ printf '# Walkthrough\n\n'; cat "$W/block"; printf '\n## 1. src/f1.txt\n\nPor qué.\n\n> key\n'; } >"$d"
ranges "completo" feature
printf '\n## ?. src/f2.txt\n\n' >>"$d"
ranges "a medias" feature
{ printf '# Walkthrough\n\n'; cat "$W/block"; printf '\n## 1. no/esta.txt\n\nPor qué.\n'; } >"$d"
ranges "de rutas ajenas" feature
{ printf '# Walkthrough\n\n## 1. src/f1.txt\n\nPor qué.\n'; } >"$d"
ranges "sin bloque" feature
{ printf '# W\r\n\r\n'; sed 's/$/\r/' "$W/block"; printf '\r\n## 1. src/f1.txt\r\n\r\nPor qué.\r\n'; } >"$d"
ranges "CRLF" feature
: >"$d"
ranges "vacío" feature
printf ' \n\t\n' >"$d"
ranges "en blanco" feature
git switch --quiet feature; printf 'más\n' >>src/f1.txt; git commit --quiet -am avance; git switch --quiet main
{ printf '# Walkthrough\n\n'; cat "$W/block"; printf '\n## 1. src/f1.txt\n\nPor qué.\n'; } >"$d"
ranges "atrasado" feature
for ref in $(git for-each-ref --format='%(refname)' refs/worktree/review-start/); do echo "# ref ${ref%/*}"; git update-ref -d "$ref"; done
# Un rango preparado con su propia base, y su borrador anclado.
tok=$(shreview start --prepare --offline feature 2>/dev/null | awk -F'\t' '$1 == "start-prepared" { print $2 }')
if [ -n "$tok" ] && shreview walkthrough draft --offline --force --start-prepared="$tok" feature >/dev/null 2>&1; then
	ranges "borrador anclado" feature
	git switch --quiet feature; printf 'y más\n' >>src/f1.txt; git commit --quiet -am avance2; git switch --quiet main
	ranges "borrador anclado y la rama avanzó" feature
else
	echo "FALLA no se pudo preparar el rango (token '$tok')"; fails=$((fails + 1))
fi
rm -rf "$gd/review-walkthrough"
# El walkthrough del autor en la punta.
git switch --quiet feature; mkdir -p .review; walkthrough >.review/walkthrough.md
git add -A; git commit --quiet -m walk; git push --quiet origin feature; git switch --quiet main
ranges "walkthrough del autor" feature

echo "== --compare =="
check "dos ramas" go config --porcelain --compare main feature
check "al revés" go config --porcelain --compare feature main
check "el mismo commit" go config --porcelain --compare main main
check "desconocido" go config --porcelain --compare main nada
check "el primero desconocido" go config --porcelain --compare nada main
check "copia remota" go config --porcelain --compare main origin/feature
check "por SHA" go config --porcelain --compare "$(git rev-parse main)" "$(git rev-parse feature)"
check "expresión" go config --porcelain --compare main 'feature~1'
check "con un tab" go config --porcelain --compare main "$(printf 'a\tb')"
check "borrador que no es de comparación" go config --porcelain --compare feature
check "borrador inexistente" go config --porcelain --compare compare/0123456789012345678901234567890123456789
check "borrador inválido" go config --porcelain --compare compare/a..b
git switch --quiet -c notas feature; printf 'n\n' >>.review/walkthrough.md; git commit --quiet -am notas; git switch --quiet main
check "sólo cambia .review" go config --porcelain --compare feature notas
mkdir -p "$gd/review-walkthrough"
printf '# W\n\n## 1. src/f1.txt\n\nPor qué.\n' >"$d"
check "borrador de la rama, completo" go config --porcelain --compare main feature
printf '\n## ?. src/f2.txt\n' >>"$d"
check "borrador de la rama, a medias" go config --porcelain --compare main feature
check "borrador de la rama, copia remota" go config --porcelain --compare main origin/feature
shreview walkthrough draft --compare main feature >/dev/null 2>&1 || { echo "draft --compare falló"; exit 1; }
cid=$(cd "$gd/review-walkthrough" && find . -type f | sed -n 's|^\./\(.names/\)\{0,1\}\(compare/[0-9a-f]*\).*|\2|p' | head -1)
cfile=$(find "$gd/review-walkthrough" -type f -path '*compare*' | head -1)
check "borrador propio" go config --porcelain --compare main feature
check "borrador por id" go config --porcelain --compare "$cid"
sed -n '1,/-->/p' "$cfile" >"$W/cblock"
{ cat "$W/cblock"; printf '\n## 1. src/f1.txt\n\nPor qué.\n'; } >"$cfile"
check "borrador propio completo" go config --porcelain --compare main feature
check "borrador propio completo por id" go config --porcelain --compare "$cid"
git switch --quiet feature; printf 'otra\n' >>src/f1.txt; git commit --quiet -am avance3; git switch --quiet main
check "borrador propio atrasado" go config --porcelain --compare main feature
check "borrador atrasado por id" go config --porcelain --compare "$cid"
printf 'm2\n' >>solo-main.txt; git commit --quiet -am base3
check "borrador con otra base" go config --porcelain --compare main feature
sed 's/compare-from .*/compare-from otra/' "$cfile" >"$W/c"; cp "$W/c" "$cfile"
check "borrador con otro contexto" go config --porcelain --compare "$cid"
rm -rf "$gd/review-walkthrough"

echo "== fuera de un repo =="
mkdir -p "$W/nada"; cd "$W/nada" || exit 1
export GIT_CEILING_DIRECTORIES=$W
for a in "config" "config base" "config base x" "config --unset base" "config --porcelain" "list" "config otra"; do
	# shellcheck disable=SC2086 # cada palabra es un argumento
	GIT_REVIEW_GO_INNER=1 git review $a >"$W/sh.out" 2>"$W/sh.err"; shrc=$?
	: >"$W/go.log"
	# shellcheck disable=SC2086
	git review $a >"$W/go.out" 2>"$W/go.err"; gorc=$?
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" && grep -q '^go' "$W/go.log"; then
		printf 'ok    %s (rc=%s)\n' "$a" "$gorc"
	else
		fails=$((fails + 1)); printf 'FALLA %s rc sh=%s go=%s %s\n' "$a" "$shrc" "$gorc" "$(cat "$W/go.log")"
		diff "$W/sh.err" "$W/go.err"
	fi
done

echo "== list para una persona =="
repo "$R" 1
gd=$(git rev-parse --absolute-git-dir)
check "sin reviews" go list
for mode in "" --no-walk --step; do
	# shellcheck disable=SC2086 # vacío es ninguna opción
	shreview start --offline $mode feature >/dev/null 2>&1 || exit 1
	check "activa ${mode:-walk}" go list
	git switch --quiet main 2>/dev/null || git switch --quiet --force main
	check "activa ${mode:-walk}, desde main" go list
	git switch --quiet review/feature
	shreview next >/dev/null 2>&1
	check "activa ${mode:-walk}, tras next" go list
	shreview save >/dev/null 2>&1 || { echo "save falló"; exit 1; }
	check "guardada ${mode:-walk}" go list
	shreview continue >/dev/null 2>&1 || { echo "continue falló"; exit 1; }
	shreview abort >/dev/null 2>&1 || exit 1
done
mkdir -p "$gd/review-walkthrough"; : >"$gd/review-walkthrough/feature.md"
shreview start --offline --no-walk feature >/dev/null 2>&1 || exit 1
check "con borrador" go list
shreview save >/dev/null 2>&1 || exit 1
check "guardada con borrador" go list
git branch -q review/huerfana main; git branch -q review-saved/huerfana main
check "huérfanas" go list
git config branch.review/huerfana.reviewsource x
check "sin reviewtip" go list
git config branch.review/huerfana.reviewtip nada; git config branch.review/huerfana.reviewmode step
check "step sin contadores" go list
git config branch.review/huerfana.reviewmode walk
check "walk sin contadores" go list
git branch -q review-fixes/feature feature; git branch -q review-fixes/vieja main
git switch --quiet -c review-fixes/nueva main; printf 'z\n' >z.txt; git add z.txt; git commit --quiet -m z
check "review-fixes" go list
check "review-fixes porcelain" go list --porcelain
git switch --quiet main
git config --unset reviewworkflow.base
check "review-fixes sin base" go list
git config reviewworkflow.base "$(git rev-parse main)"
check "review-fixes con base por SHA" go list
check "review-fixes con base por SHA, porcelain" go list --porcelain
git config reviewworkflow.base nada
check "review-fixes con base inexistente" go list
check "review-fixes con base inexistente, porcelain" go list --porcelain
git update-ref refs/remotes/origin/nada feature
check "review-fixes con base remota" go list
check "review-fixes con base remota, porcelain" go list --porcelain
git tag review-saved/feature main
check "tag con el nombre de una guardada" fallback list

echo "== en un checkout administrado =="
repo "$R" 1
gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$gd/review-walkthrough"; printf '# W\n\n## 1. src/f1.txt\n\nPor qué.\n' >"$gd/review-walkthrough/feature.md"
printf '# W\n' >"$gd/review-walkthrough/otra.md"
C=$(shreview start --isolated --offline feature 2>/dev/null | sed -n 's/^review-checkout\t//p')
cd "$C" || { echo "sin checkout administrado"; exit 1; }
check "administrado, list" go list
check "administrado, list --porcelain" go list --porcelain
check "administrado, config" go config
check "administrado, config --porcelain" go config --porcelain
check "administrado, config con rama" go config --porcelain --offline feature
check "administrado, config --compare" go config --porcelain --compare main feature
cd "$W" || exit 1

echo "fallas: $fails"
[ "$fails" -eq 0 ]
