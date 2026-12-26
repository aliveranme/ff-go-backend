package shop

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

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

	// get_ckitems_list 读 economy 仓库 `_economy.warehouse` 同一份账。
	data := mustData(t, env.call(t, "POST", pathCkitems, map[string]any{"ckname": "shenbing"}))
	rows := itemsOf(t, data["list"])
	if len(rows) != 1 || rows[0]["itemId"] != "sword1" {
		t.Fatalf("ckitems rows = %v, want one sword1 row", rows)
	}
	if got := intAt(rows[0], "total"); got != 2 {
		t.Fatalf("ckitems total = %d, want 2", got)
	}
	if got := intAt(data, "ver"); got != 2 {
		t.Fatalf("ckitems ver = %d, want 2", got)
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
	salePrice := intAt(rows[0], "salePrice")
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.AddItem(itemID, 1)
		return nil
	}); err != nil {
		t.Fatalf("seed sell item: %v", err)
	}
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
	if got := env.roleItems(t, itemID); got != 0 {
		t.Fatalf("sold item count = %d, want 0 (atomic consume)", got)
	}
}

func TestSellDevoteRequiresOwnedItemAndBlocksDifferentOrderReplay(t *testing.T) {
	env := newTestEnv(t)
	list := mustData(t, env.call(t, "POST", pathDevoteList, map[string]any{
		"type": "1", "menpai": "youxia",
	}))
	rows := itemsOf(t, list["list"])
	itemID, _ := rows[0]["itemId"].(string)
	salePrice := intAt(rows[0], "salePrice")
	before := env.roleCurrency(t, "gongxiandian")

	// 背包没有该物品：即使换 order_id 也不能凭空卖出。
	fail := env.call(t, "POST", pathSettleDevote, map[string]any{
		"order_id": "sell-no-item", "itemId": itemID, "points": salePrice,
	})
	if intAt(fail, "errcode") == 0 {
		t.Fatalf("sell without owned item succeeded: %v", fail)
	}
	if got := env.roleCurrency(t, "gongxiandian"); got != before {
		t.Fatalf("gongxiandian after failed sell = %d, want %d", got, before)
	}

	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.AddItem(itemID, 1)
		return nil
	}); err != nil {
		t.Fatalf("seed sell item: %v", err)
	}
	mustData(t, env.call(t, "POST", pathSettleDevote, map[string]any{
		"order_id": "sell-once", "itemId": itemID, "points": salePrice,
	}))
	if got := env.roleItems(t, itemID); got != 0 {
		t.Fatalf("item count after sell = %d, want 0", got)
	}
	// 不同 order_id 再卖同一件：背包已空，必须拒绝且不再加币。
	second := env.call(t, "POST", pathSettleDevote, map[string]any{
		"order_id": "sell-twice", "itemId": itemID, "points": salePrice,
	})
	if intAt(second, "errcode") == 0 {
		t.Fatalf("second sell with new order_id succeeded: %v", second)
	}
	if got := env.roleCurrency(t, "gongxiandian"); got != before+salePrice {
		t.Fatalf("gongxiandian after second sell = %d, want %d", got, before+salePrice)
	}
}

func TestAddDevotePointGreetingCreditsRoleSave(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.SetInt("gongxiandian", 0)
		delete(role.Doc, "_shop")
		return nil
	}); err != nil {
		t.Fatalf("reset role: %v", err)
	}
	before := env.roleCurrency(t, "gongxiandian")
	resp := mustData(t, env.call(t, "POST", "/api/v5/add_devote_point", map[string]any{"type": 1, "point": 0}))
	if got := intAt(resp, "get_point"); got != 500 {
		t.Fatalf("greeting get_point = %d, want 500: %v", got, resp)
	}
	if got := env.roleCurrency(t, "gongxiandian"); got != before+500 {
		t.Fatalf("gongxiandian after greeting = %d, want %d", got, before+500)
	}
	again := env.call(t, "POST", "/api/v5/add_devote_point", map[string]any{"type": 1, "point": 0})
	if intAt(again, "errcode") == 0 {
		t.Fatalf("second greeting succeeded: %v", again)
	}
}

func TestAddDevotePointLegacyGreetingNoDoublePay(t *testing.T) {
	cases := []struct {
		name     string
		balance  int64
		receipts map[string]any
	}{
		{name: "credit_survived", balance: 2500},
		{name: "credit_spent", balance: 0, receipts: map[string]any{
			"buy_prestige_goods|legacy|buy-1": map[string]any{
				"endpoint": "buy_prestige_goods",
				"payload":  map[string]any{"point": 2340, "price": 160},
			},
		}},
		{name: "credit_lost_no_blanket_regrant", balance: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			day := env.service.gameDay()
			if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
				role.SetInt("gongxiandian", tc.balance)
				shop := map[string]any{
					"devote": map[string]any{"day": day, "greet_day": day},
				}
				if tc.receipts != nil {
					shop["receipts"] = tc.receipts
				}
				role.Doc["_shop"] = shop
				return nil
			}); err != nil {
				t.Fatalf("seed legacy greeting: %v", err)
			}
			again := env.call(t, "POST", "/api/v5/add_devote_point", map[string]any{"type": 1, "point": 0})
			if intAt(again, "errcode") == 0 {
				t.Fatalf("legacy greeting was regranted: %v", again)
			}
			if got := env.roleCurrency(t, "gongxiandian"); got != tc.balance {
				t.Fatalf("gongxiandian after legacy attempt = %d, want %d", got, tc.balance)
			}
		})
	}
}

func TestAllSectMerchantsUseOfficialFixedShelvesAndBuy(t *testing.T) {
	env := newTestEnv(t)
	families := []string{
		"baituoshan", "dali", "emei", "gaibang", "guanfu", "gumu", "haijing", "huashan",
		"jinqianbang", "kongtong", "kunlun", "luoyue", "mingjiao", "mizong", "murong",
		"quanzhen", "riyueshenjiao", "shaolin", "tangmen", "taohuadao", "tianjingmen",
		"tianshan", "tiezhang", "wudang", "wudu", "xingxiu", "yongyelou", "youming",
	}
	for index, family := range families {
		if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
			role.Doc["family"] = map[string]any{"name": family, "level": int64(1)}
			return nil
		}); err != nil {
			t.Fatalf("setting family %s: %v", family, err)
		}
		list := mustData(t, env.call(t, "POST", pathDevoteList, map[string]any{
			"type": "1", "menpai": family,
		}))
		rows := itemsOf(t, list["list"])
		if len(rows) == 0 {
			t.Fatalf("%s devote shelf is empty: %v", family, list)
		}
		// Docs 116: 峨眉固定货架 13 件，不再是旧的四抽残页。
		if family == "emei" && len(rows) != 13 {
			t.Fatalf("emei devote shelf rows = %d, want 13", len(rows))
		}
		for _, row := range rows {
			itemID, _ := row["itemId"].(string)
			if itemID == "" || intAt(row, "buyPrice") <= 0 {
				t.Fatalf("%s merchant row malformed: %v", family, row)
			}
			if got := asString(row["priceUnit"]); got != "gongxiandian" {
				t.Fatalf("%s merchant priceUnit = %q, want gongxiandian", family, got)
			}
		}
		itemID, _ := rows[0]["itemId"].(string)
		price := intAt(rows[0], "buyPrice")
		before := env.roleItems(t, itemID)
		// 复刻 SalesLayer: update_menpai_gongxiangdian 只上行 order_id/itemId/points/orderInfo。
		mustData(t, env.call(t, "POST", pathSettleDevote, map[string]any{
			"order_id":  fmt.Sprintf("sect-buy-%d", index),
			"itemId":    itemID,
			"points":    -float64(price),
			"orderInfo": map[string]any{"type": "buy", "itemId": itemID, "price": price, "count": 1},
		}))
		if got := env.roleItems(t, itemID); got != before+1 {
			t.Fatalf("%s bought %s count = %d, want %d", family, itemID, got, before+1)
		}
	}
}

func TestCanghuanglingExtensionStoreItem(t *testing.T) {
	env := newTestEnv(t)
	shelf := mustData(t, env.call(t, "GET", "/api/v5/get_store_list_4", nil))
	found := false
	for _, rawClass := range shelf["list"].([]any) {
		class, _ := rawClass.(map[string]any)
		if class == nil || class["classId"] != "store_goods" {
			continue
		}
		for _, rawItem := range class["items"].([]any) {
			item, _ := rawItem.(map[string]any)
			if item != nil && item["itemId"] == "canghuangling" {
				found = true
				if intAt(item, "price") != 50 {
					t.Fatalf("canghuangling price = %v, want 50", item["price"])
				}
			}
		}
	}
	if !found {
		t.Fatal("store does not expose canghuangling extension item")
	}
	before := env.yuanbao(t)
	bought := mustData(t, env.call(t, "POST", "/api/v5/buy_goods_3/canghuangling", map[string]any{
		"quantity": 1, "client_trans_id": "canghuangling-test",
	}))
	if got := intAt(bought, "remove_yuanbao"); got != 50 {
		t.Fatalf("remove_yuanbao = %d, want 50", got)
	}
	if got := env.yuanbao(t); got != before-50 {
		t.Fatalf("yuanbao = %d, want %d", got, before-50)
	}
	if got := env.roleCurrency(t, "canghuangling"); got != 500 {
		t.Fatalf("canghuangling = %d, want 500", got)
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
	claimed := mustData(t, env.call(t, "POST", pathMeritClaim, map[string]any{"id": target["id"]}))
	goodsOut, _ := claimed["goods"].(map[string]any)
	if goodsOut["id"] != itemID || intAt(goodsOut, "number") != number {
		t.Fatalf("claimed goods = %v, want %s x%d", claimed["goods"], itemID, number)
	}
	// G7-296: 客户端 doReward 本地入包, 服务端不重复 Grants 造成双发。
	if got := env.roleItems(t, itemID); got != 0 {
		t.Fatalf("server-side claimed %s = %d, want 0 (client applies locally)", itemID, got)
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
	if got := env.roleItems(t, "juejinchan"); got != 1 {
		t.Fatalf("juejinchan after reward = %d, want 1 (daily extra right)", got)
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

func TestMallSpecialPrivilegesAndOnceGifts(t *testing.T) {
	env := newTestEnv(t)
	now := time.Now().Unix()

	// 包月分身符 / 八方游侠 / 掌门令：服务端记到期时间，货架与购买响应都下发 expired_time。
	days := map[string]int64{"byfenshenfu": 30, "yuhuiling": 14, "shimenbuff1": 30}
	for itemID, wantDays := range days {
		data := mustData(t, env.call(t, "POST", "/api/v5/buy_goods_3/"+itemID, map[string]any{
			"quantity":        1,
			"client_trans_id": "priv-" + itemID,
		}))
		expired := intAt(data, "expired_time")
		if expired < now+wantDays*86400-120 || expired > now+wantDays*86400+120 {
			t.Fatalf("%s expired_time = %d, want ~%d days", itemID, expired, wantDays)
		}
		if got := env.roleItems(t, itemID); got != 0 {
			t.Fatalf("%s should be virtual privilege, bag count = %d", itemID, got)
		}
	}

	shelf := mustData(t, env.call(t, "GET", pathStoreList4, nil))
	for itemID := range days {
		row := findShelfItem(t, shelf, itemID)
		if row == nil {
			t.Fatalf("shelf missing %s", itemID)
		}
		if intAt(row, "expired_time") <= now {
			t.Fatalf("shelf %s expired_time = %v, want future", itemID, row["expired_time"])
		}
	}

	// 新手礼包 / 实名认证礼：限购一次，购买后从货架消失且不能再次购买。
	for _, itemID := range []string{"xinshoulibao1", "fangchenmigift1"} {
		if findShelfItem(t, shelf, itemID) == nil {
			t.Fatalf("shelf missing %s before purchase", itemID)
		}
		mustData(t, env.call(t, "POST", "/api/v5/buy_goods_3/"+itemID, map[string]any{
			"quantity":        1,
			"client_trans_id": "gift-" + itemID,
		}))
		after := mustData(t, env.call(t, "GET", pathStoreList4, nil))
		if findShelfItem(t, after, itemID) != nil {
			t.Fatalf("purchased gift %s still on shelf", itemID)
		}
		again := env.call(t, "POST", "/api/v5/buy_goods_3/"+itemID, map[string]any{
			"quantity":        1,
			"client_trans_id": "gift-again-" + itemID,
		})
		if code := intAt(again, "errcode"); code != 1 {
			t.Fatalf("second %s purchase errcode = %d, want 1 (%v)", itemID, code, again)
		}
	}

	// 官方快照里的礼包 end_time 已过期；单机应答必须延长，避免客户端提示已下架。
	for _, path := range []string{"/api/v5/get_limit_package/libao1441", "/api/v5/get_goods/libao1441"} {
		payload := mustData(t, env.call(t, "GET", path, nil))
		if intAt(payload, "end_time") <= now {
			t.Fatalf("%s end_time = %v, want future", path, payload["end_time"])
		}
	}
}

func findShelfItem(t *testing.T, shelf map[string]any, itemID string) map[string]any {
	t.Helper()
	classes, _ := shelf["list"].([]any)
	for _, rawClass := range classes {
		class, _ := rawClass.(map[string]any)
		items, _ := class["items"].([]any)
		for _, rawItem := range items {
			item, _ := rawItem.(map[string]any)
			if item["itemId"] == itemID {
				return item
			}
		}
	}
	return nil
}

func TestBackfillLegacyPurchases(t *testing.T) {
	env := newTestEnv(t)
	created := time.Now().Add(-time.Hour)
	for _, row := range []PurchaseRecord{
		{AccountID: testAccount, UserID: 42, RequestKey: "legacy-yuhuiling", Endpoint: "buy_goods_3", ItemID: "yuhuiling", Quantity: 1, CreatedAt: created},
		{AccountID: testAccount, UserID: 42, RequestKey: "legacy-byfenshenfu", Endpoint: "buy_goods_3", ItemID: "byfenshenfu", Quantity: 2, CreatedAt: created},
		{AccountID: testAccount, UserID: 42, RequestKey: "legacy-xinshou", Endpoint: "buy_goods_3", ItemID: "xinshoulibao1", Quantity: 1, CreatedAt: created},
	} {
		if err := env.audit.Record(t.Context(), row); err != nil {
			t.Fatalf("recording legacy purchase: %v", err)
		}
	}
	if err := env.service.BackfillLegacyPurchases(t.Context(), testAccount, 42); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	shelf := mustData(t, env.call(t, "GET", pathStoreList4, nil))
	yuhui := findShelfItem(t, shelf, "yuhuiling")
	wantYuhui := created.Unix() + 14*86400
	if got := intAt(yuhui, "expired_time"); got < wantYuhui-2 || got > wantYuhui+2 {
		t.Fatalf("backfilled yuhuiling = %d, want %d", got, wantYuhui)
	}
	clone := findShelfItem(t, shelf, "byfenshenfu")
	wantClone := created.Unix() + 2*30*86400
	if got := intAt(clone, "expired_time"); got < wantClone-2 || got > wantClone+2 {
		t.Fatalf("backfilled byfenshenfu x2 = %d, want %d", got, wantClone)
	}
	if findShelfItem(t, shelf, "xinshoulibao1") != nil {
		t.Fatalf("legacy purchased newbie gift still on shelf")
	}

	// 二次回放必须幂等，不重复加天数。
	if err := env.service.BackfillLegacyPurchases(t.Context(), testAccount, 42); err != nil {
		t.Fatalf("second backfill: %v", err)
	}
	again := mustData(t, env.call(t, "GET", pathStoreList4, nil))
	if got := intAt(findShelfItem(t, again, "yuhuiling"), "expired_time"); got != intAt(yuhui, "expired_time") {
		t.Fatalf("backfill not idempotent: %d vs %d", got, intAt(yuhui, "expired_time"))
	}
}

func TestBackfillRepairsDoubleCountedPrivileges(t *testing.T) {
	env := newTestEnv(t)
	created := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, row := range []PurchaseRecord{
		{AccountID: testAccount, UserID: 42, RequestKey: "old-bf", Endpoint: "buy_goods_3", ItemID: "byfenshenfu", Quantity: 1, CreatedAt: created},
		{AccountID: testAccount, UserID: 42, RequestKey: "new-bf", Endpoint: "buy_goods_3", ItemID: "byfenshenfu", Quantity: 0, CreatedAt: created.Add(10 * time.Minute)},
	} {
		if err := env.audit.Record(t.Context(), row); err != nil {
			t.Fatalf("recording purchase: %v", err)
		}
	}
	if err := env.roles.Update(t.Context(), testAccount, 42, func(role *roledata.Role) error {
		privilege := stateOf(role).sub("privilege")
		privilege["byfenshenfu_expired_time"] = created.Add(90 * 24 * time.Hour).Unix()
		return nil
	}); err != nil {
		t.Fatalf("seed privilege: %v", err)
	}
	if err := env.service.BackfillLegacyPurchases(t.Context(), testAccount, 42); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	shelf := mustData(t, env.call(t, "GET", pathStoreList4, nil))
	got := intAt(findShelfItem(t, shelf, "byfenshenfu"), "expired_time")
	want := created.Add(60 * 24 * time.Hour).Unix()
	if got < want-2 || got > want+2 {
		t.Fatalf("repaired byfenshenfu expiry = %d, want %d", got, want)
	}
}

func TestOfficialMerchantStoresAndPrestige(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, 42, func(role *roledata.Role) error {
		role.Doc["bmartial"] = int64(5000)
		role.Doc["canyechoice"] = int64(5000)
		role.Doc["gongxiandian"] = int64(5000)
		role.Doc["prestige"] = int64(1000)
		return nil
	}); err != nil {
		t.Fatalf("seeding merchant currencies: %v", err)
	}

	// 鸩羽山叶宏: 官方 22zhenyucynpc 货架 10038 的 12 件本门残页，bmartial 结算。
	shelf := mustData(t, env.call(t, "POST", "/api/v5/get_merchant_store_list", map[string]any{
		"merchantId": "22zhenyucynpc", "isRefresh": 0, "currencyVersion": 1, "dataVer": 1,
	}))
	goodsList, ok := shelf["goodsList"].([]any)
	if !ok || len(goodsList) != 12 {
		t.Fatalf("22zhenyucynpc goodsList = %v, want 12 official rows", shelf["goodsList"])
	}
	first := goodsList[0].(map[string]any)
	if first["goodsId"] != "500221" || first["priceUnit"] != "bmartial" || intAt(first, "price") != 280 {
		t.Fatalf("first official shelf row = %v", first)
	}
	bought := mustData(t, env.call(t, "POST", "/api/v5/buy_merchant_goods", map[string]any{
		"merchantId":      "22zhenyucynpc",
		"goodsList":       []any{map[string]any{"storeId": "654", "count": 1}},
		"recordList":      map[string]any{},
		"currencyVersion": 1, "dataVer": 1,
	}))
	items, _ := bought["goodsList"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != "500221" {
		t.Fatalf("bought goodsList = %v", bought["goodsList"])
	}
	if got := env.roleItems(t, "budongjinchancanye"); got != 1 {
		t.Fatalf("budongjinchancanye = %d, want 1", got)
	}
	if got := env.roleCurrency(t, "bmartial"); got != 5000-280 {
		t.Fatalf("bmartial = %d, want %d", got, 5000-280)
	}

	// 秦辰: 25cyshopzhenyushan 官方货架 10006，canyechoice 结算。
	shelf = mustData(t, env.call(t, "POST", "/api/v5/get_merchant_store_list", map[string]any{
		"merchantId": "25cyshopzhenyushan", "isRefresh": 0, "currencyVersion": 1, "dataVer": 1,
	}))
	rows, _ := shelf["goodsList"].([]any)
	if len(rows) != 26 {
		t.Fatalf("25cyshopzhenyushan goodsList = %d, want 26", len(rows))
	}

	// 鸩羽山声望商人: shengwang15 仅出售官方本门四档残页。
	prestige := mustData(t, env.call(t, "POST", "/api/v5/get_prestige_goods", map[string]any{
		"npc_id": "shengwang15", "is_refresh": "N",
	}))
	prows, _ := prestige["list"].([]any)
	if len(prows) != 4 {
		t.Fatalf("shengwang15 list = %v, want 4 family items", prestige["list"])
	}
	firstID := prows[0].(map[string]any)["itemId"]
	if firstID != "baituoshan1" {
		t.Fatalf("first prestige item = %v, want baituoshan1", firstID)
	}
	mustData(t, env.call(t, "POST", "/api/v5/buy_prestige_goods", map[string]any{
		"npc_id": "shengwang15", "itemId": firstID, "client_trans_id": "prestige-1",
	}))
	if got := env.roleItems(t, "baituoshan1"); got != 1 {
		t.Fatalf("baituoshan1 = %d, want 1", got)
	}
}

func TestAutoBuyDundifuResolvesShoplistNumericID(t *testing.T) {
	env := newTestEnv(t)
	goods := mustData(t, env.call(t, "GET", "/api/v5/get_goods/300143", nil))
	if got := asString(goods["itemId"]); got != "dundifu" {
		t.Fatalf("get_goods/300143 itemId = %q, want dundifu", got)
	}
	if got := intAt(goods, "price"); got != 10 {
		t.Fatalf("dundifu price = %d, want 10", got)
	}
	buy := mustData(t, env.call(t, "POST", "/api/v5/buy_goods_3/300143", map[string]any{
		"id": "300143", "itemId": "300143", "quantity": 1, "client_trans_id": "dundifu-buy-1",
	}))
	if got := asString(buy["itemId"]); got != "dundifu" {
		t.Fatalf("buy 300143 itemId = %q, want dundifu", got)
	}
	if got := env.roleItems(t, "dundifu"); got != 1 {
		t.Fatalf("dundifu item count = %d, want 1", got)
	}
}

func TestThrowWeaponValidationAndBuriedLimit(t *testing.T) {
	env := newTestEnv(t)

	// type/index 必须同时落在 1..3；缺 index 的路由参数为 0。
	for _, path := range []string{
		"/api/v5/throw_weapon/4/1",
		"/api/v5/throw_weapon/0/1",
		"/api/v5/throw_weapon/1",
		"/api/v5/throw_weapon/1/4",
	} {
		response := env.call(t, "POST", path, map[string]any{"data": map[string]any{"itemId": "sword1"}})
		if code := intAt(response, "errcode"); code != 1 {
			t.Fatalf("%s errcode = %d, want 1 (%v)", path, code, response)
		}
	}

	first := env.call(t, "POST", "/api/v5/throw_weapon/1/2", map[string]any{
		"data": map[string]any{"itemId": "sword1"},
	})
	if code := intAt(first, "errcode"); code != 0 {
		t.Fatalf("first buried weapon errcode = %d (%v)", code, first)
	}
	duplicate := env.call(t, "POST", "/api/v5/throw_weapon/1/3", map[string]any{
		"data": map[string]any{"itemId": "sword2"},
	})
	if code := intAt(duplicate, "errcode"); code != 1 || duplicate["errmsg"] != "当前土堆已埋藏过武器" {
		t.Fatalf("duplicate buried = %v, want errcode 1 buried message", duplicate)
	}
	// type=2/3 不受土堆唯一限制。
	for _, path := range []string{"/api/v5/throw_weapon/2/1", "/api/v5/throw_weapon/3/1"} {
		if response := env.call(t, "POST", path, map[string]any{
			"data": map[string]any{"itemId": "sword2"},
		}); intAt(response, "errcode") != 0 {
			t.Fatalf("%s errcode = %d (%v)", path, intAt(response, "errcode"), response)
		}
	}
	history := env.call(t, "GET", pathHistoryWeap, nil)
	list, _ := history["data"].([]any)
	if len(list) != 3 {
		t.Fatalf("history entries = %d, want 3 (%v)", len(list), history)
	}
}

func TestJhmsMissedRewardFailsExplicitly(t *testing.T) {
	env := newTestEnv(t)
	until := env.service.now().Unix() + 30*86400
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		stateOf(role).setPrivilegeUntil("yueka", until)
		return nil
	}); err != nil {
		t.Fatalf("granting privilege: %v", err)
	}
	response := env.call(t, "POST", "/api/v5/get_jhms_reward", map[string]any{"days": 3, "trans_id": "miss-1"})
	if code := intAt(response, "errcode"); code != 1 {
		t.Fatalf("get_jhms_reward errcode = %d, want 1 (%v)", code, response)
	}
}
