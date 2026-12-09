# Builds the phone's Go core (package mobile) into
# android/app/libs/nogame-core.aar, which the app needs, as CI does. Run it
# from the repository, in PowerShell, again whenever the Go code changes:
#
#     powershell -ExecutionPolicy Bypass -File android\build-core.ps1
#
# It needs:
# - Go (https://go.dev/dl/), on the PATH.
# - The Android NDK: Android Studio > Tools > SDK Manager > SDK Tools >
#   "NDK (Side by side)".
# - Java: Android Studio's own (found by itself), or JAVA_HOME.
#
# Instead of building it, you can download the one CI built, from the
# "android-test" pre-release (nogame-core.aar), into android\app\libs.

$ErrorActionPreference = "Stop"
$gomobile = "v0.0.0-20261117202452-47699113848a" # the version CI uses (.github/workflows/ci.yml)
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw "Go isn't installed (or not on the PATH): https://go.dev/dl/" }
if (-not $env:ANDROID_HOME) { $env:ANDROID_HOME = Join-Path $env:LOCALAPPDATA "Android\Sdk" }
$ndk = Get-ChildItem (Join-Path $env:ANDROID_HOME "ndk") -Directory -ErrorAction SilentlyContinue | Sort-Object Name | Select-Object -Last 1
if (-not $ndk) { throw "No Android NDK in $env:ANDROID_HOME\ndk: install it in Android Studio's SDK Manager (SDK Tools, NDK (Side by side))." }
$env:ANDROID_NDK_HOME = $ndk.FullName
if (-not $env:JAVA_HOME) {
    $jbr = "C:\Program Files\Android\Android Studio\jbr"
    if (Test-Path $jbr) { $env:JAVA_HOME = $jbr } else { throw "Set JAVA_HOME to a JDK (Android Studio's jbr folder will do)." }
}
$env:PATH = "$env:JAVA_HOME\bin;$(go env GOPATH)\bin;$env:PATH"

go install "golang.org/x/mobile/cmd/gomobile@$gomobile" "golang.org/x/mobile/cmd/gobind@$gomobile"
# gomobile needs golang.org/x/mobile in go.mod while it binds: put
# go.mod and go.sum back as they were afterwards.
Copy-Item go.mod go.mod.keep; Copy-Item go.sum go.sum.keep
try {
    go get "golang.org/x/mobile/bind@$gomobile"
    gomobile init
    New-Item -ItemType Directory -Force android\app\libs | Out-Null
    gomobile bind -target=android/arm64,android/amd64 -androidapi 29 -javapkg app.nogame -o android\app\libs\nogame-core.aar ./mobile
    if ($LASTEXITCODE -ne 0) { throw "gomobile bind failed" }
} finally {
    Move-Item -Force go.mod.keep go.mod; Move-Item -Force go.sum.keep go.sum
}
Write-Host "Built android\app\libs\nogame-core.aar"
