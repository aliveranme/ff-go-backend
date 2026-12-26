package homeland

import (
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func TestFurnitureLifecycle(t *testing.T) {
	env := newTestEnv(t, nil)

	placed := mustData(t, env.call(t, http.MethodPost, "/api/v5/putin_furniture", map[string]any{
		"mid": testMid, "fjId": "fb319_04", "jjId": "zhuozi001",
		"extra": map[string]any{"durable": 5}, "ver": "1",
	}))
	info, ok := placed["furn_info"].(map[string]any)
	if !ok {
		t.Fatalf("furn_info is %T, want object", placed["furn_info"])
	}
	if got := intAt(info, "itype"); got != 0 {
		t.Fatalf("furn_info.itype = %d, want 0", got)
	}

	if got := dataInt(t, placed, "ver"); got != 2 {
		t.Fatalf("ver = %d, want 2", got)
	}
	fid, _ := info["fid"].(string)
	if fid == "" {
		t.Fatalf("furn_info.fid is empty")
	}
	if got := env.role(t).ItemCount("zhuozi001"); got != 3 {
		t.Fatalf("zhuozi001 count = %d, want 3 (official does not touch the bag)", got)
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/upload_furniture_extra", map[string]any{
		"mid":  testMid,
		"attr": []any{map[string]any{"fid": fid, "attr": map[string]any{"lit": 1}}},
	}))

	removed := mustData(t, env.call(t, http.MethodPost, "/api/v5/remove_furniture", map[string]any{
		"mid": testMid, "fid": fid, "ver": "3",
	}))
	if got := dataInt(t, removed, "ver"); got != 4 {
		t.Fatalf("ver = %d, want 4", got)
	}
	if got := env.role(t).ItemCount("zhuozi001"); got != 3 {
		t.Fatalf("zhuozi001 count = %d, want 3 after removing", got)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/remove_furniture", map[string]any{
		"mid": testMid, "fid": fid, "ver": "4",
	})); code != 1 {
		t.Fatalf("repeat remove errcode = %d, want 1", code)
	}

	before := env.yinpiao(t)
	transformed := mustData(t, env.call(t, http.MethodPost, "/api/v5/transform_room", map[string]any{
		"mid": testMid, "fjId": "fb319_04",
		"attr":  map[string]any{"roomid": "tsfangjian006", "upgradecost": 5000},
		"point": 5000,
	}))
	if got := dataInt(t, transformed, "remove_point"); got != 5000 {
		t.Fatalf("remove_point = %d, want 5000", got)
	}
	special, ok := transformed["specialFurn"].([]any)
	if !ok || len(special) == 0 {
		t.Fatalf("specialFurn = %v, want non-empty array", transformed["specialFurn"])
	}
	if got := env.yinpiao(t); got != before-5000 {
		t.Fatalf("yinpiao = %d, want %d after transform", got, before-5000)
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/revamp_room_attr", map[string]any{
		"mid": testMid, "fjId": "fb319_04", "attr": map[string]any{"desc": "书房新描述"},
	}))
	if got := env.state(t).home(testMid).Rooms["fb319_04"].Desc; got != "书房新描述" {
		t.Fatalf("room desc = %q, want 书房新描述", got)
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/update_home_attr", map[string]any{
		"mid":       testMid,
		"fj_update": map[string]any{"fb319_05": map[string]any{"isdeleted": "Y"}},
	}))
	if !env.state(t).home(testMid).deleted("fb319_05") {
		t.Fatalf("room fb319_05 was not marked deleted")
	}
}

func TestLandBiddingLifecycle(t *testing.T) {
	env := newTestEnv(t, nil)

	store := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_land_store_list", map[string]any{
		"fbId": "fb301", "npcId": "npc1",
	}))
	if rows, ok := store["list"].([]any); !ok || len(rows) == 0 {
		t.Fatalf("land store list = %v, want non-empty array", store["list"])
	}
	if store["hasLand"] != "N" {
		t.Fatalf("hasLand = %v, want N", store["hasLand"])
	}

	start := env.yinpiao(t)
	bid := mustData(t, env.call(t, http.MethodPost, "/api/v5/bidding_land", map[string]any{
		"dpId": "yangzhou057", "npcId": "npc1", "price": 25000,
	}))
	if got := dataInt(t, bid, "remove_point"); got != 25000 {
		t.Fatalf("remove_point = %d, want 25000", got)
	}
	if got := env.yinpiao(t); got != start-25000 {
		t.Fatalf("yinpiao = %d, want %d", got, start-25000)
	}

	low := env.call(t, http.MethodPost, "/api/v5/bidding_land", map[string]any{
		"dpId": "yangzhou057", "npcId": "npc1", "price": 24000,
	})
	if code, _ := mustFail(t, low); code != 2 {
		t.Fatalf("low bid errcode = %d, want 2", code)
	}
	lowData, _ := low["data"].(map[string]any)
	if got := dataInt(t, lowData, "high_price"); got != 25000 {
		t.Fatalf("low bid high_price = %d, want 25000", got)
	}
	if got := env.yinpiao(t); got != start-25000 {
		t.Fatalf("yinpiao changed on rejected bid: %d", got)
	}

	info := mustData(t, env.call(t, http.MethodGet, "/api/v5/query_bidding_info", nil))
	if rows, ok := info["list"].([]any); !ok || len(rows) != 1 {
		t.Fatalf("query_bidding_info list = %v, want 1 row", info["list"])
	}

	// Advance past the auction window, then claim the deed.
	env.now = env.now.Add(25 * time.Hour)
	mustData(t, env.call(t, http.MethodPost, "/api/v5/get_bidding_land", map[string]any{"dpId": "yangzhou057"}))
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/get_bidding_land", map[string]any{"dpId": "yangzhou057"})); code != 1 {
		t.Fatalf("repeat claim errcode = %d, want 1", code)
	}
	if !containsString(env.state(t).Owned, "yangzhou057") {
		t.Fatalf("owned does not contain the claimed plot")
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/move_home_land", map[string]any{
		"dpId": "yangzhou057", "mid": testMid,
	}))
	if got := roleHomelandString(env.role(t), "fq", "dpId"); got != "yangzhou057" {
		t.Fatalf("fq.dpId = %q, want yangzhou057", got)
	}

	env.now = env.now.Add(48 * time.Hour)
	payment := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_manage_payment/yangzhou057", nil))
	day := dataInt(t, payment, "day")
	if day < 1 {
		t.Fatalf("day = %d, want at least 1", day)
	}
	if got := dataInt(t, payment, "total_pay"); got != day*25 {
		t.Fatalf("total_pay = %d, want %d", got, day*25)
	}
	cost := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_homeland_cost/"+testMid, nil))
	landPay, ok := cost["land_pay"].(map[string]any)
	if !ok {
		t.Fatalf("land_pay is %T", cost["land_pay"])
	}
	if got := dataInt(t, landPay, "daily"); got != 25 {
		t.Fatalf("land_pay.daily = %d, want 25", got)
	}

	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		st.Owned = append(st.Owned, "yangzhou059")
		return nil
	}); err != nil {
		t.Fatalf("seeding stash land: %v", err)
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/recycle_land", map[string]any{"dpId": "yangzhou059"}))
	if containsString(env.state(t).Owned, "yangzhou059") {
		t.Fatalf("recycle_land did not remove the stashed plot")
	}

	tooExpensive := env.call(t, http.MethodPost, "/api/v5/bidding_land", map[string]any{
		"dpId": "yangzhou058", "price": 1000000,
	})
	if code, _ := mustFail(t, tooExpensive); code != 1 {
		t.Fatalf("insufficient bid errcode = %d, want 1", code)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/bidding_land", map[string]any{
		"dpId": "no-such-plot", "price": 1000,
	})); code != 1 {
		t.Fatalf("unknown plot errcode = %d, want 1", code)
	}
}

func addPuren(t *testing.T, env *testEnv) string {
	t.Helper()
	data := mustData(t, env.call(t, http.MethodPost, "/api/v5/add_employee", map[string]any{
		"mid": testMid, "hid": "0", "objId": "pr_1001", "npcId": "0",
		"push_data": map[string]any{
			"jobType": "puren001", "name": "小张", "sex": "男", "age": 30, "looks": 20,
			"modal": "moban001", "character": "xingge004",
			"defaultZhongCheng": 100, "speedZhongCheng": 1,
			"price": 100, "price_unit": "yinpiao", "traitVal": 10,
			"shenShi": "shenshi041", "mobanSkill": map[string]any{}, "extra": map[string]any{},
		},
	}))
	rw, _ := data["rwId"].(string)
	if rw == "" {
		t.Fatalf("add_employee rwId is empty (data = %v)", data)
	}
	if fj, _ := data["fjId"].(string); fj == "" {
		t.Fatalf("add_employee did not assign a room (data = %v)", data)
	}
	return rw
}

func TestAffairsPayAndTax(t *testing.T) {
	env := newTestEnv(t, nil)
	addPuren(t, env)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		st.OnLand = &onLand{DPID: "yangzhou057", Location: "扬州东大街长平六巷1号", MovedAt: env.now.Add(-8 * 24 * time.Hour).Unix(), Mid: testMid}
		return nil
	}); err != nil {
		t.Fatalf("seeding land: %v", err)
	}
	env.now = env.now.Add(8 * 24 * time.Hour)

	listResponse := env.call(t, http.MethodPost, "/api/v5/get_affair_list/20", map[string]any{
		"mid": testMid, "biz_type": 1,
	})
	rows := mustArray(t, listResponse)
	if len(rows) == 0 {
		t.Fatalf("get_affair_list returned no rows")
	}
	if _, ok := listResponse["dataVer"]; !ok {
		t.Fatalf("array response is missing the envelope dataVer: %v", listResponse)
	}
	var taxID, salaryID int64
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		switch intAt(row, "affair_id") {
		case 2:
			taxID = intAt(row, "id")
		case 3:
			salaryID = intAt(row, "id")
		}
	}
	if taxID == 0 || salaryID == 0 {
		t.Fatalf("default affairs missing tax/salary (tax=%d salary=%d rows=%v)", taxID, salaryID, rows)
	}

	paid := mustData(t, env.call(t, http.MethodPost, "/api/v5/process_pay_affairs", map[string]any{
		"mid": testMid, "aids": []any{salaryID},
	}))
	if got := dataInt(t, paid, "cost_yinpiao"); got <= 0 {
		t.Fatalf("process_pay_affairs cost_yinpiao = %d, want > 0", got)
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/process_affair", map[string]any{
		"aid": taxID, "deal_type": "process",
	}))

	pushed := mustData(t, env.call(t, http.MethodPost, "/api/v5/push_affair", map[string]any{
		"mid": testMid, "affair_id": 1, "biz_type": 1, "affair_val": map[string]any{},
	}))
	aid := dataInt(t, pushed, "id")
	for range 2 {
		read := mustData(t, env.call(t, http.MethodPost, "/api/v5/process_affair", map[string]any{
			"aid": aid, "deal_type": "read",
		}))
		if got := dataInt(t, read, "id"); got != aid {
			t.Fatalf("read affair id = %d, want %d", got, aid)
		}
	}
	found := false
	for _, raw := range env.state(t).home(testMid).Affairs {
		if raw.ID == aid {
			found = true
			if raw.IsRead != 1 {
				t.Fatalf("is_read = %d, want 1 after repeating read", raw.IsRead)
			}
		}
	}
	if !found {
		t.Fatalf("read affair was removed")
	}

	// Buy request: escrow, settle and claim the deed.
	before := env.yinpiao(t)
	ask := mustData(t, env.call(t, http.MethodPost, "/api/v5/push_affair", map[string]any{
		"mid": testMid, "affair_id": 5, "biz_type": 1,
		"affair_val": map[string]any{"dpId": "yangzhou060", "number": 48000, "currency": "yinpiao", "from_name": "买家"},
	}))
	if got := env.yinpiao(t); got != before-48000 {
		t.Fatalf("yinpiao = %d, want %d after escrow", got, before-48000)
	}
	askID := dataInt(t, ask, "id")
	env.now = env.now.Add(2 * time.Minute)
	mustArray(t, env.call(t, http.MethodPost, "/api/v5/get_affair_list/20", map[string]any{
		"mid": testMid, "biz_type": 1,
	}))
	mustData(t, env.call(t, http.MethodPost, "/api/v5/process_affair", map[string]any{
		"aid": askID, "deal_type": "process", "process_type": 1,
	}))
	if !containsString(env.state(t).Owned, "yangzhou060") {
		t.Fatalf("claimed buy request did not add the deed")
	}

	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/push_affair", map[string]any{
		"affair_id": 5, "affair_val": map[string]any{"dpId": "yangzhou061", "number": 1},
	})); code != 1 {
		t.Fatalf("too-low buy request errcode = %d, want 1", code)
	}
}

func TestBidRefundAfterRoleIDRemap(t *testing.T) {
	env := newTestEnv(t, nil)
	role := defaultRoleDoc()
	role[stateKey] = map[string]any{"bids": map[string]*bid{
		"17|yangzhou070": {DPID: "yangzhou070", UID: "17", Price: 500, BidState: 3, ReturnPoint: 500},
	}}
	env.seed(t, role)
	before := env.yinpiao(t)
	payload := map[string]any{"dpId": "yangzhou070"}
	const path = "/api/v5/get_bidding_return_point"
	returned := mustData(t, env.call(t, http.MethodPost, path, payload))
	if dataInt(t, returned, "return_point") != 500 || env.yinpiao(t) != before+500 {
		t.Fatalf("refund after import = %v, balance = %d", returned, env.yinpiao(t))
	}
	mustFail(t, env.call(t, http.MethodPost, path, payload))
}

func TestBiddingReturnLandInfoAndGM(t *testing.T) {
	env := newTestEnv(t, nil)

	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		st.Bids["42|yangzhou070"] = &bid{
			DPID: "yangzhou070", UID: "42", Price: 500, HighPrice: 600,
			BidState: 3, ReturnPoint: 500, DSC: "outbid",
		}
		return nil
	}); err != nil {
		t.Fatalf("seeding bid: %v", err)
	}
	before := env.yinpiao(t)
	returned := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_bidding_return_point", map[string]any{
		"dpId": "yangzhou070",
	}))
	if got := dataInt(t, returned, "return_point"); got != 500 {
		t.Fatalf("return_point = %d, want 500", got)
	}
	if got := env.yinpiao(t); got != before+500 {
		t.Fatalf("yinpiao = %d, want %d after refund", got, before+500)
	}
	if env.state(t).Bids["42|yangzhou070"] != nil {
		t.Fatalf("refunded bid is still present")
	}

	info := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_land_info_by_dp", map[string]any{
		"dpId": "yangzhou057",
	}))
	if got := dataInt(t, info, "startprice"); got != 24000 {
		t.Fatalf("land info startprice = %d, want 24000", got)
	}

	rw := addPuren(t, env)
	shenshi := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_shenshi_reward", map[string]any{
		"type": 1, "objId": rw, "up_data": 0,
	}))
	if payBase, ok := shenshi["pay_base"].(map[string]any); !ok || dataInt(t, payBase, "val") != 3 {
		t.Fatalf("get_shenshi_reward pay_base = %v, want val 3", shenshi["pay_base"])
	}

	cleared := mustData(t, env.call(t, http.MethodPost, "/api/v5/test_homeland/2", nil))
	if got := dataInt(t, cleared, "count"); got != 2 {
		t.Fatalf("test_homeland/2 count = %d, want 2", got)
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/test_homeland/3", nil))
	// type=7: 按 mid 解析地皮 (fq.dpId) 并把缴费基准设到 5 天前边界 (datime 为秒偏移)。
	if err := env.service.update(t.Context(), testAccount, testUserID, func(role *roledata.Role, _ *state) error {
		setHomeLand(role, "yangzhou057", "扬州东大街长平六巷1号")
		return nil
	}); err != nil {
		t.Fatalf("seeding bound land: %v", err)
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/test_homeland/7", map[string]any{
		"mid": testMid, "datime": 100,
	}))
	st7 := env.state(t)
	if st7.OnLand == nil || st7.OnLand.DPID != "yangzhou057" {
		t.Fatalf("test_homeland/7 on_land = %+v", st7.OnLand)
	}
	if want := env.now.Unix() - 5*86400 + 100 - 1; st7.OnLand.MovedAt != want {
		t.Fatalf("test_homeland/7 moved_at = %d, want %d", st7.OnLand.MovedAt, want)
	}
	// type=8 需要已有房屋事务; 先推一条普通事务再推进回收边界。
	mustData(t, env.call(t, http.MethodPost, "/api/v5/push_affair", map[string]any{
		"mid": testMid, "affair_id": 1, "biz_type": 1, "affair_val": map[string]any{},
	}))
	mustData(t, env.call(t, http.MethodPost, "/api/v5/test_homeland/8", map[string]any{
		"mid": testMid, "datime": 200,
	}))
	st8 := env.state(t)
	if want := env.now.Unix() - 15*86400 + 200 - 1; st8.OnLand == nil || st8.OnLand.MovedAt != want {
		t.Fatalf("test_homeland/8 moved_at = %+v, want %d", st8.OnLand, want)
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/test_homeland/4", nil))
	if len(env.state(t).Homes) != 0 {
		t.Fatalf("test_homeland/4 left homes behind")
	}
}

func TestEmployeesAndRewards(t *testing.T) {
	doc := defaultRoleDoc()
	st, _ := doc[stateKey].(map[string]any)
	st["homes"] = map[string]any{
		testMid: map[string]any{
			"rooms": map[string]any{
				"fb319_99": map[string]any{"roomType": "tsfangjian012", "roomid": "tsfangjian012"},
			},
		},
	}
	env := newTestEnv(t, doc)

	list := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_employee_list/fb301zm1/"+testMid, nil))
	candidates, ok := list["list"].([]any)
	if !ok || len(candidates) == 0 {
		t.Fatalf("employee list = %v, want candidates", list["list"])
	}

	saved := mustArray(t, env.call(t, http.MethodPost, "/api/v5/save_employee_list", map[string]any{
		"mid": testMid, "npcId": "npc-save", "type": 1,
		"list": []any{map[string]any{
			"jobType": "puren001", "name": "候选甲", "sex": "男", "age": 25, "looks": 30,
			"modal": "moban001", "character": "xingge004", "defaultZhongCheng": 120,
			"price": 90, "price_unit": "yinpiao", "traitVal": 10, "shenShi": "shenshi041",
		}},
	}))
	if len(saved) != 1 {
		t.Fatalf("save_employee_list = %d rows, want 1", len(saved))
	}

	rw := addPuren(t, env)
	people := mustArray(t, env.call(t, http.MethodPost, "/api/v5/get_all_persons", map[string]any{
		"mid": testMid, "job": "puren001",
	}))
	if len(people) != 1 {
		t.Fatalf("get_all_persons = %d rows, want 1", len(people))
	}
	person := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_employee_data", map[string]any{
		"mid": testMid, "objId": rw,
	}))
	if got := dataInt(t, person, "defaultZhongCheng"); got != 100 {
		t.Fatalf("employee loyalty = %d, want 100", got)
	}

	updated := mustData(t, env.call(t, http.MethodPost, "/api/v5/update_employee_data", map[string]any{
		"mid": testMid, "objId": rw, "zc_type": "chat", "zc_val": 25,
	}))
	// 官方 updatePerson 把闲聊加成裁剪到当日上限 (此角色/职业上限 16)。
	if got := dataInt(t, updated, "defaultZhongCheng"); got != 116 {
		t.Fatalf("loyalty = %d, want 116 (daily chat cap)", got)
	}
	if got := dataInt(t, updated, "day_limit"); got != 1 {
		t.Fatalf("day_limit = %d, want 1", got)
	}
	if levelUp, ok := updated["level_up"].(bool); !ok || levelUp {
		t.Fatalf("level_up = %v, want false", updated["level_up"])
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/update_employee_extra", map[string]any{
		"mid":     testMid,
		"up_data": []any{map[string]any{"rwId": rw, "extra": map[string]any{"stay_room_time": 12}}},
	}))

	treasure := mustData(t, env.call(t, http.MethodPost, "/api/v5/use_homebw", map[string]any{
		"mid": testMid, "prId": "guanjia1001", "bwid": "homebw1", "zc_val": 50,
	}))
	if got := dataInt(t, treasure, "defaultZhongCheng"); got != 3050 {
		t.Fatalf("treasure loyalty = %d, want 3050", got)
	}
	// Official checks the per-servant daily treasure limit before ownership.
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/use_homebw", map[string]any{
		"mid": testMid, "prId": "guanjia1001", "bwid": "homebw1", "zc_val": 10,
	})); code != 3 {
		t.Fatalf("second treasure reward errcode = %d, want 3", code)
	}

	reward := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_guaike_reward", map[string]any{
		"isMenKe": 0, "guaikeLv": 3,
	}))
	if got := dataInt(t, reward, "yinpiao"); got != 25 {
		t.Fatalf("guaike yinpiao = %d, want 25", got)
	}
	reward2 := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_guaike_reward", map[string]any{
		"isMenKe": 0, "guaikeLv": 3,
	}))
	if got := dataInt(t, reward2, "yinpiao"); got != 40 {
		t.Fatalf("second guaike yinpiao = %d, want 40", got)
	}

	gm := mustArray(t, env.call(t, http.MethodPost, "/api/v5/gm_list_employees", nil))
	if len(gm) != 2 {
		t.Fatalf("gm_list_employees = %d rows, want 2", len(gm))
	}
	trait := mustData(t, env.call(t, http.MethodPost, "/api/v5/gm_set_person_trait", map[string]any{
		"mid": testMid, "objId": rw, "slot": 1, "traitId": "texing001",
	}))
	if got, _ := trait["trait1"].(string); got != "texing001" {
		t.Fatalf("trait1 = %q, want texing001", got)
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/delete_employee", map[string]any{
		"mid": testMid, "objId": rw,
	}))
	mustData(t, env.call(t, http.MethodPost, "/api/v5/delete_employee", map[string]any{
		"objId": "guanjia1001",
	}))
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/get_employee_data", map[string]any{
		"objId": "missing-person",
	})); code != 1 {
		t.Fatalf("unknown employee errcode = %d, want 1", code)
	}
}

func TestClientDataMapExtraAndLocations(t *testing.T) {
	env := newTestEnv(t, nil)

	// 仓库唯一真源是 economy `_economy.warehouse`: beput 入库后 get_client_data
	// 与 get_ckitems_list_by_uid 都应看到同一件物品。
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.AddItem("sword-1", 1)
		return nil
	}); err != nil {
		t.Fatalf("seeding sword-1: %v", err)
	}
	_, currentVer, err := env.service.economy.WarehouseView(t.Context(), testAccount, testUserID, "xuanbingdong")
	if err != nil {
		t.Fatalf("WarehouseView: %v", err)
	}
	if _, err := env.service.economy.PutWarehouseItem(t.Context(), testAccount, testUserID, economy.WarehousePut{
		CkName: "xuanbingdong", ItemID: "sword-1", Total: 1, Ver: currentVer, VerPresent: true,
	}); err != nil {
		t.Fatalf("PutWarehouseItem: %v", err)
	}
	view := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_client_data", map[string]any{
		"type": "xuanbingdong",
	}))
	items, ok := view["item"].(map[string]any)
	if !ok || items["1"] == nil {
		t.Fatalf("get_client_data item = %v, want key 1", view["item"])
	}
	ck := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_ckitems_list_by_uid", map[string]any{
		"uid": strconv.FormatInt(testUserID, 10), "ckname": "xuanbingdong",
	}))
	if rows, ok := ck["list"].([]any); !ok || len(rows) != 1 {
		t.Fatalf("get_ckitems_list_by_uid = %v, want 1 row", ck["list"])
	}
	// 指向不存在的同账号角色按官方回空列表, 不再忽略 uid 越权读本人仓库。
	other := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_ckitems_list_by_uid", map[string]any{
		"uid": "999999", "ckname": "xuanbingdong",
	}))
	if rows, ok := other["list"].([]any); !ok || len(rows) != 0 {
		t.Fatalf("foreign uid list = %v, want empty", other["list"])
	}
	// upload_client_data 也写同一份 economy 仓库账：随后 get_client_data /
	// get_ckitems_list_by_uid 都能看到，且不再落 legacy _homeland.storage。
	stored := mustData(t, env.call(t, http.MethodPost, "/api/v5/upload_client_data", map[string]any{
		"type": "xuanbingdong", "data": map[string]any{"itemId": "legacy-1", "info": map[string]any{"name": "旧神兵"}},
	}))
	if got, _ := stored["id"].(string); got == "" {
		t.Fatalf("upload_client_data id = %q, want non-empty", got)
	}
	// 同一登记重复提交幂等，不叠数量。
	mustData(t, env.call(t, http.MethodPost, "/api/v5/upload_client_data", map[string]any{
		"type": "xuanbingdong", "data": map[string]any{"itemId": "legacy-1"},
	}))
	after := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_client_data", map[string]any{
		"type": "xuanbingdong",
	}))
	if items, ok := after["item"].(map[string]any); !ok || len(items) != 2 {
		t.Fatalf("get_client_data after upload = %v, want 2 items", after["item"])
	}
	ckAfter := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_ckitems_list_by_uid", map[string]any{
		"uid": strconv.FormatInt(testUserID, 10), "ckname": "xuanbingdong",
	}))
	if rows, ok := ckAfter["list"].([]any); !ok || len(rows) != 2 {
		t.Fatalf("get_ckitems_list_by_uid after upload = %v, want 2 rows", ckAfter["list"])
	}
	role := env.role(t)
	if homeland, ok := role.Doc["_homeland"].(map[string]any); ok {
		if storage, ok := homeland["storage"].(map[string]any); ok && len(storage) > 0 {
			t.Fatalf("upload_client_data wrote legacy _homeland.storage: %v", storage)
		}
	}

	before := env.yinpiao(t)
	extra := mustData(t, env.call(t, http.MethodPost, "/api/v5/upload_map_extra", map[string]any{
		"mid": testMid, "attr": map[string]any{"doorId": "damen001"}, "point": 300,
	}))
	if got := dataInt(t, extra, "remove_point"); got != 300 {
		t.Fatalf("upload_map_extra remove_point = %d, want 300", got)
	}
	if got := env.yinpiao(t); got != before-300 {
		t.Fatalf("yinpiao = %d, want %d", got, before-300)
	}
	// 私服加固: 未知大门 id / 低于表价的 point 必须拒绝, 不再采信上行 point。
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/upload_map_extra", map[string]any{
		"mid": testMid, "attr": map[string]any{"doorId": "no-such-door"}, "point": 100,
	})); code != 1 {
		t.Fatalf("unknown door errcode = %d, want 1", code)
	}
	// point=0 伪造不生效: 按 home.json doorcost=300 扣款。
	beforeFake := env.yinpiao(t)
	fake := mustData(t, env.call(t, http.MethodPost, "/api/v5/upload_map_extra", map[string]any{
		"mid": testMid, "attr": map[string]any{"doorId": "damen002"}, "point": 0,
	}))
	if got := dataInt(t, fake, "remove_point"); got != 500 {
		t.Fatalf("server door price = %d, want 500", got)
	}
	if got := env.yinpiao(t); got != beforeFake-500 {
		t.Fatalf("yinpiao = %d, want %d", got, beforeFake-500)
	}

	maxData := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_location_max/1", nil))
	limits, ok := maxData["max"].([]any)
	if !ok || len(limits) != 4 {
		t.Fatalf("get_location_max max = %v, want 4 entries", maxData["max"])
	}
	locations := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_location_map", map[string]any{
		"loc_mark": []any{1, 1, 1, 1},
	}))
	if rows, ok := locations["list"].([]any); !ok || len(rows) != 0 {
		t.Fatalf("get_location_map = %v, want the official empty address list", locations["list"])
	}

	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/transform_room", map[string]any{
		"mid": testMid, "fjId": "fb319_04", "attr": map[string]any{"roomid": "no-such-room"},
	})); code != 1 {
		t.Fatalf("unknown room type errcode = %d, want 1", code)
	}

	gmOne := mustData(t, env.call(t, http.MethodPost, "/api/v5/test_homeland/1", nil))
	if got := dataInt(t, gmOne, "count"); got != 1 {
		t.Fatalf("test_homeland/1 count = %d, want 1", got)
	}
	gmList := mustArray(t, env.call(t, http.MethodPost, "/api/v5/test_homeland/5", nil))
	if len(gmList) != 1 {
		t.Fatalf("test_homeland/5 = %d rows, want 1", len(gmList))
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/transform_room", map[string]any{
		"mid": testMid, "fjId": "fb319_04",
		"attr":  map[string]any{"roomid": "tsfangjian006", "upgradecost": 5000},
		"point": 5000,
	}))
	mustData(t, env.call(t, http.MethodPost, "/api/v5/restore_user_map", map[string]any{"mid": testMid}))
	// 官方 disposeMap 删除初始家具后按户型重新生成, 因此结果是内置家具而非空表。
	restored := env.state(t).home(testMid)
	if len(restored.Furniture) == 0 {
		t.Fatalf("restore_user_map did not reseed builtin furniture")
	}
	for _, record := range restored.Furniture {
		if !record.Builtin && !restored.FurnBuiltin[record.FID] {
			t.Fatalf("restore_user_map kept unexpected furniture %v", record)
		}
	}
	if len(restored.Rooms) != 0 {
		t.Fatalf("restore_user_map left custom rooms behind")
	}
}

func TestInsufficientFundsAndNotFound(t *testing.T) {
	doc := defaultRoleDoc()
	doc["yinpiao"] = int64(0)
	env := newTestEnv(t, doc)

	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/transform_room", map[string]any{
		"mid": testMid, "fjId": "fb319_04",
		"attr":  map[string]any{"roomid": "tsfangjian006", "upgradecost": 5000},
		"point": 5000,
	})); code != 1 {
		t.Fatalf("transform without funds errcode = %d, want 1", code)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/upload_map_extra", map[string]any{
		"mid": testMid, "attr": map[string]any{"doorId": "damen001"}, "point": 300,
	})); code != 1 {
		t.Fatalf("door without funds errcode = %d, want 1", code)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/bidding_land", map[string]any{
		"dpId": "yangzhou057", "npcId": "npc1", "price": 25000,
	})); code != 1 {
		t.Fatalf("bid without funds errcode = %d, want 1", code)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/remove_furniture", map[string]any{
		"mid": testMid, "fid": "missing", "ver": "1",
	})); code != 1 {
		t.Fatalf("unknown furniture errcode = %d, want 1", code)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/add_employee", map[string]any{
		"mid": testMid, "hid": "missing-candidate", "objId": "x", "npcId": "npc",
	})); code != 1 {
		t.Fatalf("unknown candidate errcode = %d, want 1", code)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/move_home_land", map[string]any{
		"dpId": "no-such-plot", "mid": testMid,
	})); code != 1 {
		t.Fatalf("unknown plot errcode = %d, want 1", code)
	}
	// Empty the wallet, then a 50 元宝 refresh must be refused.
	if _, err := env.ledger.Debit(t.Context(), wallet.Entry{
		IdempotencyKey: "drain-yuanbao", AccountID: testAccount,
		RoleID: roleBucket(testUserID), Currency: "yuanbao", Amount: 20000, Reference: "test",
	}); err != nil {
		t.Fatalf("debit wallet: %v", err)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/save_employee_list", map[string]any{
		"mid": testMid, "npcId": "npc", "type": 2, "list": []any{},
	})); code != 1 {
		t.Fatalf("refresh without yuanbao errcode = %d, want 1", code)
	}
}

func TestOfficialPatternsAreRegistered(t *testing.T) {
	env := newTestEnv(t, nil)
	patterns := env.module.OfficialPatterns()
	if len(patterns) != 54 {
		t.Fatalf("OfficialPatterns() = %d, want 54", len(patterns))
	}
	seen := map[string]struct{}{}
	for _, pattern := range patterns {
		if _, dup := seen[pattern]; dup {
			t.Fatalf("duplicate pattern %q", pattern)
		}
		seen[pattern] = struct{}{}
	}
	mux := http.NewServeMux()
	env.module.Register(mux)
	for _, pattern := range patterns {
		method, path, ok := splitPattern(pattern)
		if !ok {
			t.Fatalf("malformed pattern %q", pattern)
		}
		req, err := http.NewRequest(method, path, nil)
		if err != nil {
			t.Fatalf("building request for %q: %v", pattern, err)
		}
		_, matched := mux.Handler(req)
		if matched == "" {
			t.Fatalf("pattern %q is not registered on the mux", pattern)
		}
	}
}

func splitPattern(pattern string) (string, string, bool) {
	for i := range len(pattern) {
		if pattern[i] == ' ' {
			path := pattern[i+1:]
			for strings.Contains(path, "{") {
				start := strings.Index(path, "{")
				end := strings.Index(path[start:], "}")
				if end < 0 {
					return "", "", false
				}
				path = path[:start] + "1" + path[start+end+1:]
			}
			return pattern[:i], path, true
		}
	}
	return "", "", false
}
