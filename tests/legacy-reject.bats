#!/usr/bin/env bats
# Una review con reviewstep numérico es de git-review 0.10. Los verbos que
# la operarían la rechazan sin escribir. abort, clean y forget --saved la
# descartan.

setup() {
	bats_require_minimum_version 1.5.0
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	export PATH="$BATS_TEST_DIRNAME/../bin:$PATH"
	git config --global user.email t@example.com
	git config --global user.name tester
	git config --global core.autocrlf false
	git config --global init.defaultBranch main
	git init --quiet "$TMP/work"
	cd "$TMP/work"
	printf 'a\n' >a.txt
	git add a.txt
	git commit --quiet -m base
	git switch --quiet -c feature
	printf 'b\n' >a.txt
	git add a.txt
	git commit --quiet -m feature
	git switch --quiet main
	git config reviewworkflow.base main
	git review start --offline --step feature main
	git config branch.review/feature.reviewstep 1
}

teardown() {
	rm -rf "$TMP"
}

legacy_err="error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review abort"
saved_err="error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, or discard it with git review forget --saved"

@test "operating verbs reject a numeric reviewstep and write nothing" {
	before=$(git rev-parse HEAD)
	tree=$(git write-tree)
	for verb in status "status --porcelain" "status --why a.txt" next prev save "save --porcelain" finish preview "comments status"; do
		# shellcheck disable=SC2086
		run --separate-stderr git review $verb
		[ "$status" -eq 1 ]
		[ "$stderr" = "$legacy_err" ]
		[ -z "$output" ]
		[ "$(git rev-parse HEAD)" = "$before" ]
		[ "$(git write-tree)" = "$tree" ]
		[ "$(git config branch.review/feature.reviewstep)" = 1 ]
	done
}

@test "list still names a numeric review" {
	run git review list
	[ "$status" -eq 0 ]
	[[ "$output" == *"feature"* ]]
}

@test "abort discards a numeric review and leaves the rest of the repo" {
	git config branch.review/feature.reviewnote keep-me-not
	other=$(git rev-parse main)
	run --separate-stderr git review abort
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = main ]
	[ "$(git rev-parse main)" = "$other" ]
	run git show-ref --verify --quiet refs/heads/review/feature
	[ "$status" -ne 0 ]
	[ -z "$(git config --get-regexp '^branch\.review/feature\.' || true)" ]
}

@test "clean discards a numeric review" {
	git switch --quiet main
	run --separate-stderr git review clean feature
	[ "$status" -eq 0 ]
	run git show-ref --verify --quiet refs/heads/review/feature
	[ "$status" -ne 0 ]
	[ -z "$(git config --get-regexp '^branch\.review/feature\.' || true)" ]
}

@test "a saved numeric review is rejected and forget --saved discards it" {
	git branch review-saved/feature
	git config branch.review-saved/feature.reviewstep 1
	git config branch.review-saved/feature.reviewsource feature
	git switch --quiet review-saved/feature
	run --separate-stderr git review status
	[ "$status" -eq 1 ]
	[ "$stderr" = "$saved_err" ]
	git switch --quiet main
	run --separate-stderr git review forget --saved feature
	[ "$status" -eq 0 ]
	run git show-ref --verify --quiet refs/heads/review-saved/feature
	[ "$status" -ne 0 ]
	[ -z "$(git config --get-regexp '^branch\.review-saved/feature\.' || true)" ]
	run git show-ref --verify --quiet refs/heads/review/feature
	[ "$status" -eq 0 ]
}
