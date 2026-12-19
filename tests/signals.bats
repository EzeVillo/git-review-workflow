#!/usr/bin/env bats
# shellcheck disable=SC2154 # bats assigns status, output and stderr.
#
# Ctrl+C and SIGTERM. Every verb that writes is interrupted at each of its git
# processes in turn, from an identical copy of the repository. Whatever the
# point, nothing may stay locked and the review must be usable: either the
# operation did not happen and can be run again, or it is complete.
load helpers/comments
setup_file() { bats_require_minimum_version 1.13.0; }
setup() {
	case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) skip 'TerminateProcess cannot be handled' ;; esac
	comments_setup
	SIGNAL_REAL=$(command -v git)
	export SIGNAL_REAL SIGNAL_COUNT="$COMMENTS_TMP/count" SIGNAL_AT=0
	mkdir "$COMMENTS_TMP/wrap"
	# Counts the git processes the CLI starts and signals the CLI right after
	# the chosen one, which is when a pending signal has to be handled.
	cat >"$COMMENTS_TMP/wrap/git" <<'WRAPPER'
#!/bin/sh
n=$(($(cat "$SIGNAL_COUNT") + 1))
echo "$n" >"$SIGNAL_COUNT"
if [ "$n" -eq "$SIGNAL_AT" ]; then
	code=0
	"$SIGNAL_REAL" "$@" || code=$?
	echo "$*" >"$SIGNAL_COUNT.hit"
	kill -TERM "$PPID"
	exit "$code"
fi
exec "$SIGNAL_REAL" "$@"
WRAPPER
	chmod +x "$COMMENTS_TMP/wrap/git"
}
teardown() { if [ -n "${COMMENTS_TMP:-}" ]; then comments_teardown; fi; }

# The repository keeps its path, because reviews record absolute paths.
keep_state() { rm -rf "$COMMENTS_TMP/kept"; cp -a "$COMMENTS_WORK" "$COMMENTS_TMP/kept"; }
restore_state() {
	cd "$COMMENTS_TMP" || return
	rm -rf "$COMMENTS_WORK"
	cp -a "$COMMENTS_TMP/kept" "$COMMENTS_WORK"
	cd "$COMMENTS_WORK" || return
}

interrupted() {
	SIGNAL_AT=$1
	shift
	echo 0 >"$SIGNAL_COUNT"
	rm -f "$SIGNAL_COUNT.hit"
	run --separate-stderr env PATH="$COMMENTS_TMP/wrap:$PATH" SIGNAL_AT="$SIGNAL_AT" git-review "$@"
}

nothing_left_behind() {
	local gitdir left
	gitdir=$(git rev-parse --absolute-git-dir)
	left=$(find "$gitdir" \( -name '*.lock' -o -name 'index.review*' -o -name 'workspace-edits*' -o -name '*.tmp.*' \) -print)
	if [ -n "$left" ]; then
		printf 'left behind: %s\n' "$left" >&2
		return 1
	fi
}

# sweep <check> <verb arguments...>: <check> receives nothing and looks at the
# repository the interrupted verb left.
sweep() {
	local check=$1 n=0 interruptions=0
	shift
	keep_state
	while :; do
		n=$((n + 1))
		restore_state
		interrupted "$n" "$@"
		[ -f "$SIGNAL_COUNT.hit" ] || break
		if [ "$status" -eq 143 ]; then interruptions=$((interruptions + 1)); fi
		if { [ "$status" -ne 143 ] && [ "$status" -ne 0 ]; } || ! nothing_left_behind || ! "$check"; then
			printf 'interrupted at git process %s: %s\nexit %s\n%s\n%s\n' \
				"$n" "$(cat "$SIGNAL_COUNT.hit")" "$status" "$output" "$stderr" >&2
			return 1
		fi
	done
	[ "$interruptions" -gt 0 ]
}

edits_present() { grep -q 'review edit' sample.txt; }
on_review() { [ "$(git symbolic-ref --short HEAD)" = review/feature/comments ]; }
quiet_run() { "$@" >"$COMMENTS_TMP/quiet" 2>&1 || { cat "$COMMENTS_TMP/quiet" >&2; return 1; }; }

opened_or_not() {
	if on_review; then
		[ "$(git diff --cached --name-only | wc -l | tr -d ' ')" -eq 2 ] || return 1
		quiet_run git review abort
	else
		[ "$(git symbolic-ref --short HEAD)" = main ] || return 1
		[ -z "$(git status --porcelain)" ] || return 1
		quiet_run git review start --offline "$@" feature/comments
	fi
}

start_whole() { opened_or_not --no-walk; }
start_step() { opened_or_not --step; }

@test "start interrupted at any git process opens the review or leaves none" {
	sweep start_whole start --offline --no-walk feature/comments
}

@test "start --step interrupted at any git process opens the review or leaves none" {
	sweep start_step start --offline --step feature/comments
}

@test "compare interrupted at any git process opens the review or leaves none" {
	compared() {
		if on_review; then quiet_run git review abort
		else
			[ "$(git symbolic-ref --short HEAD)" = main ] || return 1
			quiet_run git review compare --no-walk main feature/comments
		fi
	}
	sweep compared compare --no-walk main feature/comments
}

open_edited_review() {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document local --text 'Keep this note.'
	[ "$status" -eq 0 ]
	printf 'review edit\n' >>sample.txt
}

note_present() {
	git review comments status --porcelain | awk -F '\t' '$1=="comments-document" && $4=="local" {print $2}' >"$COMMENTS_TMP/note-path" || return 1
	grep -q 'Keep this note.' "$(cat "$COMMENTS_TMP/note-path")"
}

@test "save interrupted at any git process keeps the edits and the note" {
	open_edited_review
	saved_or_not() {
		if on_review; then
			edits_present && note_present || return 1
			# A reserved copy may stay; the open review is the one that counts.
			if git rev-parse -q --verify refs/heads/review-saved/feature/comments >/dev/null; then
				quiet_run git review forget --saved feature/comments || return 1
				edits_present && note_present || return 1
			fi
			quiet_run git review save || return 1
		fi
		[ "$(git symbolic-ref --short HEAD)" = main ] || return 1
		quiet_run git review continue feature/comments && edits_present && note_present
	}
	sweep saved_or_not save
}

@test "continue interrupted at any git process keeps the edits and the note" {
	open_edited_review
	quiet_run git review save
	resumed_or_not() {
		if ! on_review; then
			[ "$(git symbolic-ref --short HEAD)" = main ] || return 1
			quiet_run git review continue feature/comments || return 1
		fi
		edits_present && note_present
	}
	sweep resumed_or_not continue feature/comments
}

@test "finish interrupted at any git process can be undone with the edits intact" {
	open_edited_review
	finished_or_not() {
		if ! on_review || [ -n "$(git config branch.review/feature/comments.reviewundohead)" ]; then
			quiet_run git review finish --abort || return 1
		fi
		on_review && edits_present && note_present || return 1
		quiet_run git review finish && edits_present
	}
	sweep finished_or_not finish
}

@test "finish --abort interrupted at any git process returns to the review on retry" {
	open_edited_review
	quiet_run git review finish
	reopened_or_not() {
		if ! on_review || [ -n "$(git config branch.review/feature/comments.reviewundohead)" ]; then
			quiet_run git review finish --abort || return 1
		fi
		on_review && edits_present && note_present && quiet_run git review finish
	}
	sweep reopened_or_not finish --abort
}

@test "abort interrupted at any git process leaves the review or removes it whole" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document local --text 'Keep this note.'
	[ "$status" -eq 0 ]
	aborted_or_not() {
		if on_review; then note_present && quiet_run git review abort || return 1; fi
		[ "$(git symbolic-ref --short HEAD)" = main ] || return 1
		quiet_run git review start --offline --no-walk feature/comments
	}
	sweep aborted_or_not abort
}

@test "clean interrupted at any git process leaves the review or removes it whole" {
	open_edited_review
	quiet_run git review finish
	git commit --quiet -am 'apply review'
	git switch --quiet main
	cleaned_or_not() {
		if git rev-parse -q --verify refs/heads/review/feature/comments >/dev/null; then
			quiet_run git review clean feature/comments || return 1
		fi
		! git rev-parse -q --verify refs/heads/review/feature/comments >/dev/null
	}
	sweep cleaned_or_not clean feature/comments
}

@test "comments add interrupted at any git process writes the whole note or nothing" {
	open_edited_review
	added_or_not() {
		note_present || return 1
		case "$(grep -c 'Second note.' "$(cat "$COMMENTS_TMP/note-path")")" in
			0) quiet_run git review comments add --document local --text 'Second note.' ;;
			1) ;;
			*) return 1 ;;
		esac
	}
	sweep added_or_not comments add --document local --text 'Second note.'
}

@test "Ctrl+C ends a command that has nothing to undo" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	interrupted 1 status --porcelain
	[ "$status" -eq 143 ]
}
