# ff-go-backend 文档

一个文档只讲一件事，文件名按功能命名，不使用数字前缀。官方资料以本仓库
`template/src` 为准；构建和运行不依赖仓库外项目。

| 文档 | 负责的问题 |
| --- | --- |
| [`architecture.md`](architecture.md) | Go 模块化单体的分层、依赖方向、并发和迁移规则 |
| [`account-model.md`](account-model.md) | 账号/角色/存档三层身份、cid、登录契约、多用户隔离 |
| [`save-transfer.md`](save-transfer.md) | 可移植 ZIP 格式、跨安装映射与文件导入导出 |
| [`android-build-pipeline.md`](android-build-pipeline.md) | 官方底包 + 最新热更新 + 项目修改层 + Go 后端的构建流水线 |
| [`android-singleplayer.md`](android-singleplayer.md) | 单机 APK 的启动链、ABI、签名、真机运行方式 |
| [`android-startup-integration.md`](android-startup-integration.md) | 为什么纯官方底包缺启动入口，以及项目内 bootstrap 的要求 |
| [`official-metadata.md`](official-metadata.md) | `template/src` 官方元数据的目录、来源和使用边界 |
| [`compat/README.md`](compat/README.md) | 官方路由复现、覆盖矩阵与第三方行为对比 |
| [`compat/domains.md`](compat/domains.md) | 官方域名到 `aliveranme.io` 的映射 |
| [`compat/takeover-audit.md`](compat/takeover-audit.md) | 接管能力、真机证据、剩余外部依赖 |
| [`compat/behavior-coverage.md`](compat/behavior-coverage.md) | 各业务域的行为覆盖与已知差距 |
| [`content-library.md`](content-library.md) | 内容快照、JSON 选型、版本清单与本地覆盖安装更新 |
| [`handover.md`](handover.md) | 当前可验证状态、14 项来源缺口与接手检查清单 |

## 约定

- 构建从仓库内 `third_party/official` 读取基线包和热更新缓存。`template/src` 用于核对接口字段和业务行为。
- Go 后端和 Android 启动器是项目实现。APK 的客户端配置调整在构建目录中完成。
- 本地与未来云端共用账号、角色、存档和登录契约。`FF_SINGLE_PLAYER` 选择本机免费充值模式。
- 文档中的“已验证”只写实际执行过的范围；未完成或受外部依赖限制的部分
  单独列出。
