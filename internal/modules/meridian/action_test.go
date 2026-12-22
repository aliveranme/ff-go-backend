package meridian

import (
	"net/http"
	"testing"
)

const testSkill = "BigDipperSowrdVII"

func TestPracticeSession(t *testing.T) {
	env := newTestEnv(t, nil)

	state := mustData(t, env.call(t, http.MethodPost, pathXiuLianState, nil))
	if got := dataInt(t, state, "state"); got != 0 {
		t.Fatalf("state before start = %d, want 0", got)
	}
	data := mustData(t, env.call(t, http.MethodPost, pathXiuLianData, nil))
	startAction, ok := data["startAction"].(map[string]any)
	if !ok {
		t.Fatalf("startAction is %T, want object", data["startAction"])
	}
	if got, ok := startAction["data"].(string); !ok || got != "" {
		t.Fatalf("startAction.data = %v, want empty string", startAction["data"])
	}

	start := mustData(t, env.call(t, http.MethodPost, pathXiuLianStart, map[string]any{
		"requestId": "s1",
		"dataVer":   1,
		"codeVer":   1,
		"actionData": map[string]any{
			"skillId":  testSkill,
			"duration": 3600,
			"ver":      1,
			"xinshen":  5,
		},
	}))
	if got := dataInt(t, start, "duration"); got != 3600 {
		t.Fatalf("duration = %d, want 3600", got)
	}
	if got := dataInt(t, start, "dataVer"); got <= 0 {
		t.Fatalf("dataVer = %d, want positive", got)
	}

	state = mustData(t, env.call(t, http.MethodPost, pathXiuLianState, nil))
	if got := dataInt(t, state, "state"); got != 1 {
		t.Fatalf("state after start = %d, want 1", got)
	}
	resume := mustData(t, env.call(t, http.MethodPost, pathXiuLianData, nil))
	startAction = resume["startAction"].(map[string]any)
	actionData, ok := startAction["data"].(map[string]any)
	if !ok {
		t.Fatalf("startAction.data is %T, want object", startAction["data"])
	}
	if got := stringParam(actionData, "skillId"); got != testSkill {
		t.Fatalf("resumed skillId = %q, want %q", got, testSkill)
	}

	xgs := mustData(t, env.call(t, http.MethodPost, pathXiuLianXGS, nil))
	if got := dataInt(t, xgs, "useXgsCount"); got != 1 {
		t.Fatalf("useXgsCount = %d, want 1", got)
	}

	finish := mustData(t, env.call(t, http.MethodPost, pathXiuLianFinish, map[string]any{
		"requestId":  "f1",
		"dataVer":    2,
		"actionData": map[string]any{"skillId": testSkill, "addExp": 123, "csjAddExp": 7},
	}))
	if got := dataInt(t, finish, "exp"); got != 123 {
		t.Fatalf("exp = %d, want 123", got)
	}
	if got := dataInt(t, finish, "totalExp"); got != 123 {
		t.Fatalf("totalExp = %d, want 123", got)
	}
	if got := dataInt(t, finish, "effectiveTime"); got != 3600 {
		t.Fatalf("effectiveTime = %d, want 3600 (one xinggongsan caps the session)", got)
	}
	if message, _ := finish["msg"].(string); message == "" {
		t.Fatal("msg is empty; the client shows it in PopText")
	}
	if got := env.hidden(t).Skills[testSkill].Exp; got != 123 {
		t.Fatalf("persisted skill exp = %d, want 123", got)
	}
	if got := env.hidden(t).Skills["changshengjueyang"].Exp; got != 7 {
		t.Fatalf("changshengjueyang exp = %d, want 7", got)
	}

	// Same requestId replays the settled result instead of adding experience.
	replay := mustData(t, env.call(t, http.MethodPost, pathXiuLianFinish, map[string]any{
		"requestId":  "f1",
		"actionData": map[string]any{"skillId": testSkill, "addExp": 123},
	}))
	if got := dataInt(t, replay, "totalExp"); got != 123 {
		t.Fatalf("replayed totalExp = %d, want 123", got)
	}
	// A new requestId with no session is a rejection.
	mustFail(t, env.call(t, http.MethodPost, pathXiuLianFinish, map[string]any{
		"requestId":  "f2",
		"actionData": map[string]any{"skillId": testSkill, "addExp": 123},
	}))

	// 练功 sessions are tracked separately.
	mustData(t, env.call(t, http.MethodPost, pathLianGongStart, map[string]any{
		"actionData": map[string]any{"skillId": testSkill, "duration": 600},
	}))
	lianState := mustData(t, env.call(t, http.MethodPost, pathLianGongState, nil))
	if got := dataInt(t, lianState, "state"); got != 1 {
		t.Fatalf("lianGong state = %d, want 1", got)
	}
	xiuState := mustData(t, env.call(t, http.MethodPost, pathXiuLianState, nil))
	if got := dataInt(t, xiuState, "state"); got != 0 {
		t.Fatalf("xiuLian state = %d, want 0 after finishing", got)
	}
}

func TestPracticeRejectsMissingSession(t *testing.T) {
	env := newTestEnv(t, nil)
	mustFail(t, env.call(t, http.MethodPost, pathXiuLianFinish, map[string]any{
		"actionData": map[string]any{"skillId": testSkill, "addExp": 1},
	}))
	mustFail(t, env.call(t, http.MethodPost, pathXiuLianXGS, nil))
	mustFail(t, env.call(t, http.MethodPost, pathXiuLianStart, map[string]any{}))
	mustFail(t, env.call(t, http.MethodPost, pathXiuLianStart, map[string]any{
		"actionData": map[string]any{"duration": 60},
	}))
	mustFail(t, env.call(t, http.MethodPost, pathXiuLianStart, map[string]any{
		"actionData": map[string]any{"skillId": testSkill, "duration": 0},
	}))
}

func TestPracticeZeroExperienceMessage(t *testing.T) {
	env := newTestEnv(t, nil)
	mustData(t, env.call(t, http.MethodPost, pathLianGongStart, map[string]any{
		"actionData": map[string]any{"skillId": testSkill, "duration": 3600},
	}))
	finish := mustData(t, env.call(t, http.MethodPost, pathLianGongFinish, map[string]any{
		"actionData": map[string]any{"skillId": testSkill, "addExp": 0},
	}))
	message, _ := finish["msg"].(string)
	if message == "" {
		t.Fatal("msg is empty for a zero-experience settlement")
	}
	if got := dataInt(t, finish, "exp"); got != 0 {
		t.Fatalf("exp = %d, want 0", got)
	}
}
