# 路由审查

审查方法：扫描 `internal/modules/**/*.go`（排除测试）中所有 `/api/...` 字面模式，
与 `docs/compat/official-routes.json` 的官方 `Patterns` 集合逐条比对，并检查跨包重复注册。

> 明细由 `mise exec -- go run ./tools/routeinventory -official ... -python ...` 重新生成到 `docs/compat/endpoint-matrix.{csv,md}`；下表为汇总。

## 结论（本轮）

| 项 | 数量 |
| --- | ---: |
| Go 模块注册模式 | 802 |
| 官方 method+pattern | 769（764 个名称） |
| 官方已实现 | 764 |
| 官方缺口 | 0 |
| 私有/扩展模式 | 38 |
| 跨包重复模式 | **0** |

- 官方模式全部由 `internal/officialapi/routes_gen.go` 持有；业务模块只注册自己实现的子集。
- 官方 769 个 method+pattern（764 个名称）已全部有 Go 路由。
- 仍有 20 个 Python-only 端点未实现，逐条判定见 `docs/compat/python-only-disposition.md`。
- `POST /api/v5/upload_user_file_3|4|5[/{flag}[/{cheat}]]` 由 `saves` 用前缀辅助函数展开注册，
  扫描器只看到前缀字符串，属于预期。

## 官方表外模式

| 模式 | 所属 | 原因 |
| --- | --- | --- |
| `/api/v5/upload_user_file_` | saves | 运行时展开 `3/4/5` 前缀（非实际路由） |
| `/api/v5/add_currency_by_type` | economy | 客户端私有扩展 |
| `/api/v5/gm_fist_all` | gm | 私服 GM 扩展 |
| `/api/v5/test_*`（6 条） | gm | 私服 GM 扩展 |
| `/api/v5/delete_user_point_rank` | gm | 私服 GM 扩展 |
| `/api/v5/gm_list_employees`、`gm_set_person_trait` | homeland | 私服 GM 扩展 |
| `/api/v5/get_land_info_by_dp` | homeland | 私服扩展 |
| `/api/v5/speed_up_teacher_task` | contentfill | 私服扩展（官方无路由） |
| `/api/v5/delete_email` | mailbox | 官方删除语义别名 |
| `/api/v5/make_weapon`、`remove_yuanbao/{num}/{trans_id}` | shenbing | 客户端/私服扩展 |
| `/api/v5/save_export`、`save_import_list`、`save_import`、`save_delete` | savetransfer | 本地存档扩展（官方无路由） |
| `/api/v1/players/` | players | 开发示例域，不属于官方客户端 |

## 审查规则

1. 新域必须同时提供 `Register`（实际路由）与 `OfficialPatterns`（供 fallback 跳过）。
2. 官方路径缺失时，fallback 不得改成“成功”；否则客户端会误判已实现。
3. 私有扩展必须在 `doc.go` 标注；不得与官方同名路由冲突。
4. 新路由跨包重复注册视为错误（`http.ServeMux` 会 panic）。
5. 所有有副作用的接口必须经过 `roledata.Update`/`wallet.Ledger`/显式 SQLite 事务，并返回 `dataVer`。
