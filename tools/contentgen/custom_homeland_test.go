package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func TestHomelandPersonSectionsMatchSnapshot(t *testing.T) {
	base := filepath.Join("..", "..", "third_party", "official", "base.apk")
	if _, err := os.Stat(base); err != nil {
		t.Skip("official baseline not available locally")
	}
	keys, err := loadProtocolKeys(filepath.Join("..", "..", "config", "protocol.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := contentmeta.Load()
	if err != nil {
		t.Fatal(err)
	}
	update := filepath.Join("..", "..", "third_party", "official", "hotupdate", manifest.Source.HotUpdateID, "updatePackage")
	files, err := collectOfficialSources(base, update, keys)
	if err != nil {
		t.Fatal(err)
	}
	loader := &luaLoader{files: files, cache: map[string]any{}, loading: map[string]bool{}}
	generated, err := genHomelandPerson(files, loader)
	if err != nil {
		t.Fatal(err)
	}
	generatedRaw, err := json.Marshal(generated)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(generatedRaw, &got); err != nil {
		t.Fatal(err)
	}
	existingRaw, err := os.ReadFile(filepath.Join("..", "..", "internal", "modules", "homeland", "assets", "person.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(existingRaw, &want); err != nil {
		t.Fatal(err)
	}
	for section, wantValue := range want {
		section := section
		wantValue := wantValue
		t.Run(section, func(t *testing.T) {
			gotValue, ok := got[section]
			if !ok {
				t.Fatalf("generated person snapshot missing section %q", section)
			}
			if !reflect.DeepEqual(gotValue, wantValue) {
				t.Fatalf("section %q mismatch", section)
			}
		})
	}
}
