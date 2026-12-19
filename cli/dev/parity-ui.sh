#!/usr/bin/env bash
# Compara `git review ui` del shell y de Go: salida, código y el camino del log.
# Uso: parity-ui.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# El programa de prueba imprime sus argumentos y sale con un código fijo.
# uname y brew se falsean en el PATH, como las pruebas de Bats.
# En Docker: apk add bash, y correrlo con bash. El shell se fuerza con
# GIT_REVIEW_GO_INNER=1.
set -u
BIN=$1 W=$2
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)

# Sin un git-review-ui que ya estuviera en el PATH del host.
stripped=""
oldifs=$IFS
IFS=:
for d in $PATH; do
	if [ -n "$d" ] && [ ! -e "$d/git-review-ui" ] && [ ! -e "$d/git-review-ui.exe" ]; then
		stripped="$stripped:$d"
	fi
done
IFS=$oldifs
PATH="${stripped#:}"
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
unset GIT_REVIEW_UI GIT_REVIEW_WITH_UI
fails=0
BASEPATH=$PATH

# path_without <nombre>: PATH actual sin los directorios que contienen ese archivo.
path_without() {
	local name=$1 result="" oldifs=$IFS d
	IFS=:
	for d in $PATH; do
		if [ -n "$d" ] && [ ! -e "$d/$name" ] && [ ! -e "$d/$name.exe" ]; then
			result="$result:$d"
		fi
	done
	IFS=$oldifs
	printf '%s\n' "${result#:}"
}

# run <nombre> <esperado: go|fallback|shell> <args...>
run() {
	local name=$1 want=$2
	shift 2
	: >"$W/go.log"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"
	local shrc=$?
	git review "$@" >"$W/go.out" 2>"$W/go.err"
	local gorc=$?
	local got
	got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" && [ "$got" = "$want" ]; then
		printf 'ok    %-44s rc=%s %s\n' "$name" "$gorc" "$(cat "$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -30
		diff "$W/sh.err" "$W/go.err" | head -20
	fi
}

cat >"$W/fake-ui" <<'EOF'
#!/bin/sh
for a in "$@"; do
	printf '%s\n' "$a"
done
exit 7
EOF
chmod +x "$W/fake-ui"

mkdir -p "$W/pathbin"
cat >"$W/pathbin/git-review-ui" <<'EOF'
#!/bin/sh
printf '%s\n' path
for a in "$@"; do
	printf '%s\n' "$a"
done
exit 9
EOF
chmod +x "$W/pathbin/git-review-ui"

export GIT_REVIEW_UI="$W/fake-ui"
run "ui por GIT_REVIEW_UI" go ui
run "ui argumentos con espacio" go ui "a b" "c d" --flag
run "ui --help se reenvía" go ui --help
export PATH="$W/pathbin:$BASEPATH"
run "GIT_REVIEW_UI gana al PATH" go ui uno
unset GIT_REVIEW_UI
run "ui en el PATH" go ui one "two three"

export PATH="$BASEPATH"
unset GIT_REVIEW_UI
run "ui ausente" go ui
export GIT_REVIEW_WITH_UI=1
run "WITH_UI no es una ruta" go ui
unset GIT_REVIEW_WITH_UI
run "ui -h" go ui -h
run "ui --h" go ui --h
export GIT_REVIEW_UI="$W/fake-ui"
run "ui -h no ejecuta" go ui -h extra
unset GIT_REVIEW_UI

export GIT_REVIEW_UI="$W/no-such-ui"
run "ui que no existe" fallback ui
unset GIT_REVIEW_UI

# Pistas de instalación: uname y brew en el PATH, como tests/ui.bats.
mock() {
	mkdir -p "$W/mockbin"
	rm -f "$W/mockbin/uname" "$W/mockbin/brew"
	printf '%s\n' '#!/bin/sh' "echo $1" >"$W/mockbin/uname"
	chmod +x "$W/mockbin/uname"
	export PATH="$W/mockbin:$BASEPATH"
}

mock Darwin
run "pista Darwin" go ui
mock Linux
printf '%s\n' '#!/bin/sh' 'exit 0' >"$W/mockbin/brew"
chmod +x "$W/mockbin/brew"
run "pista Linux con brew" go ui
rm -f "$W/mockbin/brew"
export PATH="$W/mockbin:$(path_without brew)"
run "pista Linux sin brew" go ui
mock MINGW64_NT-10.0-19045
run "pista Windows" go ui
mock SunOS
run "pista SunOS" go ui
export PATH="$BASEPATH"

printf 'fallas: %s\n' "$fails"
exit "$fails"
