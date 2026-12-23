param(
    [string]$BaseApk = "third_party/official/base.apk",
    [string]$OutDir = "dist",
    [string]$Ndk = $env:ANDROID_NDK_HOME,
    [string]$BuildTools = $env:ANDROID_BUILD_TOOLS,
    [string]$Keystore = (Join-Path $HOME ".fzjh/keystore/gm-debug.keystore"),
    [string]$KsPass = "android",
    [string]$KeyPass = "android",
    [string]$KeyAlias = "gmdebug",
    [switch]$SkipUpdateCheck
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

function Log([string]$Message) { Write-Host "[ff-go-backend] $Message" }

if (-not (Test-Path $BaseApk)) {
    throw "official baseline APK not found: $BaseApk (put the official 2.1.02 apk here)"
}
if (-not $Ndk) {
    $Ndk = "F:/Android/sdk/ndk/29.0.14206865"
}
if (-not $BuildTools) {
    $BuildTools = "F:/Android/sdk/build-tools/37.0.0"
}
$zipalign = Join-Path $BuildTools "zipalign.exe"
$apksigner = Join-Path $BuildTools "apksigner.bat"
foreach ($tool in @($zipalign, $apksigner, $Keystore)) {
    if (-not (Test-Path $tool)) { throw "required tool/key not found: $tool" }
}

$cacheRoot = "third_party/official/hotupdate"
$OutDirAbs = [IO.Path]::GetFullPath((Join-Path $root $OutDir))
New-Item -ItemType Directory -Force -Path $OutDirAbs | Out-Null

# 1. resolve the newest official hot update; reuse the verified local cache.
Log "checking official hot-update version"
$updateJson = go run ./tools/officialupdate -hotver 0 -cache $cacheRoot 2>$null | Out-String | ConvertFrom-Json
if ($LASTEXITCODE -ne 0) { throw "officialupdate failed" }
if (-not $updateJson.path) {
    throw "official update check did not return a package path"
}
$updatePackage = $updateJson.path
$version = [int64]$updateJson.version
$md5 = [string]$updateJson.md5
Log "hot update: version=$version md5=$md5 cached=$($updateJson.cached)"

$stage = "build/singleplayer/stage"
if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
New-Item -ItemType Directory -Force -Path $stage | Out-Null

# 2. base APK -> staging.
Log "extracting official baseline APK"
tar -xf $BaseApk -C $stage

# 3. overlay the full MZIP hot update at assets/res and assets/src.
Log "overlaying official hot update assets"
go run ./tools/mzip -in $updatePackage -out $stage -prefix assets -only all

# 4. project modification layer (after hot update). This suppresses the
#    official external update check for the offline build.
Log "applying single-player update-layer patch"
$updateLua = Join-Path $stage "assets/src/app/views/UpdateLayer.lua"
go run ./tools/luacrypt -mode encrypt `
    -in "overlays/singleplayer/src/app/views/UpdateLayer.lua" `
    -out $updateLua `
    -replace-old 'if list.data[1].canUpdate ==' `
    -replace-new 'if false then --'
if ($LASTEXITCODE -ne 0) { throw "luacrypt failed" }

# 5. remove the Python runtime and embed the Go shim/server.
Log "embedding ff-go-backend Go server"
Remove-Item -Recurse -Force (Join-Path $stage "lib/armeabi-v7a") -ErrorAction SilentlyContinue
Remove-Item -Force (Join-Path $stage "assets/jhserver.zip") -ErrorAction SilentlyContinue
Remove-Item -Force (Join-Path $stage "assets/fz_stamp_py.txt") -ErrorAction SilentlyContinue
Remove-Item -Force (Join-Path $stage "assets/fz_stamp_jh.txt") -ErrorAction SilentlyContinue
Remove-Item -Force (Join-Path $stage "lib/arm64-v8a/libpybin.so") -ErrorAction SilentlyContinue
Remove-Item -Force (Join-Path $stage "lib/x86_64/libpybin.so") -ErrorAction SilentlyContinue
Remove-Item -Force (Join-Path $stage "lib/arm64-v8a/libffserver.so") -ErrorAction SilentlyContinue
Remove-Item -Force (Join-Path $stage "lib/x86_64/libffserver.so") -ErrorAction SilentlyContinue

$env:CGO_ENABLED = "0"
go build -buildmode=pie -trimpath -ldflags="-s -w" -o (Join-Path $stage "lib/arm64-v8a/libffserver.so") ./cmd/ff-go-backend
go build -buildmode=pie -trimpath -ldflags="-s -w" -o (Join-Path $stage "lib/arm64-v8a/libpybin.so") ./tools/androidshim

$cc = Join-Path $Ndk "toolchains/llvm/prebuilt/windows-x86_64/bin/x86_64-linux-android21-clang.cmd"
$env:CC = $cc
$env:CGO_ENABLED = "1"
go build -buildmode=pie -trimpath -ldflags="-s -w" -o (Join-Path $stage "lib/x86_64/libffserver.so") ./cmd/ff-go-backend
go build -buildmode=pie -trimpath -ldflags="-s -w" -o (Join-Path $stage "lib/x86_64/libpybin.so") ./tools/androidshim
$env:CGO_ENABLED = "0"
$env:CC = ""

# 6. build a fresh archive; never append to the baseline APK.
$out = Join-Path $OutDirAbs ("ff-go-backend-singleplayer-{0}.apk" -f $version)
$unsigned = Join-Path $OutDirAbs ("ff-go-backend-singleplayer-{0}-unsigned.apk" -f $version)
if (Test-Path $out) { Remove-Item -Force $out }
if (Test-Path $unsigned) { Remove-Item -Force $unsigned }
Log "packing $out"
Push-Location $stage
try {
    zip -q -r $unsigned .
    # extractNativeLibs=false requires every native library stored, not just
    # the two Go payloads. Re-adding the whole lib tree with -0 is intentional.
    zip -q -0 -r $unsigned lib
    # targetSdk >= 30 requires resources.arsc stored and 4-byte aligned.
    zip -q -0 $unsigned resources.arsc
} finally {
    Pop-Location
}
if ($LASTEXITCODE -ne 0) { throw "zip failed" }

# 7. align + sign + verify.
Log "aligning and signing"
& $zipalign -p -f 4 $unsigned $out
& $apksigner sign --ks $Keystore --ks-pass "pass:$KsPass" --key-pass "pass:$KeyPass" --ks-key-alias $KeyAlias $out
& $apksigner verify --print-certs $out | Select-Object -First 4

$entries = tar -tf $out
$duplicates = $entries | Group-Object | Where-Object Count -gt 1
if ($duplicates) {
    throw "duplicate ZIP entries: $($duplicates.Name -join ', ')"
}
Log "done: $out ($([math]::Round((Get-Item $out).Length / 1MB, 1)) MB, hotver $version)"
