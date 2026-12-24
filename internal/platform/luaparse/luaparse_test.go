package luaparse

import (
	"encoding/json"
	"reflect"
	"testing"
)

func jsonOf(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

func TestParseTableLiterals(t *testing.T) {
	src := `-- comment
return {
  ["a"] = 1,
  b = "line\nbreak",
  c = [[long
string]],
  list = {1, 2; 3,},
  nested = { [1] = true, flag = false },
  hex = 0x10,
  neg = -2.5,
}`
	value, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"a":      int64(1),
		"b":      "line\nbreak",
		"c":      "long\nstring",
		"list":   []any{int64(1), int64(2), int64(3)},
		"nested": map[string]any{"1": true, "flag": false},
		"hex":    int64(16),
		"neg":    float64(-2.5),
	}
	if !reflect.DeepEqual(value, want) {
		t.Fatalf("parsed %s, want %s", jsonOf(t, value), jsonOf(t, want))
	}
}

func TestParseRequireLocalAndPostfix(t *testing.T) {
	sources := map[string]string{
		"res/script/data/items.lua": `return { ["Sheet1"] = { ["1"] = { name = "sword" } } }`,
		"res/script/data/main.lua": `local items = require("script.data.items")
return { first = items["Sheet1"]["1"].name }`,
	}
	var load func(string) (any, error)
	load = func(path string) (any, error) {
		src, ok := sources[path]
		if !ok {
			t.Fatalf("unexpected require %q", path)
		}
		return ParseWithRequire([]byte(src), func(module string) (any, error) {
			if module == "script.data.items" {
				return load("res/script/data/items.lua")
			}
			return load("res/" + module + ".lua")
		})
	}
	value, err := load("res/script/data/main.lua")
	if err != nil {
		t.Fatal(err)
	}
	table, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("got %T", value)
	}
	if table["first"] != "sword" {
		t.Fatalf("first = %v", table["first"])
	}
}

func TestParseSkipsFunctionValues(t *testing.T) {
	src := `return { value = function(a) if a > 1 then return "big" end end, name = "powder" }`
	value, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	table := value.(map[string]any)
	if table["value"] != nil || table["name"] != "powder" {
		t.Fatalf("unexpected value: %s", jsonOf(t, table))
	}
}

func TestParseRejectsInvalidAlert(t *testing.T) {
	if _, err := Parse([]byte(`return { a = "unterminated`)); err == nil {
		t.Fatal("expected unterminated string error")
	}
	if _, err := Parse([]byte(`local x = require("a.b")`)); err == nil {
		t.Fatal("expected missing loader error")
	}
}
