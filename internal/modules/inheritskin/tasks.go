package inheritskin

import (
	"context"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// TaskReply 是地宫古迹任务的应答; Code 通常是 0, 只有「跨周后才提交」的
// 历史任务会回官方 errcode 5 (成功但不再发奖)。
type TaskReply struct {
	Data map[string]any
	Code int
}

// TaskInfo 实现 get_task_info (官方 DigongYiji::getTaskInfo):
// 没有记录时创建一条空闲任务 (state=3) 并落账。
func (s *Service) TaskInfo(ctx context.Context, accountID string, userID int64) (TaskReply, error) {
	var payload map[string]any
	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if !st.rollTask(s.now(), s.content.Task, role.Int("lv")) {
			if st.Task == nil {
				return nil
			}
			payload = taskPayload(st.Task)
			return nil
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		payload = taskPayload(st.Task)
		return nil
	})
	if err != nil {
		return TaskReply{}, err
	}
	return TaskReply{Data: payload}, nil
}

// AcceptTask 实现 accept_task (官方 DigongYiji::acceptTask)。
//
// errcode: 0 成功 / 1 已完成 / 2 已接取 / 3 周期内已提交 / 4 服务器错误。
func (s *Service) AcceptTask(ctx context.Context, accountID string, userID int64, extra map[string]any) (TaskReply, error) {
	var payload map[string]any
	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.rollTask(s.now(), s.content.Task, role.Int("lv"))
		task := st.Task
		switch task.State {
		case taskStateFinish:
			return failCode(1, "已完成，无法接取")
		case taskStateTake:
			return failCode(2, "已接取，无需重复接取")
		case taskStateSubmit:
			return failCode(3, "周期内已提交最大值，无法接取")
		}
		applyTaskExtra(task, extra)
		task.State = taskStateTake
		task.StartTime = s.unix()
		task.FinishTime = 0
		task.EndTime = 0
		if err := saveState(role, st); err != nil {
			return err
		}
		payload = taskPayload(task)
		return nil
	})
	if err != nil {
		return TaskReply{}, err
	}
	s.log.Info("inheritskin: guji task accepted", "account", accountID, "userid", userID)
	return TaskReply{Data: payload}, nil
}

// FinishTask 实现 finish_task (官方 DigongYiji::finishTask):
// 记录本次地宫古迹积分并进入待提交状态。
//
// errcode: 0 成功 / 2 未接取 / 3 已提交。
func (s *Service) FinishTask(ctx context.Context, accountID string, userID int64, extra map[string]any) (TaskReply, error) {
	var payload map[string]any
	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.rollTask(s.now(), s.content.Task, role.Int("lv"))
		task := st.Task
		switch task.State {
		case taskStateIdle:
			return failCode(2, "任务未接取，无法完成")
		case taskStateSubmit:
			return failCode(3, "任务已提交，无法完成")
		}
		if point, ok := taskExtraInt(extra, "gujiPoint"); ok {
			task.GujiPoint = point
		}
		applyTaskExtra(task, extra)
		task.State = taskStateFinish
		task.FinishTime = s.unix()
		task.DCount++
		if err := saveState(role, st); err != nil {
			return err
		}
		payload = taskPayload(task)
		return nil
	})
	if err != nil {
		return TaskReply{}, err
	}
	return TaskReply{Data: payload}, nil
}

// ResetTask 实现 reset_task (官方 DigongYiji::resetTask):
// 只能重置「已完成待提交」的任务。
//
// errcode: 0 成功 / 1 未接取 / 2 已接取 / 3 已提交。
func (s *Service) ResetTask(ctx context.Context, accountID string, userID int64) (TaskReply, error) {
	var payload map[string]any
	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.rollTask(s.now(), s.content.Task, role.Int("lv"))
		task := st.Task
		switch task.State {
		case taskStateIdle:
			return failCode(1, "任务处于未接取状态，无法重置")
		case taskStateTake:
			return failCode(2, "任务处于已接取状态，无法重置")
		case taskStateSubmit:
			return failCode(3, "任务处于已提交状态，无法重置")
		}
		task.State = taskStateTake
		task.FinishTime = 0
		task.EndTime = 0
		task.GujiPoint = 0
		if err := saveState(role, st); err != nil {
			return err
		}
		payload = taskPayload(task)
		return nil
	})
	if err != nil {
		return TaskReply{}, err
	}
	return TaskReply{Data: payload}, nil
}

// SubmitTask 实现 submit_task (官方 DigongYiji::submitTask):
// 按地宫积分档位发奖并记一次提交。
//
// errcode: 0 成功 / 1 已提交 / 2 未接取 / 3 尚未完成 / 4 任务异常 / 5 跨周后才提交。
func (s *Service) SubmitTask(ctx context.Context, accountID string, userID int64) (TaskReply, error) {
	var reply TaskReply
	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		previousState := int64(-1)
		if st.Task != nil {
			previousState = st.Task.State
		}
		rolled := st.rollTask(s.now(), s.content.Task, role.Int("lv"))
		task := st.Task

		// 上周完成、这周才提交: 官方 refreshTask 后回 errcode 5, 不发奖。
		if rolled && previousState == taskStateFinish {
			if err := saveState(role, st); err != nil {
				return err
			}
			reply = TaskReply{
				Code: 5,
				Data: map[string]any{
					"task":   taskPayload(task),
					"reward": emptyReward(),
				},
			}
			return nil
		}

		switch task.State {
		case taskStateIdle:
			return failCode(2, "任务未接取，无法提交")
		case taskStateTake:
			return failCode(3, "任务未完成，无法提交")
		case taskStateSubmit:
			return failCode(1, "任务已提交，无需重复提交")
		}
		if task.FinishTime < task.StartTime {
			return failCode(4, "任务异常，无法提交")
		}
		if !s.content.IsMilestone(task.GujiPoint) || task.RoleLv <= 0 {
			return failCode(4, "任务异常，无法提交")
		}

		reward, items := s.taskReward()
		for propID, count := range items {
			current := propsOf(role)[propID]
			if err := setProp(role, propID, current+count); err != nil {
				return err
			}
		}

		task.State = taskStateSubmit
		task.EndTime = s.unix()
		task.ZCount++
		task.DCount++
		if err := saveState(role, st); err != nil {
			return err
		}
		reply = TaskReply{Data: map[string]any{
			"task":   taskPayload(task),
			"reward": reward,
		}}
		return nil
	})
	if err != nil {
		return TaskReply{}, err
	}
	if reply.Code == 0 {
		s.log.Info("inheritskin: guji task submitted", "account", accountID, "userid", userID)
	}
	return reply, nil
}

// taskReward 返回地宫古迹的提交奖励与要入账的道具。
//
// 官方按 task_reward_config 的 jobreward1/2 * 等级系数给 exp/pot, 并按
// task_reward_prop 随机掉落; 这两张表都只存在于后台 Options, 本后端没有。
// 这里保留官方 fb220 里真实会掉的改良道具 (复思之书 x1), client.attrs 留空,
// 不凭空造 exp/潜能 (doc.go 记差异)。
func (s *Service) taskReward() (map[string]any, map[string]int64) {
	items := map[string]int64{}
	if _, ok := s.content.Prop(s.content.Task.RewardProp); ok && s.content.Task.RewardPropCount > 0 {
		items[s.content.Task.RewardProp] = s.content.Task.RewardPropCount
	}
	return map[string]any{
		"client": map[string]any{"attrs": map[string]any{}},
		"server": map[string]any{
			"currency":         map[string]any{},
			"selfCreatedItems": items,
		},
	}, items
}

// emptyReward 是「跨周提交」时的空奖励。
func emptyReward() map[string]any {
	return map[string]any{
		"client": map[string]any{"attrs": map[string]any{}},
		"server": map[string]any{
			"currency":         map[string]any{},
			"selfCreatedItems": map[string]int64{},
		},
	}
}

// taskPayload 转成客户端 __updateTaskInfo 逐字段读的形状。
func taskPayload(task *taskState) map[string]any {
	return map[string]any{
		"task_id":     task.TaskID,
		"state":       task.State,
		"start_time":  task.StartTime,
		"finish_time": task.FinishTime,
		"end_time":    task.EndTime,
		"dcount":      task.DCount,
		"zcount":      task.ZCount,
		"extra": map[string]any{
			"gujiPoint": task.GujiPoint,
			"roleLv":    task.RoleLv,
			"luck":      task.Luck,
			"kongfu":    task.Kongfu,
			"exp":       task.Exp,
		},
	}
}

// applyTaskExtra 把上行 extra 里的角色快照写进任务 (官方 acceptTask 的
// {roleLv,luck,kongfu,exp} 与 finishTask 的 {gujiPoint})。
func applyTaskExtra(task *taskState, extra map[string]any) {
	if extra == nil {
		return
	}
	if value, ok := extra["roleLv"]; ok {
		task.RoleLv = intOf(value)
	}
	if value, ok := extra["luck"]; ok {
		task.Luck = intOf(value)
	}
	if value, ok := extra["kongfu"]; ok {
		task.Kongfu = intOf(value)
	}
	if value, ok := extra["exp"]; ok {
		task.Exp = intOf(value)
	}
	if value, ok := extra["gujiPoint"]; ok {
		task.GujiPoint = intOf(value)
	}
}

// taskExtraInt 读取 extra 里的一个整数。
func taskExtraInt(extra map[string]any, key string) (int64, bool) {
	if extra == nil {
		return 0, false
	}
	value, ok := extra[key]
	if !ok {
		return 0, false
	}
	n, ok := numberValue(value)
	return n, ok
}

// defaultTaskID 是地宫古迹任务的固定 id (客户端 SelfCreatedSkillTaskModel 写死)。
const defaultTaskID = "task22"

// taskIDFromBody 归一客户端上行的 task_id; 官方 TaskFactory 只认 task22。
func taskIDFromBody(body map[string]any) string {
	id := strings.TrimSpace(stringOf(body["task_id"]))
	if id == "" {
		return defaultTaskID
	}
	return id
}

// parseExtra 读取上行 extra 对象 (客户端有时直接平铺字段)。
func parseExtra(body map[string]any) map[string]any {
	if body == nil {
		return nil
	}
	if extra, ok := body["extra"].(map[string]any); ok {
		return extra
	}
	out := map[string]any{}
	for _, key := range []string{"gujiPoint", "roleLv", "luck", "kongfu", "exp"} {
		if value, ok := body[key]; ok {
			out[key] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
