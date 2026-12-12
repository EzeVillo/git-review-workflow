#!/usr/bin/env bats
load helpers/comments
setup_file() { bats_require_minimum_version 1.13.0; }
setup() { comments_setup; }
teardown() { comments_teardown; }

# Every custody check must read the metadata again once its lock is held, but how
# many snapshots a verb needs is up to the implementation. So the faults below
# are timed by what is on disk when a snapshot is requested, not by its ordinal:
#   CLOSE_FAIL_LOCKED=1     the first snapshot under the custody lock fails
#   CLOSE_CHANGE_LOCKED=1   the owner changed just before that snapshot
#   CLOSE_DEST_LOCKED=1     the destination is claimed under the lock, after the
#                           checks made on taking it (two snapshots in the shell)
#                           and at the latest once the new manifest is prepared
trace_close() {
	export CLOSE_REAL_GIT="$(command -v git)" CLOSE_CALLS="$COMMENTS_TMP/calls"
	export CLOSE_COMMENTS="$(git rev-parse --absolute-git-dir)/review-comments"
	export CLOSE_LOCKED="$COMMENTS_TMP/locked" CLOSE_HIT="$COMMENTS_TMP/close.hit"
	: >"$CLOSE_CALLS"
	: >"$CLOSE_LOCKED"
	mkdir "$COMMENTS_TMP/trace"
	cat >"$COMMENTS_TMP/trace/git" <<'EOF'
#!/bin/sh
set -eu
printf '%s\n' "$*" >>"$CLOSE_CALLS"
if [ "${1:-}" = config ] && [ "${2:-}" = --null ]; then
	if [ "${CLOSE_FAIL:-0}" = 1 ]; then exit 7; fi
	held=0
	for lock in "$CLOSE_COMMENTS"/locks/*.lock; do
		if [ -d "$lock" ]; then held=1; fi
	done
	if [ "$held" -eq 1 ]; then
		printf 'read\n' >>"$CLOSE_LOCKED"
		n=$(awk 'END {print NR}' "$CLOSE_LOCKED")
		if [ "${CLOSE_FAIL_LOCKED:-0}" = 1 ] && [ "$n" -eq 1 ]; then
			printf 'hit\n' >"$CLOSE_HIT"
			exit 7
		fi
		if [ "${CLOSE_CHANGE_LOCKED:-0}" = 1 ] && [ "$n" -eq 1 ]; then
			"$CLOSE_REAL_GIT" config "branch.${CLOSE_SOURCE:-review/feature/comments}.reviewcommentsowner" /another/gitdir
			printf 'hit\n' >"$CLOSE_HIT"
		fi
		if [ "${CLOSE_DEST_LOCKED:-0}" = 1 ] && [ ! -e "$CLOSE_HIT" ]; then
			prepared=0
			for candidate in "$CLOSE_COMMENTS"/sessions/*/manifest.candidate.*; do
				if [ -e "$candidate" ]; then prepared=1; fi
			done
			if [ "$n" -eq 3 ] || [ "$prepared" -eq 1 ]; then
				"$CLOSE_REAL_GIT" config "branch.${CLOSE_TARGET:-review-saved/feature/comments}.reviewcommentssession" bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
				printf 'hit\n' >"$CLOSE_HIT"
			fi
		fi
	fi
fi
exec "$CLOSE_REAL_GIT" "$@"
EOF
	chmod +x "$COMMENTS_TMP/trace/git"
	export PATH="$COMMENTS_TMP/trace:$PATH"
}

# Metadata is read in whole snapshots: never more than the budget, and at least
# one of them with the custody lock held.
assert_snapshots() {
	local total
	total=$(awk '$1=="config" && $2=="--null" {n++} END {print n+0}' "$CLOSE_CALLS")
	if [ "$total" -gt "$1" ]; then printf '%s metadata snapshots, expected at most %s\n' "$total" "$1" >&2; return 1; fi
	if [ ! -s "$CLOSE_LOCKED" ]; then printf 'no metadata snapshot under the custody lock\n' >&2; return 1; fi
}

guard() { git review status --porcelain | awk -F '\t' '$1=="guard" {print $2}'; }

@test "guarded save batches metadata reads and retains the complete review" {
	comments_start walk >/dev/null
	git review comments add --document local --text 'Keep this prose.' >/dev/null
	comments_refresh_paths
	before=$(cat "$COMMENTS_LOCAL")
	token=$(guard)
	trace_close
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" --expect-state "$token" save
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	# The sixth snapshot is the fresh custody check immediately before publishing
	# the transfer manifest; full Comments state is no longer reconstructed there.
	assert_snapshots 6
	[ "$(awk '$1=="config" && $2 ~ /^branch.review\/feature\/comments\./ {n++} END {print n+0}' "$CLOSE_CALLS")" -eq 0 ]
	[ "$(awk '$1=="merge-base" {n++} END {print n+0}' "$CLOSE_CALLS")" -eq 0 ]
	[ "$(git branch --show-current)" = main ]
	git show-ref --verify --quiet refs/heads/review-saved/feature/comments
	[ "$(cat "$COMMENTS_LOCAL")" = "$before" ]
	run --separate-stderr git review continue feature/comments
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/feature/comments.reviewwalkstep)" = 1 ]
	[ "$(cat "$COMMENTS_LOCAL")" = "$before" ]
}

@test "guarded cancel batches metadata without removing custody rechecks" {
	comments_start walk >/dev/null
	token=$(guard)
	trace_close
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" --expect-state "$token" abort
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	assert_snapshots 4
	[ "$(awk '$1=="config" && $2 ~ /^branch.review\/feature\/comments\./ {n++} END {print n+0}' "$CLOSE_CALLS")" -eq 0 ]
	[ "$(git branch --show-current)" = main ]
	[ "$(git branch --list review/feature/comments)" = '' ]
	[ "$(git status --porcelain)" = '' ]
}

check_changed_owner() {
	comments_start walk >/dev/null
	git review comments add --document local --text 'Must remain recoverable.' >/dev/null
	comments_refresh_paths
	before=$(cat "$COMMENTS_LOCAL")
	token=$(guard)
	export CLOSE_CHANGE_LOCKED=1
	trace_close
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" --expect-state "$token" "$1"
	[ "$(cat "$CLOSE_HIT")" = hit ]
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: comments session belongs to another gitdir' ]
	[ "$output" = '' ]
	[ "$(git branch --show-current)" = review/feature/comments ]
	[ "$(git branch --list review-saved/feature/comments)" = '' ]
	[ "$(cat "$COMMENTS_LOCAL")" = "$before" ]
}

@test "save rereads ownership after acquiring its lock" { check_changed_owner save; }
@test "cancel rereads ownership after acquiring its lock" { check_changed_owner abort; }

@test "save refuses a destination claimed after its first custody preflight" {
	comments_start walk >/dev/null
	git review comments add --document local --text 'Keep private prose on failure.' >/dev/null
	comments_refresh_paths
	before=$(cat "$COMMENTS_LOCAL")
	token=$(guard)
	export CLOSE_DEST_LOCKED=1
	trace_close
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" --expect-state "$token" save
	[ "$(cat "$CLOSE_HIT")" = hit ]
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: another comments session owns the destination' ]
	[ "$output" = '' ]
	[ "$(git branch --show-current)" = review/feature/comments ]
	! git show-ref --verify --quiet refs/heads/review-saved/feature/comments
	[ "$(cat "$COMMENTS_LOCAL")" = "$before" ]
	[ "$(awk -F '\t' '$1=="custodian" {print $2}' "${COMMENTS_LOCAL%/*}/manifest")" = review/feature/comments ]
	[ "$(git config branch.review-saved/feature/comments.reviewcommentssession)" = bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb ]
}

@test "a failed post-lock snapshot keeps the active review and its prose" {
	comments_start walk >/dev/null
	git review comments add --document local --text 'Keep this after a read failure.' >/dev/null
	comments_refresh_paths
	before=$(cat "$COMMENTS_LOCAL")
	token=$(guard)
	export CLOSE_FAIL_LOCKED=1
	trace_close
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" --expect-state "$token" save
	[ "$(cat "$CLOSE_HIT")" = hit ]
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: could not read review metadata' ]
	[ "$output" = '' ]
	[ "$(git branch --show-current)" = review/feature/comments ]
	[ "$(git branch --list review-saved/feature/comments)" = '' ]
	[ "$(cat "$COMMENTS_LOCAL")" = "$before" ]
}

@test "a failed close snapshot rejects the operation without changing Git" {
	comments_start walk >/dev/null
	token=$(guard)
	comments_snapshot "$COMMENTS_TMP/before"
	export CLOSE_FAIL=1
	trace_close
	for verb in save abort; do
		run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" --expect-state "$token" "$verb"
		[ "$status" -eq 1 ]
		[ "$stderr" = 'error: could not read review metadata' ]
		[ "$output" = '' ]
	done
	unset CLOSE_FAIL
	comments_snapshot "$COMMENTS_TMP/after"
	comments_assert_snapshot "$COMMENTS_TMP/before" "$COMMENTS_TMP/after"
}

check_continue_batches() {
	comments_start "$1" >/dev/null
	git review comments add --document local --text 'Private prose survives resume.' >/dev/null
	git review comments add --document shared --text 'Shared preparation survives resume.' >/dev/null
	comments_refresh_paths
	cp "$COMMENTS_LOCAL" "$COMMENTS_TMP/local-before"
	cp "$COMMENTS_SHARED" "$COMMENTS_TMP/shared-before"
	printf 'private code edit\n' >>sample.txt
	comments_snapshot "$COMMENTS_TMP/before"
	git review save >/dev/null
	trace_close
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" continue feature/comments
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(git branch --show-current)" = review/feature/comments ]
	[ "$(git branch --list review-saved/feature/comments)" = '' ]
	# Source metadata is read in snapshots, including each custody boundary.
	[ "$(awk '$1=="config" && NF==2 && $2 ~ /^branch.review-saved\/feature\/comments\./ {n++} END {print n+0}' "$CLOSE_CALLS")" -eq 0 ]
	local snapshots=5
	if [ "$1" = walk ]; then snapshots=6; fi
	assert_snapshots "$snapshots"
	cmp "$COMMENTS_TMP/local-before" "$COMMENTS_LOCAL"
	cmp "$COMMENTS_TMP/shared-before" "$COMMENTS_SHARED"
	comments_snapshot "$COMMENTS_TMP/after"
	comments_assert_snapshot "$COMMENTS_TMP/before" "$COMMENTS_TMP/after" index staged unstaged worktree
}

@test "whole continue batches metadata and preserves code and both preparations" { check_continue_batches whole; }
@test "step continue batches metadata and preserves code and both preparations" { check_continue_batches step; }
@test "walk continue reloads restored cursor metadata before reporting" { check_continue_batches walk; }

@test "continue rereads saved ownership after acquiring its lock" {
	comments_start whole >/dev/null
	git review comments add --document local --text 'Do not lose this preparation.' >/dev/null
	comments_refresh_paths
	cp "$COMMENTS_LOCAL" "$COMMENTS_TMP/local-before"
	git review save >/dev/null
	local saved_tip
	saved_tip=$(git rev-parse review-saved/feature/comments)
	export CLOSE_SOURCE=review-saved/feature/comments CLOSE_CHANGE_LOCKED=1
	trace_close
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" continue feature/comments
	[ "$(cat "$CLOSE_HIT")" = hit ]
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: comments session belongs to another gitdir' ]
	[ "$output" = '' ]
	[ "$(git branch --show-current)" = main ]
	[ "$(git status --porcelain)" = '' ]
	[ "$(git rev-parse review-saved/feature/comments)" = "$saved_tip" ]
	[ "$(git branch --list review/feature/comments)" = '' ]
	cmp "$COMMENTS_TMP/local-before" "$COMMENTS_LOCAL"
}

@test "continue stops on a failed post-lock metadata snapshot" {
	comments_start whole >/dev/null
	git review save >/dev/null
	export CLOSE_FAIL_LOCKED=1
	trace_close
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" continue feature/comments
	[ "$(cat "$CLOSE_HIT")" = hit ]
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: could not read review metadata' ]
	[ "$output" = '' ]
	[ "$(git branch --show-current)" = main ]
	[ "$(git status --porcelain)" = '' ]
	git show-ref --verify --quiet refs/heads/review-saved/feature/comments
	[ "$(git branch --list review/feature/comments)" = '' ]
}
