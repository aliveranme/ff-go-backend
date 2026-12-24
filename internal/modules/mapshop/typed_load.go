package mapshop

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeWishRewards(raw []byte) (map[string]map[string]wishReward, error) {
	typed, err := contentmeta.DecodeTableMapshopWishRewards(raw)
	if err != nil {
		return nil, fmt.Errorf("mapshop: parsing %s: %w", wishRewardAsset, err)
	}
	out := make(map[string]map[string]wishReward)
	top := reflect.ValueOf(typed)
	topType := top.Type()
	for i := 0; i < top.NumField(); i++ {
		wishType := strings.Split(topType.Field(i).Tag.Get("json"), ",")[0]
		if wishType == "" || wishType == "-" {
			continue
		}
		ranges := map[string]wishReward{}
		values := top.Field(i)
		for _, key := range values.MapKeys() {
			row := values.MapIndex(key)
			if row.Kind() == reflect.Interface {
				if row.IsNil() {
					continue
				}
				row = row.Elem()
			}
			shuxing, err := countMap(row.FieldByName("Shuxing"))
			if err != nil {
				return nil, fmt.Errorf("mapshop: %s %s shuxing: %w", wishType, key.String(), err)
			}
			daoju, err := countMap(row.FieldByName("Daoju"))
			if err != nil {
				return nil, fmt.Errorf("mapshop: %s %s daoju: %w", wishType, key.String(), err)
			}
			currency, err := countMap(row.FieldByName("Currency"))
			if err != nil {
				return nil, fmt.Errorf("mapshop: %s %s currency: %w", wishType, key.String(), err)
			}
			ranges[key.String()] = wishReward{Shuxing: shuxing, Daoju: daoju, Currency: currency}
		}
		out[wishType] = ranges
	}
	return out, nil
}

func countMap(value reflect.Value) (map[string]int64, error) {
	if !value.IsValid() {
		return nil, nil
	}
	if value.Kind() == reflect.Interface {
		if value.IsNil() {
			return nil, nil
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.Struct:
		out := map[string]int64{}
		valueType := value.Type()
		for i := 0; i < value.NumField(); i++ {
			key := strings.Split(valueType.Field(i).Tag.Get("json"), ",")[0]
			if key == "" || key == "-" {
				continue
			}
			field := value.Field(i)
			if field.Kind() == reflect.Interface && field.IsNil() {
				continue
			}
			number, ok := field.Interface().(json.Number)
			if !ok {
				return nil, fmt.Errorf("field %s is %T, want json.Number", key, field.Interface())
			}
			if number == "" {
				continue
			}
			parsed, err := number.Int64()
			if err != nil {
				return nil, fmt.Errorf("field %s: %w", key, err)
			}
			out[key] = parsed
		}
		return out, nil
	case reflect.Map:
		out := make(map[string]int64, value.Len())
		for _, key := range value.MapKeys() {
			item := value.MapIndex(key)
			if item.Kind() == reflect.Interface {
				if item.IsNil() {
					continue
				}
				item = item.Elem()
			}
			parsed, err := anyCount(item)
			if err != nil {
				return nil, fmt.Errorf("map key %s: %w", key.String(), err)
			}
			out[key.String()] = parsed
		}
		return out, nil
	default:
		if value.IsNil() {
			return nil, nil
		}
		return nil, fmt.Errorf("unsupported reward field kind %s", value.Kind())
	}
}

func anyCount(value reflect.Value) (int64, error) {
	if !value.IsValid() {
		return 0, nil
	}
	switch item := value.Interface().(type) {
	case json.Number:
		return item.Int64()
	case float64:
		return int64(item), nil
	case int64:
		return item, nil
	default:
		return 0, fmt.Errorf("unsupported number %T", value.Interface())
	}
}
