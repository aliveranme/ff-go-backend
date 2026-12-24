package main

import (
	"embed"
	"encoding/json"
	"fmt"
)

//go:embed captures/*.json
var captureFS embed.FS

func decodeCapture(name string) (any, error) {
	raw, err := captureFS.ReadFile("captures/" + name)
	if err != nil {
		return nil, fmt.Errorf("reading capture %s: %w", name, err)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decoding capture %s: %w", name, err)
	}
	return value, nil
}

func captureEndpointPayload(captureName, endpoint string) (map[string]any, error) {
	root, err := decodeCapture(captureName)
	if err != nil {
		return nil, err
	}
	table, ok := root.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("capture %s root is %T, want object", captureName, root)
	}
	endpoints, ok := table["endpoints"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("capture %s missing endpoints object", captureName)
	}
	entry, ok := endpoints[endpoint].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("capture %s missing endpoint %s", captureName, endpoint)
	}
	payload, ok := entry["payload"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("capture %s endpoint %s missing payload", captureName, endpoint)
	}
	return payload, nil
}

func genFestivalActivitiesCapture(_ map[string][]byte, _ *luaLoader) (any, error) {
	payload, err := captureEndpointPayload("activity.json", "/api/v5/get_spring_festival_list")
	if err != nil {
		return nil, err
	}
	rows, ok := payload["data"].([]any)
	if !ok {
		return nil, fmt.Errorf("activity capture payload.data is %T, want array", payload["data"])
	}
	out := make([]any, 0, len(rows))
	for i, rawRow := range rows {
		row, ok := rawRow.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("activity capture row %d is %T, want object", i, rawRow)
		}
		cleaned := make(map[string]any, len(row))
		for key, value := range row {
			switch key {
			case "remain_time", "time", "detail_time":
				continue
			default:
				cleaned[key] = value
			}
		}
		out = append(out, cleaned)
	}
	return out, nil
}

func genShopStoreCapture(_ map[string][]byte, _ *luaLoader) (any, error) {
	return decodeCapture("store.json")
}

func genShopLimitPackageCapture(_ map[string][]byte, _ *luaLoader) (any, error) {
	return decodeCapture("limit_package.json")
}

func genShopPrivilegeCapture(_ map[string][]byte, _ *luaLoader) (any, error) {
	return decodeCapture("privilege.json")
}
