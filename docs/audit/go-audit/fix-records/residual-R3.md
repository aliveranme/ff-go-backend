# 遗留跨域条目（R3 · 最终 15 条）处理记录

> 执行：2026-12-26。上一轮代理因模型网关 429 中断后，主线程核对工作树实际改动并补全记录；未回退任何改动、未 commit。

## 统计

| 处理 | 数量 |
| --- | ---: |
| 已修复 | 10 |
| 记录-待决策 | 4 |
| 记录-不确定 | 1 |
| 暂缓 | 0 |
| **合计** | **15** |

验证：`go test ./internal/modules/homeland ./internal/modules/worldmap ./internal/modules/account ./internal/modules/economy ./internal/modules/saves ./internal/modules/meridian ./internal/modules/dreamworld ./internal/modules/dailymisc ./internal/modules/shenbing ./internal/app -count=1` → 285 passed（10 packages）；`go build ./...` 通过。

## 逐项处理表

| 编号 | 处理 | 改动文件 | 说明 |
|:--|:--|:--|:--|
| G0-40 | 已修复 | internal/modules/shenbing/service.go; doc.go; shenbing_test.go | `remove_yuanbao` 不再采信 URL 路径 `num`，按神兵业务价重算扣款；`test_wish` 仅作清理。 |
| G0-112 | 记录-待决策 | — | Go 侧已无 Python `save_download --role ours` / `homeland_state.currency` 通道：GM 加钱在 R2 已改走 economy/wallet 同源账；剩余口径属旧 Python 迁移项，保留本记录不计为缺陷。 |
| G1-66 | 已修复 | internal/modules/worldmap/service.go; handler_test.go; doc.go | `get_user_map` 的 roomfurniture/roomperson 按实际下发房间集合过滤 fjId，剔除已拆房/悬空家具与人员。 |
| G2-152 | 已修复 | internal/modules/account/login_payload.go; account/regression_test.go | 登录 `jiayuantch` 由家园引导进度/开放状态统一推导，引导完成后开放家园。 |
| G2-155 | 已修复 | internal/modules/worldmap/service.go; handler_test.go; doc.go | `get_user_map` 未知 mid/地契/生成失败时不报错崩溃，回完整最小可用地图结构（屋外+卧室、空家具/人员）并记 warn。 |
| G7-407 | 已修复 | internal/modules/worldmap/service.go; handler_test.go; doc.go | `map_persons` 校验 fjId 必须在有效房间集合，杜绝指向已删房间导致客户端 nil 索引。 |
| G7-440 | 已修复 | internal/modules/homeland/furniture.go; handler_test.go; doc.go | `get_client_data` / `get_ckitems_list_by_uid` / `upload_client_data` 统一收敛到 `_economy.warehouse` 单账，导入走 `economy.ImportWarehouseItem`（按 itemId 幂等），不再写旧 `_homeland.storage`。 |
| G2-74 | 已修复 | internal/modules/dailymisc/handlers_debug.go; doc.go | `add_prop` 改读写唯一真账 `_misc.prop`（与 inheritskin 共用），旧 `_dailyMiscState.prop` 仅镜像；补 propMap 校验。 |
| G7-322 | 记录-待决策 | internal/modules/dreamworld/doc.go | 官方 `dream_reward_roles/dream_reward_floor` 不提供“梦内呓语基础产出”数值，未自造，保持缺口待产品/官方配置决策。 |
| G7-451 | 记录-待决策 | internal/modules/dreamworld/doc.go | 同上，梦境币基础来源缺官方配置；`upload_event_record` 无进行中梦境时不再落待结算事件、不占余额。 |
| G7-452 | 已修复 | internal/modules/dreamworld/service.go; dreamworld_test.go; doc.go | 重复结算签名回 `errcode=1`「梦境角色信息重复上传」且不再回放奖励（按 `(run, floor, roleAttr, rewardParams)` 去重）。 |
| G7-494 | 已修复 | internal/modules/meridian/insight.go; state.go; insight_test.go; doc.go | 领悟全部写接口加幂等回执；`advance` 多币种扣款改同一事务，后项失败整体回滚。 |
| G0-12 | 记录-待决策 | — | x86_64 模拟器/平板构建属工具链支持范围，需产品确认是否补 `GOARCH=amd64` 构建与打包（当前仅 arm64-v8a）；非业务缺陷。 |
| G4-18 | 记录-待决策 | — | Android 启动器对 Go 进程存活检查/自愈重启需原生启动器改动与真机验证，当前 Java 启动器已含端口重试（前序波），自愈策略待定。 |
| G7-332 | 已修复 | internal/modules/saves/document.go; document_test.go; regression_test.go | `serverOwnedPreserveFields` + `gmManagedFlagNeedles` 字段级合并：GM 清理的美容丸/消耗品限制、乡试/省试标记、`GM_*` 标记在客户端旧档上传时保持服务端权威，不再被旧值冲回。 |
