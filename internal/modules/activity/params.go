package activity

import (
	"strconv"
	"strings"
)

// strParam 取第一个非空字符串参数（同名键按调用方给的顺序探测）。
func strParam(params map[string]any, keys ...string) string {
	for _, key := range keys {
		v, ok := params[key]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case string:
			if strings.TrimSpace(t) != "" {
				return strings.TrimSpace(t)
			}
		case float64:
			return strconv.FormatInt(int64(t), 10)
		case int64:
			return strconv.FormatInt(t, 10)
		case int:
			return strconv.Itoa(t)
		}
	}
	return ""
}

// intParam 取第一个可解析的整数参数；缺省或非法时返回 def。
func intParam(params map[string]any, def int64, keys ...string) int64 {
	for _, key := range keys {
		v, ok := params[key]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case float64:
			return int64(t)
		case int64:
			return t
		case int:
			return int64(t)
		case jsonNumber:
			n, err := t.Int64()
			if err == nil {
				return n
			}
		case string:
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			if n, err := strconv.ParseInt(t, 10, 64); err == nil {
				return n
			}
			if f, err := strconv.ParseFloat(t, 64); err == nil {
				return int64(f)
			}
		}
	}
	return def
}

// floatParam 取第一个可解析的浮点参数。
func floatParam(params map[string]any, def float64, keys ...string) float64 {
	for _, key := range keys {
		v, ok := params[key]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case float64:
			return t
		case int64:
			return float64(t)
		case int:
			return float64(t)
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
				return f
			}
		}
	}
	return def
}

// listParam 取数组参数。
func listParam(params map[string]any, key string) []any {
	v, ok := params[key]
	if !ok {
		return nil
	}
	if list, ok := v.([]any); ok {
		return list
	}
	return []any{v}
}

// intList 把数组参数转成整数列表。
func intList(params map[string]any, key string) []int64 {
	raw := listParam(params, key)
	out := make([]int64, 0, len(raw))
	for _, entry := range raw {
		out = append(out, number(entry))
	}
	return out
}

// stringList 把数组参数转成字符串列表。
func stringList(params map[string]any, key string) []string {
	raw := listParam(params, key)
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		if s, ok := entry.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// jsonNumber 兼容 encoding/json 的 UseNumber 解码结果。
type jsonNumber interface{ Int64() (int64, error) }
