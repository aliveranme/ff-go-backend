package festival

import (
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestPracticeUnlockRejectsPaidProductPool(t *testing.T) {
	env := newTestEnv(t, nil)
	// chronStartlString 的 extrareward1 是 payType=2 (product119), 必须走支付,
	// unlock_practice_skill_reward 不能免费解锁。
	fail := env.call(t, "POST", "/api/v5/unlock_practice_skill_reward", map[string]any{
		"activityId": "chronStartlString", "jackpotId": "extrareward1",
	})
	mustFail(t, fail)
	st := env.state(t)
	if st.Practice.Unlocked.has(practiceUnlockKey("chronStartlString", "extrareward1")) {
		t.Fatalf("paid product119 pool unlocked without payment: %+v", st.Practice.Unlocked)
	}
	// 未知活动/奖池也拒绝。
	mustFail(t, env.call(t, "POST", "/api/v5/unlock_practice_skill_reward", map[string]any{
		"activityId": "chronStartlString", "jackpotId": "no-such-pool",
	}))
}

func TestShopInfoTypeNameIsObjectKeyedByGroup(t *testing.T) {
	env := newTestEnv(t, nil)
	info := mustData(t, env.call(t, "POST", "/api/v5/get_shop_info", map[string]any{"shop_id": "zhounianqin_jf"}))
	shop, ok := info["shop_info"].(map[string]any)
	if !ok {
		t.Fatalf("shop_info = %T", info["shop_info"])
	}
	typeName, ok := shop["typeName"].(map[string]any)
	if !ok {
		t.Fatalf("typeName = %T, want object keyed by group", shop["typeName"])
	}
	for _, key := range []string{"tuijian", "wupin", "attr"} {
		if _, ok := typeName[key].(map[string]any); !ok {
			t.Fatalf("typeName[%s] = %v, want {name,index}", key, typeName[key])
		}
	}
	if _, isArray := shop["typeName"].([]any); isArray {
		t.Fatal("typeName still serialized as array")
	}
}

func TestAnswerStatusDailyResetAndClaimSeparation(t *testing.T) {
	env := newTestEnv(t, nil)
	mustData(t, env.call(t, "POST", "/api/v5/set_answer_status", map[string]any{"type": 1, "pass_num": 8}))
	status := mustData(t, env.call(t, "POST", "/api/v5/get_answer_status", nil))
	if got := dataInt(t, status, "status"); got != 1 {
		t.Fatalf("status after pass = %d, want 1", got)
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/set_answer_status", map[string]any{"type": 2, "pass_num": 8}))
	if got := dataInt(t, claim, "status"); got != 2 {
		t.Fatalf("status after claim = %d, want 2", got)
	}
	// 当日奖励已领完: 再领取或再查状态都失败。
	mustFail(t, env.call(t, "POST", "/api/v5/set_answer_status", map[string]any{"type": 2, "pass_num": 8}))
	mustFail(t, env.call(t, "POST", "/api/v5/get_answer_status", nil))
	// 跨日重置: 状态回到 0 且可再次通过。
	env.now = env.now.AddDate(0, 0, 1)
	next := mustData(t, env.call(t, "POST", "/api/v5/get_answer_status", nil))
	if got := dataInt(t, next, "status"); got != 0 {
		t.Fatalf("status next day = %d, want 0", got)
	}
	mustData(t, env.call(t, "POST", "/api/v5/set_answer_status", map[string]any{"type": 1, "pass_num": 9}))
}

func TestYuanbaoLotteryDailyReset(t *testing.T) {
	env := newTestEnv(t, nil)
	env.credit(t, "yuanbao", 10000)
	for i := 0; i < 10; i++ {
		mustData(t, env.call(t, "GET", "/api/v5/do_yuanbao_lottery", nil))
	}
	mustFail(t, env.call(t, "GET", "/api/v5/do_yuanbao_lottery", nil))
	env.now = env.now.AddDate(0, 0, 1)
	panel := mustData(t, env.call(t, "GET", "/api/v5/get_yuanbao_lottery_list", nil))
	if got := dataInt(t, panel, "lottery_daily_times"); got != 0 {
		t.Fatalf("next-day daily times = %d, want 0", got)
	}
	mustData(t, env.call(t, "GET", "/api/v5/do_yuanbao_lottery", nil))
}

func TestLoginRewardUnknownActivityRejected(t *testing.T) {
	env := newTestEnv(t, nil)
	mustFail(t, env.call(t, "GET", "/api/v5/get_login_reward_list/not-a-real-activity", nil))
	mustFail(t, env.call(t, "POST", "/api/v5/get_login_reward", map[string]any{
		"rid": 101, "activityId": "not-a-real-activity",
	}))
}

func TestExpelRewardCompatibleWithLegacyRidGiftKey(t *testing.T) {
	env := newTestEnv(t, nil)
	// 旧档按 "rid_giftId" 记账: 已领的档位升级后不能再次领取。
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st := loadState(role)
		st.Nian.Count = 100
		st.Nian.Got.mark("1_2001")
		return saveState(role, st)
	}); err != nil {
		t.Fatalf("seeding legacy nian state: %v", err)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_expel_reward", map[string]any{"rid": 1, "giftId": 2001}))
	mustFail(t, env.call(t, "POST", "/api/v5/get_expel_reward", map[string]any{"rid": 1, "giftId": 2002}))
}
