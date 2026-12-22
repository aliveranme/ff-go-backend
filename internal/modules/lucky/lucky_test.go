package lucky

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestLuckyPointPanelAndBoxPurchase(t *testing.T) {
	doc := defaultRoleDoc()
	doc["haoyuntongbao"] = int64(1000)
	env := newTestEnv(t, doc)

	panel := mustData(t, env.call(t, "GET", "/api/v5/get_lucky_point", nil))
	if got := dataInt(t, panel, "total_point"); got != 1000 {
		t.Fatalf("total_point = %d, want 1000", got)
	}
	if got := dataInt(t, panel, "point_left"); got != 5 {
		t.Fatalf("point_left = %d, want 5", got)
	}
	if got := dataInt(t, panel, "yuanbao_left"); got != 10 {
		t.Fatalf("yuanbao_left = %d, want 10", got)
	}

	env.credit(t, "yuanbao", 3000)
	bought := mustData(t, env.call(t, "POST", "/api/v5/buy_luckybox",
		map[string]any{"type": "lucky_point", "num": 1}))
	if got := dataInt(t, bought, "total_point"); got != 900 {
		t.Fatalf("total_point after 1 point box = %d, want 900", got)
	}
	if got := dataInt(t, bought, "point_left"); got != 4 {
		t.Fatalf("point_left after 1 point box = %d, want 4", got)
	}
	if got := dataInt(t, bought, "yuanbao"); got != 3000 {
		t.Fatalf("yuanbao = %d, want 3000", got)
	}
	if got := dataInt(t, bought, "dataVer"); got <= 0 {
		t.Fatalf("dataVer = %d, want > 0", got)
	}

	bought = mustData(t, env.call(t, "POST", "/api/v5/buy_luckybox",
		map[string]any{"type": "yuanbao", "num": 1}))
	if got := dataInt(t, bought, "yuanbao"); got != 2712 {
		t.Fatalf("yuanbao after 1 box = %d, want 2712", got)
	}
	if got := dataInt(t, bought, "yuanbao_left"); got != 9 {
		t.Fatalf("yuanbao_left = %d, want 9", got)
	}

	// used=1, 再买 5 个就是 6 > 上限 5, 官方先判 num+used>limit。
	mustFail(t, env.call(t, "POST", "/api/v5/buy_luckybox",
		map[string]any{"type": "lucky_point", "num": 5}), "今日兑换已达上限")

	// 剩余 4 个名额用 1 个档补齐。
	for range 4 {
		bought = mustData(t, env.call(t, "POST", "/api/v5/buy_luckybox",
			map[string]any{"type": "lucky_point", "num": 1}))
	}
	if got := dataInt(t, bought, "point_left"); got != 0 {
		t.Fatalf("point_left = %d, want 0", got)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/buy_luckybox",
		map[string]any{"type": "lucky_point", "num": 1}), "今日兑换已达上限")

	st := env.state(t)
	if st.Boxes.LuckyPoint != 5 {
		t.Fatalf("_lucky boxes = %+v, want 5 lucky_point boxes", st.Boxes)
	}
	if st.Boxes.Yuanbao != 1 {
		t.Fatalf("_lucky yuanbao boxes = %d, want 1", st.Boxes.Yuanbao)
	}
	if got := env.role(t).Currency("haoyuntongbao"); got != 500 {
		t.Fatalf("haoyuntongbao = %d, want 500", got)
	}
}

func TestBuyLuckyBoxValidation(t *testing.T) {
	env := newTestEnv(t, nil)

	mustFail(t, env.call(t, "POST", "/api/v5/buy_luckybox", map[string]any{"num": 1}), "invalid param")
	mustFail(t, env.call(t, "POST", "/api/v5/buy_luckybox", map[string]any{"type": "lucky_point"}), "invalid param")
	mustFail(t, env.call(t, "POST", "/api/v5/buy_luckybox",
		map[string]any{"type": "lucky_point", "num": 2}), "wrong num")
	mustFail(t, env.call(t, "POST", "/api/v5/buy_luckybox",
		map[string]any{"type": "diamond", "num": 1}), "wrong num")
	mustFail(t, env.call(t, "POST", "/api/v5/buy_luckybox",
		map[string]any{"type": "lucky_point", "num": 0}), "wrong num")
	// 余额为 0: 官方先判余额再判上限。
	mustFail(t, env.call(t, "POST", "/api/v5/buy_luckybox",
		map[string]any{"type": "lucky_point", "num": 1}), "积分不足")
	mustFail(t, env.call(t, "POST", "/api/v5/buy_luckybox",
		map[string]any{"type": "yuanbao", "num": 1}), "元宝不足")
}

func TestDelMoneyCeilingGatedInProduction(t *testing.T) {
	env := newTestEnv(t, nil, WithProduction(true))

	if status, _ := env.status(t, testAccount, "POST", "/api/v5/del_money_ceiling", nil); status != 404 {
		t.Fatalf("status = %d, want 404 for production account", status)
	}

	const testUUID = "acct-lucky-fzjhtest"
	env.seed(t, testUUID, defaultRoleDoc())
	if err := env.roles.Update(t.Context(), testUUID, testUserID, func(role *roledata.Role) error {
		st := loadState(role)
		st.Ceiling = ceilingState{Money: 500, Prize: 2}
		st.Boxes.LuckyPoint = 3
		return saveState(role, st)
	}); err != nil {
		t.Fatalf("seeding ceiling: %v", err)
	}

	response := env.callAs(t, testUUID, "POST", "/api/v5/del_money_ceiling", nil)
	if code := errcode(response); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	role, err := env.roles.Load(t.Context(), testUUID, testUserID)
	if err != nil {
		t.Fatalf("loading test role: %v", err)
	}
	st := loadState(role)
	if st.Ceiling.Money != 0 || st.Ceiling.Prize != 0 {
		t.Fatalf("ceiling = %+v, want cleared", st.Ceiling)
	}
	if st.Boxes.LuckyPoint != 3 {
		t.Fatalf("boxes = %+v, want box usage preserved", st.Boxes)
	}
}

func TestDelMoneyCeilingOpenOutsideProduction(t *testing.T) {
	env := newTestEnv(t, nil)
	if status, _ := env.status(t, testAccount, "POST", "/api/v5/del_money_ceiling", nil); status != 200 {
		t.Fatalf("status = %d, want 200 outside production", status)
	}
}

func TestConcurrentBoxPurchasesRespectLimit(t *testing.T) {
	doc := defaultRoleDoc()
	doc["haoyuntongbao"] = int64(10000)
	env := newTestEnv(t, doc)

	const attempts = 20
	var wg sync.WaitGroup
	results := make(chan int64, attempts)
	for range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response, err := env.request(testAccount, "POST", "/api/v5/buy_luckybox",
				map[string]any{"type": "lucky_point", "num": 1})
			if err != nil {
				results <- -1
				return
			}
			results <- errcode(response)
		}()
	}
	wg.Wait()
	close(results)

	success, failures := 0, 0
	for code := range results {
		switch code {
		case 0:
			success++
		case 1:
			failures++
		default:
			t.Fatalf("unexpected errcode %d", code)
		}
	}
	if success != 5 || failures != attempts-5 {
		t.Fatalf("success = %d, failures = %d; want 5/%d", success, failures, attempts-5)
	}
	st := env.state(t)
	if st.Boxes.LuckyPoint != 5 {
		t.Fatalf("lucky_point boxes = %d, want 5", st.Boxes.LuckyPoint)
	}
	if got := env.role(t).Currency("haoyuntongbao"); got != 9500 {
		t.Fatalf("haoyuntongbao = %d, want 9500 (5 boxes × 100)", got)
	}
}

func TestOfficialPatternsMatchLuckyRoutes(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../../../docs/compat/official-routes.json")
	if err != nil {
		t.Fatalf("reading official route table: %v", err)
	}
	var table struct {
		Routes []struct {
			Method   string   `json:"Method"`
			Path     string   `json:"Path"`
			Patterns []string `json:"Patterns"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatalf("decoding official route table: %v", err)
	}
	official := map[string]struct{}{}
	for _, route := range table.Routes {
		official[route.Method+" "+normalizeRoutePath(route.Path)] = struct{}{}
	}

	module := &Module{}
	patterns := module.OfficialPatterns()
	if len(patterns) != 3 {
		t.Fatalf("OfficialPatterns() has %d entries, want 3", len(patterns))
	}
	for _, pattern := range patterns {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Fatalf("pattern %q has no method", pattern)
		}
		if _, exists := official[method+" "+normalizeRoutePath(path)]; !exists {
			t.Errorf("pattern %q is not in official-routes.json", pattern)
		}
	}
}

func normalizeRoutePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			parts[i] = "{}"
		}
	}
	return strings.Join(parts, "/")
}
