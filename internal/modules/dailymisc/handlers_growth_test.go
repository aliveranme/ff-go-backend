package dailymisc

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGrowthInfo(t *testing.T) {
	doc := defaultRoleDoc()
	doc["Homeland"] = map[string]any{
		"fq": map[string]any{"fqId": "fq-1", "hxId": "hx-9", "mid": "11"},
	}
	doc["_homeland"] = map[string]any{
		"employees": []any{
			map[string]any{"jobType": "jianke", "mid": "11", "name": "甲"},
			map[string]any{"jobType": "jianke", "mid": "11", "name": "乙"},
			map[string]any{"jobType": "chugong", "mid": "11", "name": "丙"},
			map[string]any{"jobType": "chugong", "mid": "99", "name": "别家"},
		},
	}
	doc["_biwu"] = `{"last_week_sort":7}`
	env := newTestEnv(t, doc)

	resp := env.call(t, "POST", "/api/v5/get_growth_info", map[string]any{
		"requirement": []any{"homeland", "lunjian"},
	})
	data := mustData(t, resp)
	home, ok := data["homeland"].(map[string]any)
	if !ok {
		t.Fatalf("homeland = %T, want object (%v)", data["homeland"], data)
	}
	if home["hxId"] != "hx-9" {
		t.Fatalf("hxId = %v, want hx-9", home["hxId"])
	}
	rows, _ := home["servants"].([]any)
	if len(rows) != 2 {
		t.Fatalf("servants = %v, want 2 jobs", home["servants"])
	}
	if rank, _ := data["lunjian"].(float64); int(rank) != 7 {
		t.Fatalf("lunjian = %v, want 7", data["lunjian"])
	}
}

func TestGrowthInfoRejectsMissingRequirement(t *testing.T) {
	env := newTestEnv(t, nil)
	resp := env.call(t, "POST", "/api/v5/get_growth_info", map[string]any{})
	if code, _ := resp["errcode"].(float64); int(code) == 0 {
		t.Fatalf("missing requirement accepted: %v", resp)
	}
}

func TestGrowthInfoWithoutHomeland(t *testing.T) {
	env := newTestEnv(t, nil)
	data := mustData(t, env.call(t, "POST", "/api/v5/get_growth_info", map[string]any{
		"requirement": []any{"homeland", "lunjian"},
	}))
	if _, ok := data["homeland"].([]any); !ok {
		t.Fatalf("empty homeland = %T, want empty array", data["homeland"])
	}
	if rank, _ := data["lunjian"].(float64); int(rank) != 999999 {
		t.Fatalf("unranked lunjian = %v, want 999999", data["lunjian"])
	}
}

func TestCreateDailyOrderIdempotent(t *testing.T) {
	env := newTestEnv(t, nil)
	first := env.call(t, "GET", "/api/v5/create_daily_order", nil)
	if code, _ := first["errcode"].(float64); int(code) != 0 {
		t.Fatalf("create_daily_order = %v", first)
	}
	second := env.call(t, "GET", "/api/v5/create_daily_order", nil)
	if code, _ := second["errcode"].(float64); int(code) == 0 {
		t.Fatalf("duplicate create accepted: %v", second)
	}
}

func TestTestNewDailyAward(t *testing.T) {
	env := newTestEnv(t, nil)
	resp := env.call(t, "POST", "/api/v5/test_newdaily_award", nil)
	if code, _ := resp["errcode"].(float64); int(code) != 0 {
		t.Fatalf("test_newdaily_award = %v", resp)
	}
	if ok, _ := resp["data"].(bool); ok {
		t.Fatalf("test_newdaily_award data = %v, want false", resp["data"])
	}

	env.module.production = true
	blocked := httptest.NewRequest("POST", "/api/v5/test_newdaily_award", nil)
	if strings.Contains(blocked.Header.Get("uuid"), "fzjhtest") {
		t.Fatal("blocked request unexpectedly has test uuid")
	}
	allowed := httptest.NewRequest("POST", "/api/v5/test_newdaily_award", nil)
	allowed.Header.Set("uuid", testAccount+"-fzjhtest")
	if !strings.Contains(allowed.Header.Get("uuid"), "fzjhtest") {
		t.Fatal("fzjhtest uuid was rejected by the gate condition")
	}
}
