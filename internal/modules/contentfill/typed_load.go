package contentfill

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeTeacherGoods(raw []byte) (teacherContent, error) {
	typed, err := contentmeta.DecodeTableContentfillTeacherGoods(raw)
	if err != nil {
		return teacherContent{}, fmt.Errorf("decoding teacher goods: %w", err)
	}
	base, err := numberInt64(typed.BaseYuanbao)
	if err != nil {
		return teacherContent{}, fmt.Errorf("teacher baseYuanbao: %w", err)
	}
	goodsNum, err := numberInt64(typed.GoodsNum)
	if err != nil {
		return teacherContent{}, fmt.Errorf("teacher goodsNum: %w", err)
	}
	goods := make([]teacherGood, 0, len(typed.Goods))
	for _, row := range typed.Goods {
		price, err := numberInt64(row.Price)
		if err != nil {
			return teacherContent{}, fmt.Errorf("teacher good %s price: %w", row.ItemId, err)
		}
		randValue, err := numberInt64(row.Rand)
		if err != nil {
			return teacherContent{}, fmt.Errorf("teacher good %s rand: %w", row.ItemId, err)
		}
		goods = append(goods, teacherGood{
			ItemID: row.ItemId, ShopKey: row.ShopKey, Name: row.Name,
			Dsc: row.Dsc, Icon: row.Icon, Price: price, Rand: randValue, Menpai: row.Menpai,
		})
	}
	return teacherContent{BaseYuanbao: base, GoodsNum: goodsNum, Goods: goods}, nil
}

func decodeFestivalGifts(raw []byte) (giftContent, error) {
	typed, err := contentmeta.DecodeTableContentfillFestivalGifts(raw)
	if err != nil {
		return giftContent{}, fmt.Errorf("decoding festival gifts: %w", err)
	}
	first, err := giftItemsFromValue(reflect.ValueOf(typed.First))
	if err != nil {
		return giftContent{}, fmt.Errorf("festival first gifts: %w", err)
	}
	order := make([]int64, 0, len(typed.TierOrder))
	for _, number := range typed.TierOrder {
		value, err := numberInt64(number)
		if err != nil {
			return giftContent{}, fmt.Errorf("festival tierOrder: %w", err)
		}
		order = append(order, value)
	}
	tiers := make(map[string][]giftItem)
	if err := forTaggedFields(reflect.ValueOf(typed.Tiers), func(key string, field reflect.Value) error {
		items, err := giftItemsFromValue(field)
		if err != nil {
			return fmt.Errorf("tier %s: %w", key, err)
		}
		tiers[key] = items
		return nil
	}); err != nil {
		return giftContent{}, err
	}
	return giftContent{First: first, Tiers: tiers, TierOrder: order}, nil
}

func giftItemsFromValue(value reflect.Value) ([]giftItem, error) {
	out := make([]giftItem, 0, value.Len())
	for i := 0; i < value.Len(); i++ {
		row := value.Index(i)
		count, err := numberInt64(row.FieldByName("Count").Interface().(json.Number))
		if err != nil {
			return nil, fmt.Errorf("item %d count: %w", i, err)
		}
		out = append(out, giftItem{
			Key: row.FieldByName("Key").String(), ItemID: row.FieldByName("ItemId").String(),
			Name: row.FieldByName("Name").String(), Dsc: row.FieldByName("Dsc").String(),
			Icon: row.FieldByName("Icon").String(), Count: count, Orig: row.FieldByName("Orig").String(),
		})
	}
	return out, nil
}

func decodeFestivalMaps(raw []byte) (map[string][]festivalMap, error) {
	typed, err := contentmeta.DecodeTableContentfillFestivalMaps(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding festival maps: %w", err)
	}
	out := make(map[string][]festivalMap)
	if err := forTaggedFields(reflect.ValueOf(typed), func(key string, field reflect.Value) error {
		rows := make([]festivalMap, 0, field.Len())
		for i := 0; i < field.Len(); i++ {
			row := field.Index(i)
			index, err := numberInt64(row.FieldByName("Index").Interface().(json.Number))
			if err != nil {
				return fmt.Errorf("map %s index: %w", key, err)
			}
			daily, err := numberInt64(row.FieldByName("Daily").Interface().(json.Number))
			if err != nil {
				return fmt.Errorf("map %s daily: %w", key, err)
			}
			activity, err := numberInt64(row.FieldByName("Activity").Interface().(json.Number))
			if err != nil {
				return fmt.Errorf("map %s activity: %w", key, err)
			}
			rows = append(rows, festivalMap{
				ID: row.FieldByName("Id").String(), Index: index, Daily: daily, Activity: activity,
			})
		}
		out[key] = rows
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeFestivalProducts(raw []byte) (map[string]int64, error) {
	typed, err := contentmeta.DecodeTableContentfillFestivalProducts(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding festival products: %w", err)
	}
	out := make(map[string]int64, len(typed))
	for key, number := range typed {
		value, err := numberInt64(number)
		if err != nil {
			return nil, fmt.Errorf("festival product %s: %w", key, err)
		}
		out[key] = value
	}
	return out, nil
}

func decodeFeats(raw []byte) ([]featEntry, []classLevelEntry, error) {
	typed, err := contentmeta.DecodeTableContentfillFeats(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("decoding feats: %w", err)
	}
	feats := make([]featEntry, 0, len(typed.Feats))
	for _, row := range typed.Feats {
		label, err := numberInt64(row.Label)
		if err != nil {
			return nil, nil, fmt.Errorf("feat %s label: %w", row.Id, err)
		}
		camp, err := numberInt64(row.Camp)
		if err != nil {
			return nil, nil, fmt.Errorf("feat %s camp: %w", row.Id, err)
		}
		awards := make([]featAward, 0, len(row.Awards))
		for _, award := range row.Awards {
			number, err := numberInt64(award.Number)
			if err != nil {
				return nil, nil, fmt.Errorf("feat %s award %s: %w", row.Id, award.Key, err)
			}
			awards = append(awards, featAward{
				Key: award.Key, ItemID: award.ItemId, Number: number, Name: award.Name,
			})
		}
		feats = append(feats, featEntry{
			ID: row.Id, Label: label, Camp: camp, Title: row.Title, Text: row.Text,
			AwardText: row.AwardText, Awards: awards,
			Completion: []any{row.Completion.First, row.Completion.Second},
		})
	}
	classLevels := make([]classLevelEntry, 0, len(typed.ClassLevels))
	for _, row := range typed.ClassLevels {
		classLevel, err := numberInt64(row.Classlevel)
		if err != nil {
			return nil, nil, fmt.Errorf("class level %s: %w", row.FamilyId, err)
		}
		featscount, err := numberInt64(row.Featscount)
		if err != nil {
			return nil, nil, fmt.Errorf("class level %s featscount: %w", row.FamilyId, err)
		}
		classLevels = append(classLevels, classLevelEntry{
			FamilyID: row.FamilyId, ClassLevel: classLevel, Text: row.Text, Featscount: featscount,
		})
	}
	return feats, classLevels, nil
}

func decodePursue(raw []byte) (map[string]pursueEffect, map[string]familyStateConfig, error) {
	typed, err := contentmeta.DecodeTableContentfillPursue(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("decoding pursue: %w", err)
	}
	effects := make(map[string]pursueEffect)
	if err := forTaggedFields(reflect.ValueOf(typed.Effects), func(key string, field reflect.Value) error {
		row := field
		functionID, err := numberInt64(row.FieldByName("FunctionId").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("effect %s functionId: %w", key, err)
		}
		rewardNum, err := numberInt64(row.FieldByName("BuildGetRewardNum").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("effect %s buildGetRewardNum: %w", key, err)
		}
		effects[key] = pursueEffect{
			ID: functionID, BuildGetRewardNum: rewardNum,
			BuildReward:         tuplePairs(row.FieldByName("BuildReward")),
			Eligibility:         tuplePairs(row.FieldByName("Eligibility")),
			BuildCondition:      tuplePairs(row.FieldByName("BuildCondition")),
			Buildtext:           row.FieldByName("Buildtext").String(),
			CondilevelCondition: nestedPairs(row.FieldByName("CondilevelCondition")),
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	states := make(map[string]familyStateConfig)
	if err := forTaggedFields(reflect.ValueOf(typed.States), func(key string, field reflect.Value) error {
		row := field
		conditionType, err := numberInt64(row.FieldByName("ConditionType").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("state %s conditionType: %w", key, err)
		}
		conditionValue, err := numberInt64(row.FieldByName("ConditionValue").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("state %s conditionValue: %w", key, err)
		}
		refreshType, err := numberInt64(row.FieldByName("RefreshType").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("state %s refreshType: %w", key, err)
		}
		states[key] = familyStateConfig{
			ID: row.FieldByName("Id").String(), ConditionType: conditionType,
			ConditionValue: conditionValue, Name: row.FieldByName("Name").String(),
			Text: row.FieldByName("Text").String(), IconID: row.FieldByName("IconId").String(),
			RefreshType: refreshType,
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	return effects, states, nil
}

func decodeSectBuildings(raw []byte) (buildingContent, error) {
	typed, err := contentmeta.DecodeTableContentfillSectBuildings(raw)
	if err != nil {
		return buildingContent{}, fmt.Errorf("decoding sect buildings: %w", err)
	}
	buildings := make([]building, 0, len(typed.Buildings))
	for _, row := range typed.Buildings {
		levels := make([]buildingLevel, 0, len(row.Levels))
		for _, levelRow := range row.Levels {
			level, err := numberInt64(levelRow.Level)
			if err != nil {
				return buildingContent{}, fmt.Errorf("building %s level: %w", row.Id, err)
			}
			maxExp, err := numberInt64(levelRow.MaxExp)
			if err != nil {
				return buildingContent{}, fmt.Errorf("building %s maxExp: %w", row.Id, err)
			}
			levels = append(levels, buildingLevel{
				Level: level, MaxExp: maxExp, EffectIDs: levelRow.EffectIds,
			})
		}
		buildings = append(buildings, building{ID: row.Id, Name: row.Name, Levels: levels})
	}
	limits := make([]materialLimit, 0, len(typed.MaterialLimits))
	for _, row := range typed.MaterialLimits {
		level, err := numberInt64(row.Level)
		if err != nil {
			return buildingContent{}, fmt.Errorf("material limit level: %w", err)
		}
		limit, err := numberInt64(row.Limit)
		if err != nil {
			return buildingContent{}, fmt.Errorf("material limit %d: %w", level, err)
		}
		limits = append(limits, materialLimit{Level: level, Limit: limit})
	}
	names := make(map[string]string)
	if err := forTaggedFields(reflect.ValueOf(typed.MaterialNames), func(key string, field reflect.Value) error {
		names[key] = field.String()
		return nil
	}); err != nil {
		return buildingContent{}, err
	}
	overrides := make(map[string]int64)
	if err := forTaggedFields(reflect.ValueOf(typed.MaterialOverrides), func(key string, field reflect.Value) error {
		value, err := numberInt64(field.Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("material override %s: %w", key, err)
		}
		overrides[key] = value
		return nil
	}); err != nil {
		return buildingContent{}, err
	}
	return buildingContent{
		Buildings: buildings, MaterialLimits: limits,
		MaterialOverrides: overrides, MaterialNames: names,
	}, nil
}

func decodeActivities(raw []byte) ([]activityEntry, error) {
	typed, err := contentmeta.DecodeTableContentfillActivities(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding activities: %w", err)
	}
	out := make([]activityEntry, 0, len(typed))
	for _, row := range typed {
		id, err := numberInt64(row.Id)
		if err != nil {
			return nil, fmt.Errorf("activity %s id: %w", row.ActivityId, err)
		}
		out = append(out, activityEntry{ID: id, ActivityID: row.ActivityId, Name: row.Name})
	}
	return out, nil
}

func forTaggedFields(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("generated map value is %s, want struct", value.Kind())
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

func tuplePairs(value reflect.Value) [][]any {
	rows := value.Interface().([]contentmeta.Tuple2[string, json.Number])
	out := make([][]any, 0, len(rows))
	for _, pair := range rows {
		out = append(out, []any{pair.First, pair.Second})
	}
	return out
}

func nestedPairs(value reflect.Value) [][]any {
	if value.IsNil() {
		return nil
	}
	items := value.Interface().([]any)
	out := make([][]any, 0, len(items))
	for _, item := range items {
		pair, _ := item.([]any)
		out = append(out, pair)
	}
	return out
}

func numberInt64(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}
