package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseRecipesPreservesFieldOrder(t *testing.T) {
	recipes, err := parseRecipes()
	if err != nil {
		t.Fatal(err)
	}
	if len(recipes) != 18 {
		t.Fatalf("got %d recipes, want 18", len(recipes))
	}
	order := recipes["activity/assets/goods.json"].Order
	want := []string{"id", "itemId", "name", "dsc", "icon"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
}

func TestProjectTableModes(t *testing.T) {
	table := map[string]any{
		"2": map[string]any{"name": "beta", "desc": "second value", "note": ""},
		"1": map[string]any{"name": "alpha", "desc": "first value", "note": "keep"},
	}
	rc := recipe{
		Source: "x",
		Table:  []string{"Sheet1"},
		Fields: map[string]fieldOp{
			"name": {From: "name"},
			"desc": {From: "desc", Trunc: 5},
			"note": {From: "note", OmitEmpty: true},
		},
		Order: []string{"name", "desc", "note"},
	}

	list, err := projectTable(table, recipe{Rows: "map_sorted", Fields: rc.Fields, Order: rc.Order})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(list)
	if string(raw) != `[{"name":"alpha","desc":"first","note":"keep"},{"name":"beta","desc":"secon"}]` {
		t.Fatalf("map_sorted = %s", raw)
	}

	selected, err := projectTable(table, recipe{Rows: "map_list", Keys: []string{"2", "1"}, Fields: rc.Fields, Order: rc.Order})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(selected)
	if string(raw) != `[{"name":"beta","desc":"secon"},{"name":"alpha","desc":"first","note":"keep"}]` {
		t.Fatalf("map_list = %s", raw)
	}

	asMap, err := projectTable(table, recipe{Rows: "map", Keys: []string{"1"}, Fields: rc.Fields, Order: rc.Order})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(asMap)
	if string(raw) != `{"1":{"name":"alpha","desc":"first","note":"keep"}}` {
		t.Fatalf("map = %s", raw)
	}
}

func TestDeclaredGapsCoverEveryUnmappedSnapshot(t *testing.T) {
	mapped, blocked, unmapped, err := coverage()
	if err != nil {
		t.Fatal(err)
	}
	if len(unmapped) != 0 {
		t.Fatalf("unmapped snapshots = %v, want all covered by generators or gaps.json", unmapped)
	}
	if len(mapped)+len(blocked) != 104 {
		t.Fatalf("mapped+gaps = %d+%d, want 104", len(mapped), len(blocked))
	}
	gaps, err := parseGaps()
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != len(blocked) {
		t.Fatalf("gaps = %d, blocked = %d", len(gaps), len(blocked))
	}
	for _, path := range blocked {
		if gaps[path].Reason == "" || gaps[path].Missing == "" || gaps[path].Origin == "" || gaps[path].Status == "" {
			t.Fatalf("gap %s lacks reason/missing/origin/status", path)
		}
		switch gaps[path].Status {
		case "blocked", "partial", "unknown":
		default:
			t.Fatalf("gap %s has invalid status %q", path, gaps[path].Status)
		}
		if !strings.Contains(gaps[path].Origin, "template/src") {
			t.Fatalf("gap %s origin lacks template/src audit evidence", path)
		}
	}
}
