package gm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	modules "aliveranme.io/ff-go-backend/internal/modules"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestGMCurrencySyncsEconomyAndRoleDocument(t *testing.T) {
	env := newTestEnv(t, false)

	data := mustData(t, env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "money", "num": 500, "action": "add",
	}))
	if got := dataInt(t, data, "balance"); got != 100500 {
		t.Fatalf("money balance = %d, want 100500", got)
	}
	if got := env.role(t).Currency("money"); got != 100500 {
		t.Fatalf("role money = %d, want 100500 (shop/economy read role doc)", got)
	}
	data = mustData(t, env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "money", "num": 9999, "action": "set",
	}))
	if got := dataInt(t, data, "balance"); got != 9999 {
		t.Fatalf("money after set = %d, want 9999", got)
	}
	if got := env.role(t).Currency("money"); got != 9999 {
		t.Fatalf("role money after set = %d, want 9999", got)
	}
	// Official remove failure still returns errcode 0 with unchanged balance.
	data = mustData(t, env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "money", "num": 99999, "action": "remove",
	}))
	if got := dataInt(t, data, "num"); got != 9999 {
		t.Fatalf("money after insufficient remove = %d, want 9999", got)
	}

	martial := mustData(t, env.call(t, http.MethodPost, pathAddMartialCurrency, nil))
	balances, ok := martial["currency"].(map[string]any)
	if !ok {
		t.Fatalf("currency = %T, want object", martial["currency"])
	}
	for _, currency := range martialCurrencies {
		if got := intAt(balances, currency); got != 1000 {
			t.Fatalf("%s response balance = %d, want 1000", currency, got)
		}
		if got := env.role(t).Currency(currency); got != 1000 {
			t.Fatalf("role %s = %d, want 1000 (dailymisc/shenbing read role doc)", currency, got)
		}
	}
}

func TestSectBuildMaxUsesOfficialBuildingTops(t *testing.T) {
	env := newTestEnv(t, false)
	tops, err := loadSectBuildingTops()
	if err != nil {
		t.Fatalf("loadSectBuildingTops: %v", err)
	}
	if len(tops) != 17 {
		t.Fatalf("official buildings = %d, want 17", len(tops))
	}
	var maxSgb int64
	for _, top := range tops {
		if top.Sgbpoint > maxSgb {
			maxSgb = top.Sgbpoint
		}
	}

	data := mustData(t, env.call(t, http.MethodPost, pathExchangeGoods, map[string]any{
		"itemId": "sectbuild_max", "num": 1,
	}))
	if got := dataInt(t, data, "buildings"); got != int64(len(tops)) {
		t.Fatalf("buildings = %d, want %d", got, len(tops))
	}
	if got := dataInt(t, data, "maxSgbpoint"); got != maxSgb {
		t.Fatalf("maxSgbpoint = %d, want %d", got, maxSgb)
	}
	role := env.role(t)
	teacher, err := teacherDocument(role)
	if err != nil {
		t.Fatalf("teacherDocument: %v", err)
	}
	builds, _ := teacher["builds"].(map[string]any)
	for _, top := range tops {
		build, ok := builds[top.ID].(map[string]any)
		if !ok {
			t.Fatalf("building %s missing from _teacherBuild.builds", top.ID)
		}
		if got := intAt(build, "lv"); got != top.Lv {
			t.Fatalf("building %s lv = %d, want official top %d", top.ID, got, top.Lv)
		}
		if got := intAt(build, "exp"); got != top.MaxExp {
			t.Fatalf("building %s exp = %d, want official top maxExp %d", top.ID, got, top.MaxExp)
		}
		if got := intAt(build, "state"); got != 0 {
			t.Fatalf("building %s state = %d, want 0", top.ID, got)
		}
		for _, key := range []string{"startTime", "targetLv", "needExp"} {
			if _, exists := build[key]; exists {
				t.Fatalf("building %s still has %s: %v", top.ID, key, build)
			}
		}
	}
	for currency, floor := range sectWalletFloors(maxSgb) {
		if got := env.balance(t, currency); got < floor {
			t.Fatalf("%s wallet = %d, want >= %d", currency, got, floor)
		}
	}

	// 重复调用幂等，不再叠加钱包余额。
	before := map[string]int64{}
	for currency := range sectWalletFloors(maxSgb) {
		before[currency] = env.balance(t, currency)
	}
	mustData(t, env.call(t, http.MethodPost, pathExchangeGoods, map[string]any{
		"itemId": "sectbuild_max", "num": 1,
	}))
	for currency, old := range before {
		if got := env.balance(t, currency); got != old {
			t.Fatalf("%s changed on repeated sectbuild_max: %d -> %d", currency, old, got)
		}
	}
}

func TestGMDateFieldsUseFiveAMGameDay(t *testing.T) {
	env := newTestEnv(t, false)
	env.module.service.now = func() int64 {
		return time.Date(2027, 1, 15, 2, 0, 0, 0, time.Local).Unix()
	}

	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_reset_task/4", nil))
	role := env.role(t)
	shop, err := objectDocument(role, shopKey)
	if err != nil {
		t.Fatalf("objectDocument(_shop): %v", err)
	}
	devote, _ := shop["devote"].(map[string]any)
	if got := intAt(devote, "today"); got != 0 {
		t.Fatalf("devote.today = %d, want 0", got)
	}
	if day, _ := devote["day"].(string); day != "20270114" {
		t.Fatalf("devote.day = %q, want 20270114 (05:00 game day)", day)
	}

	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_reset_task/5", nil))
	teacher, _ := objectDocument(env.role(t), teacherBuildKey)
	if day, _ := teacher["day"].(string); day != "2027-01-14" {
		t.Fatalf("teacherBuild.day after reset = %q, want 2027-01-14", day)
	}
	mustData(t, env.call(t, http.MethodPost, pathSectBuildAction, map[string]any{
		"type": 3, "number": 0,
	}))
	teacher, _ = objectDocument(env.role(t), teacherBuildKey)
	if day, _ := teacher["day"].(string); day != "2027-01-14" {
		t.Fatalf("teacherBuild.day after type3 = %q, want 2027-01-14", day)
	}
}

func TestGMAuditLogRecordsWrite(t *testing.T) {
	env := newTestEnv(t, false)
	var buf bytes.Buffer
	env.module.log = slog.New(slog.NewTextHandler(&buf, nil))
	mustData(t, env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": 7, "action": "add",
	}))
	logged := buf.String()
	for _, want := range []string{"gm audit", testAccount, "42", pathTestCurrency} {
		if !strings.Contains(logged, want) {
			t.Fatalf("audit log missing %q: %s", want, logged)
		}
	}
}

func TestGMXinShenMaxUsesFistProgression(t *testing.T) {
	env := newTestEnv(t, false)
	if err := loadFistXinShenTop(); err != nil {
		t.Fatalf("loadFistXinShenTop: %v", err)
	}
	data := mustData(t, env.call(t, http.MethodPost, pathGMXinShenMax, nil))
	wantLevel := fistMaxStage
	wantMax := fistBaseXinShen + fistMaxMind
	if got := dataInt(t, data, "level"); got != wantLevel {
		t.Fatalf("level = %d, want %d", got, wantLevel)
	}
	if got := dataInt(t, data, "max"); got != wantMax {
		t.Fatalf("max = %d, want %d", got, wantMax)
	}
	state, err := stateDocument(env.role(t), fistKey)
	if err != nil {
		t.Fatalf("stateDocument(_fist): %v", err)
	}
	if got, _ := toInt64(state["xsLevel"]); got != fistMaxStage-1 {
		t.Fatalf("xsLevel = %d, want %d", got, fistMaxStage-1)
	}
	if got, _ := toInt64(state["xsCurr"]); got != wantMax {
		t.Fatalf("xsCurr = %d, want %d", got, wantMax)
	}
	if unlocked, _ := state["unlocked"].(bool); !unlocked {
		t.Fatalf("unlocked flag was lost: %v", state["unlocked"])
	}
}

func TestGMShenbingLimitAndWeight(t *testing.T) {
	env := newTestEnv(t, false)
	updateRoleDoc(t, env, func(role *roledata.Role) error {
		role.Doc["shenBingItems"] = []any{
			map[string]any{"id": "w1", "name": "剑一", "weight": int64(10)},
			map[string]any{"id": "w2", "name": "刀二", "weight": int64(20)},
		}
		return nil
	})

	limit := mustData(t, env.call(t, http.MethodPost, pathGMShenbingLimit, map[string]any{"limit": 400}))
	if got := dataInt(t, limit, "limit"); got != 400 {
		t.Fatalf("limit = %d, want 400", got)
	}
	role := env.role(t)
	if got := role.Int("bagShenBingNumLimit"); got != 400 {
		t.Fatalf("bagShenBingNumLimit = %d, want 400", got)
	}
	if got := role.Int("shenBingNumLimit"); got != 400 {
		t.Fatalf("shenBingNumLimit = %d, want 400", got)
	}
	flags, _ := role.Doc["_flags"].(map[string]any)
	if got, _ := toInt64(flags["GM_神兵上限"]); got != 400 {
		t.Fatalf("flag GM_神兵上限 = %v, want 400", flags["GM_神兵上限"])
	}

	all := mustData(t, env.call(t, http.MethodPost, pathGMShenbingWeight, map[string]any{"weight": 12.5}))
	if got := dataInt(t, all, "changed"); got != 2 {
		t.Fatalf("changed = %d, want 2", got)
	}
	weapons := roleWeaponsDoc(env.role(t))
	for _, weapon := range weapons {
		got, _, _ := floatParam(weapon, "weight")
		if got != 12.5 {
			t.Fatalf("weapon %v weight = %v, want 12.5", weapon["id"], weapon["weight"])
		}
		if marker, _ := toInt64(weapon["gmWeight"]); marker != 1 {
			t.Fatalf("weapon %v gmWeight = %v, want 1", weapon["id"], weapon["gmWeight"])
		}
	}
	one := mustData(t, env.call(t, http.MethodPost, pathGMShenbingWeight, map[string]any{
		"id": "w1", "weight": 7,
	}))
	if got := dataInt(t, one, "changed"); got != 1 {
		t.Fatalf("single changed = %d, want 1", got)
	}
	weapons = roleWeaponsDoc(env.role(t))
	for _, weapon := range weapons {
		got, _, _ := floatParam(weapon, "weight")
		want := 7.0
		if weapon["id"] == "w2" {
			want = 12.5
		}
		if got != want {
			t.Fatalf("weapon %v weight = %v, want %v", weapon["id"], got, want)
		}
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, pathGMShenbingWeight, map[string]any{
		"id": "missing", "weight": 7,
	})); code != 1 {
		t.Fatalf("unknown weapon errcode = %d, want 1", code)
	}
}

func TestGMMeridianAllActivatesEveryContentRow(t *testing.T) {
	raw, err := modules.ModuleFS("meridian").ReadFile("assets/meridian.json")
	if err != nil {
		t.Fatalf("reading meridian.json: %v", err)
	}
	var table struct {
		Acupoints []map[string]any `json:"acupoints"`
		Links     []map[string]any `json:"links"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatalf("decoding meridian.json: %v", err)
	}
	env := newTestEnv(t, false)
	data := mustData(t, env.call(t, http.MethodPost, pathGMMeridianAll, nil))
	if got := dataInt(t, data, "acupoints"); got != int64(len(table.Acupoints)) {
		t.Fatalf("acupoints = %d, want %d", got, len(table.Acupoints))
	}
	if got := dataInt(t, data, "buffs"); got != int64(len(table.Links)) {
		t.Fatalf("buffs = %d, want %d", got, len(table.Links))
	}
	role := env.role(t)
	flags, _ := role.Doc["_flags"].(map[string]any)
	if got, _ := toInt64(flags["GM_隐脉全开"]); got != 1 {
		t.Fatalf("GM_隐脉全开 = %v, want 1", flags["GM_隐脉全开"])
	}
	mirror, ok := role.Doc["hiddenMeridianData"].(map[string]any)
	if !ok {
		t.Fatalf("hiddenMeridianData is %T, want object", role.Doc["hiddenMeridianData"])
	}
	if acupoints, _ := mirror["acupointMap"].(map[string]any); len(acupoints) != len(table.Acupoints) {
		t.Fatalf("acupointMap = %d rows, want %d", len(acupoints), len(table.Acupoints))
	}
	if buffs, _ := mirror["buffMap"].(map[string]any); len(buffs) != len(table.Links) {
		t.Fatalf("buffMap = %d rows, want %d", len(buffs), len(table.Links))
	}
	if _, err := stateDocument(role, meridianKey); err != nil {
		t.Fatalf("reading _meridian: %v", err)
	}
	// Repeated call is idempotent (version stays, all rows stay present).
	again := mustData(t, env.call(t, http.MethodPost, pathGMMeridianAll, nil))
	if already, _ := again["already"].(bool); !already {
		t.Fatalf("second gm_meridian_all already = %v, want true", again["already"])
	}
	if got := dataInt(t, again, "version"); got != dataInt(t, data, "version") {
		t.Fatalf("version changed on repeat: %d -> %d", dataInt(t, data, "version"), got)
	}
	if got := dataInt(t, again, "dataVer"); got <= 0 {
		t.Fatalf("dataVer = %d, want positive", got)
	}
}

func TestTestCurrencySetIsAtomicUnderConcurrency(t *testing.T) {
	env := newTestEnv(t, false)
	done := make(chan error, 32)
	for i := range 32 {
		go func(i int) {
			target := int64(100)
			if i%2 == 1 {
				target = 200
			}
			response := env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
				"currencyId": "money", "num": target, "action": "set",
			})
			if intAt(response, "errcode") != 0 {
				done <- fmt.Errorf("set money response = %v", response)
				return
			}
			done <- nil
		}(i)
	}
	for range 32 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	got := env.role(t).Currency("money")
	if got != 100 && got != 200 {
		t.Fatalf("money after concurrent sets = %d, want 100 or 200 (no additive race)", got)
	}

	done = make(chan error, 32)
	for i := range 32 {
		go func(i int) {
			target := int64(100)
			if i%2 == 1 {
				target = 200
			}
			response := env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
				"currencyId": "yuanbao", "num": target, "action": "set",
			})
			if intAt(response, "errcode") != 0 {
				done <- fmt.Errorf("set yuanbao response = %v", response)
				return
			}
			done <- nil
		}(i)
	}
	for range 32 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	got = env.balance(t, "yuanbao")
	if got != 100 && got != 200 {
		t.Fatalf("yuanbao after concurrent sets = %d, want 100 or 200", got)
	}
	if roleYuanbao := env.role(t).Int("yuanbao"); roleYuanbao != got {
		t.Fatalf("role yuanbao projection = %d, want wallet %d", roleYuanbao, got)
	}
}
