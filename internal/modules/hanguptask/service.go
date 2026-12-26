package hanguptask

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// abnormalFutureSkew 允许客户端上传的 taskStartTime 比服务器时间最多快 5 分钟,
// 用于容忍设备时钟误差; 更远的"未来开始"一律拒绝。
const abnormalFutureSkew int64 = 5 * 60

// Service 是挂机任务的领域入口。
//
// 官方账本分三张表: tbl_hang_task (进行中/历史任务), tbl_click_hang_task
// (打工点击记录), tbl_abnormal_hang_task (版本修复上传)。本服把它们合并进
// 角色档 _hangup, 与角色存档同一次 roledata.Update 落盘。
//
// 收益口径: 官方 stop_hang_up_task 只把客户端算好的 reward 存进
// tbl_hang_task, 不发钱; 本服照做 —— reward 仅作审计留痕, 不写钱包/货币,
// 因此不存在伪造货币的路径。耗时 (elapsed) 由服务端按 start_time 复算并
// 封顶 72 小时, 客户端上报的 calFinishTime 只能把结算时间往**回**收。
type Service struct {
	roles    *roledata.Service
	versions *dataver.Counter
	now      func() time.Time
}

// NewService 构造领域服务; 依赖必须非空。
func NewService(roles *roledata.Service, versions *dataver.Counter) (*Service, error) {
	if roles == nil {
		return nil, errors.New("hanguptask: roledata service is required")
	}
	if versions == nil {
		return nil, errors.New("hanguptask: dataver counter is required")
	}
	return &Service{roles: roles, versions: versions, now: time.Now}, nil
}

// Start 实现 POST /api/v5/start_hang_up_task。
//
// 没有进行中的任务时新建一行 (end_time1 = start + 72h), 并返回服务端
// 生成的 version; 同一任务用上一个 version 重放时回放原 start_time/version
// (官方同样会先作废旧回档行, 这里收敛为幂等)。已有别的进行中任务时拒绝,
// 避免客户端双击挂出两个任务。
func (s *Service) Start(ctx context.Context, accountID string, userID int64, req startRequest) (map[string]any, error) {
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if active := st.activeTask(); active != nil {
			if active.TaskID == req.TaskID && replayVersion(req.Version, active.Version) {
				data = startPayload(*active)
				return nil
			}
			return fail(codeBusiness, "已有进行中的挂机任务")
		}
		// 这四项是客户端结算公式的输入；缺失时客户端 __restoreHangUp 无法
		// 领回任务，会留下既停不了也收不了尾的旧局。开新局前立即拒绝。
		if !validStartStats(req.Extra) {
			return fail(codeBusiness, "挂机参数异常，请重试")
		}
		if st.NextVersion < 0 || st.NextVersion >= maxTaskVersion {
			return fail(codeBusiness, "任务版本已耗尽")
		}
		version := st.NextVersion + 1
		if req.Version >= version {
			if req.Version >= maxTaskVersion {
				return fail(codeBusiness, "参数错误")
			}
			version = req.Version + 1
		}
		start := s.now().Unix()
		task := hangTask{
			TaskID:    req.TaskID,
			Version:   version,
			StartTime: start,
			EndTime1:  start + maxHangTime,
			State:     taskStateRunning,
			Extra:     cleanObject(req.Extra),
		}
		st.Tasks = append(st.Tasks, task)
		if version > st.NextVersion {
			st.NextVersion = version
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		data = startPayload(task)
		return nil
	})
	if err != nil {
		return nil, wrapf("hanguptask: starting task", err)
	}
	return data, nil
}

// Stop 实现 POST /api/v5/stop_hang_up_task。
//
// 结算时间由服务端掌舵: finish = min(now, start + 72h), 客户端 extra 里的
// calFinishTime 只允许把 finish 提前 (不能超过 now/72h 封顶), 因此 elapsed
// 恒在 [0, 72h] 内。重复停止同一任务回放上次结算, 不会重复改档。
//
// reward 原样 (清洗非法数值后) 存进结算记录, 官方也是客户端本地结算收益,
// 服务端不发放货币。
func (s *Service) Stop(ctx context.Context, accountID string, userID int64, req stopRequest) (map[string]any, error) {
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if replay := st.replayStop(req); replay != nil {
			data = settlementPayload(*replay)
			return nil
		}
		active := st.activeTask()
		if active == nil || active.TaskID != req.TaskID {
			// 幻影停止：客户端本地还有挂机任务，但服务端没有对应记录
			// （存档回滚/导入丢档/GM 重置）。回零奖励结算让客户端收尾，
			// 不写钱包、不动仍在进行的其它记录，避免每帧重试形成请求风暴。
			start := int64(0)
			if claimed, ok := toInt64(req.Extra["calStartTime"]); ok && claimed > 0 {
				start = claimed
			}
			data = map[string]any{
				"task_id":    req.TaskID,
				"version":    req.Version,
				"start_time": start,
				"end_time":   start,
				"elapsed":    int64(0),
				"reward":     map[string]any{},
				"phantom":    true,
			}
			return nil
		}
		start := active.StartTime
		finish := s.now().Unix()
		if claimed, ok := toInt64(req.Extra["calFinishTime"]); ok && claimed >= start && claimed < finish {
			finish = claimed
		}
		if capTime := start + maxHangTime; finish > capTime {
			finish = capTime
		}
		if finish < start {
			finish = start
		}
		elapsed := finish - start
		if elapsed > maxHangTime {
			elapsed = maxHangTime
		}
		reward := cleanObject(req.Reward)
		active.State = taskStateFinished
		active.EndTime2 = finish
		active.Reward = reward
		active.Extra = mergeObjects(active.Extra, cleanObject(req.Extra))
		settled := settlement{
			TaskID:     active.TaskID,
			Version:    req.Version,
			StartTime:  start,
			FinishTime: finish,
			Elapsed:    elapsed,
			Reward:     reward,
		}
		st.Last = &settled
		if err := saveState(role, st); err != nil {
			return err
		}
		data = settlementPayload(settled)
		return nil
	})
	if err != nil {
		return nil, wrapf("hanguptask: stopping task", err)
	}
	return data, nil
}

// YashiTime 实现 GET/POST /api/v5/get_hangUp_yashi_time。
//
// 官方 getYashiRecord 用任务 start_time 去 tbl_month_product 查雅士记录,
// 返回 [{start_time,end_time}]。本服雅士权益只有一条到期时间
// (_shop.privilege.yashi_expired_time), 因此返回挂机开始到
// min(now, start+72h, 雅士到期) 的加成时段; 没有雅士时返回空数组。
func (s *Service) YashiTime(ctx context.Context, accountID string, userID int64, version int64) ([]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, wrapf("hanguptask: loading role", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	task := st.taskByVersion(version)
	if task == nil {
		return nil, fail(codeInvalid, "参数异常")
	}
	start := task.StartTime
	end := s.now().Unix()
	if capTime := start + maxHangTime; end > capTime {
		end = capTime
	}
	// 没有雅士 (expiry 0) 或雅士在任务开始前已过期时没有加成时段。
	if expiry := yashiExpiry(role); expiry < end {
		end = expiry
	}
	items := make([]any, 0, 1)
	if start > 0 && end > start {
		items = append(items, map[string]any{
			"start_time": start,
			"end_time":   end,
		})
	}
	return items, nil
}

// Info 实现 Python 单机扩展 POST/GET /api/v5/get_hangUp_task_info。
//
// 字段与 Python 版本对齐: task_id/start_time/extra 取当前进行中的任务,
// version 是下一次开始要回传的版本, click_daily 是 {task_id: [YYYYMMDD, count]}。
// 没有进行中任务时 task_id 为空、start_time 为 0，但保留上一次 extra 与点击账。
func (s *Service) Info(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, wrapf("hanguptask: loading role", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	task := st.activeTask()
	var last *hangTask
	if len(st.Tasks) > 0 {
		last = &st.Tasks[len(st.Tasks)-1]
	}
	extra := map[string]any{}
	if task != nil && task.Extra != nil {
		extra = task.Extra
	} else if task == nil && last != nil && last.Extra != nil {
		extra = last.Extra
	}
	version := st.NextVersion
	if task != nil && task.Version > version {
		version = task.Version
	}
	click := make(map[string]any, len(st.Click))
	for taskID, record := range st.Click {
		click[taskID] = []any{record.Day, record.Count}
	}
	data := map[string]any{
		"task_id":     "",
		"start_time":  int64(0),
		"extra":       extra,
		"version":     version,
		"click_daily": click,
	}
	if task != nil {
		data["task_id"] = task.TaskID
		data["start_time"] = task.StartTime
	}
	return data, nil
}

// RecordClick 实现 POST /api/v5/record_click_task。
//
// 官方把每次点击写一行 tbl_click_hang_task; 本服按任务聚合成当日计数
// (跨日归零), 未知 task_id 也照常记账 —— 客户端按钮回调只看 errcode,
// 回失败会把界面锁在"处理中"。reward/extra 同样只留痕, 不加货币。
func (s *Service) RecordClick(ctx context.Context, accountID string, userID int64, req clickRequest) (map[string]any, error) {
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		day := s.now().Format(clickDayLayout)
		record := st.Click[req.TaskID]
		if record.Day != day {
			record = clickRecord{Day: day}
		}
		record.Count++
		record.Extra = cleanObject(req.Extra)
		record.Reward = cleanObject(req.Reward)
		st.Click[req.TaskID] = record
		if err := saveState(role, st); err != nil {
			return err
		}
		data = map[string]any{
			"task_id": req.TaskID,
			"day":     day,
			"count":   record.Count,
		}
		return nil
	})
	if err != nil {
		return nil, wrapf("hanguptask: recording click", err)
	}
	return data, nil
}

// UploadAbnormal 实现 POST /api/v5/upload_abnormal_hangUp_task。
//
// 客户端升级后版本号对不上时用当前任务重新上报 (__repairVersion)。官方:
// 已有同 version 任务 → 直接成功; 否则每个 uid 只接受一条异常记录, 并把
// 任务写回 tbl_hang_task, 让客户端能继续结算。本服照此实现, 并校验
// taskStartTime 不是未来时间; 已有不同任务在跑时拒绝覆盖。
func (s *Service) UploadAbnormal(ctx context.Context, accountID string, userID int64, req abnormalRequest) (map[string]any, error) {
	if req.StartTime > s.now().Unix()+abnormalFutureSkew {
		return nil, fail(codeBusiness, "参数异常")
	}
	if req.Version >= maxTaskVersion {
		return nil, fail(codeBusiness, "参数异常")
	}
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if existing := st.taskByVersion(req.Version); existing != nil {
			if existing.TaskID == req.TaskID {
				return nil
			}
			return fail(codeBusiness, "参数异常")
		}
		if len(st.Abnormal) > 0 {
			return fail(codeBusiness, "参数异常")
		}
		if active := st.activeTask(); active != nil {
			if active.TaskID != req.TaskID {
				return fail(codeBusiness, "已有进行中的挂机任务")
			}
			active.Version = req.Version
			active.StartTime = req.StartTime
			active.EndTime1 = req.StartTime + maxHangTime
			active.Extra = mergeObjects(active.Extra, req.Extra)
			active.Abnormal = true
		} else {
			st.Tasks = append(st.Tasks, hangTask{
				TaskID:    req.TaskID,
				Version:   req.Version,
				StartTime: req.StartTime,
				EndTime1:  req.StartTime + maxHangTime,
				State:     taskStateRunning,
				Extra:     cleanObject(req.Extra),
				Abnormal:  true,
			})
		}
		if req.Version > st.NextVersion {
			st.NextVersion = req.Version
		}
		st.Abnormal = append(st.Abnormal, abnormalRecord{
			TaskID:     req.TaskID,
			Version:    req.Version,
			StartTime:  req.StartTime,
			UploadedAt: s.now().Unix(),
		})
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf("hanguptask: uploading abnormal task", err)
	}
	return map[string]any{}, nil
}

// validStartStats 校验 start_hang_up_task 的 extra 四个结算输入都是有限数字。
func validStartStats(extra map[string]any) bool {
	for _, key := range []string{"kongfu", "luck", "inheritAddition", "shiSiZhenValue"} {
		value, ok := extra[key]
		if !ok || !finiteNumber(value) {
			return false
		}
	}
	return true
}

func finiteNumber(value any) bool {
	switch typed := value.(type) {
	case json.Number:
		number, err := typed.Float64()
		return err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
	case float64:
		return !math.IsNaN(typed) && !math.IsInf(typed, 0)
	case float32:
		number := float64(typed)
		return !math.IsNaN(number) && !math.IsInf(number, 0)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	default:
		return false
	}
}

// replayVersion 判断客户端带来的 version 是否是当前任务的上一次/当前版本。
func replayVersion(requested, current int64) bool {
	return requested == current || requested+1 == current
}

// replayStop 命中上一次停止结算时回放它 (客户端响应丢失后的重试)。
func (st *state) replayStop(req stopRequest) *settlement {
	last := st.Last
	if last == nil || last.TaskID != req.TaskID {
		return nil
	}
	if last.Version == req.Version {
		return last
	}
	if claimed, ok := toInt64(req.Extra["calStartTime"]); ok && claimed == last.StartTime {
		return last
	}
	return nil
}

func startPayload(task hangTask) map[string]any {
	return map[string]any{
		"start_time": task.StartTime,
		"version":    task.Version,
	}
}

func settlementPayload(settled settlement) map[string]any {
	reward := settled.Reward
	if reward == nil {
		reward = map[string]any{}
	}
	return map[string]any{
		"end_time":   settled.FinishTime,
		"start_time": settled.StartTime,
		"elapsed":    settled.Elapsed,
		"reward":     reward,
	}
}

// mergeObjects 复现官方 array_merge(existing, incoming): incoming 覆盖同键,
// 不修改入参。
func mergeObjects(base, incoming map[string]any) map[string]any {
	if len(base) == 0 && len(incoming) == 0 {
		return nil
	}
	out := make(map[string]any, len(base)+len(incoming))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range incoming {
		out[key] = value
	}
	return out
}
