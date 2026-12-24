package worldmap

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeHousesTyped(raw []byte) (map[string]houseFileLayout, error) {
	typed, err := contentmeta.DecodeTableWorldmapHouses(raw)
	if err != nil {
		return nil, fmt.Errorf("worldmap: decoding houses.json: %w", err)
	}
	out := make(map[string]houseFileLayout)
	if err := eachWorldField(reflect.ValueOf(typed), func(key string, field reflect.Value) error {
		rooms := make([]houseFileRoom, 0, field.FieldByName("Rooms").Len())
		for i := 0; i < field.FieldByName("Rooms").Len(); i++ {
			row := field.FieldByName("Rooms").Index(i)
			rooms = append(rooms, houseFileRoom{
				FjID: fieldString(row, "FjId"), Name: fieldString(row, "Name"),
				RoomType: fieldString(row, "RoomType"), Up: fieldString(row, "Up"),
				Down: fieldString(row, "Down"), Left: fieldString(row, "Left"),
				Right: fieldString(row, "Right"), LeftUp: fieldString(row, "LeftUp"),
				RightUp: fieldString(row, "RightUp"), LeftDown: fieldString(row, "LeftDown"),
				RightDown: fieldString(row, "RightDown"),
			})
		}
		out[key] = houseFileLayout{HxID: fieldString(field, "HxId"), Rooms: rooms}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeRoomsTyped(raw []byte) (map[string]RoomInfo, error) {
	typed, err := contentmeta.DecodeTableWorldmapRooms(raw)
	if err != nil {
		return nil, fmt.Errorf("worldmap: decoding rooms.json: %w", err)
	}
	out := make(map[string]RoomInfo, len(typed))
	for key, row := range typed {
		limit, err := worldInt(row.Furniturelimit)
		if err != nil {
			return nil, fmt.Errorf("worldmap: room %s furniturelimit: %w", key, err)
		}
		out[key] = RoomInfo{
			Name: row.Name, RoomName: row.Roomname, RoomDSC: row.Roomdsc, Desc: row.Desc,
			FurnitureLimit: limit, NeizhiItem: row.Neizhiitem, RoomType: row.Roomtype,
		}
	}
	return out, nil
}

func decodeFurnitureTyped(raw []byte) (map[string]FurnitureInfo, error) {
	typed, err := contentmeta.DecodeTableWorldmapFurniture(raw)
	if err != nil {
		return nil, fmt.Errorf("worldmap: decoding furniture.json: %w", err)
	}
	out := make(map[string]FurnitureInfo, len(typed))
	for key, row := range typed {
		itype, err := worldInt(row.Itype)
		if err != nil {
			return nil, fmt.Errorf("worldmap: furniture %s itype: %w", key, err)
		}
		out[key] = FurnitureInfo{Name: row.Name, IType: itype, Special: row.Special}
	}
	return out, nil
}

func decodeJobsTyped(raw []byte) (map[string]string, error) {
	typed, err := contentmeta.DecodeTableWorldmapJobs(raw)
	if err != nil {
		return nil, fmt.Errorf("worldmap: decoding jobs.json: %w", err)
	}
	out := map[string]string{}
	if err := eachWorldField(reflect.ValueOf(typed), func(key string, field reflect.Value) error {
		out[key] = field.String()
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeDeedsTyped(raw []byte) (map[string]Deed, error) {
	typed, err := contentmeta.DecodeTableWorldmapDeeds(raw)
	if err != nil {
		return nil, fmt.Errorf("worldmap: decoding deeds.json: %w", err)
	}
	out := make(map[string]Deed, len(typed))
	for key, row := range typed {
		cost, err := worldInt(row.Levelcost)
		if err != nil {
			return nil, fmt.Errorf("worldmap: deed %s levelcost: %w", key, err)
		}
		out[key] = Deed{
			Name: row.Name, HxID: row.HxId, LevelCost: cost, LevelID: row.Levelid, TypeDSC: row.Typedsc,
		}
	}
	return out, nil
}

func decodeFubenTyped(raw []byte) ([]string, error) {
	typed, err := contentmeta.DecodeTableWorldmapFuben(raw)
	if err != nil {
		return nil, fmt.Errorf("worldmap: decoding fuben.json: %w", err)
	}
	return typed, nil
}

func eachWorldField(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("worldmap: generated map value is %s, want struct", value.Kind())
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

func fieldString(row reflect.Value, name string) string {
	field := row.FieldByName(name)
	if !field.IsValid() {
		return ""
	}
	return field.String()
}

func worldInt(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}
