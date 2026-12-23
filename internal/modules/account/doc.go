// Package account 实现官方账号/角色元数据、登录数据总契约, 以及
// UserController 里散落的实名、改名、支付校验、属性来源记录接口。
//
// # 状态
//
// 账号与角色元数据在 0001_accounts.sql + 0002_account_identity.sql:
//
//	accounts       账号 → cid / channel / platform / active_userid / slots_bought / last_login_ms
//	account_roles  userid / role_id / account_id / name / created_at_ms
//
// account_id 是客户端 uuid 头，cid 是对外数值账号 ID，userid 是角色 ID。
// 本地 SQLite 与云端 PostgreSQL 共用同一 login contract；本地不再返回空
// account/role，也不把完整角色档塞进登录响应。
//
// 角色正文仍由 saves 模块按 (account_id, userid) 保存。本模块新增的实名、
// 改名档案、上下线审计、属性来源日志统一收进角色档字段 _account (version=1),
// 与 roledata.Update 同一次落盘, 不开新表、不新建状态文件:
//
//	realname  {ai, name(脱敏), idNum(脱敏), adult, status, ts}
//	profile   {nameChangedAt}
//	sessions  最近 100 条上下线事件 (pi 只存哈希)
//	attr      version → {codeVersion, attrName, logVersion, entries[<=500]}
//
// 隐私取舍: 原始姓名、身份证号、防沉迷 pi 一律不落盘; 实名查询只回脱敏值。
//
// 并发: 本模块按既有 New 签名自行构造 roledata.Service, 与组合根给其它模块的
// 实例共用 saves 表但锁不共享; 同一角色的跨模块并发写是最后写入者获胜,
// 与旧的 create_account 直写存档行为一致。
//
// # 路由与实现
//
// | endpoint | 官方 controller/method | 本模块实现 | 测试 | 差距 |
//
// | POST /api/v5/create_account | UserController::createAccount | 建账号; userid>0 切换角色, -3 校验 roleData 后建号并存档, 0 返回当前角色 | TestCreateAccountAndRoleFlow | 官方先查渠道黑名单, 本服无 |
// | POST /api/v5/create_role | UserController::createRole | 分配 userid, 回钱包元宝 | TestCreateAccountAndRoleFlow | 官方按渠道/存档位限制数量 |
// | POST /api/v5/get_game_user_info_2 | UserController::getGameUserInfo2 | 官方完整 account/role: guanqialimit map, cid/createTime, role 默认字段/原始创号时间/挑战数组/实名对象 | TestCreateAccountAndRoleFlow, TestLoginPayloadIsStableAcrossAccounts | 月卡/雅士/观影/关卡包权益未接订单域, 默认 0/空 |
// | GET /api/v5/getWebConfig | routes.php 闭包 Game::getWebConfig | 内嵌 webrconfig.json, PackageChecklist.guanfang 标记 2.1.02 | TestWebConfigPackageCheck | 官方配置随运营版本变化 |
// | POST /api/v5/report_cheat | UserController::reportCheat | 官方空实现, 回 errcode 0 | 无 (与官方一致) | 不做反作弊判定 |
// | GET /api/v5/get_yuanbao | UserController::getYuanbao | 钱包账本账号级 yuanbao | TestGetGameUserInfoAndYuanbao | 无 |
// | POST /api/v5/get_game_user_info | UserController::getGameUserInfo | 官方旧结构: account{guanqialimit(map),duocundang,cid,createTime} + role{yueka,baoyuefengshenfu} | TestGetGameUserInfoAndYuanbao | 关卡包/月卡权益未接订单域, guanqialimit 为空 map、月卡为 0 |
// | GET /api/v5/is_changed_name | UserController::isChangedName | 角色档 isChangeName: 1=已改, 0=未改; 异常值回 errcode 2 | TestUpdateUsernameFlow | 官方 'D' 来自 tbl_user, 本服只有布尔 |
// | POST /api/v5/update_username | UserController::updateUserName | ≤4 字符; 空名 544, 超长 545, 重名 540, 已改 542, 写入失败 541; 查重覆盖 account_roles.name 与存档正文 name, 名字与 isChangeName 同次落盘 | TestUpdateUsernameFlow | 未接官方屏蔽词表 (Common\Name); 区分大小写 |
// | POST /api/v5/new_real_auth | UserController::newRealNameAuth | 本地校验 18 位身份证格式/GB 11643 校验位/出生日期/年龄, 只存脱敏结果; 成年/未成年随应答返回 | TestNewRealNameAuthAndQuery | 不接国家防沉迷系统 (无 appId/bizId/白名单 IP), 不冒充认证报文 |
// | POST /api/v5/new_real_query | UserController::newQueryRealName | 按 ai 查本地记录, 姓名 "张*"、证件号前 6 后 4, 查不到回 errcode 1 | TestNewRealNameAuthAndQuery | 没有"认证中"等国家系统状态机 |
// | POST /api/v5/report_real_loginout | UserController::newReportRealLoginInout | 本地有界审计: 最近 100 条, 只留官方字段, pi 存哈希, 同事件重放不重复 | TestReportRealLoginoutBoundedAndIdempotent | 不上报国家系统 (无接入资质) |
// | POST /api/v5/upload_attr_log | UserController::recordAttrSource | 以 version 幂等 (重复回 errcode 1 + data.errmsg=数据已存在), 版本 ≤20、明细 ≤500 条, 额外字段只留短标量 | TestUploadAttrLogIdempotentAndBounded | 旧版本被淘汰后同一 version 可再次写入; extra 字段不再全量保存 |
// | POST /api/v5/check_pay_sign | UserController::checkPaySign | 校验 key/activity_id/dataVer/currencyVersion 形状; 没有 IAP/渠道订单表, 默认回官方失败 | TestCheckPaySignUnsupported | 不伪造支付成功; 仅 FF_ACCOUNT_PAY_TEST_KEY 完全匹配时回 test_channel=true, 且不发任何货币/商品 |
// | GET /api/v5/delete_login_yuanbao_cache | UserController::deleteLoginYuanbaoCache | 官方测试路由; 清 dailymisc 的 _dailyMiscState.login (last/got/今日 days), 只动调用者角色 | TestDeleteLoginYuanbaoCache | 官方按 Options 键删除; 本服没有 Options 表, 按角色档同一字段清 |
//
// # 已知缺口 (不伪造成功)
//
//   - check_pay_sign 没有真实支付渠道/订单/回调; 除本地联调键外一律失败。
//   - 实名只做本地格式与校验位校验, 不是国家新闻出版署认证结果;
//     new_real_auth/new_real_query/report_real_loginout 都不向外部系统发请求,
//     官方请求里的 test code 参数在本服被忽略。
//   - 改名没有官方屏蔽词表; 只做长度、空值、控制字符与全服唯一性检查,
//     唯一性扫描 account_roles.name 与 role_saves 正文的 name (区分大小写),
//     并发改名时存档正文的查重不是原子操作。
//   - 关卡包/月卡/包月分身符来自官方购买表; 本模块暂未接订单/权益域,
//     guanqialimit 为空 map、月卡为 0。cid 来自 accounts.cid, 迁移时按 rowid 回填。
//   - delete_login_yuanbao_cache 在官方是测试环境路由; 本服是单机部署, 没有
//     生产/测试路由开关, 保持与官方相同的无鉴权行为 (只影响本人当天领取记录)。
package account
