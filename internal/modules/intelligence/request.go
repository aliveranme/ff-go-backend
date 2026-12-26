package intelligence

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// uploadRequest 是 upload_intelligence_data 的入参, 形状对应客户端
// IntelligenceManager:getIntelligenceList 的 errcode==2 分支。
type uploadRequest struct {
	Intelligence []string
	Techniques   []string
	CurrencyType int64
	Price        int64
}

// readRequest 是 read_intelligence 的入参。
type readRequest struct {
	ID   string
	Type int64
}

// parseUpload 复现官方 uploadIntelligenceData 的形状校验:
// 两个 list 必须是数组, currency_type/price 必须是数字且非负,
// 且不能同时为空 (否则没有可卖的内容)。
func parseUpload(params map[string]any) (uploadRequest, error) {
	intelligence, err := idList(params, "intelligence_list")
	if err != nil {
		return uploadRequest{}, fail(codeBusiness, "参数错误")
	}
	techniques, err := idList(params, "technique_list")
	if err != nil {
		return uploadRequest{}, fail(codeBusiness, "参数错误")
	}
	currencyType, ok := intParam(params, "currency_type")
	if !ok || currencyType < 1 || currencyType > 3 {
		return uploadRequest{}, fail(codeBusiness, "参数错误")
	}
	price, ok := intParam(params, "price")
	if !ok || price <= 0 {
		return uploadRequest{}, fail(codeBusiness, "参数错误")
	}
	if len(intelligence) == 0 && len(techniques) == 0 {
		return uploadRequest{}, fail(codeBusiness, "参数错误")
	}
	return uploadRequest{
		Intelligence: intelligence,
		Techniques:   techniques,
		CurrencyType: currencyType,
		Price:        price,
	}, nil
}

// parseRead 复现官方 readIntelligence 的 is_string/is_numeric 校验。
// intelligence_id 必须是字符串 (客户端 Intelligence:getId 返回 tostring(id))。
func parseRead(params map[string]any) (readRequest, error) {
	raw, ok := params["intelligence_id"].(string)
	if !ok {
		return readRequest{}, fail(codeBusiness, "参数错误")
	}
	id := strings.TrimSpace(raw)
	if id == "" {
		return readRequest{}, fail(codeBusiness, "参数错误")
	}
	readType, ok := intParam(params, "intelligence_type")
	if !ok {
		return readRequest{}, fail(codeBusiness, "参数错误")
	}
	return readRequest{ID: id, Type: readType}, nil
}

// parseDeleteBought 复现官方 in_array($type, array(1,2)) 的校验:
// 1 删普通情报, 2 删技巧类情报 (3 非法)。
func parseDeleteBought(params map[string]any) (int64, error) {
	kind, ok := intParam(params, "type")
	if !ok || (kind != 1 && kind != 2) {
		return 0, fail(codeBusiness, "参数错误")
	}
	return kind, nil
}

// idList 读取一个 id 数组; 缺失/非数组时返回错误 (官方 is_array)。
func idList(params map[string]any, key string) ([]string, error) {
	value, exists := params[key]
	if !exists {
		return nil, fmt.Errorf("%s missing", key)
	}
	entries, ok := value.([]any)
	if !ok {
		// PHP 的 is_array({}) 为真: 客户端空 Lua 表也可能编码成 {}。
		if object, isObject := value.(map[string]any); isObject && len(object) == 0 {
			return []string{}, nil
		}
		return nil, fmt.Errorf("%s is %T", key, value)
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		id, ok := idValue(entry)
		if !ok {
			return nil, fmt.Errorf("%s entry is %T", key, entry)
		}
		out = append(out, id)
	}
	return dedupeIDs(out), nil
}

// idValue 把客户端上报的 id 归一成字符串; 客户端 Lua 发送的是字符串 id,
// 少量脚本/测试会上报数字, 两者都接受。
func idValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		typed = strings.TrimSpace(typed)
		return typed, typed != ""
	case json.Number:
		text := strings.TrimSpace(typed.String())
		return text, text != ""
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return "", false
		}
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	default:
		return "", false
	}
}

// intParam 接受 JSON 数字或数字字符串 (官方 is_numeric), 但只收整数。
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
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || math.Trunc(typed) != typed {
			return 0, false
		}
		return int64(typed), true
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}
