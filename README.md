# ff-go-backend

ff 服务的 Go 后端骨架:仅用标准库实现 HTTP 路由、结构化日志、环境变量配置与优雅退出,无第三方依赖。

## 目录结构

```
.
├── cmd/server/            # 可执行入口
├── internal/
│   ├── config/            # 环境变量配置加载与校验
│   ├── httpapi/           # 路由、中间件、处理器
│   ├── logging/           # slog 日志器构造
│   └── version/           # 构建信息 (ldflags 注入)
├── .github/workflows/     # CI: vet + build + test
├── .env.example
├── Makefile
└── go.mod
```

## 环境要求

- Go >= 1.26

## 快速开始

```bash
go run ./cmd/server

curl http://localhost:8080/healthz
# {"status":"ok"}
```

## 配置

全部通过环境变量注入,可参考 `.env.example`:

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `FF_ENV` | `dev` | 运行环境:`dev` / `staging` / `prod` |
| `FF_HTTP_ADDR` | `:8080` | HTTP 监听地址 |
| `FF_LOG_LEVEL` | `info` | 日志级别:`debug` / `info` / `warn` / `error` |
| `FF_SHUTDOWN_TIMEOUT` | `10s` | 优雅退出等待上限 |

`FF_ENV=prod` 时日志切换为 JSON 格式并关闭源码位置。

## 构建与测试

有 `make` 时:

```bash
make build      # 产物在 bin/ff-go-backend
make test
make vet
make run
```

无 `make` 时等价命令:

```bash
go build -o bin/ff-go-backend ./cmd/server
go test ./... -count=1
go vet ./...
go run ./cmd/server
```

## 版本注入

构建时通过 `-ldflags -X` 注入 `internal/version` 中的 `Version` / `Commit` / `Date`,`GET /version` 可查看,`make build` 已自动带上 git 信息。

## 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 存活探针 |
| GET | `/readyz` | 就绪探针 |
| GET | `/version` | 构建信息 |

所有响应带 `X-Request-Id`(透传上游同名请求头,否则自动生成),并输出一条结构化访问日志。
