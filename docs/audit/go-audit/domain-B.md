# Domain B 审查结果（商店/商人/经济/钱包/物品/邮件/支付/回收）

- 来源：`docs/audit/go-audit/domain-B.json`（217 条；已按协调消息重新读取最新 JSON 的 id/问题对应关系覆盖全部 id）
- 审查对象：`internal/modules/{shop,economy,wallet,miscextra,contentfill,mapshop,mailbox,payments,recycle,roledata,account,saves,gm,miscsystems,activity,homeland,inheritskin,dailymisc,social,shenbing,archive,meridian,diagnostics,savetransfer}` 与 `template/src`/`tools/contentgen`/资产快照对照（只读审查，未修改代码）
- 结论口径：`已对齐`、`存在缺陷`（标 P0/P1/P2）、`不适用`、`无法确认`
- 优先级：P0=经济/扣款/发奖/越权/丢档；P1=玩法规则/货架数据偏差；P2=边界
- 方法：基于仓库当前源码与内嵌资产做静态审查（未运行服务端复现）；磁盘最新 `domain-B.json` 为 217 条，无 G7-521/G7-522。

## 统计

- 总条目：**217**
- 已对齐：**90**
- 存在缺陷：**107**（P0 **16** / P1 **67** / P2 **24**）
- 不适用：**17**
- 无法确认：**3**

## 逐项审查表

| 编号 | 模块 | 结论 | Go 证据 | 说明与建议 |
| --- | --- | --- | --- | --- |
| G0-37 | 经济/价格 | 存在缺陷 P2 | `internal/modules/shop/handlers_store.go:455-524,618-620` | 服务端忽略客户端 `mark`（未采信），但未实现符惠印/符灵印折扣与免单资格重算；`get_goods*`/`buy_goods_3` 恒按全集原价。建议按角色存档重算 isDiscount/isFreeSingle。 |
| G0-38 | 经济/价格 | 已对齐 | `internal/modules/shop/handlers_store.go:228-239,532-686`; `shop/service.go:132-243`; `shop/request.go:168-175` | 单价由服务端 `mallPrice` 重算、quantity 解析并夹 999、`client_trans_id` 收据回放；无交易号时无跨请求去重（已知边界）。 |
| G0-39 | 经济/价格 | 已对齐 | `internal/modules/shop/handlers_market.go:159-184` | 不采信上行 price/priceUnit，黑市按服务端 `priceOf` 扣元宝；价格算法偏差见 G7-140。 |
| G0-40 | 经济/价格 | 存在缺陷 P1 | `internal/modules/shenbing/service.go:404-450`; `shenbing/module.go:36` | `remove_yuanbao/<num>/<trans_id>` 金额仍取自 URL 路径（仅校验 >0），未按神兵加工/重铸等业务价重算，可低价调用；`test_wish` 仅为清理类型。 |
| G0-43 | 商城 | 已对齐 | `internal/modules/shop/handlers_store.go:26-104`; `shop/content.go:200-234`; `shop/assets/store.json` | 直接读官方 `get_store_list_4` 四页签 18/11/6/4 原样下发，不按客户端价目表造货架。 |
| G0-45 | 商城/特权 | 已对齐 | `internal/modules/shop/handlers_store.go:515-523,619-645,1055-1059`; `economy/useitems.go:113-141` | 特权商品不塞背包，购买写 `_shop.privilege` 到期；`check_goods_valid` 按到期返回 number=1/0。 |
| G0-46 | 商城/特权 | 无法确认 | `internal/modules/shop/handlers_store.go:619-645,1055-1059`; `economy/service.go:367-395` | 到期与掌门令 +10% 已在挂机结算实现；游字令 +10%、经验/潜能 +25%（日上限 2500）未在服务端计算，需确认客户端是否仅凭 check_goods_valid 本地生效，缺 dsc1 效果实现证据。 |
| G0-47 | 邮件 | 已对齐 | `internal/modules/mailbox/service.go:486-566,568-607` | 货币 `new_currencys` 服务端真发（元宝走幂等键）；服务端也入账 loc_items/loc_attrs，而客户端 `MailBoxModel:receiveReward` 还会本地 `addItemCount/addAttr`。因 `items` 不在 serverOwnedFields，上传后按客户端计数值收敛，当前不构成稳定双发，但属双端重叠；建议按官方仅服务端发货币。 |
| G0-48 | 支付 | 存在缺陷 P0 | `internal/modules/account/handler_extra.go:477-553`; `miscextra/local_recharge.go:155-186,234-287` | 本地短路当场发元宝/30 天特权；仅当客户端带 order_id 时才幂等，客户端契约（key、activity_id）不带时每次点击重复发放，无每日/每商品上限。 |
| G0-49 | 支付/回归 | 存在缺陷 P2 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89`; `platform/protocol/session.go:213-214` | update_order_state/get_wx_order_info/get_game_product_info 已注册，但 `v1/createOrder`、`v1/queryOrder` 仍无路由。 |
| G0-50 | 支付/回归 | 已对齐 | `internal/modules/payments/module.go:154-166` | `/api/service_ios/update_order_state` 与 `/api/service/update_order_state` 均已实现并回 errcode 0。 |
| G0-54 | 商城/商品 | 存在缺陷 P1 | `internal/modules/shop/handlers_store.go:490-493`; `shop/extensions/catalog.json` | 目录无神兵加工/改名/快速结束/江湖狂欢四件 `SERVICE_GOODS`，`get_goods_2` 回商品不存在。 |
| G0-55 | 商城/商品 | 存在缺陷 P1 | `internal/modules/shop/handlers_store.go:490-493`; `shop/extensions/catalog.json`; `shenbing/doc.go` | 无 `shenbingchongzhu1..21` REMAKE_GOODS，重铸付费商品无法查询/购买。 |
| G0-56 | 商城/商品 | 存在缺陷 P1 | `internal/modules/shop/extensions/catalog.json`; `shop/handlers_store.go:490-493` | 目录无拜访商人 `bf*` 商品，`get_goods_2` 回落 ErrUnknownItem。 |
| G0-57 | 商城/经济 | 不适用 | `internal/modules/saves/document.go:126-176`; `shop/extensions/catalog.json` | Go 无客户端钱包对账冲突逻辑，且 bf* 商品本身缺失（G0-56），不存在“只增对账退回碎银”路径。 |
| G0-58 | 商城/限购 | 已对齐 | `internal/modules/shop/handlers_store.go:651-686,1061-1065` | 0 价一次性礼包 `giftOnceGoods` 校验 used 与持有、限 quantity=1，收据幂等。 |
| G0-59 | 商城/扩容 | 已对齐 | `internal/modules/economy/extensions.go:1-60`; `economy/content.go:152-230`; `economy/extensions/*.json` | 1031–1094 档（185–500 格，每档 5M 碎银）合并可选；`spaceToLevel` 容错反查。 |
| G0-60 | 商城/扩展 | 存在缺陷 P1 | `internal/modules/shop/doc.go:82-85`; `mapshop/doc.go:135-136`; `shop/handlers_market.go:287-337` | 无隐居地五类货架/huashanCatalog 资产与 `buy_huashan_goods`，相关 NPC 走随机 traderSpec 池。 |
| G0-61 | 商城/扩展 | 存在缺陷 P1 | `internal/modules/shop/doc.go:84`; `shop/handlers_market.go:287-337` | 无铁匠程百炼寒髓/燃料货架资产与结算。 |
| G0-62 | 商城/扩展 | 存在缺陷 P1 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136` | 无 fb18 干将/莫邪 saleList 与货架，隐居地打开为空或随机货。 |
| G0-63 | 商人 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,467-511`; `shop/merchant_handlers.go:241-283` | 无 mapRole saleList 解析；仅新式 merchant 用官方货架，旧 NPC 路由仍哈希抽池覆盖，saleList 优先级未实现。 |
| G0-64 | 商人 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:314-328,484-499`; `shop/merchant_handlers.go:50-60` | 旧 NPC 货架 priceUnit/unit 硬写 yuanbao，未取 displaycurrency；新式 merchant 仅 display_currency 列表。 |
| G0-65 | 商人 | 不适用 | `internal/modules/shop/handlers_market.go:467-511` | Go 未解析 mapRole NPC 名称表，不存在路径拼接错误；缺 npcName 见 G5-72。 |
| G0-66 | 商人 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,467-511`; `shop/merchant_handlers.go:241-283` | 新式商人读官方货架，但旧式/门派/家具等无货单 NPC 统一走 tagTrader 随机池（24 件），未按身份收敛。 |
| G0-67 | 商人/经济 | 存在缺陷 P1 | `internal/modules/shop/assets/merchant_config.json`; `shop/handlers_market.go:287-337` | 配置无城市家具商；门派残页货架未接旧 NPC 路由；银票消费口仅家园/储物箱。 |
| G0-68 | 商人/客户端 | 存在缺陷 P1 | `internal/modules/shop/merchant_handlers.go:48-69,241-283` | 未按 shownums 限条，16 个商人单店可下发 26–75 行（含 66/75）；字段未含 discount 等，存在客户端渲染风险。 |
| G0-69 | 商人/经济 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:393-447` | `buy_npc_goods` 已真扣但固定元宝+priceOf 派生价，未按官方货架行 price/priceUnit 扣款，货架为随机池。 |
| G0-70 | 商人/家园 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,393-447`; `shop/merchant_handlers.go:241-283` | 同一 NPC 仍有两套：new merchant 官方货架 vs buy_npc_goods/trader_store 随机池，未统一数据源。 |
| G0-71 | 商人 | 存在缺陷 P2 | `internal/modules/shop/content.go:448-474`; `shop/handlers_market.go:100-108,316-329` | 无 priceSrc 字段，旧货车/黑市/冥币等派生价未标注 official/derived，也未固化白名单。 |
| G0-72 | 商人 | 存在缺陷 P2 | `internal/modules/shop/content.go:448-474` | 有官方 price 时优先，但无官方价按 100×档位、黑市/游商×2 推算，且行内无 priceSrc 标注。 |
| G0-76 | 家园/经济 | 存在缺陷 P1 | `internal/modules/festival/handlers_login.go:721-727`; `festival/state.go:139`; `miscsystems/mask.go:29,65,82`; `shop/assets/merchant_goods.json` | spcl 仍双账（festival `_festivalState.sachet.spcl` vs economy/miscsystems 角色档 spcl）；老农无货架、种子/绿肥不在 merchant_goods，种子买不到。 |
| G0-106 | 隐居地/背包 | 已对齐 | `internal/modules/roledata/items.go:197-260` | AddItem 只写单一目标容器（已有堆叠原位累加，新堆叠进 items/药囊/冶炼箱），不会同时写普通背包与书箱/装饰箱；无 huashan 快照写回。 |
| G0-110 | 背包/升级 | 存在缺陷 P0 | `internal/modules/economy/bagupgrade.go:33-130`; `economy/state.go:140-174` | 档位反查取 max(存档格数,state) 不降级，但只校验 level>current 未强制 cur+1：请求 1094 只扣 5M 即可从 30 格跳到 500 格，绕过逐档费用。 |
| G0-111 | 背包/客户端 | 已对齐 | `internal/modules/economy/handlers_extra.go:215-245`; `economy/handler.go:267-269` | 服务端按角色档/钱包判定余额，不足回 errcode 1「货币不足」。 |
| G0-112 | 经济/钱包 | 存在缺陷 P1 | `internal/modules/saves/document.go:126-176`; `gm/service.go:93-165`; `economy/service.go:197-219` | 无客户端存档↔钱包对账/投影；GM test_currency 只写钱包角色桶，与角色档货币双读双写分裂（详见 G0-152）。 |
| G0-113 | 登录/背包 | 存在缺陷 P2 | `internal/modules/account/login_payload.go:59-91`; `economy/state.go:142-162` | 登录响应未下发 bag_level/warehouse_level（服务端可反查但未注入），重登可能显示错档。 |
| G0-137 | GM/货币 | 已对齐 | `internal/modules/gm/handlers_currency.go:18-58`; `gm/service.go:134-165,208-218` | test_currency 支持 add/remove/set，未知币种回 errcode 1，返回 balance/currencyVersion；非元宝账本分裂见 G1-87。 |
| G0-152 | 经济/钱包 | 存在缺陷 P0 | `internal/modules/economy/service.go:197-219,483-579`; `contentfill/service.go:177-226`; `social/teacher.go:117-124`; `miscextra/service.go:91-135`; `gm/service.go:93-165`; `shop/service.go:158-195` | 钱包账本未成为唯一真源：角色档与 wallet 角色桶并行，gongxiandian/sgbpoint/donate/renown/prestige/gbpoint/bmaterials/spcl 跨模块读写不一致，A 模块到账 B 模块看不到。 |
| G0-153 | 经济/钱包 | 已对齐 | `internal/modules/wallet/currencies.go:10-36`; `economy/currency.go:14-45` | 注册 29 种官方币与活动/私服币（含 amartial/bmartial/molizhu/zhounianqin_jf/zjjifen/spcl），未知币种拒绝并做别名归一。 |
| G0-154 | 经济/钱包 | 已对齐 | `internal/modules/wallet/ledger.go:167-218` | ImportLegacy 以稳定幂等键导入、未知/负值报错；无 JSON 迁移静默回退（启动路径未调用，需按需接入）。 |
| G1-14 | 支付/经济 | 存在缺陷 P2 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89` | 4 条支付缺口：update_order_state/get_wx_order_info/get_game_product_info 已非 404，但 v1/createOrder、v1/queryOrder 仍无路由。 |
| G1-42 | 师门/商店 | 已对齐 | `internal/modules/shop/devote_official.go:136-187`; `shop/handlers_market.go:819-845` | 官方固定货架刷新清 sold 并落盘；非官方兜底 rotate 用 state.nextSeq 持久化换货，已购/售出分离。 |
| G1-47 | 物品/书箱 | 不适用 | `internal/modules/roledata/items.go:159-260`; `economy/handler.go:72-102` | 客户端梦境副本引用问题；服务端 addItemCount(-n) 只作用当前角色档，无法感知副本克隆。 |
| G1-68 | 家园/经济 | 存在缺陷 P1 | `internal/modules/homeland/furniture.go:1294-1320`; `homeland/content.go:460-482` | upload_map_extra 仍采信客户端 point（可传 0）扣银票，未按 home.json Door.Cost/Couplet.Cost 表价重算，可 0 价改造大门/对联。 |
| G1-76 | 储物/经济 | 已对齐 | `internal/modules/shop/handlers_vault.go:19-85,102-147` | 持有列表落 `_shop.boxes`（空初始化），applyCkLimit 按 base+箱子容量只增不减，重登一致。 |
| G1-77 | 储物/经济 | 已对齐 | `internal/modules/shop/handlers_vault.go:150-246` | 新 id 取现有 max+1、仅允许同/更大容量、最多 6 只，同一 Update 校验扣银票后写列表/ckLimit。 |
| G1-80 | 家园/商店 | 不适用 | `internal/modules/shop/assets/merchant_config.json`; `shop/extensions/catalog.json` | Go 未生成城市家具商/家具货架，固定设施不在任何货架池；家具商整体缺失见 G0-67/G7-137。 |
| G1-83 | 储物/经济 | 已对齐 | `internal/modules/shop/handlers_vault.go:62-65,124-146` | 按当前决策容量线性定价、无卖出接口，界面读 storage/ck_limit，doc 已标注。 |
| G1-84 | 背包/经济 | 已对齐 | `internal/modules/economy/state.go:140-162`; `economy/bagupgrade.go:54-70` | 以 weight/baseCkLimit/bagShenBingNumLimit/shenBingNumLimit 反查档位并取 max(文档,state) 防降级（跨档少扣见 G0-110）。 |
| G1-85 | 背包/经济 | 已对齐 | `internal/modules/economy/content.go:178-206`; `economy/bagupgrade.go:152-178` | type 1/2/3/5 各有独立表/币种/state 键；type 4 悬兵洞单独 1 档不扣费。 |
| G1-86 | 隐脉/经济 | 已对齐 | `internal/modules/meridian/service.go:87-124,403-499`; `gm/handlers_sect.go:112-136` | 养真丹统一走 economy 物品账（ygpill）：加速先扣真账本、失败退款；GM 写同一物品账，无旧镜像读取。 |
| G1-87 | GM/经济 | 存在缺陷 P0 | `internal/modules/gm/handlers_currency.go:18-58`; `gm/service.go:93-165`; `economy/service.go:197-219`; `shop/service.go:158-195` | test_currency 已支持 set/add 并即时写钱包角色桶/返回余额，但 shop/economy 读角色档，GM 给 money/yinpiao/gongxiandian 等加钱商店/家园不可见。 |
| G1-88 | 经济/协议 | 存在缺陷 P0 | `internal/modules/saves/document.go:126-176`; `shop/service.go:158-195`; `homeland/land.go:379-389` | 无上传/下发对账，`serverOwnedFields` 未含 yinpiao/money/meiyu/zongheng/spcl 等；服务端在角色档扣除的货币可被客户端旧档上传冲回。 |
| G1-89 | 商店/客户端 | 已对齐 | `internal/modules/economy/handlers_extra.go:215-245`; `economy/handler.go:267-269` | 升级不足返回明确 errcode 1「货币不足」，由服务端判定。 |
| G1-90 | 拳脚/经济 | 已对齐 | `internal/modules/fist/state.go:30-50`; `fist/service.go:415-440`; `activity/rewards.go:233-269` | 拳脚/练功合并为单一 `_fist` 账；GM、奖励、activity 写同一 state 键。 |
| G1-94 | 商店/商品 | 存在缺陷 P1 | `internal/modules/shop/extensions/catalog.json`; `shop/handlers_store.go:490-493` | SERVICE_GOODS 未注册，服务型商品 get_goods_2/buy_goods_3 不支持。 |
| G1-95 | 商店/商品 | 存在缺陷 P1 | `internal/modules/shop/extensions/catalog.json`; `shop/handlers_store.go:490-493` | bf* 拜访商品未注册、无元宝支付路径。 |
| G1-96 | 商店/经济 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:314-328,484-499`; `shop/merchant_handlers.go:50-60` | 旧 saleList/NPC 路径未实现且 priceUnit 硬写元宝；新式商店仅 display_currency 列表，未统一。 |
| G1-97 | 商店/内容 | 不适用 | `internal/modules/shop/handlers_market.go:467-511` | Go 未实现 mapRole 名称解析路径，不存在拼错目录；npcName 缺失见 G5-72。 |
| G1-98 | 商店/内容 | 存在缺陷 P1 | `internal/modules/shop/assets/merchant_config.json`; `shop/handlers_market.go:467-511` | 城市家具商/身份货架未接旧 NPC 商店；仅新式 merchant 与 devote 使用官方残页货架。 |
| G1-99 | 商店/经济 | 已对齐 | `internal/modules/shop/handlers_market.go:393-447` | buy_npc_goods 服务端真扣款并拒绝余额不足；扣款币种/价格派生偏差见 G0-69/G5-60。 |
| G1-100 | 商店/经济 | 存在缺陷 P1 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136` | 无铸剑谷批量购买 `buy_huashan_goods`/干将莫邪货架，批量购买未实现。 |
| G1-111 | 神兵/背包 | 存在缺陷 P2 | `internal/modules/economy/service.go:155-181`; `roledata/items.go:40-112` | 发物品/一键神兵不校验背包与神兵格数上限，满包仍 AddItem 溢出（全服务端无容量校验）。 |
| G1-117 | 书箱/物品 | 已对齐 | `internal/modules/economy/handler.go:72-102`; `economy/service.go:155-196`; `roledata/items.go:159-260` | addItemCount 负值走 SpendItem 扣规范容器（含 literaryBox 等），不足拒绝；关键页保护/回收仍待决策。 |
| G2-33 | 背包/家园 | 存在缺陷 P0 | `internal/modules/economy/warehouse.go:55-225`; `shop/handlers_vault.go:270-337`; `homeland/furniture.go:1328-1364`; `roledata/items.go:195` | 仓库三本账：`_economy.warehouse`（beput/outgoing）、`get_ckitems_list` 读角色档 ckitems、`get_ckitems_list_by_uid` 读 `_homeland.storage`，互不同步，入库后列表为空。 |
| G2-35 | 挂机/钱包 | 存在缺陷 P2 | `internal/modules/saves/document.go:126-176`; `roledata/document.go:119-155` | 客户端上传的小数 money 原样保留，role.Currency 对非整数返回 0，商店/家园显示碎银为 0；未 floor/归一。 |
| G2-36 | 钱包 | 存在缺陷 P2 | `internal/modules/roledata/currency.go:10-64`; `saves/document.go:126-176` | 上传的负数角色币值不归零也不拒绝，余额可为负；无钱包对账 409，但显示/判定异常。 |
| G2-37 | 钱包 | 已对齐 | `internal/modules/saves/document.go:162-176`; `roledata/document.go:72-81,119-155` | 无客户端钱包对账锁号；字符串/布尔/坏形状币值不会 409，读侧按 0；未做清洗。 |
| G2-38 | 钱包 | 已对齐 | `internal/modules/account/handler_extra.go:29-58`; `economy/service.go:197-219` | 元宝真源为钱包，get_yuanbao 不做客户端回写对账；角色档 yuanbao 非权威，无 walletSequence/409。 |
| G2-39 | GM/钱包 | 已对齐 | `internal/modules/gm/handlers_currency.go:47-58`; `festival/handlers_user.go:105-113`; `account/handler_extra.go:29-41` | GM 返回 num/balance/currencyVersion 权威余额；用户信息/取元宝均投影钱包余额。 |
| G2-40 | 商店/钱包 | 存在缺陷 P1 | `internal/modules/shop/service.go:158-195`; `saves/document.go:129-176`; `economy/service.go:483-579` | 商店扣角色币种无 ref 流水，yinpiao/money 不在 serverOwnedFields，客户端回写/旧档可冲回扣款；无对账窗口。 |
| G2-41 | 家园/钱包 | 不适用 | `internal/modules/economy/service.go:197-219`; `shop/service.go:328-334` | Go 无角色钱包桶 v2 迁移/首次播种；商店直接读角色档余额，不存在 before_money=0 桶播种问题。 |
| G2-50 | 钱包 | 已对齐 | `internal/modules/economy/exchange.go:263-333` | 票据分支校验持有并 SpendItem 扣 1 张、nonce 幂等；无票据不能增发。 |
| G2-56 | 家园/经济 | 已对齐 | `internal/modules/homeland/person.go:933-1118`; `homeland/service.go:159-185`; `homeland/person.go:825-830` | 元宝在事务内先扣失败回滚；掷骰（仆人）在扣银票前；门客沧浪帖在 save_employee_list 时扣；失败无扣费。 |
| G2-57 | 商店 | 已对齐 | `internal/modules/shop/service.go:132-243`; `shop/handlers_market.go:1135-1258` | 服务端目录重算价，整单预校验后一次 Update 落账，失败不改物品/钱；贡献商人卖价服务端计算。 |
| G2-58 | 商店 | 已对齐 | `internal/modules/shop/handlers_store.go:216-245,352-376`; `shop/request.go:168-175`; `shop/state.go:104-148` | buy_goods_3/批量/额外数量收据幂等；check_fail_transaction_2 对 done/ordered 回 errcode 0。 |
| G2-59 | 商店 | 已对齐 | `internal/modules/shop/handlers_sect.go:296-451` | 买卖前 Prepare 校验 shelf/stock/limit 再扣功绩并记 purchased；领奖按 purchased 核销（双发/清空风险见 G4-69/G7-296/G7-377）。 |
| G2-62 | 钱包 | 已对齐 | `internal/modules/economy/exchange.go:173-260,365-372` | 先校验元宝、Debit 成功才加银票；角色更新失败 refundYuanbao；银票入账失败也退回。 |
| G2-65 | 邮件 | 已对齐 | `internal/modules/mailbox/service.go:299-357,461-494` | Claim/ClaimAll 走 role 锁、_mailboxClaims 幂等标记与元宝幂等键；已领回空附件。 |
| G2-66 | 家园/经济 | 已对齐 | `internal/modules/homeland/furniture.go:801-900` | 按官方扣银票/元宝并发薪，余额不足拒绝，同一 Update 原子；与 Python 展示制决策不同，需产品确认。 |
| G2-67 | 钱包/经济 | 不适用 | `internal/modules/wallet/currencies.go:10-36`; `dailymisc/handlers_misc.go:90-116` | gold 未纳入钱包，直接写角色档；无下载钱包投影清零风险；仍为客户端本地账。 |
| G2-101 | 自创/商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_store.go:651-686`; `dailymisc/handlers_debug.go:95-110`; `inheritskin/state.go:174-190`; `inheritskin/props.go:101-151` | 商城买创作卷轴进 items 而非 _misc.prop；dailymisc add_prop 写 `_dailyMiscState.prop` 与 inheritskin 读 `_misc.prop` 两本账；use_improve_prop 不回 zhaos/不实现品质词缀效果。 |
| G2-107 | 自创/商店 | 已对齐 | `internal/modules/shop/handlers_store.go:228-239,557-580` | buy_goods_3 读取 quantity/number/num/count 并夹 999，按 quantity 扣费/发货。 |
| G2-138 | 师门/交易 | 已对齐 | `internal/modules/shop/handlers_market.go:954-1004,1038-1046` | 支持 point 对象解析 record_id/point，单次上限 1200，返回 special_time/record_id；JSON 字符串形式未解析（P2 边界）。 |
| G2-139 | 师门/交易 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:819-845`; `shop/devote_official.go:136-149` | 官方分支刷新只清 sold 落盘（固定货架符合 G6-35），但 get_devote_list_by_yuanbao 不扣刷新价、不限次；默认 menpai 空时固定 youxia 而非角色门派。 |
| G2-140 | 师门/交易 | 已对齐 | `internal/modules/shop/devote_official.go:136-187`; `shop/handlers_market.go:857-901` | 门派商人只下发官方残页行，行带 type=秘籍残页，购买按 itemId 标 sold 防重买。 |
| G2-141 | 师门/交易 | 不适用 | `internal/modules/shop/devote_official.go` | Go 实现不产生 zhaoShuXiang 错位；旧 Python 档导入需独立迁移脚本，当前无迁移工具。 |
| G2-170 | 支付 | 存在缺陷 P2 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89`; `platform/protocol/session.go:213-214` | 3/5 接口已有明确失败/成功，v1/createOrder、v1/queryOrder 仍无路由；未隐藏充值入口（单机产品决策待定）。 |
| G2-178 | 经脉/商店 | 不适用 | `internal/modules/meridian/doc.go:50-62`; `meridian/service.go:509-560` | Go 无 testpill_break100 批量写所有存档路径；经脉进度只写当前角色档。 |
| G2-180 | 商店/特权 | 存在缺陷 P1 | `internal/modules/shop/service.go:24-25,132-234`; `shop/handlers_store.go:619-645` | 元宝在角色档 Update 内先 Debit 钱包，随后存档提交失败不回滚（无 key 时丢元宝、权益未生效）；Prepare 先写权益但失败随 Update 丢弃。 |
| G2-181 | 隐居地/商店 | 已对齐 | `internal/modules/shop/merchant_handlers.go:257-261`; `shop/handlers_market.go:309-313,480-483` | 货架下发前跳过 catalog/merchant_goods 无法解析的货品，不输出不可解析 itemId。 |
| G2-182 | 隐居地/商店 | 存在缺陷 P1 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136`; `shop/handlers_market.go:287-337` | 无隐居地 9 商人货架资产/拆分映射，相关入口走随机池，货架为空/错误。 |
| G2-183 | 存档/背包 | 已对齐 | `internal/modules/shop/handlers_vault.go:68-147` | 储物箱与 ckLimit 读写均在当前角色档，无角色作用域旧字段，容量不会恒 0。 |
| G3-05 | 钱包/通用 | 已对齐 | `internal/modules/wallet/ledger.go:342-372`; `roledata/currency.go:22-48` | 钱包/角色档入账均 int64、负数拒绝，SQL CHECK balance>=0；客户端上传侧未归一（见 G2-35/36）。 |
| G3-06 | 钱包/商店 | 存在缺陷 P1 | `internal/modules/economy/service.go:483-579`; `shop/service.go:158-195`; `contentfill/service.go:177-226`; `social/teacher.go:117-124` | 仅元宝走 wallet.Ledger 流水；其余角色币直接改档无 ref/流水，模块间双账导致买卖对账不一致。 |
| G3-22 | 师门/商店 | 存在缺陷 P1 | `internal/modules/shop/prestige_handlers.go:23-112`; `social/social.go:194-198`; `shop/service.go:328-334` | 新声望商人读 economy Balance("prestige")=角色档，而 social 将 prestige 写钱包角色桶；看不到钱包声望；title=false 按 docs/116 最新口径。 |
| G3-23 | 师门/商店 | 已对齐 | `internal/modules/shop/prestige_handlers.go:60-101,115-179` | 使用官方残页货架真实 price、扣 gongxiandian、校验库存与余额，不再 0 价免费。 |
| G3-25 | 师门/背包 | 存在缺陷 P2 | `internal/modules/economy/service.go:155-181`; `roledata/items.go:40-112` | 全服务端无背包容量校验/满包错误码，任务/兑换物品一律 AddItem；客户端无法获「背包满」提示原因。 |
| G3-31 | 师门/商店 | 已对齐 | `internal/modules/shop/handlers_market.go:1107-1258` | order_id 必填幂等；金额按服务端货架重算，points 仅取符号方向；校验 itemId∈当日/官方货架与库存。 |
| G3-32 | 师门/钱包 | 已对齐 | `internal/modules/economy/service.go:352-428`; `economy/handlers_extra.go:214-247` | guajiTask 白名单 prestige/yinpiao/gongxiandian，单次上限 5000/1e6/4000，贡献点日 4000，返回真实余额；其他 addType 未限见 G7-389。 |
| G3-48 | 师门/钱包 | 已对齐 | `internal/modules/contentfill/service_teacher.go:403-431` | speed_up_teacher_task 扣元宝后返回最新 yuanbao 余额与 cost/hours。 |
| G3-50 | 师门/钱包 | 已对齐 | `internal/modules/economy/service.go:352-428`; `economy/handlers_extra.go:224-252` | 挂机奖励真写角色档/钱包，返回落账后 count 与 value，不再回显客户端值。 |
| G3-56 | 背包/物品 | 不适用 | `internal/modules/economy/useitems.go:44-110` | Go 服务端不维护物品 timeend/过期判定，物品不过期；动态时限由客户端物品表决定。 |
| G3-68 | 商城/钱包 | 已对齐 | `internal/modules/shop/handlers_store.go:544-586`; `shop/request.go:168-175` | 限时礼包按 client_trans_id 收据回放，重复请求不二次扣元宝/发货。 |
| G3-88 | GM/物品 | 存在缺陷 P2 | `internal/modules/economy/service.go:155-181`; `economy/handler.go:72-102` | addItemCount 不区分虚拟商品/货币与可实例化物品，可将货币键写入 items 堆叠，客户端查无模板。 |
| G3-112 | 存档位/商店 | 存在缺陷 P1 | `internal/modules/archive/module.go:18-19`; `archive/service.go:150-151`; `shop/extensions/catalog.json` | 无 cundangwei 商品；archive.Service.Purchase 未接入 shop 购买链路，第二存档位无法购买。 |
| G4-01 | 账号/钱包 | 不适用 | `internal/modules/saves/handler.go:135-170`; `saves/document.go` | Go 无 WalletSyncConflict/首档 409 分支，第二角色上传无账号币种冲突判定。 |
| G4-03 | 账号/钱包 | 不适用 | `internal/modules/saves/handler.go:135-170` | 无 awaitingFirstSave/walletSync 基线机制，不出现首档 409 锁号。 |
| G4-09 | 钱包 | 不适用 | `internal/modules/wallet/ledger.go:342-372`; `wallet/migrations/0001_wallet.sql` | 钱包为 SQLite INTEGER 账本，不存在 wallet.json int(bucket) 解析崩溃；坏值由 CHECK 约束拒绝。 |
| G4-12 | 钱包/协议 | 无法确认 | `internal/modules/wallet/ledger.go:14-15,350-352` | Go 固定 1e12 夹取且无 import pending 状态；需产品确定上限/优先级口径（同 G5-20）。 |
| G4-13 | 钱包 | 不适用 | `internal/modules/wallet/ledger.go:342-372` | 无角色档镜像/409 隔离恢复链路，SQLite 约束保证非负；无静默归 0 的镜像修复逻辑。 |
| G4-35 | 协议/支付 | 存在缺陷 P2 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89`; `platform/protocol/session.go:213-214` | get_game_product_info/update_order_state/get_wx_order_info 已实现；v1/createOrder、v1/queryOrder 仍缺失（404）；签名覆盖随协议统一解密，无单独遗漏。 |
| G4-61 | 经脉/钱包 | 已对齐 | `internal/modules/meridian/insight.go:26-46,87-126` | 面板与 start_insight 均读角色档 meditateenergy 单一来源；state.Energy 仅镜像不参与读取。 |
| G4-65 | 商店/门派兑换 | 存在缺陷 P1 | `internal/modules/shop/handlers_sect.go:513-521` | currencies 仅 {id,count}，缺 number/name；客户端 `v.name..':'..v.number` 抛错（SS-01 未修）。 |
| G4-66 | 商店/门派兑换 | 已对齐 | `internal/modules/shop/handlers_sect.go:527-592` | 兑换服务端写角色档货币并在应答回 costCurrency/goodsCurrency 新余额；客户端 setAttr 不入包；无属性邮件。 |
| G4-67 | 商店/续卷 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:647-785`; `shop/extensions/catalog.json` | matters 池 12 件含 glczwanquanchongzhi001/002/003、skillpage 等非突破物品，`getBreakThroughItem` assert；yuanbao_num 恒 0、刷新价格不符；结算另见 G7-480。 |
| G4-68 | 商店/制作组 | 已对齐 | `internal/modules/shop/handlers_vault.go:496-513` | data1.maofang="npc200_16" 真实 npcId，客户端按 npcId 查表可解析。 |
| G4-69 | 商店/功勋 | 已对齐 | `internal/modules/shop/handlers_sect.go:296-451` | 购买只扣功绩并记 `purchased`，领取按 `purchased` 核销，防止重复领取；服务端 Grants 与客户端本地 addItemCount 并存（见 G7-296，当前上传覆盖下不形成稳定双发）。 |
| G4-71 | 商店/幂等 | 已对齐 | `internal/modules/shop/handlers_market.go:143-199`; `shop/handlers_vault.go:150-246`; `shop/state.go:104-148` | 黑市/储物箱按 client_trans_id/order_id 收据回放；黑市整单先算价一次 Debit、全部 charges 预校验（货架校验见 G7-375）。 |
| G4-72 | 商店/充值 | 存在缺陷 P0 | `internal/modules/account/handler_extra.go:477-553`; `miscextra/local_recharge.go:155-186,234-287` | 充值/特权短路仅 order_id 存在时幂等；客户端契约不带订单号，每次点击重复发放元宝/续期 30 天，无每商品/每日上限。 |
| G4-76 | 商店/地图商人 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:286-337,393-447` | voucher_num 未当 jiaozi（该错已消），但 buy_trader_goods/buy_npc_goods 固定扣元宝+派生价、货架为随机池，未按官方货架 price/priceUnit 扣款。 |
| G4-83 | 钱包/物品 | 已对齐 | `internal/modules/wallet/currencies.go:30-36`; `economy/currency.go:14-45`; `economy/service.go:309-350` | molizhu/zhounianqin_jf/zjjifen 已注册；未注册币种 normalizeCurrency 拒绝回 errcode 1，不伪成功（shop add_currency 私有兜底见 G7-468）。 |
| G4-84 | 钱包/幂等 | 已对齐 | `internal/modules/economy/service.go:854-900`; `economy/grants.go:1-37` | 仅 taskNNN(_y) addType 在 120 秒窗口去重，非永久；第二天/第二次派遣正常领取。 |
| G4-85 | 物品/仓库 | 已对齐 | `internal/modules/economy/warehouse.go:55-220`; `roledata/items.go:195-210` | 进出库键空间统一为真 itemId，无 shoplist 商品键转换；仓库列表不同源见 G2-33。 |
| G4-86 | 社交/邮件 | 已对齐 | `internal/modules/mailbox/store.go:390-425`; `mailbox/service.go:432-459` | 种子邮件/系统投递使用真 itemId/币种键，货币走 new_currencys 真发；缺客户端物品模板无法校验未知键（边界）。 |
| G4-91 | 钱包/默认值 | 已对齐 | `internal/modules/account/handler_extra.go:29-41`; `shop/handlers_store.go:41-104` | get_yuanbao/get_store_list_4 失败回错误码或真实余额，无 99999 默认值。 |
| G4-92 | 钱包/上限 | 存在缺陷 P2 | `internal/modules/wallet/ledger.go:347-354`; `roledata/currency.go:22-48` | 钱包账本写入夹 [0,1e12] 且 delta 同步；角色档非元宝货币 AddCurrency 不设上限，两侧仍可能分叉/超限。 |
| G4-93 | 钱包/兑换 | 已对齐 | `internal/modules/economy/exchange.go:188-206` | cost<=0（含 number<=0 且元宝 0）直接返回元宝不足，不存在零成本增发。 |
| G4-94 | 钱包/原子性 | 存在缺陷 P0 | `internal/modules/economy/service.go:479-579`; `shop/service.go:24-25,173-187`; `contentfill/service.go:200-257`; `miscextra/shop.go:336-383` | 元宝钱包与角色档不同事务：钱包先扣/先加成功后角色档失败不回滚；contentfill/miscextra 多币种逐笔 wallet 写入无事务/补偿，可部分扣款或白拿。 |
| G4-95 | 钱包/私有账 | 已对齐 | `internal/modules/miscsystems/official.go:189-232,447-502`; `economy/service.go:309-350` | skillUpItem01/mingbi 均走 economy 角色档账，无 _misc 私有货币账；_misc 仅日额度。 |
| G4-109 | 商店 | 无法确认 | `internal/modules/shop/doc.go` | 原条目仅列编号未展开；商店幂等/货架/币种缺口已由 G7-375/G5-59/G4-71 等覆盖，需补齐 CSV 原始清单。 |
| G4-135 | 神兵/钱包 | 已对齐 | `internal/modules/shenbing/service.go:404-450` | remove_yuanbao 按 trans_id 永久幂等（SQLite 回执），重放返回首次结果不二次扣；失败不缓存。 |
| G5-20 | 钱包 | 存在缺陷 P2 | `internal/modules/wallet/ledger.go:14-15,350-352` | 单笔/总额 >1e12 被静默夹取到 MaxValue，无法保留 2^53+1 精确值；与旧断言冲突，需产品定口径。 |
| G5-30 | 支付 | 存在缺陷 P2 | `internal/modules/diagnostics/module.go:78-89` | get_game_product_info 恒回 errcode1「商品不存在」，未按充值目录返回 goods.name/real_price/yuanbao/pay/enc_session 只读数据。 |
| G5-34 | 支付 | 不适用 | `internal/modules/account/handler_extra.go:477-553`; `miscextra/local_recharge.go:155-287`; `payments/module.go:96-109` | 单机产品选择：本地短路+模拟库存；真实 createOrder/queryOrder/verifyOrder/渠道回调未接（商业化前必须补；短路免费问题见 G4-72）。 |
| G5-59 | 商店 | 存在缺陷 P1 | `internal/modules/shop/merchant_handlers.go:24-102,104-238,241-283`; `shop/assets/merchant_*` | 新式 get_merchant_store_list/buy_merchant_goods 已读 storeConfig+goodsShelfConfig（85 组 1580 行），但 shownums/权重抽取/刷新/召回未实现，旧 get_npc_store_list/trader_store 仍未接官方货架。 |
| G5-60 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:393-447`; `shop/merchant_handlers.go:166-211` | 新式 merchant 有库存/限购/purchasequantity；旧 NPC/trader 购买路径无库存/周期限购校验、固定发 1 件、不按 purchasequantity。 |
| G5-61 | 商店 | 存在缺陷 P0 | `internal/modules/shop/handlers_market.go:422`; `shop/merchant_handlers.go:205-211` | 货币类货品（itype 3/10: money/amartial/bmartial/dmartial/skillUpItem）均走 role.AddItem 进背包，未写角色档/钱包货币字段，购买后货币不可用。 |
| G5-62 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_sect.go:470-593,269-293` | 已读官方 exchangeStoreConfig 14 条与库存；currencies 缺 number/name（G4-65），meetThreshold 不识别 buildingmaterials 解锁条件（默认放行），donate/sgbpoint 与 social 钱包账分裂。 |
| G5-64 | 商店/任务 | 已对齐 | `internal/modules/shop/handlers_vault.go:475-567` | add_npc_record 与 get_npc_list 共用 `_shop.npc.total`，add 同时维护 today/total。 |
| G5-65 | 商店/师门 | 存在缺陷 P1 | `internal/modules/miscextra/shop.go:218-391`; `miscextra/service.go:147-170` | 易物堂读官方 barter 配置、05:00 日限、classlevel 门槛；成本逐币种独立 wallet Debit 无事务/回滚（部分扣料风险），收益只入 wallet 桶与 shop/contentfill 角色档账分裂（renown/donate）。 |
| G5-66 | 商店/师门 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:819-845`; `shop/devote_official.go:136-149` | 固定货架已读；元宝刷新不扣费、不限次（官方 50×(次数+1)，首次/月卡免费未实现）；默认 menpai 缺失回 youxia 未回角色门派。 |
| G5-67 | 商店/师门 | 已对齐 | `internal/modules/shop/devote_official.go:29-99,136-187`; `shop/assets/sect_sales_npcs.json` | 贡献商人按官方 storeConfig 固定本派货架（13–17 件 140/210/280/420）与库存，售空不回随机池；刷新清 sold 按 G6-35。 |
| G5-68 | 商店/师门 | 存在缺陷 P1 | `internal/modules/shop/prestige_handlers.go:23-179`; `social/social.go:194-198` | 已按 NPC→门派映射本门四档残页/真价/刷新费；shengwang 读 economy 角色档而非钱包，social 写入钱包 prestige 看不到；title/needSw 见 G5-74。 |
| G5-69 | 商店/师门 | 存在缺陷 P1 | `internal/modules/shop/handlers_sect.go:63-80,112-206` | meritTier 读 `_shop.merit.tier` 缺省最高档 104，不读 teacherbuild 109 建筑等级→shoplv 100..104；升级后不重建周货架。 |
| G5-71 | 商店 | 存在缺陷 P1 | `internal/modules/shop/assets/sect_sales_npcs.json`; `shop/handlers_market.go:287-337,467-511`; `shop/devote_official.go:29-43` | 三派映射表已修（wudu→wanling/xingxiu→tianlang/tianshan→xumiao），但仅 devote 使用；get_npc_store_list/trader_store 仍随机池、无 npcName。 |
| G5-72 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:467-511`; `shop/merchant_handlers.go:91-101` | get_npc_store_list 响应无 npcName 字段，merchant_config 资产未存姓名。 |
| G5-73 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,467-511` | 门派商人兜底仍 tagTrader 全局池每日哈希抽 10 件，会混入本派外道具，未实现仅本派残页/空列表兜底。 |
| G5-74 | 商店 | 存在缺陷 P2 | `internal/modules/shop/prestige_handlers.go:79-99` | needSw 恒 0；time/total 用库存，未标注数据缺口，未复刻每日/总限与声望门槛。 |
| G5-75 | 商店/铸剑谷 | 存在缺陷 P1 | `internal/modules/shop/doc.go:84`; `shop/assets/merchant_goods.json` | 无铸剑谷 duanzaocailiao1..22/fb18 货架资产，隐居地/铁匠货架与 Items.lua 属性回退未实现。 |
| G5-76 | 商店/铸剑谷 | 存在缺陷 P1 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136` | 无干将/莫邪 saleList 与 buy_huashan_goods 结算，展示价/扣款公式未实现。 |
| G5-77 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,467-511` | trader_store/buy_trader_goods 不区分 22*cynpc/fb18sbnpc，均走随机池；华山严思雪未命中 storeConfig 10055。 |
| G6-35 | 师门/商店 | 已对齐 | `internal/modules/shop/devote_official.go:136-149`; `shop/handlers_market.go:819-845` | 贡献商人官方固定货架刷新只清 sold 不轮换；新式 merchant 无刷新轮换（refreshCost=0）；功勋刷新清 purchased 问题见 G7-377。 |
| G6-38 | 协议/支付 | 存在缺陷 P2 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89`; `account/handler_extra.go:477-553` | 4 条支付缺口部分补齐；v1/createOrder/queryOrder 仍缺；local short-circuit 为乐观成功，需文档/开关约束。 |
| G7-29 | 商店/新式 | 存在缺陷 P1 | `internal/modules/shop/merchant_handlers.go:48-102,151-238,241-283`; `shop/assets/merchant_shelves.json` | 官方货架已接（85 组 1580 行），但未用 shownums/官方权重 Lottery、刷新费/召回/多组选择（仅取第一组），16 个商人货架 >24 行。 |
| G7-46 | 商店 | 已对齐 | `internal/modules/shop/merchant_handlers.go:151-185` | 展示与购买共用 merchantShelfEntries（当前库存行），Go 当前口径下无隐藏行绕过、非当前行拒绝 ErrUnknownItem；函数忽略 shownums，官方展示子集限制仍缺（G7-134）。 |
| G7-47 | 商店/存档 | 已对齐 | `internal/modules/shop/merchant_handlers.go:151-231`; `roledata/roledata.go:120-160` | 全部变更在 roledata.Update，持久化失败返回错误不返回成功；事务回滚保证库存/限购不变。 |
| G7-54 | 客户端/支付 | 已对齐 | `internal/modules/shop/handlers_store.go:249-278`; `miscextra/local_recharge.go:49-62`; `app/app.go:155-162` | 单机配置下 get_applestore_list 返回 OPEN 本地商品目录；渠道/邮箱绑定拦截为客户端侧，Go 未拦截。 |
| G7-133 | 商店/新式 | 已对齐 | `internal/modules/shop/merchant_handlers.go:24-102,104-238,241-283`; `shop/assets/merchant_*` | 新式商人改用官方 storeConfig/goodsShelfConfig 货架、库存/限购/币种/周期重置；残留 shownums/权重/刷新缺口见 G7-29/G7-134 及 G5-61。 |
| G7-134 | 商店/权重 | 存在缺陷 P2 | `internal/modules/shop/merchant_handlers.go:53-69,241-283` | 未实现官方 Lottery 加权无放回；weight 未读取，breaksr（shownums=4）下发全部 32 行。 |
| G7-137 | 商店/旧式游商 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,393-447` | 旧式游商仍 tagTrader 全局池按 gameDay 哈希抽 10 件、priceOf 2x/档位派生、is_buy 按 index%4 推算。 |
| G7-138 | 商店/新 NPC | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,467-511` | 无货架映射 NPC 统一走同一随机 10 件与 priceOf 派生价，无身份收敛/官方价。 |
| G7-139 | 师门/任务商店 | 已对齐 | `internal/modules/contentfill/service_teacher.go:47-79,135-198`; `contentfill/assets` | 师门商店使用官方 teachShop_conf 9 件、每人每日 3 件、按角色状态落盘，非全服共用/全局池随机；刷新真扣元宝（50×(n+1)）。 |
| G7-140 | 商店/黑市折扣 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:88-123,1290-1299`; `shop/content.go:448-474` | 黑市确定性抽 12 件、priceOf 2x/档位、discount 按 itemID%3 九折；未接官方 black_store_goods/conf_black_store/config_shop_discount。 |
| G7-141 | 商店/冥币商人 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:204-282` | 冥币商人从 tagMingbi（16 件）每日哈希抽 8 件、priceOf 派生价，非官方 9 件固定货架。 |
| G7-142 | 商店/续卷 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:647-785` | 续卷随机 6 件、统一 120×档位价、每日 3 次免费刷新；未按官方加权随机 4 件/价格表；buy_matters 见 G7-480。 |
| G7-154 | 商店/旧式游商影响面 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,467-511` | 旧式/可交易 NPC 未逐个核实替换官方货架，统一落入随机 traderSpec 池（15 个确认 NPC 受影响）。 |
| G7-155 | 商店/旧式商人候选 | 存在缺陷 P2 | `internal/modules/shop/handlers_market.go:287-337` | 对任意 npc_id 都返回随机 10 件（含未确认地图路由候选），存在给不可交易 NPC 凭空造货。 |
| G7-156 | 商店/新 NPC 影响面 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,467-511` | 41 个确认新 NPC 同样走全局随机池，未接官方商品表。 |
| G7-157 | 商店/新 NPC 候选 | 存在缺陷 P2 | `internal/modules/shop/handlers_market.go:287-337,458-511` | 未区分活动同名 NPC 与未确认候选，统一随机池；行为仍为造货。 |
| G7-158 | 验收/商店 | 不适用 | `docs/audit` | 验收/审计流程项；Go 仓库无对应静态审计脚本，需另建逐商人货架核对测试（本表已逐项核对）。 |
| G7-167 | 商店 | 已对齐 | `internal/modules/shop/merchant_handlers.go:157-185` | 购买白名单即展示清单 entries（含库存/限购计算），购买与响应同源；但未实现官方 shownums 展示子集，严格按官方隐藏货架仍有缺口（G7-134）。 |
| G7-168 | 商店/存档 | 已对齐 | `internal/modules/shop/merchant_handlers.go:151-231`; `roledata/roledata.go:120-160` | 保存失败错误透传，Update 失败不返回 errcode 0，库存/限购不落盘。 |
| G7-191 | 商店/贡献商人 | 已对齐 | `internal/modules/shop/devote_official.go:29-99,136-204`; `shop/assets/sect_sales_npcs.json` | 贡献商人固定门派货架、库存递减、售罄不回随机池。 |
| G7-192 | 商店/声望商人 | 存在缺陷 P1 | `internal/modules/shop/prestige_handlers.go:23-179`; `social/social.go:194-198` | NPC→门派/本门残页/真价已实现；声望读角色档而非钱包（social 写钱包），门槛/扣减口径需统一。 |
| G7-193 | 商店/功绩 | 存在缺陷 P1 | `internal/modules/shop/handlers_sect.go:63-80` | 仍从 `_shop.merit.tier` 读档，缺省最高 104，未读 teacherbuild 109 建筑等级。 |
| G7-195 | 商店/串派 | 存在缺陷 P1 | `internal/modules/shop/assets/sect_sales_npcs.json`; `shop/handlers_market.go:287-337,467-511` | 映射表无串派，但 NPC 商店路由未用映射，只有 devote 使用，且响应缺 npcName。 |
| G7-196 | 商店/兜底 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:287-337,467-511` | 门派商人兜底仍随机池（tagTrader 24 件），未实现空列表兜底。 |
| G7-197 | 商店/华山·干将 | 存在缺陷 P1 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136`; `shop/extensions/catalog.json` | 干将/莫邪 fb18sbnpc 无 saleList/货架与批量购买实现，商品键/价格未接。 |
| G7-229 | 任务/物品 | 已对齐 | `internal/modules/activity/lottery.go:451-497` | detection_goods 按 itemId 查角色物品或令牌余额；employ_materials 按 itemId 真扣物品/令牌，不足拒绝。 |
| G7-246 | GM/背包 | 不适用 | 客户端 `TestLayer.lua` | 客户端本地 GM 按钮（清空本地背包数组）非服务端接口；Go 无对应清理端点，上传存档后由客户端本地字段生效。 |
| G7-259 | 商城/礼包 | 存在缺陷 P1 | `internal/modules/activity/sutra.go:236-266`; `shop/handlers_store.go:756-868` | 限时礼包幂等与名士日领已实现；雅士藏经阁购买恒按 MoneyNumber 扣、不判 yashi/不打 9 折；名士每日 exp/pot 未入账（仅四币）。 |
| G7-293 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_sect.go:513-521` | currencies 仅 {id,count}，缺 number/name，客户端面板抛错；state 枚举已按解锁计算。 |
| G7-294 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:647-702`; `shop/extensions/catalog.json` | matters 池含非突破物品（glczwanquanchongzhi001-3/skillpage），getBreakThroughItem 查不到会 assert；isRefreshLimit 语义已正确。 |
| G7-295 | 商店 | 已对齐 | `internal/modules/shop/handlers_vault.go:496-513` | data1.maofang 下发真实 npcId "npc200_16"。 |
| G7-296 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_sect.go:391-451`; 客户端 `ReputationStore.lua:111-122` | 领取接口服务端 Grants 物品并回 goods，客户端 doReward 又本地 addItemCount（非 HTTP）；`items` 上传覆盖下不形成稳定双发，但双端均发货、服务端与客户端短期计数不一致，违反单端统一；按规则应仅客户端入包则去掉 Grants。可确认的另一点：G7-377 刷新会清空已购待领。 |
| G7-297 | 商店 | 存在缺陷 P2 | `internal/modules/shop/handlers_store.go:756-868` | 名士每日福利按 gameDay 每日一次 + trans_id 收据 + 真入账（元宝/碎银/美誉/银票）；未发 title_receive_per_day 的 exp/pot 属性。 |
| G7-300 | 钱包/物品 | 已对齐 | `internal/modules/economy/currency.go:14-45`; `economy/service.go:309-350` | 币种已注册或拒绝并返回错误，未知币种不再静默成功/假回显。 |
| G7-301 | 钱包/物品 | 已对齐 | `internal/modules/economy/service.go:854-900`; `economy/grants.go:1-37`; `economy/service.go:229-275` | 仅 taskNNN(_y) addType 120s 窗口去重；带日期/次数的其他 addType 不永久去重。 |
| G7-302 | 钱包/物品 | 已对齐 | `internal/modules/economy/warehouse.go:55-220`; `roledata/items.go:195` | 进出库与列表统一真 itemId 键；列表跨账问题见 G2-33。 |
| G7-374 | 商店 | 已对齐 | `internal/modules/shop/handlers_store.go:216-245,532-686`; `shop/handlers_market.go:126-199`; `shop/handlers_vault.go:150-246,376-395` | 商城全分支/黑市/储物箱按 client_trans_id 收据回放；失败不记回执。 |
| G7-375 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:143-199,758-771` | 黑市 buy_black_goods 不校验当日货架/库存，任意 catalog 商品按黑市价买入；多件一次 Debit 原子；matters 有 has() 校验但池错误。 |
| G7-376 | 商店 | 存在缺陷 P1 | `internal/modules/shop/handlers_store.go:300-322,717-738` | get_jhms_reward 仅校验 yueka 并回 trans_id/days，不按 days 发四类货币也不扣费；get_jhms_desc 不计算 not_received_days。 |
| G7-377 | 商店 | 存在缺陷 P0 | `internal/modules/shop/handlers_sect.go:209-263` | isRefresh 扣 100 元宝并换货，但清空 purchased/bought：已购未领奖励丢失、周限购重置；未按固定货架只清 sold。 |
| G7-378 | 商店 | 存在缺陷 P0 | `internal/modules/account/handler_extra.go:477-553`; `miscextra/local_recharge.go:155-186,234-287` | 短路回 errcode=0（客户端可能卡死），每次点击免费续 30 天/加元宝（无订单号/日限），无折扣兑现。 |
| G7-379 | 商店 | 已对齐 | `internal/modules/shop/handlers_market.go:1107-1258` | points 仅取符号方向，价格按服务端货架重算，itemId∈货架/库存校验，order_id 幂等；刷新清 sold 按最新 G6-35。 |
| G7-388 | 钱包/物品 | 已对齐 | `internal/modules/shop/handlers_store.go:512-523,619-645`; `economy/useitems.go:131-141` | 特权商品不塞背包，写 privilege 到期；无首包种子成物品；check_goods_valid 到期失效。 |
| G7-389 | 钱包/物品 | 存在缺陷 P0 | `internal/modules/economy/handler.go:132-247`; `economy/service.go:229-350,155-196` | update_currency_by_type/add_currency_number/addItemCount 信任客户端币种/数量/物品清单（除 guajiTask 白名单），可任意铸已注册币/发物品；无来源校验。 |
| G7-390 | 钱包/物品 | 已对齐 | `internal/modules/economy/exchange.go:263-333` | 票据兑换校验持有、SpendItem 扣票、nonce 幂等，无法无票增发。 |
| G7-391 | 钱包/物品 | 已对齐 | `internal/modules/economy/bagupgrade.go:33-130`; `economy/state.go:140-162` | 升级写 `_economy` 档位，currentBagLevel 取 max(存档格数,state)，未上传退出不回退；跨档少扣见 G0-110。 |
| G7-392 | 钱包/物品 | 存在缺陷 P1 | `internal/modules/economy/exchange.go:236-243,355-362` | 元宝兑换返回 next_yuanbao=debited.Balance（剩余余额），客户端 HomelandModule 作下次花费/fee，二次点击会以余额为成本兑光；应返回下一次花费/0。 |
| G7-416 | 商店 | 存在缺陷 P2 | `internal/modules/shop/handlers_store.go:469,509` | get_goods/get_goods_2 恒回 discount=1；无折扣应回 0/nil，有折扣回 0.9/0.8/0.6。 |
| G7-467 | 钱包/账本 | 已对齐 | `internal/modules/economy/currency.go:14-45`; `wallet/currencies.go:30-36` | zjjifen/molizhu/zhounianqin_jf 已注册；未注册币种拒绝并返回错，不再假成功。 |
| G7-468 | 钱包/账本 | 存在缺陷 P0 | `internal/modules/miscsystems/official.go:148-183`; `shop/handlers_vault.go:689-706`; `festival/handlers_user.go:158-221` | `add_zhounian_jifen` 写 `_misc.jifen` 与角色档 `zhounianjf`（旧键），而 festival 商店/`add_currency` 读角色档 `zhounianqin_jf`；两本互不相通的账，奖励与消费不可见。 |
| G7-469 | 钱包/账本 | 存在缺陷 P1 | `internal/modules/contentfill/service_sect.go:113-121`; `shop/handlers_sect.go:548-584`; `social/teacher.go:117-124` | 名绩门槛读 wallet sgbpoint（不是死本地字段），但门派兑换/商店写角色档 sgbpoint，跨账导致门槛恒 0、名绩不可领。 |
| G7-470 | 钱包/账本 | 已对齐 | `internal/modules/account/handler_extra.go:29-41`; `shop/handlers_store.go:41-104` | get_yuanbao/get_store_list_4 失败无 99999 默认，回错误/真余额。 |
| G7-471 | 钱包/账本 | 存在缺陷 P2 | `internal/modules/wallet/ledger.go:347-354`; `roledata/currency.go:22-48` | 钱包写入统一夹 [0,1e12]，角色档非元宝写入无上限，仍可超限分叉。 |
| G7-472 | 钱包/账本 | 已对齐 | `internal/modules/economy/exchange.go:187-205` | cost<=0 且元宝 0 直接拒绝；cost>=1 才增发 cost*10。 |
| G7-473 | 钱包/账本 | 存在缺陷 P0 | `internal/modules/economy/service.go:479-579`; `shop/service.go:24-25,173-187`; `contentfill/service.go:200-257`; `miscextra/shop.go:336-383` | 钱包写入先于角色档保存且失败不回滚；多币种扣款逐笔非事务；可少扣/白拿/丢失。 |
| G7-474 | 钱包/账本 | 已对齐 | `internal/modules/meridian/insight.go:27-46,87-126` | 面板/扣费均读角色档 meditateenergy，state.Energy 只写镜像不读；无双账。 |
| G7-475 | 钱包/账本 | 已对齐 | `internal/modules/miscsystems/official.go:189-232,447-502` | 武学续卷/冥币走 economy 角色档真账，无模块私有货币账本。 |
| G7-476 | 物品ID | 已对齐 | `internal/modules/economy/warehouse.go:55-220`; `mailbox/store.go:390-425`; `roledata/items.go` | Go 全程真 itemId 键空间，无商品键→itemId 归一需求；仓库列表跨账见 G2-33。 |
| G7-477 | 物品ID | 已对齐 | `internal/modules/activity/cuilian.go:175-212` | 兑换真扣材料、liujinye 走角色档货币不入 items，items 仅回商品键与数量；响应不含币种。 |
| G7-478 | 物品ID | 已对齐 | `internal/modules/activity/danqing.go:355-470,100-150`; `activity/rewards.go:145-183` | 兑换扣币存 pending；领奖服务端真发（grantGood 解析商品键→物品/货币）并回 rewards 商品键；无 itemId 反向错位。 |
| G7-479 | 物品ID | 已对齐 | `internal/modules/mapshop/handlers_misc.go:58-119`; `mapshop/assets/wish_rewards.json` | 奖励取官方 reward_conf，daoju 均为真实物品 id（无 skill id）；currency 入账、daoju/shuxing 回客户端，重放幂等。 |
| G7-480 | 物品ID | 存在缺陷 P0 | `internal/modules/shop/handlers_market.go:740-784`; `shop/extensions/catalog.json` | buy_matters 用 role.AddItem 发放 skillUpItem（服务器货币），未写 currency 字段，zhao_upgrade 扣不到；池还含非突破物品 assert 风险。 |
| G7-481 | 物品ID | 存在缺陷 P0 | `internal/modules/miscsystems/mask.go:270-335`; `miscsystems/extensions/miscsystems.json` | receive_payMask_gift 只标记领取并发回 shoplist 键 400001/400002/400005，服务端不发放；客户端 GoodsHelper 对 itype 6/10 no-op，奖励丢失。 |

## 专项核查：邮件领取与失败窗口

- **已领幂等**：`mailbox/service.go:299-357` 先查 `IsGet`，已领只回空附件；`ClaimAll` 同样只收集 `UngetAward`。
- **元宝先入账、附件后提交窗口**：`creditAccountCurrency`（496-529）以 `mailbox:<account>:<user>:<mail>:yuanbao` 固定幂等键先写钱包；随后 `roles.Update` 写物品/角色币/属性并写 `_mailboxClaims`（461-494）；最后 `store.MarkClaimed`。若角色档提交失败，邮件未标领，重试命中元宝幂等键（Replay）后继续发其它附件，不重复加元宝；若 MarkClaimed 失败，`_mailboxClaims` 阻止二次发放，重试只补标记。
- **跨进程并发**：未用全局邮箱锁，依赖 roledata 角色写锁 + `_mailboxClaims` + 钱包幂等键；并发 Claim 时第二个协程读到已发放标记后不重复发放，但可能在 `MarkClaimed` 前返回空附件（客户端可重试）。

## 专项核查：回收（画影楼 / 材料回收）

- Domain B 输入中无独立回收条目（仅 G1-117/G3-31 提及回收语境）；补充审查 `internal/modules/recycle/module.go:76-207`：`get_recycle_activity_info`/`recycle_items` 使用角色档 `_itemRecycle` 的每日/累计桶，`inventory`（每种 3 次）、`dailyLimit`、`totalLimit=24` 纵横上限均服务端判定；先 `SpendItem` 扣面具再 `AddCurrency("zongheng")`，同一 roledata.Update 提交，失败整单回滚；不采信客户端价格。结论：核心回收结算已对齐；注意 `zongheng` 写角色档而非钱包角色桶（与 G0-152 同源的双账架构风险），且无 order_id 幂等回执（按 rid+num 重复提交会继续消耗面具，属合法重复回收，需客户端防重）。

## 缺陷按优先级修复清单

### P0（必须先修：经济/扣款/发奖/越权/丢档）

- **G0-48｜支付**：本地短路当场发元宝/30 天特权；仅当客户端带 order_id 时才幂等，客户端契约（key、activity_id）不带时每次点击重复发放，无每日/每商品上限。
- **G0-110｜背包/升级**：档位反查取 max(存档格数,state) 不降级，但只校验 level>current 未强制 cur+1：请求 1094 只扣 5M 即可从 30 格跳到 500 格，绕过逐档费用。
- **G0-152｜经济/钱包**：钱包账本未成为唯一真源：角色档与 wallet 角色桶并行，gongxiandian/sgbpoint/donate/renown/prestige/gbpoint/bmaterials/spcl 跨模块读写不一致，A 模块到账 B 模块看不到。
- **G1-87｜GM/经济**：test_currency 已支持 set/add 并即时写钱包角色桶/返回余额，但 shop/economy 读角色档，GM 给 money/yinpiao/gongxiandian 等加钱商店/家园不可见。
- **G1-88｜经济/协议**：无上传/下发对账，`serverOwnedFields` 未含 yinpiao/money/meiyu/zongheng/spcl 等；服务端在角色档扣除的货币可被客户端旧档上传冲回。
- **G2-33｜背包/家园**：仓库三本账：`_economy.warehouse`（beput/outgoing）、`get_ckitems_list` 读角色档 ckitems、`get_ckitems_list_by_uid` 读 `_homeland.storage`，互不同步，入库后列表为空。
- **G4-72｜商店/充值**：充值/特权短路仅 order_id 存在时幂等；客户端契约不带订单号，每次点击重复发放元宝/续期 30 天，无每商品/每日上限。
- **G4-94｜钱包/原子性**：元宝钱包与角色档不同事务：钱包先扣/先加成功后角色档失败不回滚；contentfill/miscextra 多币种逐笔 wallet 写入无事务/补偿，可部分扣款或白拿。
- **G5-61｜商店**：货币类货品（itype 3/10: money/amartial/bmartial/dmartial/skillUpItem）均走 role.AddItem 进背包，未写角色档/钱包货币字段，购买后货币不可用。
- **G7-377｜商店**：isRefresh 扣 100 元宝并换货，但清空 purchased/bought：已购未领奖励丢失、周限购重置；未按固定货架只清 sold。
- **G7-378｜商店**：短路回 errcode=0（客户端可能卡死），每次点击免费续 30 天/加元宝（无订单号/日限），无折扣兑现。
- **G7-389｜钱包/物品**：update_currency_by_type/add_currency_number/addItemCount 信任客户端币种/数量/物品清单（除 guajiTask 白名单），可任意铸已注册币/发物品；无来源校验。
- **G7-468｜钱包/账本**：`add_zhounian_jifen` 写 `_misc.jifen` 与角色档 `zhounianjf`（旧键），而 festival 商店/`add_currency` 读角色档 `zhounianqin_jf`；两本互不相通的账，奖励与消费不可见。
- **G7-473｜钱包/账本**：钱包写入先于角色档保存且失败不回滚；多币种扣款逐笔非事务；可少扣/白拿/丢失。
- **G7-480｜物品ID**：buy_matters 用 role.AddItem 发放 skillUpItem（服务器货币），未写 currency 字段，zhao_upgrade 扣不到；池还含非突破物品 assert 风险。
- **G7-481｜物品ID**：receive_payMask_gift 只标记领取并发回 shoplist 键 400001/400002/400005，服务端不发放；客户端 GoodsHelper 对 itype 6/10 no-op，奖励丢失。

### P1（玩法/货架数据偏差）

- **G0-40｜经济/价格**：`remove_yuanbao/<num>/<trans_id>` 金额仍取自 URL 路径（仅校验 >0），未按神兵加工/重铸等业务价重算，可低价调用；`test_wish` 仅为清理类型。
- **G0-54｜商城/商品**：目录无神兵加工/改名/快速结束/江湖狂欢四件 `SERVICE_GOODS`，`get_goods_2` 回商品不存在。
- **G0-55｜商城/商品**：无 `shenbingchongzhu1..21` REMAKE_GOODS，重铸付费商品无法查询/购买。
- **G0-56｜商城/商品**：目录无拜访商人 `bf*` 商品，`get_goods_2` 回落 ErrUnknownItem。
- **G0-60｜商城/扩展**：无隐居地五类货架/huashanCatalog 资产与 `buy_huashan_goods`，相关 NPC 走随机 traderSpec 池。
- **G0-61｜商城/扩展**：无铁匠程百炼寒髓/燃料货架资产与结算。
- **G0-62｜商城/扩展**：无 fb18 干将/莫邪 saleList 与货架，隐居地打开为空或随机货。
- **G0-63｜商人**：无 mapRole saleList 解析；仅新式 merchant 用官方货架，旧 NPC 路由仍哈希抽池覆盖，saleList 优先级未实现。
- **G0-64｜商人**：旧 NPC 货架 priceUnit/unit 硬写 yuanbao，未取 displaycurrency；新式 merchant 仅 display_currency 列表。
- **G0-66｜商人**：新式商人读官方货架，但旧式/门派/家具等无货单 NPC 统一走 tagTrader 随机池（24 件），未按身份收敛。
- **G0-67｜商人/经济**：配置无城市家具商；门派残页货架未接旧 NPC 路由；银票消费口仅家园/储物箱。
- **G0-68｜商人/客户端**：未按 shownums 限条，16 个商人单店可下发 26–75 行（含 66/75）；字段未含 discount 等，存在客户端渲染风险。
- **G0-69｜商人/经济**：`buy_npc_goods` 已真扣但固定元宝+priceOf 派生价，未按官方货架行 price/priceUnit 扣款，货架为随机池。
- **G0-70｜商人/家园**：同一 NPC 仍有两套：new merchant 官方货架 vs buy_npc_goods/trader_store 随机池，未统一数据源。
- **G0-76｜家园/经济**：spcl 仍双账（festival `_festivalState.sachet.spcl` vs economy/miscsystems 角色档 spcl）；老农无货架、种子/绿肥不在 merchant_goods，种子买不到。
- **G0-112｜经济/钱包**：无客户端存档↔钱包对账/投影；GM test_currency 只写钱包角色桶，与角色档货币双读双写分裂（详见 G0-152）。
- **G1-68｜家园/经济**：upload_map_extra 仍采信客户端 point（可传 0）扣银票，未按 home.json Door.Cost/Couplet.Cost 表价重算，可 0 价改造大门/对联。
- **G1-94｜商店/商品**：SERVICE_GOODS 未注册，服务型商品 get_goods_2/buy_goods_3 不支持。
- **G1-95｜商店/商品**：bf* 拜访商品未注册、无元宝支付路径。
- **G1-96｜商店/经济**：旧 saleList/NPC 路径未实现且 priceUnit 硬写元宝；新式商店仅 display_currency 列表，未统一。
- **G1-98｜商店/内容**：城市家具商/身份货架未接旧 NPC 商店；仅新式 merchant 与 devote 使用官方残页货架。
- **G1-100｜商店/经济**：无铸剑谷批量购买 `buy_huashan_goods`/干将莫邪货架，批量购买未实现。
- **G2-40｜商店/钱包**：商店扣角色币种无 ref 流水，yinpiao/money 不在 serverOwnedFields，客户端回写/旧档可冲回扣款；无对账窗口。
- **G2-101｜自创/商店**：商城买创作卷轴进 items 而非 _misc.prop；dailymisc add_prop 写 `_dailyMiscState.prop` 与 inheritskin 读 `_misc.prop` 两本账；use_improve_prop 不回 zhaos/不实现品质词缀效果。
- **G2-139｜师门/交易**：官方分支刷新只清 sold 落盘（固定货架符合 G6-35），但 get_devote_list_by_yuanbao 不扣刷新价、不限次；默认 menpai 空时固定 youxia 而非角色门派。
- **G2-180｜商店/特权**：元宝在角色档 Update 内先 Debit 钱包，随后存档提交失败不回滚（无 key 时丢元宝、权益未生效）；Prepare 先写权益但失败随 Update 丢弃。
- **G2-182｜隐居地/商店**：无隐居地 9 商人货架资产/拆分映射，相关入口走随机池，货架为空/错误。
- **G3-06｜钱包/商店**：仅元宝走 wallet.Ledger 流水；其余角色币直接改档无 ref/流水，模块间双账导致买卖对账不一致。
- **G3-22｜师门/商店**：新声望商人读 economy Balance("prestige")=角色档，而 social 将 prestige 写钱包角色桶；看不到钱包声望；title=false 按 docs/116 最新口径。
- **G3-112｜存档位/商店**：无 cundangwei 商品；archive.Service.Purchase 未接入 shop 购买链路，第二存档位无法购买。
- **G4-65｜商店/门派兑换**：currencies 仅 {id,count}，缺 number/name；客户端 `v.name..':'..v.number` 抛错（SS-01 未修）。
- **G4-67｜商店/续卷**：matters 池 12 件含 glczwanquanchongzhi001/002/003、skillpage 等非突破物品，`getBreakThroughItem` assert；yuanbao_num 恒 0、刷新价格不符；结算另见 G7-480。
- **G4-76｜商店/地图商人**：voucher_num 未当 jiaozi（该错已消），但 buy_trader_goods/buy_npc_goods 固定扣元宝+派生价、货架为随机池，未按官方货架 price/priceUnit 扣款。
- **G5-59｜商店**：新式 get_merchant_store_list/buy_merchant_goods 已读 storeConfig+goodsShelfConfig（85 组 1580 行），但 shownums/权重抽取/刷新/召回未实现，旧 get_npc_store_list/trader_store 仍未接官方货架。
- **G5-60｜商店**：新式 merchant 有库存/限购/purchasequantity；旧 NPC/trader 购买路径无库存/周期限购校验、固定发 1 件、不按 purchasequantity。
- **G5-62｜商店**：已读官方 exchangeStoreConfig 14 条与库存；currencies 缺 number/name（G4-65），meetThreshold 不识别 buildingmaterials 解锁条件（默认放行），donate/sgbpoint 与 social 钱包账分裂。
- **G5-65｜商店/师门**：易物堂读官方 barter 配置、05:00 日限、classlevel 门槛；成本逐币种独立 wallet Debit 无事务/回滚（部分扣料风险），收益只入 wallet 桶与 shop/contentfill 角色档账分裂（renown/donate）。
- **G5-66｜商店/师门**：固定货架已读；元宝刷新不扣费、不限次（官方 50×(次数+1)，首次/月卡免费未实现）；默认 menpai 缺失回 youxia 未回角色门派。
- **G5-68｜商店/师门**：已按 NPC→门派映射本门四档残页/真价/刷新费；shengwang 读 economy 角色档而非钱包，social 写入钱包 prestige 看不到；title/needSw 见 G5-74。
- **G5-69｜商店/师门**：meritTier 读 `_shop.merit.tier` 缺省最高档 104，不读 teacherbuild 109 建筑等级→shoplv 100..104；升级后不重建周货架。
- **G5-71｜商店**：三派映射表已修（wudu→wanling/xingxiu→tianlang/tianshan→xumiao），但仅 devote 使用；get_npc_store_list/trader_store 仍随机池、无 npcName。
- **G5-72｜商店**：get_npc_store_list 响应无 npcName 字段，merchant_config 资产未存姓名。
- **G5-73｜商店**：门派商人兜底仍 tagTrader 全局池每日哈希抽 10 件，会混入本派外道具，未实现仅本派残页/空列表兜底。
- **G5-75｜商店/铸剑谷**：无铸剑谷 duanzaocailiao1..22/fb18 货架资产，隐居地/铁匠货架与 Items.lua 属性回退未实现。
- **G5-76｜商店/铸剑谷**：无干将/莫邪 saleList 与 buy_huashan_goods 结算，展示价/扣款公式未实现。
- **G5-77｜商店**：trader_store/buy_trader_goods 不区分 22*cynpc/fb18sbnpc，均走随机池；华山严思雪未命中 storeConfig 10055。
- **G7-29｜商店/新式**：官方货架已接（85 组 1580 行），但未用 shownums/官方权重 Lottery、刷新费/召回/多组选择（仅取第一组），16 个商人货架 >24 行。
- **G7-137｜商店/旧式游商**：旧式游商仍 tagTrader 全局池按 gameDay 哈希抽 10 件、priceOf 2x/档位派生、is_buy 按 index%4 推算。
- **G7-138｜商店/新 NPC**：无货架映射 NPC 统一走同一随机 10 件与 priceOf 派生价，无身份收敛/官方价。
- **G7-140｜商店/黑市折扣**：黑市确定性抽 12 件、priceOf 2x/档位、discount 按 itemID%3 九折；未接官方 black_store_goods/conf_black_store/config_shop_discount。
- **G7-141｜商店/冥币商人**：冥币商人从 tagMingbi（16 件）每日哈希抽 8 件、priceOf 派生价，非官方 9 件固定货架。
- **G7-142｜商店/续卷**：续卷随机 6 件、统一 120×档位价、每日 3 次免费刷新；未按官方加权随机 4 件/价格表；buy_matters 见 G7-480。
- **G7-154｜商店/旧式游商影响面**：旧式/可交易 NPC 未逐个核实替换官方货架，统一落入随机 traderSpec 池（15 个确认 NPC 受影响）。
- **G7-156｜商店/新 NPC 影响面**：41 个确认新 NPC 同样走全局随机池，未接官方商品表。
- **G7-192｜商店/声望商人**：NPC→门派/本门残页/真价已实现；声望读角色档而非钱包（social 写钱包），门槛/扣减口径需统一。
- **G7-193｜商店/功绩**：仍从 `_shop.merit.tier` 读档，缺省最高 104，未读 teacherbuild 109 建筑等级。
- **G7-195｜商店/串派**：映射表无串派，但 NPC 商店路由未用映射，只有 devote 使用，且响应缺 npcName。
- **G7-196｜商店/兜底**：门派商人兜底仍随机池（tagTrader 24 件），未实现空列表兜底。
- **G7-197｜商店/华山·干将**：干将/莫邪 fb18sbnpc 无 saleList/货架与批量购买实现，商品键/价格未接。
- **G7-259｜商城/礼包**：限时礼包幂等与名士日领已实现；雅士藏经阁购买恒按 MoneyNumber 扣、不判 yashi/不打 9 折；名士每日 exp/pot 未入账（仅四币）。
- **G7-293｜商店**：currencies 仅 {id,count}，缺 number/name，客户端面板抛错；state 枚举已按解锁计算。
- **G7-294｜商店**：matters 池含非突破物品（glczwanquanchongzhi001-3/skillpage），getBreakThroughItem 查不到会 assert；isRefreshLimit 语义已正确。
- **G7-296｜商店**：领取接口服务端 Grants 物品并回 goods，客户端 doReward 又本地 addItemCount（非 HTTP）；`items` 上传覆盖下不形成稳定双发，但双端均发货、服务端与客户端短期计数不一致，违反单端统一；按规则应仅客户端入包则去掉 Grants。可确认的另一点：G7-377 刷新会清空已购待领。
- **G7-375｜商店**：黑市 buy_black_goods 不校验当日货架/库存，任意 catalog 商品按黑市价买入；多件一次 Debit 原子；matters 有 has() 校验但池错误。
- **G7-376｜商店**：get_jhms_reward 仅校验 yueka 并回 trans_id/days，不按 days 发四类货币也不扣费；get_jhms_desc 不计算 not_received_days。
- **G7-392｜钱包/物品**：元宝兑换返回 next_yuanbao=debited.Balance（剩余余额），客户端 HomelandModule 作下次花费/fee，二次点击会以余额为成本兑光；应返回下一次花费/0。
- **G7-469｜钱包/账本**：名绩门槛读 wallet sgbpoint（不是死本地字段），但门派兑换/商店写角色档 sgbpoint，跨账导致门槛恒 0、名绩不可领。

### P2（边界/一致性）

- **G0-37｜经济/价格**：服务端忽略客户端 `mark`（未采信），但未实现符惠印/符灵印折扣与免单资格重算；`get_goods*`/`buy_goods_3` 恒按全集原价。建议按角色存档重算 isDiscount/isFreeSingle。
- **G0-49｜支付/回归**：update_order_state/get_wx_order_info/get_game_product_info 已注册，但 `v1/createOrder`、`v1/queryOrder` 仍无路由。
- **G0-71｜商人**：无 priceSrc 字段，旧货车/黑市/冥币等派生价未标注 official/derived，也未固化白名单。
- **G0-72｜商人**：有官方 price 时优先，但无官方价按 100×档位、黑市/游商×2 推算，且行内无 priceSrc 标注。
- **G0-113｜登录/背包**：登录响应未下发 bag_level/warehouse_level（服务端可反查但未注入），重登可能显示错档。
- **G1-14｜支付/经济**：4 条支付缺口：update_order_state/get_wx_order_info/get_game_product_info 已非 404，但 v1/createOrder、v1/queryOrder 仍无路由。
- **G1-111｜神兵/背包**：发物品/一键神兵不校验背包与神兵格数上限，满包仍 AddItem 溢出（全服务端无容量校验）。
- **G2-35｜挂机/钱包**：客户端上传的小数 money 原样保留，role.Currency 对非整数返回 0，商店/家园显示碎银为 0；未 floor/归一。
- **G2-36｜钱包**：上传的负数角色币值不归零也不拒绝，余额可为负；无钱包对账 409，但显示/判定异常。
- **G2-170｜支付**：3/5 接口已有明确失败/成功，v1/createOrder、v1/queryOrder 仍无路由；未隐藏充值入口（单机产品决策待定）。
- **G3-25｜师门/背包**：全服务端无背包容量校验/满包错误码，任务/兑换物品一律 AddItem；客户端无法获「背包满」提示原因。
- **G3-88｜GM/物品**：addItemCount 不区分虚拟商品/货币与可实例化物品，可将货币键写入 items 堆叠，客户端查无模板。
- **G4-35｜协议/支付**：get_game_product_info/update_order_state/get_wx_order_info 已实现；v1/createOrder、v1/queryOrder 仍缺失（404）；签名覆盖随协议统一解密，无单独遗漏。
- **G4-92｜钱包/上限**：钱包账本写入夹 [0,1e12] 且 delta 同步；角色档非元宝货币 AddCurrency 不设上限，两侧仍可能分叉/超限。
- **G5-20｜钱包**：单笔/总额 >1e12 被静默夹取到 MaxValue，无法保留 2^53+1 精确值；与旧断言冲突，需产品定口径。
- **G5-30｜支付**：get_game_product_info 恒回 errcode1「商品不存在」，未按充值目录返回 goods.name/real_price/yuanbao/pay/enc_session 只读数据。
- **G5-74｜商店**：needSw 恒 0；time/total 用库存，未标注数据缺口，未复刻每日/总限与声望门槛。
- **G6-38｜协议/支付**：4 条支付缺口部分补齐；v1/createOrder/queryOrder 仍缺；local short-circuit 为乐观成功，需文档/开关约束。
- **G7-134｜商店/权重**：未实现官方 Lottery 加权无放回；weight 未读取，breaksr（shownums=4）下发全部 32 行。
- **G7-155｜商店/旧式商人候选**：对任意 npc_id 都返回随机 10 件（含未确认地图路由候选），存在给不可交易 NPC 凭空造货。
- **G7-157｜商店/新 NPC 候选**：未区分活动同名 NPC 与未确认候选，统一随机池；行为仍为造货。
- **G7-297｜商店**：名士每日福利按 gameDay 每日一次 + trans_id 收据 + 真入账（元宝/碎银/美誉/银票）；未发 title_receive_per_day 的 exp/pot 属性。
- **G7-416｜商店**：get_goods/get_goods_2 恒回 discount=1；无折扣应回 0/nil，有折扣回 0.9/0.8/0.6。
- **G7-471｜钱包/账本**：钱包写入统一夹 [0,1e12]，角色档非元宝写入无上限，仍可超限分叉。

### 建议的修复批次

1. **批 1（账面唯一与原子性）**：统一钱包唯一真源，把 `gongxiandian/sgbpoint/gbpoint/donate/renown/prestige/bmaterials/spcl/zhounianqin_jf` 等全部迁入同一钱包角色桶并让 shop/contentfill/social/miscextra/gm/economy 同源读写；钱包与角色档保存放入同一 SQLite 事务或统一回滚（G0-152、G1-87、G1-88、G2-33、G3-06、G4-94、G7-468、G7-469、G7-473）。
2. **批 2（发奖/扣款双端统一）**：修复续卷 buy_matters 写货币而非物品（G7-480）、货币类货架商品入钱包（G5-61）、门派兑换 currencies 补 number/name（G4-65、G7-293）、名士补领真发/扣费（G7-376）、礼包赠礼服务端发放（G7-481）、功勋领取双端发货统一（G7-296）。
3. **批 3（NPC/门派/隐居地货架接官方资产）**：让 `get_npc_store_list`/`trader_store`/`buy_npc_goods`/`buy_trader_goods` 全部走 `storeConfig+goodsShelfConfig` 并按身份/门派映射；补隐居地五类货架、铸剑谷 fb18、城市家具商、家具固定设施过滤、saleList 与 displaycurrency（G0-60~G0-72、G1-96/98/100、G2-182、G5-59~G5-77、G7-137~G7-197）。
4. **批 4（商城/特殊商品与幂等）**：注册 SERVICE_GOODS、REMAKE_GOODS、bf* 拜访商品、cundangwei（G0-54~56、G1-94/95、G3-112）；充值短路加订单号/每日上限/折扣兑现（G0-48、G4-72、G7-378）；功勋刷新保留已购不轮换（G7-377）；黑市/续卷货架校验（G7-375）；雅士藏经阁 9 折与名士 exp/pot（G7-259、G7-297）；discount 空值语义（G7-416）。
5. **批 5（边界与一致性）**：升级只收 cur+1（G0-110）；家园大门/对联按表价（G1-68）；背包容量校验（G1-111、G3-25）；名士/雅士/声望/功绩数据补齐与钱包来源修正（G3-22、G5-68/69/74、G7-192/193）；客户端上传小数/负数归一与 serverOwnedFields 补全（G2-35/36/40、G4-92、G7-471）；支付 v1/createOrder/queryOrder 与 get_game_product_info 契约（G5-30、G5-34、G6-38）。

