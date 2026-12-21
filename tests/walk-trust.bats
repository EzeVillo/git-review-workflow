#!/usr/bin/env bats
#
# When a walkthrough leads a review: one that came with the base is not this
# PR's, one that annotates few of the files is not recommended, and --keys
# never hides the files nobody annotated.
#

setup() {
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	export PATH="$BATS_TEST_DIRNAME/../bin:$PATH"

	git config --global user.email t@example.com
	git config --global user.name tester
	git config --global init.defaultBranch develop
	git config --global core.autocrlf false

	ORIGIN="$TMP/origin.git"
	WORK="$TMP/work"
	git init --quiet --bare "$ORIGIN"
	git init --quiet "$WORK"
	cd "$WORK"
	git remote add origin "$ORIGIN"
	git config reviewworkflow.base develop

	for f in a b c d e; do printf '%s1\n' "$f" >"$f.txt"; done
	git add ./*.txt
	git commit --quiet -m base
	git branch -M develop

	# An earlier PR shipped with its walkthrough, which now lives in develop.
	printf 'a1\na2\n' >a.txt
	mkdir -p .review
	cat >.review/walkthrough.md <<'EOF'
# Walkthrough

## 1. a.txt
> key
why a, for the PR that already shipped
EOF
	git add a.txt .review/walkthrough.md
	git commit --quiet -m shipped
	git push --quiet -u origin develop

	# feature/next forks after that merge and touches a.txt again.
	git switch --quiet -c feature/next
	printf 'a1\na2\na3\n' >a.txt
	printf 'b1\nb2\n' >b.txt
	git add a.txt b.txt
	git commit --quiet -m next
	git push --quiet -u origin feature/next

	# feature/thin writes its own walkthrough, but it annotates one of five files.
	git switch --quiet -c feature/thin develop
	for f in a b c d e; do printf '%s1\nthin\n' "$f" >"$f.txt"; done
	cat >.review/walkthrough.md <<'EOF'
# Walkthrough

## 1. c.txt
> key
why c
EOF
	git add ./*.txt .review/walkthrough.md
	git commit --quiet -m thin
	git push --quiet -u origin feature/thin

	# feature/full annotates every file it changes.
	git switch --quiet -c feature/full develop
	printf 'b1\nfull\n' >b.txt
	printf 'c1\nfull\n' >c.txt
	cat >.review/walkthrough.md <<'EOF'
# Walkthrough

## 1. b.txt
why b

## 2. c.txt
why c
EOF
	git add b.txt c.txt .review/walkthrough.md
	git commit --quiet -m full
	git push --quiet -u origin feature/full

	git switch --quiet develop
}

teardown() {
	rm -rf "$TMP"
}

offer_rows() {
	printf '%s\n' "$output" | awk -F'\t' '$1=="offer"'
}

# -- the walkthrough came with the base --------------------------------------

@test "start ignores a walkthrough that came with the base and says so" {
	run git review start feature/next
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/next" ]
	[ "$(git config branch.review/feature/next.reviewmode || true)" != "walk" ]
	[ -z "$(git config branch.review/feature/next.reviewwalkcount || true)" ]
	[[ "$output" == *"note: the walkthrough in feature/next is the same where this range starts: it came with the PR that wrote it"* ]]
	[[ "$output" == *"the staged diff is the PR"* ]]
	[[ "$output" == *"note: to read feature/next in an order of your own: git review walkthrough draft feature/next (nothing gets committed)"* ]]
	# It has one, from another PR: saying it has none would contradict the note above.
	[[ "$output" != *"has no walkthrough"* ]]
	[[ "$output" != *"why a, for the PR that already shipped"* ]]
}

@test "config offers a draft and no walk for a walkthrough that came with the base" {
	run git review config --porcelain -- feature/next
	[ "$status" -eq 0 ]
	[ "$(offer_rows)" = "$(printf 'offer\tdraft\tavailable\noffer\tstep\tavailable\noffer\twhole\tavailable')" ]
}

@test "start --keys refuses a walkthrough that came with the base" {
	run git review start feature/next --keys
	[ "$status" -ne 0 ]
	[[ "$output" == *"--keys requires a walkthrough written for this PR; the one in feature/next came with the PR that wrote it"* ]]
	# The refusal gives the reason; the note would only say it twice.
	[[ "$output" != *"note: the walkthrough in feature/next"* ]]
	run git rev-parse --verify --quiet refs/heads/review/feature/next
	[ "$status" -ne 0 ]
}

@test "a walkthrough the PR edits after the merge is the PR's again" {
	git switch --quiet feature/next
	cat >.review/walkthrough.md <<'EOF'
# Walkthrough

## 1. a.txt
why a, now

## 2. b.txt
why b
EOF
	git add .review/walkthrough.md
	git commit --quiet -m own-walkthrough
	git push --quiet origin feature/next
	git switch --quiet develop
	run git review start feature/next
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/feature/next.reviewmode)" = "walk" ]
	[ "$(git config branch.review/feature/next.reviewwalkcount)" = "3" ]
	[[ "$output" != *"came with the PR that wrote it"* ]]
}

@test "a walkthrough written before --from is still the PR's" {
	first="$(git rev-parse origin/feature/full)"
	git switch --quiet feature/full
	printf 'b1\nfull\nlater\n' >b.txt
	printf 'd1\nlater\n' >d.txt
	git add b.txt d.txt
	git commit --quiet -m later
	git push --quiet origin feature/full
	git switch --quiet develop
	run git review start feature/full --from "$first"
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/feature/full.reviewmode)" = "walk" ]
	[[ "$output" != *"came with the PR that wrote it"* ]]
}

@test "compare ignores a walkthrough that is the same at both ends" {
	git tag v1 origin/develop
	git tag v2 origin/feature/next
	run git review compare v1 v2
	[ "$status" -eq 0 ]
	[ "$(git config "branch.$(git rev-parse --abbrev-ref HEAD).reviewmode" || true)" != "walk" ]
	[[ "$output" == *"note: the walkthrough in v2 is the same where this range starts"* ]]
}

# -- how much of the range the walkthrough annotates -------------------------

@test "a walkthrough that annotates every file is recommended with its coverage" {
	run git review config --porcelain -- feature/full
	[ "$status" -eq 0 ]
	[ "$(offer_rows)" = "$(printf 'offer\twalk\trecommended\t2\t2\noffer\tstep\tavailable\noffer\twhole\tavailable')" ]
}

@test "a walkthrough that annotates few files is available next to a draft" {
	run git review config --porcelain -- feature/thin
	[ "$status" -eq 0 ]
	[ "$(offer_rows)" = "$(printf 'offer\twalk\tavailable\t1\t5\noffer\tkeys\tavailable\noffer\tdraft\tavailable\noffer\tstep\tavailable\noffer\twhole\tavailable')" ]
}

@test "start --prepare offers the same for a thin walkthrough" {
	run git review start --prepare -- feature/thin
	[ "$status" -eq 0 ]
	[ "$(offer_rows)" = "$(printf 'offer\twalk\tavailable\t1\t5\noffer\tkeys\tavailable\noffer\tdraft\tavailable\noffer\tstep\tavailable\noffer\twhole\tavailable')" ]
}

@test "start walks a thin walkthrough and says how little it annotates" {
	run git review start feature/thin
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/feature/thin.reviewmode)" = "walk" ]
	[ "$(git config branch.review/feature/thin.reviewwalkcount)" = "6" ]
	[[ "$output" == *"note: feature/thin has a walkthrough, but it annotates only 1 of the 5 files in this range; to read them in an order of your own: git review walkthrough draft feature/thin (nothing gets committed)"* ]]
}

@test "the coverage note keeps its state and drops its command without advice" {
	GIT_REVIEW_ADVICE=0 run git review start feature/thin
	[ "$status" -eq 0 ]
	[[ "$output" == *"note: feature/thin has a walkthrough, but it annotates only 1 of the 5 files in this range"$'\n'* ]]
	[[ "$output" != *"walkthrough draft feature/thin"* ]]
}

@test "a walkthrough that annotates every file says nothing about coverage" {
	run git review start feature/full
	[ "$status" -eq 0 ]
	[[ "$output" != *"annotates only"* ]]
}

# -- keys never hide what nobody annotated -----------------------------------

@test "start --keys reads the keys and then every file the walkthrough does not cover" {
	run git review start feature/thin --keys
	[ "$status" -eq 0 ]
	[ "$(git config branch.review/feature/thin.reviewwalkkeys)" = "1" ]
	[ "$(git config branch.review/feature/thin.reviewwalkcount)" = "5" ]
	[[ "$output" == *"walkthrough keys-only: 1 key, then 4 file(s) it does not cover"* ]]
	run git review status --porcelain
	[ "$status" -eq 0 ]
	entries="$(printf '%s\n' "$output" | grep '^entry')"
	[ "$entries" = "$(printf 'entry\t1\tc.txt\t1\t1\nentry\t2\ta.txt\t0\t0\nentry\t3\tb.txt\t0\t0\nentry\t4\td.txt\t0\t0\nentry\t5\te.txt\t0\t0')" ]
	run git review status
	[ "$status" -eq 0 ]
	[[ "$output" == *"[1/5] on c.txt  (key)  (keys-only)"* ]]
}

@test "next under --keys reaches a file the walkthrough does not cover" {
	git review start feature/thin --keys >/dev/null
	run git review next
	[ "$status" -eq 0 ]
	run git review status
	[ "$status" -eq 0 ]
	[[ "$output" == *"[2/5] on a.txt  (uncovered)  (keys-only)"* ]]
}

@test "compare --keys reads the uncovered files after the keys too" {
	git tag base origin/develop
	git tag thin origin/feature/thin
	run git review compare base thin --keys
	[ "$status" -eq 0 ]
	[[ "$output" == *"read-only walkthrough keys-only: 1 key, then 4 file(s) it does not cover"* ]]
	[ "$(git config "branch.$(git rev-parse --abbrev-ref HEAD).reviewwalkcount")" = "5" ]
}
