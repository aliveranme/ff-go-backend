# 单机包构建流水线

## 结论：修改步骤放在热更新**之后**

推荐顺序：

```text
官方底包 APK
   ↓ 解包到 staging
官方最新热更新包（MZIP）
   ↓ 覆盖 assets/res、assets/src（同一路径只保留一份）
项目修改层（overlays/<feature>）
   ↓ 覆盖/新增；这是唯一允许改官方内容的位置
Android bootstrap（项目内实现）
   ↓ 7901 门面 + 启动 libpybin.so；DEX/Manifest 由构建脚本注入
Go 单机后端
   ↓ libpybin shim + libffserver + SQLite 配置
重新打包（全新 ZIP，不追加旧 APK）
   ↓ 去重校验、zipalign、签名
单机 APK
```

不要先改底包再合热更新：热更新是**全量覆盖层**，会把你改过的同名文件冲掉。
项目修改必须作为独立 overlay 放在热更新之后，才能稳定复现、按功能开关。

## 六步逻辑

1. **检查最新热更新**  
   请求官方 `http://update.xiaohoutiaotiao.com/v1/checkUpdate`，带
   `uuid/hotver/ver/platform/channel/package` 头；`hotver=0` 表示查最新。
   响应是 `JHHU02` 容器，解析 `new_ver/md5/cdn`。

2. **缓存判定**  
   缓存键：`third_party/official/hotupdate/<new_ver>-<md5>/updatePackage`。
   存在且 MD5 匹配 → 直接用；否则下载到 `.part`，校验后原子改名。
   网络不可用时，构建器应回退到本地已校验的最高版本缓存，而不是回退到旧代码。

3. **底包 + 热更新合并**  
   底包解到 staging 后再覆盖热更新条目，不能对原 APK 反复 `zip -r`：
   - 同一路径只保留一份，后写覆盖前写；
   - 记录每个文件来源（base/hotupdate/overlay）；
   - 统计替换/新增数量，最终 `duplicate entry` 必须为 0。

4. **嵌入 Go 后端**  
   - `libpybin.so`：Go shim，负责定位并 `exec` `libffserver.so`；
   - `libffserver.so`：Go + SQLite，监听 7902；
   - 移除 Python runtime、`jhserver.zip`、Python stamp，避免旧解释器抢先启动；
   - 首次启动自动迁移、初始化 session key、建库。

5. **项目修改层（模块化）**  
   `overlays/<feature>/assets/**`、`overlays/<feature>/lib/**`，在热更新后应用。
   先只启用 `official` + `go_server`；后续新增武学、活动、联机等作为单独
   feature overlay/module，不直接改官方输入。

6. **重新打包与验证**  
   从 staging **新建** ZIP，不继承旧 APK 的中央目录；`assets` 用 deflate，
   `lib/*.so` 用 store；zipalign 后签名。验证：
   - ZIP 名称唯一（无重复项）；
   - 热更新版本号/MD5；
   - arm64/x86_64 两套 Go 库；
   - shim 启动、7902 监听、SQLite 迁移；
   - 真机冷启动、建角、登录、存档持久化。

## 版本事实（2026-12-23）

| 通道 | 值 |
| --- | --- |
| APK 基线 | `2.1.02`（官方 CDN `product_fangzhijianghu_guanfang_2.1.02.apk`） |
| `2.1.03` APK | 官方 CDN 返回 404，未发现该基线 |
| 热更新 | `20591`，MD5 `64a20ff36b861824eaa5ab986435203d`，307,192,155 B |
| 官方更新接口 | `http://update.xiaohoutiaotiao.com/v1/checkUpdate` |

因此当前“最新单机包”= 官方 2.1.02 底包 + 官方热更新 20591 + 本项目 Go 后端，
不是官方 2.1.03 APK。

## 启动集成（当前阻塞）

项目内 `android/bootstrap/BootstrapApplication` 已由构建脚本注入，负责 7901
门面和 Go 服务启动；真机已看到 7901/7902 监听。当前剩余问题是 MuMu/Houdini 下
arm64 Go 服务端崩溃，以及 native 更新检查仍会下载 `updatePackage`。

## 启动更新闸门：被动取证结果

嵌入最新热更新到 `assets/res|src` **不等于**跳过客户端自己的更新检查。清数据
启动后被动观察（未改客户端版本/完整性校验）：

- `updatePath_android_2.1.02/updatePackage` 持续增长；
- App 进程存在到 `update.xiaohoutiaotiao.com`（120.79.158.159/120.79.82.159）
  和 `cdn1.xiaohoutiaotiao.com`（140.249.145.113）的连接；
- Go `jhserver.log` 只有启动记录，没有任何更新 API 请求；
- 7901/7902 已在监听，但更新发生在 Lua/API 之前。

因此“更新请求绕过 Go 服务”已由目标地址和连接归属确认，不再是纯推断。当前仍
保留客户端版本与完整性校验，不通过删除校验来伪造“无更新”。关闭路径仍是：

1. 在 bootstrap 前预置完整 `updatePath`（`app.lst` + 已校验包/解包层）；
2. 修改 native/Java 更新入口，使其使用本地版本状态；
3. 本地服务接管更新清单并阻断外部更新域名。

在完成并真机验证前，不把“无更新启动”写成已验证。

## 仓库内工具

```bash
# 1) 检查/下载最新热更新，命中缓存不重复下载
go run ./tools/officialupdate -hotver 0

# 2) 解包 MZIP（raw assets，保持 JHHU02 加密字节）
go run ./tools/mzip \
  -in third_party/official/hotupdate/20591-64a20ff36b861824eaa5ab986435203d/updatePackage \
  -out build/single-source -prefix assets

# 3) 一条命令构建（仓库内脚本，包含解包/覆盖/Go 库/打包/签名）
# ARM 真机
powershell -ExecutionPolicy Bypass -File tools/build-singleplayer.ps1 -GoAbi arm64
# MuMu x86_64/Houdini（enforcing 可用）
powershell -ExecutionPolicy Bypass -File tools/build-singleplayer.ps1 -GoAbi mumu
```

脚本从 `third_party/official` 取官方底包和热更新缓存，从
`overlays/singleplayer` 取项目修改层，输出 `dist/ff-go-backend-singleplayer-<ver>.apk`。
无外部项目路径、无 Python 构建依赖。

`third_party/official/` 只保存官方 APK/热更新缓存，二进制默认不入库；
校验和、来源 URL 和构建命令入库。

## 模块开关（后续）

建议 manifest：

```json
{
  "features": ["official", "go_server"],
  "overlays": [],
  "multiplayer": false
}
```

构建器按 feature 选择 overlay 与 Go 模块注册；`official` 与 `go_server` 是基线，
自定义内容/联机是增量层。这样后续做“新武学”“联机”时不需要复制整条构建逻辑。
