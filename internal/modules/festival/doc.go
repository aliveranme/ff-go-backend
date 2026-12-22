// Package festival 承接 fz_api/action_festival.py 的活动子集 (官方 81 个接口中的 78 个)。
//
// # 领域边界
//
//   - 角色状态写在角色档的 _festivalState 字段 (JSON), 按角色隔离;
//     等价于 Python 的 work/action_festival_state.json。
//   - 奖励经 economy.Service 落账: 商品键先解析成真物品 id (store/shoplist.lua 快照);
//     解析出来的 itemId 若登记为货币 (如 400005 → yinpiao), 走钱包/角色档币种,
//     与 items_currency.grant/add_currency 同义。未知商品一律回官方 errcode,
//     绝不伪造成功。
//   - 活动配表来自 activity_data.json 的官方子集 (mingshi / waking / practice /
//     wumen / mibao / nian / smithy / ybconsume / caishenbang), 商品目录来自
//     activity/shoplist.lua + store/shoplist.lua 的裁剪快照, 客户端 Lua 表
//     (goodluck / dragonBoat / weekactivity / specialChenHao) 一并内嵌。
//     运行时不访问 main-reverse。
//   - dataVer 由注入的 *dataver.Counter 递增, 与客户端 ServerActionSystem 的
//     会话内版本号语义一致。
//
// # 未实现 (路由未注册, 归属其它模块)
//
//   - do_mingren_lottery (GET /api/v5/do_mingren_lottery/{times}): 名人录的币/次数账
//     在 activities.py, 由 internal/modules/activity 承担。
//     这几个端点在 Python 里就是 action_festival 转发给 activities 的薄壳。
//   - get_luck_box_good / buy_luck_box_good: 天缘奇盒货架与购买账在 activities
//     (get_luck_box_list 由 activity 模块注册; 领取端尚未在 Go 侧接线)。
//   - add_training_task_point / refresh_training_task_list / get_training_task_reward:
//     限时历练的任务/积分账在 activities (get_training_task_list 由 activity 模块注册;
//     加分/刷新/领奖尚未在 Go 侧接线)。
//   - exchange_award_to_sachet_new: 香囊秘格兑换账在 activities
//     (get_sachet_attic_new_list 由 activity 模块注册; 兑换端尚未在 Go 侧接线)。
//   - get_limit_package/{itemId} 与 check_pay_sign: 归 shop 模块; 本服没有支付渠道,
//     付费类接口不伪造成功。
//
// # 江湖三友与活动缓存 (ActivityController)
//
// | 方法 | 路径 | 状态 | 说明 |
// | --- | --- | --- | --- |
// | GET | /api/v5/get_jhsanyou_list | 已实现 | 九个 NPC 的 rq/tp 榜单, 按 rq DESC、tp DESC 排序; canVote 由当日已投次数 (<20) 决定。 |
// | POST | /api/v5/vote_to_jhsanyou | 已实现 | itype=1 加 1~3 rq, itype=2 加 1 rq; 每次 tp+1; 每日 20 票, errcode 2 为用尽; 应答带 dataVer。 |
// | GET | /api/v5/del_activity_cache | 已实现 | 测试/管理后门, 清 DIY 商品列表缓存 (下次按配表重算); 生产环境仅 uuid 含 fzjhtest 可达, 否则 404。POST 同实现作为任务兼容别名。 |
//
// 投票账写在角色档 _festivalState 的 jhsy 字段 (tp/rq/day/votes), 每日按服务器
// 自然日重置 votes; 不发放任何奖励, 只维护官方榜单计数。
//
// # 兑换券 (VoucherController)
//
// | 方法 | 路径 | 状态 | 说明 |
// | --- | --- | --- | --- |
// | POST | /api/v5/get_voucher_prize | 已实现 | 4399 老兑换码入口; 与 get_voucher_prize_2 共用 _festivalState.voucher 使用账, 同一券码只能兑换一次。GET 作为任务兼容别名走同一实现。 |
// | GET | /api/v5/clean_voucher_record | 已实现 | 测试后门: 清空兑换券使用账; 生产环境仅 uuid 含 fzjhtest 可达, 否则 404。POST 同实现作为任务兼容别名。 |
// | GET | /api/v5/clean_voucher_record_2 | 已实现 | 同上 (官方赛季券入口在本服也落到同一本 voucher 账)。POST 同实现作为任务兼容别名。 |
//
// 官方老兑换码 (`tbl_voucher_list`) 与赛季券 (`tbl_voucher_get`/`tbl_voucher_record`)
// 是 admin 库里的外部发码表, 本服不持有券码目录; 两个入口复用 action_festival
// 的 voucher.got 账本与既有 get_voucher_prize_2 契约 (yuanbao 88), 不另造奖励。
// 清理路由只清使用记录, 不触碰余额/物品。
//
// # 与 Python 原版的已知差异
//
//   - 累计充值 (首充礼/叠金充值/聚宝盆/充值抽奖解锁): Python 读 content_fill 的
//     充值账本。Go 侧没有该账本, 默认恒为 0 (面板保持"未达成"), 组合根可通过
//     Service.SetRechargeTotal 注入真账。这样不会把付费档位伪造成可领。
//   - 拳脚属性奖励 (武门试炼 type 2/4 的 accpoint 等): 归属拳脚模块。默认只出现在
//     应答里不落账; 组合根可用 Service.SetAttributeGranter 接上拳脚账。
//   - 武门试炼进度: Python 读 fist_main 的任务次数/锻境等级; Go 侧通过
//     Service.SetWumenProgress 注入, 未注入时所有任务按"未达标"处理。
//   - 醒梦层数: Python 读 dream_world_state.wakingPoint; Go 侧优先读角色档同名字段
//     (wakingPoint / maxFloor), 未接线时最高层为 0。
//   - 铁匠铺淬炼次数: Python 的服务端 count 从不上涨 (没有淬炼回调), 这里保持同样语义,
//     面板回 quench_count 状态值。
//   - 发货方向: Python 对 A1/A2 面板 (抽奖/DIY/七夕/龙舟/新日常/周年登录/首充/
//     元旦/年兽/彩蛋等) 只回字段, 由客户端 fromNetworkGrantGoods / addItemCount 本地入包;
//     Go 侧按本仓库既有约定 (anniversary/shop) 以服务端为真源, 在应答的同时落账,
//     应答字段保持与客户端契约一致。若客户端也对同一应答本地入包, 会重复发放。
//   - 发奖幂等: Python 用 grant_with_receipt 的收据账保证"落账一次"。这里在角色锁内
//     先校验后落账再写状态; 若发奖成功后状态写入失败, 客户端重试可能重复发放
//     (钱包/物品本账仍是真源)。与 Python 的收据账相比少一层补偿。
//   - 秘宝 (江湖秘宝) 的 pending/delivered 逐件补发收据简化为整体领取; 失败时保留
//     pending, 可用同一请求重试。
//   - 首充/叠金/聚宝盆/充值抽奖的"按天"口径 (每日充值额) 没有日账, 只保留总额钩子。
//   - get_user_info 的钱包投影只覆盖元宝与名士到期时间 (Python 还投影传承/特权其余字段,
//     那些账本尚无 Go 端口)。
//   - 分享奖励、七夕任务货币、龙舟积分只回面板/结果字段, 不落账 (与 Python 一致:
//     客户端按应答字段本地加值)。
package festival
