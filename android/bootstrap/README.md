# Android bootstrap

Project-owned startup layer for the pure official APK.

- `BootstrapApplication` extends the official `TaptapApp`, so the original
  application initialization still runs.
- `attachBaseContext` binds `127.0.0.1:7901` before the native client's first
  connection and relays bytes to 7902.
- `onCreate` starts `libpybin.so` (Go shim). On x86_64/Houdini hosts the Go
  payload is extracted from `lib/x86_64/` and executed directly; on ARM the
  native library directory is used.
- It copies `assets/ff-protocol.json` to `files/jhserver/config/protocol.json`
  on first launch.

`tools/build-singleplayer.ps1` decodes the official base with apktool, injects
this class as `android:name`, compiles the DEX, merges the official hot update,
and embeds the Go server. The stub under `stub/` is compile-only and is never
packed into the APK.
