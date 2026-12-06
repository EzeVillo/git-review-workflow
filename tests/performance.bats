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
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" status --porcelain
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
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" comments status --porcelain
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(awk '$1=="config" {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 1 ]
	[ "$(printf '%s\n' "$output" | awk -F '\t' '$1=="comments-capture" {n++} END {print n+0}')" -eq 1 ]
}

@test "isolated start skips path transfers and batches comment session reads" {
	export XDG_STATE_HOME="$COMMENTS_TMP/state"
	printf 'developer edit\n' >>sample.txt
	trace_git
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" start --isolated --offline --step feature/comments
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
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" next
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(awk '$1=="config" && $2=="--null" {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 1 ]
	[ "$(awk '$1=="config" && $2!="--null" {n++} END {print n+0}' "$PERFORMANCE_CALLS")" -eq 1 ]
	[ "$(git config branch.review/feature/comments.reviewwalkstep)" = 2 ]
	[ "$(git hash-object --no-filters "$(git rev-parse --git-path index)")" = "$before_index" ]
	[ "$(git diff --no-ext-diff)" = "$before_files" ]
	run --separate-stderr sh "$BATS_TEST_DIRNAME/../bin/git-review" prev
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(git config branch.review/feature/comments.reviewwalkstep)" = 1 ]
}

@test "config snapshot preserves multiline bytes included overrides and empty versus absent" {
	local key value
	key='branch.review/feature.reviewsource'
	value=$(printf 'accent: \303\261\tbackslash: \\141\n$(touch must-not-exist)\nlast\n\nx')
	value=${value%x}
	git config --global "$key" global
	git config --file "$COMMENTS_TMP/included" "$key" included
	git config --global include.path "$COMMENTS_TMP/included"
	git config "$key" "$value"
	git config branch.review/feature.reviewempty ''
	export PERFORMANCE_KEY="$key" PERFORMANCE_LIB="$BATS_TEST_DIRNAME/../bin/git-review-lib.sh" PERFORMANCE_ACTUAL="$COMMENTS_TMP/actual"
	git config "$key" >"$COMMENTS_TMP/expected"
	run --separate-stderr sh -c '. "$PERFORMANCE_LIB"; review_config_init; [ "$_review_config_ready" -eq 1 ] || exit 9; review_config_get "$PERFORMANCE_KEY" >"$PERFORMANCE_ACTUAL"'
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	cmp "$COMMENTS_TMP/expected" "$PERFORMANCE_ACTUAL"
	[ ! -e must-not-exist ]
	run --separate-stderr sh -c '. "$PERFORMANCE_LIB"; review_config_init; review_config_get branch.review/feature.reviewempty'
	[ "$status" -eq 0 ]
	[ "$output" = '' ]
	run --separate-stderr sh -c '. "$PERFORMANCE_LIB"; review_config_init; review_config_get branch.review/feature.reviewmissing'
	[ "$status" -eq 1 ]
	[ "$output" = '' ]
	[ "$stderr" = '' ]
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
process_mark() {
	awk '{print $5}' /proc/loadavg
}

add_ignored_directories() {
	local i=$1
	while [ "$i" -le "$2" ]; do
		mkdir -p "ignored/d$i" || return
		: >"ignored/d$i/file" || return
		i=$((i + 1))
	done
}

@test "finish does not create a process per ignored directory" {
	[ -r /proc/loadavg ] || skip 'counting processes needs Linux /proc'
	mkdir -p .git/info
	printf 'ignored/\n' >>.git/info/exclude
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	printf 'reviewer edit\n' >>sample.txt
	add_ignored_directories 1 20
	local before after small large
	before=$(process_mark)
	run --separate-stderr git review finish
	after=$(process_mark)
	[ "$status" -eq 0 ]
	small=$((after - before))
	run --separate-stderr git review finish --abort
	[ "$status" -eq 0 ]
	add_ignored_directories 21 420
	before=$(process_mark)
	run --separate-stderr git review finish
	after=$(process_mark)
	[ "$status" -eq 0 ]
	large=$((after - before))
	echo "processes: $small with 20 ignored directories, $large with 420"
	# Windows pays about 15 ms per process: 400 directories must not
	# add hundreds of them to every guarded checkout.
	[ "$large" -lt "$((small + 40))" ]
}

# The inventory spells each path as octal escapes of its bytes.
inventory_has() {
	local encoded
	encoded=$(printf '%s' "$1" | od -An -v -tu1 | awk '{for (i = 1; i <= NF; i++) printf "\\0%03o", $i}')
	printf '%s\n' "$output" | grep -Fqx "directory $encoded"
}

# bats test_tags=legacy-git
@test "checkout inventory finds repositories below ignored and tracked directories" {
	export PERFORMANCE_LIB="$BATS_TEST_DIRNAME/../bin/git-review-lib.sh"
	mkdir -p .git/info
	printf 'ignored/\n' >>.git/info/exclude
	add_ignored_directories 1 3
	git init --quiet 'ignored/deep/dir with space'
	printf 'local work\n' >'ignored/deep/dir with space/notes'
	# A retained checkout inside a directory that the parent also tracks.
	mkdir -p tracked/kept
	printf 'parent file\n' >tracked/parent.txt
	git add tracked/parent.txt
	git commit --quiet -m 'track a directory'
	git init --quiet tracked/kept
	run --separate-stderr sh -c '. "$PERFORMANCE_LIB"; review_nested_worktrees checkout'
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(printf '%s\n' "$output" | wc -l | tr -d ' ')" -eq 2 ]
	inventory_has 'ignored/deep/dir with space'
	inventory_has tracked/kept
	# Git quotes a non-ASCII name, which switches to the exact NUL records.
	git init --quiet "$(printf 'ignored/caf\303\251')"
	run --separate-stderr sh -c '. "$PERFORMANCE_LIB"; review_nested_worktrees checkout'
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	[ "$(printf '%s\n' "$output" | wc -l | tr -d ' ')" -eq 3 ]
	inventory_has "$(printf 'ignored/caf\303\251')"
	inventory_has 'ignored/deep/dir with space'
	inventory_has tracked/kept
	# A destination that puts a file at the ignored checkout must not discard it.
	blob=$(printf 'replacement\n' | git hash-object -w --stdin)
	GIT_INDEX_FILE="$COMMENTS_TMP/index" git update-index --add --cacheinfo "100644,$blob,ignored/deep/dir with space"
	tree=$(GIT_INDEX_FILE="$COMMENTS_TMP/index" git write-tree)
	export PERFORMANCE_TREE="$tree"
	run --separate-stderr sh -c '. "$PERFORMANCE_LIB"; review_guard_checkout_paths "$PERFORMANCE_TREE"'
	[ "$status" -ne 0 ]
	[[ "$stderr" == *'ignored/deep/dir with space'* ]]
	[ "$(cat 'ignored/deep/dir with space/notes')" = 'local work' ]
}
