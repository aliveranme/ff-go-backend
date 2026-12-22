package account

import "testing"

func TestAccountStateAndInfo(t *testing.T) {
	env := newExtraEnv(t)
	const accountID = "acct-state"
	if err := env.mod.store.EnsureAccount(t.Context(), accountID, "test"); err != nil {
		t.Fatalf("EnsureAccount: %v", err)
	}
	userID, err := env.mod.store.CreateRole(t.Context(), accountID, "状态侠客")
	if err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	state := env.call("POST", "/api/v5/get_account_state", accountID, userID, nil)
	data, ok := state["data"].(map[string]any)
	if !ok {
		t.Fatalf("get_account_state = %v", state)
	}
	if data["account_id"] != accountID {
		t.Fatalf("account_id = %v", data["account_id"])
	}
	if got, _ := data["userid"].(float64); int64(got) != userID {
		t.Fatalf("userid = %v, want %d", data["userid"], userID)
	}

	info := env.call("POST", "/api/v5/view_account_info", accountID, userID, nil)
	data, ok = info["data"].(map[string]any)
	if !ok {
		t.Fatalf("view_account_info = %v", info)
	}
	roles, _ := data["roles"].([]any)
	if len(roles) != 1 {
		t.Fatalf("roles = %v, want 1", data["roles"])
	}
	role := roles[0].(map[string]any)
	if role["name"] != "状态侠客" {
		t.Fatalf("role = %v", role)
	}

	missing := env.call("POST", "/api/v5/get_account_state", "acct-missing", 0, nil)
	if code, _ := missing["errcode"].(float64); int(code) == 0 {
		t.Fatalf("missing account accepted: %v", missing)
	}
}
