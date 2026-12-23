param(
    [Parameter(Mandatory = $true)][string]$Apk,
    [switch]$Install,
    [switch]$SkipSignature,
    [string]$Package = "com.xhtt.app.fzjh",
    [int]$ReadyTimeoutSec = 30
)

$ErrorActionPreference = "Stop"

function Fail([string]$Message) { throw "[verify-singleplayer] $Message" }
function Log([string]$Message) { Write-Host "[verify-singleplayer] $Message" }

if (-not (Test-Path $Apk -PathType Leaf)) { Fail "APK not found: $Apk" }
Add-Type -AssemblyName System.IO.Compression.FileSystem
$zip = [System.IO.Compression.ZipFile]::OpenRead((Resolve-Path $Apk))
try {
    $names = @($zip.Entries | ForEach-Object FullName)
} finally {
    $zip.Dispose()
}
foreach ($required in @(
    "AndroidManifest.xml", "classes.dex", "assets/ff-protocol.json",
    "lib/arm64-v8a/libffserver.so"
)) {
    if ($names -notcontains $required) { Fail "missing $required (not a Go single-player APK)" }
}
foreach ($forbidden in @(
    "assets/jhserver.zip", "assets/fz_stamp_py.txt", "assets/fz_stamp_jh.txt",
    "lib/arm64-v8a/libpybin.so"
)) {
    if ($names -contains $forbidden) { Fail "Python payload remains: $forbidden" }
}
$duplicates = $names | Group-Object | Where-Object Count -gt 1
if ($duplicates) { Fail "duplicate ZIP entries: $($duplicates.Name -join ', ')" }

$buildTools = $env:ANDROID_BUILD_TOOLS
if (-not $buildTools -and $env:ANDROID_HOME) {
    $candidate = Get-ChildItem (Join-Path $env:ANDROID_HOME "build-tools") -Directory -ErrorAction SilentlyContinue |
        Sort-Object Name -Descending | Select-Object -First 1
    if ($candidate) { $buildTools = $candidate.FullName }
}
if ($SkipSignature) {
    Log "signature/alignment checks skipped (-SkipSignature)"
} elseif ($buildTools) {
    $apksigner = Join-Path $buildTools "apksigner.bat"
    $zipalign = Join-Path $buildTools "zipalign.exe"
    if (Test-Path $apksigner) {
        & $apksigner verify $Apk
        if ($LASTEXITCODE -ne 0) { Fail "apksigner verify failed" }
    }
    if (Test-Path $zipalign) {
        & $zipalign -c -P 16 4 $Apk
        if ($LASTEXITCODE -ne 0) { Fail "zipalign check failed" }
    }
} else {
    Log "ANDROID_BUILD_TOOLS/ANDROID_HOME not set; skipping signature/alignment tools"
}
Log "static APK checks passed"

if (-not $Install) {
    Log "pass -Install to run adb install/start/health acceptance"
    return
}
if (-not (Get-Command adb -ErrorAction SilentlyContinue)) { Fail "adb not found" }
& adb install -r $Apk
if ($LASTEXITCODE -ne 0) { Fail "adb install failed" }
& adb shell am force-stop $Package
& adb shell monkey -p $Package -c android.intent.category.LAUNCHER 1 | Out-Null
Log "waiting for the embedded Go server"
$deadline = (Get-Date).AddSeconds($ReadyTimeoutSec)
$ready = $false
while ((Get-Date) -lt $deadline) {
    & adb forward tcp:7901 tcp:7901 | Out-Null
    try {
        $health = Invoke-RestMethod -Uri "http://127.0.0.1:7901/healthz" -TimeoutSec 2
        if ($health.status -eq "ok") { $ready = $true; break }
    } catch { }
    Start-Sleep -Seconds 1
}
if (-not $ready) {
    & adb logcat -d -s ff-server-launch ff-backend | Select-Object -Last 40
    Fail "embedded server did not answer /healthz within $ReadyTimeoutSec s"
}
$pidOutput = (& adb shell pidof $Package).Trim()
if (-not $pidOutput) { Fail "client process is not running" }
Log "install/start acceptance passed: pid=$pidOutput health=ok"
