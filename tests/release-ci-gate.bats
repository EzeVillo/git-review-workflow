#!/usr/bin/env bats

# A version uploaded to a store cannot be replaced. A release that does not
# look at CI publishes a commit whose tests failed or never finished.

setup_file() { bats_require_minimum_version 1.13.0; }

setup() {
	REPO="$BATS_TEST_DIRNAME/.."
	WORKFLOWS="$REPO/.github/workflows"
	SHA=0123456789abcdef0123456789abcdef01234567
	URL=https://github.com/example/repo/actions/runs/7
	export GITHUB_REPOSITORY=example/repo DEFAULT_BRANCH=main GITHUB_RUN_ID=42
	export GH_ARGS="$BATS_TEST_TMPDIR/gh-args"
	mkdir -p "$BATS_TEST_TMPDIR/bin"
	cat >"$BATS_TEST_TMPDIR/bin/gh" <<'SH'
#!/bin/sh
printf '%s\n' "$@" >"$GH_ARGS"
[ -z "${FAKE_RUN:-}" ] || printf '%s\n' "$FAKE_RUN"
exit "${FAKE_GH_STATUS:-0}"
SH
	chmod +x "$BATS_TEST_TMPDIR/bin/gh"
	export PATH="$BATS_TEST_TMPDIR/bin:$PATH"
}

check() {
	run --separate-stderr sh "$REPO/scripts/check-main-ci.sh" "$SHA"
}

# "<job> <needs>" for every job of a workflow; "-" when it needs nothing.
jobs_and_needs() {
	awk '
		{ sub(/\r$/, "") }
		/^jobs:/ { body = 1; next }
		body && /^  [a-z-]+:$/ {
			if (job) print job, needs
			job = $1; sub(/:$/, "", job); needs = "-"
		}
		body && /^    needs: / { sub(/^    needs: /, ""); needs = $0 }
		END { print job, needs }
	' "$1"
}

@test "release-ci-gate: a green run on main passes and is looked up by commit" {
	export FAKE_RUN="completed success $URL"
	check
	[ "$status" -eq 0 ]
	[ "$output" = "CI passed on main for $SHA: $URL" ]
	[ -z "$stderr" ]
	[ "$(sed -n 2p "$GH_ARGS")" = "repos/example/repo/actions/workflows/ci.yml/runs?branch=main&event=push&head_sha=$SHA&per_page=1" ]
}

@test "release-ci-gate: a run that did not succeed blocks the release" {
	for conclusion in failure cancelled timed_out skipped; do
		export FAKE_RUN="completed $conclusion $URL"
		check
		[ "$status" -eq 1 ]
		[ -z "$output" ]
		[ "${stderr_lines[0]}" = "error: CI on main did not pass for $SHA ($conclusion). Nothing was published." ]
		[[ "${stderr_lines[1]}" == *"$URL"*"gh run rerun 42 --failed" ]]
	done
}

@test "release-ci-gate: an unfinished run blocks the release" {
	for state in queued in_progress; do
		export FAKE_RUN="$state none $URL"
		check
		[ "$status" -eq 1 ]
		[ -z "$output" ]
		[ "${stderr_lines[0]}" = "error: CI on main has not finished for $SHA ($state). Nothing was published." ]
	done
}

@test "release-ci-gate: a commit without a run on main blocks the release" {
	export FAKE_RUN=
	check
	[ "$status" -eq 1 ]
	[ -z "$output" ]
	[ "${stderr_lines[0]}" = "error: CI never ran on main for $SHA. Nothing was published." ]
}

@test "release-ci-gate: a failed lookup blocks the release" {
	export FAKE_GH_STATUS=4 FAKE_RUN="completed success $URL"
	check
	[ "$status" -eq 4 ]
	[ -z "$output" ]
}

# The gate only protects what waits for it: one job without needs would publish
# while the check is still running.
@test "release-ci-gate: every job of every release workflow waits for the gate" {
	count=0
	for workflow in "$WORKFLOWS"/release*.yml; do
		count=$((count + 1))
		grep -Fqx '    uses: ./.github/workflows/require-main-ci.yml' "$workflow" || {
			echo "$workflow does not call the gate"
			return 1
		}
		roots="$(jobs_and_needs "$workflow" | awk '$2 == "-" { print $1 }')"
		[ "$roots" = "main-ci" ] || {
			echo "$workflow starts these jobs without the gate: $roots"
			return 1
		}
	done
	[ "$count" -eq 6 ]
	! grep -nE '^    if:.*(always|failure|cancelled)\(' "$WORKFLOWS"/release*.yml
}

@test "release-ci-gate: the gate checks the tagged commit" {
	grep -Fq 'run: sh scripts/check-main-ci.sh "$(git rev-parse HEAD)"' "$WORKFLOWS/require-main-ci.yml"
}

@test "release-ci-gate: CI runs on branches and pull requests but not on tags" {
	run awk '
		{ sub(/\r$/, "") }
		/^on:/ { body = 1 }
		body && /^#/ { exit }
		body && NF && !/^ *#/ { print }
	' "$WORKFLOWS/ci.yml"
	[ "$status" -eq 0 ]
	[ "$output" = 'on:
  push:
    branches: ["**"]
  pull_request:' ]
}
