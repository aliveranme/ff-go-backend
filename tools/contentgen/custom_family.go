package main

import (
	"fmt"
	"sort"
)

func init() {
	customGenerators["social/assets/families.json"] = genSocialFamilies
	customGenerators["social/assets/sect_levels.json"] = genSocialSectLevels
	customGenerators["social/assets/sect_donations.json"] = genSocialSectDonations
	customGenerators["social/assets/sect_effects.json"] = genSocialSectEffects
	customGenerators["social/assets/sect_buildings.json"] = genSocialSectBuildings
	customGenerators["social/assets/sect_tasks.json"] = genSocialSectTasks
	customGenerators["contentfill/assets/feats.json"] = genContentfillFeats
	customGenerators["contentfill/assets/pursue.json"] = genContentfillPursue
	customGenerators["miscextra/assets/barter.json"] = genMiscextraBarter
}

func backendSheet(files map[string][]byte, rel, sheet string) (map[string]any, error) {
	raw, err := backendJSON(files, rel)
	if err != nil {
		return nil, err
	}
	outer, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not an object", rel)
	}
	table, ok := outer[sheet].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s has no %s table", rel, sheet)
	}
	return table, nil
}

func sortNumericKeysByField(rows []map[string]any, field string) {
	sort.Slice(rows, func(i, j int) bool {
		return intOf(rows[i][field]) < intOf(rows[j][field])
	})
}

func genSocialFamilies(files map[string][]byte, _ *luaLoader) (any, error) {
	raw, err := backendJSON(files, "family/family.json")
	if err != nil {
		return nil, err
	}
	families := asMap(asMap(raw)["familys"])
	out := make(map[string]any, len(families))
	for _, rawRow := range families {
		row := asMap(rawRow)
		out[strOf(row["name"])] = strOf(row["id"])
	}
	return map[string]any{"families": out}, nil
}

func genSocialSectLevels(files map[string][]byte, _ *luaLoader) (any, error) {
	table, err := backendFamilyTable(files, "family/sectLevel.json")
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(table))
	for _, raw := range table {
		rows = append(rows, asMap(raw))
	}
	sort.Slice(rows, func(i, j int) bool { return intOf(rows[i]["sectlevel"]) < intOf(rows[j]["sectlevel"]) })
	levels := make([]any, 0, len(rows))
	for _, row := range rows {
		levels = append(levels, map[string]any{
			"level": intOf(row["sectlevel"]), "prosperity": intOf(row["prosperity"]),
		})
	}
	return map[string]any{"levels": levels}, nil
}

func genSocialSectDonations(files map[string][]byte, _ *luaLoader) (any, error) {
	table, err := backendFamilyTable(files, "family/sectBuildDonate.json")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return intOf(keys[i]) < intOf(keys[j]) })
	donations := make([]any, 0, len(keys))
	for _, key := range keys {
		row := asMap(table[key])
		donations = append(donations, map[string]any{
			"conditions": row["donatecondition"], "donate": intOf(row["donate"]),
			"donateText": strOf(row["donatetext"]), "id": strOf(row["donateid"]),
			"renown": intOf(row["renown"]), "titleText": strOf(row["titletext"]),
			"upResources": intOf(row["upresources"]),
		})
	}
	return map[string]any{"donations": donations}, nil
}

func genSocialSectEffects(files map[string][]byte, _ *luaLoader) (any, error) {
	table, err := backendFamilyTable(files, "family/sectBuildEffect.json")
	if err != nil {
		return nil, err
	}
	effects := make(map[string]any)
	for key, raw := range table {
		row := asMap(raw)
		effect := asList(row["effect"])
		if len(effect) == 2 && strOf(effect[0]) == "taskul" {
			effects[key] = intOf(effect[1])
		}
	}
	return map[string]any{"effects": effects}, nil
}

func genSocialSectBuildings(files map[string][]byte, _ *luaLoader) (any, error) {
	return sectBuildingsProjection(files, true)
}

func genSocialSectTasks(files map[string][]byte, _ *luaLoader) (any, error) {
	table, err := backendFamilyTable(files, "family/tasks.json")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return intOf(keys[i]) < intOf(keys[j]) })
	tasks := make([]any, 0, len(keys))
	for _, key := range keys {
		row := asMap(table[key])
		awards := make([]any, 0, len(asList(row["awards"])))
		for _, rawAward := range asList(row["awards"]) {
			pair := asList(rawAward)
			if len(pair) < 2 {
				return nil, fmt.Errorf("tasks %s has malformed award", key)
			}
			awards = append(awards, []any{strOf(pair[0]), intOf(pair[1])})
		}
		tasks = append(tasks, map[string]any{
			"awards": awards, "hours": intOf(row["time"]), "id": strOf(row["taskid"]),
			"name": strOf(row["name"]), "sign": row["sign"], "type": intOf(row["type"]),
			"unlock": row["unlockcondition"],
		})
	}
	return map[string]any{"tasks": tasks}, nil
}

func sectBuildingsProjection(files map[string][]byte, full bool) (any, error) {
	table, err := backendFamilyTable(files, "family/sectBuildInfo.json")
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(table))
	for _, raw := range table {
		rows = append(rows, asMap(raw))
	}
	sort.Slice(rows, func(i, j int) bool {
		if intOf(rows[i]["buildingid"]) != intOf(rows[j]["buildingid"]) {
			return intOf(rows[i]["buildingid"]) < intOf(rows[j]["buildingid"])
		}
		return intOf(rows[i]["buildlv"]) < intOf(rows[j]["buildlv"])
	})
	type building struct {
		id     string
		name   string
		levels []any
	}
	order := make([]string, 0)
	byID := map[string]*building{}
	for _, row := range rows {
		id := strOf(row["buildingid"])
		entry := byID[id]
		if entry == nil {
			entry = &building{id: id, name: strOf(row["buildname"])}
			byID[id] = entry
			order = append(order, id)
		}
		level := map[string]any{
			"level": intOf(row["buildlv"]), "maxExp": intOf(row["maxupresources"]),
			"effectIds": row["effectid"],
		}
		if full {
			sgbPoint := int64(0)
			conditions := asList(row["condition"])
			if len(conditions) > 0 {
				pair := asList(conditions[0])
				if len(pair) > 1 && strOf(pair[0]) == "sgbpoint" {
					sgbPoint = intOf(pair[1])
				}
			}
			level["cescalation"] = intOf(row["cescalation"])
			level["donateIds"] = row["donateid"]
			level["sgbpoint"] = sgbPoint
		}
		entry.levels = append(entry.levels, level)
	}
	buildings := make([]any, 0, len(order))
	for _, id := range order {
		entry := byID[id]
		buildings = append(buildings, map[string]any{
			"id": entry.id, "name": entry.name, "levels": entry.levels,
		})
	}
	return map[string]any{"buildings": buildings}, nil
}

func genContentfillFeats(files map[string][]byte, _ *luaLoader) (any, error) {
	table, err := backendFamilyTable(files, "family/featInfo.json")
	if err != nil {
		return nil, err
	}
	shop, err := backendSheet(files, "activity/shoplist.json", "Sheet1")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return intOf(keys[i]) < intOf(keys[j]) })
	feats := make([]any, 0, len(keys))
	for _, key := range keys {
		row := asMap(table[key])
		awards := make([]any, 0, len(asList(row["awards"])))
		for _, rawAward := range asList(row["awards"]) {
			pair := asList(rawAward)
			if len(pair) < 2 {
				return nil, fmt.Errorf("feat %s has malformed award", key)
			}
			awardKey := strOf(pair[0])
			shopRow := asMap(shop[awardKey])
			if len(shopRow) == 0 {
				return nil, fmt.Errorf("feat %s award %s missing from shoplist", key, awardKey)
			}
			awards = append(awards, map[string]any{
				"key": awardKey, "itemId": strOf(shopRow["itemId"]),
				"number": intOf(pair[1]), "name": strOf(shopRow["name"]),
			})
		}
		completion := make([]any, 0, 2)
		if rawCompletion := asList(row["Completion"]); len(rawCompletion) > 0 {
			inner := asList(rawCompletion[0])
			if len(inner) > 0 {
				completion = append(completion, strOf(inner[0]))
			}
			if len(inner) > 1 {
				completion = append(completion, intOf(inner[1]))
			} else if len(inner) == 1 {
				completion = append(completion, int64(1))
			}
		}
		feats = append(feats, map[string]any{
			"id": strOf(row["featsid"]), "label": intOf(row["label"]), "camp": intOf(row["camp"]),
			"title": strOf(row["title"]), "text": strOf(row["text"]),
			"awardText": row["awardtext"], "awards": awards, "completion": completion,
		})
	}
	classTable, err := backendFamilyTable(files, "family/featClassLevel.json")
	if err != nil {
		return nil, err
	}
	classRows := make([]map[string]any, 0, len(classTable))
	for _, raw := range classTable {
		classRows = append(classRows, asMap(raw))
	}
	sort.SliceStable(classRows, func(i, j int) bool {
		if strOf(classRows[i]["familyId"]) != strOf(classRows[j]["familyId"]) {
			return strOf(classRows[i]["familyId"]) < strOf(classRows[j]["familyId"])
		}
		return intOf(classRows[i]["classlevel"]) < intOf(classRows[j]["classlevel"])
	})
	classLevels := make([]any, 0, len(classRows))
	for _, row := range classRows {
		classLevels = append(classLevels, map[string]any{
			"familyId": strOf(row["familyId"]), "classlevel": intOf(row["classlevel"]),
			"text": strOf(row["text"]), "featscount": intOf(row["featscount"]),
		})
	}
	return map[string]any{"feats": feats, "classLevels": classLevels}, nil
}

func genContentfillPursue(files map[string][]byte, _ *luaLoader) (any, error) {
	rawEffects, err := backendJSON(files, "family/pursueEffectConfig.json")
	if err != nil {
		return nil, err
	}
	effects := map[string]any{}
	for key, raw := range asMap(asMap(rawEffects)["data"]) {
		effects[key] = copyRow(asMap(raw))
	}
	statesTable, err := backendFamilyTable(files, "family/familyStateConfig.json")
	if err != nil {
		return nil, err
	}
	states := map[string]any{}
	for key, raw := range statesTable {
		states[key] = copyRow(asMap(raw))
	}
	return map[string]any{"effects": effects, "states": states}, nil
}

func genMiscextraBarter(files map[string][]byte, _ *luaLoader) (any, error) {
	rawShelves, err := backendJSON(files, "family/barterShelfConfig.json")
	if err != nil {
		return nil, err
	}
	shelfRows := make([]map[string]any, 0)
	for _, raw := range asMap(asMap(rawShelves)["data"]) {
		shelfRows = append(shelfRows, asMap(raw))
	}
	sortNumericKeysByField(shelfRows, "shopId")
	shelves := make([]any, 0, len(shelfRows))
	for _, row := range shelfRows {
		shelves = append(shelves, map[string]any{
			"id": strOf(row["shopId"]), "purchaseCount": intOf(row["purchaseCount"]),
			"shopList": row["shopList"],
		})
	}
	rawCommodities, err := backendJSON(files, "family/barterCommodityConfig.json")
	if err != nil {
		return nil, err
	}
	commodityRows := make([]map[string]any, 0)
	for _, raw := range asMap(asMap(rawCommodities)["data"]) {
		commodityRows = append(commodityRows, asMap(raw))
	}
	sortNumericKeysByField(commodityRows, "commodity")
	commodities := make([]any, 0, len(commodityRows))
	for _, row := range commodityRows {
		commodities = append(commodities, map[string]any{
			"commodity": intOf(row["commodity"]), "titleText": strOf(row["titleText"]),
			"contentText": strOf(row["contentText"]), "unlockText": strOf(row["unlockText"]),
			"unlockCondition": row["unlockCondition"], "consList": row["consList"],
			"getList": row["getList"],
		})
	}
	return map[string]any{"shelves": shelves, "commodities": commodities}, nil
}
