package main

import (
	"encoding/json"
	"testing"
)

func TestParseRecipesPreservesFieldOrder(t *testing.T) {
	recipes, err := parseRecipes()
	if err != nil {
		t.Fatal(err)
	}
	if len(recipes) != 14 {
		t.Fatalf("got %d recipes, want 14", len(recipes))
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
