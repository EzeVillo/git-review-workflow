#!/usr/bin/env bats
#
# Preflight for run-bats.sh: the suite copies bin/, or the dispatcher alone, to
# throwaway directories. These tests prove that such a copy still reaches the Go
# dispatcher, so a green suite cannot come from the hook quietly using the shell.

setup() {
	REPO="$BATS_TEST_DIRNAME/../.."
	TMP="$(mktemp -d)"
	export GIT_REVIEW_GO_LOG="$TMP/go.log"
}

teardown() { rm -rf "$TMP"; }

@test "harness: bin/ keeps exactly the entries the product ships" {
	run ls "$REPO/bin"
	[ "$status" -eq 0 ]
	[ "$output" = "$(printf 'git-review\ngit-review-lib.sh\ngit-review-verbs')" ]
}

@test "harness: a copied dispatcher runs in Go and resolves its own verbs" {
	mkdir -p "$TMP/bin/git-review-verbs" "$TMP/repo"
	cp "$REPO/bin/git-review" "$TMP/bin/git-review"
	# status is handled in Go. echoer is not a verb: the dispatcher must reach
	# Go and only then hand the copied file to the shell.
	printf '#!/bin/sh\nprintf "%%s|%%s|%%s\\n" "$GIT_REVIEW_LIBEXEC" "${GIT_REVIEW_GO_DISPATCHER-unset}" "$*"\nexit 7\n' \
		>"$TMP/bin/git-review-verbs/echoer"
	chmod +x "$TMP/bin/git-review" "$TMP/bin/git-review-verbs/echoer"
	git init -q "$TMP/repo"
	cd "$TMP/repo"
	git symbolic-ref HEAD refs/heads/review/unborn
	run "$TMP/bin/git-review" echoer --porcelain
	[ "$status" -eq 7 ]
	[ "$output" = "$TMP/bin|unset|--porcelain" ]
	# Only the Go dispatcher writes this log, and it did so before handing the
	# verb to the fake implementation.
	[ "$(grep -c '^fallback: ' "$GIT_REVIEW_GO_LOG")" -eq 1 ]
}

@test "harness: a symlinked dispatcher runs in Go beside the real file" {
	mkdir -p "$TMP/prefix"
	ln -s "$REPO/bin/git-review" "$TMP/prefix/git-review"
	cd "$TMP"
	PATH="$TMP/prefix:$PATH" run git-review status --porcelain
	[ "$status" -eq 1 ]
	[ "$output" = 'error: not a git repository' ]
	[ "$(wc -l <"$GIT_REVIEW_GO_LOG")" -eq 1 ]
}
