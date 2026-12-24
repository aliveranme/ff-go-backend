package common

import (
	"fmt"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetsFS = modules.ModuleFS("common")

// Content 是本模块用到的官方配置快照。
type Content struct {
	Luck  LuckContent
	Goods map[string]Good
	Fuben map[string]FubenRow
	Spend SpendContent

	luckByID map[string]LuckConfig
}

// LuckContent 是官方天缘奇盒表 (`luck_box_conf` + 奖池 + 折扣表)。
type LuckContent struct {
	Configs   []LuckConfig   `json:"configs"`
	Rewards   []LuckReward   `json:"rewards"`
	Discounts []LuckDiscount `json:"discounts"`
}

// LuckConfig 是一个奇盒活动配置。
type LuckConfig struct {
	ActivityID      string `json:"activityId"`
	FreeTimes       int64  `json:"freeTimes"`
	RefreshCurrency string `json:"refreshCurrency"`
	RefreshCost     int64  `json:"refreshCost"`
	MenpaiNum       int64  `json:"menpaiNum"`
	PreciousNum     int64  `json:"preciousNum"`
	RareNum         int64  `json:"rareNum"`
	OrdinaryNum     int64  `json:"ordinaryNum"`
	MaxLimit        int64  `json:"maxLimit"`
	DiscountID      int64  `json:"discountId"`
}

// LuckReward 是官方奖池的一行。
type LuckReward struct {
	RID            int64  `json:"rid"`
	RType          int64  `json:"rtype"`
	ConstraintType int64  `json:"constraintType"`
	LimitParam     string `json:"limitParameter"`
	GoodsID        string `json:"goodsId"`
	Name           string `json:"name"`
	Describe       string `json:"describe"`
	Number         int64  `json:"number"`
	BuyCurrency    string `json:"buyCurrency"`
	BuyCost        int64  `json:"buyCost"`
}

// LuckDiscount 是整轮折扣档。
type LuckDiscount struct {
	ID          int64   `json:"id"`
	DiscountID  int64   `json:"discountId"`
	Rate        float64 `json:"rate"`
	Probability int64   `json:"probability"`
}

// Good 是 store_goods 表中发货需要的元数据。
type Good struct {
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	IType  int64  `json:"itype"`
}

// FubenRow 是一条官方副本开关配置。
type FubenRow struct {
	Status int64  `json:"status"`
	Name   string `json:"name"`
	Title  string `json:"title"`
}

// SpendContent 是 get_spend_info 的 action 白名单与累充档位。
type SpendContent struct {
	Actions []string `json:"actions"`
	Tiers   []int64  `json:"tiers"`
}

// loadContent 读取全部内嵌 JSON; 失败属于构建缺陷。
func loadContent() (*Content, error) {
	c := &Content{}
	raw, err := assetsFS.ReadFile("assets/luck.json")
	if err != nil {
		return nil, fmt.Errorf("common: reading embedded luck.json: %w", ErrConfig)
	}
	luck, err := decodeLuck(raw)
	if err != nil {
		return nil, fmt.Errorf("common: %v: %w", err, ErrConfig)
	}
	if len(luck.Configs) == 0 || len(luck.Rewards) == 0 {
		return nil, fmt.Errorf("common: lucky-box table is empty: %w", ErrConfig)
	}
	c.Luck = luck

	raw, err = assetsFS.ReadFile("assets/goods.json")
	if err != nil {
		return nil, fmt.Errorf("common: reading embedded goods.json: %w", ErrConfig)
	}
	goods, err := decodeGoods(raw)
	if err != nil {
		return nil, fmt.Errorf("common: %v: %w", err, ErrConfig)
	}
	if len(goods) == 0 {
		return nil, fmt.Errorf("common: goods table is empty: %w", ErrConfig)
	}
	c.Goods = goods

	raw, err = assetsFS.ReadFile("assets/fuben.json")
	if err != nil {
		return nil, fmt.Errorf("common: reading embedded fuben.json: %w", ErrConfig)
	}
	fuben, err := decodeFuben(raw)
	if err != nil {
		return nil, fmt.Errorf("common: %v: %w", err, ErrConfig)
	}
	c.Fuben = fuben

	raw, err = assetsFS.ReadFile("extensions/spend.json")
	if err != nil {
		return nil, fmt.Errorf("common: reading embedded spend.json: %w", ErrConfig)
	}
	spend, err := decodeSpend(raw)
	if err != nil {
		return nil, fmt.Errorf("common: %v: %w", err, ErrConfig)
	}
	if len(spend.Actions) == 0 || len(spend.Tiers) == 0 {
		return nil, fmt.Errorf("common: spend table is empty: %w", ErrConfig)
	}
	c.Spend = spend

	c.luckByID = make(map[string]LuckConfig, len(luck.Configs))
	for _, cfg := range luck.Configs {
		c.luckByID[cfg.ActivityID] = cfg
	}
	return c, nil
}

// luckConfig 按 activityId 取奇盒配置。
func (c *Content) luckConfig(activityID string) (LuckConfig, bool) {
	cfg, ok := c.luckByID[activityID]
	return cfg, ok
}

// good 按商品 id 取发货元数据。
func (c *Content) good(goodsID string) (Good, bool) {
	good, ok := c.Goods[goodsID]
	return good, ok
}

// fubenStatus 复刻官方 config_fuben_open 判定: 未登记的地图默认开启,
// 已登记的按 status 返回 (当前配置快照只登记客户端已移除的旧地图)。
func (c *Content) fubenStatus(fbID string) int64 {
	if row, ok := c.Fuben[fbID]; ok {
		return row.Status
	}
	return 1
}

// spendAllowed 判断 action 是否在显式白名单里。
func (c *Content) spendAllowed(action string) bool {
	for _, item := range c.Spend.Actions {
		if item == action {
			return true
		}
	}
	return false
}
