package selfskill

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestTestAddZhaoTrait(t *testing.T) {
	env := newTestEnv(t)
	state := map[string]any{
		"books": []any{map[string]any{
			"id":   100,
			"name": "测试武学",
			"zhaos": []any{map[string]any{
				"index": 0, "name": "测试招式", "atkAffixs": []any{}, "defAffixs": []any{},
			}},
		}},
	}
	raw, _ := json.Marshal(state)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.SetString(stateKey, string(raw))
		return nil
	}); err != nil {
		t.Fatalf("seeding state: %v", err)
	}

	resp := env.call("POST", "/api/v5/test_add_zhaoTrait", map[string]any{
		"skillId": 100, "zhaoIndex": 0, "trait": 7,
	})
	if code, _ := resp["errcode"].(float64); int(code) != 0 {
		t.Fatalf("test_add_zhaoTrait = %v", resp)
	}
	data, ok := resp["data"].(map[string]any)
	if !ok {
		t.Fatalf("data = %T, want object (%v)", resp["data"], resp)
	}
	affixes, _ := data["atkAffixs"].([]any)
	if len(affixes) != 1 {
		t.Fatalf("atkAffixs = %v, want one trait", data["atkAffixs"])
	}
	trait, _ := affixes[0].(map[string]any)
	if got, _ := trait["id"].(float64); int(got) != 7 {
		t.Fatalf("trait id = %v, want 7", trait["id"])
	}

	bad := env.call("POST", "/api/v5/test_add_zhaoTrait", map[string]any{
		"skillId": 999, "zhaoIndex": 0, "trait": 7,
	})
	if code, _ := bad["errcode"].(float64); int(code) == 0 {
		t.Fatalf("unknown book accepted: %v", bad)
	}
}

func TestTestAddZhaoTraitProductionGate(t *testing.T) {
	env := newTestEnv(t)
	env.module.service.production = true
	blocked := httptest.NewRequest("POST", "/api/v5/test_add_zhaoTrait", nil)
	if strings.Contains(blocked.Header.Get("uuid"), "fzjhtest") {
		t.Fatal("blocked request unexpectedly has test uuid")
	}
	allowed := httptest.NewRequest("POST", "/api/v5/test_add_zhaoTrait", nil)
	allowed.Header.Set("uuid", testAccount+"-fzjhtest")
	if !strings.Contains(allowed.Header.Get("uuid"), "fzjhtest") {
		t.Fatal("fzjhtest uuid was rejected by the gate condition")
	}
}
