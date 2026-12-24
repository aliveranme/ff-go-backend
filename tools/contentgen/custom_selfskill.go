package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func init() {
	customGenerators["selfskill/assets/catalog.json"] = genSelfskillCatalog
}

func parseLuaTable(loader *luaLoader, name string) (map[string]any, error) {
	value, err := loader.parse("res/script/selfCreatedSkill/" + name)
	if err != nil {
		return nil, err
	}
	table := asMap(value)
	if table == nil {
		return nil, fmt.Errorf("%s is not a table", name)
	}
	return table, nil
}

func sortedRowsByNumber(table map[string]any) []map[string]any {
	rows := make([]map[string]any, 0, len(table))
	for _, raw := range table {
		rows = append(rows, asMap(raw))
	}
	sort.Slice(rows, func(i, j int) bool { return intOf(rows[i]["id"]) < intOf(rows[j]["id"]) })
	return rows
}

func genSelfskillCatalog(_ map[string][]byte, loader *luaLoader) (any, error) {
	colorsTable, err := parseLuaTable(loader, "zhaoColors.lua")
	if err != nil {
		return nil, err
	}
	colors := make([]any, 0)
	for _, row := range sortedRowsByNumber(asMap(colorsTable["颜色表"])) {
		colors = append(colors, map[string]any{
			"id": intOf(row["id"]), "name": strOf(row["name"]),
			"lock": intOf(row["lock"]), "price": intOf(row["yuanbao"]),
		})
	}

	afterAffix, err := parseLuaTable(loader, "skillAfterAffix.lua")
	if err != nil {
		return nil, err
	}
	affixs := make([]any, 0)
	for _, row := range sortedRowsByNumber(asMap(afterAffix["后缀内容"])) {
		affixs = append(affixs, map[string]any{
			"id": intOf(row["id"]), "name": strOf(row["name"]), "type": intOf(row["type"]),
			"lock": intOf(row["lock"]), "price": intOf(row["yuanbao"]),
		})
	}

	zhaosText, err := parseLuaTable(loader, "zhaosText.lua")
	if err != nil {
		return nil, err
	}
	seriesTable := asMap(zhaosText["系列"])
	series := make([]any, 0, len(seriesTable))
	seriesIDs := map[string]bool{}
	for _, row := range sortedRowsByNumber(seriesTable) {
		id := intOf(row["id"])
		seriesIDs[strconv.FormatInt(id, 10)] = true
		series = append(series, map[string]any{
			"id": id, "name": strOf(row["name"]), "wxtype": intOf(row["wxtype"]),
			"lock": intOf(row["lock"]), "price": intOf(row["yuanbao"]),
		})
	}
	textBuckets := map[string][]int64{}
	for _, raw := range asMap(zhaosText["文本内容"]) {
		row := asMap(raw)
		seriesKey := strconv.FormatInt(intOf(row["seriesId"]), 10)
		if !seriesIDs[seriesKey] {
			continue
		}
		textBuckets[seriesKey] = append(textBuckets[seriesKey], intOf(row["id"]))
	}
	texts := make(map[string]any, len(textBuckets))
	for key, ids := range textBuckets {
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		out := make([]any, 0, len(ids))
		for _, id := range ids {
			out = append(out, id)
		}
		texts[key] = out
	}

	skillTemplates, err := parseLuaTable(loader, "skillTemplates.lua")
	if err != nil {
		return nil, err
	}
	skills := make([]any, 0)
	for _, row := range sortedRowsByNumber(asMap(skillTemplates["skills"])) {
		skills = append(skills, map[string]any{
			"id": intOf(row["id"]), "thirdType": intOf(row["thirdType"]), "methods": intOf(row["methods"]),
		})
	}

	zhaoTemplates, err := parseLuaTable(loader, "zhaoTemplates.lua")
	if err != nil {
		return nil, err
	}
	zhaos := make([]any, 0)
	for _, row := range sortedRowsByNumber(asMap(zhaoTemplates["招式"])) {
		zhaos = append(zhaos, map[string]any{
			"id": intOf(row["id"]), "type": intOf(row["type"]), "grade": intOf(row["grade"]),
			"outputType": intOf(row["outputType"]), "action": intOf(row["action"]),
			"useType": intOf(row["useType"]),
		})
	}

	liLian, err := parseLuaTable(loader, "liLianTaskZhaos.lua")
	if err != nil {
		return nil, err
	}
	rulesTable := asMap(liLian["词缀规则"])
	rules := make([]any, 0, len(rulesTable))
	for _, row := range sortedRowsByNumber(rulesTable) {
		rules = append(rules, map[string]any{
			"id": intOf(row["id"]), "affixId": strOf(row["affixId"]),
			"effect1": intOf(row["effect1"]), "effect2": intOf(row["effect2"]),
			"effect3": intOf(row["effect3"]), "needLv": intOf(row["needLv"]),
			"random": intOf(row["isRandom"]),
		})
	}

	namesTable, err := parseLuaTable(loader, "nameLibrary.lua")
	if err != nil {
		return nil, err
	}
	wordSets := map[string]map[string]bool{"words1": {}, "words2": {}, "words3": {}}
	for _, raw := range asMap(namesTable["招式"]) {
		row := asMap(raw)
		for field := range wordSets {
			if word := strOf(row[field]); word != "" {
				wordSets[field][word] = true
			}
		}
	}
	names := map[string]any{}
	for field, set := range wordSets {
		list := make([]string, 0, len(set))
		for word := range set {
			list = append(list, word)
		}
		sort.Strings(list)
		out := make([]any, 0, len(list))
		for _, word := range list {
			out = append(out, word)
		}
		names[field] = out
	}

	paramsTable, err := parseLuaTable(loader, "params.lua")
	if err != nil {
		return nil, err
	}
	params := asMap(paramsTable["通用参数"])
	paramValue := func(key string) any { return asMap(params[key])["param"] }
	completeAll, err := selfskillInt(paramValue("complete_all_num"))
	if err != nil {
		return nil, fmt.Errorf("complete_all_num: %w", err)
	}
	completeGeneral, err := selfskillInt(paramValue("complete_general_num"))
	if err != nil {
		return nil, fmt.Errorf("complete_general_num: %w", err)
	}
	zhaoMax := map[string]any{}
	for _, part := range strings.Split(strOf(paramValue("creat_zhao_numMax")), "|") {
		key, value, ok := strings.Cut(part, "#")
		if !ok {
			return nil, fmt.Errorf("creat_zhao_numMax segment %q", part)
		}
		parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("creat_zhao_numMax %s: %w", key, err)
		}
		zhaoMax[key] = parsed
	}
	qualityCount := map[int64]int64{}
	for _, raw := range asMap(liLian["招式规则"]) {
		qualityCount[intOf(asMap(raw)["quality"])]++
	}
	qualityWeights := make([]any, 0)
	for _, quality := range []int64{1, 2, 3, 4} {
		count := qualityCount[quality]
		if count == 0 && quality == 4 {
			// Matches the runtime fallback when config_selfwx_zquality is absent.
			count = 1
		}
		if count > 0 {
			qualityWeights = append(qualityWeights, []any{quality, count})
		}
	}
	paramsOut := map[string]any{
		"completeAllNum": completeAll, "completeGeneralNum": completeGeneral,
		"zhaoMax": zhaoMax, "qualityWeights": qualityWeights,
	}

	propMap, err := parseLuaTable(loader, "propMap.lua")
	if err != nil {
		return nil, err
	}
	propRows := make([]map[string]any, 0)
	for key, raw := range asMap(propMap["Sheet1"]) {
		row := asMap(raw)
		if intOf(row["functionType"]) != 1 {
			continue
		}
		row["_key"] = key
		propRows = append(propRows, row)
	}
	sort.Slice(propRows, func(i, j int) bool { return strOf(propRows[i]["_key"]) < strOf(propRows[j]["_key"]) })
	props := make([]any, 0, len(propRows))
	for _, row := range propRows {
		props = append(props, map[string]any{
			"propId": strOf(row["_key"]), "successRateAdd": selfskillFloat(row["successRateAdd"]),
		})
	}

	return map[string]any{
		"colors": colors, "affixs": affixs, "series": series, "texts": texts,
		"skills": skills, "zhaos": zhaos, "rules": rules, "names": names,
		"params": paramsOut, "props": props,
	}, nil
}

func selfskillInt(value any) (int64, error) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), nil
	case int64:
		return typed, nil
	case json.Number:
		return typed.Int64()
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, err
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("unsupported integer %T", value)
	}
}

func selfskillFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int64:
		return float64(typed)
	case json.Number:
		parsed, _ := typed.Float64()
		return parsed
	case string:
		parsed, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed
	default:
		return 0
	}
}
