#!/usr/bin/env sh
#
# Compiles git-review from this clone and installs that binary onto PATH.
# Override the target with PREFIX, e.g. `PREFIX=/usr/local/bin ./install.sh`.
# Requires Go. A published binary does not: use web-install.sh for that.
#
set -eu

if ! command -v go >/dev/null 2>&1; then
	echo "error: install.sh compiles git-review and requires Go." >&2
	echo "Install Go from https://go.dev/dl/ or install a published binary:" >&2
	echo "  curl -fsSL https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.sh | sh" >&2
	exit 1
fi

# shellcheck disable=SC1007
SRC_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
BIN_DIR=${PREFIX:-$HOME/.local/bin}

windows=no
case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*) windows=yes ;;
esac

if [ "$windows" = yes ]; then
	installed_name=git-review.exe
else
	installed_name=git-review
fi

mkdir -p "$BIN_DIR"
stage=$(mktemp)
tmp=
cleanup() {
	rm -f "$stage"
	if [ -n "$tmp" ]; then
		rm -f "$tmp"
	fi
}
trap cleanup EXIT

(
	cd "$SRC_DIR/cli"
	goos=$(go env GOOS)
	goarch=$(go env GOARCH)
	# GOARM=7 does not start on armv6. One binary covers armv6 and armv7.
	if [ "$goos" = linux ] && [ "$goarch" = arm ]; then
		CGO_ENABLED=0 GOARM=6 go build -trimpath -ldflags "-s -w" -o "$stage" .
	else
		CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$stage" .
	fi
)

# The new file is staged inside BIN_DIR so the last rename stays on one filesystem.
dest=$BIN_DIR/$installed_name
tmp=$BIN_DIR/.git-review.new.$$
cp "$stage" "$tmp"
chmod +x "$tmp"
if [ "$windows" = yes ]; then
	# A running .exe cannot be replaced in place.
	if [ -e "$dest" ] || [ -L "$dest" ]; then
		old=$dest.old.$$
		if ! mv "$dest" "$old" 2>/dev/null; then
			rm -f "$tmp"
			tmp=
			echo "error: could not replace $dest because it is in use. Close git review and run the installer again." >&2
			exit 1
		fi
		if ! mv "$tmp" "$dest"; then
			mv "$old" "$dest" 2>/dev/null || true
			tmp=
			echo "error: could not replace $dest. The previous binary was put back if that was possible." >&2
			exit 1
		fi
		if ! rm -f "$old" 2>/dev/null; then
			echo "note: left $old in place because the previous binary is still running." >&2
		fi
	else
		mv "$tmp" "$dest"
	fi
else
	# One rename onto the destination. Moving the old file out first leaves a
	# moment where the command is gone.
	mv -f "$tmp" "$dest"
fi
tmp=

# An update from 0.11 or earlier leaves the shell dispatcher beside the binary.
# On Windows that extensionless git-review wins over git-review.exe.
rm -f "$BIN_DIR/git-review-lib.sh"
rm -rf "$BIN_DIR/git-review-verbs"
if [ "$windows" = yes ]; then
	# Git Bash reads git-review as git-review.exe when only the .exe exists, so rm
	# would delete the new binary. A glob only matches the name that is there.
	rm -f "$BIN_DIR"/git-revie[w]
fi

echo "Installed git-review to $BIN_DIR/$installed_name"

case ":$PATH:" in
*":$BIN_DIR:"*) ;;
*)
	echo "note: $BIN_DIR is not on your PATH. Add this line to your ~/.bashrc or ~/.zshrc:"
	echo "  export PATH=\"$BIN_DIR:\$PATH\""
	;;
esac

echo "For tab completion, source completions/git-review-workflow.bash from your shell rc"
