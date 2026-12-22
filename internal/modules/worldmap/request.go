package worldmap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// fault is an official errcode + errmsg that survives the service boundary.
type fault struct {
	Code    int
	Message string
}

func (f *fault) Error() string { return f.Message }

func failf(code int, format string, args ...any) error {
	return &fault{Code: code, Message: fmt.Sprintf(format, args...)}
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

// paramString returns the first non-empty trimmed string among keys.
func paramString(body map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(stringValue(body[key])); value != "" {
			return value
		}
	}
	return ""
}

// paramInt parses an integer among keys. present reports whether the key was
// supplied, so "null/absent is invalid" checks match the official controller.
func paramInt(body map[string]any, keys ...string) (value int64, present bool, err error) {
	for _, key := range keys {
		raw, ok := body[key]
		if !ok || raw == nil {
			continue
		}
		present = true
		n, ok := intValue(raw)
		if !ok {
			return 0, true, failf(1, "参数错误")
		}
		return n, true, nil
	}
	return 0, false, nil
}

// numericString mirrors PHP is_numeric for ids sent as strings/numbers.
func numericString(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	_, ok := intValue(value)
	return ok
}
