#!/usr/bin/env bash
# Carrera de custodia de finish. La falla entra por un git falso en la segunda
# lectura de config, que es la relectura con el lock ya tomado, antes de
# registrar el undo. Se llama a bin/git-review con sh: `git review` antepondría
# su exec-path al PATH y saltearía el git falso.
# Uso: race-finish.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
set -u
case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*)
	# Go lanza git con CreateProcess, que no ejecuta un git falso escrito en sh.
	echo "race-finish.sh corre sólo en Linux (en Windows Go no ve el git falso)" >&2; exit 2 ;;
esac
BIN=$1 W=$2
# Ruta POSIX: en Git Bash, un C:/... partiría el PATH (':' separa entradas).
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config" XDG_STATE_HOME="$W/state"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
R=$W/r fails=0 real_git=$(command -v git)

mkdir "$W/shim"
cat >"$W/shim/git" <<'EOF'
#!/bin/sh
# Aplica RACE_FAULT justo antes de la segunda lectura con config --null.
case " $* " in
*' config '*'--null'*)
	n=$(($(cat "$RACE_COUNT" 2>/dev/null || echo 0) + 1)); echo "$n" >"$RACE_COUNT"
	if [ "$n" -eq 2 ]; then
		src=$(cat "$RACE_SRC")
		case "$RACE_FAULT" in
		owner) "$RACE_GIT" config "branch.$src.reviewcommentsowner" /different/gitdir ;;
		meta) "$RACE_GIT" config "branch.$src.reviewnote" otra ;;
		readfail) echo hit >"$RACE_HIT"; exit 7 ;;
		esac
		echo hit >"$RACE_HIT"
	fi
	;;
esac
exec "$RACE_GIT" "$@"
EOF
chmod +x "$W/shim/git"

# case <falla> <rc esperado> <prefijo de stderr> <se queda en la review: 1|0>
# finish no borra review/<src> ni la sesión. Si la metadata cambió, Go suelta
# el lock y el shell termina: HEAD queda en review-fixes/<src>.
case_() {
	local fault=$1 want_rc=$2 want_err=$3 stay=$4
	cd "$W" && rm -rf "$R" && repo "$R" 1
	git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó"; exit 1; }
	git review comments add --document local --text 'Prosa privada.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
	local gd sess
	gd=$(git rev-parse --absolute-git-dir)
	sess=$(git config branch.review/feature.reviewcommentssession)
	printf '%s\n' review/feature >"$W/src"
	rm -f "$W/count" "$W/hit"; : >"$W/go.log"
	PATH="$W/shim:$PATH" RACE_GIT=$real_git RACE_COUNT=$W/count RACE_HIT=$W/hit RACE_FAULT=$fault \
		RACE_SRC=$W/src sh "$BIN/git-review" finish >"$W/out" 2>"$W/err"
	local rc=$? err branch log
	err=$(cat "$W/err")
	branch=$(git branch --show-current)
	log=$(cat "$W/go.log")
	local want_branch=review-fixes/feature log_ok=0
	[ "$stay" = 1 ] && want_branch=review/feature
	if [ "$stay" = 1 ] && [ "${log#go-error:}" != "$log" ]; then log_ok=1; fi
	if [ "$stay" != 1 ] && [ "${log#fallback:}" != "$log" ]; then log_ok=1; fi
	local sess_ok=1 fixes_ok=1
	[ -d "$gd/review-comments/sessions/$sess" ] || sess_ok=0
	git show-ref --verify --quiet refs/heads/review/feature || sess_ok=0
	if [ "$stay" = 1 ]; then
		if git show-ref --verify --quiet refs/heads/review-fixes/feature; then fixes_ok=0; fi
	else
		git show-ref --verify --quiet refs/heads/review-fixes/feature || fixes_ok=0
	fi
	if [ "$rc" = "$want_rc" ] && { [ "${err#"$want_err"}" != "$err" ] || [ -z "$want_err" ]; } &&
		[ "$branch" = "$want_branch" ] && [ "$sess_ok" = 1 ] && [ "$fixes_ok" = 1 ] && [ -f "$W/hit" ] &&
		[ -z "$(find "$gd/review-comments" -name '*.lock')" ] && [ "$log_ok" = 1 ]; then
		printf 'ok    %-12s rc=%s %s | %s\n' "$fault" "$rc" "$log" "$err"
	else
		fails=$((fails + 1))
		printf 'FALLA %-12s rc=%s (esperado %s) rama=%s sesion=%s fixes=%s hit=%s log=%s\n%s\n' "$fault" "$rc" "$want_rc" \
			"$branch" "$sess_ok" "$fixes_ok" "$([ -f "$W/hit" ] && echo sí || echo no)" "$log" "$err"
	fi
}

case_ owner 1 'error: comments session belongs to another gitdir' 1
case_ readfail 1 'error: could not read review metadata' 1
# Otra metadata de la review: Go suelta el lock y el shell termina el finish.
case_ meta 0 '' 0
echo "fallas: $fails"
[ "$fails" -eq 0 ]
