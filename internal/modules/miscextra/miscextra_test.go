package miscextra

import (
	"encoding/json"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestGetBoard(t *testing.T) {
	env := newTestEnv(t)

	data := dataOf(t, env.call("POST", "/api/v5/get_board/1", map[string]any{"page": 1}))
	if intAt(t, data, "board_type") != 1 || intAt(t, data, "nums") != 10 {
		t.Fatalf("board meta = %#v", data)
	}
	if intAt(t, data, "total_page") != 2 {
		t.Fatalf("total_page = %v, want 2", data["total_page"])
	}
	if intAt(t, data, "total_nums") < 13 {
		t.Fatalf("total_nums = %v, want >= 13", data["total_nums"])
	}
	body := objectAt(t, data, "body")
	list, ok := body["list"].([]any)
	if !ok || len(list) != 10 {
		t.Fatalf("body.list = %#v", body["list"])
	}
	mine := objectAt(t, body, "mine")
	if text(mine["name"]) != "tester" {
		t.Fatalf("mine.name = %v", mine["name"])
	}
	if number(mine["sort"]) != 13 {
		t.Fatalf("mine.sort = %v, want 13 (self kongfu 100 below all seeds)", mine["sort"])
	}
	first := list[0].(map[string]any)
	if number(first["sort"]) != 1 || text(first["grade"]) != "壹" {
		t.Fatalf("first row = %#v", first)
	}
	if text(first["dsc"]) == "" || text(first["menpai"]) == "" {
		t.Fatalf("first row missing dsc/menpai: %#v", first)
	}

	// 第 2 页 = 剩余 3 行; 越界页被夹到末页。
	page2 := dataOf(t, env.call("POST", "/api/v5/get_board/1", map[string]any{"page": 2}))
	if got := len(objectAt(t, page2, "body")["list"].([]any)); got != 3 {
		t.Fatalf("page 2 rows = %d, want 3", got)
	}
	clamped := dataOf(t, env.call("POST", "/api/v5/get_board/1", map[string]any{"page": 99}))
	if intAt(t, clamped, "page") != 2 {
		t.Fatalf("page = %v, want 2", clamped["page"])
	}

	// 5/8/9 面板不带 page: 一次给整表 (客户端本地翻页)。
	full := dataOf(t, env.call("POST", "/api/v5/get_board/5", nil))
	fullBody := objectAt(t, full, "body")
	if got := len(fullBody["list"].([]any)); int64(got) != intAt(t, full, "total_nums") {
		t.Fatalf("full board rows = %d, total = %v", got, full["total_nums"])
	}

	// 门派榜: 角色档 family.name 是唯一权威。
	env.seedFamily("shaolin")
	sect := dataOf(t, env.call("POST", "/api/v5/get_board/4", map[string]any{"page": 1}))
	if text(sect["title"]) != "少林派" {
		t.Fatalf("title = %v, want 少林派", sect["title"])
	}
	rows := objectAt(t, sect, "body")["list"].([]any)
	if len(rows) != 2 {
		t.Fatalf("sect rows = %d, want 2 (seed + self)", len(rows))
	}
	for _, row := range rows {
		if text(row.(map[string]any)["menpai"]) != "少林派" {
			t.Fatalf("sect row menpai = %v", row.(map[string]any)["menpai"])
		}
	}
	mine = objectAt(t, objectAt(t, sect, "body"), "mine")
	if number(mine["sort"]) != 2 {
		t.Fatalf("sect mine.sort = %v, want 2", mine["sort"])
	}

	failOf(t, env.call("POST", "/api/v5/get_board/7", nil), codeBusiness, "排行榜不存在或已关闭")
}

func TestRankList4(t *testing.T) {
	env := newTestEnv(t)
	boards := listOf(t, env.call("POST", "/api/v5/get_rank_list_4", nil))
	if len(boards) != 4 {
		t.Fatalf("boards = %d, want 4", len(boards))
	}
	wantTypes := []int64{1, 4, 2, 3}
	wantTitles := []string{"高手榜", "门派榜", "财富榜", "名人堂"}
	for index, value := range boards {
		board := value.(map[string]any)
		if intAt(t, board, "board_type") != wantTypes[index] {
			t.Fatalf("board %d type = %v", index, board["board_type"])
		}
		if text(board["title"]) != wantTitles[index] {
			t.Fatalf("board %d title = %v, want %s", index, board["title"], wantTitles[index])
		}
		if _, ok := objectAt(t, board, "body")["mine"].(map[string]any); !ok {
			t.Fatalf("board %d missing mine", index)
		}
	}
	env.seedFamily("shaolin")
	boards = listOf(t, env.call("POST", "/api/v5/get_rank_list_4", nil))
	if title := text(boards[1].(map[string]any)["title"]); title != "少林派" {
		t.Fatalf("second tab title = %q, want 少林派", title)
	}
}

func TestRankTabs(t *testing.T) {
	env := newTestEnv(t)

	for _, method := range []string{"GET", "POST"} {
		boards := listOf(t, env.call(method, "/api/v5/get_rank_list_2", nil))
		if len(boards) != 4 {
			t.Fatalf("%s rank_list_2 boards = %d, want 4", method, len(boards))
		}
		wantTypes := []int64{1, 4, 2, 3}
		wantLegacyTypes := []string{"total_board", "menpai_board", "total_board", "total_board"}
		wantTitles := []string{"高手榜", "门派榜", "财富榜", "名人堂"}
		for index, value := range boards {
			board := value.(map[string]any)
			if intAt(t, board, "board_type") != wantTypes[index] {
				t.Fatalf("%s board %d type = %v", method, index, board["board_type"])
			}
			if text(board["type"]) != wantLegacyTypes[index] {
				t.Fatalf("%s board %d legacy type = %v, want %s", method, index, board["type"], wantLegacyTypes[index])
			}
			if text(board["title"]) != wantTitles[index] {
				t.Fatalf("%s board %d title = %v, want %s", method, index, board["title"], wantTitles[index])
			}
			if _, ok := objectAt(t, board, "body")["mine"].(map[string]any); !ok {
				t.Fatalf("%s board %d missing mine", method, index)
			}
		}
	}

	// 官方 getBoardByPage 要求 page/row/total; 缺少或非法回 errcode 2。
	failOf(t, env.call("POST", "/api/v5/get_rank_list_3", nil), codeParam, "参数错误")
	failOf(t, env.call("POST", "/api/v5/get_rank_list_3", map[string]any{"page": 1, "row": 0, "total": 10}), codeParam, "参数错误")
	failOf(t, env.call("POST", "/api/v5/get_rank_list_3", map[string]any{"page": 1, "row": 10, "total": 0}), codeParam, "参数错误")

	boards := listOf(t, env.call("POST", "/api/v5/get_rank_list_3", map[string]any{"page": 2, "row": 5, "total": 12}))
	if len(boards) != 4 {
		t.Fatalf("rank_list_3 boards = %d, want 4", len(boards))
	}
	first := boards[0].(map[string]any)
	if intAt(t, first, "board_type") != 1 {
		t.Fatalf("first board_type = %v", first["board_type"])
	}
	if text(first["type"]) != "total_board" {
		t.Fatalf("first legacy type = %v, want total_board", first["type"])
	}
	if intAt(t, first, "total_nums") != 12 || intAt(t, first, "total_page") != 3 || intAt(t, first, "nums") != 5 {
		t.Fatalf("first board paging = %#v", first)
	}
	if intAt(t, first, "page") != 2 {
		t.Fatalf("first board page = %v", first["page"])
	}
	rows := objectAt(t, first, "body")["list"].([]any)
	if len(rows) != 5 {
		t.Fatalf("page 2 rows = %d, want 5", len(rows))
	}
	// 越界页夹到末页: 12 条里第 3 页只剩 2 条。
	last := listOf(t, env.call("POST", "/api/v5/get_rank_list_3", map[string]any{"page": 99, "row": 5, "total": 12}))
	lastFirst := last[0].(map[string]any)
	if intAt(t, lastFirst, "page") != 3 {
		t.Fatalf("clamped page = %v, want 3", lastFirst["page"])
	}
	if got := len(objectAt(t, lastFirst, "body")["list"].([]any)); got != 2 {
		t.Fatalf("clamped rows = %d, want 2", got)
	}
	// 其余三张榜不受 row/total 影响, 仍是第 1 页 10 条。
	second := boards[1].(map[string]any)
	if intAt(t, second, "page") != 1 || intAt(t, second, "nums") != 10 {
		t.Fatalf("second board paging = %#v", second)
	}
}

func TestUserDesignation(t *testing.T) {
	env := newTestEnv(t)

	for _, method := range []string{"GET", "POST"} {
		data := dataOf(t, env.call(method, "/api/v5/get_user_designation", nil))
		exam := objectAt(t, data, "exam")
		if intAt(t, exam, "guanzhi") != 0 || intAt(t, exam, "zhengji") != 0 {
			t.Fatalf("%s exam = %#v", method, exam)
		}
		if text(exam["is_normal"]) != "Y" {
			t.Fatalf("%s is_normal = %v", method, exam["is_normal"])
		}
		if intAt(t, objectAt(t, data, "jiaren"), "is_list") != 1 {
			t.Fatalf("%s jiaren = %#v", method, data["jiaren"])
		}
		if intAt(t, objectAt(t, data, "gongzi"), "is_list") != 0 {
			t.Fatalf("%s gongzi = %#v", method, data["gongzi"])
		}
	}

	env.update(func(role *roledata.Role) error {
		role.Doc["officialType"] = int64(3)
		role.Doc["officialAchievement"] = int64(250)
		return nil
	})
	data := dataOf(t, env.call("GET", "/api/v5/get_user_designation", nil))
	exam := objectAt(t, data, "exam")
	if intAt(t, exam, "guanzhi") != 3 || intAt(t, exam, "zhengji") != 250 {
		t.Fatalf("exam after update = %#v", exam)
	}
}

func TestMicroBoards(t *testing.T) {
	env := newTestEnv(t)

	for _, method := range []string{"GET", "POST"} {
		boards := listOf(t, env.call(method, "/api/v5/get_micro_all_board", map[string]any{"page": 1}))
		if len(boards) != 4 {
			t.Fatalf("%s micro all boards = %d, want 4", method, len(boards))
		}
		if intAt(t, boards[0].(map[string]any), "board_type") != 1 {
			t.Fatalf("%s first board = %#v", method, boards[0])
		}
	}
	paged := listOf(t, env.call("POST", "/api/v5/get_micro_all_board", map[string]any{"page": 2}))
	for index, value := range paged {
		if page := intAt(t, value.(map[string]any), "page"); page != 2 {
			t.Fatalf("micro board %d page = %d, want 2", index, page)
		}
	}

	for _, method := range []string{"GET", "POST"} {
		single := dataOf(t, env.call(method, "/api/v5/get_micro_single_board/2", map[string]any{"page": 1}))
		if intAt(t, single, "board_type") != 2 {
			t.Fatalf("%s single board = %#v", method, single)
		}
		if got := len(objectAt(t, single, "body")["list"].([]any)); got != 10 {
			t.Fatalf("%s single board rows = %d, want 10", method, got)
		}
	}
	failOf(t, env.call("GET", "/api/v5/get_micro_single_board/7", nil), codeBusiness, "排行榜不存在或已关闭")
}

func TestOfficialPatterns(t *testing.T) {
	env := newTestEnv(t)
	patterns := env.module.OfficialPatterns()
	if len(patterns) != 21 {
		t.Fatalf("OfficialPatterns() = %d, want 21", len(patterns))
	}
	want := []string{
		pathRankList2,
		pathRankList3,
		pathUserDesignation,
		pathMicroAllBoard,
		pathMicroSingleBoard,
	}
	for _, expected := range want {
		found := false
		for _, pattern := range patterns {
			if pattern == expected {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("OfficialPatterns() missing %q", expected)
		}
	}
}

func TestCheckEmailWhite(t *testing.T) {
	env := newTestEnv(t)
	if auth := intAt(t, dataOf(t, env.call("POST", "/api/v5/check_email_white", map[string]any{"email": "nobody@example.com"})), "auth"); auth != 0 {
		t.Fatalf("default auth = %d, want 0", auth)
	}
	env.saveState(func(st *state) { st.EmailAuth["test@example.com"] = 2 })
	if auth := intAt(t, dataOf(t, env.call("POST", "/api/v5/check_email_white", map[string]any{"email": "TEST@example.com"})), "auth"); auth != 2 {
		t.Fatalf("whitelisted auth = %d, want 2", auth)
	}
	if auth := intAt(t, dataOf(t, env.call("GET", "/api/v5/check_email_white?email=test%40example.com", nil)), "auth"); auth != 2 {
		t.Fatalf("GET auth = %d, want 2", auth)
	}
}

func TestExchangeYashi(t *testing.T) {
	env := newTestEnv(t)
	body := map[string]any{"id": 1, "number": 1, "type": 1, "currencyVersion": 7, "trans_id": "y1"}
	data := dataOf(t, env.call("POST", "/api/v5/exchange_yashi_welfare_reward", body))
	if point := intAt(t, data, "yashiWelfarePoint"); point != 300 {
		t.Fatalf("point = %d, want 300", point)
	}
	if intAt(t, data, "currencyVersion") != 7 {
		t.Fatalf("currencyVersion = %v", data["currencyVersion"])
	}
	item, err := env.module.service.eco.Item(t.Context(), "acc", 1, "flysandwalkrockcanye")
	if err != nil {
		t.Fatal(err)
	}
	if item.Count != 1 {
		t.Fatalf("residue count = %d, want 1", item.Count)
	}

	// 同一 trans_id 重放: 不再扣额度、不再发货。
	replay := dataOf(t, env.call("POST", "/api/v5/exchange_yashi_welfare_reward", body))
	if intAt(t, replay, "yashiWelfarePoint") != 300 {
		t.Fatalf("replay point = %v", replay["yashiWelfarePoint"])
	}
	item, err = env.module.service.eco.Item(t.Context(), "acc", 1, "flysandwalkrockcanye")
	if err != nil {
		t.Fatal(err)
	}
	if item.Count != 1 {
		t.Fatalf("replay granted again: count = %d", item.Count)
	}

	// 额度不足 (700 > 300) 且未配置的 id 一律拒绝。
	failOf(t, env.call("POST", "/api/v5/exchange_yashi_welfare_reward", map[string]any{
		"id": 2, "number": 1, "type": 1, "trans_id": "y2",
	}), codeBusiness, "可用额度不足")
	failOf(t, env.call("POST", "/api/v5/exchange_yashi_welfare_reward", map[string]any{
		"id": 999999, "number": 1, "type": 1,
	}), codeBusiness, "该福利不存在")

	// type=2 固定凝神丹, 5 额度/个。
	data = dataOf(t, env.call("POST", "/api/v5/exchange_yashi_welfare_reward", map[string]any{
		"id": 1, "number": 1, "type": 2, "trans_id": "y3",
	}))
	if intAt(t, data, "yashiWelfarePoint") != 295 {
		t.Fatalf("point after ningshendan = %v", data["yashiWelfarePoint"])
	}
	item, err = env.module.service.eco.Item(t.Context(), "acc", 1, "ningshendan")
	if err != nil {
		t.Fatal(err)
	}
	if item.Count != 1 {
		t.Fatalf("ningshendan count = %d", item.Count)
	}
	if point := env.state().Yashi.Point; point > YashiMaxPoint {
		t.Fatalf("point %d exceeds cap %d", point, YashiMaxPoint)
	}
}

func TestJoinFamilyAndSectShop(t *testing.T) {
	env := newTestEnv(t)
	data := dataOf(t, env.call("POST", "/api/v5/join_family", map[string]any{"familyId": "shaolin", "currencyVersion": 7}))
	if intAt(t, data, "currencyVersion") != 7 {
		t.Fatalf("currencyVersion = %v", data["currencyVersion"])
	}
	if family := familyOf(env.role(), env.state()); family != "shaolin" {
		t.Fatalf("role family = %q, want shaolin", family)
	}
	// 重复加入同门派是幂等的。
	dataOf(t, env.call("POST", "/api/v5/join_family", map[string]any{"familyId": "shaolin", "currencyVersion": 7}))
	failOf(t, env.call("POST", "/api/v5/join_family", map[string]any{"familyId": "nope", "currencyVersion": 7}), codeBusiness, "参数异常")
	failOf(t, env.call("POST", "/api/v5/join_family", map[string]any{"familyId": "youxia", "currencyVersion": 7}), codeBusiness, "参数异常")

	env.credit("bmaterials1", 20)
	shop := dataOf(t, env.call("POST", "/api/v5/get_sect_supportShop", map[string]any{"familyId": "shaolin"}))
	if intAt(t, shop, "exchangeLimit") != 1 || intAt(t, shop, "exchangeTimes") != 0 {
		t.Fatalf("shop counters = %#v", shop)
	}
	items := shop["list"].([]any)
	if len(items) != 6 {
		t.Fatalf("shop list = %d, want 6 shelf items", len(items))
	}
	states := map[int64]int64{}
	for _, item := range items {
		row := item.(map[string]any)
		states[number(row["id"])] = number(row["state"])
	}
	if states[100] != 1 || states[110] != 0 {
		t.Fatalf("item states = %#v", states)
	}

	bought := dataOf(t, env.call("POST", "/api/v5/buy_sect_supportGoods", map[string]any{"familyId": "shaolin", "id": 100}))
	costList := bought["costList"].([]any)
	if len(costList) != 1 || text(costList[0].(map[string]any)["id"]) != "bmaterials1" || number(costList[0].(map[string]any)["number"]) != 5 {
		t.Fatalf("costList = %#v", bought["costList"])
	}
	gainList := bought["gainList"].([]any)
	if len(gainList) != 1 || text(gainList[0].(map[string]any)["id"]) != "renown" || number(gainList[0].(map[string]any)["number"]) != 10 {
		t.Fatalf("gainList = %#v", bought["gainList"])
	}
	if balance := env.ledgerBalance("bmaterials1"); balance != 15 {
		t.Fatalf("bmaterials1 = %d, want 15", balance)
	}
	if balance := env.ledgerBalance("renown"); balance != 10 {
		t.Fatalf("renown = %d, want 10", balance)
	}
	// 每日次数 1 用完后重放被拒。
	failOf(t, env.call("POST", "/api/v5/buy_sect_supportGoods", map[string]any{"familyId": "shaolin", "id": 100}), codeBusiness, "本日兑换次数已达上限")
}

func TestSectShopInsufficient(t *testing.T) {
	env := newTestEnv(t)
	dataOf(t, env.call("POST", "/api/v5/join_family", map[string]any{"familyId": "shaolin", "currencyVersion": 7}))
	failOf(t, env.call("POST", "/api/v5/buy_sect_supportGoods", map[string]any{"familyId": "shaolin", "id": 100}), codeBusiness, "三合土不足")
	if balance := env.ledgerBalance("bmaterials1"); balance != 0 {
		t.Fatalf("insufficient buy changed balance: %d", balance)
	}
	failOf(t, env.call("POST", "/api/v5/get_sect_supportShop", map[string]any{"familyId": "emei"}), codeBusiness, "需要加入门派才能进入")
}

func TestPVPVerify(t *testing.T) {
	env := newTestEnv(t)
	valid := map[string]any{
		"roleDatas": map[string]any{
			"selfCreatedSkillData": []any{
				map[string]any{"id": "s1", "templateId": 3},
			},
			"roleAttrData": map[string]any{"looks": 22, "qiMax": 1000, "atk": 120},
		},
	}
	data := dataOf(t, env.call("POST", "/api/v5/pvp_roleData_verify", valid))
	if intAt(t, data, "verify") != 1 {
		t.Fatalf("verify = %v", data["verify"])
	}
	st := env.state()
	if st.PVP.SkillCount != 1 || st.PVP.RoleDatas == "" {
		t.Fatalf("pvp snapshot = %#v", st.PVP)
	}
	failOf(t, env.call("POST", "/api/v5/pvp_roleData_verify", map[string]any{}), codeBusiness, "数据非法")
	failOf(t, env.call("POST", "/api/v5/pvp_roleData_verify", map[string]any{
		"roleDatas": map[string]any{
			"selfCreatedSkillData": []any{map[string]any{"id": "s1"}},
			"roleAttrData":         map[string]any{"looks": 22},
		},
	}), codeCheat, "请公平公正的参与游戏")
}

func TestGainLogs(t *testing.T) {
	env := newTestEnv(t)
	entry := map[string]any{"type": 1, "logData": map[string]any{"itemId": "x", "num": 1}, "key": "k1"}
	data := dataOf(t, env.call("POST", "/api/v5/report_gain_log", map[string]any{"log_data": []any{entry}}))
	if _, exists := data["dataVer"]; !exists {
		t.Fatalf("report response missing dataVer: %#v", data)
	}
	if got := len(env.state().GainLogs); got != 1 {
		t.Fatalf("gain logs = %d, want 1", got)
	}
	// 同 key 重放: 成功但不重复落盘。
	dataOf(t, env.call("POST", "/api/v5/report_gain_log", map[string]any{"log_data": []any{entry}}))
	if got := len(env.state().GainLogs); got != 1 {
		t.Fatalf("replay appended: %d", got)
	}
	entry2 := map[string]any{"type": 2, "logData": map[string]any{"itemId": "y"}, "key": "k2"}
	dataOf(t, env.call("POST", "/api/v5/report_gain_log", map[string]any{"log_data": []any{entry2}}))
	if got := len(env.state().GainLogs); got != 2 {
		t.Fatalf("gain logs = %d, want 2", got)
	}
	failOf(t, env.call("POST", "/api/v5/report_gain_log", map[string]any{"log_data": []any{}}), codeBusiness, "日志数据非法")

	// 默认拒绝继承奖励, 显式放开后 errcode=0。
	failOf(t, env.call("GET", "/api/v5/check_user_gain_log", nil), codeBusiness, "尚未达到本期继承奖励条件")
	env.saveState(func(st *state) {
		value := int64(0)
		st.Inherit.HasGainLog = &value
	})
	if got := intAt(t, dataOf(t, env.call("GET", "/api/v5/check_user_gain_log", nil)), "hasGain"); got != 0 {
		t.Fatalf("hasGain = %d", got)
	}
}

func TestRechargeBenefits(t *testing.T) {
	env := newTestEnv(t)
	info := dataOf(t, env.call("GET", "/api/v5/get_recharge_benefits_info", nil))
	if intAt(t, info, "totalRecharge") != 0 {
		t.Fatalf("totalRecharge = %v", info["totalRecharge"])
	}
	if len(info["giftList"].([]any)) != 2 || len(info["goodsList"].(map[string]any)) == 0 {
		t.Fatalf("recharge tables = %#v", info)
	}
	rewards := info["rewardList"].([]any)
	if len(rewards) != 4 {
		t.Fatalf("tiers = %d, want 4", len(rewards))
	}
	for _, row := range rewards {
		if number(row.(map[string]any)["state"]) != 0 {
			t.Fatalf("tier state = %#v", row)
		}
	}

	failOf(t, env.call("POST", "/api/v5/get_recharge_benefits_reward", map[string]any{
		"id": 1, "isEmail": 0, "dataVer": 3, "currencyVersion": 7,
	}), codeBusiness, "本轮累计充值额度不足，奖励领取失败")

	env.saveState(func(st *state) { st.Recharge.TotalRecharge = 10 })
	info = dataOf(t, env.call("GET", "/api/v5/get_recharge_benefits_info", nil))
	rewards = info["rewardList"].([]any)
	if number(rewards[0].(map[string]any)["state"]) != 1 || number(rewards[1].(map[string]any)["state"]) != 0 {
		t.Fatalf("tier states = %#v", rewards)
	}
	claimed := dataOf(t, env.call("POST", "/api/v5/get_recharge_benefits_reward", map[string]any{
		"id": 1, "isEmail": 0, "dataVer": 3, "currencyVersion": 7,
	}))
	if len(claimed["reward"].([]any)) == 0 {
		t.Fatalf("reward = %#v", claimed["reward"])
	}
	if intAt(t, claimed, "dataVer") <= 3 {
		t.Fatalf("dataVer = %v, want > 3", claimed["dataVer"])
	}
	item, err := env.module.service.eco.Item(t.Context(), "acc", 1, "xiyanshui")
	if err != nil {
		t.Fatal(err)
	}
	if item.Count == 0 {
		t.Fatalf("recharge reward not granted")
	}
	info = dataOf(t, env.call("GET", "/api/v5/get_recharge_benefits_info", nil))
	rewards = info["rewardList"].([]any)
	if number(rewards[0].(map[string]any)["state"]) != 2 {
		t.Fatalf("claimed tier state = %#v", rewards[0])
	}
	failOf(t, env.call("POST", "/api/v5/get_recharge_benefits_reward", map[string]any{
		"id": 1, "isEmail": 0, "dataVer": 4, "currencyVersion": 7,
	}), codeBusiness, "奖励已经领取")
}

func seedChallengeProgress(t *testing.T, env *testEnv, finished map[string]int64) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"version": 1, "finished": finished})
	if err != nil {
		t.Fatal(err)
	}
	env.seedDoc("_challengemap", string(raw))
}

func TestChallengeMapTasks(t *testing.T) {
	env := newTestEnv(t)
	seedChallengeProgress(t, env, map[string]int64{
		"tzfb0201": 1,
		"tzfb0202": 1,
		"tzfb0203": 1,
	})
	info := dataOf(t, env.call("GET", "/api/v5/get_challengemap_task_info/challengetask", nil))
	tasks := info["task_list"].([]any)
	if len(tasks) != 10 {
		t.Fatalf("tasks = %d, want 10", len(tasks))
	}
	if number(tasks[0].(map[string]any)["state"]) != 1 {
		t.Fatalf("task 1 state = %#v", tasks[0])
	}
	if number(tasks[1].(map[string]any)["state"]) != 0 {
		t.Fatalf("task 2 state = %#v", tasks[1])
	}
	maps := info["map_list"].([]any)
	found := false
	for _, row := range maps {
		value := row.(map[string]any)
		if text(value["map_id"]) == "tzfb0201" {
			found = true
			if number(value["times"]) != 1 {
				t.Fatalf("map times = %#v", value)
			}
		}
	}
	if !found {
		t.Fatalf("map_list missing tzfb0201: %#v", maps)
	}

	claimed := dataOf(t, env.call("POST", "/api/v5/get_challengemap_task_reward", map[string]any{
		"activityId": "challengetask", "isEmail": 0, "dataVer": 3, "currencyVersion": 7,
	}))
	if len(claimed["reward"].([]any)) != 2 {
		t.Fatalf("reward = %#v", claimed["reward"])
	}
	updates := claimed["taskUpdateList"].([]any)
	if len(updates) != 1 || number(updates[0].(map[string]any)["state"]) != 2 {
		t.Fatalf("taskUpdateList = %#v", updates)
	}
	failOf(t, env.call("POST", "/api/v5/get_challengemap_task_reward", map[string]any{
		"activityId": "challengetask", "isEmail": 0, "dataVer": 4, "currencyVersion": 7,
	}), codeBusiness, "当前无可领取奖励")

	info = dataOf(t, env.call("GET", "/api/v5/get_challengemap_task_info/challengetask", nil))
	if number(info["task_list"].([]any)[0].(map[string]any)["state"]) != 2 {
		t.Fatalf("claimed task state = %#v", info["task_list"].([]any)[0])
	}

	// 官方活动窗口 2026-07-09..2026-09-30; 窗口外拒绝。
	env.now = env.now.AddDate(0, 6, 0)
	failOf(t, env.call("GET", "/api/v5/get_challengemap_task_info/challengetask", nil), codeBusiness, "活动未开启或者已结束")
}

func TestMerchantEventInfo(t *testing.T) {
	env := newTestEnv(t)
	data := dataOf(t, env.call("POST", "/api/v5/get_merchant_event_info", map[string]any{
		"activityId": "canyechoicemarket", "currencyVersion": 1,
	}))
	location := data["location"].([]any)
	if text(location[0]) != "fb221" || text(location[1]) != "fb221_25" {
		t.Fatalf("location = %#v", location)
	}
	if data["hongDianState"] != false {
		t.Fatalf("hongDianState = %#v", data["hongDianState"])
	}
	env.credit("canyechoice", 5)
	data = dataOf(t, env.call("POST", "/api/v5/get_merchant_event_info", map[string]any{
		"activityId": "canyechoicemarket", "currencyVersion": 1,
	}))
	if data["hongDianState"] != true {
		t.Fatalf("hongDianState with currency = %#v", data["hongDianState"])
	}
	data = dataOf(t, env.call("POST", "/api/v5/get_merchant_event_info", map[string]any{
		"activityId": "martialexchange", "currencyVersion": 1,
	}))
	if data["hongDianState"] != false {
		t.Fatalf("martialexchange hongDianState = %#v", data["hongDianState"])
	}
	failOf(t, env.call("POST", "/api/v5/get_merchant_event_info", map[string]any{
		"activityId": "unknown", "currencyVersion": 1,
	}), codeBusiness, "参数异常！")
	failOf(t, env.call("POST", "/api/v5/get_merchant_event_info", map[string]any{
		"activityId": "martialexchange",
	}), codeBusiness, "参数异常！")
}
