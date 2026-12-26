// Package challengemap 实现挑战副本 (轶闻副本) 的 8 条接口。
//
// 官方实现: controller/ChallengeDungeonController.class.php +
// modules/ChallengeMap/ChallengeMapSystem.php + ChallengeMapDBUtil.php。
// 官方把"进行中副本"放在 Redis hash challenge_map:dungeon_info、把活动次数
// 放在 challenge_map:daily/total、把进入/通关/退出记录写进 tbl_incident_log。
// 本模块把这些角色本地状态合并到角色档 _challengemap, 轶闻值沿用 gm 模块的
// _anecdote, 货币/物品发放走 economy, 版本号走 dataver。
//
// 逐端点复核:
//
//	端点 | 官方 controller/method | 本实现规则 | 测试 | 缺口
//
//	GET /api/v5/get_user_anecdote
//	  UserController::getUserAnecdote
//	  读 _anecdote.number/max_number; 05:00 游戏日跨日补满, 上限只升不降。
//	  TestAnecdote, TestAnecdoteDailyRefill
//	  官方读 Redis/货币系统; 本服与 gm revert_anecdote 共用角色档字段。
//
//	POST /api/v5/challengemap_enter
//	  ChallengeDungeonController::enterChallengeDungeon
//	  → ChallengeMapSystem::enterChallengeMap
//	  校验配表存在与活动副本窗口/累计次数/每日次数/前置剧情/hdfb1906-1907
//	  临时条件; 返回轶闻余额、ExpendItem、strain、level、sign。只读不扣费。
//	  TestEnterInfo, TestEnterFestivalExpired, TestEnterUnknownMap
//	  官方仍会检查 RedisCache::checkUserIsKaigua 封禁状态, 本服没有该 Redis
//	  风控数据, 未复现; 客户端背包消耗仍由客户端执行。
//
//	POST /api/v5/challengemap_confirm_consume
//	  …::confirmDeductConsume → ChallengeMapSystem::confirmDeductConsume
//	  校验轶闻足够后扣 strain, 写 CurrentMap/Attempt/Entered/Consumed
//	  (对应官方 type 3/6/8 进入日志)。同图已扣费重试幂等返回, 不二次扣点。
//	  TestConfirmInsufficientAnecdote, TestLifecycle, TestConfirmRetry
//	  官方每次调用都扣点并写新日志; 幂等重试是本服修正。consume_map 仅审计。
//
//	POST /api/v5/challengemap_finish
//	  …::challengeDungeonFinish → ChallengeMapSystem::finishChallengeMap
//	  finish_type=1 要求 CurrentMap 匹配; =2 禁止 type 3、禁止不可扫荡时段、
//	  要求无进行中副本且已通关。返回 awardId/cleanId 与货币版本。
//	  写 PendingAward, 真正发奖在 award。
//	  TestLifecycle, TestFinishWithoutEntry, TestQuickClearNotCleared,
//	  TestFinishQuickClear
//	  官方用 tbl_incident_log 最新一条 type∈{3,6,8} 判定进行中; 本服等价为
//	  CurrentMap, 由 confirm/award 推进。
//
//	POST /api/v5/challengemap_award
//	  …::receiveChallengeAward → ChallengeMapSystem::receiveAward
//	  只接受 finish 生成的 PendingAward(同图同 finish_type)；type 1/2 仅表示
//	  发放渠道。按配表 rsesources 通过 economy 发放(货币走 GrantCurrencies,
//	  ygpill 等物品走 AddItem), 客户端 award_list 擦净后回显并追加 type=3。
//	  finish_type=2 在此扣 strain 并校验余额; 活动副本增加当日/累计次数。
//	  领奖后清 CurrentMap/Attempt/Pending, 重复 award 直接 errcode 1。
//	  TestLifecycle, TestDuplicateAward, TestQuickClearChargesAnecdote,
//	  TestAwardInvalidList
//	  官方信任客户端 award_list 记录前端物品, 本服不发放也不信任它; 官方把
//	  超上限货币转邮件, 本服 economy 没有上限/邮件回落。type=2 只回 isEmail,
//	  不做邮箱投递(服务端不发放本地物品)。发奖与状态写入跨 roledata/economy
//	  两套账, 用模块内 awardMu 串行化, 但不是同一数据库事务。
//
//	POST /api/v5/challengemap_is_customs
//	  …::checkChallengeMapIsCleared → ChallengeMapSystem::checkChallengeMapIsCleared
//	  配置不存在/仍有进行中/未通关分别 errcode 1; 成功回空 data。
//	  TestIsCustoms
//	  官方 checkClear 只认 type=4 日志(普通副本); 本服对活动副本也按
//	  Finished>0 判定。
//
//	POST /api/v5/challengemap_abort_entry   (私服补丁, 官方无此端点)
//	  fz_api/challenge_map.py 的"进场失败回滚"分支
//	  只回滚已扣但从未真正进入的 strain, 清空 CurrentMap/Attempt/Pending。
//	  TestAbortEntryRefund
//	  正常主动退出/战斗失败仍走 dailymisc 已实现的 challengemap_leave,
//	  本模块不重复注册, 也不退款。
//
//	GET /api/v5/reenter_challengemap
//	  …::reenterChallengeMap → ChallengeMapSystem::reenterChallengeMap
//	  有 CurrentMap 时返回 challengemap{map_id,level,name}; 否则 errcode 1
//	  "非法请求"。不重复扣费、不改状态。
//	  TestReenter
//	  官方会先写"放弃重连"完成日志再写新进入日志; 本服使用状态机等价表达。
//	  dailymisc 的 challengemap_leave 在 type 1/2 时调用 ClearActiveState 清理
//	  CurrentMap/Attempt/Pending；type 3 重连保留现场供 reenter 使用。
//
// 其余路由归属: challengemap_leave 在 dailymisc，get_festivalmap_info 在 content_fill，
// get_challengemap_task_info/reward 在 miscextra。
//
// # 审计修复补充 (G4-120/G4-122/G4-123/G4-124 及重复项 G7-234/G7-278/G7-279)
//
//   - enter 预检轶闻余额（ExpendItem 含 challengelv* 札记时不扣点可入场）；
//     confirm_consume 真扣、札记实际入场免扣、同图 attempt 幂等；finish_type=1
//     返还本次真实扣过的 strain（上限 90）并清 attempt。
//   - finish_type=2 匆匆了事：校验已通关/无进行中/非禁扫时段，回 cleanId；
//     award 只发 rsesources 第一项基础奖励、不增加 finished/finish 次数；
//     活动副本的当日/累计次数只有正常通关才累加。
//   - award：先原子认领 pending（一次 finish 只结算一次），发奖/邮件失败按
//     快照回滚状态；grant type=2 通过注入的 mailbox.Deliver 真实投递 type=1
//     本地物品邮件（标题「挑战副本奖励」），失败回 errcode1 且不置已领。
//   - 旧轶闻账 max_number<90 时迁移到 90 并补满余额（G4-124）。
package challengemap
