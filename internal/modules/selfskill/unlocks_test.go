package selfskill

import (
	"encoding/json"
	"testing"
)

func TestZhaoColorsAndUnlock(t *testing.T) {
	env := newTestEnv(t)
	data := mustData(t, env.callPath(pathColors, nil))
	lists := listOf(t, data["lists"])
	if len(lists) != len(mustCatalog(t).Colors) {
		t.Fatalf("colors = %d, want %d", len(lists), len(mustCatalog(t).Colors))
	}
	if got := intAt(data, "yuanbao"); got != testYuanbao {
		t.Fatalf("yuanbao = %d, want %d", got, testYuanbao)
	}
	var locked map[string]any
	for _, entry := range lists {
		if intAt(entry, "state") == 2 {
			locked = entry
			break
		}
	}
	if locked == nil {
		t.Fatal("no locked color in catalog")
	}
	price := intAt(locked, "price")
	before := env.balance()
	unlocked := mustData(t, env.callPath(pathUnlockColor, map[string]any{"colorId": intAt(locked, "id")}))
	if got := env.balance(); got != before-price {
		t.Fatalf("balance = %d, want %d", got, before-price)
	}
	if got := intAt(unlocked, "yuanbao"); got != before-price {
		t.Fatalf("response yuanbao = %d, want %d", got, before-price)
	}
	found := findListEntry(listOf(t, unlocked["lists"]), intAt(locked, "id"))
	if found == nil || intAt(found, "state") != 1 {
		t.Fatalf("unlocked color = %v, want state 1", found)
	}
	mustErr(t, env.callPath(pathUnlockColor, map[string]any{"colorId": intAt(locked, "id")}), 1, "当前该模块已解锁过")
	mustErr(t, env.callPath(pathUnlockColor, map[string]any{"colorId": 99999}), 1, "参数错误2")
}

func TestUnlockColorInsufficientYuanbao(t *testing.T) {
	env := newTestEnvWithBalance(t, 0)
	lists := listOf(t, mustData(t, env.callPath(pathColors, nil))["lists"])
	var locked map[string]any
	for _, entry := range lists {
		if intAt(entry, "state") == 2 && intAt(entry, "price") > 0 {
			locked = entry
			break
		}
	}
	if locked == nil {
		t.Fatal("no locked color")
	}
	mustErr(t, env.callPath(pathUnlockColor, map[string]any{"colorId": intAt(locked, "id")}), 1, "元宝不够")
}

func TestSkillNameAffixListAndUnlock(t *testing.T) {
	env := newTestEnv(t)
	mustErr(t, env.callPath(pathAffixs, nil), 1, "当前没有正在创作的武学")

	env.seedCreating(1001, 1, 10010, 1)
	data := mustData(t, env.callPath(pathAffixs, nil))
	lists := listOf(t, data["lists"])
	if len(lists) == 0 {
		t.Fatal("affix list is empty for methods 1001")
	}
	catalog := mustCatalog(t)
	for _, entry := range lists {
		affix, ok := catalog.Affix(intAt(entry, "id"))
		if !ok || affix.Type != 1001 {
			t.Fatalf("affix %d type mismatch: %+v", intAt(entry, "id"), affix)
		}
	}
	var locked map[string]any
	for _, entry := range lists {
		if intAt(entry, "state") == 2 {
			locked = entry
			break
		}
	}
	if locked == nil {
		t.Fatal("no locked affix")
	}
	price := intAt(locked, "price")
	before := env.balance()
	unlocked := mustData(t, env.callPath(pathUnlockAffix, map[string]any{"affixsId": intAt(locked, "id")}))
	if got := env.balance(); got != before-price {
		t.Fatalf("balance = %d, want %d", got, before-price)
	}
	if found := findListEntry(listOf(t, unlocked["lists"]), intAt(locked, "id")); found == nil || intAt(found, "state") != 1 {
		t.Fatalf("unlocked affix = %v, want state 1", found)
	}
	mustErr(t, env.callPath(pathUnlockAffix, map[string]any{"affixsId": intAt(locked, "id")}), 1, "当前该模块已解锁过")

	// 别的武学三型的后缀不在当前书架的列表里。
	for _, affix := range catalog.Affixs {
		if affix.Type == 2005 {
			mustErr(t, env.callPath(pathUnlockAffix, map[string]any{"affixsId": affix.ID}), 1, "参数错误2")
			break
		}
	}
}

func TestZhaoDscsUnlockAndSetAttr(t *testing.T) {
	env := newTestEnv(t)
	// 1000201: type 1002, action 84001 (官方 config_selfwx_Qtemplate 的默认描述)。
	env.seedCreating(1002, 2, 1000201, 1)

	data := mustData(t, env.callPath(pathDscs, map[string]any{"templateId": 1000201}))
	lists := listOf(t, data["lists"])
	if len(lists) == 0 {
		t.Fatal("dsc list is empty")
	}
	var locked map[string]any
	var unlockedText int64
	for _, entry := range lists {
		if intAt(entry, "state") == 2 && locked == nil {
			locked = entry
		}
		if intAt(entry, "state") == 1 && unlockedText == 0 {
			unlockedText = intAt(entry, "id")
		}
	}
	if locked == nil || unlockedText == 0 {
		t.Fatalf("dsc list lacks locked/unlocked rows: %v", lists)
	}
	seriesID := intAt(locked, "xiLieId")
	before := env.balance()
	unlocked := mustData(t, env.callPath(pathUnlockSeries, map[string]any{"xiLieId": seriesID, "templateId": 1000201}))
	if got := env.balance(); got != before-1500 {
		t.Fatalf("balance = %d, want %d", got, before-1500)
	}
	catalog := mustCatalog(t)
	texts := catalog.TextsForSeries(seriesID)
	count := 0
	for _, entry := range listOf(t, unlocked["lists"]) {
		if intAt(entry, "xiLieId") == seriesID {
			count++
			if intAt(entry, "state") != 1 {
				t.Fatalf("series entry state = %d, want 1", intAt(entry, "state"))
			}
		}
	}
	if count != len(texts) {
		t.Fatalf("series rows = %d, want %d", count, len(texts))
	}
	mustErr(t, env.callPath(pathUnlockSeries, map[string]any{"xiLieId": seriesID, "templateId": 1000201}), 1, "当前该模块已解锁过")
	mustErr(t, env.callPath(pathUnlockSeries, map[string]any{"xiLieId": seriesID, "templateId": 999999}), 1, "参数错误1")

	// 设置名称 + 已解锁颜色 1 + 已解锁系列里的文本。
	textID := texts[len(texts)-1]
	attr := mustData(t, env.callPath(pathSetAttr, map[string]any{
		"skillId": 1, "zhaoIndex": 1, "name": "新招式", "colorId": 1, "dscId": textID,
	}))
	if attr == nil {
		t.Fatal("set_zhao_attr returned no data")
	}
	book := mustData(t, env.callPath(pathBooks, nil))["creatingBook"].(map[string]any)
	zhao := zhaoAt(t, book, 1)
	if name, _ := zhao["name"].(string); name != "新招式" {
		t.Fatalf("zhao name = %q", name)
	}
	if got := intAt(zhao, "dscId"); got != textID {
		t.Fatalf("dscId = %d, want %d", got, textID)
	}
	if got := intAt(zhao, "colorId"); got != 1 {
		t.Fatalf("colorId = %d, want 1", got)
	}

	// 未解锁系列 (列表里的待买代表行) 不能设置。
	var lockedText int64
	for _, entry := range listOf(t, mustData(t, env.callPath(pathDscs, map[string]any{"templateId": 1000201}))["lists"]) {
		if intAt(entry, "state") == 2 && intAt(entry, "xiLieId") != seriesID {
			lockedText = intAt(entry, "id")
			break
		}
	}
	if lockedText == 0 {
		t.Fatal("no locked dsc text")
	}
	mustErr(t, env.callPath(pathSetAttr, map[string]any{
		"skillId": 1, "zhaoIndex": 1, "dscId": lockedText,
	}), 1, "请先解锁该招式描述")

	// 未解锁颜料不能设置。
	lockedColor := int64(0)
	for _, entry := range listOf(t, mustData(t, env.callPath(pathColors, nil))["lists"]) {
		if intAt(entry, "state") == 2 {
			lockedColor = intAt(entry, "id")
			break
		}
	}
	if lockedColor == 0 {
		t.Fatal("no locked color")
	}
	mustErr(t, env.callPath(pathSetAttr, map[string]any{
		"skillId": 1, "zhaoIndex": 1, "colorId": lockedColor,
	}), 1, "请先解锁该颜色")

	mustErr(t, env.callPath(pathSetAttr, map[string]any{"skillId": 1, "zhaoIndex": 99, "name": "x"}), 1, "参数错误1")
	mustErr(t, env.callPath(pathSetAttr, map[string]any{"skillId": 99, "zhaoIndex": 1, "name": "x"}), 1, "参数错误1")
}

func TestSuccessRate(t *testing.T) {
	env := newTestEnv(t)
	base := floatAt(mustData(t, env.callPath(pathRate, map[string]any{"lv": 50})))
	if base < 0.9 || base > 1.0 {
		t.Fatalf("base rate = %v, want 0.90..1.0", base)
	}
	env.seedCreating(1001, 1, 10010, 6)
	if got := floatAt(mustData(t, env.callPath(pathRate, map[string]any{"lv": 50}))); got >= base {
		t.Fatalf("rate with 6 moves = %v, want below %v", got, base)
	}
	// 达到招式上限时官方直接返回 0。
	env.seedCreating(1001, 1, 10010, 49)
	if got := floatAt(mustData(t, env.callPath(pathRate, map[string]any{"lv": 50}))); got != 0 {
		t.Fatalf("rate at cap = %v, want 0", got)
	}

	// 神思卷轴 (+1.0) 把成功率顶过 1; 一次创作后清掉。
	env = newTestEnv(t)
	env.mutateInherit(map[string]any{"propActive": "chuangzuodaoju003", "other": "keep"})
	if got := floatAt(mustData(t, env.callPath(pathRate, map[string]any{"lv": 50}))); got < 1.5 {
		t.Fatalf("rate with prop = %v, want >= 1.5", got)
	}
	_ = mustData(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 50}))
	raw := env.role().String(inheritStateKey)
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("inheritskin state = %q: %v", raw, err)
	}
	if prop, _ := doc["propActive"].(string); prop != "" {
		t.Fatalf("propActive = %q, want cleared", prop)
	}
	if doc["other"] != "keep" {
		t.Fatalf("unknown inherit field dropped: %v", doc)
	}
}

func floatAt(response map[string]any) float64 {
	value, _ := toFloat64(response["successRate"])
	return value
}
