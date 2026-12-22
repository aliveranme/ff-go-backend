package mapshop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// fault is an official errcode + errmsg that survives the service boundary.
// Extra fields are merged next to errcode/errmsg (the official gift endpoint
// returns `num` on a rejected daily gift, for example).
type fault struct {
	Code    int
	Message string
	Extra   map[string]any
}

func (f *fault) Error() string { return f.Message }

func failf(code int, format string, args ...any) error {
	return &fault{Code: code, Message: fmt.Sprintf(format, args...)}
}

func failExtra(code int, message string, extra map[string]any) error {
	return &fault{Code: code, Message: message, Extra: extra}
}

// decodeBody decrypts and decodes the official request body.
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, failf(1, "请求解析失败")
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, failf(1, "请求 JSON 无效")
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// paramString returns the first non-empty string among keys.
func paramString(body map[string]any, keys ...string) string {
	for _, key := range keys {
		raw, ok := body[key]
		if !ok {
			continue
		}
		switch typed := raw.(type) {
		case string:
			if text := strings.TrimSpace(typed); text != "" {
				return text
			}
		case json.Number:
			return typed.String()
		case float64:
			return strconv.FormatFloat(typed, 'f', -1, 64)
		}
	}
	return ""
}

// paramInt parses an integer among keys. present reports whether any key was
// supplied, so "null is invalid" checks match the official controllers.
func paramInt(body map[string]any, keys ...string) (value int64, present bool, err error) {
	for _, key := range keys {
		raw, ok := body[key]
		if !ok {
			continue
		}
		if raw == nil {
			return 0, true, nil
		}
		if text, ok := raw.(string); ok && strings.TrimSpace(text) == "" {
			return 0, true, nil
		}
		number, ok := asInt64(raw)
		if !ok {
			return 0, true, failf(1, "参数错误")
		}
		return number, true, nil
	}
	return 0, false, nil
}

func asInt64(raw any) (int64, bool) {
	switch typed := raw.(type) {
	case json.Number:
		value, err := typed.Int64()
		if err != nil {
			asFloat, ferr := typed.Float64()
			if ferr != nil {
				return 0, false
			}
			return int64(asFloat), true
		}
		return value, true
	case float64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case int32:
		return int64(typed), true
	case string:
		value, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, false
		}
		return value, true
	default:
		return 0, false
	}
}

func numberOr(raw any, fallback int64) int64 {
	if value, ok := asInt64(raw); ok {
		return value
	}
	return fallback
}

// stringRows converts an array of arrays into trimmed string rows. It is used
// by extension_room's `upload` (official rows are [target, place, targetFjId]).
func stringRows(raw any) ([][]string, bool) {
	rows, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([][]string, 0, len(rows))
	for _, entry := range rows {
		row, ok := entry.([]any)
		if !ok || len(row) < 3 {
			return nil, false
		}
		cells := make([]string, 0, len(row))
		for _, cell := range row {
			cells = append(cells, toString(cell))
		}
		out = append(out, cells)
	}
	return out, true
}

func objectRows(raw any) ([]map[string]any, bool) {
	rows, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]map[string]any, 0, len(rows))
	for _, entry := range rows {
		object, ok := entry.(map[string]any)
		if !ok {
			return nil, false
		}
		out = append(out, object)
	}
	return out, true
}

// stringList accepts a JSON array or a JSON-encoded array (client variants).
func stringList(raw any) []string {
	appendValue := func(value any, out []string) []string {
		text := toString(value)
		if text != "" {
			out = append(out, text)
		}
		return out
	}
	switch typed := raw.(type) {
	case nil:
		return nil
	case []any:
		out := make([]string, 0, len(typed))
		for _, value := range typed {
			out = appendValue(value, out)
		}
		return out
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return nil
		}
		if strings.HasPrefix(text, "[") {
			var values []any
			if err := json.Unmarshal([]byte(text), &values); err == nil {
				out := make([]string, 0, len(values))
				for _, value := range values {
					out = appendValue(value, out)
				}
				return out
			}
		}
		return []string{text}
	default:
		if text := toString(typed); text != "" {
			return []string{text}
		}
	}
	return nil
}

func toString(raw any) string {
	switch typed := raw.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return ""
	}
}

func parsePathInt(text string) (int64, error) {
	value, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return 0, failf(3, "请求的参数为空")
	}
	return value, nil
}
