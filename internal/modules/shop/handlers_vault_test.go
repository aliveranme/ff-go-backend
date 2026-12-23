package shop

import "testing"

func TestAddCurrencyUnregisteredUsesPrivateLedger(t *testing.T) {
	env := newTestEnv(t)
	first := env.call(t, "POST", pathAddCurrency, map[string]any{
		"shop_id": "private_points", "number": 2,
	})
	data := mustData(t, first)
	if got, _ := data["total_points"].(float64); int(got) != 2 {
		t.Fatalf("first total_points = %v, want 2", data["total_points"])
	}
	second := env.call(t, "POST", pathAddCurrency, map[string]any{
		"shop_id": "private_points", "number": 3,
	})
	data = mustData(t, second)
	if got, _ := data["total_points"].(float64); int(got) != 5 {
		t.Fatalf("second total_points = %v, want 5", data["total_points"])
	}
	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("load role: %v", err)
	}
	if got := intAt(stateOf(role).sub("add"), "private_points"); got != 5 {
		t.Fatalf("_shop.add.private_points = %d, want 5", got)
	}
}
