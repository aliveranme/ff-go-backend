package social

import (
	"bytes"
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// socialKey 是角色档里存放社交账的字段 (等价于 social_family_state.json 的分账户切片)。
	socialKey = "_social"
	// teacherKey 是角色档里存放师门建设进度的字段 (等价于 teacherbuild_state.json 的分师门档)。
	teacherKey = "_teacherBuild"
)

// giftItem 是一份待领取的礼物 (对方送给我的)。
type giftItem struct {
	Gift string `json:"gift"`
	Num  int64  `json:"num"`
	From string `json:"from,omitempty"`
	TS   int64  `json:"ts,omitempty"`
}

// wishRecord 是七夕祈福树上的一个愿望。
type wishRecord struct {
	RecordID    int64    `json:"record_id"`
	WishID      string   `json:"wish_id"`
	WishType    string   `json:"wish_type"`
	Value       int64    `json:"value"`
	Tape        string   `json:"tape,omitempty"`
	CreateTS    int64    `json:"create_ts"`
	WishedUsers []string `json:"wished_users"`
	WishedTimes int64    `json:"wished_times"`
	TotalWish   int64    `json:"total_wish"`
	UserID      string   `json:"userid"`
	Name        string   `json:"name,omitempty"`
	RealMenpai  string   `json:"real_menpai,omitempty"`
	Lv          int64    `json:"lv,omitempty"`
	Sex         string   `json:"sex,omitempty"`
	Looks       int64    `json:"looks,omitempty"`
	Portrait    string   `json:"portrait,omitempty"`
	Yueka       bool     `json:"yueka,omitempty"`
}

// qixiRecord 是七夕牵线的一条结果 (day 是天数, info 是客户端上行原始串)。
type qixiRecord struct {
	Day   int64  `json:"day"`
	Info  string `json:"info"`
	Ratio int64  `json:"ratio"`
}

// realnameRecord 是本服保存的实名登记 (安全桩: 只做格式校验, 不接公安接口)。
type realnameRecord struct {
	Name    string `json:"name"`
	IDCard  string `json:"idcard"`
	Phone   string `json:"phone"`
	IsAdult bool   `json:"isadult"`
	TS      int64  `json:"ts"`
}

// groupMember 是默认同门 (客户端呼朋引伴面板的候选)。
type groupMember struct {
	UserID   int64  `json:"userid"`
	Name     string `json:"name"`
	Sex      string `json:"sex"`
	Lv       int64  `json:"lv"`
	Intimacy int64  `json:"intimacy"`
	NPC      bool   `json:"npc"`
	Looks    int64  `json:"looks,omitempty"`
	Age      int64  `json:"age,omitempty"`
}

// socialState 是角色档里的社交账。
type socialState struct {
	Intimacy    map[string]int64         `json:"intimacy"`
	IntimacyDay string                   `json:"intimacyDay,omitempty"`
	IntimacyGot map[string]int64         `json:"intimacyGot,omitempty"`
	SentGiftDay map[string]string        `json:"sentGiftDay"`
	GiftsIn     map[string][]giftItem    `json:"giftsIn"`
	PrestigeDay string                   `json:"prestigeDay"`
	PrestigeGot int64                    `json:"prestigeGot"`
	Wishes      []wishRecord             `json:"wishes"`
	Qixi        [][]qixiRecord           `json:"qixi"`
	Realname    *realnameRecord          `json:"realname"`
	Group       []groupMember            `json:"group"`
	GroupFamily string                   `json:"groupFamily"`
	Groups      map[string][]groupMember `json:"groups"`
}

// normalize 补齐 nil 容器, 让后续写路径不用处处判空。
func (s *socialState) normalize() {
	if s.Intimacy == nil {
		s.Intimacy = map[string]int64{}
	}
	if s.IntimacyGot == nil {
		s.IntimacyGot = map[string]int64{}
	}
	if s.SentGiftDay == nil {
		s.SentGiftDay = map[string]string{}
	}
	if s.GiftsIn == nil {
		s.GiftsIn = map[string][]giftItem{}
	}
	if s.Wishes == nil {
		s.Wishes = []wishRecord{}
	}
	if s.Qixi == nil {
		s.Qixi = [][]qixiRecord{}
	}
	if s.Group == nil {
		s.Group = []groupMember{}
	}
	if s.Groups == nil {
		s.Groups = map[string][]groupMember{}
	}
}

// buildState 是一种师门建筑的进度。
type buildState struct {
	Exp       int64 `json:"exp"`
	Lv        int64 `json:"lv"`
	State     int64 `json:"state"`
	StartTime int64 `json:"startTime,omitempty"`
	TargetLv  int64 `json:"targetLv,omitempty"`
	NeedExp   int64 `json:"needExp,omitempty"`
}

// teacherTask 是正在挂机的一条师门日常。
type teacherTask struct {
	TaskID      string `json:"taskId"`
	StartTime   int64  `json:"startTime"`
	SpeedUpTime int64  `json:"speedUpTime"`
	EndTime     int64  `json:"endTime"`
	Name        string `json:"name,omitempty"`
	Type        int64  `json:"type,omitempty"`
}

// teacherState 是角色档里的师门建设进度。余额类 (gbpoint/sgbpoint/renown/...)
// 只住在钱包, 这里不保留副本 (与 Python SECT_MONEY 的口径一致, 避免第二份账)。
type teacherState struct {
	Seeded            bool                   `json:"seeded"`
	DefaultMaxApplied bool                   `json:"defaultMaxApplied,omitempty"`
	Diligent          int64                  `json:"diligent"`
	DiligentLimit     int64                  `json:"diligentLimit"`
	RenownLimit       int64                  `json:"renownLimit"`
	Featscount        int64                  `json:"featscount"`
	TaskNumDay        int64                  `json:"taskNumDay"`
	DonateNumDay      int64                  `json:"donateNumDay,omitempty"`
	Day               string                 `json:"day"`
	Builds            map[string]*buildState `json:"builds"`
	Task              *teacherTask           `json:"task,omitempty"`
	Flags             []string               `json:"flags"`
	FamilyID          string                 `json:"familyId,omitempty"`
}

func (t *teacherState) normalize() {
	if t.Builds == nil {
		t.Builds = map[string]*buildState{}
	}
	if t.Flags == nil {
		t.Flags = []string{}
	}
	for id, b := range t.Builds {
		if b == nil {
			t.Builds[id] = &buildState{}
		}
	}
}

// socialOf 读取角色档里的社交账 (缺省为全空)。
func socialOf(role *roledata.Role) *socialState {
	st := &socialState{}
	decodeState(role, socialKey, st)
	st.normalize()
	return st
}

// teacherOf 读取角色档里的师门建设进度 (缺省为全空)。
func teacherOf(role *roledata.Role) *teacherState {
	st := &teacherState{}
	decodeState(role, teacherKey, st)
	st.normalize()
	return st
}

// decodeState 把 role.Doc[key] 的原始 JSON 解到 dst; 形状不对时保持零值。
func decodeState(role *roledata.Role, key string, dst any) {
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

// storeState 把状态写回角色档 (数字保持 JSON number, 不破坏同档其它字段)。
func storeState(role *roledata.Role, key string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("social: encoding %s: %w", key, err)
	}
	// UseNumber: 角色档里其它字段的整数不能被降级成 float64。
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		return fmt.Errorf("social: decoding %s for storage: %w", key, err)
	}
	role.Doc[key] = document
	return nil
}
