package tasksystem

import (
	"context"
	"net/http"
	"sort"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// zhipaiDailyRewardLimit 是官方 task_conf.get_reward_times: 一天只能领两次。
const zhipaiDailyRewardLimit int64 = 2

// handleZhipaiReward 实现 POST /api/v5/get_zhipai_task_reward。
//
// 官方流程: 先校验当日领取次数 (上限 2), 再按 trans_id 找本人的指派记录,
// 记录未领取时发放奖励并置 is_get=Y。记录由 add_zhipai_task_record (不在本次
// 切片) 写入 tbl_task_record; 本模块把记录放在 _tasksystem.zhipai.records。
func (m *Module) handleZhipaiReward(r *http.Request, params map[string]any) (map[string]any, error) {
	accountID, userID, err := m.user(r)
	if err != nil {
		return nil, err
	}
	rewardID := textParam(params, "reward_id")
	if rewardID == "" {
		rewardID = textParam(params, "rewardId")
	}
	if rewardID == "" {
		return nil, fail(1, "valid param")
	}
	now := m.now()
	day := businessDay(now)
	start := businessStart(now).Unix()
	end := now.Unix()

	var reward map[string]int64
	err = m.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if st.Zhipai.Day != day {
			st.Zhipai.Day = day
			st.Zhipai.ClaimCount = 0
		}
		if st.Zhipai.ClaimCount >= zhipaiDailyRewardLimit {
			return fail(4, "已达今日领取上限")
		}
		record := st.Zhipai.Records[rewardID]
		if record == nil || record.UserID != userID || record.UpdateTime < start || record.UpdateTime > end {
			return fail(1, "奖励不存在，请重新进入页面领取奖励")
		}
		if record.IsGet || len(record.Reward) == 0 {
			return fail(1, "你已领取该奖励")
		}
		keys := make([]string, 0, len(record.Reward))
		for key, amount := range record.Reward {
			if amount <= 0 {
				return fail(1, "wrong reward type")
			}
			switch key {
			case wallet.AccountCurrency, "money":
				keys = append(keys, key)
			default:
				return fail(1, "wrong reward type")
			}
		}
		record.IsGet = true
		st.Zhipai.ClaimCount++
		reward = make(map[string]int64, len(record.Reward))
		for _, key := range keys {
			reward[key] = record.Reward[key]
		}
		return saveState(role, st)
	})
	if err != nil {
		return nil, err
	}

	deltas := make([]economy.CurrencyDelta, 0, len(reward))
	keys := make([]string, 0, len(reward))
	for key := range reward {
		keys = append(keys, key)
	}
	sort.Strings(keys) // 固定落账顺序, 便于对账
	for _, key := range keys {
		deltas = append(deltas, economy.CurrencyDelta{Currency: key, Amount: reward[key]})
	}
	if _, err := m.economy.GrantCurrencies(r.Context(), accountID, userID, deltas); err != nil {
		m.revertZhipaiClaim(r.Context(), accountID, userID, rewardID)
		m.log.Error("granting zhipai reward", "user", userID, "reward", rewardID, "err", err)
		return nil, fail(1, "领取奖励失败")
	}
	data := make(map[string]any, len(reward))
	for key, amount := range reward {
		data[key] = amount
	}
	return data, nil
}

// revertZhipaiClaim 在落账失败后退回领取标记与当日次数。
func (m *Module) revertZhipaiClaim(ctx context.Context, accountID string, userID int64, rewardID string) {
	err := m.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if record := st.Zhipai.Records[rewardID]; record != nil {
			record.IsGet = false
		}
		if st.Zhipai.ClaimCount > 0 {
			st.Zhipai.ClaimCount--
		}
		return saveState(role, st)
	})
	if err != nil {
		m.log.Error("reverting zhipai claim", "user", userID, "reward", rewardID, "err", err)
	}
}
