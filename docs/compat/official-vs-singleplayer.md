# 官方后台 → 单机 Python：改动审计

> 依据：本仓库 `template/src` 的官方 PHP 后台与客户端契约、当前单机 Python
> 源码扫描（`fz_api/*.py` + `fz_boot_server.py`，694 个端点名；注释/字符串安全扫描），以及
> `docs/compat/endpoint-matrix.csv`。本文只分析语义差异，不是逐行 diff；
> Python 仅作对照，不参与当前构建或运行。

## 1. 接口面

| 口径 | 数量 |
| --- | ---: |
| 官方未注释路由（method+path） | **769** |
| 官方端点名 | **764** |
| 单机 Python 端点名 | **694** |
| 双方都有 | **644** |
| 官方有、Python 无 | **120** |
| Python 有、官方无 | **50** |

官方独有集中在：

- **支付/回调/订单**：`apple_pay`、`check_apple_pay_message`、`get_pay_result`、
  `upload_receipt`、`upload_pay_log`、`weixin_notify`、`zhifubao_notify`、
  `update_order_state` 等。
- **实时战斗/组队**：`GroupFightController` 11 条、`FightController` 5 条、
  `fight`/`fight_process`/`join_room`/`get_fight_msg` 等；官方另有 Java PvP 服与
  socket 9529，Python 单机没有实时层。
- **更新/分发**：`update_game_version`、`generate_update_files`、`check_update`、
  `get_md5_list`、`check_cdn`、`dl_notify`。
- **运营/定时**：`/api/cron/*` 9 条、`/api/process/*` 1 条、`CrontabController` 6 条。
- **账号/后台/调试**：`verify_publickey`、`verify_publickey_2`、`get_publickey_2`、
  `get_account_state`、`view_account_info`、部分 `test_*`、`server_check`。

Python 独有的 50 个端点主要是**私服运营/调试扩展**：

- 存档备份：`save_export`、`save_import`、`save_import_list`、`save_delete`；
- GM：`gm_*`、`test_*`、`createFistInfo`、`finishFistTask`、`speedUpFistTask` 等；
- 单机便利：`buy_huashan_goods`、`challengemap_abort_entry`、`login`（本地账号）、
  `add_currency_by_type`、`del_all_data`；
- 大小写/别名兼容：`getFistFootInFo`、`getFistTasks` 等客户端实际调用的名字。

> 结论：Python 的功能覆盖是“客户端现役玩法优先”，不是“官方后台全量”。真实客户端
> 不调的支付/运营/实时战斗路由被有意省略；Go 已挂载全部官方路由，但要做到与官方
> **行为级**一致，仍需把这 120 条逐域补齐，不能只以 Python 覆盖率为目标。

## 2. 运行形态

| 维度 | 官方 PHP | 单机 Python | 本项目 Go |
| --- | --- | --- | --- |
| 部署 | 线上多租户，PHP/Slim + MySQL + Redis | APK 内嵌 CPython（Java 闸门 7901 → 7902） | 单静态二进制（目标 7901） |
| 账号 | 渠道/分区/多账号，Redis 会话 | 固定本地身份 + 主动角色指针，单账号 | 账号/角色/5 槽模型 + 可选 token 多租户鉴权（默认 off） |
| 角色真源 | 服务端 MySQL | **客户端上传存档** + 服务端 JSON 账 | SQLite 存档 + 账本 |
| 存储 | MySQL 事务/索引 | 多 JSON 文件 + 原子写；跨文件无事务 | SQLite + 显式事务 |
| 内容 | DB/配置表 | 运行时解析客户端 Lua（`client_fz/res/script`） | 构建期嵌入快照 + 模块内配置 |
| 路由 | Slim Controller 注册 | 模块自动扫描 + boot 内联 + 宽容兜底 | 官方全量路由表 + 显式 registry |
| 更新 | CDN + MD5 清单 | `checkUpdate`/`getMd5List` 本地闸门（`/v1/getMd5List` 回 errcode 5 跳过校验） | 本地 manifest 闸门（`/v1/getMd5List` 同样回 errcode 5）；APK/热更文件 MD5+大小强制校验 |
| 支付 | 真实渠道/订单/回调/验签 | `check_pay_sign` 短路开通，无真实订单 | 单机短路发货（钱包/月卡/累计充值，幂等）；生产或 off 保持官方失败 |
| GM | Web 后台 22 控制器 + TestController | 游戏内 GM 50 接口 + 私服调试端点 | 官方路由 + `FF_GM_MODE=test/all/off`；生产守卫 |
| 日志 | 线上日志/统计 | `boot_log.txt` + 本地流水 | slog + SQLite 流水 |

## 3. 协议层改动

- **引导接管**：官方 `get_game_config` 由 native 硬编码请求；Python/Go 把
  `serverList/updateList/socketList` 全部改到本机，客户端无感。
- **密钥交换**：官方 `exchangePublicKey` 用 `uuid+nonce+time` 派生 `sxxkey`，
  每个 uuid 有独立 `cxxkey`；Python 持久化一把随机会话密钥并固定 client key；
  Go 已按官方密钥表格式返回 `FZJH02/FZJH03/FXXF03`，但 client key 目前是全局的
  （单机单账号可接受，多账号前要按 uuid 分键）。
- **响应签名**：客户端对 `/api/v5/*` 校验 `time/nonce/signature`，公式
  `md5(time&nonce&body&token)`；官方豁免列表与 Python/Go 一致。
- **下载存档双层密文**：`download_user_file_2` 的外层是正常 FZJH03 响应，`data`
  仍是 FZJH03 密文字符串；Python 与 Go 都按客户端实际行为实现，官方 PHP 代码里
  的 `withJson` 结构不能直接照抄。
- **`primeryKey`**：官方每次上传/下载轮换，用于 SL 检测；Python 历史上用角色 key
  代替，Go 已改为按 userid 轮换并注入下载档。
- **`dataVer`**：官方/Python 都要求数字；Go 后续业务接口需保持。
- **MD5 闸门**：官方清单会让客户端逐字节校验；Python 和 Go 的 `/v1/getMd5List` 都回
  `errcode=5` 跳过全量校验（Go 的 `/api/service/get_md5_list` 回 `errcode=1`“无更新文件”），
  否则热更层与 APK 内置文件互相遮蔽会永久“文件损坏”。

## 4. 存档 / 钱包

- 官方：`tbl_user.userAttr` + `tbl_user_file` + MySQL 事务，账号/角色/云档由服务端持有。
- Python：客户端存档为真源；服务端保存角色档、账号资产、角色级 state；
  v1（单角色）到 v2（账号 + 5 槽 + 角色 state）+ ZIP 导入导出；原子写/事务日志/隔离档。
- Go：已落 `role_saves` + `account_slots` + `primery_keys` + `save_quarantine` +
  v1/v2 备份包；`primeryKey` 轮换、`upload_user_file_4/5` 隔离、双层下载密文已对齐。
- 钱包：官方 MySQL 账本/流水；Python 统一到 `wallet.json` schema v2（账号元宝 +
  角色桶）；Go 改为 SQLite `wallets` + `wallet_transactions`，持久幂等键，
  `ImportLegacy` 兼容旧 JSON。

仍存在的差异：

- Python 的 5 槽已有完整“空槽建号/切档/传承”流程；Go 已落槽位、切档、登录和传承接口，
  与 Python 的差异主要在旧 JSON 迁移路径和部分历史字段净化。
- Python 的 `role_data` 会做大量字段净化、镜像、对账；Go 按域使用角色档并保护服务端字段，
  仍非全量镜像。
- 官方 `create_account`/`create_role`/`get_game_user_info_2` 已移植；剩余差异主要在旧档迁移和
  个别历史字段的容错口径。

## 5. 经济与活动

- 官方按活动配置/时间窗口 + 服务端权威发奖；Python 为单机长期开放，活动表来自
  `ARCHIVE/game-data` 与客户端 Lua，奖池/货架/价格有大量本地化推导。
- Python 已建立唯一钱包、发奖回执、活动隔离；`TODO.md` 与 `docs/140/141` 仍记录
  夺宝/珍品阁/历练/丹青等官方规则偏差与旧档迁移缺口。
- 首充越权在 2026-12-22 已修（面板/领取共用判定），但历史成品 APK 曾内嵌旧服务端，
  交付一致性需要按 `STAMP_JH`/内嵌 zip 字节断言复验。
- 支付：Python 商品展示 + `check_pay_sign` 短路，无真实订单/回调；Go 在单机模式复用本地
  商品目录短路发货并写钱包/月卡/累计充值，生产或 `FF_PAY_MODE=off` 不伪造成功。

## 6. 安全 / 调试 / 构建

- Python 默认只监听 `127.0.0.1`（早期 `0.0.0.0` 已修），但没有认证；本机其他进程
  仍可访问 GM/存档导入/改钱接口。
- `FZ_DEV_TOOLS=1` 才开放状态页、`/__probe`、`/bridge/bank`；发布版默认关闭。
- 单机激活闸已强制关闭（`_DANJI=False`、`/fz_license` 恒真）；官方远程后台依赖被移除。
- APK 交付链：Lua 补丁 + 热更层 + `jhserver.zip` + `pyroot` + `STAMP_JH` +
  `fzlocal_md5list.enc`；成品曾出现“APK 内嵌旧服务端”而 14 项闸门全绿，
  原因是审计只做片段断言，未比对内嵌 zip 字节。
- Go 的客户端兼容路由表已全量入库（769 条），业务处理器按域逐步实现；POST 优先、
  未实现端点不会被伪装成成功。默认 `FF_AUTH_MODE=off` 保持官方客户端兼容；开启
  `token` 后 `/api/v5/*` 需要租户令牌，并由中间件校验角色归属。单机监听回环地址，
  GM 由 `FF_GM_MODE` 控制，生产默认拒绝。
- Go APK 走 `tools/build-singleplayer.ps1`：注入 `libffserver.so`、移除 Python 载荷。
  `ffrelease` 只发布带 `officialupdate` 可信 MD5/size 的 MZIP 和签名 manifest；服务端启动强制校验
  manifest 的文件存在性、MD5/大小，配置 `FF_RELEASE_PUBLIC_KEY` 时再校验 Ed25519 签名
  （未配置则不验签）；每次下载前重新校验当前文件 MD5/大小，启动后替换会被拒绝。
  `ffrelease verify` 可手工验签。

## 7. 对 Go 全量复现的约束

1. **120 条官方独有端点**：支付/回调、组队战、cron、更新分发、后台/调试。Go 路由表已全量
   挂载；行为级对齐仍需逐域实现，其中支付/渠道回调在单机场景需要明确“保留/裁剪”的产品决策。
2. **50 条 Python 独有端点**：Go 已实现 32 条；剩余 18 条中 8 条是拳脚 camelCase 别名、
   1 条是上传前缀，实际缺口 9 条（华山批量购买、GM 重置、7 项 GM）。
   这些应作为独立可选扩展，默认不混入官方兼容核心。
3. **架构保持模块化**：官方 Controller 只作为语义参考；Go 侧按 domain 包拆
   （account/save/economy/martial/homeland/sect/activity/fight/ops），路由表与处理器分离。
4. **域名**：源码模块统一 `aliveranme.io/ff-go-backend`；对外服务域名映射见
   `domains.md`。
5. **验收**：每个域的实现都要有官方/Python 请求-响应夹具或真实客户端抓包比对；
   路由表数量、处理器覆盖率、未实现端点清单要随代码更新。


## 官方 PHP 与客户端响应形状的硬约束

- 客户端 `BaseHttp:createGetResponseFunction` 固定把 `responseData.data` 交给业务回调，因此
  `data` 必须是客户端读取的结构。官方部分旧接口（如 `GroupController:getUserIntimacy`）把
  `intimacy` 放在顶层，移植时需以客户端契约为准，统一放进 `data`。
- 官方 GM/测试路由有守卫：`!is_production() || uuid 以 fzjhtest 开头`；Go 侧 `gm` 域复现
  该守卫，默认 `FF_GM_MODE=test`，单机/自用可显式切换 `all`，`off` 则全部 404。
- 官方日常点数/奖励以 Redis + MySQL 实现；单机侧落 SQLite/角色档，但保留官方 errcode、
  每日上限、领取幂等与 board 排序口径。
- 官方 `Response::success()` 只有 `errcode=0`，客户端会把缺失的 `data` 当 `{}`；需要结构化
  数据的接口必须显式给 `data`，不能依赖隐式空对象。
