package selfskill

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// stateKey 是本模块在角色档里的字段名。官方把书籍/招式/颜料/词缀解锁
	// 分别写在 tbl_selfcreate_* 四张表, 这里统一收进角色档 _selfskill,
	// 与物品/元宝镜像同一次 roledata.Update 落盘。
	stateKey = "_selfskill"
	// inheritStateKey 是创作/改良卷轴的当前持有状态 (官方 Redis 的
	// fzjh:selfcreate:use:<uid>; 道具数量与选中状态由 inherit_skin 维护)。
	inheritStateKey = "_inheritskin"

	stateVersion int64 = 1
	// maxRequests 是显式幂等回执的保留上限。
	maxRequests = 64
	// bookCap 是官方 getSelfCreateCount() >= 10 的创作书籍上限。
	bookCap = 10
)

// state 是 _selfskill 的可变文档。用 map 而不是结构体, 以便保留 GM 模块
// (qualityMode / zhaoMax / thirdType 等) 写入的未知字段。
type state struct {
	doc map[string]any
}

// loadState 读取角色档里的自创武学状态。坏档报错而不是静默清零,
// 否则已解锁颜料/词缀和书籍会被重新开放。
func loadState(role *roledata.Role) (*state, error) {
	doc := map[string]any{}
	switch value := role.Doc[stateKey].(type) {
	case nil:
	case string:
		if strings.TrimSpace(value) != "" {
			if err := decodeObject([]byte(value), &doc); err != nil {
				return nil, fmt.Errorf("selfskill: decoding role state: %w", ErrCorruptState)
			}
		}
	case map[string]any:
		// GM 旧档可能直接存对象; 走一遍 JSON 让数字统一成 json.Number。
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("selfskill: normalising role state: %w", ErrCorruptState)
		}
		if err := decodeObject(raw, &doc); err != nil {
			return nil, fmt.Errorf("selfskill: decoding role state: %w", ErrCorruptState)
		}
	default:
		return nil, fmt.Errorf("selfskill: state is %T: %w", value, ErrCorruptState)
	}
	st := &state{doc: doc}
	if version := st.intValue("version"); version > stateVersion {
		return nil, fmt.Errorf("selfskill: unsupported state version %d: %w", version, ErrCorruptState)
	}
	st.normalize()
	return st, nil
}

// save 把状态写回角色档 (JSON 字符串, 与 _fist/_meridian/_selfskill GM 写入一致)。
func (s *state) save(role *roledata.Role) error {
	s.normalize()
	raw, err := json.Marshal(s.doc)
	if err != nil {
		return fmt.Errorf("selfskill: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func decodeObject(raw []byte, out *map[string]any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if *out == nil {
		*out = map[string]any{}
	}
	return nil
}

func (s *state) normalize() {
	s.doc["version"] = json.Number(strconv.FormatInt(stateVersion, 10))
	if books, ok := s.doc["books"].([]any); ok {
		clean := make([]any, 0, len(books))
		for _, entry := range books {
			if book, ok := entry.(map[string]any); ok && book != nil {
				clean = append(clean, book)
			}
		}
		s.doc["books"] = clean
	} else {
		s.doc["books"] = []any{}
	}
	if creating, ok := s.doc["creating"].(map[string]any); ok {
		if len(creating) == 0 {
			delete(s.doc, "creating")
		}
	} else {
		delete(s.doc, "creating")
	}
	for _, key := range []string{"colors", "affixs", "dscXiLie", "learned"} {
		s.doc[key] = toAnyStrings(s.stringList(key))
	}
	next := s.intValue("nextId")
	if next < 1 {
		next = 1
	}
	maxID := int64(0)
	for _, book := range s.books() {
		if id := s.bookID(book); id > maxID {
			maxID = id
		}
	}
	if maxID >= next {
		next = maxID + 1
	}
	s.doc["nextId"] = json.Number(strconv.FormatInt(next, 10))
	if mode := s.qualityMode(); mode == "" {
		s.doc["qualityMode"] = qualityRandom
	}
	if _, ok := s.doc["requests"].(map[string]any); !ok {
		s.doc["requests"] = map[string]any{}
	}
	if _, ok := s.doc["requestOrder"].([]any); !ok {
		s.doc["requestOrder"] = []any{}
	}
	s.trimRequests()
	if lock := s.intValue("createLockAt"); lock < 0 {
		delete(s.doc, "createLockAt")
	}
}

// ---------------------------------------------------------------- 基本读取

func (s *state) intValue(key string) int64 {
	value, ok := toInt64(s.doc[key])
	if !ok {
		return 0
	}
	return value
}

func (s *state) stringValue(key string) string {
	return toString(s.doc[key])
}

func (s *state) setInt(key string, value int64) {
	s.doc[key] = json.Number(strconv.FormatInt(value, 10))
}

// ---------------------------------------------------------------- 书籍

func (s *state) books() []map[string]any {
	raw, ok := s.doc["books"].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		if book, ok := entry.(map[string]any); ok && book != nil {
			out = append(out, book)
		}
	}
	return out
}

func (s *state) setBooks(books []map[string]any) {
	values := make([]any, 0, len(books))
	for _, book := range books {
		values = append(values, book)
	}
	s.doc["books"] = values
}

func (s *state) creating() map[string]any {
	book, _ := s.doc["creating"].(map[string]any)
	if book == nil || len(book) == 0 {
		return nil
	}
	return book
}

func (s *state) setCreating(book map[string]any) {
	if book == nil {
		delete(s.doc, "creating")
		return
	}
	s.doc["creating"] = book
}

// bookID 取书籍数据 id; 官方是自增整数, 存档里允许数字或字符串。
func (s *state) bookID(book map[string]any) int64 {
	for _, key := range []string{"id", "skillId"} {
		if value, ok := toInt64(book[key]); ok && value > 0 {
			return value
		}
	}
	return 0
}

func (s *state) newBookID() int64 {
	next := s.intValue("nextId")
	if next < 1 {
		next = 1
	}
	s.setInt("nextId", next+1)
	return next
}

// findBook 按数据 id 或客户端 `<userid>_selfCreatedSkill_<id>` 全串匹配。
func (s *state) findBook(skillID string) map[string]any {
	wanted := normalizeSkillID(skillID)
	if wanted == "" {
		return nil
	}
	for _, book := range s.books() {
		if matchesSkillID(book, wanted) {
			return book
		}
	}
	return nil
}

func matchesSkillID(book map[string]any, wanted string) bool {
	wanted = normalizeSkillID(wanted)
	if wanted == "" {
		return false
	}
	for _, key := range []string{"id", "skillId"} {
		raw := toString(book[key])
		if raw == "" {
			continue
		}
		if raw == wanted || normalizeSkillID(raw) == wanted {
			return true
		}
		if suffix := skillIDSuffix(raw); suffix != "" && suffix == wanted {
			return true
		}
	}
	return false
}

// normalizeSkillID 提取 `userid_selfCreatedSkill_<id>` 的尾部 id。
func normalizeSkillID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if index := strings.LastIndex(raw, "_selfCreatedSkill_"); index >= 0 {
		return raw[index+len("_selfCreatedSkill_"):]
	}
	return raw
}

func skillIDSuffix(raw string) string {
	if index := strings.LastIndex(raw, "_"); index >= 0 {
		return raw[index+1:]
	}
	return raw
}

// ---------------------------------------------------------------- 解锁集合

func (s *state) stringList(key string) []string {
	raw, ok := s.doc[key].([]any)
	if !ok {
		// 兼容直接存 []string 的旧档。
		if list, ok := s.doc[key].([]string); ok {
			return append([]string(nil), list...)
		}
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		if text := toString(entry); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func (s *state) hasString(key, value string) bool {
	if value == "" {
		return false
	}
	for _, entry := range s.stringList(key) {
		if entry == value {
			return true
		}
	}
	return false
}

func (s *state) addString(key, value string) bool {
	if value == "" || s.hasString(key, value) {
		return false
	}
	list := append(s.stringList(key), value)
	s.doc[key] = toAnyStrings(list)
	return true
}

func (s *state) removeString(key, value string) {
	list := s.stringList(key)
	out := make([]string, 0, len(list))
	for _, entry := range list {
		if entry != value {
			out = append(out, entry)
		}
	}
	s.doc[key] = toAnyStrings(out)
}

// ---------------------------------------------------------------- 创作限制

func (s *state) dailyBookDay() string { return s.stringValue("dailyBookDay") }

func (s *state) setDailyBookDay(day string) {
	if day == "" {
		delete(s.doc, "dailyBookDay")
		return
	}
	s.doc["dailyBookDay"] = day
}

func (s *state) createLockAt() int64 { return s.intValue("createLockAt") }

func (s *state) setCreateLockAt(unixMilli int64) { s.setInt("createLockAt", unixMilli) }

// ---------------------------------------------------------------- 幂等回执

type requestRecord struct {
	Fingerprint string
	Data        any
}

func (s *state) lookupRequest(key string) (requestRecord, bool) {
	requests, _ := s.doc["requests"].(map[string]any)
	if requests == nil {
		return requestRecord{}, false
	}
	entry, ok := requests[key].(map[string]any)
	if !ok {
		return requestRecord{}, false
	}
	return requestRecord{
		Fingerprint: toString(entry["fingerprint"]),
		Data:        entry["data"],
	}, true
}

func (s *state) remember(key, fingerprint string, data any) {
	if key == "" {
		return
	}
	requests, _ := s.doc["requests"].(map[string]any)
	if requests == nil {
		requests = map[string]any{}
		s.doc["requests"] = requests
	}
	if _, exists := requests[key]; !exists {
		order, _ := s.doc["requestOrder"].([]any)
		s.doc["requestOrder"] = append(order, key)
	}
	requests[key] = map[string]any{
		"fingerprint": fingerprint,
		"data":        data,
	}
	s.trimRequests()
}

func (s *state) trimRequests() {
	requests, _ := s.doc["requests"].(map[string]any)
	if requests == nil {
		s.doc["requests"] = map[string]any{}
		s.doc["requestOrder"] = []any{}
		return
	}
	order, _ := s.doc["requestOrder"].([]any)
	seen := make(map[string]struct{}, len(order))
	clean := make([]any, 0, len(order))
	for _, entry := range order {
		key := toString(entry)
		if key == "" {
			continue
		}
		if _, ok := requests[key]; !ok {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		clean = append(clean, key)
	}
	for key := range requests {
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		clean = append(clean, key)
	}
	for len(requests) > maxRequests && len(clean) > 0 {
		delete(requests, toString(clean[0]))
		clean = clean[1:]
	}
	s.doc["requestOrder"] = clean
}

// ---------------------------------------------------------------- 小工具

func toAnyStrings(values []string) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func toString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func toInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case nil:
		return 0, false
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, true
		}
		f, err := v.Float64()
		if err != nil {
			return 0, false
		}
		return int64(f), true
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return 0, false
		}
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			f, ferr := strconv.ParseFloat(text, 64)
			if ferr != nil {
				return 0, false
			}
			return int64(f), true
		}
		return n, true
	case float64:
		return int64(v), true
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

func toFloat64(value any) (float64, bool) {
	switch v := value.(type) {
	case nil:
		return 0, false
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func sortedIDs[T any](items []T, id func(T) int64) []T {
	out := append([]T(nil), items...)
	sort.SliceStable(out, func(i, j int) bool { return id(out[i]) < id(out[j]) })
	return out
}
