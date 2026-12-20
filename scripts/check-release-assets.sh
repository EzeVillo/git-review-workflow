#!/bin/sh
# Comprueba que un directorio de `cli/build.sh --all` tiene los siete assets,
# que SHA256SUMS los cubre exactamente, que cada tar.gz trae el binario, LICENSE
# y completions/, y que cada zip trae sólo el binario y LICENSE. No publica nada.
set -eu

if [ $# -ne 1 ]; then
	echo "usage: $0 <dist-dir>" >&2
	exit 1
fi

dist=$1
sums="$dist/SHA256SUMS"
[ -s "$sums" ] || {
	echo "error: missing or empty $sums" >&2
	exit 1
}

# La versión sale del nombre, no de otro archivo: el directorio tiene que ser
# coherente aunque se haya copiado solo.
version=$(sed -nE 's/^[^ ]+ [ *]git-review_([0-9]+\.[0-9]+\.[0-9]+)_.*/\1/p' "$sums" | head -n 1)
case "$version" in
[0-9]*.[0-9]*.[0-9]*) ;;
*)
	echo "error: SHA256SUMS does not name a git-review_X.Y.Z asset" >&2
	exit 1
	;;
esac

assets="git-review_${version}_darwin_arm64.tar.gz
git-review_${version}_darwin_amd64.tar.gz
git-review_${version}_linux_amd64.tar.gz
git-review_${version}_linux_arm64.tar.gz
git-review_${version}_linux_armv6.tar.gz
git-review_${version}_windows_amd64.zip
git-review_${version}_windows_arm64.zip"

for asset in $assets; do
	if [ ! -s "$dist/$asset" ]; then
		echo "error: missing or empty release asset: $asset" >&2
		exit 1
	fi
done

# Cada nombre es una palabra. Hay que partir $assets.
# shellcheck disable=SC2086
expected=$(printf '%s\n' $assets | sort)
covered=$(sed -E 's#^[0-9a-fA-F]+[[:space:]]+\*?##' "$sums" | sort)
if [ "$covered" != "$expected" ]; then
	echo "error: SHA256SUMS does not cover exactly the seven release assets" >&2
	echo "expected:" >&2
	printf '%s\n' "$expected" >&2
	echo "covered:" >&2
	printf '%s\n' "$covered" >&2
	exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
	(cd "$dist" && sha256sum --check SHA256SUMS)
elif command -v shasum >/dev/null 2>&1; then
	# shasum -c acepta el mismo formato de dos espacios que sha256sum.
	(cd "$dist" && shasum -a 256 -c SHA256SUMS)
else
	echo "error: sha256sum or shasum is required to check SHA256SUMS" >&2
	exit 1
fi

list_tar() {
	# El directorio completions/ entra solo. La lista que se compara es de archivos.
	# GNU tar reads the C: of a Windows path as a remote host: hence the input.
	tar -tzf - <"$1" | sed -e 's#^\./##' -e '/\/$/d' | sort
}

list_zip() {
	if command -v unzip >/dev/null 2>&1; then
		unzip -Z1 "$1" | sed 's#^\./##' | sort
	else
		# Git Bash may come without unzip. The tar.exe of Windows reads a zip too.
		"${SYSTEMROOT:-}/System32/tar.exe" -tf - <"$1" | tr -d '\r' | sed 's#^\./##' | sort
	fi
}

want_tar=$(printf '%s\n' \
	LICENSE \
	completions/git-review-workflow.bash \
	completions/git-review-workflow.fish \
	completions/git-review-workflow.zsh \
	git-review | sort)
want_zip=$(printf '%s\n' LICENSE git-review.exe | sort)
for asset in $assets; do
	case "$asset" in
	*.tar.gz) got=$(list_tar "$dist/$asset") ; want=$want_tar ;;
	*.zip) got=$(list_zip "$dist/$asset") ; want=$want_zip ;;
	esac
	if [ "$got" != "$want" ]; then
		echo "error: $asset has an unexpected file list" >&2
		echo "found:" >&2
		printf '%s\n' "$got" >&2
		exit 1
	fi
done

echo "release assets ok ($version)"
