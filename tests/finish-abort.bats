#!/usr/bin/env bats
#
# Tests for git review finish --abort — undo the last finish and drop back onto
# review/<branch> exactly where editing left off, the way git merge --abort backs
# out a merge.
#
# Same fixture as preview.bats: feature/x has four commits on top of develop —
# A touches a.txt, B b.txt, C c.txt, D d.txt — which gives enough commits to bank
# edits across steps.

setup() {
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
	printf 'c\n' >c.txt
	git add c.txt
	git commit --quiet -m c3-touch-c
	printf 'd\n' >d.txt
	git add d.txt
	git commit --quiet -m c4-touch-d
	git push --quiet -u origin feature/x

	git switch --quiet develop
}

teardown() {
	rm -rf "$TMP"
}

# ── whole-PR mode ─────────────────────────────────────────────────────────────

@test "abort (whole) returns to the review with edits live and the PR still staged" {
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]

	run git review finish --abort
	[ "$status" -eq 0 ]
	[[ "$output" == *"back on review/feature/x"* ]]
	# back on the review branch, edit live in the working tree, PR still staged
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	run git diff
	[[ "$output" == *"WHOLEFIX"* ]]
	run git diff --cached --name-only
	[[ "$output" == *"a.txt"* ]]
	# the branch finish created is gone, and the undo record is cleared
	run git rev-parse --verify --quiet refs/heads/review-fixes/feature/x
	[ "$status" -ne 0 ]
	[ -z "$(git config branch.review/feature/x.reviewundohead || true)" ]
}

@test "abort (whole) lets you keep editing and finish again" {
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	git review finish --abort
	# refine the edit, then finish for real
	printf 'a1\na2\nWHOLEFIX2\n' >a.txt
	run git review finish
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	run git diff --cached
	[[ "$output" == *"+WHOLEFIX2"* ]]
	[[ "$output" != *"+B"* ]]
}

@test "abort (whole) restores a brand-new untracked file edit" {
	git review start feature/x develop
	printf 'brand new\n' >newfile.txt
	git review finish
	git review finish --abort
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	# the file is back, untracked again as it was before finishing
	[ -f newfile.txt ]
	run git status --porcelain newfile.txt
	[[ "$output" == "?? newfile.txt" ]]
}

@test "finish refuses pre-existing review-fixes without recording undo" {
	# Seed a fixes branch with real content; finish must refuse before undo so a
	# later --abort cannot delete that pre-existing work.
	git branch review-fixes/feature/x develop
	git update-ref refs/heads/review-fixes/feature/x "$(
		git commit-tree "$(git rev-parse develop^{tree})" -m 'preexisting fixes'
	)"
	pre="$(git rev-parse review-fixes/feature/x)"
	git review start feature/x develop
	printf 'a1\na2\nEDIT\n' >a.txt
	run git review finish
	[ "$status" -ne 0 ]
	[[ "$output" == *"already exists"* ]]
	# No undo point: abort would have nothing to restore and must not be required.
	[ -z "$(git config branch.review/feature/x.reviewundohead || true)" ]
	# Pre-existing branch untouched.
	[ "$(git rev-parse review-fixes/feature/x)" = "$pre" ]
	run git review finish --abort
	[ "$status" -ne 0 ]
	[[ "$output" == *"no finish to abort"* ]]
	[ "$(git rev-parse review-fixes/feature/x)" = "$pre" ]
}

@test "abort after a successful finish deletes the review-fixes it created" {
	git review start feature/x develop
	printf 'a1\na2\nEDIT\n' >a.txt
	git review finish
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	run git review finish --abort
	[ "$status" -eq 0 ]
	run git rev-parse --verify --quiet refs/heads/review-fixes/feature/x
	[ "$status" -ne 0 ]
}

# ── step mode ─────────────────────────────────────────────────────────────────


# ── --onto-source ─────────────────────────────────────────────────────────────

@test "abort (--onto-source) returns to the review branch" {
	git review start feature/x develop
	printf 'a1\na2\nONTOFIX\n' >a.txt
	git review finish --onto-source
	[ "$(git rev-parse --abbrev-ref HEAD)" = "feature/x" ]

	run git review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	run git diff
	[[ "$output" == *"ONTOFIX"* ]]
}

# ── guard: --abort never silently discards finish-branch work ──────────────────
#
# A finish leaves your edits on review-fixes/<branch> (or, with --onto-source, the
# PR branch). If you change that branch afterwards, --abort must refuse rather than
# throw the work away, with --force as the explicit escape. The guard is
# mode-agnostic: review-fixes is produced the same way in whole and step.

@test "abort (whole) refuses when review-fixes was edited, --force discards it" {
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	# refine the finish branch's working tree after the finish
	printf 'a1\na2\nWHOLEFIX\nREFINED\n' >a.txt

	# plain --abort is refused and changes NOTHING: still on review-fixes, the
	# refinement intact, the finish branch and undo record untouched
	run git review finish --abort
	[ "$status" -ne 0 ]
	[[ "$output" == *"has changes since the finish"* ]]
	[[ "$output" == *"--force"* ]]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	run cat a.txt
	[[ "$output" == *"REFINED"* ]]
	run git rev-parse --verify --quiet refs/heads/review-fixes/feature/x
	[ "$status" -eq 0 ]
	[ -n "$(git config branch.review/feature/x.reviewundohead || true)" ]

	# --force tears it down: back on the review, finish branch gone, undo cleared
	run git review finish --abort --force
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	run git rev-parse --verify --quiet refs/heads/review-fixes/feature/x
	[ "$status" -ne 0 ]
	[ -z "$(git config branch.review/feature/x.reviewundohead || true)" ]
	[ -z "$(git config branch.review/feature/x.reviewundoouthead || true)" ]
}

@test "abort (whole) refuses when review-fixes has a new commit, --force discards it" {
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	# commit the staged edits on the finish branch — real work that abort would
	# otherwise turn into a dangling commit
	git commit -q -m "my review commit"

	run git review finish --abort
	[ "$status" -ne 0 ]
	[[ "$output" == *"has changes since the finish"* ]]
	# nothing lost: the commit is still on review-fixes
	[ "$(git log -1 --format=%s review-fixes/feature/x)" = "my review commit" ]

	run git review finish --abort --force
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	run git rev-parse --verify --quiet refs/heads/review-fixes/feature/x
	[ "$status" -ne 0 ]
}

@test "abort (whole) does not false-positive: an untouched finish aborts cleanly" {
	# No false positive: recording the exit state must not make a clean,
	# unmodified finish look diverged.
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	# do not touch the finish branch at all
	run git review finish --abort
	[ "$status" -eq 0 ]
	[[ "$output" != *"has changes since the finish"* ]]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	run git diff
	[[ "$output" == *"WHOLEFIX"* ]]
}

@test "abort --force on an untouched finish still works (force is harmless)" {
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	run git review finish --abort --force
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	run git diff
	[[ "$output" == *"WHOLEFIX"* ]]
}


@test "abort (--onto-source) refuses when the PR branch was edited, --force discards it" {
	git review start feature/x develop
	printf 'a1\na2\nONTOFIX\n' >a.txt
	git review finish --onto-source
	[ "$(git rev-parse --abbrev-ref HEAD)" = "feature/x" ]
	printf 'a1\na2\nONTOFIX\nONTO-REFINED\n' >a.txt

	run git review finish --abort
	[ "$status" -ne 0 ]
	[[ "$output" == *"has changes since the finish"* ]]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "feature/x" ]
	run cat a.txt
	[[ "$output" == *"ONTO-REFINED"* ]]

	run git review finish --abort --force
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	run git diff
	[[ "$output" == *"ONTOFIX"* ]]
	[[ "$output" != *"ONTO-REFINED"* ]]
}

@test "abort --force (--onto-source) discards a new commit on the PR branch, resetting it to the tip" {
	# The PR branch feature/x already existed, so finish staged onto it without
	# committing. A commit made on it afterwards is real work the guard protects;
	# --force must discard it and leave feature/x back at the reviewed tip, with no
	# dangling commit on the branch.
	git review start feature/x develop
	printf 'a1\na2\nONTOFIX\n' >a.txt
	git review finish --onto-source
	[ "$(git rev-parse --abbrev-ref HEAD)" = "feature/x" ]
	tip="$(git rev-parse feature/x)"   # finish staged without committing: still at tip
	git commit -q -am "my onto-source commit"
	[ "$(git rev-parse feature/x)" != "$tip" ]

	# guard refuses and the commit survives untouched
	run git review finish --abort
	[ "$status" -ne 0 ]
	[[ "$output" == *"has changes since the finish"* ]]
	[ "$(git log -1 --format=%s feature/x)" = "my onto-source commit" ]

	# --force discards it: back on the review, feature/x reset to the reviewed tip
	run git review finish --abort --force
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	[ "$(git rev-parse feature/x)" = "$tip" ]
	[ "$(git log -1 --format=%s feature/x)" != "my onto-source commit" ]
}


@test "abort from the review branch still catches a new commit on review-fixes" {
	# If you switch back to review/<branch> by hand before aborting, the working
	# tree is the review's, not the finish branch's — so the guard falls back to
	# the committed-divergence check, which still catches a commit on review-fixes.
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	git commit -q -m "my review commit"
	git switch -q review/feature/x
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]

	run git review finish --abort
	[ "$status" -ne 0 ]
	[[ "$output" == *"has changes since the finish"* ]]
	# the commit on review-fixes is untouched
	[ "$(git log -1 --format=%s review-fixes/feature/x)" = "my review commit" ]

	run git review finish --abort --force
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	run git rev-parse --verify --quiet refs/heads/review-fixes/feature/x
	[ "$status" -ne 0 ]
}


@test "finish warns that --abort will not discard edits without --force" {
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	run git review finish
	[ "$status" -eq 0 ]
	[[ "$output" == *"git review finish --abort refuses to discard them without --force"* ]]
}


@test "--force without --abort is rejected" {
	git review start feature/x develop
	run git review finish --force
	[ "$status" -ne 0 ]
	[[ "$output" == *"only applies to --abort"* ]]
}

# ── guards / cleanup ──────────────────────────────────────────────────────────

@test "abort with no prior finish fails" {
	git review start feature/x develop
	run git review finish --abort
	[ "$status" -ne 0 ]
	[[ "$output" == *"no finish to abort"* ]]
}

@test "abort from another branch undoes the only pending finish" {
	# After finish HEAD is on review-fixes/*; walking away to develop is the
	# sandbox / everyday case. --abort must still find the undo (not invent
	# review/develop).
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	# Staged edits on review-fixes block a plain switch; discard like the sandbox.
	git switch --quiet --discard-changes develop 2>/dev/null || {
		git reset --quiet --hard
		git clean --quiet -fd
		git switch --quiet develop
	}
	git reset --quiet --hard
	git clean --quiet -fd
	[ "$(git rev-parse --abbrev-ref HEAD)" = "develop" ]

	run git review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	[ -z "$(git rev-parse --verify --quiet refs/heads/review-fixes/feature/x || true)" ]
	[ -z "$(git config branch.review/feature/x.reviewundohead || true)" ]
	run git diff HEAD
	[[ "$output" == *"WHOLEFIX"* ]]
}

@test "abort from another branch prefers the completed finish when a conflict undo also exists" {
	# Sandbox shape: one pending (outhead set) + one mid-conflict (no outhead).
	# From develop, abort the completed one without requiring a switch.
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	git switch --quiet --discard-changes develop 2>/dev/null || {
		git reset --quiet --hard
		git clean --quiet -fd
		git switch --quiet develop
	}
	git reset --quiet --hard
	git clean --quiet -fd
	[ "$(git rev-parse --abbrev-ref HEAD)" = "develop" ]
	[ -n "$(git config branch.review/feature/x.reviewundohead || true)" ]
	[ -n "$(git config branch.review/feature/x.reviewundoouthead || true)" ]

	# Second undo without outhead (list would report finish conflict): same keys
	# list uses, enough for the scan to see two undos.
	git branch review/feature/z develop
	git config branch.review/feature/z.reviewsource feature/z
	git config branch.review/feature/z.reviewmode whole
	git config branch.review/feature/z.reviewundohead "$(git rev-parse develop)"
	git config branch.review/feature/z.reviewresume conflict
	git update-ref refs/review-undo/feature/z/index "$(git commit-tree "$(git rev-parse develop^{tree})" -m z-idx)"
	git update-ref refs/review-undo/feature/z/worktree "$(git commit-tree "$(git rev-parse develop^{tree})" -m z-wt)"

	run git review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review/feature/x" ]
	[ -z "$(git config branch.review/feature/x.reviewundohead || true)" ]
	[ -n "$(git config branch.review/feature/z.reviewundohead || true)" ]
}

@test "a second abort fails: there is no longer a finish to undo" {
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	git review finish --abort
	# the undo record is consumed; aborting again has nothing to act on
	run git review finish --abort
	[ "$status" -ne 0 ]
	[[ "$output" == *"no finish to abort"* ]]
}

@test "abort rejects being combined with other options" {
	run git review finish --abort --resume
	[ "$status" -ne 0 ]
	[[ "$output" == *"takes no other options"* ]]
	run git review finish --abort --onto-source
	[ "$status" -ne 0 ]
	[[ "$output" == *"takes no other options"* ]]
}


@test "review clean removes a finish undo point left unaborted" {
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	# undo record is in place after a finish that was not aborted
	[ -n "$(git config branch.review/feature/x.reviewundohead || true)" ]
	git switch --quiet --discard-changes develop
	git review clean feature/x
	[ -z "$(git config branch.review/feature/x.reviewundohead || true)" ]
	run git for-each-ref refs/review-undo/feature/x/
	[ -z "$output" ]
}

@test "abort fails clearly when the undo snapshot refs were deleted by hand" {
	# The undo snapshot (pre-finish index and working tree) lives only in
	# refs/review-undo/<branch>/. If those refs are removed while the config undo
	# record survives, abort cannot restore the review — it must say so plainly and
	# touch nothing, not die with an opaque "Needed a single revision" or mutate the
	# tree part-way through.
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	# delete the snapshot refs by hand, leaving the config undo record behind
	for ref in $(git for-each-ref --format='%(refname)' refs/review-undo/feature/x/); do
		git update-ref -d "$ref"
	done
	[ -n "$(git config branch.review/feature/x.reviewundohead || true)" ]
	headbefore="$(git rev-parse HEAD)"

	run git review finish --abort
	[ "$status" -ne 0 ]
	[[ "$output" == *"undo snapshot for review/feature/x is gone"* ]]
	[[ "$output" == *"git review clean feature/x"* ]]
	# no opaque git plumbing error leaked through
	[[ "$output" != *"Needed a single revision"* ]]
	# nothing was mutated: still on the finish branch, HEAD and the edit untouched
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]
	[ "$(git rev-parse HEAD)" = "$headbefore" ]
	run cat a.txt
	[[ "$output" == *"WHOLEFIX"* ]]

	# the documented recovery path actually clears the stale record
	git switch --quiet --discard-changes develop
	git review clean feature/x
	[ -z "$(git config branch.review/feature/x.reviewundohead || true)" ]
}

@test "step finish warns the same way" {
	git review start feature/x --step
	printf 'a1\na2\nFIXA\n' >a.txt
	run git review finish
	[ "$status" -eq 0 ]
	[[ "$output" == *"git review finish --abort refuses to discard them without --force"* ]]
}

@test "--onto-source --resume with nothing in progress reports nothing to resume" {
	# --resume alongside --onto-source is a valid combo, but with no conflict in
	# progress there is nothing to pick up.
	git review start feature/x --step
	run git review finish --onto-source --resume
	[ "$status" -ne 0 ]
	[[ "$output" == *"nothing to resume"* ]]
}

# ── work on another branch ────────────────────────────────────────────────────

@test "abort from another branch refuses to discard the changes made there" {
	bats_require_minimum_version 1.5.0
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	git switch --quiet --discard-changes develop
	printf 'work in progress\n' >b.txt
	printf 'mine\n' >c.txt

	run --separate-stderr git review finish --abort
	[ "$status" -eq 1 ]
	[[ "$stderr" == "error: develop has changes that aborting the finish would discard:"* ]]
	[[ "$stderr" == *$'\n  b.txt\n'* ]]
	[ "$(git symbolic-ref --short HEAD)" = develop ]
	[ "$(cat b.txt)" = 'work in progress' ]
	[ "$(cat c.txt)" = mine ]
	git show-ref --verify --quiet refs/heads/review-fixes/feature/x

	git stash push --quiet --include-untracked
	run --separate-stderr git review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review/feature/x ]
	[ "$(tail -n 1 a.txt)" = WHOLEFIX ]
	[ "$(git show 'stash@{0}:b.txt')" = 'work in progress' ]
}

@test "abort from another branch accepts the corrections of the finish carried there" {
	bats_require_minimum_version 1.5.0
	git review start feature/x develop
	printf 'new file\n' >extra.txt
	git review finish
	git switch --quiet develop
	[ "$(git diff --cached --name-only)" = extra.txt ]

	run --separate-stderr git review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review/feature/x ]
	[ "$(cat extra.txt)" = 'new file' ]
}

@test "abort --force from another branch discards its changes but not its untracked files" {
	bats_require_minimum_version 1.5.0
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	git commit --quiet -m fixes
	git switch --quiet develop
	printf 'work in progress\n' >b.txt
	printf 'mine\n' >c.txt

	run --separate-stderr git review finish --abort --force
	[ "$status" -eq 1 ]
	[[ "$stderr" == *"the review has its own version of these untracked files:"*$'\n  c.txt\n'* ]]
	[ "$(git symbolic-ref --short HEAD)" = develop ]
	[ "$(cat b.txt)" = 'work in progress' ]
	[ "$(cat c.txt)" = mine ]
	rm c.txt

	run --separate-stderr git review finish --abort --force
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review/feature/x ]
	[ "$(tail -n 1 a.txt)" = WHOLEFIX ]
	[ "$(cat c.txt)" = c ]
}

@test "abort from another branch keeps an ignored file that the review would overwrite" {
	bats_require_minimum_version 1.5.0
	git review start feature/x develop
	printf 'a1\na2\nWHOLEFIX\n' >a.txt
	git review finish
	git switch --quiet --discard-changes develop
	printf 'c.txt\n' >>.git/info/exclude
	printf 'private build output\n' >c.txt

	for force in '' --force; do
		run --separate-stderr git review finish --abort ${force:+"$force"}
		[ "$status" -eq 1 ]
		[[ "$stderr" == *c.txt* ]]
		[ "$(git symbolic-ref --short HEAD)" = develop ]
		[ "$(cat c.txt)" = 'private build output' ]
		git show-ref --verify --quiet refs/heads/review-fixes/feature/x
	done
	mv c.txt "$TMP/c.txt"
	run --separate-stderr git review finish --abort --force
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review/feature/x ]
	[ "$(tail -n 1 a.txt)" = WHOLEFIX ]
}

# ── the branch of the PR that finish creates ──────────────────────────────────

# Someone pushes a commit to the PR while it is being reviewed.
push_meanwhile() {
	tip=$(git config branch.review/feature/x.reviewtip)
	pushed=$(git commit-tree "$tip^{tree}" -p "$tip" -m meanwhile)
	git push --quiet origin "$pushed:refs/heads/feature/x"
	[ "$(git rev-parse refs/remotes/origin/feature/x)" = "$pushed" ]
}

@test "finish gives the PR branch it creates its upstream and tells what was not reviewed" {
	git branch --quiet -D feature/x
	git review start feature/x
	push_meanwhile
	printf 'fix\n' >>a.txt
	run git review finish --onto-source
	[ "$status" -eq 0 ]
	[[ "$output" == *"note: origin/feature/x has 1 commit that this review did not cover"* ]]
	[[ "$output" == *"note: commit your edits before you switch branches"* ]]
	[ "$(git branch --show-current)" = feature/x ]
	[ "$(git rev-parse HEAD)" = "$tip" ]
	[ "$(git diff --cached --name-only)" = a.txt ]
	[ "$(git rev-parse --symbolic-full-name '@{upstream}')" = refs/remotes/origin/feature/x ]
	[ "$(git rev-list --count 'HEAD..@{upstream}')" = 1 ]

	run git review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git branch --show-current)" = review/feature/x ]
	[ "$(tail -n 1 a.txt)" = fix ]
	run git rev-parse --verify --quiet refs/heads/feature/x
	[ "$status" -ne 0 ]
	run git config --get-regexp '^branch\.feature/x\.'
	[ "$status" -eq 1 ]
}

@test "finish onto a separate branch tells what was not reviewed and sets no upstream" {
	git review start feature/x
	push_meanwhile
	run git review finish
	[ "$status" -eq 0 ]
	[[ "$output" == *"note: origin/feature/x has 1 commit that this review did not cover"* ]]
	[[ "$output" != *"before you switch branches"* ]]
	[ "$(git branch --show-current)" = review-fixes/feature/x ]
	run git config branch.review-fixes/feature/x.merge
	[ "$status" -eq 1 ]
}

@test "finish creates the PR branch without upstream when nothing tracks it" {
	git branch --quiet -D feature/x
	git update-ref -d refs/remotes/origin/feature/x
	git review start feature/x
	printf 'fix\n' >>a.txt
	run git review finish --onto-source
	[ "$status" -eq 0 ]
	[[ "$output" != *"did not cover"* ]]
	[ "$(git branch --show-current)" = feature/x ]
	[ "$(git diff --cached --name-only)" = a.txt ]
	run git config branch.feature/x.merge
	[ "$status" -eq 1 ]
}

@test "finish keeps the upstream of a PR branch that already existed" {
	git branch --quiet --set-upstream-to=origin/develop feature/x
	git review start feature/x
	run git review finish --onto-source
	[ "$status" -eq 0 ]
	[[ "$output" != *"did not cover"* ]]
	[ "$(git config branch.feature/x.merge)" = refs/heads/develop ]
}

@test "an isolated finish gives the PR branch it creates its upstream" {
	git branch --quiet -D feature/x
	git review start --isolated feature/x
	checkout=$(git config branch.review/feature/x.reviewworkspacepath)
	cd "$checkout"
	printf 'fix\n' >>a.txt
	run git review finish --onto-source
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --symbolic-full-name 'feature/x@{upstream}')" = refs/remotes/origin/feature/x ]
}

@test "finish in a new checkout warns that this one stays on the review" {
	bats_require_minimum_version 1.5.0
	git review start feature/x
	run --separate-stderr git review finish --workspace "$TMP/out"
	[ "$status" -eq 0 ]
	[ "$(cd "$output" && pwd -P)" = "$(cd "$TMP/out" && pwd -P)" ]
	[[ "$stderr" == *"note: this checkout is still on review/feature/x"* ]]
	[ "$(git branch --show-current)" = review/feature/x ]

	run git review clean --keep-fixes feature/x
	[ "$status" -eq 0 ]
	[ "$(git branch --show-current)" = develop ]
	[ -z "$(git status --porcelain)" ]
}
