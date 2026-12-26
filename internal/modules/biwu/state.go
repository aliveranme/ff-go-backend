package biwu

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/fight/feed"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	stateKey     = feed.BiwuStateKey
	stateVersion = int64(1)
)

// watchState 是观战记录。官方 tbl_fight_record (fight_type=1) 的等价物:
// state 0 正在观战 / 1 不在观战, last_time 累计观战秒数 (每天上限 8 小时)。
type watchState struct {
	FID     int64 `json:"fid"`
	Start   int64 `json:"start"`
	Expired int64 `json:"expired"`
	Active  bool  `json:"active"`
	Seconds int64 `json:"seconds"`
}

type watchedOpponent struct {
	AccountID string `json:"account_id"`
	UserID    int64  `json:"user_id"`
}

// rewardState 是本周论剑奖励的领取状态。
type rewardState struct {
	IsGet     bool             `json:"is_get"`
	GetTime   int64            `json:"get_time"`
	TransID   string           `json:"trans_id,omitempty"`
	Week      string           `json:"week,omitempty"`
	Renqi     int64            `json:"renqi,omitempty"`
	Money     int64            `json:"money,omitempty"`
	Yuanbao   int64            `json:"yuanbao,omitempty"`
	Danyao    map[string]int64 `json:"danyao,omitempty"`
	RewardLog []string         `json:"reward_log,omitempty"`
}

// reportRecord 用于汇报结果的短期幂等回放。
type reportRecord struct {
	Sig  string         `json:"sig"`
	At   int64          `json:"at"`
	Data map[string]any `json:"data"`
}

// state 是 _biwu 的完整结构。
type state struct {
	Version int64  `json:"version"`
	Day     string `json:"day"`
	Week    string `json:"week"`

	TimesUsed    int64 `json:"times_used"`
	JoinSeq      int64 `json:"join_seq"`
	FID          int64 `json:"fid"`
	OnStage      bool  `json:"on_stage"`
	FightID      int64 `json:"fight_id"`
	FightRound   int64 `json:"fight_round"`
	CurrentCnt   int64 `json:"current_cnt"`
	WinTimes     int64 `json:"win_times"`
	ChallengeCnt int64 `json:"challenge_cnt"`

	WeekRenqi     int64 `json:"week_renqi"`
	HistoryRenqi  int64 `json:"history_renqi"`
	LastWeekRenqi int64 `json:"last_week_renqi"`
	LastWeekSort  int64 `json:"last_week_sort"`
	LastSort      int64 `json:"last_sort"`
	TodayMaxPoint int64 `json:"today_max_point"`
	StageRenqi    int64 `json:"stage_renqi"`
	WinPoints     int64 `json:"win_points"`
	LosePoints    int64 `json:"lose_points"`
	CurWinPoints  int64 `json:"cur_win_points"`
	CurLosePoints int64 `json:"cur_lose_points"`

	Watch watchState `json:"watch"`

	CardID          int64            `json:"card_id"`
	CardUsed        int64            `json:"card_used"`
	CardPass        int64            `json:"card_pass"`
	JumpPending     bool             `json:"jump_pending"`
	LastOpponent    string           `json:"last_opponent,omitempty"`
	LocalOpponent   map[string]any   `json:"local_opponent,omitempty"`
	WatchedOpponent *watchedOpponent `json:"watched_opponent,omitempty"`

	Reward rewardState `json:"reward"`

	Records    map[string]int64 `json:"records"`
	LastReport *reportRecord    `json:"last_report,omitempty"`
}

func defaultState() state {
	return state{
		CurWinPoints:  30,
		CurLosePoints: 10,
		Records:       map[string]int64{},
	}
}

// loadState 读取角色档里的论剑状态; 损坏时报错而不是静默清零。
func loadState(role *roledata.Role) (state, error) {
	raw := role.String(stateKey)
	if strings.TrimSpace(raw) == "" {
		return defaultState(), nil
	}
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.UseNumber()
	var st state
	if err := decoder.Decode(&st); err != nil {
		return state{}, fmt.Errorf("biwu: decoding role state: %w", ErrCorruptState)
	}
	if st.Version > stateVersion {
		return state{}, fmt.Errorf("biwu: unsupported state version %d: %w", st.Version, ErrCorruptState)
	}
	st.normalize()
	return st, nil
}

func saveState(role *roledata.Role, st state) error {
	st.Version = stateVersion
	st.normalize()
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("biwu: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) normalize() {
	if st.TimesUsed < 0 {
		st.TimesUsed = 0
	}
	if st.JoinSeq < 0 {
		st.JoinSeq = 0
	}
	if st.CurrentCnt < 0 {
		st.CurrentCnt = 0
	}
	if st.FightRound < 0 {
		st.FightRound = 0
	}
	if st.ChallengeCnt < 0 {
		st.ChallengeCnt = 0
	}
	if st.WeekRenqi < 0 {
		st.WeekRenqi = 0
	}
	if st.HistoryRenqi < 0 {
		st.HistoryRenqi = 0
	}
	if st.TodayMaxPoint < 0 {
		st.TodayMaxPoint = 0
	}
	if st.CurWinPoints <= 0 {
		st.CurWinPoints = 30
	}
	if st.CurLosePoints <= 0 {
		st.CurLosePoints = 10
	}
	if st.Watch.Seconds < 0 {
		st.Watch.Seconds = 0
	}
	if st.Reward.Danyao == nil {
		st.Reward.Danyao = map[string]int64{}
	}
	if st.Records == nil {
		st.Records = map[string]int64{}
	}
	st.trimRecords()
}

func (st *state) trimRecords() {
	for key, count := range st.Records {
		if len(key) > maxRecordKeyChars {
			delete(st.Records, key)
			continue
		}
		if count < 0 {
			st.Records[key] = 0
		}
	}
	for len(st.Records) > maxRecordKeys {
		var oldest string
		for key := range st.Records {
			if oldest == "" || key < oldest {
				oldest = key
			}
		}
		delete(st.Records, oldest)
	}
}

// roll 跨天/跨周结算, 对应官方 Sword::updateFightPoint 与客户端
// clearFightRenQiInWednesday 的服务端部分。
func (st *state) roll(now time.Time) {
	st.rollAt(now, 0)
}

// rollAt 与 roll 相同，但周切换时使用调用方算出的“最终榜单名次”
// finalRank（0 表示未知，例如只读本地参与者时的临时滚动）。
//
// 周奖励用的 last_week_sort 必须按上一周最终榜单固化：不能用平时缓存的
// last_sort，更不能在缺失时默认 1（否则未开榜/没算过榜的高人气角色会
// 按第 1 名领奖，审计 G7-319）。
func (st *state) rollAt(now time.Time, finalRank int64) {
	day := gameDay(now)
	if st.Day != day {
		st.Day = day
		st.TimesUsed = 0
		st.TodayMaxPoint = 0
		st.StageRenqi = 0
		st.CurrentCnt = 0
		st.WinTimes = 0
		st.OnStage = false
		st.FID = 0
		st.FightID = 0
		st.FightRound = 0
		st.ChallengeCnt = 0
		st.Watch = watchState{}
		st.JumpPending = false
		st.CardPass = 0
		st.LastOpponent = ""
		st.LocalOpponent = nil
		st.WatchedOpponent = nil
	}
	week := gameWeek(now)
	if st.Week != week {
		// 兼容旧版周三 00:00 周键：部署前在周三 00:00-04:59 已按旧口径滚到
		// 本周的存档 (st.Week == legacyGameWeek(now)) 保留其上周快照，不二次
		// 滚动；到 05:00 新周键追上 st.Week 后自然一致。
		if legacy := legacyGameWeek(now); legacy != week && st.Week == legacy {
			return
		}
		if st.Week != "" {
			st.LastWeekRenqi = st.WeekRenqi
			if finalRank > 0 {
				st.LastWeekSort = finalRank
			} else if st.LastSort > 0 {
				st.LastWeekSort = st.LastSort
			} else {
				st.LastWeekSort = 0
			}
		}
		st.Week = week
		st.WeekRenqi = 0
		st.LastSort = 0
		st.Reward = rewardState{Danyao: map[string]int64{}}
	}
}

// gameDay 是 05:00 分界的游戏日, 与仓库内其它日常模块一致。
func gameDay(now time.Time) string {
	return now.Add(-5 * time.Hour).Format("20060102")
}

// legacyGameWeek 是修复前（周三 00:00 起周）的周键，仅用于兼容旧存档。
func legacyGameWeek(now time.Time) string {
	local := now.In(time.Local)
	offset := (int(local.Weekday()) - int(time.Wednesday) + 7) % 7
	return local.AddDate(0, 0, -offset).Format("20060102")
}

// gameWeek 返回以周三 05:00 (统一 05:00 游戏日 + 官方周三清周人气)
// 为一周起点的周键。客户端 clearFightRenQiInWednesday 在周三清周数据，
// 与服务端日界 05:00 对齐后，周三 00:00-04:59 仍属于上一周。
func gameWeek(now time.Time) string {
	shifted := now.In(time.Local).Add(-5 * time.Hour)
	offset := (int(shifted.Weekday()) - int(time.Wednesday) + 7) % 7
	start := shifted.AddDate(0, 0, -offset)
	return start.Format("20060102")
}

func cloneMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	raw, err := json.Marshal(source)
	if err != nil {
		return map[string]any{}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out map[string]any
	if err := decoder.Decode(&out); err != nil {
		return map[string]any{}
	}
	return out
}
