param(
    [string]$TestName,
    [string]$RepoPath,
    [string]$TestTmpDir
)

$ErrorActionPreference = 'Stop'

# Release archive: git-review.exe + LICENSE, tag v0.12.0 (past the shell floor).
$_stage = Join-Path $TestTmpDir 'cli-stage'
New-Item -ItemType Directory -Path $_stage -Force | Out-Null
# The doctor cases need a binary that runs: the bats file builds it.
if ($env:GRW_TEST_REAL_CLI) {
    Copy-Item $env:GRW_TEST_REAL_CLI -Destination (Join-Path $_stage 'git-review.exe') -Force
} else {
    Set-Content -Path (Join-Path $_stage 'git-review.exe') -Value 'cli-binary' -Encoding ascii
}
Set-Content -Path (Join-Path $_stage 'LICENSE') -Value 'license' -Encoding ascii
$runtimeArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
$_arch = switch ($runtimeArch) {
    'X64' { 'amd64' }
    'Arm64' { 'arm64' }
    default { throw "Unsupported test architecture: $runtimeArch" }
}
$_asset = "git-review_0.12.0_windows_$($_arch).zip"
$_fakeZip = Join-Path $TestTmpDir $_asset
if (Test-Path $_fakeZip) { Remove-Item $_fakeZip -Force }
Compress-Archive -Path @(
    (Join-Path $_stage 'git-review.exe'),
    (Join-Path $_stage 'LICENSE')
) -DestinationPath $_fakeZip
$_cliHash = (Get-FileHash $_fakeZip -Algorithm SHA256).Hash.ToLowerInvariant()

$_tuiDir = Join-Path $TestTmpDir 'tui-release'
New-Item -ItemType Directory -Path $_tuiDir -Force | Out-Null
Set-Content (Join-Path $_tuiDir 'git-review-ui.exe') 'tui-probe' -Encoding ascii
$_tuiAsset = "git-review-ui_0.1.0_windows_$($_arch).zip"
$_fakeTuiZip = Join-Path $TestTmpDir $_tuiAsset
if (Test-Path $_fakeTuiZip) { Remove-Item $_fakeTuiZip -Force }
Compress-Archive -Path (Join-Path $_tuiDir 'git-review-ui.exe') -DestinationPath $_fakeTuiZip
$_tuiHash = (Get-FileHash $_fakeTuiZip -Algorithm SHA256).Hash.ToLowerInvariant()
$script:_badTuiHash = $false
$script:_badCliHash = $false

$_installDir = Join-Path $TestTmpDir 'install'
New-Item -ItemType Directory -Path $_installDir -Force | Out-Null
$env:PREFIX = $_installDir

$_savedPath = $env:PATH
$env:PATH = "$_installDir$([System.IO.Path]::PathSeparator)$_savedPath"
$env:GRW_USER_PATH_STORE = Join-Path $TestTmpDir 'userpath.txt'
$env:REF = ''

$script:_apiCalls = [System.Collections.Generic.List[string]]::new()
$script:_webCalls = [System.Collections.Generic.List[string]]::new()
$script:_noRelease = $false
$script:_latestTag = 'v0.12.0'
$script:_histMissing = $false
$_histScript = Join-Path $TestTmpDir 'historical.ps1'
Set-Content -Path $_histScript -Encoding ascii -Value @(
    'param([switch]$WithUi)'
    '$ErrorActionPreference = ''Continue'''
    'if (-not $env:PREFIX) { exit 2 }'
    'New-Item -ItemType Directory -Path $env:PREFIX -Force | Out-Null'
    '$ui = ''0'''
    'if ($WithUi) { $ui = ''1'' }'
    'if ($env:GRW_HIST_FAIL -eq ''1'') { exit 1 }'
    'Set-Content -Path (Join-Path $env:PREFIX ''historical-marker'') -Value ("historical " + $env:REF + " ui=" + $ui) -Encoding ascii'
    'exit 0'
)

function Invoke-RestMethod {
    param([string]$Uri)
    $script:_apiCalls.Add($Uri)
    if ($Uri -like '*/releases/latest*') {
        if ($script:_noRelease) {
            throw '404 no release'
        }
        return [pscustomobject]@{ tag_name = $script:_latestTag }
    }
    if ($Uri -like '*/releases?per_page=100*') {
        # Windows PowerShell 5.1 emits a JSON array as one object, not item by item.
        Write-Output -NoEnumerate @(
            [pscustomobject]@{ tag_name = 'tui-v0.1.0' },
            [pscustomobject]@{ tag_name = 'v0.12.0' }
        )
        return
    }
    if ($Uri -match '/repos/[^/]+/[^/]+$') {
        return [pscustomobject]@{ default_branch = 'main' }
    }
    return [pscustomobject]@{ tag_name = 'v0.12.0' }
}

function Invoke-WebRequest {
    param([string]$Uri, [string]$OutFile)
    $script:_webCalls.Add($Uri)
    if ($Uri -like '*/web-install.ps1') {
        if ($script:_histMissing) {
            throw "historical download failed: $Uri"
        }
        Copy-Item $_histScript -Destination $OutFile -Force
        return
    }
    if ($Uri -like '*/releases/download/tui-v0.1.0/SHA256SUMS') {
        $hash = if ($script:_badTuiHash) { '0' * 64 } else { $_tuiHash }
        Set-Content $OutFile "$hash  $_tuiAsset" -Encoding ascii
        return
    }
    if ($Uri -like "*/releases/download/tui-v0.1.0/$_tuiAsset") {
        Copy-Item $_fakeTuiZip -Destination $OutFile -Force
        return
    }
    if ($Uri -like '*/SHA256SUMS') {
        $hash = if ($script:_badCliHash) { '0' * 64 } else { $_cliHash }
        Set-Content $OutFile "$hash  $_asset" -Encoding ascii
        return
    }
    if ($Uri -like "*$_asset") {
        Copy-Item $_fakeZip -Destination $OutFile -Force
        return
    }
    throw "unexpected download URL: $Uri"
}

function _invoke_installer([switch]$WithUi) {
    $src = [System.IO.File]::ReadAllText(
        (Join-Path $RepoPath 'web-install.ps1'),
        [System.Text.Encoding]::UTF8
    )
    $block = [scriptblock]::Create($src)
    if ($WithUi) {
        & $block -WithUi
    } else {
        & $block
    }
}

# A new terminal's PATH: the machine store first, then the user store. The
# machine one holds git and, when given, a folder with an older git-review.
function _doctor_paths([string]$Before) {
    $gitDir = Split-Path -Parent (Get-Command git).Source
    $env:GRW_MACHINE_PATH_STORE = Join-Path $TestTmpDir 'machinepath.txt'
    $machine = if ($Before) { "$Before;$gitDir" } else { $gitDir }
    [System.IO.File]::WriteAllText($env:GRW_MACHINE_PATH_STORE, $machine)
}

function _old_copy {
    $old = Join-Path $TestTmpDir 'old'
    New-Item -ItemType Directory -Path $old -Force | Out-Null
    [System.IO.File]::WriteAllText((Join-Path $old 'git-review'), "#!/bin/sh`necho 0.9.0`n")
    return $old
}

function _assert_failed([scriptblock]$Body, [string]$Pattern) {
    $failed = $false
    $text = ''
    try {
        & $Body
    } catch {
        $failed = $true
        $text = "$_"
    }
    if (-not $failed) {
        throw 'installer succeeded and should have refused'
    }
    if ($Pattern -and ($text -notmatch $Pattern)) {
        throw "installer failed without '$Pattern': $text"
    }
    $exe = Join-Path $_installDir 'git-review.exe'
    if (Test-Path $exe) {
        throw "installer wrote $exe after refusing"
    }
}

try {
    switch ($TestName) {

        'install_all_commands' {
            Set-Content (Join-Path $_installDir 'git-review') 'old-shell' -Encoding ascii
            Set-Content (Join-Path $_installDir 'git-review-lib.sh') 'old-lib' -Encoding ascii
            $verbs = Join-Path $_installDir 'git-review-verbs'
            New-Item -ItemType Directory -Path $verbs -Force | Out-Null
            Set-Content (Join-Path $verbs 'start') 'verb' -Encoding ascii
            _invoke_installer
            if (-not (Test-Path (Join-Path $_installDir 'git-review.exe'))) {
                throw 'Missing installed file: git-review.exe'
            }
            foreach ($name in @('git-review', 'git-review-lib.sh')) {
                if (Test-Path (Join-Path $_installDir $name)) {
                    throw "shell leftover was not removed: $name"
                }
            }
            if (Test-Path $verbs) {
                throw 'shell leftover was not removed: git-review-verbs'
            }
        }

        'ref_skips_api' {
            $env:REF = 'v0.12.0'
            try {
                _invoke_installer
            } finally {
                $env:REF = ''
            }
            $hit = $script:_apiCalls | Where-Object { $_ -like '*/releases/latest*' }
            if ($hit) {
                throw "releases/latest was called even though REF was set: $hit"
            }
            if (-not (Test-Path (Join-Path $_installDir 'git-review.exe'))) {
                throw 'REF=v0.12.0 did not install git-review.exe'
            }
        }

        'latest_missing' {
            $script:_noRelease = $true
            _assert_failed { _invoke_installer } 'releases/latest'
        }

        'ref_main_rejected' {
            $env:REF = 'main'
            try {
                _assert_failed { _invoke_installer } 'install\.sh'
            } finally {
                $env:REF = ''
            }
        }

        'ref_floor_delegates' {
            $env:REF = 'v0.11.0'
            Set-Content (Join-Path $_installDir 'git-review.exe') 'new-binary' -Encoding ascii
            try {
                _invoke_installer
            } finally {
                $env:REF = ''
            }
            $markerPath = Join-Path $_installDir 'historical-marker'
            if (-not (Test-Path $markerPath)) {
                throw 'historical installer did not run'
            }
            $marker = (Get-Content $markerPath -Raw).Trim()
            if ($marker -ne 'historical v0.11.0 ui=0') {
                throw "marker was '$marker'"
            }
            if (Test-Path (Join-Path $_installDir 'git-review.exe')) {
                throw 'git-review.exe was not removed after a successful downgrade'
            }
            $sums = @($script:_webCalls | Where-Object { $_ -like '*SHA256SUMS*' })
            if ($sums.Count -ne 0) {
                throw "downloaded checksums: $($sums -join ', ')"
            }
            $raw = @($script:_webCalls | Where-Object { $_ -like '*/v0.11.0/web-install.ps1' })
            if ($raw.Count -ne 1) {
                throw "historical URL was not requested: $($script:_webCalls -join ', ')"
            }
        }

        'ref_floor_keeps_exe_on_failure' {
            $env:REF = 'v0.11.0'
            $env:GRW_HIST_FAIL = '1'
            Set-Content (Join-Path $_installDir 'git-review.exe') 'new-binary' -Encoding ascii
            $failed = $false
            try {
                _invoke_installer
            } catch {
                $failed = $true
            } finally {
                $env:REF = ''
                Remove-Item Env:GRW_HIST_FAIL -ErrorAction SilentlyContinue
            }
            if (-not $failed) {
                throw 'historical installer failure was ignored'
            }
            $exe = Join-Path $_installDir 'git-review.exe'
            if (-not (Test-Path $exe)) {
                throw 'git-review.exe was removed even though the old installer failed'
            }
            if ((Get-Content $exe -Raw).Trim() -ne 'new-binary') {
                throw 'git-review.exe contents changed'
            }
        }

        'latest_floor_delegates' {
            $script:_latestTag = 'v0.11.0'
            _invoke_installer
            $marker = (Get-Content (Join-Path $_installDir 'historical-marker') -Raw).Trim()
            if ($marker -ne 'historical v0.11.0 ui=0') {
                throw "marker was '$marker'"
            }
        }

        'ref_v010_delegates' {
            $env:REF = 'v0.10.0'
            try {
                _invoke_installer
            } finally {
                $env:REF = ''
            }
            $marker = (Get-Content (Join-Path $_installDir 'historical-marker') -Raw).Trim()
            if ($marker -ne 'historical v0.10.0 ui=0') {
                throw "marker was '$marker'"
            }
        }

        'ref_floor_passes_withui' {
            $env:REF = 'v0.11.0'
            try {
                _invoke_installer -WithUi
            } finally {
                $env:REF = ''
            }
            $marker = (Get-Content (Join-Path $_installDir 'historical-marker') -Raw).Trim()
            if ($marker -ne 'historical v0.11.0 ui=1') {
                throw "marker was '$marker'"
            }
        }

        'ref_floor_download_failure' {
            $env:REF = 'v0.11.0'
            $script:_histMissing = $true
            try {
                _assert_failed { _invoke_installer } 'could not download'
            } finally {
                $env:REF = ''
            }
        }

        'cli_checksum_mismatch' {
            $script:_badCliHash = $true
            _assert_failed { _invoke_installer } 'mismatch'
        }

        'default_skips_ui' {
            _invoke_installer
            if (Test-Path (Join-Path $_installDir 'git-review-ui.exe')) {
                throw 'default install unexpectedly wrote git-review-ui.exe'
            }
            $hit = $script:_apiCalls + $script:_webCalls | Where-Object {
                $_ -like '*/releases?per_page=100*' -or $_ -like '*/releases/download/tui-v*'
            }
            if ($hit) {
                throw "default install unexpectedly requested TUI URLs: $hit"
            }
        }

        'with_ui_installs_verified' {
            _invoke_installer -WithUi
            if (-not (Test-Path (Join-Path $_installDir 'git-review.exe'))) {
                throw 'CLI was not installed'
            }
            if (-not (Test-Path (Join-Path $_installDir 'git-review-ui.exe'))) {
                throw 'TUI was not installed'
            }
            $latest = $script:_apiCalls | Where-Object { $_ -like '*/releases/latest*' }
            $tuiList = $script:_apiCalls | Where-Object { $_ -like '*/releases?per_page=100*' }
            if (-not $latest -or -not $tuiList) {
                throw 'CLI latest ref and TUI release list must be resolved independently'
            }
        }

        'with_ui_checksum_mismatch' {
            $script:_badTuiHash = $true
            _invoke_installer -WithUi
            if (-not (Test-Path (Join-Path $_installDir 'git-review.exe'))) {
                throw 'CLI install was lost after TUI checksum failure'
            }
            if (Test-Path (Join-Path $_installDir 'git-review-ui.exe')) {
                throw 'TUI was installed despite checksum mismatch'
            }
        }

        'legacy_windows_powershell_parse' {
            $bytes = [System.IO.File]::ReadAllBytes((Join-Path $RepoPath 'web-install.ps1'))
            $legacyText = [System.Text.Encoding]::GetEncoding(1252).GetString($bytes)
            $tokens = $null
            $errors = $null
            [System.Management.Automation.Language.Parser]::ParseInput(
                $legacyText,
                [ref]$tokens,
                [ref]$errors
            ) | Out-Null
            if ($errors.Count -ne 0) {
                throw "web-install.ps1 does not parse after CP1252 decoding: $($errors.Message -join '; ')"
            }
        }

        'doctor_quiet_when_alone' {
            _doctor_paths ''
            $out = _invoke_installer 6>&1 | Out-String
            if (-not (Test-Path $env:GRW_USER_PATH_STORE)) {
                throw 'installer did not add its folder to the user PATH'
            }
            if ($out -match 'git review \d|warning:') {
                throw "installer reported a doctor finding when there is none: $out"
            }
            # Silence must mean a clean result: doctor on that same PATH agrees.
            $env:PATH = (Get-Content -Raw $env:GRW_MACHINE_PATH_STORE) + ';' + (Get-Content -Raw $env:GRW_USER_PATH_STORE)
            $report = & (Join-Path $_installDir 'git-review.exe') doctor
            if ($LASTEXITCODE -ne 0) {
                throw "doctor finds a problem on the installer's PATH: $report"
            }
        }

        'doctor_warns_other_copy' {
            _doctor_paths (_old_copy)
            $out = _invoke_installer 6>&1 | Out-String
            if (-not (Test-Path (Join-Path $_installDir 'git-review.exe'))) {
                throw 'git-review.exe was not installed'
            }
            if ($out -notmatch 'warning: git review runs .*\(0\.9\.0\), not this binary\.') {
                throw "installer did not warn about the older copy: $out"
            }
            if ($out -notmatch 'delete .*old') {
                throw "installer did not say how to remove the older copy: $out"
            }
        }

        default {
            throw "Unknown test name: $TestName"
        }
    }
} finally {
    $env:PATH = $_savedPath
    $env:GRW_USER_PATH_STORE = $null
    $env:GRW_MACHINE_PATH_STORE = $null
    $env:REF = ''
}
