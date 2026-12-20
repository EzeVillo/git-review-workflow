#!/usr/bin/env bats
#
# git review doctor lists every git-review that git can find, in git's order,
# says which one runs and exits 1 when another copy runs first or is shadowed.
# The other copies are shell stubs that answer --version.

setup() {
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	REPO="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
	# The host PATH without any git-review of its own (a developer machine may
	# have one installed).
	CLEAN=""
	oldifs="$IFS"
	IFS=:
	for d in $PATH; do
		if [ -n "$d" ] && [ ! -e "$d/git-review" ] && [ ! -e "$d/git-review.exe" ]; then
			CLEAN="$CLEAN:$d"
		fi
	done
	IFS="$oldifs"
	CLEAN="${CLEAN#:}"
}

teardown() {
	rm -rf "$TMP"
}

stub() {
	mkdir -p "$1"
	printf '#!/bin/sh\necho %s\n' "$2" >"$1/git-review"
	chmod +x "$1/git-review"
}

@test "doctor: this binary alone on the PATH is fine, also through git" {
	export PATH="$REPO/bin:$CLEAN"
	run git-review doctor
	[ "$status" -eq 0 ]
	[[ "$output" == *"git review runs this binary, and it is the only copy on the PATH."* ]]
	[[ "$output" != *"warning:"* ]]
	run git review doctor
	[ "$status" -eq 0 ]
	[[ "$output" == *"it is the only copy on the PATH"* ]]
}

@test "doctor: another copy before this one runs instead, with its version" {
	stub "$TMP/old" 0.9.0
	export PATH="$TMP/old:$REPO/bin:$CLEAN"
	run "$REPO/bin/git-review" doctor
	[ "$status" -eq 1 ]
	[[ "$output" == *"0.9.0"* ]]
	[[ "$output" == *"warning: git review runs "*"(0.9.0), not this binary."* ]]
	[[ "$output" == *"updating one install does not update the others"* ]]
	[[ "$output" == *"remove the others:"* ]]
	[[ "$output" == *"  delete "*"git-review"* ]]
}

@test "doctor: a copy after this one is shadowed, and this one runs" {
	stub "$TMP/later" 0.11.0
	export PATH="$REPO/bin:$TMP/later:$CLEAN"
	run git review doctor
	[ "$status" -eq 1 ]
	[[ "$output" != *"not this binary"* ]]
	[[ "$output" == *"0.11.0"* ]]
	[[ "$output" == *"warning: only the first copy runs"* ]]
}

@test "doctor: names the installer folder and its uninstaller" {
	stub "$HOME/.local/bin" 0.9.0
	export PATH="$REPO/bin:$HOME/.local/bin:$CLEAN"
	run git review doctor
	[ "$status" -eq 1 ]
	[[ "$output" == *"0.9.0"*"installer"* ]]
	[[ "$output" == *"web-uninstall."* ]]
}

@test "doctor: names an npm install and how to remove it" {
	# The layout npm writes on Windows: a shim beside node_modules.
	prefix="$TMP/npm"
	stub "$prefix" 0.11.0
	mkdir -p "$prefix/node_modules/git-review-workflow/npm"
	printf '#!/bin/sh\n' >"$prefix/node_modules/git-review-workflow/npm/git-review"
	export PATH="$REPO/bin:$prefix:$CLEAN"
	run git review doctor
	[ "$status" -eq 1 ]
	[[ "$output" == *"0.11.0"*"npm"* ]]
	[[ "$output" == *"  npm uninstall -g git-review-workflow"* ]]
}

@test "doctor: no git-review on the PATH says so" {
	export PATH="$CLEAN"
	run "$REPO/bin/git-review" doctor
	[ "$status" -eq 1 ]
	[[ "$output" == *"git finds no git-review on the PATH"* ]]
}

@test "doctor: -h prints its usage and an extra argument is refused" {
	export PATH="$REPO/bin:$CLEAN"
	run git review doctor -h
	[ "$status" -eq 0 ]
	[[ "$output" == *"usage: git review doctor"* ]]
	run git review doctor --porcelain
	[ "$status" -ne 0 ]
	[[ "$output" == *"unexpected argument --porcelain"* ]]
}
