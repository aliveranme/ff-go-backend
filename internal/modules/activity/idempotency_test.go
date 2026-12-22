package activity

import "testing"

// TestRepeatCurrencyPurchasesChargeEachBatch 回归: 幂等键必须包含购买批次,
// 否则同一数量/价格的第二次购买会被钱包当成重放而不扣款。
func TestRepeatCurrencyPurchasesChargeEachBatch(t *testing.T) {
	env := newTestEnv(t)
	beforeToken := env.currency(t, duobaoToken)
	beforeYuanbao := env.yuanbao(t)

	for i := range 2 {
		buy := mustData(t, env.call(t, "POST", "/api/v5/buy_lottery_treasure_currency",
			map[string]any{"activity_id": duobaoActivityID, "number": 2}))
		if got := number(buy["currency_num"]); got != beforeToken+int64((i+1)*2) {
			t.Fatalf("currency_num = %d, want %d", got, beforeToken+int64((i+1)*2))
		}
	}

	if got := env.currency(t, duobaoToken); got != beforeToken+4 {
		t.Fatalf("jinchanzhu = %d, want %d", got, beforeToken+4)
	}
	if got := env.yuanbao(t); got != beforeYuanbao-400 {
		t.Fatalf("yuanbao = %d, want %d", got, beforeYuanbao-400)
	}
}

// TestRepeatedSutraRefreshesChargeEachTime 回归: 同一天多次刷新必须按次扣款。
func TestRepeatedSutraRefreshesChargeEachTime(t *testing.T) {
	env := newTestEnv(t)
	before := env.yuanbao(t)
	free := env.content().Sutra.Config.FreeTimes
	for range free {
		mustData(t, env.call(t, "POST", "/api/v5/get_sutra_pavilion_list",
			map[string]any{"is_refresh": 1}))
	}
	if got := env.yuanbao(t); got != before {
		t.Fatalf("free refreshes charged %d yuanbao", before-got)
	}
	cost := env.content().Sutra.Config.RefreshMoney
	mustData(t, env.call(t, "POST", "/api/v5/get_sutra_pavilion_list",
		map[string]any{"is_refresh": 1}))
	if got := env.yuanbao(t); got != before-cost {
		t.Fatalf("yuanbao after paid refresh = %d, want %d", got, before-cost)
	}
	mustData(t, env.call(t, "POST", "/api/v5/get_sutra_pavilion_list",
		map[string]any{"is_refresh": 1}))
	if got := env.yuanbao(t); got != before-2*cost {
		t.Fatalf("yuanbao after second paid refresh = %d, want %d", got, before-2*cost)
	}
}
