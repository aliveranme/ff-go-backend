package main

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func init() {
	customGenerators["zhenpinge/assets/config.json"] = genZhenpingeConfig
}

func genZhenpingeConfig(files map[string][]byte, _ *luaLoader) (any, error) {
	configRows, err := orderedBackendRows(files, "activity/jianghuzhenpinge.json")
	if err != nil {
		return nil, err
	}
	if len(configRows) == 0 {
		return nil, fmt.Errorf("jianghuzhenpinge.json has no rows")
	}
	buttons, err := orderedBackendRows(files, "activity/jianghuzhenpingeCJ.json")
	if err != nil {
		return nil, err
	}
	prizes, err := orderedBackendRows(files, "activity/jianghuzhenpingeJC.json")
	if err != nil {
		return nil, err
	}
	exchanges, err := orderedBackendRows(files, "activity/jianghuzhenpingeDH.json")
	if err != nil {
		return nil, err
	}
	windows, err := orderedBackendRows(files, "activity/jianghuzhenpingeDHPZ.json")
	if err != nil {
		return nil, err
	}
	outWindows := make([]any, 0, len(windows))
	for _, window := range windows {
		converted := make(map[string]any, len(window))
		for key, value := range window {
			if key == "product_list" {
				key = "productList"
			}
			converted[key] = value
		}
		outWindows = append(outWindows, converted)
	}
	return map[string]any{
		"config":    configRows[0],
		"buttons":   mapsToAny(buttons),
		"prizes":    mapsToAny(prizes),
		"exchanges": mapsToAny(exchanges),
		"windows":   outWindows,
	}, nil
}

// orderedBackendRows reads a backend JSON file and returns its Sheet1 rows in
// the exact object-key order written by the official export (Go maps would
// lose that order, which matters for weighted prize/pool lists).
func orderedBackendRows(files map[string][]byte, rel string) ([]map[string]any, error) {
	raw, ok := files["backend/"+rel]
	if !ok {
		return nil, fmt.Errorf("missing official backend source %q", rel)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", rel, err)
	}
	sheetRaw, ok := envelope["Sheet1"]
	if !ok {
		return nil, fmt.Errorf("%s has no Sheet1 table", rel)
	}
	decoder := json.NewDecoder(bytes.NewReader(sheetRaw))
	token, err := decoder.Token()
	if err != nil {
		return nil, fmt.Errorf("reading %s Sheet1: %w", rel, err)
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("%s Sheet1 is not an object", rel)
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

func mapsToAny(rows []map[string]any) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, row)
	}
	return out
}
