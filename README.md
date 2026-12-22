# ff-go-backend

ff 服务的 Go 后端骨架:仅用标准库实现 HTTP 路由、结构化日志、环境变量配置与优雅退出,无第三方依赖。工具链与日常任务由 [mise](https://mise.jdx.dev) 管理。

## 目录结构

```
.
├── cmd/ff-go-backend/     # 可执行入口
├── internal/
│   ├── config/            # 环境变量配置加载与校验
│   ├── httpapi/           # 路由、中间件、处理器
│   ├── logging/           # slog 日志器构造
│   └── version/           # 构建信息 (VCS 自动读取)
├── .github/workflows/     # CI: mise 安装工具链 + vet + build + test
├── .env.example
├── mise.toml              # 固定 Go 版本 + 任务定义
└── go.mod
```

## 环境要求

- [mise](https://mise.jdx.dev/getting-started.html) >= 2026.11

Go 版本三重固定:`mise.toml` 声明 `go = "1.27.5"`,`mise.lock` 记录 7 个平台的下载校验和,`go.mod` 的 `go` 指令同样要求 1.27.5,不经 mise 也不会漂移。首次使用:

```bash
mise trust        # 允许 mise 读取本仓库配置
mise install      # 安装固定版本的 Go
```

想让 `go` 命令在项目目录自动切换,把 `mise activate <shell>` 写进 shell 配置即可;不激活时用 `mise run` / `mise exec -- go ...`。

## 快速开始

```bash
mise run run

curl http://localhost:8080/healthz
# {"status":"ok"}
```

## mise 任务

| 任务 | 说明 |
| --- | --- |
| `mise run build` | 编译到 `bin/ff-go-backend`(`.exe` 由 Go 自动补全) |
| `mise run run` | 本地运行服务 |
| `mise run test` | 运行全部单元测试 |
| `mise run test-race` | 竞态检测(需要 C 工具链) |
| `mise run vet` | `go vet` 静态检查 |
| `mise run fmt` | `gofmt` 格式化 |
| `mise run tidy` | 整理 `go.mod` / `go.sum` |
| `mise run check` | 提交前检查:vet + test |
| `mise run clean` | 清理 `bin/` |

升级 Go 版本:`mise up go`,同步 `mise.toml` 与 `go.mod` 的版本号,执行 `mise lock` 刷新校验和,一起提交。

## 配置

全部通过环境变量注入,可参考 `.env.example`:

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `FF_ENV` | `dev` | 运行环境:`dev` / `staging` / `prod` |
| `FF_HTTP_ADDR` | `:8080` | HTTP 监听地址 |
| `FF_LOG_LEVEL` | `info` | 日志级别:`debug` / `info` / `warn` / `error` |
| `FF_SHUTDOWN_TIMEOUT` | `10s` | 优雅退出等待上限 |

`FF_ENV=prod` 时日志切换为 JSON 格式并关闭源码位置。

## 版本信息

构建时 Go 自动嵌入 VCS 信息(`vcs.revision` / `vcs.time`),`internal/version` 读取后由 `GET /version` 暴露;仍可用 `-ldflags -X` 显式覆盖。

## 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 存活探针 |
| GET | `/readyz` | 就绪探针 |
| GET | `/version` | 构建信息 |

所有响应带 `X-Request-Id`(透传上游同名请求头,否则自动生成),并输出一条结构化访问日志。
