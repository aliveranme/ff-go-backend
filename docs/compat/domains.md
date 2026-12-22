# 官方域名 → aliveranme.io

源码模块路径统一为 `aliveranme.io/ff-go-backend`（`go.mod`）。对外服务域名按下面映射，
只改域名，不改客户端可见的路径/协议。

| 官方用途 | 官方地址 | 本项目地址 |
| --- | --- | --- |
| 业务 API / 平台 API | `https://android.fzjh.xiaohoutiaotiao.com/` | `https://api.aliveranme.io/` |
| 更新通道 | `http://update.xiaohoutiaotiao.com/` | `https://update.aliveranme.io/` |
| 支付 | `http://pay.xiaohoutiaotiao.com/` | `https://pay.aliveranme.io/` |
| CDN | `http://cdn.xiaohoutiaotiao.com/` | `https://cdn.aliveranme.io/` |
| 长连接 | `119.23.215.99:9529` | `socket.aliveranme.io:9529` |
| 运营后台 | `admin.fzjh...` | `https://admin.aliveranme.io/` |
| 官网 | `fzjh.xiaohoutiaotiao.com` | `https://www.aliveranme.io/` |

本地接管时仍下发 `http://127.0.0.1:7901/`（`FF_BACKEND_HOST` / `FF_SOCKET_HOST`）；
只有在部署到 `aliveranme.io` 时才使用上表地址。

## 代码中的域

- Go module：`aliveranme.io/ff-go-backend`
- 包路径示例：`aliveranme.io/ff-go-backend/internal/modules/saves`
- 不再使用 `github.com/aliveranme/ff-go-backend`。

## 协议常量

`FZJH02/FZJH03/FXXF03/JHHU02` 是客户端容器魔数，属于协议常量，不是域名，不随域名改。
