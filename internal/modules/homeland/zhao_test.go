package homeland

import (
	"net/http"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func peilianTestEmployee(rwID, name string, zhongCheng int64, zhaoIDs ...string) map[string]any {
	list := make([]any, 0, len(zhaoIDs))
	for _, id := range zhaoIDs {
		list = append(list, id)
	}
	return map[string]any{
		"rwId": rwID, "objId": rwID, "jobType": "peilian001", "name": name,
		"sex": "女", "age": 25, "looks": 20, "modal": "moban001",
		"character": "xingge004", "defaultZhongCheng": zhongCheng, "speedZhongCheng": 1,
		"price": 140, "price_unit": "yinpiao", "traitVal": 200,
		"trait1": "", "trait2": "", "trait3": "", "shenShi": "",
		"mobanSkill": map[string]any{}, "extra": map[string]any{"zhaoIdList": list},
		"mid": testMid, "fjId": "fb319_09",
	}
}

func zhaoRoleDoc() map[string]any {
	doc := defaultRoleDoc()
	doc["ningshendan"] = 100
	doc["currencyVersion"] = 2
	doc["jing"] = 260
	doc["jingMax"] = 500
	st := doc["_homeland"].(map[string]any)
	employees, _ := st["employees"].([]any)
	st["employees"] = append(employees,
		peilianTestEmployee("peilian001", "高级陪练", 3000, "zhaoa"),
		peilianTestEmployee("peilian002", "低级陪练", 300, "zhaoa"),
	)
	return doc
}

func TestZhaoPracticePages(t *testing.T) {
	env := newTestEnv(t, zhaoRoleDoc())

	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/get_zhao_practiceInfo", map[string]any{
		"npcId": "nope", "mid": testMid, "currencyVersion": 1,
	})); code != 1 || message != "仆人不存在" {
		t.Fatalf("unknown person: code=%d message=%q", code, message)
	}
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/get_zhao_practiceInfo", map[string]any{
		"npcId": "guanjia1001", "mid": testMid, "currencyVersion": 1,
	})); code != 1 || message != "参数异常" {
		t.Fatalf("non-peilian person: code=%d message=%q", code, message)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/get_zhao_practiceInfo", map[string]any{
		"npcId": "peilian001", "mid": testMid,
	})); code != 1 {
		t.Fatalf("missing currencyVersion errcode = %d, want 1", code)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/get_zhao_practiceInfo", map[string]any{
		"npcId": "peilian001", "mid": "abc", "currencyVersion": 1,
	})); code != 1 {
		t.Fatalf("non-numeric mid errcode = %d, want 1", code)
	}

	info := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_zhao_practiceInfo", map[string]any{
		"npcId": "peilian001", "mid": testMid, "currencyVersion": 2,
	}))
	if got := dataInt(t, info, "practice_day_num"); got != 0 {
		t.Fatalf("practice_day_num = %d, want 0", got)
	}
	if got := dataInt(t, info, "practice_max_num"); got != 7 {
		t.Fatalf("practice_max_num = %d, want 7 (level 7)", got)
	}
	if got := dataInt(t, info, "curr_num"); got != 100 {
		t.Fatalf("curr_num = %d, want 100", got)
	}
	if got := dataInt(t, info, "max_num"); got != 9999 {
		t.Fatalf("max_num = %d, want 9999", got)
	}
	if got := dataInt(t, info, "jing"); got != 260 {
		t.Fatalf("jing = %d, want 260", got)
	}
	if got := dataInt(t, info, "jing_max"); got != 500 {
		t.Fatalf("jing_max = %d, want 500", got)
	}

	// Gift appends the zhao and raises zhaoLearnNum.
	mustData(t, env.call(t, http.MethodPost, "/api/v5/gift_zhao_page", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaob", "mid": testMid,
	}))
	gifted := env.state(t)
	extra, _ := peilianEmployeeByID(gifted, "peilian001")["extra"].(map[string]any)
	ids := zhaoIDs(peilianEmployeeByID(gifted, "peilian001"))
	if len(ids) != 2 || ids[0] != "zhaoa" || ids[1] != "zhaob" {
		t.Fatalf("zhaoIdList = %v, want [zhaoa zhaob]", ids)
	}
	if learned := intAt(extra, "zhaoLearnNum"); learned != 2 {
		t.Fatalf("zhaoLearnNum = %d, want 2", learned)
	}
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/gift_zhao_page", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaob", "mid": testMid,
	})); code != 1 || message != "该招式陪练已经学习过了" {
		t.Fatalf("duplicate gift: code=%d message=%q", code, message)
	}

	// Practice rejects an unlearned zhao, then consumes the daily limit.
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/zhao_practice", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoc", "mid": testMid,
		"type": 1, "price": 0, "currencyVersion": 2,
	})); code != 1 || message != "该特殊招式你还未习得！" {
		t.Fatalf("unlearned practice: code=%d message=%q", code, message)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/zhao_practice", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoa", "mid": testMid,
		"type": 3, "price": 0, "currencyVersion": 2,
	})); code != 1 {
		t.Fatalf("bad type errcode = %d, want 1", code)
	}

	first := mustData(t, env.call(t, http.MethodPost, "/api/v5/zhao_practice", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoa", "mid": testMid,
		"type": 1, "price": 0, "currencyVersion": 2,
	}))
	if got := dataInt(t, first, "practice_day_num"); got != 1 {
		t.Fatalf("practice_day_num = %d, want 1", got)
	}
	// G7-326: zhao_practice 的 curr_num/max_num 与 get_zhao_practiceInfo 同口径
	// (凝神丹/上限), 精力另用 jing/jing_max 返回。
	if got := dataInt(t, first, "curr_num"); got != 100 {
		t.Fatalf("practice curr_num = %d, want 100 (ningshendan)", got)
	}
	if got := dataInt(t, first, "max_num"); got != 9999 {
		t.Fatalf("practice max_num = %d, want 9999", got)
	}
	if got := dataInt(t, first, "jing"); got != 260 {
		t.Fatalf("practice jing = %d, want 260", got)
	}
	if got := dataInt(t, first, "jing_max"); got != 500 {
		t.Fatalf("practice jing_max = %d, want 500", got)
	}
	second := mustData(t, env.call(t, http.MethodPost, "/api/v5/zhao_practice", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoa", "mid": testMid,
		"type": 2, "price": 30, "currencyVersion": 2,
	}))
	if got := dataInt(t, second, "curr_num"); got != 70 {
		t.Fatalf("curr_num after accelerated practice = %d, want 70", got)
	}
	if got := dataInt(t, second, "currencyVersion"); got <= 2 {
		t.Fatalf("currencyVersion = %d, want a bump above 2", got)
	}
	for day := int64(3); day <= 7; day++ {
		practiced := mustData(t, env.call(t, http.MethodPost, "/api/v5/zhao_practice", map[string]any{
			"npcId": "peilian001", "zhaoId": "zhaoa", "mid": testMid,
			"type": 1, "price": 0, "currencyVersion": 2,
		}))
		if got := dataInt(t, practiced, "practice_day_num"); got != day {
			t.Fatalf("practice_day_num = %d, want %d", got, day)
		}
	}
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/zhao_practice", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoa", "mid": testMid,
		"type": 1, "price": 0, "currencyVersion": 2,
	})); code != 1 || message != "今日就到此为止，让陪练歇息歇息吧！" {
		t.Fatalf("practice limit: code=%d message=%q", code, message)
	}

	// Next day the counter resets.
	env.now = env.now.Add(24 * time.Hour)
	reset := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_zhao_practiceInfo", map[string]any{
		"npcId": "peilian001", "mid": testMid, "currencyVersion": 2,
	}))
	if got := dataInt(t, reset, "practice_day_num"); got != 0 {
		t.Fatalf("practice_day_num after day change = %d, want 0", got)
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/zhao_practice", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoa", "mid": testMid,
		"type": 1, "price": 0, "currencyVersion": 2,
	}))

	// Forgetting costs 2300 yuanbao and drops the zhao.
	forgot := mustData(t, env.call(t, http.MethodPost, "/api/v5/forget_zhao_page", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoa", "mid": testMid,
	}))
	if got := dataInt(t, forgot, "yuanbao_num"); got != 17700 {
		t.Fatalf("yuanbao_num = %d, want 17700", got)
	}
	state := env.state(t)
	peilian := peilianEmployeeByID(state, "peilian001")
	if ids := zhaoIDs(peilian); len(ids) != 1 || ids[0] != "zhaob" {
		t.Fatalf("zhaoIdList after forget = %v, want [zhaob]", ids)
	}
	learnExtra, _ := peilian["extra"].(map[string]any)
	if learned := intAt(learnExtra, "zhaoLearnNum"); learned != 1 {
		t.Fatalf("zhaoLearnNum after forget = %d, want 1", learned)
	}
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/forget_zhao_page", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoa", "mid": testMid,
	})); code != 1 || message != "你的陪练没有学习该招式" {
		t.Fatalf("repeat forget: code=%d message=%q", code, message)
	}

	// A fidelity level without unlock cannot accelerate practice.
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/zhao_practice", map[string]any{
		"npcId": "peilian002", "zhaoId": "zhaoa", "mid": testMid,
		"type": 2, "price": 0, "currencyVersion": 2,
	})); code != 1 || message != "忠诚度等级不足，该陪练无法陪练加速" {
		t.Fatalf("locked accelerate: code=%d message=%q", code, message)
	}

	// No yuanbao left: forget refuses before touching the list.
	if _, err := env.ledger.Debit(t.Context(), wallet.Entry{
		IdempotencyKey: "drain-yuanbao", AccountID: testAccount,
		RoleID: roleBucket(testUserID), Currency: "yuanbao", Amount: 17700,
		Reference: "test",
	}); err != nil {
		t.Fatalf("draining yuanbao: %v", err)
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/gift_zhao_page", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoc", "mid": testMid,
	}))
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/forget_zhao_page", map[string]any{
		"npcId": "peilian001", "zhaoId": "zhaoc", "mid": testMid,
	})); code != 1 || message != "元宝不足" {
		t.Fatalf("forget without yuanbao: code=%d message=%q", code, message)
	}
	if ids := zhaoIDs(peilianEmployeeByID(env.state(t), "peilian001")); !containsZhao(ids, "zhaoc") {
		t.Fatalf("zhaoc was removed despite the failed charge: %v", ids)
	}
}

func peilianEmployeeByID(st *state, rwID string) map[string]any {
	for _, employee := range st.Employees {
		if empString(employee, "rwId") == rwID {
			return employee
		}
	}
	return map[string]any{}
}

func TestAllRoomPersonCounts(t *testing.T) {
	env := newTestEnv(t, zhaoRoleDoc())
	state := env.state(t)
	role := env.role(t)
	wantRooms := int64(len(env.service.houseRooms(role, state, testMid)))
	if wantRooms == 0 {
		t.Fatalf("house layout has no rooms")
	}
	wantPersons := int64(0)
	for _, employee := range state.Employees {
		if empString(employee, "mid") == testMid {
			wantPersons++
		}
	}

	rooms := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_all_numrsper", map[string]any{
		"mid": testMid, "actionType": 1,
	}))
	if got := dataInt(t, rooms, "rnum"); got != wantRooms {
		t.Fatalf("rnum = %d, want %d", got, wantRooms)
	}
	if _, ok := rooms["pnum"]; ok {
		t.Fatalf("actionType 1 leaked pnum: %v", rooms)
	}
	persons := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_all_numrsper", map[string]any{
		"mid": testMid, "actionType": "2",
	}))
	if got := dataInt(t, persons, "pnum"); got != wantPersons {
		t.Fatalf("pnum = %d, want %d", got, wantPersons)
	}
	if _, ok := persons["rnum"]; ok {
		t.Fatalf("actionType 2 leaked rnum: %v", persons)
	}
	both := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_all_numrsper", map[string]any{
		"mid": testMid,
	}))
	if dataInt(t, both, "rnum") != wantRooms || dataInt(t, both, "pnum") != wantPersons {
		t.Fatalf("default actionType = %v, want rnum=%d pnum=%d", both, wantRooms, wantPersons)
	}
	unknown := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_all_numrsper", map[string]any{
		"mid": "999",
	}))
	if dataInt(t, unknown, "rnum") != 0 || dataInt(t, unknown, "pnum") != 0 {
		t.Fatalf("unknown mid = %v, want zero counts", unknown)
	}
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/get_all_numrsper", map[string]any{})); code != 1 || message != "invalid param" {
		t.Fatalf("missing mid: code=%d message=%q", code, message)
	}
}

func mapListRoleDoc() (map[string]any, string, string) {
	content, err := loadContent()
	if err != nil {
		panic(err)
	}
	dpID, fbID := "", ""
	for id, land := range content.lands {
		if land.FBID != "fb10" {
			continue
		}
		if dpID == "" || id < dpID {
			dpID, fbID = id, land.FBID
		}
	}
	if dpID == "" {
		panic("no fb10 land in content")
	}
	doc := defaultRoleDoc()
	fq := doc["Homeland"].(map[string]any)["fq"].(map[string]any)
	land, _ := content.LandByID(dpID)
	fq["dpId"] = dpID
	fq["location"] = land.Place + land.Name
	fq["name"] = "有间客栈"
	fq["isbind"] = "Y"
	return doc, dpID, fbID
}

func TestUpdateMapList(t *testing.T) {
	doc, dpID, fbID := mapListRoleDoc()
	env := newTestEnv(t, doc)

	rows := mustArray(t, env.call(t, http.MethodPost, "/api/v5/update_maplist", map[string]any{
		"type": 1, "fbId": fbID,
	}))
	if len(rows) != 1 {
		t.Fatalf("type 1 rows = %v, want 1 row", rows)
	}
	row, _ := rows[0].(map[string]any)
	if row["dpId"] != dpID || row["mid"] != testMid || row["uid"] != "42" {
		t.Fatalf("map row = %v", row)
	}
	if row["entryRoom"] == "" {
		t.Fatalf("entryRoom is empty: %v", row)
	}

	cached := mustArray(t, env.call(t, http.MethodPost, "/api/v5/update_maplist", map[string]any{
		"type": 2, "fbId": fbID,
	}))
	if len(cached) != 1 {
		t.Fatalf("type 2 rows = %v, want the cached row", cached)
	}
	ttl := mustArray(t, env.call(t, http.MethodPost, "/api/v5/update_maplist", map[string]any{
		"type": 3, "fbId": fbID,
	}))
	if got, _ := toInt64(ttl[0]); got != -1 {
		t.Fatalf("ttl = %d, want -1", got)
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/update_maplist", map[string]any{
		"type": 4, "fbId": fbID,
	}))
	expired := mustArray(t, env.call(t, http.MethodPost, "/api/v5/update_maplist", map[string]any{
		"type": 3, "fbId": fbID,
	}))
	if got, _ := toInt64(expired[0]); got != -2 {
		t.Fatalf("ttl after clear = %d, want -2", got)
	}
	empty := mustArray(t, env.call(t, http.MethodPost, "/api/v5/update_maplist", map[string]any{
		"type": 2, "fbId": fbID,
	}))
	if len(empty) != 0 {
		t.Fatalf("type 2 after clear = %v, want empty", empty)
	}

	inherited := env.call(t, http.MethodPost, "/api/v5/update_maplist", map[string]any{
		"type": 5, "fbId": fbID, "new_userid": "42",
	})
	if inherited["data"] != "操作成功" {
		t.Fatalf("type 5 data = %v, want 操作成功", inherited["data"])
	}
	restored := mustArray(t, env.call(t, http.MethodPost, "/api/v5/update_maplist", map[string]any{
		"type": 2, "fbId": fbID,
	}))
	if len(restored) != 1 {
		t.Fatalf("type 2 after inherit = %v, want 1 row", restored)
	}

	wrongCity := mustArray(t, env.call(t, http.MethodPost, "/api/v5/update_maplist", map[string]any{
		"type": 1, "fbId": "fb25",
	}))
	if len(wrongCity) != 0 {
		t.Fatalf("type 1 for another city = %v, want empty", wrongCity)
	}
}

func testRouteDoc() map[string]any {
	doc := defaultRoleDoc()
	st := doc["_homeland"].(map[string]any)
	st["homes"] = map[string]any{
		testMid: map[string]any{
			"affairs": []any{
				map[string]any{
					"id": 1, "affair_id": 2, "biz_type": 1, "from_id": "1006",
					"userid": "1006", "objId": testMid, "affair_val": map[string]any{},
					"is_read": 0, "is_handle": 0, "is_local": 0,
					"create_time": "2026-12-01 00:00:00",
				},
			},
		},
	}
	st["employees"] = []any{
		map[string]any{
			"rwId": "puren001", "objId": "puren001", "jobType": "puren001",
			"name": "阿福", "defaultZhongCheng": 100, "speedZhongCheng": 2,
			"traitVal": 200, "trait1": "", "trait2": "", "trait3": "",
			"extra": map[string]any{}, "mid": testMid, "fjId": "fb319_01",
			"last_add_date": "2026-12-20",
		},
		map[string]any{
			"rwId": "puren002", "objId": "puren002", "jobType": "puren001",
			"name": "阿寿", "defaultZhongCheng": 50, "speedZhongCheng": 1,
			"traitVal": 200, "trait1": "", "trait2": "", "trait3": "",
			"extra": map[string]any{}, "mid": testMid, "fjId": "fb319_02",
		},
	}
	return doc
}

func TestBackdoorInheritanceAndLoyalty(t *testing.T) {
	env := newTestEnv(t, testRouteDoc())

	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_inherit_affair", nil))
	affair := env.state(t).Homes[testMid].Affairs[0]
	if affair.UserID != "2333" || affair.FromID != "2333" {
		t.Fatalf("affair owner = %q/%q, want 2333/2333", affair.UserID, affair.FromID)
	}
	before := env.yinpiao(t)
	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_inherit_yinpiao", nil))
	if got := env.yinpiao(t); got != before {
		t.Fatalf("yinpiao = %d, want unchanged %d", got, before)
	}

	rows := mustArray(t, env.call(t, http.MethodGet, "/api/v5/test_add_loyal", nil))
	if len(rows) != 2 {
		t.Fatalf("test_add_loyal rows = %v, want 2", rows)
	}
	state := env.state(t)
	first := peilianEmployeeByID(state, "puren001")
	if got := empInt(first, "defaultZhongCheng"); got != 104 {
		t.Fatalf("puren001 loyalty = %d, want 104 (2 days x speed 2)", got)
	}
	if got := empString(first, "last_add_date"); got != "2026-12-22" {
		t.Fatalf("puren001 last_add_date = %q, want 2026-12-22", got)
	}
	second := peilianEmployeeByID(state, "puren002")
	if got := empInt(second, "defaultZhongCheng"); got != 50 {
		t.Fatalf("puren002 loyalty = %d, want 50 (first run starts today)", got)
	}
	if got := empString(second, "last_add_date"); got != "2026-12-22" {
		t.Fatalf("puren002 last_add_date = %q, want 2026-12-22", got)
	}

	// Replay on the same day changes nothing.
	mustArray(t, env.call(t, http.MethodGet, "/api/v5/test_add_loyal", nil))
	if got := empInt(peilianEmployeeByID(env.state(t), "puren001"), "defaultZhongCheng"); got != 104 {
		t.Fatalf("puren001 loyalty after replay = %d, want 104", got)
	}
}

func TestBackdoorRoutesAreGated(t *testing.T) {
	env := newTestEnvWith(t, nil, true)

	paths := []string{
		"/api/v5/test_add_loyal",
		"/api/v5/test_inherit_affair",
		"/api/v5/test_inherit_yinpiao",
	}
	for _, path := range paths {
		response, status := env.callAs(t, http.MethodGet, path, nil, testAccount)
		if status != http.StatusNotFound || response != nil {
			t.Fatalf("%s without fzjhtest: status=%d response=%v, want plain 404", path, status, response)
		}
	}

	account := testAccount + "-fzjhtest"
	env.seedAccount(t, account, defaultRoleDoc())
	for _, path := range paths {
		response, status := env.callAs(t, http.MethodGet, path, nil, account)
		if status != http.StatusOK {
			t.Fatalf("%s with fzjhtest: status = %d, want 200", path, status)
		}
		if intAt(response, "errcode") != 0 {
			t.Fatalf("%s with fzjhtest: response = %v", path, response)
		}
	}
}
