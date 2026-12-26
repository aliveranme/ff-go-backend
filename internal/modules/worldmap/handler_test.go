package worldmap

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestUserMapAndHouseInfo(t *testing.T) {
	env := newTestEnv(t, nil)

	house := mustData(t, env.call(t, http.MethodPost, pathHouseInfo, nil))
	if got := dataString(t, house, "mid"); got != testMid {
		t.Fatalf("house mid = %q, want %q", got, testMid)
	}
	if got := dataString(t, house, "fqId"); got != "yangzhou001" {
		t.Fatalf("house fqId = %q, want yangzhou001", got)
	}
	if got := dataString(t, house, "name"); got != "普通房屋" {
		t.Fatalf("house name = %q, want 普通房屋", got)
	}
	if house["person"] != true {
		t.Fatalf("house person = %v, want true", house["person"])
	}
	mark, ok := house["loc_mark"].([]any)
	if !ok || len(mark) != 3 || intAt(map[string]any{"v": mark[0]}, "v") != 1 {
		t.Fatalf("house loc_mark = %v, want [1 1 1]", house["loc_mark"])
	}
	if got := stringValue(house["fbId"]); got != "" {
		t.Fatalf("house fbId = %q, want empty for an unbound home", got)
	}

	first := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	if got := dataString(t, first, "owner"); got != "测试侠客" {
		t.Fatalf("owner = %q, want 测试侠客", got)
	}
	if got := dataInt(t, first, "ver"); got != 7 {
		t.Fatalf("ver = %d, want 7", got)
	}
	usermap, ok := first["usermap"].(map[string]any)
	if !ok {
		t.Fatalf("usermap is %T, want object", first["usermap"])
	}
	if got := dataString(t, usermap, "fqId"); got != "yangzhou001" {
		t.Fatalf("usermap.fqId = %q, want yangzhou001", got)
	}
	if got := dataString(t, usermap, "entryRoom"); got != "fb319_01" {
		t.Fatalf("usermap.entryRoom = %q, want fb319_01", got)
	}
	if _, exists := usermap["isdeleted"]; exists {
		t.Fatalf("usermap must not expose isdeleted (official unsets it): %v", usermap)
	}
	if _, exists := usermap["state"]; exists {
		t.Fatalf("usermap must not expose state (official unsets it): %v", usermap)
	}
	if got := dataInt(t, first, "affair_count"); got != 0 {
		t.Fatalf("affair_count = %d, want 0", got)
	}

	rooms, ok := first["maproom"].([]any)
	if !ok || len(rooms) != 5 {
		t.Fatalf("maproom = %v, want 5 rooms", first["maproom"])
	}
	firstRoom, _ := rooms[0].(map[string]any)
	if got := dataString(t, firstRoom, "fjId"); got != "fb319_01" {
		t.Fatalf("first maproom fjId = %q, want fb319_01", got)
	}
	if got := dataInt(t, firstRoom, "itype"); got != 1 {
		t.Fatalf("first maproom itype = %d, want 1 (tsfangjian002)", got)
	}
	if got := dataString(t, firstRoom, "up"); got != "fb319_02" {
		t.Fatalf("first maproom up = %q, want fb319_02", got)
	}

	furniture, ok := first["roomfurniture"].([]any)
	if !ok || len(furniture) != 2 {
		t.Fatalf("roomfurniture = %v, want 2 rows", first["roomfurniture"])
	}
	person, ok := first["roomperson"].([]any)
	if !ok || len(person) != 1 {
		t.Fatalf("roomperson = %v, want 1 row", first["roomperson"])
	}
	personRow, _ := person[0].(map[string]any)
	if got := dataString(t, personRow, "job"); got != "guanjia001" {
		t.Fatalf("roomperson job = %q, want guanjia001", got)
	}

	second := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid, "ver": "7",
	}))
	if dataInt(t, second, "dataVer") <= dataInt(t, first, "dataVer") {
		t.Fatalf("dataVer did not advance: %d then %d", dataInt(t, first, "dataVer"), dataInt(t, second, "dataVer"))
	}
	if got := dataInt(t, second, "ver"); got != 7 {
		t.Fatalf("ver changed on a read: %d", got)
	}

	if code, message := mustFail(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": 99, "mid": testMid,
	})); code != 1 || message != "用户副本异常！" {
		t.Fatalf("foreign userid = %d/%q, want 1/用户副本异常！", code, message)
	}
	if code, message := mustFail(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"mid": testMid,
	})); code != 1 || message != "参数错误" {
		t.Fatalf("missing userid = %d/%q, want 1/参数错误", code, message)
	}
	// G2-155：fqId/mid 不符时不再回错，而是回一张结构完整的最小合法图，
	// roomperson/roomfurniture 为空，避免客户端 nil 索引卡死。
	fallback := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": "2",
	}))
	fbMap, ok := fallback["usermap"].(map[string]any)
	if !ok {
		t.Fatalf("fallback usermap = %T", fallback["usermap"])
	}
	if got := dataString(t, fbMap, "entryRoom"); got != "fb999_01" {
		t.Fatalf("fallback entryRoom = %q, want fb999_01", got)
	}
	if got := dataString(t, fbMap, "fqId"); got != "yangzhou001" {
		t.Fatalf("fallback fqId = %q, want yangzhou001", got)
	}
	if fbMap["mapAppearance"] == nil || fbMap["mapAppearanceIndex"] == nil || fbMap["loc_mark"] == nil {
		t.Fatalf("fallback usermap missing required fields: %v", fbMap)
	}
	if rooms, ok := fallback["maproom"].([]any); !ok || len(rooms) != 2 {
		t.Fatalf("fallback maproom = %v, want 2 rooms", fallback["maproom"])
	}
	if person, ok := fallback["roomperson"].([]any); !ok || len(person) != 0 {
		t.Fatalf("fallback roomperson = %v, want empty", fallback["roomperson"])
	}
}

func TestUserMapRoomFilteringDropsDanglingFurnitureAndPersons(t *testing.T) {
	doc := defaultRoleDoc()
	homeland := doc["_homeland"].(map[string]any)
	home := homeland["homes"].(map[string]any)[testMid].(map[string]any)
	// 拆掉 fb319_04（桌上家具挂着它），并塞一个指向不存在房间的仆人。
	home["rooms"] = map[string]any{
		"fb319_04": map[string]any{"isdeleted": "Y"},
	}
	employees := homeland["employees"].([]any)
	employees = append(employees, map[string]any{
		"rwId": "ghost-1", "objId": "ghost-1", "jobType": "puren001",
		"name": "幽灵", "mid": testMid, "fjId": "fb999_99",
	})
	homeland["employees"] = employees
	env := newTestEnv(t, doc)

	data := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	rooms, _ := data["maproom"].([]any)
	for _, raw := range rooms {
		row, _ := raw.(map[string]any)
		if stringValue(row["fjId"]) == "fb319_04" {
			t.Fatalf("deleted room fb319_04 was emitted: %v", rooms)
		}
	}
	furniture, _ := data["roomfurniture"].([]any)
	if len(furniture) != 1 {
		t.Fatalf("roomfurniture = %v, want only the valid door001", furniture)
	}
	for _, raw := range furniture {
		row, _ := raw.(map[string]any)
		if stringValue(row["fjId"]) == "fb319_04" || stringValue(row["jjId"]) == "zhuozi001" {
			t.Fatalf("furniture in deleted room was emitted: %v", row)
		}
	}
	persons, _ := data["roomperson"].([]any)
	if len(persons) != 1 {
		t.Fatalf("roomperson = %v, want only the valid employee", persons)
	}
	person, _ := persons[0].(map[string]any)
	if got := stringValue(person["fjId"]); got != "fb319_03" {
		t.Fatalf("roomperson fjId = %q, want fb319_03", got)
	}

	// 房间集合为空时不下发任何 roomperson（fail-closed）。
	if got := env.service.mapPersons(testMid, []map[string]any{map[string]any{"mid": testMid, "fjId": "fb319_03"}}, roomIDSet(nil)); len(got) != 0 {
		t.Fatalf("empty valid room set emitted roomperson: %v", got)
	}
	// 空房间集合时家具同样不下发。
	homeView := &homeView{furniture: []furnitureView{{FID: "1", JJID: "door001", FjID: "fb319_03"}}}
	if got := env.service.mapFurniture(testMid, homeView, roomIDSet(nil)); len(got) != 0 {
		t.Fatalf("empty valid room set emitted furniture: %v", got)
	}
}

func TestUserMapBoundCacheAndCommonFuben(t *testing.T) {
	env := newTestEnv(t, boundRoleDoc())

	usermapData := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	usermap, _ := usermapData["usermap"].(map[string]any)
	if got := dataString(t, usermap, "fbId"); got != "fb10" {
		t.Fatalf("bound usermap.fbId = %q, want fb10", got)
	}
	if got := dataString(t, usermap, "dpId"); got != "yangzhou057" {
		t.Fatalf("bound usermap.dpId = %q, want yangzhou057", got)
	}
	if got := dataString(t, usermap, "isbind"); got != "Y" {
		t.Fatalf("isbind = %q, want Y", got)
	}
	if got := dataInt(t, usermap, "loc_sort"); got != 1 {
		t.Fatalf("loc_sort = %d, want 1 parsed from the address", got)
	}

	cached := env.state(t).MapList["fb10"]
	if cached == nil || cached["yangzhou057"] == nil {
		t.Fatalf("get_user_map did not add the official map-list cache: %v", env.state(t).MapList)
	}

	fuben := mustData(t, env.call(t, http.MethodPost, pathCommonFuben, map[string]any{"fbId": "fb10"}))
	rows, ok := fuben["usermap"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("common fuben usermap = %v, want 1 row", fuben["usermap"])
	}
	row, _ := rows[0].(map[string]any)
	if got := dataString(t, row, "mid"); got != testMid {
		t.Fatalf("fuben row mid = %q, want %q", got, testMid)
	}
	if got := dataString(t, row, "dpId"); got != "yangzhou057" {
		t.Fatalf("fuben row dpId = %q, want yangzhou057", got)
	}
	if got := dataInt(t, row, "uid"); got != testUserID {
		t.Fatalf("fuben row uid = %d, want %d", got, testUserID)
	}
	if got := stringValue(row["location"]); got != "" {
		t.Fatalf("fuben row should not carry location: %q", got)
	}

	other := mustData(t, env.call(t, http.MethodPost, pathCommonFuben, map[string]any{"fbId": "fb01"}))
	if rows, ok := other["usermap"].([]any); !ok || len(rows) != 0 {
		t.Fatalf("fb01 usermap = %v, want empty", other["usermap"])
	}

	if code, message := mustFail(t, env.call(t, http.MethodPost, pathCommonFuben, map[string]any{
		"fbId": "fb999",
	})); code != 1 || message != "副本不存在" {
		t.Fatalf("unknown fuben = %d/%q, want 1/副本不存在", code, message)
	}
	if code, message := mustFail(t, env.call(t, http.MethodPost, pathCommonFuben, nil)); code != 1 || message != "参数错误" {
		t.Fatalf("missing fbId = %d/%q, want 1/参数错误", code, message)
	}
}

func TestHouseAndLandInfo(t *testing.T) {
	env := newTestEnv(t, nil)
	rows := mustArray(t, env.call(t, http.MethodPost, pathLandInfo, nil))
	if len(rows) != 0 {
		t.Fatalf("land info without owned plots = %v, want empty", rows)
	}

	doc := defaultRoleDoc()
	doc["_homeland"].(map[string]any)["owned"] = []any{"yangzhou057"}
	doc["_homeland"].(map[string]any)["bids"] = map[string]any{
		"42|yangzhou057": map[string]any{
			"dpId": "yangzhou057", "uid": "42", "claimed": true,
			"claim_time": env.now.Add(-time.Hour).Unix(),
		},
	}
	env.seed(t, doc)

	rows = mustArray(t, env.call(t, http.MethodPost, pathLandInfo, nil))
	if len(rows) != 1 {
		t.Fatalf("land info = %v, want 1 row", rows)
	}
	row, _ := rows[0].(map[string]any)
	if got := dataString(t, row, "dpId"); got != "yangzhou057" {
		t.Fatalf("land row dpId = %q, want yangzhou057", got)
	}
	if got := dataInt(t, row, "create_time"); got != env.now.Add(-time.Hour).Unix() {
		t.Fatalf("land row create_time = %d, want %d", got, env.now.Add(-time.Hour).Unix())
	}
	if got := dataInt(t, row, "now_time"); got != env.now.Unix() {
		t.Fatalf("land row now_time = %d, want %d", got, env.now.Unix())
	}

	env.advance(4 * 24 * time.Hour)
	if rows := mustArray(t, env.call(t, http.MethodPost, pathLandInfo, nil)); len(rows) != 0 {
		t.Fatalf("stale land still listed: %v", rows)
	}

	missing := defaultRoleDoc()
	missing["Homeland"] = map[string]any{"fq": map[string]any{}}
	env.seed(t, missing)
	if code, message := mustFail(t, env.call(t, http.MethodPost, pathHouseInfo, nil)); code != 1 || message != "您还没有房子" {
		t.Fatalf("house info without home = %d/%q, want 1/您还没有房子", code, message)
	}
}

func TestAllRooms(t *testing.T) {
	env := newTestEnv(t, nil)

	rows := mustArray(t, env.call(t, http.MethodPost, pathAllRooms, map[string]any{
		"mid": testMid, "room_type": "tsfangjian011",
	}))
	if len(rows) != 1 {
		t.Fatalf("tsfangjian011 rows = %v, want 1", rows)
	}
	room, _ := rows[0].(map[string]any)
	if got := dataString(t, room, "fjId"); got != "fb319_04" {
		t.Fatalf("bedroom fjId = %q, want fb319_04", got)
	}
	if got := dataString(t, room, "name"); got != "卧室" {
		t.Fatalf("bedroom name = %q, want 卧室", got)
	}
	if got := dataString(t, room, "desc"); got == "" {
		t.Fatalf("bedroom desc is empty")
	}
	if got := dataInt(t, room, "itype"); got != 1 {
		t.Fatalf("bedroom itype = %d, want 1", got)
	}

	if code, message := mustFail(t, env.call(t, http.MethodPost, pathAllRooms, map[string]any{
		"mid": testMid,
	})); code != 1 || message != "invalid param" {
		t.Fatalf("missing room_type = %d/%q, want 1/invalid param", code, message)
	}
	if rows := mustArray(t, env.call(t, http.MethodPost, pathAllRooms, map[string]any{
		"mid": "9", "room_type": "tsfangjian011",
	})); len(rows) != 0 {
		t.Fatalf("unknown mid rows = %v, want empty", rows)
	}

	deleted := defaultRoleDoc()
	home := deleted["_homeland"].(map[string]any)["homes"].(map[string]any)[testMid].(map[string]any)
	home["rooms"] = map[string]any{
		"fb319_05": map[string]any{"isdeleted": "Y"},
	}
	env.seed(t, deleted)
	if rows := mustArray(t, env.call(t, http.MethodPost, pathAllRooms, map[string]any{
		"mid": testMid, "room_type": "tsfangjian005",
	})); len(rows) != 0 {
		t.Fatalf("deleted room still returned: %v", rows)
	}
}

func TestUpgradeUserMap(t *testing.T) {
	env := newTestEnv(t, nil)

	upgraded := mustData(t, env.call(t, http.MethodPost, pathUpgradeUserMap, map[string]any{
		"mid": testMid, "new_fqId": "yangzhou002", "yinpiao_num": 1000,
	}))
	if got := dataInt(t, upgraded, "remove_point"); got != 1000 {
		t.Fatalf("remove_point = %d, want 1000", got)
	}
	if got := env.yinpiao(t); got != 49000 {
		t.Fatalf("yinpiao = %d, want 49000", got)
	}
	role := env.role(t)
	if got := fqString(roleFQ(role, false), "fqId"); got != "yangzhou002" {
		t.Fatalf("fqId = %q, want yangzhou002", got)
	}
	homeland := env.homeland(t)
	if homeland.ver != 8 {
		t.Fatalf("homeland ver = %d, want 8", homeland.ver)
	}
	home := homeland.home(testMid)
	if len(home.furniture) != 3 {
		t.Fatalf("furniture = %v, want the player desk + 2 new initial items", home.furniture)
	}
	playerKept := false
	for _, item := range home.furniture {
		if item.Builtin {
			if item.FjID == "fb319_03" {
				t.Fatalf("old initial furniture survived: %v", item)
			}
			continue
		}
		if item.JJID != "zhuozi001" {
			t.Fatalf("unexpected player furniture %v", item)
		}
		if item.FjID != "fb320_03" {
			t.Fatalf("player furniture moved to %q, want the new door fb320_03", item.FjID)
		}
		playerKept = true
	}
	if !playerKept {
		t.Fatalf("player furniture was lost: %v", home.furniture)
	}
	for _, employee := range homeland.employees {
		if empString(employee, "jobType") == "guanjia001" && empString(employee, "fjId") != "fb320_03" {
			t.Fatalf("steward fjId = %q, want the new door fb320_03", empString(employee, "fjId"))
		}
	}

	view := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	usermap, _ := view["usermap"].(map[string]any)
	if got := dataString(t, usermap, "fqId"); got != "yangzhou002" {
		t.Fatalf("usermap fqId after upgrade = %q, want yangzhou002", got)
	}
	if rooms, ok := view["maproom"].([]any); !ok || len(rooms) != 9 {
		t.Fatalf("maproom after upgrade = %v, want 9 rooms", view["maproom"])
	}
	if furniture, ok := view["roomfurniture"].([]any); !ok || len(furniture) != 3 {
		t.Fatalf("roomfurniture after upgrade = %v, want 3 rows", view["roomfurniture"])
	}

	// A replay of the same upgrade must not charge twice.
	if code, message := mustFail(t, env.call(t, http.MethodPost, pathUpgradeUserMap, map[string]any{
		"mid": testMid, "new_fqId": "yangzhou002", "yinpiao_num": 1000,
	})); code != 1 || message != "房屋无法升级，请联系客服！" {
		t.Fatalf("replay = %d/%q, want 1/房屋无法升级，请联系客服！", code, message)
	}
	if got := env.yinpiao(t); got != 49000 {
		t.Fatalf("yinpiao after replay = %d, want 49000", got)
	}

	// The next level of yangzhou002 is yangzhou004 (huxing003).
	next := mustData(t, env.call(t, http.MethodPost, pathUpgradeUserMap, map[string]any{
		"mid": testMid, "new_fqId": "yangzhou004", "yinpiao_num": 2000,
	}))
	if got := dataInt(t, next, "remove_point"); got != 2000 {
		t.Fatalf("second upgrade remove_point = %d, want 2000", got)
	}
	if got := env.yinpiao(t); got != 47000 {
		t.Fatalf("yinpiao after second upgrade = %d, want 47000", got)
	}
	view = mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	if rooms, ok := view["maproom"].([]any); !ok || len(rooms) != 14 {
		t.Fatalf("maproom after huxing003 = %v, want 14 rooms", view["maproom"])
	}
}

func TestUpgradeRejections(t *testing.T) {
	env := newTestEnv(t, nil)

	cases := []struct {
		name string
		body map[string]any
		code int64
		msg  string
	}{
		{"missing amount", map[string]any{"mid": testMid, "new_fqId": "yangzhou002"}, 1, "参数错误"},
		{"zero amount", map[string]any{"mid": testMid, "new_fqId": "yangzhou002", "yinpiao_num": 0}, 1, "参数错误"},
		{"missing fq", map[string]any{"mid": testMid, "yinpiao_num": 1000}, 1, "参数错误"},
		{"not a child", map[string]any{"mid": testMid, "new_fqId": "yangzhou999", "yinpiao_num": 1000}, 1, "房屋无法升级，请联系客服！"},
		{"below levelcost", map[string]any{"mid": testMid, "new_fqId": "yangzhou002", "yinpiao_num": 500}, 1, "房屋无法升级，请联系客服！"},
		{"other map", map[string]any{"mid": "2", "new_fqId": "yangzhou002", "yinpiao_num": 1000}, 1, "少侠，此副本异常"},
	}
	for _, tc := range cases {
		code, message := mustFail(t, env.call(t, http.MethodPost, pathUpgradeUserMap, tc.body))
		if code != tc.code || message != tc.msg {
			t.Fatalf("%s = %d/%q, want %d/%q", tc.name, code, message, tc.code, tc.msg)
		}
	}
	if got := env.yinpiao(t); got != 50000 {
		t.Fatalf("yinpiao changed on rejected upgrades: %d", got)
	}

	poor := defaultRoleDoc()
	poor["yinpiao"] = 500
	env.seed(t, poor)
	if code, message := mustFail(t, env.call(t, http.MethodPost, pathUpgradeUserMap, map[string]any{
		"mid": testMid, "new_fqId": "yangzhou002", "yinpiao_num": 1000,
	})); code != 1 || message != "少侠，请攒足银票再来吧！" {
		t.Fatalf("insufficient yinpiao = %d/%q", code, message)
	}
	if got := env.yinpiao(t); got != 500 {
		t.Fatalf("yinpiao after rejection = %d, want 500", got)
	}
}

func TestHomeSwitch(t *testing.T) {
	env := newTestEnv(t, nil)

	opened := mustData(t, env.call(t, http.MethodPost, pathHomeSwitch, nil))
	if flags, ok := env.role(t).Doc["_inherit_flags"].(map[string]any); !ok {
		t.Fatalf("家园引导 flag not persisted: %#v", flags)
	} else if n, _ := intValue(flags["家园引导"]); n != 2 {
		t.Fatalf("家园引导 flag not persisted: %#v", flags)
	}
	if got := dataInt(t, opened, "yinpiao"); got != 1250 {
		t.Fatalf("open gift = %d, want 1250", got)
	}
	if got := env.yinpiao(t); got != 51250 {
		t.Fatalf("yinpiao = %d, want 51250", got)
	}
	switchRow := env.state(t).HomeSwitch
	if switchRow == nil || switchRow.Switchs != "1" || switchRow.CreateTime != env.now.Unix() {
		t.Fatalf("home switch row = %+v", switchRow)
	}

	if code, message := mustFail(t, env.call(t, http.MethodPost, pathHomeSwitch, nil)); code != 1 || message != "不允许重复开启家园" {
		t.Fatalf("repeat open = %d/%q, want 1/不允许重复开启家园", code, message)
	}
	if got := env.yinpiao(t); got != 51250 {
		t.Fatalf("yinpiao after repeat open = %d, want 51250", got)
	}

	if code, message := mustFail(t, env.call(t, http.MethodPost, pathQueryHomeSwitch, nil)); code != 1 || message != "参数错误" {
		t.Fatalf("missing istch = %d/%q, want 1/参数错误", code, message)
	}
	closed := env.call(t, http.MethodPost, pathQueryHomeSwitch, map[string]any{"istch": 2})
	mustData(t, closed)
	if message, _ := closed["errmsg"].(string); message != "操作成功" {
		t.Fatalf("query_home_switch errmsg = %q, want 操作成功", message)
	}
	if got := env.state(t).HomeSwitch.Switchs; got != "2" {
		t.Fatalf("switchs = %q, want 2", got)
	}

	// A fresh role without the tbl_homeland_options row is rejected.
	fresh := defaultRoleDoc()
	env.seed(t, fresh)
	if code, message := mustFail(t, env.call(t, http.MethodPost, pathQueryHomeSwitch, map[string]any{"istch": 1})); code != 1 || message != "家园未开启，不允许家园开关操作" {
		t.Fatalf("query before open = %d/%q", code, message)
	}
}

func TestTestRemoveJiajuGate(t *testing.T) {
	production := newTestEnv(t, nil, WithProduction(true))

	status, response := production.callAs(t, http.MethodPost, testAccount, testUserID, pathTestRemoveJiaju, map[string]any{
		"action": "upSurplus", "dpId": "yangzhou057", "mid": testMid,
	})
	if status != http.StatusNotFound || response != nil {
		t.Fatalf("production gate status = %d, want a plain 404", status)
	}
	if len(production.state(t).Surplus) != 0 {
		t.Fatalf("gated request mutated state: %v", production.state(t).Surplus)
	}

	testUUID := testAccount + "-fzjhtest"
	production.seedAs(t, testUUID, defaultRoleDoc())
	status, response = production.callAs(t, http.MethodPost, testUUID, testUserID, pathTestRemoveJiaju, map[string]any{
		"action": "upSurplus", "dpId": "yangzhou057", "mid": testMid,
	})
	if status != http.StatusOK {
		t.Fatalf("fzjhtest gate status = %d, want 200", status)
	}
	mustData(t, response)
	if got := production.stateAs(t, testUUID).Surplus["yangzhou057"]; got != production.now.Unix() {
		t.Fatalf("surplus timestamp = %d, want %d", got, production.now.Unix())
	}
	for _, tc := range []struct {
		body map[string]any
		code int64
		msg  string
	}{
		{map[string]any{"action": "remove", "dpId": "yangzhou057", "mid": testMid}, 1, "something wrong"},
		{map[string]any{"mid": testMid}, 1, "参数错误"},
		{map[string]any{"action": "upSurplus", "mid": testMid}, 1, "something wrong"},
	} {
		status, response := production.callAs(t, http.MethodPost, testUUID, testUserID, pathTestRemoveJiaju, tc.body)
		if status != http.StatusOK {
			t.Fatalf("test uuid status = %d, want 200", status)
		}
		if code, message := mustFail(t, response); code != tc.code || message != tc.msg {
			t.Fatalf("test action = %d/%q, want %d/%q", code, message, tc.code, tc.msg)
		}
	}

	// Non-production relaxes the gate exactly like routes.php.
	dev := newTestEnv(t, nil)
	status, response = dev.callAs(t, http.MethodPost, testAccount, testUserID, pathTestRemoveJiaju, map[string]any{
		"action": "upSurplus", "dpId": "yangzhou057", "mid": testMid,
	})
	if status != http.StatusOK {
		t.Fatalf("non-production gate status = %d, want 200", status)
	}
	mustData(t, response)
}

func TestPersistenceAndDataVer(t *testing.T) {
	env := newTestEnv(t, nil)

	before := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	if fallback := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": "2",
	})); fallback["usermap"] == nil {
		t.Fatalf("mid mismatch should fall back to minimal map, got %v", fallback)
	}
	upgrade := mustData(t, env.call(t, http.MethodPost, pathUpgradeUserMap, map[string]any{
		"mid": testMid, "new_fqId": "yangzhou002", "yinpiao_num": 1000,
	}))
	if dataInt(t, upgrade, "dataVer") <= dataInt(t, before, "dataVer") {
		t.Fatalf("dataVer did not advance across a mutation: %d then %d",
			dataInt(t, before, "dataVer"), dataInt(t, upgrade, "dataVer"))
	}

	// The role is re-read from SQLite, so this is the persisted state.
	reloaded := env.role(t)
	if got := fqString(roleFQ(reloaded, false), "fqId"); got != "yangzhou002" {
		t.Fatalf("persisted fqId = %q, want yangzhou002", got)
	}
	if got := reloaded.Currency("yinpiao"); got != 49000 {
		t.Fatalf("persisted yinpiao = %d, want 49000", got)
	}
	reloadedHomeland := env.homeland(t)
	if reloadedHomeland.ver != 8 {
		t.Fatalf("persisted homeland ver = %d, want 8", reloadedHomeland.ver)
	}
	if rooms := reloadedHomeland.home(testMid).rooms; len(rooms) != 0 {
		t.Fatalf("persisted rooms = %v, want the new layout with no overrides", rooms)
	}

	// Opening the home and the map view must also survive a reload.
	env.seed(t, defaultRoleDoc())
	mustData(t, env.call(t, http.MethodPost, pathHomeSwitch, nil))
	if got := env.state(t).HomeSwitch.Switchs; got != "1" {
		t.Fatalf("persisted switchs = %q, want 1", got)
	}
}

func TestOfficialPatternsAreRegistered(t *testing.T) {
	env := newTestEnv(t, nil)
	mux := http.NewServeMux()
	env.module.Register(mux)
	for _, pattern := range env.module.OfficialPatterns() {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Fatalf("pattern %q is not method+path", pattern)
		}
		req, err := http.NewRequest(method, "http://example.invalid"+path, nil)
		if err != nil {
			t.Fatalf("new request %q: %v", pattern, err)
		}
		_, found := mux.Handler(req)
		if found == "" {
			t.Fatalf("pattern %q is not registered", pattern)
		}
	}
}

func TestUserMapUsesOnLandAndDropsStaleCommonFubenCache(t *testing.T) {
	doc := boundRoleDoc()
	homeland := doc["_homeland"].(map[string]any)
	homeland["on_land"] = map[string]any{
		"dpId": "suzhou064", "mid": testMid, "location": "苏州东大街浮游六巷8号", "moved_at": 1700000000,
	}
	// 模拟搬家前 get_common_fuben 留在旧城的缓存。
	doc["_map"] = map[string]any{
		"map_list": map[string]any{
			"fb10": map[string]any{
				"yangzhou057": map[string]any{
					"mid": testMid, "uid": testUserID, "dpId": "yangzhou057",
					"name": "旧家", "desc": "", "entryRoom": "fb319_01", "dpRoomId": "fb10;fb10_1",
				},
			},
		},
	}
	env := newTestEnv(t, doc)
	usermapData := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	usermap, _ := usermapData["usermap"].(map[string]any)
	if got := dataString(t, usermap, "dpId"); got != "suzhou064" {
		t.Fatalf("on_land usermap.dpId = %q, want suzhou064", got)
	}
	if got := dataString(t, usermap, "fbId"); got != "fb15" {
		t.Fatalf("on_land usermap.fbId = %q, want fb15", got)
	}
	oldCity := mustData(t, env.call(t, http.MethodPost, pathCommonFuben, map[string]any{"fbId": "fb10"}))
	if rows, ok := oldCity["usermap"].([]any); !ok || len(rows) != 0 {
		t.Fatalf("stale fb10 common fuben = %v, want empty", oldCity["usermap"])
	}
	newCity := mustData(t, env.call(t, http.MethodPost, pathCommonFuben, map[string]any{"fbId": "fb15"}))
	rows, ok := newCity["usermap"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("new fb15 common fuben = %v, want 1 row", newCity["usermap"])
	}
	row, _ := rows[0].(map[string]any)
	if got := dataString(t, row, "dpId"); got != "suzhou064" {
		t.Fatalf("new common fuben dpId = %q, want suzhou064", got)
	}
}

func TestUserMapExposesPersistedExtensionRoomLinks(t *testing.T) {
	doc := boundRoleDoc()
	home := doc["_homeland"].(map[string]any)["homes"].(map[string]any)[testMid].(map[string]any)
	home["rooms"] = map[string]any{
		"fb319_99": map[string]any{
			"roomType": "tsfangjian001", "roomname": "新书房", "desc": "扩建房间",
			"ext": 1, "link": map[string]any{"left": "fb319_01"},
		},
	}
	env := newTestEnv(t, doc)
	data := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	rooms, _ := data["maproom"].([]any)
	found := false
	for _, raw := range rooms {
		row, _ := raw.(map[string]any)
		if dataString(t, row, "fjId") == "fb319_99" {
			found = true
			if got := dataString(t, row, "left"); got != "fb319_01" {
				t.Fatalf("extension room left = %q, want fb319_01", got)
			}
		}
	}
	if !found {
		t.Fatalf("persisted extension room was not rendered in get_user_map: %v", rooms)
	}
}

func TestUserMapDropsLinksToDeletedRooms(t *testing.T) {
	doc := boundRoleDoc()
	home := doc["_homeland"].(map[string]any)["homes"].(map[string]any)[testMid].(map[string]any)
	home["rooms"] = map[string]any{
		"fb319_02": map[string]any{"isdeleted": "Y"},
	}
	env := newTestEnv(t, doc)
	data := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	rooms, _ := data["maproom"].([]any)
	for _, raw := range rooms {
		row, _ := raw.(map[string]any)
		if dataString(t, row, "fjId") == "fb319_01" {
			if got := stringValue(row["up"]); got == "fb319_02" {
				t.Fatalf("dangling up link to deleted room survived: %v", row)
			}
			return
		}
	}
	t.Fatalf("fb319_01 missing from maproom: %v", rooms)
}

func TestUserMapGeneratesOverviewGridForUnboundAndExtendedHomes(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc())
	data := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	usermap, _ := data["usermap"].(map[string]any)
	if got := stringValue(usermap["mapAppearance"]); got == "" {
		t.Fatalf("unbound home mapAppearance is empty; client will render an empty lot: %v", usermap)
	}
	if got := stringValue(usermap["mapAppearanceIndex"]); got == "" {
		t.Fatalf("unbound home mapAppearanceIndex is empty: %v", usermap)
	}
	rooms, _ := data["maproom"].([]any)
	nameLines := len(strings.Split(stringValue(usermap["mapAppearance"]), "\n"))
	idLines := len(strings.Split(stringValue(usermap["mapAppearanceIndex"]), "\n"))
	if nameLines == 0 || idLines == 0 || len(rooms) == 0 {
		t.Fatalf("empty overview: rooms=%d nameLines=%d idLines=%d", len(rooms), nameLines, idLines)
	}
}

func TestUserMapMidIsNumericForStewardOwnership(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc())
	data := mustData(t, env.call(t, http.MethodPost, pathUserMap, map[string]any{
		"userid": testUserID, "mid": testMid,
	}))
	usermap, _ := data["usermap"].(map[string]any)
	if _, ok := usermap["mid"].(json.Number); !ok {
		if _, ok := usermap["mid"].(float64); !ok {
			t.Fatalf("usermap.mid is %T, want JSON number for steward comparison", usermap["mid"])
		}
	}
	rooms, _ := data["maproom"].([]any)
	for _, raw := range rooms {
		row, _ := raw.(map[string]any)
		if _, ok := row["mid"].(json.Number); !ok {
			if _, ok := row["mid"].(float64); !ok {
				t.Fatalf("maproom.mid is %T, want JSON number", row["mid"])
			}
		}
		break
	}
}
