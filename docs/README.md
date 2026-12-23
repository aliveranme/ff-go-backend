# ff-go-backend 文档

一个文档只讲一件事，文件名按功能命名，不使用数字前缀。官方资料以本仓库
`template/src` 为准；构建和运行不依赖仓库外项目。

| 文档 | 负责的问题 |
| --- | --- |
| [`architecture.md`](architecture.md) | Go 模块化单体的分层、依赖方向、并发和迁移规则 |
| [`account-model.md`](account-model.md) | 账号/角色/存档三层身份、cid、登录契约、多用户隔离 |
| [`android-build-pipeline.md`](android-build-pipeline.md) | 官方底包 + 最新热更新 + 项目修改层 + Go 后端的构建流水线 |
| [`android-singleplayer.md`](android-singleplayer.md) | 单机 APK 的启动链、ABI、签名、真机运行方式 |
| [`android-startup-integration.md`](android-startup-integration.md) | 为什么纯官方底包缺启动入口，以及项目内 bootstrap 的要求 |
| [`official-metadata.md`](official-metadata.md) | `template/src` 官方元数据的目录、来源和使用边界 |
| [`compat/README.md`](compat/README.md) | 官方路由复现、覆盖矩阵与第三方行为对比 |
| [`compat/domains.md`](compat/domains.md) | 官方域名到 `aliveranme.io` 的映射 |
| [`compat/takeover-audit.md`](compat/takeover-audit.md) | 接管能力、真机证据、剩余外部依赖 |
| [`compat/behavior-coverage.md`](compat/behavior-coverage.md) | 各业务域的行为覆盖与已知差距 |

## 约定

- 构建输入只来自本仓库：`third_party/official`（官方 APK/热更新缓存）与
  `template/src`（官方元数据/服务端参考）。
- 官方输入层只读；项目修改放在 `overlays/<feature>`，在热更新之后应用。
- 本地/云端共用同一账号、角色、存档和登录契约；部署差异只允许出现在外部
  服务（支付、实名、Redis、MQ）的启用配置。
- 文档中的“已验证”只写实际执行过的范围；未完成或受外部依赖限制的部分
  单独列出。
