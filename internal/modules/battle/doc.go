// Package battle 实现官方 PVP 服务器/账号服之间的 BattleController 契约。
//
// 官方代码 (main-reverse/ARCHIVE/.../src):
//   - controller/BattleController.class.php: verifyUser / verifyUser2 /
//     uploadFightResult;
//   - service_routes.php:129-134 把三条路由挂在 /api/service 下。
//
// fz_api (Python 私服) 没有实现这个控制器; 契约以 PHP 源码与
// docs/compat/endpoint-matrix.csv 为准。
//
// # 路由与实现
//
//	| 端点 | 官方 controller/method | 本模块规则 | 测试 | 缺口 |
//	| POST /api/service/verify_user | BattleController::verifyUser | body 必填 platform/channel/userid/uuid; platform 不认识回 errcode 1 "platform not exists"; 用户存档不存在回 2 "user not exists"; 成功回官方 getUserInfoForBattle 字段集 + dataVer | TestVerifyUserExistingAndAbsent | 单库部署不再按 platform/channel 选 DB, channel 只做必填校验; cid/yuanbao 等账号级字段缺失时回 0/空串 |
//	| POST /api/service/verify_user_2 | BattleController::verifyUser2 | 从 platform/channel/userid/uuid 头取用户; 缺字段回 3; isChangeName == "D" 回 2 官方文案; 用户不存在回 4 | TestVerifyUser2HeadersAndNameFlag | 官方 parse_request_header 会给 platform/channel 默认值, 本模块统一按缺失参数处理 |
//	| POST /api/service/upload_fight_result | BattleController::uploadFightResult | 校验来源 IP、roleId/targetId/filePath/result/version; fightKey (缺省 filePath) 幂等; 同键不同内容拒绝; 成功写角色档 _battle 并回 data=[] | TestUploadValidAndReplay, TestUploadValidation, TestUploadConcurrentReplay | 不落 fzjh_pvp_fight_attr 属性快照, 不向外部 pre_url 拉取回放文件; 官方没有签名字段, 部署可用 WithResultSignatureKey 启用 HMAC |
//
// # 状态
//
// 全部在角色档 `_battle` (version=1):
//
//	next_id  下一个结果 id
//	results  [{id,role_id,target_id,role_name,target_name,role_channel,
//	          target_channel,random_seed,fight_key,result,total_fight_time,
//	          file_path,version,created_at}] 最多 32 条
//
// 官方把结果写进 MySQL 自增表; 本服没有 PVP 库, 合并进角色存档, 与
// roledata.Update 同一次落盘。结果只做审计留痕, 不改货币/物品/属性。
//
// # 完整性与幂等
//
//   - 来源 IP 白名单复现官方 uploadFightResult 的固定 IP, 并允许本机回环;
//     可用 WithUploadSources 覆盖。
//   - roleId 缺省取 userid 头 (官方同); targetId 必须为正且不能等于 roleId。
//   - filePath 必须是相对字母数字路径, 拒绝绝对路径、URL、反斜杠与 `..`。
//   - result 必须是非空文本 (<=512 字节), 防止空结果覆盖审计记录。
//   - version 可选, 必须是 0..1000000 的整数。
//   - 同一 fightKey (或没有 fightKey 时的 filePath) 重放同一内容 -> 成功且不
//     重复写档; 内容不同 -> errcode 3, 不覆盖历史。幂等窗口是最近 32 条结果,
//     更早的键会随有界状态淘汰。
//
// # 已知缺口 (不伪造成功)
//
//   - 不实现官方 pvpAttrRecords: 私服拿不到 PVP 回放文件, 也不会在请求线程
//     里同步 GET 外部 URL, 因此没有 fzjh_pvp_fight_attr 的逐属性快照。
//   - 没有 PVP 服的技能/装备结算, 战斗结果只作为上传审计, 不发放奖励。
//   - 官方按 platform/channel 选分库; 本服单库部署, 只校验 platform 合法,
//     channel 不做渠道白名单。
//   - verify_user 成功应答在官方用 success($user, false) 明文返回; 本服统一
//     走 FZJH03 加密通道, 与其它业务接口保持一致。
package battle
