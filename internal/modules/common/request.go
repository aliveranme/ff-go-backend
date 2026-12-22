package common

import (
	"encoding/json"
	"strconv"
	"strings"
)

// textParam 依次取第一个非空字符串参数。
func textParam(params map[string]any, names ...string) string {
	for _, name := range names {
		value, ok := params[name]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if trimmed := strings.TrimSpace(typed); trimmed != "" {
				return trimmed
			}
		case json.Number:
			if trimmed := strings.TrimSpace(typed.String()); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

// numberParam 依次取第一个可用整数; 客户端会把数字写成字符串。
func numberParam(params map[string]any, names ...string) (int64, bool) {
	for _, name := range names {
		value, ok := params[name]
		if !ok || value == nil {
			continue
		}
		if number, ok := toInt64(value); ok {
			return number, true
		}
	}
	return 0, false
}

// toInt64 把官方客户端常见的数字形态归一为 int64。
func toInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case int32:
		return int64(typed), true
	case float64:
		if typed != float64(int64(typed)) {
			return 0, false
		}
		return int64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return parsed, true
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0, false
		}
		parsed, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	}
	return 0, false
}

// positiveParam 取正数; 缺失/非数/非正都返回 false。
func positiveParam(params map[string]any, names ...string) (int64, bool) {
	value, ok := numberParam(params, names...)
	if !ok || value <= 0 {
		return 0, false
	}
	return value, true
}

// boolish 认 Y/true/1 三种开关写法。
func boolish(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "y", "yes", "true", "1", "on":
			return true
		}
	case json.Number:
		return typed.String() == "1"
	case float64:
		return typed == 1
	case int:
		return typed == 1
	case int64:
		return typed == 1
	}
	return false
}

// boundedID 校验配置里的 id 形态, 防止把任意长文本写进状态。
func boundedID(id string, max int) string {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || len(trimmed) > max {
		return ""
	}
	for _, r := range trimmed {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '_', r == '-', r == '.':
		default:
			return ""
		}
	}
	return trimmed
}
