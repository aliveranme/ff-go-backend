package dailymisc

import (
	"encoding/json"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey 是本模块独占的角色档字段, 等价于 Python 的
// work/misc_daily_state.json, 但按角色隔离。
const stateKey = "_dailyMiscState"

// guideState 是分级引导 (江湖笔录) 的任务点账。
//
// 官方 GuidanceTask 用 tbl_guidance_record 按 task_id 去重: 同一 task_id
// 只加一次分, 重复上报只更新时间。这里用 added 复刻同一语义。
type guideState struct {
	Point int64            `json:"point"`
	Added map[string]int64 `json:"added"`
}

// dailyState 是每日点/每日奖励账。
type dailyState struct {
	Point  int64            `json:"point"`
	Got    map[string]int64 `json:"got"`
	Rolled int64            `json:"rolled"`
	Day    string           `json:"day"`
}

// loginState 是每日登录奖励账。
type loginState struct {
	Last string           `json:"last"`
	Got  int64            `json:"got"`
	Days map[string]int64 `json:"days"`
}

// rewardState 是 get_reward/{event_type} 的每日次数账。
type rewardState struct {
	Uses map[string]int64 `json:"uses"`
}

// examClaim 记录一次科举奖励领取。官方按周发榜, 这里用 ISO 周作为周期。
type examClaim struct {
	Scheme  string `json:"scheme"`
	Claimed bool   `json:"claimed"`
	Period  string `json:"period"`
	At      int64  `json:"at"`
}

// boatState 是龙舟 (端午) 上传账。Days 记录参赛日期, 官方限制 7 天;
// TodayPoint 记录当天最高分, 与官方 updateBoardPoint 的增量逻辑一致。
type boatState struct {
	Score      map[string]int64 `json:"score"`
	Days       []string         `json:"days"`
	Today      string           `json:"today"`
	TodayPoint int64            `json:"today_point"`
	Times      int64            `json:"times"`
	Got        map[string]int64 `json:"got"`
}

type servantState struct {
	Status int64  `json:"status"`
	RwID   string `json:"rw_id"`
	Time   int64  `json:"time"`
	At     int64  `json:"at"`
}

type rollbackState struct {
	State string `json:"state"`
	At    int64  `json:"at"`
}

type transferState struct {
	New  string `json:"new"`
	Sign int64  `json:"sign"`
}

type unlockRecord struct {
	JID         any   `json:"jid"`
	ExpiredTime int64 `json:"expired_time"`
	Values      int64 `json:"values"`
}

type incidentState struct {
	EventType   string `json:"event_type"`
	Param       any    `json:"param"`
	HasUserAttr bool   `json:"has_user_attr"`
	At          int64  `json:"at"`
}

type roommateState struct {
	RoommateID string `json:"roommate_id"`
	RoomID     string `json:"room_id"`
	At         int64  `json:"at"`
}

type challengeLeaveState struct {
	Type int64 `json:"type"`
	At   int64 `json:"at"`
}

// signEntry 是一次成功签到 (官方 tbl_sign_data 一行)。
type signEntry struct {
	Season int64  `json:"season"`
	Date   string `json:"date"`
	Type   int64  `json:"type"`
	Item   string `json:"item"`
	Trans  string `json:"trans,omitempty"`
	At     int64  `json:"at,omitempty"`
}

// signExtraPrize 是一条累计签到奖励 (官方 tbl_sign_extra_prize 一行)。
type signExtraPrize struct {
	PrizeID  int64  `json:"prize_id"`
	IsGet    bool   `json:"is_get"`
	Trans    string `json:"trans,omitempty"`
	TryCount int64  `json:"try_count,omitempty"`
	At       int64  `json:"at,omitempty"`
}

// signClaim 是 get_sign_prize 的 trans_id 幂等记录。
type signClaim struct {
	Season  int64  `json:"season"`
	Date    string `json:"date"`
	Item    string `json:"item"`
	Payload string `json:"payload,omitempty"`
	At      int64  `json:"at,omitempty"`
}

// signState 是签到域的完整账 (官方 tbl_sign / tbl_sign_data /
// tbl_sign_extra_prize 三张表合并进 _dailyMiscState)。
type signState struct {
	Signed map[string]signEntry `json:"signed"`
	Extra  []signExtraPrize     `json:"extra"`
	Claims map[string]signClaim `json:"claims"`
}

type state struct {
	Day               string                   `json:"day"`
	Guide             guideState               `json:"guide"`
	Daily             dailyState               `json:"daily"`
	Login             loginState               `json:"login"`
	Reward            rewardState              `json:"reward"`
	Hongbao           map[string]int64         `json:"hongbao"`
	Exam              map[string]examClaim     `json:"exam"`
	Boat              boatState                `json:"boat"`
	Servant           map[string]servantState  `json:"servant"`
	Auction           map[string]int64         `json:"auction"`
	Respect           map[string]int64         `json:"respect"`
	Rollback          map[string]rollbackState `json:"rollback"`
	SignCheck         map[string]int64         `json:"sign_check"`
	Transfer          map[string]transferState `json:"transfer"`
	Qixi              map[string]int64         `json:"qixi"`
	Anniversary       map[string]int64         `json:"anniversary"`
	Xianshi           map[string]int64         `json:"xianshi"`
	HomeBW            map[string]int64         `json:"homebw"`
	MoneyCeiling      int64                    `json:"money_ceiling"`
	Prop              map[string]int64         `json:"prop"`
	Title             map[string]int64         `json:"title"`
	Unlock            map[string]unlockRecord  `json:"unlock"`
	Event             []string                 `json:"event"`
	Incident          []incidentState          `json:"incident"`
	Multi             map[string]int64         `json:"multi"`
	MultiLastAnswers  int64                    `json:"multi_last_answers"`
	Roommate          []roommateState          `json:"roommate"`
	Challenge         []challengeLeaveState    `json:"challenge_leave"`
	MenpaiScore       map[string]int64         `json:"menpai_score"`
	Sign              signState                `json:"sign"`
	DailyOrderCreated bool                     `json:"daily_order_created"`
}

// loadState 从角色档读取状态; 缺失字段一律初始化, 调用方可直接写 map。
func loadState(role *roledata.Role) state {
	var st state
	if raw := role.String(stateKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	initState(&st)
	return st
}

func initState(st *state) {
	if st.Guide.Added == nil {
		st.Guide.Added = map[string]int64{}
	}
	if st.Daily.Got == nil {
		st.Daily.Got = map[string]int64{}
	}
	if st.Login.Days == nil {
		st.Login.Days = map[string]int64{}
	}
	if st.Reward.Uses == nil {
		st.Reward.Uses = map[string]int64{}
	}
	if st.Hongbao == nil {
		st.Hongbao = map[string]int64{}
	}
	if st.Exam == nil {
		st.Exam = map[string]examClaim{}
	}
	if st.Boat.Score == nil {
		st.Boat.Score = map[string]int64{}
	}
	if st.Boat.Got == nil {
		st.Boat.Got = map[string]int64{}
	}
	if st.Servant == nil {
		st.Servant = map[string]servantState{}
	}
	if st.Auction == nil {
		st.Auction = map[string]int64{}
	}
	if st.Respect == nil {
		st.Respect = map[string]int64{}
	}
	if st.Rollback == nil {
		st.Rollback = map[string]rollbackState{}
	}
	if st.SignCheck == nil {
		st.SignCheck = map[string]int64{}
	}
	if st.Transfer == nil {
		st.Transfer = map[string]transferState{}
	}
	if st.Qixi == nil {
		st.Qixi = map[string]int64{}
	}
	if st.Anniversary == nil {
		st.Anniversary = map[string]int64{}
	}
	if st.Xianshi == nil {
		st.Xianshi = map[string]int64{}
	}
	if st.HomeBW == nil {
		st.HomeBW = map[string]int64{}
	}
	if st.Prop == nil {
		st.Prop = map[string]int64{}
	}
	if st.Title == nil {
		st.Title = map[string]int64{}
	}
	if st.Unlock == nil {
		st.Unlock = map[string]unlockRecord{}
	}
	if st.Multi == nil {
		st.Multi = map[string]int64{}
	}
	if st.MenpaiScore == nil {
		st.MenpaiScore = map[string]int64{}
	}
	if st.Sign.Signed == nil {
		st.Sign.Signed = map[string]signEntry{}
	}
	if st.Sign.Claims == nil {
		st.Sign.Claims = map[string]signClaim{}
	}
}

func saveState(role *roledata.Role, st state) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	role.SetString(stateKey, string(raw))
	return nil
}

// rollover 按本地日期跨天重置每日账。每日奖励的领取状态属于"当天",
// 与官方 tbl_daily_reward 的 expired_time 语义一致; 累计点/引导点不重置。
func (st *state) rollover(today string) {
	if st.Day == today {
		return
	}
	st.Day = today
	st.Daily.Day = today
	st.Daily.Got = map[string]int64{}
	st.Boat.Today = ""
	st.Boat.TodayPoint = 0
}
