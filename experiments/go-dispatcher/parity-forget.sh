#!/usr/bin/env bash
# Compara `git review forget` del shell y de Go. --delta queda en Go; --saved
# y --draft, después de los rechazos compartidos, vuelven al shell antes de
# borrar (el log dice fallback).
# Uso: parity-forget.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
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
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
R=$W/r

state() {
	(
		cd "$R" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## config"; cat "$gd/config"
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
	) >"$1" 2>&1
}

run() {
	local name=$1 want=$2; shift 2
	local here_dir=$PWD
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-52s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-52s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -20
		diff "$W/sh.err" "$W/go.err" | head -10
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
}

tip() { git rev-parse main; }

bare() {
	cd "$W" || exit 1
	repo "$R" 0
}

mark() { # mark <clave> : valor = punta de main
	git config "$1" "$(tip)"
}

bare; run "nada que olvidar" go forget --delta feature
bare; mark reviewworkflow.feature.reviewed; run "una rama" go forget --delta feature
bare; mark reviewworkflow.feature.reviewed; run "con --" go forget --delta -- feature
bare; mark reviewworkflow.feature.reviewed; mark reviewworkflowlocal.feature.reviewed
run "remota y local" go forget --delta feature
bare; mark reviewworkflow.feature.reviewed; mark reviewworkflowlocal.other.reviewed
run "todas" go forget --delta --all
bare; mark reviewworkflowlocal.main.reviewed; run "stale, la rama sigue" go forget --delta --stale
bare; mark reviewworkflowlocal.main.reviewed; run "stale, dry-run, la rama sigue" go forget --delta --stale --dry-run
bare; mark reviewworkflowlocal.ghost.reviewed; run "stale local, la rama no está" go forget --delta --stale
bare; mark reviewworkflowlocal.ghost.reviewed; run "stale local, dry-run" go forget --delta --stale --dry-run
bare; mark reviewworkflowlocal.main.reviewed; mark reviewworkflowlocal.ghost.reviewed
run "stale, vieja y vigente" go forget --delta --stale
bare; mark reviewworkflowlocal.feature.reviewed; mark reviewworkflowlocal.main.reviewed
run "stale, local vigente" go forget --delta --stale

bare
mark reviewworkflow.feature/next.reviewed
mark 'reviewworkflow.a+b.reviewed'
mark reviewworkflowlocal.feature/next.reviewed
run "nombres con barra y más" go forget --delta --all
odd=$'caf\303\251'
bare; mark "reviewworkflow.$odd.reviewed"; run "nombre con acento" go forget --delta "$odd"
bare; mark 'reviewworkflow.foo..bar.reviewed'; run "nombre con puntos" go forget --delta 'foo..bar'
bare; mark reviewworkflow.feature/next.reviewed; run "una rama con barra" go forget --delta feature/next
bare; run "repetir el modo" go forget --delta --delta feature

bare
git init --quiet --bare "$W/origin.git"
git remote add origin "$W/origin.git"
git push --quiet origin main
mark reviewworkflow.main.reviewed
mark reviewworkflow.gone.reviewed
run "stale contra un remoto local" go forget --delta --stale
bare
git init --quiet --bare "$W/origin.git"
git remote add origin "$W/origin.git"
git push --quiet origin main
mark reviewworkflow.main.reviewed
run "stale remoto, nada viejo" go forget --delta --stale
bare
git init --quiet --bare "$W/origin.git"
git remote add origin "$W/origin.git"
git push --quiet origin main
mark reviewworkflow.main.reviewed
mark reviewworkflow.gone.reviewed
run "stale remoto, dry-run" go forget --delta --stale --dry-run
bare; mark reviewworkflow.feature.reviewed
run "remoto que no existe" go forget --delta --stale

bare; run "sin modo" go forget
bare; run "sin selector" go forget --delta
bare; run "all y stale" go forget --delta --all --stale
bare; run "dry-run sin stale" go forget --delta --dry-run feature
bare; run "dos modos" go forget --delta --saved
bare; run "dos argumentos" go forget --delta feature other
bare; run "opción desconocida" go forget --bogus
bare; run "ayuda" go forget -h
bare; run "saved sin destino" go forget --saved
bare; run "saved, no hay" fallback forget --saved feature
bare; run "saved y stale" go forget --saved --stale feature
bare; run "draft sin destino" go forget --draft
bare; run "draft, nombre inválido" go forget --draft ../notes
bare; run "draft, no hay" fallback forget --draft feature
bare; run "draft y all" go forget --draft feature --all
mkdir -p "$W/empty"; cd "$W/empty" && run "fuera de un repo" go forget --delta feature
cd "$W/empty" && run "ayuda fuera de un repo" go forget -h
cd "$W/empty" && run "saved fuera de un repo" go forget --saved feature

echo "fallas: $fails"
[ "$fails" -eq 0 ]
