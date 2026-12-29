$ErrorActionPreference = 'Continue'
$root = $PWD.Path
$jobs = @(
  (Start-Job { choco install ffmpeg -y --no-progress 2>&1 | Select-Object -Last 2 }),
  (Start-Job { npm install -g git-review-workflow@0.14.0 2>&1 | Select-Object -Last 2 }),
  (Start-Job -ArgumentList $root { param($r) node "$r/tools/prepare.cjs" C:\demo\fixture; Set-Location C:\demo; git clone -q --branch rate-limit C:\demo\fixture\origin.git warm; Set-Location warm; dotnet restore -v q 2>&1 | Select-Object -Last 2 }),
  (Start-Job -ArgumentList $root { param($r) $vs = & "${env:ProgramFiles(x86)}\Microsoft Visual Studio\Installer\vswhere.exe" -latest -prerelease -format json | ConvertFrom-Json; $p = Start-Process "$($vs.installationPath)\Common7\IDE\VSIXInstaller.exe" -ArgumentList '/quiet', "/instanceIds:$($vs.instanceId)", "$r\tools\GitReview.VS.vsix" -PassThru -Wait; "VSIXInstaller exit $($p.ExitCode)" })
)
$jobs | Receive-Job -Wait
Set-Location C:\demo\warm; (Get-Content src/RateLimiter.cs -Raw).Replace('attempts > P', 'attempts >= P') | Set-Content src/RateLimiter.cs -NoNewline; dotnet --list-runtimes; dotnet test; Set-Location $root
Set-DisplayResolution -Width 1920 -Height 1080 -Force
Set-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings' -Name NOC_GLOBAL_SETTING_TOASTS_ENABLED -Value 0 -Type DWord -Force -ErrorAction SilentlyContinue
exit 0
