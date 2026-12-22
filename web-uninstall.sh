#!/bin/sh
#
# One-line uninstaller for git-review-workflow. Removes the commands that
# web-install.sh (or install.sh) put on your PATH — no git clone needed. Run:
#
#     curl -fsSL https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-uninstall.sh | sh
#
# Override the install dir with PREFIX, matching how you installed:
#
#     curl -fsSL .../web-uninstall.sh | PREFIX=/usr/local/bin sh
#
# This only removes the commands. It never touches any review/* or
# review-fixes/* branches you may have created.
#
set -eu

BIN_DIR="${PREFIX:-$HOME/.local/bin}"

removed=""
for f in git-review git-review.exe git-review-lib.sh git-review-ui git-review-ui.exe; do
	if [ -e "$BIN_DIR/$f" ]; then
		rm -f "$BIN_DIR/$f"
		removed="$removed $f"
	fi
done
# The copy installer puts the private verbs directory here as libexec; drop it.
if [ -e "$BIN_DIR/git-review-verbs" ]; then
	rm -rf "$BIN_DIR/git-review-verbs"
	removed="$removed git-review-verbs"
fi
for f in "$BIN_DIR"/git-review.old.* "$BIN_DIR"/git-review.exe.old.*; do
	if [ -f "$f" ]; then
		rm -f "$f"
		removed="$removed $(basename "$f")"
	fi
done

if [ -n "$removed" ]; then
	echo "Removed git review commands from $BIN_DIR:$removed"
else
	echo "No git review commands found in $BIN_DIR — nothing to remove."
fi
