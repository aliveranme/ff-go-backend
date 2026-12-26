package festival

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestLoginPanelAndClaim(t *testing.T) {
	env := newTestEnv(t, nil)

	panel := mustData(t, env.call(t, "GET", "/api/v5/get_login_reward_list/mingshidenglu", nil))
	if name, _ := panel["act_name"].(string); name != "名士之约" {
		t.Fatalf("act_name = %q, want 名士之约", name)
	}
	pages := dataList(t, panel, "list")
	if len(pages) != 2 {
		t.Fatalf("pages = %d, want 2", len(pages))
	}
	first := dataMap(t, pages[0])
	if got := dataInt(t, first, "state"); got != 1 {
		t.Fatalf("first page state = %d, want 1", got)
	}
	if days := dataList(t, first, "daily_reward"); len(days) != 10 {
		t.Fatalf("first page daily rows = %d, want 10", len(days))
	}
	second := dataMap(t, pages[1])
	if got := dataInt(t, second, "state"); got != 0 {
		t.Fatalf("second page state = %d, want 0 (月卡页未解锁)", got)
	}

	claim := mustData(t, env.call(t, "POST", "/api/v5/get_login_reward",
		map[string]any{"rid": 101, "activityId": "mingshidenglu"}))
	rewards := dataList(t, claim, "reward")
	if len(rewards) != 1 {
		t.Fatalf("claimed rewards = %d, want 1", len(rewards))
	}
	if got := env.items(t, "fenshenfu"); got != 3 {
		t.Fatalf("fenshenfu = %d, want 3", got)
	}
	if st := env.state(t); !st.Login.Got.has("mingshidenglu:101") {
		t.Fatalf("login claim not recorded: %+v", st.Login.Got)
	}

	mustFail(t, env.call(t, "POST", "/api/v5/get_login_reward",
		map[string]any{"rid": 101, "activityId": "mingshidenglu"}))
	if got := env.items(t, "fenshenfu"); got != 3 {
		t.Fatalf("double claim granted again: fenshenfu = %d, want 3", got)
	}

	// 领取状态随角色档持久化: 再拉一次面板, 101 已变成"已领取"。
	again := mustData(t, env.call(t, "GET", "/api/v5/get_login_reward_list/mingshidenglu", nil))
	firstPage := dataMap(t, dataList(t, again, "list")[0])
	day := dataMap(t, dataList(t, firstPage, "daily_reward")[0])
	if got := dataInt(t, day, "state"); got != 2 {
		t.Fatalf("day 101 state = %d, want 2 after claim", got)
	}
}

func TestLotteryDrawsRespectLimit(t *testing.T) {
	env := newTestEnv(t, nil)

	panel := mustData(t, env.call(t, "POST", "/api/v5/get_lottery_list", nil))
	if got := dataInt(t, panel, "lottery_valid_times"); got != 3 {
		t.Fatalf("lottery_valid_times = %d, want 3", got)
	}
	if rows := dataList(t, panel, "list"); len(rows) != 8 {
		t.Fatalf("lottery list rows = %d, want 8", len(rows))
	}

	for draw := 1; draw <= 3; draw++ {
		response := env.call(t, "POST", "/api/v5/do_lottery", nil)
		if code := errcode(response); code != 0 {
			t.Fatalf("draw %d errcode = %d, response = %v", draw, code, response)
		}
		items, ok := response["data"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("draw %d data = %v, want one item", draw, response["data"])
		}
		item := dataMap(t, items[0])
		if item["itemId"] == nil || item["id"] == nil {
			t.Fatalf("draw %d item missing ids: %v", draw, item)
		}
	}
	mustFail(t, env.call(t, "POST", "/api/v5/do_lottery", nil))

	if st := env.state(t); st.PayLottery.Times != 3 || st.PayLottery.Used != 3 {
		t.Fatalf("lottery state = %+v, want times/used 3", st.PayLottery)
	}
}

func TestSpendPlanClaim(t *testing.T) {
	env := newTestEnv(t, nil)

	panel := mustData(t, env.call(t, "GET", "/api/v5/get_yuanbao_plan_gift_list", nil))
	tiers := dataList(t, panel, "list")
	if len(tiers) != 6 {
		t.Fatalf("plan tiers = %d, want 6", len(tiers))
	}
	if got := dataInt(t, dataMap(t, tiers[0]), "state"); got != 0 {
		t.Fatalf("tier 1 state = %d, want 0 before spending", got)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/receive_yuanbao_plan_gift",
		map[string]any{"rid": 1}))

	// 元宝真账: 钱包流水里的一笔扣款就是"累计消耗"。
	env.credit(t, "yuanbao", 1000)
	if _, err := env.ledger.Debit(t.Context(), walletEntry("spend-300", 300)); err != nil {
		t.Fatalf("debiting yuanbao: %v", err)
	}

	claim := mustData(t, env.call(t, "POST", "/api/v5/receive_yuanbao_plan_gift",
		map[string]any{"rid": 1}))
	if rewards := dataList(t, claim, "reward"); len(rewards) != 4 {
		t.Fatalf("tier 1 rewards = %d, want 4", len(rewards))
	}
	if got := env.items(t, "fenshenfu"); got != 2 {
		t.Fatalf("fenshenfu = %d, want 2", got)
	}
	if got := env.items(t, "dundifu"); got != 2 {
		t.Fatalf("dundifu = %d, want 2", got)
	}
	if got := env.currency(t, "yinpiao"); got != 200 {
		t.Fatalf("yinpiao = %d, want 200", got)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/receive_yuanbao_plan_gift",
		map[string]any{"rid": 1}))
}

func TestDIYBuyGrantsOnce(t *testing.T) {
	env := newTestEnv(t, nil)

	panel := mustData(t, env.call(t, "POST", "/api/v5/get_diy_goods", nil))
	rows := dataList(t, panel, "list")
	if len(rows) != 6 {
		t.Fatalf("diy goods = %d, want 6", len(rows))
	}
	if got := dataInt(t, panel, "bought"); got != 0 {
		t.Fatalf("bought = %d, want 0", got)
	}

	first := dataMap(t, rows[0])
	itemID, _ := first["itemId"].(string)
	if itemID == "" {
		t.Fatalf("diy row has no itemId: %v", first)
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/buy_diy_goods", nil))
	if got := dataInt(t, claim, "bought"); got != 0 {
		t.Fatalf("first buy bought = %d, want 0", got)
	}
	before := env.items(t, itemID)
	if before <= 0 {
		t.Fatalf("%s not granted on first buy", itemID)
	}

	again := mustData(t, env.call(t, "POST", "/api/v5/buy_diy_goods", nil))
	if got := dataInt(t, again, "bought"); got != 1 {
		t.Fatalf("second buy bought = %d, want 1", got)
	}
	if after := env.items(t, itemID); after != before {
		t.Fatalf("second buy granted again: %s %d -> %d", itemID, before, after)
	}
}

func TestAnniversaryQixiAndBoat(t *testing.T) {
	env := newTestEnv(t, nil)

	anniv := mustData(t, env.call(t, "GET", "/api/v5/get_anniversary_login_list", nil))
	if rows := dataList(t, anniv, "list"); len(rows) != 7 {
		t.Fatalf("anniversary rows = %d, want 7", len(rows))
	}
	claim := mustData(t, env.call(t, "POST", "/api/v5/get_anniversary_login_reward",
		map[string]any{"rid": 1}))
	if reward := dataList(t, claim, "reward"); len(reward) != 1 {
		t.Fatalf("anniversary reward = %d, want 1", len(reward))
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_anniversary_login_reward",
		map[string]any{"rid": 1}))

	info := mustData(t, env.call(t, "POST", "/api/v5/get_qixi_task_info", nil))
	if got := dataInt(t, info, "day_limit"); got != 3 {
		t.Fatalf("qixi day_limit = %d, want 3", got)
	}
	// 官方状态机: 一次只能进行一个任务, 完成后才能接下一个; 每日 3 次。
	for take := 1; take <= 3; take++ {
		mustData(t, env.call(t, "POST", "/api/v5/take_qixi_task", nil))
		mustFail(t, env.call(t, "POST", "/api/v5/take_qixi_task", nil))
		finish := mustData(t, env.call(t, "POST", "/api/v5/finish_qixi_task",
			map[string]any{"times": 90}))
		if got := dataInt(t, finish, "times"); got != 90 {
			t.Fatalf("qixi times = %d, want 90", got)
		}
		if currency, ok := finish["currency"].(map[string]any); !ok || currency["pot"] == nil {
			t.Fatalf("qixi currency = %v, want map with pot", finish["currency"])
		}
	}
	mustFail(t, env.call(t, "POST", "/api/v5/take_qixi_task", nil))
	mustFail(t, env.call(t, "POST", "/api/v5/finish_qixi_task", map[string]any{"times": 90}))

	board := env.call(t, "GET", "/api/v5/get_qixi_board", nil)
	if code := errcode(board); code != 0 {
		t.Fatalf("qixi board errcode = %d", code)
	}
	pages, ok := board["data"].([]any)
	if !ok || len(pages) != 2 {
		t.Fatalf("qixi board = %v, want array of 2 pages", board["data"])
	}

	qixiReward := mustData(t, env.call(t, "POST", "/api/v5/get_qixi_reward",
		map[string]any{"type": 1, "trans_id": "t-1"}))
	body := dataMap(t, qixiReward["body"])
	if body["is_get"] != "Y" {
		t.Fatalf("qixi is_get = %v, want Y", body["is_get"])
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_qixi_reward",
		map[string]any{"type": 1, "trans_id": "t-1"}))

	boat := mustData(t, env.call(t, "GET", "/api/v5/get_boat_board/1", nil))
	boatBody := dataMap(t, boat["body"])
	if rows := dataList(t, boatBody, "list"); len(rows) != 20 {
		t.Fatalf("boat rows = %d, want 20", len(rows))
	}
	boatReward := mustData(t, env.call(t, "POST", "/api/v5/get_boat_reward",
		map[string]any{"itype": 1, "trans_id": "t-1"}))
	if daoju, ok := boatReward["daoju"].(map[string]any); !ok || len(daoju) == 0 {
		t.Fatalf("boat daoju = %v, want non-empty map", boatReward["daoju"])
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_boat_reward",
		map[string]any{"itype": 1, "trans_id": "t-1"}))

	notice := mustData(t, env.call(t, "GET", "/api/v5/get_duanwu_reward_notice/1", nil))
	if content, _ := notice["content"].(string); !strings.Contains(content, "龙舟大赛") {
		t.Fatalf("duanwu content = %q", content)
	}
}

func TestUserInfoProjectsWallet(t *testing.T) {
	env := newTestEnv(t, nil)
	env.credit(t, "yuanbao", 777)

	data := mustData(t, env.call(t, "POST", "/api/v5/get_user_info", nil))
	if name, _ := data["name"].(string); name != "测试侠客" {
		t.Fatalf("name = %q, want 测试侠客", name)
	}
	if got := dataInt(t, data, "userid"); got != testUserID {
		t.Fatalf("userid = %d, want %d", got, testUserID)
	}
	if _, ok := data["equips"].(map[string]any); !ok {
		t.Fatalf("equips = %T, want object", data["equips"])
	}
	if got := dataInt(t, data, "yuanbao"); got != 777 {
		t.Fatalf("yuanbao = %d, want 777", got)
	}
	if _, exists := data["liliang"]; exists {
		// 种子档没有 str, 别名不应凭空造值。
		t.Fatalf("liliang = %v, want absent", data["liliang"])
	}
}

func TestPlainJSONProbeRoundTrip(t *testing.T) {
	// 明文请求体回退现在受 dev 开关约束 (G2-167); 探针测试显式开启。
	t.Setenv("FF_DEV_PLAINTEXT_BODY", "1")
	env := newTestEnv(t, nil)

	// 探针/本地联调允许明文 JSON 请求体; 应答仍是 FZJH03 加密。
	req, err := http.NewRequestWithContext(t.Context(), "GET",
		env.server.URL+"/api/v5/get_login_yuandan_info", nil)
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	resp, err := env.server.Client().Do(req)
	if err != nil {
		t.Fatalf("GET yuandan: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("closing response: %v", err)
		}
	}()
	if resp.Header.Get("signature") == "" {
		t.Errorf("response headers lack the official signature: %v", resp.Header)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	plain, err := env.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if code := errcode(payload); code != 0 {
		t.Fatalf("errcode = %d (%v)", code, payload)
	}

	// 明文请求体也能解出参数。
	body := []byte(`{"rewardId":2}`)
	req, err = http.NewRequestWithContext(t.Context(), "POST",
		env.server.URL+"/api/v5/set_login_yuandan_reward", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	resp, err = env.server.Client().Do(req)
	if err != nil {
		t.Fatalf("POST yuandan claim: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("closing response: %v", err)
		}
	}()
	raw, err = io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	plain, err = env.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response: %v", err)
	}
	payload = nil
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if code := errcode(payload); code != 0 {
		t.Fatalf("plain claim errcode = %d (%v)", code, payload)
	}
	if st := env.state(t); !st.Yuandan.has("2") {
		t.Fatalf("yuandan claim not recorded: %+v", st.Yuandan)
	}
}

func TestUnknownTierIsRejected(t *testing.T) {
	env := newTestEnv(t, nil)

	mustFail(t, env.call(t, "POST", "/api/v5/get_expel_reward",
		map[string]any{"rid": 999, "giftId": 2001}))
	mustFail(t, env.call(t, "POST", "/api/v5/get_waking_dream_reward",
		map[string]any{"rid": 999}))
	mustFail(t, env.call(t, "POST", "/api/v5/get_yuanbao_consumption_reward",
		map[string]any{"rid": 999}))
}

func TestSkippedEndpointsAreNotServed(t *testing.T) {
	env := newTestEnv(t, nil)

	// 名人录抽奖归 activities 模块: 本模块未注册 ⇒ 404, 不能伪造成功。
	plain := []byte("{}")
	encrypted, err := env.proto.BusinessBytes(plain)
	if err != nil {
		t.Fatalf("encrypting request: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), "GET",
		env.server.URL+"/api/v5/do_mingren_lottery/1", bytes.NewReader(encrypted))
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	resp, err := env.server.Client().Do(req)
	if err != nil {
		t.Fatalf("requesting skipped endpoint: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("closing response: %v", err)
		}
	}()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestPaidProductUnlocksMingshiPage(t *testing.T) {
	env := newTestEnv(t, nil)
	// product109 对应 paylogincj2026 的第 1 页 (poollock [2, product109])。
	unlocked, err := env.module.Service().UnlockPaidProduct(t.Context(), testAccount, testUserID, "com.mkjump.fzjha.product109")
	if err != nil {
		t.Fatalf("UnlockPaidProduct() error = %v", err)
	}
	pages, _ := unlocked["unlocked_pages"].([]map[string]any)
	if len(pages) == 0 {
		t.Fatalf("unlocked_pages = %#v, want non-empty", unlocked["unlocked_pages"])
	}
	panel := mustData(t, env.call(t, "GET", "/api/v5/get_login_reward_list/paylogincj2026", nil))
	rows := dataList(t, panel, "list")
	if len(rows) < 2 {
		t.Fatalf("pages = %d, want 2", len(rows))
	}
	first := dataMap(t, rows[0])
	if got := dataInt(t, first, "state"); got != 1 {
		t.Fatalf("product109 page state = %d, want 1 after unlock", got)
	}
	if got, _ := first["product_key"].(string); got != "com.mkjump.fzjha.product109" {
		t.Fatalf("product_key = %q", got)
	}
	second := dataMap(t, rows[1])
	if got := dataInt(t, second, "state"); got != 0 {
		t.Fatalf("product123 page state = %d, want 0", got)
	}
	if st := env.state(t); !st.Login.PaidPages.has("paylogincj2026:5") {
		t.Fatalf("PaidPages = %#v, want paylogincj2026:5", st.Login.PaidPages)
	}
	// 醒梦付费奖池 product125 同样解锁，pay_state=1。
	unlocked, err = env.module.Service().UnlockPaidProduct(t.Context(), testAccount, testUserID, "com.mkjump.fzjha.product125")
	if err != nil {
		t.Fatalf("UnlockPaidProduct(waking) error = %v", err)
	}
	if got, _ := unlocked["waking_unlocked"].(bool); !got {
		t.Fatalf("waking_unlocked = %#v, want true", unlocked["waking_unlocked"])
	}
	waking := mustData(t, env.call(t, "GET", "/api/v5/get_waking_dream_info", nil))
	goods := dataMap(t, waking["goods"])
	if got := dataInt(t, goods, "pay_state"); got != 1 {
		t.Fatalf("waking pay_state = %d, want 1", got)
	}
}
