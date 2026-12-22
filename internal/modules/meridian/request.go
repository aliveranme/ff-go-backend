package meridian

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// decodeBody decrypts and decodes the official request body. Responder.Decode
// already handles FZJH03 and the plaintext probe fallback.
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("meridian: decoding request: %w", err)
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fmt.Errorf("meridian: decoding body: %w", err)
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// stringParam returns the first non-empty string parameter.
func stringParam(body map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := body[key]
		if !ok || value == nil {
			continue
		}
		if text, ok := stringOf(value); ok && text != "" {
			return text
		}
	}
	return ""
}

// intParam returns the first integer parameter; present reports whether any
// candidate existed.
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
			return 0, true, fmt.Errorf("meridian: %s is not a number: %v", key, raw)
		}
		return number, true, nil
	}
	return 0, false, nil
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

// costMap converts a {itemId: count} request object into ordered costs.
func costMap(body map[string]any, key string) ([]Cost, bool) {
	raw, ok := body[key].(map[string]any)
	if !ok || len(raw) == 0 {
		return nil, false
	}
	out := make([]Cost, 0, len(raw))
	for id, value := range raw {
		amount, ok := numberToInt64(value)
		if !ok {
			return nil, false
		}
		out = append(out, Cost{ID: id, Amount: amount})
	}
	return out, true
}

func stringOf(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed), true
	case json.Number:
		return typed.String(), true
	case float64:
		return fmt.Sprintf("%v", typed), true
	case int:
		return fmt.Sprintf("%d", typed), true
	case int64:
		return fmt.Sprintf("%d", typed), true
	default:
		return "", false
	}
}
