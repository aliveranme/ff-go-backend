package social

import (
	"strconv"
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestGiftSendAndReceive(t *testing.T) {
	env := newTestEnv(t, nil)
	env.seedRole(t, friendRoleDoc(), 2)
	// 送礼会扣减送礼人背包。
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.AddItem("smfriend01", 2)
		return nil
	}); err != nil {
		t.Fatalf("seeding gift item: %v", err)
	}
	service := env.module.Service()
	wantIntimacy, wantPrestige := service.giftReward("smfriend01", "shaolin", testUserID, friendUserID, service.today())

	// 上行伪造 addIntimacy/addPrestige 必须被服务端重算结果覆盖。
	sent := mustData(t, env.call(t, "POST", "/api/v5/send_gift", map[string]any{
		"to_uid":      strconv.FormatInt(friendUserID, 10),
		"gift":        "smfriend01",
		"num":         2,
		"addIntimacy": 9999,
		"addPrestige": 9999,
	}))
	if got := dataInt(t, sent, "addIntimacy"); got != wantIntimacy {
		t.Fatalf("addIntimacy = %d, want server-computed %d", got, wantIntimacy)
	}
	if got := dataInt(t, sent, "addPrestige"); got != wantPrestige {
		t.Fatalf("addPrestige = %d, want server-computed %d", got, wantPrestige)
	}
	if got := dataInt(t, sent, "totalIntimacy"); got != wantIntimacy {
		t.Fatalf("totalIntimacy = %d, want %d", got, wantIntimacy)
	}
	if got := dataInt(t, sent, "prestige"); got != wantPrestige {
		t.Fatalf("prestige = %d, want %d", got, wantPrestige)
	}
	if _, ok := sent["dataVer"]; !ok {
		t.Fatal("send_gift response carries no dataVer")
	}
	if left := env.role(t).ItemCount("smfriend01"); left != 0 {
		t.Fatalf("sender smfriend01 left = %d, want 0 after sending 2", left)
	}

	// 每日一次: 同一对象再送一次回 errcode 2 (客户端弹"今日已送过")。
	again := env.call(t, "POST", "/api/v5/send_gift", map[string]any{
		"to_uid": strconv.FormatInt(friendUserID, 10), "gift": "smfriend01", "num": 1,
	})
	if code := errcode(again); code != 2 {
		t.Fatalf("second send_gift errcode = %d, want 2 (%v)", code, again)
	}

	// 收礼人视角: 待收槽有一条, 收下后物品入档。
	pending := mustList(t, env.callAs(t, "POST", "/api/v5/check_has_gift",
		map[string]any{"from_uid": strconv.FormatInt(testUserID, 10)}, friendUserID))
	if len(pending) != 1 {
		t.Fatalf("pending gifts = %d, want 1 (%v)", len(pending), pending)
	}
	item := dataMap(t, pending[0])
	if gift := dataString(t, item, "gift"); gift != "smfriend01" {
		t.Fatalf("pending gift = %q, want smfriend01", gift)
	}

	gained := mustData(t, env.callAs(t, "POST", "/api/v5/get_gift",
		map[string]any{"from_uid": strconv.FormatInt(testUserID, 10)}, friendUserID))
	gifts := dataList(t, gained, "gainGifts")
	if len(gifts) != 1 {
		t.Fatalf("gainGifts = %d, want 1 (%v)", len(gifts), gifts)
	}
	if row := dataMap(t, gifts[0]); dataInt(t, row, "num") != 2 {
		t.Fatalf("gained num = %v, want 2", row["num"])
	}
	if count := env.friendRole(t).ItemCount("smfriend01"); count != 2 {
		t.Fatalf("friend items = %d, want 2", count)
	}

	// 待收槽已清空。
	empty := mustList(t, env.callAs(t, "POST", "/api/v5/check_has_gift",
		map[string]any{"from_uid": strconv.FormatInt(testUserID, 10)}, friendUserID))
	if len(empty) != 0 {
		t.Fatalf("pending gifts after receive = %d, want 0", len(empty))
	}

	// 双向亲密度: 收礼人侧记同一本账。
	friendState := socialOf(env.friendRole(t))
	if got := friendState.Intimacy[strconv.FormatInt(testUserID, 10)]; got != wantIntimacy {
		t.Fatalf("reciprocal intimacy = %d, want %d", got, wantIntimacy)
	}
}

func TestGiftRejectsUnknownGiftAndMissingRecipient(t *testing.T) {
	env := newTestEnv(t, nil)

	// 没有任何待收礼物时也必须回空数组 (客户端 MapIsEmpty 判空)。
	empty := mustList(t, env.call(t, "POST", "/api/v5/check_has_gift", map[string]any{}))
	if len(empty) != 0 {
		t.Fatalf("pending gifts = %d, want 0", len(empty))
	}

	response := env.call(t, "POST", "/api/v5/send_gift", map[string]any{
		"to_uid": strconv.FormatInt(friendUserID, 10), "gift": "not_a_real_gift", "num": 1,
	})
	mustFail(t, response)
	if msg := dataString(t, response, "errmsg"); !strings.Contains(msg, "没有这件礼物") {
		t.Fatalf("errmsg = %q, want 没有这件礼物", msg)
	}

	// 收礼人不在本账号 (没有全局 uid → account 索引)。
	response = env.call(t, "POST", "/api/v5/send_gift", map[string]any{
		"to_uid": "999999", "gift": "smfriend01", "num": 1,
	})
	mustFail(t, response)
}

func TestIntimacyAndPrestige(t *testing.T) {
	env := newTestEnv(t, nil)

	updated := mustData(t, env.call(t, "POST", "/api/v5/update_user_intimacy", map[string]any{
		"to_uid": strconv.FormatInt(friendUserID, 10), "intimacy": 70, "event": "gift",
	}))
	if got := dataInt(t, updated, "intimacy"); got != 70 {
		t.Fatalf("intimacy = %d, want 70", got)
	}
	read := mustData(t, env.call(t, "POST", "/api/v5/get_user_intimacy", map[string]any{
		"to_uid": strconv.FormatInt(friendUserID, 10),
	}))
	if got := dataInt(t, read, "total"); got != 70 {
		t.Fatalf("stored intimacy = %d, want 70", got)
	}

	first := mustData(t, env.call(t, "POST", "/api/v5/add_user_prestige", map[string]any{
		"addPrestige": 200, "event": "task",
	}))
	if got := dataInt(t, first, "total"); got != 200 {
		t.Fatalf("prestige total = %d, want 200", got)
	}
	if upper, _ := first["upper"].(bool); upper {
		t.Fatal("upper = true before reaching the daily cap")
	}

	// 每日上限 500 服务端截断: 超过部分不入账, 但回 upper=true 让客户端提示。
	second := mustData(t, env.call(t, "POST", "/api/v5/add_user_prestige", map[string]any{
		"addPrestige": 20000, "event": "task",
	}))
	if got := dataInt(t, second, "num"); got != prestigeDailyCap-200 {
		t.Fatalf("capped num = %d, want %d", got, prestigeDailyCap-200)
	}
	if got := dataInt(t, second, "todayGet"); got != prestigeDailyCap {
		t.Fatalf("todayGet = %d, want %d", got, prestigeDailyCap)
	}
	if upper, _ := second["upper"].(bool); !upper {
		t.Fatal("upper = false after passing the 500 daily cap")
	}
	// rank==0 头衔由客户端按声望自算, 服务端只回空数组。
	titles := dataList(t, second, "title")
	if len(titles) != 0 {
		t.Fatalf("titles = %v, want empty array", titles)
	}

	read = mustData(t, env.call(t, "POST", "/api/v5/get_user_prestige", map[string]any{}))
	if got := dataInt(t, read, "total"); got != prestigeDailyCap {
		t.Fatalf("read prestige = %d, want %d", got, prestigeDailyCap)
	}
	if got := dataString(t, read, "menpai"); got != "shaolin" {
		t.Fatalf("menpai = %q, want shaolin (role family)", got)
	}
}

func TestGroupRankAndDefaultTeammates(t *testing.T) {
	env := newTestEnv(t, nil)

	group := mustList(t, env.call(t, "POST", "/api/v5/get_user_group", nil))
	if len(group) != 5 {
		t.Fatalf("default teammates = %d, want 5 (%v)", len(group), group)
	}
	member := dataMap(t, group[0])
	if dataInt(t, member, "userid") == 0 {
		t.Fatalf("teammate userid = %v, want non-zero", member["userid"])
	}
	if got := dataInt(t, member, "looks"); got < 60 {
		t.Fatalf("default teammate looks = %d, want >= 60", got)
	}
	if got := dataInt(t, member, "age"); got <= 0 {
		t.Fatalf("default teammate age = %d, want > 0", got)
	}

	// 再读一次必须同名单 (按门派做种的幂等生成)。
	again := mustList(t, env.call(t, "POST", "/api/v5/get_user_group", nil))
	if dataInt(t, dataMap(t, again[0]), "userid") != dataInt(t, member, "userid") {
		t.Fatal("default group is not stable across calls")
	}

	intimacy := mustList(t, env.call(t, "GET", "/api/v5/get_all_intimacy", nil))
	if len(intimacy) != 5 {
		t.Fatalf("intimacy list = %d, want 5", len(intimacy))
	}
	if got := dataInt(t, dataMap(t, intimacy[0]), "intimacy"); got != groupIntimacy {
		t.Fatalf("default intimacy = %d, want %d", got, groupIntimacy)
	}

	rank := mustList(t, env.call(t, "GET", "/api/v5/get_group_rank", nil))
	if len(rank) != 6 {
		t.Fatalf("group rank rows = %d, want 6 (self + 5 teammates)", len(rank))
	}
	row := dataMap(t, rank[0])
	if name := dataString(t, row, "name"); name != "测试侠客" {
		t.Fatalf("rank name = %q, want 测试侠客", name)
	}
	if _, ok := row["prestige"].(string); !ok {
		t.Fatalf("rank prestige is %T, want string (客户端拼文本)", row["prestige"])
	}
}

func TestWishAndQixiRecords(t *testing.T) {
	env := newTestEnv(t, nil)

	uploaded := mustData(t, env.call(t, "POST", "/api/v5/upload_wish_data", map[string]any{
		"wish_id": "qixiqifu1", "wish_type": "caiyuanguangjin", "wish_val": 5, "menpai": "shaolin",
	}))
	if got := dataInt(t, uploaded, "total_wish"); got != 1 {
		t.Fatalf("total_wish = %d, want 1", got)
	}
	recordID := dataInt(t, uploaded, "record_id")
	if recordID == 0 {
		t.Fatal("record_id = 0")
	}

	// 客户端表里没有的祈福物品直接拒绝。
	mustFail(t, env.call(t, "POST", "/api/v5/upload_wish_data",
		map[string]any{"wish_id": "qixiqifu99"}))

	own := mustList(t, env.call(t, "GET", "/api/v5/get_wish_list/1", nil))
	if len(own) != 1 {
		t.Fatalf("own wishes = %d, want 1 (%v)", len(own), own)
	}
	created := dataString(t, dataMap(t, own[0]), "create_time")
	if !strings.Contains(created, " ") {
		t.Fatalf("create_time = %q, want a spaced datetime", created)
	}
	// 没有全局 uid → 角色索引, 别人的愿回空数组 (客户端显示"暂无")。
	others := mustList(t, env.call(t, "GET", "/api/v5/get_wish_list/2", nil))
	if len(others) != 0 {
		t.Fatalf("others wishes = %d, want 0", len(others))
	}

	blessed := mustData(t, env.call(t, "POST", "/api/v5/record_wished_data", map[string]any{
		"record_id": recordID, "wish_userid": strconv.FormatInt(testUserID, 10),
	}))
	if got := dataInt(t, blessed, "wished_times"); got != 1 {
		t.Fatalf("wished_times = %d, want 1", got)
	}
	// 同一 uid 重复祝福必须失败。
	mustFail(t, env.call(t, "POST", "/api/v5/record_wished_data", map[string]any{
		"record_id": recordID, "wish_userid": strconv.FormatInt(testUserID, 10),
	}))

	qixi := mustData(t, env.call(t, "POST", "/api/v5/add_qixi_record", map[string]any{
		"uploadStr": "1;npc1;npc2;3;textkey;1699999999",
	}))
	if got := dataInt(t, qixi, "day"); got != 1 {
		t.Fatalf("qixi day = %d, want 1", got)
	}
	if got := dataInt(t, qixi, "levels"); got != 3 {
		t.Fatalf("qixi levels = %d, want 3", got)
	}
	// 不是"天数;左;右;等级;文本键"就拒绝。
	mustFail(t, env.call(t, "POST", "/api/v5/add_qixi_record",
		map[string]any{"uploadStr": "1;npc1"}))

	days := mustList(t, env.call(t, "GET", "/api/v5/get_qixi_record", nil))
	if len(days) != 1 {
		t.Fatalf("qixi days = %d, want 1", len(days))
	}
	firstDay, ok := days[0].([]any)
	if !ok || len(firstDay) != 1 {
		t.Fatalf("qixi day rows = %v, want 1 row", days[0])
	}
	row := dataMap(t, firstDay[0])
	if got := dataInt(t, row, "day"); got != 1 {
		t.Fatalf("row day = %d, want 1", got)
	}
	if info := dataString(t, row, "info"); info != "1;npc1;npc2;3;textkey" {
		t.Fatalf("row info = %q", info)
	}
}

func TestRealnameStub(t *testing.T) {
	env := newTestEnv(t, nil)

	sent := mustData(t, env.call(t, "POST", "/api/v5/realname_send",
		map[string]any{"phone": "13800138000"}))
	if got := dataInt(t, sent, "expired_time"); got != env.now.Unix()+60 {
		t.Fatalf("expired_time = %d, want %d", got, env.now.Unix()+60)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/realname_send", map[string]any{"phone": "138"}))

	adult := mustData(t, env.call(t, "POST", "/api/v5/realname_auth", map[string]any{
		"username": "张三", "idcard": "110101199001011234",
		"phone": "13800138000", "code": "123456",
	}))
	if isadult, _ := adult["adult"].(bool); !isadult {
		t.Fatalf("adult = false for a 1990 birth date (%v)", adult)
	}
	if label := dataString(t, adult, "isadult"); label != "成年" {
		t.Fatalf("isadult = %q, want 成年", label)
	}

	minor := mustData(t, env.call(t, "POST", "/api/v5/realname_auth", map[string]any{
		"username": "李四", "idcard": "110101202001011234",
		"phone": "13800138000", "code": "4321",
	}))
	if isadult, _ := minor["adult"].(bool); isadult {
		t.Fatalf("adult = true for a 2020 birth date (%v)", minor)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/realname_auth", map[string]any{
		"username": "王五", "idcard": "110101", "phone": "13800138000", "code": "1234",
	}))
}
