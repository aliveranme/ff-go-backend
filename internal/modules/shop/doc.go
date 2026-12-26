// Package shop 承接 fz_api/shop_store.py 与 fz_api/map_shop.py 的商店子集。
//
// # 领域边界
//
// 商店域只负责"货架 + 价格 + 结算", 不自己另存货币/物品:
//   - 物品与角色级货币在角色档 (roledata.Service) 里, 与客户端存档同源;
//   - 元宝 (wallet.AccountCurrency) 的真源是钱包账本 (wallet.Ledger);
//   - 商店自己的账 (限购/库存/货架/待领取/储物箱/订单/收据) 写在角色档的
//     服务端私有字段 `_shop` 里, 客户端不读。
//
// 因此一次购买是**一次角色档写入**: 校验限购/库存 → 扣货币 → 发货 → 记收据
// 全部在 roledata.Update 内完成, 任意一步失败都不落盘。economy.Service 提供
// 货币/物品的只读视图与单币种入账 (活动积分、名士福利等)。
//
// # 幂等
//
// 客户端真实重发时带同一个交易号 (client_trans_id / trans_id / order_id),
// 服务端据此派生请求键: `<endpoint>|<account>|<user>|<交易号>`。命中收据直接
// 回放上次应答, 不重复扣款/发货; 元宝扣款另用 `<请求键>` 派生的钱包幂等键,
// 即使角色档写入失败后重试也不会二次扣钱。
//
// 没有交易号的接口 (get_mingbi_list 之后的单件购买、续卷、声望、面具材料等)
// 无法识别"客户端重发", 这是已知缺口: 这些接口按单次请求结算, 不做跨请求去重。
//
// # 内容层
//
// 模块内嵌商品、礼包和货架配置：
//
//	store.json          官方 GET /api/v5/get_store_list_4 真实应答 (39 件 / 4 个页签)
//	limit_package.json  官方 16 档限时礼包 (get_limit_package 原样结构)
//	privilege.json      官方江湖名士面板 (get_jhms_desc 原样结构)
//	catalog.json        商品目录: itemId → 名称/图标/档位/官方价/所属货架标签 (254 条)
//	sect_exchange.json  官方 exchangeStoreConfig (14 条, 货币兑货币)
//	merit_store.json    官方 meritStoreConfig (5 档) + 被引用货架组的 goodsShelfConfig 行
//	prestige_goods.json 官方 goodsShelfConfig 声望货架 (goodsshelf=0, 133 件残页)
//	storage_boxes.json  官方 familylist["储物箱"] (13 只箱子)
//
// # 已实现的官方路由
//
//	GET  /api/v5/get_store_list_2 | get_store_list_3 | get_store_list_4
//	GET  /api/v5/get_goods/{item_id}          POST /api/v5/get_goods_2/{item_id}
//	POST /api/v5/buy_goods_2[/{itemId}]       POST /api/v5/buy_goods_3[/{itemId}]
//	GET  /api/v5/get_limit_package/{itemId}   GET  /api/v5/get_applestore_list
//	GET  /api/v5/get_jhms_desc         POST /api/v5/get_jhms_reward
//	POST /api/v5/get_reward_2/{event_type}    POST /api/v5/check_fail_transaction_2/{event_type}
//	GET  /api/v5/get_buy_order_id             POST /api/v5/get_order_id/{type_id}
//	POST /api/v5/rollback_order_status/{type_id}
//	GET  /api/v5/black_market_store           POST /api/v5/buy_black_goods
//	POST /api/v5/get_mingbi_list              POST /api/v5/buy_mingbi_goods
//	GET  /api/v5/trader_store/{npc_id}        POST /api/v5/buy_trader_goods
//	POST /api/v5/del_buy_npc_time             POST /api/v5/buy_npc_goods
//	GET  /api/v5/get_npc_store_list/{npc_id}  POST /api/v5/get_merchant_store_list
//	POST /api/v5/buy_merchant_goods
//	POST /api/v5/get_prestige_goods           POST /api/v5/buy_prestige_goods
//	POST /api/v5/matters_shop_info            POST /api/v5/buy_matters
//	POST /api/v5/get_devote_list              POST /api/v5/get_devote_list_by_yuanbao
//	GET  /api/v5/get_devote_point             POST /api/v5/add_devote_point
//	POST /api/v5/update_menpai_gongxiangdian
//	GET /api/v5/chuancheng_devote               (测试路由, 生产需 uuid 含 fzjhtest)
//	GET /api/v5/clear_canben_list              (测试路由, 生产需 uuid 含 fzjhtest)
//	GET /api/v5/clear_devote_point             (测试路由, 生产需 uuid 含 fzjhtest)
//	POST /api/v5/get_sect_merit_store         POST /api/v5/buy_merit_goods
//	POST /api/v5/get_merit_goods
//	POST /api/v5/get_sect_exchangeStore       POST /api/v5/buy_sect_exchangeGoods
//	GET  /api/v5/get_storage_box/{npc_id}     POST /api/v5/buy_storage_box
//	POST /api/v5/get_ckitems_list
//	GET  /api/v5/get_mask_list         POST /api/v5/refresh_mask_list | buy_mask_piece | buy_mask_piece_2
//	GET  /api/v5/get_npc_list                 GET /api/v5/add_npc_record/{npc_id}
//	GET  /api/v5/get_history_weapon           POST /api/v5/throw_weapon/{type}[/{index}]
//	POST /api/v5/add_currency
//
// # 路由归属与剩余缺口
//
// 以下联动路由已由相邻模块实现，不由本包注册：
//
//	add_land_gift / check_can_play_boat / get_equinox_times /
//	remove_equinox_point / exam / get_dream_reward_skill / get_seventh_reward /
//	get_spend_info / remove_config_point / update_daily_point /
//	update_user_prestige / extension_room / refresh_fuben_by_yuanbao -> mapshop
//	check_pay_sign -> account/payments（单机目录短路或官方失败）
//
// 仍缺少：
//
//	buy_huashan_goods      隐居地/铸剑谷批量购买, 货架来自 mapRole 的 saleList, 无内容快照
//
// 另外两个官方商店路由属于别的域, 本模块不注册:
//
//	GET /api/v5/get_store_list_* 之外的 StoreController 路由 (use_shop_goods 等) 未在
//	fz_api 的两个文件里出现; ShopController 的摆摊/玩家商店 (get_shop_info /
//	shop_exchange_goods / clear_my_shop_record) 依赖 social 域。
//
// # 已知差异
//
//   - 官方 NPC 货架轮换在 storeConfig.goodsshelf + goodsShelfConfig 里, 没有随包快照。
//     NPC/游商/黑市/冥币/声望/续卷/贡献点货架改为按商品标签 *确定性抽签*
//     (FNV-1a 种子 = 作用域|游戏日, 同一角色同一天永远同一批, 重启不变)。
//   - 价格口径与 Python 一致: 官方货架价优先; 没有官方价时按档位推算
//     (黑市/游商/声望 = 价×2 或 100×档位, 功绩 100×档位, 门派 60×档位, 续卷 120×档位)。
//   - 限时礼包按 `limit_num` 做账号级限购, 一次发放礼包 list 的全部内容;
//     list 里每件的可选加价 (price) 不建模。
//   - get_applestore_list 在单机模式显示本机免费商品目录。其他部署返回关闭状态。
//   - get_jhms_desc 的 canBuy 固定 false (本服不走应用商店内购), 到期时间取本角色账。
//   - del_buy_npc_time 的碎银由客户端本地扣减 (官方 addChapmanItemCount 语义),
//     服务端只校验货架并发货, 不重复扣钱。
//   - 功绩商店的货架档优先读师门建设天宝斋 (building 109) 等级 ->
//     sectBuildEffect 的 shop 100..104, 再回落 `_shop.merit.tier`, 缺省最高档。
//   - 仓库列表 (get_ckitems_list) 与 beput_ckitems/outgoing_ckitems/del_ckitems
//     统一读 economy 的 `_economy.warehouse`; 不再读角色档里客户端上传的
//     ckitems 容器 (homeland 的 get_ckitems_list_by_uid 仍读 `_homeland.storage`,
//     待家园域收敛)。
//   - 货币类货品 (钱包注册表里的 money/amartial/skillUpItemNN 等) 购买后写
//     角色档货币字段; 自创/改良道具 (catalog itype=12) 写 `_misc.prop`;
//     不再塞进背包堆叠。
//   - 一次购买的角色档状态与元宝钱包流水在同一 SQLite 事务
//     (roledata.InTransaction + wallet.*InTx) 内提交与回滚。
//   - 续卷商店只上架 skillUpItemNN (breakThroughItems 交集), 买后扣当日库存;
//     官方 skill_upgrade_matters_shop 权重/价格/刷新档位配置不在仓库, 仍按
//     目录推导价与免费刷新 3 次 (缺口)。
//   - 黑市购买校验当日货架与官方 number==1, 按服务端价扣元宝。
//   - 新式商人按 shownums + weight 确定性抽取展示子集 (基于重置周期 seed),
//     售罄只隐藏不改变上期集合; 多组货架轮换/刷新费/召回仍只取第一组 (缺口)。
//   - 功绩商店档位优先读师门建设天宝斋 (building 109) 等级 -> shop 100..104,
//     再回落 `_shop.merit.tier`; 刷新拒绝已购未领并保留周购买次数; 领取只回
//     goods 由客户端本地入包 (不再服务端重复 Grants)。
//   - 贡献点商人 get_devote_list_by_yuanbao 复刻官方 50×(次数+1) 与名士每日
//     首次免费 (需 order_id 幂等); 默认 menpai 取角色当前门派。
//   - 声望商人 shengwang 读角色档 prestige (social 写钱包的口径仍待统一)。
//   - throw_weapon 按官方校验 type/index∈1..3 且 type=1 土堆仅限一把；
//     get_history_weapon 返回本角色全部记录 (埋藏 type=0 显示土堆，弃/销毁
//     type=1 显示剑冢)，官方只回 type=1 的单条埋藏记录。
package shop
