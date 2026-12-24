package dailymisc

import (
	"encoding/json"
	"sync"
	"testing"
)

func TestChallengeLeaveClearsActiveState(t *testing.T) {
	doc := defaultRoleDoc()
	doc["_challengemap"] = `{"version":1,"current_map":"tzfb0101","attempt":{"map_id":"tzfb0101","strain":15,"charged":true},"pending_award":{"map_id":"tzfb0101","finish_type":1}}`
	env := newTestEnv(t, doc)

	response := env.call(t, "POST", "/api/v5/challengemap_leave", map[string]any{"type": 1})
	mustData(t, response)

	state := struct {
		CurrentMap string `json:"current_map"`
		Attempt    struct {
			MapID string `json:"map_id"`
		} `json:"attempt"`
		Pending struct {
			MapID string `json:"map_id"`
		} `json:"pending_award"`
	}{}
	if err := json.Unmarshal([]byte(env.role(t).String("_challengemap")), &state); err != nil {
		t.Fatalf("decoding challenge state: %v", err)
	}
	if state.CurrentMap != "" || state.Attempt.MapID != "" || state.Pending.MapID != "" {
		t.Fatalf("active state was not cleared: %+v", state)
	}
}

func TestChallengeReconnectLeavePreservesActiveState(t *testing.T) {
	doc := defaultRoleDoc()
	doc["_challengemap"] = `{"version":1,"current_map":"tzfb0101","attempt":{"map_id":"tzfb0101","strain":15,"charged":true},"pending_award":{"map_id":"tzfb0101","finish_type":1}}`
	env := newTestEnv(t, doc)

	response := env.call(t, "POST", "/api/v5/challengemap_leave", map[string]any{"type": 3})
	mustData(t, response)

	state := struct {
		CurrentMap string `json:"current_map"`
		Attempt    struct {
			MapID string `json:"map_id"`
		} `json:"attempt"`
		Pending struct {
			MapID string `json:"map_id"`
		} `json:"pending_award"`
	}{}
	if err := json.Unmarshal([]byte(env.role(t).String("_challengemap")), &state); err != nil {
		t.Fatalf("decoding challenge state: %v", err)
	}
	if state.CurrentMap != "tzfb0101" || state.Attempt.MapID != "tzfb0101" || state.Pending.MapID != "tzfb0101" {
		t.Fatalf("reconnect leave lost active state: %+v", state)
	}
}

func TestDailyPointEndpoint(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)

	response := env.call(t, "GET", "/api/v5/get_daily_point", nil)
	data := mustData(t, response)
	if got := dataInt(t, data, "total_point"); got != 50 {
		t.Fatalf("total_point = %d, want 50", got)
	}
	if got := dataInt(t, data, "userid"); got != testUserID {
		t.Fatalf("userid = %d, want %d", got, testUserID)
	}
}

func TestDailyRewardClaimIsIdempotent(t *testing.T) {
	t.Parallel()
	doc := defaultRoleDoc()
	doc["daily_point"] = 10
	env := newTestEnv(t, doc)

	first := env.call(t, "POST", "/api/v5/get_daily_reward", map[string]any{"trans_id": "t-1"})
	data := mustData(t, first)
	if got := dataInt(t, data, "point"); got != 10 {
		t.Fatalf("point = %d, want 10", got)
	}
	if got := env.role(t).ItemCount("qiannengdan"); got != 1 {
		t.Fatalf("qiannengdan = %d after first claim, want 1", got)
	}

	second := env.call(t, "POST", "/api/v5/get_daily_reward", map[string]any{"trans_id": "t-2"})
	if code := errcode(second); code != 1 {
		t.Fatalf("repeat claim errcode = %d, want 1 (response = %v)", code, second)
	}
	if got := env.role(t).ItemCount("qiannengdan"); got != 1 {
		t.Fatalf("qiannengdan = %d after repeat, want 1", got)
	}

	missing := env.call(t, "POST", "/api/v5/get_daily_reward", map[string]any{})
	if code := errcode(missing); code != -1 {
		t.Fatalf("missing trans_id errcode = %d, want -1", code)
	}
}

func TestGuideTaskPointDeduplicates(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)

	initial := env.call(t, "GET", "/api/v5/get_guide_task_point", nil)
	if got := dataInt(t, mustData(t, initial), "number"); got != 0 {
		t.Fatalf("initial guide point = %d, want 0", got)
	}

	first := env.call(t, "POST", "/api/v5/add_guide_task_point", map[string]any{
		"task_id": "task1", "point": 10,
	})
	if got := dataInt(t, mustData(t, first), "number"); got != 10 {
		t.Fatalf("guide point = %d, want 10", got)
	}

	repeat := env.call(t, "POST", "/api/v5/add_guide_task_point", map[string]any{
		"task_id": "task1", "point": 10,
	})
	if got := dataInt(t, mustData(t, repeat), "number"); got != 10 {
		t.Fatalf("guide point after repeat = %d, want 10", got)
	}

	second := env.call(t, "POST", "/api/v5/add_guide_task_point", map[string]any{
		"task_id": "task2", "point": 5,
	})
	if got := dataInt(t, mustData(t, second), "number"); got != 15 {
		t.Fatalf("guide point = %d, want 15", got)
	}

	invalid := env.call(t, "POST", "/api/v5/add_guide_task_point", map[string]any{
		"task_id": "task3",
	})
	if code := errcode(invalid); code != 1 {
		t.Fatalf("missing point errcode = %d, want 1", code)
	}
}

func TestLoginRewardOncePerDay(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)

	first := env.call(t, "GET", "/api/v5/get_login_yuanbao", nil)
	data := mustData(t, first)
	item, ok := data["item"].(map[string]any)
	if !ok {
		t.Fatalf("item is %T, want object (data = %v)", data["item"], data)
	}
	if got := dataInt(t, item, "exp"); got != 10000 {
		t.Fatalf("item.exp = %d, want 10000", got)
	}
	if got := env.role(t).Int("exp"); got != 10100 {
		t.Fatalf("role exp = %d, want 10100", got)
	}

	second := env.call(t, "GET", "/api/v5/get_login_yuanbao", nil)
	if code := errcode(second); code != 1 {
		t.Fatalf("repeat login reward errcode = %d, want 1", code)
	}
	if got := env.role(t).Int("exp"); got != 10100 {
		t.Fatalf("role exp after repeat = %d, want 10100", got)
	}

	// 跨天后可再领一次。
	env.now = env.now.AddDate(0, 0, 1)
	third := env.call(t, "GET", "/api/v5/get_login_yuanbao", nil)
	mustData(t, third)
	if got := env.role(t).Int("exp"); got != 20100 {
		t.Fatalf("role exp after next day = %d, want 20100", got)
	}
}

func TestDailyRollbackRearmsClaim(t *testing.T) {
	t.Parallel()
	doc := defaultRoleDoc()
	doc["daily_point"] = 10
	env := newTestEnv(t, doc)

	mustData(t, env.call(t, "POST", "/api/v5/get_daily_reward", map[string]any{"trans_id": "t-1"}))

	rollback := env.call(t, "GET", "/api/v5/roll_daily_reward", nil)
	data := mustData(t, rollback)
	if msg, _ := data["msg"].(string); msg != "回滚成功" {
		t.Fatalf("rollback msg = %q, want 回滚成功", msg)
	}

	board := mustData(t, env.call(t, "GET", "/api/v5/get_daily_board", nil))
	body, ok := board["body"].(map[string]any)
	if !ok {
		t.Fatalf("body is %T, want object", board["body"])
	}
	mine, ok := body["mine"].(map[string]any)
	if !ok {
		t.Fatalf("mine is %T, want object", body["mine"])
	}
	if got := dataInt(t, mine, "is_get"); got != 1 {
		t.Fatalf("is_get after rollback = %d, want 1", got)
	}

	mustData(t, env.call(t, "POST", "/api/v5/get_daily_reward", map[string]any{"trans_id": "t-3"}))
	if got := env.role(t).ItemCount("qiannengdan"); got != 2 {
		t.Fatalf("qiannengdan after reclaim = %d, want 2", got)
	}
}

func TestDailyRewardRollsOverByLocalDay(t *testing.T) {
	t.Parallel()
	doc := defaultRoleDoc()
	doc["daily_point"] = 10
	env := newTestEnv(t, doc)

	mustData(t, env.call(t, "POST", "/api/v5/get_daily_reward", map[string]any{"trans_id": "d-1"}))
	if code := errcode(env.call(t, "POST", "/api/v5/get_daily_reward", map[string]any{"trans_id": "d-2"})); code != 1 {
		t.Fatalf("same-day repeat errcode = %d, want 1", code)
	}

	env.now = env.now.AddDate(0, 0, 1)
	mustData(t, env.call(t, "POST", "/api/v5/get_daily_reward", map[string]any{"trans_id": "d-3"}))
	if got := env.role(t).ItemCount("qiannengdan"); got != 2 {
		t.Fatalf("qiannengdan after rollover = %d, want 2", got)
	}
}

func TestGetRewardSharesYuanbaoOncePerDay(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)

	first := env.call(t, "GET", "/api/v5/get_reward/2", nil)
	data := mustData(t, first)
	if got := dataInt(t, data, "add_yuanbao"); got != 10 {
		t.Fatalf("add_yuanbao = %d, want 10", got)
	}
	if got := dataInt(t, data, "total_yuanbao"); got != 10 {
		t.Fatalf("total_yuanbao = %d, want 10", got)
	}

	repeat := env.call(t, "GET", "/api/v5/get_reward/2", nil)
	if code := errcode(repeat); code != 6 {
		t.Fatalf("repeat errcode = %d, want 6", code)
	}

	invalid := env.call(t, "GET", "/api/v5/get_reward/1", nil)
	if code := errcode(invalid); code != -1 {
		t.Fatalf("invalid type errcode = %d, want -1", code)
	}
}

func TestDailyBoardShape(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)

	data := mustData(t, env.call(t, "GET", "/api/v5/get_daily_board", nil))
	if data["title"] != "每日活动积分榜" || data["type"] != "daily_board" {
		t.Fatalf("board header = %v", data)
	}
	body, ok := data["body"].(map[string]any)
	if !ok {
		t.Fatalf("body is %T, want object", data["body"])
	}
	list, ok := body["list"].([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("body.list = %v, want one row", body["list"])
	}
	row, ok := list[0].(map[string]any)
	if !ok {
		t.Fatalf("row is %T, want object", list[0])
	}
	if got := dataInt(t, row, "daily_point"); got != 50 {
		t.Fatalf("row.daily_point = %d, want 50", got)
	}
	if got := dataInt(t, row, "sort"); got != 1 {
		t.Fatalf("row.sort = %d, want 1", got)
	}
	if row["menpai"] != "华山派" {
		t.Fatalf("row.menpai = %v, want 华山派", row["menpai"])
	}
	mine, ok := body["mine"].(map[string]any)
	if !ok {
		t.Fatalf("mine is %T, want object", body["mine"])
	}
	if got := dataInt(t, mine, "is_get"); got != 1 {
		t.Fatalf("mine.is_get = %d, want 1", got)
	}
}

func TestDailyRewardListNoPoint(t *testing.T) {
	t.Parallel()
	doc := defaultRoleDoc()
	doc["daily_point"] = 0
	env := newTestEnv(t, doc)

	response := env.call(t, "GET", "/api/v5/get_daily_reward_list", nil)
	if code := errcode(response); code != 1 {
		t.Fatalf("errcode = %d, want 1 (response = %v)", code, response)
	}
}

func TestExamRewardValidation(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)

	missing := env.call(t, "POST", "/api/v5/get_exam_reward", map[string]any{"type": 1})
	if code := errcode(missing); code != 3 {
		t.Fatalf("missing trans_id errcode = %d, want 3", code)
	}

	first := env.call(t, "POST", "/api/v5/get_exam_reward", map[string]any{"type": 1, "trans_id": "e-1"})
	data := mustData(t, first)
	if scheme, _ := data["jiangli"].(string); scheme == "" {
		t.Fatalf("jiangli is empty (data = %v)", data)
	}

	repeat := env.call(t, "POST", "/api/v5/get_exam_reward", map[string]any{"type": 1, "trans_id": "e-2"})
	if code := errcode(repeat); code != 1 {
		t.Fatalf("repeat exam reward errcode = %d, want 1", code)
	}
}

func TestDailyClaimConcurrentGrantsOnce(t *testing.T) {
	t.Parallel()
	doc := defaultRoleDoc()
	doc["daily_point"] = 10
	env := newTestEnv(t, doc)

	const workers = 8
	var wg sync.WaitGroup
	codes := make(chan int64, workers)
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response := env.call(t, "POST", "/api/v5/get_daily_reward",
				map[string]any{"trans_id": "race-" + string(rune('a'+i))})
			codes <- errcode(response)
		}()
	}
	wg.Wait()
	close(codes)

	success := 0
	for code := range codes {
		if code == 0 {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("successful claims = %d, want 1", success)
	}
	if got := env.role(t).ItemCount("qiannengdan"); got != 1 {
		t.Fatalf("qiannengdan = %d, want 1", got)
	}
}
