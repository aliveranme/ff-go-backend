package gm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// selfSkillDocument 读取 _selfskill 子档。历史/客户端可能直接给对象,
// 新写入统一用 JSON 字符串 (与 _fist/_meridian 同一取舍)。
func selfSkillDocument(role *roledata.Role) (map[string]any, error) {
	if existing, ok := role.Doc[selfSkillKey].(map[string]any); ok && existing != nil {
		return existing, nil
	}
	return stateDocument(role, selfSkillKey)
}

func saveSelfSkill(role *roledata.Role, state map[string]any) error {
	return storeStateDocument(role, selfSkillKey, state)
}

// selfBooks 返回全部书籍对象 (books + creating), 修改这些对象即修改 state。
func selfBooks(state map[string]any) []map[string]any {
	out := make([]map[string]any, 0, 4)
	if list, ok := state["books"].([]any); ok {
		for _, entry := range list {
			if book, ok := entry.(map[string]any); ok && book != nil {
				out = append(out, book)
			}
		}
	}
	if creating, ok := state["creating"].(map[string]any); ok && creating != nil {
		out = append(out, creating)
	}
	return out
}

func selfZhaos(book map[string]any) []any {
	if list, ok := book["zhaos"].([]any); ok {
		return list
	}
	return nil
}

func bookIdentifier(book map[string]any) string {
	if book == nil {
		return ""
	}
	return stringParam(book, "id", "skillId")
}

// matchesSelfSkillID 兼容客户端回传的 `<userid>_selfCreatedSkill_<id>` 全串。
func matchesSelfSkillID(candidate, wanted string) bool {
	candidate = strings.TrimSpace(candidate)
	wanted = strings.TrimSpace(wanted)
	if candidate == "" || wanted == "" {
		return false
	}
	tail := wanted
	if index := strings.LastIndex(wanted, "_selfCreatedSkill_"); index >= 0 {
		tail = wanted[index+len("_selfCreatedSkill_"):]
	} else if index := strings.LastIndex(wanted, "_"); index >= 0 {
		tail = wanted[index+1:]
	}
	return candidate == wanted ||
		candidate == tail ||
		strings.HasSuffix(candidate, "_selfCreatedSkill_"+tail) ||
		strings.TrimPrefix(candidate, "_selfCreatedSkill_") == tail
}

func findSelfBook(state map[string]any, skillID string) (map[string]any, bool) {
	for _, book := range selfBooks(state) {
		if matchesSelfSkillID(bookIdentifier(book), skillID) {
			return book, true
		}
	}
	return nil, false
}

// selfZhaoLimit 读书籍自身上限; 缺省按客户端 creat_zhao_numMax 的 49。
func selfZhaoLimit(book map[string]any) int64 {
	if value, ok := toInt64(book["zhaoMax"]); ok && value > 0 {
		return value
	}
	if value, ok := toInt64(book["zhaoLimit"]); ok && value > 0 {
		return value
	}
	return 49
}

// makeZhao 生成一条字段自洽的 GM 招式。templateId 取自客户端 zhaoTemplates
// 的同武学三型池; 所有字段都能在客户端表里查到键。
func (s *Service) makeZhao(book map[string]any, index int, quality int64) map[string]any {
	third := stringParam(book, "thirdType", "type", "wxtype")
	templates := selfSkillZhaoTemplates[third]
	if len(templates) == 0 {
		templates = selfSkillZhaoTemplates["1001"]
	}
	var templateID int64
	if len(templates) > 0 {
		templateID = templates[int(index-1)%len(templates)]
	}
	lv := int64(1)
	if value, ok := toInt64(book["lv"]); ok && value > 0 {
		lv = value
	}
	colorID := int64(1)
	if len(selfSkillColors) > 0 {
		colorID = int64(len(selfSkillColors))
	}
	return map[string]any{
		"index":      index,
		"name":       fmt.Sprintf("GM招式%d", index),
		"colorId":    colorID,
		"dscId":      1,
		"quality":    quality,
		"lv":         lv,
		"useType":    0,
		"templateId": templateID,
		"atkAffixs":  []any{},
		"defAffixs":  []any{},
	}
}

// maxZhaoAffixes 把一条招式提到品质 4 (神通) 并给满 6 条词缀。
// 词缀 effectId 取客户端 zhaosTrait 的真实键, 数值取高品质档。
func maxZhaoAffixes(zhao map[string]any) {
	zhao["quality"] = int64(4)
	atk := make([]any, 0, 3)
	def := make([]any, 0, 3)
	traits := selfSkillAtkTraitIDs
	for i := 0; i < 6 && len(traits) > 0; i++ {
		entry := map[string]any{
			"id":       int64(400001 + i),
			"needLv":   int64(0),
			"effectId": traits[i%len(traits)],
			"value1":   int64(25),
			"value2":   int64(1178),
			"value3":   int64(0),
		}
		if i < 3 {
			atk = append(atk, entry)
		} else {
			def = append(def, entry)
		}
	}
	zhao["atkAffixs"] = atk
	zhao["defAffixs"] = def
}

func qualityMode(state map[string]any) string {
	mode := stringParam(state, "qualityMode")
	if mode == "top" || mode == "random" {
		return mode
	}
	return "random"
}

func (s *Service) newZhaoQuality(state map[string]any, topDefault int64) int64 {
	if qualityMode(state) == "top" {
		return 4
	}
	return topDefault
}

// syncLearnedZhaos 把书籍招式同步进角色档 selfCreatedSkillData 的同名 Skill
// 实例 (战斗/技能面板读这一份)。找不到已学习记录时静默跳过。
func syncLearnedZhaos(role *roledata.Role, book map[string]any, zhaos []any) bool {
	bookID := bookIdentifier(book)
	if bookID == "" || zhaos == nil {
		return false
	}
	cloned := cloneJSON(zhaos)
	changed := false
	switch data := role.Doc["selfCreatedSkillData"].(type) {
	case map[string]any:
		for key, raw := range data {
			if !matchesSelfSkillID(key, bookID) {
				continue
			}
			if record, ok := raw.(map[string]any); ok {
				record["zhaos"] = cloned
				changed = true
			}
		}
	case []any:
		for _, raw := range data {
			record, ok := raw.(map[string]any)
			if !ok || !matchesSelfSkillID(stringParam(record, "id", "skillId"), bookID) {
				continue
			}
			record["zhaos"] = cloneJSON(zhaos)
			changed = true
		}
	}
	return changed
}

func cloneJSON(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	decoded, err := decodeAny(raw)
	if err != nil {
		return value
	}
	return decoded
}

func decodeAny(raw []byte) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}

// handleAddZhaoNum 实现 SelfcreatedController::testAddZhaoNumber:
// {skillId, number} → 书内招式 +number, 上限 49; 已学书籍同步。
func (m *Module) handleAddZhaoNum(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	skillID := stringParam(body, "skillId", "skill_id")
	if skillID == "" {
		m.fail(w, r, 1, "缺少 skillId")
		return
	}
	number, present, err := intParam(body, "number", "num")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if !present || number < 1 {
		number = 1
	}

	account := officialAccount(r)
	userID := officialUser(r)
	var finalCount int
	var added int
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := selfSkillDocument(role)
		if err != nil {
			return err
		}
		book, ok := findSelfBook(state, skillID)
		if !ok {
			return fmt.Errorf("%w: 没有这本书：%s", errBadRequest, skillID)
		}
		zhaos := selfZhaos(book)
		room := selfZhaoLimit(book) - int64(len(zhaos))
		if room < 0 {
			room = 0
		}
		if number > room {
			number = room
		}
		add := make([]any, 0, number)
		for i := int64(0); i < number; i++ {
			zhao := m.service.makeZhao(book, len(zhaos)+len(add)+1, m.service.newZhaoQuality(state, 1))
			add = append(add, zhao)
		}
		zhaos = append(zhaos, add...)
		book["zhaos"] = zhaos
		added = len(add)
		finalCount = len(zhaos)
		if added > 0 {
			syncLearnedZhaos(role, book, zhaos)
		}
		return saveSelfSkill(role, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"skillId": skillID, "added": added, "zhaos": finalCount})
}

// handleUnlockSelfSkillStyles 全解锁颜料/武学名后缀/描述系列 (extension)。
func (m *Module) handleUnlockSelfSkillStyles(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.failErr(w, r, err)
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := selfSkillDocument(role)
		if err != nil {
			return err
		}
		state["colors"] = toAnyStrings(selfSkillColors)
		state["affixs"] = toAnyStrings(selfSkillAffixs)
		state["dscXiLie"] = toAnyStrings(selfSkillDscSeries)
		return saveSelfSkill(role, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"colors": len(selfSkillColors),
		"affixs": len(selfSkillAffixs),
		"series": len(selfSkillDscSeries),
	})
}

func toAnyStrings(values []string) []any {
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value
	}
	return out
}

// handleMaxSelfSkillZhaos 把所有书内招式提到品质 4 + 满 6 词缀 (extension)。
func (m *Module) handleMaxSelfSkillZhaos(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.failErr(w, r, err)
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var total, books, synced int
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := selfSkillDocument(role)
		if err != nil {
			return err
		}
		for _, book := range selfBooks(state) {
			zhaos := selfZhaos(book)
			if len(zhaos) == 0 {
				continue
			}
			books++
			for _, raw := range zhaos {
				zhao, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				maxZhaoAffixes(zhao)
				total++
			}
			if syncLearnedZhaos(role, book, zhaos) {
				synced++
			}
		}
		return saveSelfSkill(role, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"zhaos": total, "books": books, "synced": synced})
}

// handleFillSelfSkillZhaos 把每本书补到 need 招 (默认 6), 相当于可直接成书 (extension)。
func (m *Module) handleFillSelfSkillZhaos(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	need := int64(6)
	if requested, present, err := intParam(body, "number", "num"); err != nil {
		m.failErr(w, r, err)
		return
	} else if present && requested > need {
		need = requested
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var added, touched, synced int
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := selfSkillDocument(role)
		if err != nil {
			return err
		}
		for _, book := range selfBooks(state) {
			zhaos := selfZhaos(book)
			room := need - int64(len(zhaos))
			if room <= 0 {
				continue
			}
			touched++
			for i := int64(0); i < room; i++ {
				quality := m.service.newZhaoQuality(state, 2)
				zhaos = append(zhaos, m.service.makeZhao(book, len(zhaos)+1, quality))
				added++
			}
			book["zhaos"] = zhaos
			if syncLearnedZhaos(role, book, zhaos) {
				synced++
			}
		}
		return saveSelfSkill(role, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"added": added, "books": touched, "synced": synced, "need": need})
}

// handleSetSelfSkillQuality 切换新建品质模式 top/random/toggle (extension)。
func (m *Module) handleSetSelfSkillQuality(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	mode := stringParam(body, "mode")
	account := officialAccount(r)
	userID := officialUser(r)
	var result string
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := selfSkillDocument(role)
		if err != nil {
			return err
		}
		current := qualityMode(state)
		switch mode {
		case "top", "random":
			result = mode
		default:
			if current == "top" {
				result = "random"
			} else {
				result = "top"
			}
		}
		state["qualityMode"] = result
		return saveSelfSkill(role, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"qualityMode": result})
}

// handleClearBook 清除单本自创书的已学习状态 (官方 testClearBooks)。
func (m *Module) handleClearBook(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	skillID := stringParam(body, "skillId", "skill_id")
	if skillID == "" {
		m.fail(w, r, 1, "缺少 skillId")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	changed := false
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		changed = removeSelfSkillRecords(role, skillID)
		state, err := selfSkillDocument(role)
		if err == nil {
			if learned, ok := state["learned"].([]any); ok {
				kept := make([]any, 0, len(learned))
				for _, entry := range learned {
					text, _ := stringValue(entry)
					if !matchesSelfSkillID(text, skillID) {
						kept = append(kept, entry)
					}
				}
				state["learned"] = kept
			}
			return saveSelfSkill(role, state)
		}
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"skillId": skillID, "changed": changed})
}

// removeSelfSkillRecords 从 selfCreatedSkillData / skills 删除匹配项。
func removeSelfSkillRecords(role *roledata.Role, skillID string) bool {
	changed := false
	if data, ok := role.Doc["selfCreatedSkillData"].(map[string]any); ok {
		for key := range data {
			if matchesSelfSkillID(key, skillID) {
				delete(data, key)
				changed = true
			}
		}
	} else if list, ok := role.Doc["selfCreatedSkillData"].([]any); ok {
		kept := make([]any, 0, len(list))
		for _, entry := range list {
			record, _ := entry.(map[string]any)
			if record != nil && matchesSelfSkillID(stringParam(record, "id", "skillId"), skillID) {
				changed = true
				continue
			}
			kept = append(kept, entry)
		}
		if changed {
			role.Doc["selfCreatedSkillData"] = kept
		}
	}
	if skills, ok := role.Doc["skills"].(map[string]any); ok {
		for key := range skills {
			if matchesSelfSkillID(key, skillID) {
				delete(skills, key)
				changed = true
			}
		}
	} else if list, ok := role.Doc["skills"].([]any); ok {
		kept := make([]any, 0, len(list))
		for _, entry := range list {
			id := ""
			if record, ok := entry.(map[string]any); ok {
				id = stringParam(record, "id")
			} else if text, ok := stringValue(entry); ok {
				id = text
			}
			if matchesSelfSkillID(id, skillID) {
				changed = true
				continue
			}
			kept = append(kept, entry)
		}
		if len(kept) != len(list) {
			role.Doc["skills"] = kept
		}
	}
	return changed
}

// handleDeleteBook 清除自创书籍 (官方 SelfcreatedController::testSelfDeleteBook)。
// action=3 表示清除所有书; 2 清除已完成; 其他值清当前创作 (保守: 全部清空)。
func (m *Module) handleDeleteBook(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	action, present, err := intParam(body, "action")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if !present {
		m.fail(w, r, 1, "参数错误")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	changed := false
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		switch data := role.Doc["selfCreatedSkillData"].(type) {
		case map[string]any:
			if len(data) > 0 {
				role.Doc["selfCreatedSkillData"] = map[string]any{}
				changed = true
			}
		case []any:
			if len(data) > 0 {
				role.Doc["selfCreatedSkillData"] = []any{}
				changed = true
			}
		}
		if skills, ok := role.Doc["skills"].(map[string]any); ok {
			for key := range skills {
				if strings.Contains(key, "_selfCreatedSkill_") {
					delete(skills, key)
					changed = true
				}
			}
		} else if list, ok := role.Doc["skills"].([]any); ok {
			kept := make([]any, 0, len(list))
			for _, entry := range list {
				id := ""
				if record, ok := entry.(map[string]any); ok {
					id = stringParam(record, "id")
				} else if text, ok := stringValue(entry); ok {
					id = text
				}
				if strings.Contains(id, "_selfCreatedSkill_") {
					changed = true
					continue
				}
				kept = append(kept, entry)
			}
			if len(kept) != len(list) {
				role.Doc["skills"] = kept
			}
		}
		state, err := selfSkillDocument(role)
		if err != nil {
			return err
		}
		state["books"] = []any{}
		if action == 3 {
			state["learned"] = []any{}
			state["creating"] = nil
		}
		return saveSelfSkill(role, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"action": action, "changed": changed})
}

// handleDeleteBookDayLimit 清除每日创作上限缓存 (官方 testDeleteDayLimit)。
func (m *Module) handleDeleteBookDayLimit(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := selfSkillDocument(role)
		if err != nil {
			return err
		}
		for _, key := range []string{"day", "createDay", "bookDayLimit", "dailyCreate", "dayCount", "createCountDay"} {
			delete(state, key)
		}
		return saveSelfSkill(role, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, nil)
}
