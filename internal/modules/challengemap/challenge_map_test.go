package challengemap

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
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
	if got := number(finish["anecdote"]); got != 90 {
		t.Fatalf("anecdote after finish(1) = %d, want 90 (attempt strain refunded)", got)
	}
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
	if got := number(award["anecdote"]); got != 90 {
		t.Fatalf("anecdote after award = %d, want 90 (finish refunds the charged strain)", got)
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
	for _, entry := range award["award_list"].([]any) {
		if item, ok := entry.(map[string]any); ok && item["id"] == "dmartial" {
			t.Fatalf("quick clear must only grant the basic first resource, got %#v", item)
		}
	}
	// 匆匆了事不增加通关次数。
	if got := env.state().Finished["tzfb0101"]; got != 1 {
		t.Fatalf("Finished after quick clear = %d, want 1 (normal clear only)", got)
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

// 旧账同一天 max_number=5 时也要抬到 90 并补满余额（G4-124）。
func TestAnecdoteOldCapSameDay(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(5, 5, env.now.Add(-5*time.Hour).Format("20060102"))
	data := dataOf(t, env.call(http.MethodGet, "/api/v5/get_user_anecdote", nil))
	if got := number(data["number"]); got != 90 {
		t.Fatalf("number = %d, want 90", got)
	}
	if got := number(data["max_number"]); got != 90 {
		t.Fatalf("max_number = %d, want 90", got)
	}
}

// enter 前先校验轶闻门槛，不足时直接拒绝且不写进行中副本。
func TestEnterPrechecksAnecdote(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(5, 90, "")
	failOf(t, env.enter("tzfb0101"), "轶闻值不足（需要 15，当前 5）")
	if st := env.state(); st.CurrentMap != "" {
		t.Fatalf("CurrentMap = %q, want empty", st.CurrentMap)
	}
}

// 奇闻札记(challengelv*)入场不扣轶闻值，也不产生可返还的扣点凭据。
func TestNotebookBypassNoStrain(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(0, 90, "")
	// tzfb0104 的 ExpendItem 含 {tzn01003,1} 与 {challengelv4,1}。
	dataOf(t, env.enter("tzfb0104"))
	confirm := dataOf(t, env.confirm("tzfb0104", []any{
		map[string]any{"id": "challengelv4", "num": 1},
	}))
	if got := number(confirm["anecdote"]); got != 0 {
		t.Fatalf("anecdote after notebook entry = %d, want 0", got)
	}
	if st := env.state(); st.Attempt.Charged {
		t.Fatalf("attempt = %#v, want charged=false for notebook entry", st.Attempt)
	}
	finish := dataOf(t, env.finish("tzfb0104", 1))
	if got := number(finish["anecdote"]); got != 0 {
		t.Fatalf("finish(1) must not refund uncharged strain, got %d", got)
	}
	dataOf(t, env.award("tzfb0104", 1, 1, nil))
}

// finish(1) 兑换本次真实扣掉的轶闻值；札记免扣不返还。
func TestFinishRefundsChargedStrain(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(30, 90, "")
	dataOf(t, env.confirm("tzfb0101", nil)) // 扣 15 → 15
	if got := env.state().Attempt.Strain; got != 15 {
		t.Fatalf("attempt strain = %d, want 15", got)
	}
	dataOf(t, env.finish("tzfb0101", 1))
	if got, _ := env.anecdote(); got != 30 {
		t.Fatalf("anecdote after finish(1) = %d, want 30", got)
	}
	if st := env.state(); st.Attempt.MapID != "" || st.Attempt.Charged {
		t.Fatalf("attempt after finish = %#v, want cleared", st.Attempt)
	}
	dataOf(t, env.award("tzfb0101", 1, 1, nil))
}

type stubMailer struct {
	fail    bool
	title   string
	content string
	items   []mailbox.SystemItem
}

func (m *stubMailer) Deliver(_ context.Context, _ string, _ int64, title, contents string, items []mailbox.SystemItem) (int64, error) {
	m.title, m.content, m.items = title, contents, items
	if m.fail {
		return 0, errors.New("mail down")
	}
	return 1, nil
}

// grant type=2 背包满时真实投递本地物品邮件；投递失败回滚已认领的 pending。
func TestAwardEmailDeliversLocalItems(t *testing.T) {
	env := newTestEnv(t)
	env.seedAnecdote(90, 90, "")
	dataOf(t, env.confirm("tzfb0101", nil))
	dataOf(t, env.finish("tzfb0101", 1))

	mailer := &stubMailer{fail: true}
	env.module.service.mailer = mailer
	list := []any{map[string]any{"type": 1, "id": "400039", "num": 2}}
	failOf(t, env.award("tzfb0101", 1, 2, list), "邮件发送失败，请先整理背包")
	if st := env.state(); st.Pending.MapID != "tzfb0101" {
		t.Fatalf("pending was cleared on mail failure: %#v", st)
	}
	if got := env.role().Currency("amartial"); got != 0 {
		t.Fatalf("amartial = %d, want 0 after rolled-back award", got)
	}

	mailer.fail = false
	award := dataOf(t, env.award("tzfb0101", 1, 2, list))
	if got := number(award["isEmail"]); got != 1 {
		t.Fatalf("isEmail = %d, want 1", got)
	}
	if mailer.title != "挑战副本奖励" || len(mailer.items) != 1 || mailer.items[0].ID != "400039" || mailer.items[0].Num != 2 {
		t.Fatalf("mail = title=%q items=%#v", mailer.title, mailer.items)
	}
	if st := env.state(); st.Pending.MapID != "" || st.Finished["tzfb0101"] != 1 {
		t.Fatalf("state after mailed award = %#v", st)
	}
	if got := env.role().Currency("amartial"); got != 45 {
		t.Fatalf("amartial = %d, want 45", got)
	}
}
