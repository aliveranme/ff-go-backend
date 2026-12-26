package tasksystem

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

const (
	trainingMailTitle = "限时历练"
	trainingMailBody  = "少侠，我们在发放奖励时发现您背包已满/道具已达可持有上限，这是我们替您保管的道具，请注意领取。"
)

// handleTrainingPoint 实现 POST /api/v5/add_training_task_point。
func (m *Module) handleTrainingPoint(r *http.Request, params map[string]any) (map[string]any, error) {
	accountID, userID, err := m.user(r)
	if err != nil {
		return nil, err
	}
	tid := textParam(params, "tid")
	pool, ok := stringList(params, "taskList")
	if tid == "" || !ok {
		return nil, fail(1, "参数异常")
	}
	now := m.now()
	err = m.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		// 官方 addTrainingTaskPoint 不带 activityId: 用最近一次面板/领奖/刷新
		// 记录的当前活动, 避免多活动同时开启时固定落第一个活动造成串档。
		act, open := m.currentTrainingActivity(&st, now)
		if !open {
			return fail(1, "活动未开启或者已结束")
		}
		ts := st.training(act.ActivityID)
		ts.rollover(dayKey(now))
		if len(ts.Selected) == 0 {
			m.rollTasks(ts, act, pool, now, userID)
		}
		if ts.CompletionTimes >= max(1, act.TaskTimes) {
			return saveState(role, st)
		}
		selected := make(map[int64]struct{}, len(ts.Selected))
		for _, id := range ts.Selected {
			selected[id] = struct{}{}
		}
		// 只接受当前面板任务池 (taskList) 内、且属于本活动已抽取任务的 tid,
		// 防止拿别的活动/任务池的 tid 串档加分。
		allowed := make(map[string]struct{}, len(pool))
		for _, taskType := range pool {
			allowed[taskType] = struct{}{}
		}
		for _, conf := range m.content.tasksInWindow(now) {
			if conf.TaskType != tid {
				continue
			}
			if _, ok := allowed[conf.TaskType]; !ok {
				continue
			}
			if _, ok := selected[conf.ID]; !ok {
				continue
			}
			key := strconv.FormatInt(conf.ID, 10)
			if ts.Done[key] != 0 {
				continue
			}
			ts.Progress[key]++
			if ts.Progress[key] < max(1, conf.CNum) {
				continue
			}
			ts.Point += max(1, conf.NeedPoints)
			ts.Done[key] = 1
			ts.CompletionTimes++
			ts.Finished = append(ts.Finished, conf.ID)
		}
		return saveState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return nil, nil
}

// currentTrainingActivity 优先使用上次面板/领奖/刷新选定的活动, 否则回落第一个开启活动。
func (m *Module) currentTrainingActivity(st *state, now time.Time) (activity, bool) {
	if st != nil && st.TrainingCurrent != "" {
		if act, ok := m.content.activityByID(st.TrainingCurrent); ok && act.open(now) {
			return act, true
		}
	}
	return m.content.openActivity(now)
}

// handleTrainingReward 实现 POST /api/v5/get_training_task_reward。
func (m *Module) handleTrainingReward(r *http.Request, params map[string]any) (map[string]any, error) {
	accountID, userID, err := m.user(r)
	if err != nil {
		return nil, err
	}
	activityID := textParam(params, "activityId")
	if activityID == "" {
		activityID = textParam(params, "activity_id")
	}
	rid, ok := intParam(params, "rid")
	if activityID == "" || !ok || rid <= 0 {
		return nil, fail(1, "参数异常")
	}
	giftID, giftPresent := intParam(params, "giftId")
	isEmail := int64(0)
	if value, present := boolParam(params, "isEmail"); present {
		isEmail = value
	}
	now := m.now()
	act, open := m.content.activityByID(activityID)
	if !open || !act.open(now) {
		return nil, fail(1, "活动未开启或者已结束")
	}

	var rows []trainingGrant
	var responseRows []map[string]any
	var currencyVersion int64
	ridKey := strconv.FormatInt(rid, 10)
	err = m.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.TrainingCurrent = act.ActivityID
		ts := st.training(act.ActivityID)
		ts.rollover(dayKey(now))
		item, exists := m.content.tierByID(act, rid)
		if !exists {
			return fail(1, "参数异常")
		}
		if ts.Claimed[ridKey] != 0 {
			return fail(1, "已领取过该奖励")
		}
		if ts.Point < max(0, item.NeedPoints) {
			return fail(1, "历练分不足，不可领取")
		}
		gift := giftID
		if !giftPresent || gift == 0 {
			if len(item.GiftIDs) == 0 {
				return fail(1, "配置异常")
			}
			gift = item.GiftIDs[0]
		}
		if !containsInt64(item.GiftIDs, gift) {
			return fail(1, "参数异常")
		}
		pairs, ok := m.content.giftRows(gift)
		if !ok {
			return fail(1, "配置异常")
		}
		resolved := make([]trainingGrant, 0, len(pairs))
		for _, pair := range pairs {
			entry, ok := m.content.good(pair.Goods)
			if !ok || entry.ItemID == "" {
				return fail(1, "商品不存在")
			}
			resolved = append(resolved, trainingGrant{
				GoodsKey: pair.Goods,
				ItemID:   entry.ItemID,
				Num:      pair.Num,
				Currency: isCurrency(entry.ItemID),
			})
		}
		ts.Claimed[ridKey] = gift
		currencyVersion = roleCurrencyVersion(role)
		rows = resolved
		if err := saveState(role, st); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	responseRows, msg, grantErr := m.grantTraining(r.Context(), accountID, userID, rows, isEmail == 1)
	if grantErr != nil {
		m.revertTrainingClaim(r.Context(), accountID, userID, act.ActivityID, ridKey)
		m.log.Error("granting training reward", "user", userID, "rid", rid, "err", grantErr)
		return nil, fail(1, "奖励领取失败")
	}
	data := map[string]any{
		"reward":          responseRows,
		"dataVer":         m.nextDataVer(),
		"currencyVersion": currencyVersion,
	}
	if msg != "" {
		data["msg"] = msg
	}
	return data, nil
}

// revertTrainingClaim 在发奖失败后把领取标记退回可领取状态。
func (m *Module) revertTrainingClaim(ctx context.Context, accountID string, userID int64, activityID, ridKey string) {
	err := m.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		ts := st.training(activityID)
		delete(ts.Claimed, ridKey)
		return saveState(role, st)
	})
	if err != nil {
		m.log.Error("reverting training claim", "user", userID, "rid", ridKey, "err", err)
	}
}

// trainingGrant 是一条解析后待落账的奖励。
type trainingGrant struct {
	GoodsKey string
	ItemID   string
	Num      int64
	Currency bool
}

// grantTraining 落账一批奖励; isEmail 时物品走邮件, 货币仍直接入账。
//
// 官方在背包满时把物品转邮件; 本服物品堆没有容量上限, isEmail=1 即视为
// "全部物品走邮件" (与 anniversary 的取舍一致)。货币不能邮件, 只能直接入账。
func (m *Module) grantTraining(ctx context.Context, accountID string, userID int64, rows []trainingGrant, isEmail bool) ([]map[string]any, string, error) {
	direct := make([]map[string]any, 0, len(rows))
	var mailed []mailbox.SystemItem
	currencyDelta := make([]economy.CurrencyDelta, 0, len(rows))
	for _, row := range rows {
		switch {
		case row.Currency:
			currencyDelta = append(currencyDelta, economy.CurrencyDelta{Currency: row.ItemID, Amount: row.Num})
			direct = append(direct, map[string]any{"id": row.GoodsKey, "num": row.Num})
		case isEmail && m.mail != nil:
			mailed = append(mailed, mailbox.SystemItem{ID: row.ItemID, Num: row.Num})
		default:
			if _, err := m.economy.AddItem(ctx, accountID, userID, row.ItemID, row.Num); err != nil {
				return nil, "", err
			}
			direct = append(direct, map[string]any{"id": row.GoodsKey, "num": row.Num})
		}
	}
	if len(currencyDelta) > 0 {
		if _, err := m.economy.GrantCurrencies(ctx, accountID, userID, currencyDelta); err != nil {
			return nil, "", err
		}
	}
	msg := ""
	if len(mailed) > 0 {
		if _, err := m.mail.Deliver(ctx, accountID, userID, trainingMailTitle, trainingMailBody, mailed); err != nil {
			return nil, "", err
		}
		msg = "道具已通过江湖游驿发放，请前往领取。"
	}
	return direct, msg, nil
}

// handleTrainingRefresh 实现 POST /api/v5/refresh_training_task_list。
func (m *Module) handleTrainingRefresh(r *http.Request, params map[string]any) (map[string]any, error) {
	accountID, userID, err := m.user(r)
	if err != nil {
		return nil, err
	}
	activityID := textParam(params, "activityId")
	if activityID == "" {
		activityID = textParam(params, "activity_id")
	}
	pool, poolOK := stringList(params, "taskList")
	if activityID == "" || !poolOK {
		return nil, fail(1, "参数异常")
	}
	now := m.now()
	act, open := m.content.activityByID(activityID)
	if !open || !act.open(now) {
		return nil, fail(1, "活动未开启或者已结束")
	}

	// 先校验, 再扣费, 最后重建任务列表; 扣费后写入失败会退款。
	err = m.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.TrainingCurrent = act.ActivityID
		ts := st.training(act.ActivityID)
		ts.rollover(dayKey(now))
		if m.allTiersClaimed(ts, act) {
			return fail(1, "档位宝箱已全部开启，不可再手动刷新任务")
		}
		if len(ts.Selected) > 0 && ts.CompletionTimes >= max(1, act.TaskTimes) {
			return fail(1, "今日任务已完成，请少侠明日再来")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	cost := max(0, act.RefreshMoney)
	if cost > 0 {
		if _, err := m.economy.UpdateCurrencies(r.Context(), accountID, userID, "remove",
			[]economy.CurrencyDelta{{Currency: wallet.AccountCurrency, Amount: cost}}, ""); err != nil {
			return nil, fail(1, "元宝不足，刷新任务失败")
		}
	}

	var data map[string]any
	err = m.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.TrainingCurrent = act.ActivityID
		ts := st.training(act.ActivityID)
		ts.rollover(dayKey(now))
		if m.allTiersClaimed(ts, act) {
			return fail(1, "档位宝箱已全部开启，不可再手动刷新任务")
		}
		if len(ts.Selected) > 0 && ts.CompletionTimes >= max(1, act.TaskTimes) {
			return fail(1, "今日任务已完成，请少侠明日再来")
		}
		m.rollTasks(ts, act, pool, now, userID)
		if err := saveState(role, st); err != nil {
			return err
		}
		data = map[string]any{
			"task_list":        m.taskRows(ts, act, now),
			"completion_times": ts.CompletionTimes,
		}
		return nil
	})
	if err != nil {
		if cost > 0 {
			m.refundYuanbao(r.Context(), accountID, userID, cost)
		}
		return nil, err
	}
	return data, nil
}

// refundYuanbao 把已扣元宝退回 (刷新任务写入失败时用)。
func (m *Module) refundYuanbao(ctx context.Context, accountID string, userID, amount int64) {
	if amount <= 0 {
		return
	}
	if _, err := m.economy.GrantCurrencies(ctx, accountID, userID,
		[]economy.CurrencyDelta{{Currency: wallet.AccountCurrency, Amount: amount}}); err != nil {
		m.log.Error("refunding yuanbao", "user", userID, "amount", amount, "err", err)
	}
}

// rollTasks 按权重无放回抽当天任务, 并重置当天进度。
func (m *Module) rollTasks(ts *trainingState, act activity, pool []string, now time.Time, userID int64) []int64 {
	allowed := make(map[string]struct{}, len(pool))
	for _, taskType := range pool {
		allowed[taskType] = struct{}{}
	}
	finished := make(map[int64]struct{}, len(ts.Finished))
	for _, id := range ts.Finished {
		finished[id] = struct{}{}
	}
	candidates := make([]task, 0, len(m.content.Tasks))
	for _, conf := range m.content.tasksInWindow(now) {
		if _, ok := allowed[conf.TaskType]; !ok {
			continue
		}
		if _, done := finished[conf.ID]; done {
			continue
		}
		candidates = append(candidates, conf)
	}
	weights := make([]int64, len(candidates))
	for i, conf := range candidates {
		weights[i] = max(1, conf.Weight)
	}
	seed := fmt.Sprintf("%s|%d|%s|%d", act.ActivityID, userID, dayKey(now), ts.Seq)
	ts.Seq++
	rng := newDetRNG(seed)
	picked := rng.pickN(weights, int(max(1, act.TaskTimes)))
	selected := make([]int64, 0, len(picked))
	for _, index := range picked {
		selected = append(selected, candidates[index].ID)
	}
	ts.Selected = selected
	ts.Done = map[string]int64{}
	ts.Progress = map[string]int64{}
	return selected
}

// taskRows 按已选任务顺序生成官方 task_list 行。
func (m *Module) taskRows(ts *trainingState, act activity, now time.Time) []any {
	byID := make(map[int64]task, len(m.content.Tasks))
	for _, conf := range m.content.tasksInWindow(now) {
		byID[conf.ID] = conf
	}
	rows := make([]any, 0, len(ts.Selected))
	for _, id := range ts.Selected {
		conf, ok := byID[id]
		if !ok {
			continue
		}
		key := strconv.FormatInt(id, 10)
		stateValue := int64(0)
		if ts.Done[key] != 0 {
			stateValue = 1
		}
		rows = append(rows, map[string]any{
			"id":    conf.ID,
			"name":  conf.Name,
			"desc":  conf.Desc,
			"score": max(1, conf.NeedPoints),
			"state": stateValue,
		})
	}
	return rows
}

// allTiersClaimed 等价于官方 checkCanGetFinalRaward: 所有档位都领过。
func (m *Module) allTiersClaimed(ts *trainingState, act activity) bool {
	tiers := m.content.tiersFor(act)
	if len(tiers) == 0 {
		return false
	}
	for _, item := range tiers {
		if ts.Claimed[strconv.FormatInt(item.ID, 10)] == 0 {
			return false
		}
	}
	return true
}

func containsInt64(values []int64, want int64) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// isCurrency 判断商品目录里解析出的 itemId 是否其实是货币键。
//
// wallet 没有导出登记表, 这里与 festival/currencies.go 保持同一份清单。
func isCurrency(itemID string) bool {
	_, ok := currencyNames[strings.TrimSpace(itemID)]
	return ok
}

// handleTrainingList 实现 POST /api/v5/get_training_task_list
// (TaskSystemController::getTrainingTaskList → TrainingTask::getTrainingTaskList).
// 与 add_training_task_point / get_training_task_reward / refresh 共用 _tasksystem 账。
func (m *Module) handleTrainingList(r *http.Request, params map[string]any) (map[string]any, error) {
	accountID, userID, err := m.user(r)
	if err != nil {
		return nil, err
	}
	activityID := textParam(params, "activityId")
	if activityID == "" {
		activityID = textParam(params, "activity_id")
	}
	pool, poolOK := stringList(params, "taskList")
	if activityID == "" || !poolOK {
		return nil, fail(1, "参数异常")
	}
	now := m.now()
	act, open := m.content.activityByID(activityID)
	if !open || !act.open(now) {
		return nil, fail(1, "活动未开启或者已结束")
	}

	var data map[string]any
	err = m.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.TrainingCurrent = act.ActivityID
		ts := st.training(act.ActivityID)
		ts.rollover(dayKey(now))
		if len(ts.Selected) == 0 {
			m.rollTasks(ts, act, pool, now, userID)
		}
		data = m.trainingPanel(ts, act, now)
		return saveState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// trainingPanel 组装官方 getTrainingTaskList 应答。
func (m *Module) trainingPanel(ts *trainingState, act activity, now time.Time) map[string]any {
	byID := make(map[int64]task, len(m.content.Tasks))
	for _, conf := range m.content.tasksInWindow(now) {
		byID[conf.ID] = conf
	}
	taskList := make([]any, 0, len(ts.Selected))
	for _, id := range ts.Selected {
		conf, ok := byID[id]
		if !ok {
			continue
		}
		key := strconv.FormatInt(id, 10)
		stateValue := int64(0)
		if ts.Done[key] != 0 {
			stateValue = 1
		}
		taskList = append(taskList, map[string]any{
			"id":       conf.ID,
			"name":     conf.Name,
			"desc":     conf.Desc,
			"score":    max(1, conf.NeedPoints),
			"state":    stateValue,
			"cnumber":  max(1, conf.CNum),
			"progress": ts.Progress[key],
			"tasktype": conf.TaskType,
		})
	}
	poolList := make(map[string]any, len(m.content.Gifts))
	for giftKey := range m.content.Gifts {
		pairs, _ := m.content.giftRows(int64FromString(giftKey))
		rows := make([]any, 0, len(pairs))
		for _, pair := range pairs {
			entry, ok := m.content.good(pair.Goods)
			if !ok {
				rows = append(rows, map[string]any{"id": pair.Goods, "num": pair.Num, "number": pair.Num})
				continue
			}
			rows = append(rows, map[string]any{
				"id": pair.Goods, "num": pair.Num, "number": pair.Num,
				"itemId": entry.ItemID, "name": entry.Name, "icon": entry.Icon, "type": 1,
			})
		}
		poolList[giftKey] = rows
	}
	rewardList := make([]any, 0, len(m.content.Tiers))
	for _, tier := range m.content.tiersFor(act) {
		key := strconv.FormatInt(tier.ID, 10)
		stateValue := int64(0)
		exchange := int64(0)
		if gift, claimed := ts.Claimed[key]; claimed && gift != 0 {
			stateValue = 2
			exchange = gift
		} else if ts.Point >= max(0, tier.NeedPoints) {
			stateValue = 1
		}
		giftIDs := make([]any, 0, len(tier.GiftIDs))
		for _, id := range tier.GiftIDs {
			giftIDs = append(giftIDs, id)
		}
		reward := any([]any{})
		if len(tier.GiftIDs) > 0 {
			if items, ok := poolList[strconv.FormatInt(tier.GiftIDs[0], 10)]; ok {
				reward = items
			}
		}
		row := map[string]any{
			"rid":        tier.ID,
			"grade":      tier.NeedPoints,
			"reward_ids": giftIDs,
			"state":      stateValue,
			"reward":     reward,
		}
		if exchange != 0 {
			row["exchange_id"] = exchange
		} else {
			row["exchange_id"] = nil
		}
		rewardList = append(rewardList, row)
	}
	return map[string]any{
		"act_name":         act.Name,
		"detail_time":      act.DetailTime,
		"detail_desc":      act.DetailDesc,
		"point":            ts.Point,
		"completion_times": ts.CompletionTimes,
		"task_limit":       max(1, act.TaskTimes),
		"refresh_cost":     max(0, act.RefreshMoney),
		"task_list":        taskList,
		"reward_list":      rewardList,
		"reward_pool_list": poolList,
	}
}

func int64FromString(raw string) int64 {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return value
}
