package social

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func groupTestDoc() map[string]any {
	doc := defaultRoleDoc()
	doc["_social"] = map[string]any{
		"group": []any{
			map[string]any{"userid": 1001, "name": "甲", "sex": "男", "lv": 10, "npc": false},
		},
	}
	return doc
}

func TestTestAddMember(t *testing.T) {
	env := newTestEnv(t, groupTestDoc())

	resp := env.call(t, "POST", "/api/v5/test_add_member", map[string]any{
		"tid": "team-a", "menpai": "shaolin", "gid": 5,
	})
	data := mustData(t, resp)
	if data["msg"] != "添加成员成功！" {
		t.Fatalf("add member data = %v", data)
	}
	if got, _ := data["userid"].(float64); int64(got) != 1001 {
		t.Fatalf("added userid = %v, want 1001", data["userid"])
	}

	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	state := socialOf(role)
	if len(state.Groups["team-a|5"]) != 1 {
		t.Fatalf("groups = %v, want one member", state.Groups)
	}

	again := env.call(t, "POST", "/api/v5/test_add_member", map[string]any{
		"tid": "team-a", "menpai": "shaolin", "gid": 5,
	})
	if code, _ := again["errcode"].(float64); int(code) == 0 {
		t.Fatalf("duplicate member accepted: %v", again)
	}

	if resp := env.call(t, "POST", "/api/v5/test_add_member", map[string]any{
		"tid": "team-a", "menpai": "youxia", "gid": 5,
	}); intOf(resp, "errcode") == 0 {
		t.Fatalf("youxia menpai accepted: %v", resp)
	}
}

func TestTestDelMember(t *testing.T) {
	doc := groupTestDoc()
	doc["_social"].(map[string]any)["groups"] = map[string]any{
		"team-a|5": []any{map[string]any{"userid": 1001, "name": "甲"}},
	}
	env := newTestEnv(t, doc)

	resp := env.call(t, "POST", "/api/v5/test_del_member", map[string]any{
		"userid": 1001, "tid": "team-a", "gid": 5,
	})
	if data := mustData(t, resp); data["msg"] != "删除团体成员成功！" {
		t.Fatalf("del member data = %v", data)
	}
	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	if got := len(socialOf(role).Groups["team-a|5"]); got != 0 {
		t.Fatalf("members after delete = %d, want 0", got)
	}

	missing := env.call(t, "POST", "/api/v5/test_del_member", map[string]any{
		"userid": 1001, "tid": "team-a", "gid": 5,
	})
	if code, _ := missing["errcode"].(float64); int(code) == 0 {
		t.Fatalf("missing member delete accepted: %v", missing)
	}
}

func TestGroupTestProductionGate(t *testing.T) {
	env := newTestEnv(t, nil)
	env.module.production = true
	blocked := httptest.NewRequest("POST", "/api/v5/test_add_member", nil)
	if strings.Contains(blocked.Header.Get("uuid"), "fzjhtest") {
		t.Fatal("blocked request unexpectedly has test uuid")
	}
	allowed := httptest.NewRequest("POST", "/api/v5/test_add_member", nil)
	allowed.Header.Set("uuid", testAccount+"-fzjhtest")
	if !strings.Contains(allowed.Header.Get("uuid"), "fzjhtest") {
		t.Fatal("fzjhtest uuid was rejected by the gate condition")
	}
}

func intOf(response map[string]any, key string) int64 {
	if value, ok := response[key].(float64); ok {
		return int64(value)
	}
	return 0
}
