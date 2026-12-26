# 域 F 修复记录（GM / 构建 / 其他）

- 审查报告：`docs/audit/go-audit/domain-F.md`（97 条；其中缺陷 15 条：P0 1 / P1 8 / P2 6；已对齐 42、不适用 34、无法确认 6）。
- 工作树含其他并行工作流未提交改动；本次仅改动域 F 所有权内模块（实际只改 `internal/modules/gm`），未回退/覆盖他人改动，未 commit。
- 官方基线核对：GM 各端点按 `template/src/fzjh.android1/src/controller/*` 与 `modules/Teacher/PublishTask.php`、`modules/SectBuild/SectTask.php`、`modules/Wishs/*.php`、`modules/Dream/*.php`、`modules/Exam/BaseExamModel.php` 校准；沿用 `roledata.Service.Update`、`wallet.Ledger`、原有 GM 门禁（`!prod || uuid fzjhtest`、`FF_GM_MODE`），未新增影子键或调试专用存储。

## 统计

| 处理 | 数量 |
| --- | ---: |
| 已修复（缺陷） | 6 |
| 待他域处理（缺陷） | 9 |
| 记录-待决策（缺陷） | 0 |
| 暂缓（缺陷） | 0 |
| **缺陷条目合计** | **15** |
| 记录-不确定（无法确认项，非缺陷，另列） | 6 |

| 缺陷等级 | 已修复 | 待他域处理 |
| --- | ---: | ---: |
| P0 | 1 | 0 |
| P1 | 3 | 5 |
| P2 | 2 | 4 |

## 测试与构建

- `go test ./internal/modules/gm ./internal/modules/channels ./internal/modules/cron ./internal/modules/diagnostics ./internal/modules/system ./internal/modules/notice ./internal/modules/telemetry ./internal/modules/advertise ./internal/modules/payments -count=1`
  → **69 passed in 9 packages**。
- `go vet ./internal/modules/gm`：通过。
- `go test ./internal/modules/... -count=1` 抽查：在并行 tasksystem 工作流完成其当前编辑后运行，**952 passed in 51 packages**；`go build ./...` 该时点通过。
- 最终复跑 `go build ./...`：被并行 homeland 工作流正在编辑的 `internal/modules/homeland/module.go:409,559,571,588,655`（`ExtensionRoom`/`HouseStoreList`/`BuyHomeland`/`RenameHome`/`MoveHomeLand` 实参数量与 service 签名暂不一致）阻塞，非本域改动；本域 9 个模块测试不受影响，单独复跑仍 **69 passed in 9 packages**。
- 未改动任何内容快照/资源文件，未运行 `contentgen -check` / `contentpack -check`。
- 新增/补充回归测试：`gm/regression_test.go`（GM 挂机真实 state/72h 钳制/stop/reset 版本、update_task `_tasksystem.weekly.task22`、物品负数/0/上限、other_skill+delete_fond_dream_role、resetDailyRecord、科举清理四端点、wish 1..7/档位、type6 昌盛度、美容丸 flags）；同步更新 `gm/gm_test.go`、`gm/testutil_test.go`。

## 改动文件

- `internal/modules/gm/state.go`（新增：对象形态角色子档 JSON 辅助）
- `internal/modules/gm/service.go`
- `internal/modules/gm/handlers_task.go`
- `internal/modules/gm/handlers_misc.go`
- `internal/modules/gm/handlers_sect.go`
- `internal/modules/gm/doc.go`
- `internal/modules/gm/gm_test.go`
- `internal/modules/gm/testutil_test.go`
- `internal/modules/gm/regression_test.go`（新增）

## 逐项处理（缺陷条目）

| 编号 | 处理 | 改动文件 | 说明 |
| --- | --- | --- | --- |
| G7-331 | 已修复 | internal/modules/gm/handlers_task.go; internal/modules/gm/state.go; internal/modules/gm/regression_test.go | `test_get_hang_task`/`test_update_hang_task` 改为读写 `hanguptask` 真实 `_hangup` JSON 字符串 state（按 version 在 `tasks[]` 定位，保留 tasks/click/last/abnormal）；update 对 start_time 做 72h 钳制并回传实际生效 `start_time`/`end_time1`；版本不存在按官方回 errcode 2；回归覆盖 GM 更新后真实 start/click/stop/get 可读、任务不丢、结算 elapsed=72h 且非 phantom。 |
| G7-332 | 待他域处理 | internal/modules/gm/handlers_task.go; internal/modules/gm/handlers_misc.go（GM 侧已改）；internal/modules/saves/document.go:495-561（未改，非本域） | GM 侧已不再写 `teacherTask`/`_gmDaily`，`reset_task`/`resetDailyRecord` 落真实账，清理 `officialType/officialAchievement/_timeLimitFlags/_misc.official`；但这些字段是客户端可上传字段，旧本地档上传仍会覆盖，需 saves 域在 `serverOwnedFields`/字段级合并处理（注意 `_flags` 整块 server-owned 会冻结客户端每日 flags，需字段级方案）或客户端回调清本地，记录待其他域决策。 |
| G7-333 | 已修复 | internal/modules/gm/handlers_task.go; internal/modules/gm/regression_test.go | reset 分支在真实 `_hangup` state 上清空 `tasks`/`click`/`last` 并把 `next_version` 归零，应答 `version=0`；`hanguptask.Start` 接受重置后的首次 `version=0` 并返回新版本；回归验证 reset 后可重新 start 且版本一致。 |
| G7-334 | 待他域处理 | internal/modules/dailymisc/handlers_misc.go:356-377（未改，非本域） | `get_martial_upgrade_currency` 仍读 `role.Int(name)`；GM 按现代架构只写 `wallet.Ledger`（未写角色档影子余额），需 dailymisc 改读 `wallet.Ledger.Balance`（或在客户端/面板消费 `test_add_martial_currency` 已返回的四币余额），记录。 |
| G2-69 | 已修复 | internal/modules/gm/handlers_task.go; internal/modules/gm/handlers_misc.go; internal/modules/gm/service.go; internal/modules/gm/gm_test.go; internal/modules/gm/regression_test.go | 清除 GM 调试键/错误形状：`reset_task` 映射真实 `_tasksystem.zhipai.records[].isGet/claimCount/menpai.refreshCount/publishCount`、`_contentFill.zhipai.count/teacherShop.refresh/items`、`_shop.devote.today`、`_teacherBuild.taskNumDay`；`update_task` 写 `_tasksystem.weekly.task22`（仅 task22，未知类型 errcode1）；`resetDailyRecord` 写 `_dailyMiscState.respect`；`other_skill` 写 `_dreamworld.owned_skills`+`_mapshop.dream.skills`；`delete_fond_dream_role` 按官方只删昨天以来 status=4 的南柯对局；`delete_all_data`/`delete_user_point`/`delete_user_point_rank`/`delete_ciguan_redis`/`crontab_count_zhengji` 读写 `_mapshop.exam.records`、`_misc.official`、`officialType/officialAchievement/_timeLimitFlags`；删除历史 `_gm*` 影子键写入。 |
| G3-85 | 已修复 | internal/modules/gm/handlers_misc.go; internal/modules/gm/regression_test.go | GM 物品增减：`num==0` 拒绝；负数走 `economy.AddItem`（内部 `role.SpendItem`）真扣且不足回 errcode1；设置 ±1,000,000 上限；`forge_all`/`refine_all`/`sectbuild_max` 校验正数；回归覆盖 0/负数/超上限/不足与正常扣减。 |
| G5-33 | 已修复 | internal/modules/gm/handlers_misc.go; internal/modules/gm/handlers_task.go; internal/modules/gm/doc.go; internal/modules/gm/regression_test.go | `test_other_skill`/`test_wish(1..5)`/`test_receive_anniversary_reward` 不再落宽松兜底/影子键：other_skill 写 `_dreamworld`(owned_skills)+`_mapshop.dream.skills`；wish 3/4/5 清 `_social.wishes`/`_dailyMiscState.roommate`/`_mapshop.seventh.open_mark`，6/7/档位操作 `_festivalState.plan/ybconsume`，1/2 因本服无每日次数上限等价成功；`test_receive_anniversary_reward` 本服无充值日期账本，明确回 errcode=1；`test_set_meridian_talent_page`/`test_spend_plan`/`test_reset_my_reward`/`test_yueka` 已核为真实账。 |
| G7-461 | 已修复 | internal/modules/gm/handlers_sect.go; internal/modules/gm/regression_test.go | `test_sect_build_action` type=6 与 type=3 拆分：type6 读取钱包真实 `gbpoint` 并回传 `refreshed`（本服无 Redis pointsort 缓存，不碰师门日常）；type3 才清 `taskNumDay`/`task` 并写 day；回归验证 type6 保留任务进度。 |
| G5-46 | 待他域处理 | internal/modules/dreamworld/service.go:329-366（未改，非本域） | `upload_fond_dream_role` 回包契约（errcode=2 + 校验后 roleAttr）属 dreamworld 模块，记录。 |
| G7-412 | 待他域处理 | internal/modules/contentfill/service_teacher.go:328-365, state.go:23-42; internal/modules/tasksystem/zhipai.go:16-80, state.go:84-106（未改，非本域） | 指派记录与奖励领取账本统一属 contentfill/tasksystem；工作树已有并行工作流新增 `tasksystem/zhipai_record.go`，记录给对应域并注意避免与本次 gm `_tasksystem` JSON 形状漂移。 |
| G3-67 | 待他域处理 | internal/modules/activity/cuilian.go:270; internal/modules/activity/danqing.go:488（未改，非本域） | 活动回包仍硬编码 `yashi_expired_time = now + 365*86400`，需改为读取 `_shop.privilege.yashi_expired_time`（无/过期回 0），记录。 |
| G4-18 | 待他域处理 | android/bootstrap/src/io/aliveranme/ff/BootstrapApplication.java:42-48,91-96,117-155,237-260（未改，非本域） | Android 启动器 Go 进程存活检查/限次自愈重启或关闭闸门属 android 启动层，记录。 |
| G0-12 | 待他域处理 | tools/build-singleplayer.ps1:195-199,214-220; mise.toml（未改，非本域） | android/amd64 构建与库保留属构建脚本文具链，记录。 |
| G0-129 | 待他域处理 | internal/modules/miscextra/board.go:184-210（未改，非本域） | 榜单行 `head`/`portrait` 仍写死空串，需 miscextra 从角色档透传头像字段，记录。 |
| G0-143 | 待他域处理 | internal/modules/miscextra/board.go:330-355,359-400; internal/modules/miscextra/doc.go:14（未改，非本域） | 单机榜单是否复刻官方“先绑邮箱否则 errcode 2”门槛属产品决策+miscextra 实现，记录。 |

## 无法确认项（非缺陷计数，记录供主线程）

| 编号 | 处理 | 说明 |
| --- | --- | --- |
| G0-139 | 记录-不确定 | 官方 56 处任务开启/前置条件差异缺逐条任务表对照与版本决策记录；Go 仅承接 task22/历练/指派切片，非本次代码缺陷。 |
| G7-77 | 记录-不确定 | 缺少逐条官方 PHP/Lua 对照验收记录，需补官方对照清单（流程/验收项）。 |
| G7-130 | 记录-不确定 | 缺真实 APK 解包/真机逐面板验证记录，现有仅静态结构与 `/healthz` 检查。 |
| G7-132 | 记录-不确定 | 缺真机完成购买/抽奖/领奖/跨日刷新一轮验收记录，现有为单测/集成 httptest。 |
| G7-159 | 记录-不确定 | 727+ 用例量充足，但缺按“官方对照/真实扣款发奖/重复请求/跨日/旧档迁移”的逐模块矩阵统计。 |
| G7-264 | 记录-不确定 | 历史十一连修跨多模块且部分属客户端，缺逐项真机验收记录；对应模块已存在，无法逐条确认。 |
