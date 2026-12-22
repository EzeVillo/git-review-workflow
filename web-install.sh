#!/bin/sh
#
# One-line installer for git-review-workflow. Downloads the release binary,
# checks its SHA-256, and installs only that binary. Run it with:
#
#     curl -fsSL https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.sh | sh
#
# Override the install dir with PREFIX, or the release tag with REF:
#
#     curl -fsSL .../web-install.sh | PREFIX=/usr/local/bin REF=vX.Y.Z sh
#
# REF must be a CLI tag vX.Y.Z. A tag at v0.11.0 or earlier runs that tag's own
# installer (the shell release). With no REF it installs releases/latest, which
# must itself be a CLI tag vX.Y.Z. A branch is an error.
# GIT_REVIEW_WITH_UI=1 also installs the terminal TUI, same as before.
# GIT_REVIEW_MIRROR redirects the GitHub API and downloads (CI smoke only).
#
set -eu

REPO="EzeVillo/git-review-workflow"
# v0.11.0 and earlier ship the shell CLI. The first binary release is the next tag.
FLOOR="0.11.0"
BIN_DIR="${PREFIX:-$HOME/.local/bin}"

if [ -n "${GIT_REVIEW_MIRROR:-}" ]; then
	mirror=${GIT_REVIEW_MIRROR%/}
	api="$mirror/api/repos/$REPO"
	dlbase="$mirror/github/$REPO/releases/download"
else
	api="https://api.github.com/repos/$REPO"
	dlbase="https://github.com/$REPO/releases/download"
fi

# 0 when $1 > $2. Both arguments are X.Y.Z.
version_gt() {
	awk -v a="$1" -v b="$2" 'BEGIN {
		split(a, A, ".")
		split(b, B, ".")
		for (i = 1; i <= 3; i++) {
			av = A[i] + 0
			bv = B[i] + 0
			if (av > bv) exit 0
			if (av < bv) exit 1
		}
		exit 1
	}'
}

explain_ref() {
	ref=$1
	echo "error: REF $ref cannot be installed from the binary release." >&2
	echo "web-install.sh installs published binaries. A branch is not a CLI tag vX.Y.Z." >&2
	echo "Clone that branch and compile it (Go is required):" >&2
	echo "  git clone --depth 1 --branch $ref https://github.com/$REPO.git" >&2
	echo "  cd git-review-workflow && ./install.sh" >&2
}

is_cli_tag() {
	tag=$1
	ver=${tag#v}
	printf '%s\n' "$ver" | awk -F. 'NF == 3 && $1 ~ /^[0-9]+$/ && $2 ~ /^[0-9]+$/ && $3 ~ /^[0-9]+$/ { ok = 1 } END { exit !ok }'
}

ref="${REF:-}"
if [ -z "$ref" ]; then
	latest=$(curl -fsSL "$api/releases/latest" 2>/dev/null || true)
	ref=$(printf '%s\n' "$latest" | grep '"tag_name"' | head -n 1 | sed -E 's/.*"tag_name"[ ]*:[ ]*"([^"]+)".*/\1/' || true)
	if [ -z "$ref" ]; then
		echo "error: could not read releases/latest" >&2
		exit 1
	fi
	if ! is_cli_tag "$ref"; then
		echo "error: releases/latest is $ref, not a CLI tag vX.Y.Z." >&2
		echo "Another client's release was marked latest. Install a CLI tag explicitly:" >&2
		echo "  curl -fsSL https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.sh | REF=vX.Y.Z sh" >&2
		exit 1
	fi
fi

if ! is_cli_tag "$ref"; then
	explain_ref "$ref"
	exit 1
fi
# Temps named .git-review.new.* live in BIN_DIR. Drop them if a later step fails.
hist_tmp=
tmp=
staged=
aside=
cleanup() {
	if [ -n "$hist_tmp" ]; then
		rm -f "$hist_tmp"
	fi
	if [ -n "$tmp" ]; then
		rm -rf "$tmp"
	fi
	if [ -n "$staged" ]; then
		rm -f "$staged"
	fi
	if [ -n "$aside" ]; then
		mv "$aside" "$BIN_DIR/git-review.exe"
	fi
}
trap cleanup EXIT

# vX.Y.Z at or below the floor is the shell release. Run that tag's installer
# instead of failing closed while releases/latest is still v0.11.0.
delegate_historical() {
	tag=$1
	if [ -n "${GIT_REVIEW_MIRROR:-}" ]; then
		hist_url="$mirror/raw/$tag/web-install.sh"
	else
		hist_url="https://raw.githubusercontent.com/$REPO/$tag/web-install.sh"
	fi
	hist_tmp=$(mktemp)
	if ! curl -fsSL "$hist_url" -o "$hist_tmp"; then
		echo "error: could not download the installer for $tag. Refusing to install." >&2
		exit 1
	fi
	# The old installer copies the shell git-review. In Git Bash, cp writes into
	# git-review.exe if it is there, and on Windows the new binary would win. It is
	# put back if that installer fails.
	case "$(uname -s)" in
	MINGW* | MSYS* | CYGWIN*)
		if [ -e "$BIN_DIR/git-review.exe" ]; then
			if ! mv "$BIN_DIR/git-review.exe" "$BIN_DIR/git-review.exe.old.$$" 2>/dev/null; then
				echo "error: could not replace $BIN_DIR/git-review.exe because it is in use. Close git review and run the installer again." >&2
				exit 1
			fi
			aside="$BIN_DIR/git-review.exe.old.$$"
		fi
		;;
	esac
	set +e
	REF="$tag" PREFIX="$BIN_DIR" GIT_REVIEW_WITH_UI="${GIT_REVIEW_WITH_UI:-}" sh "$hist_tmp"
	status=$?
	set -e
	rm -f "$hist_tmp"
	hist_tmp=
	if [ "$status" -ne 0 ]; then
		exit "$status"
	fi
	if [ -n "$aside" ]; then
		old=$aside
		aside=
		if ! rm -f "$old" 2>/dev/null; then
			echo "note: left $old in place because the previous binary is still running." >&2
		fi
	fi
	exit 0
}

# Git Bash may come without unzip. The tar.exe of Windows reads a zip too.
windows_tar=${SYSTEMROOT:-}/System32/tar.exe
can_unzip() {
	command -v unzip >/dev/null 2>&1 || [ -f "$windows_tar" ]
}
unpack_zip() {
	if command -v unzip >/dev/null 2>&1; then
		unzip -q "$1" -d "$2"
	else
		(cd "$2" && "$windows_tar" -xf -) <"$1"
	fi
}

ver=${ref#v}
if ! version_gt "$ver" "$FLOOR"; then
	delegate_historical "$ref"
fi

windows=no
case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*) windows=yes ;;
esac

os=$(uname -s)
arch=$(uname -m)
inner=git-review
case "$os:$arch" in
Darwin:arm64 | Darwin:aarch64) suffix="darwin_arm64.tar.gz" ;;
Darwin:x86_64 | Darwin:amd64) suffix="darwin_amd64.tar.gz" ;;
Linux:x86_64 | Linux:amd64) suffix="linux_amd64.tar.gz" ;;
Linux:aarch64 | Linux:arm64) suffix="linux_arm64.tar.gz" ;;
Linux:armv7* | Linux:armv6* | Linux:arm) suffix="linux_armv6.tar.gz" ;;
MINGW*:x86_64 | MINGW*:amd64 | MSYS*:x86_64 | MSYS*:amd64 | CYGWIN*:x86_64 | CYGWIN*:amd64)
	suffix="windows_amd64.zip"
	inner=git-review.exe
	windows=yes
	;;
MINGW*:aarch64 | MINGW*:arm64 | MSYS*:aarch64 | MSYS*:arm64 | CYGWIN*:aarch64 | CYGWIN*:arm64)
	suffix="windows_arm64.zip"
	inner=git-review.exe
	windows=yes
	;;
*)
	echo "error: no published git-review binary for $os $arch." >&2
	echo "Published platforms: darwin arm64/amd64, linux amd64/arm64/armv6, windows amd64/arm64." >&2
	echo "Other platforms compile from a clone. Go is required:" >&2
	echo "  git clone --depth 1 https://github.com/$REPO.git" >&2
	echo "  cd git-review-workflow && ./install.sh" >&2
	exit 1
	;;
esac

asset="git-review_${ver}_${suffix}"
echo "Installing git-review-workflow ($ref) into $BIN_DIR"

tmp=$(mktemp -d)

sums="$tmp/SHA256SUMS"
archive="$tmp/$asset"
if ! curl -fsSL "$dlbase/$ref/SHA256SUMS" -o "$sums"; then
	echo "error: could not download SHA256SUMS for $ref. Refusing to install without a checksum." >&2
	exit 1
fi
if ! curl -fsSL "$dlbase/$ref/$asset" -o "$archive"; then
	echo "error: could not download $asset. Refusing to install." >&2
	exit 1
fi

want=$(awk -v name="$asset" '$2 == name || $2 == "*" name { print tolower($1); exit }' "$sums")
if [ -z "$want" ] || [ "${#want}" -ne 64 ]; then
	echo "error: SHA256SUMS has no entry for $asset. Refusing to install without a checksum." >&2
	exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
	got=$(sha256sum "$archive" | awk '{ print tolower($1) }')
elif command -v shasum >/dev/null 2>&1; then
	got=$(shasum -a 256 "$archive" | awk '{ print tolower($1) }')
else
	echo "error: refusing to install without verifying SHA-256 (sha256sum or shasum not found)." >&2
	exit 1
fi
if [ "$got" != "$want" ]; then
	echo "error: SHA-256 mismatch for $asset. Refusing to install." >&2
	exit 1
fi

extract="$tmp/extract"
mkdir -p "$extract"
case "$asset" in
*.zip)
	if ! can_unzip; then
		echo "error: unzip is required to unpack $asset." >&2
		exit 1
	fi
	if ! unpack_zip "$archive" "$extract"; then
		echo "error: could not unpack $asset." >&2
		exit 1
	fi
	;;
*)
	if ! tar -xzf "$archive" -C "$extract"; then
		echo "error: could not unpack $asset." >&2
		exit 1
	fi
	;;
esac
binary="$extract/$inner"
if [ ! -f "$binary" ]; then
	echo "error: $asset has an unexpected layout." >&2
	exit 1
fi

mkdir -p "$BIN_DIR"
dest="$BIN_DIR/$inner"
staged="$BIN_DIR/.git-review.new.$$"
cp "$binary" "$staged"
chmod +x "$staged"
if [ "$windows" = yes ]; then
	# A running .exe cannot be replaced in place. Move it aside, then the new one in.
	if [ -e "$dest" ] || [ -L "$dest" ]; then
		old="$dest.old.$$"
		if ! mv "$dest" "$old" 2>/dev/null; then
			rm -f "$staged"
			staged=
			echo "error: could not replace $dest because it is in use. Close git review and run the installer again." >&2
			exit 1
		fi
		if ! mv "$staged" "$dest"; then
			mv "$old" "$dest" 2>/dev/null || true
			staged=
			echo "error: could not replace $dest. The previous binary was put back if that was possible." >&2
			exit 1
		fi
		if ! rm -f "$old" 2>/dev/null; then
			echo "note: left $old in place because the previous binary is still running." >&2
		fi
	else
		mv "$staged" "$dest"
	fi
else
	# One rename onto the destination. Moving the old file out first leaves a
	# moment where the command is gone.
	if ! mv -f "$staged" "$dest"; then
		echo "error: could not replace $dest." >&2
		exit 1
	fi
fi
staged=

# Shell leftovers from 0.11 or earlier. On Windows the extensionless name wins.
rm -f "$BIN_DIR/git-review-lib.sh"
rm -rf "$BIN_DIR/git-review-verbs"
if [ "$windows" = yes ]; then
	# Git Bash reads git-review as git-review.exe when only the .exe exists, so rm
	# would delete the new binary. A glob only matches the name that is there.
	rm -f "$BIN_DIR"/git-revie[w]
fi

echo "Installed: $inner"

install_ui() {
	releases=$(curl -fsSL "$api/releases?per_page=100" 2>/dev/null || true)
	tui_tag=$(printf '%s\n' "$releases" | tr '{' '\n' |
		sed -nE 's/.*"tag_name"[ ]*:[ ]*"([^"]+)".*/\1/p' |
		grep '^tui-v' | head -n 1 || true)
	if [ -z "$tui_tag" ]; then
		echo "note: no terminal TUI release is available; the CLI is installed."
		return 0
	fi

	tui_os=$(uname -s)
	tui_arch=$(uname -m)
	case "$tui_os:$tui_arch" in
	Darwin:arm64 | Darwin:aarch64) tui_target="darwin_arm64.tar.gz" ;;
	Darwin:x86_64 | Darwin:amd64) tui_target="darwin_amd64.tar.gz" ;;
	Linux:x86_64 | Linux:amd64) tui_target="linux_amd64.tar.gz" ;;
	Linux:aarch64 | Linux:arm64) tui_target="linux_arm64.tar.gz" ;;
	Linux:armv7* | Linux:armv6*) tui_target="linux_armv7.tar.gz" ;;
	MINGW*:x86_64 | MSYS*:x86_64 | CYGWIN*:x86_64) tui_target="windows_amd64.zip" ;;
	MINGW*:aarch64 | MSYS*:aarch64 | CYGWIN*:aarch64) tui_target="windows_arm64.zip" ;;
	*)
		echo "note: no terminal TUI asset is published for this platform; the CLI is installed."
		return 0
		;;
	esac

	tui_version=${tui_tag#tui-v}
	tui_asset="git-review-ui_${tui_version}_${tui_target}"
	tui_base="$dlbase/$tui_tag"
	tui_archive="$tmp/$tui_asset"
	tui_sums="$tmp/tui-SHA256SUMS"
	if ! curl -fsSL "$tui_base/SHA256SUMS" >"$tui_sums" 2>/dev/null; then
		echo "note: could not download the terminal TUI checksums; the CLI is installed."
		return 0
	fi
	if ! curl -fsSL "$tui_base/$tui_asset" >"$tui_archive" 2>/dev/null; then
		echo "note: no terminal TUI asset is available for this platform; the CLI is installed."
		return 0
	fi
	tui_want=$(awk -v name="$tui_asset" '$2 == name { print $1 }' "$tui_sums")
	if [ -z "$tui_want" ]; then
		echo "note: the terminal TUI checksum list does not cover this platform; the CLI is installed."
		return 0
	fi
	if command -v sha256sum >/dev/null 2>&1; then
		tui_got=$(sha256sum "$tui_archive" | awk '{print $1}')
	elif command -v shasum >/dev/null 2>&1; then
		tui_got=$(shasum -a 256 "$tui_archive" | awk '{print $1}')
	else
		echo "note: no SHA-256 tool is available, so the terminal TUI was not installed."
		return 0
	fi
	if [ "$tui_got" != "$tui_want" ]; then
		echo "note: terminal TUI checksum mismatch; the CLI is installed and the TUI was skipped."
		return 0
	fi

	tui_extract="$tmp/tui"
	mkdir -p "$tui_extract"
	case "$tui_target" in
	*.zip)
		if ! can_unzip; then
			echo "note: unzip is required for the terminal TUI asset; the CLI is installed."
			return 0
		fi
		if ! unpack_zip "$tui_archive" "$tui_extract"; then
			echo "note: the terminal TUI archive could not be unpacked; the CLI is installed."
			return 0
		fi
		tui_binary="$tui_extract/git-review-ui.exe"
		tui_dest="$BIN_DIR/git-review-ui.exe"
		;;
	*)
		if ! tar -xzf "$tui_archive" -C "$tui_extract"; then
			echo "note: the terminal TUI archive could not be unpacked; the CLI is installed."
			return 0
		fi
		tui_binary="$tui_extract/git-review-ui"
		tui_dest="$BIN_DIR/git-review-ui"
		;;
	esac
	if [ ! -f "$tui_binary" ]; then
		echo "note: the terminal TUI archive has an unexpected layout; the CLI is installed."
		return 0
	fi
	cp "$tui_binary" "$tui_dest"
	chmod +x "$tui_dest"
	echo "Installed terminal TUI ($tui_tag): $(basename "$tui_dest")"
}

if [ "${GIT_REVIEW_WITH_UI:-}" = "1" ]; then
	install_ui
fi

case ":$PATH:" in
*":$BIN_DIR:"*) ;;
*)
	echo "note: $BIN_DIR is not on your PATH. Add this line to your ~/.bashrc or ~/.zshrc:"
	echo "  export PATH=\"$BIN_DIR:\$PATH\""
	;;
esac

# Another git-review can run before this one: npm, Homebrew, or a copy in
# another folder. The installed binary lists them with doctor, with BIN_DIR on
# the PATH as the note above asks. A release without doctor says nothing.
check_path=$PATH
case ":$PATH:" in
*":$BIN_DIR:"*) ;;
*) check_path="$BIN_DIR:$PATH" ;;
esac
if PATH="$check_path" "$dest" doctor -h >/dev/null 2>&1; then
	if ! report=$(PATH="$check_path" "$dest" doctor 2>&1); then
		echo
		printf '%s\n' "$report"
	fi
fi
