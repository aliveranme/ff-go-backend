package meridian

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

const testZhao = "AblationMoonbeam"

func testZhaoCanye() string { return testZhao + "canye" }

func TestInsightStartAndComplete(t *testing.T) {
	env := newTestEnv(t, nil)

	info := mustData(t, env.call(t, http.MethodPost, pathInsightData, nil))
	if got := dataInt(t, info, "realmLevel"); got != defaultRealmLevel {
		t.Fatalf("realmLevel = %d, want %d", got, defaultRealmLevel)
	}
	if got := dataInt(t, info, "meditateenergyNum"); got != 100 {
		t.Fatalf("meditateenergyNum = %d, want 100", got)
	}

	start := mustData(t, env.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"currencyVersion": 2,
		"insightData": map[string]any{
			"zhaoId":             testZhao,
			"canyeId":            testZhaoCanye(),
			"canyeCost":          1,
			"meditateenergyCost": 10,
		},
	}))
	if got := dataInt(t, start, "currencyVersion"); got <= 2 {
		t.Fatalf("currencyVersion = %d, want bumped above 2", got)
	}
	if got, want := env.currency(t, "meditateenergy"), int64(90); got != want {
		t.Fatalf("meditateenergy = %d, want %d", got, want)
	}
	state := env.insight(t)
	if len(state.Active) != 1 {
		t.Fatalf("activeInsights = %v, want one record", state.Active)
	}
	record := state.Active[0]
	if got := intAt(record, "needTime"); got != 14400+144*10 {
		t.Fatalf("needTime = %d, want 15840", got)
	}
	if got := intAt(record, "addZhaoExp"); got != 1000+10*10 {
		t.Fatalf("addZhaoExp = %d, want 1100", got)
	}

	// Starting a second insight while one runs is rejected.
	mustFail(t, env.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"insightData": map[string]any{"zhaoId": testZhao, "canyeCost": 1},
	}))
	// Finishing too early is rejected.
	mustFail(t, env.call(t, http.MethodPost, pathInsightDone, map[string]any{"zhaoId": testZhao}))

	env.now = env.now.Add(5 * time.Hour)
	done := mustData(t, env.call(t, http.MethodPost, pathInsightDone, map[string]any{"zhaoId": testZhao}))
	if got := dataInt(t, done, "addZhaoExp"); got != 1100 {
		t.Fatalf("addZhaoExp = %d, want 1100", got)
	}
	if len(env.insight(t).Active) != 0 {
		t.Fatal("insight still active after completion")
	}

	// A lost response retried within the replay window returns the reward again
	// without granting it twice.
	replay := mustData(t, env.call(t, http.MethodPost, pathInsightDone, map[string]any{"zhaoId": testZhao}))
	if got := dataInt(t, replay, "addZhaoExp"); got != 1100 {
		t.Fatalf("replayed addZhaoExp = %d, want 1100", got)
	}
}

func TestInsightStartReplayDoesNotDoubleCharge(t *testing.T) {
	env := newTestEnv(t, nil)
	body := map[string]any{
		"insightData": map[string]any{
			"zhaoId": testZhao, "canyeId": testZhaoCanye(), "canyeCost": 1, "meditateenergyCost": 10,
		},
	}
	first := mustData(t, env.call(t, http.MethodPost, pathInsightStart, body))
	replay := mustData(t, env.call(t, http.MethodPost, pathInsightStart, body))
	if dataInt(t, replay, "currencyVersion") != dataInt(t, first, "currencyVersion") {
		t.Fatalf("start replay = %v, want %v", replay, first)
	}
	if got, want := env.currency(t, "meditateenergy"), int64(90); got != want {
		t.Fatalf("meditateenergy = %d, want %d (no double charge)", got, want)
	}
	if active := env.insight(t).Active; len(active) != 1 {
		t.Fatalf("activeInsights = %v, want one record", active)
	}

	// Different cost signature while active must still be rejected.
	mustFail(t, env.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"insightData": map[string]any{"zhaoId": testZhao, "canyeCost": 2},
	}))
}

func TestInsightCancel(t *testing.T) {
	env := newTestEnv(t, nil)
	mustData(t, env.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"insightData": map[string]any{
			"zhaoId": testZhao, "canyeCost": 1, "meditateenergyCost": 1,
		},
	}))
	cancel := mustData(t, env.call(t, http.MethodPost, pathInsightCancel, map[string]any{"zhaoId": testZhao}))
	if got := dataInt(t, cancel, "currencyVersion"); got <= 0 {
		t.Fatalf("currencyVersion = %d, want positive", got)
	}
	if len(env.insight(t).Active) != 0 {
		t.Fatal("insight still active after cancel")
	}
	// G7-494: 音讯重试/重复取消在短 TTL 内回放成功，不再报“没有招式正在领悟中”。
	replay := mustData(t, env.call(t, http.MethodPost, pathInsightCancel, map[string]any{"zhaoId": testZhao}))
	if got := dataInt(t, replay, "currencyVersion"); got <= 0 {
		t.Fatalf("replayed cancel currencyVersion = %d, want positive", got)
	}
	env.now = env.now.Add(61 * time.Second)
	mustFail(t, env.call(t, http.MethodPost, pathInsightCancel, map[string]any{"zhaoId": testZhao}))

	// A finished insight cannot be cancelled (official rejects it).
	env2 := newTestEnv(t, nil)
	mustData(t, env2.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"insightData": map[string]any{"zhaoId": testZhao, "canyeCost": 1},
	}))
	env2.now = env2.now.Add(6 * time.Hour)
	mustFail(t, env2.call(t, http.MethodPost, pathInsightCancel, map[string]any{"zhaoId": testZhao}))
}

func TestInsightFuse(t *testing.T) {
	env := newTestEnv(t, nil)
	body := map[string]any{
		"currencyVersion": 2,
		"fuseCost":        map[string]any{testZhaoCanye(): 2},
	}
	data := mustData(t, env.call(t, http.MethodPost, pathInsightFuse, body))
	if got := dataInt(t, data, "addNum"); got != 32 {
		t.Fatalf("addNum = %d, want 32 (16 base x2)", got)
	}
	if got := dataInt(t, data, "meditateenergyNum"); got != 132 {
		t.Fatalf("meditateenergyNum = %d, want 132", got)
	}
	if got := dataInt(t, data, "fusedCount"); got != 32 {
		t.Fatalf("fusedCount = %d, want 32", got)
	}

	// Immediate retry replays the response without crediting again.
	replay := mustData(t, env.call(t, http.MethodPost, pathInsightFuse, body))
	if got := dataInt(t, replay, "meditateenergyNum"); got != 132 {
		t.Fatalf("replayed meditateenergyNum = %d, want 132", got)
	}
	if got := env.currency(t, "meditateenergy"); got != 132 {
		t.Fatalf("meditateenergy after replay = %d, want 132", got)
	}

	// After the replay window it charges again.
	env.now = env.now.Add(11 * time.Second)
	again := mustData(t, env.call(t, http.MethodPost, pathInsightFuse, body))
	if got := dataInt(t, again, "meditateenergyNum"); got != 164 {
		t.Fatalf("meditateenergyNum = %d, want 164", got)
	}
	if got := env.insight(t).FusedCount; got != 64 {
		t.Fatalf("fusedCount = %d, want 64", got)
	}
}

func TestInsightFuseWeeklyCap(t *testing.T) {
	doc := defaultRoleDoc()
	doc["_insight"] = mustJSON(t, map[string]any{
		"realmLevel": 1,
		"fusedCount": 1520,
		"weekKey":    weekKey(time.Now()),
	})
	doc["zhaoShuXiang"] = []any{
		map[string]any{"itemId": testZhaoCanye(), "count": 10},
	}
	env := newTestEnv(t, doc)
	mustFail(t, env.call(t, http.MethodPost, pathInsightFuse, map[string]any{
		"fuseCost": map[string]any{testZhaoCanye(): 3},
	}))
	if got, want := env.currency(t, "meditateenergy"), int64(100); got != want {
		t.Fatalf("meditateenergy = %d, want %d (no credit past the cap)", got, want)
	}
	if got := env.insight(t).FusedCount; got != 1520 {
		t.Fatalf("fusedCount = %d, want 1520", got)
	}
}

func TestInsightInsufficientInputs(t *testing.T) {
	lowEnergy := defaultRoleDoc()
	lowEnergy["meditateenergy"] = 5
	env := newTestEnv(t, lowEnergy)
	mustFail(t, env.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"insightData": map[string]any{
			"zhaoId": testZhao, "canyeCost": 1, "meditateenergyCost": 10,
		},
	}))
	if len(env.insight(t).Active) != 0 {
		t.Fatal("insight started without enough meditateenergy")
	}

	noPages := defaultRoleDoc()
	noPages["zhaoShuXiang"] = []any{}
	env2 := newTestEnv(t, noPages)
	mustFail(t, env2.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"insightData": map[string]any{"zhaoId": testZhao, "canyeCost": 2},
	}))

	mustFail(t, env2.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"insightData": map[string]any{"zhaoId": "NoSuchZhao", "canyeCost": 1},
	}))
	mustFail(t, env2.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"insightData": map[string]any{"zhaoId": testZhao, "canyeId": "wrongcanye", "canyeCost": 1},
	}))
	mustFail(t, env2.call(t, http.MethodPost, pathInsightStart, map[string]any{
		"insightData": map[string]any{"zhaoId": testZhao, "canyeCost": 0, "meditateenergyCost": 0},
	}))
	// Fusion of an unknown page or with no pages is rejected.
	mustFail(t, env2.call(t, http.MethodPost, pathInsightFuse, map[string]any{
		"fuseCost": map[string]any{testZhaoCanye(): 1},
	}))
	mustFail(t, env2.call(t, http.MethodPost, pathInsightFuse, map[string]any{
		"fuseCost": map[string]any{"unknowncanye": 1},
	}))
}

func TestAdvanceInsightRealm(t *testing.T) {
	doc := defaultRoleDoc()
	doc["skills"] = advanceReadySkills()
	env := newTestEnv(t, doc)

	data := mustData(t, env.call(t, http.MethodPost, pathInsightAdv, map[string]any{"currencyVersion": 2}))
	if got := dataInt(t, data, "realmLevel"); got != 2 {
		t.Fatalf("realmLevel = %d, want 2", got)
	}
	if got, want := env.currency(t, "dmartial"), int64(1000-160); got != want {
		t.Fatalf("dmartial = %d, want %d", got, want)
	}
	if got, want := env.currency(t, "meditateenergy"), int64(100-50); got != want {
		t.Fatalf("meditateenergy = %d, want %d", got, want)
	}

	// Retrying in the replay window returns the same result without paying again.
	replay := mustData(t, env.call(t, http.MethodPost, pathInsightAdv, nil))
	if got := dataInt(t, replay, "realmLevel"); got != 2 {
		t.Fatalf("replayed realmLevel = %d, want 2", got)
	}
	if got, want := env.currency(t, "dmartial"), int64(1000-160); got != want {
		t.Fatalf("dmartial after replay = %d, want %d", got, want)
	}
	if got := env.insight(t).RealmLevel; got != 2 {
		t.Fatalf("persisted realm = %d, want 2", got)
	}
}

func TestAdvanceInsightRealmMultiCurrencyIsAtomic(t *testing.T) {
	doc := defaultRoleDoc()
	doc["skills"] = advanceReadySkills()
	// level 1 needs dmartial 160 + meditateenergy 50; 第一项够、第二项不足。
	doc["dmartial"] = 1000
	doc["meditateenergy"] = 10
	env := newTestEnv(t, doc)
	mustFail(t, env.call(t, http.MethodPost, pathInsightAdv, nil))
	if got, want := env.currency(t, "dmartial"), int64(1000); got != want {
		t.Fatalf("dmartial = %d, want %d (no partial deduction)", got, want)
	}
	if got, want := env.currency(t, "meditateenergy"), int64(10); got != want {
		t.Fatalf("meditateenergy = %d, want %d", got, want)
	}
	if got := env.insight(t).RealmLevel; got != defaultRealmLevel {
		t.Fatalf("realm = %d, want %d", got, defaultRealmLevel)
	}
}

func TestAdvanceInsightRealmRejects(t *testing.T) {
	// Conditions unmet: only two skills.
	weak := defaultRoleDoc()
	weak["skills"] = map[string]any{
		"skillA": map[string]any{"exp": 1},
		"skillB": map[string]any{"exp": 1},
	}
	env := newTestEnv(t, weak)
	mustFail(t, env.call(t, http.MethodPost, pathInsightAdv, nil))

	// Conditions met but the currency is short.
	poor := defaultRoleDoc()
	poor["skills"] = advanceReadySkills()
	poor["dmartial"] = 10
	env2 := newTestEnv(t, poor)
	mustFail(t, env2.call(t, http.MethodPost, pathInsightAdv, nil))
	if got := env2.insight(t).RealmLevel; got != defaultRealmLevel {
		t.Fatalf("realm = %d, want %d", got, defaultRealmLevel)
	}

	// Already at max realm.
	maxed := defaultRoleDoc()
	maxed["_insight"] = mustJSON(t, map[string]any{"realmLevel": maxRealmLevel})
	env3 := newTestEnv(t, maxed)
	if message := mustFail(t, env3.call(t, http.MethodPost, pathInsightAdv, nil)); message != "领悟境界已达最高" {
		t.Fatalf("errmsg = %q, want max-realm rejection", message)
	}
}

// advanceReadySkills satisfies level 1: 13 skills, one 兵器 at level 300.
func advanceReadySkills() map[string]any {
	skills := map[string]any{
		"BigDipperSowrdVII": map[string]any{"exp": 405001},
	}
	for _, id := range []string{
		"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", "a10", "a11", "a12",
	} {
		skills[id] = map[string]any{"exp": 1}
	}
	return skills
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshalling %v: %v", value, err)
	}
	return string(raw)
}
