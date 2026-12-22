#!/usr/bin/env pwsh
#
# One-line PowerShell uninstaller for git-review-workflow. Removes the commands
# web-install.ps1 installed and undoes the user PATH entry it added. Run with:
#
#     irm https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-uninstall.ps1 | iex
#
# Override the install dir with $env:PREFIX, matching how you installed:
#
#     $env:PREFIX = 'C:\tools\bin'; irm .../web-uninstall.ps1 | iex
#
# This only removes the commands and the PATH entry. It never touches any
# review/* or review-fixes/* branches you may have created.
#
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

$installDir = if ($env:PREFIX) { $env:PREFIX } else { "$env:USERPROFILE\.local\bin" }

$cmds = @(
    'git-review', 'git-review.exe', 'git-review-lib.sh', 'git-review-ui', 'git-review-ui.exe'
)

$removed = @()
foreach ($cmd in $cmds) {
    $p = Join-Path $installDir $cmd
    if (Test-Path $p) {
        Remove-Item $p -Force
        $removed += $cmd
    }
}
# The copy installer places the private verbs directory here as libexec; drop it.
$verbsDir = Join-Path $installDir 'git-review-verbs'
if (Test-Path $verbsDir) {
    Remove-Item $verbsDir -Recurse -Force
    $removed += 'git-review-verbs'
}
# A replace of a running binary leaves name.old.<pid> beside it.
Get-ChildItem -Path $installDir -Force -ErrorAction SilentlyContinue |
    Where-Object { $_.Name -like 'git-review.old.*' -or $_.Name -like 'git-review.exe.old.*' } |
    ForEach-Object {
        Remove-Item -LiteralPath $_.FullName -Force
        $removed += $_.Name
    }

if ($removed.Count -gt 0) {
    Write-Host "Removed git review commands from ${installDir}: $($removed -join ', ')"
} else {
    Write-Host "No git review commands found in $installDir - nothing to remove."
}

# Undo the user PATH entry web-install.ps1 added, but only if this directory is
# now empty (or gone) - i.e. nothing else lives there. web-install.ps1 only adds
# the entry when it was absent, and a pre-existing .local\bin commonly holds
# other tools (pip --user, pipx, ...); stripping it from PATH then would break
# the user's setup for software we never installed. If other files remain, the
# user relies on this directory, so leave every PATH entry untouched.
$dirHasOtherFiles = (Test-Path $installDir) -and `
    ($null -ne (Get-ChildItem -Force $installDir | Select-Object -First 1))
if (-not $dirHasOtherFiles) {
    $userPath = _grw_GetUserPath
    if ($userPath) {
        $sep = [System.IO.Path]::PathSeparator
        $entries = $userPath -split [regex]::Escape($sep)
        $kept = $entries | Where-Object { $_ -ne '' -and $_ -ne $installDir }
        if ($kept.Count -ne ($entries | Where-Object { $_ -ne '' }).Count) {
            _grw_SetUserPath ($kept -join $sep)
            Write-Host "note: removed $installDir from your user PATH - open a new terminal for the change to take effect"
        }
    }
}
