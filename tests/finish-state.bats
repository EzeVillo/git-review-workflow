#!/usr/bin/env bats
load helpers/legacy-step
#
# Tests for the `finish` porcelain record (contracts/finish-state.md): the two
# states a `git review finish` can leave unresolved once it starts a closure.
# `list --porcelain` sees both — a completed closure, whose edits sit on
# review-fixes/<src> (or the PR branch with --onto-source) while review/<src>
# keeps a pending undo point; and a closure stopped mid-conflict, seen from
# outside. The conflict seen from INSIDE the review (status --porcelain) has
# its own tests in tests/status-porcelain.bats, next to the rest of that
# verb's contract.

setup_file() { bats_require_minimum_version 1.13.0; }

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

	printf 'a1\n' >a.txt
	git add a.txt
	git commit --quiet -m base
	git branch -M develop
	git push --quiet -u origin develop

	git switch --quiet -c feature/x
	printf 'a1\na2\n' >a.txt
	git add a.txt
	git commit --quiet -m c1-touch-a
	git push --quiet -u origin feature/x

	git switch --quiet develop
}

teardown() {
	rm -rf "$TMP"
}

# ── list --porcelain: a completed closure is pending (T039) ─────────────────

@test "list --porcelain reports a completed closure as pending with onto 0" {
	git review start feature/x >/dev/null
	printf 'a1\na2\nFIX\n' >a.txt
	run git review finish
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "review-fixes/feature/x" ]

	run git review list --porcelain
	[ "$status" -eq 0 ]
	finish_line="$(printf '%s\n' "$output" | awk -F'\t' '$1 == "finish"')"
	[ "$finish_line" = "$(printf 'finish\treview/feature/x\tpending\t0')" ]
	# the branch reported is still review/<src>, not the finish destination
	branch_line="$(printf '%s\n' "$output" | awk -F'\t' '$1 == "branch"' | cut -f1-2)"
	[ "$branch_line" = "$(printf 'branch\treview/feature/x')" ]
}

@test "list --porcelain reports a completed --onto-source closure as pending with onto 1, branch still review/<src>" {
	git review start feature/x >/dev/null
	printf 'a1\na2\nFIX\n' >a.txt
	run git review finish --onto-source
	[ "$status" -eq 0 ]
	[ "$(git rev-parse --abbrev-ref HEAD)" = "feature/x" ]

	run git review list --porcelain
	[ "$status" -eq 0 ]
	finish_line="$(printf '%s\n' "$output" | awk -F'\t' '$1 == "finish"')"
	[ "$finish_line" = "$(printf 'finish\treview/feature/x\tpending\t1')" ]
	branch_line="$(printf '%s\n' "$output" | awk -F'\t' '$1 == "branch"' | cut -f1-2)"
	[ "$branch_line" = "$(printf 'branch\treview/feature/x')" ]
}

@test "list --porcelain emits no finish record without any closure pending" {
	git review start feature/x >/dev/null
	run git review list --porcelain
	[ "$status" -eq 0 ]
	n="$(printf '%s\n' "$output" | grep -c '^finish' || true)"
	[ "$n" -eq 0 ]
}

# ── list --porcelain: the conflict state, seen from outside (T039) ─────────


# ── the record disappears once the closure resolves (T040) ─────────────────


@test "the finish pending record leaves list --porcelain once --abort undoes the closure" {
	git review start feature/x >/dev/null
	printf 'a1\na2\nFIX\n' >a.txt
	run git review finish
	[ "$status" -eq 0 ]

	run git review finish --abort
	[ "$status" -eq 0 ]

	run git review list --porcelain
	[ "$status" -eq 0 ]
	n="$(printf '%s\n' "$output" | grep -c '^finish' || true)"
	[ "$n" -eq 0 ]
	[ -z "$(git config branch.review/feature/x.reviewundohead || true)" ]
}

# ── next/prev refuse a live finish undo on the review branch ────────────────


@test "next refuses after finish on a walk review and leaves walkstep alone" {
	git switch --quiet -c feature/walkfin
	printf 'a1\na2\n' >a.txt
	printf 'b1\nb2\n' >b.txt
	git add a.txt b.txt
	git commit --quiet -m walk-files
	mkdir -p .review
	cat >.review/walkthrough.md <<'EOF'
# Walkthrough

## 1. a.txt
why a

## 2. b.txt
why b
EOF
	git add .review/walkthrough.md
	git commit --quiet -m walkthrough
	git push --quiet -u origin feature/walkfin
	git switch --quiet develop

	git review start feature/walkfin >/dev/null
	[ "$(git config branch.review/feature/walkfin.reviewmode)" = "walk" ]
	printf 'FIX\n' >>a.txt
	run git review finish
	[ "$status" -eq 0 ]

	walk_before="$(git config branch.review/feature/walkfin.reviewwalkstep)"
	[ "$walk_before" = "1" ]

	git switch --quiet review/feature/walkfin
	run git review next
	[ "$status" -ne 0 ]
	[[ "$output" == *"a previous finish on review/feature/walkfin has not been resolved"* ]]
	[[ "$output" == *"git review finish --abort"* ]]

	[ "$(git config branch.review/feature/walkfin.reviewwalkstep)" = "$walk_before" ]
	[ -n "$(git config branch.review/feature/walkfin.reviewundohead || true)" ]
}

# ── additivity: no closure means the old output is untouched (T041) ────────

@test "status --porcelain and list --porcelain are unchanged when no closure is in progress" {
	tip="$(git rev-parse origin/feature/x)"
	run git review start feature/x
	[ "$status" -eq 0 ]

	run git review status --porcelain
	[ "$status" -eq 0 ]
	# No closure record; the additive context guard must also be usable.
	guard=$(printf '%s\n' "$output" | awk -F '\t' '$1 == "guard" {print $2}')
	[[ "$guard" =~ ^[0-9a-f]{40}$ ]]
	expected="$(printf 'state\treview/feature/x\tfeature/x\t%s\twhole\tnone\nentry\t1\ta.txt\nbase\tdevelop\ncapability\tsave-state\ncapability\tcomments-paths\nguard\t%s' "$tip" "$guard")"
	[ "$output" = "$expected" ]
	run git review --expect-state "$guard" status --porcelain
	[ "$status" -eq 0 ]
	[ "$output" = "$expected" ]

	git switch --quiet --discard-changes develop

	run git review list --porcelain
	[ "$status" -eq 0 ]
	expected_list="$(printf 'branch\treview/feature/x\t0\t0\t0\twhole')"
	[ "$output" = "$expected_list" ]
}
