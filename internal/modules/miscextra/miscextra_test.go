package miscextra

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
)

func TestGetBoard(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	peer := roledata.Identity{AccountID: "peer", UserID: 2}
	seedBoardSave(env, peer, `[{"name":"peer","kongfu":"200.5","money":"2000","yueli":1,"head":7,"portrait":12,"officialType":2,"officialAchievement":50},{"tail":true}]`)

	data := dataOf(t, env.call("POST", "/api/v5/get_board/1", map[string]any{"page": 1}))
	if intAt(t, data, "board_type") != 1 || intAt(t, data, "nums") != 10 {
		t.Fatalf("board meta = %#v", data)
	}
	rows := boardRows(t, data, 2)
	if intAt(t, rows[0], "userid") != 2 || text(rows[0]["name"]) != "peer" || rows[0]["kongfu"] != 200.5 {
		t.Fatalf("winner = %#v, want peer with kongfu 200.5", rows[0])
	}
	if intAt(t, rows[0], "sort") != 1 || text(rows[0]["grade"]) != "壹" || text(rows[0]["dsc"]) == "" {
		t.Fatalf("winner rank fields = %#v", rows[0])
	}
	if intAt(t, rows[0], "head") != 7 || intAt(t, rows[0], "portrait") != 12 ||
		intAt(t, rows[0], "guanzhi") != 2 || intAt(t, rows[0], "zhengji") != 50 {
		t.Fatalf("winner brief fields = %#v, want head/portrait/guanzhi/zhengji", rows[0])
	}
	mine := objectAt(t, objectAt(t, data, "body"), "mine")
	if text(mine["name"]) != "tester" || intAt(t, mine, "sort") != 2 {
		t.Fatalf("mine = %#v, want tester in second place", mine)
	}

	peerData := dataOf(t, env.callAs(peer, "POST", "/api/v5/get_board/1", nil))
	peerMine := objectAt(t, objectAt(t, peerData, "body"), "mine")
	if text(peerMine["name"]) != "peer" || intAt(t, peerMine, "sort") != 1 {
		t.Fatalf("peer mine = %#v, want peer in first place", peerMine)
	}

	wealth := dataOf(t, env.call("POST", "/api/v5/get_board/2", nil))
	if first := boardRows(t, wealth, 2)[0]; intAt(t, first, "money") != 2000 {
		t.Fatalf("first wealth row = %#v, want peer's saved silver", first)
	}
	if _, err := env.module.Service().eco.GrantCurrencies(t.Context(), "acc", 1, []economy.CurrencyDelta{
		{Currency: "money", Amount: 1500},
	}); err != nil {
		t.Fatal(err)
	}
	wealth = dataOf(t, env.call("POST", "/api/v5/get_board/2", nil))
	if first := boardRows(t, wealth, 2)[0]; intAt(t, first, "money") != 2700 || text(first["name"]) != "tester" {
		t.Fatalf("first wealth row = %#v, want tester's updated silver", first)
	}
	fame := dataOf(t, env.call("POST", "/api/v5/get_board/3", nil))
	if first := boardRows(t, fame, 2)[0]; intAt(t, first, "yueli") != 3000 || text(first["name"]) != "tester" {
		t.Fatalf("first fame row = %#v, want tester's current experience", first)
	}
	failOf(t, env.call("POST", "/api/v5/get_board/7", nil), codeBusiness, "排行榜不存在或已关闭")
}

func TestBoardSectAndTies(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	peer := roledata.Identity{AccountID: "peer", UserID: 2}
	seedBoardSave(env, peer, `{"name":"peer","kongfu":100,"family":{"name":"shaolin"}}`)
	seedBoardSave(env, roledata.Identity{AccountID: "other", UserID: 3}, `{"name":"other","kongfu":999,"family":{"name":"emei"}}`)
	seedBoardSave(env, roledata.Identity{AccountID: "old", UserID: 4}, `{"name":"old","kongfu":200,"_miscextra":"{\"sect\":{\"familyId\":\"shaolin\"}}"}`)
	seedBoardSave(env, roledata.Identity{AccountID: "unused", UserID: 5}, `{"name":"unused","kongfu":"NaN"}`)
	seedBoardSave(env, roledata.Identity{AccountID: "broken", UserID: 6}, `{`)

	noSect := dataOf(t, env.call("POST", "/api/v5/get_board/4", nil))
	boardRows(t, noSect, 0)
	if mine := objectAt(t, objectAt(t, noSect, "body"), "mine"); text(mine["sort"]) != "未入榜" {
		t.Fatalf("mine without a sect = %#v", mine)
	}

	env.seedFamily("shaolin")
	sect := dataOf(t, env.callAs(peer, "POST", "/api/v5/get_board/4", map[string]any{"page": 99}))
	if text(sect["title"]) != "少林派" || intAt(t, sect, "page") != 1 {
		t.Fatalf("sect metadata = %#v", sect)
	}
	wantNames := []string{"old", "tester", "peer"}
	for index, row := range boardRows(t, sect, 3) {
		if text(row["name"]) != wantNames[index] || text(row["menpai"]) != "少林派" || intAt(t, row, "sort") != int64(index+1) {
			t.Fatalf("sect row %d = %#v, want %s with its list position", index, row, wantNames[index])
		}
	}
	mine := objectAt(t, objectAt(t, sect, "body"), "mine")
	if intAt(t, mine, "sort") != 2 || text(mine["grade"]) != "贰" {
		t.Fatalf("tied mine = %#v, want shared rank 2", mine)
	}
	global := dataOf(t, env.call("POST", "/api/v5/get_board/1", nil))
	if first := boardRows(t, global, 4)[0]; text(first["name"]) != "other" {
		t.Fatalf("global winner = %#v, want other", first)
	}
}

func TestBoardTieAcrossAccountIDs(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	env.seedDoc("money", int64(1<<53))
	peer := roledata.Identity{AccountID: "peer", UserID: 1}
	seedBoardSave(env, peer, `{"name":"peer","money":9007199254740993}`)
	path := "/api/v5/get_board/2"
	wealth := dataOf(t, env.callAs(peer, "POST", path, nil))
	if first := boardRows(t, wealth, 2)[0]; text(first["name"]) != "peer" {
		t.Fatalf("first = %#v, want peer with one more silver", first)
	}

	env.seedDoc("money", int64(1<<53)+1)
	wealth = dataOf(t, env.callAs(peer, "POST", path, nil))
	rows := boardRows(t, wealth, 2)
	if text(rows[0]["name"]) != "tester" || text(rows[1]["name"]) != "peer" {
		t.Fatalf("tied rows = %#v, want tester then peer", rows)
	}
	mine := objectAt(t, objectAt(t, wealth, "body"), "mine")
	if intAt(t, mine, "sort") != 1 || text(mine["name"]) != "peer" {
		t.Fatalf("mine = %#v, want peer at shared rank 1", mine)
	}
}

func TestBoardCollectionScores(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	for userID := range int64(11) {
		id := roledata.Identity{AccountID: fmt.Sprintf("collection-%d", userID), UserID: userID + 2}
		seedBoardSave(env, id, `{"name":"collector","book_point":2,"collectScore":3,"shenBingItemsNum":4}`)
	}
	seedBoardSave(env, roledata.Identity{AccountID: "legacy", UserID: 13},
		`[{"name":"legacy","literaryBoxNum":"10","weaponScore":5,"armorScore":6,"shenBingItemsNum":9}]`)

	for _, boardType := range []int{5, 8, 9} {
		t.Run(fmt.Sprintf("board %d", boardType), func(t *testing.T) {
			path := fmt.Sprintf("/api/v5/get_board/%d", boardType)
			full := dataOf(t, env.call("POST", path, nil))
			if first := boardRows(t, full, 12)[0]; text(first["name"]) != "legacy" {
				t.Fatalf("first row = %#v, want legacy", first)
			}
			mine := objectAt(t, objectAt(t, full, "body"), "mine")
			if text(mine["sort"]) != "未入榜" {
				t.Fatalf("mine without saved score = %#v", mine)
			}
			page := dataOf(t, env.call("POST", path, map[string]any{"page": 99}))
			if intAt(t, page, "page") != 2 || intAt(t, page, "total_page") != 2 || intAt(t, page, "total_nums") != 12 {
				t.Fatalf("page metadata = %#v", page)
			}
			if first := boardRows(t, page, 2)[0]; intAt(t, first, "sort") != 11 || text(first["grade"]) != "11" {
				t.Fatalf("second page starts at %#v, want rank 11", first)
			}
		})
	}
}

func seedBoardSave(env *testEnv, id roledata.Identity, document string) {
	env.t.Helper()
	if err := env.saves.PutRoleSave(env.t.Context(), saves.RoleSave{
		AccountID: id.AccountID,
		UserID:    id.UserID,
		SlotIndex: 1,
		Document:  []byte(document),
	}); err != nil {
		env.t.Fatal(err)
	}
}

func seedBoardPages(env *testEnv) {
	env.seedFamily("shaolin")
	for i := range int64(12) {
		id := roledata.Identity{AccountID: fmt.Sprintf("ranked-%d", i), UserID: i + 2}
		seedBoardSave(env, id, `{"name":"ranked","kongfu":200,"yueli":20,"money":30,"family":{"name":"shaolin"}}`)
	}
}

func boardRows(t *testing.T, board map[string]any, count int) []map[string]any {
	t.Helper()
	list, ok := objectAt(t, board, "body")["list"].([]any)
	if !ok || len(list) != count {
		t.Fatalf("body.list = %#v, want %d rows", list, count)
	}
	rows := make([]map[string]any, 0, count)
	for _, value := range list {
		row, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("board row = %#v, want an object", value)
		}
		rows = append(rows, row)
	}
	return rows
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

	seedBoardPages(env)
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
	rows := boardRows(t, first, 5)
	if intAt(t, rows[0], "userid") != 7 || intAt(t, rows[0], "sort") != 6 {
		t.Fatalf("first row on page 2 = %#v, want userid 7 at position 6", rows[0])
	}
	if mine := objectAt(t, objectAt(t, first, "body"), "mine"); intAt(t, mine, "sort") != 13 {
		t.Fatalf("mine = %#v, want full-list rank despite total limit", mine)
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
	wide := listOf(t, env.call("POST", "/api/v5/get_rank_list_3", map[string]any{
		"page": 99, "row": int64(1 << 62), "total": math.MaxInt64,
	}))
	wideFirst := wide[0].(map[string]any)
	if intAt(t, wideFirst, "page") != 1 || intAt(t, wideFirst, "total_page") != 1 {
		t.Fatalf("large page size metadata = %#v, want one page", wideFirst)
	}
	boardRows(t, wideFirst, 13)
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

	env.seedDoc("officialAchievement", "-10")
	data = dataOf(t, env.call("POST", "/api/v5/get_user_designation", nil))
	exam = objectAt(t, data, "exam")
	if intAt(t, exam, "guanzhi") != 3 || intAt(t, exam, "zhengji") != -10 || text(exam["is_normal"]) != "N" {
		t.Fatalf("exam with negative achievement = %#v", exam)
	}
}

func TestMicroBoards(t *testing.T) {
	env := newTestEnv(t)
	seedBoardPages(env)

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
		if first := boardRows(t, single, 10)[0]; text(first["name"]) != "tester" || intAt(t, first, "money") != 1200 {
			t.Fatalf("%s wealth leader = %#v, want tester's saved silver", method, first)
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
	// 未拥有雅士时即使有种子额度也必须拒绝（G2-43 授权闸门）。
	failOf(t, env.call("POST", "/api/v5/exchange_yashi_welfare_reward", body), codeBusiness, "尚未拥有江湖雅士，请先申请或续费。")
	if got := env.state().Yashi.Point; got != YashiSeedPoint {
		t.Fatalf("point after denied exchange = %d, want %d", got, YashiSeedPoint)
	}
	env.seedDoc("_shop", map[string]any{
		"privilege": map[string]any{"yashi_expired_time": env.now.Add(30 * 24 * time.Hour).Unix()},
	})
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
	// 凝神丹是角色档货币 (Homeland 陪练/任务奖励同一账), 不是背包物品。
	if got := env.role().Currency("ningshendan"); got != 1 {
		t.Fatalf("ningshendan currency = %d, want 1", got)
	}
	item, err = env.module.service.eco.Item(t.Context(), "acc", 1, "ningshendan")
	if err != nil {
		t.Fatal(err)
	}
	if item.Count != 0 {
		t.Fatalf("ningshendan leaked into items: count = %d", item.Count)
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

func TestCompensateLegacyViewingOrders(t *testing.T) {
	env := newTestEnv(t)
	baseExpiry := env.now.Unix() + 4*24*3600
	env.seedDoc("_misc", map[string]any{
		"viewing": map[string]any{"privilegeExpired": baseExpiry, "buyTimes": 2},
	})
	env.seedDoc("_miscextra", `{"version":1,"recharge":{"localOrders":{"old-1":102,"old-2":102}}}`)

	if err := env.module.service.CompensateLegacyViewing(t.Context(), "acc", 1); err != nil {
		t.Fatalf("compensate: %v", err)
	}
	role := env.role()
	viewing := role.Doc["_misc"].(map[string]any)["viewing"].(map[string]any)
	want := baseExpiry + 2*10*24*3600
	if got := number(viewing["privilegeExpired"]); got != want {
		t.Fatalf("viewing expiry after compensation = %d, want %d", got, want)
	}
	// 幂等：再次执行不再加天数。
	if err := env.module.service.CompensateLegacyViewing(t.Context(), "acc", 1); err != nil {
		t.Fatalf("second compensate: %v", err)
	}
	role = env.role()
	viewing = role.Doc["_misc"].(map[string]any)["viewing"].(map[string]any)
	if got := number(viewing["privilegeExpired"]); got != want {
		t.Fatalf("compensation not idempotent: %d vs %d", got, want)
	}
}

func TestCompensateViewingRepairsOverAddedDays(t *testing.T) {
	env := newTestEnv(t)
	// 模拟旧迁移：3 个订单都被错误 +10 天，剩余 52 天（应为 42 天，多补了 1 个新单的 10 天）。
	env.seedDoc("_misc", map[string]any{
		"viewing": map[string]any{
			"privilegeExpired": env.now.Unix() + 52*24*3600,
			"buyTimes":         3,
		},
	})
	env.seedDoc("_miscextra", `{"version":1,"recharge":{"localOrders":{"o1":102,"o2":102,"o3":102},"viewingCompensated":{"o1":1,"o2":1,"o3":1}}}`)
	if err := env.module.service.CompensateLegacyViewing(t.Context(), "acc", 1); err != nil {
		t.Fatalf("compensate: %v", err)
	}
	role := env.role()
	viewing := role.Doc["_misc"].(map[string]any)["viewing"].(map[string]any)
	want := env.now.Unix() + 42*24*3600
	if got := number(viewing["privilegeExpired"]); got != want {
		t.Fatalf("repaired viewing expiry = %d, want %d", got, want)
	}
}

func TestLocalRechargePaidPageProduct109(t *testing.T) {
	env := newTestEnv(t)
	called := ""
	env.module.service.SetPaidPageUnlock(func(_ context.Context, _ string, _ int64, key string) (map[string]any, error) {
		called = key
		return map[string]any{"unlocked_pages": []map[string]any{{"activity_id": "paylogincj2026"}}}, nil
	})
	receipt, handled, err := env.module.service.GrantLocalRecharge(t.Context(), "acc", 1, "order-109", "com.mkjump.fzjha.product109")
	if err != nil || !handled {
		t.Fatalf("GrantLocalRecharge handled=%v err=%v", handled, err)
	}
	if called != "com.mkjump.fzjha.product109" {
		t.Fatalf("unlock hook called with %q", called)
	}
	if got := number(receipt["points"]); got != 18 {
		t.Fatalf("points = %v, want 18", got)
	}
	if got := env.state().Recharge.TotalRecharge; got != 18 {
		t.Fatalf("totalRecharge = %d, want 18", got)
	}
	if got := env.state().Recharge.Daily[env.now.Format("20060102")]; got != 18 {
		t.Fatalf("daily recharge = %d, want 18", got)
	}
	// 同一订单重放不重复计累充。
	if _, handled, err := env.module.service.GrantLocalRecharge(t.Context(), "acc", 1, "order-109", "com.mkjump.fzjha.product109"); err != nil || !handled {
		t.Fatalf("replay handled=%v err=%v", handled, err)
	}
	if got := env.state().Recharge.TotalRecharge; got != 18 {
		t.Fatalf("totalRecharge after replay = %d, want 18", got)
	}
}

func TestYuanbaoRechargeRequiresOrderID(t *testing.T) {
	env := newTestEnv(t)
	if _, handled, err := env.module.service.GrantLocalRecharge(t.Context(), "acc", 1, "", "com.mkjump.fzjha.product1"); err == nil || !handled {
		t.Fatalf("empty order_id for yuanbao package handled=%v err=%v, want rejection", handled, err)
	}
	if got := env.state().Recharge.TotalRecharge; got != 0 {
		t.Fatalf("totalRecharge = %d, want 0 after rejection", got)
	}
	first, handled, err := env.module.service.GrantLocalRecharge(t.Context(), "acc", 1, "yb-1", "com.mkjump.fzjha.product1")
	if err != nil || !handled {
		t.Fatalf("first handled=%v err=%v", handled, err)
	}
	if got := number(first["yuanbao"]); got != 100 {
		t.Fatalf("yuanbao = %v, want 100", got)
	}
	replay, handled, err := env.module.service.GrantLocalRecharge(t.Context(), "acc", 1, "yb-1", "com.mkjump.fzjha.product1")
	if err != nil || !handled {
		t.Fatalf("replay handled=%v err=%v", handled, err)
	}
	if got := number(replay["order_id"]); got != 0 {
		_ = got
	}
	if got := env.state().Recharge.TotalRecharge; got != 6 {
		t.Fatalf("totalRecharge after replay = %d, want 6", got)
	}
}
