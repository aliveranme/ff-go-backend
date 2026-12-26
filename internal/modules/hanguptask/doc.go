// Package hanguptask 实现挂机任务系统 (HangUpTaskController)。
//
// 官方账本分三张表: tbl_hang_task (进行中/历史挂机任务)、
// tbl_click_hang_task (打工点击记录)、tbl_abnormal_hang_task (版本修复上传)。
// 本模块把三者合并进角色档 `_hangup` (JSON 字符串), 与物品/货币同一次
// roledata.Update 落盘, 不开新 SQL 表。雅士到期时间读 shop 模块维护的
// `_shop.privilege.yashi_expired_time` (老存档回退角色属性 `yashi`)。
//
// # 路由与实现
//
// | endpoint | 官方 controller/method | 本模块实现 | 测试 | 差距 |
// |---|---|---|---|---|
// | GET /api/v5/get_hangUp_yashi_time | HangUpTaskController::getYashiRecord → Yashi::getYashiRecord | version 必须命中任务 (否则 errcode 2 参数异常); data 本身是数组 [{start_time,end_time}], 区间 = 任务 start_time → min(now, start+72h, 雅士到期); 没有雅士/已过期返回空数组; dataVer 放在应答封套上, 不污染数组 | TestYashiTime | 官方查 tbl_month_product 的多条购买记录; 本服雅士权益只有一条到期时间, 因此只回一条区间; routes.php 注册为 POST, 这里同时接受 GET (对外契约) 与 POST |
// | POST /api/v5/start_hang_up_task | HangUpTaskController::startHangUpTask → HangUpTask::getHangTaskByVersion/addHangTask | task_id/version 必填; 无进行中任务时新建 (start_time=now, end_time1=now+72h, ver 按角色单调递增), 返回 start_time/version; 同一任务用上一版 version 重放时回放原记录; 已有其它进行中任务回"已有进行中的挂机任务" | TestStartReplayAndPersistence, TestStartValidation, TestConcurrentStartIsIdempotent | 官方 version 是加密串且每次 start 新插一行并作废旧行; 本服 version 是数字令牌, 重放收敛为幂等, 不做加密封装 (客户端只原样回传) |
// | POST /api/v5/stop_hang_up_task | HangUpTaskController::stopHangUpTask | task_id/version 必填; 结算 finish=min(now,start+72h), 客户端 calFinishTime 只能提前不能超过 now/封顶, elapsed∈[0,72h]; reward 清洗后只做审计留痕, 不发货币; 重复停止回放上次 end_time/elapsed/reward; 找不到任务回 errcode 2 参数异常 | TestStopBoundedElapsed | 官方 stop 可重复插行并把上一行置 state=2; 本服把重复请求收敛成幂等回放; 官方只回 end_time, 本服另附 start_time/elapsed/reward 便于审计 (客户端忽略未知字段) |
// | POST /api/v5/record_click_task | HangUpTaskController::recordClickTask → HangUpTask::addClickTask | task_id 必填 (≤64 字符); extra/reward 可选对象, 非法数值丢弃; 按 task_id 聚合成当日计数 (服务器本地日 Ymd 跨日归零); 未知 task_id 照常认账 (客户端只看 errcode); 返回 task_id/day/count | TestRecordClickDaily, TestRecordClickValidation | 官方每次点击插一行; 本服聚合成当日计数, 不内置点击上限/奖励配置 (收益一直是客户端本地算) |
// | POST /api/v5/upload_abnormal_hangUp_task | HangUpTaskController::uploadAbnormalHangUpTask → addHangTask/addAbnormalHangTask | task_id/version/taskStartTime 必填且 start>0; start 不得比服务器时间快 5 分钟以上; 已有同 version 同任务 → 幂等成功; 每个 uid 只接受一条异常记录; 已有不同任务在跑 → 拒绝覆盖; 合法上传把任务写回 _hangup 供后续 stop/雅士查询 | TestUploadAbnormalIdempotent, TestUploadAbnormalValidation, TestUploadAbnormalConflicts, TestUploadAbnormalRepairsSameTask | 官方还有"账号注册时间早于 2024-10-12"的时间闸门 (Game::getUserItem('inserttm')), 本服没有该账号字段, 跳过; 不伪造上传成功 |
//
// # 状态
//
// 全部在角色档 `_hangup` (version=1):
//
//	next_version  下一个可发放的挂机版本令牌 (上限 2^53, 避免 Lua number 丢精度)
//	tasks         [{task_id,version,start_time,end_time1,end_time2,state,extra,reward,abnormal}]
//	              state 0=进行中, 1=已结算, 2=作废; 只保留最近 16 条
//	last          {task_id,version,start_time,finish_time,elapsed,reward} 上次停止结算
//	click         {task_id:{day,count,extra,reward}} 当日点击计数
//	abnormal      [{task_id,version,start_time,uploaded_at}] 异常上传 (最多 8 条)
//
// # 货币口径
//
// 与官方一致: 收益由客户端 CalHangUpTaskRewards 计算并随 stop 上报, 服务端
// 只记录, 不写钱包/货币档。elapsed 由服务端复算并封顶 72 小时, 因此客户端
// 无法通过延长 calFinishTime 或反复 stop 伪造货币或重复结算。
//
// # 已知缺口 (不伪造成功)
//
//   - 不内置 hangUpTaskConfig.lua / hangUpTaskRewardConfig.lua: 不校验 task_id
//     是否在挂机任务表里, 也不复算 exp/pot/money 数值 (官方同样照单存 reward)。
//   - 雅士只有一条到期时间 (shop 权益), 不重建 tbl_month_product 购买流水。
//   - 点击记录不按 clickLimit 拦截 (客户端只关心 errcode), 仅做当日计数。
//   - 异常上传的注册时间闸门 (2024-10-12 之前) 不适用, 因为本服账号档没有 inserttm。
//
// # 审计修复补充 (G2-157 / G2-162)
//
//   - stop_hang_up_task 找不到进行中任务（已用完/丢档/GM 重置/回滚）时返回
//     errcode 0 的幻影零奖励结算（phantom=true, reward={}），不写钱包、不动
//     仍在进行的其它记录，避免客户端每帧重试风暴。
//   - start_hang_up_task 新建任务前校验 extra 的 kongfu/luck/inheritAddition/
//     shiSiZhenValue 均为有限数字；缺失/非法立即拒绝且不落记录（同任务重放
//     仍回放旧记录，不重复校验）。
package hanguptask
