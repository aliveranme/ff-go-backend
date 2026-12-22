package miscsystems

import (
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestViewingHallReturnsCalibratedContent(t *testing.T) {
	env := newTestEnv(t, nil)
	data := mustData(t, env.call(t, "GET", "/api/v5/get_viewing_hall", nil))

	rewards, ok := data["rewards"].([]any)
	if !ok || len(rewards) != 9 {
		t.Fatalf("rewards = %T len %d, want 9", data["rewards"], len(rewards))
	}
	if got := dataInt(t, data, "coolDown"); got != 60 {
		t.Fatalf("coolDown = %d, want 60", got)
	}
	rules, ok := data["ruleDesc"].([]any)
	if !ok || len(rules) == 0 {
		t.Fatalf("ruleDesc = %v", data["ruleDesc"])
	}
	if got := dataInt(t, data, "isPromotionActive"); got != 1 {
		t.Fatalf("isPromotionActive = %d, want 1", got)
	}
	first, _ := rewards[0].(map[string]any)
	if got, _ := first["itemId"].(string); got != "yuanbao" {
		t.Fatalf("reward[0].itemId = %v", first["itemId"])
	}
	if got := dataInt(t, first, "maxTimes"); got != 5 {
		t.Fatalf("reward[0].maxTimes = %d, want 5", got)
	}
}

func TestViewingRewardDailyLimitAndWalletGrant(t *testing.T) {
	env := newTestEnv(t, nil)
	for i := 0; i < 5; i++ {
		response := env.call(t, "POST", "/api/v5/get_viewing_reward", map[string]any{
			"id": 1, "is_free": 1, "is_email": 0,
		})
		data := mustData(t, response)
		reward, ok := data["reward"].(map[string]any)
		if !ok {
			t.Fatalf("reward is %T", data["reward"])
		}
		if got := intAt(reward, "itemType"); got != 3 {
			t.Fatalf("itemType = %d, want 3", got)
		}
		if got, _ := reward["id"].(string); got != "yuanbao" {
			t.Fatalf("reward id = %v", reward["id"])
		}
		if got := dataInt(t, reward, "number"); got != 10 {
			t.Fatalf("reward number = %d, want 10", got)
		}
	}
	if got := env.walletCurrency(t, "yuanbao"); got != 50 {
		t.Fatalf("yuanbao = %d, want 50", got)
	}

	sixth := env.call(t, "POST", "/api/v5/get_viewing_reward", map[string]any{
		"id": 1, "is_free": 1, "is_email": 0,
	})
	code, message := mustFail(t, sixth)
	if code != 1 || !strings.Contains(message, "此奖励本日已兑换完毕") {
		t.Fatalf("sixth = %d %q", code, message)
	}
}

func TestViewingRewardTicketAndPrivilege(t *testing.T) {
	env := newTestEnv(t, nil)

	denied := env.call(t, "POST", "/api/v5/get_viewing_reward", map[string]any{
		"id": 2, "is_free": 0, "is_email": 0,
	})
	if code, message := mustFail(t, denied); code != 1 || !strings.Contains(message, "观影劵不足") {
		t.Fatalf("ticket denied = %d %q", code, message)
	}

	env.mutateRole(t, func(role *roledata.Role) error {
		role.SetInt("guanyingquan", 2)
		return nil
	})
	mustData(t, env.call(t, "POST", "/api/v5/get_viewing_reward", map[string]any{
		"id": 2, "is_free": 0, "is_email": 0,
	}))
	if got := env.currency(t, "guanyingquan"); got != 1 {
		t.Fatalf("guanyingquan = %d, want 1", got)
	}

	// 没有特权时 is_free=2 必须回 errcode 2（客户端据此提示特权过期）。
	noPrivilege := env.call(t, "POST", "/api/v5/get_viewing_reward", map[string]any{
		"id": 7, "is_free": 2, "is_email": 0,
	})
	if code, message := mustFail(t, noPrivilege); code != 2 || !strings.Contains(message, "没有观影堂特权") {
		t.Fatalf("no privilege = %d %q", code, message)
	}

	env.mutateRole(t, func(role *roledata.Role) error {
		role.Doc[miscKey] = map[string]any{
			"viewing": map[string]any{
				"day":              env.now.Format(dailyLayout),
				"privilegeExpired": env.now.Add(24 * time.Hour).Unix(),
			},
		}
		return nil
	})
	for i := 0; i < 8; i++ {
		response := env.call(t, "POST", "/api/v5/get_viewing_reward", map[string]any{
			"id": 9, "is_free": 2, "is_email": 0,
		})
		mustData(t, response)
	}
	exhausted := env.call(t, "POST", "/api/v5/get_viewing_reward", map[string]any{
		"id": 9, "is_free": 2, "is_email": 0,
	})
	if code, message := mustFail(t, exhausted); code != 2 || !strings.Contains(message, "跳过次数已用尽") {
		t.Fatalf("exhausted = %d %q", code, message)
	}
}

func TestViewingPrivilegeInfoAndReward(t *testing.T) {
	env := newTestEnv(t, nil)
	env.mutateRole(t, func(role *roledata.Role) error {
		role.Doc[miscKey] = map[string]any{
			"viewing": map[string]any{
				"day":              env.now.Format(dailyLayout),
				"buyTimes":         10,
				"privilegeExpired": env.now.Add(24 * time.Hour).Unix(),
			},
		}
		return nil
	})

	info := mustData(t, env.call(t, "GET", "/api/v5/get_viewing_privilege_info", nil))
	if got := dataInt(t, info, "status"); got != 1 {
		t.Fatalf("status = %d, want 1", got)
	}
	if got := dataInt(t, info, "buy_times"); got != 10 {
		t.Fatalf("buy_times = %d, want 10", got)
	}
	details, ok := info["detail_desc"].([]any)
	if !ok || len(details) < 4 {
		t.Fatalf("detail_desc = %v", info["detail_desc"])
	}

	claimed := mustData(t, env.call(t, "GET", "/api/v5/get_viewing_privilege_reward", nil))
	if got := dataInt(t, claimed, "status"); got != 2 {
		t.Fatalf("claimed status = %d, want 2", got)
	}
	want := env.now.Add(24*time.Hour + 42*24*time.Hour).Unix()
	if got := dataInt(t, claimed, "privilege_expired_time"); got != want {
		t.Fatalf("expired = %d, want %d", got, want)
	}

	again := env.call(t, "GET", "/api/v5/get_viewing_privilege_reward", nil)
	if code, message := mustFail(t, again); code != 1 || !strings.Contains(message, "已领取") {
		t.Fatalf("again = %d %q", code, message)
	}
}

func TestViewingRewardRejectsBadParams(t *testing.T) {
	env := newTestEnv(t, nil)
	response := env.call(t, "POST", "/api/v5/get_viewing_reward", map[string]any{
		"id": 1, "is_free": 7, "is_email": 0,
	})
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("errcode = %d, want 1", code)
	}
	missing := env.call(t, "POST", "/api/v5/get_viewing_reward", map[string]any{"id": 1})
	if code, _ := mustFail(t, missing); code != 1 {
		t.Fatalf("missing errcode = %d, want 1", code)
	}
}
