// Package fight 实现官方旧版「论剑/比武」(FightController) 的 HTTP 契约。
//
// # 官方接口
//
// 路径与 controller 方法照抄 routes.php:806-834、docs/compat/endpoint-matrix.csv,
// 并与客户端 HttpManager.lua:584-649 的旧方法对应。官方 POST /fight/{type}
// 把类型放在路径里; 本模块按契约清单把它改成请求体 type (路径参数同样兼容
// 解析, 见 Module.endpoint)。
//
//	GET  /api/v5/get_fight_msg          FightController::getFightMessage
//	GET  /api/v5/get_fight_times        FightController::getFightTimes
//	POST /api/v5/join_fight             FightController::prepareFight
//	POST /api/v5/fight                  FightController::fight        (type 1..4)
//	POST /api/v5/report_fight_result    FightController::reportFightResult
//
// # 逐接口复核
//
// | 端点 | 官方 controller/method | 本模块规则 | 测试 | 缺口 |
// |---|---|---|---|---|
// | GET get_fight_msg | FightController::getFightMessage | data.week_renqi/history_renqi 取角色档本周与累计人气; watch_cnt=50..100 稳定伪随机 (官方 zSize 队列少于 50 时放大); watch_msg 为 6 条 {msg} 战报对象 (官方读 tbl_fight_log 前 100 条) | TestMessageAndTimes | 战报由文案模板生成, 不读 tbl_fight_log / Redis 队列; 未实现改名校验与开挂 301 |
// | GET get_fight_times | FightController::getFightTimes | data.fight_times=当日已上台次数 (官方统计 tbl_fight_record fight_type=0 且 is_cancel='N'); 金蝉脱壳上台不计次 | TestMessageAndTimes, TestLeaveStage | 官方按 00:00-23:59 统计, 本模块用 05:00 分界游戏日; 客户端注释称"剩余次数", 这里保留官方"已用次数"语义 |
// | POST join_fight | FightController::prepareFight | 已在台上则幂等回放同一 fid; 否则生成 700000+seq 的 fid, 回 {fid,renqi,current_cnt}; 金蝉脱壳 (card_id=8 胜利后) 不增加次数并从上次回合继续 | TestJoinFightReportFlow, TestLeaveStage | 官方不校验每日上限, 本模块同样不设上限; 上台免费 (费用只在挑战) |
// | POST fight | FightController::fight | type 2/1 匹配对手, type 3 告辞并下台, type 4 复用 600 秒内被挑战的对手; 未提交战斗回 errcode 2+{fid,id}; 重复请求回放同一场; 每场最多挑战 7 次, 第 1 次免费, 之后扣 10 元宝 (官方要 tiaozhanN 道具) | TestJoinFightReportFlow, TestChallengeInsufficientYuanbao, TestLeaveStage | 对手由玩家角色档+名单池合成, 无真实 PvP/观战匹配队列; 官方 type 4 不增加 pass_cnt, 本模块同样保持回合数 |
// | POST report_fight_result | FightController::reportFightResult | win=(22+4n)*rate(按当日第 n 次上台递减 10%, 1..166)+renqi_delta+额外加分, 立即累加周/历史人气; lose/run 在人气>15000 时扣基础分一半并缓存对手 10 分钟; cancel 返回空 data; 同一 fid+id+result 重放首次应答且不重复加分 | TestJoinFightReportFlow, TestReportReplayAndInvalidParams | 卡牌 3/4/8 只记录 card_id 并跳过加分 (8 设置接续回合), 完整卡牌战斗效果未实现; 官方 history 榜由外部任务累加, 这里与周人气同步累加 |
//
// # 状态与账务
//
// 权威状态在角色档 "_fight" (版本 1): 当日上台次数、当前 fid、回合/pass_cnt、
// 挑战次数、周/历史人气、本场人气、金蝉脱壳接续、待提交战斗、汇报回放与
// 对手缓存。所有读写在 roledata.Update 内完成, 任一步失败都不会落盘。
// 挑战费用走 wallet.Ledger (账号级元宝), 流水键按 账号/角色/游戏日/fid/挑战序号
// 稳定生成, 状态落盘失败时退款。所有成功应答带 dataVer。
//
// 游戏日按 05:00 分界; 周键以周三 00:00 为起点, 与客户端
// clearFightRenQiInWednesday 一致, 跨周时周人气清零、历史人气保留。
//
// # 与官方/Python 的已知差异
//
//   - 未实现官方休赛窗口 (FightTime::ifNotAvailable, 周二 20:00-周三 08:00)
//     与开挂检测 (errcode 301), 避免测试依赖真实日期。
//   - 官方挑战消耗 tiaozhanN 道具并回 errcode 201; 本模块第 1 次免费, 之后
//     直接扣 10 元宝, 余额不足回 errcode 1 "元宝不足" (不返回 201)。
//   - 官方把玩家整份 userAttr 写入 Redis; 本模块只缓存对手描述, 展示时以
//     玩家角色档为模板补齐, 因此对手的功法/装备与玩家相同而不是真实对手。
//   - 官方 get_fight_times 统计 is_cancel='Y' 之外的记录; 本模块按每次非
//     金蝉脱壳上台累计, 告辞不回退计数 (用于收益递减, 见 doc 表)。
package fight
