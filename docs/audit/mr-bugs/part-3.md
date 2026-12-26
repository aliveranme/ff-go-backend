# main-reverse 开发期游戏缺陷清单 · Part 3（docs 67–83）

## 覆盖文档（18 篇）

- `docs/67-content-baseline-2026-11-15.md`（内容基线工具；无游戏缺陷条目，仅“已知数据特征（非缺陷）”）
- `docs/67-mumu-e2e-2026-11-16.md`
- `docs/68-ai-dev-pipeline-2026-11-15.md`（流程文档；仅收录第 6 节服务端不变量对应的 4 条缺陷/约束）
- `docs/69-teacher-gm-contribution-prestige-2026-11-16.md`
- `docs/70-school-task-audit-2026-11-16.md`
- `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md`
- `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md`
- `docs/73-selfskill-affix-list-2026-11-16.md`（与 71 同源，去重后并入 G3-40/41/42）
- `docs/74-privilege-currency-audit-2026-11-16.md`
- `docs/75-save-backup-reliability-2026-11-16.md`
- `docs/76-gm-label-optimization-2026-11-16.md`（GM 文案精简；无游戏功能缺陷条目）
- `docs/77-pr-search-merge-2026-11-16.md`
- `docs/78-skill-detail-all-2026-11-16.md`
- `docs/79-skill-anim-default-11-2026-11-16.md`
- `docs/80-save-transfer-diagnostics-2026-11-16.md`
- `docs/81-official-multi-role-feasibility-2026-11-16.md`
- `docs/82-save-multi-role-migration-2026-11-16.md`
- `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md`

**条目总数：130（G3-01 ～ G3-130）**

> 说明：同一问题跨文档重复时合并为一条并列出全部来源；`main-reverse 状态` 取文档记录（已修复 / 未修复 / 待决策 / 客户端侧）；`Go 审查点` 为 Go 独立实现逐项核对方向。路径均相对 `F:\Projects\main-reverse\`。

## 缺陷清单

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则/修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| G3-01 | 地图/客户端 | 金牛武馆点击「查看全图」无可见反应；`MapLayer:initTotalMapUI()` 在 `_currMap.mid ~= nil` 时直接 return，但按钮仍显示并绑定切换逻辑 | 无官方对照；该分支应隐藏/置灰按钮或补齐全图面板 | `docs/67-mumu-e2e-2026-11-16.md:31-34` | 未修复（未改代码，待复核） | 确认 Go 地图/副本配置返回的 `mid` 与客户端全图分支一致，服务端不阻断全图数据 |
| G3-02 | 地图/副本 | 弹层按钮「离开 / 离开副本」多次 adb 点击无响应，同屏左上返回箭头有效；疑弹层命中区或自动化坐标问题 | 无官方对照；弹层按钮应可点击并触发离开 | `docs/67-mumu-e2e-2026-11-16.md:35-36` | 未修复（待复核） | 检查 Go 副本离开/退出接口与弹层状态码字段，确保前端点击可完成离开请求 |
| G3-03 | 活动/网络 | 活动首次打开偶发「网络连接失败，请检查网络是否正常」浮层，后续未复现 | 无官方对照；首次请求应稳定成功 | `docs/67-mumu-e2e-2026-11-16.md:42` | 待决策（待冷启动复测） | 检查 Go 活动入口首包是否冷启动超时或误报网络失败 |
| G3-04 | 存档/协议 | 启动上传对业务失败返回错误时，客户端当作网络错误无限重试并锁界面 | 服务端不变量：启动上传业务失败也必须 `return true` | `docs/68-ai-dev-pipeline-2026-11-15.md:170` | 已修复（约定） | 检查 Go 启动/存档上传在业务失败时仍返回成功壳，错误放业务字段 |
| G3-05 | 钱包/通用 | 客户端浮点收益直接入账可能产生非整数或负数余额 | 钱包币种恒为整数；浮点按 floor、负数按 0 归一 | `docs/68-ai-dev-pipeline-2026-11-15.md:169` | 已修复（约定） | 检查 Go wallet 入账是否统一整数化、floor 与负数归零 |
| G3-06 | 钱包/商店 | 扣款/入账未走同一钱包函数、缺 `ref`/流水，买+卖对账返回 409 | 所有扣款/入账走同套钱包函数并生成 `ref`/流水 | `docs/68-ai-dev-pipeline-2026-11-15.md:171` | 已修复（约定） | 检查 Go 所有货币变动是否走统一 ledger 并写 `ref`/流水 |
| G3-07 | 家园/储物 | 家园/地皮/发薪/储物回落到包根旧账而非角色作用域 | 按角色作用域读取，禁止回落根账 | `docs/68-ai-dev-pipeline-2026-11-15.md:172` | 已修复（约定） | 检查 Go homeland 相关读取是否按 `roleId` 作用域 |
| G3-08 | 师门/GM | GM「师门日常建设相关」缺师门贡献点/声望修改，类型只到 16 | 官方 GM 需支持师门贡献点/师门声望修改 | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:12` | 已修复 | 检查 Go GM 钱包映射是否支持 `gongxiandian`/`prestige` 并校验余额 |
| G3-09 | 师门/声望 | 声望增加后界面不显示；宿主内联 `get_user_prestige` 恒回 `total: 0` | 从唯一钱包 `prestige` 读取并返回 `title`/`total`/`prestige` | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:13`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:46-47` | 已修复 | 检查 Go 师门声望读取是否取钱包 `prestige`，宿主兜底不返回固定 0 |
| G3-10 | 师门/请安 | 地图师傅「请安」按钮不出现；旧逻辑只比 `role.id == teacherId`，动态 NPC 的 `id/realTeacher/baseId` 不匹配 | 按 `id`/`realTeacher`/`baseId` 三键匹配 | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:14` | 已修复 | 检查 Go 师傅/请安识别是否用 `realTeacher`/`baseId` 稳定映射 |
| G3-11 | 师门/请安 | 请安贡献值不对：旧常量 `{1:10}`，官方普通百姓 500、江湖名士 2500 | `DEVOTE_GIFT` 普通 500、名士 2500 | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:15` | 已修复 | 检查 Go 请安奖励数值与名士判定 |
| G3-12 | 师门/请安 | 请安无每日一次闸门，3 秒限时标记可反复请安刷到 4000 | 每日一次，第二次返回非 0（客户端文案「你今天已经请过安了！」） | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:15` | 已修复 | 检查 Go 是否按角色记录 `greet_day` 并拒绝同日重复 |
| G3-13 | 师门/日界 | 请安日界用 UTC（北京 08:00），北京 05:00–08:00 的请安被算成前一天 | 游戏日 05:00 切日（`GetTime()-5*3600`） | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:16` | 已修复 | 检查 Go 请安/任务日界是否统一用本地时间减 5 小时 |
| G3-14 | 师门/账本 | 请安被计入师门任务 4000 日额度，挤占任务贡献点；客户端 `/4000` 只表示师门任务当日贡献 | 4000 日上限只累计师门任务（`type==5`），请安不占额度 | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:17` | 已修复 | 检查 Go 师门每日上限只统计任务贡献，不含请安 |
| G3-15 | 师门/提交 | 师门任务无法提交；`TeacherGuaJiTaskUtil:getReward` 读 `data.buff.shimenbuff1`，服务端只回 `currency` 导致 nil 索引，回调中断在奖励/`callback(true)` 之前 | 服务端补 `buff`（掌门令 +10% 真加成） | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:18` | 已修复 | 检查 Go 挂机任务奖励回包是否带 `buff`/`shimenbuff1` 且数值计入 |
| G3-16 | 师门/任务 | 师门任务无法领取；`teacherGuaJiTask` 未初始化/空时直接 `pairs`/下标；旧进行中缺 `endTime`、旧已提交缺 `submitTime` 触发 `assert(false)`；散人点任务也 `assert` | 补空表、坏状态退回已接取或清记录；无门派返回不可接，不 assert | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:19` | 已修复 | 检查 Go 师门任务列表/接取对空数组、缺字段、无门派返回可消费空态 |
| G3-17 | 师门/存档 | 接取/提交状态只改内存不落档，重登/切图被旧存档盖回 | 每个状态变更后 `User:saveRole()` | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:20` | 已修复 | 检查 Go 师门任务状态是否持久化并在重登/切图后不倒退 |
| G3-18 | 师门/数值 | 任务奖励数字偏大：`actionBuff` 条件 `2010-01-01 ~ 2099-12-31` 恒真，永久 ×1.5（物品 ×2）；与官方 640/800/1200 声望、200/400 贡献不符 | 官方基础声望 640/800/1200、贡献 200/400；移除无条件加成 | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:21` | 已修复 | 检查 Go 师门任务奖励不应用永久倍率，数值对齐官方档位 |
| G3-19 | 师门/数值 | 额外奖励几乎不出：判据 `averageWCD*100 < random(1,100)` 写反 | 仅当 `random(1,100) > floor(averageWCD*100)` 才跳过 | `docs/69-teacher-gm-contribution-prestige-2026-11-16.md:22` | 已修复 | 检查 Go 额外奖励随机判定方向与完成度阈值 |
| G3-20 | 师门/客户端 | 旧普通师门任务整链不可达：无 `pushLayer("TeacherTaskLayer")`、`Role_Task:obTask` 无调用、按钮代码注释 | 官方客户端有多套任务入口；当前仅挂机任务可达 | `docs/70-school-task-audit-2026-11-16.md:4-13` | 客户端侧 | Go 若保留旧普通师门任务路由需确认契约，否则标记废弃、挂机任务单轨 |
| G3-21 | 师门/指派 | 指派链不完整：`get_same_menpai_user_list` 恒空、`get_zhipai_task_reward` 恒空、记录缺 `is_get/reward_id/from_username`、无被指派人镜像 | 无官方对照；需补完整闭环或隐藏指派按钮 | `docs/70-school-task-audit-2026-11-16.md:21`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:20`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:59` | 未修复 | 检查 Go 指派/同门查询/指派奖励接口及记录字段是否实现 |
| G3-22 | 师门/商店 | 声望商人 `shengwang` 取头衔表最高门槛（实测 80000）而非钱包 `prestige`，`title` 硬编码「广结善缘」 | 按钱包 `prestige` 返回当前头衔与数值 | `docs/70-school-task-audit-2026-11-16.md:22` | 未修复 | 检查 Go 声望商人返回的 `shengwang`/`title` 是否按钱包 `prestige` 计算 |
| G3-23 | 师门/商店 | 声望商人 `price` 硬写 0、商品 `need=0` 且永久 7.5 折，贡献点不扣可免费拿 | 使用 `storeItem.buyPrice`/真实货架价并扣贡献点 | `docs/70-school-task-audit-2026-11-16.md:22` | 未修复 | 检查 Go 声望商店是否校验货架价、折扣条件与余额扣减 |
| G3-24 | 师门/挂机 | 旧档/异常档 `GUAJI`/`TO_SUBMIT` 缺 `trendList`，`getTaskAverageWCD` 直接 `assert(false)`，一提交就 Lua 报错卡死 | 列表刷新时退回 `ACCEPT` 并清 `start/end/submit` | `docs/70-school-task-audit-2026-11-16.md:23` | 未修复 | 检查 Go 奖励计算对缺失 `trendList` 空值兜底并允许状态回退 |
| G3-25 | 师门/背包 | 背包容量不足时提交/取消只静默 `callback(false)` 无 `PopText`，任务一直待提交；docs/71 已给领取侧加提示，取消路径待核 | 提示「背包空间不足，无法领取/提交」并保留任务 | `docs/70-school-task-audit-2026-11-16.md:24`; `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:156-157` | 未修复（领取侧已修复，取消侧待核） | 检查 Go 背包满错误码/原因是否明确，客户端能提示而非静默失败 |
| G3-26 | 师门/客户端 | `completeTask(self.task, function()...)` 传回调，但 `completeTask(task)` 只 1 参；挂机到点完成后列表不刷新仍显示「进行中」 | 完成后刷新任务列表 | `docs/70-school-task-audit-2026-11-16.md:25` | 未修复 | 检查 Go 任务状态查询是否返回最新状态供列表刷新 |
| G3-27 | 师门/日界 | 指派记录 `day` 用 `int(time.time()) // DAY`（UTC 日界，北京 08:00），05:00–08:00 记录提前/延后消失 | 05:00 游戏日 | `docs/70-school-task-audit-2026-11-16.md:26` | 未修复 | 检查 Go 指派记录日期字段是否用 05:00 游戏日 |
| G3-28 | 师门/GM | GM「重置贡献点/接取次数」只写角色档本地字段、`date` 用 00:00；服务端 `teacher_awards.today` 不归零，当天任务仍按旧额度封顶 | 重置服务端日账；`date` 用 05:00 游戏日 | `docs/70-school-task-audit-2026-11-16.md:27` | 未修复 | 检查 Go 是否提供 GM 重置接口同步清零师门日账/接取次数 |
| G3-29 | 师门/声望 | `social_family._today()` 每日声望上限 `PRESTIGE_DAILY_CAP` 用本地 00:00 重置，与 05:00 游戏日不一致 | 05:00 游戏日重置 | `docs/70-school-task-audit-2026-11-16.md:28` | 未修复 | 检查 Go 每日声望上限日界 |
| G3-30 | 师门/客户端 | 挂机任务 `refreshType=2` 用 `Helper:diffWithDate`（本地 00:00 日界）判断可再次接取，任务 00:00 就恢复可接 | 待确认原版；应与 05:00 日切一致 | `docs/70-school-task-audit-2026-11-16.md:29` | 待决策 | 检查 Go 接取冷却/日限是否与客户端日界一致 |
| G3-31 | 师门/商店 | `update_menpai_gongxiangdian` 完全信任客户端 `points` 符号/数值与 `itemId`，可低价买或卖任意物品换贡献 | 至少校验货架、物品与价格上限 | `docs/70-school-task-audit-2026-11-16.md:30` | 未修复 | 检查 Go 贡献商店/回收接口是否服务端校验商品、价格与数量 |
| G3-32 | 师门/钱包 | `add_currency_number` 信任客户端 `currency` 任意币种/金额，只按 `addType` 分流；挂机奖励可伪造（如直接加元宝） | 按 `addType='guajiTask'` 白名单 `prestige/yinpiao/gongxiandian` + 单次上限 | `docs/70-school-task-audit-2026-11-16.md:31`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:11`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:36-42` | 已修复（docs/72） | 检查 Go 通用加币接口按 `addType` 白名单、币种和上限校验 |
| G3-33 | 师门/账本 | `teacher_awards.awards`/`assignments` 只增不删，钱包 JSON 长期膨胀（挂机奖励 `guajiAwards` 后续限 300 条） | 按天/最近 N 条裁剪 | `docs/70-school-task-audit-2026-11-16.md:32`; `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:153` | 未修复（仅挂机奖励已限长） | 检查 Go 师门奖励/指派记录是否按天或条数裁剪 |
| G3-34 | 师门/客户端 | 普通任务 `setTeskDsc` 用 `teacherjob["江湖进度"][jindu-1]`，`jindu=0/1`（新号）或 >41 时键不存在直接崩；空 `mapList` 无兜底 | 钳制到 1..40 并兜底 `mapList` | `docs/70-school-task-audit-2026-11-16.md:33` | 未修复（旧链不可达） | Go 若支持普通师门任务需钳制进度索引、处理空地图列表 |
| G3-35 | 师门/客户端 | 普通任务 `getFamilyDsc` 对空门派/`youxia` 返回 nil，入口访问 `familyTab.position/tasknpc` 崩溃 | 无门派不显示任务入口 | `docs/70-school-task-audit-2026-11-16.md:34` | 未修复（旧链不可达） | Go 普通师门任务需对无门派/游侠返回空门禁 |
| G3-36 | 师门/存档 | `completeOrdinaryTeacherTask` 写 `isComplete="Y"` 后未 `saveRole()`，崩溃/强退可能回退 | 状态写入后落档 | `docs/70-school-task-audit-2026-11-16.md:35` | 未修复（旧链不可达） | Go 任务完成状态持久化后再回包 |
| G3-37 | 师门/状态 | `TeacherGuaJiTaskUtil:setTaskState` 直接修改全局 `Mission[taskId]` 配置表当状态容器 | 状态应 clone/按角色存 | `docs/70-school-task-audit-2026-11-16.md:36` | 未修复 | 检查 Go 任务状态是否每角色独立存储，禁止改配置模板 |
| G3-38 | 师门/数值 | 额外奖励概率 `floor(wcd*100)` 为 0 时恒为 0，低完成度永远无额外奖励 | 待确认原作是否 `math.random() <= wcd` | `docs/70-school-task-audit-2026-11-16.md:37` | 待决策 | 检查 Go 低完成度额外奖励概率公式是否与官方一致 |
| G3-39 | 师门/客户端 | 任务列表来自 `pairs(taskList)` 无排序，每次打开顺序可能变化 | 稳定排序 | `docs/70-school-task-audit-2026-11-16.md:38` | 未修复 | Go 返回的师门任务列表应稳定排序 |
| G3-40 | 自创武学 | 自创招式高级词缀永远不出现：`_roll_affixs` 只抽 `isRandom=1` 的 1xxxx 随机池（55 条），3xxxx/4xxxx 固定档未使用；修复同时将新建品质固定为神通（quality=4） | 按词缀规则：品质 2 用 1xxxx、品质 3 用 3xxxx、品质 4 用 4xxxx；剔除 `effect1` 负数词缀 | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:12-33`; `docs/73-selfskill-affix-list-2026-11-16.md:7-23` | 已修复 | 检查 Go selfskill 词缀抽取是否按品质选官方档位最高值池并过滤负值 |
| G3-41 | 自创武学 | 官方 3/4 档仅 3 个正面家族（`atkU01/hitU01/hurtU01`），6 词缀槽必然重复；无第 4/5/6 个高档家族官方数据 | 不伪造官方数据；重复或跨档混抽需另行决策 | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:44-46`; `docs/73-selfskill-affix-list-2026-11-16.md:22-23` | 待决策 | 检查 Go 是否允许高档词缀重复及是否与官方数据一致 |
| G3-42 | 自创武学 | `zhaosTrait.lua` 157 条特性名中 149 条无对应词缀数值规则，`词缀规则` 只覆盖 8 个 affixId | 只用表内真实数值档，不补造 | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:44-45`; `docs/73-selfskill-affix-list-2026-11-16.md:3-5` | 待决策 | 检查 Go 自创/招式特性系统只消费有数值规则的词缀，避免空规则崩溃 |
| G3-43 | 拳脚 | 拳脚技巧首次领悟特性被服务端一律写 `charUnused`，客户端首次为已装备，重登后服务端回成未装备，特性显示重置/消失 | 无 `charInUse` 时新特性写 `charInUse`；已有装备特性才写 `charUnused` | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:50-58` | 已修复 | 检查 Go `grasp_technique_feature` 首次装备位判定与 `charInUse`/`charUnused` 写入 |
| G3-44 | 拳脚 | 技巧无 `techLv` 时不在 `techniqueList`，`_effects_of` 跳过，特性仍不显示 | `techniqueList` 按 Lv1 补全已学技巧 | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:62-66` | 已修复 | 检查 Go `get_fist_info` 返回的 `techniqueList` 是否覆盖所有已拥有技巧 |
| G3-45 | 拳脚/存档 | 老档该技巧无 `charInUse` 但 `charUnused` 有 1 条时，首次装备特性未恢复到装备位 | 老档一次性迁移第一条到装备位 | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:67-69` | 已修复 | 检查 Go 读取拳脚老档是否兼容首次特性迁移 |
| G3-46 | 拳脚/GM | 迁移每次读取都执行，GM 刚写入 `charUnused` 的会被自动挪进 `charInUse`，面板「加了但没加」；回归中 `get_fist_info` 出现 GM 加的特性 | 迁移一次性，写 `featureMigrateV` 标记 | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:70-72`; `docs/75-save-backup-reliability-2026-11-16.md:146` | 已修复 | 检查 Go 迁移逻辑是否有一次性版本标记，避免重复搬运 |
| G3-47 | 师门/客户端 | 师门加速按钮与 cancel/close 三按钮重叠（命中区冲突） | 按钮缩为 220×110，与 cancel/close 各留 6px | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:88-91` | 已修复 | 服务端无关；确认 Go 加速接口仅接受 `hours=5`、`cost=50` |
| G3-48 | 师门/钱包 | 加速成功后未把服务端返回 `yuanbao` 同步回角色本地镜像，主界面元宝不立即变化 | 扣费应答返回最新元宝并回写镜像 | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:96` | 已修复 | 检查 Go `speed_up_teacher_task` 回包是否返回最新 `yuanbao` |
| G3-49 | 师门/幂等 | `record_id` 由 `task.id + 秒级 startTime + userid + random` 组成；旧实现同秒取消重开可能复用旧缓存导致奖励不结算 | 幂等键需唯一，含随机后缀 | `docs/71-selfskill-affix-fist-feature-teacher-speed-2026-11-16.md:147-148` | 已修复 | 检查 Go 挂机奖励幂等键是否含唯一后缀，防同秒重开碰撞 |
| G3-50 | 师门/钱包 | 挂机任务声望/贡献/银票只回显不保证入账：旧服务端 `add_currency` 返回 `None` 仍回 `{value=客户端值}`，面板显示获得但余额不变 | 必须真实入钱包并返回权威余额 | `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:24-29`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:46-47` | 已修复 | 检查 Go 挂机奖励是否真实入钱包、返回权威余额而非回显 |
| G3-51 | 师门/账本 | 挂机任务贡献点未进入 `teacher_awards.today` 账本且不受 4000 日上限，与普通任务 `add_devote_point(type=5)` 口径分裂 | 贡献进师门日账并按 4000 截断 | `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:30`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:39` | 已修复 | 检查 Go 挂机贡献是否更新师门日账并受日上限约束 |
| G3-52 | 师门/幂等 | 幂等键在 `items_state.guajiAwards`；钱包已入账但 `items_state` 落盘失败时可能重复发放 | 钱包与幂等记录一次原子保存 | `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:32`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:41-42` | 已修复 | 检查 Go 奖励幂等是否与钱包同事务保存 |
| G3-53 | 任务/账本 | 主线/主动任务 `BaseTask` 直接客户端 `addAttr`/`addItemCount`，服务端无任务奖励流水、不独立核算 | 单机服可依赖角色档；不能称服务端独立核算 | `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:14`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:52-54` | 待决策 | 检查 Go 是否接受客户端终值及是否需要主线奖励审计 |
| G3-54 | 任务/账本 | 每日任务/限时历练/挑战地图通关服务端只记领取状态、不写 `items_state`，奖励物品仅客户端角色档 | 领取状态真实；物品需客户端档持久化 | `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:15-17`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:55-56` | 待决策 | 检查 Go 这些活动奖励物品是否需要服务端背包入账 |
| G3-55 | 挑战地图/账本 | 挑战地图任务奖励服务端 `_ic().grant` 与客户端 `fromNetworkGrantGoods` 各写一次，无双计去重标记 | 需统一去重，避免同一物品双计 | `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:18`; `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:57-58` | 未修复 | 检查 Go 挑战地图任务奖励是否与客户端重复发放 |
| G3-56 | 背包/物品 | 礼包/宝箱 `timeend` 已全部清除，但仍有动态时限：`tlyaos` 每日钥匙到 24:00、`shihe_*` 食盒 2 小时、2017 菊花酒 `timeend="$S20171111"`（存档中存在会立即判过期） | 若目标“背包所有可使用物品不过期”，需处理这三处动态时限 | `docs/72-task-rewards-and-item-expiry-audit-2026-11-16.md:88-109` | 待决策 | 检查 Go 物品过期/使用逻辑是否与官方 `Items` 定义一致，旧节庆物品如何处理 |
| G3-57 | 名士/钱包 | 名士每日元宝/美誉/银票未真实入账：客户端 `TransCheck` 不处理 `yuanbao/meiyu/yinpiao`，旧 `get_reward_2` 只核销订单 | 官方 `get_jhms_desc`：`yuanbao=100`、`money=20000`、`exp=10000`、`pot=10000`、`meiyu=5`、`yinpiao=0`；服务端真实入账 | `docs/74-privilege-currency-audit-2026-11-16.md:19-32` | 已修复 | 检查 Go `get_reward_2` 是否按 `title_receive_per_day` 真实入账四项并幂等 |
| G3-58 | 名士/钱包 | 官方字段 `yinpiao=0`，但介绍文本写「家园开启后每日100银票」，未补发 | `is_homeland=1` 时补 100 银票 | `docs/74-privilege-currency-audit-2026-11-16.md:29`; `docs/74-privilege-currency-audit-2026-11-16.md:60` | 已修复 | 检查 Go 名士每日福利是否在家园开启时补 100 银票 |
| G3-59 | 名士/邮件 | 名士开通赠礼被 `_ensure_system_mails` 无条件发给所有账号（白送福缘丹2、武学要领500） | 仅 `privilege_expired.yueka_expired_time > now` 才补发 | `docs/74-privilege-currency-audit-2026-11-16.md:48-52` | 已修复 | 检查 Go 名士赠礼发件是否校验有效名士/未过期 |
| G3-60 | 名士/经济 | 每日福利只按 `trans_id` 幂等、非按游戏日唯一；客户端伪造新 `trans_id` 可重复领取 | 待决策是否加游戏日唯一闸 | `docs/74-privilege-currency-audit-2026-11-16.md:34-35` | 待决策 | 检查 Go 是否按游戏日限制名士每日福利领取 |
| G3-61 | 名士/背包 | 每日掘金铲仅客户端本地 `TransCheck` 入背包，服务端不记 items | 官方文本：每日可领取一把掘金铲 | `docs/74-privilege-currency-audit-2026-11-16.md:58` | 未修复 | 检查 Go 是否需记录并服务端发放每日掘金铲 |
| G3-62 | 名士/师门 | 「师门残页商人免费刷新一次」仅客户端文案（`SalesLayer.lua:790`），服务端 `fresh_task_by_yuanbao` 无名士免费分支 | 官方文本：每日师门残页商人免费刷新一次 | `docs/74-privilege-currency-audit-2026-11-16.md:62` | 未修复 | 检查 Go `fresh_task_by_yuanbao` 是否识别名士每日免费一次 |
| G3-63 | 名士/特权 | 吃药上限 4 次、家园货币兑换 +5 次、管家每日忠诚 +4、每周游字令上限 +30、梦境入梦概率 +10% 均未接入名士特权 | 按官方 `get_jhms_desc` 12 条特权逐项实现 | `docs/74-privilege-currency-audit-2026-11-16.md:63-67` | 未修复 | 检查 Go 对应活动/家园/梦境模块是否读取名士特权并计入 |
| G3-64 | 名士/角色 | 最大精力 +100 未写入角色 `jingMax` 或邮件（`title_name.desc=最大精力值+100`、`title_receive_once_prize.jingli_max=100`） | 官方描述最大精力值 +100 | `docs/74-privilege-currency-audit-2026-11-16.md:71-72` | 未修复 | 检查 Go 名士开通是否增加 `jingMax` 100 |
| G3-65 | 雅士/活动 | 藏经阁残页 9 折旧版返回 `FAR_FUTURE` 且只显示折扣、实际按原价扣 | 雅士藏经阁 9 折真扣，返回真实 `yashiExpiredTime`/`discountPrice` | `docs/74-privilege-currency-audit-2026-11-16.md:79` | 已修复 | 检查 Go 藏经阁列表与购买均按 9 折且过期时间来自特权账本 |
| G3-66 | 雅士/账本 | 雅士专属福利额度存全局 `misc_extra_state.yashi.point`，多角色会串 | 额度应账号/角色作用域隔离 | `docs/74-privilege-currency-audit-2026-11-16.md:80` | 未修复 | 检查 Go 雅士额度作用域是否按角色/账号隔离 |
| G3-67 | 雅士/特权 | 部分活动接口仍返回 `yashi_expired_time=FAR_FUTURE`，客户端显示已拥有但服务端 `privilege_expired=0` | 以特权账本为准 | `docs/74-privilege-currency-audit-2026-11-16.md:81` | 未修复 | 检查 Go 活动接口是否统一从 `privilege` 账本读雅士过期时间 |
| G3-68 | 商城/钱包 | 限时礼包购买未把 `client_trans_id` 记入 `transactions`，丢响应重试会二次扣款（588 礼包） | 按 `client_trans_id` 记录回执并重放 | `docs/74-privilege-currency-audit-2026-11-16.md:85-88` | 已修复 | 检查 Go 限时礼包购买是否按 `client_trans_id` 幂等回放 |
| G3-69 | 存档/导出 | 导出先 `sha256(file)` 再 `ZipFile.write(file)` 读文件，导出期间存档被写导致 manifest 与包字节不一致，自己的导入器拒收自己的备份 | 同一批字节写 zip 并计算 hash | `docs/75-save-backup-reliability-2026-11-16.md:25` | 已修复 | 检查 Go savetransfer 导出是否单次流式读取并同一字节算 hash |
| G3-70 | 存档/导出 | 直接写最终 `.zip`，导出中途被杀/断电留残缺包，列表可选中但导入必失败 | 写 `.zip.part`，校验通过后 `os.replace` | `docs/75-save-backup-reliability-2026-11-16.md:26` | 已修复 | 检查 Go 导出是否先写临时包再原子改名 |
| G3-71 | 存档/导出 | 写后不复读校验，压缩器/磁盘短写/截断不会被发现 | 重开 zip 逐条校验 size/sha256/路径/总数 | `docs/75-save-backup-reliability-2026-11-16.md:27` | 已修复 | 检查 Go 导出后是否复读校验 manifest 与条目 |
| G3-72 | 存档/导出 | 导出不检查导入上限，可生成 >200 MiB / >500 文件必失败包 | 写入前/流式写入双重检查 `MAX_TOTAL`/`MAX_FILES` | `docs/75-save-backup-reliability-2026-11-16.md:28` | 已修复 | 检查 Go 导入/导出上限常量与执行一致 |
| G3-73 | 存档/导入 | v1 导入逐文件写失败即返回，前面文件已覆盖；`import_pending` 留根目录永久拦截客户端上传 | 写前保存原始字节、失败逆序回滚、删除 pending | `docs/75-save-backup-reliability-2026-11-16.md:29` | 已修复 | 检查 Go v1 导入失败是否完整回滚并清理 pending |
| G3-74 | 存档/导入 | v2 回滚只记已成功 append 的路径，`os.replace` 已生效后异常漏回滚 | 每次变更先登记后写/删，失败恢复全部 touched path | `docs/75-save-backup-reliability-2026-11-16.md:30` | 已修复 | 检查 Go v2 导入事务是否先登记全部变更路径再执行 |
| G3-75 | 存档/导入 | v1 包可含多份角色档或两条路径映射同一目标，后者覆盖前者，最后一份悄悄成为当前档 | 必须恰好一份角色档；目标路径去重 | `docs/75-save-backup-reliability-2026-11-16.md:31` | 已修复 | 检查 Go v1 导入是否限制单角色档并校验重复目标 |
| G3-76 | 存档/导入 | v2 导入不校验槽位/存档成对，有 `roleId` 无 `save.json` 也能落盘，登录后空档 | 每角色槽必须带 `save.json` 并校验 `userid`/slot index/active | `docs/75-save-backup-reliability-2026-11-16.md:32` | 已修复 | 检查 Go v2 导入前是否校验槽位与角色档成对及 active 有效 |
| G3-77 | 存档/导入 | v2 导入保留旧 `slot.file`，实际写 `saves/<roleId>.json`，槽位指向旧文件名导致切档/榜单读空 | 导入时 `slot.file` 归一为 `<roleId>.json` | `docs/75-save-backup-reliability-2026-11-16.md:33` | 已修复 | 检查 Go 导入后槽位文件名归一 |
| G3-78 | 存档/导入 | 导入的 `inherit_skin_state` 原样落盘，构造包可注入 `nextRole/heir` 顶掉当前角色或触发错误传承 | 导入执行 `_sanitize_inherit` 清空待领字段 | `docs/75-save-backup-reliability-2026-11-16.md:34` | 已修复 | 检查 Go 导入是否清洗传承待处理字段 |
| G3-79 | 存档/导入 | v2 不校验 `manifest.accountId` 与 `account.json` 一致及未来版本号 | 两者有值必须相等；版本 >2 拒绝 | `docs/75-save-backup-reliability-2026-11-16.md:35` | 已修复 | 检查 Go 导入是否校验 `accountId` 一致并拒绝未知版本 |
| G3-80 | 存档/导入 | 进程在导入中途被杀，内存回滚失效留半套档，下次启动不处理 | `import_transaction.json` + 原始字节日志 + 启动/入口自动恢复 | `docs/75-save-backup-reliability-2026-11-16.md:36` | 已修复 | 检查 Go 是否有导入事务日志与启动恢复流程 |
| G3-81 | 存档/写盘 | `os.replace` 后只 fsync 文件、目录项未持久化，断电可能回到旧文件名/丢新文件 | `write_json_atomic` 增加父目录 fsync | `docs/75-save-backup-reliability-2026-11-16.md:37` | 已修复 | 检查 Go 原子写后是否 fsync 父目录（平台兼容） |
| G3-82 | 存档/导出 | 导出失败仍可能返回成功路径，调用方/UI 误以为有备份 | 校验/rename 失败一律返回错误并清理 `.part` | `docs/75-save-backup-reliability-2026-11-16.md:38` | 已修复 | 检查 Go 导出失败路径不返回成功结果 |
| G3-83 | 存档/一致性 | 导出与部分 state 模块未共用同一锁，无法保证全局同一瞬间快照（仅保证文件内一致） | 若需全局一致，所有 state 写入口需共用锁 | `docs/75-save-backup-reliability-2026-11-16.md:174-176`; `docs/80-save-transfer-diagnostics-2026-11-16.md:161-162` | 待决策 | 检查 Go 存档导出是否覆盖全部状态写入锁或明确接受最终一致边界 |
| G3-84 | GM/检索 | PR 物品中文检索库旧版 9,353 条，缺 1,432 条且含 122 条颜色码，与当前有效物品表不一致 | 对齐当前有效物品表 10,785 条、去重、清洗颜色码 | `docs/77-pr-search-merge-2026-11-16.md:10`; `docs/77-pr-search-merge-2026-11-16.md:35` | 已修复 | 检查 Go GM 检索是否直接基于官方物品表而非硬编码旧库 |
| G3-85 | GM/检索 | 物品候选连点固定数量，无数量确认，不支持负数扣减 | 物品候选点入后输入数量，正数增加/负数减少 | `docs/77-pr-search-merge-2026-11-16.md:13` | 已修复 | 检查 Go GM 物品增减接口支持负数并校验数量 |
| G3-86 | GM/武学 | 武学满级会误处理知识类武学 | 跳过 `wxclassify=="zhishi"`（当前 64 门）及知识白名单 | `docs/77-pr-search-merge-2026-11-16.md:15-16` | 已修复 | 检查 Go GM 满级接口排除知识武学 |
| G3-87 | GM/武学 | 批量技巧/武学操作无失败隔离，单门异常中断整个批量 | 每门 `pcall`，结束报告识别/跳过/失败数 | `docs/77-pr-search-merge-2026-11-16.md:17` | 已修复 | 检查 Go 批量 GM 接口逐项失败隔离并返回汇总 |
| G3-88 | GM/物品 | `shoplist` 70 个 `itemId` 非物品模板（货币/代币/服务端商品），强行并入物品库会「能搜到但加不进」 | 虚拟商品不纳入 `getOneItemByKey` 模板 | `docs/77-pr-search-merge-2026-11-16.md:44` | 待决策（已知边界） | 检查 Go 物品模板解析区分虚拟商品/货币与可实例化物品 |
| G3-89 | 武学/详情 | 部分武学无法打开详情：`skillRes.lua` 699 vs `skill.lua` 774，91 门完全缺失 + 2 门缺 `battleQuality`，82 门攻击武学缺被动/武器，`getBasicSkill`/`__init` 直接 assert | 新战斗详情表非全量；缺失时回退旧详情或补默认 | `docs/78-skill-detail-all-2026-11-16.md:10-23`; `docs/78-skill-detail-all-2026-11-16.md:38-39` | 已修复 | 检查 Go 若下发武学详情/`skillRes` 是否覆盖 774 门并带 `battleQuality` |
| G3-90 | 武学/详情 | 旧详情面板空值崩溃/降级不足：`getSkill` false 仍访问 `skill.type`、`getAutoSkills()` nil 后 `#skills`、`standAnimName` nil、`zhao` nil 后 `getName`、缺 `skill` 访问 `weapontype`、自动招式含 nil、无 `wxclassify` 废案 `type=2` 动画被隐藏 | 全部降级不崩；缺待机补 `hand-stand1`、缺前跳补 `hand-jumpforward`、攻击补 `hand-attack1` | `docs/78-skill-detail-all-2026-11-16.md:25-32`; `docs/79-skill-anim-default-11-2026-11-16.md:57-62` | 已修复 | 检查 Go 武学数据字段完整性，客户端仍需空值兜底 |
| G3-91 | 武学/数据 | 主动技缺 2..10 重（54 废案 × 10 = 540 条）及 11 重口径；`ActiveZhao 7379→7919`、`ActiveZhaoAnim 7359→7930` | 第 11 重照抄第 10 重（官方 656/664 除 id 全字段相同）；2..10 按官方成长模型 | `docs/79-skill-anim-default-11-2026-11-16.md:12`; `docs/79-skill-anim-default-11-2026-11-16.md:38-40` | 已修复（扩展生成） | 检查 Go 主动技/重数数据是否支持 1..11 且 11 重字段复制 10 重 |
| G3-92 | 武学/动画 | `ActiveZhaoAnim` 缺 31 条官方动画，回退到六脉神剑兜底；补默认动作按 `methods` 或 `fist-attack1` | 全部 `ActiveZhao` 必须有动画，动作名在 `Animation` 池 | `docs/79-skill-anim-default-11-2026-11-16.md:14`; `docs/79-skill-anim-default-11-2026-11-16.md:22-24` | 已修复 | 检查 Go 动画资源 ID/映射是否覆盖全部 `ActiveZhao` |
| G3-93 | 武学/动画 | 82 门新详情攻击武学无被动/武器导致动画区隐藏/assert；`battleIdleAnim=0`、`battleRunAnim=0` 或 `animResId` 与武器模组不匹配时取空断言 | 默认空手 `11012`、待机 `1000`、前跳 `11002`，逐条 `pcall` 回退 `11012` | `docs/78-skill-detail-all-2026-11-16.md:56`; `docs/79-skill-anim-default-11-2026-11-16.md:48-52` | 已修复 | 检查 Go 下发动画/武器字段缺失时客户端回退；服务端保持字段契约 |
| G3-94 | 武学/描述 | 21 门旧武学描述为空，详情空白（如云龙心法） | 用 `skillRelation` 主动技描述合成「主动技名：主动技描述」，仍空给明确占位 | `docs/79-skill-anim-default-11-2026-11-16.md:53`; `docs/79-skill-anim-default-11-2026-11-16.md:72`; `docs/79-skill-anim-default-11-2026-11-16.md:78` | 已修复 | 检查 Go 武学描述字段是否可为空及前端占位协议 |
| G3-95 | 武学/武器 | 武器 ID 已不存在导致 `getWeaponResId` 异常 | `getWeaponResSafe` 回退空手资源 | `docs/79-skill-anim-default-11-2026-11-16.md:54` | 已修复 | 检查 Go 修正武器资源引用或保证旧武器 ID 可解析 |
| G3-96 | 武学/客户端 | `Skill.lua initSkillZhaoRelation()` 只注册 `zhaoId..2..10`，11 重 `getSkillIdByZhaoId` 返回 nil，`getZhaoLvLimit`/`getZhaoExpLimit` 反查断 | 注册 2..11 重（两棵镜像同步） | `docs/79-skill-anim-default-11-2026-11-16.md:82-95` | 已修复 | 检查 Go 若有 rank→skill 反查是否支持 2..11 重 |
| G3-97 | 武学/我的武学 | `BaseSkill:getSkillTypes()`/`getSkillThridTypes()` 直接调 `getBasicSkill`，缺 `skillRes` 的旧武学（云龙手/云龙爪等）assert，我的武学列表/详情整页打不开 | `pcall` 取基础类，缺失返回空表，分类名异常显示分类 ID | `docs/79-skill-anim-default-11-2026-11-16.md:99-106` | 已修复 | 检查 Go 武学列表返回的数据对客户侧缺 `skillRes` 场景不触发 assert |
| G3-98 | 武学/我的武学 | `BaseSkill:getDsc()` 直接返回旧 `skill.lua` 的 `dsc`，动物类/神龙等旧表为空，nil 传进 UI 异常 | 旧表空则读 `skillRes.dsc`，两边均空给明确占位 | `docs/79-skill-anim-default-11-2026-11-16.md:108-114` | 已修复 | 检查 Go 武学描述字段空值兜底 |
| G3-99 | 武学/详情 | 新详情 Presenter 标题/描述/主动技/被动招式/动画各段初始化未逐段 `pcall`，任一段异常整个详情面板打不开 | 各段 `pcall`；仅动画失败隐藏动画区，异常改用旧面板 | `docs/79-skill-anim-default-11-2026-11-16.md:119-121` | 已修复 | 检查 Go 详情数据异常时客户端可降级，服务端尽量补全字段 |
| G3-100 | 武学/我的武学 | `NormalSkillInfoPresenter`/`NeiGongSkillInfoPresenter` 的 `showLayer` 与详情入口无 `pcall`，异常直接打不开 | 共享 `showFallbackSkillInfo` 走旧 `TuJian` 回退 | `docs/79-skill-anim-default-11-2026-11-16.md:123-129` | 已修复 | 检查 Go 主面板所需字段完整性 |
| G3-101 | 武学/突破 | `zhaoBreakThrough` 只配置到 `Blevel=10`，rank11 无法正常突破升级 | 若允许升到 11 需补突破资源与升级 UI 表 | `docs/79-skill-anim-default-11-2026-11-16.md:148-149` | 未修复 | 检查 Go 突破/升级接口是否支持 rank11 或显式限制到 10 |
| G3-102 | 武学/数据生成 | PR 全库 `patch_activeZhao` 删所有 `use_*`、压 `cd/cost`、改 `learn_value`，会破坏正常武学；当前仅对 54 个废案主动技生效 | 收窄到 `wxclassify=0` 废案，不套全库 | `docs/79-skill-anim-default-11-2026-11-16.md:15`; `docs/79-skill-anim-default-11-2026-11-16.md:25-27`; `docs/79-skill-anim-default-11-2026-11-16.md:150` | 待决策（已收窄） | 检查 Go 主动技使用条件/cd/消耗规则不套用废案补丁 |
| G3-103 | 存档/导出 | 导出期间源文件变化未检测，产生「A 旧、B 新」的不一致快照却标成功 | 记录 `(size, mtime_ns, inode)`，发布前复 stat，变化则删 `.part` 拒绝 | `docs/80-save-transfer-diagnostics-2026-11-16.md:10-18` | 已修复 | 检查 Go 导出是否做源文件快照一致性校验 |
| G3-104 | 存档/导入 | v1/v2 无 `version` 字段被误判/误送导入器；未来版本未明确拒绝、非法字符串未报版本非整数 | 按 `state/*` 与 `account/*`/`roles/*` 路径推断版本；>2 拒绝 | `docs/80-save-transfer-diagnostics-2026-11-16.md:40-50` | 已修复 | 检查 Go `detect_archive_version` 路径推断与版本拒绝 |
| G3-105 | 传承/存档 | `finishNextRoleTask` 未拆客户端多包 `roleData.roleData`，把 wrapper 当角色对象，继承人 `name/userid` 丢 | 拆包取真实角色对象 | `docs/80-save-transfer-diagnostics-2026-11-16.md:56-57` | 已修复 | 检查 Go 传承完成接口是否兼容包装层 `roleData` |
| G3-106 | 传承/存档 | 传承完成未预落盘继承人档，客户端随后下载失败时账号槽指向不存在的 `saves/<newRole>.json` | 切换前按 active 新 role 预落盘 | `docs/80-save-transfer-diagnostics-2026-11-16.md:58-59` | 已修复 | 检查 Go 传承切换是否先落盘继承人档再切槽 |
| G3-107 | 传承/存档 | `nextRole` 未保留 `heirName`，玩家给继承人起的名字丢失 | `nextRole` 保存 `heirName`，`save_download`/迁移导出优先使用 | `docs/80-save-transfer-diagnostics-2026-11-16.md:60-61` | 已修复 | 检查 Go 继承人命名字段透传与导出 |
| G3-108 | 传承/存档 | 传承切换未读取前世 canonical save 第二元素（`jingMaxRecord` 等），`nextRole.roleSecond` 与角色档之第二元素为空 | 从前世完整档写入 `roleSecond` 并预落盘/v2 导出 | `docs/80-save-transfer-diagnostics-2026-11-16.md:62-64` | 已修复 | 检查 Go 传承切换是否继承第二元素（精力上限记录等） |
| G3-109 | 传承/存档 | 传承已切槽但客户端尚未下载窗口内，v2 导出未把 `nextRole.roleData` 写入包，备份缺新角色 | 导出时写为 `roles/<newRole>/save.json`，同时清洗 `nextRole/heir` | `docs/80-save-transfer-diagnostics-2026-11-16.md:65-67` | 已修复 | 检查 Go 导出是否覆盖待客户端下载的继承人档 |
| G3-110 | 传承/存档 | `inherit_skin_state` 历史/`inheritCount`/皮肤/任务/道具/书案记录未随账号迁移；前世完整快照未随 v2 包迁移 | 账号文件 + `lineage/heirs/*.json` 随 v2 迁移 | `docs/80-save-transfer-diagnostics-2026-11-16.md:68-71` | 已修复 | 检查 Go v2 导出/导入是否包含传承历史和前世快照 |
| G3-111 | 传承/游戏 | 官方“新角色资质继承/门派生灭/背包转移”公式未在服务端实现 | 官方公式待补，不伪造数值换算 | `docs/80-save-transfer-diagnostics-2026-11-16.md:73-75` | 未修复（边界） | 检查 Go 是否实现或明确标注继承公式为扩展/缺口 |
| G3-112 | 存档位/商店 | 购买第二存档位报「商品数据错误」；服务端无 `cundangwei` 商品，`get_goods_2` 返回未找到商品信息 | 官方 `ArchiveLayer` 调 `cundangwei`，应为 300 元宝虚拟商品 | `docs/81-official-multi-role-feasibility-2026-11-16.md:38-56` | 已修复 | 检查 Go `get_goods_2`/`buy_goods_3` 是否支持 `cundangwei` 并原子扣款/退款 |
| G3-113 | 登录/多角色 | 切到空存档位后重启登录回旧角色；`login` 请求 userid=0 时按第一个有 userid 的槽兜底 | 空 active 返回 552 进入 `create_role`，不回退其它已占用槽 | `docs/81-official-multi-role-feasibility-2026-11-16.md:58-70` | 已修复 | 检查 Go login 对 userid=0、空 active slot 返回 552 且不兜底已占用槽 |
| G3-114 | 存档/多角色 | 旧迁移的非 active role 服务端 state 为空，切过去时背包/经脉等可能需从客户端档重建 | 历史旧全局 state 无法归属非 active 角色 | `docs/81-official-multi-role-feasibility-2026-11-16.md:83-85`; `docs/82-save-multi-role-migration-2026-11-16.md:193-194` | 未修复（迁移边界） | 检查 Go 旧档迁移是否能提示非 active state 缺失或从角色档重建 |
| G3-115 | 存档/多角色 | 混合账号键仍写根文件（`misc_state.account`、`shop_store.privileges/orders`、`misc_extra.yashi/recharge`），多账号/多设备会串 | 混合键需按账号隔离 | `docs/81-official-multi-role-feasibility-2026-11-16.md:86-87` | 未修复 | 检查 Go 这些状态是否按账号键分目录存放而非全局根文件 |
| G3-116 | 存档/统计 | `account_archive.records/counters/product_marks` 不按 role 清理，重置当前角色继承前世统计；v2 也不迁移世界全局账 `records/counters/product_marks/gametime` | 统计为账号/世界级，不是官方存档位字段 | `docs/81-official-multi-role-feasibility-2026-11-16.md:88-89`; `docs/82-save-multi-role-migration-2026-11-16.md:188-189` | 未修复 | 检查 Go 重置角色是否清理/隔离这些统计键及迁移策略 |
| G3-117 | 服务端/并发 | `fz_boot_server` 存在请求级全局路径，理论并发切档可能串 | 请求应使用独立上下文 | `docs/81-official-multi-role-feasibility-2026-11-16.md:90-91` | 未修复（单机顺序通常不触发） | 检查 Go 是否使用请求上下文保存 role/account，无共享全局可变路径 |
| G3-118 | 存档/迁移 | v2 导出只重建 `account.json` 四字段，`email/phone/login_count/last_login/bound/migrated` 归零；slot 的 `stateResetFor/inheritPendingRoleId/seed/saveTime` 丢失，`create_role` 误判传承接档/建号重试 | 保留账号字段与全部 slot 元数据并做类型归一 | `docs/82-save-multi-role-migration-2026-11-16.md:37-50` | 已修复 | 检查 Go v2 导出是否整体保留 account 与 slot 扩展字段并类型归一 |
| G3-119 | 存档/迁移 | 旧包可能把 `slots_bought` 压回 1 | 取账号记录、最大槽位、槽数三者最大值 | `docs/82-save-multi-role-migration-2026-11-16.md:56` | 已修复 | 检查 Go 导入 `slots_bought` 的一致性计算 |
| G3-120 | 存档/迁移 | v1 单角色包导入空官方存档位需明确目标为 active 槽：空位新建 roleId 不覆盖其它已占位，且 `active_role.json`/账号 state/login userid 一致 | 目标 active 槽；空位新建；不动其它已占位 | `docs/82-save-multi-role-migration-2026-11-16.md:58-66` | 已修复 | 检查 Go v1 导入是否按 active 槽落位并保持三处 userid 一致 |
| G3-121 | 存档位/客户端 | 存档位列表头像/面具永远默认值；`get_archive_list` 的 `_meta` 只返 `name/menpai/exp/lv/year/time`，缺 `sex/looks/head/portrait/polymorph` | 从当前角色档补全这些字段，每次打开重读 | `docs/82-save-multi-role-migration-2026-11-16.md:70-90` | 已修复 | 检查 Go `get_archive_list` `_meta` 是否从角色档补齐头像/面具/易容字段 |
| G3-122 | GM/存档位 | GM 修改角色名后存档列表仍显示旧名；`setAttr` 后未立即 `uploadUserData` | 修改后立即上传，重开列表即见新名 | `docs/82-save-multi-role-migration-2026-11-16.md:87-89` | 已修复 | 检查 Go GM 改名是否立即同步账号/角色档及存档列表 |
| G3-123 | 存档/写盘 | Windows `os.replace` 遇并发读短暂 `PermissionError`，合法写入被误判失败 | 自动重试 | `docs/82-save-multi-role-migration-2026-11-16.md:153-154` | 已修复 | 检查 Go 原子写是否处理 Windows 文件锁/PermissionError 重试 |
| G3-124 | 地图/NPC | 第五章华山村官方区 NPC 全部消失；`fz_huashan_fix3.py apply_layout` 先摘所有房间 `roleN`，只给 `fb05_51+` 挂回，`fb05_01~50` 的 51 条引用/29 间房清空，`fb05_09` 前厅壮汉等主线互动消失 | 官方基线 `fbd1097` 的 `fb05_01~50` `roleN/itemN` 与 141 条官方角色定义保持原样 | `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:8-42` | 已修复 | 检查 Go 地图/NPC 数据是否从官方基线生成，禁止修改官方区布局 |
| G3-125 | 地图/NPC | 官方角色实例 id 被重排为 `fb05r<房号>_<序号>`，产生 10 条与 `mapConditionAndResult/fb05.lua` 旧 id 不匹配的孤立角色 | 官方条件表保持 2.1.02 原样，角色 id 与条件表一致 | `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:24-26`; `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:40-42` | 已修复 | 检查 Go 地图条件/任务引用校验（NPC id 与 `fb05.lua` 条件一致） |
| G3-126 | 师门/提交 | 师门加速到点后「已完成」按钮只调 `completeTask`（改状态清状态），从不调 `submitTask`，不结算任何奖励 | 完成按钮需执行提交结算；成功刷新任务列表，防连点 | `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:59`; `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:64-67` | 已修复 | 检查 Go 挂机任务完成/提交两接口职责边界，客户端完成必须触发提交 |
| G3-127 | 师门/数值 | 加速只改 `endTime`，奖励 `duration = now - startTime` 不含跳过时长，刚接任务加速到完成时 `duration < 300` 返回空奖励（声望/贡献/银票 nil） | 加速同时前移 `startTime` 5 小时；任务总时长比例封顶 1 | `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:60`; `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:68-69`; `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:77-81` | 已修复 | 检查 Go 奖励计算是否接受加速后的时长/完成度参数且不会空奖励 |
| G3-128 | 师门/客户端 | 加速成功提示显示常量 10，而非服务端真实 `cost` 50 | 使用服务端真实 `cost` | `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:70` | 已修复 | 检查 Go `speed_up_teacher_task` 回包 `cost` 与客户端提示一致 |
| G3-129 | 师门/门客 | 师门任务无法自选门客；`get_all_persons` 宿主兜底 `{'list': []}`（对象非数组），客户端 `ipairs` 得空；`HuPengYinBanLayer` 门客页签永远列不出来 | 返回数组，每条含 `id/job/modal/name/defaultZhongCheng` 等完整字段，按 `job`（门客 `menke001`/书童 `shutong001`）过滤 | `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:85-99` | 已修复 | 检查 Go `get_all_persons` 返回数组并按 `job` 过滤已雇门客 |
| G3-130 | 家园/门客 | 老号门客仅写在 `homeland_state.employees`，新接口按 `homeland_person_state.json` 读取时列不出来 | `_adopt_mirror()` 迁移旧 `employees` 数据 | `docs/83-round45-huashan-npc-teacher-task-2026-11-17.md:98` | 已修复 | 检查 Go 家园人员读取是否兼容旧 `employees` 结构并做一次性迁移 |
