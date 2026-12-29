# The film: a whole review in the real Visual Studio of a disposable runner, with
# the assertions that make a take valid. See README.md.
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\ide.ps1"
$env:Path = [Environment]::GetEnvironmentVariable('Path', 'Machine') + ';' + [Environment]::GetEnvironmentVariable('Path', 'User') + ';' + $env:Path
$repo = 'C:\demo\fixture\login-service'
$COMMENT = 'A successful sign-in also uses up an attempt. Is that intended?'
function Git { $ErrorActionPreference = 'Continue'; $r = (& git.exe -C $repo @args 2>$null) -join "`n"; $r }
function Entry { Push-Location $repo; $ErrorActionPreference = 'Continue'; $s = (& git.exe review status 2>$null) -join "`n"; Pop-Location; if ($s -match '\[(\d+)/14\]') { $Matches[1] } }
$vs = & "${env:ProgramFiles(x86)}\Microsoft Visual Studio\Installer\vswhere.exe" -latest -prerelease -property productPath
Start-Process $vs -ArgumentList "`"$repo\LoginService.sln`""
Log 'devenv started'
$skip = See 'Skip and add accounts later.' $null 90
$r = $skip.Current.BoundingRectangle; ClickAt ($r.X + $r.Width / 2) ($r.Y + $r.Height / 2)
Start-Sleep 4; Shot 'a-theme'; Dump 'a-theme'
$dark = Find 'Dark*' $null
if ($dark) { $r = $dark.Current.BoundingRectangle; ClickAt ($r.X + $r.Width / 2) ($r.Y + $r.Height / 2); Start-Sleep 1 }
$go = Find 'Start Visual Studio' $null
if ($go) { $r = $go.Current.BoundingRectangle; ClickAt ($r.X + $r.Width / 2) ($r.Y + $r.Height / 2) }
$dte = Until 'DTE with the solution' { $d = Dte; if ($d.Solution.IsOpen) { $d } } 120
Log "solution open: $($dte.Edition) $($dte.Version)"
Start-Sleep 12; Shot 'b-open'
function Run($c) { foreach ($n in 1..20) { try { $dte.ExecuteCommand($c); Log "ok $c"; return } catch { $m = $_.Exception.Message; Start-Sleep -Milliseconds 500 } }; Log "no $c : $m" }
try { $f = $dte.Properties('FontsAndColors', 'TextEditor'); $f.Item('FontSize').Value = 14 } catch { Log "font: $_" }
try { $dte.CommandBars.Item('Driver').Visible = $false; Log 'driver bar hidden' } catch { Log "bar: $_" }
Run 'View.gitreview'; Start-Sleep 2
function Main { Until 'main window' { foreach ($w in Tops) { if ($w.Current.Name -like '*LoginService*Visual Studio*') { return $w } } } }
foreach ($n in 1..6) {
  try { $dte.MainWindow.WindowState = 0 } catch { Log "state: $_" }
  $w = Main; $h = [IntPtr]$w.Current.NativeWindowHandle
  try { $w.GetCurrentPattern([Windows.Automation.WindowPattern]::Pattern).SetWindowVisualState('Normal') } catch { Log "pattern: $_" }
  Start-Sleep 1; [void][In]::MoveWindow($h, 154, 60, 1612, 906, $true); Start-Sleep 1
  $size = (Main).Current.BoundingRectangle; Log "window $size"
  if ($size.Width -le 1612 -and $size.X -ge 150) { break }
}
if ($size.Width -gt 1612) { throw 'The window is still maximized' }
[void][In]::SetForegroundWindow($h); Start-Sleep 1
function Drag($x1, $y1, $x2, $y2) { [In]::Glide($x1, $y1, 300); Start-Sleep -Milliseconds 200; [In]::Down(); Start-Sleep -Milliseconds 200; [In]::Glide($x2, $y2, 500); Start-Sleep -Milliseconds 200; [In]::Up(); Start-Sleep -Milliseconds 600 }
# A few pages open on the first run: what is left is the editor and the panel.
foreach ($n in 1..3) { $c = Find 'Close (Ctrl+W)' 'Button'; if ($c) { $r = $c.Current.BoundingRectangle; ClickAt ($r.X + $r.Width / 2) ($r.Y + $r.Height / 2); Start-Sleep 1 } }
$r = (See 'Start a review' 'Button').Current.BoundingRectangle
Drag ([int]$r.X - 13) 520 ([int]$r.Right - 440) 520
Start-Sleep 2; Shot 'c-panel'; Dump 'c-panel'
# A rehearsal of the editor and the tests, so that a take does not fail half way.
[void]$dte.ItemOperations.OpenFile("$repo\src\LoginEndpoint.cs")
Log "editor text at $(Code 'throw new InvalidCredentials' 30)"
Shot 'c-editor'; $dte.ActiveDocument.Close(2)
try { $dte.Properties('Environment', 'ProjectsAndSolution').Item('ShowOutputWindowWhenBuildStarts').Value = $false } catch { Log "output: $_" }
# Test Explorer floats over the lower part of the editor, inside the filmed area.
function Explorer { Run 'TestExplorer.ShowTestExplorer'; $e = See 'Test Explorer' 'Window'; $r = $e.Current.BoundingRectangle; if ($r.X -ne 230 -or $r.Width -ne 1000) { [void][In]::MoveWindow([IntPtr]$e.Current.NativeWindowHandle, 230, 545, 1000, 350, $true) }; Log "explorer was $r" }
Explorer; Start-Sleep 5
Run 'TestExplorer.RunAllTests'; [void](See 'Test run finished: 1 Tests (1 Passed*' 'Text' 60)
Press 'Expand All' 'Button'; Start-Sleep 2; Shot 'c-tests'; Dump 'c-tests'
Run 'Window.CloseToolWindow'; Start-Sleep 1
if (Find 'Output' 'TitleBar') { Run 'View.Output'; Start-Sleep 1; Run 'Window.CloseToolWindow'; Start-Sleep 1 }
Run 'View.gitreview'; Start-Sleep 1
$dirty = Git status --porcelain
if ($dirty) { Log "dirty: $dirty"; (Git diff) | Set-Content "$script:out\dirty.diff" -Encoding UTF8; throw 'The rehearsal changed the repository' }
foreach ($n in 1..20) { if (-not (Find 'Use Copilot for Free' $null)) { break }; Start-Sleep 1 }
Shot 'c-ready'
if ($env:STOP -eq 'layout') { exit 0 }
[void](See 'Start a review' 'Button' 60)

$psi = New-Object Diagnostics.ProcessStartInfo 'ffmpeg', "-y -loglevel error -f gdigrab -framerate 30 -offset_x 160 -offset_y 60 -video_size 1600x900 -i desktop -t 420 -c:v libx264 -preset ultrafast -crf 14 -pix_fmt yuv420p `"$script:out\raw.mp4`""
$psi.UseShellExecute = $false; $psi.RedirectStandardInput = $true
$rec = [Diagnostics.Process]::Start($psi); $clock = [Diagnostics.Stopwatch]::StartNew()
$chapters = New-Object Collections.ArrayList
$prTip = Git rev-parse origin/rate-limit
function Mark($n) { [void]$chapters.Add(@{ name = $n; time = [Math]::Round($clock.Elapsed.TotalSeconds, 2) }); Log "* $n" }
function Wait($ms) { Start-Sleep -Milliseconds $ms }
try {
  Wait 1500
  [In]::Glide(900, 560, 300); Mark 'before'; Wait 500
  Press 'Start a review' 'Button'
  [void](See 'Start a review*branch' 'Window'); Wait 700; [In]::Type('rate', 70); Wait 600; [In]::Chord($VK.Enter)
  [void](See 'Start a review*origin' 'Window'); Wait 900; [In]::Chord($VK.Enter)
  [void](See 'Start reviewing rate-limit*' 'Window'); Wait 1100; Mark 'layout'; [In]::Chord($VK.Enter)
  [void](Until 'review' { (Git branch --show-current) -eq 'review/rate-limit' -and (Entry) -eq '1' }); Shot 'd-review'; [void](See 'src/Policy.cs' 'Text'); Wait 900
  Press 'File' 'Button' 700
  [void](Code 'MaxAttempts = 5'); Wait 600; Mark 'reading'; Wait 3300; Shot 'e-policy'

  Press 'Next entry' 'Button'
  [void](Until 'entry 2' { (Entry) -eq '2' }); Wait 900
  Press 'File' 'Button'
  [void](Code 'attempts > Policy'); Wait 600; Mark 'reason'; Wait 3600; Shot 'f-limiter'

  $limit = Code 'attempts > Policy.MaxAttempts'; $sign = Code 'attempts >'
  [In]::Glide([int]$limit.Right + 60, [int]$limit.Y + 40, 500); Mark 'edit'
  ClickAt $sign.Right ($limit.Y + $limit.Height / 2) 600; Wait 500; [In]::Type('=', 0); Wait 400
  [In]::Chord($VK.Ctrl, $VK.S); [In]::Glide([int]$limit.Right + 90, [int]$limit.Y + 90, 400)
  [void](Until 'saved fix' { (Git diff).Contains('+        if (attempts >= Policy.MaxAttempts)') }); Wait 1100; Shot 'g-fixed'

  Explorer; Wait 1500; Mark 'run'
  Press 'Run All Tests In View' 'Button' 600
  [void](See 'Test run finished: 5 Tests (5 Passed*' 'Text' 60); Mark 'green'; Wait 300
  Press 'Expand All' 'Button' 400; Wait 400; Mark 'tests'; Wait 3500; Shot 'i-tests'; Dump 'i-tests'
  Run 'Window.CloseToolWindow'; Wait 700
  Run 'View.Output'; Wait 600; Run 'Window.CloseToolWindow'; Wait 600

  Press 'Next entry' 'Button'
  [void](Until 'entry 3' { (Entry) -eq '3' }); Wait 900
  Press 'File' 'Button'
  $used = Code 'attempts.Add(email);'; Wait 600; Mark 'route'; Wait 1500
  ClickAt ($used.X + 4) ($used.Y + $used.Height / 2) 600; [In]::Chord($VK.Home); [In]::Chord($VK.Shift, $VK.End); Wait 600
  Press 'Add comment' 'Button' 700
  [void](See 'Comment' 'Edit'); Wait 600; Shot 'j-composer'
  Press 'Choose a destination' 'ComboBox'; Wait 700; Press 'Shared (to share with the PR)' 'ListItem' 400; Wait 400
  Press 'Comment' 'Edit' 400; [In]::Type($COMMENT, 28); Wait 500; Mark 'comment'; Shot 'k-comment'; Wait 700
  Press 'Save' 'Button'
  [void](Until 'comment saved' { -not (Find 'Choose a destination' 'ComboBox') }); Wait 700; Mark 'commented'; Wait 2300; Shot 'l-commented'

  Press 'Finish*' 'Button' 700
  Wait 1500; Shot 'm-finish'; Mark 'destination'
  Press 'A separate branch*' 'ListItem' 500; Wait 700; [In]::Chord($VK.Enter)
  [void](Until 'fixes' { (Git branch --show-current) -eq 'review-fixes/rate-limit' -and (Git diff --cached --name-only) })
  Wait 1200; Mark 'finish'; Wait 2600; Shot 'n-finished'
  Press 'Git Changes*' 'TabItem' 700; [void](See 'Change - RateLimiter.cs*' 'TreeItem'); Wait 900; Mark 'changes'
  Press 'Change - RateLimiter.cs*' 'TreeItem' 700; Wait 3500; Mark 'result'; Wait 4000; Shot 'o-result'; Dump 'o-result'
  (Git diff --cached) | Set-Content "$script:out\patch.diff" -Encoding UTF8
  $ErrorActionPreference = 'Continue'; Push-Location $repo; & dotnet test --logger 'console;verbosity=normal' 2>&1 | Set-Content "$script:out\after-tests.txt" -Encoding UTF8; Pop-Location; $ErrorActionPreference = 'Stop'
  $branch = Git branch --show-current; $staged = (Git diff --cached --name-only) -replace "`n", ','; $patch = Git diff --cached; $tests = Get-Content "$script:out\after-tests.txt" -Raw
  if ($branch -ne 'review-fixes/rate-limit') { throw "branch $branch" }
  if ($staged -ne '.review/comments.md,src/RateLimiter.cs') { throw "staged $staged" }
  if (Git diff) { throw 'unstaged changes left' }
  if (-not $patch.Contains('+        if (attempts >= Policy.MaxAttempts)') -or -not $patch.Contains($COMMENT)) { throw 'the patch lacks the fix or the comment' }
  if ((Git rev-parse origin/rate-limit) -ne $prTip) { throw 'the pull request branch moved' }
  if ($tests -notmatch 'Total tests: 5\s+Passed: 5') { throw 'the tests do not pass' }
  [IO.File]::WriteAllText("$script:out\verification.json", (ConvertTo-Json @{ client = 'Visual Studio extension 0.7.0'; branch = $branch; tests = $tests; patch = $patch }))
  Log 'film complete'
} finally {
  $rec.StandardInput.Write('q'); $rec.StandardInput.Flush(); if (-not $rec.WaitForExit(20000)) { $rec.Kill() }
  [IO.File]::WriteAllText("$script:out\chapters.json", (ConvertTo-Json @($chapters)))
  Shot 'z-last'
}
