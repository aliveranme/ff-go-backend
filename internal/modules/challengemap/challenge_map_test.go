package challengemap

import (
	"net/http"
	"testing"
	"time"
)

func TestAnecdote(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(30, 90, "")
	data := dataOf(t, env.call(http.MethodGet, "/api/v5/get_user_anecdote", nil))
	if got := number(data["number"]); got != 30 {
		t.Fatalf("number = %d, want 30", got)
	}
	if got := number(data["max_number"]); got != 90 {
		t.Fatalf("max_number = %d, want 90", got)
	}
}

// 旧上限 5 / 旧游戏日的角色档在读取时抬到 90 并补满。
func TestAnecdoteDailyRefill(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(5, 5, "20000101")
	data := dataOf(t, env.call(http.MethodGet, "/api/v5/get_user_anecdote", nil))
	if got := number(data["number"]); got != 90 {
		t.Fatalf("number = %d, want 90", got)
	}
	if got := number(data["max_number"]); got != 90 {
		t.Fatalf("max_number = %d, want 90", got)
	}
	if current, _ := env.anecdote(); current != 90 {
		t.Fatalf("persisted anecdote = %d, want 90", current)
	}
}

func TestEnterInfo(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	data := dataOf(t, env.enter("tzfb0101"))
	if got := data["map_id"]; got != "tzfb0101" {
		t.Fatalf("map_id = %v", got)
	}
	if got := number(data["level"]); got != 600 {
		t.Fatalf("level = %d, want 600", got)
	}
	if got := number(data["anecdote_num"]); got != 15 {
		t.Fatalf("anecdote_num = %d, want 15", got)
	}
	if got := number(data["anecdote"]); got != 90 {
		t.Fatalf("anecdote = %d, want 90", got)
	}
	if _, ok := data["consume_map"].(map[string]any); !ok {
		t.Fatalf("consume_map = %#v", data["consume_map"])
	}
	if _, ok := data["sign"].(map[string]any); !ok {
		t.Fatalf("sign = %#v", data["sign"])
	}
}

func TestEnterFestivalExpired(t *testing.T) {
	env := newTestEnv(t)
	failOf(t, env.enter("hdfb101"), "该调查时间已经结束，无法进行调查")
}

func TestEnterUnknownMap(t *testing.T) {
	env := newTestEnv(t)
	failOf(t, env.enter("nope"), "配置参数错误")
}

func TestConfirmInsufficientAnecdote(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(5, 90, "")
	failOf(t, env.confirm("tzfb0101", nil), "当前所需消耗轶闻不足15，无法开始")
	if current, _ := env.anecdote(); current != 5 {
		t.Fatalf("anecdote = %d, want 5", current)
	}
	if st := env.state(); st.CurrentMap != "" {
		t.Fatalf("CurrentMap = %q, want empty", st.CurrentMap)
	}
	failOf(t, env.reenter(), "非法请求")
}

func TestLifecycle(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")

	dataOf(t, env.enter("tzfb0101"))
	confirm := dataOf(t, env.confirm("tzfb0101", nil))
	if got := number(confirm["anecdote"]); got != 75 {
		t.Fatalf("anecdote after confirm = %d, want 75", got)
	}
	finish := dataOf(t, env.finish("tzfb0101", 1))
	if got := finish["award_id"]; got != "Challengecelue0101" {
		t.Fatalf("award_id = %v", got)
	}

	// finish 之后、award 之前仍有进行中副本, 不能匆匆了事。
	failOf(t, env.isCustoms("tzfb0101"), "当前还有副本未探索完成，无法匆匆了事")

	award := dataOf(t, env.award("tzfb0101", 1, 1, []any{
		map[string]any{"type": 1, "id": "400039", "num": 1},
	}))
	if got := findAward(t, award, "amartial"); number(got["num"]) != 45 || number(got["type"]) != 3 {
		t.Fatalf("amartial award = %#v", got)
	}
	if got := findAward(t, award, "dmartial"); number(got["num"]) != 2 {
		t.Fatalf("dmartial award = %#v", got)
	}
	if got := findAward(t, award, "400039"); number(got["num"]) != 1 {
		t.Fatalf("client item echo = %#v", got)
	}
	if got := number(award["anecdote"]); got != 75 {
		t.Fatalf("anecdote after award = %d, want 75", got)
	}

	role := env.role()
	if got := role.Currency("amartial"); got != 45 {
		t.Fatalf("amartial = %d, want 45", got)
	}
	if got := role.Currency("dmartial"); got != 2 {
		t.Fatalf("dmartial = %d, want 2", got)
	}
	if st := env.state(); st.CurrentMap != "" || st.Pending.MapID != "" {
		t.Fatalf("state after award = %#v", st)
	}

	dataOf(t, env.isCustoms("tzfb0101"))
	failOf(t, env.reenter(), "非法请求")
}

func TestDuplicateAward(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	dataOf(t, env.confirm("tzfb0101", nil))
	dataOf(t, env.finish("tzfb0101", 1))
	dataOf(t, env.award("tzfb0101", 1, 1, nil))
	failOf(t, env.award("tzfb0101", 1, 1, nil), "非法请求")
	if got := env.role().Currency("amartial"); got != 45 {
		t.Fatalf("amartial after duplicate award = %d, want 45", got)
	}
}

func TestAwardInvalidList(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	dataOf(t, env.confirm("tzfb0101", nil))
	dataOf(t, env.finish("tzfb0101", 1))
	failOf(t, env.award("tzfb0101", 1, 1, []any{
		map[string]any{"type": 9, "id": "x", "num": 1},
	}), "参数错误")
	// 非法请求没有消费 pending, 合法请求仍可领奖。
	dataOf(t, env.award("tzfb0101", 1, 1, nil))
}

func TestConfirmRetry(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	dataOf(t, env.confirm("tzfb0101", nil))
	again := dataOf(t, env.confirm("tzfb0101", nil))
	if got := number(again["anecdote"]); got != 75 {
		t.Fatalf("anecdote after retry = %d, want 75", got)
	}
	if st := env.state(); st.Entered["tzfb0101"] != 1 {
		t.Fatalf("Entered = %v", st.Entered)
	}
}

func TestFinishWithoutEntry(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	failOf(t, env.finish("tzfb0101", 1), "非法请求")
}

func TestFinishQuickClearActiveMap(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	dataOf(t, env.confirm("tzfb0101", nil))
	failOf(t, env.finish("tzfb0101", 2), "当前还有副本未探索完成，无法匆匆了事")
}

func TestQuickClearNotCleared(t *testing.T) {
	env := newTestEnv(t)
	failOf(t, env.finish("tzfb0102", 2), "该难度还没通关，不能匆匆了事")
}

func TestFinishQuickClear(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	dataOf(t, env.confirm("tzfb0101", nil))
	dataOf(t, env.finish("tzfb0101", 1))
	dataOf(t, env.award("tzfb0101", 1, 1, nil))

	env.seedAnecdote(90, 90, "")
	finish := dataOf(t, env.finish("tzfb0101", 2))
	if got := finish["award_id"]; got != "mopupcelue01" {
		t.Fatalf("award_id = %v, want mopupcelue01", got)
	}

	// 匆匆了事在 award 时扣轶闻。
	env.seedAnecdote(5, 90, "")
	failOf(t, env.award("tzfb0101", 2, 1, nil), "当前所需消耗轶闻不足15，无法开始")

	env.seedAnecdote(90, 90, "")
	award := dataOf(t, env.award("tzfb0101", 2, 2, nil))
	if got := number(award["isEmail"]); got != 1 {
		t.Fatalf("isEmail = %d, want 1", got)
	}
	if got := number(award["anecdote"]); got != 75 {
		t.Fatalf("anecdote after quick clear = %d, want 75", got)
	}
	if got := findAward(t, award, "amartial"); number(got["num"]) != 45 {
		t.Fatalf("amartial = %#v", got)
	}
}

func TestAbortEntryRefund(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	dataOf(t, env.confirm("tzfb0101", nil))
	data := dataOf(t, env.abort("tzfb0101"))
	if got := number(data["refund"]); got != 15 {
		t.Fatalf("refund = %d, want 15", got)
	}
	if got := number(data["anecdote"]); got != 90 {
		t.Fatalf("anecdote = %d, want 90", got)
	}
	failOf(t, env.reenter(), "非法请求")

	// 没有扣费凭据时回滚 0, 幂等成功。
	again := dataOf(t, env.abort(""))
	if got := number(again["refund"]); got != 0 {
		t.Fatalf("second refund = %d, want 0", got)
	}
}

func TestReenter(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	dataOf(t, env.confirm("tzfb0101", nil))
	data := dataOf(t, env.reenter())
	challenge, ok := data["challengemap"].(map[string]any)
	if !ok {
		t.Fatalf("challengemap = %#v", data["challengemap"])
	}
	if got := challenge["map_id"]; got != "tzfb0101" {
		t.Fatalf("map_id = %v", got)
	}
	if got := challenge["name"]; got != "天龙诡寺" {
		t.Fatalf("name = %v", got)
	}
	if got := number(challenge["level"]); got != 600 {
		t.Fatalf("level = %d", got)
	}
}

// 每个成功应答都应带 dataVer。
func TestDataVerOnActions(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	first := dataOf(t, env.enter("tzfb0101"))
	second := dataOf(t, env.enter("tzfb0101"))
	if number(first["dataVer"]) == 0 || number(second["dataVer"]) <= number(first["dataVer"]) {
		t.Fatalf("dataVer first=%v second=%v", first["dataVer"], second["dataVer"])
	}
}

// 活动副本在开放窗口内可进入; 通关后当日次数 +1, 再进触发每日上限。
func TestFestivalMapDailyLimit(t *testing.T) {
	env := newTestEnv(t)
	env.now = time.Date(2022, 9, 15, 12, 0, 0, 0, time.Local)
	env.seedAnecdote(90, 90, "")

	enter := dataOf(t, env.enter("hdfb101"))
	if got := number(enter["anecdote_num"]); got != 0 {
		t.Fatalf("anecdote_num = %d, want 0", got)
	}
	dataOf(t, env.confirm("hdfb101", nil))
	dataOf(t, env.finish("hdfb101", 1))
	award := dataOf(t, env.award("hdfb101", 1, 1, nil))
	if got := findAward(t, award, "xiangnang"); number(got["num"]) != 2 {
		t.Fatalf("xiangnang = %#v", got)
	}
	if got := env.role().Currency("xiangnang"); got != 2 {
		t.Fatalf("xiangnang balance = %d, want 2", got)
	}
	failOf(t, env.enter("hdfb101"), "已达到本日最大调查次数，进入失败")
}

func TestUnfinishedStatus(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	empty := dataOf(t, env.call("GET", "/api/v5/challengemap_unfinished", nil))
	if got := number(empty["status"]); got != 0 {
		t.Fatalf("unfinished before enter = %d, want 0", got)
	}
	env.enter("tzfb0101")
	env.confirm("tzfb0101", nil)
	active := dataOf(t, env.call("GET", "/api/v5/challengemap_unfinished", nil))
	if got := number(active["status"]); got != 1 {
		t.Fatalf("unfinished after enter = %d, want 1", got)
	}
}
