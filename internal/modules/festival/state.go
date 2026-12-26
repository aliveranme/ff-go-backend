package festival

import (
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey 是角色档里存放本模块状态的字段。客户端不读它。
const stateKey = "_festivalState"

// counters 是"键 → 已领/已买次数"的计数表。
type counters map[string]int64

func (c counters) get(key string) int64 {
	if c == nil {
		return 0
	}
	return c[key]
}

func (c counters) has(key string) bool { return c.get(key) > 0 }

// mark 在没有计数器时创建并记账 (JSON 反序列化可能留下 nil map)。
func (c *counters) mark(key string) {
	if *c == nil {
		*c = counters{}
	}
	(*c)[key] = 1
}

// add 累加并返回新值。
func (c *counters) add(key string, delta int64) int64 {
	if *c == nil {
		*c = counters{}
	}
	(*c)[key] += delta
	return (*c)[key]
}

type loginState struct {
	Got          counters          `json:"got"`
	PaidPages    counters          `json:"paid_pages"`
	PaidProducts map[string]string `json:"paid_products"`
}

type lotteryState struct {
	Times int64 `json:"times"`
	Valid int64 `json:"valid"`
	Used  int64 `json:"used"`
	Cost  int64 `json:"cost"`
}

type ybLotteryState struct {
	Day   string `json:"day"`
	Daily int64  `json:"daily"`
	Total int64  `json:"total"`
	YB    int64  `json:"yb"`
}

type diyState struct {
	Refresh int64    `json:"refresh"`
	Bought  int64    `json:"bought"`
	List    []string `json:"list"`
}

// spendActivity 是一掷千金/江湖秘宝按活动隔离的账。
type spendActivity struct {
	Bought    counters         `json:"bought"`
	Period    counters         `json:"bought_period"`
	Pending   counters         `json:"pending"`
	Claimed   counters         `json:"claimed"`
	Delivered map[string]int64 `json:"delivered"`
	Day       string           `json:"day"`
}

type spendRoot struct {
	Activities map[string]*spendActivity `json:"activities"`
}

type wakingState struct {
	Got       counters         `json:"got"`
	Unlocked  int64            `json:"unlocked"`
	Delivered map[string]int64 `json:"delivered"`
}

type practiceState struct {
	Got      counters `json:"got"`
	Unlocked counters `json:"unlocked"`
}

type smithyState struct {
	Got   counters `json:"got"`
	Count int64    `json:"count"`
}

type luckyState struct {
	Total    int64 `json:"total"`
	Exchange int64 `json:"exchange"`
	Refresh  int64 `json:"refresh"`
}

type annivState struct {
	Got      counters `json:"got"`
	LoginGot counters `json:"login_got"`
}

type qixiState struct {
	// Day 是今日已接任务次数 (官方 day_limit_key); DayKey 是 05:00 游戏日键。
	Day       int64    `json:"day"`
	DayKey    string   `json:"day_key"`
	Finish    int64    `json:"finish"`
	FinishDay string   `json:"finish_day"`
	State     int64    `json:"state"`
	Got       counters `json:"got"`
}

type nianState struct {
	Bianpao int64    `json:"bianpao"`
	Count   int64    `json:"count"`
	Drive   int64    `json:"drive"`
	Got     counters `json:"got"`
}

type eggState struct {
	Number int64    `json:"number"`
	Day    string   `json:"day"`
	Used   int64    `json:"used"`
	Counts counters `json:"counts"`
}

type uploadState struct {
	Count int64             `json:"count"`
	Info  map[string]string `json:"info"`
}

type answerState struct {
	Status    int64  `json:"status"`
	Pass      int64  `json:"pass"`
	Day       string `json:"day"`
	RewardNum int64  `json:"reward_num"`
	IsPass    int64  `json:"is_pass"`
}

type sachetState struct {
	BFMT int64 `json:"bfmt"`
	SPCL int64 `json:"spcl"`
}

// duanwuState 是龙舟"今日积分"记录 (官方 Redis fzjh:duanwu:today:<userid>)。
// 当前只有测试后门会删除它; 不参与任何奖励发放。
type duanwuState struct {
	Day   string `json:"day"`
	Point int64  `json:"point"`
}

// jhsyState 是江湖三友投票账: 票数按 NPC 分开记, 每日次数按角色隔离。
type jhsyState struct {
	TP    counters `json:"tp"`
	RQ    counters `json:"rq"`
	Day   string   `json:"day"`
	Votes int64    `json:"votes"`
}

// state 是 action_festival_state.json 的 Go 版: 全部按角色档隔离。
type state struct {
	Login      loginState     `json:"login"`
	Yuandan    counters       `json:"yuandan"`
	Spring     counters       `json:"spring"`
	PayLottery lotteryState   `json:"pay_lottery"`
	YBLottery  ybLotteryState `json:"yb_lottery"`
	DIY        diyState       `json:"diy"`
	Voucher    counters       `json:"voucher"`
	Spend      spendRoot      `json:"spend"`
	TotalSpend counters       `json:"total_spend"`
	Plan       counters       `json:"plan"`
	YBConsume  struct {
		Got   counters `json:"got"`
		Spent int64    `json:"spent"`
	} `json:"ybconsume"`
	Zhaocai  counters      `json:"zhaocai"`
	Waking   wakingState   `json:"waking"`
	Practice practiceState `json:"practice"`
	Wumen    counters      `json:"wumen"`
	Smithy   smithyState   `json:"smithy"`
	Lucky    luckyState    `json:"lucky"`
	Anniv    annivState    `json:"anniv"`
	Qixi     qixiState     `json:"qixi"`
	Boat     counters      `json:"boat"`
	Nian     nianState     `json:"nian"`
	Egg      eggState      `json:"egg"`
	Calendar struct {
		Point int64 `json:"point"`
	} `json:"calendar"`
	NewDaily counters `json:"newdaily"`
	Yueka    struct {
		Num  int64 `json:"num"`
		Days int64 `json:"days"`
	} `json:"yueka"`
	Upload uploadState `json:"upload"`
	Share  struct {
		Times int64  `json:"times"`
		Day   string `json:"day"`
	} `json:"share"`
	Answer   answerState `json:"answer"`
	Sachet   sachetState `json:"sachet"`
	JHSY     jhsyState   `json:"jhsy"`
	Duanwu   duanwuState `json:"duanwu"`
	LimitPkg struct {
		Bought counters `json:"bought"`
	} `json:"limitpkg"`
}

// normalize 补齐所有 nil 计数器, 让后续写入不需要到处判空。
func (s *state) normalize() {
	for _, table := range []*counters{
		&s.Login.Got, &s.Login.PaidPages, &s.Yuandan, &s.Spring, &s.Voucher,
		&s.TotalSpend, &s.Plan, &s.YBConsume.Got, &s.Zhaocai, &s.Waking.Got,
		&s.Practice.Got, &s.Practice.Unlocked, &s.Wumen, &s.Smithy.Got,
		&s.Anniv.Got, &s.Anniv.LoginGot, &s.Qixi.Got, &s.Boat, &s.Nian.Got,
		&s.Egg.Counts, &s.NewDaily, &s.LimitPkg.Bought, &s.JHSY.TP, &s.JHSY.RQ,
	} {
		if *table == nil {
			*table = counters{}
		}
	}
	if s.Login.PaidProducts == nil {
		s.Login.PaidProducts = map[string]string{}
	}
	if s.Spend.Activities == nil {
		s.Spend.Activities = map[string]*spendActivity{}
	}
	if s.Waking.Delivered == nil {
		s.Waking.Delivered = map[string]int64{}
	}
}

// loadState 读取角色档里的活动状态。
func loadState(role *roledata.Role) state {
	var st state
	if raw := role.String(stateKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	} else {
		// 新角色的初始账: 拜会名帖 21 张 (Python 的 state 默认值)。
		st.Sachet.BFMT = 21
	}
	st.normalize()
	return st
}

// saveState 把状态写回角色档; 由 Service.mutate 在 roledata.Update 内调用。
func saveState(role *roledata.Role, st state) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("festival: encoding state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}
