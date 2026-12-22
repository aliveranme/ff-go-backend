package zhenpinge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

type testEnv struct {
	t      *testing.T
	module *Module
	roles  *roledata.Service
	proto  *protocol.Store
	server *httptest.Server
}

func newTestEnv(t *testing.T, doc string) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "zhenpinge.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing db: %v", err)
		}
	})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	savesMod := saves.New(db, nil, log)
	if err := database.Migrate(t.Context(), db, database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()}); err != nil {
		t.Fatal(err)
	}
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: "acc", UserID: 1, SlotIndex: 1, Document: []byte(doc),
	}); err != nil {
		t.Fatal(err)
	}
	roles := roledata.New(savesMod.Store())
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	module, err := New(roles, dataver.New(1), proto, log)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	module.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &testEnv{t: t, module: module, roles: roles, proto: proto, server: server}
}

func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		encrypted, err := e.proto.BusinessBytes(raw)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(encrypted)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("uuid", "acc")
	req.Header.Set("userid", "1")
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	plain, err := e.proto.DecryptBusiness(out)
	if err != nil {
		e.t.Fatalf("decrypt: %v (%s)", err, out)
	}
	var decoded map[string]any
	if err := json.Unmarshal(plain, &decoded); err != nil {
		e.t.Fatalf("decode: %v (%s)", err, plain)
	}
	return decoded
}

func (e *testEnv) role() *roledata.Role {
	e.t.Helper()
	role, err := e.roles.Load(e.t.Context(), "acc", 1)
	if err != nil {
		e.t.Fatal(err)
	}
	return role
}

func (e *testEnv) seedState(raw string) {
	e.t.Helper()
	err := e.roles.Update(e.t.Context(), "acc", 1, func(role *roledata.Role) error {
		role.SetString(stateKey, raw)
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func dataOf(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := number(response["errcode"]); code != 0 {
		t.Fatalf("errcode = %v, errmsg = %v", response["errcode"], response["errmsg"])
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("response data = %#v", response["data"])
	}
	return data
}

func number(value any) int64 {
	switch v := value.(type) {
	case float64:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	case int64:
		return v
	case int:
		return int64(v)
	default:
		return 0
	}
}

const baseDoc = `[{"lv":10,"jianghuling":1000,"zhenpinquan1":100,"items":[]}]`

func TestZhenpingeList(t *testing.T) {
	env := newTestEnv(t, baseDoc)
	data := dataOf(t, env.call(http.MethodGet, "/api/v5/get_zhenpinge_lottery_list/jianghuzhenpinge", nil))

	if data["act_name"] != actName {
		t.Fatalf("act_name = %v", data["act_name"])
	}
	if number(data["breakevenNum"]) != 15 {
		t.Fatalf("breakevenNum = %v", data["breakevenNum"])
	}
	if number(data["lottery_times"]) != 0 {
		t.Fatalf("lottery_times = %v", data["lottery_times"])
	}
	currency := data["currency"].(map[string]any)
	if currency["id"] != "jianghuling" || number(currency["count"]) != 1000 {
		t.Fatalf("currency = %#v", currency)
	}
	exchangeCurrency := data["exchange_currency"].(map[string]any)
	if exchangeCurrency["id"] != "zhenpinquan1" || number(exchangeCurrency["count"]) != 100 {
		t.Fatalf("exchange_currency = %#v", exchangeCurrency)
	}
	buy := data["buy_good"].(map[string]any)
	if buy["id"] != "400017" || buy["itemId"] != "yxjianghuling1" {
		t.Fatalf("buy_good = %#v", buy)
	}
	buttons := data["button"].([]any)
	if len(buttons) != 2 {
		t.Fatalf("buttons = %d, want 2", len(buttons))
	}
	if number(buttons[0].(map[string]any)["removeCurrency"]) != 80 {
		t.Fatalf("first button = %#v", buttons[0])
	}
	if got := len(data["lottery_list"].([]any)); got != 6 {
		t.Fatalf("lottery_list = %d, want 6", got)
	}
	exchanges := data["exchange_list"].([]any)
	if len(exchanges) != 23 {
		t.Fatalf("exchange_list = %d, want 23", len(exchanges))
	}
	first := exchanges[0].(map[string]any)
	if number(first["id"]) != 1 || first["goodsId"] != "200035" || number(first["need"]) != 10 {
		t.Fatalf("first exchange = %#v", first)
	}
	if number(first["exchangeCount"]) != 1 {
		t.Fatalf("exchangeCount = %v", first["exchangeCount"])
	}
	if number(data["dataVer"]) <= 0 {
		t.Fatalf("dataVer = %v", data["dataVer"])
	}

	second := dataOf(t, env.call(http.MethodGet, "/api/v5/get_zhenpinge_lottery_list/jianghuzhenpinge1", nil))
	secondRows := second["exchange_list"].([]any)
	if len(secondRows) != 23 {
		t.Fatalf("second window exchange_list = %d, want 23", len(secondRows))
	}
	if number(secondRows[0].(map[string]any)["id"]) != 101 {
		t.Fatalf("second window first exchange = %#v", secondRows[0])
	}
}

func TestZhenpingeDrawSuccess(t *testing.T) {
	env := newTestEnv(t, baseDoc)
	// 固定抽到行功散 (300005), 便于精确断言余额与物品。
	env.module.Service().pick = func([]float64) int { return 1 }

	response := env.call(http.MethodPost, "/api/v5/do_zhenpinge_lottery", map[string]any{
		"activity_id": "jianghuzhenpinge", "times": 1,
		"dataVer": 1, "currencyVersion": 1, "requestId": "draw-1",
	})
	data := dataOf(t, response)
	if number(data["remove_currency"]) != 80 {
		t.Fatalf("remove_currency = %v", data["remove_currency"])
	}
	prizes := data["prize"].([]any)
	if len(prizes) != 1 {
		t.Fatalf("prize = %#v", prizes)
	}
	prize := prizes[0].(map[string]any)
	if prize["id"] != "300005" || number(prize["num"]) != 1 {
		t.Fatalf("prize = %#v", prize)
	}
	if number(data["currency"]) != 920 {
		t.Fatalf("currency = %v, want 920", data["currency"])
	}
	if number(data["lottery_times"]) != 1 {
		t.Fatalf("lottery_times = %v, want 1", data["lottery_times"])
	}
	if number(data["dataVer"]) <= 0 {
		t.Fatalf("dataVer = %v", data["dataVer"])
	}
	role := env.role()
	if got := role.Currency("jianghuling"); got != 920 {
		t.Fatalf("role jianghuling = %d, want 920", got)
	}
	if got := role.ItemCount("xinggongsan"); got != 1 {
		t.Fatalf("xinggongsan = %d, want 1", got)
	}
}

func TestZhenpingeDrawInsufficient(t *testing.T) {
	env := newTestEnv(t, `[{"lv":10,"jianghuling":10,"zhenpinquan1":0,"items":[]}]`)
	env.module.Service().pick = func([]float64) int { return 1 }

	response := env.call(http.MethodPost, "/api/v5/do_zhenpinge_lottery", map[string]any{
		"activity_id": "jianghuzhenpinge", "times": 1,
		"dataVer": 1, "currencyVersion": 1, "requestId": "poor-1",
	})
	if code := number(response["errcode"]); code != 3 {
		t.Fatalf("errcode = %v, want 3 (errmsg=%v)", response["errcode"], response["errmsg"])
	}
	if !strings.Contains(response["errmsg"].(string), "江湖令") {
		t.Fatalf("errmsg = %v", response["errmsg"])
	}
	role := env.role()
	if got := role.Currency("jianghuling"); got != 10 {
		t.Fatalf("jianghuling = %d, want 10", got)
	}
	if got := role.String(stateKey); strings.Contains(got, "lottery_times") {
		// 账本可以不存在; 存在时也不能记下这次失败。
		var st state
		if err := json.Unmarshal([]byte(got), &st); err == nil {
			if activity := st.lookup("jianghuzhenpinge"); activity != nil && activity.LotteryTimes != 0 {
				t.Fatalf("lottery_times = %d, want 0", activity.LotteryTimes)
			}
		}
	}
}

func TestZhenpingePityReplacesPrize(t *testing.T) {
	env := newTestEnv(t, baseDoc)
	env.seedState(`{"version":1,"activities":{"jianghuzhenpinge":{"lottery_times":14}}}`)
	// 普通结果固定为行功散; 第 15 抽必须被保底 400018 替换, 且只发一份。
	env.module.Service().pick = func([]float64) int { return 1 }

	data := dataOf(t, env.call(http.MethodPost, "/api/v5/do_zhenpinge_lottery", map[string]any{
		"activity_id": "jianghuzhenpinge", "times": 1,
		"dataVer": 1, "currencyVersion": 1, "requestId": "pity-1",
	}))
	prizes := data["prize"].([]any)
	if len(prizes) != 1 {
		t.Fatalf("prize = %#v, want exactly one replaced prize", prizes)
	}
	prize := prizes[0].(map[string]any)
	if prize["id"] != "400018" || number(prize["num"]) != 1 {
		t.Fatalf("pity prize = %#v, want 400018", prize)
	}
	if number(data["lottery_times"]) != 0 {
		t.Fatalf("lottery_times = %v, want 0", data["lottery_times"])
	}
	role := env.role()
	if got := role.Currency("zhenpinquan1"); got != 101 {
		t.Fatalf("zhenpinquan1 = %d, want 101", got)
	}
	if got := role.ItemCount("xinggongsan"); got != 0 {
		t.Fatalf("xinggongsan = %d, want 0", got)
	}
}

func TestZhenpingeMultiDrawPity(t *testing.T) {
	env := newTestEnv(t, baseDoc)
	env.seedState(`{"version":1,"activities":{"jianghuzhenpinge":{"lottery_times":13}}}`)
	env.module.Service().pick = func([]float64) int { return 1 }

	data := dataOf(t, env.call(http.MethodPost, "/api/v5/do_zhenpinge_lottery", map[string]any{
		"activity_id": "jianghuzhenpinge", "times": 5,
		"dataVer": 1, "currencyVersion": 1, "requestId": "multi-1",
	}))
	if number(data["remove_currency"]) != 400 {
		t.Fatalf("remove_currency = %v, want 400", data["remove_currency"])
	}
	prizes := data["prize"].([]any)
	if len(prizes) != 5 {
		t.Fatalf("prize = %#v, want 5 entries", prizes)
	}
	// 第 2 抽 (总第 15 抽) 被保底替换; 之后从 0 重新累计到 3。
	if prizes[1].(map[string]any)["id"] != "400018" {
		t.Fatalf("second prize = %#v, want pity 400018", prizes[1])
	}
	if number(data["lottery_times"]) != 3 {
		t.Fatalf("lottery_times = %v, want 3", data["lottery_times"])
	}
	role := env.role()
	if got := role.ItemCount("xinggongsan"); got != 4 {
		t.Fatalf("xinggongsan = %d, want 4", got)
	}
	if got := role.Currency("zhenpinquan1"); got != 101 {
		t.Fatalf("zhenpinquan1 = %d, want 101", got)
	}
}

func TestZhenpingeDrawIdempotent(t *testing.T) {
	env := newTestEnv(t, baseDoc)
	env.module.Service().pick = func([]float64) int { return 1 }

	body := map[string]any{
		"activity_id": "jianghuzhenpinge", "times": 1,
		"dataVer": 1, "currencyVersion": 1, "requestId": "repeat-1",
	}
	first := dataOf(t, env.call(http.MethodPost, "/api/v5/do_zhenpinge_lottery", body))
	second := dataOf(t, env.call(http.MethodPost, "/api/v5/do_zhenpinge_lottery", body))

	firstJSON, _ := json.Marshal(first)
	secondJSON, _ := json.Marshal(second)
	if string(firstJSON) != string(secondJSON) {
		t.Fatalf("replay differs:\nfirst  %s\nsecond %s", firstJSON, secondJSON)
	}
	role := env.role()
	if got := role.Currency("jianghuling"); got != 920 {
		t.Fatalf("jianghuling = %d, want 920 (charged once)", got)
	}
	if got := role.ItemCount("xinggongsan"); got != 1 {
		t.Fatalf("xinggongsan = %d, want 1 (granted once)", got)
	}
	if got := role.Currency("zhenpinquan1"); got != 100 {
		t.Fatalf("zhenpinquan1 = %d, want 100", got)
	}

	// 同一个 requestId 换成不同 times 必须冲突, 不能回放旧结果。
	conflict := env.call(http.MethodPost, "/api/v5/do_zhenpinge_lottery", map[string]any{
		"activity_id": "jianghuzhenpinge", "times": 5,
		"dataVer": 1, "currencyVersion": 1, "requestId": "repeat-1",
	})
	if code := number(conflict["errcode"]); code != 1 {
		t.Fatalf("conflict errcode = %v, want 1", conflict["errcode"])
	}
	if !strings.Contains(conflict["errmsg"].(string), "幂等键") {
		t.Fatalf("conflict errmsg = %v", conflict["errmsg"])
	}
}

func TestZhenpingeExchangeSuccessAndStock(t *testing.T) {
	env := newTestEnv(t, baseDoc)

	body := map[string]any{
		"activity_id": "jianghuzhenpinge", "id": 1, "num": 1,
		"dataVer": 1, "currencyVersion": 1, "requestId": "exchange-1",
	}
	first := dataOf(t, env.call(http.MethodPost, "/api/v5/exchange_zhenpinge_goods", body))
	reward := first["reward"].(map[string]any)
	if reward["id"] != "200035" || number(reward["num"]) != 1 {
		t.Fatalf("reward = %#v", reward)
	}
	if number(first["exchangeCurrencyCount"]) != 90 {
		t.Fatalf("exchangeCurrencyCount = %v, want 90", first["exchangeCurrencyCount"])
	}
	role := env.role()
	if got := role.Currency("zhenpinquan1"); got != 90 {
		t.Fatalf("zhenpinquan1 = %d, want 90", got)
	}
	if got := role.ItemCount("wuhenjinbox2"); got != 1 {
		t.Fatalf("wuhenjinbox2 = %d, want 1", got)
	}

	// 同键重放: 不再扣券/发奖。
	replay := dataOf(t, env.call(http.MethodPost, "/api/v5/exchange_zhenpinge_goods", body))
	firstJSON, _ := json.Marshal(first)
	replayJSON, _ := json.Marshal(replay)
	if string(firstJSON) != string(replayJSON) {
		t.Fatalf("exchange replay differs:\nfirst  %s\nreplay %s", firstJSON, replayJSON)
	}
	role = env.role()
	if got := role.Currency("zhenpinquan1"); got != 90 {
		t.Fatalf("zhenpinquan1 after replay = %d, want 90", got)
	}
	if got := role.ItemCount("wuhenjinbox2"); got != 1 {
		t.Fatalf("wuhenjinbox2 after replay = %d, want 1", got)
	}

	// 列表的 exchangeCount 同步扣减。
	list := dataOf(t, env.call(http.MethodGet, "/api/v5/get_zhenpinge_lottery_list/jianghuzhenpinge", nil))
	row := list["exchange_list"].([]any)[0].(map[string]any)
	if number(row["exchangeCount"]) != 0 {
		t.Fatalf("exchangeCount = %v, want 0", row["exchangeCount"])
	}

	// 同一商品再换: 已达上限。
	again := env.call(http.MethodPost, "/api/v5/exchange_zhenpinge_goods", map[string]any{
		"activity_id": "jianghuzhenpinge", "id": 1, "num": 1,
		"dataVer": 1, "currencyVersion": 1, "requestId": "exchange-2",
	})
	if code := number(again["errcode"]); code != 1 {
		t.Fatalf("limit errcode = %v, want 1", again["errcode"])
	}
	if !strings.Contains(again["errmsg"].(string), "兑换上限") {
		t.Fatalf("limit errmsg = %v", again["errmsg"])
	}

	// 不属于本期 product_list 的 id 直接参数错误。
	wrongWindow := env.call(http.MethodPost, "/api/v5/exchange_zhenpinge_goods", map[string]any{
		"activity_id": "jianghuzhenpinge", "id": 101, "num": 1,
		"dataVer": 1, "currencyVersion": 1, "requestId": "exchange-4",
	})
	if code := number(wrongWindow["errcode"]); code != 1 {
		t.Fatalf("wrong-window errcode = %v, want 1", wrongWindow["errcode"])
	}

	// 库存不足: 商品 13 上限 2, 一次换 4。
	stock := env.call(http.MethodPost, "/api/v5/exchange_zhenpinge_goods", map[string]any{
		"activity_id": "jianghuzhenpinge", "id": 13, "num": 4,
		"dataVer": 1, "currencyVersion": 1, "requestId": "exchange-3",
	})
	if code := number(stock["errcode"]); code != 1 {
		t.Fatalf("stock errcode = %v, want 1", stock["errcode"])
	}
	if !strings.Contains(stock["errmsg"].(string), "库存") {
		t.Fatalf("stock errmsg = %v", stock["errmsg"])
	}
}

func TestZhenpingeExchangeInsufficientCoupons(t *testing.T) {
	env := newTestEnv(t, `[{"lv":10,"jianghuling":0,"zhenpinquan1":5,"items":[]}]`)
	response := env.call(http.MethodPost, "/api/v5/exchange_zhenpinge_goods", map[string]any{
		"activity_id": "jianghuzhenpinge", "id": 1, "num": 1,
		"dataVer": 1, "currencyVersion": 1, "requestId": "poor-exchange",
	})
	if code := number(response["errcode"]); code != 1 {
		t.Fatalf("errcode = %v, want 1", response["errcode"])
	}
	if !strings.Contains(response["errmsg"].(string), "珍品券") {
		t.Fatalf("errmsg = %v", response["errmsg"])
	}
	if got := env.role().Currency("zhenpinquan1"); got != 5 {
		t.Fatalf("zhenpinquan1 = %d, want 5", got)
	}
}

func TestZhenpingeUnknownActivity(t *testing.T) {
	env := newTestEnv(t, baseDoc)
	response := env.call(http.MethodGet, "/api/v5/get_zhenpinge_lottery_list/not_an_activity", nil)
	if code := number(response["errcode"]); code != 5 {
		t.Fatalf("errcode = %v, want 5", response["errcode"])
	}
}

func TestZhenpingeConcurrentDraws(t *testing.T) {
	env := newTestEnv(t, baseDoc)
	env.module.Service().pick = func([]float64) int { return 1 }

	const draws = 8
	var wg sync.WaitGroup
	errs := make(chan error, draws)
	for i := range draws {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := env.module.Service().Draw(context.Background(), "acc", 1, map[string]any{
				"activity_id": "jianghuzhenpinge", "times": json.Number("1"),
				"dataVer": json.Number("1"), "currencyVersion": json.Number("1"),
				"requestId": "concurrent-" + strconv.Itoa(i),
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent draw: %v", err)
		}
	}
	role := env.role()
	if got := role.Currency("jianghuling"); got != 1000-draws*80 {
		t.Fatalf("jianghuling = %d, want %d", got, 1000-draws*80)
	}
	if got := role.ItemCount("xinggongsan"); got != draws {
		t.Fatalf("xinggongsan = %d, want %d", got, draws)
	}
}
