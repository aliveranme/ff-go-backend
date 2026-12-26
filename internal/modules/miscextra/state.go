package miscextra

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// stateKey 是本模块在角色档里的字段名。官方把邮箱白名单、雅士额度、累充
	// 状态、挑战任务领奖、收益日志分散在 tbl_*/Redis; 本服合并进一个命名空间,
	// 与 roledata.Update 同一次落盘, 不开新 SQL 表。
	stateKey = "_miscextra"

	// stateVersion 是 _miscextra 的结构版本; 更高版本拒绝读写。
	stateVersion int64 = 1

	// YashiMaxPoint 是客户端常量 YaShiBenefit:getMaxCurrencyNum() 的上限。
	YashiMaxPoint int64 = 1000

	// YashiSeedPoint 是本服给新角色的初始可用额度。客户端只有上限 1000,
	// 没有任何发放接口; 官方在买月卡/雅士时由服务端加。没有真实充值通道时
	// 不假装充值成功, 只按上限给一次可兑换额度 (见 doc.go)。
	YashiSeedPoint int64 = 1000

	// yashiNingshenGoods / yashiNingshenPrice 是 YaShiBenefit:getNingShenDanInfo()。
	yashiNingshenGoods = "400002"
	yashiNingshenPrice = 5

	// gainLogLimit 对应客户端 Record MAX_COUNT 的批量上限与本服保留窗口。
	gainLogLimit = 2000
	gainBatchMax = 200
	gainKeyLimit = 4000
)

// claim 是一条可重放的应答, Payload 原样存 JSON。
type claim struct {
	At      int64  `json:"at,omitempty"`
	Payload string `json:"payload,omitempty"`
}

// yashiState 是雅士福利额度与兑换回执。
type yashiState struct {
	Point       int64            `json:"point,omitempty"`
	ExpiredTime int64            `json:"expiredTime,omitempty"`
	Initialized bool             `json:"initialized,omitempty"`
	Claims      map[string]claim `json:"claims,omitempty"`
}

// sectState 是易物堂的当前门派与今日交易次数 (官方 tbl_sect_support_shop_record 按天计数)。
type sectState struct {
	FamilyID           string `json:"familyId,omitempty"`
	ExchangeDay        string `json:"exchangeDay,omitempty"`
	ExchangeTimesToday int64  `json:"exchangeTimesToday,omitempty"`
	ExchangeTimes      int64  `json:"exchangeTimes,omitempty"`
	Limit              int64  `json:"limit,omitempty"`
}

// rechargeState 记录累充额度、领取档位和已计入额度的单机订单。
type rechargeState struct {
	TotalRecharge          int64            `json:"totalRecharge,omitzero"`
	Daily                  map[string]int64 `json:"daily,omitempty"`
	Claims                 map[string]int64 `json:"claims,omitempty"`
	LocalOrders            map[string]int64 `json:"localOrders,omitempty"`
	ViewingCompensated     map[string]int64 `json:"viewingCompensated,omitempty"`
	ViewingCompensationVer int64            `json:"viewingCompensationVersion,omitempty"`
}

// challengeState 是挑战地图任务的领奖回执 (task id → 1)。
type challengeState struct {
	Claims map[string]int64 `json:"claims,omitempty"`
}

// inheritState 是 check_user_gain_log 的答案; nil 视为 1 (未达继承条件)。
type inheritState struct {
	HasGainLog *int64 `json:"hasGainLog,omitempty"`
}

// gainLog 是一条收益日志 (官方 tbl_gain_log 的一行)。
type gainLog struct {
	Type    int64  `json:"type,omitempty"`
	LogData any    `json:"logData,omitempty"`
	Origin  string `json:"logOrigin,omitempty"`
	UID     int64  `json:"uid,omitempty"`
	TS      int64  `json:"ts,omitempty"`
}

// pvpState 是最近一次切磋/决斗上行快照 (官方只校验不落盘, 本服留档便于排查)。
type pvpState struct {
	UserID     int64  `json:"userid,omitempty"`
	At         int64  `json:"at,omitempty"`
	SkillCount int64  `json:"skillCount,omitempty"`
	RoleDatas  string `json:"roleDatas,omitempty"`
}

// state 是 _miscextra 的完整结构。
type state struct {
	Version   int64            `json:"version"`
	EmailAuth map[string]int64 `json:"emailAuth,omitempty"`
	Yashi     yashiState       `json:"yashi,omitempty"`
	Sect      sectState        `json:"sect,omitempty"`
	Recharge  rechargeState    `json:"recharge,omitempty"`
	Challenge challengeState   `json:"challenge,omitempty"`
	Inherit   inheritState     `json:"inherit,omitempty"`
	GainLogs  []gainLog        `json:"gainLogs,omitempty"`
	GainKeys  []string         `json:"gainKeys,omitempty"`
	GainSeen  map[string]int64 `json:"gainSeen,omitempty"`
	PVP       pvpState         `json:"pvp,omitempty"`
}

func newState() *state {
	st := &state{Version: stateVersion}
	st.normalize()
	return st
}

// loadState 读取角色档状态; 结构损坏时报错而不是静默清零
// (清零会重新放开已领奖/已兑换的凭据)。
func loadState(role *roledata.Role) (*state, error) {
	raw := strings.TrimSpace(role.String(stateKey))
	if raw == "" {
		return newState(), nil
	}
	var st state
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&st); err != nil {
		return nil, fmt.Errorf("miscextra: decoding role state: %w", ErrCorruptState)
	}
	if st.Version > stateVersion {
		return nil, fmt.Errorf("miscextra: unsupported state version %d: %w", st.Version, ErrCorruptState)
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
		return fmt.Errorf("miscextra: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) normalize() {
	if st.EmailAuth == nil {
		st.EmailAuth = map[string]int64{}
	}
	if st.Yashi.Claims == nil {
		st.Yashi.Claims = map[string]claim{}
	}
	if st.Recharge.Claims == nil {
		st.Recharge.Claims = map[string]int64{}
	}
	if st.Recharge.Daily == nil {
		st.Recharge.Daily = map[string]int64{}
	}
	if st.Recharge.LocalOrders == nil {
		st.Recharge.LocalOrders = map[string]int64{}
	}
	if st.Recharge.ViewingCompensated == nil {
		st.Recharge.ViewingCompensated = map[string]int64{}
	}
	if st.Challenge.Claims == nil {
		st.Challenge.Claims = map[string]int64{}
	}
	if st.GainSeen == nil {
		st.GainSeen = map[string]int64{}
	}
	if !st.Yashi.Initialized {
		// 客户端只有上限、没有发放接口; 首次触碰按上限给一次可兑换额度。
		st.Yashi.Point = YashiSeedPoint
		st.Yashi.Initialized = true
	}
	if st.Yashi.Point < 0 {
		st.Yashi.Point = 0
	}
	if st.Yashi.Point > YashiMaxPoint {
		st.Yashi.Point = YashiMaxPoint
	}
	if st.Yashi.ExpiredTime < 0 {
		st.Yashi.ExpiredTime = 0
	}
	if st.Sect.ExchangeTimesToday < 0 {
		st.Sect.ExchangeTimesToday = 0
	}
	if st.Sect.ExchangeTimes < 0 {
		st.Sect.ExchangeTimes = 0
	}
	if st.Sect.Limit < 0 {
		st.Sect.Limit = 0
	}
	if st.Recharge.TotalRecharge < 0 {
		st.Recharge.TotalRecharge = 0
	}
	if st.Inherit.HasGainLog == nil {
		value := int64(1)
		st.Inherit.HasGainLog = &value
	}
	if len(st.GainLogs) > gainLogLimit {
		st.GainLogs = st.GainLogs[len(st.GainLogs)-gainLogLimit:]
	}
	if len(st.GainKeys) > gainKeyLimit {
		st.GainKeys = st.GainKeys[len(st.GainKeys)-gainKeyLimit:]
	}
	if len(st.GainSeen) > gainKeyLimit {
		kept := make(map[string]int64, len(st.GainKeys))
		for _, key := range st.GainKeys {
			if at, ok := st.GainSeen[key]; ok {
				kept[key] = at
			}
		}
		st.GainSeen = kept
	}
}

// rememberGainKey 记录去重键; 已存在返回 false。
func (st *state) rememberGainKey(key string, at int64) bool {
	if key == "" {
		return true
	}
	if _, ok := st.GainSeen[key]; ok {
		return false
	}
	st.GainSeen[key] = at
	st.GainKeys = append(st.GainKeys, key)
	return true
}

// hasGainLog 返回 check_user_gain_log 的答案 (默认 1 = 未达条件)。
func (st *state) hasGainLog() bool {
	if st.Inherit.HasGainLog == nil {
		return true
	}
	return *st.Inherit.HasGainLog != 0
}

// decodeStored 解出之前原样存下的应答 JSON。
func decodeStored(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(raw)))
	decoder.UseNumber()
	var out map[string]any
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
