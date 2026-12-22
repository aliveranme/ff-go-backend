// Package dailymisc 承接 fz_api/misc_daily.py 的 41 个散件接口:
// 每日点/每日奖励、分级引导、科举与登录奖励、门派红包、端午龙舟、
// 香囊/夺宝兑换、晋升材料、仆人/称号/家园调试与记录埋点。
//
// # 已实现端点 (41 条, 方法与路径逐条照 docs/compat/official-routes.json)
//
// 每日点 / 每日奖励 (DailyActivityController):
//
//	GET  /api/v5/get_daily_point
//	GET  /api/v5/get_daily_board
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
//   - get_sign_list / get_sign_prize / get_sign_history_prize 归签到域 (尚未接线);
//     本包只实现 misc_daily 里列出的 check_failed_normal_sign。
//   - get_sachet_attic_new_list / exchange_award_to_sachet_new 归 activity 模块;
//     本包只保留旧版 get_sachet_attic_list / exchange_award_to_sachet。
//   - get_lottery_treasure_list / buy_lottery_treasure_currency / lottery_treasure_*
//     归 activity 模块; 旧版兑换入口按 Python 的停用开关回显式错误。
//
// # 状态与幂等
//
//   - 状态写在角色档的 _dailyMiscState (JSON), 按角色隔离, 等价于 Python 的
//     work/misc_daily_state.json。每日奖励与龙舟当天分按本地日期跨天滚动。
//   - 所有变更都在 roledata.Service.Update 的角色锁内完成: 先校验 → 落账 →
//     写状态; 同一角色的并发请求串行化。
//   - 分级引导按 task_id 永久去重 (官方 tbl_guidance_record 语义); 每日奖励按
//     档位去重; 登录奖励/门派红包/微信分享/科举奖励按本地日或周期去重。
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
//     只回四个材料 id 与真实背包数量; num 是服务端真值。
//   - add_prop 在 Python 写 inherit_skin 的创作/改良道具账; Go 侧没有该账本,
//     只写本模块角色状态 (镜像)。
//   - reset_anniversary_reward_list 不越界清 anniversary 模块的领取状态, 只清
//     本模块镜像计数。
//   - check_failed_normal_sign 的官方补领队列属签到域; 本包只校验 trans_id
//     (缺失 errcode 3) 并记录, 找到记录即回 0。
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
