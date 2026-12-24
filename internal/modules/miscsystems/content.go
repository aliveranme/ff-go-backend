package miscsystems

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetFS = modules.ModuleFS("miscsystems")

// Content 是本模块内嵌的官方内容层。
//
// 数据来源（均为客户端官方表 / 官方抓包，见 doc.go）：
//   - store/shoplist.lua            商品键 ↔ itemId / name / icon / itype
//   - others/maskUpgrade.lua       随机制作面具货架（maskId → 商品键）
//   - others/specialSyntheticMask.lua  付费合成面具与 makecondition
//   - activity/specialMaskgift.lua     墨千秋赠礼窗口 / 间隔 / 奖励
//   - roleTitle/officialChenHao.lua    官职称号档位（俸禄美誉）
//   - others/mcmrestrictLevel.lua      散人外门武学解锁条件
//   - skill/breakThroughItems.lua      武学突破续卷名称
//   - npc/npc.lua                      花会随机人物兜底
//   - 官方抓包 get_viewing_hall        观影堂 9 档奖励 + 6 条规则
type Content struct {
	CoolDown          int64             `json:"coolDown"`
	ViewRules         []string          `json:"viewRules"`
	ViewRewards       []ViewReward      `json:"viewRewards"`
	MaskRandomGroups  []MaskGroup       `json:"maskRandomGroups"`
	PaySeries         []PaySeries       `json:"paySeries"`
	MaskGifts         []MaskGift        `json:"maskGifts"`
	GuanzhiTitles     []GuanzhiTitle    `json:"guanzhiTitles"`
	YouxiaLevels      []YouxiaLevel     `json:"youxiaLevels"`
	BreakThroughItems map[string]BTItem `json:"breakThroughItems"`
	NPCs              []NPC             `json:"npcs"`
	Goods             map[string]Good   `json:"goods"`
	ShopGoods         []ShopGood        `json:"shopGoods"`
	Privilege         PrivilegeConfig   `json:"privilege"`
}

// PrivilegeConfig 是 viewingHallactivity.lua 的加送配置。
type PrivilegeConfig struct {
	Threshold  int64  `json:"threshold"`
	Days       int64  `json:"days"`
	ProductKey string `json:"productKey"`
}

// ViewReward 是观影堂一档奖励（官方 get_viewing_hall 的 rewards 元素）。
type ViewReward struct {
	ID             int64  `json:"id"`
	ItemID         string `json:"itemId"`
	Name           string `json:"name"`
	Number         int64  `json:"number"`
	Icon           string `json:"icon"`
	ItemType       int64  `json:"itemType"`
	AwardType      int64  `json:"awardType"`
	MaxTimes       int64  `json:"maxTimes"`
	NeedSecurities int64  `json:"needSecurities"`
}

// MaskGroup 是随机制作面具的一组货架（官方 MaskRandomGroup 的等价物）。
type MaskGroup struct {
	Name string     `json:"name"`
	List []MaskItem `json:"list"`
}

// MaskItem 是货架上一件面具；ID 是 shoplist 的真键，Odds 按官方文本 "x%"。
type MaskItem struct {
	ID   string `json:"id"`
	Odds string `json:"odds"`
}

// PaySeries 是付费合成面具的系列分组。
type PaySeries struct {
	Name string    `json:"name"`
	List []PayMask `json:"list"`
}

// PayMask 是一张付费合成面具。
type PayMask struct {
	ID         int64    `json:"id"`
	GoodsID    string   `json:"goodsId"`
	Conditions [][2]any `json:"conditions"`
}

// MaskGift 是 specialMaskgift.lua 的一档赠礼。
type MaskGift struct {
	ID          int64    `json:"id"`
	GoodsID     string   `json:"goodsId"`
	Rewards     [][2]any `json:"rewards"`
	RewardsDays int64    `json:"rewardsdays"`
	BeginTime   int64    `json:"begintime"`
	FinishTime  int64    `json:"finishtime"`
	Limit       int64    `json:"limit"`
}

// GuanzhiTitle 是 officialChenHao.lua 的一档官职称号。
type GuanzhiTitle struct {
	ID       int64  `json:"id"`
	Type     int64  `json:"type"`
	Integral int64  `json:"integral"`
	Number   int64  `json:"number"`
	Text     string `json:"text"`
}

// YouxiaLevel 是散人外门武学的一档解锁条件。
type YouxiaLevel struct {
	ID              int64    `json:"id"`
	Count           int64    `json:"count"`
	McMrestrict     int64    `json:"mcmrestrict"`
	UnlockCondition [][2]any `json:"unlockcondition"`
}

// BTItem 是武学突破续卷。
type BTItem struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// NPC 是花会随机人物的兜底来源。
type NPC struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Sex  string `json:"sex"`
}

// Good 是 shoplist 的一行。
type Good struct {
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	IType  int64  `json:"itype"`
}

// ShopGood 是活动商店（周年礼券/充值积分）的一件商品。
type ShopGood struct {
	ItemID string `json:"itemId"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	IType  int64  `json:"itype"`
	Price  int64  `json:"price"`
	Slot   int64  `json:"slot"`
}

// LoadContent 解析内嵌内容层并做最小完整性校验。
func LoadContent() (*Content, error) {
	raw, err := assetFS.ReadFile("assets/miscsystems.json")
	if err != nil {
		return nil, fmt.Errorf("miscsystems: reading embedded content: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var content Content
	if err := decoder.Decode(&content); err != nil {
		return nil, fmt.Errorf("miscsystems: decoding embedded content: %w", err)
	}
	if len(content.ViewRewards) == 0 {
		return nil, fmt.Errorf("miscsystems: embedded content has no viewing rewards")
	}
	if content.CoolDown <= 0 {
		content.CoolDown = 60
	}
	return &content, nil
}

// ViewReward 按 id 查观影堂奖励。
func (c *Content) ViewReward(id int64) (ViewReward, bool) {
	for _, reward := range c.ViewRewards {
		if reward.ID == id {
			return reward, true
		}
	}
	return ViewReward{}, false
}

// PayMask 按合成 id 查付费面具。
func (c *Content) PayMask(id int64) (PayMask, bool) {
	for _, series := range c.PaySeries {
		for _, mask := range series.List {
			if mask.ID == id {
				return mask, true
			}
		}
	}
	return PayMask{}, false
}

// PayConditions 返回合成面具的 makecondition 数值对。
func (c *Content) PayConditions(id int64) [][2]int64 {
	mask, ok := c.PayMask(id)
	if !ok {
		return nil
	}
	out := make([][2]int64, 0, len(mask.Conditions))
	for _, pair := range mask.Conditions {
		out = append(out, [2]int64{intOfPair(pair[0]), intOfPair(pair[1])})
	}
	return out
}

// PayMaskInfo 返回客户端 payMaskList 需要的形状（按系列分组）。
func (c *Content) PayMaskInfo(made map[int64]bool) []map[string]any {
	out := make([]map[string]any, 0, len(c.PaySeries))
	for _, series := range c.PaySeries {
		items := make([]map[string]any, 0, len(series.List))
		for _, mask := range series.List {
			state := 0
			if made[mask.ID] {
				state = 1
			}
			items = append(items, map[string]any{"id": mask.ID, "state": state})
		}
		out = append(out, map[string]any{"name": series.Name, "list": items})
	}
	return out
}

// RandomMaskGroups 返回客户端 randomList 需要的形状。
func (c *Content) RandomMaskGroups() []map[string]any {
	out := make([]map[string]any, 0, len(c.MaskRandomGroups))
	for _, group := range c.MaskRandomGroups {
		items := make([]map[string]any, 0, len(group.List))
		for _, item := range group.List {
			items = append(items, map[string]any{"id": item.ID, "odds": item.Odds})
		}
		out = append(out, map[string]any{"name": group.Name, "list": items})
	}
	return out
}

// RandomMaskPool 是随机制作的全部商品键。
func (c *Content) RandomMaskPool() []string {
	var pool []string
	for _, group := range c.MaskRandomGroups {
		for _, item := range group.List {
			if strings.TrimSpace(item.ID) != "" {
				pool = append(pool, item.ID)
			}
		}
	}
	return pool
}

// Gift 按赠礼 id 查配置。
func (c *Content) Gift(id int64) (MaskGift, bool) {
	for _, gift := range c.MaskGifts {
		if gift.ID == id {
			return gift, true
		}
	}
	return MaskGift{}, false
}

// GiftByGoods 按面具 goodsId 查赠礼配置（make_payMask 建档用）。
func (c *Content) GiftByGoods(goodsID string) (MaskGift, bool) {
	for _, gift := range c.MaskGifts {
		if gift.GoodsID == goodsID {
			return gift, true
		}
	}
	return MaskGift{}, false
}

// Good 按 shoplist 商品键查商品。
func (c *Content) Good(goodsID string) (Good, bool) {
	good, ok := c.Goods[strings.TrimSpace(goodsID)]
	return good, ok
}

// GoodByItemID 按 itemId 反查商品（官方 NewGoods 的通路）。
func (c *Content) GoodByItemID(itemID string) (Good, bool) {
	for _, good := range c.Goods {
		if good.ItemID == itemID {
			return good, true
		}
	}
	return Good{}, false
}

// ShopGood 按 itemId 查活动商店商品。
func (c *Content) ShopGood(itemID string) (ShopGood, bool) {
	for _, good := range c.ShopGoods {
		if good.ItemID == itemID {
			return good, true
		}
	}
	return ShopGood{}, false
}

// Title 按官方 Role_Title.lua 的命中规则选择官职称号：
// 同号门槛且政绩不低于门槛，多档命中时取 number 最大的一档。
func (c *Content) Title(guanzhi, zhengji int64) (GuanzhiTitle, bool) {
	var best GuanzhiTitle
	found := false
	for _, title := range c.GuanzhiTitles {
		if title.Type != guanzhi {
			continue
		}
		switch {
		case title.Integral >= 0 && zhengji >= 0 && zhengji >= title.Integral:
		case title.Integral < 0 && zhengji < 0 && zhengji <= title.Integral:
		default:
			continue
		}
		if !found || title.Number > best.Number {
			best = title
			found = true
		}
	}
	return best, found
}

// NextYouxia 返回 current 之后的第一档散人外门武学；没有更多时 found=false。
func (c *Content) NextYouxia(current int64) (YouxiaLevel, bool) {
	levels := append([]YouxiaLevel(nil), c.YouxiaLevels...)
	sort.Slice(levels, func(i, j int) bool { return levels[i].ID < levels[j].ID })
	for _, level := range levels {
		if level.ID > current {
			return level, true
		}
	}
	return YouxiaLevel{}, false
}

// BreakThrough 返回续卷配置；未知 id 原样回显。
func (c *Content) BreakThrough(id string) BTItem {
	if item, ok := c.BreakThroughItems[id]; ok {
		return item
	}
	return BTItem{Name: id}
}
