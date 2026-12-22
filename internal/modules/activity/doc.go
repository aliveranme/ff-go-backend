// Package activity 承接 fz_api/activities.py 的活动类面板域。
//
// # 已实现端点 (40 条, 方法与路径逐条照 docs/compat/official-routes.json)
//
// 江湖夺宝 (RaidersTreasureController):
//
//	GET  /api/v5/get_lottery_treasure_list/{activity_id}
//	POST /api/v5/buy_lottery_treasure_currency
//	POST /api/v5/lottery_treasure_result
//	POST /api/v5/lottery_treasure_reward
//
// 名武录/名人录 (LotteryController, DailyNewActivityController):
//
//	GET  /api/v5/get_mingwu_lottery_list
//	GET  /api/v5/get_mingren_lottery_list
//	GET  /api/v5/do_mingwu_lottery/{times}
//	GET  /api/v5/do_mingren_lottery/{times}
//	POST /api/v5/detection_goods
//	POST /api/v5/employ_materials
//
// 藏经阁 (CommonController):
//
//	POST /api/v5/get_sutra_pavilion_list
//	POST /api/v5/get_sutra_pavilion_goods
//	POST /api/v5/buy_sutra_pavilion_goods
//
// 地仓府库 (CommonController):
//
//	POST /api/v5/get_treasury_info
//	POST /api/v5/treasury_lottery
//	POST /api/v5/get_treasury_reward
//	GET  /api/v5/enter_next_treasury
//
// 限时历练 (TaskSystemController):
//
//	POST /api/v5/get_training_task_list
//
// 丹青阁 (CommonController):
//
//	POST /api/v5/get_danqing_pavilion_info
//	POST /api/v5/get_danqing_pavilion_reward
//	POST /api/v5/exchange_danqing_pavilion_item
//
// 每日任务 (TaskSystemController):
//
//	GET  /api/v5/get_daily_task_list
//	POST /api/v5/get_daily_task_reward
//	POST /api/v5/add_daily_task_point
//
// 醉仙楼/年兽 (CommonController):
//
//	GET  /api/v5/get_toast_reward_list
//	POST /api/v5/get_toast_reward
//	POST /api/v5/toast_qian
//	GET  /api/v5/get_expel_reward_list
//
// 香囊秘阁 (SachetAtticController):
//
//	GET  /api/v5/get_sachet_attic_new_list/{activity_id}
//
// 易金圩市 (CommonController):
//
//	POST /api/v5/get_cuiLianCaiLiao_store_list
//	POST /api/v5/buy_cuiLianCaiLiao_store_goods
//	POST /api/v5/exchange_cuiLianCaiLiao_store_integral
//	POST /api/v5/get_cuiLianCaiLiao_store_reward
//
// 通武积市/拳脚商店 (CommonController):
//
//	GET  /api/v5/get_fistFootShop_info
//	POST /api/v5/set_fistFootShop_dailyCost
//	POST /api/v5/buy_fistFootShop_dailyGoods
//	POST /api/v5/buy_fistFootShop_specialOffer
//
// 天缘奇盒 (CommonController):
//
//	POST /api/v5/get_luck_box_list
//
// 消耗/充值计划 (CommonController):
//
//	GET  /api/v5/get_spend_plan_gift_list/{action}
//	POST /api/v5/receive_spend_plan_gift_list/{action}
//
// # 未实现端点与原因
//
// Python 在 activities.py 里还写了下面这些处理函数, 但它们不属于 ENDPOINTS 的
// 39 条, 官方归 action_festival 路由; festival 模块也把账本责任让给了本模块。
// 本轮按目标范围跳过, 路由保持未实现 (fallback, 不伪造成功), 供下一轮补齐:
//
//	POST /api/v5/buy_luck_box_good        天缘奇盒购买货架行
//	POST /api/v5/get_luck_box_good        天缘奇盒货架明细
//	POST /api/v5/add_training_task_point  限时历练加分
//	POST /api/v5/refresh_training_task_list 限时历练刷新
//	POST /api/v5/get_training_task_reward 限时历练领奖
//	POST /api/v5/exchange_award_to_sachet_new 香囊秘阁兑换
//	POST /api/v5/expel_nian               年兽驱赶 (festival 已实现该账本)
//	POST /api/v5/get_expel_reward         年兽领奖 (festival 已实现该账本)
//
// claim_luck_box 在 Python 存在但没有官方路由, 跳过。
//
// # 状态归属
//
// 所有活动状态写在角色档的 `_activity` 字段 (JSON 字符串), 通过 roledata.Update
// 串行化, 与物品/非元宝币种同一次写入落盘:
//
//	duobao {times,state,bought,stock,pending,claim}
//	mingwu/mingren {times}
//	sutra {day,buy_times,state,sold,refresh,refresh_used,yashi_used}
//	treasury {n2,floor,progress,drawn,claimed}
//	training {currentActivityId,currentTaskTypes,activities{aid{point,done,got,reward_gift,tasks,refresh,day,task_progress}}}
//	danqing {currentActivityId,activities{aid{state,buy,items,pending}}}
//	daily {day,point,state,got,done}
//	toast {count,drink,state} / nian {count,drive,state,claimed}
//	sachet {got,selected}
//	cuilian {integral,buy_times,state,pendingClaims}
//	fist {dayCost,discount,dailySelect,dailyTiers,specialState,lastPaidDate}
//	luckbox {activities{aid{menpai,list,discount,buy_times,refresh_times,day}}}
//	spend {money,list}
//
// 元宝是账号级货币, 真源是 wallet.Ledger, 角色档只保留镜像; 金蟾珠/江湖令/
// 拜会名帖/密钥/佳酿/香囊钥匙/鎏金叶等按仓库既有口径写角色档币种 (economy 同源)。
// 物品奖励在同一次 roledata.Update 内用 roledata.Role.AddItem 落账, 不走
// economy.Service (它会再开一次 Update, 在同一角色锁上自锁)。
//
// 拳脚商店的固身元气 (`accpoint`) / 特性见解 (`characterPoint`) 属于拳脚账:
// fist 模块把状态以 JSON 字符串存在 `_fist`, 且没有对外的发放 API。这里在角色锁内
// 反序列化 `_fist`、只递增目标字段并原样写回, 保留拳脚未知字段。组合根若给
// fist 增加正式发放 API, 应替换 grantFistResource。
//
// # 内嵌内容快照 (assets/*.json)
//
// 构建期从 main-reverse 的官方配表与客户端真表固化, 运行时不访问 main-reverse:
//
//	goods.json        activity/shoplist.lua 的 40 件展示商品 (表键→itemId/name/dsc/icon)
//	store_goods.json  store/shoplist.lua 中本域引用的商品键 (itemId/name/icon/itype)
//	currencies.json   others/monetarymanagement.lua 的 12 个币种显示名
//	daily_tasks.json  activity/dailyTask.lua (11 条)
//	treasury.json     wareHouseProgressAwards.lua / wareHouseRandomAwards.lua
//	duobao.json       activity_data.json #duobao (3 品质 + 14 奖品)
//	sutra.json        activity_data.json #sutra (config + 369 行货架)
//	sachet.json       activity_data.json #sachet (两期档位 + 21 礼包)
//	danqing.json      activity_data.json #danqing (4 窗口 + 30 礼包 + 139 奖池行)
//	training.json     activity_data.json #training (2 活动 + 34 任务 + 12 档 + 礼包)
//	toast.json/nian.json activity_data.json #toast/#nian (20 档 + 22 礼包 + 奖池)
//	cuilian.json      activity_data.json #godweapon (35 礼包 + 21 兑换 + 积分上限)
//	luck.json         activity_data.json #tianyuan (2 配置 + 670 奖池 + 5 折扣)
//	dailypay.json     activity_data.json #dailypay (4 档 + 福利/幸运礼包)
//	dailygift.json    activity_data.json #dailygift (5 宝箱)
//	fistshop.json     activity/fistFoot/{dayConf,costConf,rewardConf}.lua
//
// 颜色控制码 (HIG/HIY/…) 在抽取时去掉; 名称/描述只用于展示, 判定全走数值列。
// 未知商品/未知活动/未知档位一律回官方 errcode 1, 绝不假装成功。
//
// # 与 Python/官方实现的已知差异
//
//   - 活动窗口: Python 私有服把 `_PRIVATE_SERVER_WINDOWED_ACTIVITIES_ALWAYS_OPEN`
//     固定为 True; 这里同样不按 startTime/endTime 拒绝请求, 只按 activityId 绑定账本。
//     丹青阁的 `end_time` 仍回未来时间, 避免客户端把面板判成已结束。
//   - 旧档迁移: Python 在 state 里做 v2 迁移 (activities/legacy)。本仓库没有那些旧
//     文件, 新建状态直接从空账开始; 未识别字段不会凭空发奖。
//   - 发奖幂等: Python 用 grant_with_receipt 逐件回执。这里状态/物品/非元宝币种在
//     同一次角色档写入内完成, 只需防重复请求 (state 先改后发/幂等键)。元宝扣款后
//     角色档写入失败会按原幂等键 + `:refund` 退款。
//   - `dataVer`: Python 的 ctx.ok 给每个成功应答补会话级 dataVer; 这里由注入的
//     *dataver.Counter 生成, 已有 dataVer 字段的端点保留请求值 (如库房/易金圩市)。
//   - 消耗计划: 本服没有充值账本, `shopping_money` 恒为 0。dailyPay1 的档位因此
//     永远不可领; 通用 consume_wing 三档与 Python 一致只记已领状态 (客户端本地
//     发货), 组合根接入充值账后可在此加校验。
//   - 醉仙楼/年兽领奖与共饮: 与 Python 一致只回奖励条目/落活动状态, 由客户端
//     `fromNetworkGrantGoods` 本地入包; `get_expel_reward` 驱赶账在 festival 模块。
//   - detection_goods 的 `numbers` 只读角色档币种/背包, 不再回退 Python 旧档里的
//     `mingren.exchange` 常量 (新账本没有该字段)。
//   - `do_mingren_lottery` 是 Python TODO 里未实现的端点, 这里按名武录口径补齐:
//     每次 80 异人名帖, 获得 1 拜会名帖 (Python 若照抄会重复 +1 两次, 已修正)。
//   - 通武积市/拳脚商店的 `tierId` 是服务端摇出的档位, 与 Python 一致。
package activity
