package saves

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

func timeNow() time.Time { return time.Now() }

func now() float64 { return float64(timeNow().UnixNano()) / 1e9 }

// roleDocument 保留原始 JSON 数字/字段，只在下载时注入 primeryKey。
type roleDocument struct {
	isArray bool
	array   []json.RawMessage
	fields  map[string]json.RawMessage
}

// repairLuaEscapes fixes the Lua JSON encoder's single-quote escape (\').
// JSON does not allow that escape, so a save containing an apostrophe (for
// example an error message) would otherwise fail to decode and leave the live
// save stuck on the old value.
func repairLuaEscapes(raw []byte) []byte {
	if bytes.Contains(raw, []byte(`\'`)) {
		return bytes.ReplaceAll(raw, []byte(`\'`), []byte(`'`))
	}
	return raw
}

// RoleDocumentFingerprint identifies a client role document ignoring the
// server-assigned userid and primeryKey, for idempotent role creation (-3).
func RoleDocumentFingerprint(raw []byte) (string, error) {
	trimmed := bytes.TrimSpace(repairLuaEscapes(raw))
	if len(trimmed) == 0 {
		return "", fmt.Errorf("empty role document")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", fmt.Errorf("invalid role JSON: %w", err)
	}
	var role map[string]any
	switch typed := value.(type) {
	case map[string]any:
		role = typed
	case []any:
		if len(typed) == 0 {
			return "", fmt.Errorf("empty role array")
		}
		first, ok := typed[0].(map[string]any)
		if !ok {
			return "", fmt.Errorf("role array head is not an object")
		}
		role = first
	default:
		return "", fmt.Errorf("role document must be an object or array")
	}
	delete(role, "userid")
	delete(role, "primeryKey")
	canonical, err := json.Marshal(role)
	if err != nil {
		return "", fmt.Errorf("encoding fingerprint: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func decodeRoleDocument(raw []byte) (*roleDocument, error) {
	trimmed := bytes.TrimSpace(repairLuaEscapes(raw))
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

func (d *roleDocument) stringField(key string) string {
	raw, ok := d.fields[key]
	if !ok {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return ""
	}
	return text
}

// setInt 写入一个顶层整数字段（例如钱包投影 yuanbao）。
func (d *roleDocument) setInt(key string, value int64) {
	if d.fields == nil {
		d.fields = map[string]json.RawMessage{}
	}
	d.fields[key] = json.RawMessage(strconv.FormatInt(value, 10))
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
	return d.withPrimeryKeyAndReceipt(key, userID, "")
}

func (d *roleDocument) withImportReceipt(key string, userID int64, receipt string) ([]byte, error) {
	return d.withPrimeryKeyAndReceipt(key, userID, receipt)
}

func (d *roleDocument) withPrimeryKeyAndReceipt(key string, userID int64, receipt string) ([]byte, error) {
	encodedKey, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	fields := make(map[string]json.RawMessage, len(d.fields)+3)
	for k, v := range d.fields {
		fields[k] = v
	}
	// Keep a document's existing display userid; only inject the server id when
	// the save does not carry one yet.
	if userID > 0 && d.userID() <= 0 {
		encoded, err := json.Marshal(userID)
		if err != nil {
			return nil, err
		}
		fields["userid"] = encoded
	}
	fields["primeryKey"] = encodedKey
	if receipt != "" {
		encodedReceipt, err := json.Marshal(receipt)
		if err != nil {
			return nil, err
		}
		fields["m_fzImportReceipt"] = encodedReceipt
	}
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

// roleNumAbsMax / roleNumCaps mirror fz_api/role_data.py sanitize_numbers:
// non-finite values become 0 and large values clamp to per-field caps so
// neither Lua nor JSON clients ever receive NaN/Infinity/overflowing numbers.
const roleNumAbsMax = 1e12

var roleNumCaps = map[string]float64{
	"打坐读书加速倍率":        10000,
	"decorativeLimit": 10000,
	"neili":           1e9, "neiliMax": 1e9, "neiLiLimit": 1e9,
	"qi": 1e9, "qiMax": 1e9, "jing": 1e9, "jingMax": 1e9,
	"tili": 1e12, "tiliMax": 1e12,
	"feelPoint": 1e12, "characterPoint": 1e12, "accpoint": 1e12,
}

func roleNumCap(key string) float64 {
	if cap, ok := roleNumCaps[key]; ok {
		return cap
	}
	return roleNumAbsMax
}

func cappedNumber(value float64) json.Number {
	if value < 0 {
		return json.Number("-" + strconv.FormatFloat(-value, 'f', 0, 64))
	}
	return json.Number(strconv.FormatFloat(value, 'f', 0, 64))
}

func sanitizeNumberValue(value any, key string) (any, int) {
	number, ok := value.(json.Number)
	if !ok {
		return value, 0
	}
	parsed, err := strconv.ParseFloat(number.String(), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return json.Number("0"), 1
	}
	cap := roleNumCap(key)
	if math.Abs(parsed) > cap {
		return cappedNumber(math.Copysign(cap, parsed)), 1
	}
	return number, 0
}

func sanitizeNumbers(value any, key string) (any, int) {
	switch typed := value.(type) {
	case map[string]any:
		changed := 0
		for k, v := range typed {
			next, n := sanitizeNumbers(v, k)
			typed[k] = next
			changed += n
		}
		return typed, changed
	case []any:
		changed := 0
		for i, v := range typed {
			next, n := sanitizeNumbers(v, key)
			typed[i] = next
			changed += n
		}
		return typed, changed
	default:
		return sanitizeNumberValue(value, key)
	}
}

func numericValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseFloat(typed.String(), 64)
		return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
	case float64:
		return typed, !math.IsNaN(typed) && !math.IsInf(typed, 0)
	case int64:
		return float64(typed), true
	case int:
		return float64(typed), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
	default:
		return 0, false
	}
}

func roleHasIdentity(role map[string]any) bool {
	if name, ok := role["name"].(string); ok && strings.TrimSpace(name) != "" {
		return true
	}
	if lv, ok := numericValue(role["lv"]); ok && lv != 0 {
		return true
	}
	if uid, ok := numericValue(role["userid"]); ok && uid != 0 {
		return true
	}
	return false
}

// normalizeRoleDocument repairs Lua escapes, sanitizes numbers, clamps
// client-controlled start times and applies server-owned ckLimit capacity.
// It returns the normalized bytes and the number of changed values.
func normalizeRoleDocument(raw []byte, now time.Time) ([]byte, int, error) {
	trimmed := bytes.TrimSpace(repairLuaEscapes(raw))
	if len(trimmed) == 0 {
		return nil, 0, fmt.Errorf("empty role document")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, 0, fmt.Errorf("invalid role JSON: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		if err == nil {
			return nil, 0, fmt.Errorf("trailing JSON data")
		}
		return nil, 0, fmt.Errorf("trailing JSON data: %w", err)
	}

	var role map[string]any
	var array []any
	switch typed := value.(type) {
	case map[string]any:
		role = typed
	case []any:
		if len(typed) == 0 {
			return nil, 0, fmt.Errorf("empty role array")
		}
		first, ok := typed[0].(map[string]any)
		if !ok {
			return nil, 0, fmt.Errorf("role array head is not an object")
		}
		array = typed
		role = first
	default:
		return nil, 0, fmt.Errorf("role document must be an object or array")
	}
	if len(role) == 0 {
		return nil, 0, fmt.Errorf("role object is empty")
	}
	if !roleHasIdentity(role) {
		return nil, 0, fmt.Errorf("role object has no name/lv/userid")
	}

	var changed int
	normalized, n := sanitizeNumbers(role, "")
	role = normalized.(map[string]any)
	changed += n
	changed += clampSaveTimes(role, now)
	changed += clampNegativeCurrencies(role)
	changed += applyStorageCkLimit(role)
	changed += forceOfflinePVP(role)

	if array != nil {
		array[0] = role
		value = array
	} else {
		value = role
	}
	out, err := json.Marshal(value)
	if err != nil {
		return nil, 0, fmt.Errorf("encoding skill document: %w", err)
	}
	return out, changed, nil
}

// NormalizeRoleDocument is the exported entry point used by account creation
// and other modules that accept a client role document.
func NormalizeRoleDocument(raw []byte) ([]byte, int, error) {
	return normalizeRoleDocument(raw, time.Now())
}

func clampSaveTimes(role map[string]any, now time.Time) int {
	ceiling := float64(now.Unix()) + 60
	clamp := func(value any) (any, bool) {
		parsed, ok := numericValue(value)
		if !ok {
			return value, false
		}
		if parsed <= ceiling && parsed >= 0 {
			return value, false
		}
		if parsed < 0 {
			parsed = 0
		}
		if parsed > ceiling {
			parsed = ceiling
		}
		return json.Number(strconv.FormatInt(int64(parsed), 10)), true
	}
	changed := 0
	if book, ok := role["read_book"].(map[string]any); ok {
		if next, fixed := clamp(book["startTime"]); fixed {
			book["startTime"] = next
			changed++
		}
	}
	if flags, ok := role["_flags"].(map[string]any); ok {
		if next, fixed := clamp(flags["打坐时间"]); fixed {
			flags["打坐时间"] = next
			changed++
		}
	}
	return changed
}

var (
	storageCapsOnce sync.Once
	storageCaps     map[string]int64
)

func loadStorageCaps() map[string]int64 {
	storageCapsOnce.Do(func() {
		storageCaps = map[string]int64{}
		raw, err := modules.ModuleFS("shop").ReadFile("assets/storage_boxes.json")
		if err != nil {
			return
		}
		var doc struct {
			Boxes []struct {
				ID          string `json:"id"`
				AddCapacity int64  `json:"addCapacity"`
			} `json:"boxes"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			return
		}
		for _, box := range doc.Boxes {
			if box.ID != "" && box.AddCapacity > 0 {
				storageCaps[box.ID] = box.AddCapacity
			}
		}
	})
	return storageCaps
}

func storageBoxItemID(entry map[string]any) string {
	if extra, ok := entry["extra"].(map[string]any); ok {
		if id, ok := extra["itemId"].(string); ok && id != "" {
			return id
		}
	}
	id, _ := entry["itemId"].(string)
	return id
}

// applyStorageCkLimit mirrors fz_boot_server._apply_storage_ck: ckLimit is at
// least baseCkLimit plus the capacity of every owned storage box.
func applyStorageCkLimit(role map[string]any) int {
	shop, _ := role["_shop"].(map[string]any)
	if shop == nil {
		return 0
	}
	boxes, _ := shop["boxes"].([]any)
	bonus := int64(0)
	if len(boxes) > 0 {
		caps := loadStorageCaps()
		for _, raw := range boxes {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if capacity, ok := caps[storageBoxItemID(entry)]; ok {
				bonus += capacity
			}
		}
	}
	base := int64(30)
	if parsed, ok := numericValue(role["baseCkLimit"]); ok && parsed > 0 {
		base = int64(parsed)
	}
	target := base + bonus
	parsed, hasCurrent := numericValue(role["ckLimit"])
	if !hasCurrent && bonus == 0 {
		return 0
	}
	if hasCurrent && int64(parsed) >= target {
		return 0
	}
	role["ckLimit"] = json.Number(strconv.FormatInt(target, 10))
	return 1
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
	// 武学突破四货币与 24 张续卷由 shenbing/economy 在服务端扣除，客户端
	// 只按应答刷新显示、不会回写角色档；旧档上传不能把已扣余额回滚。
	"amartial", "bmartial", "cmartial", "dmartial",
	"skillUpItem01", "skillUpItem02", "skillUpItem03", "skillUpItem04",
	"skillUpItem05", "skillUpItem06", "skillUpItem07", "skillUpItem08",
	"skillUpItem09", "skillUpItem10", "skillUpItem11", "skillUpItem12",
	"skillUpItem13", "skillUpItem14", "skillUpItem15", "skillUpItem16",
	"skillUpItem17", "skillUpItem18", "skillUpItem19", "skillUpItem20",
	"skillUpItem21", "skillUpItem22", "skillUpItem23", "skillUpItem24",
}

// serverOwnedPreserveFields 是商店/面具/科举等模块在服务端结算的货币与官职
// 镜像。与 serverOwnedFields 的区别：旧存档里没有这个字段时保留客户端上传值
// （老号首次上传/字段初始化），已有时以服务端值为准，防止旧客户端存档把
// 服务端扣款或授官冲回去（G1-88/G2-40/G2-175）。
var serverOwnedPreserveFields = []string{
	"money", "yinpiao", "meiyu", "zongheng", "spcl",
	"zhounianqin_jf", "zhounianqin_cz",
	"officialType", "officialAchievement", "examFlag", "examPoint",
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
	for _, key := range serverOwnedPreserveFields {
		if field, ok := previous[key]; ok {
			d.fields[key] = field
		}
	}
	if err := d.mergeHomelandBinding(previous); err != nil {
		return err
	}
	if err := d.mergeInheritFlags(previous); err != nil {
		return err
	}
	if err := d.mergeManagedFlags(previous); err != nil {
		return err
	}
	mergeMaxNumeric(d.fields, previous, "ckLimit")
	mergeMaxNumeric(d.fields, previous, "baseCkLimit")
	var savedVersion, uploadedVersion int64
	if json.Unmarshal(previous["currencyVersion"], &savedVersion) == nil &&
		(json.Unmarshal(d.fields["currencyVersion"], &uploadedVersion) != nil || savedVersion > uploadedVersion) {
		d.fields["currencyVersion"] = previous["currencyVersion"]
	}
	return nil
}

// GM 清理的美容丸/消耗品限制与乡试/省试标记归属服务端管理：旧客户端本地值
// 不能在下次上传时把清理结果冲回去（G7-332）。GM_ 前缀标记由 GM 扩展写入。
var gmManagedFlagNeedles = []string{
	"商城物品使用限制", "经验潜能次数", "药品使用时间", "限制消耗品服用时间", "GM_",
}
var gmManagedTimeLimitNeedles = []string{"乡试", "省试", "殿试", "科举"}

func flagManagedByServer(key string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(key, needle) {
			return true
		}
	}
	return false
}

func decodeFlagObject(raw json.RawMessage) (map[string]any, bool) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out map[string]any
	if err := decoder.Decode(&out); err != nil || out == nil {
		return nil, false
	}
	return out, true
}

// mergeManagedFlags keeps server-managed flag keys (GM-cleared item limits,
// exam flags and GM_* markers) authoritative while client-only keys still
// come from the upload. Previous absence of a managed key means it was cleared
// (or never granted), so the stale uploaded key is dropped.
func (d *roleDocument) mergeManagedFlags(previous map[string]json.RawMessage) error {
	specs := []struct {
		key     string
		needles []string
	}{
		{"_flags", gmManagedFlagNeedles},
		{"_dayFlags", gmManagedFlagNeedles},
		{"_timeLimitFlags", gmManagedTimeLimitNeedles},
	}
	for _, spec := range specs {
		prevRaw, ok := previous[spec.key]
		if !ok || len(prevRaw) == 0 {
			continue
		}
		prevBox, ok := decodeFlagObject(prevRaw)
		if !ok {
			continue
		}
		curRaw, hadCurrent := d.fields[spec.key]
		curBox, _ := decodeFlagObject(curRaw)
		if curBox == nil {
			curBox = map[string]any{}
		}
		for key := range curBox {
			if !flagManagedByServer(key, spec.needles) {
				continue
			}
			if value, exists := prevBox[key]; exists {
				curBox[key] = value
			} else {
				delete(curBox, key)
			}
		}
		for key, value := range prevBox {
			if !flagManagedByServer(key, spec.needles) {
				continue
			}
			if _, exists := curBox[key]; !exists {
				curBox[key] = value
			}
		}
		if !hadCurrent && len(curBox) == 0 {
			delete(d.fields, spec.key)
			continue
		}
		encoded, err := json.Marshal(curBox)
		if err != nil {
			return fmt.Errorf("saves: encoding merged %s: %w", spec.key, err)
		}
		d.fields[spec.key] = encoded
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

func mergeMaxNumeric(current map[string]json.RawMessage, previous map[string]json.RawMessage, key string) {
	prevRaw, prevOK := previous[key]
	curRaw, curOK := current[key]
	if !prevOK || len(prevRaw) == 0 {
		return
	}
	if !curOK || len(curRaw) == 0 {
		current[key] = prevRaw
		return
	}
	var prevValue, curValue any
	if json.Unmarshal(prevRaw, &prevValue) != nil || json.Unmarshal(curRaw, &curValue) != nil {
		current[key] = prevRaw
		return
	}
	prevNum, prevNumeric := numericValue(prevValue)
	curNum, curNumeric := numericValue(curValue)
	if prevNumeric && (!curNumeric || prevNum > curNum) {
		current[key] = prevRaw
	}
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

// forceOfflinePVP 把角色档 _flags["PVP战斗状态"] 钉成「离线模式」，阻止客户端
// BaseMap:__connectWeb() 拨号官方区服。存档下载（继承档/主路径/回退）都经
// normalizeRoleDocument，因此三条下发路径一致（G0-17）。
func forceOfflinePVP(role map[string]any) int {
	flags, ok := role["_flags"].(map[string]any)
	if !ok || flags == nil {
		flags = map[string]any{}
		role["_flags"] = flags
	}
	if text, _ := flags["PVP战斗状态"].(string); text == "离线模式" {
		return 0
	}
	flags["PVP战斗状态"] = "离线模式"
	return 1
}

// clampNegativeCurrencies 把客户端上传的顶层货币负值归零（G2-36）：服务端与
// 客户端都不应把负数余额带入对账/钱包。
var roleCurrencyFields = map[string]struct{}{
	"money": {}, "yinpiao": {}, "yuanbao": {}, "meiyu": {}, "zongheng": {},
	"spcl": {}, "prestige": {}, "gongxiandian": {}, "gbpoint": {}, "sgbpoint": {},
	"reputation": {}, "renown": {}, "donate": {}, "dreamCoins": {}, "dreamYiYu": {},
	"ningshendan": {}, "zhounianqin_jf": {}, "zhounianqin_cz": {},
	"jianghuling": {}, "wuxueminglu": {}, "baiduo": {}, "xiangnang": {},
	"bmaterials1": {}, "bmaterials2": {}, "bmaterials3": {},
	"bmaterials4": {}, "bmaterials5": {}, "bmaterials6": {},
}

func clampNegativeCurrencies(role map[string]any) int {
	changed := 0
	for key := range roleCurrencyFields {
		value, ok := role[key]
		if !ok {
			continue
		}
		parsed, ok := numericValue(value)
		if ok && parsed < 0 {
			role[key] = json.Number("0")
			changed++
		}
	}
	return changed
}
