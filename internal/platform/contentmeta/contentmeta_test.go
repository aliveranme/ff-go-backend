package contentmeta

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestEmbeddedManifestIsValid(t *testing.T) {
	manifest, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(manifest.Files) != 102 {
		t.Fatalf("embedded official content files = %d, want 102", len(manifest.Files))
	}
	if manifest.Version == "" || len(manifest.Digest) != 64 {
		t.Fatalf("embedded manifest version/digest invalid: %q/%q", manifest.Version, manifest.Digest)
	}
	if manifest.Source.BaseAPKSHA256 == "" || manifest.Source.HotUpdateID == "" {
		t.Fatalf("embedded manifest source is incomplete: %+v", manifest.Source)
	}
	if !strings.HasPrefix(manifest.Files[0].Path, "activity/assets/") {
		t.Fatalf("unexpected first content path: %q", manifest.Files[0].Path)
	}
}

func TestEmbeddedManifestMatchesSnapshots(t *testing.T) {
	manifest, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if err := manifest.Verify(os.DirFS("../../modules")); err != nil {
		t.Fatalf("embedded manifest does not match content snapshots: %v", err)
	}
	schema, err := LoadSchema()
	if err != nil {
		t.Fatalf("LoadSchema() error = %v", err)
	}
	if schema.Version != manifest.Version {
		t.Fatalf("schema version %q != manifest version %q", schema.Version, manifest.Version)
	}
	if len(schema.Tables) != 112 {
		t.Fatalf("schema tables = %d, want 112 (102 official assets + 10 full extension snapshots)", len(schema.Tables))
	}
	for path := range schema.Tables {
		if !strings.Contains(path, "/extensions/") && !strings.Contains(path, "/assets/") {
			t.Fatalf("unexpected schema table path %q", path)
		}
	}
	for _, file := range manifest.Files {
		if strings.Contains(file.Path, "/extensions/") {
			t.Fatalf("extension %q must not be listed in official manifest", file.Path)
		}
	}
	if err := schema.Verify(os.DirFS("../../modules")); err != nil {
		t.Fatalf("embedded schema does not match content snapshots: %v", err)
	}
}

func TestSchemaRejectsShapeDrift(t *testing.T) {
	files := map[string][]byte{
		"demo/assets/table.json": []byte(`{"items":{"a":{"id":"a","count":1,"tags":["x"]}}}`),
	}
	schema, err := InferSchema("v1", files)
	if err != nil {
		t.Fatalf("InferSchema: %v", err)
	}
	if err := schema.ValidateFile("demo/assets/table.json", files["demo/assets/table.json"]); err != nil {
		t.Fatalf("baseline rejected: %v", err)
	}
	for name, bad := range map[string]string{
		"type drift":     `{"items":{"a":{"id":"a","count":"1","tags":["x"]}}}`,
		"unknown field":  `{"items":{"a":{"id":"a","count":1,"tags":["x"],"extra":true}}}`,
		"missing field":  `{"items":{"a":{"id":"a","count":1}}}`,
		"top-level type": `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := schema.ValidateFile("demo/assets/table.json", []byte(bad)); err == nil {
				t.Fatalf("drift accepted: %s", bad)
			}
		})
	}
	if err := schema.ValidateFile("unknown/assets/x.json", []byte(`{}`)); err == nil {
		t.Fatal("table without schema accepted")
	}
}

func TestSchemaMapLikeTables(t *testing.T) {
	rows := make(map[string]any, 40)
	for i := range 40 {
		rows["id"+strconv.Itoa(i)] = map[string]any{"id": "x", "value": float64(i)}
	}
	files := map[string][]byte{}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	files["demo/assets/map.json"] = raw
	schema, err := InferSchema("v1", files)
	if err != nil {
		t.Fatalf("InferSchema: %v", err)
	}
	table := schema.Tables["demo/assets/map.json"]
	if table.Values == nil {
		t.Fatalf("wide id-keyed table was not collapsed to a map schema: %+v", table)
	}
	if err := schema.ValidateFile("demo/assets/map.json", raw); err != nil {
		t.Fatalf("map table rejected: %v", err)
	}
	if err := schema.ValidateFile("demo/assets/map.json", []byte(`{"extra":{"id":1,"value":1}}`)); err == nil {
		t.Fatal("map row type drift accepted")
	}
}
