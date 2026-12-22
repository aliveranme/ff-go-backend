package mapshop

import (
	"net/http"
	"testing"
	"time"
)

func TestLandGiftPurchaseAndLimits(t *testing.T) {
	env := newTestEnv(t, nil, 100)

	first := mustData(t, env.call(t, http.MethodPost, "/api/v5/add_land_gift", map[string]any{
		"gifTypt": 2, "objId": "1",
	}))
	if got := intAt(first, "zcd"); got != 50 {
		t.Fatalf("zcd = %d, want 50", got)
	}
	if got := env.yuanbao(t); got != 50 {
		t.Fatalf("yuanbao = %d, want 50 after the 50-yuanbao gift", got)
	}

	repeat := env.call(t, http.MethodPost, "/api/v5/add_land_gift", map[string]any{
		"gifTypt": 2, "objId": "1",
	})
	code, message := mustFail(t, repeat)
	if code != 1 || message != "今天您已添置了礼品" {
		t.Fatalf("repeat = %d %q, want 1/今天您已添置了礼品", code, message)
	}
	if got := intAt(repeat, "num"); got != 5 {
		t.Fatalf("repeat.num = %d, want 5", got)
	}

	insufficient := newTestEnv(t, nil, 0)
	if code, _ := mustFail(t, insufficient.call(t, http.MethodPost, "/api/v5/add_land_gift", map[string]any{
		"gifTypt": 2,
	})); code != 1 {
		t.Fatalf("insufficient errcode = %d, want 1", code)
	}

	exhaustedDoc := defaultRoleDoc()
	exhaustedDoc[stateKey] = `{"land":{"gift_total":7}}`
	exhausted := newTestEnv(t, exhaustedDoc, 100)
	exhausted.now = time.Date(2022, 2, 11, 12, 0, 0, 0, time.Local)
	if code, message := mustFail(t, exhausted.call(t, http.MethodPost, "/api/v5/add_land_gift", map[string]any{
		"gifTypt": 1,
	})); code != 1 || message != "添置礼品次数已达上限" {
		t.Fatalf("total limit = %d %q", code, message)
	}

	// The official total key expired at 2022-02-11 23:59:59. The daily key is
	// independent and still rejects a second gift on the same day.
	expiredDoc := defaultRoleDoc()
	expiredDoc[stateKey] = `{"land":{"gift_total":7}}`
	expired := newTestEnv(t, expiredDoc, 100)
	mustData(t, expired.call(t, http.MethodPost, "/api/v5/add_land_gift", map[string]any{"gifTypt": 1}))
	if code, message := mustFail(t, expired.call(t, http.MethodPost, "/api/v5/add_land_gift", map[string]any{"gifTypt": 1})); code != 1 || message != "今天您已添置了礼品" {
		t.Fatalf("expired total must retain daily limit = %d %q", code, message)
	}
}

func TestLandGiftTotalExpirationBoundary(t *testing.T) {
	location := time.Local
	for _, testCase := range []struct {
		name string
		now  time.Time
		want bool
	}{
		{name: "before", now: time.Date(2022, 2, 11, 23, 59, 58, 0, location), want: false},
		{name: "at expiry", now: time.Date(2022, 2, 11, 23, 59, 59, 0, location), want: true},
		{name: "after", now: time.Date(2022, 2, 12, 0, 0, 0, 0, location), want: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := landGiftTotalExpired(testCase.now); got != testCase.want {
				t.Fatalf("landGiftTotalExpired(%s) = %v, want %v", testCase.now, got, testCase.want)
			}
		})
	}
}

func TestEquinoxTimesCostAndRepeat(t *testing.T) {
	env := newTestEnv(t, nil, 1000)

	info := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_equinox_times", map[string]any{
		"type": "sailongzhou",
	}))
	if got := intAt(info, "num"); got != 1 {
		t.Fatalf("num = %d, want 1", got)
	}
	if got := intAt(info, "remove"); got != 100 {
		t.Fatalf("remove = %d, want 100", got)
	}

	paid := mustData(t, env.call(t, http.MethodPost, "/api/v5/remove_equinox_point", map[string]any{
		"type": "sailongzhou",
	}))
	if got := intAt(paid, "remove"); got != 100 {
		t.Fatalf("paid remove = %d, want 100", got)
	}
	if got := env.yuanbao(t); got != 900 {
		t.Fatalf("yuanbao = %d, want 900", got)
	}
	state, err := loadState(env.role(t))
	if err != nil {
		t.Fatalf("loading mapshop state: %v", err)
	}
	if state.Boat.PlayDays != 0 {
		t.Fatalf("paid attempt PlayDays = %d, want score upload to own this counter", state.Boat.PlayDays)
	}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/get_equinox_times", map[string]any{
		"type": "sailongzhou",
	})); code != 1 {
		t.Fatalf("second paid attempt errcode = %d, want 1", code)
	}

	poor := newTestEnv(t, nil, 50)
	if code, _ := mustFail(t, poor.call(t, http.MethodPost, "/api/v5/remove_equinox_point", map[string]any{
		"type": "sailongzhou",
	})); code != 1 {
		t.Fatalf("insufficient errcode = %d, want 1", code)
	}
	if got := poor.yuanbao(t); got != 50 {
		t.Fatalf("yuanbao = %d after a rejected run, want 50", got)
	}
}

func TestCheckCanPlayBoatSevenDayCap(t *testing.T) {
	env := newTestEnv(t, nil, 0)
	mustData(t, env.call(t, http.MethodGet, "/api/v5/check_can_play_boat", nil))

	cappedDoc := defaultRoleDoc()
	cappedDoc[stateKey] = `{"boat":{"play_days":7,"last_play_day":"2026-12-21"}}`
	capped := newTestEnv(t, cappedDoc, 0)
	if code, message := mustFail(t, capped.call(t, http.MethodGet, "/api/v5/check_can_play_boat", nil)); code != 1 || message != "你已经参加了7天，不能再玩了" {
		t.Fatalf("cap = %d %q", code, message)
	}

	todayDoc := defaultRoleDoc()
	todayDoc[stateKey] = `{"boat":{"play_days":7,"last_play_day":"2026-12-22"}}`
	today := newTestEnv(t, todayDoc, 0)
	mustData(t, today.call(t, http.MethodGet, "/api/v5/check_can_play_boat", nil))
}

func TestRemoveConfigPointPriceTable(t *testing.T) {
	env := newTestEnv(t, nil, 1000)

	first := mustData(t, env.call(t, http.MethodPost, "/api/v5/remove_config_point", map[string]any{
		"com_config": "JingMaiChongZhu", "quantity": 1,
	}))
	if got := intAt(first, "remove"); got != 0 {
		t.Fatalf("first remove = %d, want 0", got)
	}
	second := mustData(t, env.call(t, http.MethodPost, "/api/v5/remove_config_point", map[string]any{
		"com_config": "JingMaiChongZhu", "quantity": 1,
	}))
	if got := intAt(second, "remove"); got != 500 {
		t.Fatalf("second remove = %d, want 500", got)
	}
	if got := env.yuanbao(t); got != 500 {
		t.Fatalf("yuanbao = %d, want 500", got)
	}

	lantern := mustData(t, env.call(t, http.MethodPost, "/api/v5/remove_config_point", map[string]any{
		"com_config": "LadderLantern", "quantity": 3,
	}))
	if got := intAt(lantern, "remove"); got != 30 {
		t.Fatalf("lantern remove = %d, want 30", got)
	}
	if got := intAt(lantern, "num"); got != 3 {
		t.Fatalf("lantern num = %d, want 3", got)
	}
}

func TestRefreshFubenFreeThenPaidAndLimit(t *testing.T) {
	env := newTestEnv(t, nil, 100)

	first := mustData(t, env.call(t, http.MethodPost, "/api/v5/refresh_fuben_by_yuanbao", map[string]any{
		"map_list": []any{"fb41", "fb41"},
	}))
	if got := intAt(first, "remove_yuanbao"); got != 0 {
		t.Fatalf("first reset cost = %d, want 0", got)
	}
	for i := 1; i < 5; i++ {
		data := mustData(t, env.call(t, http.MethodPost, "/api/v5/refresh_fuben_by_yuanbao", map[string]any{
			"map_list": []any{"fb41"},
		}))
		if got := intAt(data, "remove_yuanbao"); got != 10 {
			t.Fatalf("reset %d cost = %d, want 10", i, got)
		}
	}
	if got := env.yuanbao(t); got != 60 {
		t.Fatalf("yuanbao = %d, want 60", got)
	}
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/refresh_fuben_by_yuanbao", map[string]any{
		"map_list": []any{"fb41"},
	})); code != 1 || message != "今日的重置副本机会已用完！" {
		t.Fatalf("sixth reset = %d %q", code, message)
	}

	poor := newTestEnv(t, nil, 5)
	mustData(t, poor.call(t, http.MethodPost, "/api/v5/refresh_fuben_by_yuanbao", map[string]any{
		"map_list": []any{"fb42"},
	}))
	if code, message := mustFail(t, poor.call(t, http.MethodPost, "/api/v5/refresh_fuben_by_yuanbao", map[string]any{
		"map_list": []any{"fb42"},
	})); code != 1 || message != "元宝不足！" {
		t.Fatalf("insufficient = %d %q, want official message", code, message)
	}
}

func TestExamUploadAndBoard(t *testing.T) {
	env := newTestEnv(t, nil, 0)
	env.now = time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local) // Wednesday

	uploaded := mustData(t, env.call(t, http.MethodPost, "/api/v5/upload_exam_point", map[string]any{
		"type": 1, "point": 80, "rightCount": 12, "time": 90, "skillExp": 5, "cheat": 0,
	}))
	if got := intAt(uploaded, "point"); got != 80 {
		t.Fatalf("uploaded point = %d, want 80", got)
	}

	env.now = time.Date(2026, 12, 26, 10, 0, 0, 0, time.Local) // Saturday, board open
	// Without the official ExamReward ranking job there is no flag yet, so the
	// 殿试 gate follows the official _canExam answer.
	if code, _ := mustFail(t, env.call(t, http.MethodGet, "/api/v5/check_whether_exam/2", nil)); code != 4 {
		t.Fatalf("dian gate errcode = %d, want 4 before ranking", code)
	}
	board := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_exam_point/1", nil))
	if got := intAt(board, "point"); got != 80 {
		t.Fatalf("board point = %d, want 80", got)
	}
	if got := intAt(board, "rightCount"); got != 12 {
		t.Fatalf("board rightCount = %d, want 12", got)
	}
	if value, exists := board["flag"]; !exists || value != nil {
		t.Fatalf("board flag = %#v, want explicit null before ranking", value)
	}
	if value, exists := board["rank"]; !exists || value != nil {
		t.Fatalf("board rank = %#v, want explicit null before ranking", value)
	}

	rankedDoc := defaultRoleDoc()
	rankedDoc[stateKey] = `{"exam":{"records":{"1":{"week":"2026-12-21","point":80,"right_count":12,"flag":1}}}}`
	ranked := newTestEnv(t, rankedDoc, 0)
	ranked.now = env.now
	eligible := mustData(t, ranked.call(t, http.MethodGet, "/api/v5/check_whether_exam/2", nil))
	if got := intAt(eligible, "id"); got != examPaperID {
		t.Fatalf("dian paper = %d, want %d", got, examPaperID)
	}

	// Saturday is not a 省试 exam day.
	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/upload_exam_point", map[string]any{
		"type": 1, "point": 80, "rightCount": 12, "time": 90, "skillExp": 5, "cheat": 0,
	})); code != 4 {
		t.Fatalf("out-of-window upload errcode = %d, want 4", code)
	}
}

func TestExamCheatOnlyOneZeroesPoint(t *testing.T) {
	env := newTestEnv(t, nil, 0)
	env.now = time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local) // Wednesday
	for _, testCase := range []struct {
		cheat int64
		want  int64
	}{
		{cheat: 2, want: 80}, // ShengExam checks == 1, not merely non-zero.
		{cheat: 1, want: 0},
	} {
		data := mustData(t, env.call(t, http.MethodPost, "/api/v5/upload_exam_point", map[string]any{
			"type": 1, "point": 80, "rightCount": 12, "time": 90, "skillExp": 5, "cheat": testCase.cheat,
		}))
		if got := intAt(data, "point"); got != testCase.want {
			t.Fatalf("cheat=%d point = %d, want %d", testCase.cheat, got, testCase.want)
		}
	}
}

func TestDianBoardUsesOfficialFields(t *testing.T) {
	doc := defaultRoleDoc()
	doc[stateKey] = `{"exam":{"records":{"2":{"week":"2026-12-21","point":90,"right_count":0,"time":80,"cheat":0,"flag":1,"rank":1}}}}`
	env := newTestEnv(t, doc, 0)
	env.now = time.Date(2026, 12, 28, 10, 0, 0, 0, time.Local) // Monday, board open
	board := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_exam_point/2", nil))
	if got := intAt(board, "rightCount"); got != 0 {
		t.Fatalf("rightCount = %d, want official selected zero", got)
	}
	if _, exists := board["guanzhi"]; exists {
		t.Fatal("guanzhi is a Python extension, not BaseExamModel::getExamPoint output")
	}
	if _, exists := board["msg"]; exists {
		t.Fatal("msg is not selected by BaseExamModel::getExamPoint")
	}
}

func TestDreamSkillsArray(t *testing.T) {
	doc := defaultRoleDoc()
	doc[stateKey] = `{"dream":{"skills":["skillA","skillB"]}}`
	env := newTestEnv(t, doc, 0)

	rows := mustArray(t, env.call(t, http.MethodGet, "/api/v5/get_dream_reward_skill", nil))
	if len(rows) != 2 || rows[0] != "skillA" || rows[1] != "skillB" {
		t.Fatalf("dream skills = %v, want [skillA skillB]", rows)
	}
}

func TestSeventhRewardUsesOfficialTableAndClaimsOnce(t *testing.T) {
	doc := defaultRoleDoc()
	wishes := make([]any, 0, 7)
	for i := 1; i <= 7; i++ {
		wishes = append(wishes, map[string]any{
			"wish_type": "shimenxingwang", "value": 15, "total_wish": i,
		})
	}
	doc[socialKey] = map[string]any{"wishes": wishes}
	env := newTestEnv(t, doc, 0)

	preview := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_seventh_reward/1", nil))
	currency, ok := preview["currency"].(map[string]any)
	if !ok {
		t.Fatalf("preview.currency is %T, want object", preview["currency"])
	}
	if got := intAt(currency, "gongxiandian"); got != 10000 {
		t.Fatalf("preview gongxiandian = %d, want 10000", got)
	}

	claim := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_seventh_reward/2", nil))
	if first, _ := claim["first"].(bool); !first {
		t.Fatalf("claim.first = %v, want true", claim["first"])
	}
	if got := env.role(t).Currency("gongxiandian"); got != 10000 {
		t.Fatalf("gongxiandian = %d, want 10000", got)
	}
	again := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_seventh_reward/2", nil))
	if first, _ := again["first"].(bool); first {
		t.Fatalf("repeat claim.first = true, want false")
	}
	if got := env.role(t).Currency("gongxiandian"); got != 10000 {
		t.Fatalf("gongxiandian = %d after repeat, want 10000", got)
	}

	empty := newTestEnv(t, nil, 0)
	if code, _ := mustFail(t, empty.call(t, http.MethodGet, "/api/v5/get_seventh_reward/1", nil)); code != 1 {
		t.Fatalf("no-wish errcode = %d, want 1", code)
	}
}

func TestExtensionRoomChargesAndRejectsRepeats(t *testing.T) {
	env := newTestEnv(t, nil, 0)
	body := map[string]any{
		"mid":    "1",
		"point":  800,
		"attr":   []any{map[string]any{"fjId": "r1", "desc": "新房"}},
		"upload": []any{[]any{"a", "left", "b"}},
	}

	data := mustData(t, env.call(t, http.MethodPost, "/api/v5/extension_room", body))
	if got := intAt(data, "remove_point"); got != 800 {
		t.Fatalf("remove_point = %d, want 800", got)
	}
	if got := env.role(t).Currency("yinpiao"); got != 49200 {
		t.Fatalf("yinpiao = %d, want 49200", got)
	}
	if code, message := mustFail(t, env.call(t, http.MethodPost, "/api/v5/extension_room", body)); code != 1 || message != "房间已存在" {
		t.Fatalf("repeat = %d %q", code, message)
	}
	if got := env.role(t).Currency("yinpiao"); got != 49200 {
		t.Fatalf("yinpiao after rejected repeat = %d, want 49200", got)
	}
}

func TestUpdateDailyPointCaps(t *testing.T) {
	env := newTestEnv(t, nil, 0)

	if code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/update_daily_point/0", map[string]any{
		"point": 241,
	})); code != 1 {
		t.Fatalf("kite over cap errcode = %d, want 1", code)
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/update_daily_point/0", map[string]any{
		"point": 200,
	}))
	for range 10 {
		mustData(t, env.call(t, http.MethodPost, "/api/v5/update_daily_point/1", map[string]any{
			"point": 10,
		}))
	}
	limit := env.call(t, http.MethodPost, "/api/v5/update_daily_point/1", map[string]any{
		"point": 10,
	})
	if code := intAt(limit, "errcode"); code != 0 {
		t.Fatalf("limit errcode = %d, want official success", code)
	}
	if got, _ := limit["msg"].(string); got != "已达今日答题上限" {
		t.Fatalf("top-level limit msg = %q, response = %v", got, limit)
	}
	if data, ok := limit["data"].(map[string]any); ok {
		if _, exists := data["msg"]; exists {
			t.Fatalf("limit msg must not be nested in data: %v", limit)
		}
	}
}

func TestUpdateDailyPointMonthlyCardLimit(t *testing.T) {
	doc := defaultRoleDoc()
	doc["_shop"] = map[string]any{"privilege": map[string]any{
		"yueka_expired_time": time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local).Unix(),
	}}
	env := newTestEnv(t, doc, 0)
	for range 12 {
		mustData(t, env.call(t, http.MethodPost, "/api/v5/update_daily_point/1", map[string]any{"point": 10}))
	}
	limit := env.call(t, http.MethodPost, "/api/v5/update_daily_point/1", map[string]any{"point": 10})
	if got, _ := limit["msg"].(string); got != "已达今日答题上限" {
		t.Fatalf("month-card 13th upload = %v, want top-level cap message", limit)
	}
}

func TestOfficialPatterns(t *testing.T) {
	if got, want := len((&Module{}).OfficialPatterns()), 14; got != want {
		t.Fatalf("OfficialPatterns() = %d routes, want %d", got, want)
	}
}
