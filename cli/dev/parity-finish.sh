#!/usr/bin/env bash
# Compara `git review finish` del shell y de Go: salida, código y el estado
# completo que queda (HEAD, refs, .git/config, índice, árbol de trabajo,
# comentarios y restos temporales).
# Uso: parity-finish.sh <bin-armado-con-make-overlay.sh-stub> <dir-de-trabajo>
#
# Por caso: abre la review con el shell, copia el repo, corre el shell
# (GIT_REVIEW_GO_INNER=1) y registra; restaura la copia en la misma ruta, corre
# Go y compara. El id de la generación de comentarios depende del directorio
# temporal y del pid: state() lo normaliza a GEN. El token es el guard de
# status, el mismo que manda la extensión. finish --abort se compara después
# de un finish del shell, para que los dos lados deshagan la misma generación.
set -u
BIN=$1 W=$2
# Ruta POSIX: en Git Bash, un C:/... partiría el PATH (':' separa entradas).
BIN=$(CDPATH='' cd -- "$BIN" && pwd) || exit 2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
rm -rf "$W"; mkdir -p "$W"
W=$(CDPATH='' cd -- "$W" && pwd)
export PATH="$BIN:$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$W/global.config"
case "$(command -v git-review)" in "$BIN/git-review") ;; *) echo "git-review no sale de $BIN" >&2; exit 2 ;; esac
export GIT_TERMINAL_PROMPT=0 LC_ALL=C GIT_REVIEW_GO_LOG="$W/go.log"
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
# Las salidas de un finish a workspace quedan en el directorio de trabajo.
export XDG_STATE_HOME="$W/state"
git config --global user.name p; git config --global user.email p@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
fails=0
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"
eval "$(sed -n '/^fresh()/,/^}/p;/^fresh_detached()/,/^}/p;/^fresh_steps()/,/^}/p' "$here/parity-save.sh")"
R=$W/r

# El componente de generación (results/<contexto>/<id>) no es reproducible.
# finish.XXXXXX es el mktemp de un finish aislado: los dos lados lo crean
# cada uno, y el nombre no puede coincidir.
norm_gen() { sed -E 's#(review-comments/results/[0-9a-f]{40,64}/)[0-9a-f]{40,64}#\1GEN#g'; }
norm_finish() { sed -E 's#finish\.[A-Za-z0-9]{6}#finish.RAND#g'; }

state() { # state <archivo>: todo lo que finish puede cambiar
	(
		cd "$R" || exit 1
		gd=$(git rev-parse --absolute-git-dir)
		echo "## HEAD"; git symbolic-ref -q HEAD || git rev-parse HEAD
		# El lease de comentarios usa la fecha de ahora. Se compara el commit
		# sin esa fecha, para que un padre o un mensaje distinto siga fallando.
		echo "## refs"
		git for-each-ref --format='%(refname) %(objectname)' | while IFS= read -r line; do
			ref=${line%% *}
			oid=${line#* }
			case "$ref" in
			refs/worktree/review-start/comments/*)
				body=$(git cat-file -p "$oid" | sed -E 's/^(author|committer) (.*) [0-9]+ [+-][0-9]+$/\1 \2 DATE/')
				printf '%s %s\n' "$ref" "$(printf '%s\n' "$body" | git hash-object --stdin)"
				;;
			*) printf '%s\n' "$line" ;;
			esac
		done
		echo "## config"; norm_finish <"$gd/config"
		echo "## index"; git ls-files --stage
		echo "## status"; git status --porcelain=v1 --untracked-files=all --ignored
		echo "## worktree"
		find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s %s\n' "$(git hash-object --no-filters -- "$f")" "$f"
		done
		# Se ordena la línea ya normalizada. El id real cambia el orden alfabético
		# de current respecto de la generación, y los dos lados no lo comparten.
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
		echo "## restos"; find "$gd" -maxdepth 1 \( -name '*.review.*' -o -name '*.lock' \) -printf '%f\n' | LC_ALL=C sort
	) >"$1" 2>&1
}

# El token de finish es el guard de status. Tras el finish, HEAD ya no es
# review/* y el guard queda vacío: ahí se usa BADTOKEN, no TOKEN.
guard() { git review status --porcelain 2>/dev/null | sed -n 's/^guard\t//p'; }

# run <nombre> <esperado: go|fallback|shell> <args de git review...>
# TOKEN se reemplaza por el guard actual; BADTOKEN por uno que no coincide.
# Corre desde $PWD, que debe estar dentro de $R.
run() {
	local name=$1 want=$2; shift 2
	local reason=
	case "$want" in
	*=*) reason=${want#*=}; want=${want%%=*} ;;
	esac
	local tok args=() a here_dir=$PWD
	tok=$(guard)
	for a in "$@"; do
		case "$a" in
		TOKEN) args+=("$tok") ;;
		BADTOKEN) args+=("0123456789012345678901234567890123456789") ;;
		*) args+=("$a") ;;
		esac
	done
	# Con REFRESH, los dos lados arrancan con el índice al día y sin entradas
	# racy (el índice se escribe un segundo después de la última edición): con
	# autocrlf, git avisa una conversión por cada archivo que vuelve a leer, y
	# la copia (otro inodo, otra ctime, mtime truncada en Windows) haría que el
	# lado de Go releyera todo.
	if [ -n "${REFRESH:-}" ]; then sleep 1; git update-index -q --refresh >/dev/null 2>&1; fi
	rm -rf "$W/backup"; cp -a "$R" "$W/backup"
	GIT_REVIEW_GO_INNER=1 git review "${args[@]}" >"$W/sh.out" 2>"$W/sh.err"; local shrc=$?
	state "$W/sh.state"
	cd "$W" && rm -rf "$R" && cp -a "$W/backup" "$R" && cd "$here_dir" || exit 1
	if [ -n "${REFRESH:-}" ]; then git update-index -q --refresh >/dev/null 2>&1; fi
	: >"$W/go.log"
	git review "${args[@]}" >"$W/go.out" 2>"$W/go.err"; local gorc=$?
	state "$W/go.state"
	local stream
	for stream in sh.out sh.err go.out go.err; do
		norm_finish <"$W/$stream" >"$W/$stream.n" && mv "$W/$stream.n" "$W/$stream"
	done
	local got; got=$(head -1 "$W/go.log" | cut -d: -f1)
	[ -n "$got" ] || got=shell
	local reason_ok=1
	if [ -n "$reason" ] && ! grep -a -F -- "$reason" "$W/go.log" >/dev/null; then reason_ok=0; fi
	if [ "$reason_ok" -eq 1 ] && [ "$shrc" = "$gorc" ] && cmp -s "$W/sh.out" "$W/go.out" && cmp -s "$W/sh.err" "$W/go.err" &&
		cmp -s "$W/sh.state" "$W/go.state" && [ "$got" = "$want" ]; then
		printf 'ok    %-44s rc=%s %s (%s líneas)\n' "$name" "$gorc" "$(cat "$W/go.log")" "$(wc -l <"$W/go.out")"
	else
		fails=$((fails + 1))
		printf 'FALLA %-44s rc sh=%s go=%s, camino=%s (esperado %s)\n' "$name" "$shrc" "$gorc" "$(cat "$W/go.log")" "$want"
		diff "$W/sh.out" "$W/go.out" | head -20
		diff "$W/sh.err" "$W/go.err" | head -10
		diff "$W/sh.state" "$W/go.state" | head -30
	fi
}

# Un finish del shell, para comparar sólo el abort sobre el mismo undo.
shell_finish() {
	GIT_REVIEW_GO_INNER=1 git review finish "$@" >/dev/null 2>&1 || { echo "finish del shell falló: $*"; exit 1; }
}

fresh; run "walk, humano" go finish
fresh; run "walk, --expect-state" go --expect-state TOKEN finish
fresh --no-walk; run "whole, humano" go finish
fresh --no-walk; run "whole, --expect-state" go --expect-state TOKEN finish
fresh --step; run "step, humano" go finish
fresh --step; run "step, --expect-state" go --expect-state TOKEN finish
fresh_steps 2; run "step cursor en el medio" go finish

# finish no es special: el guard del dispatcher sale 4 sin log (camino shell).
fresh; run "token que no coincide" shell --expect-state BADTOKEN finish
fresh --no-walk; run "whole, token que no coincide" shell --expect-state BADTOKEN finish
fresh --step; run "step, token que no coincide" shell --expect-state BADTOKEN finish

fresh; run "destinations porcelain" go finish --destinations --porcelain
fresh; run "porcelain destinations" go finish --porcelain --destinations
fresh; run "destinations, --expect-state" go --expect-state TOKEN finish --destinations --porcelain
fresh; run "destinations, token que no coincide" shell --expect-state BADTOKEN finish --destinations --porcelain
fresh; git config --unset branch.review/feature.reviewsource
run "destinations sin origen" go finish --destinations --porcelain
fresh; git config --unset branch.review/feature.reviewtip
run "destinations sin punta" go finish --destinations --porcelain
fresh; git config branch.review/feature.reviewreadonly 1
run "destinations de una comparación" go finish --destinations --porcelain
fresh; git config branch.review/feature.reviewworkspacehistory restricted
run "destinations con historia restringida" go finish --destinations --porcelain
fresh; git config branch.review/feature.reviewworkspacepath "$W/no-such-workspace"
run "destinations administrado" go finish --destinations --porcelain
fresh; git config branch.review/feature.reviewworkspacepath "$W/no-such-workspace"
git config branch.review/feature.reviewworkspacehistory restricted
run "destinations administrado, historia restringida" go finish --destinations --porcelain
fresh; run "porcelain suelto" go finish --porcelain

fresh
git review comments add --document local --text 'Nota privada.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
run "con un comentario local" go finish
fresh
git review comments add --document shared --text 'Nota compartida.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
run "con un comentario shared" go finish
fresh
git review comments add --document local --text 'Las dos.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
git review comments add --document shared --text 'También.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
run "con comentarios local y shared" go finish
fresh --step
git review comments add --document local --text 'Nota en el paso.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
run "step con un comentario local" go finish

fresh; git checkout -q -- src/f1.txt; git rm -q --cached brand-new.txt; rm -f brand-new.txt loose.txt
run "sin ediciones" go finish
fresh; rm -f src/f2.txt
run "archivo borrado" go finish
fresh; mkdir -p src/deep; cd src/deep && run "desde un subdirectorio" go finish; cd "$R" || exit 1
fresh --step; mkdir -p src/deep; cd src/deep && run "step desde un subdirectorio" go finish; cd "$R" || exit 1

fresh; GIT_REVIEW_ADVICE=0 run "advice apagado" go finish; unset GIT_REVIEW_ADVICE
fresh; git config reviewworkflow.advice false; run "advice en config" go finish

fresh; run "onto-source" go finish --onto-source
fresh --no-walk; run "onto-source whole" go finish --onto-source
fresh --step; run "onto-source step" go finish --onto-source
# --update-source: la rama de origen local está atrasada (en main, un
# ancestro de la punta revisada) y el finish la adelanta.
behind() { git update-ref refs/heads/feature "$(git rev-parse main)"; }
fresh; behind; run "update-source" go finish --update-source
fresh --no-walk; behind; run "update-source whole" go finish --update-source
fresh --step; behind; run "update-source step" go finish --update-source
fresh; behind; run "update-source, --expect-state" go --expect-state TOKEN finish --update-source
fresh; behind; git checkout -q -- src/f1.txt; git rm -q --cached brand-new.txt; rm -f brand-new.txt loose.txt
run "update-source sin ediciones" go finish --update-source
fresh; behind; mkdir -p src/deep; cd src/deep && run "update-source desde un subdirectorio" go finish --update-source; cd "$R" || exit 1
fresh; behind
git review comments add --document local --text 'Nota privada.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
run "update-source con un comentario local" go finish --update-source
fresh; behind
git review comments add --document shared --text 'Nota compartida.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
run "update-source con un comentario shared" go finish --update-source
fresh; run "update-source con el origen en la punta" fallback finish --update-source
fresh; git branch -q -D feature; run "update-source sin rama de origen" fallback finish --update-source
fresh; git update-ref refs/heads/feature "$(git commit-tree -p main -m otro "$(git rev-parse 'main^{tree}')")"
run "update-source con el origen divergente" fallback finish --update-source
fresh; behind; git worktree add -q "$W/wt-feature" feature
run "update-source con el origen en otro worktree" fallback finish --update-source
git worktree remove --force "$W/wt-feature" 2>/dev/null || true
fresh; behind; printf 'docs/f1.txt\n' >.git/info/exclude; git rm -q --cached docs/f1.txt
run "update-source, ignorado que choca" fallback finish --update-source

fresh; shell_finish; run "abort tras finish" go finish --abort
# finish --abort vuelve a review/<src>, no al commit desde el que se abrió.
fresh_detached; shell_finish; run "abort tras finish, HEAD separado" go finish --abort
fresh --no-walk; shell_finish; run "abort tras finish whole" go finish --abort
fresh --step; shell_finish; run "abort tras finish step" go finish --abort
fresh; shell_finish --onto-source; run "abort tras onto-source" go finish --abort
fresh; behind; shell_finish --update-source; run "abort tras update-source" go finish --abort
fresh --step; behind; shell_finish --update-source; run "abort tras update-source step" go finish --abort
fresh; behind; git checkout -q -- src/f1.txt; git rm -q --cached brand-new.txt; rm -f brand-new.txt loose.txt
shell_finish --update-source; run "abort tras update-source sin ediciones" go finish --abort
fresh; behind
git review comments add --document local --text 'Nota privada.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
shell_finish --update-source; run "abort tras update-source con local" go finish --abort
fresh; behind
git review comments add --document shared --text 'Nota compartida.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
shell_finish --update-source; run "abort tras update-source con shared" go finish --abort
fresh; behind; shell_finish --update-source; git switch -q --discard-changes review/feature
run "abort de update-source desde la review" go finish --abort
fresh; behind; shell_finish --update-source; git switch -q --discard-changes main
run "abort de update-source desde otra rama" go finish --abort
fresh; behind; shell_finish --update-source; git commit -q --allow-empty -m 'corrección'
run "abort de update-source con un commit nuevo" go finish --abort
fresh; behind; shell_finish --update-source; git commit -q --allow-empty -m 'corrección'; git switch -q --discard-changes main
run "abort de update-source, commit y otra rama" fallback finish --abort
fresh; behind; shell_finish --update-source; git switch -q --discard-changes main
git worktree add -q "$W/wt-feature" feature
run "abort de update-source, origen en otro worktree" fallback finish --abort
git worktree remove --force "$W/wt-feature" 2>/dev/null || true
fresh
git review comments add --document local --text 'Nota privada.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
shell_finish; run "abort tras finish con local" go finish --abort
fresh
git review comments add --document shared --text 'Nota compartida.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
shell_finish; run "abort tras finish con shared" go finish --abort
fresh
git review comments add --document local --text 'Las dos.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
git review comments add --document shared --text 'También.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
shell_finish; run "abort tras finish con los dos" go finish --abort
fresh; shell_finish; run "abort con token tras finish" shell --expect-state BADTOKEN finish --abort

# resolve_abort_target: sin undo en HEAD, el abort busca entre las review/*.
fresh; run "abort sin finish, en la review" go finish --abort
fresh; git switch -q --discard-changes main; run "abort sin finish, fuera de una review" go finish --abort
fresh; shell_finish; GIT_REVIEW_GO_INNER=1 git review finish --abort >/dev/null 2>&1
run "segundo abort" go finish --abort
fresh; shell_finish; git switch -q --discard-changes review/feature
run "abort desde la rama de la review" go finish --abort
fresh --step; shell_finish; git switch -q --discard-changes review/feature
run "abort step desde la rama de la review" go finish --abort
fresh; shell_finish; git switch -q --discard-changes main
run "abort desde otra rama" go finish --abort
fresh; shell_finish --onto-source; git switch -q --discard-changes main
run "abort de onto-source desde otra rama" go finish --abort
fresh; shell_finish --onto-source; git switch -q --discard-changes review/feature
run "abort de onto-source desde la review" go finish --abort
fresh
git review comments add --document local --text 'Nota privada.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
shell_finish; git switch -q --discard-changes main
run "abort desde otra rama con local" go finish --abort
fresh; shell_finish; git commit -q --allow-empty -m 'nuevo en fixes'; git switch -q --discard-changes review/feature
run "abort desde la review, fixes avanzó" go finish --abort
fresh; shell_finish; git switch -q --discard-changes main; git branch -q -D review-fixes/feature
run "abort desde otra rama, fixes borrada" fallback finish --abort
fresh; shell_finish; git switch -q --discard-changes main; git worktree add -q "$W/wt-review" review/feature
run "abort con la review en otro worktree" fallback finish --abort
git worktree remove --force "$W/wt-review" 2>/dev/null || true

# El destino .review/comments.md distinto de la base de Shared: si no coincide
# la entrega queda pendiente (el código ya salió) y finish termina con error.
# Si el checkout puede convertir fines de línea (atributos o autocrlf), la
# comparación línea a línea sigue en el shell.
fresh_dest() { # fresh_dest <config local...>: feature con un comments.md
	cd "$W" || exit 1
	repo "$R" 1
	git switch -q feature; mkdir -p .review; printf 'Base.\nSegunda.\n' >.review/comments.md
	if [ -n "${ATTR:-}" ]; then printf '%s\n' "$ATTR" >.gitattributes; fi
	git add -A; git commit -q -m comentarios; git switch -q main
	while [ $# -gt 0 ]; do git config "$1" "$2"; shift 2; done
	git review start --offline feature >/dev/null 2>&1 || { echo "no arrancó"; exit 1; }
	printf 'edited\n' >>src/f1.txt
	git review comments add --document shared --text 'Nueva.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
}
fresh_dest core.autocrlf true; REFRESH=1 run "destino con CRLF de autocrlf" fallback finish
fresh_dest core.autocrlf input; sed -i 's/$/\r/' .review/comments.md
run "destino con CRLF y autocrlf=input" fallback finish
ATTR=".review/comments.md text eol=crlf" fresh_dest; run "destino con eol=crlf" fallback finish
ATTR='.review/comments.md -text' fresh_dest; sed -i 's/$/\r/' .review/comments.md
run "destino con CRLF y -text" go-error finish
fresh_dest; sed -i 's/$/\r/' .review/comments.md
run "destino con CRLF sin conversión" go-error finish
ATTR='.review/comments.md text eol=crlf' fresh_dest; printf 'Base.\r\nSegunda.' >.review/comments.md
run "destino CRLF sin el LF final" fallback finish
fresh_dest; printf 'Editado a mano.\n' >>.review/comments.md
run "destino editado" go-error finish
fresh; printf 'Propio.\n' >.review/comments.md; git review comments add --document shared --text 'Nueva.' >/dev/null 2>&1
run "destino nuevo sin base" go-error finish
fresh; git config core.autocrlf true; REFRESH=1 run "con autocrlf y archivos LF" go finish

# Una segunda review del mismo contexto: el primer finish (del shell) deja un
# resultado, que el segundo encadena como previous_result y el undo restaura.
second() {
	fresh
	git review comments add --document local --text 'Primera.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
	git review comments add --document shared --text 'Primera compartida.' >/dev/null 2>&1 || { echo "comments add shared falló"; exit 1; }
	shell_finish
	git commit -q -m 'fixes de la primera'
	git switch -q main
	git review clean feature >/dev/null 2>&1 || { echo "clean falló"; exit 1; }
	git review start --offline "$@" feature >/dev/null 2>&1 || { echo "segunda review no arrancó"; exit 1; }
	printf 'otra\n' >>src/f1.txt
	git review comments add --document local --text 'Segunda.' >/dev/null 2>&1 || { echo "comments add local falló"; exit 1; }
}
prior_manifest() { # el manifest del resultado que apunta current antes del segundo finish
	local d; d=$(git rev-parse --absolute-git-dir)/review-comments/results
	d=$(dirname "$(ls "$d"/*/current)")
	printf '%s/%s/manifest\n' "$d" "$(cat "$d/current")"
}
second; run "segundo finish" go finish
second --no-walk; git review comments add --document shared --text 'Segunda compartida.' >/dev/null 2>&1
run "segundo finish con shared" go finish
second --step; run "segundo finish, step" go finish
second; run "segundo finish, onto-source" go finish --onto-source
second; m=$(prior_manifest); printf 'previous_result\tzzz\n' >>"$m"
run "segundo finish, previous_result anterior repetido" go finish
second; m=$(prior_manifest); printf 'session\tzzz\n' >>"$m"
run "segundo finish, sesión anterior repetida" fallback finish
second; m=$(prior_manifest); sed -i '/^session/d' "$m"
run "segundo finish, anterior sin sesión" go finish
second; shell_finish; run "abort del segundo finish" go finish --abort
second; shell_finish; git switch -q --discard-changes main
run "abort del segundo finish desde otra rama" go finish --abort
second; m=$(prior_manifest); shell_finish; sed -i "s/^context\t.*/context\t0123456789012345678901234567890123456789/" "$m"
run "abort, resultado anterior de otro contexto" fallback finish --abort
second; m=$(prior_manifest); shell_finish; rm "$m"
run "abort, resultado anterior sin manifest" fallback finish --abort
second; shell_finish; GIT_REVIEW_GO_INNER=1 git review finish --abort >/dev/null 2>&1
run "finish tras el abort del segundo" go finish

fresh; printf 'build/\n*.log\n' >.git/info/exclude; mkdir -p build; printf 'x\n' >build/out.txt; printf 'l\n' >debug.log
# El árbol de feature tiene café.txt. La clave pliega sólo a-z, como awk con
# LC_ALL=C, así que el caso sigue en Go también con core.ignorecase.
run "con ignorados que no chocan" go finish
fresh; printf 'docs/f1.txt\n' >.git/info/exclude; git rm -q --cached docs/f1.txt
run "ignorado que choca con el destino" fallback finish

# El preflight no ve el choque: el archivo sigue trackeado hasta el post-commit.
fresh
cat >.git/hooks/post-commit <<'EOF'
#!/bin/sh
printf 'src/f3.txt\n' >>.git/info/exclude
git rm -q --cached -- src/f3.txt
EOF
chmod +x .git/hooks/post-commit
run "ignorado que aparece en el commit" go-error finish

# El commit de sesión mueve la rama de origen. Hay que releerla antes del switch.
fresh
cat >.git/hooks/post-commit <<'EOF'
#!/bin/sh
git update-ref refs/heads/feature "$(git rev-parse 'feature^')"
EOF
chmod +x .git/hooks/post-commit
run "onto-source, el origen se mueve en el commit" go-error finish --onto-source

fresh; git switch -q --discard-changes main
run "fuera de una review" fallback finish
fresh; git config branch.review/feature.reviewworkspacepath "$W/no-such-workspace"
run "workspace administrado" go finish
fresh --step; git config branch.review/feature.reviewstep 1
: >"$W/go.log"
git review finish >"$W/go.out" 2>"$W/go.err"; gorc=$?
legacy='error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review abort'
if [ "$gorc" = 1 ] && [ ! -s "$W/go.out" ] && [ "$(cat "$W/go.err")" = "$legacy" ] && grep -q '^go' "$W/go.log"; then
	printf 'ok    %-44s %s\n' "step reviewstep numerico" "$(cat "$W/go.log")"
else
	fails=$((fails + 1))
	printf 'FALLA %-44s rc=%s log=%s\n' "step reviewstep numerico" "$gorc" "$(cat "$W/go.log")"
	cat "$W/go.err"
fi
fresh; mkdir -p nested && git -C nested init -q && printf 'n\n' >nested/n.txt
run "repo anidado sin trackear" fallback finish
fresh; git branch -q review-fixes/feature HEAD
run "review-fixes ya existe" fallback finish

fresh; run "finish -h" go finish -h
fresh; run "finish --force" go finish --force
fresh; run "finish --resume" go finish --resume
fresh; run "finish --workspace" go finish --workspace
fresh; run "finish --abort --force" go finish --abort --force
fresh; shell_finish; run "resume tras un finish, en fixes" go finish --resume
fresh; shell_finish; git switch -q --discard-changes review/feature
run "resume en la review tras un finish" go finish --resume
fresh; git config branch.review/feature.reviewresume conflict
run "resume de un conflicto" "fallback=resume de un conflicto" finish --resume
fresh; shell_finish; printf 'x\n' >>src/f1.txt
run "abort con el árbol sucio" go finish --abort
fresh; shell_finish; printf 'x\n' >>src/f1.txt
run "abort --force con el árbol sucio" go finish --abort --force
fresh; shell_finish; git commit -q --allow-empty -m 'nuevo en fixes'
run "abort --force con un commit en fixes" go finish --abort --force
fresh; run "workspace --resume sin pending" go finish --workspace --resume
fresh; shell_finish; run "workspace --resume tras finish" go finish --workspace --resume
fresh; run "argumento inesperado" go finish --bogus
# El screen los rechaza en Go con el mismo «unknown option» del shell.
fresh; run "argumento @{}" go finish '@{1}'
fresh; run "argumento *" go finish '*'
fresh; run "argumento con comillas" go finish 'a "b"'

cd "$W" || exit 1
repo "$R" 1
git review compare main feature >/dev/null 2>&1 || { echo "compare no arrancó"; exit 1; }
run "compare" go finish
run "compare, --onto-source" go finish --onto-source
run "compare, --update-source" go finish --update-source
run "compare, --expect-state" go --expect-state TOKEN finish
cd "$W" || exit 1
repo "$R" 1
git review compare --step main feature >/dev/null 2>&1 || { echo "compare --step no arrancó"; exit 1; }
run "compare --step" go finish
# Metadatos faltantes: los dos rechazos del shell, antes de escribir.
fresh; git config --unset branch.review/feature.reviewtip
run "sin reviewtip" go finish
fresh; git config --unset branch.review/feature.reviewsource
run "sin reviewsource" go finish

echo "fallas: $fails"
[ "$fails" -eq 0 ]
