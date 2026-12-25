# ff-go-backend

面向 **Android 单机游戏**的本地服务器后端：**Go + SQLite + 模块化单体**，编译为单个静态二进制，直接运行在游戏所在设备上。

目标是 **完整接管官方客户端接口**，并保持本地 SQLite 与未来云端部署共用同一套
账号、角色、存档和协议契约。官方字段与业务规则以本仓库
[`template/src`](template/src) 的官方元数据、PHP 后台和客户端契约为准：

- 官方路由：769/769 已挂载，未实现端点不再作为正常路径。
- 本机排行、PvP 房间、地皮竞拍、战报、邮箱和虚拟充值使用持久化的本地账号数据。当前完成范围见 [接管审计](docs/compat/takeover-audit.md)。
- 单机 APK 由仓库内的基线包和已校验热更新构建，使用项目的 Android 启动器和 ARM64 Go 后端。
- `ff-go-save` v3 提供跨安装的 ZIP 导入与导出，覆盖角色、钱包和邮箱。格式见 [存档导入与导出](docs/save-transfer.md)。
- 内容快照的版本、基线输入记录（`source`）、JSON 选型和本地覆盖安装更新流程见 [内容库与单机更新](docs/content-library.md)。

替代原 Python + 内嵌 CPython 的实现：没有解释器、没有 cgo、没有外部运行时依赖，不受 Android 系统 Python/ABI 差异影响。存档与账本都在一个 SQLite 文件里，整个服务就是一个可执行文件。

## 架构

文档索引见 [`docs/README.md`](docs/README.md)；账号模型见 [`docs/account-model.md`](docs/account-model.md)，单机构建见 [`docs/android-build-pipeline.md`](docs/android-build-pipeline.md)。

```mermaid
flowchart LR
  Client["官方 Android 客户端"] -->|JHHU02/FZJH03 容器| Web["platform/web<br/>request-id · 访问日志 · panic 恢复"]
  Web --> GameAPI["modules/gameapi<br/>引导 · 握手 · 时间/token · 更新闸门"]
  Web --> Saves["modules/saves<br/>upload/download · 5 槽 · v1/v2 备份"]
  Web --> Sys["modules/system<br/>healthz / readyz / version"]
  Saves --> DB[("SQLite<br/>data/game.db")]
  GameAPI --> Proto["platform/protocol<br/>AES-CBC · 签名 · 会话密钥"]
  Saves --> Proto
  Saves --> Wallet["modules/wallet<br/>账本 · 幂等 · 账号/角色分桶"]
  Wallet --> DB
```

模块化单体：一个进程、一个数据库，按业务纵切片拆模块。每个模块实现 `internal/module.Module`（`Name` / `Migrations` / `Register`），由组合根 `internal/app` 统一装配；模块自带的 SQL 迁移在启动时执行。

| 模块 | 职责 | 表 |
| --- | --- | --- |
| `officialapi` | 官方 769 条路由表、Registry、统一 `Responder`、未实现端点显式 fallback | 无 |
| `gameapi` | `get_game_config`、`exchange_publickey`、`get_time`、`get_token`、`get_partition_list2`、`/v1/*` 更新闸门 | 无 |
| `account` | 账号/用户信息/实名/改名/钱包/日志 15 条 | `accounts`、`account_roles`、角色档 |
| `economy` | 物品/货币 19 条：计数/映射/缓存、币种、useItem、商品使用、背包升级、仓库存取、兑换 | 复用 `role_saves` + `wallet_transactions` |
| `shop` | 商城/黑市/游商/NPC/门派兑换/储物箱/历史 共 55 条 | `shop_purchases` + 内嵌官方货架快照 |
| `fist` | 拳脚任务/天赋页/心身/技巧心得/练功体力 29 条 | 状态在角色档 `_fist` |
| `meridian` | 隐脉/通脉/破境/引导/修炼/顿悟 28 条 | 状态在角色档 `_meridian`/`_insight` |
| `activity` | 夺宝/藏经阁/宝库/丹青/日常/商店/消耗计划 40 条 | 状态 `_activity` |
| `festival` | 登录/抽奖/返利/周年/七夕/龙舟/年兽/月卡 72 条 | 状态 `_festivalState` + 内嵌快照 |
| `social` | 礼物/亲密度/声望/分组/心愿/七夕 + 师门建设 29 条 | 状态 `_social`/`_teacherBuild` |
| `homeland` | 家具/房间/事务/地皮/赵页/房契商店/位置/门客/雇佣 53 条 | 状态 `_homeland`，已按官方 PHP 校正 |
| `miscextra` | 榜单/雅士/门派支援/收益日志/累充/挑战任务/商人事件 15 条 | 官方控制器语义，状态 `_miscextra` |
| `dailymisc` | 日常/引导/考试/签到奖励/龙舟/香囊 41 条 | 状态 `_dailyMiscState`，按官方校准 |
| `gm` | 货币/续卷/招式/天赋页/充值/任务/自创武学 51 条 | 官方测试路由守卫，生产默认拒绝 |
| `mapshop` | 土地礼物/龙舟/科举/梦境/威望/扩建/副本刷新 14 条 | 官方 PHP 语义，钱包幂等 |
| `miscsystems` | 面具/绑定/观影/官职/周年/冥币 32 条 | 官方 PHP 校准，独立表 + 角色档 |
| `contentfill` | 师门商店/指派/节日/振兴 19 条 | 官方规则，共享表限次 |
| `inheritskin` | 传承/皮肤/洗髓/自创武学/任务22 23 条 | 账号级表 + 角色档 |
| `zhenpinge` | 珍品阁奖池/抽奖/兑换 3 条 | 官方保底/库存/幂等 |
| `shenbing` | 神兵锻造/淬炼/升级/突破 11 条 | 账号级表 + 角色档 |
| `selfskill` | 自创武学书库/创招/解锁 13 条 | 官方 SelfcreatedController 规则 |
| `challengemap` | 挑战副本/奇遇 8 条 | 官方状态机，角色档 |
| `biwu` | 论剑榜单/战报/报名/战斗/观战 17 条 | 官方 FightController2 规则 |
| `groupfight` | 组队战入房/战斗/增益/积分/奖励/晋级 11 条 | 官方 GroupFightController 规则 |
| `fight` | 旧版比武战报/报名/战斗/上报 5 条 | 官方 FightController 规则 |
| `battle` | 账号服 PVP 校验/战报上传 3 条 | 官方 BattleController 规则 |
| `tasksystem` | 周任务/训练/同门/指派 6 条 | 官方 TaskSystem/Task 规则 |
| `hanguptask` | 挂机任务开始/停止/雅士时间/异常 5 条 | 官方 HangUpTaskController 规则 |
| `worldmap` | 用户地图/房间/副本/房产/地皮/家园开关 9 条 | 官方 MapController，状态 `_map` |
| `intelligence` | 情报读取/上传/购买/技法/阅读 7 条 | 官方 IntelligenceSystemController，状态 `_intelligence` |
| `common` | 幸运盒/副本配置/奖励/消费信息 7 条 | 官方 CommonController，内部路由门禁 |
| `dreamworld` | 梦境/南柯 16 条（含续局/过期结算） | 官方 DreamController，角色档 |
| `savetransfer` | 存档导出/导入/列表/删除 4 条 | 本地扩展，SQLite 快照 zip |
| `notice` | 历史公告/帮助入口 2 条 | 无状态 |
| `recycle` | 画影楼面具回收 2 条 | 状态在角色档 |
| `archive` | 5 槽列表/切档/登录/设备登录/分区/清理 共 21 条 | `archive_*` + 复用 `accounts/account_roles/account_slots` |
| `anniversary` | 十载共此约：信息/单领/全领 | 状态在角色档，奖励表内置 |
| `mailbox` | 邮件列表/已读/领取/全领/删除，领取幂等 | `mailbox_state`、`mailbox_messages` |
| `telemetry` | 官方 6 个日志/统计上报接口 | 无 |
| `roledata` | 角色档加载/原子更新、币种/物品基础操作、按角色串行化 | 复用 `role_saves` |
| `saves` | `upload_user_file_3/4/5`、`download_user_file_2`、`primeryKey` 轮换、5 槽、备份包 | `role_saves`、`account_slots`、`primery_keys`、`save_quarantine`、`save_archives`、`save_archive_files` |
| `wallet` | 唯一钱包账本、整数余额、持久流水、幂等键、旧 `wallet.json` 导入 | `wallets`、`wallet_transactions` |
| `system` | 健康检查、就绪检查、构建信息 | 无 |
| `players` | 本地示例模块（非官方契约），仅用于演示模块结构 | `players` |

## 行为覆盖

官方 769 条路由已全部挂载；已实现行为集中在启动闭环：

- 握手：`get_game_config`、`exchange_publickey`、`get_time`、`get_token`、`get_partition_list2`、`getWebConfig`
- 账号：`create_account`、`create_role`、`get_game_user_info_2`、`report_cheat`
- 经济：`getItemCount/getItemMap/addItemCount/refreshItemMapCache`、币种查看/增减（含 yuanbao 账本双写）
- 商店：55 条商城/黑市/游商/NPC/门派兑换/储物箱接口，购买单事务 + 收据幂等
- 拳脚/经脉：57 条任务/天赋/心身/通脉/破境/顿悟接口，角色档原子结算 + `dataVer`
- 活动/节日：112 条活动/抽奖/返利/节日接口，状态在角色档，内嵌官方快照
- 邮件：列表/已读/单领/全领/删除，领取幂等与失败回滚
- 上报：6 个官方 fire-and-forget 日志/统计接口
- 存档：`upload_user_file_3/4/5`、`download_user_file_2`、`primeryKey` 轮换
- 钱包：SQLite 账本 + 幂等；`roledata` 提供角色档原子更新与币种/物品基础

当前已实现约 623 条官方/客户端行为，明细见 `docs/compat/behavior-coverage.md`；
其余路由返回 `errcode=1, implemented=false`，不伪造成功。逐轮按域替换：
账号/存档 → 经济/商店 → 武学/经脉 → 任务/活动 → 家园/门派 → 战斗/排行 → GM/运营。

## 目录结构

```
cmd/ff-go-backend/            入口：配置、日志、HTTP server、优雅退出
internal/
├── app/                      组合根：打开 DB → 执行迁移 → 注册模块 → 套中间件
├── module/                   模块契约
├── modules/
│   ├── officialapi/          官方 769 条路由表 + Registry + Responder
│   ├── gameapi/              官方启动/握手/更新契约
│   ├── account/              账号/角色/登录数据/WebConfig
│   ├── advertise/            广告转化/统计上报
│   ├── archive/              5 槽切档/登录/设备与分区
│   ├── anniversary/          十载共此约登录奖励
│   ├── battle/               PVP 服务器校验/战报上传
│   ├── economy/              币种/物品基础接口
│   ├── shop/                 商城/黑市/游商/门派兑换
│   ├── fist/                 拳脚任务/天赋/心身/练功
│   ├── meridian/             经脉/通脉/破境/顿悟
│   ├── miscextra/            易物堂/月卡/散落面板接口
│   ├── activity/             夺宝/藏经阁/宝库/日常等活动
│   ├── festival/             节日/抽奖/返利/周年活动
│   ├── homeland/             家园/地皮/门客
│   ├── dailymisc/            日常/引导/签到奖励
│   ├── gm/                   GM/测试接口（官方守卫）
│   ├── mapshop/              地图商店剩余接口
│   ├── miscsystems/          面具/绑定/观影/官职
│   ├── contentfill/          师门商店/节日内容
│   ├── inheritskin/          传承/皮肤/洗髓
│   ├── lucky/                好运来礼盒
│   ├── zhenpinge/            珍品阁抽奖/兑换
│   ├── shenbing/             神兵锻造/淬炼/升级
│   ├── selfskill/            自创武学
│   ├── challengemap/          挑战副本/奇遇
│   ├── channels/              渠道回调/客户端静态数据
│   ├── biwu/                  论剑/比武
│   ├── groupfight/            组队战
│   ├── worldmap/              世界地图
│   ├── fight/                 旧版比武
│   ├── hanguptask/            挂机任务
│   ├── intelligence/          情报系统
│   ├── common/                通用散落接口
│   ├── cron/                  官方 /api/cron 维护入口
│   ├── diagnostics/           健康检查/测试与错误上报道具
│   ├── dreamworld/            梦境/南柯
│   ├── savetransfer/          存档备份
│   ├── social/                社交/师门建设
│   ├── notice/               公告/帮助
│   ├── payments/             支付回执/订单状态
│   ├── recycle/              画影楼物品回收
│   ├── mailbox/              邮件与附件领取
│   ├── telemetry/            官方日志/统计上报
│   ├── roledata/             角色档原子更新 + 币种/物品基础
│   ├── saves/                官方存档上传下载 + 5 槽 + 备份包
│   ├── wallet/               钱包账本
│   ├── system/               健康检查与版本
│   ├── tasksystem/           任务系统/师门指派
│   └── players/              本地示例模块
├── platform/
│   ├── protocol/             容器加解密、响应签名、会话密钥持久化
│   ├── config/               环境变量配置
│   ├── database/             SQLite 连接 + 迁移执行器
│   ├── logging/              slog 构造
│   └── web/                  JSON 响应/解码 + 中间件
└── version/                  构建信息
```

## 快速开始

```bash
mise install     # 安装固定版本 Go 1.27.5
```

协议密钥放在本地 JSON 配置 `config/protocol.json`（已入库，仅适用于私有部署；泄露需立即轮换）。
环境变量可覆盖配置文件。默认配置已包含当前客户端使用的 JHHU02 启动密钥、FZJH02/FZJH03 密钥与本地域名：

```bash
mise run run
# 等价于：FF_HTTP_ADDR=127.0.0.1:8080，数据目录 ./data，协议配置 config/protocol.json
```

启动后：

```bash
# 引导应答是 JHHU02 容器；客户端会解出 serverList/updateList/socketList
curl -s http://127.0.0.1:7901/api/service/get_game_config

# 健康检查（普通 JSON）
curl -s http://127.0.0.1:7901/healthz
```

协议配置缺失或 key/iv 为空时，协议路由不会注册，普通健康检查与示例模块仍可用；真实客户端联调必须提供。环境变量优先于 `config/protocol.json`。

## 配置

配置文件 `config/protocol.json` + 环境变量覆盖。参考 `.env.example`：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `FF_ENV` | `dev` | `dev` / `staging` / `prod`；`prod` 输出 JSON 日志 |
| `FF_HTTP_ADDR` | `127.0.0.1:8080` | HTTP 监听地址，默认仅回环；局域网访问需显式改为 `0.0.0.0:8080` 等。官方客户端接管时通常是 `127.0.0.1:7901` |
| `FF_SINGLE_PLAYER` | `false` | 启用单机功能。监听、业务和长连接配置须使用回环地址。 |
| `FF_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `FF_SHUTDOWN_TIMEOUT` | `10s` | 优雅退出等待上限 |
| `FF_DATA_DIR` | `./data` | 数据目录（SQLite、会话密钥、token、设备 ID） |
| `FF_DB_PATH` | `$FF_DATA_DIR/game.db` | SQLite 文件路径 |
| `FF_PROTOCOL_CONFIG` | `config/protocol.json` | 协议密钥/域名本地配置 |
| `FF_PROTOCOL_MAGIC` | 配置值 | 启动容器 magic（默认 JHHU02） |
| `FF_BOOTSTRAP_KEY_HEX` | 配置值 | 覆盖启动密钥（32 字节 hex） |
| `FF_BOOTSTRAP_IV_HEX` | 配置值 | 覆盖启动 IV（16 字节 hex） |
| `FF_CLIENT_KEY` | 配置值 | 覆盖 FZJH02/FXXF03 client key（32 字符） |
| `FF_SESSION_KEY` | 配置值 | 覆盖 FZJH03 会话 key（32 字符） |
| `FF_PRIVATE_UUID` | 配置值 | 覆盖本地设备 UUID（32 字符） |
| `FF_BACKEND_HOST` | `http://127.0.0.1:7901/` | 下发给客户端的业务/更新 host |
| `FF_SOCKET_HOST` | `127.0.0.1:7901` | 下发给客户端的 socket host |
| `FF_AUTH_MODE` | `off` | `off`（保持客户端兼容；非回环监听地址启动日志告警）/ `token`；token 模式要求 `/api/v5/*` 带租户令牌 |
| `FF_AUTH_HEADER` | `X-FF-Token` | 租户令牌头；也接受 `Authorization: Bearer`、`?ff_token=`、Cookie |
| `FF_ADMIN_TOKEN` | 空 | 管理员引导令牌；token 模式必填，用于 `/admin/auth/tenants` 和 GM 管理 |
| `FF_GM_MODE` | `test` | `test`（官方语义）/ `all`（全放行）/ `off`（全部 404） |
| `FF_PAY_MODE` | 单机 `short`，否则 `off` | `short`（点击即发货，仅 `FF_SINGLE_PLAYER=true`）/ `off`（保留官方失败信封） |
| `FF_RELEASE_DIR` | `$FF_DATA_DIR/release` | 本地 APK/热更目录，读取 `manifest.json` |
| `FF_RELEASE_BASE_URL` | `FF_BACKEND_HOST` | 更新下载链接前缀 |
| `FF_RELEASE_PUBLIC_KEY` | 空 | 可选 Ed25519 公钥 PEM；配置后服务端启动校验 manifest 签名 |
| `FF_UPDATE_VERSION_CODE` | `2102` | 无 manifest 时的版本号 |
| `FF_UPDATE_VERSION_NAME` | `2.1.02` | 版本名 |
| `FF_UPDATE_FORCE` | `false` | 有 manifest 时是否强制更新 |
| `FF_METRICS_ENABLED` | `true` | 是否暴露 Prometheus 文本指标 `GET /metrics` |
| `FF_SLOW_REQUEST_THRESHOLD` | `500ms` | 慢请求告警阈值；`0` 关闭慢请求告警 |

## 可观测性

- `GET /metrics` 输出 Prometheus 文本格式指标：`ff_http_requests_total{method,route,status}`、`ff_http_request_duration_seconds`（直方图）、`ff_http_requests_in_flight`、`ff_http_slow_requests_total`、`ff_process_uptime_seconds`。`route` 使用 Go mux 的 pattern，避免高基数路径标签。
- 每个请求记录一条 `http span` 结构化日志（`trace_id` / `span_id` / `parent_span_id` / `route` / `status` / `duration_ms`）；请求头带合法 W3C `traceparent` 时延续同一 trace，否则生成新 trace，并在响应头回写 `traceparent` 与 `X-Trace-Id`。
- 超过 `FF_SLOW_REQUEST_THRESHOLD` 的请求额外输出 `slow request` Warn 日志并计入 `ff_http_slow_requests_total`。
- `/metrics` 与 `/healthz`、`/version` 一样在 token 鉴权模式下保持公开。

## 协议与官方契约

| 方法 | 路径 | 容器 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/service/get_game_config` | JHHU02 | 三层嵌套：`{errcode,data:"<渠道分键 JSON>"}` |
| POST | `/api/service/exchange_publickey` | JHHU02 | 下发 `FZJH02`（client key）、`FZJH03`（会话 key + IV）、`FXXF03` |
| POST | `/api/service_android/get_version_info` | JHHU02 | 无 release manifest 时 `versionCode=1,isOpen=no`；有 manifest 时回本地 APK 的 `url/md5/size` |
| GET | `/api/service_android/get_uuid` | JHHU02 | 签发本地 32 位设备 UUID |
| POST | `/api/service_android/update_uuid` | JHHU02 | 确认并落盘 |
| GET | `/v1/checkUpdate` | JHHU02 | 有 release manifest 时回本地热更 `new_ver/md5/cdn/size`；否则 `errcode=1`（官方同义） |
| GET | `/v1/getMd5List` | JHHU02 | `errcode=5`，跳过全量 MD5 校验 |
| GET | `/api/v5/get_time` | FZJH03 | 服务器秒级时间 |
| GET | `/api/v5/get_token` | FZJH03 | 32 位 token，后续响应签名使用 |
| GET | `/api/v5/get_partition_list2` | FZJH03 | 分区列表 |
| POST | `/api/v5/upload_user_file_3/{flag}/{cheat}` | FZJH03 | 仅接受 `cheat=3`；`_4/_5` 只隔离不覆盖活档 |
| GET | `/api/v5/download_user_file_2` | FZJH03 | `data` 是二层密文，解出角色数组；注入轮换后的 `primeryKey` |

响应签名：除 `get_time/get_token/report_cheat/getWebConfig` 外，`/api/v5/*` 响应带 `time/nonce/signature`，`signature = md5(time&nonce&body&token)`。签名是对 **加密后的响应体** 计算，客户端逐字节校验。

SQLite 侧保持官方语义：

- `primeryKey` 每次上传/下载轮换；下载时写入角色对象。
- 角色档按 `(account_id, userid)` 保存，槽位表保留 1..5 槽与 active 标记。
- `upload_user_file_4/5` 原文进 `save_quarantine`，绝不覆盖活档。
- v1/v2 备份包校验 manifest、路径、大小、SHA-256；拒绝 zip slip、未登记条目和重复路径。

## 本地更新 / APK / 签名链

APK 组装只走现有 `tools/build-singleplayer.ps1`：它解码官方基线、合入**已验证的官方 updatePackage**、注入 Go `lib/arm64-v8a/libffserver.so`、清理 Python `jhserver.zip`/pybin、再对齐签名。`ffrelease` 负责验证产物和发布更新清单，不重复实现注入。

```bash
# 1) 生成 manifest 签名密钥
go run ./cmd/ffrelease keygen -private config/release_ed25519.pem -public config/release_ed25519.pub.pem

# 2) 构建 Go APK（委托 tools/build-singleplayer.ps1），并静态验证
go run ./cmd/ffrelease build-apk -out-dir dist \
  -version-code 2103 -version-name 2.1.03 \
  -keystore build/signing/singleplayer-debug.keystore

# 3) 先让 tools/officialupdate 取得官方 updatePackage 的可信 version/md5/size，
#    再发布；普通 ZIP、伪造 MZIP 或 MD5/大小不匹配都会被拒绝
go run ./tools/officialupdate -cache third_party/official/hotupdate > officialupdate.json
go run ./cmd/ffrelease client-update \
  -officialupdate officialupdate.json \
  -out data/release -key config/release_ed25519.pem \
  -apk dist/ff-go-backend-singleplayer-<version>-arm64.apk -base-url http://127.0.0.1:7901

# 4) 真机安装/启动验收
powershell -NoProfile -ExecutionPolicy Bypass -File tools/verify-singleplayer-apk.ps1 \
  -Apk dist/ff-go-backend-singleplayer-<version>-arm64.apk -Install
```

- `build-apk` 会检查 APK 必须含 `lib/arm64-v8a/libffserver.so`、`assets/ff-protocol.json`，且不得含 `assets/jhserver.zip`、`libpybin.so`、Python 戳记。
- `client-update` 必须读取 `-officialupdate` 的 `version/md5/size`（或同时提供 `-expected-md5`、`-expected-size`），并校验实际文件 MD5、大小和 `MZIP` 头；仅 `MZIP` 魔数不会通过，manifest 写入 `format=mzip, verified=true`。
- 服务端启动时必须重新校验 manifest 的文件存在性、MD5、大小（不可省略）；不合法就不启用更新闸门。
  服务端启动在配置 `FF_RELEASE_PUBLIC_KEY` 时校验 manifest 的 Ed25519 签名；未配置时只校验
  文件存在性、MD5、大小。`ffrelease verify` 可独立手工验签。
- `GET /local/update/{file}` 只放行 manifest 中登记的 APK/updatePackage，不暴露目录内其它文件；
  每次下载前重新打开并校验当前文件 MD5/大小，启动后替换同名文件会被拒绝（HTTP 409）。
- `verify-singleplayer-apk.ps1` 做静态检查；带 `-Install` 时执行 `adb install`、启动客户端、等待内嵌 Go 服务 `/healthz` 并可查进程。

## 多租户鉴权

`FF_AUTH_MODE=token` 时，`/api/v5/*` 业务请求必须带租户令牌；引导、时间、token、更新、健康检查仍然公开。推荐流程：

```bash
# 管理员引导令牌创建租户（返回的 token 只显示一次）
curl -s -X POST http://127.0.0.1:7901/admin/auth/tenants \
  -H 'Authorization: Bearer $FF_ADMIN_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"account_id":"tenant-a","role":"player"}'
```

- 租户令牌会被哈希保存到 `tenant_tokens`，撤销后立即失效。
- 中间件会校验 `userid` 是否属于该账号，并把 `uuid/userid` 规范化为鉴权结果，防止跨租户读写。
- 客户端接入方式：APK/启动器注入 `X-FF-Token`（或 `Authorization: Bearer` / `ff_token` query）。单机默认 `off`，不改变原客户端行为。

## GM / 测试接口

- `FF_GM_MODE=test`：官方语义，生产环境只放行 `uuid` 含 `fzjhtest` 的请求。
- `FF_GM_MODE=all`：单机/自用部署全放行。
- `FF_GM_MODE=off`：全部 404。
- `FF_AUTH_MODE=token` 下，管理员令牌（`FF_ADMIN_TOKEN` 或 admin 租户）可直接调用 GM，不需要 `fzjhtest`。

## 支付短路

`POST /api/v5/check_pay_sign` 仅在单机模式（`FF_SINGLE_PLAYER=true` 且 `FF_PAY_MODE=short`）
不调用 IAP/渠道；命中本地商品目录时**当场发货**，非单机或 `FF_PAY_MODE=off` 保持官方失败信封：

- 元宝入 `wallet` 账号账本；
- 月卡/雅士写 `_shop.privilege` 的 30 天到期时间；
- `points` 累加 `_recharge.totalRecharge`，首充/每日充值/累计充值活动直接读取；
- 带 `order_id/trans_id` 时幂等，重试不会重复发货；未知商品仍回失败，避免“点了成功但没发货”。

本地商品目录与 `/local/recharge` 共用：`com.mkjump.fzjha.product1..5`、`product124`。

## 钱包

`wallet` 是内部账本（客户端没有独立钱包接口），后续商店/活动/奖励统一走它：

- 账号级币种：`yuanbao`；其余币种按 `role_id` 分桶。
- `Credit` / `Debit` 在一个 SQLite 事务内完成余额与流水写入。
- 每个业务操作必须带 `IdempotencyKey`；重复请求返回原结果，不同参数复用同一 key 会报冲突。
- 余额永不为负；币值上限 `1e12`；未知币种拒绝。
- `ImportLegacy` 可导入 `wallet.json`（schema v2：`currencies` + `roles`）。
- `Snapshot` 供角色档投影/对账使用。

## 数据库与迁移

- 迁移文件放在模块内 `migrations/NNNN_*.sql`，通过 `//go:embed` 编译进二进制。
- 启动时按 `模块名/文件名` 排序执行，已应用的版本记录在 `schema_migrations`，可重复启动。
- 只追加新迁移文件，不要修改已应用的 SQL。
- 删除 `$FF_DATA_DIR` 即重置全部存档与账本。

## 部署到 Android

```bash
mise run build:android        # GOOS=android GOARCH=arm64 CGO_ENABLED=0
file bin/android/ff-go-backend

adb push bin/android/ff-go-backend /data/local/tmp/ff-go-backend
adb shell chmod +x /data/local/tmp/ff-go-backend
adb shell "FF_DATA_DIR=/data/local/tmp/ff-data FF_HTTP_ADDR=127.0.0.1:7901 \
  FF_PROTOCOL_CONFIG=/data/local/tmp/config/protocol.json /data/local/tmp/ff-go-backend"

# 需要从宿主机访问时
adb forward tcp:7901 tcp:7901
```

Android 构建使用纯 Go SQLite 驱动 `modernc.org/sqlite`。APK 通过启动器从 ARM64 原生目录运行该 PIE 可执行文件。完整步骤见 [单机 APK 构建](docs/android-build-pipeline.md)。

## mise 任务

| 任务 | 说明 |
| --- | --- |
| `mise run build` | 编译本机可执行文件到 `bin/` |
| `mise run build:android` | 交叉编译 Android/arm64 到 `bin/android/` |
| `mise run run` | 本地运行 |
| `go run ./cmd/ffrelease` | APK 验证/官方热更发布/签名工具 |
| `mise run test` / `test-race` | 单元测试 / 竞态检测 |
| `mise run test:takeover` | 真实组合根 + 加密协议的官方路由接管测试 |
| `mise run vet` / `fmt` / `tidy` | 静态检查 / 格式化 / 依赖整理 |
| `mise run check` | 提交前检查：vet + test + takeover |
| `mise run clean` | 清理 `bin/` |

Go 版本由 `mise.toml`、`mise.lock`（7 平台校验和）与 `go.mod` 三重固定为 1.27.5。

## 新增业务模块

1. 复制 `internal/modules/players` 为 `internal/modules/<name>`，去掉不用的代码。
2. 实现 `Name() string`、`Migrations() fs.FS`（无表返回 `nil`）、`Register(*http.ServeMux)`。
3. 在 `internal/app/app.go` 的 `modules` 列表里注册一次。
4. 迁移文件命名为 `0001_*.sql`，版本前缀会自动使用模块名，避免冲突。
5. 新模块需要钱包时注入 `wallet.Ledger`；需要协议时注入 `*protocol.Store`。

## 设计取舍

- **官方契约优先**：响应字段、容器、签名、错误码先对齐官方；单机化改动必须单独标注。
- **不用 ORM**：SQL 显式可见，便于调试与索引优化。
- **单写连接**：SQLite 只允许一个写者，WAL + `busy_timeout` 下由连接池排队，避免 `SQLITE_BUSY`。
- **UUID 与毫秒时间戳**：ID 用标准库 `uuid`，时间统一存 UTC 毫秒整数。
- **可选多租户鉴权**：默认 `FF_AUTH_MODE=off` 保持官方客户端兼容；`token` 模式要求
  `/api/v5/*` 携带租户令牌，并校验角色归属。单机模式强制回环监听。

## 兼容性边界

- 官方 **769 条 method+path / 764 个端点名**已全量入库并挂载（`internal/officialapi/routes_gen.go`）；
  业务处理器按域实现，未实现官方端点返回显式 `errcode=1, implemented=false`，不伪装成功。
- 已接行为：启动握手、本地更新闸门、账号/角色/5 槽切档、存档上传/下载与备份包、钱包账本、
  经济/商店/活动/家园/门派/战斗/排行等官方路由；单机扩展（GM、充值短路、存档导入导出、
  挂机信息）与官方兼容核心分开。
- 行为级剩余差距：实时双端 PvP/观战传输、公共地皮互访、部分排行榜指标、第三方支付渠道
  回调/真实订单、端外消息通知和定时后台任务；详见 [服务接管审计](docs/compat/takeover-audit.md)。
- 协议密钥集中在 `config/protocol.json`（私有仓库入库）；环境变量可覆盖；对外分发 APK/仓库前必须轮换或剥离。
