#!/usr/bin/env bats
#
# Tests for web-install.ps1: the PowerShell network installer.
# Invoke-RestMethod and Invoke-WebRequest are mocked in the runner harness so
# tests run fully offline.  The suite is skipped when PowerShell is not found.

setup() {
	TMP="$(mktemp -d)"
	export HOME="$TMP/home"
	mkdir -p "$HOME"
	REPO="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
	export REPO TMP
}

teardown() {
	rm -rf "$TMP"
}

# Locate pwsh/powershell and convert paths to Windows format when running under
# Git Bash (cygpath) so PowerShell can open the files.
_run_ps1_test() {
	local test_name="$1"
	local ps_exe
	ps_exe="$(command -v pwsh 2>/dev/null || command -v powershell 2>/dev/null || true)"
	[ -n "$ps_exe" ] || skip "PowerShell (pwsh) not available"

	local ps_tmp="$TMP" ps_repo="$REPO"
	if command -v cygpath >/dev/null 2>&1; then
		ps_tmp="$(cygpath -w "$TMP")"
		ps_repo="$(cygpath -w "$REPO")"
	fi

	"$ps_exe" -NonInteractive -NoProfile -File \
		"$BATS_TEST_DIRNAME/helpers/web_install_ps1_runner.ps1" \
		-TestName "$test_name" \
		-RepoPath "$ps_repo" \
		-TestTmpDir "$ps_tmp"
}

@test "web-install.ps1 installs all commands into PREFIX" {
	run _run_ps1_test "install_all_commands"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1: REF env var skips the releases/latest API call" {
	run _run_ps1_test "ref_skips_api"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 refuses when releases/latest cannot be read" {
	run _run_ps1_test "latest_missing"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 refuses REF=main and explains the clone install" {
	run _run_ps1_test "ref_main_rejected"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 delegates v0.11.0 and removes git-review.exe after success" {
	run _run_ps1_test "ref_floor_delegates"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 keeps git-review.exe when the old installer fails" {
	run _run_ps1_test "ref_floor_keeps_exe_on_failure"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 delegates when latest is v0.11.0" {
	run _run_ps1_test "latest_floor_delegates"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 delegates v0.10.0" {
	run _run_ps1_test "ref_v010_delegates"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 passes -WithUi to the old installer" {
	run _run_ps1_test "ref_floor_passes_withui"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 installs nothing when the old installer cannot be downloaded" {
	run _run_ps1_test "ref_floor_download_failure"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 refuses a CLI checksum mismatch" {
	run _run_ps1_test "cli_checksum_mismatch"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 default does not request or install the TUI" {
	run _run_ps1_test "default_skips_ui"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 -WithUi installs a checksum-verified TUI" {
	run _run_ps1_test "with_ui_installs_verified"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 TUI checksum mismatch preserves CLI install" {
	run _run_ps1_test "with_ui_checksum_mismatch"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 parses when Windows PowerShell reads it as CP1252" {
	run _run_ps1_test "legacy_windows_powershell_parse"
	[ "$status" -eq 0 ]
}

# The installed binary runs doctor against the PATH of a new terminal. That
# needs a real Windows binary, so these build one.
_real_cli() {
	command -v cygpath >/dev/null 2>&1 || skip "the installed binary only runs on Windows"
	command -v go >/dev/null 2>&1 || skip "go is required to build the CLI"
	exe="$BATS_FILE_TMPDIR/real/git-review.exe"
	if [ ! -f "$exe" ]; then
		(cd "$REPO/cli" && CGO_ENABLED=0 go build -o "$exe" .)
	fi
	GRW_TEST_REAL_CLI="$(cygpath -w "$exe")"
	export GRW_TEST_REAL_CLI
}

@test "web-install.ps1 says nothing more when it is the only git-review" {
	_real_cli
	run _run_ps1_test "doctor_quiet_when_alone"
	[ "$status" -eq 0 ]
}

@test "web-install.ps1 warns when another git-review runs first in a new terminal" {
	_real_cli
	run _run_ps1_test "doctor_warns_other_copy"
	[ "$status" -eq 0 ]
}
