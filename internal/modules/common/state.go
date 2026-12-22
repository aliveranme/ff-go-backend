package common

import (
	"encoding/json"
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	stateKey     = "_common"
	stateVersion = 1
)

// luckRow 是货架行; 字段与 activity 模块的 _activity.luckbox 行保持同名,
// 这样两个模块镜像同一份数据时不需要转换。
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

// luckActState 是一个奇盒活动的购买账。
type luckActState struct {
	Rows         []luckRow         `json:"rows,omitempty"`
	Discount     float64           `json:"discount,omitempty"`
	BuyTimes     int64             `json:"buy_times,omitempty"`
	RefreshTimes int64             `json:"refresh_times,omitempty"`
	Day          string            `json:"day,omitempty"`
	Buys         map[string]string `json:"buys,omitempty"`
	Claims       map[string]string `json:"claims,omitempty"`
}

// rewardEntry 是一次奖励发放的可回滚明细。
type rewardEntry struct {
	Kind   string `json:"kind"` // currency | item
	ID     string `json:"id"`
	Amount int64  `json:"amount"`
}

// rewardReceipt 是按 reward_type:rid 记录的发放回执。
type rewardReceipt struct {
	Payload    string        `json:"payload,omitempty"`
	Data       string        `json:"data,omitempty"`
	Entries    []rewardEntry `json:"entries,omitempty"`
	RolledBack bool          `json:"rolledBack,omitempty"`
	Cycle      int64         `json:"cycle,omitempty"`
	At         int64         `json:"at,omitempty"`
}

// spendPlan 是一个累充/消耗计划的额度与档位状态。
type spendPlan struct {
	Spend  int64            `json:"spend_yuanbao,omitempty"`
	Claims map[string]int64 `json:"claims,omitempty"`
}

// state 是 _common 的完整结构。
type state struct {
	Version   int64                     `json:"version"`
	LuckBox   map[string]*luckActState  `json:"luckbox,omitempty"`
	Rewards   map[string]*rewardReceipt `json:"rewards,omitempty"`
	Spend     map[string]*spendPlan     `json:"spend,omitempty"`
	SpendSeen map[string]string         `json:"spendSeen,omitempty"`
}

func newState() *state {
	st := &state{Version: stateVersion}
	st.normalize()
	return st
}

// loadState 读取角色档状态; 损坏时报错而不是静默清零。
func loadState(role *roledata.Role) (*state, error) {
	raw := strings.TrimSpace(role.String(stateKey))
	if raw == "" {
		return newState(), nil
	}
	var st state
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&st); err != nil {
		return nil, fmt.Errorf("common: decoding role state: %w", ErrCorruptState)
	}
	if st.Version > stateVersion {
		return nil, fmt.Errorf("common: unsupported state version %d: %w", st.Version, ErrCorruptState)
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
		return fmt.Errorf("common: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) normalize() {
	if st.LuckBox == nil {
		st.LuckBox = map[string]*luckActState{}
	}
	for _, act := range st.LuckBox {
		if act == nil {
			continue
		}
		if act.Buys == nil {
			act.Buys = map[string]string{}
		}
		if act.Claims == nil {
			act.Claims = map[string]string{}
		}
	}
	if st.Rewards == nil {
		st.Rewards = map[string]*rewardReceipt{}
	}
	if st.Spend == nil {
		st.Spend = map[string]*spendPlan{}
	}
	for _, plan := range st.Spend {
		if plan == nil {
			continue
		}
		if plan.Claims == nil {
			plan.Claims = map[string]int64{}
		}
	}
	if st.SpendSeen == nil {
		st.SpendSeen = map[string]string{}
	}
}

// activity 取（或创建）一个奇盒活动账。
func (st *state) activity(activityID string) *luckActState {
	act := st.LuckBox[activityID]
	if act == nil {
		act = &luckActState{Buys: map[string]string{}, Claims: map[string]string{}}
		st.LuckBox[activityID] = act
	}
	if act.Buys == nil {
		act.Buys = map[string]string{}
	}
	if act.Claims == nil {
		act.Claims = map[string]string{}
	}
	return act
}

// plan 取（或创建）一个累充计划。
func (st *state) plan(action string) *spendPlan {
	plan := st.Spend[action]
	if plan == nil {
		plan = &spendPlan{Claims: map[string]int64{}}
		st.Spend[action] = plan
	}
	if plan.Claims == nil {
		plan.Claims = map[string]int64{}
	}
	return plan
}

// decodeStored 解出之前原样存下的应答 JSON。
func decodeStored(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out map[string]any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&out); err != nil {
		return nil
	}
	return out
}

// storeMap 把应答原样存成 JSON, 供重试回放。
func storeMap(payload map[string]any) string {
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(raw)
}
