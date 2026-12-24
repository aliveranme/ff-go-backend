package shenbing

import (
	"testing"
)

func TestZhaoTypesOfficialAndExtensionComposition(t *testing.T) {
	raw, err := readAsset("assets/zhao_types.json")
	if err != nil {
		t.Fatalf("reading official zhao types: %v", err)
	}
	official, err := decodeZhaoTypes(raw)
	if err != nil {
		t.Fatalf("decoding official zhao types: %v", err)
	}
	if len(official) != 7379 {
		t.Fatalf("official zhao_types = %d entries, want 7379", len(official))
	}
	if _, leaked := official["banchengjue10"]; leaked {
		t.Fatal("patched-client extension key leaked into official asset")
	}
	if official["AblationMoonbeam"] != 4 {
		t.Fatalf("AblationMoonbeam official activeSkillType = %d, want 4", official["AblationMoonbeam"])
	}
	merged := make(map[string]int64, len(official))
	for key, value := range official {
		merged[key] = value
	}
	if err := mergeZhaoTypeExtensions(merged); err != nil {
		t.Fatalf("mergeZhaoTypeExtensions: %v", err)
	}
	if len(merged) != 8119 {
		t.Fatalf("merged zhao_types = %d entries, want 7379 official + 740 extension", len(merged))
	}
	if _, ok := merged["banchengjue10"]; !ok {
		t.Fatal("extension key banchengjue10 missing after merge")
	}
}

func TestMergeZhaoTypesRejectsCollision(t *testing.T) {
	target := map[string]int64{"AblationMoonbeam": 4}
	if err := mergeZhaoTypes(target, map[string]int64{"AblationMoonbeam": 5}); err == nil {
		t.Fatal("expected collision error")
	}
}
