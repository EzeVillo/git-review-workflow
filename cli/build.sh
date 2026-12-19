#!/bin/sh
# Compila el binario de git review.
#
#   ./build.sh              binario de esta máquina en ../bin/ (salida de build)
#   ./build.sh --test       igual, con -tags testhooks (Bats en CI)
#   ./build.sh --dev        lo que ya esperan los scripts de cli/dev:
#                           build/git-review-go-linux-amd64 y build/git-review-go.exe
#   ./build.sh --all <dir>  los siete assets de release más SHA256SUMS
#
# Sin argumentos no pisa bin/git-review mientras siga siendo el dispatcher de
# shell versionado: ese archivo lo está usando el otro lado del port.
set -eu

# shellcheck disable=SC1007 # CDPATH= vacía CDPATH para este cd
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# shellcheck disable=SC1007
repo=$(CDPATH= cd -- "$here/.." && pwd)

mode=host
tags=
outdir=

usage() {
	echo "usage: $0 [--test] [--dev] [--all <dir>]" >&2
}

while [ $# -gt 0 ]; do
	case "$1" in
	--test)
		tags="-tags testhooks"
		shift
		;;
	--dev)
		mode=dev
		shift
		;;
	--all)
		mode=all
		outdir=${2:-}
		if [ -z "$outdir" ]; then
			usage
			exit 1
		fi
		shift 2
		;;
	*)
		echo "error: unknown argument: $1" >&2
		usage
		exit 1
		;;
	esac
done

if [ "$mode" = all ] && [ -n "$tags" ]; then
	echo "error: --all builds the release binaries and cannot use --test" >&2
	exit 1
fi

# Shebang en la copia de trabajo y entrada en el índice: es el shell, no un
# binario que este script ya haya dejado.
shell_still_shipped() {
	dispatcher="$repo/bin/git-review"
	[ -f "$dispatcher" ] || return 1
	sig=$(head -n 1 "$dispatcher" 2>/dev/null || true)
	case "$sig" in
	"#!"*) ;;
	*) return 1 ;;
	esac
	# if, not a bare git: a missing index entry is "not the shell", and set -e
	# would otherwise abort the build once that file leaves the tree.
	if git -C "$repo" ls-files --error-unmatch -- bin/git-review >/dev/null 2>&1; then
		return 0
	fi
	return 1
}

if [ "$mode" = host ] && [ -z "$tags" ] && shell_still_shipped; then
	cat >&2 <<'EOF'
error: bin/git-review is still the versioned shell dispatcher.
Refusing to overwrite it. bin/ becomes the Go build output only after that
shell leaves the tree. Until then:
  cli/build.sh --dev          # cli/build/git-review-go-linux-amd64 and .exe
  cli/build.sh --all <dir>    # the seven release assets
  cli/build.sh --test         # replaces the dispatcher for Bats; do not use
                              # while another checkout still needs the shell
EOF
	exit 1
fi

cd "$here"

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "error: gofmt would change: $unformatted" >&2
	exit 1
fi
go vet ./...
go vet -tags testhooks ./...

ldflags='-s -w'
build_release() {
	# $1 GOOS  $2 GOARCH  $3 GOARM (vacío si no aplica)  $4 salida
	# -trimpath y -ldflags los fija el contrato de la release. GOARM=6: armv6 y armv7.
	if [ -n "$3" ]; then
		CGO_ENABLED=0 GOOS="$1" GOARCH="$2" GOARM="$3" \
			go build -trimpath -ldflags "$ldflags" -o "$4" .
	else
		CGO_ENABLED=0 GOOS="$1" GOARCH="$2" \
			go build -trimpath -ldflags "$ldflags" -o "$4" .
	fi
}

case "$mode" in
dev)
	mkdir -p build
	# cli/dev los busca por estos nombres y también falsea operaciones.
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags testhooks -o build/git-review-go-linux-amd64 .
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags testhooks -o build/git-review-go.exe .
	echo "built: $here/build"
	;;
host)
	host_os=$(go env GOOS)
	host_arch=$(go env GOARCH)
	host_arm=
	if [ "$host_os" = linux ] && [ "$host_arch" = arm ]; then
		# go env GOARM puede ser 7, y ese binario no arranca en armv6.
		host_arm=6
	fi
	if [ "$host_os" = windows ]; then
		dest="$repo/bin/git-review.exe"
	else
		dest="$repo/bin/git-review"
	fi
	mkdir -p "$repo/bin"
	if [ -n "$tags" ]; then
		if [ -n "$host_arm" ]; then
			CGO_ENABLED=0 GOOS="$host_os" GOARCH="$host_arch" GOARM="$host_arm" \
				go build -trimpath -ldflags "$ldflags" -tags testhooks -o "$dest" .
		else
			CGO_ENABLED=0 GOOS="$host_os" GOARCH="$host_arch" \
				go build -trimpath -ldflags "$ldflags" -tags testhooks -o "$dest" .
		fi
		# En Windows el git-review sin extensión le gana al .exe. --test lo
		# quita para que Bats ejecute el binario que acaba de compilar.
		if [ "$host_os" = windows ]; then
			rm -f "$repo/bin/git-review"
		fi
	else
		build_release "$host_os" "$host_arch" "$host_arm" "$dest"
	fi
	echo "built: $dest"
	;;
all)
	version=$(sed -nE 's/^const cliVersion = "([^"]*)"/\1/p' version.go)
	case "$version" in
	[0-9]*.[0-9]*.[0-9]*) ;;
	*)
		echo "error: cli/version.go has no bare cliVersion" >&2
		exit 1
		;;
	esac
	case "$outdir" in
	/* | [A-Za-z]:* | [A-Za-z]:\\*) ;;
	*) outdir="$repo/$outdir" ;;
	esac
	mkdir -p "$outdir"
	license="$repo/LICENSE"
	[ -f "$license" ] || {
		echo "error: LICENSE is missing at $license" >&2
		exit 1
	}
	work=$(mktemp -d)
	# El gzip no debe meter la hora: si no, un reintento publica otros bytes.
	GZIP=-n
	export GZIP
	# 2020-01-01 UTC. Los metadatos del tar/zip no forman parte del binario.
	stamp_epoch=1577836800

	pack_tar() {
		goos=$1
		goarch=$2
		goarm=$3
		suffix=$4
		stage="$work/stage"
		rm -rf "$stage"
		mkdir -p "$stage"
		build_release "$goos" "$goarch" "$goarm" "$stage/git-review"
		cp "$license" "$stage/LICENSE"
		mkdir -p "$stage/completions"
		cp "$repo/completions/git-review-workflow.bash" "$stage/completions/"
		cp "$repo/completions/git-review-workflow.zsh" "$stage/completions/"
		cp "$repo/completions/git-review-workflow.fish" "$stage/completions/"
		TZ=UTC touch -t 202001010000.00 \
			"$stage/git-review" "$stage/LICENSE" \
			"$stage/completions/git-review-workflow.bash" \
			"$stage/completions/git-review-workflow.zsh" \
			"$stage/completions/git-review-workflow.fish"
		asset="$outdir/git-review_${version}_${suffix}.tar.gz"
		# Los archivos van nombrados: así el tar no depende de cómo liste el directorio.
		members="LICENSE git-review completions/git-review-workflow.bash completions/git-review-workflow.fish completions/git-review-workflow.zsh"
		if tar --version 2>/dev/null | head -n 1 | grep -q 'GNU tar'; then
			# shellcheck disable=SC2086
			tar --sort=name --mtime="@$stamp_epoch" --owner=0 --group=0 --numeric-owner -czf "$asset" -C "$stage" $members
		else
			# shellcheck disable=SC2086
			tar -czf "$asset" -C "$stage" $members
		fi
	}

	pack_zip() {
		goarch=$1
		suffix=$2
		stage="$work/stage"
		rm -rf "$stage"
		mkdir -p "$stage"
		build_release windows "$goarch" "" "$stage/git-review.exe"
		cp "$license" "$stage/LICENSE"
		TZ=UTC touch -t 202001010000.00 "$stage/git-review.exe" "$stage/LICENSE"
		asset="$outdir/git-review_${version}_${suffix}.zip"
		rm -f "$asset"
		if ! command -v zip >/dev/null 2>&1; then
			echo "error: zip is required to pack $asset" >&2
			exit 1
		fi
		# -X omite atributos extra. El orden fijo mantiene el hash estable.
		(cd "$stage" && zip -q -X "$asset" LICENSE git-review.exe)
	}

	pack_tar darwin arm64 "" darwin_arm64
	pack_tar darwin amd64 "" darwin_amd64
	pack_tar linux amd64 "" linux_amd64
	pack_tar linux arm64 "" linux_arm64
	pack_tar linux arm 6 linux_armv6
	pack_zip amd64 windows_amd64
	pack_zip arm64 windows_arm64
	rm -rf "$work"

	sums="$outdir/SHA256SUMS"
	if command -v sha256sum >/dev/null 2>&1; then
		(
			cd "$outdir"
			sha256sum \
				"git-review_${version}_darwin_arm64.tar.gz" \
				"git-review_${version}_darwin_amd64.tar.gz" \
				"git-review_${version}_linux_amd64.tar.gz" \
				"git-review_${version}_linux_arm64.tar.gz" \
				"git-review_${version}_linux_armv6.tar.gz" \
				"git-review_${version}_windows_amd64.zip" \
				"git-review_${version}_windows_arm64.zip" >SHA256SUMS
		)
	elif command -v shasum >/dev/null 2>&1; then
		(
			cd "$outdir"
			shasum -a 256 \
				"git-review_${version}_darwin_arm64.tar.gz" \
				"git-review_${version}_darwin_amd64.tar.gz" \
				"git-review_${version}_linux_amd64.tar.gz" \
				"git-review_${version}_linux_arm64.tar.gz" \
				"git-review_${version}_linux_armv6.tar.gz" \
				"git-review_${version}_windows_amd64.zip" \
				"git-review_${version}_windows_arm64.zip" >SHA256SUMS
		)
	else
		echo "error: sha256sum or shasum is required to write SHA256SUMS" >&2
		exit 1
	fi
	echo "built: $sums"
	;;
esac
