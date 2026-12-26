# 域 A（活动/节日/任务/每日/日切）修复记录

## 统计

- 评估缺陷条目：**105**（`domain-A.md` 中 102 条「存在缺陷」+ 3 条「无法确认」；其余 151 条已对齐、17 条不适用未逐条展开）
- 已修复：**28**
- 记录-待决策：**31**
- 记录-不确定：**7**
- 待他域处理：**39**
- 暂缓：**0**
- 测试结果：`go test ./internal/modules/activity ./internal/modules/festival ./internal/modules/anniversary ./internal/modules/lucky ./internal/modules/zhenpinge ./internal/modules/dreamworld ./internal/modules/tasksystem ./internal/modules/dailymisc ./internal/modules/contentfill -count=1` → **195 passed, 0 failed**；`go build ./...` 通过。
- 内容快照：本次未改 `assets/*.json` 与 `manifest.json`；`contentpack -check` 通过（102 files）。`contentgen -check` 报 8 个快照缺 recipe/gap（例如 `shop/assets/devote_items.json`），为其他工作流新增/遗留问题，与本次改动无关。
- 备注：工作树中其他域的并行改动（如 `officialapi/respond.go` 明文回退改 dev 开关）影响了本域既有探针测试，已在 `festival/handlers_test.go` 显式 `t.Setenv("FF_DEV_PLAINTEXT_BODY","1")` 适配新开关，未改业务期望。

## 变动文件（仅本域）

- `internal/modules/dreamworld/{service.go,state.go,dreamworld_test.go,overdue_test.go}`
- `internal/modules/festival/{service.go,state.go,handlers_events.go,handlers_login.go,handlers_progress.go,handlers_user.go,voucher_test.go,endpoints_test.go,handlers_test.go,fix_regression_test.go}`
- `internal/modules/activity/{content.go,typed_load.go,service.go,state.go,sutra.go,fistshop.go,spendplan.go,sachet_exchange.go,module.go,training.go(删除),endpoints_test.go}`
- `internal/modules/tasksystem/{content.go,module.go,training.go,tasksystem_test.go}`
- `internal/modules/anniversary/{data.go,handler.go,module.go,handler_test.go}`
- `internal/modules/dailymisc/{handlers_sign.go,handlers_misc.go,handlers_debug.go,module.go,handlers_sign_test.go}`
- `internal/modules/contentfill/{service.go,service_festival.go,handlers_test.go}`

## 逐项处理表

| 编号 | 处理 | 改动文件 | 说明 |
|:--|:--|:--|:--|
| G0-142 | 已修复 | internal/modules/contentfill/service_festival.go; handlers_test.go | isSign 改读 dailymisc 签到账 _dailyMiscState.sign.signed 今日记录, 不再依赖从未写入的 _contentFill.activity.signed; 补回归测试。 |
| G0-145 | 已修复 | internal/modules/contentfill/service_festival.go | 签到红点 isSign 与签到账打通 (同 G0-142); 今日已签时不再额外追加签到红点。 |
| G0-146 | 记录-待决策 | — | contentfill 仍读 extensions/activities.json 20 条私服清单; 官方 19 条 activities.json 窗口链路口径不同, 统一上架源与到期过滤需产品确认。 |
| G2-43 | 待他域处理 | — | 根因在非本域模块: miscextra/shop.go:13-88; miscextra/state.go:21-27,174-183 |
| G2-44 | 待他域处理 | — | contentfill 已有 SetRechargeTotal 并在本域内使用; 组合根 app.go:262-266 只给 festival/activity 注入, 未给 contentfill 接线, 需 app.go 补充。 |
| G2-48 | 待他域处理 | — | 根因在非本域模块: miscsystems/mask.go:383-443; miscsystems/service.go:177-182 |
| G2-51 | 待他域处理 | — | 根因在非本域模块: shop/handlers_store.go:299-322; shop/assets/privilege.json |
| G2-63 | 待他域处理 | — | 根因在非本域模块: miscsystems/mask.go:112-218 |
| G2-100 | 待他域处理 | — | add_prop 应写 inheritskin/miscsystems 的创作道具账 (_misc.prop); 属非本域状态, 未越域直写; 需 owning 域 (inheritskin/miscsystems) 提供发放接口, 当前仍落本模块 _dailyMiscState.prop。 |
| G2-175 | 待他域处理 | — | 根因在非本域模块: mapshop/handlers_exam.go:128-175,191-219; cron/module.go:63-68; miscextra/board.go:432-446 |
| G3-03 | 记录-不确定 | — | 需冷启动真机复现与客户端首包时序, 无法静态判定。 |
| G3-57 | 待他域处理 | — | 根因在非本域模块: shop/handlers_store.go:849-869 |
| G3-61 | 待他域处理 | — | 根因在非本域模块: shop/handlers_store.go:824-869; mailbox/service.go:164-201 |
| G3-62 | 记录-不确定 | — | 官方 PublishTask::subYuanbao 与 Python 参考均只按客户端 yuanbao 真扣, 无“有效名士每日免费一次”分支; 需产品口径与官方配置。 |
| G3-63 | 记录-不确定 | — | 名士特权分散在 fist/mailbox 等非本域模块; 本域仅能确认 fresh_task 无官方特权校验, 需对应域与产品统一口径。 |
| G3-64 | 待他域处理 | — | 根因在非本域模块: fist/service.go:1095-1100; mailbox/service.go:164-201 |
| G3-65 | 已修复 | internal/modules/activity/sutra.go; content.go; typed_load.go; endpoints_test.go | 藏经阁读取 _shop.privilege.yashi_expired_time; 雅士且 (level,number) 折扣次数未用完时按 discountPrice 结算并累加 YashiUsed, 刷新按 refreshDiscount; 面板回真实 yashiExpiredTime/discountInfo; 补折扣价回归测试。 |
| G4-79 | 待他域处理 | — | festival 商店已只读 zhounianqin_jf; 积分写入/增发仍在 miscsystems/official.go:168-171,524-552 与 shop/handlers_vault.go:665-700, 需 miscextra/miscsystems/shop 统一账本并收紧 add_currency。 |
| G4-81 | 待他域处理 | — | 根因在非本域模块: miscsystems/official.go:513-566 |
| G4-90 | 待他域处理 | — | 根因在非本域模块: miscsystems/mask.go:270-340 |
| G4-114 | 已修复 | internal/modules/dailymisc/handlers_sign.go; handlers_sign_test.go | 签到银票改为官方 25+rand(10,30)=35..55; 服务端校验角色确存家园 (_homeland) 及签到日不早于创建日, 不再只信客户端 is_homeland。 |
| G4-115 | 记录-待决策 | — | dailymisc 已统一 UTC+8; 官方 PHP 对科举/部分每日按自然日、其他模块按 05:00, 全服统一口径需产品决定; miscsystems/shop 待对应域。 |
| G4-116 | 待他域处理 | — | 根因在非本域模块: biwu/state.go:245-250 |
| G4-117 | 已修复 | internal/modules/festival/handlers_events.go; handlers_login.go; state.go; fix_regression_test.go | 七夕 Day 增加 05:00 游戏日键按日重置; 腊八元宝抽奖 YBLottery 增加 Day 键, 列表/抽奖按 05:00 日重置 daily; 补测试。 |
| G4-118 | 待他域处理 | — | 根因在非本域模块: biwu/doc.go:62; biwu/service.go:574-605 |
| G4-119 | 已修复 | internal/modules/activity/service.go; state.go; festival/service.go; handlers_login.go | activity/festival 默认时钟切到 UTC+8 (CST); festival stamp/format 使用当前服务时区。 |
| G5-31 | 记录-待决策 | internal/modules/anniversary/data.go; handler.go; handler_test.go | 已按官方别名解析真 itemId: 角色币种写角色档、元宝走邮箱钱包账、普通物品入账, 单测断言真 itemId; accpoint/characterPoint 暂以真 itemId 入物品账, 需 app.go 注入拳脚发放接口 (未越域写 _fist)。 |
| G5-43 | 待他域处理 | — | anniversary 已改 05:00 游戏日; recycle/module.go:118 与 homeland/person.go:1628-1633 仍按本地 00:00, 待对应域。 |
| G6-01 | 待他域处理 | — | festival 铁匠铺领奖已按 itype 3/4 分流货币/jianghuling; Count 写入方在 shenbing (WeaponController addSmithyPoint, shenbing/doc.go:104), 需 shenbing 接线。 |
| G6-03 | 已修复 | internal/modules/festival/handlers_events.go; endpoints_test.go | 年兽 jackpot 按 prob 权重逐次抽取并按 goodsId 合并计数, 奖励经 resolveKeys 落真账; 测试改为验证奖励行与货币增量。 |
| G6-08 | 已修复 | internal/modules/festival/handlers_progress.go; fix_regression_test.go | unlock_practice_skill_reward 复现官方: 只允许 payType=3 奖池按 payNumber 扣元宝解锁, 按 activity+jackpot 记状态; payType=2 (product119) 直接参数异常, 不再免费解锁; 补测试。 |
| G7-14 | 待他域处理 | — | 限时历练双账已统一到 tasksystem (_tasksystem); 天缘奇盒 common/luckbox.go ensureShelf 优先本地 Rows 导致刷新不同步, 需 common 域修改。 |
| G7-17 | 记录-待决策 | internal/modules/festival/service.go; endpoints_test.go | 400017/yxjianghuling1 已映射到 jianghuling 货币并真入账; 400003/400008 映射为属性账但 app.go 未注入 SetAttributeGranter, 未注入时跳过 (需组合根接线)。 |
| G7-18 | 记录-待决策 | internal/modules/tasksystem/training.go; module.go; tasksystem_test.go; internal/modules/activity/module.go; training.go(删除); endpoints_test.go | 限时历练面板已迁回官方归属 tasksystem 并与加分/领奖/刷新共用 _tasksystem 账 (消除双账); 官方任务期快照止于 2026-12-11, 过期后无任务属官方配置缺口, 需更新官方任务期快照。 |
| G7-23 | 已修复 | internal/modules/dreamworld/service.go; state.go; dreamworld_test.go; overdue_test.go | FloorComplete/FondFloorComplete 校验新楼层必须 <= MaxFloor+1 且相邻推进间隔 >=1s, 阻止一次上报 1..40 层伪造结算; 补跳层/节流回归测试。 |
| G7-27 | 记录-待决策 | internal/modules/festival/service.go | 已加逐件失败后的尽力回滚, 但发奖与状态写入跨多个 Update 非原子; 完整修复需 economy 暴露单事务/幂等发奖接口。 |
| G7-39 | 记录-待决策 | — | 丹青/珍品/秘宝等常开窗口无显式开关; 官方配表不含活动窗口/开关字段, 需产品提供配置化开关口径。 |
| G7-43 | 已修复 | internal/modules/dreamworld/service.go; state.go | 同 G7-23: 楼层连续性与 1 秒推进节流已实现。 |
| G7-45 | 已修复 | internal/modules/tasksystem/training.go; tasksystem_test.go | add_training_task_point 仅接受当前 taskList 池内且属于本活动已选中的任务 tid, 防止跨活动/任务池串档; 补池校验测试。 |
| G7-48 | 记录-待决策 | — | festival.grant 已加失败回滚; 发奖与状态写入仍跨多个 Update, 持久回执/账本对账需 economy/wallet 暴露确定性幂等键或单事务发奖接口。 |
| G7-50 | 记录-待决策 | — | 常开窗口开关、旧 pending 人工恢复、全量请求幂等见 G7-39/G7-48, 需配置与回执设计。 |
| G7-52 | 待他域处理 | — | 根因在非本域模块: miscextra/local_recharge.go:32-40; account/handler_extra.go:527-555 |
| G7-58 | 记录-待决策 | — | 新春首充奖励来自后台 shouchong_config (base/days/roles), 仓库无官方配置; day2..7 解锁需按充值 ctime 计算, 当前 RechargeTotal 钩子无时间。 |
| G7-59 | 记录-待决策 | — | 叠金 totalSpend 依赖后台 totalSpend_plan_conf 与每日充值日账; 仓库无配置/日账, miscextra 仅提供总额。 |
| G7-63 | 已修复 | internal/modules/festival/service.go; handlers_login.go; voucher_test.go; endpoints_test.go | 新增 SetVoucherCatalog 券码目录; 未登记券码按官方 errcode 9 拒绝, 不再任意新码兑 88 元宝; 两个入口共用使用账; 补测试。 |
| G7-64 | 待他域处理 | — | 根因在非本域模块: miscextra/local_recharge.go:32-40,281 |
| G7-66 | 记录-待决策 | — | 七夕状态机与日切已修; 官方无玩家婚恋, qixi_config 奖励/榜单配置不在仓库, finish/take 奖励口径需产品确认。 |
| G7-76 | 待他域处理 | — | 活动级统一开关/暂停名单需 app.go:300-330 与 officialapi/dispatcher.go:31-58 的组合根/路由层能力, 非本域模块。 |
| G7-78 | 已修复 | internal/modules/activity/module.go; training.go(删除); internal/modules/tasksystem/training.go | activity 面板删除, 历练统一由 tasksystem 提供面板/加分/领奖, 消除 _activity/_tasksystem 双账。 |
| G7-82 | 记录-待决策 | internal/modules/festival/service.go | 同 G7-17: 400017 已映射货币; 400003/400008 属性奖励需 app.go 注入 SetAttributeGranter 才能落账。 |
| G7-83 | 待他域处理 | — | 根因在非本域模块: miscsystems/official.go:547-551 |
| G7-114 | 记录-待决策 | internal/modules/festival/service.go | 同 G7-27: 已加尽力回滚; 跨 Update 非原子, 待 economy 单事务接口。 |
| G7-115 | 记录-待决策 | — | festival 多数写路径仍无持久 requestId/trans_id 幂等; 统一回执账依赖 economy 幂等键或角色档 receipt, 属架构调整。 |
| G7-117 | 记录-待决策 | — | 活动窗口默认常开且无显式开关, 缺官方/产品配置口径。 |
| G7-119 | 记录-不确定 | — | 面板字段客户端消费方审计需逐 Lua Presenter 对照, 未做。 |
| G7-131 | 记录-待决策 | — | 活动长期开放硬编码, 缺产品配置化窗口定义。 |
| G7-143 | 记录-待决策 | — | 累计充值抽奖/腊八抽奖官方奖池来自后台 Options, 仓库无快照; 仍为占位商品, 需官配数据。 |
| G7-144 | 记录-待决策 | — | 名武录/名人录官方 mingwu_lottery_config/mingren_lottery_config 不在仓库, 仍按 goodsN 占位。 |
| G7-145 | 记录-待决策 | — | DIY 礼包官方 diygift_opt_config/diygift_limit_config 不在仓库, 商品/折扣/刷新价仍占位。 |
| G7-146 | 记录-待决策 | — | consume_wing/haoli itemId 已修; 叠金不可领与消耗计划固定 30/100/300 缺官方 totalSpend_plan_conf/consume_wing 配置。 |
| G7-147 | 已修复 | internal/modules/festival/handlers_login.go; fix_regression_test.go | 删除硬编码布衣/名士/豪侠回退页; 仅在官方 mingshi windows 内路由, 无匹配活动回 "活动未开启或者已结束"; 补测试。 |
| G7-148 | 记录-待决策 | — | 旧周年登录/每日充值/新日常/抽奖官方配置不在仓库, 仍用 catalogGoods 占位。 |
| G7-149 | 记录-待决策 | — | 活动商店官方货架在 admin DB 不在仓库; give_yueka_days 需月卡/充值次数账 (shop/miscextra), 待对应域与配置。 |
| G7-150 | 记录-待决策 | — | 七夕/端午/榜单奖励配置 qixi_config/duanwu_conf 不在仓库, 数值/商品仍占位。 |
| G7-151 | 待他域处理 | — | 根因在非本域模块: miscsystems/mask.go:72-80; miscsystems/doc.go:111-113 |
| G7-152 | 记录-不确定 | — | 梦境/Boss 奖励组 dream_reward_roles/dream_reward_floor 等后台 Options 不在仓库, 仍按 Rewards.lua 展开。 |
| G7-153 | 记录-不确定 | — | 首充/累充官方 shouchong_config/累充配置缺快照, 无法逐档证明。 |
| G7-164 | 已修复 | internal/modules/dreamworld/service.go; state.go | 同 G7-23: nextFloor 顺序与最小间隔校验已实现。 |
| G7-166 | 已修复 | internal/modules/tasksystem/training.go | 同 G7-45: 无 activityId 时仍校验 tid 属于请求任务池与当前面板已选任务。 |
| G7-169 | 记录-待决策 | — | 同 G7-48: 已加部分失败回滚; 跨 Update 对账/持久回执需 economy 能力。 |
| G7-172 | 待他域处理 | — | 根因在非本域模块: miscextra/local_recharge.go:32-40; account/handler_extra.go:527-555 |
| G7-175 | 记录-待决策 | — | 梦境楼层 nextFloor+1 秒节流已修; 剩余活动常开窗口开关、RequestId 持久幂等、旧 pending 恢复需产品/架构口径。 |
| G7-201 | 待他域处理 | — | 年兽奖池已按 prob 权重抽取、铁匠铺奖励已按 itype 分流; 铁匠铺 Count 写入仍待 shenbing 接线 (shenbing/doc.go:104)。 |
| G7-291 | 待他域处理 | — | 根因在非本域模块: miscsystems/official.go:513-566 |
| G7-292 | 待他域处理 | — | 根因在非本域模块: miscsystems/official.go:349-367 |
| G7-305 | 已修复 | internal/modules/dailymisc/handlers_sign.go | 同 G4-114: 银票范围修正为 35..55 并校验家园/创建日。 |
| G7-307 | 待他域处理 | — | calendar.point 写入方在活动积分链路 (miscsystems/official.go:168-171 写 zhounianjf), 限时礼包/日历读 festival 本地 calendar.point; 需积分归属统一。 |
| G7-308 | 已修复 | internal/modules/festival/handlers_user.go; fix_regression_test.go | get_shop_info 的 typeName 改为以分组键 (tuijian/wupin/attr) 为键的对象 {name,index}, 与官方 ShopBase 一致; 补测试。 |
| G7-310 | 记录-待决策 | — | 同 G7-58: 缺官方 shouchong_config 与充值时间账。 |
| G7-314 | 已修复 | internal/modules/activity/spendplan.go; endpoints_test.go | 通用 consume_wing 配置 itemId 改为真 itemId (good.ItemID), 不再下发商品表键; 补测试。 |
| G7-316 | 记录-待决策 | internal/modules/activity/sachet_exchange.go; rewards.go; daily.go; treasury.go | sachet/daily/treasury 已认 is_email 并转江湖游驿; 邮件为独立提交, 角色更新失败时非原子 (可能重复/丢失), 且背包容量上限模型仍缺; 醉仙楼官方无 is_email。 |
| G7-362 | 待他域处理 | — | 根因在非本域模块: miscsystems/mask.go:24-44; miscsystems/service.go:161-174 |
| G7-365 | 待他域处理 | — | 根因在非本域模块: miscsystems/official.go:96-142 |
| G7-366 | 待他域处理 | — | 根因在非本域模块: miscsystems/mask.go:383-443; miscsystems/service.go:177-182 |
| G7-367 | 待他域处理 | — | 根因在非本域模块: miscsystems/mask.go:112-218; miscsystems/viewing.go:71-180 |
| G7-399 | 已修复 | internal/modules/festival/handlers_login.go; endpoints_test.go | bfmingtie_exchange_spcl 改为读写角色档货币 baifangmingtie/spcl (与抽奖同账), 旧档首次迁移默认 21; 补测试。 |
| G7-401 | 待他域处理 | — | activity 名武录按角色档 jianghuling 扣币; 需 shop 把商品键 400017/yxjianghuling1 映射到 jianghuling 货币账 (shop 模块)。 |
| G7-402 | 已修复 | internal/modules/activity/fistshop.go; endpoints_test.go | set_fistFootShop_dailyCost 优先读取客户端 dailySelectCost; 补测试。 |
| G7-403 | 已修复 | internal/modules/activity/state.go; fistshop.go; endpoints_test.go | SpecialState 默认改回 0, 购买 7 天日常后置 1; buy_fistFootShop_specialOffer 仅在 state==1 放开, 未达条件拒绝; 补测试。 |
| G7-404 | 已修复 | internal/modules/festival/handlers_events.go; endpoints_test.go | 年兽领奖按 rid 单键记账 (一档一份), giftId 必须在 gift_ids 白名单内否则参数异常, 不再回落首档或多选档重复领; 补测试。 |
| G7-405 | 已修复 | internal/modules/activity/module.go; internal/modules/tasksystem/training.go | 同 G7-78: 限时历练单账本 (_tasksystem)。 |
| G7-410 | 待他域处理 | — | 根因在非本域模块: miscsystems/account.go:80-220 |
| G7-420 | 已修复 | internal/modules/festival/handlers_events.go; handlers_test.go | 七夕任务补状态机: 同时只能进行一个任务, take 校验未进行且每日 3 次, finish 校验进行中并清 State、Finish 按日去重, 跨 05:00 重置次数; 测试改为按状态机流程。 |
| G7-421 | 记录-待决策 | internal/modules/festival/handlers_events.go; state.go; endpoints_test.go | 已改为活动期一次领取并真发官方常量物品 gouniandaoju1 x1 (响应 items 同步, 补测试); 官方配置物品项 yuanbao 数量不在仓库, 未凭空发放。 |
| G7-422 | 已修复 | internal/modules/festival/handlers_user.go; state.go; fix_regression_test.go | 答题状态按 _dailyMiscState 同款日切 (Day/RewardNum/IsPass): type=1 记通过, type=2 仅未领且已通过可领并扣次数, 跨日重置; 补测试。 |
| G7-423 | 记录-待决策 | — | 需要官方 player_egg_copies_config (challenge_times/integral_count/npc_id_list/end_time) 才能实现每日次数与 znqtwo 发放; 官方代码里的 3 是关窗时已用次数的特殊分支而非每日上限, 未据此自造上限, 需补官方配置快照。 |
| G7-429 | 记录-不确定 | — | update_boat_point 官方 duanwu_conf.playtime 配置不在仓库; 官方实现本身无每日上传次数限制, 需产品确认是否额外限次。 |
| G7-430 | 已修复 | internal/modules/dailymisc/handlers_misc.go | get_login_yuanbao 的 data.item 只回本次 exp/gold 增量, 移除钱包元宝全余额避免客户端弹出“元宝+全余额”。 |
| G7-506 | 记录-待决策 | — | 同 G4-115: 本域 dailymisc 已用 UTC+8, 残留 ISOWeek/自然日/05:00 混用跨 shop/miscsystems。 |
| G7-507 | 待他域处理 | — | 根因在非本域模块: biwu/state.go:245-250 |
| G7-508 | 已修复 | internal/modules/festival/handlers_events.go; handlers_login.go; state.go | 同 G4-117: 七夕/腊八抽奖日切键已补齐。 |
| G7-509 | 待他域处理 | — | 根因在非本域模块: fist/doc.go:105-106; fist/service.go:339 |
| G7-510 | 待他域处理 | — | delete_login_yuanbao_cache 路由与清账在 account/handler_extra.go:562-600、account/module.go:189; 需 account 加生产门禁/鉴权。 |
| G7-511 | 待他域处理 | — | 根因在非本域模块: biwu/doc.go:62; biwu/service.go:574-605 |
| G7-512 | 待他域处理 | — | activity/festival/dailymisc/contentfill/tasksystem/anniversary 默认时钟已改 UTC+8; miscsystems/state.go:14-18 仍用本地时区。 |
