# 域 E 修复记录

- 审查报告：`docs/audit/go-audit/domain-E.md`（252 条，78 条缺陷）
- 工作树含其他并行工作流未提交改动；本次仅改动域 E 所有权内模块，未回退他人改动，未 commit。

## 统计

| 处理 | 数量 |
| --- | ---: |
| 已修复 | 44 |
| 记录-不确定 | 0 |
| 记录-待决策 | 14 |
| 待他域处理 | 20 |
| 暂缓 | 0 |
| **缺陷合计** | **78** |

| 缺陷等级 | 已修复 | 记录-待决策 | 待他域处理 |
| P0 | 13 | 3 | 7 |
| P1 | 21 | 5 | 7 |
| P2 | 10 | 6 | 6 |

## 测试与构建

- `go build ./...`：通过。
- 任务给出的测试命令中 `./internal/modules/officialapi` 在本仓库不存在（实际路径为 `./internal/officialapi`），原样运行会报该目录不存在；替换为真实路径后运行：
  `go test ./internal/modules/saves ./internal/modules/savetransfer ./internal/modules/archive ./internal/modules/account ./internal/modules/roledata ./internal/officialapi ./internal/modules/gameapi ./internal/modules/common ./internal/modules/wallet ./internal/platform/... -count=1`
  → **206 passed, 3 failed**。3 个失败均为 `internal/platform/contentmeta` 的既有失败（`TestEmbeddedManifestIsValid`/`TestEmbeddedManifestMatchesSnapshots`/`TestEveryManifestAssetUsesGeneratedDecoder`：102 个内嵌内容文件 vs manifest 94、schema 112 vs 104、shop loader 缺少生成 decoder 引用），与本域改动无关，来自工作树中其他工作流对内容/扩展快照的未提交改动，未改动测试期望掩盖。
- 补充运行 `go test ./internal/integration -count=1`：21 passed, 2 failed。其一 `TestProtocolHandshakeAndRoleBootstrap` 仍断言旧行为（无 `_challengemap` 时 `challengeMapCompleted` 必须为数组），与 G7-324 审计规则「缺失时省略键」冲突，属既有集成断言待主线程按新契约更新；另一 `TestSinglePlayerIdentityRechargeCatalogAndViewingPrivilege` 在本工作树基线（非本域 miscextra 本地充值商品键映射）上不通过，本域未改 `miscextra`。
- 新增/补充回归测试：`saves/regression_test.go`、`account/regression_test.go`、`savetransfer/regression_test.go`、`officialapi/respond_test.go`，并同步更新 `saves/handler_test.go`（1e12 上限测试值）、`account/handler_test.go`（challengeMapCompleted 可选契约）。

## 改动文件

- `internal/modules/saves/migrations/0002_save_pending_lastgood.sql`
- `internal/modules/saves/document.go`
- `internal/modules/saves/handler.go`
- `internal/modules/saves/store.go`
- `internal/modules/saves/handler_test.go`
- `internal/modules/saves/regression_test.go`
- `internal/modules/savetransfer/restore.go`
- `internal/modules/savetransfer/service.go`
- `internal/modules/savetransfer/model.go`
- `internal/modules/savetransfer/module.go`
- `internal/modules/savetransfer/progress.go`
- `internal/modules/savetransfer/progress_store.go`
- `internal/modules/savetransfer/backups.go`
- `internal/modules/savetransfer/regression_test.go`
- `internal/modules/account/migrations/0003_role_backups.sql`
- `internal/modules/account/handler.go`
- `internal/modules/account/handler_extra.go`
- `internal/modules/account/store.go`
- `internal/modules/account/login_payload.go`
- `internal/modules/account/handler_test.go`
- `internal/modules/account/regression_test.go`
- `internal/officialapi/respond.go`
- `internal/officialapi/respond_test.go`
- `internal/modules/gameapi/module.go`
- `internal/platform/protocol/session.go`

## 逐项处理

| 编号 | 处理 | 改动文件 | 说明 |
| --- | --- | --- | --- |
| G0-23 | 已修复 | internal/modules/account/handler.go; internal/modules/account/store.go; internal/modules/account/regression_test.go | create_account 对已存在 uuid 的 userid=-1 回 errcode=1；-3 按角色档指纹复用已有角色（忽略 userid/primeryKey），不再重复造角色；新号 -1 仍回 0 兼容现有流程。 |
| G0-30 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/handler.go; internal/modules/saves/store.go | 收档前递归 sanitize_numbers（倍率 10000/气血内力 1e9/其余 1e12，非有限归 0）、时间字段钳制、ckLimit 容量合并；坏 JSON/非角色文档显式回 errcode=1 并隔离；写前保留 lastgood。全量业务属性以客户端为真源的单机口径未改（见 G5-38 说明）。 |
| G0-35 | 记录-待决策 | 无（telemetry/account report_cheat 本次未改行为） | report_cheat 保持官方空实现，telemetry 非本域；是否补风控去重/落库需产品定口径，故记录。 |
| G0-41 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/handler.go | 同 G0-30 簇：收档净化数值/时间、坏档显式失败、lastgood 回退；业务属性直通属单机产品边界未变。 |
| G0-118 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/regression_test.go | normalizeRoleDocument 对 read_book.startTime 与 _flags["打坐时间"] 做数字/数字字符串兼容钳制（[0, now+60]），超范围归一。 |
| G1-03 | 已修复 | internal/modules/account/handler.go; internal/modules/account/store.go; internal/modules/account/migrations/0003_role_backups.sql; internal/modules/saves/store.go; internal/modules/account/regression_test.go | create_role 重置时按当前角色所在槽复用 slot_index、替换 role_id/userid，旧档文档与元数据写入 account_role_backups 后删除活档/account_roles；新角色首传不再落未购买槽，且同步 slots_bought。 |
| G1-05 | 已修复 | internal/modules/account/handler.go; internal/modules/saves/store.go; internal/modules/account/regression_test.go | create_role 重置路径在改动前检查 mailbox 未领附件（is_get=1 且 state!=1）回 errcode=7，读取异常回 8；upload_user_file_3/chongzhi/3 同闸。 |
| G1-07 | 记录-待决策 | 无（savetransfer/progress.go 结构未扩展） | v3 导出仍只含 slots/profiles/wallets/mailboxes/notices；inheritskin_theme/archive_accounts 绑定/分区/archive 统计等账号级 SQLite 状态缺少稳定的跨安装映射与冲突口径，需产品/跨域接口决策，未自造映射。 |
| G1-08 | 已修复 | internal/modules/saves/migrations/0002_save_pending_lastgood.sql; internal/modules/saves/store.go; internal/modules/saves/handler.go; internal/modules/savetransfer/restore.go; internal/modules/savetransfer/service.go; internal/modules/savetransfer/model.go; internal/modules/savetransfer/module.go; internal/modules/savetransfer/regression_test.go; internal/modules/saves/regression_test.go | 导入事务提交时写 save_import_pending(receipt 48 hex)；上传在身份校验前先判 pending，未带正确 m_fzImportReceipt 回 409 {importPending:true,saveStored:false} 并留证；下载附带 m_fzImportReceipt；带 receipt 上传成功后同事务清标记；导入响应新增 importPending。 |
| G1-10 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/handler.go; internal/modules/saves/regression_test.go | decodeRoleDocument/normalizeRoleDocument 先将 Lua JSON 的 \' 替换为 ' 再严格校验；解析失败/quarantine 不再静默回 errcode=0，改显式 errcode=1。 |
| G1-78 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/regression_test.go | 收档时 ckLimit/baseCkLimit 按 max 合并，不因旧客户端上传降级；归一阶段按 _shop.boxes 从官方 storage_boxes 快照计算 base+capacity（只增不降），下载同口径。 |
| G1-101 | 已修复 | internal/modules/account/login_payload.go; internal/modules/account/regression_test.go | get_game_user_info_2 从 _economy 状态与官方扩容表反查下发 bag_level/warehouse_level/arsenal_level/weaponhold_level（有值才发，避免 0 级错误）。 |
| G2-02 | 已修复 | internal/modules/saves/document.go | 下载 withPrimeryKey 仅在文档缺失/为 0 userid 时注入服务端 userid，不再覆盖角色档既有显示 userid；上传侧保留 userid 一致性校验。 |
| G2-04 | 已修复 | internal/modules/account/handler.go; internal/modules/account/store.go; internal/modules/saves/store.go; internal/modules/account/regression_test.go | 同 G1-03：重置沿用当前 active 槽，不新建存档位；首传槽解析优先匹配角色/空 active 槽且受 slots_bought 约束。 |
| G2-05 | 已修复 | internal/modules/account/handler.go; internal/modules/account/migrations/0003_role_backups.sql; internal/modules/account/regression_test.go | 重置在单个 SQLite 事务中完成：备份旧档→删除旧 role_saves/account_roles→创建新角色→写槽→切 active；失败整体回滚，不再遗留旧档与新角色割裂。 |
| G2-07 | 已修复 | internal/modules/account/handler.go; internal/modules/account/regression_test.go | 重置时从旧角色档提取账号级付费/幂等态（_shop.privilege/privilegeSettled/orders 与 gift| limits、_miscextra.recharge/yashi/email_auth、_mapshop.spend_tier）写入新角色 seed 档，首传经 serverOwnedFields 合并保留；角色级状态清空。 |
| G2-09 | 已修复 | internal/modules/account/handler.go; internal/modules/account/store.go; internal/modules/saves/store.go | 同 G2-05：重置单事务复用当前槽并清理旧角色，失败回滚。 |
| G2-11 | 已修复 | internal/modules/savetransfer/restore.go; internal/modules/saves/handler.go; internal/modules/saves/store.go; internal/modules/savetransfer/regression_test.go | 同 G1-08：import_pending receipt 阻止旧本地档打回，下载附带 receipt，上传成功清标记；回滚不留 pending（事务）。 |
| G2-15 | 已修复 | internal/modules/saves/handler.go; internal/modules/saves/store.go; internal/modules/saves/regression_test.go | 上传/下载优先取 auth 中间件身份；上传校验账号存在、account_roles 归属、非 active 且无既有档的角色拒绝 409、缺 userID 拒绝；active 指针仅在当前角色写时同步。 |
| G2-23 | 记录-待决策 | 无（archive/store.go 仅评估） | archive_records/counters/game_time/product_marks 为 account_id 维度；按角色拆分需改 archive 表结构与重置跨域接口（account→archive 需组合根/接口注入），且统计是否随角色重置需产品口径，故记录。 |
| G2-68 | 已修复 | internal/modules/saves/store.go; internal/modules/saves/handler.go; internal/modules/saves/migrations/0002_save_pending_lastgood.sql; internal/modules/saves/regression_test.go | 区分 ErrNoSave 与 ErrCorruptSave：无档回 errcode=1；校验和/JSON 损坏先尝试归一或 lastgood 回退并自愈落库；不可恢复回 errcode=2（客户端不会误判无存档去建号）。 |
| G2-120 | 记录-待决策 | 无（saves/roledata 未补 literary 归一表） | 缺官方 book/literary.lua 内容快照与 contentgen 配方；无表无法安全修 literaryId/剔除表外行，且本工作树 contentmeta 正由其他工作流改动，按规则不猜数据/不擅自改快照，记录待补内容快照。 |
| G2-166 | 待他域处理 | cmd/ff-go-backend/main.go:77-90（不在本域所有权） | 启动 ListenAndServe 端口占用重试/诊断需在 main/app 启动层实现，记录。 |
| G2-167 | 已修复 | internal/officialapi/respond.go; internal/officialapi/respond_test.go; internal/modules/saves/handler.go | Responder.Decode 明文 JSON 回退改由显式 FF_DEV_PLAINTEXT_BODY=1 或 FZ_DEV_TOOLS=1 开启，默认关闭；saves 上传解密失败不再静默回 errcode=0，隔离并回 errcode=1。 |
| G2-169 | 记录-待决策 | internal/modules/gameapi/module.go; internal/platform/protocol/session.go（已做稳定 token） | get_token 改为返回当前持久 token，不再每次 RotateToken，避免并发客户端互相打断响应签名；上行验签与按会话/账号绑定 token 属客户端配合/发布模式产品决策，未强行启用。 |
| G3-71 | 已修复 | internal/modules/savetransfer/backups.go | 导出落盘 temp 后重开 zip 逐条复核 manifest 声明的 size/sha256（verifyWrittenArchive）再 rename。 |
| G3-81 | 已修复 | internal/modules/savetransfer/backups.go; internal/platform/protocol/session.go | 备份/密钥 rename 后 fsync 父目录（syncDir，兼容平台忽略不可同步错误）。 |
| G3-104 | 记录-待决策 | 无（savetransfer/archive.go 仍拒绝 Python 真实 v2 布局） | 真实 Python v2 的 account/*.json、roles/*/state/* 需要逐项映射到 Go wallet/privilege/misc 等 SQLite 状态，静默忽略会丢数据；需先定映射/冲突口径，当前保持显式拒绝，记录。 |
| G3-116 | 记录-待决策 | 无（savetransfer/progress.go 未扩展统计） | archive 统计/标记属账号/世界级边界，跨机迁移或按角色清理需产品口径，记录。 |
| G3-118 | 记录-待决策 | 无（savetransfer/account.json 仅保留既有字段） | archive_accounts 邮箱/手机/登录计数/分区/绑定及 slot 扩展元数据未纳入 v3；绑定键全局唯一跨机冲突需产品决策，记录。 |
| G3-119 | 已修复 | internal/modules/savetransfer/progress.go; internal/modules/savetransfer/progress_store.go; internal/modules/savetransfer/regression_test.go | validateProgress 要求 slotsBought >= 最高角色/空槽位号；导出 readProgress 自动将 slotsBought 抬到最高槽位，避免导入压回 1 隐藏高阶角色。 |
| G3-123 | 已修复 | internal/modules/savetransfer/backups.go; internal/platform/protocol/session.go | Windows rename 增加有限重试（占用/拒绝访问/PermissionError 短暂错误，8 次退避）。 |
| G4-04 | 已修复 | internal/modules/savetransfer/restore.go; internal/modules/saves/handler.go; internal/modules/saves/store.go; internal/modules/saves/regression_test.go | 同 G1-08：pending 判定提前到身份校验之前，旧档首次上传回 409 importPending 让客户端重新下载；带 receipt 后清标记。 |
| G4-05 | 已修复 | internal/modules/saves/store.go; internal/modules/saves/regression_test.go | putRoleSaveTx 上传路径不再清空全部 active/抢指针：仅当 active_userid 匹配本角色或激活空槽时置 active；旧角色延迟上传只更新自身槽并保持 inactive，active 两表同步。 |
| G4-10 | 已修复 | internal/modules/saves/handler.go; internal/modules/saves/document.go; internal/modules/saves/store.go | 下载统一 normalizeRoleDocument（数值/时间/ckLimit 投影）后注入 primeryKey/receipt 再加密，响应与规范化口径一致；损坏回退 lastgood/errcode=2。 |
| G4-14 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/handler.go | 同 G0-30 簇：递归数值净化、时间钳制、坏值显式失败、lastgood；未做全量业务属性上限校验（单机客户端真源）。 |
| G4-17 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/store.go; internal/modules/saves/handler.go | 同 G0-30 簇：收档净化 + lastgood + 损坏回退/显式错误。 |
| G4-21 | 已修复 | internal/modules/savetransfer/restore.go; internal/modules/savetransfer/regression_test.go | restoreProfiles 改为删除所有不在导入快照 kept 集合内的本账号 account_roles（含无槽位孤儿行）。 |
| G4-28 | 已修复 | internal/modules/saves/store.go; internal/modules/saves/handler.go; internal/modules/account/handler.go; internal/modules/account/regression_test.go | 下载解析 DownloadRoleSave：header userid 缺失时回落有效 active 槽/指针（外来账号角色拒绝），空 active 槽保持无档；create_role 重置复用 active 槽并同步指针。 |
| G4-36 | 记录-待决策 | 无（platform/config/config.go 默认 auth off 未改；saves/savetransfer 已有归属/黑名单校验） | save_export/import_archive 已仅 SinglePlayer 挂载、上传/下载已校验归属与黑名单、明文回退已关闭；但默认 FF_AUTH_MODE=off 与 GM guard 属发布安全模式/GM 模块产品决策，改默认会破坏现有单机/测试启动，记录待决策。 |
| G4-44 | 待他域处理 | internal/modules/gm/guard.go:16-36; internal/modules/gm/module.go:160-230 | GM 审计日志/写操作幂等属 gm 模块，不在本域所有权，记录。 |
| G4-45 | 已修复 | internal/modules/savetransfer; internal/modules/saves | 同 G1-08：导入 pending/receipt 标记与上传拦截/下载解除链路。 |
| G4-73 | 待他域处理 | internal/modules/festival/handlers_events.go:287-313; internal/modules/miscsystems/official.go:508-576; internal/modules/economy/handler.go:176-247 | 七夕/周年兑换/货币上报幂等属对应玩法/经济模块，记录。 |
| G4-74 | 待他域处理 | internal/modules/economy/service.go:226-339,854-885; internal/modules/economy/handler.go:176-247 | 货币上报/发放幂等与客户端金额采信属 economy 模块，记录。 |
| G4-75 | 待他域处理 | internal/modules/festival; internal/modules/miscsystems; internal/modules/economy | 同 G4-73。 |
| G5-21 | 已修复 | internal/modules/saves/handler.go; internal/modules/saves/regression_test.go | 上传 409 响应在 pending 场景返回 data.importPending=true/saveStored=false（并附 primeryKey）；跨角色 409 仍保留 primeryKey。 |
| G5-38 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/handler.go; internal/modules/saves/store.go | 已补数值净化/时间钳制/坏档隔离/lastgood/显式错误；服务端不校验全部业务属性/成长上限的单机口径保持现状（公开联机需产品决策，见 G4-12/记录）。 |
| G5-42 | 已修复 | internal/modules/saves/handler.go; internal/modules/saves/store.go; internal/modules/account/handler.go; internal/modules/saves/regression_test.go; internal/modules/account/regression_test.go | upload_user_file_3/chongzhi/3 与 create_role 重置前查 mailbox 未领附件：有未领回 errcode=7、读异常回 8、不落档；重置不再绕过邮件闸。 |
| G7-71 | 待他域处理 | internal/modules/economy/service.go:475-480,542-584; internal/modules/shop/service.go:152-260（wallet 已提供 CreditInTx/DebitInTx） | wallet 已具备同事务接口；economy/shop 调用方未改用 roledata.InTransaction+wallet.InTx，属非本域文件，记录。 |
| G7-74 | 记录-待决策 | 无（同 G4-36） | 同 G4-36：单机/发布鉴权面与 GM 闸需产品决策；本域已完成上传归属/黑名单/明文回退收敛。 |
| G7-103 | 待他域处理 | internal/modules/activity/doc.go:150-160; internal/modules/zhenpinge/doc.go:80-88 | 活动旧档 v2 积分/已购/天缘 keys 迁移属 activity/zhenpinge 模块，记录。 |
| G7-104 | 待他域处理 | internal/modules/activity; internal/modules/zhenpinge | 同 G7-103。 |
| G7-110 | 记录-待决策 | 无（savetransfer 未支持真实 Python v1/v2 迁移测试） | 依赖 G3-104 的 Python v1/v2 布局映射决策；当前仅 v3 往返测试，记录。 |
| G7-233 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/handler.go; internal/modules/saves/store.go | 同 G0-30 簇：数值/时间净化、ckLimit 合并、lastgood/损坏回退。 |
| G7-243 | 已修复 | internal/modules/savetransfer; internal/modules/saves | 同 G1-08：import_pending 先于身份校验、旧档上传 409 importPending、带 receipt 清除。 |
| G7-249 | 待他域处理 | internal/modules/shop/service.go / handlers (buy_goods_3 cundangwei)；archive.PurchaseSlot 已存在 | 商店识别 cundangwei 并同请求调用 archive.Store.PurchaseSlot/失败退款属 shop 模块，记录。 |
| G7-250 | 记录-待决策 | 无（savetransfer/archive.go 未兼容 Python 真实 v2 布局） | 同 G3-104：需定 Python v2 布局/state 映射或收缩兼容声明，记录。 |
| G7-252 | 已修复 | internal/modules/savetransfer/backups.go; internal/platform/protocol/session.go | 同 G3-123：Windows rename 有限重试。 |
| G7-253 | 已修复 | internal/modules/savetransfer/backups.go; internal/modules/savetransfer/restore.go; internal/modules/saves/handler.go | 补导出落盘后复读校验、父目录 fsync、rename 重试与 import_pending 拦截链路。 |
| G7-268 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/handler.go | ckLimit max/容量合并与 Lua \' 转义修复均已实现（见 G1-78/G1-10）。 |
| G7-323 | 已修复 | internal/modules/account/login_payload.go; internal/modules/account/handler_extra.go; internal/modules/account/regression_test.go | get_game_user_info_2 与 legacy get_game_user_info 的 account.guanqialimit 返回 volume_1..volume_8=1 映射（不再是空对象），客户端据此解锁 m_volume。 |
| G7-324 | 已修复 | internal/modules/account/login_payload.go; internal/modules/account/regression_test.go | 从角色档 _challengemap.finished>0 键排序生成 challengeMapCompleted 数组；状态缺失/解析失败则省略键，不用 [] 清空客户端记录。 |
| G7-325 | 已修复 | internal/modules/saves/store.go; internal/modules/saves/handler.go; internal/modules/account/handler.go | 同 G4-28：下载回落有效槽自愈；create_role 复用 active 槽/重置而非盲建。 |
| G7-368 | 记录-待决策 | 无（同 G4-36） | 同 G4-36：默认 FF_AUTH_MODE=off/GM 发布鉴权需产品决策；本域已完成存档归属/黑名单/明文回退收敛。 |
| G7-414 | 已修复 | internal/modules/account/handler.go; internal/modules/account/handler_extra.go; internal/modules/account/store.go; internal/modules/saves/handler.go; internal/modules/account/regression_test.go; internal/modules/saves/regression_test.go | get_game_user_info_2、legacy get_game_user_info 与 save_upload 均检查 archive_accounts.blacklisted，命中回 errcode=1 blacklist 拒绝登录/上传。 |
| G7-415 | 记录-待决策 | internal/modules/gameapi/module.go:392-416（未改路由/依赖） | get_partition_list2 真实分区/邮箱需 gameapi 注入 archive.Store 或移除 gameapi 重复路由交由 archive；app.go 不在本域所有权且需组合根调整，记录待接线。 |
| G7-465 | 待他域处理 | internal/modules/gm/module.go:66-74 | client_ink GM 扩展端点属 gm 模块，记录。 |
| G7-485 | 已修复 | internal/modules/saves/store.go; internal/modules/saves/handler.go; internal/modules/account/handler.go | 同 G4-28/G7-325。 |
| G7-488 | 待他域处理 | internal/modules/miscextra/local_recharge.go:155-186,234-266 | 根因在 miscextra GrantLocalRecharge 对空 order_id 生成随机单号；/local/recharge 已校验非空，check_pay_sign 传入可空 orderID，需在 miscextra 按商品限制元宝包强制单号（本域未改非自有文件），记录。 |
| G7-489 | 待他域处理 | internal/modules/miscsystems/official.go:508-576 | shop_exchange_goods 回执幂等/限购/同事务发货属 miscsystems 模块，记录。 |
| G7-490 | 待他域处理 | internal/modules/shop/service.go:110-127, handlers_store.go | shop.purchase 无交易号随机 key/跨事务扣款属 shop 模块，记录。 |
| G7-492 | 待他域处理 | internal/modules/festival/handlers_events.go:287-313 | get_qixi_reward 幂等属 festival 模块，记录。 |
| G7-494 | 待他域处理 | internal/modules/meridian/insight.go:47-376; action.go:130-230 | StartInsight/CancelInsight 幂等回执属 meridian 模块，记录。 |
| G7-497 | 待他域处理 | internal/modules/economy/service.go:226-339,854-885 | 同 G4-74。 |
| G7-498 | 待他域处理 | internal/modules/shenbing/service.go:169-236 | IncrCuilian 纯失败批次幂等属 shenbing 模块，记录。 |
| G7-501 | 待他域处理 | internal/modules/homeland/furniture.go:65-165,246-330,1237-1290 | 家园写接口 ver/幂等属 homeland 模块，记录。 |
| G7-502 | 待他域处理 | internal/modules/dreamworld/service.go:389-436 | upload_event_record 去重属 dreamworld 模块，记录。 |
| G7-504 | 待他域处理 | internal/modules/contentfill/service_teacher.go:371-426; internal/modules/mapshop/handlers_activity.go:354-407 | fresh_task_by_yuanbao/speed_up_teacher_task/refresh_fuben_by_yuanbao 幂等属 contentfill/mapshop，记录。 |

## 无法确认项（非缺陷计数，记录供主线程）

| 编号 | 模块 | 说明 |
| --- | --- | --- |
| G0-24 | 协议/接口面 | 仍缺客户端 652 接口清单逐项字段/行为探针对账（现有测试只验证 769 官方路由 pattern 注册），无法确认。 |
| G4-39 | 协议/兜底 | 24 fallback + 51 boot-inline init 的客户端必读字段清单与探针未补，无法确认。 |
| G6-40 | 协议 | 官方现役 664 端点与 routes_gen 的逐条对账/死方法剔除缺机器证据，无法确认。 |
| G7-37 | 存档/迁移 | 无真实旧 state 从旧档→升级→业务操作→再导出往返验证（依赖 Python v1/v2 导入能力，见 G3-104）。 |
| G7-262 | 历史/通用 | 黑市/商人刷新与价格/币种逐项规则未在本次核对，无法确认。 |
| G7-270 | 历史/通用 | 多轮汇总中跨域子项（自创神功/排行榜/家园/地契/挂机对账等）未逐项复测，已确认项见对应模块条目。 |

