package biwu

import (
	"net/http"
	"strings"
	"testing"
)

func TestJoinFightReportFlow(t *testing.T) {
	env := newTestEnv(t)

	times := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times2", nil))
	if got := intAt(times, "fight_times"); got != 5 {
		t.Fatalf("fight_times = %d, want 5", got)
	}
	if got := intAt(times, "current_cnt"); got != 0 {
		t.Fatalf("current_cnt = %d, want 0", got)
	}

	join := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil))
	if got := intAt(join, "fid"); got <= 0 {
		t.Fatalf("fid = %d, want positive", got)
	}
	if got := intAt(join, "current_cnt"); got != 1 {
		t.Fatalf("current_cnt = %d, want 1", got)
	}
	if got := intAt(join, "renqi"); got != 0 {
		t.Fatalf("renqi = %d, want 0", got)
	}
	if got := env.yuanbao(t); got != 980 {
		t.Fatalf("yuanbao after join = %d, want 980", got)
	}
	fid := intAt(join, "fid")

	// 已在上台状态时重复 join 必须回放同一个 fid, 不再扣元宝。
	again := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil))
	if got := intAt(again, "fid"); got != fid {
		t.Fatalf("second join fid = %d, want %d", got, fid)
	}
	if got := env.yuanbao(t); got != 980 {
		t.Fatalf("yuanbao after repeated join = %d, want 980", got)
	}

	fight := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight2/2", map[string]any{"fid": fid}))
	id := intAt(fight, "id")
	if id <= 0 {
		t.Fatalf("fight id = %d, want positive", id)
	}
	if got := intAt(fight, "win_points"); got != 26 {
		t.Fatalf("win_points = %d, want 26", got)
	}
	user, ok := fight["user"].(map[string]any)
	if !ok || stringAt(user, "name") == "" {
		t.Fatalf("user = %v, want opponent object with name", fight["user"])
	}
	if stringAt(user, "sex") != "男" && stringAt(user, "sex") != "女" {
		t.Fatalf("opponent sex = %q, want 男/女", stringAt(user, "sex"))
	}
	if got := intAt(fight, "current_cnt"); got != 1 {
		t.Fatalf("current_cnt = %d, want 1", got)
	}

	report := mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result2", map[string]any{
		"fid": fid, "id": id, "result": "win", "oneWin": 1,
	}))
	// 22+4*1 = 26 基础分, 一回合内获胜 +17。
	if got := intAt(report, "win_points"); got != 43 {
		t.Fatalf("win_points = %d, want 43", got)
	}
	if got := intAt(report, "win_times"); got != 1 {
		t.Fatalf("win_times = %d, want 1", got)
	}
	if got := intAt(report, "renqi"); got != 43 {
		t.Fatalf("renqi = %d, want 43", got)
	}
	if got := intAt(report, "stage_renqi"); got != 43 {
		t.Fatalf("stage_renqi = %d, want 43", got)
	}
	if got := intAt(report, "today_max_point"); got != 43 {
		t.Fatalf("today_max_point = %d, want 43", got)
	}

	// 同一场结果的重试在 10 秒内必须原样回放, 不再加人气。
	replay := mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result2", map[string]any{
		"fid": fid, "id": id, "result": "win", "oneWin": 1,
	}))
	if got := intAt(replay, "win_points"); got != 43 {
		t.Fatalf("replayed win_points = %d, want 43", got)
	}
	if got := env.state(t).WeekRenqi; got != 43 {
		t.Fatalf("week renqi after replay = %d, want 43", got)
	}

	times = mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times2", nil))
	if got := intAt(times, "fight_times"); got != 4 {
		t.Fatalf("fight_times = %d, want 4", got)
	}
	if got := intAt(times, "current_cnt"); got != 1 {
		t.Fatalf("current_cnt = %d, want 1", got)
	}

	out := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_out_fight_stage", nil))
	if got := intAt(out, "today_max_point"); got < 43 {
		t.Fatalf("today_max_point = %d, want >= 43", got)
	}
	st := env.state(t)
	if st.OnStage {
		t.Fatal("still on stage after get_out_fight_stage")
	}
}

func TestJoinTimesExhausted(t *testing.T) {
	env := newTestEnv(t)
	env.updateState(t, func(st *state) {
		st.TimesUsed = 5
		st.OnStage = false
		st.FID = 0
	})
	before := env.yuanbao(t)

	response := env.call(t, http.MethodPost, "/api/v5/join_fight2", nil)
	message := mustErr(t, response, 1)
	if !strings.Contains(message, "次数") {
		t.Fatalf("errmsg = %q, want 次数用尽提示", message)
	}
	if got := env.yuanbao(t); got != before {
		t.Fatalf("yuanbao changed on rejected join: %d -> %d", before, got)
	}
	if got := env.state(t).TimesUsed; got != 5 {
		t.Fatalf("times_used = %d, want 5", got)
	}
}

func TestJoinInsufficientYuanbao(t *testing.T) {
	env := newTestEnvWith(t, seededRoleDoc, 0)

	response := env.call(t, http.MethodPost, "/api/v5/join_fight2", nil)
	message := mustErr(t, response, 1)
	if !strings.Contains(message, "元宝不足") {
		t.Fatalf("errmsg = %q, want 元宝不足", message)
	}
	st := env.state(t)
	if st.TimesUsed != 0 || st.OnStage {
		t.Fatalf("state after failed join = used %d onstage %v, want 0/false", st.TimesUsed, st.OnStage)
	}
}

func TestRewardClaimRepeat(t *testing.T) {
	env := newTestEnv(t)
	mustErr(t, env.call(t, http.MethodGet, "/api/v5/get_fight_reward_list", nil), 1)

	env.updateState(t, func(st *state) {
		st.WeekRenqi = 6500
		st.HistoryRenqi = 6500
		st.LastWeekRenqi = 6500
		st.LastWeekSort = 50
		st.LastSort = 50
		st.TodayMaxPoint = 6500
	})

	list := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_reward_list", nil))
	if got := intAt(list, "money"); got != 50000 {
		t.Fatalf("money = %d, want 50000", got)
	}
	if got := intAt(list, "last_renqi"); got != 6500 {
		t.Fatalf("last_renqi = %d, want 6500", got)
	}
	danyao, ok := list["danyao"].(map[string]any)
	if !ok || intAt(danyao, "jiu106") != 1 {
		t.Fatalf("danyao = %v, want jiu106:1", list["danyao"])
	}
	if reward := stringAt(list, "reward"); !strings.Contains(reward, "HIW碎银DWT:50000") {
		t.Fatalf("reward = %q, want silver line", reward)
	}

	claim := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_fight_reward", map[string]any{"trans_id": "t-1"}))
	rewardList, ok := claim["reward_list"].([]any)
	if !ok || len(rewardList) != 3 {
		t.Fatalf("reward_list = %v, want 3 lines", claim["reward_list"])
	}
	if got := intAt(claim, "renqi"); got != 6500 {
		t.Fatalf("claim renqi = %d, want 6500", got)
	}
	role := env.role(t)
	if got := role.Currency("money"); got != 51000 {
		t.Fatalf("money = %d, want 51000", got)
	}
	if got := role.ItemCount("jiu106"); got != 1 {
		t.Fatalf("jiu106 = %d, want 1", got)
	}

	// 同一 trans_id 重放: 成功但不重复发奖。
	replay := mustData(t, env.call(t, http.MethodPost, "/api/v5/get_fight_reward", map[string]any{"trans_id": "t-1"}))
	if got := intAt(replay, "renqi"); got != 6500 {
		t.Fatalf("replay renqi = %d, want 6500", got)
	}
	if got := env.role(t).Currency("money"); got != 51000 {
		t.Fatalf("money after replay = %d, want 51000", got)
	}
	if got := env.role(t).ItemCount("jiu106"); got != 1 {
		t.Fatalf("jiu106 after replay = %d, want 1", got)
	}

	// 换一个 trans_id 再领必须被拒。
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/get_fight_reward", map[string]any{"trans_id": "t-2"}), 1)
	if got := env.role(t).Currency("money"); got != 51000 {
		t.Fatalf("money after second claim = %d, want 51000", got)
	}

	// 已领取后奖励列表也回 errcode 1。
	mustErr(t, env.call(t, http.MethodGet, "/api/v5/get_fight_reward_list", nil), 1)

	// 缺少 trans_id 是官方 -1 invalid param。
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/get_fight_reward", nil), -1)
}

func TestWatchFlow(t *testing.T) {
	env := newTestEnv(t)

	mustData(t, env.call(t, http.MethodGet, "/api/v5/can_watch_fight", nil))

	watch := mustData(t, env.call(t, http.MethodPost, "/api/v5/watch_fight", nil))
	fid := intAt(watch, "fid")
	if fid <= 0 {
		t.Fatalf("watch fid = %d, want positive", fid)
	}
	if got := intAt(watch, "expired_time") - intAt(watch, "current_time"); got != 7200 {
		t.Fatalf("watch window = %d, want 7200", got)
	}

	// 正在观战时 can_watch_fight 回 errcode 2 + fid。
	busy := env.call(t, http.MethodGet, "/api/v5/can_watch_fight", nil)
	mustErr(t, busy, 2)
	busyData, ok := busy["data"].(map[string]any)
	if !ok || intAt(busyData, "fid") != fid {
		t.Fatalf("busy data = %v, want fid %d", busy["data"], fid)
	}

	start := intAt(watch, "current_time")
	unwatch := mustData(t, env.call(t, http.MethodPost, "/api/v5/unwatch_fight", map[string]any{
		"fid": fid, "unwatch_time": start + 3600,
	}))
	if len(unwatch) == 0 {
		t.Fatal("unwatch returned empty data")
	}
	if got := env.state(t).Watch.Seconds; got != 3600 {
		t.Fatalf("watch seconds = %d, want 3600", got)
	}
	mustData(t, env.call(t, http.MethodGet, "/api/v5/can_watch_fight", nil))

	env.updateState(t, func(st *state) {
		st.Watch.Active = false
		st.Watch.Seconds = 28801
	})
	message := mustErr(t, env.call(t, http.MethodGet, "/api/v5/can_watch_fight", nil), 1)
	if !strings.Contains(message, "8个小时") {
		t.Fatalf("errmsg = %q, want 8小时提示", message)
	}
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/watch_fight", nil), 3)
}

func TestBoardAndRank(t *testing.T) {
	env := newTestEnv(t)
	env.updateState(t, func(st *state) {
		st.WeekRenqi = 200000
		st.HistoryRenqi = 200000
		st.LastSort = 1
	})

	week := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_board/2", nil))
	body, ok := week["body"].(map[string]any)
	if !ok {
		t.Fatalf("body = %v, want object", week["body"])
	}
	list, ok := body["list"].([]any)
	if !ok || len(list) != 10 {
		t.Fatalf("list = %v, want 10 rows", body["list"])
	}
	mine, ok := body["mine"].(map[string]any)
	if !ok {
		t.Fatalf("mine = %v, want object", body["mine"])
	}
	if got := stringAt(mine, "name"); got != "测试侠客" {
		t.Fatalf("mine.name = %q, want 测试侠客", got)
	}
	dsc := stringAt(mine, "dsc")
	if !strings.HasPrefix(dsc, "人") || strings.TrimPrefix(dsc, "人") != "200000" {
		t.Fatalf("mine.dsc = %q, want 人200000", dsc)
	}
	if got := intAt(mine, "sort"); got != 1 {
		t.Fatalf("mine.sort = %d, want 1", got)
	}
	if got := intAt(body, "renqi"); got != 200000 {
		t.Fatalf("body.renqi = %d, want 200000", got)
	}

	history := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_board/1", nil))
	historyBody := history["body"].(map[string]any)
	if got := len(historyBody["list"].([]any)); got != 10 {
		t.Fatalf("history rows = %d, want 10", got)
	}

	record := env.call(t, http.MethodGet, "/api/v5/get_fight_board/3", nil)
	if got := intAt(record, "errcode"); got != 0 {
		t.Fatalf("board/3 errcode = %d, want 0", got)
	}
	values, ok := record["data"].([]any)
	if !ok || len(values) != 2 {
		t.Fatalf("board/3 data = %v, want [rank, people]", record["data"])
	}
	if values[0].(float64) != 1 {
		t.Fatalf("board/3 rank = %v, want 1", values[0])
	}
	if values[1].(float64) < 11 {
		t.Fatalf("board/3 people = %v, want >= 11", values[1])
	}

	mustErr(t, env.call(t, http.MethodGet, "/api/v5/get_fight_board/9", nil), -1)
}

func TestReadAndUtilityEndpoints(t *testing.T) {
	env := newTestEnv(t)

	msg := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_msg2", nil))
	msgs, ok := msg["watch_msg"].([]any)
	if !ok || len(msgs) != 6 {
		t.Fatalf("watch_msg = %v, want 6 messages", msg["watch_msg"])
	}
	first, _ := msgs[0].(map[string]any)
	if stringAt(first, "msg") == "" {
		t.Fatalf("first message = %v, want msg", msgs[0])
	}
	if got := intAt(msg, "watch_cnt"); got < 50 {
		t.Fatalf("watch_cnt = %d, want >= 50", got)
	}

	challenge := env.call(t, http.MethodGet, "/api/v5/get_chanllenge_msg", nil)
	if got := intAt(challenge, "errcode"); got != 0 {
		t.Fatalf("challenge errcode = %d, want 0", got)
	}
	lines, ok := challenge["data"].([]any)
	if !ok || len(lines) != 6 {
		t.Fatalf("challenge data = %v, want 6 strings", challenge["data"])
	}

	up := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_yuanbao/1", nil))
	if got := intAt(up, "yuanbao"); got != 20 {
		t.Fatalf("up cost = %d, want 20", got)
	}
	challengeCost := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_yuanbao/2", nil))
	if got := intAt(challengeCost, "yuanbao"); got != 10 {
		t.Fatalf("challenge cost = %d, want 10", got)
	}
	mustErr(t, env.call(t, http.MethodGet, "/api/v5/get_fight_yuanbao/9", nil), -1)

	notice := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_reward_notice", nil))
	if !strings.Contains(stringAt(notice, "notice"), "宗师组") {
		t.Fatalf("notice = %q, want 宗师组", stringAt(notice, "notice"))
	}

	mustData(t, env.call(t, http.MethodGet, "/api/v5/add_record/lunjian_90_0", nil))
	if got := env.state(t).Records["lunjian_90_0"]; got != 1 {
		t.Fatalf("record count = %d, want 1", got)
	}

	join := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil))
	fid := intAt(join, "fid")
	card := mustData(t, env.call(t, http.MethodPost, "/api/v5/use_fight_card", map[string]any{
		"fid": fid, "id": 1, "card_id": 8,
	}))
	if got := intAt(card, "card_id"); got != 8 {
		t.Fatalf("card_id = %d, want 8", got)
	}
	st := env.state(t)
	if st.CardUsed != 1 || !st.JumpPending {
		t.Fatalf("card state = used %d pending %v, want 1/true", st.CardUsed, st.JumpPending)
	}
}

func TestFightFarewellAndChallenge(t *testing.T) {
	env := newTestEnv(t)
	fid, id := env.joinAndFight(t)

	// 输掉第一场后, 挑战复用上次对手, 第一次免费。
	lost := mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result2", map[string]any{
		"fid": fid, "id": id, "result": "lose",
	}))
	if got := intAt(lost, "lose_points"); got != 0 {
		t.Fatalf("lose_points = %d, want 0", got)
	}
	before := env.yuanbao(t)

	challenge := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight2/4", map[string]any{"fid": fid}))
	challengeID := intAt(challenge, "id")
	if challengeID <= 0 {
		t.Fatalf("challenge id = %d, want positive", challengeID)
	}
	if got := env.yuanbao(t); got != before {
		t.Fatalf("first challenge charged yuanbao: %d -> %d", before, got)
	}

	mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result2", map[string]any{
		"fid": fid, "id": challengeID, "result": "win",
	}))
	second := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight2/4", map[string]any{"fid": fid}))
	secondID := intAt(second, "id")
	if secondID <= 0 {
		t.Fatalf("second challenge id = %d, want positive", secondID)
	}
	if got := env.yuanbao(t); got != before-10 {
		t.Fatalf("second challenge yuanbao = %d, want %d", got, before-10)
	}
	mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result2", map[string]any{
		"fid": fid, "id": secondID, "result": "cancel",
	}))

	// 告辞返回并结算周人气。
	farewell := env.call(t, http.MethodPost, "/api/v5/fight2/3", map[string]any{"fid": fid})
	if got := intAt(farewell, "errcode"); got != 0 {
		t.Fatalf("farewell errcode = %d, want 0", got)
	}
	data, ok := farewell["data"].(map[string]any)
	if !ok {
		t.Fatalf("farewell data = %v, want object", farewell["data"])
	}
	if got := intAt(data, "week_renqi"); got < 0 {
		t.Fatalf("week_renqi = %d, want >= 0", got)
	}
	if env.state(t).OnStage {
		t.Fatal("still on stage after farewell")
	}
}

func TestFiveJoinsThenExhausted(t *testing.T) {
	env := newTestEnv(t)
	for i := range 5 {
		join := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil))
		fid := intAt(join, "fid")
		if got := intAt(join, "current_cnt"); got != 1 {
			t.Fatalf("join %d current_cnt = %d, want 1", i+1, got)
		}
		// 每次下台, 第六次上台才会走到次数耗尽分支。
		farewell := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight2/3", map[string]any{"fid": fid}))
		if len(farewell) == 0 {
			t.Fatalf("farewell %d returned empty data", i+1)
		}
	}
	st := env.state(t)
	if st.TimesUsed != 5 {
		t.Fatalf("times_used = %d, want 5", st.TimesUsed)
	}
	if got := env.yuanbao(t); got != 900 {
		t.Fatalf("yuanbao = %d, want 900", got)
	}
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil), 1)
	if got := env.yuanbao(t); got != 900 {
		t.Fatalf("yuanbao after rejected join = %d, want 900", got)
	}
}
