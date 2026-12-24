package main

import (
	"sort"
	"strconv"
	"strings"
)

func init() {
	customGenerators["shenbing/assets/break_items.json"] = genShenbingBreakItems
	customGenerators["shenbing/assets/appearance.json"] = genShenbingAppearance
	customGenerators["shenbing/assets/specials.json"] = genShenbingSpecials
	customGenerators["shenbing/assets/mask_words.json"] = genShenbingMaskWords
	customGenerators["shenbing/assets/furnace.json"] = genShenbingFurnace
	customGenerators["shenbing/assets/weapon_desc.json"] = genShenbingWeaponDesc
	customGenerators["shenbing/assets/cuilian.json"] = genShenbingCuilian
	customGenerators["shenbing/assets/zhao_types.json"] = genShenbingZhaoTypes
}

func genShenbingBreakItems(files map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/skill/breakThroughItems.lua")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for key, raw := range asMap(asMap(value)["Items"]) {
		row := asMap(raw)
		out[key] = strOf(row["name"])
	}
	return out, nil
}

func genShenbingAppearance(files map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/others/godweapon/weaponAppearanceDesc.lua")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, raw := range asMap(value) {
		row := asMap(raw)
		texts := make([]any, 0, 7)
		for i := 1; i <= 7; i++ {
			texts = append(texts, strOf(row["weapontype"+strconv.Itoa(i)]))
		}
		out[strOf(row["weaponid"])] = texts
	}
	return out, nil
}

func genShenbingSpecials(files map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/others/godweapon/weaponSpecials.lua")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, raw := range asMap(value) {
		row := asMap(raw)
		out[strOf(row["specialid"])] = strOf(row["specialtext"])
	}
	return out, nil
}

func normMaskWord(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

func genShenbingMaskWords(files map[string][]byte, loader *luaLoader) (any, error) {
	officialValue, err := loader.parse("res/script/others/officalMaskWords.lua")
	if err != nil {
		return nil, err
	}
	officialSheet := asMap(asMap(officialValue)["Sheet1"])
	tabKeys := make([]string, 0, len(officialSheet))
	for key := range officialSheet {
		tabKeys = append(tabKeys, key)
	}
	sort.Slice(tabKeys, func(i, j int) bool { return intOf(tabKeys[i]) < intOf(tabKeys[j]) })
	out := make([]any, 0)
	seen := map[string]struct{}{}
	appendWord := func(word string) {
		word = normMaskWord(word)
		if word == "" {
			return
		}
		if _, exists := seen[word]; exists {
			return
		}
		seen[word] = struct{}{}
		out = append(out, word)
	}
	for _, tab := range tabKeys {
		rows := asMap(officialSheet[tab])
		keys := make([]string, 0, len(rows))
		for key := range rows {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			appendWord(strOf(asMap(rows[key])["word"]))
		}
	}
	gameValue, err := loader.parse("res/script/others/gameMaskWords.lua")
	if err != nil {
		return nil, err
	}
	gameRows := asMap(asMap(gameValue)["Sheet1"])
	keys := make([]string, 0, len(gameRows))
	for key := range gameRows {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		appendWord(strOf(asMap(gameRows[key])["word"]))
	}
	return out, nil
}

func parseWeaponDescBounds(text string) map[string]any {
	parts := strings.Split(text, ";")
	down := int64(0)
	if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
		if v, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64); err == nil {
			down = int64(v)
		}
	}
	up := int64(100000)
	if len(parts) > 1 && strings.TrimSpace(parts[1]) != "" {
		if v, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil {
			up = int64(v)
		}
	}
	return map[string]any{"down": down, "up": up}
}

func genShenbingWeaponDesc(files map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/others/godweapon/weaponDesc.lua")
	if err != nil {
		return nil, err
	}
	rows := asMap(value)
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	byType := map[string][]map[string]any{}
	for _, key := range keys {
		row := asMap(rows[key])
		weapon := strOf(row["weapontype2"])
		byType[weapon] = append(byType[weapon], row)
	}
	out := map[string]any{}
	for weapon, list := range byType {
		rendu := make([]any, 0, len(list))
		weight := make([]any, 0, len(list))
		yindu := make([]any, 0, len(list))
		for _, row := range list {
			entry := parseWeaponDescBounds(strOf(row["Tenacity1"]))
			entry["dsc"] = strOf(row["Tenacity1dsc"])
			rendu = append(rendu, entry)
			weightEntry := parseWeaponDescBounds(strOf(row["weight1"]))
			weightEntry["dsc"] = strOf(row["weight1dsc"])
			weight = append(weight, weightEntry)
			yinduEntry := parseWeaponDescBounds(strOf(row["hard1"]))
			yinduEntry["dsc"] = strOf(row["hard1dsc"])
			yindu = append(yindu, yinduEntry)
		}
		out[weapon] = map[string]any{"rendu": rendu, "weight": weight, "yindu": yindu}
	}
	return out, nil
}

func genShenbingFurnace(files map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/others/godweapon/itemOfFurnaceInfo.lua")
	if err != nil {
		return nil, err
	}
	rows := asMap(value)
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	base := make([]any, 0, 4)
	descByWeapon := map[string]any{}
	seenWeapon := map[string]bool{}
	baseIDs := map[string]bool{"jingtie1": true, "jingtie5": true, "jingtie9": true, "jingtie13": true}
	for _, key := range keys {
		row := asMap(rows[key])
		if baseIDs[strOf(row["forgingid"])] {
			base = append(base, map[string]any{
				"characteristics": intOf(row["Forgingcharacteristics"]),
				"color":           strOf(row["Forgingcolor"]),
				"damage":          intOf(row["Forgingdamage"]),
				"desc":            strOf(row["Forgingdsc"]),
				"hardness":        intOf(row["Forginghardness"]),
				"toughness":       intOf(row["Forgingtoughness"]),
				"weapon":          strOf(row["forgingweapon"]),
				"weight":          intOf(row["Forgingweight"]),
			})
		}
		weapon := strOf(row["forgingweapon"])
		if !seenWeapon[weapon] {
			seenWeapon[weapon] = true
			descByWeapon[weapon] = strOf(row["Forgingdsc"])
		}
	}
	return map[string]any{"base": base, "descByWeapon": descByWeapon}, nil
}

func genShenbingCuilian(files map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/map/mapItemAttr.lua")
	if err != nil {
		return nil, err
	}
	items := asMap(asMap(value)["Items"])
	ids := make([]string, 0)
	for key := range items {
		if strings.HasPrefix(key, "cuiliancailiao") {
			ids = append(ids, key)
		}
	}
	sort.Strings(ids)
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, id)
	}
	return out, nil
}

func genShenbingZhaoTypes(files map[string][]byte, loader *luaLoader) (any, error) {
	value, err := loader.parse("res/script/skill/activeZhao.lua")
	if err != nil {
		return nil, err
	}
	rows := asMap(asMap(value)["ActiveZhao"])
	out := make(map[string]any, len(rows))
	for key, raw := range rows {
		row := asMap(raw)
		out[key] = intOf(row["activeSkillType"])
	}
	return out, nil
}
