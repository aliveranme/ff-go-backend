package inheritskin

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// inheritTemplateDefaults 是客户端 Role.lua:228 `inherit = {...}` 的默认模板。
// 落盘继承人档前 setdefault 补齐，防止上传的 roleData 缺字段导致客户端
// Role_Inherit / Inherit.lua 索引 nil 崩（G6-42 / G7-187）。
var inheritTemplateDefaults = map[string]any{
	"name":           "继承者",
	"type":           json.Number("1"),
	"sex":            "男",
	"age":            json.Number("0"),
	"intimacy":       json.Number("0"),
	"zhengqi":        json.Number("0"),
	"endurance":      json.Number("100"),
	"enduranceMax":   json.Number("100"),
	"physique":       json.Number("0"),
	"physiqueMax":    json.Number("100"),
	"noema":          json.Number("0"),
	"noemaMax":       json.Number("100"),
	"morality":       json.Number("0"),
	"moralityMax":    json.Number("100"),
	"temperament":    json.Number("0"),
	"temperamentMax": json.Number("100"),
	"isSetName":      false,
	"isSetSex":       false,
	"addAttr":        json.Number("0"),
	"eventCount":     json.Number("1"),
	"desc":           "",
	"isFinish":       false,
}

var historyRetireMaps = map[int64]bool{
	3: true, 5: true, 6: true, 8: true, 9: true, 10: true, 11: true, 12: true,
	13: true, 15: true, 18: true, 19: true, 20: true, 21: true, 22: true, 24: true,
	25: true, 26: true, 27: true, 30: true, 32: true,
}

var historyZhengqiStates = map[int64]bool{1: true, 2: true, 3: true}

// projectInheritDocument 按服务端传承链历史补齐并合并角色档的 inherit 模板与
// inheritHistory（移植 main-reverse role_data.project_inherit 的客户端兼容口径）：
//   - 客户端已有条目保留原字段（retireMap/parentDsc 等玩家选择）；
//   - 服务端有、客户端没有的那一世追加到末尾；
//   - 命中同一世时只补客户端缺失/为空字段，不覆盖已有值；
//   - 最终保留最近 5 世。
func projectInheritDocument(doc map[string]any, history []ChainStep, heirUserID int64) {
	inherit, ok := doc["inherit"].(map[string]any)
	if !ok || inherit == nil {
		inherit = map[string]any{}
	}
	for key, value := range inheritTemplateDefaults {
		if _, exists := inherit[key]; !exists {
			inherit[key] = value
		}
	}
	if intOf(inherit["userid"]) <= 0 && heirUserID > 0 {
		inherit["userid"] = json.Number(strconv.FormatInt(heirUserID, 10))
	}
	doc["inherit"] = inherit

	existing, _ := doc["inheritHistory"].([]any)
	merged := make([]map[string]any, 0, len(existing)+len(history))
	for _, entry := range existing {
		if item, ok := entry.(map[string]any); ok && item != nil {
			merged = append(merged, normalizeHistoryEntry(item))
		}
	}
	for _, step := range history {
		mapped := chainStepToHistory(step)
		if mapped == nil {
			continue
		}
		hits := findHistoryMatch(merged, mapped)
		if hits == nil {
			merged = append(merged, mapped)
			continue
		}
		for key, value := range mapped {
			if current, exists := hits[key]; !exists || historyFieldMissing(key, current) {
				hits[key] = value
			}
		}
	}
	if len(merged) > 5 {
		merged = merged[len(merged)-5:]
	}
	out := make([]any, 0, len(merged))
	for _, entry := range merged {
		out = append(out, normalizeHistoryEntry(entry))
	}
	doc["inheritHistory"] = out
	if _, exists := doc["inheritConsultCount"]; !exists {
		doc["inheritConsultCount"] = json.Number("0")
	}
}

// chainStepToHistory 把一条传承链记录转换成客户端 inheritHistory 条目。
func chainStepToHistory(step ChainStep) map[string]any {
	doc := decodeRoleAttr(step.RoleAttr)
	parentName := strings.TrimSpace(step.OldName)
	if parentName == "" {
		parentName = strings.TrimSpace(stringOf(doc["name"]))
	}
	inheritName := strings.TrimSpace(step.NewName)
	if parentName == "" && inheritName == "" {
		return nil
	}
	if inheritName == "" {
		inheritName = parentName
	}
	skills := make([]any, 0, len(step.ParentSkills))
	for _, skill := range step.ParentSkills {
		skills = append(skills, map[string]any{
			"id":  skill.ID,
			"exp": json.Number(strconv.FormatInt(skill.Exp, 10)),
		})
	}
	zhengqi := intOf(doc["zhengqi"])
	userid := step.OldUserID
	if userid <= 0 {
		userid = intOf(doc["userid"])
	}
	return map[string]any{
		"parentName":   parentName,
		"inheritName":  inheritName,
		"inheritTime":  json.Number(strconv.FormatInt(step.FinishedAtMS/1000, 10)),
		"retireMap":    json.Number("5"),
		"parentDsc":    "",
		"parentSkills": skills,
		"zhengqiState": json.Number("1"),
		"userid":       strconv.FormatInt(userid, 10),
		"zhengqi":      json.Number(strconv.FormatInt(zhengqi, 10)),
	}
}

func findHistoryMatch(entries []map[string]any, wanted map[string]any) map[string]any {
	for _, current := range entries {
		if historyMatches(current, wanted) {
			return current
		}
	}
	return nil
}

// historyMatches 复刻 _history_match：userid 优先；否则按 parentName 去尾数字与
// 时间近似（±300 秒）。
func historyMatches(current, wanted map[string]any) bool {
	cu := strings.TrimSpace(stringOf(current["userid"]))
	wu := strings.TrimSpace(stringOf(wanted["userid"]))
	if cu != "" && wu != "" {
		if cu != wu {
			return false
		}
		ct, wt := historyTime(current), historyTime(wanted)
		return ct == 0 || wt == 0 || absInt64(ct-wt) <= 300
	}
	cp := strings.TrimSpace(stringOf(current["parentName"]))
	wp := strings.TrimSpace(stringOf(wanted["parentName"]))
	if cp == "" || wp == "" {
		return false
	}
	ct, wt := historyTime(current), historyTime(wanted)
	timeClose := ct == 0 || wt == 0 || absInt64(ct-wt) <= 300
	if cp == wp {
		return timeClose
	}
	suffixDigits := func(prefix, candidate string) bool {
		if !strings.HasPrefix(candidate, prefix) {
			return false
		}
		rest := candidate[len(prefix):]
		if rest == "" {
			return false
		}
		for _, r := range rest {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	return (suffixDigits(wp, cp) || suffixDigits(cp, wp)) && timeClose
}

func historyTime(record map[string]any) int64 {
	for _, key := range []string{"inheritTime", "at"} {
		if value, ok := numberValue(record[key]); ok && value > 0 {
			return value
		}
	}
	return 0
}

func historyFieldMissing(key string, value any) bool {
	switch key {
	case "parentSkills":
		if list, ok := value.([]any); ok {
			return len(list) == 0
		}
		return true
	case "parentDsc":
		_, ok := value.(string)
		return !ok
	case "parentName", "inheritName":
		text, ok := value.(string)
		return !ok || strings.TrimSpace(text) == ""
	case "userid":
		text := strings.TrimSpace(stringOf(value))
		return text == "" || text == "0"
	case "inheritTime", "retireMap", "zhengqiState", "zhengqi":
		number, ok := numberValue(value)
		if !ok {
			return true
		}
		switch key {
		case "retireMap":
			return !historyRetireMaps[number]
		case "zhengqiState":
			return !historyZhengqiStates[number]
		case "inheritTime":
			return number == 0
		default:
			return false
		}
	default:
		return value == nil
	}
}

func normalizeHistoryEntry(entry map[string]any) map[string]any {
	at := historyTime(entry)
	entry["inheritTime"] = json.Number(strconv.FormatInt(at, 10))
	retire := intOf(entry["retireMap"])
	if !historyRetireMaps[retire] {
		retire = 5
	}
	entry["retireMap"] = json.Number(strconv.FormatInt(retire, 10))
	zhengqiState := intOf(entry["zhengqiState"])
	if !historyZhengqiStates[zhengqiState] {
		zhengqiState = 1
	}
	entry["zhengqiState"] = json.Number(strconv.FormatInt(zhengqiState, 10))
	entry["zhengqi"] = json.Number(strconv.FormatInt(intOf(entry["zhengqi"]), 10))

	skills := make([]any, 0)
	seen := map[string]struct{}{}
	if raw, ok := entry["parentSkills"].([]any); ok {
		for _, item := range raw {
			object, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id := strings.TrimSpace(stringOf(object["id"]))
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			row := make(map[string]any, len(object)+1)
			for k, v := range object {
				row[k] = v
			}
			row["id"] = id
			row["exp"] = json.Number(strconv.FormatInt(intOf(object["exp"]), 10))
			skills = append(skills, row)
		}
	}
	entry["parentSkills"] = skills
	parentName := stringOf(entry["parentName"])
	entry["parentName"] = parentName
	inheritName := stringOf(entry["inheritName"])
	if inheritName == "" {
		inheritName = parentName
	}
	entry["inheritName"] = inheritName
	entry["userid"] = strings.TrimSpace(stringOf(entry["userid"]))
	if _, ok := entry["parentDsc"].(string); !ok {
		entry["parentDsc"] = stringOf(entry["parentDsc"])
	}
	return entry
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// ---------------------------------------------------------------------------
// 继承人档服务端重建（G2-17）
// ---------------------------------------------------------------------------

// heirStripServerKeys 是服务端私有状态/流水键。客户端 Role:create 生成的新角色
// 不应带这些键；旧客户端或改包把前世进度塞进来时，服务端落盘前全部清掉。
var heirStripServerKeys = []string{
	"_groupfight", "_biwu", "_fight", "_battle", "_shop", "_homeland", "_miscextra",
	"_economy", "_economyGrants", "_account", "_dailyMiscState", "_activity",
	"_anniversaryLogin", "_challengemap", "_anecdote", "_common", "_contentFill",
	"_dreamworld", "_fist", "_festivalState", "_hangup", "_inheritskin",
	"_intelligence", "_lucky", "_mapshop", "_itemRecycle", "_selfskill",
	"_tasksystem", "_map", "_zhenpinge", "_meridian", "_insight",
	"_meridianImprintMirror", "_teacherBuild", "_mailbox", "_mailboxClaims",
	"_payments", "_recharge", "_misc",
}

// inheritBaseSkills 是客户端 Role_Inherit:createInheritRole 固定写入的基础武学。
var inheritBaseSkills = []string{"jibenquanjiao", "jibenzhaojia", "jibenqinggong", "jibenneigong"}

// inheritAllExpSkills 是客户端传承保留 100% 经验的武学。
var inheritAllExpSkills = []string{
	"changshengjue", "changshengjueyin", "changshengjueyang", "yirongshu",
	"shenzhaojing003", "shenzhaojing002", "shenzhaojing001", "dankuixuangong",
	"zhougongzhishu",
}

// inheritHalfExpSkills 是客户端传承保留 50% 经验的武学（含知识类参数技能）。
var inheritHalfExpSkills = []string{
	"dushushizi", "jianghudushu", "zhongzhizhishu", "duanzaozhishu", "wuxingdunfa",
	"xiangmashu", "zhanxingshu", "zhuizongshu", "lubanshu", "xiangmianshu",
	"wuzuoshu", "qihuangzhishu", "mojiajiguanshu", "miaosuanzhishu",
	"zhengaoxuanjing", "liandanshu", "wumuyishu", "kwTransform",
	"meridianConvert", "innatePointSwitch",
}

// sanitizeHeirDocument 在落盘前按客户端传承白名单重建服务端级状态：
//   - 清掉全部服务端私有账本键（拳脚/自创/经脉/论剑/副本/挂机等前世进度）；
//   - 技能按 Role_Inherit:createInheritRole 的官方白名单从旧角色重建，不采信
//     客户端上行 skills。
//
// 客户端其它普通字段（道具/仓库/家园/神兵本体等）仍保持官方“客户端生成新角色”
// 口径；跨系统资产公式缺口见 doc.go。
func sanitizeHeirDocument(doc map[string]any, oldRole *roledata.Role) {
	for _, key := range heirStripServerKeys {
		delete(doc, key)
	}
	if oldRole == nil {
		return
	}
	oldSkills := objectOf(oldRole.Doc["skills"])
	skills := make(map[string]any, 32)
	for _, id := range inheritBaseSkills {
		skills[id] = skillSnapshot(id, 1876)
	}
	if old := objectOf(oldSkills["zouxueshisijing"]); old != nil {
		exp := skillExpFloat(old)
		value := math.Ceil(exp)
		if exp >= 15001 {
			value = math.Max(math.Ceil(exp/2), 15001)
		}
		skills["zouxueshisijing"] = skillSnapshot("zouxueshisijing", value)
	}
	for _, id := range inheritAllExpSkills {
		if old := objectOf(oldSkills[id]); old != nil {
			skills[id] = skillSnapshot(id, math.Ceil(skillExpFloat(old)))
		}
	}
	for _, id := range inheritHalfExpSkills {
		if old := objectOf(oldSkills[id]); old != nil {
			skills[id] = skillSnapshot(id, math.Ceil(skillExpFloat(old)/2))
		}
	}
	doc["skills"] = skills
}

func skillSnapshot(id string, exp float64) map[string]any {
	return map[string]any{
		"id":  id,
		"exp": json.Number(strconv.FormatFloat(exp, 'f', -1, 64)),
	}
}

func skillExpFloat(entry map[string]any) float64 {
	switch typed := entry["exp"].(type) {
	case float64:
		return typed
	case json.Number:
		if value, err := typed.Float64(); err == nil {
			return value
		}
	case string:
		if value, err := strconv.ParseFloat(strings.TrimSpace(typed), 64); err == nil {
			return value
		}
	}
	return float64(intOf(entry["exp"]))
}

// ProjectInheritRole 把服务端传承链历史投影到当前角色档的 inherit/inheritHistory。
// 预落盘路径已自动调用；下载/登录路径可由 saves/account 在返回角色档前调用，
// 让旧存档/异常客户端也能看到历代前辈（G6-49 / G7-186）。
func (s *Service) ProjectInheritRole(ctx context.Context, accountID string, userID int64) error {
	finished, err := s.store.finishedChain(ctx, accountID)
	if err != nil {
		return err
	}
	return s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		projectInheritDocument(role.Doc, finished, userID)
		return nil
	})
}
