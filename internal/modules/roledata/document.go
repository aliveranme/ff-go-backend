package roledata

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// decodeRole parses a bare role object or a [role, ...tail] document.
func decodeRole(raw []byte) (*Role, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty role document: %w", ErrUnsupportedShape)
	}

	value, err := decodeJSON(trimmed)
	if err != nil {
		return nil, fmt.Errorf("parsing role document: %w", err)
	}

	switch v := value.(type) {
	case map[string]any:
		return &Role{Doc: v}, nil
	case []any:
		if len(v) == 0 {
			return nil, fmt.Errorf("empty role array: %w", ErrUnsupportedShape)
		}
		doc, ok := v[0].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("first role array element is %T, want object: %w", v[0], ErrUnsupportedShape)
		}
		return &Role{Doc: doc, isArray: true, tail: v[1:]}, nil
	default:
		return nil, fmt.Errorf("role document is %T, want object or array: %w", value, ErrUnsupportedShape)
	}
}

func decodeJSON(raw []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("unexpected trailing JSON value")
		}
		return nil, fmt.Errorf("trailing data: %w", err)
	}
	return value, nil
}

// encode serialises the document, preserving the array wrapper and tail.
func (r *Role) encode() ([]byte, error) {
	if !r.isArray {
		return json.Marshal(r.Doc)
	}
	document := make([]any, 0, 1+len(r.tail))
	document = append(document, r.Doc)
	document = append(document, r.tail...)
	return json.Marshal(document)
}

// Int returns Doc[key] as an integer, or 0 when it is absent or not numeric.
func (r *Role) Int(key string) int64 {
	value, ok := r.Doc[key]
	if !ok {
		return 0
	}
	n, ok := asInt64(value)
	if !ok {
		return 0
	}
	return n
}

// String returns Doc[key] as a string. Numeric values are rendered as their
// decimal representation; other types yield "".
func (r *Role) String(key string) string {
	value, ok := r.Doc[key]
	if !ok {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		return ""
	}
}

// SetInt stores key as an integer JSON number, keeping full precision.
func (r *Role) SetInt(key string, value int64) {
	r.ensureDoc()
	r.Doc[key] = json.Number(strconv.FormatInt(value, 10))
}

// SetString stores key as a JSON string.
func (r *Role) SetString(key string, value string) {
	r.ensureDoc()
	r.Doc[key] = value
}

func (r *Role) ensureDoc() {
	if r.Doc == nil {
		r.Doc = make(map[string]any)
	}
}

// asInt64 converts numbers, numeric strings, and integral float64 values to
// int64 without losing precision for json.Number.
func asInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case json.Number:
		return numberToInt64(v)
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return 0, false
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, true
		}
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return 0, false
		}
		return floatToInt64(f)
	case float64:
		return floatToInt64(v)
	case int:
		return int64(v), true
	case int64:
		return v, true
	case int32:
		return int64(v), true
	default:
		return 0, false
	}
}

func numberToInt64(n json.Number) (int64, bool) {
	if i, err := n.Int64(); err == nil {
		return i, true
	}
	f, err := n.Float64()
	if err != nil {
		return 0, false
	}
	return floatToInt64(f)
}

func floatToInt64(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f < math.MinInt64 || f > math.MaxInt64 {
		return 0, false
	}
	i := int64(f)
	if float64(i) != f {
		return 0, false
	}
	return i, true
}

// intNumber stores an integer using the JSON representation of old when it was
// a numeric string, so item stacks keep their original field types.
func intNumber(old any, value int64) any {
	if _, ok := old.(string); ok {
		return strconv.FormatInt(value, 10)
	}
	return json.Number(strconv.FormatInt(value, 10))
}
