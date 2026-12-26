package homeland

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestUploadMapExtraCoupletAndCollectScore(t *testing.T) {
	env := newTestEnv(t, nil)

	// 对联按 home.json cost=100 结算, 伪造 point=0 无效。
	before := env.yinpiao(t)
	couplet := mustData(t, env.call(t, http.MethodPost, "/api/v5/upload_map_extra", map[string]any{
		"mid": testMid, "attr": map[string]any{"couplet": "duilian100"}, "point": 0,
	}))
	if got := dataInt(t, couplet, "remove_point"); got != 100 {
		t.Fatalf("couplet price = %d, want 100", got)
	}
	if got := env.yinpiao(t); got != before-100 {
		t.Fatalf("yinpiao = %d, want %d", got, before-100)
	}
	// 收集评分免费 (官方 updateMapExtraAttr 0 元宝)。
	free := mustData(t, env.call(t, http.MethodPost, "/api/v5/upload_map_extra", map[string]any{
		"mid": testMid, "attr": map[string]any{"collectScore": 12}, "point": 0,
	}))
	if got := dataInt(t, free, "remove_point"); got != 0 {
		t.Fatalf("collectScore charge = %d, want 0", got)
	}
	// 未知属性拒绝。
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/upload_map_extra", map[string]any{
		"mid": testMid, "attr": map[string]any{"hack": 1}, "point": 0,
	})); code != 1 {
		t.Fatalf("unknown attr errcode = %d, want 1", code)
	}
}

func TestRevampRoomAttrVerAndReplay(t *testing.T) {
	env := newTestEnv(t, nil)
	st := env.state(t)
	currentVer := strconv.FormatInt(st.Ver, 10)
	body := map[string]any{
		"mid": testMid, "fjId": "fb319_04",
		"attr": map[string]any{"desc": "描述A"}, "ver": currentVer,
	}
	drift := env.call(t, http.MethodPost, "/api/v5/revamp_room_attr", map[string]any{
		"mid": testMid, "fjId": "fb319_04",
		"attr": map[string]any{"desc": "描述A"}, "ver": "9999",
	})
	if code, _ := mustFail(t, drift); code != -1 {
		t.Fatalf("revamp ver drift errcode = %d, want -1", code)
	}
	if data, _ := drift["data"].(map[string]any); data == nil || intAt(data, "ver") != st.Ver {
		t.Fatalf("revamp ver drift data = %v, want ver %d", drift["data"], st.Ver)
	}
	first := mustData(t, env.call(t, http.MethodPost, "/api/v5/revamp_room_attr", body))
	if got := env.state(t).Ver; got != st.Ver+1 {
		t.Fatalf("ver after revamp = %d, want %d", got, st.Ver+1)
	}
	// 同一请求重发回放且不再推进 ver。
	second := mustData(t, env.call(t, http.MethodPost, "/api/v5/revamp_room_attr", body))
	if len(first) != len(second) {
		t.Fatalf("replay payload differs: %v vs %v", first, second)
	}
	if got := env.state(t).Ver; got != st.Ver+1 {
		t.Fatalf("ver after replay = %d, want %d", got, st.Ver+1)
	}
}

func TestTransformRoomRespectsBuiltinRemoved(t *testing.T) {
	env := newTestEnv(t, nil)
	// 还原一次以生成完整内置家具。
	mustData(t, env.call(t, http.MethodPost, "/api/v5/restore_user_map", map[string]any{"mid": testMid}))

	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	home := st.home(testMid)
	var target *furniture
	var roomID, jjID, roomType string
	for i := range home.Furniture {
		rec := &home.Furniture[i]
		if !rec.Builtin && !home.FurnBuiltin[rec.FID] {
			continue
		}
		// 选一个房间内该 jjId 只出现一次的内置件。
		count := 0
		for _, other := range home.Furniture {
			if other.FjID == rec.FjID && other.JJID == rec.JJID {
				count++
			}
		}
		if count != 1 {
			continue
		}
		rt := env.service.effectiveRoomType(role, st, testMid, rec.FjID)
		if rt == "" {
			continue
		}
		target = rec
		roomID, jjID, roomType = rec.FjID, rec.JJID, rt
		break
	}
	if target == nil {
		t.Fatal("no unique builtin furniture found for test")
	}
	// 玩家收起该内置件。
	mustData(t, env.call(t, http.MethodPost, "/api/v5/remove_furniture", map[string]any{
		"mid": testMid, "fid": target.FID, "ver": strconv.FormatInt(st.Ver, 10),
	}))
	// 改造房间后不再铺回已收起的内置件。
	mustData(t, env.call(t, http.MethodPost, "/api/v5/transform_room", map[string]any{
		"mid": testMid, "fjId": roomID,
		"attr": map[string]any{"roomid": roomType}, "point": 200,
	}))
	after, err := loadState(env.role(t))
	if err != nil {
		t.Fatalf("loadState after: %v", err)
	}
	for _, rec := range after.home(testMid).Furniture {
		if rec.FjID == roomID && rec.JJID == jjID {
			t.Fatalf("removed builtin %s was re-seeded by transform_room", jjID)
		}
	}
}

func TestHomelandWriteVerAndReplayIdempotency(t *testing.T) {
	env := newTestEnv(t, nil)

	// 1. transform_room 版本不一致返回 errcode -1 + data.ver。
	st := env.state(t)
	drift := env.call(t, http.MethodPost, "/api/v5/transform_room", map[string]any{
		"mid": testMid, "fjId": "fb319_04",
		"attr": map[string]any{"roomid": "tsfangjian006"}, "point": 200, "ver": "999999",
	})
	if code, _ := mustFail(t, drift); code != -1 {
		t.Fatalf("transform ver drift errcode = %d, want -1", code)
	}
	if data, _ := drift["data"].(map[string]any); data == nil || intAt(data, "ver") <= 0 {
		t.Fatalf("transform ver drift data = %v, want ver", drift["data"])
	}
	// 2. 同请求 30 秒内重试幂等: 只扣一次银票、只推进一次版本。
	before := env.yinpiao(t)
	transformBody := map[string]any{
		"mid": testMid, "fjId": "fb319_04",
		"attr": map[string]any{"roomid": "tsfangjian006"}, "point": 200,
	}
	first := mustData(t, env.call(t, http.MethodPost, "/api/v5/transform_room", transformBody))
	second := mustData(t, env.call(t, http.MethodPost, "/api/v5/transform_room", transformBody))
	if dataInt(t, first, "ver") != dataInt(t, second, "ver") {
		t.Fatalf("replay ver changed: first=%v second=%v", first["ver"], second["ver"])
	}
	if got := env.yinpiao(t); got != before-200 {
		t.Fatalf("yinpiao after replay = %d, want %d", got, before-200)
	}
	_ = st

	// 3. update_home_attr: pr_update 的 defaultZhongCheng 落库, yuanbao 费用真扣。
	yuanbaoBefore := env.yuanbao(t)
	mustData(t, env.call(t, http.MethodPost, "/api/v5/update_home_attr", map[string]any{
		"mid": testMid,
		"pr_update": map[string]any{
			"guanjia1001": map[string]any{"fjId": "fb319_04", "defaultZhongCheng": 1234},
		},
		"cost": map[string]any{"unit": "yuanbao", "value": 10},
	}))
	emp := env.state(t).findEmployeeIn(testMid, "guanjia1001")
	if emp == nil || empInt(emp, "defaultZhongCheng") != 1234 {
		t.Fatalf("manager defaultZhongCheng = %v, want 1234", emp["defaultZhongCheng"])
	}
	if got := env.yuanbao(t); got != yuanbaoBefore-10 {
		t.Fatalf("yuanbao after update_home_attr = %d, want %d", got, yuanbaoBefore-10)
	}
}

func TestBuyHomelandReplayChargesOnce(t *testing.T) {
	doc := defaultRoleDoc()
	delete(doc, "Homeland")
	delete(doc, "_homeland")
	env := newTestEnv(t, doc)
	store := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001",
	}))
	rows, _ := store["list"].([]any)
	fqID := storeFqID(t, rows[1])
	before := env.yinpiao(t)
	body := map[string]any{"fqId": fqID, "npcId": "yangzhou001"}
	first := mustData(t, env.call(t, http.MethodPost, pathBuyHomeland, body))
	second := mustData(t, env.call(t, http.MethodPost, pathBuyHomeland, body))
	if dataInt(t, first, "remove_point") != dataInt(t, second, "remove_point") {
		t.Fatalf("buy replay result mismatch: %v vs %v", first, second)
	}
	if got := env.yinpiao(t); got != before-dataInt(t, first, "remove_point") {
		t.Fatalf("buy replay charged twice: yinpiao = %d", got)
	}
}

func TestAddEmployeeReplayAndSaveRefreshReplay(t *testing.T) {
	env := newTestEnv(t, nil)
	body := map[string]any{
		"mid": testMid, "hid": "0", "objId": "pr_replay", "npcId": "0",
		"push_data": map[string]any{
			"jobType": "puren001", "name": "重复测试", "sex": "男", "age": 30, "looks": 20,
			"modal": "moban001", "character": "xingge004",
			"defaultZhongCheng": 100, "speedZhongCheng": 1,
			"price": 100, "price_unit": "yuanbao", "traitVal": 10,
			"shenShi": "shenshi041", "mobanSkill": map[string]any{}, "extra": map[string]any{},
		},
	}
	before := env.yuanbao(t)
	first := mustData(t, env.call(t, http.MethodPost, "/api/v5/add_employee", body))
	second := mustData(t, env.call(t, http.MethodPost, "/api/v5/add_employee", body))
	if valueString(first["rwId"]) != valueString(second["rwId"]) {
		t.Fatalf("replay rwId mismatch: %v vs %v", first["rwId"], second["rwId"])
	}
	if got := env.yuanbao(t); got != before-100 {
		t.Fatalf("yuanbao after employee replay = %d, want %d", got, before-100)
	}

	// save_employee_list type=2 同请求重试只扣一次 50 元宝。
	refreshBody := map[string]any{"mid": testMid, "npcId": "npc-replay", "type": 2, "list": []any{}}
	beforeRefresh := env.yuanbao(t)
	mustArray(t, env.call(t, http.MethodPost, "/api/v5/save_employee_list", refreshBody))
	mustArray(t, env.call(t, http.MethodPost, "/api/v5/save_employee_list", refreshBody))
	if got := env.yuanbao(t); got != beforeRefresh-50 {
		t.Fatalf("yuanbao after refresh replay = %d, want %d", got, beforeRefresh-50)
	}
}

func TestTaxUsesYinpiao(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		st.OnLand = &onLand{
			DPID: "yangzhou057", Location: "扬州东大街长平六巷1号",
			MovedAt: env.now.Add(-8 * 24 * time.Hour).Unix(), Mid: testMid,
		}
		return nil
	}); err != nil {
		t.Fatalf("seeding land: %v", err)
	}
	rows := mustArray(t, env.call(t, http.MethodPost, "/api/v5/get_affair_list/20", map[string]any{
		"mid": testMid, "biz_type": 1,
	}))
	var taxID int64
	var payUnit string
	for _, raw := range rows {
		row := raw.(map[string]any)
		if intAt(row, "affair_id") == 2 {
			taxID = intAt(row, "id")
			av, _ := row["affair_val"].(map[string]any)
			payUnit = valueString(av["pay_unit"])
		}
	}
	if taxID == 0 || payUnit != "yinpiao" {
		t.Fatalf("tax affair id=%d pay_unit=%q, want yinpiao", taxID, payUnit)
	}
	land, _ := env.service.content.LandByID("yangzhou057")
	wantCost := land.Cost * 8
	beforeYinpiao := env.yinpiao(t)
	beforeYuanbao := env.yuanbao(t)
	mustData(t, env.call(t, http.MethodPost, "/api/v5/process_affair", map[string]any{
		"aid": taxID, "deal_type": "process",
	}))
	if got := env.yinpiao(t); got != beforeYinpiao-wantCost {
		t.Fatalf("yinpiao after tax = %d, want %d", got, beforeYinpiao-wantCost)
	}
	if got := env.yuanbao(t); got != beforeYuanbao {
		t.Fatalf("tax touched yuanbao: %d -> %d", beforeYuanbao, got)
	}
}

func TestGameDayIsFiveAmAndShenshiSingleFallback(t *testing.T) {
	env := newTestEnv(t, nil)
	// 05:00 日切边界。
	env.now = time.Date(2026, 12, 22, 4, 59, 0, 0, time.Local)
	if got, want := env.service.gameDay(), time.Date(2026, 12, 21, 5, 0, 0, 0, time.Local).Unix(); got != want {
		t.Fatalf("gameDay before 05:00 = %d, want %d", got, want)
	}
	env.now = time.Date(2026, 12, 22, 5, 0, 0, 0, time.Local)
	if got, want := env.service.gameDay(), time.Date(2026, 12, 22, 5, 0, 0, 0, time.Local).Unix(); got != want {
		t.Fatalf("gameDay at 05:00 = %d, want %d", got, want)
	}

	// 单人兜底: 仅一名仆人时 objId 为空也按单人结算身世奖励。
	res := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_shenshi_reward", map[string]any{
		"mid": testMid, "type": 0, "objId": "", "up_data": map[string]any{},
	}))
	extra, _ := res["extra"].(map[string]any)
	if got := intAt(extra, "shenshi_status"); got != 3 {
		t.Fatalf("shenshi_status = %d, want 3", got)
	}
}

func TestAssignRoomsClearsFjIDWhenNoRoomsAvailable(t *testing.T) {
	service := &Service{content: &Content{}}
	role := &roledata.Role{Doc: map[string]any{}}
	state := newState()
	state.Employees = []map[string]any{
		{"mid": "1", "fjId": "fb319_03", "jobType": "guanjia001"},
	}
	if !service.assignRooms(role, state, "1") {
		t.Fatal("assignRooms should report changed when clearing stale fjId")
	}
	if got := empString(state.Employees[0], "fjId"); got != "" {
		t.Fatalf("fjId = %q, want empty when room set is empty", got)
	}
}
