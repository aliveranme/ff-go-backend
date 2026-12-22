package activity

import (
	"encoding/json"
	"fmt"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey 是活动域状态在角色档里的字段名（JSON 字符串）。
//
// 与 _shop/_fist 同一取舍: 状态放角色档, 与物品/货币同一次 roledata.Update 落盘。
// 客户端上传存档会整体替换该字段; 服务端权威账以最后一次上传为准。
const stateKey = "_activity"

const defaultFistDayCost int64 = 200

// state 是活动域全部面板状态。
type state struct {
	Version  int64         `json:"version"`
	Duobao   duobaoState   `json:"duobao"`
	Mingwu   mingwuState   `json:"mingwu"`
	Mingren  mingwuState   `json:"mingren"`
	Sutra    sutraState    `json:"sutra"`
	Treasury treasuryState `json:"treasury"`
	Training trainingState `json:"training"`
	Danqing  danqingState  `json:"danqing"`
	Daily    dailyState    `json:"daily"`
	Toast    toastState    `json:"toast"`
	Nian     nianState     `json:"nian"`
	Sachet   sachetState   `json:"sachet"`
	Cuilian  cuilianState  `json:"cuilian"`
	Fist     fistShopState `json:"fist"`
	Luck     luckState     `json:"luckbox"`
	Spend    spendState    `json:"spend"`
}

type duobaoState struct {
	Times   int64             `json:"times"`
	Status  int64             `json:"state"`
	Bought  int64             `json:"bought"`
	Stock   map[string]int64  `json:"stock"`
	Pending int64             `json:"pending"`
	Claim   *duobaoClaimState `json:"claim,omitempty"`
}

type duobaoClaimState struct {
	Gift    int64  `json:"gift"`
	RID     string `json:"rid"`
	Granted bool   `json:"granted"`
}

type mingwuState struct {
	Times int64 `json:"times"`
}

type sutraState struct {
	Day         string           `json:"day"`
	BuyTimes    int64            `json:"buy_times"`
	State       map[string]int64 `json:"state"`
	Sold        map[string]int64 `json:"sold"`
	Refresh     int64            `json:"refresh"`
	RefreshUsed int64            `json:"refresh_used"`
	YashiUsed   map[string]int64 `json:"yashi_used"`
}

type treasuryState struct {
	N2       int64            `json:"n2"`
	Floor    int64            `json:"floor"`
	Progress map[string]int64 `json:"progress"`
	Drawn    map[string]int64 `json:"drawn"`
	Claimed  map[string]int64 `json:"claimed"`
}

type trainingState struct {
	CurrentActivityID string                       `json:"currentActivityId"`
	CurrentTaskTypes  []string                     `json:"currentTaskTypes"`
	Activities        map[string]*trainingActState `json:"activities"`
}

type trainingActState struct {
	Point        int64            `json:"point"`
	Done         map[string]int64 `json:"done"`
	Got          map[string]int64 `json:"got"`
	RewardGift   map[string]int64 `json:"reward_gift"`
	Tasks        []int64          `json:"tasks"`
	Refresh      int64            `json:"refresh"`
	Day          string           `json:"day"`
	TaskProgress map[string]int64 `json:"task_progress"`
}

type danqingState struct {
	CurrentActivityID string                      `json:"currentActivityId"`
	Activities        map[string]*danqingActState `json:"activities"`
}

type danqingActState struct {
	State   map[string]int64              `json:"state"`
	Buy     map[string]int64              `json:"buy"`
	Items   map[string][]int64            `json:"items"`
	Pending map[string]*pendingClaimState `json:"pending"`
}

type pendingClaimState struct {
	RIDs      []int64          `json:"rids,omitempty"`
	Remaining []map[string]any `json:"remaining"`
	Reward    []map[string]any `json:"reward"`
	Done      bool             `json:"done,omitempty"`
}

type dailyState struct {
	Day   string           `json:"day"`
	Point int64            `json:"point"`
	State map[string]int64 `json:"state"`
	Got   map[string]int64 `json:"got"`
	Done  map[string]int64 `json:"done"`
}

type toastState struct {
	Count int64            `json:"count"`
	Drink int64            `json:"drink"`
	State map[string]int64 `json:"state"`
}

type nianState struct {
	Count   int64            `json:"count"`
	Drive   int64            `json:"drive"`
	State   map[string]int64 `json:"state"`
	Claimed map[string]int64 `json:"claimed"`
}

type sachetState struct {
	Got      map[string]int64 `json:"got"`
	Selected map[string]int64 `json:"selected"`
}

type cuilianState struct {
	Integral int64                         `json:"integral"`
	BuyTimes map[string]int64              `json:"buy_times"`
	State    map[string]int64              `json:"state"`
	Pending  map[string]*pendingClaimState `json:"pendingClaims"`
}

type fistShopState struct {
	DayCost      int64            `json:"dayCost"`
	Discount     int64            `json:"discount"`
	DailySelect  []int64          `json:"dailySelect"`
	DailyTiers   map[string]int64 `json:"dailyTiers"`
	SpecialState int64            `json:"specialState"`
	LastPaidDate string           `json:"lastPaidDate"`
}

type luckState struct {
	Activities map[string]*luckActState `json:"activities"`
}

type luckActState struct {
	Menpai       string    `json:"menpai"`
	List         []luckRow `json:"list"`
	Discount     float64   `json:"discount"`
	BuyTimes     int64     `json:"buy_times"`
	RefreshTimes int64     `json:"refresh_times"`
	Day          string    `json:"day"`
}

type luckRow struct {
	RID         int64   `json:"rid"`
	RType       int64   `json:"rtype"`
	GID         string  `json:"gid"`
	ID          string  `json:"id"`
	ItemID      string  `json:"itemId"`
	Name        string  `json:"name"`
	IType       int64   `json:"itype"`
	Icon        string  `json:"icon"`
	Number      int64   `json:"number"`
	BuyCurrency string  `json:"buy_currency"`
	BuyCost     int64   `json:"buy_cost"`
	Discount    float64 `json:"discount"`
	DisCost     int64   `json:"dis_cost"`
	State       int64   `json:"state"`
}

type spendState struct {
	Money int64            `json:"money"`
	List  map[string]int64 `json:"list"`
}

// loadState 读出活动状态; 损坏时报错而不是静默把权威账清空。
func loadState(role *roledata.Role) (*state, error) {
	st := &state{}
	if raw := role.String(stateKey); raw != "" {
		if err := json.Unmarshal([]byte(raw), st); err != nil {
			return nil, fmt.Errorf("activity: decoding role state: %w", ErrCorruptState)
		}
	}
	st.normalize()
	return st, nil
}

// saveState 把状态写回角色档; 由 roledata.Update 负责持久化。
func saveState(role *roledata.Role, st *state) error {
	st.Version++
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("activity: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

// normalize 补齐集合字段与默认值, 让后续代码不用到处判空。
func (st *state) normalize() {
	if st.Duobao.Stock == nil {
		st.Duobao.Stock = map[string]int64{}
	}
	st.Sutra.normalize()
	st.Treasury.normalize()
	st.Training.normalize()
	st.Danqing.normalize()
	st.Daily.normalize()
	st.Toast.normalize()
	st.Nian.normalize()
	st.Sachet.normalize()
	st.Cuilian.normalize()
	st.Fist.normalize()
	st.Luck.normalize()
	st.Spend.normalize()
}

func (s *sutraState) normalize() {
	if s.State == nil {
		s.State = map[string]int64{}
	}
	if s.Sold == nil {
		s.Sold = map[string]int64{}
	}
	if s.YashiUsed == nil {
		s.YashiUsed = map[string]int64{}
	}
}

func (s *treasuryState) normalize() {
	if s.Floor <= 0 {
		s.Floor = 1
	}
	if s.Progress == nil {
		s.Progress = map[string]int64{}
	}
	if s.Drawn == nil {
		s.Drawn = map[string]int64{}
	}
	if s.Claimed == nil {
		s.Claimed = map[string]int64{}
	}
}

func (s *trainingState) normalize() {
	if s.Activities == nil {
		s.Activities = map[string]*trainingActState{}
	}
	for _, act := range s.Activities {
		if act == nil {
			continue
		}
		if act.Done == nil {
			act.Done = map[string]int64{}
		}
		if act.Got == nil {
			act.Got = map[string]int64{}
		}
		if act.RewardGift == nil {
			act.RewardGift = map[string]int64{}
		}
		if act.TaskProgress == nil {
			act.TaskProgress = map[string]int64{}
		}
	}
}

func (s *danqingState) normalize() {
	if s.Activities == nil {
		s.Activities = map[string]*danqingActState{}
	}
	for _, act := range s.Activities {
		if act == nil {
			continue
		}
		if act.State == nil {
			act.State = map[string]int64{}
		}
		if act.Buy == nil {
			act.Buy = map[string]int64{}
		}
		if act.Items == nil {
			act.Items = map[string][]int64{}
		}
		if act.Pending == nil {
			act.Pending = map[string]*pendingClaimState{}
		}
	}
}

func (s *dailyState) normalize() {
	if s.State == nil {
		s.State = map[string]int64{}
	}
	if s.Got == nil {
		s.Got = map[string]int64{}
	}
	if s.Done == nil {
		s.Done = map[string]int64{}
	}
}

func (s *toastState) normalize() {
	if s.State == nil {
		s.State = map[string]int64{}
	}
}

func (s *nianState) normalize() {
	if s.State == nil {
		s.State = map[string]int64{}
	}
	if s.Claimed == nil {
		s.Claimed = map[string]int64{}
	}
}

func (s *sachetState) normalize() {
	if s.Got == nil {
		s.Got = map[string]int64{}
	}
	if s.Selected == nil {
		s.Selected = map[string]int64{}
	}
}

func (s *cuilianState) normalize() {
	if s.BuyTimes == nil {
		s.BuyTimes = map[string]int64{}
	}
	if s.State == nil {
		s.State = map[string]int64{}
	}
	if s.Pending == nil {
		s.Pending = map[string]*pendingClaimState{}
	}
}

func (s *fistShopState) normalize() {
	if s.DayCost <= 0 {
		s.DayCost = defaultFistDayCost
	}
	if s.Discount <= 0 {
		s.Discount = 100
	}
	if s.DailySelect == nil {
		s.DailySelect = []int64{}
	}
	if s.DailyTiers == nil {
		s.DailyTiers = map[string]int64{}
	}
	if s.SpecialState == 0 {
		s.SpecialState = 1
	}
}

func (s *luckState) normalize() {
	if s.Activities == nil {
		s.Activities = map[string]*luckActState{}
	}
}

func (s *spendState) normalize() {
	if s.List == nil {
		s.List = map[string]int64{}
	}
}

// gameDay 返回按 05:00 分界的游戏日 (与师门/日常口径一致)。
func gameDay(now time.Time) string {
	return now.Add(-5 * time.Hour).Format("20060102")
}

// rolloverDaily 跨游戏日重置每日任务进度。
func (s *dailyState) rollover(now time.Time) {
	day := gameDay(now)
	if s.Day == day {
		return
	}
	s.Day = day
	s.Point = 0
	s.State = map[string]int64{}
	s.Got = map[string]int64{}
	s.Done = map[string]int64{}
}

// rolloverSutra 跨游戏日重置藏经阁限购与领取状态。
func (s *sutraState) rollover(now time.Time) bool {
	day := gameDay(now)
	if s.Day == day {
		return false
	}
	s.Day = day
	s.State = map[string]int64{}
	s.BuyTimes = 0
	s.Sold = map[string]int64{}
	s.RefreshUsed = 0
	s.YashiUsed = map[string]int64{}
	s.Refresh++
	return true
}

// rolloverTraining 跨游戏日清空历练任务进度（积分与档位领奖保留）。
func (s *trainingActState) rollover(now time.Time) {
	day := gameDay(now)
	if s.Day == day {
		return
	}
	s.Day = day
	s.Done = map[string]int64{}
	s.Tasks = nil
	s.TaskProgress = map[string]int64{}
	s.Refresh = 0
}

// rolloverLuck 跨日重置奇盒刷新次数。
func (s *luckActState) rollover(day string) {
	if s.Day == day {
		return
	}
	s.Day = day
	s.RefreshTimes = 0
}
