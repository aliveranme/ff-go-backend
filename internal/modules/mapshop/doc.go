// Package mapshop 承接 fz_api/map_shop.py 中尚未由 shop/activity/social/homeland
// 挂载的官方接口 (14 条)。方法与路径逐条照 docs/compat/official-routes.json,
// 行为以官方 PHP 控制器为准 (main-reverse .../src/controller 与 modules)。
//
// # 已实现 (14)
//
// 家园礼品 (HomelandController::addGift → Homeland\Affair::addGift):
//
//	POST /api/v5/add_land_gift
//
// 龙舟/春分次数 (DuanwuController::checkCanPlayBoat,
// DailyNewActivityController::getDailyEquinox / setDailyEquinox):
//
//	GET  /api/v5/check_can_play_boat
//	POST /api/v5/get_equinox_times
//	POST /api/v5/remove_equinox_point
//
// 科举 (ExamController, modules/Exam XiangExam/ShengExam/DianExam):
//
//	POST /api/v5/upload_exam_point
//	GET  /api/v5/check_whether_exam/{type}
//	GET  /api/v5/get_exam_point/{type}
//
// 梦境武学 (DreamController::getDreamAllSkills → Dream\DreamShop):
//
//	GET  /api/v5/get_dream_reward_skill
//
// 七日应缘 (WishController::getSeventhWishReward → Wishs\Wish):
//
//	GET  /api/v5/get_seventh_reward/{action}
//
// 行动点/每日积分/声望/家园扩建/副本重置:
//
//	POST /api/v5/remove_config_point            (DailyNewActivityController::setMeridianYbao)
//	POST /api/v5/update_daily_point/{type_id}    (DailyActivityController::updateDailyActivityPoint)
//	POST /api/v5/update_user_prestige           (GroupController::setPrestigeRedis)
//	POST /api/v5/extension_room                  (MapController::extensionRoom)
//	POST /api/v5/refresh_fuben_by_yuanbao        (GroupController::refreshFubenByYuanbao)
//
// # 明确跳过 (不由本包注册)
//
// 以下路由已由 shop 模块实现, 本包不重复挂载:
//
//	GET/POST get_history_weapon, throw_weapon, buy_npc_goods, del_buy_npc_time,
//	buy_mingbi_goods, buy_mask_piece_2, buy_trader_goods, buy_prestige_goods,
//	get_prestige_goods, add_currency, add_npc_record, get_npc_list,
//	get_mask_list, refresh_mask_list, get_ckitems_list, ...
//
// 以下路由属于别的域或没有官方路由:
//
//	buy_huashan_goods       Python 独有, 官方 routes.php 没有该端点; 货架来自
//	                        mapRole 的 saleList, 无内容快照, 不伪造。
//	get_spend_info/{action} CommonController 的累充计划, 属于 activity/充值域
//	                        (activity 已接 SpendPlan 的领取接口), 本包不重复实现。
//	get_user_prestige       social 已实现。
//	get_qixi_record         social 已实现。
//	check_pay_sign          支付渠道校验, 本服无支付渠道。
//
// # 状态与幂等
//
// 所有计数器写在角色档 `_mapshop` 字段 (JSON 字符串), 与物品/非元宝货币在
// 同一次 roledata.Update 内落盘; 元宝 (账号级) 的真源是 wallet.Ledger。
// 元宝扣款的幂等键由"动作 + 游戏日 + 变更前计数"派生, 客户端重发同一请求会
// 命中钱包幂等键而不会二次扣款; 次数的上限判断在角色锁内完成。
// dataVer 由注入的 *dataver.Counter 递增。
//
// 商店类接口 (shop 模块) 的购买审计表不在这里重复; 本包没有独立 SQL 迁移,
// Migrations 返回 nil。
//
// # 已知差异 / 缺口 (均因官方数据或依赖域未随包归档)
//
//   - add_land_gift: 官方总数键在 2022-02-11 23:59:59 过期；此前单日一次且总额
//     7 次，过期后总数限制消失、独立的单日一次限制仍保留。本包按当前时间复现该语义。
//     type=1 的 hometreasure:homebw2 计数保存在 `_mapshop.land`, 员工忠诚度
//     (newSetPersonLoyal) 在官方也被注释掉。type=2 扣 50 元宝。
//   - check_can_play_boat: 官方 duanwu_conf.playtime 未归档, 活动时间闸门按
//     "常开"处理；7 天参与上限按 `_mapshop.boat.play_days` 判断。参与者天数只应由
//     update_boat_point 的新高分写入，remove_equinox_point 不累加（该上传端点尚未移植）。
//   - get_equinox_times / remove_equinox_point: 官方首次调用即 num=1、扣 100 元宝，
//     第二次拒绝；Python 私服首次免费，不采用。官方 Discoupon 键按日 23:59:59 过期，
//     本包按自然日重置。
//   - 科举: 官方 exam_conf (考试/放榜时段) 的 DB option 未归档, 使用官方源码注释里
//     的默认窗口: 乡试/省试周一至周五 00:00:03-23:59:59, 殿试周六周日
//     09:00:03-21:00:00; 省试放榜周六周日 09:00:03-21:00:00, 殿试放榜周一至周三
//     00:00:03-23:59:59。周 id 为周一日期。
//     殿试题目 id 取自 exam_conf.exam_con_id, 未归档, 固定为 1。
//     官方 flag/rank 由 ExamReward 定时脚本按当周排名写入 tbl_exam_reward
//     (省试取前 40%, 上限 400; 殿试按名次档位)。本包没有排名任务, 因此 upload
//     只写成绩, flag/rank 保持 SQL NULL 语义; 在排名任务落地前 check_whether_exam/2 会按官方
//     语义返回 errcode 4 "你本周省试没有通过"。辞官 7 天冷却、官职表
//     (tbl_exam_zhengji) 未移植。
//   - get_exam_point type=2 返回最近一次殿试记录; 官方取 state=1 的上一周 wid,
//     本包没有周结算任务, 因此不区分已结算周。
//   - get_dream_reward_skill: 官方读 tbl_dream_reward; 本服尚无梦境奖励写入方,
//     返回 `_mapshop.dream.skills` (默认空数组)。客户端按数组处理, 形状一致。
//   - get_seventh_reward: 官方祈福记录在 tbl_wish_record + Redis total_wish;
//     本包从 social 模块拥有的角色档 `_social.wishes` 汇总 (wish_type/wish_value),
//     奖励表用官方 WishConfig::$reward_conf 快照 (assets/wish_rewards.json)。
//     官方 receiveReward 只把 currency 入账, daoju/shuxing 交给客户端奖励层;
//     本包同样只入账 currency, 并把三类奖励原样返回。七夕活动时间闸门
//     (qixihuodong) 没有配置源, 按常开处理。open_mark 存在 `_mapshop.seventh`。
//     官方 receiveReward 在存在 currency 时因 $flag 未置 true 会先入账再返回"领取奖励失败"
//     且不置 open_mark，重试会重复入账。2026-12-22 产品确认不复现该缺陷：保留当前
//     Go 的成功入账、open_mark=Y 及重试幂等语义，此处是有意且明确的官方偏离。
//   - remove_config_point: 价格表照官方 setMeridianYbao。2020weekhztc 的活动配置
//     (activity_limit/normal_limit) 未归档, 使用默认上限 2; YuanbaoPlan 消费计划
//     未移植。未知 com_config 官方会落进未初始化的分支, 本包明确拒绝 (参数有误);
//     桥灯 LadderLantern 缺 quantity 也拒绝 (官方要求 quantity >= 1)。
//   - update_daily_point: 官方按 chunfen_conf 的 fz_limit=240 / ques_limit=10；
//     月卡玩家答题次数为 12 次，普通玩家 10 次，上限 msg 位于响应顶层。积分榜 Redis 未写，
//     只落角色档（客户端本接口只判 errcode）。type 非 0/1 返回 errcode 3。
//   - update_user_prestige: 官方读 Options prestige_<uid> 后写 Redis 声望榜;
//     本服声望余额在钱包 (prestige), 本包返回余额, 不写排行榜。
//   - extension_room: 官方写 tbl_map_room 并校验 hasMapTheUser; 本服没有地图房间表,
//     校验后把 attr/upload 记入 `_mapshop.rooms[mid]`, 扣银票 (yinpiao)。
//     官方信任客户端上报的 point, 本包保持同一契约; 另外按 fjId 拒绝重复,
//     避免重发导致重复扣款/重复房间。
//   - refresh_fuben_by_yuanbao: 价格表照 Group::$fuben_yuanbao_config
//     (fb41..fb50: 10/15/20/25/30 循环), 每日 5 次, 第 1 次免费。官方
//     removeYuanbaoByRefreshFuben 只回 remove_yuanbao/total_yuanbao, 本包同形。
//     没有副本状态表, 只记录重置次数 (与官方 Redis key 同语义)。
package mapshop
