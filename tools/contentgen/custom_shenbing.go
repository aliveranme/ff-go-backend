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
