package festival

import "testing"

func TestTestDeleteAnswerData(t *testing.T) {
	env := newTestEnv(t, nil)
	mustData(t, env.call(t, "POST", "/api/v5/set_answer_status", map[string]any{
		"type": 1, "pass_num": 6,
	}))
	before := mustData(t, env.call(t, "POST", "/api/v5/get_answer_status", nil))
	if num(before["pass_num"]) != 6 {
		t.Fatalf("pass_num before = %v, want 6", before["pass_num"])
	}

	if resp := env.call(t, "POST", "/api/v5/test_delete_answer_data", map[string]any{
		"activity_id": "answer",
	}); num(resp["errcode"]) != 0 {
		t.Fatalf("delete answer = %v", resp)
	}
	after := mustData(t, env.call(t, "POST", "/api/v5/get_answer_status", nil))
	if num(after["status"]) != 0 || num(after["pass_num"]) != 0 {
		t.Fatalf("answer after delete = %v", after)
	}

	if resp := env.call(t, "POST", "/api/v5/test_delete_answer_data", map[string]any{}); num(resp["errcode"]) == 0 {
		t.Fatalf("missing activity accepted: %v", resp)
	}
}

func num(value any) int64 {
	switch v := value.(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	default:
		return 0
	}
}
