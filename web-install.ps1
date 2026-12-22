#!/usr/bin/env pwsh
#
# One-line PowerShell installer for git-review-workflow.
# Downloads the release binary, checks its SHA-256, and installs only that
# binary. Run with:
#
#     irm https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.ps1 | iex
#
# Override the install dir with $env:PREFIX, or the release tag with $env:REF:
#
#     $env:REF = 'vX.Y.Z'; irm .../web-install.ps1 | iex
#
# REF must be a CLI tag vX.Y.Z. A tag at v0.11.0 or earlier runs that tag's own
# installer (the shell release). With no REF it installs releases/latest, which
# must itself be a CLI tag vX.Y.Z. A branch is an error.
# -WithUi also installs the terminal TUI. $env:GIT_REVIEW_MIRROR redirects the
# GitHub API and downloads (CI smoke only).
#
param(
    [switch]$WithUi
)

$ErrorActionPreference = 'Stop'

# User PATH accessors. In production these read and write the real user PATH.
# Tests set $env:GRW_USER_PATH_STORE to a file to redirect them there instead,
# keeping each run isolated from the machine and from other tests (the real user
# PATH is a single shared global, which otherwise makes parallel runs flaky).
function _grw_GetUserPath {
    if ($env:GRW_USER_PATH_STORE) {
        if (Test-Path $env:GRW_USER_PATH_STORE) {
            [System.IO.File]::ReadAllText($env:GRW_USER_PATH_STORE)
        }
    } else {
        [System.Environment]::GetEnvironmentVariable('PATH', 'User')
    }
}
function _grw_SetUserPath([string]$Value) {
    if ($env:GRW_USER_PATH_STORE) {
        [System.IO.File]::WriteAllText($env:GRW_USER_PATH_STORE, $Value)
    } else {
        [System.Environment]::SetEnvironmentVariable('PATH', $Value, 'User')
    }
}

# The machine PATH comes before the user PATH in a new terminal. Tests set
# $env:GRW_MACHINE_PATH_STORE to a file, the same way as the user PATH.
function _grw_GetMachinePath {
    if ($env:GRW_MACHINE_PATH_STORE) {
        if (Test-Path $env:GRW_MACHINE_PATH_STORE) {
            [System.IO.File]::ReadAllText($env:GRW_MACHINE_PATH_STORE)
        }
    } else {
        [System.Environment]::GetEnvironmentVariable('PATH', 'Machine')
    }
}

# Another git-review can run before this one: npm, or a copy in another folder.
# The installed binary lists them with doctor, against the PATH of a new
# terminal. A release without doctor, or a binary that cannot run here, says
# nothing.
function Show-OtherCopies([string]$Exe) {
    $ErrorActionPreference = 'Continue'
    $parts = @((_grw_GetMachinePath), (_grw_GetUserPath)) | Where-Object { $_ }
    $effective = if ($parts) { $parts -join [System.IO.Path]::PathSeparator } else { $env:PATH }
    $saved = $env:PATH
    try {
        $env:PATH = $effective
        # A binary that cannot start leaves the last exit code as it was.
        $global:LASTEXITCODE = 1
        & $Exe doctor -h *> $null
        if ($global:LASTEXITCODE -ne 0) {
            return
        }
        $report = & $Exe doctor
        if ($global:LASTEXITCODE -ne 0) {
            Write-Host ''
            $report | ForEach-Object { Write-Host $_ }
        }
    } catch {
        return
    } finally {
        $env:PATH = $saved
    }
}

# v0.11.0 and earlier ship the shell CLI. The first binary release is the next tag.
$Floor = [version]'0.11.0'

function Test-CliTagFormat([string]$Tag) {
    return $Tag -match '^v(\d+)\.(\d+)\.(\d+)$'
}

function Write-RefHelp([string]$Tag) {
    Write-Error @"
error: REF $Tag cannot be installed from the binary release.
web-install.ps1 installs published binaries. A branch is not a CLI tag vX.Y.Z.
Clone that branch and compile it (Go is required):
  git clone --depth 1 --branch $Tag https://github.com/EzeVillo/git-review-workflow.git
  cd git-review-workflow; ./install.sh
"@
}

# vX.Y.Z at or below the floor is the shell release. Run that tag's installer
# in its own process: its exit must not skip removing git-review.exe here.
function Invoke-HistoricalInstaller([string]$Tag) {
    if ($env:GIT_REVIEW_MIRROR) {
        $histUrl = "$($env:GIT_REVIEW_MIRROR.TrimEnd('/'))/raw/$Tag/web-install.ps1"
    } else {
        $histUrl = "https://raw.githubusercontent.com/EzeVillo/git-review-workflow/$Tag/web-install.ps1"
    }
    $hist = Join-Path ([System.IO.Path]::GetTempPath()) ('grw-hist-' + [guid]::NewGuid().ToString('n') + '.ps1')
    try {
        Invoke-WebRequest $histUrl -OutFile $hist
    } catch {
        Write-Error "error: could not download the installer for $Tag. Refusing to install."
        return
    }
    if (-not $env:PREFIX) {
        $env:PREFIX = $installDir
    }
    $env:REF = $Tag
    # PowerShell on Linux and macOS has no SystemRoot: run the same one.
    $psExe = (Get-Process -Id $PID).Path
    if ($env:SystemRoot) {
        $psExe = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
        if (-not (Test-Path -LiteralPath $psExe)) {
            $psExe = 'powershell.exe'
        }
    }
    # irm | iex runs under any execution policy, -File does not: the Windows
    # default (Restricted) would refuse the installer this one just downloaded.
    $argList = @('-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', $hist)
    if ($WithUi) {
        $argList += '-WithUi'
    }
    & $psExe @argList
    $code = $LASTEXITCODE
    Remove-Item -LiteralPath $hist -Force -ErrorAction SilentlyContinue
    if ($code -ne 0) {
        Write-Error "error: the installer for $Tag failed (exit $code). Leaving git-review.exe in place."
        return
    }
    $exe = Join-Path $installDir 'git-review.exe'
    if (Test-Path -LiteralPath $exe) {
        Remove-Item -LiteralPath $exe -Force
    }
}

function Install-BinaryFile([string]$Source, [string]$Destination) {
    $dir = Split-Path -Parent $Destination
    $stage = Join-Path $dir ('.git-review.new.' + [guid]::NewGuid().ToString('n'))
    try {
    Copy-Item -LiteralPath $Source -Destination $stage -Force
    if (Test-Path -LiteralPath $Destination) {
        $old = $Destination + '.old'
        try {
            if (Test-Path -LiteralPath $old) {
                Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue
            }
            Move-Item -LiteralPath $Destination -Destination $old -Force
        } catch {
            Remove-Item -LiteralPath $stage -Force -ErrorAction SilentlyContinue
            Write-Error "error: could not replace $Destination because it is in use. Close git review and run the installer again."
            exit 1
        }
        try {
            Move-Item -LiteralPath $stage -Destination $Destination -Force
        } catch {
            if (Test-Path -LiteralPath $old) {
                Move-Item -LiteralPath $old -Destination $Destination -Force -ErrorAction SilentlyContinue
            }
            Write-Error "error: could not replace $Destination. The previous binary was put back if that was possible."
            exit 1
        }
        Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue
        if (Test-Path -LiteralPath $old) {
            Write-Host "note: left $old in place because the previous binary is still running."
        }
    } else {
        Move-Item -LiteralPath $stage -Destination $Destination -Force
    }
    } finally {
        if (Test-Path -LiteralPath $stage) {
            Remove-Item -LiteralPath $stage -Force -ErrorAction SilentlyContinue
        }
    }
}

$repo       = 'EzeVillo/git-review-workflow'
$installDir = if ($env:PREFIX) { $env:PREFIX } else { "$env:USERPROFILE\.local\bin" }
if ($env:GIT_REVIEW_MIRROR) {
    $mirror = $env:GIT_REVIEW_MIRROR.TrimEnd('/')
    $api    = "$mirror/api/repos/$repo"
    $dlbase = "$mirror/github/$repo/releases/download"
} else {
    $api    = "https://api.github.com/repos/$repo"
    $dlbase = "https://github.com/$repo/releases/download"
}

$ref = $env:REF
if (-not $ref) {
    try {
        $release = Invoke-RestMethod "$api/releases/latest"
        $ref = [string]$release.tag_name
    } catch {
        Write-Error "error: could not read releases/latest"
        exit 1
    }
    if (-not (Test-CliTagFormat $ref)) {
        Write-Error @"
error: releases/latest is $ref, not a CLI tag vX.Y.Z.
Another client's release was marked latest. Install a CLI tag explicitly:
  `$env:REF = 'vX.Y.Z'; irm https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.ps1 | iex
"@
        exit 1
    }
}

if (-not (Test-CliTagFormat $ref)) {
    Write-RefHelp $ref
    exit 1
}

$parsed = [version]($ref.Substring(1))
if ($parsed -le $Floor) {
    Invoke-HistoricalInstaller $ref
    return
}

$ver = $ref.Substring(1)
$runtimeArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
$arch = switch ($runtimeArch) {
    'X64' { 'amd64' }
    'Arm64' { 'arm64' }
    default { $null }
}
if (-not $arch) {
    Write-Error @"
error: no published git-review binary for Windows $runtimeArch.
Published platforms: darwin arm64/amd64, linux amd64/arm64/armv6, windows amd64/arm64.
Other platforms compile from a clone. Go is required:
  git clone --depth 1 https://github.com/EzeVillo/git-review-workflow.git
  cd git-review-workflow; ./install.sh
"@
    exit 1
}
$asset = "git-review_${ver}_windows_${arch}.zip"

Write-Host "Installing git-review-workflow ($ref) into $installDir"

$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ([System.Guid]::NewGuid().ToString())
New-Item -ItemType Directory -Path $tmp | Out-Null

try {
    $sumPath = Join-Path $tmp 'SHA256SUMS'
    $zipPath = Join-Path $tmp $asset
    try {
        Invoke-WebRequest "$dlbase/$ref/SHA256SUMS" -OutFile $sumPath
    } catch {
        Write-Error "error: could not download SHA256SUMS for $ref. Refusing to install without a checksum."
        exit 1
    }
    try {
        Invoke-WebRequest "$dlbase/$ref/$asset" -OutFile $zipPath
    } catch {
        Write-Error "error: could not download $asset. Refusing to install."
        exit 1
    }

    $escaped = [regex]::Escape($asset)
    $sumLine = Get-Content $sumPath |
        Where-Object { $_ -match "^[0-9a-fA-F]{64}\s+\*?$escaped$" } |
        Select-Object -First 1
    if (-not $sumLine) {
        Write-Error "error: SHA256SUMS has no entry for $asset. Refusing to install without a checksum."
        exit 1
    }
    $want = ($sumLine -split '\s+')[0].ToLowerInvariant()
    $got = (Get-FileHash $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($got -ne $want) {
        Write-Error "error: SHA-256 mismatch for $asset. Refusing to install."
        exit 1
    }

    $extract = Join-Path $tmp 'extract'
    Expand-Archive $zipPath -DestinationPath $extract
    $binary = Get-ChildItem $extract -Filter 'git-review.exe' -Recurse | Select-Object -First 1
    if (-not $binary) {
        Write-Error "error: $asset has an unexpected layout."
        exit 1
    }

    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
    Install-BinaryFile $binary.FullName (Join-Path $installDir 'git-review.exe')

    # Shell leftovers from 0.11 or earlier. The extensionless git-review wins over the .exe.
    foreach ($name in @('git-review', 'git-review-lib.sh')) {
        $path = Join-Path $installDir $name
        if (Test-Path -LiteralPath $path) {
            Remove-Item -LiteralPath $path -Force
        }
    }
    $verbs = Join-Path $installDir 'git-review-verbs'
    if (Test-Path -LiteralPath $verbs) {
        Remove-Item -LiteralPath $verbs -Recurse -Force
    }

    Write-Host 'Installed: git-review.exe'

    if ($WithUi) {
        try {
            # No @(): 5.1 emits the JSON array as one object, and @() would nest it.
            $releases = Invoke-RestMethod "$api/releases?per_page=100"
            $tuiRelease = $releases |
                Where-Object { $_.tag_name -like 'tui-v*' } |
                Select-Object -First 1
            if (-not $tuiRelease) {
                Write-Host 'note: no terminal TUI release is available; the CLI is installed.'
            } else {
                $tuiTag = $tuiRelease.tag_name
                $tuiVersion = $tuiTag -replace '^tui-v', ''
                $tuiArch = switch ($runtimeArch) {
                    'X64' { 'amd64' }
                    'Arm64' { 'arm64' }
                    default { $null }
                }
                if (-not $tuiArch) {
                    Write-Host 'note: no terminal TUI asset is published for this platform; the CLI is installed.'
                } else {
                    $tuiAsset = "git-review-ui_${tuiVersion}_windows_${tuiArch}.zip"
                    $tuiBase = "$dlbase/$tuiTag"
                    $tuiSums = Join-Path $tmp 'tui-SHA256SUMS'
                    $tuiZip = Join-Path $tmp $tuiAsset
                    Invoke-WebRequest "$tuiBase/SHA256SUMS" -OutFile $tuiSums
                    Invoke-WebRequest "$tuiBase/$tuiAsset" -OutFile $tuiZip
                    $tuiEscaped = [regex]::Escape($tuiAsset)
                    $tuiLine = Get-Content $tuiSums |
                        Where-Object { $_ -match "^[0-9a-fA-F]{64}\s+\*?$tuiEscaped$" } |
                        Select-Object -First 1
                    if (-not $tuiLine) {
                        Write-Host 'note: the terminal TUI checksum list does not cover this platform; the CLI is installed.'
                    } else {
                        $tuiWant = ($tuiLine -split '\s+')[0].ToLowerInvariant()
                        $tuiGot = (Get-FileHash $tuiZip -Algorithm SHA256).Hash.ToLowerInvariant()
                        if ($tuiGot -ne $tuiWant) {
                            Write-Host 'note: terminal TUI checksum mismatch; the CLI is installed and the TUI was skipped.'
                        } else {
                            $tuiExtract = Join-Path $tmp 'tui'
                            Expand-Archive $tuiZip -DestinationPath $tuiExtract
                            $tuiBinary = Get-ChildItem $tuiExtract -Filter 'git-review-ui.exe' -Recurse |
                                Select-Object -First 1
                            if (-not $tuiBinary) {
                                Write-Host 'note: the terminal TUI archive has an unexpected layout; the CLI is installed.'
                            } else {
                                Copy-Item $tuiBinary.FullName -Destination (Join-Path $installDir 'git-review-ui.exe') -Force
                                Write-Host "Installed terminal TUI ($tuiTag): git-review-ui.exe"
                            }
                        }
                    }
                }
            }
        } catch {
            Write-Host "note: terminal TUI installation failed; the CLI remains installed. $($_.Exception.Message)"
        }
    }

    # [string]: an empty user PATH is no value at all, and -notlike on it
    # answers an empty list, which is false.
    $userPath = [string](_grw_GetUserPath)
    if ($userPath -notlike "*$installDir*") {
        _grw_SetUserPath "$installDir;$userPath"
        Write-Host "note: added $installDir to your PATH - open a new terminal for the change to take effect"
    }

    Show-OtherCopies (Join-Path $installDir 'git-review.exe')
} finally {
    Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
