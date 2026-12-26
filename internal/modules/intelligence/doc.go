// Package intelligence 实现江湖情报系统 (IntelligenceSystemController)。
//
// 官方账本分两处: 当日情报 (客户端现场抽签后上传) 放在 Redis hash
// fzjh:daily_intelligence, 按 uid 一个字段, 当天 23:59:59 过期; 已购买
// 记录放在 tbl_new_user_intelligence。本模块把两者合并进角色档
// _intelligence, 与角色存档同一次落盘, 不开新 SQL 表。
//
// # 路由与实现
//
// | endpoint | 官方 controller/method | 本模块实现 | 测试 | 差距 |
// |---|---|---|---|---|
// | GET /api/v5/get_intelligence_data | IntelligenceSystemController::getIntelligenceData → IntelligenceSystem::getDailyIntelligence/getUserIntelligence | 三态应答: errcode 2 今日未上传 + bought_intelligence_list/bought_technique_list; errcode 1 已上传待买 + currency_type/price (无 intelligence_list); errcode 0 已买 + intelligence_list[{id,is_read}]。换日按服务器本地日历日 (复现 Redis 23:59:59 过期), 已购买行跨日保留; 每个应答都补 dataVer | TestGetIntelligenceDataStates, TestDailyResetKeepsPurchases | 没有跨角色/跨进程 Redis 账本, 当日情报按角色存 _intelligence; getFlag 的旧表迁移失败分支不适用 (本服没有 tbl_user_intelligence) |
// | POST /api/v5/upload_intelligence_data | IntelligenceSystemController::uploadIntelligenceData → setDailyIntelligence | 一天只接受一次; 两个 list 必须数组且不能同时为空; currency_type/price 必须数字且非负; 已购买过的同 id 阅读状态合并进当日列表; 记录上传批次 Sequence 供元宝扣款幂等 | TestUploadValidation, TestUploadAcceptsNumericStringsAndNumbers, TestDuplicateUploadAndBuy | 不写 Redis; 上传成功不弹购买框 (询问由客户端 errcode 1 分支完成) |
// | GET /api/v5/buy_day_intelligence | IntelligenceSystemController::buyDayIntelligence → checkCurrencyEnough/removeCurrency/insertUserIntelligence | 未上传回"当前没有情报可以购买", 已买回"今日已经购买情报，无需重复购买"; currency_type 0/1 (碎银) 与官方一致不扣; 2 扣角色 yinpiao; 3 扣钱包 yuanbao 并同步角色档镜像; 每日只能买一次; 按 INSERT IGNORE 语义插入已购买行 (保留已有阅读状态); 返回 currency_type/remove_price/intelligence_list[{id,is_read}] | TestGetIntelligenceDataStates, TestFreePurchaseDoesNotCharge, TestYuanbaoPurchase, TestConcurrentBuyChargesOnce | 不写 game log/元宝计划; 元宝扣款与角色档不是同一 SQL 事务 (钱包先落账, 幂等键避免重试重复扣款); 碎银服务端不扣 (客户端本地 addAttr money) |
// | GET /api/v5/get_technique_list | IntelligenceSystemController::getTechniqueList → getUserIntelligence('1') | 返回全部 intelligence_type=1 已购买行 [{id,is_read}]; 未购买时是空数组, 不伪造秘辛 | TestTechniqueListUnlock, TestDailyResetKeepsPurchases | 不内置 qingbaoku 表; 秘辛内容完全来自客户端上传的 technique_list |
// | POST /api/v5/read_intelligence | IntelligenceSystemController::readIntelligence | intelligence_id 必须是字符串, intelligence_type 必须数字; 1/2 普通情报 (需当天已购买且 id 在当日列表), 3 技巧类 (需已购买该 id); 未知 id/类型回官方文案; 已读再读直接成功且不重复写档 | TestReadProgressIdempotent, TestReadInputValidation | 只记阅读进度, 不发阅读奖励 (官方也没有) |
// | GET /api/v5/delete_day_intelligence | IntelligenceSystemController::testDeleteDayIntelligence | routes.php 测试路由: 生产环境且 uuid 头不含 "fzjhtest" 时与未注册路由一样回 404; 只清当日账本, 已购买行保留 (官方只 hDel Redis); 无当日账本回"缓存不存在，删除失败" | TestDeleteRoutes, TestDeleteRouteProductionGate | 清的是角色档 _intelligence.daily, 不是 Redis |
// | POST /api/v5/delete_bought_intelligence | IntelligenceSystemController::testDeleteBoughtIntelligence | 同一测试闸门; type 1 删 intelligence_type=0 的行, type 2 删 intelligence_type=1 的行, 其它回"参数错误"; 没有任何已购买行时回"数据不存在" | TestDeleteRoutes, TestDeleteRouteProductionGate | 官方 DELETE 真删行; 本服删的是角色档 _intelligence.purchased (同样不可恢复) |
//
// # 状态
//
// 全部在角色档 _intelligence (version=1):
//
//	day          当前日历日 "YYYY-MM-DD"; 与服务器本地日不同则丢弃 daily
//	daily        uploaded/bought/currency_type/price/sequence
//	             intelligence [{id,is_read}] 当日普通情报
//	             techniques   [id]            当日技巧类情报
//	purchased    [{id,type,read}] 已购买行; type 0=情报信息, 1=技巧信息
//
// id 一律按字符串保存与下发 (客户端 Intelligence:getId 返回 tostring(id)),
// 上传时数字 id 会归一成同值字符串; 空 Lua 表编码成 {} 时按空数组接受
// (PHP is_array({}) 为真)。
//
// # 货币口径
//
// 与客户端 IntelligenceConstants.CurrencyType 一致: 0/1 碎银, 2 银票,
// 3 元宝。银票在角色档里与购买记录同一笔 Update 原子扣减; 元宝扣钱包账本
// (唯一真源) 后回写角色档镜像; 碎银由客户端本地扣, 服务端只记账。
//
// # 已知缺口 (不伪造成功)
//
//   - 不内置情报/秘辛内容表: 当日情报完全由客户端抽取后上传, 服务端只当账本。
//   - 没有跨角色共享的当日情报 (官方 Redis hash 也是按 uid 一个字段, 语义一致)。
//   - 元宝扣款与角色档写入不是同一 SQL 事务; 幂等键 purchase(day, sequence, price)
//     保证响应丢失后的重试不会重复扣款。
//   - 官方把已购买行写入独立表; 本服放在角色档里, delete_bought_intelligence
//     同样是不可恢复删除, 但不会影响其它模块。
//
// # 审计修复补充 (G7-350 / MAP-09)
//
//   - 上传的 currency_type/price 不再直接采信：按官方客户端 qingbaomoban.lua
//     的 4 行模板表（1000..1003）校验并回填 daily.template_id/currency_type/price；
//     0 元、类型 0、未知类型、模板不匹配一律回「参数错误」。
//   - 当前官方模板只有碎银(type=1, 13500/46000)与银票(type=2, 20/22)；
//     购买时分别在角色档扣 money / yinpiao，元宝分支保留但无模板可达。
//     应答新增 data.balance（扣款后该币种余额）。
//   - 模板 4 行目前内嵌为常量（intelligence/assets 尚无 contentgen recipe）；
//     数值来自官方客户端表，待后续迁入 assets 并登记 manifest。
package intelligence
