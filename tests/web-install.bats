#!/usr/bin/env bats
#
# web-install.sh downloads one release binary, checks SHA-256, and installs
# only that file. curl is stubbed. The fixture is a real linux/amd64 archive
# built once per file, because the checkout's bin/ is still the shell CLI.

setup_file() {
	command -v go >/dev/null 2>&1 || return 0
	repo="$BATS_TEST_DIRNAME/.."
	out="$BATS_FILE_TMPDIR"
	(
		cd "$repo/cli"
		CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
			go build -trimpath -ldflags "-s -w" -o "$out/git-review" .
	)
	stage="$out/stage"
	mkdir -p "$stage"
	cp "$out/git-review" "$stage/git-review"
	cp "$repo/LICENSE" "$stage/LICENSE"
	tar -czf "$out/git-review_0.12.0_linux_amd64.tar.gz" -C "$stage" LICENSE git-review
	asset="$out/git-review_0.12.0_linux_amd64.tar.gz"
	if command -v sha256sum >/dev/null 2>&1; then
		hash=$(sha256sum "$asset" | awk '{print $1}')
	else
		hash=$(shasum -a 256 "$asset" | awk '{print $1}')
	fi
	printf '%s  %s\n' "$hash" "git-review_0.12.0_linux_amd64.tar.gz" >"$out/SHA256SUMS"
}

setup() {
	[ -f "$BATS_FILE_TMPDIR/git-review_0.12.0_linux_amd64.tar.gz" ] ||
		skip "go is required to build the release fixture"
	HOST_OS=$(uname -s)
	HOST_ARCH=$(uname -m)
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	export PREFIX="$TMP/bin"
	REPO="$BATS_TEST_DIRNAME/.."
	export FAKE_TARBALL="$BATS_FILE_TMPDIR/git-review_0.12.0_linux_amd64.tar.gz"
	# Per test: the mismatch cases rewrite this file, and setup_file's copy is shared.
	cp "$BATS_FILE_TMPDIR/SHA256SUMS" "$TMP/SHA256SUMS"
	export FAKE_SUMS="$TMP/SHA256SUMS"
	export FAKE_CALL_LOG="$TMP/curl-calls.log"
	: >"$FAKE_CALL_LOG"

	TUI_DIR="$TMP/tui-asset"
	mkdir -p "$TUI_DIR"
	cat >"$TUI_DIR/git-review-ui" <<'TUISTUB'
#!/bin/sh
printf 'tui-probe\n'
TUISTUB
	chmod +x "$TUI_DIR/git-review-ui"
	export FAKE_TUI_ASSET="$TMP/git-review-ui_0.1.0_linux_amd64.tar.gz"
	tar -czf "$FAKE_TUI_ASSET" -C "$TUI_DIR" git-review-ui
	export FAKE_TUI_SUMS="$TMP/tui-SHA256SUMS"
	if command -v sha256sum >/dev/null 2>&1; then
		tui_hash=$(sha256sum "$FAKE_TUI_ASSET" | awk '{print $1}')
	else
		tui_hash=$(shasum -a 256 "$FAKE_TUI_ASSET" | awk '{print $1}')
	fi
	printf '%s  %s\n' "$tui_hash" "git-review-ui_0.1.0_linux_amd64.tar.gz" >"$FAKE_TUI_SUMS"

	MOCK_BIN="$TMP/mock-bin"
	mkdir -p "$MOCK_BIN"
	export MOCK_BIN
	# The fixture is linux/amd64. Pin uname so the installer selects that asset
	# on every host. -s and -m are separate calls.
	cat >"$MOCK_BIN/uname" <<'UNAMESTUB'
#!/bin/sh
case "$1" in
-s) printf 'Linux\n' ;;
-m) printf 'x86_64\n' ;;
*) exit 1 ;;
esac
UNAMESTUB
	chmod +x "$MOCK_BIN/uname"
	_write_default_curl
	export PATH="$MOCK_BIN:$PATH"
}

teardown() {
	rm -rf "$TMP"
}

# Honor curl -o. The installer writes the checksum and the archive that way;
# a stub that only prints to stdout would leave those files empty.
_write_default_curl() {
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
printf '%s\n' "$url" >>"$FAKE_CALL_LOG"
write_out() {
	if [ -n "$out" ]; then
		cat >"$out"
	else
		cat
	fi
}
case "$url" in
*/releases/latest)
	printf '%s\n' '{"tag_name":"v0.12.0"}' | write_out
	;;
*/releases\?per_page=100*)
	printf '%s\n' '[{"tag_name":"tui-v0.1.0"},{"tag_name":"v0.12.0"}]' | write_out
	;;
*/releases/download/tui-v0.1.0/SHA256SUMS)
	write_out <"$FAKE_TUI_SUMS"
	;;
*/releases/download/tui-v0.1.0/git-review-ui_0.1.0_linux_amd64.tar.gz)
	write_out <"$FAKE_TUI_ASSET"
	;;
*/releases/download/v0.12.0/SHA256SUMS)
	write_out <"$FAKE_SUMS"
	;;
*/releases/download/v0.12.0/git-review_0.12.0_linux_amd64.tar.gz)
	write_out <"$FAKE_TARBALL"
	;;
*)
	printf 'stub-curl: unhandled %s\n' "$url" >&2
	exit 1
	;;
esac
CURLSTUB
	chmod +x "$MOCK_BIN/curl"
}

# Historical tags download that tag's installer. The stub records REF and UI.
_write_hist_script() {
	cat >"$TMP/hist-install.sh" <<'EOF'
#!/bin/sh
set -eu
if [ "${GRW_HIST_FAIL:-}" = 1 ]; then
	exit 1
fi
mkdir -p "$PREFIX"
{
	printf 'REF=%s\n' "${REF:-}"
	printf 'UI=%s\n' "${GIT_REVIEW_WITH_UI:-}"
} >"$PREFIX/hist-ref"
printf 'historical %s\n' "${REF:-}" >"$PREFIX/marker"
printf '#!/bin/sh\nshell\n' >"$PREFIX/.src"
cp "$PREFIX/.src" "$PREFIX/git-review"
rm "$PREFIX/.src"
EOF
	export FAKE_HIST="$TMP/hist-install.sh"
}

_write_hist_curl() {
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
printf '%s\n' "$url" >>"$FAKE_CALL_LOG"
write_out() {
	if [ -n "$out" ]; then
		cat >"$out"
	else
		cat
	fi
}
case "$url" in
*/releases/latest)
	printf '%s\n' "${FAKE_LATEST_JSON:-{\"tag_name\":\"v0.11.0\"}}" | write_out
	;;
*/web-install.sh)
	if [ "${FAKE_HIST_MISSING:-}" = 1 ]; then
		echo "stub-curl: historical download failed" >&2
		exit 1
	fi
	write_out <"$FAKE_HIST"
	;;
*)
	printf 'stub-curl: unhandled %s\n' "$url" >&2
	exit 1
	;;
esac
CURLSTUB
	chmod +x "$MOCK_BIN/curl"
}

_uname_stub() {
	os=$1
	arch=$2
	cat >"$MOCK_BIN/uname" <<EOF
#!/bin/sh
case "\$1" in
-s) printf '%s\n' "$os" ;;
-m) printf '%s\n' "$arch" ;;
*) exit 1 ;;
esac
EOF
	chmod +x "$MOCK_BIN/uname"
}

# Git Bash reads the executable bit from the contents, and the fixture is a
# linux/amd64 binary: on Windows only its presence can be checked.
_installed() {
	case "$HOST_OS" in
	MINGW* | MSYS* | CYGWIN*) [ -f "$PREFIX/$1" ] ;;
	*) [ -x "$PREFIX/$1" ] ;;
	esac
}

@test "web-install.sh installs only the binary into PREFIX" {
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	_installed git-review
	[ ! -e "$PREFIX/git-review-lib.sh" ]
	[ ! -e "$PREFIX/git-review-verbs" ]
	[ ! -e "$PREFIX/git-review-ui" ]
	cmp "$BATS_FILE_TMPDIR/git-review" "$PREFIX/git-review"
}

@test "web-install.sh: REF env var skips the releases/latest API call" {
	run env REF=v0.12.0 sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	_installed git-review
	! grep -q "releases/latest" "$FAKE_CALL_LOG"
}

@test "web-install.sh delegates v0.11.0 to that tag's installer" {
	_write_hist_script
	_write_hist_curl
	run env REF=v0.11.0 sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	[ "$(cat "$PREFIX/marker")" = "historical v0.11.0" ]
	grep -q 'REF=v0.11.0' "$PREFIX/hist-ref"
	grep -q '/v0.11.0/web-install.sh' "$FAKE_CALL_LOG"
	! grep -q "SHA256SUMS" "$FAKE_CALL_LOG"
}

@test "web-install.sh delegates when latest is v0.11.0" {
	_write_hist_script
	_write_hist_curl
	export FAKE_LATEST_JSON='{"tag_name":"v0.11.0"}'
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	[ "$(cat "$PREFIX/marker")" = "historical v0.11.0" ]
	grep -q 'releases/latest' "$FAKE_CALL_LOG"
	! grep -q "SHA256SUMS" "$FAKE_CALL_LOG"
}

@test "web-install.sh delegates v0.10.0" {
	_write_hist_script
	_write_hist_curl
	run env REF=v0.10.0 sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	grep -q '/v0.10.0/web-install.sh' "$FAKE_CALL_LOG"
	[ "$(cat "$PREFIX/marker")" = "historical v0.10.0" ]
}

@test "web-install.sh passes GIT_REVIEW_WITH_UI to the old installer" {
	_write_hist_script
	_write_hist_curl
	run env REF=v0.11.0 GIT_REVIEW_WITH_UI=1 sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	grep -q 'UI=1' "$PREFIX/hist-ref"
}

@test "web-install.sh installs nothing when the old installer cannot be downloaded" {
	_write_hist_script
	_write_hist_curl
	export FAKE_HIST_MISSING=1
	mkdir -p "$PREFIX"
	printf 'keep\n' >"$PREFIX/git-review"
	run env REF=v0.11.0 sh "$REPO/web-install.sh"
	[ "$status" -eq 1 ]
	[ "$(cat "$PREFIX/git-review")" = "keep" ]
	! grep -q "SHA256SUMS" "$FAKE_CALL_LOG"
}

@test "web-install.sh on Windows removes git-review.exe only after the old installer succeeds" {
	_write_hist_script
	_write_hist_curl
	_uname_stub MINGW64_NT-10.0 x86_64
	mkdir -p "$PREFIX"
	printf 'exe\n' >"$PREFIX/git-review.exe"
	run env REF=v0.11.0 sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	[ "$(cat "$PREFIX/marker")" = "historical v0.11.0" ]
	[ "$(tail -n 1 "$PREFIX/git-review")" = shell ]
	[ -z "$(find "$PREFIX" -name '*.exe*')" ]
}

@test "web-install.sh on Windows keeps git-review.exe when the old installer fails" {
	_write_hist_script
	_write_hist_curl
	_uname_stub MINGW64_NT-10.0 x86_64
	mkdir -p "$PREFIX"
	printf 'exe\n' >"$PREFIX/git-review.exe"
	run env REF=v0.11.0 GRW_HIST_FAIL=1 sh "$REPO/web-install.sh"
	[ "$status" -ne 0 ]
	[ "$(cat "$PREFIX/git-review.exe")" = "exe" ]
	[ -z "$(find "$PREFIX" -name '*.old.*')" ]
	grep -q '/v0.11.0/web-install.sh' "$FAKE_CALL_LOG"
	! grep -q "SHA256SUMS" "$FAKE_CALL_LOG"
}

@test "web-install.sh on Windows keeps the binary and removes the shell git-review" {
	_uname_stub MINGW64_NT-10.0 x86_64
	# The archive is only what the checksum covers: the unzip stub places the binary.
	cat >"$MOCK_BIN/unzip" <<'EOF'
#!/bin/sh
cp "$2" "$4/git-review.exe"
EOF
	chmod +x "$MOCK_BIN/unzip"
	sed 's/linux_amd64\.tar\.gz/windows_amd64.zip/' "$MOCK_BIN/curl" >"$TMP/curl"
	cp "$TMP/curl" "$MOCK_BIN/curl"
	chmod +x "$MOCK_BIN/curl"
	sed 's/linux_amd64\.tar\.gz/windows_amd64.zip/' "$BATS_FILE_TMPDIR/SHA256SUMS" >"$FAKE_SUMS"
	for old in no yes; do
		mkdir -p "$PREFIX"
		if [ "$old" = yes ]; then
			printf '#!/bin/sh\n' >"$TMP/shell"
			mv "$TMP/shell" "$PREFIX/git-review"
		fi
		run sh "$REPO/web-install.sh"
		[ "$status" -eq 0 ]
		cmp "$FAKE_TARBALL" "$PREFIX/git-review.exe"
		[ -z "$(find "$PREFIX" -name git-review)" ]
	done
}

@test "web-install.sh refuses a branch ref" {
	run env REF=main sh "$REPO/web-install.sh"
	[ "$status" -eq 1 ]
	[[ "$output" == *"install.sh"* ]]
	[ ! -e "$PREFIX/git-review" ]
}

@test "web-install.sh refuses a latest tag that is not vX.Y.Z" {
	cat >"$MOCK_BIN/curl" <<'CURLSTUB'
#!/bin/sh
url=""
while [ $# -gt 0 ]; do
	case "$1" in
	-o) shift 2 ;;
	-*) shift ;;
	*) url=$1; shift ;;
	esac
done
case "$url" in
*/releases/latest) printf '%s\n' '{"tag_name":"tui-v9.9.9"}' ;;
*) printf 'stub-curl: unhandled %s\n' "$url" >&2; exit 1 ;;
esac
CURLSTUB
	chmod +x "$MOCK_BIN/curl"
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 1 ]
	[[ "$output" == *"not a CLI tag"* ]]
	[ ! -e "$PREFIX/git-review" ]
}

@test "web-install.sh refuses to install when SHA256SUMS is missing" {
	cat >"$MOCK_BIN/curl" <<'CURLSTUB'
#!/bin/sh
url=""
while [ $# -gt 0 ]; do
	case "$1" in
	-o) shift 2 ;;
	-*) shift ;;
	*) url=$1; shift ;;
	esac
done
case "$url" in
*/releases/latest) printf '%s\n' '{"tag_name":"v0.12.0"}' ;;
*/SHA256SUMS) exit 1 ;;
*) exit 1 ;;
esac
CURLSTUB
	chmod +x "$MOCK_BIN/curl"
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 1 ]
	[[ "$output" == *"Refusing to install"* ]]
	[ ! -e "$PREFIX/git-review" ]
}

@test "web-install.sh refuses to install when the checksum does not match" {
	printf '%s  %s\n' "0000000000000000000000000000000000000000000000000000000000000000" \
		"git-review_0.12.0_linux_amd64.tar.gz" >"$FAKE_SUMS"
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 1 ]
	[[ "$output" == *"mismatch"* ]]
	[ ! -e "$PREFIX/git-review" ]
}

@test "web-install.sh accepts a checksum line with a star prefix" {
	hash=$(awk '{print $1; exit}' "$FAKE_SUMS")
	printf '%s *%s\n' "$hash" "git-review_0.12.0_linux_amd64.tar.gz" >"$FAKE_SUMS"
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	_installed git-review
}

@test "web-install.sh: an installed command runs from PREFIX" {
	case "$HOST_OS:$HOST_ARCH" in
	Linux:x86_64 | Linux:amd64) ;;
	*) skip "fixture binary is linux/amd64" ;;
	esac
	sh "$REPO/web-install.sh"
	run "$PREFIX/git-review" --version
	[ "$status" -eq 0 ]
	[ "$output" = "$(tr -d '[:space:]' <"$REPO/VERSION")" ]
	run "$PREFIX/git-review" start -h
	[ "$status" -eq 0 ]
	[[ "$output" == *"usage: git review start"* ]]
}

_linux_amd64_host() {
	case "$HOST_OS:$HOST_ARCH" in
	Linux:x86_64 | Linux:amd64) ;;
	*) skip "fixture binary is linux/amd64" ;;
	esac
}

_old_copy() {
	mkdir -p "$TMP/old"
	printf '#!/bin/sh\necho 0.9.0\n' >"$TMP/old/git-review"
	chmod +x "$TMP/old/git-review"
}

@test "web-install.sh says nothing more when it is the only git-review" {
	_linux_amd64_host
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	[[ "$output" != *"Copies of git-review"* ]]
	[[ "$output" != *"warning:"* ]]
}

@test "web-install.sh warns when another git-review runs first" {
	_linux_amd64_host
	_old_copy
	run env PATH="$TMP/old:$PREFIX:$PATH" sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	_installed git-review
	[[ "$output" == *"warning: git review runs $TMP/old/git-review (0.9.0), not this binary."* ]]
	[[ "$output" == *"  delete $TMP/old/git-review"* ]]
}

@test "web-install.sh checks with PREFIX on the PATH as its note asks" {
	_linux_amd64_host
	_old_copy
	# PREFIX is not on the PATH: the check puts it first, as the note says.
	run env PATH="$TMP/old:$PATH" sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	[[ "$output" == *"is not on your PATH"* ]]
	[[ "$output" != *"not this binary"* ]]
	[[ "$output" == *"warning: only the first copy runs"* ]]
}

@test "web-install.sh skips the check for a release without doctor" {
	_linux_amd64_host
	_old_copy
	# A 0.12.0 binary answers doctor with an error. Stand one in for the fixture.
	stage="$TMP/nodoctor"
	mkdir -p "$stage"
	printf '#!/bin/sh\n[ "$1" = doctor ] && { echo "error: no doctor" >&2; exit 1; }\necho 0.12.0\n' >"$stage/git-review"
	chmod +x "$stage/git-review"
	tar -czf "$TMP/nodoctor.tar.gz" -C "$stage" git-review
	hash=$(sha256sum "$TMP/nodoctor.tar.gz" | awk '{print $1}')
	printf '%s  %s\n' "$hash" "git-review_0.12.0_linux_amd64.tar.gz" >"$FAKE_SUMS"
	run env FAKE_TARBALL="$TMP/nodoctor.tar.gz" PATH="$TMP/old:$PREFIX:$PATH" sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	[[ "$output" != *"no doctor"* ]]
	[[ "$output" != *"warning:"* ]]
}

@test "web-install.sh removes shell leftovers after the binary is in place" {
	mkdir -p "$PREFIX/git-review-verbs"
	printf 'old\n' >"$PREFIX/git-review-lib.sh"
	printf 'old\n' >"$PREFIX/git-review-verbs/start"
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	_installed git-review
	[ ! -e "$PREFIX/git-review-lib.sh" ]
	[ ! -e "$PREFIX/git-review-verbs" ]
}

@test "web-install.sh default does not request or install the TUI" {
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	[ ! -e "$PREFIX/git-review-ui" ]
	! grep -q '/releases?per_page=100\|/releases/download/tui-v' "$FAKE_CALL_LOG"
}

@test "web-install.sh opt-in installs verified TUI beside the binary" {
	run env GIT_REVIEW_WITH_UI=1 sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	_installed git-review
	_installed git-review-ui
	got="$(for f in "$PREFIX"/*; do basename "$f"; done | sort)"
	want="$(printf '%s\n' git-review git-review-ui | sort)"
	[ "$got" = "$want" ]
	run env PATH="$PREFIX:$PATH" git review-ui --probe
	[ "$status" -eq 0 ]
	[ "$output" = "tui-probe" ]
}

@test "web-install.sh checksum mismatch leaves CLI installed and skips TUI" {
	printf '%064d  %s\n' 0 "git-review-ui_0.1.0_linux_amd64.tar.gz" >"$FAKE_TUI_SUMS"
	run env GIT_REVIEW_WITH_UI=1 sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	_installed git-review
	[ ! -e "$PREFIX/git-review-ui" ]
	[[ "$output" == *"note:"* ]]
	[[ "$output" == *"checksum"* ]]
}

@test "web-install.sh unsupported platform installs nothing" {
	cat >"$MOCK_BIN/uname" <<'UNAMESTUB'
#!/bin/sh
case "$1" in
-s) printf 'Plan9\n' ;;
-m) printf 'amd64\n' ;;
*) exit 1 ;;
esac
UNAMESTUB
	chmod +x "$MOCK_BIN/uname"
	run env GIT_REVIEW_WITH_UI=1 sh "$REPO/web-install.sh"
	[ "$status" -eq 1 ]
	[ ! -e "$PREFIX/git-review" ]
	[ ! -e "$PREFIX/git-review-ui" ]
	[[ "$output" == *"platform"* ]]
	[[ "$output" == *"install.sh"* ]]
}

@test "web-install.sh tells an unsupported arch to compile with install.sh" {
	_uname_stub Linux i686
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 1 ]
	[[ "$output" == *"i686"* ]]
	[[ "$output" == *"install.sh"* ]]
	[ ! -e "$PREFIX/git-review" ]
}

@test "web-install.sh requests linux_armv6 for armv6 and armv7" {
	for arch in armv6l armv7l arm; do
		: >"$FAKE_CALL_LOG"
		_uname_stub Linux "$arch"
		run sh "$REPO/web-install.sh"
		[ "$status" -eq 1 ]
		grep -q "linux_armv6" "$FAKE_CALL_LOG"
		! grep -q "linux_armv7" "$FAKE_CALL_LOG"
	done
}

@test "web-install.sh replaces an existing binary with one mv" {
	mkdir -p "$PREFIX"
	printf 'old\n' >"$PREFIX/git-review"
	run sh "$REPO/web-install.sh"
	[ "$status" -eq 0 ]
	cmp "$BATS_FILE_TMPDIR/git-review" "$PREFIX/git-review"
	[ -z "$(find "$PREFIX" -name '.git-review.new.*' -o -name '*.old.*')" ]
}

@test "web-install.sh removes the staged file when replace fails" {
	mkdir -p "$PREFIX"
	printf 'old\n' >"$PREFIX/git-review"
	cat >"$MOCK_BIN/mv" <<'EOF'
#!/bin/sh
exit 1
EOF
	chmod +x "$MOCK_BIN/mv"
	run sh "$REPO/web-install.sh"
	[ "$status" -ne 0 ]
	[ "$(cat "$PREFIX/git-review")" = "old" ]
	[ -z "$(find "$PREFIX" -name '.git-review.new.*')" ]
}
