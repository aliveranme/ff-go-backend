# 单机 APK 构建流水线

Windows 构建使用本仓库固定的 Go 工具链、JDK、Apktool、Android SDK Build Tools、`tar` 和 `zip`。通过 `ANDROID_HOME` 或 `ANDROID_SDK_ROOT` 发现 SDK，也可以指定 `-BuildTools` 和 `-AndroidJar`。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File tools/build-singleplayer.ps1
```

## 输入与产物

- `third_party/official/base.apk` 是用户放入仓库的基线包，目前是 2.1.02。热更新通过构建期检查获取版本，缓存到 `third_party/official/hotupdate/<版本>-<MD5>/updatePackage`。缓存通过校验后可以复用。构建脚本在官方检查失败时可读取已校验的本地缓存。
- 官方输入只在构建目录内解包。热更新覆盖同名资源，资源最终各有一份。`template/src` 用于核对字段和规则。Go 代码、Android 启动器和本地功能由本仓库实现。
- 新产物写到 `dist/ff-go-backend-singleplayer-<版本>-arm64.apk`。脚本检查归档条目唯一、原生库对齐和 APK 签名。

## 打包步骤

1. 解包基线，按同名覆盖的规则合入校验通过的热更新资源，并检查随包 `assets/app.lst` 的版本与下载元数据一致。
2. 配置 Android 启动器与本地存档界面，停用穿山甲和友盟的已知启动入口及外部付款 Activity。
3. 将 native 的游戏配置入口改到 `127.0.0.1:7901`。Go 从该地址公布业务、更新、公告和本机充值地址。Java 层只允许回环地址的明文 HTTP。
4. 交叉编译 ARM64 Go 可执行文件，打入 `lib/arm64-v8a/libffserver.so`。Android 解包后由项目启动器执行。
5. 生成新 APK，使用匹配的签名密钥签名，验证后写入产物目录。

默认首次生成项目自己的调试签名，保存在 Git 忽略的 `build/signing/singleplayer-debug.keystore`。固定使用同一签名可覆盖安装本项目后续构建。已有签名可通过 `-Keystore` 和 `-KeyAlias` 指定，密码从 `FF_ANDROID_KEYSTORE_PASSWORD` 和 `FF_ANDROID_KEY_PASSWORD` 读取。签名文件与密码应保存在本机配置中。

[Android 单机运行](android-singleplayer.md) · [启动集成](android-startup-integration.md)
