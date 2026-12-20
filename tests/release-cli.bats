#!/usr/bin/env bats

# People pipe releases/latest/download/web-install.sh into a shell. A release
# without that file answers 404, and one with the script of another commit can
# ask for assets the release does not have.

setup() {
	REPO="$BATS_TEST_DIRNAME/.."
	WORKFLOW="$REPO/.github/workflows/release.yml"
}

# Execute the actual workflow shell block, including on Windows checkouts.
workflow_step() {
	awk -v step="      - name: $1" '
		{ sub(/\r$/, "") }
		$0 == step { found = 1; next }
		found && /^      - / { exit }
		found && /^        run: \|$/ { body = 1; next }
		body { sub(/^          /, ""); print }
	' "$WORKFLOW"
}

# Line of the first match after the release job starts.
release_job_line() {
	awk -v text="$1" '
		/^  release:/ { job = 1; next }
		job && /^  [a-z]/ { exit }
		job && index($0, text) { print NR; exit }
	' "$WORKFLOW"
}

@test "release-cli: the release gets the four web installers of the tagged tree" {
	work="$BATS_TEST_TMPDIR/tagged checkout"
	mkdir -p "$work/dist"
	printf 'archive\n' >"$work/dist/SHA256SUMS"
	for file in web-install.sh web-install.ps1 web-uninstall.sh web-uninstall.ps1; do
		cp "$REPO/$file" "$work/$file"
	done
	workflow_step "Add the web installers to the release assets" >"$BATS_TEST_TMPDIR/step.sh"
	[ -s "$BATS_TEST_TMPDIR/step.sh" ]

	cd "$work"
	run sh "$BATS_TEST_TMPDIR/step.sh"
	[ "$status" -eq 0 ]
	[ "$(ls dist | wc -l)" -eq 5 ]
	for file in web-install.sh web-install.ps1 web-uninstall.sh web-uninstall.ps1; do
		cmp "$REPO/$file" "dist/$file"
	done
}

@test "release-cli: the web installers are added before attesting and publishing" {
	check="$(release_job_line 'check-release-assets.sh dist')"
	add="$(release_job_line 'Add the web installers to the release assets')"
	attest="$(release_job_line 'attest-build-provenance')"
	publish="$(release_job_line 'gh release create "$GITHUB_REF_NAME" dist/*')"
	[ -n "$check" ]
	[ -n "$add" ]
	[ -n "$attest" ]
	[ -n "$publish" ]
	[ "$check" -lt "$add" ]
	[ "$add" -lt "$attest" ]
	[ "$attest" -lt "$publish" ]
}
