# Python 单机版问题与缺口清单

本文汇总目前在 Python 单机版源码和兼容性审计中有证据的问题。这里的“bug”只指能造成崩溃、错误成功、数据或安全风险的行为；未实现路由、官方后台未被单机版承接的能力，以及私服扩展不自动算 bug。

## 汇总

| 类别 | 数量/状态 | 影响 |
| --- | --- | --- |
| 已确认客户端崩溃 | 1 | 打开“江湖名人录”时调用不存在的方法，Lua 报 nil method 并中断界面 |
| 已确认服务端校验/状态缺陷 | 2 组 | 奖励可能在背包已满时仍成功；宝库重复抽取检查缺失 |
| 协议版本字段未对齐 | 1 组 | `dataVer`、`currencyVersion` 固定为 0，客户端无法依靠版本值识别状态变化 |
| 认证与数据完整性风险 | 3 项 | 本机接口无认证、客户端存档为角色真源、跨 JSON 文件更新无事务 |
| 官方行为覆盖缺口 | 120 个官方端点名 | 多数为线上支付、运营、更新和实时战斗能力，属于单机范围裁剪；逐项见端点矩阵 |
| Python 私有路由真实缺口 | 9 项 | 1 个测试清理、1 个批量购买和 7 个 GM 接口未迁移到 Go；这些是扩展，不是官方缺失 |

## A. 已确认缺陷

### A1. 江湖名人录界面打开即崩溃

- **位置**：`client_fz/src/app/presenters/Activity/JiangHuYiRenLuActionPresenters.lua:59-61`。
- **原因**：presenter 调用 `setTextRewardClickFunc`、`showAllRewardsDialog`，但 `JiangHuYiRenLuAction2UI.lua` 没有定义这两个方法。
- **表现**：打开“江湖名人录”触发 `attempt to call method (a nil value)`；名武录 presenter 不调用这两个方法，因此不受影响。
- **归属**：客户端缺陷，Python 服务端无法修复。
- **状态**：Python 源码 TODO 明确记录为待上报；当前材料没有证明客户端补丁已合入。

### A2. 活动领奖缺少真实背包容量校验

- **位置**：Python `fz_api/activities.py` 的 `get_danqing_pavilion_reward`、`get_daily_task_reward`。
- **原因**：领奖处理没有执行实际背包容量检查。
- **表现/风险**：背包空间不足时服务端仍可能确认领取；客户端、服务端的物品状态可能不一致，具体丢物行为需按对应奖励路径复测。
- **状态**：源码 TODO 明确记录未实现；不能据此断言每个奖励都会丢失。

### A3. 宝库抽奖缺少格子二次校验

- **位置**：Python `fz_api/activities.py` 的 `get_treasury_reward`、`treasury_lottery`。
- **原因**：没有再次确认目标格子是否已抽取。
- **表现/风险**：重复请求或重放可能被当作成功，并再次落盘改状态/触发领奖路径；实际重复发奖结果取决于后续逻辑。
- **状态**：源码 TODO 明确记录缺少校验。

### A4. 活动状态版本号固定

- **位置**：Python `fz_api/activities.py` 的活动响应字段。
- **原因**：`dataVer`、`currencyVersion` 当前固定为 `0`，没有接入客户端 `ServerActionSystem` 的版本号体系。
- **表现/风险**：响应版本无法准确反映活动或货币状态更新；依赖版本号做同步/去重的客户端路径可能读到过期状态。
- **状态**：源码 TODO 记录待对齐，影响范围需要按具体客户端调用验证。

## B. 已记录的安全与数据完整性风险

### B1. Python API 无认证

Python 默认监听 `127.0.0.1`，但服务端没有请求认证；同机其他进程仍可访问 GM、存档导入和改钱等接口。回环监听减少了网络暴露面，不能阻止本机进程调用。

### B2. 客户端上传存档是角色数据真源

Python 角色状态以客户端上传存档为真源，并由服务端解析/净化。被修改的客户端存档可能影响服务端认定的角色数据；这与官方后台由服务端 MySQL 持有角色数据的信任模型不同。

### B3. 多 JSON 文件更新不具备跨文件事务

Python 通过多个 JSON 文件保存角色、账号资产和角色状态。单文件原子写不能保证跨文件操作一起提交；进程中断或写入失败时，可能出现存档、钱包和活动状态不一致。Go 迁移到 SQLite 事务是针对该结构性风险的处理方向。

## C. 兼容差异与覆盖缺口（不等同于 bug）

### C1. Python 未实现的官方端点

当前审计统计官方 764 个端点名、Python 694 个端点名；其中 120 个官方端点名没有 Python 实现。缺口集中在真实支付/渠道回调、实时战斗与组队、更新分发、定时任务和运营接口。多数能力依赖线上服务或不属于离线单机范围，因此清单只作为覆盖差异，不把它们逐项判为 bug。

完整名称见 [`endpoint-matrix.md`](endpoint-matrix.md) 的“官方有、单机 Python 无”部分；接口口径见 [`README.md`](README.md)。

### C2. Python 独有扩展未迁移

矩阵记录 50 个 Python-only 名称；其中 9 个被审计列为实际 gap：

- `test_reset_hang_task`：测试清理接口。
- `buy_huashan_goods`：隐居地/铸剑谷批量购买扩展，缺官方货架快照，不能猜造商品数据。
- `gm_forge_all`、`gm_meridian_all`、`gm_shenbing_all`、`gm_shenbing_edit`、`gm_shenbing_limit`、`gm_shenbing_weight`、`gm_xinshen_max`：私服 GM 扩展。

它们不是官方客户端契约缺失。详细判定见 [`python-only-disposition.md`](python-only-disposition.md)。

### C3. 经济、活动和配置口径存在历史差异

Python 活动长期开放，并使用本地活动表、客户端 Lua 和推导出的奖池/货架/价格；官方规则可能受活动时间窗、服务端配置和权威发奖逻辑约束。审计还提到夺宝、珍品阁、历练、丹青及旧档迁移存在规则偏差或缺口，但当前文档没有逐项给出端点、输入和预期结果，因此本清单不将其扩写成未证实的具体 bug。定位记录：`docs/compat/official-vs-singleplayer.md` 第 5 节及其引用的历史 `TODO.md`、`docs/140`、`docs/141`。

## D. 已修复或历史问题（不要当作当前 Python 缺陷）

- Python 早期曾监听 `0.0.0.0`，兼容性审计记录已改为默认只监听 `127.0.0.1`。
- Python 历史上在存档 `primeryKey` 处理中用角色 key 代替官方按 userid 轮换的 key；Go 已按 userid 轮换并注入下载档。该条是 Python 与官方的历史差异，不代表现有 Go 仍有此问题。
- 首充越权问题在 2026-12-22 的记录中标为已修复；此条不是当前未解决项。
- APK 曾出现内嵌旧 Python 服务端而构建闸门仍通过的问题，根因是只做片段断言、没有比对内嵌 zip 字节。它属于交付链历史缺陷，修复/验收状态应以当前构建脚本与成品检查为准。

## 来源与边界

- Python 明确 TODO：`../main-reverse/analysis/m1/jhserver/fz_api/activities.py` 文件末尾。
- 官方路由和 Python 覆盖统计：[`README.md`](README.md)、[`endpoint-matrix.md`](endpoint-matrix.md)。
- Python-only 判定：[`python-only-disposition.md`](python-only-disposition.md)。
- 架构、协议、安全和活动差异：[`official-vs-singleplayer.md`](official-vs-singleplayer.md)。
- 本清单依据现有源码与审计文档整理，未重新启动旧 Python 服务逐项复现；无证据的疑点保留为待核实，不补写推测。
