package festival

import (
	"encoding/json"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
)

func jhsyRowByID(t *testing.T, rows []any, id string) map[string]any {
	t.Helper()
	for _, raw := range rows {
		row := dataMap(t, raw)
		if row["id"] == id {
			return row
		}
	}
	t.Fatalf("jhsanyou row %q not found in %v", id, rows)
	return nil
}

func TestJHSanyouListInitialShape(t *testing.T) {
	env := newTestEnv(t, nil)

	data := mustData(t, env.call(t, "GET", "/api/v5/get_jhsanyou_list", nil))
	if got := dataInt(t, data, "canVote"); got != 1 {
		t.Fatalf("canVote = %d, want 1", got)
	}
	rows := dataList(t, data, "list")
	if len(rows) != len(jhsyNPCs) {
		t.Fatalf("list rows = %d, want %d", len(rows), len(jhsyNPCs))
	}
	for _, id := range jhsyNPCs {
		row := jhsyRowByID(t, rows, id)
		if got := dataInt(t, row, "rq"); got != 0 {
			t.Fatalf("%s rq = %d, want 0", id, got)
		}
		if got := dataInt(t, row, "tp"); got != 0 {
			t.Fatalf("%s tp = %d, want 0", id, got)
		}
	}
}

func TestJHSanyouVoteAndRepeat(t *testing.T) {
	env := newTestEnv(t, nil)

	vote := mustData(t, env.call(t, "POST", "/api/v5/vote_to_jhsanyou",
		map[string]any{"npcId": "npc48", "itype": 2}))
	if got := dataInt(t, vote, "dataVer"); got <= 0 {
		t.Fatalf("dataVer = %d, want > 0", got)
	}
	if got := dataInt(t, vote, "rq"); got != 1 {
		t.Fatalf("itype=2 rq = %d, want 1", got)
	}
	if got := dataInt(t, vote, "tp"); got != 1 {
		t.Fatalf("first tp = %d, want 1", got)
	}

	// 重复投票继续累计 (官方每次 +1 tp, itype=2 时 rq 固定 +1)。
	repeat := mustData(t, env.call(t, "POST", "/api/v5/vote_to_jhsanyou",
		map[string]any{"npcId": "npc48", "itype": 2}))
	if got := dataInt(t, repeat, "tp"); got != 2 {
		t.Fatalf("repeat tp = %d, want 2", got)
	}
	if got := dataInt(t, repeat, "rq"); got != 2 {
		t.Fatalf("repeat rq = %d, want 2", got)
	}

	random := mustData(t, env.call(t, "POST", "/api/v5/vote_to_jhsanyou",
		map[string]any{"npcId": "npc49", "itype": 1}))
	if got := dataInt(t, random, "rq"); got < 1 || got > 3 {
		t.Fatalf("itype=1 rq = %d, want 1..3", got)
	}

	st := env.state(t)
	if got := st.JHSY.TP.get("npc48"); got != 2 {
		t.Fatalf("state npc48 tp = %d, want 2", got)
	}
	if got := st.JHSY.RQ.get("npc48"); got != 2 {
		t.Fatalf("state npc48 rq = %d, want 2", got)
	}
	if got := st.JHSY.Votes; got != 3 {
		t.Fatalf("state votes = %d, want 3", got)
	}

	list := mustData(t, env.call(t, "GET", "/api/v5/get_jhsanyou_list", nil))
	row := jhsyRowByID(t, dataList(t, list, "list"), "npc48")
	if got := dataInt(t, row, "tp"); got != 2 {
		t.Fatalf("list npc48 tp = %d, want 2", got)
	}
	if got := dataInt(t, row, "rq"); got != 2 {
		t.Fatalf("list npc48 rq = %d, want 2", got)
	}
}

func TestJHSanyouVoteRejectsBadParams(t *testing.T) {
	env := newTestEnv(t, nil)

	mustFail(t, env.call(t, "POST", "/api/v5/vote_to_jhsanyou",
		map[string]any{"npcId": "npc48", "itype": 3}))
	mustFail(t, env.call(t, "POST", "/api/v5/vote_to_jhsanyou",
		map[string]any{"npcId": "npc999", "itype": 1}))
	mustFail(t, env.call(t, "POST", "/api/v5/vote_to_jhsanyou",
		map[string]any{"itype": 1}))
	if got := env.state(t).JHSY.Votes; got != 0 {
		t.Fatalf("votes after rejected calls = %d, want 0", got)
	}
}

func TestJHSanyouDailyLimitAndReset(t *testing.T) {
	env := newTestEnv(t, nil)

	for range jhsyDailyLimit {
		mustData(t, env.call(t, "POST", "/api/v5/vote_to_jhsanyou",
			map[string]any{"npcId": "npc48", "itype": 2}))
	}
	over := env.call(t, "POST", "/api/v5/vote_to_jhsanyou",
		map[string]any{"npcId": "npc48", "itype": 2})
	if got := errcode(over); got != 2 {
		t.Fatalf("over-limit errcode = %d, want 2 (response = %v)", got, over)
	}
	if message, _ := over["errmsg"].(string); message != "少侠，你的今日投票次数已用尽，改日再来！" {
		t.Fatalf("over-limit errmsg = %q", message)
	}
	if got := env.state(t).JHSY.Votes; got != jhsyDailyLimit {
		t.Fatalf("votes = %d, want %d", got, jhsyDailyLimit)
	}

	list := mustData(t, env.call(t, "GET", "/api/v5/get_jhsanyou_list", nil))
	if got := dataInt(t, list, "canVote"); got != 0 {
		t.Fatalf("canVote at limit = %d, want 0", got)
	}

	// 自然日切换后每日次数归零, 累计票数保留。
	env.now = env.now.Add(24 * time.Hour)
	nextDay := mustData(t, env.call(t, "GET", "/api/v5/get_jhsanyou_list", nil))
	if got := dataInt(t, nextDay, "canVote"); got != 1 {
		t.Fatalf("canVote next day = %d, want 1", got)
	}
	after := mustData(t, env.call(t, "POST", "/api/v5/vote_to_jhsanyou",
		map[string]any{"npcId": "npc49", "itype": 2}))
	if got := dataInt(t, after, "votesLeft"); got != jhsyDailyLimit-1 {
		t.Fatalf("votesLeft next day = %d, want %d", got, jhsyDailyLimit-1)
	}
	st := env.state(t)
	if got := st.JHSY.Votes; got != 1 {
		t.Fatalf("votes next day = %d, want 1", got)
	}
	if got := st.JHSY.TP.get("npc48"); got != jhsyDailyLimit {
		t.Fatalf("npc48 tp after day reset = %d, want %d", got, jhsyDailyLimit)
	}
}

func TestDelActivityCacheClearsDerivedList(t *testing.T) {
	env := newTestEnv(t, nil)

	mustData(t, env.call(t, "POST", "/api/v5/get_diy_goods", map[string]any{"is_refresh": "N"}))
	if got := len(env.state(t).DIY.List); got == 0 {
		t.Fatal("DIY list was not cached by get_diy_goods")
	}

	cleared := mustData(t, env.call(t, "POST", "/api/v5/del_activity_cache", nil))
	if got := dataInt(t, cleared, "cache_cleared"); got != 1 {
		t.Fatalf("first cache_cleared = %d, want 1", got)
	}
	if got := len(env.state(t).DIY.List); got != 0 {
		t.Fatalf("DIY list after clear = %d, want 0", got)
	}

	// 官方路由是 GET; 同一实现, 再清一次没有可清字段。
	again := mustData(t, env.call(t, "GET", "/api/v5/del_activity_cache", nil))
	if got := dataInt(t, again, "cache_cleared"); got != 0 {
		t.Fatalf("second cache_cleared = %d, want 0", got)
	}

	infos := env.call(t, "GET", "/api/v5/get_diy_infos", nil)
	if code := errcode(infos); code != 0 {
		t.Fatalf("get_diy_infos errcode = %d", code)
	}
	rows, ok := infos["data"].([]any)
	if !ok || len(rows) == 0 {
		t.Fatalf("get_diy_infos data = %v, want regenerated array", infos["data"])
	}
}

func TestDelActivityCacheProductionGate(t *testing.T) {
	env := newTestEnvWith(t, nil, WithProduction(true))
	mustData(t, env.call(t, "POST", "/api/v5/get_diy_goods", map[string]any{"is_refresh": "N"}))
	cached := len(env.state(t).DIY.List)
	if cached == 0 {
		t.Fatal("DIY list was not cached")
	}

	for _, method := range []string{"GET", "POST"} {
		status, _ := env.status(t, testAccount, method, "/api/v5/del_activity_cache", nil)
		if status != 404 {
			t.Fatalf("%s production cache delete status = %d, want 404", method, status)
		}
	}
	if got := len(env.state(t).DIY.List); got != cached {
		t.Fatalf("DIY list after blocked cache delete = %d, want %d", got, cached)
	}

	// uuid 含 fzjhtest 的账号可通过守卫; 给它准备一份角色档。
	const testUUID = "acct-festival-fzjhtest"
	raw, err := json.Marshal(defaultRoleDoc())
	if err != nil {
		t.Fatalf("encoding role document: %v", err)
	}
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testUUID,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  raw,
	}); err != nil {
		t.Fatalf("seeding fzjhtest account: %v", err)
	}
	mustData(t, env.callAs(t, testUUID, "POST", "/api/v5/get_diy_goods",
		map[string]any{"is_refresh": "N"}))
	response := env.callAs(t, testUUID, "POST", "/api/v5/del_activity_cache", nil)
	data := mustData(t, response)
	if got := dataInt(t, data, "cache_cleared"); got != 1 {
		t.Fatalf("fzjhtest cache_cleared = %d, want 1", got)
	}
}
