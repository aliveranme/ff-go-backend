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
	payload := copyObject(s.content.store)
	payload["status"] = "OPEN"
	payload["yueka_expired_time"] = yueka
	payload["yashi_expired_time"] = yashi
	payload["privilege_expired_time"] = maxInt64(yueka, yashi)
	payload["yashi_welfare_point"] = intAt(privilege, "yashi_welfare_point")
	payload["privilege_remaining_watches"] = intAt(privilege, "privilege_remaining_watches")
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
		m.ok(w, r, map[string]any{
			"store_status": "OPEN",
			"list":         m.rechargeCatalog,
			"discount":     map[string]any{"1": 1, "2": 1, "3": 1, "4": 1},
			"title":        "单机充值",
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
	m.ok(w, r, map[string]any{
		"trans_id": stringParam(body, "trans_id", "order_id"),
		"days":     days,
	})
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
	if pkg, ok := s.content.Package(itemID); ok {
		payload := copyObject(pkg)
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
	return map[string]any{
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
	}, nil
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

	item, err := s.mustItem(itemID)
	if err != nil {
		return nil, err
	}
	price := s.content.mallPrice(item.ItemID)
	result, err := s.purchase(ctx, accountID, userID, purchaseRequest{
		Endpoint:   endpoint,
		RequestKey: key,
		ItemID:     item.ItemID,
		Charges:    []charge{{Currency: wallet.AccountCurrency, Amount: price * quantity}},
		Grants:     []grant{{ItemID: item.ItemID, Count: quantity}},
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

// copyObject 浅拷贝一个 JSON 对象。
func copyObject(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}
