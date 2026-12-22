package intelligence

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestGetIntelligenceDataStates(t *testing.T) {
	env := newTestEnv(t, false)

	response := env.call(http.MethodGet, pathGetData, nil)
	failOf(t, response, codeNotUploaded, "")
	initial := dataOf(t, response)
	if got := len(idsOf(t, initial, "bought_intelligence_list")); got != 0 {
		t.Fatalf("initial bought_intelligence_list = %d rows, want 0", got)
	}
	if got := len(idsOf(t, initial, "bought_technique_list")); got != 0 {
		t.Fatalf("initial bought_technique_list = %d rows, want 0", got)
	}
	firstVersion := intAt(t, initial, "dataVer")
	if firstVersion == 0 {
		t.Fatal("dataVer must be non-zero")
	}

	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000", "10001"},
		"technique_list":    []any{"30000"},
		"currency_type":     2,
		"price":             100,
	}))

	response = env.call(http.MethodGet, pathGetData, nil)
	failOf(t, response, codeBusiness, "")
	pending := dataOf(t, response)
	if got := intAt(t, pending, "currency_type"); got != 2 {
		t.Fatalf("currency_type = %d, want 2", got)
	}
	if got := intAt(t, pending, "price"); got != 100 {
		t.Fatalf("price = %d, want 100", got)
	}
	if _, exists := pending["intelligence_list"]; exists {
		t.Fatalf("unbought response must not include intelligence_list (data = %v)", pending)
	}
	if got := intAt(t, pending, "dataVer"); got <= firstVersion {
		t.Fatalf("dataVer = %d, want > %d", got, firstVersion)
	}

	failOf(t, env.call(http.MethodGet, pathBuy, nil), codeBusiness, "购买失败，你的银票不足")
	failOf(t, env.call(http.MethodGet, pathGetData, nil), codeBusiness, "")

	env.setCurrency("yinpiao", 500)
	bought := mustOK(t, env.call(http.MethodGet, pathBuy, nil))
	if got := intAt(t, bought, "currency_type"); got != 2 {
		t.Fatalf("buy currency_type = %d, want 2", got)
	}
	if got := intAt(t, bought, "remove_price"); got != 100 {
		t.Fatalf("remove_price = %d, want 100", got)
	}
	boughtItems := itemsOf(t, bought, "intelligence_list")
	if len(boughtItems) != 2 {
		t.Fatalf("buy intelligence_list = %d rows, want 2", len(boughtItems))
	}
	for at, want := range []string{"10000", "10001"} {
		if got, _ := boughtItems[at]["id"].(string); got != want {
			t.Fatalf("buy intelligence_list[%d].id = %q, want %q", at, got, want)
		}
		if got := intAt(t, boughtItems[at], "is_read"); got != 0 {
			t.Fatalf("buy intelligence_list[%d].is_read = %d, want 0", at, got)
		}
	}
	if got := env.role().Currency("yinpiao"); got != 400 {
		t.Fatalf("yinpiao = %d, want 400 after paying 100", got)
	}

	response = env.call(http.MethodGet, pathGetData, nil)
	if got := codeOf(t, response); got != 0 {
		t.Fatalf("purchased errcode = %d, want 0 (response = %v)", got, response)
	}
	purchased := dataOf(t, response)
	items := itemsOf(t, purchased, "intelligence_list")
	if len(items) != 2 {
		t.Fatalf("purchased intelligence_list = %d rows, want 2", len(items))
	}
	if got := intAt(t, purchased, "price"); got != 100 {
		t.Fatalf("purchased price = %d, want 100", got)
	}
	if got := env.role().String(stateKey); got == "" {
		t.Fatal("_intelligence must be persisted on the role document")
	}
}

func TestUploadValidation(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
	}{
		{"missing intelligence_list", map[string]any{
			"technique_list": []any{}, "currency_type": 2, "price": 10,
		}},
		{"missing technique_list", map[string]any{
			"intelligence_list": []any{"10000"}, "currency_type": 2, "price": 10,
		}},
		{"intelligence_list not array", map[string]any{
			"intelligence_list": "10000", "technique_list": []any{}, "currency_type": 2, "price": 10,
		}},
		{"technique_list not array", map[string]any{
			"intelligence_list": []any{"10000"}, "technique_list": "30000", "currency_type": 2, "price": 10,
		}},
		{"currency_type not numeric", map[string]any{
			"intelligence_list": []any{"10000"}, "technique_list": []any{}, "currency_type": "abc", "price": 10,
		}},
		{"currency_type negative", map[string]any{
			"intelligence_list": []any{"10000"}, "technique_list": []any{}, "currency_type": -1, "price": 10,
		}},
		{"price negative", map[string]any{
			"intelligence_list": []any{"10000"}, "technique_list": []any{}, "currency_type": 2, "price": -1,
		}},
		{"price missing", map[string]any{
			"intelligence_list": []any{"10000"}, "technique_list": []any{}, "currency_type": 2,
		}},
		{"both lists empty", map[string]any{
			"intelligence_list": []any{}, "technique_list": []any{}, "currency_type": 2, "price": 10,
		}},
		{"object id", map[string]any{
			"intelligence_list": []any{map[string]any{"id": 10000}}, "technique_list": []any{},
			"currency_type": 2, "price": 10,
		}},
		{"blank id", map[string]any{
			"intelligence_list": []any{"  "}, "technique_list": []any{},
			"currency_type": 2, "price": 10,
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			env := newTestEnv(t, false)
			failOf(t, env.call(http.MethodPost, pathUpload, testCase.body), codeBusiness, "参数错误")
			if got := env.role().String(stateKey); got != "" {
				t.Fatalf("invalid upload persisted state: %s", got)
			}
		})
	}
}

func TestUploadAcceptsNumericStringsAndNumbers(t *testing.T) {
	env := newTestEnv(t, false)
	// 空 Lua 表在部分 JSON 编码器里是 {}; PHP is_array({}) 为真, 这里同样接受。
	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{10000},
		"technique_list":    map[string]any{},
		"currency_type":     "2",
		"price":             "10",
	}))
	response := env.call(http.MethodGet, pathGetData, nil)
	failOf(t, response, codeBusiness, "")
	data := dataOf(t, response)
	if got := intAt(t, data, "currency_type"); got != 2 {
		t.Fatalf("currency_type = %d, want 2", got)
	}
	if got := intAt(t, data, "price"); got != 10 {
		t.Fatalf("price = %d, want 10", got)
	}

	env.setCurrency("yinpiao", 10)
	mustOK(t, env.call(http.MethodGet, pathBuy, nil))
	items := itemsOf(t, dataOf(t, env.call(http.MethodGet, pathGetData, nil)), "intelligence_list")
	if len(items) != 1 {
		t.Fatalf("intelligence_list = %d rows, want 1", len(items))
	}
	if got, _ := items[0]["id"].(string); got != "10000" {
		t.Fatalf("numeric id echoed as %q, want %q", got, "10000")
	}
}

func TestDuplicateUploadAndBuy(t *testing.T) {
	env := newTestEnv(t, false)
	failOf(t, env.call(http.MethodGet, pathBuy, nil), codeBusiness, "当前没有情报可以购买")

	body := map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{},
		"currency_type":     1,
		"price":             10,
	}
	mustOK(t, env.call(http.MethodPost, pathUpload, body))
	failOf(t, env.call(http.MethodPost, pathUpload, body), codeBusiness, "今日情报已经存在，无需再次上传")

	mustOK(t, env.call(http.MethodGet, pathBuy, nil))
	failOf(t, env.call(http.MethodGet, pathBuy, nil), codeBusiness, "今日已经购买情报，无需重复购买")
}

func TestFreePurchaseDoesNotCharge(t *testing.T) {
	env := newTestEnv(t, false)
	env.setCurrency("yinpiao", 800)
	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{},
		"currency_type":     1,
		"price":             300,
	}))
	bought := mustOK(t, env.call(http.MethodGet, pathBuy, nil))
	if got := intAt(t, bought, "remove_price"); got != 300 {
		t.Fatalf("remove_price = %d, want 300", got)
	}
	if got := env.role().Currency("yinpiao"); got != 800 {
		t.Fatalf("yinpiao = %d, want 800 (currency_type 1 is settled by the client)", got)
	}
	if got := env.ledgerBalance("yuanbao"); got != 0 {
		t.Fatalf("yuanbao = %d, want 0", got)
	}
}

func TestUnsupportedCurrencyType(t *testing.T) {
	env := newTestEnv(t, false)
	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{},
		"currency_type":     9,
		"price":             10,
	}))
	failOf(t, env.call(http.MethodGet, pathBuy, nil), codeBusiness, "参数错误")
	failOf(t, env.call(http.MethodGet, pathGetData, nil), codeBusiness, "")
	if got := len(env.state().Purchased); got != 0 {
		t.Fatalf("purchased rows = %d, want 0 after a rejected currency type", got)
	}
}

func TestYuanbaoPurchase(t *testing.T) {
	env := newTestEnv(t, false)
	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{"30000"},
		"currency_type":     3,
		"price":             50,
	}))
	failOf(t, env.call(http.MethodGet, pathBuy, nil), codeBusiness, "购买失败，你的元宝不足")

	env.credit("yuanbao", 120)
	mustOK(t, env.call(http.MethodGet, pathBuy, nil))
	if got := env.ledgerBalance("yuanbao"); got != 70 {
		t.Fatalf("yuanbao wallet = %d, want 70", got)
	}
	if got := env.role().Int("yuanbao"); got != 70 {
		t.Fatalf("yuanbao mirror = %d, want 70", got)
	}
}

func TestReadProgressIdempotent(t *testing.T) {
	env := newTestEnv(t, false)
	failOf(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "10000", "intelligence_type": 1,
	}), codeBusiness, "当前没有情报可阅读")

	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000", "10001"},
		"technique_list":    []any{"30000"},
		"currency_type":     1,
		"price":             10,
	}))
	failOf(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "10000", "intelligence_type": 1,
	}), codeBusiness, "今天还没有购买情报，无法阅读")

	mustOK(t, env.call(http.MethodGet, pathBuy, nil))
	failOf(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "99999", "intelligence_type": 1,
	}), codeBusiness, "参数错误")

	before := env.state()
	mustOK(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "10000", "intelligence_type": 1,
	}))
	mustOK(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "10000", "intelligence_type": 1,
	}))
	after := env.state()
	if !after.Daily.Intelligence[0].Read {
		t.Fatal("daily intelligence 10000 must be read")
	}
	if before.Daily.Intelligence[0].Read {
		t.Fatal("daily intelligence 10000 was already read before the call")
	}
	for _, row := range after.Purchased {
		if row.ID == "10000" && !row.Read {
			t.Fatal("purchased row 10000 must be read")
		}
	}

	mustOK(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "10001", "intelligence_type": 2,
	}))
	items := itemsOf(t, dataOf(t, env.call(http.MethodGet, pathGetData, nil)), "intelligence_list")
	for _, item := range items {
		id, _ := item["id"].(string)
		want := int64(0)
		if id == "10000" || id == "10001" {
			want = 1
		}
		if got := intAt(t, item, "is_read"); got != want {
			t.Fatalf("intelligence %s is_read = %d, want %d", id, got, want)
		}
	}

	mustOK(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "30000", "intelligence_type": 3,
	}))
	techniques := itemsOf(t, dataOf(t, env.call(http.MethodGet, pathTechniqueList, nil)), "technique_list")
	if len(techniques) != 1 {
		t.Fatalf("technique_list = %d rows, want 1", len(techniques))
	}
	if got, _ := techniques[0]["id"].(string); got != "30000" {
		t.Fatalf("technique id = %q, want 30000", got)
	}
	if got := intAt(t, techniques[0], "is_read"); got != 1 {
		t.Fatalf("technique is_read = %d, want 1", got)
	}

	failOf(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "88888", "intelligence_type": 3,
	}), codeBusiness, "没有秘辛可以阅读")
	failOf(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "10000", "intelligence_type": 9,
	}), codeBusiness, "参数错误")
}

func TestTechniqueListUnlock(t *testing.T) {
	env := newTestEnv(t, false)
	empty := mustOK(t, env.call(http.MethodGet, pathTechniqueList, nil))
	if got := itemsOf(t, empty, "technique_list"); len(got) != 0 {
		t.Fatalf("technique_list before buying = %d rows, want 0", len(got))
	}

	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{"30000", "30001"},
		"currency_type":     1,
		"price":             10,
	}))
	before := mustOK(t, env.call(http.MethodGet, pathTechniqueList, nil))
	if got := itemsOf(t, before, "technique_list"); len(got) != 0 {
		t.Fatalf("technique_list before purchase = %d rows, want 0", len(got))
	}

	mustOK(t, env.call(http.MethodGet, pathBuy, nil))
	after := itemsOf(t, mustOK(t, env.call(http.MethodGet, pathTechniqueList, nil)), "technique_list")
	if len(after) != 2 {
		t.Fatalf("technique_list after purchase = %d rows, want 2", len(after))
	}
	if got, _ := after[0]["id"].(string); got != "30000" {
		t.Fatalf("technique_list[0].id = %q, want 30000", got)
	}
	if got := intAt(t, after[0], "is_read"); got != 0 {
		t.Fatalf("technique_list[0].is_read = %d, want 0", got)
	}
}

func TestDailyResetKeepsPurchases(t *testing.T) {
	env := newTestEnv(t, false)
	env.setCurrency("yinpiao", 500)
	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{"30000"},
		"currency_type":     2,
		"price":             100,
	}))
	mustOK(t, env.call(http.MethodGet, pathBuy, nil))
	mustOK(t, env.call(http.MethodPost, pathRead, map[string]any{
		"intelligence_id": "30000", "intelligence_type": 3,
	}))

	env.now = env.now.Add(24 * time.Hour)
	response := env.call(http.MethodGet, pathGetData, nil)
	failOf(t, response, codeNotUploaded, "")
	rolled := dataOf(t, response)
	if got := idsOf(t, rolled, "bought_intelligence_list"); len(got) != 1 || got[0] != "10000" {
		t.Fatalf("bought_intelligence_list = %v, want [10000]", got)
	}
	if got := idsOf(t, rolled, "bought_technique_list"); len(got) != 1 || got[0] != "30000" {
		t.Fatalf("bought_technique_list = %v, want [30000]", got)
	}

	techniques := itemsOf(t, mustOK(t, env.call(http.MethodGet, pathTechniqueList, nil)), "technique_list")
	if len(techniques) != 1 {
		t.Fatalf("technique_list after rollover = %d rows, want 1", len(techniques))
	}
	if got := intAt(t, techniques[0], "is_read"); got != 1 {
		t.Fatalf("technique read flag after rollover = %d, want 1", got)
	}

	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"20000"},
		"technique_list":    []any{},
		"currency_type":     2,
		"price":             100,
	}))
	failOf(t, env.call(http.MethodGet, pathGetData, nil), codeBusiness, "")
	mustOK(t, env.call(http.MethodGet, pathBuy, nil))
	if got := env.role().Currency("yinpiao"); got != 300 {
		t.Fatalf("yinpiao = %d, want 300 (charged once per day)", got)
	}
}

func TestDeleteRoutes(t *testing.T) {
	env := newTestEnv(t, false)
	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{"30000"},
		"currency_type":     1,
		"price":             10,
	}))
	mustOK(t, env.call(http.MethodGet, pathBuy, nil))

	mustOK(t, env.call(http.MethodGet, pathDeleteDay, nil))
	response := env.call(http.MethodGet, pathGetData, nil)
	failOf(t, response, codeNotUploaded, "")
	data := dataOf(t, response)
	if got := idsOf(t, data, "bought_intelligence_list"); len(got) != 1 || got[0] != "10000" {
		t.Fatalf("bought_intelligence_list after delete_day = %v, want [10000]", got)
	}
	if got := idsOf(t, data, "bought_technique_list"); len(got) != 1 || got[0] != "30000" {
		t.Fatalf("bought_technique_list after delete_day = %v, want [30000]", got)
	}
	failOf(t, env.call(http.MethodGet, pathDeleteDay, nil), codeBusiness, "缓存不存在，删除失败")

	mustOK(t, env.call(http.MethodPost, pathDeleteBought, map[string]any{"type": 2}))
	if got := itemsOf(t, mustOK(t, env.call(http.MethodGet, pathTechniqueList, nil)), "technique_list"); len(got) != 0 {
		t.Fatalf("technique_list after delete_bought type=2 = %d rows, want 0", len(got))
	}
	if got := len(env.state().Purchased); got != 1 {
		t.Fatalf("purchased rows after delete_bought type=2 = %d, want 1", got)
	}

	failOf(t, env.call(http.MethodPost, pathDeleteBought, map[string]any{"type": 3}), codeBusiness, "参数错误")
	mustOK(t, env.call(http.MethodPost, pathDeleteBought, map[string]any{"type": 1}))
	if got := len(env.state().Purchased); got != 0 {
		t.Fatalf("purchased rows after delete_bought type=1 = %d, want 0", got)
	}
	failOf(t, env.call(http.MethodPost, pathDeleteBought, map[string]any{"type": 1}), codeBusiness, "数据不存在")

	data = dataOf(t, env.call(http.MethodGet, pathGetData, nil))
	if got := len(idsOf(t, data, "bought_intelligence_list")); got != 0 {
		t.Fatalf("bought_intelligence_list = %d rows, want 0", got)
	}
	if got := len(idsOf(t, data, "bought_technique_list")); got != 0 {
		t.Fatalf("bought_technique_list = %d rows, want 0", got)
	}
}

func TestDeleteRouteProductionGate(t *testing.T) {
	env := newTestEnv(t, true)
	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{},
		"currency_type":     1,
		"price":             10,
	}))

	for _, call := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, pathDeleteDay, nil},
		{http.MethodPost, pathDeleteBought, map[string]any{"type": 1}},
	} {
		response, status := env.callAs(call.method, call.path, call.body, testAccount)
		if status != http.StatusNotFound {
			t.Fatalf("%s %s status = %d, want 404", call.method, call.path, status)
		}
		if response != nil {
			t.Fatalf("%s %s returned a payload on 404: %v", call.method, call.path, response)
		}
	}

	testAccountID := testAccount + "-fzjhtest"
	env.seedRole(testAccountID)
	mustOK(t, func() map[string]any {
		response, status := env.callAs(http.MethodPost, pathUpload, map[string]any{
			"intelligence_list": []any{"10000"},
			"technique_list":    []any{},
			"currency_type":     1,
			"price":             10,
		}, testAccountID)
		if status != http.StatusOK {
			t.Fatalf("fzjhtest upload status = %d, want 200", status)
		}
		return response
	}())

	response, status := env.callAs(http.MethodGet, pathDeleteDay, nil, testAccountID)
	if status != http.StatusOK {
		t.Fatalf("fzjhtest status = %d, want 200", status)
	}
	if got := codeOf(t, response); got != 0 {
		t.Fatalf("fzjhtest delete_day errcode = %d, want 0", got)
	}

	// 非测试路由在生产环境照常可用 (账号 acc 今日已上传待购买)。
	response, status = env.callAs(http.MethodGet, pathGetData, nil, testAccount)
	if status != http.StatusOK {
		t.Fatalf("get_intelligence_data status = %d, want 200", status)
	}
	failOf(t, response, codeBusiness, "")
}

func TestReadInputValidation(t *testing.T) {
	env := newTestEnv(t, false)
	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{},
		"currency_type":     1,
		"price":             10,
	}))
	mustOK(t, env.call(http.MethodGet, pathBuy, nil))

	for _, body := range []map[string]any{
		{"intelligence_id": 10000, "intelligence_type": 1},
		{"intelligence_id": "10000"},
		{"intelligence_id": "   ", "intelligence_type": 1},
		{"intelligence_type": 1},
	} {
		failOf(t, env.call(http.MethodPost, pathRead, body), codeBusiness, "参数错误")
	}
}

func TestCorruptState(t *testing.T) {
	env := newTestEnv(t, false)
	env.seed(stateKey, "{not json")
	failOf(t, env.call(http.MethodGet, pathGetData, nil), codeBusiness, "情报数据读取失败")
	failOf(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{},
		"currency_type":     1,
		"price":             10,
	}), codeBusiness, "情报数据读取失败")
}

func TestConcurrentBuyChargesOnce(t *testing.T) {
	env := newTestEnv(t, false)
	env.setCurrency("yinpiao", 1000)
	mustOK(t, env.call(http.MethodPost, pathUpload, map[string]any{
		"intelligence_list": []any{"10000"},
		"technique_list":    []any{},
		"currency_type":     2,
		"price":             300,
	}))

	results := make(chan error, 2)
	var wait sync.WaitGroup
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, err := env.module.Service().BuyDayIntelligence(context.Background(), testAccount, testUserID)
			results <- err
		}()
	}
	wait.Wait()
	close(results)

	var succeeded, failed int
	for err := range results {
		if err == nil {
			succeeded++
		} else {
			failed++
		}
	}
	if succeeded != 1 || failed != 1 {
		t.Fatalf("concurrent buys: %d succeeded, %d failed; want 1/1", succeeded, failed)
	}
	if got := env.role().Currency("yinpiao"); got != 700 {
		t.Fatalf("yinpiao = %d, want 700 (charged exactly once)", got)
	}
	if got := len(env.state().Purchased); got != 1 {
		t.Fatalf("purchased rows = %d, want 1", got)
	}
}
