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
Android bootstrap（尚未实现，阻塞）
   ↓ 7901 门面 + 启动 libpybin.so；纯官方底包没有该入口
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

纯官方底包没有 Java/native 启动入口，把两个 ELF 放进 `lib/` 不会被调用；
冷启动无 `FZEMBED`、无 `jhserver.log`、无 7902 监听。必须先完成项目内
`BootstrapApplication`/7901 门面，见
[`android-startup-integration.md`](android-startup-integration.md)。在它完成前，
本流水线只产出“官方内容 + Go ELF 的组装包”，不是可运行单机版。

## 启动更新闸门：为什么还会看到“更新中”

嵌入最新热更新到 `assets/res|src` **不等于**跳过客户端自己的更新检查。真机清数据
安装时仍观察到下载 `updatePath_android_2.1.02/updatePackage`：

- 客户端在 Lua 启动前还有自己的更新入口；它按外部 `get_game_version`/更新清单
  判断，不读取我们 Go 服务的 `/v1/checkUpdate`。
- 当前 overlay 只改了 `UpdateLayer.lua` 的 `canUpdate` 分支；真机仍触发，说明
  实际路径在 native/Java 更新层，或客户端先从旧 `updatePath` 恢复。
- 因此“嵌入即无更新”暂不成立。要关闭它，下一步只能选：
  1. 在 shim/Java 启动前预置完整 `updatePath`（`app.lst` + `updatePackage`/解包层）；
  2. 修改 native/Java 更新入口，使其直接跳过；
  3. 由本地服务提供更新清单并阻断外部更新域名。

在完成并真机验证前，文档和报告不把“无更新启动”写成已验证。

## 仓库内工具

```bash
# 1) 检查/下载最新热更新，命中缓存不重复下载
go run ./tools/officialupdate -hotver 0

# 2) 解包 MZIP（raw assets，保持 JHHU02 加密字节）
go run ./tools/mzip \
  -in third_party/official/hotupdate/20591-64a20ff36b861824eaa5ab986435203d/updatePackage \
  -out build/single-source -prefix assets

# 3) 一条命令构建（仓库内脚本，包含解包/覆盖/Go 库/打包/签名）
powershell -ExecutionPolicy Bypass -File tools/build-singleplayer.ps1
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
