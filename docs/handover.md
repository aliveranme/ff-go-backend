# 项目交接

本文件用于把“当前可验证状态、尚未闭合的来源缺口、接手后的检查步骤”集中在一处。
内容库规则和具体生成细节仍以 `content-library.md`、`AGENTS.md` 与各模块 `doc.go` 为准。

## 一句话状态

Go 离线单机服务端已完成 SQLite 读写池、内容库清单/强类型 Schema、可观测性与内容生成器主体；
**内容生成器覆盖 90/104 个快照，剩余 14 个快照因缺少官方静态或运营来源而登记为 gap**，
其中 7 项 `blocked`、5 项 `partial`、2 项 `unknown`。没有伪造生成，也没有把 gap 计为已覆盖。

## 当前验证命令与结果

以下为最近一次已执行验证记录。`936 passed / 76 packages` 是此前的全量测试记录；本轮全量 `go test ./... -count=1` 运行超时，未完成复测，本轮实际通过的是下列内容与定向测试：

| 命令 | 结果 | 说明 |
| --- | --- | --- |
| `go run ./tools/contentgen -check` | `coverage 90/104 (14 source-blocked gaps declared in gaps.json)`；`OK 90 generated snapshots match existing files` | 本轮通过；90 个已生成快照语义匹配，部分比对同时执行 |
| `go run ./tools/contentgen -coverage` | `MAPPED 90`、`BLOCKED 14`（含 7 项 `blocked`、5 项 `partial`、2 项 `unknown`）、`PENDING 0` | 本轮通过；逐项列出 MAPPED/BLOCKED 与缺失来源 |
| `go run ./tools/contentpack -check` | 104 files、digest、schema 与清单校验通过 | 本轮通过；清单、schema、内嵌资产一致性 |
| `go test ./tools/contentgen -count=1` | **18 passed** | 本轮通过；生成器、部分比对与 gap 证据测试 |
| `go test ./internal/platform/contentmeta -count=1` | **12 passed** | 本轮通过；清单/schema/强类型校验测试 |
| `go test ./... -count=1` | 此前记录：约 936 passed / 76 packages（本轮超时未复测） | 含各模块契约测试与集成遍历；接手后需重新完整执行 |

提交前完整检查：`mise run check`（内容清单 + `content:check` + `go vet` + 测试 + takeover 测试）。

`-out` 往返约定：`contentgen -out <临时目录>` 只写出 90 份已生成快照；随后
`contentgen -check -out <同一目录>` 时，90 份快照按 `-out` 目录比对，14 个 gap 的部分比对固定读取仓库内既有快照，
不会因为临时目录缺少 gap 文件而误报。

## 内容库与强类型 Schema

- 官方基线唯一来源：`third_party/official/base.apk` + `third_party/official/hotupdate/<id>/updatePackage`；
  官方 PHP 后端、配置表与资源文件（`template/src` 中的 `game-data`、`game-server-109`、`pkg104`/`pkg107` 等）
  作为官方静态数据来源参与核对和生成；14 个 gap 已逐项对照 `template/src` 核验来源。
- 生成器在 `tools/contentgen`：解包 APK/热更、解析客户端 Lua 与官方 PHP/JSON，按
  `recipes.json`（18 个声明式配方）与 `custom_*.go`（72 个自定生成器）生成 90 个快照。
- 全部 104 个快照都有表级 schema 与强类型消费层：`internal/platform/contentmeta/schema.json`、
  `typed_gen.go`（`DecodeTable*` / `VerifyTyped`），`contentpack -check` 和 `app.New` 启动都会校验；
  22 个内容模块运行时均通过强类型解码器加载（`homeland` 在其 `content.go` 中直接调用 `DecodeTableHomeland*`）。
- 修改快照后必须依次运行：
  ```bash
  go run ./tools/contentpack -write -version client-2.1.02
  go run ./tools/contentpack -check
  go run ./tools/contentgen -check
  go test ./... -count=1
  ```
  `-write` 会重新生成 manifest、schema 与 typed 层；基线文件不在本机时 `contentpack -check` 只跳过来源哈希比对并提示。

## 剩余 14 个 gap（按 `tools/contentgen/gaps.json`）

完整 `reason` / `missing` / `origin` 以 `tools/contentgen/gaps.json` 为准。每个 `origin` 区分两段：
**现有材料**（已有抓包/项目目录/官方静态表及转换）与**静态重建缺口**（无法用 `template/src` 静态重建的部分）。
`festival/activities`、`shop/store`、`shop/limit_package`、`shop/privilege`、`miscsystems` 已有官方抓包材料且快照与抓包一致，
缺的是静态生成依据；`contentfill/*`、`biwu`、`miscextra` 等保留了旧项目参考路径，但不等同于官方静态源。
按状态分组：

### blocked（7 项，缺少可用的静态生成依据；部分已有抓包或项目材料）

- `common/assets/spend.json`：`dailyPay2` 在 `template/src` 0 命中；其余 action 由 Options `*_plan_conf` 运营配置读取，无静态白名单/档位数组。
- `contentfill/assets/activities.json`：「大侠的成长之路」「醉仙秘市」在 `template/src` 0 命中；无顺序 id+activityId+name 的单一静态表。
- `festival/assets/activities.json`：**现有材料**为 `../main-reverse/analysis/m1/jhserver/data/content/activity.json` 抓包 `/api/v5/get_spring_festival_list`（payload.data 去掉 remain_time/time/detail_time）；**静态缺口**：`Activity::getActivityList` 读取 Options/tbl_activity，`template/src` SQL 转储仅有 CREATE TABLE，无 INSERT 行。
- `miscsystems/assets/miscsystems.json`：**现有材料**为 `../main-reverse/.../data/content/viewing.json` 的 `get_viewing_hall`/`get_viewing_privilege_info` 抓包；**静态缺口**：`ViewingHall.php` 读取 Options `viewinghall_config`，模板无静态默认或 SQL seed。
- `shop/assets/limit_package.json`：**现有材料**与 `../main-reverse/.../data/content/limit_package.json` 完全一致（protocol-probe 抓包）；**静态缺口**：`LimitGoodsPackage` 读取 DB/Redis，`libao1441` 在 `template/src` 0 命中。
- `shop/assets/privilege.json`：**现有材料**与 `../main-reverse/.../data/content/privilege.json` 完全一致（抓包 `/api/v5/get_jhms_desc`）；**静态缺口**：`getJhmsData` 混合 Options `config_yueka_reward`/DB 与运行期字段，快照含模板中不存在的「每日可领取一把掘金铲」。
- `shop/assets/store.json`：**现有材料**与 `../main-reverse/.../data/content/store.json` 完全一致（抓包 `/api/v5/get_store_list_4`）；**静态缺口**：`getStoreList4` 由商品上架集合、限时礼包与用户状态拼装，无静态整响应。

### partial（5 项，template/src 可证部分已在 `-check` 中比对）

- `biwu/assets/content.json`：
  - 已比对：`notice` 与 `FightController2::getFightNotice` 完全一致；
  - 仍缺：roster/sects/titles 无 `template/src` 对应表，rewards 来自 `tbl_fight_reward` 运行时表。
- `tasksystem/assets/config.json`：
  - 已比对：`tasks/tiers/gifts` 与 `activities` 的 `id/activityId/refreshMoney/taskTimes/levelId`（来自四张官方 JSON）；
  - 仍缺：`activities` 的 `name/detailTime/detailDesc/start/end`（DB/Options 活动字段，模板无静态值）。
- `contentfill/assets/festival_gifts.json`：
  - 已比对：档位键集合、官方非数组档位拒绝、条目数量与 `itemId/name/dsc/icon`（与官方 `activity/shoplist.lua`）；
  - 仍缺：旧版奖励替换映射；`Game.class.php`（旧版分支）仅见原 itemId 定义。
- `inheritskin/assets/content.json`：
  - 已比对：`themes`（`contentConfiguration.json`）与 `props`（`propMap.lua`）；
  - 仍缺：`SkillsRecord.php` 读取的 Options `skills_cost_config` 无静态默认。
- `miscextra/assets/boards.json`：
  - 已比对：`kongfuDesc`（客户端 `kongfuDesc.lua`）；
  - 仍缺：`moneyDesc/yueliDesc`；`template/src` 的 `Config/BoardConfig/ShareConfig` 档位表与快照 8/10 行不一致。

### unknown（2 项，选取/聚合规则待追溯）

- `festival/assets/goods.json`：catalog 300 条与官方 activity shoplist 的价值匹配，但排除 `200076..200096` 共 21 条的规则未知；store 103 条选取规则未知。现有条目值已做部分比对。
- `shop/assets/catalog.json`：254 条商品目录是多次运营数据聚合，含手工 tags 与旧价格，聚合/标签规则未知。

**接手原则**：以上 14 项在没有新增官方来源（运营 Options、旧版 shoplist、官方抓包或历史版本基线）前不伪造生成；
若发现新来源，应在 `tools/contentgen` 增加配方并通过 `-check` 语义比对，再同步 `contentpack -write`
（manifest/schema/typed）与文档；若只补上可证字段，则在 `partial.go` 增加部分比对并保留 gap 记录。

## 明确的扩展与兜底（非官方基线）

- `internal/modules/economy/extensions/*.json`：扩容 64 档（1031–1094），与官方资产合并时拒绝冲突。
- `internal/modules/shenbing/extensions/zhao_types.json`：补丁客户端多出的 740 条招式，运行时合并并拒绝冲突。
- `festival` 日历名称：客户端只渲染服务端 `get_activity_calendar` 返回的 `name`，官方来源是运营表
  `tbl_activity_calendar/activity_calendar`（静态基线无数据）。Go 侧 `calendarName` 与称号映射分离：
  `weekgszx/weekmjtx/weekwjhl` 使用历史显示值兜底，其余 7 条仍借用称号映射作为展示兜底，**不是官方运营日历名称**。

## 交接检查清单

1. `git status` 干净，最近提交与 PR 已合并到 `main`。
2. 运行上表四条命令并记录实际输出；任何一项失败先定位，不要改写 gap 来“消除告警”。
3. 新增或修改快照后必须重新生成 manifest/schema/typed，并跑 `go test ./... -count=1`。
4. 更新文档时只陈述实际验证过的范围；`partial` / `unknown` 项不得表述为已查清来源。
