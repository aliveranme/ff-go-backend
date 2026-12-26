package shop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// 元宝商城 / 限时礼包 / 江湖名士 / 订单 / 交易校验。

// handleStoreList 返回元宝商城货架。
//
// 三个版本的应答体一致: 抓包里只有 get_store_list_4 的真实快照
// (assets/store.json), v2/v3 客户端读同一批字段 (status/list/yuanbao/到期时间),
// 因此共用一份货架, 不另编造 tab 结构。
func (m *Module) handleStoreList(_ int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
		if _, err := m.decodeBody(r); err != nil {
			m.fail(w, r, err)
			return
		}
		payload, err := m.service.storeShelf(r.Context(), accountID, userID)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, payload)
	}
}

// storeShelf 把官方货架快照与本角色的到期时间/余额合并。
func (s *Service) storeShelf(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	if err := s.BackfillLegacyPurchases(ctx, accountID, userID); err != nil {
		return nil, err
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	root, _ := role.Doc[stateKey].(map[string]any)
	privilege, _ := root["privilege"].(map[string]any)
	now := s.now().Unix()
	yueka := intAt(privilege, "yueka_expired_time")
	if yueka <= now {
		yueka = 0
	}
	yashi := intAt(privilege, "yashi_expired_time")
	if yashi <= now {
		yashi = 0
	}
	yuanbao, err := s.Balance(ctx, accountID, userID, wallet.AccountCurrency)
	if err != nil {
		return nil, err
	}
	payload := cloneObject(s.content.store)
	payload["status"] = "OPEN"
	payload["yueka_expired_time"] = yueka
	payload["yashi_expired_time"] = yashi
	// 限时特权道具 (包月分身符/八方游侠/掌门令) 的到期时间与一次性礼包隐藏。
	st := stateOf(role)
	if classes, ok := payload["list"].([]any); ok {
		payloadList := make([]any, 0, len(classes))
		for _, rawClass := range classes {
			class, ok := rawClass.(map[string]any)
			if !ok {
				continue
			}
			items, _ := class["items"].([]any)
			filtered := make([]any, 0, len(items))
			for _, rawItem := range items {
				item, ok := rawItem.(map[string]any)
				if !ok {
					continue
				}
				itemID := stringParam(item, "itemId")
				if giftOnceGoods[itemID] && (st.used("gift|"+itemID) > 0 || role.ItemCount(itemID) > 0) {
					continue
				}
				if _, special := privilegeGoodsDays[itemID]; special {
					if exp := intAt(st.sub("privilege"), itemID+"_expired_time"); exp > now {
						item["expired_time"] = exp
					} else {
						delete(item, "expired_time")
					}
				}
				filtered = append(filtered, item)
			}
			class["items"] = filtered
			payloadList = append(payloadList, class)
		}
		payload["list"] = payloadList
	}
	// 本服扩展商品：50 元宝兑换 500 苍黄令（解锁界面皮肤）。
	if classes, ok := payload["list"].([]any); ok {
		for _, rawClass := range classes {
			class, ok := rawClass.(map[string]any)
			if !ok || stringParam(class, "classId") != "store_goods" {
				continue
			}
			items, _ := class["items"].([]any)
			found := false
			for _, rawItem := range items {
				if item, ok := rawItem.(map[string]any); ok && stringParam(item, "itemId") == "canghuangling" {
					found = true
					break
				}
			}
			if !found {
				items = append(items, map[string]any{
					"id": 99001, "itemId": "canghuangling", "itype": 12, "inde": 0,
					"name": "苍黄令（500）", "price": 50, "number": 1,
					"dsc1": "50元宝兑换500苍黄令，可用于解锁界面皮肤。", "dsc2": "本服扩展商品",
					"share": "", "icon": "Image/UI/StoreUI/lingpai2.png", "to": 0, "from": 0, "client_exp": []any{},
				})
				class["items"] = items
			}
		}
	}
	viewingExpired, viewingRemaining := int64(0), int64(0)
	if misc, ok := role.Doc["_misc"].(map[string]any); ok {
		if viewing, ok := misc["viewing"].(map[string]any); ok {
			expired := intAt(viewing, "privilegeExpired")
			if expired > now {
				used := int64(0)
				if day, _ := viewing["day"].(string); day == s.now().Format("2006-01-02") {
					used = intAt(viewing, "privilegeUsed")
				}
				viewingExpired = expired
				viewingRemaining = 8 - used
				if viewingRemaining < 0 {
					viewingRemaining = 0
				}
			}
		}
	}
	payload["privilege_expired_time"] = viewingExpired
	yashiPoint := intAt(privilege, "yashi_welfare_point")
	if extra, ok := role.Doc["_miscextra"].(map[string]any); ok {
		if yashi, ok := extra["yashi"].(map[string]any); ok {
			if point := intAt(yashi, "point"); point > 0 {
				yashiPoint = point
			}
		}
	}
	payload["yashi_welfare_point"] = yashiPoint
	payload["privilege_remaining_watches"] = viewingRemaining
	payload["yuanbao"] = yuanbao
	return payload, nil
}

// handleGetGoods 返回单件商品详情 (get_goods / get_goods_2)。
func (m *Module) handleGetGoods(second bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		itemID, err := requireItemID(itemIDFromRequest(r, body))
		if err != nil {
			m.fail(w, r, err)
			return
		}
		payload, err := m.service.goodsPayload(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), itemID)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		if second {
			if mark, ok := body["mark"].(map[string]any); ok {
				payload["mark"] = mark
			} else {
				payload["mark"] = map[string]any{}
			}
		}
		m.ok(w, r, payload)
	}
}

// handleLimitPackage 返回官方限时礼包详情 (buy_times 用本角色真实购买次数覆盖)。
func (m *Module) handleLimitPackage(w http.ResponseWriter, r *http.Request) {
	itemID, err := requireItemID(pathSegment(r, "itemId", "item_id"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	pkg, ok := m.service.content.Package(itemID)
	if !ok {
		m.fail(w, r, fmt.Errorf("shop: limit package %q: %w", itemID, ErrUnknownItem))
		return
	}
	bought, err := m.service.packagedPurchases(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), itemID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	payload := copyObject(pkg)
	payload["buy_times"] = bought
	m.service.extendPackageWindow(payload)
	m.ok(w, r, payload)
}

// handleBuyGoods 是元宝商城购买 (buy_goods_2 / buy_goods_3), 两者共用同一结算引擎。
//
// 官方 buy_goods_2 在客户端已无调用点, 这里按同一契约 (元宝扣款 + 真发货) 实现,
// 应答字段与 buy_goods_3 一致。
func (m *Module) handleBuyGoods(endpoint string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		itemID, err := requireItemID(itemIDFromRequest(r, body))
		if err != nil {
			m.fail(w, r, err)
			return
		}
		quantity := int64(1)
		if value, ok := intParam(body, "quantity", "number", "num", "count"); ok && value > 0 {
			quantity = value
		}
		if quantity > 999 {
			quantity = 999
		}
		result, err := m.service.buyMallGoods(
			r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
			endpoint, itemID, quantity,
			requestKey(officialapi.AccountID(r), officialapi.UserID(r), endpoint, body),
		)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, result)
	}
}

// handleAppStoreList returns the recharge catalog configured for this server.
func (m *Module) handleAppStoreList(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	if len(m.rechargeCatalog) > 0 {
		discount := map[string]any{"1": 1, "2": 1, "3": 1, "4": 1}
		for _, product := range m.rechargeCatalog {
			if id, ok := product["id"]; ok {
				discount[fmt.Sprint(id)] = 1
			}
		}
		m.ok(w, r, map[string]any{
			"store_status": "OPEN",
			"list":         m.rechargeCatalog,
			"discount":     discount,
			"title":        "元宝充值",
			"time":         "",
		})
		return
	}
	m.ok(w, r, map[string]any{
		"store_status": "CLOSED",
		"list":         []any{},
		"discount":     map[string]any{"1": 1, "2": 1, "3": 1, "4": 1},
		"title":        "元宝充值",
		"time":         "",
		"errmsg":       "充值商店已关闭",
	})
}

// handleJhmsDesc 返回江湖名士面板 (官方内容层 + 本角色到期时间)。
func (m *Module) handleJhmsDesc(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	payload, err := m.service.jhmsDesc(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if len(m.rechargeCatalog) > 0 {
		// 单机/本地支付短路模式下由名士面板的「申请」按钮直接购买。
		payload["canBuy"] = true
		payload["message"] = ""
	}
	m.ok(w, r, payload)
}

// handleJhmsReward 处理名士补领 (客户端只看 errcode; 货币发放走 get_reward_2)。
func (m *Module) handleJhmsReward(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	days, _ := intParam(body, "days")
	if days < 1 {
		days = 1
	}
	if err := m.service.requirePrivilege(r.Context(), officialapi.AccountID(r), officialapi.UserID(r)); err != nil {
		if errors.Is(err, ErrNotUnlocked) {
			m.resp.Error(w, r, 1, "尚未开通江湖名士")
			return
		}
		m.fail(w, r, err)
		return
	}
	// 单机没有逐日领奖行，无法计算官方「应补领天数」；面板 not_received_days
	// 固定为 0 入口隐藏。这里明确拒绝而不是返回假成功（G2-51）。
	_, _ = days, body
	m.resp.Error(w, r, 1, "当前没有福利可以补领")
}

// handleReward2 处理名士每日福利 (get_reward_2/<event_type>)。
func (m *Module) handleReward2(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rtype := int64(1)
	if value, ok := intParam(body, "rType", "type"); ok && value != 0 {
		rtype = value
	} else if path := pathSegment(r, "event_type"); path != "" {
		if parsed, err := strconv.ParseInt(path, 10, 64); err == nil {
			rtype = parsed
		}
	}
	payload, err := m.service.claimPrivilegeReward(
		r.Context(), officialapi.AccountID(r), officialapi.UserID(r), rtype,
		stringParam(body, "trans_id", "order_id"),
		flagParam(body, "is_homeland", "isHomeland"),
	)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, payload)
}

// handleCheckFailTransaction 处理交易校验 (check_fail_transaction_2/<event_type>)。
func (m *Module) handleCheckFailTransaction(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	transID := stringParam(body, "trans_id", "transId", "order_id")
	if transID == "" {
		m.resp.Error(w, r, -1, "参数错误")
		return
	}
	state, err := m.service.transactionState(
		r.Context(), officialapi.AccountID(r), officialapi.UserID(r), transID,
	)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	switch state {
	case transactionDone, transactionOrdered:
		m.ok(w, r, map[string]any{"trans_id": transID, "transType": pathSegment(r, "event_type")})
	default:
		m.resp.Error(w, r, 1, "不存在trans_id")
	}
}

// handleBuyOrderID 生成通用订单号 (TransCheck:getTransIdFromWeb)。
func (m *Module) handleBuyOrderID(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	orderID, err := m.service.newOrder(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), "buy", nil)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"order_id": orderID})
}

// handleOrderID 生成带类型的订单号 (首充/累充)。
func (m *Module) handleOrderID(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	orderType := pathSegment(r, "type_id")
	if orderType == "" {
		orderType = stringParam(body, "orderType", "key")
	}
	if orderType == "" {
		orderType = "1"
	}
	info := make(map[string]any, len(body))
	for key, value := range body {
		switch value.(type) {
		case string, json.Number, float64, bool:
			info[key] = value
		}
	}
	orderID, err := m.service.newOrder(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), "ord"+orderType, info)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"order_id": orderID})
}

// handleRollbackOrder 回滚订单 (客户端只看 errcode)。
func (m *Module) handleRollbackOrder(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	orderType := pathSegment(r, "type_id")
	if orderType == "" {
		orderType = "1"
	}
	orderID := stringParam(body, "order_id", "orderid")
	if err := m.service.dropOrder(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), orderID); err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"order_id": orderID, "orderType": orderType})
}

// ---- 领域实现 ----

// packagedPurchases 返回本角色买过几次某限时礼包。
func (s *Service) packagedPurchases(ctx context.Context, accountID string, userID int64, itemID string) (int64, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return 0, err
	}
	return stateOf(role).used("package|" + itemID), nil
}

// goodsPayload 组装 get_goods/get_goods_2 的应答。
//
// 官方被购买弹窗 (YuanBaoPayLayer) 逐字段读 name/price/dsc1/dsc2/icon/itemId/share/discount,
// 礼包另读 limit_num/beyond/list, 因此礼包走"目录字段 + 礼包字段"合并, 不做裁剪。
func (s *Service) goodsPayload(ctx context.Context, accountID string, userID int64, itemID string) (map[string]any, error) {
	itemID = s.content.ResolveStoreItemID(itemID)
	if pkg, ok := s.content.Package(itemID); ok {
		payload := copyObject(pkg)
		s.extendPackageWindow(payload)
		payload["id"] = itemID
		payload["itemId"] = itemID
		payload["price"] = intAt(pkg, "price")
		if payload["price"] == int64(0) {
			payload["price"] = intAt(pkg, "total_price")
		}
		payload["dsc1"] = asString(pkg["desc"])
		payload["dsc2"] = ""
		payload["share"] = ""
		payload["discount"] = 1
		payload["number"] = 1
		payload["type"] = 0
		payload["unit"] = "个"
		if item, ok := s.content.Item(itemID); ok {
			payload["name"] = item.Name
			payload["icon"] = item.Icon
			payload["dsc1"] = item.Dsc
			if item.Price > 0 {
				payload["price"] = item.Price
			}
			payload["itype"] = item.IType
		}
		bought, err := s.packagedPurchases(ctx, accountID, userID, itemID)
		if err != nil {
			return nil, err
		}
		payload["buy_times"] = bought
		return payload, nil
	}

	item, err := s.mustItem(itemID)
	if err != nil {
		return nil, err
	}
	id := any(item.ItemID)
	if row, ok := s.content.ShelfRow(item.ItemID); ok {
		if shelfID := intAt(row, "id"); shelfID > 0 {
			id = shelfID
		}
	}
	payload := map[string]any{
		"id":       id,
		"itemId":   item.ItemID,
		"name":     item.Name,
		"price":    s.content.mallPrice(item.ItemID),
		"dsc1":     item.Dsc,
		"dsc2":     "",
		"icon":     item.Icon,
		"share":    "",
		"discount": 1,
		"number":   1,
		"itype":    item.IType,
		"type":     item.View,
		"unit":     item.Unit,
	}
	if _, special := privilegeGoodsDays[item.ItemID]; special {
		role, err := s.roles.Load(ctx, accountID, userID)
		if err != nil {
			return nil, err
		}
		if exp := intAt(stateOf(role).sub("privilege"), item.ItemID+"_expired_time"); exp > s.now().Unix() {
			payload["expired_time"] = exp
		}
	}
	return payload, nil
}

// buyMallGoods 结算一次元宝商城购买。
//
// 限时礼包: 按 limit_num 做账号级限购, 一次购买发放礼包 list 里的全部内容
// (官方 list 里每件的 price 是可选加价项, 本实现不建模, 见 doc.go)。
// 普通商品: 官方货架价 × 数量, 元宝扣款, 物品进背包。
func (s *Service) buyMallGoods(
	ctx context.Context,
	accountID string,
	userID int64,
	endpoint, itemID string,
	quantity int64,
	key string,
) (map[string]any, error) {
	if quantity <= 0 {
		return nil, fmt.Errorf("shop: quantity %d: %w", quantity, ErrInvalidRequest)
	}
	itemID = s.content.ResolveStoreItemID(itemID)
	if pkg, ok := s.content.Package(itemID); ok {
		price := intAt(pkg, "price")
		if price <= 0 {
			price = intAt(pkg, "total_price")
		}
		if price <= 0 {
			return nil, fmt.Errorf("shop: limit package %q has no price: %w", itemID, ErrInvalidRequest)
		}
		limit := intAt(pkg, "limit_num")
		grants, err := packageGrants(pkg)
		if err != nil {
			return nil, err
		}
		result, err := s.purchase(ctx, accountID, userID, purchaseRequest{
			Endpoint:   endpoint,
			RequestKey: key,
			ItemID:     itemID,
			Charges:    []charge{{Currency: wallet.AccountCurrency, Amount: price * quantity}},
			Grants:     grants,
			Prepare: func(st *roleState) error {
				used := st.used("package|" + itemID)
				if limit > 0 && used+quantity > limit {
					return fmt.Errorf("shop: package %q bought %d/%d: %w", itemID, used, limit, ErrPurchaseLimit)
				}
				st.addUsed("package|"+itemID, quantity)
				return nil
			},
			Response: func(role *roledata.Role, _ *roleState) map[string]any {
				return map[string]any{
					"special_reward": map[string]any{},
					"total_yuanbao":  role.Currency(wallet.AccountCurrency),
					"remove_yuanbao": price * quantity,
					"activity":       map[string]any{},
					"itemId":         itemID,
					"quantity":       quantity,
				}
			},
		})
		if err != nil {
			return nil, err
		}
		return result.Payload, nil
	}

	if itemID == "canghuangling" {
		const price = int64(50)
		const amount = int64(500)
		result, err := s.purchase(ctx, accountID, userID, purchaseRequest{
			Endpoint:   endpoint,
			RequestKey: key,
			ItemID:     itemID,
			Charges:    []charge{{Currency: wallet.AccountCurrency, Amount: price * quantity}},
			Gains:      []charge{{Currency: "canghuangling", Amount: amount * quantity}},
			Response: func(role *roledata.Role, _ *roleState) map[string]any {
				return map[string]any{
					"special_reward": map[string]any{},
					"total_yuanbao":  role.Currency(wallet.AccountCurrency),
					"remove_yuanbao": price * quantity,
					"activity":       map[string]any{},
					"itemId":         itemID,
					"quantity":       quantity,
					"canghuangling":  role.Currency("canghuangling"),
				}
			},
		})
		if err != nil {
			return nil, err
		}
		return result.Payload, nil
	}
	item, err := s.mustItem(itemID)
	if err != nil {
		return nil, err
	}
	price := s.content.mallPrice(item.ItemID)
	if days, special := privilegeGoodsDays[item.ItemID]; special {
		result, err := s.purchase(ctx, accountID, userID, purchaseRequest{
			Endpoint:   endpoint,
			RequestKey: key,
			ItemID:     item.ItemID,
			Charges:    []charge{{Currency: wallet.AccountCurrency, Amount: price * quantity}},
			Prepare: func(st *roleState) error {
				node := st.sub("privilege")
				base := max(intAt(node, item.ItemID+"_expired_time"), s.now().Unix())
				node[item.ItemID+"_expired_time"] = base + days*quantity*86400
				if key != "" {
					st.sub("privilegeSettled")[key] = int64(1)
				}
				return nil
			},
			Response: func(role *roledata.Role, st *roleState) map[string]any {
				return map[string]any{
					"special_reward": map[string]any{},
					"total_yuanbao":  role.Currency(wallet.AccountCurrency),
					"remove_yuanbao": price * quantity,
					"activity":       map[string]any{},
					"itemId":         item.ItemID,
					"quantity":       quantity,
					"expired_time":   intAt(st.sub("privilege"), item.ItemID+"_expired_time"),
				}
			},
		})
		if err != nil {
			return nil, err
		}
		return result.Payload, nil
	}
	once := giftOnceGoods[item.ItemID]
	result, err := s.purchase(ctx, accountID, userID, purchaseRequest{
		Endpoint:   endpoint,
		RequestKey: key,
		ItemID:     item.ItemID,
		Charges:    []charge{{Currency: wallet.AccountCurrency, Amount: price * quantity}},
		Grants:     []grant{{ItemID: item.ItemID, Count: quantity}},
		Prepare: func(st *roleState) error {
			if !once {
				return nil
			}
			if quantity != 1 {
				return fmt.Errorf("shop: gift %q quantity %d: %w", item.ItemID, quantity, ErrPurchaseLimit)
			}
			if st.used("gift|"+item.ItemID) > 0 || st.role.ItemCount(item.ItemID) > 0 {
				return fmt.Errorf("shop: gift %q already bought: %w", item.ItemID, ErrPurchaseLimit)
			}
			st.addUsed("gift|"+item.ItemID, 1)
			return nil
		},
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"special_reward": map[string]any{},
				"total_yuanbao":  role.Currency(wallet.AccountCurrency),
				"remove_yuanbao": price * quantity,
				"activity":       map[string]any{},
				"itemId":         item.ItemID,
				"quantity":       quantity,
			}
		},
	})
	if err != nil {
		return nil, err
	}
	return result.Payload, nil
}

// packageGrants 展开礼包内容为发货清单。
func packageGrants(pkg map[string]any) ([]grant, error) {
	rawList, ok := pkg["list"].([]any)
	if !ok || len(rawList) == 0 {
		return nil, fmt.Errorf("shop: limit package has no contents: %w", ErrInvalidRequest)
	}
	out := make([]grant, 0, len(rawList))
	for _, entry := range rawList {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		itemID := stringParam(object, "itemId")
		if itemID == "" {
			continue
		}
		count := intAt(object, "number")
		if count <= 0 {
			count = 1
		}
		out = append(out, grant{ItemID: itemID, Count: count})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("shop: limit package contents are empty: %w", ErrInvalidRequest)
	}
	return out, nil
}

// jhmsDesc 返回官方名士面板 + 本角色到期时间。
func (s *Service) jhmsDesc(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st := stateOf(role)
	payload := copyObject(s.content.privilege)
	status, _ := payload["title_status"].(map[string]any)
	status = copyObject(status)
	until := st.privilegeUntil("yueka")
	if until <= s.now().Unix() {
		until = 0
	}
	status["expired_time"] = until
	payload["title_status"] = status
	// 没有支付渠道: 官方那条路是应用商店内购回调, 本服务端不实现, 因此不谎称可买。
	payload["canBuy"] = false
	payload["message"] = "本服不提供内购支付；江湖名士身份由元宝商城/活动发放。"
	payload["status"] = "OPEN"
	payload["errmsg"] = ""
	return payload, nil
}

// requirePrivilege 校验角色当前是否持有有效江湖名士身份。
func (s *Service) requirePrivilege(ctx context.Context, accountID string, userID int64) error {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return err
	}
	if stateOf(role).privilegeUntil("yueka") <= s.now().Unix() {
		return fmt.Errorf("shop: yueka not active: %w", ErrNotUnlocked)
	}
	return nil
}

// claimPrivilegeReward 发放名士每日福利。
//
// 货币数量取自官方 privilege.json 的 title_receive_per_day; 同一游戏日只发一次,
// trans_id 命中收据直接回放。rType != 1 时只做订单核销 (官方原语义)。
func (s *Service) claimPrivilegeReward(
	ctx context.Context,
	accountID string,
	userID int64,
	rtype int64,
	transID string,
	homeland bool,
) (map[string]any, error) {
	if rtype != 1 {
		if transID == "" {
			return map[string]any{"trans_id": "", "state": 7}, nil
		}
		role, err := s.roles.Load(ctx, accountID, userID)
		if err != nil {
			return nil, err
		}
		st := stateOf(role)
		if _, ok := st.order(transID); !ok {
			return map[string]any{"trans_id": transID, "state": 7}, nil
		}
		if err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
			stateOf(role).dropOrder(transID)
			return nil
		}); err != nil {
			return nil, err
		}
		return map[string]any{"trans_id": transID}, nil
	}

	day := s.gameDay()
	all, err := s.privilegeGains(homeland)
	if err != nil {
		return nil, err
	}
	var (
		gains   []charge
		yuanbao int64
	)
	for _, gain := range all {
		if gain.Currency == wallet.AccountCurrency {
			yuanbao += gain.Amount
			continue
		}
		gains = append(gains, gain)
	}
	key := ""
	if transID != "" {
		key = "get_reward_2|" + accountID + "|" + strconv.FormatInt(userID, 10) + "|" + transID
	}
	result, err := s.purchase(ctx, accountID, userID, purchaseRequest{
		Endpoint:      "get_reward_2",
		RequestKey:    key,
		Gains:         gains,
		CreditYuanbao: yuanbao,
		// 官方 title_extra_rights「每日可领取一把掘金铲」+ itemId:{juejinchan:1}；
		// 客户端只本地 TransCheck 入包，服务端真实记一份物品（G3-61）。
		Grants: []grant{{ItemID: "juejinchan", Count: 1}},
		Prepare: func(st *roleState) error {
			if st.privilegeUntil("yueka") <= s.now().Unix() {
				return fmt.Errorf("shop: yueka not active: %w", ErrNotUnlocked)
			}
			node := st.sub("privilege")
			if asString(node["daily_day"]) != day {
				node["daily_day"] = day
				node["daily_claimed"] = int64(0)
			}
			if intAt(node, "daily_claimed") != 0 {
				return fmt.Errorf("shop: daily privilege reward already claimed for %s: %w", day, ErrPurchaseLimit)
			}
			node["daily_claimed"] = int64(1)
			return nil
		},
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			granted := make(map[string]any, len(all))
			for _, g := range gains {
				granted[g.Currency] = map[string]any{
					"value": g.Amount,
					"count": role.Currency(g.Currency),
				}
			}
			if yuanbao > 0 {
				granted[wallet.AccountCurrency] = map[string]any{
					"value": yuanbao,
					"count": role.Currency(wallet.AccountCurrency),
				}
			}
			return map[string]any{
				"trans_id": transID,
				"state":    0,
				"granted":  granted,
			}
		},
	})
	if err != nil {
		return nil, err
	}
	return result.Payload, nil
}

// privilegeGains 读官方名士福利数量。
func (s *Service) privilegeGains(homeland bool) ([]charge, error) {
	per, _ := s.content.privilege["title_receive_per_day"].(map[string]any)
	if per == nil {
		return nil, fmt.Errorf("shop: privilege snapshot has no daily rewards: %w", ErrInvalidRequest)
	}
	out := make([]charge, 0, 4)
	for _, currency := range []string{"yuanbao", "money", "meiyu", "yinpiao"} {
		if amount := intAt(per, currency); amount > 0 {
			out = append(out, charge{Currency: currency, Amount: amount})
		}
	}
	if homeland && intAt(per, "yinpiao") <= 0 {
		out = append(out, charge{Currency: "yinpiao", Amount: 100})
	}
	return out, nil
}

// transactionState 是 check_fail_transaction_2 的三种结果。
type transactionState int

const (
	transactionMissing transactionState = iota
	transactionDone
	transactionOrdered
)

// transactionState 查客户端交易号: 收据=已完成, 订单=待核销, 其它=不存在。
func (s *Service) transactionState(ctx context.Context, accountID string, userID int64, transID string) (transactionState, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return transactionMissing, err
	}
	st := stateOf(role)
	if st.hasTransaction(transID) {
		return transactionDone, nil
	}
	if _, ok := st.order(transID); ok {
		return transactionOrdered, nil
	}
	return transactionMissing, nil
}

// newOrder 生成订单号并落盘。
func (s *Service) newOrder(ctx context.Context, accountID string, userID int64, orderType string, info map[string]any) (string, error) {
	var orderID string
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		orderID = fmt.Sprintf("%s-%d-%d", orderType, s.now().UnixNano()%1_000_000, st.nextSeq())
		var extra map[string]any
		if len(info) > 0 {
			extra = map[string]any{"info": info}
		}
		st.putOrder(orderID, orderType, s.now().Unix(), extra)
		return nil
	})
	if err != nil {
		return "", err
	}
	return orderID, nil
}

// dropOrder 删除订单 (不存在也算成功, 与官方 errcode 0 一致)。
func (s *Service) dropOrder(ctx context.Context, accountID string, userID int64, orderID string) error {
	if orderID == "" {
		return nil
	}
	return s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		stateOf(role).dropOrder(orderID)
		return nil
	})
}

// hasTransaction 在收据里按交易号后缀查找。
func (s *roleState) hasTransaction(transID string) bool {
	if transID == "" {
		return false
	}
	receipts := mapAt(s.root, "receipts")
	for key := range receipts {
		if strings.HasSuffix(key, "|"+transID) {
			return true
		}
	}
	return false
}

// BackfillLegacyPurchases 回放 shop_purchases 里的历史购买：
// 旧版本没有为包月分身符/八方游侠/掌门令写到期时间，也没记一次性礼包限购。
// v2 会从完整购买流水重算这三个特权的到期时间，修复早期回放与未标记的新购买叠加问题。
func (s *Service) BackfillLegacyPurchases(ctx context.Context, accountID string, userID int64) error {
	if s == nil || s.store == nil || s.store.db == nil {
		return nil
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return nil
		}
		return err
	}
	marker := int64(0)
	version := int64(0)
	if root, ok := role.Doc[stateKey].(map[string]any); ok {
		marker = intAt(root, "audit_seq")
		version = intAt(root, "audit_backfill_version")
	}
	rows, err := s.store.PurchasesAfter(ctx, accountID, userID, marker)
	if err != nil {
		return err
	}
	if version >= 2 && len(rows) == 0 {
		return nil
	}
	allRows, err := s.store.PurchasesAfter(ctx, accountID, userID, 0)
	if err != nil {
		return err
	}
	special := map[string]bool{}
	if version < 2 {
		for _, row := range allRows {
			if _, ok := privilegeGoodsDays[row.ItemID]; ok {
				special[row.ItemID] = true
			}
		}
	}
	settledMap := map[string]int64{}
	if root, ok := role.Doc[stateKey].(map[string]any); ok {
		if raw, ok := root["privilegeSettled"].(map[string]any); ok {
			for k := range raw {
				settledMap[k] = 1
			}
		}
	}
	for _, row := range rows {
		if _, ok := privilegeGoodsDays[row.ItemID]; ok {
			if _, done := settledMap[row.RequestKey]; !done {
				special[row.ItemID] = true
			}
		}
	}
	return s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		privilege := st.sub("privilege")
		settled := st.sub("privilegeSettled")
		for itemID := range special {
			days := privilegeGoodsDays[itemID]
			expiry := int64(0)
			for _, row := range allRows {
				if row.ItemID != itemID {
					continue
				}
				quantity := row.Quantity
				if quantity <= 0 {
					quantity = 1
				}
				expiry = max(expiry, row.CreatedAt.Unix()) + days*quantity*86400
			}
			if expiry > 0 {
				privilege[itemID+"_expired_time"] = expiry
			}
		}
		maxSeq := intAt(st.root, "audit_seq")
		for _, row := range allRows {
			if _, ok := privilegeGoodsDays[row.ItemID]; ok && row.RequestKey != "" {
				settled[row.RequestKey] = int64(1)
			}
			if giftOnceGoods[row.ItemID] && st.used("gift|"+row.ItemID) == 0 {
				st.addUsed("gift|"+row.ItemID, 1)
			}
			if row.Seq > maxSeq {
				maxSeq = row.Seq
			}
		}
		st.root["audit_seq"] = maxSeq
		if version < 2 {
			st.root["audit_backfill_version"] = int64(2)
		}
		return nil
	})
}

// BackfillAllLegacyPurchases 在服务启动时回放全部角色的旧商城购买。
func (s *Service) BackfillAllLegacyPurchases(ctx context.Context) error {
	if s == nil || s.store == nil || s.store.db == nil {
		return nil
	}
	buyers, err := s.store.Buyers(ctx)
	if err != nil {
		return err
	}
	for _, buyer := range buyers {
		if err := s.BackfillLegacyPurchases(ctx, buyer.AccountID, buyer.UserID); err != nil {
			s.log.WarnContext(ctx, "backfilling legacy shop purchases", "account", buyer.AccountID, "user", buyer.UserID, "err", err)
		}
	}
	return nil
}

// copyObject 浅拷贝一个 JSON 对象。
// privilegeGoodsDays 是商城售卖的限时特权道具: itemID → 天数。
// 客户端 StoreLayer 的 specialItem 表按 expired_time 显示剩余时间，
// check_goods_valid 也按同一到期时间判断特权是否生效。
var privilegeGoodsDays = map[string]int64{
	"byfenshenfu": 30,
	"yuhuiling":   14,
	"shimenbuff1": 30,
}

// giftOnceGoods 是只能购买一次的新手/实名礼包。
var giftOnceGoods = map[string]bool{
	"xinshoulibao1":   true,
	"fangchenmigift1": true,
}

// extendPackageWindow 让离线单机中的限时礼包不因官方快照里的旧 end_time 被客户端判成已下架。
func (s *Service) extendPackageWindow(payload map[string]any) {
	end := intAt(payload, "end_time")
	now := s.now().Unix()
	if end > 0 && end <= now {
		payload["end_time"] = now + 30*86400
	}
}

func cloneObject(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = cloneValue(value)
	}
	return out
}

func cloneValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneObject(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneValue(item)
		}
		return out
	default:
		return value
	}
}

func copyObject(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}
