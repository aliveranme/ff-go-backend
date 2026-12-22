package shop

import (
	"net/http/httptest"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestDevoteAdminTransfer(t *testing.T) {
	env := newTestEnv(t)

	self := env.call(t, "POST", pathChuanchengDevote, map[string]any{"old_userid": testUserID})
	if code := intAt(self, "errcode"); code != 0 {
		t.Fatalf("self transfer errcode = %d: %v", code, self)
	}
	if ok, _ := self["data"].(bool); !ok {
		t.Fatalf("self transfer data = %v, want true", self["data"])
	}

	missing := env.call(t, "POST", pathChuanchengDevote, map[string]any{"old_userid": 9002})
	if code := intAt(missing, "errcode"); code != 0 {
		t.Fatalf("missing transfer errcode = %d: %v", code, missing)
	}
	if ok, _ := missing["data"].(bool); ok {
		t.Fatalf("missing transfer data = %v, want false", missing["data"])
	}

	bad := env.call(t, "POST", pathChuanchengDevote, map[string]any{"old_userid": 0})
	if code := intAt(bad, "errcode"); code == 0 {
		t.Fatalf("bad old_userid accepted: %v", bad)
	}
}

func TestDevoteAdminClear(t *testing.T) {
	env := newTestEnv(t)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		root, _ := role.Doc[stateKey].(map[string]any)
		if root == nil {
			root = map[string]any{}
			role.Doc[stateKey] = root
		}
		root["devote"] = map[string]any{"day": "2026-12-23", "today": 500}
		root["canben"] = []any{"book-1"}
		root["answer_data"] = map[string]any{"today": 3}
		return nil
	}); err != nil {
		t.Fatalf("seeding shop state: %v", err)
	}

	if resp := env.call(t, "POST", pathClearDevote, nil); intAt(resp, "errcode") != 0 {
		t.Fatalf("clear_devote_point = %v", resp)
	}
	if resp := env.call(t, "POST", pathClearCanben, nil); intAt(resp, "errcode") != 0 {
		t.Fatalf("clear_canben_list = %v", resp)
	}

	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	root, _ := role.Doc[stateKey].(map[string]any)
	if _, ok := root["devote"]; ok {
		t.Fatalf("devote state survived clear: %v", root["devote"])
	}
	for _, key := range []string{"canben", "answer_data"} {
		if _, ok := root[key]; ok {
			t.Fatalf("%s survived clear", key)
		}
	}
}

func TestDevoteAdminProductionGate(t *testing.T) {
	env := newTestEnv(t)
	env.module.production = true

	blocked := httptest.NewRequest("POST", pathClearDevote, nil)
	if env.module.devoteTestAllowed(blocked) {
		t.Fatal("production request without fzjhtest uuid was allowed")
	}
	allowed := httptest.NewRequest("POST", pathClearDevote, nil)
	allowed.Header.Set("uuid", testAccount+"-fzjhtest")
	if !env.module.devoteTestAllowed(allowed) {
		t.Fatal("fzjhtest uuid was rejected")
	}
}
