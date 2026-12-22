package fist

import (
	"net/http"
	"testing"
)

func TestContentSnapshot(t *testing.T) {
	c, err := loadContent()
	if err != nil {
		t.Fatalf("loadContent() error = %v", err)
	}

	if got := len(c.tasks); got != 146 {
		t.Fatalf("tasks = %d, want 146", got)
	}
	if got := len(c.techniques); got != 50 {
		t.Fatalf("techniques = %d, want 50", got)
	}
	if got := len(c.characters); got != 220 {
		t.Fatalf("characters = %d, want 220", got)
	}
	if got := c.talentPages(); got != 10 {
		t.Fatalf("talentPages = %d, want 10", got)
	}

	if got := c.branchLevel("10010", 0); got != 0 {
		t.Fatalf("branchLevel(0) = %d, want 0", got)
	}
	if got := c.branchLevel("10010", 1); got != 1 {
		t.Fatalf("branchLevel(1) = %d, want 1", got)
	}
	if got := c.branchLevel("10010", c.maxBranchExp("10010")); got != 500 {
		t.Fatalf("branchLevel(max) = %d, want 500", got)
	}

	tech, ok := c.technique("10002")
	if !ok {
		t.Fatal("technique 10002 missing")
	}
	if tech.Type != "10010" || tech.Pool != "101" || tech.Resource != 80 {
		t.Fatalf("technique 10002 = %+v", tech)
	}
	if tech.maxLevel() != 10 {
		t.Fatalf("technique 10002 max level = %d, want 10", tech.maxLevel())
	}
	if got := tech.levelCost(2); got != 3 {
		t.Fatalf("technique 10002 level 2 cost = %d, want 3", got)
	}
	if !c.characterValid("110011", 1) || c.characterValid("110011", 11) {
		t.Fatalf("character level bounds are wrong")
	}

	row, ok := c.resetCost(1)
	if !ok || row.Count != 1500 || row.Type != 1 {
		t.Fatalf("reset cost 1 = %+v, ok=%v", row, ok)
	}
	row, ok = c.resetCost(99)
	if !ok || row.Count != 5000 {
		t.Fatalf("reset cost overflow = %+v, ok=%v", row, ok)
	}

	if got := c.xinShenMax(0); got != 400 {
		t.Fatalf("xinShenMax(0) = %d, want 400", got)
	}
	if got := c.xinShenMax(1); got != 666 {
		t.Fatalf("xinShenMax(1) = %d, want 666", got)
	}
	if last := c.lastMindStage(); last != 51 {
		t.Fatalf("lastMindStage = %d, want 51", last)
	}

	task, ok := c.task("50201010101")
	if !ok {
		t.Fatal("starter task missing")
	}
	if task.Hours != 1 || task.ConBranch != "10010" || task.ConLevel != 1 || len(task.Awards) != 1 {
		t.Fatalf("starter task = %+v", task)
	}
	if award := task.Awards[0]; award.Type != 1 || award.Branch != "10010" || award.Amount != 10 {
		t.Fatalf("starter award = %+v", award)
	}
	itemTask, ok := c.task("50307020003")
	if !ok || itemTask.Sign != "6020003llk" || itemTask.Awards[0].Type != 3 {
		t.Fatalf("item task = %+v, ok=%v", itemTask, ok)
	}
}

func TestRegisterExactPatterns(t *testing.T) {
	env := newTestEnv(t)

	if got, want := len(env.module.OfficialPatterns()), 29; got != want {
		t.Fatalf("OfficialPatterns() = %d, want %d", got, want)
	}
	for _, pattern := range env.module.OfficialPatterns() {
		method, path, _ := cutPattern(pattern)
		req, err := http.NewRequest(method, path, nil)
		if err != nil {
			t.Fatalf("building request for %s: %v", pattern, err)
		}
		_, registered := env.mux.Handler(req)
		if registered == "" {
			t.Fatalf("pattern %s is not registered", pattern)
		}
	}
}

func cutPattern(pattern string) (method, path string, ok bool) {
	for i := range len(pattern) {
		if pattern[i] == ' ' {
			return pattern[:i], pattern[i+1:], true
		}
	}
	return pattern, "", false
}
