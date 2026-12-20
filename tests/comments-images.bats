#!/usr/bin/env bats
load helpers/comments
setup_file() { bats_require_minimum_version 1.13.0; }
setup() {
	comments_setup
	# Only the signature matters to the CLI: the rest of the bytes tell the
	# images apart.
	printf '\211PNG\r\n\032\nred pixel' >"$COMMENTS_TMP/red.png"
	printf '\211PNG\r\n\032\nblue pixel' >"$COMMENTS_TMP/blue.png"
	printf '\377\330\377\340photo' >"$COMMENTS_TMP/photo.jpeg"
	printf 'GIF89aanimation' >"$COMMENTS_TMP/clip.gif"
	printf 'RIFF\000\000\000\000WEBPVP8 frame' >"$COMMENTS_TMP/frame.webp"
	printf '<svg xmlns="http://www.w3.org/2000/svg"/>' >"$COMMENTS_TMP/vector.svg"
	printf 'plain text' >"$COMMENTS_TMP/notes.png"
}
teardown() { comments_teardown; }

# The name that the CLI gives an image: the SHA-256 of its bytes.
image_name() {
	printf '%s.%s' "$(sha256sum "$1" | cut -d ' ' -f 1)" "$2"
}

@test "comments add --attach stores each image next to the document and shows it after the text" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document local --text 'See both captures.' \
		--attach "$COMMENTS_TMP/red.png" --attach "$COMMENTS_TMP/blue.png"
	[ "$status" -eq 0 ]
	[ "$stderr" = '' ]
	comments_refresh_paths
	local red blue dir
	red=$(image_name "$COMMENTS_TMP/red.png" png)
	blue=$(image_name "$COMMENTS_TMP/blue.png" png)
	dir=$(dirname "$COMMENTS_LOCAL")
	cmp "$COMMENTS_TMP/red.png" "$dir/assets/$red"
	cmp "$COMMENTS_TMP/blue.png" "$dir/assets/$blue"
	printf 'See both captures.\n\n![red](assets/%s)\n\n![blue](assets/%s)\n' "$red" "$blue" >"$COMMENTS_TMP/expected-body"
	tail -n 5 "$COMMENTS_LOCAL" >"$COMMENTS_TMP/body"
	cmp "$COMMENTS_TMP/expected-body" "$COMMENTS_TMP/body"
}

@test "comments add --attach takes an image without text, and the same image twice once" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document shared --text '' \
		--attach "$COMMENTS_TMP/red.png" --attach "$COMMENTS_TMP/red.png"
	[ "$status" -eq 0 ]
	comments_refresh_paths
	local red
	red=$(image_name "$COMMENTS_TMP/red.png" png)
	[ "$(tail -n 1 "$COMMENTS_SHARED")" = "![red](assets/$red)" ]
	[ "$(grep -c 'assets/' "$COMMENTS_SHARED")" -eq 1 ]
	[ "$(ls "$(dirname "$COMMENTS_SHARED")/assets")" = "$red" ]
}

@test "comments add --attach recognizes PNG JPEG GIF and WebP by their bytes" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document local --text 'Formats.' \
		--attach "$COMMENTS_TMP/photo.jpeg" --attach "$COMMENTS_TMP/clip.gif" --attach "$COMMENTS_TMP/frame.webp"
	[ "$status" -eq 0 ]
	comments_refresh_paths
	grep -qF "![photo](assets/$(image_name "$COMMENTS_TMP/photo.jpeg" jpg))" "$COMMENTS_LOCAL"
	grep -qF "![clip](assets/$(image_name "$COMMENTS_TMP/clip.gif" gif))" "$COMMENTS_LOCAL"
	grep -qF "![frame](assets/$(image_name "$COMMENTS_TMP/frame.webp" webp))" "$COMMENTS_LOCAL"
}

@test "comments add --attach refuses what is not an image before writing anything" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document local --text 'Kept.'
	[ "$status" -eq 0 ]
	comments_refresh_paths
	cp "$COMMENTS_LOCAL" "$COMMENTS_TMP/before"
	local file
	for file in notes.png vector.svg missing.png; do
		run --separate-stderr git review comments add --document local --text 'Refused.' \
			--attach "$COMMENTS_TMP/red.png" --attach "$COMMENTS_TMP/$file"
		[ "$status" -eq 1 ]
		[[ "$stderr" == *"$file"* ]]
		cmp "$COMMENTS_TMP/before" "$COMMENTS_LOCAL"
		[ ! -e "$(dirname "$COMMENTS_LOCAL")/assets" ]
	done
	head -c 5242881 /dev/zero >"$COMMENTS_TMP/huge.png"
	printf '\211PNG\r\n\032\n' | dd of="$COMMENTS_TMP/huge.png" conv=notrunc status=none
	run --separate-stderr git review comments add --document local --text 'Too big.' --attach "$COMMENTS_TMP/huge.png"
	[ "$status" -eq 1 ]
	[[ "$stderr" == *'larger than 5 MiB'* ]]
	cmp "$COMMENTS_TMP/before" "$COMMENTS_LOCAL"
	run --separate-stderr git review comments add --document local --text 'Empty.' --attach ''
	[ "$status" -ne 0 ]
	[[ "$stderr" == *'--attach requires a nonempty value'* ]]
}

@test "comments add --attach keeps the text of the image name out of the Markdown syntax" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	odd="$COMMENTS_TMP/a](b) [c.png"
	cp "$COMMENTS_TMP/red.png" "$odd"
	# Git Bash leaves a path with a bracket unconverted, so the Windows binary
	# would get /tmp/... as is.
	if command -v cygpath >/dev/null 2>&1; then odd="$(cygpath -m "$odd")"; fi
	run --separate-stderr git review comments add --document local --text 'Odd name.' --attach "$odd"
	[ "$status" -eq 0 ]
	comments_refresh_paths
	[ "$(tail -n 1 "$COMMENTS_LOCAL")" = "![a b c](assets/$(image_name "$COMMENTS_TMP/red.png" png))" ]
}

@test "finish stages the images that Shared shows, and only those" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document local --text 'Private capture.' --attach "$COMMENTS_TMP/blue.png"
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document shared --text 'Shared capture.' --attach "$COMMENTS_TMP/red.png"
	[ "$status" -eq 0 ]
	local red
	red=$(image_name "$COMMENTS_TMP/red.png" png)
	run --separate-stderr git review finish
	[ "$status" -eq 0 ]
	[ "$(git diff --cached --name-only)" = ".review/assets/$red"$'\n.review/comments.md' ]
	cmp "$COMMENTS_TMP/red.png" ".review/assets/$red"
	git show ":.review/assets/$red" >"$COMMENTS_TMP/staged-red"
	cmp "$COMMENTS_TMP/red.png" "$COMMENTS_TMP/staged-red"
	grep -qF "![red](assets/$red)" .review/comments.md
}

@test "finish --abort takes the delivered images back with the Shared" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document shared --text 'Shared capture.' --attach "$COMMENTS_TMP/red.png"
	[ "$status" -eq 0 ]
	run --separate-stderr git review finish
	[ "$status" -eq 0 ]
	run --separate-stderr git review finish --abort
	[ "$status" -eq 0 ]
	[ "$(git symbolic-ref --short HEAD)" = review/feature/comments ]
	[ ! -e .review/assets ]
	[ -z "$(git ls-files -- .review/assets)" ]
	comments_refresh_paths
	cmp "$COMMENTS_TMP/red.png" "$(dirname "$COMMENTS_SHARED")/assets/$(image_name "$COMMENTS_TMP/red.png" png)"
}

@test "finish --workspace puts the images in the tree it hands over" {
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document shared --text 'Shared capture.' --attach "$COMMENTS_TMP/red.png"
	[ "$status" -eq 0 ]
	local red
	red=$(image_name "$COMMENTS_TMP/red.png" png)
	run --separate-stderr git review finish --workspace "$COMMENTS_TMP/out"
	[ "$status" -eq 0 ]
	cmp "$COMMENTS_TMP/red.png" "$COMMENTS_TMP/out/.review/assets/$red"
	[ "$(git -C "$COMMENTS_TMP/out" ls-files -- .review/assets)" = ".review/assets/$red" ]
}

@test "a review of a branch whose Shared shows images brings them to the session" {
	local red
	red=$(image_name "$COMMENTS_TMP/red.png" png)
	git switch --quiet feature/comments
	mkdir -p .review/assets
	cp "$COMMENTS_TMP/red.png" ".review/assets/$red"
	printf '# Comments\n\n## 1. General\n\nAuthor capture.\n\n![red](assets/%s)\n' "$red" >.review/comments.md
	git add .review
	git commit --quiet -m 'author comments'
	git switch --quiet main
	run --separate-stderr comments_start whole
	[ "$status" -eq 0 ]
	comments_refresh_paths
	grep -qF "![red](assets/$red)" "$COMMENTS_SHARED"
	cmp "$COMMENTS_TMP/red.png" "$(dirname "$COMMENTS_SHARED")/assets/$red"
}

@test "a closed comparison keeps the images of its notes in the result" {
	run --separate-stderr comments_start compare
	[ "$status" -eq 0 ]
	run --separate-stderr git review comments add --document local --text 'Compare capture.' --attach "$COMMENTS_TMP/red.png"
	[ "$status" -eq 0 ]
	run --separate-stderr git review abort
	[ "$status" -eq 0 ]
	local red found
	red=$(image_name "$COMMENTS_TMP/red.png" png)
	found=$(find "$(git rev-parse --absolute-git-dir)/review-comments/results" -path "*/assets/$red" | head -n 1)
	[ -n "$found" ]
	cmp "$COMMENTS_TMP/red.png" "$found"
	grep -qF "![red](assets/$red)" "$(dirname "$(dirname "$found")")/local.md"
}
