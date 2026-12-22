package miscextra

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed assets/*.json
var assetsFS embed.FS

// 配表来源 (全部是官方生产配置, 不编数值):
//
//	assets/families.json        client_fz/res/script/family/family.lua["familys"] (30 门派)
//	assets/barter.json          res/family/barterShelfConfig.json + barterCommodityConfig.json
//	assets/yashi_gifts.json     res/activity/Monthlycardysgift.json["Sheet1"] (643 条)
//	assets/recharge.json        res/activity/DailyPay{Config,Gift,Goods}.json["Sheet1"]
//	assets/challenge_tasks.json res/activity/challengetask{HD,PZ,TJ}.json["Sheet1"]
//	assets/goods_map.json       client_fz/res/script/store/shoplist.lua (goods key → itemId)
//	assets/boards.json          RankingUI:getTestData 的示例结构 + skill/kongfuDesc.lua 评价表
//
// boards.json 的 seedRows 是**稳定种子** (不是从真实用户表读): 官方排行榜在服务端
// Redis/DB, 本仓库没有那套 admin 表; 角色自己的那一行始终按角色档实时计算。

// family 是门派表的一行。
type family struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// yashiGood 是雅士福利 (Monthlycardysgift) 的一种残页。
type yashiGood struct {
	ID      int64  `json:"id"`
	GoodsID string `json:"goodsId"`
	Cost    int64  `json:"cost"`
}

// rechargeTier 是一档累充福利。
type rechargeTier struct {
	ID        int64    `json:"id"`
	NeedMoney int64    `json:"needMoney"`
	Gift      [][2]any `json:"gift"`
}

// rechargeGift 是 DailyPayGift 的一个礼包。
type rechargeGift struct {
	GiftID   int64   `json:"giftId"`
	GiftName string  `json:"giftName"`
	GiftIcon string  `json:"giftIcon"`
	GiftType int64   `json:"giftType"`
	RidList  []int64 `json:"ridList"`
}

// rechargeGoods 是 DailyPayGoods 的一条奖励内容。
type rechargeGoods struct {
	GoodsID string `json:"goodsId"`
	Num     int64  `json:"num"`
	Weight  int64  `json:"weight"`
}

// challengeActivity 是 challengetaskHD.json 的一个活动窗口。
type challengeActivity struct {
	ID       int64   `json:"id"`
	ActID    string  `json:"actId"`
	Start    []int64 `json:"start"`
	End      []int64 `json:"end"`
	TaskList []int64 `json:"taskList"`
}

// challengeTask 是 challengetaskPZ.json 的一条任务。
type challengeTask struct {
	ID        int64    `json:"id"`
	Title     string   `json:"title"`
	Desc      string   `json:"desc"`
	Rewards   [][2]any `json:"rewards"`
	Condition []any    `json:"condition"`
}

// challengeCondition 是 challengetaskTJ.json 的一条通关条件。
type challengeCondition struct {
	ID    int64    `json:"id"`
	Text  string   `json:"text"`
	FBID  []string `json:"fbid"`
	Times int64    `json:"times"`
}

// shelf 是一档师门易物堂货架。
type shelf struct {
	ID            string  `json:"id"`
	PurchaseCount int64   `json:"purchaseCount"`
	ShopList      []int64 `json:"shopList"`
}

// commodity 是易物堂的一件可兑换商品。
type commodity struct {
	Commodity       int64   `json:"commodity"`
	TitleText       string  `json:"titleText"`
	ContentText     string  `json:"contentText"`
	UnlockText      string  `json:"unlockText"`
	UnlockCondition [][]any `json:"unlockCondition"`
	ConsList        [][]any `json:"consList"`
	GetList         [][]any `json:"getList"`
}

// goodsRef 是商店商品键到客户端物品 id 的映射。
type goodsRef struct {
	ItemID string `json:"itemId"`
	IType  int64  `json:"itype"`
	Name   string `json:"name"`
}

// seedRow 是排行榜的一条稳定种子行。
type seedRow struct {
	UserID        int64   `json:"userid"`
	Name          string  `json:"name"`
	Sex           string  `json:"sex"`
	Looks         int64   `json:"looks"`
	Lv            int64   `json:"lv"`
	FamilyID      string  `json:"familyId"`
	Menpai        string  `json:"menpai"`
	RealMenpai    string  `json:"real_menpai"`
	Kongfu        float64 `json:"kongfu"`
	Money         int64   `json:"money"`
	Yueli         int64   `json:"yueli"`
	InheritCount  int64   `json:"inheritCount"`
	BookPoint     int64   `json:"book_point"`
	CollectScore  int64   `json:"collectScore"`
	WeaponScore   int64   `json:"weaponScore"`
	ArmorScore    int64   `json:"armorScore"`
	ShenBingItems int64   `json:"shenBingItemsNum"`
	TitleID       int64   `json:"title_id"`
	TitleType     int64   `json:"title_type"`
}

// descTier 是排行榜评价的一档: 达到 Score 即显示 Text (取最高档)。
type descTier struct {
	Score int64  `json:"score"`
	Text  string `json:"text"`
}

// Content 是本模块的只读配表快照。
type Content struct {
	families       map[string]*family
	familyNames    map[string]string
	familyIDs      []string
	yashiGoods     map[int64]*yashiGood
	yashiOrder     []int64
	shelves        map[string]*shelf
	shelfIDs       []string
	commodities    map[int64]*commodity
	rechargeGifts  []*rechargeGift
	rechargeGiftID map[int64]*rechargeGift
	rechargeGoods  map[string]*rechargeGoods
	rechargeTiers  []*rechargeTier
	activities     map[string]*challengeActivity
	activityIDs    []string
	tasks          map[int64]*challengeTask
	conditions     map[int64]*challengeCondition
	goods          map[string]*goodsRef
	seedRows       []seedRow
	kongfuDesc     []descTier
	moneyDesc      []descTier
	yueliDesc      []descTier
}

// loadContent 读取并校验全部配表。
func loadContent() (*Content, error) {
	c := &Content{
		families:       map[string]*family{},
		familyNames:    map[string]string{},
		yashiGoods:     map[int64]*yashiGood{},
		shelves:        map[string]*shelf{},
		commodities:    map[int64]*commodity{},
		rechargeGiftID: map[int64]*rechargeGift{},
		rechargeGoods:  map[string]*rechargeGoods{},
		activities:     map[string]*challengeActivity{},
		tasks:          map[int64]*challengeTask{},
		conditions:     map[int64]*challengeCondition{},
		goods:          map[string]*goodsRef{},
	}
	var families struct {
		Families []*family `json:"families"`
	}
	if err := readAsset("families.json", &families); err != nil {
		return nil, err
	}
	for _, row := range families.Families {
		if row == nil || row.ID == "" || row.Name == "" {
			continue
		}
		c.families[row.ID] = row
		c.familyNames[row.ID] = row.Name
		c.familyIDs = append(c.familyIDs, row.ID)
	}
	sort.Strings(c.familyIDs)

	var barter struct {
		Shelves     []*shelf     `json:"shelves"`
		Commodities []*commodity `json:"commodities"`
	}
	if err := readAsset("barter.json", &barter); err != nil {
		return nil, err
	}
	for _, row := range barter.Shelves {
		if row == nil || row.ID == "" || row.PurchaseCount <= 0 {
			continue
		}
		c.shelves[row.ID] = row
		c.shelfIDs = append(c.shelfIDs, row.ID)
	}
	sort.Slice(c.shelfIDs, func(i, j int) bool { return atoi(c.shelfIDs[i]) < atoi(c.shelfIDs[j]) })
	for _, row := range barter.Commodities {
		if row == nil || row.Commodity <= 0 {
			continue
		}
		c.commodities[row.Commodity] = row
	}

	var gifts struct {
		Gifts []*yashiGood `json:"gifts"`
	}
	if err := readAsset("yashi_gifts.json", &gifts); err != nil {
		return nil, err
	}
	for _, good := range gifts.Gifts {
		if good == nil || good.ID <= 0 || good.GoodsID == "" || good.Cost <= 0 {
			continue
		}
		c.yashiGoods[good.ID] = good
		c.yashiOrder = append(c.yashiOrder, good.ID)
	}
	sort.Slice(c.yashiOrder, func(i, j int) bool { return c.yashiOrder[i] < c.yashiOrder[j] })

	var recharge struct {
		GiftList  []*rechargeGift           `json:"giftList"`
		GoodsList map[string]*rechargeGoods `json:"goodsList"`
		Tiers     []*rechargeTier           `json:"tiers"`
	}
	if err := readAsset("recharge.json", &recharge); err != nil {
		return nil, err
	}
	for _, gift := range recharge.GiftList {
		if gift == nil || gift.GiftID <= 0 {
			continue
		}
		c.rechargeGifts = append(c.rechargeGifts, gift)
		c.rechargeGiftID[gift.GiftID] = gift
	}
	for key, row := range recharge.GoodsList {
		if row == nil || row.GoodsID == "" || row.Num <= 0 {
			continue
		}
		c.rechargeGoods[key] = row
	}
	for _, tier := range recharge.Tiers {
		if tier == nil || tier.ID <= 0 || tier.NeedMoney <= 0 {
			continue
		}
		c.rechargeTiers = append(c.rechargeTiers, tier)
	}
	sort.Slice(c.rechargeTiers, func(i, j int) bool { return c.rechargeTiers[i].ID < c.rechargeTiers[j].ID })

	var challenge struct {
		Activities []*challengeActivity  `json:"activities"`
		Tasks      []*challengeTask      `json:"tasks"`
		Conditions []*challengeCondition `json:"conditions"`
	}
	if err := readAsset("challenge_tasks.json", &challenge); err != nil {
		return nil, err
	}
	for _, row := range challenge.Activities {
		if row == nil || row.ActID == "" || len(row.Start) != 6 || len(row.End) != 6 {
			continue
		}
		c.activities[row.ActID] = row
		c.activityIDs = append(c.activityIDs, row.ActID)
	}
	sort.Strings(c.activityIDs)
	for _, row := range challenge.Tasks {
		if row == nil || row.ID <= 0 {
			continue
		}
		c.tasks[row.ID] = row
	}
	for _, row := range challenge.Conditions {
		if row == nil || row.ID <= 0 {
			continue
		}
		c.conditions[row.ID] = row
	}

	var goods struct {
		Goods map[string]*goodsRef `json:"goods"`
	}
	if err := readAsset("goods_map.json", &goods); err != nil {
		return nil, err
	}
	for key, row := range goods.Goods {
		if row == nil || row.ItemID == "" {
			continue
		}
		c.goods[key] = row
	}

	var boards struct {
		SeedRows   []seedRow  `json:"seedRows"`
		KongfuDesc []descTier `json:"kongfuDesc"`
		MoneyDesc  []descTier `json:"moneyDesc"`
		YueliDesc  []descTier `json:"yueliDesc"`
	}
	if err := readAsset("boards.json", &boards); err != nil {
		return nil, err
	}
	c.seedRows = boards.SeedRows
	c.kongfuDesc = boards.KongfuDesc
	c.moneyDesc = boards.MoneyDesc
	c.yueliDesc = boards.YueliDesc

	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Content) validate() error {
	switch {
	case c == nil:
		return fmt.Errorf("miscextra: empty content: %w", ErrConfig)
	case len(c.families) == 0:
		return fmt.Errorf("miscextra: empty families: %w", ErrConfig)
	case len(c.shelves) == 0 || len(c.commodities) == 0:
		return fmt.Errorf("miscextra: empty barter tables: %w", ErrConfig)
	case len(c.yashiGoods) == 0:
		return fmt.Errorf("miscextra: empty yashi gift table: %w", ErrConfig)
	case len(c.rechargeTiers) == 0 || len(c.rechargeGifts) == 0 || len(c.rechargeGoods) == 0:
		return fmt.Errorf("miscextra: empty recharge tables: %w", ErrConfig)
	case len(c.activities) == 0 || len(c.tasks) == 0 || len(c.conditions) == 0:
		return fmt.Errorf("miscextra: empty challenge task tables: %w", ErrConfig)
	case len(c.seedRows) == 0:
		return fmt.Errorf("miscextra: empty board seed: %w", ErrConfig)
	case len(c.kongfuDesc) == 0 || len(c.moneyDesc) == 0 || len(c.yueliDesc) == 0:
		return fmt.Errorf("miscextra: empty board rating tables: %w", ErrConfig)
	}
	return nil
}

// readAsset 解码内嵌配表; 数字保留 json.Number 精度。
func readAsset(name string, dst any) error {
	raw, err := assetsFS.ReadFile("assets/" + name)
	if err != nil {
		return fmt.Errorf("miscextra: reading %s: %w", name, ErrConfig)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("miscextra: decoding %s: %w", name, ErrConfig)
	}
	return nil
}

// familyName 把门派 id 归一成中文名 (family.lua 的 familys)。
func (c *Content) familyName(id string) string {
	if name, ok := c.familyNames[id]; ok {
		return name
	}
	return ""
}

// itemID 把商店商品键映射成客户端物品 id; 未登记时返回空, 由调用方按
// 官方 "商品不存在" 失败, 绝不拿一个客户端不认识的键假装发放成功。
func (c *Content) itemID(goodsID string) string {
	if row, ok := c.goods[goodsID]; ok {
		return row.ItemID
	}
	return ""
}

// goodsName 返回商品中文名 (读不到回空).
func (c *Content) goodsName(goodsID string) string {
	if row, ok := c.goods[goodsID]; ok {
		return row.Name
	}
	return ""
}

// shelfForLevel 按易物堂建筑等级取货架; level 从 1 开始, 超过最高档取最高档。
func (c *Content) shelfForLevel(level int64) *shelf {
	if level < 1 {
		level = 1
	}
	index := int(level - 1)
	if index >= len(c.shelfIDs) {
		index = len(c.shelfIDs) - 1
	}
	return c.shelves[c.shelfIDs[index]]
}

// challengeOpen 判断活动窗口是否包含 now (本地时区)。
func (a *challengeActivity) challengeOpen(now time.Time) bool {
	start := timeFromParts(a.Start, now.Location())
	end := timeFromParts(a.End, now.Location())
	return !now.Before(start) && !now.After(end)
}

func timeFromParts(parts []int64, location *time.Location) time.Time {
	if len(parts) < 6 {
		return time.Time{}
	}
	return time.Date(int(parts[0]), time.Month(parts[1]), int(parts[2]), int(parts[3]), int(parts[4]), int(parts[5]), 0, location)
}

// atoi 是宽松的正整数解析 (配表字段 id 用字符串保存)。
func atoi(text string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return 1 << 62
	}
	return n
}
