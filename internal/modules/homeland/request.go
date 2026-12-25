package homeland

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// decodeBody decrypts and decodes the official request body.
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("homeland: decoding request: %w", err)
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fmt.Errorf("homeland: decoding body: %w", err)
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

func stringParam(body map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := body[key]
		if !ok || value == nil {
			continue
		}
		if text := valueString(value); text != "" {
			return text
		}
	}
	return ""
}

func intParam(body map[string]any, keys ...string) (int64, bool, error) {
	for _, key := range keys {
		raw, ok := body[key]
		if !ok || raw == nil {
			continue
		}
		if text, ok := raw.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		number, ok := toInt64(raw)
		if !ok {
			return 0, true, fmt.Errorf("homeland: %s is not a number: %v", key, raw)
		}
		return number, true, nil
	}
	return 0, false, nil
}

func floatParam(body map[string]any, keys ...string) (float64, bool) {
	for _, key := range keys {
		raw, ok := body[key]
		if !ok || raw == nil {
			continue
		}
		if number, ok := toFloat64(raw); ok {
			return number, true
		}
	}
	return 0, false
}

// objectParam returns an object parameter, decoding a JSON string when the
// client sent the value serialized.
func objectParam(body map[string]any, key string) map[string]any {
	raw, ok := body[key]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case map[string]any:
		return typed
	case string:
		decoder := json.NewDecoder(strings.NewReader(typed))
		decoder.UseNumber()
		var decoded map[string]any
		if err := decoder.Decode(&decoded); err == nil {
			return decoded
		}
	}
	return nil
}

// objectListParam returns an array of objects, accepting a JSON string or a
// single object for older clients.
func objectListParam(body map[string]any, key string) []map[string]any {
	raw, ok := body[key]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []any:
		return convertObjectList(typed)
	case []map[string]any:
		return typed
	case map[string]any:
		return []map[string]any{typed}
	case string:
		decoder := json.NewDecoder(strings.NewReader(typed))
		decoder.UseNumber()
		var decoded []any
		if err := decoder.Decode(&decoded); err == nil {
			return convertObjectList(decoded)
		}
		var object map[string]any
		decoder = json.NewDecoder(strings.NewReader(typed))
		decoder.UseNumber()
		if err := decoder.Decode(&object); err == nil {
			return []map[string]any{object}
		}
	}
	return nil
}

func stringMatrixParam(body map[string]any, key string) [][]string {
	raw, ok := body[key]
	if !ok || raw == nil {
		return nil
	}
	if text, ok := raw.(string); ok {
		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.UseNumber()
		var decoded []any
		if err := decoder.Decode(&decoded); err == nil {
			raw = decoded
		}
	}
	rows, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([][]string, 0, len(rows))
	for _, row := range rows {
		cells, ok := row.([]any)
		if !ok {
			continue
		}
		line := make([]string, 0, len(cells))
		for _, cell := range cells {
			line = append(line, strings.TrimSpace(valueString(cell)))
		}
		out = append(out, line)
	}
	return out
}

func convertObjectList(rows []any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if object, ok := row.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

func intListParam(body map[string]any, key string) []int64 {
	raw, ok := body[key]
	if !ok || raw == nil {
		return nil
	}
	appendValue := func(value any, out []int64) []int64 {
		if n, ok := toInt64(value); ok {
			return append(out, n)
		}
		return out
	}
	switch typed := raw.(type) {
	case []any:
		out := make([]int64, 0, len(typed))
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
			decoder := json.NewDecoder(strings.NewReader(text))
			decoder.UseNumber()
			var decoded []any
			if err := decoder.Decode(&decoded); err == nil {
				out := make([]int64, 0, len(decoded))
				for _, value := range decoded {
					out = appendValue(value, out)
				}
				return out
			}
		}
		out := make([]int64, 0)
		for _, part := range strings.Split(text, ",") {
			if n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil {
				out = append(out, n)
			}
		}
		return out
	default:
		if n, ok := toInt64(raw); ok {
			return []int64{n}
		}
	}
	return nil
}

// locMarkParam reads loc_mark as an int array (the client sends an array or a
// JSON-encoded array).
func locMarkParam(body map[string]any) []int64 {
	if values := intListParam(body, "loc_mark"); len(values) > 0 {
		return values
	}
	return intListParam(body, "locMark")
}

func parseInt64(text string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(text), 10, 64)
}
