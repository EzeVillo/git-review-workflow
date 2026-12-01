#!/usr/bin/env bats
load helpers/legacy-step
load helpers/comments
setup_file() { bats_require_minimum_version 1.13.0; }
setup() { comments_setup; }
teardown() { comments_teardown; }

check_finish_delivery() {
	run --separate-stderr comments_start "$1"
	[ "$status" -eq 0 ]
	local tip
	tip=$(git config branch.review/feature/comments.reviewtip)
	run --separate-stderr git review comments add --document local --text 'Private observation stays private.'
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document shared --text 'Shared question goes to the output.'
	[ "$status" -eq 0 ]
	comments_refresh_paths
	cp "$COMMENTS_LOCAL" "$COMMENTS_TMP/local"
	cp "$COMMENTS_SHARED" "$COMMENTS_TMP/shared"
	if [ "$2" = code ]; then printf 'reviewer correction\n' >>sample.txt; fi
	run --separate-stderr git review finish
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review-fixes/feature/comments ]
	[ "$(git rev-parse HEAD)" = "$tip" ]
	cmp "$COMMENTS_TMP/shared" .review/comments.md
	[ "$(git ls-files -- .review/comments.md)" = .review/comments.md ]
	git show :.review/comments.md >"$COMMENTS_TMP/staged-shared"
	cmp "$COMMENTS_TMP/shared" "$COMMENTS_TMP/staged-shared"
	if [ "$2" = code ]; then
		[ "$(git diff --cached --name-only)" = $'.review/comments.md\nsample.txt' ]
		[ "$(tail -n 1 sample.txt)" = 'reviewer correction' ]
	else
		[ "$(git diff --cached --name-only)" = .review/comments.md ]
	fi
	comments_refresh_paths
	cmp "$COMMENTS_TMP/local" "$COMMENTS_LOCAL"
	cmp "$COMMENTS_TMP/shared" "$COMMENTS_SHARED"
	run --separate-stderr git review clean --keep-fixes feature/comments
	[ "$status" -eq 0 ]
	comments_refresh_paths
	cmp "$COMMENTS_TMP/local" "$COMMENTS_LOCAL"
	cmp "$COMMENTS_TMP/shared" "$COMMENTS_SHARED"
}

@test "comments whole finish delivers Shared with no code correction commit" { check_finish_delivery whole prose; }
@test "comments whole finish stages Shared together with code corrections" { check_finish_delivery whole code; }
@test "comments walk finish delivers Shared with no code correction commit" { check_finish_delivery walk prose; }
@test "comments walk finish stages Shared together with code corrections" { check_finish_delivery walk code; }
@test "comments step finish delivers Shared with no code correction commit" { check_finish_delivery step prose; }
@test "comments step finish stages Shared together with code corrections" { check_finish_delivery step code; }

@test "in-place Undo keeps Shared published when a worktree claims the review during checkout" {
	comments_start whole
	local review=review/feature/comments source=feature/comments
	local source_before
	source_before=$(git rev-parse "$COMMENTS_TIP^")
	git update-ref "refs/heads/$source" "$source_before" "$COMMENTS_TIP"
	git review comments add --document local --text 'Keep the published Local notes.'
	git review comments add --document shared --text 'Keep the staged Shared notes.'
	comments_refresh_paths
	local shared_path=$COMMENTS_SHARED
	local pointer="$(git rev-parse --absolute-git-dir)/review-comments/results/$COMMENTS_CONTEXT/current"
	printf 'correction\n' >>sample.txt
	git review finish --update-source
	local index_before status_before published
	index_before=$(git write-tree)
	status_before=$(git status --porcelain)
	published=$(cat "$pointer")
	cp .review/comments.md "$COMMENTS_TMP/delivered"
	[ ! -e "$shared_path" ]

	git worktree add -q --detach "$COMMENTS_TMP/other" main
	export UNDO_TEST_GIT="$(command -v git)" UNDO_TEST_OTHER="$COMMENTS_TMP/other"
	mkdir "$COMMENTS_TMP/wrapper"
	cat >"$COMMENTS_TMP/wrapper/git" <<'EOF'
#!/bin/sh
set -eu
if [ "$*" = 'switch -q --discard-changes --no-overwrite-ignore review/feature/comments' ]; then
	"$UNDO_TEST_GIT" -C "$UNDO_TEST_OTHER" switch -q review/feature/comments
fi
exec "$UNDO_TEST_GIT" "$@"
EOF
	chmod +x "$COMMENTS_TMP/wrapper/git"
	run --separate-stderr env PATH="$COMMENTS_TMP/wrapper:$PATH" sh "$BATS_TEST_DIRNAME/../bin/git-review" finish --abort
	[ "$status" -eq 1 ]
	[[ "$stderr" == *"'review/feature/comments' is already used by worktree"* ||
		"$stderr" == *"'review/feature/comments' is already checked out"* ]]
	[ "$(git symbolic-ref --short HEAD)" = "$source" ]
	[ "$(git rev-parse HEAD)" = "$COMMENTS_TIP" ]
	[ "$(git write-tree)" = "$index_before" ]
	[ "$(git status --porcelain)" = "$status_before" ]
	cmp "$COMMENTS_TMP/delivered" .review/comments.md
	[ "$(cat "$pointer")" = "$published" ]
	[ ! -e "$shared_path" ]

	run --separate-stderr git review finish --abort
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'review/feature/comments is checked out in another worktree'* ]]
	[ "$(git write-tree)" = "$index_before" ]
	cmp "$COMMENTS_TMP/delivered" .review/comments.md
	[ "$(cat "$pointer")" = "$published" ]

	git -C "$COMMENTS_TMP/other" switch -q --detach
	cat >.git/hooks/post-checkout <<'EOF'
#!/bin/sh
printf 'checkout hook refused\n' >&2
exit 1
EOF
	chmod +x .git/hooks/post-checkout
	run --separate-stderr git review finish --abort
	[ "$status" -eq 1 ]
	[ "$stderr" = 'checkout hook refused' ]
	[ "$(git symbolic-ref --short HEAD)" = "$review" ]
	[ "$(cat "$pointer")" = "$published" ]
	[ ! -e "$shared_path" ]
	git show-ref --verify --quiet refs/review-undo/feature/comments/worktree
	mv .git/hooks/post-checkout "$COMMENTS_TMP/rejected-hook"

	run --separate-stderr git review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = "$review" ]
	[ "$(git rev-parse "$source")" = "$source_before" ]
	[ "$(tail -n 1 sample.txt)" = correction ]
	[ ! -e .review/comments.md ]
	[ ! -e "$pointer" ]
	cmp "$COMMENTS_TMP/delivered" "$shared_path"
}

@test "isolated workspace stages Shared and code while Local stays with the active review" {
	comments_start whole
	git review comments add --document local --text 'Private observation.'
	git review comments add --document shared --text 'Shared observation.'
	comments_refresh_paths
	cp "$COMMENTS_SHARED" "$COMMENTS_TMP/expected-shared"
	cp "$COMMENTS_LOCAL" "$COMMENTS_TMP/expected-local"
	printf 'reviewer correction\n' >>sample.txt
	before=$(git write-tree)
	output_dir="$COMMENTS_TMP/output"

	run --separate-stderr git review workspace finish --with-shared "$output_dir"
	[ "$status" -eq 0 ]
	[ "$(git -C "$output_dir" diff --cached --name-only)" = $'.review/comments.md\nsample.txt' ]
	git -C "$output_dir" show :.review/comments.md >"$COMMENTS_TMP/staged-shared"
	cmp "$COMMENTS_TMP/expected-shared" "$COMMENTS_TMP/staged-shared"
	cmp "$COMMENTS_TMP/expected-shared" "$output_dir/.review/comments.md"
	grep -Fx 'reviewer correction' "$output_dir/sample.txt"
	[ ! -e "$output_dir/.git/review-comments" ]
	[ ! -e .review/comments.md ]
	[ "$(git symbolic-ref --short HEAD)" = review/feature/comments ]
	[ "$(git write-tree)" = "$before" ]
	cmp "$COMMENTS_TMP/expected-local" "$COMMENTS_LOCAL"
	cmp "$COMMENTS_TMP/expected-shared" "$COMMENTS_SHARED"
}

@test "isolated workspace preserves the frozen Shared patch after a code conflict" {
	git switch -q feature/comments
	printf 'first\nauthor final\nthird\n' >sample.txt
	git commit -qam 'change the same line again'
	tip=$(git rev-parse HEAD)
	git switch -q main
	comments_start step
	legacy_step_checkout
	printf 'first\nreviewer correction\nthird\n' >sample.txt
	git review comments add --document shared --text 'Shared at export time.'
	comments_refresh_paths
	cp "$COMMENTS_SHARED" "$COMMENTS_TMP/expected-shared"
	legacy_read_step 2
	checkout="$COMMENTS_TMP/second"
	git review workspace checkout "$checkout"
	printf 'independent correction\n' >>"$checkout/other file.txt"
	conflicted="$COMMENTS_TMP/conflicted"

	run --separate-stderr git review workspace finish --with-shared "$conflicted"
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'resolve and stage the conflict'* ]]
	[ -n "$(git -C "$conflicted" ls-files --unmerged -- sample.txt)" ]
	[ ! -e "$conflicted/.review/comments.md" ]
	printf 'first\nresolved correction\nthird\n' >"$conflicted/sample.txt"
	git -C "$conflicted" add sample.txt
	git review comments add --document shared --text 'Added after export.'

	output_dir="$COMMENTS_TMP/output"
	run --separate-stderr git -C "$conflicted" review workspace resume "$output_dir"
	[ "$status" -eq 0 ]
	[ "$(git -C "$output_dir" rev-parse HEAD)" = "$tip" ]
	git -C "$output_dir" show :.review/comments.md >"$COMMENTS_TMP/staged-shared"
	cmp "$COMMENTS_TMP/expected-shared" "$COMMENTS_TMP/staged-shared"
	grep -Fx 'independent correction' "$output_dir/other file.txt"
	grep -Fx 'resolved correction' "$output_dir/sample.txt"
	grep -Fx 'reviewer correction' sample.txt
	grep -Fx 'Added after export.' "$COMMENTS_SHARED"
}

# bats test_tags=legacy-git
@test "isolated finish from a subdirectory delivers changes to existing Shared" {
	git switch -q feature/comments
	mkdir -p .review nested
	printf '# Review comments\n\nExisting author notes.\n' >.review/comments.md
	printf 'nested file\n' >nested/file.txt
	git add .review/comments.md nested/file.txt
	git commit -qm 'add existing Shared and a nested file'
	git switch -q main
	comments_start whole
	git review comments add --document shared --text 'New shared observation.'
	comments_refresh_paths
	prepared=$COMMENTS_SHARED
	expected=$(git hash-object --no-filters "$prepared")
	printf 'code correction\n' >>sample.txt
	index=$(git write-tree)
	finished="$COMMENTS_TMP/finished"

	run --separate-stderr git -C nested review finish --workspace '../../finished'
	[ "$status" -eq 0 ]
	[ "$output" = "$(git -C "$finished" rev-parse --show-toplevel)" ]
	[ "$(git -C "$finished" rev-parse :.review/comments.md)" = "$expected" ]
	[ "$(git -C "$finished" show :sample.txt | tail -n 1)" = 'code correction' ]
	[ "$(git -C "$finished" diff --cached --name-only)" = $'.review/comments.md\nsample.txt' ]
	[ "$(git write-tree)" = "$index" ]
	[ ! -e "$prepared" ]

	run --separate-stderr git -C nested review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git hash-object --no-filters "$prepared")" = "$expected" ]
	[ "$(git -C "$finished" rev-parse :.review/comments.md)" = "$expected" ]
}

@test "managed isolated finish closes and undo reopens without touching either checkout" {
	comments_start whole
	git review comments add --document local --text 'Keep this private.'
	git review comments add --document shared --text 'Include in the output.'
	comments_refresh_paths
	prepared=$COMMENTS_SHARED
	cp "$prepared" "$COMMENTS_TMP/expected-shared"
	cp "$COMMENTS_LOCAL" "$COMMENTS_TMP/expected-local"
	result_pointer="$(git rev-parse --absolute-git-dir)/review-comments/results/$COMMENTS_CONTEXT/current"
	printf 'reviewer correction\n' >>sample.txt
	index=$(git write-tree)
	head=$(git rev-parse HEAD)
	output_dir="$COMMENTS_TMP/output"

	run --separate-stderr git review finish --workspace "$output_dir"
	[ "$status" -eq 0 ]
	output_path=$(git -C "$output_dir" rev-parse --show-toplevel)
	[ "$output" = "$output_path" ]
	[ "$(git config branch.review/feature/comments.reviewworkspacefinish)" = "$output_path" ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(git rev-parse HEAD)" = "$head" ]
	[ "$(git symbolic-ref --short HEAD)" = review/feature/comments ]
	git -C "$output_dir" show :.review/comments.md >"$COMMENTS_TMP/staged-shared"
	cmp "$COMMENTS_TMP/expected-shared" "$COMMENTS_TMP/staged-shared"
	result=$(cat "$result_pointer")
	cmp "$COMMENTS_TMP/expected-local" "${result_pointer%/*}/$result/local.md"
	[ ! -e "${result_pointer%/*}/$result/shared.md" ]
	[ ! -e "$prepared" ]
	[ "$(git rev-parse refs/review-undo/feature/comments/shared)" = "$(git -C "$output_dir" rev-parse :.review/comments.md)" ]
	run --separate-stderr git review clean feature/comments
	[ "$status" -eq 0 ]
	git show-ref --verify --quiet refs/review-undo/feature/comments/shared
	[ ! -e "$output_dir/.git/review-comments" ]
	[ ! -e .review/comments.md ]
	run git review status --porcelain
	[ "$status" -eq 0 ]
	[[ "$output" == *$'finish-workspace\t'"$output_path"* ]]
	run --separate-stderr git review save
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: the review is closed; run git review finish --abort to reopen it' ]
	run --separate-stderr git review comments add --document shared --text 'Cannot add to a closed review.'
	[ "$status" -ne 0 ]
	[ ! -e "$prepared" ]
	printf 'outstanding output edit\n' >>"$output_dir/sample.txt"
	printf 'independent origin edit\n' >>sample.txt

	run git review finish --abort
	[ "$status" -eq 0 ]
	[ -z "$(git config branch.review/feature/comments.reviewworkspacefinish || true)" ]
	! git show-ref --verify --quiet refs/review-undo/feature/comments/shared
	[ ! -e "$result_pointer" ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(git rev-parse HEAD)" = "$head" ]
	grep -Fx 'outstanding output edit' "$output_dir/sample.txt"
	grep -Fx 'independent origin edit' sample.txt
	cmp "$COMMENTS_TMP/expected-shared" "$prepared"
	git review comments add --document shared --text 'Review reopened.'
	grep -Fx 'Review reopened.' "$prepared"
}

@test "managed isolated finish closes only after its conflict output was resumed" {
	git switch -q feature/comments
	printf 'first\nauthor final\nthird\n' >sample.txt
	git commit -qam 'change the same line again'
	git switch -q main
	comments_start step
	legacy_step_checkout
	printf 'first\nreviewer correction\nthird\n' >sample.txt
	git review comments add --document shared --text 'Shared after conflict.'
	comments_refresh_paths
	cp "$COMMENTS_SHARED" "$COMMENTS_TMP/expected-shared"
	conflicted="$COMMENTS_TMP/conflicted"
	run --separate-stderr git review finish --workspace "$conflicted"
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'resolve and stage the conflict'* ]]
	[ -z "$(git config branch.review/feature/comments.reviewworkspacefinish || true)" ]
	run --separate-stderr git review finish --workspace "$conflicted" --resume
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: resume the finish workspace before closing the review' ]
	printf 'first\nresolved correction\nthird\n' >"$conflicted/sample.txt"
	git -C "$conflicted" add sample.txt
	output_dir="$COMMENTS_TMP/output"
	git -C "$conflicted" review workspace resume "$output_dir"
	printf '\nAn edit after staging.\n' >>"$output_dir/.review/comments.md"
	run --separate-stderr git review finish --workspace "$output_dir" --resume
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: Shared changed after staging; the preparation was preserved' ]
	cmp "$COMMENTS_TMP/expected-shared" "$COMMENTS_SHARED"
	grep -Fx 'An edit after staging.' "$output_dir/.review/comments.md"
	[ -z "$(git config branch.review/feature/comments.reviewworkspacefinish || true)" ]
	git -C "$output_dir" checkout -- .review/comments.md
	run --separate-stderr git review finish --workspace "$output_dir" --resume
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/feature/comments.reviewworkspacefinish)" = "$(git -C "$output_dir" rev-parse --show-toplevel)" ]
	git -C "$output_dir" show :.review/comments.md >"$COMMENTS_TMP/staged-shared"
	cmp "$COMMENTS_TMP/expected-shared" "$COMMENTS_TMP/staged-shared"
	grep -Fx 'resolved correction' "$output_dir/sample.txt"
	grep -Fx 'reviewer correction' sample.txt
}

check_managed_undo_source_comments() {
	export XDG_STATE_HOME="$COMMENTS_TMP/state"
	opened=$(git review start --isolated --offline --no-walk feature/comments)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	old_tip=$(git rev-parse "$COMMENTS_TIP^")
	git update-ref refs/heads/feature/comments "$old_tip" "$COMMENTS_TIP"
	prepared=$(git -C "$review" review comments add --document shared --text 'Original delivery.')
	cp "$prepared" "$COMMENTS_TMP/expected"
	finished=$(git -C "$review" review finish --update-source)
	[ ! -e "$prepared" ]
	index=$(git -C "$finished" write-tree)
	pointer=$(find "${prepared%/sessions/*}/results" -name current -type f)
	result=$(cat "$pointer")
	printf 'Changes from an old editor.\n' >"$prepared"

	run --separate-stderr git -C "$review" review finish --abort
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: comments preparation changed after finish; preserve both versions before undoing it' ]
	[ "$(git rev-parse feature/comments)" = "$COMMENTS_TIP" ]
	[ "$(git -C "$finished" symbolic-ref --short HEAD)" = feature/comments ]
	[ "$(git -C "$finished" write-tree)" = "$index" ]
	[ "$(git config branch.review/feature/comments.reviewworkspacefinish)" = "$finished" ]
	[ "$(cat "$pointer")" = "$result" ]
	[ "$(cat "$prepared")" = 'Changes from an old editor.' ]
	mv "$prepared" "$COMMENTS_TMP/editor-version"

	if [ "$1" = files ]; then
		# A competing HEAD lock must leave both refs at the finished state,
		# along with the retained result. Removing it allows a safe retry.
		finished_gitdir=$(git -C "$finished" rev-parse --absolute-git-dir)
		: >"$finished_gitdir/HEAD.lock"
		run --separate-stderr git -C "$review" review finish --abort
		[ "$status" -eq 1 ]
		[[ "$stderr" == *"Unable to create"*'/HEAD.lock'* ]]
		[ "$(git rev-parse feature/comments)" = "$COMMENTS_TIP" ]
		[ "$(git -C "$finished" symbolic-ref --short HEAD)" = feature/comments ]
		[ "$(cat "$pointer")" = "$result" ]
		cmp "$COMMENTS_TMP/expected" "$prepared"
		rm "$finished_gitdir/HEAD.lock"
	fi

	run --separate-stderr git -C "$review" review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git rev-parse feature/comments)" = "$old_tip" ]
	! git -C "$finished" symbolic-ref --quiet HEAD
	[ "$(git -C "$finished" rev-parse HEAD)" = "$COMMENTS_TIP" ]
	[ "$(git -C "$finished" write-tree)" = "$index" ]
	[ -z "$(git config branch.review/feature/comments.reviewworkspacefinish || true)" ]
	[ ! -e "$pointer" ]
	cmp "$COMMENTS_TMP/expected" "$prepared"
}

@test "managed Undo validates Shared before changing the source checkout and can retry" {
	check_managed_undo_source_comments files
}

@test "managed Undo preserves the source checkout on conflicting Shared with reftable" {
	if ! git refs migrate -h 2>&1 | grep -q -- '--ref-format'; then skip 'Git cannot migrate to reftable'; fi
	git refs migrate --ref-format=reftable
	check_managed_undo_source_comments reftable
}

@test "managed Finish delivers Shared outside the source sparse cone" {
	case "$(git sparse-checkout set -h 2>&1 || true)" in
	*sparse-index*) ;;
	*) skip 'requires git sparse-checkout with a sparse index' ;;
	esac
	export XDG_STATE_HOME="$COMMENTS_TMP/state"
	git switch -q feature/comments
	mkdir -p src outside
	printf 'selected\n' >src/selected.txt
	printf 'omitted\n' >outside/omitted.txt
	git add src outside
	git commit -qm 'add sparse paths'
	tip=$(git rev-parse HEAD)
	git switch -q main
	git sparse-checkout set --cone --sparse-index src
	before=$(git write-tree)

	opened=$(git review start --isolated --offline --no-walk feature/comments)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	printf 'correction\n' >"$review/src/selected.txt"
	prepared=$(git -C "$review" review comments add --document shared --text 'Deliver outside the sparse cone.')
	cp "$prepared" "$COMMENTS_TMP/expected-shared"
	cat >.git/hooks/post-index-change <<'EOF'
#!/bin/sh
case "$PWD" in
	*/finishes/finish.*/source.*/checkout) printf 'ran during materialization\n' >post-index-hook.tmp ;;
esac
EOF
	chmod +x .git/hooks/post-index-change
	for source in existing missing; do
		if [ "$source" = missing ]; then git branch -D feature/comments; fi
		run --separate-stderr git -C "$review" review finish --onto-source
		[ "$status" -eq 0 ]
		finished=$output
		[ "$(git -C "$finished" symbolic-ref --short HEAD)" = feature/comments ]
		[ "$(git -C "$finished" rev-parse HEAD)" = "$tip" ]
		[ "$(git -C "$finished" show :src/selected.txt)" = correction ]
		git -C "$finished" show :.review/comments.md >"$COMMENTS_TMP/staged-shared"
		cmp "$COMMENTS_TMP/expected-shared" "$COMMENTS_TMP/staged-shared"
		cmp "$COMMENTS_TMP/expected-shared" "$finished/.review/comments.md"
		[ "$(git -C "$finished" ls-files -t -- outside/omitted.txt)" = 'S outside/omitted.txt' ]
		[ ! -e "$finished/outside/omitted.txt" ]
		[ ! -e "$finished/post-index-hook.tmp" ]
		[ ! -e "$prepared" ]
		run --separate-stderr git -C "$review" review finish --abort
		[ "$status" -eq 0 ]
		! git -C "$finished" symbolic-ref --quiet HEAD
		cmp "$COMMENTS_TMP/expected-shared" "$prepared"
	done
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ "$(git write-tree)" = "$before" ]
}

@test "managed isolated finish refuses to adopt a code export from another operation" {
	comments_start whole
	git review comments add --document shared --text 'Stay in the review.'
	output_dir="$COMMENTS_TMP/export"
	git review workspace finish --with-shared "$output_dir"
	index=$(git -C "$output_dir" write-tree)

	run --separate-stderr git review finish --workspace "$output_dir" --resume
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: finish workspace belongs to another review' ]
	[ -z "$(git config branch.review/feature/comments.reviewworkspacefinish || true)" ]
	[ "$(git -C "$output_dir" write-tree)" = "$index" ]
}

@test "isolated Finish can resume after publishing and releasing Shared" {
	comments_start whole
	git review comments add --document shared --text 'Keep the verified delivery.'
	comments_refresh_paths
	prepared=$COMMENTS_SHARED
	output_dir="$COMMENTS_TMP/output"
	pointer="$(git rev-parse --absolute-git-dir)/review-comments/results/$COMMENTS_CONTEXT/current"
	export WORKSPACE_REAL_GIT="$(command -v git)"
	mkdir "$COMMENTS_TMP/shim"
	cat >"$COMMENTS_TMP/shim/git" <<'EOF'
#!/bin/sh
if [ "${1:-}" = config ] && [ "${2:-}" = branch.review/feature/comments.reviewworkspacefinish ]; then
	echo 'test: failed to mark the review closed' >&2
	exit 1
fi
exec "$WORKSPACE_REAL_GIT" "$@"
EOF
	chmod +x "$COMMENTS_TMP/shim/git"
	run --separate-stderr env PATH="$COMMENTS_TMP/shim:$PATH" sh "$BATS_TEST_DIRNAME/../bin/git-review" finish --workspace "$output_dir"
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'test: failed to mark the review closed'* ]]
	[ ! -e "$prepared" ]
	[ -n "$(git config branch.review/feature/comments.reviewworkspacepending)" ]
	result=$(cat "$pointer")

	run --separate-stderr git review finish --resume
	[ "$status" -eq 0 ]
	[ "$output" = "$(git -C "$output_dir" rev-parse --show-toplevel)" ]
	[ "$(cat "$pointer")" = "$result" ]
	[ ! -e "$prepared" ]
	git -C "$output_dir" show :.review/comments.md | grep -Fx 'Keep the verified delivery.'
}

@test "automatic isolated finish resumes from the review and accepts back on the starting branch" {
	export XDG_STATE_HOME="$COMMENTS_TMP/state"
	git switch -q feature/comments
	printf 'first\nauthor final\nthird\n' >sample.txt
	git commit -qam 'change the same line again'
	git switch -q main
	comments_start step
	legacy_step_checkout
	printf 'first\nreviewer correction\nthird\n' >sample.txt
	git review comments add --document shared --text 'Share after resolving.'
	before_index=$(git write-tree)

	run --separate-stderr git review finish --workspace
	[ "$status" -eq 1 ]
	conflicted=$(git config branch.review/feature/comments.reviewworkspacepending)
	[ -n "$(git -C "$conflicted" ls-files --unmerged -- sample.txt)" ]
	run git review status --porcelain
	[ "$status" -eq 0 ]
	[[ "$output" == *$'finish-workspace-conflict\t'"$conflicted"*$'finish\tconflict\t0'* ]]
	git -C "$conflicted" add sample.txt
	conflict_index=$(git -C "$conflicted" write-tree)
	run --separate-stderr git review finish --resume
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'sample.txt:'*'leftover conflict marker'* ]]
	[ "$(git -C "$conflicted" write-tree)" = "$conflict_index" ]
	[ "$(git config branch.review/feature/comments.reviewworkspacepending)" = "$conflicted" ]
	[ -z "$(git config branch.review/feature/comments.reviewworkspacefinish || true)" ]

	printf 'first\nresolved correction\nthird\n' >"$conflicted/sample.txt"
	git -C "$conflicted" add sample.txt
	run git review finish --resume
	[ "$status" -eq 0 ]
	finished=$(git config branch.review/feature/comments.reviewworkspacefinish)
	[ "$finished" != "$conflicted" ]
	[ -z "$(git config branch.review/feature/comments.reviewworkspacepending || true)" ]
	grep -Fx 'resolved correction' "$finished/sample.txt"
	grep -Fx 'Share after resolving.' "$finished/.review/comments.md"
	[ "$(git write-tree)" = "$before_index" ]
	grep -Fx 'reviewer correction' sample.txt
	run git review clean --keep-fixes feature/comments
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ -z "$(git status --porcelain)" ]
	! git show-ref --verify --quiet refs/heads/review/feature/comments
	! git show-ref --verify --quiet refs/review-undo/feature/comments/shared
	grep -Fx 'second' sample.txt
	grep -Fx 'resolved correction' "$finished/sample.txt"
}

@test "managed isolated finish preserves an empty Shared document" {
	comments_start whole
	git review comments init --document shared
	comments_refresh_paths
	: >"$COMMENTS_SHARED"
	output_dir="$COMMENTS_TMP/output"

	run --separate-stderr git review finish --workspace "$output_dir"
	[ "$status" -eq 0 ]
	[ -f "$output_dir/.review/comments.md" ]
	[ ! -s "$output_dir/.review/comments.md" ]
	[ "$(git -C "$output_dir" diff --cached --name-only)" = .review/comments.md ]
	[ ! -e "$COMMENTS_SHARED" ]
	run --separate-stderr git review finish --abort
	[ "$status" -eq 0 ]
	[ -f "$COMMENTS_SHARED" ]
	[ ! -s "$COMMENTS_SHARED" ]
}

@test "comments newly chosen empty Shared is delivered as an existing zero byte file" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments init --document shared
	[ "$status" -eq 0 ]
	comments_refresh_paths
	: >"$COMMENTS_SHARED"
	run --separate-stderr git review finish
	[ "$status" -eq 0 ]
	[ -f .review/comments.md ]
	[ ! -s .review/comments.md ]
	[ "$(git diff --cached --name-only)" = .review/comments.md ]
	comments_refresh_paths
	[ -f "$COMMENTS_SHARED" ]
	[ ! -s "$COMMENTS_SHARED" ]
}

@test "comments successive passes continue the portable Shared while preserving old references and Local" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document local --text 'First private observation.'
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document shared --text 'First Shared observation.'
	[ "$status" -eq 0 ]
	comments_refresh_paths
	local context=$COMMENTS_CONTEXT
	cp "$COMMENTS_SHARED" "$COMMENTS_TMP/first-shared"
	cp "$COMMENTS_LOCAL" "$COMMENTS_TMP/first-local"
	run --separate-stderr git review finish
	[ "$status" -eq 0 ]
	git switch --quiet feature/comments
	git add .review/comments.md
	git commit --quiet -m 'author includes portable Shared'
	local next_tip
	next_tip=$(git rev-parse HEAD)
	run --separate-stderr git review clean feature/comments
	[ "$status" -eq 0 ]
	git switch --quiet main
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	comments_refresh_paths
	[ "$COMMENTS_CONTEXT" = "$context" ]
	cmp "$COMMENTS_TMP/first-shared" "$COMMENTS_SHARED"
	cmp "$COMMENTS_TMP/first-local" "$COMMENTS_LOCAL"
	run --separate-stderr git review comments add --document shared --text 'Second Shared observation.'
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	local size
	size=$(wc -c <"$COMMENTS_TMP/first-shared")
	dd if="$COMMENTS_SHARED" of="$COMMENTS_TMP/preserved-prefix" bs=1 count="$size" 2>/dev/null
	cmp "$COMMENTS_TMP/first-shared" "$COMMENTS_TMP/preserved-prefix"
	cp "$COMMENTS_SHARED" "$COMMENTS_TMP/second-shared"
	run --separate-stderr git review finish
	[ "$status" -eq 0 ]
	[ "$(git rev-parse HEAD)" = "$next_tip" ]
	[ "$(git diff --cached --name-only)" = .review/comments.md ]
	cmp "$COMMENTS_TMP/second-shared" .review/comments.md
	comments_refresh_paths
	cmp "$COMMENTS_TMP/first-local" "$COMMENTS_LOCAL"
}
