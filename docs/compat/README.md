# 官方接口复现与三方对比

本目录由 `tools/routeinventory` 生成/维护，用来回答两件事：

1. 官方 PHP 后台到底注册了哪些接口；
2. 我们的 Go 单机后端覆盖了多少、还剩哪些外部依赖。

## 文件

| 文件 | 内容 |
| --- | --- |
| `official-routes.json` | 官方全量路由（769 条 method+path，含 controller/action/source） |
| `endpoint-matrix.csv` | 官方端点与 Go/Python 实现的逐项矩阵（Python 列仅作对照） |
| `endpoint-matrix.md` | 矩阵摘要与差异清单 |
| `official-vs-singleplayer.md` | 语义层差异（协议/存档/经济/安全/构建） |
| `python-bug-inventory.md` | Python 单机版已确认缺陷、风险、兼容差异与扩展缺口汇总 |
| `domains.md` | 官方域名到 `aliveranme.io` 的映射 |

## 复现命令

```bash
mise exec -- go run ./tools/routeinventory \
  -official 'template/src/game-server-109/fzjh.android.app.production/src' \
  -python '../main-reverse/analysis/m1/jhserver' \
  -go-root . \
  -out docs/compat \
  -go-out internal/officialapi/routes_gen.go
```

官方路由源在本仓库 `template/src`，不需要外部 checkout。Python 列来自对
`fz_api/*.py` 的 `ENDPOINTS` 与 `fz_boot_server.py` 内联 `/api/...` 路由的当前扫描；
它仅作对照，不参与本项目构建或运行。

生成物中的 `internal/officialapi/routes_gen.go` 是官方路由的 Go 侧唯一事实来源；
`internal/officialapi/registry.go` 按 `method+pattern` 注册我们的业务处理器。业务按域拆分，
不照搬官方的 Controller 继承结构。

## 口径

- 官方只统计 PHP 里**未注释**的路由：769 条 method+path，764 个端点名。
- `/api/v5` 719 条、`/api/service*` 38 条、`/api/cron|process` 10 条、顶层 2 条。
- 单机 Python 采用当前 `fz_api/*.py` + `fz_boot_server.py` 扫描结果，共 694 个端点名；
  扫描器按 Python 语法跳过注释/字符串（不能再用会截断注释中 `]` 的简单正则）。
  源码快照为 `main-reverse` 的 `analysis/m1/jhserver`（2026-12-22），`build/m8/_jhserver_stage` 结果一致。
- 端点匹配按“路径前缀后的第一段”归一；同名不同 method 会在 CSV 的 methods 列体现。
- 764 个官方端点中 644 个在 Python 有实现，120 个官方独有；Python 另有 50 个官方没有的扩展。
- Go 侧当前注册 807 个端点名，其中官方 764 个全部有对应；Python-only 50 个中 Go 已实现 32 个，
  剩余 18 个（8 个拳脚别名、1 个上传前缀、9 个实际缺口）。

## Go 侧当前状态

- `officialapi.InstallAll` 会把官方 **769 条 method+path 全部挂载**；域处理器通过
  `OfficialPatterns` 跳过 fallback。
- 当前 `App.OfficialCoverage()` 为 769/769（764 个端点名），`MissingOfficialRoutes()` 为空。
- 本地排行、群英会房间、地皮竞拍和消息投递的实现与局限见 [接管审计](takeover-audit.md)。
- 单机扩展（GM 模式、存档导入导出、本地充值短路、`get_hangUp_task_info` 等）与官方兼容核心分开；
  未实现路由不会伪造成成功。
- `internal/officialapi.Registry.Coverage()` 与接管测试共同校验路由基线。

