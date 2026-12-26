package activity

import (
	"context"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// DailyList 实现 GET /api/v5/get_daily_task_list。
func (s *Service) DailyList(ctx context.Context, accountID string, userID int64, _ map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (map[string]any, error) {
		st.Daily.rollover(s.now())
		return s.dailyBody(st), nil
	})
}

// dailyBody 构造每日任务面板。
func (s *Service) dailyBody(st *state) map[string]any {
	tasks := make([]any, 0, len(s.content.DailyTasks))
	for i, task := range s.content.DailyTasks {
		id := task.ID
		if id == 0 {
			id = int64(i + 1)
		}
		key := strconv.FormatInt(id, 10)
		name := task.Name
		if name == "" {
			name = "每日任务" + key
		}
		tasks = append(tasks, map[string]any{
			"tid": id, "id": id, "state": st.Daily.State[key],
			"name": name, "desc": task.Dsc,
			"score": max(10, task.Points), "points": max(10, task.Points),
		})
	}
	rewards := make([]any, 0, len(s.content.DailyChest))
	for _, chest := range s.content.DailyChest {
		rid := 100 + chest.ID
		claimed := st.Daily.Got[strconv.FormatInt(rid, 10)] >= 1
		stateValue := int64(0)
		switch {
		case claimed:
			stateValue = 2
		case st.Daily.Point >= chest.NeedPoint:
			stateValue = 1
		}
		rows := make([]any, 0, len(chest.Rewards))
		for _, raw := range chest.Rewards {
			gid, num, ok := pair(raw)
			if !ok {
				continue
			}
			rows = append(rows, map[string]any{
				"id": gid, "num": num, "number": num,
			})
		}
		rewards = append(rewards, map[string]any{
			"rid": rid, "state": stateValue, "grade": chest.NeedPoint,
			"point": chest.NeedPoint, "reward": rows, "reward_ids": []any{rid},
		})
	}
	return map[string]any{
		"act_name":    "每日任务",
		"detail_desc": []string{"完成每日任务累积活跃积分。", "积分达标可领取宝箱奖励。"},
		"daily_point": st.Daily.Point,
		"task_list":   tasks,
		"reward_list": rewards,
	}
}

// DailyClaim 实现 POST /api/v5/get_daily_task_reward。
func (s *Service) DailyClaim(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	isEmail := emailParam(params)
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		st.Daily.rollover(s.now())
		rid := intParam(params, 101, "rid", "id")
		last := int64(100)
		for _, chest := range s.content.DailyChest {
			if 100+chest.ID > last {
				last = 100 + chest.ID
			}
		}
		if rid >= 1 && rid <= last-100 {
			rid += 100
		}
		if rid < 101 || rid > last {
			return nil, failf(codeBusiness, ErrInvalidRequest, "奖励参数错误。")
		}
		var chest *DailyChest
		for i := range s.content.DailyChest {
			if s.content.DailyChest[i].ID == rid-100 {
				chest = &s.content.DailyChest[i]
				break
			}
		}
		if chest == nil {
			return nil, failf(codeBusiness, ErrUnknownReward, "奖励档位不存在。")
		}
		key := strconv.FormatInt(rid, 10)
		if st.Daily.Got[key] >= 1 {
			return nil, failf(codeBusiness, ErrAlreadyClaimed, "今日已经领取过该宝箱。")
		}
		if st.Daily.Point < chest.NeedPoint {
			return nil, failf(codeBusiness, ErrNotClaimable, "今日积分不足，不可领取。")
		}
		rows := make([]any, 0, len(chest.Rewards))
		type grantRow struct {
			id  string
			num int64
		}
		pending := make([]grantRow, 0, len(chest.Rewards))
		for _, raw := range chest.Rewards {
			gid, num, ok := pair(raw)
			if !ok {
				continue
			}
			entry := s.shopReward(gid, num)
			if entry == nil {
				return nil, failf(codeBusiness, ErrUnknownGoods, "奖励商品不存在")
			}
			rows = append(rows, entry)
			pending = append(pending, grantRow{id: gid, num: num})
		}
		if len(pending) == 0 {
			return nil, failf(codeBusiness, ErrConfig, "奖励数据缺失")
		}
		mailed := false
		for i, row := range pending {
			grantKey := "activity:daily:" + accountID + ":" + strconv.FormatInt(userID, 10) +
				":" + strconv.FormatInt(rid, 10) + ":" + strconv.Itoa(i)
			sent, err := s.grantGoodWithEmail(ctx, role, accountID, userID, row.id, row.num, grantKey, "activity:daily", isEmail)
			if err != nil {
				return nil, err
			}
			if sent {
				mailed = true
			}
		}
		st.Daily.Got[key] = 2
		msg := "领取成功"
		if mailed {
			msg = "物品已达上限，已发放至邮箱，请及时领取。"
		}
		return map[string]any{
			"reward": rows, "msg": msg, "currencyVersion": 0,
		}, nil
	})
}

// DailyAddPoint 实现 POST /api/v5/add_daily_task_point。
func (s *Service) DailyAddPoint(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	taskType := strParam(params, "taskType", "task_id", "taskId")
	if taskType == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "缺少任务标识。")
	}
	return s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (map[string]any, error) {
		st.Daily.rollover(s.now())
		var matched *DailyTask
		for i := range s.content.DailyTasks {
			task := &s.content.DailyTasks[i]
			if task.TaskID == taskType || strconv.FormatInt(task.ID, 10) == taskType {
				matched = task
				break
			}
		}
		if matched == nil {
			return nil, failf(codeBusiness, ErrUnknownReward, "未知每日任务：%s", taskType)
		}
		key := strconv.FormatInt(matched.ID, 10)
		if st.Daily.Done[key] != 0 {
			return map[string]any{"addPoint": 0, "daily_point": st.Daily.Point}, nil
		}
		st.Daily.Done[key] = 1
		st.Daily.State[key] = 1
		points := matched.Points
		if points <= 0 {
			points = 20
		}
		st.Daily.Point += points
		return map[string]any{"addPoint": points, "daily_point": st.Daily.Point}, nil
	})
}
