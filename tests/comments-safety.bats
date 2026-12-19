#!/usr/bin/env bats
load helpers/comments
setup_file() { bats_require_minimum_version 1.13.0; }
setup() {
	comments_setup
	comments_fixture_context 1111111111111111111111111111111111111111
}
teardown() { comments_teardown; }

@test "comments storage rejects unsafe context tokens before constructing paths" {
	local token
	printf 'sentinel\n' >"$COMMENTS_TMP/sentinel"
	comments_snapshot "$COMMENTS_TMP/before"
	for token in ../sentinel /tmp/escape a/b '' '..' '1;touch sentinel' 'ABCDEF' '1234'; do
		run --separate-stderr git review comments status --porcelain --context "$token"
		[ "$status" -eq 1 ]
		[ "$output" = '' ]
		if [ -z "$token" ]; then [ "$stderr" = 'error: --context requires a nonempty value' ]
		else [ "$stderr" = 'error: invalid comments context token' ]
		fi
	done
	comments_snapshot "$COMMENTS_TMP/after"
	comments_assert_snapshot "$COMMENTS_TMP/before" "$COMMENTS_TMP/after"
	printf 'sentinel\n' >"$COMMENTS_TMP/expected"
	cmp "$COMMENTS_TMP/expected" "$COMMENTS_TMP/sentinel"
}

@test "comments storage rejects a symlink at every storage ancestor" {
	local component parent
	for component in review-comments contexts "$COMMENTS_CONTEXT"; do
		case "$component" in
			review-comments) parent=$(git rev-parse --absolute-git-dir) ;;
			contexts) parent="$COMMENTS_ROOT" ;;
			*) parent="$COMMENTS_ROOT/contexts" ;;
		esac
		mv "$parent/$component" "$COMMENTS_TMP/saved"
		comments_symlink "$COMMENTS_TMP/saved" "$parent/$component"
		run --separate-stderr git review comments status --porcelain --context "$COMMENTS_CONTEXT"
		[ "$status" -eq 1 ]
		[ "$output" = '' ]
		[[ "$stderr" == 'error: unsafe comments path: '* ]]
		rm "$parent/$component"
		mv "$COMMENTS_TMP/saved" "$parent/$component"
	done
}

@test "comments storage refuses another gitdir owner without adopting files" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	comments_fixture_session
	git config branch.review/feature/comments.reviewcommentsowner "$COMMENTS_TMP/another-gitdir"
	comments_snapshot "$COMMENTS_TMP/before"
	run --separate-stderr git review comments status --porcelain
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[ "$stderr" = 'error: comments session belongs to another gitdir' ]
	comments_snapshot "$COMMENTS_TMP/after"
	comments_assert_snapshot "$COMMENTS_TMP/before" "$COMMENTS_TMP/after"
}

@test "comments add rejects duplicate pinned bases without changing the session" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	comments_fixture_session
	printf 'full_base\t%s\nfull_base\t%s\n' "$COMMENTS_BASE" "$COMMENTS_TIP" >>"$COMMENTS_SESSION_DIR/manifest"
	comments_snapshot "$COMMENTS_TMP/before"
	run --separate-stderr git review comments add --document local --text 'Do not append.'
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[ "$stderr" = 'error: comments session ownership does not match' ]
	comments_snapshot "$COMMENTS_TMP/after"
	comments_assert_snapshot "$COMMENTS_TMP/before" "$COMMENTS_TMP/after"
}

review_with_session() {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	comments_fixture_session
}

@test "comments lock refuses an existing unknown owner and preserves it" {
	review_with_session
	mkdir -p "$COMMENTS_ROOT/locks/$COMMENTS_CONTEXT.lock"
	printf 'unknown owner\n' >"$COMMENTS_ROOT/locks/$COMMENTS_CONTEXT.lock/owner"
	run --separate-stderr git review comments add --document local --text 'Blocked.'
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[ "$stderr" = 'error: comments context is locked' ]
	[ "$(cat "$COMMENTS_ROOT/locks/$COMMENTS_CONTEXT.lock/owner")" = 'unknown owner' ]
	[ ! -e "$COMMENTS_SESSION_DIR/local.md" ]
}

@test "comments lock releases its own directory on normal return and operation error" {
	review_with_session
	run --separate-stderr git review comments add --document local --text 'Saved.'
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ ! -e "$COMMENTS_ROOT/locks/$COMMENTS_CONTEXT.lock" ]
	cp "$COMMENTS_SESSION_DIR/local.md" "$COMMENTS_TMP/original"
	comments_inject_operation mv '*/local.md' fail
	run --separate-stderr git review comments add --document local --text 'Not saved.'
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[[ "$stderr" == *'error: could not replace comments document; candidate preserved at '* ]]
	[ ! -e "$COMMENTS_ROOT/locks/$COMMENTS_CONTEXT.lock" ]
	cmp "$COMMENTS_TMP/original" "$COMMENTS_SESSION_DIR/local.md"
}

@test "comments lock releases on termination after a synchronized acquisition" {
	# Windows ends a process without telling it, so nothing can be released there.
	case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) skip 'TerminateProcess cannot be handled' ;; esac
	review_with_session
	comments_inject_operation tail '*/local.md.candidate.*' barrier
	git-review comments add --document local --text 'Interrupted.' >"$COMMENTS_TMP/lock.out" 2>"$COMMENTS_TMP/lock.err" &
	local holder=$!
	comments_barrier_arrived "$COMMENTS_TMP/inject"
	local owner
	owner=$(awk -F '\t' '$1 == "pid" {print $2}' "$COMMENTS_ROOT/locks/$COMMENTS_CONTEXT.lock/owner")
	[[ "$owner" =~ ^[0-9]+$ ]]
	kill -TERM "$owner"
	# The step in progress finishes first; the signal is handled after it.
	comments_barrier_resume "$COMMENTS_TMP/inject"
	local holder_status=0
	wait "$holder" || holder_status=$?
	[ "$holder_status" -eq 143 ]
	[ ! -e "$COMMENTS_ROOT/locks/$COMMENTS_CONTEXT.lock" ]
	[ ! -s "$COMMENTS_TMP/lock.out" ]
	[ ! -e "$COMMENTS_SESSION_DIR/local.md" ]
}

@test "comments writer rejects symlink targets without touching outside sentinel" {
	review_with_session
	printf 'sentinel\n' >"$COMMENTS_TMP/sentinel"
	comments_symlink "$COMMENTS_TMP/sentinel" "$COMMENTS_SESSION_DIR/local.md"
	run --separate-stderr git review comments add --document local --text 'Outside.'
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[[ "$stderr" == 'error: unsafe comments path: '* ]]
	[ -L "$COMMENTS_SESSION_DIR/local.md" ]
	[ "$(cat "$COMMENTS_TMP/sentinel")" = sentinel ]
}

@test "comments manifest directories are rejected instead of receiving a moved candidate" {
	local manifest="$COMMENTS_ROOT/contexts/$COMMENTS_CONTEXT/manifest"
	mv "$manifest" "$COMMENTS_TMP/context-manifest"
	mkdir "$manifest"
	run --separate-stderr git review comments status --context "$COMMENTS_CONTEXT" --porcelain
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[[ "$stderr" == 'error: unsafe comments path: '* ]]
	[ -z "$(find "$manifest" -mindepth 1 -print)" ]
}

@test "comments retained result refuses a context manifest owned by another gitdir" {
	comments_fixture_result
	printf 'Retained private prose.\n' >"$COMMENTS_RESULT_DIR/local.md"
	printf 'context\t%s\nkind\treview\nowner_gitdir\t%s\n' "$COMMENTS_CONTEXT" "$COMMENTS_TMP/foreign" >"$COMMENTS_ROOT/contexts/$COMMENTS_CONTEXT/manifest"
	comments_snapshot "$COMMENTS_TMP/before"
	run --separate-stderr git review comments status --context "$COMMENTS_CONTEXT" --porcelain
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[ "$stderr" = 'error: comments context belongs to another gitdir' ]
	comments_snapshot "$COMMENTS_TMP/after"
	comments_assert_snapshot "$COMMENTS_TMP/before" "$COMMENTS_TMP/after"
}
