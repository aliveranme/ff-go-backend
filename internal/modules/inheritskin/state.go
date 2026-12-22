package inheritskin

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// stateKey 是本模块在角色档里的根键 (JSON 字符串, 与 dailymisc 的做法一致)。
	stateKey = "_inheritskin"
	// miscKey 是杂项模块的根键; 创作/改良道具账 (prop) 由官方 add_prop 维护在那里。
	miscKey = "_misc"
	// insightKey 是经脉模块的顿悟账; 传承前必须没有进行中的领悟。
	insightKey = "_insight"
	// clientMirrorKey 是客户端自己的经脉镜像 (破境/冲脉状态)。
	clientMirrorKey = "hiddenMeridianData"
)

// 官方 DigongYiji / 客户端 Definition.lua 的任务状态。
const (
	taskStateIdle   int64 = 3 // 空闲(未接取)
	taskStateTake   int64 = 6 // 已接取
	taskStateFinish int64 = 7 // 已完成, 待提交
	taskStateSubmit int64 = 9 // 已提交
)

// washState 复刻官方 Redis 键 fzjh:attrbute:lists:<uid> 的 (剩余次数, 过期时间)。
//
// 官方语义: 键不存在 → 可用 3 次; 每用一次把键的 TTL 再延长 12 小时,
// 键过期后次数回到 3。这里用 expiresAt 表达同一个窗口。
type washState struct {
	Remaining int64 `json:"remaining"`
	ExpiresAt int64 `json:"expiresAt"`
	LastAt    int64 `json:"lastAt,omitempty"`
}

// taskState 是 tbl_weekly_task_record 里 task22 一行的等价物。
type taskState struct {
	TaskID     string `json:"taskId"`
	State      int64  `json:"state"`
	StartTime  int64  `json:"startTime"`
	FinishTime int64  `json:"finishTime"`
	EndTime    int64  `json:"endTime"`
	DCount     int64  `json:"dcount"`
	ZCount     int64  `json:"zcount"`
	GujiPoint  int64  `json:"gujiPoint"`
	RoleLv     int64  `json:"roleLv"`
	Luck       int64  `json:"luck"`
	Kongfu     int64  `json:"kongfu"`
	Exp        int64  `json:"exp"`
	Week       string `json:"week"`
}

// improvement 是一次改良道具的消耗记录 (官方的招式重掷结果不在本后端)。
type improvement struct {
	SkillID   string `json:"skillId"`
	ZhaoIndex int64  `json:"zhaoIndex"`
	PropID    string `json:"propId"`
	Level     int64  `json:"lv"`
	At        int64  `json:"at"`
}

// roleState 是角色档里的 _inheritskin 账。
//
// 道具数量不在这里: 官方 add_prop 已经把创作/改良道具记进 _misc.prop,
// 本模块复用同一份账 (见 propsOf / setProp), 避免两本账各说各话。
type roleState struct {
	Wash         washState        `json:"wash"`
	PropActive   string           `json:"propActive,omitempty"`
	Recorded     []string         `json:"recorded,omitempty"`
	LearnCount   map[string]int64 `json:"learnCount,omitempty"`
	Studied      []string         `json:"studied,omitempty"`
	Improvements []improvement    `json:"improvements,omitempty"`
	Task         *taskState       `json:"task,omitempty"`
}

// loadState 解码 _inheritskin; 坏档按空账处理, 不阻断接口。
func loadState(role *roledata.Role) roleState {
	var st roleState
	if raw := role.String(stateKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	if st.LearnCount == nil {
		st.LearnCount = map[string]int64{}
	}
	return st
}

// saveState 把账写回角色档。
func saveState(role *roledata.Role, st roleState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("inheritskin: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

// refreshWash 按官方 Redis TTL 语义滚动洗点窗口。
//
// 返回是否改动; 首次使用(剩余 0 且没有窗口)视为满次数。
func (st *roleState) refreshWash(now int64, rules WashRules) bool {
	if st.Wash.ExpiresAt > 0 && now >= st.Wash.ExpiresAt {
		st.Wash.Remaining = rules.Count
		st.Wash.ExpiresAt = 0
		return true
	}
	if st.Wash.ExpiresAt <= 0 && st.Wash.Remaining <= 0 {
		st.Wash.Remaining = rules.Count
		return true
	}
	if st.Wash.Remaining > rules.Count {
		st.Wash.Remaining = rules.Count
		return true
	}
	return false
}

// enumerate 例外: 官方每次洗点把冷却窗口再延长 12 小时。
func (st *roleState) washCooltime(now int64) int64 {
	if st.Wash.ExpiresAt <= now {
		return 0
	}
	return st.Wash.ExpiresAt - now
}

// newTaskState 返回 task22 的初始行 (官方 DigongYiji::createTask)。
func newTaskState(taskID string, now time.Time, roleLv int64) *taskState {
	return &taskState{
		TaskID:    taskID,
		State:     taskStateIdle,
		StartTime: now.Unix(),
		Week:      weekKey(now),
		RoleLv:    roleLv,
	}
}

// rollTask 跨周把 task22 刷新回空闲态; 同一周不动。返回是否改动。
//
// 官方 DigongYiji::refreshTask 只清 start/finish/end/state/dcount/extra,
// zcount(累计提交次数) 保留; 这里按官方口径实现。
func (st *roleState) rollTask(now time.Time, rules TaskRules, roleLv int64) bool {
	week := weekKey(now)
	if st.Task == nil {
		st.Task = newTaskState(rules.ID, now, roleLv)
		return true
	}
	if st.Task.Week == week {
		return false
	}
	st.Task.State = taskStateIdle
	st.Task.StartTime = now.Unix()
	st.Task.FinishTime = 0
	st.Task.EndTime = 0
	st.Task.DCount = 0
	st.Task.GujiPoint = 0
	st.Task.Week = week
	return true
}

// weekKey 返回与官方「自然周(周一为界)」一致的周键。
func weekKey(now time.Time) string {
	year, week := now.ISOWeek()
	return fmt.Sprintf("%d-W%02d", year, week)
}

// propsOf 读取 _misc.prop (官方 add_prop 与历练副本掉落写入的道具账)。
func propsOf(role *roledata.Role) map[string]int64 {
	out := map[string]int64{}
	raw, ok := role.Doc[miscKey].(map[string]any)
	if !ok {
		return out
	}
	list, ok := raw["prop"].(map[string]any)
	if !ok {
		return out
	}
	for id, value := range list {
		if count, ok := numberValue(value); ok && count > 0 {
			out[id] = count
		}
	}
	return out
}

// setProp 把一件创作/改良道具的数量写回 _misc.prop, 其它字段原样保留。
//
// 官方 add_prop 属于自创武学域; 本后端由 dailymisc 承接该路由, 账本仍是
// 同一份 _misc.prop, 因此这里只改这一个子键。
func setProp(role *roledata.Role, propID string, count int64) error {
	if strings.TrimSpace(propID) == "" {
		return fmt.Errorf("inheritskin: empty prop id: %w", roledata.ErrInvalidKey)
	}
	raw, ok := role.Doc[miscKey].(map[string]any)
	if !ok || raw == nil {
		raw = map[string]any{}
		role.Doc[miscKey] = raw
	}
	list, ok := raw["prop"].(map[string]any)
	if !ok || list == nil {
		list = map[string]any{}
		raw["prop"] = list
	}
	if count > 0 {
		list[propID] = json.Number(strconv.FormatInt(count, 10))
	} else {
		delete(list, propID)
	}
	return nil
}

// consumeProp 扣一件道具, 返回剩余数量; 不足时返回 official errcode 1。
func consumeProp(role *roledata.Role, propID string) (int64, error) {
	count := propsOf(role)[propID]
	if count <= 0 {
		return 0, fail("使用的道具不存在")
	}
	left := count - 1
	if err := setProp(role, propID, left); err != nil {
		return 0, err
	}
	return left, nil
}

// numberValue 把角色档里的数字(json.Number/float64/字符串)转成 int64。
func numberValue(value any) (int64, bool) {
	switch v := value.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, true
		}
		if f, err := v.Float64(); err == nil {
			return floatValue(f)
		}
		return 0, false
	case float64:
		return floatValue(v)
	case float32:
		return floatValue(float64(v))
	case int:
		return int64(v), true
	case int64:
		return v, true
	case int32:
		return int64(v), true
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return 0, false
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, true
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return floatValue(f)
		}
		return 0, false
	default:
		return 0, false
	}
}

func floatValue(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f < math.MinInt64 || f > math.MaxInt64 {
		return 0, false
	}
	return int64(f), true
}

// intOf 读取一个数值, 缺失/非法时为 0。
func intOf(value any) int64 {
	n, _ := numberValue(value)
	return n
}

// boolOf 读取一个布尔值; 数字/字符串也接受。
func boolOf(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return false, false
		}
		return n != 0, true
	case float64:
		return v != 0, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "1", "y", "yes":
			return true, true
		case "false", "0", "n", "no", "":
			return false, true
		default:
			return false, false
		}
	default:
		return false, false
	}
}

// objectOf 把一个角色档字段当对象读。
func objectOf(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return object
}

// stringOf 读取一个字符串字段。
func stringOf(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		return ""
	}
}
