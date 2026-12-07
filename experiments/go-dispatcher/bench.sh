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
# Uso: bench.sh <muestras> <dir-de-trabajo>
set -eu
N=$1 OUT=$2
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
root=$(CDPATH='' cd -- "$here/../.." && pwd)
binary="$here/build/git-review-go-linux-amd64"
case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*) binary="$here/build/git-review-go.exe" ;; esac
rm -rf "$OUT"; mkdir -p "$OUT"
sh "$here/make-overlay.sh" stub "$binary" "$OUT/stub"
sh "$here/make-overlay.sh" go "$binary" "$OUT/go"
declare -A BIN=([shell]="$root/bin" [stub]="$OUT/stub" [go]="$OUT/go")

export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$OUT/global.config" GIT_TERMINAL_PROMPT=0 LC_ALL=C
git config --global user.name b; git config --global user.email b@example.invalid
git config --global core.autocrlf false; git config --global init.defaultBranch main
eval "$(sed -n '/^walkthrough()/,/^}/p;/^repo()/,/^}/p' "$here/parity-status.sh")"

gr() { local v=$1; shift; PATH="${BIN[$v]}:$PATH" git review "$@"; }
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
	local sc=$1 v i; shift
	for v in shell stub go; do timed "$v" "$OUT/m-$v.out" "$@" >/dev/null; done
	same "$sc" m
	for i in $(seq "$N"); do for v in shell stub go; do
		printf '%s\t%s\t%s\n' "$sc" "$v" "$(timed "$v" /dev/null "$@")" >>"$OUT/times.tsv"
	done; done
}

# navigate <escenario> <con-token:0|1>: next y prev, alternados.
navigate() {
	local sc=$1 tok=$2 v i verb
	nav_args() { if [ "$tok" = 1 ]; then printf '%s\n' --expect-state "$(token)"; fi; printf '%s\n' "$1" --porcelain; }
	for v in shell stub go; do for verb in next prev; do
		mapfile -t a < <(nav_args "$verb"); timed "$v" "$OUT/$verb-$v.out" "${a[@]}" >/dev/null
	done; done
	same "$sc (next)" next; same "$sc (prev)" prev
	for i in $(seq "$N"); do for v in shell stub go; do for verb in next prev; do
		mapfile -t a < <(nav_args "$verb")
		printf '%s\t%s\t%s\n' "$sc" "$v" "$(timed "$v" /dev/null "${a[@]}")" >>"$OUT/times.tsv"
	done; done; done
}

repo "$OUT/r" 1
gr shell start --offline feature >/dev/null 2>&1
measure "status --porcelain (walk)" status --porcelain
navigate "--expect-state TOKEN next/prev --porcelain" 1
navigate "next/prev --porcelain" 0
measure "list --porcelain (verbo en shell)" list --porcelain
gr shell abort >/dev/null 2>&1
gr shell start --offline --no-walk feature >/dev/null 2>&1
measure "status --porcelain (whole)" status --porcelain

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
