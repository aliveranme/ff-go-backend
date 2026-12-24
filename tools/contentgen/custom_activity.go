package main

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func init() {
	customGenerators["activity/assets/nian.json"] = func(files map[string][]byte, _ *luaLoader) (any, error) {
		return genAvatarActivity(files, "NienConfigure", "NienCornucopiagift", "NienJackpot", nil)
	}
	customGenerators["activity/assets/toast.json"] = func(files map[string][]byte, _ *luaLoader) (any, error) {
		return genAvatarActivity(files, "toastqianConfigure", "toastqianCornucopiagift", "toastqianJackpot", []string{"活动配置", "奖励配置"})
	}
}

func genAvatarActivity(files map[string][]byte, configure, giftFile, jackpot string, nested []string) (any, error) {
	tierRows, err := orderedBackendRowsNamed(files, "activity/"+configure+".json", nestedTable(nested, 0))
	if err != nil {
		return nil, err
	}
	giftRows, err := orderedBackendRowsNamed(files, "activity/"+giftFile+".json", nestedTable(nested, 1))
	if err != nil {
		return nil, err
	}
	jackpotRows, err := orderedBackendRowsNamed(files, "activity/"+jackpot+".json", "Sheet1")
	if err != nil {
		return nil, err
	}
	tiers := make([]any, 0, len(tierRows))
	for _, row := range tierRows {
		tiers = append(tiers, map[string]any{
			"rid":         intOf(row["rid"]),
			"rtype":       intOf(row["rtype"]),
			"award_limit": intOf(row["award_limit"]),
			"gift_ids":    row["giftId"],
			"level":       intOf(row["level"]),
		})
	}
	gifts := make(map[string]any, len(giftRows))
	for _, row := range giftRows {
		id := strOf(row["giftId"])
		items := make([]any, 0)
		for _, pairValue := range asList(row["gift"]) {
			pair := asList(pairValue)
			if len(pair) < 2 {
				continue
			}
			items = append(items, map[string]any{"id": strOf(pair[0]), "num": intOf(pair[1])})
		}
		gifts[id] = items
	}
	jackpotList := make([]any, 0, len(jackpotRows))
	for _, row := range jackpotRows {
		jackpotList = append(jackpotList, map[string]any{
			"id":      intOf(row["id"]),
			"goodsId": strOf(row["goodsId"]),
			"number":  intOf(row["number"]),
			"prob":    row["prob"],
		})
	}
	return map[string]any{"tiers": tiers, "gifts": gifts, "jackpot": jackpotList}, nil
}

func nestedTable(path []string, index int) string {
	if len(path) > index {
		return path[index]
	}
	return "Sheet1"
}

// orderedBackendRowsNamed is orderedBackendRows with a configurable outer table
// key (the toastqian files wrap rows under Chinese category labels).
func orderedBackendRowsNamed(files map[string][]byte, rel, table string) ([]map[string]any, error) {
	raw, ok := files["backend/"+rel]
	if !ok {
		return nil, fmt.Errorf("missing official backend source %q", rel)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", rel, err)
	}
	tableRaw, ok := envelope[table]
	if !ok {
		return nil, fmt.Errorf("%s has no %q table", rel, table)
	}
	decoder := json.NewDecoder(bytes.NewReader(tableRaw))
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("%s %s is not an object", rel, table)
	}
	rows := make([]map[string]any, 0)
	for decoder.More() {
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		var row map[string]any
		if err := decoder.Decode(&row); err != nil {
			return nil, fmt.Errorf("decoding %s row: %w", rel, err)
		}
		rows = append(rows, row)
	}
	return rows, nil
}
