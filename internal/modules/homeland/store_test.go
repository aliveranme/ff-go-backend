package homeland

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func (e *testEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), "yuanbao")
	if err != nil {
		t.Fatalf("reading yuanbao balance: %v", err)
	}
	return balance
}

func storeFqID(t *testing.T, row any) string {
	t.Helper()
	entry, ok := row.(map[string]any)
	if !ok {
		t.Fatalf("store row is %T, want object", row)
	}
	id, _ := entry["fqId"].(string)
	if id == "" {
		t.Fatalf("store row fqId is empty (row = %v)", entry)
	}
	return id
}

func storeRow(t *testing.T, rows []any, fqID string) map[string]any {
	t.Helper()
	for _, raw := range rows {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if entry["fqId"] == fqID {
			return entry
		}
	}
	t.Fatalf("fqId %q missing from store list %v", fqID, rows)
	return nil
}

func TestHouseStoreList(t *testing.T) {
	env := newTestEnv(t, nil)

	first := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001",
	}))
	rows, ok := first["list"].([]any)
	if !ok {
		t.Fatalf("list is %T, want array", first["list"])
	}
	if len(rows) != storeHomeCount+1 {
		t.Fatalf("list length = %d, want %d", len(rows), storeHomeCount+1)
	}
	defaultRow := storeRow(t, rows, defaultFqID)
	if got := intAt(defaultRow, "cost"); got != 1500 {
		t.Fatalf("default home cost = %d, want 1500", got)
	}
	if first["isBuy"] != true {
		t.Fatalf("isBuy = %v, want true (default role owns yangzhou001)", first["isBuy"])
	}
	if got := dataInt(t, first, "point"); got != 50000 {
		t.Fatalf("point = %d, want 50000", got)
	}
	if got := dataInt(t, first, "costYb"); got != storeFirstCost {
		t.Fatalf("costYb = %d, want %d", got, storeFirstCost)
	}
	if got := dataInt(t, first, "removeYb"); got != 0 {
		t.Fatalf("removeYb = %d, want 0", got)
	}
	firstIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		firstIDs = append(firstIDs, storeFqID(t, row))
	}

	// A second "N" call returns the cached offers of the day.
	again := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001", "is_refresh": "N",
	}))
	againRows, _ := again["list"].([]any)
	if len(againRows) != len(firstIDs) {
		t.Fatalf("cached list length = %d, want %d", len(againRows), len(firstIDs))
	}
	for i, row := range againRows {
		if got := storeFqID(t, row); got != firstIDs[i] {
			t.Fatalf("cached list[%d] = %s, want %s", i, got, firstIDs[i])
		}
	}
	if dataInt(t, again, "dataVer") <= dataInt(t, first, "dataVer") {
		t.Fatalf("dataVer did not advance between store list calls")
	}

	balance := env.yuanbao(t)
	refreshed := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001", "is_refresh": "Y",
	}))
	if got := dataInt(t, refreshed, "removeYb"); got != storeFirstCost {
		t.Fatalf("first refresh removeYb = %d, want %d", got, storeFirstCost)
	}
	if got := dataInt(t, refreshed, "costYb"); got != storeFirstCost+storeStepCost {
		t.Fatalf("costYb after first refresh = %d, want %d", got, storeFirstCost+storeStepCost)
	}
	if got := env.yuanbao(t); got != balance-storeFirstCost {
		t.Fatalf("yuanbao = %d, want %d", got, balance-storeFirstCost)
	}
	refreshedRows, _ := refreshed["list"].([]any)
	if len(refreshedRows) != storeHomeCount+1 {
		t.Fatalf("refreshed list length = %d, want %d", len(refreshedRows), storeHomeCount+1)
	}
	for _, row := range refreshedRows {
		if id := storeFqID(t, row); id != defaultFqID {
			if _, ok := env.service.content.DeedByID(id); !ok {
				t.Fatalf("refreshed offer %q is not a deed", id)
			}
		}
	}

	second := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001", "is_refresh": "Y",
	}))
	if got := dataInt(t, second, "removeYb"); got != storeFirstCost+storeStepCost {
		t.Fatalf("second refresh removeYb = %d, want %d", got, storeFirstCost+storeStepCost)
	}
	if got := dataInt(t, second, "costYb"); got != storeFirstCost+2*storeStepCost {
		t.Fatalf("costYb = %d, want %d", got, storeFirstCost+2*storeStepCost)
	}

	// The price grows by 10 per refresh and caps at 150.
	for range 10 {
		mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
			"npcId": "yangzhou001", "is_refresh": "Y",
		}))
	}
	capped := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001", "is_refresh": "Y",
	}))
	if got := dataInt(t, capped, "removeYb"); got != storeMaxCost {
		t.Fatalf("capped refresh removeYb = %d, want %d", got, storeMaxCost)
	}
	if got := dataInt(t, capped, "costYb"); got != storeMaxCost {
		t.Fatalf("capped costYb = %d, want %d", got, storeMaxCost)
	}

	// Next local day the offers and the refresh price start over.
	env.now = env.now.Add(24 * time.Hour)
	tomorrow := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001",
	}))
	if got := dataInt(t, tomorrow, "costYb"); got != storeFirstCost {
		t.Fatalf("costYb after midnight = %d, want %d", got, storeFirstCost)
	}
	if got := dataInt(t, tomorrow, "removeYb"); got != 0 {
		t.Fatalf("removeYb after midnight = %d, want 0", got)
	}

	// A refresh needs the yuanbao balance.
	remaining := env.yuanbao(t)
	if _, err := env.ledger.Debit(t.Context(), wallet.Entry{
		IdempotencyKey: "drain-yuanbao", AccountID: testAccount,
		RoleID: roleBucket(testUserID), Currency: "yuanbao",
		Amount: remaining, Reference: "test",
	}); err != nil {
		t.Fatalf("draining yuanbao: %v", err)
	}
	code, message := mustFail(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001", "is_refresh": "Y",
	}))
	if code != 1 || message != "少侠，你的元宝不够，无法刷新" {
		t.Fatalf("refresh without yuanbao = %d/%q", code, message)
	}

	for _, body := range []map[string]any{
		{},
		{"npcId": "yangzhou001", "is_refresh": "X"},
	} {
		code, message := mustFail(t, env.call(t, http.MethodPost, pathHouseStoreList, body))
		if code != 1 || message != "参数错误" {
			t.Fatalf("invalid store list %v = %d/%q, want 1/参数错误", body, code, message)
		}
	}
}

func TestBuyHomeland(t *testing.T) {
	doc := defaultRoleDoc()
	delete(doc, "Homeland")
	delete(doc, "_homeland")
	env := newTestEnv(t, doc)

	store := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001",
	}))
	rows, _ := store["list"].([]any)
	fqID := storeFqID(t, rows[1])
	cost := intAt(storeRow(t, rows, fqID), "cost")
	if cost <= 0 {
		t.Fatalf("offer %s cost = %d, want > 0", fqID, cost)
	}

	before := env.yinpiao(t)
	bought := mustData(t, env.call(t, http.MethodPost, pathBuyHomeland, map[string]any{
		"fqId": fqID, "npcId": "yangzhou001",
	}))
	if got := dataInt(t, bought, "remove_point"); got != cost {
		t.Fatalf("remove_point = %d, want %d", got, cost)
	}
	if got := env.yinpiao(t); got != before-cost {
		t.Fatalf("yinpiao = %d, want %d", got, before-cost)
	}
	mid, _ := bought["mid"].(string)
	if mid == "" {
		t.Fatalf("mid is empty (data = %v)", bought)
	}
	if _, err := strconv.ParseInt(mid, 10, 64); err != nil {
		t.Fatalf("mid = %q, want a numeric id", mid)
	}
	location, _ := bought["location"].(string)
	if location == "" {
		t.Fatalf("location is empty (data = %v)", bought)
	}
	marks, ok := bought["mark"].([]any)
	if !ok || len(marks) != 4 {
		t.Fatalf("mark = %v, want 4 numbers", bought["mark"])
	}
	for _, raw := range marks {
		if n := intAt(map[string]any{"v": raw}, "v"); n < 1 || n > 26 {
			t.Fatalf("mark value = %d, want 1..26", n)
		}
	}

	role := env.role(t)
	fq := homelandFQ(t, role.Doc)
	if fq["fqId"] != fqID {
		t.Fatalf("fq.fqId = %v, want %s", fq["fqId"], fqID)
	}
	if valueString(fq["mid"]) != mid {
		t.Fatalf("fq.mid = %v, want %s", fq["mid"], mid)
	}
	if fq["name"] != "普通房屋" {
		t.Fatalf("fq.name = %v, want 普通房屋", fq["name"])
	}
	if fq["isbind"] != "N" {
		t.Fatalf("fq.isbind = %v, want N", fq["isbind"])
	}
	locMark, _ := fq["loc_mark"].(string)
	if len(locMark) != 3 {
		t.Fatalf("fq.loc_mark = %q, want 3 letters", locMark)
	}
	if fq["location"] != location {
		t.Fatalf("fq.location = %v, want %s", fq["location"], location)
	}

	home := env.state(t).home(mid)
	if home.IsChangeName != "N" {
		t.Fatalf("is_change_name = %q, want N on a fresh home", home.IsChangeName)
	}
	if len(home.Furniture) == 0 {
		t.Fatalf("fresh home has no built-in furniture")
	}

	// The state survives a reload of the role document.
	reloaded := env.role(t)
	if got := roleHomelandString(reloaded, "fq", "mid"); got != mid {
		t.Fatalf("persisted fq.mid = %q, want %q", got, mid)
	}
	after := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001",
	}))
	if after["isBuy"] != true {
		t.Fatalf("isBuy = %v, want true after purchase", after["isBuy"])
	}
	if dataInt(t, after, "dataVer") <= dataInt(t, bought, "dataVer") {
		t.Fatalf("dataVer did not advance after purchase")
	}
}

func TestBuyHomelandRejections(t *testing.T) {
	doc := defaultRoleDoc()
	delete(doc, "Homeland")
	delete(doc, "_homeland")
	doc["yinpiao"] = 0
	env := newTestEnv(t, doc)

	store := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou001",
	}))
	rows, _ := store["list"].([]any)
	fqID := storeFqID(t, rows[1])

	code, message := mustFail(t, env.call(t, http.MethodPost, pathBuyHomeland, map[string]any{
		"fqId": fqID, "npcId": "yangzhou001",
	}))
	if code != 1 || message != "少侠，请攒足银票再来吧！" {
		t.Fatalf("insufficient yinpiao = %d/%q", code, message)
	}
	if roleHomeland(env.role(t))["fq"] != nil {
		t.Fatalf("insufficient purchase wrote Homeland.fq")
	}

	code, message = mustFail(t, env.call(t, http.MethodPost, pathBuyHomeland, map[string]any{
		"fqId": "nosuchdeed", "npcId": "yangzhou001",
	}))
	if code != 1 || message != "房契不存在" {
		t.Fatalf("unknown deed = %d/%q, want 房契不存在", code, message)
	}

	// A deed outside today's offers cannot be bought from this npc.
	listed := map[string]bool{defaultFqID: true}
	for _, row := range rows {
		listed[storeFqID(t, row)] = true
	}
	unlisted := ""
	for _, id := range sortedKeys(env.service.content.deeds) {
		if !listed[id] {
			unlisted = id
			break
		}
	}
	if unlisted == "" {
		t.Fatalf("no unlisted deed found")
	}
	code, message = mustFail(t, env.call(t, http.MethodPost, pathBuyHomeland, map[string]any{
		"fqId": unlisted, "npcId": "yangzhou001",
	}))
	if code != 1 || message != "此房屋暂不出售" {
		t.Fatalf("unlisted deed = %d/%q, want 此房屋暂不出售", code, message)
	}

	for _, body := range []map[string]any{
		{},
		{"npcId": "yangzhou001"},
		{"fqId": fqID},
	} {
		code, message := mustFail(t, env.call(t, http.MethodPost, pathBuyHomeland, body))
		if code != 1 || message != "参数错误" {
			t.Fatalf("missing buy param %v = %d/%q", body, code, message)
		}
	}
}

func TestBuyHomelandRequiresRoleName(t *testing.T) {
	for _, flag := range []string{"N", "D"} {
		doc := defaultRoleDoc()
		doc["isChangeName"] = flag
		env := newTestEnv(t, doc)
		code, message := mustFail(t, env.call(t, http.MethodPost, pathBuyHomeland, map[string]any{
			"fqId": defaultFqID, "npcId": "yangzhou001",
		}))
		if code != 1 || message == "" {
			t.Fatalf("isChangeName=%s = %d/%q, want failure", flag, code, message)
		}
	}

	doc := defaultRoleDoc()
	delete(doc, "name")
	delete(doc, "isChangeName")
	env := newTestEnv(t, doc)
	code, message := mustFail(t, env.call(t, http.MethodPost, pathBuyHomeland, map[string]any{
		"fqId": defaultFqID, "npcId": "yangzhou001",
	}))
	if code != 1 || message != "少侠，先给自己取个响当当的名称再来吧！" {
		t.Fatalf("unnamed role = %d/%q", code, message)
	}
}

func TestBuyHomelandRebuy(t *testing.T) {
	env := newTestEnv(t, nil)
	mustData(t, env.call(t, http.MethodPost, pathPutinFurniture, map[string]any{
		"mid": testMid, "fjId": "fb319_04", "jjId": "zhuozi001",
		"extra": map[string]any{}, "ver": "1",
	}))
	mustData(t, env.call(t, http.MethodPost, pathPushAffair, map[string]any{
		"mid": testMid, "affair_id": 1, "biz_type": 1, "affair_val": map[string]any{},
	}))
	if len(env.state(t).home(testMid).Affairs) == 0 {
		t.Fatalf("expansion affair was not stored")
	}

	store := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou002",
	}))
	rows, _ := store["list"].([]any)
	fqID := storeFqID(t, rows[1])
	cost := intAt(storeRow(t, rows, fqID), "cost")

	before := env.yinpiao(t)
	bought := mustData(t, env.call(t, http.MethodPost, pathBuyHomeland, map[string]any{
		"fqId": fqID, "npcId": "yangzhou002",
	}))
	if got, _ := bought["mid"].(string); got != testMid {
		t.Fatalf("rebuy mid = %q, want %q", got, testMid)
	}
	if got := dataInt(t, bought, "remove_point"); got != cost {
		t.Fatalf("remove_point = %d, want %d", got, cost)
	}
	if got := env.yinpiao(t); got != before-cost {
		t.Fatalf("yinpiao = %d, want %d", got, before-cost)
	}

	role := env.role(t)
	fq := homelandFQ(t, role.Doc)
	if fq["fqId"] != fqID {
		t.Fatalf("rebuy fq.fqId = %v, want %s", fq["fqId"], fqID)
	}
	if valueString(fq["mid"]) != testMid {
		t.Fatalf("rebuy fq.mid = %v, want %s", fq["mid"], testMid)
	}

	layout, ok := env.service.content.House(fqID)
	if !ok {
		t.Fatalf("layout for %s missing", fqID)
	}
	door := layoutDoor(layout)
	if door == "" {
		t.Fatalf("layout %s has no door room", fqID)
	}
	home := env.state(t).home(testMid)
	found := false
	for _, record := range home.Furniture {
		if record.JJID != "zhuozi001" {
			continue
		}
		found = true
		if record.FjID != door {
			t.Fatalf("moved furniture room = %s, want door %s", record.FjID, door)
		}
	}
	if !found {
		t.Fatalf("player furniture was deleted by the rebuy")
	}
	for _, row := range home.Affairs {
		if row != nil && row.AffairID == 1 {
			t.Fatalf("expansion affair survived the rebuy")
		}
	}

	// The employee of the default role follows the new layout's door.
	for _, employee := range env.state(t).Employees {
		if empString(employee, "mid") == testMid && empString(employee, "fjId") == "" {
			t.Fatalf("employee %v lost its room", employee["rwId"])
		}
	}
}

func TestRenameHome(t *testing.T) {
	env := newTestEnv(t, nil)

	renamed := mustData(t, env.call(t, http.MethodPost, pathRenameHome, map[string]any{
		"new_name": "听雨轩", "mid": testMid, "point": 0,
	}))
	if _, ok := renamed["remove_point"]; ok {
		t.Fatalf("free rename returned remove_point (data = %v)", renamed)
	}
	role := env.role(t)
	if got := roleHomelandString(role, "fq", "name"); got != "听雨轩" {
		t.Fatalf("fq.name = %q, want 听雨轩", got)
	}
	if got := env.state(t).home(testMid).IsChangeName; got != "Y" {
		t.Fatalf("is_change_name = %q, want Y after rename", got)
	}

	// The current name is registered, so it cannot be reused.
	code, message := mustFail(t, env.call(t, http.MethodPost, pathRenameHome, map[string]any{
		"new_name": "听雨轩", "mid": testMid, "point": 0,
	}))
	if code != 1 || message != "听雨轩名字已被使用" {
		t.Fatalf("duplicate rename = %d/%q", code, message)
	}

	before := env.yuanbao(t)
	paid := mustData(t, env.call(t, http.MethodPost, pathRenameHome, map[string]any{
		"new_name": "清风阁", "mid": testMid, "point": 100,
	}))
	if got := dataInt(t, paid, "remove_point"); got != 100 {
		t.Fatalf("paid rename remove_point = %d, want 100", got)
	}
	if got := env.yuanbao(t); got != before-100 {
		t.Fatalf("yuanbao = %d, want %d", got, before-100)
	}
	if got := roleHomelandString(env.role(t), "fq", "name"); got != "清风阁" {
		t.Fatalf("fq.name = %q, want 清风阁", got)
	}

	// The old name was released by the successful rename.
	mustData(t, env.call(t, http.MethodPost, pathRenameHome, map[string]any{
		"new_name": "听雨轩", "mid": testMid, "point": 0,
	}))

	for _, body := range []map[string]any{
		{"mid": testMid, "point": 0},
		{"new_name": "   ", "mid": testMid, "point": 0},
		{"new_name": "听雨", "mid": "", "point": 0},
		{"new_name": "听雨", "mid": "abc", "point": 0},
		{"new_name": "听雨", "mid": testMid, "point": -1},
		{"new_name": "六个汉字名字", "mid": testMid, "point": 0},
	} {
		code, message := mustFail(t, env.call(t, http.MethodPost, pathRenameHome, body))
		if code != 1 || message == "" {
			t.Fatalf("invalid rename %v = %d/%q", body, code, message)
		}
	}

	code, message = mustFail(t, env.call(t, http.MethodPost, pathRenameHome, map[string]any{
		"new_name": "听雨轩", "mid": testMid, "point": 0,
	}))
	if code != 1 || message != "听雨轩名字已被使用" {
		t.Fatalf("reused name = %d/%q, want duplicate failure", code, message)
	}

	code, message = mustFail(t, env.call(t, http.MethodPost, pathRenameHome, map[string]any{
		"new_name": "别院", "mid": "999", "point": 0,
	}))
	if code != 1 || message != "房屋异常，修改失败" {
		t.Fatalf("foreign mid = %d/%q, want 房屋异常，修改失败", code, message)
	}

	balance := env.yuanbao(t)
	code, message = mustFail(t, env.call(t, http.MethodPost, pathRenameHome, map[string]any{
		"new_name": "别院", "mid": testMid, "point": balance + 1,
	}))
	if code != 1 || message != "少侠，请攒足元宝再来吧！" {
		t.Fatalf("expensive rename = %d/%q", code, message)
	}
	if got := roleHomelandString(env.role(t), "fq", "name"); got != "听雨轩" {
		t.Fatalf("fq.name = %q, want 听雨轩 after failed rename", got)
	}
	if got := env.yuanbao(t); got != balance {
		t.Fatalf("yuanbao = %d, want %d after failed rename", got, balance)
	}
}

// homelandFQ returns the Homeland.fq object of a role document.
func homelandFQ(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	homeland, ok := doc["Homeland"].(map[string]any)
	if !ok {
		t.Fatalf("Homeland is %T, want object", doc["Homeland"])
	}
	fq, ok := homeland["fq"].(map[string]any)
	if !ok {
		t.Fatalf("Homeland.fq is %T, want object", homeland["fq"])
	}
	return fq
}

func TestPlayerPlacedBuiltinLookalikeSurvivesReloadAndRebuy(t *testing.T) {
	env := newTestEnv(t, nil)
	// chuang001 is also the initial furniture of tsfangjian011 (fb319_04).
	placed := mustData(t, env.call(t, http.MethodPost, pathPutinFurniture, map[string]any{
		"mid": testMid, "fjId": "fb319_04", "jjId": "chuang001",
		"extra": map[string]any{}, "ver": "1",
	}))
	fid, _ := placed["furn_info"].(map[string]any)["fid"].(string)
	if fid == "" {
		t.Fatalf("missing placed fid")
	}
	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	env.service.migrateLegacyHome(role, st)
	home := st.home(testMid)
	rec := home.findFurniture(fid)
	if rec == nil || rec.Builtin || home.FurnBuiltin[fid] {
		t.Fatalf("player-placed same-type furniture was classified builtin: %+v", rec)
	}
	if _, ok := home.FurnPaid[fid]; !ok {
		t.Fatalf("furn_paid marker missing for player-placed furniture: %v", home.FurnPaid)
	}

	store := mustData(t, env.call(t, http.MethodPost, pathHouseStoreList, map[string]any{
		"npcId": "yangzhou002",
	}))
	rows, _ := store["list"].([]any)
	fqID := storeFqID(t, rows[1])
	mustData(t, env.call(t, http.MethodPost, pathBuyHomeland, map[string]any{
		"fqId": fqID, "npcId": "yangzhou002",
	}))
	if again := env.state(t).home(testMid).findFurniture(fid); again == nil {
		t.Fatalf("player-placed furniture was dropped on rebuy")
	}
}
