package zhenpinge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey 是本模块在角色档里的字段名。客户端不读写它; 服务端权威账
// (抽奖保底计数/兑换库存/幂等回执) 与物品/货币在同一次 roledata.Update
// 内落盘, 因此不需要独立表或 pending 恢复文件。
const stateKey = "_zhenpinge"

// stateVersion 是 _zhenpinge 的结构版本。读到更高版本直接报错, 不能把
// 未知状态清零 (清零会重新放开已经用掉的兑换库存)。
const stateVersion int64 = 1

// requestRecord 是一次显式幂等请求的回执。
type requestRecord struct {
	Fingerprint string         `json:"fingerprint"`
	Data        map[string]any `json:"data"`
	Note        string         `json:"note,omitempty"`
}

// activityState 按 activityId 隔离的进度。
type activityState struct {
	LotteryTimes   int64                    `json:"lottery_times"`
	ExchangeCounts map[string]int64         `json:"exchange_counts"`
	Requests       map[string]requestRecord `json:"requests"`
	RequestOrder   []string                 `json:"request_order,omitempty"`
}

// state 是 _zhenpinge 的完整结构。
type state struct {
	Version    int64                     `json:"version"`
	Activities map[string]*activityState `json:"activities"`
}

// loadState 读取角色档里的珍品阁状态; 损坏时报错而不是静默清零。
func loadState(role *roledata.Role) (*state, error) {
	raw := role.String(stateKey)
	if strings.TrimSpace(raw) == "" {
		return &state{Version: stateVersion, Activities: map[string]*activityState{}}, nil
	}
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.UseNumber()
	var st state
	if err := decoder.Decode(&st); err != nil {
		return nil, fmt.Errorf("zhenpinge: decoding role state: %w", ErrCorruptState)
	}
	if st.Version > stateVersion {
		return nil, fmt.Errorf("zhenpinge: unsupported state version %d: %w", st.Version, ErrCorruptState)
	}
	st.Version = stateVersion
	st.normalize()
	return &st, nil
}

// saveState 把状态写回角色档; roledata.Update 负责持久化。
func saveState(role *roledata.Role, st *state) error {
	st.Version = stateVersion
	st.normalize()
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("zhenpinge: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) normalize() {
	if st.Activities == nil {
		st.Activities = map[string]*activityState{}
	}
	for _, activity := range st.Activities {
		if activity == nil {
			continue
		}
		activity.normalize()
	}
}

func (a *activityState) normalize() {
	if a.LotteryTimes < 0 {
		a.LotteryTimes = 0
	}
	if a.ExchangeCounts == nil {
		a.ExchangeCounts = map[string]int64{}
	}
	for key, count := range a.ExchangeCounts {
		if count < 0 {
			a.ExchangeCounts[key] = 0
		}
	}
	if a.Requests == nil {
		a.Requests = map[string]requestRecord{}
	}
	a.trimRequests()
}

// trimRequests 让 RequestOrder 与 Requests 保持一致, 并把回执压到上限。
// 旧状态可能只有 requests 没有 order; 这里补顺序而不是让后续淘汰越界。
func (a *activityState) trimRequests() {
	seen := make(map[string]struct{}, len(a.Requests))
	order := make([]string, 0, len(a.Requests))
	for _, key := range a.RequestOrder {
		if _, ok := a.Requests[key]; !ok {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		order = append(order, key)
	}
	for key := range a.Requests {
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		order = append(order, key)
	}
	a.RequestOrder = order
	for len(a.Requests) > maxDoneRequests && len(a.RequestOrder) > 0 {
		oldest := a.RequestOrder[0]
		a.RequestOrder = a.RequestOrder[1:]
		delete(a.Requests, oldest)
	}
}

// activity 取出 (必要时创建) 某期账本。
func (st *state) activity(activityID string) *activityState {
	if st.Activities == nil {
		st.Activities = map[string]*activityState{}
	}
	activity := st.Activities[activityID]
	if activity == nil {
		activity = &activityState{}
		st.Activities[activityID] = activity
	}
	activity.normalize()
	return activity
}

// lookup 是只读路径: 没有账本时返回零值, 不创建。
func (st *state) lookup(activityID string) *activityState {
	activity := st.Activities[activityID]
	if activity != nil {
		activity.normalize()
	}
	return activity
}

func (a *activityState) lotteryTimes() int64 {
	if a == nil {
		return 0
	}
	return a.LotteryTimes
}

func (a *activityState) exchangeCount(id int64) int64 {
	if a == nil {
		return 0
	}
	return a.ExchangeCounts[exchangeKey(id)]
}

// remember 保存显式幂等回执; 超过上限时按插入顺序淘汰最旧的一条。
func (a *activityState) remember(key string, record requestRecord) {
	if key == "" {
		return
	}
	if a.Requests == nil {
		a.Requests = map[string]requestRecord{}
	}
	if _, exists := a.Requests[key]; !exists {
		a.RequestOrder = append(a.RequestOrder, key)
	}
	a.Requests[key] = record
	a.trimRequests()
}
