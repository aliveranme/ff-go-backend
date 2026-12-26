package contentfill

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// materialLimitBase 是储宝库 1 级的建材上限兜底 (sectBuildInfo 的真值)。
	materialLimitBase int64 = 360
)

// buildProgress 是角色档 _teacherBuild.builds[id] 的只读视图。
type buildProgress struct {
	Exp int64
}

// teacherBuildOf 读取角色档里的师门建设账 (social 模块的同一字段)。
func teacherBuildOf(role *roledata.Role) (familyID string, builds map[string]buildProgress, featscount int64, raw map[string]any) {
	raw = subMap(role, teacherBuildKey)
	familyID = asString(raw["familyId"])
	featscount = asInt(raw["featscount"])
	builds = map[string]buildProgress{}
	if rows, ok := raw["builds"].(map[string]any); ok {
		for id, value := range rows {
			entry, ok := value.(map[string]any)
			if !ok {
				continue
			}
			builds[id] = buildProgress{Exp: asInt(entry["exp"])}
		}
	}
	return familyID, builds, featscount, raw
}

// ensureTeacherBuild 返回可写的 _teacherBuild 子对象, 保留社交模块的未知字段。
func ensureTeacherBuild(role *roledata.Role) map[string]any {
	sub := subMap(role, teacherBuildKey)
	role.Doc[teacherBuildKey] = sub
	if _, ok := sub["builds"].(map[string]any); !ok {
		sub["builds"] = map[string]any{}
	}
	return sub
}

// buildLevels 用 sectBuildInfo 的修筑度门槛现算等级 (与官方 getBuildingLevel 同口径)。
func (s *Service) buildLevels(builds map[string]buildProgress) map[string]int64 {
	out := make(map[string]int64, len(builds))
	for id, progress := range builds {
		if building, ok := s.content.building(id); ok {
			level, _ := building.level(progress.Exp)
			out[id] = level
			continue
		}
		out[id] = 0
	}
	return out
}

// validFamilyID 复刻官方对 familyId 的校验: 必填, 且不能是 youxia/seclusion。
func validFamilyID(familyID string) error {
	if familyID == "" || familyID == "youxia" || familyID == "seclusion" {
		return fail("参数异常")
	}
	return nil
}

// TeacherBuildItems 实现 get_teacherBuild_items:
// 只回数量 > 0 的建材 (官方 if ($myCurrency > 0)), itemId 是 bmaterials1..6。
func (s *Service) TeacherBuildItems(ctx context.Context, accountID string, userID int64, req teacherBuildRequest) ([]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("contentfill: loading role: %w", err)
	}
	docFamily, builds, _, _ := teacherBuildOf(role)
	familyID := req.FamilyID
	if familyID == "" {
		familyID = docFamily
	}
	if err := validFamilyID(familyID); err != nil {
		return nil, err
	}
	levels := s.buildLevels(builds)
	limits := s.content.materialLimits(levels)
	snapshot, err := s.ledger.Snapshot(ctx, accountID, roleBucket(userID))
	if err != nil {
		return nil, fmt.Errorf("contentfill: reading material balances: %w", err)
	}
	rows := make([]any, 0, len(materialAttrs))
	for _, attr := range materialAttrs {
		count := snapshot[attr]
		if count <= 0 {
			continue
		}
		limit := limits[attr]
		if limit <= 0 {
			limit = materialLimitBase
		}
		rows = append(rows, map[string]any{
			"itemId":     attr,
			"name":       s.content.materialName(attr),
			"count":      count,
			"countLimit": limit,
		})
	}
	return rows, nil
}

// featJudgeValue 按 featInfo.Completion[0] 的属性取真账 (官方 checkWhetherMeetConditions)。
func (s *Service) featJudgeValue(ctx context.Context, accountID string, userID int64, role *roledata.Role, attr string) (int64, error) {
	// 同口径读取：钱包账本与角色档顶层货币取较大值。shop 门派兑换等写角色档，
	// contentfill/social 写钱包；只读其中一份会让名绩门槛永远不达标（G7-469）。
	both := func(currency string) (int64, error) {
		value, err := s.balance(ctx, accountID, userID, currency)
		if err != nil {
			return 0, err
		}
		if roleValue := role.Currency(currency); roleValue > value {
			value = roleValue
		}
		return value, nil
	}
	switch attr {
	case "", "sgbpoint":
		return both("sgbpoint")
	case "reputation":
		return both("reputation")
	case "srenown":
		return both("renown")
	case "sdonate":
		return both("donate")
	case "noloyalsect":
		family, _ := role.Doc["family"].(map[string]any)
		if len(family) > 0 && (asString(family["name"]) != "" || asString(family["id"]) != "") {
			return 0, nil
		}
		return 1, nil
	default:
		return 0, nil
	}
}

// classLevelFor 复刻 featClassLevel.lua 的职阶: 名绩点数达到的最高档。
func (s *Service) classLevelFor(featscount int64, familyID string) (level int64, name string) {
	for _, entry := range s.content.classLevels(familyID) {
		if featscount >= entry.Featscount {
			level = entry.ClassLevel
			name = entry.Text
		}
	}
	return level, name
}

// TeacherFeatInfo 实现 get_teacherFeat_info: list 元素只需 id 与 state,
// 其余字段 (label/title/text) 供客户端面板显示, 与 featInfo.lua 一致。
func (s *Service) TeacherFeatInfo(ctx context.Context, accountID string, userID int64, req featInfoRequest) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("contentfill: loading role: %w", err)
	}
	docFamily, _, featscount, _ := teacherBuildOf(role)
	familyID := req.FamilyID
	if familyID == "" {
		familyID = docFamily
	}
	if err := validFamilyID(familyID); err != nil {
		return nil, err
	}
	claimed := make(map[string]struct{})
	st := stateOf(role)
	for _, id := range st.Feat.Claimed {
		claimed[id] = struct{}{}
	}
	rows := make([]any, 0, len(s.content.featsAll()))
	ready := 0
	done := 0
	for _, entry := range s.content.featsAll() {
		state := int64(0)
		if _, ok := claimed[entry.ID]; ok {
			state = 2
			done++
		} else {
			attr, need := completionOf(entry)
			judge, err := s.featJudgeValue(ctx, accountID, userID, role, attr)
			if err != nil {
				return nil, err
			}
			if need <= 0 || judge >= need {
				state = 1
				ready++
			}
		}
		rows = append(rows, map[string]any{
			"id":        entry.ID,
			"goodsId":   entry.ID,
			"state":     state,
			"label":     entry.Label,
			"camp":      entry.Camp,
			"title":     entry.Title,
			"text":      entry.Text,
			"awardtext": entry.AwardText,
		})
	}
	level, className := s.classLevelFor(featscount, familyID)
	return map[string]any{
		"list":       rows,
		"count":      featscount,
		"featscount": featscount,
		"classLevel": level,
		"className":  className,
		"dataVer":    s.dataVer(),
	}, nil
}

// completionOf 取 featInfo.Completion 的第一条 (属性, 门槛)。
func completionOf(entry featEntry) (string, int64) {
	if len(entry.Completion) == 0 {
		return "", 0
	}
	attr := asString(entry.Completion[0])
	need := int64(0)
	if len(entry.Completion) >= 2 {
		need = asInt(entry.Completion[1])
	}
	return attr, need
}

// TeacherFeatReward 实现 get_teacherFeat_reward: 校验条件 → 真发货 → 记已领。
func (s *Service) TeacherFeatReward(ctx context.Context, accountID string, userID int64, req featRewardRequest) (map[string]any, error) {
	entry, ok := s.content.feat(req.FeatID)
	if !ok {
		return nil, fail("参数异常")
	}
	var payload map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		for _, id := range st.Feat.Claimed {
			if id == entry.ID {
				return fail("师门建树已解锁")
			}
		}
		attr, need := completionOf(entry)
		judge, err := s.featJudgeValue(ctx, accountID, userID, role, attr)
		if err != nil {
			return err
		}
		if need > 0 && judge < need {
			return fail("师门建树未解锁")
		}
		reward := make([]any, 0, len(entry.Awards))
		points := int64(0)
		for _, award := range entry.Awards {
			if award.ItemID == featscountKey || award.Key == featscountItem {
				points += award.Number
				continue
			}
			if award.ItemID != "" {
				role.AddItem(award.ItemID, award.Number)
			}
			reward = append(reward, map[string]any{
				"id":       award.ItemID,
				"goodsKey": award.Key,
				"num":      award.Number,
				"name":     award.Name,
			})
		}
		if points > 0 {
			sub := ensureTeacherBuild(role)
			sub[featscountKey] = asInt(sub[featscountKey]) + points
		}
		st.Feat.Claimed = append(st.Feat.Claimed, entry.ID)
		payload = map[string]any{
			"reward":     reward,
			"featscount": asInt(subMap(role, teacherBuildKey)[featscountKey]),
			"dataVer":    s.dataVer(),
			"msg":        "领取成功",
		}
		return storeState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// pursueRewards 解析 pursueEffectConfig.buildReward (只认 gbpoint/upresources)。
func pursueRewards(cfg pursueEffect) ([]map[string]any, bool) {
	if len(cfg.BuildReward) == 0 {
		return nil, false
	}
	rows := make([]map[string]any, 0, len(cfg.BuildReward))
	for _, row := range cfg.BuildReward {
		if len(row) < 2 {
			return nil, false
		}
		id := asString(row[0])
		number := asInt(row[1])
		if (id != gbpoint && id != "upresources") || number < 0 {
			return nil, false
		}
		rows = append(rows, map[string]any{"id": id, "number": number})
	}
	return rows, true
}

// pursueEffectOf 按 115 撷英阁当前等级取 pursue 配置。
func (s *Service) pursueEffectOf(familyID string, builds map[string]buildProgress) (pursueEffect, bool) {
	building, ok := s.content.building(pursueBuildingID)
	if !ok {
		return pursueEffect{}, false
	}
	progress := builds[pursueBuildingID]
	level, _ := building.level(progress.Exp)
	if level < 1 {
		return pursueEffect{}, false
	}
	for _, effectID := range building.effectsAt(level) {
		if cfg, ok := s.content.pursueEffect(effectID); ok {
			return cfg, true
		}
	}
	return pursueEffect{}, false
}

// activeFamilyStates 返回该门派在本期生效的门派状态。
//
// 官方按全部门派建筑的修筑度总和升序取前 conditionValue 个; 本仓库只有当前
// 角色的师门建设档 (social 的 _teacherBuild), 没有跨角色门派建筑账, 所以排名
// 只在"本角色已知的门派"里进行 (单门派部署即当前门派)。这是文档里写明的差异。
func (s *Service) activeFamilyStates(familyID string) map[string]struct{} {
	active := map[string]struct{}{}
	if familyID == "" {
		return active
	}
	for id, cfg := range s.content.stateConfigs() {
		if cfg.ConditionValue <= 0 {
			continue
		}
		switch cfg.ConditionType {
		case 1:
			// score 已是当前门派建筑修筑度总和。
		case 2:
			// gbpoint 是角色账, 门派总额没有 Go 端口; 按 0 参与排名。
		default:
			continue
		}
		// 单门派集合: conditionValue>=1 即在前 N 名。
		if cfg.ConditionValue >= 1 {
			active[id] = struct{}{}
		}
	}
	return active
}

// conditionsOK 复刻 checkWhetherMeetConditions: 不认识的条件一律不放行。
func (s *Service) conditionsOK(conditions [][]any, active map[string]struct{}, classLevel int64) bool {
	for _, row := range conditions {
		if len(row) < 2 {
			return false
		}
		attr := asString(row[0])
		switch attr {
		case "factionstate":
			id := asString(row[1])
			if _, exists := s.content.stateConfigs()[id]; !exists {
				return false
			}
			if _, ok := active[id]; !ok {
				return false
			}
		case "classlevel":
			if classLevel < asInt(row[1]) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// SectRevitalizationInfo 实现 get_sectRevitalization_info。
func (s *Service) SectRevitalizationInfo(ctx context.Context, accountID string, userID int64, req sectInfoRequest) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("contentfill: loading role: %w", err)
	}
	docFamily, builds, featscount, _ := teacherBuildOf(role)
	familyID := req.FamilyID
	if familyID == "" {
		familyID = docFamily
	}
	if err := validFamilyID(familyID); err != nil {
		return nil, err
	}
	cfg, ok := s.pursueEffectOf(familyID, builds)
	if !ok {
		return nil, fail("名位不足，无法振兴门派")
	}
	rewards, ok := pursueRewards(cfg)
	if !ok {
		return nil, fail("名位不足，无法振兴门派")
	}
	active := s.activeFamilyStates(familyID)
	level, _ := s.classLevelFor(featscount, familyID)
	if !s.conditionsOK(cfg.Eligibility, active, level) {
		return nil, fail("门派目前不处于奋发向上状态，无法振兴门派")
	}
	day := s.naturalDay()
	roleKey := roleKey(accountID, userID)
	total, roleTimes, err := s.store.Counts(ctx, familyID, day, roleKey)
	if err != nil {
		return nil, err
	}
	limit := cfg.BuildGetRewardNum
	if total >= limit {
		return nil, fail("本日资源已分配完成，无资源可再分配")
	}
	rows := make([]any, 0, len(s.content.buildings.Buildings))
	for _, building := range s.content.buildings.Buildings {
		progress := builds[building.ID]
		lv, maxExp := building.level(progress.Exp)
		state := int64(1)
		if progress.Exp < maxExp {
			state = 0
		}
		rows = append(rows, map[string]any{
			"buildTypeId":     building.ID,
			"state":           state,
			"buildName":       building.Name,
			"buildLv":         lv,
			"buildCurrentExp": progress.Exp,
			"buildMaxExp":     maxExp,
		})
	}
	stateRows := make([]any, 0, len(active))
	for id := range active {
		stateCfg, ok := s.content.stateConfigs()[id]
		if !ok {
			continue
		}
		stateRows = append(stateRows, map[string]any{
			"id":   id,
			"name": stateCfg.Name,
			"text": stateCfg.Text,
			"icon": stateCfg.IconID,
		})
	}
	sort.Slice(stateRows, func(i, j int) bool {
		return asString(stateRows[i].(map[string]any)["id"]) < asString(stateRows[j].(map[string]any)["id"])
	})
	remaining := limit - total
	if remaining < 0 {
		remaining = 0
	}
	return map[string]any{
		"buildReward":        rewards,
		"buildConditionText": cfg.Buildtext,
		"buildingList":       rows,
		"familyStates":       stateRows,
		"familyTimes":        total,
		"roleTimes":          roleTimes,
		"remainingTimes":     remaining,
		"dataVer":            s.dataVer(),
	}, nil
}

// SectRevitalizationReward 实现 get_sectRevitalization_reward。
//
// 顺序: 校验 → 回执检查 → 占用门派/角色名额 → 昌盛度入账 → 写建筑修筑度与回执。
// 任一步失败都会补偿名额, 已入账的昌盛度按幂等键退款。
func (s *Service) SectRevitalizationReward(ctx context.Context, accountID string, userID int64, req sectRewardRequest) (map[string]any, error) {
	familyID := req.FamilyID
	buildTypeID := req.BuildTypeID
	if familyID == "" || buildTypeID == "" {
		return nil, failCode(1, "参数错误")
	}
	if err := validFamilyID(familyID); err != nil {
		return nil, err
	}
	building, ok := s.content.building(buildTypeID)
	if !ok {
		return nil, fail("建筑不存在")
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("contentfill: loading role: %w", err)
	}
	st := stateOf(role)
	_, builds, featscount, _ := teacherBuildOf(role)
	day := s.naturalDay()
	roleKey := roleKey(accountID, userID)
	receiptKey := "pursue|" + day + "|" + familyID + "|" + buildTypeID + "|" + roleKey
	if saved, ok := st.Receipts[receiptKey]; ok {
		return receiptPayload(saved), nil
	}
	cfg, ok := s.pursueEffectOf(familyID, builds)
	if !ok {
		return nil, fail("名位不足，无法振兴门派")
	}
	rewards, ok := pursueRewards(cfg)
	if !ok {
		return nil, fail("名位不足，无法振兴门派")
	}
	active := s.activeFamilyStates(familyID)
	level, _ := s.classLevelFor(featscount, familyID)
	if !s.conditionsOK(cfg.Eligibility, active, level) {
		return nil, fail("门派目前不处于奋发向上状态，无法振兴门派")
	}
	total, roleTimes, err := s.store.Counts(ctx, familyID, day, roleKey)
	if err != nil {
		return nil, err
	}
	limit := cfg.BuildGetRewardNum
	if total >= limit {
		return nil, fail("本日资源已分配完成，无资源可再分配")
	}
	if roleTimes > 0 {
		return nil, fail("本日已领取奖励，无法再次领取")
	}
	conditions := append([][]any(nil), cfg.BuildCondition...)
	for _, extra := range cfg.CondilevelCondition {
		if len(extra) < 2 {
			continue
		}
		for i := range conditions {
			if len(conditions[i]) >= 2 && asString(conditions[i][0]) == asString(extra[0]) {
				conditions[i][1] = asInt(conditions[i][1]) + asInt(extra[1])
				break
			}
		}
	}
	if !s.conditionsOK(conditions, active, level) {
		return nil, fail("尚未达成分配所需条件，无法进行分配")
	}
	progress := builds[buildTypeID]
	_, maxExp := building.level(progress.Exp)
	if maxExp > 0 && progress.Exp >= maxExp {
		return nil, fail("该建筑已达到满级，无法兴建，请重新选择")
	}
	gbAdd := int64(0)
	upAdd := int64(0)
	for _, row := range rewards {
		if asString(row["id"]) == gbpoint {
			gbAdd += asInt(row["number"])
		} else {
			upAdd += asInt(row["number"])
		}
	}
	afterExp := progress.Exp + upAdd
	if maxExp > 0 && afterExp > maxExp {
		afterExp = maxExp
	}
	actualUp := afterExp - progress.Exp

	total, roleTimes, err = s.store.Reserve(ctx, familyID, day, roleKey, limit)
	if err != nil {
		switch {
		case err == ErrDailyLimit:
			return nil, fail("本日资源已分配完成，无资源可再分配")
		case err == ErrAlreadyClaimed:
			return nil, fail("本日已领取奖励，无法再次领取")
		default:
			return nil, err
		}
	}
	creditKey := "contentfill:pursue:" + day + "|" + familyID + "|" + roleKey + "|" + buildTypeID
	credited := int64(0)
	if gbAdd > 0 {
		if _, err := s.credit(ctx, creditKey, accountID, userID, gbpoint, gbAdd, "sect revitalization "+buildTypeID); err != nil {
			_ = s.store.Release(ctx, familyID, day, roleKey)
			return nil, err
		}
		credited = gbAdd
	}

	var payload map[string]any
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		if saved, ok := st.Receipts[receiptKey]; ok {
			payload = receiptPayload(saved)
			return errAlreadySettled
		}
		sub := ensureTeacherBuild(role)
		buildRows, _ := sub["builds"].(map[string]any)
		entry, _ := buildRows[buildTypeID].(map[string]any)
		if entry == nil {
			entry = map[string]any{"buildTypeId": buildTypeID}
		}
		// 以当前盘上值为准, 防止并发/重试把修筑度写成旧值。
		before := asInt(entry["exp"])
		after := before + actualUp
		if maxExp > 0 && after > maxExp {
			after = maxExp
		}
		entry["exp"] = after
		buildRows[buildTypeID] = entry
		applied := make([]map[string]any, 0, 2)
		if gbAdd > 0 {
			applied = append(applied, map[string]any{"id": gbpoint, "number": gbAdd})
		}
		if after > before {
			applied = append(applied, map[string]any{"id": "upresources", "number": after - before})
		}
		gbbalance := int64(0)
		if value, err := s.balance(ctx, accountID, userID, gbpoint); err == nil {
			gbbalance = value
		}
		saved := receipt{
			BuildTypeID:     buildTypeID,
			BuildTeacherExp: after,
			GBPoint:         gbAdd,
			GBPointBalance:  gbbalance,
			FamilyTimes:     total,
			RoleTimes:       roleTimes,
			AppliedReward:   applied,
			Reward:          rewardRows(rewards),
		}
		st.Receipts[receiptKey] = saved
		payload = map[string]any{
			"reward":          rewardRows(rewards),
			"appliedReward":   applied,
			"buildTypeId":     buildTypeID,
			"buildTeacherExp": after,
			"gbpoint":         gbbalance,
			"familyTimes":     total,
			"roleTimes":       roleTimes,
			"msg":             "兴建成功",
			"dataVer":         s.dataVer(),
		}
		return storeState(role, st)
	})
	if err != nil {
		if errors.Is(err, errAlreadySettled) {
			_ = s.store.Release(ctx, familyID, day, roleKey)
			return payload, nil
		}
		_ = s.store.Release(ctx, familyID, day, roleKey)
		if credited > 0 {
			_, _ = s.ledger.Debit(ctx, walletEntryRefund(accountID, userID, creditKey, credited))
		}
		return nil, err
	}
	return payload, nil
}

var errAlreadySettled = fmt.Errorf("contentfill: revitalization already settled")

func rewardRows(rewards []map[string]any) [][]any {
	rows := make([][]any, 0, len(rewards))
	for _, row := range rewards {
		rows = append(rows, []any{asString(row["id"]), asInt(row["number"])})
	}
	return rows
}

func receiptPayload(saved receipt) map[string]any {
	applied := saved.AppliedReward
	if applied == nil {
		applied = []map[string]any{}
	}
	return map[string]any{
		"reward":          saved.Reward,
		"appliedReward":   applied,
		"buildTypeId":     saved.BuildTypeID,
		"buildTeacherExp": saved.BuildTeacherExp,
		"gbpoint":         saved.GBPointBalance,
		"familyTimes":     saved.FamilyTimes,
		"roleTimes":       saved.RoleTimes,
		"msg":             "兴建成功",
	}
}
