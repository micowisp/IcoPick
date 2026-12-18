param([string]$Image)
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System; using System.Runtime.InteropServices;
public class QrWin {
 [DllImport("kernel32.dll")] public static extern IntPtr GetConsoleWindow();
 [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int cmd);
}
"@
$console = [QrWin]::GetConsoleWindow()
if ($console -ne [IntPtr]::Zero) { [QrWin]::ShowWindow($console, 0) | Out-Null }
$form = New-Object System.Windows.Forms.Form
$form.FormBorderStyle = 'None'
$form.StartPosition = 'Manual'
$form.Location = New-Object System.Drawing.Point(80, 80)
$form.Size = New-Object System.Drawing.Size(400, 400)
$form.Text = 'IcoPickQRTest'
$form.TopMost = $true
$form.ShowInTaskbar = $false
$img = [System.Drawing.Image]::FromFile($Image)
$form.BackgroundImage = $img
$form.BackgroundImageLayout = 'Stretch'
$form.Add_Shown({
  $form.Activate()
  $form.TopMost = $true
  $form.Refresh()
})
[System.Windows.Forms.Application]::Run($form)
