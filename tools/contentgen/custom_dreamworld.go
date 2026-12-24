package main

import (
	"fmt"
	"sort"
)

func init() {
	customGenerators["dreamworld/assets/floor_exp.json"] = genDreamFloorExp
}

func genDreamFloorExp(files map[string][]byte, loader *luaLoader) (any, error) {
	dream, err := floorExpList(loader, "res/script/dreamworld/dreamfloorexp.lua", false)
	if err != nil {
		return nil, err
	}
	fond, err := floorExpList(loader, "res/script/nanke/dreamworld/dreamfloorexp.lua", true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"dream": dream, "fond": fond}, nil
}

func floorExpList(loader *luaLoader, source string, withType bool) ([]any, error) {
	value, err := loader.parse(source)
	if err != nil {
		return nil, err
	}
	rows := asMap(asMap(value)["Sheet1"])
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return lessNatural(keys[i], keys[j]) })
	out := make([]any, 0, len(keys))
	for _, key := range keys {
		row := asMap(rows[key])
		entry := map[string]any{
			"floor": intOf(row["drfloor"]),
			"exp":   intOf(row["floorexp"]),
		}
		if withType {
			entry["type"] = intOf(row["type"])
		}
		out = append(out, entry)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s produced no floor rows", source)
	}
	return out, nil
}
