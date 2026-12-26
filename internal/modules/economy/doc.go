// Package economy 承接 fz_api/items_currency.py 的货币/服务端物品子集。
//
// 领域边界:
//
//   - 服务端物品表就是角色档里的物品容器 (items/equips/ckitems/storage),
//     由 roledata.Service 读写; 不另建物品表状态文件。
//   - 角色级货币 (yinpiao/mingbi/...) 写在角色档的顶层字段, 与客户端
//     Role.currencyVersion 同源。
//   - 元宝 (wallet.AccountCurrency) 是账号级货币, 真源是 wallet.Ledger;
//     每次变更后把账本余额回写到角色档, 保证客户端存档里的元宝数同步。
//
// 与 fz_api/items_currency.py 的已知差异:
//
//   - 客户端内容表 (store/storeItem.lua、Items.lua、monetarymanagement.lua、
//     Role.lua 的货币名表) 不在服务端仓库里, 因此物品名/商品键别名
//     (canon/aliases) 没有实现 (itemId 原样使用), item limit 统一回
//     DefaultItemLimit (99), 货币 limitNumber 统一回 -1, 错误文案里只出现币种键。
//
//   - Python 的 serverItems 与 localItems 是 items_state.json 里的两份账。
//     这里把"服务端物品表"映射到角色档已有的物品容器, 不另存状态:
//     addItemCount 写角色档, getItemMap 读角色档全部物品堆。
//     代价是 refreshItemMapCache 无法像 Python 那样预置 count=0 的心神道具行,
//     因此只返回现有物品; 客户端查不到的道具按 0 处理。
//
//   - 元宝与角色档不在同一个事务里: 元宝先在钱包落账, 余额再回写角色档。
//     预检查会挡掉可预见的余额不足; 角色档写入失败时已成功的那笔元宝变动
//     不会回滚 (钱包仍是元宝真源)。
//
//   - Python 的 addItemCount 会把 accpoint/characterPoint 转发到拳脚模块。
//     拳脚模块还没有 Go 端口, 这两个 id 走普通物品账 (即与 Python 的
//     服务端物品表分支一致), 不伪造拳脚属性。
//
//   - add_currency_number 的 guajiTask 分支按白名单核算 prestige/yinpiao/
//     gongxiandian, 贡献点日上限与商城师门任务共用 _shop.devote 账,
//     掌门令生效时师门声望额外 +10% 并在应答 buff.shimenbuff1 回执。
//
//   - 派遣奖励去重窗口的键记在角色档的 _economyGrants 字段 (addType → unix 秒)。
//     该字段属于服务端账, 客户端不读; 与 Python 的 items_state.grantedAddTypes 等价。
//
//   - Python 对 addItemCount/count 缺失时兜底成 minditem1, 对 add_currency_number
//     的负数扣款失败仍回 errcode 0。这里按官方契约收紧: 缺 itemId/count 回
//     errcode 1; 扣款不足一律回 errcode 1。
//
// # 物品使用 / 兑换 / 背包 / 仓库 (11 个端点)
//
// 状态取舍:
//
//   - 背包/仓库/神兵上限档位、仓库存货、仓库入库幂等凭据、银票兑换幂等凭据
//     都存在角色档的 _economy 字段 (一个带类型的 JSON 对象, 由 econState 编码)。
//     仓库内容用 map[string]int64, 幂等凭据用 map[string]ack。
//   - 扩容档位表内嵌在 assets/*.json, 原样取自客户端
//     others/{bagUpgrade,wareHouseUpgrade,godweaponCarry,godweaponhold}.lua;
//     计价货币由表的 currency 字段决定 (背包/仓库=碎银, 神兵两档=元宝)。
//   - 心神回复道具的效果写 _fist.xsCurr (与拳脚模块同一份权威心神值),
//     上限仍由拳脚模块读取时按 maxMindUpgrade 表夹紧。
//   - 所有会改档的端点都在同一个 roledata.Update 里递增 dataVer;
//     只有 check_goods_valid / get_server_resource_count 是只读的。
//   - 元宝钱包流水与角色档在同一 SQLite 事务里提交
//     (roledata.InTransaction + wallet.*InTx): update_currency_by_type /
//     add_currency_number / add_currency_by_type / upgrade_user_bag /
//     exchange_yinpiao 任一角色档保存失败时钱包变动随事务回滚。
//   - addItemCount 传钱包已登记货币键 (skillUpItem/amartial/money 等) 时写
//     角色档货币字段 (元宝走钱包), 不再塞进 items 物品堆叠。
//   - update_currency_by_type 复刻官方 CommonController 的 _all_currency
//     白名单 (拒绝 zongheng) 与银票 addType/200 上限; add_currency_number 的
//     currency_info_config 事件表不在仓库, 仍按官方宽松口径接收 (缺口)。
//   - upgrade_user_bag 强制逐档升级 (level 必须等于 current+1), 不能跳档少扣。
//   - exchange_yinpiao 的 next_yuanbao 回下一次弹窗默认花费 (CurrencyCostYB),
//     票据兑换回 0, 不再把元宝余额当"下次花费"。
//
// 端点对照 (official = 官方 routes.php/Controller; local = 客户端直连的
// Python-only 扩展):
//
//	端点                               | 官方 Controller/method            | 实现的规则                                                                 | 测试                                      | 已知缺口
//	-----------------------------------|------------------------------------|----------------------------------------------------------------------------|-------------------------------------------|------------------------------------------
//	POST useItem                       | ItemController:useItem             | 校验 dataVer/codeVer; 只接受登记过效果的心神回复道具; 扣 count 件, 心神 +effect*count; dataVer+1 | TestUseItemEncrypted                      | 其它物品类型由客户端本地结算, 未登记即失败
//	GET use_shop_goods/{itemId}        | StoreController:usingGoods         | 只支持 guanfugongwen (改名卡): 扣 1 件, 角色名改为无名氏; 其它 id 回 illegal action | TestUseShopGoodsEncrypted                 | 未写 tbl_rename_log / isChangeName
//	GET use_shop_goods_2/{itemId}      | StoreController:usingGoods2        | 官方旧客户端别名, 复用 usingGoods 语义 | TestUseShopGoods2Encrypted | 回包附带 itemId/count/dataVer
//	POST check_goods_valid             | StoreController:checkGoodsValid    | 只读; data 为数组 [{itemId,number}]; 未登记 id 回 errcode -1                    | TestCheckGoodsValidEncrypted              | 限时特权读 _shop.privilege 到期时间, 生效中回 number=1, 过期回 0
//	POST get_server_resource_count     | CommonController:getServerResourceCount | 每条请求都回 {id,type,count}; type 5/10 读货币 (yuanbao 走钱包), 其余读物品 | TestServerResourceCountEncrypted          | 无
//	POST special_item_exchange         | DailyNewActivityController:specialItemExchange | 只接受客户端 mapConditionAndResult 表里的确定性配方 (tianjiling001/002); 整单原子扣材料/发目标; 单条≤9999 | TestSpecialItemExchangeEncrypted | 配方表只含客户端表里出现的 4 条, 其余兑换按官方「非法」失败
//	POST consume_special_props         | DailyNewActivityController:consumeSpecialProps | 礼盒→续卷确定性配方 (breakThroughItems); 扣 n 发 n; currencyVersion+1 | TestConsumeSpecialPropsEncrypted          | 只登记三个续卷礼盒
//	POST upgrade_user_bag              | UserController:UpgradeUserBag      | type 1/2/3/5 各自档位表; type 4 悬兵洞按 xuanbingdongLimit 仅 1 档 (bagcount=1000, 不扣费); 其它 type 回参数错误; 以存档格数反查当前档; 不高于当前只回信息; 碎银/元宝扣费 | TestUpgradeUserBagEncrypted               | 只写服务端档位, 不改客户端 weight 属性 (客户端升级后自行回写); 悬兵洞容量未单独落档
//	POST beput_ckitems                 | CkitemsController:beputCkitems     | 校验 ckname/ver/itemId/total; 仓库容量与藏衣阁单件限制; onlyid+nonce 幂等回放 | TestWarehouseFlowEncrypted, TestWarehouseCapacityEncrypted | 无商品键别名 (itemId 原样存取)
//	POST outgoing_ckitems              | CkitemsController:outgoingCkitems   | 校验 ckname/ver; 校验仓库存量后回角色物品账; 旧 ver 重放失败                 | TestWarehouseFlowEncrypted                | 同上
//	POST del_ckitems                   | CkitemsController:delCkitems        | 校验 ckname; 清空内容/详情/幂等凭据并推进 ver                                 | TestWarehouseFlowEncrypted                | 无
//	POST exchange_yinpiao              | HomelandController:exchangeYinpiao  | 元宝→银票 10:1 (number≤0 用弹窗默认, 单次≤100 万元宝); 票据兑换真扣票据; 带 nonce 幂等 | TestExchangeYinpiaoEncrypted | 票据兑换不校验票据来源 (只认 itemId 存量)
//
// Python-only 扩展说明: 以上 11 个端点都在官方 routes.php 里, 没有纯 Python
// 路由; 行为差异只在效果表/别名表这些内容数据上, 已逐条列在上面。
package economy
