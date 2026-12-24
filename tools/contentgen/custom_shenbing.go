package main

import "strconv"

func init() {
	customGenerators["shenbing/assets/break_items.json"] = genShenbingBreakItems
	customGenerators["shenbing/assets/appearance.json"] = genShenbingAppearance
	customGenerators["shenbing/assets/specials.json"] = genShenbingSpecials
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
