# ff-go-backend

面向 **Android 单机游戏**的本地服务器后端:**Go + SQLite + 模块化单体**,编译为单个静态二进制,直接运行在游戏所在设备上。

替代原 Python + 内嵌 CPython 的实现:没有解释器、没有 cgo、没有外部运行时依赖,不受 Android 系统 Python/ABI 差异影响。存档就是一个 SQLite 文件,整个服务就是一个可执行文件。

## 架构

```mermaid
flowchart LR
  Client["Android 游戏客户端"] -->|HTTP JSON| Web["platform/web<br/>request-id · 访问日志 · panic 恢复"]
  Web --> Sys["modules/system<br/>healthz / readyz / version"]
  Web --> Players["modules/players<br/>玩家档案"]
  Players --> Store["players.Store<br/>database/sql"]
  Sys --> DB[("SQLite<br/>data/game.db")]
  Store --> DB
```

模块化单体:一个进程、一个数据库,按业务纵切片拆模块。每个模块实现 `internal/module.Module`(`Name` / `Migrations` / `Register`),由组合根 `internal/app` 统一装配;模块自带的 SQL 迁移在启动时执行。

| 模块 | 职责 | 表 |
| --- | --- | --- |
| `system` | 健康检查、就绪检查、构建信息 | 无 |
| `players` | 玩家档案创建、查询、列表(示例纵切片) | `players` |

## 目录结构

```
cmd/ff-go-backend/            入口: 配置、日志、HTTP server、优雅退出
internal/
├── app/                      组合根: 打开 DB → 执行迁移 → 注册模块 → 套中间件
├── module/                   模块契约
├── modules/
│   ├── system/               健康检查与版本
│   └── players/              示例业务模块(handler/service/store/migrations)
├── platform/
│   ├── config/               环境变量配置
│   ├── database/             SQLite 连接 + 迁移执行器
│   ├── logging/              slog 构造
│   └── web/                  JSON 响应/解码 + 中间件
└── version/                  构建信息
```

## 快速开始

```bash
mise install     # 安装固定版本 Go 1.27.5
mise run run     # 默认监听 :8080, 数据库 ./data/game.db

# 另开终端
curl -s -X POST http://127.0.0.1:8080/api/v1/players \
  -H 'Content-Type: application/json' -d '{"name":"Alice"}'
curl -s http://127.0.0.1:8080/api/v1/players
```

首次启动会自动创建 `data/`、建库并执行所有模块的迁移,可重复启动。

## 配置

全部通过环境变量注入,参考 `.env.example`:

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `FF_ENV` | `dev` | 运行环境:`dev` / `staging` / `prod`;`prod` 输出 JSON 日志 |
| `FF_HTTP_ADDR` | `:8080` | HTTP 监听地址;只在本机使用时建议 `127.0.0.1:8080` |
| `FF_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `FF_SHUTDOWN_TIMEOUT` | `10s` | 优雅退出等待上限 |
| `FF_DATA_DIR` | `./data` | 游戏数据目录(Android 上指向应用私有目录) |
| `FF_DB_PATH` | `$FF_DATA_DIR/game.db` | SQLite 文件路径,可单独覆盖 |

## HTTP API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 存活探针 |
| GET | `/readyz` | 就绪探针(检查 SQLite) |
| GET | `/version` | 构建信息(版本、commit、Go 版本) |
| POST | `/api/v1/players` | 创建玩家 `{"name":"Alice"}` → `201` |
| GET | `/api/v1/players/{id}` | 按 UUID 查询玩家 |
| GET | `/api/v1/players?limit=&offset=` | 分页列表,默认 20,上限 100 |

错误统一为:

```json
{"error":{"code":"name_taken","message":"该昵称已被使用"}}
```

所有响应带 `X-Request-Id`(透传上游同名请求头,否则自动生成),并输出结构化访问日志。

## 数据库与迁移

- 迁移文件放在模块内 `migrations/NNNN_*.sql`,通过 `//go:embed` 编译进二进制,部署时无需额外文件。
- 启动时按 `模块名/文件名` 排序执行,已应用的版本记录在 `schema_migrations`,因此可重复启动。
- 只追加新迁移文件,不要修改已应用的 SQL。
- 删除 `$FF_DATA_DIR` 即重置全部存档。

## 部署到 Android

```bash
mise run build:android        # GOOS=linux GOARCH=arm64 CGO_ENABLED=0, 静态二进制
file bin/android/ff-go-backend

adb push bin/android/ff-go-backend /data/local/tmp/ff-go-backend
adb shell chmod +x /data/local/tmp/ff-go-backend
adb shell "FF_DATA_DIR=/data/local/tmp/ff-data FF_HTTP_ADDR=127.0.0.1:8080 /data/local/tmp/ff-go-backend"

# 需要从宿主机访问时
adb forward tcp:8080 tcp:8080
```

Android 内核可直接执行该 ARM64 静态二进制(普通 shell 或应用内 `exec` 均可);若要随 APK 分发,可放入 `lib/<abi>/` 作为原生库释放后执行。

SQLite 驱动使用纯 Go 的 `modernc.org/sqlite`,因此交叉编译不需要 NDK/cgo。

## mise 任务

| 任务 | 说明 |
| --- | --- |
| `mise run build` | 编译本机可执行文件到 `bin/` |
| `mise run build:android` | 交叉编译 Android/arm64 到 `bin/android/` |
| `mise run run` | 本地运行 |
| `mise run test` / `test-race` | 单元测试 / 竞态检测 |
| `mise run vet` / `fmt` / `tidy` | 静态检查 / 格式化 / 依赖整理 |
| `mise run check` | 提交前检查: vet + test |
| `mise run clean` | 清理 `bin/` |

Go 版本由 `mise.toml`、`mise.lock`(7 平台校验和)与 `go.mod` 三重固定为 1.27.5。

## 新增业务模块

1. 复制 `internal/modules/players` 为 `internal/modules/<name>`,去掉不用的代码。
2. 实现 `Name() string`、`Migrations() fs.FS`(无表返回 `nil`)、`Register(*http.ServeMux)`。
3. 在 `internal/app/app.go` 的 `modules` 列表里注册一次。
4. 迁移文件命名为 `0001_*.sql`,版本前缀会自动使用模块名,避免冲突。
5. 在 `internal/app/app_test.go` 里补一条端到端用例。

## 设计取舍

- **不用 ORM**:SQL 显式可见,便于调试与索引优化。
- **单写连接**:SQLite 只允许一个写者,WAL + `busy_timeout` 下由连接池排队,避免 `SQLITE_BUSY`。
- **UUID 与毫秒时间戳**:ID 用标准库 `uuid`,时间统一存 UTC 毫秒整数,跨时区稳定、可直接排序。
- **无鉴权**:默认只服务本机回环地址;若要对局域网开放,需自行加 token 校验中间件。
