// Package dailymisc 承接 fz_api/misc_daily.py 的 44 个散件接口:
// 每日点/每日奖励、分级引导、科举与登录奖励、门派红包、端午龙舟、
// 香囊/夺宝兑换、晋升材料、仆人/称号/家园调试与记录埋点。
//
// # 已实现端点 (44 条, 方法与路径逐条照 docs/compat/official-routes.json)
//
// 每日点 / 每日奖励 (DailyActivityController):
//
//	GET  /api/v5/get_daily_point
//	GET  /api/v5/get_daily_board
//	POST /api/v5/get_growth_info          (homeland/lunjian 成长条件)
//	POST /api/v5/test_newdaily_award      (测试路由, 生产需 uuid 含 fzjhtest)
//	GET  /api/v5/get_daily_Notice
//	GET  /api/v5/get_daily_reward_list
//	POST /api/v5/get_daily_reward
//	GET  /api/v5/roll_daily_reward
//
// 分级引导 (GuidanceTaskController):
//
//	GET  /api/v5/get_guide_task_point
//	POST /api/v5/add_guide_task_point
//
// 科举 / 登录 / 通用奖励 (ExamController, UserController):
//
//	POST /api/v5/get_exam_reward
//	GET  /api/v5/get_login_yuanbao
//	GET  /api/v5/get_reward/{event_type}
//	POST /api/v5/get_menpai_hongbao
//
// 端午 / 龙舟 (DuanwuController):
//
//	POST /api/v5/update_boat_point
//	GET  /api/v5/all_menpai_top
//
// 香囊 / 夺宝兑换 (SachetAtticController):
//
//	GET  /api/v5/get_sachet_attic_list/{activity_id}
//	POST /api/v5/exchange_award_to_sachet
//
// 晋升材料 (ChallengeDungeonController):
//
//	POST /api/v5/get_zhao_upgrade_matters
//	POST /api/v5/get_martial_upgrade_currency
//
// 仆人 / 称号 / 家园 / 道具 / 调试 (Homeland/Group/LuckyDraw/Selfcreated/HomeStore/Wish/Devote):
//
//	POST /api/v5/make_servant_change
//	GET  /api/v5/set_sole_title
//	POST /api/v5/add_homebw
//	POST /api/v5/add_money_ceiling
//	POST /api/v5/add_prop
//	POST /api/v5/set_auction_time
//	POST /api/v5/find_roommate
//	GET  /api/v5/is_visitor_shop_open
//	GET  /api/v5/respect_teacher
//
// 签到 / 挑战 / 师门 / 七夕 / 周年 / 限时 / 记录:
//
//	GET  /api/v5/get_sign_list
//	POST /api/v5/get_sign_prize
//	POST /api/v5/get_sign_history_prize
//	POST /api/v5/check_failed_normal_sign
//	POST /api/v5/challengemap_leave
//	POST /api/v5/transfer_homegate_group
//	GET  /api/v5/all_qixi_delete
//	GET  /api/v5/reset_anniversary_reward_list
//	POST /api/v5/reset_xianshilibao_points
//	POST /api/v5/update_unlock_record
//	GET  /api/v5/submit_event_record
//	POST /api/v5/add_incident_log
//	POST /api/v5/count_multi_record
//
// 私服遗留入口 (官方 routes.php 无对应路由, 仍注册供客户端旧版调用):
//
//	GET  /api/v5/can_get_duanwu_reward
//	GET  /api/v5/get_lottery_treasure_exchange_shop
//	POST /api/v5/lottery_treasure_exchange_goods
//	POST /api/v5/roll_back_exchange
//
// # 不重复注册
//
//   - get_all_type_point 已由 internal/modules/festival 实现, 本包不再注册。
//   - 签到域 (SignController) 的 get_sign_list / get_sign_prize /
//     get_sign_history_prize 与 check_failed_normal_sign 共用本包状态, 不另建
//     每日签到账, 避免与 _dailyMiscState 重复。
//   - get_sachet_attic_new_list / exchange_award_to_sachet_new 归 activity 模块;
//     本包只保留旧版 get_sachet_attic_list / exchange_award_to_sachet。
//   - get_lottery_treasure_list / buy_lottery_treasure_currency / lottery_treasure_*
//     归 activity 模块; 旧版兑换入口按 Python 的停用开关回显式错误。
//
// # 状态与幂等
//
//   - 状态写在角色档的 _dailyMiscState (JSON), 按角色隔离, 等价于 Python 的
//     work/misc_daily_state.json。每日奖励与龙舟当天分按本地日期跨天滚动;
//     签到账 (signed/extra/claims) 也在同一字段, 不另建签到状态。
//   - 所有变更都在 roledata.Service.Update 的角色锁内完成: 先校验 → 落账 →
//     写状态; 同一角色的并发请求串行化。
//   - 分级引导按 task_id 永久去重 (官方 tbl_guidance_record 语义); 每日奖励按
//     档位去重; 登录奖励/门派红包/微信分享/科举奖励按本地日或周期去重。
//   - 签到按 (赛季,日期) 去重; get_sign_prize 的 trans_id 持久回放, 重试不会
//     重复签到/发奖; get_sign_history_prize 的 trans_id 重试同样回放成功。
//   - 元宝走 wallet.Ledger, 幂等键为 "dailymisc:<业务>:<role>:<日期>", 重复请求
//     不会重复加钱; 其余币种与物品直接写角色档, 与 economy 的落账口径一致。
//
// # 官方校准 vs. 缺口 (诚实清单)
//
// 校准部分:
//   - get_daily_point 回 {userid,total_point}; get_daily_reward 缺 trans_id 回
//     errcode -1; 重复领取回 errcode 1; roll_daily_reward 回滚最近一档。
//   - add_guide_task_point 要求 task_id 为字符串、point>=0, 否则 errcode 1。
//   - get_exam_reward 要求 type+trans_id (errcode 3), 重复回 errcode 1;
//     应答只带 rewardScheme 方案 id jiangli, 与官方一致。
//   - get_reward 只接受 event_type=2, +10 元宝, 每日 1 次, 非法 errcode -1,
//     重复 errcode 6 "每天微信分享到朋友圈只能奖励1次，今天已经分享过了。"。
//   - get_menpai_hongbao 只接受 type=2, 每日一次, 重复 errcode 1。
//   - update_boat_point 校验 point/time, 分数上限 9999 (errcode 1), 满 7 天
//     回 errcode 2; 门派 tianshan/lingjiugong/xiaoyao 归并为 tianshan。
//   - add_homebw 保留官方 2020-03-10 之后不再改档的时间闸门。
//
// # 签到域逐端点复核 (SignController)
//
//	端点 | 官方 controller/method | 本实现规则 | 测试 | 缺口
//
//	GET /api/v5/get_sign_list
//	  SignController::getSignList
//	  data 即客户端 SignInLayer 的 __markData: beginDate/endDate/seasonId/
//	  signedList/historySignCount/prizeList/prizeId/yuanbao(补签价 20)/
//	  createDate, 另附进程级 dataVer。
//	  TestSignListShape, TestSignHistoryPrizeClaimAndIdempotency
//	  官方赛季来自后台 tbl_sign; 本仓库没有该表, 以 2026-10-21 为锚点、
//	  49 天一季、seasonId 75 起递增。createDate 取角色档 create_time,
//	  缺失时回 "19700101" (与 Python 一致)。
//
//	POST /api/v5/get_sign_prize
//	  SignController::getSignPrize
//	  校验 date(YYYYMMDD)/trans_id/item_id; 当天重复回 errcode 3, 未来日期
//	  回 4, 不在赛季回 5, item_id 与当日奖励不符回 6。补签扣 20 元宝
//	  (不足回 errcode 5); item_id 命中官方 $config 时发元宝, is_homeland=1
//	  时发 35..55 银票; 回 {yinpiao,yuanbao,daily_point,dataVer}。
//	  TestSignPrizeTodayAndIdempotentRetry, TestSignPrizeValidation,
//	  TestSignPreviousCostsYuanbaoAndYinpiao, TestSignPreviousWithoutYuanbao
//	  官方另发每日任务积分/家园创建日判定; Go 侧 daily_point 恒 0, 银票只按
//	  is_homeland=1 发放, 不校验家园创建时间 (跨模块依赖)。
//
//	POST /api/v5/get_sign_history_prize
//	  SignController::getSignHistoryPrize
//	  要求 trans_id 与 prize_id (缺失回 errcode 3); 把对应未领累计奖励置
//	  已领, 无记录回 errcode 1; 同 trans_id 重试回放成功。
//	  TestSignHistoryPrizeClaimAndIdempotency
//	  官方只改 tbl_sign_extra_prize.is_get, 奖励内容由客户端按 prize_id
//	  展示; 本模块同样只落领取状态, 不额外发物品。
//
//	签到累计奖励档位按官方 getRewardPrizeId: 15 天、30 的整数倍 (30/60/90…)
//	生成 tbl_sign_extra_prize 等价行; prizeId 在有未领档位时取第一个, 否则取
//	下一档 (15→30, 其余 +30)。check_failed_normal_sign 仍只校验 trans_id,
//	真正的补领队列已由本包的签到账承担。
//
// 缺口 (官方实现或配表不在本仓库, 未伪造数据):
//   - 官方每日奖励来自 tbl_daily_reward 运营订单表; Go 侧没有订单表, 由每日
//     积分实时推导 7 档 (10 分一档) 并以官方 jiangli_config 的四个商品键发奖。
//     get_daily_reward_list 在"无积分且未领"时回官方错误文案; 积分门槛取
//     10 分一档而非官方的 1000 分总门槛。
//   - 每日公告的任务文案来自 activity/dailyTask.lua, 未内嵌, 因此 task_list 为空。
//   - 登录元宝的活动配表 config_login_reward 未提供; 采用 Python 与客户端注释
//     共同记载的 exp=10000 / gold=888, 元宝只回真钱包余额 (不凭空加元宝)。
//   - 门派红包的运营配表 hongbao_config 未提供; 按 Python 的 type=2 给 prestige 100。
//   - 科举发榜行由官方排行榜 cron 生成; Go 侧用角色档 examPoint/examFlag 推导
//     方案档位, 并只回 jiangli (官方应答不含具体物品)。
//   - 香囊秘阁的 activity_id+"_config" 货架表未提供: 列表回官方字段壳 + 真实
//     香囊数, 兑换在香囊不足时回 errcode 1, 否则回"兑换奖励不存在" (不扣不发)。
//   - 旧版夺宝兑换 (get_lottery_treasure_exchange_shop / lottery_treasure_exchange_goods)
//     官方没有货架配表, Python 也停用; 本包注册但回显式错误。
//   - get_zhao_upgrade_matters 的 skill/breakThroughItems.lua 名称/描述未内嵌,
//     只回 24 个续卷 id 中余额大于 0 的条目 (客户端按 id 从自己的表取名称);
//     续卷是 monetarymanagement.lua 里的服务器货币, num 读角色档顶层货币字段,
//     不读背包。
//   - add_prop 写唯一真账 `_misc.prop`（与 inheritskin 的 get_propList /
//     use_create_prop / use_improve_prop 共用）并由 propMap 校验 propId；
//     旧 `_dailyMiscState.prop` 只保留镜像，不再作为真源。
//   - reset_anniversary_reward_list 不越界清 anniversary 模块的领取状态, 只清
//     本模块镜像计数。
//   - check_failed_normal_sign 仍按 Python 口径只校验 trans_id (缺失 errcode 3)
//     并记录; 官方会回滚签到行并发回元宝, 本包不回滚 (由签到账幂等保证不重复)。
//   - roll_back_exchange 只记失败回滚标记, 退款归 buyGoods/shop_exchange_goods。
//   - all_menpai_top 的门派系数/类型表 family.lua 未内嵌; 用客户端门派名快照
//     与龙舟上传累计分作为榜单分数。
//
// # 组合根接线
//
//	mod := dailymisc.New(roleData, economyMod.Service(), walletMod.Ledger(),
//		dataVer, proto, log)
//	modules = append(modules, mod)
//
// proto 为空时 Register 不挂任何路由, 与其它业务模块一致。
package dailymisc
