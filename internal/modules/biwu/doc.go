// Package biwu 实现官方「论剑/比武」(BiWu) 面板的 HTTP 契约。
//
// # 官方接口
//
// 路径逐条照抄 routes.php:332,808-846、docs/compat/endpoint-matrix.csv 与
// 客户端 HttpManager.lua:552-691/1890:
//
//	GET  /api/v5/get_fight_board/{type}    FightController::getFightBoard
//	GET  /api/v5/get_fight_msg2            FightController2::getFightMessage
//	GET  /api/v5/get_fight_times2          FightController2::getFightTimes
//	GET  /api/v5/get_fight_yuanbao/{type}  客户端专用 (官方无路由)
//	GET  /api/v5/get_fight_reward_list     FightController2::getFightRewardList
//	POST /api/v5/get_fight_reward          FightController2::getFightReward
//	GET  /api/v5/get_fight_reward_notice   FightController2::getFightNotice
//	POST /api/v5/join_fight2               FightController2::prepareFight
//	POST /api/v5/fight2/{type}             FightController2::fight
//	POST /api/v5/report_fight_result2      FightController2::reportFightResult
//	GET  /api/v5/can_watch_fight           FightController::canWatchFight
//	POST /api/v5/watch_fight               FightController::watchFight
//	POST /api/v5/unwatch_fight             FightController::unwatchFight
//	POST /api/v5/use_fight_card            客户端专用 (官方无路由)
//	GET  /api/v5/add_record/{type}         CountController::addRecord
//	GET  /api/v5/get_out_fight_stage       FightController2::getOutOfStage
//	GET  /api/v5/get_chanllenge_msg        FightController::getStageTimes
//
// # 逐接口复核
//
// | 端点 | 官方 controller/method | 本模块规则 | 测试 | 缺口 |
// |---|---|---|---|---|
// | GET get_fight_board/{type} | FightController::getFightBoard | type 1 历史人气/2 本周人气返回 data.body{list,mine,renqi,sort}; type 3 返回顶层 [名次,人数] (客户端只读 list[1]/[2]); 本地参赛者按真实周/历史人气排序 | TestBoardAndRank, TestBoardAndMatchUseLocalParticipant | 单人时使用稳定的配表展示 |
// | GET get_fight_msg2 | FightController2::getFightMessage | watch_msg 与 get_fight_msg 共用本地战报。watch_cnt 为活跃观战角色数，保留 week_renqi/history_renqi/today_max_point。 | TestLocalFightFeedsSurviveRestart | 无需外部战报来源 |
// | GET get_fight_times2 | FightController2::getFightTimes | fight_times=每日 5 次减去已用次数; current_cnt=最近回合数 | TestJoinFightReportFlow, TestJoinTimesExhausted | 官方 PHP 统计 is_cancel='Y' 的上台记录 (疑似缺陷); 这里按客户端语义给剩余次数 |
// | GET get_fight_yuanbao/{type} | 无 (客户端 HttpManager) | type 1 返回上台 20 元宝, type 2 返回挑战 10 元宝; 其它 -1 | TestReadAndUtilityEndpoints | 官方无此路由; 数值来自 Python 私服/客户端展示契约 |
// | GET get_fight_reward_list | FightController::getFightRewardList | 按上周人气/名次取宗师(15000+)/高手(6000+)/新秀(1200+)奖励; 已领取回 errcode 1; 返回 reward 富文本/money/yuanbao/danyao | TestRewardClaimRepeat | 官方 tbl_fight_reward 由外部任务生成; 路由实际挂在旧版 FightController(10000/5000/1000), 本模块按 Python/客户端 Controller2 的 15000/6000/1200 阈值即时计算 |
// | POST get_fight_reward | FightController::getFightReward | 必须带 trans_id; 同一 trans_id 重放成功且不重复发奖, 换 trans_id 回 errcode 1; 银两/道具写角色档, 元宝走钱包账本 | TestRewardClaimRepeat | 官方只显式加元宝, 银两/道具由外部补偿; 这里一次发放三类奖励 |
// | GET get_fight_reward_notice | FightController::getFightNotice | 原样返回 Controller2 预览文案 (宗师/高手/新秀三组); 路由实际由 FightController 处理 | TestReadAndUtilityEndpoints | 文案中的 `?` 由客户端 gsub 成换行, 服务端不改写 |
// | POST join_fight2 | FightController2::prepareFight | 每日 5 次; 已上台则幂等回放 fid; 扣 20 元宝后生成 500000+seq 的 fid; 金蝉脱壳跳过次数并接续回合 | TestJoinFightReportFlow, TestJoinTimesExhausted, TestJoinInsufficientYuanbao | 官方不直接扣元宝 (走 tiaozhanN/运营补偿); 本服显式扣款以便余额校验 |
// | POST fight2/{type} | FightController2::fight | 1 挑衅/2 邀战匹配对手整档; 3 告辞结算周榜并下台; 4 挑战复用上次对手, 第 1 次免费, 之后 10 元宝, 每场最多 7 次; 未提交战斗回 errcode 2 + {fid,id} | TestJoinFightReportFlow, TestReadAndUtilityEndpoints | 对手优先使用本地参赛者的公开战斗属性, 单人时使用确定性 AI |
// | POST report_fight_result2 | FightController2::reportFightResult | win=(22+4n)*rate(按当日第 n 次衰减, 1..166)+renqi_delta+额外加分, 只把本场超过今日最高的增量计入周榜; lose/run 在人气>15000 时扣基础分一半; cancel 下台; 10 秒内同 fid/id/result 幂等回放 | TestJoinFightReportFlow | 卡牌 3/4/8 的“不加人气”分支只记录 card_id, 未屏蔽加分; run 采用 Python 的下台语义 |
// | GET can_watch_fight | FightController::canWatchFight | 正在观战回 errcode 2; 当日累计满 8 小时回 errcode 1; 否则 0 | TestWatchFlow | 未实现官方开挂检测 301 与周二 20:00-周三 08:00 休赛 302 |
// | POST watch_fight | FightController::watchFight | 复用当日 fid, 每次最长 7200 秒; 正在观战回 errcode 2+fid; 当日满 8 小时回 errcode 3 | TestWatchFlow | 活跃观战角色可作为本地异步对手, 无实时观战流 |
// | POST unwatch_fight | FightController::unwatchFight | 校验 fid 属于自己; 按 unwatch_time/当前时间累计观战秒数 (单次封顶 7200) 后置为非观战 | TestWatchFlow | 官方按 fid 直接改记录, 这里校验归属防止改他人状态 |
// | POST use_fight_card | 无 (客户端 HttpManager) | 校验 fid; 记录 card_id/card_used; card 8 设置金蝉脱壳待用与接续回合 | TestReadAndUtilityEndpoints | 官方无路由; 卡牌 3/4 的战斗效果未实现 |
// | GET add_record/{type} | CountController::addRecord | 把 type 作为统计键累计到 _biwu.records (上限 64 键/64 字符), 返回空 data+dataVer | TestReadAndUtilityEndpoints | 官方写 Count 统计表, 本模块只保存在角色档 |
// | GET get_out_fight_stage | FightController2::getOutOfStage | 结算本场超过今日最高的增量到周榜, 下台并清空本场, 返回 today_max_point/week_point | TestJoinFightReportFlow | 无 |
// | GET get_chanllenge_msg | FightController::getStageTimes | 返回该账号和角色当天最早的最多 10 条未读观战获胜结果，并在 SQLite 标为已读。 | TestLocalFightFeedsSurviveRestart | 读标记在 HTTP 应答前提交 |
//
// # 状态与账务
//
// 权威状态在角色档 "_biwu" (版本 1): 每日次数/上台 fid/回合/连胜、本周/历史人气、
// 今日最高、本场人气、观战记录、领奖凭证、每日统计键。汇报结果时在同一 SQLite
// 事务保存角色档和比武战报。两版共保留最近 512 条结果。元宝走 wallet.Ledger (账号级
// yuanbao), 银两与天香玉露/醉梦生写角色档; 领奖用 trans_id 幂等, 汇报结果用
// 10 秒窗口幂等, 上台/挑战扣款用稳定流水键并在落盘失败时退款。
//
// 游戏日按 05:00 分界; 周键以周三 05:00 为起点 (统一 05:00 游戏日 +
// 客户端 clearFightRenQiInWednesday 的周三清周口径)。跨周时上周人气/名次
// 写入 last_week_*, 供奖励面板结算。
//
// # 与官方/Python 的已知差异
//
//   - 未实现官方休赛窗口 (FightTime::ifNotAvailable) 与 Python 的 23 点后禁止观战,
//     避免测试依赖真实日期; 需要时可在 Module 前加时间门禁。
//   - 未实现开挂检测 (errcode 301)、上台道具 tiaozhanN (errcode 201) 与卡牌
//     3/4/8 的完整战斗效果; 挑战改为直接扣 10 元宝。
//   - /fight2 优先使用已上台或仍在观战的本地角色, 榜单按本地角色存档积分计算。
//     单人时仍使用确定性 AI 对手和榜单展示。观战保持本地异步会话，战报记录比试结果，
//     被挑战的一方不结算人气。
//   - 官方 get_fight_times2 统计 is_cancel='Y' (金蝉脱壳) 记录, 与客户端
//     “剩余上台次数”语义相反; 本模块按客户端语义返回剩余次数。
//   - 官方奖励表由 tbl_fight_reward 预生成; 本模块按上周快照即时计算并使用官方
//     Controller2 预览表 (宗师 15000+/高手 6000+/新秀 1200+). 默认不发现金元宝,
//     若配表给出 yuanbao 则经钱包入账。
//
// # 审计修复补充 (G7-319 / G7-454)
//
//   - 周切换（rollState）时按上一周最终榜单（WeekRenqi 对旧周榜单）计算并
//     固化 last_week_sort，不再用缓存的 last_sort，更不默认第 1；没有上一周
//     记录时奖励面板/领奖直接拒绝，名次缺失按实际垫底（参与者数）处理。
//   - 23:00-23:59 封盘 (官方 Sword::checkFightTime): join_fight2、fight2 的
//     邀战(2)/挑战(4)、watch_fight 与 can_watch_fight 均回 errcode 6 +
//     关闭提示; 挑衅/告辞/查询剩余次数不受影响，每日次数仍按 05:00 换日。
package biwu
