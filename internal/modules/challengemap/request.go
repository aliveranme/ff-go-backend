package challengemap

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// enterRequest 是 challengemap_enter 的入参。
type enterRequest struct {
	MapID string
}

// confirmRequest 是 challengemap_confirm_consume 的入参。
type confirmRequest struct {
	MapID   string
	Consume []consumeItem
}

// finishRequest 是 challengemap_finish 的入参。
type finishRequest struct {
	MapID      string
	FinishType int64
}

// awardRequest 是 challengemap_award 的入参。
type awardRequest struct {
	Type       int64
	MapID      string
	AwardList  []awardItem
	FinishType int64
}

// consumeItem 是客户端上报的一条前端消耗。
type consumeItem struct {
	ID  string
	Num int64
}

// awardItem 是客户端上报的一条奖励回显。
type awardItem struct {
	Type int64
	ID   string
	Num  int64
}

// parseEnter 校验 map_id 为字符串 (官方 is_string)。
func parseEnter(params map[string]any) (enterRequest, error) {
	mapID, ok := stringParam(params, "map_id")
	if !ok {
		return enterRequest{}, fail("参数出错")
	}
	return enterRequest{MapID: mapID}, nil
}

// parseConfirm 校验 map_id 与 consume_map 均为官方要求的形状。
func parseConfirm(params map[string]any) (confirmRequest, error) {
	mapID, ok := stringParam(params, "map_id")
	if !ok {
		return confirmRequest{}, fail("参数错误")
	}
	raw, exists := params["consume_map"]
	if !exists {
		return confirmRequest{}, fail("参数错误")
	}
	consume, err := parseConsumeMap(raw)
	if err != nil {
		return confirmRequest{}, fail("参数错误")
	}
	return confirmRequest{MapID: mapID, Consume: consume}, nil
}

// parseFinish 校验 map_id 与 finish_type (1 正常 / 2 快速)。
func parseFinish(params map[string]any) (finishRequest, error) {
	mapID, ok := stringParam(params, "map_id")
	if !ok {
		return finishRequest{}, fail("参数出错")
	}
	finishType, ok := intParam(params, "finish_type")
	if !ok || (finishType != 1 && finishType != 2) {
		return finishRequest{}, fail("参数出错")
	}
	return finishRequest{MapID: mapID, FinishType: finishType}, nil
}

// parseAward 校验官方 receiveChallengeAward 的五个必填参数。
// currencyVersion 是客户端货币版本, 服务端改用 dataver 单调版本, 不强制上报。
func parseAward(params map[string]any) (awardRequest, error) {
	kind, ok := intParam(params, "type")
	if !ok || (kind != 1 && kind != 2) {
		return awardRequest{}, fail("参数错误")
	}
	mapID, ok := stringParam(params, "map_id")
	if !ok {
		return awardRequest{}, fail("参数错误")
	}
	finishType, ok := intParam(params, "finish_type")
	if !ok || (finishType != 1 && finishType != 2) {
		return awardRequest{}, fail("参数错误")
	}
	raw, exists := params["award_list"]
	if !exists {
		return awardRequest{}, fail("参数错误")
	}
	list, err := parseAwardList(raw)
	if err != nil {
		return awardRequest{}, fail("参数错误")
	}
	return awardRequest{Type: kind, MapID: mapID, AwardList: list, FinishType: finishType}, nil
}

// parseCustoms 校验 challengemap_is_customs 的 map_id。
func parseCustoms(params map[string]any) (string, error) {
	mapID, ok := stringParam(params, "map_id")
	if !ok {
		return "", fail("参数出错")
	}
	return mapID, nil
}

// parseAbort 允许省略 map_id (缺省用当前进行中的副本)。
func parseAbort(params map[string]any) string {
	mapID, _ := stringParam(params, "map_id")
	return mapID
}

func stringParam(params map[string]any, key string) (string, bool) {
	value, exists := params[key]
	if !exists {
		return "", false
	}
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)
	return text, text != ""
}

// intParam 接受 JSON 数字或数字字符串 (官方 is_numeric)。
func intParam(params map[string]any, key string) (int64, bool) {
	value, exists := params[key]
	if !exists {
		return 0, false
	}
	return anyInt(value)
}

func anyInt(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		return int64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

// parseAwardList 把客户端上报的奖励列表擦成完整对象。
// 官方只接受 type 1/2/4; 这里同口径校验, 避免客户端塞未知类型进日志。
func parseAwardList(raw any) ([]awardItem, error) {
	items, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("award_list is %T", raw)
	}
	out := make([]awardItem, 0, len(items))
	for _, entry := range items {
		fields, ok := entry.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("award_list entry is %T", entry)
		}
		kind, ok := anyInt(fields["type"])
		if !ok {
			kind = 1
		}
		if kind != 1 && kind != 2 && kind != 4 {
			return nil, fmt.Errorf("award type %d", kind)
		}
		id, ok := stringValue(fields["id"])
		if !ok {
			return nil, fmt.Errorf("award id missing")
		}
		num, ok := anyInt(fields["num"])
		if !ok {
			num = 1
		}
		if num <= 0 {
			num = 1
		}
		out = append(out, awardItem{Type: kind, ID: id, Num: num})
	}
	return out, nil
}

// parseConsumeMap 兼容客户端两种形态:
//   - [{"id":"tzn01001","num":1}, ...]  (Python 单机)
//   - [["tzn01001",1], ...]              (官方 ExpendItem 展平)
//
// 嵌套的"任一满足"组会递归展开, 重复 id 后者覆盖前者。
func parseConsumeMap(raw any) ([]consumeItem, error) {
	values, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("consume_map is %T", raw)
	}
	index := map[string]int{}
	out := make([]consumeItem, 0, len(values))
	var walk func(value any) error
	walk = func(value any) error {
		switch typed := value.(type) {
		case map[string]any:
			id, ok := stringValue(typed["id"])
			if !ok {
				return fmt.Errorf("consume id missing")
			}
			num, ok := anyInt(typed["num"])
			if !ok || num <= 0 {
				num = 1
			}
			if at, exists := index[id]; exists {
				out[at].Num = num
			} else {
				index[id] = len(out)
				out = append(out, consumeItem{ID: id, Num: num})
			}
			return nil
		case []any:
			if len(typed) >= 2 {
				if id, ok := stringValue(typed[0]); ok {
					num, ok := anyInt(typed[1])
					if !ok || num <= 0 {
						num = 1
					}
					if at, exists := index[id]; exists {
						out[at].Num = num
					} else {
						index[id] = len(out)
						out = append(out, consumeItem{ID: id, Num: num})
					}
					return nil
				}
			}
			for _, child := range typed {
				if err := walk(child); err != nil {
					return err
				}
			}
			return nil
		default:
			return fmt.Errorf("consume entry is %T", value)
		}
	}
	for _, value := range values {
		if err := walk(value); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func stringValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		typed = strings.TrimSpace(typed)
		return typed, typed != ""
	case json.Number:
		return typed.String(), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	default:
		return "", false
	}
}
