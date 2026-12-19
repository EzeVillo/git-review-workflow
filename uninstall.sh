#!/usr/bin/env sh
#
# Removes git-review from PREFIX (default ~/.local/bin): the Go binary and the
# shell layout from 0.11 and earlier. This does not touch any review/* or
# review-fixes/* branches you may have created.
#
set -eu

BIN_DIR=${PREFIX:-$HOME/.local/bin}

for f in git-review git-review.exe git-review-lib.sh; do
	rm -f "$BIN_DIR/$f"
done
rm -rf "$BIN_DIR/git-review-verbs"
# A replace of a running Windows binary leaves name.old.<pid> beside it.
for f in "$BIN_DIR"/git-review.old.* "$BIN_DIR"/git-review.exe.old.*; do
	if [ -f "$f" ]; then
		rm -f "$f"
	fi
done

echo "Removed git review commands from $BIN_DIR"
