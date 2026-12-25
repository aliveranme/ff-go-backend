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

func (d *roleDocument) setUserID(userID int64) error {
	if userID <= 0 {
		return nil
	}
	encoded, err := json.Marshal(userID)
	if err != nil {
		return err
	}
	d.fields["userid"] = encoded
	return nil
}

func (d *roleDocument) withPrimeryKey(key string, userID int64) ([]byte, error) {
	encodedKey, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	fields := make(map[string]json.RawMessage, len(d.fields)+2)
	for k, v := range d.fields {
		fields[k] = v
	}
	if userID > 0 {
		encoded, err := json.Marshal(userID)
		if err != nil {
			return nil, err
		}
		fields["userid"] = encoded
	}
	fields["primeryKey"] = encodedKey
	copy := *d
	copy.fields = fields
	return copy.encode()
}

// NormalizeRoleDocumentUserID makes the server-assigned userid authoritative in
// a stored role document. This keeps multi-tenant save ownership consistent
// for imported or legacy documents whose first element lacks a userid.
func NormalizeRoleDocumentUserID(doc []byte, userID int64) ([]byte, error) {
	if userID <= 0 {
		return doc, nil
	}
	parsed, err := decodeRoleDocument(doc)
	if err != nil {
		return nil, err
	}
	if existing := parsed.userID(); existing > 0 && existing != userID {
		return nil, fmt.Errorf("role document userid %d does not match assigned userid %d", existing, userID)
	}
	if err := parsed.setUserID(userID); err != nil {
		return nil, err
	}
	return parsed.encode()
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
	// 改名标记由 account.update_username 写入，客户端上传时本地 Role 里仍是旧值。
	"isChangeName",
	// 观影堂/面具/官职等 miscsystems 权威状态。
	"_misc",
	// 师门/任务/商店货币由服务端结算写入角色档；客户端只刷新展示，
	// 上传存档时必须保留服务端余额，防止旧客户端存档把贡献点清零。
	"gongxiandian", "gbpoint", "sgbpoint",
	"bmaterials1", "bmaterials2", "bmaterials3",
	"bmaterials4", "bmaterials5", "bmaterials6",
	"reputation", "renown", "donate", "prestige", "canghuangling",
	// 梦境/陪练服务端结算的货币与醒梦进度：官方存在 userid 绑定库或 WakingDream
	// 模块, 客户端上传的旧档不能把它们清零或回滚。
	"dreamCoins", "dreamYiYu", "ningshendan",
	"wakingPoint", "maxFloor",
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
	if err := d.mergeHomelandBinding(previous); err != nil {
		return err
	}
	if err := d.mergeInheritFlags(previous); err != nil {
		return err
	}
	var savedVersion, uploadedVersion int64
	if json.Unmarshal(previous["currencyVersion"], &savedVersion) == nil &&
		(json.Unmarshal(d.fields["currencyVersion"], &uploadedVersion) != nil || savedVersion > uploadedVersion) {
		d.fields["currencyVersion"] = previous["currencyVersion"]
	}
	return nil
}

// mergeHomelandBinding keeps the server-authoritative deed/plot fields inside
// Homeland.fq when a stale client save is uploaded. Homeland also carries
// client-facing display fields, so only the binding subfields are preserved.
func (d *roleDocument) mergeHomelandBinding(previous map[string]json.RawMessage) error {
	prevRaw, ok := previous["Homeland"]
	if !ok || len(prevRaw) == 0 {
		return nil
	}
	curRaw, hasCur := d.fields["Homeland"]
	if !hasCur || len(curRaw) == 0 {
		d.fields["Homeland"] = prevRaw
		return nil
	}
	var prevDoc, curDoc map[string]json.RawMessage
	if err := json.Unmarshal(prevRaw, &prevDoc); err != nil || prevDoc == nil {
		return nil
	}
	if err := json.Unmarshal(curRaw, &curDoc); err != nil || curDoc == nil {
		return nil
	}
	var prevFQ, curFQ map[string]json.RawMessage
	if raw, ok := prevDoc["fq"]; ok {
		_ = json.Unmarshal(raw, &prevFQ)
	}
	if len(prevFQ) == 0 {
		return nil
	}
	if raw, ok := curDoc["fq"]; ok {
		_ = json.Unmarshal(raw, &curFQ)
	}
	if curFQ == nil {
		curFQ = map[string]json.RawMessage{}
	}
	for _, key := range []string{"dpId", "location", "isbind", "status", "mid", "fqId", "name", "loc_mark"} {
		if value, ok := prevFQ[key]; ok {
			curFQ[key] = value
		}
	}
	fqRaw, err := json.Marshal(curFQ)
	if err != nil {
		return err
	}
	curDoc["fq"] = fqRaw
	docRaw, err := json.Marshal(curDoc)
	if err != nil {
		return err
	}
	d.fields["Homeland"] = docRaw
	return nil
}


// mergeInheritFlags keeps server-completed homeland guide progress even when a
// stale client save uploads the pre-guide value. Other inherit flags remain
// client-authoritative.
func (d *roleDocument) mergeInheritFlags(previous map[string]json.RawMessage) error {
	prevRaw, ok := previous["_inherit_flags"]
	if !ok || len(prevRaw) == 0 {
		return nil
	}
	curRaw, hasCur := d.fields["_inherit_flags"]
	if !hasCur || len(curRaw) == 0 {
		d.fields["_inherit_flags"] = prevRaw
		return nil
	}
	var prevFlags, curFlags map[string]any
	if json.Unmarshal(prevRaw, &prevFlags) != nil || prevFlags == nil {
		return nil
	}
	if json.Unmarshal(curRaw, &curFlags) != nil || curFlags == nil {
		return nil
	}
	toNum := func(v any) float64 {
		switch n := v.(type) {
		case float64:
			return n
		case string:
			f, _ := strconv.ParseFloat(n, 64)
			return f
		}
		return 0
	}
	if prevValue, ok := prevFlags["家园引导"]; ok && toNum(prevValue) > toNum(curFlags["家园引导"]) {
		curFlags["家园引导"] = prevValue
	}
	encoded, err := json.Marshal(curFlags)
	if err != nil {
		return err
	}
	d.fields["_inherit_flags"] = encoded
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
