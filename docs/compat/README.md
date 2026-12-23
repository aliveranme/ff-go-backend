# 官方接口复现与三方对比

本目录由 `tools/routeinventory` 生成/维护，用来回答两件事：

1. 官方 PHP 后台到底注册了哪些接口；
2. 我们的 Go 单机后端覆盖了多少、还剩哪些外部依赖。

## 文件

| 文件 | 内容 |
| --- | --- |
| `official-routes.json` | 官方全量路由（769 条 method+path，含 controller/action/source） |
| `endpoint-matrix.csv` | 官方端点与 Go 实现的逐项矩阵（历史 Python 列仅作对照） |
| `endpoint-matrix.md` | 矩阵摘要与差异清单 |
| `official-vs-singleplayer.md` | 语义层差异（协议/存档/经济/安全/构建） |
| `domains.md` | 官方域名到 `aliveranme.io` 的映射 |

## 复现命令

```bash
mise exec -- go run ./tools/routeinventory \
  -official 'template/src/game-server-109/fzjh.android.app.production/src' \
  -go-root . \
  -out docs/compat \
  -go-out internal/officialapi/routes_gen.go
```

官方路由源在本仓库 `template/src`，不需要外部 checkout。Python 端点清单是
历史输入；不作为构建或运行依赖。

生成物中的 `internal/officialapi/routes_gen.go` 是官方路由的 Go 侧唯一事实来源；
`internal/officialapi/registry.go` 按 `method+pattern` 注册我们的业务处理器。业务按域拆分，
不照搬官方的 Controller 继承结构。

## 口径

- 官方只统计 PHP 里**未注释**的路由：769 条 method+path，764 个端点名。
- `/api/v5` 719 条、`/api/service*` 38 条、`/api/cron|process` 10 条、顶层 2 条。
- 单机 Python 采用 `analysis/plan/server_endpoints.txt`（700 个端点名），这是 Python
  服务端清单生成器的输出，比正则扫源码更准确。
- 端点匹配按“路径前缀后的第一段”归一；同名不同 method 会在 CSV 的 methods 列体现。
- 764 个官方端点中 647 个在 Python 有实现，117 个官方独有；Python 另有 53 个官方没有的私服扩展。

## Go 侧当前状态

- `officialapi.InstallAll` 会把官方 **769 条 method+path 全部挂载**；域处理器通过
  `OfficialPatterns` 跳过 fallback。
- 当前 `App.OfficialCoverage()` 为 769/769，`MissingOfficialRoutes()` 为空。
- 未覆盖的是外部基础设施（真实支付、Redis 全服榜、跨服地皮、正式 PvP/MQ）
  和已标注的领域 gap，不是“路由不存在”。
- `internal/officialapi.Registry.Coverage()` 与接管测试共同校验路由基线。

