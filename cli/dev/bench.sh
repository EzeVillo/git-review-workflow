#!/usr/bin/env bash
# Tiempos de tres instalaciones de la CLI sobre el mismo repo descartable:
#   shell = bin/ de este checkout, tal cual
#   stub  = bin/git-review en shell que le pasa la llamada a Go (make-overlay.sh stub)
#   go    = el binario Go como git-review (make-overlay.sh go)
# Antes de medir comprueba que las tres den la misma salida. next/prev se
# alternan para que el cursor vuelva a su lugar; el token de --expect-state se
# calcula antes de cada llamada, fuera de la medición. Pensado para Windows,
# donde está el costo; en Linux usa el binario linux-amd64.
#
# Requiere build/ (build.sh) y python para las medianas.
# Uso: bench.sh <muestras> <dir-de-trabajo>   (BENCH_ONLY=step|continue|panel|start|start-net|abort|finish|draft|comments-add: sólo ese caso)
set -eu
N=$1 OUT=$2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
root=$(CDPATH='' cd -- "$here/../.." && pwd)
binary="$here/../build/git-review-go-linux-amd64"
case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*) binary="$here/../build/git-review-go.exe" ;; esac
rm -rf "$OUT"; mkdir -p "$OUT"
# Ruta POSIX: en Git Bash, un C:/... partiría el PATH (':' separa entradas).
OUT=$(CDPATH='' cd -- "$OUT" && pwd)
sh "$here/make-overlay.sh" stub "$binary" "$OUT/stub"
sh "$here/make-overlay.sh" go "$binary" "$OUT/go"
declare -A BIN=([shell]="$root/bin" [stub]="$OUT/stub" [go]="$OUT/go")

export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$OUT/global.config" GIT_TERMINAL_PROMPT=0 LC_ALL=C
# Fechas fijas: el commit de save (y el continue-guard que lo nombra) da el mismo id en cada variante.
export GIT_AUTHOR_DATE='2026-01-02T03:04:05Z' GIT_COMMITTER_DATE='2026-01-02T03:04:05Z'
git config --global user.name b; git config --global user.email b@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"

gr() { local v=$1; shift; PATH="${BIN[$v]}:$PATH" git review "$@"; }
for v in shell stub go; do # cada variante tiene que usar su propio git-review
	[ "$(PATH="${BIN[$v]}:$PATH" command -v git-review)" = "${BIN[$v]}/git-review" ] || { echo "git-review de $v no sale de ${BIN[$v]}" >&2; exit 2; }
done
token() { gr go status --porcelain | sed -n 's/^guard\t//p'; }
# timed <variante> <salida> <args...>: imprime los segundos de una llamada.
timed() {
	local v=$1 out=$2 t0 t1; shift 2
	t0=$EPOCHREALTIME; gr "$v" "$@" >"$out" 2>&1 || true; t1=$EPOCHREALTIME
	awk -v a="$t0" -v b="$t1" 'BEGIN { printf "%.4f", b - a }'
}
same() { # same <escenario> <prefijo>: compara las salidas de las tres variantes
	if cmp -s "$OUT/$2-shell.out" "$OUT/$2-stub.out" && cmp -s "$OUT/$2-shell.out" "$OUT/$2-go.out"; then
		echo "$1: salidas idénticas"
	else
		echo "$1: SALIDAS DISTINTAS"
	fi
}

# measure <escenario> <args...>: un verbo de sólo lectura.
measure() {
	local sc=$1 v; shift
	for v in shell stub go; do timed "$v" "$OUT/m-$v.out" "$@" >/dev/null; done
	same "$sc" m
	for _ in $(seq "$N"); do for v in shell stub go; do
		printf '%s\t%s\t%s\n' "$sc" "$v" "$(timed "$v" /dev/null "$@")" >>"$OUT/times.tsv"
	done; done
}

# navigate <escenario> <con-token:0|1> [porcelain:1|0]: next y prev, alternados.
navigate() {
	local sc=$1 tok=$2 pc=${3:-1} v verb
	nav_args() {
		if [ "$tok" = 1 ]; then printf '%s\n' --expect-state "$(token)"; fi
		printf '%s\n' "$1"
		if [ "$pc" = 1 ]; then printf '%s\n' --porcelain; fi
	}
	for v in shell stub go; do for verb in next prev; do
		mapfile -t a < <(nav_args "$verb"); timed "$v" "$OUT/$verb-$v.out" "${a[@]}" >/dev/null
	done; done
	same "$sc (next)" next; same "$sc (prev)" prev
	for _ in $(seq "$N"); do for v in shell stub go; do for verb in next prev; do
		mapfile -t a < <(nav_args "$verb")
		printf '%s\t%s\t%s\n' "$sc" "$v" "$(timed "$v" /dev/null "${a[@]}")" >>"$OUT/times.tsv"
	done; done; done
}

# save_cycle <escenario> <con-token:0|1>: save medido y continue sin medir,
# así cada vuelta guarda la misma review con las mismas ediciones.
save_cycle() {
	local sc=$1 tok=$2 v
	save_args() {
		if [ "$tok" = 1 ]; then printf '%s\n' --expect-state "$(token)" save --porcelain; else printf '%s\n' save; fi
	}
	for v in shell stub go; do
		mapfile -t a < <(save_args); timed "$v" "$OUT/save-$v.out" "${a[@]}" >/dev/null
		gr go continue >/dev/null 2>&1
	done
	same "$sc" save
	for _ in $(seq "$N"); do for v in shell stub go; do
		mapfile -t a < <(save_args)
		printf '%s\t%s\t%s\n' "$sc" "$v" "$(timed "$v" /dev/null "${a[@]}")" >>"$OUT/times.tsv"
		gr go continue >/dev/null 2>&1
	done; done
}

# continue_cycle <escenario> <con-token:0|1>: save sin medir y continue medido.
# El token de continue es el continue-guard de list, no el guard de status.
continue_cycle() {
	local sc=$1 tok=$2 v
	cont_args() {
		if [ "$tok" = 1 ]; then
			printf '%s
' --expect-state "$(gr go list --porcelain | sed -n 's/^continue-guard	//p')" continue --porcelain
		else printf '%s
' continue; fi
	}
	for v in shell stub go; do
		gr go save >/dev/null 2>&1
		mapfile -t a < <(cont_args); timed "$v" "$OUT/cont-$v.out" "${a[@]}" >/dev/null
	done
	same "$sc" cont
	for _ in $(seq "$N"); do for v in shell stub go; do
		gr go save >/dev/null 2>&1
		mapfile -t a < <(cont_args)
		printf '%s	%s	%s
' "$sc" "$v" "$(timed "$v" /dev/null "${a[@]}")" >>"$OUT/times.tsv"
	done; done
}

repo "$OUT/r" 1
if [ "${BENCH_ONLY:-}" = panel ]; then
gr shell start --offline feature >/dev/null 2>&1
measure "list --porcelain" list --porcelain
measure "config --porcelain" config --porcelain
measure "comments paths --porcelain" comments paths --porcelain
measure "comments status --porcelain" comments status --porcelain
elif [ "${BENCH_ONLY:-}" = continue ]; then
gr shell start --offline feature >/dev/null 2>&1
printf 'edited
' >>src/f1.txt; printf 'new
' >brand-new.txt; git add brand-new.txt; printf 'u
' >loose.txt
continue_cycle "continue (humano)" 0
continue_cycle "--expect-state TOKEN continue --porcelain" 1
elif [ "${BENCH_ONLY:-}" = start ]; then
# Un start --offline medido y un abort sin medir, para volver a la rama.
for v in shell stub go; do
	timed "$v" "$OUT/start-$v.out" start --offline feature >/dev/null
	gr shell abort >/dev/null 2>&1
done
same "start --offline" start
for _ in $(seq "$N"); do for v in shell stub go; do
	printf '%s\t%s\t%s\n' "start --offline" "$v" "$(timed "$v" /dev/null start --offline feature)" >>"$OUT/times.tsv"
	gr shell abort >/dev/null 2>&1
done; done
elif [ "${BENCH_ONLY:-}" = abort ]; then
# Un start sin medir y el abort medido. El árbol queda limpio para el siguiente.
for v in shell stub go; do
	gr shell start --offline feature >/dev/null 2>&1
	timed "$v" "$OUT/abort-$v.out" abort >/dev/null
done
same "abort" abort
for _ in $(seq "$N"); do for v in shell stub go; do
	gr shell start --offline feature >/dev/null 2>&1
	printf '%s\t%s\t%s\n' "abort" "$v" "$(timed "$v" /dev/null abort)" >>"$OUT/times.tsv"
done; done
elif [ "${BENCH_ONLY:-}" = finish ]; then
# Un start y la edición sin medir, el finish medido, y finish --abort más abort
# sin medir. --abort vuelve a la review con las ediciones; sin el abort de la
# review, el start siguiente no arranca.
for v in shell stub go; do
	gr shell start --offline feature >/dev/null 2>&1
	printf 'edited\n' >>src/f1.txt
	timed "$v" "$OUT/finish-$v.out" finish >/dev/null
	gr shell finish --abort >/dev/null 2>&1
	gr shell abort >/dev/null 2>&1
done
same "finish" finish
for _ in $(seq "$N"); do for v in shell stub go; do
	gr shell start --offline feature >/dev/null 2>&1
	printf 'edited\n' >>src/f1.txt
	printf '%s\t%s\t%s\n' "finish" "$v" "$(timed "$v" /dev/null finish)" >>"$OUT/times.tsv"
	gr shell finish --abort >/dev/null 2>&1
	gr shell abort >/dev/null 2>&1
done; done
elif [ "${BENCH_ONLY:-}" = draft ]; then
# Un esqueleto --offline fresco (el archivo se borra fuera del timer) y un
# --build sobre la misma copia ya llena. El repo no tiene remoto: --offline
# lee refs/heads. stdout y stderr se comparan aparte: el shell escribe la
# línea humana entre dos notas de stderr, y Go junta stderr antes de stdout.
draft_cap() { # draft_cap <variante> <prefijo> <args...>
	local v=$1 pre=$2
	shift 2
	gr "$v" "$@" >"$OUT/$pre-$v.out" 2>"$OUT/$pre-$v.err" || true
}
draft_same() { # draft_same <escenario> <prefijo>
	local label=$1 pre=$2
	if cmp -s "$OUT/$pre-shell.out" "$OUT/$pre-stub.out" && cmp -s "$OUT/$pre-shell.out" "$OUT/$pre-go.out" &&
		cmp -s "$OUT/$pre-shell.err" "$OUT/$pre-stub.err" && cmp -s "$OUT/$pre-shell.err" "$OUT/$pre-go.err"; then
		echo "$label: salidas idénticas"
	else
		echo "$label: SALIDAS DISTINTAS"
	fi
}
gd=$(git rev-parse --git-dir)
mkdir -p "$OUT/keep" "$gd/review-walkthrough"
{
	printf '# Walkthrough\n\n## Heads-up\n\nNada delicado.\n\n'
	git -c core.quotePath=false diff --name-only main feature | grep -v '^\.review/' |
		awk '{ printf "## %d. %s\nwhy %s\n\n", NR, $0, $0 }'
} >"$OUT/keep/filled.md"
for v in shell stub go; do
	rm -f "$gd/review-walkthrough/feature.md"
	draft_cap "$v" draft walkthrough draft --offline feature
done
draft_same "draft --offline" draft
for _ in $(seq "$N"); do for v in shell stub go; do
	rm -f "$gd/review-walkthrough/feature.md"
	printf '%s\t%s\t%s\n' "draft --offline" "$v" "$(timed "$v" /dev/null walkthrough draft --offline feature)" >>"$OUT/times.tsv"
done; done
for v in shell stub go; do
	cp "$OUT/keep/filled.md" "$gd/review-walkthrough/feature.md"
	draft_cap "$v" build walkthrough draft --build --offline feature
done
draft_same "draft --build" build
for _ in $(seq "$N"); do for v in shell stub go; do
	cp "$OUT/keep/filled.md" "$gd/review-walkthrough/feature.md"
	printf '%s\t%s\t%s\n' "draft --build" "$v" "$(timed "$v" /dev/null walkthrough draft --build --offline feature)" >>"$OUT/times.tsv"
done; done
elif [ "${BENCH_ONLY:-}" = comments-add ]; then
# Un comments add --document local medido sobre una sesión ya creada (el
# primer comentario se escribe antes, sin medir). Entre muestras se deshace
# sin medir: el documento vuelve a la copia guardada, así cada llamada agrega
# la misma entrada al mismo documento.
gr shell start --offline feature >/dev/null 2>&1
gr shell comments add --document local --text 'primero' >/dev/null
doc=$(gr shell comments add --document local --text 'segundo')
cp "$doc" "$OUT/keep-local.md"
for v in shell stub go; do
	cp "$OUT/keep-local.md" "$doc"
	timed "$v" "$OUT/cadd-$v.out" comments add --document local --text 'medido' >/dev/null
done
same "comments add --document local" cadd
for _ in $(seq "$N"); do for v in shell stub go; do
	cp "$OUT/keep-local.md" "$doc"
	printf '%s\t%s\t%s\n' "comments add --document local" "$v" "$(timed "$v" /dev/null comments add --document local --text 'medido')" >>"$OUT/times.tsv"
done; done
cp "$OUT/keep-local.md" "$doc"
gr shell abort >/dev/null 2>&1
elif [ "${BENCH_ONLY:-}" = start-net ]; then
# Un start contra un remoto local medido, y un abort sin medir para volver
# a la rama. El bare queda fuera del clon: start no mueve sus refs.
git init --quiet --bare "$OUT/origin.git"
git remote add origin "$OUT/origin.git"
git push --quiet origin main feature
for v in shell stub go; do
	timed "$v" "$OUT/startnet-$v.out" start feature >/dev/null
	gr shell abort >/dev/null 2>&1
done
same "start (red)" startnet
for _ in $(seq "$N"); do for v in shell stub go; do
	printf '%s\t%s\t%s\n' "start (red)" "$v" "$(timed "$v" /dev/null start feature)" >>"$OUT/times.tsv"
	gr shell abort >/dev/null 2>&1
done; done
elif [ "${BENCH_ONLY:-}" != step ]; then
gr shell start --offline feature >/dev/null 2>&1
measure "status --porcelain (walk)" status --porcelain
navigate "--expect-state TOKEN next/prev --porcelain" 1
navigate "next/prev --porcelain" 0
measure "list --porcelain" list --porcelain
measure "config --porcelain" config --porcelain
measure "comments paths --porcelain" comments paths --porcelain
measure "comments status --porcelain" comments status --porcelain
printf 'edited\n' >>src/f1.txt; printf 'new\n' >brand-new.txt; git add brand-new.txt; printf 'u\n' >loose.txt
save_cycle "save (humano)" 0
save_cycle "--expect-state TOKEN save --porcelain" 1
continue_cycle "continue (humano)" 0
continue_cycle "--expect-state TOKEN continue --porcelain" 1
gr shell abort >/dev/null 2>&1
rm -f brand-new.txt loose.txt # abort las deja sin trackear y start no arrancaría
gr shell start --offline --no-walk feature >/dev/null 2>&1
measure "status --porcelain (whole)" status --porcelain
gr shell abort >/dev/null 2>&1
fi
if [ "${BENCH_ONLY:-}" != continue ] && [ "${BENCH_ONLY:-}" != panel ] && [ "${BENCH_ONLY:-}" != start ] && [ "${BENCH_ONLY:-}" != start-net ] && [ "${BENCH_ONLY:-}" != abort ] && [ "${BENCH_ONLY:-}" != finish ] && [ "${BENCH_ONLY:-}" != draft ] && [ "${BENCH_ONLY:-}" != comments-add ]; then
gr shell start --offline --step feature >/dev/null 2>&1
measure "status --porcelain (step)" status --porcelain
navigate "--expect-state TOKEN next/prev --porcelain (step)" 1
navigate "next/prev humano (step)" 0 0
printf 'edited\n' >>src/f1.txt; printf 'new\n' >brand-new.txt; git add brand-new.txt; printf 'u\n' >loose.txt
save_cycle "--expect-state TOKEN save --porcelain (step)" 1
fi

python -I - "$OUT/times.tsv" <<'EOF'
import sys, statistics as st, collections
d = collections.defaultdict(list)
for l in open(sys.argv[1], encoding="utf-8"):
    sc, v, t = l.rstrip("\n").split("\t"); d[(sc, v)].append(float(t) * 1000)
for sc in dict.fromkeys(k[0] for k in d):
    base = st.median(d[(sc, "shell")])
    row = [f"{v} {st.median(d[(sc, v)]):6.0f} ms ({(st.median(d[(sc, v)]) / base - 1) * 100:+.0f} %)" for v in ("shell", "stub", "go")]
    print(f"{sc}\n    " + "   ".join(row) + f"   (n={len(d[(sc, 'shell')])})")
EOF
