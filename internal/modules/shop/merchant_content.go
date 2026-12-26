package shop

import (
	"encoding/json"
	"errors"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

// MerchantConfig 是官方 store/storeConfig.lua 的一个新式商人配置。
type MerchantConfig struct {
	ID              string     `json:"id"`
	Location        []string   `json:"location"`
	ShelfGroups     [][]string `json:"shelf_groups"`
	DisplayCurrency []string   `json:"display_currency"`
	Sell            int64      `json:"sell"`
	BagType         string     `json:"bag_type"`
	Shownums        int64      `json:"shownums"`
	InventoryReset  []int64    `json:"inventory_reset"`
	ShelfRotation   []int64    `json:"shelf_rotation"`
	RefreshType     []any      `json:"refresh_type"`
	RefreshTime     []int64    `json:"refresh_time"`
	RefreshRecall   int64      `json:"refresh_recall"`
	MerchantType    string     `json:"merchant_type"`
}

// MerchantShelfRow 是官方 goodsShelfConfig 的一行 (按货架组存放)。
type MerchantShelfRow struct {
	StoreID    string `json:"store_id"`
	GoodsID    string `json:"goods_id"`
	Currency   string `json:"currency"`
	Price      int64  `json:"price"`
	Quantity   int64  `json:"quantity"`
	Stock      int64  `json:"stock"`
	Weight     int64  `json:"weight"`
	Reset      int64  `json:"reset"`
	Recall     int64  `json:"recall"`
	LimitType  int64  `json:"limit_type"`
	LimitCount int64  `json:"limit_count"`
}

// MerchantGoods 是官方 shoplist 的商品资料 (按数字 goodsID 索引)。
type MerchantGoods struct {
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	IType  int64  `json:"itype"`
	Dsc    string `json:"dsc"`
}

// PrestigeItem 是官方 family/goodsShelfConfig goodsshelf=0 中本门四档残页之一。
type PrestigeItem struct {
	ShelfID       string `json:"shelf_id"`
	GoodsID       string `json:"goods_id"`
	ItemID        string `json:"itemId"`
	Name          string `json:"name"`
	Icon          string `json:"icon"`
	IType         int64  `json:"itype"`
	Dsc           string `json:"dsc"`
	Price         int64  `json:"price"`
	Stock         int64  `json:"stock"`
	Quantity      int64  `json:"quantity"`
	Threshold     int64  `json:"threshold"`
	ThresholdText string `json:"thresholdText"`
}

// PrestigeFamily 是一个门派的声望商人货架。
type PrestigeFamily struct {
	NPCID string         `json:"npc_id"`
	Items []PrestigeItem `json:"items"`
}

func (c *Content) loadMerchantAssets() error {
	raw, err := readShopAsset("merchant_config.json")
	if err != nil {
		return err
	}
	if _, err := contentmeta.DecodeTableShopMerchantConfig(raw); err != nil {
		return err
	}
	var configs struct {
		Merchants map[string]MerchantConfig `json:"merchants"`
	}
	if err := json.Unmarshal(raw, &configs); err != nil {
		return fmt.Errorf("shop: decoding merchant_config.json: %w", err)
	}
	if len(configs.Merchants) == 0 {
		return errors.New("shop: embedded merchant config is empty")
	}
	c.merchantConfigs = configs.Merchants

	raw, err = readShopAsset("merchant_shelves.json")
	if err != nil {
		return err
	}
	if _, err := contentmeta.DecodeTableShopMerchantShelves(raw); err != nil {
		return err
	}
	var shelves struct {
		Shelves map[string][]MerchantShelfRow `json:"shelves"`
	}
	if err := json.Unmarshal(raw, &shelves); err != nil {
		return fmt.Errorf("shop: decoding merchant_shelves.json: %w", err)
	}
	if len(shelves.Shelves) == 0 {
		return errors.New("shop: embedded merchant shelves are empty")
	}
	c.merchantShelves = shelves.Shelves

	raw, err = readShopAsset("merchant_goods.json")
	if err != nil {
		return err
	}
	if _, err := contentmeta.DecodeTableShopMerchantGoods(raw); err != nil {
		return err
	}
	var goods struct {
		Goods map[string]MerchantGoods `json:"goods"`
	}
	if err := json.Unmarshal(raw, &goods); err != nil {
		return fmt.Errorf("shop: decoding merchant_goods.json: %w", err)
	}
	if len(goods.Goods) == 0 {
		return errors.New("shop: embedded merchant goods are empty")
	}
	c.merchantGoods = goods.Goods

	raw, err = readShopAsset("prestige_items.json")
	if err != nil {
		return err
	}
	if _, err := contentmeta.DecodeTableShopPrestigeItems(raw); err != nil {
		return err
	}
	var prestige struct {
		Families map[string]PrestigeFamily `json:"families"`
	}
	if err := json.Unmarshal(raw, &prestige); err != nil {
		return fmt.Errorf("shop: decoding prestige_items.json: %w", err)
	}
	if len(prestige.Families) == 0 {
		return errors.New("shop: embedded prestige families are empty")
	}
	c.prestigeFamilies = prestige.Families
	for family, row := range c.prestigeFamilies {
		if row.NPCID != "" {
			c.prestigeByNPC[row.NPCID] = family
		}
	}
	return nil
}

// Merchant 返回一个官方新式商人配置。
func (c *Content) Merchant(id string) (MerchantConfig, bool) {
	if c == nil {
		return MerchantConfig{}, false
	}
	cfg, ok := c.merchantConfigs[id]
	return cfg, ok
}

// MerchantShelf 返回某货架组的官方行。
func (c *Content) MerchantShelf(group string) []MerchantShelfRow {
	if c == nil {
		return nil
	}
	return c.merchantShelves[group]
}

// MerchantGoods 返回某数字 goodsID 的商品资料。
func (c *Content) MerchantGoods(goodsID string) (MerchantGoods, bool) {
	if c == nil {
		return MerchantGoods{}, false
	}
	good, ok := c.merchantGoods[goodsID]
	return good, ok
}

// PrestigeFamilyForNPC 返回 shengwangNN 对应的门派声望货架。
func (c *Content) PrestigeFamilyForNPC(npc string) (PrestigeFamily, string, bool) {
	if c == nil {
		return PrestigeFamily{}, "", false
	}
	family, ok := c.prestigeByNPC[npc]
	if !ok {
		return PrestigeFamily{}, "", false
	}
	return c.prestigeFamilies[family], family, true
}
