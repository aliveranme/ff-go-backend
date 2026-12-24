package fist

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeParams(raw []byte) (params, error) {
	typed, err := contentmeta.DecodeTableFistParams(raw)
	if err != nil {
		return params{}, fmt.Errorf("fist: decoding params.json: %w", err)
	}
	unlockLevel, err := fistInt(typed.UnlockLevel)
	if err != nil {
		return params{}, fmt.Errorf("fist: unlockLevel: %w", err)
	}
	skillPageUL, err := fistInt(typed.SkillPageUL)
	if err != nil {
		return params{}, fmt.Errorf("fist: skillPageUL: %w", err)
	}
	frequency, err := fistInt(typed.CharacterFrequency)
	if err != nil {
		return params{}, fmt.Errorf("fist: characterFrequency: %w", err)
	}
	baseMax, err := fistInt(typed.BaseXinShenMax)
	if err != nil {
		return params{}, fmt.Errorf("fist: baseXinShenMax: %w", err)
	}
	interval, err := fistInt(typed.RecoverInterval)
	if err != nil {
		return params{}, fmt.Errorf("fist: recoverInterval: %w", err)
	}
	recover, err := fistInt(typed.RecoverValue)
	if err != nil {
		return params{}, fmt.Errorf("fist: recoverValue: %w", err)
	}
	return params{
		UnlockLevel: unlockLevel, SkillPageUL: skillPageUL, CharacterFrequency: frequency,
		BaseXinShenMax: baseMax, RecoverInterval: interval, RecoverValue: recover,
	}, nil
}

func decodeBranches(raw []byte) (map[string][]int64, error) {
	typed, err := contentmeta.DecodeTableFistBranches(raw)
	if err != nil {
		return nil, fmt.Errorf("fist: decoding branches.json: %w", err)
	}
	out := map[string][]int64{}
	if err := eachFistField(reflect.ValueOf(typed), func(key string, field reflect.Value) error {
		values, err := fistIntSlice(field.Interface().([]json.Number))
		if err != nil {
			return fmt.Errorf("fist: branch %s: %w", key, err)
		}
		out[key] = values
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeTasks(raw []byte) ([]taskConfig, error) {
	typed, err := contentmeta.DecodeTableFistTasks(raw)
	if err != nil {
		return nil, fmt.Errorf("fist: decoding tasks.json: %w", err)
	}
	out := make([]taskConfig, 0, len(typed))
	for _, row := range typed {
		taskType, err := fistInt(row.Type)
		if err != nil {
			return nil, fmt.Errorf("fist: task %s type: %w", row.Id, err)
		}
		hours, err := fistInt(row.Hours)
		if err != nil {
			return nil, fmt.Errorf("fist: task %s hours: %w", row.Id, err)
		}
		conLevel, err := fistInt(row.ConLevel)
		if err != nil {
			return nil, fmt.Errorf("fist: task %s conLevel: %w", row.Id, err)
		}
		cdType, err := fistInt(row.CdType)
		if err != nil {
			return nil, fmt.Errorf("fist: task %s cdType: %w", row.Id, err)
		}
		cdSeconds, err := fistInt(row.CdSeconds)
		if err != nil {
			return nil, fmt.Errorf("fist: task %s cdSeconds: %w", row.Id, err)
		}
		awards := make([]award, 0, len(row.Awards))
		for _, awardRow := range row.Awards {
			awardType, err := fistInt(awardRow.Type)
			if err != nil {
				return nil, fmt.Errorf("fist: task %s award type: %w", row.Id, err)
			}
			amount, err := fistInt(awardRow.Amount)
			if err != nil {
				return nil, fmt.Errorf("fist: task %s award amount: %w", row.Id, err)
			}
			awards = append(awards, award{
				Type: int(awardType), Branch: awardRow.Branch, Item: awardRow.Item,
				Key: awardRow.Key, Amount: amount,
			})
		}
		out = append(out, taskConfig{
			ID: row.Id, Type: int(taskType), Hours: hours, Sign: row.Sign,
			ConBranch: row.ConBranch, ConLevel: conLevel, CDType: cdType,
			CDSeconds: cdSeconds, Awards: awards,
		})
	}
	return out, nil
}

func decodeTechniques(raw []byte) (map[string]techniqueConfig, error) {
	typed, err := contentmeta.DecodeTableFistTechniques(raw)
	if err != nil {
		return nil, fmt.Errorf("fist: decoding techniques.json: %w", err)
	}
	out := make(map[string]techniqueConfig, len(typed))
	for key, row := range typed {
		resource, err := fistInt(row.Resource)
		if err != nil {
			return nil, fmt.Errorf("fist: technique %s resource: %w", key, err)
		}
		costs, err := fistIntSlice(row.Costs)
		if err != nil {
			return nil, fmt.Errorf("fist: technique %s costs: %w", key, err)
		}
		out[key] = techniqueConfig{
			Type: row.Type, Pool: row.Pool, Resource: resource, Costs: costs,
		}
	}
	return out, nil
}

func decodeCharacters(raw []byte) (charactersSnapshot, error) {
	typed, err := contentmeta.DecodeTableFistCharacters(raw)
	if err != nil {
		return charactersSnapshot{}, fmt.Errorf("fist: decoding characters.json: %w", err)
	}
	pools := map[string][]poolEntry{}
	if err := eachFistField(reflect.ValueOf(typed.Pools), func(key string, field reflect.Value) error {
		entries := make([]poolEntry, 0, field.Len())
		for i := 0; i < field.Len(); i++ {
			row := field.Index(i)
			weight, err := fistInt(row.FieldByName("Weight").Interface().(json.Number))
			if err != nil {
				return fmt.Errorf("fist: pool %s weight: %w", key, err)
			}
			entries = append(entries, poolEntry{
				ID: row.FieldByName("Id").String(), Weight: weight,
			})
		}
		pools[key] = entries
		return nil
	}); err != nil {
		return charactersSnapshot{}, err
	}
	return charactersSnapshot{IDs: typed.Ids, Pools: pools}, nil
}

func decodeProgression(raw []byte) (progressionSnapshot, error) {
	typed, err := contentmeta.DecodeTableFistProgression(raw)
	if err != nil {
		return progressionSnapshot{}, fmt.Errorf("fist: decoding progression.json: %w", err)
	}
	resets := make([]resetRow, 0, len(typed.Resets))
	for _, row := range typed.Resets {
		recall, err := fistInt(row.Recall)
		if err != nil {
			return progressionSnapshot{}, fmt.Errorf("fist: reset recall: %w", err)
		}
		rowType, err := fistInt(row.Type)
		if err != nil {
			return progressionSnapshot{}, fmt.Errorf("fist: reset %d type: %w", recall, err)
		}
		count, err := fistInt(row.Count)
		if err != nil {
			return progressionSnapshot{}, fmt.Errorf("fist: reset %d count: %w", recall, err)
		}
		resets = append(resets, resetRow{Recall: recall, Type: rowType, Count: count})
	}
	mind := make([]mindRow, 0, len(typed.MindUpgrades))
	for _, row := range typed.MindUpgrades {
		stage, err := fistInt(row.Stage)
		if err != nil {
			return progressionSnapshot{}, fmt.Errorf("fist: mind stage: %w", err)
		}
		maxMind, err := fistInt(row.MaxMind)
		if err != nil {
			return progressionSnapshot{}, fmt.Errorf("fist: mind %d maxMind: %w", stage, err)
		}
		deplete, err := fistInt(row.Deplete)
		if err != nil {
			return progressionSnapshot{}, fmt.Errorf("fist: mind %d deplete: %w", stage, err)
		}
		level, err := fistInt(row.Level)
		if err != nil {
			return progressionSnapshot{}, fmt.Errorf("fist: mind %d level: %w", stage, err)
		}
		mind = append(mind, mindRow{Stage: stage, MaxMind: maxMind, Deplete: deplete, Level: level})
	}
	return progressionSnapshot{Resets: resets, MindUpgrades: mind}, nil
}

func eachFistField(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("fist: generated map value is %s, want struct", value.Kind())
	}
	valueType := value.Type()
	for i := 0; i < value.NumField(); i++ {
		key := strings.Split(valueType.Field(i).Tag.Get("json"), ",")[0]
		if key == "" || key == "-" {
			continue
		}
		if err := fn(key, value.Field(i)); err != nil {
			return err
		}
	}
	return nil
}

func fistIntSlice(numbers []json.Number) ([]int64, error) {
	out := make([]int64, 0, len(numbers))
	for i, number := range numbers {
		value, err := fistInt(number)
		if err != nil {
			return nil, fmt.Errorf("element %d: %w", i, err)
		}
		out = append(out, value)
	}
	return out, nil
}

func fistInt(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}
