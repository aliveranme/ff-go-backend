package shop

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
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
		if _, err := m.service.refreshMeritShelf(r.Context(), accountID, userID,
			requestKey(accountID, userID, "get_sect_merit_store", body)); err != nil {
			m.fail(w, r, err)
			return
		}
	}
	shelf, rows, err := m.service.meritShelf(r.Context(), accountID, userID, true)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"buyTimes":    shelf.Bought,
		"buyLimit":    shelf.BuyLimit,
		"refreshCost": shelf.Refresh,
		"list":        rows,
	})
}

// meritTier 返回本角色可用的功绩货架档 (角色档可写 tier, 缺省最高档)。
func (s *Service) meritTier(root map[string]any) string {
	merit, _ := root["merit"].(map[string]any)
	if tier := asString(merit["tier"]); tier != "" {
		if _, ok := s.content.meritTiers[tier]; ok {
			return tier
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

// meritShelf 读取本角色本周货架; create=true 时按官方配置生成并落盘。
func (s *Service) meritShelf(ctx context.Context, accountID string, userID int64, create bool) (meritShelf, []map[string]any, error) {
	var (
		out  meritShelf
		rows []map[string]any
		week = s.gameWeek()
	)
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		root := st.root
		tierKey := s.meritTier(root)
		tier := s.content.meritTiers[tierKey]
		node := st.sub("merit")
		keys := stringList(node["keys"])
		if create && (asString(node["week"]) != week || asString(node["tier"]) != tierKey || len(keys) == 0) {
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
			node["bought"] = int64(0)
			node["purchased"] = map[string]any{}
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
		out = meritShelf{
			Week:      asString(node["week"]),
			Tier:      asString(node["tier"]),
			Keys:      append([]string(nil), stringList(node["keys"])...),
			Stocks:    stocks,
			Bought:    intAt(node, "bought"),
			Purchased: purchased,
			BuyLimit:  buyLimit,
			Refresh:   refresh,
		}
		for _, key := range out.Keys {
			good, ok := s.content.meritGoods[key]
			if !ok {
				continue
			}
			item, _ := s.content.Item(good.ItemID)
			name, icon := item.Name, item.Icon
			if name == "" {
				name = good.ItemID
			}
			stock := out.Stocks[key]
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
			rows = append(rows, map[string]any{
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
			})
		}
		return nil
	})
	if err != nil {
		return meritShelf{}, nil, err
	}
	return out, rows, nil
}

// refreshMeritShelf 扣元宝并换一批货 (每周上限 3 次)。
func (s *Service) refreshMeritShelf(ctx context.Context, accountID string, userID int64, key string) (int64, error) {
	week := s.gameWeek()

	// 先读本周刷新次数/档位并校验, 再扣费, 最后才消耗额度并换货:
	// 扣费失败不能白吃一次刷新, 反过来先扣费后写账也只会多一次扣款 (玩家可见, 不会静默).
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return 0, err
	}
	root, _ := role.Doc[stateKey].(map[string]any)
	merit, _ := root["merit"].(map[string]any)
	used := int64(0)
	if asString(merit["refresh_week"]) == week {
		used = intAt(merit, "refresh_times")
	}
	if used >= meritRefreshPerWeek {
		return 0, fmt.Errorf("shop: merit refresh %d/%d: %w", used, meritRefreshPerWeek, ErrPurchaseLimit)
	}
	tierKey := s.meritTier(root)
	tier := s.content.meritTiers[tierKey]
	refresh := tier.Refresh
	if refresh <= 0 {
		refresh = meritDefaultRefresh
	}
	if _, err := s.spendYuanbao(ctx, accountID, userID, "get_sect_merit_store", refresh, key); err != nil {
		return 0, err
	}

	times := used + 1
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		node := stateOf(role).sub("merit")
		if asString(node["refresh_week"]) != week {
			node["refresh_week"] = week
			node["refresh_times"] = int64(0)
		}
		node["refresh_times"] = intAt(node, "refresh_times") + 1
		node["week"] = week
		node["tier"] = tierKey
		weekSeed := fmt.Sprintf("merit-%s-%s-%d", week, tierKey, s.now().UnixNano()%1_000_000)
		keys := s.meritPick(tier, weekSeed)
		stocks := make(map[string]int64, len(keys))
		for _, id := range keys {
			stocks[id] = maxInt64(1, s.content.meritGoods[id].Stock)
		}
		node["keys"] = toAnyList(keys)
		node["stocks"] = toAnyMap(stocks)
		node["bought"] = int64(0)
		node["purchased"] = map[string]any{}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return times, nil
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
			tier := m.service.content.meritTiers[m.service.meritTier(st.root)]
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
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "get_merit_goods",
		RequestKey: requestKey(accountID, userID, "get_merit_goods", body),
		ItemID:     good.ItemID,
		Grants:     []grant{{ItemID: good.ItemID, Count: number}},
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
		currencies = append(currencies, map[string]any{"id": currency, "count": balance})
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
