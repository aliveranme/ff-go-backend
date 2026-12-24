package shenbing

import (
	"embed"
	"encoding/json"
	"fmt"
)

// Patched-client zhao entries are project extensions kept outside the official
// content manifest (assets/*.json) so the baseline stays official-only.
//
//go:embed extensions/*.json
var extensionFS embed.FS

func mergeZhaoTypeExtensions(target map[string]int64) error {
	raw, err := extensionFS.ReadFile("extensions/zhao_types.json")
	if err != nil {
		return fmt.Errorf("shenbing: reading zhao type extension: %w", err)
	}
	var extra map[string]int64
	if err := json.Unmarshal(raw, &extra); err != nil {
		return fmt.Errorf("shenbing: decoding zhao type extension: %w", err)
	}
	return mergeZhaoTypes(target, extra)
}

func mergeZhaoTypes(target map[string]int64, extra map[string]int64) error {
	for name, skillType := range extra {
		if _, exists := target[name]; exists {
			return fmt.Errorf("shenbing: extension zhao %q collides with the official table", name)
		}
		target[name] = skillType
	}
	return nil
}
