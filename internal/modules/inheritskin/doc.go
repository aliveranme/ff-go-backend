// Package inheritskin 移植官方传承/转生、苍黄翻复(界面皮肤)、洗点、
// 自创武学补充、先贤书案(武学记录)与地宫古迹任务域。
//
// 官方「传承/转生 / 苍黄翻复(界面皮肤) / 洗点 / 自创武学补充 / 先贤书案(武学记录) /
// 地宫古迹任务」域。路由逐条对应 `routes.php`，业务口径以官方 PHP 控制器为准，
// `fz_api/inherit_skin.py` 只作为客户端契约与私服校准的补充。
//
// # 路由（22 条 inherit_skin.py 接口 + 1 条支撑接口）
//
// | 方法 | 路径 | 官方实现 | 说明 |
// | --- | --- | --- | --- |
// | POST | `/api/v5/canInherit` | RoleController::canInherit | 传承前置校验 |
// | POST | `/api/v5/createNextRoleTask` | RoleController::begin | 给继承人取名、建待完成记录 |
// | POST | `/api/v5/finishNextRoleTask` | RoleController::end | 交上新角色档、完成传承 |
// | POST | `/api/v5/get_chuanchen_user_info` | RoleController::getChuanchenUserInfo | 历代前辈属性 |
// | POST | `/api/v5/get_other_skills` | DreamController::getDreamSkills | 指定那一世的江湖书页武学 |
// | POST | `/api/v5/study_other_skill` | DreamController::studyDreamSkill | 向前辈请教 |
// | GET | `/api/v5/get_ui_theme_list` | CommonController::getUiThemesList | 支撑接口（见下） |
// | GET | `/api/v5/buy_ui_theme/{uiId}` | CommonController::buyUiTheme | 苍黄令购买皮肤 |
// | GET | `/api/v5/use_ui_theme/{uiId}` | CommonController::useUiTheme | 切换皮肤 |
// | POST | `/api/v5/get_attribute_times` | DailyNewActivityController::getAttrbute | 洗点次数/冷却 |
// | POST | `/api/v5/remove_attribute_point` | DailyNewActivityController::setAttrbute | 花 300 元宝洗点 |
// | POST | `/api/v5/upload_wash_attribute_record` | DailyNewActivityController::uploadWashAttributeRecord | 洗点记录留档 |
// | GET | `/api/v5/get_propList/{propType}` | SelfcreatedController::getSelfPropList | 创作/改良道具 |
// | POST | `/api/v5/use_create_prop` | SelfcreatedController::getSelfCreatedProp | 使用创作卷轴 |
// | POST | `/api/v5/use_improve_prop` | SelfcreatedController::useSelfImproveProp | 使用改良书卷 |
// | GET | `/api/v5/get_record_skills` | SkillsRecordController::getRecordSkills | 先贤书案 |
// | POST | `/api/v5/record_skill` | SkillsRecordController::recordSkill | 记录武学 |
// | POST | `/api/v5/learn_skill` | SkillsRecordController::learnSkill | 学习已记录武学 |
// | POST | `/api/v5/get_task_info` | TaskSystemController::getTaskInfo | 地宫古迹 task22 |
// | POST | `/api/v5/accept_task` | TaskSystemController::acceptTask | 接取 |
// | POST | `/api/v5/finish_task` | TaskSystemController::finishTask | 记录古迹积分 |
// | POST | `/api/v5/reset_task` | TaskSystemController::resetTask | 重置待提交任务 |
// | POST | `/api/v5/submit_task` | TaskSystemController::submitTask | 提交并发奖 |
//
// `get_ui_theme_list` 不在 `inherit_skin.py` 的 22 条清单里，但换皮面板先读它拿
// `isBuy`/`usedUiId`，缺了它「购买/使用」在客户端没有入口，因此作为支撑接口一并
// 实现（官方 `CommonController::getUiThemesList`，此前没有任何 Go 模块接管）。
//
// 没有与其它模块重复注册的路径（`gm` 模块只有 `test_*` 调试入口）。
//
// # 状态归属
//
// 账号级（本包 SQLite 迁移 `inheritskin_*`）：
//
//   - `inheritskin_chain` —— 官方 `tbl_next_role`：一代一行，`status=0` 待完成 /
//     `1` 已传承；`role_attr` 存退隐角色整份角色档快照（`get_chuanchen_user_info`
//     可取任意 key），`parent_skills` 存可请教的江湖书页武学，`role_digest` 用于
//     90 秒幂等。唯一索引保证同一账号只有一条待完成记录、同一时间只有一套使用中皮肤。
//   - `inheritskin_heir_ids` —— 继承人 userid 分配（官方 `tbl_user` 自增主键；
//     这里从 9 亿起，避免撞普通角色 id）。
//   - `inheritskin_theme` —— 官方 `tbl_user_ui`：皮肤随传承转移，所以归账号级。
//   - `inheritskin_wash_record` —— 官方 `tbl_wash_attribute_record`：只追加。
//
// 角色级（角色档 `_inheritskin`，JSON 字符串）：
//
//   - 洗点窗口 `{remaining, expiresAt, lastAt}` —— 官方 Redis
//     `fzjh:attrbute:lists:<uid>` 的 (次数, TTL)；
//   - 正在创作的卷轴 `propActive`、已记录/已学/已请教的武学、改良记录、task22 状态。
//
// 创作/改良道具复用 `_misc.prop`（官方 `add_prop` 已经是道具发放入口，
// `dailymisc` 承接该路由）。本包只改这一个子键，避免两本道具账各说各话。
//
// # 官方校准的部分
//
//   - 传承上限 5 次；等级门槛 600/700/800/900/1000；传承间隔 10/24/35/51/68 天
//     （`times` 表按已传承次数取档，官方 2026-06-25 改版后的数值）；名字 ≤4 个汉字
//     （`mb_strlen > 4` → errcode 545）；同名/已有未完成传承 → errcode 540/3。
//   - `canInherit` 的 errcode：3 无角色数据 / 5 无待传承记录 / 6 本角色已完成传承 /
//     7 邮驿有未领附件 / 8 邮驿异常 / 9 正在领悟；另外落地客户端两层养成闸
//     （四项属性满值 + 亲密度 ≥37，破境/冲脉中禁止传承）。
//   - `finishNextRoleTask`：正文必须带 `roleData`+`dataVer`+`currencyVersion`
//     （否则 errcode 5）；完成后把新角色档落到继承人 userid（官方 `UPDATE tbl_user`），
//     前辈快照入链；同一份 roleData 90 秒内重发不重复计次（客户端 `inherit` 带 RETRY）。
//   - 皮肤：8 套（`default` 免费自动装备，`uijiemian1..4` 30 苍黄令，
//     `uijiemian5..7` 60），价格/贴图/稀有度取自官方
//     `configureSystem/contentConfiguration.json`；已拥有/未拥有/在使用中
//     分别回 1/1/2（`use_ui_theme` 的 errcode 2 客户端当成功）。购买在账号锁内
//     「先落皮肤行再扣苍黄令」，扣款失败补偿删除，并发购买只会成功一次。
//   - 洗点：300 元宝/次、3 次/12 小时窗口、每次把窗口在剩余 TTL 上再延长 12 小时
//     （`Discoupon::getAttrTimes/setAttrTimes`）；先判元宝再判次数（官方顺序）。
//     元宝走 `wallet.Ledger`（真源）并回写角色档镜像，返回的 `yuanbao` 是扣后余额。
//   - 地宫古迹：task22 状态 3/6/7/9，完成线取客户端 fb220 的真实里程碑
//     （50/100/200/300/400），提交奖励保留 fb220 真会掉的「复思之书×1」。
//     跨周刷新保留 `zcount`；上周完成、这周才提交回官方 errcode 5（不发奖）。
//   - 洗点记录、`get_propList` 分组（functionType 1 = 创作，2/3/4 = 改良）、
//     创作卷轴「同时只能用一张」（`inconformityText`）均为官方原文。
//   - 每个动作都取一次 `dataver.Counter` 并写进应答（对象进 `data.dataVer`，
//     数组/标量用同级 `dataVer`）。
//
// # 已知差异 / 未实现（不伪造成功）
//
//  1. `RoleController::end` 里那一长串跨系统继承（月卡/雅士/观影特权、邮件转移、
//     拳脚/经脉/家园/门客/竞拍/自创武学、活动积分与礼包次数…）没有搬进本包：
//     它们各自属于对应模块的账本，应由组合根协调或由那些模块自己的迁移处理。
//     本包完成的是「传承链 + 继承人角色档 + 皮肤 + 可请教武学」这几件事。
//  2. 名字合法性只用本账号传承链查重（官方还查全局 `tbl_user` 与敏感词表，
//     本后端没有全局名字服务）；errcode 540 的语义保留。
//  3. 传承间隔用「上一次传承完成时间」当上一代角色的创建时间（官方读
//     `tbl_user.inserttm`）；首次传承没有注册时间可依，不施加间隔。
//  4. `canInherit` 的 kaigua（封号）检查、`isUserCheat` 数据校验没有对应基础设施，
//     跳过；`insight` 闸读经脉模块的 `_insight.activeInsights`。
//  5. 先贤书案的花费用 `amartial`(记录) / `bmartial`(学习) 各 1：官方价目表
//     `skills_cost_config` 只在后台 Options 里，客户端与源码都拿不到；这是唯一
//     一处私服校准常数（`fz_api/inherit_skin.py` 同样如此）。官方按次数分档，
//     本包是固定价。
//  6. `get_record_skills.dream_skills` 恒为空（官方来自后台 Option
//     `dream_reward_wuxue`），因此 `record_skill(skill_type=2)` 会如实回
//     「非梦境获取的门派武学无法记录」。
//  7. 地宫古迹的 `client.attrs`（exp/潜能）与随机掉落表
//     （`task_reward_config` / `task_reward_prop`）没有搬运，只保留 fb220 的固定
//     改良道具；`server.currency` 为空。
//  8. 自创武学的服务端状态（`tbl_selfcreate_*`）不在本后端：`use_improve_prop`
//     只校验「正在创作（已用创作卷轴）+ 等级 + 持有量」并扣道具、留改良记录，
//     招式品质/模板重掷仍由客户端的书籍数据决定；官方按 `zhao_quality` 校验的
//     `needZhaoQuality` 无法在此验证。
//  9. `study_other_skill` 只记录「已请教」，不扣江湖阅历、不写客户端技能经验
//     （官方把梦境奖励落 `tbl_dream_reward`，本后端没有该表）。
//  10. `get_other_skills` 不设「通关第 35 章」服务端闸：官方 `DreamController`
//     也没有这道闸，客户端 `CommonResults` 自己会先拦。
//  11. 官方 `getChuanchenUserInfo` 在缺 key/非数组时不返回（PHP 漏写 return），
//     本包回 errcode 1/2，避免客户端等不到应答。
//
// # 测试
//
// `go test -race ./internal/modules/inheritskin`：临时 SQLite + 加密 HTTP 全栈，
// 覆盖传承资格（等级/孩子/亲密度/破境/冲脉/领悟/邮件/待传承记录）、
// 取名与传承生命周期（含 5 次上限、间隔、90 秒幂等、GM 直传）、
// 前辈属性与请教池、皮肤购买/使用与并发幂等、洗点次数与冷却/元宝、
// 洗点记录、道具分组与消耗、武学记录/学习、地宫古迹任务全流程与跨周行为。
//
// # 审计修复补充 (G2-17 / G6-42 / G6-49 / G6-50 / G7-179 / G7-186 / G7-187 / G7-450)
//
//   - finishNextRoleTask 落盘继承人前：清理服务端私有账本键（_fist/_selfskill/
//     _biwu/_meridian 等前世进度），按客户端 Role_Inherit 官方白名单从旧角色重建
//     skills；补齐 Role.lua inherit 默认模板、按传承链（含本次）合并投影
//     inheritHistory（userid/名字后缀匹配、保留客户端字段、最近 5 世）。
//   - 新建/落盘继承人名接入官方屏蔽词表（errcode 540）；全局 tbl_user 重名与
//     全局技能名表仍缺基础设施。
//   - ProjectInheritRole 供 saves/account 下载路径调用；当前下载/登录投影接线
//     在非本域模块。
package inheritskin
