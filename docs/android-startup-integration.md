# Android 启动集成

单机 APK 将项目的 `BootstrapApplication` 注册为应用入口。它保留客户端渲染和设备初始化，接管本机后端启动及 Android 充值桥。

```mermaid
flowchart LR
  Client[Android 客户端] -->|HTTP 7901| Gate[Java 回环监听]
  Gate -->|HTTP 7902| Go[Go 单体]
  Go --> SQLite[(本机 SQLite)]
```

1. 主进程在 `attachBaseContext` 阶段监听 `127.0.0.1:7901`，客户端首连到达时等待 Go 就绪。
2. `onCreate` 从 Android 的 `nativeLibraryDir` 启动与包架构匹配的 `libffserver.so`，设置 `FF_SINGLE_PLAYER=1` 和回环地址。首次安装写入项目协议配置。已有测试版本的数据目录在新目录尚未存在时迁移。
3. native 游戏配置和 Go 返回的业务、更新地址使用同一回环入口。客户端热更新检查通过本机 Go 响应，构建期从官方检查并缓存资源。
4. Android 配置停用已识别的广告、统计与渠道支付入口。系统网络授权无需修改。实际整机出站行为仍需在匹配架构的设备上监测。

APK 中 Go 原生文件的架构是 ARM64。MuMu 的 x86_64 转译实例曾用于定位问题。其转译结果不计入 ARM64 冷启动验收。
