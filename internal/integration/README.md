# 接管测试包

`internal/integration` 启动真实组合根（临时 SQLite、全模块迁移、协议密钥文件），
不是 mock 测试。默认 `go test ./internal/integration` 即会：

1. 校验 `officialapi.Routes` 的每条 method+pattern 都已被 `App.OfficialCoverage`
   接管，且不存在 fallback 缺口。
2. 走官方引导协议取得 `JHHU02` 配置，再创建账号/角色/初始存档。
3. 逐条请求全部官方 method+pattern，断言 HTTP 200 且响应不是
   `接口尚未实现` fallback。
4. 上传存档、重启服务、重新下载，验证 SQLite 与密钥文件持久化。
5. 并发读取关键接口、8 个账号并发写入，配合 `-race` 检查数据竞争和 SQLite 锁。
6. 校验异常容器输入不产生 5xx，跨账号/同账号双角色存档隔离。
7. 同一角色 16 并发积分写入后账目精确。
8. 539 条 POST/PUT/PATCH 路由发送损坏 JSON 均无 5xx/fallback。
9. 778 条路由在目标角色不存在时均返回业务错误，无 5xx/fallback；生产 GM/内部路由保持 404。

运行：

```bash
mise run test:takeover
# 或
go test -race ./internal/integration -count=1
```

测试默认开启 `FF_COMMON_INTERNAL=1`，以便覆盖官方内部维护路由；
生产组合根不设置该变量，内部路由保持 404。渠道/支付等外部依赖仍返回
官方失败码，不会伪造到账。
