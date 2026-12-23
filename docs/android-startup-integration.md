# Android 启动集成（阻塞项）

## 结论

项目内 bootstrap 已实现（`android/bootstrap`），构建脚本会把它作为
`android:name` 注入官方底包；7901 门面和 Go 7902 已在真机拉起。
MuMu/Houdini 下 arm64 Go 会 SIGSEGV。`code_cache` 执行在 enforcing 下被
`EACCES` 拒绝，已移除；正确做法是构建 **mumu ABI variant**：把 x86_64 Go
负载放进 `lib/arm64-v8a/`（MuMu 的 nativeLibraryDir 选择 arm64），由 bootstrap
直接执行 nativeLibraryDir 中的文件。该路径在 `getenforce=Enforcing` 的 MuMu
上验证通过，7902 正常监听。纯官方底包本身没有可用启动入口，不能只塞 ELF。

真机证据：

- 安装纯官方底包 + 热更新 + 两个 ELF 后冷启动，没有新的 `FZEMBED` 日志；
- 没有 `files/jhserver.log`；
- 7902 没有监听。

## 之前为什么能启动

之前验证通过的单机包使用的是嵌入启动层（`FzBootApp`/`FzEmbeddedServer`），
它在 `attachBaseContext` 阶段先占住 7901，再启动嵌入式服务端。该启动层不在纯
官方底包里，不能靠 “只加两个 ELF” 复现。

## 需要的项目内启动入口

正确入口必须是本仓库拥有的 Android bootstrap，至少完成：

1. `Application.attachBaseContext` 早期绑定 `127.0.0.1:7901`，避免官方客户端
   400ms 的首连被拒绝；绑定后等待本地 7902 就绪再双向转发。
2. `onCreate` 后台启动 `libpybin.so`（`extractNativeLibs=true` 后从
   `nativeLibraryDir` 执行），并把 `TMPDIR`/数据目录/协议配置指向
   `files/jhserver`。
3. 首次启动准备 `files/jhserver/config/protocol.json` 与 `ff-data`；服务端
   自行迁移 SQLite。
4. 启动失败要写 `jhserver.log`，不能静默。

实现方式：项目内 Java `BootstrapApplication` + `BootstrapServer`，编译成 DEX
并 patch `AndroidManifest.xml` 的 `application` 类；或等价的项目内 smali 层。
不能从其他项目复制启动器，也不能把 `libpybin` 当作可被自动加载的普通 `.so`。

## 当前边界

- 构建脚本已包含 bootstrap、DEX 注入、7901 门面和 Go 服务启动。
- 当前剩余阻塞是客户端 native 更新检查；MuMu 使用 x86_64-in-arm64 的 ABI
  variant，ARM 真机使用 arm64 variant，两者都只从 nativeLibraryDir 执行。
- `UpdateLayer.lua` overlay 已验证不能关闭启动更新闸门，已移除；更新检查在
  启动层/官方客户端内部，必须由 bootstrap 或预置缓存解决。
- 在项目内 bootstrap 完成并通过真机冷启动、7902 监听、账号登录前，不把纯
  官方底包产物称为“单机版”。
