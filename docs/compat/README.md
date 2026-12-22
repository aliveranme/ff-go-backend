# 官方接口复现与三方对比

本目录由 `tools/routeinventory` 生成/维护，用来回答两件事：

1. 官方 PHP 后台到底注册了哪些接口；
2. 我们的单机 Python 后端改了哪些，Go 又覆盖了多少。

## 文件

| 文件 | 内容 |
| --- | --- |
| `official-routes.json` | 官方全量路由（769 条 method+path，含 controller/action/source） |
| `endpoint-matrix.csv` | 官方 × 单机 Python × Go 的逐端点矩阵 |
| `endpoint-matrix.md` | 矩阵摘要与差异清单 |
| `official-vs-singleplayer.md` | 语义层改动分析（协议/存档/经济/安全/构建） |
| `domains.md` | 官方域名到 `aliveranme.io` 的映射 |

## 复现命令

```bash
mise exec -- go run ./tools/routeinventory \
  -official 'F:/Projects/main-reverse/ARCHIVE/unpacked/game-server-109/fzjh.android.app.production/src' \
  -python-endpoints 'F:/Projects/main-reverse/analysis/plan/server_endpoints.txt' \
  -go-root . \
  -out docs/compat \
  -go-out internal/officialapi/routes_gen.go
```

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

- 协议启用时，`officialapi.InstallAll` 会把官方 **769 条 method+path 全部挂载**；
  已实现的域处理器通过 `OfficialPatterns` 跳过 fallback。
- 目前实现的行为：握手/引导/时间/token、存档上传下载、钱包账本（见核心 README）。
- 其余官方路由返回显式的 `errcode=1, implemented=false`，**不是**假成功；业务行为按域继续移植。
- `internal/officialapi.Registry.Coverage()` 可计算行为覆盖率；`routes_gen.go` 的
  `ExpectedRouteCount` 是路由面基线。

