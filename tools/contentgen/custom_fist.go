package main

import (
	"fmt"
	"sort"
)

func init() {
	customGenerators["fist/assets/params.json"] = genFistParams
	customGenerators["fist/assets/branches.json"] = genFistBranches
	customGenerators["fist/assets/tasks.json"] = genFistTasks
	customGenerators["fist/assets/techniques.json"] = genFistTechniques
	customGenerators["fist/assets/characters.json"] = genFistCharacters
	customGenerators["fist/assets/progression.json"] = genFistProgression
}

func genFistParams(files map[string][]byte, _ *luaLoader) (any, error) {
	constRaw, err := backendJSON(files, "fistFoot/fistFootConst.json")
	if err != nil {
		return nil, err
	}
	data := asMap(asMap(constRaw)["data"])
	content := func(key string) any {
		return asMap(data[key])["content"]
	}
	liangRaw, err := backendJSON(files, "skill/liangongParamsConf.json")
	if err != nil {
		return nil, err
	}
	liang := asMap(asMap(liangRaw)["通用参数"])
	liangContent := func(id string) any {
		return asMap(liang[id])["content"]
	}
	return map[string]any{
		"unlockLevel":        intOf(content("unlockLevel")),
		"unlockFlag":         strOf(content("unlockFlag")),
		"skillPageUL":        intOf(content("skillpageUL")),
		"characterFrequency": intOf(content("characterfrequency")),
		"baseXinShenMax":     intOf(liangContent("17")),
		"recoverInterval":    intOf(liangContent("24")),
		"recoverValue":       intOf(liangContent("25")),
	}, nil
}

func genFistBranches(files map[string][]byte, loader *luaLoader) (any, error) {
	rootValue, err := loader.parse("res/script/fistFoot/branchLevel.lua")
	if err != nil {
		return nil, err
	}
	rows := asMap(asMap(rootValue)["1"])
	groups := map[string][]map[string]any{}
	for _, raw := range rows {
		row := asMap(raw)
		branch := strOf(row["type"])
		groups[branch] = append(groups[branch], row)
	}
	out := make(map[string]any, len(groups))
	for branch, list := range groups {
		sort.Slice(list, func(i, j int) bool { return intOf(list[i]["level"]) < intOf(list[j]["level"]) })
		exps := make([]any, 0, len(list))
		for _, row := range list {
			exps = append(exps, intOf(row["exp"]))
		}
		out[branch] = exps
	}
	return out, nil
}

func genFistTasks(files map[string][]byte, loader *luaLoader) (any, error) {
	rootValue, err := loader.parse("res/script/fistFoot/tasks.lua")
	if err != nil {
		return nil, err
	}
	rows := asMap(asMap(rootValue)["1"])
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]any, 0, len(keys))
	for _, key := range keys {
		row := asMap(rows[key])
		con := asList(row["conblevel"])
		conBranch := ""
		conLevel := int64(0)
		if len(con) > 0 {
			conBranch = strOf(con[0])
		}
		if len(con) > 1 {
			conLevel = intOf(con[1])
		}
		cd := asList(row["cd"])
		cdType := int64(0)
		cdSeconds := int64(0)
		if len(cd) > 0 {
			cdType = intOf(cd[0])
		}
		if len(cd) > 3 {
			cdSeconds = intOf(cd[3])
		}
		awards := make([]any, 0)
		for _, rawAward := range asList(row["awards"]) {
			aw := asList(rawAward)
			if len(aw) < 2 {
				continue
			}
			kind := intOf(aw[0])
			entry := map[string]any{"type": kind}
			switch kind {
			case 1, 3:
				if len(aw) >= 3 {
					if kind == 1 {
						entry["branch"] = strOf(aw[1])
					} else {
						entry["item"] = strOf(aw[1])
					}
					entry["amount"] = intOf(aw[2])
				}
			case 2:
				entry["amount"] = intOf(aw[1])
			case 4:
				if len(aw) >= 3 {
					entry["key"] = strOf(aw[1])
					entry["amount"] = intOf(aw[2])
				}
			default:
				return nil, fmt.Errorf("task %s: unsupported award type %d", key, kind)
			}
			awards = append(awards, entry)
		}
		out = append(out, map[string]any{
			"id": strOf(row["taskid"]), "type": intOf(row["type"]), "hours": intOf(row["time"]),
			"sign": strOf(row["sign"]), "conBranch": conBranch, "conLevel": conLevel,
			"cdType": cdType, "cdSeconds": cdSeconds, "awards": awards,
		})
	}
	return out, nil
}

func genFistTechniques(files map[string][]byte, loader *luaLoader) (any, error) {
	rootValue, err := loader.parse("res/script/fistFoot/techniqueLevel.lua")
	if err != nil {
		return nil, err
	}
	rows := asMap(asMap(rootValue)["1"])
	groups := map[string][]map[string]any{}
	for _, raw := range rows {
		row := asMap(raw)
		skill := strOf(row["skillid"])
		groups[skill] = append(groups[skill], row)
	}
	out := make(map[string]any, len(groups))
	for skill, list := range groups {
		sort.Slice(list, func(i, j int) bool { return intOf(list[i]["skilllv"]) < intOf(list[j]["skilllv"]) })
		first := list[0]
		costs := make([]any, 0, len(list))
		for _, row := range list {
			costs = append(costs, intOf(row["skillcon"]))
		}
		out[skill] = map[string]any{
			"type": strOf(first["type"]), "pool": strOf(first["papool"]),
			"resource": intOf(first["resource"]), "costs": costs,
		}
	}
	return out, nil
}

func genFistCharacters(files map[string][]byte, loader *luaLoader) (any, error) {
	charValue, err := loader.parse("res/script/fistFoot/character.lua")
	if err != nil {
		return nil, err
	}
	poolValue, err := loader.parse("res/script/fistFoot/characterPool.lua")
	if err != nil {
		return nil, err
	}
	idSet := map[string]struct{}{}
	for _, raw := range asMap(asMap(charValue)["1"]) {
		row := asMap(raw)
		idSet[strOf(row["peculiarityid"])] = struct{}{}
	}
	ids := make([]string, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	idsAny := make([]any, 0, len(ids))
	for _, id := range ids {
		idsAny = append(idsAny, id)
	}
	groups := map[string][]map[string]any{}
	for _, raw := range asMap(asMap(poolValue)["1"]) {
		row := asMap(raw)
		pool := strOf(row["papool"])
		groups[pool] = append(groups[pool], row)
	}
	pools := make(map[string]any, len(groups))
	for pool, list := range groups {
		sort.SliceStable(list, func(i, j int) bool {
			wi, wj := intOf(list[i]["weight"]), intOf(list[j]["weight"])
			if wi != wj {
				return wi > wj
			}
			return strOf(list[i]["peculiarityid"]) < strOf(list[j]["peculiarityid"])
		})
		entries := make([]any, 0, len(list))
		for _, row := range list {
			entries = append(entries, map[string]any{
				"id": strOf(row["peculiarityid"]), "weight": intOf(row["weight"]),
			})
		}
		pools[pool] = entries
	}
	return map[string]any{"ids": idsAny, "pools": pools}, nil
}

func genFistProgression(files map[string][]byte, loader *luaLoader) (any, error) {
	resetValue, err := loader.parse("res/script/fistFoot/techniqueReset.lua")
	if err != nil {
		return nil, err
	}
	resetRows := asList(asMap(resetValue)["1"])
	sort.Slice(resetRows, func(i, j int) bool {
		return intOf(asMap(resetRows[i])["recall"]) < intOf(asMap(resetRows[j])["recall"])
	})
	resets := make([]any, 0, len(resetRows))
	for _, raw := range resetRows {
		row := asMap(raw)
		resets = append(resets, map[string]any{
			"recall": intOf(row["recall"]), "type": intOf(row["type"]), "count": intOf(row["count"]),
		})
	}
	mindValue, err := loader.parse("res/script/skill/maxMindUpgrade.lua")
	if err != nil {
		return nil, err
	}
	mindRows := asMap(asMap(mindValue)["心神上限升级"])
	keys := make([]string, 0, len(mindRows))
	for key := range mindRows {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return intOf(keys[i]) < intOf(keys[j]) })
	mind := make([]any, 0, len(keys))
	for _, key := range keys {
		row := asMap(mindRows[key])
		mind = append(mind, map[string]any{
			"stage": intOf(row["stage"]), "maxMind": intOf(row["maxMind"]),
			"deplete": intOf(row["deplete"]), "level": intOf(row["level"]),
		})
	}
	return map[string]any{"resets": resets, "mindUpgrades": mind}, nil
}
