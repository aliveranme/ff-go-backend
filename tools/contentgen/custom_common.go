package main

import "fmt"

var commonLuckRewardOrder = []int64{51, 1, 597, 598, 609, 610, 611, 649, 650, 651}

func init() {
	customGenerators["common/assets/luck.json"] = genCommonLuck
	customGenerators["common/assets/fuben.json"] = genCommonFuben
}

func genCommonLuck(files map[string][]byte, loader *luaLoader) (any, error) {
	data, err := genLuck(files, loader)
	if err != nil {
		return nil, err
	}
	table, ok := data.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected luck generator result %T", data)
	}
	rewards, ok := table["rewards"].([]any)
	if !ok {
		return nil, fmt.Errorf("unexpected luck rewards %T", table["rewards"])
	}
	byRID := make(map[int64]any, len(rewards))
	for _, raw := range rewards {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		byRID[intOf(row["rid"])] = row
	}
	filtered := make([]any, 0, len(commonLuckRewardOrder))
	for _, rid := range commonLuckRewardOrder {
		row, ok := byRID[rid]
		if !ok {
			return nil, fmt.Errorf("common luck reward %d not in official pool", rid)
		}
		filtered = append(filtered, row)
	}
	return map[string]any{
		"configs":   table["configs"],
		"rewards":   filtered,
		"discounts": table["discounts"],
	}, nil
}

func genCommonFuben(files map[string][]byte, _ *luaLoader) (any, error) {
	rows, err := parseTblFubenRows(files)
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for id := 311; id <= 318; id++ {
		wanted[fmt.Sprintf("fb%d", id)] = true
	}
	dungeons := map[string]any{}
	for _, row := range rows {
		fbID := row["fbId"]
		if !wanted[fbID] {
			continue
		}
		dungeons[fbID] = map[string]any{
			"status": intOf(row["state"]),
			"name":   row["name"],
			"title":  row["title"],
		}
	}
	if len(dungeons) != len(wanted) {
		return nil, fmt.Errorf("tbl_fuben seed has %d/8 home dungeon rows (fb311..fb318)", len(dungeons))
	}
	return map[string]any{"dungeons": dungeons}, nil
}
