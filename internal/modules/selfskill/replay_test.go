package selfskill

import (
	"testing"
)

func TestCreateZhaoReplay(t *testing.T) {
	env := newTestEnv(t)
	body := map[string]any{"methods": 1001, "lv": 50, "requestId": "create-1"}
	first := mustData(t, env.callPath(pathCreateZhao, body))
	firstZhao := first["zhaoData"].(map[string]any)["zhaos"].(map[string]any)
	// 同一 requestId 的重试在 5 秒锁之前回放, 不会多出一招。
	second := mustData(t, env.callPath(pathCreateZhao, body))
	secondZhao := second["zhaoData"].(map[string]any)["zhaos"].(map[string]any)
	if intAt(firstZhao, "index") != intAt(secondZhao, "index") {
		t.Fatalf("replay index = %d, want %d", intAt(secondZhao, "index"), intAt(firstZhao, "index"))
	}
	books := mustData(t, env.callPath(pathBooks, nil))
	creating := books["creatingBook"].(map[string]any)
	if got := len(listOf(t, creating["zhaos"])); got != 1 {
		t.Fatalf("zhaos = %d, want 1 (replay must not append)", got)
	}
	// 同 requestId 不同参数是冲突。
	mustErr(t, env.callPath(pathCreateZhao, map[string]any{
		"methods": 1001, "lv": 49, "requestId": "create-1",
	}), 1, "参数错误")
}

func TestCompleteBookReplay(t *testing.T) {
	env := newTestEnv(t)
	env.seedCreating(1001, 1, 10010, 6)
	body := map[string]any{"skillName": "回放书", "requestId": "complete-1"}
	first := mustData(t, env.callPath(pathComplete, body))
	book := listOf(t, first["createdBooks"])[0]
	second := mustData(t, env.callPath(pathComplete, body))
	replay := listOf(t, second["createdBooks"])[0]
	if intAt(book, "id") != intAt(replay, "id") {
		t.Fatalf("replay book id = %d, want %d", intAt(replay, "id"), intAt(book, "id"))
	}
	books := mustData(t, env.callPath(pathBooks, nil))
	if got := len(listOf(t, books["createdBooks"])); got != 1 {
		t.Fatalf("books = %d, want 1", got)
	}
}

func TestUnlockReplayDoesNotChargeTwice(t *testing.T) {
	env := newTestEnv(t)
	lists := listOf(t, mustData(t, env.callPath(pathColors, nil))["lists"])
	var locked map[string]any
	for _, entry := range lists {
		if intAt(entry, "state") == 2 {
			locked = entry
			break
		}
	}
	if locked == nil {
		t.Fatal("no locked color")
	}
	body := map[string]any{"colorId": intAt(locked, "id"), "requestId": "unlock-color-1"}
	mustData(t, env.callPath(pathUnlockColor, body))
	after := env.balance()
	mustData(t, env.callPath(pathUnlockColor, body))
	if got := env.balance(); got != after {
		t.Fatalf("balance after replay = %d, want %d", got, after)
	}
}

func TestResponsesCarryDataVer(t *testing.T) {
	env := newTestEnv(t)
	for _, pattern := range []string{pathBooks, pathColors} {
		data := mustData(t, env.callPath(pattern, nil))
		if _, ok := toInt64(data["dataVer"]); !ok {
			t.Fatalf("%s dataVer missing: %v", pattern, data)
		}
	}
}

func TestOfficialPatterns(t *testing.T) {
	module, err := New(nil, nil, nil, nil, nil)
	if err == nil {
		t.Fatal("New() with nil roledata must fail")
	}
	if module != nil {
		t.Fatal("nil module expected")
	}
	env := newTestEnv(t)
	patterns := env.module.OfficialPatterns()
	if len(patterns) != 14 {
		t.Fatalf("patterns = %d, want 14", len(patterns))
	}
	seen := map[string]bool{}
	for _, pattern := range patterns {
		if seen[pattern] {
			t.Fatalf("duplicate pattern %q", pattern)
		}
		seen[pattern] = true
	}
}
