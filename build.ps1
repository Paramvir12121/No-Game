# Build No-Game on Windows.
#   .\build.ps1                 test + build dist\NoGame.exe
#   .\build.ps1 -Installer      also build the installer (needs NSIS's makensis on PATH)
#   .\build.ps1 -Version 1.2.0  set the version
# Requires Go and a C compiler for Fyne (e.g. MSYS2 mingw-w64 gcc on PATH).
param([string]$Version = "0.1.0", [switch]$Installer, [switch]$SkipTests)
$ErrorActionPreference = "Stop"
$env:CGO_ENABLED = "1"

if (-not (Get-Command gcc -ErrorAction SilentlyContinue)) {
    throw "gcc not found. Install MSYS2 (https://www.msys2.org) and run: pacman -S mingw-w64-ucrt-x86_64-gcc, then add C:\msys64\ucrt64\bin to PATH."
}
if (-not $SkipTests) {
    go vet ./...
    if ($LASTEXITCODE -ne 0) { exit 1 }
    go test ./...
    if ($LASTEXITCODE -ne 0) { exit 1 }
}
New-Item -ItemType Directory -Force dist | Out-Null
# Fyne's screen-reader support (-tags accessibility) stays off: in Fyne
# 2.8.1 it crashes the app when the controls shown change (a session
# starting). See docs\fyne-proposal\CRASH.md.
go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=$Version" -o dist\NoGame.exe .\cmd\nogame
if ($LASTEXITCODE -ne 0) { exit 1 }
Write-Host "Built dist\NoGame.exe"
if ($Installer) {
    Push-Location build\windows
    makensis -V2 "-DVERSION=$Version" installer.nsi
    $code = $LASTEXITCODE
    Pop-Location
    if ($code -ne 0) { exit 1 }
    Write-Host "Built dist\NoGame-$Version-setup.exe"
}
