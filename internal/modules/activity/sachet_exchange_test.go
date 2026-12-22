package activity

import (
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestSachetExchange(t *testing.T) {
	env := newTestEnv(t)
	panel := mustData(t, env.call(t, "GET", "/api/v5/get_sachet_attic_new_list/xiangnang", nil))
	exchange, _ := panel["exchange_list"].([]any)
	if len(exchange) == 0 {
		t.Fatal("exchange_list is empty")
	}
	first := exchange[0].(map[string]any)
	rewardID := number(first["exchangeId"])
	if rewardID == 0 {
		rewardIDs, _ := first["rewardIds"].([]any)
		if len(rewardIDs) > 0 {
			rewardID = number(rewardIDs[0])
		}
	}
	if rewardID == 0 {
		t.Fatalf("first exchange has no reward id: %v", first)
	}
	rewards, _ := panel["rewards"].(map[string]any)
	gift, _ := rewards[strconv.FormatInt(rewardID, 10)].(map[string]any)
	price := number(gift["price"])

	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.SetInt("xiangnang", price+5)
		return nil
	}); err != nil {
		t.Fatalf("seeding xiangnang: %v", err)
	}

	resp := env.call(t, "POST", "/api/v5/exchange_award_to_sachet_new", map[string]any{
		"activity_id": "xiangnang", "reward_id": rewardID, "is_email": false,
		"dataVer": 3, "currencyVersion": 1,
	})
	if code := number(resp["errcode"]); code != 0 {
		t.Fatalf("exchange = %v", resp)
	}
	if got := env.currency(t, "xiangnang"); got != 5 {
		t.Fatalf("xiangnang = %d, want 5", got)
	}
	after := mustData(t, env.call(t, "GET", "/api/v5/get_sachet_attic_new_list/xiangnang", nil))
	rows, _ := after["exchange_list"].([]any)
	if got := number(rows[0].(map[string]any)["status"]); got != 2 {
		t.Fatalf("first status = %d, want 2", got)
	}

	again := env.call(t, "POST", "/api/v5/exchange_award_to_sachet_new", map[string]any{
		"activity_id": "xiangnang", "reward_id": rewardID, "is_email": false,
		"dataVer": 3, "currencyVersion": 1,
	})
	if code := number(again["errcode"]); code == 0 {
		t.Fatalf("duplicate exchange accepted: %v", again)
	}
}

func TestSachetExchangeRejectsBadParams(t *testing.T) {
	env := newTestEnv(t)
	for name, body := range map[string]map[string]any{
		"missing activity": {"reward_id": 1, "is_email": false, "dataVer": 3, "currencyVersion": 1},
		"missing versions": {"activity_id": "xiangnang", "reward_id": 1, "is_email": false},
		"missing email":    {"activity_id": "xiangnang", "reward_id": 1, "dataVer": 3, "currencyVersion": 1},
	} {
		resp := env.call(t, "POST", "/api/v5/exchange_award_to_sachet_new", body)
		if code := number(resp["errcode"]); code == 0 {
			t.Fatalf("%s accepted: %v", name, resp)
		}
	}
}
