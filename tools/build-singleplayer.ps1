param(
    [string]$BaseApk = "third_party/official/base.apk",
    [string]$OutDir = "dist",
    [string]$Ndk = $env:ANDROID_NDK_HOME,
    [string]$BuildTools = $env:ANDROID_BUILD_TOOLS,
    [string]$AndroidJar = $env:ANDROID_JAR,
    [ValidateSet("arm64", "mumu")]
    [string]$GoAbi = "arm64",
    [string]$Apktool = "apktool",
    [string]$Keystore = (Join-Path $HOME ".fzjh/keystore/gm-debug.keystore"),
    [string]$KsPass = "android",
    [string]$KeyPass = "android",
    [string]$KeyAlias = "gmdebug"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

function Log([string]$Message) { Write-Host "[ff-go-backend] $Message" }

if (-not (Test-Path $BaseApk)) { throw "official baseline APK not found: $BaseApk" }
if (-not $Ndk) { $Ndk = "F:/Android/sdk/ndk/29.0.14206865" }
if (-not $BuildTools) { $BuildTools = "F:/Android/sdk/build-tools/37.0.0" }
if (-not $AndroidJar) { $AndroidJar = "F:/Android/sdk/platforms/android-35/android.jar" }
$zipalign = Join-Path $BuildTools "zipalign.exe"
$apksigner = Join-Path $BuildTools "apksigner.bat"
$d8 = Join-Path $BuildTools "d8.bat"
foreach ($tool in @($zipalign, $apksigner, $d8, $AndroidJar, $Keystore)) {
    if (-not (Test-Path $tool)) { throw "required tool/file not found: $tool" }
}

$OutDirAbs = [IO.Path]::GetFullPath((Join-Path $root $OutDir))
New-Item -ItemType Directory -Force -Path $OutDirAbs | Out-Null
$cacheRoot = "third_party/official/hotupdate"

Log "checking official hot-update version"
$updateJson = go run ./tools/officialupdate -hotver 0 -cache $cacheRoot 2>$null | Out-String | ConvertFrom-Json
if ($LASTEXITCODE -ne 0) { throw "officialupdate failed" }
if (-not $updateJson.path) { throw "official update check did not return a package path" }
$updatePackage = $updateJson.path
$version = [int64]$updateJson.version
$md5 = [string]$updateJson.md5
Log "hot update: version=$version md5=$md5 cached=$($updateJson.cached)"

$work = "build/singleplayer"
$decoded = Join-Path $work "decoded"
$bootstrapClasses = Join-Path $work "bootstrap-classes"
$stubClasses = Join-Path $work "bootstrap-stub"
$dexDir = Join-Path $work "bootstrap-dex"
foreach ($dir in @($decoded, $bootstrapClasses, $stubClasses, $dexDir)) {
    if (Test-Path $dir) { Remove-Item -Recurse -Force $dir }
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
}

Log "decoding official baseline APK"
& $Apktool d -f -s -o $decoded $BaseApk
if ($LASTEXITCODE -ne 0) { throw "apktool decode failed" }

Log "overlaying official hot update assets"
go run ./tools/mzip -in $updatePackage -out $decoded -prefix assets -only all
if ($LASTEXITCODE -ne 0) { throw "mzip failed" }

Log "applying project client overlay"
$gameOverlay = Join-Path $decoded "assets/src/app/models/game/Game.lua"
go run ./tools/luacrypt -mode encrypt `
    -in "overlays/singleplayer/src/app/models/game/Game.lua" `
    -out $gameOverlay
if ($LASTEXITCODE -ne 0) { throw "luacrypt failed" }

Log "injecting bootstrap Application and protocol config"
$manifest = Join-Path $decoded "AndroidManifest.xml"
$manifestText = Get-Content -Raw $manifest
$manifestText = [regex]::Replace($manifestText, '(<application\s)([^>]*)(>)', {
    param($m)
    $attrs = [regex]::Replace($m.Groups[2].Value, '\s*android:name="[^"]*"', '')
    return '<application android:name="io.aliveranme.ff.BootstrapApplication" ' + $attrs + '>'
}, 1)
$manifestText = $manifestText -replace 'android:extractNativeLibs="false"', 'android:extractNativeLibs="true"'
Set-Content -Path $manifest -Value $manifestText -NoNewline
Copy-Item "config/protocol.json" (Join-Path $decoded "assets/ff-protocol.json") -Force

Log "compiling Android bootstrap"
javac -source 8 -target 8 -classpath $AndroidJar -d $stubClasses "android/bootstrap/stub/com/xhtt/app/fzjh/TaptapApp.java"
javac -source 8 -target 8 -classpath "$AndroidJar;$stubClasses" -d $bootstrapClasses "android/bootstrap/src/io/aliveranme/ff/BootstrapApplication.java"
& $d8 --lib $AndroidJar --lib $stubClasses --min-api 21 --output $dexDir (Join-Path $bootstrapClasses "io/aliveranme/ff/BootstrapApplication.class")
if ($LASTEXITCODE -ne 0) { throw "d8 failed" }

Log "building bootstrap base APK"
$baseBuilt = Join-Path $work "base-bootstrap.apk"
& $Apktool b -f $decoded -o $baseBuilt
if ($LASTEXITCODE -ne 0) { throw "apktool build failed" }

Log "embedding Go server and bootstrap DEX"
$stage = Join-Path $work "stage"
if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
New-Item -ItemType Directory -Force -Path $stage | Out-Null
Copy-Item $baseBuilt (Join-Path $stage "base.apk") -Force
Copy-Item (Join-Path $dexDir "classes.dex") (Join-Path $stage "classes3.dex") -Force

$env:GOOS = "android"
$env:GOARCH = "arm64"
$env:CGO_ENABLED = "0"
go build -buildmode=pie -trimpath -ldflags="-s -w" -o (Join-Path $stage "libffserver-arm64.so") ./cmd/ff-go-backend
go build -buildmode=pie -trimpath -ldflags="-s -w" -o (Join-Path $stage "libpybin-arm64.so") ./tools/androidshim
$cc = Join-Path $Ndk "toolchains/llvm/prebuilt/windows-x86_64/bin/x86_64-linux-android21-clang.cmd"
$env:CC = $cc
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "1"
go build -buildmode=pie -trimpath -ldflags="-s -w" -o (Join-Path $stage "libffserver-x86_64.so") ./cmd/ff-go-backend
go build -buildmode=pie -trimpath -ldflags="-s -w" -o (Join-Path $stage "libpybin-x86_64.so") ./tools/androidshim
$env:CGO_ENABLED = "0"
$env:CC = ""
$env:GOOS = ""
$env:GOARCH = ""

New-Item -ItemType Directory -Force -Path (Join-Path $stage "lib/arm64-v8a") | Out-Null
New-Item -ItemType Directory -Force -Path (Join-Path $stage "lib/x86_64") | Out-Null
Copy-Item (Join-Path $stage "libffserver-arm64.so") (Join-Path $stage "lib/arm64-v8a/libffserver.so") -Force
Copy-Item (Join-Path $stage "libpybin-arm64.so") (Join-Path $stage "lib/arm64-v8a/libpybin.so") -Force
Copy-Item (Join-Path $stage "libffserver-x86_64.so") (Join-Path $stage "lib/x86_64/libffserver.so") -Force
Copy-Item (Join-Path $stage "libpybin-x86_64.so") (Join-Path $stage "lib/x86_64/libpybin.so") -Force

$out = Join-Path $OutDirAbs ("ff-go-backend-singleplayer-{0}-{1}.apk" -f $version, $GoAbi)
$unsigned = Join-Path $OutDirAbs ("ff-go-backend-singleplayer-{0}-{1}-unsigned.apk" -f $version, $GoAbi)
foreach ($file in @($out, $unsigned)) { if (Test-Path $file) { Remove-Item -Force $file } }
$unpack = Join-Path $work "unpack"
if (Test-Path $unpack) { Remove-Item -Recurse -Force $unpack }
New-Item -ItemType Directory -Force -Path $unpack | Out-Null
Log "unpacking bootstrap base into $unpack"
tar -xf $baseBuilt -C $unpack
Copy-Item (Join-Path $dexDir "classes.dex") (Join-Path $unpack "classes3.dex") -Force
New-Item -ItemType Directory -Force -Path (Join-Path $unpack "lib/arm64-v8a") | Out-Null
New-Item -ItemType Directory -Force -Path (Join-Path $unpack "lib/x86_64") | Out-Null
if ($GoAbi -eq "mumu") {
    # MuMu/Houdini picks arm64 nativeLibraryDir, but executes on an x86_64
    # host. Put the x86_64 Go payload under that directory so it runs without
    # the forbidden code_cache exec.
    Copy-Item (Join-Path $stage "libffserver-x86_64.so") (Join-Path $unpack "lib/arm64-v8a/libffserver.so") -Force
    Copy-Item (Join-Path $stage "libpybin-x86_64.so") (Join-Path $unpack "lib/arm64-v8a/libpybin.so") -Force
    Copy-Item (Join-Path $stage "libffserver-x86_64.so") (Join-Path $unpack "lib/x86_64/libffserver.so") -Force
    Copy-Item (Join-Path $stage "libpybin-x86_64.so") (Join-Path $unpack "lib/x86_64/libpybin.so") -Force
} else {
    Copy-Item (Join-Path $stage "libffserver-arm64.so") (Join-Path $unpack "lib/arm64-v8a/libffserver.so") -Force
    Copy-Item (Join-Path $stage "libpybin-arm64.so") (Join-Path $unpack "lib/arm64-v8a/libpybin.so") -Force
    Remove-Item -Recurse -Force (Join-Path $unpack "lib/x86_64") -ErrorAction SilentlyContinue
}
foreach ($removed in @("assets/jhserver.zip", "assets/fz_stamp_py.txt", "assets/fz_stamp_jh.txt", "lib/armeabi-v7a/libpybin.so")) {
    $path = Join-Path $unpack $removed
    if (Test-Path $path) { Remove-Item -Force $path }
}
Log "packing $out"
Push-Location $unpack
try {
    zip -q -r $unsigned .
    zip -q -0 -r $unsigned lib
    zip -q -0 $unsigned resources.arsc
} finally {
    Pop-Location
}
if ($LASTEXITCODE -ne 0) { throw "zip failed" }

Log "aligning and signing"
& $zipalign -p -f 4 $unsigned $out
& $apksigner sign --ks $Keystore --ks-pass "pass:$KsPass" --key-pass "pass:$KeyPass" --ks-key-alias $KeyAlias $out
& $apksigner verify --print-certs $out | Select-Object -First 4

$entries = tar -tf $out
$duplicates = $entries | Group-Object | Where-Object Count -gt 1
if ($duplicates) { throw "duplicate ZIP entries: $($duplicates.Name -join ', ')" }
Log "done: $out ($([math]::Round((Get-Item $out).Length / 1MB, 1)) MB, hotver $version)"
