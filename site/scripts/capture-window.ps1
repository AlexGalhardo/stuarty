# Opens the desktop app on one screen, photographs its own window and closes it. Used by capture-landing.ts; Windows only.
# The window is drawn by PrintWindow, so it needs no focus, may be larger than the monitor and the mouse never moves.
param(
	[Parameter(Mandatory)][string]$Exe,
	[Parameter(Mandatory)][string]$Out,
	[string]$Route = "home",
	[switch]$Light,
	# "x,y;x,y,text": left clicks in pixels of the client area, sent after the window loads; a text is typed after its click.
	[string]$Clicks = "",
	[int]$Width = 1600,
	[int]$Height = 1000,
	# Long enough for the toast of the pending approvals to leave.
	[int]$Seconds = 12
)
$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class Win {
	public struct RECT { public int Left, Top, Right, Bottom; }
	[DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
	[DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
	[DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr h, out RECT r);
	[DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);
	[DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr h, IntPtr hdc, uint flags);
	[DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int command);
	[DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint msg, IntPtr w, IntPtr l);
}
"@
[void][Win]::SetProcessDPIAware()

$arguments = @("--route", $Route)
if ($Light) { $arguments += "--light" }
$app = Start-Process -FilePath $Exe -ArgumentList $arguments -PassThru
try {
	for ($i = 0; $i -lt 100 -and $app.MainWindowHandle -eq 0; $i++) {
		Start-Sleep -Milliseconds 200
		$app.Refresh()
	}
	$handle = $app.MainWindowHandle
	if ($handle -eq 0) { throw "the app opened no window" }

	# A window larger than the monitor opens maximized: restore it before the resize.
	Start-Sleep -Seconds 3
	[void][Win]::ShowWindow($handle, 9) # SW_RESTORE
	Start-Sleep -Milliseconds 500
	$window = New-Object Win+RECT
	$client = New-Object Win+RECT
	[void][Win]::GetWindowRect($handle, [ref]$window)
	[void][Win]::GetClientRect($handle, [ref]$client)
	$extraWidth = ($window.Right - $window.Left) - $client.Right
	$extraHeight = ($window.Bottom - $window.Top) - $client.Bottom
	# SWP_NOZORDER | SWP_NOACTIVATE | SWP_NOSENDCHANGING: the last one lets the window exceed the monitor.
	[void][Win]::SetWindowPos($handle, [IntPtr]::Zero, 0, 0, $Width + $extraWidth, $Height + $extraHeight, 0x0414)
	Start-Sleep -Seconds $Seconds

	foreach ($click in $Clicks.Split(";", [StringSplitOptions]::RemoveEmptyEntries)) {
		$x, $y, $text = $click.Split(",", 3)
		$x = [int]$x
		$y = [int]$y
		$point = [IntPtr](($y -shl 16) -bor $x)
		[void][Win]::PostMessage($handle, 0x0200, [IntPtr]::Zero, $point) # WM_MOUSEMOVE
		Start-Sleep -Milliseconds 150
		[void][Win]::PostMessage($handle, 0x0201, [IntPtr]1, $point) # WM_LBUTTONDOWN
		Start-Sleep -Milliseconds 80
		[void][Win]::PostMessage($handle, 0x0202, [IntPtr]::Zero, $point) # WM_LBUTTONUP
		Start-Sleep -Milliseconds 600
		foreach ($character in [char[]]"$text") {
			[void][Win]::PostMessage($handle, 0x0102, [IntPtr][int]$character, [IntPtr]1) # WM_CHAR
			Start-Sleep -Milliseconds 15
		}
		Start-Sleep -Seconds 1
	}

	[void][Win]::GetClientRect($handle, [ref]$client)
	if ($client.Right -ne $Width -or $client.Bottom -ne $Height) { throw "the window is $($client.Right)x$($client.Bottom), not ${Width}x$Height" }
	$bitmap = New-Object System.Drawing.Bitmap $Width, $Height
	$graphics = [System.Drawing.Graphics]::FromImage($bitmap)
	$hdc = $graphics.GetHdc()
	# PW_CLIENTONLY | PW_RENDERFULLCONTENT: the second one is what captures a GPU-drawn window.
	$drawn = [Win]::PrintWindow($handle, $hdc, 3)
	$graphics.ReleaseHdc($hdc)
	if (-not $drawn) { throw "PrintWindow failed" }
	$bitmap.Save($Out, [System.Drawing.Imaging.ImageFormat]::Png)
	$graphics.Dispose()
	$bitmap.Dispose()
} finally {
	if (-not $app.HasExited) { Stop-Process -Id $app.Id -Force -Confirm:$false }
}
