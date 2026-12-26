// Package selfskill 实现神功·自创武学（书房）的 13 条官方 HTTP 契约。
//
// # 官方来源
//
// 控制器: controller/SelfcreatedController.class.php
// 领域:  modules/Selfcreated/SelfCreatedwx.php
// 路由:  routes.php 1415-1447（/api/v5/*）
// 客户端契约: client_fz/src/app/models/SelfCreatedSkillSystem/
//
// # 状态与账务
//
// 官方把书籍/招式写在 tbl_selfcreate_info + tbl_selfcreate_content,
// 颜料/词缀/描述系列解锁写在 tbl_selfcreate_unlock, 每日上限与 5 秒创作锁
// 写 Redis, 元宝走 CurrencyFactory。本实现:
//
//   - 书籍、招式、解锁集合、每日上限、创作锁、幂等回执统一存角色档 _selfskill,
//     与 GM 模块（qualityMode / zhaoMax / thirdType）共用同一份文档;
//   - 每次写操作走 roledata.Update, 状态与元宝镜像一次落盘;
//   - 颜料/后缀/描述系列解锁通过 wallet.Ledger 扣账号级 yuanbao,
//     幂等键 selfskill-<kind>-<account>-<user>-<id>;
//   - 创作/改良卷轴的选中状态由 inherit_skin 的 _inheritskin.propActive 维护,
//     本模块只读取 successRateAdd, 并在一次创作/成书后清除;
//   - 写接口在客户端带 requestId/idempotencyKey 时回放上次结果,
//     指纹覆盖全部业务参数, 同键不同参数回 errcode 1。
//
// 客户端上行字段与官方一致: methods（武学三型 1001..5001）、lv、maps、
// skillName、skillId、colorId、templateId、xiLieId、affixsId、
// set_zhao_attr 的 skillId/zhaoIndex/name/colorId/dscId。
//
// # 端点复审表
//
//	| endpoint | 官方 controller/method | 实现的规则 | 测试 | 缺口 |
//	|---|---|---|---|---|
//	| GET /api/v5/get_books | SelfcreatedController::getSelfCreativeAllBook | createdBooks / creatingBook 分离; 无名武学/无名招式/colorId=1 默认; creatingBook 带 prop; 无创作中书回 [] | TestBooksEmpty, TestCreateZhaoAndCooldown | 软删除历史不保留; 只读本角色档 |
//	| POST /api/v5/create_zhao | SelfcreatedController::getSelfCreativeInfo | 书籍上限 10 (errcode 11)、每日一本 (10)、5 秒锁 (9 + data.times)、武学三型不符、招式上限 (49, 3001=15, 4001=10, 5001=15)、成功率公式、道具加成、品质/模板/描述/词缀生成、失败 result=false + zhaoData=[] | TestCreateZhaoAndCooldown, TestQualityTopProducesSixAffixes, TestBookAndZhaoCaps, TestCreateZhaoReplay | config_selfwx_* 后台数值不在源码包, 用客户端表等价重建; createCondition 解锁点校验、周年礼券 liquan 未实现 |
//	| POST /api/v5/complete_book | SelfcreatedController::getSelfCreatedComplete | 上限 10、每日、重名 errcode 6、至少 6 招、至少 5 招被动、成书并清 creating/卷轴、只回 createdBooks[1] | TestCompleteLearnDelete, TestCompleteLimits, TestCompleteBookReplay | 重名只校验本角色; 屏蔽词 Name::isForbid 未接 |
//	| POST /api/v5/learn_book | SelfcreatedController::setSelfLearnBook | 创作中 errcode 5、已学 errcode 6 且回书、成功标记 learned 并回 createdBooks[1] | TestCompleteLearnDelete, TestLearnCreatingBookRejected | tbl_unlock_event 学习条件未建模 |
//	| POST /api/v5/delete_book | SelfcreatedController::SelfDeleteSkillBook | 创作中拒绝、找不到 errcode 2、回显 skillId、同时清 learned | TestCompleteLearnDelete, TestDeleteCreatingBookRejected | 物理删除, 不保留 isdeleted 记录 |
//	| GET /api/v5/get_zhaoColors | SelfcreatedController::getSelfZhaoColors | 12 种颜料, state 1 解锁/2 待买, price=yuanbao, 附钱包余额 | TestZhaoColorsAndUnlock | 无 |
//	| POST /api/v5/unlock_zhaoColor | SelfcreatedController::setSelfUnlockColor | 已解锁/元宝不足/参数错误, 扣 yuanbao, 回最新 lists+yuanbao | TestZhaoColorsAndUnlock, TestUnlockColorInsufficientYuanbao, TestUnlockReplayDoesNotChargeTwice | 官方 add_game_log/元宝计划未接 |
//	| POST /api/v5/get_zhaoDscs | SelfcreatedController::getSelfZhaoDscs | 需创作中书、templateId 必须存在、按武学三型列系列, state/price, 未解锁系列只列 1 条代表行 | TestZhaoDscsUnlockAndSetAttr | 官方 config_selfwx_zhaoDscId 按招式模板分组; 本实现按 wxtype 分组 |
//	| POST /api/v5/unlock_zhaoDsc_xiLie | SelfcreatedController::setSelfunlockDscXL | 系列必须属于当前三型、已解锁/余额/参数错误、扣 1500、回最新 lists+yuanbao | TestZhaoDscsUnlockAndSetAttr | 同上传奇分组口径差异 |
//	| GET /api/v5/get_skillName_affixs | SelfcreatedController::getSkillNameAffixs | 需创作中书; 只列该武学三型的后缀; state/price + 余额 | TestSkillNameAffixListAndUnlock | 无 |
//	| POST /api/v5/unlock_skillName_affixs | SelfcreatedController::setSelfSkillNameAffixs | 后缀三型校验、已解锁/余额/参数错误、扣 yuanbao、回 lists+yuanbao | TestSkillNameAffixListAndUnlock | 无 |
//	| POST /api/v5/get_successRate | SelfcreatedController::getSuccessRates | 等级项 + 招式项 + 道具项, 下限 0.05; 招式达上限直接 0; 0~1 浮点 | TestSuccessRate | config_selfwx_base 系数按 fz_api 实机调参等价重建 |
//	| POST /api/v5/set_zhao_attr | SelfcreatedController::setSelfzhaoAttr | 需创作中书 + id + index; 名称直写; 颜色/描述必须已解锁; 未知颜色/描述拒绝 | TestZhaoDscsUnlockAndSetAttr | 屏蔽词未接 |
//
// # 官方 errcode
//
//	1  参数/业务错误（默认 get_fail_info）    2  自创失败/书籍不存在
//	5  书未完成不能学习                      6  重名/已学习
//	9  5 秒创作锁（data.times）               10 每日一本
//	11 书籍上限 10
//
// # 已知差异 / 缺口
//
//  1. 官方后台 config_selfwx_base/type/color/suffix/zhaoSeriesId/zhaoDscId/
//     template/zquality/cquality/affix/affixEffect 只存在于管理库, 源码包内没有。
//     本模块用客户端的 zhaoColors/skillAfterAffix/zhaosText/zhaoTemplates/
//     liLianTaskZhaos/params 表重建等价内容; 成功率系数取 fz_api 实机调参值。
//  2. 招式生成不计算官方「创作力阶段/创作质量」两级权重, 品质按 招式规则 的
//     真实分布 (1:14 / 2:3 / 3:12, 神通 4:1) 抽取; 招式模板按 grade<=lv 过滤,
//     词缀数值取 1xxxx/3xxxx/4xxxx 档。
//  3. create_zhao 的 createCondition「需掌握不低于三门」与词缀 unlock 解锁点
//     依赖 tbl_unlock_event, 本实现不拦; 生成招式的 unlockPoint 为空。
//  4. 成书重名官方查全库, 本实现只查本角色档; 名字屏蔽词未接。
//  5. 官方成功后 LoginYuanbao::sendRewordPoint('zhounianqin_jf',150) 的
//     point.liquan 礼券未发, 固定 0。
//  6. 官方删除是 isdeleted 软删除, 本实现直接从 _selfskill.books 移除。
//  7. 组合根注册（internal/app/app.go 的 modules 列表）不在本模块内; 本模块已提供
//     New / Register / OfficialPatterns, 13 条路由与 gm 的 test_* 端点不重叠。
//
// # 审计修复补充 (G2-105 / G2-112 / G7-450)
//
//   - create_zhao 已有 creating 时按本次 methods 对应的官方模板回填失效的
//     templateId；normalize 的 nextId 同时纳入 books 与 creating 的 id，避免
//     下一本书复用未完成 id。
//   - complete_book 书名与 set_zhao_attr 招式名接入官方屏蔽词表（与神兵
//     contains_blocked_word 同一份数据），命中回「<名>是非法词汇，请更换后再试」。
//   - 全局技能名去重仍需官方全量技能名表（仓库未携带），未伪造；本包保留本角色
//     重名校验。
package selfskill
