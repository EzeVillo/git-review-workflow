#!/usr/bin/env bats
#
# Windows refuses to rename or delete a file that another process has open, and
# to rename a directory with an open file inside. An antivirus does that to a new
# file, and so does a panel that reads the comments while a command writes them.
load helpers/comments
setup_file() { bats_require_minimum_version 1.13.0; }
setup() {
	case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) ;; *) skip 'only Windows refuses to move an open file' ;; esac
	comments_setup
	comments_start whole >/dev/null
	COMMENTS_ROOT="$(git rev-parse --absolute-git-dir)/review-comments"
	HOLDER=
}
teardown() {
	[ -n "${COMMENTS_TMP:-}" ] || return 0
	let_go
	comments_teardown
}

# hold_file opens a file like a reader that does not share its deletion. It stays
# open until let_go, or until 700 ms after let_go_soon.
hold_file() {
	HELD_FILE=$(cygpath -w "$1") HELD_SIGNAL=$(cygpath -w "$COMMENTS_TMP/hold") powershell.exe -NoProfile -NonInteractive -Command '
		$ErrorActionPreference = "Stop"
		$file = [IO.File]::Open($env:HELD_FILE, "Open", "Read", "Read")
		New-Item -ItemType File "$env:HELD_SIGNAL.ready" | Out-Null
		$limit = (Get-Date).AddSeconds(90)
		while (!(Test-Path "$env:HELD_SIGNAL.now") -and (Get-Date) -lt $limit) {
			if (Test-Path "$env:HELD_SIGNAL.soon") { Start-Sleep -Milliseconds 700; break }
			Start-Sleep -Milliseconds 10
		}
		$file.Close()' </dev/null >"$COMMENTS_TMP/hold.log" 2>&1 3>&- &
	HOLDER=$!
	local waited=0
	while [ ! -e "$COMMENTS_TMP/hold.ready" ]; do
		if [ "$waited" -ge 600 ]; then cat "$COMMENTS_TMP/hold.log" >&2; return 1; fi
		waited=$((waited + 1))
		sleep 0.05
	done
}
let_go_soon() { : >"$COMMENTS_TMP/hold.soon"; }
let_go() {
	[ -n "$HOLDER" ] || return 0
	: >"$COMMENTS_TMP/hold.now"
	wait "$HOLDER" || :
	HOLDER=
}

# add_until_rename BODY PATTERN: starts an add that stops before the rename of
# PATTERN, and leaves its source in RENAMED.
add_until_rename() {
	comments_inject_operation mv "$2" barrier
	git-review comments add --document local --text "$1" >"$COMMENTS_TMP/add.out" 2>"$COMMENTS_TMP/add.err" 3>&- &
	ADDER=$!
	comments_barrier_arrived "$COMMENTS_TMP/inject"
	RENAMED=$(cat "$COMMENTS_TMP/inject/hit/argument")
}
finish_add() {
	local add_status=0
	comments_barrier_resume "$COMMENTS_TMP/inject"
	wait "$ADDER" || add_status=$?
	cat "$COMMENTS_TMP/add.err" >&2
	[ "$add_status" -eq 0 ]
	[ ! -s "$COMMENTS_TMP/add.err" ]
}
local_document() {
	printf '%s/sessions/%s/local.md\n' "$COMMENTS_ROOT" "$(git config branch.review/feature/comments.reviewcommentssession)"
}

@test "the first comment is saved while another process reads the session it replaces" {
	local before
	before=$(git config branch.review/feature/comments.reviewcommentssession)
	hold_file "$COMMENTS_ROOT/sessions/$before/manifest"
	run --separate-stderr git review comments add --document local --text 'Saved at the first try.'
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(git config branch.review/feature/comments.reviewcommentssession)" != "$before" ]
	[ "$(tail -n 1 "$(local_document)")" = 'Saved at the first try.' ]
	# What could not be deleted has no comments and stops nothing later.
	let_go
	run --separate-stderr git review comments status --porcelain
	[ "$status" -eq 0 ]
	run --separate-stderr git review abort
	[ "$status" -eq 0 ]
	run --separate-stderr git review start --offline --no-walk feature/comments
	[ "$status" -eq 0 ]
}

@test "the first comment waits for a process that has a file of the new session open" {
	add_until_rename 'Saved after the wait.' '*/sessions/.new.*'
	hold_file "$RENAMED/manifest"
	let_go_soon
	finish_add
	[ "$(tail -n 1 "$(local_document)")" = 'Saved after the wait.' ]
	[ ! -e "$RENAMED" ]
}

@test "a comment waits for a process that is reading the document" {
	git review comments add --document local --text 'First.' >/dev/null
	local document
	document=$(local_document)
	add_until_rename 'Second.' '*/local.md.candidate.*'
	hold_file "$document"
	let_go_soon
	finish_add
	[ "$(tail -n 1 "$document")" = 'Second.' ]
	[ "$(grep -c '^## ' "$document")" -eq 2 ]
	[ -z "$(find "$(dirname "$document")" -name '*.candidate.*')" ]
}
