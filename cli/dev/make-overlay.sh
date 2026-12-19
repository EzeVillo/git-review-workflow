#!/usr/bin/env sh
# Arma en <dest> una copia de bin/ de este checkout con el dispatcher en Go.
#   stub: bin/git-review sigue en shell, con un gancho (stub-hook.sh) que le
#         pasa la llamada a git-review-go, que queda al lado. Es lo que corre Bats.
#   go:   el binario Go es git-review y el de shell queda como git-review.sh,
#         que Go usa para lo que no cubre. Es la variante más rápida.
# Con <ruta>, la variante stub no copia el binario: el gancho lo busca en esa ruta
# absoluta. Así bin/ conserva los mismos archivos que el original, y una copia
# del dispatcher (la de un instalador, la de dispatcher.bats) también pasa por Go.
# No toca este checkout: <dest> no puede existir ni quedar dentro de él.
#
# Uso: make-overlay.sh <stub|go> <binario> <dest> [<ruta>]
set -eu
if [ "$#" -ne 3 ] && { [ "$#" -ne 4 ] || [ "$1" != stub ]; }; then
	echo "usage: $0 <stub|go> <binary> <dest> [<path>]" >&2
	exit 2
fi
layout=$1 binary=$2 dest=$3 remote=${4:-}
case "$remote" in
'') ;;
/*[!A-Za-z0-9/._-]* | [!/]*) echo "error: unusable binary path: $remote" >&2; exit 2 ;;
esac
# shellcheck disable=SC1007 # CDPATH= empties CDPATH for this cd
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# shellcheck disable=SC1007
root=$(CDPATH= cd -- "$here/../.." && pwd)
case "$layout" in
stub | go) ;;
*) echo "error: layout must be stub or go" >&2; exit 2 ;;
esac
[ -f "$binary" ] || { echo "error: no binary at $binary (run build.sh)" >&2; exit 1; }
[ ! -e "$dest" ] || { echo "error: $dest already exists" >&2; exit 1; }
mkdir -p "$dest"
# shellcheck disable=SC1007
dest=$(CDPATH= cd -- "$dest" && pwd)
case "$dest/" in
"$root"/*)
	rmdir "$dest"
	echo "error: $dest is inside this checkout" >&2
	exit 1
	;;
esac
# El oráculo es el bin/ del tag v0.11.0, no el de este checkout: así se puede
# borrar bin/ del árbol sin perder la referencia en shell.
oracle=$(mktemp -d)
trap 'rm -rf "$oracle"' EXIT
# Con MSYS_NO_PATHCONV el git de Windows no abre un -C en forma /c/.
archive_root=$root
archive_out=$oracle/src.tar
if command -v cygpath >/dev/null 2>&1; then
	archive_root=$(cygpath -w "$root")
	archive_out=$(cygpath -w "$oracle/src.tar")
fi
git -C "$archive_root" archive -o "$archive_out" v0.11.0 bin
tar -xf "$oracle/src.tar" -C "$oracle"
cp -R "$oracle/bin/." "$dest/"
ext=''
case "$binary" in *.exe) ext=.exe ;; esac
case "$layout" in
stub)
	[ -n "$remote" ] || cp "$binary" "$dest/git-review-go$ext"
	awk -v hook="$here/stub-hook.sh" -v remote="$remote" '
		{ print }
		!done && $0 == "set -eu" {
			while ((getline line < hook) > 0) {
				if (line ~ /^\t_go_bin=/) line = "\t_go_bin=\047" remote "\047"
				print line
			}
			done = 1
		}
	' "$oracle/bin/git-review" >"$dest/git-review"
	grep -q GIT_REVIEW_GO_INNER "$dest/git-review" || {
		echo "error: the hook found no 'set -eu' line in bin/git-review" >&2
		exit 1
	}
	grep -Fxq "	_go_bin='$remote'" "$dest/git-review" || {
		echo "error: the hook did not take the binary path" >&2
		exit 1
	}
	;;
go)
	mv "$dest/git-review" "$dest/git-review.sh"
	cp "$binary" "$dest/git-review$ext"
	;;
esac
chmod +x "$dest"/git-review*
