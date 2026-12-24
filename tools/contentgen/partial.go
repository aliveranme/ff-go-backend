package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
)

// partialGapChecks verifies the statically derivable portions of declared
// source gaps without pretending the whole snapshot is generated. The gap
// stays counted in gaps.json/coverage; only fields backed by official sources
// are compared here.
var partialGapChecks = map[string]func(root string, files map[string][]byte) error{
	"tasksystem/assets/config.json": checkTasksystemConfigPartial,
}

func verifyPartialGaps(root string, files map[string][]byte, blocked []string) error {
	for _, rel := range blocked {
		check, ok := partialGapChecks[rel]
		if !ok {
			continue
		}
		if err := check(root, files); err != nil {
			return err
		}
	}
	return nil
}

func checkTasksystemConfigPartial(root string, files map[string][]byte) error {
	raw, err := os.ReadFile(filepath.Join(root, "internal", "modules", filepath.FromSlash("tasksystem/assets/config.json")))
	if err != nil {
		return fmt.Errorf("reading tasksystem config: %w", err)
	}
	var existing map[string]any
	if err := json.Unmarshal(raw, &existing); err != nil {
		return fmt.Errorf("decoding tasksystem config: %w", err)
	}
	expectedValue, err := genTraining(files, nil)
	if err != nil {
		return fmt.Errorf("generating tasksystem static sections: %w", err)
	}
	expectedRaw, err := json.Marshal(expectedValue)
	if err != nil {
		return err
	}
	var expected map[string]any
	if err := json.Unmarshal(expectedRaw, &expected); err != nil {
		return err
	}
	for _, section := range []string{"tasks", "tiers", "gifts"} {
		if !reflect.DeepEqual(existing[section], expected[section]) {
			return fmt.Errorf("tasksystem partial mismatch: section %q differs from official limitedTimeExperience/limitedTimeGfit/limitedTimeGfitPZ", section)
		}
	}
	existingActivities, ok := existing["activities"].([]any)
	if !ok {
		return fmt.Errorf("tasksystem partial mismatch: activities is %T, want array", existing["activities"])
	}
	expectedActivities, ok := expected["activities"].([]any)
	if !ok {
		return fmt.Errorf("tasksystem partial mismatch: generated activities is %T, want array", expected["activities"])
	}
	if len(existingActivities) != len(expectedActivities) {
		return fmt.Errorf("tasksystem partial mismatch: activities len %d, want %d", len(existingActivities), len(expectedActivities))
	}
	staticFields := []string{"id", "activityId", "refreshMoney", "taskTimes", "levelId"}
	for i := range expectedActivities {
		wantRow, ok := expectedActivities[i].(map[string]any)
		if !ok {
			return fmt.Errorf("tasksystem partial mismatch: generated activity[%d] is %T", i, expectedActivities[i])
		}
		gotRow, ok := existingActivities[i].(map[string]any)
		if !ok {
			return fmt.Errorf("tasksystem partial mismatch: activity[%d] is %T", i, existingActivities[i])
		}
		for _, field := range staticFields {
			if !reflect.DeepEqual(gotRow[field], wantRow[field]) {
				return fmt.Errorf("tasksystem partial mismatch: activity[%d].%s = %v, want %v", i, field, gotRow[field], wantRow[field])
			}
		}
	}
	// Runtime display fields are intentionally excluded from this partial
	// check and remain covered by the tasksystem/config.json gap.
	return nil
}
