#!/usr/bin/env bash
# Compara `git review walkthrough draft` del shell y de Go: salida, código y
# el estado del repo, borrador incluido, byte por byte.
# Uso: parity-draft.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# En Docker: apk add bash findutils, y correrlo con bash. El shell se fuerza
# con GIT_REVIEW_GO_INNER=1.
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
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
		done
		echo "## gitdir"
		cd "$gd" && find review-comments review-walkthrough review-saved-walkthrough 2>/dev/null | LC_ALL=C sort |
			while IFS= read -r f; do
				if [ -f "$f" ]; then printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"; else printf 'dir %s\n' "$f"; fi
			done
		echo "## restos"; find "$gd" -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' -o -name '*.tmp.*' \) -printf '%f\n' | LC_ALL=C sort
		echo "## tracking"; git for-each-ref --format='%(refname) %(objectname)' refs/remotes
		if [ -f "$gd/FETCH_HEAD" ]; then echo FETCH_HEAD; else echo 'sin FETCH_HEAD'; fi
	) >"$1" 2>&1
}

# run <nombre> <esperado: go|fallback|shell> <args...>
# Si el primer argumento es -in <archivo>, esa es la stdin de las dos corridas.
run() {
	local name=$1 want=$2; shift 2
	local input=""
	if [ "${1:-}" = -in ]; then input=$2; shift 2; fi
	local here_dir=$PWD
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	if [ -n "$input" ]; then
		GIT_REVIEW_GO_INNER=1 git review "$@" <"$input" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	else
		GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	fi
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	: >"$W/go.log"
	if [ -n "$input" ]; then
		git review "$@" <"$input" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	else
		git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	fi
	state "$W/go.state"
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-44s rc=%s %s\n' "$name" "$gorc" "$(cat "$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -30
		diff "$W/sh.err" "$W/go.err" | head -20
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
}

fresh() { repo "$R" "${1:-0}"; cd "$R" || exit 1; }

# Borrador ya lleno del rango main..feature, una entrada por archivo.
fill() {
	local gd
	gd=$(git rev-parse --git-dir)
	mkdir -p "$gd/review-walkthrough"
	{
		printf '# Walkthrough\n\n## Heads-up\n\nNada delicado.\n\n'
		git -c core.quotePath=false diff --name-only main feature | grep -v '^\.review/' |
			awk '{ printf "## %d. %s\nwhy %s\n\n", NR, $0, $0 }'
	} >"$gd/review-walkthrough/feature.md"
}

# Mueve el rango: src/f3.txt vuelve a la base y entra docs/extra.txt.
shift_range() {
	git switch --quiet feature
	git checkout --quiet main -- src/f3.txt
	printf 'extra\n' >docs/extra.txt
	git add -A && git commit --quiet -m shift
	git switch --quiet main
	local gd
	gd=$(git rev-parse --git-dir)
	mkdir -p "$gd/review-walkthrough"
	{
		printf '%s\n' '# Walkthrough' '' '## Heads-up' '' 'Ya escrito.' ''
		printf '## 2. src/f2.txt\nporque f2.\n\n'
		printf '## 1. src/f1.txt\nporque f1.\n\n'
		printf '## 3. src/f3.txt\neste sale.\n\n'
		printf '## 4. lib/f1.txt\nlib.\n\n'
		printf '## 5. lib/f2.txt\nlib2.\n\n'
		printf '## 6. lib/f3.txt\nlib3.\n\n'
		printf '## 7. docs/new 1.txt\nespacio.\n\n'
		printf '## 8. docs/caf\303\251.txt\ncafe.\n\n'
	} >"$gd/review-walkthrough/feature.md"
}

with_remote() {
	fresh 0
	git init --quiet --bare "$ORIGIN"
	git remote add origin "$ORIGIN"
	git push --quiet origin main feature || exit 1
}

# ── esqueleto ────────────────────────────────────────────────────────────────
fresh 0
run "nuevo --offline" go walkthrough draft --offline feature
run "nuevo --porcelain" go walkthrough draft --offline --porcelain feature
run "nuevo --stdout" go walkthrough draft --offline --stdout feature
run "stdout y porcelain" go walkthrough draft --offline --stdout --porcelain feature
run "flags antes del verbo" go walkthrough --offline draft feature
run "doble guion" go walkthrough draft --offline -- feature

fresh 0
run "nuevo --local" go walkthrough draft --local feature

fresh 1
run "con walkthrough del autor" go walkthrough draft --offline feature

export GIT_REVIEW_ADVICE=0
fresh 0
run "advice apagado" go walkthrough draft --offline feature
unset GIT_REVIEW_ADVICE

fresh 0
shift_range
run "actualiza, entra y sale" go walkthrough draft --offline feature
run "actualiza --porcelain" go walkthrough draft --offline --porcelain feature
run "force sobre uno existente" go walkthrough draft --offline --force feature

fresh 0
gd=$(git rev-parse --git-dir)
mkdir -p "$gd/review-walkthrough"
: >"$gd/review-walkthrough/feature.md"
run "archivo vacio es update" go walkthrough draft --offline feature

fresh 0
mkdir -p src
cd src && run "desde un subdirectorio" go walkthrough draft --offline feature
cd "$R" || exit 1

fresh 0
git review start --offline feature >/dev/null 2>&1 || { echo "start --offline falló"; exit 1; }
run "dentro de review offline" go walkthrough draft --offline
run "review offline sin --offline" go walkthrough draft feature

fresh 0
git checkout --quiet --detach
run "HEAD separado" go walkthrough draft --offline
git checkout --quiet main

fresh 0
git config --unset reviewworkflow.base
run "sin base" go walkthrough draft --offline feature

cd "$W" && run "no es un repo" go walkthrough draft --offline feature
cd "$R" || exit 1

# ── red, sin fetch ───────────────────────────────────────────────────────────
with_remote
run "red, refs ya presentes" go walkthrough draft feature
run "red --porcelain" go walkthrough draft --porcelain feature
git review start feature >/dev/null 2>&1 || { echo "start con red falló"; exit 1; }
run "dentro de review con red" go walkthrough draft
run "review red --stdout" go walkthrough draft --stdout

# ── --build ──────────────────────────────────────────────────────────────────
fresh 0
fill
run "build del guardado" go walkthrough draft --build --offline feature
run "build --porcelain se ignora" go walkthrough draft --build --porcelain --offline feature

fresh 0
fill
cp "$(git rev-parse --git-dir)/review-walkthrough/feature.md" "$W/order.md"
rm -f "$(git rev-parse --git-dir)/review-walkthrough/feature.md"
run "build --from archivo" go walkthrough draft --build --from "$W/order.md" --offline feature
rm -f "$(git rev-parse --git-dir)/review-walkthrough/feature.md"
run "build --from -" go -in "$W/order.md" walkthrough draft --build --from - --offline feature
awk '{ sub(/$/, "\r"); print }' "$W/order.md" >"$W/crlf.md"
run "build --from CRLF" go walkthrough draft --build --from "$W/crlf.md" --force --offline feature

fresh 0
fill
run "from sin --force" go walkthrough draft --build --from "$W/order.md" --offline feature

fresh 0
fill
gd=$(git rev-parse --git-dir)
# Un porqué vacío no es error. Dos entradas con el mismo número tampoco.
# Se borra el guardado: si no, --from muere por "already exists" sin leer.
awk '
	/^## / { e=1; print; next }
	e && /^why / { e=0; next }
	{ e=0; print }
' "$gd/review-walkthrough/feature.md" >"$W/empty-why.md"
rm -f "$gd/review-walkthrough/feature.md"
run "porqué vacío" go walkthrough draft --build --from "$W/empty-why.md" --offline feature
awk '/^## [0-9]+\. / { c++; if (c==2) sub(/^## [0-9]+/, "## 1") } { print }' "$W/order.md" >"$W/same-num.md"
run "número repetido, archivos distintos" go walkthrough draft --build --from "$W/same-num.md" --force --offline feature

# Errores de validación. El texto y el código tienen que ser los del shell, en Go.
fresh 0
mb=$(git merge-base main feature)
tip=$(git rev-parse feature)
{
	printf '# Walkthrough\n\n## Heads-up\n\nNada.\n\n'
	git -c core.quotePath=false diff --name-only "$mb" "$tip" | grep -v '^\.review/' |
		awk 'NR==1 { first=$0 } { printf "## %d. %s\nwhy\n\n", NR, $0 } END { printf "## 9. %s\nwhy otra\n\n", first }'
} >"$W/dup.md"
run "ruta duplicada" go walkthrough draft --build --from "$W/dup.md" --offline feature
{
	printf '# Walkthrough\n\n## Heads-up\n\nNada.\n\n'
	git -c core.quotePath=false diff --name-only "$mb" "$tip" | grep -v '^\.review/' |
		awk '{ printf "## %d. %s\nwhy\n\n", NR, $0 } END { printf "## 99. no/esta.txt\nfuera\n\n" }'
} >"$W/out.md"
run "archivo fuera del rango" go walkthrough draft --build --from "$W/out.md" --offline feature
{
	printf '# Walkthrough\n\n## Heads-up\n\nNada.\n\n'
	git -c core.quotePath=false diff --name-only "$mb" "$tip" | grep -v '^\.review/' |
		awk 'NR>1 { printf "## %d. %s\nwhy\n\n", NR, $0 }'
} >"$W/miss.md"
run "archivo que falta" go walkthrough draft --build --from "$W/miss.md" --offline feature
printf '# Walkthrough\n\n## Heads-up\n\nNada.\n\n## ?. src/f1.txt\nwhy\n\n' >"$W/q.md"
run "entrada sin número" go walkthrough draft --build --from "$W/q.md" --offline feature
printf '# Walkthrough\n\n## Heads-up\n\nNada.\n\n## 1. src/f1.txt\n<!-- why: -->\n\n' >"$W/why.md"
run "comentario why sin llenar" go walkthrough draft --build --from "$W/why.md" --offline feature
printf '# Walkthrough\n\n## Heads-up\n\n<!-- heads-up: todavía -->\n\n## 1. src/f1.txt\nwhy\n\n' >"$W/hu.md"
run "heads-up sin llenar" go walkthrough draft --build --from "$W/hu.md" --offline feature
printf '# Walkthrough\n\n## 1. src/f1.txt\n> key: porque\n\n' >"$W/kv.md"
run "key con valor" go walkthrough draft --build --from "$W/kv.md" --offline feature
printf '# Walkthrough\n\n##  1. src/f1.txt\nwhy\n\n' >"$W/mal.md"
run "encabezado mal formado" go walkthrough draft --build --from "$W/mal.md" --offline feature
printf '# Walkthrough\n\nSólo prosa.\n' >"$W/none.md"
run "sin entradas, --from" go walkthrough draft --build --from "$W/none.md" --offline feature
printf '\n\n' >"$W/blank.md"
run "from vacío" go walkthrough draft --build --from "$W/blank.md" --offline feature
run "from ilegible" go walkthrough draft --build --from "$W/no-such.md" --offline feature
run "sin borrador" go walkthrough draft --build --offline feature
mkdir -p "$W/adir"
run "from es directorio" go walkthrough draft --build --from "$W/adir" --offline feature

fresh 0
fill
gd=$(git rev-parse --git-dir)
: >"$gd/review-walkthrough/feature.md"
run "guardado sin entradas" go walkthrough draft --build --offline feature

# --build dentro de la review con red publica la sesión. El offline crearía
# un commit fechado: vuelve al shell antes de escribir.
with_remote
git review start feature >/dev/null 2>&1 || { echo "start con red falló"; exit 1; }
tip=$(git config branch.review/feature.reviewtip)
base=$(git config branch.review/feature.reviewbasecommit || true)
[ -n "$base" ] || base=$(git merge-base main feature)
gd=$(git rev-parse --git-dir)
mkdir -p "$gd/review-walkthrough"
{
	printf '# Walkthrough\n\n## Heads-up\n\nNada delicado.\n\n'
	git -c core.quotePath=false diff --name-only "$base" "$tip" | grep -v '^\.review/' |
		awk '{ printf "## %d. %s\nwhy %s\n\n", NR, $0, $0 }'
} >"$gd/review-walkthrough/feature.md"
run "build dentro de review con red" go walkthrough draft --build

fresh 0
git review start --offline feature >/dev/null 2>&1 || exit 1
run "build en review offline, sin borrador" fallback walkthrough draft --build --offline
# Un borrador válido haría que el shell cree el commit de sesión con la hora
# actual (las dos corridas no comparten oid). Sólo se comprueba el log.
fill
: >"$W/go.log"
git review walkthrough draft --build --offline >"$W/one.out" 2>"$W/one.err" || true
got=$(head -1 "$W/go.log" | cut -d: -f1)
if [ "$got" = fallback ]; then
	printf 'ok    %-44s %s\n' "build en review offline cae al shell" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s camino=%s (esperado fallback)\n' "build en review offline cae al shell" "$(cat "$W/go.log")"
fi

# ── --delta ──────────────────────────────────────────────────────────────────
# La última revisión es la punta vieja de feature; después entra un commit
# que cambia src/f1.txt y suma src/nuevo.txt.
delta_repo() {
	fresh 0
	git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature)"
	git switch --quiet feature
	printf 'otra\n' >>src/f1.txt
	printf 'nuevo\n' >src/nuevo.txt
	git add -A && git commit --quiet -m 'más'
	git switch --quiet main
}
delta_repo
run "delta --offline" go walkthrough draft --offline --delta feature
run "delta --porcelain" go walkthrough draft --offline --delta --porcelain feature
run "delta --stdout" go walkthrough draft --offline --delta --stdout feature
run "delta --local" go walkthrough draft --local --delta feature
run "delta sin remoto" go walkthrough draft --delta feature
run "delta --force" go walkthrough draft --offline --delta --force feature

# Un borrador del PR entero: lo que está fuera del delta se conserva.
delta_repo
fill
run "delta sobre borrador completo" go walkthrough draft --offline --delta feature
run "delta --build del completo" go walkthrough draft --build --offline --delta feature

delta_repo
gd=$(git rev-parse --git-dir)
mkdir -p "$gd/review-walkthrough"
printf '# Walkthrough\n\n## Heads-up\n\nNada.\n\n## 1. src/f1.txt\nuno\n\n## 2. src/nuevo.txt\nnuevo\n\n## 3. lib/f1.txt\nlib del PR\n\n' \
	>"$gd/review-walkthrough/feature.md"
run "delta --build con extra del PR" go walkthrough draft --build --offline --delta feature
printf '# Walkthrough\n\n## 1. src/f1.txt\nuno\n\n## 2. no/esta.txt\nfuera\n\n' >"$W/dx.md"
run "delta --build fuera del PR y falta" go walkthrough draft --build --offline --delta --from "$W/dx.md" --force feature

delta_repo
git config --unset reviewworkflow.base
run "delta sin base" go walkthrough draft --offline --delta feature
git config reviewworkflow.base main

delta_repo
git config --unset reviewworkflowlocal.feature.reviewed
run "delta sin revisión previa" go walkthrough draft --offline --delta feature
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse feature)"
run "delta sin commits nuevos" go walkthrough draft --offline --delta feature
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse main)"
git switch --quiet main && printf 'm\n' >docs/f3.txt && git commit --quiet -am m
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse main)"
run "delta tras un force-push" go walkthrough draft --offline --delta feature
git config reviewworkflowlocal.feature.reviewed 0000000000000000000000000000000000000001
run "delta con marca inválida" fallback walkthrough draft --offline --delta feature

# La base entró al PR después de la revisión: el límite pliega la base.
delta_repo
old=$(git config reviewworkflowlocal.feature.reviewed)
git switch --quiet main && printf 'base nueva\n' >docs/f1.txt && git commit --quiet -am 'base nueva'
git switch --quiet feature && git merge --quiet --no-edit main && printf 'post\n' >>lib/f2.txt && git commit --quiet -am post
git switch --quiet main
git config reviewworkflowlocal.feature.reviewed "$old"
run "delta con la base mezclada" go walkthrough draft --offline --delta feature

# Con red: la marca es reviewworkflow.<rama>.reviewed y la punta, refs/remotes.
delta_repo
git init --quiet --bare "$ORIGIN.d"
git remote add origin "$ORIGIN.d"
git push --quiet origin main feature
git config reviewworkflow.feature.reviewed "$(git rev-parse feature~1)"
run "delta con red" go walkthrough draft --delta feature

# Dentro de una review abierta con --delta.
delta_repo
git review start --offline --delta feature >/dev/null 2>&1 || { echo "start --delta falló"; exit 1; }
run "delta dentro de la review" go walkthrough draft --offline --delta
run "delta dentro, --stdout" go walkthrough draft --offline --delta --stdout
run "delta --build dentro, offline" fallback walkthrough draft --build --offline --delta

# ── --start-prepared y la ref pinada del borrador ────────────────────────────
# prep <args de start --prepare>: deja el token de la ref pendiente en $token.
prep() {
	token=$(GIT_REVIEW_GO_INNER=1 git review start --prepare "$@" 2>/dev/null | awk -F '\t' '$1=="start-prepared" {print $2}')
	[ -n "$token" ] || { echo "start --prepare falló: $*"; exit 1; }
}
fresh 0
prep --offline feature
run "prepared offline" go walkthrough draft --offline "--start-prepared=$token" feature
run "prepared, actualiza" go walkthrough draft --offline "--start-prepared=$token" -- feature
run "prepared --porcelain" go walkthrough draft --porcelain --offline "--start-prepared=$token" -- feature
run "prepared --stdout" go walkthrough draft --stdout --offline "--start-prepared=$token" feature
run "prepared --force" go walkthrough draft --force --offline "--start-prepared=$token" feature
fill
run "prepared --build" go walkthrough draft --build --offline "--start-prepared=$token" feature
GIT_REVIEW_GO_INNER=1 git review start --release -- "$token" >/dev/null 2>&1
run "build con la ref pinada" go walkthrough draft --build --offline feature
# La rama se mueve después: la ref pinada conserva su rango.
git switch --quiet feature && printf 'mas\n' >src/extra.txt && git add -A && git commit --quiet -m mas && git switch --quiet main
run "build pinada, la rama se movió" go walkthrough draft --build --offline feature
run "esqueleto tras la ref pinada" go walkthrough draft --offline feature

fresh 0
prep --offline feature
git switch --quiet feature && printf 'mas\n' >src/extra.txt && git add -A && git commit --quiet -m mas && git switch --quiet main
run "prepared, la rama se movió" go walkthrough draft --offline "--start-prepared=$token" feature
run "prepared, otro modo" go walkthrough draft "--start-prepared=$token" feature
run "prepared, otra rama" go walkthrough draft --offline "--start-prepared=$token" main
run "token inválido" go walkthrough draft --offline --start-prepared=xyz feature
run "token corto" go walkthrough draft --offline --start-prepared=abc123 feature
run "token sin ref" go walkthrough draft --offline --start-prepared=0123456789012345678901234567890123456789 feature
run "prepared dentro de init" go walkthrough init "--start-prepared=$token"
run "prepared vacío" fallback walkthrough draft --offline --start-prepared= feature
git replace "$(git rev-parse main)" "$(git rev-parse feature)"
run "prepared con reemplazos" fallback walkthrough draft --offline "--start-prepared=$token" feature
git replace -d "$(git rev-parse main)" >/dev/null

# Un corte --from sin base configurada.
fresh 0
git switch --quiet feature && printf 'mas\n' >src/extra.txt && git add -A && git commit --quiet -m mas && git switch --quiet main
git config --unset reviewworkflow.base
prep --offline --from feature~1 feature
run "prepared con corte, sin base" go walkthrough draft --offline "--start-prepared=$token" feature
git config reviewworkflow.base main
prep --offline --from feature~1 feature
run "prepared con corte y base" go walkthrough draft --offline "--start-prepared=$token" feature
fill
run "prepared con corte, build" go walkthrough draft --build --offline "--start-prepared=$token" feature

# --delta: la última revisión tiene que ser la del manifiesto.
delta_repo
prep --offline --delta feature
run "prepared delta" go walkthrough draft --offline --delta "--start-prepared=$token" feature
run "prepared delta sin --delta" go walkthrough draft --offline "--start-prepared=$token" feature
git config reviewworkflowlocal.feature.reviewed "$(git rev-parse main)"
run "prepared delta, la marca cambió" go walkthrough draft --offline --delta "--start-prepared=$token" feature

# Con red: la vista del prepare, sin fetch en el draft.
with_remote
prep feature
run "prepared con red" go walkthrough draft "--start-prepared=$token" feature
run "prepared con red --porcelain" go walkthrough draft --porcelain "--start-prepared=$token" feature
git review start --offline feature >/dev/null 2>&1 || { echo "start falló"; exit 1; }
run "prepared dentro de una review" fallback walkthrough draft "--start-prepared=$token" feature

# ── --compare ────────────────────────────────────────────────────────────────
# cid <a> <b>: el id del borrador de la comparación.
cid() { printf 'compare/%s' "$(printf '%s\n%s\n' "$1" "$2" | git hash-object --stdin)"; }
# fill_compare <id>: el borrador de la comparación main..feature, lleno.
fill_compare() {
	local gd path
	gd=$(git rev-parse --git-dir)
	path="$gd/review-walkthrough/$1.md"
	{
		sed -n '/^<!-- git-review-range:/,/^-->/p' "$path"
		printf '\n## Heads-up\n\nNada delicado.\n\n'
		git -c core.quotePath=false diff --name-only main feature | grep -v '^\.review/' |
			awk '{ printf "## %d. %s\nwhy %s\n\n", NR, $0, $0 }'
	} >"$path.filled"
	mv "$path.filled" "$path"
}
fresh 0
git tag v1 main && git tag v2 feature
run "compare nuevo" go walkthrough draft --compare -- v1 v2
run "compare actualiza" go walkthrough draft --compare v1 v2
run "compare --porcelain" go walkthrough draft --compare --porcelain -- v1 v2
run "compare --stdout" go walkthrough draft --stdout --compare -- v1 v2
run "compare --force" go walkthrough draft --force --compare -- v1 v2
id=$(cid v1 v2)
run "compare del borrador" go walkthrough draft --compare -- "$id"
fill_compare "$id"
run "compare --build" go walkthrough draft --build --compare -- "$id"
run "compare --build otra vez" go walkthrough draft --build --compare "$id"
cp "$(git rev-parse --git-dir)/review-walkthrough/$id.md" "$W/cmp.md"
run "compare --build --from" go walkthrough draft --build --compare --from "$W/cmp.md" --force -- "$id"
run "compare tras el build" go walkthrough draft --compare -- v1 v2
mkdir -p src && cd src && run "compare desde subdirectorio" go walkthrough draft --compare -- v1 v2
cd "$R" || exit 1
run "compare commit desconocido" go walkthrough draft --compare -- v1 missing
run "compare mismo commit" go walkthrough draft --compare -- v2 feature
run "compare selector con guion" go walkthrough draft --compare -- -x v2
run "compare no es borrador" go walkthrough draft --compare feature
run "compare borrador ausente" go walkthrough draft --compare compare/0123
run "compare id inválido" go walkthrough draft --compare compare/a..b
run "compare build sin borrador" go walkthrough draft --build --compare -- "$(cid main v2)"
run "compare --local" go walkthrough draft --compare --local -- v1 v2
run "compare sin revisiones" go walkthrough draft --compare
run "compare en init" go walkthrough init --compare
run "prepared sin compare" go walkthrough draft --prepared=abc -- v1 v2

# El borrador de rama de b se copia si el de la comparación no existe.
fresh 0
fill
run "compare copia el borrador de la rama" go walkthrough draft --compare -- main feature
fresh 0
fill
run "compare --force no copia" go walkthrough draft --force --compare -- main feature

# --prepared: el par del manifiesto de compare --prepare.
fresh 0
tok=$(GIT_REVIEW_GO_INNER=1 git review compare --prepare --porcelain -- main feature 2>/dev/null | awk -F '\t' '$1=="comparison-prepared" {print $2}')
[ -n "$tok" ] || { echo "compare --prepare falló"; exit 1; }
run "compare --prepared" go walkthrough draft --compare "--prepared=$tok" -- main feature
run "compare --prepared, otros selectores" go walkthrough draft --compare "--prepared=$tok" -- main v9
run "compare --prepared inválido" go walkthrough draft --compare --prepared=xyz -- main feature
run "compare --prepared sin ref" go walkthrough draft --compare --prepared=0123456789012345678901234567890123456789 -- main feature
git replace "$(git rev-parse main)" "$(git rev-parse feature)"
run "compare --prepared con reemplazos" fallback walkthrough draft --compare "--prepared=$tok" -- main feature
git replace -d "$(git rev-parse main)" >/dev/null

# Dentro de una review de compare que nombra su borrador.
fresh 0
GIT_REVIEW_GO_INNER=1 git review walkthrough draft --compare -- main feature >/dev/null 2>&1
id=$(cid main feature)
fill_compare "$id"
GIT_REVIEW_GO_INNER=1 git review compare --draft -- "$id" >/dev/null 2>&1 || { echo "compare --draft falló"; exit 1; }
run "compare activa, draft" go walkthrough draft
run "compare activa, --build" go walkthrough draft --build
run "compare activa, --local" go walkthrough draft --local
# Una comparación de una revisión suelta no es una rama.
fresh 0
GIT_REVIEW_GO_INNER=1 git review compare main "$(git rev-parse feature)" >/dev/null 2>&1 || { echo "compare falló"; exit 1; }
run "review de una revisión suelta" go walkthrough draft

# Un descendiente legacy (topic.md/next.md) ocupa el directorio del padre:
# el borrador de topic va a .names y el descendiente queda donde estaba.
fresh 0
git branch topic feature
git branch topic.md/next feature
gd=$(git rev-parse --git-dir)
mkdir -p "$gd/review-walkthrough/topic.md"
printf '# Order\n\n## 1. b.txt\nLegacy draft.\n' >"$gd/review-walkthrough/topic.md/next.md"
run "borrador con descendiente legacy" go walkthrough draft --offline topic

# Un directorio sin ningún *.md no es un descendiente: el guard muere en Go.
fresh 0
git branch topic feature
gd=$(git rev-parse --git-dir)
mkdir -p "$gd/review-walkthrough/topic.md"
run "directorio sin descendiente" go walkthrough draft --offline topic

# start --from deja el corte en el manifiesto de la sesión. draft publica
# ese oid y arma el rango desde ahí, no desde el merge-base.
fresh 0
git switch --quiet feature
printf 'more\n' >>src/f1.txt
git add src/f1.txt && git commit --quiet -m more
git switch --quiet main
from=$(git rev-parse 'feature~1')
git review start --offline --no-walk --from "$from" feature >/dev/null 2>&1 || { echo "start --from falló"; exit 1; }
run "draft con sesión que recorta" go walkthrough draft --offline

# Un reviewrangefrom que ninguna sesión vacía sigue en el shell.
fresh 0
git review start --offline --no-walk feature >/dev/null 2>&1 || { echo "start falló"; exit 1; }
git config branch.review/feature.reviewrangefrom "$(git rev-parse main)"
run "corte de config sin sesión" fallback walkthrough draft --offline

# --help es una opción desconocida (el shell reserva --help para man). Las
# llaves, el asterisco y las comillas no entran: el log queda en fallback.
fresh 0
run "ayuda" go walkthrough --help
run "llaves" fallback walkthrough draft 'feature@{1}'
run "asterisco" fallback walkthrough draft 'feat*'
run "comillas" fallback walkthrough draft 'a"b'

fresh 0
mkdir -p .review
printf 'marca pocas entradas\n' >.review/walkthrough-guide.md
run "guia con texto" go walkthrough draft --offline feature
: >.review/walkthrough-guide.md
run "guia vacia, advice" go walkthrough draft --offline feature
export GIT_REVIEW_ADVICE=0
run "guia vacia, advice off" go walkthrough draft --offline feature
unset GIT_REVIEW_ADVICE
rm -f .review/walkthrough-guide.md

fresh 0
gd=$(git rev-parse --git-dir)
mkdir -p "$gd/review-saved-walkthrough"
: >"$gd/review-saved-walkthrough/feature.md"
run "borrador archivado" go walkthrough draft --offline feature

fresh 0
GIT_DIR="$R/.git" run "GIT_DIR" fallback walkthrough draft --offline feature

printf 'fallas: %s\n' "$fails"
exit "$fails"
