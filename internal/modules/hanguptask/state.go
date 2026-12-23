package hanguptask

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// stateKey 是本模块在角色档里的字段名。官方把进行中/历史挂机任务放在
	// tbl_hang_task, 点击记录放 tbl_click_hang_task, 异常上传放
	// tbl_abnormal_hang_task; 本服按角色合并进存档的 _hangup, 与角色档
	// 同一次 roledata.Update 落盘, 不开新 SQL 表。
	stateKey = "_hangup"

	// stateVersion 是 _hangup 的结构版本; 更高版本拒绝读写。
	stateVersion int64 = 1

	// maxHangTime 复现 TaskConst.MaxHangUpTime = 72*3600 (官方
	// HangUpTaskController::$max_hang_time = 259200)。
	maxHangTime int64 = 72 * 3600

	// 官方 tbl_hang_task 的状态: 0 进行中, 1 已结算, 2 作废, 3 任务作废。
	taskStateRunning  int64 = 0
	taskStateFinished int64 = 1
	taskStateVoid     int64 = 2

	// 角色档里保留的账本条目上限, 防止客户端反复上传把存档撑大。
	maxTasks      = 16
	maxAbnormals  = 8
	maxClickTasks = 64
	maxTaskIDLen  = 64

	// maxTaskVersion 是服务端可发放的最大挂机版本号: 2^53 仍能被客户端
	// Lua number (IEEE-754 double) 精确表示。客户端回传的版本必须小于
	// 它, 保证 +1 不丢精度也不溢出; NextVersion 到达该值后再次开始报
	// "任务版本已耗尽"。
	maxTaskVersion int64 = 1 << 53

	// clickDayLayout 复现官方 date("Ymd"), 按服务器本地日历日换日。
	clickDayLayout = "20060102"
)

// hangTask 是 tbl_hang_task 的一行。
//
// version 是官方 HangUpTask::getNewVersion 生成的版本令牌; 官方是加密串,
// 本服按角色单调递增的数字 (客户端只把它原样回传)。
type hangTask struct {
	TaskID    string         `json:"task_id"`
	Version   int64          `json:"version"`
	StartTime int64          `json:"start_time"`
	EndTime1  int64          `json:"end_time1"`
	EndTime2  int64          `json:"end_time2,omitempty"`
	State     int64          `json:"state"`
	Extra     map[string]any `json:"extra,omitempty"`
	Reward    map[string]any `json:"reward,omitempty"`
	// Abnormal 标记这一行来自 upload_abnormal_hangUp_task 的版本修复。
	Abnormal bool `json:"abnormal,omitempty"`
}

// settlement 是一次停止结算, 也作为重复停止请求的回放凭据。
type settlement struct {
	TaskID     string         `json:"task_id"`
	Version    int64          `json:"version"`
	StartTime  int64          `json:"start_time"`
	FinishTime int64          `json:"finish_time"`
	Elapsed    int64          `json:"elapsed"`
	Reward     map[string]any `json:"reward,omitempty"`
}

// clickRecord 是 tbl_click_hang_task 按任务聚合后的当日计数。
type clickRecord struct {
	Day    string         `json:"day"`
	Count  int64          `json:"count"`
	Extra  map[string]any `json:"extra,omitempty"`
	Reward map[string]any `json:"reward,omitempty"`
}

// abnormalRecord 是 tbl_abnormal_hang_task 的一行 (按角色只允许一条)。
type abnormalRecord struct {
	TaskID     string `json:"task_id"`
	Version    int64  `json:"version"`
	StartTime  int64  `json:"start_time"`
	UploadedAt int64  `json:"uploaded_at"`
}

// state 是 _hangup 的完整结构。
type state struct {
	Version     int64                  `json:"version"`
	NextVersion int64                  `json:"next_version"`
	Tasks       []hangTask             `json:"tasks,omitempty"`
	Last        *settlement            `json:"last,omitempty"`
	Click       map[string]clickRecord `json:"click,omitempty"`
	Abnormal    []abnormalRecord       `json:"abnormal,omitempty"`
}

// loadState 读取角色档状态; 空字段视为新账。
func loadState(role *roledata.Role) (*state, error) {
	st := &state{Version: stateVersion}
	if raw := strings.TrimSpace(role.String(stateKey)); raw != "" {
		if err := json.Unmarshal([]byte(raw), st); err != nil {
			return nil, fmt.Errorf("hanguptask: decoding role state: %w", ErrCorruptState)
		}
		if st.Version > stateVersion {
			return nil, fmt.Errorf("hanguptask: unsupported state version %d: %w", st.Version, ErrCorruptState)
		}
	}
	st.Version = stateVersion
	st.normalize()
	return st, nil
}

// saveState 把状态写回角色档; 落盘由 roledata.Update 统一负责。
func saveState(role *roledata.Role, st *state) error {
	st.Version = stateVersion
	st.normalize()
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("hanguptask: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) normalize() {
	if st.Version < stateVersion {
		st.Version = stateVersion
	}
	if st.NextVersion < 0 {
		st.NextVersion = 0
	}
	if st.Click == nil {
		st.Click = make(map[string]clickRecord)
	}

	// 同一版本只保留最后一行 (官方 stop 重放会新插一行同版本记录,
	// 本服把重放收敛成幂等更新)。
	kept := make([]hangTask, 0, len(st.Tasks))
	index := make(map[int64]int, len(st.Tasks))
	for _, task := range st.Tasks {
		task.TaskID = strings.TrimSpace(task.TaskID)
		if task.TaskID == "" {
			continue
		}
		if task.Version < 0 {
			task.Version = 0
		}
		if task.EndTime1 <= 0 && task.StartTime > 0 {
			task.EndTime1 = task.StartTime + maxHangTime
		}
		if at, ok := index[task.Version]; ok {
			kept[at] = task
			continue
		}
		index[task.Version] = len(kept)
		kept = append(kept, task)
	}
	// 只允许最后一条进行中的任务继续运行, 更早的进行中记录按官方
	// "回档设置数据无效" 的语义作废。
	running := -1
	for at := range kept {
		if kept[at].State == taskStateRunning {
			running = at
		}
	}
	for at := range kept {
		if kept[at].State == taskStateRunning && at != running {
			kept[at].State = taskStateVoid
		}
	}
	if len(kept) > maxTasks {
		kept = kept[len(kept)-maxTasks:]
	}
	st.Tasks = kept

	for _, task := range st.Tasks {
		if task.Version > st.NextVersion {
			st.NextVersion = task.Version
		}
	}
	if st.Last != nil && st.Last.Version > st.NextVersion {
		st.NextVersion = st.Last.Version
	}

	// 点击账: 只保留数量合法的任务, 并按 task_id 排序保证落盘稳定。
	if len(st.Click) > maxClickTasks {
		keys := make([]string, 0, len(st.Click))
		for key := range st.Click {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys[:len(keys)-maxClickTasks] {
			delete(st.Click, key)
		}
	}

	abnormal := make([]abnormalRecord, 0, len(st.Abnormal))
	seen := make(map[string]struct{}, len(st.Abnormal))
	for _, row := range st.Abnormal {
		row.TaskID = strings.TrimSpace(row.TaskID)
		if row.TaskID == "" {
			continue
		}
		key := fmt.Sprintf("%s\x00%d", row.TaskID, row.Version)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		abnormal = append(abnormal, row)
	}
	if len(abnormal) > maxAbnormals {
		abnormal = abnormal[len(abnormal)-maxAbnormals:]
	}
	st.Abnormal = abnormal
}

// activeTask 返回最后一条进行中的任务。
func (st *state) activeTask() *hangTask {
	for at := len(st.Tasks) - 1; at >= 0; at-- {
		if st.Tasks[at].State == taskStateRunning {
			return &st.Tasks[at]
		}
	}
	return nil
}

// taskByVersion 复现官方 getHangTaskByVersion: uid + version, 取 id 最大的一行,
// 历史 (已结算/作废) 任务同样能查到。
func (st *state) taskByVersion(version int64) *hangTask {
	for at := len(st.Tasks) - 1; at >= 0; at-- {
		if st.Tasks[at].Version == version {
			return &st.Tasks[at]
		}
	}
	return nil
}

// yashiExpiry 读雅士到期时间。
//
// 官方读 tbl_month_product (product_id = Game::getYashiProductKey), 本服雅士
// 权益由 shop 模块维护在 _shop.privilege.yashi_expired_time; 部分老存档把
// 到期时间直接写在角色属性 yashi 上, 作为回退。
func yashiExpiry(role *roledata.Role) int64 {
	if shop, ok := role.Doc["_shop"].(map[string]any); ok {
		if privilege, ok := shop["privilege"].(map[string]any); ok {
			if expiry, ok := toInt64(privilege["yashi_expired_time"]); ok && expiry > 0 {
				return expiry
			}
		}
	}
	if expiry := role.Int("yashi"); expiry > 0 {
		return expiry
	}
	return 0
}
