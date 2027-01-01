param($Name, $Id, $Setup)
$ErrorActionPreference = "Stop"; $bad = 0
$p = Start-Process $Setup -ArgumentList "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART" -Wait -PassThru
if ($p.ExitCode -ne 0) { Write-Output "FAIL: $Name does not install ($($p.ExitCode))"; exit 1 }
$exe = Join-Path $env:ProgramFiles "$Name\$Id.exe"
if (!(Test-Path "$env:ProgramData\Microsoft\Windows\Start Menu\Programs\$Name.lnk")) { Write-Output "FAIL: $Name is not in the Start menu"; $bad = 1 }
$app = Start-Process $exe -PassThru
Start-Sleep 9
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type @"
using System; using System.Runtime.InteropServices;
public static class W { [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l); }
"@
$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
$bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
[System.Drawing.Graphics]::FromImage($bmp).CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
$bmp.Save((Join-Path (Get-Location) "pictures\$Id.png"))
$app.Refresh()
if ($app.HasExited) { Write-Output "FAIL: $Name ended by itself ($($app.ExitCode))"; $bad = 1 }
$engine = Get-Process vpn-engine -ErrorAction SilentlyContinue
if (!$engine) { Write-Output "FAIL: $Name has no engine"; $bad = 1 }
$again = Start-Process $exe -PassThru; if (!$again.WaitForExit(6000)) { Write-Output "FAIL: $Name runs twice"; $bad = 1; $again.Kill() }
if (!$app.HasExited) { [void][W]::PostMessage($app.MainWindowHandle, 0x10, 0, 0); if (!$app.WaitForExit(12000)) { Write-Output "FAIL: $Name does not close"; $bad = 1; $app.Kill() } }
Start-Sleep 1
if (Get-Process vpn-engine -ErrorAction SilentlyContinue) { Write-Output "FAIL: the engine of $Name stays"; $bad = 1; Get-Process vpn-engine | Stop-Process -Force }
$u = Start-Process (Join-Path $env:ProgramFiles "$Name\unins000.exe") -ArgumentList "/VERYSILENT" -Wait -PassThru
Start-Sleep 2
if (Test-Path $exe) { Write-Output "FAIL: $Name does not uninstall"; $bad = 1 }
if (!$bad) { Write-Output "ok: $Name" }
exit $bad
