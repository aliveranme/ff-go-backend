package biwu

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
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

func TestBoardAndMatchUseLocalParticipant(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	const opponentAccount = "biwu-peer"
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: opponentAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(`{"userid":42,"name":"论剑乙","sex":"女","qi":4000,"money":5000}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.module.Service().Watch(t.Context(), opponentAccount, testUserID); err != nil {
		t.Fatal(err)
	}
	if err := env.roles.Update(t.Context(), opponentAccount, testUserID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.WeekRenqi = 125
		return saveState(role, st)
	}); err != nil {
		t.Fatal(err)
	}

	week := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_board/2", nil))
	body, ok := week["body"].(map[string]any)
	if !ok {
		t.Fatalf("board body = %v, want object", week["body"])
	}
	list, ok := body["list"].([]any)
	if !ok || len(list) != 1 || intAt(body, "sort") != 2 {
		t.Fatalf("board body = %v, want one opponent and rank 2", body)
	}
	row, ok := list[0].(map[string]any)
	if !ok || stringAt(row, "name") != "论剑乙" || intAt(row, "renqi") != 125 || intAt(row, "userid") == testUserID {
		t.Fatalf("local board row = %v", list[0])
	}
	joined := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil))
	match := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight2/2", map[string]any{"fid": intAt(joined, "fid")}))
	user, ok := match["user"].(map[string]any)
	if !ok || stringAt(user, "userType") != "match_user" || stringAt(user, "name") != "论剑乙" {
		t.Fatalf("local match opponent = %v", match["user"])
	}
	if intAt(user, "userid") == testUserID || intAt(user, "qi") != 4000 || user["money"] != nil {
		t.Fatalf("opponent snapshot has the wrong identity or fields: %v", user)
	}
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

func TestLocalFightFeedsSurviveRestart(t *testing.T) {
	t.Parallel()
	const spectatorAccount = "local-spectator"
	const outsiderAccount = "local-outsider"
	const challengePath = "/api/v5/get_chanllenge_msg"
	path := filepath.Join(t.TempDir(), "legacy-feeds.db")
	clock := newFakeClock()
	var firstMessage string
	var reportParams map[string]any
	if !t.Run("record the two versions", func(t *testing.T) {
		env := openTestEnv(t, path, clock)
		env.seed(t, seededRoleDoc, 1000)
		for accountID, name := range map[string]string{spectatorAccount: "观战侠客", outsiderAccount: "旁观角色"} {
			if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
				AccountID: accountID, UserID: testUserID, SlotIndex: 1,
				Document: []byte(`{"userid":42,"name":"` + name + `"}`),
			}); err != nil {
				t.Fatal(err)
			}
		}
		for _, route := range []string{"/api/v5/get_fight_msg", "/api/v5/get_fight_msg2"} {
			feed := mustData(t, env.call(t, http.MethodGet, route, nil))
			if recent := feedMessages(t, feed); len(recent) != 0 || intAt(feed, "watch_cnt") != 0 {
				t.Fatalf("fresh feed %s: %v", route, feed)
			}
		}
		mustData(t, env.callAs(t, spectatorAccount, http.MethodPost, "/api/v5/watch_fight", nil))
		oldJoin := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight", nil))
		oldFID := intAt(oldJoin, "fid")
		oldMatch := mustData(t, env.call(t, http.MethodPost, "/api/v5/fight/2", map[string]any{"fid": oldFID}))
		oldOpponent, ok := oldMatch["user"].(map[string]any)
		if !ok || stringAt(oldOpponent, "name") == "" {
			t.Fatalf("v1 local fight opponent = %v", oldMatch["user"])
		}
		firstMessage = "测试侠客在擂台上战胜了" + stringAt(oldOpponent, "name") + "。"
		mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result", map[string]any{
			"fid": oldFID, "id": intAt(oldMatch, "id"), "result": "win",
		}))
		fid, id := env.joinAndFight(t)
		reportParams = map[string]any{"fid": fid, "id": id, "result": "lose"}
		mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result2", reportParams))
	}) {
		return
	}

	const secondMessage = "测试侠客在擂台上负于观战侠客。"
	if !t.Run("read shared and targeted reports after restart", func(t *testing.T) {
		env := openTestEnv(t, path, clock)
		mustData(t, env.call(t, http.MethodPost, "/api/v5/report_fight_result2", reportParams))
		for _, route := range []string{"/api/v5/get_fight_msg", "/api/v5/get_fight_msg2"} {
			feed := mustData(t, env.call(t, http.MethodGet, route, nil))
			expected := []string{secondMessage, firstMessage}
			if recent := feedMessages(t, feed); !slices.Equal(recent, expected) || intAt(feed, "watch_cnt") != 1 {
				t.Fatalf("feed %s after reopen/replay = %v, want messages %v and one active spectator", route, feed, expected)
			}
		}
		for _, accountID := range []string{testAccount, outsiderAccount, spectatorAccount} {
			response := env.callAs(t, accountID, http.MethodGet, challengePath, nil)
			data, ok := response["data"].([]any)
			if !ok || intAt(response, "errcode") != 0 {
				t.Fatalf("challenge feed for %q did not return an array: %v", accountID, response)
			}
			if accountID == spectatorAccount {
				if len(data) != 1 || data[0] != secondMessage {
					t.Fatalf("spectator's unread results = %v", data)
				}
			} else if len(data) != 0 {
				t.Fatalf("account %q received another role's challenge: %v", accountID, data)
			}
		}
	}) {
		return
	}

	t.Run("read state and watch expiry survive restart", func(t *testing.T) {
		clock.Advance(3 * time.Hour)
		env := openTestEnv(t, path, clock)
		response := env.callAs(t, spectatorAccount, http.MethodGet, challengePath, nil)
		if data, ok := response["data"].([]any); !ok || len(data) != 0 || intAt(response, "errcode") != 0 {
			t.Fatalf("consumed result returned after another reopen: %v", response)
		}
		feed := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_msg2", nil))
		if intAt(feed, "watch_cnt") != 0 || len(feedMessages(t, feed)) != 2 {
			t.Fatalf("watch expiration should leave history intact: %v", feed)
		}
	})
}

func feedMessages(t *testing.T, data map[string]any) []string {
	t.Helper()
	rows, ok := data["watch_msg"].([]any)
	if !ok {
		t.Fatalf("watch_msg = %v, want array", data["watch_msg"])
	}
	messages := make([]string, 0, len(rows))
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok || stringAt(row, "msg") == "" {
			t.Fatalf("watch_msg row = %v, want an object with a message", raw)
		}
		messages = append(messages, stringAt(row, "msg"))
	}
	return messages
}

func TestReadAndUtilityEndpoints(t *testing.T) {
	env := newTestEnv(t)

	msg := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_msg2", nil))
	msgs, ok := msg["watch_msg"].([]any)
	if !ok || len(msgs) != 0 {
		t.Fatalf("watch_msg = %v, want empty array before the first report", msg["watch_msg"])
	}
	if got := intAt(msg, "watch_cnt"); got != 0 {
		t.Fatalf("watch_cnt = %d, want zero active spectators", got)
	}

	challenge := env.call(t, http.MethodGet, "/api/v5/get_chanllenge_msg", nil)
	if got := intAt(challenge, "errcode"); got != 0 {
		t.Fatalf("challenge errcode = %d, want 0", got)
	}
	lines, ok := challenge["data"].([]any)
	if !ok || len(lines) != 0 {
		t.Fatalf("challenge data = %v, want empty array before the first incoming result", challenge["data"])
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

// 周切换按上一周最终榜单固化名次，不再把缺失的 last_sort 默认为第 1。
func TestWeeklyRollSettlesFinalRank(t *testing.T) {
	env := newTestEnv(t)
	oldWeek := gameWeek(env.clock.Now().AddDate(0, 0, -7))
	var old state
	old.Week = oldWeek
	old.WeekRenqi = 1300
	env.updateState(t, func(st *state) {
		st.Week = oldWeek
		st.WeekRenqi = 1300
		st.HistoryRenqi = 1300
		st.LastSort = 0
		st.LastWeekRenqi = 0
		st.LastWeekSort = 0
		st.Reward = rewardState{Danyao: map[string]int64{}}
	})
	entries := env.module.service.ranking(&old, testUserID, 2, nil)
	wantRank := rankOf(1300, entries)
	if wantRank <= 1 {
		t.Fatalf("test fixture expected rank > 1, got %d", wantRank)
	}

	data := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_reward_list", nil))
	if got := intAt(data, "last_sort"); got != wantRank {
		t.Fatalf("last_sort = %d, want final rank %d (not default 1)", got, wantRank)
	}
	if got := intAt(data, "last_renqi"); got != 1300 {
		t.Fatalf("last_renqi = %d, want 1300", got)
	}
	st := env.state(t)
	if st.LastWeekSort != wantRank {
		t.Fatalf("persisted last_week_sort = %d, want %d", st.LastWeekSort, wantRank)
	}
}

// 没有上一周记录的新号即使本周人气很高也不能按第 1 名领上周奖励。
func TestNoLastWeekRewardRejected(t *testing.T) {
	env := newTestEnv(t)
	env.updateState(t, func(st *state) {
		st.WeekRenqi = 20000
		st.HistoryRenqi = 20000
		st.LastWeekRenqi = 0
		st.LastWeekSort = 0
		st.LastSort = 1
	})
	mustErr(t, env.call(t, http.MethodGet, "/api/v5/get_fight_reward_list", nil), 1)
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/get_fight_reward", map[string]any{"trans_id": "t-x"}), 1)
}

// 已固化的上周记录缺少名次时按实际垫底处理，不能默认第 1。
func TestMissingLastWeekSortUsesBottom(t *testing.T) {
	env := newTestEnv(t)
	env.updateState(t, func(st *state) {
		st.WeekRenqi = 0
		st.LastWeekRenqi = 1300
		st.LastWeekSort = 0
		st.LastSort = 0
	})
	local := []localParticipant{}
	entries := env.module.service.ranking(newStateForTest(env, t), testUserID, 2, local)
	bottom := int64(len(entries) + 1)
	data := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_reward_list", nil))
	if got := intAt(data, "last_sort"); got != bottom {
		t.Fatalf("last_sort = %d, want bottom %d", got, bottom)
	}
	if bottom <= 1 {
		t.Fatalf("bottom = %d, want > 1", bottom)
	}
}

func newStateForTest(_ *testEnv, _ *testing.T) *state {
	st := defaultState()
	st.Week = gameWeek(time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local))
	return &st
}

func TestCanWatchClosedAt23(t *testing.T) {
	env := newTestEnv(t)
	env.clock.Advance(11 * time.Hour) // Wednesday 23:00
	response := env.call(t, http.MethodGet, "/api/v5/can_watch_fight", nil)
	message := mustErr(t, response, 6)
	if !strings.Contains(message, "关闭") {
		t.Fatalf("errmsg = %q, want closure message", message)
	}
}

func TestGameWeekWednesdayFiveAMBoundary(t *testing.T) {
	before := time.Date(2026, 12, 23, 4, 59, 0, 0, time.Local)
	after := time.Date(2026, 12, 23, 5, 0, 0, 0, time.Local)
	if gameWeek(before) == gameWeek(after) {
		t.Fatalf("gameWeek %s and %s share key %q, want rollover at Wednesday 05:00",
			before, after, gameWeek(after))
	}
	if gameWeek(time.Date(2026, 12, 23, 23, 30, 0, 0, time.Local)) != gameWeek(after) {
		t.Fatal("gameWeek must not roll over on Wednesday afternoon")
	}
	if gameWeek(time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)) != gameWeek(before) {
		t.Fatal("Tuesday must belong to the week that started the previous Wednesday")
	}
}

func TestJoinClosedAt23AndDailyResetAt0500(t *testing.T) {
	env := newTestEnv(t)
	first := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil))
	fid := intAt(first, "fid")

	// 周三 23:00: 次数仍是同一游戏日的 4 次, 但不能再上台/邀战/挑战/观战。
	env.clock.Advance(11 * time.Hour)
	times := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times2", nil))
	if got := intAt(times, "fight_times"); got != 4 {
		t.Fatalf("fight_times at 23:00 = %d, want 4 (same game day)", got)
	}
	before := env.yuanbao(t)
	if message := mustErr(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil), 6); !strings.Contains(message, "关闭") {
		t.Fatalf("join at 23:00 errmsg = %q, want closure message", message)
	}
	if got := env.yuanbao(t); got != before {
		t.Fatalf("yuanbao changed on closed join: %d -> %d", before, got)
	}
	if got := env.state(t).TimesUsed; got != 1 {
		t.Fatalf("times_used after closed join = %d, want 1", got)
	}
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/fight2/2", map[string]any{"fid": fid}), 6)
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/fight2/4", map[string]any{"fid": fid}), 6)
	mustErr(t, env.call(t, http.MethodPost, "/api/v5/watch_fight", nil), 6)
	mustErr(t, env.call(t, http.MethodGet, "/api/v5/can_watch_fight", nil), 6)
	// 告辞不受 23 点封盘限制。
	mustData(t, env.call(t, http.MethodPost, "/api/v5/fight2/3", map[string]any{"fid": fid}))

	// 0 点重新开放但游戏日仍在 05:00 才换, 因此 00:00 上台仍记在旧游戏日。
	env.clock.Advance(time.Hour)
	mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil))
	times = mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times2", nil))
	if got := intAt(times, "fight_times"); got != 3 {
		t.Fatalf("fight_times at 00:00 = %d, want 3 (still same game day)", got)
	}
	env.clock.Advance(5 * time.Hour)
	joined := mustData(t, env.call(t, http.MethodPost, "/api/v5/join_fight2", nil))
	if got := intAt(joined, "current_cnt"); got != 1 {
		t.Fatalf("current_cnt after 05:00 reset = %d, want 1", got)
	}
	if got := env.state(t).TimesUsed; got != 1 {
		t.Fatalf("times_used after 05:00 reset = %d, want 1", got)
	}
	times = mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times2", nil))
	if got := intAt(times, "fight_times"); got != 4 {
		t.Fatalf("fight_times after new join = %d, want 4", got)
	}
}

func TestLegacyWednesdayMidnightWeekKeyDoesNotDoubleRoll(t *testing.T) {
	env := newTestEnv(t)
	// 模拟旧版在周三 01:00 已按 00:00 周界滚过一周的存档。
	env.updateState(t, func(st *state) {
		st.Week = "20261223"
		st.WeekRenqi = 0
		st.LastWeekRenqi = 1300
		st.LastWeekSort = 7
		st.Day = "20261223"
		st.Reward = rewardState{Danyao: map[string]int64{}}
	})
	env.clock.mu.Lock()
	env.clock.now = time.Date(2026, 12, 23, 1, 0, 0, 0, time.Local)
	env.clock.mu.Unlock()

	mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times2", nil))
	st := env.state(t)
	if st.LastWeekRenqi != 1300 || st.LastWeekSort != 7 {
		t.Fatalf("legacy rollover overwritten at 01:00: last=%d/%d", st.LastWeekRenqi, st.LastWeekSort)
	}
	if st.Week != "20261223" {
		t.Fatalf("week key rewritten to %q, want legacy key kept until 05:00", st.Week)
	}
	env.clock.mu.Lock()
	env.clock.now = time.Date(2026, 12, 23, 5, 0, 0, 0, time.Local)
	env.clock.mu.Unlock()
	mustData(t, env.call(t, http.MethodGet, "/api/v5/get_fight_times2", nil))
	st = env.state(t)
	if st.LastWeekRenqi != 1300 || st.LastWeekSort != 7 {
		t.Fatalf("legacy rollover overwritten at 05:00: last=%d/%d", st.LastWeekRenqi, st.LastWeekSort)
	}
}
