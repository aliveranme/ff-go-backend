package tasksystem

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func decodeTasksystemConfig(raw []byte) (content, error) {
	typed, err := contentmeta.DecodeTableTasksystemConfig(raw)
	if err != nil {
		return content{}, fmt.Errorf("decoding config: %w", err)
	}
	out := content{}
	out.Activities = make([]activity, 0, len(typed.Activities))
	for _, row := range typed.Activities {
		id, err := rowNum(row.Id)
		if err != nil {
			return content{}, fmt.Errorf("activity id: %w", err)
		}
		refresh, err := rowNum(row.RefreshMoney)
		if err != nil {
			return content{}, fmt.Errorf("activity %d refreshMoney: %w", id, err)
		}
		taskTimes, err := rowNum(row.TaskTimes)
		if err != nil {
			return content{}, fmt.Errorf("activity %d taskTimes: %w", id, err)
		}
		levels := make([]int64, 0, len(row.LevelId))
		for _, number := range row.LevelId {
			value, err := rowNum(number)
			if err != nil {
				return content{}, fmt.Errorf("activity %d levelId: %w", id, err)
			}
			levels = append(levels, value)
		}
		out.Activities = append(out.Activities, activity{
			ID: id, ActivityID: row.ActivityId, Name: row.Name, DetailTime: row.DetailTime,
			DetailDesc: row.DetailDesc, RefreshMoney: refresh, TaskTimes: taskTimes,
			LevelID: levels, Start: row.Start, End: row.End,
		})
	}
	out.Tasks = make([]task, 0, len(typed.Tasks))
	for _, row := range typed.Tasks {
		id, err := rowNum(row.Id)
		if err != nil {
			return content{}, fmt.Errorf("task id: %w", err)
		}
		cnum, err := rowNum(row.Cnumber)
		if err != nil {
			return content{}, fmt.Errorf("task %d cnumber: %w", id, err)
		}
		needPoints, err := rowNum(row.Needpoints)
		if err != nil {
			return content{}, fmt.Errorf("task %d needpoints: %w", id, err)
		}
		weight, err := rowNum(row.Weight)
		if err != nil {
			return content{}, fmt.Errorf("task %d weight: %w", id, err)
		}
		out.Tasks = append(out.Tasks, task{
			ID: id, TaskType: row.Tasktype, Name: row.Name, Desc: row.Desc,
			CNum: cnum, NeedPoints: needPoints, Weight: weight,
			StartTime: row.Starttime, EndTime: row.Endtime,
		})
	}
	out.Tiers = make([]tier, 0, len(typed.Tiers))
	for _, row := range typed.Tiers {
		id, err := rowNum(row.Id)
		if err != nil {
			return content{}, fmt.Errorf("tier id: %w", err)
		}
		needPoints, err := rowNum(row.Needpoints)
		if err != nil {
			return content{}, fmt.Errorf("tier %d needpoints: %w", id, err)
		}
		gifts := make([]int64, 0, len(row.GiftIds))
		for _, number := range row.GiftIds {
			value, err := rowNum(number)
			if err != nil {
				return content{}, fmt.Errorf("tier %d giftIds: %w", id, err)
			}
			gifts = append(gifts, value)
		}
		out.Tiers = append(out.Tiers, tier{ID: id, NeedPoints: needPoints, GiftIDs: gifts})
	}
	gifts, err := giftsFromTyped(typed.Gifts)
	if err != nil {
		return content{}, err
	}
	out.Gifts = gifts
	return out, nil
}

func decodeTasksystemGoods(raw []byte) (map[string]goods, error) {
	typed, err := contentmeta.DecodeTableTasksystemGoods(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding goods: %w", err)
	}
	rv := reflect.ValueOf(typed)
	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("generated goods table is %s, want struct", rv.Kind())
	}
	out := make(map[string]goods, rv.NumField())
	rt := rv.Type()
	for i := range rv.NumField() {
		key := strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]
		if key == "" || key == "-" {
			continue
		}
		row := rv.Field(i)
		itype, err := rowNum(row.FieldByName("Itype").Interface().(json.Number))
		if err != nil {
			return nil, fmt.Errorf("goods %s itype: %w", key, err)
		}
		out[key] = goods{
			ItemID: row.FieldByName("ItemId").String(),
			Name:   row.FieldByName("Name").String(),
			Icon:   row.FieldByName("Icon").String(),
			IType:  itype,
		}
	}
	return out, nil
}

func giftsFromTyped(value any) (map[string][][2]json.RawMessage, error) {
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("generated gifts table is %s, want struct", rv.Kind())
	}
	out := make(map[string][][2]json.RawMessage, rv.NumField())
	rt := rv.Type()
	for i := range rv.NumField() {
		key := strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]
		if key == "" || key == "-" {
			continue
		}
		converted := make([][2]json.RawMessage, 0)
		switch rows := rv.Field(i).Interface().(type) {
		case []contentmeta.Tuple2[string, json.Number]:
			for _, row := range rows {
				first, err := json.Marshal(row.First)
				if err != nil {
					return nil, fmt.Errorf("gift %s pair: %w", key, err)
				}
				second, err := json.Marshal(row.Second)
				if err != nil {
					return nil, fmt.Errorf("gift %s pair: %w", key, err)
				}
				converted = append(converted, [2]json.RawMessage{first, second})
			}
		case [][]any:
			for _, row := range rows {
				if len(row) < 2 {
					return nil, fmt.Errorf("gift %s row needs two elements: %v", key, row)
				}
				var pair [2]json.RawMessage
				for index := 0; index < 2; index++ {
					raw, err := json.Marshal(row[index])
					if err != nil {
						return nil, fmt.Errorf("gift %s pair: %w", key, err)
					}
					pair[index] = raw
				}
				converted = append(converted, pair)
			}
		default:
			return nil, fmt.Errorf("gift %s has unsupported generated type %T", key, rows)
		}
		out[key] = converted
	}
	return out, nil
}

func rowNum(number json.Number) (int64, error) {
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}
