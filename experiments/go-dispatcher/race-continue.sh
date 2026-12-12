#!/usr/bin/env bash
# Repite en Go las carreras de custodia de continue, el inverso de race-save.sh.
# La review se guarda primero (el custodio queda en review-saved/<src>) y la
# falla entra por un git falso en la segunda lectura de config, que es la
# relectura de custodia de continue, ya con el candidato escrito. Se llama a
# bin/git-review con sh: `git review` antepondría su exec-path al PATH y
# saltearía el git falso.
# Uso: race-continue.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
set -u
case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*)
	# Go lanza git con CreateProcess, que no ejecuta un git falso escrito en sh.
	echo "race-continue.sh corre sólo en Linux (en Windows Go no ve el git falso)" >&2; exit 2 ;;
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
other=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb

mkdir "$W/shim"
cat >"$W/shim/git" <<'EOF'
#!/bin/sh
# Aplica RACE_FAULT justo antes de la segunda lectura con config --null.
case " $* " in
*' config '*'--null'*)
	n=$(($(cat "$RACE_COUNT" 2>/dev/null || echo 0) + 1)); echo "$n" >"$RACE_COUNT"
	if [ "$n" -eq 2 ]; then
		src=$(cat "$RACE_SRC") dst=$(cat "$RACE_DST")
		case "$RACE_FAULT" in
		owner) "$RACE_GIT" config "branch.$src.reviewcommentsowner" /different/gitdir ;;
		destination) "$RACE_GIT" config "branch.$dst.reviewcommentssession" "$RACE_OTHER" ;;
		session) "$RACE_GIT" config "branch.$src.reviewcommentssession" "$RACE_OTHER" ;;
		bytes) printf 'external_change\tpreserved\n' >>"$RACE_MANIFEST" ;;
		meta) "$RACE_GIT" config "branch.$src.reviewnote" otra ;;
		readfail) echo hit >"$RACE_HIT"; exit 7 ;;
		esac
		[ "$RACE_FAULT" = config ] || echo hit >"$RACE_HIT"
	fi
	;;
esac
# config: falla la escritura del dueño en el destino, como en save.
if [ "$RACE_FAULT" = config ] && [ "$#" -eq 4 ] && [ "$1 $2" = 'config --local' ] &&
	[ "$3" = "branch.$(cat "$RACE_DST").reviewcommentsowner" ]; then
	echo hit >"$RACE_HIT"
	printf 'error: injected destination owner write failure\n' >&2
	exit 71
fi
exec "$RACE_GIT" "$@"
EOF
chmod +x "$W/shim/git"

# case <falla> <rc esperado> <prefijo de stderr esperado> <candidatos esperados>
case_() {
	local fault=$1 want_rc=$2 want_err=$3 want_cands=$4
	cd "$W" && rm -rf "$R" && repo "$R" 1
	git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó"; exit 1; }
	git review comments add --document local --text 'Prosa privada.' >/dev/null 2>&1 || { echo "comments add falló"; exit 1; }
	GIT_REVIEW_GO_INNER=1 git review save >/dev/null 2>&1 || { echo "save falló"; exit 1; }
	# El branch -D de save no borra la config: el destino sigue con la sesión y
	# continue no la reescribiría. Se vacía para que la escritura sí ocurra.
	git config --unset branch.review/feature.reviewcommentscontext || true
	git config --unset branch.review/feature.reviewcommentssession || true
	git config --unset branch.review/feature.reviewcommentsowner || true
	local gd sess manifest back
	gd=$(git rev-parse --absolute-git-dir)
	back=$(git branch --show-current)
	sess=$(git config branch.review-saved/feature.reviewcommentssession)
	manifest=$gd/review-comments/sessions/$sess/manifest
	if [ "$fault" = session ]; then
		mkdir "$gd/review-comments/sessions/$other"
		awk -F '\t' -v o="$other" 'BEGIN {OFS="\t"} $1=="session" {$2=o} {print}' "$manifest" >"$gd/review-comments/sessions/$other/manifest"
		cp "$gd/review-comments/sessions/$sess/local.md" "$gd/review-comments/sessions/$other/local.md"
	fi
	printf '%s\n' review-saved/feature >"$W/src"
	printf '%s\n' review/feature >"$W/dst"
	rm -f "$W/count" "$W/hit"; : >"$W/go.log"
	PATH="$W/shim:$PATH" RACE_GIT=$real_git RACE_COUNT=$W/count RACE_HIT=$W/hit RACE_FAULT=$fault RACE_OTHER=$other \
		RACE_SRC=$W/src RACE_DST=$W/dst RACE_MANIFEST=$manifest sh "$BIN/git-review" continue >"$W/out" 2>"$W/err"
	local rc=$? err cands custodian
	err=$(cat "$W/err")
	cands=$(find "$(dirname "$manifest")" -name 'manifest.candidate.*' | wc -l)
	custodian=$(awk -F '\t' '$1=="custodian" {print $2}' "$manifest")
	local want_custodian=review-saved/feature
	[ "$want_rc" = 0 ] && want_custodian=review/feature
	if [ "$rc" = "$want_rc" ] && { [ "${err#"$want_err"}" != "$err" ] || [ -z "$want_err" ]; } && [ "$cands" = "$want_cands" ] &&
		[ "$custodian" = "$want_custodian" ] && [ -f "$W/hit" ] &&
		{ [ "$want_rc" = 0 ] || [ "$(git branch --show-current)" = "$back" ]; } &&
		{ [ "$want_rc" = 0 ] || git show-ref --verify --quiet refs/heads/review-saved/feature; } &&
		{ [ "$want_rc" = 0 ] || ! git show-ref --verify --quiet refs/heads/review/feature; } &&
		{ [ "$want_rc" != 0 ] || [ "$(git branch --show-current)" = review/feature ]; } &&
		[ -z "$(find "$gd/review-comments" -name '*.lock' -o -name 'manifest.rollback.*')" ]; then
		printf 'ok    %-12s rc=%s %s | %s\n' "$fault" "$rc" "$(cat "$W/go.log")" "$err"
	else
		fails=$((fails + 1))
		printf 'FALLA %-12s rc=%s (esperado %s) candidatos=%s custodio=%s rama=%s hit=%s log=%s\n%s\n' "$fault" "$rc" "$want_rc" \
			"$cands" "$custodian" "$(git branch --show-current)" "$([ -f "$W/hit" ] && echo sí || echo no)" "$(cat "$W/go.log")" "$err"
	fi
}

case_ owner 1 'error: comments session belongs to another gitdir' 1
case_ destination 1 'error: another comments session owns the destination' 1
case_ session 1 'error: comments session changed; candidate preserved at ' 1
case_ bytes 1 'error: comments document is stale; candidate preserved at ' 1
case_ config 1 'error: injected destination owner write failure' 1
case_ readfail 1 'error: could not read review metadata' 1
# Otra metadata de la review: Go deshace el candidato y el shell retoma.
case_ meta 0 '' 0
echo "fallas: $fails"
[ "$fails" -eq 0 ]
