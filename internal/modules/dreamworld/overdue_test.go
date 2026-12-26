package dreamworld

import (
	"net/http"
	"testing"
	"time"
)

func TestOverdueDreamSettlement(t *testing.T) {
	env := newTestEnv(t)
	env.seedCurrency("dreamCoins", 100)
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	// 真实客户端逐层上报: floortimes=2 才能通过 CheckFloorRole(2)。
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": dreamAttr(2, 10),
	}))
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_event_record", map[string]any{
		"params": []any{map[string]any{
			"type": "unlockTalent", "id": 120, "count": 1, "currency": "dreamCoins", "cost": 10,
		}},
	}))

	env.now = env.now.Add(73 * time.Hour)
	settled := dataOf(t, env.call(http.MethodPost, "/api/v5/settle_overdue_dream",
		[]any{map[string]any{"lv": 10, "qiMax": 100, "neiliMax": 50}}))
	reward := objectAt(t, settled, "reward")
	wantExp := env.module.service.content.FloorExp(false, 2, 0)
	if got := intAt(t, objectAt(t, reward, "loc_attrTab"), "1"); got != wantExp {
		t.Fatalf("overdue dream exp = %d, want %d", got, wantExp)
	}
	if rows, ok := settled["eventsInfo"].([]any); !ok || len(rows) != 0 {
		t.Fatalf("overdue eventsInfo = %#v, want []", settled["eventsInfo"])
	}
	// 官方过期结算取消待结算事件, 不收梦境币。
	if got := env.currency("dreamCoins"); got != 100 {
		t.Fatalf("dreamCoins after overdue settlement = %d, want 100", got)
	}
	st := env.state()
	if len(st.Dream.Attr) != 0 || len(st.Pending) != 0 {
		t.Fatalf("overdue state not cleared: attr=%d pending=%d", len(st.Dream.Attr), len(st.Pending))
	}
	if st.WakingPoint != 2 || env.docInt("wakingPoint") != 2 {
		t.Fatalf("wakingPoint = %d/%d, want 2", st.WakingPoint, env.docInt("wakingPoint"))
	}
	// PHP is_array 同时接受关联对象与数组; 对象体同样进入业务校验。
	failOf(t, env.call(http.MethodPost, "/api/v5/settle_overdue_dream",
		map[string]any{"lv": 10}), 2, "没有未结算的过期梦境")
	failOf(t, env.call(http.MethodPost, "/api/v5/settle_overdue_dream", []any{}), 1, "玩家存档不存在")
	failOf(t, env.call(http.MethodPost, "/api/v5/settle_overdue_dream", nil), 1, "玩家存档不存在")
}

func TestOverdueFondDreamAndResume(t *testing.T) {
	env := newTestEnv(t)
	attr := func(floor int64) map[string]any {
		out := dreamAttr(floor, 10)
		out["chessType"] = 1
		return out
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_fond_dream_role", map[string]any{
		"roleAttr": attr(1),
	}))
	resumed := dataOf(t, env.call(http.MethodGet, "/api/v5/get_fond_dream_role", nil))
	if got := intAt(t, objectAt(t, resumed, "dreamWorld"), "cFloor"); got != 1 {
		t.Fatalf("resumed fond cFloor = %d, want 1", got)
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dream_floor_complete", map[string]any{
		"roleAttr": attr(1),
	}))

	env.now = env.now.AddDate(0, 0, 7)
	settled := dataOf(t, env.call(http.MethodPost, "/api/v5/settle_overdue_fond_dream",
		[]any{map[string]any{"lv": 10, "qiMax": 100, "neiliMax": 50}}))
	reward := objectAt(t, settled, "reward")
	wantExp := env.module.service.content.FloorExp(true, 1, 1)
	if got := intAt(t, objectAt(t, reward, "loc_attrTab"), "1"); got != wantExp {
		t.Fatalf("overdue fond exp = %d, want %d", got, wantExp)
	}
	if got := env.state().Fond.Status; got != 1 {
		t.Fatalf("overdue fond status = %d, want 1", got)
	}
	failOf(t, env.call(http.MethodPost, "/api/v5/settle_overdue_fond_dream",
		[]any{map[string]any{"lv": 10}}), 2, "没有未结算的过期梦境")

	// 官方层数: type 1 = 5 层, type 2 = 8 层 (settleOverdueFondDream 注释)。
	if got := env.module.service.content.FinalFloor(1); got != 5 {
		t.Fatalf("FinalFloor(1) = %d, want 5", got)
	}
	if got := env.module.service.content.FinalFloor(2); got != 8 {
		t.Fatalf("FinalFloor(2) = %d, want 8", got)
	}

	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_fond_dream_role", map[string]any{"roleAttr": attr(1)}))
	for floor := int64(1); floor <= 5; floor++ {
		dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dream_floor_complete", map[string]any{"roleAttr": attr(floor)}))
		env.now = env.now.Add(time.Second)
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dreamworld_complete", map[string]any{
		"roleAttr": attr(5), "rewardParams": rewardParams(5),
	}))
	if got := env.state().Fond.Status; got != 4 {
		t.Fatalf("fond final status = %d, want 4", got)
	}
	failOf(t, env.call(http.MethodGet, "/api/v5/get_fond_dream_role", nil),
		3, "你近日才观摩过一局棋，先回去消化一下吧。")
}

func TestFondCheatDoesNotDowngradeCompletedWeek(t *testing.T) {
	env := newTestEnv(t)
	attr := func(floor int64) map[string]any {
		out := dreamAttr(floor, 10)
		out["chessType"] = 1
		return out
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_fond_dream_role", map[string]any{"roleAttr": attr(1)}))
	for floor := int64(1); floor <= 5; floor++ {
		dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dream_floor_complete", map[string]any{"roleAttr": attr(floor)}))
		env.now = env.now.Add(time.Second)
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dreamworld_complete", map[string]any{
		"roleAttr": attr(5), "rewardParams": rewardParams(5),
	}))
	if got := env.state().Fond.Status; got != 4 {
		t.Fatalf("fond status = %d, want 4", got)
	}
	// 已通关后再提交一个未授权楼层的不同签名请求: 官方 CheckFloorRole 只更新
	// status=0 的行, status=4 不能被降级成 3。
	failOf(t, env.call(http.MethodPost, "/api/v5/fond_dreamworld_complete", map[string]any{
		"roleAttr": attr(1), "rewardParams": rewardParams(1),
	}), -2, "梦境角色数据异常，如有疑问，请联系客服。")
	if got := env.state().Fond.Status; got != 4 {
		t.Fatalf("completed fond status downgraded to %d", got)
	}
	failOf(t, env.call(http.MethodGet, "/api/v5/get_fond_dream_role", nil),
		3, "你近日才观摩过一局棋，先回去消化一下吧。")
}

func TestSettlementReplayScopedToRun(t *testing.T) {
	env := newTestEnv(t)
	body := map[string]any{"roleAttr": dreamAttr(1, 10), "rewardParams": rewardParams(10)}
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{"roleAttr": dreamAttr(1, 10)}))
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{"roleAttr": dreamAttr(1, 10)}))
	dataOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", body))
	if got := env.module.service.content.MaxFloor(false, 0); got != 40 {
		t.Fatalf("dream max floor = %d, want 40", got)
	}

	// 第二局使用同样的 roleAttr/rewardParams; 旧签名回放会把本局留在 active 状态。
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{"roleAttr": dreamAttr(1, 10)}))
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{"roleAttr": dreamAttr(1, 10)}))
	fresh := dataOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", body))
	reward := objectAt(t, fresh, "reward")
	if got := intAt(t, objectAt(t, reward, "loc_attrTab"), "1"); got != env.module.service.content.FloorExp(false, 1, 0) {
		t.Fatalf("run-2 reward exp = %d", got)
	}
	if st := env.state(); len(st.Dream.Attr) != 0 {
		t.Fatalf("run-2 settlement replay left active dream: %d", len(st.Dream.Attr))
	}
}

func TestEventCostOverflowRejected(t *testing.T) {
	env := newTestEnv(t)
	env.seedCurrency("dreamCoins", 1000)
	huge := int64(9_000_000_000_000_000_000)
	failOf(t, env.call(http.MethodPost, "/api/v5/upload_event_record", map[string]any{
		"params": []any{
			map[string]any{"type": "unlockTalent", "id": 120, "count": 1, "currency": "dreamCoins", "cost": huge},
			map[string]any{"type": "unlockTalent", "id": 121, "count": 1, "currency": "dreamCoins", "cost": huge},
		},
	}), 1, "梦境币不足")
	failOf(t, env.call(http.MethodPost, "/api/v5/upload_event_record", map[string]any{
		"params": []any{
			map[string]any{"type": "unlockTalent", "id": 120, "count": 1, "currency": "dreamCoins", "cost": "1e19"},
		},
	}), 1, "梦境币不足")
	if got := len(env.state().Pending); got != 0 {
		t.Fatalf("pending events after overflow rejection = %d, want 0", got)
	}
}

func TestDreamRewardRejectsUnknownCurrencies(t *testing.T) {
	env := newTestEnv(t)
	response := env.call(http.MethodPost, "/api/v5/dream_world_reward", map[string]any{
		"attrs":  map[string]any{"dreamCoins": 5, "wakingPoint": 999, "yuanbao": 100000},
		"skills": map[string]any{"skillA": 1},
	})
	if code := codeOf(t, response); code != 0 {
		t.Fatalf("dream_world_reward errcode = %d (%v)", code, response["errmsg"])
	}
	rewardData := objectAt(t, response, "reward_data")
	if _, exists := rewardData["wakingPoint"]; exists {
		t.Fatalf("unknown attr granted: %v", rewardData)
	}
	if _, exists := rewardData["yuanbao"]; exists {
		t.Fatalf("yuanbao granted via role doc: %v", rewardData)
	}
	st := env.state()
	if got := env.currency("dreamCoins"); got != 5 {
		t.Fatalf("dreamCoins = %d, want 5", got)
	}
	role := env.role()
	if role.Int("wakingPoint") != 0 {
		t.Fatalf("wakingPoint was overwritten: %d", role.Int("wakingPoint"))
	}
	if role.Int("yuanbao") != 0 {
		t.Fatalf("yuanbao written into role doc: %d", role.Int("yuanbao"))
	}
	if got := st.SkillRewards["skillA"]; got != 1 {
		t.Fatalf("skill reward count = %d, want 1", got)
	}
}
