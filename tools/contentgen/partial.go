package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/luaparse"
)

// partialGapChecks verifies the statically derivable portions of declared
// source gaps without pretending the whole snapshot is generated. The gap
// stays counted in gaps.json/coverage; only fields backed by official sources
// are compared here.
var partialGapChecks = map[string]func(root string, files map[string][]byte) error{
	"tasksystem/extensions/config.json":          checkTasksystemConfigPartial,
	"contentfill/extensions/festival_gifts.json": checkContentfillFestivalGiftsPartial,
	"festival/extensions/goods.json":             checkFestivalGoodsPartial,
	"miscextra/extensions/boards.json":           checkMiscextraBoardsPartial,
	"inheritskin/extensions/content.json":        checkInheritskinPartial,
	"biwu/extensions/content.json":               checkBiwuPartial,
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
	raw, err := os.ReadFile(filepath.Join(root, "internal", "modules", filepath.FromSlash("tasksystem/extensions/config.json")))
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
	existing, err := readPartialJSON(root, "miscextra/extensions/boards.json")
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
	existing, err := readPartialJSON(root, "festival/extensions/goods.json")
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

func checkBiwuPartial(root string, _ map[string][]byte) error {
	existing, err := readPartialJSON(root, "biwu/extensions/content.json")
	if err != nil {
		return err
	}
	phpPath := filepath.Join(root, "template", "src", "game-server-109", "fzjh.android.app.production", "src", "controller", "FightController2.class.php")
	raw, err := os.ReadFile(phpPath)
	if err != nil {
		return fmt.Errorf("biwu partial: reading FightController2.class.php: %w", err)
	}
	want, err := extractFightNotice(string(raw))
	if err != nil {
		return fmt.Errorf("biwu partial: %w", err)
	}
	if got := strOf(existing["notice"]); got != want {
		return fmt.Errorf("biwu partial mismatch: notice differs from FightController2::getFightNotice")
	}
	// roster/sects/titles and runtime reward table remain the declared gap.
	return nil
}

func extractFightNotice(php string) (string, error) {
	fn := strings.Index(php, "public function getFightNotice")
	if fn < 0 {
		return "", fmt.Errorf("getFightNotice not found")
	}
	body := php[fn:]
	const prefix = `["notice"=>"`
	start := strings.Index(body, prefix)
	if start < 0 {
		return "", fmt.Errorf("getFightNotice notice payload not found")
	}
	rest := body[start+len(prefix):]
	end := strings.Index(rest, `"]`)
	if end < 0 {
		return "", fmt.Errorf("getFightNotice notice terminator not found")
	}
	notice := rest[:end]
	if strings.Contains(notice, `\"`) {
		return "", fmt.Errorf("getFightNotice notice contains escaped quotes")
	}
	return notice, nil
}

func checkContentfillFestivalGiftsPartial(root string, files map[string][]byte) error {
	existing, err := readPartialJSON(root, "contentfill/extensions/festival_gifts.json")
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
	for i := range firstList {
		if err := checkFestivalGiftItem(asMap(firstRows[i]), asMap(firstList[i]), shopRows, fmt.Sprintf("first[%d]", i)); err != nil {
			return err
		}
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
	if err := checkFestivalGiftTierKeys(existingTiers, tierTable); err != nil {
		return err
	}
	for _, tierKey := range sortedStringKeys(tierTable) {
		rawOfficial := tierTable[tierKey]
		officialItems, ok := rawOfficial.([]any)
		if !ok {
			return fmt.Errorf("contentfill/festival_gifts partial mismatch: official tier %s is %T, want array", tierKey, rawOfficial)
		}
		gotRaw := existingTiers[tierKey]
		gotItems, ok := gotRaw.([]any)
		if !ok || len(gotItems) != len(officialItems) {
			return fmt.Errorf("contentfill/festival_gifts partial mismatch: tier %s len %d, want %d", tierKey, len(gotItems), len(officialItems))
		}
		for i := range officialItems {
			if err := checkFestivalGiftItem(asMap(gotItems[i]), asMap(officialItems[i]), shopRows, fmt.Sprintf("tier %s[%d]", tierKey, i)); err != nil {
				return err
			}
		}
	}
	// Official reward ids that differ from the snapshot (missing shoplist ids
	// replaced by project reconciliation) remain the declared gap.
	return nil
}

func checkFestivalGiftTierKeys(existing, official map[string]any) error {
	for key := range official {
		if _, ok := existing[key]; !ok {
			return fmt.Errorf("contentfill/festival_gifts partial mismatch: missing official tier %s", key)
		}
	}
	for key := range existing {
		if _, ok := official[key]; !ok {
			return fmt.Errorf("contentfill/festival_gifts partial mismatch: unexpected snapshot tier %s", key)
		}
	}
	return nil
}

func checkFestivalGiftItem(item, want, shopRows map[string]any, where string) error {
	if intOf(item["count"]) != intOf(want["count"]) {
		return fmt.Errorf("contentfill/festival_gifts partial mismatch: %s count = %v, want %v", where, item["count"], want["count"])
	}
	key := strOf(item["key"])
	row, ok := shopRows[key]
	if !ok {
		return fmt.Errorf("contentfill/festival_gifts partial mismatch: %s key %q absent from activity/shoplist", where, key)
	}
	src := asMap(row)
	for _, field := range []string{"itemId", "name", "dsc", "icon"} {
		if strOf(item[field]) != strOf(src[field]) {
			return fmt.Errorf("contentfill/festival_gifts partial mismatch: %s.%s differs from activity/shoplist", where, field)
		}
	}
	return nil
}

func checkInheritskinPartial(root string, files map[string][]byte) error {
	existing, err := readPartialJSON(root, "inheritskin/extensions/content.json")
	if err != nil {
		return err
	}
	configRaw, err := backendJSON(files, "configureSystem/contentConfiguration.json")
	if err != nil {
		return err
	}
	configTable, ok := asMap(configRaw)["界面内容配置表"].(map[string]any)
	if !ok {
		return fmt.Errorf("inheritskin partial: contentConfiguration missing 界面内容配置表")
	}
	themeKeys := sortedNumericKeys(configTable)
	themes := make([]any, 0, len(themeKeys))
	for _, key := range themeKeys {
		row := asMap(configTable[key])
		themes = append(themes, map[string]any{
			"id": intOf(row["id"]), "uiId": strOf(row["uiId"]), "uiName": strOf(row["uiName"]),
			"price": intOf(row["price"]), "type": intOf(row["type"]), "rarity": intOf(row["rarity"]),
			"buttonbg": strOf(row["buttonbg"]), "button": strOf(row["button"]),
		})
	}
	if !partialJSONEqual(existing["themes"], themes) {
		return fmt.Errorf("inheritskin partial mismatch: themes differ from official configureSystem/contentConfiguration.json")
	}

	loader := newPartialLoader(files)
	propRaw, err := loader.parse("res/script/selfCreatedSkill/propMap.lua")
	if err != nil {
		return fmt.Errorf("inheritskin partial: parsing propMap.lua: %w", err)
	}
	propRows := asMap(asMap(propRaw)["Sheet1"])
	propKeys := make([]string, 0, len(propRows))
	for key := range propRows {
		propKeys = append(propKeys, key)
	}
	sort.Slice(propKeys, func(i, j int) bool {
		left, right := asMap(propRows[propKeys[i]]), asMap(propRows[propKeys[j]])
		lf, rf := intOf(left["functionType"]), intOf(right["functionType"])
		if lf != rf {
			return lf < rf
		}
		return strOf(left["id"]) < strOf(right["id"])
	})
	props := make([]any, 0, len(propKeys))
	for _, key := range propKeys {
		row := asMap(propRows[key])
		entry := map[string]any{
			"propId": strOf(row["id"]), "name": strOf(row["name"]),
			"functionType": intOf(row["functionType"]), "needLevel": intOf(row["needLevel"]),
			"needZhaoQuality": intOf(row["needZhaoQuality"]), "inconformityText": strOf(row["inconformityText"]),
		}
		for _, optional := range []string{"costCutDown", "createToQ2Weights", "createToQ3Weights"} {
			if value := intOf(row[optional]); value != 0 {
				entry[optional] = value
			}
		}
		props = append(props, entry)
	}
	if !partialJSONEqual(existing["props"], props) {
		return fmt.Errorf("inheritskin partial mismatch: props differ from official selfCreatedSkill/propMap.lua")
	}
	// inheritance rules/wash/skills/task sections remain the declared gap.
	return nil
}
