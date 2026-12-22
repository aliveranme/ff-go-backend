package contentfill

import (
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func goodsRows(t *testing.T, data map[string]any) []map[string]any {
	t.Helper()
	raw, ok := data["goods_list"].([]any)
	if !ok {
		t.Fatalf("goods_list is %T, want array", data["goods_list"])
	}
	rows := make([]map[string]any, 0, len(raw))
	for _, value := range raw {
		row, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("goods row is %T, want object", value)
		}
		rows = append(rows, row)
	}
	return rows
}

func rowsOf(t *testing.T, response map[string]any) []map[string]any {
	t.Helper()
	raw := listOf(t, response)
	rows := make([]map[string]any, 0, len(raw))
	for _, value := range raw {
		row, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("row is %T, want object", value)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestTeacherShopPurchaseAndLimit(t *testing.T) {
	env := newTestEnv(t)
	data := dataOf(t, env.call(t, "POST", pathTeacherShop, map[string]any{"type": "normal", "menpai": "wudang"}))
	if got := intAt(data, "need_yuanbao"); got != 50 {
		t.Fatalf("need_yuanbao = %d, want 50", got)
	}
	if intAt(data, "dataVer") <= 0 {
		t.Fatalf("dataVer = %v, want positive", data["dataVer"])
	}
	rows := goodsRows(t, data)
	if len(rows) != 3 {
		t.Fatalf("goods rows = %d, want 3", len(rows))
	}
	if intAt(rows[0], "id") != 1 || intAt(rows[0], "status") != 0 {
		t.Fatalf("first row id/status = %v/%v, want 1/0", rows[0]["id"], rows[0]["status"])
	}
	wantItem := textAt(rows[0], "itemId")
	price := intAt(rows[0], "buyPrice")
	if wantItem == "" || price <= 0 {
		t.Fatalf("row missing item/price: %v", rows[0])
	}
	before := int64(numAt(data, "gongxiandian"))
	bought := dataOf(t, env.call(t, "POST", pathBuyTeacherGood, map[string]any{"rid": 1}))
	if textAt(bought, "itemId") != wantItem {
		t.Fatalf("bought itemId = %v, want %s", bought["itemId"], wantItem)
	}
	if got := int64(numAt(bought, "gongxiandian")); got != before-price {
		t.Fatalf("gongxiandian after buy = %d, want %d", got, before-price)
	}
	if got := env.walletBalance(t, testAccount, testUserID, gongxiandian); got != before-price {
		t.Fatalf("wallet gongxiandian = %d, want %d", got, before-price)
	}
	if got := env.itemCount(t, wantItem); got != 1 {
		t.Fatalf("item %s count = %d, want 1", wantItem, got)
	}

	// 买光剩余两件后, 再买同一 rid 必须失败 (已售罄), 不能重复发货。
	for range 2 {
		dataOf(t, env.call(t, "POST", pathBuyTeacherGood, map[string]any{"rid": 1}))
	}
	exhausted := env.call(t, "POST", pathBuyTeacherGood, map[string]any{"rid": 1})
	if code := errcode(exhausted); code == 0 {
		t.Fatalf("buy after sold out errcode = 0, want failure: %v", exhausted)
	}
	if got := env.itemCount(t, wantItem); got != 1 {
		t.Fatalf("repeat purchase granted extra items: %d", got)
	}

	again := dataOf(t, env.call(t, "POST", pathTeacherShop, map[string]any{"type": "normal", "menpai": "wudang"}))
	for _, row := range goodsRows(t, again) {
		if intAt(row, "status") == 0 {
			t.Fatalf("sold shelf still has on-sale row: %v", row)
		}
		if intAt(row, "id") != 0 {
			t.Fatalf("sold row id = %d, want 0", intAt(row, "id"))
		}
	}
}

func TestTeacherShopInsufficientContribution(t *testing.T) {
	env := newTestEnv(t)
	data := dataOf(t, env.call(t, "POST", pathTeacherShop, map[string]any{"type": "normal", "menpai": "wudang"}))
	rows := goodsRows(t, data)
	balance := env.walletBalance(t, testAccount, testUserID, gongxiandian)
	if _, err := env.ledger.Debit(t.Context(), wallet.Entry{
		IdempotencyKey: "drain-gongxiandian",
		AccountID:      testAccount,
		RoleID:         roleBucket(testUserID),
		Currency:       gongxiandian,
		Amount:         balance,
		Reference:      "test-drain",
	}); err != nil {
		t.Fatalf("draining gongxiandian: %v", err)
	}
	response := env.call(t, "POST", pathBuyTeacherGood, map[string]any{"rid": intAt(rows[0], "id")})
	if code := errcode(response); code != 1 {
		t.Fatalf("errcode = %d, want 1: %v", code, response)
	}
	if text := textAt(response, "errmsg"); text != "师门贡献点不足" {
		t.Fatalf("errmsg = %q", text)
	}
}

func TestTeacherShopRefreshCost(t *testing.T) {
	env := newTestEnv(t)
	dataOf(t, env.call(t, "POST", pathTeacherShop, map[string]any{"type": "normal", "menpai": "wudang"}))
	before := env.walletBalance(t, testAccount, testUserID, yuanbao)
	first := dataOf(t, env.call(t, "POST", pathTeacherShop, map[string]any{"type": "refresh", "menpai": "wudang"}))
	if got := before - env.walletBalance(t, testAccount, testUserID, yuanbao); got != 50 {
		t.Fatalf("first refresh cost = %d, want 50", got)
	}
	if got := intAt(first, "need_yuanbao"); got != 100 {
		t.Fatalf("need_yuanbao after first refresh = %d, want 100", got)
	}
	second := dataOf(t, env.call(t, "POST", pathTeacherShop, map[string]any{"type": "refresh", "menpai": "wudang"}))
	if got := intAt(second, "need_yuanbao"); got != 150 {
		t.Fatalf("need_yuanbao after second refresh = %d, want 150", got)
	}
	if len(goodsRows(t, second)) != 3 {
		t.Fatalf("refreshed shelf size != 3")
	}
}

func TestZhipaiIdempotencyAndDailyLimit(t *testing.T) {
	env := newTestEnv(t)
	base := map[string]any{
		"record_id":   "rec-1",
		"hire_userid": "1001",
		"username":    "同门甲",
		"task_name":   "打扫",
		"task_id":     "task-a",
		"spend_time":  5,
		"my_lv":       700,
	}
	first := dataOf(t, env.call(t, "POST", pathAddZhipaiRecord, base))
	if textAt(first, "record_id") != "rec-1" {
		t.Fatalf("record_id = %v", first["record_id"])
	}
	// 同一 record_id 重发是幂等的, 不会多加一条。
	dataOf(t, env.call(t, "POST", pathAddZhipaiRecord, base))
	rows := rowsOf(t, env.call(t, "GET", pathZhipaiRecords, nil))
	if len(rows) != 1 {
		t.Fatalf("records = %d, want 1", len(rows))
	}
	if pending, ok := rows[0]["pending"].(bool); !ok || !pending {
		t.Fatalf("pending = %v, want true", rows[0]["pending"])
	}

	// 同一编号换受派人 ⇒ 身份冲突。
	conflict := map[string]any{}
	for key, value := range base {
		conflict[key] = value
	}
	conflict["hire_userid"] = "1002"
	response := env.call(t, "POST", pathAddZhipaiRecord, conflict)
	if code := errcode(response); code != 1 || textAt(response, "errmsg") != "任务编号冲突" {
		t.Fatalf("conflict response = %v", response)
	}

	// 601+ 级每日 5 次: 再补 4 条后第 6 条回 errcode 4。
	for i := 2; i <= 5; i++ {
		body := map[string]any{
			"record_id":   "rec-" + string(rune('0'+i)),
			"hire_userid": "200" + string(rune('0'+i)),
			"task_name":   "任务",
			"task_id":     "task-" + string(rune('0'+i)),
			"my_lv":       700,
		}
		dataOf(t, env.call(t, "POST", pathAddZhipaiRecord, body))
	}
	over := env.call(t, "POST", pathAddZhipaiRecord, map[string]any{
		"record_id":   "rec-6",
		"hire_userid": "2006",
		"task_id":     "task-6",
		"my_lv":       700,
	})
	if code := errcode(over); code != 4 {
		t.Fatalf("over daily limit errcode = %d, want 4: %v", code, over)
	}
	if rows := rowsOf(t, env.call(t, "GET", pathZhipaiRecords, nil)); len(rows) != 5 {
		t.Fatalf("records = %d, want 5", len(rows))
	}

	// 缺少受派人回官方 errcode 1。
	missing := env.call(t, "POST", pathAddZhipaiRecord, map[string]any{"record_id": "rec-x", "my_lv": 600})
	if code := errcode(missing); code != 1 {
		t.Fatalf("missing hire errcode = %d, want 1", code)
	}
}

func TestActivityListRedDot(t *testing.T) {
	env := newTestEnv(t)
	data := dataOf(t, env.call(t, "POST", pathActivityList, map[string]any{"type": 1, "currencyVersion": 1}))
	if got := len(data["list"].([]any)); got != 20 {
		t.Fatalf("activity list = %d, want 20", got)
	}
	if textAt(data, "isSign") != "N" || textAt(data, "isClick") != "Y" {
		t.Fatalf("isSign/isClick = %v/%v, want N/Y", data["isSign"], data["isClick"])
	}
	// type=2 会标记已查看; 未签到时客户端仍需提示签到活动。
	dataOf(t, env.call(t, "POST", pathActivityList, map[string]any{"type": 2, "currencyVersion": 1}))
	second := dataOf(t, env.call(t, "POST", pathActivityList, map[string]any{"type": 2, "currencyVersion": 1}))
	list := second["list"].([]any)
	if len(list) != 1 || list[0] != "签到活动" {
		t.Fatalf("second list = %v, want [签到活动]", list)
	}
}

func TestFestivalMapInfo(t *testing.T) {
	env := newTestEnv(t)
	rows := rowsOf(t, env.call(t, "POST", pathFestivalMapInfo, map[string]any{"groupId": "301"}))
	if len(rows) != 7 {
		t.Fatalf("map rows = %d, want 7", len(rows))
	}
	for _, row := range rows {
		if intAt(row, "dayTime") != 0 || intAt(row, "finalTime") != 0 {
			t.Fatalf("progress = %v, want 0/0", row)
		}
	}
	if code := errcode(env.call(t, "POST", pathFestivalMapInfo, map[string]any{"groupId": "9999"})); code != 1 {
		t.Fatalf("unknown group errcode = %d, want 1", code)
	}
	if code := errcode(env.call(t, "POST", pathFestivalMapInfo, map[string]any{})); code != 1 {
		t.Fatalf("missing group errcode = %d, want 1", code)
	}
}

func TestFestivalGiftClaimAndReset(t *testing.T) {
	env := newTestEnv(t)
	data := dataOf(t, env.call(t, "GET", pathFirstGiftInfo, nil))
	if intAt(data, "status") != 0 {
		t.Fatalf("first status = %d, want 0 (no recharge)", intAt(data, "status"))
	}
	if len(data["reward"].([]any)) == 0 {
		t.Fatalf("first gift config is empty")
	}
	if code := errcode(env.call(t, "POST", pathFirstGiftReceive, map[string]any{"key": 1, "order_id": "o1"})); code != 1 {
		t.Fatalf("claim without recharge errcode = %d, want 1", code)
	}
	if code := errcode(env.call(t, "POST", pathMultiGiftReceive, map[string]any{"key": 30, "order_id": "o1"})); code != 1 {
		t.Fatalf("multi claim without recharge errcode = %d, want 1", code)
	}

	// 测试后门: 造 168 元累计充值 (product4)。
	init := dataOf(t, env.call(t, "POST", pathInitTestFestival, map[string]any{"key": "product4"}))
	if intAt(init, "shopping_money") != 168 {
		t.Fatalf("shopping_money = %d, want 168", intAt(init, "shopping_money"))
	}
	if got := intAt(dataOf(t, env.call(t, "GET", pathFirstGiftInfo, nil)), "status"); got != 1 {
		t.Fatalf("first status after recharge = %d, want 1", got)
	}
	list := dataOf(t, env.call(t, "GET", pathMultiGiftList, nil))
	if intAt(list, "shopping_money") != 168 {
		t.Fatalf("multi shopping_money = %d", intAt(list, "shopping_money"))
	}
	states := mapAt(list, "list")
	if intAt(states, "30") != 1 || intAt(states, "100") != 1 || intAt(states, "300") != 0 {
		t.Fatalf("tier states = %v", states)
	}
	// now_money 取第一个未领完的档位 (30 档可领 ⇒ 30), 与 Python 同口径。
	if at := intAt(list, "now_money"); at != 30 {
		t.Fatalf("now_money = %d, want 30", at)
	}

	firstRows := rowsOf(t, map[string]any{"errcode": 0, "data": dataOf(t, env.call(t, "GET", pathFirstGiftInfo, nil))["reward"]})
	claim := dataOf(t, env.call(t, "POST", pathFirstGiftReceive, map[string]any{"key": 1, "order_id": "o1"}))
	if intAt(claim, "status") != 2 || len(claim["reward"].([]any)) != len(firstRows) {
		t.Fatalf("first claim = %v", claim)
	}
	firstItem := textAt(firstRows[0], "itemId")
	if got := env.itemCount(t, firstItem); got == 0 {
		t.Fatalf("first gift item %s not granted", firstItem)
	}
	if code := errcode(env.call(t, "POST", pathFirstGiftReceive, map[string]any{"key": 1, "order_id": "o1"})); code != 1 {
		t.Fatalf("repeat first claim errcode = %d, want 1", code)
	}

	multi := dataOf(t, env.call(t, "POST", pathMultiGiftReceive, map[string]any{"key": 100, "order_id": "o1", "item_id": "qiannengdan"}))
	if textAt(multi, "msg") != "领取成功" {
		t.Fatalf("multi claim = %v", multi)
	}
	if got := env.itemCount(t, "qiannengdan"); got < 5 {
		// 首充 2 件 + 100 档 3 件
		t.Fatalf("qiannengdan count = %d, want >= 5", got)
	}
	if code := errcode(env.call(t, "POST", pathMultiGiftReceive, map[string]any{"key": 100, "order_id": "o1"})); code != 1 {
		t.Fatalf("repeat multi claim errcode = %d, want 1", code)
	}

	// 重置后首充回到"未充值", 累充额归零。
	dataOf(t, env.call(t, "POST", pathCleanTestFestival, nil))
	if got := intAt(dataOf(t, env.call(t, "GET", pathFirstGiftInfo, nil)), "status"); got != 0 {
		t.Fatalf("first status after clean = %d, want 0", got)
	}
	if got := intAt(dataOf(t, env.call(t, "GET", pathMultiGiftList, nil)), "shopping_money"); got != 0 {
		t.Fatalf("shopping_money after clean = %d, want 0", got)
	}
	// 后门幂等: 清两次都成功。
	dataOf(t, env.call(t, "POST", pathCleanTestFestival, nil))
	if code := errcode(env.call(t, "POST", pathInitTestFestival, map[string]any{})); code != 1 {
		t.Fatalf("init without key errcode = %d, want 1", code)
	}
}

func TestTeacherBuildItemsAndLimits(t *testing.T) {
	env := newTestEnv(t)
	rows := rowsOf(t, env.call(t, "POST", pathTeacherBuildItems, map[string]any{"familyId": "wudang"}))
	if len(rows) != 6 {
		t.Fatalf("material rows = %d, want 6", len(rows))
	}
	if intAt(rows[0], "countLimit") != 360 || intAt(rows[0], "count") != 360 {
		t.Fatalf("row = %v, want count/countLimit 360", rows[0])
	}
	// 101 升到 4 级 → 基础上限 600; 104 六级 → 三合土 +150 = 750。
	env.setTeacherBuild(t, map[string]any{"builds": map[string]any{
		"101": map[string]any{"exp": int64(9000), "lv": int64(4)},
		"104": map[string]any{"exp": int64(16500), "lv": int64(6)},
	}})
	rows = rowsOf(t, env.call(t, "POST", pathTeacherBuildItems, map[string]any{"familyId": "wudang"}))
	if intAt(rows[0], "countLimit") != 750 {
		t.Fatalf("bmaterials1 limit = %d, want 750", intAt(rows[0], "countLimit"))
	}
	if intAt(rows[1], "countLimit") != 600 {
		t.Fatalf("bmaterials2 limit = %d, want 600", intAt(rows[1], "countLimit"))
	}
	invalid := env.call(t, "POST", pathTeacherBuildItems, map[string]any{"familyId": "youxia"})
	if code := errcode(invalid); code != 1 {
		t.Fatalf("youxia errcode = %d, want 1", code)
	}
}

func TestTeacherFeatInfoAndReward(t *testing.T) {
	env := newTestEnv(t)
	data := dataOf(t, env.call(t, "POST", pathTeacherFeatInfo, map[string]any{"familyId": "wudang"}))
	if got := intAt(data, "featscount"); got != 200 {
		t.Fatalf("featscount = %d, want 200", got)
	}
	if got := intAt(data, "classLevel"); got != 3 {
		t.Fatalf("classLevel = %d, want 3", got)
	}
	rows := rowsOf(t, map[string]any{"errcode": 0, "data": data["list"]})
	var target map[string]any
	for _, row := range rows {
		if textAt(row, "id") == "10000" {
			target = row
			break
		}
	}
	if target == nil || intAt(target, "state") != 1 {
		t.Fatalf("feat 10000 row = %v, want state 1", target)
	}
	claimed := dataOf(t, env.call(t, "POST", pathTeacherFeatReward, map[string]any{
		"familyId": "wudang", "featId": "10000", "dataVer": 3,
	}))
	if got := intAt(claimed, "featscount"); got != 235 {
		t.Fatalf("featscount after claim = %d, want 235", got)
	}
	if got := intAt(env.teacherBuild(t), "featscount"); got != 235 {
		t.Fatalf("_teacherBuild.featscount = %d, want 235", got)
	}
	if code := errcode(env.call(t, "POST", pathTeacherFeatReward, map[string]any{
		"familyId": "wudang", "featId": "10000", "dataVer": 3,
	})); code != 1 {
		t.Fatalf("repeat feat claim errcode = %d, want 1", code)
	}
	if code := errcode(env.call(t, "POST", pathTeacherFeatReward, map[string]any{
		"familyId": "wudang", "featId": "nope", "dataVer": 3,
	})); code != 1 {
		t.Fatalf("unknown feat errcode = %d, want 1", code)
	}
}

func TestSectRevitalizationSharedDailyLimit(t *testing.T) {
	env := newTestEnv(t)
	info := dataOf(t, env.call(t, "POST", pathSectRevitalizeInfo, map[string]any{"familyId": "wudang"}))
	if got := intAt(info, "remainingTimes"); got != 3 {
		t.Fatalf("remainingTimes = %d, want 3", got)
	}
	if got := len(info["buildingList"].([]any)); got != 17 {
		t.Fatalf("buildingList = %d, want 17", got)
	}
	if got := len(info["familyStates"].([]any)); got == 0 {
		t.Fatalf("familyStates is empty")
	}
	gbBefore := env.walletBalance(t, testAccount, testUserID, gbpoint)
	reward := dataOf(t, env.call(t, "POST", pathSectRevitalizeReward, map[string]any{
		"familyId": "wudang", "buildTypeId": "100",
	}))
	if got := intAt(reward, "familyTimes"); got != 1 {
		t.Fatalf("familyTimes = %d, want 1", got)
	}
	if got := intAt(reward, "buildTeacherExp"); got != 100 {
		t.Fatalf("buildTeacherExp = %d, want 100", got)
	}
	if got := env.walletBalance(t, testAccount, testUserID, gbpoint); got != gbBefore+10 {
		t.Fatalf("gbpoint = %d, want %d", got, gbBefore+10)
	}
	builds, _ := env.teacherBuild(t)["builds"].(map[string]any)
	b100, _ := builds["100"].(map[string]any)
	if intAt(b100, "exp") != 100 {
		t.Fatalf("_teacherBuild.builds.100.exp = %v, want 100", b100["exp"])
	}
	// 同一次领取的 HTTP 重发按回执重放: 成功且不重复发货/记次数。
	replay := dataOf(t, env.call(t, "POST", pathSectRevitalizeReward, map[string]any{
		"familyId": "wudang", "buildTypeId": "100",
	}))
	if got := intAt(replay, "familyTimes"); got != 1 {
		t.Fatalf("replay familyTimes = %d, want 1", got)
	}
	if got := env.walletBalance(t, testAccount, testUserID, gbpoint); got != gbBefore+10 {
		t.Fatalf("replay changed gbpoint: %d", got)
	}
	if code := errcode(env.call(t, "POST", pathSectRevitalizeReward, map[string]any{
		"familyId": "wudang", "buildTypeId": "101",
	})); code != 1 {
		t.Fatalf("same role second claim errcode = %d, want 1", code)
	}
	info = dataOf(t, env.call(t, "POST", pathSectRevitalizeInfo, map[string]any{"familyId": "wudang"}))
	if got := intAt(info, "familyTimes"); got != 1 || intAt(info, "remainingTimes") != 2 {
		t.Fatalf("info after claim = %v", info)
	}

	// 另外两个角色共享门派每日 3 次; 第 4 个角色必须被拒。
	for i, uid := range []int64{43, 44} {
		account := "acct-contentfill-" + string(rune('a'+i))
		env.seed(t, account, uid)
		data := dataOf(t, env.callAs(t, "POST", pathSectRevitalizeReward, map[string]any{
			"familyId": "wudang", "buildTypeId": "100",
		}, account, uid))
		if got := intAt(data, "familyTimes"); got != int64(i+2) {
			t.Fatalf("familyTimes for role %d = %d, want %d", uid, got, i+2)
		}
	}
	account := "acct-contentfill-d"
	env.seed(t, account, 45)
	fourth := env.callAs(t, "POST", pathSectRevitalizeReward, map[string]any{
		"familyId": "wudang", "buildTypeId": "100",
	}, account, 45)
	if code := errcode(fourth); code != 1 || textAt(fourth, "errmsg") != "本日资源已分配完成，无资源可再分配" {
		t.Fatalf("fourth role response = %v", fourth)
	}
	// 门派次数用完后, 官方 Info 也回失败 (no resource left)。
	exhausted := env.call(t, "POST", pathSectRevitalizeInfo, map[string]any{"familyId": "wudang"})
	if code := errcode(exhausted); code != 1 || textAt(exhausted, "errmsg") != "本日资源已分配完成，无资源可再分配" {
		t.Fatalf("info after exhaustion = %v", exhausted)
	}
}

func TestFreshTaskAndSpeedUp(t *testing.T) {
	env := newTestEnv(t)
	start := env.walletBalance(t, testAccount, testUserID, yuanbao)
	fresh := dataOf(t, env.call(t, "POST", pathFreshTask, map[string]any{"yuanbao": 30}))
	if intAt(fresh, "cost") != 30 || intAt(fresh, "yuanbao") != start-30 {
		t.Fatalf("fresh response = %v", fresh)
	}
	speed := dataOf(t, env.call(t, "POST", pathSpeedUpTeacherTask, map[string]any{"hours": 5}))
	if intAt(speed, "cost") != 50 || intAt(speed, "yuanbao") != start-80 {
		t.Fatalf("speed response = %v", speed)
	}
	if code := errcode(env.call(t, "POST", pathSpeedUpTeacherTask, map[string]any{"hours": 3})); code != 1 {
		t.Fatalf("wrong hours errcode = %d, want 1", code)
	}
	if got := env.walletBalance(t, testAccount, testUserID, yuanbao); got != start-80 {
		t.Fatalf("yuanbao after invalid request = %d, want %d", got, start-80)
	}
}
