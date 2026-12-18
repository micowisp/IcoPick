param(
  [string]$Exe = (Join-Path $PSScriptRoot "..\dist\IcoPick.exe"),
  [string]$OutDir = (Join-Path $PSScriptRoot "..\_scratch\smoke")
)
# End-to-end GUI smoke test for IcoPick (run on an interactive 1920x1080 desktop at 100% DPI).
$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System; using System.Text; using System.Runtime.InteropServices;
public class Smoke {
 public delegate bool CB(IntPtr h, IntPtr l);
 [DllImport("user32.dll")] public static extern bool EnumWindows(CB cb, IntPtr l);
 [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr parent, CB cb, IntPtr l);
 [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
 [DllImport("user32.dll",CharSet=CharSet.Unicode)] public static extern int GetClassName(IntPtr h,StringBuilder sb,int n);
 [DllImport("user32.dll",CharSet=CharSet.Unicode)] public static extern int GetWindowText(IntPtr h,StringBuilder sb,int n);
 [DllImport("user32.dll")] public static extern int GetDlgCtrlID(IntPtr h);
 [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
 [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h,uint msg,IntPtr wp,IntPtr lp);
 [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr h,uint msg,IntPtr wp,string lp);
 [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr h,uint msg,IntPtr wp,IntPtr lp);
 [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
 public static IntPtr FindTop(uint pid,string cls,bool visOnly){
  IntPtr found=IntPtr.Zero;
  EnumWindows((h,l)=>{ uint p; GetWindowThreadProcessId(h,out p); if(p!=pid) return true; if(visOnly && !IsWindowVisible(h)) return true; var sb=new StringBuilder(64); GetClassName(h,sb,64); if(sb.ToString()==cls){ found=h; return false; } return true; }, IntPtr.Zero);
  return found;
 }
 public static IntPtr FindByTitle(string title,bool visOnly){
  IntPtr found=IntPtr.Zero;
  EnumWindows((h,l)=>{ if(visOnly && !IsWindowVisible(h)) return true; var sb=new StringBuilder(128); GetWindowText(h,sb,128); if(sb.ToString()==title){ found=h; return false; } return true; }, IntPtr.Zero);
  return found;
 }
 public static IntPtr FindChild(IntPtr dlg,int id,string cls){
  IntPtr found=IntPtr.Zero;
  EnumChildWindows(dlg,(h,l)=>{ if(GetDlgCtrlID(h)==id){ var sb=new StringBuilder(64); GetClassName(h,sb,64); if(sb.ToString()==cls){ found=h; return false; } } return true; }, IntPtr.Zero);
  return found;
 }
}
"@
[Smoke]::SetProcessDPIAware() | Out-Null
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$fixtures = Join-Path $PSScriptRoot "fixtures"
$failures = New-Object System.Collections.Generic.List[string]

function Check($name, $ok) {
  if ($ok) { Write-Host "[PASS] $name" } else { Write-Host "[FAIL] $name"; $failures.Add($name) }
}
function Click($h, $x, $y, $wait) {
  $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF))
  [Smoke]::PostMessage($h, 0x0201, [IntPtr]1, $lp) | Out-Null
  Start-Sleep -Milliseconds 70
  [Smoke]::PostMessage($h, 0x0202, [IntPtr]0, $lp) | Out-Null
  Start-Sleep -Milliseconds $wait
}
function Drag($h, $x1, $y1, $x2, $y2) {
  $lp1 = [IntPtr](($y1 -shl 16) -bor ($x1 -band 0xFFFF))
  [Smoke]::PostMessage($h, 0x0201, [IntPtr]1, $lp1) | Out-Null
  Start-Sleep -Milliseconds 50
  for ($i = 1; $i -le 6; $i++) {
    $mx = [int]($x1 + ($x2 - $x1) * $i / 6)
    $my = [int]($y1 + ($y2 - $y1) * $i / 6)
    $lp = [IntPtr](($my -shl 16) -bor ($mx -band 0xFFFF))
    [Smoke]::PostMessage($h, 0x0200, [IntPtr]0, $lp) | Out-Null
    Start-Sleep -Milliseconds 25
  }
  $lp2 = [IntPtr](($y2 -shl 16) -bor ($x2 -band 0xFFFF))
  [Smoke]::PostMessage($h, 0x0202, [IntPtr]0, $lp2) | Out-Null
}
function FillDialog($procId, $path) {
  $dlg = [Smoke]::FindTop($procId, "#32770", $true)
  if ($dlg -eq [IntPtr]::Zero) { return $false }
  $edit = [Smoke]::FindChild($dlg, 1001, "Edit")
  if ($edit -eq [IntPtr]::Zero) { $edit = [Smoke]::FindChild($dlg, 1148, "Edit") }
  $btn = [Smoke]::FindChild($dlg, 1, "Button")
  if ($edit -eq [IntPtr]::Zero -or $btn -eq [IntPtr]::Zero) { return $false }
  [Smoke]::SendMessage($edit, 0x000C, [IntPtr]::Zero, $path) | Out-Null
  Start-Sleep -Milliseconds 250
  [Smoke]::SendMessage($btn, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
  Start-Sleep -Milliseconds 700
  $dlg2 = [Smoke]::FindTop($procId, "#32770", $true)
  if ($dlg2 -ne [IntPtr]::Zero) {
    $yes = [Smoke]::FindChild($dlg2, 6, "Button")
    if ($yes -ne [IntPtr]::Zero) { [Smoke]::SendMessage($yes, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null }
  }
  Start-Sleep -Milliseconds 900
  return $true
}
function WaitMain($procId, $timeoutMs = 4000) {
  $sw = [System.Diagnostics.Stopwatch]::StartNew()
  while ($sw.ElapsedMilliseconds -lt $timeoutMs) {
    $h = [Smoke]::FindTop($procId, "IcoPickMain", $true)
    if ($h -ne [IntPtr]::Zero) { return $h }
    Start-Sleep -Milliseconds 40
  }
  return [IntPtr]::Zero
}
function Kill-All {
  Get-Process -Name IcoPick -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 250
}

if (-not (Test-Path $Exe)) { Write-Host "missing exe: $Exe"; exit 2 }
Kill-All

# 1. Embedded PE resources: version info and icon group.
$vi = [System.Diagnostics.FileVersionInfo]::GetVersionInfo((Resolve-Path $Exe).Path)
Check "exe FileVersion 1.2.0.0" ($vi.FileVersion -eq "1.2.0.0")
Check "exe ProductName IcoPick" ($vi.ProductName -eq "IcoPick")

# 2. Import ICO via open dialog, then export PNG.
$p = Start-Process -FilePath $Exe -PassThru
$main = WaitMain $p.Id
Check "window starts" ($main -ne [IntPtr]::Zero)
if ($main -ne [IntPtr]::Zero) {
  Click $main 130 180 900
  $ok = FillDialog ([uint32]$p.Id) (Join-Path $fixtures "test.ico")
  Check "open dialog accepts ICO" $ok
  $outPng = Join-Path $OutDir "out_import.png"
  Remove-Item $outPng -ErrorAction SilentlyContinue
  Click $main 464 128 900
  $ok = FillDialog ([uint32]$p.Id) $outPng
  $sigOk = $false
  if (Test-Path $outPng) {
    $b = [System.IO.File]::ReadAllBytes($outPng)
    $sigOk = ($b.Length -gt 100 -and $b[0] -eq 0x89 -and $b[1] -eq 0x50 -and $b[2] -eq 0x4E -and $b[3] -eq 0x47)
  }
  Check "imported ICO exports PNG" ($ok -and $sigOk)
  Click $main 130 180 900
  $ok = FillDialog ([uint32]$p.Id) (Join-Path $fixtures "qrcap.png")
  Check "open dialog accepts PNG" $ok
  Set-Clipboard -Value "sentinel"
  Click $main 464 86 150
  $decoded = $false
  $swScan = [System.Diagnostics.Stopwatch]::StartNew()
  while ($swScan.ElapsedMilliseconds -lt 5000) {
    if ((Get-Clipboard) -eq "capture-test-42") { $decoded = $true; break }
    Start-Sleep -Milliseconds 80
  }
  Check "imported QR image decodes to clipboard" $decoded
  Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 300
}

# 3. Capture-screen QR decode (all drag directions are covered by unit tests; here diagonal down-right).
$qr = Start-Process powershell -ArgumentList "-NoProfile", "-File", (Join-Path $PSScriptRoot "showqr.ps1"), (Join-Path $fixtures "qrcap.png") -PassThru
$qrReady = $false
$sw = [System.Diagnostics.Stopwatch]::StartNew()
while ($sw.ElapsedMilliseconds -lt 10000) {
  if ([Smoke]::FindByTitle("IcoPickQRTest", $true) -ne [IntPtr]::Zero) { $qrReady = $true; break }
  Start-Sleep -Milliseconds 50
}
Check "QR test window visible" $qrReady
Start-Sleep -Milliseconds 600
$p = Start-Process -FilePath $Exe -PassThru
$main = WaitMain $p.Id
if ($main -ne [IntPtr]::Zero) {
  Set-Clipboard -Value "sentinel"
  Click $main 464 86 500
  $cap = [Smoke]::FindTop([uint32]$p.Id, "IcoPickCapture", $true)
  $hint = [Smoke]::FindTop([uint32]$p.Id, "IcoPickCaptureHint", $true)
  Check "capture overlay + hint visible" ($cap -ne [IntPtr]::Zero -and $hint -ne [IntPtr]::Zero)
  if ($cap -ne [IntPtr]::Zero) {
    Drag $cap 60 60 500 500
    Start-Sleep -Milliseconds 1200
    $clip = Get-Clipboard
    Check "capture decodes QR to clipboard" ($clip -eq "capture-test-42")
    if ($clip -ne "capture-test-42") {
      Write-Host "  got clipboard=[$clip] qrExited=$($qr.HasExited) qrHwnd=$($qr.MainWindowHandle)"
      $bmp = New-Object System.Drawing.Bitmap 1920, 1080
      $g = [System.Drawing.Graphics]::FromImage($bmp)
      $g.CopyFromScreen(0, 0, 0, 0, (New-Object System.Drawing.Size 1920, 1080))
      $bmp.Save((Join-Path $OutDir "capture_fail.png"), [System.Drawing.Imaging.ImageFormat]::Png)
      $g.Dispose(); $bmp.Dispose()
    }
  }
}
Stop-Process -Id $qr.Id -Force -ErrorAction SilentlyContinue
Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 300

# 4. Unsupported file shows toast window.
$bad = Join-Path $OutDir "bad.txt"
Set-Content -Path $bad -Value "not an icon or image" -Encoding ASCII
$p = Start-Process -FilePath $Exe -ArgumentList $bad -PassThru
$main = WaitMain $p.Id
Start-Sleep -Milliseconds 1100
$toast = [Smoke]::FindTop([uint32]$p.Id, "IcoPickToast", $true)
Check "unsupported file toast" ($toast -ne [IntPtr]::Zero)
# 5. Single instance: second launch exits, first stays.
$p2 = Start-Process -FilePath $Exe -ArgumentList $bad -PassThru
Start-Sleep -Milliseconds 900
$p2.Refresh()
Check "single instance" ($p2.HasExited -and -not $p.HasExited)
Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
Stop-Process -Id $p2.Id -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 300

Kill-All
if ($failures.Count -gt 0) {
  Write-Host ("FAILED: " + ($failures -join ", "))
  exit 1
}
Write-Host "ALL GUI SMOKE TESTS PASSED"
exit 0
