// Package groupfight 实现分组对抗 (群英会) 的 11 条官方接口。
//
// 官方实现: controller/GroupFightController.class.php +
// modules/Fight/{Fight,FightShop,Reward,Config}.php +
// modules/Fight/Group/{User,Room,Segment}.php + modules/Fight/Stat/
// {CountFight,CrontabJiuling,Jiuling,Buffer,GoldTime}.php。
// 官方把玩家本轮数据放在 Redis hash Module:GroupFight:Users:<uid>, 房间、
// 段位集合、房间排行榜、酒令与奖励缓存放在其它 Redis key, 结算时写 admin 库
// 的 tbl_group_room_info / tbl_group_user_info / tbl_reward_*。
//
// 本服映射:
//   - 玩家本轮数据 (积分/酒筹/连胜/房间号/奖励选择/晋级票) 全部落在角色档
//     字段 _groupfight, 与物品/货币写在同一个存档里;
//   - 房间、同周期成员、当前酒令和待发通知存入 SQLite, 重启后继续使用;
//     排行和段位统计在查询时计算, 段位奖励候选缓存在内存;
//   - 元宝扣费走 economy (钱包账本 + 角色档投影), 结算奖励直接发到角色物品栏;
//   - 奖励周期没有 admin 库的 tbl_reward_session, 用固定锚点推导两日一结算、
//     结算点 05:00、结算后 4 小时再开战;
//   - 配表没有 tbl_group_conf 导数据, 按 Config.php 注释的结构固化了甲子/
//     乙丑两段, 并把真正实现的酒令 id 填进 gpBuff;
//   - 响应里的数字字段归一为 JSON 数字 (官方 Redis hGetAll 返回字符串),
//     uid/room_id 保持字符串。
//
// 逐端点复核:
//
//	端点 | 官方 controller/method | 本实现规则 | 测试 | 缺口
//
//	POST /api/v5/fight_process
//	  GroupFightController::fightProcess
//	  → Fight::beginFight / reportFightResult / User::win / User::lose
//	  startFight: 自己或对手已晋级、00:00-09:00 休战、对手未参赛、同一对手
//	  3 分钟内重复挑战均 errcode 1; off_line 为真时返回对手静态属性
//	  (白名单字段 + buffer)。uploadFight: ret 只接受 win/lose; 胜方 +100 分
//	  (黄金时间 ×1.5)、按对手酒筹/兽首尊/酒令夺取 1 酒筹, 处理 3/6 连胜
//	  奖励与六连胜晋级资格; 负方 +5 分、对手 +10 分、连胜清零。60 秒内相同
//	  (对手, 结果) 上传视为响应丢失重放, 原样返回上次结果且不改档。
//	  TestFightProcessWinLoseReplay, TestPromotionBySixWins,
//	  TestCronSettlementIdempotent
//	  对手必须是当前同房间的另一位角色, 在线与离线请求同样校验。两个角色档、
//	  60 秒内的结果重放记录和两位角色的战报在同一 SQLite 事务提交。
//
//	GET /api/v5/join_room
//	  GroupFightController::joinRoom → Fight::initUserData / join / getRoomData
//	  首次参赛写入静态属性并标记 joined; 已有房间直接返回; 否则加入本段位
//	  当前临时房间, 满 7 人封房并开新房间。返回 room/members/user/count_time/
//	  seg_info (段位名、本段人数占比、胜率、最长连胜、下一段位); count_time
//	  与官方一样是 "YYYY-MM-DD HH:MM:SS" 的结算时间字符串。
//	  TestJoinRoomAndBoard, TestPromotionBySixWins
//	  内部按账号和角色号定位存档。房间内重复的角色号分配持久化数字别名,
//	  members、uid、winner_uid 和 opp_userid 使用同一房间编号。满员时给
//	  所有成员生成通知。
//	  容貌/官职/门派/经脉天赋取角色档现有字段, 缺省 25/N/无门派/空列表。
//
//	GET /api/v5/get_roomsort
//	  GroupFightController::getFightBoard → Fight::getBoard / Room::updateRoomBoard
//	  按房间成员当前 jiuchou*100 + points 实时排序 (官方 wins 字段从未写入,
//	  所以没有胜场分), 取前 10; 每项附 sort、buffer 剩余秒数与角色名/等级;
//	  无房间时返回 {room:[], userlist:[]}。
//	  TestJoinRoomAndBoard, TestBuyBuff
//	  官方先写 Redis 排行榜再读取, 本服读取时即时计算, 读取即最新。
//
//	POST /api/v5/buy_buff
//	  GroupFightController::buyBuff → FightShop::checkBuffExist / buyBuff
//	  buff_id 必填; 已晋级、已拥有同一效果、配置不存在、元宝不足分别 errcode 1;
//	  扣元宝后写入效果: wine_item01 持续 8 小时, wine_item02 记录剩余场次。
//	  TestBuyBuff
//	  官方把购买流水写 tbl_log; 本服元宝流水由钱包账本记录。扣款与写效果
//	  跨 economy/roledata 两套账, 失败时可能已扣款 (与官方 try/catch 行为一致)。
//
//	POST /api/v5/point_exchange
//	  GroupFightController::pointExchange → FightShop::buyGoodsByPoints
//	  先校验每日兑换上限, 再校验积分, 扣积分并返回 spend_point/curr_point/
//	  left_times。商品配置: jingmai103 (1000 分/10 次)、jingmai104 (100 分/3 次)。
//	  TestPointExchange
//	  官方只扣积分并记兑换次数, 不直接发道具; 本服保持同样行为 (道具交付不在
//	  本切片)。官方 hIncrBy 返回 0 时误判失败, 本服按正常扣分处理。
//
//	GET /api/v5/get_exshop_info
//	  GroupFightController::getPointGoodsInfo → FightShop::getPointGoodsInfo
//	  返回 my_points 与每个商品的剩余次数/价格。
//	  TestPointExchange
//	  官方 my_points 是 Redis 字符串, 本服归一为 JSON 数字。
//
//	GET /api/v5/get_group_reward_list
//	  GroupFightController::getRewardList → Reward::getRewardList
//	  甲子段 (static=1) 返回段位绑定的 norReward/headReward; 乙丑段
//	  (static=0) 返回段位缓存 (6 小时 TTL, is_lock=0) 或玩家刷新后的选择
//	  (left_time=null, is_lock=1); 段位超界按官方 filterSid 取模。
//	  TestRewardListAndRefresh, TestCronSettlementIdempotent
//	  官方随机装备来自 tbl_group_conf 的 norReward/headReward 列表, 本服配表
//	  固化同样的 id; 随机源可注入以便测试。
//
//	POST /api/v5/refresh_group_reward
//	  GroupFightController::refreshRewardList → Reward::refreshReward
//	  type 只接受 norReward/headReward; 静态段位不可刷新、已晋级不可刷新、
//	  元宝不足; 扣 50/100 元宝后从该段位奖励池随机一件装备写入玩家选择。
//	  TestRewardListAndRefresh
//	  官方写 tbl_log; 本服元宝流水由钱包账本记录。刷新与扣款不是同一事务。
//
//	GET /api/v5/choose_promotion
//	  GroupFightController::choosePromotion → User::getPromotion
//	  没有晋级票、或房间已有直接晋级者时 errcode 1; 成功时置
//	  has_first_promotion=1、房间 has_first_winner=1/winner_uid、清票, data 为
//	  官方字符串 "晋级成功"。
//	  TestPromotionBySixWins
//	  房间赢家和角色晋级同一个事务保存; 第 6 场全胜且打遍同房间的对手时授票。
//
//	GET /api/v5/cron_add_jiubuff
//	  GroupFightController::addJiulingEffect → CrontabJiuling::runCrontabJiuling
//	  开战窗口内按段位房间酒令触发 20/22/23/25/27: 官职/全体加酒筹、
//	  全体 +100 分、4-7 名 +200 分 +1 酒筹、容貌 >30 +1 酒筹; 每日积分上限
//	  3000 同样生效。同一周期同一 2 小时时段只触发一次。
//	  TestCronJiulingIdempotent
//	  官方 cron 的时间判断写错 (`strtotime($begin && $now < $end)`), 且没有
//	  幂等保护; 本服按注释意图限定在开战窗口并按时段去重。官方遍历段位集合,
//	  本服只遍历当前房间成员。接口无鉴权 (官方也没有), 生产应只在内网暴露。
//
//	GET /api/v5/cron_gen_group_reward
//	  GroupFightController::countGroupFightReward → CountFight::run
//	  按房间排行榜结算: 有直接晋级者取前 2, 否则前 3; 主场胜场 ≥3 或房间
//	  winner 晋级, 其余给参与奖 canyujiang; 晋级者发 norReward (第 1 名且未
//	  用直接晋级票时再加 headReward), 并升一段 (最高段位不再升)。结算后清空
//	  房间/排行/段位集合/段位奖励缓存与玩家本轮数据, 保留段位与未过期 buff。
//	  每个角色每个周期只判定一次; 房间清空后重复调用返回 "没有房间信息"。
//	  TestCronSettlementIdempotent
//	  官方写 tbl_reward_base/tbl_reward_detail/tbl_group_room_info/
//	  tbl_group_user_info 并生成订单。SQLite 将角色物品、结算标记与关房一起提交。
//	  单机部署在处理新一轮请求前补结算已结束的房间。手动触发也按房间到期时间判断。
//
// The local notification sink runs after the room or result commit. Join, board,
// and successful result requests retry pending notices for affected rooms and the
// caller. Failures are logged and their latest error is recorded. If the process
// stops after the sink writes but before SQLite acknowledges delivery, the sink
// receives the same key again and must treat it as idempotent.
//
// Single-player starts return the saved opponent snapshot. Live PvP transport,
// purchase logs, global group ranking, and admin settlement reports remain open.
// The official static-user route was commented out. The promotion test route is absent.
package groupfight
