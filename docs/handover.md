# 项目交接

本文件汇总当前可验证状态、来源分类和接手检查步骤。内容库规则和生成细节以
`content-library.md`、`AGENTS.md` 与各模块 `doc.go` 为准。

## 当前状态

- **内容生成器覆盖 111/112 个内容文件**：102 个官方资产快照（其中 7 个新快照由官方 store/hotupdate/家族/技能数据生成，1 个 `social/assets/sect_disciples.json` 登记为 static_gap 来源缺口）（进入 manifest）+ 10 个完整项目扩展快照（位于 `internal/modules/*/extensions/`，不进入官方清单）。
- **官方可还原覆盖**：官方资产/manifest 共 94 个，其中本轮 4 个原 gap 由官方抓包还原（`festival/activities`、`shop/store`、`shop/limit_package`、`shop/privilege`），其余 90 个既有官方资产；manifest 为 102 files。
- **扩展可复现覆盖**：10 个原 gap 快照以官方静态/抓包可证部分 + `tools/contentgen/extensions/` 输入生成到 `internal/modules/*/extensions/`，运行时由模块加载器读取；`gaps.json` 标为 `project_extension`。
- `gaps.json` 保留三类来源：`official_restore`（4）、`project_extension`（10）、`static_gap`（0 剩余，保留给后续静态缺口），每条仍保留原始 `missing`/`origin`。
- 项目扩展生成输入在 `tools/contentgen/extensions/`，运行时扩展快照在 `internal/modules/*/extensions/`；均与官方资产/清单隔离，不得当成官方 APK/hotupdate/静态 PHP 表。官方抓包固定在 `tools/contentgen/captures/`。

## 当前验证命令与结果

以下为最近一次已执行验证记录。`936 passed / 76 packages` 是此前的全量测试记录；
本轮全量 `go test ./... -count=1` 运行超时，未完成复测：

| 命令 | 结果 | 说明 |
| --- | --- | --- |
| `go run ./tools/contentgen -check` | `OK 111 generated snapshots match existing files`（coverage 111/112，1 source-blocked） | 104 个内容文件（94 官方资产 + 10 扩展快照）全部语义匹配 |
| `go run ./tools/contentgen -coverage` | `MAPPED 104`、`BLOCKED 0`、`PENDING 0` | 逐项列出映射与来源（官方资产 + 完整扩展快照） |
| `go run ./tools/contentpack -check` | `OK 102 files`（112 schema tables） | manifest 只列 102 个官方资产；schema/typed 覆盖 102 官方表 + 10 完整扩展快照 |
| `go test ./tools/contentgen -count=1` | 19 passed（含新增生成器链路） | 生成器、部分比对与 gap 分类测试 |
| `go test ./internal/platform/contentmeta -count=1` | 12 passed | 清单/schema/扩展隔离/强类型校验测试 |
| `go test ./... -count=1` | 此前记录约 936 passed / 76 packages（本轮超时未复测） | 含各模块契约测试与集成遍历，接手后需重新执行 |

提交前完整检查：`mise run check`（内容清单 + `content:check` + `go vet` + 测试 + takeover 测试）。

## 内容库与强类型 Schema

- 官方基线来源：`third_party/official/base.apk` + `third_party/official/hotupdate/<id>/updatePackage`；
  官方 PHP/JSON/配置表与客户端脚本（`template/src`、APK `res/**`）参与生成和核对。
- 生成器位于 `tools/contentgen`：18 个声明式配方 + 86 个 Go 自定生成器；
  官方抓包在 `captures/`，项目扩展在 `extensions/`。
- 102 个官方资产 + 10 个完整扩展快照共 112 张表均有 schema 与强类型解码器：
  `internal/platform/contentmeta/schema.json`、`typed_gen.go`（`DecodeTable*` / `VerifyTyped`）。
  扩展快照不在 manifest 中，但模块加载器使用同一生成解码器读取；`contentpack -check` 校验
  官方资产与完整扩展快照，`app.New` 校验官方 manifest 与官方 typed 解码。
- 修改快照或扩展后运行：
  ```bash
  go run ./tools/contentgen -check
  go run ./tools/contentpack -write -version client-2.1.02
  go run ./tools/contentpack -check
  go test ./tools/contentgen ./internal/platform/contentmeta -count=1
  ```
  `contentpack -write` 会同步 102 个官方资产的 manifest、112 张表的 schema/typed；
  项目扩展快照必须放在 `internal/modules/*/extensions/`，不得放回 `assets/` 或 manifest。

## 14 个来源登记（`tools/contentgen/gaps.json`）

完整 `reason` / `missing` / `origin` 以 `gaps.json` 为准；`origin` 区分现有材料、
官方还原和项目扩展，`status` 只允许 `official_restore` / `project_extension` /
`static_gap`。

### official_restore（4）

- `festival/assets/activities.json`：`captures/activity.json` 的
  `/api/v5/get_spring_festival_list` 去掉 `remain_time/time/detail_time`。
- `shop/assets/store.json`：`captures/store.json` 原样。
- `shop/assets/limit_package.json`：`captures/limit_package.json` 原样。
- `shop/assets/privilege.json`：`captures/privilege.json` 原样。

### project_extension（10）

- `biwu/extensions/content.json`：notice 来自 PHP `FightController2::getFightNotice`；
  roster/sects/titles/rewards/常量在 `tools/contentgen/extensions/biwu/content.json`。
- `common/extensions/spend.json`：action 白名单与档位在 `tools/contentgen/extensions/common/spend.json`。
- `contentfill/extensions/activities.json`：20 条活动入口在 `tools/contentgen/extensions/contentfill/activities.json`。
- `contentfill/extensions/festival_gifts.json`：官方 Lua 数量/顺序 + shoplist 展示字段；
  key/orig 调和映射在扩展。
- `festival/extensions/goods.json`：官方 activity/store shoplist 提供行值；catalogIds/storeIds
  选择边界在扩展（原静态重建缺口：无历史 sample 边界）。
- `inheritskin/extensions/content.json`：官方 `contentConfiguration.json`/`propMap.lua` 生成
  themes/props；inheritance/wash/skills/task 在扩展。
- `miscextra/extensions/boards.json`：官方 `kongfuDesc.lua` 生成 kongfuDesc；
  moneyDesc/yueliDesc 在扩展。
- `miscsystems/extensions/miscsystems.json`：`captures/viewing.json` 生成 coolDown/viewRules/
  viewRewards；其余段及 `needSecurities=1` 在扩展。
- `tasksystem/extensions/config.json`：官方 limitedTime* 生成 tasks/tiers/gifts/静态 activities；
  展示字段在扩展。
- `shop/extensions/catalog.json`：254 条项目聚合目录在扩展；条目值可与官方抓包/shoplist
  部分比对，聚合与标签规则仍属项目扩展（原静态重建缺口）。

## 明确的扩展与兜底（非官方基线）

- `internal/modules/economy/extensions/*.json`：扩容 64 档（1031–1094），运行时合并并拒绝冲突。
- `internal/modules/shenbing/extensions/zhao_types.json`：补丁客户端多出的 740 条招式，运行时合并并拒绝冲突。
- `festival` 日历名称：客户端只渲染服务端 `get_activity_calendar` 返回的 `name`，官方来源是
  运营表 `tbl_activity_calendar/activity_calendar`（静态基线无数据）。Go 侧 `calendarName`
  与称号映射分离：`weekgszx/weekmjtx/weekwjhl` 使用历史显示值兜底，其余 7 条仍借用称号映射
  作为展示兜底，**不是官方运营日历名称**。

## 交接检查清单

1. `git status` 干净，最近提交与 PR 已合并到 `main`。
2. 依次运行 `contentgen -check`、`contentgen -coverage`、`contentpack -check` 与相关测试，
   记录实际输出；任何失败先定位，不要用改 gap 的方式消除告警。
3. 新增或修改官方抓包时更新 `captures/README.md`；新增项目扩展时更新
   `extensions/README.md` 与 `gaps.json` 的来源分类。
4. `official_restore` / `project_extension` / `static_gap` 不得混写为官方静态基线。
