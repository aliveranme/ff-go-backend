package economy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// decodeBody 解出官方请求体。Responder.Decode 已负责 FZJH03 解密与本地探针的
// 明文回退, 这里不重复协议层逻辑。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fmt.Errorf("%w: decoding body: %v", ErrInvalidRequest, err)
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// currencyDeltas 解析上行 currency 的三种写法, 并回退到单币种参数:
//
//	{"currency":{"cType":count}} / {"cType":{"value":n,"count":n}}
//	{"currency":[{"id":"cType","count":n}]}
//	{"currency":[["cType",n]]}
//	{"currency_type":"cType","count":n}
//
// 与 Python _currency_req 一致; 数字解析失败时报错, 不再静默当成 0。
func currencyDeltas(body map[string]any) ([]CurrencyDelta, error) {
	if raw, ok := body["currency"]; ok && raw != nil {
		deltas, err := deltasFromCurrency(raw)
		if err != nil {
			return nil, err
		}
		if len(deltas) > 0 {
			return deltas, nil
		}
	}

	name := stringParam(body, "currency_type", "type", "name", "cType")
	if name == "" {
		return nil, nil
	}
	amount, _, err := intParam(body, "count", "number", "num")
	if err != nil {
		return nil, err
	}
	return []CurrencyDelta{{Currency: name, Amount: amount}}, nil
}

func deltasFromCurrency(raw any) ([]CurrencyDelta, error) {
	switch typed := raw.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		out := make([]CurrencyDelta, 0, len(keys))
		for _, key := range keys {
			name := strings.TrimSpace(key)
			if name == "" {
				continue
			}
			amount, err := currencyAmount(typed[key])
			if err != nil {
				return nil, err
			}
			out = append(out, CurrencyDelta{Currency: name, Amount: amount})
		}
		return out, nil
	case []any:
		return deltasFromList(typed)
	default:
		return nil, fmt.Errorf("%w: currency must be an object or array", ErrInvalidRequest)
	}
}

func deltasFromList(list []any) ([]CurrencyDelta, error) {
	out := make([]CurrencyDelta, 0, len(list))
	for _, element := range list {
		switch typed := element.(type) {
		case map[string]any:
			name := stringParam(typed, "id", "currencyId")
			if name == "" {
				continue
			}
			amount, _, err := intParam(typed, "count", "num")
			if err != nil {
				return nil, err
			}
			out = append(out, CurrencyDelta{Currency: name, Amount: amount})
		case []any:
			if len(typed) < 2 {
				continue
			}
			name, ok := stringValue(typed[0])
			if !ok || name == "" {
				continue
			}
			amount, ok := toInt64(typed[1])
			if !ok {
				return nil, fmt.Errorf("%w: currency amount for %q is not a number", ErrInvalidRequest, name)
			}
			out = append(out, CurrencyDelta{Currency: name, Amount: amount})
		}
	}
	return out, nil
}

// currencyAmount 取对象形态的变动量: value 优先于 count, 与 Python 一致。
func currencyAmount(value any) (int64, error) {
	object, ok := value.(map[string]any)
	if !ok {
		amount, ok := toInt64(value)
		if !ok {
			return 0, fmt.Errorf("%w: currency amount is not a number", ErrInvalidRequest)
		}
		return amount, nil
	}
	for _, key := range []string{"value", "count"} {
		raw, ok := object[key]
		if !ok || raw == nil {
			continue
		}
		amount, ok := toInt64(raw)
		if !ok {
			return 0, fmt.Errorf("%w: currency %s is not a number", ErrInvalidRequest, key)
		}
		return amount, nil
	}
	return 0, nil
}

// stringParam 返回第一个非空字符串参数。
func stringParam(body map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := body[key]
		if !ok || value == nil {
			continue
		}
		if text, ok := stringValue(value); ok && text != "" {
			return text
		}
	}
	return ""
}

func stringValue(value any) (string, bool) {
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

// intParam 返回第一个存在的整数参数; present=false 表示一个都没有。
func intParam(body map[string]any, keys ...string) (value int64, present bool, err error) {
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
			return 0, true, fmt.Errorf("%w: %s is not an integer", ErrInvalidRequest, key)
		}
		return number, true, nil
	}
	return 0, false, nil
}
