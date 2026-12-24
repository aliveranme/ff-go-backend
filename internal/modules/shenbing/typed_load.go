package shenbing

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeTakeoff(raw []byte) ([]Takeoff, error) {
	typed, err := contentmeta.DecodeTableShenbingTakeoff(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/takeoff.json: %w", err)
	}
	out := make([]Takeoff, 0, len(typed))
	for _, row := range typed {
		out = append(out, Takeoff{
			ID: row.Id, Type: row.Type, DesID: row.Desid, Take: row.Take, Wear: row.Wear,
		})
	}
	return out, nil
}

func decodeFurnace(raw []byte) (furnaceContent, error) {
	typed, err := contentmeta.DecodeTableShenbingFurnace(raw)
	if err != nil {
		return furnaceContent{}, fmt.Errorf("shenbing: decoding assets/furnace.json: %w", err)
	}
	base := make([]FurnaceBase, 0, len(typed.Base))
	for i, row := range typed.Base {
		damage, err := shenbingInt(row.Damage)
		if err != nil {
			return furnaceContent{}, fmt.Errorf("shenbing: decoding assets/furnace.json: base %d damage: %w", i, err)
		}
		hardness, err := shenbingInt(row.Hardness)
		if err != nil {
			return furnaceContent{}, fmt.Errorf("shenbing: decoding assets/furnace.json: base %d hardness: %w", i, err)
		}
		toughness, err := shenbingInt(row.Toughness)
		if err != nil {
			return furnaceContent{}, fmt.Errorf("shenbing: decoding assets/furnace.json: base %d toughness: %w", i, err)
		}
		weight, err := shenbingInt(row.Weight)
		if err != nil {
			return furnaceContent{}, fmt.Errorf("shenbing: decoding assets/furnace.json: base %d weight: %w", i, err)
		}
		characteristics, err := shenbingInt(row.Characteristics)
		if err != nil {
			return furnaceContent{}, fmt.Errorf("shenbing: decoding assets/furnace.json: base %d characteristics: %w", i, err)
		}
		base = append(base, FurnaceBase{
			Weapon: row.Weapon, Damage: damage, Hardness: hardness, Toughness: toughness,
			Weight: weight, Characteristics: characteristics, Desc: row.Desc, Color: row.Color,
		})
	}
	descByWeapon := make(map[string]string)
	if err := forTaggedFields(reflect.ValueOf(typed.DescByWeapon), func(key string, field reflect.Value) error {
		descByWeapon[key] = field.String()
		return nil
	}); err != nil {
		return furnaceContent{}, fmt.Errorf("shenbing: decoding assets/furnace.json: descByWeapon: %w", err)
	}
	return furnaceContent{Base: base, DescByWeapon: descByWeapon}, nil
}

func decodeAppearance(raw []byte) (map[string][]string, error) {
	typed, err := contentmeta.DecodeTableShenbingAppearance(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/appearance.json: %w", err)
	}
	return map[string][]string(typed), nil
}

func decodeSpecials(raw []byte) (map[string]string, error) {
	typed, err := contentmeta.DecodeTableShenbingSpecials(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/specials.json: %w", err)
	}
	return map[string]string(typed), nil
}

func decodeWeaponDesc(raw []byte) (map[string]DescSet, error) {
	typed, err := contentmeta.DecodeTableShenbingWeaponDesc(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/weapon_desc.json: %w", err)
	}
	out := make(map[string]DescSet)
	if err := forTaggedFields(reflect.ValueOf(typed), func(weaponType string, field reflect.Value) error {
		weight, err := decodeDescRanges(field.FieldByName("Weight"))
		if err != nil {
			return fmt.Errorf("shenbing: decoding assets/weapon_desc.json: %s weight: %w", weaponType, err)
		}
		yindu, err := decodeDescRanges(field.FieldByName("Yindu"))
		if err != nil {
			return fmt.Errorf("shenbing: decoding assets/weapon_desc.json: %s yindu: %w", weaponType, err)
		}
		rendu, err := decodeDescRanges(field.FieldByName("Rendu"))
		if err != nil {
			return fmt.Errorf("shenbing: decoding assets/weapon_desc.json: %s rendu: %w", weaponType, err)
		}
		out[weaponType] = DescSet{Weight: weight, Yindu: yindu, Rendu: rendu}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeDescRanges(value reflect.Value) ([]DescRange, error) {
	out := make([]DescRange, 0, value.Len())
	for i := range value.Len() {
		row := value.Index(i)
		down, err := shenbingInt(row.FieldByName("Down").Interface().(json.Number))
		if err != nil {
			return nil, fmt.Errorf("row %d down: %w", i, err)
		}
		up, err := shenbingInt(row.FieldByName("Up").Interface().(json.Number))
		if err != nil {
			return nil, fmt.Errorf("row %d up: %w", i, err)
		}
		out = append(out, DescRange{
			Down: down, Up: up, Desc: row.FieldByName("Dsc").String(),
		})
	}
	return out, nil
}

func decodeCuilian(raw []byte) ([]string, error) {
	typed, err := contentmeta.DecodeTableShenbingCuilian(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/cuilian.json: %w", err)
	}
	return []string(typed), nil
}

func decodeMaskWords(raw []byte) ([]string, error) {
	typed, err := contentmeta.DecodeTableShenbingMaskWords(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/mask_words.json: %w", err)
	}
	return []string(typed), nil
}

func decodeBreakItems(raw []byte) (map[string]string, error) {
	typed, err := contentmeta.DecodeTableShenbingBreakItems(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/break_items.json: %w", err)
	}
	out := make(map[string]string)
	if err := forTaggedFields(reflect.ValueOf(typed), func(key string, field reflect.Value) error {
		out[key] = field.String()
		return nil
	}); err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/break_items.json: %w", err)
	}
	return out, nil
}

func decodeSkillBreak(raw []byte) (map[string]SkillBreak, error) {
	typed, err := contentmeta.DecodeTableShenbingSkillBreak(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/skill_break.json: %w", err)
	}
	out := make(map[string]SkillBreak)
	if err := forTaggedFields(reflect.ValueOf(typed), func(key string, field reflect.Value) error {
		class, err := shenbingInt(field.FieldByName("Class").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("shenbing: decoding assets/skill_break.json: %s class: %w", key, err)
		}
		bLevel, err := shenbingInt(field.FieldByName("Blevel").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("shenbing: decoding assets/skill_break.json: %s blevel: %w", key, err)
		}
		resource, err := decodeCostRows(field.FieldByName("Resource"))
		if err != nil {
			return fmt.Errorf("shenbing: decoding assets/skill_break.json: %s resource: %w", key, err)
		}
		reitem, err := decodeCostRows(field.FieldByName("Reitem"))
		if err != nil {
			return fmt.Errorf("shenbing: decoding assets/skill_break.json: %s reitem: %w", key, err)
		}
		out[key] = SkillBreak{
			ID: field.FieldByName("Id").String(), Class: class, BLevel: bLevel,
			Resource: resource, Reitem: reitem,
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeZhaoBreak(raw []byte) (map[string]ZhaoBreak, error) {
	typed, err := contentmeta.DecodeTableShenbingZhaoBreak(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/zhao_break.json: %w", err)
	}
	out := make(map[string]ZhaoBreak, len(typed))
	for key, row := range typed {
		skill, err := shenbingInt(row.Skill)
		if err != nil {
			return nil, fmt.Errorf("shenbing: decoding assets/zhao_break.json: %s skill: %w", key, err)
		}
		activeSkillType, err := shenbingInt(row.ActiveSkillType)
		if err != nil {
			return nil, fmt.Errorf("shenbing: decoding assets/zhao_break.json: %s activeSkillType: %w", key, err)
		}
		bLevel, err := shenbingInt(row.Blevel)
		if err != nil {
			return nil, fmt.Errorf("shenbing: decoding assets/zhao_break.json: %s blevel: %w", key, err)
		}
		out[key] = ZhaoBreak{
			ID: row.Id, Skill: skill, ActiveSkillType: activeSkillType, BLevel: bLevel,
			Reitem: decodeTupleCosts(row.Reitem),
		}
	}
	return out, nil
}

func decodeZhaoTypes(raw []byte) (map[string]int64, error) {
	typed, err := contentmeta.DecodeTableShenbingZhaoTypes(raw)
	if err != nil {
		return nil, fmt.Errorf("shenbing: decoding assets/zhao_types.json: %w", err)
	}
	out := make(map[string]int64, len(typed))
	for name, number := range typed {
		skillType, err := shenbingInt(number)
		if err != nil {
			return nil, fmt.Errorf("shenbing: decoding assets/zhao_types.json: %s: %w", name, err)
		}
		out[name] = skillType
	}
	return out, nil
}

func decodeCostRows(value reflect.Value) ([]Cost, error) {
	if value.Kind() != reflect.Slice {
		return nil, fmt.Errorf("cost rows are %s, want slice", value.Kind())
	}
	out := make([]Cost, 0, value.Len())
	for i := range value.Len() {
		row := value.Index(i)
		if row.Kind() == reflect.Interface {
			if row.IsNil() {
				continue
			}
			row = row.Elem()
		}
		var id string
		var rawNumber any
		switch row.Kind() {
		case reflect.Struct:
			id = row.FieldByName("First").String()
			rawNumber = row.FieldByName("Second").Interface()
		case reflect.Slice, reflect.Array:
			if row.Len() < 2 {
				continue
			}
			typedID, ok := row.Index(0).Interface().(string)
			if !ok {
				continue
			}
			id = typedID
			rawNumber = row.Index(1).Interface()
		default:
			continue
		}
		if strings.TrimSpace(id) == "" {
			continue
		}
		number, ok := asInt64(rawNumber)
		if !ok || number <= 0 {
			continue
		}
		out = append(out, Cost{ID: id, Num: number})
	}
	return out, nil
}

func decodeTupleCosts(pairs []contentmeta.Tuple2[string, json.Number]) []Cost {
	out := make([]Cost, 0, len(pairs))
	for _, pair := range pairs {
		if strings.TrimSpace(pair.First) == "" {
			continue
		}
		number, ok := asInt64(pair.Second)
		if !ok || number <= 0 {
			continue
		}
		out = append(out, Cost{ID: pair.First, Num: number})
	}
	return out
}

func forTaggedFields(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("generated map value is %s, want struct", value.Kind())
	}
	valueType := value.Type()
	for i := range value.NumField() {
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

func shenbingInt(number json.Number) (int64, error) {
	if number == "" {
		return 0, nil
	}
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}
