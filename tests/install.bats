#!/usr/bin/env bats
#
# install.sh compiles the Go CLI into PREFIX. uninstall.sh removes that binary
# and the shell files a 0.11 install would have left beside it.

setup() {
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	REPO="$BATS_TEST_DIRNAME/.."
	export PREFIX="$TMP/bin"
	case "$(uname -s)" in
	MINGW* | MSYS* | CYGWIN*) INSTALLED=git-review.exe ;;
	*) INSTALLED=git-review ;;
	esac
}

teardown() {
	rm -rf "$TMP"
}

@test "install.sh installs the binary into PREFIX" {
	command -v go >/dev/null 2>&1 || skip "go is required to compile the CLI"
	run sh "$REPO/install.sh"
	[ "$status" -eq 0 ]
	[ -x "$PREFIX/$INSTALLED" ]
	# Verbs are inside the binary. Nothing else is a command on PATH.
	[ ! -e "$PREFIX/git-review-lib.sh" ]
	[ ! -e "$PREFIX/git-review-verbs" ]
}

@test "an installed command runs from PREFIX" {
	command -v go >/dev/null 2>&1 || skip "go is required to compile the CLI"
	sh "$REPO/install.sh"
	run "$PREFIX/$INSTALLED" --version
	[ "$status" -eq 0 ]
	[ "$output" = "$(tr -d '[:space:]' <"$REPO/VERSION")" ]
	run "$PREFIX/$INSTALLED" start -h
	[ "$status" -eq 0 ]
	[[ "$output" == *"usage: git review start"* ]]
}

@test "install.sh removes a shell layout left in PREFIX" {
	command -v go >/dev/null 2>&1 || skip "go is required to compile the CLI"
	mkdir -p "$PREFIX/git-review-verbs"
	printf 'old\n' >"$PREFIX/git-review-lib.sh"
	printf 'old\n' >"$PREFIX/git-review-verbs/start"
	if [ "$INSTALLED" = git-review.exe ]; then
		printf 'old\n' >"$PREFIX/git-review"
	fi
	run sh "$REPO/install.sh"
	[ "$status" -eq 0 ]
	[ -x "$PREFIX/$INSTALLED" ]
	[ ! -e "$PREFIX/git-review-lib.sh" ]
	[ ! -e "$PREFIX/git-review-verbs" ]
	if [ "$INSTALLED" = git-review.exe ]; then
		[ ! -e "$PREFIX/git-review" ]
	fi
}

@test "install.sh fails with a clear error when Go is missing" {
	mkdir -p "$TMP/empty"
	# env busca `sh` en PATH. Con PATH vacío hay que invocar el intérprete por
	# su ruta, o el fallo es 127 y tapa el error de Go.
	sh_bin=$(command -v sh)
	run env PATH="$TMP/empty" "$sh_bin" "$REPO/install.sh"
	[ "$status" -eq 1 ]
	[[ "$output" == *"requires Go"* ]]
	[ ! -e "$PREFIX/git-review" ]
	[ ! -e "$PREFIX/git-review.exe" ]
}

@test "uninstall.sh removes the binary and the shell leftovers" {
	command -v go >/dev/null 2>&1 || skip "go is required to compile the CLI"
	sh "$REPO/install.sh"
	[ -e "$PREFIX/$INSTALLED" ]
	printf 'old\n' >"$PREFIX/git-review-lib.sh"
	mkdir -p "$PREFIX/git-review-verbs"
	printf 'old\n' >"$PREFIX/git-review.old.1"
	printf 'old\n' >"$PREFIX/git-review.exe.old.1"

	run sh "$REPO/uninstall.sh"
	[ "$status" -eq 0 ]
	[ ! -e "$PREFIX/git-review" ]
	[ ! -e "$PREFIX/git-review.exe" ]
	[ ! -e "$PREFIX/git-review-lib.sh" ]
	[ ! -e "$PREFIX/git-review-verbs" ]
	[ ! -e "$PREFIX/git-review.old.1" ]
	[ ! -e "$PREFIX/git-review.exe.old.1" ]
}

@test "uninstall.sh leaves unrelated files in PREFIX untouched" {
	command -v go >/dev/null 2>&1 || skip "go is required to compile the CLI"
	sh "$REPO/install.sh"
	printf 'keep me\n' >"$PREFIX/unrelated.txt"
	printf '#!/bin/sh\n' >"$PREFIX/git-other-tool"

	run sh "$REPO/uninstall.sh"
	[ "$status" -eq 0 ]
	[ -e "$PREFIX/unrelated.txt" ]
	[ -e "$PREFIX/git-other-tool" ]
	[ "$(cat "$PREFIX/unrelated.txt")" = "keep me" ]
}
