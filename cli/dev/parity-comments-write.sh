#!/usr/bin/env bash
# Compara con el shell los subcomandos de `git review comments` que no son add:
# init, delete, renumber, save, prepare, entries, diff y status para una
# persona. stdout, stderr, código y el estado del repo, con los archivos de
# comentarios del gitdir byte por byte.
# Uso: parity-comments-write.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# Los ids de contexto, sesión y generación que crea la corrida son al azar, y
# también el sufijo de los candidatos que un conflicto deja: se normalizan, con
# los tokens que dependen de ellos (revisiones y guards) por orden de
# aparición. Las refs de refs/worktree/ que retienen revisiones llevan la hora:
# se comparan por sus padres, árbol y asunto.
#
# En Docker: apk add bash findutils, y correrlo con bash.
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
git config --global advice.detachedHead false
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
eval "$(sed -n '/^guard()/p;/^revision()/,/^}/p' "$here/parity-comments-add.sh")"
R=$W/r
sh_() { GIT_REVIEW_GO_INNER=1 git review "$@"; }

tokens() { # tokens: los ids de contextos, sesiones y generaciones del repo actual
	(cd "$R/.git/review-comments" 2>/dev/null && find contexts sessions results -mindepth 1 -type d 2>/dev/null) |
		awk -F/ '
			$1 == "contexts" && NF == 2 { print $2, "CONTEXT" }
			$1 == "sessions" && NF == 2 { print $2, "SESSION" }
			$1 == "results" && NF == 3 { print $3, "GENERATION" }' | LC_ALL=C sort -u
}

# filt <archivo>: los ids nuevos, los sufijos de mktemp y la hora de created.
filt() {
	local expr=(-e 's/\.\(candidate\|snapshot\)\.[A-Za-z0-9]\{6\}/.\1.XXXXXX/g') tok name
	while read -r tok name; do
		[ -n "$tok" ] && expr+=(-e "s/$tok/$name/g")
	done <"$W/new"
	[ -s "$W/new" ] && expr+=(-e $'s/^created\t.*/created\tTIME/')
	sed "${expr[@]}" "$1"
}

# state <archivo>: refs, config, índice, árbol y los archivos de comentarios,
# que se vuelcan enteros. Pocos procesos: en Git Bash cada uno cuesta.
state() {
	(
		cd "$R" || exit 1
		gd=$R/.git
		{
			echo "## HEAD"; cat "$gd/HEAD"
			echo "## refs"
			git for-each-ref --format='%(refname) %(objectname)' | while read -r ref oid; do
				case "$ref" in
				refs/worktree/*) printf '%s %s\n' "$ref" "$(git log -1 --format='%P %T %s' "$oid")" ;;
				*) printf '%s %s\n' "$ref" "$oid" ;;
				esac
			done
			echo "## config"; cat "$gd/config"
			echo "## index"; git ls-files --stage
			echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
			echo "## worktree"; find . -path ./.git -prune -o -type f -print >"$W/files"
			git hash-object --no-filters --stdin-paths <"$W/files" | paste -d' ' - "$W/files"
			echo "## restos"
			find "$gd" -maxdepth 1 \( -name '*.lock' -o -name '*.tmp.*' -o -name 'comments-undo-index*' \) -printf '%f\n'
		} >"$W/dump" 2>&1
		filt "$W/dump" | awk '/^## /{ s = $0 } { print s "\t" $0 }' | LC_ALL=C sort -s -k2,2
		# Los documentos, en el orden de su ruta ya normalizada: el id al azar
		# no ordena.
		cd "$gd" || exit 1
		find review-comments 2>/dev/null ! -type f -printf '%y %p\n' >"$W/dirs"
		filt "$W/dirs" | LC_ALL=C sort
		find review-comments -type f 2>/dev/null >"$W/files"
		filt "$W/files" >"$W/names"
		mapfile -t docs < <(paste "$W/names" "$W/files" | LC_ALL=C sort | cut -f2)
		[ "${#docs[@]}" -eq 0 ] || tail -v -c +1 "${docs[@]}" >"$W/dump"
		if [ "${#docs[@]}" -eq 0 ]; then :
		elif [ -s "$W/new" ]; then filt "$W/dump" | norm
		else filt "$W/dump"; fi
	) >"$1" 2>&1
}

# norm: cada otro hex de 40 o 64 que no es un objeto del repo, numerado por
# orden de aparición.
norm() {
	local known
	known=$(git -C "$R" rev-list --all --objects | cut -d' ' -f1 | tr '\n' ' ')
	awk -v known=" $known " '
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

capture() { # capture <sh|go>: normaliza la salida y guarda el estado
	tokens >"$W/tok"
	awk 'FILENAME == ARGV[1] { old[$1]; next } !($1 in old)' "$W/tok0" "$W/tok" >"$W/new"
	state "$W/$1.state"
	if [ -s "$W/new" ]; then filt "$W/$1.out" | norm >"$W/$1.norm"; else filt "$W/$1.out" >"$W/$1.norm"; fi
	filt "$W/$1.err" >"$W/$1.errn"
}

# run <nombre> <go|fallback|shell|go-error> <args...>. KEEP=1 deja
# lo que hizo Go para el caso siguiente.
run() {
	local name=$1 want=$2; shift 2
	local here_dir=$PWD got shrc gorc
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	tokens >"$W/tok0"
	GIT_REVIEW_GO_INNER=1 git review "$@" >"$W/sh.out" 2>"$W/sh.err" </dev/null; shrc=$?
	capture sh
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	: >"$W/go.log"
	git review "$@" >"$W/go.out" 2>"$W/go.err" </dev/null; gorc=$?
	capture go
	got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	if [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.norm" "$W/go.norm" && cmp -s "$W/sh.errn" "$W/go.errn" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-50s rc=%s %s\n' "$name" "$gorc" "$(tr '\n' ' ' <"$W/go.log")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-50s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(tr '\n' ' ' <"$W/go.log")" "$want"
		diff "$W/sh.norm" "$W/go.norm" | head -30
		diff "$W/sh.errn" "$W/go.errn" | head -15
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
	[ "${KEEP:-0}" = 1 ] && return
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
}

review() { # review [extra de start...]
	repo "$R" 0
	git review start --offline "$@" feature >/dev/null 2>&1 || { echo "start falló"; exit 1; }
}
add() { sh_ comments add "$@" >/dev/null || { echo "add falló"; exit 1; }; }
locate() { # locate: ctx, sid y las rutas de los documentos de la sesión
	ctx=$(git config "branch.$(git symbolic-ref --short HEAD).reviewcommentscontext")
	sid=$(git config "branch.$(git symbolic-ref --short HEAD).reviewcommentssession")
	sd=$(git rev-parse --absolute-git-dir)/review-comments/sessions/$sid
	ld=$sd/local.md sdoc=$sd/shared.md
}
seeded() { # una review con tres comentarios locales y uno compartido
	review "$@"
	add --document local --text 'general'
	add --document local --path src/f1.txt --side head --start-line 1 --end-line 2 --text 'con rango'
	add --document local --path docs/f1.txt --side base --start-line 1 --end-line 1 --start-column 1 --end-column 2 --text $'con\ttab y 100%'
	add --document shared --text 'compartido'
	locate
}
bad=0123456789012345678901234567890123456789

# ── init ─────────────────────────────────────────────────────────────────────
review
run "init local, primero" go comments init --document local
run "init shared, primero" go comments init --document shared
run "init --new-context" go comments init --document local --new-context
run "init --use-context inexistente" go comments init --document local --use-context $bad
run "init --context inexistente" go comments init --document local --context $bad
run "init --expect-document absent" go comments init --document local --expect-document absent
run "init --expect-document otro" go comments init --document local --expect-document $bad
run "init --expect-context" go comments init --document local --expect-context "$(guard)"
run "init --expect-context viejo" go comments init --document local --expect-context $bad
seeded
run "init ya existente" go comments init --document local
run "init --new-context con cambios" go comments init --document shared --new-context
run "init --expect-document vigente" go comments init --document local --expect-document "$(revision local)"
run "init --expect-document viejo" go comments init --document local --expect-document $bad
rm -f "$ld"
run "init del documento borrado" go comments init --document local
mkdir "$(git rev-parse --absolute-git-dir)/review-comments/locks" 2>/dev/null
mkdir "$(git rev-parse --absolute-git-dir)/review-comments/locks/$ctx.lock"
run "init con el contexto tomado" go comments init --document local
run "delete con el contexto tomado" go comments delete --document shared
run "renumber con el contexto tomado" go comments renumber --document shared
repo "$R" 0
run "init fuera de una review" go comments init --document local

# ── lecturas ─────────────────────────────────────────────────────────────────
seeded
run "status" go comments status
run "status --all" go comments status --all
run "status --context" go comments status --context "$ctx"
run "entries local" go comments entries --document local --porcelain
run "entries shared" go comments entries --document shared --porcelain
run "entries --context" go comments entries --document local --porcelain --context "$ctx"
run "entries --context ajeno" fallback comments entries --document local --porcelain --context $bad
for n in 1 2 3; do
	run "diff entrada $n" go comments diff --document local --entry $n
	run "diff entrada $n --porcelain" go comments diff --document local --entry $n --porcelain
done
run "diff con ceros" go comments diff --document local --entry 002
run "diff shared" go comments diff --document shared --entry 1
run "diff fuera de rango" go comments diff --document local --entry 4
run "diff entrada 0" go comments diff --document local --entry 0
run "diff entrada x" go comments diff --document local --entry x
run "diff sin --entry" go comments diff --document local
run "diff --expect-context" go comments diff --document local --entry 2 --expect-context "$(guard)"
run "diff --expect-context viejo" go comments diff --document local --entry 2 --expect-context $bad
run "diff --expect-document" go comments diff --document local --entry 2 --expect-document "$(revision local)"
run "diff --expect-document viejo" go comments diff --document local --entry 2 --expect-document $bad
add --document local --path no/esta.txt --unversioned --text 'sin versión'
add --document local --path src/f1.txt --unversioned --side head --start-line 1 --end-line 9 --text 'trabajo'
add --document local --path 'docs/new 1.txt' --text 'sólo en head'
add --document local --path 'docs/café.txt' --side head --start-line 1 --end-line 1 --text 'acento'
run "diff unversioned ausente" go comments diff --document local --entry 4
run "diff unversioned ausente --porcelain" go comments diff --document local --entry 4 --porcelain
run "diff unversioned" go comments diff --document local --entry 5
run "diff unversioned --porcelain" go comments diff --document local --entry 5 --porcelain
run "diff sólo en head" go comments diff --document local --entry 6
run "diff sólo en head --porcelain" go comments diff --document local --entry 6 --porcelain
run "diff con acento --porcelain" go comments diff --document local --entry 7 --porcelain
run "entries con ubicaciones" go comments entries --document local --porcelain
tip=$(git rev-parse feature)
cat >>"$ld" <<EOF

## 12. a mano, sin metadatos

<!-- un comentario HTML -->
cuerpo

## 0012. metadatos rotos
<!-- git-review-comment v1
base $tip
head corto
-->
x

## 3. clave repetida

<!-- git-review-comment v1
base $tip
base $tip
head $tip
-->

## 4. revisión que no existe

<!-- git-review-comment v1
base $bad
head $tip
-->

## 5. otra versión

<!-- git-review-comment v2
base $tip
head $tip
-->

\`\`\`
## 9. dentro de un fence
\`\`\`

<!-- ## 9. dentro de un HTML
## 9. también
-->
## 6. ruta codificada
<!-- git-review-comment v1
base $tip
head $tip
head-path src/a%09b.txt
side head
-->

## 7. sin texto
EOF
run "entries escritas a mano" go comments entries --document local --porcelain
for n in 8 9 10 11 12 13 14; do run "diff a mano $n" go comments diff --document local --entry $n; done
run "status con diagnósticos" go comments status
run "renumber a mano" go comments renumber --document local
run "delete a mano 9" go comments delete --document local --entry 9
run "delete la última" go comments delete --document local --entry 14
printf 'abre <!-- y no cierra\n' >>"$ld"
run "entries con HTML abierto" go comments entries --document local --porcelain
run "diff con HTML abierto" go comments diff --document local --entry 1
run "renumber con HTML abierto" go comments renumber --document local
run "delete --entry con HTML abierto" go comments delete --document local --entry 1
run "status con HTML abierto" go comments status
printf 'malo \377\376\n' >"$ld"
run "entries con bytes inválidos" fallback comments entries --document local --porcelain
run "renumber con bytes inválidos" fallback comments renumber --document local
rm -f "$ld"
run "entries ausente" go comments entries --document local --porcelain
run "diff ausente" go comments diff --document local --entry 1
run "delete ausente" go comments delete --document local
run "delete --entry ausente" go comments delete --document local --entry 1
run "renumber ausente" go comments renumber --document local

# ── delete y renumber ────────────────────────────────────────────────────────
seeded
run "delete local" go comments delete --document local
run "delete shared" go comments delete --document shared
for n in 1 2 3 03; do run "delete entrada $n" go comments delete --document local --entry $n; done
run "delete fuera de rango" go comments delete --document local --entry 4
run "delete entrada enorme" go comments delete --document local --entry 99999999999999999999
run "delete entrada 0" go comments delete --document local --entry 0
run "delete entrada x" go comments delete --document local --entry 1x
run "delete --expect-document" go comments delete --document local --entry 1 --expect-document "$(revision local)"
run "delete --expect-document viejo" go comments delete --document local --entry 1 --expect-document $bad
run "delete --expect-context" go comments delete --document local --expect-context "$(guard)"
run "delete --expect-context viejo" go comments delete --document local --expect-context $bad
run "delete --context" go comments delete --document local --context "$ctx"
run "renumber sin cambios" go comments renumber --document local
sed -i 's/^## 2\. /## 40. /' "$ld"
run "renumber" go comments renumber --document local
run "renumber --expect-document" go comments renumber --document local --expect-document "$(revision local)"
run "renumber --expect-document viejo" go comments renumber --document local --expect-document $bad
run "renumber --expect-context" go comments renumber --document local --expect-context "$(guard)"
run "renumber --expect-context viejo" go comments renumber --document local --expect-context $bad
run "renumber shared" go comments renumber --document shared
cp "$ld" "$W/plain.md"
printf '\357\273\277## 9. con BOM\r\n\r\ntexto\r\n\r\n## 9. otra\r\nfin sin LF' >"$ld"
run "renumber con BOM y CRLF" go comments renumber --document local
run "delete la primera con BOM" go comments delete --document local --entry 1
run "delete la última sin LF" go comments delete --document local --entry 2
run "entries con BOM y CRLF" go comments entries --document local --porcelain
: >"$ld"
run "renumber vacío" go comments renumber --document local
run "entries vacío" go comments entries --document local --porcelain
cp "$W/plain.md" "$ld"; printf '\n```\nabierto\n' >>"$ld"
run "renumber con fence abierto" go comments renumber --document local
run "delete con fence abierto" go comments delete --document local --entry 1

# ── una review terminada: resultado y Shared del repositorio ─────────────────
seeded
sh_ finish >/dev/null 2>&1 || { echo "finish falló"; exit 1; }
git config "branch.review/feature.reviewundohead" >/dev/null && echo "# el finish dejó su undo"
run "tras finish, status" go comments status
run "tras finish, status --all" go comments status --all
run "tras finish, entries local" go comments entries --document local --porcelain
run "tras finish, entries shared" go comments entries --document shared --porcelain
run "tras finish, diff local" go comments diff --document local --entry 2
run "tras finish, delete local" go comments delete --document local
run "tras finish, delete local --context" go comments delete --document local --context "$ctx"
run "tras finish, delete entrada" go comments delete --document local --entry 2
run "tras finish, delete shared" go comments delete --document shared
run "tras finish, renumber shared" go comments renumber --document shared
run "tras finish, renumber local" go comments renumber --document local
run "tras finish, init" go comments init --document local
run "tras finish, add" go comments add --document local --text x
run "tras finish, save" go comments save
run "tras finish, prepare" go comments prepare --context "$ctx"
run "tras finish, prepare --check" go comments prepare --context "$ctx" --check
run "tras finish, prepare --check --porcelain" go comments prepare --context "$ctx" --check --porcelain
run "tras finish, prepare viejo" go comments prepare --context "$ctx" --expect-document $bad
git commit --quiet -m fixes
git switch --quiet main
git branch --quiet -D review/feature
run "otra rama, status" go comments status
run "otra rama, entries sin contexto" go comments entries --document local --porcelain
run "otra rama, delete entrada" go comments delete --document local --entry 1
run "otra rama, prepare" go comments prepare --context "$ctx"

# ── una entrega pendiente: prepare ───────────────────────────────────────────
pending() { # pending [comentario previo en el destino]
	review
	add --document local --text 'privado'
	add --document shared --text 'compartido'
	locate
	mkdir -p .review; printf 'Otro texto.\n' >.review/comments.md
	sh_ finish >/dev/null 2>&1 && { echo "finish tenía que quedar pendiente"; exit 1; }
}
pending
run "pendiente, status" go comments status
run "pendiente, prepare con destino cambiado" go-error comments prepare --context "$ctx"
run "pendiente, prepare --check" go comments prepare --context "$ctx" --check
run "pendiente, prepare --check --porcelain" go comments prepare --context "$ctx" --check --porcelain
run "pendiente, prepare --expect-context viejo" go comments prepare --context "$ctx" --expect-context $bad
run "pendiente, prepare --expect-document viejo" go comments prepare --context "$ctx" --expect-document $bad
run "pendiente, renumber" go comments renumber --document local
run "pendiente, delete shared" go comments delete --document shared
rm -f .review/comments.md
run "prepare --check sin destino" go comments prepare --context "$ctx" --check
run "prepare --check --porcelain sin destino" go comments prepare --context "$ctx" --check --porcelain
run "prepare sin destino" go comments prepare --context "$ctx"
printf 'código\n' >>src/f1.txt
run "prepare con código editado después" go comments prepare --context "$ctx"
git checkout --quiet -- src/f1.txt
KEEP=1 run "prepare, y queda" go comments prepare --context "$ctx"
run "prepare otra vez" go comments prepare --context "$ctx"
run "prepare otra vez --check" go comments prepare --context "$ctx" --check
run "abort después de prepare" go finish --abort
pending
mv .review/comments.md "$W/otro.md"
find "$(git rev-parse --absolute-git-dir)/review-comments" -name shared.md -path '*/results/*' -exec cp {} .review/comments.md \;
run "prepare con destino igual" go comments prepare --context "$ctx"
git switch --quiet main 2>/dev/null || git switch --quiet --force main
run "prepare desde otra rama" go comments prepare --context "$ctx"
run "prepare --context inexistente" fallback comments prepare --context $bad
seeded
run "prepare sin entrega" go comments prepare --context "$ctx"
pending
rm -f .review/comments.md
find "$(git rev-parse --absolute-git-dir)/review-comments" -name shared.md -path '*/results/*' -delete
run "prepare con el Shared borrado" go comments prepare --context "$ctx"

# ── comparaciones: save y la continuación de un resultado ────────────────────
cmpstart() { sh_ compare main feature >/dev/null 2>&1 || { echo "compare falló"; exit 1; }; }
repo "$R" 0
cmpstart
run "compare, save sin comentarios" go comments save
run "compare, init local" go comments init --document local
run "compare, init shared" go comments init --document shared
add --document local --text c
add --document local --path src/f1.txt --side head --start-line 1 --end-line 1 --text d
locate
run "compare, save" go comments save
run "compare, save con guards" go comments save --expect-context "$(guard)" --expect-local "$(revision local)" --expect-shared absent
run "compare, save --expect-context viejo" go comments save --expect-context $bad
run "compare, save --expect-local viejo" go comments save --expect-local $bad
run "compare, save --expect-shared viejo" go comments save --expect-shared $bad
run "compare, status" go comments status
KEEP=1 run "compare, save, y queda" go comments save
run "compare, save otra vez" go comments save
run "compare, delete entrada" go comments delete --document local --entry 1
sh_ abort >/dev/null 2>&1 || { echo "abort falló"; exit 1; }
run "compare cerrada, status" go comments status
run "compare cerrada, entries" go comments entries --document local --porcelain
run "compare cerrada, delete entrada" go comments delete --document local --entry 2
run "compare cerrada, delete" go comments delete --document local
run "compare cerrada, renumber" go comments renumber --document local
cmpstart
run "compare retomada, init" go comments init --document local
run "compare retomada, add" go comments add --document local --text e
run "compare retomada, add --porcelain" go comments add --document local --porcelain --text e
run "compare retomada, --new-context" go comments add --document local --new-context --text e

# Un resultado con Shared (lo dejaba una versión anterior): la fuente puede
# seguir igual, cambiar sola o cambiar por separado.
shared_result() { # shared_result <shared> <baseline|-> <en la punta|->
	repo "$R" 0
	if [ "$3" != - ]; then
		git switch --quiet feature; mkdir -p .review; printf '%b' "$3" >.review/comments.md
		git add -A; git commit --quiet -m notas; git switch --quiet main
	fi
	cmpstart; add --document local --text c; locate
	sh_ comments save >/dev/null || exit 1
	sh_ abort >/dev/null 2>&1 || exit 1
	res=$(git rev-parse --absolute-git-dir)/review-comments/results/$ctx
	res=$res/$(cat "$res/current")
	printf '%b' "$1" >"$res/shared.md"
	rm -f "$res/source-baseline.md"
	[ "$2" = - ] || printf '%b' "$2" >"$res/source-baseline.md"
	cmpstart
}
shared_result 'a\n' - -
run "retomada, Shared sin fuente" go comments init --document local
shared_result 'a\n' 'a\n' 'b\n'
run "retomada, sólo cambió la fuente" go comments init --document local
shared_result 'a\n' 'b\n' 'b\n'
run "retomada, la fuente sigue igual" go comments init --document local
shared_result 'a\n' 'c\n' 'b\n'
run "retomada, cambiaron por separado" go comments init --document local
shared_result 'a\n' - 'b\n'
run "retomada, fuente nueva" go comments init --document local

# ── reviews guardadas ────────────────────────────────────────────────────────
seeded
sh_ save >/dev/null 2>&1 || { echo "save falló"; exit 1; }
run "guardada, status" go comments status
run "guardada, entries" go comments entries --document local --porcelain
run "guardada, entries --context" go comments entries --document local --porcelain --context "$ctx"
run "guardada, diff" go comments diff --document local --entry 2
run "guardada, delete" go comments delete --document local
run "guardada, delete entrada" go comments delete --document local --entry 1
run "guardada, renumber" go comments renumber --document local
run "guardada, init" go comments init --document local

# ── marcador portable y contexto nuevo ───────────────────────────────────────
marked() { # marked <eol>: la punta trae un Shared con marcador
	repo "$R" 0
	git switch --quiet feature
	mkdir -p .review
	printf '%b' "$1" >.review/comments.md
	git add -A && git commit --quiet -m seed
	git switch --quiet main
	git review start --offline feature >/dev/null 2>&1 || exit 1
	for k in session context owner; do git config --unset "branch.review/feature.reviewcomments$k"; done
	rm -rf .git/review-comments
}
m="$(printf '%040d' 1)"
marked "# Comments\n\n<!-- git-review-comments v1\ncontext $m\n-->\n\n## 1. General\n\ncontext $m\n"
run "marcador, init" go comments init --document shared
run "marcador, init --new-context" go comments init --document shared --new-context
run "marcador, add --new-context" go comments add --document shared --new-context --text s
run "marcador, add local --new-context" go comments add --document local --new-context --text s
marked "\357\273\277# Comments\r\n\r\n<!-- git-review-comments v1\r\ncontext $m\r\n-->\r\n\r\n## 1. General\r\n\r\nsin LF"
run "marcador con BOM y CRLF, --new-context" go comments init --document shared --new-context

# ── Shared del repositorio sin review ────────────────────────────────────────
repo "$R" 0
mkdir .review; printf '# Comments\n\n## 1. Del equipo\n\nhola\n' >.review/comments.md
run "Shared del repositorio, status" go comments status
run "Shared del repositorio, entries" go comments entries --document shared --porcelain
run "Shared del repositorio, entries local" go comments entries --document local --porcelain
run "Shared del repositorio, diff" go comments diff --document shared --entry 1
run "Shared del repositorio, delete" go comments delete --document shared
run "Shared del repositorio, renumber" go comments renumber --document shared
run "Shared del repositorio, add" go comments add --document local --text x
rm -rf .review
run "sin nada, status" go comments status
run "sin nada, entries" go comments entries --document local --porcelain
run "sin nada, delete" go comments delete --document local
run "sin nada, save" go comments save

# ── validación ───────────────────────────────────────────────────────────────
run "opción inesperada" go comments delete --document local --text x
run "opción repetida" go comments renumber --document local --document local
run "falta el valor" go comments delete --document
run "valor vacío" go comments delete --document ''
run "token inválido" go comments status --context xyz
run "sin --document" go comments entries --porcelain
run "--document raro" go comments init --document otro
run "entries sin --porcelain" go comments entries --document local
run "paths sin --porcelain" go comments paths
run "paths con opción" go comments paths --all
run "--all y --context" go comments status --all --context $bad
run "--new-context y --use-context" go comments init --document local --new-context --use-context $bad
run "prepare sin --context" go comments prepare
run "prepare --porcelain sin --check" go comments prepare --context $bad --porcelain
run "save con posicional" go comments save x
run "subcomando desconocido" shell comments otro
run "ayuda" shell comments delete -h
run "doble guion" shell comments delete --document local -- x

# ── desde un subdirectorio ───────────────────────────────────────────────────
seeded
cd src || exit 1
run "subdirectorio, diff" go comments diff --document local --entry 2
run "subdirectorio, entries" go comments entries --document local --porcelain
run "subdirectorio, init" go comments init --document local
run "subdirectorio, delete" go comments delete --document local --entry 2
cd "$R" || exit 1

printf 'fallas: %s\n' "$fails"
exit "$fails"
