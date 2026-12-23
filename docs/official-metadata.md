# 官方元数据（template/src）

`template/src` 是本仓库保存的官方资料快照，用来查字段、表结构、活动配置、
业务规则和客户端契约。它是**只读参考层**，不是运行时资源，也不是构建时
必须扫描的目录。

## 目录

| 路径 | 内容 |
| --- | --- |
| `template/src/game-data/` | 官方配置表、商店数据、SQL/表结构、活动/家园等元数据 |
| `template/src/game-server-109/` | 官方 PHP 后台源码（controller、module、routes） |
| `template/src/pkg107/`、`pkg104/` 等 | 历次后台包/补丁包，用于追踪字段和版本差异 |
| `template/src/microservice*` | 官方微服务（通知、报表、排行等）参考 |
| `template/src/weixin/`、`fzjh-web/` | 渠道/网页/运营后台参考 |
| `template/src/MANIFEST.md`、`*.filelist.txt` | 快照清单和文件索引 |

## 使用规则

1. 官方元数据用于核对字段和业务规则。实现写入项目对应的 Go 模块、迁移或 Android 启动代码。
2. 服务直接加载各模块的内嵌配置。`template/src` 可独立归档。
3. 单机 APK 读取仓库内 `third_party/official` 的官方 APK 和热更新缓存，客户端配置调整在构建目录完成。
4. **大文件按需保留**：官方 APK、热更新包、压缩包不进入 Git；校验和、来源
   URL 和拉取脚本入库，缓存放本地 `third_party/official`。
5. **版本优先**：字段/行为出现冲突时，以当前官方客户端实际请求与最新官方
   热更新为准；`template/src` 中旧包只用于历史对照。

## 与 Go 实现的边界

官方 PHP 的 Controller/Module 继承结构不复制；Go 侧按
[`architecture.md`](architecture.md) 的领域模块实现。元数据只提供：

- 字段名、类型、默认值、errcode、成本和上限；
- 活动/商店/家园等表结构；
- 客户端请求/响应的真实形状。

单机 Python 的行为只作为历史参考，不再作为构建或运行依赖。
