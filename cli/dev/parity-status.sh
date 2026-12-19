#!/usr/bin/env bash
# Compara `git review status --porcelain` del shell y de Go en varios escenarios.
# Uso: parity-status.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
# El shell se fuerza con GIT_REVIEW_GO_INNER=1 (el gancho del stub lo ignora).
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

walkthrough() {
	# BOM y CRLF a propósito, una entrada ?., un número repetido, una fuera de
	# rango, un encabezado con espacios finales y una entrada con > key.
	printf '\357\273\277# Walkthrough\r\n\r\n## Heads-up\r\nCuidado.\r\n\r\n'
	printf '## 2. src/f2.txt\r\nPor qu\303\251 f2.\r\n> key\r\n\r\n'
	printf '## 1. src/f1.txt  \r\nEmpez\303\241 ac\303\241.\r\n\r\n'
	printf '## 2. lib/f1.txt\r\nMismo n\303\272mero.\r\n> key  \r\n\r\n'
	printf '## ?. lib/f2.txt\r\nSin n\303\272mero.\r\n\r\n'
	printf '## 3. no/existe.txt\r\nFuera de rango.\r\n'
	printf '## 4. docs/new 1.txt\r\nCon espacio.\r\n'
}

repo() { # repo <dir> <con-walkthrough:0|1>
	rm -rf "$1"; git init --quiet "$1"; cd "$1" || exit 1
	git config reviewworkflow.base main
	for d in src lib docs; do mkdir -p $d; for f in 1 2 3; do printf 'a\nb\n' >"$d/f$f.txt"; done; done
	git add -A; git commit --quiet -m base
	git switch --quiet -c feature
	for d in src lib; do for f in 1 2 3; do printf 'a\nchanged\n' >"$d/f$f.txt"; done; done
	printf 'nuevo\n' >'docs/new 1.txt'; printf 'caf\303\251\n' >$'docs/caf\303\251.txt'
	if [ "$2" = 1 ]; then mkdir -p .review; walkthrough >.review/walkthrough.md; fi
	git add -A; git commit --quiet -m change
	git switch --quiet main
}

check() { # check <nombre> <esperado: go|fallback>
	local name=$1 want=$2
	: >"$W/go.log"
	GIT_REVIEW_GO_INNER=1 git review status --porcelain >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	git review status --porcelain >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" && [ "$got" = "$want" ]; then
		printf 'ok    %-34s %s (%s líneas)\n' "$name" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-34s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -20
	fi
}

repo "$W/r" 0
git review start --offline feature >/dev/null 2>&1; check "whole sin walkthrough" go
git review abort >/dev/null 2>&1

repo "$W/r" 1
git review start --offline feature >/dev/null 2>&1; check "walk paso 1" go
git review next >/dev/null 2>&1; check "walk paso 2 (key)" go
git review next >/dev/null 2>&1; git review next >/dev/null 2>&1; check "walk paso 4 (sin entrada)" go
gd=$(git rev-parse --absolute-git-dir)
mkdir -p "$gd/review-walkthrough"
printf '# Walkthrough\n\n## 1. lib/f3.txt\nBorrador.\n> key\n\n## 2. src/f3.txt\nOtro.\n' >"$gd/review-walkthrough/feature.md"
git config branch.review/feature.reviewwalkstep 1
check "walk con borrador del revisor" go
printf ' \n\t\n' >"$gd/review-walkthrough/feature.md"; check "walk con borrador vacío" go
rm -f "$gd/review-walkthrough/feature.md"
git config branch.review/feature.reviewwalkstep 99; check "walk cursor fuera de rango" fallback
git config branch.review/feature.reviewwalkstep 1
git config branch.review/feature.reviewreadonly 1; check "walk marcado sólo lectura" go
git config --unset branch.review/feature.reviewreadonly
git review abort >/dev/null 2>&1

git review start --offline --keys feature >/dev/null 2>&1; check "walk --keys" go
git review abort >/dev/null 2>&1
git review start --offline --no-walk feature >/dev/null 2>&1; check "whole con walkthrough (applied)" go
git review abort >/dev/null 2>&1

# Tres commits en el rango: principio, medio y final.
git switch --quiet feature
printf 'm\n' >>src/f1.txt
git add src/f1.txt
git commit --quiet -m 'step two'
printf 'n\n' >>src/f2.txt
git add src/f2.txt
git commit --quiet -m 'step three'
git switch --quiet main
git review start --offline --step feature >/dev/null 2>&1
check "step al principio" go
git config branch.review/feature.reviewreadstep 2
check "step en el medio" go
git config branch.review/feature.reviewreadstep 3
check "step al final" go
git config branch.review/feature.reviewreadstep 1
here=$(pwd)
cd src
check "step desde subdir" go
cd "$here"
git config branch.review/feature.reviewreadstep 99
check "step cursor fuera de rango" fallback
git config branch.review/feature.reviewreadstep 1
git config branch.review/feature.reviewstep 2
# Un reviewstep numérico es una sesión 0.10: se rechaza, no se opera.
: >"$W/go.log"
git review status --porcelain >"$W/go.out" 2>"$W/go.err"; gorc=$?
legacy='error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review abort'
if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ "$(cat "$W/go.err")" = "$legacy" ] && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-34s %s\n' "step reviewstep numerico" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-34s rc=%s log=%s\n' "step reviewstep numerico" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi
git review abort >/dev/null 2>&1
git review compare --step main feature >/dev/null 2>&1
check "compare --step" go
git review abort >/dev/null 2>&1
git review compare main feature >/dev/null 2>&1; check "compare" go
git review abort >/dev/null 2>&1
git switch --quiet main; check "fuera de una review" go
git switch --quiet --detach main; check "fuera de una review, HEAD separado" go
git switch --quiet --orphan vacia; check "fuera de una review, rama sin commits" go
git switch --quiet -f main
git switch --quiet -c review/feature main; check "review/* sin commits propios ni metadatos" go
git switch --quiet main; git branch -q -D review/feature
mkdir -p "$W/fuera"; cd "$W/fuera" && check "fuera de un repo" go; cd "$W/r" || exit 1

# status humano y --why, fuera del paso numérico. El oráculo es el shell.
check_args() { # check_args <nombre> <esperado> <args...>
	local name=$1 want=$2; shift 2
	: >"$W/go.log"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" && [ "$got" = "$want" ]; then
		printf 'ok    %-34s %s (%s líneas)\n' "$name" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-34s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -20
		diff "$W/sh.err" "$W/go.err" | head -10
	fi
}

repo "$W/r" 1
git review start --offline feature >/dev/null 2>&1
check_args "humano walk" go status
check_args "why de una entrada" go status --why src/f1.txt
check_args "why de una ruta ausente" go status --why no/such.txt
git review abort >/dev/null 2>&1
git review start --offline --step feature >/dev/null 2>&1
check_args "humano step" go status
git review abort >/dev/null 2>&1
check_args "humano fuera de una review" go status
check_args "ayuda" go status -h

echo "fallas: $fails"
[ "$fails" -eq 0 ]
