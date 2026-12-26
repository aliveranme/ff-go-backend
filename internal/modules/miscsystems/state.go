package miscsystems

import (
	"encoding/json"
	"fmt"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// miscKey 是本模块在角色档里的唯一根键。
	miscKey = "_misc"

	// dailyLayout 与官方 PHP date("Y-m-d") 对齐：按服务器本地日切。
	dailyLayout = "2006-01-02"
)

// state 是 _misc 的完整形状。所有字段都可缺省，旧档读出来就是零值。
type state struct {
	Mask       maskState        `json:"mask"`
	Viewing    viewingState     `json:"viewing"`
	Official   officialState    `json:"official"`
	Youxia     int64            `json:"youxia"`
	ConfigTime map[string]int64 `json:"configTimes"`
	Jifen      jifenState       `json:"jifen"`
	Mingbi     mingbiState      `json:"mingbi"`
	Martial    martialState     `json:"martial"`
	Coupons    map[string]int64 `json:"coupons"`
	// 活动商店兑换幂等回执与限购计数（G4-81/G7-489）。
	ExchangeClaims map[string]map[string]any `json:"exchangeClaims,omitempty"`
	ExchangeSpent  map[string]int64          `json:"exchangeSpent,omitempty"`
}

type maskState struct {
	Made   []int64               `json:"made,omitempty"`
	Gained []string              `json:"gained,omitempty"`
	Gifts  map[string]giftRecord `json:"gifts,omitempty"`
}

// giftRecord 对应官方 tbl_make_mask_gift_record 的
// (goods_id, receive_time, receive_number)。
type giftRecord struct {
	ReceiveTime int64 `json:"receiveTime"`
	Count       int64 `json:"count"`
}

type viewingState struct {
	Day              string           `json:"day,omitempty"`
	GetTimes         map[string]int64 `json:"getTimes,omitempty"`
	LastViewTime     int64            `json:"lastViewTime,omitempty"`
	PrivilegeExpired int64            `json:"privilegeExpired,omitempty"`
	PrivilegeGot     int64            `json:"privilegeGot,omitempty"`
	PrivilegeUsed    int64            `json:"privilegeUsed,omitempty"`
	BuyTimes         int64            `json:"buyTimes,omitempty"`
}

type officialState struct {
	Guanzhi    int64  `json:"guanzhi,omitempty"`
	Zhengji    int64  `json:"zhengji,omitempty"`
	FenluDay   string `json:"fenluDay,omitempty"`
	CiGuanTill int64  `json:"ciguanTill,omitempty"`
	IsNormal   string `json:"isNormal,omitempty"`
}

type jifenState struct {
	Day      string           `json:"day,omitempty"`
	DayTotal int64            `json:"dayTotal,omitempty"`
	Totals   map[string]int64 `json:"totals,omitempty"`
}

type mingbiState struct {
	Day  string           `json:"day,omitempty"`
	Used map[string]int64 `json:"used,omitempty"`
}

type martialState struct {
	Awarded int64 `json:"awarded,omitempty"`
}

// loadState 把 _misc 解码成 state；未知字段被忽略。
func loadState(role *roledata.Role) state {
	var st state
	raw, ok := role.Doc[miscKey]
	if !ok || raw == nil {
		return st
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return st
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return state{}
	}
	return st
}

// ensure 补齐 map 字段，避免写入 null。
func (st *state) ensure() {
	if st.Mask.Gifts == nil {
		st.Mask.Gifts = map[string]giftRecord{}
	}
	if st.Viewing.GetTimes == nil {
		st.Viewing.GetTimes = map[string]int64{}
	}
	if st.ConfigTime == nil {
		st.ConfigTime = map[string]int64{}
	}
	if st.Jifen.Totals == nil {
		st.Jifen.Totals = map[string]int64{}
	}
	if st.Mingbi.Used == nil {
		st.Mingbi.Used = map[string]int64{}
	}
	if st.Coupons == nil {
		st.Coupons = map[string]int64{}
	}
	if st.ExchangeClaims == nil {
		st.ExchangeClaims = map[string]map[string]any{}
	}
	if st.ExchangeSpent == nil {
		st.ExchangeSpent = map[string]int64{}
	}
}

// rollDay 按官方“每日 0 点刷新”语义重置当日计数。
func (st *state) rollDay(now time.Time) bool {
	today := now.Format(dailyLayout)
	changed := false
	if st.Viewing.Day != today {
		st.Viewing.Day = today
		st.Viewing.GetTimes = map[string]int64{}
		st.Viewing.PrivilegeUsed = 0
		changed = true
	}
	if st.Jifen.Day != today {
		st.Jifen.Day = today
		st.Jifen.DayTotal = 0
		changed = true
	}
	if st.Mingbi.Day != today {
		st.Mingbi.Day = today
		st.Mingbi.Used = map[string]int64{}
		changed = true
	}
	return changed
}

// madeSet 返回已制作的合成面具 id 集合。
func (st state) madeSet() map[int64]bool {
	out := make(map[int64]bool, len(st.Mask.Made))
	for _, id := range st.Mask.Made {
		out[id] = true
	}
	return out
}

// officialValues 读取官职/政绩：角色档 officialType/officialAchievement 为正时
// 优先（官方 get_user_upload 的镜像字段），否则用本模块账。
func officialValues(role *roledata.Role, st *state) (int64, int64) {
	guanzhi := st.Official.Guanzhi
	zhengji := st.Official.Zhengji
	if value := role.Int("officialType"); value > 0 {
		guanzhi = value
	}
	if value := role.Int("officialAchievement"); value > 0 {
		zhengji = value
	}
	if guanzhi < 0 {
		guanzhi = 0
	}
	return guanzhi, zhengji
}

// currencyVersion 读取客户端货币版本，缺省 1（Role.lua 初值）。
func currencyVersion(role *roledata.Role) int64 {
	value := role.Int("currencyVersion")
	if value <= 0 {
		return 1
	}
	return value
}

// startOfDay 返回 now 当天 00:00:00（官方 date("Y-m-d 00:00:00")）。
func startOfDay(now time.Time) time.Time {
	year, month, day := now.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, now.Location())
}

// parseDeadline 解析官方 YYYYMMDD 的活动边界（00:00:00）。
func parseDeadline(value int64) (time.Time, error) {
	if value <= 0 {
		return time.Time{}, fmt.Errorf("miscsystems: empty activity deadline")
	}
	text := fmt.Sprintf("%08d", value)
	return time.ParseInLocation("20060102", text, time.Local)
}
