// Package savetransfer implements the local-server save export/import extension.
//
// # 来源与边界
//
// 官方 PHP 端没有存档导出/导入：routes.php（含 service_routes.php、cron_routes.php）
// 不存在 save_export / save_import_list / save_import / save_delete，也没有对应的
// Controller 方法，因此本包不是官方协议复刻，而是对齐 Python 本地服的
// fz_api/save_transfer.py（v1）与 fz_api/save_transfer_v2.py（多角色 + 账号资产）
// 的语义，并把数据源从「服务器磁盘上的 JSON 文件」换成「当前认证账号在 SQLite
// 的 role_saves / account_slots」。路由统一挂在 /api/v5 下，供后续客户端/GM
// 面板调用。
//
// # 状态与存储
//
//   - 角色进度：saves.role_saves.document 原始字节。各业务模块的 state 都存在
//     角色档的命名空间键内（如 _selfskill、_shenbing、_challengemap），因此
//     导出/导入整份角色档即可，无需逐模块枚举文件，也不新增 SQL 表。
//   - 账号快照：account/account.json，由 account_slots 的存档位、roleId、
//     userid、active 生成。
//   - 备份文件：<FF_DATA_DIR>/backups/<sha256(accountId)[:16]>/fzjh_save_*.zip。
//     账号目录用摘要命名，避免账号明文与路径字符；list/import/delete 只在该
//     目录内工作。导入前自动生成 fzjh_save_preimport_*.zip。
//   - zip 布局：manifest.json + README.txt + account/account.json +
//     roles/<roleId>/save.json。manifest 记录每个数据文件的 path/size/sha256，
//     格式名 fzjh-save-export、版本 2。
//
// # 端点
//
//	| Endpoint                        | 官方 PHP controller/method | Python oracle                         | 实现规则                                                                 | 测试                                                              | 差距 |
//	|---------------------------------|----------------------------|---------------------------------------|--------------------------------------------------------------------------|-------------------------------------------------------------------|------|
//	| POST /api/v5/save_export        | 无（本地扩展）              | save_transfer._ep_export + v2.export_zip | 读出当前账号全部存档位与角色档，写 zip 备份；返回 name/sha256/size/files/manifest，并把 zip 以 base64 放在 archive（encoding=base64, contentType=application/zip） | TestExportListImportRoundTrip, TestExportEmptyAccountAndList | 不返回服务器 path（无意义且泄漏路径）；官方客户端无入口，需要自行解码 archive |
//	| GET  /api/v5/save_import_list   | 无（本地扩展）              | save_transfer._ep_import_list         | 只扫描当前账号目录；返回 name/size/sha256/mtime/createdAt/accountId/roles/version/files/auto/valid；损坏或异账号文件 valid=false | TestExportListImportRoundTrip, TestImportRejectsCrossAccountBackup | 逐文件计算整包 sha256；备份多时列表 I/O 线性增长，无缓存 |
//	| POST /api/v5/save_import        | 无（本地扩展）              | save_transfer._ep_import + v2.import_zip | 校验 manifest 格式/版本/createdAt/accountId、文件数/大小/sha256、路径、重复条目、角色档 JSON 与 userid；生成 preimport 备份；单事务删除并重建 role_saves/account_slots；幂等 | TestExportListImportRoundTrip, TestImportRejectsCorruptSHA256, TestImportRejectsZipSlip, TestImportRejectsCrossAccountBackup, TestImportRollsBackOnTransactionFailure, TestImportRejectsUnsupportedManifestVersion, TestImportRejectsDuplicateEntries | 只接受本模块 v2 布局；Python v1/v2 备份的 wallet/privilege/mixed/world 文件不导入；不做网络流式上传 |
//	| POST /api/v5/save_delete        | 无（本地扩展）              | save_transfer._ep_delete              | 名字必须匹配 ^fzjh_save_(preimport_)?[0-9_]+\.zip$；只删当前账号目录内的普通文件；可选 sha256 复核；拒绝 ..、路径分隔符、大小写重名、符号链接 | TestDeleteOwnBackupOnly, TestImportRejectsCrossAccountBackup | 只按精确文件名删除，无批量/按前缀清理；不自动回收 preimport |
//
// 请求/响应尽量沿用 Python 形状：save_import/save_delete 读 name + sha256；
// save_export 返回 name/size/files/sha256/createdAt/manifest/diagnostics，
// save_import 返回 restored/accountId/roles/files/preimport/need_restart/
// diagnostics。差异：export 额外返回 base64 archive，不返回 path；preimport
// 返回文件基名而不是服务器绝对路径；need_restart=false（数据在 SQLite，已即时
// 生效）；错误用官方 errcode（参数/校验失败 1，事务失败 3）。
//
// # 安全校验
//
//   - manifest：format 必须为 fzjh-save-export，version 必须为 2，createdAt 为
//     RFC3339，accountId 必须存在且等于认证账号（跨账号导入直接拒绝）。
//   - zip：拒绝绝对路径、盘符/冒号、反斜杠、控制字符、空段、"." 与 ".."；
//     zip 内不得有 manifest 之外的数据文件；同名 zip 条目/manifest 路径/
//     roleId/存档位重复一律拒绝。
//   - 大小：manifest ≤1 MiB、单文件 ≤16 MiB、解压总量 ≤64 MiB、数据文件
//     ≤500、zip 条目 ≤508、zip 文件 ≤96 MiB；读取时再按声明大小硬截断，
//     防止压缩炸弹和 manifest 尺寸攻击。
//   - 完整性：每个数据文件重新计算 sha256 并与 manifest 比对；声明大小必须
//     等于实际字节数；角色档必须是 JSON 对象（或 [对象,...]），且文档内
//     userid 与存档位 userid 一致。
//   - 归属：备份目录按 sha256(accountId) 隔离；manifest.accountId、
//     account/account.json.accountId、认证账号三者必须一致；角色只能来自
//     manifest 与账号快照的交集，避免把别的账号/存档位塞进当前账号。
//   - 文件系统：delete/read 用 Lstat 拒绝符号链接与非普通文件，用
//     filepath.Rel 再次确认目标在账号目录内；写入用临时文件 + rename 发布。
//   - 并发：export/import/list/delete 按账号串行化。roledata.Service 只能按
//     userid 读写单个角色，无法枚举整账号或做事务性整体替换，因此本模块直接
//     读写 saves 表；跨模块的角色写入交给 SQLite 事务串行化。
//   - 事务：导入先完成全部校验和 preimport 备份，再在单个 SQLite 事务里
//     删除并重建 role_saves/account_slots；任何写入失败整体回滚。
//
// # 已知差距
//
//   - 非官方路由：官方客户端没有存档导出/导入 UI，需要 GM 面板或后续客户端
//     支持 base64 archive；本模块不提供 HTTP 文件下载端点。
//   - 仅支持本模块的 v2 布局；Python v1/v2 备份包含账号资产文件（wallet/
//     privilege/limit_package/gift_once/inherit_skin/混合账/世界账），本模块
//     以 SQLite 角色档为唯一进度源，不读取这些散文件。
//   - 账号模块元数据（account_roles 名称、channel、slots_bought）不导入；
//     恢复只覆盖 saves 表。accounts 表存在时仅同步 active_userid，避免
//     login(0) 指向被替换的旧角色。roleId 名称仍由 account 模块维护。
//   - primery_keys、save_quarantine、save_archives 不在备份内；primeryKey
//     在导入后继续由 saves 模块上传/下载流程轮换。
//   - 无自动保留策略：每次导入都会新增一份 preimport 备份，需要运维/后续
//     任务清理。
//   - 整包在内存中编码/解码；64 MiB 上限与 base64 的 ~33% 膨胀决定了不适合
//     超大存档。多进程部署时账号锁只在进程内生效，需要数据库/文件锁扩展。
//   - 导入事务与其它模块的在线角色写入没有全局停机点；SQLite 串行化只能保证
//     事务原子性，无法阻止导入提交后在线请求继续写角色档。
//   - 只做字节上限，不做压缩比检查；delete 只接受精确文件名，不支持通配。
//
// # 组合根
//
//	sv, err := savetransfer.New(db, cfg.DataDir, dataVer, proto, log)
//	// 然后与其它模块一起放入 modules 列表即可。
package savetransfer
