#!/usr/bin/env bash
# Compara `git review comments add` del shell y de Go: stdout, stderr, código
# y el estado del repo, con los archivos de comentarios del gitdir byte por
# byte (documentos, contextos, manifests, locks).
# Uso: parity-comments-add.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# Por caso: copia el repo, corre el shell (GIT_REVIEW_GO_INNER=1) y registra;
# restaura la copia en la misma ruta, corre Go y compara. Cuando el caso crea
# el contexto y la sesión (el primer comentario), sus ids son al azar y el
# manifest lleva la hora: se normalizan, y también los tokens que dependen de
# ellos (revisiones y guards) en la salida, por orden de aparición. En esos
# casos se exige además que la respuesta --porcelain de Go sea la que el shell
# da después con `comments status --porcelain` y `status --porcelain`. Los
# casos sobre una sesión ya creada se comparan sin normalizar nada.
#
# En Docker: apk add bash findutils, y correrlo con bash.
set -u
BIN=$1 W=$2
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
R=$W/r

ids() { # ids: sesión y contexto de la config del repo actual
	sid=$(git -C "$R" config --get-regexp 'reviewcommentssession$' 2>/dev/null | awk 'NR==1 { print $2 }' || true)
	cid=$(git -C "$R" config --get-regexp 'reviewcommentscontext$' 2>/dev/null | awk 'NR==1 { print $2 }' || true)
}

# filt <archivo>: con norm=1, los ids nuevos y la hora de created normalizados.
filt() {
	local expr=(-e '')
	if [ "$norm" = 1 ]; then
		[ -n "$sid" ] && expr+=(-e "s/$sid/SESSION/g")
		[ -n "$cid" ] && expr+=(-e "s/$cid/CONTEXT/g")
		expr+=(-e $'s/^created\t.*/created\tTIME/')
	fi
	sed "${expr[@]}" "$1"
}

state() { # state <archivo>
	ids
	(
		cd "$R" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		echo "## refs"; git for-each-ref --format='%(refname) %(objectname)'
		echo "## config"; filt "$gd/config"
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
		done
		echo "## gitdir"
		# Ruta primero y orden después de normalizar: el id al azar no ordena.
		cd "$gd" && find review-comments 2>/dev/null | while IFS= read -r f; do
			show=$f
			if [ "$norm" = 1 ]; then
				[ -n "$sid" ] && show=${show//$sid/SESSION}
				[ -n "$cid" ] && show=${show//$cid/CONTEXT}
			fi
			if [ -L "$f" ]; then
				printf '%s link\n' "$show"
			elif [ -f "$f" ]; then
				printf '%s %s\n' "$show" "$(filt "$f" | git hash-object --stdin)"
			else
				printf '%s dir\n' "$show"
			fi
		done | LC_ALL=C sort
		echo "## restos"; find "$gd" -maxdepth 1 \( -name '*.lock' -o -name '*.tmp.*' \) -printf '%f\n' | LC_ALL=C sort
	) >"$1" 2>&1
}

# norm_out <archivo>: con norm=1, ids de esta corrida y luego cada otro hex de
# 40 o 64 que no es un objeto del repo, numerado por orden de aparición.
norm_out() {
	if [ "$norm" != 1 ]; then cat "$1"; return; fi
	local known
	known=$(git -C "$R" rev-list --all --objects | cut -d' ' -f1 | tr '\n' ' ')
	filt "$1" | awk -v known=" $known " '
		{
			out = ""; s = $0
			while (match(s, /[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]+/)) {
				tok = substr(s, RSTART, RLENGTH)
				if ((RLENGTH == 40 || RLENGTH == 64) && index(known, " " tok " ") == 0) {
					if (!(tok in map)) map[tok] = "TOKEN" (++n)
					tok = map[tok]
				}
				out = out substr(s, 1, RSTART - 1) tok; s = substr(s, RSTART + RLENGTH)
			}
			print out s
		}'
}

# self_check: la respuesta de Go tiene que ser la del shell ya con lo escrito.
self_check() {
	[ -s "$W/go.out" ] || return 0
	head -1 "$W/go.out" | grep -q '^comments-add-result	' || return 0
	local after body
	after=$(head -1 "$W/go.out" | cut -f4)
	(cd "$R" && GIT_REVIEW_GO_INNER=1 git review comments status --porcelain) >"$W/check.out" 2>&1 || return 1
	sed '1d;$d' "$W/go.out" | cmp -s - "$W/check.out" || { echo "  respuesta != comments status:"; diff <(sed '1d;$d' "$W/go.out") "$W/check.out" | head; return 1; }
	body=$( (cd "$R" && GIT_REVIEW_GO_INNER=1 git review status --porcelain) | awk -F'\t' '$1 == "guard" { print $2 }')
	[ "$after" = "$body" ] || { echo "  guard posterior $after != status $body"; return 1; }
}

# run <nombre> <esperado: go|fallback|shell|go-error> [-in <archivo>] <args...>
run() {
	local name=$1 want=$2; shift 2
	local input=/dev/null
	if [ "${1:-}" = -in ]; then input=$2; shift 2; fi
	local here_dir=$PWD got ok=1
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	ids; local sid0=$sid
	GIT_REVIEW_GO_INNER=1 git review "$@" <"$input" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	ids
	norm=0; [ "$sid" != "$sid0" ] && norm=1
	state "$W/sh.state"; norm_out "$W/sh.out" >"$W/sh.norm"; filt "$W/sh.err" >"$W/sh.errn"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	: >"$W/go.log"
	git review "$@" <"$input" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"; norm_out "$W/go.out" >"$W/go.norm"; filt "$W/go.err" >"$W/go.errn"
	got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$norm" = 1 ] && ! self_check; then ok=0; fi
	if [ "$ok" = 1 ] && [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.norm" "$W/go.norm" && cmp -s "$W/sh.errn" "$W/go.errn" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-48s rc=%s %s%s\n' "$name" "$gorc" "$(tr '\n' ' ' <"$W/go.log")" "$([ "$norm" = 1 ] && echo '(ids normalizados)')"
	else
		fails=$((fails + 1))
		printf 'FALLA %-48s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(tr '\n' ' ' <"$W/go.log")" "$want"
		diff "$W/sh.norm" "$W/go.norm" | head -30
		diff "$W/sh.errn" "$W/go.errn" | head -15
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
	# El caso siguiente parte del mismo repo de entrada.
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
}

# setup: una review offline de feature, y opcionalmente un primer comentario
# del shell para que la sesión ya exista.
review() { # review [extra de start...]
	repo "$R" 0
	git review start --offline "$@" feature >/dev/null 2>&1 || { echo "start falló"; exit 1; }
}
seeded() { # una review con un comentario local y uno compartido ya escritos
	review "$@"
	GIT_REVIEW_GO_INNER=1 git review comments add --document local --text 'primero' >/dev/null || exit 1
	GIT_REVIEW_GO_INNER=1 git review comments add --document shared --text 'compartido' >/dev/null || exit 1
}
guard() { GIT_REVIEW_GO_INNER=1 git review comments status --porcelain | awk -F'\t' '$1 == "comments-guard" { print $2 }'; }
revision() { # revision <local|shared>
	GIT_REVIEW_GO_INNER=1 git review comments status --porcelain |
		awk -F'\t' -v d="/$1.md" '$1 == "comments-document" && substr($2, length($2) - length(d) + 1) == d { print $3 }'
}

printf 'texto por stdin\n' >"$W/in.txt"
printf 'varias\nlíneas con acento: café\n\ny una vacía\n' >"$W/multi.txt"
printf 'sin salto final' >"$W/nolf.txt"
printf '  \n\t\n' >"$W/blank.txt"
printf 'raro\000nul\n' >"$W/nul.txt"
printf 'malo \377\376\n' >"$W/latin.txt"
printf 'crlf\r\nfinal\r\n' >"$W/crlf.txt"
printf 'doble\r\r\nfinal\n' >"$W/crcr.txt"
printf '## 1. falso\n' >"$W/heading.txt"
printf '```\nabierto\n' >"$W/fence.txt"
printf 'abre <!-- y no cierra\n' >"$W/html.txt"
printf '```\n## 1. dentro de un fence\n```\n' >"$W/fenced.txt"

# ── primer comentario: crea contexto y sesión ────────────────────────────────
review
run "primero local --text" go comments add --document local --text 'hola'
run "primero local --stdin" go -in "$W/in.txt" comments add --document local --stdin
run "primero local --porcelain --text" go comments add --document local --text 'hola' --porcelain
run "primero local --stdin --porcelain" go -in "$W/multi.txt" comments add --document local --stdin --porcelain
run "primero shared --text" go comments add --document shared --text 'para todos'
run "primero shared --porcelain" go -in "$W/in.txt" comments add --document shared --stdin --porcelain
run "primero --new-context" go comments add --document local --new-context --text 'nuevo'
run "primero con ruta y líneas" go comments add --document local --path src/f1.txt --side head --start-line 1 --end-line 2 --text 'l'
run "primero --expect-document absent" go comments add --document local --expect-document absent --text 'x'
run "primero --expect-document otro" go comments add --document local --expect-document 0123456789012345678901234567890123456789 --text 'x'
g=$(guard)
run "primero --expect-context" go comments add --document local --expect-context "$g" --text 'x'
run "primero --expect-context viejo" go comments add --document local --expect-context 0123456789012345678901234567890123456789 --text 'x'
run "primero --context inexistente" go comments add --document local --context 0123456789012345678901234567890123456789 --text 'x'
run "primero --use-context inexistente" go comments add --document local --use-context 0123456789012345678901234567890123456789 --text 'x'
run "primero texto vacío" go comments add --document local --text ''
run "primero sólo blancos" go -in "$W/blank.txt" comments add --document local --stdin
run "primero hint, stdin vacío" go -in "$W/blank.txt" comments add --document local --stdin --porcelain --expect-context "$g"

# ── sobre una sesión ya creada: comparación exacta ───────────────────────────
seeded
g=$(guard)
rl=$(revision local)
rs=$(revision shared)
run "local --text" go comments add --document local --text 'otro'
run "local --stdin" go -in "$W/in.txt" comments add --document local --stdin
run "local --porcelain" go comments add --document local --text 'otro' --porcelain
run "local --stdin --porcelain" go -in "$W/multi.txt" comments add --document local --stdin --porcelain
run "shared --text" go comments add --document shared --text 'otro compartido'
run "shared --stdin --porcelain" go -in "$W/in.txt" comments add --document shared --stdin --porcelain
run "sin salto final" go -in "$W/nolf.txt" comments add --document local --stdin
run "CRLF" go -in "$W/crlf.txt" comments add --document local --stdin
run "fence cerrado con encabezado" go -in "$W/fenced.txt" comments add --document local --stdin
run "--context actual" go comments add --document local --context "$(git config branch.review/feature.reviewcommentscontext)" --text c
run "--use-context actual" go comments add --document local --use-context "$(git config branch.review/feature.reviewcommentscontext)" --text c
run "--context distinto" go comments add --document local --context 0123456789012345678901234567890123456789 --text c
run "--new-context con cambios" go comments add --document local --new-context --text c
run "--expect-context" go comments add --document local --expect-context "$g" --text c
run "--expect-context viejo" go comments add --document local --expect-context 0123456789012345678901234567890123456789 --text c
run "hint --stdin --porcelain" go -in "$W/in.txt" comments add --document local --stdin --porcelain --expect-context "$g"
run "hint viejo" go -in "$W/in.txt" comments add --document local --stdin --porcelain --expect-context 0123456789012345678901234567890123456789
run "--expect-document local" go comments add --document local --expect-document "$rl" --text c
run "--expect-document shared" go comments add --document shared --expect-document "$rs" --text c
run "--expect-document viejo" go comments add --document local --expect-document "$rs" --text c
run "--expect-document y --expect-context" go comments add --document local --expect-document "$rl" --expect-context "$g" --porcelain --text c

# ── ubicaciones ──────────────────────────────────────────────────────────────
run "ruta sin líneas" go comments add --document local --path src/f1.txt --text p
run "ruta lado head" go comments add --document local --path src/f1.txt --side head --text p
run "una línea head" go comments add --document local --path src/f1.txt --side head --start-line 2 --end-line 2 --text p
run "rango head" go comments add --document local --path src/f1.txt --side head --start-line 1 --end-line 2 --text p
run "rango base" go comments add --document local --path src/f1.txt --side base --start-line 1 --end-line 2 --text p
run "columnas" go comments add --document local --path src/f1.txt --side head --start-line 1 --end-line 2 --start-column 1 --end-column 3 --text p
run "columnas fin de línea" go comments add --document local --path src/f1.txt --side head --start-line 2 --end-line 2 --start-column 1 --end-column 8 --text p
run "columnas fuera" go comments add --document local --path src/f1.txt --side head --start-line 2 --end-line 2 --start-column 1 --end-column 9 --text p
run "columnas con acento" go comments add --document local --path 'docs/café.txt' --side head --start-line 1 --end-line 1 --start-column 4 --end-column 5 --text p
run "columnas con acento, fuera" go comments add --document local --path 'docs/café.txt' --side head --start-line 1 --end-line 1 --start-column 1 --end-column 7 --text p
run "ceros a la izquierda" go comments add --document local --path src/f1.txt --side head --start-line 01 --end-line 002 --text p
run "ruta con espacio" go comments add --document local --path 'docs/new 1.txt' --side head --start-line 1 --end-line 1 --text p
run "ruta con acento" go comments add --document local --path 'docs/café.txt' --text p
run "ruta sólo en base" go comments add --document local --path docs/f1.txt --side base --start-line 1 --end-line 1 --text p
run "línea fuera del blob" go comments add --document local --path src/f1.txt --side head --start-line 1 --end-line 3 --text p
run "ruta ausente" go comments add --document local --path no/esta.txt --text p
run "ruta ausente --unversioned" go comments add --document local --path no/esta.txt --unversioned --text p
run "lado sin ruta" go comments add --document local --side head --text p
run "líneas sin lado" go comments add --document local --path src/f1.txt --start-line 1 --end-line 1 --text p
mb=$(git config branch.review/feature.reviewbasecommit)
tip=$(git config branch.review/feature.reviewtip)
run "--base/--head" go comments add --document local --base "$mb" --head "$tip" --text p
run "--base/--head con ruta" go comments add --document local --base "$mb" --head "$tip" --path src/f2.txt --side base --start-line 1 --end-line 2 --text p
run "--base-path/--head-path" go comments add --document local --base-path src/f1.txt --head-path src/f1.txt --text p
run "--head-path con rango" go comments add --document local --head-path lib/f1.txt --side head --start-line 1 --end-line 2 --text p
run "--base-path codificado" go comments add --document local --base-path 'a%b>c' --text p
run "--unversioned con ruta" go comments add --document local --path src/f1.txt --unversioned --side head --start-line 1 --end-line 9 --text p

printf 'a\ncambiado en el trabajo\n' >src/f1.txt
run "archivo del trabajo distinto" go comments add --document local --path src/f1.txt --side head --start-line 1 --end-line 9 --text p
git checkout --quiet -- src/f1.txt
printf 'a\r\nchanged\r\n' >src/f2.txt
run "trabajo sólo con CRLF" go comments add --document local --path src/f2.txt --side head --start-line 1 --end-line 2 --text p
git checkout --quiet -- src/f2.txt

# ── errores de validación ────────────────────────────────────────────────────
run "opción repetida" go comments add --document local --document local --text x
run "--text y --stdin" go comments add --document local --text x --stdin
run "--context y --new-context" go comments add --document local --context "$g" --new-context --text x
run "--new-context y --use-context" go comments add --document local --new-context --use-context "$g" --text x
run "sin --document" go comments add --text x
run "--document raro" go comments add --document otro --text x
run "falta valor" go comments add --document local --text
run "valor vacío" go comments add --document local --path '' --text x
run "token inválido" go comments add --document local --context xyz --text x
run "argumento inesperado" go comments add --document local --text x extra
run "--base sin --head" go comments add --document local --base "$mb" --text x
run "inicio sin fin" go comments add --document local --path src/f1.txt --side head --start-line 1 --text x
run "lado inválido" go comments add --document local --path src/f1.txt --side left --text x
run "líneas no numéricas" go comments add --document local --path src/f1.txt --side head --start-line a --end-line 2 --text x
run "rango invertido" go comments add --document local --path src/f1.txt --side head --start-line 2 --end-line 1 --text x
run "línea cero" go comments add --document local --path src/f1.txt --side head --start-line 0 --end-line 1 --text x
run "columnas sin líneas" go comments add --document local --start-column 1 --end-column 2 --text x
run "columna sin fin" go comments add --document local --path src/f1.txt --side head --start-line 1 --end-line 1 --start-column 1 --text x
run "selección vacía" go comments add --document local --path src/f1.txt --side head --start-line 1 --end-line 1 --start-column 2 --end-column 2 --text x
run "referencia corta" go comments add --document local --base abc --head def --text x
run "referencia inexistente" go comments add --document local --base 0123456789012345678901234567890123456789 --head "$tip" --text x
run "ruta absoluta" go comments add --document local --path /src/f1.txt --text x
run "ruta con .." go comments add --document local --path src/../f1.txt --text x
run "ruta con tab" go comments add --document local --path $'src/f\t1' --text x
run "encabezado en el texto" go -in "$W/heading.txt" comments add --document local --stdin
run "fence abierto" go -in "$W/fence.txt" comments add --document local --stdin
run "HTML abierto" go -in "$W/html.txt" comments add --document local --stdin

# ── texto y argumentos con caracteres especiales ─────────────────────────────
run "texto con llaves" go comments add --document local --text 'ver main@{1} y HEAD@{u}'
run "texto con asterisco" go comments add --document local --text 'todo *.go y [ab]'
run "texto con comillas" go comments add --document local --text $'dijo "hola" y \'chau\''
run "texto con acentos" go comments add --document local --text 'acentuación ñandú'
run "texto con saltos" go comments add --document local --text $'uno\ndos\n\ntres'
run "texto con $ y backslash" go comments add --document local --text 'costo $HOME y \n literal'
run "ruta con asterisco" go comments add --document local --path 'src/*.txt' --text x
run "ruta con llaves" go comments add --document local --path 'src/f@{1}.txt' --text x

# ── documentos ya escritos a mano ────────────────────────────────────────────
seeded
ld=$(git rev-parse --absolute-git-dir)/review-comments/sessions/$(git config branch.review/feature.reviewcommentssession)/local.md
printf 'sin salto al final' >>"$ld"
run "documento sin LF final" go comments add --document local --text x
printf '\n## 007. a mano\n\ntexto\n' >>"$ld"
run "número con ceros" go comments add --document local --text x
printf '\n```\nabierto\n' >>"$ld"
run "documento con fence abierto" go comments add --document local --text x

seeded
ld=$(git rev-parse --absolute-git-dir)/review-comments/sessions/$(git config branch.review/feature.reviewcommentssession)/local.md
rm -f "$ld"
run "documento borrado" go comments add --document local --text x
: >"$ld"
run "documento vacío" go comments add --document local --text x
cm=${ld%/local.md}/manifest
cp "$cm" "$W/manifest.ok"
grep '^session' "$W/manifest.ok" >>"$cm"
run "custodia repetida" go comments add --document local --text x
cp "$W/manifest.ok" "$cm"; printf 'full_base\t%s\nfull_base\t%s\n' "$mb" "$tip" >>"$cm"
run "full_base repetido" go comments add --document local --text x
rm "$cm"
run "manifest ausente" go comments add --document local --text x
cp "$W/manifest.ok" "$cm"

# ── modos ────────────────────────────────────────────────────────────────────
review --step
run "step, primero" go comments add --document local --path src/f1.txt --side head --start-line 1 --end-line 2 --text s
GIT_REVIEW_GO_INNER=1 git review comments add --document local --text s >/dev/null || exit 1
run "step, general" go comments add --document local --text s
run "step, ruta fuera del commit" go comments add --document local --path docs/f1.txt --side head --start-line 1 --end-line 1 --text s
GIT_REVIEW_GO_INNER=1 git review next >/dev/null 2>&1 || true
run "step tras next" go comments add --document local --porcelain --text s

review --no-walk
run "no-walk" go comments add --document shared --text w --porcelain

repo "$R" 0
GIT_REVIEW_GO_INNER=1 git review compare main feature >/dev/null 2>&1 || { echo "compare falló"; exit 1; }
run "compare, primero local" go comments add --document local --text c
run "compare, shared" go comments add --document shared --text c
GIT_REVIEW_GO_INNER=1 git review comments add --document local --text c >/dev/null || exit 1
run "compare, segundo --porcelain" go comments add --document local --porcelain --text c

# ── semilla del tip: .review/comments.md en la rama ──────────────────────────
repo "$R" 0
git switch --quiet feature
mkdir -p .review
printf '# Comments\n\n## 1. General\n\nDel autor.\n' >.review/comments.md
git add -A && git commit --quiet -m seed
git switch --quiet main
git review start --offline feature >/dev/null 2>&1 || exit 1
run "semilla, primero shared" go comments add --document shared --text s
run "semilla, primero local" go comments add --document local --porcelain --text s

repo "$R" 0
git switch --quiet feature
mkdir -p .review
printf '# Comments\n\n<!-- git-review-comments v1\ncontext 1111111111111111111111111111111111111111\n-->\n\n## 1. General\n\nDel autor.\n' >.review/comments.md
git add -A && git commit --quiet -m seed
git switch --quiet main
git review start --offline feature >/dev/null 2>&1 || exit 1
run "marcador portable, primero" go comments add --document shared --porcelain --text s
# start ya eligió el contexto del marcador: --new-context crea otra sesión
# sin tocar la semilla (cm_seed sólo se calcula sin sesión).
run "marcador portable, --new-context" go comments add --document shared --new-context --text s

# ── fuera de una review ──────────────────────────────────────────────────────
repo "$R" 0
run "fuera de una review" go comments add --document local --text x
run "fuera, --expect-context" go comments add --document local --expect-context 0123456789012345678901234567890123456789 --text x
run "fuera, hint" go -in "$W/in.txt" comments add --document local --stdin --porcelain --expect-context 0123456789012345678901234567890123456789
git switch --quiet feature
run "en la rama, sin review" go comments add --document local --text x
git switch --quiet main
cd "$W" && run "no es un repo" fallback comments add --document local --text x
cd "$R" || exit 1

# ── desde un subdirectorio ───────────────────────────────────────────────────
seeded
cd src && run "desde un subdirectorio" go comments add --document local --path src/f1.txt --side head --start-line 1 --end-line 1 --text x
cd "$R" || exit 1

# ── al shell ─────────────────────────────────────────────────────────────────
seeded
run "ayuda" shell comments add --help
run "-h" shell comments add -h
run "doble guion" shell comments add --document local -- --text x
run "otro subcomando" shell comments init --document local
run "sin texto (editor)" shell comments add --document local
GIT_EDITOR=true run "editor true" shell comments add --document local
run "stdin con NUL" fallback -in "$W/nul.txt" comments add --document local --stdin
run "stdin con bytes inválidos" fallback -in "$W/latin.txt" comments add --document local --stdin
run "stdin con CR CR LF" fallback -in "$W/crcr.txt" comments add --document local --stdin
run "--porcelain con NUL" fallback -in "$W/nul.txt" comments add --document local --stdin --porcelain
ld=$(git rev-parse --absolute-git-dir)/review-comments/sessions/$(git config branch.review/feature.reviewcommentssession)/local.md
printf 'legado\r\r\n' >>"$ld"
run "documento con CR CR LF" fallback comments add --document local --text x

seeded
GIT_DIR="$R/.git" run "GIT_DIR" fallback comments add --document shared --text x

printf 'fallas: %s\n' "$fails"
exit "$fails"
