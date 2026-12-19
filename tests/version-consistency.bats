#!/usr/bin/env bats
#
# A release bumps the version in several places at once. The files that ship
# *inside* the tarball (VERSION, bin/git-review, package.json) must be bumped in
# the tagged commit. Homebrew keeps its published version until the release
# workflow has artifacts to pin.

setup() {
	REPO="$BATS_TEST_DIRNAME/.."
	VERSION="$(cat "$REPO/VERSION")"
}

@test "version: VERSION file is a bare semver with no trailing junk" {
	[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
}

@test "version: cli/version.go matches the VERSION file" {
	embedded="$(sed -nE 's#^const cliVersion = "([^"]*)"#\1#p' "$REPO/cli/version.go")"
	[ "$embedded" = "$VERSION" ]
}

# bump-version.sh no longer rewrites the shell dispatcher. If that file is still
# tracked and still has a VERSION= line, a bump that forgets it has to fail here
# until the shell tree is deleted.
@test "version: a shell VERSION= line still in bin/git-review matches VERSION" {
	[ -f "$REPO/bin/git-review" ] || skip "shell dispatcher is gone"
	embedded="$(sed -nE 's#^VERSION="([^"]*)".*#\1#p' "$REPO/bin/git-review")"
	[ -n "$embedded" ] || skip "bin/git-review has no VERSION= line"
	[ "$embedded" = "$VERSION" ]
}

@test "version: CLI bump stamps shipped files and leaves Homebrew pinned" {
	work="$BATS_TEST_TMPDIR/bump-cli"
	mkdir -p "$work/cli" "$work/Formula" "$work/bin"
	cp "$REPO/bump-version.sh" "$REPO/VERSION" "$REPO/package.json" "$work/"
	cp "$REPO/cli/version.go" "$work/cli/"
	cp "$REPO/Formula/git-review-workflow.rb" "$work/Formula/"
	if [ -f "$REPO/bin/git-review" ]; then
		cp "$REPO/bin/git-review" "$work/bin/"
	fi

	run sh "$work/bump-version.sh" 9.8.7
	[ "$status" -eq 0 ]
	[ "$(cat "$work/VERSION")" = "9.8.7" ]
	[ "$(sed -nE 's#^const cliVersion = "([^"]*)"#\1#p' "$work/cli/version.go")" = "9.8.7" ]
	[ "$(sed -nE 's#^  "version": "([^"]*)".*#\1#p' "$work/package.json")" = "9.8.7" ]
	cmp "$REPO/Formula/git-review-workflow.rb" "$work/Formula/git-review-workflow.rb"
	if [ -f "$REPO/bin/git-review" ]; then
		cmp "$REPO/bin/git-review" "$work/bin/git-review"
	fi
}

@test "version: package.json matches the VERSION file" {
	# The npm package publishes whatever version package.json carries, so it must
	# agree with the VERSION file shipped alongside it in the tagged commit.
	pinned="$(sed -nE 's#^  "version": "([^"]*)".*#\1#p' "$REPO/package.json")"
	[ "$pinned" = "$VERSION" ]
}

@test "version: README does not hardcode a version number" {
	# The README points at the VERSION file instead of repeating the number,
	# so it can never go stale. Guard against the old hardcoded form coming back.
	! grep -qE '\*\*Version:\*\* +`[0-9]' "$REPO/README.md"
}

# --- VS Code extension (versioned independently of the CLI) -----------------
#
# package.json is what vsce publishes; package-lock.json repeats the package's
# own version at the root and under packages[""]. Both are stamped by
# vscode-extension/bump-version.sh.

vscode_ext_version() {
	sed -nE 's#^  "version": "([^"]*)".*#\1#p' "$REPO/vscode-extension/package.json"
}

@test "version: vscode-extension package.json is a bare semver" {
	v="$(vscode_ext_version)"
	[[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
}

@test "version: vscode-extension package-lock matches package.json" {
	pkg="$(vscode_ext_version)"
	# Both own-version fields follow a "name": "git-review-workflow" line
	# (root + packages[""]); dependency versions must not be in this list.
	# shellcheck disable=SC2016 # awk program is single-quoted on purpose
	got="$(awk '
		/"name": "git-review-workflow"/ { stamp = 1; next }
		stamp && /"version":/ {
			sub(/.*"version": "/, "")
			sub(/".*/, "")
			print
			stamp = 0
		}
	' "$REPO/vscode-extension/package-lock.json")"
	count="$(printf '%s\n' "$got" | grep -c .)"
	[ "$count" -eq 2 ] || { echo "expected 2 package-lock own-versions, got $count: $got"; false; }
	while IFS= read -r line; do
		[ "$line" = "$pkg" ] || { echo "package-lock version $line != package.json $pkg"; false; }
	done <<EOF
$got
EOF
}

# --- JetBrains IDE plugin (versioned independently of the CLI) --------------
#
# pluginVersion in gradle.properties is the sole source of truth; Gradle patches
# plugin.xml at build time. Stamped by jetbrains-plugin/bump-version.sh.

@test "version: jetbrains-plugin pluginVersion is a bare semver" {
	v="$(sed -nE 's#^pluginVersion = (.*)#\1#p' "$REPO/jetbrains-plugin/gradle.properties")"
	[[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
}

# --- Visual Studio extension (versioned independently of the CLI) -----------
#
# <Version> in GitReview.VS.csproj is stamped by visualstudio-extension/bump-version.sh.

@test "version: visualstudio-extension csproj Version is a bare semver" {
	v="$(sed -nE 's#.*<Version>([0-9]+\.[0-9]+\.[0-9]+)</Version>.*#\1#p' "$REPO/visualstudio-extension/src/GitReview.VS/GitReview.VS.csproj" | head -n1)"
	[[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
}

@test "version: visualstudio-extension vsixmanifest matches csproj Version" {
	pkg="$(sed -nE 's#.*<Version>([0-9]+\.[0-9]+\.[0-9]+)</Version>.*#\1#p' "$REPO/visualstudio-extension/src/GitReview.VS/GitReview.VS.csproj" | head -n1)"
	# Anchored to <Identity>: the root <PackageManifest Version="2.0.0"> is the
	# schema version and comes first, so an unanchored match never sees ours.
	man="$(sed -nE 's#.*<Identity [^>]*Version="([0-9]+\.[0-9]+\.[0-9]+)".*#\1#p' "$REPO/visualstudio-extension/src/GitReview.VS/source.extension.vsixmanifest" | head -n1)"
	[ "$man" = "$pkg" ]
}

@test "version: visualstudio-extension Directory.Build.props matches csproj Version" {
	# bump-version.sh stamps all three sites at once; nothing else reads this one,
	# so a partial bump would sit here unnoticed until someone trusted the number.
	pkg="$(sed -nE 's#.*<Version>([0-9]+\.[0-9]+\.[0-9]+)</Version>.*#\1#p' "$REPO/visualstudio-extension/src/GitReview.VS/GitReview.VS.csproj" | head -n1)"
	props="$(sed -nE 's#.*<GitReviewClientVersion>([0-9]+\.[0-9]+\.[0-9]+)</GitReviewClientVersion>.*#\1#p' "$REPO/visualstudio-extension/Directory.Build.props" | head -n1)"
	[ -n "$props" ]
	[ "$props" = "$pkg" ]
}

# --- Terminal TUI (versioned independently of the CLI) ----------------------

tui_version() {
	sed -nE 's#^const TUIVersion = "([^"]*)"#\1#p' "$REPO/tui/internal/domain/version.go"
}

@test "version: tui version.go is a bare semver" {
	v="$(tui_version)"
	[[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || {
		echo "tui/internal/domain/version.go has no bare-semver TUIVersion: $v"
		false
	}
}

@test "version: tui has no package.json" {
	packages="$(find "$REPO/tui" -name package.json -type f -print)"
	[ -z "$packages" ] || {
		echo "tui must not gain a package.json: $packages"
		false
	}
}

@test "version: tui bump stamps version.go and leaves Homebrew pinned" {
	work="$BATS_TEST_TMPDIR/bump-tui"
	mkdir -p "$work/tui/internal/domain" "$work/Formula"
	cp "$REPO/tui/bump-version.sh" "$work/tui/bump-version.sh"
	cp "$REPO/tui/internal/domain/version.go" "$work/tui/internal/domain/version.go"
	cp "$REPO/Formula/git-review-ui.rb" "$work/Formula/git-review-ui.rb"

	run sh "$work/tui/bump-version.sh" 9.8.7
	[ "$status" -eq 0 ]
	[ "$(sed -nE 's#^const TUIVersion = "([^"]*)"#\1#p' "$work/tui/internal/domain/version.go")" = "9.8.7" ]
	cmp "$REPO/Formula/git-review-ui.rb" "$work/Formula/git-review-ui.rb"
}

# --- Client CHANGELOGs name the version being shipped -----------------------
#
# Each client's CHANGELOG top section is what its store publishes (the JetBrains
# descriptor renders it into <change-notes>). A version bumped without its heading
# publishes the previous cycle's notes, or none, and only the store shows it.

@test "version: each client CHANGELOG has a heading for its own version" {
	vscode="$(sed -nE 's#^  "version": "([^"]*)".*#\1#p' "$REPO/vscode-extension/package.json")"
	jb="$(sed -nE 's#^pluginVersion = (.*)#\1#p' "$REPO/jetbrains-plugin/gradle.properties")"
	vs="$(sed -nE 's#.*<Version>([0-9]+\.[0-9]+\.[0-9]+)</Version>.*#\1#p' "$REPO/visualstudio-extension/src/GitReview.VS/GitReview.VS.csproj" | head -n1)"

	grep -qF "## [$vscode]" "$REPO/vscode-extension/CHANGELOG.md" ||
		{ echo "vscode-extension/CHANGELOG.md has no '## [$vscode]' heading"; false; }
	grep -qF "## [$jb]" "$REPO/jetbrains-plugin/CHANGELOG.md" ||
		{ echo "jetbrains-plugin/CHANGELOG.md has no '## [$jb]' heading"; false; }
	grep -qF "## [$vs]" "$REPO/visualstudio-extension/CHANGELOG.md" ||
		{ echo "visualstudio-extension/CHANGELOG.md has no '## [$vs]' heading"; false; }
}

@test "version: no client CHANGELOG still carries an Unreleased section" {
	# A release cut with notes left under Unreleased publishes an empty section:
	# the JetBrains descriptor looks up the version heading first and only falls
	# back to Unreleased, so the mistake is invisible until the Marketplace shows it.
	for f in \
		"$REPO/vscode-extension/CHANGELOG.md" \
		"$REPO/jetbrains-plugin/CHANGELOG.md" \
		"$REPO/visualstudio-extension/CHANGELOG.md"; do
		! grep -qE '^## \[Unreleased\]' "$f" || { echo "$f still has an Unreleased section"; false; }
	done
}
