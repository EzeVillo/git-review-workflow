#!/usr/bin/env bats
#
# Tests for the entry point: help, version and what is not a verb. Every verb
# has its own file.

setup() {
	VERSION="$(cat "$BATS_TEST_DIRNAME/../VERSION")"
	export PATH="$BATS_TEST_DIRNAME/../bin:$PATH"
	cd "$BATS_TEST_TMPDIR"
}

# ── listing (-h / --h / no args) ───────────────────────────────────────────────

@test "dispatcher: no arguments prints help and exits 0" {
	run git-review
	[ "$status" -eq 0 ]
	[[ "$output" == *"git review workflow"* ]]
}

@test "dispatcher: -h and --h both print help and exit 0" {
	run git-review -h
	[ "$status" -eq 0 ]
	[[ "$output" == *"git review workflow"* ]]

	run git-review --h
	[ "$status" -eq 0 ]
	[[ "$output" == *"git review workflow"* ]]
}

# ── version (--version / -V) ───────────────────────────────────────────────────

@test "dispatcher: --version prints exactly VERSION and exits 0" {
	run git-review --version
	[ "$status" -eq 0 ]
	[ "$output" = "$VERSION" ]
}

@test "dispatcher: -V prints exactly VERSION and exits 0" {
	run git-review -V
	[ "$status" -eq 0 ]
	[ "$output" = "$VERSION" ]
}

# ── a verb ─────────────────────────────────────────────────────────────────────

@test "dispatcher: -h after the verb is the help of the verb, also through git" {
	for verb in start compare walkthrough status list preview next prev finish save continue abort clean forget comments config ui doctor; do
		run git review "$verb" -h
		[ "$status" -eq 0 ]
		[[ "$output" == *"git review $verb"* ]]
	done
}

@test "dispatcher: the exit code of a verb reaches git" {
	run git review next --no-such-option
	[ "$status" -eq 1 ]
	git init -q repo
	run git -C repo review status --porcelain
	[ "$status" -eq "$(cd repo && git-review status --porcelain >/dev/null 2>&1; echo $?)" ]
}

# ── unknown verbs ──────────────────────────────────────────────────────────────

@test "dispatcher: unknown verb errors, names the verb, suggests -h, exits non-zero" {
	run git-review frobnicate
	[ "$status" -ne 0 ]
	[[ "$output" == *"error:"* ]]
	[[ "$output" == *"'frobnicate' is not a git review command"* ]]
	[[ "$output" == *"git review -h"* ]]
}

@test "dispatcher: unknown verb writes only to stderr, nothing to stdout" {
	# stdout alone must be empty — the diagnostic belongs on stderr
	run sh -c 'git-review frobnicate 2>/dev/null'
	[ "$status" -ne 0 ]
	[ -z "$output" ]
	# stderr alone must carry it
	run sh -c 'git-review frobnicate 2>&1 1>/dev/null'
	[ "$status" -ne 0 ]
	[[ "$output" == *"is not a git review command"* ]]
}

@test "dispatcher: no abbreviation - a verb prefix is not resolved" {
	# 'stat' must not resolve to a hypothetical 'status'; mirrors git bisect
	run git-review stat
	[ "$status" -ne 0 ]
	[[ "$output" == *"'stat' is not a git review command"* ]]
}

# ── path-escape guard ──────────────────────────────────────────────────────────

@test "dispatcher: rejects a verb containing a path separator" {
	run git-review ../bin/status
	[ "$status" -ne 0 ]
	[[ "$output" == *"is not a git review command"* ]]
}

@test "dispatcher: rejects a dot-path verb" {
	run git-review ..
	[ "$status" -ne 0 ]
	[[ "$output" == *"is not a git review command"* ]]
}
