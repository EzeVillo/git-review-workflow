#!/usr/bin/env bats
#
# Tests for git review compare: a read-only review that stages the diff between
# two commit-ish (tags, branches, commits), with optional --step walking, and on
# which git review finish refuses because there is no writable source branch.
#
# The history below tags three points so compare can diff between them:
#   v1.0  (base)            app.txt = a\nb\nc
#   c1    touches app.txt   app.txt = a\nB\nc\nd
#   v2.0  touches more.txt  more.txt added
# So v1.0..v2.0 spans two commits (c1, then the v2.0 commit).

# bats test_tags=legacy-git
@test "prepared compare fetches exactly the selected history and pins it for the session" {
	remote="$BATS_TEST_TMPDIR/remote.git"
	git init -q --bare "$remote"
	git remote add isolated "$remote"
	git push -q isolated 'v1.0^{commit}:refs/heads/topic' 'v1.0^{commit}:refs/heads/other'
	git fetch -q isolated
	# Advance the server from a separate worktree, like another contributor.
	git clone -q --branch topic "$remote" "$BATS_TEST_TMPDIR/author"
	printf 'a\nB from server\nc\n' > "$BATS_TEST_TMPDIR/author/app.txt"
	git -C "$BATS_TEST_TMPDIR/author" commit -qam 'server update'
	new_tip=$(git -C "$BATS_TEST_TMPDIR/author" rev-parse HEAD)
	git -C "$BATS_TEST_TMPDIR/author" push -q origin HEAD:refs/heads/topic HEAD:refs/heads/other
	! git cat-file -e "$new_tip^{commit}" 2>/dev/null
	before=$(git rev-parse refs/remotes/isolated/topic)
	local_tip=$(git rev-parse develop)
	fetch_head=$(git rev-parse --git-path FETCH_HEAD)
	cp "$fetch_head" "$BATS_TEST_TMPDIR/before-fetch"
	run git review compare --sources --porcelain
	[ "$status" -eq 0 ]
	[[ "$output" == *$'compare-source\ttopic\tremote\tisolated\tfetch:isolated:topic'* ]]
	[[ "$output" == *$'compare-source\ttopic\tcached\tisolated\trefs/remotes/isolated/topic'* ]]
	run git review compare --prepare --porcelain -- refs/remotes/isolated/topic fetch:isolated:topic
	[ "$status" -eq 0 ]
	token=$(printf '%s\n' "$output" | awk -F '\t' '$1=="comparison-prepared" {print $2}')
	[ -n "$token" ]
	[ "$(git rev-parse refs/remotes/isolated/topic)" = "$before" ]
	[ "$(git rev-parse refs/remotes/isolated/other)" = "$before" ]
	[ "$(git rev-parse develop)" = "$local_tip" ]
	cmp -s "$fetch_head" "$BATS_TEST_TMPDIR/before-fetch"
	[ "$(git for-each-ref --format='%(refname)' refs/worktree/review-compare/pending/)" = "refs/worktree/review-compare/pending/$token" ]
	run git review compare "--prepared=$token" --no-walk -- refs/remotes/isolated/topic fetch:isolated:other
	[ "$status" -eq 1 ]
	[[ "$output" == *'prepared comparison does not match'* ]]
	[ "$(git branch --show-current)" = develop ]
	run git review compare "--prepared=$token" --no-walk -- refs/remotes/isolated/topic fetch:isolated:topic
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/isolated/topic.reviewtip)" = "$new_tip" ]
	[ "$(git rev-parse HEAD)" = "$before" ]
	run git review compare --release -- "$token"
	[ "$status" -eq 0 ]
	! git show-ref --verify --quiet "refs/worktree/review-compare/pending/$token"
	session=$(compare_session_ref isolated/topic)
	git show-ref --verify --quiet "$session"
	run git review save
	[ "$status" -eq 0 ]
	git show-ref --verify --quiet "$session"
	run git review continue isolated/topic
	[ "$status" -eq 0 ]
	run git review comments add --document local --path app.txt --side head --start-line 2 --end-line 2 --text 'Keep this range.'
	[ "$status" -eq 0 ]
	run git review abort
	[ "$status" -eq 0 ]
	! git show-ref --verify --quiet "$session"
	[ "$(git rev-parse refs/remotes/isolated/topic)" = "$before" ]
	[ "$(git rev-parse refs/remotes/isolated/other)" = "$before" ]
	git reflog expire --expire=now --expire-unreachable=now --all
	git gc --prune=now
	git cat-file -e "$new_tip^{commit}"
	retained=$(git for-each-ref --format='%(refname)' refs/worktree/review-compare/comments/)
	[ -n "$retained" ]
	context=${retained##*/}
	run git review comments diff --document local --context "$context" --entry 1 --porcelain
	[ "$status" -eq 0 ]
	[[ "$output" == *$'comment-blob\tapp.txt\thead\tpresent\t'* ]]
	run git review comments delete --document local --context "$context" --entry 1
	[ "$status" -eq 0 ]
	! git show-ref --verify --quiet "$retained"
	git gc --prune=now
	! git cat-file -e "$new_tip^{commit}" 2>/dev/null
}

# bats test_tags=legacy-git
@test "prepared remote compare leaves a missing FETCH_HEAD absent" {
	remote="$TMP/remote.git"
	git clone -q --bare . "$remote"
	git --git-dir="$remote" branch topic v2.0
	git remote add isolated "$remote"
	global_fragment="$TMP/compare-global"
	git config --file "$global_fragment" fetch.prune true
	git config --global "includeIf.gitdir:$(git rev-parse --absolute-git-dir).path" "$global_fragment"
	git config --global color.ui auto
	fetch_head=$(git rev-parse --git-path FETCH_HEAD)
	[ ! -e "$fetch_head" ]

	run git review compare --prepare --porcelain -- v1.0 fetch:isolated:topic
	[ "$status" -eq 0 ]
	token=$(printf '%s\n' "$output" | awk -F '\t' '$1=="comparison-prepared" {print $2}')
	[ -n "$token" ]
	[ "$(git rev-parse "refs/worktree/review-compare/pending/$token^2")" = "$(git rev-parse v2.0)" ]
	[ "$(git symbolic-ref --short HEAD)" = develop ]
	[ -z "$(git status --porcelain)" ]
	[ ! -e "$fetch_head" ]
	! git show-ref --verify --quiet refs/remotes/isolated/topic
}

# bats test_tags=legacy-git
@test "compare sources list tags after the branches, newest version first" {
	git tag v1.9 v1.0
	git tag -a -m 'annotated' v1.10 v1.0
	git branch v1.9 v2.0
	run git review compare --sources --porcelain
	[ "$status" -eq 0 ]
	[ "$(printf '%s\n' "$output" | sed -n '/^compare-tag/,$p')" = "$(printf 'compare-tag\t%s\trefs/tags/%s\n' v2.0 v2.0 v1.10 v1.10 v1.9 v1.9 v1.0 v1.0)" ]
	[[ "$output" == *$'compare-source\tv1.9\tlocal\t-\trefs/heads/v1.9'* ]]

	# The listed ref opens the tag, not the branch that shares its name, and an
	# annotated tag opens the commit it points to.
	run git review compare --no-walk -- refs/tags/v1.10 refs/tags/v2.0
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/v2.0.reviewtip)" = "$(git rev-parse 'v2.0^{commit}')" ]
	[ "$(git rev-parse HEAD)" = "$(git rev-parse 'v1.0^{commit}')" ]
	run git review abort
	[ "$status" -eq 0 ]
	run git review compare --no-walk -- refs/tags/v1.9 refs/heads/v1.9
	[ "$status" -eq 0 ]
	[ "$(git rev-parse HEAD)" = "$(git rev-parse 'v1.0^{commit}')" ]
	[ "$(git config branch.review/v1.9.reviewtip)" = "$(git rev-parse 'v2.0^{commit}')" ]
}

# bats test_tags=legacy-git
@test "compare refreshes the upstream of a renamed tracking branch" {
	remote="$TMP/remote.git"
	git init -q --bare "$remote"
	git remote add isolated "$remote"
	git config --replace-all remote.isolated.fetch '+actual:refs/remotes/isolated/alias'
	git push -q isolated 'v1.0:refs/heads/actual' 'v2.0:refs/heads/alias'
	git fetch -q isolated
	cached=$(git rev-parse refs/remotes/isolated/alias)
	tip=$(git rev-parse v2.0^)
	git --git-dir="$remote" update-ref refs/heads/actual "$tip"

	run git review compare --sources --porcelain
	[ "$status" -eq 0 ]
	[[ "$output" == *$'compare-source\talias\tremote\tisolated\tfetch:isolated:alias'* ]]
	[[ "$output" == *$'compare-source\talias\tcached\tisolated\trefs/remotes/isolated/alias'* ]]
	run git review compare --prepare --porcelain -- refs/remotes/isolated/alias fetch:isolated:alias
	[ "$status" -eq 0 ]
	token=$(printf '%s\n' "$output" | awk -F '\t' '$1=="comparison-prepared" {print $2}')
	[ -n "$token" ]
	run git review compare "--prepared=$token" --no-walk -- refs/remotes/isolated/alias fetch:isolated:alias
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/isolated/alias.reviewtip)" = "$tip" ]
	[ "$(git rev-parse refs/remotes/isolated/alias)" = "$cached" ]
	[ "$(git diff --cached --name-only)" = app.txt ]
	git review compare --release -- "$token"

	# The normal wildcard can coexist with a rename when only one source exists.
	git config --add remote.isolated.fetch '+refs/heads/*:refs/remotes/isolated/*'
	run git review compare --prepare --porcelain -- refs/remotes/isolated/alias fetch:isolated:alias
	[ "$status" -eq 1 ]
	[ "$output" = 'error: ambiguous fetch refspecs for isolated/alias' ]
	[ -z "$(git for-each-ref refs/worktree/review-compare/pending/)" ]
	[ "$(git diff --cached --name-only)" = app.txt ]

	git --git-dir="$remote" update-ref -d refs/heads/alias
	run git review compare --prepare --porcelain -- refs/remotes/isolated/alias fetch:isolated:alias
	[ "$status" -eq 0 ]
	token=$(printf '%s\n' "$output" | awk -F '\t' '$1=="comparison-prepared" {print $2}')
	[ -n "$token" ]
	[ "$(git rev-parse "refs/worktree/review-compare/pending/$token^2")" = "$tip" ]
	[ "$(git rev-parse refs/remotes/isolated/alias)" = "$cached" ]
}

@test "prepared compare rejects a changed replacement before opening or drafting" {
	bats_require_minimum_version 1.5.0
	run git review compare --prepare --porcelain -- v1.0 v2.0
	[ "$status" -eq 0 ]
	token=$(printf '%s\n' "$output" | awk '$1 == "comparison-prepared" {print $2}')
	[ -n "$token" ]

	lower=$(git rev-parse v1.0)
	replacement=$(git commit-tree "$(git rev-parse 'v2.0^{tree}')" -m replacement)
	git replace "$lower" "$replacement"
	original_head=$(git rev-parse HEAD)
	original_index=$(git write-tree)
	run --separate-stderr git review compare "--prepared=$token" --no-walk -- v1.0 v2.0
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: comparison ancestry has changed; prepare the comparison again' ]
	run --separate-stderr git review walkthrough draft --compare "--prepared=$token" -- v1.0 v2.0
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: comparison ancestry has changed; prepare the comparison again' ]
	[ "$(git symbolic-ref --short HEAD)" = develop ]
	[ "$(git rev-parse HEAD)" = "$original_head" ]
	[ "$(git write-tree)" = "$original_index" ]
	[ -z "$(git for-each-ref --format='%(refname)' refs/heads/review/)" ]
	[ ! -e "$(git rev-parse --git-path review-walkthrough)" ]
	git show-ref --verify --quiet "refs/worktree/review-compare/pending/$token"

	git replace -d "$lower"
	run git review compare "--prepared=$token" --no-walk -- v1.0 v2.0
	[ "$status" -eq 0 ]
	[ "$(git diff --cached --name-only)" = "$(printf 'app.txt\nmore.txt')" ]
}

@test "compare clean only drops the refs owned by the removed session" {
	for target in c1 v2.0; do
		if [ "$target" = c1 ]; then git tag c1 v2.0^; fi
		run git review compare --prepare --porcelain -- v1.0 "$target"
		[ "$status" -eq 0 ]
		token=$(printf '%s\n' "$output" | awk -F '\t' '$1=="comparison-prepared" {print $2}')
		run git review compare "--prepared=$token" --no-walk -- v1.0 "$target"
		[ "$status" -eq 0 ]
		run git review compare --release -- "$token"
		[ "$status" -eq 0 ]
		if [ "$target" = c1 ]; then git switch --quiet --discard-changes develop; fi
	done
	git branch -D review/c1
	run git review clean --keep-fixes
	[ "$status" -eq 0 ]
	! git show-ref --verify --quiet "$(compare_session_ref c1)"
	git show-ref --verify --quiet "$(compare_session_ref v2.0)"
	[ "$(git branch --show-current)" = review/v2.0 ]
}

compare_session_ref() {
	printf 'refs/worktree/review-compare/session-key/%s\n' "$(printf '%s' "$1" | git hash-object --stdin)"
}

prepare_comparison() {
	run git review compare --prepare --porcelain -- v1.0 "$1"
	[ "$status" -eq 0 ]
	token=$(printf '%s\n' "$output" | awk -F '\t' '$1=="comparison-prepared" {print $2}')
	[ -n "$token" ]
}

@test "prepared compare keeps a saved parent name and an active descendant read only" {
	git branch topic v2.0
	prepare_comparison topic
	run git review compare "--prepared=$token" -- v1.0 topic
	[ "$status" -eq 0 ]
	git review compare --release -- "$token"
	run git review save
	[ "$status" -eq 0 ]
	git branch -m topic topic/next
	prepare_comparison topic/next
	run git review compare "--prepared=$token" --step -- v1.0 topic/next
	[ "$status" -eq 0 ]
	git review compare --release -- "$token"
	[ "$(git branch --show-current)" = review/topic/next ]
	[ "$(git diff --cached --name-only)" = "$(printf 'app.txt\nmore.txt')" ]
	[ "$(git config branch.review/topic/next.reviewreadonly)" = 1 ]
	run --separate-stderr git review finish --destinations --porcelain
	[ "$status" -eq 1 ]
	[[ "$stderr" == 'error: review/topic/next is a read-only compare review;'* ]]
	[ -z "$output" ]
	run git review clean --keep-fixes
	[ "$status" -eq 0 ]
	git show-ref --verify --quiet "$(compare_session_ref topic)"
	git show-ref --verify --quiet "$(compare_session_ref topic/next)"
	run git review abort
	[ "$status" -eq 0 ]
	! git show-ref --verify --quiet "$(compare_session_ref topic/next)"
	run git review continue topic
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/topic.reviewreadonly)" = 1 ]
}

@test "prepared compare pin failure leaves checkout and preparation intact" {
	git branch topic v2.0
	prepare_comparison topic
	pin=$(compare_session_ref topic)
	# A ref descended from the would-be pin makes its transaction fail.
	git update-ref "$pin/occupied" v1.0
	original_head=$(git rev-parse HEAD)
	original_index=$(git write-tree)
	run --separate-stderr git review compare "--prepared=$token" -- v1.0 topic
	[ "$status" -eq 1 ]
	[[ "$stderr" == *"'$pin/occupied' exists; cannot create '$pin'"*'error: could not create review/topic'* ]]
	[ "$(git branch --show-current)" = develop ]
	[ "$(git rev-parse HEAD)" = "$original_head" ]
	[ "$(git write-tree)" = "$original_index" ]
	[ -z "$(git status --porcelain)" ]
	! git show-ref --verify --quiet refs/heads/review/topic
	git show-ref --verify --quiet "refs/worktree/review-compare/pending/$token"
	git update-ref -d "$pin/occupied"
	run git review compare "--prepared=$token" -- v1.0 topic
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/topic.reviewreadonly)" = 1 ]
}

setup() {
	bats_require_minimum_version 1.5.0
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	export PATH="$BATS_TEST_DIRNAME/../bin:$PATH"

	git config --global user.email t@example.com
	git config --global user.name tester
	git config --global core.autocrlf false
	WORK="$TMP/work"
	git init --quiet "$WORK"
	cd "$WORK"
	git symbolic-ref HEAD refs/heads/develop

	printf 'a\nb\nc\n' >app.txt
	git add app.txt
	git commit --quiet -m base
	git tag v1.0

	printf 'a\nB\nc\nd\n' >app.txt
	git add app.txt
	git commit --quiet -m c1-touch-app

	printf 'more\n' >more.txt
	git add more.txt
	git commit --quiet -m c2-add-more
	git tag v2.0
}

teardown() {
	rm -rf "$TMP"
}

@test "compare stages the diff between two tags, read-only, clean working tree" {
	run git review compare v1.0 v2.0
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/v2.0" ]
	[[ "$output" == *"read-only"* ]]

	# The staged diff is exactly v1.0..v2.0: both files changed since v1.0.
	run git diff --cached --name-only
	[[ "$output" == *"app.txt"* ]]
	[[ "$output" == *"more.txt"* ]]
	# Working tree is clean — nothing unstaged.
	run git diff --name-only
	[ -z "$output" ]
	# HEAD sits at the lower bound; the index holds the upper bound's tree.
	[ "$(git rev-parse HEAD)" = "$(git rev-parse v1.0^{commit})" ]

	# The read-only marker is recorded on the review branch.
	[ "$(git config branch.review/v2.0.reviewreadonly)" = "1" ]
}

@test "compare resolves arbitrary commit-ish and falls back to a short-hash branch name" {
	# <b> = HEAD~1 is not a valid ref component, so the branch is named after its
	# short hash instead of the literal "HEAD~1".
	short="$(git rev-parse --short "v2.0~1^{commit}")"
	run git review compare v1.0 HEAD~1
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/$short" ]
	# Only app.txt changed between v1.0 and the c1 commit.
	run git diff --cached --name-only
	[ "$output" = "app.txt" ]
}

@test "compare abort and save restore the detached checkout that opened them" {
	git branch release-base v1.0
	git switch --detach -q v2.0
	printf 'detached checkout\n' >starting.txt
	git add starting.txt
	git commit -qm 'detached start'
	start=$(git rev-parse HEAD)

	git review compare --no-walk release-base v2.0
	run git review abort
	[ "$status" -eq 0 ]
	[ -z "$(git symbolic-ref --quiet HEAD || true)" ]
	[ "$(git rev-parse HEAD)" = "$start" ]
	[ "$(cat starting.txt)" = 'detached checkout' ]
	[ -z "$(git status --porcelain)" ]
	[ -z "$(git rev-parse --verify --quiet refs/heads/review/v2.0 || true)" ]

	git review compare --step release-base v2.0
	run git review save
	[ "$status" -eq 0 ]
	[ -z "$(git symbolic-ref --quiet HEAD || true)" ]
	[ "$(git rev-parse HEAD)" = "$start" ]
	[ -z "$(git status --porcelain)" ]
	[ "$(git config branch.review-saved/v2.0.reviewreturncommit)" = "$start" ]
}

@test "git review finish refuses on a read-only compare" {
	git review compare v1.0 v2.0
	run git review finish
	[ "$status" -ne 0 ]
	[[ "$output" == *"read-only"* ]]
	[[ "$output" == *"nothing to write back"* ]]
	# It refused before producing anything: no review-fixes branch was created.
	run git rev-parse --verify --quiet refs/heads/review-fixes/v2.0
	[ "$status" -ne 0 ]
	# Still on the review branch, untouched.
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/v2.0" ]
}

@test "status --porcelain emits a readonly record on a compare review" {
	git review compare v1.0 v2.0
	run git review status --porcelain
	[ "$status" -eq 0 ]
	# Presence of the tag line (no fields): omit when not a compare, never blank.
	printf '%s\n' "$output" | grep -qx 'readonly'
}

@test "save and continue keep the readonly marker of a compare" {
	git review compare v1.0 v2.0
	run git review save
	[ "$status" -eq 0 ]
	[ "$(git config branch.review-saved/v2.0.reviewreadonly)" = "1" ]
	run git review continue v2.0
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/v2.0.reviewreadonly)" = "1" ]
	run git review status --porcelain
	[ "$status" -eq 0 ]
	printf '%s\n' "$output" | grep -qx 'readonly'
}

@test "compare --step reads the first commit and stages the full range" {
	run git review compare v1.0 v2.0 --step
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/v2.0" ]
	[[ "$output" == *"[1/2]"* ]]
	[[ "$output" == *"c1-touch-app"* ]]
	[ "$(git config branch.review/v2.0.reviewreadonly)" = "1" ]
	run git diff --cached --name-only
	[ "$status" -eq 0 ]
	[ "$output" = "$(printf 'app.txt\nmore.txt')" ]
	run git diff --name-only
	[ -z "$output" ]
}

@test "compare --step walks forward with git review next to the end" {
	git review compare v1.0 v2.0 --step
	run git review next
	[ "$status" -eq 0 ]
	[[ "$output" == *"[2/2]"* ]]
	[[ "$output" == *"c2-add-more"* ]]
	run git diff --cached --name-only
	[ "$status" -eq 0 ]
	[ "$output" = "$(printf 'app.txt\nmore.txt')" ]

	# Past the last commit, next reports the end (no writeback hint differs, but the
	# end-of-walk message is the same one start --step uses).
	run git review next
	[ "$status" -eq 0 ]
	[[ "$output" == *"no more commits"* ]]
}

@test "compare --step walks back with git review prev" {
	git review compare v1.0 v2.0 --step
	git review next
	run git review prev
	[ "$status" -eq 0 ]
	[[ "$output" == *"[1/2]"* ]]
	[[ "$output" == *"c1-touch-app"* ]]
	run git diff --cached --name-only
	[ "$output" = "$(printf 'app.txt\nmore.txt')" ]
}

@test "git review finish refuses on a --step compare too" {
	git review compare v1.0 v2.0 --step
	run git review finish
	[ "$status" -ne 0 ]
	[[ "$output" == *"read-only"* ]]
	# No banked edits were extracted into a fixes branch.
	run git rev-parse --verify --quiet refs/heads/review-fixes/v2.0
	[ "$status" -ne 0 ]
}

@test "compare needs two commit-ish" {
	run git review compare v1.0
	[ "$status" -ne 0 ]
	[[ "$output" == *"two commit-ish"* ]]
	run git review compare
	[ "$status" -ne 0 ]
	[[ "$output" == *"two commit-ish"* ]]
}

@test "compare rejects an unknown commit-ish" {
	run git review compare v1.0 nope-no-such
	[ "$status" -ne 0 ]
	[[ "$output" == *"unknown commit: nope-no-such"* ]]
	# Nothing was created.
	run git rev-parse --verify --quiet refs/heads/review/nope-no-such
	[ "$status" -ne 0 ]
}

@test "compare refuses identical commit-ish" {
	run git review compare v2.0 v2.0
	[ "$status" -ne 0 ]
	[[ "$output" == *"same commit"* ]]
}

@test "compare refuses when a review branch already exists" {
	git review compare v1.0 v2.0
	git switch --quiet develop
	run git review compare v1.0 v2.0
	[ "$status" -ne 0 ]
	[[ "$output" == *"already exists"* ]]
}

@test "compare -h prints usage and exits 0" {
	run git review compare -h
	[ "$status" -eq 0 ]
	[[ "$output" == *"usage: git review compare"* ]]
}

@test "compare accepts -- as the end-of-options separator" {
	run git review compare -- v1.0 v2.0
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/v2.0" ]
}

@test "compare enters walk mode and its total includes files the walkthrough does not annotate" {
	# Its own fixture, on a throwaway branch off v2.0, so the shared setup() and
	# its other (exact-equality) assertions stay untouched: the walkthrough
	# covers app.txt but not more.txt, so more.txt is appended, unannotated, to
	# the end of the reading order instead of being reported separately.
	git switch --quiet -c wt-fixture v2.0
	mkdir -p .review
	cat >.review/walkthrough.md <<'EOF'
# Walkthrough

## 1. app.txt
covered
EOF
	git add .review/walkthrough.md
	git commit --quiet -m walkthrough

	run git review compare v1.0 wt-fixture
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/wt-fixture.reviewmode)" = "walk" ]
	# app.txt (guided) + the walkthrough sidecar itself and more.txt (both
	# unannotated, appended in git's own order — ".review/" sorts before "m").
	[ "$(git config branch.review/wt-fixture.reviewwalkcount)" = "3" ]
	[[ "$output" == *"[1/3] app.txt"* ]]
	[[ "$output" == *"not in the walkthrough are added to the end of the reading order: .review/walkthrough.md more.txt"* ]]

	run git review next
	[ "$status" -eq 0 ]
	[[ "$output" == *"[2/3] .review/walkthrough.md  (uncovered)"* ]]
	run git review next
	[ "$status" -eq 0 ]
	[[ "$output" == *"[3/3] more.txt  (uncovered)"* ]]
}

@test "compare uses exact candidate refs when local remote and tag tips differ" {
    git switch --quiet -c feature v1.0
    printf 'local\n' >local.txt
    git add local.txt
    git commit --quiet -m local
    localtip="$(git rev-parse HEAD)"
    git tag feature v2.0
    git update-ref refs/remotes/upstream/feature v2.0
    git remote add upstream "$TMP/unused.git"
    git config reviewworkflow.remote upstream
    git switch --quiet develop

    run git review config --porcelain
    [ "$status" -eq 0 ]
    [ "$(printf '%s\n' "$output" | awk -F'\t' '$1=="candidate-ref" && $2=="feature" && $3=="remote"')" = "$(printf 'candidate-ref\tfeature\tremote\trefs/remotes/upstream/feature')" ]
    [ "$(printf '%s\n' "$output" | awk -F'\t' '$1=="candidate-ref" && $2=="feature" && $3=="local"')" = "$(printf 'candidate-ref\tfeature\tlocal\trefs/heads/feature')" ]
    run git review compare --no-walk -- v1.0 refs/remotes/upstream/feature
    [ "$status" -eq 0 ]
    [ "$(git branch --show-current)" = review/upstream/feature ]
    [ "$(git config branch.review/upstream/feature.reviewtip)" = "$(git rev-parse v2.0)" ]
    [ "$(git config branch.review/upstream/feature.reviewdraft)" = feature ]
    [ "$(git write-tree)" = "$(git rev-parse 'v2.0^{tree}')" ]
    git review abort
    run git review compare --no-walk -- v1.0 refs/heads/feature
    [ "$status" -eq 0 ]
    [ "$(git branch --show-current)" = review/feature ]
    [ "$(git config branch.review/feature.reviewtip)" = "$localtip" ]
    [ "$(git write-tree)" = "$(git rev-parse 'refs/heads/feature^{tree}')" ]
}

@test "compare accepts the exact ref of a remote-only candidate" {
    git remote add origin "$TMP/unused.git"
    git update-ref refs/remotes/origin/remote-only v2.0
    run git review config --porcelain
    [ "$status" -eq 0 ]
    ref="$(printf '%s\n' "$output" | awk -F'\t' '$1=="candidate-ref" && $2=="remote-only" {print $4}')"
    [ "$ref" = refs/remotes/origin/remote-only ]
    run git review compare --step -- v1.0 "$ref"
    [ "$status" -eq 0 ]
    [ "$(git branch --show-current)" = review/origin/remote-only ]
    [ "$(git config branch.review/origin/remote-only.reviewdraft)" = remote-only ]
    [ "$(git config branch.review/origin/remote-only.reviewtip)" = "$(git rev-parse v2.0)" ]
    [ "$(git diff --cached --name-only)" = "$(printf 'app.txt\nmore.txt')" ]
}

check_comparison_context() {
    target="$1"
    shift
    git branch chosen-base v1.0
    lower="$(git rev-parse chosen-base)"
    upper="$(git rev-parse "$target")"
    run --separate-stderr git review compare "$@" -- chosen-base "$target"
    [ "$status" -eq 0 ]
    git update-ref refs/heads/chosen-base "$upper"
    expected="$(printf 'comparison\t%s\t%s\ncomparison-base\tchosen-base\ncomparison-target\t%s' "$lower" "$upper" "$target")"
    run --separate-stderr git review status --porcelain
    [ "$status" -eq 0 ]
    [ -z "$stderr" ]
    [ "$(printf '%s\n' "$output" | awk -F'\t' '$1 ~ /^comparison/')" = "$expected" ]
    run --separate-stderr git review status
    [ "$status" -eq 0 ]
    [ "$(printf '%s\n' "$output" | sed -n '/^  from /p; /^  to /p')" = "$(printf '  from    chosen-base (%s)\n  to      %s (%s)' "$lower" "$target" "$upper")" ]
    run --separate-stderr git review save
    [ "$status" -eq 0 ]
    [ "$(git config "branch.review-saved/$target.reviewcomparebase")" = "$lower" ]
    run --separate-stderr git review continue "$target"
    [ "$status" -eq 0 ]
    [ "$(git config "branch.review/$target.reviewcomparebase")" = "$lower" ]
    run --separate-stderr git review status --porcelain
    [ "$status" -eq 0 ]
    [ "$(printf '%s\n' "$output" | awk -F'\t' '$1 ~ /^comparison/')" = "$expected" ]
    [ "$(git branch --show-current)" = "review/$target" ]
}

@test "compare whole retains its original endpoints after refs move and save continue" {
    check_comparison_context v2.0 --no-walk
}

@test "compare step retains its original endpoints after refs move and save continue" {
    check_comparison_context v2.0 --step
    run --separate-stderr git review next
    [ "$status" -eq 0 ]
    [ "$(git config branch.review/v2.0.reviewreadstep)" = 2 ]
    [ "$(git config branch.review/v2.0.reviewstep)" = tip ]
    run --separate-stderr git review status --porcelain
    [ "$status" -eq 0 ]
    [ "$(printf '%s\n' "$output" | awk -F'\t' '$1 ~ /^comparison/')" = "$expected" ]
}

@test "compare walk retains its original endpoints after refs move and save continue" {
    git switch --quiet -c walk-context v2.0
    mkdir -p .review
    printf '# Walkthrough\n\n## 1. app.txt\nwhy\n' >.review/walkthrough.md
    git add .review/walkthrough.md
    git commit --quiet -m walkthrough
    git switch --quiet develop
    check_comparison_context walk-context
    [ "$(git config branch.review/walk-context.reviewmode)" = walk ]
}

# Fill a generated comparison draft without removing its pinned context.
fill_compare_draft() {
	_draft="$(find .git/review-walkthrough/compare -name '*.md')"
	awk '/^## Heads-up/ { exit } { print }' "$_draft" >"$_draft.filled"
	printf '## Heads-up\n\nRead the app first.\n\n## 1. app.txt\n> key\nApplication change.\n\n## 2. more.txt\nSupporting file.\n' >>"$_draft.filled"
	mv "$_draft.filled" "$_draft"
	DRAFT_ID="${_draft#.git/review-walkthrough/}"
	DRAFT_ID="${DRAFT_ID%.md}"
}

@test "compare offers are resolved for exact endpoints without configured base or writes" {
	before="$(git count-objects -v)"
	run git review config --porcelain --compare -- v1.0 v2.0
	[ "$status" -eq 0 ]
	[[ "$output" == *$'offer\tdraft\tavailable'* ]]
	[[ "$output" == *$'offer\tstep\tavailable'* ]]
	[[ "$output" != *$'offer\tkeys\t'* ]]
	[ ! -e .git/review-walkthrough ]
	[ "$(git count-objects -v)" = "$before" ]
	[ -z "$(git status --porcelain)" ]
	[ "$(git branch --show-current)" = develop ]
}

@test "compare draft creates resumes builds and starts the pinned comparison" {
	run git review walkthrough draft --compare -- v1.0 v2.0
	[ "$status" -eq 0 ]
	[ -z "$(git status --porcelain)" ]
	run git review config --porcelain --compare -- v1.0 v2.0
	[ "$status" -eq 0 ]
	[[ "$output" == *$'offer\tdraft-resume\tavailable'* ]]
	[[ "$output" == *$'\tcompare\tfull\tfresh'* ]]
	fill_compare_draft
	run git review walkthrough draft --build --compare -- "$DRAFT_ID"
	[ "$status" -eq 0 ]
	run git review config --porcelain --compare -- "$DRAFT_ID"
	[ "$status" -eq 0 ]
	[[ "$output" == *$'offer\twalk\trecommended'* ]]
	[[ "$output" == *$'offer\tkeys\tavailable'* ]]
	[[ "$output" != *$'offer\tdraft-resume\t'* ]]
	base_oid="$(git rev-parse v1.0)"
	target_oid="$(git rev-parse v2.0)"
	git tag -f v2.0 v1.0
	run git review compare --draft -- "$DRAFT_ID"
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/v2.0.reviewreadonly)" = 1 ]
	[ "$(git config branch.review/v2.0.reviewcomparebase)" = "$base_oid" ]
	[ "$(git config branch.review/v2.0.reviewtip)" = "$target_oid" ]
	[ "$(git config branch.review/v2.0.reviewdraft)" = "$DRAFT_ID" ]
	[ "$(git config branch.review/v2.0.reviewmode)" = walk ]
}

@test "compare draft round trips pinned SHA256 endpoints and the exact staged diff" {
	git init --quiet --object-format=sha256 "$TMP/sha256"
	cd "$TMP/sha256"
	printf 'base\n' >app.txt
	git add app.txt
	git commit --quiet -m base
	git tag v1.0
	printf 'target\n' >app.txt
	printf 'more\n' >more.txt
	git add more.txt
	git commit --quiet -am target
	git tag v2.0
	local base_oid target_oid
	base_oid=$(git rev-parse v1.0)
	target_oid=$(git rev-parse v2.0)
	git diff --binary "$base_oid" "$target_oid" >"$TMP/expected"

	run git review walkthrough draft --compare -- v1.0 v2.0
	[ "$status" -eq 0 ]
	fill_compare_draft
	run git review walkthrough draft --build --compare -- "$DRAFT_ID"
	[ "$status" -eq 0 ]
	run git review config --porcelain --compare -- v1.0 v2.0
	[ "$status" -eq 0 ]
	[[ "$output" == *$'offer\twalk\trecommended'* ]]
	[[ "$output" != *$'offer\tdraft-update\t'* ]]
	git tag -f v2.0 v1.0
	run git review compare --draft -- "$DRAFT_ID"
	[ "$status" -eq 0 ]
	[ "$(git rev-parse HEAD)" = "$base_oid" ]
	[ "$(git config branch.review/v2.0.reviewtip)" = "$target_oid" ]
	git diff --cached --binary >"$TMP/staged"
	cmp "$TMP/expected" "$TMP/staged"
	git diff --quiet
}

@test "compare draft updates when either endpoint moves without touching branch drafts" {
	git branch target v2.0
	git branch from v1.0
	mkdir -p .git/review-walkthrough
	printf 'private branch order\n' >.git/review-walkthrough/target.md
	run git review walkthrough draft --compare -- from target
	[ "$status" -eq 0 ]
	fill_compare_draft
	git branch -f from v1.0~0
	git branch -f from v2.0~1
	run git review config --porcelain --compare -- from target
	[ "$status" -eq 0 ]
	[[ "$output" == *$'offer\tdraft-update\tavailable'* ]]
	run git review walkthrough draft --compare -- from target
	[ "$status" -eq 0 ]
	[ "$(cat .git/review-walkthrough/target.md)" = 'private branch order' ]
	[[ "$(cat "$_draft")" == *'Supporting file.'* ]]
	[[ "$(cat "$_draft")" != *'## 1. app.txt'* ]]
	run git review config --porcelain --compare -- target from
	[ "$status" -eq 0 ]
	[[ "$output" != *$'offer\tstep\t'* ]]
	[ "$(git branch --show-current)" = develop ]
}

@test "invalid compare probes and draft contexts fail without changing git state" {
	run git review config --porcelain --compare -- v1.0 missing
	[ "$status" -ne 0 ]
	[[ "$output" == *'error: unknown commit: missing'* ]]
	run git review walkthrough draft --compare --local -- v1.0 v2.0
	[ "$status" -ne 0 ]
	[[ "$output" == *'--compare cannot be combined'* ]]
	run git review compare --draft -- ../outside
	[ "$status" -ne 0 ]
	[[ "$output" == *'not a comparison draft'* ]]
	[ ! -e .git/review-walkthrough ]
	[ -z "$(git status --porcelain)" ]
	[ "$(git branch --show-current)" = develop ]
}


@test "compare draft survives save continue and CRLF without false update offers" {
	git review walkthrough draft --compare -- v1.0 v2.0
	fill_compare_draft
	git review walkthrough draft --build --compare -- "$DRAFT_ID"
	awk '{ printf "%s\r\n", $0 }' "$_draft" >"$_draft.crlf"
	mv "$_draft.crlf" "$_draft"
	run git review config --porcelain --compare -- v1.0 v2.0
	[ "$status" -eq 0 ]
	[[ "$output" == *$'draft-title\t'"$DRAFT_ID"$'\tv1.0 → v2.0'* ]]
	[[ "$output" != *$'offer\tdraft-update\t'* ]]
	run git review compare --draft -- "$DRAFT_ID"
	[ "$status" -eq 0 ]
	run git review walkthrough draft --local
	[ "$status" -ne 0 ]
	[[ "$output" == *'--compare cannot be combined'* ]]
	run git review walkthrough draft --build
	[ "$status" -eq 0 ]
	run git review save
	[ "$status" -eq 0 ]
	[ ! -e "$_draft" ]
	[ -f ".git/review-saved-walkthrough/$DRAFT_ID.md" ]
	run git review continue v2.0
	[ "$status" -eq 0 ]
	[ -f "$_draft" ]
	[ "$(git config branch.review/v2.0.reviewdraft)" = "$DRAFT_ID" ]
	[ "$(git config branch.review/v2.0.reviewmode)" = walk ]
}

@test "compare offers use exact base file set and author keys in that range only" {
	mkdir .review
	printf '# Walkthrough\n\n## 1. app.txt\n> key\nApp.\n' >.review/walkthrough.md
	git add .review/walkthrough.md
	git commit --quiet -m walkthrough
	git tag guided
	run git review config --porcelain --compare -- v1.0 guided
	[ "$status" -eq 0 ]
	[[ "$output" == *$'offer\tkeys\tavailable'* ]]
	# It annotates one of the two files, so it does not lead the comparison.
	[[ "$output" == *$'offer\twalk\tavailable\t1\t2'* ]]
	[[ "$output" == *$'offer\tdraft\tavailable'* ]]
	run git review config --porcelain --compare -- v2.0~1 guided
	[ "$status" -eq 0 ]
	[[ "$output" != *$'offer\tkeys\t'* ]]
	[[ "$output" != *$'offer\twalk\t'* ]]
	[[ "$output" == *$'offer\tdraft\tavailable'* ]]
	[ -z "$(git status --porcelain)" ]
	[ ! -e .git/review-walkthrough ]
}


@test "compare prepares an independent copy of an unfinished branch reading order" {
	git branch target v2.0
	mkdir -p .git/review-walkthrough
	printf '# Walkthrough\n\n## 1. app.txt\nMy existing why.\n\n## ?. more.txt\n<!-- why -->\n' >.git/review-walkthrough/target.md
	original="$(cat .git/review-walkthrough/target.md)"
	run git review config --porcelain --compare -- v1.0 target
	[ "$status" -eq 0 ]
	[[ "$output" == *$'offer\twalk\tavailable\t1\t2'* ]]
	[[ "$output" == *$'offer\tdraft\tavailable'* ]]
	run git review walkthrough draft --compare -- v1.0 target
	[ "$status" -eq 0 ]
	[ "$(cat .git/review-walkthrough/target.md)" = "$original" ]
	copied="$(find .git/review-walkthrough/compare -name '*.md')"
	[[ "$(cat "$copied")" == *'My existing why.'* ]]
	[[ "$(cat "$copied")" == *'## ?. more.txt'* ]]
	run git review config --porcelain --compare -- v1.0 target
	[ "$status" -eq 0 ]
	[[ "$output" == *$'offer\tdraft-resume\tavailable'* ]]
	[ -z "$(git status --porcelain)" ]
}


@test "compare does not offer a draft for an empty content difference" {
	git commit --quiet --allow-empty -m same-content
	git tag same-content
	run git review config --porcelain --compare -- v2.0 same-content
	[ "$status" -eq 0 ]
	[[ "$output" != *$'offer\tdraft'* ]]
	[[ "$output" == *$'offer\twhole\tavailable'* ]]
	[ ! -e .git/review-walkthrough ]
	[ -z "$(git status --porcelain)" ]
}
