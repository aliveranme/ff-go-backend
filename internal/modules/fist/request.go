package fist

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// decodeBody 解出官方请求体。Responder.Decode 负责 FZJH03 解密 (以及本地探针的
// 明文回退); 空正文视为空对象。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, failf(codeBusiness, ErrInvalidRequest, "请求解密失败")
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, failf(codeBusiness, ErrInvalidRequest, "请求参数格式错误")
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// stringParam 返回第一个非空字符串参数 (数字按十进制字符串处理)。
func stringParam(body map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := body[key]
		if !ok {
			continue
		}
		if text := strings.TrimSpace(asString(value)); text != "" {
			return text
		}
	}
	return ""
}

// intParam 返回第一个可解析的整数参数。
func intParam(body map[string]any, keys ...string) (int64, bool) {
	for _, key := range keys {
		value, ok := body[key]
		if !ok {
			continue
		}
		if number, ok := toInt64(value); ok {
			return number, true
		}
	}
	return 0, false
}

// stringList 把 addFlags/deleteFlags 归一成字符串列表。
// 客户端发数组; 地图事件/探针可能发 "a;b"、"a,b" 或 "a|b"。
func stringList(body map[string]any, key string) []string {
	value, ok := body[key]
	if !ok || value == nil {
		return nil
	}
	if list, ok := value.([]any); ok {
		out := make([]string, 0, len(list))
		for _, item := range list {
			if text := strings.TrimSpace(asString(item)); text != "" {
				out = append(out, text)
			}
		}
		return out
	}
	text := strings.TrimSpace(asString(value))
	if text == "" {
		return nil
	}
	for _, separator := range []string{";", ",", "|"} {
		if strings.Contains(text, separator) {
			parts := strings.Split(text, separator)
			out := make([]string, 0, len(parts))
			for _, part := range parts {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					out = append(out, trimmed)
				}
			}
			return out
		}
	}
	return []string{text}
}

func asString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(v, 10)
	case int:
		return strconv.Itoa(v)
	case bool:
		if v {
			return "1"
		}
		return "0"
	default:
		return ""
	}
}

// toInt64 把 JSON 数字 (json.Number/float64) 与数字字符串转成整数。
func toInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case json.Number:
		if number, err := v.Int64(); err == nil {
			return number, true
		}
		if f, err := v.Float64(); err == nil {
			return floatToInt64(f)
		}
	case float64:
		return floatToInt64(v)
	case float32:
		return floatToInt64(float64(v))
	case int:
		return int64(v), true
	case int64:
		return v, true
	case int32:
		return int64(v), true
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return 0, false
		}
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number, true
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return floatToInt64(f)
		}
	}
	return 0, false
}

func floatToInt64(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f < math.MinInt64 || f > math.MaxInt64 {
		return 0, false
	}
	number := int64(f)
	if float64(number) != f {
		return 0, false
	}
	return number, true
}

// intValue 读取角色档里的整数字段; 缺失或非整数时 ok=false。
func intValue(role *roledata.Role, key string) (int64, bool) {
	if role == nil {
		return 0, false
	}
	value, exists := role.Doc[key]
	if !exists || value == nil {
		return 0, false
	}
	number, ok := toInt64(value)
	return number, ok
}

func sortStrings(values []string) { sort.Strings(values) }

func requireIntParam(body map[string]any, keys ...string) (int64, error) {
	if number, ok := intParam(body, keys...); ok {
		return number, nil
	}
	return 0, failf(codeBusiness, ErrInvalidRequest, "参数异常")
}

func requireStringParam(body map[string]any, keys ...string) (string, error) {
	if text := stringParam(body, keys...); text != "" {
		return text, nil
	}
	return "", failf(codeBusiness, ErrInvalidRequest, "参数异常")
}
