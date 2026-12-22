// Package zhenpinge 实现官方活动「江湖珍品阁」(jianghuzhenpinge)。
//
// # 官方接口
//
// 逐条照抄 routes.php:206-209 / docs/compat/official-routes.json:
//
//	GET  /api/v5/get_zhenpinge_lottery_list/{activity_id}   LotteryController::getZhenpingeLotteryList
//	POST /api/v5/do_zhenpinge_lottery                       LotteryController::doZhenpingeLottery
//	POST /api/v5/exchange_zhenpinge_goods                   LotteryController::exchangeZhenpingeGoods
//
// # 配表来源
//
// assets/config.json 是官方 PHP 后端
// ARCHIVE/unpacked/game-server-109/fzjh.android.app.production/res/activity/
// 下五张表的原字段快照:
//
//	jianghuzhenpinge.json       breakevenNum=15 / currency=jianghuling / breakReward=400018
//	jianghuzhenpingeCJ.json     两档按钮: 80 江湖令抽 1 次, 400 江湖令抽 5 次
//	jianghuzhenpingeJC.json     6 行奖池, prob 为 0..1 权重
//	jianghuzhenpingeDH.json     46 行兑换商品 (两期 product_list 各 23 行)
//	jianghuzhenpingeDHPZ.json   两期窗口 act_start/act_end/product_list
//
// assets/goods.json 只保留本活动涉及的 41 个商品键, 从官方
// res/activity/shoplist.json 提取 id→itemId/itype/name/icon。发奖必须按 itemId
// 落账, 不能把商品表键 (如 200035) 当物品 id。
//
// # 官方业务规则
//
//   - 抽奖按 times 精确匹配按钮; 成本就是按钮的 removeCurrency (80/400),
//     不按抽数另算折扣。
//   - 保底计数按 activityId 隔离 (官方 Redis key 为 mingwu_lottery_times+activityId):
//     每次非保底结果 +1; 第 breakevenNum 次仍未抽到 breakReward 时, 用 breakReward
//     替换当次结果 (不是额外追加), 计数归零; 直接抽到 breakReward 也归零。
//   - 兑换库存按 activityId + 兑换 id 隔离 (官方 key fzjh:{act}:exchange:{uid}),
//     检查顺序与官方一致: 已达上限 → 剩余库存不足 → 珍品券不足。
//   - 江湖令余额读角色档 "jianghuling" (官方缓存键 homeland:yxjianghuling1);
//     珍品券读 "zhenpinquan1"。两者都是角色档币种, 与物品在同一次
//     roledata.Update 内落盘。
//   - 兑换应答的 reward.id 是商品表键 (官方 reward['goodsId']), 不是 itemId。
//
// # errcode 校准
//
//	1  参数/库存/商品/配置/幂等键冲突 (官方 fail 默认值)
//	2  抽奖失败 (官方奖池没有可发结果时)
//	3  江湖令不足 (官方 doZhenpingeLottery 专用码)
//	5  活动不存在/不可用 (官方 checkIsOpen/Activity::isActivityAvailableByItemId)
//
// 未预期错误记日志后回 3 "服务器内部错误"; roledata.ErrNotFound/ErrUnsupportedShape
// 与 _zhenpinge 损坏都回 1 (后者文案 "活动状态读取或迁移失败", 与 Python 一致),
// 不把玩家可恢复的存档问题伪装成服务端异常。
//
// # 状态与幂等
//
// 权威账在角色档 "_zhenpinge", 结构为 {version, activities:{activityId:
// {lottery_times, exchange_counts, requests}}}; 客户端不读写它。扣款、发奖、
// 保底/库存计数和幂等回执全部在一次 roledata.Update 内完成, 任一步失败都不会
// 落盘, 因此不需要 Python 版的 pending 恢复文件。
//
// 只有客户端显式给 requestId/request_id/idempotencyKey/idempotency_key 时才回放:
// 键为 "id:<原值>", 回执指纹是 endpoint+activityId+业务字段 (times/id/num/
// dataVer/currencyVersion 等) 的 SHA-256。同键不同指纹回 "幂等键已用于不同请求"
// (errcode 1); 同键同指纹原样返回上次 data。无显式键的相同请求是两次合法抽奖,
// 不会被误判为重放。回执最多保留 64 条, 按插入顺序淘汰最旧一条。
//
// dataVer 由注入的 *dataver.Counter 生成, 每条成功应答都带数字 dataVer。
// 官方请求要求 dataVer/currencyVersion > 0; 本服沿用 Python 参考实现的宽松口径,
// 缺失时按 0 处理并回显, 便于本地探针与回放。
//
// # 与官方/ Python 的已知差异
//
//   - 活动窗口: Python 私服的 _PRIVATE_SERVER_WINDOWED_ACTIVITIES_ALWAYS_OPEN 固定
//     True; 这里同样不按 act_start/act_end 拒绝请求, 只按 activityId 精确绑定账本,
//     绝不回退到第一期。配置里的官方窗口已全部过期, 因此 end_time 回未来的
//     4102416000, 避免客户端把面板判成已结束。活动 id 未知仍回 errcode 5。
//   - 背包上限/邮件: 官方 GoodsPretreatment 在背包满或达到持有上限时把奖励改走
//     江湖游驿邮件; 本仓库没有接入 mailbox, 兑换/抽奖直接入包。物品达到堆叠上限的
//     极端情况会由 roledata.AddItem 的 int64 上限保护, 不会回退成邮件。
//   - itype 口径: 1/2/3/9 按客户端物品入包 (特殊物品 xisuidan05-08 没有独立
//     Redis 容器); 4 (diligent) 写角色档币种字段, 没有独立门派账; 5 的
//     yxjianghuling1/zhenpinquan1 写币种; 6 的 accpoint/characterPoint 写 _fist,
//     与 activity 模块一致。官方其它 itype 分支本活动未使用。
//   - 官方兑换成功时只有邮件分支才回 msg; 这里固定回 "兑换成功", 与 Python 参考
//     实现一致。Python 额外下发的 num/activityId/act_times/pendingRequestId 等兼容
//     字段也一并保留。
//   - 旧档迁移: Python 会把未版本化的 zhenpinge_state.json 迁到 activities/legacy,
//     但不会把全局旧次数强加到某个 activityId。本仓库新模块没有那个文件, 状态直接
//     从空账开始; 若角色档里的 _zhenpinge 版本高于 1 则报错而不是清零。
//   - 多进程: 官方用 Redis hash 原子计数; 本机单进程依赖 roledata.Update 的按角色
//     串行锁。多进程部署需要把 _zhenpinge 的读改写挪到共享存储事务里。
//
// # 测试
//
// zhenpinge_test.go 用临时 SQLite + 加密 FZJH03 请求覆盖: 列表、抽奖成功、
// 江湖令不足、第 15 抽保底替换、显式 requestId 重放不重复扣款、兑换成功、
// 兑换库存/已达上限、未知活动 errcode 5, 以及并发抽奖的 -race 串行化。
package zhenpinge
