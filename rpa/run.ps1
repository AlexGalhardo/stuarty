# Builds the server, the desktop app and the robot, then opens the robot.
#   .\rpa\run.ps1                          the window
#   .\rpa\run.ps1 run                      every scenario, real mouse and keyboard
#   .\rpa\run.ps1 run --only video,sound   some of them
#   .\rpa\run.ps1 list
$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot
$cargo = Join-Path $env:USERPROFILE ".cargo\bin\cargo.exe"
if (-not (Test-Path $cargo)) { $cargo = "cargo" }
# A portable MSVC needs its environment; a Visual Studio install does not.
$msvc = Join-Path $env:LOCALAPPDATA "rust-setup\msvc\setup_x64.bat"
$prefix = if (Test-Path $msvc) { "`"$msvc`" >nul && " } else { "" }

function Invoke-Build([string]$What, [string]$Folder, [string]$Command) {
	Write-Host "Building $What..."
	Push-Location (Join-Path $repo $Folder)
	try {
		cmd /c "$prefix$Command"
		if ($LASTEXITCODE -ne 0) { throw "building $What failed" }
	} finally {
		Pop-Location
	}
}

Invoke-Build "the server" "." "go build -o rpa\target\bin\stuarty.exe ./web/cmd/app"
Invoke-Build "the capture helper" "capture" "`"$cargo`" build"
Copy-Item -Force (Join-Path $repo "capture\target\debug\stuarty-capture.exe") (Join-Path $repo "rpa\target\bin\stuarty-capture.exe")
Invoke-Build "the desktop app" "desktop\app" "`"$cargo`" build"
Invoke-Build "the robot" "rpa" "`"$cargo`" build --release"

Set-Location $repo
& (Join-Path $repo "rpa\target\release\stuarty-rpa.exe") @args
exit $LASTEXITCODE
