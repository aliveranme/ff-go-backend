package tasksystem

import (
	"context"
	"net/http"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// handleTaskList 实现 POST /api/v5/get_task_list (官方声明为 GET)。
func (m *Module) handleTaskList(r *http.Request, _ map[string]any) (map[string]any, error) {
	accountID, userID, err := m.user(r)
	if err != nil {
		return nil, err
	}
	return m.taskList(r.Context(), accountID, userID)
}

// taskList 返回周任务记录; 等价于官方 TaskFactory::getTaskIds() 里的 task22。
//
// DigongYiji 首次访问会建一条 state=3 (未接取) 的周记录; 已提交的记录在新
// 一周首次访问时重置。官方 task22 只有这一条, 所以 data 只有 task22 一个键。
func (m *Module) taskList(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	now := m.now()
	var view map[string]any
	err := m.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		record := ensureWeekly(&st, userID, now)
		if err := saveState(role, st); err != nil {
			return err
		}
		view = map[string]any{
			"task_id":     record.TaskID,
			"uid":         record.UID,
			"start_time":  record.StartTime,
			"finish_time": record.FinishTime,
			"end_time":    record.EndTime,
			"state":       record.State,
			"dcount":      record.DCount,
			"zcount":      record.ZCount,
			"extra":       record.Extra,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{weeklyTaskID: view}, nil
}

// ensureWeekly 取 (或创建/重置) 本周的 task22 记录。
func ensureWeekly(st *state, userID int64, now time.Time) *weeklyState {
	weekStart, _ := weekBounds(now)
	record := st.Weekly[weeklyTaskID]
	if record == nil {
		record = &weeklyState{
			TaskID: weeklyTaskID,
			UID:    userID,
			State:  weeklyOpen,
			Extra:  map[string]any{"gujiPoint": 0},
		}
		st.Weekly[weeklyTaskID] = record
	}
	if record.State == weeklySubmit && record.StartTime < weekStart.Unix() {
		record.StartTime = 0
		record.FinishTime = 0
		record.EndTime = 0
		record.State = weeklyOpen
		record.DCount = 0
		record.Extra = map[string]any{"gujiPoint": 0}
	}
	if record.Extra == nil {
		record.Extra = map[string]any{"gujiPoint": 0}
	}
	if record.UID == 0 {
		record.UID = userID
	}
	return record
}
