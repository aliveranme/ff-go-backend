package shop

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// 黑市 / 冥币 / 游商 / NPC 商人 / 声望 / 续卷 / 贡献点商人。

// shelfSpec 描述一个按周期轮换的货架。
type shelfSpec struct {
	Scope  string
	Period string
	Pool   []string
	N      int
}

func (sp shelfSpec) key() string { return sp.Scope + "|" + sp.Period }

// ensure 读取/生成货架 (落盘, 保证同一天多次查询同一批货)。
func (s *Service) ensure(ctx context.Context, accountID string, userID int64, sp shelfSpec) (shelfView, error) {
	return s.ensureShelf(ctx, accountID, userID, sp.Scope, sp.Period, sp.Pool, sp.N)
}

// rotate 刷新货架。
func (s *Service) rotate(ctx context.Context, accountID string, userID int64, sp shelfSpec, index int) (shelfView, error) {
	return s.rotateShelf(ctx, accountID, userID, sp.Scope, sp.Period, sp.Pool, sp.N, index)
}

// has 判断商品是否在货架上 (原子校验用)。
func (s *Service) has(st *roleState, sp shelfSpec, itemID string) bool {
	node := st.shelf(sp.key(), sp.Period, sp.Pool, sp.N, 0)
	for _, key := range node.Keys {
		if key == itemID {
			return true
		}
	}
	return false
}

// take 从货架扣一件库存; 不在货架返回 ErrUnknownItem, 售罄返回 ErrOutOfStock。
func (s *Service) take(st *roleState, sp shelfSpec, itemID string) error {
	node := st.shelf(sp.key(), sp.Period, sp.Pool, sp.N, 0)
	found := false
	for _, key := range node.Keys {
		if key == itemID {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("shop: goods %q not on shelf %s: %w", itemID, sp.Scope, ErrUnknownItem)
	}
	if !node.takeStock(itemID) {
		return fmt.Errorf("shop: goods %q sold out on %s: %w", itemID, sp.Scope, ErrOutOfStock)
	}
	return nil
}

// ---- 黑市 ----

// handleBlackMarket 返回黑市货架 (12 件, 每天按角色轮换)。
func (m *Module) handleBlackMarket(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	rows, balances, err := m.service.blackMarket(r.Context(), accountID, userID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"status":       "OPEN",
		"list":         rows,
		"currencyList": balances,
	})
}

func (s *Service) blackMarket(ctx context.Context, accountID string, userID int64) ([]map[string]any, []map[string]any, error) {
	spec := shelfSpec{Scope: "black", Period: s.gameDay(), Pool: s.content.Pool(tagBlack), N: 12}
	view, err := s.ensureShelf(ctx, accountID, userID, spec.Scope, spec.Period, spec.Pool, spec.N)
	if err != nil {
		return nil, nil, err
	}
	rows := make([]map[string]any, 0, len(view.Keys))
	for _, itemID := range view.Keys {
		item, ok := s.content.Item(itemID)
		if !ok {
			continue
		}
		rows = append(rows, map[string]any{
			"id":        shelfNumericID(s.content, itemID),
			"itemId":    item.ItemID,
			"count":     1,
			"name":      item.Name,
			"price":     s.content.priceOf(item.ItemID, ShopBlack),
			"priceUnit": wallet.AccountCurrency,
			"discount":  blackDiscount(s.content, item.ItemID),
		})
	}
	balances := make([]map[string]any, 0, 3)
	for _, currency := range []string{"money", wallet.AccountCurrency, "mingbi"} {
		balance, err := s.Balance(ctx, accountID, userID, currency)
		if err != nil {
			return nil, nil, err
		}
		balances = append(balances, map[string]any{
			"unit": currency,
			"name": currencyName(currency),
			"num":  balance,
		})
	}
	return rows, balances, nil
}

// handleBuyBlack 结算黑市整单购买: 先整单校验/算总价, 再一次扣款发货。
func (m *Module) handleBuyBlack(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	goods := objectList(body, "goodsInfo", "goodsList", "goods")
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	payload, err := m.service.buyBlackMarket(r.Context(), accountID, userID, goods,
		requestKey(accountID, userID, "buy_black_goods", body))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, payload)
}

func (s *Service) buyBlackMarket(
	ctx context.Context,
	accountID string,
	userID int64,
	goods []map[string]any,
	key string,
) (map[string]any, error) {
	if len(goods) == 0 {
		return nil, fmt.Errorf("%w: empty goodsInfo", ErrInvalidRequest)
	}
	var (
		charges []charge
		grants  []grant
		plan    []map[string]any
		ids     []string
		total   int64
	)
	for _, entry := range goods {
		itemID, err := s.resolveItemID(stringParam(entry, "itemId", "id"))
		if err != nil {
			return nil, err
		}
		quantity := intAt(entry, "number")
		if quantity <= 0 {
			quantity = 1
		}
		// 官方 buyBlackGoods 明确要求每行 number==1。
		if quantity != 1 {
			return nil, fmt.Errorf("%w: black market quantity %d must be 1", ErrInvalidRequest, quantity)
		}
		item, ok := s.content.Item(itemID)
		if !ok {
			return nil, fmt.Errorf("shop: goods %q: %w", itemID, ErrUnknownItem)
		}
		ids = append(ids, item.ItemID)
		price := s.content.priceOf(item.ItemID, ShopBlack)
		total += price * quantity
		charges = append(charges, charge{Currency: wallet.AccountCurrency, Amount: price * quantity})
		grants = append(grants, grant{ItemID: item.ItemID, Count: quantity})
		plan = append(plan, map[string]any{
			"itemId":    item.ItemID,
			"id":        shelfNumericID(s.content, item.ItemID),
			"name":      item.Name,
			"number":    quantity,
			"price":     price,
			"priceUnit": wallet.AccountCurrency,
		})
	}
	spec := shelfSpec{Scope: "black", Period: s.gameDay(), Pool: s.content.Pool(tagBlack), N: 12}
	result, err := s.purchase(ctx, accountID, userID, purchaseRequest{
		Endpoint:   "buy_black_goods",
		RequestKey: key,
		Charges:    charges,
		Grants:     grants,
		Prepare: func(st *roleState) error {
			for _, itemID := range ids {
				if !s.has(st, spec, itemID) {
					return fmt.Errorf("shop: goods %q not on today's black market shelf: %w", itemID, ErrUnknownItem)
				}
			}
			return nil
		},
		Response: func(_ *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{"goodsList": plan}
		},
	})
	if err != nil {
		return nil, err
	}
	_ = total
	return result.Payload, nil
}

// ---- 冥币商人 ----

// handleMingbiList 返回冥币商人货架 (8 件/天)。
func (m *Module) handleMingbiList(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	spec := shelfSpec{Scope: "mingbi", Period: m.service.gameDay(), Pool: m.service.content.Pool(tagMingbi), N: 8}
	view, err := m.service.ensure(r.Context(), accountID, userID, spec)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rows := make([]map[string]any, 0, len(view.Keys))
	for _, itemID := range view.Keys {
		item, ok := m.service.content.Item(itemID)
		if !ok {
			continue
		}
		rows = append(rows, map[string]any{
			"itemId": item.ItemID,
			"id":     shelfNumericID(m.service.content, item.ItemID),
			"name":   item.Name,
			"price":  m.service.content.priceOf(item.ItemID, ShopBlack),
		})
	}
	balance, err := m.service.Balance(r.Context(), accountID, userID, "mingbi")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"status": "OPEN", "list": rows, "count": balance})
}

// handleBuyMingbi 用冥币买一件货。
func (m *Module) handleBuyMingbi(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	itemID, err := m.service.resolveItemID(stringParam(body, "id", "itemId"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	item, ok := m.service.content.Item(itemID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: goods %q: %w", itemID, ErrUnknownItem))
		return
	}
	spec := shelfSpec{Scope: "mingbi", Period: m.service.gameDay(), Pool: m.service.content.Pool(tagMingbi), N: 8}
	price := m.service.content.priceOf(item.ItemID, ShopBlack)
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "buy_mingbi_goods",
		RequestKey: requestKey(accountID, userID, "buy_mingbi_goods", body),
		ItemID:     item.ItemID,
		Charges:    []charge{{Currency: "mingbi", Amount: price}},
		Grants:     []grant{{ItemID: item.ItemID, Count: 1}},
		Prepare: func(st *roleState) error {
			if !m.service.has(st, spec, item.ItemID) {
				return fmt.Errorf("shop: goods %q not on mingbi shelf: %w", item.ItemID, ErrUnknownItem)
			}
			return nil
		},
		Response: func(_ *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"id":     shelfNumericID(m.service.content, item.ItemID),
				"itemId": item.ItemID,
				"price":  price,
			}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, result.Payload)
}

// ---- 游商 / NPC 商人 ----

// traderSpec 是某商人的当日货架。
func (s *Service) traderSpec(npc string) shelfSpec {
	return shelfSpec{Scope: "trader:" + npc, Period: s.gameDay(), Pool: s.content.Pool(tagTrader), N: 10}
}

// handleTraderStore 返回游商货架 (trader_store/<npc_id>)。
func (m *Module) handleTraderStore(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	npc := npcIDFromRequest(r, map[string]any{})
	if npc == "" {
		m.fail(w, r, fmt.Errorf("%w: missing npc_id", ErrInvalidRequest))
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	view, err := m.service.ensure(r.Context(), accountID, userID, m.service.traderSpec(npc))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rows := make([]map[string]any, 0, len(view.Keys))
	for index, itemID := range view.Keys {
		item, ok := m.service.content.Item(itemID)
		if !ok {
			continue
		}
		price := m.service.content.priceOf(item.ItemID, ShopTrader)
		left := view.Stocks[itemID]
		rows = append(rows, map[string]any{
			"id":          shelfNumericID(m.service.content, item.ItemID),
			"itemId":      item.ItemID,
			"count":       1,
			"name":        item.Name,
			"dsc":         item.Dsc,
			"price":       price,
			"priceUnit":   wallet.AccountCurrency,
			"is_buy":      traderUnlimited(index),
			"is_buy_time": left,
			"price2":      price + maxInt64(1, price/5),
			"priceUnit2":  wallet.AccountCurrency,
			"time":        left,
		})
	}
	yuanbao, err := m.service.Balance(r.Context(), accountID, userID, wallet.AccountCurrency)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"list": rows, "yuanbao": yuanbao})
}

// handleBuyTrader 用元宝向游商买一件货。
func (m *Module) handleBuyTrader(w http.ResponseWriter, r *http.Request) {
	m.buyFromTrader(w, r, "buy_trader_goods")
}

// handleDelBuyNPCTime 是"碎银购买"的记账接口 (del_buy_npc_time)。
//
// 官方客户端在本地扣碎银 (MapBagLayer.lua 的 addChapmanItemCount 分支), 服务端
// 只负责发货与购买次数; 这里不重复扣钱, 但要求货架上有这件货。
func (m *Module) handleDelBuyNPCTime(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	npc := npcIDFromRequest(r, body)
	itemID, err := m.service.resolveItemID(stringParam(body, "itemId", "id"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	spec := m.service.traderSpec(npc)
	payload, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "del_buy_npc_time",
		RequestKey: requestKey(accountID, userID, "del_buy_npc_time", body),
		ItemID:     itemID,
		Grants:     []grant{{ItemID: itemID, Count: 1}},
		Prepare: func(st *roleState) error {
			if !m.service.has(st, spec, itemID) {
				return fmt.Errorf("shop: goods %q not on %s shelf: %w", itemID, npc, ErrUnknownItem)
			}
			return nil
		},
		Response: func(_ *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"left":   0,
				"itemId": itemID,
				"npc_id": npc,
			}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, payload.Payload)
}

// handleBuyNPCGoods 是多币种 NPC 商人购买 (buy_npc_goods / buy_merchant_goods)。
func (m *Module) handleBuyNPCGoods(w http.ResponseWriter, r *http.Request) {
	m.buyFromTrader(w, r, "buy_npc_goods")
}

func (m *Module) buyFromTrader(w http.ResponseWriter, r *http.Request, endpoint string) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	npc := npcIDFromRequest(r, body)
	if npc == "" {
		m.fail(w, r, fmt.Errorf("%w: missing npc_id", ErrInvalidRequest))
		return
	}
	itemID, err := m.service.resolveItemID(stringParam(body, "itemId", "id"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	item, ok := m.service.content.Item(itemID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: goods %q: %w", itemID, ErrUnknownItem))
		return
	}
	spec := m.service.traderSpec(npc)
	price := m.service.content.priceOf(item.ItemID, ShopTrader)
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   endpoint,
		RequestKey: requestKey(accountID, userID, endpoint, body),
		ItemID:     item.ItemID,
		Charges:    []charge{{Currency: wallet.AccountCurrency, Amount: price}},
		Grants:     []grant{{ItemID: item.ItemID, Count: 1}},
		Prepare: func(st *roleState) error {
			if !m.service.has(st, spec, item.ItemID) {
				return fmt.Errorf("shop: goods %q not on %s shelf: %w", item.ItemID, npc, ErrUnknownItem)
			}
			return nil
		},
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"itemId":       item.ItemID,
				"price":        price,
				"priceUnit":    wallet.AccountCurrency,
				"npc_id":       npc,
				"remove_point": price,
				"wallet": map[string]any{
					wallet.AccountCurrency: role.Currency(wallet.AccountCurrency),
				},
			}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, result.Payload)
}

// handleNPCStoreList / handleMerchantStoreList 返回 NPC 商人的货架。
func (m *Module) handleNPCStoreList(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	m.writeNPCStore(w, r, npcIDFromRequest(r, map[string]any{}))
}

func (m *Module) handleMerchantStoreList(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.writeNPCStore(w, r, npcIDFromRequest(r, body))
}

func (m *Module) writeNPCStore(w http.ResponseWriter, r *http.Request, npc string) {
	if npc == "" {
		m.fail(w, r, fmt.Errorf("%w: missing npc_id", ErrInvalidRequest))
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	view, err := m.service.ensure(r.Context(), accountID, userID, m.service.traderSpec(npc))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rows := make([]map[string]any, 0, len(view.Keys))
	for index, itemID := range view.Keys {
		item, ok := m.service.content.Item(itemID)
		if !ok {
			continue
		}
		price := m.service.content.priceOf(item.ItemID, ShopTrader)
		rows = append(rows, map[string]any{
			"itemId":      item.ItemID,
			"id":          shelfNumericID(m.service.content, item.ItemID),
			"name":        item.Name,
			"dsc":         item.Dsc,
			"icon":        item.Icon,
			"price":       price,
			"unit":        wallet.AccountCurrency,
			"priceUnit":   wallet.AccountCurrency,
			"count":       1,
			"is_buy":      traderUnlimited(index),
			"is_buy_time": view.Stocks[itemID],
			"num":         1,
		})
	}
	yuanbao, err := m.service.Balance(r.Context(), accountID, userID, wallet.AccountCurrency)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"list":    rows,
		"unit":    wallet.AccountCurrency,
		"yuanbao": yuanbao,
		"npc_id":  npc,
	})
}

// ---- 声望商人 ----

// prestigeSpec 是声望商人的当日货架 (官方 goodsShelfConfig 的残页行)。
func (s *Service) prestigeSpec(npc string) shelfSpec {
	pool := make([]string, 0, len(s.content.prestige))
	for _, good := range s.content.prestige {
		if good.ItemID != "" {
			pool = append(pool, good.ItemID)
		}
	}
	return shelfSpec{Scope: "prestige:" + npc, Period: s.gameDay(), Pool: pool, N: 8}
}

// handlePrestigeGoods 返回声望商人货架; is_refresh 时先扣刷新费再换货。
func (m *Module) handlePrestigeGoods(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	npc := npcIDFromRequest(r, body)
	if npc == "" {
		npc = "shengwang01"
	}
	spec := m.service.prestigeSpec(npc)
	remove := int64(0)
	var view shelfView
	if flagParam(body, "is_refresh", "isRefresh") {
		charged, err := m.service.spendYuanbao(r.Context(), accountID, userID, "get_prestige_goods", prestigeRefreshCost,
			requestKey(accountID, userID, "get_prestige_goods", body))
		if err != nil {
			m.fail(w, r, err)
			return
		}
		remove = prestigeRefreshCost
		_ = charged
		view, err = m.service.rotate(r.Context(), accountID, userID, spec, int(m.service.now().Unix()%97))
		if err != nil {
			m.fail(w, r, err)
			return
		}
	} else {
		view, err = m.service.ensure(r.Context(), accountID, userID, spec)
		if err != nil {
			m.fail(w, r, err)
			return
		}
	}
	rows := make([]map[string]any, 0, len(view.Keys))
	for _, itemID := range view.Keys {
		item, ok := m.service.content.Item(itemID)
		if !ok {
			continue
		}
		rows = append(rows, map[string]any{
			"itemId": item.ItemID,
			"id":     shelfNumericID(m.service.content, item.ItemID),
			"name":   item.Name,
			"price":  m.service.content.priceOf(item.ItemID, ShopPrestige),
			"unit":   "gongxiandian",
			"needSw": int64(hash64(item.ItemID)%4) * 200,
		})
	}
	point, err := m.service.Balance(r.Context(), accountID, userID, "gongxiandian")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	shengwang, err := m.service.Balance(r.Context(), accountID, userID, "prestige")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"list":         rows,
		"point":        point,
		"unit":         "gongxiandian",
		"shengwang":    shengwang,
		"title":        0,
		"next_yuanbao": prestigeRefreshCost,
		"remove":       remove,
	})
}

// handleBuyPrestige 用师门贡献点买一件声望货。
func (m *Module) handleBuyPrestige(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	npc := npcIDFromRequest(r, body)
	if npc == "" {
		npc = "shengwang01"
	}
	itemID, err := m.service.resolveItemID(stringParam(body, "itemId", "id"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	item, ok := m.service.content.Item(itemID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: goods %q: %w", itemID, ErrUnknownItem))
		return
	}
	spec := m.service.prestigeSpec(npc)
	price := m.service.content.priceOf(item.ItemID, ShopPrestige)
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "buy_prestige_goods",
		RequestKey: requestKey(accountID, userID, "buy_prestige_goods", body),
		ItemID:     item.ItemID,
		Charges:    []charge{{Currency: "gongxiandian", Amount: price}},
		Grants:     []grant{{ItemID: item.ItemID, Count: 1}},
		Prepare: func(st *roleState) error {
			if !m.service.has(st, spec, item.ItemID) {
				return fmt.Errorf("shop: goods %q not on prestige shelf: %w", item.ItemID, ErrUnknownItem)
			}
			return nil
		},
		Response: func(_ *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{"itemId": item.ItemID, "price": price, "unit": "gongxiandian"}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, result.Payload)
}

// ---- 续卷商店 ----

const (
	mattersItems   = 6
	mattersRefresh = 3
)

func (s *Service) mattersSpec() shelfSpec {
	return shelfSpec{Scope: "matters", Period: s.gameDay(), Pool: s.mattersPool(), N: mattersItems}
}

// mattersPool 只保留突破续卷 (skillUpItemNN)。
//
// 目录里带 matters 标签的还有 skillpage / glcz* 等普通物品; 它们不是
// breakThroughItems, 客户端 getBreakThroughItem(id) 会 assert。
func (s *Service) mattersPool() []string {
	pool := s.content.Pool(tagMatters)
	out := make([]string, 0, len(pool))
	for _, itemID := range pool {
		if strings.HasPrefix(itemID, "skillUpItem") {
			out = append(out, itemID)
		}
	}
	return out
}

// handleMattersInfo 返回续卷商店货架; type=2 是刷新 (每天 3 次)。
func (m *Module) handleMattersInfo(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	typ, _ := intParam(body, "type")
	refresh := typ == 2
	refreshLimit := false
	spec := m.service.mattersSpec()
	if refresh {
		times, err := m.service.mattersRefresh(r.Context(), accountID, userID)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		refreshLimit = times >= mattersRefresh
		if !refreshLimit {
			if _, err := m.service.rotate(r.Context(), accountID, userID, spec, int(times+1)); err != nil {
				m.fail(w, r, err)
				return
			}
		}
	}
	view, err := m.service.ensure(r.Context(), accountID, userID, spec)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	goodsList := make([]map[string]any, 0, len(view.Keys))
	mattersList := make([]map[string]any, 0, len(view.Keys))
	for _, itemID := range view.Keys {
		item, ok := m.service.content.Item(itemID)
		if !ok || view.Stocks[itemID] <= 0 {
			continue
		}
		goodsList = append(goodsList, map[string]any{
			"key":   item.ItemID,
			"num":   1,
			"price": m.service.content.priceOf(item.ItemID, ShopMatters),
			"id":    item.ItemID,
			"name":  item.Name,
		})
		mattersList = append(mattersList, map[string]any{"id": item.ItemID, "num": 1})
	}
	balance, err := m.service.Balance(r.Context(), accountID, userID, "gongxiandian")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"yuanbao_num":     0,
		"currency_number": balance,
		"currency_name":   currencyName("gongxiandian"),
		"isRefreshLimit":  refreshLimit,
		"matters_list":    mattersList,
		"goods_list":      goodsList,
		"currencyVersion": 1,
	})
}

// mattersRefresh 记一次当日刷新, 返回已用次数。
func (s *Service) mattersRefresh(ctx context.Context, accountID string, userID int64) (int64, error) {
	day := s.gameDay()
	var times int64
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		node := stateOf(role).sub("matters")
		if asString(node["refresh_day"]) != day {
			node["refresh_day"] = day
			node["refresh_times"] = int64(0)
		}
		current := intAt(node, "refresh_times")
		if current < mattersRefresh {
			current++
			node["refresh_times"] = current
		}
		times = current
		return nil
	})
	return times, err
}

// handleBuyMatters 用师门贡献点买一件续卷货。
func (m *Module) handleBuyMatters(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	itemID, err := m.service.resolveItemID(stringParam(body, "goodsKey", "id", "itemId"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	item, ok := m.service.content.Item(itemID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: goods %q: %w", itemID, ErrUnknownItem))
		return
	}
	spec := m.service.mattersSpec()
	price := m.service.content.priceOf(item.ItemID, ShopMatters)
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "buy_matters",
		RequestKey: requestKey(accountID, userID, "buy_matters", body),
		ItemID:     item.ItemID,
		Charges:    []charge{{Currency: "gongxiandian", Amount: price}},
		Grants:     []grant{{ItemID: item.ItemID, Count: 1}},
		Prepare: func(st *roleState) error {
			return m.service.take(st, spec, item.ItemID)
		},
		Response: func(_ *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"reward":          map[string]any{"id": item.ItemID, "num": 1, "name": item.Name},
				"currencyVersion": 1,
				"msg":             "购买成功",
			}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, result.Payload)
}

// ---- 贡献点商人 ----

const (
	devoteItems    = 4
	devoteDailyCap = 4000
	// prestigeRefreshCost 是声望商人的刷新价 (元宝), 与 Python 一致。
	prestigeRefreshCost int64 = 50
)

func (s *Service) devoteSpec(typ, menpai string) shelfSpec {
	return shelfSpec{
		Scope:  "devote:" + typ + ":" + menpai,
		Period: s.gameDay(),
		Pool:   s.content.DevotePool(typ, menpai),
		N:      devoteItems,
	}
}

// roleFamily 返回角色当前门派 (师门界面商人的官方货架过滤口径)。
func roleFamily(role *roledata.Role) string {
	if role == nil {
		return "youxia"
	}
	if family, ok := role.Doc["family"].(map[string]any); ok {
		if name, _ := family["name"].(string); strings.TrimSpace(name) != "" {
			return strings.TrimSpace(name)
		}
	}
	return "youxia"
}

// devoteRefreshBaseCost 是官方 Devote::$devote_yuanbao: 刷残本基础价 50 元宝,
// 第 n 次刷新为 50*(n+1); 江湖名士每天第一次免费。
const devoteRefreshBaseCost int64 = 50

// devoteRefreshQuote 返回本次刷新所需元宝 (0=名士每日首次免费)。
func (s *Service) devoteRefreshQuote(role *roledata.Role, typ string) (int64, bool) {
	node := stateOf(role).sub("devoteRefresh")
	day := s.gameDay()
	times := int64(0)
	freeUsed := false
	if asString(node["day"]) == day {
		times = intMap(node["times"])[typ]
		freeUsed = intMap(node["free"])[typ] > 0
	}
	if stateOf(role).privilegeUntil("yueka") > s.now().Unix() && !freeUsed {
		return 0, true
	}
	return devoteRefreshBaseCost * (times + 1), false
}

func (s *Service) markDevoteRefresh(st *roleState, typ string, free bool) {
	node := st.sub("devoteRefresh")
	day := s.gameDay()
	if asString(node["day"]) != day {
		node["day"] = day
		node["times"] = map[string]any{}
		node["free"] = map[string]any{}
	}
	if free {
		// 官方名士每日首次免费刷新不计入付费刷新次数 (getMingshiFreshTime
		// 单独计数, 下一次仍是 50 元宝起步)。
		freeMap := intMap(node["free"])
		if freeMap == nil {
			freeMap = map[string]int64{}
		}
		freeMap[typ] = 1
		node["free"] = toAnyMap(freeMap)
		return
	}
	times := intMap(node["times"])
	if times == nil {
		times = map[string]int64{}
	}
	times[typ]++
	node["times"] = toAnyMap(times)
}

// handleDevoteList 返回贡献点商人货架; refresh=true 时(元宝刷新)换货并清零已售。
func (m *Module) handleDevoteList(refresh bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
		typ := stringParam(body, "type", "dtype")
		if typ == "" {
			typ = "1"
		}
		menpai := stringParam(body, "menpai", "familyId")
		role, err := m.service.roles.Load(r.Context(), accountID, userID)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		if menpai == "" || menpai == "seclusion" {
			if typ == "2" {
				menpai = "youxia"
			} else {
				menpai = roleFamily(role)
			}
		}
		orderID := stringParam(body, "order_id")
		if refresh {
			// 官方 get_devote_list_by_yuanbao 必须带 order_id。
			if orderID == "" {
				m.fail(w, r, fmt.Errorf("%w: missing order_id", ErrInvalidRequest))
				return
			}
			npc, rows, official := m.service.devoteOfficialRows(typ, menpai)
			if !official {
				m.fail(w, r, fmt.Errorf("%w: unknown menpai %q", ErrInvalidRequest, menpai))
				return
			}
			cost, free := m.service.devoteRefreshQuote(role, typ)
			nodeKey := devoteNodeKey(typ, menpai)
			day := m.service.gameDay()
			key := requestKey(accountID, userID, "get_devote_list_by_yuanbao", body)
			var charges []charge
			if cost > 0 {
				charges = []charge{{Currency: wallet.AccountCurrency, Amount: cost}}
			}
			var payload map[string]any
			result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
				Endpoint:   "get_devote_list_by_yuanbao",
				RequestKey: key,
				Charges:    charges,
				Prepare: func(st *roleState) error {
					expected, expectedFree := m.service.devoteRefreshQuote(st.role, typ)
					if expected != cost || expectedFree != free {
						return fmt.Errorf("%w: devote refresh state changed, retry", ErrInvalidRequest)
					}
					node := ensureDevoteNode(st, nodeKey, day, npc, rows)
					node["sold"] = map[string]any{}
					m.service.markDevoteRefresh(st, typ, free)
					return nil
				},
				Response: func(_ *roledata.Role, st *roleState) map[string]any {
					next, _ := m.service.devoteRefreshQuote(st.role, typ)
					return map[string]any{
						"list":     m.service.devoteOfficialListRows(st, nodeKey, day, npc, rows),
						"yuanbao":  next,
						"order_id": orderID,
					}
				},
			})
			if err != nil {
				m.fail(w, r, err)
				return
			}
			payload = result.Payload
			m.ok(w, r, payload)
			return
		}
		need, _ := m.service.devoteRefreshQuote(role, typ)
		if officialRows, official, err := m.service.DevoteOfficialList(r.Context(), accountID, userID, typ, menpai, false); err != nil {
			m.fail(w, r, err)
			return
		} else if official {
			m.ok(w, r, map[string]any{
				"list":     officialRows,
				"yuanbao":  need,
				"order_id": orderID,
			})
			return
		}
		spec := m.service.devoteSpec(typ, menpai)
		view, err := m.service.ensure(r.Context(), accountID, userID, spec)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		rows := make([]map[string]any, 0, len(view.Keys))
		for _, itemID := range view.Keys {
			devItem, isDevote := m.service.content.DevoteItem(itemID)
			item, ok := m.service.content.Item(itemID)
			if !ok && isDevote {
				item = CatalogItem{ItemID: devItem.ItemID, Name: devItem.Name, Dsc: devItem.Dsc, Unit: devItem.Unit, Price: devItem.Price}
				ok = true
			}
			if !ok {
				continue
			}
			buy := m.service.content.priceOf(item.ItemID, ShopDevote)
			sale := maxInt64(1, buy/2)
			if isDevote {
				buy = devItem.Price
				sale = devItem.Sale
				if devItem.Name != "" {
					item.Name = devItem.Name
				}
				if devItem.Dsc != "" {
					item.Dsc = devItem.Dsc
				}
				if devItem.Unit != "" {
					item.Unit = devItem.Unit
				}
			}
			stock := view.Stocks[itemID]
			status := int64(0)
			if stock <= 0 {
				status = 1
			}
			rows = append(rows, map[string]any{
				"id":        shelfNumericID(m.service.content, item.ItemID),
				"itemId":    item.ItemID,
				"name":      item.Name,
				"dsc":       item.Dsc,
				"unit":      item.Unit,
				"buyPrice":  buy,
				"salePrice": sale,
				"priceUnit": "gongxiandian",
				"type":      "秘籍残页",
				"status":    status,
				"count":     1,
				"stock":     maxInt64(0, stock),
			})
		}
		m.ok(w, r, map[string]any{
			"list":     rows,
			"yuanbao":  need,
			"order_id": orderID,
		})
	}
}

// handleDevotePoint 返回师门贡献点余额与今日领取额度。
func (m *Module) handleDevotePoint(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	balance, today, err := m.service.devoteLedger(r.Context(), accountID, userID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	hasReward := "Y"
	if today >= devoteDailyCap {
		hasReward = "N"
	}
	m.ok(w, r, map[string]any{
		"dev_point":   balance,
		"has_reward":  hasReward,
		"today_point": today,
		"daily_cap":   devoteDailyCap,
	})
}

// devoteLedger 读取贡献点余额与今日已领任务点 (05:00 换日)。
func (s *Service) devoteLedger(ctx context.Context, accountID string, userID int64) (int64, int64, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return 0, 0, err
	}
	root, _ := role.Doc[stateKey].(map[string]any)
	devote, _ := root["devote"].(map[string]any)
	today := int64(0)
	if asString(devote["day"]) == s.gameDay() {
		today = intAt(devote, "today")
	}
	balance, err := s.Balance(ctx, accountID, userID, "gongxiandian")
	if err != nil {
		return 0, 0, err
	}
	return balance, today, nil
}

// handleAddDevotePoint 发放贡献点 (请安 / 每日挑战 / 飞贼 / 师门任务)。
func (m *Module) handleAddDevotePoint(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	ptype, _ := intParam(body, "type")
	if ptype == 0 {
		m.resp.Error(w, r, 2, "类型参数为空")
		return
	}
	recordID := ""
	if raw := body["point"]; raw != nil {
		if object, ok := raw.(map[string]any); ok {
			recordID = stringParam(object, "record_id")
		}
	}
	recordID = strings.TrimSpace(recordID)
	point := int64(0)
	if raw := body["point"]; raw != nil {
		if object, ok := raw.(map[string]any); ok {
			point = intAt(object, "point")
		} else if value, ok := toInt64(raw); ok {
			point = value
		}
	}
	if point < 0 {
		point = 0
	}
	amount, err := m.service.devoteReward(r.Context(), accountID, userID, ptype, point, recordID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	balance, today, err := m.service.devoteLedger(r.Context(), accountID, userID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"get_point":    amount,
		"point":        amount,
		"msg":          fmt.Sprintf("获得%d贡献点", amount),
		"dev_point":    balance,
		"today_point":  today,
		"daily_cap":    devoteDailyCap,
		"special_time": false,
		"record_id":    recordID,
	})
}

// devoteReward 计算并发放一次贡献点。
//
// 官方每个 ptype 的数值只在原版服务端, 这里取查证过的常量:
// 请安 500 (名士 2500) / 每日挑战 20 / 飞贼 30 / 师门任务按上行点数且日封顶 4000。
func (s *Service) devoteReward(ctx context.Context, accountID string, userID int64, ptype, requested int64, recordID string) (int64, error) {
	day := s.gameDay()
	var (
		amount int64
		key    string
	)
	switch ptype {
	case 1:
		role, err := s.roles.Load(ctx, accountID, userID)
		if err != nil {
			return 0, err
		}
		amount = 500
		if stateOf(role).privilegeUntil("yueka") > s.now().Unix() {
			amount = 2500
		}
		devote := stateOf(role).sub("devote")
		// 旧存档只有 greet_day、没有 greet_paid_day。保留每日守卫，
		// 不再盲目补发整笔 2500/500，避免对已到账或已消费的旧档重复加贡献点。
		if asString(devote["greet_paid_day"]) == day || asString(devote["greet_day"]) == day {
			return 0, fmt.Errorf("shop: greeting already claimed: %w", ErrPurchaseLimit)
		}
		key = "add_devote_point|" + accountID + "|" + strconv.FormatInt(userID, 10) + "|greet|" + day
	case 2:
		amount = 20
	case 3:
		amount = 30
	case 5:
		if recordID == "" || len(recordID) > 160 {
			return 0, fmt.Errorf("%w: missing teacher task record", ErrInvalidRequest)
		}
		amount = requested
		if amount > 1200 {
			amount = 1200
		}
		key = "add_devote_point|" + accountID + "|" + strconv.FormatInt(userID, 10) + "|task|" + recordID
	default:
		return 0, fmt.Errorf("shop: unsupported devote point type %d: %w", ptype, ErrInvalidRequest)
	}
	granted := amount
	prepare := func(st *roleState) error {
		node := st.sub("devote")
		if asString(node["day"]) != day {
			node["day"] = day
			node["today"] = int64(0)
		}
		switch ptype {
		case 1:
			if asString(node["greet_day"]) == day || asString(node["greet_paid_day"]) == day {
				return fmt.Errorf("shop: greeting already claimed: %w", ErrPurchaseLimit)
			}
			node["greet_day"] = day
			node["greet_paid_day"] = day
			return nil
		case 5:
			if _, ok := node["award_"+recordID]; ok {
				return fmt.Errorf("shop: task %s already rewarded: %w", recordID, ErrPurchaseLimit)
			}
			remaining := devoteDailyCap - intAt(node, "today")
			if remaining < 0 {
				remaining = 0
			}
			if granted > remaining {
				granted = remaining
			}
			node["today"] = intAt(node, "today") + granted
			node["award_"+recordID] = int64(1)
			return nil
		default:
			return nil
		}
	}
	_, err := s.purchase(ctx, accountID, userID, purchaseRequest{
		Endpoint:   "add_devote_point",
		RequestKey: key,
		Prepare:    prepare,
		DynamicGains: func(*roleState) []charge {
			return []charge{{Currency: "gongxiandian", Amount: granted}}
		},
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"get_point": granted,
				"dev_point": role.Currency("gongxiandian"),
			}
		},
	})
	if err != nil {
		return 0, err
	}
	return granted, nil
}

// handleSettleDevote 结算贡献点商人的买/卖 (update_menpai_gongxiangdian)。
//
// points 的符号就是意图: 负=买 (扣贡献点), 正=卖 (得贡献点)。金额一律按服务端
// 商品表重算, 不采信客户端上报的价格; order_id 保证同一单只结算一次。
func (m *Module) handleSettleDevote(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	orderID := stringParam(body, "order_id", "orderid")
	if orderID == "" {
		m.fail(w, r, fmt.Errorf("%w: missing order_id", ErrInvalidRequest))
		return
	}
	points, _ := floatParam(body, "points")
	typ := stringParam(body, "type", "dtype")
	menpai := stringParam(body, "menpai", "familyId")
	payload, err := m.service.SettleDevote(r.Context(), accountID, userID, orderID,
		stringParam(body, "itemId", "itemid", "id"), points, typ, menpai)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, payload)
}

// SettleDevote 结算贡献点商人的一次买/卖。
//
// points 的符号是客户端意图: 负=买 (扣贡献点并发货), 正=卖 (得贡献点)。金额一律按
// 服务端商品表重算, 不采信客户端上报的价格; order_id 保证同一单只结算一次。
func (s *Service) SettleDevote(
	ctx context.Context,
	accountID string,
	userID int64,
	orderID, rawItemID string,
	points float64,
	typ, menpai string,
) (map[string]any, error) {
	if orderID == "" {
		return nil, fmt.Errorf("%w: missing order_id", ErrInvalidRequest)
	}
	itemID, err := s.resolveItemID(rawItemID)
	if err != nil {
		return nil, err
	}
	item, ok := s.content.Item(itemID)
	if !ok {
		return nil, fmt.Errorf("shop: goods %q: %w", itemID, ErrUnknownItem)
	}
	if typ == "" {
		typ = "1"
	}
	if menpai == "" || menpai == "seclusion" {
		if typ == "2" {
			menpai = "youxia"
		} else if role, err := s.roles.Load(ctx, accountID, userID); err == nil {
			menpai = roleFamily(role)
		} else {
			menpai = "youxia"
		}
	}
	buy := points < 0
	buyPrice := s.content.priceOf(item.ItemID, ShopDevote)
	salePrice := maxInt64(1, buyPrice/2)
	if devItem, ok := s.content.DevoteItem(item.ItemID); ok {
		buyPrice = devItem.Price
		salePrice = devItem.Sale
	}
	if npc, rows, official := s.devoteOfficialRows(typ, menpai); official {
		var matched []devoteOfficialRow
		for _, row := range rows {
			if row.ItemID == item.ItemID {
				matched = append(matched, row)
			}
		}
		if len(matched) == 0 {
			return nil, fmt.Errorf("shop: goods %q: %w", item.ItemID, ErrUnknownItem)
		}
		buyPrice = matched[0].Price
		salePrice = matched[0].Sale
		settled := buyPrice
		if !buy {
			settled = salePrice
		}
		key := devoteNodeKey(typ, menpai)
		day := s.gameDay()
		req := purchaseRequest{
			Endpoint:   "update_menpai_gongxiangdian",
			RequestKey: "update_menpai_gongxiangdian|" + accountID + "|" + strconv.FormatInt(userID, 10) + "|" + orderID,
			ItemID:     item.ItemID,
			Response: func(role *roledata.Role, _ *roleState) map[string]any {
				return map[string]any{
					"itemId":    item.ItemID,
					"points":    settled,
					"dev_point": role.Currency("gongxiandian"),
					"order_id":  orderID,
				}
			},
		}
		if buy {
			req.Charges = []charge{{Currency: "gongxiandian", Amount: buyPrice}}
			req.Grants = []grant{{ItemID: item.ItemID, Count: 1}}
			req.Prepare = func(st *roleState) error {
				_, err := takeDevoteOfficial(st, key, day, npc, rows, item.ItemID)
				if err != nil {
					return fmt.Errorf("shop: shelf %q out of stock: %w", item.ItemID, ErrOutOfStock)
				}
				return nil
			}
		} else {
			req.Consumes = []grant{{ItemID: item.ItemID, Count: 1}}
			req.Gains = []charge{{Currency: "gongxiandian", Amount: salePrice}}
		}
		result, err := s.purchase(ctx, accountID, userID, req)
		if err != nil {
			return nil, err
		}
		return result.Payload, nil
	}
	spec := s.devoteSpec(typ, menpai)

	settled := buyPrice
	if !buy {
		settled = salePrice
	}
	req := purchaseRequest{
		Endpoint:   "update_menpai_gongxiangdian",
		RequestKey: "update_menpai_gongxiangdian|" + accountID + "|" + strconv.FormatInt(userID, 10) + "|" + orderID,
		ItemID:     item.ItemID,
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"itemId":    item.ItemID,
				"points":    settled,
				"dev_point": role.Currency("gongxiandian"),
				"order_id":  orderID,
			}
		},
	}
	if buy {
		req.Charges = []charge{{Currency: "gongxiandian", Amount: buyPrice}}
		req.Grants = []grant{{ItemID: item.ItemID, Count: 1}}
		req.Prepare = func(st *roleState) error {
			return s.take(st, spec, item.ItemID)
		}
	} else {
		req.Consumes = []grant{{ItemID: item.ItemID, Count: 1}}
		req.Gains = []charge{{Currency: "gongxiandian", Amount: salePrice}}
	}
	result, err := s.purchase(ctx, accountID, userID, req)
	if err != nil {
		return nil, err
	}
	return result.Payload, nil
}

// ---- 工具 ----

// resolveItemID 把客户端上报的 id 归一成 itemId。
//
// 客户端在货架上看到的是官方条目 id (数字串), 买的时候原样回传; 目录里同时接受
// itemId 与官方条目 id, 两者都能落到同一件商品。
func (s *Service) resolveItemID(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: missing item id", ErrInvalidRequest)
	}
	if _, ok := s.content.Item(raw); ok {
		return raw, nil
	}
	if mapped := s.content.itemIDByNumericID(raw); mapped != "" {
		return mapped, nil
	}
	return "", fmt.Errorf("shop: goods %q: %w", raw, ErrUnknownItem)
}

// shelfNumericID 返回官方条目 id (缺省用 itemId, 客户端只当不透明键)。
func shelfNumericID(content *Content, itemID string) any {
	if row, ok := content.ShelfRow(itemID); ok {
		if id := intAt(row, "id"); id > 0 {
			return id
		}
	}
	return itemID
}

func blackDiscount(content *Content, itemID string) any {
	item, ok := content.Item(itemID)
	if !ok || item.Price <= 0 {
		return 1
	}
	if number, ok := toInt64(itemID); ok && number%3 == 0 {
		return 0.9
	}
	return 1
}

func traderUnlimited(index int) string {
	if index%4 == 0 {
		return "Y"
	}
	return "N"
}

// currencyName 返回官方中文币种名 (客户端 getCHAttrName 的兜底)。
func currencyName(currency string) string {
	switch currency {
	case "yuanbao":
		return "元宝"
	case "money":
		return "碎银"
	case "mingbi":
		return "冥币"
	case "gongxiandian":
		return "师门贡献点"
	case "meiyu":
		return "江湖美誉"
	case "reputation":
		return "个人功绩"
	case "donate":
		return "佳绩"
	case "renown":
		return "资历"
	case "gbpoint":
		return "师门昌盛度"
	case "sgbpoint":
		return "贡献昌盛度"
	case "yinpiao":
		return "银票"
	case "amartial":
		return "武学要领"
	case "bmartial":
		return "武学心得"
	case "cmartial":
		return "武学至极"
	case "dmartial":
		return "功法学识"
	case "canyechoice":
		return "醉仙武意"
	case "canyechoice2":
		return "醉仙武意"
	case "prewxplus":
		return "素笺武谱"
	case "jiaochangcoin":
		return "半弦"
	case "jiaozi":
		return "饺子"
	case "zongheng":
		return "纵横令"
	case "prestige":
		return "师门声望"
	default:
		return currency
	}
}
