# Domain F 审查报告（GM / 构建 / 其他未归类，97 条）

审查对象：`docs/audit/go-audit/domain-F.json`（part-0～part-7，共 97 个 id，已按最新 JSON 编号核对）。
方法：只读 Go 代码与官方基线元数据，逐项对照 main-reverse 开发期 bug 的规则与 Go 实现；以问题簇并行核对，但表格逐条覆盖全部 id。

## 统计

| 结论 | 数量 |
|---|---:|
| 已对齐 | 42 |
| 存在缺陷 | 15 |
| 不适用 | 34 |
| 无法确认 | 6 |
| **合计** | **97** |

缺陷优先级：**P0 = 1**（G7-331）；**P1 = 8**（G2-69、G3-67、G3-85、G4-18、G7-332、G7-333、G7-334、G7-412）；**P2 = 6**（G0-12、G0-129、G0-143、G5-33、G5-46、G7-461）。

### 重点核对项结论（跨条目）

- **GM 权限守卫与生产门禁**：`internal/modules/gm/guard.go:17-33` 复刻官方 `!is_production() || uuid 含 fzjhtest`；`internal/app/app.go:215-219` 注入 `WithProduction/WithAllowAll/WithDisabled`；`config.go:218-223` 默认 `FF_GM_MODE=test`。非生产全放行、生产仅 `fzjhtest`、`all`/`off` 均受支持；拒绝时 404 不发明响应体。注意：Android 单机启动器设 `FF_ENV=prod` 且未设 `FF_GM_MODE`，单机 APK 默认 GM 面板需 `fzjhtest` uuid 或显式 `FF_GM_MODE=all`（`android/.../BootstrapApplication.java:239-248`，`config.go:218`）。
- **GM 加钱/改钱与钱包同步**：`test_currency`/`test_add_martial_currency`/`test_chongzhi` 走 `wallet.Ledger`（`gm/handlers_currency.go:18-59,73-95,127-179`），`test_add_zhao_currency`/`test_exchange_goods` 走角色物品账（`handlers_misc.go:14-107`）；但 `get_martial_upgrade_currency` 仍读角色档（见 G7-334），`test_sect_build_action type=17` 的养真丹走 `role.AddItem/SpendItem`，与 `meridian` 的 `economy.Item` 同源（`handlers_sect.go:116-136`、`meridian/service.go:98-127,200-210`），已对齐。
- **GM 存档/检测/影子键**：GM 大量端点写调试键（`tasks`/`teacherTask`/`_gmDaily`/`_gmAnniversary`/`_dreamWorld`/`_gmWish`/`_gmExam`/`_gmOfficial`）或与真实账本键/类型冲突（`_hangup`），见 G2-69、G7-331、G7-332、G7-333、G5-33；非影子实现（自创武学、师门建设、经脉天赋页、节日累充/龙舟、皮肤）与真实账本同键同形。
- **支付/渠道回调不伪造成功**：`channels` 渠道通知/登录一律回官方失败（`channels/module.go:66-107`）；`payments` 缺商户密钥/验单服务时拒绝，微信/支付宝通知回 FAIL/failure（`payments/android.go:34-71`）；苹果回执仅在显式 `FF_PAY_TEST_KEY` 下记录且不发钱（`payments/module.go:122-149`）；`check_pay_sign` 仅单机+local catalog 当场发货且订单幂等，生产禁用 short（`account/handler_extra.go:472-566`、`config.go:205-217`、`miscextra/local_recharge.go:69-150`）；渠道回调未发现任何伪造入账。
- **cron 定时任务**：`cron/module.go:50-95` 单机无全服榜/跨服地皮/活动缓存，可重复维护任务按无操作成功处理；`inherit_rollback` 有 userid 时回官方失败 3、缺参数回 1，不伪造回滚；设置 `FF_CRON_TOKEN` 后要求 `X-Cron-Token`。均不涉及经济/存档。
- **公告/更新/MD5**：`notice/module.go:62-77` 只回 `data.url`（单机指 `/local/info`）；更新闸门在 `gameapi/module.go:117-197` + `platform/release/manifest.go:1-70`，热更必须为 `tools/officialupdate` 验证过的 MZIP 且 MD5/大小/verified 匹配；`channels/module.go:88-92` MD5 清单无热更时回 errcode 1 不伪造。
- **测试路由门禁/诊断接口**：`diagnostics/module.go:80-126` 无数据的商品/订单/书集积分/代金券回官方失败，`init_production_festival_data` 直接禁用（errcode 1），仅纯形状测试返回 ok 且不改资产；生产测试后门（dailymisc/festival/dreamworld/payments）均按 `uuid 含 fzjhtest` 守卫。

## 逐条审查表

| 编号 | 模块 | 结论 | Go 证据 | 说明与建议 |
|---|---|---|---|---|
| G0-11 | 模拟器/依赖 | 不适用 | `cmd/ff-go-backend/main.go:22-28` | Go 为单二进制，不打包 Python 运行时/`.so` soname 依赖；Android 侧仅保留 Houdini GC 规避。 |
| G0-12 | 模拟器/ABI | 存在缺陷（P2） | `tools/build-singleplayer.ps1:195-199,214-220`；`mise.toml`（build:android 仅 arm64） | 单机 APK 只构建/打包 arm64-v8a，x86_64 模拟器/平板/ChromeOS 仍无可用后端；需补 `GOOS=android GOARCH=amd64` 构建与库保留或明确不支持。 |
| G0-42 | 权限/渠道 | 不适用 | `internal/platform/config/config.go:205-223`；`account/module.go:142`；`account/handler.go:231-238` | Go 无关键渠道 `isOpenShiMing/isOpenPay` 分支：实名默认关闭、由 `FF_ACCOUNT_REALNAME_REQUIRED` 开启；支付策略为 off/short 且 short 仅单机回环；单机 webconfig 显式关闭实名列表，无“测试渠道反向”问题。 |
| G0-53 | 特权/读取 | 已对齐 | `account/login_payload.go:45-62,170-220`；`shop/handlers_store.go:50-67`；`economy/useitems.go:199-220`；`hanguptask/state.go:244-252`；`miscextra/state.go:45-51` | 月卡/雅士/观影到期时间与雅士福利点统一读 `_shop.privilege.*` 与 `_miscextra.yashi.point`，登录与商城/挂机/特权模块同源，无复数读取点漂移。 |
| G0-98 | 隐居地/热更新 | 已对齐 | `internal/platform/contentmeta/manifest.json`（source.hotupdate_id=20591-64a20ff…）；`shop/assets/shop_item_aliases.json:252,1357-1358`；`shop/assets/merchant_config.json:2394-2467`；`worldmap/assets/fuben.json` | 内容快照已基于官方 20591 热更新基线，新物品/商品/fb205 均在快照中；启动时 `contentmeta.Verify` 校验（`app.go:87-103`）。 |
| G0-99 | 隐居地/语法 | 已对齐 | `internal/platform/luaparse/luaparse.go:1-30`；`tools/contentgen/loader.go:31`；`tools/contentpack/main.go:56-95`；`app.go:87-103` | 内容生成用 luaparse 解析 Lua 表，语法/结构错误会使生成失败；`contentpack -check` + 启动 manifest/schema/typed 校验构成构建门禁。 |
| G0-100 | 隐居地/师傅 | 不适用 | 无对应 Go 路由/模块（`internal/officialapi/routes_gen.go` 无请教端点） | 公共师傅技能等级为客户端 `Npc.lua`/`initHuashanPublicTeacher` 逻辑与内容数据，Go 无服务端实现；如后续服务端化需按 `teacherSkillLv` 缺省 1000 规约。 |
| G0-101 | 隐居地/请教 | 不适用 | 同上 | 请教 NPC 技能范围过滤在客户端侧；Go 无对应服务端路由。 |
| G0-102 | 隐居地/请教 | 不适用 | 同上 | `familyList`/`teacherSkillFamilies` 过滤属客户端请教逻辑，Go 未实现。 |
| G0-103 | 隐居地/请教 | 不适用 | 同上 | 公共/门派师傅软门槛与升级校验为客户端逻辑，Go 无请教升级路由。 |
| G0-104 | 隐居地/请教 | 不适用 | 同上 | 公共师傅标记多路径兜底为客户端 `isPublicTeacher` 逻辑，Go 无对应状态。 |
| G0-105 | 隐居地/请教 | 不适用 | 同上 | 请教面板原因提示为客户端 UX；Go 无服务端 `errmsg` 对接面。 |
| G0-107 | 隐居地/批量 | 不适用 | `mapshop/doc.go:51-52`；`shop/doc.go:84` | `buy_huashan_goods` 是 Python 独有扩展，官方 routes.php 无此路由；Go 明确未实现且不伪造。若后续移植，批次上限/货架字段需按本条规则补。 |
| G0-108 | 隐居地/批量 | 不适用 | 同上 | 潘素心单件收藏品排除属上述扩展的货架规则；Go 未实现该扩展。 |
| G0-109 | 隐居地/批量 | 不适用 | 同上 | 干将/莫邪纳管属上述扩展；Go 未实现该扩展。 |
| G0-114 | 皮肤 | 已对齐 | `account/handler.go:205-208`；`account/store.go:44-60`；`inheritskin/themes.go:122-142`；`inheritskin/store.go:288-307` | 使用中皮肤以账号级 `inheritskin_theme.is_used` 为唯一真源，登录 `usedUiId` 与 `use_ui_theme` 同源；GM 清皮肤会重置为默认主题 `default`。 |
| G0-129 | 榜单 | 存在缺陷（P2） | `miscextra/board.go:164-198`（195-196 写死 `"head": ""`、`"portrait": ""`） | 榜单行仍不透传角色头像 `portrait/head`，与 Python 修复后的 BRIEF_KEYS 语义不一致，客户端头像显示为空；建议从角色档读取并透传（缺失再回空）。 |
| G0-130 | 榜单 | 已对齐 | `miscextra/board.go:200-235`；`roledata/transaction.go:76-93`；`saves/transaction.go:71-90`；`account/migrations/0001_accounts.sql:11-18` | 榜单池按 `Identity{AccountID,UserID}` 去重；`account_roles.userid` 全局主键唯一，`role_saves` 主键 `(account_id,role_id)`，不会同一 userid 占多席。 |
| G0-135 | GM/假成功 | 已对齐 | `internal/officialapi/dispatcher.go:30-70`；`gm/handlers_currency.go:18-59`；`gm/doc.go:120-158` | 未实现的官方 `test_*` 落入 fallback 明确回 `errcode=1 "接口尚未实现"`；已实现的 51 条端点走真实钱包/物品/角色账，无宽容兜底成功。 |
| G0-136 | GM/隐脉 | 已对齐 | `gm/handlers_sect.go:116-136`；`meridian/service.go:98-127,200-210`；`economy/service.go:112-126` | `test_sect_build_action type=17` 直接 `role.AddItem/SpendItem("ygpill", delta)`，负数不足返回 `ErrInsufficientItem`→errcode 1；隐脉读取同一物品账，无影子计数。 |
| G0-139 | 任务 | 无法确认 | `tasksystem/doc.go:21-26`；`tasksystem/state.go:14` | Go 只承接 task22 周记录、历练、同门/指派切片，未覆盖 56 处官方任务开启/前置条件差异；缺逐条官方任务表对照与版本决策记录。 |
| G0-143 | 榜单 | 存在缺陷（P2） | `miscextra/doc.go:14`（明确“没有邮箱绑定拦截”）；`miscextra/board.go:330-355,359-400` | 榜单由本地角色档实时聚合、无样例种子（这点已对齐），但 `get_board`/`get_rank_list_4` 缺官方“先绑邮箱否则 errcode 2”门槛；单机离线可接受但属协议偏差，需决策是否补 `misc_bindings.is_bind` 校验。 |
| G1-18 | 构建链路 | 已对齐 | `internal/app/app.go:87-103`；`internal/platform/contentmeta/manifest.go`；`tools/contentpack/main.go:56-95`；`contentmeta/contentmeta_test.go:30-60` | 内容快照随二进制嵌入并在启动时校验清单 digest/schema/typed；`contentpack -check` 拒绝漂移，不存在“服务端读旧 stage”路径。 |
| G1-19 | 构建链路 | 已对齐 | `tools/build-singleplayer.ps1:214-220`；`tools/verify-singleplayer-apk.ps1:22-36,72-86`；`cmd/ffrelease`；`platform/release/manifest.go` | 每次发布从当前源码 `go build` 直接产出 `libffserver.so` 并打包，无拷贝旧服务端步骤；验收脚本校验必需条目、禁止 Python 残留、启动后检查 `/healthz`。 |
| G1-52 | 构建/校验 | 不适用 | `tools/contentgen`、`tools/contentpack`（无 Python `fz_huashan_overview.py` 的扁平 id 计数逻辑） | 该条是 Python 校验脚本口径缺陷；Go 侧内容由 contentgen/contentpack 以 JSON/schema 校验，无同名脚本。若需同口径 NPC 分组检查，应另加生成器断言。 |
| G1-107 | 锻造/功能 | 不适用 | 无锻造知识服务端模块（仅 `economy`/`roledata` 识别 `duanzaocailiao*` 容器） | 锻造知识/书匣研读等级计算在客户端 `literaryBox` 逻辑；Go 未实现书匣/图谱服务端接口，无对应缺陷面。 |
| G1-114 | 隐脉/客户端 | 不适用 | `meridian/state.go:219-295`（保留 Buffs/Attached/buffId 镜像） | 删除条件清理在客户端 `deleteHMBuffByNodal`；Go 隐脉状态只读写保存 `buffId`/`buffMap`，不执行官方删除清理，不会在登录/传承时清空全开状态。 |
| G1-116 | 书箱/数值 | 不适用 | 无书匣服务端模块 | 书匣等级上限/评分由客户端计算；Go 无 `BookLiterary` 相关接口。 |
| G2-29 | 重置 | 不适用 | `inheritskin/inherit.go:208-260,344-369`；`inheritskin/store.go:13-16,122-170`；`account/store.go:236-260`；`saves/migrations/0001_saves.sql:2-13` | Go 无 Python 式 `pendingUserid` 重置复用：传承用独立 pending 链（`inheritskin` 表）且新 userid 由 `randomPublicID` + `INSERT OR IGNORE` 唯一分配，角色档按 `(account_id,role_id)` 存，无继承旧档路径。 |
| G2-69 | GM | 存在缺陷（P1） | 影子键：`gm/handlers_task.go:38-49`（`teacherTask`）、`:75-91`（`tasks`）、`:171-186`（`_hangup` map）；`gm/handlers_misc.go:124-136`（`_dreamWorld`）、`:155-175`（`_gmAnniversary`）、`:334-353`（`_gmWish`）、`:413-426`（`_flags/_dayFlags`）、`:470-480`（`_dreamWorld`）、`:503-511`（`_gmDaily`）、`:526-528`（`_gmOfficial`）、`:552-565`（`_gmExam`）。真实键：`tasksystem/state.go:14`（`_tasksystem`）、`dailymisc/state.go:149`（`_dailyMiscState.respect`）、`anniversary/data.go:27`（`_anniversaryLogin`）、`dreamworld/state.go:18`（`_dreamworld`）、`hanguptask/state.go:17,91-98`（`_hangup` JSON 字符串）。已真改的：zhaoNum/书匣（`_selfskill`）、师门建设（`_teacherBuild`）、经脉指点/天赋页（`_meridian`/`m_meridianImprintings`）、节日累充/龙舟（`_festivalState`）、月卡（`_shop`）。 | 多个 GM 端点仍写调试键/错误形状：`test_update_task` 写 `tasks`（tasksystem 读 `_tasksystem`）、`test_reset_task` 写 `teacherTask`（social 真实为 `_teacherBuild.task/count...`）、`resetDailyRecord` 写 `_gmDaily.respect`（dailymisc 读 `_dailyMiscState.respect`）、`test_receive_anniversary_reward` 写 `_gmAnniversary`、`test_other_skill`/`delete_fond_dream_role` 写 `_dreamWorld` 而 dreamworld 读 `_dreamworld`（大小写不一致）、`delete_all_data/delete_user_point/delete_ciguan_redis` 除真实 `officialType/officialAchievement` 外写 `_gmExam/_gmOfficial`、`crontab_count_zhengji` 读 `_gmOfficial`（真实政绩为 `officialAchievement`）。GM 面板显示成功但游戏系统无变化（G0-135 同类问题残留）。修复：逐项改写真键/真形状或明确回 errcode≠0 并记录文档。 |
| G2-116 | 书匣 | 不适用 | 无书匣服务端模块 | 从背包打开书匣的场所拦截是客户端 `ReadBook:setPlace` 逻辑；Go 未实现读书接口。 |
| G2-117 | 书匣 | 不适用 | 无书匣服务端模块 | 旧坏档 `literaryId`/`literary.name` 空指针为客户端面板逻辑；Go 无典籍下发行。 |
| G2-118 | 书匣 | 不适用 | 无书匣服务端模块 | 研读等级 `skill_lv < 书等级` 校验在客户端 `ReadBook:duShuShiZiLv`；Go 无读书等级校验。 |
| G2-121 | 书匣 | 不适用 | 无书匣服务端模块 | 书籍由客户端存档维护，Go 无历史书籍修复/补偿接口；旧 Python 档书籍丢失不在 Go 服务端可恢复范围。 |
| G2-122 | 道具/内容 | 不适用 | `economy/useitems.go:136`（仅限时特权按到期判断） | Go 服务端不对道具/礼包做 `Items.lua timeend` 过期判断；该内容补丁属客户端构建覆盖层，Go 无对应逻辑。 |
| G2-184 | 书匣 | 不适用 | 无书匣服务端模块 | 典籍删除白名单/回收站属客户端书匣操作；Go 无典籍删除接口。 |
| G3-53 | 任务/账本 | 已对齐 | `roledata/roledata.go:1-35`；`saves/document.go:126-180`；`roledata/roledata.go:76-130` | 单机口径下角色档（客户端上传）为主，服务端仅保护 serverOwnedFields；文档未宣称主线任务奖励服务端独立核算，与规则“单机可依赖角色档”一致。 |
| G3-54 | 任务/账本 | 已对齐 | `tasksystem/training.go:81-230`；`tasksystem/zhipai.go:16-80`（记录/领奖与钱包入账） | 每日历练/指派奖励在 Go 落真实物品/货币/邮件账（economy.AddItem、GrantCurrencies、mailbox.Deliver），并做领取标记与失败回滚；不再是仅客户端角色档。 |
| G3-66 | 雅士/账本 | 已对齐 | `miscextra/state.go:45-51,102`；`account/login_payload.go:211-219`；`miscextra/service` 按角色 `roles.Load/Update` 读写 `_miscextra` | 雅士福利点存于角色档 `_miscextra.yashi.point`（随 `(account,userid)` 存档隔离），且 `_miscextra` 在 `serverOwnedFields` 受上传保护，不再全局串号。 |
| G3-67 | 雅士/特权 | 存在缺陷（P1） | `activity/cuilian.go:270`、`activity/danqing.go:488` 硬编码 `s.now().Unix()+365*86400`；对照 `account/login_payload.go:49-55`、`shop/handlers_store.go:50-67` 读 `_shop.privilege.yashi_expired_time` | 部分活动回包仍返回近似永久雅士到期时间，而特权账本 `yashi_expired_time` 未变，客户端显示已拥有但真实特权过期；应统一读 `_shop.privilege`（无则回 0）。 |
| G3-84 | GM/检索 | 不适用 | `gm/handlers_misc.go:14-107`（只接受 itemId/num） | 物品中文检索在客户端 GM 面板完成；Go GM 服务端不维护物品检索库，只接 itemId/商品键，不存在旧 9353 条库漂移。 |
| G3-85 | GM/检索 | 存在缺陷（P1） | `gm/handlers_misc.go:14-33`（`if num < 1 { num = 1 }`） | GM 物品发放把 0/负数强改为 +1，既不支持负数扣减，也未限制上限；输入 `-5` 反成 +1 发放。修复：`num<0` 走 `role.SpendItem(itemId,-num)` 并对不足报错，`num==0` 拒绝，增加合理上限。 |
| G3-117 | 服务端/并发 | 已对齐 | `roledata/roledata.go:76-130`；`roledata/transaction.go:23-55`；`saves/handler.go:170-190`；`officialapi/respond.go:129-157` | 账号/角色由请求上下文与请求头解析，写入经 `keyedLocks` 按 `(account,userid)` 串行；存档上传与业务写共用同一角色锁；无请求级全局可变路径。 |
| G4-18 | 系统/内嵌服务 | 存在缺陷（P1） | `android/bootstrap/src/io/aliveranme/ff/BootstrapApplication.java:42-48,91-96,117-155,237-260` | Java 启动器只启动一次 Go 进程（250-260），进程退出仅记录退出码，无存活检查/自愈重启；门 7901 线程常驻，连接会等待 7902 超时 90 秒后失败，复现“闸门在、服务端没人接”。建议保存 Process 句柄，按 3 秒健康检查/退出回调重启（限次）或及时关闭闸门并提示。 |
| G4-147 | 道具/任务 | 已对齐 | `activity/lottery.go:451-497`；`activity/rewards.go:201-212` | `detection_goods` 按 `itemId` 区分货币/物品查询；`employ_materials` 按 itemId 扣角色币种（`spendCurrency`，元宝走钱包）或背包物品，不再恒查/恒扣 `mingren.exchange`，不足回错误。 |
| G4-148 | 道具/任务 | 已对齐 | `roledata/items.go:97-156`（`total < count` 才不足）；`activity/lottery.go:475-478`（缺省/≤0 归 1） | 物品消耗按 `>=` 语义放行“正好持有”，缺省数量归 1，无 `0>=0` 或 `>` 误判。 |
| G4-149 | 道具/客户端 | 不适用 | `activity/lottery.go:469-497`（回剩余 `numbers`） | 客户端本地同步属客户端修复；Go 消耗都真实扣服务端账并回剩余量，重复触发会继续扣账而非重复发奖。 |
| G4-153 | 图鉴/成就 | 不适用 | 无图鉴/成就服务端路由（`routes_gen.go` 无对应端点） | 头像/信物图鉴成就状态为客户端逻辑；Go 未以持有物品作为服务端激活门槛。 |
| G5-05 | 藏衣阁 | 已对齐 | `economy/handlers_extra.go:409-422`；`economy/errors.go:39-50`；`economy/warehouse.go:161-185` | `warehouseConflictError`：藏衣阁回 HTTP 200 + `errcode=-1` + `data.ver/ckname`，其它仓库回 errcode 1，符合官方/客户端契约差异。 |
| G5-06 | 藏衣阁 | 已对齐 | `economy/warehouse.go:55-156,274-290`；`economy/handlers_extra.go:259-300` | 入库解析 `onlyid/nonce` 并在 `box.Acks` 按 `ckname\|onlyid\|itemId\|nonce` 绑定 ver 回放，响应丢失重发返回 `duplicate=true` 不重复扣背包；回包 itemId 为真 itemId；出库清除同件 ack。Go 无旧档 `id=0` 行模型。 |
| G5-07 | 藏衣阁 | 已对齐 | `saves/handler.go:75-190`；`saves/document.go:126-180`；`saves/store.go:114-150` | Go saves 无 `saveStored/staleUpload` 契约：上传要么落盘（并合并 serverOwnedFields，含 `_shop`/`_dreamworld`/`_fist` 等）要么回 errcode=1；解不开/4/5/异常档只隔离不覆盖活档；仓库入库按 ver 校验，不存在“未落盘却报成功”的 stale 分支。 |
| G5-08 | 藏衣阁 | 已对齐 | `economy/warehouse.go:160-215`；`roledata/roledata.go:76-130` | 出库在角色锁内校验 `ver == box.Ver` 并递增，旧 ver 重放被冲突拒绝，同 ver 并发双击不会双出库；回包带新 ver。 |
| G5-09 | 藏衣阁 | 已对齐 | `economy/warehouse.go:102-105`；`economy/errors.go:31-32` | `ckname=="cangyige"` 且同 itemId 已存时返回 `ErrWarehouseDuplicate`，堵住同种衣服重复收藏。 |
| G5-27 | 梦境 | 已对齐 | `dreamworld/service.go:330-366`；`dreamworld/overdue.go:22-40`；`dreamworld/state.go:18` | `upload_fond_dream_role` 已实现并持久化 `_dreamworld.fond`（含 floor/attr/status），`get_fond_dream_role` 有进行中记录回整表、无记录回官方 errcode 2 由客户端新开，不再固定回 2/每次重开。 |
| G5-33 | GM | 存在缺陷（P2） | `gm/handlers_misc.go:111-142`（`_dreamWorld`）、`:146-181`（`_gmAnniversary`）、`:324-360`（1..5 写 `_gmWish`）；对照 `dreamworld/state.go:18`、`anniversary/data.go:27`、`social/state.go:13` | 7 条端点虽都已注册，但 `test_other_skill`/`test_receive_anniversary_reward`/`test_wish(1..5)` 写调试键不被真实系统消费，返回成功但无真实副作用；`test_set_meridian_talent_page`/`test_spend_plan`/`test_reset_my_reward`/`test_yueka` 已落真实账。建议改为真实键（`_dreamworld`/`_anniversaryLogin`/`_social` 或对应账）或明确返回未支持。 |
| G5-36 | 反作弊 | 已对齐 | `account/handler.go:338-340`；`account/doc.go:38` | `report_cheat` 与官方空实现一致仅回 errcode 0，不做黑名单/封禁；单机无公榜可接受。若开联机榜单需补检测/封禁。 |
| G5-46 | 梦境 | 存在缺陷（P2） | `dreamworld/service.go:330-366`；`dreamworld/overdue.go:22-40` | `get_fond_dream_role` 已区分 errcode 3（本周期已领）与 errcode 2（无局），但 `upload_fond_dream_role` 只校验 roleAttr 为对象并回 errcode 0 空 data，未按官方回 `errcode=2 + 校验后 data.roleAttr`（`checkRoleAttr` 官方为死代码，无属性清洗问题）。建议按官方 PHP 回包形状补齐，避免客户端状态校正丢失。 |
| G5-48 | 门客 | 已对齐 | `homeland/person.go:1546-1561`；`homeland/doc.go:375-376` | `get_guaike_reward` 在活动配置缺失时 `activityItems` 固定空数组，不伪造限时珍宝/活动道具掉落。 |
| G5-50 | 门客 | 已对齐 | `homeland/person.go:1565-1570`；`homeland/state.go:566-582` | 门客奖励要求 `menkeID`+`mid` 齐全，`findEmployeeIn(mid, rw)` 同时校验归属 `mid` 与 `rwId/objId` 双键；无“仅按 menKeId”越权/匹配错位。 |
| G6-41 | 内容 | 已对齐 | `internal/platform/contentmeta/manifest.json`（`hotupdate_id: 20591-64a20ff36b861824eaa5ab986435203d`、md5/size 307192155）；`shop/assets/shop_item_aliases.json:252,1357-1358`；`shop/assets/merchant_config.json:2394-2467`；`worldmap/assets/fuben.json` | Go 内容基线标签即 hu20591：20591 的 3 件新商品（100253/301348/301349）、fb205、商店/商品表均已入快照，来源哈希与官方清单一致；`contentmeta.Verify` 启动强校验。 |
| G7-09 | 客户端/补丁 | 不适用 | — | 客户端补丁入库/APK 发布链路，Go 服务端不涉及。 |
| G7-56 | 构建/发布 | 不适用 | `tools/verify-singleplayer-apk.ps1:28-36`；`internal/modules/*/assets`（无 `*MaskWords*`） | Go 运行包不再内嵌 Python backend zip；验收脚本禁止 `jhserver.zip`/`*libpybin.so` 等 Python 负载，Go 内容快照不含 MaskWords 禁用文件。 |
| G7-75 | 流程/交付 | 不适用 | — | 发布节奏决策，非代码缺陷。 |
| G7-77 | 流程/验收 | 无法确认 | `internal/integration/*_test.go`；`docs/compat/` | Go 集成测试使用真实组合根+加密协议+临时 SQLite，但未发现逐条官方 PHP/Lua 对照验收记录；需补官方对照清单。 |
| G7-120 | 测试 | 已对齐 | `integration/takeover_test.go`；`gm/gm_test.go:9-78`；`economy/handler_test.go` | Go 回归断言以真实协议/真账本核对官方错误码与状态（如 GM 404 门禁、错误码 1/3、并发上传等），未见把错误行为固化为期望的用例。 |
| G7-121 | 测试 | 已对齐 | `saves/archive_test.go:50-115`；`saves/document_test.go:56-110` | 迁移测试覆盖旧 v1 归档、无版本包、旧 Homeland/inherit 字段等真实旧形状，未用合成假默认值替代。 |
| G7-122 | 测试 | 已对齐 | `integration/harness_test.go:1-120`；`gm/testutil_test.go:1-80`；`mise.toml`（test:takeover） | 测试用真实临时 SQLite、全模块迁移、真实钱包账本与协议密钥，不使用 mock 钱包/物品账；`go test ./...` 共 727 个测试/142 个测试文件。 |
| G7-123 | 测试 | 已对齐 | `activity/activity_test.go:9,50,96`；`festival/testutil_test.go`；`lucky/testutil_test.go`；`anniversary/handler_test.go`；`miscextra/testutil_test.go` | 活动/节日/抽奖/周年等主要活动均有 httptest 真实路由探针（含加密协议调用），覆盖面板/领奖/重复请求路径；未发现仅数据导出式验收。 |
| G7-124 | 流程/闸门 | 已对齐 | `mise.toml`（tasks.check）；`saves/*_test.go`；`savetransfer/service_test.go`；`account/*_test.go` | Go 等价闸门为 `go test ./...`（含 saves/savetransfer/account 迁移与旧档合并测试）+ `mise run check`；建议在文档中明确改动后运行命令。 |
| G7-125 | 流程/闸门 | 已对齐 | `mise.toml`（content:check → `go run ./tools/contentpack -check`；content:regen → `contentgen -check`）；`app.go:87-103`；`contentmeta/contentmeta_test.go` | 内容清单/ schema / typed 与生成配方均有严格校验，运行时启动再验一次。 |
| G7-126 | 流程/闸门 | 已对齐 | `mise.toml`（test:takeover → `go test -race ./internal/integration`）；`integration/takeover_test.go:20-200` | 等价接口自检窄集为集成接管测试（真实加密协议、全路由覆盖、并发、生产关键路径）。 |
| G7-127 | 流程/闸门 | 已对齐 | `mise.toml`（tasks.test → `go test ./... -count=1`）；`saves/handler_test.go`；`saves/archive_test.go` | 存档导入导出改动由 saves 全量单测与集成往返测试覆盖。 |
| G7-128 | 流程/闸门 | 不适用 | — | 客户端补丁/APK 构建流程，Go 服务端不涉及。 |
| G7-129 | 流程/交付 | 不适用 | — | 仓库提交流程，非代码缺陷。 |
| G7-130 | 真机/验证 | 无法确认 | `tools/verify-singleplayer-apk.ps1:72-86`（仅 /healthz） | 未见真实 APK 解包/真机逐面板验证记录；脚本只做静态结构与启动健康检查。 |
| G7-132 | 真机/验证 | 无法确认 | 同上 | 未见真机完成购买/抽奖/领奖/跨日刷新一轮验收的记录；现有为单元/集成 httptest 验证。 |
| G7-159 | 验收/模块 | 无法确认 | `miscextra`/`activity`/`festival`/`gm` 等测试；`mise.toml` | 测试量充足（727 用例），但未按“官方对照、真实扣款/发奖、重复请求、跨日刷新、旧档迁移”逐模块出具矩阵统计，无法逐项确认全模块齐备。 |
| G7-160 | 流程/闸门 | 已对齐 | `mise.toml`（tasks.check = content:check + vet + test + test:takeover）；`.github/workflows/ci.yml` | 功能/内容/接口改动后的固定检查命令均已固化为 mise/CI。 |
| G7-161 | 流程/闸门 | 不适用 | — | 客户端补丁/构建检查，非 Go 服务端。 |
| G7-162 | 流程/交付 | 已对齐 | `tools/build-singleplayer.ps1:214-220`；`tools/verify-singleplayer-apk.ps1:22-36,72-86`；`platform/release/apk.go` | 构建每次从当前源码编译 `libffserver.so` 并直接打包，无旧服务端拷贝环节；验收脚本校验产物必需条目、无 Python 负载并启动查 `/healthz`。可再补写入/校验二进制 SHA-256 记录。 |
| G7-163 | 流程/交付 | 不适用 | — | 提交流程要求，非代码缺陷。 |
| G7-190 | GM/调试 | 已对齐 | `gm/handlers_misc.go:397-405`；`gm/handlers_currency.go:183-204`；`gm/module.go:225`；`gm/doc.go:104`；`gm/handlers_misc.go:14-52` | `test_yueka` 为显式标注 extension，真实续期 `_shop.privilege.yueka_expired_time`（非假成功）；其余 7 条调试端点均已注册并有实现，未知商品/未支持类型回 errcode 1。 |
| G7-194 | 内容/同门 | 已对齐 | `social/service.go:295-333`；`social/social.go:331-355`；`social/content.go:367-380`；`social/assets/sect_disciples.json` | 默认同门从官方 NPC 快照取真实 `looks/age`（资产含 13–23 等官方值），无写死 `looks=20`，也不伪造 portrait。 |
| G7-223 | 客户端/GM | 不适用 | — | 客户端 UI 分帧性能问题，Go 服务端不涉及。 |
| G7-263 | 历史/内容 | 已对齐 | `contentmeta/manifest.json`（20591）；`worldmap/assets/fuben.json`（含 fb05）；`shop/assets/shop_item_aliases.json` | 内容基线已合并 20591 官方热更新层，fb05/新增物品均在快照，华山村所需资源具备。 |
| G7-264 | 历史/隐居地 | 无法确认 | 对应模块：`shop`/`mapshop`/`homeland`/`social`/`worldmap`/`wallet` 等均有实现 | 历史十一连修涉及多模块且部分属客户端；Go 对应模块已存在并修复搬家登记等，但缺逐项真机验收记录，无法逐条确认。 |
| G7-265 | 历史/隐居地 | 不适用 | `mapshop/doc.go:51-52`；`worldmap/service.go:634-666` | 批量购买为 Python 扩展，Go 未实现不伪造；搬家宅院登记已按真实房契+on_land 重建 `_map.map_list`，对齐修复思路。 |
| G7-269 | 历史/作用域 | 已对齐 | `roledata/roledata.go:1-35`；`wallet/ledger.go:228-242`；`saves/migrations/0001_saves.sql:2-13`；`savetransfer/snapshot.go:40-150` | 角色档按 `(account,userid)` 隔离；钱包元宝账号级、其余币种角色级；saves 主键账号+角色；转移导出按账号含多角色快照，无跨角色共享。 |
| G7-271 | 历史/权威 | 已对齐 | `wallet/ledger.go:35-40`；`shop/service.go:180,203`；`shenbing/service.go:494`；`mapshop/service.go:141,172` | 所有元宝/钱包扣款统一经 Ledger 写流水（含 `Reference` 与幂等键），各模块（shop/shenbing/activity/homeland/fight 等）均有出处 ref，无静默无流水扣款。 |
| G7-331 | GM/调试 | 存在缺陷（P0） | `gm/handlers_task.go:102-109,152-193`；`hanguptask/state.go:17,51-62,91-124` | **真账形状冲突/丢档**：`hanguptask` 把 `_hangup` 存为 JSON 字符串 `{version,next_version,tasks,last,click,abnormal}`，GM 却把 `role.Doc["_hangup"]` 当 map 扁平读写。`test_update_hang_task` 保存 map 后覆盖原字符串，`hanguptask.loadState` 因 `role.String("_hangup")==""` 视为空账，活动挂机任务/历史结算/点击记录全部丢失；同时 GM 无 72h 起点钳制与生效 `start_time` 回传。修复：复用 hanguptask 的 state 结构/方法写入并与 `tasks` 对齐，或 GM 返回明确错误；不得再写不兼容 map。 |
| G7-332 | GM/调试 | 存在缺陷（P1） | `gm/handlers_task.go:38-49`；`gm/handlers_misc.go:413-426,503-511,538-565`；`saves/document.go:129-160`（serverOwnedFields 不含 `officialType/officialAchievement/_flags/_dayFlags/_timeLimitFlags/teacherTask`） | GM 清理/重置只改服务端角色档，下一次客户端存档上传会用本地旧值覆盖（`officialType/officialAchievement`、`_flags` 美容丸、`_timeLimitFlags` 乡省试、`teacherTask` 都不在 serverOwnedFields，且 `teacherTask`/`_gmDaily` 本身也非真实键）；清理不持久。修复：把上述权威字段加入 serverOwnedFields 合并保护，或同时要求客户端回调清本地并 save，且 resetDailyRecord 改清 `_dailyMiscState.respect`。 |
| G7-333 | GM/调试 | 存在缺陷（P1） | `gm/handlers_task.go:173-178`；`hanguptask/state.go:17,91-98,116-125` | 重置挂机分支清空 map 并写 `version`，把真实 `_hangup` JSON 字符串覆盖为 map，`hanguptask` 侧状态归空；Go 无全局 `hangupVersion`，版本在 `state.NextVersion`/各 task 版本中，GM 重置后客户端清 0、服务端 `NextVersion` 可能残留或状态丢失，下次 start 仍可能版本不一致。修复：在 hanguptask 状态上执行 reset（清 tasks/click/last 并按需将 next_version 归零或回传保留版本），不得写 map。 |
| G7-334 | GM/调试 | 存在缺陷（P1） | `dailymisc/handlers_misc.go:360-377`（`get_martial_upgrade_currency` 读 `role.Int`）；`gm/handlers_currency.go:73-95`（`test_add_martial_currency` 加 `wallet.Ledger`）；对照 `shenbing/service.go:39,464-500`（扣款走钱包/货币账） | GM 加四币进钱包，面板余额接口仍读角色档 `role.Int(name)`，按钮后显示旧值并可重复叠加；面板读数与真实扣费账不同源。修复：`get_martial_upgrade_currency` 像 `shenbing` 货币列表一样读 `wallet.Ledger.Balance`（或应答回写四币余额）。 |
| G7-412 | 未实现接口 | 存在缺陷（P1） | `contentfill/service_teacher.go:328-365`（`is_get: nil`、`reward: []any{}`、`reward_id=row.RecordID`，写 `_contentfill`）；`contentfill/state.go:11,24-42`；`tasksystem/zhipai.go:16-80`（读 `_tasksystem.zhipai.records` map，要求 `Reward` 非空、`IsGet=false`，仅发 `money/yuanbao`） | 指派记录与奖励领取割裂：记录写到 `_contentfill.zhipai.records`（无 `is_get`/`reward` 真实值），`get_zhipai_task_reward` 却读 `_tasksystem.zhipai.records`，导致奖励按钮不出现、奖励接口永远找不到记录；且 `is_get` 应回 `"N"/"Y"`。修复：统一记录账本（tasksystem 或 contentfill 一方读取另一方），补 `reward_id/reward/is_get` 并以 `reward_id` 真正发奖、幂等置 `Y`。 |
| G7-461 | GM/调试 | 存在缺陷（P2） | `gm/handlers_sect.go:184-202`（`case 3, 6`：仅 `if buildType == 3` 清任务，两种都只设 `day`，随后 `m.ok(w,r,nil)`） | `test_sect_build_action type=6`（刷新门派昌盛度）被实现为空操作成功：不清任务但也完全不重算/回传 `gbpoint`，GM 面板显示成功而昌盛度无变化（假成功）。修复：实现真实昌盛度重算/回传，或明确回 errcode≠0 并记日志，不要静默成功。 |
| G7-462 | 未实现接口 | 已对齐 | `worldmap/service.go:604-639`；`worldmap/doc.go:24` | `get_all_rooms` 按 `mid + room_type` 从真实房屋布局筛选，缺失/类型不符回空数组，不再恒返回非空对象，读书“书房”判定以真实房间为准。 |
| G7-463 | 未实现接口 | 已对齐 | `internal/app/app.go:410-418`；`officialapi/dispatcher.go:12-27,30-70`；`fight/module.go:23-24`；`worldmap/module.go:21`；`gm/module.go:49` | Go 无 Python 式 inventory/permissive_gap 漂移名单：官方 769 条路由由 `OfficialPatterns` 跳过已实现者，其余统一 fallback 明确回 errcode 1；`get_fight_times/join_fight`（fight）、`get_all_rooms`（worldmap）、`test_set_meridian_talent_page`（gm）均已实现，`remove_room/get_dream_world` 非官方路由无占位兜底。 |

## 缺陷修复建议清单（按优先级）

### P0
1. **G7-331 `_hangup` 形状冲突导致挂机账丢失**
   - 证据：`gm/handlers_task.go:102-109,152-193` vs `hanguptask/state.go:17,51-62,91-124`。
   - 修复：GM 的 `test_get_hang_task`/`test_update_hang_task` 改为调用 `hanguptask` 状态模型（JSON 字符串 `state{version,next_version,tasks,last,click,abnormal}`）或复用其 Service；禁止把 `role.Doc["_hangup"]` 覆盖为 map。更新时同步 `start_time` 钳制（72h）并在应答返回实际生效 `start_time`；reset 在真实 state 上清 `tasks/click/last` 并按约定处理 `next_version`。
   - 回归：补 GM 写入后 `start/stop_hang_up_task` 可读、任务不丢、版本一致的测试。

### P1
2. **G2-69 GM 影子键/错误形状批量修正**
   - `test_update_task` → `_tasksystem` 结构或明确不支持；`test_reset_task` → 真实 `_teacherBuild` 字段或 client 约定；`resetDailyRecord` → `_dailyMiscState.respect`；`test_receive_anniversary_reward` → `_anniversaryLogin`；`test_other_skill`/`delete_fond_dream_role` → `_dreamworld`（修正大小写）；`delete_all_data/delete_user_point/delete_ciguan_redis`、`crontab_count_zhengji` 以 `officialType/officialAchievement`（及 miscextra/miscsystems 科举/官职账）为准，不依赖 `_gmExam/_gmOfficial`；`test_wish(1..5)` 对接 `_social`/愿望账或回错误。所有未接真实账的端点不得回成功。
3. **G3-67 活动雅士到期时间硬编码**
   - `activity/cuilian.go:270`、`activity/danqing.go:488` 改为读取 `_shop.privilege.yashi_expired_time`（过期/无则 0），与 `account/login_payload.go:49`、`shop`、`hanguptask`、`miscsystems` 同源。
4. **G3-85 GM 物品增减负数/校验**
   - `gm/handlers_misc.go:30-32` 支持负数扣减（不足报错）、拒绝 0、设置合理上限；`forge_all/refine_all` 等扩展同样校验。
5. **G4-18 Android 启动器服务端自愈**
   - `BootstrapApplication.java` 保存 Go 进程句柄并轮询存活/监听 7902（3s/次，限次重启）；服务端永久退出时关闭 gate 或返回明确错误，避免 7901 存活但 7902 无服务的死锁。
6. **G7-332 GM 清理持久化**
   - 将 `officialType/officialAchievement/_flags/_dayFlags/_timeLimitFlags/teacherTask` 等纳入 `saves/document.go` 的 serverOwnedFields（或客户端同步清理并立即上传）；同时修正 `teacherTask`/`_gmDaily` 键。
7. **G7-333 挂机重置版本与状态**
   - 与 G7-331 同批修复：reset 必须作用在真实 `_hangup` state；如保留版本则应答带 `version` 并让客户端写回，或服务端接受 reset 后首次 `version=0` 的 start 并对齐。
8. **G7-334 武学突破货币面板读数**
   - `dailymisc/handlers_misc.go:360-377` 改读 `wallet.Ledger`（或兼容钱包优先/角色档回退），与 `shenbing` 扣费同源；`test_add_martial_currency` 回包已带四币余额。
9. **G7-412 指派记录与奖励打通**
   - 统一 `add_zhipai_task_record` 与 `get_zhipai_task_reward` 的账本（建议复用 `tasksystem` 的 `_tasksystem.zhipai`）；记录包含 `reward_id`、`reward`、`is_get("N"/"Y")`；发奖走真实钱包/物品账并幂等置 `Y`，重复请求回放不重发。

### P2
10. **G0-12 x86_64 构建支持**：补充 android/amd64（或 documented 不支持），否则 x86_64 模拟器/ChromeOS 无法运行。
11. **G0-129 榜单头像**：`miscextra/board.go:195-196` 改为读取角色档 `portrait/head` 并透传。
12. **G0-143 榜单邮箱门槛**：评估单机是否需要复刻官方“未绑邮箱 errcode 2”；若保留离线榜单，在文档/测试中明确差异，否则加 `misc_bindings.is_bind` 校验。
13. **G5-33 GM 调试端点真实副作用**：与 G2-69 合并修复 `test_other_skill/test_receive_anniversary_reward/test_wish`，或返回明确未支持。
14. **G5-46 南柯上传回包**：按官方 `upload_fond_dream_role` 补齐 `errcode=2 + data.roleAttr` 契约（先对照官方 PHP 确认误触发条件，避免影响 `get_fond_dream_role` errcode 3 流程）。
15. **G7-461 昌盛度刷新**：为 `test_sect_build_action type=6` 实现重算/回传 `gbpoint`，或回 errcode≠0 并记日志，不复用空操作成功。
