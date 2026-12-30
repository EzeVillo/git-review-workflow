#!/bin/sh
# Builds the git review binary.
#
#   ./build.sh              for this machine, in ../bin/
#   ./build.sh --test       the same with -tags testhooks, which tests/suite needs
#   ./build.sh --all <dir>  the seven release assets and their SHA256SUMS
set -eu

# shellcheck disable=SC1007 # CDPATH= empties CDPATH for this cd
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# shellcheck disable=SC1007
repo=$(CDPATH= cd -- "$here/.." && pwd)

mode=host
tags=
outdir=

usage() {
	echo "usage: $0 [--test] [--all <dir>]" >&2
}

while [ $# -gt 0 ]; do
	case "$1" in
	--test)
		tags="-tags testhooks"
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

cd "$here"

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "error: gofmt would change: $unformatted" >&2
	exit 1
fi
go vet ./...
go vet -tags testhooks ./...

# $1 GOOS  $2 GOARCH  $3 GOARM (empty when it does not apply)  $4 output
# The release contract fixes -trimpath and -ldflags. GOARM=6 runs on armv6 and
# armv7.
build_release() {
	# shellcheck disable=SC2086 # $tags is empty or two words
	CGO_ENABLED=0 GOOS="$1" GOARCH="$2" ${3:+env GOARM="$3"} \
		go build -trimpath -ldflags '-s -w' $tags -o "$4" .
}

case "$mode" in
host)
	host_os=$(go env GOOS)
	host_arch=$(go env GOARCH)
	host_arm=
	if [ "$host_os" = linux ] && [ "$host_arch" = arm ]; then
		# go env GOARM can be 7, and that binary does not start on armv6.
		host_arm=6
	fi
	dest="$repo/bin/git-review"
	# A git-review without extension, left by an older checkout, would win over
	# the .exe in Git Bash.
	rm -f "$dest"
	if [ "$host_os" = windows ]; then
		dest="$dest.exe"
	fi
	mkdir -p "$repo/bin"
	build_release "$host_os" "$host_arch" "$host_arm" "$dest"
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
	# gzip must not store the time: a retry would publish other bytes.
	GZIP=-n
	export GZIP
	# 2020-01-01 UTC, for the same reason.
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
		# Named, so that the order does not depend on the directory listing.
		members="LICENSE git-review completions/git-review-workflow.bash completions/git-review-workflow.fish completions/git-review-workflow.zsh"
		if tar --version 2>/dev/null | head -n 1 | grep -q 'GNU tar'; then
			# shellcheck disable=SC2086
			tar --sort=name --mtime="@$stamp_epoch" --owner=0 --group=0 --numeric-owner -czf - -C "$stage" $members >"$asset"
		else
			# shellcheck disable=SC2086
			tar -czf - -C "$stage" $members >"$asset"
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
		# -X leaves out extra attributes; with a fixed order the hash is stable.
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
