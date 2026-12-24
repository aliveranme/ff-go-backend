package challengemap

import (
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

// decodeMapsTyped consumes the generated strong Go decoder and converts the
// json.Number / dynamic payload rows into domain mapDef structs, preserving the
// original raw payload bytes for audit endpoints.
func decodeMapsTyped(raw []byte) (map[string]*mapDef, error) {
	typed, err := contentmeta.DecodeTableChallengemapMaps(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding embedded maps: %w", err)
	}
	var rawRows map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawRows); err != nil {
		return nil, fmt.Errorf("decoding raw map payloads: %w", err)
	}
	out := make(map[string]*mapDef, len(typed))
	for id, row := range typed {
		rowType, err := typedInt64(row.Type)
		if err != nil {
			return nil, fmt.Errorf("map %s type: %w", id, err)
		}
		level, err := typedInt64(row.Level)
		if err != nil {
			return nil, fmt.Errorf("map %s level: %w", id, err)
		}
		strain, err := typedInt64(row.Strain)
		if err != nil {
			return nil, fmt.Errorf("map %s strain: %w", id, err)
		}
		activity, err := typedInt64(row.Activity)
		if err != nil {
			return nil, fmt.Errorf("map %s activity: %w", id, err)
		}
		daily, err := typedInt64(row.Daily)
		if err != nil {
			return nil, fmt.Errorf("map %s daily: %w", id, err)
		}
		section := make([]int64, 0, len(row.Section))
		for _, number := range row.Section {
			value, err := typedInt64(number)
			if err != nil {
				return nil, fmt.Errorf("map %s section: %w", id, err)
			}
			section = append(section, value)
		}
		rawRow := rawRows[id]
		expend := rawPayload(rawRow, "expend")
		sign := rawPayload(rawRow, "sign")
		notCleaning := rawPayload(rawRow, "notcleaningtime")
		resources := make([][]any, 0, len(row.Rsesources))
		for _, pair := range row.Rsesources {
			resources = append(resources, []any{pair.First, pair.Second})
		}
		out[id] = &mapDef{
			ID:             row.Id,
			Name:           row.Name,
			Type:           rowType,
			Level:          level,
			Strain:         strain,
			Section:        section,
			Expend:         expend,
			AwardID:        row.AwardId,
			CleanID:        row.CleanId,
			RseResources:   resources,
			Sign:           sign,
			StartTime:      row.StartTime,
			EndTime:        row.EndTime,
			Activity:       activity,
			Daily:          daily,
			NotCleaningRaw: notCleaning,
		}
	}
	return out, nil
}

func typedInt64(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

// rawPayload preserves the exact on-disk field bytes: absent stays nil while an
// explicit null stays [4]byte("null").
func rawPayload(row map[string]json.RawMessage, key string) json.RawMessage {
	raw, ok := row[key]
	if !ok {
		return nil
	}
	return raw
}
