package festival

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const routesFile = "../../../docs/compat/official-routes.json"

func normalizePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			parts[i] = "{}"
		}
	}
	return strings.Join(parts, "/")
}

func TestOfficialPatternsMatchOfficialRouteTable(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(routesFile)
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
		official[route.Method+" "+normalizePath(route.Path)] = struct{}{}
	}

	module := &Module{}
	patterns := module.OfficialPatterns()
	if len(patterns) != 75 {
		t.Fatalf("OfficialPatterns() has %d entries, want 75", len(patterns))
	}

	seen := map[string]struct{}{}
	for _, pattern := range patterns {
		if _, duplicate := seen[pattern]; duplicate {
			t.Errorf("duplicate pattern %q", pattern)
		}
		seen[pattern] = struct{}{}

		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Errorf("pattern %q has no method", pattern)
			continue
		}
		if _, exists := official[method+" "+normalizePath(path)]; !exists {
			t.Errorf("pattern %q is not in official-routes.json", pattern)
		}
	}
}

func TestUnimplementedEndpointsAreNotRegistered(t *testing.T) {
	t.Parallel()

	module := &Module{}
	registered := map[string]struct{}{}
	for _, pattern := range module.OfficialPatterns() {
		registered[pattern] = struct{}{}
	}
	// 这些端点归别的模块 (activities/shop), 本模块绝不能抢注册。
	skipped := []string{
		"GET /api/v5/do_mingren_lottery/{times}",
		"POST /api/v5/get_luck_box_good",
		"POST /api/v5/buy_luck_box_good",
		"POST /api/v5/add_training_task_point",
		"POST /api/v5/refresh_training_task_list",
		"POST /api/v5/get_training_task_reward",
		"POST /api/v5/exchange_award_to_sachet_new",
		"GET /api/v5/get_limit_package/{itemId}",
		"POST /api/v5/check_pay_sign",
	}
	for _, pattern := range skipped {
		if _, ok := registered[pattern]; ok {
			t.Errorf("skipped endpoint %q must not be registered by festival", pattern)
		}
	}
}

func TestEmbeddedContentLoads(t *testing.T) {
	t.Parallel()

	content, err := loadContent()
	if err != nil {
		t.Fatalf("loadContent() error = %v", err)
	}
	if len(content.goods.Catalog) != 300 {
		t.Errorf("catalog rows = %d, want 300", len(content.goods.Catalog))
	}
	if len(content.config.Wumen) != 13 {
		t.Errorf("wumen tasks = %d, want 13", len(content.config.Wumen))
	}
	if len(content.config.Waking.Gifts) != 14 {
		t.Errorf("waking gifts = %d, want 14", len(content.config.Waking.Gifts))
	}
	if len(content.config.Mibao.Windows) != 6 {
		t.Errorf("mibao windows = %d, want 6", len(content.config.Mibao.Windows))
	}
	if len(content.config.YBConsume) != 6 {
		t.Errorf("ybconsume tiers = %d, want 6", len(content.config.YBConsume))
	}
	if len(content.config.Caishenbang.Tiers) != 9 {
		t.Errorf("caishenbang tiers = %d, want 9", len(content.config.Caishenbang.Tiers))
	}
	entry, ok := content.storeGoods("300142")
	if !ok || entry.ItemID != "fenshenfu" {
		t.Errorf("storeGoods(300142) = %+v, %v; want fenshenfu", entry, ok)
	}
	if _, ok := content.storeGoods("999999"); ok {
		t.Error("storeGoods(999999) resolved an unknown goods key")
	}
}
