package activity

import (
	"context"
	"sort"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// TrainingList 实现 POST /api/v5/get_training_task_list。
func (s *Service) TrainingList(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		activityID := strParam(params, "activity_id", "activityId", "activity_id")
		if activityID == "" {
			activityID = st.Training.CurrentActivityID
		}
		act, ok := s.content.trainingActivity(activityID)
		if !ok {
			return nil, failf(codeBusiness, ErrUnknownActivity, "活动未开启或 activityId 不匹配")
		}
		actState := st.Training.activity(activityID)
		actState.rollover(s.now())
		tasks := s.trainingTaskRows(actState, act, params)
		st.Training.CurrentActivityID = activityID
		types := make([]string, 0, len(tasks))
		for _, task := range tasks {
			types = append(types, task.TaskType)
		}
		sort.Strings(types)
		st.Training.CurrentTaskTypes = types
		return s.trainingBody(actState, act, tasks), nil
	})
}

// activity 取（或创建）某活动的历练状态。
func (t *trainingState) activity(activityID string) *trainingActState {
	act := t.Activities[activityID]
	if act == nil {
		act = &trainingActState{
			Done:         map[string]int64{},
			Got:          map[string]int64{},
			RewardGift:   map[string]int64{},
			TaskProgress: map[string]int64{},
		}
		t.Activities[activityID] = act
	}
	if act.Done == nil {
		act.Done = map[string]int64{}
	}
	if act.Got == nil {
		act.Got = map[string]int64{}
	}
	if act.RewardGift == nil {
		act.RewardGift = map[string]int64{}
	}
	if act.TaskProgress == nil {
		act.TaskProgress = map[string]int64{}
	}
	return act
}

// trainingLatestTasks 返回最近一期（starttime 最大）的任务行。
func (s *Service) trainingLatestTasks() []TrainingTask {
	if len(s.content.Training.Tasks) == 0 {
		return nil
	}
	latest := ""
	for _, task := range s.content.Training.Tasks {
		if task.StartTime > latest {
			latest = task.StartTime
		}
	}
	out := make([]TrainingTask, 0, len(s.content.Training.Tasks))
	for _, task := range s.content.Training.Tasks {
		if task.StartTime == latest {
			out = append(out, task)
		}
	}
	return out
}

// trainingTaskRows 选本次面板任务: 已绑定任务优先, 否则按权重抽未完成任务。
func (s *Service) trainingTaskRows(actState *trainingActState, act TrainingActivity, params map[string]any) []TrainingTask {
	rows := s.trainingLatestTasks()
	allowed := map[string]struct{}{}
	for _, taskType := range stringList(params, "taskList") {
		allowed[taskType] = struct{}{}
	}
	if len(allowed) > 0 {
		filtered := make([]TrainingTask, 0, len(rows))
		for _, task := range rows {
			if _, ok := allowed[task.TaskType]; ok {
				filtered = append(filtered, task)
			}
		}
		rows = filtered
	}
	byID := make(map[int64]TrainingTask, len(rows))
	for _, task := range rows {
		byID[task.ID] = task
	}
	if len(actState.Tasks) > 0 {
		picked := make([]TrainingTask, 0, len(actState.Tasks))
		for _, id := range actState.Tasks {
			if task, ok := byID[id]; ok {
				picked = append(picked, task)
			}
		}
		if len(picked) > 0 {
			return picked
		}
	}
	n := int(max(1, act.TaskTimes))
	available := make([]TrainingTask, 0, len(rows))
	for _, task := range rows {
		if actState.Done[strconv.FormatInt(task.ID, 10)] == 0 {
			available = append(available, task)
		}
	}
	weights := make([]int64, len(available))
	for i, task := range available {
		weights[i] = max(1, task.Weight)
	}
	selector := newRNG(act.ActivityID + "|" + gameDay(s.now()) + "|" + strconv.FormatInt(actState.Refresh, 10))
	picked := make([]TrainingTask, 0, n)
	for _, idx := range selector.pickN(weights, n) {
		picked = append(picked, available[idx])
	}
	actState.Tasks = make([]int64, 0, len(picked))
	for _, task := range picked {
		actState.Tasks = append(actState.Tasks, task.ID)
	}
	return picked
}

// trainingTiers 返回当前活动的积分档位（按积分升序）。
func (s *Service) trainingTiers(act TrainingActivity) []TrainingTier {
	allowed := make(map[int64]struct{}, len(act.LevelID))
	for _, id := range act.LevelID {
		allowed[id] = struct{}{}
	}
	out := make([]TrainingTier, 0, len(s.content.Training.Tiers))
	for _, tier := range s.content.Training.Tiers {
		if _, ok := allowed[tier.ID]; ok {
			out = append(out, tier)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].NeedPoints != out[j].NeedPoints {
			return out[i].NeedPoints < out[j].NeedPoints
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// trainingPool 构造 `reward_pool_list`（礼包 id → 商品条目）。
func (s *Service) trainingPool() map[string]any {
	out := make(map[string]any, len(s.content.Training.Gifts))
	for gid, rows := range s.content.Training.Gifts {
		items := make([]any, 0, len(rows))
		for _, raw := range rows {
			id, num, ok := pair(raw)
			if !ok {
				continue
			}
			good, exists := s.content.storeGood(id)
			if !exists {
				continue
			}
			items = append(items, map[string]any{
				"id": id, "num": num, "number": num, "name": good.Name,
				"itemId": good.ItemID, "icon": good.Icon, "type": 1,
			})
		}
		out[gid] = items
	}
	return out
}

// trainingBody 构造限时历练面板。
func (s *Service) trainingBody(actState *trainingActState, act TrainingActivity, tasks []TrainingTask) map[string]any {
	taskList := make([]any, 0, len(tasks))
	completed := int64(0)
	for _, task := range tasks {
		id := strconv.FormatInt(task.ID, 10)
		stateValue := int64(0)
		if actState.Done[id] != 0 {
			stateValue = 1
			completed++
		}
		taskList = append(taskList, map[string]any{
			"id": task.ID, "state": stateValue, "name": task.Name, "desc": task.Desc,
			"score": max(1, task.NeedPoints), "cnumber": max(1, task.CNum),
			"progress": actState.TaskProgress[id], "tasktype": task.TaskType,
		})
	}
	pool := s.trainingPool()
	rewardList := make([]any, 0)
	taskTypes := make([]any, 0, len(tasks))
	for _, task := range tasks {
		taskTypes = append(taskTypes, task.TaskType)
	}
	for _, tier := range s.trainingTiers(act) {
		grade := tier.NeedPoints
		stateValue := int64(0)
		if actState.Got[strconv.FormatInt(tier.ID, 10)] != 0 {
			stateValue = 2
		} else if actState.Point >= grade {
			stateValue = 1
		}
		giftIDs := make([]any, 0, len(tier.GiftIDs))
		for _, id := range tier.GiftIDs {
			if id != 0 {
				giftIDs = append(giftIDs, id)
			}
		}
		exchange := actState.RewardGift[strconv.FormatInt(tier.ID, 10)]
		var reward any = []any{}
		if len(tier.GiftIDs) > 0 {
			if items, ok := pool[strconv.FormatInt(tier.GiftIDs[0], 10)]; ok {
				reward = items
			}
		}
		entry := map[string]any{
			"rid": tier.ID, "state": stateValue, "grade": grade,
			"reward_ids": giftIDs, "reward": reward,
		}
		if exchange != 0 {
			entry["exchange_id"] = exchange
		} else {
			entry["exchange_id"] = nil
		}
		rewardList = append(rewardList, entry)
	}
	return map[string]any{
		"act_name":         "限时历练",
		"detail_desc":      []string{"完成任务获得历练分，累积历练分领取奖励。", "每日可刷新任务，积分越高奖励越好。"},
		"point":            actState.Point,
		"refresh_cost":     act.RefreshMoney,
		"completion_times": completed,
		"task_limit":       max(1, act.TaskTimes),
		"reward_list":      rewardList,
		"reward_pool_list": pool,
		"task_list":        taskList,
		"tasktype_pool":    taskTypes,
	}
}
