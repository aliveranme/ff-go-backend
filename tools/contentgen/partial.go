package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"

	"aliveranme.io/ff-go-backend/internal/platform/luaparse"
)

// partialGapChecks verifies the statically derivable portions of declared
// source gaps without pretending the whole snapshot is generated. The gap
// stays counted in gaps.json/coverage; only fields backed by official sources
// are compared here.
var partialGapChecks = map[string]func(root string, files map[string][]byte) error{
	"tasksystem/assets/config.json":          checkTasksystemConfigPartial,
	"contentfill/assets/festival_gifts.json": checkContentfillFestivalGiftsPartial,
	"festival/assets/goods.json":             checkFestivalGoodsPartial,
	"miscextra/assets/boards.json":           checkMiscextraBoardsPartial,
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

func newPartialLoader(files map[string][]byte) *luaLoader {
	return &luaLoader{files: files, cache: map[string]any{}, loading: map[string]bool{}}
}

func readPartialJSON(root, rel string) (map[string]any, error) {
	raw, err := os.ReadFile(filepath.Join(root, "internal", "modules", filepath.FromSlash(rel)))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", rel, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", rel, err)
	}
	return out, nil
}

func checkMiscextraBoardsPartial(root string, files map[string][]byte) error {
	existing, err := readPartialJSON(root, "miscextra/assets/boards.json")
	if err != nil {
		return err
	}
	loader := newPartialLoader(files)
	raw, err := loader.parse("res/script/skill/kongfuDesc.lua")
	if err != nil {
		return fmt.Errorf("parsing kongfuDesc.lua: %w", err)
	}
	rows := asMap(asMap(raw)["data"])
	keys := sortedNumericKeys(rows)
	expected := make([]any, 0, len(keys))
	for _, key := range keys {
		row := asMap(rows[key])
		expected = append(expected, map[string]any{
			"score": intOf(row["kongfu"]),
			"text":  strOf(row["dscColor"]) + strOf(row["dscText"]),
		})
	}
	if !partialJSONEqual(existing["kongfuDesc"], expected) {
		return fmt.Errorf("miscextra/boards partial mismatch: kongfuDesc differs from official res/script/skill/kongfuDesc.lua")
	}
	// moneyDesc/yueliDesc remain intentionally outside the verified portion.
	return nil
}

func checkFestivalGoodsPartial(root string, files map[string][]byte) error {
	existing, err := readPartialJSON(root, "festival/assets/goods.json")
	if err != nil {
		return err
	}
	loader := newPartialLoader(files)
	activityRaw, err := loader.parse("res/script/activity/shoplist.lua")
	if err != nil {
		return fmt.Errorf("parsing activity/shoplist.lua: %w", err)
	}
	activityRows := asMap(asMap(activityRaw)["Sheet1"])
	catalog, ok := existing["catalog"].([]any)
	if !ok || len(catalog) == 0 {
		return fmt.Errorf("festival/goods partial mismatch: catalog missing or empty")
	}
	for i, rawItem := range catalog {
		item, ok := rawItem.(map[string]any)
		if !ok {
			return fmt.Errorf("festival/goods partial mismatch: catalog[%d] is %T", i, rawItem)
		}
		id := strOf(item["id"])
		row, ok := activityRows[id]
		if !ok {
			return fmt.Errorf("festival/goods partial mismatch: catalog[%d].id %q absent from official activity/shoplist", i, id)
		}
		src := asMap(row)
		want := map[string]any{
			"dsc": strOf(src["dsc"]), "icon": strOf(src["icon"]), "id": strOf(src["id"]),
			"itemId": strOf(src["itemId"]), "itype": intOf(src["itype"]), "name": strOf(src["name"]),
		}
		if !partialJSONEqual(item, want) {
			return fmt.Errorf("festival/goods partial mismatch: catalog[%d] differs from official activity/shoplist", i)
		}
	}

	storeRaw, err := loader.parse("res/script/store/shoplist.lua")
	if err != nil {
		return fmt.Errorf("parsing store/shoplist.lua: %w", err)
	}
	storeRows := asMap(asMap(storeRaw)["Sheet1"])
	store, ok := existing["store"].(map[string]any)
	if !ok || len(store) == 0 {
		return fmt.Errorf("festival/goods partial mismatch: store missing or empty")
	}
	for id, rawItem := range store {
		item, ok := rawItem.(map[string]any)
		if !ok {
			return fmt.Errorf("festival/goods partial mismatch: store[%s] is %T", id, rawItem)
		}
		row, ok := storeRows[id]
		if !ok {
			return fmt.Errorf("festival/goods partial mismatch: store[%s] absent from official store/shoplist", id)
		}
		src := asMap(row)
		want := map[string]any{
			"icon": strOf(src["icon"]), "itemId": strOf(src["itemId"]),
			"itype": intOf(src["itype"]), "name": strOf(src["name"]),
		}
		if !partialJSONEqual(item, want) {
			return fmt.Errorf("festival/goods partial mismatch: store[%s] differs from official store/shoplist", id)
		}
	}
	// Selection boundaries (catalog subset and store subset) remain the gap.
	return nil
}

func partialJSONEqual(a, b any) bool {
	aj, err := json.Marshal(a)
	if err != nil {
		return false
	}
	bj, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return jsonEqual(aj, bj)
}

func parseLuaAssignmentTable(raw []byte, variable string) (map[string]any, error) {
	text := string(raw)
	pattern := regexp.MustCompile(`\b` + regexp.QuoteMeta(variable) + `\s*=\s*\{`)
	loc := pattern.FindStringIndex(text)
	if loc == nil {
		return nil, fmt.Errorf("assignment %s not found", variable)
	}
	literal, err := extractLuaTableLiteral(text, loc[1]-1)
	if err != nil {
		return nil, err
	}
	value, err := luaparse.Parse([]byte("return " + literal))
	if err != nil {
		return nil, err
	}
	table, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("assignment %s is %T, want table", variable, value)
	}
	return table, nil
}

func checkContentfillFestivalGiftsPartial(root string, files map[string][]byte) error {
	existing, err := readPartialJSON(root, "contentfill/assets/festival_gifts.json")
	if err != nil {
		return err
	}
	loader := newPartialLoader(files)
	activityRaw, err := loader.parse("res/script/activity/shoplist.lua")
	if err != nil {
		return fmt.Errorf("parsing activity/shoplist.lua: %w", err)
	}
	shopRows := asMap(asMap(activityRaw)["Sheet1"])

	firstRaw, ok := files["src/app/views/layer/ActionLayer/NewShouChongLayer.lua"]
	if !ok {
		return fmt.Errorf("missing NewShouChongLayer.lua")
	}
	firstList, err := extractLuaArrayAssignment(string(firstRaw), "rewardList")
	if err != nil {
		return fmt.Errorf("parsing NewShouChongLayer rewardList: %w", err)
	}
	firstRows, ok := existing["first"].([]any)
	if !ok || len(firstRows) != len(firstList) {
		return fmt.Errorf("contentfill/festival_gifts partial mismatch: first len %d, want %d", len(firstRows), len(firstList))
	}

	tierRaw, ok := files["src/app/views/layer/ActionLayer/LeiJiChongZhiLayer.lua"]
	if !ok {
		return fmt.Errorf("missing LeiJiChongZhiLayer.lua")
	}
	tierTable, err := parseLuaAssignmentTable(tierRaw, "rewardList")
	if err != nil {
		return fmt.Errorf("parsing LeiJiChongZhiLayer rewardList: %w", err)
	}
	existingTiers, ok := existing["tiers"].(map[string]any)
	if !ok {
		return fmt.Errorf("contentfill/festival_gifts partial mismatch: tiers is %T", existing["tiers"])
	}
	for tierKey, rawOfficial := range tierTable {
		officialItems, ok := rawOfficial.([]any)
		if !ok {
			continue
		}
		gotRaw, ok := existingTiers[tierKey]
		if !ok {
			return fmt.Errorf("contentfill/festival_gifts partial mismatch: missing tier %s", tierKey)
		}
		gotItems, ok := gotRaw.([]any)
		if !ok || len(gotItems) != len(officialItems) {
			return fmt.Errorf("contentfill/festival_gifts partial mismatch: tier %s len %d, want %d", tierKey, len(gotItems), len(officialItems))
		}
		for i := range officialItems {
			want := asMap(officialItems[i])
			got := asMap(gotItems[i])
			if intOf(got["count"]) != intOf(want["count"]) {
				return fmt.Errorf("contentfill/festival_gifts partial mismatch: tier %s[%d] count = %v, want %v", tierKey, i, got["count"], want["count"])
			}
		}
	}
	for i := range firstList {
		want := asMap(firstList[i])
		got := asMap(firstRows[i])
		if intOf(got["count"]) != intOf(want["count"]) {
			return fmt.Errorf("contentfill/festival_gifts partial mismatch: first[%d] count = %v, want %v", i, got["count"], want["count"])
		}
	}
	// Verify display metadata comes from the official shoplist row keyed by key.
	for _, section := range []string{"first"} {
		items, _ := existing[section].([]any)
		for i, rawItem := range items {
			item := asMap(rawItem)
			key := strOf(item["key"])
			row, ok := shopRows[key]
			if !ok {
				return fmt.Errorf("contentfill/festival_gifts partial mismatch: %s[%d] key %q absent from activity/shoplist", section, i, key)
			}
			src := asMap(row)
			for _, field := range []string{"itemId", "name", "dsc", "icon"} {
				if strOf(item[field]) != strOf(src[field]) {
					return fmt.Errorf("contentfill/festival_gifts partial mismatch: %s[%d].%s differs from activity/shoplist", section, i, field)
				}
			}
		}
	}
	for tierKey, rawItems := range existingTiers {
		items, _ := rawItems.([]any)
		for i, rawItem := range items {
			item := asMap(rawItem)
			key := strOf(item["key"])
			row, ok := shopRows[key]
			if !ok {
				return fmt.Errorf("contentfill/festival_gifts partial mismatch: tier %s[%d] key %q absent from activity/shoplist", tierKey, i, key)
			}
			src := asMap(row)
			for _, field := range []string{"itemId", "name", "dsc", "icon"} {
				if strOf(item[field]) != strOf(src[field]) {
					return fmt.Errorf("contentfill/festival_gifts partial mismatch: tier %s[%d].%s differs from activity/shoplist", tierKey, i, field)
				}
			}
		}
	}
	// Official reward ids that differ from the snapshot (missing shoplist ids
	// replaced by project reconciliation) remain the declared gap.
	return nil
}
