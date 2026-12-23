# Android bootstrap

`BootstrapApplication` runs the embedded Go executable in the main app process. Its loopback listener accepts startup requests on 7901 while Go initializes on 7902. The process runs from Android's extracted ARM64 native library directory.

- Protocol configuration is initialized at `files/ff-backend/config/protocol.json`.
- Go logs append to `files/ff-backend.log`.
- SQLite and server-generated state live under `files/ff-backend/data/`.
- `LocalRecharge` submits virtual purchases to the local Go service and reports completion to the client after the transaction commits.
- `SaveTransferActivity` uses Android's document picker to import and export portable ZIP saves.

The build compiles `stub/` for type checking against the client bridge. Only the project classes under `src/` enter the bootstrap DEX. See the [Android build pipeline](../../docs/android-build-pipeline.md) for packaging and SDK changes.
