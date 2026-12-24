package contentmeta

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInferSchemaKeepsHeterogeneousTuples(t *testing.T) {
	files := map[string][]byte{
		"demo/assets/table.json": []byte(`{"rows":[{"pairs":[["a",1],["b",2]],"mixed":[1,"x",true]}]}`),
	}
	schema, err := InferSchema("v1", files)
	if err != nil {
		t.Fatalf("InferSchema: %v", err)
	}
	if err := schema.Validate(); err != nil {
		t.Fatalf("schema.Validate: %v", err)
	}
	rows := schema.Tables["demo/assets/table.json"].Fields["rows"].Items
	pairs := rows.Fields["pairs"]
	if pairs.Type != "array" || pairs.Items == nil || pairs.Items.Type != "tuple" {
		t.Fatalf("pairs schema = %+v, want array of tuple", pairs)
	}
	if len(pairs.Items.Tuple) != 2 || pairs.Items.Tuple[0].Type != "string" || pairs.Items.Tuple[1].Type != "number" {
		t.Fatalf("pairs tuple = %+v, want [string number]", pairs.Items.Tuple)
	}
	mixed := rows.Fields["mixed"]
	if mixed.Type != "tuple" || len(mixed.Tuple) != 3 {
		t.Fatalf("mixed schema = %+v, want 3-tuple", mixed)
	}
	if err := schema.ValidateFile("demo/assets/table.json", files["demo/assets/table.json"]); err != nil {
		t.Fatalf("ValidateFile: %v", err)
	}
	bad := []byte(`{"rows":[{"pairs":[["a"]],"mixed":[1,"x",true]}]}`)
	if err := schema.ValidateFile("demo/assets/table.json", bad); err == nil || !strings.Contains(err.Error(), "tuple") {
		t.Fatalf("ValidateFile wrong tuple error = %v, want tuple length/type rejection", err)
	}
}

func TestTupleJSONRoundTrip(t *testing.T) {
	var pair Tuple2[string, json.Number]
	if err := json.Unmarshal([]byte(`["sgbpoint", 190]`), &pair); err != nil {
		t.Fatalf("Unmarshal Tuple2: %v", err)
	}
	if pair.First != "sgbpoint" || pair.Second.String() != "190" {
		t.Fatalf("Tuple2 = %+v", pair)
	}
	raw, err := json.Marshal(pair)
	if err != nil {
		t.Fatalf("Marshal Tuple2: %v", err)
	}
	if string(raw) != `["sgbpoint",190]` {
		t.Fatalf("Tuple2 JSON = %s", raw)
	}
	var triple Tuple3[int64, string, int64]
	if err := json.Unmarshal([]byte(`[1, "2", 5]`), &triple); err != nil {
		t.Fatalf("Unmarshal Tuple3: %v", err)
	}
	if triple.First != 1 || triple.Second != "2" || triple.Third != 5 {
		t.Fatalf("Tuple3 = %+v", triple)
	}
	if err := json.Unmarshal([]byte(`["only"]`), &pair); err == nil {
		t.Fatal("Unmarshal short tuple succeeded")
	}
}

func TestInferSchemaPreservesNullableObjects(t *testing.T) {
	files := map[string][]byte{
		"demo/assets/table.json": []byte(`{"rows":[{"x":1,"y":null},{"x":2,"y":{"n":3}}]}`),
	}
	schema, err := InferSchema("v1", files)
	if err != nil {
		t.Fatalf("InferSchema: %v", err)
	}
	if err := schema.Validate(); err != nil {
		t.Fatalf("schema.Validate: %v", err)
	}
	rows := schema.Tables["demo/assets/table.json"].Fields["rows"]
	if rows == nil || rows.Items == nil || rows.Items.Fields == nil {
		t.Fatalf("rows schema missing: %+v", schema.Tables["demo/assets/table.json"])
	}
	y := rows.Items.Fields["y"]
	if y == nil || y.Type != "object" || !y.Nullable {
		t.Fatalf("y schema = %+v, want nullable object", y)
	}
	if err := schema.ValidateFile("demo/assets/table.json", files["demo/assets/table.json"]); err != nil {
		t.Fatalf("ValidateFile: %v", err)
	}
}
