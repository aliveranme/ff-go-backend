package social

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeFamilies(raw []byte) (map[string]string, error) {
	typed, err := contentmeta.DecodeTableSocialFamilies(raw)
	if err != nil {
		return nil, fmt.Errorf("social: decoding embedded families.json: %w", err)
	}
	out := map[string]string{}
	if err := eachTaggedField(reflect.ValueOf(typed.Families), func(name string, field reflect.Value) error {
		out[name] = field.String()
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeTitles(raw []byte) ([]Title, error) {
	typed, err := contentmeta.DecodeTableSocialTitles(raw)
	if err != nil {
		return nil, fmt.Errorf("social: decoding embedded titles.json: %w", err)
	}
	out := make([]Title, 0, len(typed.Titles))
	for _, row := range typed.Titles {
		shengwang, err := socialInt(row.Shengwang)
		if err != nil {
			return nil, fmt.Errorf("social: title %s shengwang: %w", row.Title, err)
		}
		out = append(out, Title{Title: row.Title, Family: row.Family, Shengwang: shengwang})
	}
	return out, nil
}

func decodeGiftIDs(raw []byte) ([]string, error) {
	typed, err := contentmeta.DecodeTableSocialGifts(raw)
	if err != nil {
		return nil, fmt.Errorf("social: decoding embedded gifts.json: %w", err)
	}
	return typed.Gifts, nil
}

func decodeLevels(raw []byte) ([]SectLevel, error) {
	typed, err := contentmeta.DecodeTableSocialSectLevels(raw)
	if err != nil {
		return nil, fmt.Errorf("social: decoding embedded sect_levels.json: %w", err)
	}
	out := make([]SectLevel, 0, len(typed.Levels))
	for _, row := range typed.Levels {
		level, err := socialInt(row.Level)
		if err != nil {
			return nil, fmt.Errorf("social: level: %w", err)
		}
		prosperity, err := socialInt(row.Prosperity)
		if err != nil {
			return nil, fmt.Errorf("social: level %d prosperity: %w", level, err)
		}
		out = append(out, SectLevel{Level: level, Prosperity: prosperity})
	}
	return out, nil
}

func decodeBuildings(raw []byte) ([]*Building, error) {
	typed, err := contentmeta.DecodeTableSocialSectBuildings(raw)
	if err != nil {
		return nil, fmt.Errorf("social: decoding embedded sect_buildings.json: %w", err)
	}
	out := make([]*Building, 0, len(typed.Buildings))
	for _, row := range typed.Buildings {
		levels := make([]BuildLevel, 0, len(row.Levels))
		for _, levelRow := range row.Levels {
			level, err := socialInt(levelRow.Level)
			if err != nil {
				return nil, fmt.Errorf("social: building %s level: %w", row.Id, err)
			}
			maxExp, err := socialInt(levelRow.MaxExp)
			if err != nil {
				return nil, fmt.Errorf("social: building %s level %d maxExp: %w", row.Id, level, err)
			}
			cescalation, err := socialInt(levelRow.Cescalation)
			if err != nil {
				return nil, fmt.Errorf("social: building %s level %d cescalation: %w", row.Id, level, err)
			}
			sgbpoint, err := socialInt(levelRow.Sgbpoint)
			if err != nil {
				return nil, fmt.Errorf("social: building %s level %d sgbpoint: %w", row.Id, level, err)
			}
			levels = append(levels, BuildLevel{
				Level: level, MaxExp: maxExp, Cescalation: cescalation, Sgbpoint: sgbpoint,
				DonateIDs: levelRow.DonateIds, EffectIDs: levelRow.EffectIds,
			})
		}
		out = append(out, &Building{ID: row.Id, Name: row.Name, Levels: levels})
	}
	return out, nil
}

func decodeDonations(raw []byte) ([]*Donation, error) {
	typed, err := contentmeta.DecodeTableSocialSectDonations(raw)
	if err != nil {
		return nil, fmt.Errorf("social: decoding embedded sect_donations.json: %w", err)
	}
	out := make([]*Donation, 0, len(typed.Donations))
	for _, row := range typed.Donations {
		upResources, err := socialInt(row.UpResources)
		if err != nil {
			return nil, fmt.Errorf("social: donation %s upResources: %w", row.Id, err)
		}
		renown, err := socialInt(row.Renown)
		if err != nil {
			return nil, fmt.Errorf("social: donation %s renown: %w", row.Id, err)
		}
		donate, err := socialInt(row.Donate)
		if err != nil {
			return nil, fmt.Errorf("social: donation %s donate: %w", row.Id, err)
		}
		conditions, err := currencyAmounts(row.Conditions)
		if err != nil {
			return nil, fmt.Errorf("social: donation %s conditions: %w", row.Id, err)
		}
		out = append(out, &Donation{
			ID: row.Id, Conditions: conditions, UpResources: upResources,
			Renown: renown, Donate: donate, TitleText: row.TitleText, DonateText: row.DonateText,
		})
	}
	return out, nil
}

func decodeEffects(raw []byte) (map[string]int64, error) {
	typed, err := contentmeta.DecodeTableSocialSectEffects(raw)
	if err != nil {
		return nil, fmt.Errorf("social: decoding embedded sect_effects.json: %w", err)
	}
	out := map[string]int64{}
	if err := eachTaggedField(reflect.ValueOf(typed.Effects), func(key string, field reflect.Value) error {
		value, err := socialInt(field.Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("social: effect %s: %w", key, err)
		}
		out[key] = value
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeTasks(raw []byte) ([]*Task, error) {
	typed, err := contentmeta.DecodeTableSocialSectTasks(raw)
	if err != nil {
		return nil, fmt.Errorf("social: decoding embedded sect_tasks.json: %w", err)
	}
	out := make([]*Task, 0, len(typed.Tasks))
	for _, row := range typed.Tasks {
		taskType, err := socialInt(row.Type)
		if err != nil {
			return nil, fmt.Errorf("social: task %s type: %w", row.Id, err)
		}
		hours, err := socialInt(row.Hours)
		if err != nil {
			return nil, fmt.Errorf("social: task %s hours: %w", row.Id, err)
		}
		awards, err := currencyAmounts(row.Awards)
		if err != nil {
			return nil, fmt.Errorf("social: task %s awards: %w", row.Id, err)
		}
		unlock, err := currencyAmounts(row.Unlock)
		if err != nil {
			return nil, fmt.Errorf("social: task %s unlock: %w", row.Id, err)
		}
		out = append(out, &Task{
			ID: row.Id, Type: taskType, Name: row.Name, Hours: hours,
			Awards: awards, Sign: row.Sign, Unlock: unlock,
		})
	}
	return out, nil
}

func decodeNPCs(raw []byte) ([]NPC, error) {
	typed, err := contentmeta.DecodeTableSocialNpcs(raw)
	if err != nil {
		return nil, fmt.Errorf("social: decoding embedded npcs.json: %w", err)
	}
	out := make([]NPC, 0, len(typed.Npcs))
	for _, row := range typed.Npcs {
		lv, err := socialInt(row.Lv)
		if err != nil {
			return nil, fmt.Errorf("social: npc %s lv: %w", row.Id, err)
		}
		looks, _ := socialInt(row.Looks)
		age, _ := socialInt(row.Age)
		out = append(out, NPC{ID: row.Id, Name: row.Name, Sex: row.Sex, Lv: lv, Looks: looks, Age: age})
	}
	return out, nil
}

func currencyAmounts(pairs []contentmeta.Tuple2[string, json.Number]) ([]currencyAmount, error) {
	out := make([]currencyAmount, 0, len(pairs))
	for i, pair := range pairs {
		amount, err := socialInt(pair.Second)
		if err != nil {
			return nil, fmt.Errorf("pair %d: %w", i, err)
		}
		out = append(out, currencyAmount{Currency: pair.First, Amount: amount})
	}
	return out, nil
}

func eachTaggedField(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("social: generated map value is %s, want struct", value.Kind())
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

func socialInt(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}
