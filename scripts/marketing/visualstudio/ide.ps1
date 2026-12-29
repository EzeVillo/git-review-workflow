# Drives the Visual Studio of a disposable GitHub runner. Never run it on a
# personal computer: it takes over the mouse and the keyboard.
if ($env:GITHUB_ACTIONS -ne 'true') { throw 'Only for the disposable GitHub runner.' }
Add-Type -AssemblyName System.Windows.Forms, System.Drawing, UIAutomationClient, UIAutomationTypes, WindowsBase
Add-Type -TypeDefinition @'
using System; using System.Runtime.InteropServices; using System.Threading;
public static class In {
  [StructLayout(LayoutKind.Sequential)] public struct KI { public ushort vk, scan; public uint flags, time; public IntPtr extra; }
  [StructLayout(LayoutKind.Sequential)] public struct MI { public int dx, dy; public uint data, flags, time; public IntPtr extra; }
  [StructLayout(LayoutKind.Explicit)] public struct U { [FieldOffset(0)] public MI mi; [FieldOffset(0)] public KI ki; }
  [StructLayout(LayoutKind.Sequential)] public struct INPUT { public uint type; public U u; }
  [StructLayout(LayoutKind.Sequential)] public struct P { public int x, y; }
  [DllImport("user32.dll")] static extern uint SendInput(uint n, INPUT[] i, int size);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern bool GetCursorPos(out P p);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int c);
  [DllImport("user32.dll")] public static extern bool MoveWindow(IntPtr h, int x, int y, int w, int hh, bool r);
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  static void K(ushort vk, ushort scan, uint f) { var i = new INPUT { type = 1 }; i.u.ki = new KI { vk = vk, scan = scan, flags = f }; SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT))); }
  static void M(uint f) { var i = new INPUT { type = 0 }; i.u.mi = new MI { flags = f }; SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT))); }
  public static void Type(string s, int ms) { foreach (var c in s) { K(0, c, 4); K(0, c, 6); Thread.Sleep(ms); } }
  public static void Chord(params int[] vks) { foreach (var v in vks) { K((ushort)v, 0, 0); Thread.Sleep(25); } for (int n = vks.Length - 1; n >= 0; n--) { K((ushort)vks[n], 0, 2); Thread.Sleep(15); } }
  public static void Down() { M(2); } public static void Up() { M(4); }
  public static void Glide(int x, int y, int ms) { P p; GetCursorPos(out p); int n = Math.Max(1, ms / 12); for (int i = 1; i <= n; i++) { double t = (double)i / n; t = t * t * (3 - 2 * t); SetCursorPos((int)(p.x + (x - p.x) * t), (int)(p.y + (y - p.y) * t)); Thread.Sleep(12); } }
}
'@
[void][In]::SetProcessDPIAware()
$AE = [Windows.Automation.AutomationElement]
$script:out = Join-Path $env:GITHUB_WORKSPACE 'out'
New-Item -ItemType Directory -Force $script:out | Out-Null
function Log($t) { $l = "$([DateTime]::Now.ToString('HH:mm:ss.f')) $t"; Write-Host $l; Add-Content "$script:out\log.txt" $l }
function Until($what, [scriptblock]$test, $seconds = 40) {
  $end = [DateTime]::Now.AddSeconds($seconds)
  do { try { $r = & $test } catch { $r = $null }; if ($r) { return $r }; Start-Sleep -Milliseconds 150 } while ([DateTime]::Now -lt $end)
  Shot "failed"; Dump "failed"; throw "Timed out: $what"
}
function Shot($n) { $b = [Windows.Forms.Screen]::PrimaryScreen.Bounds; $m = New-Object Drawing.Bitmap $b.Width, $b.Height; $g = [Drawing.Graphics]::FromImage($m); $g.CopyFromScreen(0, 0, 0, 0, $m.Size); $m.Save("$script:out\$n.png"); $g.Dispose(); $m.Dispose() }
function Ide { Get-Process devenv -ErrorAction SilentlyContinue | Where-Object MainWindowHandle -ne 0 | Select-Object -First 1 }
function Tops { $id = (Get-Process devenv | Select-Object -First 1).Id; $c = New-Object Windows.Automation.PropertyCondition $AE::ProcessIdProperty, $id; $AE::RootElement.FindAll('Children', $c) }
function Dump($n) { $l = foreach ($w in Tops) { "WINDOW $($w.Current.Name) $($w.Current.BoundingRectangle)"; foreach ($e in $w.FindAll('Descendants', [Windows.Automation.Condition]::TrueCondition)) { $c = $e.Current; if ($c.Name) { "  $($c.ControlType.ProgrammaticName) | $($c.Name) | $($c.AutomationId) | $($c.ClassName) | $($c.BoundingRectangle)" } } }; $l | Set-Content "$script:out\$n.txt" -Encoding UTF8 }
# The first visible element with that name (a -like pattern), and optionally that type.
function Find($name, $type) {
  $cond = if ($name -match '[*?]') { [Windows.Automation.Condition]::TrueCondition } else { New-Object Windows.Automation.PropertyCondition $AE::NameProperty, $name }
  if ($type) { $cond = New-Object Windows.Automation.AndCondition $cond, (New-Object Windows.Automation.PropertyCondition $AE::ControlTypeProperty, ([Windows.Automation.ControlType]::$type)) }
  foreach ($w in Tops) { foreach ($e in $w.FindAll('Descendants', $cond)) { $c = $e.Current; if ($c.Name -like $name -and -not $c.IsOffscreen -and $c.BoundingRectangle.Width -gt 0) { return $e } } }
}
function See($name, $type, $seconds = 40) { Until "$type '$name'" { Find $name $type } $seconds }
function ClickAt($x, $y, $ms = 550) { [In]::Glide([int]$x, [int]$y, $ms); Start-Sleep -Milliseconds 160; [In]::Down(); Start-Sleep -Milliseconds 60; [In]::Up() }
# Waits until the element is enabled and has stopped moving, as a person would.
function Still($name, $type) { $script:last = $null; Until "still $type '$name'" { $e = Find $name $type; if ($e -and $e.Current.IsEnabled) { $r = "$($e.Current.BoundingRectangle)"; if ($r -eq $script:last) { return $e }; $script:last = $r }; Start-Sleep -Milliseconds 250; $null } }
function Press($name, $type, $ms = 550) { $e = Still $name $type; $r = $e.Current.BoundingRectangle; ClickAt ($r.X + $r.Width / 2) ($r.Y + $r.Height / 2) $ms; Log "press $name $r" }
function Dte { [Runtime.InteropServices.Marshal]::GetActiveObject('VisualStudio.DTE.18.0') }
$HasText = New-Object Windows.Automation.PropertyCondition $AE::IsTextPatternAvailableProperty, $true
function Texts { foreach ($w in Tops) { foreach ($e in $w.FindAll('Descendants', $HasText)) { if (-not $e.Current.IsOffscreen) { $e } } } }
# Where a piece of the code is on the screen.
function Code($text, $seconds = 40) { Until "code '$text'" { foreach ($e in Texts) { try { $r = $e.GetCurrentPattern([Windows.Automation.TextPattern]::Pattern).DocumentRange.FindText($text, $false, $false); if ($r) { $b = @($r.GetBoundingRectangles()); if ($b.Count) { return $b[0] } } } catch {} } } $seconds }
function Reads($text) { foreach ($e in Texts) { try { if ($e.GetCurrentPattern([Windows.Automation.TextPattern]::Pattern).DocumentRange.GetText(-1) -match $text) { return $true } } catch {} }; $false }
$VK = @{ Enter = 13; Esc = 27; Ctrl = 17; Shift = 16; Alt = 18; Home = 36; End = 35; Down = 40; S = 83; Back = 8 }
