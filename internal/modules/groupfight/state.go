package groupfight

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	stateKey     = "_groupfight"
	stateVersion = int64(1)

	maxListEntries = 100
)

// buffState 是一个特殊效果的本地记录。官方把效果放在独立 Redis key:
// value 是叠加次数 (鎏金缶剩余场次), expires_at 是 TTL。
type buffState struct {
	ExpiresAt int64 `json:"expires_at,omitempty"`
	Value     int64 `json:"value,omitempty"`
}

// rewardPick 是玩家用元宝刷新过的奖励选择。
type rewardPick struct {
	EquipID string `json:"equip_id"`
	At      int64  `json:"at"`
}

// reportState 是一次上传结果的短期幂等快照, 用于响应丢失后的重放。
type reportState struct {
	Sig       string `json:"sig"`
	At        int64  `json:"at"`
	Win       bool   `json:"win"`
	Point     int64  `json:"point"`
	Jiuchou   int64  `json:"jiuchou"`
	WinsTimes int64  `json:"wins_times"`
	OppName   string `json:"opp_name"`
}

// settlementState 是结算进度。Applied=false 表示奖励已判定但还没落账,
// 定时任务重试时会继续发放而不是重复判定。
type settlementState struct {
	Cycle     string   `json:"cycle"`
	Applied   bool     `json:"applied"`
	LevelUp   bool     `json:"level_up"`
	RewardIDs []string `json:"reward_ids,omitempty"`
}

// state 是角色档 _groupfight 的完整结构。字段名沿用官方 Redis hash 字段,
// 便于与 PHP 对照。
type state struct {
	Version int64  `json:"version"`
	Cycle   string `json:"cycle,omitempty"`
	UID     string `json:"uid,omitempty"`
	SID     int64  `json:"sid"`
	RoomID  string `json:"room_id"`
	Joined  bool   `json:"joined,omitempty"`

	UserName string `json:"user_name,omitempty"`
	Channel  string `json:"channel,omitempty"`
	Platform string `json:"platform,omitempty"`
	IsMember bool   `json:"is_member,omitempty"`
	CreateAt int64  `json:"create_at,omitempty"`

	Looks    int64    `json:"looks"`
	Guanzhi  string   `json:"guanzhi,omitempty"`
	Menpai   string   `json:"menpai,omitempty"`
	Meridian []string `json:"meridian,omitempty"`

	Points            int64 `json:"points"`
	Jiuchou           int64 `json:"jiuchou"`
	HomeFightTimes    int64 `json:"home_fight_times"`
	HomeWinTimes      int64 `json:"home_win_times"`
	RewardThreeFlag   int64 `json:"reward_three_flag"`
	ContinueWinTimes  int64 `json:"continue_win_times"`
	MaxContinueWin    int64 `json:"max_continue_win"`
	ContinueWinTill6  int64 `json:"continue_win_till_6"`
	WinThreeTimes     int64 `json:"win_three_times"`
	WinSixTimes       int64 `json:"win_six_times"`
	HasFirstPromotion int64 `json:"has_first_promotion"`
	LastFightUID      int64 `json:"last_fight_uid"`
	LastFightTime     int64 `json:"last_fight_time"`

	ContinueWins []int64 `json:"continue_wins,omitempty"`
	Wins         []int64 `json:"wins,omitempty"`
	Lose         []int64 `json:"lose,omitempty"`

	Buffs map[string]buffState `json:"buffs,omitempty"`

	PromotionExpiresAt int64 `json:"promotion_expires_at,omitempty"`

	GoldDay     string `json:"gold_day,omitempty"`
	GoldHistory int64  `json:"gold_history,omitempty"`
	GoldGrants  int64  `json:"gold_grants,omitempty"`

	PointDay   string `json:"point_day,omitempty"`
	PointAdded int64  `json:"point_added,omitempty"`

	ExchangeDay string           `json:"exchange_day,omitempty"`
	Exchange    map[string]int64 `json:"exchange,omitempty"`

	Rewards map[string]rewardPick `json:"rewards,omitempty"`

	LastReport *reportState           `json:"last_report,omitempty"`
	Reports    map[string]reportState `json:"reports,omitempty"`
	Settlement *settlementState       `json:"settlement,omitempty"`
}

func defaultState() state {
	return state{
		Version:  stateVersion,
		SID:      1,
		RoomID:   "0",
		Jiuchou:  1,
		Looks:    25,
		Buffs:    map[string]buffState{},
		Exchange: map[string]int64{},
		Rewards:  map[string]rewardPick{},
	}
}

// loadState 读取角色档里的分组对抗状态; 损坏时报错而不是静默清零。
func loadState(role *roledata.Role) (state, error) {
	raw := role.String(stateKey)
	if strings.TrimSpace(raw) == "" {
		return defaultState(), nil
	}
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.UseNumber()
	var st state
	if err := decoder.Decode(&st); err != nil {
		return state{}, fmt.Errorf("groupfight: decoding role state: %w", ErrCorruptState)
	}
	if st.Version > stateVersion {
		return state{}, fmt.Errorf("groupfight: unsupported state version %d: %w", st.Version, ErrCorruptState)
	}
	st.normalize()
	return st, nil
}

func saveState(role *roledata.Role, st state) error {
	st.Version = stateVersion
	st.normalize()
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("groupfight: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) normalize() {
	if st.SID <= 0 {
		st.SID = 1
	}
	if st.RoomID == "" {
		st.RoomID = "0"
	}
	if st.Looks <= 0 {
		st.Looks = 25
	}
	if st.Points < 0 {
		st.Points = 0
	}
	if st.Jiuchou < 0 {
		st.Jiuchou = 0
	}
	if st.HomeFightTimes < 0 {
		st.HomeFightTimes = 0
	}
	if st.HomeWinTimes < 0 {
		st.HomeWinTimes = 0
	}
	if st.ContinueWinTimes < 0 {
		st.ContinueWinTimes = 0
	}
	if st.MaxContinueWin < 0 {
		st.MaxContinueWin = 0
	}
	if st.ContinueWinTill6 < 0 {
		st.ContinueWinTill6 = 0
	}
	if st.WinThreeTimes < 0 {
		st.WinThreeTimes = 0
	}
	if st.WinSixTimes < 0 {
		st.WinSixTimes = 0
	}
	if st.PointAdded < 0 {
		st.PointAdded = 0
	}
	if st.Buffs == nil {
		st.Buffs = map[string]buffState{}
	}
	if st.Exchange == nil {
		st.Exchange = map[string]int64{}
	}
	if st.Rewards == nil {
		st.Rewards = map[string]rewardPick{}
	}
	st.ContinueWins = uniqueIDs(st.ContinueWins)
	st.Wins = trimIDs(st.Wins)
	st.Lose = trimIDs(st.Lose)
	for id, buff := range st.Buffs {
		if buff.ExpiresAt < 0 {
			delete(st.Buffs, id)
		}
	}
}

func uniqueIDs(values []int64) []int64 {
	out := make([]int64, 0, len(values))
	seen := make(map[int64]struct{}, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	if len(out) > maxListEntries {
		out = out[len(out)-maxListEntries:]
	}
	return out
}

func trimIDs(values []int64) []int64 {
	if len(values) <= maxListEntries {
		return values
	}
	out := make([]int64, maxListEntries)
	copy(out, values[len(values)-maxListEntries:])
	return out
}

// prepare 在请求入口调用: 跨周期时重置本轮数据, 并滚动每日计数。
func (st *state) prepare(now time.Time) {
	key := sessionCycle(now).Key
	if st.Cycle == "" {
		st.Cycle = key
	} else if st.Cycle != key {
		st.roll(key, now)
	}
	st.ensureDay(now)
}

// roll 复现官方 resetAllUser: 段位、身份与未过期的特殊效果保留,
// 本轮积分/酒筹/连胜/房间/奖励选择全部清空。
func (st *state) roll(key string, now time.Time) {
	sid := st.SID
	uid := st.UID
	joined := st.Joined
	profile := struct {
		name, channel, platform, guanzhi, menpai string
		isMember                                 bool
		createAt, looks                          int64
		meridian                                 []string
	}{
		name: st.UserName, channel: st.Channel, platform: st.Platform,
		guanzhi: st.Guanzhi, menpai: st.Menpai, isMember: st.IsMember,
		createAt: st.CreateAt, looks: st.Looks, meridian: st.Meridian,
	}
	buffs := map[string]buffState{}
	for id, buff := range st.Buffs {
		if buff.ExpiresAt == 0 || buff.ExpiresAt > now.Unix() {
			buffs[id] = buff
		}
	}
	ticket := st.PromotionExpiresAt
	if ticket <= now.Unix() {
		ticket = 0
	}
	settlement := st.Settlement

	*st = defaultState()
	st.Cycle = key
	st.SID = sid
	st.UID = uid
	st.Joined = joined
	st.UserName = profile.name
	st.Channel = profile.channel
	st.Platform = profile.platform
	st.Guanzhi = profile.guanzhi
	st.Menpai = profile.menpai
	st.IsMember = profile.isMember
	st.CreateAt = profile.createAt
	st.Looks = profile.looks
	st.Meridian = profile.meridian
	if st.IsMember {
		st.Jiuchou = 2
	}
	st.Buffs = buffs
	st.PromotionExpiresAt = ticket
	st.Settlement = settlement
	st.ensureDay(now)
}

// ensureDay 滚动每日积分上限、积分商店兑换次数与黄金时间计数。
func (st *state) ensureDay(now time.Time) {
	day := now.Format("20060102")
	if st.PointDay != day {
		st.PointDay = day
		st.PointAdded = 0
	}
	if st.ExchangeDay != day {
		st.ExchangeDay = day
		st.Exchange = map[string]int64{}
	}
	if st.GoldDay != day {
		st.GoldDay = day
		st.GoldHistory = 0
		st.GoldGrants = 0
	}
}

// addPoints 复现 User::updatePoints: 正分同时受当日获得上限与绝对上限约束。
func (st *state) addPoints(delta int64, now time.Time) {
	if delta > 0 {
		st.ensureDay(now)
		// 官方只把"当日已获得 >= 3000"当作拒绝条件, 真正的增量只受
		// 积分绝对上限 (3000) 约束, 因此 PointAdded 允许略超 3000。
		if st.PointAdded >= limitPoint {
			return
		}
		if remaining := limitPoint - st.Points; delta > remaining {
			delta = remaining
		}
		if delta <= 0 {
			return
		}
		st.Points += delta
		st.PointAdded += delta
		return
	}
	st.Points += delta
	if st.Points < 0 {
		st.Points = 0
	}
}

func (st *state) hasBuff(id string, now time.Time) bool {
	buff, ok := st.Buffs[id]
	if !ok {
		return false
	}
	return buff.ExpiresAt == 0 || buff.ExpiresAt > now.Unix()
}

func (st *state) addBuff(def *buffDef, now time.Time) {
	buff := buffState{Value: 1}
	if def.ExpiresSeconds > 0 {
		buff.ExpiresAt = now.Unix() + def.ExpiresSeconds
	}
	st.Buffs[def.ID] = buff
}

func (st *state) pruneBuffs(now time.Time) {
	for id, buff := range st.Buffs {
		if buff.ExpiresAt != 0 && buff.ExpiresAt <= now.Unix() {
			delete(st.Buffs, id)
		}
	}
}

// consumeWineItem02 复现 Fight::dealBuff2: 每场战斗 +1, 达到 6 场移除。
func (st *state) consumeWineItem02(now time.Time) {
	if !st.hasBuff("wine_item02", now) {
		return
	}
	buff := st.Buffs["wine_item02"]
	buff.Value++
	if buff.Value >= winSixTimes {
		delete(st.Buffs, "wine_item02")
		return
	}
	st.Buffs["wine_item02"] = buff
}

// bufferPayload 返回 buff id -> 剩余秒数; 无过期时间的返回 -1 (官方 TTL)。
func (st *state) bufferPayload(now time.Time) map[string]int64 {
	out := make(map[string]int64, len(st.Buffs))
	for id, buff := range st.Buffs {
		if buff.ExpiresAt == 0 {
			out[id] = -1
			continue
		}
		if remaining := buff.ExpiresAt - now.Unix(); remaining > 0 {
			out[id] = remaining
		}
	}
	return out
}

// addContinueWin 把对手加入不重复的连胜集合。
func (st *state) addContinueWin(opponent int64) {
	st.ContinueWins = uniqueIDs(append(st.ContinueWins, opponent))
}

func (st *state) resetContinueWin() {
	st.ContinueWins = nil
	st.ContinueWinTimes = 0
	st.ContinueWinTill6 = 0
}

func (st *state) continuedWins() int64 { return int64(len(st.ContinueWins)) }

func (st *state) hasPromotionTicket(now time.Time) bool {
	return st.PromotionExpiresAt > now.Unix()
}

func (st *state) grantPromotion(now time.Time) {
	st.PromotionExpiresAt = now.Unix() + promotionSeconds
}

// userPayload 把角色状态还原成官方 User::getUserData 的字段集合。
func (st *state) userPayload() map[string]any {
	meridian := []byte("[]")
	if len(st.Meridian) > 0 {
		if encoded, err := json.Marshal(st.Meridian); err == nil {
			meridian = encoded
		}
	}
	return map[string]any{
		"sid":                 st.SID,
		"uid":                 st.UID,
		"room_id":             st.RoomID,
		"user_name":           st.UserName,
		"channel":             st.Channel,
		"platform":            st.Platform,
		"is_member":           boolInt(st.IsMember),
		"create_at":           st.CreateAt,
		"points":              st.Points,
		"jiuchou":             st.Jiuchou,
		"home_fight_times":    st.HomeFightTimes,
		"home_win_times":      st.HomeWinTimes,
		"reward_three_flag":   st.RewardThreeFlag,
		"continue_win_times":  st.ContinueWinTimes,
		"max_continue_win":    st.MaxContinueWin,
		"continue_win_till_6": st.ContinueWinTill6,
		"win_three_times":     st.WinThreeTimes,
		"win_six_times":       st.WinSixTimes,
		"has_first_promotion": st.HasFirstPromotion,
		"last_fight_uid":      st.LastFightUID,
		"last_fight_time":     st.LastFightTime,
		"looks":               st.Looks,
		"guanzhi":             st.Guanzhi,
		"meridianImprinting":  string(meridian),
	}
}

// applyProfile 把角色档里的静态属性写进对战状态; 只在首次 join 时调用,
// 对应官方 initUserData 只写一次。
func applyProfile(st *state, role *roledata.Role, userID int64, now time.Time) {
	st.UID = strconv.FormatInt(userID, 10)
	st.UserName = role.String("name")
	st.Channel = role.String("channel")
	st.Platform = role.String("platform")
	st.CreateAt = now.Unix()
	if value, ok := role.Doc["is_member"]; ok {
		st.IsMember = numberInt(value) != 0
	}
	if st.IsMember {
		// 官方 initUserData: 月卡玩家初始 2 个酒筹。
		st.Jiuchou = 2
	}
	if value, ok := role.Doc["looks"]; ok {
		st.Looks = numberInt(value)
	} else {
		st.Looks = 25
	}
	if st.Looks <= 0 {
		st.Looks = 25
	}
	st.Guanzhi = readGuanzhi(role)
	st.Menpai = readMenpai(role)
	st.Meridian = readMeridian(role)
}

func readGuanzhi(role *roledata.Role) string {
	if value := strings.TrimSpace(role.String("guanzhi")); value == "Y" || value == "N" {
		return value
	}
	if value, ok := role.Doc["guanzhi_num"]; ok && numberInt(value) != 0 {
		return "Y"
	}
	if value := strings.TrimSpace(role.String("guanzhi")); value != "" && value != "0" {
		return "Y"
	}
	return "N"
}

func readMenpai(role *roledata.Role) string {
	if value := strings.TrimSpace(role.String("menpai")); value != "" {
		return value
	}
	family, ok := role.Doc["family"]
	if !ok {
		return ""
	}
	switch typed := family.(type) {
	case map[string]any:
		return docString(typed, "name")
	case []any:
		if len(typed) > 0 {
			if object, ok := typed[0].(map[string]any); ok {
				return docString(object, "name")
			}
		}
	}
	return ""
}

func readMeridian(role *roledata.Role) []string {
	value, ok := role.Doc["meridianImprinting"]
	if !ok {
		return nil
	}
	if text, ok := value.(string); ok {
		var list []string
		if err := json.Unmarshal([]byte(text), &list); err == nil {
			return cleanStrings(list)
		}
		return nil
	}
	if list, ok := value.([]any); ok {
		out := make([]string, 0, len(list))
		for _, item := range list {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return cleanStrings(out)
	}
	return nil
}

func cleanStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func docString(value map[string]any, key string) string {
	raw, ok := value[key]
	if !ok {
		return ""
	}
	text, _ := raw.(string)
	return strings.TrimSpace(text)
}

func numberInt(value any) int64 {
	switch typed := value.(type) {
	case json.Number:
		parsed, _ := typed.Int64()
		return parsed
	case float64:
		return int64(typed)
	case int:
		return int64(typed)
	case int64:
		return typed
	case string:
		parsed, _ := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return parsed
	case bool:
		if typed {
			return 1
		}
		return 0
	default:
		return 0
	}
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}
