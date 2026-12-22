// Package lucky 实现 LuckyDrawController 的「江湖好运来」礼盒子集 (3 条官方路由):
//
//	POST /api/v5/buy_luckybox      好运积分/元宝兑换好运礼盒
//	POST /api/v5/del_money_ceiling 测试后门: 清除本角色累计充值额度
//	GET  /api/v5/get_lucky_point   好运积分余额与礼盒剩余兑换次数
//
// # 领域边界
//
//   - 状态写在角色档的 _lucky 字段 (JSON), 按角色隔离: 礼盒兑换次数与
//     累计充值额度。好运积分本身不另立账本, 复用钱包的 haoyuntongbao
//     (economy 的 lucky_coin → haoyuntongbao 归一), 与 festival 的
//     get_lucky_goods / buy_lucky_goods / exchange_lucky_point 读的是同一份余额。
//   - 元宝走 wallet 账本, 扣费/发放全部经 economy.Service, 模块内不保存第二份余额。
//   - 礼盒价格与上限来自官方 jh_luck_conf 快照 (LuckyPointBox.php 的内嵌默认值):
//     lucky_point 1 个 100 积分 / 5 个 400 积分, 上限 5 个;
//     yuanbao 1 个 288 元宝 / 10 个 2304 元宝, 上限 10 个。
//     上限是活动期总量 (官方 redis 键按活动结束时间过期), 不是每日重置。
//
// # 与官方的差异
//
//   - 官方礼盒购买只扣费并累加次数, 不直接发道具; 本模块保持同样语义,
//     绝不伪造礼盒内容 (奖励由客户端开盒流程处理)。
//   - 官方 delMoney 删除 redis 里的累计充值/领奖标记。本服没有充值账本,
//     额度落在 _lucky.ceiling; 该路由是官方测试后门, 生产环境只对 uuid
//     含 fzjhtest 的账号开放, 其余按未注册路由 404。
//   - 官方按 cid 记账 (同一账号多角色共享), 本模块按角色隔离; 与角色档
//     模型的其它活动一致。
//
// # 文档表
//
// | 方法 | 路径 | 状态 | 说明 |
// | --- | --- | --- | --- |
// | POST | /api/v5/buy_luckybox | 已实现 | type=lucky_point/yuanbao, num=1/5 或 1/10; 扣积分或元宝并累加次数, 超上限 errcode 1「今日兑换已达上限」; 应答含礼盒面板与 dataVer。 |
// | POST | /api/v5/del_money_ceiling | 已实现 | 测试后门: 清空 _lucky.ceiling; 生产环境 uuid 不含 fzjhtest 时 404。 |
// | GET | /api/v5/get_lucky_point | 已实现 | 返回 yuanbao / total_point / point_left / yuanbao_left, 与官方 getLuckyData 同形。 |
package lucky
