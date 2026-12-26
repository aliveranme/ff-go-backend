# 域 B（商店/商人/经济/钱包/物品/邮件/支付/回收）修复记录

## 统计

- 评估缺陷条目：**110**（`domain-B.md` 中 107 条「存在缺陷」+ 3 条「无法确认」）
- 已修复：**22**
- 记录-待决策：**67**
- 记录-不确定：**4**
- 待他域处理：**17**
- 暂缓：**0**
- 测试结果：`go test ./internal/modules/shop ./internal/modules/economy ./internal/modules/mailbox ./internal/modules/recycle ./internal/modules/payments ./internal/modules/miscextra ./internal/modules/mapshop ./internal/modules/miscsystems -count=1` → **197 passed, 0 failed**；`go build ./...` 通过。
- 内容快照：本次未修改 `assets/*.json` / `extensions/*.json` 与 `contentmeta/manifest.json`（未新增官方数据）。`go run ./tools/contentpack -check` 通过（102 files）；`go run ./tools/contentgen -check` 报 8 个快照缺 recipe/gap（首个 `shop/assets/devote_items.json`），为既有/并行遗留，与本次改动无关。
- 备注：本工作树已有其他工作流未提交改动（account/saves/homeland/challengemap 等），本次均在其基础上叠加，未回退。

## 架构要点

- 商店购买 (`shop.Service.purchase`)、经济货币写入口 (`economy.mutateCurrencies`/`upgrade_user_bag`/`exchange_yinpiao`)、易物堂购买 (`miscextra.BuySectSupportGoods`) 统一改为 `roledata.InTransaction` + `wallet.DebitInTx/CreditInTx/BalanceInTx`，角色档状态/收据/元宝流水同一 SQLite 事务提交或一起回滚。
- 货币类货品 (`economy.IsKnownCurrency`) 统一写角色档货币字段（元宝走钱包）；自创/改良道具 (`catalog itype=12`) 写 `_misc.prop`。
- 仓库列表与仓库写入口收敛到 `_economy.warehouse` 单账。
- 修复 `shop.state.pruneShelves` 误删当前货架节点的既有缺陷（该缺陷使所有货架库存/售罄无法落盘）。

## 变动文件（仅本域）

- `internal/modules/economy/{service.go,bagupgrade.go,exchange.go,warehouse.go,handler.go,extra_test.go,doc.go}`
- `internal/modules/shop/{service.go,state.go,handlers_market.go,handlers_sect.go,handlers_vault.go,merchant_handlers.go,devote_official.go,doc.go,handler_test.go,testutil_test.go,domain_b_regression_test.go}`
- `internal/modules/miscsystems/{official.go,mask.go,extras_test.go,doc.go}`
- `internal/modules/miscextra/{shop.go,doc.go,miscextra_test.go}`
- `internal/modules/payments/{module.go,module_test.go,doc.go}`

## 逐项处理表

| 编号 | 处理 | 改动文件 | 说明 |
|:--|:--|:--|:--|

| G0-37 | 记录-待决策 | — | 符惠印/符灵印折扣与免单资格需按角色存档字段重算；仓库缺民航/经脉印记对应的官方判定字段与规则，客户端 mark 仍只展示不采信。 |
| G0-40 | 待他域处理 | — | 根因在非本域模块: shenbing/service.go:404-450; shenbing/module.go:36（remove_yuanbao 金额取自 URL 路径，未按神兵加工/重铸业务价重算）。 |
| G0-46 | 记录-不确定 | — | 游字令 +10%、经验/潜能 +25%（日上限 2500）是否由客户端本地生效缺 dsc1 效果证据，需真机/抓包确认；到期时间与掌门令挂机已在相关域实现。 |
| G0-48 | 记录-待决策 | — | 单机免费短充是产品选择(G5-34 不适用)；客户端 check_pay_sign 只带 key/activity_id 不带 order_id，每次点击即新订单。每商品/每日上限、折扣兑现与客户端卡死反馈需产品定口径；本域未擅增自造上限。 |
| G0-49 | 已修复 | internal/modules/payments/module.go; module_test.go | /v1/createOrder 与 /v1/queryOrder 已挂显式失败信封（支付服务未配置/订单不存在），不再 404；真实支付通道见 G5-34 产品决策。 |
| G0-54 | 记录-待决策 | — | catalog 缺神兵加工/改名/快速结束/江湖狂欢 SERVICE_GOODS 官方条目与价格，仓库无对应官方快照，不能自造；待补官方抓包/配表。 |
| G0-55 | 记录-待决策 | — | 缺 shenbingchongzhu1..21 REMAKE_GOODS 官方商品键/价，需官方配表或抓包；shenbing 域 remove_yuanbao 价重算见 G0-40。 |
| G0-56 | 记录-待决策 | — | 缺 bf* 拜访商人官方商品键/价格数据，无官方快照。 |
| G0-60 | 记录-待决策 | — | 隐居地/铸剑谷 mapRole saleList、货架资产与 buy_huashan_goods 无官方快照；mapshop/doc.go 已记录缺口。 |
| G0-61 | 记录-待决策 | — | 铁匠程百炼寒髓/燃料货架官方数据缺失，无法从基线生成。 |
| G0-62 | 记录-待决策 | — | fb18 干将/莫邪 saleList 与货架资产缺失。 |
| G0-63 | 记录-待决策 | — | 旧 get_npc_store_list/trader_store 无 mapRole saleList/身份映射快照；新式 merchant 已用官方货架。 |
| G0-64 | 记录-待决策 | — | 旧 NPC 路由缺 displaycurrency/官方货架行，priceUnit 仍按元宝；新式 merchant 已用官方 currency。 |
| G0-66 | 记录-待决策 | — | 无货单旧式 NPC 仍走 tagTrader 随机池；缺逐 NPC 货架映射数据。 |
| G0-67 | 记录-待决策 | — | merchant_config 无城市家具商、旧 NPC 缺门派残页货架接入数据；银票消费口仍在工作范围外。 |
| G0-68 | 记录-待决策 | internal/modules/shop/merchant_handlers.go; domain_b_regression_test.go | 部分修复：新式商人按官方 shownums + weight 确定性抽取展示子集（基于重置周期 seed），售罄只隐藏；官方配置里仅 breaksr shownums=4，其余 -1=全展示。仍待决策：discount 等字段与多组货架/刷新数据缺口见 G7-416/G7-29。 |
| G0-69 | 记录-待决策 | — | 旧 buy_npc_goods/buy_trader_goods 仍用派生价+元宝；新式 buy_merchant_goods 已按官方行 price/currency 扣款。缺旧 NPC 官方货架数据。 |
| G0-70 | 记录-待决策 | — | 同一 NPC 两套路由需旧 NPC 到 storeConfig 映射表；merchant/merchant_config 已统一新式入口。 |
| G0-71 | 记录-待决策 | — | priceSrc 标注与官方/派生价白名单需产品确认输出契约；当前保持既有字段。 |
| G0-72 | 记录-待决策 | — | 缺官方价时的档位推算口径与 priceSrc 标注需产品/抓包确认。 |
| G0-76 | 记录-待决策 | — | spcl 双账根因在 festival/handlers_login.go:721-727, festival/state.go:139（待他域）；老农货架/种子绿肥商品缺官方 merchant 数据。 |
| G0-110 | 已修复 | internal/modules/economy/bagupgrade.go; extra_test.go | 强制逐档升级 (level==current+1)，拒绝 30->500 跳档；元宝扣款与角色档写入改为 roledata.InTransaction + wallet.DebitInTx 原子提交；补回归测试。 |
| G0-112 | 待他域处理 | — | 根因在非本域模块: saves/document.go:126-176; gm/service.go:93-165；economy/shop 已统一事务写，但钱包↔角色档投影需 saves/gm 域收敛。 |
| G0-113 | 待他域处理 | — | 根因在非本域模块: account/login_payload.go:59-91（登录响应未注入 bag_level/warehouse_level）；economy 可提供只读档位。 |
| G0-152 | 待他域处理 | — | 钱包唯一真源收敛跨 wallet/roledata/saves/gm/social/contentfill/festival 等非本域模块（social/teacher.go:117-124; contentfill/service.go:177-226; gm/service.go:93-165 写钱包 vs shop/economy 读角色档）；需架构级统一投影与对账，本波已把本域写路径改为单事务并保留唯一元宝钱包。 |
| G1-14 | 已修复 | internal/modules/payments/module.go; module_test.go | v1/createOrder、v1/queryOrder 已补显式失败路由；get_game_product_info/update_order_state/get_wx_order_info 原已实现。 |
| G1-68 | 待他域处理 | — | 根因在非本域模块: homeland/furniture.go:1294-1320; homeland/content.go:460-482（upload_map_extra 仍采信客户端 point 扣银票）。 |
| G1-87 | 待他域处理 | — | 根因在非本域模块: gm/handlers_currency.go:18-58; gm/service.go:93-165 写钱包角色桶，而 shop/economy 读角色档；需随 G0-152 统一。 |
| G1-88 | 待他域处理 | — | 根因在非本域模块: saves/document.go:126-176,498-537（serverOwnedFields 未含 yinpiao/money/meiyu/zongheng/spcl 等，上传可冲回扣款）。 |
| G1-94 | 记录-待决策 | — | SERVICE_GOODS 官方商品键/价缺快照（同 G0-54）。 |
| G1-95 | 记录-待决策 | — | bf* 拜访商品缺官方数据（同 G0-56）。 |
| G1-96 | 记录-待决策 | — | 旧 saleList/NPC 路径缺官方数据；新式 merchant 已用 display_currency。 |
| G1-98 | 记录-待决策 | — | 城市家具商/身份货架未接旧 NPC 路由，缺官方映射表。 |
| G1-100 | 记录-待决策 | — | 铸剑谷批量购买 buy_huashan_goods 与干将莫邪货架缺官方 saleList 快照。 |
| G1-111 | 记录-待决策 | — | 全服务端缺背包/神兵格容量满包错误码口径；客户端与服务端容器上限规则需产品/官方完整规则，本次 AddItem 货币路由未改容量语义。 |
| G2-33 | 记录-待决策 | internal/modules/economy/warehouse.go; internal/modules/shop/handlers_vault.go; shop/handler_test.go; testutil_test.go | 部分修复：新增 economy.WarehouseView，get_ckitems_list 改读 `_economy.warehouse`（与 beput/outgoing/del 同账），修复入库后列表为空；仍待决策/他域：homeland get_ckitems_list_by_uid 读 `_homeland.storage`(homeland/furniture.go:1328-1364) 与 roledata ckitems 容器迁移口径。 |
| G2-35 | 待他域处理 | — | 根因在非本域模块: saves/document.go:126-176; roledata/document.go:119-155（上传小数 money 未 floor 归一）。 |
| G2-36 | 待他域处理 | — | 根因在非本域模块: roledata/currency.go:10-64; saves/document.go:126-176（上传负数币值不归零/不拒绝）。 |
| G2-40 | 待他域处理 | — | 根因在非本域模块: saves/document.go:129-176,498（yinpiao/money 不在 serverOwnedFields，旧档可冲回商店扣款）；非元宝币种流水仍走角色档，账本收敛见 G0-152。 |
| G2-101 | 记录-待决策 | internal/modules/shop/service.go; domain_b_regression_test.go | 商城侧已改：itype=12 创作/改良道具写入 `_misc.prop`（不再进 items）；dailymisc add_prop 与 inheritskin use_improve_prop 两本账/回 zhaos 根因在非本域模块(dailymisc/handlers_debug.go:91-110; inheritskin/props.go:101-151) 待对应域。 |
| G2-139 | 已修复 | internal/modules/shop/handlers_market.go; devote_official.go; domain_b_regression_test.go | get_devote_list_by_yuanbao 复刻官方 50×(次数+1)、名士每日首次免费、必须 order_id 幂等；默认 menpai 取角色门派；get_devote_list 返回真实 need yuanbao。 |
| G2-170 | 已修复 | internal/modules/payments/module.go; module_test.go | v1/createOrder/queryOrder 显式失败；充值入口隐藏属单机产品决策（见 G5-34/G0-48 记录）。 |
| G2-180 | 已修复 | internal/modules/shop/service.go; domain_b_regression_test.go | shop.purchase 改为 roledata.InTransaction + wallet.DebitInTx/CreditInTx：角色档/收据/元宝权益一起提交或回滚，无 key 时不再丢元宝，Prepare 权益随事务回滚。 |
| G2-182 | 记录-待决策 | — | 隐居地 9 商人货架资产/拆分映射缺官方快照（同 G0-60）。 |
| G3-06 | 待他域处理 | — | 仅元宝走 wallet.Ledger 的跨模块双账收敛需 wallet/roledata/saves/contentfill/social 统一（contentfill/service.go:177-226; social/teacher.go:117-124）；本域商店购买已单事务、货币商品已写货币字段。 |
| G3-22 | 记录-待决策 | internal/modules/shop/handlers_market.go; prestige_handlers.go | 声望商人读取改为 prestige 字段；social 写钱包 prestige 的口径统一需产品/跨域决定（见 G0-152/G7-469）。 |
| G3-25 | 记录-待决策 | — | 同 G1-111：缺服务端满包容量校验与官方错误码口径。 |
| G3-88 | 已修复 | internal/modules/economy/handler.go; service.go; extra_test.go | 客户端 addItemCount 传钱包已登记货币键(含 yuanbao/amartial/skillUpItem)一律回 errcode1 且不动钱包/角色档；服务端可信 economy.AddItem 对货币键写角色档货币字段而非 items 堆叠；补回归测试。 |
| G3-112 | 待他域处理 | — | 根因在非本域模块: archive/module.go:18-19; archive/service.go:150-151（archive.Service.Purchase 未接入 shop）；catalog 无 cundangwei 官方商品数据。 |
| G4-12 | 记录-待决策 | — | wallet 固定 1e12 夹取/无 pending 状态的上限与优先级口径需产品决定，且 wallet 非本域。 |
| G4-35 | 已修复 | internal/modules/payments/module.go; module_test.go | v1/createOrder/queryOrder 已挂显式失败信封；签名随协议统一解密，无单独遗漏。 |
| G4-65 | 已修复 | internal/modules/shop/handlers_sect.go; domain_b_regression_test.go | 门派兑换 currencies 行补 name 与 number（保留 count 兼容），客户端 v.name..":"..v.number 不再抛错。 |
| G4-67 | 记录-待决策 | internal/modules/shop/handlers_market.go; domain_b_regression_test.go | matters 池已过滤为 skillUpItem* 突破续卷、购买扣当日库存、购买货币写入角色档；官方 skill_upgrade_matters_shop 权重/价格/刷新配置不在仓库，yuanbao_num/刷新价仍需官方数据。 |
| G4-72 | 记录-待决策 | — | 同 G0-48：单机免费短充产品决策，客户端契约无 order_id；每商品/每日上限与折扣兑现需产品定口径（account/handler_extra.go:477-553 非本域）。 |
| G4-76 | 记录-待决策 | — | 旧 buy_trader_goods/buy_npc_goods 仍固定元宝+派生价；缺旧 NPC 官方货架行 price/priceUnit。 |
| G4-92 | 待他域处理 | — | 根因在非本域模块: wallet/ledger.go:347-354; roledata/currency.go:22-48（钱包夹取与角色档非元宝无上限）。 |
| G4-94 | 记录-待决策 | internal/modules/economy/service.go; internal/modules/shop/service.go; internal/modules/miscextra/shop.go; extra_test.go; domain_b_regression_test.go | 部分修复：本域元宝/角色档写入改 roledata.InTransaction + wallet.*InTx（shop.purchase、mutateCurrencies、bagupgrade、exchange、miscextra 易物堂）原子提交/回滚并补测试；仍待他域 contentfill/service.go:200-257 多币种逐笔写入与共享货币所有权统一(G0-152)。 |
| G4-109 | 记录-不确定 | — | 原条目仅列编号未展开，需补齐 CSV 原始清单；商店幂等/货架/币种缺口已由其他条目覆盖。 |
| G5-20 | 记录-待决策 | — | wallet.MaxValue 1e12 夹取与 2^53+1 精确值口径与旧断言冲突，需产品定口径；wallet 非本域。 |
| G5-30 | 待他域处理 | — | 根因在非本域模块: diagnostics/module.go:78-89（get_game_product_info 恒回商品不存在，未按充值目录返回只读数据）。 |
| G5-59 | 记录-待决策 | internal/modules/shop/merchant_handlers.go | 新式 merchant 已按官方 storeConfig+goodsShelfConfig、shownums/weight 抽取与库存限购；多组货架轮换/刷新费/召回与旧 get_npc_store_list/trader_store 官方货架映射缺官方数据。 |
| G5-60 | 记录-待决策 | — | 新式 buy_merchant_goods 已有库存/限购/purchasequantity；旧 NPC/trader 路径缺官方货架数量/限购数据，固定 1 件未改。 |
| G5-61 | 已修复 | internal/modules/shop/service.go; merchant_handlers.go; handlers_market.go; domain_b_regression_test.go | 新增 grantGood：钱包已登记货币商品 (money/amartial/bmartial/dmartial/skillUpItemNN) 写角色档货币字段（元宝拒绝走物品），merchant/游商/黑市/续卷/礼包统一走该路径；merchant currencyList 补 itype=10 货币；补回归测试。 |
| G5-62 | 记录-待决策 | internal/modules/shop/handlers_sect.go; domain_b_regression_test.go | currencies 已补 name/number；buildingmaterials 累计捐献建材门槛与 donate/sgbpoint 钱包口径需跨域累计计数数据，暂未识别(默认放行)。 |
| G5-65 | 记录-待决策 | internal/modules/miscextra/shop.go | 部分修复：buy_sect_supportGoods 逐币种钱包扣款、renown/donate 入账与角色档次数状态改同一 roledata.InTransaction + wallet.*InTx，取消独立 Debit/Credit 循环；收益只入钱包与 shop/contentfill 角色档账分裂仍待共享货币统一(G0-152)。 |
| G5-66 | 已修复 | internal/modules/shop/handlers_market.go; devote_official.go; domain_b_regression_test.go | 贡献点商人刷新按官方 50×(次数+1) 扣元宝、名士每日首次免费、order_id 幂等；默认 menpai 取角色门派。 |
| G5-68 | 记录-待决策 | internal/modules/shop/handlers_market.go; prestige_handlers.go | 声望商人 shengwang 读取改为 prestige；social 写钱包 prestige 与 shop 读角色档口径需跨域统一（G0-152/G7-469）。 |
| G5-69 | 已修复 | internal/modules/shop/handlers_sect.go; domain_b_regression_test.go | meritTier 优先读 _teacherBuild building 109 等级 -> shop 100..104，再回落 _shop.merit.tier；升级后档位变化自动重建周货架；补回归测试。 |
| G5-71 | 记录-待决策 | — | 旧 get_npc_store_list/trader_store 未接 sect_sales_npcs 映射与 npcName，缺旧 NPC 官方货架映射快照。 |
| G5-72 | 记录-待决策 | — | merchant_config 资产未存 NPC 姓名，缺 mapRole/npc 名称快照；响应暂未加 npcName。 |
| G5-73 | 记录-待决策 | — | 旧门派商人兜底仍走 tagTrader 随机池；缺本派官方货架数据（devote 官方路径已固定货架）。 |
| G5-74 | 记录-待决策 | — | needSw 恒 0、time/total 用库存；声望门槛/每日总限的官方数据与字段口径需补快照。 |
| G5-75 | 记录-待决策 | — | 铸剑谷 duanzaocailiao1..22/fb18 货架与 Items.lua 属性回退缺官方资产。 |
| G5-76 | 记录-待决策 | — | 干将/莫邪 saleList 与 buy_huashan_goods 结算公式缺官方数据。 |
| G5-77 | 记录-待决策 | — | trader_store/buy_trader_goods 未区分 22*cynpc/fb18sbnpc，缺旧 NPC 到官方货架映射。 |
| G6-38 | 记录-待决策 | internal/modules/payments/module.go | v1/createOrder/queryOrder 已显式失败；local short-circuit 乐观成功的开关/客户端反馈与充值入口隐藏需产品定口径。 |
| G7-29 | 记录-待决策 | internal/modules/shop/merchant_handlers.go; domain_b_regression_test.go | 部分修复：shownums+weight 加权无放回子集已实现（重置周期 seed 确定）；仍待决策：多组货架轮换/刷新费/召回缺官方刷新配置。 |
| G7-134 | 已修复 | internal/modules/shop/merchant_handlers.go; domain_b_regression_test.go | 实现官方 Lottery 语义的确定性加权无放回抽取并按 shownums 限额（breaksr=4 不再下发全部 32 行）。 |
| G7-137 | 记录-待决策 | — | 旧式游商仍 tagTrader 全局池；缺旧游商官方货架数据。 |
| G7-138 | 记录-待决策 | — | 无映射旧 NPC 仍统一随机池；缺官方身份货架映射。 |
| G7-140 | 记录-待决策 | internal/modules/shop/handlers_market.go | 黑市购买已校验当日货架且 number==1；black_store_goods/conf_black_store/config_shop_discount 官方配置缺失，抽池/折扣口径仍派生。 |
| G7-141 | 记录-待决策 | — | 冥币商人 9 件固定货架/价格官方配置缺失，仍 tagMingbi 抽 8 件派生价。 |
| G7-142 | 记录-待决策 | internal/modules/shop/handlers_market.go; domain_b_regression_test.go | 续卷池已过滤为突破续卷、购买扣库存且货币真实入账；官方加权 4 件/价格表/刷新费用配置缺失（skill_upgrade_matters_shop、skill_upgrade_shop_update_config）。 |
| G7-154 | 记录-待决策 | — | 旧式/可交易 NPC 缺官方货架映射快照。 |
| G7-155 | 记录-待决策 | — | 任意 npc_id 随机造货问题需官方可交易 NPC 白名单/货架映射。 |
| G7-156 | 记录-待决策 | — | 41 个新 NPC 官方商品表缺失，未接官方货架。 |
| G7-157 | 记录-待决策 | — | 编辑候选同名 NPC 与未确认候选缺官方区分数据。 |
| G7-192 | 记录-待决策 | internal/modules/shop/handlers_market.go; prestige_handlers.go | 声望商人显示改为读 prestige；social 写钱包 prestige 的口径统一待跨域决策。 |
| G7-193 | 已修复 | internal/modules/shop/handlers_sect.go; domain_b_regression_test.go | 同 G5-69：功绩档位读 teacherbuild 109 建筑等级。 |
| G7-195 | 记录-待决策 | — | NPC 商店路由未使用 sect_sales_npcs 映射，响应缺 npcName；缺旧 NPC 映射数据。 |
| G7-196 | 记录-待决策 | — | 旧门派商人兜底随机池未改空列表兜底；缺官方货架映射数据。 |
| G7-197 | 记录-待决策 | — | 干将/莫邪 fb18sbnpc 无 saleList/货架与批量购买实现（同 G5-76）。 |
| G7-259 | 待他域处理 | — | 雅士藏经阁折扣/购买在 activity/sutra.go:236-266（域A已修 G3-65）；名士每日 exp/pot 是否客户端本地入账见 G7-297 不确定。 |
| G7-293 | 已修复 | internal/modules/shop/handlers_sect.go; domain_b_regression_test.go | 同 G4-65：currencies 补 name/number。 |
| G7-294 | 已修复 | internal/modules/shop/handlers_market.go; domain_b_regression_test.go | matters 池按 skillUpItem* 过滤，非突破物品不再上架；matters_list/goods_list 全部可被 getBreakThroughItem 解析；购买扣当日库存。 |
| G7-296 | 已修复 | internal/modules/shop/handlers_sect.go; handler_test.go | get_merit_goods 去掉服务端 Grants，只核销 purchased 并回 goods（由客户端 doReward 本地入包），避免双端发货；刷新清 purchased 已由 G7-377 修复。 |
| G7-297 | 记录-不确定 | — | 官方 getYuekaReward 只发 yuanbao/meiyu/yinpiao（家园另加银票），title_receive_per_day 的 money/exp/pot 仅为展示字段；是否客户端本地入账需真机确认。 |
| G7-375 | 记录-待决策 | internal/modules/shop/handlers_market.go; state.go; domain_b_regression_test.go | 部分修复：黑市购买校验每件商品在当日货架、number==1 且按服务端价扣元宝；另修复 state.pruneShelves 误删当前货架节点导致货架库存/售罄不落盘。仍待决策：黑市库存扣减/售罄与官方 black_store_goods/conf_black_store 配置未接，见 G7-140。 |
| G7-376 | 记录-待决策 | — | get_jhms_reward 补领需月卡购买起始/已领记录(tbl_month_product/tbl_reward)与每日 14 次补领配置；get_jhms_desc not_received_days 缺购买历史，未移植前不猜。 |
| G7-377 | 已修复 | internal/modules/shop/handlers_sect.go; domain_b_regression_test.go | 刷新前拒绝已购未领(purchased>0)与周次数耗尽；刷新只重抽货架并保留 bought 周计数/不丢已购记录；补回归测试。 |
| G7-378 | 记录-待决策 | — | 同 G0-48/G4-72：单机免费短充产品决策；无 order_id 幂等键、每商品/每日上限、折扣兑现与客户端 errcode0 卡死反馈需产品/客户端配合。 |
| G7-389 | 记录-待决策 | internal/modules/economy/handler.go; service.go; extra_test.go | update_currency_by_type 已复刻官方 _all_currency 白名单(拒 zongheng)与银票 addType/200 上限，addItemCount 货币键已拒绝；仍待决策：add_currency_number 的 currency_info_config 事件表缺失、addItemCount 对非货币物品仍信任客户端，需全链路来源校验与协议调整。 |
| G7-392 | 已修复 | internal/modules/economy/exchange.go; extra_test.go | 元宝兑换 next_yuanbao 改回下一次弹窗花费 CurrencyCostYB(5)（不再回剩余余额），票据兑换回 0；重放凭据同步保存下次花费；兑换改 InTransaction 原子。 |
| G7-416 | 记录-不确定 | — | 审计称 discount=1 被客户端当九折角标，但 Python 客户端注记明确 discount switch 中 1=无折扣图，二者冲突需真机确认；未改响应语义。 |
| G7-468 | 已修复 | internal/modules/miscsystems/official.go; extras_test.go | add_zhounian_jifen 改写角色档 zhounianqin_jf（与活动商店/add_currency 同键），不再写旧键 zhounianjf；补同账消费回归测试。 |
| G7-469 | 待他域处理 | — | contentfill/service_sect.go:113-121 与 social/teacher.go:117-124 读钱包 sgbpoint/prestige，而 shop/handlers_sect.go 门派兑换写角色档；本域已补 currencies 字段，账本统一需 contentfill/social/saves 与 shop 同口径决策。 |
| G7-471 | 待他域处理 | — | 同 G4-92：wallet/ledger.go:347-354; roledata/currency.go:22-48。 |
| G7-473 | 记录-待决策 | internal/modules/economy/service.go; internal/modules/shop/service.go; internal/modules/miscextra/shop.go; extra_test.go; domain_b_regression_test.go | 部分修复：同 G4-94，本域元宝钱包与角色档改同一 InTransaction + wallet.*InTx，补角色档失败钱包回滚测试；仍待他域 contentfill/service.go:200-257 与共享货币账收敛。 |
| G7-480 | 已修复 | internal/modules/shop/service.go; handlers_market.go; domain_b_regression_test.go | grantGood 将 skillUpItem/续卷等货币类货品写角色档货币字段而非 AddItem；matters 池过滤非突破物品并扣库存；补回归测试。 |
| G7-481 | 已修复 | internal/modules/miscsystems/mask.go; extras_test.go | receive_payMask_gift 在同一 updateState 内把 shoplist 键解析为 itemId 并服务端真实发放（货币写角色档、物品进背包），与领取标记原子提交；补回归测试。 |

## 测试与构建备注

- `go build ./...`：通过（构建过程中曾短暂遇到并行工作流修改中的 `internal/modules/challengemap/module.go` 未编译完，随后该工作流补全后复跑通过，未修改该模块）。
- `go test` 覆盖的非本域回归：`go test ./internal/modules/... -count=1` → **924 passed in 51 packages**（包含共享 `economy.AddItem` 货币路由改动后的全部模块）。
