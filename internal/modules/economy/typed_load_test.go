package economy

import (
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func TestOfficialUpgradeAssetsStayOfficial(t *testing.T) {
	for _, name := range []string{"assets/bag_upgrade.json", "assets/warehouse_upgrade.json"} {
		raw, err := assetFS.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		typed, err := decodeUpgradeAsset(name, raw)
		if err != nil {
			t.Fatalf("decodeUpgradeAsset(%s): %v", name, err)
		}
		if len(typed) != 31 {
			t.Fatalf("%s has %d rows, want 31 official rows", name, len(typed))
		}
		if _, ok := typed["1000"]; !ok {
			t.Fatalf("%s missing first official tier 1000", name)
		}
		if _, ok := typed["1030"]; !ok {
			t.Fatalf("%s missing last official tier 1030", name)
		}
		if _, ok := typed["1031"]; ok {
			t.Fatalf("%s leaks extension tier 1031 into official asset", name)
		}
	}

	manifest, err := contentmeta.Load()
	if err != nil {
		t.Fatalf("loading manifest: %v", err)
	}
	for _, file := range manifest.Files {
		if strings.Contains(file.Path, "extensions/") || strings.Contains(file.Path, "_ext") {
			t.Fatalf("extension asset %s is included in the official manifest", file.Path)
		}
	}
}

func TestUpgradeCompositionIncludesVerifiedExtensions(t *testing.T) {
	for _, name := range []string{"assets/bag_upgrade.json", "assets/warehouse_upgrade.json"} {
		rows, err := readUpgradeAsset(name)
		if err != nil {
			t.Fatalf("readUpgradeAsset(%s): %v", name, err)
		}
		if len(rows) != 95 {
			t.Fatalf("%s composed rows = %d, want 31 official + 64 extension", name, len(rows))
		}
		first, ok := rows[1000]
		if !ok || first.BagCount != 30 || first.Count != 0 {
			t.Fatalf("%s official tier 1000 = %+v, %v", name, first, ok)
		}
		if _, ok := rows[1030]; !ok {
			t.Fatalf("%s missing official boundary tier 1030", name)
		}
		if _, ok := rows[1031]; !ok {
			t.Fatalf("%s missing extension first tier 1031", name)
		}
		if _, ok := rows[1094]; !ok {
			t.Fatalf("%s missing extension last tier 1094", name)
		}
	}
}
