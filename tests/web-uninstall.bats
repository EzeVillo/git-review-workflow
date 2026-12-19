#!/usr/bin/env bats
#
# Tests for web-uninstall.sh: the one-line Unix uninstaller.
#
# These are written to avoid false positives: every removal test first asserts
# the files are present, so an uninstaller that silently did nothing would fail
# rather than pass. They also assert the uninstaller does not delete unrelated
# files that happen to share the install directory.

CMDS="git-review"

setup() {
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	export PREFIX="$TMP/bin"
	REPO="$BATS_TEST_DIRNAME/.."
	mkdir -p "$PREFIX"
}

teardown() {
	rm -rf "$TMP"
}

# Both layouts: the Go binary, the Windows name, and the shell files a 0.11
# install left behind. Removal has to cover all of them.
_install_commands() {
	printf '#!/bin/sh\n' >"$PREFIX/git-review"
	printf 'MZ\n' >"$PREFIX/git-review.exe"
	printf 'lib\n' >"$PREFIX/git-review-lib.sh"
	mkdir -p "$PREFIX/git-review-verbs"
	printf 'verb\n' >"$PREFIX/git-review-verbs/start"
	printf 'old\n' >"$PREFIX/git-review.old.1"
	printf 'old\n' >"$PREFIX/git-review.exe.old.1"
	chmod +x "$PREFIX/git-review" "$PREFIX/git-review.exe"
}

@test "web-uninstall.sh removes every installed command" {
	_install_commands
	printf '#!/bin/sh\n' > "$PREFIX/git-review-ui"
	chmod +x "$PREFIX/git-review-ui"
	# Guard against a false positive: the files must really be there first.
	for c in $CMDS; do
		[ -e "$PREFIX/$c" ]
	done

	run sh "$REPO/web-uninstall.sh"
	[ "$status" -eq 0 ]

	for c in $CMDS git-review.exe git-review-lib.sh; do
		[ ! -e "$PREFIX/$c" ]
	done
	[ ! -e "$PREFIX/git-review-ui" ]
	[ ! -e "$PREFIX/git-review-verbs" ]
	[ ! -e "$PREFIX/git-review.old.1" ]
	[ ! -e "$PREFIX/git-review.exe.old.1" ]
}

@test "web-uninstall.sh reports each command it removed" {
	_install_commands
	run sh "$REPO/web-uninstall.sh"
	[ "$status" -eq 0 ]
	[[ "$output" == *"Removed git review commands"* ]]
	for c in $CMDS git-review.exe git-review-lib.sh git-review-verbs; do
		[[ "$output" == *"$c"* ]]
	done
}

@test "web-uninstall.sh leaves unrelated files in the install dir untouched" {
	_install_commands
	# Files that are not ours, including one that shares the git- prefix but is
	# not in our command list — a naive glob would wrongly delete it.
	printf 'keep me\n' > "$PREFIX/unrelated.txt"
	printf '#!/bin/sh\n' > "$PREFIX/git-other-tool"
	chmod +x "$PREFIX/git-other-tool"

	run sh "$REPO/web-uninstall.sh"
	[ "$status" -eq 0 ]

	[ -e "$PREFIX/unrelated.txt" ]
	[ -e "$PREFIX/git-other-tool" ]
	[ "$(cat "$PREFIX/unrelated.txt")" = "keep me" ]
}

@test "web-uninstall.sh honors PREFIX and ignores a different dir" {
	other="$TMP/other"
	mkdir -p "$other"
	cp "$REPO/bin/git-review" "$other/git-review"
	_install_commands

	run sh "$REPO/web-uninstall.sh"
	[ "$status" -eq 0 ]

	# Removed from PREFIX, but the copy in an unrelated dir is left alone.
	[ ! -e "$PREFIX/git-review" ]
	[ -e "$other/git-review" ]
}

@test "web-uninstall.sh succeeds and says nothing to remove on a clean dir" {
	run sh "$REPO/web-uninstall.sh"
	[ "$status" -eq 0 ]
	[[ "$output" == *"nothing to remove"* ]]
}

@test "web-uninstall.sh is idempotent: a second run is a clean no-op" {
	_install_commands
	run sh "$REPO/web-uninstall.sh"
	[ "$status" -eq 0 ]
	[[ "$output" == *"Removed git review commands"* ]]

	run sh "$REPO/web-uninstall.sh"
	[ "$status" -eq 0 ]
	[[ "$output" == *"nothing to remove"* ]]
}

@test "web-uninstall.sh undoes a web-install.sh install" {
	# Round trip against the real installer. The archive is the release layout
	# (binary + LICENSE), not the shell tree, and the tag is past v0.11.0.
	command -v go >/dev/null 2>&1 || skip "go is required to build the release fixture"
	stage="$TMP/stage"
	mkdir -p "$stage"
	(
		cd "$REPO/cli"
		CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
			go build -trimpath -ldflags "-s -w" -o "$stage/git-review" .
	)
	cp "$REPO/LICENSE" "$stage/LICENSE"
	FAKE_TARBALL="$TMP/git-review_0.12.0_linux_amd64.tar.gz"
	tar -czf "$FAKE_TARBALL" -C "$stage" LICENSE git-review
	if command -v sha256sum >/dev/null 2>&1; then
		hash=$(sha256sum "$FAKE_TARBALL" | awk '{print $1}')
	else
		hash=$(shasum -a 256 "$FAKE_TARBALL" | awk '{print $1}')
	fi
	FAKE_SUMS="$TMP/SHA256SUMS"
	printf '%s  %s\n' "$hash" "git-review_0.12.0_linux_amd64.tar.gz" >"$FAKE_SUMS"
	export FAKE_TARBALL FAKE_SUMS

	MOCK_BIN="$TMP/mock-bin"
	mkdir -p "$MOCK_BIN"
	cat >"$MOCK_BIN/uname" <<'UNAMESTUB'
#!/bin/sh
case "$1" in
-s) printf 'Linux\n' ;;
-m) printf 'x86_64\n' ;;
*) exit 1 ;;
esac
UNAMESTUB
	chmod +x "$MOCK_BIN/uname"
	cat >"$MOCK_BIN/curl" <<'CURLSTUB'
#!/bin/sh
url=""
out=""
while [ $# -gt 0 ]; do
	case "$1" in
	-o) out=$2; shift 2 ;;
	-*) shift ;;
	*) url=$1; shift ;;
	esac
done
write_out() {
	if [ -n "$out" ]; then cat >"$out"; else cat; fi
}
case "$url" in
*/releases/latest) printf '%s\n' '{"tag_name":"v0.12.0"}' | write_out ;;
*/SHA256SUMS) write_out <"$FAKE_SUMS" ;;
*.tar.gz) write_out <"$FAKE_TARBALL" ;;
*) printf 'stub-curl: unhandled %s\n' "$url" >&2; exit 1 ;;
esac
CURLSTUB
	chmod +x "$MOCK_BIN/curl"
	export PATH="$MOCK_BIN:$PATH"

	sh "$REPO/web-install.sh"
	[ -e "$PREFIX/git-review" ]

	run sh "$REPO/web-uninstall.sh"
	[ "$status" -eq 0 ]
	[ ! -e "$PREFIX/git-review" ]
	[ ! -e "$PREFIX/git-review.exe" ]
}
