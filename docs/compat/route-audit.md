# 路由审查

审查方法：扫描 `internal/modules/**/*.go`（排除测试）中所有 `/api/...` 字面模式，
与 `docs/compat/official-routes.json` 的官方 `Patterns` 集合逐条比对，并检查跨包重复注册。

> 明细由 `mise exec -- go run ./tools/routeinventory -official ... -python ...` 重新生成到 `docs/compat/endpoint-matrix.{csv,md}`；下表为汇总。

## 结论（本轮）

| 项 | 数量 |
| --- | ---: |
| Go 已注册端点名 | 807 |
| 官方 method+pattern | 769（764 个名称） |
| 官方已实现 | 764 |
| 官方缺口 | 0 |
| 私有/扩展端点 | 43 |
| 跨包重复模式 | **0** |

- 官方模式全部由 `internal/officialapi/routes_gen.go` 持有；业务模块只注册自己实现的子集。
- 本表按**路径**统计，不能发现 method 抄错。`internal/app.App.OfficialCoverage` 改为按 method+pattern 判定；`internal/integration` 已逐条请求 769 条路由的 778 个 pattern，全部 HTTP 200 且无 fallback。
- 接管证据与残余依赖见 `docs/compat/takeover-audit.md`。
- 本轮据此修正 14 条方法/路径错配（渠道通知、广告上报、Devote 测试路由、fight/get_task_list 别名、cron 维护任务等）。
- 官方 769 个 method+pattern（764 个名称）已全部有 Go 路由。
- 仍有 18 个 Python-only 名称未实现（8 个拳脚别名、1 个上传前缀、9 个实际缺口），
  逐条判定见 `docs/compat/python-only-disposition.md`。
- `POST /api/v5/upload_user_file_3|4|5[/{flag}[/{cheat}]]` 由 `saves` 用前缀辅助函数展开注册，
  扫描器只看到前缀字符串，属于预期。

## 官方表外模式

| 模式 | 所属 | 原因 |
| --- | --- | --- |
| `/api/v5/upload_user_file_` | saves | 运行时展开 `3/4/5` 前缀（非实际路由） |
| `/api/v5/get_hangUp_task_info` | hanguptask | Python 单机扩展；POST/GET 均挂载 |
| `/admin/auth/tenants`、`/admin/auth/tenants/{account}` | auth | 多租户令牌管理（仅 token 模式） |
| `/local/update/manifest.json`、`/local/update/{file...}` | gameapi | 本地更新闸门与下载 |
| `/local/recharge`、`/local/recharge/{product}` | miscextra | 单机充值目录/发货 |
| `/api/v5/save_export_archive`、`/api/v5/save_import_archive` | savetransfer | 单机 ZIP 存档导入导出 |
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
