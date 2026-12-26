package dreamworld

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// callRaw 发出加密请求并返回 HTTP 状态码, 用于验证测试门禁的 404。
func (e *testEnv) callRaw(t *testing.T, method, path, uuid string, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := e.proto.BusinessBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("uuid", uuid)
	req.Header.Set("userid", "1")
	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, out
}

func TestDreamRewardLogStoresRows(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	response := env.call("POST", "/api/v5/dream_world_log", []any{
		map[string]any{
			"type": "dreamFloor", "id": "12", "conditionType": 1,
			"conditionValue": 3, "attrRewards": map[string]any{"exp": 10},
			"itemRewards": map[string]any{"item36_33": 1},
		},
	})
	if code := codeOf(t, response); code != 0 {
		t.Fatalf("dream_world_log errcode = %d (%v)", code, response["errmsg"])
	}
	st := env.state()
	if len(st.Logs) != 1 {
		t.Fatalf("logs = %d, want 1", len(st.Logs))
	}
	if st.Logs[0].Type != "dreamFloor" || st.Logs[0].ID != "12" {
		t.Fatalf("log = %#v", st.Logs[0])
	}
	if st.Logs[0].ScoreType != 1 || st.Logs[0].ScoreValue != 3 {
		t.Fatalf("score = %#v", st.Logs[0])
	}

	failOf(t, env.call("POST", "/api/v5/dream_world_log", []any{}), 1, "参数错误")
	failOf(t, env.call("POST", "/api/v5/dream_world_log", map[string]any{}), 1, "参数错误")
}

func TestDreamRewardDailyLimitAndCurrency(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	first := env.call("POST", "/api/v5/dream_world_reward", map[string]any{
		"type": 1, "skills": map[string]any{"skillA": 1},
		"attrs": map[string]any{"dreamCoins": 10, "dreamYiYu": "5"},
	})
	if code := codeOf(t, first); code != 0 {
		t.Fatalf("dream_world_reward errcode = %d (%v)", code, first["errmsg"])
	}
	if intAt(t, first, "dataVer") <= 0 {
		t.Fatalf("dataVer = %v", first["dataVer"])
	}
	rew := objectAt(t, first, "reward_data")
	if intAt(t, rew, "dreamCoins") != 10 || intAt(t, rew, "dreamYiYu") != 5 {
		t.Fatalf("reward_data = %#v", rew)
	}
	if got := env.currency("dreamCoins"); got != 10 {
		t.Fatalf("dreamCoins = %d, want 10", got)
	}
	st := env.state()
	if st.SkillRewards["skillA"] != 1 {
		t.Fatalf("skill rewards = %#v", st.SkillRewards)
	}

	second := env.call("POST", "/api/v5/dream_world_reward", map[string]any{
		"attrs": map[string]any{"dreamCoins": 20},
	})
	if code := codeOf(t, second); code != 0 {
		t.Fatalf("second errcode = %d (%v)", code, second["errmsg"])
	}
	failOf(t, env.call("POST", "/api/v5/dream_world_reward", map[string]any{
		"attrs": map[string]any{"dreamCoins": 1},
	}), 1, "今日奖励次数已达到上限")
	if got := env.currency("dreamCoins"); got != 30 {
		t.Fatalf("dreamCoins = %d after two claims, want 30", got)
	}

	failOf(t, env.call("POST", "/api/v5/dream_world_reward", map[string]any{}), 1, "奖励领取失败")
}

func TestDreamRewardYuekaAllowsThree(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	env.update(func(role *roledata.Role) error {
		role.SetString("yueka", "YES")
		return nil
	})
	for range 3 {
		response := env.call("POST", "/api/v5/dream_world_reward", map[string]any{
			"attrs": map[string]any{"dreamCoins": 1},
		})
		if code := codeOf(t, response); code != 0 {
			t.Fatalf("errcode = %d (%v)", code, response["errmsg"])
		}
	}
	failOf(t, env.call("POST", "/api/v5/dream_world_reward", map[string]any{
		"attrs": map[string]any{"dreamCoins": 1},
	}), 1, "今日奖励次数已达到上限")
}

func TestTreasureBoxGateAndShape(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	data := dataOf(t, env.call("POST", "/api/v5/test_dream_treasurebox", map[string]any{
		"rewardId": "101", "times": 2,
	}))
	if intAt(t, data, "times") != 2 {
		t.Fatalf("times = %v", data["times"])
	}
	if rows, ok := data["list"].([]any); !ok || len(rows) != 2 {
		t.Fatalf("list = %#v", data["list"])
	}
	failOf(t, env.call("POST", "/api/v5/test_dream_treasurebox", map[string]any{}), 1, "参数错误")
	failOf(t, env.call("POST", "/api/v5/test_dream_treasurebox", map[string]any{
		"rewardId": "not-a-reward", "times": 1,
	}), 1, "没有数据")
	failOf(t, env.call("POST", "/api/v5/test_dream_treasurebox", map[string]any{
		"rewardId": "101", "times": 0,
	}), 1, "参数错误")
}

func TestTreasureBoxProductionGate(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, WithProduction(true))

	status, _ := env.callRaw(t, http.MethodPost, "/api/v5/test_dream_treasurebox", "acc", map[string]any{
		"rewardId": "101", "times": 1,
	})
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
	status, _ = env.callRaw(t, http.MethodPost, "/api/v5/test_dream_treasurebox", "fzjhtest-acc", map[string]any{
		"rewardId": "101", "times": 1,
	})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 for test account", status)
	}
}

func TestDreamRewardYuekaPrivilegeAllowsThree(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	env.update(func(role *roledata.Role) error {
		role.Doc["_shop"] = map[string]any{
			"privilege": map[string]any{"yueka_expired_time": env.now.Add(24 * time.Hour).Unix()},
		}
		return nil
	})
	for i := range 3 {
		response := env.call("POST", "/api/v5/dream_world_reward", map[string]any{
			"attrs": map[string]any{"dreamCoins": 1},
		})
		if code := codeOf(t, response); code != 0 {
			t.Fatalf("attempt %d errcode = %d (%v)", i+1, code, response["errmsg"])
		}
	}
	failOf(t, env.call("POST", "/api/v5/dream_world_reward", map[string]any{
		"attrs": map[string]any{"dreamCoins": 1},
	}), 1, "今日奖励次数已达到上限")

	// 过期月卡不再享有 3 次。
	expired := newTestEnv(t)
	expired.update(func(role *roledata.Role) error {
		role.Doc["_shop"] = map[string]any{
			"privilege": map[string]any{"yueka_expired_time": expired.now.Add(-time.Hour).Unix()},
		}
		return nil
	})
	for range 2 {
		if code := codeOf(t, expired.call("POST", "/api/v5/dream_world_reward", map[string]any{
			"attrs": map[string]any{"dreamCoins": 1},
		})); code != 0 {
			t.Fatalf("normal attempt errcode = %d", code)
		}
	}
	failOf(t, expired.call("POST", "/api/v5/dream_world_reward", map[string]any{
		"attrs": map[string]any{"dreamCoins": 1},
	}), 1, "今日奖励次数已达到上限")
}
