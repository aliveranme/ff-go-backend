# 服务接管审查

审查目标：确认 Go 单体后端能否独立接管官方客户端服务，而不是只有“路由存在”。

## 自动化证据

`internal/integration` 使用真实组合根（临时 SQLite、全部模块迁移、协议密钥文件）和真实
FZJH03/JHHU02 容器，不 mock 模块或数据库。

| 检查 | 证据 |
| --- | --- |
| 官方路由静态覆盖 | `App.OfficialCoverage()` 按 method+pattern 判定，769/769；注册表基线锁定 769 路由/778 pattern |
| 官方 pattern 黑盒遍历 | 769 条路由展开为 778 个 method+pattern，全部 HTTP 200，响应均非 `接口尚未实现` |
| 引导协议 | `JHHU02` 配置可解密，包含 `serverList`/`_common` |
| 业务协议 | 账号/角色/初始存档通过加密请求创建，业务响应可解密 |
| 响应签名 | `md5(time&nonce&body&token)` 与实际响应头一致 |
| 持久化 | 存档上传 → 服务重启 → 下载，名称/金额保持不变 |
| 并发 | 24 并发读取、8 账号并发存档写入、同角色 16 并发积分入账；账目精确，`-race` 无竞争/锁错误 |
| 异常输入 | 非 hex、错误 magic、截断容器、539 条写路由损坏 JSON、778 条路由缺失角色均无 5xx/fallback |
| 账号/角色隔离 | 跨账号借 userid 读档被拒绝；同账号双角色存档互不覆盖 |
| 生产基线 | 生产环境启动、引导、角色信息正常；GM/test 与内部维护路由返回官方 404 |
| 构建 | 本机与 Android/arm64 静态构建通过 |

运行：

```bash
mise run test:takeover
```

## 本轮发现并修复

路由清单工具原先只按**路径**比对，掩盖了 method 抄错。方法级覆盖检查发现 14 条
“模块已经写了，但 fallback 仍在接”的路由：

- 渠道 `dl_notify`/`open4399_notify` 应为 GET；`xs_check_login` 应在 `service_android`。
- 广告 `record_notify`/`report_ads_info` 应在 `service_android`。
- 三个 Devote 测试路由应为 GET。
- 补 `POST /api/v5/fight/{type}`、`GET /api/v5/get_task_list` 别名。
- 补 cron `count_zhengji`、`gen_exam_reward/{type}`、`set_sole_title`。
- 补 `POST /api/service_ios/get_order_id`。

修复后重新生成矩阵；`App.OfficialCoverage()` 与黑盒遍历同时为 0 缺口。

## 真机验证（MuMu 12，ARM64 转译）

单机 APK 的构建与签名见 [`android-singleplayer.md`](../android-singleplayer.md)。本轮在
`127.0.0.1:5557` 上做了两类验证：

- 清数据冷启动，`get_game_user_info_2` 返回官方完整 `account/role`，本地
  `idauth={}` 关闭实名门槛；首次建角并进入主界面，持续请求
  `get_ckitems_list`/`get_user_shenbings`。`/v1/checkUpdate`、
  `/v1/getMd5List` 均 200，未卡文件校验/更新。
- 覆盖安装必须与已安装包同签名；MuMu 会优先加载 APK 内的 arm64 库，只打
  x86_64 会继续运行旧服务端；arm64 的 Go 服务端用 `CGO_ENABLED=0`，不要用
  cgo 构建，否则会段错误。

本地/单机版关闭实名认证；云端启用时再返回 `idauth.isbind/isadult`。

真机暴露并修复的契约问题：`get_game_user_info_2` 曾下发不完整 `role/account`，
客户端 `initUserDataFromWeb` 读到非空 `account` 后会索引 `account.guanqialimit`，
缺失时抛 Lua 异常、回调变 `nil`，表现为建角后“网络错误”。现在按官方
`UserController::getGameUserInfo2` 构造完整字段，并由账号单测、接管测试和
多账号 cid 测试锁定；不再使用 Python 本地服的空 `account/role` 补丁。

## 仍不能称为“线上全功能”的部分

这些是外部依赖或明确的产品选择，不是路由遗漏：

- 支付/渠道需要商户密钥、验单服务和真实订单表；当前 fail-closed，只生成本地订单号/记录回执，不伪造到账。
- 官方 Redis 全服榜、跨服地皮、正式 PvP 房间和 MQ 推送没有等价基础设施；相关接口返回空榜/安全 no-op 或明确失败。
- 20 个 Python-only 端点未实现，逐条判定见 `python-only-disposition.md`。
- 生产环境测试/GM 路由按官方语义 404；内部维护路由需显式 `FF_COMMON_INTERNAL=1`。
- 审查修复：`add_currency` 曾用 `Balance` 判断币种注册，未知币种返回 0 导致 500；现用显式币种注册表分流到私服积分账。
- 服务沿用官方 `uuid`/`userid` 头定位账号，不额外校验客户端请求签名；应只绑定回环或受信网络，公网部署需在反向代理层加认证。
