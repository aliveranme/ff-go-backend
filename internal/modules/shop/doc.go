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
// 官方真源是客户端 Lua 表与服务端 game-data。本仓库运行时不读 main-reverse,
// 构建期把需要的最小切片固化成 assets/*.json 并经 go:embed 打进二进制:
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
//	POST /api/v5/chuancheng_devote               (测试路由, 生产需 uuid 含 fzjhtest)
//	POST /api/v5/clear_canben_list              (测试路由, 生产需 uuid 含 fzjhtest)
//	POST /api/v5/clear_devote_point             (测试路由, 生产需 uuid 含 fzjhtest)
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
// # 未实现的路由与原因
//
//	map_shop 的活动/玩法类接口需要未移植的域, 一律不注册 (官方 fallback 回 errcode 1):
//	  buy_huashan_goods      隐居地/铸剑谷批量购买, 货架来自 mapRole 的 saleList, 无内容快照
//	  add_land_gift          新春家园礼品, 依赖 homeland
//	  check_can_play_boat    龙舟活动, 依赖 activities
//	  get_equinox_times / remove_equinox_point  节日活动积分, 依赖 activities
//	  check_whether_exam / get_exam_point / upload_exam_point  科举, 依赖 exam
//	  get_dream_reward_skill 梦境武学, 依赖 dreamworld
//	  get_seventh_reward     七夕/七日应缘, 依赖 social/activities
//	  get_spend_info         累充档位, 依赖 activities
//	  remove_config_point / update_daily_point / update_user_prestige
//	                         经脉/日常行动点/声望榜, 依赖 misc_systems 与排行榜
//	  extension_room         家园扩建, 依赖 homeland
//	  refresh_fuben_by_yuanbao 副本重置次数, 依赖 fuben/activities
//	  check_pay_sign         应用商店内购校验, 本服没有支付渠道 (不伪造支付成功)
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
//   - get_applestore_list 没有充值商品快照, 也没有支付渠道, 按官方"商店已关闭"
//     结构回 (store_status=CLOSED), 不伪造商品与支付成功。
//   - get_jhms_desc 的 canBuy 固定 false (本服不走应用商店内购), 到期时间取本角色账。
//   - del_buy_npc_time 的碎银由客户端本地扣减 (官方 addChapmanItemCount 语义),
//     服务端只校验货架并发货, 不重复扣钱。
//   - 功绩商店的货架档取角色档 `_shop.merit.tier`, 缺省最高档 (104);
//     师门建设等级 (teacherbuild 领域) 尚未移植。
//   - 副本/藏衣阁仓库只投影角色档已有的 ckitems 容器, 不另存一份。
package shop
