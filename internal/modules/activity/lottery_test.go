package activity

import (
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestLotteryDrawClaimAndLimit(t *testing.T) {
	env := newTestEnv(t)

	list := mustData(t, env.call(t, "GET", "/api/v5/get_lottery_treasure_list/jianghuduobao", nil))
	if got := number(list["curr_lottery_times"]); got != 0 {
		t.Fatalf("curr_lottery_times = %d, want 0", got)
	}
	if got := number(list["pay_num"]); got != 1 {
		t.Fatalf("pay_num = %d, want 1", got)
	}
	gems, ok := list["gem_list"].([]any)
	if !ok || len(gems) == 0 {
		t.Fatalf("gem_list = %v, want non-empty array", list["gem_list"])
	}
	if got := number(list["is_empty_pool"]); got != 1 {
		t.Fatalf("is_empty_pool = %d, want 1", got)
	}

	draw := mustData(t, env.call(t, "POST", "/api/v5/lottery_treasure_result", map[string]any{"activity_id": duobaoActivityID}))
	rewards, ok := draw["rewards"].(map[string]any)
	if !ok {
		t.Fatalf("rewards = %T, want object", draw["rewards"])
	}
	rid := strParam(rewards, "rid")
	if rid == "" {
		t.Fatalf("draw rewards has no rid: %v", rewards)
	}
	if got := number(draw["curr_lottery_times"]); got != 1 {
		t.Fatalf("curr_lottery_times = %d, want 1", got)
	}
	if got := env.currency(t, duobaoToken); got != 4 {
		t.Fatalf("jinchanzhu after draw = %d, want 4", got)
	}

	// 未领奖时不能再抽。
	mustErr(t, env.call(t, "POST", "/api/v5/lottery_treasure_result",
		map[string]any{"activity_id": duobaoActivityID}), codeBusiness)

	claim := mustData(t, env.call(t, "POST", "/api/v5/lottery_treasure_reward",
		map[string]any{"activity_id": duobaoActivityID, "rid": rid}))
	claimed, ok := claim["rewards"].(map[string]any)
	if !ok {
		t.Fatalf("claim rewards = %T, want object", claim["rewards"])
	}
	itemID := strParam(claimed, "itemId")
	if itemID == "" {
		t.Fatalf("claim rewards has no itemId: %v", claimed)
	}
	assertOwned(t, env, itemID)

	// 重复领奖必须失败, 且不重复发货。
	before := ownedAmount(t, env, itemID)
	mustErr(t, env.call(t, "POST", "/api/v5/lottery_treasure_reward",
		map[string]any{"activity_id": duobaoActivityID, "rid": rid}), codeBusiness)
	if got := ownedAmount(t, env, itemID); got != before {
		t.Fatalf("item %q changed by replay: %d -> %d", itemID, before, got)
	}

	// 购买金蟾珠: 50 个上限。
	buy := mustData(t, env.call(t, "POST", "/api/v5/buy_lottery_treasure_currency",
		map[string]any{"activity_id": duobaoActivityID, "number": 50}))
	if got := number(buy["status"]); got != 0 {
		t.Fatalf("buy status = %d, want 0", got)
	}
	if got := env.currency(t, duobaoToken); got != 54 {
		t.Fatalf("jinchanzhu after buy = %d, want 54", got)
	}
	mustErr(t, env.call(t, "POST", "/api/v5/buy_lottery_treasure_currency",
		map[string]any{"activity_id": duobaoActivityID, "number": 1}), codeBusiness)
}

func TestLotteryRejectsForeignActivity(t *testing.T) {
	env := newTestEnv(t)
	mustErr(t, env.call(t, "GET", "/api/v5/get_lottery_treasure_list/other", nil), codeBusiness)
	mustErr(t, env.call(t, "POST", "/api/v5/lottery_treasure_result",
		map[string]any{"activity_id": "other"}), codeBusiness)
}

func TestMingwuDrawSpendsTokenAndGrantsExchange(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(r *roledataRole) error {
		r.SetInt(tokenMingwu, 400)
		return nil
	}); err != nil {
		t.Fatalf("seeding token: %v", err)
	}

	body := mustData(t, env.call(t, "GET", "/api/v5/do_mingwu_lottery/5", nil))
	prize, ok := body["prize"].([]any)
	if !ok || len(prize) != 5 {
		t.Fatalf("prize = %v, want 5 entries", body["prize"])
	}
	if got := env.currency(t, tokenMingwu); got != 0 {
		t.Fatalf("%s after draw = %d, want 0", tokenMingwu, got)
	}
	if got := env.currency(t, tokenMingwuEx); got != 5 {
		t.Fatalf("%s after draw = %d, want 5", tokenMingwuEx, got)
	}

	mustErr(t, env.call(t, "GET", "/api/v5/do_mingwu_lottery/1", nil), codeBusiness)
}

func TestMingrenDrawUsesOwnToken(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(r *roledataRole) error {
		r.SetInt(tokenMingren, 80)
		return nil
	}); err != nil {
		t.Fatalf("seeding token: %v", err)
	}
	body := mustData(t, env.call(t, "GET", "/api/v5/do_mingren_lottery/1", nil))
	prize, ok := body["prize"].([]any)
	if !ok || len(prize) != 1 {
		t.Fatalf("prize = %v, want 1 entry", body["prize"])
	}
	if got := env.currency(t, tokenMingren); got != 0 {
		t.Fatalf("%s = %d, want 0", tokenMingren, got)
	}
	if got := env.currency(t, tokenMingrenEx); got != 1 {
		t.Fatalf("%s = %d, want 1", tokenMingrenEx, got)
	}
}

func TestDetectionAndEmployMaterials(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(r *roledataRole) error {
		r.SetInt(tokenMingwuEx, 2)
		return nil
	}); err != nil {
		t.Fatalf("seeding token: %v", err)
	}
	detect := mustData(t, env.call(t, "POST", "/api/v5/detection_goods",
		map[string]any{"itemId": tokenMingwuEx}))
	if got := number(detect["numbers"]); got != 2 {
		t.Fatalf("numbers = %d, want 2", got)
	}
	employ := mustData(t, env.call(t, "POST", "/api/v5/employ_materials",
		map[string]any{"itemId": tokenMingwuEx, "number": 1}))
	if got := number(employ["numbers"]); got != 1 {
		t.Fatalf("employ numbers = %d, want 1", got)
	}
	mustErr(t, env.call(t, "POST", "/api/v5/employ_materials",
		map[string]any{"itemId": tokenMingwuEx, "number": 5}), codeBusiness)
	mustErr(t, env.call(t, "POST", "/api/v5/employ_materials", map[string]any{"itemId": "missing"}), codeBusiness)
}

// roledataRole 别名避免测试文件顶部引入业务包名歧义。
type roledataRole = roledata.Role
