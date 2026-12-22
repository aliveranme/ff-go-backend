package lucky

// 礼盒使用的两种货币键。lucky_point 是官方 LuckyPoint 旧币, economy 把
// lucky_coin 归一到 haoyuntongbao; festival 的好运来面板读同一键。
const (
	luckyPointCurrency = "haoyuntongbao"
	yuanbaoCurrency    = "yuanbao"

	boxLuckyPoint = "lucky_point"
	boxYuanbao    = "yuanbao"
)

// boxRule 是一个礼盒档位的官方配置: 允许的购买个数与活动期总上限。
// 数据来自 LuckyPointBox.php 内嵌的 jh_luck_conf 默认值。
type boxRule struct {
	limit    int64
	products map[int64]int64 // num → cost
}

var boxRules = map[string]boxRule{
	boxLuckyPoint: {
		limit:    5,
		products: map[int64]int64{1: 100, 5: 400},
	},
	boxYuanbao: {
		limit:    10,
		products: map[int64]int64{1: 288, 10: 2304},
	},
}

// boxCost 查官方价格表; 未登记的 type 或 num 返回 ok=false (官方 errcode 文案 "wrong num")。
func boxCost(kind string, num int64) (cost, limit int64, ok bool) {
	rule, exists := boxRules[kind]
	if !exists {
		return 0, 0, false
	}
	cost, exists = rule.products[num]
	if !exists {
		return 0, 0, false
	}
	return cost, rule.limit, true
}

// left 计算活动期剩余兑换次数, 已超上限时截到 0。
func left(limit, used int64) int64 {
	remaining := limit - used
	if remaining < 0 {
		return 0
	}
	return remaining
}

// panel 复现 LuckyPointBox::getLuckyData 的应答字段。
func panel(yuanbao, points, usedLucky, usedYuanbao int64) map[string]any {
	return map[string]any{
		"yuanbao":      yuanbao,
		"total_point":  points,
		"point_left":   left(boxRules[boxLuckyPoint].limit, usedLucky),
		"yuanbao_left": left(boxRules[boxYuanbao].limit, usedYuanbao),
	}
}

func invalidParam() error { return fail("invalid param") }

func wrongNum() error { return fail("wrong num") }

func boxLimitReached() error { return fail("今日兑换已达上限") }
