#!/usr/bin/env bash
# Compara `git review forget` del shell y de Go. --delta, --saved y --draft
# quedan en Go. El estado incluye los borradores y los comentarios del gitdir:
# sin eso, borrar un archivo se vería igual de los dos lados.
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

norm_gen() { sed -E 's#(review-comments/results/[0-9a-f]{40,64}/)[0-9a-f]{40,64}#\1GEN#g'; }

state() {
	(
		cd "$R" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## refs"
		git for-each-ref --format='%(refname) %(objectname)' | while IFS= read -r line; do
			ref=${line%% *}
			oid=${line#* }
			case "$ref" in
			refs/worktree/review-*/comments/*)
				body=$(git cat-file -p "$oid" | sed -E 's/^(author|committer) (.*) [0-9]+ [+-][0-9]+$/\1 \2 DATE/')
				printf '%s %s\n' "$ref" "$(printf '%s\n' "$body" | git hash-object --stdin)"
				;;
			*) printf '%s\n' "$line" ;;
			esac
		done
		echo "## config"; cat "$gd/config"
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## gitdir"
		cd "$gd" && find review-comments review-walkthrough review-saved-walkthrough 2>/dev/null |
			while IFS= read -r f; do
				show=$(printf '%s' "$f" | norm_gen)
				if [ -f "$f" ]; then
					if printf '%s' "$f" | grep -Eq 'review-comments/results/[0-9a-f]{40,64}/current$'; then
						sum=$(sed -E 's/^[0-9a-f]{40,64}$/GEN/' "$f" | git hash-object --stdin)
					else
						sum=$(git hash-object --no-filters -- "$f")
					fi
					printf '%s %s\n' "$sum" "$show"
				else
					printf 'dir %s\n' "$show"
				fi
			done | LC_ALL=C sort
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
bare; run "saved, no hay" go forget --saved feature
bare; run "saved y stale" go forget --saved --stale feature
bare; run "draft sin destino" go forget --draft
bare; run "draft, nombre inválido" go forget --draft ../notes
bare; run "draft, no hay" go forget --draft feature
bare; run "draft y all" go forget --draft feature --all

# ── --saved ──────────────────────────────────────────────────────────────────
tip=$(git rev-parse feature)
base=$(git rev-parse main)
gd=$(git rev-parse --absolute-git-dir)

saved() { # saved <src> [local|compare]
	git branch "review-saved/$1" feature
	git config "branch.review-saved/$1.reviewsource" "$1"
	case "${2:-}" in
	local)
		git config "branch.review-saved/$1.reviewlocal" 1
		git config "reviewworkflowlocal.$1.reviewed" "$tip"
		;;
	compare)
		git config "branch.review-saved/$1.reviewreadonly" 1
		git config "reviewworkflow.$1.reviewed" "$tip"
		;;
	*)
		git config "reviewworkflow.$1.reviewed" "$tip"
		;;
	esac
	git config "branch.review-saved/$1.reviewprevreviewed" "$base"
	git update-ref "refs/review-saved-edits/$1/1" "$tip"
}

bare
saved feature
run "saved, vuelve el delta" go forget --saved feature

bare
saved feature
run "saved, dry-run" go forget --saved feature --dry-run

bare
saved feature
git switch --quiet review-saved/feature
run "saved, checked out" go forget --saved feature

bare
saved feature local
git config reviewworkflow.feature.reviewed "$tip"
run "saved, marcador local" go forget --saved feature

bare
saved feature compare
run "saved, compare no toca el delta" go forget --saved feature

bare
saved alpha
saved beta
run "saved, --all" go forget --saved --all

bare
run "saved, --all vacío" go forget --saved --all

bare
saved alpha
saved beta
git switch --quiet review-saved/alpha
run "saved, --all con una checked out" go forget --saved --all

bare
saved feature
mkdir -p "$gd/review-saved-walkthrough"
printf 'prosa de la pausa\n' >"$gd/review-saved-walkthrough/feature.md"
git update-ref refs/worktree/review-start/draft/feature "$base"
run "saved, se lleva el borrador" go forget --saved feature

bare
saved feature
mkdir -p "$gd/review-saved-walkthrough"
printf 'prosa de otro\n' >"$gd/review-saved-walkthrough/feature.md"
git config branch.review-saved/feature.reviewdraftfiled 0
run "saved, no presentado no borra el archivo" go forget --saved feature

bare
saved feature
sess=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
mkdir -p "$gd/review-comments/sessions/$sess"
printf 'session\t%s\ncontext\t\nowner_gitdir\t%s\ncustodian\t%s\nkind\treview\nfull_base\t%s\nlast_tip\t%s\n' \
	"$sess" "$gd" review-saved/feature "$base" "$tip" >"$gd/review-comments/sessions/$sess/manifest"
git config branch.review-saved/feature.reviewcommentssession "$sess"
git config branch.review-saved/feature.reviewcommentsowner "$gd"
run "saved, suelta la sesión de comentarios" go forget --saved feature

bare
saved feature compare
ctx=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
sess=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
mkdir -p "$gd/review-comments/sessions/$sess" "$gd/review-comments/contexts/$ctx"
printf 'session\t%s\ncontext\t%s\nowner_gitdir\t%s\ncustodian\t%s\nkind\tcompare\nfull_base\t%s\nlast_tip\t%s\n' \
	"$sess" "$ctx" "$gd" review-saved/feature "$base" "$tip" >"$gd/review-comments/sessions/$sess/manifest"
printf 'owner_gitdir\t%s\n' "$gd" >"$gd/review-comments/contexts/$ctx/manifest"
printf 'nota local\n' >"$gd/review-comments/sessions/$sess/local.md"
git config branch.review-saved/feature.reviewcommentssession "$sess"
git config branch.review-saved/feature.reviewcommentscontext "$ctx"
git config branch.review-saved/feature.reviewcommentsowner "$gd"
run "saved, compare publica las notas" go forget --saved feature

bare
saved feature
run "saved, dry-run de una que no está" go forget --saved ghost --dry-run
# la de arriba no está: ghost. La que sigue usa el mismo repo restaurado por run.

# ── --draft ──────────────────────────────────────────────────────────────────
draft_file() { # draft_file <src> <texto>
	gd=$(git rev-parse --absolute-git-dir)
	mkdir -p "$gd/review-walkthrough/$(dirname -- "$1")"
	printf '%s\n' "$2" >"$gd/review-walkthrough/$1.md"
}

spent() { # spent <src> : borrador completo contra la punta, con marca
	gd=$(git rev-parse --absolute-git-dir)
	mkdir -p "$gd/review-walkthrough/$(dirname -- "$1")"
	cat >"$gd/review-walkthrough/$1.md" <<EOF
<!-- git-review-range:
  tip $tip
  Generated with: git review walkthrough $1
-->

## 1. src/f1.txt
Listo.
EOF
	git config "reviewworkflow.$1.reviewed" "$tip"
}

bare
draft_file feature 'prosa'
git update-ref refs/worktree/review-start/draft/feature "$base"
run "draft, borra el archivo" go forget --draft feature

bare
draft_file feature 'prosa'
run "draft, dry-run" go forget --draft feature --dry-run

bare
draft_file feature 'prosa'
git branch review/feature feature
git config branch.review/feature.reviewmode walk
git config branch.review/feature.reviewdraft feature
run "draft, avisa que una review lo lee" go forget --draft feature

bare
draft_file feature 'prosa'
git branch review/feature feature
git config branch.review/feature.reviewmode whole
git config branch.review/feature.reviewdraft feature
run "draft, una review whole no lo protege" go forget --draft feature

bare
draft_file feature 'uno'
draft_file other 'dos'
mkdir -p "$gd/review-walkthrough/.names/topic"
printf 'tres\n' >"$gd/review-walkthrough/.names/topic/.draft.md"
run "draft, --all" go forget --draft --all

bare
run "draft, --all vacío" go forget --draft --all

bare
draft_file other 'activo'
mkdir -p "$gd/review-saved-walkthrough"
printf 'archivado\n' >"$gd/review-saved-walkthrough/feature.md"
git branch review-saved/feature feature
git config branch.review-saved/feature.reviewsource feature
git config branch.review-saved/feature.reviewdraftfiled 1
run "draft, --all deja el pinado" go forget --draft --all

bare
mkdir -p "$gd/review-saved-walkthrough/feature"
printf 'huerfano\n' >"$gd/review-saved-walkthrough/feature/next.md"
git update-ref refs/worktree/review-start/draft/feature/next "$base"
run "draft, --all barre el archivado sin dueño" go forget --draft --all

bare
mkdir -p "$gd/review-saved-walkthrough"
printf 'archivado\n' >"$gd/review-saved-walkthrough/feature.md"
run "draft, --all dry-run del huerfano" go forget --draft --all --dry-run

bare
spent feature
draft_file other 'todavia no'
run "draft, --reviewed" go forget --draft --reviewed

bare
spent feature
run "draft, --reviewed dry-run" go forget --draft --reviewed --dry-run

bare
draft_file other 'fresco'
run "draft, --reviewed ninguno" go forget --draft --reviewed

bare
run "draft, --reviewed sin archivos" go forget --draft --reviewed

bare
spent feature
git branch review/feature feature
git config branch.review/feature.reviewmode walk
git config branch.review/feature.reviewsource feature
run "draft, --reviewed saltea al que está en lectura" go forget --draft --reviewed

bare
spent feature
git branch review/feature feature
git config branch.review/feature.reviewmode whole
git config branch.review/feature.reviewdraft feature
run "draft, --reviewed borra aunque whole lo nombre" go forget --draft --reviewed

bare
mkdir -p "$gd/review-walkthrough/compare"
cmp=cccccccccccccccccccccccccccccccccccccccc
printf 'compare/%s\n' "$cmp" >"$W/cmpname"
# el borrador de una comparación vive bajo compare/<oid>
mkdir -p "$gd/review-walkthrough/compare"
printf 'notas\n' >"$gd/review-walkthrough/compare/$cmp.md"
git update-ref "refs/worktree/review-compare/draft/$cmp" "$base"
run "draft, compare suelta su ref" go forget --draft "compare/$cmp"

mkdir -p "$W/empty"; cd "$W/empty" && run "fuera de un repo" go forget --delta feature
cd "$W/empty" && run "ayuda fuera de un repo" go forget -h
cd "$W/empty" && run "saved fuera de un repo" go forget --saved feature

echo "fallas: $fails"
[ "$fails" -eq 0 ]
