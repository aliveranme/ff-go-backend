// Package shenbing 实现神兵/武器域的客户端 HTTP 契约：名字屏蔽词、随机拔剑
// 描述、神兵列表、淬炼次数、打造、武学/招式突破、元宝消耗、客户端数据状态、
// 内力/黄金升级。
//
// # 官方来源
//
// 路由逐条对照 `routes.php`（行号为官方 109 包）：
//
//	249  POST /api/v5/get_weapon_cuilian_num      WeaponController:getWeaponCuilianNum
//	251  POST /api/v5/incr_weapon_cuilian_num     WeaponController:incrWeaponCuilianNum
//	258  POST /api/v5/update_data_state           ClientDataController:updateDataState
//	723  POST /api/v5/contains_blocked_word       UserController:containsBlockedWord
//	762  POST /api/v5/upgrade_weapon              WeaponController:upgradeWeapon
//	769  GET  /api/v5/get_random_weapon_desc/{type} WeaponController:getWeaponDesc
//	771  GET  /api/v5/get_user_shenbings         WeaponController:getUserShenBingItems
//	1640 POST /api/v5/martial_upgrade             ChallengeDungeonController:martialUpgrade
//	1644 POST /api/v5/zhao_upgrade                ChallengeDungeonController:skillUpgrade
//
// `make_weapon` 与 `remove_yuanbao/{num}/{trans_id}` 不在官方后台路由表里，
// 按客户端 `HttpManager.lua:374/521` 与 Python `fz_api/shenbing.py` 的既有
// 契约注册，且**不**放进 OfficialPatterns（否则会把官方 fallback 顶掉）。
//
// 业务细节参考：
//   - `lib/Weapon.class.php`：升级/随机描述的原始措辞（旧表）。
//   - `modules/Common/WeaponCuilian.php`：淬炼账（uid+weapon_id+item_id,
//     number=成功, number2=失败）。
//   - `modules/ChallengeMap/ChallengeMapSystem.php:310-380,486-530`：武学/招式突破
//     的资源校验与扣除顺序。
//   - `modules/Common/Name.php`：屏蔽词全集（gameMaskWords + officalMaskWords），
//     全量与包含匹配。
//   - 客户端 `ShenBingDesc.lua`、`godweapon/*.lua`：本服重算描述用的资源表。
//
// # 逐端点评审
//
//	端点 | 官方 controller/method | 实现规则 | 测试 | 缺口
//	-----|------------------------|----------|------|-----
//	POST /contains_blocked_word | UserController::containsBlockedWord | 缺 s→errcode2；命中 57,790 条内嵌屏蔽词→errcode1；放行→errcode0 | TestContainsBlockedWord | 只做包含匹配，未接 4399 channel 外部接口
//	GET /get_random_weapon_desc/{type} | WeaponController::getWeaponDesc | type 必须 1..4，返回 weapon_out/weapon_in；其余 errcode1 | TestRandomWeaponDesc | 措辞取新表 weaponTakeOffDesc，而非旧 Weapon.class 数组
//	GET /get_user_shenbings | WeaponController::getUserShenBingItems | 返回角色档 shenBingItems；缺 typeDesc 按 bType 补；无档/空档返回 [] | TestMakeWeaponRecordsOwnedWeapon, TestWeaponOwnershipAcrossRoles | 不读官方归档库/Redis 备份，只认本服角色档
//	POST /get_weapon_cuilian_num | WeaponController::getWeaponCuilianNum | wid 必填；按 account+user+wid 回 {材料:成功次数}；带 itemId 只回该材料；无 dataVer | TestCuilianLedgerReplayAndCap | 官方按 userid 单键，本服额外带 account
//	POST /incr_weapon_cuilian_num | WeaponController::incrWeaponCuilianNum | wid/results/sum 校验；每个材料都必须在 cuilian 白名单；已记总数>sum 时不累加；含成功次数的同请求 10s 回放（纯失败批次逐批累加）；忽略失败次数对 sum 的影响 | TestCuilianLedgerReplayAndCap | 未给铁匠铺活动加积分（festival 模块未暴露接口）
//	POST /make_weapon | 无（Python 补充） | 仅 1..4；名字非空/屏蔽词/长度；按镔铁基础值落角色档，并在背包物品数组写一条 {itemId:id,count:1}（客户端据此修复 status 2→3 与展示）；10s 幂等；返回 desc/out/weapon_in/id | TestMakeWeaponRecordsOwnedWeapon, TestConcurrentMakeWeapons | 官方客户端已把调用注释掉，无官方存档表可比
//	POST /martial_upgrade | ChallengeDungeonController::martialUpgrade | 配置 100001..100011；resource 货币全查全扣；不足 errcode1；返回 reitem_list/resource_list/currency_list(四键)/currencyVersion/dataVer；10s 幂等 | TestMartialUpgradeCostsAndInsufficient | 配置取自客户端 skillBreakThrough.lua，不是后台 Options；reitem 不扣服务端背包（官方也不扣）
//	GET /remove_yuanbao/{num}/{trans_id} | 无（客户端 GET，Python 补充） | num>0、trans_id 必填；金额按客户端业务价 SHENBING_JIAGONG_PAYYUANBAO=30 在服务端重算（不采信 URL num）；走 economy 钱包扣元宝；trans_id 永久幂等；成功与失败应答 data 都非空（失败带余额壳） | TestRemoveYuanbaoIdempotent, TestRemoveYuanbaoRecomputesBusinessPrice | 官方同类扣费只写 add_game_log，本服落 SQLite 流水；test_wish/{type} 的路径值是 GM 清理类型而非金额
//	POST /update_data_state | ClientDataController::updateDataState | id/state 必填；按 account+user+id upsert；返回 id/state | TestUpdateDataState | 官方成功只回 errcode；本服多回 data（客户端不读）
//	POST /upgrade_weapon | WeaponController::upgradeWeapon | weapon_type/name + gold/neili level 必填；按去颜色前缀名字+类型匹配自己的神兵并更新等级/累计值；重算 desc；dataVer | TestUpgradeWeapon | 官方无条件插入 tbl_weapon；本服要求武器已属于该角色（防凭空造武器）
//	POST /zhao_upgrade | ChallengeDungeonController::skillUpgrade | 配置 100001..170010；activeSkillType=0 拒绝；招式类型须匹配；reitem 的续卷是服务器货币，走 economy.UpdateCurrencies 全查全扣；不足 errcode1；10s 幂等 | TestZhaoUpgradeItems | 续卷商店/其他续卷来源不在此模块
//
// # 状态
//
// 神兵本体是角色级数据，落在角色档 `shenBingItems`（数组；兼容旧的对象形状），
// 通过 `roledata.Update` 串行读改写；升级只改自己角色档里的武器。
//
// 账号级账本落 SQLite（`migrations/0001_shenbing.sql`）：
//
//	shenbing_cuilian        (account_id,user_id,weapon_id,item_id) -> success/failure
//	shenbing_data_state     (account_id,user_id,data_id) -> state
//	shenbing_yuanbao_tx     (account_id,user_id,trans_id) -> num/balance_after
//	shenbing_idempotency    (account_id,user_id,kind,request_key) -> JSON 回执, 限时窗口
//
// 元宝是账号级价值，统一走 `economy.Service.UpdateCurrencies`（钱包账本 +
// 角色档投影）；武学突破的 amartial/bmartial/cmartial/dmartial 也走同一入口，
// 保证余额不足时不会先扣一半。招式突破的续卷 (skillUpItem01..08) 在官方
// monetarymanagement.lua 里是服务器货币 (currencytype=2)，同样走
// `economy.Service.UpdateCurrencies`，不按背包物品扣减。
//
// # errcode
//
//	0  成功
//	1  参数/配置/资源不足/未知招式类型（官方 fail 默认码）
//	2  contains_blocked_word 缺 s（官方 fail("参数错误", 2)）
//	3  未预期服务端错误
//
// # dataVer 与 currencyVersion
//
// 每个成功的行为应答都带 dataVer（进程级 dataver.Counter）。有两处例外是
// 故意的：`get_weapon_cuilian_num` 的 data 本身就是"材料→次数"字典，客户端
// 会把每个值求和，带 dataVer 会被算成次数，因此严格按官方不带；只读列表
// （get_user_shenbings）也不带。currencyVersion 优先取 economy 写货币时
// 推进的角色档版本，没有货币消耗时读当前值；zhao_upgrade 扣除续卷货币后
// 同样返回 economy 推进的版本，无消耗时读当前角色档值。
//
// # 幂等
//
// 客户端 HTTP 层丢响应会重发原 body。淬炼上传的含成功批次按 Python 的
// 10 秒窗口回放（纯失败批次不改变 sum，按官方逐批累加 number2）；
// 打造/武学/招式突破同样用 10 秒限时回执（同一 body 不重复落库/扣费）；
// remove_yuanbao 按 trans_id 永久幂等，扣款金额固定按业务价 30 重算
// （客户端 `Definition.lua:170` SHENBING_JIAGONG_PAYYUANBAO）；回执只存成功结果，
// 失败不缓存。
//
// # 与官方/Python 的已知差异（诚实清单）
//
//   - 屏蔽词来自客户端 `officalMaskWords1..3.lua` + `gameMaskWords.lua`，
//     去重后 57,790 条；官方 Name.php 读的是合并后的 JSON，本地对比其去重后为 57,750 条，两边集合并不一致（含换行归一差异），服务端以客户端 Lua 表重建结果为准。
//   - `get_random_weapon_desc` 与升级描述使用新版 `godweapon` 资源表
//     （weaponTakeOffDesc/weaponDesc/weaponAppearanceDesc/weaponSpecials），
//     而非 `Weapon.class.php` 里的旧措辞数组；两条路径都被客户端接受，
//     Python 参考也选了新表。
//   - 官方 `upgrade_weapon` 不校验武器归属，直接 INSERT tbl_weapon；本服把
//     武器存进角色档并要求已拥有，否则 errcode1 "武器不存在"。
//   - 官方 `get_user_shenbings` 会回退到归档库和旧 userid；本服只有当前
//     角色档一个真源。
//   - 武学突破配置来自客户端 `skillBreakThrough.lua["武学突破"]`（11 档），
//     不是后台 Options 的 `martial_upgrade_config`；数值与客户端一致。
//   - 淬炼上传没有给铁匠铺活动加分（`Smithy::addSmithyPoint`）；festival
//     模块尚未暴露积分接口，跨模块调用不在本模块职责内。
//   - 淬炼的成功/失败按 account+user+wid+item 记账，比官方单 userid 更细；
//     官方 `tbl_weapon_cuilian` 在继承角色时会整表 UPDATE，本服没有转服流程。
//   - 未合并 Python 从角色档 `shenBingItems[].cuilianitems` 读到的旧淬炼次数
//     （现版客户端只初始化该字段、从不写入）。
//   - 未实现 `get_history_weapon`/`throw_weapon`/`upload_weapon_repair_log`
//     （不在本模块的 11 条端点内）。
//
// # 测试
//
// 测试用临时 SQLite（saves + wallet + shenbing 三套迁移）与 FZJH03 加密请求，
// 覆盖：屏蔽词、随机描述、打造与跨角色隔离、升级、淬炼记账/重放/单调上限、
// 武学突破扣费与不足、招式突破扣道具/类型不匹配/不足、元宝扣费幂等与不足、
// 数据状态落库、并发打造唯一 id；`-race` 下全部通过。
//
// # 审计修复补充 (G7-373)
//
//   - get_weapon_cuilian_num 在 SQL 账本之外合并角色档旧神兵
//     shenBingItems[].cuilianitems（逐材料取较大值），老武器熔兵返料能读到
//     旧成功次数；SQL 账本仍是增量权威，旧 cuilianCount 总数在无逐材料明细时
//     无法拆分，未猜测分配。
//   - 新增导出的 BlockedWordIn(text) 供自创/传承域复用同一份官方屏蔽词表。
package shenbing
