package dailymisc

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// dailyRewardDef 是一档每日积分奖励。键与官方 DailyActivityController 的
// $jiangli_config 完全一致 (qiannengdan / jiu106 / chunjie501 / mianju1018),
// 档位门槛按 Python 的 10 分一档, 共 7 档。
type dailyRewardDef struct {
	Tier   int
	Need   int64
	Items  map[string]int64
	Labels []string
}

var dailyRewards = []dailyRewardDef{
	{1, 10, map[string]int64{"qiannengdan": 1}, []string{"HIY潜能丹DWT:x1"}},
	{2, 20, map[string]int64{"jiu106": 1}, []string{"HIR醉梦生DWT:x1"}},
	{3, 30, map[string]int64{"chunjie501": 1}, []string{"HIM武秘礼盒DWT:x1"}},
	{4, 40, map[string]int64{"mianju1018": 1}, []string{"HIG戏曲面具(慕容公子)DWT:x1"}},
	{5, 50, map[string]int64{"qiannengdan": 2}, []string{"HIY潜能丹DWT:x2"}},
	{6, 60, map[string]int64{"jiu106": 2}, []string{"HIR醉梦生DWT:x2"}},
	{7, 70, map[string]int64{"chunjie501": 2}, []string{"HIM武秘礼盒DWT:x2"}},
}

func dailyRewardByTier(tier int64) *dailyRewardDef {
	for i := range dailyRewards {
		if dailyRewards[i].Tier == int(tier) {
			return &dailyRewards[i]
		}
	}
	return nil
}

// dailyPoint 返回每日活动积分。官方记在 Redis 排行 (update_daily_point 维护),
// 单机版合并读同一份账：角色档 daily_point、本模块状态、活动模块
// `_activity.daily.point` 与 mapshop `_mapshop.daily`（update_daily_point 的
// 写入方）。以前只读前两处，update_daily_point 的加分进不了任何榜单（G7-419）。
func (m *Module) dailyPoint(role *roledata.Role, st *state) int64 {
	point := role.Int("daily_point")
	if st.Daily.Point > point {
		point = st.Daily.Point
	}
	if value := moduleDailyPoint(role, "_activity", m.today()); value > point {
		point = value
	}
	if value := mapshopDailyPoint(role, m.day()); value > point {
		point = value
	}
	return point
}

// moduleDailyPoint 读取活动模块 `_activity.daily.{day,point}`（只读）。
func moduleDailyPoint(role *roledata.Role, key, today string) int64 {
	raw := strings.TrimSpace(role.String(key))
	if raw == "" {
		return 0
	}
	var doc struct {
		Daily struct {
			Day   string `json:"day"`
			Point int64  `json:"point"`
		} `json:"daily"`
	}
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return 0
	}
	if doc.Daily.Day != "" && doc.Daily.Day != today {
		return 0
	}
	return max(0, doc.Daily.Point)
}

// mapshopDailyPoint 合并 mapshop `_mapshop.daily`：fz_max(夫子最高分) 与
// question_point(答题累加)；跨日 (day 不匹配) 视为 0。
func mapshopDailyPoint(role *roledata.Role, today string) int64 {
	raw := strings.TrimSpace(role.String("_mapshop"))
	if raw == "" {
		return 0
	}
	var doc struct {
		Daily struct {
			Day           string `json:"day"`
			FzMax         int64  `json:"fz_max"`
			QuestionPoint int64  `json:"question_point"`
		} `json:"daily"`
	}
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return 0
	}
	if doc.Daily.Day != "" && doc.Daily.Day != today {
		return 0
	}
	total := max(0, doc.Daily.FzMax) + max(0, doc.Daily.QuestionPoint)
	return total
}

// claimedTier 报告某档是否已领取。
func (st *state) claimedTier(tier int64) bool {
	return st.Daily.Got[strconv.FormatInt(tier, 10)] != 0
}

// highestEligibleTier 返回当前可领的最高未领档; 每日只发一份, 因此取最高档。
func (st *state) highestEligibleTier(point int64) (dailyRewardDef, bool) {
	for i := len(dailyRewards) - 1; i >= 0; i-- {
		def := dailyRewards[i]
		if st.claimedTier(int64(def.Tier)) {
			continue
		}
		if point >= def.Need {
			return def, true
		}
	}
	return dailyRewardDef{}, false
}

// bestClaimedTier 返回当天已领的最高档, 供 roll_daily_reward 回滚。
func (st *state) bestClaimedTier() (int64, bool) {
	var best int64
	for _, def := range dailyRewards {
		if st.claimedTier(int64(def.Tier)) && int64(def.Tier) > best {
			best = int64(def.Tier)
		}
	}
	return best, best > 0
}

// dailyIsGet 复刻官方 get_daily_board 的 is_get 语义:
// 0 无可领/无记录, 1 有未领, 2 已领。
func (st *state) dailyIsGet(point int64) int64 {
	if _, claimed := st.bestClaimedTier(); claimed {
		return 2
	}
	if _, ok := st.highestEligibleTier(point); ok {
		return 1
	}
	return 0
}

// grantDaily 落账一档奖励并返回客户端展示行。
// 调用方必须已持有角色锁 (roles.Update 内) 且已完成领取校验。
func grantDaily(role *roledata.Role, def dailyRewardDef) []map[string]any {
	rows := make([]map[string]any, 0, len(def.Items))
	for id, num := range def.Items {
		role.AddItem(id, num)
		rows = append(rows, map[string]any{"id": id, "num": num, "number": num})
	}
	return rows
}

// mutate 在角色锁内读取状态、跨天滚动、执行业务并写回。
func (m *Module) mutate(c *call, fn func(*roledata.Role, *state) (any, error)) (any, error) {
	var out any
	err := m.roles.Update(c.ctx, c.account, c.userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.rollover(m.today())
		result, err := fn(role, &st)
		if err != nil {
			return err
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		out = result
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// view 与 mutate 相同, 但用于只读端点: 仍会落一次跨天滚动。
func (m *Module) view(c *call, fn func(*roledata.Role, *state) (any, error)) (any, error) {
	return m.mutate(c, fn)
}

// creditYuanbao 在角色锁内给钱包入账元宝。idempotency 键按角色+业务+日期
// 唯一, 重复请求不会重复加钱。
func (m *Module) creditYuanbao(ctx context.Context, accountID string, userID int64, amount int64, key, reference string) (int64, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("dailymisc: invalid yuanbao amount %d", amount)
	}
	if m.ledger == nil {
		return 0, fmt.Errorf("dailymisc: wallet ledger is not configured")
	}
	result, err := m.ledger.Credit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      reference,
	})
	if err != nil {
		return 0, err
	}
	return result.Balance, nil
}

func (m *Module) walletBalance(ctx context.Context, accountID string, userID int64) (int64, error) {
	if m.ledger == nil {
		return 0, nil
	}
	return m.ledger.Balance(ctx, accountID, roleBucket(userID), wallet.AccountCurrency)
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// walletEntry 组装一次账号元宝钱包流水。
func walletEntry(c *call, key string, amount int64, reference string) wallet.Entry {
	return wallet.Entry{
		IdempotencyKey: key,
		AccountID:      c.account,
		RoleID:         roleBucket(c.userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      reference,
	}
}

// roleMenpai 读角色门派; 缺省为江湖浪人 (官方缺省口径)。
func roleMenpai(role *roledata.Role) string {
	for _, key := range []string{"menpai", "familyId", "sect"} {
		if value := strings.TrimSpace(role.String(key)); value != "" {
			return value
		}
	}
	return "江湖浪人"
}

// roleYueka 判断月卡状态。角色档里既有 "YES"/"NO" 字符串, 也有数值标记。
func roleYueka(role *roledata.Role) string {
	if strings.EqualFold(role.String("yueka"), "YES") || role.Int("yueka") > 0 {
		return "YES"
	}
	return "NO"
}

func roleDisplayName(role *roledata.Role) string {
	if name := strings.TrimSpace(role.String("name")); name != "" {
		return name
	}
	return "侠客"
}
