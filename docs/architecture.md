# 架构

本项目是 **Go 模块化单体**。官方 PHP 后端只作为业务规则、errcode、扣费/上限、响应形状的参考，
不复制其 Controller/Module 继承结构；Go 侧按领域建模、构造器注入、显式错误和原子状态更新实现。

```mermaid
flowchart TB
  C["官方 Android 客户端"] -->|"JHHU02 / FZJH03<br/>签名头"| G["officialapi<br/>Responder / Route 表 / fallback"]
  G --> D["domain modules<br/>account · saves · wallet · shop · activity · ..."]
  D --> R["roledata<br/>角色档加载/原子 Update"]
  D --> W["wallet<br/>唯一账本 · 幂等流水"]
  D --> E["economy<br/>物品/币种"]
  D --> S["saves<br/>角色档 · 5 槽 · 备份包"]
  D --> M[("SQLite<br/>module migrations")]
  R --> M
  W --> M
  S --> M
  G -.->|"未实现端点"| F["errcode=1<br/>implemented=false"]
```

## 分层规则

| 层 | 包 | 职责 | 禁止 |
| --- | --- | --- | --- |
| 传输/协议 | `internal/platform/protocol`、`internal/officialapi` | 加解密、签名、路由表、统一 Responder、未实现 fallback | 业务规则、直接写角色档 |
| 领域 | `internal/modules/<domain>` | Service + 状态 + 校验 + 事务边界 + 精确 errcode | 依赖 PHP Controller 结构、跨域直接改别人状态 |
| 角色档基础 | `internal/modules/roledata` | UseNumber 保精度、保留未知字段、按角色串行化 Update | 在锁内做跨服务长事务 |
| 账本 | `internal/modules/wallet` | 账号/角色分桶、持久幂等键、整数余额 | 业务模块各自维护第二份余额 |
| 存档 | `internal/modules/saves` | 角色档、5 槽、v1/v2 备份包 | 绕过槽位/主键直接覆盖 |
| 内容 | 各域 `assets/`（`go:embed`） | 官方内容快照，构建期固定 | 运行时扫描 `template/src` |

## 并发与一致性

- HTTP 处理器不共享可变全局状态；`dataVer` 是唯一的进程级原子计数器。
- 角色档修改统一走 `roledata.Service.Update(ctx, account, userID, fn)`：按角色引用计数锁串行化，
  fn 内完成校验、变更、计数；失败不落盘。
- 账本修改统一走 `wallet.Ledger` 单事务 + 唯一幂等键；重复请求返回原结果，参数不同报冲突。
- 跨角色档与账本的业务（购买/领奖）先预检、再同一 Update 内完成角色状态，账本用确定性幂等键结算。
- 每个域自带 `migrations/*.sql`，启动时由 `internal/platform/database.Migrate` 按 `模块名/文件名`
  排序执行，记录 `schema_migrations`。
- 未实现路由由 `officialapi.InstallAll` 挂载显式 fallback：`errcode=1, implemented=false`，不伪造成功。

## 内容与官方参考

- 官方 PHP：`template/src/game-server-109/...`，用于业务面（字段、errcode、成本、限制）。
- 官方元数据：`template/src/game-data`、`pkg107`、`microservice*`，见
  [`official-metadata.md`](official-metadata.md)。
- 客户端 Lua：最终响应形状以客户端 `BaseHttp`（固定取 `responseData.data`）与调用方为准。
- 内容表以模板/官方配置生成模块 `assets/*.json`，随二进制分发；运行期不扫描
  `template/src` 或外部客户端目录。

## 新增域清单

1. `internal/modules/<domain>/migrations`（如需持久表）
2. `module.go`：`New` 构造注入、`Name`、`Migrations`、`Register`、`OfficialPatterns`
3. `service.go`：业务规则、errcode、幂等键、dataVer
4. `handler_test.go`：合成协议密钥 + 临时 SQLite + 加密 HTTP 往返

## 可观测性

`internal/platform/observability` 提供无第三方依赖的 HTTP 指标、W3C trace 传播与慢请求统计，由 `app.New` 挂在整条 handler 链最外层：请求结束后输出 `http span` 日志、更新 Prometheus 文本指标，并在超过阈值时输出 `slow request` 告警；`/metrics` 同路由一并注册。
SQLite 连接池允许并发读，写事务统一经 `_txlock=immediate` + `busy_timeout` 串行化。
5. `doc.go`：已实现/跳过/与官方差异/gap
6. `app.go` 组合根注册一次
