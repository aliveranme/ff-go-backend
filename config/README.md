# 协议配置

`config/protocol.json` 是官方客户端协议所需的本地配置，启动时由
`internal/platform/config` 读取；环境变量优先于文件。

> 该文件包含 JHHU02 启动密钥与 FZJH02/FZJH03 密钥材料，只允许存在于私有部署仓库。
> 对外分发 APK、公开仓库或转交第三方前必须轮换密钥或剥离该文件。

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `magic` | 否 | 启动容器 6 字符 magic，默认 `JHHU02`；换钥后可为 `MJJH01` |
| `key` | 是 | 启动容器 key，32 字节（ASCII） |
| `iv` | 是 | 启动容器 IV，16 字节（ASCII） |
| `client_key` | 否 | FZJH02/FXXF03 client key，32 字节；缺省随机生成并持久化 |
| `session_key` | 否 | FZJH03 会话 key，32 字节；缺省随机生成并持久化 |
| `private_uuid` | 否 | 本地设备 UUID，32 字符；缺省生成并持久化 |
| `backend_host` | 否 | `get_game_config` 下发的业务 host，默认 `http://127.0.0.1:7901/` |
| `socket_host` | 否 | 下发的 socket host，默认 `127.0.0.1:7901` |

## 优先级

1. 环境变量（`FF_PROTOCOL_CONFIG` 指定文件路径，`FF_BOOTSTRAP_KEY_HEX` / `FF_BOOTSTRAP_IV_HEX` 等覆盖字段）
2. `config/protocol.json`
3. 内置默认值（仅本地地址；key/iv 为空则协议路由不注册）

## 客户端对齐

`POST /api/service/exchange_publickey` 会下发与官方一致的密钥表：

```json
[
  {"k": "<client_key>", "h": "FZJH02"},
  {"k": "<session_key>", "h": "FZJH03", "i": "<iv>"},
  {"k": "<client_key>", "h": "FXXF03"}
]
```

- 会话 key 固定时，所有客户端共用同一 FZJH03；仅适合本机单机部署。
- 若启用新的资产 magic（如 `MJJH01`），需同时替换 `magic`、`key`、`iv`，并确认客户端补丁同步。
