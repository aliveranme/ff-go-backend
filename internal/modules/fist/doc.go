// Package fist 承接 fz_api/fist_main.py 与 fz_api/fist_liangong.py 的拳脚/练功/
// 心身/天赋（技巧心得）域。
//
// # 已实现端点 (29 条, 方法与路径逐条照 docs/compat/official-routes.json)
//
// FistFootController:
//
//	POST /api/v5/create_fist_info
//	POST /api/v5/get_fist_info
//	POST /api/v5/get_fist_tasks
//	POST /api/v5/start_fist_task
//	POST /api/v5/stop_fist_task
//	POST /api/v5/finish_fist_task
//	POST /api/v5/expedite_fist_task
//	POST /api/v5/updata_fist_flag
//	POST /api/v5/reset_fist_technique
//	POST /api/v5/get_talent_info
//	POST /api/v5/get_talent_page_count
//	POST /api/v5/switch_talent_page
//	POST /api/v5/get_characterPool_info
//	POST /api/v5/upgrade_technique
//	POST /api/v5/grasp_technique_feature
//	POST /api/v5/replace_technique_feature
//	POST /api/v5/test_add_fist_feel_point
//	POST /api/v5/test_add_talent_page
//	POST /api/v5/test_set_fist_branch_level
//	POST /api/v5/test_set_fist_reflect_level
//	POST /api/v5/test_set_fist_technique_level
//	POST /api/v5/test_update_technique_feature
//
// LianGongController（只取笃志/体力, 练功本身属于未移植的 meridian 域）:
//
//	POST /api/v5/get_liangong_tili
//	POST /api/v5/test_add_liangong_tili
//
// AttributeController:
//
//	POST /api/v5/getXinShenValue
//	POST /api/v5/getXinShenLevel
//	POST /api/v5/getXinShenRecoverStartTime
//	POST /api/v5/recoverXinShenValue
//	POST /api/v5/upgradeXinShenLevel
//
// # 未实现端点与原因
//
//   - POST /api/v5/getLianGongState、getLianGongData、lianGongStart、lianGongFinish、
//     lianGongUseXingGongSan 属于 fz_api/meridian.py 的练功（经脉）域, 本仓库尚未
//     移植 meridian, 因此按非目标跳过, 不伪造成功。
//   - GET /api/v5/get_technique_list 属于 IntelligenceSystemController 的江湖秘辛
//     （fz_boot_server 的情报账）, 与拳脚 techniqueLevel 无关, 跳过。
//   - zhao_practice、get_zhao_practiceInfo、gift_zhao_page、forget_zhao_page 虽然
//     写在 fist_liangong.py 里, 但官方路由归 HomelandController 的陪练/招式域;
//     本仓库没有 homeland/陪练账, 跳过。
//   - start_hang_up_task、stop_hang_up_task、record_click_task、
//     get_hangUp_yashi_time、upload_abnormal_hangUp_task（以及只存在于 Python
//     的 get_hangUp_task_info、test_reset_hang_task）属于 HangUpTaskController 的
//     挂机域, 依赖陪练/雅士/挂机收益配置, 本仓库未移植, 跳过。
//   - POST /api/v5/get_fistFootShop_info、set_fistFootShop_dailyCost、
//     buy_fistFootShop_dailyGoods、buy_fistFootShop_specialOffer 属于
//     FistFootShop 商店域（CommonController）, 不在 fist_main/fist_liangong 范围。
//   - POST /api/v5/test_set_meridian_talent_page 属于 meridian 域。
//
// # 状态归属
//
// 所有状态写角色档的 `_fist` 字段（JSON 字符串）, 通过 roledata.Update 串行化:
//
//	unlocked/starterExpGranted/accpoint/reflectExp/feelPoint/characterPoint
//	branchExp (5 分支阅历) / flags (任务解锁标记) / tasks (完成/冷却记录)
//	guaji {taskId,startTime,speedUpTime}
//	talentPage/currPageIndex/techLv/charInUse/charUnused/pageReset
//	xsInit/xsLevel/xsCurr/xsLast/xsRecoverStart
//	tiliInit/tili/tiliMax
//	jingInit/jingSeen/jingSpent
//
// Python 把拳脚与练功分成 fist_main_state.json / fist_liangong_state.json 两份账,
// 这里合并为一份, 因为二者共享角色身份且必须原子结算（如回溯同时清技巧、退感悟点、
// 扣元宝）。客户端上传存档会整体替换该字段（与 anniversary / mailbox 的
// `_anniversaryLogin` / `_mailboxClaims` 同一取舍）。
//
// 元宝是账号级货币, 真源是 wallet.Ledger; 回溯扣费在角色档更新内完成, 幂等键为
// `fist:reset:<account>:<userid>:<page>:<nextRecall>`, 响应丢失后重试不会二次扣款。
// 物品奖励用 roledata.Role.AddItem 与角色档在同一次 Update 内写入; 不走
// economy.Service 是因为它会再开一次 roledata.Update, 既不能原子, 也会在同一角色
// 锁上自锁（见 service.go）。
//
// # 内嵌内容快照 (assets/*.json)
//
// 运行时加载本模块的数据：
//
//	params.json        fistFootConst + liangongParamsConf 关键参数
//	branches.json      5 分支 × 500 级阅历阈值
//	tasks.json         146 条修行任务: 时长/标记/锻境门槛/冷却/奖励
//	techniques.json    50 条技巧: 分支/特性池/见解消耗/逐级感悟点消耗
//	characters.json    220 个特性 id + 15 个特性池 (id/weight)
//	progression.json   回溯价格 11 档 + 心神上限阶段 51 级
//
// 只保留服务端判定需要的列; 名称、描述、图标由客户端本地表提供。
// 未知技巧/特性/特性池一律回业务错误, 不假装成功。
//
// # 与 Python/官方实现的已知差异
//
//   - 修行任务时间窗: 与 Python 的 2026-09-28 决定一致, `starttime/endtime` 不再
//     造成 Lock（表里 39/146 条 endtime 停在 2022 年, 会卡死锻体链）。
//     `dive`（潜思等级）与 `contlevel`（技巧等级）门槛未参与判定, 与 Python 一致。
//   - cd 只实现 Interval（cd[0]==2, 秒）。真实表里只有 None(1)/Fixed(3), 二者
//     与 Python 一样不加冷却。
//   - 技巧回溯不再维护 `cleared` 隐藏表: 回溯直接删除 techLv/charInUse/charUnused,
//     效果与 Python 的「清空 + 隐藏」等价, 少一份会漂移的镜像。
//   - 特性槽位按客户端语义归一为「装备 1 条 / 未装备 1 条」; 领悟第二条特性时
//     覆盖未装备槽, 替换时旧装备直接丢弃。
//   - 精力: 读角色档 `jing`, 减去本模块记录的 `jingSpent`; 观察到 `jing` 变化时
//     清零旧账。角色档没有 `jing` 时按 Role.lua 基础值 100 结算。
//   - Python 的 `ctx.ok` 给所有 dict 应答补会话级 dataVer; 这里用注入的
//     dataver.Counter 给每个成功应答补 `data` 中的 `dataVer`（客户端
//     ServerActionSystem:__saveAction 需要数字）。
//   - 官方控制器对部分天赋接口要求先解锁; Python 的实现（本移植的真源）只在
//     创建/查询/修行/回溯上做门禁, 这里保持 Python 口径。
//   - 「拳脚系统还未开启」统一回 errcode 2（官方控制器口径）。Python 只在
//     get_fist_info/reset 用 2, 其余分支用默认 1; 客户端对两者都只走失败回调,
//     统一成 2 更符合官方语义。
//   - create_fist_info 允许重复调用并重发面板（Python 行为）; 官方控制器在
//     第二次调用时回「拳脚系统已解锁」。私有服重放/重连更常见, 保留 Python 口径。
//
// # 审计修复补充 (G3-45/G7-221/G7-261 / G7-327 / G7-329 / G2-97)
//
//   - 旧档首次领悟只写 charUnused 的特性在一次性 slotMigrated 迁移里搬入
//     charInUse；迁移标记落盘后 GM 写入的未装备槽不再被搬运。
//   - Fixed CD (cdType=3) 51 条任务的 count/weekday/hour/minute/second 逐条
//     取自官方 tasks.lua（taskcd.go）；taskState/FinishTask 按官方周期公式
//     计数并写 CDEnd，达到周期上限后进入冷却，不再无限重复领奖。
//   - finish_fist_task 背包满(bagEnough!=1)不再拒绝：type=3 道具通过注入的
//     邮箱投递「修行任务」系统邮件，reward 照常回显；mailer 由 app 组合根注入。
//   - 新增 UsePracticeXinShen/AddPracticeXinShen/UsePracticeTili/AddPracticeTili
//     供经脉练习域收付心神/笃志，仍由本包独占 _fist 读写。
//   - jingSpent 对账仍只以角色档 jing 值变化为清零信号；GM/存档把 jing 写回
//     同值时无法从 roledata.Role 观察（无修改序号/mtime，待 roledata 域支持）。
package fist
