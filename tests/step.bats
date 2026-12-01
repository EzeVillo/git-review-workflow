#!/usr/bin/env bats
load helpers/legacy-step
#
# Tests for the commit-by-commit review mode (git review start --step + git review next).
# The PR has two commits: C1 touches a.txt, C2 touches b.txt.

setup() {
	bats_require_minimum_version 1.5.0
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	export PATH="$BATS_TEST_DIRNAME/../bin:$PATH"

	git config --global user.email t@example.com
	git config --global user.name tester
	git config --global core.autocrlf false
	git config --global init.defaultBranch develop

	ORIGIN="$TMP/origin.git"
	WORK="$TMP/work"
	git init --quiet --bare "$ORIGIN"
	git init --quiet "$WORK"
	cd "$WORK"
	git remote add origin "$ORIGIN"
	git config reviewworkflow.base develop

	printf 'a1\n' >a.txt
	printf 'b1\n' >b.txt
	git add a.txt b.txt
	git commit --quiet -m base
	git branch -M develop
	git push --quiet -u origin develop

	git switch --quiet -c feature/x
	printf 'a1\na2\n' >a.txt
	git add a.txt
	git commit --quiet -m c1-touch-a
	printf 'b1\nb2\n' >b.txt
	git add b.txt
	git commit --quiet -m c2-touch-b
	git push --quiet -u origin feature/x

	git switch --quiet develop
}

teardown() {
	rm -rf "$TMP"
}

@test "--step reads the first commit with the complete PR staged" {
	run git review start feature/x --step
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	[[ "$output" == *"[1/2]"* ]]
	[[ "$output" == *"c1-touch-a"* ]]
	# The complete PR is staged from the start.
	run git diff --cached --name-only
	[ "$output" = "$(printf 'a.txt\nb.txt')" ]
	run git diff --name-only
	[ -z "$output" ]
}

@test "--step prints the diffstat before the header so the header stays near the prompt" {
	run git review start feature/x --step
	[ "$status" -eq 0 ]
	# The diffstat summary must come before the [n/total] header: a long stat
	# scrolls off the top, the identifying header stays next to the prompt.
	stat_line="$(printf '%s\n' "$output" | grep -nE '[0-9]+ files? changed' | head -1 | cut -d: -f1)"
	hdr_line="$(printf '%s\n' "$output" | grep -nF '[1/2]' | head -1 | cut -d: -f1)"
	[ -n "$stat_line" ]
	[ -n "$hdr_line" ]
	[ "$stat_line" -lt "$hdr_line" ]
	# the subject still shows, just below the header
	[[ "$output" == *"c1-touch-a"* ]]
}

@test "review next moves the cursor and keeps edits in the full PR checkout" {
	git review start feature/x --step
	printf 'a1\na2\nFIXA\n' >a.txt
	before=$(git write-tree)
	head=$(git rev-parse HEAD)
	run git review next
	[ "$status" -eq 0 ]
	[[ "$output" == *"[2/2]"* ]]
	[[ "$output" == *"c2-touch-b"* ]]
	[ "$(tail -n 1 a.txt)" = FIXA ]
	[ "$(git write-tree)" = "$before" ]
	[ "$(git rev-parse HEAD)" = "$head" ]
	run --separate-stderr git review workspace checkout "$TMP/step2"
	[ "$status" -eq 1 ]
	[ "$stderr" = 'error: the full PR is already in this checkout' ]
	[ ! -e "$TMP/step2" ]
	[ "$(tail -n 1 b.txt)" = b2 ]
	[ "$(tail -n 1 a.txt)" = FIXA ]
}

@test "old reviews stay available for recovery but cannot navigate commits" {
	legacy_step_start feature/x --step
	git config --unset "branch.review/feature/x.reviewreadstep"
	legacy_review_step next
	printf 'step two correction\n' >>b.txt
	legacy_review_step prev
	printf 'step one correction\n' >>a.txt
	before_head=$(git rev-parse HEAD)
	before_index=$(git write-tree)
	before_bank=$(git for-each-ref --format='%(objectname) %(refname)' refs/review-edits/feature/x/)

	for verb in next prev; do
		run --separate-stderr git review "$verb" --porcelain
		[ "$status" -eq 1 ]
		[ "$output" = '' ]
		[ "$stderr" = 'error: commit navigation is unavailable for this older review; close it before starting a new review' ]
	done
	[ "$(git rev-parse HEAD)" = "$before_head" ]
	[ "$(git write-tree)" = "$before_index" ]
	[ "$(git config branch.review/feature/x.reviewstep)" = 1 ]
	[ -z "$(git config branch.review/feature/x.reviewreadstep || true)" ]
	[ "$(git for-each-ref --format='%(objectname) %(refname)' refs/review-edits/feature/x/)" = "$before_bank" ]
	[ "$(cat a.txt)" = $'a1\na2\nstep one correction' ]
	[ "$(cat b.txt)" = b1 ]

	run git review status
	[ "$status" -eq 0 ]
	[[ "$output" == *'older checkout format — finish or abort before starting a new review'* ]]
	git review save
	run git review continue feature/x
	[ "$status" -eq 0 ]
	[[ "$output" == *'This older review was restored for recovery.'* ]]
	run --separate-stderr git review next
	[ "$status" -eq 1 ]
	[[ "$stderr" == 'error: commit navigation is unavailable for this older review;'* ]]
	run git review finish
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review-fixes/feature/x ]
	[ "$(git show :a.txt)" = $'a1\na2\nstep one correction' ]
	[ "$(git show :b.txt)" = $'b1\nb2\nstep two correction' ]
}

@test "review next prints the diffstat before the header too" {
	git review start feature/x --step
	run git review next
	[ "$status" -eq 0 ]
	stat_line="$(printf '%s\n' "$output" | grep -nE '[0-9]+ files? changed' | head -1 | cut -d: -f1)"
	hdr_line="$(printf '%s\n' "$output" | grep -nF '[2/2]' | head -1 | cut -d: -f1)"
	[ -n "$stat_line" ]
	[ -n "$hdr_line" ]
	[ "$stat_line" -lt "$hdr_line" ]
	[[ "$output" == *"c2-touch-b"* ]]
}

@test "review next at the last commit reports the end" {
	git review start feature/x --step
	git review next
	run git review next
	[ "$status" -eq 0 ]
	[[ "$output" == *"no more commits"* ]]
}

@test "review finish extracts edits in one checkout while reading different commits" {
	git review start feature/x --step
	printf 'a1\na2\nFIXA\n' >a.txt
	git review next
	printf 'b1\nb2\nFIXB\n' >b.txt
	git review prev
	run git review finish
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	run git diff --cached
	[[ "$output" == *"+FIXA"* ]]
	[[ "$output" == *"+FIXB"* ]]
	# author lines belong to the tip, not to the extracted fixes
	[[ "$output" != *"+a2"* ]]
	[ "$(git show :b.txt | tail -n 1)" = FIXB ]
	[ -z "$(git for-each-ref refs/review-edits/feature/x/)" ]
}

@test "save and continue preserve the full step checkout and its reading position" {
	git review start feature/x --step
	tip=$(git rev-parse feature/x)
	printf 'FIXB\n' >>b.txt
	git review next
	run git review preview
	[ "$status" -eq 0 ]
	[[ "$output" == *'+FIXB'* ]]
	run git review save
	[ "$status" -eq 0 ]
	[ "$(git branch --show-current)" = develop ]
	[ -z "$(git for-each-ref refs/review-saved-edits/feature/x/)" ]
	run git review continue feature/x
	[ "$status" -eq 0 ]
	[[ "$output" == *'[2/2]'* ]]
	[ "$(git write-tree)" = "$(git rev-parse "$tip^{tree}")" ]
	[ "$(tail -n 1 b.txt)" = FIXB ]
	run git review finish
	[ "$status" -eq 0 ]
	[ "$(git diff --cached --name-only)" = b.txt ]
	[ "$(git show :b.txt | tail -n 1)" = FIXB ]
}

@test "review finish works even without advancing to the end" {
	git review start feature/x --step
	printf 'a1\na2\nFIXA\n' >a.txt
	run git review finish
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	run git diff --cached
	[[ "$output" == *"+FIXA"* ]]
	# Only the reviewer's edit is staged, not the rest of the PR tip as new content.
	[[ "$output" != *"+a2"* ]]
	run git rev-parse --verify --quiet refs/heads/review/feature/x
	[ "$status" -eq 0 ]
}

@test "review next requires step mode" {
	git review start feature/x
	run git review next
	[ "$status" -ne 0 ]
	[[ "$output" == *"not started with git review start --step"* ]]
}

@test "review clean removes banked edit refs" {
	legacy_step_start feature/x --step
	printf 'a1\na2\nFIXA\n' >a.txt
	git review finish
	run git for-each-ref refs/review-edits/feature/x/
	[ -n "$output" ]
	git commit -qm 'deliver correction'
	git switch --quiet develop
	git review clean feature/x
	run git for-each-ref refs/review-edits/feature/x/
	[ -z "$output" ]
}

@test "review next with no edits keeps the full PR staged and creates no bank" {
	git review start feature/x --step
	# advance without editing — the tree matches the commit so no ref should be created
	git review next
	run git for-each-ref refs/review-edits/feature/x/1
	[ -z "$output" ]
	# The reading cursor is on step 2 and the index still holds the PR.
	[ "$(git config branch.review/feature/x.reviewreadstep)" = 2 ]
	run git diff --cached --name-only
	[ "$output" = "$(printf 'a.txt\nb.txt')" ]
	run git diff --name-only
	[ -z "$output" ]
}

@test "review finish with no edits lands on empty review-fixes" {
	git review start feature/x --step
	tip="$(git rev-parse feature/x)"
	run git review finish
	[ "$status" -eq 0 ]
	[[ "$output" == *"no review changes"* ]]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	[ "$(git rev-parse HEAD)" = "$tip" ]
	run git diff --cached --quiet
	[ "$status" -eq 0 ]
	[ -n "$(git config branch.review/feature/x.reviewundohead || true)" ]
}

@test "--step on a single-commit PR stages its diff then ends" {
	git switch --quiet develop
	git switch --quiet -c feature/solo
	printf 'solo\n' >solo.txt
	git add solo.txt
	git commit --quiet -m solo-commit
	git push --quiet -u origin feature/solo
	git switch --quiet develop

	git review start feature/solo --step
	run git diff --cached --name-only
	[ "$output" = "solo.txt" ]
	run git diff --name-only
	[ -z "$output" ]
	run git review next
	[ "$status" -eq 0 ]
	[[ "$output" == *"no more commits"* ]]
}

@test "revisiting a legacy step workspace preserves its edits and allows reverting them" {
	legacy_step_start feature/x --step
	legacy_read_step 2
	folder=$(git review workspace checkout "$TMP/step2")
	printf 'b1\nb2\nEDIT\n' >"$folder/b.txt"
	legacy_read_step 1
	legacy_read_step 2
	[ "$(git review workspace checkout)" = "$folder" ]
	[ "$(tail -n 1 "$folder/b.txt")" = EDIT ]
	git -C "$folder" checkout -- b.txt
	git review finish
	[ -z "$(git diff --cached --name-only)" ]
}

@test "reverting a banked edit to clean does not resurrect it at finish" {
	git review start feature/x --step
	printf 'a1\na2\nEDIT\n' >a.txt
	git review next
	git review prev
	git checkout -- a.txt
	git review next
	git review finish
	run git diff --cached
	[[ "$output" != *"EDIT"* ]]
}

@test "--step --step is harmless (a duplicated flag)" {
	run git review start feature/x --step --step
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	[[ "$output" == *"[1/2]"* ]]
}

# ── non-ASCII paths ───────────────────────────────────────────────────────────

# Put a non-ASCII path in the PR as a third commit, and prove the hazard is live
# on this platform before asserting anything about it: under git's default
# core.quotePath such a path prints escaped and quoted ("src/caf\303\251.js").
# Where git does not quote it the name never round-tripped through the
# filesystem and there is nothing to exercise, so the test skips rather than
# passing vacuously. Same idiom (and the same octal-escaped, non-decomposable
# name, so this file stays ASCII for the byte-fragile bats on Windows CI) as the
# non-ASCII block in walkthrough.bats.
add_nonascii_commit() {
	git switch --quiet feature/x
	NONASCII="src/$(printf '\346\226\207\346\233\270').txt"
	mkdir -p src
	printf 'u\n' >"$NONASCII"
	git add "$NONASCII"
	git commit --quiet -m c3-touch-nonascii
	git push --quiet origin feature/x
	quoted="$(git -c core.quotePath=true show --stat --format='' HEAD | grep -c '"' || true)"
	[ "$quoted" -ge 1 ] || skip "this platform does not round-trip a non-ASCII path"
	git switch --quiet develop
}

@test "--step prints a non-ASCII path literally in the diffstat" {
	add_nonascii_commit
	git review start feature/x --step
	git review next
	run git review next
	[ "$status" -eq 0 ]
	[[ "$output" == *"[3/3]"* ]]
	# The diffstat is what tells the reviewer which files this step touches: an
	# octal-escaped, quoted path there is unreadable and unpasteable.
	[[ "$output" == *"$NONASCII"* ]]
	[[ "$output" != *'\346'* ]]
	# and the step really is the non-ASCII commit
	run git review status --porcelain
	[ "$status" -eq 0 ]
	[[ "$output" == *"$(printf 'file\t1\t%s' "$NONASCII")"* ]]
	[ "$(git show ":$NONASCII")" = u ]
}
