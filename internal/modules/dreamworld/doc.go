// Package dreamworld 实现官方「梦境闯荡 / 南柯一梦」域的 16 条接口。
//
// 官方实现: controller/DreamController.class.php +
// modules/Dream/{DreamRole,DreamShop,NewDreamReward}.php。
// 官方把进行中的梦境人物放 tbl_dream_role、天赋事件放 tbl_dream_record、
// 摘梦阁每期兑换次数放 Redis; 本模块按需求把这些角色本地状态合并进角色档
// 的 _dreamworld 命名空间, 与梦境币 (dreamCoins) / 梦内呓语 (dreamYiYu)
// 在同一次 roledata.Update 内落盘。货币是官方 CurrencyFactory 的 userid
// 绑定币种 (钱包币种表已登记), 因此走角色档货币字段, 不走账号级 yuanbao。
//
// 官方路由 (routes.php:1345-1398, 与 internal/officialapi/routes_gen.go 一致):
//
//	GET  /api/v5/get_dream_goods
//	POST /api/v5/buy_dream_goods
//	POST /api/v5/dream_floor_complete
//	POST /api/v5/dreamworld_complete
//	GET  /api/v5/get_dream_role
//	POST /api/v5/upload_dream_role
//	POST /api/v5/upload_fond_dream_role
//	GET  /api/v5/get_event_record
//	POST /api/v5/upload_event_record
//	POST /api/v5/fond_dream_floor_complete
//	POST /api/v5/fond_dreamworld_complete
//	POST /api/v5/get_fond_dream_reward
//	POST /api/v5/get_web_reward
//	POST /api/v5/dream_world_log
//	POST /api/v5/dream_world_reward
//	GET  /api/v5/get_fond_dream_role
//	POST /api/v5/settle_overdue_dream
//	POST /api/v5/settle_overdue_fond_dream
//	POST /api/v5/test_dream_treasurebox   (仅测试块, 生产门禁)
//
// get_fond_dream_role / settle_overdue_dream / settle_overdue_fond_dream 读写
// 本模块的 _dreamworld.dream/fond, 因此由本模块注册 (此前 homeland/miscsystems
// 的占位实现读不到这份状态, 恒回 errcode 2)。
// 仍由其它模块负责、本模块不注册: delete_fond_dream_role /
// submit_event_record / get_dream_reward_skill / get_other_skills /
// study_other_skill。
//
// # 逐端点复核
//
//	端点 | 官方 controller/method | 本实现规则 | 测试 | 缺口
//
//	GET /api/v5/get_dream_goods
//	  DreamController::getDreamGoods → DreamShop::getDreamGoodsInfo
//	  period 按每周一递增; expired_time 返剩余秒数; 每件商品 count 按官方
//	  getGoodCount (stage=本期 limit1, total=跨期 limit2) 计算; state 0 可兑 /
//	  1 售罄 / 2 门派不符; dreamYiYu 读角色档。
//	  TestGoodsListAndBuy
//	  客户端表 dreamzhaimengge.lua 的 361 件商品全部返回; 官方按后台
//	  zhaiMengGeShop.json 的 goodsListId 分周只上一组, 该表不在仓库。
//	  `con` 解锁条件未建模 (无 tbl_unlock_event 账), 只按 menpai 判 state 2。
//
//	POST /api/v5/buy_dream_goods
//	  DreamController::buyDreamGoods → DreamShop::buyDreamGoods
//	  校验 onlyId/period/库存/门派/武学归属; 扣 dreamYiYu, 累加本期/累计次数,
//	  type 2 记已拥有武学; 成功回 {dreamYiYu,cost,number,onlyId,count}。
//	  period 不符回 errcode 2 (客户端据此重拉列表); 余额不足/售罄/无资格回 1。
//	  TestGoodsListAndBuy
//	  官方武学兑换写 tbl_dream_reward 并检查 tbl_unlock_event; 本模块把
//	  "已拥有"记在 _dreamworld.owned_skills。官方无重试保护; 本模块额外接受
//	  可选 trans_id 做兑换幂等。
//
//	POST /api/v5/dream_floor_complete
//	  DreamController::UpdateRewardFs → DreamRole::submitEventRecords + AddFloorTimes
//	  先按 CFloor 结算待处理天赋事件 (扣 dreamCoins), 再上传存档、floortimes+1,
//	  回 {roleAttr:[], eventsInfo, addPijuan}。新 run 的 floortimes/maxFloor
//	  从 1 起算 (官方 tbl_dream_role 初始即授权第 1 层); 真实客户端进入第 2 层
//	  才首次上报 (cFloor=2, eFloor=1), 因此 floortimes 需从 1 起算才能通过
//	  settlement 的 CheckFloorRole(eFloor)。同一 run 同一楼层重复提交回放旧应答
//	  但不重复扣币/加次数，并仍保存本次上传的最新 roleAttr。每个新梦境由
//	  upload_dream_role 开新 run。
//	  TestFloorCompleteReplay, TestRealClientFloorProgression, TestFloorReplayPersistsLatestAttr
//	  官方每调一次都 floortimes+1 (重试会灌水); 本模块按需求做幂等。官方
//	  addPijuan 读后台 dream_pijuan_config, 该表不在仓库; 按官方常量 200/40=5
//	  推导"每层 5*(1+floor/20)" (与 fz_api/dream_world.py 一致)。
//
//	POST /api/v5/dreamworld_complete
//	  DreamController::settlementDream → DreamRole::SettlementDreamRecord
//	  要求 roleAttr+rewardParams; 只认 dreamWorld.eFloor, 校验 floortimes/
//	  授权最高层, 否则 errcode -2 并废弃本次梦境 (eFloor 超过 40 同样在
//	  Update 内清档后回 -2)。成功后按楼层配表经验 + 已解锁
//	  "天随人愿"文案里的额外梦内呓语发奖 (每日上限 300), 回 {eventsInfo,reward},
//	  清空梦境并把 wakingPoint/maxFloor 同步到角色档。
//	  同一 roleAttr+rewardParams 的重复请求回 errcode=1「梦境角色信息重复上传」
//	  （客户端幂等分支，不回放 reward，避免重复弹结算/加经验）。G7-452。
//	  TestSettlementOnceAndReplay
//	  官方奖励组来自后台 dream_reward_floor/dream_reward_roles, 不在仓库;
//	  本模块用客户端 dreamfloorexp.lua + dreamtfskill.lua 的真实内容。
//	  官方结算另发礼券/daily_point/醒梦积分, 依赖外部模块, 未实现。
//
//	GET /api/v5/get_dream_role
//	  DreamController::getDreamRole → DreamRole::getRoleAttr
//	  data 直接是梦境人物整表; 没有进行中的梦境或更新时间超过 3 天回 errcode 2
//	  (客户端据此开新梦), 过期记录同时清掉。
//	  TestDreamRoleRoundTrip
//	  官方按 tbl_dream_role.update_time 判过期; 本模块对应 Dream.UpdatedAt。
//
//	POST /api/v5/upload_dream_role
//	  DreamController::uploadDreamRole → DreamRole::insertRoleInfo/updateRoleAttr
//	  roleAttr 必须是对象; 无进行中梦境时开启新 run (floortimes 清零、天赋账
//	  重置、待结算事件清空) 并回 addPijuan, 否则只更新存档。
//	  TestDreamRoleRoundTrip, TestFloorCompleteReplay
//	  官方 checkRoleAttr 是死代码 (只注释掉的 luck 上限, 恒返回 false), 本模块
//	  不做属性清洗。官方入梦钩子只回 addPijuan; 本模块同样只回该字段。
//
//	POST /api/v5/upload_fond_dream_role
//	  DreamController::uploadFondDreamRole → DreamRole::insertRoleInfo(...,2)
//	  校验 roleAttr; 本周期已领最终奖励 (status 4 且 CreatedAt 在本周) 回
//	  errcode 3 "你近日才观摩过一局棋..."; 否则新开/更新南柯棋局。
//	  TestFondVariants
//	  南柯没有 3 天过期: activeFond 只看 status 0, 跨周棋局由
//	  settle_overdue_fond_dream 回收。
//
//	GET /api/v5/get_event_record
//	  DreamController::getRecordEvents → DreamRole::getEventRecords
//	  回待结算天赋事件数组 + point=dreamCoins 余额-待结算花费。
//	  TestSettlementOnceAndReplay, TestEventUploadInsufficient
//	  官方 point 读 CurrencyFactory; 本模块读角色档同名字段。
//
//	POST /api/v5/upload_event_record
//	  DreamController::upRecordEvents → DreamRole::upEventRecords
//	  解析 params[] (type/id/count/currency/cost), 校验总花费不超过可用梦境币,
//	  追加待结算事件; 满额回 "梦境币不足"。真正扣币在楼层/梦境结算。
//	  TestEventUploadInsufficient
//	  官方每次上传都插一行; 本模块不做重试去重 (客户端只认 errcode 0)。
//
//	POST /api/v5/fond_dream_floor_complete
//	  DreamController::UpdateRewardFondFs → DreamRole::AddFloorTimes(...,2)
//	  校验进行中棋局; 上传存档、floortimes+1; 同 run 同层重复回放;
//	  只回 {roleAttr:[]} (客户端只读 errcode / errcode 2 的 roleAttr)。
//	  TestFondVariants
//	  官方同样不结算事件、不返 addPijuan; 本模块保持一致。
//
//	POST /api/v5/fond_dreamworld_complete
//	  DreamController::settlementFondDream → DreamRole::SettlementFondDreamRecord
//	  用独立 fond floortimes/eFloor 校验; 按 nanke/dreamworld/dreamfloorexp.lua
//	  的 type(chessType) + 层给经验; 最终层 (type 1 = 5 层, type 2 = 8 层,
//	  见官方 settleOverdueFondDream 注释) 把 status 置 4; 官方结算在回包前
//	  unset is_final, 本模块保持一致。重复请求回 errcode=1（同梦境，G7-452）;
//	  绝不更新醒梦 wakingPoint。
//	  TestFondVariants
//	  官方最终奖励另发七夕礼券 (sendZnqJfPoint), 未实现; 官方后台
//	  fond_dream_reward_floor 配置不在仓库, 用客户端南柯经验表 + 官方层数。
//	  get_fond_dream_reward 的 net_attrTab 走官方 addDreamCoins(type 2),
//	  不套用梦境币/梦内呓语的每日上限。
//
//	POST /api/v5/get_fond_dream_reward
//	  DreamController::getFondDreamReward → NewDreamReward::getDream* (type 2)
//	  与 get_web_reward 同参数同内容表: rewardType 1/2/3 按 Rewards.lua 展开,
//	  4 为武学奖励; 回 {item1,item2,net_attrTab,loc_attrTab,skillTab}。
//	  TestWebRewardIdempotent
//	  官方 dream_reward_roles 概率组不在仓库, 按 rewardId 命中 Rewards.lua
//	  展开 (客户端 79 个 arg2 全部命中该表), 不伪造概率。
//
//	POST /api/v5/get_web_reward
//	  DreamController::getDreamReward → NewDreamReward::getDreamReward/Appoint/
//	  Oneint/Wxment
//	  同上; rewardType 必须存在且为 1..4 (否则 errcode 1 参数错误);
//	  属性 7/10 进 net_attrTab 并真正入账 (每日上限 5500/300),
//	  其余属性进 loc_attrTab 由客户端加到角色上。可选 trans_id 重放同一应答。
//	  TestWebRewardIdempotent, TestRewardTypeValidationAndFloorClamp
//	  rewardType 2 (指定楼层) 官方读 dream_reward_floor 并 updateRoleStatus;
//	  本模块用该层配表经验作为内容 (超出最高层时按官方 getDreamAppoint 取最后
//	  一层配置), 不改梦境状态。rewardType 4 的官方 dream_reward_wxrule
//	  门派-楼层权重表不在仓库, 改为把 roleAttr.skills 中已学武学 +1 品级
//	  (客户端 skillType 30), 缺失时回退到角色档技能 (文档缺口)。
//
//	POST /api/v5/dream_world_log
//	  DreamController::dreamWorldLog → DreamReward::addRewardData
//	  官方请求体本身就是奖励数组 (不是 {params:[...]}); 每项按 type/id/
//	  conditionType/conditionValue/attrRewards/itemRewards 写入
//	  tbl_dream_record, 只回 errcode 0。空数组/非数组回 errcode 1。
//	  TestDreamRewardLogStoresRows
//	  官方是独立表; 本模块按角色写进 _dreamworld.logs (上限 500 条, 超出
//	  淘汰最旧), 不把官方表结构引入角色档。
//
//	POST /api/v5/dream_world_reward
//	  DreamController::dreamWorldReward → DreamReward::receiveDreamReward
//	  attrs 是 {币种:数量} (Reward::dealCurrencyReward 入账), skills 是武学
//	  奖励键。官方按 Redis dream:reward:count<uid> 限制每日 2 次, 月卡 3 次;
//	  超限回 errcode 1 "今日奖励次数已达到上限"; 成功回 reward_data=实际入账。
//	  TestDreamRewardDailyLimitAndCurrency, TestDreamRewardYuekaAllowsThree,
//	  TestDreamRewardYuekaPrivilegeAllowsThree
//	  月卡判定读商城特权账 _shop.privilege.yueka_expired_time (与 login/
//	  festival 同源), 并兼容旧档 YES/到期时间戳; 过期月卡不享 3 次。
//	  官方 Redis 计数在 23:59:59 过期; 本模块用 _dreamworld.reward_times
//	  按本地日重置。attrs 为空或币种写入失败回 errcode 1 "奖励领取失败"。
//
//	POST /api/v5/test_dream_treasurebox
//	  DreamController::testDreamTreasureBox → NewDreamReward::TestsetDreamTreasureBox
//	  官方读后台 dream_reward_config/dream_reward_roles 的宝箱掉落组; 两张表
//	  不在仓库。本实现按客户端 Rewards.lua 展开 rewardId, 每次尝试回
//	  {rewardId:[0,1,展开桶]}; 非生产环境放行, 生产环境只有 uuid 含
//	  "fzjhtest" 的测试账号可用 (与官方 routes.php 测试块同条件)。
//	  TestTreasureBoxGateAndShape, TestTreasureBoxProductionGate
//	  rewardId 不在 Rewards.lua 时回 errcode 1 "没有数据"; times 限制 1..100。
//	  官方掉落概率/嵌套奖励组未建模, 明确不伪造概率。
//
// # 状态
//
// 角色档 "_dreamworld" (版本 1):
//
//	period        最近一次刷新的商店期数
//	goods         onlyId → {total, stage, period} (官方 Redis stage/total 键)
//	dream         {attr, run, floor_times, max_floor, updated_at, records, replay}
//	fond          {attr, run, floor_times, max_floor, updated_at, created_at,
//	               final_at, status, records, replay}
//	pending       待结算天赋事件 [{type,id,count,currency,cost,at}]
//	talents       天赋 id → 次数 ("天随人愿"结算加成依据)
//	claims        领奖/兑换 trans_id 回放 {at,payload}
//	settlements   结算签名回放 {at,payload}
//	daily         {day, dream_coins, dream_yiyu} 官方 addDreamCoins 每日上限
//	owned_skills  已兑换武学 id → 1 (官方 tbl_dream_reward 等价)
//	waking_point / max_floor  醒梦进度 (结算时同步角色档 wakingPoint/maxFloor)
//	logs          dream_world_log 的奖励流水 (官方 tbl_dream_record)
//	reward_times  {day,count} dream_world_reward 当日次数 (官方 Redis 计数)
//	skill_rewards dream_world_reward 上报的武学奖励键 → 次数
//
// 最后两个顶层字段是给 festival 醒梦堂的集成镜像 (festival/handlers_spend.go
// 先读角色档 wakingPoint/maxFloor), 不属于梦境存档本体。
//
// # 幂等与账务
//
//   - 楼层结算按 (run,floor) 回放; 新梦境由 upload_dream_role 开 run。
//   - 梦境/南柯结算按 (run, floor, roleAttr, rewardParams) 去重：重复签名回
//     errcode=1「梦境角色信息重复上传」（不返回 reward）；P7 另记：官方后台
//     dream_reward_roles/dream_reward_floor 不提供基础梦内呓语/梦境币产出，
//     G7-322/G7-451 保持缺口待产品决策，未自造数值。
//   - get_web_reward / get_fond_dream_reward / buy_dream_goods 接受可选 trans_id,
//     同 trans_id 回放原应答; 官方客户端不发 trans_id, 正常请求按一次事件处理。
//   - 奖励里的 net_attrTab 7/10 通过角色档货币真正入账, 受官方每日上限约束;
//     item1/item2 只回给客户端 (官方也不写服务端背包, 客户端/地图负责发物品)。
//   - dream_world_log 按上报数组追加; dream_world_reward 按本地日限次,
//     不做 trans_id 去重 (官方客户端不发), 超限/空 attrs 均不落账。
//   - 每个成功应答都带进程级单调 dataVer (dataver.Counter); 例外是
//     get_dream_role / get_fond_dream_role: data 本身就是梦境人物整表,
//     客户端会原样保存并回传, 注入 dataVer 会污染 roleAttr 并使结算签名漂移。
//   - upload_event_record 在没有进行中梦境时按官方 getEventInfo(rid 为空)
//     语义不落待结算事件、不占余额; 每日发放额度只在 AddCurrency 成功后记账。
//
// # 与官方/Python 的已知差异
//
//   - 后台 Options (dream_reward_roles / dream_reward_floor / dream_reward_wxrule /
//     dream_pijuan_config / dreamcoins_config / fond_dream_time_config) 不在仓库,
//     全部改用客户端资源表 + 官方默认上限; 没有伪造概率表或数值。
//   - 摘梦阁不按 zhaiMengGeShop.json 的 goodsListId 分周上架, 361 件全展示;
//     门派限制按 menpai 判定, `con` 解锁条件未建模。
//   - 结算礼券 (40)、每日任务积分 (42)、七夕礼券 (qixiliquan4)、醒梦堂积分
//     需要外部模块, 未实现; loc_attrTab 的经验/属性由客户端按官方方式加到角色。
//   - 官方楼层重试会重复 +floortimes、结算重试会回 errcode 1; 本模块按需求
//     做幂等回放, 客户端体验一致 (不会重复发奖)。
//   - 楼层/结算返回 errcode 1 时客户端分别按“网络重试”和“重复上传”处理 (与
//     官方失败路径一致, 属于客户端行为); 服务端保持官方 errcode 语义。
//   - get_web_reward / get_fond_dream_reward 的 rewardType 1/3 仍按
//     Rewards.lua 全表展开 (官方 dream_reward_roles 白名单不在仓库);
//     rewardType 4 在 roleAttr 无 skills 时回退角色档技能。
//   - dream_world_reward 的 attrs 只接受钱包登记过的角色币种 (与官方
//     CurrencyFactory 忽略未知键一致); yuanbao 是账号级钱包币种, 不经此端点
//     写入角色档。skill_rewards 上限 200 键, 单条日志奖励负载上限 4KB;
//     upload_event_record 单次最多 100 条、待结算事件上限 200、天赋账上限 200 键。
//   - 南柯结算的作弊分支只在 status=0 时废弃棋局, 不会把已通关的 status=4
//     降级; 这是官方 CheckFloorRole UPDATE ... AND status=0 的等价约束。
//   - dreamCoins/dreamYiYu/wakingPoint/maxFloor 在 saves.serverOwnedFields 中
//     保护, 客户端旧档上传不会回滚服务端发放的梦境货币与醒梦进度。
//   - get_dream_goods / get_dream_role 的正常路径只读 Load; 商店换期和过期
//     清理才写回角色档。
//   - test_dream_treasurebox 的 dream_reward_config/dream_reward_roles 掉率组
//     不在仓库, 只按 Rewards.lua 回展开结果; 生产门禁按官方测试块条件实现。
//     组合根可用 dreamworld.WithProduction(cfg.IsProduction()) 打开门禁,
//     缺省按官方 dev 环境放行。
package dreamworld
