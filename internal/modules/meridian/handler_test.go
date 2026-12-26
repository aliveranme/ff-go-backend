package meridian

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestHiddenInfoReadsPillBalance(t *testing.T) {
	env := newTestEnv(t, nil)
	data := mustData(t, env.call(t, http.MethodGet, pathHiddenInfo, nil))
	if got := dataInt(t, data, "ygpill"); got != 5 {
		t.Fatalf("ygpill = %d, want 5", got)
	}
}

func TestUnlockGems(t *testing.T) {
	env := newTestEnv(t, nil)
	response := env.call(t, http.MethodPost, pathUnlockGems, map[string]any{
		"id":              "11011",
		"version":         0,
		"currencyVersion": 2,
	})
	data := mustData(t, response)
	if got := dataInt(t, data, "count"); got != 5 {
		t.Fatalf("count = %d, want 5", got)
	}
	if got := dataInt(t, data, "version"); got <= 0 {
		t.Fatalf("version = %d, want positive", got)
	}
	if got := dataInt(t, data, "currencyVersion"); got <= 2 {
		t.Fatalf("currencyVersion = %d, want bumped above 2", got)
	}
	if got, want := env.currency(t, "amartial"), int64(5000-720); got != want {
		t.Fatalf("amartial = %d, want %d", got, want)
	}
	if got, want := env.currency(t, "bmartial"), int64(2000-80); got != want {
		t.Fatalf("bmartial = %d, want %d", got, want)
	}
	if buffs := env.hidden(t).Buffs; len(buffs) != 1 || buffs[0] != "11011" {
		t.Fatalf("buffs = %v, want [11011]", buffs)
	}

	// Unlocking again is idempotent and must not charge twice.
	repeat := mustData(t, env.call(t, http.MethodPost, pathUnlockGems, map[string]any{"id": "11011"}))
	if got, want := env.currency(t, "amartial"), int64(5000-720); got != want {
		t.Fatalf("amartial after repeat = %d, want %d", got, want)
	}
	if got := dataInt(t, repeat, "version"); got != dataInt(t, data, "version") {
		t.Fatalf("version changed on idempotent unlock: %d -> %d", dataInt(t, data, "version"), got)
	}
}

func TestVesselStartFinishCancel(t *testing.T) {
	env := newTestEnv(t, nil)

	start := mustData(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{
		"id": "101", "version": 0,
	}))
	if got := dataInt(t, start, "version"); got != 1 {
		t.Fatalf("start version = %d, want 1", got)
	}
	state := env.hidden(t)
	if !state.Acupoint.Active || state.Acupoint.ID != "101" {
		t.Fatalf("acupoint slot = %+v, want active 101", state.Acupoint)
	}
	if remaining := state.Acupoint.FinishTime - env.now.Unix(); remaining != 60 {
		t.Fatalf("remaining = %d, want 60s (acupoint 101 time)", remaining)
	}
	if _, ok := env.role(t).Doc[clientMirrorKey]; !ok {
		t.Fatal("hiddenMeridianData mirror was not written")
	}

	// 提前完成必须被拒绝；到点后才能结算。
	mustFail(t, env.call(t, http.MethodPost, pathFinishVessel, map[string]any{"id": "101"}))
	env.advance(60 * time.Second)
	finish := mustData(t, env.call(t, http.MethodPost, pathFinishVessel, map[string]any{
		"id": "101", "version": 1,
	}))
	if got := dataInt(t, finish, "version"); got != 2 {
		t.Fatalf("finish version = %d, want 2", got)
	}
	state = env.hidden(t)
	if state.Acupoint.Active {
		t.Fatalf("acupoint slot still active after finish: %+v", state.Acupoint)
	}
	if !containsString(state.Activated["minditem1"], "101") {
		t.Fatalf("activated = %v, want 101 in minditem1", state.Activated)
	}

	// Retrying the finish after a lost response is not an error.
	retry := mustData(t, env.call(t, http.MethodPost, pathFinishVessel, map[string]any{"id": "101"}))
	if got := dataInt(t, retry, "version"); got != 2 {
		t.Fatalf("retry version = %d, want 2", got)
	}

	// 102 requires 101, which is now activated.
	mustData(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "102"}))
	cancel := mustData(t, env.call(t, http.MethodPost, pathCancelVessel, map[string]any{"id": "102"}))
	if got := dataInt(t, cancel, "version"); got != 4 {
		t.Fatalf("cancel version = %d, want 4", got)
	}
	if env.hidden(t).Acupoint.Active {
		t.Fatal("acupoint slot still active after cancel")
	}

	// Cancelling with no running event is a rejection, never a fake success.
	mustFail(t, env.call(t, http.MethodPost, pathCancelVessel, map[string]any{"id": "102"}))
}

func TestVesselRejectsOutOfOrderAcupoint(t *testing.T) {
	env := newTestEnv(t, nil)
	// 102 needs 101 first.
	mustFail(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "102"}))
	if state := env.hidden(t); state.Acupoint.Active {
		t.Fatalf("slot started despite unmet precondition: %+v", state.Acupoint)
	}
	// 201 belongs to chart 2, not the current chart.
	mustFail(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "201"}))
	// Unknown acupoint.
	mustFail(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "nope"}))
	if state := env.hidden(t); state.Version != 0 {
		t.Fatalf("version = %d, want 0 after rejected starts", state.Version)
	}
}

func TestAccelerateVessel(t *testing.T) {
	env := newTestEnv(t, nil)
	mustData(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "101"}))
	env.advance(60 * time.Second)
	mustData(t, env.call(t, http.MethodPost, pathFinishVessel, map[string]any{"id": "101"}))
	mustData(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "102"}))

	// 7200s remain; one pill covers 300s. Five pills are owned, ten requested.
	data := mustData(t, env.call(t, http.MethodPost, pathAccelerateVessel, map[string]any{
		"id": "102", "cost": 10, "version": 3,
	}))
	if got := dataInt(t, data, "cost"); got != 5 {
		t.Fatalf("cost = %d, want 5 (balance)", got)
	}
	if got := dataInt(t, data, "speedUpTime"); got != 5*speedUpSeconds {
		t.Fatalf("speedUpTime = %d, want %d", got, 5*speedUpSeconds)
	}
	if got := dataInt(t, data, "count"); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
	state := env.hidden(t)
	if remaining := state.Acupoint.FinishTime - env.now.Unix(); remaining != 7200-5*speedUpSeconds {
		t.Fatalf("remaining = %d, want %d", remaining, 7200-5*speedUpSeconds)
	}
	if got := env.items(t, residualItemID); got != 0 {
		t.Fatalf("pills = %d, want 0", got)
	}

	// No pills left: the response is honest about using nothing.
	empty := mustData(t, env.call(t, http.MethodPost, pathAccelerateVessel, map[string]any{
		"id": "102", "cost": 3,
	}))
	if got := dataInt(t, empty, "cost"); got != 0 {
		t.Fatalf("cost = %d, want 0", got)
	}
}

func TestBreakThroughFlow(t *testing.T) {
	env := newTestEnv(t, nil)
	env.activateChart(t, "minditem1")
	start := mustData(t, env.call(t, http.MethodPost, pathStartBreak, map[string]any{
		"id": "minditem1", "version": 0, "currencyVersion": 2,
	}))
	if got := dataInt(t, start, "version"); got != 1 {
		t.Fatalf("version = %d, want 1", got)
	}
	if got, want := env.currency(t, "dmartial"), int64(1000-19); got != want {
		t.Fatalf("dmartial = %d, want %d", got, want)
	}
	state := env.hidden(t)
	if !state.BreakThrough.Active || state.BreakThrough.ID != "minditem1" {
		t.Fatalf("break slot = %+v", state.BreakThrough)
	}
	if remaining := state.BreakThrough.FinishTime - env.now.Unix(); remaining != 50280 {
		t.Fatalf("remaining = %d, want 50280s", remaining)
	}

	mustFail(t, env.call(t, http.MethodPost, pathFinishBreak, map[string]any{"id": "minditem1"}))
	env.advance(50280 * time.Second)
	mustData(t, env.call(t, http.MethodPost, pathFinishBreak, map[string]any{"id": "minditem1"}))
	state = env.hidden(t)
	if state.BreakThrough.Active {
		t.Fatal("break slot still active")
	}
	if state.ChartID != "minditem2" {
		t.Fatalf("chartId = %q, want minditem2", state.ChartID)
	}
	if !state.YuQi || state.YuQiChart != "minditem1" {
		t.Fatalf("yuQi = %v chart = %q, want true/minditem1", state.YuQi, state.YuQiChart)
	}
	if len(state.Activated["minditem2"]) != 0 {
		t.Fatalf("new chart activation = %v, want empty", state.Activated["minditem2"])
	}

	// Retrying the finish after a lost response returns the same version.
	breakRetry := mustData(t, env.call(t, http.MethodPost, pathFinishBreak, map[string]any{"id": "minditem1"}))
	if got := dataInt(t, breakRetry, "version"); got != 2 {
		t.Fatalf("break retry version = %d, want 2", got)
	}
	// Official requires id; an id-less retry must not silently succeed.
	mustFail(t, env.call(t, http.MethodPost, pathFinishBreak, map[string]any{}))

	// A retry must name the chart that was just finished, not the next chart.
	mustFail(t, env.call(t, http.MethodPost, pathFinishBreak, map[string]any{"id": "minditem2"}))

	// Chart 1 is no longer current.
	mustFail(t, env.call(t, http.MethodPost, pathStartBreak, map[string]any{"id": "minditem1"}))

	// Cancel requires a running breakthrough.
	env.activateChart(t, "minditem2")
	mustFail(t, env.call(t, http.MethodPost, pathCancelBreak, map[string]any{"id": "minditem2"}))
	mustData(t, env.call(t, http.MethodPost, pathStartBreak, map[string]any{"id": "minditem2"}))
	mustData(t, env.call(t, http.MethodPost, pathCancelBreak, map[string]any{"id": "minditem2"}))
	if env.hidden(t).BreakThrough.Active {
		t.Fatal("break slot still active after cancel")
	}
}

func TestAccelerateBreakThrough(t *testing.T) {
	env := newTestEnv(t, nil)
	env.activateChart(t, "minditem1")
	mustData(t, env.call(t, http.MethodPost, pathStartBreak, map[string]any{"id": "minditem1"}))
	data := mustData(t, env.call(t, http.MethodPost, pathAccelerateBreak, map[string]any{
		"id": "minditem1", "cost": 2,
	}))
	if got := dataInt(t, data, "cost"); got != 2 {
		t.Fatalf("cost = %d, want 2", got)
	}
	if got := dataInt(t, data, "count"); got != 3 {
		t.Fatalf("count = %d, want 3", got)
	}
	state := env.hidden(t)
	if remaining := state.BreakThrough.FinishTime - env.now.Unix(); remaining != 50280-2*speedUpSeconds {
		t.Fatalf("remaining = %d, want %d", remaining, 50280-2*speedUpSeconds)
	}
	// cost 0 is an honest no-op and must not bump the version.
	before := env.hidden(t).Version
	noop := mustData(t, env.call(t, http.MethodPost, pathAccelerateBreak, map[string]any{
		"id": "minditem1", "cost": 0,
	}))
	if got := dataInt(t, noop, "cost"); got != 0 {
		t.Fatalf("noop cost = %d, want 0", got)
	}
	if got := dataInt(t, noop, "version"); got != before {
		t.Fatalf("noop version = %d, want %d", got, before)
	}

	// Requesting more than the balance only charges what is available and
	// never moves finish_time past now.
	over := mustData(t, env.call(t, http.MethodPost, pathAccelerateBreak, map[string]any{
		"id": "minditem1", "cost": 999,
	}))
	if got := dataInt(t, over, "cost"); got != 3 {
		t.Fatalf("over cost = %d, want 3 (remaining balance)", got)
	}
	if got := env.hidden(t); got.BreakThrough.FinishTime-env.now.Unix() != 50280-5*speedUpSeconds {
		t.Fatalf("remaining = %d, want %d", got.BreakThrough.FinishTime-env.now.Unix(), 50280-5*speedUpSeconds)
	}

	// Mismatched chart id is rejected.
	mustFail(t, env.call(t, http.MethodPost, pathAccelerateBreak, map[string]any{
		"id": "minditem2", "cost": 1,
	}))
}

// TestVesselRetryScopedToCurrentChart 保证旧玄脉图的已完成穴位不会被当成
// 当前冲穴的重试, 否则跨破境后的错误请求会被静默吞掉。
func TestVesselRetryScopedToCurrentChart(t *testing.T) {
	env := newTestEnv(t, nil)
	mustData(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "101"}))
	env.advance(60 * time.Second)
	mustData(t, env.call(t, http.MethodPost, pathFinishVessel, map[string]any{"id": "101"}))
	env.activateChart(t, "minditem1")
	mustData(t, env.call(t, http.MethodPost, pathStartBreak, map[string]any{"id": "minditem1"}))
	env.advance(50280 * time.Second)
	mustData(t, env.call(t, http.MethodPost, pathFinishBreak, map[string]any{"id": "minditem1"}))
	if got := env.hidden(t).ChartID; got != "minditem2" {
		t.Fatalf("chartId = %q, want minditem2", got)
	}
	mustFail(t, env.call(t, http.MethodPost, pathFinishVessel, map[string]any{"id": "101"}))
}

func TestBreakThroughStartIsIdempotent(t *testing.T) {
	env := newTestEnv(t, nil)
	env.activateChart(t, "minditem1")
	first := mustData(t, env.call(t, http.MethodPost, pathStartBreak, map[string]any{"id": "minditem1"}))
	second := mustData(t, env.call(t, http.MethodPost, pathStartBreak, map[string]any{"id": "minditem1"}))
	if got := dataInt(t, second, "version"); got != dataInt(t, first, "version") {
		t.Fatalf("version changed on retry: %d -> %d", dataInt(t, first, "version"), got)
	}
	if got, want := env.currency(t, "dmartial"), int64(1000-19); got != want {
		t.Fatalf("dmartial = %d, want %d (charged once)", got, want)
	}
}

func TestSectGuidance(t *testing.T) {
	env := newTestEnv(t, nil)
	info := mustData(t, env.call(t, http.MethodPost, pathGuidanceInfo, nil))
	if got := dataInt(t, info, "guidanceCount"); got != guidancePerWeek {
		t.Fatalf("guidanceCount = %d, want %d", got, guidancePerWeek)
	}
	if got := dataInt(t, info, "speedUpTime"); got != guidanceSpeedUp {
		t.Fatalf("speedUpTime = %d, want %d", got, guidanceSpeedUp)
	}
	if _, ok := info["list"].([]any); !ok {
		t.Fatalf("list is %T, want array", info["list"])
	}

	mustData(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "101"}))
	before := env.hidden(t).Acupoint.FinishTime

	first := mustData(t, env.call(t, http.MethodPost, pathGuidance, map[string]any{
		"familyId": "1", "id": "101", "version": 1,
	}))
	if got := dataInt(t, first, "speedUpTime"); got != guidanceSpeedUp {
		t.Fatalf("speedUpTime = %d, want %d", got, guidanceSpeedUp)
	}
	if got := dataInt(t, first, "guidanceCount"); got != guidancePerWeek-1 {
		t.Fatalf("guidanceCount = %d, want %d", got, guidancePerWeek-1)
	}
	if got := env.hidden(t).Acupoint.FinishTime; got != before-guidanceSpeedUp {
		t.Fatalf("finishTime = %d, want %d", got, before-guidanceSpeedUp)
	}

	mustData(t, env.call(t, http.MethodPost, pathGuidance, map[string]any{"id": "101"}))
	mustFail(t, env.call(t, http.MethodPost, pathGuidance, map[string]any{"id": "101"}))
}

func TestInsufficientResourcesAreRejected(t *testing.T) {
	doc := defaultRoleDoc()
	doc["dmartial"] = 0
	doc["amartial"] = 0
	doc["bmartial"] = 0
	env := newTestEnv(t, doc)
	env.activateChart(t, "minditem1")

	mustFail(t, env.call(t, http.MethodPost, pathStartBreak, map[string]any{"id": "minditem1"}))
	if state := env.hidden(t); state.BreakThrough.Active || state.Version != 0 {
		t.Fatalf("state changed despite insufficient dmartial: %+v", state)
	}
	mustFail(t, env.call(t, http.MethodPost, pathUnlockGems, map[string]any{"id": "11011"}))
	if buffs := env.hidden(t).Buffs; len(buffs) != 0 {
		t.Fatalf("gems unlocked without resources: %v", buffs)
	}
	if got := env.currency(t, "dmartial"); got != 0 {
		t.Fatalf("dmartial = %d, want 0", got)
	}
}

func TestUnknownContentIsRejected(t *testing.T) {
	env := newTestEnv(t, nil)
	mustFail(t, env.call(t, http.MethodPost, pathStartBreak, map[string]any{"id": "minditem999"}))
	mustFail(t, env.call(t, http.MethodPost, pathUnlockGems, map[string]any{"id": "99999"}))
	mustFail(t, env.call(t, http.MethodPost, pathAccelerateVessel, map[string]any{"id": "101", "cost": 1}))
}

func TestMirrorSeedsServerState(t *testing.T) {
	doc := defaultRoleDoc()
	doc[clientMirrorKey] = map[string]any{
		"version":                   7,
		"currHiddenMeridianChartId": "minditem1",
		"yuQiState":                 true,
		"acupointMap": map[string]any{
			"101": map[string]any{"isActivated": true},
		},
		"buffMap": map[string]any{"11011": map[string]any{}},
	}
	env := newTestEnv(t, doc)

	// 102's precondition (101) comes from the mirror, so the start succeeds and
	// the version continues from the mirrored 7.
	data := mustData(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "102"}))
	if got := dataInt(t, data, "version"); got != 8 {
		t.Fatalf("version = %d, want 8 (mirror seeded version 7)", got)
	}
	state := env.hidden(t)
	if !state.YuQi {
		t.Fatal("yuQi flag from the mirror was lost")
	}
	if !containsString(state.Buffs, "11011") {
		t.Fatalf("buffs = %v, want the mirrored 11011", state.Buffs)
	}
	if _, ok := env.role(t).Doc[hiddenKey]; !ok {
		t.Fatal("server state was not persisted")
	}
}

func TestMirrorKeepsClientOnlyFields(t *testing.T) {
	doc := defaultRoleDoc()
	doc[clientMirrorKey] = map[string]any{
		"yuQiBuffAttrs": map[string]any{"1": map[string]any{"hp": 10}},
	}
	env := newTestEnv(t, doc)
	mustData(t, env.call(t, http.MethodPost, pathStartVessel, map[string]any{"id": "101"}))
	mirror, ok := env.role(t).Doc[clientMirrorKey].(map[string]any)
	if !ok {
		t.Fatalf("mirror is %T, want object", env.role(t).Doc[clientMirrorKey])
	}
	attrs, ok := mirror["yuQiBuffAttrs"].(map[string]any)
	if !ok || len(attrs) != 1 {
		t.Fatalf("yuQiBuffAttrs = %v, want the client's value preserved", mirror["yuQiBuffAttrs"])
	}
}

func TestWeekKeyShiftsAtMondayFive(t *testing.T) {
	// 2026-12-21 is a Monday.
	monday := time.Date(2026, 12, 21, 4, 59, 0, 0, time.Local)
	after := time.Date(2026, 12, 21, 5, 0, 0, 0, time.Local)
	if weekKey(monday) == weekKey(after) {
		t.Fatalf("weekKey did not roll over at Monday 05:00: %q", weekKey(monday))
	}
	if weekKey(after) != weekKey(time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local)) {
		t.Fatal("weekKey changed within the same game week")
	}
}

// 客户端上传抹掉 m_meridianImprintings 与顶层旧镜像键后，服务端仍能从
// _meridian 内的镜像恢复（G2-148）。
func TestImprintMirrorSurvivesSaveUpload(t *testing.T) {
	doc := defaultRoleDoc()
	doc[imprintKey] = map[string]any{
		"mPageList":      map[string]any{"1": []any{"imp-a", "imp-b"}},
		"mImprintingMap": map[string]any{"imp-a": map[string]any{}, "imp-b": map[string]any{}},
		"_rev":           2,
	}
	env := newTestEnv(t, doc)
	if _, err := env.service.SyncImprintings(t.Context(), testAccount, testUserID, true); err != nil {
		t.Fatalf("SyncImprintings() error = %v", err)
	}
	stored := env.role(t).String(hiddenKey)
	if !strings.Contains(stored, "imprintMirror") {
		t.Fatalf("_meridian missing imprintMirror: %s", stored)
	}

	// 模拟一次客户端上传：mPageList 被清空，且旧的顶层镜像键丢失；_meridian 由
	// serverOwnedFields 保留。
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc[imprintKey] = map[string]any{
			"mPageList":      map[string]any{"1": []any{}},
			"mImprintingMap": map[string]any{},
			"_rev":           2,
		}
		delete(role.Doc, imprintMirrorKey)
		return nil
	}); err != nil {
		t.Fatalf("simulating upload: %v", err)
	}
	mustData(t, env.call(t, http.MethodGet, pathHiddenInfo, nil))
	restored, ok := env.role(t).Doc[imprintKey].(map[string]any)
	if !ok {
		t.Fatalf("m_meridianImprintings = %T, want object", env.role(t).Doc[imprintKey])
	}
	if score := ImprintingsScore(restored); score != 4 {
		t.Fatalf("restored imprint score = %d, want 4 (2 pages + 2 map keys)", score)
	}
}

func TestAdvanceConditionSkillClassification(t *testing.T) {
	env := newTestEnv(t, nil)
	role := &roledata.Role{Doc: map[string]any{
		"skills": map[string]any{
			// 快意剑法 wxclassify="jian,qinggong"; 一刀流 "jian,dao".
			"kuaihuojianfa": map[string]any{"exp": 500000},
			"yidaoliu":      map[string]any{"exp": 500000},
			// 基本功与自创不计入总数；知识/门派不计入指定武学分组。
			"jibenquanjiao":         map[string]any{"exp": 500000},
			"42_selfCreatedSkill_7": map[string]any{"exp": 500000},
			"baiyunxinfa":           map[string]any{"exp": 500000},
			"dushushizi":            map[string]any{"exp": 500000},
		},
	}}
	// 兵器 firstType=2, 300 级, 需要 1 门；第二条件组按第二类型 202(剑法)。
	level := Level{Level: 1, NeedTotal: 4, NeedSkills: [][4]int{{1, 2, 300, 1}, {2, 202, 300, 1}}}
	if missing := env.service.advanceMissing(role, level); missing != "" {
		t.Fatalf("advanceMissing() = %q, want satisfied (jian,dao split tokens)", missing)
	}
	// 总数 4 = 2 门有效 + 门派 + 知识；基本功/自创被排除。
	tooMany := Level{Level: 1, NeedTotal: 5, NeedSkills: nil}
	if missing := env.service.advanceMissing(role, tooMany); !strings.Contains(missing, "还需收集 1 门武学") {
		t.Fatalf("total exclusion message = %q, want 还需收集 1 门武学", missing)
	}
	// 只有自创/基本功时总数不足。
	onlyBase := &roledata.Role{Doc: map[string]any{"skills": map[string]any{
		"jibenquanjiao":         map[string]any{"exp": 500000},
		"42_selfCreatedSkill_1": map[string]any{"exp": 500000},
	}}}
	if missing := env.service.advanceMissing(onlyBase, Level{NeedTotal: 1}); !strings.Contains(missing, "还需收集 1 门武学") {
		t.Fatalf("base/selfcreate counted in total: %q", missing)
	}
	if tokens := skillClassTokens("jian#dao,qinggong"); len(tokens) != 3 || tokens[1] != "dao" {
		t.Fatalf("skillClassTokens = %v, want [jian dao qinggong]", tokens)
	}
}
