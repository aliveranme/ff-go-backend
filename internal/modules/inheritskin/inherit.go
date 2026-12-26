package inheritskin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/shenbing"
)

// idempotentInheritWindowMS 是官方客户端 inherit 重试(RETRY)的幂等窗口。
// 90 秒内、同一份 roleData 的重复提交只算一次传承 (Python 审查同口径)。
const idempotentInheritWindowMS int64 = 90_000

// CanInherit 实现 canInherit: 官方校验 + 客户端/攻略门槛, 成功返回可传承状态。
//
// 官方 RoleController::canInherit 要求正文带 currencyVersion, 缺省回 fail("参数异常");
// 失败码沿用 checkCanInherit: 3 用户数据不存在 / 4 数据异常 / 5 传承角色不存在 /
// 6 已经完成传承 / 7 邮驿有未领附件 / 8 服务器异常 / 9 正在领悟。
func (s *Service) CanInherit(ctx context.Context, accountID string, userID, currencyVersion int64) (map[string]any, error) {
	if currencyVersion <= 0 {
		return nil, fail("参数异常")
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return nil, failCode(3, "用户数据不存在")
		}
		return nil, fmt.Errorf("inheritskin: loading role %q/%d: %w", accountID, userID, err)
	}
	count, err := s.checkEligibility(ctx, role, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"canInherit":   true,
		"inheritCount": count,
		"needLv":       s.content.NeedLevel(count),
	}, nil
}

// checkEligibility 复刻 checkCanInherit 与客户端三层养成闸, 返回已传承次数。
func (s *Service) checkEligibility(ctx context.Context, role *roledata.Role, accountID string, userID int64) (int64, error) {
	finished, err := s.store.finishedChain(ctx, accountID)
	if err != nil {
		return 0, err
	}
	count := int64(len(finished))

	if count >= int64(s.content.Inheritance.MaxCount) {
		return 0, fail("已经传承五次，无法继续传承")
	}
	need := s.content.NeedLevel(count)
	if lv := role.Int("lv"); lv < need {
		return 0, fail(fmt.Sprintf("需要达到%d级方可传承", need))
	}
	if err := meridianGate(role); err != nil {
		return 0, err
	}
	if err := s.childReady(role); err != nil {
		return 0, err
	}

	pending, hasPending, err := s.store.pendingChain(ctx, accountID)
	if err != nil {
		return 0, err
	}
	if !hasPending {
		if len(finished) > 0 && finished[len(finished)-1].OldUserID == userID {
			return 0, failCode(6, "当前角色已经完成传承,请重启游戏。")
		}
		return 0, failCode(5, "传承角色不存在")
	}
	_ = pending

	if err := s.mailGate(ctx, accountID, userID); err != nil {
		return 0, err
	}
	if err := insightGate(role); err != nil {
		return 0, err
	}
	return count, nil
}

// meridianGate 复刻 Role_Inherit:canInherit 的破境/冲脉闸。
func meridianGate(role *roledata.Role) error {
	mirror := objectOf(role.Doc[clientMirrorKey])
	if mirror == nil {
		return nil
	}
	if active, ok := boolOf(mirror["breakThroughState"]); ok && active {
		return fail("目前处于破境状态中，请取消破境状态后再进行传承")
	}
	if active, ok := boolOf(mirror["acupointActivateState"]); ok && active {
		return fail("目前处于冲脉状态中，请取消冲脉状态后再进行传承")
	}
	return nil
}

// insightGate 复刻 checkCanInherit 的「正在领悟招式」闸 (经脉模块的 _insight)。
func insightGate(role *roledata.Role) error {
	raw := role.String(insightKey)
	if raw == "" {
		return nil
	}
	var state struct {
		Active []map[string]any `json:"activeInsights"`
	}
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return nil
	}
	if len(state.Active) > 0 {
		return fail("正在领悟招式，请终止后再进行传承")
	}
	return nil
}

// childReady 复刻 InheritAttrLayer/InheritConfirmLayer 的养成闸:
// 四项属性满值 + 亲密度 >= 37。
func (s *Service) childReady(role *roledata.Role) error {
	inherit := objectOf(role.Doc["inherit"])
	if inherit == nil {
		return fail("还没有领养孩子")
	}
	missing := make([]string, 0, len(s.content.Inheritance.ChildAttrs))
	for _, key := range s.content.Inheritance.ChildAttrs {
		max := intOf(inherit[key+"Max"])
		if max <= 0 {
			max = 100
		}
		if intOf(inherit[key]) < max {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return fail("孩子还没培养好（" + strings.Join(missing, "、") + " 未满）")
	}
	intimacy := intOf(inherit["intimacy"])
	if intimacy < s.content.Inheritance.ChildIntimacy {
		return fail(fmt.Sprintf("亲近度不足，无法传承（%d/%d）", intimacy, s.content.Inheritance.ChildIntimacy))
	}
	return nil
}

// mailGate 复刻 checkHasUnreceivedEmail: 有未领取附件时禁止传承。
func (s *Service) mailGate(ctx context.Context, accountID string, userID int64) error {
	if s.mail == nil {
		return nil
	}
	rewards, err := s.mail.RewardsList(ctx, accountID, userID)
	if err != nil {
		s.log.Warn("inheritskin: checking mailbox", "account", accountID, "userid", userID, "err", err)
		return failCode(8, "服务器异常，请重试")
	}
	if hasUnclaimedRewards(rewards) {
		return failCode(7, "江湖邮驿中有附件未领取，请领取后再来传承")
	}
	return nil
}

func hasUnclaimedRewards(rewards mailbox.Rewards) bool {
	return len(rewards.LocItems) > 0 || len(rewards.NetItems) > 0 ||
		len(rewards.LocAttrs) > 0 || len(rewards.NetAttrs) > 0 ||
		len(rewards.NewCurrencies) > 0 || len(rewards.TitleItems) > 0
}

// CreateNextRole 实现 createNextRoleTask (官方 RoleController::begin)。
func (s *Service) CreateNextRole(ctx context.Context, accountID string, userID int64, name string) (map[string]any, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fail("开启传承的名称不能为空。")
	}
	if utf8.RuneCountInString(name) > s.content.Inheritance.MaxNameRunes {
		return nil, failCode(545, "名字不合法，请重新取名")
	}
	if _, hit := shenbing.BlockedWordIn(name); hit {
		return nil, failCode(540, name+"是非法词汇，请更换后再试")
	}

	unlock := s.locks.lock(accountID)
	defer unlock()

	finished, err := s.store.finishedChain(ctx, accountID)
	if err != nil {
		return nil, err
	}
	count := int64(len(finished))
	if count >= int64(s.content.Inheritance.MaxCount) {
		return nil, fail("最多只能开启5次传承过程。")
	}
	// 官方 begin 的传承间隔: 上一代角色「创建」到现在的天数。
	// 上一代角色的创建时间就是上一次传承完成时间 (传承时 inserttm = NOW())。
	if count > 0 {
		last := finished[count-1]
		need := s.content.IntervalDays(count)
		elapsedDays := (nowMillis(s.now()) - last.FinishedAtMS) / (24 * 60 * 60 * 1000)
		if elapsedDays < need {
			return nil, fail("传承时间过快，可联系客服进行咨询")
		}
	}

	pending, hasPending, err := s.store.pendingChain(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if hasPending {
		// 官方 errcode 3: 已有未完成的传承, 回名字与新角色 userid 让客户端继续。
		return nil, failWith(3, "", map[string]any{
			"name":   pending.NewName,
			"userid": pending.NewUserID,
		})
	}

	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	step, err := s.store.createPending(ctx, createPendingInput{
		AccountID: accountID,
		OldUserID: userID,
		OldName:   role.String("name"),
		NewName:   name,
		NowMS:     nowMillis(s.now()),
	})
	switch {
	case errors.Is(err, ErrPendingExists):
		existing, ok, readErr := s.store.pendingChain(ctx, accountID)
		if readErr != nil {
			return nil, readErr
		}
		if ok {
			return nil, failWith(3, "", map[string]any{
				"name":   existing.NewName,
				"userid": existing.NewUserID,
			})
		}
		return nil, fail("创建新角色失败")
	case errors.Is(err, errNameTaken):
		return nil, failCode(540, "名字已被使用")
	case err != nil:
		return nil, err
	}
	s.log.Info("inheritskin: heir named", "account", accountID, "userid", userID,
		"heir", step.NewUserID, "name", step.NewName)
	return map[string]any{"userid": step.NewUserID, "name": step.NewName}, nil
}

// FinishRequest 是 finishNextRoleTask 的正文。
type FinishRequest struct {
	RoleData        any
	DataVer         int64
	CurrencyVersion int64
}

// FinishedInheritance 是一次传承完成的结果。
type FinishedInheritance struct {
	InheritCount int64
	UserID       int64
	Idempotent   bool
}

// FinishNextRole 实现 finishNextRoleTask (官方 RoleController::end)。
//
// 官方要求正文带 roleData(新角色档)、dataVer、currencyVersion, 缺一即
// errcode 5「传承数据异常」。本后端把客户端交上来的角色档落到继承人的
// userid 下, 并把退隐角色快照写进传承链, 完成一次可追溯的传承。
func (s *Service) FinishNextRole(ctx context.Context, accountID string, userID int64, req FinishRequest) (FinishedInheritance, error) {
	if req.DataVer <= 0 || req.CurrencyVersion <= 0 {
		return FinishedInheritance{}, failCode(5, "传承数据异常,有问题请联系客服。")
	}
	doc, tail, isArray, raw, err := decodeRoleData(req.RoleData)
	if err != nil {
		return FinishedInheritance{}, failCode(5, "传承数据异常,有问题请联系客服。")
	}
	digest := roleDigest(raw)
	nowMS := nowMillis(s.now())

	unlock := s.locks.lock(accountID)
	defer unlock()

	finished, err := s.store.finishedChain(ctx, accountID)
	if err != nil {
		return FinishedInheritance{}, err
	}
	count := int64(len(finished))

	// 客户端 inherit 带 RETRY: 90 秒内同一份 roleData 的重发不重复计次。
	if len(finished) > 0 {
		last := finished[len(finished)-1]
		if last.RoleDigest != "" && last.RoleDigest == digest && nowMS-last.FinishedAtMS < idempotentInheritWindowMS {
			return FinishedInheritance{InheritCount: count, UserID: last.NewUserID, Idempotent: true}, nil
		}
	}
	if count >= int64(s.content.Inheritance.MaxCount) {
		return FinishedInheritance{}, fail("最多只能开启5次传承过程。")
	}

	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return FinishedInheritance{}, err
	}

	pending, hasPending, err := s.store.pendingChain(ctx, accountID)
	if err != nil {
		return FinishedInheritance{}, err
	}
	if !hasPending {
		// GM/强制传承面板直接调 finishNextRoleTask, 没有先取名:
		// 用新角色档里的名字隐式补一条待完成记录。
		heirName := strings.TrimSpace(stringOf(doc["name"]))
		if heirName == "" {
			heirName = "继承者"
		}
		if _, hit := shenbing.BlockedWordIn(heirName); hit {
			return FinishedInheritance{}, failCode(540, heirName+"是非法词汇，请更换后再试")
		}
		step, createErr := s.store.createPending(ctx, createPendingInput{
			AccountID: accountID,
			OldUserID: userID,
			OldName:   role.String("name"),
			NewName:   heirName,
			NowMS:     nowMS,
		})
		if errors.Is(createErr, errNameTaken) {
			heirName = fmt.Sprintf("%s%d", heirName, count+1)
			step, createErr = s.store.createPending(ctx, createPendingInput{
				AccountID: accountID,
				OldUserID: userID,
				OldName:   role.String("name"),
				NewName:   heirName,
				NowMS:     nowMS,
			})
		}
		if createErr != nil {
			return FinishedInheritance{}, createErr
		}
		pending = step
	}

	if _, hit := shenbing.BlockedWordIn(pending.NewName); hit {
		return FinishedInheritance{}, failCode(540, pending.NewName+"是非法词汇，请更换后再试")
	}

	newCount := count + 1
	snapshot, err := json.Marshal(role.Doc)
	if err != nil {
		return FinishedInheritance{}, fmt.Errorf("inheritskin: snapshotting retired role: %w", err)
	}
	parents := parentSkills(role)
	history := make([]ChainStep, 0, len(finished)+1)
	history = append(history, finished...)
	history = append(history, ChainStep{
		AccountID:    accountID,
		OldUserID:    userID,
		OldName:      role.String("name"),
		NewUserID:    pending.NewUserID,
		NewName:      pending.NewName,
		Status:       chainFinished,
		RoleAttr:     snapshot,
		ParentSkills: parents,
		RoleDigest:   digest,
		FinishedAtMS: nowMS,
	})
	heirDoc, err := heirDocument(doc, tail, isArray, pending.NewUserID, pending.NewName, newCount, role, history)
	if err != nil {
		return FinishedInheritance{}, failCode(5, "传承数据异常,有问题请联系客服。")
	}
	if err := s.writeHeirSave(ctx, accountID, pending.NewUserID, heirDoc); err != nil {
		return FinishedInheritance{}, err
	}

	if err := s.store.finishPending(ctx, finishInput{
		AccountID:    accountID,
		Seq:          pending.Seq,
		RoleAttr:     snapshot,
		ParentSkills: parents,
		RoleDigest:   digest,
		NowMS:        nowMS,
	}); err != nil {
		return FinishedInheritance{}, err
	}

	s.log.Info("inheritskin: inheritance finished", "account", accountID,
		"from", userID, "to", pending.NewUserID, "count", newCount)
	return FinishedInheritance{InheritCount: newCount, UserID: pending.NewUserID}, nil
}

// writeHeirSave 把客户端交上来的新角色档落到继承人 userid 下 (官方 UPDATE tbl_user)。
func (s *Service) writeHeirSave(ctx context.Context, accountID string, heirUserID int64, document []byte) error {
	if s.saves == nil {
		return fmt.Errorf("inheritskin: save store is not configured")
	}
	if err := s.saves.PutRoleSave(ctx, saves.RoleSave{
		AccountID: accountID,
		UserID:    heirUserID,
		SlotIndex: s.heirSlot(ctx, accountID),
		Document:  document,
	}); err != nil {
		return fmt.Errorf("inheritskin: writing heir role save: %w", err)
	}
	return nil
}

// AncestorAttributes 实现 get_chuanchen_user_info:
// 按客户端要的 key 列表回历代前辈的属性 (官方按 roleid DESC 查再 array_reverse)。
func (s *Service) AncestorAttributes(ctx context.Context, accountID string, keys []string) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(keys))
	finished, err := s.store.finishedChain(ctx, accountID)
	if err != nil {
		return nil, err
	}
	for _, step := range finished {
		doc := decodeRoleAttr(step.RoleAttr)
		row := make(map[string]any, len(keys))
		for _, key := range keys {
			switch key {
			case "zhengqi":
				row[key] = intOf(doc["zhengqi"])
			case "xingzhen":
				row[key] = normalizeXingzhen(doc["xingzhen"])
			default:
				if value, ok := doc[key]; ok {
					row[key] = value
				} else {
					row[key] = ""
				}
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// OtherSkills 实现 get_other_skills: 指定那一世前辈的江湖书页武学池。
//
// inheritIndex 与客户端 InheritConsultLayer 一致: 1 = 最老的前辈 (getChuanchenUserInfo
// 返回的数组也是 reverse 成「最老在前」)。
func (s *Service) OtherSkills(ctx context.Context, accountID string, inheritIndex int64) (map[string]any, error) {
	finished, err := s.store.finishedChain(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if len(finished) == 0 {
		return nil, failCode(2, "前辈记录不存在，请重新下载存档后再请教")
	}
	if inheritIndex <= 0 {
		inheritIndex = 1
	}
	if inheritIndex > int64(len(finished)) {
		return nil, failCode(2, "前辈记录不存在或已变化，请重新打开请教面板")
	}
	step := finished[inheritIndex-1]
	list := make(map[string]any, len(step.ParentSkills))
	for _, skill := range step.ParentSkills {
		list[skill.ID] = skill.Exp
	}
	return map[string]any{
		"userid":       step.OldUserID,
		"list":         list,
		"inheritIndex": inheritIndex,
	}, nil
}

// StudyOtherSkill 实现 study_other_skill: 向前辈请教一门他真实拥有的武学。
func (s *Service) StudyOtherSkill(ctx context.Context, accountID string, userID int64, ancestorUserID int64, skillID string) (map[string]any, error) {
	skillID = strings.TrimSpace(skillID)
	if ancestorUserID <= 0 || skillID == "" {
		return nil, fail("参数错误")
	}
	finished, err := s.store.finishedChain(ctx, accountID)
	if err != nil {
		return nil, err
	}
	pool := make(map[string]struct{})
	matched := false
	for _, step := range finished {
		if step.OldUserID != ancestorUserID {
			continue
		}
		matched = true
		for _, skill := range step.ParentSkills {
			pool[skill.ID] = struct{}{}
		}
	}
	if !matched {
		return nil, failCode(2, "前辈记录不存在或已变化，请重新打开请教面板")
	}
	if _, ok := pool[skillID]; !ok {
		return nil, failCode(2, "前辈没有这门武学")
	}
	if err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if !containsString(st.Studied, skillID) {
			st.Studied = append(st.Studied, skillID)
		}
		return saveState(role, st)
	}); err != nil {
		return nil, err
	}
	return map[string]any{"skill": skillID, "userid": ancestorUserID}, nil
}

// decodeRoleData 拆出客户端上行 roleData 的角色对象与数组尾段。
//
// 客户端偶尔多发一层 {"roleData": {...}}; 两种形状都接受。
func decodeRoleData(raw any) (doc map[string]any, tail []any, isArray bool, normalized any, err error) {
	if object, ok := raw.(map[string]any); ok {
		if inner, exists := object["roleData"]; exists {
			switch inner.(type) {
			case map[string]any, []any:
				raw = inner
			}
		}
	}
	switch value := raw.(type) {
	case map[string]any:
		if len(value) == 0 {
			return nil, nil, false, nil, errors.New("empty role object")
		}
		return value, nil, false, value, nil
	case []any:
		if len(value) == 0 {
			return nil, nil, false, nil, errors.New("empty role array")
		}
		doc, ok := value[0].(map[string]any)
		if !ok {
			return nil, nil, false, nil, fmt.Errorf("first role element is %T", value[0])
		}
		return doc, value[1:], true, value, nil
	default:
		return nil, nil, false, nil, fmt.Errorf("role data is %T", raw)
	}
}

// heirDocument 生成继承人角色档, 写入新的 userid/名字/传承次数，并按官方
// 客户端白名单重建服务端状态、补齐 inherit 模板与合并后的 inheritHistory。
func heirDocument(doc map[string]any, tail []any, isArray bool, heirUserID int64, name string, inheritCount int64, oldRole *roledata.Role, history []ChainStep) ([]byte, error) {
	sanitizeHeirDocument(doc, oldRole)
	projectInheritDocument(doc, history, heirUserID)
	doc["userid"] = json.Number(strconv.FormatInt(heirUserID, 10))
	doc["name"] = name
	doc["inheritCount"] = json.Number(strconv.FormatInt(inheritCount, 10))
	if !isArray {
		return json.Marshal(doc)
	}
	document := make([]any, 0, 1+len(tail))
	document = append(document, doc)
	document = append(document, tail...)
	return json.Marshal(document)
}

// roleDigest 计算一份角色档的稳定摘要 (map 键排序由 encoding/json 保证)。
func roleDigest(normalized any) string {
	raw, err := json.Marshal(normalized)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// decodeRoleAttr 把存的快照解回角色对象 (兼容对象/数组两种形状)。
func decodeRoleAttr(raw []byte) map[string]any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return map[string]any{}
	}
	switch typed := value.(type) {
	case map[string]any:
		return typed
	case []any:
		if len(typed) > 0 {
			if doc, ok := typed[0].(map[string]any); ok {
				return doc
			}
		}
	}
	return map[string]any{}
}

// normalizeXingzhen 保证 xingzhen.effectsCount.zhengqi 是对象 (客户端 pairs 遍历)。
func normalizeXingzhen(value any) map[string]any {
	empty := map[string]any{"effectsCount": map[string]any{"zhengqi": map[string]any{}}}
	xingzhen := objectOf(value)
	if xingzhen == nil {
		return empty
	}
	counts := objectOf(xingzhen["effectsCount"])
	if counts == nil {
		return empty
	}
	if objectOf(counts["zhengqi"]) == nil {
		return empty
	}
	return map[string]any{"effectsCount": map[string]any{"zhengqi": counts["zhengqi"]}}
}

// parentSkills 从角色档抽出可请教的江湖书页武学。
//
// 客户端 Role_Inherit:createInheritRole 只放 bookSkills.skills[id].belong == 0
// (江湖书页武学); belong == 1 是门派书页武学, 传承时剔除。没有 bookSkills 的
// 旧档按「所有已学武学」兜底 (doc.go 记差异)。
func parentSkills(role *roledata.Role) []ParentSkill {
	skills := objectOf(role.Doc["skills"])
	if len(skills) == 0 {
		return []ParentSkill{}
	}
	belong, hasBook := bookSkillBelong(role)
	out := make([]ParentSkill, 0, len(skills))
	for id, value := range skills {
		if strings.TrimSpace(id) == "" {
			continue
		}
		record := objectOf(value)
		exp := intOf(record["exp"])
		if exp <= 0 {
			continue
		}
		if hasBook {
			bookBelong, ok := belong[id]
			if !ok || bookBelong != 0 {
				continue
			}
		}
		out = append(out, ParentSkill{ID: id, Exp: exp})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// bookSkillBelong 读取客户端 bookSkills.skills[*].belong。
func bookSkillBelong(role *roledata.Role) (map[string]int64, bool) {
	book := objectOf(role.Doc["bookSkills"])
	if book == nil {
		return nil, false
	}
	skills := objectOf(book["skills"])
	if skills == nil {
		return nil, false
	}
	out := make(map[string]int64, len(skills))
	for id, value := range skills {
		out[id] = intOf(objectOf(value)["belong"])
	}
	return out, true
}

// containsString 判断字符串切片是否包含 value。
func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
