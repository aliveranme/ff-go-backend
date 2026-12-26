package shop

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// 官方 Docs 116：师门界面贡献商人 (SalesLayer/get_devote_list) 不再随机抽残页，
// 而是直接展示该门派地图商人 22<family>cynpc 的 storeConfig/goodsShelfConfig
// 固定货架。客户端 SalesLayer 顶栏固定为“师门贡献点”，结算统一扣 gongxiandian，
// 因此这里保留官方货架价格与库存，但 priceUnit/扣款币种固定为 gongxiandian。

type devoteOfficialRow struct {
	StoreID string
	ItemID  string
	Name    string
	Dsc     string
	Price   int64
	Sale    int64
	Stock   int64
	Row     MerchantShelfRow
	Goods   MerchantGoods
}

func (s *Service) devoteOfficialRows(typ, menpai string) (string, []devoteOfficialRow, bool) {
	family := strings.TrimSpace(menpai)
	if strings.TrimSpace(typ) == "2" || family == "" || family == "seclusion" {
		family = "youxia"
	}
	npc := s.content.SalesNPCForFamily(family)
	if npc == "" {
		return "", nil, false
	}
	cfg, ok := s.content.Merchant(npc)
	if !ok || len(cfg.ShelfGroups) == 0 {
		return npc, nil, true
	}
	var rows []devoteOfficialRow
	for _, groupID := range cfg.ShelfGroups[0] {
		for _, row := range s.content.MerchantShelf(groupID) {
			goods, ok := s.content.MerchantGoods(row.GoodsID)
			if !ok || strings.TrimSpace(goods.ItemID) == "" {
				continue
			}
			item, ok := s.content.Item(goods.ItemID)
			name, dsc := goods.Name, goods.Dsc
			if ok {
				if item.Name != "" {
					name = item.Name
				}
				if item.Dsc != "" {
					dsc = item.Dsc
				}
			}
			price := row.Price
			if price <= 0 {
				if dev, ok := s.content.DevoteItem(goods.ItemID); ok {
					price = dev.Price
				}
			}
			if price <= 0 {
				price = s.content.priceOf(goods.ItemID, ShopDevote)
			}
			// 官方货架常有折扣价（如 280 买 1000 标价残页），Items.salePrice
			// 可能高于货架价；直接回卖会形成无限贡献点，因此按货架价对半回收。
			sale := maxInt64(1, price/2)
			stock := row.Stock
			if stock <= 0 {
				stock = 1
			}
			rows = append(rows, devoteOfficialRow{
				StoreID: row.StoreID,
				ItemID:  goods.ItemID,
				Name:    name,
				Dsc:     dsc,
				Price:   price,
				Sale:    sale,
				Stock:   stock,
				Row:     row,
				Goods:   goods,
			})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, _ := strconv.Atoi(rows[i].StoreID)
		b, _ := strconv.Atoi(rows[j].StoreID)
		if a == b {
			return rows[i].StoreID < rows[j].StoreID
		}
		return a < b
	})
	return npc, rows, true
}

func devoteNodeKey(typ, menpai string) string {
	return strings.TrimSpace(typ) + "|" + strings.TrimSpace(menpai)
}

// ensureDevoteNode 清理/初始化 `_shop.devote.<type|family>` 的每日固定货架账本。
func ensureDevoteNode(st *roleState, key, day, npc string, rows []devoteOfficialRow) map[string]any {
	devote := mapAt(st.root, "devote")
	node := mapAt(devote, key)
	keysEqual := false
	if existing, ok := node["keys"].([]any); ok && len(existing) == len(rows) {
		keysEqual = true
		for i, row := range rows {
			if asString(existing[i]) != row.StoreID {
				keysEqual = false
				break
			}
		}
	}
	if asString(node["day"]) != day || intAt(node, "v") != 3 || asString(node["npc"]) != npc || !keysEqual {
		keys := make([]any, 0, len(rows))
		for _, row := range rows {
			keys = append(keys, row.StoreID)
		}
		node["day"] = day
		node["v"] = int64(3)
		node["npc"] = npc
		node["keys"] = keys
		node["sold"] = map[string]any{}
	}
	if _, ok := node["sold"].(map[string]any); !ok {
		node["sold"] = map[string]any{}
	}
	return node
}

// devoteOfficialListRows 把官方固定货架按当前 sold 账本组装成应答行。
func (s *Service) devoteOfficialListRows(st *roleState, key, day, npc string, rows []devoteOfficialRow) []map[string]any {
	node := ensureDevoteNode(st, key, day, npc, rows)
	sold := mapAt(node, "sold")
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		soldCount := int64Value(sold[row.StoreID])
		remaining := row.Stock - soldCount
		status := int64(0)
		if remaining <= 0 {
			status = 1
			remaining = 0
		}
		numID, err := strconv.ParseInt(row.StoreID, 10, 64)
		var idValue any = numID
		if err != nil || numID <= 0 {
			idValue = shelfNumericID(s.content, row.ItemID)
		}
		out = append(out, map[string]any{
			"id":        idValue,
			"itemId":    row.ItemID,
			"name":      row.Name,
			"dsc":       row.Dsc,
			"unit":      "gongxiandian",
			"buyPrice":  row.Price,
			"salePrice": row.Sale,
			"priceUnit": "gongxiandian",
			"type":      "秘籍残页",
			"status":    status,
			"count":     1,
			"stock":     remaining,
			"storeId":   row.StoreID,
		})
	}
	return out
}

// DevoteOfficialList 返回固定门派货架；official=false 表示该门派无官方映射，
// 调用方再走旧的残页池兜底。
func (s *Service) DevoteOfficialList(ctx context.Context, accountID string, userID int64, typ, menpai string, refresh bool) ([]map[string]any, bool, error) {
	npc, rows, ok := s.devoteOfficialRows(typ, menpai)
	if !ok {
		return nil, false, nil
	}
	key := devoteNodeKey(typ, menpai)
	day := s.gameDay()
	var out []map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		node := ensureDevoteNode(st, key, day, npc, rows)
		if refresh {
			node["sold"] = map[string]any{}
		}
		out = s.devoteOfficialListRows(st, key, day, npc, rows)
		return nil
	})
	if err != nil {
		return nil, true, err
	}
	return out, true, nil
}

// takeDevoteOfficial 在固定货架账本里扣一件库存；返回选中行。
func takeDevoteOfficial(st *roleState, key, day, npc string, rows []devoteOfficialRow, itemID string) (devoteOfficialRow, error) {
	node := ensureDevoteNode(st, key, day, npc, rows)
	sold := mapAt(node, "sold")
	for _, row := range rows {
		if row.ItemID != itemID {
			continue
		}
		count := int64Value(sold[row.StoreID])
		if count < row.Stock {
			sold[row.StoreID] = count + 1
			return row, nil
		}
	}
	return devoteOfficialRow{}, ErrOutOfStock
}
