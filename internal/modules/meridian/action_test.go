package meridian

import (
	"context"
	"errors"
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

type stubPracticeLedger struct {
	xin, xinMax   int64
	tili, tiliMax int64
	xinAdded      int64
	tiliAdded     int64
}

func (p *stubPracticeLedger) UsePracticeXinShen(_ context.Context, _ string, _, amount int64) error {
	if p.xin < amount {
		return errors.New("您的心神不足")
	}
	p.xin -= amount
	return nil
}

func (p *stubPracticeLedger) AddPracticeXinShen(_ context.Context, _ string, _, amount int64) (int64, int64, error) {
	if amount < 0 {
		amount = 0
	}
	p.xin += amount
	if p.xin > p.xinMax {
		p.xin = p.xinMax
	}
	p.xinAdded += amount
	return p.xin, p.xinMax, nil
}

func (p *stubPracticeLedger) UsePracticeTili(_ context.Context, _ string, _, amount int64) error {
	if p.tili < amount {
		return errors.New("您的笃志不足")
	}
	p.tili -= amount
	return nil
}

func (p *stubPracticeLedger) AddPracticeTili(_ context.Context, _ string, _, amount int64) (int64, int64, error) {
	if amount < 0 {
		amount = 0
	}
	p.tili += amount
	if p.tili > p.tiliMax {
		p.tili = p.tiliMax
	}
	p.tiliAdded += amount
	return p.tili, p.tiliMax, nil
}

// Start 扣心神/笃志，Finish 按上限返还且 requestId 重放不重复返还（G7-328）。
func TestPracticeDeductsAndReturnsXinShenAndTili(t *testing.T) {
	env := newTestEnv(t, nil)
	ledger := &stubPracticeLedger{xin: 100, xinMax: 100, tili: 50, tiliMax: 50}
	env.service.practice = ledger

	mustData(t, env.call(t, http.MethodPost, pathLianGongStart, map[string]any{
		"requestId": "s1",
		"actionData": map[string]any{
			"skillId":     testSkill,
			"duration":    3600,
			"xinShenCost": 20,
			"selectTiLi":  5,
		},
	}))
	if ledger.xin != 80 || ledger.tili != 45 {
		t.Fatalf("after start xin=%d tili=%d, want 80/45", ledger.xin, ledger.tili)
	}
	// 已在练功中再 start 被拒绝且不再扣费。
	mustFail(t, env.call(t, http.MethodPost, pathLianGongStart, map[string]any{
		"actionData": map[string]any{"skillId": testSkill, "duration": 3600, "xinShenCost": 20},
	}))
	if ledger.xin != 80 {
		t.Fatalf("duplicate start charged xin=%d, want 80", ledger.xin)
	}

	// 返还值封顶为开始时的消耗（客户端上报 999 只返 20/5）。
	mustData(t, env.call(t, http.MethodPost, pathLianGongFinish, map[string]any{
		"requestId": "f1",
		"actionData": map[string]any{
			"skillId":       testSkill,
			"addExp":        10,
			"xinShenReturn": 999,
			"tiLiReture":    999,
		},
	}))
	if ledger.xin != 100 || ledger.tili != 50 {
		t.Fatalf("after finish xin=%d tili=%d, want 100/50", ledger.xin, ledger.tili)
	}
	// 同 requestId 重放不能再返还一次。
	mustData(t, env.call(t, http.MethodPost, pathLianGongFinish, map[string]any{
		"requestId":  "f1",
		"actionData": map[string]any{"skillId": testSkill, "addExp": 10, "xinShenReturn": 20, "tiLiReture": 5},
	}))
	if ledger.xin != 100 || ledger.tili != 50 {
		t.Fatalf("replay returned resources twice: xin=%d tili=%d", ledger.xin, ledger.tili)
	}

	// 心神不足时拒绝开始，并回滚先扣的笃志。
	ledger.xin = 5
	env2 := newTestEnv(t, nil)
	env2.service.practice = ledger
	mustFail(t, env2.call(t, http.MethodPost, pathXiuLianStart, map[string]any{
		"actionData": map[string]any{"skillId": testSkill, "duration": 60, "xinShenCost": 20, "selectTiLi": 5},
	}))
	if ledger.tili != 50 {
		t.Fatalf("tili after rejected start = %d, want 50 (refunded)", ledger.tili)
	}
	if state := env2.hidden(t); state.XiuLian.Active {
		t.Fatal("rejected start persisted an active session")
	}
}
