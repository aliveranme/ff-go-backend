package saves

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

func timeNow() time.Time { return time.Now() }

func now() float64 { return float64(timeNow().UnixNano()) / 1e9 }

// roleDocument 保留原始 JSON 数字/字段，只在下载时注入 primeryKey。
type roleDocument struct {
	isArray bool
	array   []json.RawMessage
	fields  map[string]json.RawMessage
}

func decodeRoleDocument(raw []byte) (*roleDocument, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty document")
	}
	switch trimmed[0] {
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return nil, err
		}
		if len(arr) == 0 {
			return nil, fmt.Errorf("empty role array")
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(arr[0], &fields); err != nil {
			return nil, fmt.Errorf("first element is not an object: %w", err)
		}
		return &roleDocument{isArray: true, array: arr, fields: fields}, nil
	case '{':
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &fields); err != nil {
			return nil, err
		}
		return &roleDocument{fields: fields}, nil
	default:
		return nil, fmt.Errorf("role document must be an object or array")
	}
}

func (d *roleDocument) userID() int64 {
	raw, ok := d.fields["userid"]
	if !ok {
		return 0
	}
	var asInt int64
	if err := json.Unmarshal(raw, &asInt); err == nil {
		return asInt
	}
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		n, _ := strconv.ParseInt(asString, 10, 64)
		return n
	}
	return 0
}

func (d *roleDocument) withPrimeryKey(key string) ([]byte, error) {
	encodedKey, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	fields := make(map[string]json.RawMessage, len(d.fields)+1)
	for k, v := range d.fields {
		fields[k] = v
	}
	fields["primeryKey"] = encodedKey

	first, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	if !d.isArray {
		return first, nil
	}
	out := make([]json.RawMessage, 0, len(d.array))
	out = append(out, first)
	out = append(out, d.array[1:]...)
	return json.Marshal(out)
}
