param(
    [string]$BaseApk = "third_party/official/base.apk",
    [string]$OutDir = "dist",
    [string]$VersionCode = "",
    [string]$VersionName = "",
    [string]$BuildTools = $env:ANDROID_BUILD_TOOLS,
    [string]$AndroidJar = $env:ANDROID_JAR,
    [string]$Apktool = "apktool",
    [string]$Keystore = $env:FF_ANDROID_KEYSTORE,
    [string]$KeyAlias = "ff-singleplayer",
    [string]$KsPass = $env:FF_ANDROID_KEYSTORE_PASSWORD,
    [string]$KeyPass = $env:FF_ANDROID_KEY_PASSWORD
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

function Log([string]$Message) { Write-Host "[ff-go-backend] $Message" }

Log "Checking content manifest"
go run ./tools/contentpack -check
if ($LASTEXITCODE -ne 0) { throw "Content manifest check failed" }

function LatestSdkDirectory([string]$Parent, [string]$Pattern) {
    if (-not $Parent -or -not (Test-Path $Parent -PathType Container)) { return }
    Get-ChildItem $Parent -Directory | Where-Object Name -Match $Pattern |
        Sort-Object {
            if ($_.Name -match '^android-(\d+)$') { [version]($Matches[1] + '.0') }
            else { [version]$_.Name }
        } -Descending |
        Select-Object -First 1 -ExpandProperty FullName
}

if (-not (Test-Path $BaseApk -PathType Leaf)) { throw "Baseline APK not found: $BaseApk" }
$sdkRoot = $env:ANDROID_HOME
if (-not $sdkRoot) { $sdkRoot = $env:ANDROID_SDK_ROOT }
if ($sdkRoot -and -not $BuildTools) {
    $BuildTools = LatestSdkDirectory (Join-Path $sdkRoot "build-tools") '^\d+\.\d+\.\d+$'
}
if ($sdkRoot -and -not $AndroidJar) {
    $platformDir = LatestSdkDirectory (Join-Path $sdkRoot "platforms") '^android-\d+$'
    if ($platformDir) { $AndroidJar = Join-Path $platformDir "android.jar" }
}
if (-not $BuildTools -or -not $AndroidJar) {
    throw "Set ANDROID_HOME or supply -BuildTools and -AndroidJar."
}
$zipalign = Join-Path $BuildTools "zipalign.exe"
$apksigner = Join-Path $BuildTools "apksigner.bat"
$d8 = Join-Path $BuildTools "d8.bat"
foreach ($tool in @($zipalign, $apksigner, $d8, $AndroidJar)) {
    if (-not (Test-Path $tool -PathType Leaf)) { throw "Required Android SDK file not found: $tool" }
}

if (-not $Keystore) {
    $Keystore = Join-Path $root "build/signing/singleplayer-debug.keystore"
    if (-not $KsPass) { $KsPass = "android" }
    if (-not $KeyPass) { $KeyPass = $KsPass }
    if (-not (Test-Path $Keystore -PathType Leaf)) {
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $Keystore) | Out-Null
        keytool -genkeypair -noprompt -keystore $Keystore -storetype JKS `
            -storepass $KsPass -keypass $KeyPass -alias $KeyAlias `
            -dname "CN=ff-go-backend Single Player Debug" -keyalg RSA -keysize 2048 -validity 10000
        if ($LASTEXITCODE -ne 0) { throw "Could not create the project debug keystore." }
    }
}
if (-not $KeyPass) { $KeyPass = $KsPass }
if (-not $KsPass -or -not (Test-Path $Keystore -PathType Leaf)) {
    throw "Supply an existing -Keystore and its password for a custom signature."
}

$outDirAbs = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutDir)
New-Item -ItemType Directory -Force -Path $outDirAbs | Out-Null
Log "Checking official hot-update version"
$updateMetadata = go run ./tools/officialupdate -hotver 0 -cache third_party/official/hotupdate
if ($LASTEXITCODE -ne 0) { throw "officialupdate failed" }
$update = $updateMetadata | Out-String | ConvertFrom-Json
if (-not $update.path -or $update.version -le 0) { throw "No verified hot-update package was found." }
Log "Hot update $($update.version), verified cache=$($update.cached)"

$work = Join-Path $root "build/singleplayer"
$decoded = Join-Path $work "decoded"
$bootstrapClasses = Join-Path $work "bootstrap-classes"
$stubClasses = Join-Path $work "bootstrap-stub"
$dexDir = Join-Path $work "bootstrap-dex"
$unpack = Join-Path $work "unpack"
foreach ($dir in @($decoded, $bootstrapClasses, $stubClasses, $dexDir, $unpack)) {
    if (Test-Path $dir) { Remove-Item -Recurse -Force $dir }
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
}

Log "Decoding the baseline APK"
& $Apktool d -f -o $decoded $BaseApk
if ($LASTEXITCODE -ne 0) { throw "apktool decode failed" }

Log "Merging verified hot-update assets"
go run ./tools/mzip -in $update.path -out $decoded -prefix assets -only all
if ($LASTEXITCODE -ne 0) { throw "mzip failed" }
$embeddedUpdate = Get-Content -LiteralPath (Join-Path $decoded "assets/app.lst") -Raw | ConvertFrom-Json
if ($embeddedUpdate.version -ne $update.version) {
    throw "Bundled app.lst version $($embeddedUpdate.version) does not match update $($update.version)."
}

Log "Applying single-player client overlay (GM tools + settings entry)"
go run ./tools/clientoverlay -base $BaseApk -decoded $decoded -config "config/protocol.json"
if ($LASTEXITCODE -ne 0) { throw "clientoverlay failed" }

Log "Configuring the single-player client"
$manifestPath = Join-Path $decoded "AndroidManifest.xml"
$manifest = New-Object System.Xml.XmlDocument
$manifest.PreserveWhitespace = $true
$manifest.Load($manifestPath)
$android = "http://schemas.android.com/apk/res/android"
if ($VersionCode) {
    if ($VersionCode -notmatch '^\d+$' -or [int64]$VersionCode -le 0) {
        throw "VersionCode must be a positive integer: $VersionCode"
    }
    [void]$manifest.DocumentElement.SetAttribute("versionCode", $android, ([int64]$VersionCode).ToString())
}
if ($VersionName) {
    [void]$manifest.DocumentElement.SetAttribute("versionName", $android, $VersionName)
}
$app = $manifest.SelectSingleNode("/manifest/application")
if (-not $app) { throw "Baseline manifest has no application element." }
[void]$app.SetAttribute("name", $android, "io.aliveranme.ff.BootstrapApplication")
[void]$app.SetAttribute("extractNativeLibs", $android, "true")
[void]$app.SetAttribute("networkSecurityConfig", $android, "@xml/ff_network_security")
foreach ($component in $app.SelectNodes("activity|service|receiver|provider")) {
    $class = $component.GetAttribute("name", $android)
    if ($class -match '^(com\.bytedance\.|com\.byazt\.|com\.byted\.live\.|com\.ss\.android\.|com\.alipay\.sdk\.|com\.xhtt\.app\.fzjh\.wxapi\.)') {
        [void]$component.SetAttribute("enabled", $android, "false")
    }
}
$saveActivity = $manifest.CreateElement("activity")
[void]$saveActivity.SetAttribute("name", $android, "io.aliveranme.ff.SaveTransferActivity")
[void]$saveActivity.SetAttribute("exported", $android, "true")
[void]$saveActivity.SetAttribute("label", $android, "@string/ff_save_transfer")
[void]$saveActivity.SetAttribute("theme", $android, "@android:style/Theme.Material.Light.NoActionBar")
$launcher = $manifest.CreateElement("intent-filter")
$action = $manifest.CreateElement("action")
[void]$action.SetAttribute("name", $android, "android.intent.action.MAIN")
$category = $manifest.CreateElement("category")
[void]$category.SetAttribute("name", $android, "android.intent.category.LAUNCHER")
[void]$launcher.AppendChild($action)
[void]$launcher.AppendChild($category)
[void]$saveActivity.AppendChild($launcher)
[void]$app.AppendChild($saveActivity)
$manifest.Save($manifestPath)
Copy-Item "config/protocol.json" (Join-Path $decoded "assets/ff-protocol.json") -Force
Copy-Item "android/bootstrap/res/*" (Join-Path $decoded "res") -Recurse -Force

# Remove the analytics calls while retaining the game and renderer lifecycle.
$activities = @(Get-ChildItem $decoded -Directory -Filter "smali*" | ForEach-Object {
    Join-Path $_.FullName "org/cocos2dx/lua/AppActivity.smali"
} | Where-Object { Test-Path $_ -PathType Leaf })
if ($activities.Count -ne 1) { throw "Expected exactly one game activity." }
$activitySource = [IO.File]::ReadAllText($activities[0])
$analytics = '(?m)^[ \t]*invoke-static \{[^\r\n]+\}, Lcom/umeng/analytics/mobclick/game/MobClickCppHelper;->(?:init|onPause|onResume)\([^\r\n]*\)V[ \t]*\r?\n'
if ([regex]::Matches($activitySource, $analytics).Count -ne 3) {
    throw "Game analytics entry points changed. Review the new baseline before packaging."
}
[IO.File]::WriteAllText($activities[0], [regex]::Replace($activitySource, $analytics, ""))

$smaliRoot = Split-Path -Parent (Split-Path -Parent (Split-Path -Parent (Split-Path -Parent $activities[0])))
$launcherPath = Join-Path $smaliRoot 'com/xhtt/app/fzjh/activity'
foreach ($link in @(@{ Suffix = 'c'; Port = 9001 }, @{ Suffix = 'd'; Port = 9002 })) {
    $path = Join-Path $launcherPath ('LauncherActivity${0}.smali' -f $link.Suffix)
    $source = [IO.File]::ReadAllText($path)
    $old = "http://fzjh.xiaohoutiaotiao.com:$($link.Port)"
    if (-not $source.Contains($old)) { throw "Launcher document link changed: $path" }
    [IO.File]::WriteAllText($path, $source.Replace($old, "http://127.0.0.1:7901/local/info"))
}

Log "Compiling the project Android bootstrap"
$stubs = @(Get-ChildItem "android/bootstrap/stub" -Recurse -Filter *.java | ForEach-Object FullName)
javac --release 8 -encoding UTF-8 -classpath $AndroidJar -d $stubClasses $stubs
if ($LASTEXITCODE -ne 0) { throw "bootstrap stub compilation failed" }
$sources = @(Get-ChildItem "android/bootstrap/src" -Recurse -Filter *.java | ForEach-Object FullName)
javac --release 8 -encoding UTF-8 -classpath "$AndroidJar;$stubClasses" -d $bootstrapClasses $sources
if ($LASTEXITCODE -ne 0) { throw "bootstrap compilation failed" }
$classes = @(Get-ChildItem $bootstrapClasses -Recurse -Filter *.class | ForEach-Object FullName)
& $d8 --lib $AndroidJar --lib $stubClasses --min-api 21 --output $dexDir $classes
if ($LASTEXITCODE -ne 0) { throw "d8 failed" }

Log "Rebuilding the Android client"
$baseBuilt = Join-Path $work "base-bootstrap.apk"
& $Apktool b -f $decoded -o $baseBuilt
if ($LASTEXITCODE -ne 0) { throw "apktool build failed" }
tar -xf $baseBuilt -C $unpack
if ($LASTEXITCODE -ne 0) { throw "Could not unpack the rebuilt APK." }
$dexNumber = 2
while (Test-Path (Join-Path $unpack "classes$dexNumber.dex")) { $dexNumber++ }
Copy-Item (Join-Path $dexDir "classes.dex") (Join-Path $unpack "classes$dexNumber.dex")

$libRoot = Join-Path $unpack "lib"
$arm64 = Join-Path $libRoot "arm64-v8a"
$cocos = Join-Path $arm64 "libcocos2dlua.so"
if (-not (Test-Path $cocos -PathType Leaf)) { throw "Baseline APK has no ARM64 game library." }
Get-ChildItem $libRoot -Directory | Where-Object Name -ne "arm64-v8a" | Remove-Item -Recurse -Force
foreach ($legacy in @("assets/jhserver.zip", "assets/fz_stamp_py.txt", "assets/fz_stamp_jh.txt", "lib/arm64-v8a/libpybin.so")) {
    $path = Join-Path $unpack $legacy
    if (Test-Path $path) { Remove-Item -Force $path }
}

go run ./tools/nativepatch -in $cocos -out $cocos `
    -old "https://android.fzjh.xiaohoutiaotiao.com/api/service/get_game_config" `
    -new "http://127.0.0.1:7901/api/service/get_game_config"
if ($LASTEXITCODE -ne 0) { throw "Native game configuration URL did not patch." }

Log "Building the Go backend for Android ARM64"
$oldGOOS = $env:GOOS
$oldGOARCH = $env:GOARCH
$oldCGO = $env:CGO_ENABLED
try {
    $env:GOOS = "android"
    $env:GOARCH = "arm64"
    $env:CGO_ENABLED = "0"
    go build -buildmode=pie -trimpath -ldflags="-s -w" -o (Join-Path $arm64 "libffserver.so") ./cmd/ff-go-backend
    if ($LASTEXITCODE -ne 0) { throw "Android Go build failed" }
} finally {
    $env:GOOS = $oldGOOS
    $env:GOARCH = $oldGOARCH
    $env:CGO_ENABLED = $oldCGO
}

$out = Join-Path $outDirAbs ("ff-go-backend-singleplayer-{0}-arm64.apk" -f $update.version)
$unsigned = Join-Path $work "singleplayer-unsigned.apk"
$signed = Join-Path $work "singleplayer-signed.apk"
foreach ($file in @($unsigned, $signed)) {
    if (Test-Path $file) { Remove-Item -Force $file }
}
Log "Packing and signing the APK"
Push-Location $unpack
try {
    zip -q -r $unsigned . -x 'lib/' 'lib/*' 'resources.arsc'
    if ($LASTEXITCODE -ne 0) { throw "Could not pack APK assets." }
    zip -q -0 -r $unsigned lib resources.arsc
    if ($LASTEXITCODE -ne 0) { throw "Could not pack uncompressed native libraries and resources." }
} finally {
    Pop-Location
}
& $zipalign -P 16 -f 4 $unsigned $signed
if ($LASTEXITCODE -ne 0) { throw "zipalign failed" }
$env:FF_APK_SIGN_STORE_PASSWORD = $KsPass
$env:FF_APK_SIGN_KEY_PASSWORD = $KeyPass
try {
    & $apksigner sign --v4-signing-enabled false --ks $Keystore --ks-key-alias $KeyAlias `
        --ks-pass env:FF_APK_SIGN_STORE_PASSWORD --key-pass env:FF_APK_SIGN_KEY_PASSWORD $signed
    if ($LASTEXITCODE -ne 0) { throw "APK signing failed" }
} finally {
    Remove-Item Env:FF_APK_SIGN_STORE_PASSWORD, Env:FF_APK_SIGN_KEY_PASSWORD -ErrorAction SilentlyContinue
}
& $apksigner verify $signed
if ($LASTEXITCODE -ne 0) { throw "APK signature verification failed" }
& $zipalign -c -P 16 4 $signed
if ($LASTEXITCODE -ne 0) { throw "APK alignment verification failed" }

$entries = tar -tf $signed
if ($LASTEXITCODE -ne 0) { throw "Could not read the signed APK entries." }
$duplicates = $entries | Group-Object | Where-Object Count -gt 1
if ($duplicates) { throw "Duplicate ZIP entries: $($duplicates.Name -join ', ')" }
Move-Item $signed $out -Force
Log "Built $out ($([math]::Round((Get-Item $out).Length / 1MB, 1)) MiB)"
