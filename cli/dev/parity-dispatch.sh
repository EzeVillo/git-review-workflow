#!/usr/bin/env bash
# Compara el dispatcher: ayuda, versión, verbos inválidos, --expect-state
# (con la precedencia del shell) y la ayuda o un argumento inválido de cada
# verbo. El oráculo es el shell de v0.11.0. Las líneas del verbo workspace y
# de start/compare --workspace se quitan de la ayuda antes de comparar: esa
# superficie se retiró y no se compara byte a byte.
# Uso: parity-dispatch.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
# En Docker: apk add bash findutils, y correrlo con bash.
set -u
BIN=$1 W=$2
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)
# Sin un git-review-ui del host: `ui` sin programa tiene que coincidir.
stripped=""
oldifs=$IFS
IFS=:
for d in $PATH; do
	if [ -n "$d" ] && [ ! -e "$d/git-review-ui" ] && [ ! -e "$d/git-review-ui.exe" ]; then
		stripped="$stripped:$d"
	fi
done
IFS=$oldifs
export PATH="$BIN:${stripped#:}" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config" XDG_STATE_HOME="$W/state"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
TOK=0123456789012345678901234567890123456789
BAD=ffffffffffffffffffffffffffffffffffffffff

# La ayuda del oráculo todavía nombra workspace. Go ya no.
norm() {
	sed -E \
		-e '/^  git review workspace <command>$/d' \
		-e '/^                     read pinned revisions and stage changes in separate directories$/d' \
		-e '/--workspace <dir>/d' \
		-e '/^[[:space:]]*diff and --step$/d' "$1"
}

# run <nombre> <esperado: go|shell> <args...>
# «shell» es log vacío: Go salió antes de anotar (el guard, sin ejecutar el verbo).
run() {
	local name=$1 want=$2; shift 2
	: >"$W/go.log"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	norm "$W/sh.out" >"$W/sh.norm"; norm "$W/go.out" >"$W/go.norm"
	norm "$W/sh.err" >"$W/sh.errn"; norm "$W/go.err" >"$W/go.errn"
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.norm" "$W/go.norm" && cmp -s "$W/sh.errn" "$W/go.errn" && [ "$got" = "$want" ]; then
		printf 'ok    %-44s rc=%s %s\n' "$name" "$gorc" "$(cat "$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.norm" "$W/go.norm" | head -20
		diff "$W/sh.errn" "$W/go.errn" | head -20
	fi
}

# gone <nombre> <stderr exacto, una línea> <args...>: sólo Go. El shell de
# v0.11.0 todavía acepta el verbo o la opción.
gone() {
	local name=$1 err=$2; shift 2
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ "$(cat "$W/go.err")" = "$err" ] && grep -q '^go' "$W/go.log"; then
		printf 'ok    %-44s %s\n' "$name" "$(cat "$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc=%s log=%s\n' "$name" "$gorc" "$(cat "$W/go.log")"
		printf 'esperado: %s\n' "$err"
		cat "$W/go.err"
	fi
}

repo "$W/r" 0
cd "$W/r" || exit 1

run "sin argumentos" go
run "ayuda -h" go -h
run "ayuda --h" go --h
run "version -V" go -V
run "version --version" go --version
run "verbo inexistente" go nosuch
run "verbo con barra" go ../x
run "verbo con punto" go .hidden

run "expect sin token" go --expect-state
run "expect sin comando" go --expect-state "$TOK"
run "expect token corto" go --expect-state zz status
run "expect token no hex" go --expect-state gggggggggggggggggggggggggggggggggggggggg status
run "expect y -h no es ayuda" go --expect-state "$TOK" -h
run "expect y --version no es version" go --expect-state "$TOK" --version
run "expect y verbo inexistente" go --expect-state "$TOK" nosuch

# Fuera de review/* el guard corre antes que el verbo, salvo los especiales.
run "expect fuera, status" shell --expect-state "$TOK" status
run "expect fuera, save -h" shell --expect-state "$TOK" save -h
run "expect fuera, finish" shell --expect-state "$TOK" finish
run "expect fuera, next -h" go --expect-state "$TOK" next -h

for v in start compare walkthrough comments next prev config status list preview finish save continue abort clean forget ui; do
	run "ayuda $v" go "$v" -h
done
run "start opción desconocida" go start --bogus
run "compare opción desconocida" go compare --bogus
run "walkthrough opción desconocida" go walkthrough --bogus
run "comments comando desconocido" go comments nosuch
run "next argumento" go next --bogus
run "prev argumento" go prev --bogus
run "config opción desconocida" go config --bogus
run "status argumento" go status --bogus
run "list argumento" go list --bogus
run "preview argumento" go preview --bogus
run "finish opción desconocida" go finish --bogus
run "save argumento" go save --bogus
run "continue opción desconocida" go continue --bogus
run "abort argumento" go abort --bogus
run "clean opción desconocida" go clean --bogus
run "forget opción desconocida" go forget --bogus
run "ui sin programa" go ui

git review start --offline feature >/dev/null 2>&1 || { echo "start falló"; exit 1; }
guard=$(git review status --porcelain 2>/dev/null | sed -n 's/^guard\t//p')
[ -n "$guard" ] || { echo "no hay guard"; exit 1; }
run "expect coincide, status" go --expect-state "$guard" status --porcelain
run "expect no coincide, status" shell --expect-state "$BAD" status
run "expect no coincide, next -h" go --expect-state "$BAD" next -h
run "expect no coincide, save -h" shell --expect-state "$BAD" save -h
run "expect coincide, save -h" go --expect-state "$guard" save -h
run "expect no coincide, finish -h" shell --expect-state "$BAD" finish -h
run "expect coincide, finish -h" go --expect-state "$guard" finish -h
git review abort >/dev/null 2>&1 || true

notcmd="error: 'workspace' is not a git review command. See 'git review -h'."
gone "workspace" "$notcmd" workspace
gone "workspace open" "$notcmd" workspace open "$W/should-not"
gone "expect workspace" "$notcmd" --expect-state "$TOK" workspace

# La opción no consume el directorio: el mensaje es el de opción desconocida
# y el directorio no se crea.
: >"$W/go.log"
git review start --workspace "$W/should-not" feature >"$W/go.out" 2>"$W/go.err"; gorc=$?
if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ ! -e "$W/should-not" ] &&
	grep -q '^error: unknown option --workspace$' "$W/go.err" && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "start --workspace" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s log=%s\n' "start --workspace" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi
: >"$W/go.log"
git review compare --workspace "$W/should-not" main feature >"$W/go.out" 2>"$W/go.err"; gorc=$?
if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ ! -e "$W/should-not" ] &&
	grep -q '^error: unknown option --workspace$' "$W/go.err" && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "compare --workspace" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s log=%s\n' "compare --workspace" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi
# El directorio siguiente no se interpreta como valor de la opción.
: >"$W/go.log"
git review start --workspace --offline feature >"$W/go.out" 2>"$W/go.err"; gorc=$?
if [ "$gorc" = 1 ] && grep -q '^error: unknown option --workspace$' "$W/go.err" &&
	! grep -q 'unknown option --offline' "$W/go.err" && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "start --workspace no consume" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s log=%s\n' "start --workspace no consume" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi

echo "fallas: $fails"
[ "$fails" -eq 0 ]
