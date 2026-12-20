#!/usr/bin/env bats
load helpers/comments
setup_file() { bats_require_minimum_version 1.13.0; }
setup() { comments_setup; }
teardown() { comments_teardown; }

trace_git() {
	export PERFORMANCE_REAL_GIT="$(command -v git)"
	export PERFORMANCE_CALLS="$COMMENTS_TMP/calls"
	mkdir "$COMMENTS_TMP/trace-bin"
	cat >"$COMMENTS_TMP/trace-bin/git" <<'EOF'
#!/bin/sh
set -eu
printf '%s\n' "$*" >>"$PERFORMANCE_CALLS"
exec "$PERFORMANCE_REAL_GIT" "$@"
EOF
	chmod +x "$COMMENTS_TMP/trace-bin/git"
	export PATH="$COMMENTS_TMP/trace-bin:$PATH"
}

@test "walk status reads branch config walkthrough and range once without changing Git" {
	run --separate-stderr comments_start walk
	[ "$status" -eq 0 ]
	comments_snapshot "$COMMENTS_TMP/before"
	trace_git
	run --separate-stderr git-review status --porcelain
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(printf '%s\n' "$output" | awk -F '\t' '$1=="entry" {n++} END {print n}')" -eq 3 ]
	[ "$(awk '$1=="config" {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 1 ]
	[ "$(awk '$1=="show" && /:.review\/walkthrough.md$/ {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 1 ]
	[ "$(awk '$1=="-c" && $3=="diff" {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 1 ]
	comments_snapshot "$COMMENTS_TMP/after"
	comments_assert_snapshot "$COMMENTS_TMP/before" "$COMMENTS_TMP/after"
}

@test "comments status batches config while retaining the active capture guard" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	trace_git
	run --separate-stderr git-review comments status --porcelain
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(awk '$1=="config" {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 1 ]
	[ "$(printf '%s\n' "$output" | awk -F '\t' '$1=="comments-capture" {n++} END {print n+0}')" -eq 1 ]
}

@test "isolated start skips path transfers and batches comment session reads" {
	export XDG_STATE_HOME="$COMMENTS_TMP/state"
	printf 'developer edit\n' >>sample.txt
	trace_git
	run --separate-stderr git-review start --isolated --offline --step feature/comments
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	review=$(printf '%s\n' "$output" | awk -F '\t' '$1=="review-checkout" {print $2}')
	[ -d "$review" ]
	[ "$(awk '$1=="config" && $2=="--null" {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 2 ]
	[ "$(awk '$1=="-c" && $2=="diff.relative=false" && $3=="diff" && /--diff-filter=AD/ {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 0 ]
	[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$COMMENTS_TIP^{tree}")" ]
	[ "$(git -C "$review" symbolic-ref --short HEAD)" = review/feature/comments ]
	[ "$(git rev-parse HEAD)" = "$COMMENTS_BASE" ]
	[ "$(tail -n 1 sample.txt)" = 'developer edit' ]
	run --separate-stderr git -C "$review" review comments add --document local --text 'Still ready at launch.'
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
}

@test "cursor navigation snapshots config once and invalidates it before writing" {
	run --separate-stderr comments_start walk
	[ "$status" -eq 0 ]
	local before_index before_files
	before_index=$(git hash-object --no-filters "$(git rev-parse --git-path index)")
	before_files=$(git diff --no-ext-diff)
	trace_git
	run --separate-stderr git-review next
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(awk '$1=="config" && $2=="--null" {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 1 ]
	[ "$(awk '$1=="config" && $2!="--null" {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 1 ]
	[ "$(git config branch.review/feature/comments.reviewwalkstep)" = 2 ]
	[ "$(git hash-object --no-filters "$(git rev-parse --git-path index)")" = "$before_index" ]
	[ "$(git diff --no-ext-diff)" = "$before_files" ]
	run --separate-stderr git-review prev
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(git config branch.review/feature/comments.reviewwalkstep)" = 1 ]
}

@test "walk snapshots are refreshed across commands and keep reviewer draft precedence" {
	run --separate-stderr comments_start walk
	[ "$status" -eq 0 ]
	local gitdir draft
	gitdir=$(git rev-parse --absolute-git-dir)
	draft="$gitdir/review-walkthrough/feature/comments.md"
	mkdir -p "${draft%/*}"
	printf '# Reading order\n\n## 1. sample.txt\n\nFirst draft body.\n\n## 2. other file.txt\n\nOther.\n' >"$draft"
	run --separate-stderr git review status --why sample.txt
	[ "$status" -eq 0 ]
	[ "$output" = 'First draft body.' ]
	[ "$stderr" = '' ]
	printf '# Reading order\n\n## 1. sample.txt\n\nChanged draft body.\n\n## 2. other file.txt\n\nOther.\n' >"$draft"
	run --separate-stderr git review status --why sample.txt
	[ "$status" -eq 0 ]
	[ "$output" = 'Changed draft body.' ]
	[ "$stderr" = '' ]
	printf ' \t\n' >"$draft"
	run --separate-stderr git review status --why sample.txt
	[ "$status" -eq 0 ]
	[ "$output" = 'Read the changed line.' ]
	[ "$stderr" = '' ]
}

# The last PID the kernel allocated in this PID namespace. The difference
# across a command counts every process it created, shell subshells included,
# which a git wrapper on PATH cannot see. Linux only.
add_ignored_directories() {
	local i=$1
	while [ "$i" -le "$2" ]; do
		mkdir -p "ignored/d$i" || return
		: >"ignored/d$i/file" || return
		i=$((i + 1))
	done
}

@test "finish does not create a process per ignored directory" {
	mkdir -p .git/info
	printf 'ignored/\n' >>.git/info/exclude
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	printf 'reviewer edit\n' >>sample.txt
	add_ignored_directories 1 20
	local small large
	trace_git
	run --separate-stderr git review finish
	[ "$status" -eq 0 ]
	small=$(wc -l <"$PERFORMANCE_CALLS")
	run --separate-stderr git review finish --abort
	[ "$status" -eq 0 ]
	add_ignored_directories 21 420
	: >"$PERFORMANCE_CALLS"
	run --separate-stderr git review finish
	[ "$status" -eq 0 ]
	large=$(wc -l <"$PERFORMANCE_CALLS")
	echo "git processes: $small with 20 ignored directories, $large with 420"
	# Windows pays about 15 ms per process: 400 directories must not
	# add hundreds of them to every guarded checkout.
	[ "$large" -lt "$((small + 40))" ]
}
