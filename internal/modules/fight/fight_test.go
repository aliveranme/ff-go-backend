package fight

import (
	"net/http"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
)

func TestMessageAndTimes(t *testing.T) {
	env := newTestEnv(t)

	times := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times", nil))
	if got := intAt(t, times, "fight_times"); got != 0 {
		t.Fatalf("fight_times = %d, want 0", got)
	}
	if got := intAt(t, times, "dataVer"); got <= 0 {
		t.Fatalf("dataVer = %d, want positive", got)
	}

	message := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_msg", nil))
	if got := intAt(t, message, "week_renqi"); got != 0 {
		t.Fatalf("week_renqi = %d, want 0", got)
	}
	if got := intAt(t, message, "history_renqi"); got != 0 {
		t.Fatalf("history_renqi = %d, want 0", got)
	}
	if got := intAt(t, message, "watch_cnt"); got != 0 {
		t.Fatalf("watch_cnt = %d, want zero active spectators", got)
	}
	if rawList, ok := message["watch_msg"].([]any); !ok || len(rawList) != 0 {
		t.Fatalf("watch_msg = %v, want empty array before the first report", message["watch_msg"])
	}
}

func TestFightMatchesLocalRoleAndReusesSnapshot(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	opponentDoc := []byte(`{"userid":42,"name":"武者乙","qi":4600,"money":12345,"family":{"name":"shaolin"}}`)
	const opponentAccount = "fight-peer"
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: opponentAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  opponentDoc,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.module.Service().Join(t.Context(), opponentAccount, testUserID); err != nil {
		t.Fatal(err)
	}
	join := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight", nil))
	params := map[string]any{"fid": intAt(t, join, "fid"), "type": 2}
	created := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight", params))
	user, ok := created["user"].(map[string]any)
	if !ok || stringAt(t, user, "name") != "武者乙" || stringAt(t, user, "userType") != "match_user" {
		t.Fatalf("fight opponent = %v, want the other account's role", created["user"])
	}
	if intAt(t, user, "userid") == testUserID || intAt(t, user, "qi") != 4600 || user["money"] != nil {
		t.Fatalf("opponent snapshot has the wrong identity or fields: %v", user)
	}
	if err := env.roles.Update(t.Context(), opponentAccount, testUserID, func(role *roledata.Role) error {
		role.SetInt("qi", 6000)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	replay := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight", params))
	if opponent, ok := replay["user"].(map[string]any); !ok || intAt(t, opponent, "qi") != 4600 {
		t.Fatalf("replayed opponent = %v, want saved match snapshot", replay["user"])
	}
}

func TestJoinFightReportFlow(t *testing.T) {
	env := newTestEnv(t)

	join := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight", nil))
	fid := intAt(t, join, "fid")
	if fid <= 0 {
		t.Fatalf("fid = %d, want positive", fid)
	}
	if got := intAt(t, join, "current_cnt"); got != 1 {
		t.Fatalf("current_cnt = %d, want 1", got)
	}
	if got := intAt(t, join, "renqi"); got != 0 {
		t.Fatalf("renqi = %d, want 0", got)
	}
	if got := env.yuanbao(t); got != 1000 {
		t.Fatalf("yuanbao after join = %d, want 1000", got)
	}

	// 已在台上的重复上台回放同一 fid, 不增加次数。
	repeat := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight", nil))
	if got := intAt(t, repeat, "fid"); got != fid {
		t.Fatalf("repeat fid = %d, want %d", got, fid)
	}
	times := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times", nil))
	if got := intAt(t, times, "fight_times"); got != 1 {
		t.Fatalf("fight_times = %d, want 1", got)
	}

	fight := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid":  fid,
		"type": 2,
	}))
	id := intAt(t, fight, "id")
	if id <= 0 {
		t.Fatalf("id = %d, want positive", id)
	}
	if got := intAt(t, fight, "win_points"); got != 26 {
		t.Fatalf("win_points = %d, want 26", got)
	}
	if got := intAt(t, fight, "current_cnt"); got != 1 {
		t.Fatalf("current_cnt = %d, want 1", got)
	}
	if got := intAt(t, fight, "fid"); got != fid {
		t.Fatalf("fight fid = %d, want %d", got, fid)
	}
	user, ok := fight["user"].(map[string]any)
	if !ok {
		t.Fatalf("user = %T, want object", fight["user"])
	}
	if got := stringAt(t, user, "name"); got == "" {
		t.Fatalf("opponent name empty: %v", user)
	}
	if got := stringAt(t, user, "userType"); got != "robot_user" {
		t.Fatalf("userType = %q, want robot_user", got)
	}
	if _, ok := user["equips"]; !ok {
		t.Fatalf("opponent missing equips: %v", user)
	}

	// 未汇报前重复发起返回同一场战斗。
	again := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid":  fid,
		"type": 2,
	}))
	if got := intAt(t, again, "id"); got != id {
		t.Fatalf("repeat id = %d, want %d", got, id)
	}
	if got := intAt(t, again, "win_points"); got != 26 {
		t.Fatalf("repeat win_points = %d, want 26", got)
	}

	report := mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
		"fid":         fid,
		"id":          id,
		"result":      "win",
		"renqi_delta": 3,
	}))
	if got := intAt(t, report, "win_points"); got != 29 {
		t.Fatalf("win_points = %d, want 29", got)
	}
	if got := intAt(t, report, "win_times"); got != 1 {
		t.Fatalf("win_times = %d, want 1", got)
	}
	if got := intAt(t, report, "current_cnt"); got != 1 {
		t.Fatalf("current_cnt = %d, want 1", got)
	}
	if got := intAt(t, report, "renqi"); got != 29 {
		t.Fatalf("renqi = %d, want 29", got)
	}
	if got := stringAt(t, report, "result"); got != "win" {
		t.Fatalf("result = %q, want win", got)
	}

	st := env.state(t)
	if st.WeekRenqi != 29 || st.HistoryRenqi != 29 {
		t.Fatalf("renqi = week %d history %d, want 29/29", st.WeekRenqi, st.HistoryRenqi)
	}
	if st.Pending != nil || st.FightID != 0 {
		t.Fatalf("pending fight not cleared: %+v", st.Pending)
	}
	if st.StageTimes != 1 {
		t.Fatalf("stage_times = %d, want 1", st.StageTimes)
	}

	message := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_msg", nil))
	if got := intAt(t, message, "week_renqi"); got != 29 {
		t.Fatalf("week_renqi = %d, want 29", got)
	}
	if got := intAt(t, message, "history_renqi"); got != 29 {
		t.Fatalf("history_renqi = %d, want 29", got)
	}
}

func TestReportReplayAndInvalidParams(t *testing.T) {
	env := newTestEnv(t)
	fid := env.joinOnStage(t)
	id := env.startFight(t, fid, 2)

	body := map[string]any{"fid": fid, "id": id, "result": "win"}
	report := mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", body))
	if got := intAt(t, report, "win_points"); got != 26 {
		t.Fatalf("win_points = %d, want 26", got)
	}

	// 相同 fid+id+result 的重放返回首次应答, 不再加分。
	replay := mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", body))
	if got := intAt(t, replay, "win_points"); got != 26 {
		t.Fatalf("replay win_points = %d, want 26", got)
	}
	if got := intAt(t, replay, "renqi"); got != 26 {
		t.Fatalf("replay renqi = %d, want 26", got)
	}
	st := env.state(t)
	if st.WeekRenqi != 26 || st.HistoryRenqi != 26 {
		t.Fatalf("replay changed renqi: week %d history %d", st.WeekRenqi, st.HistoryRenqi)
	}

	// 同一场战斗换结果/换 fid 是非法参数, 不能第二次结算。
	conflict := env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
		"fid": fid, "id": id, "result": "lose",
	})
	mustErr(t, conflict, 1)

	mustErr(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
		"fid": fid, "id": id, "result": "dance",
	}), 1)

	mustErr(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
		"fid": fid + 1, "id": id, "result": "win",
	}), 1)

	// 参数校验: 缺 fid / 未知 type 都不能生成战斗。
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid": fid, "type": 9,
	}), 1)
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"type": 2,
	}), 1)
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid": fid + 1, "type": 2,
	}), 1)

}

func TestLeaveStage(t *testing.T) {
	env := newTestEnv(t)
	fid := env.joinOnStage(t)

	left := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid":  fid,
		"type": 3,
	}))
	if len(left) != 1 { // 只有 dataVer
		t.Fatalf("leave data = %v, want empty", left)
	}
	st := env.state(t)
	if st.OnStage || !st.Canceled {
		t.Fatalf("state after leave = onstage %v canceled %v", st.OnStage, st.Canceled)
	}

	// 告辞后用旧 fid 再战应被拒绝。
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid": fid, "type": 2,
	}), 1)

	newFID := env.joinOnStage(t)
	if newFID == fid {
		t.Fatalf("new fid = %d, want different from %d", newFID, fid)
	}
	times := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times", nil))
	if got := intAt(t, times, "fight_times"); got != 2 {
		t.Fatalf("fight_times = %d, want 2", got)
	}

	// 第二次上台按 10% 递减: (22+4)*0.9 = 23。
	fight := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid": newFID, "type": 2,
	}))
	if got := intAt(t, fight, "win_points"); got != 23 {
		t.Fatalf("win_points = %d, want 23", got)
	}
}

func TestChallengeInsufficientYuanbao(t *testing.T) {
	env := newTestEnvWith(t, seededRoleDoc, 0)
	fid := env.joinOnStage(t)

	first := env.startFight(t, fid, 2)
	mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
		"fid": fid, "id": first, "result": "lose",
	}))

	// 第 1 次挑战免费。
	challenge := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid": fid, "type": 4,
	}))
	freeID := intAt(t, challenge, "id")
	if freeID <= 0 || freeID == first {
		t.Fatalf("challenge id = %d, want new positive id", freeID)
	}
	if got := intAt(t, challenge, "win_points"); got != 30 {
		t.Fatalf("challenge win_points = %d, want 30", got)
	}

	lose := mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
		"fid": fid, "id": freeID, "result": "lose",
	}))
	if got := intAt(t, lose, "current_time"); got <= 0 {
		t.Fatalf("current_time = %d, want positive", got)
	}
	if got := intAt(t, lose, "expired_time"); got <= intAt(t, lose, "current_time") {
		t.Fatalf("expired_time = %d, want after current_time", got)
	}
	if got := stringAt(t, lose, "result"); got != "lose" {
		t.Fatalf("result = %q, want lose", got)
	}

	// 第 2 次挑战要扣 10 元宝, 余额 0 时拒绝且不改变挑战次数。
	insufficient := env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid": fid, "type": 4,
	})
	if got := mustErr(t, insufficient, 1); got != "元宝不足" {
		t.Fatalf("errmsg = %q, want 元宝不足", got)
	}
	st := env.state(t)
	if st.ChallengeCnt != 1 || st.Pending != nil || st.FightID != 0 {
		t.Fatalf("state after insufficient = cnt %d pending %v", st.ChallengeCnt, st.Pending)
	}
	if got := env.yuanbao(t); got != 0 {
		t.Fatalf("yuanbao = %d, want 0", got)
	}
}

func TestChallengeChargesYuanbao(t *testing.T) {
	env := newTestEnv(t)
	fid := env.joinOnStage(t)

	first := env.startFight(t, fid, 2)
	mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
		"fid": fid, "id": first, "result": "lose",
	}))

	free := env.startFight(t, fid, 4)
	mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
		"fid": fid, "id": free, "result": "lose",
	}))

	paid := env.startFight(t, fid, 4)
	if paid == free {
		t.Fatalf("paid challenge id = %d, want new id", paid)
	}
	if got := env.yuanbao(t); got != 990 {
		t.Fatalf("yuanbao = %d, want 990", got)
	}
	st := env.state(t)
	if st.ChallengeCnt != 2 {
		t.Fatalf("challenge_cnt = %d, want 2", st.ChallengeCnt)
	}
}

func TestCardJumpSkipsStageTime(t *testing.T) {
	env := newTestEnv(t)
	fid := env.joinOnStage(t)
	id := env.startFight(t, fid, 2)

	report := mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
		"fid": fid, "id": id, "result": "win", "card_id": 8,
	}))
	if got := intAt(t, report, "win_points"); got != 0 {
		t.Fatalf("win_points = %d, want 0 for card 8", got)
	}
	if got := intAt(t, report, "renqi"); got != 0 {
		t.Fatalf("renqi = %d, want 0", got)
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/fight", map[string]any{
		"fid": fid, "type": 3,
	}))

	jump := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight", nil))
	if got := intAt(t, jump, "current_cnt"); got != 1 {
		t.Fatalf("jump current_cnt = %d, want 1", got)
	}
	times := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times", nil))
	if got := intAt(t, times, "fight_times"); got != 1 {
		t.Fatalf("fight_times = %d, want 1 (jump does not count)", got)
	}
	st := env.state(t)
	if st.JumpPending || st.CardPass != 0 || !st.Canceled {
		t.Fatalf("jump state = pending %v pass %d canceled %v", st.JumpPending, st.CardPass, st.Canceled)
	}
}
