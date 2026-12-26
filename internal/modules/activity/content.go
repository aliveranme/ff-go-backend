package activity

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetsFS = modules.ModuleFS("activity")

// Content 是活动域全部内嵌配置快照。
type Content struct {
	Goods      []Good
	Store      map[string]StoreGood
	DailyTasks []DailyTask
	Treasury   TreasuryContent
	Duobao     DuobaoContent
	Sutra      SutraContent
	Sachet     SachetContent
	Danqing    DanqingContent
	Training   TrainingContent
	Toast      FestivalContent
	Nian       FestivalContent
	Cuilian    CuilianContent
	Luck       LuckContent
	Dailypay   DailypayContent
	DailyChest []DailyChest
	FistShop   FistShopContent
	Currencies map[string]CurrencyMeta

	goodsByID map[string]int
}

// Good 是 `activity/shoplist.lua` 抽出的活动展示商品（客户端按表键查名）。
type Good struct {
	ID     string `json:"id"`
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	Dsc    string `json:"dsc"`
	Icon   string `json:"icon"`
}

// StoreGood 是 `store/shoplist.lua` 的服务端发货元数据（按商品表键索引）。
type StoreGood struct {
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	IType  int64  `json:"itype"`
}

// DailyTask 是 `activity/dailyTask.lua` 的一条真任务。
type DailyTask struct {
	ID     int64  `json:"id"`
	TaskID string `json:"taskid"`
	Name   string `json:"name"`
	Dsc    string `json:"dsc"`
	Points int64  `json:"points"`
}

// DailyChest 是官方 `dailyTaskGift` 宝箱档位。
type DailyChest struct {
	ID        int64   `json:"id"`
	NeedPoint int64   `json:"needpoints"`
	Rewards   [][]any `json:"rewards"`
}

// TreasuryContent 是地仓府库的进度奖与随机奖表。
type TreasuryContent struct {
	Progress []TreasuryProgress `json:"progress"`
	Random   []TreasuryRandom   `json:"random"`
}

// TreasuryProgress 是 `wareHouseProgressAwards.lua` 的一行。
type TreasuryProgress struct {
	ID        int64 `json:"id"`
	Gift      []any `json:"gift"`
	Condition int64 `json:"condition"`
}

// TreasuryRandom 是 `wareHouseRandomAwards.lua` 的一行。
type TreasuryRandom struct {
	ID          int64  `json:"id"`
	JackpotType int64  `json:"jackpottype"`
	Gift        []any  `json:"gift"`
	GiftType    int64  `json:"gifttype"`
	Weight      int64  `json:"weight"`
	Comment     string `json:"comment"`
}

// DuobaoContent 是官方江湖夺宝奖池。
type DuobaoContent struct {
	Levels []DuobaoLevel `json:"levels"`
	Gifts  []DuobaoGift  `json:"gifts"`
}

// DuobaoLevel 是夺宝品质的保底档位。
type DuobaoLevel struct {
	ID        int64 `json:"id"`
	Level     int64 `json:"level"`
	Money     int64 `json:"money"`
	Condition int64 `json:"condition"`
	Breakeven int64 `json:"breakeven"`
	Lowest    int64 `json:"lowest"`
	Highest   int64 `json:"highest"`
}

// DuobaoGift 是夺宝奖池的一件奖品。
type DuobaoGift struct {
	RID        int64   `json:"rid"`
	Level      int64   `json:"level"`
	RewardType int64   `json:"rewardType"`
	Rewards    [][]any `json:"rewards"`
	Text       string  `json:"text"`
	Weight     int64   `json:"weight"`
	Num        int64   `json:"num"`
	Icon       string  `json:"icon"`
}

// SutraContent 是藏经阁官方配置与 369 行货架。
type SutraContent struct {
	Config SutraConfig `json:"config"`
	Gifts  []SutraGift `json:"gifts"`
}

// SutraConfig 是 `SutraPavilionConfigure`。
type SutraConfig struct {
	FreeTimes       int64   `json:"freeTimes"`
	RefreshMoney    int64   `json:"refreshMoney"`
	RefreshType     int64   `json:"refreshType"`
	RefreshDiscount int64   `json:"refreshDiscount"`
	BuyTimes        int64   `json:"buyTimes"`
	Discounts       int64   `json:"discounts"`
	DiscountsNum    float64 `json:"discountsNum"`
	ShopSell        [][]any `json:"shopSell"`
}

// SutraGift 是 `SutraPavilionCornucopiagift` 的一行。
type SutraGift struct {
	GiftID        int64  `json:"giftId"`
	GoodsID       string `json:"goodsId"`
	Number        int64  `json:"number"`
	LevelType     int64  `json:"levelType"`
	Inventory     int64  `json:"inventory"`
	Weight        int64  `json:"weight"`
	MoneyNumber   int64  `json:"moneyNumber"`
	OriginalCost  string `json:"originalCost"`
	DiscountPrice int64  `json:"discountPrice"`
	Sell          int64  `json:"sell"`
}

// SachetContent 是香囊秘阁期次与礼包。
type SachetContent struct {
	Levels []SachetLevel `json:"levels"`
	Gifts  []SachetGift  `json:"gifts"`
}

// SachetLevel 是一个秘阁格档。
type SachetLevel struct {
	Level     int64   `json:"level"`
	Type      int64   `json:"type"`
	Text      string  `json:"text"`
	StartTime []int64 `json:"startTime"`
	EndTime   []int64 `json:"endTime"`
}

// SachetGift 是一档可选礼包。
type SachetGift struct {
	ID      int64   `json:"id"`
	Level   int64   `json:"level"`
	Price   int64   `json:"price"`
	Text    string  `json:"text"`
	Rewards [][]any `json:"rewards"`
}

// DanqingContent 是丹青阁窗口、礼包与奖池。
type DanqingContent struct {
	Windows []DanqingWindow `json:"windows"`
	Gifts   []DanqingGift   `json:"gifts"`
	Pools   []DanqingPool   `json:"pools"`
}

// DanqingWindow 是一个官方活动窗口。
type DanqingWindow struct {
	ID         int64   `json:"id"`
	ActivityID string  `json:"activityId"`
	StartTime  []int64 `json:"startTime"`
	EndTime    []int64 `json:"endTime"`
	PoolList   []int64 `json:"poolList"`
}

// DanqingGift 是丹青阁的一档礼包。
type DanqingGift struct {
	ID           int64    `json:"id"`
	Type         int64    `json:"type"`
	Money        string   `json:"money"`
	Condition    float64  `json:"condition"`
	Discount     *float64 `json:"discount"`
	Number       int64    `json:"number"`
	RewardNumber int64    `json:"rewardNumber"`
	JackpotID    string   `json:"jackpotId"`
	Reduplicate  int64    `json:"reduplicate"`
	Retrieval    int64    `json:"retrievaltype"`
	Text         string   `json:"text"`
}

// DanqingPool 是奖池中的一档可选奖励。
type DanqingPool struct {
	RID       int64   `json:"rid"`
	JackpotID string  `json:"jackpotId"`
	Gifts     [][]any `json:"gifts"`
	Weight    float64 `json:"weight"`
}

// TrainingContent 是限时历练活动、任务、档位与礼包。
type TrainingContent struct {
	Activities []TrainingActivity `json:"activities"`
	Tasks      []TrainingTask     `json:"tasks"`
	Tiers      []TrainingTier     `json:"tiers"`
	Gifts      map[string][][]any `json:"gifts"`
}

// TrainingActivity 是一个历练活动窗口。
type TrainingActivity struct {
	ID           int64   `json:"id"`
	ActivityID   string  `json:"activityId"`
	RefreshMoney int64   `json:"refreshMoney"`
	TaskTimes    int64   `json:"taskTimes"`
	LevelID      []int64 `json:"levelId"`
}

// TrainingTask 是一条历练任务。
type TrainingTask struct {
	ID         int64  `json:"id"`
	TaskType   string `json:"tasktype"`
	Name       string `json:"name"`
	Desc       string `json:"desc"`
	CNum       int64  `json:"cnumber"`
	NeedPoints int64  `json:"needpoints"`
	Weight     int64  `json:"weight"`
	StartTime  string `json:"starttime"`
	EndTime    string `json:"endtime"`
}

// TrainingTier 是一个历练积分档位。
type TrainingTier struct {
	ID         int64   `json:"id"`
	NeedPoints int64   `json:"needpoints"`
	GiftIDs    []int64 `json:"giftIds"`
}

// FestivalContent 是醉仙楼/年兽的档位、礼包与随机奖池。
type FestivalContent struct {
	Tiers   []FestivalTier          `json:"tiers"`
	Gifts   map[string][]RewardPair `json:"gifts"`
	Jackpot []JackpotRow            `json:"jackpot"`
}

// FestivalTier 是一个共饮/驱赶档位。
type FestivalTier struct {
	RID      int64   `json:"rid"`
	RType    int64   `json:"rtype"`
	AwardLim int64   `json:"award_limit"`
	GiftIDs  []int64 `json:"gift_ids"`
	Level    int64   `json:"level"`
}

// RewardPair 是 `{id=商品键,num=数量}`。
type RewardPair struct {
	ID  string `json:"id"`
	Num int64  `json:"num"`
}

// JackpotRow 是随机奖池的一行。
type JackpotRow struct {
	ID      int64  `json:"id"`
	GoodsID string `json:"goodsId"`
	Number  int64  `json:"number"`
	Prob    int64  `json:"prob"`
}

// CuilianContent 是易金圩市（官方 Godweapon 三表）。
type CuilianContent struct {
	IntegralLimit int64             `json:"integralLimit"`
	Gifts         []CuilianGift     `json:"gifts"`
	Exchanges     []CuilianExchange `json:"exchanges"`
}

// CuilianGift 是一个易金圩市礼包。
type CuilianGift struct {
	ID            int64   `json:"id"`
	Type          string  `json:"type"`
	Name          string  `json:"name"`
	Rewards       [][]any `json:"rewards"`
	OriginalPrice int64   `json:"originalPrice"`
	NeedYuanbao   int64   `json:"needYuanbao"`
	NeedIntegra   int64   `json:"needIntegra"`
	Inventory     int64   `json:"inventory"`
	WhetherSell   int64   `json:"whetherSell"`
}

// CuilianExchange 是材料兑换鎏金叶的一条。
type CuilianExchange struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	GoodsID  string `json:"goodsId"`
	Integral int64  `json:"integral"`
}

// LuckContent 是天缘奇盒（官方 tianyuan 表）。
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

// LuckReward 是奇盒奖池的一行。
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

// DailypayContent 是官方每日充值档位与礼包。
type DailypayContent struct {
	Tiers []DailypayTier          `json:"tiers"`
	Gifts map[string]DailypayGift `json:"gifts"`
	Goods map[string]DailypayGood `json:"goods"`
}

// DailypayTier 是充值金额档。
type DailypayTier struct {
	ID    int64   `json:"id"`
	Money int64   `json:"money"`
	Gifts [][]any `json:"gifts"`
}

// DailypayGift 是福利/幸运礼包。
type DailypayGift struct {
	Name  string  `json:"name"`
	Type  int64   `json:"type"`
	Icon  string  `json:"icon"`
	Goods []int64 `json:"goods"`
}

// DailypayGood 是礼包内的商品条目。
type DailypayGood struct {
	ID     string `json:"id"`
	Num    int64  `json:"num"`
	Weight int64  `json:"weight"`
}

// FistShopContent 是通武积市三张配置表。
type FistShopContent struct {
	Days    map[string]FistDay    `json:"days"`
	Cost    FistCost              `json:"cost"`
	Rewards map[string]FistReward `json:"rewards"`
}

// FistDay 是 `dayConf.lua` 的一天设定。
type FistDay struct {
	ID          int64   `json:"id"`
	Discount    int64   `json:"discount"`
	Probability []int64 `json:"probability"`
	Bonus       []int64 `json:"bonus"`
	Rewards     [][]any `json:"rewards"`
}

// FistCost 是 `costConf.lua` 的元宝消耗设定。
type FistCost struct {
	MinLimit int64   `json:"minlimit"`
	MaxLimit int64   `json:"maxlimit"`
	Multiple int64   `json:"multiple"`
	Rewards  [][]any `json:"rewards"`
	Icon     string  `json:"icon"`
}

// FistReward 是 `rewardConf.lua` 的一档奖励。
type FistReward struct {
	Price   int64  `json:"price"`
	GoodsID string `json:"goodsId"`
}

// CurrencyMeta 是客户端认得的币种显示名。
type CurrencyMeta struct {
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// loadContent 读取全部内嵌 JSON；失败属于构建缺陷。
func loadContent() (*Content, error) {
	c := &Content{}
	loaders := []struct {
		name   string
		decode func([]byte) error
	}{
		{"goods.json", func(raw []byte) error {
			value, err := decodeGoods(raw)
			if err != nil {
				return err
			}
			c.Goods = value
			return nil
		}},
		{"store_goods.json", func(raw []byte) error {
			value, err := decodeStoreGoods(raw)
			if err != nil {
				return err
			}
			c.Store = value
			return nil
		}},
		{"daily_tasks.json", func(raw []byte) error {
			value, err := decodeDailyTasks(raw)
			if err != nil {
				return err
			}
			c.DailyTasks = value
			return nil
		}},
		{"treasury.json", func(raw []byte) error {
			value, err := decodeTreasury(raw)
			if err != nil {
				return err
			}
			c.Treasury = value
			return nil
		}},
		{"duobao.json", func(raw []byte) error {
			value, err := decodeDuobao(raw)
			if err != nil {
				return err
			}
			c.Duobao = value
			return nil
		}},
		{"sutra.json", func(raw []byte) error {
			value, err := decodeSutra(raw)
			if err != nil {
				return err
			}
			c.Sutra = value
			return nil
		}},
		{"sachet.json", func(raw []byte) error {
			value, err := decodeSachet(raw)
			if err != nil {
				return err
			}
			c.Sachet = value
			return nil
		}},
		{"danqing.json", func(raw []byte) error {
			value, err := decodeDanqing(raw)
			if err != nil {
				return err
			}
			c.Danqing = value
			return nil
		}},
		{"training.json", func(raw []byte) error {
			value, err := decodeTraining(raw)
			if err != nil {
				return err
			}
			c.Training = value
			return nil
		}},
		{"toast.json", func(raw []byte) error {
			value, err := decodeToast(raw)
			if err != nil {
				return err
			}
			c.Toast = value
			return nil
		}},
		{"nian.json", func(raw []byte) error {
			value, err := decodeNian(raw)
			if err != nil {
				return err
			}
			c.Nian = value
			return nil
		}},
		{"cuilian.json", func(raw []byte) error {
			value, err := decodeCuilian(raw)
			if err != nil {
				return err
			}
			c.Cuilian = value
			return nil
		}},
		{"luck.json", func(raw []byte) error {
			value, err := decodeLuck(raw)
			if err != nil {
				return err
			}
			c.Luck = value
			return nil
		}},
		{"dailypay.json", func(raw []byte) error {
			value, err := decodeDailypay(raw)
			if err != nil {
				return err
			}
			c.Dailypay = value
			return nil
		}},
		{"dailygift.json", func(raw []byte) error {
			value, err := decodeDailyChest(raw)
			if err != nil {
				return err
			}
			c.DailyChest = value
			return nil
		}},
		{"fistshop.json", func(raw []byte) error {
			value, err := decodeFistShop(raw)
			if err != nil {
				return err
			}
			c.FistShop = value
			return nil
		}},
		{"currencies.json", func(raw []byte) error {
			value, err := decodeCurrencies(raw)
			if err != nil {
				return err
			}
			c.Currencies = value
			return nil
		}},
	}
	for _, loader := range loaders {
		raw, err := assetsFS.ReadFile("assets/" + loader.name)
		if err != nil {
			return nil, fmt.Errorf("activity: reading embedded %s: %w", loader.name, err)
		}
		if err := loader.decode(raw); err != nil {
			return nil, err
		}
	}
	if len(c.Goods) == 0 || len(c.Store) == 0 {
		return nil, fmt.Errorf("activity: embedded goods tables are empty: %w", ErrConfig)
	}
	c.goodsByID = make(map[string]int, len(c.Goods))
	for i, g := range c.Goods {
		c.goodsByID[g.ID] = i
	}
	return c, nil
}

// good 按序号取活动商品（越界绕回）。
func (c *Content) good(idx int) Good {
	if len(c.Goods) == 0 {
		return Good{ID: "100001", ItemID: "mianju1180", Name: "江湖珍宝"}
	}
	return c.Goods[idx%len(c.Goods)]
}

// goodsN 取 n 件活动商品（按下标递增，允许绕回）。
func (c *Content) goodsN(start, n int) []Good {
	out := make([]Good, 0, n)
	for i := range n {
		out = append(out, c.good(start+i))
	}
	return out
}

// storeGood 查发货元数据。
func (c *Content) storeGood(id string) (StoreGood, bool) {
	g, ok := c.Store[id]
	return g, ok
}

// sutraGift 按货架行号（giftId）取藏经阁商品。
func (c *Content) sutraGift(giftID string) (SutraGift, bool) {
	for _, row := range c.Sutra.Gifts {
		if strconv.FormatInt(row.GiftID, 10) == giftID {
			return row, true
		}
	}
	return SutraGift{}, false
}

// sutraGiftByGoods 兼容旧客户端按 goodsId 查货架。
func (c *Content) sutraGiftByGoods(goodsID string) (SutraGift, bool) {
	for _, row := range c.Sutra.Gifts {
		if row.GoodsID == goodsID {
			return row, true
		}
	}
	return SutraGift{}, false
}

// duobaoGift 按 rid 取奖品。
func (c *Content) duobaoGift(rid int64) (DuobaoGift, bool) {
	for _, gift := range c.Duobao.Gifts {
		if gift.RID == rid {
			return gift, true
		}
	}
	return DuobaoGift{}, false
}

// trainingActivity 按 activityId 取历练活动。
func (c *Content) trainingActivity(activityID string) (TrainingActivity, bool) {
	for _, act := range c.Training.Activities {
		if act.ActivityID == activityID {
			return act, true
		}
	}
	return TrainingActivity{}, false
}

// danqingWindow 按 activityId 取丹青阁窗口。
func (c *Content) danqingWindow(activityID string) (DanqingWindow, bool) {
	for _, window := range c.Danqing.Windows {
		if window.ActivityID == activityID {
			return window, true
		}
	}
	return DanqingWindow{}, false
}

// cuilianGift 按 id 取易金圩市礼包。
func (c *Content) cuilianGift(id int64) (CuilianGift, bool) {
	for _, gift := range c.Cuilian.Gifts {
		if gift.ID == id {
			return gift, true
		}
	}
	return CuilianGift{}, false
}

// cuilianExchange 按 id 取兑换项。
func (c *Content) cuilianExchange(id int64) (CuilianExchange, bool) {
	for _, row := range c.Cuilian.Exchanges {
		if row.ID == id {
			return row, true
		}
	}
	return CuilianExchange{}, false
}

// luckConfig 按 activityId 取奇盒配置。
func (c *Content) luckConfig(activityID string) (LuckConfig, bool) {
	for _, cfg := range c.Luck.Configs {
		if cfg.ActivityID == activityID {
			return cfg, true
		}
	}
	return LuckConfig{}, false
}

// currencyMeta 返回客户端币种显示信息。
func (c *Content) currencyMeta(id string) CurrencyMeta {
	if meta, ok := c.Currencies[id]; ok {
		return meta
	}
	return CurrencyMeta{Name: id}
}

// pair 解析 `{goodsId, number}` 形态的配置行。
func pair(raw []any) (string, int64, bool) {
	if len(raw) < 2 {
		return "", 0, false
	}
	id := ""
	switch v := raw[0].(type) {
	case string:
		id = v
	case float64:
		id = strconv.FormatInt(int64(v), 10)
	case int64:
		id = strconv.FormatInt(v, 10)
	}
	if id == "" {
		return "", 0, false
	}
	num := int64(1)
	switch v := raw[1].(type) {
	case float64:
		num = int64(v)
	case int64:
		num = v
	case string:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			num = n
		}
	}
	if num < 1 {
		num = 1
	}
	return id, num, true
}

// number 把 any 数值字段转成 int64。
func number(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		if parsed, err := n.Int64(); err == nil {
			return parsed
		}
		if parsed, err := n.Float64(); err == nil {
			return int64(parsed)
		}
	case string:
		parsed, err := strconv.ParseInt(n, 10, 64)
		if err == nil {
			return parsed
		}
	}
	return 0
}

// ErrConfig 表示内嵌内容缺失或为空。
var ErrConfig = errors.New("activity: content table missing")
