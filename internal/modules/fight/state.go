package fight

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	stateKey     = "_fight"
	stateVersion = int64(1)
)

// opponent keeps a public snapshot for a local role and generation fields for an AI opponent.
type opponent struct {
	FID      int64          `json:"fid,omitempty"`
	UserID   int64          `json:"userid"`
	Name     string         `json:"name"`
	Sex      string         `json:"sex"`
	Looks    int64          `json:"looks"`
	Lv       int64          `json:"lv"`
	Family   string         `json:"family"`
	Menpai   string         `json:"menpai"`
	At       int64          `json:"at,omitempty"`
	Snapshot map[string]any `json:"snapshot,omitempty"`
}

// pendingFight 等价于官方 fzjh:fight:<userid> 缓存, 用于重复
// POST /api/v5/fight 时原样回放同一场战斗。
type pendingFight struct {
	ID        int64    `json:"id"`
	FID       int64    `json:"fid"`
	Round     int64    `json:"round"`
	Kind      int64    `json:"kind"`
	WinPoints int64    `json:"win_points"`
	Opponent  opponent `json:"opponent"`
}

// reportRecord 用于汇报结果的幂等回放 (官方缓存到当日 23:59:59)。
type reportRecord struct {
	Sig  string         `json:"sig"`
	At   int64          `json:"at"`
	Data map[string]any `json:"data"`
}

// state 是角色档 "_fight" 的完整结构。
type state struct {
	Version int64  `json:"version"`
	Day     string `json:"day"`
	Week    string `json:"week"`

	JoinSeq      int64 `json:"join_seq"`
	BattleSeq    int64 `json:"battle_seq"`
	FID          int64 `json:"fid"`
	OnStage      bool  `json:"on_stage"`
	Canceled     bool  `json:"canceled"`
	StageTimes   int64 `json:"stage_times"`
	PassCount    int64 `json:"pass_count"`
	CurrentCnt   int64 `json:"current_cnt"`
	FightID      int64 `json:"fight_id"`
	FightRound   int64 `json:"fight_round"`
	ChallengeCnt int64 `json:"challenge_cnt"`

	WeekRenqi    int64 `json:"week_renqi"`
	HistoryRenqi int64 `json:"history_renqi"`
	StageRenqi   int64 `json:"stage_renqi"`
	WinPoints    int64 `json:"win_points"`
	LosePoints   int64 `json:"lose_points"`

	JumpPending bool  `json:"jump_pending"`
	CardPass    int64 `json:"card_pass"`
	CardID      int64 `json:"card_id"`

	LastOpponent *opponent     `json:"last_opponent,omitempty"`
	Pending      *pendingFight `json:"pending,omitempty"`
	LastReport   *reportRecord `json:"last_report,omitempty"`
}

func defaultState() state { return state{} }

// loadState 读取角色档里的比武状态; 损坏时报错而不是静默清零。
func loadState(role *roledata.Role) (state, error) {
	raw := role.String(stateKey)
	if strings.TrimSpace(raw) == "" {
		return defaultState(), nil
	}
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.UseNumber()
	var st state
	if err := decoder.Decode(&st); err != nil {
		return state{}, fmt.Errorf("fight: decoding role state: %w", ErrCorruptState)
	}
	if st.Version > stateVersion {
		return state{}, fmt.Errorf("fight: unsupported state version %d: %w", st.Version, ErrCorruptState)
	}
	st.normalize()
	return st, nil
}

func saveState(role *roledata.Role, st state) error {
	st.Version = stateVersion
	st.normalize()
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("fight: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) normalize() {
	if st.JoinSeq < 0 {
		st.JoinSeq = 0
	}
	if st.BattleSeq < 0 {
		st.BattleSeq = 0
	}
	if st.StageTimes < 0 {
		st.StageTimes = 0
	}
	if st.PassCount < 0 {
		st.PassCount = 0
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
	if st.CardPass < 0 {
		st.CardPass = 0
	}
}

// roll 跨天/跨周结算。官方按 create_time BETWEEN 当日 00:00:00 与
// 23:59:59 统计每日上台次数, 周三 00:00 起换新一周人气榜
// (与客户端 clearFightRenQiInWednesday 一致)。
func (st *state) roll(now time.Time) {
	day := gameDay(now)
	if st.Day != day {
		st.Day = day
		st.StageTimes = 0
		st.JoinSeq = 0
		st.FID = 0
		st.OnStage = false
		st.Canceled = false
		st.PassCount = 0
		st.CurrentCnt = 0
		st.FightID = 0
		st.FightRound = 0
		st.ChallengeCnt = 0
		st.StageRenqi = 0
		st.WinPoints = 0
		st.LosePoints = 0
		st.JumpPending = false
		st.CardPass = 0
		st.CardID = 0
		st.LastOpponent = nil
		st.Pending = nil
		st.LastReport = nil
	}
	week := gameWeek(now)
	if st.Week != week {
		st.Week = week
		st.WeekRenqi = 0
		st.LastReport = nil
	}
}

// gameDay 是 05:00 分界的游戏日, 与仓库内其它日常模块一致。
func gameDay(now time.Time) string {
	return now.Add(-5 * time.Hour).Format("20060102")
}

// gameWeek 返回以周三 00:00 为一周起点的周键。
func gameWeek(now time.Time) string {
	offset := (int(now.Weekday()) - int(time.Wednesday) + 7) % 7
	start := now.AddDate(0, 0, -offset)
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
