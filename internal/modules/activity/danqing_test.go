package activity

import (
	"testing"
)

func TestDanqingExchangeAndClaim(t *testing.T) {
	env := newTestEnv(t)

	panel := mustData(t, env.call(t, "POST", "/api/v5/get_danqing_pavilion_info",
		map[string]any{"activityId": "danqingpavilion1"}))
	list, ok := panel["list"].([]any)
	if !ok || len(list) == 0 {
		t.Fatalf("list = %v, want non-empty array", panel["list"])
	}
	if currencies, ok := panel["currencyList"].([]any); !ok || len(currencies) == 0 {
		t.Fatalf("currencyList = %v", panel["currencyList"])
	}
	var target map[string]any
	for _, raw := range list {
		gift := raw.(map[string]any)
		if number(gift["state"]) == 0 && number(gift["price"]) > 0 {
			target = gift
			break
		}
	}
	if target == nil {
		t.Fatal("no purchasable danqing gift")
	}
	giftID := number(target["id"])

	exchanged := mustData(t, env.call(t, "POST", "/api/v5/exchange_danqing_pavilion_item",
		map[string]any{"activityId": "danqingpavilion1", "id": giftID}))
	if got := number(exchanged["currencyVersion"]); got != 0 {
		t.Fatalf("currencyVersion = %d, want 0", got)
	}
	// 同一档未领奖前不能再次兑换。
	mustErr(t, env.call(t, "POST", "/api/v5/exchange_danqing_pavilion_item",
		map[string]any{"activityId": "danqingpavilion1", "id": giftID}), codeBusiness)

	claim := mustData(t, env.call(t, "POST", "/api/v5/get_danqing_pavilion_reward",
		map[string]any{"activityId": "danqingpavilion1", "id": giftID}))
	rewards, ok := claim["rewards"].([]any)
	if !ok || len(rewards) == 0 {
		t.Fatalf("claim rewards = %v", claim["rewards"])
	}
	entry := rewards[0].(map[string]any)
	good, ok := env.content().storeGood(strParam(entry, "goodsId"))
	if !ok {
		t.Fatalf("reward goods %q missing", entry["goodsId"])
	}
	assertOwned(t, env, good.ItemID)
	mustErr(t, env.call(t, "POST", "/api/v5/get_danqing_pavilion_reward",
		map[string]any{"activityId": "danqingpavilion1", "id": giftID}), codeBusiness)
}

func TestDanqingCangwuRetrievalTypeMatchesOfficial(t *testing.T) {
	env := newTestEnv(t)
	panel := mustData(t, env.call(t, "POST", "/api/v5/get_danqing_pavilion_info",
		map[string]any{"activityId": "cangwupavilion"}))
	list, ok := panel["list"].([]any)
	if !ok {
		t.Fatalf("list = %v", panel["list"])
	}
	got := map[int64]int64{}
	for _, raw := range list {
		gift, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("gift row = %T", raw)
		}
		got[number(gift["id"])] = number(gift["retrievaltype"])
	}
	for _, id := range []int64{24, 25} {
		value, present := got[id]
		if !present {
			t.Fatalf("gift %d missing from cangwupavilion panel", id)
		}
		if value != 0 {
			t.Fatalf("gift %d emitted retrievaltype = %d, official baseline is 0", id, value)
		}
	}
}

func TestDanqingRejectsUnknownWindow(t *testing.T) {
	env := newTestEnv(t)
	mustErr(t, env.call(t, "POST", "/api/v5/get_danqing_pavilion_info",
		map[string]any{"activityId": "nope"}), codeBusiness)
}

func TestSachetPanel(t *testing.T) {
	env := newTestEnv(t)
	panel := mustData(t, env.call(t, "GET", "/api/v5/get_sachet_attic_new_list/xiangnang", nil))
	exchange, ok := panel["exchange_list"].([]any)
	if !ok || len(exchange) == 0 {
		t.Fatalf("exchange_list = %v", panel["exchange_list"])
	}
	first := exchange[0].(map[string]any)
	if got := number(first["status"]); got != 0 {
		t.Fatalf("first status = %d, want 0", got)
	}
	if ids, ok := first["rewardIds"].([]any); !ok || len(ids) == 0 {
		t.Fatalf("rewardIds = %v", first["rewardIds"])
	}
	if got := number(panel["currency_number"]); got != 40 {
		t.Fatalf("currency_number = %d, want 40", got)
	}
	rewards, ok := panel["rewards"].(map[string]any)
	if !ok || len(rewards) == 0 {
		t.Fatalf("rewards = %v", panel["rewards"])
	}
}

func TestMingwuAndNianPanels(t *testing.T) {
	env := newTestEnv(t)
	mingwu := mustData(t, env.call(t, "GET", "/api/v5/get_mingwu_lottery_list", nil))
	if got := number(mingwu["act_times"]); got != 1 {
		t.Fatalf("act_times = %d, want 1", got)
	}
	if lottery, ok := mingwu["lottery_list"].([]any); !ok || len(lottery) != 8 {
		t.Fatalf("lottery_list = %v", mingwu["lottery_list"])
	}
	mingren := mustData(t, env.call(t, "GET", "/api/v5/get_mingren_lottery_list", nil))
	if _, ok := mingren["baifangmingtie"]; !ok {
		t.Fatalf("mingren panel missing baifangmingtie: %v", mingren)
	}
	nian := mustData(t, env.call(t, "GET", "/api/v5/get_expel_reward_list", nil))
	if got := number(nian["bianpao"]); got != 8 {
		t.Fatalf("bianpao = %d, want 8", got)
	}
	if list, ok := nian["list"].([]any); !ok || len(list) == 0 {
		t.Fatalf("nian list = %v", nian["list"])
	}
}
