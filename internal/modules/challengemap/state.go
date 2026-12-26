package challengemap

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// stateKey 是本模块在角色档里的字段名。官方用 Redis hash
	// challenge_map:dungeon_info + tbl_incident_log; 本服按角色落在存档内,
	// 与 roledata.Update 同一次写入, 不需要独立表或恢复文件。
	stateKey = "_challengemap"

	// anecdoteKey 与 gm 模块共用: {"number":N,"max_number":M,"day":"YYYYMMDD"}。
	// 官方 Currency\OldCurrency\Anecdote 是 userid 绑定的角色货币。
	anecdoteKey = "_anecdote"

	// AnecdoteMax 与官方/fz_api challenge_map.ANECDOTES_MAX 一致。
	AnecdoteMax int64 = 90

	// stateVersion 是 _challengemap 的结构版本; 更高版本拒绝读写。
	stateVersion int64 = 1

	// anecdoteResetHour 是每日轶闻补满的游戏日切点 (05:00)。
	anecdoteResetHour = 5
)

// attempt 是一次已扣费、尚未结算的入场凭据。
type attempt struct {
	MapID   string `json:"map_id,omitempty"`
	Strain  int64  `json:"strain,omitempty"`
	Charged bool   `json:"charged,omitempty"`
}

// pendingAward 是 finish 之后等待 award 的一次结算凭据。
type pendingAward struct {
	MapID      string `json:"map_id,omitempty"`
	FinishType int64  `json:"finish_type,omitempty"`
	AwardID    string `json:"award_id,omitempty"`
}

// dailyCounter 是活动副本的当日完成次数。
type dailyCounter struct {
	Day   string `json:"day,omitempty"`
	Count int64  `json:"count,omitempty"`
}

// state 是 _challengemap 的完整结构。
type state struct {
	Version    int64                       `json:"version"`
	CurrentMap string                      `json:"current_map,omitempty"`
	Attempt    attempt                     `json:"attempt"`
	Entered    map[string]int64            `json:"entered,omitempty"`
	Consumed   map[string]map[string]int64 `json:"consumed,omitempty"`
	Finished   map[string]int64            `json:"finished,omitempty"`
	Awarded    map[string]int64            `json:"awarded,omitempty"`
	Pending    pendingAward                `json:"pending_award"`
	Daily      map[string]dailyCounter     `json:"daily,omitempty"`
	Total      map[string]int64            `json:"total,omitempty"`
}

func newState() *state {
	return &state{
		Version:  stateVersion,
		Entered:  map[string]int64{},
		Consumed: map[string]map[string]int64{},
		Finished: map[string]int64{},
		Awarded:  map[string]int64{},
		Daily:    map[string]dailyCounter{},
		Total:    map[string]int64{},
	}
}

// loadState 读取角色档里的副本状态; 损坏时报错而不是静默清零
// (清零会重新放开已经用掉的通关/领奖凭据)。
func loadState(role *roledata.Role) (*state, error) {
	raw := strings.TrimSpace(role.String(stateKey))
	if raw == "" {
		return newState(), nil
	}
	var st state
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return nil, fmt.Errorf("challengemap: decoding role state: %w", ErrCorruptState)
	}
	if st.Version > stateVersion {
		return nil, fmt.Errorf("challengemap: unsupported state version %d: %w", st.Version, ErrCorruptState)
	}
	st.Version = stateVersion
	st.normalize()
	return &st, nil
}

// saveState 把状态写回角色档; 落盘由 roledata.Update 统一负责。
func saveState(role *roledata.Role, st *state) error {
	st.Version = stateVersion
	st.normalize()
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("challengemap: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

// ClearActiveState clears the in-progress dungeon, charge attempt and pending
// award after an abandoning leave. Other progress (finished/awarded counters)
// is retained; corrupt state is returned instead of silently reset.
func ClearActiveState(role *roledata.Role) error {
	st, err := loadState(role)
	if err != nil {
		return err
	}
	if st.CurrentMap == "" && st.Attempt.MapID == "" && st.Pending.MapID == "" {
		return nil
	}
	st.CurrentMap = ""
	st.Attempt = attempt{}
	st.Pending = pendingAward{}
	return saveState(role, st)
}

func (st *state) normalize() {
	if st.Entered == nil {
		st.Entered = map[string]int64{}
	}
	if st.Consumed == nil {
		st.Consumed = map[string]map[string]int64{}
	}
	if st.Finished == nil {
		st.Finished = map[string]int64{}
	}
	if st.Awarded == nil {
		st.Awarded = map[string]int64{}
	}
	if st.Daily == nil {
		st.Daily = map[string]dailyCounter{}
	}
	if st.Total == nil {
		st.Total = map[string]int64{}
	}
	for id, count := range st.Entered {
		if count < 0 {
			st.Entered[id] = 0
		}
	}
	for id, count := range st.Finished {
		if count < 0 {
			st.Finished[id] = 0
		}
	}
	for id, count := range st.Awarded {
		if count < 0 {
			st.Awarded[id] = 0
		}
	}
	for id, count := range st.Total {
		if count < 0 {
			st.Total[id] = 0
		}
	}
}

// cleared 表示该副本已正常通关并结算过奖励。
func (st *state) cleared(mapID string) bool {
	return st.Finished[mapID] > 0
}

// dailyCount 返回当天活动副本完成次数; 跨日自动归零。
func (st *state) dailyCount(mapID string, now time.Time) int64 {
	counter, ok := st.Daily[mapID]
	if !ok || counter.Day != calendarDay(now) {
		return 0
	}
	return counter.Count
}

// bumpFinishTimes 增加活动副本的当日/累计完成次数 (官方 addFinishTimes)。
func (st *state) bumpFinishTimes(mapID string, now time.Time) {
	day := calendarDay(now)
	counter := st.Daily[mapID]
	if counter.Day != day {
		counter = dailyCounter{Day: day}
	}
	counter.Count++
	st.Daily[mapID] = counter
	st.Total[mapID]++
}

func calendarDay(now time.Time) string { return now.Format("20060102") }

// anecdote 是 _anecdote 的解析结果。
type anecdote struct {
	Number int64
	Max    int64
	Day    string
}

// gameDay 是轶闻补满的游戏日 (05:00 切日, 与 fz_api challenge_map 一致)。
func gameDay(now time.Time) string {
	return now.Add(-anecdoteResetHour * time.Hour).Format("20060102")
}

// loadAnecdote 读取轶闻值。缺字段/跨日时补满; 上限只升不降。
// 旧账 max_number<90（历史上限 5）迁移到 90 时，余额也按新上限补满一次，
// 否则玩家仍被旧上限压着进不了 15/30/... 的副本。
func loadAnecdote(role *roledata.Role, now time.Time) anecdote {
	value := anecdote{Max: AnecdoteMax, Day: gameDay(now)}
	migratedCap := false
	if fields, ok := role.Doc[anecdoteKey].(map[string]any); ok && fields != nil {
		value.Number = docInt(fields["number"])
		storedMax := docInt(fields["max_number"])
		if storedMax > value.Max {
			value.Max = storedMax
		} else if storedMax > 0 && storedMax < AnecdoteMax {
			migratedCap = true
		}
		if day, ok := fields["day"].(string); ok {
			value.Day = day
		}
	}
	if value.Number < 0 {
		value.Number = 0
	}
	if value.Number > value.Max {
		value.Number = value.Max
	}
	if migratedCap {
		value.Number = value.Max
	}
	if value.Day != gameDay(now) {
		value.Day = gameDay(now)
		value.Number = value.Max
	}
	return value
}

// saveAnecdote 写回 _anecdote, 保持 gm revertAnecdote 认的 number/max_number 形状。
func saveAnecdote(role *roledata.Role, value anecdote) {
	if value.Max < AnecdoteMax {
		value.Max = AnecdoteMax
	}
	role.Doc[anecdoteKey] = map[string]any{
		"number":     value.Number,
		"max_number": value.Max,
		"day":        value.Day,
	}
}

// docInt 把角色档里可能出现的数字类型归一成 int64。
func docInt(value any) int64 {
	switch typed := value.(type) {
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		return int64(typed)
	case json.Number:
		parsed, _ := typed.Int64()
		return parsed
	default:
		return 0
	}
}
