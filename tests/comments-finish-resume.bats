#!/usr/bin/env bats
load helpers/legacy-step
load helpers/comments
setup_file() { bats_require_minimum_version 1.13.0; }
setup() { comments_setup; }
teardown() { comments_teardown; }


prepare_pending_destination_conflict() {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document shared --text 'Pending Shared observation.'
	[ "$status" -eq 0 ]
	comments_refresh_paths
	mkdir .review
	printf 'Concurrent destination prose.\n' >.review/comments.md
	run --separate-stderr git review finish
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'code was extracted but Shared comments could not be prepared'* ]]
}

@test "comments pending prepare refuses another branch before touching either prose" {
	prepare_pending_destination_conflict
	git switch --quiet --discard-changes main
	comments_snapshot "$COMMENTS_TMP/before"
	run --separate-stderr git review comments prepare --context "$COMMENTS_CONTEXT"
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[ "$stderr" = 'error: Shared delivery belongs to another branch or destination' ]
	comments_snapshot "$COMMENTS_TMP/after"
	comments_assert_snapshot "$COMMENTS_TMP/before" "$COMMENTS_TMP/after"
}

@test "comments pending prepare revalidates source custody even when a retained generation exists" {
	prepare_pending_destination_conflict
	git config branch.review/feature/comments.reviewcommentsowner "$COMMENTS_TMP/foreign"
	comments_snapshot "$COMMENTS_TMP/before"
	run --separate-stderr git review comments prepare --context "$COMMENTS_CONTEXT" --check --porcelain
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[ "$stderr" = 'error: comments session belongs to another gitdir' ]
	comments_snapshot "$COMMENTS_TMP/after"
	comments_assert_snapshot "$COMMENTS_TMP/before" "$COMMENTS_TMP/after"
}
