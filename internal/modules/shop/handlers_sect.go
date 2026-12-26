package shop

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// 门派域商店: 功绩商店 (meritStoreConfig) 与门派兑换 (exchangeStoreConfig)。

const (
	meritDefaultTier     = "104"
	meritRefreshPerWeek  = 3
	meritDefaultBuyLimit = 30
	meritDefaultRefresh  = 100
)

// meritShelf 是本周功绩货架。
type meritShelf struct {
	Week      string
	Tier      string
	Keys      []string
	Stocks    map[string]int64
	Bought    int64
	Purchased map[string]int64
	BuyLimit  int64
	Refresh   int64
}

// handleSectMeritStore 返回功绩商店 (按周刷新, 每档天宝斋一套货).
func (m *Module) handleSectMeritStore(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	if flagParam(body, "isRefresh", "is_refresh") {
		// 刷新: 资格校验、元宝扣款、换货与应答都在 shop.purchase 的同一事务里。
		payload, err := m.service.refreshMeritShelf(r.Context(), accountID, userID,
			requestKey(accountID, userID, "get_sect_merit_store", body))
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, payload)
		return
	}
	shelf, rows, err := m.service.meritShelf(r.Context(), accountID, userID, true)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, meritPayload(shelf, rows))
}

func meritPayload(shelf meritShelf, rows []map[string]any) map[string]any {
	return map[string]any{
		"buyTimes":    shelf.Bought,
		"buyLimit":    shelf.BuyLimit,
		"refreshCost": shelf.Refresh,
		"list":        rows,
	}
}

// meritTier 返回本角色可用的功绩货架档:
// 优先读师门建设天宝斋 (building 109) 等级 → sectBuildEffect 的 shop 效果
// (level 1..5 -> 100..104); 读不到再回落 `_shop.merit.tier`, 最后取最高档。
func (s *Service) meritTier(role *roledata.Role) string {
	if role != nil {
		if tb, ok := role.Doc["_teacherBuild"].(map[string]any); ok {
			if builds, ok := tb["builds"].(map[string]any); ok {
				if build, ok := builds["109"].(map[string]any); ok {
					if level := intAt(build, "lv"); level > 0 {
						tier := strconv.FormatInt(99+level, 10)
						if _, ok := s.content.meritTiers[tier]; ok {
							return tier
						}
					}
				}
			}
		}
		root, _ := role.Doc[stateKey].(map[string]any)
		if merit, ok := root["merit"].(map[string]any); ok {
			if tier := asString(merit["tier"]); tier != "" {
				if _, ok := s.content.meritTiers[tier]; ok {
					return tier
				}
			}
		}
	}
	keys := make([]string, 0, len(s.content.meritTiers))
	for key := range s.content.meritTiers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return meritDefaultTier
	}
	return keys[len(keys)-1]
}

// meritPick 按官方 quantity (货架组 → 数量) 抽本周货。
func (s *Service) meritPick(tier MeritTier, seed string) []string {
	byShelf := make(map[string][]string)
	for key, good := range s.content.meritGoods {
		byShelf[good.Shelf] = append(byShelf[good.Shelf], key)
	}
	for shelf := range byShelf {
		sort.Strings(byShelf[shelf])
	}
	seen := make(map[string]struct{})
	out := make([]string, 0, 16)
	for _, pair := range tier.Quantity {
		group := asString(pair[0])
		count, _ := toInt64(pair[1])
		if count <= 0 {
			continue
		}
		pool := byShelf[group]
		for _, key := range pickKeys(seed+"|"+group, pool, int(count), 0) {
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, key)
		}
	}
	return out
}

// ensureMeritShelf 读取/初始化本周功绩货架并组装应答行。
//
// 跨周重置 bought/purchased; 同周仅因天宝斋档位变化重建 keys/stocks 时,
// 保留周购买次数 (bought) 与已购待领记录 (purchased), 并把待领货行补回列表。
func (s *Service) ensureMeritShelf(st *roleState, week string) (meritShelf, []map[string]any) {
	tierKey := s.meritTier(st.role)
	tier := s.content.meritTiers[tierKey]
	node := st.sub("merit")
	keys := stringList(node["keys"])
	weekChanged := asString(node["week"]) != week
	tierChanged := asString(node["tier"]) != tierKey
	if weekChanged || tierChanged || len(keys) == 0 {
		if weekChanged {
			node["bought"] = int64(0)
			node["purchased"] = map[string]any{}
		}
		if _, ok := node["bought"]; !ok {
			node["bought"] = int64(0)
		}
		if _, ok := node["purchased"]; !ok {
			node["purchased"] = map[string]any{}
		}
		keys = s.meritPick(tier, "merit-"+week+"-"+tierKey)
		stocks := make(map[string]int64, len(keys))
		for _, key := range keys {
			good := s.content.meritGoods[key]
			stocks[key] = maxInt64(1, good.Stock)
		}
		node["week"] = week
		node["tier"] = tierKey
		node["keys"] = toAnyList(keys)
		node["stocks"] = toAnyMap(stocks)
	}
	purchased := intMap(node["purchased"])
	stocks := intMap(node["stocks"])
	buyLimit := tier.PurchaseCount
	if buyLimit <= 0 {
		buyLimit = meritDefaultBuyLimit
	}
	refresh := tier.Refresh
	if refresh <= 0 {
		refresh = meritDefaultRefresh
	}
	out := meritShelf{
		Week:      asString(node["week"]),
		Tier:      asString(node["tier"]),
		Keys:      append([]string(nil), stringList(node["keys"])...),
		Stocks:    stocks,
		Bought:    intAt(node, "bought"),
		Purchased: purchased,
		BuyLimit:  buyLimit,
		Refresh:   refresh,
	}
	rowFor := func(key string, stock int64) (map[string]any, bool) {
		good, ok := s.content.meritGoods[key]
		if !ok {
			return nil, false
		}
		item, _ := s.content.Item(good.ItemID)
		name, icon := item.Name, item.Icon
		if name == "" {
			name = good.ItemID
		}
		state := int64(0)
		switch {
		case out.Purchased[key] > 0:
			state = 1
		case stock <= 0:
			state = 2
		}
		price := good.Price
		if price <= 0 {
			price = s.content.priceOf(good.ItemID, ShopMerit)
		}
		quantity := maxInt64(1, good.Quantity)
		return map[string]any{
			"id": key,
			"goods": map[string]any{
				"type":   1,
				"id":     good.ItemID,
				"number": quantity,
				"name":   name,
				"icon":   icon,
			},
			"state":         state,
			"stock":         maxInt64(0, stock),
			"price":         price,
			"thresholdText": good.ThresholdText,
			"origPrice":     price,
			"icon":          icon,
			"name":          name,
		}, true
	}
	rows := make([]map[string]any, 0, len(out.Keys))
	seen := make(map[string]struct{}, len(out.Keys))
	for _, key := range out.Keys {
		seen[key] = struct{}{}
		if row, ok := rowFor(key, out.Stocks[key]); ok {
			rows = append(rows, row)
		}
	}
	// 档位变化后不在新货架上的已购待领商品仍要可领取。
	pending := make([]string, 0)
	for key, count := range out.Purchased {
		if count <= 0 {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		pending = append(pending, key)
	}
	sort.Strings(pending)
	for _, key := range pending {
		if row, ok := rowFor(key, 0); ok {
			rows = append(rows, row)
		}
	}
	return out, rows
}

// meritShelf 读取本角色本周货架; create=true 时按官方配置生成并落盘。
func (s *Service) meritShelf(ctx context.Context, accountID string, userID int64, _ bool) (meritShelf, []map[string]any, error) {
	week := s.gameWeek()
	var (
		out  meritShelf
		rows []map[string]any
	)
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		out, rows = s.ensureMeritShelf(stateOf(role), week)
		return nil
	})
	if err != nil {
		return meritShelf{}, nil, err
	}
	return out, rows, nil
}

// meritRefreshQuote 返回本次刷新资格与花费; 不满足条件时返回 ErrPurchaseLimit。
func (s *Service) meritRefreshQuote(role *roledata.Role) (week string, tierKey string, tier MeritTier, used int64, refresh int64, err error) {
	week = s.gameWeek()
	root, _ := role.Doc[stateKey].(map[string]any)
	merit, _ := root["merit"].(map[string]any)
	if asString(merit["refresh_week"]) == week {
		used = intAt(merit, "refresh_times")
	}
	if used >= meritRefreshPerWeek {
		return "", "", MeritTier{}, used, 0, fmt.Errorf("shop: merit refresh %d/%d: %w", used, meritRefreshPerWeek, ErrPurchaseLimit)
	}
	// 官方 getMeritStore: 有已购未领商品时拒绝刷新; 周购买次数用完后也拒绝。
	for _, count := range intMap(merit["purchased"]) {
		if count > 0 {
			return "", "", MeritTier{}, used, 0, fmt.Errorf("shop: unclaimed merit goods: %w", ErrPurchaseLimit)
		}
	}
	tierKey = s.meritTier(role)
	tier = s.content.meritTiers[tierKey]
	buyLimit := tier.PurchaseCount
	if buyLimit <= 0 {
		buyLimit = meritDefaultBuyLimit
	}
	if asString(merit["week"]) == week && intAt(merit, "bought") >= buyLimit {
		return "", "", MeritTier{}, used, 0, fmt.Errorf("shop: merit weekly purchases exhausted: %w", ErrPurchaseLimit)
	}
	refresh = tier.Refresh
	if refresh <= 0 {
		refresh = meritDefaultRefresh
	}
	return week, tierKey, tier, used, refresh, nil
}

// refreshMeritShelf 扣元宝并换一批货 (每周上限 3 次)。
//
// 资格校验、元宝扣款、换货与应答收据都在 shop.purchase 的同一 SQLite 事务
// 里完成: 任意一步失败既不扣元宝也不消耗刷新次数, 也不会留下半换的货架。
func (s *Service) refreshMeritShelf(ctx context.Context, accountID string, userID int64, key string) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	_, _, _, _, refresh, err := s.meritRefreshQuote(role)
	if err != nil {
		return nil, err
	}
	charges := []charge{{Currency: wallet.AccountCurrency, Amount: refresh}}
	result, err := s.purchase(ctx, accountID, userID, purchaseRequest{
		Endpoint:   "get_sect_merit_store",
		RequestKey: key,
		Charges:    charges,
		Prepare: func(st *roleState) error {
			week, tierKeyNow, tierNow, _, refreshNow, err := s.meritRefreshQuote(st.role)
			if err != nil {
				return err
			}
			if refreshNow != refresh {
				return fmt.Errorf("%w: merit refresh cost changed, retry", ErrInvalidRequest)
			}
			node := st.sub("merit")
			if asString(node["refresh_week"]) != week {
				node["refresh_week"] = week
				node["refresh_times"] = int64(0)
			}
			node["refresh_times"] = intAt(node, "refresh_times") + 1
			node["week"] = week
			node["tier"] = tierKeyNow
			weekSeed := fmt.Sprintf("merit-%s-%s-%d", week, tierKeyNow, s.now().UnixNano()%1_000_000)
			keys := s.meritPick(tierNow, weekSeed)
			stocks := make(map[string]int64, len(keys))
			for _, id := range keys {
				stocks[id] = maxInt64(1, s.content.meritGoods[id].Stock)
			}
			node["keys"] = toAnyList(keys)
			node["stocks"] = toAnyMap(stocks)
			// 官方刷新只重抽货架; 周购买次数与已购待领记录保留。
			if _, ok := node["bought"]; !ok {
				node["bought"] = int64(0)
			}
			if _, ok := node["purchased"]; !ok {
				node["purchased"] = map[string]any{}
			}
			return nil
		},
		Response: func(_ *roledata.Role, st *roleState) map[string]any {
			shelf, rows := s.ensureMeritShelf(st, s.gameWeek())
			return meritPayload(shelf, rows)
		},
	})
	if err != nil {
		return nil, err
	}
	return result.Payload, nil
}

// meetThreshold 校验官方累计门槛 (sgbpoint/donate/renown 等)。
//
// 私服没有独立账的条件 (如 classlevel 师门名衔) 一律视为已满足, 由库存/扣费兜住,
// 与 Python 的 _meet_threshold 一致。
func meetThreshold(role *roledata.Role, conditions [][]any) bool {
	for _, condition := range conditions {
		if len(condition) < 2 {
			continue
		}
		need, _ := toInt64(condition[1])
		var currency string
		switch asString(condition[0]) {
		case "sdonate", "donate":
			currency = "donate"
		case "srenown", "renown":
			currency = "renown"
		case "sgbpoint":
			currency = "sgbpoint"
		case "gbpoint":
			currency = "gbpoint"
		default:
			continue
		}
		if role.Currency(currency) < need {
			return false
		}
	}
	return true
}

// handleBuyMeritGoods 购买功绩货 (只扣功绩并记待领取, 领取走 get_merit_goods)。
func (m *Module) handleBuyMeritGoods(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	rawID := stringParam(body, "id", "goodsId")
	if rawID == "" {
		m.fail(w, r, fmt.Errorf("%w: missing id", ErrInvalidRequest))
		return
	}
	goodKey := m.service.meritGoodKey(rawID)
	if goodKey == "" {
		m.fail(w, r, fmt.Errorf("shop: merit goods %q: %w", rawID, ErrUnknownItem))
		return
	}
	good, ok := m.service.content.meritGoods[goodKey]
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: merit goods %q: %w", rawID, ErrUnknownItem))
		return
	}
	price := good.Price
	if price <= 0 {
		price = m.service.content.priceOf(good.ItemID, ShopMerit)
	}
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "buy_merit_goods",
		RequestKey: requestKey(accountID, userID, "buy_merit_goods", body),
		ItemID:     good.ItemID,
		Charges:    []charge{{Currency: "reputation", Amount: price}},
		Prepare: func(st *roleState) error {
			node := st.sub("merit")
			onShelf := false
			for _, key := range stringList(node["keys"]) {
				if key == goodKey {
					onShelf = true
					break
				}
			}
			if !onShelf {
				return fmt.Errorf("shop: merit goods %q not on this week's shelf: %w", goodKey, ErrUnknownItem)
			}
			stocks := intMap(node["stocks"])
			if stocks[goodKey] <= 0 {
				return fmt.Errorf("shop: merit goods %q sold out: %w", goodKey, ErrOutOfStock)
			}
			tier := m.service.content.meritTiers[m.service.meritTier(st.role)]
			limit := tier.PurchaseCount
			if limit <= 0 {
				limit = meritDefaultBuyLimit
			}
			if intAt(node, "bought") >= limit {
				return fmt.Errorf("shop: merit weekly purchases %d/%d: %w", intAt(node, "bought"), limit, ErrPurchaseLimit)
			}
			if !meetThreshold(st.role, good.Threshold) {
				return fmt.Errorf("shop: %s: %w", good.ThresholdText, ErrNotUnlocked)
			}
			stocks[goodKey]--
			node["stocks"] = toAnyMap(stocks)
			node["bought"] = intAt(node, "bought") + 1
			purchased := intMap(node["purchased"])
			purchased[goodKey]++
			node["purchased"] = toAnyMap(purchased)
			return nil
		},
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"reputation": role.Currency("reputation"),
				"state":      1,
				"msg":        "购买成功，请点击领取",
			}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, result.Payload)
}

// meritGoodKey 把客户端上报的 id (条目 id 或 itemId) 归一成功绩货 key。
func (s *Service) meritGoodKey(raw string) string {
	if _, ok := s.content.meritGoods[raw]; ok {
		return raw
	}
	for key, good := range s.content.meritGoods {
		if good.ItemID == raw {
			return key
		}
	}
	return ""
}

// handleMeritClaim 领取已购功绩货 (真发货)。
func (m *Module) handleMeritClaim(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	goodKey := m.service.meritGoodKey(stringParam(body, "id", "goodsId"))
	if goodKey == "" {
		m.fail(w, r, fmt.Errorf("shop: merit goods %q: %w", stringParam(body, "id"), ErrUnknownItem))
		return
	}
	good, ok := m.service.content.meritGoods[goodKey]
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: merit goods %q: %w", goodKey, ErrUnknownItem))
		return
	}
	quantity := int64(1)
	if value, ok := intParam(body, "num", "quantity"); ok && value > 0 {
		quantity = value
	}
	item, _ := m.service.content.Item(good.ItemID)
	number := maxInt64(1, good.Quantity) * quantity
	// G7-296: 官方客户端 doReward 会本地 addItemCount 入包; 服务端不重复
	// Grants, 只核销已购并回 goods (物品最终由客户端上传的角色档承载)。
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "get_merit_goods",
		RequestKey: requestKey(accountID, userID, "get_merit_goods", body),
		ItemID:     good.ItemID,
		Prepare: func(st *roleState) error {
			node := st.sub("merit")
			purchased := intMap(node["purchased"])
			if purchased == nil {
				purchased = make(map[string]int64)
			}
			if purchased[goodKey] < quantity {
				return fmt.Errorf("shop: merit goods %q purchased %d < %d: %w", goodKey, purchased[goodKey], quantity, ErrPurchaseLimit)
			}
			purchased[goodKey] -= quantity
			node["purchased"] = toAnyMap(purchased)
			return nil
		},
		Response: func(_ *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"goods": map[string]any{
					"type":   1,
					"id":     good.ItemID,
					"number": number,
					"name":   item.Name,
					"icon":   item.Icon,
				},
				"msg":             "",
				"currencyVersion": 1,
			}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, result.Payload)
}

// ---- 门派兑换 ----

// sectState 是门派兑换的本周已兑换账。
func sectPurchased(ctx context.Context, service *Service, accountID string, userID int64) (map[string]int64, error) {
	role, err := service.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	root, _ := role.Doc[stateKey].(map[string]any)
	sect, _ := root["sect"].(map[string]any)
	if asString(sect["week"]) != service.gameWeek() {
		return map[string]int64{}, nil
	}
	return intMap(sect["purchased"]), nil
}

// handleSectExchange 返回门派兑换商店 (官方货币兑货币配置)。
func (m *Module) handleSectExchange(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	role, err := m.service.roles.Load(r.Context(), accountID, userID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	purchased, err := sectPurchased(r.Context(), m.service, accountID, userID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rows := make([]map[string]any, 0, len(m.service.content.exchange))
	for _, entry := range m.service.content.exchange {
		goodsCurrency := asString(entry.Goods[0])
		goodsNumber, _ := toInt64(entry.Goods[1])
		costCurrency := asString(entry.Cost[0])
		costNumber, _ := toInt64(entry.Cost[1])
		stock := entry.Stock - purchased[entry.ID]
		unlocked := meetThreshold(role, entry.Unlock)
		state := int64(2)
		switch {
		case !unlocked:
			state = 0
		case stock > 0:
			state = 1
		}
		rows = append(rows, map[string]any{
			"id":                  entry.ID,
			"state":               state,
			"stock":               maxInt64(0, stock),
			"price":               costNumber,
			"goods":               map[string]any{"id": goodsCurrency, "number": goodsNumber, "name": currencyName(goodsCurrency)},
			"cost":                map[string]any{"id": costCurrency, "number": costNumber},
			"unlockConditionText": entry.UnlockText,
			"origPrice":           costNumber,
		})
	}
	currencies := make([]map[string]any, 0, 4)
	for _, currency := range []string{"donate", "renown", "gbpoint", "sgbpoint"} {
		balance, err := m.service.Balance(r.Context(), accountID, userID, currency)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		currencies = append(currencies, map[string]any{
			"id":     currency,
			"name":   currencyName(currency),
			"number": balance,
			// count 保留兼容旧客户端读取。
			"count": balance,
		})
	}
	_ = body
	m.ok(w, r, map[string]any{"currencies": currencies, "list": rows})
}

// handleBuySectGoods 兑换一次 (扣 cost 币种, 发 goods 币种)。
func (m *Module) handleBuySectGoods(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	rawID := stringParam(body, "id")
	entry, ok := m.service.exchangeEntry(rawID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: exchange entry %q: %w", rawID, ErrUnknownItem))
		return
	}
	costCurrency := asString(entry.Cost[0])
	costNumber, _ := toInt64(entry.Cost[1])
	goodsCurrency := asString(entry.Goods[0])
	goodsNumber, _ := toInt64(entry.Goods[1])
	if costCurrency == "" || costNumber <= 0 || goodsCurrency == "" || goodsNumber <= 0 {
		m.fail(w, r, fmt.Errorf("shop: exchange entry %q is malformed: %w", rawID, ErrInvalidRequest))
		return
	}
	week := m.service.gameWeek()
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "buy_sect_exchangeGoods",
		RequestKey: requestKey(accountID, userID, "buy_sect_exchangeGoods", body),
		ItemID:     goodsCurrency,
		Charges:    []charge{{Currency: costCurrency, Amount: costNumber}},
		Gains:      []charge{{Currency: goodsCurrency, Amount: goodsNumber}},
		Prepare: func(st *roleState) error {
			node := st.sub("sect")
			if asString(node["week"]) != week {
				node["week"] = week
				node["purchased"] = map[string]any{}
			}
			purchased := intMap(node["purchased"])
			if purchased == nil {
				purchased = make(map[string]int64)
			}
			if purchased[entry.ID] >= entry.Stock {
				return fmt.Errorf("shop: exchange %q stock %d: %w", entry.ID, entry.Stock, ErrOutOfStock)
			}
			if !meetThreshold(st.role, entry.Unlock) {
				return fmt.Errorf("shop: %s: %w", entry.UnlockText, ErrNotUnlocked)
			}
			purchased[entry.ID]++
			node["purchased"] = toAnyMap(purchased)
			return nil
		},
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"goods": map[string]any{
					"id":     goodsCurrency,
					"number": goodsNumber,
					"name":   currencyName(goodsCurrency),
				},
				costCurrency:  role.Currency(costCurrency),
				goodsCurrency: role.Currency(goodsCurrency),
				"msg":         "兑换成功",
			}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, result.Payload)
}

// exchangeEntry 按配置 id 或数字 id 查兑换项。
func (s *Service) exchangeEntry(raw string) (ExchangeEntry, bool) {
	for _, entry := range s.content.exchange {
		if entry.ID == raw || strconv.FormatInt(intAtString(entry.ID), 10) == raw {
			return entry, true
		}
	}
	return ExchangeEntry{}, false
}

func intAtString(text string) int64 {
	value, _ := strconv.ParseInt(text, 10, 64)
	return value
}
