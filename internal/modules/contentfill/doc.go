// Package contentfill 承接 fz_api/content_fill.py 的剩余空壳端点。
//
// # 已实现 (19, 方法与路径逐条照官方 routes.php)
//
//	POST /api/v5/get_teacher_shop                        TaskController::getTeacherShop
//	POST /api/v5/buy_teacher_good                        TaskController::buyTeacherGood
//	POST /api/v5/add_zhipai_task_record                  TaskController::addTaskRecord
//	GET  /api/v5/get_zhipai_task_record                  TaskController::getTaskRecord
//	POST /api/v5/get_activity_list                       ActivityController::getActivityList
//	POST /api/v5/get_festivalmap_info                    ChallengeDungeonController::getFestivalMapInfo
//	GET  /api/v5/get_first_festival_gift                 SpringFestivalController::getFirstPrize
//	POST /api/v5/receive_first_festival_gift             SpringFestivalController::recevieFirst
//	GET  /api/v5/get_multi_festival_gift_list            SpringFestivalController::getMultiPrizeList
//	POST /api/v5/receive_multi_festival_gift             SpringFestivalController::recevieMulti
//	POST /api/v5/init_test_festival_data                 routes.php 闭包 (联调后门)
//	POST /api/v5/clean_test_festival_data                routes.php 闭包 (联调后门)
//	POST /api/v5/get_teacherBuild_items                  SectBuildController::getSectBuildingItems
//	POST /api/v5/get_teacherFeat_info                    SectBuildController::getTeacherFeatInfo
//	POST /api/v5/get_teacherFeat_reward                  SectBuildController::getTeacherFeatReward
//	POST /api/v5/get_sectRevitalization_info             SectBuildController::getSectRevitalizationInfo
//	POST /api/v5/get_sectRevitalization_reward           SectBuildController::getSectRevitalizationReward
//	POST /api/v5/fresh_task_by_yuanbao                   TaskController::freshTaskByYuanbao
//	POST /api/v5/speed_up_teacher_task                   **私服扩展**, 官方 routes.php 无此路由
//
// # 明确跳过 (已被其它模块实现, 不重复注册)
//
//	get_npc_store_list/{npc_id}      -> internal/modules/shop
//	get_devote_point                 -> internal/modules/shop
//	add_devote_point                 -> internal/modules/shop
//	update_menpai_gongxiangdian      -> internal/modules/shop
//
// 这四个端点在 Python 里和师门货架同一模块, 但 Go 侧 shop 已把贡献点货架/币种/结算
// 收在同一份账里; 再注册会拆成两套账, 所以本包只文档化。NPC 商店的购买链
// (buy_npc_goods / buy_trader_goods / buy_merchant_goods) 同样已在 shop, 不在
// content_fill 的 ENDPOINTS 里, 本包不接管。
//
// # 状态归属
//
// 角色档 _contentFill (JSON, 经 roledata.Update 原子写入):
//
//	teacherShop {day,refresh,items,sold}     个人师门货架 (官方按 userid 存 Redis)
//	zhipai      {day,count,records}          当日指派记录 (官方 tbl_task_record)
//	activity    {signed,seen}                活动红点 (已查看名单)
//	festival    {firstClaimed,firstOrder,multiClaimed,testRecharge,testProduct}
//	feat        {claimed}                    已领取名绩
//	receipts    {key:回执}                   振兴门派领取幂等回执
//
// 跨角色共享 (SQLite, migrations/0001_contentfill.sql):
//
//	contentfill_revitalization        (family_id, day, total)
//	contentfill_revitalization_roles  (family_id, day, role_key, times)
//
// 货币真源:
//
//	gongxiandian / gbpoint / bmaterials1..6 / sgbpoint / reputation / renown /
//	donate -> wallet.Ledger (角色桶); yuanbao -> wallet.Ledger (账号桶)。
//	featscount 不是钱包币种, 与 social 模块共用角色档 _teacherBuild.featscount。
//	物品 -> 角色档 items (同一次 roledata.Update 内 AddItem)。
//	师门建筑修筑度 -> 角色档 _teacherBuild.builds[id].exp (social 模块同一字段)。
//
// # 官方校准 vs 已知差异
//
// 官方校准:
//   - 师门商店每人每日 3 件 (goods_num=3), 刷新价 50×(已刷新次数+1) 元宝
//     (base_yuanbao=50), 货架每日 04:59:59 过期; 购买扣师门贡献点并标记售出。
//   - 指派上限按官方等级表: <100 级 0 次, 100-200 2 次, 201-400 3 次,
//     401-600 4 次, 601+ 5 次; 超限回 errcode 4。
//   - 活动红点: type=1 只读, type=2 返回新活动并标记已查看; isClick/isSign 按状态。
//   - 节庆副本: groupId 必须是 mapInfo 里 type=2 的 section[0]; 应答是与该组
//     等长的 [{dayTime,finalTime}], 按 section[1] 排序。
//   - 首充: status 0 未充值 / 1 可领 / 2 已领; 领取成功回 status=2。
//   - 累充: 档位 30/100/300/500/800, list 与 gift_list 都是以金额字符串为键的表。
//   - 师门建材: 只回数量 > 0 的 bmaterials1..6, countLimit 取 sectBuildInfo
//     建筑 101「储宝库」各级 effecttext 的真值 (360/420/510/600/720),
//     土窑/砖窑/木坊 6 级各自 +150。
//   - 名绩: state 0 未达成 / 1 可领 / 2 已领; 条件按 Completion 的属性读钱包真账;
//     奖励 400030 记入 _teacherBuild.featscount, 其余按 itemId 进背包。
//   - 振兴门派: 需要 115 撷英阁 ≥1 级 (修筑度 90) 且 eligibility(门派状态) 满足;
//     门派每日 3 次、角色每门派每日 1 次; gbpoint 入钱包, upresources 入建筑修筑度。
//   - fresh_task_by_yuanbao: 以客户端上行 yuanbao 为准 (封顶 100), 真扣元宝。
//   - dataVer: 由注入的 *dataver.Counter 递增; occur 在触碰状态的应答里。
//
// 与 Python 的差异 (均已在实现里注明):
//   - 师门货架用官方 teachShop_conf 的 9 件普通商品 (3 件/日, 刷新真花钱),
//     不照抄 Python 的全局 10 件/周与零元宝刷新。官方 DB 里的 goods_conf 不在
//     源码包内, 内嵌的是 TeacherShop.php docblock 给出的缺省配置; 门派专属行是
//     "待配置" 占位, 已剔除。
//   - 师门购买在服务端真发货 (仓库以服务端为真源), Python 也发货但应答字段不同;
//     这里同时回 itemId/goodsKey/dev_point, 客户端只看 errcode。
//   - Python 的 _mat_limit_table 把 104/105/106 的「+150」当成了上限 150;
//     这里按官方文案实现为 基础上限+150 (720→870)。
//   - Python 的振兴门派排名会因"只有本门派有建筑账"而永远把本门派排除在前 3
//     (从而永远不可领); 这里把排名限制在"本角色已知的门派" (单门派部署即当前
//     门派), 并在 doc.go 说明。
//   - 首充/累充的累计充值额本服没有支付通道, 缺省为 0; 组合根可注入
//     Service.SetRechargeTotal; init_test_festival_data 用官方商品价表造模拟额,
//     只影响首充/累充判定, 不动钱包与玩家资产。
//   - receive_first/multi 不校验 order_id 与支付订单的一致性 (没有支付订单账);
//     只校验档位/累计额/是否已领, 重试回 errcode 1。
//   - 活动红点的 isSign 读 _contentFill.activity.signed, 本模块没有签到发奖端点;
//     缺省未签 (N), 与 Python 的 signin_signed 缺省一致。
//   - 节庆副本的 dayTime/finalTime 回 0: 本仓库没有副本通关账, 不瞎编进度。
//   - 名绩的 camp 过滤没有门派阵营映射, 全部门派返回同一张 featInfo 表;
//     get_teacherFeat_reward 的 dataVer 只回显不校验 (Python 也不校验), 官方要求 >0。
//   - get_activity_list 的 currencyVersion 只解析不校验 (Python 同), 官方要求非空。
//   - speed_up_teacher_task 官方没有路由, 属私服扩展 (客户端 GuaJiTaskProgressLayer);
//     固定 5 小时/次, 10 元宝/小时。
package contentfill
