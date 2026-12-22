package contentfill

import (
	"bytes"
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey 是角色档里存放本模块账的字段, 等价于 Python 的 content_fill_state.json
// 按角色切片。跨角色共享的数据 (门派振兴次数) 在 SQLite, 见 store.go。
const stateKey = "_contentFill"

// teacherShopState 是师门商店的个人货架 (官方按 userid 存 Redis, 每日 04:59:59 过期)。
type teacherShopState struct {
	Day     string          `json:"day"`
	Refresh int64           `json:"refresh"`
	Items   []string        `json:"items"`
	Sold    map[string]bool `json:"sold"`
}

// zhipaiRecord 是一条师门指派记录 (官方 tbl_task_record 的当日投影)。
type zhipaiRecord struct {
	RecordID   string `json:"record_id"`
	HireUserID string `json:"hire_userid"`
	UserID     string `json:"userid"`
	Username   string `json:"username"`
	TaskName   string `json:"task_name"`
	TaskID     string `json:"task_id"`
	SpendTime  int64  `json:"spend_time"`
	UpdateTime string `json:"update_time"`
	CompleteAt int64  `json:"complete_at"`
	Day        string `json:"day"`
}

// zhipaiState 是当日指派账。
type zhipaiState struct {
	Day     string         `json:"day"`
	Count   int64          `json:"count"`
	Records []zhipaiRecord `json:"records"`
}

// activityState 是活动红点账。
type activityState struct {
	Signed bool     `json:"signed"`
	Seen   []string `json:"seen"`
}

// festivalState 是首充/累充/测试后门账。
type festivalState struct {
	FirstClaimed bool    `json:"firstClaimed"`
	FirstOrder   string  `json:"firstOrder,omitempty"`
	MultiClaimed []int64 `json:"multiClaimed"`
	// TestRecharge 是 init_test_festival_data 造的模拟充值额 (只影响本模块的
	// 首充/累充判定, 不动钱包与玩家资产)。
	TestRecharge int64  `json:"testRecharge,omitempty"`
	TestProduct  string `json:"testProduct,omitempty"`
}

// featState 记录已领取的名绩; 名绩点数住在角色档 _teacherBuild.featscount
// (social 模块同一字段), 不在这里另记第二份。
type featState struct {
	Claimed []string `json:"claimed"`
}

// receipt 是一次振兴门派领取的幂等回执。
type receipt struct {
	BuildTypeID     string           `json:"buildTypeId"`
	BuildTeacherExp int64            `json:"buildTeacherExp"`
	GBPoint         int64            `json:"gbpoint"`
	GBPointBalance  int64            `json:"gbpointBalance"`
	FamilyTimes     int64            `json:"familyTimes"`
	RoleTimes       int64            `json:"roleTimes"`
	AppliedReward   []map[string]any `json:"appliedReward"`
	Reward          [][]any          `json:"reward"`
}

// contentState 是角色档里的本模块账。
type contentState struct {
	TeacherShop teacherShopState   `json:"teacherShop"`
	Zhipai      zhipaiState        `json:"zhipai"`
	Activity    activityState      `json:"activity"`
	Festival    festivalState      `json:"festival"`
	Feat        featState          `json:"feat"`
	Receipts    map[string]receipt `json:"receipts"`
}

func (s *contentState) normalize() {
	if s.TeacherShop.Sold == nil {
		s.TeacherShop.Sold = map[string]bool{}
	}
	if s.TeacherShop.Items == nil {
		s.TeacherShop.Items = []string{}
	}
	if s.Zhipai.Records == nil {
		s.Zhipai.Records = []zhipaiRecord{}
	}
	if s.Activity.Seen == nil {
		s.Activity.Seen = []string{}
	}
	if s.Festival.MultiClaimed == nil {
		s.Festival.MultiClaimed = []int64{}
	}
	if s.Feat.Claimed == nil {
		s.Feat.Claimed = []string{}
	}
	if s.Receipts == nil {
		s.Receipts = map[string]receipt{}
	}
}

// stateOf 读取角色档里的账; 形状不对时保持零值 (不覆盖未知字段)。
func stateOf(role *roledata.Role) *contentState {
	st := &contentState{}
	decodeSub(role, stateKey, st)
	st.normalize()
	return st
}

// storeState 把账写回角色档。
func storeState(role *roledata.Role, st *contentState) error {
	return encodeSub(role, stateKey, st)
}

// decodeSub 把 role.Doc[key] 解到 dst; 缺失或形状不对时保持零值。
func decodeSub(role *roledata.Role, key string, dst any) {
	raw, ok := role.Doc[key]
	if !ok || raw == nil {
		return
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return
	}
	_ = json.Unmarshal(encoded, dst)
}

// encodeSub 把 value 写进 role.Doc[key], 数字保持 JSON number。
func encodeSub(role *roledata.Role, key string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("contentfill: encoding %s: %w", key, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		return fmt.Errorf("contentfill: decoding %s for storage: %w", key, err)
	}
	role.Doc[key] = document
	return nil
}

// subMap 读取角色档里的一个子对象 (保留未知字段, 供读改写使用)。
func subMap(role *roledata.Role, key string) map[string]any {
	raw, ok := role.Doc[key]
	if !ok || raw == nil {
		return map[string]any{}
	}
	switch value := raw.(type) {
	case map[string]any:
		return value
	default:
		encoded, err := json.Marshal(raw)
		if err != nil {
			return map[string]any{}
		}
		decoder := json.NewDecoder(bytes.NewReader(encoded))
		decoder.UseNumber()
		var out map[string]any
		if err := decoder.Decode(&out); err != nil {
			return map[string]any{}
		}
		return out
	}
}
