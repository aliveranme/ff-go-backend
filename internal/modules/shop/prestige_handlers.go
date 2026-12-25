package shop

import (
	"fmt"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// 声望商人: 官方 MemberIntimacy::getSwGoods / buySwGoods。
// 每个门派只出售 family/goodsShelfConfig goodsshelf=0 中本门四档残页；
// 价格取 official reputation 列，扣师门贡献点 (gongxiandian)。

func prestigeStateNode(st *roleState, npc string) map[string]any {
	root := mapAt(st.root, "prestigeMerchant")
	node := mapAt(root, npc)
	mapAt(node, "bought")
	return node
}

func (m *Module) handleNewPrestigeGoods(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	npc := npcIDFromRequest(r, body)
	if npc == "" {
		m.fail(w, r, fmt.Errorf("%w: missing npc_id", ErrInvalidRequest))
		return
	}
	family, _, ok := m.service.content.PrestigeFamilyForNPC(npc)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: prestige merchant %q: %w", npc, ErrUnknownItem))
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	role, err := m.service.roles.Load(r.Context(), accountID, userID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	st := stateOf(role)
	node := prestigeStateNode(st, npc)
	refreshCount := int64Value(node["refresh"])
	remove := int64(0)
	nextCost := int64(0)
	if refreshCount >= 1 {
		nextCost = min(int64(200), refreshCount*50)
	}
	if flagParam(body, "is_refresh", "isRefresh") {
		remove = nextCost
		if remove > 0 {
			if _, err := m.service.spendYuanbao(r.Context(), accountID, userID, "get_prestige_goods",
				remove, requestKey(accountID, userID, "get_prestige_goods", body)); err != nil {
				m.fail(w, r, err)
				return
			}
		}
		if err := m.service.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
			n := prestigeStateNode(stateOf(role), npc)
			n["refresh"] = int64Value(n["refresh"]) + 1
			return nil
		}); err != nil {
			m.fail(w, r, err)
			return
		}
		refreshCount++
		nextCost = min(int64(200), refreshCount*50)
	}
	bought := mapAt(node, "bought")
	list := make([]map[string]any, 0, len(family.Items))
	for _, item := range family.Items {
		list = append(list, map[string]any{
			"id":     item.ShelfID,
			"itemId": item.ItemID,
			"name":   item.Name,
			"price":  item.Price,
			"unit":   "gongxiandian",
			"needSw": int64(0),
			"time":   item.Stock,
			"total":  item.Stock,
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
	yuanbao, err := m.service.Balance(r.Context(), accountID, userID, wallet.AccountCurrency)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	_ = bought
	m.ok(w, r, map[string]any{
		"list":         list,
		"point":        point,
		"unit":         "gongxiandian",
		"shengwang":    shengwang,
		"title":        false,
		"next_yuanbao": nextCost,
		"remove":       remove,
		"yuanbao":      yuanbao,
	})
}

func (m *Module) handleNewBuyPrestige(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	npc := npcIDFromRequest(r, body)
	if npc == "" {
		m.fail(w, r, fmt.Errorf("%w: missing npc_id", ErrInvalidRequest))
		return
	}
	itemID := stringParam(body, "itemId", "id")
	if itemID == "" {
		m.fail(w, r, fmt.Errorf("%w: missing itemId", ErrInvalidRequest))
		return
	}
	family, _, ok := m.service.content.PrestigeFamilyForNPC(npc)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: prestige merchant %q: %w", npc, ErrUnknownItem))
		return
	}
	var item *PrestigeItem
	for i := range family.Items {
		if family.Items[i].ItemID == itemID || family.Items[i].ShelfID == itemID {
			item = &family.Items[i]
			break
		}
	}
	if item == nil {
		m.fail(w, r, fmt.Errorf("shop: prestige item %q not in %s shelf: %w", itemID, npc, ErrUnknownItem))
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	transID := requestKey(accountID, userID, "buy_prestige_goods", body)
	if transID == "" {
		transID = fmt.Sprintf("prestige|%s|%d|%s|%s", accountID, userID, npc, item.ItemID)
	}
	result, err := m.service.purchase(r.Context(), accountID, userID, purchaseRequest{
		Endpoint:   "buy_prestige_goods",
		RequestKey: transID,
		ItemID:     item.ItemID,
		Charges:    []charge{{Currency: "gongxiandian", Amount: item.Price}},
		Grants:     []grant{{ItemID: item.ItemID, Count: 1}},
		Prepare: func(st *roleState) error {
			node := prestigeStateNode(st, npc)
			bought := mapAt(node, "bought")
			used := int64Value(bought[item.ItemID])
			if item.Stock > 0 && used >= item.Stock {
				return fmt.Errorf("shop: prestige item %q sold out: %w", item.ItemID, ErrOutOfStock)
			}
			bought[item.ItemID] = used + 1
			return nil
		},
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"itemId":    item.ItemID,
				"price":     item.Price,
				"unit":      "gongxiandian",
				"point":     role.Currency("gongxiandian"),
				"shengwang": role.Currency("prestige"),
			}
		},
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, result.Payload)
}
