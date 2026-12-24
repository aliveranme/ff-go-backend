package economy

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

// decodeUpgradeAsset validates each embedded upgrade snapshot with its generated
// strong decoder, then converts the typed rows into the domain upgradeRow shape.
func decodeUpgradeAsset(name string, raw []byte) (map[string]upgradeRow, error) {
	switch name {
	case "assets/bag_upgrade.json":
		typed, err := contentmeta.DecodeTableEconomyBagUpgrade(raw)
		if err != nil {
			return nil, fmt.Errorf("decoding %s: %w", name, err)
		}
		return upgradeRowsFromTyped(typed)
	case "assets/warehouse_upgrade.json":
		typed, err := contentmeta.DecodeTableEconomyWarehouseUpgrade(raw)
		if err != nil {
			return nil, fmt.Errorf("decoding %s: %w", name, err)
		}
		return upgradeRowsFromTyped(typed)
	case "assets/shenbing_carry.json":
		typed, err := contentmeta.DecodeTableEconomyShenbingCarry(raw)
		if err != nil {
			return nil, fmt.Errorf("decoding %s: %w", name, err)
		}
		return upgradeRowsFromTyped(typed)
	case "assets/shenbing_hold.json":
		typed, err := contentmeta.DecodeTableEconomyShenbingHold(raw)
		if err != nil {
			return nil, fmt.Errorf("decoding %s: %w", name, err)
		}
		return upgradeRowsFromTyped(typed)
	default:
		return nil, fmt.Errorf("economy: unknown upgrade asset %q", name)
	}
}

func upgradeRowsFromTyped(value any) (map[string]upgradeRow, error) {
	rv := reflect.ValueOf(value)
	out := make(map[string]upgradeRow)
	switch rv.Kind() {
	case reflect.Map:
		iter := rv.MapRange()
		for iter.Next() {
			key, ok := iter.Key().Interface().(string)
			if !ok {
				return nil, fmt.Errorf("upgrade table key is %T, want string", iter.Key().Interface())
			}
			row, err := upgradeRowFromTyped(iter.Value())
			if err != nil {
				return nil, fmt.Errorf("level %s: %w", key, err)
			}
			out[key] = row
		}
	case reflect.Struct:
		typeOf := rv.Type()
		for i := range rv.NumField() {
			field := typeOf.Field(i)
			key := strings.Split(field.Tag.Get("json"), ",")[0]
			if key == "" || key == "-" {
				continue
			}
			row, err := upgradeRowFromTyped(rv.Field(i))
			if err != nil {
				return nil, fmt.Errorf("level %s: %w", key, err)
			}
			out[key] = row
		}
	default:
		return nil, fmt.Errorf("upgrade table has unsupported kind %s", rv.Kind())
	}
	return out, nil
}

func upgradeRowFromTyped(value reflect.Value) (upgradeRow, error) {
	if value.Kind() != reflect.Struct {
		return upgradeRow{}, fmt.Errorf("upgrade row is %s, want struct", value.Kind())
	}
	read := func(name string) (int64, error) {
		field := value.FieldByName(name)
		if !field.IsValid() {
			return 0, fmt.Errorf("missing generated field %s", name)
		}
		number, ok := field.Interface().(json.Number)
		if !ok {
			return 0, fmt.Errorf("generated field %s is %T, want json.Number", name, field.Interface())
		}
		parsed, err := number.Int64()
		if err != nil {
			return 0, fmt.Errorf("field %s: %w", name, err)
		}
		return parsed, nil
	}
	row := upgradeRow{}
	var err error
	if row.ID, err = read("Id"); err != nil {
		return upgradeRow{}, err
	}
	if row.BagCount, err = read("Bagcount"); err != nil {
		return upgradeRow{}, err
	}
	if row.Count, err = read("Count"); err != nil {
		return upgradeRow{}, err
	}
	if row.Currency, err = read("Currency"); err != nil {
		return upgradeRow{}, err
	}
	return row, nil
}
