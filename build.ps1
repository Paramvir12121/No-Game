# Build No-Game on Windows.
#   .\build.ps1                 test + build dist\NoGame.exe
#   .\build.ps1 -Installer      also build the installer (needs NSIS's makensis on PATH)
#   .\build.ps1 -Version 1.2.0  set the version (the app's, and its file properties')
#   .\build.ps1 -Store          build for the Microsoft Store instead: dist\store\,
#                               an app that leaves updates to the Store
# Signing: set NOGAME_SIGN to a signing command that takes the file to
# sign as its last argument (docs\RELEASING.md); the app, the installer
# and its uninstaller are then signed. Unset, nothing is signed.
# Requires Go and a C compiler for Fyne (e.g. MSYS2 mingw-w64 gcc on PATH).
param([string]$Version = "0.1.0", [switch]$Installer, [switch]$SkipTests, [switch]$Store)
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

$out = "dist"
$ldflags = "-H windowsgui -s -w -X main.version=$Version"
$suffix = ""
if ($Store) {
    $out = "dist\store"
    $ldflags += " -X nogame/internal/update.Channel=store"
    $suffix = "-store"
}
New-Item -ItemType Directory -Force $out | Out-Null
$exe = Join-Path (Resolve-Path $out) "NoGame.exe"

# Signing goes through sign.cmd, which runs NOGAME_SIGN when it is used:
# the command (and anything secret in it) stays out of files and logs.
$signCmd = $null
if ($env:NOGAME_SIGN) {
    $signCmd = Join-Path (Resolve-Path "dist") "sign.cmd"
    Set-Content -Encoding ascii $signCmd "@echo off`r`n%NOGAME_SIGN% %1`r`nexit /b %errorlevel%"
}
function Sign([string]$file) {
    if (-not $signCmd) { return }
    & cmd /c "`"$signCmd`" `"$file`""
    if ($LASTEXITCODE -ne 0) { throw "signing $file failed" }
    Write-Host "Signed $file"
}

# The version in the file's properties (and Apps & features): the icon and
# manifest resource made again with it for this build, then put back as
# committed.
$syso = "cmd\nogame\rsrc_windows_amd64.syso"
$kept = "$syso.kept"
Copy-Item $syso $kept -Force
try {
    Push-Location cmd\nogame
    try {
        # The tool runs here: built for this computer, whatever GOOS the app is built for.
        $goos, $goarch = $env:GOOS, $env:GOARCH
        $env:GOOS, $env:GOARCH = $null, $null
        try {
            go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --out rsrc --arch amd64 --product-version $Version --file-version $Version
        } finally { $env:GOOS, $env:GOARCH = $goos, $goarch }
        if ($LASTEXITCODE -ne 0) { exit 1 }
    } finally { Pop-Location }
    # Fyne's screen-reader support (-tags accessibility) stays off: in Fyne
    # 2.8.1 it crashes the app when the controls shown change (a session
    # starting). See docs\fyne-proposal\CRASH.md.
    go build -trimpath -ldflags $ldflags -o $exe .\cmd\nogame
    if ($LASTEXITCODE -ne 0) { exit 1 }
} finally {
    Move-Item $kept $syso -Force
}
Sign $exe
Write-Host "Built $exe"

if ($Installer) {
    $setup = Join-Path (Resolve-Path "dist") "NoGame-$Version$suffix-setup.exe"
    $nsisArgs = @("-V2", "-DVERSION=$Version", "-DEXE=$exe", "-DOUTFILE=$setup")
    if ($signCmd) { $nsisArgs += "-DSIGNCMD=$signCmd" } # signs the uninstaller and the installer
    Push-Location build\windows
    makensis @nsisArgs installer.nsi
    $code = $LASTEXITCODE
    Pop-Location
    if ($code -ne 0) { exit 1 }
    Write-Host "Built $setup"
}
