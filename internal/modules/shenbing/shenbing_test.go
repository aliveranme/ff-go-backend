package shenbing

import (
	"fmt"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

const defaultRoleDoc = `{
	"userid": 7,
	"amartial": 100,
	"bmartial": 0,
	"cmartial": 0,
	"dmartial": 0,
	"currencyVersion": 5,
	"dataVer": 1,
	"items": [{"itemId":"skillUpItem01","count":5,"id":1}],
	"shenBingItems": []
}`

func TestModulePatterns(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	official := env.module.OfficialPatterns()
	if len(official) != 9 {
		t.Fatalf("OfficialPatterns() = %d, want 9: %v", len(official), official)
	}
	for _, pattern := range official {
		if pattern == "POST "+pathMakeWeapon || pattern == "GET "+pathRemoveYB {
			t.Fatalf("supplement endpoint %q must not be in OfficialPatterns", pattern)
		}
	}
}

func TestContainsBlockedWord(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)

	if code := errcode(env.call("POST", "/api/v5/contains_blocked_word", map[string]any{"s": "小贩"})); code != 1 {
		t.Fatalf("blocked word errcode = %d, want 1", code)
	}
	if code := errcode(env.call("POST", "/api/v5/contains_blocked_word", map[string]any{"s": "青龙偃月剑"})); code != 0 {
		t.Fatalf("clean name errcode = %d, want 0", code)
	}
	if code := errcode(env.call("POST", "/api/v5/contains_blocked_word", map[string]any{})); code != 2 {
		t.Fatalf("missing s errcode = %d, want 2", code)
	}
	// 官方 isForbid("") 放行空串。
	if code := errcode(env.call("POST", "/api/v5/contains_blocked_word", map[string]any{"s": ""})); code != 0 {
		t.Fatalf("empty s errcode = %d, want 0", code)
	}
}

func TestRandomWeaponDesc(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	data := dataOf(t, env.call("GET", "/api/v5/get_random_weapon_desc/1", nil))
	if stringValue(data["weapon_out"]) == "" || stringValue(data["weapon_in"]) == "" {
		t.Fatalf("weapon_out/weapon_in missing: %v", data)
	}
	if code := errcode(env.call("GET", "/api/v5/get_random_weapon_desc/9", nil)); code != 1 {
		t.Fatalf("invalid type errcode = %d, want 1", code)
	}
}

func TestMakeWeaponRecordsOwnedWeapon(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	data := dataOf(t, env.call("POST", "/api/v5/make_weapon", map[string]any{
		"weapon_type": 1, "weapon_name": "青龙剑", "weapon_color": 2,
	}))
	id := stringValue(data["id"])
	if id == "" || stringValue(data["desc"]) == "" {
		t.Fatalf("make_weapon data = %v", data)
	}
	if stringValue(data["out"]) == "" || stringValue(data["weapon_in"]) == "" {
		t.Fatalf("make_weapon out/in missing: %v", data)
	}
	if intOf(t, data, "weapon_type") != 1 {
		t.Fatalf("weapon_type = %v", data["weapon_type"])
	}

	doc := env.roleDoc(t)
	items, _ := doc[shenBingItemsKey].([]any)
	if len(items) != 1 {
		t.Fatalf("shenBingItems = %#v, want 1 item", doc[shenBingItemsKey])
	}
	weapon, _ := items[0].(map[string]any)
	if stringValue(weapon["id"]) != id || stringValue(weapon["name"]) != "青龙剑" ||
		stringValue(weapon["type"]) != "剑" || stringValue(weapon["typeDesc"]) == "" {
		t.Fatalf("stored weapon = %v", weapon)
	}

	list := dataOf(t, env.call("GET", "/api/v5/get_user_shenbings", nil))
	shenbings, _ := list["shenBingItems"].([]any)
	if len(shenbings) != 1 {
		t.Fatalf("get_user_shenbings = %#v, want 1 item", list["shenBingItems"])
	}

	// 名称命中屏蔽词时不落地。
	if code := errcode(env.call("POST", "/api/v5/make_weapon", map[string]any{
		"weapon_type": 1, "weapon_name": "小贩", "weapon_color": 1,
	})); code != 1 {
		t.Fatalf("blocked make errcode = %d, want 1", code)
	}
	if code := errcode(env.call("POST", "/api/v5/make_weapon", map[string]any{
		"weapon_type": 6, "weapon_name": "古琴", "weapon_color": 1,
	})); code != 1 {
		t.Fatalf("unsupported type errcode = %d, want 1", code)
	}
}

func TestWeaponOwnershipAcrossRoles(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	if err := env.store.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount, UserID: 8, SlotIndex: 1,
		Document: []byte(`{"userid":8,"items":[],"shenBingItems":[]}`),
	}); err != nil {
		t.Fatal(err)
	}
	data := dataOf(t, env.call("POST", "/api/v5/make_weapon", map[string]any{
		"weapon_type": 2, "weapon_name": "雁翎刀", "weapon_color": 1,
	}))
	id := stringValue(data["id"])

	mine := dataOf(t, env.call("GET", "/api/v5/get_user_shenbings", nil))
	if len(mine["shenBingItems"].([]any)) != 1 {
		t.Fatalf("owner list = %#v", mine["shenBingItems"])
	}
	other := dataOf(t, env.callAs("GET", "/api/v5/get_user_shenbings", nil, 8))
	if got := other["shenBingItems"].([]any); len(got) != 0 {
		t.Fatalf("other role sees %#v, want empty", got)
	}
	otherCounts := dataOf(t, env.callAs("POST", "/api/v5/get_weapon_cuilian_num", map[string]any{"wid": id}, 8))
	if len(otherCounts) != 0 {
		t.Fatalf("other role cuilian = %v, want empty", otherCounts)
	}
}

func TestUpgradeWeapon(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	made := dataOf(t, env.call("POST", "/api/v5/make_weapon", map[string]any{
		"weapon_type": 1, "weapon_name": "青锋", "weapon_color": 1,
	}))
	id := stringValue(made["id"])

	// 名字带客户端颜色前缀也必须匹配到同一把武器。
	data := dataOf(t, env.call("POST", "/api/v5/upgrade_weapon", map[string]any{
		"weapon_type": 1, "weapon_name": "HIY青锋", "weapon_color": 3,
		"weapon_gold_level": 4, "weapon_neili_level": 2,
		"weapon_neilicast": 120, "weapon_goldcast": 80,
	}))
	if stringValue(data["id"]) != id || stringValue(data["desc"]) == "" {
		t.Fatalf("upgrade data = %v", data)
	}
	if intOf(t, data, "weapon_gold_level") != 4 || intOf(t, data, "weapon_neili_level") != 2 {
		t.Fatalf("upgrade levels = %v", data)
	}
	doc := env.roleDoc(t)
	items := doc[shenBingItemsKey].([]any)
	weapon := items[0].(map[string]any)
	if intOf(t, weapon, "goldcast") != 80 || intOf(t, weapon, "neilicast") != 120 {
		t.Fatalf("stored upgrade = %v", weapon)
	}

	if code := errcode(env.call("POST", "/api/v5/upgrade_weapon", map[string]any{
		"weapon_type": 1, "weapon_name": "不存在", "weapon_gold_level": 1, "weapon_neili_level": 0,
	})); code != 1 {
		t.Fatalf("unknown weapon errcode = %d, want 1", code)
	}
	if code := errcode(env.call("POST", "/api/v5/upgrade_weapon", map[string]any{
		"weapon_type": 1, "weapon_name": "青锋",
	})); code != 1 {
		t.Fatalf("missing levels errcode = %d, want 1", code)
	}
}

func TestCuilianLedgerReplayAndCap(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	made := dataOf(t, env.call("POST", "/api/v5/make_weapon", map[string]any{
		"weapon_type": 3, "weapon_name": "盘龙棍", "weapon_color": 1,
	}))
	wid := stringValue(made["id"])

	body := map[string]any{
		"wid": wid,
		"results": map[string]any{
			"cuiliancailiao1": map[string]any{"sucNum": 3, "defNum": 1},
		},
		"sum": 0,
	}
	if code := errcode(env.call("POST", "/api/v5/incr_weapon_cuilian_num", body)); code != 0 {
		t.Fatalf("incr errcode = %d", code)
	}
	// 同一请求重发只回放，不重复累加。
	if code := errcode(env.call("POST", "/api/v5/incr_weapon_cuilian_num", body)); code != 0 {
		t.Fatalf("replay errcode = %d", code)
	}
	counts := dataOf(t, env.call("POST", "/api/v5/get_weapon_cuilian_num", map[string]any{"wid": wid}))
	if intOf(t, counts, "cuiliancailiao1") != 3 {
		t.Fatalf("cuilian counts = %v", counts)
	}
	filtered := dataOf(t, env.call("POST", "/api/v5/get_weapon_cuilian_num", map[string]any{
		"wid": wid, "itemId": "cuiliancailiao1",
	}))
	if len(filtered) != 1 || intOf(t, filtered, "cuiliancailiao1") != 3 {
		t.Fatalf("filtered counts = %v", filtered)
	}

	// 单调上限：服务端已记 3 次，旧请求上报 sum=2 时不再累加。
	stale := map[string]any{
		"wid": wid,
		"results": map[string]any{
			"cuiliancailiao1": map[string]any{"sucNum": 1},
		},
		"sum": 2,
	}
	if code := errcode(env.call("POST", "/api/v5/incr_weapon_cuilian_num", stale)); code != 0 {
		t.Fatalf("stale errcode = %d, want 0", code)
	}
	counts = dataOf(t, env.call("POST", "/api/v5/get_weapon_cuilian_num", map[string]any{"wid": wid}))
	if intOf(t, counts, "cuiliancailiao1") != 3 {
		t.Fatalf("stale upload changed count: %v", counts)
	}
	// 下一批上传（sum=3）正常累加到 4。
	next := map[string]any{
		"wid": wid,
		"results": map[string]any{
			"cuiliancailiao1": map[string]any{"sucNum": 1},
		},
		"sum": 3,
	}
	if code := errcode(env.call("POST", "/api/v5/incr_weapon_cuilian_num", next)); code != 0 {
		t.Fatalf("next errcode = %d, want 0", code)
	}
	counts = dataOf(t, env.call("POST", "/api/v5/get_weapon_cuilian_num", map[string]any{"wid": wid}))
	if intOf(t, counts, "cuiliancailiao1") != 4 {
		t.Fatalf("counts after next = %v", counts)
	}
	unknown := map[string]any{
		"wid": wid,
		"results": map[string]any{
			"not_a_material": map[string]any{"sucNum": 1},
		},
		"sum": 4,
	}
	if code := errcode(env.call("POST", "/api/v5/incr_weapon_cuilian_num", unknown)); code != 1 {
		t.Fatalf("unknown material errcode = %d, want 1", code)
	}
	if code := errcode(env.call("POST", "/api/v5/get_weapon_cuilian_num", map[string]any{})); code != 1 {
		t.Fatalf("missing wid errcode = %d, want 1", code)
	}
}

func TestMartialUpgradeCostsAndInsufficient(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	body := map[string]any{"id": "100002", "martial_id": "basic", "currencyVersion": 1}
	data := dataOf(t, env.call("POST", "/api/v5/martial_upgrade", body))
	currencyList, _ := data["currency_list"].(map[string]any)
	if len(currencyList) != 4 {
		t.Fatalf("currency_list = %#v, want 4 keys", data["currency_list"])
	}
	if intOf(t, currencyList, "amartial") != 80 {
		t.Fatalf("amartial = %v, want 80", currencyList["amartial"])
	}
	for _, key := range []string{"amartial", "bmartial", "cmartial", "dmartial"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("flat currency %q missing: %v", key, data)
		}
	}
	resource, _ := data["resource_list"].([]any)
	if len(resource) != 1 || stringValue(resource[0].(map[string]any)["id"]) != "amartial" {
		t.Fatalf("resource_list = %#v", data["resource_list"])
	}
	if _, ok := data["reitem_list"].([]any); !ok {
		t.Fatalf("reitem_list = %#v, want array", data["reitem_list"])
	}
	if intOf(t, data, "currencyVersion") <= 0 || intOf(t, data, "dataVer") <= 0 {
		t.Fatalf("versions = %v", data)
	}

	// 重发同一请求不重复扣费。
	dataOf(t, env.call("POST", "/api/v5/martial_upgrade", body))
	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatal(err)
	}
	if got := role.Currency("amartial"); got != 80 {
		t.Fatalf("amartial after replay = %d, want 80", got)
	}

	insufficient := env.call("POST", "/api/v5/martial_upgrade", map[string]any{
		"id": "100011", "martial_id": "basic", "currencyVersion": 2,
	})
	if code := errcode(insufficient); code != 1 || stringValue(insufficient["errmsg"]) != "突破资源不足，突破失败" {
		t.Fatalf("insufficient = %v", insufficient)
	}
	if code := errcode(env.call("POST", "/api/v5/martial_upgrade", map[string]any{
		"id": "999", "martial_id": "basic", "currencyVersion": 1,
	})); code != 1 {
		t.Fatalf("unknown config errcode = %d, want 1", code)
	}
}

func TestZhaoUpgradeItems(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	body := map[string]any{"id": "100010", "zhao_id": "bashiheyi", "currencyVersion": 1}
	data := dataOf(t, env.call("POST", "/api/v5/zhao_upgrade", body))
	reitem, _ := data["reitem_list"].([]any)
	if len(reitem) != 1 {
		t.Fatalf("reitem_list = %#v", data["reitem_list"])
	}
	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatal(err)
	}
	if got := role.ItemCount("skillUpItem01"); got != 3 {
		t.Fatalf("skillUpItem01 = %d, want 3", got)
	}
	// 重发不重复扣道具。
	dataOf(t, env.call("POST", "/api/v5/zhao_upgrade", body))
	role, _ = env.roles.Load(t.Context(), testAccount, testUserID)
	if got := role.ItemCount("skillUpItem01"); got != 3 {
		t.Fatalf("skillUpItem01 after replay = %d, want 3", got)
	}
	if intOf(t, data, "currencyVersion") <= 0 {
		t.Fatalf("currencyVersion = %v", data["currencyVersion"])
	}

	// 招式类型与突破配置不匹配。
	var mismatch string
	for name, skillType := range env.module.Service().Content().ZhaoTypes {
		if skillType != 1 {
			mismatch = name
			break
		}
	}
	if mismatch != "" {
		response := env.call("POST", "/api/v5/zhao_upgrade", map[string]any{
			"id": "100010", "zhao_id": mismatch, "currencyVersion": 2,
		})
		if code := errcode(response); code != 1 {
			t.Fatalf("mismatch errcode = %d, want 1 (%v)", code, response)
		}
	}
	// skillUpItem02 不在背包里。
	insufficient := env.call("POST", "/api/v5/zhao_upgrade", map[string]any{
		"id": "110010", "zhao_id": "", "currencyVersion": 3,
	})
	if code := errcode(insufficient); code != 1 || stringValue(insufficient["errmsg"]) != "突破资源不足，突破失败" {
		t.Fatalf("insufficient = %v", insufficient)
	}
	if code := errcode(env.call("POST", "/api/v5/zhao_upgrade", map[string]any{
		"id": "100010", "zhao_id": "bashiheyi", "currencyVersion": 0,
	})); code != 1 {
		t.Fatalf("currencyVersion 0 errcode = %d, want 1", code)
	}
}

func TestRemoveYuanbaoIdempotent(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	_, err := env.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "test:credit:yuanbao", AccountID: testAccount, RoleID: "7",
		Currency: wallet.AccountCurrency, Amount: 40, Reference: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	data := dataOf(t, env.call("GET", "/api/v5/remove_yuanbao/30/tx-a", nil))
	if intOf(t, data, "yuanbao") != 10 || intOf(t, data, "cost") != 30 || stringValue(data["trans_id"]) != "tx-a" {
		t.Fatalf("remove_yuanbao data = %v", data)
	}
	replay := dataOf(t, env.call("GET", "/api/v5/remove_yuanbao/30/tx-a", nil))
	if intOf(t, replay, "yuanbao") != 10 {
		t.Fatalf("replay data = %v", replay)
	}
	if code := errcode(env.call("GET", "/api/v5/remove_yuanbao/100/tx-b", nil)); code != 1 {
		t.Fatalf("insufficient errcode = %d, want 1", code)
	}
	if code := errcode(env.call("GET", "/api/v5/remove_yuanbao/0/tx-c", nil)); code != 1 {
		t.Fatalf("zero num errcode = %d, want 1", code)
	}
}

func TestUpdateDataState(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	data := dataOf(t, env.call("POST", "/api/v5/update_data_state", map[string]any{
		"id": "cangyige_1", "state": 2,
	}))
	if stringValue(data["id"]) != "cangyige_1" || intOf(t, data, "state") != 2 {
		t.Fatalf("data state = %v", data)
	}
	var stored int64
	if err := env.db.QueryRowContext(t.Context(),
		`SELECT state FROM shenbing_data_state WHERE account_id = ? AND user_id = ? AND data_id = ?`,
		testAccount, testUserID, "cangyige_1",
	).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 2 {
		t.Fatalf("stored state = %d, want 2", stored)
	}
	if code := errcode(env.call("POST", "/api/v5/update_data_state", map[string]any{"id": "x"})); code != 1 {
		t.Fatalf("missing state errcode = %d, want 1", code)
	}
}

func TestConcurrentMakeWeapons(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	const workers = 8
	ids := make(chan string, workers)
	var wg sync.WaitGroup
	for index := range workers {
		wg.Go(func() {
			response := env.call("POST", "/api/v5/make_weapon", map[string]any{
				"weapon_type": 1, "weapon_name": fmt.Sprintf("并发剑%d", index), "weapon_color": 1,
			})
			data, ok := response["data"].(map[string]any)
			if !ok {
				t.Errorf("make response = %v", response)
				return
			}
			ids <- stringValue(data["id"])
		})
	}
	wg.Wait()
	close(ids)
	seen := map[string]struct{}{}
	for id := range ids {
		if id == "" {
			t.Fatal("empty weapon id")
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate weapon id %q", id)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != workers {
		t.Fatalf("unique ids = %d, want %d", len(seen), workers)
	}
	doc := env.roleDoc(t)
	if items, _ := doc[shenBingItemsKey].([]any); len(items) != workers {
		t.Fatalf("shenBingItems = %d, want %d", len(items), workers)
	}
}

func TestUserShenbingsFillsTypeDesc(t *testing.T) {
	env := newTestEnv(t, defaultRoleDoc)
	env.seedWeapon(t, map[string]any{
		"id": "legacy_1", "name": "古剑", "type": "剑", "bType": "长剑",
	})
	data := dataOf(t, env.call("GET", "/api/v5/get_user_shenbings", nil))
	items, _ := data["shenBingItems"].([]any)
	if len(items) != 1 {
		t.Fatalf("shenBingItems = %#v", data["shenBingItems"])
	}
	weapon := items[0].(map[string]any)
	if stringValue(weapon["id"]) != "legacy_1" || stringValue(weapon["typeDesc"]) != "这是一把镔铁打造的长剑" {
		t.Fatalf("legacy weapon = %v", weapon)
	}
}
