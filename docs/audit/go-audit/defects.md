# Go 服务端审查 · 存在缺陷清单（按优先级）

> 来源：域 A–F 审查报告（共 409 条，P0 76 / P1 214 / P2 119；含重复根因条目）。原始明细见各 `domain-X.md`。


## P0（76 条）

### 域 A（10）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G2-43 | 钱包/活动 | internal/modules/miscextra/shop.go:13-88; internal/modules/miscextra/state.go:21-27,174-183 | ExchangeYashi 只校验 st.Yashi.Point 不校验 yashi_expired_time/雅士身份，且新角色预置 1000 额度，未开通雅士即可兑换残页/凝神丹；response 的 yashiExpiredTime 仍恒 0。 |
| G2-48 | 活动/面具 | internal/modules/miscsystems/mask.go:383-443; internal/modules/miscsystems/service.go:177-182 | mask_upgrade 直接信任客户端 params 金额：amount 允许 0 且不校验面具 id/等级/官方成本，传 [[7,0]] 即零成本成功；condPrestige 又用 ledger.Balance 读声望 (实账在角色档) 恒 0。 |
| G2-63 | 活动/面具 | internal/modules/miscsystems/mask.go:112-218 | 特殊制作 condSPCL 只用客户端 spCost 校验/扣款，配置 makecondition 的 amount 未校验；传 spCost=0 可免费制作特殊面具并建赠礼记录。 |
| G4-79 | 活动/钱包 | internal/modules/miscsystems/official.go:168-171,524-552; internal/modules/festival/handlers_user.go:194-200; internal/modules/shop/handlers_vault.go:665-700 | 活动积分仍多本账：add_zhounian_jifen 写 zhounianjf，商店/活动商店读 zhounianqin_jf，日历读 calendar.point；且 shop add_currency 未按官方校验 type/number 白名单/每日上限，shop_id 传任意已登记币种即可直接增发（含 yuanbao），属高危经济缺陷。 |
| G7-43 | 活动/醒梦 | internal/modules/dreamworld/service.go:440-492,584-590 | FloorComplete 对任意 cFloor 仅按 run+floor 去重就 FloorTimes++/MaxFloor=max，循环上报 1..14 即可通过 Settlement 的 FloorTimes>=floor 校验，伪造 wakingPoint/醒梦奖励；无不小于 1 秒推进间隔与 nextFloor 授权。 |
| G7-63 | 活动/兑换券 | internal/modules/festival/handlers_login.go:851-876 | voucher 只要求非空字符串且未用过，任意新券码首次即真入 88 元宝；无官方券码白名单/面额配置，可无限刷元宝。 |
| G7-164 | 活动/醒梦 | internal/modules/dreamworld/service.go:440-492,584-590 | 未实现 nextFloor 顺序与 1 秒推进间隔：可连续上报 1..14 后结算，伪造楼层/醒梦奖励。 |
| G7-366 | 每日/观影/杂项 | internal/modules/miscsystems/mask.go:383-443; internal/modules/miscsystems/service.go:177-182 | mask_upgrade 校验余额但不校验面具 id/等级/官方成本，params 可传 0 成本解锁；condPrestige 用 ledger 读声望恒 0 导致正常玩家失败。 |
| G7-404 | 活动 | internal/modules/festival/handlers_events.go:517-575 | 年兽领奖键为 rid_giftId 且多选档可分别领不同 giftId，同一档多次领奖；非法 giftId 回落首档也按选择键记账。 |
| G7-510 | 日切/周期 | internal/modules/account/handler_extra.go:562-600; internal/modules/account/module.go:189; internal/modules/dailymisc/handlers_misc.go:92-121 | 签到日期已改服务端校验，但 delete_login_yuanbao_cache 无生产门禁直接清当日 login 账，任意玩家可反复领取登录 exp/gold。 |

### 域 B（16）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-48 | 支付 | `internal/modules/account/handler_extra.go:477-553`; `miscextra/local_recharge.go:155-186,234-287` | 本地短路当场发元宝/30 天特权；仅当客户端带 order_id 时才幂等，客户端契约（key、activity_id）不带时每次点击重复发放，无每日/每商品上限。 |
| G0-110 | 背包/升级 | `internal/modules/economy/bagupgrade.go:33-130`; `economy/state.go:140-174` | 档位反查取 max(存档格数,state) 不降级，但只校验 level>current 未强制 cur+1：请求 1094 只扣 5M 即可从 30 格跳到 500 格，绕过逐档费用。 |
| G0-152 | 经济/钱包 | `internal/modules/economy/service.go:197-219,483-579`; `contentfill/service.go:177-226`; `social/teacher.go:117-124`; `miscextra/service.go:91-135`; `gm/service.go:93-165`; `shop/s | 钱包账本未成为唯一真源：角色档与 wallet 角色桶并行，gongxiandian/sgbpoint/donate/renown/prestige/gbpoint/bmaterials/spcl 跨模块读写不一致，A 模块到账 B 模块看不到。 |
| G1-87 | GM/经济 | `internal/modules/gm/handlers_currency.go:18-58`; `gm/service.go:93-165`; `economy/service.go:197-219`; `shop/service.go:158-195` | test_currency 已支持 set/add 并即时写钱包角色桶/返回余额，但 shop/economy 读角色档，GM 给 money/yinpiao/gongxiandian 等加钱商店/家园不可见。 |
| G1-88 | 经济/协议 | `internal/modules/saves/document.go:126-176`; `shop/service.go:158-195`; `homeland/land.go:379-389` | 无上传/下发对账，`serverOwnedFields` 未含 yinpiao/money/meiyu/zongheng/spcl 等；服务端在角色档扣除的货币可被客户端旧档上传冲回。 |
| G2-33 | 背包/家园 | `internal/modules/economy/warehouse.go:55-225`; `shop/handlers_vault.go:270-337`; `homeland/furniture.go:1328-1364`; `roledata/items.go:195` | 仓库三本账：`_economy.warehouse`（beput/outgoing）、`get_ckitems_list` 读角色档 ckitems、`get_ckitems_list_by_uid` 读 `_homeland.storage`，互不同步，入库后列表为空。 |
| G4-72 | 商店/充值 | `internal/modules/account/handler_extra.go:477-553`; `miscextra/local_recharge.go:155-186,234-287` | 充值/特权短路仅 order_id 存在时幂等；客户端契约不带订单号，每次点击重复发放元宝/续期 30 天，无每商品/每日上限。 |
| G4-94 | 钱包/原子性 | `internal/modules/economy/service.go:479-579`; `shop/service.go:24-25,173-187`; `contentfill/service.go:200-257`; `miscextra/shop.go:336-383` | 元宝钱包与角色档不同事务：钱包先扣/先加成功后角色档失败不回滚；contentfill/miscextra 多币种逐笔 wallet 写入无事务/补偿，可部分扣款或白拿。 |
| G5-61 | 商店 | `internal/modules/shop/handlers_market.go:422`; `shop/merchant_handlers.go:205-211` | 货币类货品（itype 3/10: money/amartial/bmartial/dmartial/skillUpItem）均走 role.AddItem 进背包，未写角色档/钱包货币字段，购买后货币不可用。 |
| G7-377 | 商店 | `internal/modules/shop/handlers_sect.go:209-263` | isRefresh 扣 100 元宝并换货，但清空 purchased/bought：已购未领奖励丢失、周限购重置；未按固定货架只清 sold。 |
| G7-378 | 商店 | `internal/modules/account/handler_extra.go:477-553`; `miscextra/local_recharge.go:155-186,234-287` | 短路回 errcode=0（客户端可能卡死），每次点击免费续 30 天/加元宝（无订单号/日限），无折扣兑现。 |
| G7-389 | 钱包/物品 | `internal/modules/economy/handler.go:132-247`; `economy/service.go:229-350,155-196` | update_currency_by_type/add_currency_number/addItemCount 信任客户端币种/数量/物品清单（除 guajiTask 白名单），可任意铸已注册币/发物品；无来源校验。 |
| G7-468 | 钱包/账本 | `internal/modules/miscsystems/official.go:148-183`; `shop/handlers_vault.go:689-706`; `festival/handlers_user.go:158-221` | `add_zhounian_jifen` 写 `_misc.jifen` 与角色档 `zhounianjf`（旧键），而 festival 商店/`add_currency` 读角色档 `zhounianqin_jf`；两本互不相通的账，奖励与消费不可见。 |
| G7-473 | 钱包/账本 | `internal/modules/economy/service.go:479-579`; `shop/service.go:24-25,173-187`; `contentfill/service.go:200-257`; `miscextra/shop.go:336-383` | 钱包写入先于角色档保存且失败不回滚；多币种扣款逐笔非事务；可少扣/白拿/丢失。 |
| G7-480 | 物品ID | `internal/modules/shop/handlers_market.go:740-784`; `shop/extensions/catalog.json` | buy_matters 用 role.AddItem 发放 skillUpItem（服务器货币），未写 currency 字段，zhao_upgrade 扣不到；池还含非突破物品 assert 风险。 |
| G7-481 | 物品ID | `internal/modules/miscsystems/mask.go:270-335`; `miscsystems/extensions/miscsystems.json` | receive_payMask_gift 只标记领取并发回 shoplist 键 400001/400002/400005，服务端不发放；客户端 GoodsHelper 对 itype 6/10 no-op，奖励丢失。 |

### 域 C（11）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-85 | 家园/大门 | `homeland/furniture.go:1296-1324` | `upload_map_extra` 直接采信客户端 `point`（允许 0），未按 `home.json` 大门 `doorcost`/对联 `cost` 服务端算价，可 0 价改造大门/对联。官方 PHP MapController::uploadMapExtra 同样采信客户端 point，本条属私服加固要求。 |
| G0-91 | 家园/地税 | `homeland/furniture.go:1135,1145,665-677` | 地税币种仍写死 `pay_unit="yuanbao"`，事务扣款默认元宝；单机/无充值账号元宝为 0 时缴税必败，按本条目应统一银票。注意官方 PHP Affair.php:249 也写 yuanbao，Python 改银票属单机适配扩展，需明确取舍。 |
| G3-49 | 师门/幂等 | `economy/handler.go:227-232`; `economy/service.go:350-420` | 服务端未解析 `record_id`、无任何幂等键；同秒/重放请求每次都再次发奖（与 G3-52 同根）。 |
| G3-52 | 师门/幂等 | `economy/service.go:350-420`; `economy/handler.go:227-232` | `grantAddType` 只对 `taskN` 去重；`guajiTask` 无幂等键，重复 POST 可重复领取 prestige（每次上限 5000）/yinpiao（单次上限 100 万）。 |
| G4-139 | 家园/事务 | `homeland/furniture.go:246-320,1237-1324`; `homeland/store.go:363-468` | 地皮/家园写虽经 `landMu`+角色事务串行，但除 putin/remove 外均不校验 `ver`、无幂等键；重试可重复扣银票（同 G7-343）。 |
| G7-67 | 社交/好感 | `social/social.go:117-189,192-203` | `send_gift` 直接采信客户端 addIntimacy/addPrestige 并加钱包声望，不扣送礼人物品；可伪造数值刷声望/亲密度。 |
| G7-258 | 师门/加速 | `contentfill/service_teacher.go:403-426` | 扣元宝顺序正确、回包含 cost；但幂等键含 `UnixNano`，客户端重试/连点会重复扣 50 元宝。 |
| G7-343 | 家园/房契/家具 | `homeland/furniture.go:246-320,1296-1324,1237-1292`; `homeland/store.go:363-468` | 仅 putin/remove 校验 `ver`；transform/upload_map_extra/restore/update_home_attr/buy_homeland 等不校验 ver 且无幂等键，重试/连点会重复扣银票或重复托管/购房。 |
| G7-381 | 社交/邮箱 | `social/social.go:126-139,165-175`; `social/service.go:97-114` | 白名单已含静心丸/潜能丹/门派礼物（前半修好）；但 `num` 仅下限 1 无上限、不扣送礼人背包，收礼人按客户端 num 入物品，可自送/互送刷任意数量商品。 |
| G7-384 | 社交/邮箱 | `social/social.go:149-157,177-203,274-308` | `add_user_prestige/send_gift` 直接采信客户端增量并立即加钱包声望；每日上限只计算 `upper` 不截断，可无上限刷声望。 |
| G7-440 | 家园/房契/家具 | `shop/handlers_vault.go:270-337`; `homeland/furniture.go:1328-1421`; `economy/warehouse.go:50-296` | 仓库三套存储分裂：`get_ckitems_list` 读角色档 `ckitems`，`upload/get_client_data/get_ckitems_list_by_uid` 读写 `_homeland.storage`，`beput/outgoing/del_ckitems` 写 `_economy.warehouse`；列表与存取互不可见，uid 参数也被忽略，存在物品丢失/重复风险。 |

### 域 D（15）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G2-148 | 经脉/存档 | internal/modules/meridian/imprintings.go:242-333；internal/modules/saves/document.go:129-161 | P0：经脉印记镜像未接入存读档：reconcileImprintings 仅单测调用（全仓无生产调用者），serverOwnedFields 也未含 m_meridianImprintings/_meridianImprintMirror；旧档/备份上传可把 mPageList 清空且服务端无法补回 → 丢档。建议：在保存上传/下载/导入路径调用 SyncImprintings（导入 authoritative=true，普通上传 fa |
| G3-55 | 挑战地图/账本 | internal/modules/miscextra/extras.go:445-530；客户端 ChallengeClearTimes.lua:105 | P0：get_challengemap_task_reward 服务端 grantItem 真发物品同时把 reward 数组返回；客户端 ChallengeClearTimes:105 又 fromNetworkGrantGoods 本地再发一次，无去重标记，双账本/可能双计。建议：服务端只发一次并以服务端账为权威，回包不含可二次发放的 reward 或增加已发标记；与客户端统一单一发奖方。 |
| G3-109 | 传承/存档 | internal/modules/savetransfer/snapshot.go:35-138；internal/modules/savetransfer/progress_store.go:34-97 | P0：传承已切槽但客户端未下载窗口内，v2 导出只含 account_slots 对应 role_saves，不含待下载 pending 继承人的 role_saves/第二元素与传承链，迁移后备份缺新角色 → 丢档。建议：导出并入 pending nextRole.roleData/roleSecond 与 lineage/heirs，并清洗 nextRole/heir。 |
| G3-110 | 传承/存档 | internal/modules/savetransfer/snapshot.go:35-138；internal/modules/savetransfer/progress_store.go:20-97 | P0：v2 导出/导入只覆盖角色档、钱包、邮箱、账户元数据；inheritskin_chain/theme/wash_record 与 lineage 前世快照未随包迁移，迁移后传承历史/皮肤/任务/道具/书案记录丢失 → 丢档。建议：把继承链、皮肤账、任务账、道具账与前世快照纳入迁移包。 |
| G4-110 | 地图 | MAP-08=G7-349 已对齐；MAP-09=G7-350（internal/modules/intelligence/service.go:84-216）；MAP-13=G7-354 已对齐 | P0：合并项中 MAP-09 仍开放：情报购买价格/币种由客户端上行，可 0 元购买（详见 G7-350 P0，建议按模板重算价格并服务端扣款）；MAP-08 冥币/美誉价格与货架校验、MAP-13 OR 条件已对齐。 |
| G4-120 | 挑战/副本 | internal/modules/challengemap/service.go:221-258,265-368 | P0：匆匆了事资格/一次一单已收紧，但 Award 仍按 def.Resources() 发整档服务端资源并 st.Finished++，未用 CleanID 降为基础奖励、也未禁止增加通关计数；重复扫荡可刷资源/通关数。建议：finish_type=2 使用 CleanID 的奖励档（仅基础奖励），不增加 finished，保留 pending_award 一次一单。 另：Award 在第二次状态提交前就 grantResources |
| G4-122 | 挑战/奖励 | internal/modules/challengemap/service.go:265-368,371-395；客户端 ChallengeMapSystem.lua:557-577 | P0：award 的 type=2 只回 isEmail 文案/标志，不调用 mailbox 投递；客户端 getAward 在 grantAwardType==2 时跳过 Loc_Item（ChallengeMapSystem.lua:563-566），award_list 中 type=1 本地物品既未入包也无邮件，确定性丢失。服务端资源 rsesources 虽直接入账，但本地物品奖励丢失。建议：type=2 真调 mailbox |
| G7-188 | 传承/存档 | internal/modules/inheritskin/inherit.go:344-348,490-531；internal/modules/savetransfer/snapshot.go:35-138 | P0：roleData 拆包、heirName、第二元素 tail 已处理；但 savetransfer v2 快照不含待下载 pending 继承人档与传承链，切槽窗口导出会缺新角色/第二元素 → 丢档。建议：导出时并入 pending heir 与 chain/lineage 表。 |
| G7-278 | 论剑/挑战/梦境 | internal/modules/challengemap/service.go:221-258,265-368 | P0：is_customs 资格、pending 一次一单已实现，但匆匆了事仍按 def.Resources() 发整档奖励并增加 finished（与 G4-120 同），可反复扫荡集资源/刷通关数。建议：按 CleanID 只发基础奖励、不增 finished。 |
| G7-279 | 论剑/挑战/梦境 | internal/modules/challengemap/service.go:265-368,371-395；客户端 ChallengeMapSystem.lua:557-577 | P0：同 G4-122，grant_type=2 未真实发邮件；客户端 type=2 分支不执行 addItemCount，award_list 中 Loc_Item 奖励丢失。建议：服务端用 mailbox 投递并核对回包 msg。 |
| G7-288 | 地图/杂项 | internal/modules/shop/handlers_vault.go:660-717；internal/modules/economy/service.go:681-700；internal/modules/festival/handlers_user.go:166-208；internal/modules/miscextra/official.g | P0：礼券/活动积分账本已统一到 economy/wallet，兑换会校验并扣减；但 add_currency 仍采信客户端 number 且负数走 remove 时被 scaleAmount 二次取反成加款（Amount=-n、sign=-1 → +n），任意客户端可给自己加 zhounianqin_jf 积分再兑换商品，属经济漏洞。建议：负数取绝对值调用 remove（或拒绝负 number），给 add_currency 加来源/ |
| G7-319 | 论剑/挑战/梦境 | internal/modules/biwu/state.go:200-237；internal/modules/biwu/service.go:1159-1170,1202-1343 | P0：周切换时 LastWeekSort 取上次 LastSort 快照且 <=0 时默认 1，未按最终榜单固化名次；未开榜或没算过榜的高人气角色可能按第 1 名领取奖励，奖励虚高/多领元宝。建议：周切换时固化最终榜单名次，缺失名次按实际垫底或拒绝领取，不得默认 1。 |
| G7-327 | 拳脚 | internal/modules/fist/service.go:303-316,432-434；internal/modules/fist/assets/tasks.json（cdType=3 共 51 条） | P0：taskState/FinishTask 只处理 CDType==2，cdType=3（Fixed cd=[3,week,...]）的 51 条任务不写 CDEnd、无冷却，可无限重复领奖。建议：按 cd=[类型,周/日,时,分,秒] 计算下次刷新写入 CDEnd，并与 Interval 共用判定。 |
| G7-350 | 地图/杂项 | internal/modules/intelligence/service.go:84-119,126-216 | P0：upload_intelligence_data 把客户端上行的 currency_type/price 直接存进当日账，buy_day_intelligence 按该值扣款；currency_type 0/1 直接免费、price=0 也免费，改包即可 0 元购买情报。建议：服务端保存模板 id 并按模板表重算 price/currency_type，校验 currency_type∈{1,2,3} 且 price>0，扣款走钱 |
| G7-355 | 地图/杂项 | internal/modules/shop/service.go:111-243 | P0：purchase 在 roledata.Update 内先 ledger.Debit 元宝，再做角色扣款/发放/落盘；后续步骤或保存失败时没有失败补偿，只依赖同一请求键重试，可能短时/长期钱货分离。建议：角色档失败时逆序回滚钱包流水（或改用同事务/outbox），sold 账与成功一起提交。 |

### 域 E（23）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G1-03 | 存档/角色 | internal/modules/account/handler.go:116-140；internal/modules/saves/store.go:154-176,199-214 | create_role 只分配新 userid 并 SetActiveRole，不重置当前槽、不归档/删除旧角色；新档首传走 firstFreeSlot 且未校验 slots_bought，可能落到未购买槽位并使存档列表看不到新角色。应按 active 槽换 role_id、清当前角色态并留备份（官方 UserController:createRole 131+ 会 isdeleted 旧角色）。 |
| G1-05 | 存档/角色 | internal/modules/saves/handler.go:77-185；internal/modules/mailbox/store.go:1-260（未调用） | upload_user_file_3/chongzhi/3 被当作普通存档处理，未按官方 UserController.class.php:1584-1592 先查未领取附件并回 errcode=7/8。当前不会拒绝重置：create_role 新角色使用新 userid，旧角色邮箱不迁移/不可达，未领附件遗留旧角色（后续若清档/删旧角色即永久丢失）；应补未领附件闸并明确 reset 语义。 |
| G1-08 | 存档/导出导入 | internal/modules/savetransfer/service.go:130-233；internal/modules/savetransfer/module.go:148-159；internal/modules/saves/handler.go:145-185 | 导入直接替换 SQLite，无 import_pending/receipt 标记与响应字段；客户端本地旧档重启后仍会先上传，而 upload 会把该旧角色置回 active，导入结果被打回/丢档。应按 Python 语义下发待恢复标记、拦截旧档上传并要求重新下载后解除。 |
| G2-04 | 存档 | internal/modules/account/handler.go:116-140；internal/modules/saves/store.go:154-176,199-214 | create_role 只分配新 userid 并 SetActiveRole，不重置当前槽、不归档/删除旧角色；新档首传走 firstFreeSlot 且未校验 slots_bought，可能落到未购买槽位并使存档列表看不到新角色。应按 active 槽换 role_id、清当前角色态并留备份（官方 UserController:createRole 131+ 会 isdeleted 旧角色）。 |
| G2-07 | 存档 | internal/modules/account/handler.go:116-140；internal/modules/account/login_payload.go:45-56；internal/modules/shop/state.go:242-271 | 重置走 create_role 新建 userid，未把账号级月卡/雅士/包月分身符等付费权益与 _shop.orders 回执转移到新角色；新角色 _shop 为空会丢付费权益与购买幂等记录（官方 createRole 会搬月卡/奖励记录）。 |
| G2-11 | 存档 | internal/modules/savetransfer/service.go:130-233；internal/modules/savetransfer/module.go:148-159；internal/modules/saves/handler.go:145-185 | 导入直接替换 SQLite，无 import_pending/receipt 标记与响应字段；客户端本地旧档重启后仍会先上传，而 upload 会把该旧角色置回 active，导入结果被打回/丢档。应按 Python 语义下发待恢复标记、拦截旧档上传并要求重新下载后解除。 |
| G2-15 | 存档 | internal/modules/saves/handler.go:78-79,145-155；internal/modules/account/store.go:263-277 | upload handler 直接取请求头 uuid/userid 作为 account/user，未在该入口校验 userid 归属（token 模式由中间件校验；off/单机模式本机进程可伪造）；且上传会把目标 slot 置 active。应在收档前绑定账号/角色/槽位或统一走会话身份。 |
| G2-68 | 存档/协议 | internal/modules/saves/handler.go:191-206；internal/modules/saves/store.go:233-237 | download_user_file_2 对无档、校验和不符、JSON 解析失败、加密失败一律回 errcode=1；客户端 Account:downloadUserData 把非 0/2 当「无存档」进入建号流程，坏档会被 create_role/重置覆盖。需区分无档与存储损坏，损坏时回退 lastgood/继续既有档。 |
| G2-167 | 协议/安全 | internal/officialapi/respond.go:84-105；internal/modules/savetransfer/module.go:267-286；internal/modules/saves/handler.go:88-98 | Responder.Decode 解密失败时无条件回退明文 JSON（多模块共用，未受 FZ_DEV_TOOLS/发布开关约束）；同机进程可直接以明文调用业务写接口。应仅显式 dev 开关开启明文回退，发布默认关闭；saves 上传解不开静默回 errcode=0 也需改显式错误。 |
| G4-04 | 存档/角色作用域 | internal/modules/savetransfer/service.go:130-233；internal/modules/savetransfer/module.go:148-159；internal/modules/saves/handler.go:145-185 | 导入直接替换 SQLite，无 import_pending/receipt 标记与响应字段；客户端本地旧档重启后仍会先上传，而 upload 会把该旧角色置回 active，导入结果被打回/丢档。应按 Python 语义下发待恢复标记、拦截旧档上传并要求重新下载后解除。 |
| G4-36 | 协议/安全 | internal/platform/config/config.go:193；cmd/ff-go-backend/main.go:43-45；internal/modules/savetransfer/module.go:83-131,163-175；internal/modules/gm/guard.go:16-36 | 默认 FF_AUTH_MODE=off 且仅校验回环；save_export/import/delete 与 GM（非生产默认放行）对同机任意进程开放，无 per-process token/开发闸。需在默认发布面关闭或鉴权 GM/存档导入导出，并把 upload/download 绑定会话。 |
| G4-45 | 存档/启动 | internal/modules/savetransfer/service.go:130-233；internal/modules/savetransfer/module.go:148-159；internal/modules/saves/handler.go:145-185 | 导入直接替换 SQLite，无 import_pending/receipt 标记与响应字段；客户端本地旧档重启后仍会先上传，而 upload 会把该旧角色置回 active，导入结果被打回/丢档。应按 Python 语义下发待恢复标记、拦截旧档上传并要求重新下载后解除。 |
| G4-74 | 通用/幂等 | internal/modules/economy/service.go:226-339,854-885；internal/modules/economy/handler.go:176-247 | update_currency_by_type/add_currency_by_type/add_currency_number 对非白名单 addType 无请求幂等键或回执；GrantCurrencies 完全不计去重，GrantCurrencyNumbers 仅 guaji 特例校验；同一请求重放会重复加钱。且 add_currency_* 采信客户端上报币种/数量。 |
| G5-42 | 存档/邮箱 | internal/modules/saves/handler.go:77-185；internal/modules/account/handler.go:116-140 | chongzhi 路径未识别、未查询 mailbox_messages 未领取附件；Go 虽不会主动删 mailbox 行，但 create_role 新 userid 不迁移邮箱，旧角色附件对重置后的新角色不可达，且不返回官方 errcode=7/8。应在 upload 识别 chongzhi 并返回官方 7/8，且重置时不得遗留/丢失附件。 |
| G7-71 | 存档/事务 | internal/modules/economy/service.go:475-480,542-584；internal/modules/shop/service.go:152-260；internal/modules/wallet/ledger.go:282-383 | 钱包账本与角色档保存使用各自独立的 SQLite 事务：economy 注释明确「元宝先落账，角色档写入失败不回滚」；shop.purchase 在 roles.Update 回调内调用 ledger.Debit 独立提交，后续失败无退款。跨账本写不满足同一事务/可回滚。 |
| G7-74 | 安全/通用 | internal/platform/config/config.go:193；cmd/ff-go-backend/main.go:43-45；internal/modules/savetransfer/module.go:83-131,163-175；internal/modules/gm/guard.go:16-36 | 默认 FF_AUTH_MODE=off 且仅校验回环；save_export/import/delete 与 GM（非生产默认放行）对同机任意进程开放，无 per-process token/开发闸。需在默认发布面关闭或鉴权 GM/存档导入导出，并把 upload/download 绑定会话。 |
| G7-243 | 存档/导入 | internal/modules/savetransfer/service.go:130-233；internal/modules/savetransfer/module.go:148-159；internal/modules/saves/handler.go:145-185 | 导入直接替换 SQLite，无 import_pending/receipt 标记与响应字段；客户端本地旧档重启后仍会先上传，而 upload 会把该旧角色置回 active，导入结果被打回/丢档。应按 Python 语义下发待恢复标记、拦截旧档上传并要求重新下载后解除。 |
| G7-368 | 协议/路由 | internal/platform/config/config.go:193；cmd/ff-go-backend/main.go:43-45；internal/modules/savetransfer/module.go:83-131,163-175；internal/modules/gm/guard.go:16-36 | 默认 FF_AUTH_MODE=off 且仅校验回环；save_export/import/delete 与 GM（非生产默认放行）对同机任意进程开放，无 per-process token/开发闸。需在默认发布面关闭或鉴权 GM/存档导入导出，并把 upload/download 绑定会话。 |
| G7-488 | 幂等/事务 | internal/modules/miscextra/local_recharge.go:155-186,234-266；internal/modules/account/handler_extra.go:510-546 | check_pay_sign 本地短路在 order_id 缺失时自动生成随机 ID 再发货（local_recharge.go:161-166），同一请求重试无单号可幂等，会重复发元宝/特权；仅同 order_id 命中 st.Recharge.LocalOrders 才幂等。规则要求元宝包强制订单号/流水，缺失应拒绝。 |
| G7-489 | 幂等/事务 | internal/modules/miscsystems/official.go:508-576 | shop_exchange_goods 虽从服务端货架取价并扣积分，但 client_trans_id 只校验非空、无回执幂等（重放重复扣款+重复发货）；无按商品限购（仅 number<=99）；扣积分与 AddItem 分两次 Update，发货失败仅 Warn 日志导致钱货两失。应补 trans_id 回执、单品限购与同事务发货。 |
| G7-490 | 幂等/事务 | internal/modules/shop/service.go:110-127；internal/modules/shop/doc.go:15-22；internal/modules/shop/handlers_store.go:216-341 | shop.purchase 对带 trans_id 请求有回执，但无交易号时生成随机 key 并继续（service.go:121-127），重试无法识别；doc.go:20-22 明确多类无交易号接口按单次结算。且元宝扣款在不同事务，失败不回滚。 |
| G7-492 | 幂等/事务 | internal/modules/festival/handlers_events.go:287-313 | get_qixi_reward 只检查 trans_id 非空，不校验 st.Qixi.Got 是否已领/trans_id 回执，直接 grant 物品并 mark；同一请求或换 trans_id 重放可无限领取同档物品。应校验 got 与 trans_id 回执并先检查后发放。 |
| G7-497 | 幂等/事务 | internal/modules/economy/service.go:226-339,854-885；internal/modules/economy/handler.go:176-247 | update_currency_by_type/add_currency_by_type/add_currency_number 对非白名单 addType 无请求幂等键或回执；GrantCurrencies 完全不计去重，GrantCurrencyNumbers 仅 guaji 特例校验；同一请求重放会重复加钱。且 add_currency_* 采信客户端上报币种/数量。 |

### 域 F（1）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G7-331 | GM/调试 | `gm/handlers_task.go:102-109,152-193`；`hanguptask/state.go:17,51-62,91-124` | **真账形状冲突/丢档**：`hanguptask` 把 `_hangup` 存为 JSON 字符串 `{version,next_version,tasks,last,click,abnormal}`，GM 却把 `role.Doc["_hangup"]` 当 map 扁平读写。`test_update_hang_task` 保存 map 后覆盖原字符串，`hanguptask.loadState` 因 `role.String("_ |


## P1（214 条）

### 域 A（69）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G2-100 | 自创/历练 | internal/modules/dailymisc/handlers_debug.go:95-110; internal/modules/inheritskin/state.go:173-213 | add_prop 写 _dailyMiscState.prop，而 inheritskin 读/扣 _misc.prop 同一真账本缺失，历练掉落与自创道具消费互相看不到。 |
| G2-175 | 活动/科举 | internal/modules/mapshop/handlers_exam.go:128-175,191-219; internal/modules/cron/module.go:63-68; internal/modules/miscextra/board.go:432-446 | 上传/查询/官职查询已实现；但 exam flag/rank 由 cron 桩生成 (永不写)，殿试 check_whether_exam/2 恒 errcode 4；upload 直接覆盖记录可改低分/清除 cheat 粘性，未落 guanzhi。 |
| G3-61 | 名士/背包 | internal/modules/shop/handlers_store.go:824-869; internal/modules/mailbox/service.go:164-201 | 全仓无掘金铲发放；每日/开通福利只发货币与福源丹，未服务端记 items。 |
| G3-62 | 名士/师门 | internal/modules/contentfill/service_teacher.go:372-400 | fresh_task_by_yuanbao 仅按客户端 yuanbao (封顶100) 真扣，无有效名士每日免费一次分支。 |
| G3-63 | 名士/特权 | internal/modules/fist/service.go:1011; internal/modules/contentfill/service_teacher.go:372-400 | 仅零散接入答题次数/梦境次数；吃药上限4、家园兑换+5、管家忠诚+4、游字令周上限+30、入梦概率+10% 均未见读取名士特权。 |
| G3-64 | 名士/角色 | internal/modules/fist/service.go:1095-1100; internal/modules/mailbox/service.go:164-201 | 仅读取 jingMax 作上限，名士开通/赠礼未写 jingMax+100 也未发对应属性邮件。 |
| G3-65 | 雅士/活动 | internal/modules/activity/sutra.go:61-77,256-264 | 藏经阁列表 yashiExpiredTime 恒 0、仅展示 0.1 折扣；购买按 row.MoneyNumber 原价扣，未按雅士 9 折 discountPrice 结算。 |
| G4-81 | 活动/兑换 | internal/modules/miscsystems/official.go:513-566 | shop_exchange_goods 已扣积分但与客户端传入 trans_id 无关 (无幂等)，无按商品累计限购 (仅 number<=99)，发货 AddItem 失败只 log 仍回成功、积分不退。 |
| G4-90 | 活动/赠礼 | internal/modules/miscsystems/mask.go:270-340 | ReceivePayMaskGift 只回 rewards (商品键/不按 itype 分流) 且服务端未入账，itype 6/10 货币类赠礼仍静默丢失。 |
| G4-117 | 日切/活动 | internal/modules/festival/state.go:55-59,108-113; internal/modules/festival/handlers_events.go:198-202; internal/modules/festival/handlers_login.go:674-681 | 七夕 Day 与腊八 YBLottery.Daily 均无日期键，跨日不重置，变成活动期一次性次数。 |
| G4-118 | 日切/论剑 | internal/modules/biwu/doc.go:62; internal/modules/biwu/service.go:574-605 | 论剑未实现客户端 23:00 封盘/errcode=6，23:00-24:00 仍可6上台；每日次数按 05:00 重置。 |
| G4-119 | 日切/时区 | internal/modules/activity/service.go:51; internal/modules/festival/service.go:117; internal/modules/festival/service.go:137-139 | 所有模块用 time.Now() 本地时区做日切，未强制 UTC+8 也未读取 timezone 头；服务器跑 UTC 会整体偏 8 小时。 |
| G5-31 | 活动 | internal/modules/anniversary/handler.go:206-218; internal/modules/anniversary/data.go:11-30 | 十载共此约状态机/循环池/等级池/邮件已实现；但奖励表用商品键 (如 400034→yuanbao、400005→yinpiao、400003→accpoint) 直接 role.AddItem 当背包物品，未解析真 itemId/货币账；dailyRecord 也按自然日。 |
| G5-43 | 活动 | internal/modules/anniversary/handler.go:23,49,151; internal/modules/recycle/module.go:118; internal/modules/homeland/person.go:1628-1633 | 新活动与家园仍按本地 00:00 切日 (homeland gameDay 实为当日零点)，不是统一 05:00，跨零点会重复计一天。 |
| G6-01 | 活动 | internal/modules/festival/handlers_progress.go:501-591 | 铁匠铺/年兽/醉仙楼读取官方表，但铁匠铺 Count 无任何写入方恒 0 (所有档永不可领)，且领奖把 reward.ID 当 itemId 不按 itype 分流。 |
| G6-03 | 活动 | internal/modules/festival/handlers_events.go:464-481 | 醉仙楼共饮已按 prob 权重抽；年兽 nianJackpot 仍按 (count+i)%len(entries) 顺序取，未用 prob/权重。 |
| G6-08 | 活动 | internal/modules/festival/handlers_progress.go:292-313 | 校场面板/领取按服务端 skills 等级与活动+rid 隔离已对齐；但 unlock_practice_skill_reward 无任何支付/订单校验直接解锁 extras，可绕过 168 元 product119 门槛。 |
| G7-14 | 活动/状态 | internal/modules/common/luckbox.go:52-146,362-440; internal/modules/activity/luck.go:125-199; internal/modules/tasksystem/state.go:14; internal/modules/activity/state.go:15 | 限时历练面板写 _activity 而加分/领奖写 _tasksystem；天缘面板写 _activity 而购买/领奖写 _common，仅单向镜像，刷新后货架不同步 (两处双账本)。 |
| G7-17 | 活动/通用发奖 | internal/modules/festival/service.go:247-268; internal/modules/activity/rewards.go:140-171 | activity.grantGood 已映射 400017/400003/400008；但 festival.resolveKeys 未做特殊映射，400017→yxjianghuling1 仍作为背包物品发放 (仅 waking 特判)。 |
| G7-18 | 活动/限时历练 | internal/modules/tasksystem/training.go:34,52,67; internal/modules/activity/training.go:12-33 | 任务隔离/cnumber/次数累计/官方档位/跨日保留在 tasksystem 已做，但与面板分账且 tasksInWindow 过滤完 2026-12-11 后无任务可加分。 |
| G7-23 | 活动/醒梦 | internal/modules/dreamworld/service.go:438-492,548-612 | 结算仅由服务端写 wakingPoint/maxFloor 且按 run+floor 去重；但 FloorComplete 不校验 nextFloor 连续与最小间隔 (任意 cFloor 可推进 FloorTimes)，慢速伪造仍可行。 |
| G7-27 | 活动/发奖调用 | internal/modules/festival/service.go:223-244; internal/modules/miscsystems/official.go:547-551 | activity 调用方均检查 grantGood 错误；但 festival.grant 多件逐件跨 Update 发放且失败不回滚已发件，shop_exchange_goods 发奖失败仅告警仍回成功。 |
| G7-45 | 活动/限时历练 | internal/modules/tasksystem/training.go:34,40,52-57 | add_training_task_point 无 activityId 时固定取 openActivity 第一个活动并全局按 tid 匹配，不校验是否属于当前面板任务池，仍会串档。 |
| G7-48 | 活动/发奖 | internal/modules/festival/service.go:147-168,223-244; internal/modules/festival/doc.go:76-79 | festival 发奖与 storeState 分属多个 Update，无 grant_with_receipt/账本前后值对账；发奖成功后状态写失败或崩溃，重试会重复发放。 |
| G7-52 | 活动/充值 | internal/modules/miscextra/local_recharge.go:32-40; internal/modules/account/handler_extra.go:527-555 | 本地充值目录无 product109/product123，check_pay_sign 对其回“未配置本地充值”，百锻阁宝物页无记账/解锁。 |
| G7-58 | 活动/首充 | internal/modules/festival/handlers_login.go:457-481 | 只有 day1 在充值后 status=1，day2..7 恒 0 永不可领；奖励取 catalogGoods(30+day) 非官方 days 表。 |
| G7-59 | 活动/叠金充值 | internal/modules/festival/handlers_spend.go:244-327 | 叠金 totalSpendRows 只算 status 0/2 从不置 1，claim 默认分支永远“累计充值天数不足”；无按日累计逻辑，奖励取 catalogGoods(84+i)。 |
| G7-64 | 活动/账本 | internal/modules/miscextra/local_recharge.go:32-40,281 | TotalRecharge 直接把所有商品 points 相加 (月卡/雅士/观影特权也计入), 无按日叠金账；旧越界领取与旧 zhaocai.got 无回补/迁移逻辑，老活动仍返回 reward 客户端本地入包。 |
| G7-66 | 活动/七夕 | internal/modules/festival/handlers_events.go:174-314 | 官方无玩家婚恋，但 Go 仍暴露七夕任务/榜单/领奖；qixiFinish 只返回固定 pot/exp 文本且不服务端入账，qixiReward 用 catalogGoods(200+type) 造奖。 |
| G7-78 | 活动/限时历练 | internal/modules/activity/state.go:15; internal/modules/tasksystem/state.go:14 | 历练面板与加分/领奖分属 _activity 与 _tasksystem 两账本，且 panel 读 activity 状态恒 0，看不到完成任务/积分。 |
| G7-82 | 活动/通用发奖 | internal/modules/festival/service.go:247-268 | festival 通用发奖路径未把 400017/400003/400008 等映射到钱包/拳脚真账 (仅 activity 模块映射)，被当作普通物品入包。 |
| G7-83 | 活动/发奖 | internal/modules/miscsystems/official.go:547-551 | shop_exchange_goods 等调用方发奖失败仅 warn 后仍返回 errcode 0 成功。 |
| G7-114 | 活动/醒梦·易金 | internal/modules/festival/service.go:223-244; internal/modules/festival/handlers_spend.go:225-247 | 多件奖励在 festival 通过多次 economy.Update 逐件发，后件失败时不回滚已发件，重试会重复发放。 |
| G7-115 | 活动/通用 | internal/modules/festival/service.go:147-168; internal/modules/festival/doc.go:76-82 | 写操作仅部分支持显式 trans_id/requestId 回执；festival 多数写路径无持久幂等键，且未纳入并发重复请求测试覆盖。 |
| G7-143 | 活动/累计充值抽奖·腊八 | internal/modules/festival/handlers_login.go:615,682 | 累计充值抽奖与腊八元宝抽奖仍按 catalogGoods(40+times)/(48+total) 顺序取商品，不是官方奖池/权重。 |
| G7-144 | 活动/名武录·名人录 | internal/modules/activity/lottery.go:350,420 | 名武录/名人录面板按 goodsN(4,8) 生成、抽奖按 (Times+i)%8 顺序取，非官方奖池。 |
| G7-145 | 活动/DIY 随机礼包 | internal/modules/festival/handlers_login.go:734,772,779 | DIY 仍按 offset=64+3*refresh 取 6 件、写死折扣 80/300、总价数量×100、刷新 50 元宝。 |
| G7-146 | 活动/叠金·元宝计划·消耗计划 | internal/modules/activity/spendplan.go:11,176-201; internal/modules/festival/handlers_spend.go:244-327 | 叠金 totalSpend 无法领取；haoli_heguosui/consume_wing 仍固定 30/100/300 与商品序号发奖；仅 dailyPay/一元计划已走官方表。 |
| G7-148 | 活动/旧周年·每日充值 | internal/modules/festival/handlers_login.go:376,461; internal/modules/festival/handlers_events.go:615,682,758,820 | 旧周年登录/每日充值/新日常/抽奖仍用 catalogGoods 序号生成 7 天/8 档×3 奖励。 |
| G7-149 | 活动/活动商店·兑换券·月卡 | internal/modules/festival/handlers_user.go:180-184; internal/modules/festival/handlers_events.go:885 | 活动商店每类 6 件 catalogGoods(260+) 且价格 100*i；give_yueka_days 无校验直接 +30 天。 |
| G7-150 | 活动/七夕·端午·排行榜 | internal/modules/festival/handlers_events.go:222,371,436 | 七夕/端午/榜单奖励按 catalogGoods 序号生成，潜能/经验/元宝等数值硬编码。 |
| G7-166 | 活动/历练 | internal/modules/tasksystem/training.go:34,40,52-57 | 无 activityId 加分仍落第一个开启活动，不要求携带与最后面板一致的任务池。 |
| G7-169 | 活动/发奖 | internal/modules/festival/service.go:147-168,223-244; internal/modules/festival/doc.go:76-79 | 未实现 grant_with_receipt 账本前后值对账；发奖成功状态写失败重试会重复发放。 |
| G7-172 | 活动/充值 | internal/modules/miscextra/local_recharge.go:32-40; internal/modules/account/handler_extra.go:527-555 | 本地充值目录缺 product109/product123，百锻阁宝物页仍回“未配置本地充值”，无 mock_unlock 解锁。 |
| G7-175 | 活动/残余边界 | internal/modules/dreamworld/service.go:440-492; internal/modules/festival/doc.go:49-52; internal/modules/festival/doc.go:76-82 | 残余：慢速/连发楼层伪造 (无 nextFloor+间隔)、常开窗口无开关、无 RequestId 持久幂等、旧 pending 无人工恢复。 |
| G7-201 | 活动/醉仙楼等 | internal/modules/festival/handlers_progress.go:501-591; internal/modules/festival/handlers_events.go:464-481 | 醉仙楼状态已现算；铁匠铺 Count 无写入源恒 0 且奖励 itype 未分流；年兽奖池顺序取未按 prob。 |
| G7-291 | 每日/观影/杂项 | internal/modules/miscsystems/official.go:513-566 | shop_exchange_goods 已扣积分/发货，但无累计限购与 trans_id 幂等，发货失败只日志仍成功。 |
| G7-292 | 每日/观影/杂项 | internal/modules/miscsystems/official.go:349-367 | _ACCOUNT.get_config_times 仍读无人写入的 _misc.configTimes，次数恒 0；经脉/副本等消费模块未回写。 |
| G7-307 | 活动 | internal/modules/festival/handlers_events.go:695,748; internal/modules/miscsystems/official.go:168-171 | calendar.point 无任何写入方，限时礼包积分/活动日历游字令恒 0；积分仍落 zhounianjf 与商店不互通。 |
| G7-308 | 活动 | internal/modules/festival/handlers_user.go:176-193 | get_shop_info 的 typeName 仍下发数组 (id 为数字下标)，客户端按分组键 tuijian/wupin/attr 取 allGoods 会 nil；应改为以分组键为键的对象。 |
| G7-310 | 活动 | internal/modules/festival/handlers_login.go:457-481 | hasup 已按真实充值、day1 校验 status；但 day2..7 无天数解锁恒 0 且奖励取 catalogGoods(30+day) 非官方表。 |
| G7-314 | 活动 | internal/modules/activity/spendplan.go:176-188,262-264 | 通用 consume_wing 配置 itemId 用商品键 good.ID (非真 itemId)，客户端按真物品 id 发货会静默丢奖。 |
| G7-316 | 活动 | internal/modules/activity/sachet_exchange.go:10-17; internal/modules/activity/doc.go:143-146 | 多活动领奖仍忽略 is_email/背包容量：sachet 只校验 is_email 形状后直接入包，每日/府库/醉仙楼等无容量判定或转邮件。 |
| G7-362 | 每日/观影/杂项 | internal/modules/miscsystems/mask.go:24-44; internal/modules/miscsystems/service.go:161-174 | 鹿胶 paymaskmake 无初始 300 也无补充入口，余额恒 0，含 cond 11 的特殊面具无法制作；需按官方迁移/补发口径。 |
| G7-367 | 每日/观影/杂项 | internal/modules/miscsystems/mask.go:112-218; internal/modules/miscsystems/viewing.go:71-180 | miscsystems 多步流程跨 Load→spendCurrencies→updateState 未加角色级整段锁，并发请求可重复制作/超领，非原子。 |
| G7-399 | 活动 | internal/modules/festival/handlers_login.go:709-729; internal/modules/festival/state.go:235-236 | 名帖兑换读写 festival 本地 _festivalState.sachet.bfmt (默认 21) 与 spcl 局部字段，而抽奖发的是角色档 baifangmingtie，两账分裂；spcl 未落真实货币账。 |
| G7-401 | 活动 | internal/modules/activity/lottery.go:14,378,427 | 名武录抽奖扣角色档 jianghuling，但商城未把 yxjianghuling1 映射到 jianghuling，购买只会入背包，抽奖币与钱包脱节。 |
| G7-402 | 活动 | internal/modules/activity/fistshop.go:164-180 | set_fistFootShop_dailyCost 只读 daySelectCost/cost，不读 dailySelectCost，客户端设置被忽略回默认。 |
| G7-403 | 活动 | internal/modules/activity/state.go:352-368; internal/modules/activity/fistshop.go:263 | SpecialState 缺省被 normalize 置 1，BuySpecial 只拒 ==2，未累计支付 7 天即可买特惠。 |
| G7-405 | 活动 | internal/modules/activity/state.go:15; internal/modules/tasksystem/state.go:14; internal/modules/activity/training.go:12-33 | 限时历练面板读 _activity 的 point/done/got，加分/领奖/刷新写 _tasksystem，双账本导致面板积分/完成/已领永不更新。 |
| G7-410 | 每日/观影/杂项 | internal/modules/miscsystems/account.go:80-220 | send_email/send_verify_code 只返回 expired_time 不发验证码；bind 按字符串精确比较，6 位补零码含前导 0 必失败，绑定链路不可用。 |
| G7-420 | 活动 | internal/modules/festival/handlers_events.go:174-235 | qixiTake 的 Day 无日期键不跨日重置、State 置 1 后 finish 不复位，finish 直接 Finish++ 无去重/日限，次数变活动期一次性。 |
| G7-421 | 活动 | internal/modules/festival/handlers_events.go:847-860 | do_share 只累加次数并回 items(xiyanshui:1)，不发放元宝、不落服务端物品账，无每日次数限制。 |
| G7-423 | 活动 | internal/modules/festival/handlers_events.go:580-622 | 五绝挑战初始 number=0 且 add 时 Number++ 而非扣减，无每日发放/日切，无法开始挑战。 |
| G7-429 | 每日/观影/杂项 | internal/modules/dailymisc/handlers_misc.go:209-250 | update_boat_point 有 9999 分上限与 7 天 errcode=2；但无活动时间窗、无每日上传次数限制。 |
| G7-508 | 日切/周期 | internal/modules/festival/state.go:55-59,108-113; internal/modules/festival/handlers_events.go:198-202; internal/modules/festival/handlers_login.go:674-681 | 七夕 Day/腊八 YBLottery.Daily 均无日键，永不跨日重置。 |
| G7-509 | 日切/周期 | internal/modules/fist/doc.go:105-106; internal/modules/fist/service.go:339 | 拳脚任务只实现 Interval (cd[0]==2) 冷却；Fixed (cd[0]==3) 与 None 均不冷却，可无限重复。 |
| G7-511 | 日切/周期 | internal/modules/biwu/doc.go:62; internal/modules/biwu/service.go:574-605 | 论剑未在 23:00-24:00 返回 errcode=6 封盘，仍可上台/观战。 |
| G7-512 | 日切/周期 | internal/modules/activity/state.go:382-385; internal/modules/festival/service.go:117,137-139; internal/modules/miscsystems/state.go:14-18 | 所有日切用 time.Now() 本地时区且忽略 timezone 头，未强制 UTC+8；跨时区部署整体偏移。 |

### 域 B（67）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-40 | 经济/价格 | `internal/modules/shenbing/service.go:404-450`; `shenbing/module.go:36` | `remove_yuanbao/<num>/<trans_id>` 金额仍取自 URL 路径（仅校验 >0），未按神兵加工/重铸等业务价重算，可低价调用；`test_wish` 仅为清理类型。 |
| G0-54 | 商城/商品 | `internal/modules/shop/handlers_store.go:490-493`; `shop/extensions/catalog.json` | 目录无神兵加工/改名/快速结束/江湖狂欢四件 `SERVICE_GOODS`，`get_goods_2` 回商品不存在。 |
| G0-55 | 商城/商品 | `internal/modules/shop/handlers_store.go:490-493`; `shop/extensions/catalog.json`; `shenbing/doc.go` | 无 `shenbingchongzhu1..21` REMAKE_GOODS，重铸付费商品无法查询/购买。 |
| G0-56 | 商城/商品 | `internal/modules/shop/extensions/catalog.json`; `shop/handlers_store.go:490-493` | 目录无拜访商人 `bf*` 商品，`get_goods_2` 回落 ErrUnknownItem。 |
| G0-60 | 商城/扩展 | `internal/modules/shop/doc.go:82-85`; `mapshop/doc.go:135-136`; `shop/handlers_market.go:287-337` | 无隐居地五类货架/huashanCatalog 资产与 `buy_huashan_goods`，相关 NPC 走随机 traderSpec 池。 |
| G0-61 | 商城/扩展 | `internal/modules/shop/doc.go:84`; `shop/handlers_market.go:287-337` | 无铁匠程百炼寒髓/燃料货架资产与结算。 |
| G0-62 | 商城/扩展 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136` | 无 fb18 干将/莫邪 saleList 与货架，隐居地打开为空或随机货。 |
| G0-63 | 商人 | `internal/modules/shop/handlers_market.go:287-337,467-511`; `shop/merchant_handlers.go:241-283` | 无 mapRole saleList 解析；仅新式 merchant 用官方货架，旧 NPC 路由仍哈希抽池覆盖，saleList 优先级未实现。 |
| G0-64 | 商人 | `internal/modules/shop/handlers_market.go:314-328,484-499`; `shop/merchant_handlers.go:50-60` | 旧 NPC 货架 priceUnit/unit 硬写 yuanbao，未取 displaycurrency；新式 merchant 仅 display_currency 列表。 |
| G0-66 | 商人 | `internal/modules/shop/handlers_market.go:287-337,467-511`; `shop/merchant_handlers.go:241-283` | 新式商人读官方货架，但旧式/门派/家具等无货单 NPC 统一走 tagTrader 随机池（24 件），未按身份收敛。 |
| G0-67 | 商人/经济 | `internal/modules/shop/assets/merchant_config.json`; `shop/handlers_market.go:287-337` | 配置无城市家具商；门派残页货架未接旧 NPC 路由；银票消费口仅家园/储物箱。 |
| G0-68 | 商人/客户端 | `internal/modules/shop/merchant_handlers.go:48-69,241-283` | 未按 shownums 限条，16 个商人单店可下发 26–75 行（含 66/75）；字段未含 discount 等，存在客户端渲染风险。 |
| G0-69 | 商人/经济 | `internal/modules/shop/handlers_market.go:393-447` | `buy_npc_goods` 已真扣但固定元宝+priceOf 派生价，未按官方货架行 price/priceUnit 扣款，货架为随机池。 |
| G0-70 | 商人/家园 | `internal/modules/shop/handlers_market.go:287-337,393-447`; `shop/merchant_handlers.go:241-283` | 同一 NPC 仍有两套：new merchant 官方货架 vs buy_npc_goods/trader_store 随机池，未统一数据源。 |
| G0-76 | 家园/经济 | `internal/modules/festival/handlers_login.go:721-727`; `festival/state.go:139`; `miscsystems/mask.go:29,65,82`; `shop/assets/merchant_goods.json` | spcl 仍双账（festival `_festivalState.sachet.spcl` vs economy/miscsystems 角色档 spcl）；老农无货架、种子/绿肥不在 merchant_goods，种子买不到。 |
| G0-112 | 经济/钱包 | `internal/modules/saves/document.go:126-176`; `gm/service.go:93-165`; `economy/service.go:197-219` | 无客户端存档↔钱包对账/投影；GM test_currency 只写钱包角色桶，与角色档货币双读双写分裂（详见 G0-152）。 |
| G1-68 | 家园/经济 | `internal/modules/homeland/furniture.go:1294-1320`; `homeland/content.go:460-482` | upload_map_extra 仍采信客户端 point（可传 0）扣银票，未按 home.json Door.Cost/Couplet.Cost 表价重算，可 0 价改造大门/对联。 |
| G1-94 | 商店/商品 | `internal/modules/shop/extensions/catalog.json`; `shop/handlers_store.go:490-493` | SERVICE_GOODS 未注册，服务型商品 get_goods_2/buy_goods_3 不支持。 |
| G1-95 | 商店/商品 | `internal/modules/shop/extensions/catalog.json`; `shop/handlers_store.go:490-493` | bf* 拜访商品未注册、无元宝支付路径。 |
| G1-96 | 商店/经济 | `internal/modules/shop/handlers_market.go:314-328,484-499`; `shop/merchant_handlers.go:50-60` | 旧 saleList/NPC 路径未实现且 priceUnit 硬写元宝；新式商店仅 display_currency 列表，未统一。 |
| G1-98 | 商店/内容 | `internal/modules/shop/assets/merchant_config.json`; `shop/handlers_market.go:467-511` | 城市家具商/身份货架未接旧 NPC 商店；仅新式 merchant 与 devote 使用官方残页货架。 |
| G1-100 | 商店/经济 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136` | 无铸剑谷批量购买 `buy_huashan_goods`/干将莫邪货架，批量购买未实现。 |
| G2-40 | 商店/钱包 | `internal/modules/shop/service.go:158-195`; `saves/document.go:129-176`; `economy/service.go:483-579` | 商店扣角色币种无 ref 流水，yinpiao/money 不在 serverOwnedFields，客户端回写/旧档可冲回扣款；无对账窗口。 |
| G2-101 | 自创/商店 | `internal/modules/shop/handlers_store.go:651-686`; `dailymisc/handlers_debug.go:95-110`; `inheritskin/state.go:174-190`; `inheritskin/props.go:101-151` | 商城买创作卷轴进 items 而非 _misc.prop；dailymisc add_prop 写 `_dailyMiscState.prop` 与 inheritskin 读 `_misc.prop` 两本账；use_improve_prop 不回 zhaos/不实现品质词缀效果。 |
| G2-139 | 师门/交易 | `internal/modules/shop/handlers_market.go:819-845`; `shop/devote_official.go:136-149` | 官方分支刷新只清 sold 落盘（固定货架符合 G6-35），但 get_devote_list_by_yuanbao 不扣刷新价、不限次；默认 menpai 空时固定 youxia 而非角色门派。 |
| G2-180 | 商店/特权 | `internal/modules/shop/service.go:24-25,132-234`; `shop/handlers_store.go:619-645` | 元宝在角色档 Update 内先 Debit 钱包，随后存档提交失败不回滚（无 key 时丢元宝、权益未生效）；Prepare 先写权益但失败随 Update 丢弃。 |
| G2-182 | 隐居地/商店 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136`; `shop/handlers_market.go:287-337` | 无隐居地 9 商人货架资产/拆分映射，相关入口走随机池，货架为空/错误。 |
| G3-06 | 钱包/商店 | `internal/modules/economy/service.go:483-579`; `shop/service.go:158-195`; `contentfill/service.go:177-226`; `social/teacher.go:117-124` | 仅元宝走 wallet.Ledger 流水；其余角色币直接改档无 ref/流水，模块间双账导致买卖对账不一致。 |
| G3-22 | 师门/商店 | `internal/modules/shop/prestige_handlers.go:23-112`; `social/social.go:194-198`; `shop/service.go:328-334` | 新声望商人读 economy Balance("prestige")=角色档，而 social 将 prestige 写钱包角色桶；看不到钱包声望；title=false 按 docs/116 最新口径。 |
| G3-112 | 存档位/商店 | `internal/modules/archive/module.go:18-19`; `archive/service.go:150-151`; `shop/extensions/catalog.json` | 无 cundangwei 商品；archive.Service.Purchase 未接入 shop 购买链路，第二存档位无法购买。 |
| G4-65 | 商店/门派兑换 | `internal/modules/shop/handlers_sect.go:513-521` | currencies 仅 {id,count}，缺 number/name；客户端 `v.name..':'..v.number` 抛错（SS-01 未修）。 |
| G4-67 | 商店/续卷 | `internal/modules/shop/handlers_market.go:647-785`; `shop/extensions/catalog.json` | matters 池 12 件含 glczwanquanchongzhi001/002/003、skillpage 等非突破物品，`getBreakThroughItem` assert；yuanbao_num 恒 0、刷新价格不符；结算另见 G7-480。 |
| G4-76 | 商店/地图商人 | `internal/modules/shop/handlers_market.go:286-337,393-447` | voucher_num 未当 jiaozi（该错已消），但 buy_trader_goods/buy_npc_goods 固定扣元宝+派生价、货架为随机池，未按官方货架 price/priceUnit 扣款。 |
| G5-59 | 商店 | `internal/modules/shop/merchant_handlers.go:24-102,104-238,241-283`; `shop/assets/merchant_*` | 新式 get_merchant_store_list/buy_merchant_goods 已读 storeConfig+goodsShelfConfig（85 组 1580 行），但 shownums/权重抽取/刷新/召回未实现，旧 get_npc_store_list/trader_store 仍未接官方货架。 |
| G5-60 | 商店 | `internal/modules/shop/handlers_market.go:393-447`; `shop/merchant_handlers.go:166-211` | 新式 merchant 有库存/限购/purchasequantity；旧 NPC/trader 购买路径无库存/周期限购校验、固定发 1 件、不按 purchasequantity。 |
| G5-62 | 商店 | `internal/modules/shop/handlers_sect.go:470-593,269-293` | 已读官方 exchangeStoreConfig 14 条与库存；currencies 缺 number/name（G4-65），meetThreshold 不识别 buildingmaterials 解锁条件（默认放行），donate/sgbpoint 与 social 钱包账分裂。 |
| G5-65 | 商店/师门 | `internal/modules/miscextra/shop.go:218-391`; `miscextra/service.go:147-170` | 易物堂读官方 barter 配置、05:00 日限、classlevel 门槛；成本逐币种独立 wallet Debit 无事务/回滚（部分扣料风险），收益只入 wallet 桶与 shop/contentfill 角色档账分裂（renown/donate）。 |
| G5-66 | 商店/师门 | `internal/modules/shop/handlers_market.go:819-845`; `shop/devote_official.go:136-149` | 固定货架已读；元宝刷新不扣费、不限次（官方 50×(次数+1)，首次/月卡免费未实现）；默认 menpai 缺失回 youxia 未回角色门派。 |
| G5-68 | 商店/师门 | `internal/modules/shop/prestige_handlers.go:23-179`; `social/social.go:194-198` | 已按 NPC→门派映射本门四档残页/真价/刷新费；shengwang 读 economy 角色档而非钱包，social 写入钱包 prestige 看不到；title/needSw 见 G5-74。 |
| G5-69 | 商店/师门 | `internal/modules/shop/handlers_sect.go:63-80,112-206` | meritTier 读 `_shop.merit.tier` 缺省最高档 104，不读 teacherbuild 109 建筑等级→shoplv 100..104；升级后不重建周货架。 |
| G5-71 | 商店 | `internal/modules/shop/assets/sect_sales_npcs.json`; `shop/handlers_market.go:287-337,467-511`; `shop/devote_official.go:29-43` | 三派映射表已修（wudu→wanling/xingxiu→tianlang/tianshan→xumiao），但仅 devote 使用；get_npc_store_list/trader_store 仍随机池、无 npcName。 |
| G5-72 | 商店 | `internal/modules/shop/handlers_market.go:467-511`; `shop/merchant_handlers.go:91-101` | get_npc_store_list 响应无 npcName 字段，merchant_config 资产未存姓名。 |
| G5-73 | 商店 | `internal/modules/shop/handlers_market.go:287-337,467-511` | 门派商人兜底仍 tagTrader 全局池每日哈希抽 10 件，会混入本派外道具，未实现仅本派残页/空列表兜底。 |
| G5-75 | 商店/铸剑谷 | `internal/modules/shop/doc.go:84`; `shop/assets/merchant_goods.json` | 无铸剑谷 duanzaocailiao1..22/fb18 货架资产，隐居地/铁匠货架与 Items.lua 属性回退未实现。 |
| G5-76 | 商店/铸剑谷 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136` | 无干将/莫邪 saleList 与 buy_huashan_goods 结算，展示价/扣款公式未实现。 |
| G5-77 | 商店 | `internal/modules/shop/handlers_market.go:287-337,467-511` | trader_store/buy_trader_goods 不区分 22*cynpc/fb18sbnpc，均走随机池；华山严思雪未命中 storeConfig 10055。 |
| G7-29 | 商店/新式 | `internal/modules/shop/merchant_handlers.go:48-102,151-238,241-283`; `shop/assets/merchant_shelves.json` | 官方货架已接（85 组 1580 行），但未用 shownums/官方权重 Lottery、刷新费/召回/多组选择（仅取第一组），16 个商人货架 >24 行。 |
| G7-137 | 商店/旧式游商 | `internal/modules/shop/handlers_market.go:287-337,393-447` | 旧式游商仍 tagTrader 全局池按 gameDay 哈希抽 10 件、priceOf 2x/档位派生、is_buy 按 index%4 推算。 |
| G7-138 | 商店/新 NPC | `internal/modules/shop/handlers_market.go:287-337,467-511` | 无货架映射 NPC 统一走同一随机 10 件与 priceOf 派生价，无身份收敛/官方价。 |
| G7-140 | 商店/黑市折扣 | `internal/modules/shop/handlers_market.go:88-123,1290-1299`; `shop/content.go:448-474` | 黑市确定性抽 12 件、priceOf 2x/档位、discount 按 itemID%3 九折；未接官方 black_store_goods/conf_black_store/config_shop_discount。 |
| G7-141 | 商店/冥币商人 | `internal/modules/shop/handlers_market.go:204-282` | 冥币商人从 tagMingbi（16 件）每日哈希抽 8 件、priceOf 派生价，非官方 9 件固定货架。 |
| G7-142 | 商店/续卷 | `internal/modules/shop/handlers_market.go:647-785` | 续卷随机 6 件、统一 120×档位价、每日 3 次免费刷新；未按官方加权随机 4 件/价格表；buy_matters 见 G7-480。 |
| G7-154 | 商店/旧式游商影响面 | `internal/modules/shop/handlers_market.go:287-337,467-511` | 旧式/可交易 NPC 未逐个核实替换官方货架，统一落入随机 traderSpec 池（15 个确认 NPC 受影响）。 |
| G7-156 | 商店/新 NPC 影响面 | `internal/modules/shop/handlers_market.go:287-337,467-511` | 41 个确认新 NPC 同样走全局随机池，未接官方商品表。 |
| G7-192 | 商店/声望商人 | `internal/modules/shop/prestige_handlers.go:23-179`; `social/social.go:194-198` | NPC→门派/本门残页/真价已实现；声望读角色档而非钱包（social 写钱包），门槛/扣减口径需统一。 |
| G7-193 | 商店/功绩 | `internal/modules/shop/handlers_sect.go:63-80` | 仍从 `_shop.merit.tier` 读档，缺省最高 104，未读 teacherbuild 109 建筑等级。 |
| G7-195 | 商店/串派 | `internal/modules/shop/assets/sect_sales_npcs.json`; `shop/handlers_market.go:287-337,467-511` | 映射表无串派，但 NPC 商店路由未用映射，只有 devote 使用，且响应缺 npcName。 |
| G7-196 | 商店/兜底 | `internal/modules/shop/handlers_market.go:287-337,467-511` | 门派商人兜底仍随机池（tagTrader 24 件），未实现空列表兜底。 |
| G7-197 | 商店/华山·干将 | `internal/modules/shop/doc.go:84`; `mapshop/doc.go:135-136`; `shop/extensions/catalog.json` | 干将/莫邪 fb18sbnpc 无 saleList/货架与批量购买实现，商品键/价格未接。 |
| G7-259 | 商城/礼包 | `internal/modules/activity/sutra.go:236-266`; `shop/handlers_store.go:756-868` | 限时礼包幂等与名士日领已实现；雅士藏经阁购买恒按 MoneyNumber 扣、不判 yashi/不打 9 折；名士每日 exp/pot 未入账（仅四币）。 |
| G7-293 | 商店 | `internal/modules/shop/handlers_sect.go:513-521` | currencies 仅 {id,count}，缺 number/name，客户端面板抛错；state 枚举已按解锁计算。 |
| G7-294 | 商店 | `internal/modules/shop/handlers_market.go:647-702`; `shop/extensions/catalog.json` | matters 池含非突破物品（glczwanquanchongzhi001-3/skillpage），getBreakThroughItem 查不到会 assert；isRefreshLimit 语义已正确。 |
| G7-296 | 商店 | `internal/modules/shop/handlers_sect.go:391-451`; 客户端 `ReputationStore.lua:111-122` | 领取接口服务端 Grants 物品并回 goods，客户端 doReward 又本地 addItemCount（非 HTTP）；`items` 上传覆盖下不形成稳定双发，但双端均发货、服务端与客户端短期计数不一致，违反单端统一；按规则应仅客户端入包则去掉 Grants。可确认的另一点：G7-377 刷新会清空已购待领。 |
| G7-375 | 商店 | `internal/modules/shop/handlers_market.go:143-199,758-771` | 黑市 buy_black_goods 不校验当日货架/库存，任意 catalog 商品按黑市价买入；多件一次 Debit 原子；matters 有 has() 校验但池错误。 |
| G7-376 | 商店 | `internal/modules/shop/handlers_store.go:300-322,717-738` | get_jhms_reward 仅校验 yueka 并回 trans_id/days，不按 days 发四类货币也不扣费；get_jhms_desc 不计算 not_received_days。 |
| G7-392 | 钱包/物品 | `internal/modules/economy/exchange.go:236-243,355-362` | 元宝兑换返回 next_yuanbao=debited.Balance（剩余余额），客户端 HomelandModule 作下次花费/fee，二次点击会以余额为成本兑光；应返回下一次花费/0。 |
| G7-469 | 钱包/账本 | `internal/modules/contentfill/service_sect.go:113-121`; `shop/handlers_sect.go:548-584`; `social/teacher.go:117-124` | 名绩门槛读 wallet sgbpoint（不是死本地字段），但门派兑换/商店写角色档 sgbpoint，跨账导致门槛恒 0、名绩不可领。 |

### 域 C（25）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-74 | 家园/老农 | `internal/modules/shop/handlers_market.go:288-309,344-386`; `shop/assets/catalog.json` 无 zhongzhi/lvfei | 老农无固定种子货架：`trader_store/laonong001` 走通用游商随机池，`del_buy_npc_time` 同样查该池且无种子/绿肥，田圃无法开张。 |
| G0-92 | 家园/竞拍 | `homeland/service.go:26-27`; `homeland/land_market.go:324` | 领契/退票窗口 `claimWindow=7天`，非条目要求的 3 天；`surplusTime` 多出 4 天。 |
| G1-73 | 家园/地皮 | `homeland/service.go:26-27`; `homeland/land_market.go:324` | `CLAIM_WINDOW` 实为 7 天（worldmap 土地索引窗口 3 天），领契窗口与条目要求不符。 |
| G2-134 | 师门 | `tasksystem/menpai.go:69-164`; `tasksystem/zhipai.go:48-54`; `contentfill/service_teacher.go:267-325` | 候选列表/刷新扣费已实现；但 `get_zhipai_task_reward` 读 `_tasksystem.zhipai.records`，记录实际写 `_contentFill.zhipai`，奖励恒「不存在」。 |
| G2-146 | 师门/指派 | `contentfill/service_teacher.go:267-325`; `contentfill/state.go:23-41` | 指派记录不校验/扣费用、不存 reward→`is_get`，`get_zhipai_task_record` 回空 reward/is_get nil，且与 tasksystem 分账。 |
| G2-155 | 家园/通用 | `worldmap/service.go:138-147` | fqId/mid 不符或缺失时 `get_user_map` 直接回错「玩家副本不存在」，不返回结构完整空图；客户端易在初始化时 nil 索引。 |
| G3-21 | 师门/指派 | `tasksystem/zhipai.go:39-54`; `contentfill/service_teacher.go:307-318,350-366` | 记录缺 `reward/is_get/from_username`，无被指派人镜像；接单写 `_contentFill`、领奖读 `_tasksystem` 双账不互通。 |
| G4-142 | 家园/家具 | `homeland/furniture.go:285-311` | `transform_room` 清空内置件后按新房型全部重铺，未参考 `builtin_removed`，玩家已收起的木板床/草垫会重新出现。官方 PHP 同样只删 isInit=1 并重铺；Go 已实现 builtin_removed 却在改造时忽略，属内部一致性缺陷。 |
| G5-25 | 师门 | `social/teacher.go:292-319,334-366` | `updata_teacherBuild_flag` 与 sign 全匹配已实现；但无 sign 任务仍按前 8 条硬编码解锁、仅下发前 40 条（同 G5-44/G7-387）。 |
| G5-44 | 师门 | `social/teacher.go:292-319` | 任务列表仅前 40 条；运行中任务标 `state=2` 且 `cdTime=0`；sign 不匹配返回 state=0 而非剔除/缺 text；未实现 unlockcondition/camp/starttime/endtime/cd。 |
| G6-34 | 师门 | `contentfill/service_teacher.go:281,335`; `tasksystem/zhipai.go:33-49`; `tasksystem/module.go:330-346` | 两端日键均为 05:00，但记录写 `_contentFill.zhipai`、领奖/查询读 `_tasksystem.zhipai`，跨 00:00–04:59 现象被「恒查不到」覆盖。 |
| G7-68 | 社交/并发 | `social/service.go:124-154`; `social/social.go:144-189` | 单角色内已由 roledata.Update 串行化且每日闸门幂等；但 `send_gift` 跨两角色更新+钱包入账非单事务：收礼/亲密度已写后声望入账失败会留半状态（且送礼日标记已置不可重试），应改为单事务或补偿/幂等重做。 |
| G7-189 | 师门 | `contentfill/service_teacher.go:51-77,147-159` | `get_teacher_shop(refresh)` 递增 Refresh 后重新抽签换货；官方为固定货架+清已售，刷新不应随机换商品。 |
| G7-257 | 师门/挂机 | `economy/service.go:373-405`; `social/social.go:258-265` | 挂机声望经 `role.AddCurrency` 落角色档，而 `get_user_prestige` 读钱包，声望不可见；另缺背包不足校验，幂等缺失见 G3-52（恒真倍率已移除）。 |
| G7-337 | 家园/房契/家具 | `homeland/furniture.go:956-1013,923-954` | `selectAffairs` 除 biz_type=3 外忽略 biz_type，先按 biz_type=1 功能类截满 limit 再放求购/显示类；仆人发薪事务多时求购与拜访/闯门/拜年会被挤出，未处理事务未全量返回。 |
| G7-338 | 家园/房契/家具 | `homeland/furniture.go:389-396,348-360` | `pr_update` 仅存 `fjId` 并改 employee.fjId，丢弃 `defaultZhongCheng`；设宴加忠诚重进回退。cost 仅当 unit=yinpiao 时扣，其它币种不扣。 |
| G7-344 | 家园/门客/家仆 | `homeland/person.go:944-1120,1125-1144` | 候选 state=0 已校验、已招候选不可重复（非管家）且 objId 防重；但无请求幂等键，管家每次重发会替换并再次扣首付，hid=0 换 objID 可再雇。 |
| G7-345 | 家园/门客/家仆 | `homeland/person.go:874-878,908-911` | `save_employee_list` 上行为空仍 `genBatch(...,1)` 造 1 个候选，type=2 照扣 50 元宝；应保留空名单、按官方语义处理刷新费。 |
| G7-347 | 家园/门客/家仆 | `homeland/person.go:824-833,863-868,885-893` | 门客每日开放用单一 `MenkeOpenDay`；`menkeNpc` save 每次扣沧浪帖（非每日一次），`fb301zm` 路径不校验/不扣沧浪帖；无按角色日期的 menkeHired 上限。 |
| G7-382 | 社交/邮箱 | `social/social.go:215-255,363-382`; `social/service.go:296-334` | 亲密度已收敛为 `st.Intimacy` 单账；但默认同门 3000 未写入该账，`get_user_intimacy` 未写入前返回 0，首次 `send_gift/update_user_intimacy` 从 0 起算并覆盖 3000。 |
| G7-383 | 社交/邮箱 | `social/service.go:280-293`; `social/social.go:133-175`; `social/social.go:33-52` | 收礼键已用发送者 uid，但无同门 NPC 礼物生产链；向 900000+ 舍友送礼按默认解析不存在的角色失败，`check_has_gift/get_gift` 对舍友恒空。 |
| G7-385 | 社交/邮箱 | `social/module.go:481-486`; `social/social.go:509-543` | 只读 `uploadStr/upload_str`，未兼容客户端 `type` 字段 → `add_qixi_record` 恒报格式错误；day 未夹取 1..7，ratio 缺省伪造 1。 |
| G7-387 | 师门/建设/名绩 | `social/teacher.go:292-319` | 仅下发前 40 条；无 sign 任务前 8 条硬编码解锁；state=0 行无 text；运行中 state=2/cdTime=0；未实现 unlockcondition/cd。 |
| G7-407 | 家园/门客/家仆 | `worldmap/service.go:452-460,463-507` | `map_persons` 仅按 mid 过滤，不校验 employee.fjId 是否在有效房间集合；房被删除/换户型未重排时（如 update_home_attr isdeleted 未调 assignRooms）下发悬空 fjId，客户端可能 nil 崩溃。 |
| G7-434 | 师门/建设/名绩 | `social/teacher.go:23,42-46,701-729` | 勤建之志仅建档 10 点，无日恢复/日常产出（tasks 奖励无 diligent），加速用完即永久失效。 |

### 域 D（12）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G2-17 | 传承 | internal/modules/inheritskin/inherit.go:273-370,520-531；internal/modules/inheritskin/doc.go:91-96 | P1：finishNextRoleTask 直接采信并落盘客户端 roleData，只改 userid/name/inheritCount，不按客户端白名单重建角色级 state，也不清空白名单外字段；旧客户端/改包可把拳脚、自创、师门、比武等前世进度带入继承人。建议：按官方/客户端白名单在服务端重建继承人档，非白名单服务端状态清空，旧角色归档仅保留请教快照。 |
| G2-74 | GM/自创 | internal/modules/dailymisc/handlers_debug.go:91-110；internal/modules/inheritskin/props.go:21-39；internal/modules/inheritskin/state.go:173-230 | P1：add_prop 写 dailymisc 私有 _dailyMiscState.prop，而 inherit_skin 的 get_propList/use_create_prop/use_improve_prop 读 _misc.prop；两本道具账分裂，GM/活动加的创作卷轴在自创面板看不到也用不了。建议：add_prop 统一写 _misc.prop（与本模块 propsOf/consumeProp 同一账本），并校验 pr |
| G2-157 | 挂机 | internal/modules/hanguptask/service.go:106-167；internal/modules/hanguptask/doc.go:39 | P1：stop_hang_up_task 找不到匹配挂机记录时回 errcode 2 参数异常，未按规则返回 phantom 零奖励结算让客户端收尾；配合客户端 update 每帧重试会形成请求风暴（GM 重置/删档/回滚可触发）。建议：无记录/已过期/重复停止返回 errcode 0 + 零奖励结算（phantom=true，不写钱包、不动仍在进行的记录）。 |
| G4-82 | 地图/行动次数 | internal/modules/miscsystems/official.go:348-366；internal/modules/mapshop/handlers_activity.go:218-253 | P1：get_config_times 读 _misc.configTimes（消费模块未回写，通常恒 0），remove_config_point 却按 _mapshop 当日计数计价扣钱包；界面显示免费/低价，实际每次扣 20-100 元宝，限购展示失效。建议：两者统一读 _mapshop 的 spent/Counts（同一日键与 action 键），旧 _misc.configTimes 仅作兼容兜底。 |
| G4-123 | 挑战/轶闻 | internal/modules/challengemap/service.go:149-199,265-368；internal/modules/challengemap/state.go:202-229 | P1：confirm_consume 真扣 strain，但 finish_type=1 正常结算/Award 未返还真正扣过的轶闻值（仅跨 05:00 补满）；札记/拜帖免扣与同组门票优先由客户端本地，服务端未识别。建议：finish(1)/award 返还 attempt 实际扣点，入场预检并按 ExpendItem 识别 challengeticket 免扣，旧账补余额。 |
| G7-234 | 副本/轶闻 | internal/modules/challengemap/service.go:149-199,265-368；internal/modules/challengemap/state.go:202-229 | P1：轶闻上限 90、confirm 扣 strain 已对齐，但正常通关 finish_type=1 不返还，札记入场免扣未实现（与 G4-123 同）。建议：finish(1) 返还 attempt 扣点并按票据规则免扣。 |
| G7-328 | 拳脚 | internal/modules/meridian/action.go:69-132,137-240；internal/modules/fist/service.go:873-1036 | P1：lianGongStart/xiuLianStart 只记录 XinShen/Tili 字段，不扣 xsCurr 与练功体力（fist 模块也无扣减接口），finish 也不回加；心神与笃志可无限使用。建议：在 Start 扣 xsCurr/tili 并落盘、Finish 按规则回加，或统一并入 fist 账本。 |
| G7-329 | 拳脚 | internal/modules/fist/service.go:395-399 | P1：finish_fist_task 在奖励含 type=3 道具且 bagEnough!=1 时直接 errcode1“背包空间不足”拒绝；客户端/官方语义是允许完成并把道具邮寄/记待领。建议：bagEnough=0 仍结算并记账，type-3 奖励走 mailbox 或待领附件，回包照常含 reward。 |
| G7-359 | 经脉/领悟 | internal/modules/meridian/insight.go:442-499；tools/contentgen/custom_meridian.go:258-272 | P1：advanceMissing 用 containsString 或单串相等匹配 wxclassify，不按 # 拆分多分类；roleSkills 统计所有已学技能（含自创/基本功/知识），未按客户端排除口径，NeedTotal 与分类计数可偏差导致合法晋升被拒或误判。建议：拆分逗号/# token 匹配，排除 selfCreated 与 type 1/6/7 等，补快意剑法/一刀流单测。 |
| G7-419 | 地图/杂项 | internal/modules/mapshop/handlers_activity.go:286-318；internal/modules/dailymisc/service.go:42-50 | P1：update_daily_point 写 _mapshop 日账（daily.FzMax/QuestionPoint），dailymisc get_daily_board/get_daily_reward 读角色 daily_point/_dailyMiscState，二者无桥接；答题活动积分永远进不了榜单/奖励。建议：写入榜单实际读取的账本或让 get_daily_* 合并读 _mapshop 日账。 |
| G7-445 | 经脉/领悟 | internal/modules/meridian/service.go:333-371,509-615 | P1：FinishVessel/FinishBreakThrough 不校验 now>=FinishTime，可立即完成跳过 60s~50280s 计时；StartBreakThrough 不校验当前图窍关全通/非最高层，Finish 不校验前置。建议：Finish 校验 slot.active、id 匹配、now >= finishTime-2s，破境要求本图 groove 全激活；Start 校验前置与层级。 |
| G7-450 | 自创/传承/神兵 | internal/modules/selfskill/service.go:263-349,459-532；internal/modules/inheritskin/inherit.go:177-184；internal/modules/selfskill/doc.go:36,46,66 | P1：自创书名/招式名与继承人名服务端只做非空/长度（继承名）/本账号重名，未接屏蔽词表、未校验官方全局重名（doc 明示 Name::isForbid 未接）；客户端本地校验可被绕过。建议：三处统一调用 shenbing.BlockedWord 或公共屏蔽词模块+长度检查，complete_book 对照官方技能名去重。 |

### 域 E（33）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-23 | 账号/建号 | internal/modules/account/handler.go:33-113；internal/modules/account/store.go:217-261 | create_account userid=-1 落入 default 分支回 errcode=0+active_userid（官方 UserController.class.php:221 对已存在 uuid 回 errcode=1）；userid=-3 每次重试都会 CreateRole/新建 userid，非幂等，重复请求会造出多个角色。 |
| G0-30 | 安全/存档 | internal/modules/saves/handler.go:123-176；internal/modules/saves/document.go:22-53,129-191 | 服务端以客户端存档为真源，除 serverOwnedFields 合并外不做属性/货币/成长/时间上限校验，也无递归 sanitize_numbers、NaN/inf/超大值清洗与 lastgood；严格 JSON 解析虽拒绝非法字面量，但 handler 会静默隔离回 errcode=0。存在篡改倍率/属性直通与坏值风险。 |
| G0-41 | 存档 | internal/modules/saves/handler.go:123-176；internal/modules/saves/document.go:22-53,129-191 | 服务端以客户端存档为真源，除 serverOwnedFields 合并外不做属性/货币/成长/时间上限校验，也无递归 sanitize_numbers、NaN/inf/超大值清洗与 lastgood；严格 JSON 解析虽拒绝非法字面量，但 handler 会静默隔离回 errcode=0。存在篡改倍率/属性直通与坏值风险。 |
| G1-07 | 存档/导出导入 | internal/modules/savetransfer/progress.go:18-24；internal/modules/savetransfer/service.go:130-233；internal/modules/savetransfer/archive.go:259-270 | 导出 v3 仅含 slotsBought/profiles/wallets/mailboxes/notices 与各角色档；未包含账号级 SQLite 状态（inheritskin_chain/theme、archive_accounts 邮箱/分区、archive 统计等）。跨安装包恢复会丢皮肤/传承/账号元数据，且不兼容真实 Python v1/v2 包。 |
| G1-10 | 存档/协议 | internal/modules/saves/handler.go:134-143；internal/modules/saves/document.go:22-53 | Lua JSON 的 \' 转义未做兼容替换，json.Unmarshal 直接失败；handler 仅 quarantine 并回 uploadOK(errcode=0)，客户端认为上传成功而服务端永远停旧档（精力/背包不一致的根因）。应先修 \' 再校验，失败显式报错。 |
| G1-101 | 登录/协议 | internal/modules/account/login_payload.go:59-91；build/decoded_assets/src/app/views/layer/ControllLayer.lua:2675-2700 | get_game_user_info_2 的 data/role 未下发 arsenal_level、weaponhold_level（也未下发 bag_level/warehouse_level）；客户端 ControllLayer 2687-2700 依赖这些字段校正神兵携带/拥有上限，缺失会沿用本地旧值/默认值。 |
| G2-05 | 存档 | internal/modules/account/handler.go:116-140；internal/modules/account/store.go:217-261；internal/modules/archive/service.go:149-152 | 重置没有在单事务里「只清当前 role_id 命名空间并复用当前槽」：create_role 提交新角色后等客户端上传，旧角色仍留在 role_saves/account_slots（非归档、非清理），中途失败留下旧档与新 pending 割裂状态。 |
| G2-09 | 存档 | internal/modules/account/handler.go:116-140；internal/modules/account/store.go:217-261；internal/modules/archive/service.go:149-152 | 重置没有在单事务里「只清当前 role_id 命名空间并复用当前槽」：create_role 提交新角色后等客户端上传，旧角色仍留在 role_saves/account_slots（非归档、非清理），中途失败留下旧档与新 pending 割裂状态。 |
| G2-120 | 书匣/存档 | internal/modules/saves/handler.go:134-175；internal/modules/saves/document.go:22-53；internal/modules/roledata/items.go:180-260 | 收档不校验/归一 literaryBox（缺 literaryId、itemId 错、重复、count/exp 异常、表外行）；roledata 物品辅助仅读取时跳过不支持形状，坏行仍原样落库并下发客户端，可能触发渲染崩溃。应补 normalize_literary_box 与隔离证据。 |
| G3-104 | 存档/导入 | internal/modules/savetransfer/archive.go:33-39,259-270,285-354 | HTTP 导入只接受 manifest.Format 精确匹配 v3（ff-go-save/3）或 legacy fzjh-save-export/2；无 version 字段的 v1/v2 旧包不按路径推断，v1 直接拒绝；真实 Python v2 含 roles/*/meta.json、roles/*/state/*、account/*.json 会被判 unexpected/extra 拒绝。 |
| G4-05 | 存档/角色作用域 | internal/modules/saves/store.go:199-214；internal/modules/saves/handler.go:164-176 | putRoleSaveTx 每次上传都清空该账号全部 account_slots.active 并把上传角色所在槽设为 active；它不改 accounts.active_userid，导致切档后到达的延迟旧档上传使 account_slots.active 与 accounts.active_userid 分叉/抢回旧角色。应只在当前角色或显式切档时切换指针并同步两处。 |
| G4-10 | 存档/下载 | internal/modules/saves/handler.go:187-226；internal/modules/saves/document.go:22-53 | 下载只有一条路径，无净化、无 lastgood 回退，响应与落盘未做统一投影；损坏档直接 errcode=1。应统一 sanitize 并保留 lastgood，响应与落盘同一文本。 |
| G4-14 | 角色/数值 | internal/modules/saves/handler.go:123-176；internal/modules/saves/document.go:22-53,129-191 | 服务端以客户端存档为真源，除 serverOwnedFields 合并外不做属性/货币/成长/时间上限校验，也无递归 sanitize_numbers、NaN/inf/超大值清洗与 lastgood；严格 JSON 解析虽拒绝非法字面量，但 handler 会静默隔离回 errcode=0。存在篡改倍率/属性直通与坏值风险。 |
| G4-17 | 存档/服务端 | internal/modules/saves/handler.go:123-176；internal/modules/saves/document.go:22-53,129-191 | 服务端以客户端存档为真源，除 serverOwnedFields 合并外不做属性/货币/成长/时间上限校验，也无递归 sanitize_numbers、NaN/inf/超大值清洗与 lastgood；严格 JSON 解析虽拒绝非法字面量，但 handler 会静默隔离回 errcode=0。存在篡改倍率/属性直通与坏值风险。 |
| G4-28 | 存档/下载 | internal/modules/saves/handler.go:187-199；internal/modules/archive/service.go:165-188；internal/modules/account/handler.go:116-140 | Go 无 active_role.json，下载直接按请求头 userid 找档（缺失即 errcode=1 让客户端进建号），accounts.active_userid 残留/错位时无回落到有效槽的自愈；create_role 也不检查 active 槽已有角色/存档而直接新建。应下载前校验指针并回落有效槽，active 槽已有档时要求显式重置标记。 |
| G4-73 | 通用/幂等 | internal/modules/festival/handlers_events.go:287-313；internal/modules/miscsystems/official.go:508-576；internal/modules/economy/handler.go:176-247 | 多数领奖接口已做 got/receipt 校验，但七夕奖励、周年商店兑换、通用货币上报仍存在不幂等路径；IDEM 清单剩余项未系统闭环（无统一写接口幂等入口/重放测试）。 |
| G4-75 | 通用/幂等 | internal/modules/festival/handlers_events.go:287-313；internal/modules/miscsystems/official.go:508-576；internal/modules/economy/handler.go:176-247 | 多数领奖接口已做 got/receipt 校验，但七夕奖励、周年商店兑换、通用货币上报仍存在不幂等路径；IDEM 清单剩余项未系统闭环（无统一写接口幂等入口/重放测试）。 |
| G5-21 | 存档 | internal/modules/saves/handler.go:145-154；internal/modules/savetransfer/module.go:148-159 | 上传遇到不属于当前 userid 的文档只回 409「存档属于其他角色」，data 只有 primeryKey，没有 importPending 字段；外来档/跨角色上传也没有 importPending 返回分支，客户端无法转入重新下载流程。 |
| G5-38 | 存档 | internal/modules/saves/handler.go:123-176；internal/modules/saves/document.go:22-53,129-191 | 服务端以客户端存档为真源，除 serverOwnedFields 合并外不做属性/货币/成长/时间上限校验，也无递归 sanitize_numbers、NaN/inf/超大值清洗与 lastgood；严格 JSON 解析虽拒绝非法字面量，但 handler 会静默隔离回 errcode=0。存在篡改倍率/属性直通与坏值风险。 |
| G7-103 | 旧档迁移/易金 | internal/modules/activity/doc.go:150-160；internal/modules/zhenpinge/doc.go:80-88；internal/modules/savetransfer/archive.go:259-354 | Go 活动状态明确没有旧档 v2 迁移（旧 integral/bought/stock、天缘 keys/state 等）；legacy 备份又无法导入真实 Python 状态文件，旧档积分/已购待领奖励会丢失或被锁死。需补旧档导入/迁移或明确边界并提示。 |
| G7-104 | 旧档迁移/天缘 | internal/modules/activity/doc.go:150-160；internal/modules/zhenpinge/doc.go:80-88；internal/modules/savetransfer/archive.go:259-354 | Go 活动状态明确没有旧档 v2 迁移（旧 integral/bought/stock、天缘 keys/state 等）；legacy 备份又无法导入真实 Python 状态文件，旧档积分/已购待领奖励会丢失或被锁死。需补旧档导入/迁移或明确边界并提示。 |
| G7-233 | 存档/自愈 | internal/modules/saves/handler.go:123-176；internal/modules/saves/document.go:22-53,129-191 | 服务端以客户端存档为真源，除 serverOwnedFields 合并外不做属性/货币/成长/时间上限校验，也无递归 sanitize_numbers、NaN/inf/超大值清洗与 lastgood；严格 JSON 解析虽拒绝非法字面量，但 handler 会静默隔离回 errcode=0。存在篡改倍率/属性直通与坏值风险。 |
| G7-249 | 存档/多角色 | internal/modules/archive/module.go:18-20；internal/modules/archive/service.go:149-152；internal/modules/archive/store.go:314-361 | archive.PurchaseSlot 已实现但全仓无调用方；shop 未接 cundangwei 商品/扣款，购买存档位无可达路径，也无失败退款联动。需在 shop buy_goods_3 识别 cundangwei 同请求调用 archive.Purchase，失败退款。 |
| G7-250 | 存档/多角色 | internal/modules/savetransfer/archive.go:33-39,312-354,446-519；internal/modules/savetransfer/model.go:5-12 | v3 的 1..5 槽位独立模型正确，但宣称兼容的 legacy fzjh-save-export v2 仅支持精简布局，无法导入 Python 真实 v2（meta/state/account 文件被拒）；v1 完全不支持。应与 Python v2 布局兼容或收缩兼容声明。 |
| G7-268 | 历史/通用 | internal/modules/saves/document.go:129-161；internal/modules/saves/handler.go:134-143；internal/modules/shop/handlers_vault.go:67-85 | 历史汇总项在 Go 仍有残留：ckLimit 收档未 max 合并（G1-78）、Lua \' 转义未兼容（G1-10）；两项均为客户端旧档/诊断文本触发的回归点。 |
| G7-323 | 存档/登录/角色作用域 | internal/modules/account/login_payload.go:59-67；template/src/fzjh.android1/src/modules/Shop/Goods.php:335-341；build/decoded_assets/src/app/views/layer/ControllLayer.lua:2557-2567 | account.guanqialimit 固定为空对象；官方 Goods::getUserGuankaLimit(cid) 返回用户 fuben 权益映射或 Game::getFubenConfig() 配置映射。客户端遍历该 map 写 m_volume，空 map 会造成关卡卷解锁缺失/仅首卷。应按官方权益源返回已购/配置的 volume 映射，不要返回空对象。 |
| G7-324 | 存档/登录/角色作用域 | internal/modules/account/login_payload.go:89-90,160-168；internal/modules/challengemap/state.go:59；internal/modules/challengemap/doc.go:1-100 | get_game_user_info_2 的 challengeMapCompleted 只回显角色档同名字段，未从服务端 _challengemap.finished 派生；服务端通关记录重登不回填，依赖通关解锁的经脉玄络条件可能失效。应从当前角色 _challengemap.finished 生成 map_id 数组（缺失时省略键）。 |
| G7-325 | 存档/登录/角色作用域 | internal/modules/saves/handler.go:187-199；internal/modules/archive/service.go:165-188；internal/modules/account/handler.go:116-140 | Go 无 active_role.json，下载直接按请求头 userid 找档（缺失即 errcode=1 让客户端进建号），accounts.active_userid 残留/错位时无回落到有效槽的自愈；create_role 也不检查 active 槽已有角色/存档而直接新建。应下载前校验指针并回落有效槽，active 槽已有档时要求显式重置标记。 |
| G7-414 | 存档/登录/角色作用域 | internal/modules/archive/service.go:189-191；internal/modules/account/handler.go:143-216；internal/modules/saves/handler.go:77-185 | 黑名单检查只存在于 POST /api/v5/login（成品客户端已不实例化 StartGameLayer，无活调用）；get_game_user_info_2 与 save_upload 均不检查 account.Blacklisted，黑名单玩家可正常进游戏/上传。应前移到保存上传或登录信息接口。 |
| G7-415 | 存档/登录/角色作用域 | internal/modules/gameapi/module.go:392-416；internal/modules/archive/handler.go:132-171 | 活接口 get_partition_list2 仍返回硬编码 list 与 user.active_partition=0，且无 email；switch_partition2 写入 archive_accounts.partition_id/email 后读不回来。应像 archive.handlePartitionList 一样读当前账号真实 partition/email。 |
| G7-485 | 角色作用域 | internal/modules/saves/handler.go:187-199；internal/modules/archive/service.go:165-188；internal/modules/account/handler.go:116-140 | Go 无 active_role.json，下载直接按请求头 userid 找档（缺失即 errcode=1 让客户端进建号），accounts.active_userid 残留/错位时无回落到有效槽的自愈；create_role 也不检查 active 槽已有角色/存档而直接新建。应下载前校验指针并回落有效槽，active 槽已有档时要求显式重置标记。 |
| G7-502 | 幂等/事务 | internal/modules/dreamworld/service.go:389-436；internal/modules/dreamworld/doc.go:120-125 | upload_event_record 只检查待结算总成本不超 dreamCoins，然后直接追加 Pending（无按事件 id/count 或 requestId 去重）；响应丢失重试会重复追加，楼层结算时重复扣币/重复计天赋。 |
| G7-504 | 幂等/事务 | internal/modules/contentfill/service_teacher.go:371-426；internal/modules/mapshop/handlers_activity.go:354-407 | fresh_task_by_yuanbao / speed_up_teacher_task 用 UnixNano 生成每次唯一幂等键，重试必重复扣元宝且无状态水位；refresh_fuben_by_yuanbao 幂等键绑定 book.N，重试会推高 N 再扣一次。应使用客户端 trans_id 或服务端状态水位做幂等。 |

### 域 F（8）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G2-69 | GM | 影子键：`gm/handlers_task.go:38-49`（`teacherTask`）、`:75-91`（`tasks`）、`:171-186`（`_hangup` map）；`gm/handlers_misc.go:124-136`（`_dreamWorld`）、`:155-175`（`_gmAnniversary`）、`:334-353`（`_gm | 多个 GM 端点仍写调试键/错误形状：`test_update_task` 写 `tasks`（tasksystem 读 `_tasksystem`）、`test_reset_task` 写 `teacherTask`（social 真实为 `_teacherBuild.task/count...`）、`resetDailyRecord` 写 `_gmDaily.respect`（dailymisc 读 `_dailyMiscState |
| G3-67 | 雅士/特权 | `activity/cuilian.go:270`、`activity/danqing.go:488` 硬编码 `s.now().Unix()+365*86400`；对照 `account/login_payload.go:49-55`、`shop/handlers_store.go:50-67` 读 `_shop.privilege.yashi_expir | 部分活动回包仍返回近似永久雅士到期时间，而特权账本 `yashi_expired_time` 未变，客户端显示已拥有但真实特权过期；应统一读 `_shop.privilege`（无则回 0）。 |
| G3-85 | GM/检索 | `gm/handlers_misc.go:14-33`（`if num < 1 { num = 1 }`） | GM 物品发放把 0/负数强改为 +1，既不支持负数扣减，也未限制上限；输入 `-5` 反成 +1 发放。修复：`num<0` 走 `role.SpendItem(itemId,-num)` 并对不足报错，`num==0` 拒绝，增加合理上限。 |
| G4-18 | 系统/内嵌服务 | `android/bootstrap/src/io/aliveranme/ff/BootstrapApplication.java:42-48,91-96,117-155,237-260` | Java 启动器只启动一次 Go 进程（250-260），进程退出仅记录退出码，无存活检查/自愈重启；门 7901 线程常驻，连接会等待 7902 超时 90 秒后失败，复现“闸门在、服务端没人接”。建议保存 Process 句柄，按 3 秒健康检查/退出回调重启（限次）或及时关闭闸门并提示。 |
| G7-332 | GM/调试 | `gm/handlers_task.go:38-49`；`gm/handlers_misc.go:413-426,503-511,538-565`；`saves/document.go:129-160`（serverOwnedFields 不含 `officialType/officialAchievement/_flags/_dayFlags/_timeL | GM 清理/重置只改服务端角色档，下一次客户端存档上传会用本地旧值覆盖（`officialType/officialAchievement`、`_flags` 美容丸、`_timeLimitFlags` 乡省试、`teacherTask` 都不在 serverOwnedFields，且 `teacherTask`/`_gmDaily` 本身也非真实键）；清理不持久。修复：把上述权威字段加入 serverOwnedFields 合并保护， |
| G7-333 | GM/调试 | `gm/handlers_task.go:173-178`；`hanguptask/state.go:17,91-98,116-125` | 重置挂机分支清空 map 并写 `version`，把真实 `_hangup` JSON 字符串覆盖为 map，`hanguptask` 侧状态归空；Go 无全局 `hangupVersion`，版本在 `state.NextVersion`/各 task 版本中，GM 重置后客户端清 0、服务端 `NextVersion` 可能残留或状态丢失，下次 start 仍可能版本不一致。修复：在 hanguptask 状态上执行 reset（ |
| G7-334 | GM/调试 | `dailymisc/handlers_misc.go:360-377`（`get_martial_upgrade_currency` 读 `role.Int`）；`gm/handlers_currency.go:73-95`（`test_add_martial_currency` 加 `wallet.Ledger`）；对照 `shenbing/servic | GM 加四币进钱包，面板余额接口仍读角色档 `role.Int(name)`，按钮后显示旧值并可重复叠加；面板读数与真实扣费账不同源。修复：`get_martial_upgrade_currency` 像 `shenbing` 货币列表一样读 `wallet.Ledger.Balance`（或应答回写四币余额）。 |
| G7-412 | 未实现接口 | `contentfill/service_teacher.go:328-365`（`is_get: nil`、`reward: []any{}`、`reward_id=row.RecordID`，写 `_contentfill`）；`contentfill/state.go:11,24-42`；`tasksystem/zhipai.go:16-80`（读 ` | 指派记录与奖励领取割裂：记录写到 `_contentfill.zhipai.records`（无 `is_get`/`reward` 真实值），`get_zhipai_task_reward` 却读 `_tasksystem.zhipai.records`，导致奖励按钮不出现、奖励接口永远找不到记录；且 `is_get` 应回 `"N"/"Y"`。修复：统一记录账本（tasksystem 或 contentfill 一方读取另一方），补 |


## P2（119 条）

### 域 A（23）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-142 | 活动 | internal/modules/contentfill/service_festival.go:15-57 | get_activity_list 按 type 默认 1 可跑通并有红点，但 isSign 依赖从未写入的 _contentFill.activity.signed，红点恒 N；建议把 isSign 接到签到账。 |
| G0-145 | 活动/签到 | internal/modules/dailymisc/handlers_sign.go:50-64,182-205; internal/modules/contentfill/service_festival.go:30-41 | 签到赛季 75、49 天锚点、补签 20 元宝、签到账唯一均已实现；但红点 isSign 与签到账不通 (见 G0-142)。 |
| G0-146 | 活动/配置 | internal/modules/festival/handlers_spring.go:84-111; internal/modules/contentfill/service_festival.go:21-33 | 春节上架走官方时间窗，但 contentfill 红点仍读另一份 20 条 activities.json 名单且无到期过滤，上架判定未真正统一。 |
| G2-44 | 活动/钱包 | internal/app/app.go:262-266; internal/modules/contentfill/service.go:253-264 | activity/festival 已注入 _miscextra.recharge.TotalRecharge，但 contentfill 的 SetRechargeTotal 未在组合根接线，首充/累充面板仍恒 0。 |
| G2-51 | 活动 | internal/modules/shop/handlers_store.go:299-322; internal/modules/shop/assets/privilege.json | 补领接口仅校验名士有效并回显 days，不按 not_received_days 补发；内容层 not_received_days 仍为 0，入口仍隐藏。 |
| G3-57 | 名士/钱包 | internal/modules/shop/handlers_store.go:849-869 | 每日福利按游戏日唯一并真实入账 yuanbao/money/meiyu/yinpiao；但 title_receive_per_day 的 exp=10000、pot=10000 未入账。 |
| G4-114 | 活动/签到 | internal/modules/dailymisc/handlers_sign.go:219-286 | 补签真扣 20 元宝、银票真入账、服务端校验今天/未来/赛季已做；但银票取 25+rand(0..30)=25..55 (官方 25+rand(10,30)=35..55)，且仅信客户端 is_homeland 不校验家园与创建日。 |
| G4-115 | 日切/通用 | internal/modules/dailymisc/handlers_misc.go:13-16; internal/modules/miscsystems/state.go:118-135; internal/modules/shop/state.go:375-390 | UNIX 纪元整除已消除；但日/周切口径仍不统一 (科举 ISOWeek、miscsystems 自然日 00:00、部分模块 05:00)，未统一到 05:00。 |
| G4-116 | 日切/论剑 | internal/modules/biwu/state.go:245-250 | 论剑周键已改周三，但取周三 00:00 (未 -5h)，与统一 05:00 日界/客户端刷新存在 5 小时偏差。 |
| G7-39 | 活动/时间窗口 | internal/modules/activity/danqing.go:17-31; internal/modules/festival/handlers_spend.go:62-72 | 丹青/珍品/秘宝等窗口均按常开处理，无显式开关或过期拒绝；建议按产品口径加配置开关。 |
| G7-50 | 活动/产品 | internal/modules/activity/doc.go:152-158; internal/modules/festival/doc.go:76-82 | 常开窗口无显式开关、旧 pending 无人工恢复工具、无 requestId 的串行重试未全量持久幂等。 |
| G7-76 | 活动/通用 | internal/app/app.go:300-330; internal/officialapi/dispatcher.go:31-58 | 无活动级统一功能开关/暂停名单，风险活动入口无法一键关闭。 |
| G7-117 | 活动/产品 | internal/modules/activity/doc.go:152-156; internal/modules/festival/doc.go:49-52 | 所有活动窗口默认常开且无显式配置开关。 |
| G7-131 | 产品/活动 | internal/modules/activity/doc.go:152-156 | 活动长期开放为硬编码策略，缺产品口径配置化窗口。 |
| G7-147 | 活动/名士登录 | internal/modules/festival/handlers_login.go:187-242 | 官方 8 个 activityId 之外仍回退硬编码布衣/名士/豪侠三页×7 天，未按官方无匹配即拒绝。 |
| G7-151 | 活动/随机面具 | internal/modules/miscsystems/mask.go:72-80; internal/modules/miscsystems/doc.go:111-113 | 随机面具仍扁平池均匀 rand.IntN，无官方 MaskRandomGroup/Probability 权重与保底。 |
| G7-152 | 活动/梦境补给等 | internal/modules/dreamworld/service.go:723-840; internal/modules/dreamworld/doc.go:251-257 | 梦境/Boss 奖励组缺官方 dream_reward_roles/dream_reward_floor，按客户端 Rewards.lua 展开或回退，未接官方概率表。 |
| G7-305 | 活动 | internal/modules/dailymisc/handlers_sign.go:219-286 | 补签扣 20 元宝与银票入账已做；但银票取 25..55 (官方 35..55) 且仅信客户端 is_homeland。 |
| G7-365 | 每日/观影/杂项 | internal/modules/miscsystems/official.go:96-142 | 美誉已按称号档位真实入账并日切一次；但 yinpiao 恒 0 (家园银票 120/90/70 未实现)。 |
| G7-422 | 活动 | internal/modules/festival/handlers_user.go:223-256 | set_answer_status 用 2 表示领奖/失败同态且无日期键不重置，pass_num 清零；缺“已领=3/失败=3”分离与日切。 |
| G7-430 | 每日/观影/杂项 | internal/modules/dailymisc/handlers_misc.go:92-121 | get_login_yuanbao 把当前钱包元宝全余额放进 data.item.yuanbao，客户端会弹“元宝+全部余额”；应只回本次增量或移除。 |
| G7-506 | 日切/周期 | internal/modules/dailymisc/handlers_misc.go:13-16; internal/modules/shop/merchant_handlers.go:305; internal/modules/miscsystems/state.go:118-135 | 纪元整除已修复；但仍有 ISOWeek/本地 00:00 与 05:00 混用，未统一 gametime 口径。 |
| G7-507 | 日切/周期 | internal/modules/biwu/state.go:245-250 | 论剑周界为周三 00:00，非统一周三 05:00。 |

### 域 B（24）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-37 | 经济/价格 | `internal/modules/shop/handlers_store.go:455-524,618-620` | 服务端忽略客户端 `mark`（未采信），但未实现符惠印/符灵印折扣与免单资格重算；`get_goods*`/`buy_goods_3` 恒按全集原价。建议按角色存档重算 isDiscount/isFreeSingle。 |
| G0-49 | 支付/回归 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89`; `platform/protocol/session.go:213-214` | update_order_state/get_wx_order_info/get_game_product_info 已注册，但 `v1/createOrder`、`v1/queryOrder` 仍无路由。 |
| G0-71 | 商人 | `internal/modules/shop/content.go:448-474`; `shop/handlers_market.go:100-108,316-329` | 无 priceSrc 字段，旧货车/黑市/冥币等派生价未标注 official/derived，也未固化白名单。 |
| G0-72 | 商人 | `internal/modules/shop/content.go:448-474` | 有官方 price 时优先，但无官方价按 100×档位、黑市/游商×2 推算，且行内无 priceSrc 标注。 |
| G0-113 | 登录/背包 | `internal/modules/account/login_payload.go:59-91`; `economy/state.go:142-162` | 登录响应未下发 bag_level/warehouse_level（服务端可反查但未注入），重登可能显示错档。 |
| G1-14 | 支付/经济 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89` | 4 条支付缺口：update_order_state/get_wx_order_info/get_game_product_info 已非 404，但 v1/createOrder、v1/queryOrder 仍无路由。 |
| G1-111 | 神兵/背包 | `internal/modules/economy/service.go:155-181`; `roledata/items.go:40-112` | 发物品/一键神兵不校验背包与神兵格数上限，满包仍 AddItem 溢出（全服务端无容量校验）。 |
| G2-35 | 挂机/钱包 | `internal/modules/saves/document.go:126-176`; `roledata/document.go:119-155` | 客户端上传的小数 money 原样保留，role.Currency 对非整数返回 0，商店/家园显示碎银为 0；未 floor/归一。 |
| G2-36 | 钱包 | `internal/modules/roledata/currency.go:10-64`; `saves/document.go:126-176` | 上传的负数角色币值不归零也不拒绝，余额可为负；无钱包对账 409，但显示/判定异常。 |
| G2-170 | 支付 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89`; `platform/protocol/session.go:213-214` | 3/5 接口已有明确失败/成功，v1/createOrder、v1/queryOrder 仍无路由；未隐藏充值入口（单机产品决策待定）。 |
| G3-25 | 师门/背包 | `internal/modules/economy/service.go:155-181`; `roledata/items.go:40-112` | 全服务端无背包容量校验/满包错误码，任务/兑换物品一律 AddItem；客户端无法获「背包满」提示原因。 |
| G3-88 | GM/物品 | `internal/modules/economy/service.go:155-181`; `economy/handler.go:72-102` | addItemCount 不区分虚拟商品/货币与可实例化物品，可将货币键写入 items 堆叠，客户端查无模板。 |
| G4-35 | 协议/支付 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89`; `platform/protocol/session.go:213-214` | get_game_product_info/update_order_state/get_wx_order_info 已实现；v1/createOrder、v1/queryOrder 仍缺失（404）；签名覆盖随协议统一解密，无单独遗漏。 |
| G4-92 | 钱包/上限 | `internal/modules/wallet/ledger.go:347-354`; `roledata/currency.go:22-48` | 钱包账本写入夹 [0,1e12] 且 delta 同步；角色档非元宝货币 AddCurrency 不设上限，两侧仍可能分叉/超限。 |
| G5-20 | 钱包 | `internal/modules/wallet/ledger.go:14-15,350-352` | 单笔/总额 >1e12 被静默夹取到 MaxValue，无法保留 2^53+1 精确值；与旧断言冲突，需产品定口径。 |
| G5-30 | 支付 | `internal/modules/diagnostics/module.go:78-89` | get_game_product_info 恒回 errcode1「商品不存在」，未按充值目录返回 goods.name/real_price/yuanbao/pay/enc_session 只读数据。 |
| G5-74 | 商店 | `internal/modules/shop/prestige_handlers.go:79-99` | needSw 恒 0；time/total 用库存，未标注数据缺口，未复刻每日/总限与声望门槛。 |
| G6-38 | 协议/支付 | `internal/modules/payments/module.go:96-109`; `diagnostics/module.go:78-89`; `account/handler_extra.go:477-553` | 4 条支付缺口部分补齐；v1/createOrder/queryOrder 仍缺；local short-circuit 为乐观成功，需文档/开关约束。 |
| G7-134 | 商店/权重 | `internal/modules/shop/merchant_handlers.go:53-69,241-283` | 未实现官方 Lottery 加权无放回；weight 未读取，breaksr（shownums=4）下发全部 32 行。 |
| G7-155 | 商店/旧式商人候选 | `internal/modules/shop/handlers_market.go:287-337` | 对任意 npc_id 都返回随机 10 件（含未确认地图路由候选），存在给不可交易 NPC 凭空造货。 |
| G7-157 | 商店/新 NPC 候选 | `internal/modules/shop/handlers_market.go:287-337,458-511` | 未区分活动同名 NPC 与未确认候选，统一随机池；行为仍为造货。 |
| G7-297 | 商店 | `internal/modules/shop/handlers_store.go:756-868` | 名士每日福利按 gameDay 每日一次 + trans_id 收据 + 真入账（元宝/碎银/美誉/银票）；未发 title_receive_per_day 的 exp/pot 属性。 |
| G7-416 | 商店 | `internal/modules/shop/handlers_store.go:469,509` | get_goods/get_goods_2 恒回 discount=1；无折扣应回 0/nil，有折扣回 0.9/0.8/0.6。 |
| G7-471 | 钱包/账本 | `internal/modules/wallet/ledger.go:347-354`; `roledata/currency.go:22-48` | 钱包写入统一夹 [0,1e12]，角色档非元宝写入无上限，仍可超限分叉。 |

### 域 C（17）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-95 | 家园/身世 | `homeland/land.go:542-617`; `homeland/state.go:568-585` | 状态推进/幂等已写 `shenshi_status=3` 且防重复；但 `objId` 不匹配/为空直接「仆人信息不存在」，无单人兜底。 |
| G1-41 | 师门/GM | `gm/handlers_misc.go:66-76` | GM 一键满级把各建筑 `lv=10`、`diligent=featscount=1e6`，超出各建筑表内最大等级与上限。 |
| G1-66 | 家园/家具 | `worldmap/service.go:424-448` | `map_furniture` 下发前不校验家具 `fjId` 是否仍在房间集合内；旧档/异常数据可下发挂空房的家具。 |
| G2-152 | 家园/引导 | `account/login_payload.go:25-29`; `worldmap/service.go:729-767` | 开启流程可写标记并登录开放；但登录 `hometch.switchs` 恒写 1，不读 `_map.home_switch` 关闭态；无 GM 快速完成家园引导同步。 |
| G3-28 | 师门/GM | `gm/handlers_task.go:13-48`; `gm/request.go:214-216`; `shop/handlers_market.go:1050-1055` | GM 重置只写 `teacherTask` 本地字段（日期 00:00），不归零服务端 `_shop.devote.today` 与指派次数。 |
| G3-29 | 师门/声望 | `social/service.go:117-121`; `social/social.go:15,274-297` | 每日声望上限 `PrestigeDay` 用本地零点 `today()`，非 05:00 游戏日。 |
| G5-39 | 门客/家园 | `homeland/person.go:1628-1633,1546-1626` | 日限/档位/忠诚随机/门客上限已实现；但 `gameDay()` 实际返回本地 00:00（注释写 05:00），日切点错误。 |
| G7-31 | 存档/门派 | `contentfill/store.go:33-141`; `saves/store.go:280-338` | 门派/日次数落 SQLite 共享表（不按角色拆分）；但存档归档导出/导入仅角色档，换机/导入不带走该世界级计数。 |
| G7-200 | 师门/易物堂 | `miscextra/shop.go:332-390` | 已先校验解锁+日限+全部材料余额，多材料预检失败不扣；但逐币种 debit 分多次钱包调用、无单事务，后一项失败可留部分扣款（并发/钱包异常时）。 |
| G7-212 | 家园/怪客 | `homeland/person.go:1546-1626,1628-1633` | 怪客/门客次数（3/2）、奖励档位 25/40/60 与 30/50/75、忠诚随机已对齐，不再无限发 50 银票；但 `gameDay()` 实为本地 00:00 而非 05:00（同 G5-39）。 |
| G7-433 | 师门/建设/名绩 | `social/teacher.go:263-268` | `donateNum/donateMax` 都填当前可捐档位数量，无每日捐献计数与上限；面板恒显示 N/N。 |
| G7-435 | 师门/建设/名绩 | `contentfill/service_festival.go:15-70`; `contentfill/state.go:46`; `contentfill/extensions/activities.json` | 活动名单读内嵌 `extensions/activities.json`（源自 fz_boot_server 上架清单，非官方 assets 快照），type=2 标记已看；但 `Activity.Signed` 无任何写入点，`isSign` 恒 N，未接签到模块真实状态。 |
| G7-442 | 家园/门客/家仆 | `homeland/life.go:97-120` | GM 家园测试位 type=7/8 只读 `dpId` 不认 `mid`，`datime` 按绝对时间戳写入；地皮缴费/回收测试不走真实地税流程。 |
| G7-457 | 社交/邮箱 | `social/content.go:96-112,235-254`; `social/social.go:258-271,275-307` | 头衔仍只下发 `rank==0` 列表；客户端 `__updateOnlyTitle` 只吃 rank!=0，rank 档头衔被过滤，语义仍反。 |
| G7-458 | 社交/邮箱 | `social/social.go:426-469,311-328`; `social/module.go:458-471` | 对外 userid/名字已用真实 userID/role.name；但祈福资料 `lv/menpai/sex/looks` 仍取客户端上行参数而非角色档，`get_group_rank` 仅回自己一条。 |
| G7-459 | 社交/邮箱 | `notice/module.go:69-76` | `get_help_document` 回 `{"url":""}`（非 nil），客户端 `url ~= nil` 仍打开空白页；应省略 url/回 nil 或配置真实地址。 |
| G7-460 | 社交/邮箱 | `mailbox/service.go:19-20,154-161`; `mailbox/store.go:146-214` | `EmailMaxNum=50` 只在列表上报，插入/投递不校验也不按优先级淘汰；邮箱可无限增长，与客户端文案不符。 |

### 域 D（27）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-17 | 战斗/PVP | internal/modules/account/login_payload.go:67-90；internal/modules/saves/handler.go:190-227 | P2：登录/下载路径均未向角色档下发 `_flags.PVP战斗状态=离线模式`；客户端 BaseMap:__connectWeb 仍可能尝试连 PVP/读本地 MapPvp。建议：三条下发路径补写该 flag，确保单机离线 PVP 拦截。 |
| G0-127 | 神兵/登录 | internal/modules/account/login_payload.go:67-90；internal/modules/economy/state.go:49-51；internal/modules/economy/content.go:180-205 | P2：神兵上限状态写在 _economy.arsenalLevel/weaponholdLevel（已与 warehouseLevel 分离），但登录响应未下发 arsenal_level/weaponhold_level（也不含 bagShenBingNumLimit/shenBingNumLimit 反查），客户端仓库/神兵面板等级可能显示默认。建议：登录按档位表反查并下发把数与档位。 |
| G2-19 | 传承 | internal/modules/account/login_payload.go:67-80；internal/modules/inheritskin/inherit.go:52-65 | P2：传承次数服务端以 inheritskin_chain 完成条数为准，canInherit 用链计数；但登录响应 role.inheritCount 恒写 0，与链/角色档口径不一致，客户端显示/门槛读取可能漂移。建议：登录用 chain 计数回填，去掉多处口径。 |
| G2-72 | GM/拳脚 | internal/modules/gm/handlers_task.go:102-190；internal/modules/hanguptask/state.go:101-125 | P2：GM test_get/update_hang_task 把 _hangup 当 JSON 对象读写，而 hanguptask 模块把 _hangup 存为结构化 JSON 字符串；read 恒空、update/reset 会以扁平对象覆盖整账，导致挂机记录丢失/无法重置。建议：GM 走 hanguptask.Service 的状态读写与 reset，统一 schema。 |
| G2-97 | 心神 | internal/modules/fist/service.go:1078-1093 | P2：jingNow 只在观察到的 role.jing != JingSeen 时清空 JingSpent；GM/存档把 jing 重设为同值时 JingSpent 不清零，仍误报资源不足（缺少角色档版本/mtime 判据）。建议：以角色档修改序号/版本或显式重置信号作缓存键，变化即清零 JingSpent。 |
| G2-105 | 自创/战斗 | internal/modules/selfskill/service.go:182-236 | P2：CreateZhao 在已有 creating 时沿用旧 templateId，未校验/用本次上行 methods 的 SkillByThird 模板回填；旧档 templateId 失效时客户端 SkillCreator 查不到模板。建议：methods 有效时回填 templateId=SkillByThird(methods).ID。 |
| G2-112 | 自创/存档 | internal/modules/selfskill/state.go:113-126,210-217 | P2：normalize 的 nextId 只扫描 books 忽略 creating；旧账 creating.id 较大时，成书后 nextId 仍停在较小值，下一本新书可能复用已有 id 覆盖客户端 createdSkillData。建议：maxID 同时纳入 creating 的 id。 |
| G2-162 | 挂机 | internal/modules/hanguptask/request.go:42-56；internal/modules/hanguptask/service.go:73-81 | P2：start_hang_up_task 只校验 extra 是对象，不校验 kongfu/luck/inheritAddition/shiSiZhenValue 为有限数字；缺失/非法请求仍会落挂机记录，埋下客户端无法收尾的旧局。建议：按规则要求四项必填有限数字，缺失立即业务拒绝且不落记录。 |
| G3-45 | 拳脚/存档 | internal/modules/fist/state.go:136-147；internal/modules/fist/service.go:690-694 | P2：读档 normalize 只把多槽 charUnused 截成末条，不把“charInUse 空、charUnused 有 1 条”的老档迁移到装备位；老档首次特性显示为未装备。建议：一次性 v1 迁移：charInUse 为空且 charUnused 非空时迁首条入 inUse，并写迁移版本标记。 |
| G3-111 | 传承/游戏 | internal/modules/inheritskin/doc.go:91-96 | P2：官方新角色资质继承/门派生灭/背包转移公式未实现（doc 明示跨系统继承未搬入）；传承只完成链、继承人档、皮肤与请教。建议：按官方表补公式或明确标注为扩展缺口，不伪造数值。 |
| G4-124 | 挑战/轶闻 | internal/modules/challengemap/state.go:208-229 | P2：loadAnecdote 以 AnecdoteMax=90 初始化并按存储值只升上限，但旧账 max=5 且当日已过时只抬 Max 不补 Number，仍只有 5；attempt 清理与 finish(2) 约束基本对齐。建议：旧上限<90 时把 Number 补到 90 并落盘。 |
| G6-42 | 传承/登录 | internal/modules/inheritskin/inherit.go:520-531 | P2：heirDocument 只补 userid/name/inheritCount，不按 Role.lua 模板补齐 inherit 22 字段与 inheritHistory；上行 roleData 缺字段时继承人档直接缺结构，客户端读 inherit.userid/ipairs(inheritHistory) 可崩。建议：落盘前 setdefault 补齐默认结构且不覆盖已有值。 |
| G6-49 | 传承 | internal/modules/inheritskin/inherit.go:422-446,520-531；internal/modules/inheritskin/store.go:257-288 | P2：服务端 chain 保存了历史/旧角色快照，但下载与预落盘不把服务端 history 投影到 role.inheritHistory，仅依赖客户端自写；客户端存档缺失/旧档时地图不出现历代前辈 NPC、无法请教。建议：下载与预落盘前按 history 投影 inheritHistory（尊重客户端已有条目/retireMap）。 |
| G6-50 | 传承 | internal/modules/inheritskin/inherit.go:520-531；internal/modules/inheritskin/store.go:257-288 | P2：多世服务端历史未与客户端 inheritHistory 合并投影，仅依赖客户端克隆逻辑；旧档/异常客户端历史不完整时新追加世不下发，第 2 世前辈 NPC/请教入口丢失。建议：实现按 userid+时间窗去重的合并投影，保留客户端字段并追加服务端新世、最多 5 条。 |
| G7-179 | 传承/多世 | internal/modules/inheritskin/inherit.go:520-531；internal/modules/inheritskin/store.go:257-288 | P2：同 G6-50，服务端未做多世历史合并投影，第二世及以后新增世完全依赖客户端自行写入 inheritHistory。建议：补齐服务端合并/去重/截断。 |
| G7-186 | 传承/展示 | internal/modules/inheritskin/inherit.go:520-531；internal/modules/inheritskin/store.go:257-288 | P2：同 G6-49，服务端 history 未投影到角色档 inheritHistory，下载后前辈 NPC 依赖客户端本地历史。建议：下载投影 inheritHistory。 |
| G7-187 | 传承/登录 | internal/modules/inheritskin/inherit.go:520-531 | P2：同 G6-42：预落盘/下发未补 inherit 默认模板与 inheritHistory，缺字段的继承档可直接导致客户端登录崩溃。建议：统一补全函数。 |
| G7-221 | 拳脚/特性 | internal/modules/fist/state.go:136-147；internal/modules/fist/service.go:690-694,1187-1259 | P2：charUnused 单槽归一、首次写 charInUse、无 cleared 过滤已对齐；但老档 charUnused-only 未迁移到 charInUse（与 G3-45 同），旧档特性仍显示未装备。建议：补一次性 v1 迁移标记。 |
| G7-261 | 拳脚/特性 | internal/modules/fist/state.go:136-147；internal/modules/fist/service.go:662-706,1187-1259 | P2：首次领悟写 charInUse、branchInfo 补仅特性技巧已对齐；缺旧档 charUnused→charInUse 迁移（与 G3-45 同），并需保证迁移一次性。建议：补迁移版本标记并在 GM 写入口前执行。 |
| G7-322 | 论剑/挑战/梦境 | internal/modules/dreamworld/service.go:595-604；internal/modules/dreamworld/content.go:241-257 | P2：梦内呓语只发“天随人愿”天赋加成的额外量（TalentYiyuBonus），没有任何基础产出；未解锁该天赋的号每次结算得 0，摘梦阁无法消费。建议：确认官方基础值；无表则按层/难度给基础呓语并叠加天赋加成。 |
| G7-326 | 拳脚 | internal/modules/homeland/zhao.go:172-260 | P2：zhao_practice 的 curr_num 已改为凝神丹并扣费，但回包缺少 max_num（未与 get_zhao_practiceInfo 同口径返回凝神丹上限），也未另字段返回精力/精力上限；客户端对练后显示可能缺上限。建议：补 max_num=currency_limit(ningshendan)，并按官方字段另回精力信息。 |
| G7-373 | 自创/传承/神兵 | internal/modules/shenbing/doc.go:108-109；internal/modules/shenbing/service.go:141-167 | P2：get_weapon_cuilian_num 只读 SQL 账；未合并角色档旧 shenBingItems[].cuilianitems/cuilianCount 作基线（doc 明示未合并），老武器熔兵返料拿不到如意。建议：空账时用客户端 cuilianCount 建基线或 min(账本, 上报)。 |
| G7-417 | 地图/杂项 | internal/modules/miscextra/board.go:291-332 | P2：榜单行数不足 10 时不做补位，body.list 仅真实行；客户端在 #list<10 时不渲染 body.mine，小服玩家看不到自己的名次。建议：按 ceil(len/10)*10 补位行（排序键 0，过 _row_of）。 |
| G7-418 | 地图/杂项 | internal/modules/miscextra/board.go:164-198 | P2：boardRow 未返回 guanzhi（officialType）与 zhengji（officialAchievement），藏书榜/排名行缺少官职政绩字段，客户端称号列恒显示白身。建议：boardRow 补 guanzhi/zhengji 数字字段。 |
| G7-451 | 论剑/挑战/梦境 | internal/modules/dreamworld/service.go:405-425,831-873；internal/modules/dreamworld/assets/rewards.json | P2：梦境币无产出：奖励表无 dreamCoins 条目，grantCurrency 仅发 dreamYiYu；get_event_record.point 恒 0，upload_event_record 的天赋事件扣费永远失败。建议：确认官方梦想币产出（结算/事件/奖励表）并补内容基线，余额不足拒绝事件并回 errcode。 |
| G7-452 | 论剑/挑战/梦境 | internal/modules/dreamworld/service.go:560-580,676-697；internal/modules/dreamworld/module.go:205-220 | P2：重复 dreamworld_complete/fond 结算命中持久签名后回放缓存 data 且 errcode=0；客户端以 errcode==1 表示“角色信息重复上传”，重试会再次弹结算/奖励。建议：重复请求回 errcode=1 或空 data，仅同签名短 TTL 可回放。 |
| G7-454 | 论剑/挑战/梦境 | internal/modules/biwu/service.go:1033-1050 | P2：can_watch_fight 已观战已回 errcode 2 + data.fid（该部分对齐）；但未实现 23 点关闭/休赛窗口回 errcode 6，客户端查看窗口可能错过专用分支。建议：按官方时间窗在 23 点后回 errcode 6。 |

### 域 E（22）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-35 | 安全/上报 | internal/modules/telemetry/module.go:62-79；internal/modules/account/handler.go:338-340 | 服务端不依赖客户端 Collection 本地队列，上报接口仅 Debug 日志/直接回 errcode 0，无去重、完整性校验与独立风控判定；report_cheat 空实现。若需要风控审计需补服务端去重与落库。 |
| G0-118 | 存档 | internal/modules/saves/document.go:22-53；internal/modules/saves/handler.go:134-175 | 存档按原始 JSON 原样存储，无数字/字符串时间戳钳制；若旧档含异常时间戳不会归一。建议在收档净化阶段加入兼容数字与字符串的 clamp。 |
| G1-78 | 储物/协议 | internal/modules/saves/document.go:129-161；internal/modules/shop/handlers_vault.go:67-85 | ckLimit 不在 serverOwnedFields，download 也不下发 applyCkLimit 合并；仅 get_storage_box/buy_storage_box 局部抬升，客户端旧档上传可把 ckLimit 覆盖回较低值。应在收档/下发按 max 语义合并储物箱容量。 |
| G2-02 | 存档 | internal/modules/saves/document.go:72-104；internal/modules/account/store.go:195-214；internal/modules/saves/store.go:187-215 | Go 以 role_saves.userid 作角色主键且无独立 display 别名，但下载 withPrimeryKey(document.go:93-99) 与上传 setUserID(document.go:72-82) 仍会直接改写角色档内 userid；若旧档/导入档需要保留显示别名会丢失或被强制覆盖。建议区分 role_id 与显示 userid，或至少保持文档既有 userid 不被覆盖。 |
| G2-23 | 存档 | internal/modules/archive/migrations/0001_archive.sql:72-110；internal/modules/archive/store.go:126-174,839-880 | archive_records/counters/game_time/product_marks 只按 account_id 分账，无 role 维度；重置角色既不清理也不隔离，新角色会继承上一世统计/标记。需按需拆入角色 state 或重置时按角色清理。 |
| G2-166 | 启动/协议 | cmd/ff-go-backend/main.go:77-90；internal/modules/system/module.go:37-39 | 服务启动只调用一次 srv.ListenAndServe，端口占用/绑定失败即退出，无重试与客户端可诊断错误码（只有 /healthz /readyz）。需对端口占用重试并明确上报失败原因。 |
| G2-169 | 协议/安全 | internal/modules/gameapi/module.go:378-390；internal/platform/auth/middleware.go:138-162；internal/platform/protocol/signature.go:27-53 | 无上行验签；/api/v5/get_token 在 publicPath 中且无鉴权，任何调用都会 RotateToken 覆盖全局响应签名 token（多客户端并发会互相打断签名）；无 /status 问题。至少应将会话 token 按会话/账号绑定并在发布模式收敛 get_token。 |
| G3-71 | 存档/导出 | internal/modules/savetransfer/archive.go:43-176；internal/modules/savetransfer/backups.go:89-163 | 导出在内存构建 zip 后直接写文件，未在落盘后重开 zip 逐条复核 size/sha256/条目；压缩器/磁盘短写/截断建议发布前复读校验。 |
| G3-81 | 存档/写盘 | internal/modules/savetransfer/backups.go:102-153；internal/platform/protocol/session.go:292-315 | 备份/密钥写盘 temp.Sync 后仅 os.Rename，未 fsync 父目录；断电可能回到旧文件名或丢新文件。需在 rename 后 fsync 父目录（兼容平台）。 |
| G3-116 | 存档/统计 | internal/modules/archive/migrations/0001_archive.sql:72-110；internal/modules/savetransfer/progress.go:18-24 | account_archive.records/counters/product_marks/game_time 不随备份迁移，也不按角色清理；属账号/世界级边界但在导出中完全缺失，跨机后统计/标记归零。需明确边界或提供开关迁移。 |
| G3-118 | 存档/迁移 | internal/modules/savetransfer/progress.go:18-24；internal/modules/archive/migrations/0001_archive.sql:2-16；internal/modules/savetransfer/archive.go:51-72 | v3 account.json 只保留 format/accountId/active/displayUserid/slots；archive_accounts 的 email/phone/login_count/partition/绑定等字段与 slot 的扩展元数据均未纳入导出，跨机导入后账号元数据丢失。 |
| G3-119 | 存档/迁移 | internal/modules/savetransfer/progress.go:72-76；internal/modules/savetransfer/restore.go:214-218 | validateProgress 只校验 slotsBought∈1..5，未保证 slotsBought >= 实际最高槽位；导入后 restoreProfiles 直接写 incoming.Progress.SlotsBought，构造/旧包可把槽位配额压回 1 导致高阶角色被列表隐藏。 |
| G3-123 | 存档/写盘 | internal/modules/savetransfer/backups.go:140-146；internal/platform/protocol/session.go:314 | Windows 上 os.Rename 遇并发读短暂 PermissionError 时未重试，导出/密钥落盘会偶发失败。需增加有限重试。 |
| G4-21 | 存档/导入 | internal/modules/savetransfer/restore.go:250-257；internal/modules/savetransfer/snapshot.go:37-40 | restoreProfiles 只删除 current.Roles（槽位中存在的角色）中未保留的 account_roles；不属于任何槽位的孤儿 account_roles 不会清理，导入后 view_account_info 等仍可能展示旧角色。 |
| G4-44 | GM/协议 | internal/modules/gm/guard.go:16-36；internal/modules/gm/module.go:160-230 | GM 每条路由有 guard 权限门，但无统一审计日志（仅零散错误日志），写接口幂等性按操作语义参差（加币/加物品累加不做去重）。需补 GM 写操作审计与幂等/白名单。 |
| G7-110 | 旧档迁移/测试 | internal/modules/savetransfer/service_test.go:19-160；internal/modules/activity/doc.go:154 | 只有 Go v3 便携包的导出/导入往返测试，没有旧档（Python v1/v2）升级→业务操作→再导出的迁移往返测试；旧档路径实际不可用。 |
| G7-252 | 存档/原子写 | internal/modules/savetransfer/backups.go:140-146；internal/platform/protocol/session.go:314 | Windows 并发读导致 os.Rename 短暂 PermissionError 无自动重试，导出/密钥落盘偶发失败；同 G3-123。 |
| G7-253 | 存档/导出 | internal/modules/savetransfer/service.go:130-233；internal/modules/savetransfer/backups.go:89-163；internal/modules/savetransfer/archive.go:43-176 | 导出/导入主流程已事务化并有 preimport；仍缺导出写后复读校验、父目录 fsync、Windows rename 重试，以及导入后旧客户端上传拦截（import_pending）。 |
| G7-465 | 协议/路由 | internal/modules/gm/module.go:66-74；internal/modules/homeland/module.go:72 | client_ink GM 面板使用的扩展端点未补全：Go 只有 gm_fist_all 与 gm_set_person_trait，缺 gm_forge_all、gm_meridian_all、gm_shenbing_all、gm_xinshen_max 等；非官方基线但客户端 GM 面板会调用。 |
| G7-494 | 幂等/事务 | internal/modules/meridian/insight.go:47-376；internal/modules/meridian/action.go:130-230 | CompleteInsight/ExecuteFuse/AdvanceRealm 已有 LastDone/LastFuse/LastAdv 回放且 Advance 先预检后扣款/失败退款；但 StartInsight、CancelInsight 无 requestId 或 (zhaoId+startTime) 幂等回放，响应丢失重试返回业务错误而非上次应答。建议补齐这两个写接口的幂等回执。 |
| G7-498 | 幂等/事务 | internal/modules/shenbing/service.go:169-236；internal/modules/shenbing/doc.go:83-88 | IncrCuilian 仅对含成功次数的批次走 10 秒回放（service.go:199-208），纯失败批次（addSuccess==0）每次重试都会再次累加 number2；重复/重放的全失败批可灌水失败次数。应为所有批次按 requestId/水位去重或明确失败次数只读快照。 |
| G7-501 | 幂等/事务 | internal/modules/homeland/furniture.go:65-165,246-330,1237-1290；internal/modules/homeland/doc.go | putin_furniture/remove_furniture 校验 ver，但 transform_room、restore_user_map、upload_furniture_extra、revamp_room_attr、update_home_attr 等写接口不接收/不校验 ver，也无 client_trans_id 幂等键；重试/重放会重复扣银票或重复改建。应在这些接口补齐 ver 校验与扣费幂等，失败回滚。 |

### 域 F（6）

| 编号 | 模块 | 证据（Go） | 说明与建议 |
|:--|:--|:--|:--|
| G0-12 | 模拟器/ABI | `tools/build-singleplayer.ps1:195-199,214-220`；`mise.toml`（build:android 仅 arm64） | 单机 APK 只构建/打包 arm64-v8a，x86_64 模拟器/平板/ChromeOS 仍无可用后端；需补 `GOOS=android GOARCH=amd64` 构建与库保留或明确不支持。 |
| G0-129 | 榜单 | `miscextra/board.go:164-198`（195-196 写死 `"head": ""`、`"portrait": ""`） | 榜单行仍不透传角色头像 `portrait/head`，与 Python 修复后的 BRIEF_KEYS 语义不一致，客户端头像显示为空；建议从角色档读取并透传（缺失再回空）。 |
| G0-143 | 榜单 | `miscextra/doc.go:14`（明确“没有邮箱绑定拦截”）；`miscextra/board.go:330-355,359-400` | 榜单由本地角色档实时聚合、无样例种子（这点已对齐），但 `get_board`/`get_rank_list_4` 缺官方“先绑邮箱否则 errcode 2”门槛；单机离线可接受但属协议偏差，需决策是否补 `misc_bindings.is_bind` 校验。 |
| G5-33 | GM | `gm/handlers_misc.go:111-142`（`_dreamWorld`）、`:146-181`（`_gmAnniversary`）、`:324-360`（1..5 写 `_gmWish`）；对照 `dreamworld/state.go:18`、`anniversary/data.go:27`、`social/state.go:13` | 7 条端点虽都已注册，但 `test_other_skill`/`test_receive_anniversary_reward`/`test_wish(1..5)` 写调试键不被真实系统消费，返回成功但无真实副作用；`test_set_meridian_talent_page`/`test_spend_plan`/`test_reset_my_reward`/`test_yueka` 已落真实账。建议改为真实键（`_dreamworl |
| G5-46 | 梦境 | `dreamworld/service.go:330-366`；`dreamworld/overdue.go:22-40` | `get_fond_dream_role` 已区分 errcode 3（本周期已领）与 errcode 2（无局），但 `upload_fond_dream_role` 只校验 roleAttr 为对象并回 errcode 0 空 data，未按官方回 `errcode=2 + 校验后 data.roleAttr`（`checkRoleAttr` 官方为死代码，无属性清洗问题）。建议按官方 PHP 回包形状补齐，避免客户端状态校正丢失。 |
| G7-461 | GM/调试 | `gm/handlers_sect.go:184-202`（`case 3, 6`：仅 `if buildType == 3` 清任务，两种都只设 `day`，随后 `m.ok(w,r,nil)`） | `test_sect_build_action type=6`（刷新门派昌盛度）被实现为空操作成功：不清任务但也完全不重算/回传 `gbpoint`，GM 面板显示成功而昌盛度无变化（假成功）。修复：实现真实昌盛度重算/回传，或明确回 errcode≠0 并记日志，不要静默成功。 |
