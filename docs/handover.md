# 项目交接

本文件汇总当前可验证状态、来源分类和接手检查步骤。内容库规则和生成细节以
`content-library.md`、`AGENTS.md` 与各模块 `doc.go` 为准。

## 当前状态

- **内容生成器覆盖 104/104 个快照**，当前没有 BLOCKED/PENDING。
- 原 14 个来源阻塞快照已全部接入生成配方，并在 `tools/contentgen/gaps.json`
  保留来源分类和原始静态缺口说明：
  - `official_restore`（4）：`festival/activities.json`、`shop/store.json`、
    `shop/limit_package.json`、`shop/privilege.json`，由 `tools/contentgen/captures/`
    官方抓包还原；
  - `project_extension`（10）：官方静态/抓包可证部分 + `tools/contentgen/extensions/`
    项目扩展补齐；
  - `static_gap`（0 剩余）：保留给仍无生成配方的静态缺口；原 `missing`/`origin`
    描述仍保留在每个条目中。
- 项目扩展单独存放在 `tools/contentgen/extensions/`，每个文件在
  `extensions/README.md` 标注；不得当成官方 APK/hotupdate/静态 PHP 表。
- 官方抓包固定在 `tools/contentgen/captures/`，来源与转换见
  `captures/README.md`；构建和检查不依赖仓库外路径。

## 当前验证命令与结果

以下为最近一次已执行验证记录。`936 passed / 76 packages` 是此前的全量测试记录；
本轮全量 `go test ./... -count=1` 运行超时，未完成复测：

| 命令 | 结果 | 说明 |
| --- | --- | --- |
| `go run ./tools/contentgen -check` | `OK 104 generated snapshots match existing files` | 104 个快照全部语义匹配（含 capture/extension 生成器） |
| `go run ./tools/contentgen -coverage` | `MAPPED 104`、`BLOCKED 0`、`PENDING 0` | 逐项列出映射与来源 |
| `go run ./tools/contentpack -check` | 104 files、digest、schema 与清单校验通过 | 清单、schema、内嵌资产一致性（快照内容未变，manifest/schema/typed 无需改写） |
| `go test ./tools/contentgen -count=1` | 19 passed（含新增生成器链路） | 生成器、部分比对与 gap 分类测试 |
| `go test ./internal/platform/contentmeta -count=1` | 12 passed | 清单/schema/强类型校验测试 |
| `go test ./... -count=1` | 此前记录约 936 passed / 76 packages（本轮超时未复测） | 含各模块契约测试与集成遍历，接手后需重新执行 |

提交前完整检查：`mise run check`（内容清单 + `content:check` + `go vet` + 测试 + takeover 测试）。

## 内容库与强类型 Schema

- 官方基线来源：`third_party/official/base.apk` + `third_party/official/hotupdate/<id>/updatePackage`；
  官方 PHP/JSON/配置表与客户端脚本（`template/src`、APK `res/**`）参与生成和核对。
- 生成器位于 `tools/contentgen`：18 个声明式配方 + 86 个 Go 自定生成器；
  官方抓包在 `captures/`，项目扩展在 `extensions/`。
- 104 个快照均有表级 schema 与强类型消费层：
  `internal/platform/contentmeta/schema.json`、`typed_gen.go`（`DecodeTable*` / `VerifyTyped`）。
  `contentpack -check` 与 `app.New` 启动执行 schema/强类型校验；22 个内容模块运行时均通过
  `DecodeTable*` 加载。
- 修改快照或扩展后运行：
  ```bash
  go run ./tools/contentgen -check
  go run ./tools/contentpack -write -version client-2.1.02
  go run ./tools/contentpack -check
  go test ./tools/contentgen ./internal/platform/contentmeta -count=1
  ```
  `contentpack -write` 会在快照内容发生变化时同步 manifest/schema/typed。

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

- `biwu/assets/content.json`：notice 来自 PHP `FightController2::getFightNotice`；
  roster/sects/titles/rewards/常量在 `extensions/biwu/content.json`。
- `common/assets/spend.json`：action 白名单与档位在 `extensions/common/spend.json`。
- `contentfill/assets/activities.json`：20 条活动入口在 `extensions/contentfill/activities.json`。
- `contentfill/assets/festival_gifts.json`：官方 Lua 数量/顺序 + shoplist 展示字段；
  key/orig 调和映射在扩展。
- `festival/assets/goods.json`：官方 activity/store shoplist 提供行值；catalogIds/storeIds
  选择边界在扩展（原静态重建缺口：无历史 sample 边界）。
- `inheritskin/assets/content.json`：官方 `contentConfiguration.json`/`propMap.lua` 生成
  themes/props；inheritance/wash/skills/task 在扩展。
- `miscextra/assets/boards.json`：官方 `kongfuDesc.lua` 生成 kongfuDesc；
  moneyDesc/yueliDesc 在扩展。
- `miscsystems/assets/miscsystems.json`：`captures/viewing.json` 生成 coolDown/viewRules/
  viewRewards；其余段及 `needSecurities=1` 在扩展。
- `tasksystem/assets/config.json`：官方 limitedTime* 生成 tasks/tiers/gifts/静态 activities；
  展示字段在扩展。
- `shop/assets/catalog.json`：254 条项目聚合目录在扩展；条目值可与官方抓包/shoplist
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
