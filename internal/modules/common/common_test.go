package common

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestBuyLuckBox(t *testing.T) {
	env := newTestEnv(t)
	env.credit("yuanbao", 100_000)
	rows := env.shelf("tianyuanqihe")
	if len(rows) < 3 {
		t.Fatalf("shelf rows = %d, want at least 3", len(rows))
	}
	before := env.ledgerBalance("yuanbao")
	body := map[string]any{
		"activity_id":     "tianyuanqihe",
		"rid":             rows[0].RID,
		"dataVer":         1,
		"currencyVersion": 7,
	}
	data := dataOf(t, env.call(http.MethodPost, "/api/v5/buy_luck_box_good", body))
	if got := number(data["buy_times"]); got != 1 {
		t.Fatalf("buy_times = %v, want 1", data["buy_times"])
	}
	if got, want := env.ledgerBalance("yuanbao"), before-rows[0].Cost; got != want {
		t.Fatalf("yuanbao balance = %d, want %d", got, want)
	}
	act := env.state().LuckBox["tianyuanqihe"]
	if act == nil || act.Rows[0].State != 1 {
		t.Fatalf("row state = %#v, want 1", act)
	}

	// 同一 rid 再买: 官方拒绝且不再扣款。
	after := env.ledgerBalance("yuanbao")
	failOf(t, env.call(http.MethodPost, "/api/v5/buy_luck_box_good", body), 1, "此奖励已购买，无需再次购买")
	if got := env.ledgerBalance("yuanbao"); got != after {
		t.Fatalf("replay deducted yuanbao: %d -> %d", after, got)
	}

	// 带 buy_id 的重试: 第二次直接回放, 只扣一次。
	replayBody := map[string]any{
		"activity_id":     "tianyuanqihe",
		"rid":             rows[1].RID,
		"dataVer":         1,
		"currencyVersion": 7,
		"buy_id":          "buy-1",
	}
	firstData := dataOf(t, env.call(http.MethodPost, "/api/v5/buy_luck_box_good", replayBody))
	charged := env.ledgerBalance("yuanbao")
	secondData := dataOf(t, env.call(http.MethodPost, "/api/v5/buy_luck_box_good", replayBody))
	if number(secondData["buy_times"]) != number(firstData["buy_times"]) {
		t.Fatalf("replayed buy_times = %v, want %v", secondData["buy_times"], firstData["buy_times"])
	}
	if got := env.ledgerBalance("yuanbao"); got != charged {
		t.Fatalf("replayed buy deducted yuanbao: %d -> %d", charged, got)
	}

	// 余额不足: 保持 state=0 与购买次数不变。
	env.debitAll("yuanbao")
	actBefore := env.state().LuckBox["tianyuanqihe"].BuyTimes
	response := env.call(http.MethodPost, "/api/v5/buy_luck_box_good", map[string]any{
		"activity_id": "tianyuanqihe", "rid": rows[2].RID, "dataVer": 1, "currencyVersion": 7,
	})
	failOf(t, response, 1, "所需消耗元宝不足，购买失败")
	if got := env.state().LuckBox["tianyuanqihe"].BuyTimes; got != actBefore {
		t.Fatalf("buy_times after insufficient = %d, want %d", got, actBefore)
	}

	// 参数缺失。
	failOf(t, env.call(http.MethodPost, "/api/v5/buy_luck_box_good", map[string]any{"activity_id": "tianyuanqihe"}), 1, "参数异常")
}

func TestGetLuckBox(t *testing.T) {
	env := newTestEnv(t)
	env.credit("yuanbao", 100_000)
	rows := env.shelf("tianyuanqihe")
	target := rows[0]
	dataOf(t, env.call(http.MethodPost, "/api/v5/buy_luck_box_good", map[string]any{
		"activity_id": "tianyuanqihe", "rid": target.RID, "dataVer": 1, "currencyVersion": 7,
	}))

	claim := map[string]any{
		"activity_id": "tianyuanqihe", "rid": target.RID,
		"dataVer": 1, "currencyVersion": 7, "trans_id": "claim-1",
	}
	data := dataOf(t, env.call(http.MethodPost, "/api/v5/get_luck_box_good", claim))
	reward := mustObject(t, data, "reward")
	if got, _ := reward["itemId"].(string); got != target.ItemID {
		t.Fatalf("reward itemId = %q, want %q", got, target.ItemID)
	}
	if got := number(reward["number"]); got != target.Number {
		t.Fatalf("reward number = %v, want %d", reward["number"], target.Number)
	}
	have := env.role().ItemCount(target.ItemID)
	if have != target.Number {
		t.Fatalf("item count = %d, want %d", have, target.Number)
	}

	// 同 trans_id 重放: 成功但不重复发货。
	replay := dataOf(t, env.call(http.MethodPost, "/api/v5/get_luck_box_good", claim))
	if number(mustObject(t, replay, "reward")["rid"]) != target.RID {
		t.Fatalf("replayed reward = %#v", replay)
	}
	if got := env.role().ItemCount(target.ItemID); got != have {
		t.Fatalf("replayed claim changed item count: %d -> %d", have, got)
	}

	// 无 trans_id 重试: 官方"已领取"且不发货。
	failOf(t, env.call(http.MethodPost, "/api/v5/get_luck_box_good", map[string]any{
		"activity_id": "tianyuanqihe", "rid": target.RID, "dataVer": 1, "currencyVersion": 7,
	}), 1, "此奖励已领取，刷新后可继续购买新商品")
	if got := env.role().ItemCount(target.ItemID); got != have {
		t.Fatalf("claim retry changed item count: %d -> %d", have, got)
	}

	// 未购买的行不能领取。
	failOf(t, env.call(http.MethodPost, "/api/v5/get_luck_box_good", map[string]any{
		"activity_id": "tianyuanqihe", "rid": rows[1].RID, "dataVer": 1, "currencyVersion": 7,
	}), 1, "未购买奖励，无法领取")
}

func TestLuckBoxMirrorsActivityShelf(t *testing.T) {
	env := newTestEnv(t)
	env.credit("yuanbao", 100_000)
	content, err := loadContent()
	if err != nil {
		t.Fatal(err)
	}
	var reward LuckReward
	for _, row := range content.Luck.Rewards {
		if row.RType == 3 {
			reward = row
			break
		}
	}
	good, ok := content.good(reward.GoodsID)
	if !ok {
		t.Fatalf("missing good %s", reward.GoodsID)
	}
	shelfRow := map[string]any{
		"rid": reward.RID, "rtype": reward.RType, "gid": reward.GoodsID,
		"id": good.ItemID, "itemId": good.ItemID, "name": reward.Name,
		"itype": good.IType, "icon": good.Icon, "number": reward.Number,
		"buy_currency": reward.BuyCurrency, "buy_cost": reward.BuyCost,
		"discount": 1, "dis_cost": reward.BuyCost, "state": 0,
	}
	doc := map[string]any{
		"version": 1,
		"luckbox": map[string]any{
			"activities": map[string]any{
				"tianyuanqihe": map[string]any{
					"menpai": "emei", "list": []any{shelfRow}, "discount": 1,
					"buy_times": 0, "refresh_times": 0, "day": "20260801",
				},
			},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	env.update(func(role *roledata.Role) error {
		role.SetString("_activity", string(raw))
		return nil
	})

	// activity 已给出 1 行货架, common 直接沿用, 不重新摇一轮。
	rows := env.shelf("tianyuanqihe")
	if len(rows) != 1 || rows[0].RID != reward.RID {
		t.Fatalf("imported shelf = %#v", rows)
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/buy_luck_box_good", map[string]any{
		"activity_id": "tianyuanqihe", "rid": reward.RID, "dataVer": 1, "currencyVersion": 7,
	}))
	mirror := decodeActivityDoc(env.role())
	activity := objectAt(objectAt(mirror, "luckbox"), "activities")
	act := objectAt(activity, "tianyuanqihe")
	if got := number(act["buy_times"]); got != 1 {
		t.Fatalf("activity buy_times = %v, want 1", act["buy_times"])
	}
	list, _ := act["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("activity list = %#v", act["list"])
	}
	if got := number(list[0].(map[string]any)["state"]); got != 1 {
		t.Fatalf("activity row state = %v, want 1", list[0])
	}
}

func TestCommonShelfFollowsActivityRefresh(t *testing.T) {
	env := newTestEnv(t)
	content, err := loadContent()
	if err != nil {
		t.Fatal(err)
	}
	var reward LuckReward
	for _, row := range content.Luck.Rewards {
		if row.RType == 3 {
			reward = row
			break
		}
	}
	good, ok := content.good(reward.GoodsID)
	if !ok {
		t.Fatalf("missing good %s", reward.GoodsID)
	}
	oldRow := map[string]any{
		"rid": 999999, "rtype": reward.RType, "gid": reward.GoodsID,
		"id": "stale", "itemId": "stale", "name": "stale",
		"itype": good.IType, "icon": good.Icon, "number": 1,
		"buy_currency": reward.BuyCurrency, "buy_cost": reward.BuyCost,
		"discount": 1, "dis_cost": reward.BuyCost, "state": 0,
	}
	freshRow := map[string]any{
		"rid": reward.RID, "rtype": reward.RType, "gid": reward.GoodsID,
		"id": good.ItemID, "itemId": good.ItemID, "name": reward.Name,
		"itype": good.IType, "icon": good.Icon, "number": reward.Number,
		"buy_currency": reward.BuyCurrency, "buy_cost": reward.BuyCost,
		"discount": 1, "dis_cost": reward.BuyCost, "state": 0,
	}
	stale := map[string]any{
		"version": 1,
		"luckbox": map[string]any{
			"activities": map[string]any{
				"tianyuanqihe": map[string]any{
					"menpai": "emei", "list": []any{oldRow}, "discount": 1,
					"buy_times": 0, "refresh_times": 0, "day": "20260801",
				},
			},
		},
	}
	env.update(func(role *roledata.Role) error {
		raw, _ := json.Marshal(stale)
		role.SetString("_common", string(raw))
		fresh := map[string]any{
			"version": 1,
			"luckbox": map[string]any{
				"activities": map[string]any{
					"tianyuanqihe": map[string]any{
						"menpai": "emei", "list": []any{freshRow}, "discount": 1,
						"buy_times": 0, "refresh_times": 0, "day": "20260801",
					},
				},
			},
		}
		rawActivity, _ := json.Marshal(fresh)
		role.SetString("_activity", string(rawActivity))
		return nil
	})
	rows := env.shelf("tianyuanqihe")
	if len(rows) != 1 || rows[0].RID != reward.RID {
		t.Fatalf("shelf = %#v, want refreshed activity row rid=%d", rows, reward.RID)
	}
}

func TestConfigFuben(t *testing.T) {
	env := newTestEnv(t)
	cases := []struct {
		fbID   string
		status int64
	}{
		{"fb311", 0},
		{"fb01", 1},
		{"fb999", 1},
	}
	for _, tc := range cases {
		data := dataOf(t, env.call(http.MethodPost, "/api/v5/get_config_fuben", map[string]any{"fbId": tc.fbID}))
		if got := number(data["status"]); got != tc.status {
			t.Fatalf("fbId %s status = %d, want %d", tc.fbID, got, tc.status)
		}
	}
	failOf(t, env.call(http.MethodPost, "/api/v5/get_config_fuben", map[string]any{}), 1, "invalid param")
}

func TestDealReward(t *testing.T) {
	env := newTestEnv(t)
	info := dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", map[string]any{
		"reward_type": "test", "action_type": "info",
		"reward_data": map[string]any{"rid": "r-info", "currency": map[string]any{"money": 5}},
	}))
	if got, _ := info["rid"].(string); got != "r-info" {
		t.Fatalf("info rid = %q", got)
	}
	if got := number(mustObject(t, info, "currency")["money"]); got != 5 {
		t.Fatalf("info money = %v, want 5", got)
	}

	payload := map[string]any{
		"reward_type": "test", "action_type": "receive",
		"reward_data": map[string]any{
			"rid":      "r1",
			"currency": map[string]any{"money": 100},
			"item":     map[string]any{"herb": 2},
		},
	}
	beforeMoney := env.role().Currency("money")
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", payload))
	if got := env.role().Currency("money"); got != beforeMoney+100 {
		t.Fatalf("money = %d, want %d", got, beforeMoney+100)
	}
	if got := env.role().ItemCount("herb"); got != 2 {
		t.Fatalf("herb = %d, want 2", got)
	}

	// 同 rid 重试: 回放且不重复发放。
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", payload))
	if got := env.role().Currency("money"); got != beforeMoney+100 {
		t.Fatalf("replayed reward money = %d, want %d", got, beforeMoney+100)
	}
	if got := env.role().ItemCount("herb"); got != 2 {
		t.Fatalf("replayed reward herb = %d, want 2", got)
	}

	// 回滚扣回同一批奖励, 重复回滚保持幂等。
	rollback := map[string]any{
		"reward_type": "test", "action_type": "rollback",
		"reward_data": map[string]any{"rid": "r1"},
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", rollback))
	if got := env.role().Currency("money"); got != beforeMoney {
		t.Fatalf("money after rollback = %d, want %d", got, beforeMoney)
	}
	if got := env.role().ItemCount("herb"); got != 0 {
		t.Fatalf("herb after rollback = %d, want 0", got)
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", rollback))
	if got := env.role().Currency("money"); got != beforeMoney {
		t.Fatalf("money after replay rollback = %d, want %d", got, beforeMoney)
	}

	// 元宝走钱包账本, 回滚也要回到原余额。
	env.debitAll("yuanbao")
	yuanbao := map[string]any{
		"reward_type": "test", "action_type": "receive",
		"reward_data": map[string]any{"rid": "r2", "currency": map[string]any{"yuanbao": 50}},
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", yuanbao))
	if got := env.ledgerBalance("yuanbao"); got != 50 {
		t.Fatalf("yuanbao after reward = %d, want 50", got)
	}
	yuanbaoRollback := map[string]any{
		"reward_type": "test", "action_type": "rollback",
		"reward_data": map[string]any{"rid": "r2"},
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", yuanbaoRollback))
	if got := env.ledgerBalance("yuanbao"); got != 0 {
		t.Fatalf("yuanbao after rollback = %d, want 0", got)
	}

	// 同一 rid 回滚后再次领取: 新一轮要真的入账一次。
	cycle := map[string]any{
		"reward_type": "test", "action_type": "receive",
		"reward_data": map[string]any{"rid": "r3", "currency": map[string]any{"yuanbao": 10}},
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", cycle))
	if got := env.ledgerBalance("yuanbao"); got != 10 {
		t.Fatalf("yuanbao after first cycle = %d, want 10", got)
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", map[string]any{
		"reward_type": "test", "action_type": "rollback",
		"reward_data": map[string]any{"rid": "r3"},
	}))
	if got := env.ledgerBalance("yuanbao"); got != 0 {
		t.Fatalf("yuanbao after first rollback = %d, want 0", got)
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", cycle))
	if got := env.ledgerBalance("yuanbao"); got != 10 {
		t.Fatalf("yuanbao after second receive = %d, want 10", got)
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", map[string]any{
		"reward_type": "test", "action_type": "rollback",
		"reward_data": map[string]any{"rid": "r3"},
	}))
	if got := env.ledgerBalance("yuanbao"); got != 0 {
		t.Fatalf("yuanbao after second rollback = %d, want 0", got)
	}

	// 参数/载荷校验。
	failOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", map[string]any{
		"reward_type": "test", "action_type": "bogus",
	}), 1, "wrong_type")
	failOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", map[string]any{
		"action_type": "receive",
	}), 1, "invalid param")
	failOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", map[string]any{
		"reward_type": "test", "action_type": "receive",
		"reward_data": map[string]any{"rid": "bad", "currency": map[string]any{"money": "abc"}},
	}), 1, "invalid param")
	failOf(t, env.call(http.MethodPost, "/api/v5/deal_reward", map[string]any{
		"reward_type": "test", "action_type": "info",
	}), 1, "你没有奖励可以领取")
}

func TestSpendInfoAndInternalUpdate(t *testing.T) {
	env := newTestEnv(t)
	data := dataOf(t, env.call(http.MethodGet, "/api/v5/get_spend_info/totalPay1", nil))
	if got := number(data["spend_yuanbao"]); got != 0 {
		t.Fatalf("spend_yuanbao = %d, want 0", got)
	}
	if got := number(data["10"]); got != 0 {
		t.Fatalf("tier 10 = %d, want 0", got)
	}
	failOf(t, env.call(http.MethodGet, "/api/v5/get_spend_info/not_a_plan", nil), 1, "参数错误！")

	// 默认关闭: 内部路由是明文 404, 不碰任何状态。
	if _, status := env.plainCall(http.MethodPost, "/api/process/updatePlanUserData", map[string]any{
		"uuid": "acc", "userid": 1, "cid": "c1", "spend_val": 60,
	}); status != http.StatusNotFound {
		t.Fatalf("disabled internal status = %d, want 404", status)
	}

	env.module.EnableInternal(true)
	response, status := env.plainCall(http.MethodPost, "/api/process/updatePlanUserData", map[string]any{
		"uuid": "acc", "userid": 1, "cid": "c1", "spend_val": 60,
		"act_key": "totalPay1", "trans_id": "tx-1",
	})
	if status != http.StatusOK {
		t.Fatalf("update status = %d", status)
	}
	if codeOf(t, response) != 0 {
		t.Fatalf("update response = %v", response)
	}
	if got := number(dataOf(t, response)["spend_yuanbao"]); got != 60 {
		t.Fatalf("updated spend = %d, want 60", got)
	}

	// 同 trans_id 重放不重复累加。
	replay, _ := env.plainCall(http.MethodPost, "/api/process/updatePlanUserData", map[string]any{
		"uuid": "acc", "userid": 1, "cid": "c1", "spend_val": 60,
		"act_key": "totalPay1", "trans_id": "tx-1",
	})
	if got := number(dataOf(t, replay)["spend_yuanbao"]); got != 60 {
		t.Fatalf("replayed spend = %d, want 60", got)
	}

	data = dataOf(t, env.call(http.MethodGet, "/api/v5/get_spend_info/totalPay1", nil))
	if got := number(data["spend_yuanbao"]); got != 60 {
		t.Fatalf("spend info = %d, want 60", got)
	}
	for _, tier := range []string{"10", "30", "60"} {
		if got := number(data[tier]); got != 1 {
			t.Fatalf("tier %s = %d, want 1", tier, got)
		}
	}
	if got := number(data["100"]); got != 0 {
		t.Fatalf("tier 100 = %d, want 0", got)
	}

	// 内部体校验。
	bad, _ := env.plainCall(http.MethodPost, "/api/process/updatePlanUserData", map[string]any{
		"uuid": "acc", "userid": 1, "spend_val": 10,
	})
	if codeOf(t, bad) != 1 {
		t.Fatalf("missing cid response = %v", bad)
	}
	bad, _ = env.plainCall(http.MethodPost, "/api/process/updatePlanUserData", map[string]any{
		"uuid": "acc", "userid": 1, "cid": "c1", "spend_val": 10, "act_key": "not_a_plan",
	})
	if codeOf(t, bad) != 1 {
		t.Fatalf("unknown action response = %v", bad)
	}
}

func TestInternalRoutesGated(t *testing.T) {
	env := newTestEnv(t)

	if _, status := env.plainCall(http.MethodGet, "/api/service/redis_mysql_cache", nil); status != http.StatusNotFound {
		t.Fatalf("disabled cache status = %d, want 404", status)
	}
	if _, status := env.plainCall(http.MethodPost, "/api/process/updatePlanUserData", map[string]any{}); status != http.StatusNotFound {
		t.Fatalf("disabled update status = %d, want 404", status)
	}

	env.module.EnableInternal(true)
	response, status := env.plainCall(http.MethodGet, "/api/service/redis_mysql_cache", nil)
	if status != http.StatusOK {
		t.Fatalf("enabled cache status = %d, want 200", status)
	}
	data := dataOf(t, response)
	if mode, _ := data["mode"].(string); mode != "readonly" {
		t.Fatalf("cache mode = %q, want readonly", mode)
	}
	if flushed, ok := data["flushed"].(bool); !ok || flushed {
		t.Fatalf("cache flushed = %v, want false", data["flushed"])
	}
}

func TestContentPresent(t *testing.T) {
	content, err := loadContent()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := content.luckConfig("tianyuanqihe"); !ok {
		t.Fatal("missing tianyuanqihe config")
	}
	if content.fubenStatus("fb311") != 0 || content.fubenStatus("fb01") != 1 {
		t.Fatal("fuben status table mismatch")
	}
	if !content.spendAllowed("totalPay1") || content.spendAllowed("bogus") {
		t.Fatal("spend whitelist mismatch")
	}
}

func TestSpendInfoReadsInjectedRechargeLedger(t *testing.T) {
	env := newTestEnv(t)
	env.module.Service().SetRechargeTotal(func(context.Context, string, int64) (int64, error) {
		return 60, nil
	})
	data := dataOf(t, env.call(http.MethodGet, "/api/v5/get_spend_info/totalPay1", nil))
	if got := number(data["spend_yuanbao"]); got != 60 {
		t.Fatalf("spend_yuanbao = %d, want 60", got)
	}
	for _, tier := range []string{"10", "30", "60"} {
		if got := number(data[tier]); got != 1 {
			t.Fatalf("tier %s = %d, want 1", tier, got)
		}
	}
	if got := number(data["100"]); got != 0 {
		t.Fatalf("tier 100 = %d, want 0", got)
	}
}
