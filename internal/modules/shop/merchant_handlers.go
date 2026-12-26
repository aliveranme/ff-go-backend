package shop

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// 新式商人 (客户端 models/Store/Store.lua): storeConfig + goodsShelfConfig 官方货架。

type merchantShelfEntry struct {
	row         MerchantShelfRow
	goods       MerchantGoods
	stock       int64
	limitBought int64
}

func (m *Module) handleNewMerchantStoreList(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	merchantID := stringParam(body, "merchantId", "merchant_id")
	if merchantID == "" {
		m.fail(w, r, fmt.Errorf("%w: missing merchantId", ErrInvalidRequest))
		return
	}
	cfg, ok := m.service.content.Merchant(merchantID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: merchant %q: %w", merchantID, ErrUnknownItem))
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	role, err := m.service.roles.Load(r.Context(), accountID, userID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	now := m.service.now()
	entries := m.service.merchantShelfEntries(role, cfg, now)
	goodsList := make([]map[string]any, 0, len(entries))
	currencySet := map[string]bool{}
	for _, currency := range cfg.DisplayCurrency {
		currencySet[currency] = true
	}
	for _, entry := range entries {
		currencySet[entry.row.Currency] = true
		// 官方 getMerchantStoreList: itype=10 且 itemId 是货币时, 也把该货币
		// 加进 currencyList, 客户端才能在购买后显示货币余额。
		if entry.goods.IType == 10 && economy.IsKnownCurrency(entry.goods.ItemID) {
			currencySet[entry.goods.ItemID] = true
		}
		row := map[string]any{
			"storeId":   entry.row.StoreID,
			"goodsId":   entry.row.GoodsID,
			"price":     entry.row.Price,
			"priceUnit": entry.row.Currency,
			"unitCount": entry.row.Quantity,
			"count":     entry.stock,
			"limitType": entry.row.LimitType,
		}
		if entry.row.LimitType >= 2 && entry.row.LimitType <= 4 && entry.row.LimitCount > 0 {
			row["limitCount"] = entry.row.LimitCount
			row["limitBoughtCount"] = entry.limitBought
		}
		goodsList = append(goodsList, row)
	}
	currencyIDs := make([]string, 0, len(currencySet))
	for currency := range currencySet {
		currencyIDs = append(currencyIDs, currency)
	}
	sort.Strings(currencyIDs)
	currencies := make([]map[string]any, 0, len(currencyIDs))
	for _, currency := range currencyIDs {
		balance, err := m.service.Balance(r.Context(), accountID, userID, currency)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		currencies = append(currencies, map[string]any{
			"unit":  currency,
			"name":  currencyName(currency),
			"num":   balance,
			"limit": int64(-1),
		})
	}
	currencyVersion := max(intAt(role.Doc, "currencyVersion"), int64(1))
	dataVer := max(intAt(role.Doc, "dataVer"), int64(1))
	m.ok(w, r, map[string]any{
		"goodsList":           goodsList,
		"currencyList":        currencies,
		"currencyShowList":    cfg.DisplayCurrency,
		"refreshTime":         int64(0),
		"refreshCost":         int64(0),
		"refreshState":        int64(0),
		"refreshCurrencyName": "",
		"currencyVersion":     currencyVersion,
		"dataVer":             dataVer,
	})
}

func (m *Module) handleBuyMerchantGoods(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	merchantID := stringParam(body, "merchantId", "merchant_id")
	if merchantID == "" {
		m.fail(w, r, fmt.Errorf("%w: missing merchantId", ErrInvalidRequest))
		return
	}
	cfg, ok := m.service.content.Merchant(merchantID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: merchant %q: %w", merchantID, ErrUnknownItem))
		return
	}
	rawList, _ := body["goodsList"].([]any)
	if len(rawList) == 0 {
		m.fail(w, r, fmt.Errorf("%w: empty goodsList", ErrInvalidRequest))
		return
	}
	type buyLine struct {
		storeID string
		count   int64
	}
	lines := make([]buyLine, 0, len(rawList))
	for _, raw := range rawList {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		storeID := stringParam(entry, "storeId", "store_id", "id")
		count, present := intParam(entry, "count", "num", "quantity")
		if storeID == "" || !present || count <= 0 {
			m.fail(w, r, fmt.Errorf("%w: invalid goods entry", ErrInvalidRequest))
			return
		}
		lines = append(lines, buyLine{storeID: storeID, count: count})
	}
	if len(lines) == 0 {
		m.fail(w, r, fmt.Errorf("%w: empty goodsList", ErrInvalidRequest))
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	now := m.service.now()
	var purchased []map[string]any
	var currencyVersion, dataVer, yashiUntil int64
	err = m.service.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		node := merchantStateNode(st, cfg.ID)
		merchantResetIfNeeded(node, cfg, now)
		bought := mapAt(node, "bought")
		limits := mapAt(node, "limits")
		entries := m.service.merchantShelfEntries(role, cfg, now)
		byStore := make(map[string]merchantShelfEntry, len(entries))
		for _, entry := range entries {
			byStore[entry.row.StoreID] = entry
		}
		charges := map[string]int64{}
		gains := map[string]int64{}
		goodsMeta := map[string]MerchantGoods{}
		limitUpdates := map[string]int64{}
		for _, line := range lines {
			entry, ok := byStore[line.storeID]
			if !ok {
				return fmt.Errorf("shop: shelf %q not available on %s: %w", line.storeID, merchantID, ErrUnknownItem)
			}
			if entry.stock < line.count {
				return fmt.Errorf("shop: shelf %q out of stock: %w", line.storeID, ErrOutOfStock)
			}
			if entry.row.LimitCount > 0 && entry.row.LimitType >= 2 && entry.row.LimitType <= 4 {
				if entry.limitBought+line.count > entry.row.LimitCount {
					return fmt.Errorf("shop: shelf %q limit: %w", line.storeID, ErrPurchaseLimit)
				}
				key := merchantLimitKey(entry.row, now)
				limitUpdates[key] += line.count
			}
			charges[entry.row.Currency] += entry.row.Price * line.count
			gains[entry.row.GoodsID] += entry.row.Quantity * line.count
			goodsMeta[entry.row.GoodsID] = entry.goods
			bought[entry.row.StoreID] = int64Value(bought[entry.row.StoreID]) + line.count
		}
		for currency, amount := range charges {
			if amount <= 0 {
				continue
			}
			if have := role.Currency(currency); have < amount {
				return fmt.Errorf("shop: insufficient %s: %w", currency, ErrInsufficientCurrency)
			}
		}
		for currency, amount := range charges {
			if amount <= 0 {
				continue
			}
			if _, err := role.AddCurrency(currency, -amount, 0); err != nil {
				return fmt.Errorf("shop: spending %d %s: %w", amount, currency, err)
			}
		}
		for key, count := range limitUpdates {
			limits[key] = int64Value(limits[key]) + count
		}
		for goodsID, count := range gains {
			meta := goodsMeta[goodsID]
			if meta.ItemID == "" {
				return fmt.Errorf("shop: goods %q has no itemId: %w", goodsID, ErrUnknownItem)
			}
			if err := m.service.grantGood(role, meta.ItemID, count); err != nil {
				return err
			}
		}
		ids := make([]string, 0, len(gains))
		for id := range gains {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		purchased = make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			purchased = append(purchased, map[string]any{"id": id, "num": gains[id]})
		}
		currencyVersion = max(intAt(role.Doc, "currencyVersion"), int64(1))
		dataVer = max(intAt(role.Doc, "dataVer"), int64(1))
		if until := st.privilegeUntil("yashi"); until > now.Unix() {
			yashiUntil = until
		}
		return nil
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"goodsList":          purchased,
		"currencyVersion":    currencyVersion,
		"dataVer":            dataVer,
		"yashi_expired_time": yashiUntil,
	})
}

// merchantShelfEntries 按当前角色库存/限购计算可购买货架。
func (s *Service) merchantShelfEntries(role *roledata.Role, cfg MerchantConfig, now time.Time) []merchantShelfEntry {
	st := stateOf(role)
	node := merchantStateNode(st, cfg.ID)
	bought := mapAt(node, "bought")
	limits := mapAt(node, "limits")
	if asString(node["reset"]) != merchantResetKey(cfg, now) {
		bought = map[string]any{}
		limits = map[string]any{}
	}
	if len(cfg.ShelfGroups) == 0 {
		return nil
	}
	// 学校商人每个只有一组官方货架；多组配置也只用第一组，不再从全物品池随机抽。
	groupIDs := cfg.ShelfGroups[0]
	var all []merchantShelfEntry
	for _, groupID := range groupIDs {
		for _, row := range s.content.MerchantShelf(groupID) {
			goods, ok := s.content.MerchantGoods(row.GoodsID)
			if !ok || goods.ItemID == "" {
				continue
			}
			used := int64Value(bought[row.StoreID])
			stock := row.Stock - used
			limitBought := int64(0)
			if row.LimitType >= 2 && row.LimitType <= 4 && row.LimitCount > 0 {
				limitBought = int64Value(limits[merchantLimitKey(row, now)])
			}
			all = append(all, merchantShelfEntry{row: row, goods: goods, stock: stock, limitBought: limitBought})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, _ := strconv.Atoi(all[i].row.StoreID)
		b, _ := strconv.Atoi(all[j].row.StoreID)
		if a == b {
			return all[i].row.StoreID < all[j].row.StoreID
		}
		return a < b
	})
	// 官方 shownums>0 时按 weight 加权无放回抽展示子集。挑选集合基于完整
	// 货架 (同一重置周期的 seed 固定), 售罄只是隐藏而不改变本期上架集合。
	if cfg.Shownums > 0 && int64(len(all)) > cfg.Shownums {
		all = pickMerchantEntries(cfg.ID+"|"+merchantResetKey(cfg, now), all, int(cfg.Shownums))
		sort.SliceStable(all, func(i, j int) bool {
			a, _ := strconv.Atoi(all[i].row.StoreID)
			b, _ := strconv.Atoi(all[j].row.StoreID)
			if a == b {
				return all[i].row.StoreID < all[j].row.StoreID
			}
			return a < b
		})
	}
	entries := make([]merchantShelfEntry, 0, len(all))
	for _, entry := range all {
		if entry.stock <= 0 {
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

// pickMerchantEntries 按货架行 weight 做确定性加权无放回抽取。
func pickMerchantEntries(seed string, entries []merchantShelfEntry, n int) []merchantShelfEntry {
	if n <= 0 {
		return nil
	}
	pool := append([]merchantShelfEntry(nil), entries...)
	out := make([]merchantShelfEntry, 0, n)
	for round := 0; len(out) < n && len(pool) > 0; round++ {
		total := int64(0)
		weights := make([]int64, len(pool))
		for i, entry := range pool {
			w := entry.row.Weight
			if w <= 0 {
				w = 1
			}
			weights[i] = w
			total += w
		}
		if total <= 0 {
			break
		}
		roll := hash64(fmt.Sprintf("%s|%d|%s", seed, round, pool[0].row.StoreID)) % uint64(total)
		pick := len(pool) - 1
		acc := int64(0)
		for i, w := range weights {
			acc += w
			if int64(roll) < acc {
				pick = i
				break
			}
		}
		out = append(out, pool[pick])
		pool = append(pool[:pick], pool[pick+1:]...)
	}
	return out
}

func merchantStateNode(st *roleState, merchantID string) map[string]any {
	merchants := mapAt(st.root, "merchant")
	return mapAt(merchants, merchantID)
}

func merchantResetIfNeeded(node map[string]any, cfg MerchantConfig, now time.Time) {
	key := merchantResetKey(cfg, now)
	if asString(node["reset"]) == key {
		return
	}
	node["reset"] = key
	node["bought"] = map[string]any{}
	node["limits"] = map[string]any{}
}

func merchantLimitKey(row MerchantShelfRow, now time.Time) string {
	switch row.LimitType {
	case 2:
		return row.StoreID + "|" + now.Format("2006-01-02")
	case 3:
		year, week := now.ISOWeek()
		return row.StoreID + "|" + fmt.Sprintf("%04d-W%02d", year, week)
	case 4:
		return row.StoreID + "|" + now.Format("2006-01")
	default:
		return row.StoreID + "|total"
	}
}

func merchantResetKey(cfg MerchantConfig, now time.Time) string {
	spec := cfg.InventoryReset
	if len(spec) == 0 {
		return "never"
	}
	kind := spec[0]
	switch kind {
	case 1:
		return "never"
	case 2:
		hour := int64(0)
		if len(spec) > 1 {
			hour = spec[1]
		}
		start := now.Truncate(time.Hour)
		if int64(now.Hour()) < hour {
			start = start.Add(-24 * time.Hour)
		}
		return start.Format("2006-01-02-15")
	case 3:
		weekday, hour := int64(1), int64(0)
		if len(spec) > 1 {
			weekday = spec[1]
		}
		if len(spec) > 2 {
			hour = spec[2]
		}
		days := (int64(now.Weekday()) - weekday + 7) % 7
		start := now.AddDate(0, 0, -int(days)).Truncate(time.Hour)
		if int64(now.Hour()) < hour {
			start = start.AddDate(0, 0, -7)
		}
		return start.Format("2006-01-02-15")
	case 4:
		day, hour := int64(1), int64(0)
		if len(spec) > 1 {
			day = spec[1]
		}
		if len(spec) > 2 {
			hour = spec[2]
		}
		if day < 1 || day > 31 {
			day = 1
		}
		start := time.Date(now.Year(), now.Month(), int(day), int(hour), 0, 0, 0, now.Location())
		if now.Before(start) {
			start = start.AddDate(0, -1, 0)
		}
		return start.Format("2006-01-02-15")
	case 5:
		interval, rawStart := int64(0), ""
		if len(spec) > 1 {
			interval = spec[1]
		}
		if len(spec) > 2 {
			rawStart = strconv.FormatInt(spec[2], 10)
		}
		if interval <= 0 || len(rawStart) != 10 {
			return "never"
		}
		initial, err := time.ParseInLocation("2006010215", rawStart, now.Location())
		if err != nil {
			return "never"
		}
		if now.Before(initial) {
			return "before"
		}
		months := int64((now.Year()-initial.Year())*12 + int(now.Month()-initial.Month()))
		bucket := (months / interval) * interval
		return strconv.FormatInt(bucket, 10)
	default:
		return "never"
	}
}

func int64Value(value any) int64 {
	switch v := value.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	}
	return intAt(map[string]any{"v": value}, "v")
}
