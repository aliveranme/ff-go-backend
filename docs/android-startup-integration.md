# Android 启动集成（阻塞项）

## 结论

纯官方 `2.1.02` 底包里**没有**启动本地服务端的 Java/native 入口。把
`libpybin.so`、`libffserver.so` 放进 `lib/<abi>/` 不会被任何代码调用；因此
“安装成功、官方客户端能加载”不等于 Go/SQLite 接管。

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

- `tools/build-singleplayer.ps1` 目前只完成“官方内容 + Go ELF 的组装”，
  不是可运行的单机接管包。
- `UpdateLayer.lua` overlay 已验证不能关闭启动更新闸门，已移除；更新检查在
  启动层/官方客户端内部，必须由 bootstrap 或预置缓存解决。
- 在项目内 bootstrap 完成并通过真机冷启动、7902 监听、账号登录前，不把纯
  官方底包产物称为“单机版”。
