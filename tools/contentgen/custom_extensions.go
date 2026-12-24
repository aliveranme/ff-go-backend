package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
)

//go:embed extensions
var extensionFS embed.FS

func decodeExtensionAny(rel string) (any, error) {
	raw, err := extensionFS.ReadFile("extensions/" + rel)
	if err != nil {
		return nil, fmt.Errorf("reading project extension %s: %w", rel, err)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decoding project extension %s: %w", rel, err)
	}
	return value, nil
}

func decodeExtensionMap(rel string) (map[string]any, error) {
	value, err := decodeExtensionAny(rel)
	if err != nil {
		return nil, err
	}
	table, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("project extension %s is %T, want object", rel, value)
	}
	return table, nil
}

func genBiwuContent(files map[string][]byte, _ *luaLoader) (any, error) {
	raw, ok := files["php/FightController2.php"]
	if !ok {
		return nil, fmt.Errorf("missing official PHP source php/FightController2.php")
	}
	notice, err := extractFightNotice(string(raw))
	if err != nil {
		return nil, err
	}
	ext, err := decodeExtensionMap("biwu/content.json")
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(ext)+1)
	for key, value := range ext {
		out[key] = value
	}
	out["notice"] = notice
	return out, nil
}

func genCommonSpend(_ map[string][]byte, _ *luaLoader) (any, error) {
	return decodeExtensionAny("common/spend.json")
}

func genContentfillActivities(_ map[string][]byte, _ *luaLoader) (any, error) {
	return decodeExtensionAny("contentfill/activities.json")
}

func genShopCatalog(_ map[string][]byte, _ *luaLoader) (any, error) {
	return decodeExtensionAny("shop/catalog.json")
}

func genContentfillFestivalGifts(files map[string][]byte, loader *luaLoader) (any, error) {
	ext, err := decodeExtensionMap("contentfill/festival_gifts.json")
	if err != nil {
		return nil, err
	}
	activityRaw, err := loader.parse("res/script/activity/shoplist.lua")
	if err != nil {
		return nil, fmt.Errorf("parsing activity/shoplist.lua: %w", err)
	}
	shopRows := asMap(asMap(activityRaw)["Sheet1"])

	firstRaw, ok := files["src/app/views/layer/ActionLayer/NewShouChongLayer.lua"]
	if !ok {
		return nil, fmt.Errorf("missing NewShouChongLayer.lua")
	}
	firstLua, err := extractLuaArrayAssignment(string(firstRaw), "rewardList")
	if err != nil {
		return nil, fmt.Errorf("parsing NewShouChongLayer rewardList: %w", err)
	}
	firstSpecs := asList(ext["first"])
	first, err := buildFestivalGiftRows(firstLua, firstSpecs, shopRows, "first")
	if err != nil {
		return nil, err
	}

	tierRaw, ok := files["src/app/views/layer/ActionLayer/LeiJiChongZhiLayer.lua"]
	if !ok {
		return nil, fmt.Errorf("missing LeiJiChongZhiLayer.lua")
	}
	tierLua, err := parseLuaAssignmentTable(tierRaw, "rewardList")
	if err != nil {
		return nil, fmt.Errorf("parsing LeiJiChongZhiLayer rewardList: %w", err)
	}
	tierSpecs := asMap(ext["tiers"])
	tierKeys := sortedNumericKeys(tierLua)
	if len(tierKeys) != len(tierSpecs) {
		return nil, fmt.Errorf("festival_gifts project extension tiers = %d, official = %d", len(tierSpecs), len(tierKeys))
	}
	tiers := make(map[string]any, len(tierKeys))
	tierOrder := make([]any, 0, len(tierKeys))
	for _, tierKey := range tierKeys {
		officialItems, ok := tierLua[tierKey].([]any)
		if !ok {
			return nil, fmt.Errorf("official festival tier %s is %T, want array", tierKey, tierLua[tierKey])
		}
		specs, ok := tierSpecs[tierKey].([]any)
		if !ok {
			return nil, fmt.Errorf("project extension missing tier %s", tierKey)
		}
		rows, err := buildFestivalGiftRows(officialItems, specs, shopRows, "tier "+tierKey)
		if err != nil {
			return nil, err
		}
		tiers[tierKey] = rows
		tierOrder = append(tierOrder, intOf(tierKey))
	}
	return map[string]any{"first": first, "tiers": tiers, "tierOrder": tierOrder}, nil
}

func buildFestivalGiftRows(official, specs []any, shopRows map[string]any, where string) ([]any, error) {
	if len(official) != len(specs) {
		return nil, fmt.Errorf("festival_gifts %s official items = %d, project keys = %d", where, len(official), len(specs))
	}
	out := make([]any, 0, len(official))
	for i, rawItem := range official {
		item := asMap(rawItem)
		spec := asMap(specs[i])
		key := strOf(spec["key"])
		row, ok := shopRows[key]
		if !ok {
			return nil, fmt.Errorf("festival_gifts %s[%d] key %q absent from activity/shoplist", where, i, key)
		}
		src := asMap(row)
		out = append(out, map[string]any{
			"key": key, "itemId": strOf(src["itemId"]), "name": strOf(src["name"]),
			"dsc": strOf(src["dsc"]), "icon": strOf(src["icon"]),
			"count": intOf(item["count"]), "orig": strOf(spec["orig"]),
		})
	}
	return out, nil
}

func genFestivalGoods(files map[string][]byte, loader *luaLoader) (any, error) {
	ext, err := decodeExtensionMap("festival/goods.json")
	if err != nil {
		return nil, err
	}
	activityRaw, err := loader.parse("res/script/activity/shoplist.lua")
	if err != nil {
		return nil, fmt.Errorf("parsing activity/shoplist.lua: %w", err)
	}
	activityRows := asMap(asMap(activityRaw)["Sheet1"])
	storeRaw, err := loader.parse("res/script/store/shoplist.lua")
	if err != nil {
		return nil, fmt.Errorf("parsing store/shoplist.lua: %w", err)
	}
	storeRows := asMap(asMap(storeRaw)["Sheet1"])

	catalog := make([]any, 0)
	for _, rawID := range asList(ext["catalogIds"]) {
		id := strOf(rawID)
		row := asMap(activityRows[id])
		if row == nil {
			return nil, fmt.Errorf("festival/goods catalog id %q absent from activity/shoplist", id)
		}
		catalog = append(catalog, map[string]any{
			"dsc": strOf(row["dsc"]), "icon": strOf(row["icon"]), "id": id,
			"itemId": strOf(row["itemId"]), "itype": intOf(row["itype"]), "name": strOf(row["name"]),
		})
	}
	store := make(map[string]any, len(asList(ext["storeIds"])))
	for _, rawID := range asList(ext["storeIds"]) {
		id := strOf(rawID)
		row := asMap(storeRows[id])
		if row == nil {
			return nil, fmt.Errorf("festival/goods store id %q absent from store/shoplist", id)
		}
		store[id] = map[string]any{
			"icon": strOf(row["icon"]), "itemId": strOf(row["itemId"]),
			"itype": intOf(row["itype"]), "name": strOf(row["name"]),
		}
	}
	return map[string]any{"catalog": catalog, "store": store}, nil
}

func genInheritskinContent(files map[string][]byte, loader *luaLoader) (any, error) {
	themes, props, err := buildInheritskinOfficial(files, loader)
	if err != nil {
		return nil, err
	}
	ext, err := decodeExtensionMap("inheritskin/content.json")
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(ext)+2)
	for key, value := range ext {
		out[key] = value
	}
	out["themes"] = themes
	out["props"] = props
	return out, nil
}

func buildInheritskinOfficial(files map[string][]byte, loader *luaLoader) ([]any, []any, error) {
	configRaw, err := backendJSON(files, "configureSystem/contentConfiguration.json")
	if err != nil {
		return nil, nil, err
	}
	configTable, ok := asMap(configRaw)["界面内容配置表"].(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("contentConfiguration missing 界面内容配置表")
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
	propRaw, err := loader.parse("res/script/selfCreatedSkill/propMap.lua")
	if err != nil {
		return nil, nil, fmt.Errorf("parsing propMap.lua: %w", err)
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
	return themes, props, nil
}

func buildMiscextraKongfuDesc(loader *luaLoader) ([]any, error) {
	raw, err := loader.parse("res/script/skill/kongfuDesc.lua")
	if err != nil {
		return nil, fmt.Errorf("parsing kongfuDesc.lua: %w", err)
	}
	rows := asMap(asMap(raw)["data"])
	keys := sortedNumericKeys(rows)
	out := make([]any, 0, len(keys))
	for _, key := range keys {
		row := asMap(rows[key])
		out = append(out, map[string]any{
			"score": intOf(row["kongfu"]),
			"text":  strOf(row["dscColor"]) + strOf(row["dscText"]),
		})
	}
	return out, nil
}

func genMiscextraBoards(_ map[string][]byte, loader *luaLoader) (any, error) {
	ext, err := decodeExtensionMap("miscextra/boards.json")
	if err != nil {
		return nil, err
	}
	kongfu, err := buildMiscextraKongfuDesc(loader)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"kongfuDesc": kongfu,
		"moneyDesc":  ext["moneyDesc"],
		"yueliDesc":  ext["yueliDesc"],
	}, nil
}

func genMiscsystemsContent(_ map[string][]byte, _ *luaLoader) (any, error) {
	ext, err := decodeExtensionMap("miscsystems/miscsystems.json")
	if err != nil {
		return nil, err
	}
	payload, err := captureEndpointPayload("viewing.json", "/api/v5/get_viewing_hall")
	if err != nil {
		return nil, err
	}
	data := asMap(payload["data"])
	if data == nil {
		return nil, fmt.Errorf("viewing capture payload.data is not an object")
	}
	needSecurities := intOf(ext["viewingNeedSecurities"])
	if needSecurities <= 0 {
		return nil, fmt.Errorf("miscsystems extension viewingNeedSecurities must be positive")
	}
	rewards := make([]any, 0)
	for i, rawReward := range asList(data["rewards"]) {
		reward := asMap(rawReward)
		if reward == nil {
			return nil, fmt.Errorf("viewing capture reward %d is not an object", i)
		}
		rewards = append(rewards, map[string]any{
			"id": intOf(reward["id"]), "itemId": strOf(reward["itemId"]), "name": strOf(reward["name"]),
			"number": intOf(reward["number"]), "icon": strOf(reward["icon"]),
			"itemType": intOf(reward["itemType"]), "awardType": intOf(reward["awardType"]),
			"maxTimes": intOf(reward["maxTimes"]), "needSecurities": needSecurities,
		})
	}
	out := make(map[string]any, len(ext)+2)
	for key, value := range ext {
		if key == "viewingNeedSecurities" {
			continue
		}
		out[key] = value
	}
	out["coolDown"] = intOf(data["coolDown"])
	out["viewRules"] = data["ruleDesc"]
	out["viewRewards"] = rewards
	return out, nil
}

func genTasksystemConfig(files map[string][]byte, _ *luaLoader) (any, error) {
	baseRaw, err := genTraining(files, nil)
	if err != nil {
		return nil, err
	}
	base := asMap(baseRaw)
	ext, err := decodeExtensionMap("tasksystem/config.json")
	if err != nil {
		return nil, err
	}
	display := asMap(ext["activities"])
	activities := make([]any, 0)
	for _, rawRow := range asList(base["activities"]) {
		row := asMap(rawRow)
		activityID := strOf(row["activityId"])
		displayRow := asMap(display[activityID])
		if displayRow == nil {
			return nil, fmt.Errorf("tasksystem project extension missing activity %q", activityID)
		}
		outRow := make(map[string]any, len(row)+5)
		for key, value := range row {
			outRow[key] = value
		}
		for _, field := range []string{"name", "detailTime", "detailDesc", "start", "end"} {
			outRow[field] = displayRow[field]
		}
		activities = append(activities, outRow)
	}
	return map[string]any{
		"activities": activities,
		"tasks":      base["tasks"],
		"tiers":      base["tiers"],
		"gifts":      base["gifts"],
	}, nil
}
