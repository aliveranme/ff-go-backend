package miscsystems

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// decodeBody 解密并解析官方请求体；空体返回空对象。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("miscsystems: decoding request: %w", err)
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		// 官方 settle_overdue_fond_dream 允许数组体；数组体按空参数处理即可。
		var probe any
		if json.Unmarshal(plain, &probe) == nil {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("miscsystems: decoding body: %w", err)
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// stringParam 返回第一个非空字符串参数。
func stringParam(body map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := body[key]
		if !ok || value == nil {
			continue
		}
		if text, ok := stringOf(value); ok {
			text = strings.TrimSpace(text)
			if text != "" {
				return text
			}
		}
	}
	return ""
}

// intParam 返回第一个整数参数；present 表示参数存在。
func intParam(body map[string]any, keys ...string) (value int64, present bool, err error) {
	for _, key := range keys {
		raw, ok := body[key]
		if !ok || raw == nil {
			continue
		}
		if text, ok := raw.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		number, ok := numberToInt64(raw)
		if !ok {
			return 0, true, fmt.Errorf("miscsystems: %s is not a number: %v", key, raw)
		}
		return number, true, nil
	}
	return 0, false, nil
}

// paramPairs 把官方 params 数组 [[type, amount], ...] 解析成二元组。
func paramPairs(raw any) ([][2]int64, bool) {
	list, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([][2]int64, 0, len(list))
	for _, entry := range list {
		pair, ok := entry.([]any)
		if !ok || len(pair) < 2 {
			return nil, false
		}
		kind, ok := numberToInt64(pair[0])
		if !ok {
			return nil, false
		}
		amount, ok := numberToInt64(pair[1])
		if !ok {
			return nil, false
		}
		out = append(out, [2]int64{kind, amount})
	}
	return out, true
}

func stringOf(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case json.Number:
		return typed.String(), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	default:
		return "", false
	}
}

func numberToInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		if number, err := typed.Int64(); err == nil {
			return number, true
		}
		float, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		return int64(float), true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		number, err := strconv.ParseInt(text, 10, 64)
		if err == nil {
			return number, true
		}
		float, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return 0, false
		}
		return int64(float), true
	case float64:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case int32:
		return int64(typed), true
	default:
		return 0, false
	}
}
