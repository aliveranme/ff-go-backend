# 域 A（活动/节日/任务/每日/日切）Go 服务端审查报告

> 输入：`docs/audit/go-audit/domain-A.json`（2026-12-26 最新版，共 **273** 条；核对时该文件不含 `G7-521`/`G7-522`，表格以最新 JSON 的 273 个 id 为准）。
> 审查方式：只读 Go 代码与内嵌官方快照，按问题簇逐项对照；证据为 `文件:行号`。

## 统计

| 结论 | 数量 |
|:--|--:|
| 已对齐 | 151 |
| 存在缺陷 | 102 |
| 不适用 | 17 |
| 无法确认 | 3 |
| **合计** | **273** |

存在缺陷优先级分布：

| 优先级 | 数量 | 含义 |
|:--|--:|:--|
| P0 | 10 | 经济/发奖/越权/丢档 |
| P1 | 69 | 玩法规则偏差 |
| P2 | 23 | 边界/性能/契约细节 |

> 说明：`存在缺陷` 中 P0 含 G4-79（活动积分多账本；同时发现 `POST /api/v5/add_currency` 未按官方校验 type/number/每日上限，可对任意已登记币种增发）。

## 逐项审查表（全部 273 个 id）

| 编号 | 模块 | 结论 | Go 证据 | 说明与建议 |
|:--|:--|:--|:--|:--|
| G0-44 | 活动/礼包 | 已对齐 | internal/modules/shop/handlers_store.go:190-210,533-580 | 礼包内容读 16 档 limit_package.json 快照；购买一次发放 list 全量并按 limit_num 限购。 |
| G0-140 | 活动/笔录 | 已对齐 | internal/modules/dailymisc/handlers_debug.go:331-390 | update_unlock_record 主动补齐 9 条解锁点 (5000/5003/5005/5006/5009/5010/5011/5012/5014) 且返回 recordList。 |
| G0-141 | 活动/笔录 | 已对齐 | internal/modules/dailymisc/handlers_debug.go:372-406 | normalizeJID 将 jid 归一为 int64 输出，兼容旧字符串输入。 |
| G0-142 | 活动 | 存在缺陷 P2 | internal/modules/contentfill/service_festival.go:15-57 | get_activity_list 按 type 默认 1 可跑通并有红点，但 isSign 依赖从未写入的 _contentFill.activity.signed，红点恒 N；建议把 isSign 接到签到账。 |
| G0-144 | 活动/春节 | 已对齐 | internal/modules/festival/handlers_spring.go:84-111 | 使用官方 19 条 activities.json，按 is_open/is_show+start/end 实时计算 remain_time 并自动下架。 |
| G0-145 | 活动/签到 | 存在缺陷 P2 | internal/modules/dailymisc/handlers_sign.go:50-64,182-205; internal/modules/contentfill/service_festival.go:30-41 | 签到赛季 75、49 天锚点、补签 20 元宝、签到账唯一均已实现；但红点 isSign 与签到账不通 (见 G0-142)。 |
| G0-146 | 活动/配置 | 存在缺陷 P2 | internal/modules/festival/handlers_spring.go:84-111; internal/modules/contentfill/service_festival.go:21-33 | 春节上架走官方时间窗，但 contentfill 红点仍读另一份 20 条 activities.json 名单且无到期过滤，上架判定未真正统一。 |
| G0-147 | 活动/观影 | 已对齐 | internal/modules/miscsystems/viewing.go:18-69; internal/modules/miscsystems/extensions/miscsystems.json | 观影堂 9 档奖励、9 条 ruleDesc、coolDown=60、观影券/特权字段均取自官方抓包快照。 |
| G0-148 | 活动/名士 | 已对齐 | internal/modules/shop/handlers_store.go:281-297,713-744 | 名士面板原样返回官方 privilege.json；到期时间读 _shop.privilege.yueka_expired_time。每日 exp/pot 未入账另见 G3-57。 |
| G0-155 | 活动/框架 | 已对齐 | internal/modules/saves/document.go:126-161; internal/modules/activity/state.go:15 | 状态统一落在角色档私有字段 (_activity/_festivalState/_shop/_zhenpinge 等) 并由 serverOwnedFields 保护；无 Python work/*_state.json 旧文件可迁。 |
| G2-42 | 活动/钱包 | 已对齐 | internal/modules/shop/state.go:276-282; internal/modules/shop/handlers_store.go:49-67; internal/modules/account/login_payload.go:45-77 | 月卡/雅士单账本 _shop.privilege.{yueka,yashi}_expired_time，登录/商城/活动/梦境读同一来源，发放与到期同步。 |
| G2-43 | 钱包/活动 | 存在缺陷 P0 | internal/modules/miscextra/shop.go:13-88; internal/modules/miscextra/state.go:21-27,174-183 | ExchangeYashi 只校验 st.Yashi.Point 不校验 yashi_expired_time/雅士身份，且新角色预置 1000 额度，未开通雅士即可兑换残页/凝神丹；response 的 yashiExpiredTime 仍恒 0。 |
| G2-44 | 活动/钱包 | 存在缺陷 P2 | internal/app/app.go:262-266; internal/modules/contentfill/service.go:253-264 | activity/festival 已注入 _miscextra.recharge.TotalRecharge，但 contentfill 的 SetRechargeTotal 未在组合根接线，首充/累充面板仍恒 0。 |
| G2-45 | 活动 | 已对齐 | internal/modules/activity/lottery.go:336-448 | 名人录/名武录面板与抽奖应答 yuanbao/baifangmingtie 均读钱包与角色档真实值。 |
| G2-46 | 活动 | 已对齐 | internal/modules/activity/lottery.go:413-433 | 名人录抽奖按 80×times 扣 yirenitem1 (异人名帖) 并校验余额，五连=400；按 Times 键幂等。 |
| G2-47 | 活动 | 已对齐 | internal/modules/dailymisc/handlers_sign.go:273-286; internal/modules/festival/handlers_login.go:866-867; internal/modules/biwu/doc.go:35 | 签到银票/元宝、兑换券 88 元宝、论剑周奖励均在应答前真入账 (钱包/角色档)。 |
| G2-48 | 活动/面具 | 存在缺陷 P0 | internal/modules/miscsystems/mask.go:383-443; internal/modules/miscsystems/service.go:177-182 | mask_upgrade 直接信任客户端 params 金额：amount 允许 0 且不校验面具 id/等级/官方成本，传 [[7,0]] 即零成本成功；condPrestige 又用 ledger.Balance 读声望 (实账在角色档) 恒 0。 |
| G2-51 | 活动 | 存在缺陷 P2 | internal/modules/shop/handlers_store.go:299-322; internal/modules/shop/assets/privilege.json | 补领接口仅校验名士有效并回显 days，不按 not_received_days 补发；内容层 not_received_days 仍为 0，入口仍隐藏。 |
| G2-52 | 活动 | 已对齐 | internal/modules/festival/handlers_spend.go:43-72,150-237 | 秘宝 state 0/1/2、按 productKey 真扣对应币种、05:00 日重置、领取校验 pending 均一致。 |
| G2-53 | 活动 | 已对齐 | internal/modules/activity/sutra.go:198-281 | 藏经阁按请求 id 定位并校验 state==1 才可领；购买真扣元宝、每日上限与 05:00 重置。 |
| G2-54 | 活动 | 已对齐 | internal/modules/activity/daily.go:37-61,106-137 | 宝箱读官方 dailygift.json 5 档 (60/180/300/420/550)，state 按积分/已领实时计算，领取校验门槛与重复。 |
| G2-55 | 活动 | 已对齐 | internal/modules/activity/daily.go:141-172 | 加积分按 taskType/task_id 匹配配置并 Done 去重，跨 05:00 由 dailyState.rollover 重置。 |
| G2-60 | 家园/活动 | 已对齐 | internal/modules/homeland/land.go:288-327; internal/modules/homeland/land_market.go:306-330 | bidResult 仅在截止后且领先者置 BidState=2；GetBiddingLand 要求 BidState==2 且未领取。 |
| G2-61 | 活动 | 已对齐 | internal/modules/dreamworld/service.go:548-612 | 梦境结算按 run+floor+roleAttr/rewardParams 签名持久回放，同签名重复请求不重复发奖。 |
| G2-63 | 活动/面具 | 存在缺陷 P0 | internal/modules/miscsystems/mask.go:112-218 | 特殊制作 condSPCL 只用客户端 spCost 校验/扣款，配置 makecondition 的 amount 未校验；传 spCost=0 可免费制作特殊面具并建赠礼记录。 |
| G2-64 | 背包/活动 | 已对齐 | internal/modules/miscsystems/mask.go:46-109,112-240 | 随机制作/特殊制作的 grantType=2 走真实系统邮件，失败回滚材料。 |
| G2-100 | 自创/历练 | 存在缺陷 P1 | internal/modules/dailymisc/handlers_debug.go:95-110; internal/modules/inheritskin/state.go:173-213 | add_prop 写 _dailyMiscState.prop，而 inheritskin 读/扣 _misc.prop 同一真账本缺失，历练掉落与自创道具消费互相看不到。 |
| G2-175 | 活动/科举 | 存在缺陷 P1 | internal/modules/mapshop/handlers_exam.go:128-175,191-219; internal/modules/cron/module.go:63-68; internal/modules/miscextra/board.go:432-446 | 上传/查询/官职查询已实现；但 exam flag/rank 由 cron 桩生成 (永不写)，殿试 check_whether_exam/2 恒 errcode 4；upload 直接覆盖记录可改低分/清除 cheat 粘性，未落 guanzhi。 |
| G3-03 | 活动/网络 | 无法确认 | — | 需冷启动真机复现与客户端首包时序；Go 无对应超时/网络错误注入逻辑，无法静态判定。 |
| G3-57 | 名士/钱包 | 存在缺陷 P2 | internal/modules/shop/handlers_store.go:849-869 | 每日福利按游戏日唯一并真实入账 yuanbao/money/meiyu/yinpiao；但 title_receive_per_day 的 exp=10000、pot=10000 未入账。 |
| G3-58 | 名士/钱包 | 已对齐 | internal/modules/shop/handlers_store.go:863-868 | is_homeland 开启且 yinpiao<=0 时补 100 银票 (依赖请求 is_homeland)。 |
| G3-59 | 名士/邮件 | 已对齐 | internal/modules/mailbox/service.go:164-201 | ensurePrivilegeGift 仅在 yueka_expired_time>now 时一次性投递福源丹 2。 |
| G3-60 | 名士/经济 | 已对齐 | internal/modules/shop/handlers_store.go:799-826 | 每日福利按角色+gameDay(05:00) 唯一，daily_claimed 防连点，同时保留 trans_id 回执。 |
| G3-61 | 名士/背包 | 存在缺陷 P1 | internal/modules/shop/handlers_store.go:824-869; internal/modules/mailbox/service.go:164-201 | 全仓无掘金铲发放；每日/开通福利只发货币与福源丹，未服务端记 items。 |
| G3-62 | 名士/师门 | 存在缺陷 P1 | internal/modules/contentfill/service_teacher.go:372-400 | fresh_task_by_yuanbao 仅按客户端 yuanbao (封顶100) 真扣，无有效名士每日免费一次分支。 |
| G3-63 | 名士/特权 | 存在缺陷 P1 | internal/modules/fist/service.go:1011; internal/modules/contentfill/service_teacher.go:372-400 | 仅零散接入答题次数/梦境次数；吃药上限4、家园兑换+5、管家忠诚+4、游字令周上限+30、入梦概率+10% 均未见读取名士特权。 |
| G3-64 | 名士/角色 | 存在缺陷 P1 | internal/modules/fist/service.go:1095-1100; internal/modules/mailbox/service.go:164-201 | 仅读取 jingMax 作上限，名士开通/赠礼未写 jingMax+100 也未发对应属性邮件。 |
| G3-65 | 雅士/活动 | 存在缺陷 P1 | internal/modules/activity/sutra.go:61-77,256-264 | 藏经阁列表 yashiExpiredTime 恒 0、仅展示 0.1 折扣；购买按 row.MoneyNumber 原价扣，未按雅士 9 折 discountPrice 结算。 |
| G4-37 | 活动/兜底 | 已对齐 | internal/modules/anniversary/module.go:55-57; internal/modules/recycle/module.go:91-92; internal/officialapi/dispatcher.go:31-58 | 十载/画影楼 5 接口均已实现；未实现路由 fallback 统一回 errcode=1，不再伪成功。 |
| G4-43 | 活动/协议 | 已对齐 | internal/modules/festival/handlers_jhsanyou.go:97-159 | 江湖三友列表/投票为真实实现 (每日票数/榜单)，非静态桩。 |
| G4-70 | 商店/名士福利 | 已对齐 | internal/modules/shop/handlers_store.go:799-826 | 名士每日福利按 role+05:00 游戏日只发一次，trans_id 命中收据回放。 |
| G4-77 | 活动/珍品阁 | 已对齐 | internal/modules/zhenpinge/service.go:64-370 | 珍品阁列表/抽奖/兑换均读活动 id、扣币、限库存、按 prob/保底发奖，状态按 activityId 隔离。 |
| G4-79 | 活动/钱包 | 存在缺陷 P0 | internal/modules/miscsystems/official.go:168-171,524-552; internal/modules/festival/handlers_user.go:194-200; internal/modules/shop/handlers_vault.go:665-700 | 活动积分仍多本账：add_zhounian_jifen 写 zhounianjf，商店/活动商店读 zhounianqin_jf，日历读 calendar.point；且 shop add_currency 未按官方校验 type/number 白名单/每日上限，shop_id 传任意已登记币种即可直接增发（含 yuanbao），属高危经济缺陷。 |
| G4-80 | 活动/冥币 | 已对齐 | internal/modules/miscsystems/official.go:447-502 | add_user_mingbi 按官方上限发放并走 economy 真账本，返回真实余额。 |
| G4-81 | 活动/兑换 | 存在缺陷 P1 | internal/modules/miscsystems/official.go:513-566 | shop_exchange_goods 已扣积分但与客户端传入 trans_id 无关 (无幂等)，无按商品累计限购 (仅 number<=99)，发货 AddItem 失败只 log 仍回成功、积分不退。 |
| G4-87 | 活动/淬炼 | 已对齐 | internal/modules/activity/cuilian.go:236-274 | 淬炼兑换校验材料真实余额、扣材料后返 items 仅含合法商品键 300078 负数，不再把 liujinye 塞商品数组。 |
| G4-88 | 活动/丹青阁 | 已对齐 | internal/modules/activity/danqing.go:100-118,287-294,433-490 | 丹青面板/领取 reward 行以商品键为 id、另带 itemId；A1 客户端可按商品键发货。 |
| G4-89 | 地图/活动 | 已对齐 | internal/modules/mapshop/handlers_misc.go:48-117; internal/modules/mapshop/assets/wish_rewards.json | 七日应缘读官方 WishConfig 奖励快照，返回 shuxing/daoju/currency，不再把武学 skill id 当物品 id；NPC 过期属客户端配置。 |
| G4-90 | 活动/赠礼 | 存在缺陷 P1 | internal/modules/miscsystems/mask.go:270-340 | ReceivePayMaskGift 只回 rewards (商品键/不按 itype 分流) 且服务端未入账，itype 6/10 货币类赠礼仍静默丢失。 |
| G4-99 | 活动/藏经阁 | 已对齐 | internal/modules/activity/sutra.go:198-281 | 藏经阁按 id 定位货架行，state 1 可领、买入扣款、05:00 重置 sold/buy_times。 |
| G4-100 | 活动/幸运盒子 | 已对齐 | internal/modules/activity/luck.go:63-76,125-199; internal/modules/common/luckbox.go:52-146,150-240 | 天缘奇盒行默认 state=0、带 gid/dis_cost，购买真扣并限 MaxLimit、领取仅 state=1；未发 aft_price (Lua nil~=0，不误判免费)。 |
| G4-101 | 活动/淬炼 | 已对齐 | internal/modules/activity/cuilian.go:63-93 | currency_list 必含 yuanbao 且读钱包真值，另含鎏金叶角色币真值。 |
| G4-102 | 活动/府库 | 已对齐 | internal/modules/activity/treasury.go:100-260 | 抽奖从随机表取行号回 awardIds，领奖按 awardIds 校验已抽/未领并落 claimed/progress。 |
| G4-103 | 活动/醉仙楼 | 已对齐 | internal/modules/activity/toast.go:88-109 | 醉仙楼 is_toast=true。 |
| G4-104 | 活动/醉仙楼 | 已对齐 | internal/modules/activity/toast.go:111-157 | 领奖校验 state==0→2、次数达标，并按 giftId 从 gifts_list 取货；非法 giftId 会回落首档。 |
| G4-105 | 活动/淬炼 | 已对齐 | internal/modules/activity/cuilian.go:95-180 | 购买按 price 真扣对应币种、BuyTimes 库存反算、state 0→1，重复购买拒绝。 |
| G4-106 | 活动/淬炼 | 已对齐 | internal/modules/activity/cuilian.go:236-274 | 领奖按 rid/id 定位并校验已购状态，领后按库存置 0/2。 |
| G4-107 | 活动/名人录 | 已对齐 | internal/modules/activity/lottery.go:336-448 | 名人录接口已实现 (非桩)；面板不可达属客户端入口/上架问题。 |
| G4-108 | 活动/醉仙楼 | 已对齐 | internal/modules/activity/toast.go:159-197 | toast_qian 按 number 扣 baiduo 并加 60×number 醉仙武意，失败回滚。 |
| G4-111 | 活动/签到 | 已对齐 | internal/modules/dailymisc/handlers_sign.go:50-64,182-205 | 签到窗口按赛季锚点滚动 49 天，beginDate<=今天<=endDate；createDate 取角色创建日，缺失回 19700101。 |
| G4-112 | 活动/签到 | 已对齐 | internal/modules/dailymisc/handlers_sign.go:88-142,311-349 | 累计签到档位 15/30/60…落 Extra 列表并记 IsGet，prizeList/prizeId 推进，同 trans_id 回放。 |
| G4-113 | 活动/登录奖励 | 已对齐 | internal/modules/festival/handlers_login.go:269-341 | 每日登录页 unlocked=1/已领=2/未达=0；rid>=100 按当日精确发奖并校验未领。 |
| G4-114 | 活动/签到 | 存在缺陷 P2 | internal/modules/dailymisc/handlers_sign.go:219-286 | 补签真扣 20 元宝、银票真入账、服务端校验今天/未来/赛季已做；但银票取 25+rand(0..30)=25..55 (官方 25+rand(10,30)=35..55)，且仅信客户端 is_homeland 不校验家园与创建日。 |
| G4-115 | 日切/通用 | 存在缺陷 P2 | internal/modules/dailymisc/handlers_misc.go:13-16; internal/modules/miscsystems/state.go:118-135; internal/modules/shop/state.go:375-390 | UNIX 纪元整除已消除；但日/周切口径仍不统一 (科举 ISOWeek、miscsystems 自然日 00:00、部分模块 05:00)，未统一到 05:00。 |
| G4-116 | 日切/论剑 | 存在缺陷 P2 | internal/modules/biwu/state.go:245-250 | 论剑周键已改周三，但取周三 00:00 (未 -5h)，与统一 05:00 日界/客户端刷新存在 5 小时偏差。 |
| G4-117 | 日切/活动 | 存在缺陷 P1 | internal/modules/festival/state.go:55-59,108-113; internal/modules/festival/handlers_events.go:198-202; internal/modules/festival/handlers_login.go:674-681 | 七夕 Day 与腊八 YBLottery.Daily 均无日期键，跨日不重置，变成活动期一次性次数。 |
| G4-118 | 日切/论剑 | 存在缺陷 P1 | internal/modules/biwu/doc.go:62; internal/modules/biwu/service.go:574-605 | 论剑未实现客户端 23:00 封盘/errcode=6，23:00-24:00 仍可6上台；每日次数按 05:00 重置。 |
| G4-119 | 日切/时区 | 存在缺陷 P1 | internal/modules/activity/service.go:51; internal/modules/festival/service.go:117; internal/modules/festival/service.go:137-139 | 所有模块用 time.Now() 本地时区做日切，未强制 UTC+8 也未读取 timezone 头；服务器跑 UTC 会整体偏 8 小时。 |
| G4-154 | 活动/系统 | 不适用 | — | Python 运行时 _ts 未定义 _s 的 NameError；Go 编译期类型检查天然不存在。 |
| G5-29 | 签到/协议 | 已对齐 | internal/modules/miscsystems/official.go:401-410 | check_failed_history_sign 显式实现，缺 trans_id 回 errcode 4，合法 trans_id 回 0。 |
| G5-31 | 活动 | 存在缺陷 P1 | internal/modules/anniversary/handler.go:206-218; internal/modules/anniversary/data.go:11-30 | 十载共此约状态机/循环池/等级池/邮件已实现；但奖励表用商品键 (如 400034→yuanbao、400005→yinpiao、400003→accpoint) 直接 role.AddItem 当背包物品，未解析真 itemId/货币账；dailyRecord 也按自然日。 |
| G5-32 | 活动 | 已对齐 | internal/modules/recycle/module.go:21-31,188-246 | 4 种面具、1→2 纵横、单种库存 3、总上限 24 均按官方实现，同一角色写入内扣物加币。 |
| G5-41 | 活动/画影楼 | 已对齐 | internal/modules/recycle/module.go:213-235 | 先 SpendItem 校验再 AddCurrency，均在同一 roledata.Update；失败整体回滚，不存在 local 退款造物路径。 |
| G5-43 | 活动 | 存在缺陷 P1 | internal/modules/anniversary/handler.go:23,49,151; internal/modules/recycle/module.go:118; internal/modules/homeland/person.go:1628-1633 | 新活动与家园仍按本地 00:00 切日 (homeland gameDay 实为当日零点)，不是统一 05:00，跨零点会重复计一天。 |
| G5-47 | 活动 | 已对齐 | internal/modules/anniversary/handler.go:137,202-203 | 领取回包含 dataVer 与 currencyVersion。 |
| G6-01 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_progress.go:501-591 | 铁匠铺/年兽/醉仙楼读取官方表，但铁匠铺 Count 无任何写入方恒 0 (所有档永不可领)，且领奖把 reward.ID 当 itemId 不按 itype 分流。 |
| G6-02 | 活动 | 已对齐 | internal/modules/activity/toast.go:111-157 | 醉仙楼领取状态由 Count 与配置 AwardLim 现算，不再读未写入 state。 |
| G6-03 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_events.go:464-481 | 醉仙楼共饮已按 prob 权重抽；年兽 nianJackpot 仍按 (count+i)%len(entries) 顺序取，未用 prob/权重。 |
| G6-04 | 活动 | 已对齐 | internal/modules/festival/handlers_spend.go:534-657 | 财神帮读官方 caishenbang 表，status 读注入的 totalRecharge，多选档只选一份并整档置已领。 |
| G6-05 | 活动 | 已对齐 | internal/modules/activity/spendplan.go:60-103 | dailyPay 读官方 DailyPayConfig (6/30/60/90 及礼包)，config.base 键为官方金额字符串。 |
| G6-06 | 活动 | 已对齐 | internal/modules/activity/spendplan.go:25-103 | 幸运礼包按 DailyPayGoods.weight 以 activity/档位/自然日确定性抽取，itemId 输出真物品 id。 |
| G6-07 | 活动 | 已对齐 | internal/modules/activity/spendplan.go:204-239 | 每日充值 list 状态按累计充值实时算，领取校验达标+未领，重复拒绝。 |
| G6-08 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_progress.go:292-313 | 校场面板/领取按服务端 skills 等级与活动+rid 隔离已对齐；但 unlock_practice_skill_reward 无任何支付/订单校验直接解锁 extras，可绕过 168 元 product119 门槛。 |
| G6-09 | 活动 | 已对齐 | internal/modules/festival/handlers_progress.go:15-61,126-134,246-256 | 面板按商品键 keyRows 输出 (A1)，等级从角色档 skills exp 计算。 |
| G6-10 | 活动 | 已对齐 | internal/modules/festival/handlers_progress.go:77-79,228-257 | 领取键为 activity:rid，四校场隔离。 |
| G6-11 | 活动 | 已对齐 | internal/modules/festival/handlers_login.go:85-167 | 名士登录优先按官方 mingshi window 路由页/天，按 URL activity_id 取池。 |
| G6-12 | 活动 | 已对齐 | internal/modules/festival/handlers_login.go:79-81,141-148 | rid=页号*100+天，领取键含 activity 前缀，跨活动不互顶。 |
| G6-13 | 活动 | 已对齐 | internal/modules/festival/handlers_login.go:112-120 | unlock=2 仅在 PaidPages 记录存在时解锁，而 PaidPages 无写入方，保持锁定不假解锁。 |
| G6-14 | 活动 | 已对齐 | internal/modules/activity/danqing.go:17-31,323-335; internal/modules/activity/assets/danqing.json | 丹青阁窗口含 xinshenpavilion，已按官方表接入。 |
| G6-15 | 活动 | 已对齐 | internal/modules/activity/luck.go:12-30; internal/modules/activity/assets/luck.json | 天元气合已作为天缘奇盒 (tianyuanqihe/1) 接入官方表。 |
| G6-16 | 活动 | 已对齐 | internal/modules/activity/cuilian.go:63-93; internal/modules/activity/assets/cuilian.json | 神兵 Godweapon 表已作为易金圩市接入 (35 礼包/21 兑换/积分上限)。 |
| G6-39 | 协议/月卡 | 已对齐 | internal/modules/shop/handlers_store.go:49-67,799-826; internal/modules/miscextra/local_recharge.go:37-38 | 月卡/雅士权益统一按 _shop.privilege 到期时间判定；本地充值短路显式开通，未支付不假解锁。 |
| G7-04 | 活动/香囊秘阁 | 已对齐 | internal/modules/activity/sachet.go:14-57; internal/modules/activity/sachet_exchange.go:13-75 | 香囊面板与兑换共用 _activity.sachet，扣香囊后写 Got/Selected。 |
| G7-05 | 活动/每日任务 | 已对齐 | internal/modules/activity/daily.go:37-61; internal/modules/activity/assets/dailygift.json | 每日宝箱使用官方 5 档 60/180/300/420/550 与官方奖励。 |
| G7-06 | 活动/元宝消耗 | 已对齐 | internal/modules/festival/handlers_spend.go:426-530; internal/modules/festival/assets/config.json | 元宝消耗返利读官方 ybconsume 6 档 200..20000，按钱包负流水累计，货币/物品分流。 |
| G7-07 | 活动 | 已对齐 | internal/modules/activity/doc.go:127-146; internal/modules/miscsystems/viewing.go:18-69 | 夺宝/丹青/历练/秘宝/珍品阁/观影堂/醒梦均改读官方表快照。 |
| G7-12 | 活动/数据 | 已对齐 | internal/modules/activity/cuilian.go:63-93; internal/modules/activity/luck.go:12-30 | 神兵/天元两套官方表分别由易金圩市与天缘奇盒面板承接。 |
| G7-13 | 活动 | 已对齐 | internal/modules/activity/doc.go:127-146; internal/modules/festival/assets/config.json | 丹青/心神/夺宝/历练/秘宝/珍品/观影/醒梦/易金/天缘均按官方表与 activityId 路由。 |
| G7-14 | 活动/状态 | 存在缺陷 P1 | internal/modules/common/luckbox.go:52-146,362-440; internal/modules/activity/luck.go:125-199; internal/modules/tasksystem/state.go:14; internal/modules/activity/state.go:15 | 限时历练面板写 _activity 而加分/领奖写 _tasksystem；天缘面板写 _activity 而购买/领奖写 _common，仅单向镜像，刷新后货架不同步 (两处双账本)。 |
| G7-15 | 活动/旧档迁移 | 不适用 | — | Go 无神兵 Python 旧档文件；_activity.cuilian 新结构不含旧 stock，不会错误保留/丢失已购行。 |
| G7-16 | 活动/观影堂 | 已对齐 | internal/modules/miscsystems/viewing.go:18-220 | 观影堂列表/领奖共用官方 9 档 ViewRewards；按真实 itemType 分流；yxjianghuling1 映射 jianghuling。 |
| G7-17 | 活动/通用发奖 | 存在缺陷 P1 | internal/modules/festival/service.go:247-268; internal/modules/activity/rewards.go:140-171 | activity.grantGood 已映射 400017/400003/400008；但 festival.resolveKeys 未做特殊映射，400017→yxjianghuling1 仍作为背包物品发放 (仅 waking 特判)。 |
| G7-18 | 活动/限时历练 | 存在缺陷 P1 | internal/modules/tasksystem/training.go:34,52,67; internal/modules/activity/training.go:12-33 | 任务隔离/cnumber/次数累计/官方档位/跨日保留在 tasksystem 已做，但与面板分账且 tasksInWindow 过滤完 2026-12-11 后无任务可加分。 |
| G7-19 | 活动/丹青阁 | 已对齐 | internal/modules/activity/danqing.go:355-421,173-227 | 窗口归属校验、type3 按 weight 抽 rewardNumber 件、ceil(condition×discount)、多次购买状态 0/2。 |
| G7-20 | 活动/夺宝 | 已对齐 | internal/modules/activity/lottery.go:200-333 | 夺宝固定 jianghuduobao、jinchanzhu 币、绝对抽次 lowest/highest、空池先失败、先选奖后扣款。 |
| G7-21 | 活动/珍品阁 | 已对齐 | internal/modules/zhenpinge/service.go:64-370 | 珍品阁按 activityId 隔离、非法活动回 5、保底替换当次并清零、buy_good.id=商品键、带 imagePath。 |
| G7-22 | 活动/江湖秘宝 | 已对齐 | internal/modules/festival/handlers_spend.go:62-237 | 秘宝按窗口 productList 校验 activityId/rid/购买状态，状态按活动隔离，发奖失败保留 pending。 |
| G7-23 | 活动/醒梦 | 存在缺陷 P1 | internal/modules/dreamworld/service.go:438-492,548-612 | 结算仅由服务端写 wakingPoint/maxFloor 且按 run+floor 去重；但 FloorComplete 不校验 nextFloor 连续与最小间隔 (任意 cFloor 可推进 FloorTimes)，慢速伪造仍可行。 |
| G7-24 | 活动/易金圩市 | 已对齐 | internal/modules/activity/cuilian.go:95-274 | 检查/扣款统一用 role item 与角色档货币，积分上限 36，旧档未迁移故不会被 120/60 顶死。 |
| G7-25 | 活动/天缘奇盒 | 已对齐 | internal/modules/activity/luck.go:141-170; internal/modules/common/luckbox.go:52-146 | 刷新前校验待领 state=1 拒绝并保护货架；旧档无迁移 (不适用)。 |
| G7-26 | 活动/地仓府库 | 已对齐 | internal/modules/activity/treasury.go:100-166 | 每层 9 格、5 的倍数层切 JackpotType=2、按 weight 无放回、重复格胚拒绝、扣官方 miyao。 |
| G7-27 | 活动/发奖调用 | 存在缺陷 P1 | internal/modules/festival/service.go:223-244; internal/modules/miscsystems/official.go:547-551 | activity 调用方均检查 grantGood 错误；但 festival.grant 多件逐件跨 Update 发放且失败不回滚已发件，shop_exchange_goods 发奖失败仅告警仍回成功。 |
| G7-28 | 活动/旧通道 | 已对齐 | internal/modules/dailymisc/handlers_misc.go:301-315 | 旧夺宝兑换商店/兑换商品两路由显式回“已停用”，新业务只用 jinchanzhu/miyao。 |
| G7-32 | 旧档迁移/历练 | 不适用 | — | Go 无 Python 旧 action_festival_state 历练数组迁移；新状态从空开始，不存在 point=120 误点亮。 |
| G7-33 | 旧档迁移/丹青阁 | 不适用 | — | Go 无 Python 旧丹青档位迁移；_activity.danqing 按 activityId 新账，旧 1-4 不会误标新礼包。 |
| G7-34 | 旧档迁移/珍品阁 | 不适用 | — | Go 无 Python 旧珍品阁模板/保底全局档；_zhenpinge 按活动新开，不能继承旧保底/下标。 |
| G7-35 | 旧档迁移/醒梦 | 不适用 | — | Go 无旧醒梦 got 迁移；免费/付费池按 _festivalState.waking 与 Got/Unlocked 隔离。 |
| G7-36 | 旧档迁移/夺宝 | 不适用 | — | Go 无旧夺宝合成 gem_idx pending 迁移，新状态不存在“不能领也不能抽”死锁。 |
| G7-38 | 活动/客户端契约 | 已对齐 | internal/modules/activity/danqing.go:100-145,433-490 | 丹青发奖按 client_fz A1 契约：id=商品键、num=数量，同时保留 goodsId/itemId/number。 |
| G7-39 | 活动/时间窗口 | 存在缺陷 P2 | internal/modules/activity/danqing.go:17-31; internal/modules/festival/handlers_spend.go:62-72 | 丹青/珍品/秘宝等窗口均按常开处理，无显式开关或过期拒绝；建议按产品口径加配置开关。 |
| G7-43 | 活动/醒梦 | 存在缺陷 P0 | internal/modules/dreamworld/service.go:440-492,584-590 | FloorComplete 对任意 cFloor 仅按 run+floor 去重就 FloorTimes++/MaxFloor=max，循环上报 1..14 即可通过 Settlement 的 FloorTimes>=floor 校验，伪造 wakingPoint/醒梦奖励；无不小于 1 秒推进间隔与 nextFloor 授权。 |
| G7-44 | 活动/夺宝 | 已对齐 | internal/modules/activity/lottery.go:24-29,155-160,200-205,278-283 | 夺宝列表/购买/抽奖/领奖统一校验 activity_id==jianghuduobao，其余回 ErrUnknownActivity。 |
| G7-45 | 活动/限时历练 | 存在缺陷 P1 | internal/modules/tasksystem/training.go:34,40,52-57 | add_training_task_point 无 activityId 时固定取 openActivity 第一个活动并全局按 tid 匹配，不校验是否属于当前面板任务池，仍会串档。 |
| G7-48 | 活动/发奖 | 存在缺陷 P1 | internal/modules/festival/service.go:147-168,223-244; internal/modules/festival/doc.go:76-79 | festival 发奖与 storeState 分属多个 Update，无 grant_with_receipt/账本前后值对账；发奖成功后状态写失败或崩溃，重试会重复发放。 |
| G7-49 | 旧档迁移/历练 | 不适用 | — | Go 无旧 action_festival_state.training.reward_got 迁移；新历练旧档不会重复领。 |
| G7-50 | 活动/产品 | 存在缺陷 P2 | internal/modules/activity/doc.go:152-158; internal/modules/festival/doc.go:76-82 | 常开窗口无显式开关、旧 pending 无人工恢复工具、无 requestId 的串行重试未全量持久幂等。 |
| G7-51 | 活动/充值 | 已对齐 | internal/modules/account/handler_extra.go:515-558; internal/modules/miscextra/local_recharge.go:234-292 | check_pay_sign 本地短路在单事务内同时写元宝、totalRecharge、权益，失败整体回滚，order_id 幂等。 |
| G7-52 | 活动/充值 | 存在缺陷 P1 | internal/modules/miscextra/local_recharge.go:32-40; internal/modules/account/handler_extra.go:527-555 | 本地充值目录无 product109/product123，check_pay_sign 对其回“未配置本地充值”，百锻阁宝物页无记账/解锁。 |
| G7-55 | 活动/回归 | 已对齐 | internal/modules/activity/endpoints_test.go; internal/modules/activity/sachet_exchange_test.go; internal/modules/festival/endpoints_test.go | 藏经阁/香囊/每日任务/首充/招财进宝均有模块 HTTP 级测试覆盖 (首充/累充依赖本地充值或测试后门)。 |
| G7-57 | 活动/首充 | 已对齐 | internal/modules/festival/handlers_login.go:457-543 | receive_spring_new_reward 限定 rid 1..7 并校验面板 status (已领=2/可领=1)，hasup 由累计充值决定；day2..7 另见 G7-58。 |
| G7-58 | 活动/首充 | 存在缺陷 P1 | internal/modules/festival/handlers_login.go:457-481 | 只有 day1 在充值后 status=1，day2..7 恒 0 永不可领；奖励取 catalogGoods(30+day) 非官方 days 表。 |
| G7-59 | 活动/叠金充值 | 存在缺陷 P1 | internal/modules/festival/handlers_spend.go:244-327 | 叠金 totalSpendRows 只算 status 0/2 从不置 1，claim 默认分支永远“累计充值天数不足”；无按日累计逻辑，奖励取 catalogGoods(84+i)。 |
| G7-60 | 活动/一元计划 | 已对齐 | internal/modules/festival/handlers_spend.go:331-422; internal/modules/festival/service.go:287-311 | 一元计划读官方 ybconsume 6 档与钱包真实消耗，校验档位/消耗，逐档幂等并真发奖。 |
| G7-61 | 活动/聚宝盆 | 已对齐 | internal/modules/festival/handlers_spend.go:592-657 | 聚宝盆按官方 caishenbang 表，领取 resolveKeys 逐件真实入账，成功后整档标记已领。 |
| G7-62 | 活动/武学校场 | 已对齐 | internal/modules/festival/handlers_progress.go:15-61,201-265 | 校场等级读角色档 skills exp 复刻 getLv，领取校验 conditionNumber 等级+解锁，奖励按 A1 商品键并真发；解锁链路缺支付见 G6-08。 |
| G7-63 | 活动/兑换券 | 存在缺陷 P0 | internal/modules/festival/handlers_login.go:851-876 | voucher 只要求非空字符串且未用过，任意新券码首次即真入 88 元宝；无官方券码白名单/面额配置，可无限刷元宝。 |
| G7-64 | 活动/账本 | 存在缺陷 P1 | internal/modules/miscextra/local_recharge.go:32-40,281 | TotalRecharge 直接把所有商品 points 相加 (月卡/雅士/观影特权也计入), 无按日叠金账；旧越界领取与旧 zhaocai.got 无回补/迁移逻辑，老活动仍返回 reward 客户端本地入包。 |
| G7-66 | 活动/七夕 | 存在缺陷 P1 | internal/modules/festival/handlers_events.go:174-314 | 官方无玩家婚恋，但 Go 仍暴露七夕任务/榜单/领奖；qixiFinish 只返回固定 pot/exp 文本且不服务端入账，qixiReward 用 catalogGoods(200+type) 造奖。 |
| G7-76 | 活动/通用 | 存在缺陷 P2 | internal/app/app.go:300-330; internal/officialapi/dispatcher.go:31-58 | 无活动级统一功能开关/暂停名单，风险活动入口无法一键关闭。 |
| G7-78 | 活动/限时历练 | 存在缺陷 P1 | internal/modules/activity/state.go:15; internal/modules/tasksystem/state.go:14 | 历练面板与加分/领奖分属 _activity 与 _tasksystem 两账本，且 panel 读 activity 状态恒 0，看不到完成任务/积分。 |
| G7-79 | 活动/珍品阁 | 已对齐 | internal/modules/zhenpinge/service.go:64-370; internal/modules/zhenpinge/state.go:38-170 | 抽奖/兑换按 activityId 精确校验并隔离状态，非法 ID 回 errcode 5。 |
| G7-80 | 活动/丹青·秘宝 | 已对齐 | internal/modules/activity/danqing.go:355-421; internal/modules/festival/handlers_spend.go:62-72,150-237 | 丹青礼包按窗口 poolList 校验归属；秘宝按窗口 productList 校验 rid；均拒绝跨窗口。 |
| G7-81 | 活动/测试 | 已对齐 | internal/modules/activity/danqing_test.go; internal/modules/zhenpinge/zhenpinge_test.go; internal/modules/activity/idempotency_test.go | 已有跨活动/未知活动/重复 rid/重复请求拒绝的直连回归测试。 |
| G7-82 | 活动/通用发奖 | 存在缺陷 P1 | internal/modules/festival/service.go:247-268 | festival 通用发奖路径未把 400017/400003/400008 等映射到钱包/拳脚真账 (仅 activity 模块映射)，被当作普通物品入包。 |
| G7-83 | 活动/发奖 | 存在缺陷 P1 | internal/modules/miscsystems/official.go:547-551 | shop_exchange_goods 等调用方发奖失败仅 warn 后仍返回 errcode 0 成功。 |
| G7-84 | 活动/账本 | 已对齐 | internal/modules/activity/activity_test.go; internal/modules/zhenpinge/zhenpinge_test.go | 测试使用真实 roledata/economy/wallet 账本断言货币与背包落账，非 mock。 |
| G7-85 | 活动/丹青阁 | 已对齐 | internal/modules/activity/danqing.go:389-393 | 折扣按 int64(math.Ceil(condition×discount)) 计算。 |
| G7-86 | 活动/丹青阁 | 已对齐 | internal/modules/activity/danqing.go:196-223 | type=3 按 weight 无放回抽 rewardNumber 件。 |
| G7-87 | 活动/丹青阁 | 已对齐 | internal/modules/activity/danqing.go:461-467 | 领取后按 Buy < total 置 0 否则 2，多次购买可继续。 |
| G7-88 | 活动/丹青阁 | 已对齐 | internal/modules/activity/danqing.go:175-196,468-485 | reduplicate=2 记录已选 rid (Items) 并在选择时排除，禁止重复。 |
| G7-89 | 活动/历练/导出 | 已对齐 | internal/modules/tasksystem/extensions/config.json; internal/modules/activity/training.go:193-197 | 历练任务配置含 cnumber，面板输出 cnumber。 |
| G7-90 | 活动/历练 | 已对齐 | internal/modules/tasksystem/training.go:52-71 | 完成按 Progress 次累计到 cnumber 才加分，不再首次加满。 |
| G7-91 | 活动/历练 | 已对齐 | internal/modules/tasksystem/content.go:161-180; internal/modules/activity/assets/training.json | 档位只取活动 levelId 对应的官方档，无额外档。 |
| G7-92 | 活动/历练 | 已对齐 | internal/modules/tasksystem/training.go:324-358; internal/modules/tasksystem/state.go:161-172 | 刷新保留 Finished 已完成任务，每日 TaskTimes 上限；跨日 rollover 只清当日列表/进度保留积分/已领。 |
| G7-93 | 活动/夺宝 | 已对齐 | internal/modules/activity/lottery.go:11-22,84-92 | 夺宝币种 jinchanzhu，扣费按 condition。 |
| G7-94 | 活动/夺宝 | 已对齐 | internal/modules/activity/lottery.go:242-276 | 保底按绝对抽次 nextTimes (lowest/highest)，命中不重置全局计数。 |
| G7-95 | 活动/夺宝 | 已对齐 | internal/modules/activity/lottery.go:210-222 | 先 duobaoPick 判空池，空则返回错误，再 spendCurrency。 |
| G7-96 | 活动/珍品阁 | 已对齐 | internal/modules/zhenpinge/service.go:208-245 | 保底第 N 抽替换当次结果并清零，自然出 breakReward 也清零。 |
| G7-97 | 活动/珍品阁 | 已对齐 | internal/modules/zhenpinge/service.go:92-101,133-135 | button 同时回 imagePath/icon；buy_good 回商品键。 |
| G7-98 | 活动/珍品阁 | 已对齐 | internal/modules/zhenpinge/service.go:133-135; internal/modules/zhenpinge/content.go:29 | buy_good.id 固定商品键 400017。 |
| G7-99 | 活动/醒梦 | 已对齐 | internal/modules/dreamworld/service.go:548-612 | 服务端只按已授权的 FloorTimes/MaxFloor 结算并写入 wakingPoint/maxFloor；客户端 cFloor 仅作请求层号。 |
| G7-100 | 活动/醒梦 | 已对齐 | internal/modules/dreamworld/service.go:584-612 | 醒梦点数/最高层仅在 Settlement 成功后更新，按签名回放防重复结算。 |
| G7-101 | 活动/易金圩市 | 已对齐 | internal/modules/activity/cuilian.go:236-274 | 材料检查用 ownedItem(itemId)，扣款用同一 spendItem(itemId)，同一角色 Update 内。 |
| G7-102 | 活动/天缘奇盒 | 已对齐 | internal/modules/activity/luck.go:141-170 | 刷新前检查并拒绝 state==1 待领行；买/领均按 rid 幂等 (旧档迁移不适用)。 |
| G7-105 | 旧档迁移/夺宝 | 不适用 | — | Go 无旧夺宝 state=1 迁移；_activity.duobao 新结构不会出现锁死 pending。 |
| G7-106 | 旧档迁移/历练 | 不适用 | — | Go 无旧 action_festival_state 历练积分迁移；新状态不点亮官方档。 |
| G7-107 | 旧档迁移/丹青阁 | 不适用 | — | Go 无旧丹青档位迁移；_activity.danqing 新账不误归属。 |
| G7-108 | 旧档迁移/珍品阁 | 不适用 | — | Go 无旧珍品阁模板 exchange_counts 迁移；_zhenpinge 按活动新账。 |
| G7-109 | 旧档迁移/醒梦 | 不适用 | — | Go 无旧醒梦 got 迁移；免费/付费池按新结构隔离。 |
| G7-111 | 活动/丹青阁 | 已对齐 | internal/modules/activity/danqing.go:355-490 | 扣款、pending、发奖、状态均在一次 roledata.Update 内，失败不落盘。 |
| G7-112 | 活动/江湖秘宝 | 已对齐 | internal/modules/festival/handlers_spend.go:150-188 | 发奖在前、成功后才置 claimed/删 pending；发奖失败直接返回错误保留 pending (跨 Update 原子性另见 G7-48)。 |
| G7-113 | 活动/珍品阁 | 已对齐 | internal/modules/zhenpinge/service.go:162-266,304-365 | 扣款、发奖、保底/库存均在同一 roledata.Update，失败整体回滚。 |
| G7-114 | 活动/醒梦·易金 | 存在缺陷 P1 | internal/modules/festival/service.go:223-244; internal/modules/festival/handlers_spend.go:225-247 | 多件奖励在 festival 通过多次 economy.Update 逐件发，后件失败时不回滚已发件，重试会重复发放。 |
| G7-115 | 活动/通用 | 存在缺陷 P1 | internal/modules/festival/service.go:147-168; internal/modules/festival/doc.go:76-82 | 写操作仅部分支持显式 trans_id/requestId 回执；festival 多数写路径无持久幂等键，且未纳入并发重复请求测试覆盖。 |
| G7-116 | 活动/观影堂 | 已对齐 | internal/modules/miscsystems/viewing.go:71-225 | 每档 maxTimes 服务端校验、is_free=0 扣观影券、is_free=2 校验特权+每日 8 次、is_email=1 走邮件。 |
| G7-117 | 活动/产品 | 存在缺陷 P2 | internal/modules/activity/doc.go:152-156; internal/modules/festival/doc.go:49-52 | 所有活动窗口默认常开且无显式配置开关。 |
| G7-118 | 活动/客户端 | 已对齐 | internal/modules/activity/danqing.go:100-145 | 按 client_fz 契约：商品键作 id、num 数量，保留 goodsId/itemId/number。 |
| G7-119 | 活动/契约 | 无法确认 | — | 面板字段全量客户端消费方审计未做；需逐 Lua Presenter 对照读取字段与实际下发。 |
| G7-131 | 产品/活动 | 存在缺陷 P2 | internal/modules/activity/doc.go:152-156 | 活动长期开放为硬编码策略，缺产品口径配置化窗口。 |
| G7-136 | 活动/地仓府库 | 已对齐 | internal/modules/activity/treasury.go:100-166 | 按 weight 无放回、楼层分池、格子状态/重复/claimed 校验、官方密钥扣减均实现。 |
| G7-143 | 活动/累计充值抽奖·腊八 | 存在缺陷 P1 | internal/modules/festival/handlers_login.go:615,682 | 累计充值抽奖与腊八元宝抽奖仍按 catalogGoods(40+times)/(48+total) 顺序取商品，不是官方奖池/权重。 |
| G7-144 | 活动/名武录·名人录 | 存在缺陷 P1 | internal/modules/activity/lottery.go:350,420 | 名武录/名人录面板按 goodsN(4,8) 生成、抽奖按 (Times+i)%8 顺序取，非官方奖池。 |
| G7-145 | 活动/DIY 随机礼包 | 存在缺陷 P1 | internal/modules/festival/handlers_login.go:734,772,779 | DIY 仍按 offset=64+3*refresh 取 6 件、写死折扣 80/300、总价数量×100、刷新 50 元宝。 |
| G7-146 | 活动/叠金·元宝计划·消耗计划 | 存在缺陷 P1 | internal/modules/activity/spendplan.go:11,176-201; internal/modules/festival/handlers_spend.go:244-327 | 叠金 totalSpend 无法领取；haoli_heguosui/consume_wing 仍固定 30/100/300 与商品序号发奖；仅 dailyPay/一元计划已走官方表。 |
| G7-147 | 活动/名士登录 | 存在缺陷 P2 | internal/modules/festival/handlers_login.go:187-242 | 官方 8 个 activityId 之外仍回退硬编码布衣/名士/豪侠三页×7 天，未按官方无匹配即拒绝。 |
| G7-148 | 活动/旧周年·每日充值 | 存在缺陷 P1 | internal/modules/festival/handlers_login.go:376,461; internal/modules/festival/handlers_events.go:615,682,758,820 | 旧周年登录/每日充值/新日常/抽奖仍用 catalogGoods 序号生成 7 天/8 档×3 奖励。 |
| G7-149 | 活动/活动商店·兑换券·月卡 | 存在缺陷 P1 | internal/modules/festival/handlers_user.go:180-184; internal/modules/festival/handlers_events.go:885 | 活动商店每类 6 件 catalogGoods(260+) 且价格 100*i；give_yueka_days 无校验直接 +30 天。 |
| G7-150 | 活动/七夕·端午·排行榜 | 存在缺陷 P1 | internal/modules/festival/handlers_events.go:222,371,436 | 七夕/端午/榜单奖励按 catalogGoods 序号生成，潜能/经验/元宝等数值硬编码。 |
| G7-151 | 活动/随机面具 | 存在缺陷 P2 | internal/modules/miscsystems/mask.go:72-80; internal/modules/miscsystems/doc.go:111-113 | 随机面具仍扁平池均匀 rand.IntN，无官方 MaskRandomGroup/Probability 权重与保底。 |
| G7-152 | 活动/梦境补给等 | 存在缺陷 P2 | internal/modules/dreamworld/service.go:723-840; internal/modules/dreamworld/doc.go:251-257 | 梦境/Boss 奖励组缺官方 dream_reward_roles/dream_reward_floor，按客户端 Rewards.lua 展开或回退，未接官方概率表。 |
| G7-153 | 活动/首充·累充 | 无法确认 | — | 缺官方 shouchong_config/充值累充配置可逐档比对；contentfill festival_gifts 键值看似官方 goods 键但无法静态证明未被替换。 |
| G7-164 | 活动/醒梦 | 存在缺陷 P0 | internal/modules/dreamworld/service.go:440-492,584-590 | 未实现 nextFloor 顺序与 1 秒推进间隔：可连续上报 1..14 后结算，伪造楼层/醒梦奖励。 |
| G7-165 | 活动/夺宝 | 已对齐 | internal/modules/activity/lottery.go:24-29,155-160 | 固定白名单 jianghuduobao，非法 activity_id 不建状态不扣币。 |
| G7-166 | 活动/历练 | 存在缺陷 P1 | internal/modules/tasksystem/training.go:34,40,52-57 | 无 activityId 加分仍落第一个开启活动，不要求携带与最后面板一致的任务池。 |
| G7-169 | 活动/发奖 | 存在缺陷 P1 | internal/modules/festival/service.go:147-168,223-244; internal/modules/festival/doc.go:76-79 | 未实现 grant_with_receipt 账本前后值对账；发奖成功状态写失败重试会重复发放。 |
| G7-170 | 旧档迁移/历练 | 不适用 | — | Go 无旧历练 reward_got 迁移；新 _tasksystem/_activity 状态不会重复领旧档。 |
| G7-171 | 活动/充值 | 已对齐 | internal/modules/account/handler_extra.go:515-558; internal/modules/miscextra/local_recharge.go:234-292 | 元宝与 totalRecharge 在同一 InTransaction 写入，失败回滚，order_id 重放返回原结果。 |
| G7-172 | 活动/充值 | 存在缺陷 P1 | internal/modules/miscextra/local_recharge.go:32-40; internal/modules/account/handler_extra.go:527-555 | 本地充值目录缺 product109/product123，百锻阁宝物页仍回“未配置本地充值”，无 mock_unlock 解锁。 |
| G7-174 | 活动/回归 | 已对齐 | internal/modules/activity/endpoints_test.go; internal/modules/activity/sachet_exchange_test.go; internal/modules/festival/endpoints_test.go | 藏经阁/香囊/每日任务/首充/招财进宝链路有模块级测试；首充/累充走本地充值/测试后门。 |
| G7-175 | 活动/残余边界 | 存在缺陷 P1 | internal/modules/dreamworld/service.go:440-492; internal/modules/festival/doc.go:49-52; internal/modules/festival/doc.go:76-82 | 残余：慢速/连发楼层伪造 (无 nextFloor+间隔)、常开窗口无开关、无 RequestId 持久幂等、旧 pending 无人工恢复。 |
| G7-201 | 活动/醉仙楼等 | 存在缺陷 P1 | internal/modules/festival/handlers_progress.go:501-591; internal/modules/festival/handlers_events.go:464-481 | 醉仙楼状态已现算；铁匠铺 Count 无写入源恒 0 且奖励 itype 未分流；年兽奖池顺序取未按 prob。 |
| G7-202 | 活动/财神帮等 | 已对齐 | internal/modules/festival/handlers_spend.go:534-657; internal/modules/activity/spendplan.go:60-103; internal/modules/festival/handlers_login.go:85-167 | 财神帮/每日充值/校场/名士登录均接官方表并区分 A1 商品键/A2 真 itemId。 |
| G7-210 | 师门/日切 | 已对齐 | internal/modules/contentfill/service_teacher.go:281-356 | 指派写入与列表均用 s.gameDay() 05:00 键，00:00-04:59 一致。 |
| G7-214 | 活动/画影楼 | 已对齐 | internal/modules/recycle/module.go:213-235 | 不存在 local 来源补发路径；扣物品/加货币同一角色 Update，失败不落账。 |
| G7-217 | 活动/十载·画影楼 | 已对齐 | internal/modules/anniversary/module.go:55-57; internal/modules/recycle/module.go:91-92 | 十载共此约与画影楼 5 个接口均已实现 (问题见 G5-31/G5-43)。 |
| G7-226 | 活动/状态 | 不适用 | — | Python 运行时 NameError；Go 编译期类型检查不存在同类符号缺失。 |
| G7-227 | 活动/幸运盒 | 已对齐 | internal/modules/activity/luck.go:63-76,125-199; internal/modules/common/luckbox.go:52-146 | 天缘奇盒行带 dis_cost/buy_cost/gid，state 默认 0，购买按 dis_cost 真扣；未发 aft_price 在 Lua nil~=0 不误显示免费。 |
| G7-232 | 活动/链路 | 不适用 | — | 涉及轶闻上限/副本退出/家具改造/GM 神兵字段/任务物品，非活动域模块，归属其他审查域。 |
| G7-272 | 活动 | 已对齐 | internal/modules/dailymisc/handlers_sign.go:50-64,182-205 | beginDate 为赛季起始 (<=今天)、49 天含今天；createDate 取角色创建日/19700101。 |
| G7-273 | 活动 | 已对齐 | internal/modules/dailymisc/handlers_sign.go:88-142,311-349 | 服务端记 Extra 已领档位，prizeList/prizeId 按 15→30→60 推进，重复领回 errcode。 |
| G7-274 | 活动 | 已对齐 | internal/modules/activity/sutra.go:198-281 | 藏经阁购买/领取均按请求 id 定位，按货架行结算，不会锁死整店。 |
| G7-275 | 活动 | 已对齐 | internal/modules/activity/luck.go:63-76; internal/modules/common/luckbox.go:52-146 | 幸运盒行默认 state=0、带 gid，购买真扣元宝并增 buy_times，领取要求 state==1。 |
| G7-290 | 每日/观影/杂项 | 已对齐 | internal/modules/miscsystems/official.go:447-502 | add_user_mingbi 走 economy 真货币账并返回真实余额。 |
| G7-291 | 每日/观影/杂项 | 存在缺陷 P1 | internal/modules/miscsystems/official.go:513-566 | shop_exchange_goods 已扣积分/发货，但无累计限购与 trans_id 幂等，发货失败只日志仍成功。 |
| G7-292 | 每日/观影/杂项 | 存在缺陷 P1 | internal/modules/miscsystems/official.go:349-367 | _ACCOUNT.get_config_times 仍读无人写入的 _misc.configTimes，次数恒 0；经脉/副本等消费模块未回写。 |
| G7-303 | 活动 | 已对齐 | internal/modules/festival/handlers_login.go:269-341 | 登录奖励 state 0/1/2 正确；rid>=100 按当日精确发奖并幂等 (rid<100 旧路径会发页前两件，建议收口)。 |
| G7-304 | 活动 | 已对齐 | internal/modules/dailymisc/handlers_sign.go:210-245 | get_sign_prize 由协议层解密 JSON 取 date，严格校验 8 位、赛季、重复、未来。 |
| G7-305 | 活动 | 存在缺陷 P2 | internal/modules/dailymisc/handlers_sign.go:219-286 | 补签扣 20 元宝与银票入账已做；但银票取 25..55 (官方 35..55) 且仅信客户端 is_homeland。 |
| G7-306 | 活动 | 已对齐 | internal/modules/festival/handlers_spend.go:534-657; internal/modules/festival/service.go:171-180 | 招财进宝 status/shopping_money 读注入的 TotalRecharge 真账，领取再次校验累充。 |
| G7-307 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_events.go:695,748; internal/modules/miscsystems/official.go:168-171 | calendar.point 无任何写入方，限时礼包积分/活动日历游字令恒 0；积分仍落 zhounianjf 与商店不互通。 |
| G7-308 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_user.go:176-193 | get_shop_info 的 typeName 仍下发数组 (id 为数字下标)，客户端按分组键 tuijian/wupin/attr 取 allGoods 会 nil；应改为以分组键为键的对象。 |
| G7-309 | 活动 | 已对齐 | internal/modules/shop/handlers_store.go:1058-1068 | extendPackageWindow 对已过期 end_time 延到 now+30 天，礼包不再被判已下架。 |
| G7-310 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_login.go:457-481 | hasup 已按真实充值、day1 校验 status；但 day2..7 无天数解锁恒 0 且奖励取 catalogGoods(30+day) 非官方表。 |
| G7-311 | 活动 | 已对齐 | internal/modules/festival/handlers_login.go:858-872 | 兑换券命中后 addCurrency(yuanbao,88) 真入钱包并回包。 |
| G7-312 | 活动 | 已对齐 | internal/modules/activity/cuilian.go:95-180,236-274 | 淬炼商店购买真扣款/发货，领奖按 id 与已购状态，状态落盘。 |
| G7-313 | 活动 | 已对齐 | internal/modules/activity/cuilian.go:236-274 | 兑换校验材料数量并只回合法商品键负数 items，不再回 liujinye。 |
| G7-314 | 活动 | 存在缺陷 P1 | internal/modules/activity/spendplan.go:176-188,262-264 | 通用 consume_wing 配置 itemId 用商品键 good.ID (非真 itemId)，客户端按真物品 id 发货会静默丢奖。 |
| G7-315 | 活动 | 已对齐 | internal/modules/activity/sachet.go:14-57; internal/modules/activity/sachet_exchange.go:13-75 | 香囊面板与领奖同读 _activity.sachet，领后写 Got/Selected 并依次解锁。 |
| G7-316 | 活动 | 存在缺陷 P1 | internal/modules/activity/sachet_exchange.go:10-17; internal/modules/activity/doc.go:143-146 | 多活动领奖仍忽略 is_email/背包容量：sachet 只校验 is_email 形状后直接入包，每日/府库/醉仙楼等无容量判定或转邮件。 |
| G7-317 | 活动 | 已对齐 | internal/modules/activity/lottery.go:58-78 | 夺宝 pay_currency_type 固定 jinchanzhu，不额外扣碎银。 |
| G7-360 | 每日/观影/杂项 | 已对齐 | internal/modules/miscsystems/viewing.go:18-180 | get_viewing_hall 与 get_viewing_reward 共用同一份官方 9 档 ViewRewards 源。 |
| G7-361 | 每日/观影/杂项 | 已对齐 | internal/modules/miscsystems/official.go:186-233 | martial_upgrade_add_currency 走 economy 真货币账发 skillUpItem01，只发一次。 |
| G7-362 | 每日/观影/杂项 | 存在缺陷 P1 | internal/modules/miscsystems/mask.go:24-44; internal/modules/miscsystems/service.go:161-174 | 鹿胶 paymaskmake 无初始 300 也无补充入口，余额恒 0，含 cond 11 的特殊面具无法制作；需按官方迁移/补发口径。 |
| G7-363 | 每日/观影/杂项 | 已对齐 | internal/modules/miscextra/local_recharge.go:38,267-274; internal/modules/miscsystems/viewing.go:222-315 | product102 本地充值写 _misc.viewing.privilegeExpired/buyTimes (+14 天)，观影特权面板/领取/阈值 10 次+42 天读同一状态。 |
| G7-364 | 每日/观影/杂项 | 已对齐 | internal/modules/dailymisc/handlers_misc.go:360-377; internal/modules/economy/service.go:540-580 | 四种武学货币读角色档货币字段，与 economy 写入同账本。 |
| G7-365 | 每日/观影/杂项 | 存在缺陷 P2 | internal/modules/miscsystems/official.go:96-142 | 美誉已按称号档位真实入账并日切一次；但 yinpiao 恒 0 (家园银票 120/90/70 未实现)。 |
| G7-366 | 每日/观影/杂项 | 存在缺陷 P0 | internal/modules/miscsystems/mask.go:383-443; internal/modules/miscsystems/service.go:177-182 | mask_upgrade 校验余额但不校验面具 id/等级/官方成本，params 可传 0 成本解锁；condPrestige 用 ledger 读声望恒 0 导致正常玩家失败。 |
| G7-367 | 每日/观影/杂项 | 存在缺陷 P1 | internal/modules/miscsystems/mask.go:112-218; internal/modules/miscsystems/viewing.go:71-180 | miscsystems 多步流程跨 Load→spendCurrencies→updateState 未加角色级整段锁，并发请求可重复制作/超领，非原子。 |
| G7-393 | 活动 | 已对齐 | internal/modules/festival/handlers_login.go:630-705 | 腊八元宝抽奖读钱包真余额、扣 50 元宝、回钱包真值；每日次数未跨日见 G7-508，顺序奖励见 G7-143。 |
| G7-394 | 活动 | 已对齐 | internal/modules/activity/danqing.go:355-490 | 丹青领奖/兑换按 id/rid 校验窗口归属，A1 输出商品键，重复请求被状态机拒绝。 |
| G7-395 | 活动 | 已对齐 | internal/modules/activity/treasury.go:100-260 | 抽奖回 awardIds、领奖读 awardIds 校验已抽/已领，状态落盘。 |
| G7-396 | 活动 | 已对齐 | internal/modules/activity/toast.go:88-109 | 醉仙楼 is_toast=true。 |
| G7-397 | 活动 | 已对齐 | internal/modules/activity/toast.go:111-157 | 领奖校验 state 与 AwardLim，并按 giftId 取礼包。 |
| G7-398 | 活动 | 已对齐 | internal/modules/activity/cuilian.go:63-93 | currency_list 含 yuanbao 且余额真实。 |
| G7-399 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_login.go:709-729; internal/modules/festival/state.go:235-236 | 名帖兑换读写 festival 本地 _festivalState.sachet.bfmt (默认 21) 与 spcl 局部字段，而抽奖发的是角色档 baifangmingtie，两账分裂；spcl 未落真实货币账。 |
| G7-400 | 活动 | 已对齐 | internal/modules/activity/toast.go:159-197 | toast_qian 按 number 计算扣费/次数/奖励。 |
| G7-401 | 活动 | 存在缺陷 P1 | internal/modules/activity/lottery.go:14,378,427 | 名武录抽奖扣角色档 jianghuling，但商城未把 yxjianghuling1 映射到 jianghuling，购买只会入背包，抽奖币与钱包脱节。 |
| G7-402 | 活动 | 存在缺陷 P1 | internal/modules/activity/fistshop.go:164-180 | set_fistFootShop_dailyCost 只读 daySelectCost/cost，不读 dailySelectCost，客户端设置被忽略回默认。 |
| G7-403 | 活动 | 存在缺陷 P1 | internal/modules/activity/state.go:352-368; internal/modules/activity/fistshop.go:263 | SpecialState 缺省被 normalize 置 1，BuySpecial 只拒 ==2，未累计支付 7 天即可买特惠。 |
| G7-404 | 活动 | 存在缺陷 P0 | internal/modules/festival/handlers_events.go:517-575 | 年兽领奖键为 rid_giftId 且多选档可分别领不同 giftId，同一档多次领奖；非法 giftId 回落首档也按选择键记账。 |
| G7-405 | 活动 | 存在缺陷 P1 | internal/modules/activity/state.go:15; internal/modules/tasksystem/state.go:14; internal/modules/activity/training.go:12-33 | 限时历练面板读 _activity 的 point/done/got，加分/领奖/刷新写 _tasksystem，双账本导致面板积分/完成/已领永不更新。 |
| G7-409 | 每日/观影/杂项 | 已对齐 | internal/modules/miscsystems/official.go:235-346 | youxia_upgrade_condition 校验 familyId=youxia、按顺序取下一档、校验并扣 unlockcondition 货币，失败不改档。 |
| G7-410 | 每日/观影/杂项 | 存在缺陷 P1 | internal/modules/miscsystems/account.go:80-220 | send_email/send_verify_code 只返回 expired_time 不发验证码；bind 按字符串精确比较，6 位补零码含前导 0 必失败，绑定链路不可用。 |
| G7-420 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_events.go:174-235 | qixiTake 的 Day 无日期键不跨日重置、State 置 1 后 finish 不复位，finish 直接 Finish++ 无去重/日限，次数变活动期一次性。 |
| G7-421 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_events.go:847-860 | do_share 只累加次数并回 items(xiyanshui:1)，不发放元宝、不落服务端物品账，无每日次数限制。 |
| G7-422 | 活动 | 存在缺陷 P2 | internal/modules/festival/handlers_user.go:223-256 | set_answer_status 用 2 表示领奖/失败同态且无日期键不重置，pass_num 清零；缺“已领=3/失败=3”分离与日切。 |
| G7-423 | 活动 | 存在缺陷 P1 | internal/modules/festival/handlers_events.go:580-622 | 五绝挑战初始 number=0 且 add 时 Number++ 而非扣减，无每日发放/日切，无法开始挑战。 |
| G7-424 | 活动 | 已对齐 | internal/modules/contentfill/service_festival.go:100-288; internal/officialapi/dispatcher.go:31-58 | get_first_festival_gift 回 status，get_multi_festival_gift_list 回 config/list/day；未实现路由回 errcode=1。 |
| G7-425 | 活动 | 已对齐 | internal/modules/activity/sutra.go:15-45,198-281 | 藏经阁刷新按 is_refresh 计费/计数，购买次数/领取状态按 05:00 日切重置。 |
| G7-426 | 每日/观影/杂项 | 不适用 | — | 29 个旧/无调用点接口的客户端调用点审计与下线标注属产品/工程治理，不是服务端功能缺陷。 |
| G7-427 | 每日/观影/杂项 | 已对齐 | internal/modules/dailymisc/handlers_misc.go:154-173 | get_menpai_hongbao 仅回 {"prestige":100}，未混入 dataVer，且按自然日一次。 |
| G7-428 | 每日/观影/杂项 | 已对齐 | internal/modules/dailymisc/handlers_debug.go:445-467 | count_multi_record 直接识别顶层 JSON 数组取 answers 计数。 |
| G7-429 | 每日/观影/杂项 | 存在缺陷 P1 | internal/modules/dailymisc/handlers_misc.go:209-250 | update_boat_point 有 9999 分上限与 7 天 errcode=2；但无活动时间窗、无每日上传次数限制。 |
| G7-430 | 每日/观影/杂项 | 存在缺陷 P2 | internal/modules/dailymisc/handlers_misc.go:92-121 | get_login_yuanbao 把当前钱包元宝全余额放进 data.item.yuanbao，客户端会弹“元宝+全部余额”；应只回本次增量或移除。 |
| G7-431 | 每日/观影/杂项 | 已对齐 | internal/modules/miscsystems/mask.go:270-380 | 墨千秋赠礼窗口过期即从 giftList 过滤且领取回“赠礼发放时间已结束”，不采用全部过期=常开。 |
| G7-505 | 日切/周期 | 已对齐 | internal/modules/shop/handlers_store.go:799-826 | 名士每日福利按角色+05:00 游戏日唯一，daily_claimed 兜底防连点。 |
| G7-506 | 日切/周期 | 存在缺陷 P2 | internal/modules/dailymisc/handlers_misc.go:13-16; internal/modules/shop/merchant_handlers.go:305; internal/modules/miscsystems/state.go:118-135 | 纪元整除已修复；但仍有 ISOWeek/本地 00:00 与 05:00 混用，未统一 gametime 口径。 |
| G7-507 | 日切/周期 | 存在缺陷 P2 | internal/modules/biwu/state.go:245-250 | 论剑周界为周三 00:00，非统一周三 05:00。 |
| G7-508 | 日切/周期 | 存在缺陷 P1 | internal/modules/festival/state.go:55-59,108-113; internal/modules/festival/handlers_events.go:198-202; internal/modules/festival/handlers_login.go:674-681 | 七夕 Day/腊八 YBLottery.Daily 均无日键，永不跨日重置。 |
| G7-509 | 日切/周期 | 存在缺陷 P1 | internal/modules/fist/doc.go:105-106; internal/modules/fist/service.go:339 | 拳脚任务只实现 Interval (cd[0]==2) 冷却；Fixed (cd[0]==3) 与 None 均不冷却，可无限重复。 |
| G7-510 | 日切/周期 | 存在缺陷 P0 | internal/modules/account/handler_extra.go:562-600; internal/modules/account/module.go:189; internal/modules/dailymisc/handlers_misc.go:92-121 | 签到日期已改服务端校验，但 delete_login_yuanbao_cache 无生产门禁直接清当日 login 账，任意玩家可反复领取登录 exp/gold。 |
| G7-511 | 日切/周期 | 存在缺陷 P1 | internal/modules/biwu/doc.go:62; internal/modules/biwu/service.go:574-605 | 论剑未在 23:00-24:00 返回 errcode=6 封盘，仍可上台/观战。 |
| G7-512 | 日切/周期 | 存在缺陷 P1 | internal/modules/activity/state.go:382-385; internal/modules/festival/service.go:117,137-139; internal/modules/miscsystems/state.go:14-18 | 所有日切用 time.Now() 本地时区且忽略 timezone 头，未强制 UTC+8；跨时区部署整体偏移。 |

## 存在缺陷项修复建议清单（按优先级排序）

### P0（经济/发奖/越权/丢档）

- **G2-43**（钱包/活动）：ExchangeYashi 只校验 st.Yashi.Point 不校验 yashi_expired_time/雅士身份，且新角色预置 1000 额度，未开通雅士即可兑换残页/凝神丹；response 的 yashiExpiredTime 仍恒 0。〔internal/modules/miscextra/shop.go:13-88; internal/modules/miscextra/state.go:21-27,174-183〕
- **G2-48**（活动/面具）：mask_upgrade 直接信任客户端 params 金额：amount 允许 0 且不校验面具 id/等级/官方成本，传 [[7,0]] 即零成本成功；condPrestige 又用 ledger.Balance 读声望 (实账在角色档) 恒 0。〔internal/modules/miscsystems/mask.go:383-443; internal/modules/miscsystems/service.go:177-182〕
- **G2-63**（活动/面具）：特殊制作 condSPCL 只用客户端 spCost 校验/扣款，配置 makecondition 的 amount 未校验；传 spCost=0 可免费制作特殊面具并建赠礼记录。〔internal/modules/miscsystems/mask.go:112-218〕
- **G4-79**（活动/钱包）：活动积分仍多本账：add_zhounian_jifen 写 zhounianjf，商店/活动商店读 zhounianqin_jf，日历读 calendar.point；且 shop add_currency 未按官方校验 type/number 白名单/每日上限，shop_id 传任意已登记币种即可直接增发（含 yuanbao），属高危经济缺陷。〔internal/modules/miscsystems/official.go:168-171,524-552; internal/modules/festival/handlers_user.go:194-200; internal/modules/shop/handlers_vault.go:665-700〕
- **G7-43**（活动/醒梦）：FloorComplete 对任意 cFloor 仅按 run+floor 去重就 FloorTimes++/MaxFloor=max，循环上报 1..14 即可通过 Settlement 的 FloorTimes>=floor 校验，伪造 wakingPoint/醒梦奖励；无不小于 1 秒推进间隔与 nextFloor 授权。〔internal/modules/dreamworld/service.go:440-492,584-590〕
- **G7-63**（活动/兑换券）：voucher 只要求非空字符串且未用过，任意新券码首次即真入 88 元宝；无官方券码白名单/面额配置，可无限刷元宝。〔internal/modules/festival/handlers_login.go:851-876〕
- **G7-164**（活动/醒梦）：未实现 nextFloor 顺序与 1 秒推进间隔：可连续上报 1..14 后结算，伪造楼层/醒梦奖励。〔internal/modules/dreamworld/service.go:440-492,584-590〕
- **G7-366**（每日/观影/杂项）：mask_upgrade 校验余额但不校验面具 id/等级/官方成本，params 可传 0 成本解锁；condPrestige 用 ledger 读声望恒 0 导致正常玩家失败。〔internal/modules/miscsystems/mask.go:383-443; internal/modules/miscsystems/service.go:177-182〕
- **G7-404**（活动）：年兽领奖键为 rid_giftId 且多选档可分别领不同 giftId，同一档多次领奖；非法 giftId 回落首档也按选择键记账。〔internal/modules/festival/handlers_events.go:517-575〕
- **G7-510**（日切/周期）：签到日期已改服务端校验，但 delete_login_yuanbao_cache 无生产门禁直接清当日 login 账，任意玩家可反复领取登录 exp/gold。〔internal/modules/account/handler_extra.go:562-600; internal/modules/account/module.go:189; internal/modules/dailymisc/handlers_misc.go:92-121〕

### P1（玩法规则偏差）

- **G2-100**（自创/历练）：add_prop 写 _dailyMiscState.prop，而 inheritskin 读/扣 _misc.prop 同一真账本缺失，历练掉落与自创道具消费互相看不到。〔internal/modules/dailymisc/handlers_debug.go:95-110; internal/modules/inheritskin/state.go:173-213〕
- **G2-175**（活动/科举）：上传/查询/官职查询已实现；但 exam flag/rank 由 cron 桩生成 (永不写)，殿试 check_whether_exam/2 恒 errcode 4；upload 直接覆盖记录可改低分/清除 cheat 粘性，未落 guanzhi。〔internal/modules/mapshop/handlers_exam.go:128-175,191-219; internal/modules/cron/module.go:63-68; internal/modules/miscextra/board.go:432-446〕
- **G3-61**（名士/背包）：全仓无掘金铲发放；每日/开通福利只发货币与福源丹，未服务端记 items。〔internal/modules/shop/handlers_store.go:824-869; internal/modules/mailbox/service.go:164-201〕
- **G3-62**（名士/师门）：fresh_task_by_yuanbao 仅按客户端 yuanbao (封顶100) 真扣，无有效名士每日免费一次分支。〔internal/modules/contentfill/service_teacher.go:372-400〕
- **G3-63**（名士/特权）：仅零散接入答题次数/梦境次数；吃药上限4、家园兑换+5、管家忠诚+4、游字令周上限+30、入梦概率+10% 均未见读取名士特权。〔internal/modules/fist/service.go:1011; internal/modules/contentfill/service_teacher.go:372-400〕
- **G3-64**（名士/角色）：仅读取 jingMax 作上限，名士开通/赠礼未写 jingMax+100 也未发对应属性邮件。〔internal/modules/fist/service.go:1095-1100; internal/modules/mailbox/service.go:164-201〕
- **G3-65**（雅士/活动）：藏经阁列表 yashiExpiredTime 恒 0、仅展示 0.1 折扣；购买按 row.MoneyNumber 原价扣，未按雅士 9 折 discountPrice 结算。〔internal/modules/activity/sutra.go:61-77,256-264〕
- **G4-81**（活动/兑换）：shop_exchange_goods 已扣积分但与客户端传入 trans_id 无关 (无幂等)，无按商品累计限购 (仅 number<=99)，发货 AddItem 失败只 log 仍回成功、积分不退。〔internal/modules/miscsystems/official.go:513-566〕
- **G4-90**（活动/赠礼）：ReceivePayMaskGift 只回 rewards (商品键/不按 itype 分流) 且服务端未入账，itype 6/10 货币类赠礼仍静默丢失。〔internal/modules/miscsystems/mask.go:270-340〕
- **G4-117**（日切/活动）：七夕 Day 与腊八 YBLottery.Daily 均无日期键，跨日不重置，变成活动期一次性次数。〔internal/modules/festival/state.go:55-59,108-113; internal/modules/festival/handlers_events.go:198-202; internal/modules/festival/handlers_login.go:674-681〕
- **G4-118**（日切/论剑）：论剑未实现客户端 23:00 封盘/errcode=6，23:00-24:00 仍可6上台；每日次数按 05:00 重置。〔internal/modules/biwu/doc.go:62; internal/modules/biwu/service.go:574-605〕
- **G4-119**（日切/时区）：所有模块用 time.Now() 本地时区做日切，未强制 UTC+8 也未读取 timezone 头；服务器跑 UTC 会整体偏 8 小时。〔internal/modules/activity/service.go:51; internal/modules/festival/service.go:117; internal/modules/festival/service.go:137-139〕
- **G5-31**（活动）：十载共此约状态机/循环池/等级池/邮件已实现；但奖励表用商品键 (如 400034→yuanbao、400005→yinpiao、400003→accpoint) 直接 role.AddItem 当背包物品，未解析真 itemId/货币账；dailyRecord 也按自然日。〔internal/modules/anniversary/handler.go:206-218; internal/modules/anniversary/data.go:11-30〕
- **G5-43**（活动）：新活动与家园仍按本地 00:00 切日 (homeland gameDay 实为当日零点)，不是统一 05:00，跨零点会重复计一天。〔internal/modules/anniversary/handler.go:23,49,151; internal/modules/recycle/module.go:118; internal/modules/homeland/person.go:1628-1633〕
- **G6-01**（活动）：铁匠铺/年兽/醉仙楼读取官方表，但铁匠铺 Count 无任何写入方恒 0 (所有档永不可领)，且领奖把 reward.ID 当 itemId 不按 itype 分流。〔internal/modules/festival/handlers_progress.go:501-591〕
- **G6-03**（活动）：醉仙楼共饮已按 prob 权重抽；年兽 nianJackpot 仍按 (count+i)%len(entries) 顺序取，未用 prob/权重。〔internal/modules/festival/handlers_events.go:464-481〕
- **G6-08**（活动）：校场面板/领取按服务端 skills 等级与活动+rid 隔离已对齐；但 unlock_practice_skill_reward 无任何支付/订单校验直接解锁 extras，可绕过 168 元 product119 门槛。〔internal/modules/festival/handlers_progress.go:292-313〕
- **G7-14**（活动/状态）：限时历练面板写 _activity 而加分/领奖写 _tasksystem；天缘面板写 _activity 而购买/领奖写 _common，仅单向镜像，刷新后货架不同步 (两处双账本)。〔internal/modules/common/luckbox.go:52-146,362-440; internal/modules/activity/luck.go:125-199; internal/modules/tasksystem/state.go:14; internal/modules/activity/state.go:15〕
- **G7-17**（活动/通用发奖）：activity.grantGood 已映射 400017/400003/400008；但 festival.resolveKeys 未做特殊映射，400017→yxjianghuling1 仍作为背包物品发放 (仅 waking 特判)。〔internal/modules/festival/service.go:247-268; internal/modules/activity/rewards.go:140-171〕
- **G7-18**（活动/限时历练）：任务隔离/cnumber/次数累计/官方档位/跨日保留在 tasksystem 已做，但与面板分账且 tasksInWindow 过滤完 2026-12-11 后无任务可加分。〔internal/modules/tasksystem/training.go:34,52,67; internal/modules/activity/training.go:12-33〕
- **G7-23**（活动/醒梦）：结算仅由服务端写 wakingPoint/maxFloor 且按 run+floor 去重；但 FloorComplete 不校验 nextFloor 连续与最小间隔 (任意 cFloor 可推进 FloorTimes)，慢速伪造仍可行。〔internal/modules/dreamworld/service.go:438-492,548-612〕
- **G7-27**（活动/发奖调用）：activity 调用方均检查 grantGood 错误；但 festival.grant 多件逐件跨 Update 发放且失败不回滚已发件，shop_exchange_goods 发奖失败仅告警仍回成功。〔internal/modules/festival/service.go:223-244; internal/modules/miscsystems/official.go:547-551〕
- **G7-45**（活动/限时历练）：add_training_task_point 无 activityId 时固定取 openActivity 第一个活动并全局按 tid 匹配，不校验是否属于当前面板任务池，仍会串档。〔internal/modules/tasksystem/training.go:34,40,52-57〕
- **G7-48**（活动/发奖）：festival 发奖与 storeState 分属多个 Update，无 grant_with_receipt/账本前后值对账；发奖成功后状态写失败或崩溃，重试会重复发放。〔internal/modules/festival/service.go:147-168,223-244; internal/modules/festival/doc.go:76-79〕
- **G7-52**（活动/充值）：本地充值目录无 product109/product123，check_pay_sign 对其回“未配置本地充值”，百锻阁宝物页无记账/解锁。〔internal/modules/miscextra/local_recharge.go:32-40; internal/modules/account/handler_extra.go:527-555〕
- **G7-58**（活动/首充）：只有 day1 在充值后 status=1，day2..7 恒 0 永不可领；奖励取 catalogGoods(30+day) 非官方 days 表。〔internal/modules/festival/handlers_login.go:457-481〕
- **G7-59**（活动/叠金充值）：叠金 totalSpendRows 只算 status 0/2 从不置 1，claim 默认分支永远“累计充值天数不足”；无按日累计逻辑，奖励取 catalogGoods(84+i)。〔internal/modules/festival/handlers_spend.go:244-327〕
- **G7-64**（活动/账本）：TotalRecharge 直接把所有商品 points 相加 (月卡/雅士/观影特权也计入), 无按日叠金账；旧越界领取与旧 zhaocai.got 无回补/迁移逻辑，老活动仍返回 reward 客户端本地入包。〔internal/modules/miscextra/local_recharge.go:32-40,281〕
- **G7-66**（活动/七夕）：官方无玩家婚恋，但 Go 仍暴露七夕任务/榜单/领奖；qixiFinish 只返回固定 pot/exp 文本且不服务端入账，qixiReward 用 catalogGoods(200+type) 造奖。〔internal/modules/festival/handlers_events.go:174-314〕
- **G7-78**（活动/限时历练）：历练面板与加分/领奖分属 _activity 与 _tasksystem 两账本，且 panel 读 activity 状态恒 0，看不到完成任务/积分。〔internal/modules/activity/state.go:15; internal/modules/tasksystem/state.go:14〕
- **G7-82**（活动/通用发奖）：festival 通用发奖路径未把 400017/400003/400008 等映射到钱包/拳脚真账 (仅 activity 模块映射)，被当作普通物品入包。〔internal/modules/festival/service.go:247-268〕
- **G7-83**（活动/发奖）：shop_exchange_goods 等调用方发奖失败仅 warn 后仍返回 errcode 0 成功。〔internal/modules/miscsystems/official.go:547-551〕
- **G7-114**（活动/醒梦·易金）：多件奖励在 festival 通过多次 economy.Update 逐件发，后件失败时不回滚已发件，重试会重复发放。〔internal/modules/festival/service.go:223-244; internal/modules/festival/handlers_spend.go:225-247〕
- **G7-115**（活动/通用）：写操作仅部分支持显式 trans_id/requestId 回执；festival 多数写路径无持久幂等键，且未纳入并发重复请求测试覆盖。〔internal/modules/festival/service.go:147-168; internal/modules/festival/doc.go:76-82〕
- **G7-143**（活动/累计充值抽奖·腊八）：累计充值抽奖与腊八元宝抽奖仍按 catalogGoods(40+times)/(48+total) 顺序取商品，不是官方奖池/权重。〔internal/modules/festival/handlers_login.go:615,682〕
- **G7-144**（活动/名武录·名人录）：名武录/名人录面板按 goodsN(4,8) 生成、抽奖按 (Times+i)%8 顺序取，非官方奖池。〔internal/modules/activity/lottery.go:350,420〕
- **G7-145**（活动/DIY 随机礼包）：DIY 仍按 offset=64+3*refresh 取 6 件、写死折扣 80/300、总价数量×100、刷新 50 元宝。〔internal/modules/festival/handlers_login.go:734,772,779〕
- **G7-146**（活动/叠金·元宝计划·消耗计划）：叠金 totalSpend 无法领取；haoli_heguosui/consume_wing 仍固定 30/100/300 与商品序号发奖；仅 dailyPay/一元计划已走官方表。〔internal/modules/activity/spendplan.go:11,176-201; internal/modules/festival/handlers_spend.go:244-327〕
- **G7-148**（活动/旧周年·每日充值）：旧周年登录/每日充值/新日常/抽奖仍用 catalogGoods 序号生成 7 天/8 档×3 奖励。〔internal/modules/festival/handlers_login.go:376,461; internal/modules/festival/handlers_events.go:615,682,758,820〕
- **G7-149**（活动/活动商店·兑换券·月卡）：活动商店每类 6 件 catalogGoods(260+) 且价格 100*i；give_yueka_days 无校验直接 +30 天。〔internal/modules/festival/handlers_user.go:180-184; internal/modules/festival/handlers_events.go:885〕
- **G7-150**（活动/七夕·端午·排行榜）：七夕/端午/榜单奖励按 catalogGoods 序号生成，潜能/经验/元宝等数值硬编码。〔internal/modules/festival/handlers_events.go:222,371,436〕
- **G7-166**（活动/历练）：无 activityId 加分仍落第一个开启活动，不要求携带与最后面板一致的任务池。〔internal/modules/tasksystem/training.go:34,40,52-57〕
- **G7-169**（活动/发奖）：未实现 grant_with_receipt 账本前后值对账；发奖成功状态写失败重试会重复发放。〔internal/modules/festival/service.go:147-168,223-244; internal/modules/festival/doc.go:76-79〕
- **G7-172**（活动/充值）：本地充值目录缺 product109/product123，百锻阁宝物页仍回“未配置本地充值”，无 mock_unlock 解锁。〔internal/modules/miscextra/local_recharge.go:32-40; internal/modules/account/handler_extra.go:527-555〕
- **G7-175**（活动/残余边界）：残余：慢速/连发楼层伪造 (无 nextFloor+间隔)、常开窗口无开关、无 RequestId 持久幂等、旧 pending 无人工恢复。〔internal/modules/dreamworld/service.go:440-492; internal/modules/festival/doc.go:49-52; internal/modules/festival/doc.go:76-82〕
- **G7-201**（活动/醉仙楼等）：醉仙楼状态已现算；铁匠铺 Count 无写入源恒 0 且奖励 itype 未分流；年兽奖池顺序取未按 prob。〔internal/modules/festival/handlers_progress.go:501-591; internal/modules/festival/handlers_events.go:464-481〕
- **G7-291**（每日/观影/杂项）：shop_exchange_goods 已扣积分/发货，但无累计限购与 trans_id 幂等，发货失败只日志仍成功。〔internal/modules/miscsystems/official.go:513-566〕
- **G7-292**（每日/观影/杂项）：_ACCOUNT.get_config_times 仍读无人写入的 _misc.configTimes，次数恒 0；经脉/副本等消费模块未回写。〔internal/modules/miscsystems/official.go:349-367〕
- **G7-307**（活动）：calendar.point 无任何写入方，限时礼包积分/活动日历游字令恒 0；积分仍落 zhounianjf 与商店不互通。〔internal/modules/festival/handlers_events.go:695,748; internal/modules/miscsystems/official.go:168-171〕
- **G7-308**（活动）：get_shop_info 的 typeName 仍下发数组 (id 为数字下标)，客户端按分组键 tuijian/wupin/attr 取 allGoods 会 nil；应改为以分组键为键的对象。〔internal/modules/festival/handlers_user.go:176-193〕
- **G7-310**（活动）：hasup 已按真实充值、day1 校验 status；但 day2..7 无天数解锁恒 0 且奖励取 catalogGoods(30+day) 非官方表。〔internal/modules/festival/handlers_login.go:457-481〕
- **G7-314**（活动）：通用 consume_wing 配置 itemId 用商品键 good.ID (非真 itemId)，客户端按真物品 id 发货会静默丢奖。〔internal/modules/activity/spendplan.go:176-188,262-264〕
- **G7-316**（活动）：多活动领奖仍忽略 is_email/背包容量：sachet 只校验 is_email 形状后直接入包，每日/府库/醉仙楼等无容量判定或转邮件。〔internal/modules/activity/sachet_exchange.go:10-17; internal/modules/activity/doc.go:143-146〕
- **G7-362**（每日/观影/杂项）：鹿胶 paymaskmake 无初始 300 也无补充入口，余额恒 0，含 cond 11 的特殊面具无法制作；需按官方迁移/补发口径。〔internal/modules/miscsystems/mask.go:24-44; internal/modules/miscsystems/service.go:161-174〕
- **G7-367**（每日/观影/杂项）：miscsystems 多步流程跨 Load→spendCurrencies→updateState 未加角色级整段锁，并发请求可重复制作/超领，非原子。〔internal/modules/miscsystems/mask.go:112-218; internal/modules/miscsystems/viewing.go:71-180〕
- **G7-399**（活动）：名帖兑换读写 festival 本地 _festivalState.sachet.bfmt (默认 21) 与 spcl 局部字段，而抽奖发的是角色档 baifangmingtie，两账分裂；spcl 未落真实货币账。〔internal/modules/festival/handlers_login.go:709-729; internal/modules/festival/state.go:235-236〕
- **G7-401**（活动）：名武录抽奖扣角色档 jianghuling，但商城未把 yxjianghuling1 映射到 jianghuling，购买只会入背包，抽奖币与钱包脱节。〔internal/modules/activity/lottery.go:14,378,427〕
- **G7-402**（活动）：set_fistFootShop_dailyCost 只读 daySelectCost/cost，不读 dailySelectCost，客户端设置被忽略回默认。〔internal/modules/activity/fistshop.go:164-180〕
- **G7-403**（活动）：SpecialState 缺省被 normalize 置 1，BuySpecial 只拒 ==2，未累计支付 7 天即可买特惠。〔internal/modules/activity/state.go:352-368; internal/modules/activity/fistshop.go:263〕
- **G7-405**（活动）：限时历练面板读 _activity 的 point/done/got，加分/领奖/刷新写 _tasksystem，双账本导致面板积分/完成/已领永不更新。〔internal/modules/activity/state.go:15; internal/modules/tasksystem/state.go:14; internal/modules/activity/training.go:12-33〕
- **G7-410**（每日/观影/杂项）：send_email/send_verify_code 只返回 expired_time 不发验证码；bind 按字符串精确比较，6 位补零码含前导 0 必失败，绑定链路不可用。〔internal/modules/miscsystems/account.go:80-220〕
- **G7-420**（活动）：qixiTake 的 Day 无日期键不跨日重置、State 置 1 后 finish 不复位，finish 直接 Finish++ 无去重/日限，次数变活动期一次性。〔internal/modules/festival/handlers_events.go:174-235〕
- **G7-421**（活动）：do_share 只累加次数并回 items(xiyanshui:1)，不发放元宝、不落服务端物品账，无每日次数限制。〔internal/modules/festival/handlers_events.go:847-860〕
- **G7-423**（活动）：五绝挑战初始 number=0 且 add 时 Number++ 而非扣减，无每日发放/日切，无法开始挑战。〔internal/modules/festival/handlers_events.go:580-622〕
- **G7-429**（每日/观影/杂项）：update_boat_point 有 9999 分上限与 7 天 errcode=2；但无活动时间窗、无每日上传次数限制。〔internal/modules/dailymisc/handlers_misc.go:209-250〕
- **G7-508**（日切/周期）：七夕 Day/腊八 YBLottery.Daily 均无日键，永不跨日重置。〔internal/modules/festival/state.go:55-59,108-113; internal/modules/festival/handlers_events.go:198-202; internal/modules/festival/handlers_login.go:674-681〕
- **G7-509**（日切/周期）：拳脚任务只实现 Interval (cd[0]==2) 冷却；Fixed (cd[0]==3) 与 None 均不冷却，可无限重复。〔internal/modules/fist/doc.go:105-106; internal/modules/fist/service.go:339〕
- **G7-511**（日切/周期）：论剑未在 23:00-24:00 返回 errcode=6 封盘，仍可上台/观战。〔internal/modules/biwu/doc.go:62; internal/modules/biwu/service.go:574-605〕
- **G7-512**（日切/周期）：所有日切用 time.Now() 本地时区且忽略 timezone 头，未强制 UTC+8；跨时区部署整体偏移。〔internal/modules/activity/state.go:382-385; internal/modules/festival/service.go:117,137-139; internal/modules/miscsystems/state.go:14-18〕

### P2（边界/性能/契约细节）

- **G0-142**（活动）：get_activity_list 按 type 默认 1 可跑通并有红点，但 isSign 依赖从未写入的 _contentFill.activity.signed，红点恒 N；建议把 isSign 接到签到账。〔internal/modules/contentfill/service_festival.go:15-57〕
- **G0-145**（活动/签到）：签到赛季 75、49 天锚点、补签 20 元宝、签到账唯一均已实现；但红点 isSign 与签到账不通 (见 G0-142)。〔internal/modules/dailymisc/handlers_sign.go:50-64,182-205; internal/modules/contentfill/service_festival.go:30-41〕
- **G0-146**（活动/配置）：春节上架走官方时间窗，但 contentfill 红点仍读另一份 20 条 activities.json 名单且无到期过滤，上架判定未真正统一。〔internal/modules/festival/handlers_spring.go:84-111; internal/modules/contentfill/service_festival.go:21-33〕
- **G2-44**（活动/钱包）：activity/festival 已注入 _miscextra.recharge.TotalRecharge，但 contentfill 的 SetRechargeTotal 未在组合根接线，首充/累充面板仍恒 0。〔internal/app/app.go:262-266; internal/modules/contentfill/service.go:253-264〕
- **G2-51**（活动）：补领接口仅校验名士有效并回显 days，不按 not_received_days 补发；内容层 not_received_days 仍为 0，入口仍隐藏。〔internal/modules/shop/handlers_store.go:299-322; internal/modules/shop/assets/privilege.json〕
- **G3-57**（名士/钱包）：每日福利按游戏日唯一并真实入账 yuanbao/money/meiyu/yinpiao；但 title_receive_per_day 的 exp=10000、pot=10000 未入账。〔internal/modules/shop/handlers_store.go:849-869〕
- **G4-114**（活动/签到）：补签真扣 20 元宝、银票真入账、服务端校验今天/未来/赛季已做；但银票取 25+rand(0..30)=25..55 (官方 25+rand(10,30)=35..55)，且仅信客户端 is_homeland 不校验家园与创建日。〔internal/modules/dailymisc/handlers_sign.go:219-286〕
- **G4-115**（日切/通用）：UNIX 纪元整除已消除；但日/周切口径仍不统一 (科举 ISOWeek、miscsystems 自然日 00:00、部分模块 05:00)，未统一到 05:00。〔internal/modules/dailymisc/handlers_misc.go:13-16; internal/modules/miscsystems/state.go:118-135; internal/modules/shop/state.go:375-390〕
- **G4-116**（日切/论剑）：论剑周键已改周三，但取周三 00:00 (未 -5h)，与统一 05:00 日界/客户端刷新存在 5 小时偏差。〔internal/modules/biwu/state.go:245-250〕
- **G7-39**（活动/时间窗口）：丹青/珍品/秘宝等窗口均按常开处理，无显式开关或过期拒绝；建议按产品口径加配置开关。〔internal/modules/activity/danqing.go:17-31; internal/modules/festival/handlers_spend.go:62-72〕
- **G7-50**（活动/产品）：常开窗口无显式开关、旧 pending 无人工恢复工具、无 requestId 的串行重试未全量持久幂等。〔internal/modules/activity/doc.go:152-158; internal/modules/festival/doc.go:76-82〕
- **G7-76**（活动/通用）：无活动级统一功能开关/暂停名单，风险活动入口无法一键关闭。〔internal/app/app.go:300-330; internal/officialapi/dispatcher.go:31-58〕
- **G7-117**（活动/产品）：所有活动窗口默认常开且无显式配置开关。〔internal/modules/activity/doc.go:152-156; internal/modules/festival/doc.go:49-52〕
- **G7-131**（产品/活动）：活动长期开放为硬编码策略，缺产品口径配置化窗口。〔internal/modules/activity/doc.go:152-156〕
- **G7-147**（活动/名士登录）：官方 8 个 activityId 之外仍回退硬编码布衣/名士/豪侠三页×7 天，未按官方无匹配即拒绝。〔internal/modules/festival/handlers_login.go:187-242〕
- **G7-151**（活动/随机面具）：随机面具仍扁平池均匀 rand.IntN，无官方 MaskRandomGroup/Probability 权重与保底。〔internal/modules/miscsystems/mask.go:72-80; internal/modules/miscsystems/doc.go:111-113〕
- **G7-152**（活动/梦境补给等）：梦境/Boss 奖励组缺官方 dream_reward_roles/dream_reward_floor，按客户端 Rewards.lua 展开或回退，未接官方概率表。〔internal/modules/dreamworld/service.go:723-840; internal/modules/dreamworld/doc.go:251-257〕
- **G7-305**（活动）：补签扣 20 元宝与银票入账已做；但银票取 25..55 (官方 35..55) 且仅信客户端 is_homeland。〔internal/modules/dailymisc/handlers_sign.go:219-286〕
- **G7-365**（每日/观影/杂项）：美誉已按称号档位真实入账并日切一次；但 yinpiao 恒 0 (家园银票 120/90/70 未实现)。〔internal/modules/miscsystems/official.go:96-142〕
- **G7-422**（活动）：set_answer_status 用 2 表示领奖/失败同态且无日期键不重置，pass_num 清零；缺“已领=3/失败=3”分离与日切。〔internal/modules/festival/handlers_user.go:223-256〕
- **G7-430**（每日/观影/杂项）：get_login_yuanbao 把当前钱包元宝全余额放进 data.item.yuanbao，客户端会弹“元宝+全部余额”；应只回本次增量或移除。〔internal/modules/dailymisc/handlers_misc.go:92-121〕
- **G7-506**（日切/周期）：纪元整除已修复；但仍有 ISOWeek/本地 00:00 与 05:00 混用，未统一 gametime 口径。〔internal/modules/dailymisc/handlers_misc.go:13-16; internal/modules/shop/merchant_handlers.go:305; internal/modules/miscsystems/state.go:118-135〕
- **G7-507**（日切/周期）：论剑周界为周三 00:00，非统一周三 05:00。〔internal/modules/biwu/state.go:245-250〕

### 附：建议优先修复顺序

1. 先堵经济/越权口子：`G4-79`（add_currency 任意增发 + 积分多账本）、`G7-63`（任意券码兑 88 元宝）、`G7-510`（delete_login_yuanbao_cache 无门禁）、`G2-43`（雅士福利点无身份校验）、`G2-48`/`G2-63`/`G7-366`（面具成本/解锁信客户端）、`G7-404`（年兽多选档重复领奖）、`G7-43`/`G7-164`（梦境楼层可伪造结算）。
2. 再修奖励主链路：`G7-17`/`G7-82`（festival 通用发奖 400017/400003/400008 未映射真账）、`G5-31`（十载奖励商品键直接入包）、`G4-90`（墨千秋赠礼未发货）、`G6-01`/`G6-03`（铁匠铺/年兽）、`G7-405`/`G7-14`/`G7-45`/`G7-166`（历练/天缘双账本与串档）、`G7-59`（叠金永不可领）、`G7-399`（名帖兑换分裂）。
3. 然后修日切与契约：`G7-512`/`G4-119`（统一 UTC+8 与 05:00）、`G7-508`/`G4-117`（七夕/腊八日切）、`G7-509`（Fixed 冷却）、`G7-511`/`G4-118`（23:00 封盘）、`G5-43`（十载/画影楼/家园 00:00）、`G7-305`/`G4-114`（签到银票口径）、`G7-308`（typeName 形状）、`G7-316`（is_email）。
4. 最后补占位活动表与开关：`G7-143`~`G7-150`、`G7-151`/`G7-152`、`G7-147`、`G7-58`/`G7-310`、`G7-52`/`G7-172`（product109/123）、`G7-39`/`G7-117`/`G7-76`（窗口/功能开关）、`G7-48`/`G7-169`/`G7-115`（发奖回执与 requestId 持久幂等）。
