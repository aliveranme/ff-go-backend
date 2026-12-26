# 域 D（武学/拳脚/自创/神兵/经脉/传承/战斗/副本/轶闻/挂机）修复记录

- 审查报告：`docs/audit/go-audit/domain-D.md`（362 条，54 条「存在缺陷」 + 1 条「无法确认」）
- 工作树含其他并行工作流与前序修复波未提交改动；本次未回退他人改动，未 git commit。
- 文件所有权说明：除本域 14 个模块外，为完成「构造注入」与真实邮件投递，最小改动了组合根 `internal/app/app.go`（提前构造 mailbox 并注入 fist/challengemap；把 fist.Service 注入 meridian）。其余跨域缺陷未改非所有权模块，见「待他域处理」。

## 统计

| 处理 | 数量 |
| --- | ---: |
| 已修复 | 33 |
| 记录-不确定 | 1 |
| 记录-待决策 | 2 |
| 待他域处理 | 19 |
| 暂缓 | 0 |
| **评估合计** | **55** |

- 已修复中跨域重复根因合并：G4-110=G7-350、G4-120=G7-278、G4-122=G7-279、G4-123=G7-234、G3-45=G7-221=G7-261、G6-49=G7-186、G6-50=G7-179。
- 测试命令结果：
  - `go test ./internal/modules/fist ./internal/modules/selfskill ./internal/modules/shenbing ./internal/modules/meridian ./internal/modules/inheritskin ./internal/modules/biwu ./internal/modules/groupfight ./internal/modules/challengemap ./internal/modules/worldmap ./internal/modules/intelligence ./internal/modules/hanguptask ./internal/modules/fight ./internal/modules/battle ./internal/modules/social -count=1` → **317 passed, 0 failed (14 packages)**。
  - `go build ./...` → 通过。
  - `go test ./internal/integration -count=1` → 22 passed, 1 failed（`TestProtocolHandshakeAndRoleBootstrap` 仍断言旧行为 `challengeMapCompleted` 必须为数组，与域 E 已记录的 G7-324 契约冲突，属既有失败，未改测试期望）。
  - `go run ./tools/contentpack -check` → OK（102 files，digest 未变；本次未改 `assets/*.json` 与 `manifest.json`）。
  - `go run ./tools/contentgen -check` → 既有失败：coverage 104/112，8 个快照缺 recipe/gap（首个 `shop/assets/devote_items.json`），为其他工作流遗留，与本次改动无关。
  - `go test ./internal/platform/contentmeta -count=1` → 既有 3 项失败（内嵌 102 文件 vs 测试期望 94、schema 112 vs 104、shop decoder 引用），与本次改动无关。

## 改动文件

- `internal/modules/fist/{doc.go,errors.go,module.go,service.go,state.go,taskcd.go(新增),module_test.go,testutil_test.go}`
- `internal/modules/selfskill/{doc.go,service.go,state.go,service_test.go}`
- `internal/modules/shenbing/{content.go,doc.go,service.go,shenbing_test.go}`（`shenbing` 的 errors.go/module.go 等已有前序修复波未提交改动，本次在其之上追加，未回退）
- `internal/modules/meridian/{action.go,doc.go,imprintings.go,insight.go,module.go,service.go,state.go,action_test.go,handler_test.go,testutil_test.go}`
- `internal/modules/inheritskin/{doc.go,inherit.go,project.go(新增),inherit_test.go}`
- `internal/modules/biwu/{doc.go,errors.go,service.go,state.go,biwu_test.go}`
- `internal/modules/challengemap/{content.go,doc.go,module.go,service.go,state.go,challenge_map_test.go}`
- `internal/modules/intelligence/{content.go(新增),doc.go,request.go,service.go,state.go,intelligence_test.go}`
- `internal/modules/hanguptask/{doc.go,service.go,hanguptask_test.go}`
- `internal/app/app.go`（组合根注入；见上）

## 逐项处理表

| 编号 | 处理 | 改动文件 | 说明 |
|:--|:--|:--|:--|
| G0-17 | 待他域处理 | — | 根因在非本域模块：`account/login_payload.go:67-90`、`saves/handler.go:190-227`；三条下发路径需补 `_flags.PVP战斗状态=离线模式` |
| G0-127 | 待他域处理 | — | 根因在非本域模块：`account/login_payload.go:67-90`、`economy/state.go:49-51`；登录需由 `_economy` 档位反查下发 `arsenal_level/weaponhold_level` |
| G2-17 | 已修复 | inheritskin/inherit.go; inheritskin/project.go; inheritskin/inherit_test.go | `heirDocument` 落盘前清掉全部服务端私有账本键（`_fist/_selfskill/_biwu/_meridian/_challengemap` 等），并按客户端 `Role_Inherit:createInheritRole` 官方白名单从旧角色重建 `skills`（基础 4 项、高楼移位、全量/半量经验技能）；不再采信客户端 `skills`。客户端其它普通字段仍按官方「客户端生成新角色」口径，未做整档白名单重建（见记录） |
| G2-19 | 待他域处理 | — | 根因在非本域模块：`account/login_payload.go` 的 `role.inheritCount` 恒写 0；`inheritskin.Service` 已可按链计数，需 account 登录投影调用/对齐口径 |
| G2-72 | 待他域处理 | — | 根因在非本域模块：`gm/handlers_task.go:102-190` 把 `_hangup` 当 JSON 对象读写；需 GM 改调 hanguptask.Service 的 `_hangup` 状态读写/reset |
| G2-74 | 待他域处理 | — | 根因在非本域模块：`dailymisc/handlers_debug.go:91-112` 仍写 `_dailyMiscState.prop`（域 A 记录 G2-100 声称已修，但当前工作树未见该改动）；需统一写 `_misc.prop` |
| G2-97 | 记录-待决策 | fist/doc.go | `jingNow` 已保留按 jing 变化清零，但 GM/存档把 jing 写回同值时无法从 `roledata.Role` 观察：Role 未暴露修改序号/mtime。安全方案需 roledata/saves 提供 revision（宽泛的文档摘要会在其它模块改档时误清 JingSpent，未采用） |
| G2-105 | 已修复 | selfskill/service.go; selfskill/service_test.go | `create_zhao` 已有 `creating` 时按本次 `methods` 对应官方模板回填失效的 `templateId`；补回归测试 |
| G2-112 | 已修复 | selfskill/state.go; selfskill/service_test.go | `normalize` 的 `nextId` 同时扫描 `books` 与 `creating` 的 id，避免新书复用未完成 id；补测试 |
| G2-148 | 已修复 | meridian/imprintings.go; meridian/state.go; meridian/service.go; meridian/handler_test.go | 印记镜像迁入 server-owned 的 `_meridian.imprintMirror`（保留旧 `_meridianImprintMirror` 读取兼容），客户端上传无法抹掉镜像；`updateHidden`/`readHidden`/`get_hidden_meridian_info` 自动按镜像修复并落盘 `m_meridianImprintings`，`SyncImprintings` 保留显式 authoritative；补上传丢档恢复测试。saves 上传即时投影（`serverOwnedFields` 不含 `m_meridianImprintings`）仍待对应域，但不再丢档 |
| G2-157 | 已修复 | hanguptask/service.go; hanguptask/hanguptask_test.go | `stop_hang_up_task` 无匹配记录时返回 errcode 0 幻影零奖励结算（`phantom=true, reward={}`），不写钱包、不动仍在进行记录；补测试 |
| G2-162 | 已修复 | hanguptask/service.go; hanguptask/hanguptask_test.go | `start_hang_up_task` 新建任务前校验 `extra.kongfu/luck/inheritAddition/shiSiZhenValue` 均为有限数字，缺失/非法拒绝且不落记录（同任务重放仍回放旧记录）；补校验测试 |
| G3-45 | 已修复 | fist/state.go; fist/module_test.go | 一次性 `slotMigrated` 迁移：旧档 `charInUse` 为空且 `charUnused` 有值时迁首条入装备槽；标记落盘后 GM 写入的未装备槽不再被搬运；补旧档迁移测试 |
| G3-55 | 待他域处理 | — | 根因在非本域模块：`miscextra/extras.go:443-530` `get_challengemap_task_reward` 服务端真发物品同时回 `reward` 数组导致客户端二次发放；需 miscextra 统一单一发奖方 |
| G3-109 | 待他域处理 | — | 根因在非本域模块：`savetransfer/snapshot.go:35-138`、`savetransfer/progress_store.go:34-97`；v2 导出需并入 pending 继承人 `roleData/roleSecond` 与传承链（inheritskin 已提供 `store.finishedChain/pendingChain` 数据） |
| G3-110 | 待他域处理 | — | 根因在非本域模块：`savetransfer/snapshot.go`、`progress_store.go`；继承链/皮肤/洗点/任务/道具账与 lineage 未纳入迁移包，需 savetransfer 扩展 |
| G3-111 | 记录-待决策 | inheritskin/doc.go | 新角色资质继承/门派生灭/背包转移等跨系统公式依赖多项官方客户端/后台配置与产品口径；doc.go 已明确标为缺口，未自造数值。已补技能官方白名单重建（见 G2-17） |
| G4-82 | 待他域处理 | — | 根因在非本域模块：`miscsystems/official.go:348-366`、`mapshop/handlers_activity.go:218-253`；`get_config_times` 与 `remove_config_point` 需统一读 `_mapshop` 当日计数 |
| G4-110 | 已修复 | intelligence/content.go; intelligence/service.go; intelligence/request.go; intelligence/state.go; intelligence/intelligence_test.go | 同 G7-350：情报价格/币种按官方模板表校验与回填，购买走服务端扣款 |
| G4-120 | 已修复 | challengemap/service.go; challengemap/content.go; challengemap/challenge_map_test.go | 匆匆了事：finish(2) 回 cleanId、校验已通关/无进行中/非禁扫时段；award 只发 rsesources 第一项基础奖励、不增加 `finished` 与活动次数；award 先原子认领 pending 并在发奖/邮件失败时按快照回滚；补测试 |
| G4-122 | 已修复 | challengemap/service.go; challengemap/module.go; internal/app/app.go; challengemap/challenge_map_test.go | grant type=2 注入 `mailbox.Service` 真实 `Deliver` 投递客户端 type=1 本地物品（标题「挑战副本奖励」），回包保留完整 award_list 并带 msg；邮件失败回 errcode1 且回滚 pending；补 stub 邮箱测试 |
| G4-123 | 已修复 | challengemap/service.go; challengemap/content.go; challengemap/state.go; challengemap/challenge_map_test.go | enter 预检轶闻余额；`ExpendItem` 含 `challengelv*` 时札记入场免扣（`NotebookBypass`）；confirm 按实际消耗真扣并记录 attempt；finish(1) 返还真扣 strain（封顶 90）并清 attempt；补札记/返还测试 |
| G4-124 | 已修复 | challengemap/state.go; challengemap/challenge_map_test.go | 旧轶闻账 `max_number<90` 迁移到 90 时同步补满 Number；补同日旧上限测试 |
| G6-42 | 已修复 | inheritskin/project.go; inheritskin/inherit.go; inheritskin/inherit_test.go | `inherit` 按 Role.lua 模板补齐 22 字段（含 `userid`、`inheritConsultCount`）且不覆盖已有值；补测试 |
| G6-49 | 已修复 | inheritskin/project.go; inheritskin/inherit.go; inheritskin/inherit_test.go | 预落盘前按服务端传承链（含本次）投影 `inheritHistory`；新增导出 `ProjectInheritRole` 供下载路径复用。下载/登录的调用接线属 saves/account（待他域） |
| G6-50 | 已修复 | inheritskin/project.go; inheritskin/inherit_test.go | 多世历史合并：客户端既有条目保留、缺字段回填、按 userid/名字后缀+时间窗去重、追加服务端新世、保留最近 5 条、坏条目归一；补合并/截断测试 |
| G7-179 | 已修复 | inheritskin/project.go; inheritskin/inherit_test.go | 同 G6-50：二世代起服务端合并投影并截断 5 条 |
| G7-186 | 已修复 | inheritskin/project.go; inheritskin/inherit.go | 同 G6-49：预落盘投影已实现，`ProjectInheritRole` 待 saves/account 下载路径调用 |
| G7-187 | 已修复 | inheritskin/project.go; inheritskin/inherit.go | 同 G6-42：预落盘/下发前统一补齐 inherit 模板与 inheritHistory |
| G7-188 | 待他域处理 | — | 根因在非本域模块：`savetransfer/snapshot.go:35-138`；同 G3-109 pending 继承人与第二元素导出 |
| G7-221 | 已修复 | fist/state.go; fist/module_test.go | 同 G3-45：旧档 charUnused→charInUse 一次性迁移 |
| G7-234 | 已修复 | challengemap/service.go; challengemap/content.go | 同 G4-123：上限 90、入场预检/扣点、通关返还、札记免扣 |
| G7-261 | 已修复 | fist/state.go; fist/module_test.go | 同 G3-45：一次性迁移并在 GM 写入口前执行 |
| G7-278 | 已修复 | challengemap/service.go; challengemap/challenge_map_test.go | 同 G4-120：cleanId/basic 奖励、不增 finished、一次一单认领 |
| G7-279 | 已修复 | challengemap/service.go; challengemap/module.go; internal/app/app.go; challengemap/challenge_map_test.go | 同 G4-122：type=2 真发邮件并回滚失败状态 |
| G7-288 | 待他域处理 | — | 根因在非本域模块：`shop/handlers_vault.go:660-717`、`economy/service.go:681-700`、`festival/handlers_user.go`、`miscextra/official.go`；`add_currency` 负数被 scaleAmount 取反成加款，需 shop/economy 归属修复 |
| G7-319 | 已修复 | biwu/state.go; biwu/service.go; biwu/errors.go; biwu/biwu_test.go | 周切换按上一周最终榜单（WeekRenqi 对旧周榜单）固化 `last_week_sort`，不再取 last_sort 缓存/默认 1；无上一周数据拒绝奖励；缺失名次按实际垫底（人数）；补固化/拒绝/垫底测试 |
| G7-322 | 待他域处理 | — | 根因在非本域模块：`dreamworld/service.go:595-604`、`dreamworld/content.go:241-257`；呓语基础产出需 dreamworld 内容基线 |
| G7-326 | 待他域处理 | — | 根因在非本域模块：`homeland/zhao.go:172-260`；`zhao_practice` 回包需补 `max_num` 与精力字段 |
| G7-327 | 已修复 | fist/taskcd.go; fist/service.go; fist/state.go; fist/module_test.go | 51 条 cdType=3 任务按官方 tasks.lua 固化 count/weekday/hour/minute/second；taskState/taskList/FinishTask 按官方周期公式计数并写 CDEnd，达到周期上限进入冷却；补周三周刷新/多周期 cdTime 测试 |
| G7-328 | 已修复 | meridian/action.go; meridian/module.go; meridian/service.go; fist/service.go; fist/errors.go; internal/app/app.go; meridian/action_test.go | 经脉开始经注入的 `fist.Service` 扣心神/笃志、失败回滚；结束按发起时消耗封顶返还，requestId 重放不重复返还；已在练功中再次开始拒绝；补 stub 账本测试 |
| G7-329 | 已修复 | fist/service.go; fist/errors.go; fist/module.go; fist/module_test.go; internal/app/app.go | `finish_fist_task` 背包满不再拒绝：type=3 道具经注入邮箱投递「修行任务」邮件，reward 照常回显；补邮箱回归测试 |
| G7-350 | 已修复 | intelligence/content.go; intelligence/service.go; intelligence/request.go; intelligence/state.go; intelligence/intelligence_test.go | 保存模板 id 并按官方 qingbaomoban 4 行模板重算 price/currency_type；校验类型 ∈{1,2,3} 且 price>0、四元组匹配；碎银/银票在角色档扣、元宝走钱包（当前无元宝模板，类型 3 拒绝）；应答补扣后 balance；补篡改/0 元/模板不匹配测试 |
| G7-355 | 待他域处理 | — | 根因在非本域模块：`shop/service.go:111-243`；purchase 钱包扣款后角色档失败缺逆序补偿/sold 原子提交 |
| G7-359 | 已修复 | meridian/insight.go; meridian/handler_test.go | wxclassify 按 `,`/`#` token 拆分；总数排除基本功/自创（客户端口径），指定武学分组只统计普通武学（排除门派/知识类），firstType/secondType 按官方分类映射匹配；补快意剑法/一刀流复合分类与排除口径测试 |
| G7-373 | 已修复 | shenbing/service.go; shenbing/doc.go; shenbing/shenbing_test.go | `get_weapon_cuilian_num` 合并角色档 `shenBingItems[].cuilianitems` 基线（逐材料取较大值），SQL 仍增量权威；补旧账合并与 itemId 过滤测试 |
| G7-417 | 待他域处理 | — | 根因在非本域模块：`miscextra/board.go:291-332`；榜单不足 10 行需补位行 |
| G7-418 | 待他域处理 | — | 根因在非本域模块：`miscextra/board.go:164-198`；`boardRow` 需补 `guanzhi/zhengji` |
| G7-419 | 待他域处理 | — | 根因在非本域模块：`mapshop/handlers_activity.go:286-318`、`dailymisc/service.go:42-50`；`update_daily_point` 与榜单/奖励读账未打通 |
| G7-445 | 已修复 | meridian/service.go; meridian/handler_test.go | finish 冲穴/破境校验 `now >= FinishTime`（2s 容差）；start/finish 破境要求当前玄脉图窍关全通且非最高层；更新测试并补提前完成拒绝断言 |
| G7-450 | 已修复 | shenbing/content.go; selfskill/service.go; inheritskin/inherit.go; selfskill/service_test.go; inheritskin/inherit_test.go | 神兵导出 `BlockedWordIn`，自创 `complete_book`/`set_zhao_attr`、传承 `createNextRoleTask`/finish 统一接官方屏蔽词表（继承 errcode 540，自创 errcode 1 文案「非法词汇」）；补测试。`complete_book` 的官方全量技能名去重缺全局技能名表，未伪造（doc.go 记录） |
| G7-451 | 待他域处理 | — | 根因在非本域模块：`dreamworld/service.go:405-425,831-873`、`dreamworld/assets/rewards.json`；梦境币产出需官方内容基线 |
| G7-452 | 待他域处理 | — | 根因在非本域模块：`dreamworld/service.go:560-580,676-697`；重复结算回包 errcode/空 data 语义需 dreamworld 调整 |
| G7-454 | 已修复 | biwu/service.go; biwu/errors.go; biwu/biwu_test.go | `can_watch_fight` 在 23:00-23:59 回 errcode 6 + 关闭提示；补时钟测试 |
| G2-174 | 记录-不确定 | selfskill/doc.go | 官方后台 `config_selfwx_*` 元宝/货币扣费与次数/CD 不在仓库，无法核对；本模块保持客户端表等价重建，未猜测数值 |
