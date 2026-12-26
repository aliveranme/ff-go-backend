# 跨域遗留条目 R1 修复记录

- 输入：`docs/audit/go-audit/fix-records/residual-R1.json`（共 93 条）。
- 工作树含其他并行工作流未提交改动；本次只改所有权内模块与必要的共享/组合根文件（`roledata/currency.go`、`app/app.go`），未回退他人改动，未 commit。
- 官方 PHP 参考：`template/src/game-server-109/...`；Python 参考：`../main-reverse/analysis/m1/jhserver/fz_api`（仅作行为参考）。

## 统计

| 处理 | 数量 |
| --- | ---: |
| 已修复 | 60 |
| 记录-不确定 | 4 |
| 记录-待决策 | 25 |
| 仍待他域 | 4 |
| 暂缓 | 0 |
| **合计** | **93** |

仍待他域明细：仍待他域（shenbing）=1；仍待他域（meridian）=1；仍待他域（android/构建）=1；仍待他域（android）=1

## 测试与构建

- `go build ./...`：通过。
- 任务指定的 22 个模块测试包：`go test ... -count=1` → **493 passed**。
- 补充 `go test ./internal/app ./internal/integration -count=1`：37 passed，2 failed，均为工作树既有失败（见 `domain-E.md`）：`TestSinglePlayerIdentityRechargeCatalogAndViewingPrivilege`（identity_recharge_test.go:71，工作树既有 miscextra 本地商品键映射问题）、`TestProtocolHandshakeAndRoleBootstrap`（takeover_test.go:78，仍断言旧 `challengeMapCompleted` 数组契约），未改测试期望掩盖。
- `go run ./tools/contentpack -check`：OK（102 files，digest=d1db403f1314e893241dd2aca4f113c3fb084dc21e91c6db564231183a78aa27，version=client-2.1.02）。
- `go run ./tools/contentgen -check`：退出码 1，既有失败（104/112，8 个快照缺 recipe/source gap，首个 `shop/assets/devote_items.json`），本次未改内容快照。
- 新增/更新回归测试：miscextra（yashi 闸门、商店兑换幂等/限购/回滚、本地充值 product109/日账/订单号）、miscsystems（面具成本钳制、config_times 同账、绑定验证码、官职俸禄）、mapshop（科举只升不降/cheat/殿试）、notice、account（生产门禁）、dailymisc（日积分合并/挂机 add_prop）、saves（serverOwned 货币字段/负值归零/离线 PVP）、mailbox（容量淘汰/赠礼 jingMax）、shop（名士掘金铲/补领拒假成功）、economy（guaji record_id 幂等）、festival（付费页解锁/叠金日账/七夕判重）、common（天缘货架同步/累充面板）、dreamworld（事件去重）。

## 改动文件

- `internal/modules/miscextra/shop.go`
- `internal/modules/miscextra/service.go`
- `internal/modules/miscextra/state.go`
- `internal/modules/miscextra/local_recharge.go`
- `internal/modules/miscextra/board.go`
- `internal/modules/miscextra/miscextra_test.go`
- `internal/modules/miscsystems/mask.go`
- `internal/modules/miscsystems/mask_test.go`
- `internal/modules/miscsystems/official.go`
- `internal/modules/miscsystems/state.go`
- `internal/modules/miscsystems/service.go`
- `internal/modules/miscsystems/account.go`
- `internal/modules/miscsystems/account_test.go`
- `internal/modules/miscsystems/extras_test.go`
- `internal/modules/mapshop/handlers_exam.go`
- `internal/modules/mapshop/state.go`
- `internal/modules/mapshop/service.go`
- `internal/modules/mapshop/handler_test.go`
- `internal/modules/notice/module.go`
- `internal/modules/notice/module_test.go`
- `internal/modules/account/module.go`
- `internal/modules/account/handler_extra.go`
- `internal/modules/account/login_payload.go`
- `internal/modules/account/handler_extra_test.go`
- `internal/modules/dailymisc/service.go`
- `internal/modules/dailymisc/handlers_daily.go`
- `internal/modules/dailymisc/handlers_debug.go`
- `internal/modules/dailymisc/dailymisc_test.go`
- `internal/modules/saves/document.go`
- `internal/modules/saves/document_test.go`
- `internal/modules/saves/regression_test.go`
- `internal/modules/mailbox/store.go`
- `internal/modules/mailbox/service.go`
- `internal/modules/mailbox/store_test.go`
- `internal/modules/mailbox/service_test.go`
- `internal/modules/shop/service.go`
- `internal/modules/shop/handlers_store.go`
- `internal/modules/shop/handler_test.go`
- `internal/modules/economy/state.go`
- `internal/modules/economy/service.go`
- `internal/modules/economy/handler.go`
- `internal/modules/economy/extra_test.go`
- `internal/modules/festival/service.go`
- `internal/modules/festival/handlers_spend.go`
- `internal/modules/festival/handlers_login.go`
- `internal/modules/festival/handlers_events.go`
- `internal/modules/festival/endpoints_test.go`
- `internal/modules/festival/handlers_test.go`
- `internal/modules/common/service.go`
- `internal/modules/common/spend.go`
- `internal/modules/common/luckbox.go`
- `internal/modules/common/common_test.go`
- `internal/modules/recycle/module.go`
- `internal/modules/dreamworld/service.go`
- `internal/modules/dreamworld/dreamworld_test.go`
- `internal/modules/activity/cuilian.go`
- `internal/modules/activity/danqing.go`
- `internal/modules/contentfill/service_sect.go`
- `internal/modules/contentfill/handlers_test.go`
- `internal/modules/roledata/currency.go`
- `internal/app/app.go`

## 逐项处理

| 编号 | 处理 | 改动文件 | 说明 |
| --- | --- | --- | --- |
| G2-43 | 已修复 | internal/modules/miscextra/shop.go; internal/modules/miscextra/miscextra_test.go | ExchangeYashi 增加 yashi_expired_time 特权闸门，未拥有雅士拒绝，回执/应答读真实到期时间。 |
| G2-44 | 已修复 | internal/modules/miscextra/state.go; internal/modules/miscextra/local_recharge.go; internal/modules/festival/service.go; internal/modules/festival/handlers_spend.go; internal/modules/common/service.go; internal/modules/common/spend.go; internal/app/app.go; 对应测试 | 累充账本新增按自然日 daily；叠金 get_total_spend_detail 用真实日账算达标天数/当日充值；common get_spend_info(totalPay1) 读真实累计充值并现算档位；app 组合根向 contentfill/common 注入 RechargeTotal。 |
| G2-48 | 已修复 | internal/modules/miscsystems/mask.go; internal/modules/miscsystems/mask_test.go | mask_upgrade 已校验并扣 spcl/银票/雪矾(声望只校验)；make_payMask 的 spCost/材料/鹿胶不足拒绝且不落盘；补充成本钳制测试。 |
| G2-51 | 已修复 | internal/modules/shop/handlers_store.go; internal/modules/shop/handler_test.go | 名士面板读真实 _shop.privilege.yueka_expired_time；无逐日领奖行时 get_jhms_reward 明确失败而非假成功，补领入口保持隐藏。 |
| G2-63 | 已修复 | internal/modules/miscsystems/mask.go; internal/modules/miscsystems/mask_test.go | 随机制作 cost 钳制到 [1,100]（非法值按 100 收费）；特殊制作 spCost 按配置 type7 基价钳制，0/超基价回落基价，消除 0 材料产出。 |
| G2-100 | 已修复 | internal/modules/dailymisc/handlers_debug.go; internal/modules/dailymisc/dailymisc_test.go | add_prop 写入 inheritskin 共用的 _misc.prop 账本并同步旧镜像，负值钳 0；回归测试覆盖。 |
| G2-175 | 已修复 | internal/modules/mapshop/handlers_exam.go; internal/modules/mapshop/state.go; internal/modules/mapshop/handler_test.go; internal/modules/miscextra/board.go | upload_exam_point 实现只升不降、cheat 粘住、省试 rightCount*5>=60、殿试分数 1..5 档并写 guanzhi/officialType/examFlag/examPoint；记录 flag/rank；get_user_designation 回退读 _mapshop.exam 官职。 |
| G3-57 | 已修复 | internal/modules/shop/handlers_store.go; internal/modules/shop/handler_test.go | 名士每日福利按 privilege.json 真实入账 yuanbao/money/meiyu/yinpiao 并同游戏日一次；复核测试通过。 |
| G3-61 | 已修复 | internal/modules/shop/handlers_store.go; internal/modules/shop/handler_test.go | 每日名士福利服务端额外发放掘金铲 ×1（官方 title_extra_rights/itemId）。 |
| G3-64 | 已修复 | internal/modules/mailbox/service.go; internal/modules/mailbox/service_test.go | 开通赠礼邮件补 LocAttrs jingMax=100，领取时写角色档最大精力 +100。 |
| G4-79 | 已修复 | internal/modules/miscsystems/official.go; internal/modules/festival/handlers_user.go; 既有工作树改动 | 礼券/活动积分统一读钱包/角色档 zhounianqin_jf、zhounianqin_cz；add_zhounian_jifen 与 get_shop_info/兑换读写同账；已有测试覆盖。 |
| G4-81 | 已修复 | internal/modules/miscsystems/official.go; internal/modules/miscsystems/state.go; internal/modules/miscsystems/extras_test.go | shop_exchange_goods 改为单次 roledata.Update 内扣券/发货/记回执/限购，client_trans_id 幂等回放，失败整体回滚；支持 itemId/商品键查询。 |
| G4-90 | 已修复 | internal/modules/miscsystems/mask.go; internal/modules/miscsystems/extras_test.go | 墨千秋赠礼已按 shoplist key 解析真实 itemId 并在领取同一 Update 内服务端发放（货币写角色档、物品进包），客户端 itype 6/10 no-op 不再丢奖励；既有测试覆盖。 |
| G5-43 | 已修复 | internal/modules/recycle/module.go | recycle 日切改 05:00 游戏日+东八区默认时钟；anniversary 已为 05:00；homeland 的 _today 属非所有权模块，记录待他域（internal/modules/homeland）。 |
| G6-01 | 已修复 | internal/modules/activity/toast.go; internal/modules/festival/handlers_events.go; internal/modules/festival/handlers_progress.go; 既有资产 | 醉仙楼/年兽/铁匠铺档位、礼包、奖池已读官方 toast/Nien/smithy 表并现算 state；铁匠铺 quench_count 写入方在非所有权 shenbing，记录待他域（internal/modules/shenbing）。 |
| G7-14 | 已修复 | internal/modules/common/luckbox.go; internal/modules/common/common_test.go | ensureShelf 每次优先同步 activity 模块刷新后的货架（不再被本地旧 Rows 短路）；醒梦 pay_state 现为 1/0，历史最高层持久化在角色 wakingPoint/maxFloor。 |
| G7-52 | 已修复 | internal/modules/miscextra/local_recharge.go; internal/modules/miscextra/service.go; internal/modules/festival/handlers_login.go; internal/app/app.go; 测试 | 本地充值目录加入 product109/123（18 元宝物页，记累充/日账）；miscextra 回调 festival.UnlockPaidProduct 写 PaidPages/PaidProducts 并解锁醒梦付费池，check_pay_sign 返回 mock_unlock。 |
| G7-64 | 记录-待决策 | 无（仅复核） | 活动页购买是否计入累充、历史越界/旧 zhaocai 已领记录是否补偿、旧 A1/A2 活动是否统一服务端记账均需产品口径，未猜。 |
| G7-76 | 记录-待决策 | 无 | 统一功能开关/暂停名单需要组合根/路由层能力与产品暂停清单，属跨域设计决策。 |
| G7-83 | 已修复 | internal/modules/miscsystems/official.go; internal/modules/miscsystems/extras_test.go | 商店兑换发货失败不再 log.Warn 后返回成功，改为同事务校验失败回滚并返回错误；其余领奖入口复核均检查 grant 错误并回滚/报错。 |
| G7-151 | 记录-待决策 | 无 | 官方 MaskRandomGoods/Group/Probability 表未进入 Go 内容快照，补齐需改 tools/contentgen 内容管线（非所有权），按规则不猜概率。 |
| G7-172 | 已修复 | internal/modules/miscextra/local_recharge.go; internal/modules/festival/handlers_login.go; internal/app/app.go; 测试 | 同 G7-52：宝物页 product109/123 记账并解锁，活动人工充值页不再等待 IAP。 |
| G7-201 | 已修复 | internal/modules/activity/toast.go; internal/modules/festival/handlers_events.go; internal/modules/festival/handlers_progress.go | get_toast_reward 等按官方表 award_limit/count 现算 state 并真发礼包；年兽按 prob 权重抽；铁匠铺 state 按 quench_count>=condition（Count 写入待 shenbing 接线）。 |
| G7-291 | 已修复 | internal/modules/miscsystems/official.go; internal/modules/miscsystems/state.go; internal/modules/miscsystems/extras_test.go | 同 G4-81：按服务端货架单价校验并扣唯一积分账、限购 99、先扣后发失败回滚、服务端真实发货；应答补 total_points。 |
| G7-292 | 已修复 | internal/modules/miscsystems/official.go; internal/modules/miscsystems/module.go(测试); internal/modules/miscsystems/extras_test.go | get_config_times 改为读 mapshop _mapshop.config.counts（与 remove_config_point 扣款同账，含日切白名单），旧 _misc.configTimes 仅兜底。 |
| G7-307 | 记录-待决策 | 无 | 限时礼包/活动日历的 calendar.point 累计规则（次数/金额/限时礼包档位）缺官方配置，需产品口径决定是否按档位累加及消耗接口。 |
| G7-362 | 已修复 | internal/modules/miscsystems/mask.go; internal/modules/miscsystems/service.go | 材料统一读 economy/角色档 spcl/paymaskmake，不再维护 _misc 私有镜像/回灌逻辑；测试验证扣减与余额。 |
| G7-365 | 已修复 | internal/modules/miscsystems/official.go; internal/modules/miscsystems/extras_test.go | get_guanzhi_fenlu 美誉按官方 exam_conf.guanzhi.guanzhi_reward 默认档位（1→5、2→4、3→3，未知回 0）入账，不再用称号 number(1..4)；测试更新。 |
| G7-366 | 已修复 | internal/modules/miscsystems/mask.go; internal/modules/miscsystems/mask_test.go | mask_upgrade 已全量校验 spcl/银票/雪矾/声望，不足返回 errcode!=0 且不落盘；补 make_payMask/mask_upgrade 钳制与不足回归测试。 |
| G7-367 | 已修复 | internal/modules/miscsystems/mask.go; internal/modules/miscsystems/viewing.go（既有） | 领奖/扣材料均在 roledata.Update 单角色串行锁内完成校验+变更+落盘；复核无 check-then-act 窗口，既有测试覆盖。 |
| G7-401 | 已修复 | internal/modules/shop/service.go | 商店发货把商品键 400017/yxjianghuling1 映射到唯一货币账 jianghuling（与名武录抽奖扣钱包同账）；购买入口缺官方 Proll 售价的部分记录见 G0-152/相关扩展条目。 |
| G7-410 | 已修复 | internal/modules/miscsystems/account.go; internal/modules/miscsystems/account_test.go | send_email/send_verify_code 在 data.code 回显 6 位验证码；bind_device 比较兼容数值相等（去前导零），补齐测试。 |
| G7-510 | 已修复 | internal/modules/account/module.go; internal/modules/account/handler_extra.go; internal/modules/account/handler_extra_test.go; internal/app/app.go | account 增加 production 门禁：生产环境 delete_login_yuanbao_cache 非 fzjhtest 回 404；app 接线 cfg.IsProduction；签到日期/补签扣 20 元宝/未来拒绝已由 dailymisc 服务端校验。 |
| G7-512 | 已修复 | internal/modules/miscsystems/service.go; internal/modules/mapshop/service.go; internal/modules/common/service.go; internal/modules/miscextra/service.go; internal/modules/dreamworld/service.go; internal/modules/mailbox/service.go; internal/modules/recycle/module.go | 相关域默认时钟统一 time.Now().In(UTC+8 固定时区)，活动日按 05:00 切日；仍有少量旧测试用注入本地钟属正常。 |
| G0-40 | 仍待他域（shenbing） | 无 | remove_yuanbao/test_wish 金额取 URL 路径的根因在 internal/modules/shenbing/service.go/module.go（非所有权模块），未改。 |
| G0-113 | 已修复 | internal/modules/account/login_payload.go（既有工作树） | 复核 get_game_user_info_2 已从 _economy 状态与官方扩容表反查下发 bag_level/warehouse_level/arsenal_level/weaponhold_level。 |
| G0-152 | 记录-待决策 | internal/modules/roledata/currency.go（仅补上限） | 元宝已唯一走 wallet.Ledger，但非元宝货币仍存在钱包与角色档顶层两套读写路径（shop/contentfill/social/economy 混用），需架构级收敛决策，不能在本波安全双写。 |
| G1-88 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/document_test.go | 上传合并新增 serverOwnedPreserveFields（money/yinpiao/meiyu/zongheng/spcl/zhounianqin_jf/cz/官职/科举字段）：旧档存在时以服务端值为准，旧档缺失时保留上传值，防止旧客户端冲回扣款。 |
| G2-35 | 记录-待决策 | 无（saves 保留小数精度测试） | 挂机收益小数根因在 hanguptask（非所有权）且现有存档测试要求保留客户端小数精度；需在收益/对账边界统一定整数口径。 |
| G2-36 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/regression_test.go; internal/modules/roledata/currency.go | 上传顶层货币负值归零；服务端 SpendCurrency/AddCurrency 均拒绝负余额并限制上限，回归测试覆盖。 |
| G2-40 | 已修复 | internal/modules/saves/document.go; internal/modules/shop/service.go（既有） | serverOwnedPreserveFields 阻止旧客户端上传冲回商店扣款；商店购买走 wallet+角色档单事务权威余额。客户端重复结算回加角色档的残留属客户端行为，Go 侧以服务端值为准。 |
| G3-06 | 记录-待决策 | 无 | 元宝走 wallet.Ledger 流水（shop/economy 带 reference），非元宝仍写角色档无独立流水；跨模块同函数/同账收敛依赖 G0-152 架构决策。 |
| G3-112 | 记录-待决策 | 无 | 官方 cundangwei 商品在官方兑换表中不存在，archive 模块负责 PurchaseSlot，需 archive 接入 shop 的同事务开位/退款回调（archive 非所有权）。 |
| G4-92 | 已修复 | internal/modules/roledata/currency.go | AddCurrency 正数入账统一夹到 wallet.MaxValue(1e12)，wallet.applyDelta 已有同上限，响应/落盘/钱包不再分叉。 |
| G5-30 | 记录-待决策 | 无 | get_game_product_info 需按官方 recharge.json 回 goods/yuanbao/pay 并走 enc_session FZJH03；Go 尚无 recharge 商品内容快照与 diagnostics 协议依赖，补快照需改 tools 内容管线，未猜。 |
| G7-259 | 已修复 | internal/modules/shop/handlers_store.go; internal/modules/shop/service.go（既有） | shop.purchase 以 client_trans_id 幂等回执、单事务扣款发货；名士每日福利服务端日切入账；雅士藏经阁 9 折按 sutra.go 实现；复核相关测试通过。 |
| G7-469 | 已修复 | internal/modules/contentfill/service_sect.go; internal/modules/contentfill/handlers_test.go | 师门名绩门槛 featJudgeValue 对 sgbpoint/reputation/renown/donate 同时读钱包账本与角色档并取较大值，shop 写角色档、contentfill/social 写钱包都能达标。 |
| G7-471 | 已修复 | internal/modules/roledata/currency.go; internal/modules/wallet/ledger.go（既有 clamp） | 同 G4-92：钱包与角色档货币写入统一夹取 [0,1e12]。 |
| G3-49 | 已修复 | internal/modules/economy/state.go; internal/modules/economy/service.go; internal/modules/economy/handler.go; internal/modules/economy/extra_test.go | add_currency_number(guajiTask) 解析 params.record_id 落入 _economy.guajiAwards 回执，重复请求回放不重复入账；测试覆盖。 |
| G3-52 | 已修复 | internal/modules/economy/state.go; internal/modules/economy/service.go | 挂机奖励幂等回执与货币角色档写入同一次 roledata.Update 落盘，避免钱包入账后重复发放；测试覆盖。 |
| G7-31 | 记录-待决策 | 无 | contentfill 门派振兴次数已落世界级 SQLite 表（跨角色共享），但 savetransfer v3 备份包尚未纳入该表；是否纳入世界级导出需产品/跨安装口径。 |
| G7-200 | 已修复 | internal/modules/miscextra/shop.go（既有工作树） | 复核 BuySectSupportGoods：解锁/日限预检、全部材料预检、roledata.InTransaction+wallet.*InTx 一次性扣款并发 renown/donate，失败整单回滚。 |
| G7-257 | 记录-待决策 | internal/modules/economy/service.go（仅补幂等） | 挂机奖励写入角色档 prestige 而 social get_user_prestige 读钱包；统一需跨域账本决策（不可双写）；record_id 幂等/日上限/掌门令已修。 |
| G7-459 | 已修复 | internal/modules/notice/module.go; internal/modules/notice/module_test.go | get_help_document 无配置时不再返回 url:""/url 键，改为空对象让客户端走 url==nil 正常提示分支；测试更新。 |
| G7-460 | 已修复 | internal/modules/mailbox/store.go; internal/modules/mailbox/store_test.go | 投递前按客户端优先级（已处理→已读→未读，同组最旧优先）淘汰到 49 封再插入，并记录告警日志；回归测试覆盖。 |
| G0-17 | 已修复 | internal/modules/saves/document.go; internal/modules/saves/regression_test.go | normalizeRoleDocument 统一下发前写入 _flags.PVP战斗状态=离线模式（主/继承档/回退下载都经过），测试覆盖。 |
| G2-19 | 已修复 | internal/modules/account/login_payload.go | 登录下发 inheritCount 读取角色档继承次数（inheritskin 写入的权威值），不再恒 0。 |
| G3-55 | 记录-待决策 | 无 | 挑战地图任务奖励服务端 grantItem 与应答 reward 数组同时存在；客户端 fromNetworkGrantGoods 是否本地入包需实测，避免双计需统一单一发奖方口径。 |
| G3-109 | 记录-待决策 | 无 | Go savetransfer v3 以 account_slots/role_saves 为准，未纳入 inheritskin pending/heir 链与未下载继承人档；需扩展 v3 迁移模型（跨域）。 |
| G3-110 | 记录-待决策 | 无 | inherit_skin 历史/皮肤/任务/道具与前世快照存于 inheritskin 表/角色档，未随 v3 备份迁移；需产品定义账号级/角色级迁移边界。 |
| G4-82 | 已修复 | internal/modules/miscsystems/official.go; internal/modules/miscsystems/extras_test.go | 同 G7-292：get_config_times 读 mapshop 同账次数+日切，界面次数与 remove_config_point 扣款一致。 |
| G7-188 | 记录-待决策 | 无 | 同 G3-109/G3-110：v3 备份不含 pending 继承人 roleData/roleSecond 与 heirName；需扩展 savetransfer 模型。 |
| G7-288 | 已修复 | internal/modules/miscsystems/official.go; internal/modules/festival/handlers_user.go; internal/modules/shop/handlers_vault.go（既有） | 礼券/活动积分已统一 zhounianqin_jf/zhounianqin_cz 账本；get_shop_info 与 add_currency/兑换读写同源，兑换按价扣减并回真实余额；已有回归测试。 |
| G7-355 | 已修复 | internal/modules/shop/service.go（既有工作树） | 复核 shop 买/卖/赎回经 roledata.InTransaction+wallet.*InTx 原子批次，失败整单回滚，sold/次数与成功同提交。 |
| G7-417 | 记录-待决策 | 无 | 补位行会改变榜行数与既有测试/数据；main-reverse _board_pad 已由产品决定“不补位、只放真实用户”，Go 保持同口径，需客户端补丁让 mine 不依赖 #list>=10。 |
| G7-418 | 已修复 | internal/modules/miscextra/board.go; internal/modules/miscextra/miscextra_test.go | 榜行新增 guanzhi（officialType/mapshop 兜底）与 zhengji（officialAchievement）数值字段；测试覆盖。 |
| G7-419 | 已修复 | internal/modules/dailymisc/service.go; internal/modules/dailymisc/dailymisc_test.go | get_daily_point/board 合并读 _mapshop.daily（fz_max+question_point）与 _activity.daily.point（跨日忽略），update_daily_point 加分进入榜单/每日奖励；测试覆盖。 |
| G4-39 | 记录-不确定 | 无 | 24 fallback + 51 boot-inline 的客户端必读字段清单与探针未补，缺可验证清单；按原文记录。 |
| G4-73 | 已修复 | internal/modules/festival/handlers_events.go; internal/modules/festival/handlers_test.go; 既有 treasury 校验 | 七夕 get_qixi_reward 增加已领 got 校验并在领取前判重；treasury/每日等领奖入口已具备已领/状态校验；其余跨活动泛化幂等见 G7-492 备注。 |
| G4-74 | 记录-待决策 | internal/modules/economy/service.go（guaji 部分已修） | 通用货币 add_currency_number 非 guaji addType 仍缺官方 addType 白名单/请求指纹幂等，需官方口径与客户端流水字段。 |
| G4-75 | 记录-待决策 | 无 | 与 G7-502/G7-504 同批；dream 事件去重已修，其余刷新/加速类需客户端请求键。 |
| G6-40 | 记录-不确定 | 无 | 官方现役 664 端点与 routes_gen 逐条对账/死方法剔除缺机器证据；按原文记录。 |
| G7-37 | 记录-不确定 | 无 | 缺少真实旧 state 旧档→导入→业务→再导出往返验证（依赖旧 Python/legacy 导入能力），按原文记录。 |
| G7-71 | 记录-待决策 | internal/modules/roledata/currency.go（上限） | wallet 已提供 CreditInTx/DebitInTx，shop/economy 购买路径已用；跨多 JSON/多表工作单元与可恢复事务属架构演进，未全面改造。 |
| G7-103 | 记录-待决策 | 无 | 旧 Python state（integral=120/bought/stock 旧键）与 Go 角色档 _activity 字段结构不同，缺少旧档映射规范，未猜迁移值。 |
| G7-104 | 记录-待决策 | 无 | 旧 keys/state 与已购待领行在 Go 天缘奇盒状态中无对应结构，迁移规则需产品确认。 |
| G7-249 | 记录-待决策 | 无 | 同 G3-112：cundangwei 商品缺官方数据且需 archive.PurchaseSlot 与 shop 同事务开位/退款集成（archive 非所有权）。 |
| G7-262 | 记录-不确定 | 无 | KNOWN 刷新/黑市价格与币种/PVP 离线钉死逐项规则未核对（部分 PVP 已由 G0-17 处理），按原文记录。 |
| G7-488 | 已修复 | internal/modules/miscextra/local_recharge.go; internal/modules/miscextra/miscextra_test.go | 元宝包必须携带唯一 order_id，缺失直接拒绝；同单重放按角色 LocalOrders 幂等不重复发货/计累充；测试覆盖。 |
| G7-489 | 已修复 | internal/modules/miscsystems/official.go; internal/modules/miscsystems/state.go; internal/modules/miscsystems/extras_test.go | 同 G4-81/G7-291：shop_exchange_goods 按服务端货架价扣唯一积分账、限购 99、client_trans_id 幂等回放、同事务发货/回滚。 |
| G7-490 | 已修复 | internal/modules/shop/service.go; internal/modules/shop/handlers_store.go（既有工作树） | 复核 shop.purchase 以 client_trans_id 回执（仅整单成功后落盘）、失败回滚、发货失败同事务退款；黑市/功绩/门派购买均走该引擎。 |
| G7-492 | 已修复 | internal/modules/festival/handlers_events.go; internal/modules/festival/handlers_test.go; internal/modules/activity/treasury.go（既有） | 七夕补 got 判重；treasury 领奖已按 progress/drawn 集合校验并拒发默认件；每日/活动领奖已有已领状态与 trans_id 校验。 |
| G7-494 | 仍待他域（meridian） | 无 | 领悟写接口幂等/advance 多币种回滚根因在 internal/modules/meridian（非所有权模块），未改。 |
| G7-497 | 记录-待决策 | internal/modules/economy/service.go（guaji 部分已修） | 同 G4-74：除 guajiTask 外的 add_currency_number 通用回执需客户端请求键与官方 addType 币种/上限表。 |
| G7-502 | 已修复 | internal/modules/dreamworld/service.go; internal/modules/dreamworld/dreamworld_test.go | upload_event_record 按 (type,id,count) 对待结算事件去重防重复占币/解锁天赋；结算扣 dreamCoins 校验 SpendCurrency 结果失败即拒；测试覆盖重复上传。 |
| G7-504 | 记录-待决策 | 无 | contentfill speed_up 已支持客户端 request_id/秒桶幂等、fresh_task 秒桶幂等、mapshop refresh_fuben 以当日次数水位做键；缺稳定请求级幂等键的其余刷新/捐献入口需客户端补流水或产品定义水位。 |
| G0-12 | 仍待他域（android/构建） | 无 | x86_64 运行时打包属 android/构建脚本（tools、android，非所有权），未改。 |
| G0-129 | 已修复 | internal/modules/miscextra/board.go; internal/modules/miscextra/miscextra_test.go | 榜行透传角色档 head/portrait 数值字段（不再写死空串）；测试覆盖。 |
| G0-143 | 记录-待决策 | 无 | 榜单已按本地真实角色档实时聚合、无样例种子；是否对 get_rank_list_4/get_board 复刻官方“先绑邮箱否则 errcode 2”属产品门槛决策。 |
| G3-67 | 已修复 | internal/modules/activity/cuilian.go; internal/modules/activity/danqing.go | 活动领取应答 yashi_expired_time 改为读 _shop.privilege.yashi_expired_time（过期/未开通回 0），不再硬编码 now+365d。 |
| G4-18 | 仍待他域（android） | 无 | 内嵌 Python/Go 进程存活检查与重启根因在 android 启动层（非所有权），未改。 |
| G5-46 | 已修复 | internal/modules/dreamworld/overdue.go; internal/modules/dreamworld/service.go（既有工作树） | get_fond_dream_role 已区分 errcode 3（本周期刚观摩）与 errcode 2；upload_fond_dream_role 已校验参数并按官方 checkRoleAttr 死代码语义处理（源码复核恒 false），既有测试覆盖。 |
| G7-412 | 已修复 | internal/modules/tasksystem/zhipai.go; internal/modules/tasksystem/zhipai_record.go; 既有测试 | 指派记录含 reward_id/is_get/奖励映射，get_zhipai_task_reward 按 reward_id 真实入账并置 is_get，与 add/get 共用 _tasksystem.zhipai 单一账本；回归测试通过。 |
