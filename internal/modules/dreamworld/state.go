package dreamworld

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// stateKey 是本模块在角色档里的字段名。官方把梦境人物放在
	// tbl_dream_role、事件放 tbl_dream_record、商店次数放 Redis; 本服按
	// 需求合并进角色档的一个命名空间, 与 roledata.Update 同一次落盘。
	stateKey = "_dreamworld"

	// stateVersion 是 _dreamworld 的结构版本; 更高版本拒绝读写。
	stateVersion int64 = 1

	// roleExpiry 对应官方 getRoleAttr 的 "-3 day" 过期判定。
	roleExpiry = 72 * time.Hour

	// 官方 DreamConst.MAX_FLOOR / RoleModule_GetBaseAttr_GetDefault.pijuanMax。
	// "每层加多少疲倦值" 后台配置 dream_pijuan_config 不在仓库, 用官方两个常量推导
	// (200/40=5), 与 fz_api/dream_world.py 一致。
	dreamMaxFloor  int64 = 40
	pijuanMax      int64 = 200
	pijuanPerFloor int64 = pijuanMax / dreamMaxFloor

	// 官方 NewDreamReward::addDreamCoins 的每日上限。
	dreamCoinsDailyLimit int64 = 5500
	dreamYiYuDailyLimit  int64 = 300

	// dreamLogLimit 防止客户端无限上报奖励流水撑大角色档;
	// 官方 tbl_dream_record 是独立表, 本模块合并进 _dreamworld。
	dreamLogLimit = 500
	// dreamPendingLimit/dreamEventBatchLimit 限制待结算天赋事件总量与单次上传量;
	// dreamTalentLimit 限制本局天赋账键数。
	dreamPendingLimit    = 200
	dreamEventBatchLimit = 100
	dreamTalentLimit     = 200

	// 官方 DreamReward::dream_world_reward 每日次数: 普通 2 次, 月卡 3 次。
	dreamRewardDailyLimit int64 = 2
	dreamRewardYuekaLimit int64 = 3

	// 商店一次跨期按官方每周一刷新; 周锚点只用于稳定递增 period。
	periodAnchor = "2021-07-19" // 周一
)

// goodsUsage 是某件商品已兑换次数; Stage 只在 Period 内有效。
type goodsUsage struct {
	Total  int64 `json:"total,omitempty"`
	Stage  int64 `json:"stage,omitempty"`
	Period int64 `json:"period,omitempty"`
}

// dreamRun 是一次梦境闯荡的服务端游标。
type dreamRun struct {
	Attr          map[string]any    `json:"attr,omitempty"`
	Run           int64             `json:"run,omitempty"`
	FloorTimes    int64             `json:"floor_times,omitempty"`
	MaxFloor      int64             `json:"max_floor,omitempty"`
	LastAdvanceAt int64             `json:"last_advance_at,omitempty"`
	UpdatedAt     int64             `json:"updated_at,omitempty"`
	Records       map[string]int64  `json:"records,omitempty"`
	Replay        map[string]string `json:"replay,omitempty"`
}

// fondRun 是南柯棋局的一次对局; Status 取官方 tbl_dream_role.status。
type fondRun struct {
	Attr          map[string]any    `json:"attr,omitempty"`
	Run           int64             `json:"run,omitempty"`
	FloorTimes    int64             `json:"floor_times,omitempty"`
	MaxFloor      int64             `json:"max_floor,omitempty"`
	LastAdvanceAt int64             `json:"last_advance_at,omitempty"`
	UpdatedAt     int64             `json:"updated_at,omitempty"`
	CreatedAt     int64             `json:"created_at,omitempty"`
	FinalAt       int64             `json:"final_at,omitempty"`
	Status        int64             `json:"status,omitempty"`
	Records       map[string]int64  `json:"records,omitempty"`
	Replay        map[string]string `json:"replay,omitempty"`
}

// eventRow 是一条待结算的天赋事件 (官方 tbl_dream_record.extra 的一项)。
type eventRow struct {
	Type     string `json:"type,omitempty"`
	ID       int64  `json:"id,omitempty"`
	Count    int64  `json:"count,omitempty"`
	Currency string `json:"currency,omitempty"`
	Cost     int64  `json:"cost,omitempty"`
	At       int64  `json:"at,omitempty"`
}

// claim 是一条可重放的应答 (结算/领奖/兑换), Payload 原样存 JSON。
type claim struct {
	At      int64  `json:"at,omitempty"`
	Payload string `json:"payload,omitempty"`
}

// dailyGrant 记录官方 addDreamCoins 的当日发放量。
type dailyGrant struct {
	Day        string `json:"day,omitempty"`
	DreamCoins int64  `json:"dream_coins,omitempty"`
	DreamYiYu  int64  `json:"dream_yiyu,omitempty"`
}

// dreamLog 是官方 dream_world_log 写入 tbl_dream_record 的一行。
//
// 官方 getList 归一成 type/id/conditionType/conditionValue/attrRewards/
// itemRewards 六列; 这里保留同样的语义并按角色档累积。
type dreamLog struct {
	Type        string `json:"type,omitempty"`
	ID          string `json:"id,omitempty"`
	ScoreType   int64  `json:"scoretype,omitempty"`
	ScoreValue  int64  `json:"scorevalue,omitempty"`
	AttrRewards any    `json:"attrreward,omitempty"`
	ItemRewards any    `json:"itemreward,omitempty"`
	At          int64  `json:"at,omitempty"`
}

// rewardTimes 记录官方 Redis 键 dream:reward:count<uid> 的当日领取次数。
type rewardTimes struct {
	Day   string `json:"day,omitempty"`
	Count int64  `json:"count,omitempty"`
}

// state 是 _dreamworld 的完整结构。
type state struct {
	Version     int64                 `json:"version"`
	Period      int64                 `json:"period,omitempty"`
	Goods       map[string]goodsUsage `json:"goods,omitempty"`
	Dream       dreamRun              `json:"dream,omitempty"`
	Fond        fondRun               `json:"fond,omitempty"`
	Pending     []eventRow            `json:"pending,omitempty"`
	Claims      map[string]claim      `json:"claims,omitempty"`
	Settlements map[string]claim      `json:"settlements,omitempty"`
	Daily       dailyGrant            `json:"daily,omitempty"`
	OwnedSkills map[string]int64      `json:"owned_skills,omitempty"`
	// Talents 是本次梦境里已解锁/升级的天赋 id → 次数; 结算的
	// "天随人愿" 额外梦内呓语按它计算, 与待结算事件的清空无关。
	Talents     map[string]int64 `json:"talents,omitempty"`
	WakingPoint int64            `json:"waking_point,omitempty"`
	MaxFloor    int64            `json:"max_floor,omitempty"`
	// Logs 是 dream_world_log 的客户端奖励流水 (官方 tbl_dream_record)。
	Logs []dreamLog `json:"logs,omitempty"`
	// RewardTimes 是 dream_world_reward 的每日次数 (官方 Redis 计数)。
	RewardTimes rewardTimes `json:"reward_times,omitempty"`
	// SkillRewards 是 dream_world_reward 上报的武学奖励键
	// (官方 DreamReward::setDreamReward)。
	SkillRewards map[string]int64 `json:"skill_rewards,omitempty"`
}

func newState() *state {
	return &state{
		Version:      stateVersion,
		Goods:        map[string]goodsUsage{},
		Claims:       map[string]claim{},
		Settlements:  map[string]claim{},
		OwnedSkills:  map[string]int64{},
		Talents:      map[string]int64{},
		SkillRewards: map[string]int64{},
	}
}

// loadState 读取角色档状态; 结构损坏时报错而不是静默清零
// (清零会重新放开已领奖/已结算的凭据)。
func loadState(role *roledata.Role) (*state, error) {
	raw := strings.TrimSpace(role.String(stateKey))
	if raw == "" {
		return newState(), nil
	}
	var st state
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&st); err != nil {
		return nil, fmt.Errorf("dreamworld: decoding role state: %w", ErrCorruptState)
	}
	if st.Version > stateVersion {
		return nil, fmt.Errorf("dreamworld: unsupported state version %d: %w", st.Version, ErrCorruptState)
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
		return fmt.Errorf("dreamworld: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) normalize() {
	if st.Goods == nil {
		st.Goods = map[string]goodsUsage{}
	}
	if st.Claims == nil {
		st.Claims = map[string]claim{}
	}
	if st.Settlements == nil {
		st.Settlements = map[string]claim{}
	}
	if st.OwnedSkills == nil {
		st.OwnedSkills = map[string]int64{}
	}
	if st.Talents == nil {
		st.Talents = map[string]int64{}
	}
	if st.SkillRewards == nil {
		st.SkillRewards = map[string]int64{}
	}
	if len(st.Logs) > dreamLogLimit {
		st.Logs = append([]dreamLog(nil), st.Logs[len(st.Logs)-dreamLogLimit:]...)
	}
	if st.RewardTimes.Count < 0 {
		st.RewardTimes.Count = 0
	}
	if st.Dream.Records == nil {
		st.Dream.Records = map[string]int64{}
	}
	if st.Dream.Replay == nil {
		st.Dream.Replay = map[string]string{}
	}
	if st.Fond.Records == nil {
		st.Fond.Records = map[string]int64{}
	}
	if st.Fond.Replay == nil {
		st.Fond.Replay = map[string]string{}
	}
	for key, usage := range st.Goods {
		if usage.Total < 0 {
			usage.Total = 0
		}
		if usage.Stage < 0 {
			usage.Stage = 0
		}
		st.Goods[key] = usage
	}
	if st.Dream.FloorTimes < 0 {
		st.Dream.FloorTimes = 0
	}
	if st.Fond.FloorTimes < 0 {
		st.Fond.FloorTimes = 0
	}
	if st.WakingPoint < 0 {
		st.WakingPoint = 0
	}
	if st.MaxFloor < 0 {
		st.MaxFloor = 0
	}
}

// activeDream 表示有未结算的梦境人物且未超过官方 3 天。
func (st *state) activeDream(now time.Time) bool {
	if len(st.Dream.Attr) == 0 {
		return false
	}
	if st.Dream.UpdatedAt <= 0 {
		return true
	}
	return now.Sub(time.Unix(st.Dream.UpdatedAt, 0)) <= roleExpiry
}

// expireDream 清掉过期梦境 (官方把 status 置 2 后让客户端重开)。
// 事件表按 tbl_dream_role.id 归属, 梦境结束后官方会取消待结算事件,
// 所以这里同时清空 Pending 和本局天赋账, 避免旧事件被下一次请求读到。
func (st *state) expireDream() {
	st.Dream.Attr = nil
	st.Dream.FloorTimes = 0
	st.Dream.MaxFloor = 0
	st.Dream.Records = map[string]int64{}
	st.Dream.Replay = map[string]string{}
	st.Dream.LastAdvanceAt = 0
	st.Dream.UpdatedAt = 0
	st.Pending = nil
	st.Talents = map[string]int64{}
}

// activeFond 表示有进行中的棋局 (status 0 且角色存在)。
// 官方南柯没有 3 天过期: getFondRoleAttr 只要 status==0 就返回角色档,
// 跨周未结算的棋局由 settle_overdue_fond_dream 按周周期回收。
func (st *state) activeFond(_ time.Time) bool {
	return len(st.Fond.Attr) > 0 && st.Fond.Status == 0
}

// dreamOverdue 表示存在超过官方 3 天未更新的进行中梦境。
func (st *state) dreamOverdue(now time.Time) bool {
	if len(st.Dream.Attr) == 0 || st.Dream.UpdatedAt <= 0 {
		return false
	}
	return now.Sub(time.Unix(st.Dream.UpdatedAt, 0)) > roleExpiry
}

// fondOverdue 表示进行中的棋局创建于当前周周期开始之前。
func (st *state) fondOverdue(now time.Time) bool {
	if len(st.Fond.Attr) == 0 || st.Fond.Status != 0 || st.Fond.CreatedAt <= 0 {
		return false
	}
	return st.Fond.CreatedAt < weekStart(now).Unix()
}

// remaining 复现官方 DreamShop::getGoodCount: total 是跨期累计,
// stage 是本期次数; 两者任一到达上限即 0。
func (st *state) remaining(row goods, period int64) int64 {
	usage := st.Goods[fmt.Sprintf("%d", row.OnlyID)]
	stage := int64(0)
	if usage.Period == period {
		stage = usage.Stage
	}
	total, limit1, limit2 := usage.Total, row.Limit1, row.Limit2
	if total >= limit2 || stage >= limit1 {
		return 0
	}
	left := limit2 - total
	if room := limit1 - stage; room < left {
		left = room
	}
	if left < 0 {
		return 0
	}
	return left
}

// recordPurchase 增加本期/累计兑换次数。
func (st *state) recordPurchase(row goods, period int64) {
	key := fmt.Sprintf("%d", row.OnlyID)
	usage := st.Goods[key]
	usage.Total++
	if usage.Period != period {
		usage.Period = period
		usage.Stage = 0
	}
	usage.Stage++
	st.Goods[key] = usage
}

// resetStage 在跨期时清空本期次数 (官方 Redis stage 键随过期时间消失)。
func (st *state) resetStage(period int64) {
	if st.Period == period {
		return
	}
	st.Period = period
	for key, usage := range st.Goods {
		if usage.Period != period {
			usage.Stage = 0
			usage.Period = period
			st.Goods[key] = usage
		}
	}
}

// settleEvents 复现官方 DreamRole::submitEventRecords: 待结算事件按 cost
// 扣 dreamCoins; 余额不足时不改状态。
func (st *state) settleEvents(role *roledata.Role) ([]eventRow, error) {
	settled := st.Pending
	if len(settled) == 0 {
		return nil, nil
	}
	cost := eventCost(settled)
	if cost > role.Currency("dreamCoins") {
		return nil, fail(codeBusiness, "梦境币不足")
	}
	if cost > 0 {
		if _, err := role.SpendCurrency("dreamCoins", cost); err != nil {
			return nil, fail(codeBusiness, "梦境币不足")
		}
	}
	st.Pending = nil
	return settled, nil
}

// pendingCost 返回待结算事件总花费。
func (st *state) pendingCost() int64 { return eventCost(st.Pending) }

// eventCost 返回待结算事件总花费; 溢出时饱和到 MaxInt64, 让余额校验必然失败。
func eventCost(rows []eventRow) int64 {
	total := int64(0)
	for _, row := range rows {
		if row.Cost <= 0 {
			continue
		}
		if row.Cost > math.MaxInt64-total {
			return math.MaxInt64
		}
		total += row.Cost
	}
	return total
}

// eventParams 把事件转成客户端 handlDreamOperationEvent 认的形状。
func eventParams(rows []eventRow) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		count := row.Count
		if count <= 0 {
			count = 1
		}
		currency := row.Currency
		if currency == "" {
			currency = "dreamCoins"
		}
		out = append(out, map[string]any{
			"type":     row.Type,
			"id":       row.ID,
			"count":    count,
			"currency": currency,
			"cost":     row.Cost,
		})
	}
	return out
}

// unlockedTalentIDs 返回本次梦境已解锁的天赋 id (去重由 Content.TalentYiyuBonus 做)。
func (st *state) unlockedTalentIDs() []int64 {
	out := make([]int64, 0, len(st.Talents))
	for key := range st.Talents {
		id, err := strconv.ParseInt(key, 10, 64)
		if err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// recordTalents 把 unlockTalent/upgradeTalent 事件累计进天赋账。
func (st *state) recordTalents(rows []eventRow) {
	for _, row := range rows {
		if row.Type != "unlockTalent" && row.Type != "upgradeTalent" {
			continue
		}
		if row.ID <= 0 {
			continue
		}
		key := strconv.FormatInt(row.ID, 10)
		if _, exists := st.Talents[key]; !exists && len(st.Talents) >= dreamTalentLimit {
			continue
		}
		st.Talents[key]++
	}
}

// resetTalents 在开启新梦境时清空天赋账。
func (st *state) resetTalents() {
	st.Talents = map[string]int64{}
}

// putClaim 记录一条可重放应答; 超过 200 条按时间淘汰最旧。
func putClaim(claims map[string]claim, key string, payload map[string]any, now time.Time) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	claims[key] = claim{At: now.Unix(), Payload: string(raw)}
	if len(claims) <= 200 {
		return
	}
	var oldestKey string
	oldestAt := int64(1<<62 - 1)
	for candidate, entry := range claims {
		if entry.At < oldestAt {
			oldestAt, oldestKey = entry.At, candidate
		}
	}
	if oldestKey != "" {
		delete(claims, oldestKey)
	}
}

// claimPayload 解出之前存下的应答。
func claimPayload(claims map[string]claim, key string) (map[string]any, bool) {
	entry, ok := claims[key]
	if !ok || strings.TrimSpace(entry.Payload) == "" {
		return nil, false
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(entry.Payload), &payload); err != nil {
		return nil, false
	}
	return payload, true
}

// dailyAllow 返回当日剩余额度允许发放的数量，不修改 st.Daily；
// 真正入账成功后再调用 recordDaily，避免 AddCurrency 失败却消耗当日额度。
func (st *state) dailyAllow(currency string, amount int64, now time.Time) int64 {
	if amount <= 0 {
		return 0
	}
	day := now.Format("20060102")
	if st.Daily.Day != day {
		st.Daily = dailyGrant{Day: day}
	}
	switch currency {
	case "dreamCoins":
		used := st.Daily.DreamCoins
		if used >= dreamCoinsDailyLimit {
			return 0
		}
		if allowed := dreamCoinsDailyLimit - used; allowed < amount {
			amount = allowed
		}
	case "dreamYiYu":
		used := st.Daily.DreamYiYu
		if used >= dreamYiYuDailyLimit {
			return 0
		}
		if allowed := dreamYiYuDailyLimit - used; allowed < amount {
			amount = allowed
		}
	default:
		return 0
	}
	return amount
}

func (st *state) recordDaily(currency string, amount int64) {
	if amount <= 0 {
		return
	}
	switch currency {
	case "dreamCoins":
		st.Daily.DreamCoins += amount
	case "dreamYiYu":
		st.Daily.DreamYiYu += amount
	}
}

// pijuanFor 返回某层疲倦值增量 (官方 getPiJuan 的配置不在仓库)。
func pijuanFor(floor int64) int64 {
	if floor < 1 {
		floor = 1
	}
	value := pijuanPerFloor * (1 + floor/20)
	if value < 1 {
		value = 1
	}
	return value
}
