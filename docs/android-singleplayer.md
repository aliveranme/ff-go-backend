# 单机 APK：Go + SQLite 嵌入版

目标：把 `fzjh` 官方客户端原本启动的 Python `libpybin.so` 替换为 Go 启动器，
把本地服务端替换为 Go + SQLite 的 `libffserver.so`，保持客户端协议、更新通道
和资源校验不变。

## 启动链

```mermaid
flowchart LR
  A[AppActivity] --> B[libpybin.so<br/>Go shim]
  B --> C[exec libffserver.so]
  C --> D[127.0.0.1:7902]
  A --> E[7901 Java gate]
  E --> D
```

- `tools/androidshim/main_unix.go`：由 `TMPDIR` 推导 `files/jhserver`，设置
  `FF_DATA_DIR`、`FF_PROTOCOL_CONFIG`、`FF_HTTP_ADDR=127.0.0.1:7902`，
  然后 `exec` 同目录 `libffserver.so`。
- `cmd/ff-go-backend`：监听 7902，SQLite 在 `files/jhserver/ff-data/game.db`。
- 客户端自带的 7901 Java 转发层保持不变。

## 构建

需要 Go 1.27 与 Android NDK。两个 ABI 都要出，MuMu 可能优先加载 ARM64
转译库，不能只打 x86_64。

```bash
cd F:/Projects/ff-go-backend
NDK=F:/Android/sdk/ndk/29.0.14206865/toolchains/llvm/prebuilt/windows-x86_64/bin

# ARM64
CC="$NDK/aarch64-linux-android21-clang.cmd" CGO_ENABLED=1 GOOS=android GOARCH=arm64 \
  go build -buildmode=pie -trimpath -ldflags="-s -w" \
  -o bin/android/single/lib/arm64-v8a/libffserver.so ./cmd/ff-go-backend
CC="$NDK/aarch64-linux-android21-clang.cmd" CGO_ENABLED=1 GOOS=android GOARCH=arm64 \
  go build -buildmode=pie -trimpath -ldflags="-s -w" \
  -o bin/android/single/lib/arm64-v8a/libpybin.so ./tools/androidshim

# x86_64
CC="$NDK/x86_64-linux-android21-clang.cmd" CGO_ENABLED=1 GOOS=android GOARCH=amd64 \
  go build -buildmode=pie -trimpath -ldflags="-s -w" \
  -o bin/android/single/lib/x86_64/libffserver.so ./cmd/ff-go-backend
CC="$NDK/x86_64-linux-android21-clang.cmd" CGO_ENABLED=1 GOOS=android GOARCH=amd64 \
  go build -buildmode=pie -trimpath -ldflags="-s -w" \
  -o bin/android/single/lib/x86_64/libpybin.so ./tools/androidshim
```

## 打包

以官方签名 APK（或已嵌入版）为 base：

```bash
cd bin/android/single
cp <official-or-existing>.apk base.apk
zip -q -d base.apk \
  'META-INF/*' \
  'lib/arm64-v8a/libpybin.so' \
  'lib/armeabi-v7a/*' \
  'assets/jhserver.zip' \
  'assets/fz_stamp_py.txt' \
  'assets/fz_stamp_jh.txt'
zip -q -0 base.apk \
  lib/arm64-v8a/libpybin.so lib/arm64-v8a/libffserver.so \
  lib/x86_64/libpybin.so lib/x86_64/libffserver.so
F:/Android/sdk/build-tools/37.0.0/zipalign.exe -p -f 4 base.apk aligned.apk
cp aligned.apk fzjh-singleplayer-go.apk
F:/Android/sdk/build-tools/37.0.0/apksigner.bat sign \
  --ks C:/Users/alive/.fzjh/keystore/gm-debug.keystore \
  --ks-pass pass:android --key-pass pass:android --ks-key-alias gmdebug \
  fzjh-singleplayer-go.apk
```

注意：

- 覆盖安装必须用同一签名。正式私服签名在 `~/.fzjh/keystore/gm-debug.keystore`，
  alias `gmdebug` / pass `android`。
- 保留客户端原有 `assets/`、`res/`、`libcocos`、Java gate 和 Lua 脚本；只替换
  启动库与服务端库。
- `libffserver.so` 必须放在 APK 的 `lib/<abi>/` 且不压缩（`zip -0`），否则
  `dlopen`/exec 会失败。

## 首次运行与数据

shim 会把服务端工作目录设为 `files/jhserver`，首次启动自动建库、迁移、
生成 `session_token.txt` 与配置。客户端首次建号会报“网络错误”的旧问题已修复：
`get_game_user_info_2` 必须按 Python 本地服契约返回空 `account`/`role`，
否则客户端 `initUserDataFromWeb` 读取 `account.guanqialimit` 会抛 Lua 异常，
回调变 `nil`。

## 已验证

| 项 | 结果 |
| --- | --- |
| MuMu 12（adb 127.0.0.1:5557，ARM64 转译） | 冷启动、建号、进入主界面 |
| `get_game_user_info_2` | HTTP 200，332 字节加密体，客户端正常初始化 |
| 后续接口 | `get_ckitems_list`、`get_user_shenbings` 等持续 200 |
| 客户端文件/更新校验 | `/v1/checkUpdate`、`/v1/getMd5List` 200，未卡更新 |
| SQLite | `files/jhserver/ff-data/game.db` 持久化 |

证据截图在 `bin/android/single/evidence/`（本地产物，不入库）。
