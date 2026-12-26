package meridian

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// firstTypeWXClass maps updateNeedSkillList firstType to client wxclassify
// values (拳脚/兵器/内功/轻功/招架/知识).
var firstTypeWXClass = map[int][]string{
	1: {"quan", "zhang", "zhi", "tui", "zhua"},
	2: {"jian", "dao", "gun", "bian", "shuangchi", "anqi", "fu", "qiang", "qin"},
	3: {"neigong"},
	4: {"qinggong"},
	5: {"zhaojia"},
	6: {"zhishi"},
}

// secondTypeWXClass maps updateNeedSkillList secondType(conditionType=2) to
// client wxclassify tokens (SkillConst.SkillSecondType / skillClassify.lua).
var secondTypeWXClass = map[int][]string{
	101: {"quan", "zhang", "zhua", "zhi", "tui"},
	201: {"dao", "fu"},
	202: {"jian"},
	203: {"gun", "qiang"},
	204: {"bian"},
	205: {"shuangchi"},
	206: {"anqi"},
	207: {"qin"},
	301: {"neigong"},
	401: {"qinggong"},
	501: {"zhaojia"},
}

// officialBaseSkills are SKILL_TYPE_BASE (skill.lua type=1): excluded from
// both the total count and the per-type group count.
var officialBaseSkills = map[string]struct{}{
	"jibenanqi": {}, "jibenbianfa": {}, "jibendaofa": {}, "jibengunfa": {},
	"jibenjianfa": {}, "jibenneigong": {}, "jibenqinfa": {}, "jibenqinggong": {},
	"jibenquanjiao": {}, "jibenshuangchi": {}, "jibenzhaojia": {},
}

// officialSpecialSkills are SKILL_TYPE_SPECIAL (skill.lua type=3, 门派/知识类
// 特殊技能). 客户端 AdvanceCondition 的指定武学分组只统计 SKILL_TYPE_NORMAL(2)，
// 因此这些技能在分组计数里要排除（总量仍按客户端口径计入）。
var officialSpecialSkills = map[string]struct{}{
	"baiyunxinfa": {}, "bingfazhance": {}, "chanzongxinfa": {}, "dachengboregong": {},
	"daoxuexinfa": {}, "dislodgeDistracting": {}, "guanxingshu": {}, "jiaohuajuehuo": {},
	"jibenduji": {}, "jiguananqi": {}, "kuihuaxinfa": {}, "langrenmindskill": {},
	"luoyuejiaxun": {}, "luoyuezhuanggui": {}, "meirongshu": {}, "mingjiaojiaoyi": {},
	"mizongxinfa": {}, "qimenwuxing": {}, "qinqishuhua": {}, "qufengshu": {},
	"raoliangqinyi": {}, "renshu": {}, "shalangjue": {}, "shayi": {},
	"shengcaizhidao": {}, "shenghuolingfa": {}, "sifangzalu": {}, "stGammaSutra": {},
	"tiezhangbanggui": {}, "wudujing": {}, "yangsheshu": {}, "yangxinjue": {},
	"yongyemishu": {}, "youmingjiaoyi": {}, "yunlongxinfa": {}, "zhengqijue": {},
}

func skillClassTokens(classify string) []string {
	if classify == "" {
		return nil
	}
	return strings.FieldsFunc(classify, func(r rune) bool { return r == ',' || r == '#' })
}

func isBaseSkill(id string) bool {
	_, ok := officialBaseSkills[id]
	return ok
}

func isSelfCreatedSkill(id string) bool {
	return strings.Contains(id, "_selfCreatedSkill_") || strings.Contains(id, "__selfCreatedSkill")
}

func containsToken(tokens []string, wanted string) bool {
	for _, token := range tokens {
		if strings.TrimSpace(token) == wanted {
			return true
		}
	}
	return false
}

// GetInsightData implements get_insight_data.
func (s *Service) GetInsightData(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, state, err := s.readInsight(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	active := make([]any, 0, len(state.Active))
	for _, record := range state.Active {
		if record != nil {
			active = append(active, record)
		}
	}
	return map[string]any{
		"meditateenergyNum": role.Currency("meditateenergy"),
		"fusedCount":        state.FusedCount,
		"realmLevel":        state.RealmLevel,
		"activeInsights":    active,
		"currencyVersion":   currencyVersion(role),
	}, nil
}

// StartInsight implements start_insight. The numbers (time, proficiency) are
// recomputed from the embedded tables; client-supplied values are ignored.
// A lost-response retry with the same signature within startReplayTTL replays
// the successful response instead of failing with "already in progress".
func (s *Service) StartInsight(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	insight := objectParam(body, "insightData")
	if insight == nil {
		return nil, fail("领悟参数错误")
	}
	zhaoID := stringParam(insight, "zhaoId")
	if zhaoID == "" || !s.content.HasZhao(zhaoID) {
		return nil, fail("招式不存在")
	}
	canyeID := stringParam(insight, "canyeId")
	if canyeID == "" {
		canyeID = zhaoID + "canye"
	}
	if canyeID != zhaoID+"canye" {
		return nil, fail("残页与招式不匹配")
	}
	canye, ok := s.content.Canye(canyeID)
	if !ok {
		return nil, fail("残页不存在")
	}
	canyeNum := intAt(insight, "canyeCost")
	energyCost := intAt(insight, "meditateenergyCost")
	if canyeNum < 0 || energyCost < 0 {
		return nil, fail("参数异常")
	}
	if canyeNum == 0 && energyCost == 0 {
		return nil, fail("请至少投入一张残页或一点尘世感悟")
	}
	if canyeNum > 0 && canye.CostTimeBase <= 0 {
		return nil, fail("残页配置缺少领悟时长")
	}
	requestID := stringParam(body, "requestId", "request_id")
	if requestID == "" {
		requestID = stringParam(insight, "requestId", "request_id")
	}
	sig := startSignature(zhaoID, canyeID, canyeNum, energyCost, requestID)

	role, state, err := s.readInsight(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if replay := replayStart(state, sig, s.now()); replay != nil {
		return replay, nil
	}
	if len(state.Active) > 0 {
		return nil, fail("当前已在领悟中，请先完成或取消")
	}
	if pages := residualPages(role, canyeID); canyeNum > pages {
		return nil, fail("残页数量不足")
	}
	balance := role.Currency("meditateenergy")
	if energyCost > balance {
		return nil, fail("尘世感悟不足")
	}
	level, ok := s.content.Level(int(state.RealmLevel))
	if !ok {
		return nil, fail("领悟境界配置异常")
	}
	needTime := canye.CostTimeBase*canyeNum + s.content.powerCostTime*energyCost
	if needTime <= 0 {
		return nil, fail("领悟时间计算异常")
	}
	addExp := s.calcProficiency(level, canye, canyeNum, energyCost)
	startTime := s.nowUnix()
	record := map[string]any{
		"zhaoId":             zhaoID,
		"meditateenergyCost": energyCost,
		"canyeId":            canyeID,
		"startTime":          startTime,
		"canyeCost":          canyeNum,
		"needTime":           needTime,
		"addZhaoExp":         addExp,
	}
	if err := s.spendEnergy(ctx, accountID, userID, energyCost); err != nil {
		return nil, err
	}
	var response map[string]any
	replayed := false
	err = s.updateInsight(ctx, accountID, userID, func(role *roledata.Role, current *insightState) error {
		if replay := replayStart(current, sig, s.now()); replay != nil {
			replayed = true
			response = replay
			return nil
		}
		if len(current.Active) > 0 {
			return fail("当前已在领悟中，请先完成或取消")
		}
		current.Active = []map[string]any{record}
		current.Energy = role.Currency("meditateenergy")
		response = map[string]any{"currencyVersion": currencyVersion(role)}
		current.LastStart = map[string]any{
			"sig":       sig,
			"ts":        s.nowUnix(),
			"startTime": startTime,
			"zhaoId":    zhaoID,
			"resp":      response,
		}
		current.mark(s.now(), "start_insight",
			fmt.Sprintf("%s pages=%d energy=%d time=%ds exp=%d", zhaoID, canyeNum, energyCost, needTime, addExp))
		return nil
	})
	if err != nil {
		s.refundEnergy(ctx, accountID, userID, energyCost)
		return nil, err
	}
	if replayed {
		s.refundEnergy(ctx, accountID, userID, energyCost)
	}
	return response, nil
}

// CancelInsight implements cancel_insight. A repeated cancel for the same
// zhao within cancelReplayTTL replays the previous success instead of failing.
func (s *Service) CancelInsight(ctx context.Context, accountID string, userID int64, zhaoID string) (map[string]any, error) {
	if zhaoID == "" {
		return nil, fail("参数异常")
	}
	var response map[string]any
	err := s.updateInsight(ctx, accountID, userID, func(role *roledata.Role, current *insightState) error {
		index := activeIndex(current, zhaoID)
		if index < 0 {
			if replay := replayCancel(current, zhaoID, s.now()); replay != nil {
				response = replay
				return nil
			}
			return fail("当前没有招式正在领悟中，无法取消领悟")
		}
		record := current.Active[index]
		if start, need := intAt(record, "startTime"), intAt(record, "needTime"); s.nowUnix() >= start+need {
			return fail("领悟已完成，请直接领取")
		}
		current.Active = append(current.Active[:index], current.Active[index+1:]...)
		current.Energy = role.Currency("meditateenergy")
		response = map[string]any{"currencyVersion": currencyVersion(role)}
		current.LastCancel = map[string]any{
			"zhaoId": zhaoID,
			"ts":     s.nowUnix(),
			"resp":   response,
		}
		current.mark(s.now(), "cancel_insight", zhaoID+" cancelled (materials are not returned)")
		return nil
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

// CompleteInsight implements complete_insight. A repeated request for the same
// zhao within insightReplayTTL replays the previous proficiency instead of
// failing, so a lost response cannot swallow the reward.
func (s *Service) CompleteInsight(ctx context.Context, accountID string, userID int64, zhaoID string) (map[string]any, error) {
	if zhaoID == "" {
		return nil, fail("参数异常")
	}
	var response map[string]any
	err := s.updateInsight(ctx, accountID, userID, func(role *roledata.Role, current *insightState) error {
		index := activeIndex(current, zhaoID)
		if index < 0 {
			if current.LastDone != nil && stringAt(current.LastDone, "zhaoId") == zhaoID &&
				s.now().Sub(time.Unix(intAt(current.LastDone, "ts"), 0)) < insightReplayTTL {
				response = map[string]any{
					"currencyVersion": currencyVersion(role),
					"addZhaoExp":      intAt(current.LastDone, "addZhaoExp"),
				}
				return nil
			}
			return fail("当前没有招式正在领悟中")
		}
		record := current.Active[index]
		finish := intAt(record, "startTime") + intAt(record, "needTime")
		if s.nowUnix()+2 < finish {
			return fail("领悟还未完成")
		}
		addExp := intAt(record, "addZhaoExp")
		current.Active = append(current.Active[:index], current.Active[index+1:]...)
		current.LastDone = map[string]any{
			"zhaoId":     zhaoID,
			"startTime":  intAt(record, "startTime"),
			"ts":         s.nowUnix(),
			"addZhaoExp": addExp,
		}
		current.LastCancel = nil
		current.mark(s.now(), "complete_insight", fmt.Sprintf("%s +%d", zhaoID, addExp))
		response = map[string]any{
			"currencyVersion": currencyVersion(role),
			"addZhaoExp":      addExp,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

// ExecuteFuse implements execute_fuse. The weekly cap is applied by trimming
// the credited amount, matching the Python server.
func (s *Service) ExecuteFuse(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	costs, ok := costMap(body, "fuseCost")
	if !ok {
		return nil, fail("融汇参数错误")
	}
	signature := fuseSignature(costs)
	role, state, err := s.readInsight(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if replay := replayFuse(state, signature, s.now()); replay != nil {
		return replay, nil
	}
	for _, cost := range costs {
		if cost.Amount <= 0 {
			continue
		}
		if _, ok := s.content.Canye(cost.ID); !ok {
			return nil, fail("残页不存在")
		}
		if pages := residualPages(role, cost.ID); cost.Amount > pages {
			return nil, fail("残页数量不足")
		}
	}
	level, ok := s.content.Level(int(state.RealmLevel))
	if !ok {
		return nil, fail("领悟境界配置异常")
	}
	gain := s.calcFuseEnergy(level, costs)
	if gain <= 0 {
		return nil, fail("这些残页无法融汇")
	}
	if level.WeeklyCap > 0 {
		if state.FusedCount >= level.WeeklyCap {
			return nil, fail("本周尘世感悟已达到最大值")
		}
		if state.FusedCount+gain > level.WeeklyCap {
			return nil, fail("已超过本周可获得尘世感悟数量，请减少残页")
		}
	}
	if err := s.addEnergy(ctx, accountID, userID, gain); err != nil {
		return nil, err
	}

	var response map[string]any
	replayed := false
	err = s.updateInsight(ctx, accountID, userID, func(role *roledata.Role, current *insightState) error {
		if replay := replayFuse(current, signature, s.now()); replay != nil {
			replayed = true
			response = replay
			return nil
		}
		level, ok := s.content.Level(int(current.RealmLevel))
		if !ok {
			return fail("领悟境界配置异常")
		}
		if level.WeeklyCap > 0 {
			if current.FusedCount >= level.WeeklyCap {
				return fail("本周尘世感悟已达到最大值")
			}
			if current.FusedCount+gain > level.WeeklyCap {
				return fail("已超过本周可获得尘世感悟数量，请减少残页")
			}
		}
		current.FusedCount += gain
		current.Energy = role.Currency("meditateenergy")
		response = map[string]any{
			"meditateenergyNum": current.Energy,
			"fusedCount":        current.FusedCount,
			"addNum":            gain,
			"currencyVersion":   currencyVersion(role),
		}
		current.LastFuse = map[string]any{
			"sig":  signature,
			"ts":   s.nowUnix(),
			"resp": response,
		}
		current.mark(s.now(), "execute_fuse",
			fmt.Sprintf("+%d energy (week %d/%d)", gain, current.FusedCount, level.WeeklyCap))
		return nil
	})
	if err != nil {
		s.refundEnergy(ctx, accountID, userID, gain)
		return nil, err
	}
	if replayed {
		// A concurrent request recorded the same fusion first.
		s.refundEnergy(ctx, accountID, userID, gain)
	}
	return response, nil
}

// AdvanceRealm implements advance_insight_realm. Conditions and costs come from
// the level table; skills are read from the role document.
func (s *Service) AdvanceRealm(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, state, err := s.readInsight(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	realm := state.RealmLevel
	if realm >= maxRealmLevel {
		return nil, fail("领悟境界已达最高")
	}
	if replay := replayAdvance(state, realm, s.now()); replay != nil {
		return replay, nil
	}
	level, ok := s.content.Level(int(realm))
	if !ok {
		return nil, fail("领悟境界配置异常")
	}
	if missing := s.advanceMissing(role, level); missing != "" {
		return nil, fail(missing)
	}
	for _, cost := range level.Cost {
		if cost.Amount <= 0 {
			continue
		}
		view, err := s.economy.CurrencyView(ctx, accountID, userID, cost.ID)
		if err != nil {
			return nil, fmt.Errorf("meridian: reading %s for realm advance: %w", cost.ID, err)
		}
		if view.Number < cost.Amount {
			return nil, fail("晋升材料不足")
		}
	}
	if err := s.spendResources(ctx, accountID, userID, level.Cost, "晋升"); err != nil {
		return nil, err
	}

	var response map[string]any
	advanced := false
	replayed := false
	err = s.updateInsight(ctx, accountID, userID, func(role *roledata.Role, current *insightState) error {
		if replay := replayAdvance(current, realm, s.now()); replay != nil {
			replayed = true
			response = replay
			return nil
		}
		if current.RealmLevel != realm {
			return fail("领悟境界已变化，请重试")
		}
		current.RealmLevel = realm + 1
		current.Energy = role.Currency("meditateenergy")
		advanced = true
		response = map[string]any{
			"realmLevel":        current.RealmLevel,
			"meditateenergyNum": current.Energy,
			"currencyVersion":   currencyVersion(role),
		}
		current.LastAdv = map[string]any{
			"ts":       s.nowUnix(),
			"newRealm": current.RealmLevel,
			"resp":     response,
		}
		current.mark(s.now(), "advance_insight_realm", fmt.Sprintf("%d -> %d", realm, current.RealmLevel))
		return nil
	})
	if err != nil {
		s.refundResources(ctx, accountID, userID, level.Cost)
		return nil, err
	}
	if replayed && !advanced {
		// A concurrent request advanced first; return its result and refund.
		s.refundResources(ctx, accountID, userID, level.Cost)
	}
	return response, nil
}

// readInsight loads a role and its insight state without writing.
func (s *Service) readInsight(ctx context.Context, accountID string, userID int64) (*roledata.Role, *insightState, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, nil, s.wrapRoleError("loading role", err)
	}
	return role, loadInsight(role, s.now()), nil
}

func (s *Service) updateInsight(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *insightState) error) error {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		state := loadInsight(role, s.now())
		if err := fn(role, state); err != nil {
			return err
		}
		return saveInsight(role, state)
	})
	if err != nil {
		return s.wrapRoleError("insight update", err)
	}
	return nil
}

func (s *Service) refundEnergy(ctx context.Context, accountID string, userID int64, n int64) {
	if n <= 0 {
		return
	}
	if err := s.addEnergy(ctx, accountID, userID, n); err != nil {
		s.log.Error("refunding meditateenergy", "account", accountID, "user", userID, "count", n, "err", err)
	}
}

// calcProficiency reproduces ActiveZhaoMeditateSystem:calAddZhaoExp.
func (s *Service) calcProficiency(level Level, canye Canye, canyeNum, energyNum int64) int64 {
	if canyeNum < 0 {
		canyeNum = 0
	}
	if energyNum < 0 {
		energyNum = 0
	}
	page := int64(math.Floor(float64(canye.Proficiency+level.CanyeProf) * float64(canyeNum)))
	power := int64(math.Floor(float64(s.content.powerProficiency+level.PowerProf) * float64(energyNum)))
	return page + power
}

// calcFuseEnergy reproduces InsightSystem::calcFuseProfitCount.
func (s *Service) calcFuseEnergy(level Level, costs []Cost) int64 {
	var total int64
	for _, cost := range costs {
		if cost.Amount <= 0 {
			continue
		}
		row, ok := s.content.Canye(cost.ID)
		if !ok {
			continue
		}
		if gain := row.Energy + level.CanyePower; gain > 0 {
			total += gain * cost.Amount
		}
	}
	return total
}

// advanceMissing reproduces AdvanceCondition:check.
func (s *Service) advanceMissing(role *roledata.Role, level Level) string {
	if level.NeedTotal == -1 {
		return "当前已达到最大等级"
	}
	learned := roleSkills(role)
	// 总收集数按客户端口径排除基本功(SKILL_TYPE_BASE)与自创武学。
	total := int64(0)
	for _, skill := range learned {
		if isBaseSkill(skill.id) || isSelfCreatedSkill(skill.id) {
			continue
		}
		total++
	}
	needTotal := int64(level.NeedTotal)
	if needTotal > 0 && total < needTotal {
		return fmt.Sprintf("还需收集 %d 门武学", needTotal-total)
	}
	for _, group := range level.NeedSkills {
		classType, subType, minLevel, need := group[0], group[1], group[2], group[3]
		if need <= 0 {
			continue
		}
		hit := int64(0)
		for _, skill := range learned {
			if skill.level < int64(minLevel) {
				continue
			}
			if isBaseSkill(skill.id) || isSelfCreatedSkill(skill.id) {
				continue
			}
			if _, special := officialSpecialSkills[skill.id]; special {
				continue
			}
			classify := s.content.SkillType(skill.id)
			tokens := skillClassTokens(classify)
			if len(tokens) == 0 {
				continue
			}
			// 知识类 (type 4/6/7) 在客户端不是 SKILL_TYPE_NORMAL, 不参与指定武学分组。
			if containsToken(tokens, "zhishi") {
				continue
			}
			matched := false
			switch classType {
			case 1:
				for _, allowed := range firstTypeWXClass[subType] {
					if containsToken(tokens, allowed) {
						matched = true
						break
					}
				}
			case 2:
				for _, allowed := range secondTypeWXClass[subType] {
					if containsToken(tokens, allowed) {
						matched = true
						break
					}
				}
				if !matched && containsToken(tokens, strconv.Itoa(subType)) {
					matched = true
				}
			}
			if matched {
				hit++
			}
		}
		if hit < int64(need) {
			return fmt.Sprintf("还需要 %d 门 %d 级武学（类型 %d）", int64(need)-hit, minLevel, subType)
		}
	}
	return ""
}

type learnedSkill struct {
	id    string
	level int64
}

func roleSkills(role *roledata.Role) []learnedSkill {
	raw, ok := role.Doc["skills"].(map[string]any)
	if !ok {
		return nil
	}
	out := make([]learnedSkill, 0, len(raw))
	for id, value := range raw {
		entry, ok := value.(map[string]any)
		if !ok {
			continue
		}
		exp := floatAt(entry, "exp")
		out = append(out, learnedSkill{id: id, level: skillLevel(exp)})
	}
	return out
}

// skillLevel reproduces Skill:getLv (Skill.lua:1074).
func skillLevel(exp float64) int64 {
	if exp < 8 {
		return int64(exp)
	}
	return int64(math.Floor(math.Cbrt((exp - 1) / 0.015)))
}

// residualPages counts a residual page stack. Pages live in the client's
// zhaoShuXiang box; when the document has no such field at all the generic item
// containers are used instead (older/imported saves).
func residualPages(role *roledata.Role, itemID string) int64 {
	if raw, ok := role.Doc["zhaoShuXiang"].([]any); ok {
		var total int64
		for _, entry := range raw {
			object, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if id, _ := object["itemId"].(string); id != itemID {
				continue
			}
			if count, ok := numberToInt64(object["count"]); ok && count > 0 {
				total += count
			}
		}
		return total
	}
	return role.ItemCount(itemID)
}

func activeIndex(state *insightState, zhaoID string) int {
	for index, record := range state.Active {
		if stringAt(record, "zhaoId") == zhaoID {
			return index
		}
	}
	return -1
}

func startSignature(zhaoID, canyeID string, canyeNum, energyCost int64, requestID string) string {
	return fmt.Sprintf("%s|%s|%d|%d|%s", zhaoID, canyeID, canyeNum, energyCost, strings.TrimSpace(requestID))
}

func replayStart(state *insightState, sig string, now time.Time) map[string]any {
	if state == nil || state.LastStart == nil || stringAt(state.LastStart, "sig") != sig {
		return nil
	}
	if now.Sub(time.Unix(intAt(state.LastStart, "ts"), 0)) >= startReplayTTL {
		return nil
	}
	startTime := intAt(state.LastStart, "startTime")
	zhaoID := stringAt(state.LastStart, "zhaoId")
	found := false
	for _, record := range state.Active {
		if stringAt(record, "zhaoId") == zhaoID && intAt(record, "startTime") == startTime {
			found = true
			break
		}
	}
	if !found {
		return nil
	}
	response, ok := state.LastStart["resp"].(map[string]any)
	if !ok {
		return nil
	}
	return copyResponse(response)
}

func replayCancel(state *insightState, zhaoID string, now time.Time) map[string]any {
	if state == nil || state.LastCancel == nil || stringAt(state.LastCancel, "zhaoId") != zhaoID {
		return nil
	}
	ts := intAt(state.LastCancel, "ts")
	if now.Sub(time.Unix(ts, 0)) >= cancelReplayTTL {
		return nil
	}
	if state.LastDone != nil && intAt(state.LastDone, "ts") > ts {
		return nil
	}
	response, ok := state.LastCancel["resp"].(map[string]any)
	if !ok {
		return nil
	}
	return copyResponse(response)
}

func replayFuse(state *insightState, signature string, now time.Time) map[string]any {
	if state.LastFuse == nil || stringAt(state.LastFuse, "sig") != signature {
		return nil
	}
	if now.Sub(time.Unix(intAt(state.LastFuse, "ts"), 0)) >= fuseReplayTTL {
		return nil
	}
	response, ok := state.LastFuse["resp"].(map[string]any)
	if !ok {
		return nil
	}
	return copyResponse(response)
}

func replayAdvance(state *insightState, realm int64, now time.Time) map[string]any {
	if state.LastAdv == nil || intAt(state.LastAdv, "newRealm") != realm {
		return nil
	}
	if now.Sub(time.Unix(intAt(state.LastAdv, "ts"), 0)) >= advanceReplayTTL {
		return nil
	}
	response, ok := state.LastAdv["resp"].(map[string]any)
	if !ok {
		return nil
	}
	return copyResponse(response)
}

func fuseSignature(costs []Cost) string {
	sorted := append([]Cost(nil), costs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	raw, err := json.Marshal(sorted)
	if err != nil {
		return fmt.Sprintf("%v", sorted)
	}
	return string(raw)
}

func stringAt(body map[string]any, key string) string {
	if body == nil {
		return ""
	}
	return stringParam(body, key)
}

func floatAt(body map[string]any, key string) float64 {
	value, ok := body[key]
	if !ok {
		return 0
	}
	number, ok := numberToFloat(value)
	if !ok {
		return 0
	}
	return number
}

func (s *insightState) mark(now time.Time, action, detail string) {
	s.Log = append(s.Log, map[string]any{
		"t": now.Unix(),
		"a": action,
		"d": detail,
	})
}
