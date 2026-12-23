# 服务端口 / 主机拓扑

## 官方后台

| 服务 | 官方端口 / 主机 | 说明 |
| --- | --- | --- |
| 业务 API | `android.fzjh.xiaohoutiaotiao.com:443` | `/api/v5/*`、`/api/service*` |
| 更新通道 | `update.xiaohoutiaotiao.com:80` | `/v1/checkUpdate`、`/v1/getMd5List` |
| 支付 | `pay.xiaohoutiaotiao.com:80` | 下单/回调 |
| CDN | `cdn.xiaohoutiaotiao.com:80` | 热更/文件分发 |
| 长连接 | `119.23.215.99:9529` | `/game` socket |
| 运营后台 | `admin.*` | Web GM |
| 数据库 | MySQL 3306 / Redis 6379 | 线上存储 |

## 单机 Python 版

| 服务 | 端口 | 说明 |
| --- | --- | --- |
| Java 闸门 | `127.0.0.1:7901` | 客户端引导先连这里，拖住连接等 Python 启动 |
| CPython 私服（历史） | `127.0.0.1:7902` | 仅作历史对照；当前由 Go `libffserver.so` 接管 |
| 可选 relay | 出站 80/443 | 仅抓包模式，默认关闭 |

## Go 版

| 服务 | 端口 | 说明 |
| --- | --- | --- |
| 单进程 HTTP | `7901`（`FF_HTTP_ADDR`） | 不需要 Java 闸门/二级转发；启动毫秒级 |
| SQLite | 文件 `$FF_DATA_DIR/game.db` | 无独立数据库端口 |
| 部署域名 | `api/update/pay/cdn/socket.aliveranme.io` | 见 `domains.md`；本机接管仍下发 `127.0.0.1:7901` |

`FF_BACKEND_HOST` / `FF_SOCKET_HOST` 决定 `get_game_config` 下发的 host；默认本机 7901。
