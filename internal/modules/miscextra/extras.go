package miscextra

import (
	"context"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// CheckEmailWhite 实现 POST/GET check_email_white (Python-only 客户端接口)。
//
// 客户端 BindingTestMailLayer:__bindingMail 把 data.auth 交给
// DebugConfig:setRoleType 做 tonumber(type)。白名单来自 _miscextra.emailAuth,
// 未登记邮箱一律 auth=0 (普通号), 是安全的默认拒绝。
func (s *Service) CheckEmailWhite(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	email := strings.ToLower(strings.TrimSpace(text(params["email"])))
	auth := int64(0)
	if email != "" {
		role, err := s.roles.Load(ctx, accountID, userID)
		if err != nil {
			return nil, fmt.Errorf("miscextra: loading role for email whitelist: %w", err)
		}
		st, err := loadState(role)
		if err != nil {
			return nil, err
		}
		auth = st.EmailAuth[email]
	}
	return map[string]any{"auth": auth}, nil
}

// PVPVerify 实现 POST /api/v5/pvp_roleData_verify
// (SelfcreatedController::verifySelfCreateSkill → SelfCreatedwx::verifySelfCreateSkill)。
//
// 官方逐条把客户端自创武学与 tbl_selfcreate_info 比对, 失败回 errcode 2
// "请公平公正的参与游戏"。本服没有那份服务端武学表, 因此做**结构性校验**
// (skill id/templateId 必须存在、roleAttrData 必须是对象) 并落一份快照;
// 不编造作弊阈值 (见 doc.go 的差距说明)。
func (s *Service) PVPVerify(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	raw := params["roleDatas"]
	if raw == nil {
		raw = params["role_datas"]
	}
	roleDatas, ok := object(raw)
	if !ok {
		return nil, fail(codeBusiness, "数据非法")
	}
	attr, ok := object(roleDatas["roleAttrData"])
	if !ok {
		return nil, fail(codeBusiness, "数据非法")
	}
	skillCount := int64(0)
	if skillsRaw, exists := roleDatas["selfCreatedSkillData"]; exists {
		if skills, ok := array(skillsRaw); ok {
			for _, item := range skills {
				skill, ok := object(item)
				if !ok {
					return nil, fail(codeCheat, "请公平公正的参与游戏")
				}
				if strings.TrimSpace(text(skill["id"])) == "" || strings.TrimSpace(text(skill["templateId"])) == "" {
					return nil, fail(codeCheat, "请公平公正的参与游戏")
				}
				skillCount++
			}
		} else {
			return nil, fail(codeCheat, "请公平公正的参与游戏")
		}
	}
	encoded, err := jsonMarshal(roleDatas)
	if err != nil {
		return nil, fail(codeBusiness, "数据非法")
	}
	at := s.now().Unix()
	err = s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		st.PVP = pvpState{UserID: userID, At: at, SkillCount: skillCount, RoleDatas: string(encoded)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(attr) == 0 {
		// roleAttrData 允许为空对象 (官方只检查 isset), 但仍记录快照。
		return map[string]any{"verify": int64(1)}, nil
	}
	return map[string]any{"verify": int64(1)}, nil
}

// ReportGainLog 实现 POST /api/v5/report_gain_log (UserController::reportGainLog)。
// 客户端收到 errcode=0 才会删掉本地日志, 所以必须真落盘; 提供 key 时按 key 幂等。
func (s *Service) ReportGainLog(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	raw := params["log_data"]
	if raw == nil {
		return nil, fail(codeBusiness, "参数有误")
	}
	logs, ok := array(raw)
	if !ok {
		if one, single := object(raw); single {
			logs = []any{one}
			ok = true
		}
	}
	if !ok || len(logs) == 0 {
		return nil, fail(codeBusiness, "日志数据非法")
	}
	origin := text(params["log_origin"])
	transID := strings.TrimSpace(text(params["trans_id"]))
	at := s.now().Unix()
	stored := 0
	skipped := 0
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		limit := len(logs)
		if limit > gainBatchMax {
			limit = gainBatchMax
		}
		for index := 0; index < limit; index++ {
			entry, ok := object(logs[index])
			if !ok {
				continue
			}
			key := ""
			for _, name := range []string{"key", "logId", "log_id"} {
				if value := strings.TrimSpace(text(entry[name])); value != "" {
					key = "gain:" + value
					break
				}
			}
			if key == "" && transID != "" {
				key = fmt.Sprintf("gain:%s:%d", transID, index)
			}
			if !st.rememberGainKey(key, at) {
				skipped++
				continue
			}
			st.GainLogs = append(st.GainLogs, gainLog{
				Type:    number(entry["type"]),
				LogData: entry["logData"],
				Origin:  origin,
				UID:     userID,
				TS:      at,
			})
			stored++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if stored == 0 && skipped == 0 {
		return nil, fail(codeBusiness, "日志数据非法")
	}
	return map[string]any{}, nil
}

// CheckUserGainLog 实现 GET /api/v5/check_user_gain_log (UserController::checkUserGainLog)。
//
// 客户端只有两支: errcode=1 → confirmBtnFunc() 中断; errcode=0 →
// doNoRoleResults(arg8) 走继承奖励。本模块按 _miscextra.inherit.hasGainLog 作答,
// 默认 1 ⇒ 与"尚未达到继承条件"一致, 不会白送一份继承奖励。
func (s *Service) CheckUserGainLog(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for gain check: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	if st.hasGainLog() {
		return nil, fail(codeBusiness, "尚未达到本期继承奖励条件")
	}
	return map[string]any{"hasGain": int64(0)}, nil
}

// RechargeInfo 实现 GET /api/v5/get_recharge_benefits_info
// (CommonController::getRechargeBenefitsInfo → RechargeBenefits::getRechargeBenefitsInfo)。
func (s *Service) RechargeInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for recharge info: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	giftList := make([]any, 0, len(s.content.rechargeGifts))
	for _, gift := range s.content.rechargeGifts {
		giftList = append(giftList, map[string]any{
			"giftId":   gift.GiftID,
			"ridList":  gift.RidList,
			"giftIcon": gift.GiftIcon,
			"giftName": gift.GiftName,
			"giftType": gift.GiftType,
		})
	}
	goodsList := make(map[string]any, len(s.content.rechargeGoods))
	for key, goods := range s.content.rechargeGoods {
		goodsList[key] = map[string]any{"goodsId": goods.GoodsID, "num": goods.Num}
	}
	rewardList := make([]any, 0, len(s.content.rechargeTiers))
	for _, tier := range s.content.rechargeTiers {
		stateValue := int64(0)
		if _, claimed := st.Recharge.Claims[fmt.Sprint(tier.ID)]; claimed {
			stateValue = 2
		} else if st.Recharge.TotalRecharge >= tier.NeedMoney {
			stateValue = 1
		}
		gifts := make([]any, 0, len(tier.Gift))
		for _, pair := range tier.Gift {
			gifts = append(gifts, map[string]any{"giftId": number(pair[0]), "giftNum": number(pair[1])})
		}
		rewardList = append(rewardList, map[string]any{
			"id":        tier.ID,
			"needMoney": tier.NeedMoney,
			"state":     stateValue,
			"giftList":  gifts,
		})
	}
	return map[string]any{
		"giftList":      giftList,
		"goodsList":     goodsList,
		"rewardList":    rewardList,
		"totalRecharge": st.Recharge.TotalRecharge,
	}, nil
}

// RechargeReward 实现 POST /api/v5/get_recharge_benefits_reward
// (CommonController::getRechargeBenefitsReward → RechargeBenefits::getRechargeBenefitsReward)。
func (s *Service) RechargeReward(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	tierID := number(params["id"])
	if tierID <= 0 {
		return nil, fail(codeBusiness, "参数异常")
	}
	isEmail := number(params["isEmail"])
	var tier *rechargeTier
	for _, candidate := range s.content.rechargeTiers {
		if candidate.ID == tierID {
			tier = candidate
			break
		}
	}
	if tier == nil {
		return nil, fail(codeBusiness, "参数异常")
	}

	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for recharge reward: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	if st.Recharge.TotalRecharge < tier.NeedMoney {
		return nil, fail(codeBusiness, "本轮累计充值额度不足，奖励领取失败")
	}
	key := fmt.Sprint(tier.ID)
	if _, claimed := st.Recharge.Claims[key]; claimed {
		return nil, fail(codeBusiness, "奖励已经领取")
	}

	rewards, err := s.expandTier(tier)
	if err != nil {
		return nil, err
	}
	if err := s.validateRewards(rewards); err != nil {
		return nil, err
	}
	for _, reward := range rewards {
		if err := s.grantItem(ctx, accountID, userID, reward.ID, reward.Num); err != nil {
			return nil, err
		}
	}

	conflict := false
	version := currencyVersion(role)
	err = s.mutate(ctx, accountID, userID, func(current *roledata.Role, st *state) error {
		version = currencyVersion(current)
		if _, claimed := st.Recharge.Claims[key]; claimed {
			conflict = true
			return nil
		}
		st.Recharge.Claims[key] = s.now().Unix()
		return nil
	})
	if err != nil {
		return nil, err
	}
	if conflict {
		return nil, fail(codeBusiness, "奖励已经领取")
	}
	data := map[string]any{
		"reward":          rewardView(rewards),
		"dataVer":         s.versions.Next(),
		"currencyVersion": version,
	}
	if isEmail == 1 {
		data["msg"] = "道具已通过江湖邮驿发放，请前往领取。"
	}
	return data, nil
}

// rewardItem 是一条待发放奖励 (goods 键 + 数量)。
type rewardItem struct {
	ID  string
	Num int64
}

// expandTier 按官方 RechargeBenefits 的规则展开一档礼包:
// type=1 全拿 ridList; type=2 从池里随机 giftNum 次 (本服用确定性抽签, 可复现)。
func (s *Service) expandTier(tier *rechargeTier) ([]rewardItem, error) {
	order := make([]string, 0, 8)
	counts := map[string]int64{}
	for _, pair := range tier.Gift {
		giftID := number(pair[0])
		giftNum := number(pair[1])
		gift, ok := s.content.rechargeGiftID[giftID]
		if !ok {
			return nil, fail(codeBusiness, "配置异常")
		}
		switch gift.GiftType {
		case 1:
			for _, rid := range gift.RidList {
				goods, ok := s.content.rechargeGoods[fmt.Sprint(rid)]
				if !ok {
					return nil, fail(codeBusiness, "配置异常")
				}
				if _, seen := counts[goods.GoodsID]; !seen {
					order = append(order, goods.GoodsID)
				}
				counts[goods.GoodsID] += goods.Num * giftNum
			}
		case 2:
			if len(gift.RidList) == 0 || giftNum <= 0 {
				return nil, fail(codeBusiness, "配置异常")
			}
			for index := int64(0); index < giftNum; index++ {
				pick := int(deterministicIndex(tier.ID, giftID, index)) % len(gift.RidList)
				goods, ok := s.content.rechargeGoods[fmt.Sprint(gift.RidList[pick])]
				if !ok {
					return nil, fail(codeBusiness, "配置异常")
				}
				if _, seen := counts[goods.GoodsID]; !seen {
					order = append(order, goods.GoodsID)
				}
				counts[goods.GoodsID] += goods.Num
			}
		default:
			return nil, fail(codeBusiness, "配置异常")
		}
	}
	out := make([]rewardItem, 0, len(order))
	for _, id := range order {
		out = append(out, rewardItem{ID: id, Num: counts[id]})
	}
	return out, nil
}

// deterministicIndex 是礼包随机池的确定性抽签 (同一档位每次同一结果)。
func deterministicIndex(parts ...int64) int64 {
	hash := fnv.New64a()
	for _, part := range parts {
		_, _ = fmt.Fprintf(hash, "%d|", part)
	}
	return int64(hash.Sum64() % 1_000_000_007)
}

// validateRewards 在发货前确认每个 goods 键都有客户端 itemId; 查不到就按
// 官方 "商品不存在" 失败, 避免领了一半才发现配置缺口。
func (s *Service) validateRewards(rewards []rewardItem) error {
	for _, reward := range rewards {
		if s.content.itemID(reward.ID) == "" {
			return fail(codeBusiness, "商品不存在")
		}
	}
	return nil
}

func rewardView(rewards []rewardItem) []any {
	out := make([]any, 0, len(rewards))
	for _, reward := range rewards {
		out = append(out, map[string]any{"id": reward.ID, "num": reward.Num})
	}
	return out
}

// ChallengeTaskInfo 实现 GET /api/v5/get_challengemap_task_info/{activity_id}
// (ChallengeDungeonController::getChallengeMapTaskInfo → ChallengeMapTask::getChallengeMapTaskInfo)。
//
// 通关次数读 challengemap 模块已落盘的 _challengemap.finished (同一份数据, 不另记)。
func (s *Service) ChallengeTaskInfo(ctx context.Context, accountID string, userID int64, activityID string) (map[string]any, error) {
	activity, err := s.challengeActivity(activityID)
	if err != nil {
		return nil, err
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for challenge tasks: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	finished := challengeFinished(role)
	conditions := s.activityConditions(activity)
	statuses := conditionStatuses(conditions, finished)

	mapIDs := make([]string, 0, len(conditions))
	seen := map[string]bool{}
	for _, condition := range conditions {
		for _, mapID := range condition.FBID {
			if !seen[mapID] {
				seen[mapID] = true
				mapIDs = append(mapIDs, mapID)
			}
		}
	}
	sort.Strings(mapIDs)
	mapList := make([]any, 0, len(mapIDs))
	for _, mapID := range mapIDs {
		mapList = append(mapList, map[string]any{"map_id": mapID, "times": finished[mapID]})
	}

	taskList := make([]any, 0, len(activity.TaskList))
	for _, taskID := range activity.TaskList {
		task, ok := s.content.tasks[taskID]
		if !ok {
			continue
		}
		stateValue := int64(0)
		if _, claimed := st.Challenge.Claims[fmt.Sprint(taskID)]; claimed {
			stateValue = 2
		} else if conditionMet(task.Condition, statuses) {
			stateValue = 1
		}
		taskList = append(taskList, map[string]any{
			"task_id": taskID,
			"state":   stateValue,
			"reward":  taskRewards(task),
		})
	}
	return map[string]any{
		"act_name":    "江湖轶闻·挑战地图任务",
		"detail_time": "",
		"detail_desc": []any{
			"通关活动副本累积次数，达成后可在本面板领取奖励。",
			"任务条件与奖励取自官方 challengetaskPZ / challengetaskTJ 配置。",
		},
		"task_list": taskList,
		"map_list":  mapList,
	}, nil
}

// ChallengeTaskReward 实现 POST /api/v5/get_challengemap_task_reward
// (ChallengeDungeonController::getChallengeMapTaskReward → ChallengeMapTask::getChallengeMapTaskReward)。
func (s *Service) ChallengeTaskReward(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := strings.TrimSpace(text(params["activityId"]))
	if activityID == "" {
		activityID = strings.TrimSpace(text(params["activity_id"]))
	}
	activity, err := s.challengeActivity(activityID)
	if err != nil {
		return nil, err
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for challenge reward: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	finished := challengeFinished(role)
	statuses := conditionStatuses(s.activityConditions(activity), finished)

	ready := make([]*challengeTask, 0, len(activity.TaskList))
	for _, taskID := range activity.TaskList {
		task, ok := s.content.tasks[taskID]
		if !ok {
			continue
		}
		if _, claimed := st.Challenge.Claims[fmt.Sprint(taskID)]; claimed {
			continue
		}
		if conditionMet(task.Condition, statuses) {
			ready = append(ready, task)
		}
	}
	if len(ready) == 0 {
		return nil, fail(codeBusiness, "当前无可领取奖励")
	}

	order := make([]string, 0, 8)
	counts := map[string]int64{}
	for _, task := range ready {
		for _, pair := range task.Rewards {
			id := text(pair[0])
			if id == "" {
				continue
			}
			if _, seen := counts[id]; !seen {
				order = append(order, id)
			}
			counts[id] += number(pair[1])
		}
	}
	rewards := make([]rewardItem, 0, len(order))
	for _, id := range order {
		rewards = append(rewards, rewardItem{ID: id, Num: counts[id]})
	}
	if err := s.validateRewards(rewards); err != nil {
		return nil, err
	}
	for _, reward := range rewards {
		if err := s.grantItem(ctx, accountID, userID, reward.ID, reward.Num); err != nil {
			return nil, err
		}
	}

	updates := make([]any, 0, len(ready))
	err = s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		for _, task := range ready {
			st.Challenge.Claims[fmt.Sprint(task.ID)] = 1
			updates = append(updates, map[string]any{"task_id": task.ID, "state": int64(2)})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	data := map[string]any{
		"reward":          rewardView(rewards),
		"dataVer":         s.versions.Next(),
		"currencyVersion": currencyVersion(role),
		"taskUpdateList":  updates,
	}
	if isEmail(number(params["isEmail"])) == 1 {
		data["msg"] = "道具已通过江湖邮驿发放，请前往领取。"
	}
	return data, nil
}

// challengeActivity 校验活动 id 与开放窗口。
func (s *Service) challengeActivity(activityID string) (*challengeActivity, error) {
	activity, ok := s.content.activities[activityID]
	if !ok {
		return nil, fail(codeBusiness, "活动不存在")
	}
	if !activity.challengeOpen(s.now()) {
		return nil, fail(codeBusiness, "活动未开启或者已结束")
	}
	return activity, nil
}

// activityConditions 返回该活动任务引用到的条件 (去重, 按 id 排序)。
func (s *Service) activityConditions(activity *challengeActivity) []*challengeCondition {
	seen := map[int64]bool{}
	out := make([]*challengeCondition, 0, 8)
	for _, taskID := range activity.TaskList {
		task, ok := s.content.tasks[taskID]
		if !ok {
			continue
		}
		for _, id := range taskConditionIDs(task.Condition) {
			if seen[id] {
				continue
			}
			condition, ok := s.content.conditions[id]
			if !ok {
				continue
			}
			seen[id] = true
			out = append(out, condition)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// taskConditionIDs 解出任务条件的条件 id 列表。
func taskConditionIDs(condition []any) []int64 {
	if len(condition) == 0 {
		return nil
	}
	if len(condition) == 1 {
		if value, ok := condition[0].([]any); ok {
			return numbersOf(value)
		}
		return []int64{number(condition[0])}
	}
	ids, _ := array(condition[1])
	return numbersOf(ids)
}

func numbersOf(values []any) []int64 {
	out := make([]int64, 0, len(values))
	for _, value := range values {
		if id := number(value); id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// conditionStatuses 按 fbid 累计通关次数判定每条条件是否达成。
func conditionStatuses(conditions []*challengeCondition, finished map[string]int64) map[int64]bool {
	out := make(map[int64]bool, len(conditions))
	for _, condition := range conditions {
		total := int64(0)
		for _, mapID := range condition.FBID {
			total += finished[mapID]
		}
		out[condition.ID] = total >= condition.Times
	}
	return out
}

// conditionMet 复刻 ChallengeMapTask::isTaskCompleteConditionMet。
func conditionMet(condition []any, statuses map[int64]bool) bool {
	if len(condition) == 0 {
		return false
	}
	if len(condition) == 1 {
		return statuses[number(condition[0])]
	}
	operator := text(condition[0])
	ids, _ := array(condition[1])
	switch operator {
	case "or":
		for _, id := range numbersOf(ids) {
			if statuses[id] {
				return true
			}
		}
		return false
	case "and":
		for _, id := range numbersOf(ids) {
			if !statuses[id] {
				return false
			}
		}
		return true
	}
	return false
}

// taskRewards 把配置 [["300004",5],...] 转成客户端 {id,num} 数组。
func taskRewards(task *challengeTask) []any {
	out := make([]any, 0, len(task.Rewards))
	for _, pair := range task.Rewards {
		out = append(out, map[string]any{"id": text(pair[0]), "num": number(pair[1])})
	}
	return out
}

// MerchantEventInfo 实现 POST /api/v5/get_merchant_event_info
// (CommonController::getMerchantEventInfo)。官方只有两个活动商人点位。
func (s *Service) MerchantEventInfo(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := strings.TrimSpace(text(params["activityId"]))
	if activityID == "" {
		activityID = strings.TrimSpace(text(params["activity_id"]))
	}
	if activityID == "" || number(params["currencyVersion"]) <= 0 {
		return nil, fail(codeBusiness, "参数异常！")
	}
	switch activityID {
	case "canyechoicemarket":
		balance, err := s.balance(ctx, accountID, userID, "canyechoice")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"location":      []any{"fb221", "fb221_25"},
			"hongDianState": balance > 0,
		}, nil
	case "martialexchange":
		return map[string]any{
			"location":      []any{"fb221", "fb221_31"},
			"hongDianState": false,
		}, nil
	}
	return nil, fail(codeBusiness, "参数异常！")
}

// isEmail 归一 0/1 开关。
func isEmail(value int64) int64 {
	if value == 1 {
		return 1
	}
	return 0
}
