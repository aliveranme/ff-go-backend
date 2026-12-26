package shop

import (
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestGrantGoodRoutesCurrencyAndProp(t *testing.T) {
	env := newTestEnv(t)
	err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		if err := env.service.grantGood(role, "amartial", 100); err != nil {
			return err
		}
		if err := env.service.grantGood(role, "chuangzuodaoju003", 2); err != nil {
			return err
		}
		env.service.grantGood(role, "sword2", 3)
		return nil
	})
	if err != nil {
		t.Fatalf("grantGood update: %v", err)
	}
	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	if got := role.Currency("amartial"); got != 100 {
		t.Fatalf("amartial = %d, want 100", got)
	}
	if got := role.ItemCount("amartial"); got != 0 {
		t.Fatalf("currency good amartial leaked into items = %d", got)
	}
	misc, _ := role.Doc["_misc"].(map[string]any)
	props, _ := misc["prop"].(map[string]any)
	if got := intAt(props, "chuangzuodaoju003"); got != 2 {
		t.Fatalf("_misc.prop chuangzuodaoju003 = %d, want 2", got)
	}
	if got := role.ItemCount("sword2"); got != 3 {
		t.Fatalf("sword2 = %d, want 3", got)
	}
}

func TestMerchantCurrencyGoodsGrantedAsCurrency(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.SetInt("amartial", 1000)
		return nil
	}); err != nil {
		t.Fatalf("seeding amartial: %v", err)
	}

	list := mustData(t, env.call(t, "POST", pathMerchantList, map[string]any{
		"merchantId": "22breakyichusrnpc02",
	}))
	rows := itemsOf(t, list["goodsList"])
	var storeID string
	for _, row := range rows {
		if asString(row["storeId"]) == "1" {
			storeID = "1"
			break
		}
	}
	if storeID == "" {
		t.Fatalf("merchant shelf missing store 1: %v", rows)
	}
	beforeMoney := env.roleCurrency(t, "money")
	mustData(t, env.call(t, "POST", pathBuyMerchant, map[string]any{
		"merchantId": "22breakyichusrnpc02",
		"goodsList":  []any{map[string]any{"storeId": "1", "count": 1}},
	}))
	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	if got := role.Currency("amartial"); got != 1000-120 {
		t.Fatalf("amartial = %d, want 880", got)
	}
	if got := role.Currency("money"); got != beforeMoney+10000 {
		t.Fatalf("money = %d, want %d", got, beforeMoney+10000)
	}
	if got := role.ItemCount("money"); got != 0 {
		t.Fatalf("money item stack = %d, want 0", got)
	}
}

func TestMattersShelfFiltersBreakthroughItemsAndGrantsCurrency(t *testing.T) {
	env := newTestEnv(t)
	data := mustData(t, env.call(t, "POST", pathMattersInfo, map[string]any{"type": 1}))
	rows := itemsOf(t, data["goods_list"])
	if len(rows) == 0 {
		t.Fatalf("matters shelf is empty: %v", data)
	}
	first := rows[0]
	itemID := asString(first["id"])
	key := asString(first["key"])
	if !strings.HasPrefix(itemID, "skillUpItem") {
		t.Fatalf("matters shelf row is not a breakthrough item: %v", first)
	}
	mustData(t, env.call(t, "POST", pathBuyMatters, map[string]any{"goodsKey": key}))
	if got := env.roleCurrency(t, itemID); got != 1 {
		t.Fatalf("%s after matters buy = %d, want 1", itemID, got)
	}
	if got := env.roleItems(t, itemID); got != 0 {
		t.Fatalf("%s leaked into item stacks = %d", itemID, got)
	}
	// 已售出的货架行不能再买。
	response := env.call(t, "POST", pathBuyMatters, map[string]any{"goodsKey": key})
	if code := intAt(response, "errcode"); code != 1 {
		t.Fatalf("second matters buy errcode = %d, want 1 (%v)", code, response)
	}
}

func TestBlackMarketRejectsOffShelfGoods(t *testing.T) {
	env := newTestEnv(t)
	shelf := mustData(t, env.call(t, "GET", pathBlackMarket, nil))
	rows := itemsOf(t, shelf["list"])
	onShelf := map[string]bool{}
	for _, row := range rows {
		onShelf[asString(row["itemId"])] = true
	}
	off := ""
	for _, itemID := range env.content.Pool(tagBlack) {
		if !onShelf[itemID] {
			off = itemID
			break
		}
	}
	if off == "" {
		t.Fatalf("no off-shelf black market item found")
	}
	response := env.call(t, "POST", pathBuyBlack, map[string]any{
		"goodsInfo": []any{map[string]any{"itemId": off, "number": 1}},
	})
	if code := intAt(response, "errcode"); code != 1 {
		t.Fatalf("off-shelf black market buy errcode = %d, want 1 (%v)", code, response)
	}
	if got := env.yuanbao(t); got != testYuanbao {
		t.Fatalf("yuanbao after rejected black buy = %d, want %d", got, testYuanbao)
	}
}

func TestMeritRefreshPreservesWeeklyBoughtAndRejectsUnclaimed(t *testing.T) {
	env := newTestEnv(t)
	data := mustData(t, env.call(t, "POST", pathSectMeritStore, map[string]any{"familyId": "shaolin"}))
	rows := itemsOf(t, data["list"])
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
	mustData(t, env.call(t, "POST", pathBuyMeritGoods, map[string]any{"id": target["id"]}))

	// 有已购未领商品时刷新必须被拒。
	rejected := env.call(t, "POST", pathSectMeritStore, map[string]any{
		"familyId": "shaolin", "isRefresh": true,
	})
	if code := intAt(rejected, "errcode"); code != 1 {
		t.Fatalf("refresh with unclaimed errcode = %d, want 1 (%v)", code, rejected)
	}
	mustData(t, env.call(t, "POST", pathMeritClaim, map[string]any{"id": target["id"]}))

	before := env.yuanbao(t)
	refreshed := mustData(t, env.call(t, "POST", pathSectMeritStore, map[string]any{
		"familyId": "shaolin", "isRefresh": true,
	}))
	if got := env.yuanbao(t); got != before-100 {
		t.Fatalf("yuanbao after merit refresh = %d, want %d", got, before-100)
	}
	if got := intAt(refreshed, "buyTimes"); got != 1 {
		t.Fatalf("buyTimes after refresh = %d, want 1 (weekly count preserved)", got)
	}
}

func TestSectExchangeCurrenciesIncludeNameAndNumber(t *testing.T) {
	env := newTestEnv(t)
	data := mustData(t, env.call(t, "POST", pathSectExchange, map[string]any{"familyId": "shaolin"}))
	rows := itemsOf(t, data["currencies"])
	if len(rows) == 0 {
		t.Fatalf("currencies empty: %v", data)
	}
	for _, row := range rows {
		if asString(row["name"]) == "" {
			t.Fatalf("currency row missing name: %v", row)
		}
		if _, ok := row["number"]; !ok {
			t.Fatalf("currency row missing number: %v", row)
		}
	}
}

func TestMeritTierReadsTeacherBuildLevel(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc["_teacherBuild"] = map[string]any{
			"builds": map[string]any{"109": map[string]any{"lv": int64(2)}},
		}
		return nil
	}); err != nil {
		t.Fatalf("seeding teacher build: %v", err)
	}
	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	if got := env.service.meritTier(role); got != "101" {
		t.Fatalf("meritTier = %q, want 101", got)
	}
}

func TestDevoteRefreshChargesOfficialCostAndUsesRoleFamily(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc["family"] = map[string]any{"name": "shaolin"}
		return nil
	}); err != nil {
		t.Fatalf("seeding family: %v", err)
	}

	// 默认 menpai 取角色门派, 首次刷新 50 元宝, 第二次 100 元宝。
	list := mustData(t, env.call(t, "POST", pathDevoteList, map[string]any{"type": "1"}))
	if got := intAt(list, "yuanbao"); got != 50 {
		t.Fatalf("devote list need yuanbao = %d, want 50", got)
	}
	noOrder := env.call(t, "POST", pathDevoteRefresh, map[string]any{"type": "1"})
	if code := intAt(noOrder, "errcode"); code != 1 {
		t.Fatalf("refresh without order_id errcode = %d, want 1", code)
	}
	first := mustData(t, env.call(t, "POST", pathDevoteRefresh, map[string]any{
		"type": "1", "order_id": "dev-refresh-1",
	}))
	if got := intAt(first, "yuanbao"); got != 100 {
		t.Fatalf("next devote refresh cost = %d, want 100", got)
	}
	if got := env.yuanbao(t); got != testYuanbao-50 {
		t.Fatalf("yuanbao after first devote refresh = %d, want %d", got, testYuanbao-50)
	}
	// 同一 order_id 重放不二次扣款。
	mustData(t, env.call(t, "POST", pathDevoteRefresh, map[string]any{
		"type": "1", "order_id": "dev-refresh-1",
	}))
	if got := env.yuanbao(t); got != testYuanbao-50 {
		t.Fatalf("yuanbao after replay = %d, want %d", got, testYuanbao-50)
	}
	mustData(t, env.call(t, "POST", pathDevoteRefresh, map[string]any{
		"type": "1", "order_id": "dev-refresh-2",
	}))
	if got := env.yuanbao(t); got != testYuanbao-150 {
		t.Fatalf("yuanbao after second devote refresh = %d, want %d", got, testYuanbao-150)
	}
}

func TestDevoteRefreshFreeForYuekaFirstDaily(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc["_shop"] = map[string]any{
			"privilege": map[string]any{"yueka_expired_time": env.service.now().Add(48 * time.Hour).Unix()},
		}
		return nil
	}); err != nil {
		t.Fatalf("seeding yueka: %v", err)
	}
	first := mustData(t, env.call(t, "POST", pathDevoteRefresh, map[string]any{
		"type": "1", "menpai": "shaolin", "order_id": "dev-free-1",
	}))
	if got := env.yuanbao(t); got != testYuanbao {
		t.Fatalf("yuanbao after free yueka refresh = %d, want %d", got, testYuanbao)
	}
	if got := intAt(first, "yuanbao"); got != 50 {
		t.Fatalf("next cost after free refresh = %d, want 50", got)
	}
}

func TestMeritTierChangePreservesPendingClaim(t *testing.T) {
	env := newTestEnv(t)
	data := mustData(t, env.call(t, "POST", pathSectMeritStore, map[string]any{"familyId": "shaolin"}))
	rows := itemsOf(t, data["list"])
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
	mustData(t, env.call(t, "POST", pathBuyMeritGoods, map[string]any{"id": target["id"]}))

	// 天宝斋升级 -> 货架档位变化, 已购待领商品必须仍然出现在列表且可领取。
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc["_teacherBuild"] = map[string]any{
			"builds": map[string]any{"109": map[string]any{"lv": int64(2)}},
		}
		return nil
	}); err != nil {
		t.Fatalf("updating teacher build: %v", err)
	}
	after := mustData(t, env.call(t, "POST", pathSectMeritStore, map[string]any{"familyId": "shaolin"}))
	pending := false
	for _, row := range itemsOf(t, after["list"]) {
		if asString(row["id"]) == asString(target["id"]) && intAt(row, "state") == 1 {
			pending = true
			break
		}
	}
	if !pending {
		t.Fatalf("pending merit claim lost after tier change: %v", after["list"])
	}
	if got := intAt(after, "buyTimes"); got != 1 {
		t.Fatalf("buyTimes after tier change = %d, want 1", got)
	}
	mustData(t, env.call(t, "POST", pathMeritClaim, map[string]any{"id": target["id"]}))
}
