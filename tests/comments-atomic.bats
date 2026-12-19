#!/usr/bin/env bats
# shellcheck disable=SC2154 # bats assigns stderr through run --separate-stderr.
#
# Closing a comparison publishes its two documents as one generation. Whatever
# step fails, the result people already had stays whole, the review stays open
# and the next attempt publishes the complete pair.
load helpers/comments
setup_file() { bats_require_minimum_version 1.13.0; }
setup() {
	comments_setup
	open_comparison
	run --separate-stderr git review comments add --document local --text 'Old local.'
	[ "$status" -eq 0 ]
	comments_refresh_paths
	printf '## 1. Legacy Shared\n\nOld shared.\n' >"$COMMENTS_SHARED"
	run --separate-stderr git review abort
	[ "$status" -eq 0 ]
	comments_refresh_paths
	RESULTS="$(git rev-parse --absolute-git-dir)/review-comments/results/$COMMENTS_CONTEXT"
	PREVIOUS=$(cat "$RESULTS/current")
	cp -R "$RESULTS/$PREVIOUS" "$COMMENTS_TMP/previous"
	open_comparison
	# The first note of this comparison gives it documents of its own.
	run --separate-stderr git review comments add --document local --context "$COMMENTS_CONTEXT" --text 'New local.'
	[ "$status" -eq 0 ]
	comments_refresh_paths
}
teardown() { comments_teardown; }

open_comparison() {
	run --separate-stderr comments_start compare
	[ "$status" -eq 0 ]
}

# prepare_documents <state>: what the open comparison holds when it closes.
prepare_documents() {
	case "$1" in
		absent) rm -f "$COMMENTS_LOCAL" "$COMMENTS_SHARED" ;;
		empty) : >"$COMMENTS_LOCAL"; : >"$COMMENTS_SHARED" ;;
		present) printf 'new local\n' >"$COMMENTS_LOCAL"; printf 'new shared\n' >"$COMMENTS_SHARED" ;;
	esac
	comments_capture_file "$COMMENTS_LOCAL" "$COMMENTS_TMP/want-local"
	comments_capture_file "$COMMENTS_SHARED" "$COMMENTS_TMP/want-shared"
}

assert_previous_result() {
	[ "$(cat "$RESULTS/current")" = "$PREVIOUS" ] &&
		diff -r "$COMMENTS_TMP/previous" "$RESULTS/$PREVIOUS" &&
		[ "$(git symbolic-ref --short HEAD)" = review/feature/comments ]
}

assert_published() {
	local destination document generation
	generation=$(cat "$RESULTS/current")
	[[ "$generation" =~ ^[0-9a-f]{40,64}$ ]] && [ "$generation" != "$PREVIOUS" ] || return 1
	destination="$RESULTS/$generation"
	for document in local shared; do
		comments_capture_file "$destination/$document.md" "$COMMENTS_TMP/got-$document"
		cmp "$COMMENTS_TMP/want-$document.presence" "$COMMENTS_TMP/got-$document.presence" || return 1
		if [ "$(cat "$COMMENTS_TMP/want-$document.presence")" = present ]; then
			cmp "$COMMENTS_TMP/want-$document.bytes" "$COMMENTS_TMP/got-$document.bytes" || return 1
		fi
		[ "$(awk -F '\t' -v key="$document" '$1 == key {print $2}' "$destination/manifest")" = "$(cat "$COMMENTS_TMP/want-$document.presence")" ] || return 1
	done
	[ "$(awk -F '\t' '$1 == "context" {print $2}' "$destination/manifest")" = "$COMMENTS_CONTEXT" ]
}

retry_publishes() {
	run --separate-stderr git review abort
	[ "$status" -eq 0 ] && [ "$stderr" = '' ] && assert_published
}

check_publish() {
	prepare_documents "$1"
	retry_publishes
}

# check_fault <state> <operation> <path pattern> <message>
check_fault() {
	prepare_documents "$1"
	comments_inject_operation "$2" "$3" fail
	run --separate-stderr git review abort
	[ "$status" -eq 1 ] || return 1
	[ "$output" = '' ] || return 1
	[[ "$stderr" == *"error: $4"* ]] || { printf '%s\n' "$stderr" >&2; return 1; }
	[ -f "$COMMENTS_TMP/inject/hit/argument" ] || return 1
	assert_previous_result || return 1
	retry_publishes
}

@test "comments generations publish absent documents as absent" { check_publish absent; }
@test "comments generations publish empty documents as empty" { check_publish empty; }
@test "comments generations publish both documents" { check_publish present; }

@test "comments generation creation failure preserves the previous pair and retries" {
	check_fault present mktemp '*/.generation.*' 'could not create comments generation'
}

@test "comments generations fail the Local copy and retain the previous generation" {
	check_fault present cp '*/local.md' 'could not copy comments document: local'
}

@test "comments generations fail the Shared copy and retain the previous generation" {
	check_fault present cp '*/shared.md' 'could not copy comments document: shared'
}

@test "comments generations reject a failed manifest publish and retry the complete pair" {
	check_fault present mv '*/manifest' 'could not publish comments generation manifest'
}

@test "comments pointer creation failure preserves the previous pair and retries" {
	check_fault present mktemp '*/current.candidate.*' 'could not create comments generation pointer'
}

@test "comments generations failed current rename never exposes a mixed pair and retry succeeds" {
	check_fault present mv '*/current' 'could not publish comments generation pointer'
}

@test "comments generation failure preserves the previous pair when documents were removed" {
	check_fault absent mv '*/current' 'could not publish comments generation pointer'
}

@test "comments generation failure preserves the previous pair when documents were emptied" {
	check_fault empty mv '*/current' 'could not publish comments generation pointer'
}

@test "comments generations detect an edit made while copying without changing current" {
	prepare_documents present
	comments_inject_operation mv '*/manifest' barrier
	git-review abort >"$COMMENTS_TMP/abort.out" 2>"$COMMENTS_TMP/abort.err" &
	local closing=$! code=0
	comments_barrier_arrived "$COMMENTS_TMP/inject"
	printf 'typed while closing\n' >>"$COMMENTS_LOCAL"
	comments_barrier_resume "$COMMENTS_TMP/inject"
	wait "$closing" || code=$?
	[ "$code" -ne 0 ]
	[ ! -s "$COMMENTS_TMP/abort.out" ]
	[ "$(cat "$COMMENTS_TMP/abort.err")" = 'error: comments document is stale' ]
	assert_previous_result
	[ "$(tail -n 1 "$COMMENTS_LOCAL")" = 'typed while closing' ]
	comments_capture_file "$COMMENTS_LOCAL" "$COMMENTS_TMP/want-local"
	retry_publishes
}

@test "comments generations do not let the rename follow a directory named current" {
	rm "$RESULTS/current"
	mkdir "$RESULTS/current"
	run --separate-stderr git review abort
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[[ "$stderr" == 'error: '* ]]
	[ -z "$(find "$RESULTS/current" -mindepth 1 -print)" ]
	[ "$(git symbolic-ref --short HEAD)" = review/feature/comments ]
}
