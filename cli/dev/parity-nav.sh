#!/usr/bin/env bash
# Compara `git review next|prev` del shell y de Go en el mismo repo.
# Uso: parity-nav.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
# Por caso: corre el shell (GIT_REVIEW_GO_INNER=1), guarda stdout, stderr, código
# y .git/config; devuelve el cursor a su valor; corre Go y compara todo.
set -u
BIN=$1 W=$2
# Ruta POSIX: en Git Bash, un C:/... partiría el PATH (':' separa entradas).
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
rm -rf "$W"; mkdir -p "$W"
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config" XDG_STATE_HOME="$W/state"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$(dirname "$0")/parity-status.sh")"

guard() { git review status --porcelain 2>/dev/null | sed -n 's/^guard\t//p'; }

# run <nombre> <esperado: go|fallback> <args de git review...>
# Un argumento literal TOKEN se reemplaza por el guard actual; BADTOKEN por uno
# válido de forma pero que no coincide.
run() {
	local name=$1 want=$2; shift 2
	local gd cur key old tok args=() a
	gd=$(git rev-parse --absolute-git-dir)
	cur=$(git symbolic-ref --quiet --short HEAD || true)
	key="branch.$cur.reviewwalkstep"
	old=$(git config "$key" || true)
	tok=$(guard)
	for a in "$@"; do
		case "$a" in
		TOKEN) args+=("$tok") ;;
		BADTOKEN) args+=("0123456789012345678901234567890123456789") ;;
		*) args+=("$a") ;;
		esac
	done
	cp "$gd/config" "$W/config.before"
	GIT_REVIEW_GO_INNER=1 git review "${args[@]}" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	cp "$gd/config" "$W/config.sh"
	cp "$W/config.before" "$gd/config"
	: >"$W/go.log"
	git review "${args[@]}" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	cp "$gd/config" "$W/config.go"
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/config.sh" "$W/config.go" && [ "$got" = "$want" ]; then
		printf 'ok    %-40s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-40s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -20
		diff "$W/sh.err" "$W/go.err" | head -5
		diff "$W/config.sh" "$W/config.go" | head -5
	fi
	# El caso siguiente parte del estado que dejó Go (igual al del shell).
	: "$old"
}

setstep() { git config "branch.$(git symbolic-ref --short HEAD).reviewwalkstep" "$1"; }
setread() { git config "branch.$(git symbolic-ref --short HEAD).reviewreadstep" "$1"; }

repo "$W/r" 1
git review start --offline feature >/dev/null 2>&1
run "next --porcelain con token, paso 1" go --expect-state TOKEN next --porcelain
setstep 1
run "next humano, paso 1 -> 2 (key)" go next
run "prev humano, paso 2 -> 1" go prev
setstep 1
run "prev en la primera (humano)" go prev
run "prev en la primera (porcelain)" go prev --porcelain
run "prev --porcelain con token, en la primera" go --expect-state TOKEN prev --porcelain
total=$(git review status --porcelain | awk -F'\t' '$1=="state"{print $8}')
setstep "$total"
run "next en la última (humano)" go next
run "next en la última (porcelain)" go next --porcelain
setstep $((total - 1))
run "next a la última (sin entrada, uncovered)" go next
setstep $((total - 1))
run "next --porcelain a la última (why absent)" go --expect-state TOKEN next --porcelain
setstep 07
run "cursor con cero adelante" go next --porcelain
setstep 2
run "token que no coincide" go --expect-state BADTOKEN next --porcelain
run "token con forma inválida" go --expect-state xyz next --porcelain
run "next -h" go next -h
run "next con argumento inválido" go next --bogus
# Un cierre pendiente: los cuatro estados, en el orden en que los mira el shell.
br=branch.$(git symbolic-ref --short HEAD)
git config "$br.reviewundohead" deadbeef
run "finish pendiente" go next --porcelain
run "finish pendiente, humano" go next
run "finish pendiente, prev" go prev
git config "$br.reviewworkspacefinish" x
run "cierre a workspace" go next --porcelain
git config "$br.reviewresume" conflict
run "finish en conflicto" go next --porcelain
run "finish en conflicto, prev" go prev --porcelain
git config "$br.reviewworkspacepending" x
run "cierre a workspace sin resolver" go next --porcelain
run "cierre pendiente y token que no coincide" go --expect-state BADTOKEN next --porcelain
for k in reviewundohead reviewworkspacefinish reviewresume reviewworkspacepending; do git config --unset "$br.$k"; done
setstep 99
run "cursor fuera de rango" fallback next --porcelain
setstep 1

# Borrador del revisor: why con tab, barra invertida, > at:, blancos en los
# bordes, una entrada repetida y una ?. con cuerpo.
gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$gd/review-walkthrough"
{
	printf '# Walkthrough\n\n## 1. lib/f3.txt\n\n  \nPrimera\tcon tab y \\ barra.\n> at: lib/f3.txt:2\n> key\n\n\n'
	printf '## 2. src/f3.txt\nOtro.\n\n## 3. lib/f3.txt\nSegunda parte.\n   \n'
	printf '## ?. src/f1.txt\nSin número pero con cuerpo.\n'
}>"$gd/review-walkthrough/feature.md"
setstep 1
run "borrador: prev en la primera" go prev --porcelain
total=$(git review status --porcelain | awk -F'\t' '$1=="state"{print $8}')
setstep "$total"
run "borrador: prev a la última-1" go prev
setstep 2
run "borrador: prev a la 1 (why raro, porcelain)" go --expect-state TOKEN prev --porcelain
setstep 2
run "borrador: prev a la 1 (why raro, humano)" go prev
setstep 2
run "borrador: next a ?. (uncovered)" go next --porcelain
rm -f "$gd/review-walkthrough/feature.md"
setstep 1
git config "branch.$(git symbolic-ref --short HEAD).reviewreadonly" 1
run "marcado sólo lectura" go next --porcelain
git config --unset "branch.$(git symbolic-ref --short HEAD).reviewreadonly"
git review abort >/dev/null 2>&1

git review start --offline --keys feature >/dev/null 2>&1
run "walk --keys, next" go --expect-state TOKEN next --porcelain
git review abort >/dev/null 2>&1
git review compare main feature >/dev/null 2>&1
run "compare, next" go next --porcelain
run "compare, prev humano" go prev
git review abort >/dev/null 2>&1
git switch --quiet feature
printf 'm\n' >>src/f1.txt
git add src/f1.txt
git commit --quiet -m 'step two'
printf 'n\n' >>src/f2.txt
git add src/f2.txt
git commit --quiet -m 'step three'
git switch --quiet main
git review start --offline --step feature >/dev/null 2>&1
setread 1
run "step next porcelain token, 1 -> 2" go --expect-state TOKEN next --porcelain
setread 1
run "step next humano, 1 -> 2" go next
setread 2
run "step prev humano, 2 -> 1" go prev
setread 2
run "step next porcelain, 2 -> 3" go next --porcelain
setread 2
run "step prev porcelain token, 2 -> 1" go --expect-state TOKEN prev --porcelain
setread 1
run "step prev en el primero (humano)" go prev
setread 1
run "step prev en el primero (porcelain)" go prev --porcelain
setread 3
run "step next en el ultimo (humano)" go next
setread 3
run "step next en el ultimo (porcelain)" go next --porcelain
setread 2
run "step token que no coincide" go --expect-state BADTOKEN next --porcelain
here=$(pwd)
cd src
setread 2
run "step next desde subdir" go next --porcelain
cd "$here"
git config "branch.$(git symbolic-ref --short HEAD).reviewstep" 2
: >"$W/go.log"
git review next --porcelain >"$W/go.out" 2>"$W/go.err"; gorc=$?
legacy='error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review abort'
if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ "$(cat "$W/go.err")" = "$legacy" ] && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "step reviewstep numerico" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s log=%s\n' "step reviewstep numerico" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi
git config "branch.$(git symbolic-ref --short HEAD).reviewstep" tip
setread 99
run "step cursor fuera de rango" fallback next --porcelain
git review abort >/dev/null 2>&1
git review compare --step main feature >/dev/null 2>&1
run "compare --step, next porcelain" go next --porcelain
run "compare --step, prev humano" go prev
git review abort >/dev/null 2>&1
git review start --offline --no-walk feature >/dev/null 2>&1
run "whole" fallback next --porcelain
git review abort >/dev/null 2>&1
git switch --quiet main
run "fuera de una review" fallback next --porcelain

echo "fallas: $fails"
[ "$fails" -eq 0 ]
