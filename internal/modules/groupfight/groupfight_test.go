package groupfight

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestModuleContract(t *testing.T) {
	env := newTestEnv(t, 0, 42)
	if got := env.module.Name(); got != "groupfight" {
		t.Fatalf("Name() = %q, want groupfight", got)
	}
	if env.module.Migrations() == nil {
		t.Fatal("Migrations() omitted the room and notice schema")
	}
	want := map[string]bool{
		"POST /api/v5/fight_process":        false,
		"GET /api/v5/join_room":             false,
		"GET /api/v5/get_roomsort":          false,
		"POST /api/v5/buy_buff":             false,
		"POST /api/v5/point_exchange":       false,
		"GET /api/v5/get_exshop_info":       false,
		"GET /api/v5/get_group_reward_list": false,
		"POST /api/v5/refresh_group_reward": false,
		"GET /api/v5/choose_promotion":      false,
		"GET /api/v5/cron_add_jiubuff":      false,
		"GET /api/v5/cron_gen_group_reward": false,
	}
	patterns := env.module.OfficialPatterns()
	if len(patterns) != len(want) {
		t.Fatalf("OfficialPatterns() has %d entries, want %d: %v", len(patterns), len(want), patterns)
	}
	for _, pattern := range patterns {
		if _, ok := want[pattern]; !ok {
			t.Fatalf("unexpected pattern %q", pattern)
		}
		want[pattern] = true
	}
	for pattern, seen := range want {
		if !seen {
			t.Fatalf("missing pattern %q", pattern)
		}
	}
}

func TestJoinRoomAndBoard(t *testing.T) {
	env := newTestEnv(t, 0, 42, 43)

	first := env.join(t, 42)
	room := objectAt(t, first, "room")
	roomID := stringAt(room, "room_id")
	if roomID == "" || roomID == "0" {
		t.Fatalf("room_id = %q, want a real room", roomID)
	}
	user := objectAt(t, first, "user")
	if got := stringAt(user, "room_id"); got != roomID {
		t.Fatalf("user.room_id = %q, want %q", got, roomID)
	}
	if got := intAt(user, "sid"); got != 1 {
		t.Fatalf("user.sid = %d, want 1", got)
	}
	if got := listAt(t, first, "members"); len(got) != 1 {
		t.Fatalf("members = %v, want one member", got)
	}
	seg := objectAt(t, first, "seg_info")
	cur := objectAt(t, seg, "cur")
	if got := stringAt(cur, "seg_name"); got != "甲子" {
		t.Fatalf("seg_name = %q, want 甲子", got)
	}
	if got := intAt(seg, "max_continue_win"); got != 0 {
		t.Fatalf("max_continue_win = %d, want 0", got)
	}
	next := objectAt(t, seg, "next")
	if got := intAt(next, "seg_num"); got != 2 {
		t.Fatalf("next.seg_num = %d, want 2", got)
	}
	countTime := stringAt(first, "count_time")
	if _, err := time.Parse("2006-01-02 15:04:05", countTime); err != nil {
		t.Fatalf("count_time = %q, want a datetime string: %v", countTime, err)
	}

	second := env.join(t, 43)
	if got := stringAt(objectAt(t, second, "room"), "room_id"); got != roomID {
		t.Fatalf("second room_id = %q, want %q", got, roomID)
	}
	if got := listAt(t, second, "members"); len(got) != 2 {
		t.Fatalf("members = %v, want two members", got)
	}
	again := env.join(t, 42)
	if got := stringAt(objectAt(t, again, "room"), "room_id"); got != roomID {
		t.Fatalf("rejoin room_id = %q, want %q", got, roomID)
	}

	boardResponse := env.call(t, 42, http.MethodGet, "/api/v5/get_roomsort", nil)
	if _, ok := boardResponse["rand_t"]; !ok {
		t.Fatalf("response has no rand_t: %v", boardResponse)
	}
	board := mustData(t, boardResponse)
	if got := stringAt(objectAt(t, board, "room"), "room_id"); got != roomID {
		t.Fatalf("board room_id = %q, want %q", got, roomID)
	}
	userlist := listAt(t, board, "userlist")
	if len(userlist) != 2 {
		t.Fatalf("userlist = %v, want 2 entries", userlist)
	}
	firstEntry, ok := userlist[0].(map[string]any)
	if !ok {
		t.Fatalf("userlist[0] = %T, want object", userlist[0])
	}
	if got := intAt(firstEntry, "uid"); got != 42 {
		t.Fatalf("first uid = %d, want 42 (tie broken by uid)", got)
	}
	if got := intAt(firstEntry, "sort"); got != 1 {
		t.Fatalf("first sort = %d, want 1", got)
	}
	if _, ok := firstEntry["buffer"].(map[string]any); !ok {
		t.Fatalf("buffer = %T, want object", firstEntry["buffer"])
	}

	unjoined := newTestEnv(t, 0, 45)
	empty := mustData(t, unjoined.call(t, 45, http.MethodGet, "/api/v5/get_roomsort", nil))
	if _, ok := empty["room"].([]any); !ok {
		t.Fatalf("room = %T, want [] before join", empty["room"])
	}
	if _, ok := empty["userlist"].([]any); !ok {
		t.Fatalf("userlist = %T, want [] before join", empty["userlist"])
	}
}

func TestFightProcessWinLoseReplay(t *testing.T) {
	env := newTestEnv(t, 0, 42, 43, 44)
	env.join(t, 42)
	env.join(t, 43)
	env.join(t, 44)

	offline := mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "43",
		"action":     "startFight",
	}))
	if got := stringAt(offline, "name"); got != "侠客43" {
		t.Fatalf("offline name = %q, want 侠客43 (data = %v)", got, offline)
	}
	if _, ok := offline["buffer"].(map[string]any); !ok {
		t.Fatalf("offline buffer = %T, want object", offline["buffer"])
	}

	mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "43",
		"action":     "startFight",
		"off_line":   false,
	}))

	win := mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "43",
		"action":     "uploadFight",
		"ret":        "win",
		"off_line":   false,
	}))
	if !boolAt(win, "win") {
		t.Fatalf("win = false, want true (data = %v)", win)
	}
	if got := intAt(win, "point"); got != 100 {
		t.Fatalf("point = %d, want 100", got)
	}
	if got := intAt(win, "jiuchou"); got != 1 {
		t.Fatalf("jiuchou = %d, want 1", got)
	}
	if got := intAt(win, "wins_times"); got != 1 {
		t.Fatalf("wins_times = %d, want 1", got)
	}
	if got := stringAt(win, "opp_name"); got != "侠客43" {
		t.Fatalf("opp_name = %q, want 侠客43", got)
	}

	home := env.state(t, 42)
	if home.Points != 100 || home.Jiuchou != 2 || home.HomeFightTimes != 1 || home.HomeWinTimes != 1 {
		t.Fatalf("home state = %+v, want 100 points / 2 jiuchou / 1 fight / 1 win", home)
	}
	if home.ContinueWinTimes != 1 || home.ContinueWinTill6 != 1 {
		t.Fatalf("continue wins = %d/%d, want 1/1", home.ContinueWinTimes, home.ContinueWinTill6)
	}
	if len(home.Wins) != 1 || home.Wins[0] != 43 {
		t.Fatalf("wins = %v, want [43]", home.Wins)
	}
	if opponent := env.state(t, 43); opponent.Jiuchou != 0 {
		t.Fatalf("opponent jiuchou = %d, want 0", opponent.Jiuchou)
	}

	replay := mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "43",
		"action":     "uploadFight",
		"ret":        "win",
		"off_line":   false,
	}))
	if intAt(replay, "point") != 100 || intAt(replay, "jiuchou") != 1 {
		t.Fatalf("replay payload = %v, want original result", replay)
	}
	replayed := env.state(t, 42)
	if replayed.Points != 100 || replayed.Jiuchou != 2 || replayed.HomeFightTimes != 1 {
		t.Fatalf("replay changed state: %+v", replayed)
	}

	env.clock.Advance(61 * time.Second)
	lose := mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "44",
		"action":     "uploadFight",
		"ret":        "lose",
		"off_line":   false,
	}))
	if boolAt(lose, "win") {
		t.Fatalf("lose.win = true, want false")
	}
	if got := intAt(lose, "point"); got != 5 {
		t.Fatalf("lose point = %d, want 5", got)
	}
	afterLose := env.state(t, 42)
	if afterLose.Points != 105 || afterLose.HomeFightTimes != 2 || afterLose.ContinueWinTimes != 0 {
		t.Fatalf("after lose state = %+v", afterLose)
	}
	if opponent := env.state(t, 44); opponent.Points != 10 {
		t.Fatalf("losing opponent points = %d, want 10", opponent.Points)
	}

	cooldown := env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "44",
		"action":     "startFight",
		"off_line":   false,
	})
	if message := mustErr(t, cooldown, codeBusiness); message != "不能频繁挑战同一个对手，请三分钟之后再来" {
		t.Fatalf("cooldown message = %q", message)
	}

	env.updateState(t, 42, func(st *state) { st.HasFirstPromotion = 1 })
	promoted := env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "43",
		"action":     "startFight",
		"off_line":   false,
	})
	if message := mustErr(t, promoted, codeBusiness); message != "你已经晋级了，无法向其它玩家发起挑战" {
		t.Fatalf("promoted message = %q", message)
	}

	env.updateState(t, 42, func(st *state) { st.HasFirstPromotion = 0 })
	env.clock.Set(time.Date(2026, 12, 26, 3, 0, 0, 0, time.Local))
	stopped := env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "43",
		"action":     "startFight",
		"off_line":   false,
	})
	if message := mustErr(t, stopped, codeBusiness); message != "现在是休战时间，不能开战" {
		t.Fatalf("stop time message = %q", message)
	}

	bad := env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"action": "startFight",
	})
	if message := mustErr(t, bad, codeBusiness); message != "invalid param" {
		t.Fatalf("missing opponent message = %q", message)
	}

	badResult := env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "43",
		"action":     "uploadFight",
		"ret":        "draw",
	})
	if message := mustErr(t, badResult, codeBusiness); message != "wrong result type" {
		t.Fatalf("bad result message = %q", message)
	}

	unknownAction := env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "43",
		"action":     "dance",
	})
	if message := mustErr(t, unknownAction, codeBusiness); message != "went wrong" {
		t.Fatalf("unknown action message = %q", message)
	}
}

func TestGoldTimeFightPoints(t *testing.T) {
	env := newTestEnv(t, 0, 42, 43)
	env.join(t, 42)
	env.join(t, 43)
	env.clock.Set(time.Date(2026, 12, 23, 20, 30, 0, 0, time.Local))

	win := mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "43",
		"action":     "uploadFight",
		"ret":        "win",
		"off_line":   false,
	}))
	if got := intAt(win, "point"); got != 150 {
		t.Fatalf("gold time win point = %d, want 150", got)
	}
	if st := env.state(t, 42); st.Points != 150 {
		t.Fatalf("gold time state points = %d, want 150", st.Points)
	}
}

func TestBuyBuff(t *testing.T) {
	env := newTestEnv(t, 1000, 42)
	env.join(t, 42)

	mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/buy_buff", map[string]any{
		"buff_id": "wine_item01",
	}))
	if got := env.yuanbao(t); got != 900 {
		t.Fatalf("yuanbao = %d, want 900", got)
	}
	st := env.state(t, 42)
	if buff, ok := st.Buffs["wine_item01"]; !ok || buff.ExpiresAt <= env.clock.Now().Unix() {
		t.Fatalf("wine_item01 buff = %+v, want 8h expiry", st.Buffs)
	}

	board := mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/get_roomsort", nil))
	entry := listAt(t, board, "userlist")[0].(map[string]any)
	buffer := objectAt(t, entry, "buffer")
	if intAt(buffer, "wine_item01") <= 0 {
		t.Fatalf("buffer = %v, want wine_item01 ttl", buffer)
	}

	duplicate := env.call(t, 42, http.MethodPost, "/api/v5/buy_buff", map[string]any{
		"buff_id": "wine_item01",
	})
	if message := mustErr(t, duplicate, codeBusiness); message != "你当前已经有此特殊效果，无法购买" {
		t.Fatalf("duplicate message = %q", message)
	}

	unknown := env.call(t, 42, http.MethodPost, "/api/v5/buy_buff", map[string]any{
		"buff_id": "wine_item99",
	})
	if message := mustErr(t, unknown, codeBusiness); message != "购买出错" {
		t.Fatalf("unknown message = %q", message)
	}

	mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/buy_buff", map[string]any{
		"buff_id": "wine_item02",
	}))
	if got := env.yuanbao(t); got != 700 {
		t.Fatalf("yuanbao = %d, want 700", got)
	}

	env.updateState(t, 42, func(st *state) { st.HasFirstPromotion = 1 })
	promoted := env.call(t, 42, http.MethodPost, "/api/v5/buy_buff", map[string]any{
		"buff_id": "wine_item01",
	})
	if message := mustErr(t, promoted, codeBusiness); message != "你已经晋级了，无法购买特殊效果" {
		t.Fatalf("promoted message = %q", message)
	}

	poor := newTestEnv(t, 50, 42)
	poor.join(t, 42)
	insufficient := poor.call(t, 42, http.MethodPost, "/api/v5/buy_buff", map[string]any{
		"buff_id": "wine_item01",
	})
	if message := mustErr(t, insufficient, codeBusiness); message != "元宝不足" {
		t.Fatalf("insufficient message = %q", message)
	}
	if got := poor.yuanbao(t); got != 50 {
		t.Fatalf("poor yuanbao = %d, want 50 (unchanged)", got)
	}
}

func TestPointExchange(t *testing.T) {
	env := newTestEnv(t, 0, 42)
	env.join(t, 42)

	info := mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/get_exshop_info", nil))
	if got := intAt(info, "my_points"); got != 0 {
		t.Fatalf("my_points = %d, want 0", got)
	}
	goods := objectAt(t, info, "goods")
	item := objectAt(t, goods, "jingmai104")
	if got := intAt(item, "times"); got != 3 {
		t.Fatalf("jingmai104 times = %d, want 3", got)
	}
	if got := intAt(item, "point"); got != 100 {
		t.Fatalf("jingmai104 point = %d, want 100", got)
	}

	insufficient := env.call(t, 42, http.MethodPost, "/api/v5/point_exchange", map[string]any{
		"itemId": "jingmai104",
	})
	if message := mustErr(t, insufficient, codeBusiness); message != "您的积分不足" {
		t.Fatalf("insufficient message = %q", message)
	}

	env.updateState(t, 42, func(st *state) { st.Points = 1000 })

	for exchange := 1; exchange <= 3; exchange++ {
		data := mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/point_exchange", map[string]any{
			"itemId": "jingmai104",
		}))
		if got := intAt(data, "spend_point"); got != 100 {
			t.Fatalf("spend_point = %d, want 100", got)
		}
		if got := intAt(data, "curr_point"); got != int64(1000-100*exchange) {
			t.Fatalf("curr_point = %d, want %d", got, 1000-100*exchange)
		}
		left := objectAt(t, objectAt(t, data, "left_times"), "jingmai104")
		if got := intAt(left, "times"); got != int64(3-exchange) {
			t.Fatalf("left times = %d, want %d", got, 3-exchange)
		}
	}
	limited := env.call(t, 42, http.MethodPost, "/api/v5/point_exchange", map[string]any{
		"itemId": "jingmai104",
	})
	if message := mustErr(t, limited, codeBusiness); message != "已达今日兑换上限" {
		t.Fatalf("limit message = %q", message)
	}
	info = mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/get_exshop_info", nil))
	if got := intAt(info, "my_points"); got != 700 {
		t.Fatalf("my_points = %d, want 700", got)
	}

	unknown := env.call(t, 42, http.MethodPost, "/api/v5/point_exchange", map[string]any{
		"itemId": "jingmai999",
	})
	if message := mustErr(t, unknown, codeBusiness); message != "valid param" {
		t.Fatalf("unknown item message = %q", message)
	}
}

func TestRewardListAndRefresh(t *testing.T) {
	env := newTestEnv(t, 1000, 42)
	env.join(t, 42)

	static := mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/get_group_reward_list", nil))
	if got := intAt(static, "is_static"); got != 1 {
		t.Fatalf("is_static = %d, want 1", got)
	}
	if got := stringAt(objectAt(t, static, "norReward"), "equipId"); got != "libhaoid1" {
		t.Fatalf("norReward = %q, want libhaoid1", got)
	}
	if got := stringAt(objectAt(t, static, "headReward"), "equipId"); got != "libaoid2" {
		t.Fatalf("headReward = %q, want libaoid2", got)
	}
	staticRefresh := env.call(t, 42, http.MethodPost, "/api/v5/refresh_group_reward", map[string]any{
		"type": "norReward",
	})
	if message := mustErr(t, staticRefresh, codeBusiness); message != "当前奖励不可刷新" {
		t.Fatalf("static refresh message = %q", message)
	}

	env.updateState(t, 42, func(st *state) { st.SID = 2 })
	dynamic := mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/get_group_reward_list", nil))
	if got := intAt(dynamic, "is_static"); got != 0 {
		t.Fatalf("is_static = %d, want 0", got)
	}
	normal := objectAt(t, dynamic, "norReward")
	if got := intAt(normal, "is_lock"); got != 0 {
		t.Fatalf("norReward.is_lock = %d, want 0", got)
	}
	if intAt(normal, "left_time") <= 0 {
		t.Fatalf("norReward.left_time = %d, want ttl", intAt(normal, "left_time"))
	}
	if got := stringAt(normal, "equipId"); got != "randomequip1" {
		t.Fatalf("norReward.equipId = %q, want randomequip1", got)
	}

	refreshed := mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/refresh_group_reward", map[string]any{
		"type": "norReward",
	}))
	if got := intAt(refreshed, "is_static"); got != 0 {
		t.Fatalf("refreshed is_static = %d, want 0", got)
	}
	picked := objectAt(t, refreshed, "norReward")
	if got := intAt(picked, "is_lock"); got != 1 {
		t.Fatalf("refreshed is_lock = %d, want 1", got)
	}
	if got := stringAt(picked, "left_time"); got != "null" {
		t.Fatalf("refreshed left_time = %q, want null string", got)
	}
	if got := env.yuanbao(t); got != 950 {
		t.Fatalf("yuanbao = %d, want 950", got)
	}

	after := mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/get_group_reward_list", nil))
	afterNormal := objectAt(t, after, "norReward")
	if got := intAt(afterNormal, "is_lock"); got != 1 {
		t.Fatalf("after refresh norReward.is_lock = %d, want 1", got)
	}
	if _, ok := afterNormal["left_time"]; !ok || afterNormal["left_time"] != nil {
		t.Fatalf("after refresh left_time = %v, want nil", afterNormal["left_time"])
	}
	if got := intAt(objectAt(t, after, "headReward"), "is_lock"); got != 0 {
		t.Fatalf("headReward.is_lock = %d, want 0", got)
	}

	head := mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/refresh_group_reward", map[string]any{
		"type": "headReward",
	}))
	if got := stringAt(objectAt(t, head, "headReward"), "equipId"); got != "randomequip4" {
		t.Fatalf("headReward.equipId = %q, want randomequip4", got)
	}
	if got := env.yuanbao(t); got != 850 {
		t.Fatalf("yuanbao = %d, want 850", got)
	}

	env.updateState(t, 42, func(st *state) { st.HasFirstPromotion = 1 })
	promoted := env.call(t, 42, http.MethodPost, "/api/v5/refresh_group_reward", map[string]any{
		"type": "norReward",
	})
	if message := mustErr(t, promoted, codeBusiness); message != "你已经晋级了，无法刷新奖励" {
		t.Fatalf("promoted message = %q", message)
	}

	invalid := env.call(t, 42, http.MethodPost, "/api/v5/refresh_group_reward", map[string]any{
		"type": "",
	})
	if message := mustErr(t, invalid, codeBusiness); message != "valid param" {
		t.Fatalf("invalid type message = %q", message)
	}

	poor := newTestEnv(t, 10, 42)
	poor.join(t, 42)
	poor.updateState(t, 42, func(st *state) { st.SID = 2 })
	insufficient := poor.call(t, 42, http.MethodPost, "/api/v5/refresh_group_reward", map[string]any{
		"type": "norReward",
	})
	if message := mustErr(t, insufficient, codeBusiness); message != "元宝不足" {
		t.Fatalf("insufficient message = %q", message)
	}
}

func TestPromotionBySixWins(t *testing.T) {
	users := []int64{42, 43, 44, 45, 46, 47, 48}
	env := newTestEnv(t, 0, append(users, 49)...)
	for _, userID := range users {
		env.join(t, userID)
	}

	for _, opponent := range []int64{43, 44, 45, 46, 47, 48} {
		mustData(t, env.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
			"opp_userid": opponent,
			"action":     "uploadFight",
			"ret":        "win",
			"off_line":   false,
		}))
	}

	home := env.state(t, 42)
	if home.HomeFightTimes != 6 || home.ContinueWinTimes != 6 {
		t.Fatalf("record = %d fights / %d wins, want 6/6", home.HomeFightTimes, home.ContinueWinTimes)
	}
	if home.Points != 600 {
		t.Fatalf("points = %d, want 600", home.Points)
	}
	if home.PromotionExpiresAt <= env.clock.Now().Unix() {
		t.Fatalf("promotion expiry = %d, want future", home.PromotionExpiresAt)
	}
	if home.HasFirstPromotion != 0 {
		t.Fatalf("has_first_promotion = %d, want 0 before choosing", home.HasFirstPromotion)
	}

	chosen := env.call(t, 42, http.MethodGet, "/api/v5/choose_promotion", nil)
	if code := intAt(chosen, "errcode"); code != 0 {
		t.Fatalf("choose promotion errcode = %d, response = %v", code, chosen)
	}
	if text, ok := chosen["data"].(string); !ok || text != "晋级成功" {
		t.Fatalf("choose promotion data = %v, want 晋级成功", chosen["data"])
	}
	home = env.state(t, 42)
	if home.HasFirstPromotion != 1 {
		t.Fatalf("has_first_promotion = %d, want 1", home.HasFirstPromotion)
	}
	if home.PromotionExpiresAt != 0 {
		t.Fatalf("promotion ticket = %d, want consumed", home.PromotionExpiresAt)
	}

	board := mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/get_roomsort", nil))
	room := objectAt(t, board, "room")
	if got := intAt(room, "has_first_winner"); got != 1 {
		t.Fatalf("room.has_first_winner = %d, want 1", got)
	}
	if got := stringAt(room, "winner_uid"); got != "42" {
		t.Fatalf("room.winner_uid = %q, want 42", got)
	}

	again := env.call(t, 42, http.MethodGet, "/api/v5/choose_promotion", nil)
	if message := mustErr(t, again, codeBusiness); message != "您没有直接晋级的机会" {
		t.Fatalf("second choose message = %q", message)
	}

	env.updateState(t, 43, func(st *state) {
		st.PromotionExpiresAt = env.clock.Now().Add(time.Hour).Unix()
	})
	taken := env.call(t, 43, http.MethodGet, "/api/v5/choose_promotion", nil)
	if message := mustErr(t, taken, codeBusiness); message != "该房间已经有直接晋级的玩家，您无法选择晋级" {
		t.Fatalf("room winner message = %q", message)
	}

	env.join(t, 49)
	notInRoom := env.call(t, 43, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "49",
		"action":     "startFight",
	})
	if message := mustErr(t, notInRoom, codeBusiness); message != "获取玩家信息失败" {
		t.Fatalf("room mismatch message = %q", message)
	}

	buyAfterPromotion := env.call(t, 42, http.MethodPost, "/api/v5/buy_buff", map[string]any{
		"buff_id": "wine_item01",
	})
	if message := mustErr(t, buyAfterPromotion, codeBusiness); message != "你已经晋级了，无法购买特殊效果" {
		t.Fatalf("promoted buy message = %q", message)
	}

	challengePromoted := env.call(t, 43, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"opp_userid": "42",
		"action":     "startFight",
		"off_line":   false,
	})
	if message := mustErr(t, challengePromoted, codeBusiness); message != "对方已经成功晋级，无法向它进行挑战" {
		t.Fatalf("challenge promoted message = %q", message)
	}
}

func TestCronJiulingIdempotent(t *testing.T) {
	env := newTestEnv(t, 0, 42, 43)
	env.join(t, 42)
	env.join(t, 43)

	mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/cron_add_jiubuff", nil))
	first := env.state(t, 42)
	if first.Points != 100 {
		t.Fatalf("points = %d, want 100 (jiuling23)", first.Points)
	}
	if first.Jiuchou != 2 {
		t.Fatalf("jiuchou = %d, want 2 (jiuling22)", first.Jiuchou)
	}

	mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/cron_add_jiubuff", nil))
	second := env.state(t, 42)
	if second.Points != first.Points || second.Jiuchou != first.Jiuchou {
		t.Fatalf("repeat cron changed state: %+v -> %+v", first, second)
	}

	env.clock.Advance(2 * time.Hour)
	mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/cron_add_jiubuff", nil))
	third := env.state(t, 42)
	if third.Points != 200 || third.Jiuchou != 3 {
		t.Fatalf("next slot state = %d points / %d jiuchou, want 200/3", third.Points, third.Jiuchou)
	}

	outside := newTestEnv(t, 0, 42)
	boundary := sessionCycle(sessionAnchor).End
	outside.clock.Set(boundary.Add(30 * time.Minute))
	outside.join(t, 42)
	mustData(t, outside.call(t, 42, http.MethodGet, "/api/v5/cron_add_jiubuff", nil))
	if st := outside.state(t, 42); st.Points != 0 || st.Jiuchou != 1 {
		t.Fatalf("outside window state = %d points / %d jiuchou, want 0/1", st.Points, st.Jiuchou)
	}
}

func TestSinglePlayerSettlesBeforeNextRoom(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "local-settlement.db")
	clock := newFakeClock()
	first := openTestEnv(t, dbPath, clock, WithSinglePlayer(true))
	first.seedRole(t, testAccount, 42, "剑客")
	first.seedRole(t, testAccount, 43, "侠客")
	first.join(t, 42)
	first.join(t, 43)
	oldRoom := first.state(t, 42).RoomID
	start := mustData(t, first.call(t, 42, http.MethodPost, "/api/v5/fight_process", map[string]any{
		"action": "startFight", "opp_userid": "43", "off_line": false,
	}))
	if stringAt(start, "name") != "侠客" {
		t.Fatalf("local fight start did not return the opponent snapshot: %v", start)
	}
	first.updateState(t, 42, func(st *state) { st.Points, st.HomeWinTimes = 310, 3 })
	mustData(t, first.call(t, 42, http.MethodGet, "/api/v5/cron_gen_group_reward", nil))
	if first.item(t, 42, "libhaoid1") != 0 || first.state(t, 42).RoomID != oldRoom {
		t.Fatal("a manual trigger closed an active single-player room")
	}
	first.stop()

	clock.Set(sessionCycle(clock.Now()).End.Add(4 * time.Hour))
	second := openTestEnv(t, dbPath, clock, WithSinglePlayer(true))
	second.join(t, 42)
	if second.item(t, 42, "libhaoid1") != 1 || second.item(t, 43, "canyujiang") != 1 {
		t.Fatal("initializing the new round did not settle both saved roles")
	}
	if st := second.state(t, 42); st.SID != 2 || st.RoomID == "0" || st.RoomID == oldRoom {
		t.Fatalf("new round state = %+v", st)
	}
	second.stop()

	third := openTestEnv(t, dbPath, clock, WithSinglePlayer(true))
	third.join(t, 42)
	if third.item(t, 42, "libhaoid1") != 1 || third.item(t, 43, "canyujiang") != 1 {
		t.Fatal("reopening the server repeated the round settlement")
	}
}

func TestCronSettlementIdempotent(t *testing.T) {
	env := newTestEnv(t, 0, 42, 43, 44)
	env.join(t, 42)
	env.join(t, 43)
	env.join(t, 44)
	oldRoom := env.state(t, 42).RoomID

	env.updateState(t, 42, func(st *state) {
		st.Points = 300
		st.Jiuchou = 2
		st.HomeWinTimes = 3
	})
	env.updateState(t, 43, func(st *state) {
		st.Points = 200
		st.Jiuchou = 1
		st.HomeWinTimes = 3
	})
	env.updateState(t, 44, func(st *state) {
		st.Points = 10
		st.Jiuchou = 1
	})

	mustData(t, env.call(t, 42, http.MethodGet, "/api/v5/cron_gen_group_reward", nil))

	for userID, want := range map[int64]int64{42: 1, 43: 1, 44: 0} {
		if got := env.item(t, userID, "libhaoid1"); got != want {
			t.Fatalf("user %d libhaoid1 = %d, want %d", userID, got, want)
		}
	}
	if got := env.item(t, 42, "libaoid2"); got != 1 {
		t.Fatalf("user 42 head reward = %d, want 1", got)
	}
	if got := env.item(t, 43, "libaoid2"); got != 0 {
		t.Fatalf("user 43 head reward = %d, want 0 (rank 2)", got)
	}
	if got := env.item(t, 44, "canyujiang"); got != 1 {
		t.Fatalf("user 44 participation = %d, want 1", got)
	}
	if st := env.state(t, 42); st.SID != 2 || st.Points != 0 || st.Jiuchou != 1 || st.RoomID != "0" {
		t.Fatalf("settled user 42 = %+v, want sid 2 and reset round", st)
	}
	if st := env.state(t, 44); st.SID != 1 {
		t.Fatalf("user 44 sid = %d, want 1", st.SID)
	}
	if st := env.state(t, 42); st.Settlement == nil || !st.Settlement.Applied {
		t.Fatalf("settlement marker = %+v, want applied", st.Settlement)
	}

	second := env.call(t, 42, http.MethodGet, "/api/v5/cron_gen_group_reward", nil)
	if message := mustErr(t, second, codeBusiness); message != "没有房间信息" {
		t.Fatalf("second settlement message = %q", message)
	}
	if got := env.item(t, 42, "libhaoid1"); got != 1 {
		t.Fatalf("libhaoid1 after retry = %d, want 1", got)
	}
	if got := env.item(t, 42, "libaoid2"); got != 1 {
		t.Fatalf("libaoid2 after retry = %d, want 1", got)
	}

	fresh := env.join(t, 42)
	newRoom := stringAt(objectAt(t, fresh, "room"), "room_id")
	if newRoom == "" || newRoom == oldRoom {
		t.Fatalf("room after settlement = %q, want a new room (old %q)", newRoom, oldRoom)
	}

	empty := newTestEnv(t, 0, 42)
	noRooms := empty.call(t, 42, http.MethodGet, "/api/v5/cron_gen_group_reward", nil)
	if message := mustErr(t, noRooms, codeBusiness); message != "没有房间信息" {
		t.Fatalf("no rooms message = %q", message)
	}
}
