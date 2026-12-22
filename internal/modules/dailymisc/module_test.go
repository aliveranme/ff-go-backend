package dailymisc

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

func TestEndpointCountAndOfficialCoverage(t *testing.T) {
	t.Parallel()

	module := &Module{}
	all := module.endpoints()
	if len(all) != 46 {
		t.Fatalf("endpoints() has %d entries, want 46", len(all))
	}
	officialPatterns := module.OfficialPatterns()
	if len(officialPatterns) != 42 {
		t.Fatalf("OfficialPatterns() has %d entries, want 42", len(officialPatterns))
	}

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

	seen := map[string]struct{}{}
	for _, pattern := range officialPatterns {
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

	// 私服遗留入口必须注册, 但绝不能出现在 OfficialPatterns。
	for pattern := range supplementPatterns {
		if _, exists := seen[pattern]; exists {
			t.Errorf("supplement %q must not be in OfficialPatterns", pattern)
		}
		found := false
		for _, ep := range all {
			if ep.pattern == pattern {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("supplement %q is not registered", pattern)
		}
	}
}

func TestNoOverlapWithFestival(t *testing.T) {
	t.Parallel()

	module := &Module{}
	for _, pattern := range module.OfficialPatterns() {
		if pattern == "GET /api/v5/get_all_type_point" {
			t.Fatalf("get_all_type_point belongs to festival, must not be registered here")
		}
	}
}
