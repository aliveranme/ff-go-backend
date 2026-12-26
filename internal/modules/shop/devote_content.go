package shop

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

// DevoteItem 是师门界面商人（SalesLayer，官方 Devote.class.php）的一件残本。
//
// 来源：官方 book/bookSkills.lua 的 activeZhao/pageName 与 skills.belong、
// skill/skill.lua.familyList、family/family.lua 和 map/mapItemAttr/Items.lua。
// 与官方 tbl_goods(itype=5) + shuye_config 同口径：只卖秘籍残页，按门派过滤，
// 强度 1..4 对应残页价格 500/750/1000/1500。
type DevoteItem struct {
	ItemID   string   `json:"itemId"`
	Name     string   `json:"name"`
	Dsc      string   `json:"dsc"`
	Icon     string   `json:"icon"`
	Price    int64    `json:"price"`
	Sale     int64    `json:"sale"`
	Unit     string   `json:"unit"`
	Families []string `json:"families"`
	Strong   int64    `json:"strong"`
}

type devoteAsset struct {
	Items map[string]DevoteItem `json:"items"`
}

// loadDevoteAssets 读取官方师门界面商人残本池，并把残页并入商品目录供 Item() 查询。
func (c *Content) loadDevoteAssets() error {
	raw, err := modules.ModuleFS("shop").ReadFile("assets/devote_items.json")
	if err != nil {
		return fmt.Errorf("shop: read devote_items.json: %w", err)
	}
	if _, err := contentmeta.DecodeTableShopDevoteItems(raw); err != nil {
		return err
	}
	var asset devoteAsset
	if err := json.Unmarshal(raw, &asset); err != nil {
		return fmt.Errorf("shop: decode devote_items.json: %w", err)
	}
	if len(asset.Items) == 0 {
		return fmt.Errorf("shop: devote_items.json is empty")
	}
	c.devoteItems = make(map[string]DevoteItem, len(asset.Items))
	for id, item := range asset.Items {
		id = strings.TrimSpace(id)
		if id == "" || item.ItemID == "" {
			continue
		}
		if item.Sale <= 0 {
			item.Sale = maxInt64(1, item.Price/2)
		}
		if item.Unit == "" {
			item.Unit = "gongxiandian"
		}
		c.devoteItems[id] = item
		if _, ok := c.catalog[item.ItemID]; !ok {
			c.catalog[item.ItemID] = CatalogItem{
				ItemID:    item.ItemID,
				Name:      item.Name,
				Dsc:       item.Dsc,
				Icon:      item.Icon,
				Price:     item.Price,
				Unit:      item.Unit,
				PriceUnit: item.Unit,
				Tags:      []string{tagDevote},
			}
			c.byTag[tagDevote] = append(c.byTag[tagDevote], item.ItemID)
		}
	}
	sort.Strings(c.byTag[tagDevote])
	return nil
}

// DevoteItem 按 itemId 或官方 page key 查一件师门界面商人残本。
func (c *Content) DevoteItem(id string) (DevoteItem, bool) {
	if c == nil {
		return DevoteItem{}, false
	}
	id = strings.TrimSpace(id)
	if item, ok := c.devoteItems[id]; ok {
		return item, true
	}
	for _, item := range c.devoteItems {
		if item.ItemID == id {
			return item, true
		}
	}
	return DevoteItem{}, false
}

// DevotePool 返回某个师门界面商人的官方残本池：
// type=2（江湖/归隐）固定 youxia；type=1 按当前门派，unknown 回退全量池避免空货架。
func (c *Content) DevotePool(typ, menpai string) []string {
	if c == nil {
		return nil
	}
	typ = strings.TrimSpace(typ)
	menpai = strings.TrimSpace(menpai)
	if typ == "2" || menpai == "seclusion" || menpai == "" {
		menpai = "youxia"
	}
	if typ == "" || typ == "1" {
		if menpai == "seclusion" || menpai == "" {
			menpai = "youxia"
		}
	}
	all := make([]string, 0, len(c.devoteItems))
	for id := range c.devoteItems {
		all = append(all, id)
	}
	sort.Strings(all)
	pool := make([]string, 0, 32)
	for _, id := range all {
		item := c.devoteItems[id]
		for _, family := range item.Families {
			if family == menpai {
				pool = append(pool, id)
				break
			}
		}
	}
	if len(pool) == 0 {
		return all
	}
	return pool
}
