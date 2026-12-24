package shop

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"reflect"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func readShopAsset(name string) ([]byte, error) {
	dir := "assets/"
	if name == "catalog.json" {
		dir = "extensions/"
	}
	raw, err := fs.ReadFile(assetsFS, dir+name)
	if err != nil {
		return nil, fmt.Errorf("shop: reading embedded asset %q: %w", name, err)
	}
	return raw, nil
}

func decodeShopAssetError(name string, err error) error {
	return fmt.Errorf("shop: decoding embedded asset %q: %w", name, err)
}

func decodeCatalogAsset() ([]CatalogItem, error) {
	raw, err := readShopAsset("catalog.json")
	if err != nil {
		return nil, err
	}
	typed, err := contentmeta.DecodeTableShopCatalog(raw)
	if err != nil {
		return nil, decodeShopAssetError("catalog.json", err)
	}
	items := make([]CatalogItem, 0, len(typed.Items))
	for _, row := range typed.Items {
		itype, err := shopInt(row.Itype)
		if err != nil {
			return nil, fmt.Errorf("shop: catalog item %s itype: %w", row.Id, err)
		}
		view, err := shopInt(row.View)
		if err != nil {
			return nil, fmt.Errorf("shop: catalog item %s view: %w", row.Id, err)
		}
		price, err := shopInt(row.Price)
		if err != nil {
			return nil, fmt.Errorf("shop: catalog item %s price: %w", row.Id, err)
		}
		items = append(items, CatalogItem{
			ItemID: row.Id, Name: row.Name, Dsc: row.Dsc, Icon: row.Icon,
			IType: int(itype), View: int(view), Price: price,
			Unit: row.Unit, PriceUnit: row.PriceUnit, Tags: row.Tags,
		})
	}
	return items, nil
}

func decodeStoreAsset() (map[string]any, error) {
	raw, err := readShopAsset("store.json")
	if err != nil {
		return nil, err
	}
	typed, err := contentmeta.DecodeTableShopStore(raw)
	if err != nil {
		return nil, decodeShopAssetError("store.json", err)
	}
	data := typed.Endpoints.Field2F6170692F76352F6765745F73746F72655F6C6973745F34.Payload.Data
	if reflect.ValueOf(data).IsZero() {
		return nil, nil
	}
	value, _ := shopJSONValue(reflect.ValueOf(data))
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("shop: store payload is %T, want object", value)
	}
	return object, nil
}

func decodeLimitPackageAsset() (map[string]map[string]any, error) {
	raw, err := readShopAsset("limit_package.json")
	if err != nil {
		return nil, err
	}
	typed, err := contentmeta.DecodeTableShopLimitPackage(raw)
	if err != nil {
		return nil, decodeShopAssetError("limit_package.json", err)
	}
	out := make(map[string]map[string]any, reflect.TypeOf(typed.Packages).NumField())
	if err := eachShopField(reflect.ValueOf(typed.Packages), func(key string, field reflect.Value) error {
		value, ok := shopJSONValue(field)
		if !ok {
			return nil
		}
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("shop: limit package %s is %T, want object", key, value)
		}
		out[key] = object
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodePrivilegeAsset() (map[string]any, error) {
	raw, err := readShopAsset("privilege.json")
	if err != nil {
		return nil, err
	}
	typed, err := contentmeta.DecodeTableShopPrivilege(raw)
	if err != nil {
		return nil, decodeShopAssetError("privilege.json", err)
	}
	data := typed.Endpoints.Field2F6170692F76352F6765745F6A686D735F64657363.Payload.Data
	if reflect.ValueOf(data).IsZero() {
		return nil, nil
	}
	value, _ := shopJSONValue(reflect.ValueOf(data))
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("shop: privilege payload is %T, want object", value)
	}
	return object, nil
}

func decodeSectExchangeAsset() ([]ExchangeEntry, error) {
	raw, err := readShopAsset("sect_exchange.json")
	if err != nil {
		return nil, err
	}
	typed, err := contentmeta.DecodeTableShopSectExchange(raw)
	if err != nil {
		return nil, decodeShopAssetError("sect_exchange.json", err)
	}
	entries := make([]ExchangeEntry, 0, len(typed.Entries))
	for _, row := range typed.Entries {
		goods, err := shopPair(row.Goods)
		if err != nil {
			return nil, fmt.Errorf("shop: exchange entry %s goods: %w", row.Id, err)
		}
		cost, err := shopPair(row.Cost)
		if err != nil {
			return nil, fmt.Errorf("shop: exchange entry %s cost: %w", row.Id, err)
		}
		stock, err := shopInt(row.Stock)
		if err != nil {
			return nil, fmt.Errorf("shop: exchange entry %s stock: %w", row.Id, err)
		}
		unlock := make([][]any, 0, len(row.Unlock))
		for _, pair := range row.Unlock {
			converted, err := shopPair(pair)
			if err != nil {
				return nil, fmt.Errorf("shop: exchange entry %s unlock: %w", row.Id, err)
			}
			unlock = append(unlock, []any{converted[0], converted[1]})
		}
		entries = append(entries, ExchangeEntry{
			ID: row.Id, Goods: goods, Cost: cost, Stock: stock,
			UnlockText: row.UnlockText, Unlock: unlock,
		})
	}
	return entries, nil
}

func decodeMeritStoreAsset() (map[string]MeritTier, map[string]MeritGood, error) {
	raw, err := readShopAsset("merit_store.json")
	if err != nil {
		return nil, nil, err
	}
	typed, err := contentmeta.DecodeTableShopMeritStore(raw)
	if err != nil {
		return nil, nil, decodeShopAssetError("merit_store.json", err)
	}
	tiers := make(map[string]MeritTier, reflect.TypeOf(typed.Tiers).NumField())
	if err := eachShopField(reflect.ValueOf(typed.Tiers), func(key string, field reflect.Value) error {
		refresh, err := shopInt(field.FieldByName("Refresh").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("shop: merit tier %s refresh: %w", key, err)
		}
		purchaseCount, err := shopInt(field.FieldByName("PurchaseCount").Interface().(json.Number))
		if err != nil {
			return fmt.Errorf("shop: merit tier %s purchaseCount: %w", key, err)
		}
		quantity, err := shopPairList(field.FieldByName("Quantity").Interface().([]contentmeta.Tuple2[string, json.Number]))
		if err != nil {
			return fmt.Errorf("shop: merit tier %s quantity: %w", key, err)
		}
		tiers[key] = MeritTier{
			Refresh: refresh, PurchaseCount: purchaseCount, Quantity: quantity,
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	goods := make(map[string]MeritGood, len(typed.Goods))
	for key, row := range typed.Goods {
		quantity, err := shopInt(row.Quantity)
		if err != nil {
			return nil, nil, fmt.Errorf("shop: merit good %s quantity: %w", key, err)
		}
		stock, err := shopInt(row.Stock)
		if err != nil {
			return nil, nil, fmt.Errorf("shop: merit good %s stock: %w", key, err)
		}
		price, err := shopInt(row.Price)
		if err != nil {
			return nil, nil, fmt.Errorf("shop: merit good %s price: %w", key, err)
		}
		threshold, err := shopPairSlices(row.Threshold)
		if err != nil {
			return nil, nil, fmt.Errorf("shop: merit good %s threshold: %w", key, err)
		}
		goods[key] = MeritGood{
			ItemID: row.ItemId, Quantity: quantity, Stock: stock, Price: price,
			Shelf: row.Shelf, ThresholdText: row.ThresholdText, Threshold: threshold,
		}
	}
	return tiers, goods, nil
}

func decodePrestigeGoodsAsset() ([]PrestigeGood, error) {
	raw, err := readShopAsset("prestige_goods.json")
	if err != nil {
		return nil, err
	}
	typed, err := contentmeta.DecodeTableShopPrestigeGoods(raw)
	if err != nil {
		return nil, decodeShopAssetError("prestige_goods.json", err)
	}
	goods := make([]PrestigeGood, 0, len(typed.Goods))
	for _, row := range typed.Goods {
		quantity, err := shopInt(row.Quantity)
		if err != nil {
			return nil, fmt.Errorf("shop: prestige good %s quantity: %w", row.Id, err)
		}
		stock, err := shopInt(row.Stock)
		if err != nil {
			return nil, fmt.Errorf("shop: prestige good %s stock: %w", row.Id, err)
		}
		price, err := shopInt(row.Price)
		if err != nil {
			return nil, fmt.Errorf("shop: prestige good %s price: %w", row.Id, err)
		}
		goods = append(goods, PrestigeGood{
			ID: row.Id, ItemID: row.ItemId, Quantity: quantity, Stock: stock,
			Price: price, ThresholdText: row.ThresholdText,
		})
	}
	return goods, nil
}

func decodeStorageBoxesAsset() ([]StorageBox, error) {
	raw, err := readShopAsset("storage_boxes.json")
	if err != nil {
		return nil, err
	}
	typed, err := contentmeta.DecodeTableShopStorageBoxes(raw)
	if err != nil {
		return nil, decodeShopAssetError("storage_boxes.json", err)
	}
	boxes := make([]StorageBox, 0, len(typed.Boxes))
	for _, row := range typed.Boxes {
		addCapacity, err := shopInt(row.AddCapacity)
		if err != nil {
			return nil, fmt.Errorf("shop: storage box %s addCapacity: %w", row.Id, err)
		}
		grade, err := shopInt(row.Grade)
		if err != nil {
			return nil, fmt.Errorf("shop: storage box %s grade: %w", row.Id, err)
		}
		boxes = append(boxes, StorageBox{
			ID: row.Id, Name: row.Name, Dsc: row.Dsc,
			AddCapacity: addCapacity, Grade: grade,
		})
	}
	return boxes, nil
}

func shopPair(pair contentmeta.Tuple2[string, json.Number]) ([2]any, error) {
	if _, err := pair.Second.Float64(); err != nil {
		return [2]any{}, fmt.Errorf("invalid number %q: %w", pair.Second.String(), err)
	}
	return [2]any{pair.First, pair.Second}, nil
}

func shopPairList(pairs []contentmeta.Tuple2[string, json.Number]) ([][2]any, error) {
	out := make([][2]any, 0, len(pairs))
	for i, pair := range pairs {
		converted, err := shopPair(pair)
		if err != nil {
			return nil, fmt.Errorf("pair %d: %w", i, err)
		}
		out = append(out, converted)
	}
	return out, nil
}

func shopPairSlices(pairs []contentmeta.Tuple2[string, json.Number]) ([][]any, error) {
	out := make([][]any, 0, len(pairs))
	for i, pair := range pairs {
		converted, err := shopPair(pair)
		if err != nil {
			return nil, fmt.Errorf("pair %d: %w", i, err)
		}
		out = append(out, []any{converted[0], converted[1]})
	}
	return out, nil
}

func shopInt(number json.Number) (int64, error) {
	if number.String() == "" {
		return 0, nil
	}
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

var shopJSONNumberType = reflect.TypeOf(json.Number(""))

func shopJSONValue(value reflect.Value) (any, bool) {
	if !value.IsValid() {
		return nil, false
	}
	if value.Type() == shopJSONNumberType {
		return value.Interface(), true
	}
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if value.IsNil() {
			return nil, false
		}
		return shopJSONValue(value.Elem())
	case reflect.Struct:
		out := make(map[string]any, value.NumField())
		valueType := value.Type()
		for i := range value.NumField() {
			field := valueType.Field(i)
			if field.PkgPath != "" {
				continue
			}
			key := strings.Split(field.Tag.Get("json"), ",")[0]
			if key == "" || key == "-" {
				continue
			}
			converted, ok := shopJSONValue(value.Field(i))
			if !ok {
				continue
			}
			out[key] = converted
		}
		return out, true
	case reflect.Slice, reflect.Array:
		if value.Kind() == reflect.Slice && value.IsNil() {
			return nil, false
		}
		out := make([]any, value.Len())
		for i := range value.Len() {
			if converted, ok := shopJSONValue(value.Index(i)); ok {
				out[i] = converted
			}
		}
		return out, true
	case reflect.Map:
		if value.IsNil() {
			return nil, false
		}
		out := make(map[string]any, value.Len())
		iter := value.MapRange()
		for iter.Next() {
			key := fmt.Sprint(iter.Key().Interface())
			if converted, ok := shopJSONValue(iter.Value()); ok {
				out[key] = converted
			}
		}
		return out, true
	case reflect.Bool:
		return value.Bool(), true
	case reflect.String:
		return value.String(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return value.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return value.Uint(), true
	case reflect.Float32, reflect.Float64:
		return json.Number(strconv.FormatFloat(value.Float(), 'f', -1, 64)), true
	default:
		return value.Interface(), true
	}
}

func eachShopField(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("shop: generated map value is %s, want struct", value.Kind())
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
