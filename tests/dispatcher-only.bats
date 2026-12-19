#!/usr/bin/env bats
#
# git review <verb> is the whole public surface, so the only git-discoverable
# executable an installer may put on PATH is git-review (git-review.exe on
# Windows). Verbs are not standalone names. While the shell tree is still in
# the checkout, bin/ stays the dispatcher trio and the verbs directory stays
# non-empty: a stray git-* there would be a second subcommand.

VERBS="start compare walkthrough status list preview next prev finish save continue abort clean forget ui"

setup_file() {
	command -v go >/dev/null 2>&1 || return 0
	repo="$BATS_TEST_DIRNAME/.."
	out="$BATS_FILE_TMPDIR"
	stage="$out/stage"
	mkdir -p "$stage"
	(
		cd "$repo/cli"
		CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
			go build -trimpath -ldflags "-s -w" -o "$stage/git-review" .
	)
	cp "$repo/LICENSE" "$stage/LICENSE"
	tar -czf "$out/release.tar.gz" -C "$stage" LICENSE git-review
	asset="$out/release.tar.gz"
	if command -v sha256sum >/dev/null 2>&1; then
		hash=$(sha256sum "$asset" | awk '{print $1}')
	else
		hash=$(shasum -a 256 "$asset" | awk '{print $1}')
	fi
	printf '%s  %s\n' "$hash" "git-review_0.12.0_linux_amd64.tar.gz" >"$out/SHA256SUMS"
}

setup() {
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	REPO="$BATS_TEST_DIRNAME/.."
	export PREFIX="$TMP/bin"
}

teardown() {
	rm -rf "$TMP"
}

@test "dispatcher-only: a tracked shell tree is only the dispatcher trio" {
	[ -e "$REPO/bin/git-review-lib.sh" ] || skip "shell dispatcher has left the tree"
	bad=""
	for f in "$REPO"/bin/*; do
		name="$(basename "$f")"
		case "$name" in
		git-review | git-review-lib.sh | git-review-verbs) ;;
		*) bad="$bad $name" ;;
		esac
	done
	[ -z "$bad" ] || {
		echo "unexpected top-level bin/ entries:$bad"
		return 1
	}
}

@test "dispatcher-only: the verbs directory is non-empty (guards a vacuous pass)" {
	[ -d "$REPO/bin/git-review-verbs" ] || skip "verbs directory has left the tree"
	count=0
	for v in "$REPO"/bin/git-review-verbs/*; do
		[ -f "$v" ] && count=$((count + 1))
	done
	[ "$count" -ge 14 ]
}

@test "dispatcher-only: install.sh puts only the binary on PATH" {
	command -v go >/dev/null 2>&1 || skip "go is required to compile the CLI"
	run sh "$REPO/install.sh"
	[ "$status" -eq 0 ]
	for v in $VERBS; do
		[ ! -e "$PREFIX/$v" ] || {
			echo "install.sh leaked verb $v onto PATH"
			return 1
		}
	done
	[ ! -e "$PREFIX/git-review-lib.sh" ]
	[ ! -e "$PREFIX/git-review-verbs" ]
	found=0
	for f in "$PREFIX"/*; do
		[ -e "$f" ] || continue
		case "$(basename "$f")" in
		git-review | git-review.exe) found=$((found + 1)) ;;
		*)
			echo "install.sh left an unexpected entry: $(basename "$f")"
			return 1
			;;
		esac
	done
	[ "$found" -eq 1 ]
}

@test "dispatcher-only: web-install.sh puts only the binary on PATH" {
	[ -f "$BATS_FILE_TMPDIR/release.tar.gz" ] || skip "go is required to build the release fixture"
	export FAKE_TARBALL="$BATS_FILE_TMPDIR/release.tar.gz"
	export FAKE_SUMS="$BATS_FILE_TMPDIR/SHA256SUMS"
	MOCK_BIN="$TMP/mock-bin"
	mkdir -p "$MOCK_BIN"
	cat >"$MOCK_BIN/uname" <<'UNAMESTUB'
#!/bin/sh
case "$1" in
-s) printf 'Linux\n' ;;
-m) printf 'x86_64\n' ;;
*) exit 1 ;;
esac
UNAMESTUB
	chmod +x "$MOCK_BIN/uname"
	cat >"$MOCK_BIN/curl" <<'CURLSTUB'
#!/bin/sh
url=""
out=""
while [ $# -gt 0 ]; do
	case "$1" in
	-o) out=$2; shift 2 ;;
	-*) shift ;;
	*) url=$1; shift ;;
	esac
done
write_out() {
	if [ -n "$out" ]; then cat >"$out"; else cat; fi
}
case "$url" in
*/releases/latest) printf '%s\n' '{"tag_name":"v0.12.0"}' | write_out ;;
*/SHA256SUMS) write_out <"$FAKE_SUMS" ;;
*.tar.gz) write_out <"$FAKE_TARBALL" ;;
*) printf 'stub-curl: unhandled %s\n' "$url" >&2; exit 1 ;;
esac
CURLSTUB
	chmod +x "$MOCK_BIN/curl"
	run env PATH="$MOCK_BIN:$PATH" sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	for v in $VERBS; do
		[ ! -e "$PREFIX/$v" ] || {
			echo "web-install.sh leaked verb $v onto PATH"
			return 1
		}
	done
	[ ! -e "$PREFIX/git-review-lib.sh" ]
	[ ! -e "$PREFIX/git-review-verbs" ]
	found=0
	for f in "$PREFIX"/*; do
		[ -e "$f" ] || continue
		case "$(basename "$f")" in
		git-review | git-review.exe) found=$((found + 1)) ;;
		*)
			echo "web-install.sh left an unexpected entry: $(basename "$f")"
			return 1
			;;
		esac
	done
	[ "$found" -eq 1 ]
}
