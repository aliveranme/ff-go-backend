package shop

import (
	"errors"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// 核心 10 条商店端点的加密 HTTP 回归: 货架列表 / 购买 / 扣款 / 限购 / 幂等 /
// 卖出结算 / 门派兑换 / 功绩商店 / 储物箱 / 江湖名士。

func TestStoreShelfAndBlackMarket(t *testing.T) {
	env := newTestEnv(t)

	data := mustData(t, env.call(t, "GET", pathStoreList4, nil))
	if status, _ := data["status"].(string); status != "OPEN" {
		t.Fatalf("store status = %v, want OPEN", data["status"])
	}
	shelves, ok := data["list"].([]any)
	if !ok || len(shelves) == 0 {
		t.Fatalf("store list = %v, want non-empty array", data["list"])
	}
	if got := intAt(data, "yuanbao"); got != testYuanbao {
		t.Fatalf("store yuanbao = %d, want %d", got, testYuanbao)
	}

	first := mustData(t, env.call(t, "GET", pathBlackMarket, nil))
	rows := itemsOf(t, first["list"])
	if len(rows) != 12 {
		t.Fatalf("black market rows = %d, want 12", len(rows))
	}
	second := mustData(t, env.call(t, "GET", pathBlackMarket, nil))
	again := itemsOf(t, second["list"])
	for i := range rows {
		if rows[i]["itemId"] != again[i]["itemId"] {
			t.Fatalf("black market shelf changed: %v vs %v", rows[i]["itemId"], again[i]["itemId"])
		}
	}

	trader := mustData(t, env.call(t, "GET", "/api/v5/trader_store/laonong001", nil))
	if got := len(itemsOf(t, trader["list"])); got != 10 {
		t.Fatalf("trader shelf rows = %d, want 10", got)
	}

	goods := mustData(t, env.call(t, "GET", "/api/v5/get_goods/xiyanshui", nil))
	if goods["itemId"] != "xiyanshui" {
		t.Fatalf("get_goods itemId = %v", goods["itemId"])
	}
	if got := intAt(goods, "price"); got != env.content.mallPrice("xiyanshui") {
		t.Fatalf("get_goods price = %d, want %d", got, env.content.mallPrice("xiyanshui"))
	}
	if _, ok := goods["dsc1"]; !ok {
		t.Fatalf("get_goods payload misses dsc1: %v", goods)
	}

	packageInfo := mustData(t, env.call(t, "GET", "/api/v5/get_limit_package/libao1441", nil))
	if got := intAt(packageInfo, "buy_times"); got != 0 {
		t.Fatalf("limit package buy_times = %d, want 0", got)
	}
	if _, ok := packageInfo["list"].([]any); !ok {
		t.Fatalf("limit package list = %v, want array", packageInfo["list"])
	}
}

func TestMingbiAndTraderPurchases(t *testing.T) {
	env := newTestEnv(t)

	mingbiShelf := mustData(t, env.call(t, "POST", pathMingbiList, nil))
	rows := itemsOf(t, mingbiShelf["list"])
	if len(rows) != 8 {
		t.Fatalf("mingbi rows = %d, want 8", len(rows))
	}
	itemID, _ := rows[0]["itemId"].(string)
	price := env.content.priceOf(itemID, ShopBlack)
	beforeMingbi := env.roleCurrency(t, "mingbi")
	mustData(t, env.call(t, "POST", pathBuyMingbi, map[string]any{"id": rows[0]["id"]}))
	if got := env.roleCurrency(t, "mingbi"); got != beforeMingbi-price {
		t.Fatalf("mingbi = %d, want %d", got, beforeMingbi-price)
	}
	if got := env.roleItems(t, itemID); got != 1 {
		t.Fatalf("owned %s = %d, want 1", itemID, got)
	}

	traderShelf := mustData(t, env.call(t, "GET", "/api/v5/trader_store/laonong001", nil))
	traderRows := itemsOf(t, traderShelf["list"])
	traderItem, _ := traderRows[0]["itemId"].(string)
	traderPrice := env.content.priceOf(traderItem, ShopTrader)
	beforeYuanbao := env.yuanbao(t)
	mustData(t, env.call(t, "POST", pathBuyTrader, map[string]any{
		"npc_id":          "laonong001",
		"itemId":          traderItem,
		"client_trans_id": "trader-1",
	}))
	if got := env.yuanbao(t); got != beforeYuanbao-traderPrice {
		t.Fatalf("yuanbao = %d, want %d", got, beforeYuanbao-traderPrice)
	}
	if got := env.roleItems(t, traderItem); got != 1 {
		t.Fatalf("owned %s = %d, want 1", traderItem, got)
	}
}

func TestMaskShelfAndPurchase(t *testing.T) {
	env := newTestEnv(t)

	shelf := mustData(t, env.call(t, "GET", pathMaskList, nil))
	keys, ok := shelf["list"].([]any)
	if !ok || len(keys) != maskItems {
		t.Fatalf("mask shelf = %v, want %d entries", shelf["list"], maskItems)
	}
	itemID, _ := keys[0].(string)
	price := env.content.priceOf(itemID, ShopMask)
	before := env.roleCurrency(t, "meiyu")
	mustData(t, env.call(t, "POST", pathBuyMaskPiece, map[string]any{
		"id":       itemID,
		"order_id": "mask-1",
	}))
	if got := env.roleCurrency(t, "meiyu"); got != before-price {
		t.Fatalf("meiyu = %d, want %d", got, before-price)
	}
	if got := env.roleItems(t, itemID); got != 1 {
		t.Fatalf("owned %s = %d, want 1", itemID, got)
	}

	// 不在今日货架上的材料不能买。
	offShelf := ""
	for _, tag := range env.content.Pool(tagMask) {
		found := false
		for _, key := range keys {
			if key == tag {
				found = true
				break
			}
		}
		if !found {
			offShelf = tag
			break
		}
	}
	if offShelf != "" {
		response := env.call(t, "POST", pathBuyMaskPiece, map[string]any{"id": offShelf})
		if code := intAt(response, "errcode"); code != 1 {
			t.Fatalf("off-shelf mask errcode = %d, want 1 (%v)", code, response)
		}
	}
}

func TestWarehouseProjectionAndItemRecords(t *testing.T) {
	env := newTestEnv(t)

	data := mustData(t, env.call(t, "POST", pathCkitems, map[string]any{"ckname": "shenbing"}))
	rows := itemsOf(t, data["list"])
	if len(rows) != 1 || rows[0]["itemId"] != "sword1" {
		t.Fatalf("ckitems rows = %v, want one sword1 row", rows)
	}
	if got := intAt(rows[0], "total"); got != 2 {
		t.Fatalf("ckitems total = %d, want 2", got)
	}

	weapon := mustData(t, env.call(t, "POST", "/api/v5/throw_weapon/1/3", map[string]any{
		"data": map[string]any{"itemId": "sword1"},
	}))
	if got := intAt(weapon, "seq"); got != 1 {
		t.Fatalf("throw_weapon seq = %d, want 1", got)
	}
	history := env.call(t, "GET", pathHistoryWeap, nil)
	if code := intAt(history, "errcode"); code != 0 {
		t.Fatalf("history errcode = %d", code)
	}
	list, ok := history["data"].([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("history weapon data = %v, want one entry", history["data"])
	}

	record := mustData(t, env.call(t, "GET", "/api/v5/add_npc_record/npc200_16", nil))
	if got := intAt(record, "npc_sum"); got != 1 {
		t.Fatalf("npc_sum = %d, want 1", got)
	}
	if got := intAt(record, "add_points"); got != 10 {
		t.Fatalf("add_points = %d, want 10", got)
	}
}

func TestBuyMallGoodsSuccessAndInsufficient(t *testing.T) {
	env := newTestEnv(t)

	const itemID = "xiyanshui"
	price := env.content.mallPrice(itemID)
	if price <= 0 {
		t.Fatalf("catalog price for %s = %d, want positive", itemID, price)
	}

	data := mustData(t, env.call(t, "POST", "/api/v5/buy_goods_3/"+itemID, map[string]any{
		"quantity":        2,
		"client_trans_id": "mall-ok-1",
	}))
	if got := intAt(data, "remove_yuanbao"); got != price*2 {
		t.Fatalf("remove_yuanbao = %d, want %d", got, price*2)
	}
	if got := env.roleItems(t, itemID); got != 2 {
		t.Fatalf("owned %s = %d, want 2", itemID, got)
	}
	if got := env.yuanbao(t); got != testYuanbao-price*2 {
		t.Fatalf("yuanbao = %d, want %d", got, testYuanbao-price*2)
	}

	// 余额不足: 按 999 件结算会超过钱包余额, 必须整单拒绝且不发货。
	response := env.call(t, "POST", "/api/v5/buy_goods_3/byfenshenfu", map[string]any{
		"quantity":        999,
		"client_trans_id": "mall-poor-1",
	})
	if code := intAt(response, "errcode"); code != 1 {
		t.Fatalf("insufficient errcode = %d, want 1 (%v)", code, response)
	}
	if got := env.roleItems(t, itemID); got != 2 {
		t.Fatalf("owned %s after failed buy = %d, want 2", itemID, got)
	}
}

func TestBuyLimitPackageRespectsLimit(t *testing.T) {
	env := newTestEnv(t)

	const packageID = "libao1441"
	pkg, ok := env.content.Package(packageID)
	if !ok {
		t.Fatalf("package %s missing from content", packageID)
	}
	limit := intAt(pkg, "limit_num")
	if limit <= 0 {
		t.Fatalf("package limit = %d, want positive", limit)
	}

	over := env.call(t, "POST", "/api/v5/buy_goods_3/"+packageID, map[string]any{
		"quantity":        limit + 1,
		"client_trans_id": "pkg-over",
	})
	if code := intAt(over, "errcode"); code != 1 {
		t.Fatalf("over-limit errcode = %d, want 1 (%v)", code, over)
	}

	mustData(t, env.call(t, "POST", "/api/v5/buy_goods_3/"+packageID, map[string]any{
		"quantity":        limit,
		"client_trans_id": "pkg-ok",
	}))
	exhausted := env.call(t, "POST", "/api/v5/buy_goods_3/"+packageID, map[string]any{
		"quantity":        1,
		"client_trans_id": "pkg-again",
	})
	if code := intAt(exhausted, "errcode"); code != 1 {
		t.Fatalf("exhausted errcode = %d, want 1 (%v)", code, exhausted)
	}
}

func TestBuyMallGoodsDuplicateRequestIsReplayed(t *testing.T) {
	env := newTestEnv(t)

	const (
		itemID = "dundifu"
		trans  = "dup-1"
	)
	price := env.content.mallPrice(itemID)
	body := map[string]any{"quantity": 1, "client_trans_id": trans}

	mustData(t, env.call(t, "POST", "/api/v5/buy_goods_3/"+itemID, body))
	mustData(t, env.call(t, "POST", "/api/v5/buy_goods_3/"+itemID, body))

	if got := env.roleItems(t, itemID); got != 1 {
		t.Fatalf("owned %s = %d after duplicate, want 1", itemID, got)
	}
	if got := env.yuanbao(t); got != testYuanbao-price {
		t.Fatalf("yuanbao = %d after duplicate, want %d", got, testYuanbao-price)
	}
	key := "buy_goods_3|" + testAccount + "|42|" + trans
	if got := env.auditRows(t, key); got != 1 {
		t.Fatalf("audit rows for %q = %d, want 1", key, got)
	}

	// 同一元宝幂等键在钱包只落一笔流水。
	history, err := env.ledger.History(t.Context(), testAccount, "", 20)
	if err != nil {
		t.Fatalf("wallet history: %v", err)
	}
	debits := 0
	for _, entry := range history {
		if entry.Currency == wallet.AccountCurrency && entry.Delta < 0 {
			debits++
		}
	}
	if debits != 1 {
		t.Fatalf("yuanbao debit entries = %d, want 1", debits)
	}
}

func TestSellDevoteGoodsCreditsOnce(t *testing.T) {
	env := newTestEnv(t)

	list := mustData(t, env.call(t, "POST", pathDevoteList, map[string]any{
		"type": "1", "menpai": "youxia",
	}))
	rows := itemsOf(t, list["list"])
	if len(rows) == 0 {
		t.Fatalf("devote shelf is empty: %v", list)
	}
	itemID, _ := rows[0]["itemId"].(string)
	salePrice := maxInt64(1, env.content.priceOf(itemID, ShopDevote)/2)
	before := env.roleCurrency(t, "gongxiandian")

	payload := mustData(t, env.call(t, "POST", pathSettleDevote, map[string]any{
		"order_id": "sell-1",
		"itemId":   itemID,
		"points":   salePrice,
	}))
	if got := intAt(payload, "dev_point"); got != before+salePrice {
		t.Fatalf("dev_point = %d, want %d", got, before+salePrice)
	}
	// 同一 order_id 再上行: 不重复加钱, 但回 errcode 0。
	mustData(t, env.call(t, "POST", pathSettleDevote, map[string]any{
		"order_id": "sell-1",
		"itemId":   itemID,
		"points":   salePrice,
	}))
	if got := env.roleCurrency(t, "gongxiandian"); got != before+salePrice {
		t.Fatalf("gongxiandian after duplicate = %d, want %d", got, before+salePrice)
	}
}

func TestSectExchangeBuysCurrencyForCurrency(t *testing.T) {
	env := newTestEnv(t)

	data := mustData(t, env.call(t, "POST", pathSectExchange, map[string]any{"familyId": "shaolin"}))
	rows := itemsOf(t, data["list"])
	if len(rows) == 0 {
		t.Fatalf("exchange list is empty: %v", data)
	}
	costs := itemsOf(t, data["currencies"])
	if len(costs) != 4 {
		t.Fatalf("exchange currencies = %d, want 4", len(costs))
	}

	// 选一条已解锁、有库存的兑换项。
	var target map[string]any
	for _, row := range rows {
		if intAt(row, "state") == 1 {
			target = row
			break
		}
	}
	if target == nil {
		t.Fatalf("no unlocked exchange entry: %v", rows)
	}
	goods := target["goods"].(map[string]any)
	cost := target["cost"].(map[string]any)
	goodsCurrency, _ := goods["id"].(string)
	costCurrency, _ := cost["id"].(string)
	goodsNumber := intAt(goods, "number")
	costNumber := intAt(cost, "number")
	beforeCost := env.roleCurrency(t, costCurrency)
	beforeGoods := env.roleCurrency(t, goodsCurrency)

	mustData(t, env.call(t, "POST", pathBuySectGoods, map[string]any{
		"id":              target["id"],
		"client_trans_id": "exchange-1",
	}))
	if got := env.roleCurrency(t, costCurrency); got != beforeCost-costNumber {
		t.Fatalf("%s = %d, want %d", costCurrency, got, beforeCost-costNumber)
	}
	if got := env.roleCurrency(t, goodsCurrency); got != beforeGoods+goodsNumber {
		t.Fatalf("%s = %d, want %d", goodsCurrency, got, beforeGoods+goodsNumber)
	}

	mustData(t, env.call(t, "POST", pathBuySectGoods, map[string]any{
		"id":              target["id"],
		"client_trans_id": "exchange-1",
	}))
	if got := env.roleCurrency(t, goodsCurrency); got != beforeGoods+goodsNumber {
		t.Fatalf("%s after duplicate = %d, want %d", goodsCurrency, got, beforeGoods+goodsNumber)
	}
}

func TestMeritStoreBuyAndClaim(t *testing.T) {
	env := newTestEnv(t)

	data := mustData(t, env.call(t, "POST", pathSectMeritStore, map[string]any{"familyId": "shaolin"}))
	rows := itemsOf(t, data["list"])
	if len(rows) == 0 {
		t.Fatalf("merit shelf is empty: %v", data)
	}
	var target map[string]any
	for _, row := range rows {
		if intAt(row, "state") == 0 {
			target = row
			break
		}
	}
	if target == nil {
		t.Fatalf("no purchasable merit good: %v", rows)
	}
	goods := target["goods"].(map[string]any)
	itemID, _ := goods["id"].(string)
	number := intAt(goods, "number")

	mustData(t, env.call(t, "POST", pathBuyMeritGoods, map[string]any{"id": target["id"]}))
	mustData(t, env.call(t, "POST", pathMeritClaim, map[string]any{"id": target["id"]}))
	if got := env.roleItems(t, itemID); got != number {
		t.Fatalf("claimed %s = %d, want %d", itemID, got, number)
	}
	// 没有待领取记录时再领必须失败 (errcode 1), 不重复发货。
	response := env.call(t, "POST", pathMeritClaim, map[string]any{"id": target["id"]})
	if code := intAt(response, "errcode"); code != 1 {
		t.Fatalf("claim without purchase errcode = %d, want 1 (%v)", code, response)
	}
}

func TestStorageBoxPurchaseAndDuplicate(t *testing.T) {
	env := newTestEnv(t)

	data := mustData(t, env.call(t, "GET", "/api/v5/get_storage_box/npc001", nil))
	rows := itemsOf(t, data["list"])
	if len(rows) != len(env.content.boxes) || len(rows) == 0 {
		t.Fatalf("storage box rows = %d, want %d", len(rows), len(env.content.boxes))
	}
	if got := intAt(data, "ck_limit"); got < 30 {
		t.Fatalf("ck_limit = %d, want >= 30", got)
	}

	box := env.content.boxes[0]
	price := boxPrice(box)
	body := map[string]any{"itemId": box.ID, "client_trans_id": "box-1"}
	payload := mustData(t, env.call(t, "POST", "/api/v5/buy_storage_box", body))
	if got := intAt(payload, "remove_point"); got != price {
		t.Fatalf("remove_point = %d, want %d", got, price)
	}
	storage := itemsOf(t, payload["storage"])
	if len(storage) != 1 {
		t.Fatalf("owned storage boxes = %d, want 1", len(storage))
	}
	if got := intAt(payload, "ck_limit"); got != 30+box.AddCapacity {
		t.Fatalf("ck_limit = %d, want %d", got, 30+box.AddCapacity)
	}

	mustData(t, env.call(t, "POST", "/api/v5/buy_storage_box", body))
	if got := env.roleCurrency(t, "yinpiao"); got != 500000-price {
		t.Fatalf("yinpiao after duplicate = %d, want %d", got, 500000-price)
	}
}

func TestJhmsDescAndDailyReward(t *testing.T) {
	env := newTestEnv(t)

	desc := mustData(t, env.call(t, "GET", pathJhmsDesc, nil))
	if canBuy, _ := desc["canBuy"].(bool); canBuy {
		t.Fatalf("canBuy = true, want false (no in-app purchase channel)")
	}
	status, _ := desc["title_status"].(map[string]any)
	if got := intAt(status, "expired_time"); got != 0 {
		t.Fatalf("expired_time = %d, want 0 without privilege", got)
	}

	// 未开通名士: 领取福利必须失败。
	response := env.call(t, "POST", "/api/v5/get_reward_2/1", map[string]any{"trans_id": "r-0"})
	if code := intAt(response, "errcode"); code != 1 {
		t.Fatalf("reward without privilege errcode = %d, want 1 (%v)", code, response)
	}

	// 开通 30 天后领取: 每日货币按官方 privilege.json 发放。
	until := env.service.now().Unix() + 30*86400
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		stateOf(role).setPrivilegeUntil("yueka", until)
		return nil
	}); err != nil {
		t.Fatalf("granting privilege: %v", err)
	}
	before := env.yuanbao(t)
	payload := mustData(t, env.call(t, "POST", "/api/v5/get_reward_2/1", map[string]any{"trans_id": "r-1"}))
	granted, ok := payload["granted"].(map[string]any)
	if !ok || len(granted) == 0 {
		t.Fatalf("granted = %v, want non-empty object", payload["granted"])
	}
	if got := env.yuanbao(t); got != before+100 {
		t.Fatalf("yuanbao after reward = %d, want %d", got, before+100)
	}

	again := env.call(t, "POST", "/api/v5/get_reward_2/1", map[string]any{"trans_id": "r-2"})
	if code := intAt(again, "errcode"); code != 1 {
		t.Fatalf("second daily reward errcode = %d, want 1 (%v)", code, again)
	}
}

func TestPurchaseEngineInsufficientCurrencyIsTyped(t *testing.T) {
	env := newTestEnv(t)

	_, err := env.service.purchase(t.Context(), testAccount, testUserID, purchaseRequest{
		Endpoint: "test",
		Charges:  []charge{{Currency: "mingbi", Amount: 1 << 40}},
		Prepare:  func(*roleState) error { return nil },
		Response: func(*roledata.Role, *roleState) map[string]any { return map[string]any{} },
	})
	if !errors.Is(err, ErrInsufficientCurrency) {
		t.Fatalf("error = %v, want ErrInsufficientCurrency", err)
	}
}

// TestOfficialPatternsAreRegistered 保证 OfficialPatterns 与 Register 不漂移:
// 漏注册的路由会落回官方 unimplemented fallback, 客户端只看到"接口尚未实现"。
func TestOfficialPatternsAreRegistered(t *testing.T) {
	env := newTestEnv(t)

	patterns := env.module.OfficialPatterns()
	if len(patterns) != len(env.module.OfficialPatterns()) {
		t.Fatalf("OfficialPatterns is unstable")
	}
	seen := make(map[string]struct{}, len(patterns))
	for _, pattern := range patterns {
		if _, duplicate := seen[pattern]; duplicate {
			t.Fatalf("duplicate official pattern %q", pattern)
		}
		seen[pattern] = struct{}{}

		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Fatalf("malformed official pattern %q", pattern)
		}
		concrete := pathVariable.ReplaceAllString(path, "probe")
		request := httptest.NewRequest(method, concrete, nil)
		_, matched := env.mux.Handler(request)
		if matched != pattern {
			t.Errorf("pattern %q not registered (matched %q)", pattern, matched)
		}
	}
}

var pathVariable = regexp.MustCompile(`\{[^}]+\}`)

// TestAllRoutesSmoke 用最小请求打一遍所有已注册路由:
// 允许业务拒绝 (errcode 0/1), 但绝不允许 errcode 3 或 panic。
func TestAllRoutesSmoke(t *testing.T) {
	env := newTestEnv(t)

	for _, pattern := range env.module.OfficialPatterns() {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Fatalf("malformed official pattern %q", pattern)
		}
		concrete := pathVariable.ReplaceAllString(path, "probe")
		response := env.call(t, method, concrete, map[string]any{})
		switch code := intAt(response, "errcode"); code {
		case 0, 1, 2, -1:
		default:
			t.Errorf("%s: errcode = %d, want 0/1 (%v)", pattern, code, response)
		}
	}
}

func TestMaskLegacyBuyAlias(t *testing.T) {
	env := newTestEnv(t)
	shelf := mustData(t, env.call(t, "GET", pathMaskList, nil))
	keys, _ := shelf["list"].([]any)
	if len(keys) == 0 {
		t.Fatal("mask shelf is empty")
	}
	itemID, _ := keys[0].(string)
	before := env.roleCurrency(t, "meiyu")
	mustData(t, env.call(t, "POST", pathBuyMaskPiece1, map[string]any{
		"id": itemID, "order_id": "legacy-1",
	}))
	if got := env.roleCurrency(t, "meiyu"); got != before-env.content.priceOf(itemID, ShopMask) {
		t.Fatalf("meiyu = %d, want %d", got, before-env.content.priceOf(itemID, ShopMask))
	}
	if got := env.roleItems(t, itemID); got != 1 {
		t.Fatalf("owned %s = %d, want 1", itemID, got)
	}
}
