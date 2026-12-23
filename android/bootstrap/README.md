# Android bootstrap

Project-owned startup layer for the pure official APK.

- `BootstrapApplication` extends the official `TaptapApp`, so the original
  application initialization still runs.
- `attachBaseContext` binds `127.0.0.1:7901` before the native client's first
  connection and relays bytes to 7902.
- `onCreate` starts `libpybin.so` only from `nativeLibraryDir`; Android's
  W^X policy rejects exec from files/code_cache under enforcing SELinux.
- MuMu/Houdini builds place the x86_64 Go payload under `lib/arm64-v8a/`
  (`-GoAbi mumu`); ARM builds use the arm64 payload.
- It copies `assets/ff-protocol.json` to `files/jhserver/config/protocol.json`
  on first launch.

`tools/build-singleplayer.ps1` decodes the official base with apktool, injects
this class as `android:name`, compiles the DEX, merges the official hot update,
and embeds the Go server. The stub under `stub/` is compile-only and is never
packed into the APK.
