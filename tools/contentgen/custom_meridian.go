package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

var customGenerators = map[string]func(map[string][]byte, *luaLoader) (any, error){
	"meridian/assets/meridian.json":              genMeridian,
	"meridian/assets/insight.json":               genInsight,
	"festival/assets/activities.json":            genFestivalActivitiesCapture,
	"shop/assets/store.json":                     genShopStoreCapture,
	"shop/assets/limit_package.json":             genShopLimitPackageCapture,
	"shop/assets/privilege.json":                 genShopPrivilegeCapture,
	"biwu/extensions/content.json":               genBiwuContent,
	"common/extensions/spend.json":               genCommonSpend,
	"contentfill/extensions/activities.json":     genContentfillActivities,
	"contentfill/extensions/festival_gifts.json": genContentfillFestivalGifts,
	"festival/extensions/goods.json":             genFestivalGoods,
	"inheritskin/extensions/content.json":        genInheritskinContent,
	"miscextra/extensions/boards.json":           genMiscextraBoards,
	"miscsystems/extensions/miscsystems.json":    genMiscsystemsContent,
	"tasksystem/extensions/config.json":          genTasksystemConfig,
	"shop/extensions/catalog.json":               genShopCatalog,
}

func backendJSON(files map[string][]byte, rel string) (any, error) {
	raw, ok := files["backend/"+rel]
	if !ok {
		return nil, fmt.Errorf("missing official backend source %q", rel)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", rel, err)
	}
	return value, nil
}

func asMap(value any) map[string]any {
	table, _ := value.(map[string]any)
	return table
}

func asList(value any) []any {
	items, _ := value.([]any)
	return items
}

func intOf(value any) int64 {
	switch typed := value.(type) {
	case float64:
		return int64(typed)
	case int64:
		return typed
	case json.Number:
		n, _ := typed.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return n
	default:
		return 0
	}
}

func strOf(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return ""
	}
}

func pairList(value any) []any {
	out := make([]any, 0)
	for _, item := range asList(value) {
		pair := asList(item)
		if len(pair) >= 2 {
			out = append(out, []any{strOf(pair[0]), intOf(pair[1])})
		}
	}
	return out
}

func genMeridian(files map[string][]byte, _ *luaLoader) (any, error) {
	chartsRawValue, err := backendJSON(files, "HiddenMeridian/MeridianMapConfig.json")
	if err != nil {
		return nil, err
	}
	acupointsRawValue, err := backendJSON(files, "HiddenMeridian/AcupointConfig.json")
	if err != nil {
		return nil, err
	}
	linksRawValue, err := backendJSON(files, "HiddenMeridian/MeridianLinkConfig.json")
	if err != nil {
		return nil, err
	}
	chartsRaw := asMap(asMap(chartsRawValue)["玄脉图"])
	acupointsRaw := asMap(asMap(acupointsRawValue)["玄脉图"])
	linksRaw := asMap(asMap(linksRawValue)["玄络"])

	sortedKeys := func(table map[string]any) []string {
		keys := make([]string, 0, len(table))
		for key := range table {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			ci, cj := intOf(asMap(table[keys[i]])["class"]), intOf(asMap(table[keys[j]])["class"])
			if ci != cj {
				return ci < cj
			}
			return keys[i] < keys[j]
		})
		return keys
	}

	charts := make([]any, 0, len(chartsRaw))
	for _, cid := range sortedKeys(chartsRaw) {
		chart := asMap(chartsRaw[cid])
		grooves := make([]any, 0)
		for index := 1; index < 100; index++ {
			groove := chart[fmt.Sprintf("groove%d", index)]
			if groove == nil || groove == "" {
				continue
			}
			precondition := make([]any, 0)
			for _, entry := range asList(chart[fmt.Sprintf("precondition%d", index)]) {
				row := make([]any, 0)
				for _, item := range asList(entry) {
					row = append(row, strOf(item))
				}
				precondition = append(precondition, row)
			}
			grooves = append(grooves, map[string]any{
				"id":  strOf(groove),
				"pre": precondition,
			})
		}
		charts = append(charts, map[string]any{
			"id":       cid,
			"name":     strOf(chart["name"]),
			"class":    intOf(chart["class"]),
			"time":     intOf(chart["time"]),
			"resource": pairList(chart["resource"]),
			"grooves":  grooves,
		})
	}

	acupoints := make([]any, 0, len(acupointsRaw))
	for _, aid := range sortedKeys(acupointsRaw) {
		acupoint := asMap(acupointsRaw[aid])
		acupoints = append(acupoints, map[string]any{
			"id":       aid,
			"name":     strOf(acupoint["name"]),
			"type":     intOf(acupoint["type"]),
			"class":    intOf(acupoint["class"]),
			"time":     intOf(acupoint["time"]),
			"resource": pairList(acupoint["resource"]),
		})
	}

	links := make([]any, 0, len(linksRaw))
	for _, lid := range sortedKeys(linksRaw) {
		link := asMap(linksRaw[lid])
		links = append(links, map[string]any{
			"id":       lid,
			"name":     strOf(link["name"]),
			"type":     intOf(link["type"]),
			"class":    intOf(link["class"]),
			"resource": pairList(link["resource"]),
		})
	}
	return map[string]any{"charts": charts, "acupoints": acupoints, "links": links}, nil
}

func genInsight(files map[string][]byte, loader *luaLoader) (any, error) {
	levelsRawValue, err := backendJSON(files, "skill/activeZhaoMeditateLevel.json")
	if err != nil {
		return nil, err
	}
	levelsRaw := asMap(asMap(levelsRawValue)["data"])
	levelKeys := make([]string, 0, len(levelsRaw))
	for key := range levelsRaw {
		levelKeys = append(levelKeys, key)
	}
	sort.Slice(levelKeys, func(i, j int) bool { return intOf(levelKeys[i]) < intOf(levelKeys[j]) })
	levels := make([]any, 0, len(levelKeys))
	for _, key := range levelKeys {
		row := asMap(levelsRaw[key])
		needSkills := make([]any, 0)
		for _, group := range asList(row["upgradeNeedSkillList"]) {
			values := make([]any, 0)
			for _, item := range asList(group) {
				values = append(values, intOf(item))
			}
			needSkills = append(needSkills, values)
		}
		levels = append(levels, map[string]any{
			"level":       intOf(key),
			"needTotal":   intOf(row["upgradeNeedSkillTotal"]),
			"needSkills":  needSkills,
			"cost":        pairList(row["upgradeCost"]),
			"canyeProf":   intOf(row["canyeToProficiencyAdd"]),
			"powerProf":   intOf(row["powerToProficiencyAdd"]),
			"canyePower":  intOf(row["canyeToPowerAdd"]),
			"weeklyLimit": intOf(row["weeklyEnergyLimit"]),
		})
	}

	canyeValue, err := loader.parse("res/script/skill/activeZhaoMeditateCanye.lua")
	if err != nil {
		return nil, err
	}
	canyeRaw := asMap(asMap(canyeValue)["data"])
	canye := make(map[string]any, len(canyeRaw))
	zhao := make([]string, 0)
	for id, value := range canyeRaw {
		row := asMap(value)
		canye[id] = map[string]any{
			"e": intOf(row["toEnergyBase"]),
			"p": intOf(row["toProficiencyBase"]),
			"t": intOf(row["costTimeBase"]),
		}
		if strings.HasSuffix(id, "canye") {
			zhao = append(zhao, strings.TrimSuffix(id, "canye"))
		}
	}
	sort.Strings(zhao)

	constValue, err := loader.parse("res/script/skill/activeZhaoMeditateConst.lua")
	if err != nil {
		return nil, err
	}
	constRaw := asMap(asMap(constValue)["data"])
	constants := make(map[string]any, len(constRaw))
	for key, value := range constRaw {
		constants[key] = intOf(asMap(value)["content"])
	}

	skillValue, err := loader.parse("res/script/skill/skill.lua")
	if err != nil {
		return nil, err
	}
	skillRaw := asMap(asMap(skillValue)["skills"])
	skills := make(map[string]any)
	names := make(map[string]any)
	for id, value := range skillRaw {
		row := asMap(value)
		if classify := strOf(row["wxclassify"]); classify != "" && classify != "0" {
			skills[id] = classify
		}
		if name := strOf(row["name"]); name != "" {
			names[id] = name
		}
	}

	return map[string]any{
		"levels":     levels,
		"canye":      canye,
		"const":      constants,
		"skills":     skills,
		"skillNames": names,
		"zhao":       zhao,
	}, nil
}
