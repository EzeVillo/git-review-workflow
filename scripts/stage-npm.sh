#!/bin/sh
# Copia los siete binarios de una corrida de `cli/build.sh --all` a npm/binaries,
# que es donde el lanzador npm/git-review los busca. Lo corre release.yml antes
# de `npm publish`. No publica nada.
set -eu

if [ $# -ne 1 ]; then
	echo "usage: $0 <dist-dir>" >&2
	exit 1
fi

# shellcheck disable=SC1007
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# shellcheck disable=SC1007
repo=$(CDPATH= cd -- "$here/.." && pwd)
dist=$1
version=$(sed -nE 's/^const cliVersion = "([^"]*)"/\1/p' "$repo/cli/version.go")
case "$version" in
[0-9]*.[0-9]*.[0-9]*) ;;
*)
	echo "error: cli/version.go has no bare cliVersion" >&2
	exit 1
	;;
esac

dest=$repo/npm/binaries
rm -rf "$dest"
mkdir -p "$dest"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

take_tar() {
	suffix=$1
	name=$2
	asset="$dist/git-review_${version}_${suffix}.tar.gz"
	[ -f "$asset" ] || {
		echo "error: missing $asset" >&2
		exit 1
	}
	rm -rf "$work/unpack"
	mkdir -p "$work/unpack"
	# GNU tar reads the C: of a Windows path as a remote host: hence the input.
	tar -xzf - -C "$work/unpack" <"$asset"
	[ -f "$work/unpack/git-review" ] || {
		echo "error: $asset has no git-review binary" >&2
		exit 1
	}
	cp "$work/unpack/git-review" "$dest/$name"
	chmod +x "$dest/$name"
}

take_zip() {
	suffix=$1
	name=$2
	asset="$dist/git-review_${version}_${suffix}.zip"
	[ -f "$asset" ] || {
		echo "error: missing $asset" >&2
		exit 1
	}
	rm -rf "$work/unpack"
	mkdir -p "$work/unpack"
	if command -v unzip >/dev/null 2>&1; then
		unzip -q "$asset" -d "$work/unpack"
	else
		# Git Bash may come without unzip. The tar.exe of Windows reads a zip too.
		(cd "$work/unpack" && "${SYSTEMROOT:-}/System32/tar.exe" -xf -) <"$asset"
	fi
	[ -f "$work/unpack/git-review.exe" ] || {
		echo "error: $asset has no git-review.exe" >&2
		exit 1
	}
	cp "$work/unpack/git-review.exe" "$dest/$name"
}

take_tar darwin_arm64 darwin-arm64
take_tar darwin_amd64 darwin-amd64
take_tar linux_amd64 linux-amd64
take_tar linux_arm64 linux-arm64
take_tar linux_armv6 linux-armv6
take_zip windows_amd64 windows-amd64.exe
take_zip windows_arm64 windows-arm64.exe

echo "staged: $dest"
