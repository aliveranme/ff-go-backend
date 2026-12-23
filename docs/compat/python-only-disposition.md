# Python-only 端点逐条判定

`endpoint-matrix.csv` 里 `go` 为空、`python` 有值的行来自历史单机 Python
对照快照。该快照不参与当前构建/运行；其中一部分只是 Python 函数名，不是客户端
HTTP 路径，另一部分是私服 GM/调试辅助。逐条结论如下。

| Python 名称 | 判定 | Go 对应 / 说明 |
| --- | --- | --- |
| `createFistInfo` | 已实现 | `fist`：`POST /api/v5/create_fist_info` |
| `getFistFootInFo` | 已实现 | `fist`：`POST /api/v5/get_fist_info` |
| `getFistTasks` | 已实现 | `fist`：`POST /api/v5/get_fist_tasks` |
| `startFistTask` | 已实现 | `fist`：`POST /api/v5/start_fist_task` |
| `stopFistTask` | 已实现 | `fist`：`POST /api/v5/stop_fist_task` |
| `finishFistTask` | 已实现 | `fist`：`POST /api/v5/finish_fist_task` |
| `speedUpFistTask` | 已实现 | `fist`：`POST /api/v5/expedite_fist_task` |
| `updataFistFlag` | 已实现 | `fist`：`POST /api/v5/updata_fist_flag` |
| `exchange_award_to_sachet_new` | 已实现 | `activity`：`POST /api/v5/exchange_award_to_sachet_new` |
| `get_game_product_info` | 已实现 | `diagnostics`：`POST /api/service_android/get_game_product_info`（无商品表时官方失败） |
| `migrate_to_new_package` / `migrate_to_new_package2` | 已实现 | `account`：官方参数/邮箱不存在失败，不伪造迁移 |
| `upload_user_file_` | 已实现（前缀） | `saves`：`upload_user_file_3/_4/_5`；裸 `_` 不是客户端路径 |
| `defaultZhongCheng` | 非 HTTP | 是存档字段（陪练忠诚度），由 `homeland`/`fist` 状态读写；不计入矩阵端点 |
| `get_hangUp_task_info` | 已实现 | `hanguptask`：`POST/GET /api/v5/get_hangUp_task_info`，返回当前任务/版本/点击账 |
| `test_reset_hang_task` | 未实现（gap） | Python 测试清理；需生产门禁，暂不暴露 |
| `buy_huashan_goods` | 未实现（gap） | Python 独有隐居地/铸剑谷批量购买；无官方货架快照，避免伪造商品 |
| `gm_forge_all` | 未实现（gap） | Python 私服 GM 一键图谱；不属于官方客户端契约 |
| `gm_meridian_all` | 未实现（gap） | Python 私服 GM 经脉 |
| `gm_shenbing_all` | 未实现（gap） | Python 私服 GM 神兵 |
| `gm_shenbing_edit` | 未实现（gap） | Python 私服 GM 神兵编辑 |
| `gm_shenbing_limit` | 未实现（gap） | Python 私服 GM 神兵限次 |
| `gm_shenbing_weight` | 未实现（gap） | Python 私服 GM 神兵权重 |
| `gm_xinshen_max` | 未实现（gap） | Python 私服 GM 心神上限 |

结论：矩阵中当前有 50 个 Python-only 端点名。上表列出 24 个名称（含 `defaultZhongCheng`
这个非 HTTP 字段备注）：15 个已有 Go 对应或不是 HTTP 路由，9 个明确列为 gap
（1 项挂机测试清理、1 项批量购买、7 项私服 GM）。其余 27 个 Python-only 名称在
`endpoint-matrix.csv` 中已有 Go 对应（例如存档导入导出、GM 基础操作、活动/战斗补丁）；
完整 50 项以 CSV 为准。上表同时写进 `docs/compat/behavior-coverage.md` 的覆盖说明。
