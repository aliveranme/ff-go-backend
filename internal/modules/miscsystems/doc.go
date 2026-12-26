// Package miscsystems 移植官方“系统杂项”域。
//
// # 官方路由
//
// 逐条照抄 routes.php（方法与路径），36 条中 34 条在本包注册；两条已由
// archive 接管：
//
//	POST /api/v5/login_device   LoginController::login
//	POST /api/v5/logout_device  UserController::logout
//
// 这两条不重复注册（ServeMux 会 panic），设备登录/登出仍由 archive 负责。
//
// # 状态划分
//
//   - 角色档 `_misc`（roledata）：面具已制作/赠礼领取时间、观影堂每日次数与特权、
//     官职政绩与今日俸禄、散人外门档位、各功能次数、周年积分、冥币日额度、
//     优惠券、武学突破领取标记。切档/删档随角色档走。
//   - misc_bindings / misc_verify_codes（本包 SQL）：账号级 email/phone/isBind/
//     is_logout/auth 与 30 分钟验证码。官方存在 tbl_game_user 与 Redis，
//     角色档存不下账号级数据。
//   - 货币：元宝/银两/美誉等走 wallet/economy；economy 尚未登记的官方币种
//     （guanyingquan、paymaskmake）直接写角色档，并在响应里回真实余额。
//   - dataVer：领取赠礼等需要 __saveAction 的接口回递增后的 dataver.Counter。
//
// # 官方校准的部分
//
// 面具（HomelandController / MaskController / MakeMask）
//   - get_makeMask_info：spNum/payNum 读真实余额；randomList 由 shoplist 反查
//     maskUpgrade 的 maskId（官方 MaskRandomGoods 未随包）；payMaskList 按
//     specialSyntheticMask.series 分组并标已制作 state。
//   - make_randomMask：cost 只接受 1..100（官方客户端 ceil(100×(1-NPC减速))），
//     扣 spcl；grantType=2 走邮箱；返回 spNum/goodsId。
//   - make_payMask：按 specialSyntheticMask.makecondition 校验 4 声望/6 银票/
//     7 饰品材料/8 雪矾/11 鹿胶，spCost 只扣饰品材料；已制作不可重复；
//     制作成功建 tbl_make_mask_gift_record 等价记录（receive_time = 当日 0 点）。
//   - get_payMask_gift_info / receive_payMask_gift：窗口 state 0/1/2/3/4 与官方
//     getPayMaskGiftList 一致；下一次领取 = 当日 0 点 + rewardsdays；过期窗口
//     不出现在 giftList，领取回“赠礼发放时间已结束”。
//   - mask_upgrade：params 的 4/6/7/8 与官方相同（4 只校验声望，6/7/8 扣除），
//     响应回 currencyVersion。
//
// 账号 / 邮箱 / 设备（LoginController / UserController）
//   - get_bind_info / get_email：email 未绑定回字符串 "0"，phone 回数字；
//     is_bind/is_logout 0/1；get_bind_info 额外回 auth。
//   - send_email / send_verify_code：邮箱/手机格式校验、event_type 1..4、
//     验证码 6 位、30 分钟有效、同一 key 重发覆盖。
//   - bind_device（邮箱）/ bind_device_2（邮箱或手机）：验证码一次性消费；
//     email 全局唯一（其它账号 isBind=1 即拒绝）、一个账号只能绑定一次邮箱；
//     手机按官方 ^1[3456789]\d{9}$ 校验并回 auth=1，首次手机实名补
//     truenamegift1（官方 LoginController::bind 赠品）。
//
// 观影堂（ViewingHall / ViewingPrivileges / YuekaController）
//   - get_viewing_hall：官方抓包的 9 档奖励、6 条 ruleDesc、coolDown=60、
//     guanyingquan/privilege_expired_time/privilege_remaining_watches 动态字段。
//   - get_viewing_reward：每档每日 maxTimes（达到回 errcode 1），is_free=0 扣
//     观影券（不足 errcode 1），is_free=2 需要有效特权且每日 8 次
//     （没有/用尽均 errcode 2）；itemType 3/4 由服务端入账，1/2 由客户端
//     addItemCount/addAttr 后随存档上传（官方 handleSpecialItem 对普通物品
//     也是直接 return true）。
//   - 特权信息/领取：status 0/1/2，门槛 10 次、加送 42 天（客户端
//     viewingHallactivity.lua），领取后状态 2 且只可领一次。
//   - check_has_yashi：读 _shop.privilege.yashi_expired_time（shop 模块账）。
//
// 官职 / 政绩（ExamController / GuanYuan）
//   - get_user_guanzhi / upload_zhengji / delete_my_guanzhi：读写角色档
//     officialType/officialAchievement 镜像与 _misc.official；辞官清空并记
//     7 天冷却（官方 ciguan_time 缺省 7 天）。
//   - get_guanzhi_fenlu：没有官职回 errcode 1；每日一次美誉，重复领取回
//     meiyu=0；美誉值取 officialChenHao.lua 命中档位的 number。
//
// 其他
//   - get_youxia_upgradeCondition / youxia_upgrade_condition /
//     delete_youxia_upgradeCondition：按 mcmrestrictLevel 的 100/101 顺序
//     解锁，扣除 dmartial/amartial/bmartial，并回 currencyVersion。
//   - add_user_mingbi：官方上限 1680/1440/2442/700，戴面具 +25%，回
//     mingbi（今日已用）/number（本次实发）/count（钱包余额）。
//   - get_config_times：逐条复刻 getMeridianTimes 的 switch（500/500×次数
//     上限 3000/50/10/(次数+1)×10），只报价不扣钱。
//   - check_failed_history_sign：缺 trans_id 回 errcode 4，合法 trans_id 回 0。
//   - get_random_userdata：优先从 role_saves 随机一个真实角色，回 id/name/sex；
//     没有其它角色时退回 npc.lua 名字。
//   - get_discount_coupon：已有券回 success=1，否则记录请求体数值键并回
//     success=0 + items。
//   - shop_exchange_goods：只实现周年礼券/充值积分两个活动商店
//     （100×档位价，zhounianqin_jf 服务端补发物品，zhounianqin_cz 客户端发货）。
//
// # 已知差异 / 缺口
//
//   - 账号绑定与 archive 的账号状态是两套表：本包写 misc_bindings，archive 的
//     login_device/logout_device 读自己的 archive_accounts。要让设备登录看到
//     这里的 email/isBind，需要主线把两边合并（本包被要求不改包外代码）。
//   - send_email/send_verify_code 不真发邮件/短信：验证码只落 misc_verify_codes。
//   - 赠礼 limit 字段只用于文案；官方 receivePayMaskGift 也没有按 limit 截断，
//     只按 rewardsdays 与活动窗口。四个档位窗口最晚 2026-11-01，之后
//     giftList 为空是官方行为（没有采用 Python 的“全部过期=常开”推断）。
//   - 随机面具没有官方 MaskRandomGoods/Group/Probability：货架来自 maskUpgrade，
//     odds 用 100/2^(level-1)（与 Python 补充一致，不是官方权重）；付费合成
//     缺 specialSyntheticSeries，系列名统一为“墨千秋”。
//   - 观影堂奖励 itemType 1/2 不写服务端物品账；背包满判定缺失，is_email=1
//     时直接发邮件。特权购买（App Store 产品 product102）不在本包，buy_times
//     只能由角色档/GM 写入。
//   - exam_conf 缺失：俸禄美誉取称号 number，家园银票（120/90/70）固定 0；
//     upload_zhengji 不校验授官资格（科举/殿试模块未移植）。
//   - zhounianjf_config 缺失：每日总上限固定 100，按类型不设上限；
//     martial_level_task_config 缺失：固定发 skillUpItem01×1 且只发一次。
//     add_zhounian_jifen 写角色档 zhounianqin_jf (与活动商店/add_currency 同键),
//     不再写旧键 zhounianjf。
//   - receive_payMask_gift 在标记领取的同一 Update 内服务端真实发放奖励:
//     shoplist 键经 content.Good 解析成 itemId, 货币写角色档货币字段, 其它
//     物品进背包 (客户端对 itype 6/10 不处理, 不再丢奖励)。
//   - addmingbiupper 活动加成未实现；get_config_times 只读
//     _misc.configTimes（官方分散在 Options/Redis）；经脉/副本等消费模块尚未
//     回写这个键，因此次数通常为 0，价格公式仍与官方一致。
//   - 活动开关（viewingHallactivity / specialMaskgift 的 is_open/status）没有
//     后台 Options 账：内容存在即视为开启。
//   - currencyVersion：扣 spcl/yinpiao/zongheng 走 economy，会统一递增版本；
//     官方只对新币种（银票/雪矾）递增。
//   - delete_youxia_upgradeCondition 官方登记 POST 且要求 currencyVersion；
//     客户端实际发 GET。本包保留 GET 别名，但 GET 没有 body 时仍按官方回
//     errcode 1（不会凭空成功）。
//   - get_random_userdata 官方从排行榜取，本服没有排行榜服务。
//   - shop_exchange_goods 的玩家摆摊（social 域）未移植；非周年 shop_id 明确
//     回“商店不存在”，不伪造成功。
//   - 南柯梦境、签到额外奖励账未移植：两个查询接口只做官方“无数据”兜底。
//   - 本包已由 app 组合根挂载，并注入 mailbox.Service 作为 Mailer；grantType=2/
//     is_email=1 可投递真实系统邮件。账号绑定表与 archive 的共享化仍见上方缺口。
package miscsystems
