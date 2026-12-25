package homeland

import (
	"net/http"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func TestHouseRoomsPreservesSharedLayoutLinks(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		room := st.home(testMid).room("fb319_05")
		room.RoomType = "tsfangjian005"
		room.IsDeleted = "Y"
		return nil
	}); err != nil {
		t.Fatalf("mark room deleted: %v", err)
	}
	role, err := env.service.readRole(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("readRole: %v", err)
	}
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	for _, room := range env.service.houseRooms(role, st, testMid) {
		if room.FjID == "fb319_05" {
			t.Fatalf("deleted room still returned")
		}
		for dir, target := range room.Links {
			if target == "fb319_05" {
				t.Fatalf("dangling link %s -> fb319_05 survived", dir)
			}
		}
	}
	layout, ok := env.service.content.House("yangzhou001")
	if !ok {
		t.Fatal("yangzhou001 layout missing")
	}
	found := false
	for _, room := range layout.Rooms {
		if room.FjID != "fb319_04" {
			continue
		}
		found = true
		if got := room.Links["right"]; got != "fb319_05" {
			t.Fatalf("shared layout link mutated: right = %q, want fb319_05", got)
		}
	}
	if !found {
		t.Fatal("fb319_04 room not in layout")
	}
}

func TestRestoreUserMapPreservesEscrowAndAffairs(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		home := st.home(testMid)
		home.Asks["yangzhou057"] = &ask{DPID: "yangzhou057", Number: 1000, Unit: "yuanbao", Aid: 7, FromID: "42"}
		home.Affairs = append(home.Affairs, &affair{ID: 7, AffairID: 5, BizType: 1})
		return nil
	}); err != nil {
		t.Fatalf("seed escrow: %v", err)
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/restore_user_map", map[string]any{"mid": testMid}))
	home := env.state(t).home(testMid)
	if home.Asks["yangzhou057"] == nil {
		t.Fatal("restore_user_map dropped 求购 escrow")
	}
	found := false
	for _, row := range home.Affairs {
		if row != nil && row.ID == 7 {
			found = true
		}
	}
	if !found {
		t.Fatal("restore_user_map dropped affairs")
	}
	if len(home.Furniture) == 0 {
		t.Fatal("restore_user_map did not reseed builtin furniture")
	}
}

func TestUpdateEmployeeExtraRestrictsFieldsAndMid(t *testing.T) {
	env := newTestEnv(t, nil)
	mustData(t, env.call(t, http.MethodPost, "/api/v5/update_employee_extra", map[string]any{
		"mid": testMid,
		"up_data": []any{map[string]any{
			"rwId": "guanjia1001", "fjId": "fb319_04", "stay_room_time": 30,
			"jobType": "menke001", "defaultZhongCheng": 4000,
			"extra": map[string]any{"ease": 1},
		}},
	}))
	employee := env.state(t).findEmployee("guanjia1001")
	if employee == nil {
		t.Fatal("manager missing")
	}
	if got := empInt(employee, "defaultZhongCheng"); got != 3000 {
		t.Fatalf("defaultZhongCheng overwritten: %d", got)
	}
	if got := empString(employee, "jobType"); got != "guanjia001" {
		t.Fatalf("jobType overwritten: %q", got)
	}
	if got := empString(employee, "fjId"); got != "fb319_04" {
		t.Fatalf("fjId = %q, want fb319_04", got)
	}
	extra, _ := employee["extra"].(map[string]any)
	if got, _ := toInt64(extra["ease"]); got != 1 {
		t.Fatalf("extra.ease = %v, want 1", extra["ease"])
	}
	failfCode(t, env.call(t, http.MethodPost, "/api/v5/update_employee_extra", map[string]any{
		"mid":     "no-such-home",
		"up_data": []any{map[string]any{"rwId": "guanjia1001", "fjId": "x"}},
	}), 1)
}

func TestAddEmployeeRejectsStaleOrForeignCandidate(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		st.Lists[employeeListKey("npcA", testMid)] = &candidateList{
			JobType: "puren001", Mid: testMid, Day: env.service.today(),
			Cands: []map[string]any{{
				"hid": "h1", "state": int64(0), "jobType": "puren001",
				"name": "候选", "price": 10, "price_unit": "yinpiao", "npcId": "npcA",
			}},
		}
		return nil
	}); err != nil {
		t.Fatalf("seed candidate: %v", err)
	}
	failfCode(t, env.call(t, http.MethodPost, "/api/v5/add_employee", map[string]any{
		"mid": testMid, "hid": "h1", "objId": "pr_x", "npcId": "npcB",
	}), 1)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		rec := st.Lists[employeeListKey("npcA", testMid)]
		rec.Cands[0]["state"] = int64(1)
		return nil
	}); err != nil {
		t.Fatalf("invalidate candidate: %v", err)
	}
	failfCode(t, env.call(t, http.MethodPost, "/api/v5/add_employee", map[string]any{
		"mid": testMid, "hid": "h1", "objId": "pr_x", "npcId": "npcA",
	}), 1)
}

func TestVersionDriftReturnsDataVer(t *testing.T) {
	env := newTestEnv(t, nil)
	items := env.service.builtinItems("tsfangjian011")
	if len(items) == 0 {
		t.Fatal("tsfangjian011 has no builtin furniture for test")
	}
	response := env.call(t, http.MethodPost, "/api/v5/putin_furniture", map[string]any{
		"mid": testMid, "fjId": "fb319_04", "jjId": items[0], "ver": "999999",
	})
	code, _ := mustFail(t, response)
	if code != -1 {
		t.Fatalf("version drift errcode = %d, want -1", code)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("version drift response missing data: %#v", response)
	}
	ver, _ := toInt64(data["ver"])
	if ver <= 0 {
		t.Fatalf("version drift data.ver = %v, want positive", data["ver"])
	}
}

func TestAskRefundFailureRollsBackRoleState(t *testing.T) {
	env := newTestEnv(t, nil)
	// 留在 MaxValue-1: 退款 1000 会被钱包上限截断成只入账 1, 必须回滚托管。
	seeded, err := env.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), "yuanbao")
	if err != nil {
		t.Fatalf("seed balance: %v", err)
	}
	if _, err := env.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "seed-near-max-yuanbao", AccountID: testAccount,
		RoleID: roleBucket(testUserID), Currency: "yuanbao",
		Amount: wallet.MaxValue - 1 - seeded, Reference: "test",
	}); err != nil {
		t.Fatalf("seed near-max yuanbao: %v", err)
	}
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		home := st.home(testMid)
		home.Asks["yangzhou057"] = &ask{DPID: "yangzhou057", Number: 1000, Unit: "yuanbao", Aid: 7, FromID: "42"}
		home.Affairs = append(home.Affairs, &affair{
			ID: 7, AffairID: 5, BizType: 1, FromID: "42",
			AffairVal: map[string]any{"dpId": "yangzhou057"},
		})
		return nil
	}); err != nil {
		t.Fatalf("seed ask: %v", err)
	}

	body := map[string]any{"mid": testMid, "aid": 7, "deal_type": "process", "process_type": 0}
	// 钱包已在上限: 退款入账失败必须让角色档的删除一起回滚, 求购仍可重试。
	code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/process_affair", body))
	if code != 3 {
		t.Fatalf("credit failure errcode = %d, want 3", code)
	}
	home := env.state(t).home(testMid)
	if home.Asks["yangzhou057"] == nil {
		t.Fatal("credit failure removed ask escrow")
	}
	foundAffair := false
	for _, row := range home.Affairs {
		if row != nil && row.ID == 7 {
			foundAffair = true
		}
	}
	if !foundAffair {
		t.Fatal("credit failure removed affair")
	}
	balance, err := env.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), "yuanbao")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if balance != wallet.MaxValue-1 {
		t.Fatalf("balance after failed refund = %d, want %d", balance, wallet.MaxValue-1)
	}

	// 让出 1000 元宝空间后重试同一事务, 托管删除与退款一起提交。
	if _, err := env.ledger.Debit(t.Context(), wallet.Entry{
		IdempotencyKey: "make-room-yuanbao", AccountID: testAccount,
		RoleID: roleBucket(testUserID), Currency: "yuanbao",
		Amount: 1000, Reference: "test",
	}); err != nil {
		t.Fatalf("debit room: %v", err)
	}
	refunded := mustData(t, env.call(t, http.MethodPost, "/api/v5/process_affair", body))
	if got := dataInt(t, refunded, "number"); got != 1000 {
		t.Fatalf("refund number = %d, want 1000", got)
	}
	home = env.state(t).home(testMid)
	if home.Asks["yangzhou057"] != nil {
		t.Fatal("retry did not remove ask escrow")
	}
	balance, err = env.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), "yuanbao")
	if err != nil {
		t.Fatalf("balance after retry: %v", err)
	}
	if balance != wallet.MaxValue-1 {
		t.Fatalf("balance after retry = %d, want %d", balance, wallet.MaxValue-1)
	}
}

func TestAddEmployeeIgnoresPushDataForListHire(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		st.Lists[employeeListKey("npcA", testMid)] = &candidateList{
			JobType: "puren001", Mid: testMid, Day: env.service.today(),
			Cands: []map[string]any{{
				"hid": "h2", "state": int64(0), "jobType": "puren001",
				"name": "候选", "price": 14, "price_unit": "yinpiao", "npcId": "npcA",
				"defaultZhongCheng": 100, "speedZhongCheng": 1, "traitVal": 10,
				"mobanSkill": map[string]any{}, "extra": map[string]any{},
			}},
		}
		return nil
	}); err != nil {
		t.Fatalf("seed candidate: %v", err)
	}
	before := env.yinpiao(t)
	hired := mustData(t, env.call(t, http.MethodPost, "/api/v5/add_employee", map[string]any{
		"mid": testMid, "hid": "h2", "objId": "pr_y", "npcId": "npcA",
		"push_data": map[string]any{
			"jobType": "menke001", "name": "伪造", "price": 0, "price_unit": "yinpiao",
			"defaultZhongCheng": 4000, "mobanSkill": map[string]any{}, "extra": map[string]any{},
		},
	}))
	if got, _ := hired["jobType"].(string); got != "puren001" {
		t.Fatalf("list hire used push_data jobType = %q, want puren001", got)
	}
	if got := env.yinpiao(t); got != before-14 {
		t.Fatalf("list hire yinpiao = %d, want %d (server candidate price)", got, before-14)
	}
}

func TestAffairListIncludesDisplayRows(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		home := st.home(testMid)
		home.Affairs = append(home.Affairs, &affair{
			ID: 50, AffairID: 13, BizType: 2, CreateTime: nowText(env.now),
			AffairVal: map[string]any{"from_name": "访客"},
		})
		return nil
	}); err != nil {
		t.Fatalf("seed display affair: %v", err)
	}
	rows := mustArray(t, env.call(t, http.MethodPost, "/api/v5/get_affair_list/20", map[string]any{
		"mid": testMid, "biz_type": 1,
	}))
	found := false
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if dataInt(t, row, "id") == 50 {
			found = true
		}
	}
	if !found {
		t.Fatalf("display affair missing from get_affair_list: %v", rows)
	}
}

func TestLandStoreHasLandForStashedDeed(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		st.Owned = append(st.Owned, "yangzhou060")
		return nil
	}); err != nil {
		t.Fatalf("seed owned deed: %v", err)
	}
	list := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_land_store_list", map[string]any{
		"fbId": "fb10", "npcId": "npc1",
	}))
	if got, _ := list["hasLand"].(string); got != "Y" {
		t.Fatalf("hasLand = %q, want Y for claimed stashed deed", got)
	}
}

func TestShenshiRewardRequiresType(t *testing.T) {
	env := newTestEnv(t, nil)
	failfCode(t, env.call(t, http.MethodPost, "/api/v5/get_shenshi_reward", map[string]any{
		"mid": testMid, "objId": "guanjia1001", "up_data": map[string]any{},
	}), 1)
}

func failfCode(t *testing.T, response map[string]any, want int64) {
	t.Helper()
	if code, _ := mustFail(t, response); code != want {
		t.Fatalf("errcode = %d, want %d", code, want)
	}
}
