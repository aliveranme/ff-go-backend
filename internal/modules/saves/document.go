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
		if fields == nil {
			return nil, fmt.Errorf("first element is not an object")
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
	copy := *d
	copy.fields = fields
	return copy.encode()
}

// serverOwnedFields are the role-document fields written by server modules.
// A client upload may rewrite the playable save, but it must never erase or
// forge receipts/ledgers/state kept under these keys.
var serverOwnedFields = []string{
	"_groupfight", "_biwu", "_fight", "_battle",
	"_shop", "_homeland", "_miscextra", "_economy", "_economyGrants",
	"_account", "_dailyMiscState", "_activity", "_anniversaryLogin",
	"_challengemap", "_anecdote", "_common", "_contentFill", "_dreamworld",
	"_fist", "_festivalState", "_hangup", "_inheritskin", "_intelligence",
	"_lucky", "_mapshop", "_itemRecycle", "_selfskill", "_tasksystem", "_map",
	"_zhenpinge", "_meridian", "_teacherBuild", "_mailbox", "_mailboxClaims",
	"_payments", "_recharge",
}

func (d *roleDocument) mergeServerFields(stored []byte) error {
	var previous map[string]json.RawMessage
	if len(stored) > 0 {
		doc, err := decodeRoleDocument(stored)
		if err != nil {
			return fmt.Errorf("saves: decoding stored role before upload: %w", err)
		}
		previous = doc.fields
	}
	for _, key := range serverOwnedFields {
		if field, ok := previous[key]; ok {
			d.fields[key] = field
		} else {
			delete(d.fields, key)
		}
	}
	var savedVersion, uploadedVersion int64
	if json.Unmarshal(previous["currencyVersion"], &savedVersion) == nil &&
		(json.Unmarshal(d.fields["currencyVersion"], &uploadedVersion) != nil || savedVersion > uploadedVersion) {
		d.fields["currencyVersion"] = previous["currencyVersion"]
	}
	return nil
}

func (d *roleDocument) encode() ([]byte, error) {
	first, err := json.Marshal(d.fields)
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
