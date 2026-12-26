package dreamworld

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

const (
	// dreamLogPayloadLimit 限制单条日志 attrRewards/itemRewards 的序列化大小,
	// 防止客户端把任意大对象塞进角色档 _dreamworld.logs。
	dreamLogPayloadLimit = 4096
	// dreamSkillRewardLimit 限制 _dreamworld.skill_rewards 的键数量。
	dreamSkillRewardLimit = 200
)

// DreamLog 实现 POST /api/v5/dream_world_log
// (DreamController::dreamWorldLog → DreamReward::addRewardData)。
//
// 官方请求体本身就是奖励数组 (不是包在 params 里), 每项按 type/id/
// conditionType/conditionValue/attrRewards/itemRewards 写入 tbl_dream_record,
// 只回 {errcode:0}。本模块按角色写进 _dreamworld.logs。
func (s *Service) DreamLog(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	raw, ok := params[bodyArrayKey]
	if !ok {
		return nil, fail(codeBusiness, "参数错误")
	}
	rows, ok := list(raw)
	if !ok || len(rows) == 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	// 只保留本次请求的最后 dreamLogLimit 条, 与落盘上限一致。
	if len(rows) > dreamLogLimit {
		rows = rows[len(rows)-dreamLogLimit:]
	}
	logs := make([]dreamLog, 0, len(rows))
	now := s.now().Unix()
	for _, rawRow := range rows {
		entry, ok := object(rawRow)
		if !ok {
			continue
		}
		if !boundedJSON(entry["attrRewards"]) || !boundedJSON(entry["itemRewards"]) {
			continue
		}
		row := dreamLog{
			Type:        strings.TrimSpace(text(entry["type"])),
			ID:          strings.TrimSpace(text(entry["id"])),
			ScoreType:   number(entry["conditionType"]),
			ScoreValue:  number(entry["conditionValue"]),
			AttrRewards: entry["attrRewards"],
			ItemRewards: entry["itemRewards"],
			At:          now,
		}
		if row.Type == "" && row.ID == "" {
			continue
		}
		logs = append(logs, row)
	}
	if len(logs) == 0 {
		return nil, fail(codeBusiness, "参数错误")
	}
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.Logs = append(st.Logs, logs...)
		if len(st.Logs) > dreamLogLimit {
			st.Logs = append([]dreamLog(nil), st.Logs[len(st.Logs)-dreamLogLimit:]...)
		}
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: logging rewards for %q/%d", accountID, userID), err)
	}
	return map[string]any{}, nil
}

// DreamReward 实现 POST /api/v5/dream_world_reward
// (DreamController::dreamWorldReward → DreamReward::receiveDreamReward)。
//
// 官方按 Redis 的 dream:reward:count<uid> 限制每日次数: 普通玩家 2 次,
// 月卡玩家 3 次; 超过回 "今日奖励次数已达到上限"。请求里的 skills 是武学
// 奖励键, attrs 是 {币种:数量} 并由 Reward::dealCurrencyReward 入账。
func (s *Service) DreamReward(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	attrs, ok := object(params["attrs"])
	if !ok || len(attrs) == 0 {
		return nil, fail(codeBusiness, "奖励领取失败")
	}
	skills, _ := object(params["skills"])
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		now := s.now()
		day := now.Format("20060102")
		if st.RewardTimes.Day != day {
			st.RewardTimes = rewardTimes{Day: day}
		}
		limit := dreamRewardDailyLimit
		if s.hasYueka(role) {
			limit = dreamRewardYuekaLimit
		}
		if st.RewardTimes.Count >= limit {
			return fail(codeBusiness, "今日奖励次数已达到上限")
		}
		for key := range skills {
			trimmed := strings.TrimSpace(key)
			if trimmed == "" {
				continue
			}
			if _, exists := st.SkillRewards[trimmed]; !exists && len(st.SkillRewards) >= dreamSkillRewardLimit {
				continue
			}
			st.SkillRewards[trimmed]++
		}
		granted := make(map[string]any, len(attrs))
		for currency, raw := range attrs {
			currency = strings.TrimSpace(currency)
			// 官方 Reward::dealCurrencyReward 对 CurrencyFactory 不认识的键
			// 直接 continue; yuanbao 是账号级钱包币种, 不能写进角色档字段。
			if currency == "" || currency == wallet.AccountCurrency || !economy.IsKnownCurrency(currency) {
				continue
			}
			amount := number(raw)
			if amount < 0 {
				amount = -amount
			}
			if amount <= 0 {
				continue
			}
			if _, err := role.AddCurrency(currency, amount, 0); err != nil {
				return fail(codeBusiness, "奖励领取失败")
			}
			granted[currency] = amount
		}
		if len(granted) == 0 {
			return fail(codeBusiness, "奖励领取失败")
		}
		st.RewardTimes.Count++
		data = map[string]any{"reward_data": granted}
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: granting dream reward for %q/%d", accountID, userID), err)
	}
	return data, nil
}

// boundedJSON 报告值是否可序列化且不超过单条日志大小上限; nil 视为空对象。
func boundedJSON(value any) bool {
	if value == nil {
		return true
	}
	raw, err := json.Marshal(value)
	return err == nil && len(raw) <= dreamLogPayloadLimit
}

// TestTreasureBox 实现 POST /api/v5/test_dream_treasurebox
// (DreamController::testDreamTreasureBox → NewDreamReward::TestsetDreamTreasureBox)。
//
// 官方读后台 dream_reward_config/dream_reward_roles 的宝箱掉落组; 这两张表
// 不在仓库。本实现按客户端 Rewards.lua 展开 rewardId, 每次尝试回一条
// {rewardId:[0,1,展开桶]}; 配置缺位在 doc.go 明确标注为缺口。
func (s *Service) TestTreasureBox(_ context.Context, _ string, _ int64, params map[string]any) (map[string]any, error) {
	rewardID := strings.TrimSpace(text(params["rewardId"]))
	if rewardID == "" {
		return nil, fail(codeBusiness, "参数错误")
	}
	times := int64(1)
	if raw, exists := params["times"]; exists {
		if raw == nil {
			return nil, fail(codeBusiness, "参数错误")
		}
		times = number(raw)
	}
	if times < 1 || times > 100 {
		return nil, fail(codeBusiness, "参数错误")
	}
	attempts := make([]any, 0, times)
	for i := int64(0); i < times; i++ {
		payload, found := s.content.ExpandReward(rewardID)
		if !found {
			return nil, fail(codeBusiness, "没有数据")
		}
		attempts = append(attempts, map[string]any{
			rewardID: []any{int64(0), int64(1), payload.toMap()},
		})
	}
	return map[string]any{
		"rewardId": rewardID,
		"times":    times,
		"list":     attempts,
	}, nil
}

// hasYueka 复现官方 DreamReward::checkYueka 的角色侧判断。官方查
// tbl_month_product 有效月卡订单; 本服月卡权益落在商城特权账
// _shop.privilege.yueka_expired_time (与 login/festival 同源), 同时兼容
// 旧档的 YES 字符串与到期时间戳数值。
func (s *Service) hasYueka(role *roledata.Role) bool {
	if role == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(role.String("yueka")), "YES") {
		return true
	}
	now := s.now().Unix()
	for _, key := range []string{"yueka", "monthCard", "month_card"} {
		value := number(role.Doc[key])
		if value <= 0 {
			continue
		}
		// 大于 1e9 视为到期时间戳: 只有仍在有效期内才算月卡。
		if value < 1_000_000_000 || value > now {
			return true
		}
	}
	shop, _ := role.Doc["_shop"].(map[string]any)
	privilege, _ := shop["privilege"].(map[string]any)
	if until := number(privilege["yueka_expired_time"]); until > now {
		return true
	}
	return false
}
