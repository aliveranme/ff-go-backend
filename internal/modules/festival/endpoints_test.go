package festival

import (
	"context"
	"strings"
	"testing"
)

func TestPanelsRespond(t *testing.T) {
	env := newTestEnv(t, nil)

	calls := []struct {
		method string
		path   string
		body   map[string]any
	}{
		{"GET", "/api/v5/get_login_yuandan_info", nil},
		{"GET", "/api/v5/get_spring_new_reward", nil},
		{"GET", "/api/v5/get_yuanbao_lottery_list", nil},
		{"GET", "/api/v5/get_diy_infos", nil},
		{"GET", "/api/v5/get_spend_reward_list/jianghumibao", nil},
		{"GET", "/api/v5/get_total_spend_detail/dujin", nil},
		{"GET", "/api/v5/get_yuanbao_consumption_info", nil},
		{"GET", "/api/v5/get_zhaocaijinbao_info/jubao", nil},
		{"GET", "/api/v5/get_waking_dream_info", nil},
		{"POST", "/api/v5/get_practice_skill_reward_list", map[string]any{"activityId": "chronStartlString"}},
		{"POST", "/api/v5/get_wumen_trial_info", nil},
		{"GET", "/api/v5/get_smithy_info", nil},
		{"POST", "/api/v5/get_lucky_goods", nil},
		{"GET", "/api/v5/get_anniversary_reward_list", nil},
		{"POST", "/api/v5/get_qixi_task_info", nil},
		{"GET", "/api/v5/get_all_type_point", nil},
		{"POST", "/api/v5/personal_boat_msg", nil},
		{"GET", "/api/v5/get_egg_challenge_info", nil},
		{"GET", "/api/v5/get_activity_calendar", nil},
		{"POST", "/api/v5/get_game_activity/weekdmxb", nil},
		{"GET", "/api/v5/get_xianshilibao_gift_list_2", nil},
		{"POST", "/api/v5/get_newdaily_lists", nil},
		{"GET", "/api/v5/get_share_link", nil},
		{"POST", "/api/v5/get_yueka_times", nil},
		{"GET", "/api/v5/get_user_upload_info", nil},
		{"POST", "/api/v5/get_shop_info", map[string]any{"shop_id": "zhounianqin_jf"}},
		{"POST", "/api/v5/get_answer_status", nil},
		{"GET", "/api/v5/get_jhsanyou_list", nil},
	}
	for _, call := range calls {
		t.Run(call.path, func(t *testing.T) {
			response := env.call(t, call.method, call.path, call.body)
			if code := errcode(response); code != 0 {
				t.Errorf("%s %s errcode = %d (%v)", call.method, call.path, code, response["errmsg"])
			}
		})
	}
}

func TestYuanbaoLotterySpendsWallet(t *testing.T) {
	env := newTestEnv(t, nil)
	env.credit(t, "yuanbao", 120)

	panel := mustData(t, env.call(t, "GET", "/api/v5/get_yuanbao_lottery_list", nil))
	if got := dataInt(t, panel, "yuanbao"); got != 120 {
		t.Fatalf("yuanbao = %d, want 120", got)
	}
	first := mustData(t, env.call(t, "GET", "/api/v5/do_yuanbao_lottery", nil))
	if got := dataInt(t, first, "lottery_daily_times"); got != 1 {
		t.Fatalf("daily = %d, want 1", got)
	}
	if got := dataInt(t, first, "yuanbao"); got != 70 {
		t.Fatalf("yuanbao after draw = %d, want 70", got)
	}
	mustData(t, env.call(t, "GET", "/api/v5/do_yuanbao_lottery", nil))
	mustFail(t, env.call(t, "GET", "/api/v5/do_yuanbao_lottery", nil))
}

func TestMibaoBuyAndClaim(t *testing.T) {
	env := newTestEnv(t, nil)
	env.credit(t, "yuanbao", 600)

	list := mustData(t, env.call(t, "GET", "/api/v5/get_spend_reward_list/jianghumibao", nil))
	rows := dataList(t, list, "list")
	if len(rows) == 0 {
		t.Fatal("mibao list is empty")
	}
	first := dataMap(t, rows[0])
	if got := dataInt(t, first, "state"); got != 0 {
		t.Fatalf("gift state = %d, want 0", got)
	}

	mustFail(t, env.call(t, "POST", "/api/v5/get_spend_reward",
		map[string]any{"rid": 1, "activityId": "jianghumibao"}))
	mustData(t, env.call(t, "POST", "/api/v5/buy_spend_reward",
		map[string]any{"rid": 1, "activityId": "jianghumibao"}))
	if got := env.currency(t, "yuanbao"); got != 12 {
		t.Fatalf("yuanbao = %d, want 12 after 588 purchase", got)
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_spend_reward",
		map[string]any{"rid": 1, "activityId": "jianghumibao"}))
	if rewards := dataList(t, claim, "reward"); len(rewards) != 4 {
		t.Fatalf("mibao rewards = %d, want 4", len(rewards))
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_spend_reward",
		map[string]any{"rid": 1, "activityId": "jianghumibao"}))
}

func TestWakingClaimAndUnlock(t *testing.T) {
	env := newTestEnv(t, nil)
	env.credit(t, "yuanbao", 2000)

	info := mustData(t, env.call(t, "GET", "/api/v5/get_waking_dream_info", nil))
	if got := dataInt(t, info, "max_floor"); got != 8 {
		t.Fatalf("max_floor = %d, want 8", got)
	}
	rows := dataList(t, info, "list")
	if got := dataInt(t, dataMap(t, rows[0]), "state"); got != 1 {
		t.Fatalf("gift 1 state = %d, want 1", got)
	}

	claim := mustData(t, env.call(t, "POST", "/api/v5/get_waking_dream_reward",
		map[string]any{"rid": 1}))
	if rewards := dataList(t, claim, "rewards"); len(rewards) != 2 {
		t.Fatalf("waking rewards = %d, want 2", len(rewards))
	}
	if got := env.items(t, "drxiang02"); got != 1 {
		t.Fatalf("drxiang02 = %d, want 1", got)
	}
	if got := env.currency(t, "yinpiao"); got != 200 {
		t.Fatalf("yinpiao = %d, want 200", got)
	}

	mustFail(t, env.call(t, "POST", "/api/v5/get_waking_dream_reward",
		map[string]any{"rid": 1}))
	mustData(t, env.call(t, "POST", "/api/v5/unlock_waking_dream_pay_reward",
		map[string]any{"jackpotId": "rewardPool2"}))
	if got := env.currency(t, "yuanbao"); got != 1000 {
		t.Fatalf("yuanbao = %d, want 1000 after 1000 unlock", got)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/unlock_waking_dream_pay_reward",
		map[string]any{"jackpotId": "rewardPool2"}))
}

func TestPracticeClaimNeedsSkillLevel(t *testing.T) {
	doc := defaultRoleDoc()
	doc["skills"] = map[string]any{"chronStartlString": map[string]any{"exp": 20000}}
	env := newTestEnv(t, doc)

	list := mustData(t, env.call(t, "POST", "/api/v5/get_practice_skill_reward_list",
		map[string]any{"activityId": "chronStartlString"}))
	if rows := dataList(t, list, "list"); len(rows) != 15 {
		t.Fatalf("practice tiers = %d, want 15", len(rows))
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_practice_skill_reward",
		map[string]any{"activityId": "chronStartlString", "rid": 1}))
	if rewards := dataList(t, claim, "rewards"); len(rewards) != 1 {
		t.Fatalf("practice rewards = %d, want 1", len(rewards))
	}
	if got := env.items(t, "duzhijiasu"); got != 70 {
		t.Fatalf("duzhijiasu = %d, want 70", got)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_practice_skill_reward",
		map[string]any{"activityId": "chronStartlString", "rid": 1}))
}

func TestWumenTrialUsesInjectedProgress(t *testing.T) {
	env := newTestEnv(t, nil)
	env.module.Service().SetWumenProgress(func(context.Context, string, int64) wumenProgress {
		return wumenProgress{
			Counts: map[string]int64{"taskA": 6},
			Types:  map[string]int{"taskA": 1},
			Levels: map[string]int64{"10010": 3},
		}
	})

	info := mustData(t, env.call(t, "POST", "/api/v5/get_wumen_trial_info", nil))
	rows := dataList(t, info, "list")
	if len(rows) != 13 {
		t.Fatalf("wumen tasks = %d, want 13", len(rows))
	}
	if got := dataInt(t, dataMap(t, rows[0]), "taskState"); got != 1 {
		t.Fatalf("task1 state = %d, want 1", got)
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_wumen_trial_reward",
		map[string]any{"id": "1"}))
	if rewards := dataList(t, claim, "rewards"); len(rewards) != 2 {
		t.Fatalf("wumen rewards = %d, want 2", len(rewards))
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_wumen_trial_reward",
		map[string]any{"id": "1"}))
}

func TestSmithyClaim(t *testing.T) {
	doc := defaultRoleDoc()
	doc["_festivalState"] = `{"smithy":{"count":10}}`
	env := newTestEnv(t, doc)

	info := mustData(t, env.call(t, "GET", "/api/v5/get_smithy_info", nil))
	if got := dataInt(t, info, "quench_count"); got != 10 {
		t.Fatalf("quench_count = %d, want 10", got)
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_smithy_reward",
		map[string]any{"rid": 1}))
	if rewards := dataList(t, claim, "rewards"); len(rewards) != 3 {
		t.Fatalf("smithy rewards = %d, want 3", len(rewards))
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_smithy_reward",
		map[string]any{"rid": 2}))
}

func TestExpelNianAndClaim(t *testing.T) {
	env := newTestEnv(t, nil)

	draw := mustData(t, env.call(t, "POST", "/api/v5/expel_nian",
		map[string]any{"times": 10}))
	if got := dataInt(t, draw, "bianpao"); got != 10 {
		t.Fatalf("bianpao = %d, want 10", got)
	}
	if rewards := dataList(t, draw, "rewards"); len(rewards) == 0 {
		t.Fatalf("expel rewards = %v, want at least 1 row (10 draws)", draw["rewards"])
	}
	beforeClaim := env.currency(t, "jianghuling")
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_expel_reward",
		map[string]any{"rid": 1, "giftId": 2001}))
	if rewards := dataList(t, claim, "rewards"); len(rewards) != 3 {
		t.Fatalf("nian rewards = %d, want 3", len(rewards))
	}
	// 400017/江湖令映射到 jianghuling 货币账, 不再当背包物品 yxjianghuling1。
	if got := env.currency(t, "jianghuling") - beforeClaim; got != 80 {
		t.Fatalf("jianghuling delta = %d, want 80", got)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_expel_reward",
		map[string]any{"rid": 1, "giftId": 2001}))
	// 同一档换 giftId 也不能重复领 (官方按 rid 记 state)。
	mustFail(t, env.call(t, "POST", "/api/v5/get_expel_reward",
		map[string]any{"rid": 1, "giftId": 2002}))
	// 非法 giftId 直接参数异常。
	mustFail(t, env.call(t, "POST", "/api/v5/get_expel_reward",
		map[string]any{"rid": 2, "giftId": 2001}))
}

func TestNewDailyAward(t *testing.T) {
	env := newTestEnv(t, nil)

	lists := mustData(t, env.call(t, "POST", "/api/v5/get_newdaily_lists", nil))
	config := dataMap(t, lists["config"])
	base := dataMap(t, config["base"])
	if rows := base["goods_1"].([]any); len(rows) != 3 {
		t.Fatalf("goods_1 rows = %d, want 3", len(rows))
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_newdaily_award",
		map[string]any{"type": 1}))
	if rewards := dataList(t, claim, "reward"); len(rewards) != 1 {
		t.Fatalf("newdaily rewards = %d, want 1", len(rewards))
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_newdaily_award",
		map[string]any{"type": 1}))
}

func TestZhaocaiUsesRechargeHook(t *testing.T) {
	env := newTestEnv(t, nil)
	env.module.Service().SetRechargeTotal(func(context.Context, string, int64) (int64, error) {
		return 100, nil
	})

	info := mustData(t, env.call(t, "GET", "/api/v5/get_zhaocaijinbao_info/jubao", nil))
	if got := dataInt(t, info, "shopping_money"); got != 100 {
		t.Fatalf("shopping_money = %d, want 100", got)
	}
	rows := dataList(t, info, "list")
	if got := dataInt(t, dataMap(t, rows[0]), "status"); got != 1 {
		t.Fatalf("tier 1 status = %d, want 1", got)
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_zhaocaijinbao_reward",
		map[string]any{"id": 1, "reward_id": 1013}))
	if rewards := dataList(t, claim, "reward"); len(rewards) != 4 {
		t.Fatalf("zhaocai rewards = %d, want 4", len(rewards))
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_zhaocaijinbao_reward",
		map[string]any{"id": 1, "reward_id": 1013}))
}

func TestSpringRewardFollowsRechargeHook(t *testing.T) {
	env := newTestEnv(t, nil)
	mustFail(t, env.call(t, "GET", "/api/v5/receive_spring_new_reward/1", nil))

	env.module.Service().SetRechargeTotal(func(context.Context, string, int64) (int64, error) {
		return 30, nil
	})
	info := mustData(t, env.call(t, "GET", "/api/v5/get_spring_new_reward", nil))
	if got := dataInt(t, info, "hasup"); got != 1 {
		t.Fatalf("hasup = %d, want 1", got)
	}
	claim := mustData(t, env.call(t, "GET", "/api/v5/receive_spring_new_reward/1", nil))
	if rewards := dataList(t, claim, "reward"); len(rewards) != 1 {
		t.Fatalf("spring rewards = %d, want 1", len(rewards))
	}
	mustFail(t, env.call(t, "GET", "/api/v5/receive_spring_new_reward/1", nil))
}

func TestVoucherMingtieShareAndYueka(t *testing.T) {
	env := newTestEnv(t, nil)
	env.module.Service().SetVoucherCatalog(map[string]VoucherReward{
		"V-1": {Yuanbao: 88},
	})

	// 未登记券码按官方 errcode 9 拒绝, 不发元宝。
	unknown := env.call(t, "POST", "/api/v5/get_voucher_prize_2",
		map[string]any{"voucher": "NOT-IN-CATALOG"})
	if code := errcode(unknown); code != 9 {
		t.Fatalf("unknown voucher errcode = %d, want 9", code)
	}
	if got := env.currency(t, "yuanbao"); got != 0 {
		t.Fatalf("yuanbao after unknown voucher = %d, want 0", got)
	}
	voucher := mustData(t, env.call(t, "POST", "/api/v5/get_voucher_prize_2",
		map[string]any{"voucher": "V-1"}))
	if got := dataInt(t, voucher, "yuanbao"); got != 88 {
		t.Fatalf("voucher yuanbao = %d, want 88", got)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_voucher_prize_2",
		map[string]any{"voucher": "V-1"}))

	mingtie := mustData(t, env.call(t, "GET", "/api/v5/bfmingtie_exchange_spcl", nil))
	if got := dataInt(t, mingtie, "baifangmingtie"); got != 19 {
		t.Fatalf("bfmt = %d, want 19", got)
	}
	if got := dataInt(t, mingtie, "spcl"); got != 333 {
		t.Fatalf("spcl = %d, want 333", got)
	}
	if got := env.currency(t, "baifangmingtie"); got != 19 {
		t.Fatalf("role baifangmingtie = %d, want 19 (same ledger)", got)
	}

	link := mustData(t, env.call(t, "GET", "/api/v5/get_share_link", nil))
	if url, _ := link["url"].(string); !strings.Contains(url, "/share/42") {
		t.Fatalf("share url = %q", url)
	}
	shared := mustData(t, env.call(t, "GET", "/api/v5/do_share", nil))
	if items, ok := shared["items"].(map[string]any); !ok || items["gouniandaoju1"] == nil {
		t.Fatalf("share items = %v", shared["items"])
	}
	if got := env.items(t, "gouniandaoju1"); got != 1 {
		t.Fatalf("share item count = %d, want 1", got)
	}
	// 官方 hasSendBefore: 同一角色活动期内只能分享领一次。
	mustFail(t, env.call(t, "GET", "/api/v5/do_share", nil))

	yueka := mustData(t, env.call(t, "POST", "/api/v5/give_yueka_days", nil))
	if got := dataInt(t, yueka, "days"); got != 30 {
		t.Fatalf("yueka days = %d, want 30", got)
	}
	times := mustData(t, env.call(t, "POST", "/api/v5/get_yueka_times", nil))
	if got := dataInt(t, times, "days"); got != 30 {
		t.Fatalf("yueka days echo = %d, want 30", got)
	}
}

func TestAnswerAndUploadInfo(t *testing.T) {
	env := newTestEnv(t, nil)

	set := mustData(t, env.call(t, "POST", "/api/v5/set_answer_status",
		map[string]any{"type": 1, "pass_num": 5}))
	if got := dataInt(t, set, "pass_num"); got != 5 {
		t.Fatalf("pass_num = %d, want 5", got)
	}
	status := mustData(t, env.call(t, "POST", "/api/v5/get_answer_status", nil))
	if got := dataInt(t, status, "status"); got != 1 {
		t.Fatalf("status = %d, want 1", got)
	}

	info := map[string]any{"phone": "13800000000", "name": "收货人", "address": "某地"}
	mustData(t, env.call(t, "POST", "/api/v5/save_user_info", info))
	upload := mustData(t, env.call(t, "GET", "/api/v5/get_user_upload_info", nil))
	saved, ok := upload["info"].(map[string]any)
	if !ok {
		t.Fatalf("upload info = %T, want object", upload["info"])
	}
	if saved["phone"] != "13800000000" {
		t.Fatalf("saved phone = %v", saved["phone"])
	}
}

func TestEggAndCalendar(t *testing.T) {
	env := newTestEnv(t, nil)

	added := mustData(t, env.call(t, "POST", "/api/v5/add_egg_challenge_times",
		map[string]any{"npc_id": "101"}))
	if got := dataInt(t, added, "number"); got != 1 {
		t.Fatalf("egg number = %d, want 1", got)
	}
	counts := dataMap(t, added["npcChallengeAllCountList"])
	if got, _ := toInt64(counts["101"]); got != 1 {
		t.Fatalf("npc 101 count = %v, want 1", counts["101"])
	}

	calendar := mustData(t, env.call(t, "GET", "/api/v5/get_activity_calendar", nil))
	rows := dataList(t, calendar, "list")
	if len(rows) == 0 {
		t.Fatal("calendar is empty")
	}
	if name, _ := dataMap(t, rows[0])["name"].(string); name == "" {
		t.Fatalf("calendar row has no name: %v", rows[0])
	}

	activity := mustData(t, env.call(t, "POST", "/api/v5/get_game_activity/weekdmxb", nil))
	if got := dataInt(t, activity, "is_open"); got != 1 {
		t.Fatalf("is_open = %d, want 1", got)
	}

	names := map[string]string{}
	for _, raw := range rows {
		row := dataMap(t, raw)
		id, _ := row["id"].(string)
		name, _ := row["name"].(string)
		names[id] = name
	}
	for _, id := range []string{"weekgszx", "weekmjtx", "weekwjhl"} {
		if name := names[id]; name == "" || name == id {
			t.Fatalf("calendar %s name = %q, want friendly display name", id, name)
		}
		resp := mustData(t, env.call(t, "POST", "/api/v5/get_game_activity/"+id, nil))
		if name, _ := resp["name"].(string); name == "" || name == id {
			t.Fatalf("game activity %s name = %q, want friendly display name", id, name)
		}
	}
}

func TestTotalSpendUsesRechargeDailyLedger(t *testing.T) {
	env := newTestEnv(t, nil)
	now := env.now
	env.module.Service().SetRechargeDaily(func(context.Context, string, int64) (map[string]int64, error) {
		return map[string]int64{
			now.AddDate(0, 0, -1).Format("20060102"): 30,
			now.Format("20060102"):                   6,
		}, nil
	})
	detail := mustData(t, env.call(t, "GET", "/api/v5/get_total_spend_detail/dujin", nil))
	if got := dataInt(t, detail, "day"); got != 2 {
		t.Fatalf("day = %d, want 2", got)
	}
	if got := dataInt(t, detail, "spend_number"); got != 6 {
		t.Fatalf("spend_number = %d, want 6", got)
	}
	rows := dataMap(t, detail["award_list"])
	row := dataMap(t, rows["1"])
	if got := dataInt(t, row, "status"); got != 1 {
		t.Fatalf("tier1 status = %d, want 1", got)
	}
	row2 := dataMap(t, rows["2"])
	if got := dataInt(t, row2, "status"); got != 1 {
		t.Fatalf("tier2 status = %d, want 1", got)
	}
	row3 := dataMap(t, rows["3"])
	if got := dataInt(t, row3, "status"); got != 0 {
		t.Fatalf("tier3 status = %d, want 0", got)
	}
}
