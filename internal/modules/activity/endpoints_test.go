package activity

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestSutraBuyAndClaim(t *testing.T) {
	env := newTestEnv(t)

	panel := mustData(t, env.call(t, "POST", "/api/v5/get_sutra_pavilion_list", nil))
	rows, ok := panel["list"].([]any)
	if !ok || len(rows) == 0 {
		t.Fatalf("list = %v, want non-empty array", panel["list"])
	}
	var target map[string]any
	for _, raw := range rows {
		row := raw.(map[string]any)
		if number(row["state"]) == 0 && number(row["stock"]) > 0 && number(row["price"]) > 0 {
			target = row
			break
		}
	}
	if target == nil {
		t.Fatal("no purchasable sutra row")
	}
	id := number(target["id"])
	goodsID := strParam(target, "goodsId")
	numberValue := number(target["number"])
	good, ok := env.content().storeGood(goodsID)
	if !ok {
		t.Fatalf("goods %q missing from store snapshot", goodsID)
	}

	buy := mustData(t, env.call(t, "POST", "/api/v5/buy_sutra_pavilion_goods",
		map[string]any{"rewardId": id}))
	if got := number(buy["buy_times"]); got != 1 {
		t.Fatalf("buy_times = %d, want 1", got)
	}
	if got := env.item(t, good.ItemID); got != 0 {
		t.Fatalf("item granted before claim: %q = %d", good.ItemID, got)
	}

	claim := mustData(t, env.call(t, "POST", "/api/v5/get_sutra_pavilion_goods",
		map[string]any{"rewardId": id}))
	reward, ok := claim["reward"].(map[string]any)
	if !ok || strParam(reward, "id") != goodsID {
		t.Fatalf("claim reward = %v, want goods id %q", claim["reward"], goodsID)
	}
	if got := env.item(t, good.ItemID); got != numberValue {
		t.Fatalf("item %q = %d, want %d", good.ItemID, got, numberValue)
	}

	mustErr(t, env.call(t, "POST", "/api/v5/get_sutra_pavilion_goods",
		map[string]any{"rewardId": id}), codeBusiness)
	mustErr(t, env.call(t, "POST", "/api/v5/buy_sutra_pavilion_goods",
		map[string]any{"rewardId": id}), codeBusiness)
}

func TestDailyTaskClaimAndDuplicate(t *testing.T) {
	env := newTestEnv(t)

	added := mustData(t, env.call(t, "POST", "/api/v5/add_daily_task_point",
		map[string]any{"task_id": "qiandao"}))
	if got := number(added["addPoint"]); got != 10 {
		t.Fatalf("addPoint = %d, want 10", got)
	}
	again := mustData(t, env.call(t, "POST", "/api/v5/add_daily_task_point",
		map[string]any{"task_id": "qiandao"}))
	if got := number(again["addPoint"]); got != 0 {
		t.Fatalf("duplicate addPoint = %d, want 0", got)
	}
	mustData(t, env.call(t, "POST", "/api/v5/add_daily_task_point",
		map[string]any{"task_id": "mengjing"}))
	mustErr(t, env.call(t, "POST", "/api/v5/add_daily_task_point",
		map[string]any{"task_id": "nope"}), codeBusiness)

	panel := mustData(t, env.call(t, "GET", "/api/v5/get_daily_task_list", nil))
	if got := number(panel["daily_point"]); got != 80 {
		t.Fatalf("daily_point = %d, want 80", got)
	}
	chests, ok := panel["reward_list"].([]any)
	if !ok || len(chests) == 0 {
		t.Fatalf("reward_list = %v", panel["reward_list"])
	}
	first := chests[0].(map[string]any)
	if got := number(first["state"]); got != 1 {
		t.Fatalf("first chest state = %d, want 1", got)
	}
	rid := number(first["rid"])

	claim := mustData(t, env.call(t, "POST", "/api/v5/get_daily_task_reward",
		map[string]any{"rid": rid}))
	rewards, ok := claim["reward"].([]any)
	if !ok || len(rewards) == 0 {
		t.Fatalf("claim reward = %v", claim["reward"])
	}
	entry := rewards[0].(map[string]any)
	good, ok := env.content().storeGood(strParam(entry, "id"))
	if !ok {
		t.Fatalf("reward goods %q missing", entry["id"])
	}
	assertOwned(t, env, good.ItemID)

	mustErr(t, env.call(t, "POST", "/api/v5/get_daily_task_reward",
		map[string]any{"rid": rid}), codeBusiness)
}

func TestToastDrinkAndClaim(t *testing.T) {
	env := newTestEnv(t)

	drink := mustData(t, env.call(t, "POST", "/api/v5/toast_qian",
		map[string]any{"number": 10}))
	if got := number(drink["baiduo"]); got != 10 {
		t.Fatalf("baiduo = %d, want 10", got)
	}
	if got := env.currency(t, "canyechoice"); got != 700 {
		t.Fatalf("canyechoice = %d, want 700", got)
	}

	panel := mustData(t, env.call(t, "GET", "/api/v5/get_toast_reward_list", nil))
	if got := number(panel["personal_count"]); got != 10 {
		t.Fatalf("personal_count = %d, want 10", got)
	}
	tiers := panel["list"].([]any)
	first := tiers[0].(map[string]any)
	if got := number(first["state"]); got != 1 {
		t.Fatalf("tier 1 state = %d, want 1", got)
	}
	rid := number(first["rid"])
	giftID := number(first["gift_ids"].([]any)[0])

	claim := mustData(t, env.call(t, "POST", "/api/v5/get_toast_reward",
		map[string]any{"rewardId": rid, "giftId": giftID}))
	if rewards, ok := claim["rewards"].([]any); !ok || len(rewards) == 0 {
		t.Fatalf("claim rewards = %v", claim["rewards"])
	}
	mustErr(t, env.call(t, "POST", "/api/v5/get_toast_reward",
		map[string]any{"rewardId": rid}), codeBusiness)
}

func TestSpendPlanListAndClaim(t *testing.T) {
	env := newTestEnv(t)

	panel := mustData(t, env.call(t, "GET", "/api/v5/get_spend_plan_gift_list/consume_wing", nil))
	config, ok := panel["config"].(map[string]any)
	if !ok {
		t.Fatalf("config = %T", panel["config"])
	}
	base, ok := config["base"].(map[string]any)
	if !ok || len(base) != len(spendTiers) {
		t.Fatalf("base = %v, want %d tiers", config["base"], len(spendTiers))
	}

	claim := mustData(t, env.call(t, "POST", "/api/v5/receive_spend_plan_gift_list/consume_wing",
		map[string]any{"reward_lv": spendTiers[0]}))
	data, ok := claim["data"].(map[string]any)
	if !ok || strParam(data, "id") == "" {
		t.Fatalf("claim data = %v", claim["data"])
	}
	list, ok := claim["list"].(map[string]any)
	if !ok || number(list["30"]) != 2 {
		t.Fatalf("claim list = %v, want tier 30 claimed", claim["list"])
	}
	mustErr(t, env.call(t, "POST", "/api/v5/receive_spend_plan_gift_list/consume_wing",
		map[string]any{"reward_lv": spendTiers[0]}), codeBusiness)

	daily := mustData(t, env.call(t, "GET", "/api/v5/get_spend_plan_gift_list/dailyPay1", nil))
	if got := number(daily["shopping_money"]); got != 0 {
		t.Fatalf("dailyPay1 shopping_money = %d, want 0 (no recharge ledger)", got)
	}
	mustErr(t, env.call(t, "POST", "/api/v5/receive_spend_plan_gift_list/dailyPay1",
		map[string]any{"reward_lv": 6}), codeBusiness)
}

func TestTreasuryDrawAndClaim(t *testing.T) {
	env := newTestEnv(t)

	mustData(t, env.call(t, "POST", "/api/v5/get_treasury_info", nil))
	grids := make([]any, 0, 9)
	for i := 1; i <= 9; i++ {
		grids = append(grids, i)
	}
	draw := mustData(t, env.call(t, "POST", "/api/v5/treasury_lottery",
		map[string]any{"indexList": grids}))
	awards, ok := draw["awardIds"].([]any)
	if !ok || len(awards) != 9 {
		t.Fatalf("awardIds = %v, want 9", draw["awardIds"])
	}
	if got := env.currency(t, "miyao"); got != 1 {
		t.Fatalf("miyao = %d, want 1", got)
	}
	states, ok := draw["progress_award_states"].([]any)
	if !ok || len(states) != len(env.content().Treasury.Progress) {
		t.Fatalf("progress states = %v", draw["progress_award_states"])
	}

	byID := map[int64]TreasuryRandom{}
	for _, row := range env.content().Treasury.Random {
		byID[row.ID] = row
	}
	var awardID int64
	for _, raw := range awards {
		id := number(raw)
		if len(byID[id].Gift) >= 2 {
			awardID = id
			break
		}
	}
	if awardID == 0 {
		t.Fatal("drawn treasury awards have no reward row")
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_treasury_reward",
		map[string]any{"rewardType": 2, "awardIds": []any{awardID}}))
	rewards, ok := claim["rewards"].([]any)
	if !ok || len(rewards) == 0 {
		t.Fatalf("claim rewards = %v", claim["rewards"])
	}
	entry := rewards[0].(map[string]any)
	good, ok := env.content().storeGood(strParam(entry, "id"))
	if !ok {
		t.Fatalf("reward goods %q missing", entry["id"])
	}
	assertOwned(t, env, good.ItemID)
	mustErr(t, env.call(t, "POST", "/api/v5/get_treasury_reward",
		map[string]any{"rewardType": 2, "awardIds": []any{awardID}}), codeBusiness)
}

func TestLuckBoxListAndRefresh(t *testing.T) {
	env := newTestEnv(t)
	panel := mustData(t, env.call(t, "POST", "/api/v5/get_luck_box_list", map[string]any{}))
	rows, ok := panel["list"].([]any)
	if !ok || len(rows) != 6 {
		t.Fatalf("list len = %d, want 6", len(rows))
	}
	if got := number(panel["buy_limit"]); got != 30 {
		t.Fatalf("buy_limit = %d, want 30", got)
	}
	refresh := mustData(t, env.call(t, "POST", "/api/v5/get_luck_box_list",
		map[string]any{"is_refresh": "Y"}))
	if rows, ok := refresh["list"].([]any); !ok || len(rows) != 6 {
		t.Fatalf("refreshed list = %v", refresh["list"])
	}
}

func TestFistShopDailyPurchase(t *testing.T) {
	env := newTestEnv(t)
	info := mustData(t, env.call(t, "GET", "/api/v5/get_fistFootShop_info", nil))
	if got := number(info["dailyDefaultCost"]); got != 200 {
		t.Fatalf("dailyDefaultCost = %d, want 200", got)
	}
	cost := mustData(t, env.call(t, "POST", "/api/v5/set_fistFootShop_dailyCost",
		map[string]any{"daySelectCost": 500}))
	if got := number(cost["dailySelectCost"]); got != 500 {
		t.Fatalf("dailySelectCost = %d, want 500", got)
	}
	buy := mustData(t, env.call(t, "POST", "/api/v5/buy_fistFootShop_dailyGoods",
		map[string]any{"dayId": 1}))
	rewards, ok := buy["reward"].([]any)
	if !ok || len(rewards) != 2 {
		t.Fatalf("reward = %v, want 2 entries", buy["reward"])
	}
	raw := env.role(t).String("_fist")
	var fist map[string]any
	if err := json.Unmarshal([]byte(raw), &fist); err != nil {
		t.Fatalf("decoding _fist: %v", err)
	}
	if number(fist["accpoint"]) <= 0 || number(fist["characterPoint"]) <= 0 {
		t.Fatalf("_fist resources = %v, want positive accpoint and characterPoint", fist)
	}
	mustErr(t, env.call(t, "POST", "/api/v5/buy_fistFootShop_dailyGoods",
		map[string]any{"dayId": 1}), codeBusiness)
}

func TestCuilianBuyClaimAndExchange(t *testing.T) {
	env := newTestEnv(t)
	panel := mustData(t, env.call(t, "POST", "/api/v5/get_cuiLianCaiLiao_store_list", nil))
	buyList, ok := panel["buy_list"].([]any)
	if !ok || len(buyList) == 0 {
		t.Fatalf("buy_list = %v", panel["buy_list"])
	}
	var target map[string]any
	for _, raw := range buyList {
		row := raw.(map[string]any)
		if number(row["state"]) == 0 && number(row["stock"]) > 0 {
			target = row
			break
		}
	}
	if target == nil {
		t.Fatal("no purchasable cuilian gift")
	}
	giftID := number(target["id"])
	buy := mustData(t, env.call(t, "POST", "/api/v5/buy_cuiLianCaiLiao_store_goods",
		map[string]any{"id": giftID, "currencyId": "yuanbao"}))
	currency, ok := buy["currency"].(map[string]any)
	if !ok || number(currency["yuanbao"]) >= 1_000_000 {
		t.Fatalf("currency = %v, want yuanbao decreased", buy["currency"])
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_cuiLianCaiLiao_store_reward",
		map[string]any{"rid": giftID}))
	rewards, ok := claim["rewards"].([]any)
	if !ok || len(rewards) == 0 {
		t.Fatalf("claim rewards = %v", claim["rewards"])
	}
	mustErr(t, env.call(t, "POST", "/api/v5/get_cuiLianCaiLiao_store_reward",
		map[string]any{"rid": giftID}), codeBusiness)
}

func TestSutraYashiDiscountPrice(t *testing.T) {
	env := newTestEnv(t)
	expire := time.Now().Add(24 * time.Hour).Unix()
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc["_shop"] = map[string]any{
			"privilege": map[string]any{"yashi_expired_time": expire},
		}
		return nil
	}); err != nil {
		t.Fatalf("seeding yashi privilege: %v", err)
	}
	panel := mustData(t, env.call(t, "POST", "/api/v5/get_sutra_pavilion_list", nil))
	if got := number(panel["yashiExpiredTime"]); got != expire {
		t.Fatalf("yashiExpiredTime = %d, want %d", got, expire)
	}
	rows := panel["list"].([]any)
	byKey := map[string][]map[string]any{}
	for _, raw := range rows {
		row := raw.(map[string]any)
		if number(row["state"]) != 0 || number(row["stock"]) <= 0 || number(row["discountPrice"]) <= 0 {
			continue
		}
		key := strconv.FormatInt(number(row["levelType"]), 10) + ":" + strconv.FormatInt(number(row["number"]), 10)
		byKey[key] = append(byKey[key], row)
	}
	var first, second map[string]any
	for _, group := range byKey {
		if len(group) >= 2 {
			first, second = group[0], group[1]
			break
		}
	}
	if first == nil || second == nil {
		t.Fatalf("shelf lacks two same (level,number) discount rows: %v", rows)
	}
	before := env.yuanbao(t)
	mustData(t, env.call(t, "POST", "/api/v5/buy_sutra_pavilion_goods", map[string]any{
		"rewardId": first["id"],
	}))
	if got := before - env.yuanbao(t); got != number(first["discountPrice"]) {
		t.Fatalf("first (yashi) cost = %d, want discountPrice %d", got, number(first["discountPrice"]))
	}
	mustData(t, env.call(t, "POST", "/api/v5/buy_sutra_pavilion_goods", map[string]any{
		"rewardId": second["id"],
	}))
	if got := before - env.yuanbao(t); got != number(first["discountPrice"])+number(second["price"]) {
		t.Fatalf("second (full) cumulative cost = %d, want %d+%d", got, number(first["discountPrice"]), number(second["price"]))
	}
}

func TestFistShopDailyCostAndSpecialOfferGate(t *testing.T) {
	env := newTestEnv(t)
	now := time.Now()
	env.module.Service().now = func() time.Time { return now }

	cost := mustData(t, env.call(t, "POST", "/api/v5/set_fistFootShop_dailyCost",
		map[string]any{"dailySelectCost": 400}))
	if got := number(cost["dailySelectCost"]); got != 400 {
		t.Fatalf("dailySelectCost = %d, want 400 (must read dailySelectCost)", got)
	}
	info := mustData(t, env.call(t, "GET", "/api/v5/get_fistFootShop_info", nil))
	if got := number(info["specialOfferState"]); got != 0 {
		t.Fatalf("specialOfferState = %d, want 0 before 7 paid days", got)
	}
	// 未完成 7 天日常支付前, 特惠必须被拒。
	mustErr(t, env.call(t, "POST", "/api/v5/buy_fistFootShop_specialOffer",
		map[string]any{"specialOfferCost": 800}), codeBusinessAuthOrLimit())
	for day := int64(1); day <= 7; day++ {
		mustData(t, env.call(t, "POST", "/api/v5/buy_fistFootShop_dailyGoods", map[string]any{"dayId": day}))
		now = now.Add(24 * time.Hour)
	}
	info = mustData(t, env.call(t, "GET", "/api/v5/get_fistFootShop_info", nil))
	if got := number(info["specialOfferState"]); got != 1 {
		t.Fatalf("specialOfferState after 7 days = %d, want 1", got)
	}
	mustData(t, env.call(t, "POST", "/api/v5/buy_fistFootShop_specialOffer", map[string]any{"specialOfferCost": 800}))
}

// codeBusinessAuthOrLimit 返回特惠未达条件时的业务错误码 (1 或 2 都可接受)。
func codeBusinessAuthOrLimit() int64 { return codeBusiness }

func TestSpendPlanConsumeWingUsesTrueItemID(t *testing.T) {
	env := newTestEnv(t)
	panel := mustData(t, env.call(t, "GET", "/api/v5/get_spend_plan_gift_list/consume_wing", nil))
	config := panel["config"].(map[string]any)
	base := config["base"].(map[string]any)
	entries := base["30"].([]any)
	first := entries[0].(map[string]any)
	good := env.content().good(6)
	if got := strParam(first, "itemId"); got != good.ItemID {
		t.Fatalf("consume_wing itemId = %q, want true itemId %q (goods key %q)", got, good.ItemID, good.ID)
	}
}

func TestEmailParamParsing(t *testing.T) {
	cases := map[string]any{
		"bool true":  true,
		"bool false": false,
		"num 1":      float64(1),
		"num 0":      float64(0),
		"str 1":      "1",
		"str true":   "true",
		"str 0":      "0",
	}
	want := map[string]bool{
		"bool true": true, "bool false": false, "num 1": true, "num 0": false,
		"str 1": true, "str true": true, "str 0": false,
	}
	for name, value := range cases {
		got := emailParam(map[string]any{"is_email": value})
		if got != want[name] {
			t.Fatalf("emailParam(%s) = %v, want %v", name, got, want[name])
		}
	}
	if emailParam(map[string]any{"isEmail": float64(1)}) != true {
		t.Fatal("emailParam did not read isEmail camelCase")
	}
	if emailParam(nil) {
		t.Fatal("emailParam(nil) = true")
	}
}

func TestFistShopLegacySpecialStateCannotBypassPaidDays(t *testing.T) {
	env := newTestEnv(t)
	// 旧档被旧版 normalize 写成了 specialState=1, 但没有真实 7 天支付记录。
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.SetString("_activity", `{"fist":{"dayCost":100,"discount":100,"dailySelect":[],"dailyTiers":{},"specialState":1}}`)
		return nil
	}); err != nil {
		t.Fatalf("seeding legacy fist state: %v", err)
	}
	info := mustData(t, env.call(t, "GET", "/api/v5/get_fistFootShop_info", nil))
	if got := number(info["specialOfferState"]); got != 0 {
		t.Fatalf("specialOfferState with legacy state = %d, want 0", got)
	}
	mustErr(t, env.call(t, "POST", "/api/v5/buy_fistFootShop_specialOffer",
		map[string]any{"specialOfferCost": 800}), codeBusiness)
}
