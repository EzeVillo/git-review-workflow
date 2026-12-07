#!/usr/bin/env sh
# Arma en <dest> una copia de bin/ de este checkout con el dispatcher en Go.
#   stub: bin/git-review sigue en shell, con un gancho (stub-hook.sh) que le
#         pasa la llamada a git-review-go, que queda al lado. Es lo que corre Bats.
#   go:   el binario Go es git-review y el de shell queda como git-review.sh,
#         que Go usa para lo que no cubre. Es la variante más rápida.
# No toca este checkout: <dest> no puede existir ni quedar dentro de él.
#
# Uso: make-overlay.sh <stub|go> <binario> <dest>
set -eu
if [ "$#" -ne 3 ]; then
	echo "usage: $0 <stub|go> <binary> <dest>" >&2
	exit 2
fi
layout=$1 binary=$2 dest=$3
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
cp -R "$root/bin/." "$dest/"
ext=''
case "$binary" in *.exe) ext=.exe ;; esac
case "$layout" in
stub)
	cp "$binary" "$dest/git-review-go$ext"
	awk -v hook="$here/stub-hook.sh" '
		{ print }
		!done && $0 == "set -eu" { while ((getline line < hook) > 0) print line; done = 1 }
	' "$root/bin/git-review" >"$dest/git-review"
	grep -q GIT_REVIEW_GO_INNER "$dest/git-review" || {
		echo "error: the hook found no 'set -eu' line in bin/git-review" >&2
		exit 1
	}
	;;
go)
	mv "$dest/git-review" "$dest/git-review.sh"
	cp "$binary" "$dest/git-review$ext"
	;;
esac
chmod +x "$dest"/git-review*
