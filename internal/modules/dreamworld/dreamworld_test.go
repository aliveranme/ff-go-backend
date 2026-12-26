package dreamworld

import (
	"net/http"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func dreamAttr(floor, lv int64) map[string]any {
	return map[string]any{
		"dreamWorld": map[string]any{"cFloor": floor, "eFloor": floor},
		"lv":         lv,
		"menpaiId":   "emei",
		"qiMax":      100,
		"neiliMax":   50,
		"skills": []any{
			map[string]any{"skillId": "skillA", "lv": 3},
		},
	}
}

func rewardParams(lv int64) map[string]any {
	return map[string]any{"menpaiId": "emei", "lv": lv, "qiMax": 100, "neiliMax": 50}
}

func goodsItem(t *testing.T, data map[string]any, onlyID int64) map[string]any {
	t.Helper()
	rows, ok := data["list"].([]any)
	if !ok {
		t.Fatalf("list = %#v", data["list"])
	}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if number(row["onlyId"]) == onlyID {
			return row
		}
	}
	t.Fatalf("onlyId %d not in goods list", onlyID)
	return nil
}

func TestGoodsListAndBuy(t *testing.T) {
	env := newTestEnv(t)
	env.seedCurrency("dreamYiYu", 1000)

	list := dataOf(t, env.call(http.MethodGet, "/api/v5/get_dream_goods", nil))
	period := intAt(t, list, "period")
	if period <= 0 {
		t.Fatalf("period = %d", period)
	}
	if got := intAt(t, list, "expired_time"); got <= 0 {
		t.Fatalf("expired_time = %d, want positive seconds", got)
	}
	if got := intAt(t, list, "dreamYiYu"); got != 1000 {
		t.Fatalf("dreamYiYu = %d, want 1000", got)
	}
	rows, ok := list["list"].([]any)
	if !ok || len(rows) != 361 {
		t.Fatalf("goods rows = %d, want 361", len(rows))
	}
	entry := goodsItem(t, list, 10)
	if got := intAt(t, entry, "count"); got != 1 {
		t.Fatalf("onlyId 10 count = %d, want 1", got)
	}
	if got := intAt(t, entry, "state"); got != 0 {
		t.Fatalf("onlyId 10 state = %d, want 0", got)
	}
	if got := intAt(t, entry, "number"); got != 1 {
		t.Fatalf("onlyId 10 number = %d, want 1", got)
	}
	// 门派商品: 本门 (emei) 可兑, 别派 (gaibang) 在列表里是 UNOPEN(2)。
	if got := intAt(t, goodsItem(t, list, 100), "state"); got != 0 {
		t.Fatalf("emei martial state = %d, want 0", got)
	}
	if got := intAt(t, goodsItem(t, list, 101), "state"); got != 2 {
		t.Fatalf("gaibang martial state = %d, want 2", got)
	}

	bought := dataOf(t, env.call(http.MethodPost, "/api/v5/buy_dream_goods", map[string]any{
		"onlyId": 10, "period": period,
	}))
	if got := intAt(t, bought, "cost"); got != 400 {
		t.Fatalf("cost = %d, want 400", got)
	}
	if got := intAt(t, bought, "dreamYiYu"); got != 600 {
		t.Fatalf("dreamYiYu = %d, want 600", got)
	}
	if got := intAt(t, bought, "count"); got != 0 {
		t.Fatalf("remaining count = %d, want 0", got)
	}
	if got := env.currency("dreamYiYu"); got != 600 {
		t.Fatalf("persisted dreamYiYu = %d, want 600", got)
	}
	st := env.state()
	if got := st.Goods["10"].Total; got != 1 {
		t.Fatalf("persisted goods total = %d, want 1", got)
	}

	after := dataOf(t, env.call(http.MethodGet, "/api/v5/get_dream_goods", nil))
	entry = goodsItem(t, after, 10)
	if got := intAt(t, entry, "state"); got != 1 {
		t.Fatalf("state after buy = %d, want 1 (sold out)", got)
	}
	failOf(t, env.call(http.MethodPost, "/api/v5/buy_dream_goods", map[string]any{
		"onlyId": 10, "period": period,
	}), 1, "已达上限，无法兑换")

	env.seedCurrency("dreamYiYu", 100)
	failOf(t, env.call(http.MethodPost, "/api/v5/buy_dream_goods", map[string]any{
		"onlyId": 12, "period": period,
	}), 1, "梦内呓语不足，无法兑换！")
	if got := env.currency("dreamYiYu"); got != 100 {
		t.Fatalf("dreamYiYu after rejected buy = %d, want 100", got)
	}

	failOf(t, env.call(http.MethodPost, "/api/v5/buy_dream_goods", map[string]any{
		"onlyId": 101, "period": period,
	}), 1, "少侠还未有资格兑换本门武学")

	failOf(t, env.call(http.MethodPost, "/api/v5/buy_dream_goods", map[string]any{
		"onlyId": 12, "period": period + 1,
	}), 2, "商品已过期")

	if first, second := intAt(t, after, "dataVer"), intAt(t, list, "dataVer"); first <= second {
		t.Fatalf("dataVer after buy %d <= first list %d", first, second)
	}
}

func TestDreamRoleRoundTrip(t *testing.T) {
	env := newTestEnv(t)

	failOf(t, env.call(http.MethodGet, "/api/v5/get_dream_role", nil), 2, "")
	failOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}), 1, "上传梦境角色信息失败！")

	upload := dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	if got := intAt(t, upload, "addPijuan"); got != pijuanFor(1) {
		t.Fatalf("addPijuan = %d, want %d", got, pijuanFor(1))
	}

	stored := dataOf(t, env.call(http.MethodGet, "/api/v5/get_dream_role", nil))
	world := objectAt(t, stored, "dreamWorld")
	if got := intAt(t, world, "cFloor"); got != 1 {
		t.Fatalf("cFloor = %d, want 1", got)
	}
	if got := intAt(t, stored, "lv"); got != 10 {
		t.Fatalf("lv = %d, want 10", got)
	}
	if _, exists := stored["dataVer"]; exists {
		t.Fatal("get_dream_role must not inject dataVer into the dream role object")
	}
	if _, exists := env.state().Dream.Attr["dataVer"]; exists {
		t.Fatal("response dataVer leaked into persisted roleAttr")
	}

	// 同一个进行中的梦境: 更新存档不重开 run, 不再返 addPijuan。
	again := dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(2, 11),
	}))
	if got := intAt(t, again, "addPijuan"); got != 0 {
		t.Fatalf("addPijuan on update = %d, want 0", got)
	}
	stored = dataOf(t, env.call(http.MethodGet, "/api/v5/get_dream_role", nil))
	if got := intAt(t, objectAt(t, stored, "dreamWorld"), "cFloor"); got != 2 {
		t.Fatalf("cFloor after update = %d, want 2", got)
	}

	failOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{"roleAttr": []any{}}), 1, "参数错误")

	// 超过官方 3 天: get_dream_role 回 errcode 2 并清掉旧人物。
	env.now = env.now.Add(73 * time.Hour)
	failOf(t, env.call(http.MethodGet, "/api/v5/get_dream_role", nil), 2, "")
	if got := len(env.state().Dream.Attr); got != 0 {
		t.Fatalf("expired dream attr len = %d, want 0", got)
	}
}

func TestFloorCompleteReplay(t *testing.T) {
	env := newTestEnv(t)
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))

	first := dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	if got := intAt(t, first, "addPijuan"); got != pijuanFor(1) {
		t.Fatalf("addPijuan = %d, want %d", got, pijuanFor(1))
	}
	if events, ok := first["eventsInfo"].([]any); !ok || len(events) != 0 {
		t.Fatalf("eventsInfo = %#v, want empty array", first["eventsInfo"])
	}
	if roleAttr, ok := first["roleAttr"].([]any); !ok || len(roleAttr) != 0 {
		t.Fatalf("roleAttr = %#v, want []", first["roleAttr"])
	}

	replay := dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	if got := intAt(t, replay, "addPijuan"); got != pijuanFor(1) {
		t.Fatalf("replayed addPijuan = %d", got)
	}
	if got := intAt(t, replay, "dataVer"); got <= intAt(t, first, "dataVer") {
		t.Fatalf("dataVer did not bump on replay: %d <= %d", got, intAt(t, first, "dataVer"))
	}
	st := env.state()
	if st.Dream.FloorTimes != 2 {
		t.Fatalf("floor times = %d, want 2 (initial 1 + one completion; replay must not increment)", st.Dream.FloorTimes)
	}
	if st.Dream.MaxFloor != 1 {
		t.Fatalf("max floor = %d, want 1", st.Dream.MaxFloor)
	}
}

func TestSettlementOnceAndReplay(t *testing.T) {
	env := newTestEnv(t)
	env.seedCurrency("dreamCoins", 100)
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))

	// 天赋 "天随人愿" 一重: 文案写明结算额外 20 梦内呓语。
	uploaded := dataOf(t, env.call(http.MethodPost, "/api/v5/upload_event_record", map[string]any{
		"params": []any{map[string]any{
			"type": "unlockTalent", "id": 120, "count": 1, "currency": "dreamCoins", "cost": 10,
		}},
	}))
	if rows, ok := uploaded["params"].([]any); !ok || len(rows) != 1 {
		t.Fatalf("uploaded params = %#v", uploaded["params"])
	}
	events := dataOf(t, env.call(http.MethodGet, "/api/v5/get_event_record", nil))
	if got := intAt(t, events, "point"); got != 90 {
		t.Fatalf("point before floor = %d, want 90", got)
	}
	if rows, ok := events["params"].([]any); !ok || len(rows) != 1 {
		t.Fatalf("pending events = %#v", events["params"])
	}

	floor := dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	if rows, ok := floor["eventsInfo"].([]any); !ok || len(rows) != 1 {
		t.Fatalf("floor eventsInfo = %#v, want settled event", floor["eventsInfo"])
	}
	if got := env.currency("dreamCoins"); got != 90 {
		t.Fatalf("dreamCoins after event settlement = %d, want 90", got)
	}

	body := map[string]any{"roleAttr": dreamAttr(1, 10), "rewardParams": rewardParams(10)}
	settled := dataOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", body))
	reward := objectAt(t, settled, "reward")
	loc := objectAt(t, reward, "loc_attrTab")
	if got := intAt(t, loc, "1"); got != 252740 {
		t.Fatalf("floor exp = %d, want 252740", got)
	}
	net := objectAt(t, reward, "net_attrTab")
	if got := intAt(t, net, "10"); got != 20 {
		t.Fatalf("yiyu bonus = %d, want 20", got)
	}
	if got := env.currency("dreamYiYu"); got != 20 {
		t.Fatalf("dreamYiYu after settlement = %d, want 20", got)
	}
	if got := env.docInt("wakingPoint"); got != 1 {
		t.Fatalf("wakingPoint = %d, want 1", got)
	}
	if got := len(env.state().Dream.Attr); got != 0 {
		t.Fatalf("dream attr after settlement len = %d, want 0", got)
	}

	// G7-452: 重复结算回 errcode=1（客户端按"梦境角色信息重复上传"幂等处理），
	// 不再回放 reward，避免重复弹结算/重复加客户端经验。
	replay := env.call(http.MethodPost, "/api/v5/dreamworld_complete", body)
	failOf(t, replay, 1, "梦境角色信息重复上传")
	if data, ok := replay["data"].(map[string]any); ok {
		if _, hasReward := data["reward"]; hasReward {
			t.Fatalf("duplicate settlement leaked reward: %v", replay)
		}
	}
	if got := env.currency("dreamYiYu"); got != 20 {
		t.Fatalf("dreamYiYu after replay = %d, want 20 (must not grant twice)", got)
	}
	if got := len(env.state().Settlements); got != 1 {
		t.Fatalf("settlement claims = %d, want 1", got)
	}

	// 同一份 roleAttr 但 rewardParams 变化 = 新签名; 官方按楼层/存档校验拒绝
	// (已无进行中梦境, floorTimes 已被清空), 不能重复发奖。
	failOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10), "rewardParams": rewardParams(11),
	}), -2, "梦境角色数据异常，如有疑问，请联系客服。")
	if got := env.currency("dreamYiYu"); got != 20 {
		t.Fatalf("dreamYiYu after rejected settlement = %d, want 20", got)
	}
}

func TestSettlementCheatRejectsAndClears(t *testing.T) {
	env := newTestEnv(t)
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))

	// eFloor=3 但服务端只授权到 1 层: 官方按作弊 -2, 并废弃本次梦境。
	failOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", map[string]any{
		"roleAttr": dreamAttr(3, 10), "rewardParams": rewardParams(10),
	}), -2, "梦境角色数据异常，如有疑问，请联系客服。")
	st := env.state()
	if got := len(st.Dream.Attr); got != 0 {
		t.Fatalf("dream attr after cheat = %d, want 0", got)
	}
	if st.Dream.FloorTimes != 0 || st.Dream.MaxFloor != 0 {
		t.Fatalf("floor state after cheat = %d/%d, want 0/0", st.Dream.FloorTimes, st.Dream.MaxFloor)
	}
	failOf(t, env.call(http.MethodGet, "/api/v5/get_dream_role", nil), 2, "")
}

func TestEventUploadInsufficient(t *testing.T) {
	env := newTestEnv(t)
	env.seedCurrency("dreamCoins", 5)
	payload := map[string]any{
		"params": []any{map[string]any{
			"type": "unlockTalent", "id": 120, "count": 1, "currency": "dreamCoins", "cost": 10,
		}},
	}
	failOf(t, env.call(http.MethodPost, "/api/v5/upload_event_record", payload), 1, "梦境币不足")
	if got := len(env.state().Pending); got != 0 {
		t.Fatalf("pending events after rejection = %d, want 0", got)
	}

	env.seedCurrency("dreamCoins", 100)
	// 官方 get_event_record 只读当前 status=0 梦境角色名下的事件, 先开一局。
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	upload := map[string]any{
		"params": []any{
			map[string]any{"type": "unlockTalent", "id": 120, "count": 1, "currency": "dreamCoins", "cost": 10},
			map[string]any{"type": "upgradeTalent", "id": 121, "count": 1, "currency": "dreamCoins", "cost": 20},
		},
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_event_record", upload))
	// 重复上报同一批事件不重复挂账（G7-502）。
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_event_record", upload))
	events := dataOf(t, env.call(http.MethodGet, "/api/v5/get_event_record", nil))
	if got := intAt(t, events, "point"); got != 70 {
		t.Fatalf("point = %d, want 70", got)
	}
	if rows, ok := events["params"].([]any); !ok || len(rows) != 2 {
		t.Fatalf("params = %#v, want 2", events["params"])
	}
	if got := len(env.state().Talents); got != 2 {
		t.Fatalf("talent ledger = %d, want 2", got)
	}
}

func TestFondVariants(t *testing.T) {
	env := newTestEnv(t)
	attr := func(floor int64) map[string]any {
		out := dreamAttr(floor, 10)
		out["chessType"] = 1
		return out
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_fond_dream_role", map[string]any{"roleAttr": attr(1)}))
	first := dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dream_floor_complete", map[string]any{"roleAttr": attr(1)}))
	if rows, ok := first["roleAttr"].([]any); !ok || len(rows) != 0 {
		t.Fatalf("fond floor roleAttr = %#v, want []", first["roleAttr"])
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dream_floor_complete", map[string]any{"roleAttr": attr(1)}))
	if got := env.state().Fond.FloorTimes; got != 2 {
		t.Fatalf("fond floor times = %d, want 2 (initial 1 + one completion)", got)
	}

	body := map[string]any{"roleAttr": attr(1), "rewardParams": rewardParams(10)}
	settled := dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dreamworld_complete", body))
	reward := objectAt(t, settled, "reward")
	if got := intAt(t, objectAt(t, reward, "loc_attrTab"), "1"); got != 20000000 {
		t.Fatalf("fond floor exp = %d, want 20000000", got)
	}
	if _, exists := reward["is_final"]; exists {
		t.Fatal("floor 1 must not be final")
	}
	if got := env.state().Fond.Status; got != 1 {
		t.Fatalf("fond status = %d, want 1", got)
	}
	if got := len(env.state().Fond.Attr); got != 0 {
		t.Fatalf("fond attr len = %d, want 0", got)
	}
	replay := env.call(http.MethodPost, "/api/v5/fond_dreamworld_complete", body)
	failOf(t, replay, 1, "梦境角色信息重复上传")
	if data, ok := replay["data"].(map[string]any); ok {
		if _, hasReward := data["reward"]; hasReward {
			t.Fatalf("duplicate fond settlement leaked reward: %v", replay)
		}
	}
	// 付费/事件没有被重复处理，棋局状态仍是首次结算后的结果。
	if got := env.state().Fond.Status; got != 1 {
		t.Fatalf("fond status after duplicate = %d, want 1", got)
	}

	// 完整一局: 官方 chessType=1 共 5 层 (DreamController 注释 1=5层, 2=8层)。
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_fond_dream_role", map[string]any{"roleAttr": attr(1)}))
	for floor := int64(1); floor <= 5; floor++ {
		dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dream_floor_complete", map[string]any{"roleAttr": attr(floor)}))
		env.now = env.now.Add(time.Second)
	}
	finalBody := map[string]any{"roleAttr": attr(5), "rewardParams": rewardParams(5)}
	final := dataOf(t, env.call(http.MethodPost, "/api/v5/fond_dreamworld_complete", finalBody))
	finalReward := objectAt(t, final, "reward")
	// 官方 SettlementFondDreamRecord unset 掉 is_final 后才回包。
	if _, exists := finalReward["is_final"]; exists {
		t.Fatalf("is_final leaked into response: %v", finalReward)
	}
	if got := env.state().Fond.Status; got != 4 {
		t.Fatalf("fond final status = %d, want 4", got)
	}
	failOf(t, env.call(http.MethodPost, "/api/v5/upload_fond_dream_role", map[string]any{
		"roleAttr": attr(1),
	}), 3, "你近日才观摩过一局棋，先回去消化一下吧。")
}

func TestWebRewardIdempotent(t *testing.T) {
	env := newTestEnv(t)
	params := map[string]any{
		"rewardType": 1,
		"rewardId":   10,
		"roleAttr":   map[string]any{"menpaiId": "emei", "lv": 1, "qiMax": 10, "neiliMax": 10},
		"trans_id":   "r1",
	}
	first := dataOf(t, env.call(http.MethodPost, "/api/v5/get_web_reward", params))
	if got := intAt(t, objectAt(t, first, "loc_attrTab"), "1"); got != 1800 {
		t.Fatalf("reward exp = %d, want 1800", got)
	}
	replay := dataOf(t, env.call(http.MethodPost, "/api/v5/get_web_reward", params))
	if got := intAt(t, objectAt(t, replay, "loc_attrTab"), "1"); got != 1800 {
		t.Fatalf("replayed reward exp = %d, want 1800", got)
	}
	if got := intAt(t, replay, "dataVer"); got <= intAt(t, first, "dataVer") {
		t.Fatalf("dataVer did not bump: %d <= %d", got, intAt(t, first, "dataVer"))
	}
	if got := len(env.state().Claims); got != 1 {
		t.Fatalf("reward claims = %d, want 1", got)
	}

	// 换 trans_id = 新的一次领取。
	params["trans_id"] = "r2"
	dataOf(t, env.call(http.MethodPost, "/api/v5/get_web_reward", params))
	if got := len(env.state().Claims); got != 2 {
		t.Fatalf("reward claims after r2 = %d, want 2", got)
	}

	// 缺少官方必填的 roleAttr 字段。
	bad := map[string]any{
		"rewardType": 1, "rewardId": 10,
		"roleAttr": map[string]any{"menpaiId": "emei", "lv": 0, "qiMax": 0, "neiliMax": 0},
	}
	failOf(t, env.call(http.MethodPost, "/api/v5/get_web_reward", bad), 1, "参数错误")
	unknown := map[string]any{
		"rewardType": 1, "rewardId": 999999,
		"roleAttr": map[string]any{"menpaiId": "emei", "lv": 1, "qiMax": 1, "neiliMax": 1},
	}
	failOf(t, env.call(http.MethodPost, "/api/v5/get_web_reward", unknown), 1, "参数错误")

	// 武学奖励: skillTab 指定已学武学 +1 品级 (skillType 30)。
	skill := dataOf(t, env.call(http.MethodPost, "/api/v5/get_web_reward", map[string]any{
		"rewardType": 4, "rewardId": 1,
		"roleAttr": map[string]any{
			"menpaiId": "emei", "lv": 1, "qiMax": 10, "neiliMax": 10,
			"skills": []any{map[string]any{"skillId": "skillA"}},
		},
		"trans_id": "r4",
	}))
	rows, ok := skill["skillTab"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("skillTab = %#v", skill["skillTab"])
	}
	row, _ := rows[0].(map[string]any)
	if got := intAt(t, row, "skillType"); got != 30 {
		t.Fatalf("skillType = %d, want 30", got)
	}
	if got, _ := row["skillId"].(string); got != "skillA" {
		t.Fatalf("skillId = %q, want skillA", got)
	}

	// 南柯奖励与 get_web_reward 同形状, 内容来自 Rewards.lua (101 → shuye8)。
	fond := dataOf(t, env.call(http.MethodPost, "/api/v5/get_fond_dream_reward", map[string]any{
		"rewardType": 3, "rewardId": 101,
		"roleAttr": map[string]any{"menpaiId": "emei", "lv": 1, "qiMax": 10, "neiliMax": 10},
		"trans_id": "f1",
	}))
	if got := intAt(t, objectAt(t, fond, "item1"), "shuye8"); got != 1 {
		t.Fatalf("fond reward item shuye8 = %d, want 1", got)
	}
}

func TestRealClientFloorProgression(t *testing.T) {
	env := newTestEnv(t)

	// 第 1 层不经过 dream_floor_complete 直接结算 (eFloor=1)。
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	first := dataOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10), "rewardParams": rewardParams(10),
	}))
	if got := intAt(t, objectAt(t, objectAt(t, first, "reward"), "loc_attrTab"), "1"); got != env.module.service.content.FloorExp(false, 1, 0) {
		t.Fatalf("floor1 exp = %d", got)
	}

	// 真实客户端从第 1 层进入第 2 层时才首次上传 cFloor=2, eFloor=1。
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	transition := map[string]any{
		"dreamWorld": map[string]any{"cFloor": 2, "eFloor": 1},
		"lv":         10, "menpaiId": "emei", "qiMax": 100, "neiliMax": 50,
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": transition,
	}))
	st := env.state()
	if st.Dream.FloorTimes != 2 || st.Dream.MaxFloor != 2 {
		t.Fatalf("floor state after transition = %d/%d, want 2/2", st.Dream.FloorTimes, st.Dream.MaxFloor)
	}
	floor2 := map[string]any{
		"dreamWorld": map[string]any{"cFloor": 2, "eFloor": 2},
		"lv":         10, "menpaiId": "emei", "qiMax": 100, "neiliMax": 50,
	}
	settled := dataOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", map[string]any{
		"roleAttr": floor2, "rewardParams": rewardParams(10),
	}))
	if got := intAt(t, objectAt(t, objectAt(t, settled, "reward"), "loc_attrTab"), "1"); got != env.module.service.content.FloorExp(false, 2, 0) {
		t.Fatalf("floor2 exp = %d", got)
	}
}

func TestRewardTypeValidationAndFloorClamp(t *testing.T) {
	env := newTestEnv(t)
	roleAttr := map[string]any{"menpaiId": "emei", "lv": 10, "qiMax": 100, "neiliMax": 50}
	for _, body := range []map[string]any{
		{"rewardId": "10", "roleAttr": roleAttr},
		{"rewardType": 9, "rewardId": "10", "roleAttr": roleAttr},
	} {
		failOf(t, env.call(http.MethodPost, "/api/v5/get_web_reward", body), 1, "参数错误")
	}
	clamped := dataOf(t, env.call(http.MethodPost, "/api/v5/get_web_reward", map[string]any{
		"rewardType": 2, "rewardId": "999", "roleAttr": roleAttr,
	}))
	want := env.module.service.content.FloorExp(false, 40, 0)
	if got := intAt(t, objectAt(t, clamped, "loc_attrTab"), "1"); got != want {
		t.Fatalf("clamped floor exp = %d, want %d", got, want)
	}
}

func TestFloorReplayPersistsLatestAttr(t *testing.T) {
	env := newTestEnv(t)
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	first := dreamAttr(1, 10)
	first["money"] = 100
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{"roleAttr": first}))
	latest := dreamAttr(1, 10)
	latest["money"] = 999
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{"roleAttr": latest}))
	stored := dataOf(t, env.call(http.MethodGet, "/api/v5/get_dream_role", nil))
	if got := intAt(t, stored, "money"); got != 999 {
		t.Fatalf("stored money after replay = %d, want 999", got)
	}
	if st := env.state(); st.Dream.FloorTimes != 2 {
		t.Fatalf("floor times = %d, want 2 (replay must not increment)", st.Dream.FloorTimes)
	}
}

func TestUploadEventsWithoutActiveDream(t *testing.T) {
	env := newTestEnv(t)
	env.seedCurrency("dreamCoins", 100)
	event := []any{map[string]any{
		"type": "unlockTalent", "id": 120, "count": 1, "currency": "dreamCoins", "cost": 60,
	}}
	for range 2 {
		dataOf(t, env.call(http.MethodPost, "/api/v5/upload_event_record", map[string]any{"params": event}))
	}
	if st := env.state(); len(st.Pending) != 0 || len(st.Talents) != 0 {
		t.Fatalf("no-dream upload stored pending=%d talents=%d, want 0/0", len(st.Pending), len(st.Talents))
	}
}

func TestOutOfRangeSettlementExpiresDream(t *testing.T) {
	env := newTestEnv(t)
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	failOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", map[string]any{
		"roleAttr": dreamAttr(99, 10), "rewardParams": rewardParams(10),
	}), -2, "梦境角色数据异常，如有疑问，请联系客服。")
	if st := env.state(); len(st.Dream.Attr) != 0 {
		t.Fatalf("dream attr after out-of-range settlement = %d, want cleared", len(st.Dream.Attr))
	}
	failOf(t, env.call(http.MethodGet, "/api/v5/get_dream_role", nil), 2, "")
}

func TestGrantDailyNotConsumedWhenCurrencyWriteFails(t *testing.T) {
	env := newTestEnv(t)
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	// 天赋 "天随人愿" 一重 (id=120) 结算会尝试发 20 梦内呓语 (net_attrTab 10)。
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_event_record", map[string]any{
		"params": []any{map[string]any{
			"type": "unlockTalent", "id": 120, "count": 1, "currency": "dreamCoins", "cost": 0,
		}},
	}))
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	env.update(func(role *roledata.Role) error {
		role.Doc["dreamYiYu"] = []any{"bad"}
		return nil
	})
	dataOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", map[string]any{
		"roleAttr": dreamAttr(1, 10), "rewardParams": rewardParams(10),
	}))
	if st := env.state(); st.Daily.DreamYiYu != 0 || st.Daily.DreamCoins != 0 {
		t.Fatalf("daily counters mutated on failed grant: %+v", st.Daily)
	}
}

func TestFloorCompleteRejectsSkippedFloor(t *testing.T) {
	env := newTestEnv(t)
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	// 跳过第 2 层直接上报第 3 层: 拒绝并标记作弊, 不推进 FloorTimes。
	failOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{
		"roleAttr": dreamAttr(3, 10),
	}), -2, "梦境角色数据异常，如有疑问，请联系客服。")
	st := env.state()
	if st.Dream.FloorTimes != 1 || st.Dream.MaxFloor != 1 {
		t.Fatalf("floor state after skipped floor = %d/%d, want 1/1", st.Dream.FloorTimes, st.Dream.MaxFloor)
	}
	// 随后结算第 3 层仍被拒绝。
	failOf(t, env.call(http.MethodPost, "/api/v5/dreamworld_complete", map[string]any{
		"roleAttr": dreamAttr(3, 10), "rewardParams": rewardParams(10),
	}), -2, "梦境角色数据异常，如有疑问，请联系客服。")
}

func TestFloorCompleteRejectsRapidAdvance(t *testing.T) {
	env := newTestEnv(t)
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_dream_role", map[string]any{
		"roleAttr": dreamAttr(1, 10),
	}))
	transition := map[string]any{
		"dreamWorld": map[string]any{"cFloor": 2, "eFloor": 1},
		"lv":         10, "menpaiId": "emei", "qiMax": 100, "neiliMax": 50,
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{"roleAttr": transition}))
	// 同一秒内继续上报第 3 层: 被节流拒绝。
	next := map[string]any{
		"dreamWorld": map[string]any{"cFloor": 3, "eFloor": 2},
		"lv":         10, "menpaiId": "emei", "qiMax": 100, "neiliMax": 50,
	}
	failOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{"roleAttr": next}),
		-2, "梦境角色数据异常，如有疑问，请联系客服。")
	if st := env.state(); st.Dream.MaxFloor != 2 {
		t.Fatalf("max floor after throttled advance = %d, want 2", st.Dream.MaxFloor)
	}
	// 间隔超过 1 秒后正常推进。
	env.now = env.now.Add(2 * time.Second)
	dataOf(t, env.call(http.MethodPost, "/api/v5/dream_floor_complete", map[string]any{"roleAttr": next}))
	if st := env.state(); st.Dream.MaxFloor != 3 || st.Dream.FloorTimes != 3 {
		t.Fatalf("floor state after slow advance = %d/%d, want 3/3", st.Dream.FloorTimes, st.Dream.MaxFloor)
	}
}

func TestFondFloorCompleteRejectsSkippedFloor(t *testing.T) {
	env := newTestEnv(t)
	attr := func(floor int64) map[string]any {
		out := dreamAttr(floor, 10)
		out["chessType"] = 1
		return out
	}
	dataOf(t, env.call(http.MethodPost, "/api/v5/upload_fond_dream_role", map[string]any{"roleAttr": attr(1)}))
	failOf(t, env.call(http.MethodPost, "/api/v5/fond_dream_floor_complete", map[string]any{"roleAttr": attr(4)}),
		-2, "梦境角色数据异常，如有疑问，请联系客服。")
	if st := env.state(); st.Fond.MaxFloor != 1 {
		t.Fatalf("fond max floor after skipped floor = %d, want 1", st.Fond.MaxFloor)
	}
}
