package festival

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetsFS = modules.ModuleFS("festival")

// goods 是商品目录/商店表里的一行。ID 是商品表键, ItemID 是客户端物品表的真 id。
type goods struct {
	ID     string `json:"id"`
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	Dsc    string `json:"dsc"`
	Icon   string `json:"icon"`
	IType  int    `json:"itype"`
}

// itemPair 是奖励表里的一对 (商品键/物品 id, 数量)。
// 官方配表有两种写法: ["300142", 2] 与 {"id": "300006", "num": 2}。
type itemPair struct {
	ID  string
	Num int64
}

// UnmarshalJSON 同时接受数组与对象两种官方写法。
func (p *itemPair) UnmarshalJSON(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var values []json.RawMessage
		if err := json.Unmarshal(trimmed, &values); err != nil {
			return fmt.Errorf("decoding reward pair: %w", err)
		}
		if len(values) < 2 {
			return fmt.Errorf("decoding reward pair: want two elements, got %d", len(values))
		}
		id, err := decodeID(values[0])
		if err != nil {
			return err
		}
		p.ID = id
		if err := json.Unmarshal(values[1], &p.Num); err != nil {
			return fmt.Errorf("decoding reward amount: %w", err)
		}
		return nil
	}
	var object struct {
		ID  json.RawMessage `json:"id"`
		Num int64           `json:"num"`
	}
	if err := json.Unmarshal(trimmed, &object); err != nil {
		return fmt.Errorf("decoding reward entry: %w", err)
	}
	id, err := decodeID(object.ID)
	if err != nil {
		return err
	}
	p.ID = id
	p.Num = object.Num
	return nil
}

func decodeID(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		return number.String(), nil
	}
	return "", fmt.Errorf("decoding reward id: %s", raw)
}

// rewardEntry 是带类型/名字的奖励行 (醒梦、年兽、铁匠铺、武门试炼的官方写法)。
type rewardEntry struct {
	ID     string `json:"id"`
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	Number int64  `json:"number"`
	Type   int    `json:"type"`
	IType  int    `json:"itype"`
}

// mingshiPool 是官方 MingShiLoginPZ 的一页。
type mingshiPool struct {
	ID          int      `json:"poolid"`
	Name        string   `json:"poolname"`
	Lock        []any    `json:"poollock"`
	LockDesc    string   `json:"lockdesc"`
	DailyReward [][2]int `json:"dailyreward"`
}

type mingshiWindow struct {
	ActivityID string `json:"activityId"`
	PoolList   []int  `json:"poollist"`
	GetType    int    `json:"gettype"`
}

type mingshiConfig struct {
	Windows []mingshiWindow       `json:"windows"`
	Pools   []mingshiPool         `json:"pools"`
	Gifts   map[string][]itemPair `json:"gifts"`
}

type wakingPool struct {
	ID         int    `json:"id"`
	JackpotID  string `json:"jackpotId"`
	Type       int    `json:"type"`
	Name       string `json:"name"`
	PayType    int    `json:"payType"`
	PayNumber  int64  `json:"payNumber"`
	ProductKey string `json:"productKey"`
}

type wakingGift struct {
	ID        int           `json:"id"`
	JackpotID string        `json:"jackpotId"`
	Condition int64         `json:"condition"`
	GiftText  string        `json:"giftText"`
	Text      string        `json:"text"`
	Rewards   []rewardEntry `json:"rewards"`
}

type wakingConfig struct {
	Pools []wakingPool `json:"pools"`
	Gifts []wakingGift `json:"gifts"`
}

type practiceField struct {
	ActivityID string `json:"activityId"`
	JackpotID  string `json:"jackpotId"`
	Type       int    `json:"type"`
	PayText    string `json:"payText"`
	PayType    int    `json:"payType"`
	PayNumber  int64  `json:"payNumber"`
	ProductKey string `json:"productKey"`
}

type practiceGift struct {
	ID              int        `json:"id"`
	SkillID         string     `json:"skillId"`
	JackpotID       string     `json:"jackpotId"`
	JackpotName     string     `json:"jackpotName"`
	Text            string     `json:"text"`
	GiftText        string     `json:"giftText"`
	ConditionNumber []any      `json:"conditionNumber"`
	Rewards         []itemPair `json:"rewards"`
}

type practiceConfig struct {
	Fields []practiceField `json:"fields"`
	Gifts  []practiceGift  `json:"gifts"`
}

type wumenGift struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Number int64  `json:"number"`
	Type   int    `json:"type"`
}

type wumenTask struct {
	ID         string      `json:"id"`
	Text       string      `json:"text"`
	Type       int         `json:"type"`
	GroupID    int         `json:"groupId"`
	GroupName  string      `json:"groupName"`
	Conditions [][]any     `json:"conditions"`
	Gift       []wumenGift `json:"gift"`
	GiftText   string      `json:"giftText"`
}

type mibaoGift struct {
	ID         int        `json:"id"`
	RID        int        `json:"rid"`
	Name       string     `json:"name"`
	Count      int64      `json:"count"`
	Price      string     `json:"price"`
	ProductKey string     `json:"productKey"`
	PayType    int        `json:"payType"`
	LimitType  int        `json:"limitType"`
	Rewards    []itemPair `json:"rewards"`
}

type mibaoWindow struct {
	ActivityID  string  `json:"activityId"`
	ProductList []int   `json:"productList"`
	StartTime   []int64 `json:"startTime"`
	EndTime     []int64 `json:"endTime"`
}

type mibaoConfig struct {
	Windows []mibaoWindow `json:"windows"`
	Gifts   []mibaoGift   `json:"gifts"`
}

type nianTier struct {
	RID        int   `json:"rid"`
	RType      int   `json:"rtype"`
	AwardLimit int64 `json:"award_limit"`
	GiftIDs    []int `json:"gift_ids"`
	Level      int   `json:"level"`
}

type nianConfig struct {
	Tiers   []nianTier            `json:"tiers"`
	Gifts   map[string][]itemPair `json:"gifts"`
	Jackpot []struct {
		GoodsID string `json:"goodsId"`
		ID      int    `json:"id"`
		Number  int64  `json:"number"`
		Prob    int    `json:"prob"`
	} `json:"jackpot"`
}

type smithyTier struct {
	ID        int           `json:"id"`
	Text      string        `json:"text"`
	Condition int64         `json:"condition"`
	Rewards   []rewardEntry `json:"rewards"`
}

type ybTier struct {
	ID      int        `json:"id"`
	Consume int64      `json:"consume"`
	Rewards []itemPair `json:"rewards"`
}

type caishenTier struct {
	ID        int   `json:"id"`
	IDType    int   `json:"idType"`
	NeedMoney int64 `json:"needMoney"`
	GiftIDs   []int `json:"gift_ids"`
}

type caishenConfig struct {
	Tiers []caishenTier         `json:"tiers"`
	Gifts map[string][]itemPair `json:"gifts"`
}

type configData struct {
	Mingshi     mingshiConfig  `json:"mingshi"`
	Waking      wakingConfig   `json:"waking"`
	Practice    practiceConfig `json:"practice"`
	Wumen       []wumenTask    `json:"wumen"`
	Mibao       mibaoConfig    `json:"mibao"`
	Nian        nianConfig     `json:"nian"`
	Smithy      []smithyTier   `json:"smithy"`
	YBConsume   []ybTier       `json:"ybconsume"`
	Caishenbang caishenConfig  `json:"caishenbang"`
}

// activityEntry 是官方 activity_list 的一行 (春节活动面板)。
// sort 在官方快照里同时出现字符串与数字两种写法, 原样透传。
type activityEntry struct {
	ID         int             `json:"id"`
	ActivityID string          `json:"activity_id"`
	Name       string          `json:"name"`
	Desc       string          `json:"desc"`
	Gift       string          `json:"gift"`
	Start      string          `json:"start"`
	End        string          `json:"end"`
	Status     int64           `json:"status"`
	IsOpen     int64           `json:"is_open"`
	IsShow     int64           `json:"is_show"`
	DetailDesc []string        `json:"detail_desc"`
	RuleDesc   []string        `json:"rule_desc"`
	Sort       json.RawMessage `json:"sort"`
	CreateTime string          `json:"create_time"`
	UpdateTime string          `json:"update_time"`
}

type goodsData struct {
	Store   map[string]goods `json:"store"`
	Catalog []goods          `json:"catalog"`
}

type luckyRow struct {
	ID     any    `json:"id"`
	Name   string `json:"name"`
	ItemID string `json:"itemid"`
	Coin   int64  `json:"coin"`
	Num    int64  `json:"num"`
	Limit  int64  `json:"limit"`
}

type luaData struct {
	Goodluck []luckyRow `json:"goodluck"`
	Menpai   []struct {
		Name   string `json:"name"`
		NoName string `json:"noname"`
	} `json:"menpai"`
	Boats []struct {
		Far int64 `json:"far"`
	} `json:"boats"`
	Weeks []struct {
		Key            string `json:"key"`
		ID             any    `json:"id"`
		LaunchID       any    `json:"launchId"`
		StartValidTime string `json:"startValidTime"`
		EndValidTime   string `json:"endValidTime"`
	} `json:"weeks"`
	WeekNames map[string]string `json:"weekNames"`
}

// Content 是内嵌的活动配表、商品目录与客户端 Lua 快照。
type Content struct {
	config     configData
	goods      goodsData
	lua        luaData
	activities []activityEntry

	storeByKey  map[string]goods
	catalogByID map[string]goods
}

func loadContent() (*Content, error) {
	raw, err := assetsFS.ReadFile("assets/config.json")
	if err != nil {
		return nil, fmt.Errorf("festival: reading embedded config: %w", err)
	}
	config, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	raw, err = assetsFS.ReadFile("assets/goods.json")
	if err != nil {
		return nil, fmt.Errorf("festival: reading embedded goods: %w", err)
	}
	catalog, err := decodeGoods(raw)
	if err != nil {
		return nil, err
	}
	raw, err = assetsFS.ReadFile("assets/lua.json")
	if err != nil {
		return nil, fmt.Errorf("festival: reading embedded lua snapshot: %w", err)
	}
	snapshot, err := decodeLua(raw)
	if err != nil {
		return nil, err
	}
	raw, err = assetsFS.ReadFile("assets/activities.json")
	if err != nil {
		return nil, fmt.Errorf("festival: reading embedded activities: %w", err)
	}
	activities, err := decodeActivities(raw)
	if err != nil {
		return nil, err
	}
	content := &Content{config: config, goods: catalog, lua: snapshot, activities: activities}
	content.storeByKey = make(map[string]goods, len(catalog.Store))
	for key, entry := range catalog.Store {
		// 快照里 store 行只存 itemId/name/icon/itype; 商品表键就是它的 id。
		entry.ID = key
		content.storeByKey[key] = entry
	}
	content.catalogByID = make(map[string]goods, len(catalog.Catalog))
	for _, entry := range catalog.Catalog {
		if _, ok := content.catalogByID[entry.ItemID]; !ok {
			content.catalogByID[entry.ItemID] = entry
		}
	}
	return content, nil
}

// storeGoods 按商品表键 (store/shoplist.lua) 查一行; 查不到即"未知商品"。
func (c *Content) storeGoods(key string) (goods, bool) {
	entry, ok := c.storeByKey[strings.TrimSpace(key)]
	return entry, ok
}

// catalogGoods 是 _g(i) 的等价实现: 按目录顺序循环取值。
func (c *Content) catalogGoods(index int) goods {
	size := len(c.goods.Catalog)
	if size == 0 {
		return goods{}
	}
	if index < 0 {
		index = ((index % size) + size) % size
	}
	return c.goods.Catalog[index%size]
}

// catalogGoodsN 是 _gn(start, n) 的等价实现。
func (c *Content) catalogGoodsN(start, n int) []goods {
	out := make([]goods, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, c.catalogGoods(start+i))
	}
	return out
}

// catalogByItemID 按真物品 id 在活动商品目录里查。
func (c *Content) catalogByItemID(itemID string) (goods, bool) {
	entry, ok := c.catalogByID[strings.TrimSpace(itemID)]
	return entry, ok
}

// mingshiPoolByID 查官方登录页。
func (c *Content) mingshiPoolByID(id int) (mingshiPool, bool) {
	for _, pool := range c.config.Mingshi.Pools {
		if pool.ID == id {
			return pool, true
		}
	}
	return mingshiPool{}, false
}

// mingshiWindow 查活动窗口。
func (c *Content) mingshiWindow(activityID string) (mingshiWindow, bool) {
	for _, window := range c.config.Mingshi.Windows {
		if window.ActivityID == activityID {
			return window, true
		}
	}
	return mingshiWindow{}, false
}

func (c *Content) wakingPool(jackpotID string) (wakingPool, bool) {
	for _, pool := range c.config.Waking.Pools {
		if pool.JackpotID == jackpotID {
			return pool, true
		}
	}
	return wakingPool{}, false
}

func (c *Content) wakingPaidPool() (wakingPool, bool) {
	for _, pool := range c.config.Waking.Pools {
		if pool.Type == 2 {
			return pool, true
		}
	}
	return wakingPool{}, false
}

func (c *Content) wakingGift(rid int) (wakingGift, bool) {
	for _, gift := range c.config.Waking.Gifts {
		if gift.ID == rid {
			return gift, true
		}
	}
	return wakingGift{}, false
}

func (c *Content) practiceGifts(skillID string) []practiceGift {
	out := make([]practiceGift, 0, len(c.config.Practice.Gifts))
	for _, gift := range c.config.Practice.Gifts {
		if gift.SkillID == skillID {
			out = append(out, gift)
		}
	}
	return out
}

func (c *Content) practiceField(skillID string) (practiceField, bool) {
	for _, field := range c.config.Practice.Fields {
		if field.ActivityID == skillID && field.Type == 2 {
			return field, true
		}
	}
	return practiceField{}, false
}

func (c *Content) wumenTask(id string) (wumenTask, bool) {
	for _, task := range c.config.Wumen {
		if task.ID == id {
			return task, true
		}
	}
	return wumenTask{}, false
}

func (c *Content) mibaoWindow(activityID string) (mibaoWindow, bool) {
	for _, window := range c.config.Mibao.Windows {
		if window.ActivityID == activityID {
			return window, true
		}
	}
	return mibaoWindow{}, false
}

func (c *Content) mibaoGifts(window mibaoWindow) []mibaoGift {
	wanted := make(map[int]struct{}, len(window.ProductList))
	for _, id := range window.ProductList {
		wanted[id] = struct{}{}
	}
	out := make([]mibaoGift, 0, len(wanted))
	for _, gift := range c.config.Mibao.Gifts {
		if _, ok := wanted[gift.ID]; ok {
			out = append(out, gift)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (c *Content) mibaoGift(rid int, window mibaoWindow) (mibaoGift, bool) {
	for _, gift := range c.mibaoGifts(window) {
		if gift.RID == rid {
			return gift, true
		}
	}
	return mibaoGift{}, false
}

func (c *Content) nianTier(rid int) (nianTier, bool) {
	for _, tier := range c.config.Nian.Tiers {
		if tier.RID == rid {
			return tier, true
		}
	}
	return nianTier{}, false
}

func (c *Content) nianGifts(giftID int) []itemPair {
	return c.config.Nian.Gifts[strconv.Itoa(giftID)]
}

func (c *Content) smithyTier(rid int) (smithyTier, bool) {
	for _, tier := range c.config.Smithy {
		if tier.ID == rid {
			return tier, true
		}
	}
	return smithyTier{}, false
}

func (c *Content) ybTier(rid int) (ybTier, bool) {
	for _, tier := range c.config.YBConsume {
		if tier.ID == rid {
			return tier, true
		}
	}
	return ybTier{}, false
}

func (c *Content) caishenTier(rid int) (caishenTier, bool) {
	for _, tier := range c.config.Caishenbang.Tiers {
		if tier.ID == rid {
			return tier, true
		}
	}
	return caishenTier{}, false
}

func (c *Content) caishenGifts(giftID string) []itemPair {
	return c.config.Caishenbang.Gifts[giftID]
}

// weekActivityDisplayFallback covers current weekactivity.lua schedule ids
// that are not present in the official title mapping (ActivityCalendarUtils).
// Official calendar names come from the server-side tbl_activity_calendar /
// activity_calendar option; static baseline has no table rows, so keep these
// display-only fallbacks separate from the title/reward mapping.
var weekActivityDisplayFallback = map[string]string{
	"weekgszx": "斗酒将行",
	"weekmjtx": "秀字藏客",
	"weekwjhl": "以武会侠",
}

// calendarName returns a client-facing calendar activity name without mixing
// it into the title mapping. Official PHP reads tbl_activity_calendar; the
// static snapshot uses title aliases plus explicit schedule-id fallbacks.
// calendarName returns the client-facing calendar activity name. Official PHP
// reads tbl_activity_calendar/activity_calendar, which is absent from the
// static baseline: seven scheduled ids still borrow the title mapping as a
// fallback, while the three historical schedule ids keep explicit display
// fallbacks. None of these seven names are official operational calendar names.
func (c *Content) calendarName(id string) string {
	if name, ok := weekActivityDisplayFallback[id]; ok && name != "" {
		return name
	}
	if name, ok := c.lua.WeekNames[id]; ok && name != "" {
		return name
	}
	return id
}

// luckyGoods 把好运来表的一行变成面板条目。
func (c *Content) luckyGoods() map[string]any {
	out := make(map[string]any, len(c.lua.Goodluck))
	for i, row := range c.lua.Goodluck {
		entry := goods{ItemID: row.ItemID, Name: row.Name}
		if found, ok := c.catalogByItemID(row.ItemID); ok {
			entry = found
		}
		if entry.Name == "" {
			entry.Name = row.ItemID
		}
		icon := entry.Icon
		if icon == "" {
			icon = "Image/UI/StoreUI/itembg01.png"
		}
		id := row.ID
		if id == nil || id == "" {
			id = i + 1
		}
		out[strconv.Itoa(i+1)] = map[string]any{
			"id": id, "name": entry.Name, "need": row.Coin, "icon": icon,
			"itemId": row.ItemID, "num": row.Num, "limit": row.Limit,
		}
	}
	return out
}

// luaCount 返回内嵌 lua 快照的门派数。
func (c *Content) menpai() []struct {
	Name   string `json:"name"`
	NoName string `json:"noname"`
} {
	return c.lua.Menpai
}
