#!/usr/bin/env bats
load helpers/legacy-step

setup() {
	bats_require_minimum_version 1.5.0
	unset GIT_REVIEW_CHECKOUT
	ROOT="$BATS_TEST_TMPDIR"
	export HOME="$ROOT/home"
	export PATH="$BATS_TEST_DIRNAME/../bin:$PATH"
	mkdir "$HOME"
	git config --global user.email tester@example.com
	git config --global user.name tester
	git config --global core.autocrlf false
	git init -q "$ROOT/source"
	cd "$ROOT/source"
	printf '*.tmp\n' >.gitignore
	printf 'a base\n' >a.txt
	git add .
	git commit -qm base
	BASE=$(git rev-parse HEAD)
	git branch -M main
	git switch -qc topic
	printf 'a topic\n' >a.txt
	git commit -qam 'first step'
	FIRST=$(git rev-parse HEAD)
	printf 'tracked by the next step\n' >build.tmp
	git add -f build.tmp
	git commit -qm 'second step'
	TIP=$(git rev-parse HEAD)
	git switch -q main
	printf 'existing local edit\n' >a.txt
	printf 'existing ignored file\n' >build.tmp
}

@test "step start stages the full PR in the current checkout" {
	export XDG_STATE_HOME="$ROOT/state"
	git checkout -- a.txt
	run --separate-stderr git review start --offline --step topic main
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'build.tmp'* ]]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	rm build.tmp
	run git review start --offline --step topic main
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
	[ "$(cat build.tmp)" = 'tracked by the next step' ]
	[ ! -e "$XDG_STATE_HOME" ]
}

@test "compare defaults to staging the selection in the current checkout" {
	export XDG_STATE_HOME="$ROOT/state"
	git checkout -- a.txt
	git branch first "$FIRST"
	run git review compare --no-walk main first
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review/first ]
	[ "$(git write-tree)" = "$(git rev-parse "$FIRST^{tree}")" ]
	git review status --porcelain | grep -Fx readonly
	[ ! -e "$XDG_STATE_HOME" ]
}

@test "preview save and finish from a subdirectory capture edits across the checkout" {
	git checkout -- a.txt
	rm build.tmp
	git review start --offline --no-walk topic main
	mkdir 'review notes'
	printf 'inner correction\n' >'review notes/note'
	printf 'outer correction\n' >>a.txt
	index=$(git write-tree)

	run --separate-stderr git -C 'review notes' review preview
	[ "$status" -eq 0 ]
	[[ "$output" == *'+outer correction'*'+inner correction'* ]]
	[ "$(git write-tree)" = "$index" ]

	printf 'indexed ignored file\n' >cache.tmp
	cp .git/index .git/alternate-index
	GIT_INDEX_FILE="$PWD/.git/alternate-index" git add -f cache.tmp
	alternate_tree=$(GIT_INDEX_FILE="$PWD/.git/alternate-index" git write-tree)
	run --separate-stderr env GIT_INDEX_FILE=../.git/alternate-index git -C 'review notes' review preview
	[ "$status" -eq 0 ]
	[[ "$output" == *'+indexed ignored file'* ]]
	[ "$(GIT_INDEX_FILE="$PWD/.git/alternate-index" git write-tree)" = "$alternate_tree" ]
	[ "$(git write-tree)" = "$index" ]

	run --separate-stderr git -C 'review notes' review save
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	git review continue topic
	[ "$(tail -n 1 a.txt)" = 'outer correction' ]
	[ "$(cat 'review notes/note')" = 'inner correction' ]

	run --separate-stderr git -C 'review notes' review finish
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review-fixes/topic ]
	[ "$(git show :a.txt | tail -n 1)" = 'outer correction' ]
	[ "$(git show ':review notes/note')" = 'inner correction' ]
}

@test "finish workspace from a subdirectory resolves its destination there and captures all edits" {
	git checkout -- a.txt
	rm build.tmp
	git review start --offline --no-walk topic main
	mkdir 'review notes'
	printf 'inner correction\n' >'review notes/note'
	printf 'outer correction\n' >>a.txt
	index=$(git write-tree)

	run --separate-stderr git -C 'review notes' review finish --workspace '../../finished'
	[ "$status" -eq 0 ]
	[ "$output" = "$(git -C "$ROOT/finished" rev-parse --show-toplevel)" ]
	[ "$(git -C "$output" show :a.txt | tail -n 1)" = 'outer correction' ]
	[ "$(git -C "$output" show ':review notes/note')" = 'inner correction' ]
	[ "$(git write-tree)" = "$index" ]
}

@test "workspace opens a staged review outside the source checkout" {
	before=$(git write-tree)
	run git review workspace open "$ROOT/review folder" -- main topic
	[ "$status" -eq 0 ]
	[ "$(git -C "$ROOT/review folder" rev-parse HEAD)" = "$BASE" ]
	[ "$(git -C "$ROOT/review folder" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
	git -C "$ROOT/review folder" diff --quiet
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ "$(git write-tree)" = "$before" ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
	[ "$(cat a.txt)" = 'existing local edit' ]
	[ ! -e "$ROOT/review folder/.git/objects/info/alternates" ]
}

@test "managed start keeps the base configured on the initiating branch" {
	export XDG_STATE_HOME="$ROOT/state"
	printf '[reviewworkflow]\n\tbase = main\n' >.git/review-main.config
	git config includeIf.onbranch:main.path review-main.config
	[ "$(git config reviewworkflow.base)" = main ]

	run --separate-stderr git review start --isolated --offline --no-walk -- topic
	[ "$status" -eq 0 ]
	review=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ "$(git -C "$review" symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git -C "$review" rev-parse HEAD)" = "$BASE" ]
	[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
	[ "$(git config branch.review/topic.reviewbasecommit)" = "$BASE" ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ "$(cat a.txt)" = 'existing local edit' ]
}

@test "managed prepared start keeps the initiating base and remote even when checkout config differs" {
	export XDG_STATE_HOME="$ROOT/state"
	git clone -q --bare . "$ROOT/upstream.git"
	git remote add upstream "$ROOT/upstream.git"
	git remote add origin "$ROOT/unavailable.git"
	git config reviewworkflow.base topic
	printf '[reviewworkflow]\n\tbase = main\n\tremote = upstream\n' >.git/review-main.config
	git config includeIf.onbranch:main.path review-main.config
	prepared=$(git review start --prepare -- topic)
	token=$(printf '%s\n' "$prepared" | awk -F '\t' '$1 == "start-prepared" {print $2}')
	[ -n "$token" ]

	run --separate-stderr git review start --isolated --no-walk --prepared="$token" -- topic
	[ "$status" -eq 0 ]
	[[ "$output" == *'ready (vs upstream/main)'* ]]
	review=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ "$(git -C "$review" config reviewworkflow.base)" = topic ]
	[ "$(git -C "$review" rev-parse HEAD)" = "$BASE" ]
	[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
	[ "$(git config branch.review/topic.reviewbasecommit)" = "$BASE" ]
	! git show-ref --verify --quiet refs/remotes/upstream/main
	[ "$(git symbolic-ref --short HEAD)" = main ]
}

@test "managed start save continue and abort preserve all previous checkouts" {
	git config reviewworkflow.checkout current
	export XDG_STATE_HOME="$ROOT/state with spaces"
	before=$(git write-tree)
	prepared=$(git review start --prepare --offline --base main -- topic)
	token=$(printf '%s\n' "$prepared" | awk -F '\t' '$1 == "start-prepared" {print $2}')
	[ -n "$token" ]
	run git review start --isolated --no-walk --offline --base main --prepared="$token" -- topic
	[ "$status" -eq 0 ]
	review=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ -d "$review" ]
	[ "$(git -C "$review" symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
	git -C "$review" review comments add --document local --text 'Notes to retain.'
	run --separate-stderr git review clean topic
	[ "$status" -eq 0 ]
	[[ "$stderr" == *'skipping review/topic (checked out at '* ]]
	git show-ref --verify --quiet refs/heads/review/topic
	grep -RFq 'Notes to retain.' .git/review-comments/sessions
	printf 'correction\n' >>"$review/a.txt"
	printf 'generated privately\n' >"$review/generated.tmp"
	printf 'new correction\n' >"$review/new-file"

	run git -C "$review" review save --porcelain
	[ "$status" -eq 0 ]
	git show-ref --verify --quiet refs/heads/review-saved/topic
	! git -C "$review" symbolic-ref --quiet HEAD
	[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
	[ "$(tail -n 1 "$review/a.txt")" = correction ]

	run git review continue --porcelain topic
	[ "$status" -eq 0 ]
	reply=$output
	resumed=$(printf '%s\n' "$reply" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ -d "$resumed" ]
	[ "$resumed" != "$review" ]
	resumed_status=$(git -C "$resumed" review status --porcelain)
	[ "$reply" = "$(printf 'continue-state\t1\nreview-checkout\t%s\n%s\ncontinue-state\tcomplete' "$resumed" "$resumed_status")" ]
	[ "$(git -C "$resumed" symbolic-ref --short HEAD)" = review/topic ]
	[ "$(tail -n 1 "$resumed/a.txt")" = correction ]
	[ "$(cat "$resumed/new-file")" = 'new correction' ]
	[ "$(cat "$review/generated.tmp")" = 'generated privately' ]
	! git show-ref --verify --quiet refs/heads/review-saved/topic

	run git -C "$resumed" review abort
	[ "$status" -eq 0 ]
	! git -C "$resumed" symbolic-ref --quiet HEAD
	! git show-ref --verify --quiet refs/heads/review/topic
	[ "$(tail -n 1 "$resumed/a.txt")" = correction ]
	[ "$(cat "$resumed/new-file")" = 'new correction' ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ "$(git write-tree)" = "$before" ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
	[ "$(cat a.txt)" = 'existing local edit' ]
}

@test "managed comparison preserves a dirty checkout and keeps Local when closed" {
	git config reviewworkflow.checkout isolated
	export XDG_STATE_HOME="$ROOT/state"
	before=$(git write-tree)
	run git review compare --no-walk main topic
	[ "$status" -eq 0 ]
	review=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ -d "$review" ]
	git -C "$review" review status --porcelain | grep -Fx readonly
	git -C "$review" review comments add --document local --text 'private comparison notes'
	printf 'generated privately\n' >"$review/generated.tmp"
	run git -C "$review" review abort
	[ "$status" -eq 0 ]
	! git -C "$review" symbolic-ref --quiet HEAD
	grep -RFq 'private comparison notes' .git/review-comments/results
	[ "$(cat "$review/generated.tmp")" = 'generated privately' ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
	[ "$(cat a.txt)" = 'existing local edit' ]
	[ "$(git write-tree)" = "$before" ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
}

@test "managed start retains work from a failing post checkout hook" {
	export XDG_STATE_HOME="$ROOT/state"
	cat >.git/hooks/post-checkout <<'EOF'
#!/bin/sh
printf 'hook edit\n' >>a.txt
printf 'checkout hook refused\n' >&2
exit 1
EOF
	chmod +x .git/hooks/post-checkout
	before=$(git write-tree)
	run --separate-stderr git review start --isolated --offline --step --base main -- topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'checkout hook refused'*'review/topic was kept'*'workspace files retained at '* ]]
	[[ "$output" != *'review-checkout'* ]]
	retained=$(printf '%s\n' "$stderr" | sed -n 's/^note: workspace files retained at //p')
	[ -d "$retained" ]
	[ "$(git -C "$retained" symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git -C "$retained" rev-parse HEAD)" = "$TIP" ]
	[ "$(tail -n 1 "$retained/a.txt")" = 'hook edit' ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ "$(git write-tree)" = "$before" ]
	[ "$(cat a.txt)" = 'existing local edit' ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
}

# bats test_tags=legacy-git
@test "workspace rejects a checkout whose index matches the disk but differs from the selected tree" {
	export WORKSPACE_REAL_GIT="$(command -v git)" WORKSPACE_WRONG_TREE="$BASE"
	mkdir "$ROOT/shim"
	cat >"$ROOT/shim/git" <<'EOF'
#!/bin/sh
if [ "${5:-}" = read-tree ] && [ -n "${GIT_WORK_TREE:-}" ]; then
	exec "$WORKSPACE_REAL_GIT" "$1" "$2" "$3" "$4" read-tree -m -u "$WORKSPACE_WRONG_TREE"
fi
exec "$WORKSPACE_REAL_GIT" "$@"
EOF
	chmod +x "$ROOT/shim/git"
	before=$(git write-tree)
	destination="$ROOT/wrong checkout"

	run --separate-stderr env PATH="$ROOT/shim:$PATH" sh "$BATS_TEST_DIRNAME/../bin/git-review" workspace open "$destination" -- main topic
	[ "$status" -eq 1 ]
	[ -z "$output" ]
	[[ "$stderr" == 'error: the workspace index differs from the selected tree'*'note: workspace files retained at '* ]]
	[ "$(git -C "$destination" write-tree)" = "$(git rev-parse "$BASE^{tree}")" ]
	! git -C "$destination" show-ref --verify --quiet refs/review-workspace/tip
	[ "$(git write-tree)" = "$before" ]
	[ "$(cat a.txt)" = 'existing local edit' ]
}

# bats test_tags=legacy-git
@test "managed Start and Compare keep successful checkout hook edits and report the checkout" {
	export XDG_STATE_HOME="$ROOT/state"
	cat >.git/hooks/post-checkout <<'EOF'
#!/bin/sh
set -eu
printf 'generated\n' >hook.tmp
printf 'hook edit\n' >>a.txt
rm build.tmp
EOF
	chmod +x .git/hooks/post-checkout
	before=$(git write-tree)
	for verb in start compare; do
		if [ "$verb" = start ]; then
			set -- start --offline --no-walk topic main
		else
			set -- compare --no-walk main topic
		fi
		run --separate-stderr git review "$@" --isolated
		[ "$status" -eq 0 ]
		review=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
		[ "$(git -C "$review" symbolic-ref --short HEAD)" = review/topic ]
		[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
		[ "$(cat "$review/hook.tmp")" = generated ]
		[ "$(cat "$review/a.txt")" = "$(printf 'a topic\nhook edit')" ]
		[ ! -e "$review/build.tmp" ]
		[ "$(git -C "$review" diff --name-status)" = "$(printf 'M\ta.txt\nD\tbuild.tmp')" ]
		[ ! -e hook.tmp ]
		[ "$(git write-tree)" = "$before" ]
		[ "$(git symbolic-ref --short HEAD)" = main ]
		[ "$(cat build.tmp)" = 'existing ignored file' ]
		[ "$(cat a.txt)" = 'existing local edit' ]
		git -C "$review" review abort
	done
}

@test "managed Start Compare and Continue keep sparse paths in the index" {
	export XDG_STATE_HOME="$ROOT/state"
	case "$(git sparse-checkout set -h 2>&1 || true)" in
	*sparse-index*) ;;
	*) skip 'requires git sparse-checkout with a sparse index' ;;
	esac
	author="$ROOT/sparse topic"
	git worktree add -q "$author" topic
	mkdir "$author/src" "$author/outside"
	printf 'selected\n' >"$author/src/in-scope.txt"
	printf 'omitted\n' >"$author/outside/omitted.txt"
	printf 'original\n' >"$author/outside/edited.txt"
	git -C "$author" add src outside
	git -C "$author" commit -qm 'add paths on both sides of the sparse boundary'
	tip_tree=$(git rev-parse 'topic^{tree}')
	git sparse-checkout set --cone --sparse-index src
	before=$(git write-tree)

	run --separate-stderr git review compare --isolated --no-walk main topic
	[ "$status" -eq 0 ]
	review=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ "$(git -C "$review" write-tree)" = "$tip_tree" ]
	[ "$(git -C "$review" ls-files -t -- outside/omitted.txt)" = 'S outside/omitted.txt' ]
	[ ! -e "$review/outside/omitted.txt" ]
	[ "$(cat "$review/src/in-scope.txt")" = selected ]
	git -C "$review" review abort

	run --separate-stderr git review start --isolated --offline --no-walk topic main
	[ "$status" -eq 0 ]
	review=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ "$(git -C "$review" write-tree)" = "$tip_tree" ]
	[ "$(git -C "$review" ls-files -t -- outside/omitted.txt)" = 'S outside/omitted.txt' ]
	[ ! -e "$review/outside/omitted.txt" ]
	[ "$(cat "$review/src/in-scope.txt")" = selected ]
	printf 'corrected\n' >"$review/src/in-scope.txt"
	git -C "$review" sparse-checkout add outside
	printf 'saved outside the caller cone\n' >"$review/outside/edited.txt"
	git -C "$review" review save

	run --separate-stderr git review continue --porcelain topic
	[ "$status" -eq 0 ]
	resumed=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ "$resumed" != "$review" ]
	[ "$(git -C "$resumed" symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git -C "$resumed" write-tree)" = "$tip_tree" ]
	[ "$(git -C "$resumed" ls-files -t -- outside/omitted.txt)" = 'S outside/omitted.txt' ]
	[ ! -e "$resumed/outside/omitted.txt" ]
	[ "$(cat "$resumed/src/in-scope.txt")" = corrected ]
	[ "$(cat "$resumed/outside/edited.txt")" = 'saved outside the caller cone' ]
	! git show-ref --verify --quiet refs/heads/review-saved/topic
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ "$(git write-tree)" = "$before" ]
	[ "$(cat a.txt)" = 'existing local edit' ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
}

@test "managed comparison resolves previous checkout references before opening" {
	export XDG_STATE_HOME="$ROOT/state"
	run git review compare --isolated --no-walk HEAD '@{-1}'
	[ "$status" -eq 0 ]
	review=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
	[ "$(git -C "$review" rev-parse HEAD)" = "$BASE" ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
}

@test "isolated step reviews reject a merge-only range before opening a checkout" {
	export XDG_STATE_HOME="$ROOT/state"
	git checkout -- a.txt
	rm build.tmp
	git merge -q --no-ff -m 'merge topic' topic
	run --separate-stderr git review compare --isolated --step "$BASE" main
	[ "$status" -eq 1 ]
	[ "$stderr" = "error: no commits to compare in range $BASE..main" ]
	run --separate-stderr git review start --isolated --offline --step main "$BASE"
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: no commits to review in range' ]
	[ ! -e "$XDG_STATE_HOME" ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ -z "$(git for-each-ref refs/heads/review/)" ]
}

@test "managed start refuses a workspace state directory inside the development checkout" {
	export XDG_STATE_HOME="$ROOT/source/artifacts"
	before=$(git write-tree)
	run --separate-stderr git review start --isolated --offline topic main
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'workspace state directory must be outside existing Git repositories'* ]]
	[ ! -e artifacts ]
	! git show-ref --verify --quiet refs/heads/review/topic
	[ "$(git write-tree)" = "$before" ]
	[ "$(cat a.txt)" = 'existing local edit' ]
}

@test "managed step navigation preserves ignored case aliases in both existing checkouts" {
	export XDG_STATE_HOME="$ROOT/state"
	local_name=$(printf '\303\251.tmp')
	pr_name=$(printf '\303\211.tmp')
	git worktree add -q -b alias-topic "$ROOT/author" "$FIRST"
	printf 'PR content\n' >"$ROOT/author/$pr_name"
	git -C "$ROOT/author" add -f -- "$pr_name"
	git -C "$ROOT/author" commit -qm 'track uppercase name'
	printf 'developer private bytes\n' >"$local_name"
	opened=$(git review start --isolated --offline --step alias-topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	legacy_step_checkout "$review"
	printf 'reviewer private bytes\n' >"$review/$local_name"
	index=$(git -C "$review" write-tree)
	run --separate-stderr env LC_ALL=C git -C "$review" review next
	[ "$status" -eq 1 ]
	[[ "$stderr" == 'error: commit navigation is unavailable for this older review;'* ]]
	[ "$(git -C "$review" write-tree)" = "$index" ]
	[ "$(cat "$local_name")" = 'developer private bytes' ]
	[ "$(cat "$review/$local_name")" = 'reviewer private bytes' ]
	legacy_read_step 2 "$review"
	git -C "$review" review workspace checkout "$ROOT/selected"
	[ "$(cat "$ROOT/selected/$pr_name")" = 'PR content' ]
}

@test "managed default finish preserves both the review and development checkouts" {
	export XDG_STATE_HOME="$ROOT/state"
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	printf 'correction\n' >>"$review/a.txt"
	git -C "$review" review comments add --document shared --text 'Ready for the author.'
	index=$(git -C "$review" write-tree)
	run --separate-stderr git -C "$review" review finish
	[ "$status" -eq 0 ]
	[ -d "$output" ]
	[ "$(git -C "$output" rev-parse HEAD)" = "$TIP" ]
	[ "$(git -C "$output" show :a.txt | tail -n 1)" = correction ]
	git -C "$output" show :.review/comments.md | grep -Fq 'Ready for the author.'
	[ "$(git -C "$review" write-tree)" = "$index" ]
	[ "$(tail -n 1 "$review/a.txt")" = correction ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
	[ "$(cat a.txt)" = 'existing local edit' ]
	git -C "$review" review status --porcelain | grep -F "finish-workspace"
	delivery=$output
	run --separate-stderr git -C "$review" review clean --keep-fixes topic
	[ "$status" -eq 0 ]
	! git -C "$review" symbolic-ref --quiet HEAD
	[ "$(git -C "$review" write-tree)" = "$index" ]
	[ "$(tail -n 1 "$review/a.txt")" = correction ]
	[ "$(git -C "$delivery" show :a.txt | tail -n 1)" = correction ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ "$(cat a.txt)" = 'existing local edit' ]
}

@test "managed finish keeps the review and Shared undo when the output is missing" {
	export XDG_STATE_HOME="$ROOT/state"
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	prepared=$(git -C "$review" review comments add --document shared --text 'Keep this observation.')
	finished=$(git -C "$review" review finish)
	shared=$(git -C "$finished" rev-parse :.review/comments.md)
	index=$(git -C "$review" write-tree)
	mv "$finished" "$ROOT/moved-finish"

	run --separate-stderr git -C "$review" review clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'could not verify the finish checkout'* ]]
	[ "$(git -C "$review" symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git -C "$review" write-tree)" = "$index" ]
	[ "$(git config branch.review/topic.reviewworkspacefinish)" = "$finished" ]
	[ "$(git rev-parse refs/review-undo/topic/shared)" = "$shared" ]

	run git -C "$review" review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git hash-object --no-filters "$prepared")" = "$shared" ]
}

# bats test_tags=legacy-git
@test "managed Finish rejects locally replaced history also after Save and Continue" {
	export XDG_STATE_HOME="$ROOT/state"
	blob=$(printf 'replacement content\n' | git hash-object -w --stdin)
	tree=$(git ls-tree "$TIP" | awk -v blob="$blob" '
		$4 == "a.txt" { printf "100644 blob %s\ta.txt\n", blob; next }
		{ print }' | git mktree)
	replacement=$(git commit-tree "$tree" -p "$FIRST" -m replacement)
	git replace "$TIP" "$replacement"
	opened=$(git review start --isolated --offline --no-walk topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ "$(git -C "$review" show :a.txt)" = 'replacement content' ]
	index=$(git -C "$review" write-tree)
	worktrees=$(git worktree list --porcelain)

	run --separate-stderr git -C "$review" review finish --destinations --porcelain
	[ "$status" -eq 1 ]
	[ -z "$output" ]
	[ "$stderr" = 'error: workspaces require the original commit objects; effective replacement refs are active' ]

	run --separate-stderr git -C "$review" review finish --onto-source
	[ "$status" -eq 1 ]
	[ -z "$output" ]
	[ "$stderr" = 'error: workspaces require the original commit objects; effective replacement refs are active' ]
	[ "$(git -C "$review" write-tree)" = "$index" ]
	[ "$(git worktree list --porcelain)" = "$worktrees" ]
	[ "$(git rev-parse topic)" = "$TIP" ]
	[ ! -e "$XDG_STATE_HOME/git-review/finishes" ]

	printf 'preserved reviewer change\n' >>"$review/a.txt"
	git -C "$review" review comments add --document shared --text 'Keep this preparation.'
	git -C "$review" review save
	opened=$(git review continue topic)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	shared=$(git -C "$review" review comments status --porcelain | awk -F '\t' '$1 == "comments-document" && $4 == "shared" {print $2; exit}')
	[ "$(tail -n 1 "$review/a.txt")" = 'preserved reviewer change' ]
	grep -Fx 'Keep this preparation.' "$shared"
	git replace -d "$TIP"

	run --separate-stderr git -C "$review" review finish --workspace "$ROOT/unsafe output"
	[ "$status" -eq 1 ]
	[ -z "$output" ]
	[ "$stderr" = 'error: this review was opened with local history overrides; its edits cannot be transferred to a workspace' ]
	[ ! -e "$ROOT/unsafe output" ]
	[ "$(git -C "$review" symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git -C "$review" write-tree)" = "$index" ]
	[ "$(tail -n 1 "$review/a.txt")" = 'preserved reviewer change' ]
	grep -Fx 'Keep this preparation.' "$shared"
	[ -z "$(git config --get branch.review/topic.reviewworkspacepending || true)" ]
}

# bats test_tags=legacy-git
@test "independent Finish checks the effective history of additional checkouts" {
	git replace "$TIP" "$FIRST"
	run --separate-stderr env GIT_NO_REPLACE_OBJECTS=1 git review workspace open "$ROOT/first" -- main topic
	[ "$status" -eq 0 ]
	[ "$(git -C "$output" write-tree)" = "$(git --no-replace-objects rev-parse "$TIP^{tree}")" ]
	git -C "$ROOT/first" review workspace open "$ROOT/second" -- "$BASE" "$TIP"
	git -C "$ROOT/second" replace "$TIP" "$FIRST"
	printf 'keep this edit\n' >>"$ROOT/second/a.txt"
	index=$(git -C "$ROOT/second" write-tree)

	run --separate-stderr git -C "$ROOT/first" review workspace finish "$ROOT/invalid finish" "$ROOT/second"
	[ "$status" -eq 1 ]
	[ -z "$output" ]
	[ "$stderr" = 'error: workspaces require the original commit objects; effective replacement refs are active' ]
	[ ! -e "$ROOT/invalid finish" ]
	[ "$(git -C "$ROOT/second" write-tree)" = "$index" ]
	[ "$(tail -n 1 "$ROOT/second/a.txt")" = 'keep this edit' ]
}

# bats test_tags=legacy-git
@test "independent outputs resolve relative remotes in the initiating worktree" {
	export XDG_STATE_HOME="$ROOT/state"
	mkdir "$ROOT/development"
	dev="$ROOT/development/linked checkout"
	git worktree add -qb developer "$dev" main
	git clone -q --bare . "$ROOT/development/upstream repo.git"
	git remote add origin '../upstream repo.git'
	git remote add review-remote '../upstream repo.git'
	git config reviewworkflow.remote review-remote
	git remote set-url --push review-remote '../writable fork.git'
	git remote set-url --add --push review-remote '../backup fork.git'
	upstream=$(git -C "$dev" ls-remote origin refs/heads/topic)
	[ "$upstream" = "$(printf '%s\trefs/heads/topic' "$TIP")" ]

	opened=$(git -C "$dev" review start --isolated --offline --step topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	legacy_step_checkout "$review"
	legacy_read_step 2 "$review"

	run --separate-stderr git -C "$review" review workspace checkout "$ROOT/selected step"
	[ "$status" -eq 0 ]
	[ "$(git -C "$output" ls-remote origin refs/heads/topic)" = "$upstream" ]
	[ "$(git -C "$output" remote get-url origin)" = "$(git -C "$dev" rev-parse --show-toplevel)/../upstream repo.git" ]
	dev_root=$(git -C "$dev" rev-parse --show-toplevel)
	[ "$(git -C "$output" remote get-url --push --all origin)" = "$(printf '%s\n' "$dev_root/../writable fork.git" "$dev_root/../backup fork.git")" ]

	moved="$ROOT/development/moved checkout"
	git worktree move "$dev" "$moved"
	run --separate-stderr git -C "$review" review finish
	[ "$status" -eq 0 ]
	[ "$(git -C "$output" ls-remote origin refs/heads/topic)" = "$upstream" ]
	[ "$(git -C "$output" remote get-url origin)" = "$(git -C "$moved" rev-parse --show-toplevel)/../upstream repo.git" ]
	dev_root=$(git -C "$moved" rev-parse --show-toplevel)
	[ "$(git -C "$output" remote get-url --push --all origin)" = "$(printf '%s\n' "$dev_root/../writable fork.git" "$dev_root/../backup fork.git")" ]
	dev=$moved
	[ "$(git -C "$dev" remote get-url origin)" = '../upstream repo.git' ]
	[ "$(git -C "$dev" symbolic-ref --short HEAD)" = developer ]
}

@test "managed finish onto the source stages corrections in a new linked checkout" {
	export XDG_STATE_HOME="$ROOT/state"
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	printf 'correction\n' >>"$review/a.txt"
	printf 'reviewer cache\n' >"$review/cache.tmp"
	index=$(git -C "$review" write-tree)
	run --separate-stderr git -C "$review" review finish --onto-source
	[ "$status" -eq 0 ]
	[ "$(git -C "$output" symbolic-ref --short HEAD)" = topic ]
	[ "$(git -C "$output" rev-parse HEAD)" = "$TIP" ]
	[ "$(git -C "$output" show :a.txt | tail -n 1)" = correction ]
	[ "$(git -C "$review" symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git -C "$review" write-tree)" = "$index" ]
	[ "$(cat "$review/cache.tmp")" = 'reviewer cache' ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
}

check_managed_undo_unchanged_source() {
	export XDG_STATE_HOME="$ROOT/state"
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	printf 'correction\n' >>"$review/a.txt"
	for source in existing missing legacy; do
		if [ "$source" = missing ]; then git branch -D topic; fi
		run --separate-stderr git -C "$review" review finish --onto-source
		[ "$status" -eq 0 ]
		finished=$output
		index=$(git -C "$finished" write-tree)
		[ "$(git -C "$finished" symbolic-ref --short HEAD)" = topic ]
		[ "$(git -C "$finished" show :a.txt | tail -n 1)" = correction ]
		printf 'later unstaged edit\n' >>"$finished/a.txt"
		printf 'untracked note\n' >"$finished/note"
		if [ "$source" = legacy ]; then git config --unset branch.review/topic.reviewworkspacesourceundo; fi

		run --separate-stderr git -C "$review" review finish --abort
		[ "$status" -eq 0 ]
		[ -z "$(git -C "$finished" symbolic-ref --quiet HEAD || true)" ]
		[ "$(git -C "$finished" rev-parse HEAD)" = "$TIP" ]
		[ "$(git rev-parse refs/heads/topic)" = "$TIP" ]
		[ "$(git -C "$finished" write-tree)" = "$index" ]
		[ "$(tail -n 1 "$finished/a.txt")" = 'later unstaged edit' ]
		[ "$(cat "$finished/note")" = 'untracked note' ]
		[ "$(git -C "$review" review finish --destinations --porcelain)" = "$(printf 'finish-destination\tworkspace\nfinish-destination\tsource\tequal')" ]
	done

	run --separate-stderr git -C "$review" review finish --onto-source
	[ "$status" -eq 0 ]
	[ "$output" != "$finished" ]
	[ "$(git -C "$output" show :a.txt | tail -n 1)" = correction ]
}

@test "managed Undo releases unchanged and newly created source checkouts" {
	check_managed_undo_unchanged_source
}

@test "managed Undo releases unchanged and newly created source checkouts with reftable" {
	if ! git refs migrate -h 2>&1 | grep -q -- '--ref-format'; then skip 'Git cannot migrate to reftable'; fi
	git refs migrate --ref-format=reftable
	check_managed_undo_unchanged_source
}

@test "managed finish updates the source only after staging in the new checkout" {
	export XDG_STATE_HOME="$ROOT/state"
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	git update-ref refs/heads/topic "$FIRST" "$TIP"
	printf 'correction\n' >>"$review/a.txt"
	run git -C "$review" review finish --onto-source
	[ "$status" -eq 1 ]
	[[ "$output" == *'use --update-source to fast-forward it'* ]]
	[ "$(git rev-parse topic)" = "$FIRST" ]

	run --separate-stderr git -C "$review" review finish --update-source
	[ "$status" -eq 0 ]
	[ "$(git rev-parse topic)" = "$TIP" ]
	[ "$(git -C "$output" symbolic-ref --short HEAD)" = topic ]
	[ "$(git -C "$output" show :a.txt | tail -n 1)" = correction ]
	[ "$(cat a.txt)" = 'existing local edit' ]
	finished=$output
	index=$(git -C "$finished" write-tree)
	printf 'later unstaged edit\n' >>"$finished/a.txt"
	run --separate-stderr git -C "$review" review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git rev-parse topic)" = "$FIRST" ]
	! git -C "$finished" symbolic-ref --quiet HEAD
	[ "$(git -C "$finished" rev-parse HEAD)" = "$TIP" ]
	[ "$(git -C "$finished" write-tree)" = "$index" ]
	[ "$(tail -n 1 "$finished/a.txt")" = 'later unstaged edit' ]
	[ "$(git -C "$review" symbolic-ref --short HEAD)" = review/topic ]
	run git -C "$review" review finish --update-source
	[ "$status" -eq 0 ]
	[ "$(git rev-parse topic)" = "$TIP" ]
}

@test "managed Finish onto source transfers the exact staged tree" {
	export XDG_STATE_HOME="$ROOT/state"
	git config --local apply.whitespace fix
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	printf 'correction  \n' >"$review/a.txt"
	printf '\000\007binary data\n' >"$review/new file"
	rm "$review/build.tmp"
	git -C "$review" add -A
	expected=$(git -C "$review" write-tree)

	run --separate-stderr git -C "$review" review finish --onto-source
	[ "$status" -eq 0 ]
	[ "$(git -C "$output" symbolic-ref --short HEAD)" = topic ]
	[ "$(git -C "$output" write-tree)" = "$expected" ]
	cmp "$review/a.txt" "$output/a.txt"
	cmp "$review/new file" "$output/new file"
	[ ! -e "$output/build.tmp" ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
}

@test "managed finish onto source keeps undo until its published checkout is available" {
	export XDG_STATE_HOME="$ROOT/state"
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	printf 'correction\n' >>"$review/a.txt"
	finished=$(git -C "$review" review finish --onto-source)
	journal=$(git config branch.review/topic.reviewworkspacesourceundo)
	mv "$finished" "$ROOT/moved-source"

	run --separate-stderr git -C "$review" review clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'could not verify the finish checkout'* ]]
	[ "$(git -C "$review" symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git config branch.review/topic.reviewworkspacesourceundo)" = "$journal" ]

	mv "$ROOT/moved-source" "$finished"
	git -C "$finished" commit -qm correction
	run --separate-stderr git -C "$review" review clean --keep-fixes topic
	[ "$status" -eq 0 ]
	[ -z "$(git rev-parse --verify --quiet refs/heads/review/topic || true)" ]
	[ "$(git -C "$finished" symbolic-ref --short HEAD)" = topic ]
	[ "$(git -C "$finished" show HEAD:a.txt | tail -n 1)" = correction ]
}

@test "managed Undo refuses to rewind a source branch with a new commit" {
	export XDG_STATE_HOME="$ROOT/state"
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	git update-ref refs/heads/topic "$FIRST" "$TIP"
	printf 'correction\n' >>"$review/a.txt"
	finished=$(git -C "$review" review finish --update-source)
	git -C "$finished" commit -qm 'correction'
	new_tip=$(git rev-parse topic)
	run --separate-stderr git -C "$review" review finish --abort
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: the PR branch or its checkout changed after finish; the output was preserved' ]
	[ "$(git rev-parse topic)" = "$new_tip" ]
	[ "$(git -C "$finished" symbolic-ref --short HEAD)" = topic ]
	[ "$(git -C "$review" config branch.review/topic.reviewworkspacefinish)" = "$finished" ]
}

@test "managed Finish retries a failed source ref update in the same checkout" {
	export XDG_STATE_HOME="$ROOT/state"
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	git update-ref refs/heads/topic "$FIRST" "$TIP"
	printf 'correction\n' >>"$review/a.txt"
	export WORKSPACE_REAL_GIT="$(command -v git)"
	mkdir "$ROOT/shim"
	cat >"$ROOT/shim/git" <<'EOF'
#!/bin/sh
if [ "${3:-}" = update-ref ] && [ "${4:-}" = refs/heads/topic ]; then
	echo 'test: failed to publish the source ref' >&2
	exit 1
fi
exec "$WORKSPACE_REAL_GIT" "$@"
EOF
	chmod +x "$ROOT/shim/git"
	pushd "$review" >/dev/null
	run --separate-stderr env PATH="$ROOT/shim:$PATH" sh "$BATS_TEST_DIRNAME/../bin/git-review" finish --update-source
	popd >/dev/null
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'test: failed to publish the source ref'* ]]
	[ "$(git rev-parse topic)" = "$FIRST" ]
	journal=$(git config branch.review/topic.reviewworkspacesourceundo)
	finished=${journal#* }
	[ "${journal%% *}" = "$FIRST" ]
	[ "$(git -C "$finished" show :a.txt | tail -n 1)" = correction ]

	pending=$(git config branch.review/topic.reviewworkspacepending)
	git -C "$pending" replace "$TIP" "$FIRST"
	run --separate-stderr git -C "$review" review finish --resume
	[ "$status" -eq 1 ]
	[ -z "$output" ]
	[ "$stderr" = 'error: workspaces require the original commit objects; effective replacement refs are active' ]
	[ "$(git rev-parse topic)" = "$FIRST" ]
	[ "$(git config branch.review/topic.reviewworkspacepending)" = "$pending" ]
	[ "$(git config branch.review/topic.reviewworkspacesourceundo)" = "$journal" ]
	[ "$(git -C "$finished" show :a.txt | tail -n 1)" = correction ]
	git -C "$pending" replace -d "$TIP"

	run --separate-stderr git -C "$review" review finish --resume
	[ "$status" -eq 0 ]
	[ "$output" = "$finished" ]
	[ "$(git rev-parse topic)" = "$TIP" ]
	run git -C "$review" review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git rev-parse topic)" = "$FIRST" ]
	[ "$(git -C "$finished" rev-parse HEAD)" = "$TIP" ]
}

@test "managed Finish retries failed branch creation in the same checkout" {
	export XDG_STATE_HOME="$ROOT/state"
	opened=$(git review start --isolated --offline topic main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	git branch -D topic
	printf 'correction\n' >>"$review/a.txt"
	export WORKSPACE_REAL_GIT="$(command -v git)"
	mkdir "$ROOT/shim"
	cat >"$ROOT/shim/git" <<'EOF'
#!/bin/sh
if [ "${3:-}" = switch ] && [ "${6:-}" = -c ] && [ "${7:-}" = topic ]; then
	echo 'test: failed to create the source branch' >&2
	exit 1
fi
exec "$WORKSPACE_REAL_GIT" "$@"
EOF
	chmod +x "$ROOT/shim/git"
	pushd "$review" >/dev/null
	run --separate-stderr env PATH="$ROOT/shim:$PATH" sh "$BATS_TEST_DIRNAME/../bin/git-review" finish --onto-source
	popd >/dev/null
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'test: failed to create the source branch'* ]]
	[ -z "$(git rev-parse --verify --quiet refs/heads/topic || true)" ]
	journal=$(git config branch.review/topic.reviewworkspacesourceundo)
	finished=${journal#* }
	[ "${journal%% *}" = absent ]
	[ "$(git -C "$finished" rev-parse HEAD)" = "$TIP" ]
	[ -z "$(git -C "$finished" symbolic-ref --quiet HEAD || true)" ]
	[ "$(git -C "$finished" show :a.txt | tail -n 1)" = correction ]

	run --separate-stderr git -C "$review" review finish --resume
	[ "$status" -eq 0 ]
	[ "$output" = "$finished" ]
	[ "$(git -C "$finished" symbolic-ref --short HEAD)" = topic ]
	[ "$(git rev-parse refs/heads/topic)" = "$TIP" ]
}

@test "workspace reads commits without changing the full range checkout" {
	review="$ROOT/review"
	git review workspace open --step "$review" -- main topic
	printf 'generated while reviewing\n' >"$review/build.tmp"
	printf 'reviewer changes\n' >"$review/a.txt"
	index=$(git -C "$review" write-tree)

	run git -C "$review" review workspace next
	[ "$status" -eq 0 ]
	[[ "$output" == *'[2/2]'*'second step'* ]]
	run git -C "$review" review workspace diff
	[ "$status" -eq 0 ]
	[ "$output" = "$(git -C "$review" diff --no-ext-diff --no-textconv "$FIRST" "$TIP" --)" ]
	[ "$(git -C "$review" rev-parse HEAD)" = "$BASE" ]
	[ "$(git -C "$review" write-tree)" = "$index" ]
	[ "$(cat "$review/build.tmp")" = 'generated while reviewing' ]
	[ "$(cat "$review/a.txt")" = 'reviewer changes' ]

	run --separate-stderr git -C "$review" review workspace checkout "$ROOT/second"
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: the full range is already in this checkout' ]
	[ ! -e "$ROOT/second" ]
	run git -C "$review" review workspace prev
	[ "$status" -eq 0 ]
	[[ "$output" == *'[1/2]'*'first step'* ]]
	[ "$(cat "$review/build.tmp")" = 'generated while reviewing' ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
}

@test "workspace shows the root patch in a comparison of unrelated histories" {
	root=$(git commit-tree "$TIP^{tree}" -m 'unrelated root')
	review="$ROOT/review"
	git review compare --step --workspace "$review" -- main "$root"
	[ "$(git -C "$review" rev-parse refs/review-workspace/cursor)" = "$root" ]
	[ "$(git -C "$review" rev-parse HEAD)" = "$BASE" ]
	[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]

	run --separate-stderr git -C "$review" -c log.showRoot=false -c log.showSignature=true review workspace diff
	[ "$status" -eq 0 ]
	[ -z "$stderr" ]
	[[ "$output" == *'new file mode 100644'*'+a topic'*'+tracked by the next step'* ]]
	[ "$output" = "$(git show --format= --no-ext-diff --no-textconv "$root" --)" ]
	[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
}

@test "workspace shows the patch at a shallow boundary without fetching history" {
	shallow="$ROOT/shallow"
	git clone -q --no-local --depth=1 --branch topic "$PWD" "$shallow"
	empty=$(git -C "$shallow" mktree </dev/null)
	base=$(git -C "$shallow" commit-tree "$empty" -m 'independent baseline')
	patch=$(git -C "$shallow" show --format= --no-ext-diff --no-textconv "$TIP" --)
	[ -n "$patch" ]
	review="$ROOT/review"
	git -C "$shallow" review compare --step --workspace "$review" -- "$base" topic
	[ "$(git -C "$review" rev-parse refs/review-workspace/cursor)" = "$TIP" ]
	[ "$(git -C "$review" rev-parse --is-shallow-repository)" = true ]
	! git -C "$review" cat-file -e "$FIRST^{commit}" 2>/dev/null

	run --separate-stderr git -C "$review" review workspace diff
	[ "$status" -eq 0 ]
	[ -z "$stderr" ]
	[ "$output" = "$patch" ]
	[ "$(git -C "$review" write-tree)" = "$(git rev-parse "$TIP^{tree}")" ]
	! git -C "$review" cat-file -e "$FIRST^{commit}" 2>/dev/null
}

@test "workspace commit diffs follow Git rename configuration" {
	git checkout -- a.txt
	rm build.tmp
	git switch -q topic
	git mv a.txt renamed.txt
	git commit -qm 'rename the file'
	renamed=$(git rev-parse HEAD)
	review="$ROOT/review"
	git review workspace open --step "$review" -- "$TIP" "$renamed"

	run --separate-stderr git -C "$review" review workspace diff
	[ "$status" -eq 0 ]
	[ -z "$stderr" ]
	[[ "$output" == *'rename from a.txt'*'rename to renamed.txt' ]]
	[ "$output" = "$(git -C "$review" diff "$TIP" "$renamed" --)" ]
	run --separate-stderr git -C "$review" -c diff.renames=false review workspace diff
	[ "$status" -eq 0 ]
	[ -z "$stderr" ]
	[[ "$output" == *'deleted file mode'*'new file mode'* ]]
	[ "$output" = "$(git -C "$review" -c diff.renames=false diff "$TIP" "$renamed" --)" ]
}

@test "workspace finish applies edits from the existing checkout" {
	review="$ROOT/review"
	git review workspace open --step "$review" -- main topic
	printf 'review comment in code\n' >>"$review/a.txt"
	old_index=$(git -C "$review" write-tree)
	git -C "$review" review workspace next
	run git -C "$review" review workspace finish "$ROOT/fixes"
	[ "$status" -eq 0 ]
	[ "$(git -C "$ROOT/fixes" rev-parse HEAD)" = "$TIP" ]
	[ "$(git -C "$ROOT/fixes" diff --cached --name-only)" = a.txt ]
	[ "$(cat "$ROOT/fixes/build.tmp")" = 'tracked by the next step' ]
	[ "$(tail -n 1 "$ROOT/fixes/a.txt")" = 'review comment in code' ]
	[ "$(tail -n 1 "$review/a.txt")" = 'review comment in code' ]
	[ "$(cat "$review/build.tmp")" = 'tracked by the next step' ]
	[ "$(git -C "$review" write-tree)" = "$old_index" ]
}

@test "workspace finish collects registered step checkouts without changing either index" {
	git checkout -- a.txt
	rm -f build.tmp
	legacy_step_start --offline --step topic main
	printf 'existing ignored file\n' >build.tmp
	printf 'first correction\n' >>a.txt
	legacy_read_step 2
	second="$ROOT/second"
	git review workspace checkout "$second"
	printf 'second correction\n' >>"$second/build.tmp"
	index=$(git write-tree)
	second_index=$(git -C "$second" write-tree)
	refs=$(git for-each-ref --format='%(objectname) %(refname)')
	output_dir="$ROOT/fixes"

	run git review workspace finish "$output_dir"
	[ "$status" -eq 0 ]
	[ "$(git -C "$output_dir" rev-parse HEAD)" = "$TIP" ]
	[ "$(git -C "$output_dir" show :a.txt)" = "$(printf 'a topic\nfirst correction')" ]
	[ "$(git -C "$output_dir" show :build.tmp)" = "$(printf 'tracked by the next step\nsecond correction')" ]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git config branch.review/topic.reviewreadstep)" = 2 ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(git -C "$second" write-tree)" = "$second_index" ]
	[ "$(git for-each-ref --format='%(objectname) %(refname)')" = "$refs" ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
	[ "$(tail -n 1 a.txt)" = 'first correction' ]
	[ "$(tail -n 1 "$second/build.tmp")" = 'second correction' ]
}

@test "workspace finish exports edits from an ordinary whole review without closing it" {
	git checkout -- a.txt
	mv build.tmp "$ROOT/local-build"
	git review start --offline --no-walk topic main
	printf 'review correction\n' >>a.txt
	printf 'private build artifact\n' >local.tmp
	index=$(git write-tree)
	output_dir="$ROOT/fixes"

	run git review workspace finish "$output_dir"
	[ "$status" -eq 0 ]
	[ "$(git -C "$output_dir" rev-parse HEAD)" = "$TIP" ]
	[ "$(git -C "$output_dir" diff --cached --name-only)" = a.txt ]
	[ "$(git -C "$output_dir" show :a.txt)" = "$(printf 'a topic\nreview correction')" ]
	[ ! -e "$output_dir/local.tmp" ]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(cat local.tmp)" = 'private build artifact' ]
	[ "$(tail -n 1 a.txt)" = 'review correction' ]
}

@test "workspace finish leaves an ordinary walkthrough review at its reading position" {
	git checkout -- a.txt
	mv build.tmp "$ROOT/local-build"
	git switch -q topic
	mkdir -p .review
	printf '# Walkthrough\n\n## 1. a.txt\nRead the change.\n' >.review/walkthrough.md
	git add .review/walkthrough.md
	git commit -qm walkthrough
	tip=$(git rev-parse HEAD)
	git switch -q main
	git review start --offline topic main
	git review next
	printf 'review correction\n' >>a.txt
	status_before=$(git review status --porcelain)
	[[ "$status_before" == *$'\twalk\t'* ]]
	output_dir="$ROOT/fixes"

	run git review workspace finish "$output_dir"
	[ "$status" -eq 0 ]
	[ "$(git -C "$output_dir" rev-parse HEAD)" = "$tip" ]
	[ "$(git -C "$output_dir" diff --cached --name-only)" = a.txt ]
	[ "$(git -C "$output_dir" show :a.txt)" = "$(printf 'a topic\nreview correction')" ]
	[ "$(git review status --porcelain)" = "$status_before" ]
}

@test "workspace finish refuses an ordinary read-only comparison" {
	bats_require_minimum_version 1.5.0
	git checkout -- a.txt
	mv build.tmp "$ROOT/local-build"
	git review compare main topic --no-walk
	index=$(git write-tree)

	run --separate-stderr git review workspace finish "$ROOT/fixes"
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: this review is a read-only comparison' ]
	[ ! -e "$ROOT/fixes" ]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
}

@test "clean keeps the reviewed tip and isolated output after a workspace finish" {
	git checkout -- a.txt
	mv build.tmp "$ROOT/local-build"
	git review start --offline --no-walk topic main
	output_dir="$ROOT/fixes"
	run git review finish --workspace "$output_dir"
	[ "$status" -eq 0 ]
	[ "$(git config reviewworkflowlocal.topic.reviewed)" = "$TIP" ]
	git switch -q topic
	index=$(git write-tree)

	run git review clean --keep-fixes topic
	[ "$status" -eq 0 ]
	[ "$(git config reviewworkflowlocal.topic.reviewed)" = "$TIP" ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(git -C "$output_dir" rev-parse HEAD)" = "$TIP" ]
	! git show-ref --verify --quiet refs/heads/review/topic
}

open_current_finish() {
	git checkout -- a.txt
	mv build.tmp "$ROOT/local-build"
	git switch -qc development
	git review start --offline --no-walk topic main
	printf 'exported correction\n' >>a.txt
	printf 'exported new file\n' >correction.txt
	mkdir exported
	printf 'exported file in a subdirectory\n' >exported/file.txt
	printf 'keep ignored files\n' >local.tmp
	git review finish --workspace "$ROOT/fixes"
}

# bats test_tags=legacy-git
@test "accepting an in place workspace finish restores the starting branch with a clean index" {
	open_current_finish
	[ "$(git -C "$ROOT/fixes" write-tree)" = "$(git -C "$ROOT/fixes" rev-parse refs/review-workspace/finish-tree)" ]
	git -C "$ROOT/fixes" commit -qm 'keep the exported corrections'
	run --separate-stderr git -C exported review clean --keep-fixes topic
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = development ]
	[ "$(git write-tree)" = "$(git rev-parse 'development^{tree}')" ]
	[ -z "$(git status --porcelain)" ]
	[ "$(cat a.txt)" = 'a base' ]
	[ "$(cat local.tmp)" = 'keep ignored files' ]
	[ ! -e correction.txt ]
	[ ! -e exported/file.txt ]
	[ ! -e build.tmp ]
	[ "$(git -C "$ROOT/fixes" show HEAD:correction.txt)" = 'exported new file' ]
	[ "$(git config reviewworkflowlocal.topic.reviewed)" = "$TIP" ]
	! git show-ref --verify --quiet refs/heads/review/topic
}

@test "accepting a workspace finish retains the exported tree after the live index changes" {
	open_current_finish
	exported=$(git -C "$ROOT/fixes" write-tree)
	git -C "$ROOT/fixes" reset -q --hard HEAD
	[ ! -e "$ROOT/fixes/correction.txt" ]

	run git review clean --keep-fixes topic
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = development ]
	[ -z "$(git status --porcelain)" ]
	[ -z "$(git for-each-ref --format='%(refname)' refs/heads/review/topic)" ]
	[ "$(git -C "$ROOT/fixes" rev-parse refs/review-workspace/finish-tree)" = "$exported" ]
	[ "$(git -C "$ROOT/fixes" show refs/review-workspace/finish-tree:correction.txt)" = 'exported new file' ]
}

start_detached_review() {
	git checkout -- a.txt
	mv build.tmp "$ROOT/local-build"
	git switch -q --detach "$BASE"
	printf 'starting checkout\n' >starting.txt
	git add starting.txt
	git commit -qm 'detached start'
	starting_commit=$(git rev-parse HEAD)
	git review start --offline "$1" topic main
}

assert_detached_start() {
	[ "$(git rev-parse --abbrev-ref HEAD)" = HEAD ]
	[ "$(git rev-parse HEAD)" = "$starting_commit" ]
	[ "$(git write-tree)" = "$(git rev-parse "$starting_commit^{tree}")" ]
	[ -z "$(git status --porcelain)" ]
	[ "$(cat starting.txt)" = 'starting checkout' ]
	! git show-ref --verify --quiet refs/heads/review/topic
}

# bats test_tags=legacy-git
@test "accepting a workspace finish returns to the original detached commit" {
	start_detached_review --no-walk
	printf 'correction from detached start\n' >correction.txt
	git review finish --workspace "$ROOT/fixes"

	run git review clean --keep-fixes topic
	[ "$status" -eq 0 ]
	assert_detached_start
	[ "$(git -C "$ROOT/fixes" show :correction.txt)" = 'correction from detached start' ]
}

open_finish_from_legacy_detached_start() {
	git checkout -- a.txt
	rm build.tmp
	git switch -q --detach "$BASE"
	printf 'starting checkout\n' >starting.txt
	git add starting.txt
	git commit -qm 'detached start'
	starting_commit=$(git rev-parse HEAD)
	# The published CLI created this branch with switch and stored no return
	# destination for detached HEAD. Keep its two reflogs intact.
	git switch -q -c review/topic "$FIRST"
	git reset -q --soft "$BASE"
	git config branch.review/topic.reviewsource topic
	git config branch.review/topic.reviewbase main
	git config branch.review/topic.reviewtip "$TIP"
	git config branch.review/topic.reviewlocal 1
	git config branch.review/topic.reviewmode step
	git config branch.review/topic.reviewstart "$BASE"
	git config branch.review/topic.reviewcount 2
	git config branch.review/topic.reviewstep 1
	printf 'exported correction\n' >>a.txt
	git review finish --workspace "$ROOT/fixes"
}

# bats test_tags=legacy-git
@test "accepting a workspace finish recovers a detached start from the published CLI" {
	open_finish_from_legacy_detached_start
	# Another visit to this review is not its starting checkout.
	git switch -q main
	git switch -q review/topic

	run --separate-stderr git review clean --keep-fixes topic
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	assert_detached_start
	[ "$(git -C "$ROOT/fixes" show :a.txt)" = $'a topic\nexported correction' ]
}

@test "accepting a legacy workspace finish requires evidence of the starting checkout" {
	open_finish_from_legacy_detached_start
	git reflog expire --expire=all HEAD
	index=$(git write-tree)

	run --separate-stderr git review clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'could not determine the starting checkout for this review'* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(tail -n 1 a.txt)" = 'exported correction' ]
	[ "$(git -C "$ROOT/fixes" show :a.txt)" = $'a topic\nexported correction' ]
}

@test "save and continue preserve the detached starting commit of a step review" {
	start_detached_review --step
	printf 'saved correction\n' >>a.txt
	run git review save
	[ "$status" -eq 0 ]
	assert_detached_start

	run git review continue topic
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(tail -n 1 a.txt)" = 'saved correction' ]
	run git review abort
	[ "$status" -eq 0 ]
	assert_detached_start
}

# bats test_tags=legacy-git
@test "accepting an in place workspace finish refuses new work and an occupied return branch" {
	open_current_finish
	index=$(git write-tree)
	finished=$(git -C "$ROOT/fixes" rev-parse --show-toplevel)
	printf 'work after finish\n' >>a.txt
	run --separate-stderr git review clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'checkout changed after finish'* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(tail -n 1 a.txt)" = 'work after finish' ]
	[ "$(git config branch.review/topic.reviewworkspacefinish)" = "$finished" ]

	printf 'a topic\nexported correction\n' >a.txt
	git worktree add -q "$ROOT/occupied" development
	run --separate-stderr git review clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *"return branch 'development' is checked out in another worktree"* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(cat correction.txt)" = 'exported new file' ]
	[ "$(git -C "$ROOT/fixes" show :correction.txt)" = 'exported new file' ]
}

@test "accepting an in place workspace finish requires the recorded output and snapshot" {
	open_current_finish
	index=$(git write-tree)
	mv "$ROOT/fixes" "$ROOT/moved-fixes"
	run --separate-stderr git review clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'could not verify the finish checkout'* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]

	mv "$ROOT/moved-fixes" "$ROOT/fixes"
	checkpoint=$(git -C "$ROOT/fixes" rev-parse refs/review-workspace/finish-tree)
	git -C "$ROOT/fixes" update-ref -d refs/review-workspace/finish-tree
	run --separate-stderr git review clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'cannot verify the finish snapshots'* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	git -C "$ROOT/fixes" update-ref refs/review-workspace/finish-tree "$checkpoint"

	git -C "$ROOT/fixes" config --unset reviewworkspace.finishinput
	run --separate-stderr git review clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'undo this finish and run it again'* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(cat correction.txt)" = 'exported new file' ]
	[ "$(git -C "$ROOT/fixes" show :correction.txt)" = 'exported new file' ]
}

@test "accepting an in place workspace finish protects edits made during checkout" {
	open_current_finish
	index=$(git write-tree)
	export ACCEPT_GIT="$(command -v git)"
	mkdir "$ROOT/shim"
	cat >"$ROOT/shim/git" <<'EOF'
#!/bin/sh
case "$*" in
'-c core.hooksPath=/dev/null read-tree -m -u '*) printf 'late edit\n' >>a.txt ;;
esac
exec "$ACCEPT_GIT" "$@"
EOF
	chmod +x "$ROOT/shim/git"

	run --separate-stderr env PATH="$ROOT/shim:$PATH" sh "$BATS_TEST_DIRNAME/../bin/git-review" clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *"Entry 'a.txt' not uptodate"* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(tail -n 1 a.txt)" = 'late edit' ]
	[ "$(git -C "$ROOT/fixes" show :correction.txt)" = 'exported new file' ]
}

@test "accepting an in place workspace finish rolls back if the return branch is claimed during checkout" {
	open_current_finish
	index=$(git write-tree)
	git worktree add -q --detach "$ROOT/other" development
	export ACCEPT_GIT="$(command -v git)" ACCEPT_OTHER="$ROOT/other"
	mkdir "$ROOT/shim"
	cat >"$ROOT/shim/git" <<'EOF'
#!/bin/sh
set -eu
if [ "$*" = '-c core.hooksPath=/dev/null switch -q --no-guess --no-overwrite-ignore -- development' ]; then
	(unset GIT_INDEX_FILE; "$ACCEPT_GIT" -C "$ACCEPT_OTHER" switch -q development)
fi
exec "$ACCEPT_GIT" "$@"
EOF
	chmod +x "$ROOT/shim/git"

	run --separate-stderr env PATH="$ROOT/shim:$PATH" sh "$BATS_TEST_DIRNAME/../bin/git-review" clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *"'development' is already used by worktree"* ||
		"$stderr" == *"'development' is already checked out"* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(tail -n 1 a.txt)" = 'exported correction' ]
	[ "$(cat correction.txt)" = 'exported new file' ]
	[ "$(cat exported/file.txt)" = 'exported file in a subdirectory' ]
	[ "$(git -C "$ROOT/fixes" show :correction.txt)" = 'exported new file' ]

	git -C "$ROOT/other" switch -q --detach
	run --separate-stderr git review clean --keep-fixes topic
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = development ]
	[ -z "$(git status --porcelain)" ]
}

@test "accepting an in place workspace finish restores the review if the index cannot be published" {
	open_current_finish
	index=$(git write-tree)
	export ACCEPT_MV="$(command -v mv)"
	mkdir "$ROOT/shim"
	cat >"$ROOT/shim/mv" <<'EOF'
#!/bin/sh
case "$*" in
'-f .git/index.lock .git/index') exit 1 ;;
esac
exec "$ACCEPT_MV" "$@"
EOF
	chmod +x "$ROOT/shim/mv"

	run --separate-stderr env PATH="$ROOT/shim:$PATH" sh "$BATS_TEST_DIRNAME/../bin/git-review" clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'could not publish the return checkout index'* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	[ ! -e .git/index.lock ]
	[ "$(tail -n 1 a.txt)" = 'exported correction' ]
	[ "$(cat correction.txt)" = 'exported new file' ]
	[ "$(git -C "$ROOT/fixes" show :correction.txt)" = 'exported new file' ]
}

@test "accepting a workspace finish with a locked comments session leaves the review checked out" {
	git checkout -- a.txt
	mv build.tmp "$ROOT/local-build"
	git review start --offline --no-walk topic main
	git review finish --workspace "$ROOT/fixes"
	gitdir=$(git rev-parse --absolute-git-dir)
	context=$(git config branch.review/topic.reviewcommentscontext ||
		git config branch.review/topic.reviewcommentssession)
	mkdir -p "$gitdir/review-comments/locks/$context.lock"
	index=$(git write-tree)
	done=$(git config branch.review/topic.reviewworkspacefinish)

	run --separate-stderr git review clean --keep-fixes topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'comments context is locked'* ]]
	[ "$(git symbolic-ref --short HEAD)" = review/topic ]
	[ "$(git write-tree)" = "$index" ]
	[ "$(git config branch.review/topic.reviewworkspacefinish)" = "$done" ]
	[ "$(git -C "$ROOT/fixes" rev-parse HEAD)" = "$TIP" ]
}

@test "workspace refuses a destination that already exists or is inside a checkout" {
	bats_require_minimum_version 1.5.0
	mkdir "$ROOT/existing"
	printf 'private file\n' >"$ROOT/existing/build.tmp"
	run --separate-stderr git review workspace open "$ROOT/existing" -- main topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'error: workspace destination must be a new directory'* ]]
	[ "$(cat "$ROOT/existing/build.tmp")" = 'private file' ]
	[ ! -e "$ROOT/existing/.git" ]
	run --separate-stderr git review workspace open inside -- main topic
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: choose a directory outside existing Git repositories' ]
	[ ! -e inside ]
}

@test "start and compare can open isolated workspaces from a dirty checkout" {
	bats_require_minimum_version 1.5.0
	git config reviewworkflow.base main
	git branch review/topic "$BASE"
	run git review start --offline --step --workspace "$ROOT/start" topic
	[ "$status" -eq 0 ]
	[ "$(git -C "$ROOT/start" rev-parse refs/review-workspace/cursor)" = "$FIRST" ]
	[ "$(git rev-parse review/topic)" = "$BASE" ]

	run git review compare --step --workspace "$ROOT/compare" main topic
	[ "$status" -eq 0 ]
	git -C "$ROOT/compare" review workspace next
	run --separate-stderr git -C "$ROOT/compare" review workspace finish "$ROOT/fixes"
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: this workspace is a read-only comparison' ]
	[ ! -e "$ROOT/fixes" ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ "$(cat build.tmp)" = 'existing ignored file' ]
	[ "$(cat a.txt)" = 'existing local edit' ]
}

@test "workspace finish combines edits from separately materialized steps" {
	first="$ROOT/first"
	second="$ROOT/second"
	git review start --offline --step --workspace "$first" topic --base main
	legacy_independent_checkout "$first"
	printf 'first correction\n' >>"$first/a.txt"
	git -C "$first" review workspace next
	git -C "$first" review workspace checkout "$second"
	printf 'second correction\n' >>"$second/build.tmp"
	run git -C "$first" review workspace finish "$ROOT/fixes" "$second"
	[ "$status" -eq 0 ]
	[ "$(git -C "$ROOT/fixes" rev-parse HEAD)" = "$TIP" ]
	[ "$(git -C "$ROOT/fixes" diff --cached --name-only)" = $'a.txt\nbuild.tmp' ]
	[ "$(tail -n 1 "$ROOT/fixes/a.txt")" = 'first correction' ]
	[ "$(tail -n 1 "$ROOT/fixes/build.tmp")" = 'second correction' ]
	[ "$(tail -n 1 "$first/a.txt")" = 'first correction' ]
	[ "$(tail -n 1 "$second/build.tmp")" = 'second correction' ]
}

# bats test_tags=legacy-git
@test "isolated finish carries an earlier correction through a later rename" {
	git checkout -- a.txt
	git switch -q topic
	git mv a.txt renamed.txt
	git commit -qm 'rename the changed file'
	tip=$(git rev-parse HEAD)
	git switch -q main
	rm -f build.tmp
	legacy_step_start --offline --step topic main
	original_index=$(git write-tree)
	printf 'correction with trailing space \n' >>a.txt

	run --separate-stderr git review finish --workspace "$ROOT/finished"
	[ "$status" -eq 0 ]
	[ "$output" = "$(git -C "$ROOT/finished" rev-parse --show-toplevel)" ]
	[ "$(git -C "$output" rev-parse HEAD)" = "$tip" ]
	[ "$(git -C "$output" diff --cached --name-only)" = renamed.txt ]
	[ "$(git -C "$output" show :renamed.txt)" = "$(printf 'a topic\ncorrection with trailing space ')" ]
	[ "$(git write-tree)" = "$original_index" ]
	[ "$(tail -n 1 a.txt)" = 'correction with trailing space ' ]
	[ ! -e "$output/a.txt" ]
}

# bats test_tags=legacy-git
@test "isolated finish resumes a deletion conflict and keeps later corrections" {
	export XDG_STATE_HOME="$ROOT/state"
	git remote add origin '../read mirror.git'
	git config 'url.../write fork.git.pushInsteadOf' '../read mirror.git'
	source_root=$(git rev-parse --show-toplevel)
	[ "$(git remote get-url --push origin)" = '../write fork.git' ]
	git worktree add -qb delete-topic "$ROOT/deleting" "$TIP"
	git -C "$ROOT/deleting" rm -q a.txt
	git -C "$ROOT/deleting" commit -qm 'delete the changed file'
	tip=$(git rev-parse delete-topic)
	git checkout -- a.txt
	rm -f build.tmp
	legacy_step_start --offline --step delete-topic main
	printf 'first correction\n' >>a.txt
	legacy_read_step 2
	git review workspace checkout "$ROOT/second"
	printf 'second correction\n' >>"$ROOT/second/build.tmp"

	run --separate-stderr git review finish --workspace "$ROOT/conflicted"
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'resolve and stage the conflict'* ]]
	[ -n "$(git -C "$ROOT/conflicted" ls-files --unmerged -- a.txt)" ]
	[ "$(git -C "$ROOT/conflicted" remote get-url --push origin)" = "$source_root/../write fork.git" ]
	git -C "$ROOT/conflicted" rm -qf a.txt
	printf 'resolved correction\n' >"$ROOT/conflicted/replacement.txt"
	git -C "$ROOT/conflicted" add replacement.txt
	printf 'edit made after the conflict\n' >>"$ROOT/second/build.tmp"

	run --separate-stderr git review finish --resume
	[ "$status" -eq 0 ]
	[ "$(git -C "$output" rev-parse HEAD)" = "$tip" ]
	[ "$(git -C "$output" diff --cached --name-only)" = $'build.tmp\nreplacement.txt' ]
	[ "$(git -C "$output" show :replacement.txt)" = 'resolved correction' ]
	[ "$(git -C "$output" show :build.tmp | tail -n 1)" = 'second correction' ]
	[ "$(git -C "$output" remote get-url origin)" = "$source_root/../read mirror.git" ]
	[ "$(git -C "$output" remote get-url --push origin)" = "$source_root/../write fork.git" ]
	[ "$(tail -n 1 a.txt)" = 'first correction' ]
	[ "$(tail -n 1 "$ROOT/second/build.tmp")" = 'edit made after the conflict' ]
}

@test "a conflicted isolated finish preserves the output and resumes its frozen corrections" {
	bats_require_minimum_version 1.5.0
	git worktree add -q -b conflict "$ROOT/pr" "$TIP"
	printf 'conflicting tip content\n' >"$ROOT/pr/a.txt"
	git -C "$ROOT/pr" commit -qam 'change the same line'
	git review workspace open --step "$ROOT/review" -- main conflict
	legacy_independent_checkout "$ROOT/review"
	printf 'reviewer content\n' >"$ROOT/review/a.txt"
	before=$(git -C "$ROOT/review" write-tree)
	git -C "$ROOT/review" review workspace next
	git -C "$ROOT/review" review workspace checkout "$ROOT/second"
	printf 'independent correction\n' >>"$ROOT/second/build.tmp"
	run --separate-stderr git -C "$ROOT/review" review workspace finish "$ROOT/conflicted" "$ROOT/second"
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'workspace files retained at '*'/conflicted'* ]]
	[ "$(cat "$ROOT/review/a.txt")" = 'reviewer content' ]
	[ "$(git -C "$ROOT/review" write-tree)" = "$before" ]
	[ -n "$(git -C "$ROOT/conflicted" ls-files --unmerged -- a.txt)" ]
	run --separate-stderr git -C "$ROOT/conflicted" review workspace resume "$ROOT/resolved"
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: resolve and stage all conflicts before resuming' ]
	[ ! -e "$ROOT/resolved" ]

	git -C "$ROOT/conflicted" add a.txt
	markers=$(git -C "$ROOT/conflicted" write-tree)
	progress=$(cat "$ROOT/conflicted/.git/review-workspace-finish/progress")
	run --separate-stderr git -C "$ROOT/conflicted" review workspace resume "$ROOT/resolved"
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'a.txt:1: leftover conflict marker'* ]]
	[ ! -e "$ROOT/resolved" ]
	[ "$(git -C "$ROOT/conflicted" write-tree)" = "$markers" ]
	[ "$(cat "$ROOT/conflicted/.git/review-workspace-finish/progress")" = "$progress" ]

	printf 'resolution with trailing space \n' >"$ROOT/conflicted/a.txt"
	git -C "$ROOT/conflicted" add a.txt
	printf 'later edit outside the delivery\n' >>"$ROOT/second/build.tmp"
	partial=$(git -C "$ROOT/conflicted" write-tree)
	run git -C "$ROOT/conflicted" review workspace resume "$ROOT/resolved"
	[ "$status" -eq 0 ]
	[ "$(git -C "$ROOT/resolved" rev-parse HEAD)" = "$(git rev-parse conflict)" ]
	[ "$(git -C "$ROOT/resolved" diff --cached --name-only)" = $'a.txt\nbuild.tmp' ]
	[ "$(git -C "$ROOT/resolved" write-tree)" = "$(git -C "$ROOT/resolved" rev-parse refs/review-workspace/finish-tree)" ]
	[ "$(cat "$ROOT/resolved/a.txt")" = 'resolution with trailing space ' ]
	[ "$(tail -n 1 "$ROOT/resolved/build.tmp")" = 'independent correction' ]
	[ "$(tail -n 1 "$ROOT/second/build.tmp")" = 'later edit outside the delivery' ]
	[ "$(git -C "$ROOT/conflicted" write-tree)" = "$partial" ]
	[ "$(cat a.txt)" = 'existing local edit' ]
}

@test "workspace verifies that every indexed path exists with its exact spelling" {
	bats_require_minimum_version 1.5.0
	export XDG_STATE_HOME="$ROOT/state"
	cat >.git/hooks/post-checkout <<'EOF'
#!/bin/sh
printf 'ran after materialization\n' >hook.tmp
EOF
	chmod +x .git/hooks/post-checkout
	printf 'filesystem probe\n' >"$ROOT/case-probe"
	aliases=0
	if [ -f "$ROOT/CASE-PROBE" ]; then aliases=1; fi
	upper=$(printf 'uppercase\n' | git hash-object -w --stdin)
	lower=$(printf 'lowercase\n' | git hash-object -w --stdin)
	GIT_INDEX_FILE="$ROOT/collision-index" git read-tree "$BASE"
	for blob in "$lower" "$upper"; do
		printf '100644 %s\tREADME.txt\n100644 %s\treadme.txt\n' "$upper" "$blob" |
			GIT_INDEX_FILE="$ROOT/collision-index" git update-index --index-info
		tree=$(GIT_INDEX_FILE="$ROOT/collision-index" git write-tree)
		commit=$(git commit-tree "$tree" -p "$BASE" -m 'case variants')
		target="$ROOT/workspace-$blob"
		run --separate-stderr git review workspace open "$target" -- "$BASE" "$commit"
		if [ "$aliases" -eq 1 ]; then
			[ "$status" -eq 1 ]
			[[ "$stderr" == *'the filesystem could not represent the checkout exactly'* ]]
			[ -z "$output" ]
			run git -C "$target" show-ref --verify --quiet refs/review-workspace/materialized
			[ "$status" -eq 1 ]
		else
			[ "$status" -eq 0 ]
			[ "$(git -C "$target" hash-object README.txt)" = "$upper" ]
			[ "$(git -C "$target" hash-object readme.txt)" = "$blob" ]
		fi

		git branch -f case-variants "$commit"
		run --separate-stderr git review start --isolated --offline --no-walk case-variants main
		if [ "$aliases" -eq 1 ]; then
			[ "$status" -eq 1 ]
			[[ "$stderr" == *'the filesystem could not represent the opening checkout exactly'* ]]
			[ -z "$output" ]
			! git show-ref --verify --quiet refs/heads/review/case-variants
			retained=$(printf '%s\n' "$stderr" | sed -n 's/^note: workspace files retained at //p')
			[ -d "$retained" ]
			[ ! -e "$retained/hook.tmp" ]
		else
			[ "$status" -eq 0 ]
			review=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
			[ "$(git -C "$review" write-tree)" = "$tree" ]
			[ "$(cat "$review/hook.tmp")" = 'ran after materialization' ]
			git -C "$review" review abort
		fi
	done
	[ "$(cat build.tmp)" = 'existing ignored file' ]
}

@test "workspace copies a fetched tip that is absent from local tracking refs" {
	git init --bare -q "$ROOT/server.git"
	git remote add origin "$ROOT/server.git"
	git push -q origin main
	git --git-dir="$ROOT/server.git" fetch -q --no-tags "$ROOT/source" topic:refs/heads/topic
	before=$(git for-each-ref --format='%(refname) %(objectname)' refs/remotes/)
	run git review start --step --workspace "$ROOT/fetched" topic --base main
	[ "$status" -eq 0 ]
	[ "$(git -C "$ROOT/fetched" rev-parse refs/review-workspace/tip)" = "$TIP" ]
	[ "$(git -C "$ROOT/fetched" rev-parse refs/review-workspace/cursor)" = "$FIRST" ]
	[ "$(git for-each-ref --format='%(refname) %(objectname)' refs/remotes/)" = "$before" ]
	[ "$(cat a.txt)" = 'existing local edit' ]
}

@test "isolated finish keeps the staged gitlink with submodule log display" {
	git init -q "$ROOT/child"
	git -C "$ROOT/child" commit --allow-empty -qm child
	child=$(git -C "$ROOT/child" rev-parse HEAD)
	git checkout -- a.txt
	rm build.tmp
	git review start --offline --no-walk topic main
	git -c protocol.file.allow=always submodule add -q "$ROOT/child" nested
	printf 'correction\n' >>a.txt
	git add -- a.txt
	expected=$(git write-tree)
	git config diff.submodule log

	run --separate-stderr git review finish --workspace "$ROOT/finished"
	[ "$status" -eq 0 ]
	[ "$output" = "$(git -C "$ROOT/finished" rev-parse --show-toplevel)" ]
	[ "$(git -C "$ROOT/finished" ls-files --stage -- nested)" = "$(printf '160000 %s 0\tnested' "$child")" ]
	[ "$(git -C "$ROOT/finished" write-tree)" = "$expected" ]
	[ "$(git write-tree)" = "$expected" ]
	[ "$(git config branch.review/topic.reviewworkspacefinish)" = "$output" ]
}

check_resumed_gitlink() {
	local checkout=$1 mode=$2 module='nested [library] é'
	export XDG_STATE_HOME="$ROOT/state"
	git init -q "$ROOT/child"
	git -C "$ROOT/child" commit --allow-empty -qm child
	local before after
	before=$(git -C "$ROOT/child" rev-parse HEAD)
	git -C "$ROOT/child" commit --allow-empty -qm update
	after=$(git -C "$ROOT/child" rev-parse HEAD)
	git checkout -- a.txt
	git -c protocol.file.allow=always submodule add -q -- "$ROOT/child" "$module"
	git -C "$module" switch -q --detach "$before"
	git add -- "$module"
	git commit -qm 'pin child'
	git switch -qc nesting
	printf 'author edit\n' >>a.txt
	git commit -qam 'edit the source'
	git switch -q main

	run --separate-stderr git review start "$checkout" --offline "$mode" nesting main
	[ "$status" -eq 0 ]
	local original resumed saved child_head=$before
	original=$(git rev-parse --show-toplevel)
	if [ "$checkout" = --isolated ]; then
		original=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
		git -C "$original" -c protocol.file.allow=always submodule update --init --quiet
		git -C "$original/$module" switch -q --detach "$after"
		child_head=$after
	fi
	git -C "$original" update-index --cacheinfo "160000,$after,$module"
	printf 'correction with trailing spaces  \n' >>"$original/a.txt"
	git config diff.ignoreSubmodules all
	git config --global apply.whitespace fix
	local original_file
	original_file=$(git -C "$original" rev-parse :a.txt)

	run --separate-stderr git -C "$original" review save
	[ "$status" -eq 0 ]
	saved=refs/heads/review-saved/nesting
	[ "$(git rev-parse "$saved:$module")" = "$after" ]
	local expected
	expected=$(git rev-parse "$saved^{tree}")

	run --separate-stderr git review continue nesting
	[ "$status" -eq 0 ]
	resumed=$(git rev-parse --show-toplevel)
	if [ "$checkout" = --isolated ]; then
		resumed=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
		[ "$resumed" != "$original" ]
		[ "$(git -C "$original" rev-parse ":$module")" = "$after" ]
	fi
	[ "$(git -C "$resumed" rev-parse ":$module")" = "$after" ]
	[ "$(git -C "$resumed" rev-parse :a.txt)" = "$original_file" ]
	[ "$(tail -n 1 "$resumed/a.txt")" = 'correction with trailing spaces  ' ]
	[ "$(git -C "$original/$module" rev-parse HEAD)" = "$child_head" ]
	! git show-ref --verify --quiet refs/heads/review-saved/nesting

	local finished=$resumed
	if [ "$checkout" = --isolated ]; then
		run --separate-stderr git -C "$resumed" review finish --workspace "$ROOT/finished"
		finished=$ROOT/finished
	else
		run --separate-stderr git -C "$resumed" review finish
	fi
	[ "$status" -eq 0 ]
	[ "$(git -C "$finished" write-tree)" = "$expected" ]
}

# bats test_tags=legacy-git
@test "in-place continue and finish keep a staged gitlink ahead of its child checkout" {
	check_resumed_gitlink --in-place --no-walk
}

# bats test_tags=legacy-git
@test "isolated continue restores a saved step gitlink without moving the old child checkout" {
	check_resumed_gitlink --isolated --step
}

# bats test_tags=legacy-git
@test "isolated continue preserves transitions between gitlinks and ordinary paths" {
	export XDG_STATE_HOME="$ROOT/state"
	git init -q "$ROOT/child"
	git -C "$ROOT/child" commit --allow-empty -qm child
	child=$(git -C "$ROOT/child" rev-parse HEAD)
	git checkout -- a.txt
	git switch -qc kind-changes
	mkdir vendor
	printf 'old ordinary file\n' >vendor/file
	git add vendor/file
	git update-index --add --cacheinfo "160000,$child,nested"
	git commit -qm 'add a gitlink and an ordinary directory'
	git switch -q main
	opened=$(git review start --isolated --offline --no-walk kind-changes main)
	review=$(printf '%s\n' "$opened" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	git -C "$review" update-index --force-remove -- nested
	mkdir -p "$review/nested"
	printf 'ordinary replacement\n' >"$review/nested/doc"
	git -C "$review" add nested/doc
	git -C "$review" rm -qrf vendor
	git -C "$review" update-index --add --cacheinfo "160000,$child,vendor"
	printf 'other ordinary correction\n' >>"$review/a.txt"
	git -C "$review" review save
	expected=$(git rev-parse 'review-saved/kind-changes^{tree}')

	run --separate-stderr git review continue kind-changes
	[ "$status" -eq 0 ]
	resumed=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "review-checkout" {print $2}')
	[ "$(git -C "$resumed" rev-parse :vendor)" = "$child" ]
	[ "$(git -C "$resumed" show :nested/doc)" = 'ordinary replacement' ]
	[ "$(git -C "$resumed" diff --name-only)" = a.txt ]

	run --separate-stderr git -C "$resumed" review finish
	[ "$status" -eq 0 ]
	[ "$(git -C "$output" write-tree)" = "$expected" ]
}

@test "opening a saved step restores its exact tree including an updated gitlink" {
	git init -q "$ROOT/child"
	git -C "$ROOT/child" commit --allow-empty -qm child
	child_before=$(git -C "$ROOT/child" rev-parse HEAD)
	git -C "$ROOT/child" commit --allow-empty -qm update
	child_after=$(git -C "$ROOT/child" rev-parse HEAD)
	git checkout -- a.txt
	git switch -qc nesting
	git -c protocol.file.allow=always submodule add -q "$ROOT/child" nested
	git -C nested switch -q --detach "$child_before"
	git add nested
	git commit -qm 'add child'
	git submodule deinit -q nested
	printf 'second step\n' >second.txt
	git add second.txt
	git commit -qm 'second step'
	git switch -q main
	rm -f build.tmp
	legacy_step_start --offline --step nesting main
	printf 'correction with trailing spaces  \n' >a.txt
	git update-index --cacheinfo "160000,$child_after,nested"
	legacy_review_step next
	git review save
	git review continue nesting
	banked=$(git rev-parse 'refs/review-edits/nesting/1^{tree}')
	[ "$(git rev-parse "$banked:nested")" = "$child_after" ]
	legacy_read_step 1
	git config --global apply.whitespace fix

	run --separate-stderr git review workspace checkout "$ROOT/restored-step"
	[ "$status" -eq 0 ]
	[ "$(git -C "$output" write-tree)" = "$banked" ]
	[ "$(cat "$output/a.txt")" = 'correction with trailing spaces  ' ]
	[ "$(git -C "$output" ls-files --stage -- nested)" = "$(printf '160000 %s 0\tnested' "$child_after")" ]

	run --separate-stderr git review finish --workspace "$ROOT/finished"
	[ "$status" -eq 0 ]
	[ "$(git -C "$output" rev-parse :nested)" = "$child_after" ]
	[ "$(git -C "$output" show :a.txt)" = 'correction with trailing spaces  ' ]
}

@test "workspace leaves submodule files in the checkout where they were created" {
	git init -q "$ROOT/child"
	printf 'tracked child data\n' >"$ROOT/child/tracked"
	git -C "$ROOT/child" add .
	git -C "$ROOT/child" commit -qm child
	git init --bare -q "$ROOT/server.git"
	git remote add origin "$ROOT/server.git"
	git worktree add -q -b nesting "$ROOT/pr" "$BASE"
	git -C "$ROOT/pr" -c protocol.file.allow=always submodule add -q ../child nested
	git -C "$ROOT/pr" commit -qm 'add child'
	git -C "$ROOT/pr" rm -fq nested
	mkdir "$ROOT/pr/nested"
	printf 'new parent data\n' >"$ROOT/pr/nested/tracked"
	git -C "$ROOT/pr" add nested
	git -C "$ROOT/pr" commit -qm 'replace child'

	git review workspace open --step "$ROOT/review" -- main nesting
	legacy_independent_checkout "$ROOT/review"
	git -C "$ROOT/review" -c protocol.file.allow=always submodule update --init --recursive
	printf 'private child edit\n' >"$ROOT/review/nested/tracked"
	git -C "$ROOT/review" review workspace next
	run git -C "$ROOT/review" review workspace checkout "$ROOT/second"
	[ "$status" -eq 0 ]
	[ "$(cat "$ROOT/review/nested/tracked")" = 'private child edit' ]
	[ "$(cat "$ROOT/second/nested/tracked")" = 'new parent data' ]
	[ -f "$ROOT/review/nested/.git" ]
	[ ! -e "$ROOT/second/nested/.git" ]
}

@test "workspace preserves ignored non-ASCII aliases under the C locale" {
	lower=$(printf '\303\251.tmp')
	upper=$(printf '\303\211.tmp')
	git worktree add -q -b aliases "$ROOT/pr" "$FIRST"
	printf 'PR content\n' >"$ROOT/pr/$upper"
	git -C "$ROOT/pr" add -f -- "$upper"
	git -C "$ROOT/pr" commit -qm 'track upper-case name'
	git review workspace open --step "$ROOT/review" -- main aliases
	legacy_independent_checkout "$ROOT/review"
	printf 'local ignored data\n' >"$ROOT/review/$lower"

	run env LC_ALL=C git -C "$ROOT/review" review workspace next
	[ "$status" -eq 0 ]
	[[ "$output" == *'[2/2]'* ]]
	run env LC_ALL=C git -C "$ROOT/review" review workspace checkout "$ROOT/second"
	[ "$status" -eq 0 ]
	[ "$(cat "$ROOT/review/$lower")" = 'local ignored data' ]
	[ "$(cat "$ROOT/second/$upper")" = 'PR content' ]
}
