// Package miscextra 实现官方客户端里散落在各面板、原先没有模块认领的那批接口。
//
// 官方 PHP 把这些 URL 分散在 BoardController / YuekaController /
// SectBuildController / SelfcreatedController / UserController /
// CommonController / ChallengeDungeonController; 兼容参考是
// fz_api/misc_extra.py (逐条读过客户端解密源码后的契约)。本模块把每个角色
// 自己的状态合并进角色档的 _miscextra, 不开新 SQL 表; 只有排行榜使用稳定种子行.
//
// # 路由与实现
//
// | endpoint | 官方 controller/method | 本模块实现 | 测试 | 差距 |
// |---|---|---|---|---|
// | POST /api/v5/get_board/{board_type} | BoardController::getBoardByType → MyBoard::getBoardByType | type 1/2/3/4/5/8/9; 服务端分页 (page, nums=10, total_page, total_nums); body.list/mine; 种子行 + 角色自己的实时行; type=4 按角色档 family.name 过滤; 5/8/9 不带 page 时整表下发 (客户端本地翻页) | TestGetBoard | 没有跨角色 Redis/DB 榜, 榜上只放稳定种子与本人; total_nums 是实际行数 (官方是固定 limit); type=4 按客户端口径=我的门派榜 (官方 4=阅历榜) |
// | POST /api/v5/get_rank_list_4 | BoardController::getAllBoard | data 是数组, 依次 1/4/2/3 四张榜 (高手/我的门派/财富/名人堂), 第二张标题随角色门派 | TestRankList4 | 同上; 没有邮箱绑定拦截 |
// | GET /api/v5/get_rank_list_2 | BoardController::getDefaultBoard → JHLeaderboard::getLeaderBoards | 复用 get_rank_list_4 的四页签榜对象 (1/4/2/3), type 换回旧榜的 total_board/menpai_board, data 是数组; GET 与 POST 都挂 | TestRankTabs | 官方旧榜没有 page/total_page/nums, 本服保留这些元数据供同一套榜对象使用 |
// | POST /api/v5/get_rank_list_3 | BoardController::getBoardByPage → NewBoard::getLeaderBoards | 要求 page/row/total, 缺失或 row/total<=0 回 errcode 2 "参数错误"; 总榜 type=total_board, 按 row 条/页且最多 total 条, 其余三榜第 1 页 10 条; 越界页夹到末页 | TestRankTabs | 不复刻官方 Redis 缓存与注册时间排序; 其余三榜不吃 row/total (官方也只分页总榜) |
// | GET /api/v5/get_user_designation | BoardController::getUserDesignation | data.exam{guanzhi,zhengji,is_normal} 读角色档 officialType/officialAchievement; data.jiaren.is_list / data.gongzi.is_list 按官方未上榜口径 1/0; GET 与 POST 都挂 | TestUserDesignation | 没有佳人榜/公子榜分数, 不伪造上榜; 不判定官职罢免 |
// | POST /api/v5/get_micro_all_board | MicroBoardController::getAllBoardFromMicroServer | 官方转发微服务; 本服复用同一份榜内容, 4 张榜, page 作用于每张榜 (GET 与 POST 都挂) | TestMicroBoards | 没有外部微服务, 因此没有跨服真实角色池 |
// | POST /api/v5/get_micro_single_board/{board_type} | MicroBoardController::getBoardByTypeFromMicroServer | 与 get_board 相同的单榜对象; board_type 走路径, page 缺省 1 (GET 与 POST 都挂) | TestMicroBoards | 同上; 不校验微服务签名 |
// | POST/GET /api/v5/check_email_white | 无官方 PHP (Python-only 客户端测试号绑定) | 白名单在 _miscextra.emailAuth; 未登记邮箱 auth=0 (安全默认拒绝); email 大小写归一 | TestCheckEmailWhite | 没有后台维护白名单的接口 |
// | POST /api/v5/exchange_yashi_welfare_reward | YuekaController::exchangeYashiWelfareReward | type=1 只能换配置里的残页 (Monthlycardysgift 真实 goodsId/价格); type=2 固定凝神丹 5 额度; 额度上限 1000; 提供 trans_id 时幂等回放; 发货失败回滚额度 | TestExchangeYashi | 客户端没有发放接口, 首次按上限 1000 给初始额度; 只内置 3 条代表性官方残页, 其余 id 按"该福利不存在"失败 |
// | POST /api/v5/join_family | SectBuildController::joinFamily | 校验 family.lua 的 30 门派 (排除 youxia/seclusion); 写角色档 family.name (唯一权威) 与 _miscextra.sect.familyId; 重复加入同门派幂等 | TestJoinFamilyAndSectShop | 不清师门指点邮件、不写 tbl_next_role/外部武学升级器 |
// | POST /api/v5/get_sect_supportShop | SectBuildController::getSectSupportShop → SectBuilding::getSectSupportShop | 必须已加入请求的门派; 按易物堂 building 116 等级取官方 barterShelfConfig 货架; 名称/消耗/收益来自 barterCommodityConfig; classlevel 门槛按功绩门槛表; 返回 exchangeLimit/exchangeTimes/list{id,state,titleText,contentText,unlockText} | TestJoinFamilyAndSectShop | 没有建设档时按 1 级货架 (官方要求已建成); 只识别 classlevel/buildinglevel, unionleave/factionstate 一律按未解锁 |
// | POST /api/v5/buy_sect_supportGoods | SectBuildController::buySectSupportGoods → SectBuilding::buySectSupportGoods | 同一份货架/条目; 逐条预检钱包余额→扣款→发放 renown/donate; 返回 gainList/costList/currencies/msg; 每日次数来自官方 purchaseCount, 跨天 05:00 重置; 用尽后重放被拒 | TestJoinFamilyAndSectShop, TestSectShopInsufficient | 背包上限/邮件转存未实现; 收益只处理官方 switch 的 renown/donate |
// | POST /api/v5/pvp_roleData_verify | SelfcreatedController::verifySelfCreateSkill → SelfCreatedwx::verifySelfCreateSkill | roleDatas/roleAttrData 必须是对象; selfCreatedSkillData 每项必须有 id/templateId; 结构不合法回 errcode 2 "请公平公正的参与游戏"; 快照存 _miscextra.pvp; 成功 data.verify=1 | TestPVPVerify | 没有 tbl_selfcreate_info, 不做数值作弊阈值判定 (原版阈值不在客户端/公开资料); 只做结构校验并留快照 |
// | POST /api/v5/report_gain_log | UserController::reportGainLog | log_data 数组 (最多 200 条/次) 真落 _miscextra.gainLogs, 保留最近 2000 条; 提供 key/logId 或 trans_id 时幂等; 空数据回 errcode 1 (让客户端保留本地日志) | TestGainLogs | 官方写 tbl_gain_log, 本服写角色档; 不做后台查询接口 |
// | GET /api/v5/check_user_gain_log | UserController::checkUserGainLog | 按 _miscextra.inherit.hasGainLog 作答, 默认 1 ⇒ errcode=1 (不白送继承奖励); 显式置 0 ⇒ errcode=0, data.hasGain=0 | TestGainLogs | 不查真实 wxtranstwxplus 道具获得记录 (本服没有对应流水) |
// | GET /api/v5/get_recharge_benefits_info | CommonController::getRechargeBenefitsInfo → RechargeBenefits::getRechargeBenefitsInfo | 官方 DailyPay{Gift,Goods,Config} 的 giftList/goodsList/rewardList; state 0/1/2 由 _miscextra.recharge.totalRecharge 与已领档位计算; totalRecharge 来自角色状态 | TestRechargeBenefits | 没有真实充值通道, totalRecharge 只能由后台/测试写入 |
// | POST /api/v5/get_recharge_benefits_reward | CommonController::getRechargeBenefitsReward → RechargeBenefits::getRechargeBenefitsReward | 校验档位/额度/未领; 按礼包 type=1 全给、type=2 确定性抽签; 真发物品; 每档只领一次; dataVer 递增 | TestRechargeBenefits | 背包满不转邮件 (isEmail 只影响 msg); 随机礼包用确定性抽签而非 Redis Lottery |
// | GET /api/v5/get_challengemap_task_info/{activity_id} | ChallengeDungeonController::getChallengeMapTaskInfo → ChallengeMapTask::getChallengeMapTaskInfo | 官方 challengetaskHD 活动窗口 + PZ 任务 + TJ 条件; 通关次数读 challengemap 模块的 _challengemap.finished (同一份数据); 返回 act_name/detail_time/detail_desc/task_list{task_id,state,reward}/map_list{map_id,times} | TestChallengeMapTasks | 没有 Count/Redis 口径的独立活动计数; 读不到进度就是 0 (真实状态) |
// | POST /api/v5/get_challengemap_task_reward | ChallengeDungeonController::getChallengeMapTaskReward → ChallengeMapTask::getChallengeMapTaskReward | 领取所有 state==1 任务, 奖励按 goods 键合并; 真发物品; 写 taskUpdateList; 任务只领一次; dataVer 递增 | TestChallengeMapTasks | 背包满不转邮件; 少数奖励 goods 键在 shoplist 中查不到 itemId 时按"商品不存在"失败 (不伪造发货) |
// | POST /api/v5/get_merchant_event_info | CommonController::getMerchantEventInfo | 只认官方两个活动: canyechoicemarket → ["fb221","fb221_25"] (钱包 canyechoice>0 时 hongDianState=true); martialexchange → ["fb221","fb221_31"] (false); 其它 activity 回 errcode 1 | TestMerchantEventInfo | 没有其它活动的点位映射 (官方 PHP 也没有, 客户端拿不到) |
//
// # 状态
//
// 全部在角色档 _miscextra (version=1):
//
//	emailAuth  白名单邮箱 → auth 等级
//	yashi      point/expiredTime/initialized/claims (trans_id → 原样应答)
//	sect       familyId/exchangeDay/exchangeTimesToday/exchangeTimes/limit
//	recharge   totalRecharge/claims (档位 → 领取时间)
//	challenge  claims (task id → 1)
//	inherit    hasGainLog (nil 视为 1)
//	gainLogs   最近 2000 条收益日志; gainKeys/gainSeen 是幂等键窗口
//	pvp        最近一次 roleDatas 快照
//
// get_rank_list_2 / get_rank_list_3 / 微服务榜接口不写状态, 复用 boards.json
// 的稳定种子与角色自己的实时行; get_user_designation 只读角色档
// officialType/officialAchievement (与 miscsystems 同一份镜像)。
//
// # 配表来源
//
// assets/families.json 来自 family/family.lua 的 30 门派; assets/barter.json 来自
// 官方 barterShelfConfig/barterCommodityConfig; assets/yashi_gifts.json 是
// Monthlycardysgift 的代表性子集 (3 条, 够覆盖兑换上限/重复/未知 id 三条路径);
// assets/recharge.json 是 DailyPay 三表; assets/challenge_tasks.json 是
// challengetask{HD,PZ,TJ}; assets/boards.json 是稳定榜种子 + 官方 kongfuDesc 评价表;
// assets/goods_map.json 只保存上述奖励引用到的 shoplist 键 → itemId。
//
// # 已知缺口 (不伪造成功)
//
//   - 排行榜没有真实全服角色池; 只展示稳定种子行和本人, 不把样例当真实玩家。
//   - get_rank_list_2/3 复用当前榜对象; 官方旧榜没有分页元数据, 本服保留
//     page/total_page/nums, 避免同一份榜出现两套互相漂移的行生成逻辑。
//   - 微服务榜不连接外部微服务; 用本服榜内容作答, 不返回跨服真实玩家。
//   - 佳人榜/公子榜没有真实积分; get_user_designation 按未上榜回 is_list=1/0。
//   - pvp 不做数值作弊判定; 服务端阈值不可得, 结构不合法才回 errcode 2。
//   - check_user_gain_log 用状态开关而不是真实道具获得流水; 默认拒绝。
//   - 累充没有支付通道; totalRecharge 必须由上层写入, 本模块不假装充值。
//   - 挑战地图任务只读 challengemap 的 finished; 没有独立活动计数。
//   - 易物堂只处理 renown/donate 收益和 建筑门槛; 背包上限/邮件转存未实现。
//   - 发货前会校验 goods 键在 shoplist 中有 itemId; 查不到就按官方
//     "商品不存在" 失败, 不拿客户端不认识的键冒充奖励。
package miscextra
